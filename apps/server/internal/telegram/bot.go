package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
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
	token         string
	apiBase       string
	publicBaseURL string
	queries       *db.Queries
	extractor     *extract.Extractor
	media         *media.Store
	ai            *ai.Service
	client        *http.Client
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

type tgJob struct {
	msg *tgMessage
	cb  *tgCallbackQuery
}

func (b *Bot) Start(ctx context.Context) {
	if b.token == "" {
		slog.Info("telegram bot idle (TELEGRAM_BOT_TOKEN not set)")
		return
	}
	slog.Info("telegram bot polling started")

	// Register slash-command menu & native Menu button on startup (best-effort).
	regCtx, regCancel := context.WithTimeout(ctx, 8*time.Second)
	b.registerCommands(regCtx)
	regCancel()

	jobs := make(chan tgJob, 32)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				if job.msg != nil {
					b.safeHandleMessage(ctx, job.msg)
				} else if job.cb != nil {
					b.safeHandleCallback(ctx, job.cb)
				}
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
				case jobs <- tgJob{msg: u.Message}:
				case <-ctx.Done():
					break loop
				}
			} else if u.CallbackQuery != nil {
				select {
				case jobs <- tgJob{cb: u.CallbackQuery}:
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

type tgUpdate struct {
	UpdateID      int64            `json:"update_id"`
	Message       *tgMessage       `json:"message"`
	CallbackQuery *tgCallbackQuery `json:"callback_query"`
}

type tgCallbackQuery struct {
	ID      string     `json:"id"`
	From    *tgUser    `json:"from"`
	Message *tgMessage `json:"message"`
	Data    string     `json:"data"`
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

type tgInlineButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data,omitempty"`
	URL          string `json:"url,omitempty"`
}

type tgInlineKeyboard struct {
	InlineKeyboard [][]tgInlineButton `json:"inline_keyboard"`
}

type tgBotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

func (b *Bot) postJSON(ctx context.Context, method string, payload any) (bool, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}
	endpoint := fmt.Sprintf("%s/bot%s/%s", b.apiBase, b.token, method)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	var apiResp struct {
		OK          bool   `json:"ok"`
		ErrorCode   int    `json:"error_code"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32*1024)).Decode(&apiResp); err != nil {
		return resp.StatusCode >= 200 && resp.StatusCode < 300, nil
	}
	if !apiResp.OK {
		return false, fmt.Errorf("telegram %s error %d: %s", method, apiResp.ErrorCode, apiResp.Description)
	}
	return true, nil
}

func (b *Bot) registerCommands(ctx context.Context) {
	cmds := []tgBotCommand{
		{Command: "spaces", Description: "List spaces & @slug shortcuts"},
		{Command: "recent", Description: "Show last 5 saved references"},
		{Command: "help", Description: "How to save links, photos & tags"},
		{Command: "link", Description: "Connect account (/link sp_live_...)"},
		{Command: "unlink", Description: "Disconnect this Telegram account"},
	}
	if _, err := b.postJSON(ctx, "setMyCommands", map[string]any{
		"commands": cmds,
		"scope":    map[string]string{"type": "all_private_chats"},
	}); err != nil {
		slog.Warn("telegram setMyCommands failed", "err", b.sanitizeErr(err))
	}
	if _, err := b.postJSON(ctx, "setChatMenuButton", map[string]any{
		"menu_button": map[string]string{"type": "commands"},
	}); err != nil {
		slog.Warn("telegram setChatMenuButton failed", "err", b.sanitizeErr(err))
	}
}

func (b *Bot) getUpdates(ctx context.Context, offset int64) ([]tgUpdate, int, error) {
	allowed := url.QueryEscape(`["message","callback_query"]`)
	endpoint := fmt.Sprintf("%s/bot%s/getUpdates?timeout=25&offset=%d&allowed_updates=%s", b.apiBase, b.token, offset, allowed)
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

func (b *Bot) sendHTML(ctx context.Context, chatID, replyToMsgID int64, htmlText string, markup *tgInlineKeyboard) {
	payload := map[string]any{
		"chat_id":              chatID,
		"text":                 truncateRunes(htmlText, 3900),
		"parse_mode":           "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true},
	}
	if replyToMsgID > 0 {
		payload["reply_parameters"] = map[string]any{
			"message_id":                replyToMsgID,
			"allow_sending_without_reply": true,
		}
	}
	if markup != nil && len(markup.InlineKeyboard) > 0 {
		payload["reply_markup"] = markup
	}
	if _, err := b.postJSON(ctx, "sendMessage", payload); err != nil {
		slog.Warn("telegram sendMessage failed", "err", b.sanitizeErr(err))
	}
}

func (b *Bot) editHTML(ctx context.Context, chatID, msgID int64, htmlText string, markup *tgInlineKeyboard) {
	payload := map[string]any{
		"chat_id":              chatID,
		"message_id":           msgID,
		"text":                 truncateRunes(htmlText, 3900),
		"parse_mode":           "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true},
	}
	if markup != nil {
		payload["reply_markup"] = markup
	} else {
		payload["reply_markup"] = tgInlineKeyboard{InlineKeyboard: [][]tgInlineButton{}}
	}
	if _, err := b.postJSON(ctx, "editMessageText", payload); err != nil {
		// Ignore harmless "message is not modified" responses.
		if !strings.Contains(strings.ToLower(err.Error()), "message is not modified") {
			slog.Warn("telegram editMessageText failed", "err", b.sanitizeErr(err))
		}
	}
}

func (b *Bot) deleteMessage(ctx context.Context, chatID, msgID int64) bool {
	if msgID <= 0 {
		return false
	}
	ok, err := b.postJSON(ctx, "deleteMessage", map[string]any{
		"chat_id":    chatID,
		"message_id": msgID,
	})
	if err != nil {
		slog.Warn("telegram deleteMessage failed", "err", b.sanitizeErr(err))
		return false
	}
	return ok
}

func (b *Bot) react(ctx context.Context, chatID, msgID int64, emoji string) {
	if msgID <= 0 || emoji == "" {
		return
	}
	_, _ = b.postJSON(ctx, "setMessageReaction", map[string]any{
		"chat_id":    chatID,
		"message_id": msgID,
		"reaction": []map[string]string{
			{"type": "emoji", "emoji": emoji},
		},
	})
}

func (b *Bot) answerCallback(ctx context.Context, callbackID, text string) {
	payload := map[string]any{
		"callback_query_id": callbackID,
	}
	if text != "" {
		payload["text"] = truncateRunes(text, 180)
	}
	_, _ = b.postJSON(ctx, "answerCallbackQuery", payload)
}

var (
	urlRegex    = regexp.MustCompile(`https?://[^\s<>"]+`)
	tagRegex    = regexp.MustCompile(`#([\p{L}\p{N}_-]{1,40})`)
	quotedSpace = regexp.MustCompile(`@"([^"]{1,60})"`)
	spaceRegex  = regexp.MustCompile(`@([\p{L}\p{N}_-]{1,40})`)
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

func spaceEmoji(icon string, isInbox bool) string {
	if isInbox {
		return "📥"
	}
	switch strings.ToLower(strings.TrimSpace(icon)) {
	case "smartphone", "mobile":
		return "📱"
	case "monitor", "desktop":
		return "🖥"
	case "bookmark":
		return "🔖"
	case "code":
		return "💻"
	case "folder":
		return "📁"
	case "star":
		return "⭐️"
	case "image":
		return "🖼"
	default:
		return "🗂"
	}
}

func kindEmoji(kind string) string {
	switch kind {
	case "youtube":
		return "▶️"
	case "pinterest":
		return "📌"
	case "x":
		return "𝕏"
	case "reddit":
		return "🟠"
	case "image":
		return "🖼"
	default:
		return "🌐"
	}
}

func formatSavedCard(statusLabel, spaceName, spaceIcon string, isInbox bool, shortID, title, domain, note string, tags []string) string {
	var sb strings.Builder
	emoji := spaceEmoji(spaceIcon, isInbox)
	sb.WriteString(fmt.Sprintf("%s <b>%s %s</b> · <code>pool:%s</code>", emoji, html.EscapeString(statusLabel), html.EscapeString(spaceName), html.EscapeString(shortID)))

	if t := strings.TrimSpace(title); t != "" {
		sb.WriteString("\n\n<b>" + html.EscapeString(truncateRunes(t, 140)) + "</b>")
	}
	if d := strings.TrimSpace(domain); d != "" && d != "telegram" {
		sb.WriteString("\n<i>" + html.EscapeString(d) + "</i>")
	}
	if len(tags) > 0 {
		var tagParts []string
		for _, t := range tags {
			tagParts = append(tagParts, "#"+html.EscapeString(t))
		}
		sb.WriteString("\n" + strings.Join(tagParts, " "))
	}
	if n := strings.TrimSpace(note); n != "" && !strings.EqualFold(n, strings.TrimSpace(title)) {
		sb.WriteString("\n💬 <i>" + html.EscapeString(truncateRunes(n, 200)) + "</i>")
	}
	return sb.String()
}

func (b *Bot) buildItemKeyboard(itemShortID string, currentSpaceID uuid.UUID, spaces []db.ListWritableSpacesForUserRow) *tgInlineKeyboard {
	var rows [][]tgInlineButton

	// Up to 6 writable spaces arranged neatly in 2 columns for 1-tap refiling.
	var spaceRow []tgInlineButton
	shown := 0
	for _, sp := range spaces {
		if shown >= 6 {
			break
		}
		prefix := spaceEmoji(sp.Icon, sp.IsInbox) + " "
		if sp.ID == currentSpaceID {
			prefix = "✓ "
		}
		label := prefix + truncateRunes(sp.Name, 16)
		cbData := fmt.Sprintf("mv:%s:%s", itemShortID, sp.ShortID)
		if len(cbData) > 64 {
			continue
		}
		spaceRow = append(spaceRow, tgInlineButton{
			Text:         label,
			CallbackData: cbData,
		})
		shown++
		if len(spaceRow) == 2 {
			rows = append(rows, spaceRow)
			spaceRow = nil
		}
	}
	if len(spaceRow) > 0 {
		rows = append(rows, spaceRow)
	}

	// Bottom utility row: optional HTTPS "Open in Pool" + 1-tap Undo/Delete.
	var actionRow []tgInlineButton
	if webURL := b.itemWebURL(itemShortID); webURL != "" {
		actionRow = append(actionRow, tgInlineButton{
			Text: "↗ Open in Pool",
			URL:  webURL,
		})
	}
	actionRow = append(actionRow, tgInlineButton{
		Text:         "🗑 Delete",
		CallbackData: "del:" + itemShortID,
	})
	rows = append(rows, actionRow)

	return &tgInlineKeyboard{InlineKeyboard: rows}
}

func (b *Bot) formatSpacesHTML(ctx context.Context, userID uuid.UUID) (string, error) {
	spaces, err := b.queries.ListSpacesForUser(ctx, userID)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.WriteString("<b>Your Spaces</b>\n<i>Tap any slug to copy, or use buttons after saving:</i>\n")
	for _, sp := range spaces {
		sb.WriteString(fmt.Sprintf("\n%s <b>%s</b> · %d  <code>@%s</code>",
			spaceEmoji(sp.Icon, sp.IsInbox),
			html.EscapeString(sp.Name),
			sp.ItemCount,
			html.EscapeString(spaceSlug(sp.Name)),
		))
	}
	return sb.String(), nil
}

func (b *Bot) formatRecentHTML(ctx context.Context, userID uuid.UUID) (string, error) {
	items, err := b.queries.ListItems(ctx, db.ListItemsParams{
		UserID:      userID,
		LimitCount:  5,
		OffsetCount: 0,
	})
	if err != nil {
		return "", err
	}
	if len(items) == 0 {
		return "<b>Recent saves</b>\n\n<i>Nothing saved yet. Forward a link or photo anytime!</i>", nil
	}
	var sb strings.Builder
	sb.WriteString("<b>Recent saves</b>\n<i>Tap a tag to copy for MCP agents:</i>")
	for _, it := range items {
		title := truncateRunes(it.Title, 60)
		meta := fmt.Sprintf("<code>pool:%s</code> · %s", html.EscapeString(it.ShortID), html.EscapeString(it.SpaceName))
		if it.Domain != "" && it.Domain != "telegram" {
			meta += " · " + html.EscapeString(it.Domain)
		}
		sb.WriteString(fmt.Sprintf("\n\n%s <b>%s</b>\n%s", kindEmoji(it.Kind), html.EscapeString(title), meta))
	}
	return sb.String(), nil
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
		b.sendHelpCard(ctx, chatID, tgID)
		return
	}

	if cmd == "/link" {
		// Always attempt to delete the user's message immediately so secret tokens never linger in chat.
		deleted := b.deleteMessage(ctx, chatID, msg.MessageID)
		if len(cmdArgs) < 1 {
			b.sendHTML(ctx, chatID, 0, "<b>Link your account</b>\n\nSend <code>/link sp_live_...</code> with a token from <b>Settings → API Tokens</b>.\n<i>Your message will be deleted automatically once read.</i>", nil)
			return
		}
		hash := auth.HashToken(cmdArgs[0])
		u, err := b.queries.GetUserByAPITokenHash(ctx, hash)
		if err != nil {
			note := "🔒 <i>Your message was deleted automatically.</i>"
			if !deleted {
				note = "⚠️ <i>Please delete your /link message manually.</i>"
			}
			b.sendHTML(ctx, chatID, 0, "<b>Invalid API token</b>\nGenerate a fresh token in <b>Settings → API Tokens</b>.\n\n"+note, nil)
			return
		}
		if err := b.queries.LinkTelegramUser(ctx, db.LinkTelegramUserParams{
			ID:             u.ID,
			TelegramUserID: &tgID,
		}); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				b.sendHTML(ctx, chatID, 0, "This Telegram account is already linked to another Shared Pool user. Send /unlink first.", nil)
				return
			}
			b.sendHTML(ctx, chatID, 0, "Failed to link account. Please try again.", nil)
			return
		}
		delNote := "🔒 <i>Token message deleted automatically.</i>"
		if !deleted {
			delNote = "⚠️ <i>Please delete your /link message manually.</i>"
		}
		kb := &tgInlineKeyboard{
			InlineKeyboard: [][]tgInlineButton{
				{
					{Text: "📂 Spaces", CallbackData: "nav:spaces"},
					{Text: "🕒 Recent", CallbackData: "nav:recent"},
				},
			},
		}
		b.sendHTML(ctx, chatID, 0,
			fmt.Sprintf("✅ <b>Connected as %s</b>\n\nForward links, posts, or photos anytime — Gemini will auto-tag and translate notes in the background.\n\n%s",
				html.EscapeString(u.DisplayName), delNote),
			kb,
		)
		return
	}

	user, err := b.queries.GetUserByTelegramID(ctx, &tgID)
	if err != nil {
		b.sendHTML(ctx, chatID, 0, "<b>Not linked yet</b>\n\nCreate a token in <b>Settings → API Tokens</b> and send:\n<code>/link sp_live_...</code>\n<i>I'll delete your token message automatically.</i>", nil)
		return
	}

	if cmd == "/unlink" {
		_ = b.queries.UnlinkTelegramUser(ctx, user.ID)
		b.sendHTML(ctx, chatID, 0, "🔌 <b>Disconnected</b>\nYour Telegram account has been unlinked from Shared Pool.", nil)
		return
	}

	if cmd == "/spaces" {
		text, err := b.formatSpacesHTML(ctx, user.ID)
		if err != nil {
			return
		}
		b.sendHTML(ctx, chatID, 0, text, nil)
		return
	}

	if cmd == "/recent" {
		text, err := b.formatRecentHTML(ctx, user.ID)
		if err != nil {
			return
		}
		b.sendHTML(ctx, chatID, 0, text, nil)
		return
	}

	tags, spaceCandidates, rawNote := parseMetadata(body)
	writableSpaces, err := b.queries.ListWritableSpacesForUser(ctx, user.ID)
	if err != nil || len(writableSpaces) == 0 {
		b.sendHTML(ctx, chatID, msg.MessageID, "Could not resolve target space.", nil)
		return
	}
	targetSpace, matchedToken := matchTargetSpace(writableSpaces, spaceCandidates)
	note := stripMatchedSpaceToken(rawNote, matchedToken)

	// Case 1: Photo or uncompressed image document attachment
	imageFileID := ""
	if len(msg.Photo) > 0 {
		imageFileID = msg.Photo[len(msg.Photo)-1].FileID
	} else if msg.Document != nil && strings.HasPrefix(strings.ToLower(msg.Document.MimeType), "image/") {
		imageFileID = msg.Document.FileID
	}

	if imageFileID != "" {
		b.react(ctx, chatID, msg.MessageID, "👀")
		rc, err := b.downloadTelegramFile(ctx, imageFileID)
		if err != nil {
			b.sendHTML(ctx, chatID, msg.MessageID, "Failed to download photo from Telegram.", nil)
			return
		}
		defer rc.Close()

		sid := shortid.New(6)
		stored, err := b.media.SaveImage(sid, rc)
		if err != nil {
			b.sendHTML(ctx, chatID, msg.MessageID, "Failed to process image.", nil)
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
			SpaceID:          targetSpace.ID,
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
			b.sendHTML(ctx, chatID, msg.MessageID, "Failed to save photo.", nil)
			return
		}
		if b.ai != nil {
			b.ai.Wake()
		}
		b.react(ctx, chatID, msg.MessageID, "⚡")
		card := formatSavedCard("Saved image to", targetSpace.Name, targetSpace.Icon, targetSpace.IsInbox, created.ShortID, created.Title, "", note, tags)
		kb := b.buildItemKeyboard(created.ShortID, targetSpace.ID, writableSpaces)
		b.sendHTML(ctx, chatID, msg.MessageID, card, kb)
		return
	}

	// Case 2: URL inside text or forwarded text_link entity
	foundURL := extractMessageURL(msg, body)
	if foundURL == "" {
		b.sendHTML(ctx, chatID, msg.MessageID, "Send a link or photo to save into <b>Shared Pool</b>, or tap /help.", nil)
		return
	}

	b.react(ctx, chatID, msg.MessageID, "👀")
	cleanNote := strings.TrimSpace(strings.ReplaceAll(note, foundURL, ""))
	extracted, err := b.extractor.Extract(ctx, foundURL)
	if err != nil {
		b.sendHTML(ctx, chatID, msg.MessageID, "URL is invalid or blocked.", nil)
		return
	}

	canon := extracted.CanonicalURL
	if existing, err := b.queries.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{
		UserID:       user.ID,
		CanonicalUrl: &canon,
	}); err == nil {
		b.react(ctx, chatID, msg.MessageID, "👌")
		dupIcon, dupInbox := findSpaceVisual(writableSpaces, existing.SpaceID)
		card := formatSavedCard("Already saved in", existing.SpaceName, dupIcon, dupInbox, existing.ShortID, existing.Title, existing.Domain, existing.UserNote, existing.Tags)
		kb := b.buildItemKeyboard(existing.ShortID, existing.SpaceID, writableSpaces)
		b.sendHTML(ctx, chatID, msg.MessageID, card, kb)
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
		SpaceID:          targetSpace.ID,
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
		b.sendHTML(ctx, chatID, msg.MessageID, "Failed to save link.", nil)
		return
	}
	if b.ai != nil {
		b.ai.Wake()
	}
	b.react(ctx, chatID, msg.MessageID, "⚡")
	card := formatSavedCard("Saved to", targetSpace.Name, targetSpace.Icon, targetSpace.IsInbox, created.ShortID, created.Title, created.Domain, cleanNote, tags)
	kb := b.buildItemKeyboard(created.ShortID, targetSpace.ID, writableSpaces)
	b.sendHTML(ctx, chatID, msg.MessageID, card, kb)
}

