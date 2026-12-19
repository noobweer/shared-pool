package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/pool"
)

func (b *Bot) handleMessage(ctx context.Context, msg *tgMessage) {
	// Strictly require private 1-on-1 DM chats to avoid leaking tokens or private references in groups.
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
		b.sendHTML(ctx, chatID, msg.MessageID, "Rate limit reached — try again in a few seconds.", nil)
		return
	}

	user, err := b.queries.GetUserByTelegramID(ctx, &tgID)
	if err != nil {
		b.sendHTML(ctx, chatID, 0, "Not connected. Send <code>/link sp_live_...</code> with an API token from Settings.", nil)
		return
	}

	switch cmd {
	case "/unlink":
		if err := b.queries.UnlinkTelegramUser(ctx, user.ID); err != nil {
			b.sendHTML(ctx, chatID, 0, "Failed to disconnect account. Please try again.", nil)
			return
		}
		b.sendHTML(ctx, chatID, 0, "Disconnected from Shared Pool.", nil)
		return
	case "/spaces":
		spaces, err := b.queries.ListSpacesForUser(ctx, user.ID)
		if err != nil {
			b.sendHTML(ctx, chatID, 0, "Could not load spaces.", nil)
			return
		}
		b.sendHTML(ctx, chatID, 0, formatSpacesList(spaces), nil)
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
		b.handlePhotoSave(ctx, msg, user.ID, imageFileID, body, note, tags, targetSpace)
		return
	}

	foundURL := extractMessageURL(msg, body)
	if foundURL == "" {
		b.sendHTML(ctx, chatID, msg.MessageID, "Forward a link or image to save it.", nil)
		return
	}
	b.handleURLSave(ctx, msg, user.ID, foundURL, note, tags, targetSpace)
}

func (b *Bot) sendHelpCard(ctx context.Context, chatID, tgID int64) {
	displayName := ""
	if b.queries != nil {
		if u, err := b.queries.GetUserByTelegramID(ctx, &tgID); err == nil {
			displayName = u.DisplayName
		}
	}
	b.sendHTML(ctx, chatID, 0, formatHelpCard(displayName), nil)
}

func (b *Bot) handleLinkCommand(ctx context.Context, chatID, msgID, tgID int64, cmdArgs []string) {
	// Always delete the user's message immediately so secret tokens never linger in chat history.
	deleted := b.deleteMessage(ctx, chatID, msgID)
	if !b.linkLimiter.Allow(tgID) {
		b.sendHTML(ctx, chatID, 0, "Too many link attempts — please wait a few minutes.", nil)
		return
	}
	if len(cmdArgs) < 1 {
		b.sendHTML(ctx, chatID, 0, "Send <code>/link sp_live_...</code> with a token from Settings.\n<i>Your message will be deleted automatically.</i>", nil)
		return
	}

	delNote := "<i>Token message removed.</i>"
	if !deleted {
		delNote = "<i>Please delete your /link message manually.</i>"
	}

	hash := auth.HashToken(cmdArgs[0])
	u, err := b.queries.GetUserByAPITokenHash(ctx, hash)
	if err != nil {
		b.sendHTML(ctx, chatID, 0, "Invalid API token.\n"+delNote, nil)
		return
	}
	if err := b.queries.LinkTelegramUser(ctx, db.LinkTelegramUserParams{
		ID:             u.ID,
		TelegramUserID: &tgID,
	}); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			b.sendHTML(ctx, chatID, 0, "This Telegram account is already linked to another user. Send /unlink first.", nil)
			return
		}
		b.sendHTML(ctx, chatID, 0, "Failed to link account. Please try again.", nil)
		return
	}

	b.sendHTML(ctx, chatID, 0,
		fmt.Sprintf("Connected as <b>%s</b>. Forward links or images anytime.\n%s",
			html.EscapeString(u.DisplayName), delNote),
		nil,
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
) {
	chatID := msg.Chat.ID
	rc, err := b.downloadTelegramFile(ctx, fileID)
	if err != nil {
		b.sendHTML(ctx, chatID, msg.MessageID, "Failed to download image from Telegram.", nil)
		return
	}
	defer rc.Close()

	res, err := b.poolSvc.IngestImage(ctx, pool.IngestImageInput{
		UserID:       userID,
		SpaceID:      targetSpace.ID,
		SpaceName:    targetSpace.Name,
		SpaceShortID: targetSpace.ShortID,
		Domain:       "telegram",
		Title:        truncateRunes(note, 80),
		UserNote:     note,
		Tags:         tags,
		CaptionURL:   extractMessageURL(msg, body),
		RawMeta:      []byte(`{"source":"telegram"}`),
		Body:         rc,
	})
	if err != nil {
		b.sendHTML(ctx, chatID, msg.MessageID, "Failed to save image.", nil)
		return
	}

	card := formatSavedCard("Saved to", res.SpaceName, res.Item.ShortID, res.Item.Title, "")
	kb := buildItemKeyboard(res.Item.ShortID, b.itemWebURL(res.Item.ShortID))
	b.sendHTML(ctx, chatID, msg.MessageID, card, kb)
}

func (b *Bot) handleURLSave(
	ctx context.Context,
	msg *tgMessage,
	userID uuid.UUID,
	foundURL, note string,
	tags []string,
	targetSpace db.ListWritableSpacesForUserRow,
) {
	chatID := msg.Chat.ID
	cleanNote := strings.TrimSpace(strings.ReplaceAll(note, foundURL, ""))

	res, err := b.poolSvc.IngestURL(ctx, pool.IngestURLInput{
		UserID:       userID,
		SpaceID:      targetSpace.ID,
		SpaceName:    targetSpace.Name,
		SpaceShortID: targetSpace.ShortID,
		RawURL:       foundURL,
		UserNote:     cleanNote,
		Tags:         tags,
	})
	if err != nil {
		if strings.HasPrefix(err.Error(), "invalid url:") {
			b.sendHTML(ctx, chatID, msg.MessageID, "URL is invalid or blocked.", nil)
			return
		}
		b.sendHTML(ctx, chatID, msg.MessageID, "Failed to save link.", nil)
		return
	}

	label := "Saved to"
	if res.Duplicate {
		label = "Already in"
	}
	card := formatSavedCard(label, res.SpaceName, res.Item.ShortID, res.Item.Title, res.Item.Domain)
	kb := buildItemKeyboard(res.Item.ShortID, b.itemWebURL(res.Item.ShortID))
	b.sendHTML(ctx, chatID, msg.MessageID, card, kb)
}
