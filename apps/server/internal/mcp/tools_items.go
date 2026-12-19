package poolmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/shortid"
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
	Limit int32  `json:"limit,omitempty" jsonschema:"Maximum number of results (default 10, max 30)"`
}

type saveItemInput struct {
	URL   string   `json:"url" jsonschema:"URL to save into Shared Pool"`
	Space string   `json:"space,omitempty" jsonschema:"Optional destination Space name or short_id (defaults to Inbox)"`
	Note  string   `json:"note,omitempty" jsonschema:"Optional personal note explaining why this reference was saved"`
	Tags  []string `json:"tags,omitempty" jsonschema:"Optional lowercase tags"`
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
		item, spaceName, err := resolveItem(ctx, deps.Queries, u.ID, in.Ref)
		if err != nil {
			return nil, nil, fmt.Errorf("item %q not found", in.Ref)
		}

		content := []mcp.Content{&mcp.TextContent{Text: formatItemSummary(item, spaceName)}}
		if in.IncludeImage == nil || *in.IncludeImage {
			if img := loadImageContent(deps.Media, item.ThumbPath, item.MediaPath); img != nil {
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
		limit := clampLimit(in.Limit, 10, 30)

		params := db.ListItemsParams{
			UserID:      u.ID,
			LimitCount:  limit,
			OffsetCount: 0,
		}
		if q := strings.TrimSpace(in.Query); q != "" {
			params.Query = &q
		}
		if k := strings.TrimSpace(in.Kind); k != "" {
			params.Kind = &k
		}
		if t := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(in.Tag), "#")); t != "" {
			params.Tag = &t
		}
		if spName := strings.TrimSpace(in.Space); spName != "" {
			sp, err := resolveSpace(ctx, deps.Queries, u.ID, spName)
			if err != nil {
				return jsonTextResult(map[string]any{
					"count":   0,
					"results": []any{},
					"note":    fmt.Sprintf("space %q not found", spName),
				}), nil, nil
			}
			params.SpaceID = uuid.NullUUID{UUID: sp.ID, Valid: true}
		}

		rows, err := deps.Queries.ListItems(ctx, params)
		if err != nil {
			return nil, nil, err
		}

		results := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			results = append(results, map[string]any{
				"ref_tag":      "pool:" + r.ShortID,
				"title":        r.Title,
				"space":        r.SpaceName,
				"kind":         r.Kind,
				"domain":       r.Domain,
				"url":          r.Url,
				"tags":         r.Tags,
				"user_note":    r.UserNote,
				"user_note_en": r.UserNoteEn,
				"has_image":    r.ThumbPath != "" || r.MediaPath != "",
			})
		}
		return jsonTextResult(map[string]any{"count": len(results), "results": results}), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "save_item",
		Description: "Save a new URL (website, Pinterest pin, X post, Reddit thread, or YouTube video) into Shared Pool with an optional Space, note, and tags.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in saveItemInput) (*mcp.CallToolResult, any, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, nil, err
		}
		spaceID, spaceName, err := resolveWritableDestination(ctx, deps.Queries, u.ID, in.Space)
		if err != nil {
			return nil, nil, err
		}

		extracted, err := deps.Extractor.Extract(ctx, in.URL)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid url: %w", err)
		}

		canon := extracted.CanonicalURL
		if existing, err := deps.Queries.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{
			UserID:       u.ID,
			CanonicalUrl: &canon,
		}); err == nil {
			return jsonTextResult(map[string]any{
				"duplicate": true,
				"ref_tag":   "pool:" + existing.ShortID,
				"title":     existing.Title,
				"space":     existing.SpaceName,
			}), nil, nil
		}

		sid := shortid.New(6)
		var mediaPath, thumbPath string
		var mediaW, mediaH int32
		if extracted.ImageURL != "" {
			if rc, err := deps.Extractor.DownloadImage(ctx, extracted.ImageURL, extracted.URL); err == nil {
				if stored, err := deps.Media.SaveImage(sid, rc); err == nil {
					mediaPath = stored.MediaPath
					thumbPath = stored.ThumbPath
					mediaW = int32(stored.Width)
					mediaH = int32(stored.Height)
				}
				rc.Close()
			}
		}

		summary := extracted.Summary
		if extracted.Kind == "youtube" {
			summary = ""
		}
		rawMetaBytes, _ := json.Marshal(extracted.RawMeta)
		urlPtr := &extracted.URL
		canonPtr := &extracted.CanonicalURL

		created, err := deps.Queries.CreateItem(ctx, db.CreateItemParams{
			ShortID:          sid,
			SpaceID:          spaceID,
			CreatedBy:        u.ID,
			Kind:             extracted.Kind,
			Url:              urlPtr,
			CanonicalUrl:     canonPtr,
			Domain:           extracted.Domain,
			Title:            extracted.Title,
			AiSummary:        summary,
			UserNote:         strings.TrimSpace(in.Note),
			Tags:             cleanTags(in.Tags),
			MediaPath:        mediaPath,
			ThumbPath:        thumbPath,
			MediaWidth:       mediaW,
			MediaHeight:      mediaH,
			CanvasPlaced:     false,
			CanvasW:          280,
			EnrichmentStatus: "pending",
			RawMeta:          rawMetaBytes,
		})
		if err != nil {
			deps.Media.Delete(mediaPath, thumbPath)
			return nil, nil, err
		}
		if deps.AI != nil {
			deps.AI.Wake()
		}

		return jsonTextResult(map[string]any{
			"saved":   true,
			"ref_tag": "pool:" + created.ShortID,
			"title":   created.Title,
			"space":   spaceName,
			"kind":    created.Kind,
		}), nil, nil
	})
}
