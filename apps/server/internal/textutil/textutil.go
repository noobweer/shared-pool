package textutil

import "strings"

// TruncateRunes trims surrounding whitespace and caps the string at maxLen runes.
func TruncateRunes(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return strings.TrimSpace(string(runes[:maxLen]))
}

// TruncateEllipsis caps the string at maxLen runes and appends an ellipsis when truncated.
func TruncateEllipsis(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}
