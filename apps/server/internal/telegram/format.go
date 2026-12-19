package telegram

import (
	"fmt"
	"html"
	"strings"

	"github.com/google/uuid"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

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
	sb.WriteString(fmt.Sprintf("%s <b>%s %s</b> · <code>pool:%s</code>",
		emoji, html.EscapeString(statusLabel), html.EscapeString(spaceName), html.EscapeString(shortID)))

	if t := strings.TrimSpace(title); t != "" {
		sb.WriteString("\n\n<b>" + html.EscapeString(truncateRunes(t, 140)) + "</b>")
	}
	if d := strings.TrimSpace(domain); d != "" && d != "telegram" {
		sb.WriteString("\n<i>" + html.EscapeString(d) + "</i>")
	}
	if len(tags) > 0 {
		tagParts := make([]string, 0, len(tags))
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

func buildItemKeyboard(itemShortID string, currentSpaceID uuid.UUID, spaces []db.ListWritableSpacesForUserRow, webURL string) *tgInlineKeyboard {
	var rows [][]tgInlineButton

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
		cbData := fmt.Sprintf("mv:%s:%s", itemShortID, sp.ShortID)
		if len(cbData) > 64 {
			continue
		}
		spaceRow = append(spaceRow, tgInlineButton{
			Text:         prefix + truncateRunes(sp.Name, 16),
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

	var actionRow []tgInlineButton
	if webURL != "" {
		actionRow = append(actionRow, tgInlineButton{Text: "↗ Open in Pool", URL: webURL})
	}
	actionRow = append(actionRow, tgInlineButton{Text: "🗑 Delete", CallbackData: "del:" + itemShortID})
	rows = append(rows, actionRow)

	return &tgInlineKeyboard{InlineKeyboard: rows}
}

func formatSpacesList(spaces []db.ListSpacesForUserRow) string {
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
	return sb.String()
}

func formatRecentList(items []db.ListItemsRow) string {
	if len(items) == 0 {
		return "<b>Recent saves</b>\n\n<i>Nothing saved yet. Forward a link or photo anytime!</i>"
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
	return sb.String()
}

func formatHelpCard(linkedDisplayName string) (string, *tgInlineKeyboard) {
	var sb strings.Builder
	sb.WriteString("<b>Shared Pool Bot</b>\n")
	if linkedDisplayName != "" {
		sb.WriteString(fmt.Sprintf("✅ Connected as <b>%s</b>\n\n", html.EscapeString(linkedDisplayName)))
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
	if linkedDisplayName != "" {
		kb = quickNavKeyboard()
	}
	return sb.String(), kb
}

func quickNavKeyboard() *tgInlineKeyboard {
	return &tgInlineKeyboard{
		InlineKeyboard: [][]tgInlineButton{
			{
				{Text: "📂 Spaces", CallbackData: "nav:spaces"},
				{Text: "🕒 Recent", CallbackData: "nav:recent"},
			},
		},
	}
}
