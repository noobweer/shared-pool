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
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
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
