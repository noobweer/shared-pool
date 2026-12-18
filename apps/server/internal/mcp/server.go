package poolmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shared-pool/server/internal/ai"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/extract"
	"github.com/shared-pool/server/internal/media"
	"github.com/shared-pool/server/internal/shortid"
)

type Deps struct {
	Queries   *db.Queries
	Extractor *extract.Extractor
	Media     *media.Store
	AI        *ai.Service
}

func NewHTTPHandler(deps Deps) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "shared-pool",
		Version: "0.3.0",
	}, nil)

	registerTools(server, deps)

	mcpHandler := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return server
	}, &mcp.StreamableHTTPOptions{
		Stateless:                  true,
		JSONResponse:               true,
		DisableLocalhostProtection: true,
	})

	// Strictly require Bearer API token authentication on /mcp (no cookie auth).
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := auth.RequireBearerUser(r.Context()); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized","detail":"Provide Authorization: Bearer <api_token>"}`))
			return
		}
		mcpHandler.ServeHTTP(w, r)
	})
}

type getItemInput struct {
	Ref          string `json:"ref" jsonschema:"Reference tag (e.g. pool:zpuqyq), short ID, UUID, or saved URL"`
	IncludeImage *bool  `json:"include_image,omitempty" jsonschema:"Include the saved preview image as a multimodal image block (default true)"`
}

type getSectionInput struct {
	Ref           string `json:"ref" jsonschema:"Canvas section tag (e.g. pool:sec_wbz7f8), short ID, or UUID"`
	IncludeImages *bool  `json:"include_images,omitempty" jsonschema:"Include preview images for items in this section (default true, max 6 images)"`
}

type searchItemsInput struct {
	Query string `json:"query" jsonschema:"Search query matching titles, tags, personal notes (EN/RU), summaries, or domains"`
	Space string `json:"space,omitempty" jsonschema:"Optional space name or short_id to narrow results"`
	Kind  string `json:"kind,omitempty" jsonschema:"Optional source kind filter: web, pinterest, x, reddit, youtube, image"`
	Tag   string `json:"tag,omitempty" jsonschema:"Optional single tag filter (without #)"`
	Limit int32  `json:"limit,omitempty" jsonschema:"Maximum number of results (default 10, max 30)"`
}

type listSectionsInput struct {
	Space string `json:"space" jsonschema:"Space name, short_id, or UUID"`
}

type saveItemInput struct {
	URL   string   `json:"url" jsonschema:"URL to save into Shared Pool"`
	Space string   `json:"space,omitempty" jsonschema:"Optional destination Space name or short_id (defaults to Inbox)"`
	Note  string   `json:"note,omitempty" jsonschema:"Optional personal note explaining why this reference was saved"`
	Tags  []string `json:"tags,omitempty" jsonschema:"Optional lowercase tags"`
}

