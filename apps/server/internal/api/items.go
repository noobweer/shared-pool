package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/shortid"
)

type ListItemsInput struct {
	SpaceID string `query:"space_id"`
	Kind    string `query:"kind"`
	Tag     string `query:"tag"`
	Query   string `query:"q"`
	Limit   int32  `query:"limit" default:"60" minimum:"1" maximum:"200"`
	Offset  int32  `query:"offset" default:"0" minimum:"0"`
}

type ListItemsOutput struct {
	Body struct {
		Items []ItemDTO `json:"items"`
	}
}

type CreateItemInput struct {
	Body struct {
		URL      string     `json:"url" minLength:"3"`
		SpaceID  *uuid.UUID `json:"space_id,omitempty"`
		Title    string     `json:"title,omitempty"`
		UserNote string     `json:"user_note,omitempty"`
		Tags     []string   `json:"tags,omitempty"`
		Force    bool       `json:"force,omitempty"`
	}
}

type ItemOutput struct {
	Body struct {
		Item      ItemDTO `json:"item"`
		Duplicate bool    `json:"duplicate,omitempty"`
	}
}

type UpdateItemInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		SpaceID      *uuid.UUID `json:"space_id,omitempty"`
		Title        *string    `json:"title,omitempty"`
		UserNote     *string    `json:"user_note,omitempty"`
		Tags         []string   `json:"tags,omitempty"`
		CanvasPlaced *bool      `json:"canvas_placed,omitempty"`
		CanvasX      *float64   `json:"canvas_x,omitempty"`
		CanvasY      *float64   `json:"canvas_y,omitempty"`
		CanvasW      *float64   `json:"canvas_w,omitempty"`
	}
}

type ListTagsOutput struct {
	Body struct {
		Tags []TagCountDTO `json:"tags"`
	}
}

