package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/ai"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/extract"
	"github.com/shared-pool/server/internal/media"
	"github.com/shared-pool/server/internal/shortid"
)

type Bot struct {
	token     string
	queries   *db.Queries
	extractor *extract.Extractor
	media     *media.Store
	ai        *ai.Service
	client    *http.Client
}

func New(token string, q *db.Queries, ext *extract.Extractor, m *media.Store, aiSvc *ai.Service) *Bot {
	return &Bot{
		token:     strings.TrimSpace(token),
		queries:   q,
		extractor: ext,
		media:     m,
		ai:        aiSvc,
		client:    &http.Client{Timeout: 40 * time.Second},
	}
}

func (b *Bot) sanitizeErr(err error) string {
	if err == nil {
		return ""
	}
	return strings.ReplaceAll(err.Error(), b.token, "<redacted>")
}

func (b *Bot) Start(ctx context.Context) {
	if b.token == "" {
		slog.Info("telegram bot idle (TELEGRAM_BOT_TOKEN not set)")
		return
	}
	slog.Info("telegram bot polling started")

	jobs := make(chan *tgMessage, 32)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for msg := range jobs {
				msgCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
				b.handleMessage(msgCtx, msg)
				cancel()
			}
		}()
	}

	var offset int64
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		default:
		}

		updates, err := b.getUpdates(ctx, offset)
		if err != nil {
			if ctx.Err() != nil {
				break loop
			}
			slog.Warn("telegram getUpdates error", "err", b.sanitizeErr(err))
			select {
			case <-ctx.Done():
				break loop
			case <-time.After(4 * time.Second):
			}
			continue
		}

		for _, u := range updates {
			if u.UpdateID >= offset {
				offset = u.UpdateID + 1
			}
			if u.Message != nil {
				select {
				case jobs <- u.Message:
				case <-ctx.Done():
					break loop
				}
			}
		}
	}

	close(jobs)
	wg.Wait()
}

type tgUpdate struct {
	UpdateID int64      `json:"update_id"`
	Message  *tgMessage `json:"message"`
}

type tgMessage struct {
	MessageID int64     `json:"message_id"`
	From      *tgUser   `json:"from"`
	Chat      tgChat    `json:"chat"`
	Text      string    `json:"text"`
	Caption   string    `json:"caption"`
	Photo     []tgPhoto `json:"photo"`
}

type tgUser struct {
	ID int64 `json:"id"`
}

type tgChat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type tgPhoto struct {
	FileID   string `json:"file_id"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	FileSize int    `json:"file_size"`
}

func (b *Bot) getUpdates(ctx context.Context, offset int64) ([]tgUpdate, error) {
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/getUpdates?timeout=25&offset=%d", b.token, offset)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var payload struct {
		OK     bool       `json:"ok"`
		Result []tgUpdate `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	if !payload.OK {
		return nil, fmt.Errorf("telegram api returned ok=false")
	}
	return payload.Result, nil
}

func (b *Bot) reply(ctx context.Context, chatID int64, text string) {
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", b.token)
	form := url.Values{}
	form.Set("chat_id", fmt.Sprintf("%d", chatID))
	form.Set("text", text)
	form.Set("disable_web_page_preview", "true")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := b.client.Do(req)
	if err == nil {
		resp.Body.Close()
	}
}

var (
	urlRegex   = regexp.MustCompile(`https?://[^\s<>"]+`)
	tagRegex   = regexp.MustCompile(`(?:^|\s)#([a-zA-Z0-9_-]{1,32})`)
	spaceRegex = regexp.MustCompile(`(?:^|\s)@([a-zA-Z0-9_-]{1,32})`)
)

