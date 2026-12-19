package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/events"
	"github.com/shared-pool/server/internal/pool"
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

		res, err := s.PoolSvc.IngestURL(ctx, pool.IngestURLInput{
			UserID:       u.ID,
			SpaceID:      spaceID,
			SpaceName:    spaceName,
			SpaceShortID: spaceShortID,
			RawURL:       input.Body.URL,
			Title:        input.Body.Title,
			UserNote:     input.Body.UserNote,
			Tags:         input.Body.Tags,
			Force:        input.Body.Force,
		})
		if err != nil {
			if strings.HasPrefix(err.Error(), "invalid url:") {
				return nil, huma.Error400BadRequest("invalid url", err)
			}
			return nil, huma.Error500InternalServerError("create item", err)
		}

		out := &ItemOutput{}
		out.Body.Duplicate = res.Duplicate
		out.Body.Item = toItemDTO(res.Item, res.SpaceName, res.SpaceShortID)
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
			params.Tags = pool.NormalizeTags(input.Body.Tags)
		}

		updated, err := s.Queries.UpdateItem(ctx, params)
		if err != nil {
			return nil, huma.Error500InternalServerError("update item", err)
		}
		ev := events.Event{Topic: events.TopicItemsChanged, SpaceID: updated.SpaceID.String(), ItemID: updated.ID.String()}
		s.publishSpaceEvent(ctx, updated.SpaceID, u.ID, ev)
		if updated.SpaceID != existing.SpaceID {
			s.publishSpaceEvent(ctx, existing.SpaceID, u.ID, events.Event{
				Topic:   events.TopicItemsChanged,
				SpaceID: existing.SpaceID.String(),
				ItemID:  updated.ID.String(),
			})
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
		s.publishSpaceEvent(ctx, existing.SpaceID, u.ID, events.Event{
			Topic:   events.TopicItemsChanged,
			SpaceID: existing.SpaceID.String(),
			ItemID:  existing.ID.String(),
		})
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
