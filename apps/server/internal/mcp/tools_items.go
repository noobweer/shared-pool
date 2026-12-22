package poolmcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shared-pool/server/internal/auth"
	"github.com/shared-pool/server/internal/pool"
)

type getItemInput struct {
	Ref          string `json:"ref" jsonschema:"Reference tag (e.g. pool:zpuqyq), short ID, UUID, or saved URL"`
	IncludeImage *bool  `json:"include_image,omitempty" jsonschema:"Include the saved preview image as a multimodal image block (default true)"`
}

type searchItemsInput struct {
	Query string `json:"query" jsonschema:"Search query matching titles, tags, personal notes (EN/RU), summaries, or domains"`
	Space string `json:"space,omitempty" jsonschema:"Optional space name or short_id to narrow results"`
	Kind  string `json:"kind,omitempty" jsonschema:"Optional source kind filter: web, pinterest, x, reddit, youtube, image"`
	Tag   string `json:"tag,omitempty" jsonschema:"Optional single tag filter (without #)"`
	Mode  string `json:"mode,omitempty" jsonschema:"Optional search mode: auto (hybrid RRF, default), lexical, or semantic"`
	Limit int32  `json:"limit,omitempty" jsonschema:"Maximum number of results (default 10, max 30)"`
}

type saveItemInput struct {
	URL   string   `json:"url" jsonschema:"URL to save into Shared Pool"`
	Space string   `json:"space,omitempty" jsonschema:"Optional destination Space name or short_id (defaults to Inbox)"`
	Note  string   `json:"note,omitempty" jsonschema:"Optional personal note explaining why this reference was saved"`
	Tags  []string `json:"tags,omitempty" jsonschema:"Optional lowercase tags"`
}

type findSimilarItemsInput struct {
	Ref           string   `json:"ref" jsonschema:"Reference tag (e.g. pool:zpuqyq), short ID, UUID, or saved URL"`
	Limit         int32    `json:"limit,omitempty" jsonschema:"Maximum number of similar items (default 8, max 30)"`
	MinSimilarity *float64 `json:"min_similarity,omitempty" jsonschema:"Minimum cosine similarity score between 0 and 1 (default 0.35)"`
}

