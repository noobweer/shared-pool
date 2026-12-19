package ai

import (
	"strings"

	db "github.com/shared-pool/server/internal/db/sqlc"
)

func estimateCardHeight(it db.Item, cardW float64) float64 {
	mediaH := 120.0
	if it.MediaWidth > 0 && it.MediaHeight > 0 {
		ratio := float64(it.MediaHeight) / float64(it.MediaWidth)
		if ratio > 1.75 {
			ratio = 1.75
		}
		mediaH = cardW * ratio
	}
	footerH := 82.0
	if it.UserNote != "" {
		footerH += 28.0
	}
	return mediaH + footerH
}

func shortestColumn(heights []float64) int {
	best := 0
	for i := 1; i < len(heights); i++ {
		if heights[i] < heights[best] {
			best = i
		}
	}
	return best
}

func maxFloat(vals []float64) float64 {
	m := 0.0
	for _, v := range vals {
		if v > m {
			m = v
		}
	}
	return m
}

func cleanTagList(tags []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		c := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(t), "#"))
		c = strings.ReplaceAll(c, "_", "-")
		c = strings.ReplaceAll(c, " ", "-")
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

var genericFillerTags = map[string]bool{
	"ui-ux":       true,
	"ux-ui":       true,
	"web-design":  true,
	"ui-design":   true,
	"ux-design":   true,
	"design":      true,
	"interface":   true,
	"website":     true,
	"app":         true,
	"inspiration": true,
	"reference":   true,
	"references":  true,
}

var canonicalTagAliases = map[string]string{
	"authentication": "auth",
	"minimalist":     "minimal",
	"minimalist-ui":  "minimal",
	"minimalism":     "minimal",
	"minimal-ui":     "minimal",
	"login-page":     "login",
	"login-screen":   "login",
	"sign-in":        "login",
	"signin":         "login",
	"signup-page":    "signup",
	"sign-up":        "signup",
	"sign-up-page":   "signup",
	"registration":   "signup",
}

func filterAITags(tags []string) []string {
	cleaned := cleanTagList(tags)
	seen := make(map[string]bool, len(cleaned))
	out := make([]string, 0, min(len(cleaned), 5))
	for _, t := range cleaned {
		if canonical, ok := canonicalTagAliases[t]; ok {
			t = canonical
		}
		if genericFillerTags[t] || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
		if len(out) >= 5 {
			break
		}
	}
	return out
}

func stripJSONFences(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl != -1 {
			s = s[nl+1:]
		}
		if idx := strings.LastIndex(s, "```"); idx != -1 {
			s = s[:idx]
		}
	}
	return strings.TrimSpace(s)
}

func ptrFloat32(v float32) *float32 {
	return &v
}