func (b *Bot) sendHelpCard(ctx context.Context, chatID, tgID int64) {
	var linkedUser *db.User
	if b.queries != nil {
		if u, err := b.queries.GetUserByTelegramID(ctx, &tgID); err == nil {
			linkedUser = &u
		}
	}

	var sb strings.Builder
	sb.WriteString("<b>Shared Pool Bot</b>\n")
	if linkedUser != nil {
		sb.WriteString(fmt.Sprintf("✅ Connected as <b>%s</b>\n\n", html.EscapeString(linkedUser.DisplayName)))
	} else {
		sb.WriteString("1. Create a token in <b>Settings → API Tokens</b>\n")
		sb.WriteString("2. Send <code>/link sp_live_...</code> <i>(auto-deleted)</i>\n\n")
	}
	sb.WriteString("<b>How to save</b>\n")
	sb.WriteString("• Forward any link, X/Reddit/Pinterest post, or photo\n")
	sb.WriteString("• Add <code>#tags</code> and optional <code>@space</code> (e.g. <code>@desktop-design</code> or <code>@\"Desktop Design\"</code>)\n")
	sb.WriteString("• Tap any <code>pool:xxxxxx</code> tag to copy it for AI agents\n")
	sb.WriteString("• Re-file in 1 tap using the buttons under every saved card\n\n")
	sb.WriteString("<b>Commands</b>\n")
	sb.WriteString("/spaces · /recent · /unlink · /help")

	var kb *tgInlineKeyboard
	if linkedUser != nil {
		kb = &tgInlineKeyboard{
			InlineKeyboard: [][]tgInlineButton{
				{
					{Text: "📂 Spaces", CallbackData: "nav:spaces"},
					{Text: "🕒 Recent", CallbackData: "nav:recent"},
				},
			},
		}
	}
	b.sendHTML(ctx, chatID, 0, sb.String(), kb)
}

