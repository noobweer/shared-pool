package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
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
		Tags     []string   `json:"tags,omitempty" maxItems:"20"`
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
		Tags         []string   `json:"tags,omitempty" maxItems:"20"`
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

		var spacePtr *uuid.UUID
		if input.SpaceID != "" {
			if id, err := uuid.Parse(input.SpaceID); err == nil {
				spacePtr = &id
			}
		}

		rows, err := s.PoolSvc.ListItems(ctx, pool.ListItemsFilter{
			UserID:  u.ID,
			SpaceID: spacePtr,
			Kind:    input.Kind,
			Tag:     input.Tag,
			Query:   input.Query,
			Limit:   input.Limit,
			Offset:  input.Offset,
		})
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

		sp, err := s.PoolSvc.ResolveWritableSpace(ctx, u.ID, input.Body.SpaceID)
		if err != nil {
			return nil, huma.Error404NotFound("target space not found or read-only")
		}

		res, err := s.PoolSvc.IngestURL(ctx, pool.IngestURLInput{
			UserID:       u.ID,
			SpaceID:      sp.ID,
			SpaceName:    sp.Name,
			SpaceShortID: sp.ShortID,
			RawURL:       input.Body.URL,
			Title:        input.Body.Title,
			UserNote:     input.Body.UserNote,
			Tags:         input.Body.Tags,
			Force:        input.Body.Force,
		})
		if err != nil {
			if errors.Is(err, pool.ErrInvalidInput) {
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
		rec, err := s.PoolSvc.GetItemByRef(ctx, u.ID, input.ID)
		if err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, huma.Error404NotFound("item not found")
			}
			return nil, huma.Error500InternalServerError("get item", err)
		}
		out := &ItemOutput{}
		out.Body.Item = toItemDTO(rec.Item, rec.SpaceName, rec.SpaceShortID)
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
		rec, err := s.PoolSvc.UpdateItem(ctx, pool.UpdateItemInput{
			UserID:       u.ID,
			ItemID:       input.ID,
			SpaceID:      input.Body.SpaceID,
			Title:        input.Body.Title,
			UserNote:     input.Body.UserNote,
			Tags:         input.Body.Tags,
			CanvasPlaced: input.Body.CanvasPlaced,
			CanvasX:      input.Body.CanvasX,
			CanvasY:      input.Body.CanvasY,
			CanvasW:      input.Body.CanvasW,
		})
		if err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, huma.Error404NotFound(err.Error())
			}
			return nil, huma.Error500InternalServerError("update item", err)
		}
		out := &ItemOutput{}
		out.Body.Item = toItemDTO(rec.Item, rec.SpaceName, rec.SpaceShortID)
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
		if err := s.PoolSvc.DeleteItem(ctx, u.ID, input.ID); err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, huma.Error404NotFound("item not found")
			}
			return nil, huma.Error500InternalServerError("delete item", err)
		}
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
		var spacePtr *uuid.UUID
		if input.SpaceID != "" {
			if id, err := uuid.Parse(input.SpaceID); err == nil {
				spacePtr = &id
			}
		}
		rows, err := s.PoolSvc.ListTags(ctx, u.ID, spacePtr)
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
