package telegram

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shared-pool/server/internal/auth"
	"github.com/shared-pool/server/internal/pool"
)

const (
	fastWorkerCount   = 4
	ingestWorkerCount = 8
	fastQueueSize     = 128
	ingestQueueSize   = 128
)

type Bot struct {
	token         string
	apiBase       string
	publicBaseURL string
	authSvc       *auth.Service
	poolSvc       *pool.Service
	pollClient    *http.Client
	apiClient     *http.Client
	mediaClient   *http.Client
	userLimiter   *auth.IPRateLimiter
	linkLimiter   *auth.IPRateLimiter
}

func New(token string, authSvc *auth.Service, poolSvc *pool.Service) *Bot {
	pollClient, apiClient, mediaClient := newTelegramHTTPClients()
	return &Bot{
		token:       strings.TrimSpace(token),
		apiBase:     defaultTelegramAPI,
		authSvc:     authSvc,
		poolSvc:     poolSvc,
		pollClient:  pollClient,
		apiClient:   apiClient,
		mediaClient: mediaClient,
		userLimiter: auth.NewIPRateLimiter(20, 20),
		linkLimiter: auth.NewIPRateLimiter(1, 5),
	}
}

func (b *Bot) allowUser(tgID int64) bool {
	if b.userLimiter == nil {
		return true
	}
	return b.userLimiter.AllowKey("u:" + strconv.FormatInt(tgID, 10))
}

func (b *Bot) allowLink(tgID int64) bool {
	if b.linkLimiter == nil {
		return true
	}
	return b.linkLimiter.AllowKey("l:" + strconv.FormatInt(tgID, 10))
}

// SetPublicBaseURL configures the web app base URL for optional "Open" HTTPS buttons.
func (b *Bot) SetPublicBaseURL(raw string) {
	b.publicBaseURL = strings.TrimRight(strings.TrimSpace(raw), "/")
}

func (b *Bot) itemWebURL(shortID string) string {
	// Telegram rejects non-HTTPS / localhost URLs inside inline keyboard url buttons.
	if !strings.HasPrefix(strings.ToLower(b.publicBaseURL), "https://") {
		return ""
	}
	return b.publicBaseURL + "/?item=" + url.QueryEscape(shortID)
}

func (b *Bot) sanitizeErr(err error) string {
	if err == nil {
		return ""
	}
	if b.token == "" {
		return err.Error()
	}
	msg := strings.ReplaceAll(err.Error(), b.token, "<redacted>")
	if escaped := url.QueryEscape(b.token); escaped != b.token {
		msg = strings.ReplaceAll(msg, escaped, "<redacted>")
	}
	return msg
}

// Start runs long-polling with dedicated fast (callbacks & commands) and ingest (media/URL)
// worker pools so slow downloads from one user never stall replies for other users.
func (b *Bot) Start(ctx context.Context) {
	if b.token == "" {
		slog.Info("telegram bot idle (TELEGRAM_BOT_TOKEN not set)")
		return
	}
	slog.Info("telegram bot polling started")

	regCtx, regCancel := context.WithTimeout(ctx, 8*time.Second)
	b.registerCommands(regCtx)
	regCancel()

	fastJobs := make(chan tgJob, fastQueueSize)
	ingestJobs := make(chan tgJob, ingestQueueSize)
	var wg sync.WaitGroup

	spawnWorkers := func(n int, ch <-chan tgJob) {
		for range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for job := range ch {
					if job.cb != nil {
						b.safeHandleCallback(ctx, job.cb)
					} else if job.msg != nil {
						b.safeHandleMessage(ctx, job.msg)
					}
				}
			}()
		}
	}
	spawnWorkers(fastWorkerCount, fastJobs)
	spawnWorkers(ingestWorkerCount, ingestJobs)
	busySem := make(chan struct{}, 8)

	var offset int64
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		default:
		}

		updates, retryAfter, err := b.getUpdates(ctx, offset)
		if err != nil {
			if ctx.Err() != nil {
				break loop
			}
			slog.Warn("telegram getUpdates error", "err", b.sanitizeErr(err))
			wait := 4 * time.Second
			if retryAfter > 0 {
				wait = time.Duration(retryAfter) * time.Second
			}
			select {
			case <-ctx.Done():
				break loop
			case <-time.After(wait):
			}
			continue
		}

		for _, u := range updates {
			if u.UpdateID >= offset {
				offset = u.UpdateID + 1
			}
			if u.CallbackQuery != nil {
				select {
				case fastJobs <- tgJob{cb: u.CallbackQuery}:
				case <-ctx.Done():
					break loop
				default:
					slog.Warn("telegram fast queue full; dropping callback update", "update_id", u.UpdateID)
				}
				continue
			}
			if u.Message != nil {
				if isFastCommand(u.Message) {
					select {
					case fastJobs <- tgJob{msg: u.Message}:
					case <-ctx.Done():
						break loop
					default:
						slog.Warn("telegram fast queue full; dropping command update", "update_id", u.UpdateID)
					}
					continue
				}
				select {
				case ingestJobs <- tgJob{msg: u.Message}:
				default:
					slog.Warn("telegram ingest queue full", "update_id", u.UpdateID)
					if u.Message.Chat.Type == "private" {
						select {
						case busySem <- struct{}{}:
							wg.Add(1)
							go func(chatID, msgID int64) {
								defer wg.Done()
								defer func() { <-busySem }()
								replyCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
								defer cancel()
								b.sendHTML(replyCtx, chatID, msgID, "Queue is busy right now — please resend in a moment.", nil)
							}(u.Message.Chat.ID, u.Message.MessageID)
						default:
							// Saturated; skip extra busy notification goroutines under flood.
						}
					}
				}
			}
		}
	}

	close(fastJobs)
	close(ingestJobs)
	wg.Wait()
}

func isFastCommand(msg *tgMessage) bool {
	if msg == nil || len(msg.Photo) > 0 || msg.Document != nil {
		return false
	}
	cmd, _ := parseCommand(strings.TrimSpace(msg.Text))
	return cmd != ""
}

func (b *Bot) safeHandleMessage(ctx context.Context, msg *tgMessage) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("telegram worker panic recovered", "panic", r, "stack", string(debug.Stack()))
		}
	}()
	msgCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	b.handleMessage(msgCtx, msg)
}

func (b *Bot) safeHandleCallback(ctx context.Context, cb *tgCallbackQuery) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("telegram callback panic recovered", "panic", r, "stack", string(debug.Stack()))
		}
	}()
	cbCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	b.handleCallbackQuery(cbCtx, cb)
}