func registerTools(s *mcp.Server, deps Deps) {
	// 1. get_item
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

		payload := formatItemSummary(item, spaceName)
		content := []mcp.Content{&mcp.TextContent{Text: payload}}

		includeImg := in.IncludeImage == nil || *in.IncludeImage
		if includeImg {
			if img := loadImageContent(deps.Media, item.ThumbPath, item.MediaPath); img != nil {
				content = append(content, img)
			}
		}
		return &mcp.CallToolResult{Content: content}, nil, nil
	})

	// 2. get_section
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_section",
		Description: "Fetch an entire Canvas section and all saved references grouped inside it by section tag (e.g. pool:sec_wbz7f8) or ID. Ideal when referencing a whole moodboard cluster.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getSectionInput) (*mcp.CallToolResult, any, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, nil, err
		}
		sec, err := resolveSection(ctx, deps.Queries, u.ID, in.Ref)
		if err != nil {
			return nil, nil, fmt.Errorf("section %q not found", in.Ref)
		}

		rows, err := deps.Queries.ListItemsBySectionForUser(ctx, db.ListItemsBySectionForUserParams{
			SectionID: uuid.NullUUID{UUID: sec.ID, Valid: true},
			UserID:    u.ID,
		})
		if err != nil {
			return nil, nil, err
		}

		itemsOut := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			itemsOut = append(itemsOut, map[string]any{
				"ref_tag":      "pool:" + r.ShortID,
				"title":        r.Title,
				"kind":         r.Kind,
				"url":          r.Url,
				"domain":       r.Domain,
				"tags":         r.Tags,
				"user_note":    r.UserNote,
				"user_note_en": r.UserNoteEn,
				"ai_summary":   r.AiSummary,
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
		includeImgs := in.IncludeImages == nil || *in.IncludeImages
		if includeImgs {
			imgCount := 0
			for _, r := range rows {
				if imgCount >= 6 {
					break
				}
				if img := loadImageContent(deps.Media, r.ThumbPath, r.MediaPath); img != nil {
					content = append(content,
						&mcp.TextContent{Text: fmt.Sprintf("Preview for %s (%s):", "pool:"+r.ShortID, r.Title)},
						img,
					)
					imgCount++
				}
			}
		}
		return &mcp.CallToolResult{Content: content}, nil, nil
	})

	// 3. search_items
	mcp.AddTool(s, &mcp.Tool{
		Name:        "search_items",
		Description: "Search saved references across Shared Pool by query, space, source kind, or tag. Returns concise matches with pool:... ref tags so you can fetch full items & images via get_item.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in searchItemsInput) (*mcp.CallToolResult, any, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, nil, err
		}
		limit := in.Limit
		if limit <= 0 {
			limit = 10
		}
		if limit > 30 {
			limit = 30
		}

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
				b, _ := json.MarshalIndent(map[string]any{
					"count":   0,
					"results": []any{},
					"note":    fmt.Sprintf("space %q not found", spName),
				}, "", "  ")
				return &mcp.CallToolResult{
					Content: []mcp.Content{&mcp.TextContent{Text: string(b)}},
				}, nil, nil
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

		b, _ := json.MarshalIndent(map[string]any{
			"count":   len(results),
			"results": results,
		}, "", "  ")
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: string(b)}},
		}, nil, nil
	})

	// 4. list_spaces
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_spaces",
		Description: "List all Spaces in Shared Pool (such as Inbox, Mobile Design, Desktop Design, References) with item counts.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, nil, err
		}
		rows, err := deps.Queries.ListSpacesForUser(ctx, u.ID)
		if err != nil {
			return nil, nil, err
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
		b, _ := json.MarshalIndent(map[string]any{"spaces": spaces}, "", "  ")
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: string(b)}},
		}, nil, nil
	})

	// 5. list_sections
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_sections",
		Description: "List all Canvas sections inside a specific Space, returning their pool:sec_... ref tags.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listSectionsInput) (*mcp.CallToolResult, any, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, nil, err
		}
		sp, err := resolveSpace(ctx, deps.Queries, u.ID, in.Space)
		if err != nil {
			return nil, nil, fmt.Errorf("space %q not found", in.Space)
		}
		rows, err := deps.Queries.ListSectionsBySpace(ctx, sp.ID)
		if err != nil {
			return nil, nil, err
		}
		sections := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			sections = append(sections, map[string]any{
				"ref_tag": "pool:" + r.ShortID,
				"title":   r.Title,
				"color":   r.Color,
			})
		}
		b, _ := json.MarshalIndent(map[string]any{
			"space":    sp.Name,
			"sections": sections,
		}, "", "  ")
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: string(b)}},
		}, nil, nil
	})

	// 6. save_item
	mcp.AddTool(s, &mcp.Tool{
		Name:        "save_item",
		Description: "Save a new URL (website, Pinterest pin, X post, Reddit thread, or YouTube video) into Shared Pool with an optional Space, note, and tags.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in saveItemInput) (*mcp.CallToolResult, any, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, nil, err
		}
		var spaceID uuid.UUID
		var spaceName string
		if strings.TrimSpace(in.Space) != "" {
			sp, err := resolveSpace(ctx, deps.Queries, u.ID, in.Space)
			if err != nil {
				return nil, nil, fmt.Errorf("space %q not found", in.Space)
			}
			if _, wErr := deps.Queries.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: sp.ID, UserID: u.ID}); wErr != nil {
				return nil, nil, fmt.Errorf("no write access to space %q", sp.Name)
			}
			spaceID = sp.ID
			spaceName = sp.Name
		} else {
			inbox, err := deps.Queries.GetInboxSpace(ctx, u.ID)
			if err != nil {
				return nil, nil, fmt.Errorf("inbox space not found")
			}
			spaceID = inbox.ID
			spaceName = inbox.Name
		}

		extracted, err := deps.Extractor.Extract(ctx, in.URL)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid url: %w", err)
		}

		canon := extracted.CanonicalURL
		if existing, err := deps.Queries.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{
			CreatedBy:    u.ID,
			CanonicalUrl: &canon,
		}); err == nil {
			b, _ := json.MarshalIndent(map[string]any{
				"duplicate": true,
				"ref_tag":   "pool:" + existing.ShortID,
				"title":     existing.Title,
				"space":     existing.SpaceName,
			}, "", "  ")
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: string(b)}},
			}, nil, nil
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

		tags := make([]string, 0, len(in.Tags))
		for _, t := range in.Tags {
			c := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(t), "#"))
			if c != "" {
				tags = append(tags, c)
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
			Tags:             tags,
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

		b, _ := json.MarshalIndent(map[string]any{
			"saved":   true,
			"ref_tag": "pool:" + created.ShortID,
			"title":   created.Title,
			"space":   spaceName,
			"kind":    created.Kind,
		}, "", "  ")
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: string(b)}},
		}, nil, nil
	})
}

