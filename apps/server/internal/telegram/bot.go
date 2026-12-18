package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shared-pool/server/internal/ai"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/extract"
	"github.com/shared-pool/server/internal/media"
	"github.com/shared-pool/server/internal/shortid"
)

const defaultTelegramAPI = "https://api.telegram.org"

type Bot struct {
	token     string
	apiBase   string
	queries   *db.Queries
	extractor *extract.Extractor
	media     *media.Store
	ai        *ai.Service
	client    *http.Client
}

func New(token string, q *db.Queries, ext *extract.Extractor, m *media.Store, aiSvc *ai.Service) *Bot {
	return &Bot{
		token:     strings.TrimSpace(token),
		apiBase:   defaultTelegramAPI,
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
	if b.token == "" {
		return err.Error()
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
				b.safeHandleMessage(ctx, msg)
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

type tgUpdate struct {
	UpdateID int64      `json:"update_id"`
	Message  *tgMessage `json:"message"`
}

type tgEntity struct {
	Type   string `json:"type"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
	URL    string `json:"url,omitempty"`
}

type tgDocument struct {
	FileID   string `json:"file_id"`
	FileName string `json:"file_name"`
	MimeType string `json:"mime_type"`
	FileSize int    `json:"file_size"`
}

type tgMessage struct {
	MessageID       int64       `json:"message_id"`
	From            *tgUser     `json:"from"`
	Chat            tgChat      `json:"chat"`
	Text            string      `json:"text"`
	Caption         string      `json:"caption"`
	Entities        []tgEntity  `json:"entities"`
	CaptionEntities []tgEntity  `json:"caption_entities"`
	Photo           []tgPhoto   `json:"photo"`
	Document        *tgDocument `json:"document"`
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

func (b *Bot) getUpdates(ctx context.Context, offset int64) ([]tgUpdate, int, error) {
	endpoint := fmt.Sprintf("%s/bot%s/getUpdates?timeout=25&offset=%d", b.apiBase, b.token, offset)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, err
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	var payload struct {
		OK          bool       `json:"ok"`
		ErrorCode   int        `json:"error_code"`
		Description string     `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
		Result []tgUpdate `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, 0, fmt.Errorf("status %d decode failed: %w", resp.StatusCode, err)
	}
	if !payload.OK {
		return nil, payload.Parameters.RetryAfter, fmt.Errorf("telegram api error %d: %s", payload.ErrorCode, payload.Description)
	}
	return payload.Result, 0, nil
}

func (b *Bot) reply(ctx context.Context, chatID int64, text string) {
	endpoint := fmt.Sprintf("%s/bot%s/sendMessage", b.apiBase, b.token)
	form := url.Values{}
	form.Set("chat_id", fmt.Sprintf("%d", chatID))
	form.Set("text", truncateRunes(text, 3900))
	form.Set("disable_web_page_preview", "true")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := b.client.Do(req)
	if err != nil {
		slog.Warn("telegram reply failed", "err", b.sanitizeErr(err))
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8192))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		slog.Warn("telegram reply non-2xx", "status", resp.StatusCode)
	}
}

var (
	urlRegex    = regexp.MustCompile(`https?://[^\s<>"]+`)
	tagRegex    = regexp.MustCompile(`(?:^|\s)#([\p{L}\p{N}_-]{1,32})`)
	quotedSpace = regexp.MustCompile(`(?:^|\s)@"([^"]{1,64})"`)
	spaceRegex  = regexp.MustCompile(`(?:^|\s)@([\p{L}\p{N}_-]{1,48})`)
)

func parseCommand(body string) (cmd string, args []string) {
	fields := strings.Fields(body)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return "", nil
	}
	rawCmd := fields[0]
	if at := strings.IndexByte(rawCmd, '@'); at > 0 {
		rawCmd = rawCmd[:at]
	}
	return strings.ToLower(rawCmd), fields[1:]
}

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

	cmd, cmdArgs := parseCommand(body)
	if cmd == "/start" || cmd == "/help" {
		b.reply(ctx, chatID, "Shared Pool Bot\n\n1. Create an API token in Shared Pool Settings.\n2. Link your account: /link sp_live_...\n3. Forward links, posts, or photos anytime.\n   Optional: #tags and @space (e.g. @desktop-design or @\"Desktop Design\").\n4. Commands: /spaces, /unlink, /help.")
		return
	}

	if cmd == "/link" {
		if len(cmdArgs) < 1 {
			b.reply(ctx, chatID, "Usage: /link <your_api_token>")
			return
		}
		hash := auth.HashToken(cmdArgs[0])
		u, err := b.queries.GetUserByAPITokenHash(ctx, hash)
		if err != nil {
			b.reply(ctx, chatID, "Invalid API token. Generate one in Settings -> API Tokens.")
			return
		}
		if err := b.queries.LinkTelegramUser(ctx, db.LinkTelegramUserParams{
			ID:             u.ID,
			TelegramUserID: &tgID,
		}); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				b.reply(ctx, chatID, "This Telegram account is already linked to another Shared Pool user. Send /unlink first.")
				return
			}
			b.reply(ctx, chatID, "Failed to link account.")
			return
		}
		b.reply(ctx, chatID, fmt.Sprintf("Linked as %s. Delete your /link message and forward links or photos anytime!", u.DisplayName))
		return
	}

	user, err := b.queries.GetUserByTelegramID(ctx, &tgID)
	if err != nil {
		b.reply(ctx, chatID, "Not linked yet. Send /link <your_api_token> first.")
		return
	}

	if cmd == "/unlink" {
		_ = b.queries.UnlinkTelegramUser(ctx, user.ID)
		b.reply(ctx, chatID, "Unlinked your Telegram account from Shared Pool.")
		return
	}

	if cmd == "/spaces" {
		spaces, err := b.queries.ListSpacesForUser(ctx, user.ID)
		if err != nil {
			return
		}
		var sb strings.Builder
		sb.WriteString("Your Spaces (use @slug to route):\n")
		for _, sp := range spaces {
			sb.WriteString(fmt.Sprintf("- %s (@%s) · %d\n", sp.Name, spaceSlug(sp.Name), sp.ItemCount))
		}
		b.reply(ctx, chatID, sb.String())
		return
	}

	tags, spaceCandidates, rawNote := parseMetadata(body)
	spaceID, spaceName, matchedToken, err := b.resolveTargetSpace(ctx, user.ID, spaceCandidates)
	if err != nil {
		b.reply(ctx, chatID, "Could not resolve target space.")
		return
	}
	note := stripMatchedSpaceToken(rawNote, matchedToken)

	// Case 1: Photo or uncompressed image document attachment
	imageFileID := ""
	if len(msg.Photo) > 0 {
		imageFileID = msg.Photo[len(msg.Photo)-1].FileID
	} else if msg.Document != nil && strings.HasPrefix(strings.ToLower(msg.Document.MimeType), "image/") {
		imageFileID = msg.Document.FileID
	}

	if imageFileID != "" {
		rc, err := b.downloadTelegramFile(ctx, imageFileID)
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

		// Preserve any URL included in the caption as well!
		var urlPtr, canonPtr *string
		if capURL := extractMessageURL(msg, body); capURL != "" {
			if norm, canon, _, uErr := extract.CanonicalizeURL(capURL); uErr == nil {
				urlPtr = &norm
				canonPtr = &canon
			}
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
			Url:              urlPtr,
			CanonicalUrl:     canonPtr,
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

	// Case 2: URL inside text or forwarded text_link entity
	foundURL := extractMessageURL(msg, body)
	if foundURL == "" {
		b.reply(ctx, chatID, "Send a link or photo to save into Shared Pool (or /help).")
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
		UserID:       user.ID,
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
	infoURL := fmt.Sprintf("%s/bot%s/getFile?file_id=%s", b.apiBase, b.token, url.QueryEscape(fileID))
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
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info); err != nil || !info.OK || info.Result.FilePath == "" {
		return nil, fmt.Errorf("telegram getFile failed")
	}

	dlURL := fmt.Sprintf("%s/file/bot%s/%s", b.apiBase, b.token, info.Result.FilePath)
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

type spaceCandidate struct {
	rawToken string
	value    string
}

func spaceSlug(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.ReplaceAll(s, "_", "-")
	fields := strings.Fields(s)
	return strings.Join(fields, "-")
}

func normalizeSpaceHint(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "_", " ")
	s = strings.ReplaceAll(s, "-", " ")
	return strings.Join(strings.Fields(s), " ")
}

func (b *Bot) resolveTargetSpace(ctx context.Context, userID uuid.UUID, candidates []spaceCandidate) (uuid.UUID, string, string, error) {
	spaces, err := b.queries.ListWritableSpacesForUser(ctx, userID)
	if err != nil || len(spaces) == 0 {
		return uuid.Nil, "", "", fmt.Errorf("no writable spaces")
	}

	for _, cand := range candidates {
		normHint := normalizeSpaceHint(cand.value)
		if normHint == "" {
			continue
		}
		// 1. Exact normalized match or short_id match first
		for _, sp := range spaces {
			if normalizeSpaceHint(sp.Name) == normHint || strings.EqualFold(sp.ShortID, cand.value) {
				return sp.ID, sp.Name, cand.rawToken, nil
			}
		}
		// 2. Prefix match (e.g. @mobile -> "Mobile Design", @desktop -> "Desktop Design", min 3 runes)
		if len([]rune(normHint)) >= 3 {
			for _, sp := range spaces {
				if strings.HasPrefix(normalizeSpaceHint(sp.Name), normHint) {
					return sp.ID, sp.Name, cand.rawToken, nil
				}
			}
		}
	}

	for _, sp := range spaces {
		if sp.IsInbox {
			return sp.ID, sp.Name, "", nil
		}
	}
	return spaces[0].ID, spaces[0].Name, "", nil
}

// extractMessageURL extracts URLs from Telegram text_link entities (forwarded hyperlinked posts),
// url entities (UTF-16 offsets), or falls back to regex with trailing punctuation trimmed.
func extractMessageURL(msg *tgMessage, body string) string {
	if msg != nil {
		// Prefer explicit text_link entities (common in forwarded channel posts)
		for _, ent := range append(msg.Entities, msg.CaptionEntities...) {
			if ent.Type == "text_link" && (strings.HasPrefix(ent.URL, "http://") || strings.HasPrefix(ent.URL, "https://")) {
				return trimURLPunctuation(ent.URL)
			}
		}
		// Next check explicit url entities using UTF-16 code units (Telegram entity spec)
		if u := extractEntityURL(msg.Text, msg.Entities); u != "" {
			return u
		}
		if u := extractEntityURL(msg.Caption, msg.CaptionEntities); u != "" {
			return u
		}
	}
	if raw := urlRegex.FindString(body); raw != "" {
		return trimURLPunctuation(raw)
	}
	return ""
}

func extractEntityURL(src string, entities []tgEntity) string {
	if src == "" || len(entities) == 0 {
		return ""
	}
	u16 := utf16.Encode([]rune(src))
	for _, ent := range entities {
		if ent.Type != "url" || ent.Offset < 0 || ent.Length <= 0 {
			continue
		}
		end := ent.Offset + ent.Length
		if end > len(u16) {
			continue
		}
		s := string(utf16.Decode(u16[ent.Offset:end]))
		if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
			return trimURLPunctuation(s)
		}
	}
	return ""
}

