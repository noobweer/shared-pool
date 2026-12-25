package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/pool"
)

type ListItemsInput struct {
	SpaceID string   `query:"space_id" maxLength:"64"`
	Kind    string   `query:"kind" maxLength:"32"`
	Tag     string   `query:"tag" maxLength:"64"`
	Tags    []string `query:"tags,explode" maxItems:"10"`
	Query   string   `query:"q" maxLength:"200"`
	Mode    string   `query:"mode" default:"auto" enum:"auto,lexical,semantic" maxLength:"16"`
	Limit   int32    `query:"limit" default:"60" minimum:"1" maximum:"200"`
	Offset  int32    `query:"offset" default:"0" minimum:"0" maximum:"100000"`
}

type ListItemsOutput struct {
	Body struct {
		Items      []ItemDTO `json:"items"`
		SearchMode string    `json:"search_mode,omitempty"`
	}
}

type CreateItemInput struct {
	Body struct {
		URL      string     `json:"url" minLength:"3" maxLength:"2048"`
		SpaceID  *uuid.UUID `json:"space_id,omitempty"`
		Title    string     `json:"title,omitempty" maxLength:"200"`
		UserNote string     `json:"user_note,omitempty" maxLength:"4000"`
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
		Title        *string    `json:"title,omitempty" maxLength:"200"`
		UserNote     *string    `json:"user_note,omitempty" maxLength:"4000"`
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

type SimilarItemDTO struct {
	Item            ItemDTO `json:"item"`
	Similarity      float64 `json:"similarity"`
	IsNearDuplicate bool    `json:"is_near_duplicate,omitempty"`
}

type ListSimilarItemsInput struct {
	ID            string  `path:"id"`
	Limit         int32   `query:"limit" default:"8" minimum:"1" maximum:"30"`
	MinSimilarity float64 `query:"min_similarity" default:"0.35" minimum:"0" maximum:"1"`
}

type ListSimilarItemsOutput struct {
	Body struct {
		Items []SimilarItemDTO `json:"items"`
	}
}

func parseOptionalSpaceID(raw string) (*uuid.UUID, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	id, err := uuid.Parse(trimmed)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

func (s *Server) registerItems(api huma.API, itemsLimiter *auth.IPRateLimiter) {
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

		spacePtr, err := parseOptionalSpaceID(input.SpaceID)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid space_id")
		}

		res, err := s.PoolSvc.SearchItems(ctx, pool.ListItemsFilter{
			UserID:  u.ID,
			SpaceID: spacePtr,
			Kind:    input.Kind,
			Tag:     input.Tag,
			Tags:    input.Tags,
			Query:   input.Query,
			Mode:    input.Mode,
			Limit:   input.Limit,
			Offset:  input.Offset,
		})
		if err != nil {
			return nil, internalErr("list items", err)
		}
		out := &ListItemsOutput{}
		out.Body.SearchMode = res.SearchMode
		out.Body.Items = make([]ItemDTO, 0, len(res.Items))
		for _, r := range res.Items {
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
		if itemsLimiter != nil && !itemsLimiter.AllowKey("item:"+u.ID.String()) {
			return nil, huma.Error429TooManyRequests("too many item requests, try again shortly")
		}

		sp, err := s.PoolSvc.ResolveWritableSpace(ctx, u.ID, input.Body.SpaceID)
		if err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, huma.Error404NotFound("target space not found or read-only")
			}
			return nil, internalErr("resolve writable space", err)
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
				return nil, huma.Error400BadRequest("invalid url")
			}
			return nil, internalErr("create item", err)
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
			return nil, internalErr("get item", err)
		}
		out := &ItemOutput{}
		out.Body.Item = toItemDTO(rec.Item, rec.SpaceName, rec.SpaceShortID)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-similar-items",
		Method:      http.MethodGet,
		Path:        "/api/v1/items/{id}/similar",
		Tags:        []string{"Items"},
	}, func(ctx context.Context, input *ListSimilarItemsInput) (*ListSimilarItemsOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		rec, err := s.PoolSvc.GetItemByRef(ctx, u.ID, input.ID)
		if err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, huma.Error404NotFound("item not found")
			}
			return nil, internalErr("get item", err)
		}
		similar, err := s.PoolSvc.FindSimilarItems(ctx, u.ID, rec.Item.ID, input.Limit, input.MinSimilarity)
		if err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, huma.Error404NotFound("item not found")
			}
			if errors.Is(err, pool.ErrUnavailable) {
				return nil, huma.Error503ServiceUnavailable("similar items unavailable")
			}
			return nil, internalErr("list similar items", err)
		}
		out := &ListSimilarItemsOutput{}
		out.Body.Items = make([]SimilarItemDTO, 0, len(similar))
		for _, sm := range similar {
			out.Body.Items = append(out.Body.Items, SimilarItemDTO{
				Item:            toItemDTO(sm.Item, sm.SpaceName, sm.SpaceShortID),
				Similarity:      sm.Similarity,
				IsNearDuplicate: sm.IsNearDuplicate,
			})
		}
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
			if errors.Is(err, pool.ErrInvalidInput) {
				return nil, huma.Error400BadRequest(err.Error())
			}
			if errors.Is(err, pool.ErrNotFound) {
				return nil, huma.Error404NotFound("item or target space not found")
			}
			return nil, internalErr("update item", err)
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
			return nil, internalErr("delete item", err)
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
		spacePtr, err := parseOptionalSpaceID(input.SpaceID)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid space_id")
		}
		rows, err := s.PoolSvc.ListTags(ctx, u.ID, spacePtr)
		if err != nil {
			return nil, internalErr("list tags", err)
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
	return toItemDTO(r.Item, r.SpaceName, r.SpaceShortID)
}