func (b *Bot) handleCallbackQuery(ctx context.Context, cb *tgCallbackQuery) {
	if cb == nil || cb.From == nil || cb.Message == nil || cb.Message.Chat.Type != "private" {
		return
	}
	chatID := cb.Message.Chat.ID
	msgID := cb.Message.MessageID
	tgID := cb.From.ID

	if b.queries == nil {
		b.answerCallback(ctx, cb.ID, "Unavailable")
		return
	}

	user, err := b.queries.GetUserByTelegramID(ctx, &tgID)
	if err != nil {
		b.answerCallback(ctx, cb.ID, "Link your account first with /link")
		return
	}

	parts := strings.Split(cb.Data, ":")
	if len(parts) < 2 {
		b.answerCallback(ctx, cb.ID, "")
		return
	}

	switch parts[0] {
	case "nav":
		switch parts[1] {
		case "spaces":
			text, err := b.formatSpacesHTML(ctx, user.ID)
			if err != nil {
				b.answerCallback(ctx, cb.ID, "Failed to load spaces")
				return
			}
			b.answerCallback(ctx, cb.ID, "")
			b.sendHTML(ctx, chatID, 0, text, nil)
		case "recent":
			text, err := b.formatRecentHTML(ctx, user.ID)
			if err != nil {
				b.answerCallback(ctx, cb.ID, "Failed to load recent items")
				return
			}
			b.answerCallback(ctx, cb.ID, "")
			b.sendHTML(ctx, chatID, 0, text, nil)
		default:
			b.answerCallback(ctx, cb.ID, "")
		}

	case "mv":
		if len(parts) != 3 {
			b.answerCallback(ctx, cb.ID, "Invalid action")
			return
		}
		itemShortID, spaceShortID := parts[1], parts[2]
		item, err := b.queries.GetItemByShortIDForUser(ctx, db.GetItemByShortIDForUserParams{
			ShortID: itemShortID,
			UserID:  user.ID,
		})
		if err != nil {
			b.answerCallback(ctx, cb.ID, "Item no longer exists")
			return
		}
		if _, err := b.queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{
			ID:     item.ID,
			UserID: user.ID,
		}); err != nil {
			b.answerCallback(ctx, cb.ID, "No permission to move this item")
			return
		}

		spaces, err := b.queries.ListWritableSpacesForUser(ctx, user.ID)
		if err != nil {
			b.answerCallback(ctx, cb.ID, "Could not load spaces")
			return
		}
		var target *db.ListWritableSpacesForUserRow
		for i := range spaces {
			if spaces[i].ShortID == spaceShortID {
				target = &spaces[i]
				break
			}
		}
		if target == nil {
			b.answerCallback(ctx, cb.ID, "Target space not found")
			return
		}
		if item.SpaceID == target.ID {
			b.answerCallback(ctx, cb.ID, "Already in "+target.Name)
			return
		}

		if _, err := b.queries.MoveItemToSpaceAndSection(ctx, db.MoveItemToSpaceAndSectionParams{
			ID:           item.ID,
			SpaceID:      target.ID,
			SectionID:    uuid.NullUUID{},
			CanvasPlaced: false,
		}); err != nil {
			b.answerCallback(ctx, cb.ID, "Failed to move item")
			return
		}

		card := formatSavedCard("Moved to", target.Name, target.Icon, target.IsInbox, item.ShortID, item.Title, item.Domain, item.UserNote, item.Tags)
		kb := b.buildItemKeyboard(item.ShortID, target.ID, spaces)
		b.editHTML(ctx, chatID, msgID, card, kb)
		b.answerCallback(ctx, cb.ID, "Moved to "+target.Name)

	case "del":
		itemShortID := parts[1]
		item, err := b.queries.GetItemByShortIDForUser(ctx, db.GetItemByShortIDForUserParams{
			ShortID: itemShortID,
			UserID:  user.ID,
		})
		if err != nil {
			b.answerCallback(ctx, cb.ID, "Already deleted")
			b.editHTML(ctx, chatID, msgID, fmt.Sprintf("🗑 <b>Removed</b> · <code>pool:%s</code>", html.EscapeString(itemShortID)), nil)
			return
		}
		writable, err := b.queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{
			ID:     item.ID,
			UserID: user.ID,
		})
		if err != nil {
			b.answerCallback(ctx, cb.ID, "No permission to delete")
			return
		}
		if err := b.queries.DeleteItemScoped(ctx, db.DeleteItemScopedParams{
			ID:      writable.ID,
			SpaceID: writable.SpaceID,
		}); err != nil {
			b.answerCallback(ctx, cb.ID, "Delete failed")
			return
		}
		if b.media != nil {
			b.media.Delete(writable.MediaPath, writable.ThumbPath)
		}
		b.editHTML(ctx, chatID, msgID, fmt.Sprintf("🗑 <b>Removed</b> · <code>pool:%s</code>\n<i>%s</i>", html.EscapeString(item.ShortID), html.EscapeString(truncateRunes(item.Title, 100))), nil)
		b.answerCallback(ctx, cb.ID, "Removed from Shared Pool")

	default:
		b.answerCallback(ctx, cb.ID, "")
	}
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