func (s *Server) registerItems(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-items",
		Method:      http.MethodGet,
		Path:        "/api/v1/items",
		Tags:        []string{"Items"},
	}, func(ctx context.Context, input *ListItemsInput) (*ListItemsOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}

		params := db.ListItemsParams{
			UserID:      u.ID,
			LimitCount:  input.Limit,
			OffsetCount: input.Offset,
		}
		if input.SpaceID != "" {
			if id, err := uuid.Parse(input.SpaceID); err == nil {
				params.SpaceID = uuid.NullUUID{UUID: id, Valid: true}
			}
		}
		if input.Kind != "" {
			k := input.Kind
			params.Kind = &k
		}
		if input.Tag != "" {
			t := strings.ToLower(strings.TrimSpace(input.Tag))
			params.Tag = &t
		}
		if q := strings.TrimSpace(input.Query); q != "" {
			params.Query = &q
		}

		rows, err := s.Queries.ListItems(ctx, params)
		if err != nil {
			return nil, huma.Error500InternalServerError("list items", err)
		}
		out := &ListItemsOutput{}
		out.Body.Items = make([]ItemDTO, 0, len(rows))
		for _, r := range rows {
			out.Body.Items = append(out.Body.Items, listRowToDTO(r))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-item",
		Method:      http.MethodPost,
		Path:        "/api/v1/items",
		Tags:        []string{"Items"},
	}, func(ctx context.Context, input *CreateItemInput) (*ItemOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}

		spaceID, spaceName, spaceShortID, err := s.resolveWritableSpace(ctx, u.ID, input.Body.SpaceID)
		if err != nil {
			return nil, err
		}

		extracted, err := s.Extractor.Extract(ctx, input.Body.URL)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid url", err)
		}

		if !input.Body.Force {
			canon := extracted.CanonicalURL
			if existing, err := s.Queries.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{
				UserID:       u.ID,
				CanonicalUrl: &canon,
			}); err == nil {
				out := &ItemOutput{}
				out.Body.Duplicate = true
				out.Body.Item = dupRowToDTO(existing)
				return out, nil
			}
		}

		sid := shortid.New(6)
		var mediaPath, thumbPath string
		var mediaW, mediaH int32
		if extracted.ImageURL != "" {
			if rc, err := s.Extractor.DownloadImage(ctx, extracted.ImageURL, extracted.URL); err == nil {
				if stored, err := s.Media.SaveImage(sid, rc); err == nil {
					mediaPath = stored.MediaPath
					thumbPath = stored.ThumbPath
					mediaW = int32(stored.Width)
					mediaH = int32(stored.Height)
				}
				rc.Close()
			}
		}

		title := strings.TrimSpace(input.Body.Title)
		if title == "" {
			title = extracted.Title
		}
		summary := extracted.Summary
		if extracted.Kind == "youtube" {
			summary = ""
		}

		rawMetaBytes, _ := json.Marshal(extracted.RawMeta)
		urlPtr := &extracted.URL
		canonPtr := &extracted.CanonicalURL

		created, err := s.Queries.CreateItem(ctx, db.CreateItemParams{
			ShortID:          sid,
			SpaceID:          spaceID,
			CreatedBy:        u.ID,
			Kind:             extracted.Kind,
			Url:              urlPtr,
			CanonicalUrl:     canonPtr,
			Domain:           extracted.Domain,
			Title:            title,
			AiSummary:        summary,
			UserNote:         strings.TrimSpace(input.Body.UserNote),
			Tags:             normalizeTags(input.Body.Tags),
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
			s.Media.Delete(mediaPath, thumbPath)
			return nil, huma.Error500InternalServerError("create item", err)
		}

		if s.AI != nil {
			s.AI.Wake()
		}

		out := &ItemOutput{}
		out.Body.Item = toItemDTO(created, spaceName, spaceShortID)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-item",
		Method:      http.MethodGet,
		Path:        "/api/v1/items/{id}",
		Tags:        []string{"Items"},
	}, func(ctx context.Context, input *struct {
		ID string `path:"id"`
	}) (*ItemOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		ref := strings.TrimPrefix(strings.TrimSpace(input.ID), "pool:")
		if uid, parseErr := uuid.Parse(ref); parseErr == nil {
			row, err := s.Queries.GetItemByIDForUser(ctx, db.GetItemByIDForUserParams{ID: uid, UserID: u.ID})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil, huma.Error404NotFound("item not found")
				}
				return nil, huma.Error500InternalServerError("get item", err)
			}
			out := &ItemOutput{}
			out.Body.Item = byIDRowToDTO(row)
			return out, nil
		}

		row, err := s.Queries.GetItemByShortIDForUser(ctx, db.GetItemByShortIDForUserParams{ShortID: ref, UserID: u.ID})
		if err != nil {
			return nil, huma.Error404NotFound("item not found")
		}
		out := &ItemOutput{}
		out.Body.Item = byShortIDRowToDTO(row)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-item",
		Method:      http.MethodPatch,
		Path:        "/api/v1/items/{id}",
		Tags:        []string{"Items"},
	}, func(ctx context.Context, input *UpdateItemInput) (*ItemOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		existing, err := s.Queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{ID: input.ID, UserID: u.ID})
		if err != nil {
			return nil, huma.Error404NotFound("item not found")
		}

		params := db.UpdateItemParams{
			ID:           existing.ID,
			Title:        input.Body.Title,
			UserNote:     input.Body.UserNote,
			CanvasPlaced: input.Body.CanvasPlaced,
			CanvasX:      input.Body.CanvasX,
			CanvasY:      input.Body.CanvasY,
			CanvasW:      input.Body.CanvasW,
		}
		spaceName := existing.SpaceName
		spaceShortID := existing.SpaceShortID
		if input.Body.SpaceID != nil {
			sp, err := s.Queries.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: *input.Body.SpaceID, UserID: u.ID})
			if err != nil {
				return nil, huma.Error404NotFound("target space not found or read-only")
			}
			params.SpaceID = uuid.NullUUID{UUID: sp.ID, Valid: true}
			spaceName = sp.Name
			spaceShortID = sp.ShortID
		}
		if input.Body.Tags != nil {
			params.Tags = normalizeTags(input.Body.Tags)
		}

		updated, err := s.Queries.UpdateItem(ctx, params)
		if err != nil {
			return nil, huma.Error500InternalServerError("update item", err)
		}
		out := &ItemOutput{}
		out.Body.Item = toItemDTO(updated, spaceName, spaceShortID)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-item",
		Method:      http.MethodDelete,
		Path:        "/api/v1/items/{id}",
		Tags:        []string{"Items"},
	}, func(ctx context.Context, input *struct {
		ID uuid.UUID `path:"id"`
	}) (*struct{}, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		existing, err := s.Queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{ID: input.ID, UserID: u.ID})
		if err != nil {
			return nil, huma.Error404NotFound("item not found")
		}
		if err := s.Queries.DeleteItemScoped(ctx, db.DeleteItemScopedParams{ID: existing.ID, SpaceID: existing.SpaceID}); err != nil {
			return nil, huma.Error500InternalServerError("delete item", err)
		}
		s.Media.Delete(existing.MediaPath, existing.ThumbPath)
		return &struct{}{}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-tags",
		Method:      http.MethodGet,
		Path:        "/api/v1/tags",
		Tags:        []string{"Items"},
	}, func(ctx context.Context, input *struct {
		SpaceID string `query:"space_id"`
	}) (*ListTagsOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		params := db.ListTagsForUserParams{UserID: u.ID}
		if input.SpaceID != "" {
			if id, err := uuid.Parse(input.SpaceID); err == nil {
				params.SpaceID = uuid.NullUUID{UUID: id, Valid: true}
			}
		}
		rows, err := s.Queries.ListTagsForUser(ctx, params)
		if err != nil {
			return nil, huma.Error500InternalServerError("list tags", err)
		}
		out := &ListTagsOutput{}
		out.Body.Tags = make([]TagCountDTO, 0, len(rows))
		for _, r := range rows {
			out.Body.Tags = append(out.Body.Tags, TagCountDTO{Tag: r.Tag, Count: r.Count})
		}
		return out, nil
	})
}

