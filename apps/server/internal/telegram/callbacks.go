package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"

	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/pool"
)

func (b *Bot) handleCallbackQuery(ctx context.Context, cb *tgCallbackQuery) {
	if cb == nil || cb.From == nil || cb.Message == nil || cb.Message.Chat.Type != "private" {
		return
	}
	if b.authSvc == nil || b.poolSvc == nil {
		b.answerCallback(ctx, cb.ID, "Unavailable")
		return
	}
	tgID := cb.From.ID
	if !b.userLimiter.Allow(tgID) {
		b.answerCallback(ctx, cb.ID, "Rate limit reached")
		return
	}

	user, err := b.authSvc.GetUserByTelegramID(ctx, tgID)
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
	shortID, err := b.poolSvc.DeleteItemByShortID(ctx, userID, itemShortID)
	if err != nil {
		switch {
		case errors.Is(err, pool.ErrNotFound):
			b.answerCallback(ctx, cbID, "Already removed")
			b.editHTML(ctx, chatID, msgID, fmt.Sprintf("Removed · <code>pool:%s</code>", html.EscapeString(itemShortID)), nil)
		case errors.Is(err, pool.ErrForbidden):
			b.answerCallback(ctx, cbID, "No permission to remove")
		default:
			b.answerCallback(ctx, cbID, "Delete failed")
		}
		return
	}
	b.editHTML(ctx, chatID, msgID, fmt.Sprintf("Removed · <code>pool:%s</code>", html.EscapeString(shortID)), nil)
	b.answerCallback(ctx, cbID, "Removed")
}
