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
		b.answerCallback(ctx, cb.ID, "Too many requests — slow down a moment")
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

	chatID := cb.Message.Chat.ID
	msgID := cb.Message.MessageID

	switch parts[0] {
	case "nav":
		b.handleNavCallback(ctx, cb.ID, chatID, user.ID, parts[1])
	case "mv":
		if len(parts) != 3 {
			b.answerCallback(ctx, cb.ID, "Invalid action")
			return
		}
		b.handleMoveCallback(ctx, cb.ID, chatID, msgID, user.ID, parts[1], parts[2])
	case "del":
		b.handleDeleteCallback(ctx, cb.ID, chatID, msgID, user.ID, parts[1])
	default:
		b.answerCallback(ctx, cb.ID, "")
	}
}

func (b *Bot) handleNavCallback(ctx context.Context, cbID string, chatID int64, userID uuid.UUID, action string) {
	switch action {
	case "spaces":
		spaces, err := b.queries.ListSpacesForUser(ctx, userID)
		if err != nil {
			b.answerCallback(ctx, cbID, "Failed to load spaces")
			return
		}
		b.answerCallback(ctx, cbID, "")
		b.sendHTML(ctx, chatID, 0, formatSpacesList(spaces), nil)
	case "recent":
		items, err := b.queries.ListItems(ctx, db.ListItemsParams{UserID: userID, LimitCount: 5, OffsetCount: 0})
		if err != nil {
			b.answerCallback(ctx, cbID, "Failed to load recent items")
			return
		}
		b.answerCallback(ctx, cbID, "")
		b.sendHTML(ctx, chatID, 0, formatRecentList(items), nil)
	default:
		b.answerCallback(ctx, cbID, "")
	}
}

func (b *Bot) handleMoveCallback(ctx context.Context, cbID string, chatID, msgID int64, userID uuid.UUID, itemShortID, spaceShortID string) {
	item, err := b.queries.GetItemByShortIDForUser(ctx, db.GetItemByShortIDForUserParams{
		ShortID: itemShortID,
		UserID:  userID,
	})
	if err != nil {
		b.answerCallback(ctx, cbID, "Item no longer exists")
		return
	}
	if _, err := b.queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{
		ID:     item.ID,
		UserID: userID,
	}); err != nil {
		b.answerCallback(ctx, cbID, "No permission to move this item")
		return
	}

	spaces, err := b.queries.ListWritableSpacesForUser(ctx, userID)
	if err != nil {
		b.answerCallback(ctx, cbID, "Could not load spaces")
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
		b.answerCallback(ctx, cbID, "Target space not found")
		return
	}
	if item.SpaceID == target.ID {
		b.answerCallback(ctx, cbID, "Already in "+target.Name)
		return
	}

	if _, err := b.queries.MoveItemToSpaceAndSection(ctx, db.MoveItemToSpaceAndSectionParams{
		ID:           item.ID,
		SpaceID:      target.ID,
		SectionID:    uuid.NullUUID{},
		CanvasPlaced: false,
	}); err != nil {
		b.answerCallback(ctx, cbID, "Failed to move item")
		return
	}

	card := formatSavedCard("Moved to", target.Name, target.Icon, target.IsInbox, item.ShortID, item.Title, item.Domain, item.UserNote, item.Tags)
	kb := buildItemKeyboard(item.ShortID, target.ID, spaces, b.itemWebURL(item.ShortID))
	b.editHTML(ctx, chatID, msgID, card, kb)
	b.answerCallback(ctx, cbID, "Moved to "+target.Name)
}

func (b *Bot) handleDeleteCallback(ctx context.Context, cbID string, chatID, msgID int64, userID uuid.UUID, itemShortID string) {
	item, err := b.queries.GetItemByShortIDForUser(ctx, db.GetItemByShortIDForUserParams{
		ShortID: itemShortID,
		UserID:  userID,
	})
	if err != nil {
		b.answerCallback(ctx, cbID, "Already deleted")
		b.editHTML(ctx, chatID, msgID, fmt.Sprintf("🗑 <b>Removed</b> · <code>pool:%s</code>", html.EscapeString(itemShortID)), nil)
		return
	}
	writable, err := b.queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{
		ID:     item.ID,
		UserID: userID,
	})
	if err != nil {
		b.answerCallback(ctx, cbID, "No permission to delete")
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
	b.editHTML(ctx, chatID, msgID, fmt.Sprintf("🗑 <b>Removed</b> · <code>pool:%s</code>\n<i>%s</i>",
		html.EscapeString(item.ShortID), html.EscapeString(truncateRunes(item.Title, 100))), nil)
	b.answerCallback(ctx, cbID, "Removed from Shared Pool")
}
