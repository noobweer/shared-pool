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

type ListSectionsOutput struct {
	Body struct {
		Sections []SectionDTO `json:"sections"`
	}
}

type CreateSectionInput struct {
	SpaceID uuid.UUID `path:"space_id"`
	Body    struct {
		Title  string  `json:"title" minLength:"1" maxLength:"100"`
		X      float64 `json:"x"`
		Y      float64 `json:"y"`
		Width  float64 `json:"width,omitempty"`
		Height float64 `json:"height,omitempty"`
		Color  string  `json:"color,omitempty"`
	}
}

type UpdateSectionInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Title  *string  `json:"title,omitempty"`
		X      *float64 `json:"x,omitempty"`
		Y      *float64 `json:"y,omitempty"`
		Width  *float64 `json:"width,omitempty"`
		Height *float64 `json:"height,omitempty"`
		Color  *string  `json:"color,omitempty"`
		ZIndex *int32   `json:"z_index,omitempty"`
	}
}

type SectionOutput struct {
	Body struct {
		Section SectionDTO `json:"section"`
	}
}

type CanvasItemMove struct {
	ID           uuid.UUID  `json:"id"`
	SectionID    *uuid.UUID `json:"section_id,omitempty"`
	CanvasPlaced bool       `json:"canvas_placed"`
	CanvasX      float64    `json:"canvas_x"`
	CanvasY      float64    `json:"canvas_y"`
	CanvasW      float64    `json:"canvas_w"`
}

type CanvasSectionMove struct {
	ID     uuid.UUID `json:"id"`
	X      float64   `json:"x"`
	Y      float64   `json:"y"`
	Width  float64   `json:"width"`
	Height float64   `json:"height"`
}

type BatchCanvasInput struct {
	Body struct {
		Items    []CanvasItemMove    `json:"items,omitempty" maxItems:"200"`
		Sections []CanvasSectionMove `json:"sections,omitempty" maxItems:"100"`
	}
}

type BatchCanvasOutput struct {
	Body struct {
		UpdatedItems    int `json:"updated_items"`
		UpdatedSections int `json:"updated_sections"`
	}
}

func (s *Server) registerCanvas(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-sections",
		Method:      http.MethodGet,
		Path:        "/api/v1/spaces/{space_id}/sections",
		Tags:        []string{"Canvas"},
	}, func(ctx context.Context, input *struct {
		SpaceID uuid.UUID `path:"space_id"`
	}) (*ListSectionsOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		rows, err := s.PoolSvc.ListSections(ctx, u.ID, input.SpaceID)
		if err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, huma.Error404NotFound("space not found")
			}
			return nil, huma.Error500InternalServerError("list sections", err)
		}
		out := &ListSectionsOutput{}
		out.Body.Sections = make([]SectionDTO, 0, len(rows))
		for _, r := range rows {
			out.Body.Sections = append(out.Body.Sections, toSectionDTO(r))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-section",
		Method:      http.MethodPost,
		Path:        "/api/v1/spaces/{space_id}/sections",
		Tags:        []string{"Canvas"},
	}, func(ctx context.Context, input *CreateSectionInput) (*SectionOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		row, err := s.PoolSvc.CreateSection(ctx, pool.CreateSectionInput{
			UserID:  u.ID,
			SpaceID: input.SpaceID,
			Title:   input.Body.Title,
			X:       input.Body.X,
			Y:       input.Body.Y,
			Width:   input.Body.Width,
			Height:  input.Body.Height,
			Color:   input.Body.Color,
		})
		if err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, huma.Error404NotFound("space not found or read-only")
			}
			return nil, huma.Error500InternalServerError("create section", err)
		}
		out := &SectionOutput{}
		out.Body.Section = toSectionDTO(row)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-section",
		Method:      http.MethodPatch,
		Path:        "/api/v1/sections/{id}",
		Tags:        []string{"Canvas"},
	}, func(ctx context.Context, input *UpdateSectionInput) (*SectionOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		row, err := s.PoolSvc.UpdateSection(ctx, pool.UpdateSectionInput{
			UserID:    u.ID,
			SectionID: input.ID,
			Title:     input.Body.Title,
			X:         input.Body.X,
			Y:         input.Body.Y,
			Width:     input.Body.Width,
			Height:    input.Body.Height,
			Color:     input.Body.Color,
			ZIndex:    input.Body.ZIndex,
		})
		if err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, huma.Error404NotFound("section not found")
			}
			return nil, huma.Error500InternalServerError("update section", err)
		}
		out := &SectionOutput{}
		out.Body.Section = toSectionDTO(row)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-section",
		Method:      http.MethodDelete,
		Path:        "/api/v1/sections/{id}",
		Tags:        []string{"Canvas"},
	}, func(ctx context.Context, input *struct {
		ID uuid.UUID `path:"id"`
	}) (*struct{}, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if err := s.PoolSvc.DeleteSection(ctx, u.ID, input.ID); err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, huma.Error404NotFound("section not found")
			}
			return nil, huma.Error500InternalServerError("delete section", err)
		}
		return &struct{}{}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "batch-canvas-update",
		Method:      http.MethodPost,
		Path:        "/api/v1/canvas/batch",
		Tags:        []string{"Canvas"},
	}, func(ctx context.Context, input *BatchCanvasInput) (*BatchCanvasOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		items := make([]pool.CanvasItemMove, len(input.Body.Items))
		for i, m := range input.Body.Items {
			items[i] = pool.CanvasItemMove{
				ID:           m.ID,
				SectionID:    m.SectionID,
				CanvasPlaced: m.CanvasPlaced,
				CanvasX:      m.CanvasX,
				CanvasY:      m.CanvasY,
				CanvasW:      m.CanvasW,
			}
		}
		sections := make([]pool.CanvasSectionMove, len(input.Body.Sections))
		for i, sm := range input.Body.Sections {
			sections[i] = pool.CanvasSectionMove{
				ID:     sm.ID,
				X:      sm.X,
				Y:      sm.Y,
				Width:  sm.Width,
				Height: sm.Height,
			}
		}
		res, err := s.PoolSvc.BatchUpdateCanvas(ctx, u.ID, items, sections)
		if err != nil {
			if errors.Is(err, pool.ErrInvalidInput) {
				return nil, huma.Error400BadRequest(err.Error())
			}
			return nil, huma.Error500InternalServerError("batch canvas update", err)
		}
		out := &BatchCanvasOutput{}
		out.Body.UpdatedItems = res.UpdatedItems
		out.Body.UpdatedSections = res.UpdatedSections
		return out, nil
	})
}
