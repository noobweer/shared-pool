package poolmcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shared-pool/server/internal/auth"
	"github.com/shared-pool/server/internal/pool"
)

type getSectionInput struct {
	Ref           string `json:"ref" jsonschema:"Canvas section tag (e.g. pool:sec_wbz7f8), short ID, or UUID"`
	IncludeImages *bool  `json:"include_images,omitempty" jsonschema:"Include preview images for items in this section (default true, max 6 images)"`
}

type listSectionsInput struct {
	Space string `json:"space" jsonschema:"Space name, short_id, or UUID"`
}

func registerSpaceTools(s *mcp.Server, deps Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_section",
		Description: "Fetch an entire Canvas section and all saved references grouped inside it by section tag (e.g. pool:sec_wbz7f8) or ID. Ideal when referencing a whole moodboard cluster.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getSectionInput) (*mcp.CallToolResult, any, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, nil, err
		}
		sec, err := deps.PoolSvc.GetSectionByRef(ctx, u.ID, in.Ref)
		if err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, nil, fmt.Errorf("section %q not found", in.Ref)
			}
			slog.Error("mcp get_section failed", "err", err)
			return nil, nil, errors.New("internal error")
		}

		rows, err := deps.PoolSvc.ListItemsBySection(ctx, u.ID, sec.ID)
		if err != nil {
			slog.Error("mcp get_section list items failed", "err", err)
			return nil, nil, errors.New("internal error")
		}

		itemsOut := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			itemsOut = append(itemsOut, map[string]any{
				"ref_tag":      "pool:" + r.Item.ShortID,
				"title":        r.Item.Title,
				"kind":         r.Item.Kind,
				"url":          r.Item.Url,
				"domain":       r.Item.Domain,
				"tags":         r.Item.Tags,
				"user_note":    r.Item.UserNote,
				"user_note_en": r.Item.UserNoteEn,
				"ai_summary":   r.Item.AiSummary,
			})
		}

		metaJSON, _ := json.MarshalIndent(map[string]any{
			"section": map[string]any{
				"ref_tag":    "pool:" + sec.ShortID,
				"title":      sec.Title,
				"item_count": len(rows),
			},
			"items": itemsOut,
		}, "", "  ")

		content := []mcp.Content{&mcp.TextContent{Text: string(metaJSON)}}
		if in.IncludeImages == nil || *in.IncludeImages {
			imgCount := 0
			for _, r := range rows {
				if imgCount >= 6 {
					break
				}
				if img := loadImageContent(deps.Media, r.Item.ThumbPath, r.Item.MediaPath); img != nil {
					content = append(content,
						&mcp.TextContent{Text: fmt.Sprintf("Preview for %s (%s):", "pool:"+r.Item.ShortID, r.Item.Title)},
						img,
					)
					imgCount++
				}
			}
		}
		return &mcp.CallToolResult{Content: content}, nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_spaces",
		Description: "List all Spaces in Shared Pool (such as Inbox, Mobile Design, Desktop Design, References) with item counts.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, nil, err
		}
		rows, err := deps.PoolSvc.ListSpaces(ctx, u.ID)
		if err != nil {
			slog.Error("mcp list_spaces failed", "err", err)
			return nil, nil, errors.New("internal error")
		}
		spaces := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			spaces = append(spaces, map[string]any{
				"short_id":       r.ShortID,
				"name":           r.Name,
				"is_inbox":       r.IsInbox,
				"item_count":     r.ItemCount,
				"unplaced_count": r.UnplacedCount,
			})
		}
		return jsonTextResult(map[string]any{"spaces": spaces}), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_sections",
		Description: "List all Canvas sections inside a specific Space, returning their pool:sec_... ref tags.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listSectionsInput) (*mcp.CallToolResult, any, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, nil, err
		}
		sp, err := deps.PoolSvc.ResolveSpaceByRef(ctx, u.ID, in.Space)
		if err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, nil, fmt.Errorf("space %q not found", in.Space)
			}
			slog.Error("mcp list_sections resolve space failed", "err", err)
			return nil, nil, errors.New("internal error")
		}
		rows, err := deps.PoolSvc.ListSections(ctx, u.ID, sp.ID)
		if err != nil {
			slog.Error("mcp list_sections failed", "err", err)
			return nil, nil, errors.New("internal error")
		}
		sections := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			sections = append(sections, map[string]any{
				"ref_tag": "pool:" + r.ShortID,
				"title":   r.Title,
				"color":   r.Color,
			})
		}
		return jsonTextResult(map[string]any{"space": sp.Name, "sections": sections}), nil, nil
	})
}
