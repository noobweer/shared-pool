package telegram

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/shared-pool/server/internal/ai"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/extract"
	"github.com/shared-pool/server/internal/media"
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
	queries       *db.Queries
	extractor     *extract.Extractor
	media         *media.Store
	ai            *ai.Service
	pollClient    *http.Client
	apiClient     *http.Client
	userLimiter   *userRateLimiter
	linkLimiter   *userRateLimiter
}

func New(token string, q *db.Queries, ext *extract.Extractor, m *media.Store, aiSvc *ai.Service) *Bot {
	pollClient, apiClient := newTelegramHTTPClients()
	return &Bot{
		token:       strings.TrimSpace(token),
		apiBase:     defaultTelegramAPI,
		queries:     q,
		extractor:   ext,
		media:       m,
		ai:          aiSvc,
		pollClient:  pollClient,
		apiClient:   apiClient,
		userLimiter: newUserRateLimiter(20, time.Minute),
		linkLimiter: newUserRateLimiter(5, 5*time.Minute),
	}
}

// SetPublicBaseURL configures the web app base URL for optional "Open in Pool" HTTPS buttons.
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
	return strings.ReplaceAll(err.Error(), b.token, "<redacted>")
}

// Start runs long-polling with dedicated fast (callbacks & commands) and ingest (media/URL)
// worker pools so slow downloads from one user never stall inline buttons for other users.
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
				}
				continue
			}
			if u.Message != nil {
				target := ingestJobs
				if isFastCommand(u.Message) {
					target = fastJobs
				}
				select {
				case target <- tgJob{msg: u.Message}:
				case <-ctx.Done():
					break loop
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