func (b *Bot) handleMessage(ctx context.Context, msg *tgMessage) {
	// Strictly require private 1-on-1 DM chats to avoid leaking tokens/private references in groups.
	if msg.From == nil || msg.Chat.Type != "private" {
		return
	}
	tgID := msg.From.ID
	chatID := msg.Chat.ID
	body := strings.TrimSpace(msg.Text)
	if body == "" {
		body = strings.TrimSpace(msg.Caption)
	}

	if strings.HasPrefix(body, "/start") {
		b.reply(ctx, chatID, "Shared Pool Bot\n\n1. Create an API token in Shared Pool Settings.\n2. Link your account: /link sp_live_...\n3. Forward links or photos anytime (use #tags and @space optionally).\n4. Unlink anytime with /unlink.")
		return
	}

	if strings.HasPrefix(body, "/link") {
		parts := strings.Fields(body)
		if len(parts) < 2 {
			b.reply(ctx, chatID, "Usage: /link <your_api_token>")
			return
		}
		hash := auth.HashToken(parts[1])
		u, err := b.queries.GetUserByAPITokenHash(ctx, hash)
		if err != nil {
			b.reply(ctx, chatID, "Invalid API token. Generate one in Settings -> API Tokens.")
			return
		}
		if err := b.queries.LinkTelegramUser(ctx, db.LinkTelegramUserParams{
			ID:             u.ID,
			TelegramUserID: &tgID,
		}); err != nil {
			b.reply(ctx, chatID, "Failed to link account.")
			return
		}
		b.reply(ctx, chatID, fmt.Sprintf("Linked as %s. You can delete your /link message now and forward links or photos anytime!", u.DisplayName))
		return
	}

	user, err := b.queries.GetUserByTelegramID(ctx, &tgID)
	if err != nil {
		b.reply(ctx, chatID, "Not linked yet. Send /link <your_api_token> first.")
		return
	}

	if strings.HasPrefix(body, "/unlink") {
		_ = b.queries.UnlinkTelegramUser(ctx, user.ID)
		b.reply(ctx, chatID, "Unlinked your Telegram account from Shared Pool.")
		return
	}

	if strings.HasPrefix(body, "/spaces") {
		spaces, err := b.queries.ListSpacesForUser(ctx, user.ID)
		if err != nil {
			return
		}
		var sb strings.Builder
		sb.WriteString("Your Spaces (prefix @name to route):\n")
		for _, sp := range spaces {
			sb.WriteString(fmt.Sprintf("- %s (%d)\n", sp.Name, sp.ItemCount))
		}
		b.reply(ctx, chatID, sb.String())
		return
	}

	tags, spaceHint, note := parseMetadata(body)
	spaceID, spaceName, err := b.resolveTargetSpace(ctx, user.ID, spaceHint)
	if err != nil {
		b.reply(ctx, chatID, "Could not resolve target space.")
		return
	}

	// Case 1: Photo attachment
	if len(msg.Photo) > 0 {
		best := msg.Photo[len(msg.Photo)-1]
		rc, err := b.downloadTelegramFile(ctx, best.FileID)
		if err != nil {
			b.reply(ctx, chatID, "Failed to download photo from Telegram.")
			return
		}
		defer rc.Close()

		sid := shortid.New(6)
		stored, err := b.media.SaveImage(sid, rc)
		if err != nil {
			b.reply(ctx, chatID, "Failed to process image.")
			return
		}

		title := "Telegram Photo " + sid
		if note != "" {
			title = truncateRunes(note, 80)
		}

		created, err := b.queries.CreateItem(ctx, db.CreateItemParams{
			ShortID:          sid,
			SpaceID:          spaceID,
			CreatedBy:        user.ID,
			Kind:             "image",
			Domain:           "telegram",
			Title:            title,
			UserNote:         note,
			Tags:             tags,
			MediaPath:        stored.MediaPath,
			ThumbPath:        stored.ThumbPath,
			MediaWidth:       int32(stored.Width),
			MediaHeight:      int32(stored.Height),
			CanvasPlaced:     false,
			CanvasW:          280,
			EnrichmentStatus: "pending",
			RawMeta:          []byte(`{"source":"telegram"}`),
		})
		if err != nil {
			b.media.Delete(stored.MediaPath, stored.ThumbPath)
			b.reply(ctx, chatID, "Failed to save photo.")
			return
		}
		if b.ai != nil {
			b.ai.Wake()
		}
		b.reply(ctx, chatID, fmt.Sprintf("Saved image to %s · pool:%s", spaceName, created.ShortID))
		return
	}

	// Case 2: URL inside text
	foundURL := urlRegex.FindString(body)
	if foundURL == "" {
		b.reply(ctx, chatID, "Send a link or photo to save into Shared Pool.")
		return
	}

	cleanNote := strings.TrimSpace(strings.ReplaceAll(note, foundURL, ""))
	extracted, err := b.extractor.Extract(ctx, foundURL)
	if err != nil {
		b.reply(ctx, chatID, "URL is invalid or blocked.")
		return
	}

	canon := extracted.CanonicalURL
	if existing, err := b.queries.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{
		CreatedBy:    user.ID,
		CanonicalUrl: &canon,
	}); err == nil {
		b.reply(ctx, chatID, fmt.Sprintf("Already saved in %s · pool:%s", existing.SpaceName, existing.ShortID))
		return
	}

	sid := shortid.New(6)
	var mediaPath, thumbPath string
	var mediaW, mediaH int32
	if extracted.ImageURL != "" {
		if rc, err := b.extractor.DownloadImage(ctx, extracted.ImageURL, extracted.URL); err == nil {
			if stored, err := b.media.SaveImage(sid, rc); err == nil {
				mediaPath = stored.MediaPath
				thumbPath = stored.ThumbPath
				mediaW = int32(stored.Width)
				mediaH = int32(stored.Height)
			}
			rc.Close()
		}
	}

	summary := extracted.Summary
	if extracted.Kind == "youtube" {
		summary = ""
	}
	rawMetaBytes, _ := json.Marshal(extracted.RawMeta)
	urlPtr := &extracted.URL
	canonPtr := &extracted.CanonicalURL

	created, err := b.queries.CreateItem(ctx, db.CreateItemParams{
		ShortID:          sid,
		SpaceID:          spaceID,
		CreatedBy:        user.ID,
		Kind:             extracted.Kind,
		Url:              urlPtr,
		CanonicalUrl:     canonPtr,
		Domain:           extracted.Domain,
		Title:            extracted.Title,
		AiSummary:        summary,
		UserNote:         cleanNote,
		Tags:             tags,
		MediaPath:        mediaPath,
		ThumbPath:        thumbPath,
		MediaWidth:       mediaW,
		MediaHeight:      mediaH,
		CanvasPlaced:     false,
		CanvasW:          280,
		EnrichmentStatus: "pending",
		RawMeta:          rawMetaBytes,
	})
	if err != nil {
		b.media.Delete(mediaPath, thumbPath)
		b.reply(ctx, chatID, "Failed to save link.")
		return
	}
	if b.ai != nil {
		b.ai.Wake()
	}
	b.reply(ctx, chatID, fmt.Sprintf("Saved to %s · pool:%s\n%s", spaceName, created.ShortID, created.Title))
}

