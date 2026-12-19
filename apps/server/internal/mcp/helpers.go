package poolmcp

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/media"
)

func loadImageContent(store *media.Store, thumbPath, fullPath string) *mcp.ImageContent {
	if store == nil {
		return nil
	}
	rel := thumbPath
	if rel == "" {
		rel = fullPath
	}
	abs, err := store.SafeAbsPath(rel)
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(abs)
	if err != nil || len(data) == 0 {
		return nil
	}
	mime := "image/webp"
	lower := strings.ToLower(rel)
	if strings.HasSuffix(lower, ".jpg") || strings.HasSuffix(lower, ".jpeg") {
		mime = "image/jpeg"
	} else if strings.HasSuffix(lower, ".png") {
		mime = "image/png"
	}
	return &mcp.ImageContent{Data: data, MIMEType: mime}
}

func formatItemSummary(it db.Item, spaceName string) string {
	b, _ := json.MarshalIndent(map[string]any{
		"ref_tag":      "pool:" + it.ShortID,
		"title":        it.Title,
		"space":        spaceName,
		"kind":         it.Kind,
		"url":          it.Url,
		"domain":       it.Domain,
		"tags":         it.Tags,
		"user_note":    it.UserNote,
		"user_note_en": it.UserNoteEn,
		"ai_summary":   it.AiSummary,
	}, "", "  ")
	return string(b)
}

func jsonTextResult(v any) *mcp.CallToolResult {
	b, _ := json.MarshalIndent(v, "", "  ")
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(b)}},
	}
}

func clampLimit(v, def, maxVal int32) int32 {
	if v <= 0 {
		return def
	}
	if v > maxVal {
		return maxVal
	}
	return v
}
