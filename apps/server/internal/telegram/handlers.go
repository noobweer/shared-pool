package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/extract"
	"github.com/shared-pool/server/internal/shortid"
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

	cmd, cmdArgs := parseCommand(body)
	if cmd == "/start" || cmd == "/help" {
		b.sendHelpCard(ctx, chatID, tgID)
		return
	}
	if cmd == "/link" {
		b.handleLinkCommand(ctx, chatID, msg.MessageID, tgID, cmdArgs)
		return
	}

	if !b.userLimiter.Allow(tgID) {
		b.sendHTML(ctx, chatID, msg.MessageID, "⏳ <b>Rate limit reached</b> — please wait a few seconds before sending more items.", nil)
		return
	}

	user, err := b.queries.GetUserByTelegramID(ctx, &tgID)
	if err != nil {
		b.sendHTML(ctx, chatID, 0, "<b>Not linked yet</b>\n\nCreate a token in <b>Settings → API Tokens</b> and send:\n<code>/link sp_live_...</code>\n<i>I'll delete your token message automatically.</i>", nil)
		return
	}

	switch cmd {
	case "/unlink":
		_ = b.queries.UnlinkTelegramUser(ctx, user.ID)
		b.sendHTML(ctx, chatID, 0, "🔌 <b>Disconnected</b>\nYour Telegram account has been unlinked from Shared Pool.", nil)
		return
	case "/spaces":
		if spaces, err := b.queries.ListSpacesForUser(ctx, user.ID); err == nil {
			b.sendHTML(ctx, chatID, 0, formatSpacesList(spaces), nil)
		}
		return
	case "/recent":
		if items, err := b.queries.ListItems(ctx, db.ListItemsParams{UserID: user.ID, LimitCount: 5, OffsetCount: 0}); err == nil {
			b.sendHTML(ctx, chatID, 0, formatRecentList(items), nil)
		}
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

	if imageFileID := extractImageFileID(msg); imageFileID != "" {
		b.handlePhotoSave(ctx, msg, user.ID, imageFileID, body, note, tags, targetSpace, writableSpaces)
		return
	}

	foundURL := extractMessageURL(msg, body)
	if foundURL == "" {
		b.sendHTML(ctx, chatID, msg.MessageID, "Send a link or photo to save into <b>Shared Pool</b>, or tap /help.", nil)
		return
	}
	b.handleURLSave(ctx, msg, user.ID, foundURL, note, tags, targetSpace, writableSpaces)
}

func (b *Bot) sendHelpCard(ctx context.Context, chatID, tgID int64) {
	displayName := ""
	if b.queries != nil {
		if u, err := b.queries.GetUserByTelegramID(ctx, &tgID); err == nil {
			displayName = u.DisplayName
		}
	}
	text, kb := formatHelpCard(displayName)
	b.sendHTML(ctx, chatID, 0, text, kb)
}

func (b *Bot) handleLinkCommand(ctx context.Context, chatID, msgID, tgID int64, cmdArgs []string) {
	// Always attempt to delete the user's message immediately so secret tokens never linger in chat.
	deleted := b.deleteMessage(ctx, chatID, msgID)
	if !b.linkLimiter.Allow(tgID) {
		b.sendHTML(ctx, chatID, 0, "⏳ <b>Too many link attempts</b> — please wait a few minutes and try again.", nil)
		return
	}
	if len(cmdArgs) < 1 {
		b.sendHTML(ctx, chatID, 0, "<b>Link your account</b>\n\nSend <code>/link sp_live_...</code> with a token from <b>Settings → API Tokens</b>.\n<i>Your message will be deleted automatically once read.</i>", nil)
		return
	}

	delNote := "🔒 <i>Token message deleted automatically.</i>"
	if !deleted {
		delNote = "⚠️ <i>Please delete your /link message manually.</i>"
	}

	hash := auth.HashToken(cmdArgs[0])
	u, err := b.queries.GetUserByAPITokenHash(ctx, hash)
	if err != nil {
		b.sendHTML(ctx, chatID, 0, "<b>Invalid API token</b>\nGenerate a fresh token in <b>Settings → API Tokens</b>.\n\n"+delNote, nil)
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

	b.sendHTML(ctx, chatID, 0,
		fmt.Sprintf("✅ <b>Connected as %s</b>\n\nForward links, posts, or photos anytime — Gemini will auto-tag and translate notes in the background.\n\n%s",
			html.EscapeString(u.DisplayName), delNote),
		quickNavKeyboard(),
	)
}

func extractImageFileID(msg *tgMessage) string {
	if len(msg.Photo) > 0 {
		return msg.Photo[len(msg.Photo)-1].FileID
	}
	if msg.Document != nil && strings.HasPrefix(strings.ToLower(msg.Document.MimeType), "image/") {
		return msg.Document.FileID
	}
	return ""
}

func (b *Bot) handlePhotoSave(
	ctx context.Context,
	msg *tgMessage,
	userID uuid.UUID,
	fileID, body, note string,
	tags []string,
	targetSpace db.ListWritableSpacesForUserRow,
	writableSpaces []db.ListWritableSpacesForUserRow,
) {
	chatID := msg.Chat.ID
	b.react(ctx, chatID, msg.MessageID, "👀")

	rc, err := b.downloadTelegramFile(ctx, fileID)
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
		CreatedBy:        userID,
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
	kb := buildItemKeyboard(created.ShortID, targetSpace.ID, writableSpaces, b.itemWebURL(created.ShortID))
	b.sendHTML(ctx, chatID, msg.MessageID, card, kb)
}

func (b *Bot) handleURLSave(
	ctx context.Context,
	msg *tgMessage,
	userID uuid.UUID,
	foundURL, note string,
	tags []string,
	targetSpace db.ListWritableSpacesForUserRow,
	writableSpaces []db.ListWritableSpacesForUserRow,
) {
	chatID := msg.Chat.ID
	b.react(ctx, chatID, msg.MessageID, "👀")

	cleanNote := strings.TrimSpace(strings.ReplaceAll(note, foundURL, ""))
	extracted, err := b.extractor.Extract(ctx, foundURL)
	if err != nil {
		b.sendHTML(ctx, chatID, msg.MessageID, "URL is invalid or blocked.", nil)
		return
	}

	canon := extracted.CanonicalURL
	if existing, err := b.queries.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{
		UserID:       userID,
		CanonicalUrl: &canon,
	}); err == nil {
		b.react(ctx, chatID, msg.MessageID, "👌")
		dupIcon, dupInbox := findSpaceVisual(writableSpaces, existing.SpaceID)
		card := formatSavedCard("Already saved in", existing.SpaceName, dupIcon, dupInbox, existing.ShortID, existing.Title, existing.Domain, existing.UserNote, existing.Tags)
		kb := buildItemKeyboard(existing.ShortID, existing.SpaceID, writableSpaces, b.itemWebURL(existing.ShortID))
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
		CreatedBy:        userID,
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
	kb := buildItemKeyboard(created.ShortID, targetSpace.ID, writableSpaces, b.itemWebURL(created.ShortID))
	b.sendHTML(ctx, chatID, msg.MessageID, card, kb)
}
