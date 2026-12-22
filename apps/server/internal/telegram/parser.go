package telegram

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/textutil"
)

var (
	urlRegex    = regexp.MustCompile(`https?://[^\s<>"]+`)
	tagRegex    = regexp.MustCompile(`(^|\s)#([\p{L}\p{N}_-]{1,40})`)
	quotedSpace = regexp.MustCompile(`(^|\s)@"([^"]{1,60})"`)
	spaceRegex  = regexp.MustCompile(`(^|\s)@([\p{L}\p{N}_-]{1,40})`)
)

func isASCIITag(raw string) bool {
	if raw == "" {
		return false
	}
	for _, r := range raw {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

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
		for _, ent := range slices.Concat(msg.Entities, msg.CaptionEntities) {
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
	// Mask URLs before extracting @space and #tag so medium.com/@author or page#anchor never collide.
	masked := urlRegex.ReplaceAllStringFunc(text, func(u string) string {
		return strings.Repeat(" ", len(u))
	})

	seen := map[string]bool{}
	tags = []string{}
	for _, m := range tagRegex.FindAllStringSubmatch(masked, -1) {
		raw := m[2]
		if !isASCIITag(raw) {
			continue
		}
		t := strings.ToLower(strings.ReplaceAll(raw, "_", "-"))
		t = strings.Trim(t, "-")
		if t != "" && !seen[t] {
			seen[t] = true
			tags = append(tags, t)
		}
	}
	for _, m := range quotedSpace.FindAllStringSubmatch(masked, -1) {
		spaceCandidates = append(spaceCandidates, spaceCandidate{
			rawToken: `@"` + m[2] + `"`,
			value:    strings.TrimSpace(m[2]),
		})
	}
	for _, m := range spaceRegex.FindAllStringSubmatch(masked, -1) {
		spaceCandidates = append(spaceCandidates, spaceCandidate{
			rawToken: "@" + m[2],
			value:    m[2],
		})
	}

	// Preserve URLs and non-ASCII hashtags (e.g. #дизайн) inside the note so AI enrichment sees them;
	// remove only standalone ASCII #tags that were promoted into item.tags.
	sentinel := "\x00URL"
	for strings.Contains(text, sentinel) {
		sentinel += "_"
	}
	var urlMatches []string
	tokenText := urlRegex.ReplaceAllStringFunc(text, func(u string) string {
		idx := len(urlMatches)
		urlMatches = append(urlMatches, u)
		return fmt.Sprintf("%s:%d\x00", sentinel, idx)
	})
	clean := tagRegex.ReplaceAllStringFunc(tokenText, func(match string) string {
		sub := tagRegex.FindStringSubmatch(match)
		if len(sub) == 3 && isASCIITag(sub[2]) {
			return sub[1]
		}
		return match
	})
	for idx, u := range urlMatches {
		clean = strings.Replace(clean, fmt.Sprintf("%s:%d\x00", sentinel, idx), u, 1)
	}
	noteWithoutTags = strings.TrimSpace(strings.Join(strings.Fields(clean), " "))
	return tags, spaceCandidates, noteWithoutTags
}

func stripMatchedSpaceToken(note, matchedToken string) string {
	if matchedToken == "" {
		return note
	}
	// Replace only outside URLs so e.g. https://medium.com/@design/post keeps its path intact.
	sentinel := "\x00URL"
	for strings.Contains(note, sentinel) {
		sentinel += "_"
	}
	var urlMatches []string
	tokenText := urlRegex.ReplaceAllStringFunc(note, func(u string) string {
		idx := len(urlMatches)
		urlMatches = append(urlMatches, u)
		return fmt.Sprintf("%s:%d\x00", sentinel, idx)
	})
	cleaned := strings.Replace(tokenText, matchedToken, " ", 1)
	for idx, u := range urlMatches {
		cleaned = strings.Replace(cleaned, fmt.Sprintf("%s:%d\x00", sentinel, idx), u, 1)
	}
	return strings.TrimSpace(strings.Join(strings.Fields(cleaned), " "))
}

func truncateRunes(s string, maxLen int) string {
	return textutil.TruncateEllipsis(s, maxLen)
}
