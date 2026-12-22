package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
	"github.com/shared-pool/server/internal/pool"
)

type ListSpacesOutput struct {
	Body struct {
		Spaces []SpaceDTO `json:"spaces"`
	}
}

type CreateSpaceInput struct {
	Body struct {
		Name       string `json:"name" minLength:"1" maxLength:"80"`
		Icon       string `json:"icon,omitempty" maxLength:"40"`
		Visibility string `json:"visibility,omitempty" enum:"private,shared"`
	}
}

type UpdateSpaceInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name       *string `json:"name,omitempty" minLength:"1" maxLength:"80"`
		Icon       *string `json:"icon,omitempty" maxLength:"40"`
		Visibility *string `json:"visibility,omitempty" enum:"private,shared"`
		SortOrder  *int32  `json:"sort_order,omitempty"`
	}
}

type SpaceOutput struct {
	Body struct {
		Space SpaceDTO `json:"space"`
	}
}

func (s *Server) registerSpaces(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-spaces",
		Method:      http.MethodGet,
		Path:        "/api/v1/spaces",
		Tags:        []string{"Spaces"},
	}, func(ctx context.Context, _ *struct{}) (*ListSpacesOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		rows, err := s.PoolSvc.ListSpaces(ctx, u.ID)
		if err != nil {
			return nil, internalErr("list spaces", err)
		}
		out := &ListSpacesOutput{}
		out.Body.Spaces = make([]SpaceDTO, 0, len(rows))
		for _, r := range rows {
			out.Body.Spaces = append(out.Body.Spaces, SpaceDTO{
				ID:            r.ID,
				ShortID:       r.ShortID,
				Name:          r.Name,
				Icon:          r.Icon,
				IsInbox:       r.IsInbox,
				Visibility:    r.Visibility,
				SortOrder:     r.SortOrder,
				ItemCount:     r.ItemCount,
				UnplacedCount: r.UnplacedCount,
				CreatedAt:     r.CreatedAt,
			})
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-space",
		Method:      http.MethodPost,
		Path:        "/api/v1/spaces",
		Tags:        []string{"Spaces"},
	}, func(ctx context.Context, input *CreateSpaceInput) (*SpaceOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		row, err := s.PoolSvc.CreateSpace(ctx, pool.CreateSpaceInput{
			UserID:     u.ID,
			Name:       input.Body.Name,
			Icon:       input.Body.Icon,
			Visibility: input.Body.Visibility,
		})
		if err != nil {
			return nil, internalErr("create space", err)
		}
		out := &SpaceOutput{}
		out.Body.Space = toSpaceDTO(row)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-space",
		Method:      http.MethodPatch,
		Path:        "/api/v1/spaces/{id}",
		Tags:        []string{"Spaces"},
	}, func(ctx context.Context, input *UpdateSpaceInput) (*SpaceOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		row, err := s.PoolSvc.UpdateSpace(ctx, pool.UpdateSpaceInput{
			UserID:     u.ID,
			SpaceID:    input.ID,
			Name:       input.Body.Name,
			Icon:       input.Body.Icon,
			Visibility: input.Body.Visibility,
			SortOrder:  input.Body.SortOrder,
		})
		if err != nil {
			switch {
			case errors.Is(err, pool.ErrInvalidInput):
				return nil, huma.Error400BadRequest(err.Error())
			case errors.Is(err, pool.ErrForbidden):
				return nil, huma.Error403Forbidden("only space owner can update this space")
			case errors.Is(err, pool.ErrNotFound):
				return nil, huma.Error404NotFound("space not found")
			default:
				return nil, internalErr("update space", err)
			}
		}
		out := &SpaceOutput{}
		out.Body.Space = SpaceDTO{
			ID:            row.ID,
			ShortID:       row.ShortID,
			Name:          row.Name,
			Icon:          row.Icon,
			IsInbox:       row.IsInbox,
			Visibility:    row.Visibility,
			SortOrder:     row.SortOrder,
			ItemCount:     row.ItemCount,
			UnplacedCount: row.UnplacedCount,
			CreatedAt:     row.CreatedAt,
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-space",
		Method:      http.MethodDelete,
		Path:        "/api/v1/spaces/{id}",
		Tags:        []string{"Spaces"},
	}, func(ctx context.Context, input *struct {
		ID uuid.UUID `path:"id"`
	}) (*struct{}, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if err := s.PoolSvc.DeleteSpace(ctx, u.ID, input.ID); err != nil {
			switch {
			case errors.Is(err, pool.ErrInvalidInput):
				return nil, huma.Error400BadRequest("cannot delete inbox space")
			case errors.Is(err, pool.ErrForbidden):
				return nil, huma.Error403Forbidden("only space owner can delete this space")
			case errors.Is(err, pool.ErrNotFound):
				return nil, huma.Error404NotFound("space not found")
			default:
				return nil, internalErr("delete space", err)
			}
		}
		return &struct{}{}, nil
	})
}