func trimURLPunctuation(u string) string {
	for len(u) > 0 {
		last := u[len(u)-1]
		switch last {
		case '.', ',', ';', ':', '!', '?', '\'', '"':
			u = u[:len(u)-1]
		case ')':
			if strings.Count(u, ")") > strings.Count(u, "(") {
				u = u[:len(u)-1]
			} else {
				return u
			}
		case ']':
			if strings.Count(u, "]") > strings.Count(u, "[") {
				u = u[:len(u)-1]
			} else {
				return u
			}
		default:
			return u
		}
	}
	return u
}

func parseMetadata(text string) (tags []string, spaceCandidates []spaceCandidate, noteWithoutTags string) {
	seen := map[string]bool{}
	tags = []string{}
	for _, m := range tagRegex.FindAllStringSubmatch(text, -1) {
		t := strings.ToLower(m[1])
		if !seen[t] {
			seen[t] = true
			tags = append(tags, t)
		}
	}
	for _, m := range quotedSpace.FindAllStringSubmatch(text, -1) {
		spaceCandidates = append(spaceCandidates, spaceCandidate{
			rawToken: `@"` + m[1] + `"`,
			value:    strings.TrimSpace(m[1]),
		})
	}
	for _, m := range spaceRegex.FindAllStringSubmatch(text, -1) {
		spaceCandidates = append(spaceCandidates, spaceCandidate{
			rawToken: "@" + m[1],
			value:    m[1],
		})
	}
	clean := tagRegex.ReplaceAllString(text, " ")
	noteWithoutTags = strings.TrimSpace(strings.Join(strings.Fields(clean), " "))
	return tags, spaceCandidates, noteWithoutTags
}

func stripMatchedSpaceToken(note, matchedToken string) string {
	if matchedToken == "" {
		return note
	}
	cleaned := strings.Replace(note, matchedToken, " ", 1)
	return strings.TrimSpace(strings.Join(strings.Fields(cleaned), " "))
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}