func (b *Bot) downloadTelegramFile(ctx context.Context, fileID string) (io.ReadCloser, error) {
	infoURL := fmt.Sprintf("https://api.telegram.org/bot%s/getFile?file_id=%s", b.token, url.QueryEscape(fileID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, infoURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var info struct {
		OK     bool `json:"ok"`
		Result struct {
			FilePath string `json:"file_path"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil || !info.OK || info.Result.FilePath == "" {
		return nil, fmt.Errorf("telegram getFile failed")
	}

	dlURL := fmt.Sprintf("https://api.telegram.org/file/bot%s/%s", b.token, info.Result.FilePath)
	dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return nil, err
	}
	dlResp, err := b.client.Do(dlReq)
	if err != nil {
		return nil, err
	}
	if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
		dlResp.Body.Close()
		return nil, fmt.Errorf("file download status %d", dlResp.StatusCode)
	}
	return dlResp.Body, nil
}

func (b *Bot) resolveTargetSpace(ctx context.Context, userID uuid.UUID, hint string) (uuid.UUID, string, error) {
	spaces, err := b.queries.ListSpacesForUser(ctx, userID)
	if err != nil || len(spaces) == 0 {
		return uuid.Nil, "", fmt.Errorf("no spaces")
	}
	if hint != "" {
		lower := strings.ToLower(hint)
		for _, sp := range spaces {
			if strings.Contains(strings.ToLower(sp.Name), lower) {
				if _, wErr := b.queries.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: sp.ID, UserID: userID}); wErr == nil {
					return sp.ID, sp.Name, nil
				}
			}
		}
	}
	inbox, err := b.queries.GetInboxSpace(ctx, userID)
	if err == nil {
		return inbox.ID, inbox.Name, nil
	}
	return spaces[0].ID, spaces[0].Name, nil
}

func parseMetadata(text string) (tags []string, spaceHint string, cleanNote string) {
	seen := map[string]bool{}
	tags = []string{}
	for _, m := range tagRegex.FindAllStringSubmatch(text, -1) {
		t := strings.ToLower(m[1])
		if !seen[t] {
			seen[t] = true
			tags = append(tags, t)
		}
	}
	if m := spaceRegex.FindStringSubmatch(text); len(m) == 2 {
		spaceHint = m[1]
	}
	clean := tagRegex.ReplaceAllString(text, "")
	clean = spaceRegex.ReplaceAllString(clean, "")
	cleanNote = strings.TrimSpace(clean)
	return tags, spaceHint, cleanNote
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}