func findSpaceVisual(spaces []db.ListWritableSpacesForUserRow, id uuid.UUID) (icon string, isInbox bool) {
	for _, sp := range spaces {
		if sp.ID == id {
			return sp.Icon, sp.IsInbox
		}
	}
	return "", false
}

func matchTargetSpace(spaces []db.ListWritableSpacesForUserRow, candidates []spaceCandidate) (db.ListWritableSpacesForUserRow, string) {
	for _, cand := range candidates {
		normHint := normalizeSpaceHint(cand.value)
		if normHint == "" {
			continue
		}
		// 1. Exact normalized match or short_id match first
		for _, sp := range spaces {
			if normalizeSpaceHint(sp.Name) == normHint || strings.EqualFold(sp.ShortID, cand.value) {
				return sp, cand.rawToken
			}
		}
		// 2. Prefix match (e.g. @mobile -> "Mobile Design", @desktop -> "Desktop Design", min 3 runes)
		if len([]rune(normHint)) >= 3 {
			for _, sp := range spaces {
				if strings.HasPrefix(normalizeSpaceHint(sp.Name), normHint) {
					return sp, cand.rawToken
				}
			}
		}
	}

	for _, sp := range spaces {
		if sp.IsInbox {
			return sp, ""
		}
	}
	return spaces[0], ""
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