func resolveItem(ctx context.Context, q *db.Queries, userID uuid.UUID, rawRef string) (db.Item, string, error) {
	ref := strings.TrimSpace(rawRef)
	cleaned := strings.TrimPrefix(ref, "pool:")

	if uid, err := uuid.Parse(cleaned); err == nil {
		r, err := q.GetItemByIDForUser(ctx, db.GetItemByIDForUserParams{ID: uid, UserID: userID})
		if err == nil {
			return rowToItem(r.ID, r.ShortID, r.SpaceID, r.SectionID, r.CreatedBy, r.Kind, r.Url, r.CanonicalUrl, r.Domain, r.Title, r.AiSummary, r.UserNote, r.UserNoteEn, r.Tags, r.MediaPath, r.ThumbPath, r.MediaWidth, r.MediaHeight, r.CanvasPlaced, r.CanvasX, r.CanvasY, r.CanvasW, r.EnrichmentStatus, r.RawMeta, r.CreatedAt, r.UpdatedAt), r.SpaceName, nil
		}
	}

	if r, err := q.GetItemByShortIDForUser(ctx, db.GetItemByShortIDForUserParams{ShortID: cleaned, UserID: userID}); err == nil {
		return rowToItem(r.ID, r.ShortID, r.SpaceID, r.SectionID, r.CreatedBy, r.Kind, r.Url, r.CanonicalUrl, r.Domain, r.Title, r.AiSummary, r.UserNote, r.UserNoteEn, r.Tags, r.MediaPath, r.ThumbPath, r.MediaWidth, r.MediaHeight, r.CanvasPlaced, r.CanvasX, r.CanvasY, r.CanvasW, r.EnrichmentStatus, r.RawMeta, r.CreatedAt, r.UpdatedAt), r.SpaceName, nil
	}

	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		if _, canon, _, err := extract.CanonicalizeURL(ref); err == nil {
			if r, err := q.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{CreatedBy: userID, CanonicalUrl: &canon}); err == nil {
				return rowToItem(r.ID, r.ShortID, r.SpaceID, r.SectionID, r.CreatedBy, r.Kind, r.Url, r.CanonicalUrl, r.Domain, r.Title, r.AiSummary, r.UserNote, r.UserNoteEn, r.Tags, r.MediaPath, r.ThumbPath, r.MediaWidth, r.MediaHeight, r.CanvasPlaced, r.CanvasX, r.CanvasY, r.CanvasW, r.EnrichmentStatus, r.RawMeta, r.CreatedAt, r.UpdatedAt), r.SpaceName, nil
			}
		}
	}

	return db.Item{}, "", fmt.Errorf("not found")
}

