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

func buildItemKeyboard(itemShortID, webURL string) *tgInlineKeyboard {
	row := make([]tgInlineButton, 0, 2)
	if webURL != "" {
		row = append(row, tgInlineButton{Text: "Open", URL: webURL})
	}
	row = append(row, tgInlineButton{Text: "Undo", CallbackData: "del:" + itemShortID})
	return &tgInlineKeyboard{InlineKeyboard: [][]tgInlineButton{row}}
}

func formatSpacesList(spaces []db.ListSpacesForUserRow) string {
	var sb strings.Builder
	sb.WriteString("<b>Spaces</b>")
	for _, sp := range spaces {
		sb.WriteString(fmt.Sprintf("\n%s · <code>@%s</code> (%d)",
			html.EscapeString(sp.Name),
			html.EscapeString(spaceSlug(sp.Name)),
			sp.ItemCount,
		))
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