func listRowToDTO(r db.ListItemsRow) ItemDTO {
	return toItemDTO(db.Item{
		ID: r.ID, ShortID: r.ShortID, SpaceID: r.SpaceID, SectionID: r.SectionID,
		CreatedBy: r.CreatedBy, Kind: r.Kind, Url: r.Url, CanonicalUrl: r.CanonicalUrl,
		Domain: r.Domain, Title: r.Title, AiSummary: r.AiSummary, UserNote: r.UserNote,
		UserNoteEn: r.UserNoteEn, Tags: r.Tags, MediaPath: r.MediaPath, ThumbPath: r.ThumbPath,
		MediaWidth: r.MediaWidth, MediaHeight: r.MediaHeight, CanvasPlaced: r.CanvasPlaced,
		CanvasX: r.CanvasX, CanvasY: r.CanvasY, CanvasW: r.CanvasW,
		EnrichmentStatus: r.EnrichmentStatus, RawMeta: r.RawMeta,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}, r.SpaceName, r.SpaceShortID)
}

func dupRowToDTO(r db.FindDuplicateByCanonicalURLRow) ItemDTO {
	return toItemDTO(db.Item{
		ID: r.ID, ShortID: r.ShortID, SpaceID: r.SpaceID, SectionID: r.SectionID,
		CreatedBy: r.CreatedBy, Kind: r.Kind, Url: r.Url, CanonicalUrl: r.CanonicalUrl,
		Domain: r.Domain, Title: r.Title, AiSummary: r.AiSummary, UserNote: r.UserNote,
		UserNoteEn: r.UserNoteEn, Tags: r.Tags, MediaPath: r.MediaPath, ThumbPath: r.ThumbPath,
		MediaWidth: r.MediaWidth, MediaHeight: r.MediaHeight, CanvasPlaced: r.CanvasPlaced,
		CanvasX: r.CanvasX, CanvasY: r.CanvasY, CanvasW: r.CanvasW,
		EnrichmentStatus: r.EnrichmentStatus, RawMeta: r.RawMeta,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}, r.SpaceName, r.SpaceShortID)
}

func byIDRowToDTO(r db.GetItemByIDForUserRow) ItemDTO {
	return toItemDTO(db.Item{
		ID: r.ID, ShortID: r.ShortID, SpaceID: r.SpaceID, SectionID: r.SectionID,
		CreatedBy: r.CreatedBy, Kind: r.Kind, Url: r.Url, CanonicalUrl: r.CanonicalUrl,
		Domain: r.Domain, Title: r.Title, AiSummary: r.AiSummary, UserNote: r.UserNote,
		UserNoteEn: r.UserNoteEn, Tags: r.Tags, MediaPath: r.MediaPath, ThumbPath: r.ThumbPath,
		MediaWidth: r.MediaWidth, MediaHeight: r.MediaHeight, CanvasPlaced: r.CanvasPlaced,
		CanvasX: r.CanvasX, CanvasY: r.CanvasY, CanvasW: r.CanvasW,
		EnrichmentStatus: r.EnrichmentStatus, RawMeta: r.RawMeta,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}, r.SpaceName, r.SpaceShortID)
}

func byShortIDRowToDTO(r db.GetItemByShortIDForUserRow) ItemDTO {
	return toItemDTO(db.Item{
		ID: r.ID, ShortID: r.ShortID, SpaceID: r.SpaceID, SectionID: r.SectionID,
		CreatedBy: r.CreatedBy, Kind: r.Kind, Url: r.Url, CanonicalUrl: r.CanonicalUrl,
		Domain: r.Domain, Title: r.Title, AiSummary: r.AiSummary, UserNote: r.UserNote,
		UserNoteEn: r.UserNoteEn, Tags: r.Tags, MediaPath: r.MediaPath, ThumbPath: r.ThumbPath,
		MediaWidth: r.MediaWidth, MediaHeight: r.MediaHeight, CanvasPlaced: r.CanvasPlaced,
		CanvasX: r.CanvasX, CanvasY: r.CanvasY, CanvasW: r.CanvasW,
		EnrichmentStatus: r.EnrichmentStatus, RawMeta: r.RawMeta,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}, r.SpaceName, r.SpaceShortID)
}