func registerItemTools(s *mcp.Server, deps Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_item",
		Description: "Fetch a saved reference from Shared Pool by its short tag (e.g. pool:zpuqyq), ID, or URL. Returns metadata, personal notes, tags, and the saved visual preview image.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getItemInput) (*mcp.CallToolResult, any, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, nil, err
		}
		rec, err := deps.PoolSvc.GetItemByRef(ctx, u.ID, in.Ref)
		if err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, nil, fmt.Errorf("item %q not found", in.Ref)
			}
			slog.Error("mcp get_item failed", "err", err)
			return nil, nil, errors.New("internal error")
		}

		content := []mcp.Content{&mcp.TextContent{Text: formatItemSummary(rec.Item, rec.SpaceName)}}
		if in.IncludeImage == nil || *in.IncludeImage {
			if img := loadImageContent(deps.Media, rec.Item.ThumbPath, rec.Item.MediaPath); img != nil {
				content = append(content, img)
			}
		}
		return &mcp.CallToolResult{Content: content}, nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "search_items",
		Description: "Search saved references across Shared Pool by query, space, source kind, or tag. Returns concise matches with pool:... ref tags so you can fetch full items & images via get_item.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in searchItemsInput) (*mcp.CallToolResult, any, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, nil, err
		}

		var spacePtr *uuid.UUID
		if spName := strings.TrimSpace(in.Space); spName != "" {
			sp, err := deps.PoolSvc.ResolveSpaceByRef(ctx, u.ID, spName)
			if err != nil {
				if errors.Is(err, pool.ErrNotFound) {
					return jsonTextResult(map[string]any{
						"count":   0,
						"results": []any{},
						"note":    fmt.Sprintf("space %q not found", spName),
					}), nil, nil
				}
				slog.Error("mcp search_items resolve space failed", "err", err)
				return nil, nil, errors.New("internal error")
			}
			spacePtr = &sp.ID
		}

		res, err := deps.PoolSvc.SearchItems(ctx, pool.ListItemsFilter{
			UserID:  u.ID,
			SpaceID: spacePtr,
			Kind:    in.Kind,
			Tag:     in.Tag,
			Query:   in.Query,
			Mode:    in.Mode,
			Limit:   clampLimit(in.Limit, 10, 30),
			Offset:  0,
		})
		if err != nil {
			slog.Error("mcp search_items failed", "err", err)
			return nil, nil, errors.New("internal error")
		}

		results := make([]map[string]any, 0, len(res.Items))
		for _, r := range res.Items {
			results = append(results, map[string]any{
				"ref_tag":      "pool:" + r.Item.ShortID,
				"title":        r.Item.Title,
				"space":        r.SpaceName,
				"kind":         r.Item.Kind,
				"domain":       r.Item.Domain,
				"url":          r.Item.Url,
				"tags":         r.Item.Tags,
				"user_note":    r.Item.UserNote,
				"user_note_en": r.Item.UserNoteEn,
				"has_image":    r.Item.ThumbPath != "" || r.Item.MediaPath != "",
			})
		}
		return jsonTextResult(map[string]any{
			"count":       len(results),
			"search_mode": res.SearchMode,
			"results":     results,
		}), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "save_item",
		Description: "Save a new URL (website, Pinterest pin, X post, Reddit thread, or YouTube video) into Shared Pool with an optional Space, note, and tags.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in saveItemInput) (*mcp.CallToolResult, any, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, nil, err
		}
		sp, err := deps.PoolSvc.ResolveWritableSpaceByRef(ctx, u.ID, in.Space)
		if err != nil {
			if errors.Is(err, pool.ErrNotFound) || errors.Is(err, pool.ErrForbidden) {
				return nil, nil, err
			}
			slog.Error("mcp save_item resolve space failed", "err", err)
			return nil, nil, errors.New("internal error")
		}

		res, err := deps.PoolSvc.IngestURL(ctx, pool.IngestURLInput{
			UserID:       u.ID,
			SpaceID:      sp.ID,
			SpaceName:    sp.Name,
			SpaceShortID: sp.ShortID,
			RawURL:       in.URL,
			UserNote:     in.Note,
			Tags:         in.Tags,
		})
		if err != nil {
			if errors.Is(err, pool.ErrInvalidInput) {
				return nil, nil, errors.New("invalid or blocked URL")
			}
			slog.Error("mcp save_item ingest failed", "err", err)
			return nil, nil, errors.New("internal error")
		}
		if res.Duplicate {
			return jsonTextResult(map[string]any{
				"duplicate": true,
				"ref_tag":   "pool:" + res.Item.ShortID,
				"title":     res.Item.Title,
				"space":     res.SpaceName,
			}), nil, nil
		}

		return jsonTextResult(map[string]any{
			"saved":   true,
			"ref_tag": "pool:" + res.Item.ShortID,
			"title":   res.Item.Title,
			"space":   res.SpaceName,
			"kind":    res.Item.Kind,
		}), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "find_similar_items",
		Description: "Find visually and semantically similar references to a saved item using pgvector embeddings.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in findSimilarItemsInput) (*mcp.CallToolResult, any, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, nil, err
		}
		rec, err := deps.PoolSvc.GetItemByRef(ctx, u.ID, in.Ref)
		if err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, nil, fmt.Errorf("item %q not found", in.Ref)
			}
			slog.Error("mcp find_similar_items get item failed", "err", err)
			return nil, nil, errors.New("internal error")
		}
		minSim := 0.35
		if in.MinSimilarity != nil {
			minSim = *in.MinSimilarity
		}
		similar, err := deps.PoolSvc.FindSimilarItems(ctx, u.ID, rec.Item.ID, clampLimit(in.Limit, 8, 30), minSim)
		if err != nil {
			slog.Error("mcp find_similar_items failed", "err", err)
			return nil, nil, errors.New("internal error")
		}
		results := make([]map[string]any, 0, len(similar))
		for _, sm := range similar {
			results = append(results, map[string]any{
				"ref_tag":           "pool:" + sm.Item.ShortID,
				"title":             sm.Item.Title,
				"space":             sm.SpaceName,
				"kind":              sm.Item.Kind,
				"domain":            sm.Item.Domain,
				"url":               sm.Item.Url,
				"tags":              sm.Item.Tags,
				"similarity":        sm.Similarity,
				"is_near_duplicate": sm.IsNearDuplicate,
			})
		}
		return jsonTextResult(map[string]any{
			"source_ref": "pool:" + rec.Item.ShortID,
			"count":      len(results),
			"results":    results,
		}), nil, nil
	})
}