func resolveSection(ctx context.Context, q *db.Queries, userID uuid.UUID, rawRef string) (db.Section, error) {
	cleaned := strings.TrimPrefix(strings.TrimSpace(rawRef), "pool:")
	if uid, err := uuid.Parse(cleaned); err == nil {
		if sec, err := q.GetSectionForUser(ctx, db.GetSectionForUserParams{ID: uid, UserID: userID}); err == nil {
			return sec, nil
		}
	}
	return q.GetSectionByShortIDForUser(ctx, db.GetSectionByShortIDForUserParams{ShortID: cleaned, UserID: userID})
}

func resolveSpace(ctx context.Context, q *db.Queries, userID uuid.UUID, rawRef string) (db.Space, error) {
	cleaned := strings.TrimSpace(rawRef)
	if uid, err := uuid.Parse(cleaned); err == nil {
		if r, err := q.GetSpaceForUser(ctx, db.GetSpaceForUserParams{ID: uid, UserID: userID}); err == nil {
			return db.Space{
				ID: r.ID, ShortID: r.ShortID, OwnerID: r.OwnerID, Name: r.Name,
				Icon: r.Icon, IsInbox: r.IsInbox, Visibility: r.Visibility,
				PublicSlug: r.PublicSlug, SortOrder: r.SortOrder,
				CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			}, nil
		}
	}
	r, err := q.GetSpaceByNameOrShortIDForUser(ctx, db.GetSpaceByNameOrShortIDForUserParams{
		Lower:  cleaned,
		UserID: userID,
	})
	if err != nil {
		return db.Space{}, err
	}
	return db.Space{
		ID: r.ID, ShortID: r.ShortID, OwnerID: r.OwnerID, Name: r.Name,
		Icon: r.Icon, IsInbox: r.IsInbox, Visibility: r.Visibility,
		PublicSlug: r.PublicSlug, SortOrder: r.SortOrder,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}, nil
}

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
	if strings.HasSuffix(strings.ToLower(rel), ".jpg") || strings.HasSuffix(strings.ToLower(rel), ".jpeg") {
		mime = "image/jpeg"
	} else if strings.HasSuffix(strings.ToLower(rel), ".png") {
		mime = "image/png"
	}
	return &mcp.ImageContent{
		Data:     data,
		MIMEType: mime,
	}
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

func rowToItem(
	id uuid.UUID, shortID string, spaceID uuid.UUID, sectionID uuid.NullUUID, createdBy uuid.UUID,
	kind string, url, canonicalURL *string, domain, title, aiSummary, userNote, userNoteEN string,
	tags []string, mediaPath, thumbPath string, mediaW, mediaH int32,
	canvasPlaced bool, canvasX, canvasY, canvasW float64,
	enrichmentStatus string, rawMeta []byte, createdAt, updatedAt any,
) db.Item {
	_ = createdAt
	_ = updatedAt
	return db.Item{
		ID: id, ShortID: shortID, SpaceID: spaceID, SectionID: sectionID, CreatedBy: createdBy,
		Kind: kind, Url: url, CanonicalUrl: canonicalURL, Domain: domain, Title: title,
		AiSummary: aiSummary, UserNote: userNote, UserNoteEn: userNoteEN, Tags: tags,
		MediaPath: mediaPath, ThumbPath: thumbPath, MediaWidth: mediaW, MediaHeight: mediaH,
		CanvasPlaced: canvasPlaced, CanvasX: canvasX, CanvasY: canvasY, CanvasW: canvasW,
		EnrichmentStatus: enrichmentStatus, RawMeta: rawMeta,
	}
}
