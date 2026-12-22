package telegram

import (
	"fmt"
	"html"
	"strings"

	db "github.com/shared-pool/server/internal/db/sqlc"
)

func formatSavedCard(statusLabel, spaceName, shortID, title, domain string) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%s <b>%s</b> · <code>pool:%s</code>",
		html.EscapeString(statusLabel),
		html.EscapeString(spaceName),
		html.EscapeString(shortID),
	))
	if t := strings.TrimSpace(title); t != "" {
		sb.WriteString("\n" + html.EscapeString(truncateRunes(t, 120)))
	}
	if d := strings.TrimSpace(domain); d != "" && d != "telegram" {
		sb.WriteString("\n<i>" + html.EscapeString(d) + "</i>")
	}
	return sb.String()
}

func buildItemKeyboard(itemShortID, webURL string, allowUndo bool) *tgInlineKeyboard {
	row := make([]tgInlineButton, 0, 2)
	if webURL != "" {
		row = append(row, tgInlineButton{Text: "Open", URL: webURL})
	}
	if allowUndo {
		row = append(row, tgInlineButton{Text: "Undo", CallbackData: "del:" + itemShortID})
	}
	if len(row) == 0 {
		return nil
	}
	return &tgInlineKeyboard{InlineKeyboard: [][]tgInlineButton{row}}
}

func formatSpacesList(spaces []db.ListSpacesForUserRow) string {
	if len(spaces) == 0 {
		return "<b>Spaces</b>\nNo spaces yet."
	}
	slugCounts := make(map[string]int, len(spaces))
	for _, sp := range spaces {
		slugCounts[spaceSlug(sp.Name)]++
	}
	var sb strings.Builder
	sb.WriteString("<b>Spaces</b>")
	const maxListRunes = 3500
	shown := 0
	for _, sp := range spaces {
		slug := spaceSlug(sp.Name)
		if slugCounts[slug] > 1 {
			slug = sp.ShortID
		}
		line := fmt.Sprintf("\n%s · <code>@%s</code> (%d)",
			html.EscapeString(truncateRunes(sp.Name, 60)),
			html.EscapeString(slug),
			sp.ItemCount,
		)
		if len([]rune(sb.String()))+len([]rune(line)) > maxListRunes {
			sb.WriteString(fmt.Sprintf("\n<i>…and %d more</i>", len(spaces)-shown))
			break
		}
		sb.WriteString(line)
		shown++
	}
	return sb.String()
}

func formatHelpCard(linkedDisplayName string) string {
	var sb strings.Builder
	sb.WriteString("<b>Shared Pool</b>\n")
	if linkedDisplayName != "" {
		sb.WriteString(fmt.Sprintf("Connected as <b>%s</b>.\n\n", html.EscapeString(linkedDisplayName)))
	} else {
		sb.WriteString("Create an API token in Settings and send:\n<code>/link sp_live_...</code>\n<i>Your token message is deleted automatically.</i>\n\n")
	}
	sb.WriteString("Forward links or images anytime.\n")
	sb.WriteString("Optional: <code>#tags</code> and <code>@space</code> (e.g. <code>@desktop-design</code>).\n")
	sb.WriteString("Tap any <code>pool:...</code> tag to copy it.")
	return sb.String()
}
