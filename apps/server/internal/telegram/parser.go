package telegram

import (
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/google/uuid"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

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

func spaceSlug(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.ReplaceAll(s, "_", "-")
	return strings.Join(strings.Fields(s), "-")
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
		for _, sp := range spaces {
			if normalizeSpaceHint(sp.Name) == normHint || strings.EqualFold(sp.ShortID, cand.value) {
				return sp, cand.rawToken
			}
		}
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
		for _, ent := range append(msg.Entities, msg.CaptionEntities...) {
			if ent.Type == "text_link" && (strings.HasPrefix(ent.URL, "http://") || strings.HasPrefix(ent.URL, "https://")) {
				return trimURLPunctuation(ent.URL)
			}
		}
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
