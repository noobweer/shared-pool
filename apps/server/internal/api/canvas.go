package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/events"
	"github.com/shared-pool/server/internal/shortid"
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
		if _, err := s.Queries.GetSpaceForUser(ctx, db.GetSpaceForUserParams{ID: input.SpaceID, UserID: u.ID}); err != nil {
			return nil, huma.Error404NotFound("space not found")
		}
		rows, err := s.Queries.ListSectionsBySpace(ctx, input.SpaceID)
		if err != nil {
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
		if _, err := s.Queries.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: input.SpaceID, UserID: u.ID}); err != nil {
			return nil, huma.Error404NotFound("space not found or read-only")
		}
		w := input.Body.Width
		if w < 240 {
			w = 640
		}
		h := input.Body.Height
		if h < 180 {
			h = 420
		}
		color := strings.TrimSpace(input.Body.Color)
		if color == "" {
			color = "neutral"
		}
		row, err := s.Queries.CreateSection(ctx, db.CreateSectionParams{
			ShortID: "sec_" + shortid.New(6),
			SpaceID: input.SpaceID,
			Title:   strings.TrimSpace(input.Body.Title),
			X:       input.Body.X,
			Y:       input.Body.Y,
			Width:   w,
			Height:  h,
			Color:   color,
			ZIndex:  0,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("create section", err)
		}
		s.publishSpaceEvent(ctx, row.SpaceID, u.ID, events.Event{Topic: events.TopicSectionsChanged, SpaceID: row.SpaceID.String()})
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
		sec, err := s.Queries.GetSectionWritableByUser(ctx, db.GetSectionWritableByUserParams{ID: input.ID, UserID: u.ID})
		if err != nil {
			return nil, huma.Error404NotFound("section not found")
		}
		row, err := s.Queries.UpdateSectionScoped(ctx, db.UpdateSectionScopedParams{
			ID:      sec.ID,
			SpaceID: sec.SpaceID,
			Title:   input.Body.Title,
			X:       input.Body.X,
			Y:       input.Body.Y,
			Width:   input.Body.Width,
			Height:  input.Body.Height,
			Color:   input.Body.Color,
			ZIndex:  input.Body.ZIndex,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("update section", err)
		}
		s.publishSpaceEvent(ctx, row.SpaceID, u.ID, events.Event{Topic: events.TopicSectionsChanged, SpaceID: row.SpaceID.String()})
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
		sec, err := s.Queries.GetSectionWritableByUser(ctx, db.GetSectionWritableByUserParams{ID: input.ID, UserID: u.ID})
		if err != nil {
			return nil, huma.Error404NotFound("section not found")
		}
		if err := s.Queries.DeleteSectionScoped(ctx, db.DeleteSectionScopedParams{ID: sec.ID, SpaceID: sec.SpaceID}); err != nil {
			return nil, huma.Error500InternalServerError("delete section", err)
		}
		s.publishSpaceEvent(ctx, sec.SpaceID, u.ID, events.Event{Topic: events.TopicSectionsChanged, SpaceID: sec.SpaceID.String()})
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
		tx, err := s.Pool.Begin(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("begin batch transaction", err)
		}
		defer tx.Rollback(ctx)
		q := s.Queries.WithTx(tx)

		out := &BatchCanvasOutput{}
		touchedSpaces := make(map[uuid.UUID]struct{})
		for _, m := range input.Body.Items {
			item, err := q.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{ID: m.ID, UserID: u.ID})
			if err != nil {
				continue
			}
			secNull := uuid.NullUUID{}
			if m.SectionID != nil && *m.SectionID != uuid.Nil {
				sec, sErr := q.GetSectionWritableByUser(ctx, db.GetSectionWritableByUserParams{ID: *m.SectionID, UserID: u.ID})
				if sErr == nil && sec.SpaceID == item.SpaceID {
					secNull = uuid.NullUUID{UUID: sec.ID, Valid: true}
				}
			}
			w := m.CanvasW
			if w < 180 {
				w = 280
			}
			if _, err := q.UpdateItemCanvasPlacementScoped(ctx, db.UpdateItemCanvasPlacementScopedParams{
				ID:           item.ID,
				SpaceID:      item.SpaceID,
				SectionID:    secNull,
				CanvasPlaced: m.CanvasPlaced,
				CanvasX:      m.CanvasX,
				CanvasY:      m.CanvasY,
				CanvasW:      w,
			}); err == nil {
				out.Body.UpdatedItems++
				touchedSpaces[item.SpaceID] = struct{}{}
			}
		}
		for _, sm := range input.Body.Sections {
			sec, err := q.GetSectionWritableByUser(ctx, db.GetSectionWritableByUserParams{ID: sm.ID, UserID: u.ID})
			if err != nil {
				continue
			}
			x, y, w, h := sm.X, sm.Y, sm.Width, sm.Height
			if _, err := q.UpdateSectionScoped(ctx, db.UpdateSectionScopedParams{
				ID:      sec.ID,
				SpaceID: sec.SpaceID,
				X:       &x,
				Y:       &y,
				Width:   &w,
				Height:  &h,
			}); err == nil {
				out.Body.UpdatedSections++
				touchedSpaces[sec.SpaceID] = struct{}{}
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, huma.Error500InternalServerError("commit canvas batch", err)
		}
		for spID := range touchedSpaces {
			s.publishSpaceEvent(ctx, spID, u.ID, events.Event{Topic: events.TopicSectionsChanged, SpaceID: spID.String()})
		}
		return out, nil
	})
}
