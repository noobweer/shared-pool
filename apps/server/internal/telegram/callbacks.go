package telegram

import (
	"context"
	"fmt"
	"html"
	"strings"

	"github.com/google/uuid"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

func (b *Bot) handleCallbackQuery(ctx context.Context, cb *tgCallbackQuery) {
	if cb == nil || cb.From == nil || cb.Message == nil || cb.Message.Chat.Type != "private" {
		return
	}
	if b.queries == nil {
		b.answerCallback(ctx, cb.ID, "Unavailable")
		return
	}
	tgID := cb.From.ID
	if !b.userLimiter.Allow(tgID) {
		b.answerCallback(ctx, cb.ID, "Rate limit reached")
		return
	}

	user, err := b.queries.GetUserByTelegramID(ctx, &tgID)
	if err != nil {
		b.answerCallback(ctx, cb.ID, "Connect your account first with /link")
		return
	}

	parts := strings.Split(cb.Data, ":")
	if len(parts) == 2 && parts[0] == "del" {
		b.handleDeleteCallback(ctx, cb.ID, cb.Message.Chat.ID, cb.Message.MessageID, user.ID, parts[1])
		return
	}
	b.answerCallback(ctx, cb.ID, "")
}

func (b *Bot) handleDeleteCallback(ctx context.Context, cbID string, chatID, msgID int64, userID uuid.UUID, itemShortID string) {
	item, err := b.queries.GetItemByShortIDForUser(ctx, db.GetItemByShortIDForUserParams{
		ShortID: itemShortID,
		UserID:  userID,
	})
	if err != nil {
		b.answerCallback(ctx, cbID, "Already removed")
		b.editHTML(ctx, chatID, msgID, fmt.Sprintf("Removed · <code>pool:%s</code>", html.EscapeString(itemShortID)), nil)
		return
	}
	writable, err := b.queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{
		ID:     item.ID,
		UserID: userID,
	})
	if err != nil {
		b.answerCallback(ctx, cbID, "No permission to remove")
		return
	}
	if err := b.queries.DeleteItemScoped(ctx, db.DeleteItemScopedParams{
		ID:      writable.ID,
		SpaceID: writable.SpaceID,
	}); err != nil {
		b.answerCallback(ctx, cbID, "Delete failed")
		return
	}
	if b.media != nil {
		b.media.Delete(writable.MediaPath, writable.ThumbPath)
	}
	b.editHTML(ctx, chatID, msgID, fmt.Sprintf("Removed · <code>pool:%s</code>", html.EscapeString(item.ShortID)), nil)
	b.answerCallback(ctx, cbID, "Removed")
}
