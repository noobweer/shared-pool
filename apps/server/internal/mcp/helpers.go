package poolmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/extract"
	"github.com/shared-pool/server/internal/media"
)

func resolveItem(ctx context.Context, q *db.Queries, userID uuid.UUID, rawRef string) (db.Item, string, error) {
	ref := strings.TrimSpace(rawRef)
	cleaned := strings.TrimPrefix(ref, "pool:")

	if uid, err := uuid.Parse(cleaned); err == nil {
		r, err := q.GetItemByIDForUser(ctx, db.GetItemByIDForUserParams{ID: uid, UserID: userID})
		if err == nil {
			return rowToItem(r.ID, r.ShortID, r.SpaceID, r.SectionID, r.CreatedBy, r.Kind, r.Url, r.CanonicalUrl, r.Domain, r.Title, r.AiSummary, r.UserNote, r.UserNoteEn, r.Tags, r.MediaPath, r.ThumbPath, r.MediaWidth, r.MediaHeight, r.CanvasPlaced, r.CanvasX, r.CanvasY, r.CanvasW, r.EnrichmentStatus, r.RawMeta), r.SpaceName, nil
		}
	}

	if r, err := q.GetItemByShortIDForUser(ctx, db.GetItemByShortIDForUserParams{ShortID: cleaned, UserID: userID}); err == nil {
		return rowToItem(r.ID, r.ShortID, r.SpaceID, r.SectionID, r.CreatedBy, r.Kind, r.Url, r.CanonicalUrl, r.Domain, r.Title, r.AiSummary, r.UserNote, r.UserNoteEn, r.Tags, r.MediaPath, r.ThumbPath, r.MediaWidth, r.MediaHeight, r.CanvasPlaced, r.CanvasX, r.CanvasY, r.CanvasW, r.EnrichmentStatus, r.RawMeta), r.SpaceName, nil
	}

	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		if _, canon, _, err := extract.CanonicalizeURL(ref); err == nil {
			if r, err := q.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{UserID: userID, CanonicalUrl: &canon}); err == nil {
				return rowToItem(r.ID, r.ShortID, r.SpaceID, r.SectionID, r.CreatedBy, r.Kind, r.Url, r.CanonicalUrl, r.Domain, r.Title, r.AiSummary, r.UserNote, r.UserNoteEn, r.Tags, r.MediaPath, r.ThumbPath, r.MediaWidth, r.MediaHeight, r.CanvasPlaced, r.CanvasX, r.CanvasY, r.CanvasW, r.EnrichmentStatus, r.RawMeta), r.SpaceName, nil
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

func resolveWritableDestination(ctx context.Context, q *db.Queries, userID uuid.UUID, rawSpace string) (uuid.UUID, string, error) {
	if strings.TrimSpace(rawSpace) != "" {
		sp, err := resolveSpace(ctx, q, userID, rawSpace)
		if err != nil {
			return uuid.Nil, "", fmt.Errorf("space %q not found", rawSpace)
		}
		if _, wErr := q.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: sp.ID, UserID: userID}); wErr != nil {
			return uuid.Nil, "", fmt.Errorf("no write access to space %q", sp.Name)
		}
		return sp.ID, sp.Name, nil
	}
	inbox, err := q.GetInboxSpace(ctx, userID)
	if err != nil {
		return uuid.Nil, "", fmt.Errorf("inbox space not found")
	}
	return inbox.ID, inbox.Name, nil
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

func cleanTags(in []string) []string {
	tags := make([]string, 0, len(in))
	for _, t := range in {
		c := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(t), "#"))
		if c != "" {
			tags = append(tags, c)
		}
	}
	return tags
}

func rowToItem(
	id uuid.UUID, shortID string, spaceID uuid.UUID, sectionID uuid.NullUUID, createdBy uuid.UUID,
	kind string, url, canonicalURL *string, domain, title, aiSummary, userNote, userNoteEN string,
	tags []string, mediaPath, thumbPath string, mediaW, mediaH int32,
	canvasPlaced bool, canvasX, canvasY, canvasW float64,
	enrichmentStatus string, rawMeta []byte,
) db.Item {
	return db.Item{
		ID: id, ShortID: shortID, SpaceID: spaceID, SectionID: sectionID, CreatedBy: createdBy,
		Kind: kind, Url: url, CanonicalUrl: canonicalURL, Domain: domain, Title: title,
		AiSummary: aiSummary, UserNote: userNote, UserNoteEn: userNoteEN, Tags: tags,
		MediaPath: mediaPath, ThumbPath: thumbPath, MediaWidth: mediaW, MediaHeight: mediaH,
		CanvasPlaced: canvasPlaced, CanvasX: canvasX, CanvasY: canvasY, CanvasW: canvasW,
		EnrichmentStatus: enrichmentStatus, RawMeta: rawMeta,
	}
}
