package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/ai"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/shortid"
)

type SectionDTO struct {
	ID        uuid.UUID `json:"id"`
	ShortID   string    `json:"short_id"`
	RefTag    string    `json:"ref_tag"`
	SpaceID   uuid.UUID `json:"space_id"`
	Title     string    `json:"title"`
	X         float64   `json:"x"`
	Y         float64   `json:"y"`
	Width     float64   `json:"width"`
	Height    float64   `json:"height"`
	Color     string    `json:"color"`
	ZIndex    int32     `json:"z_index"`
	CreatedAt time.Time `json:"created_at"`
}

func toSectionDTO(sec db.Section) SectionDTO {
	return SectionDTO{
		ID:        sec.ID,
		ShortID:   sec.ShortID,
		RefTag:    "pool:" + sec.ShortID,
		SpaceID:   sec.SpaceID,
		Title:     sec.Title,
		X:         sec.X,
		Y:         sec.Y,
		Width:     sec.Width,
		Height:    sec.Height,
		Color:     sec.Color,
		ZIndex:    sec.ZIndex,
		CreatedAt: sec.CreatedAt,
	}
}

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

// --- AI DTOs ---

type AIStatusOutput struct {
	Body struct {
		Configured   bool   `json:"configured"`
		Model        string `json:"model"`
		PendingCount int32  `json:"pending_count"`
	}
}

type TriagePreviewOutput struct {
	Body struct {
		Mode        string                `json:"mode"`
		Suggestions []ai.TriageSuggestion `json:"suggestions"`
	}
}

type ApplyTriageMove struct {
	ItemID        uuid.UUID `json:"item_id"`
	TargetSpaceID uuid.UUID `json:"target_space_id"`
}

type ApplyTriageInput struct {
	Body struct {
		Moves []ApplyTriageMove `json:"moves" maxItems:"100"`
	}
}

type ApplyTriageOutput struct {
	Body struct {
		Moved int `json:"moved"`
	}
}

type AutoOrganizePreviewInput struct {
	SpaceID uuid.UUID `path:"space_id"`
	Body    struct {
		OnlyUnplaced bool `json:"only_unplaced,omitempty"`
	}
}

type AutoOrganizePreviewOutput struct {
	Body struct {
		Plan ai.AutoOrganizePlan `json:"plan"`
	}
}

type ApplyAutoOrganizeInput struct {
	SpaceID uuid.UUID `path:"space_id"`
	Body    struct {
		Plan ai.AutoOrganizePlan `json:"plan"`
	}
}

type ApplyAutoOrganizeOutput struct {
	Body struct {
		CreatedSectionIDs []uuid.UUID `json:"created_section_ids"`
		UpdatedItems      int         `json:"updated_items"`
	}
}

func (s *Server) registerCanvasAndAI(api huma.API) {
	aiLimiter := auth.NewIPRateLimiter(15, 6)

	// List sections in a space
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

	// Create section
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
		out := &SectionOutput{}
		out.Body.Section = toSectionDTO(row)
		return out, nil
	})

	// Update section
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
		out := &SectionOutput{}
		out.Body.Section = toSectionDTO(row)
		return out, nil
	})

	// Delete section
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
		return &struct{}{}, nil
	})

	// Batch canvas positions update (drag end / multi-move / undo)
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
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, huma.Error500InternalServerError("commit canvas batch", err)
		}
		return out, nil
	})

	// --- AI Endpoints ---

	huma.Register(api, huma.Operation{
		OperationID: "ai-status",
		Method:      http.MethodGet,
		Path:        "/api/v1/ai/status",
		Tags:        []string{"AI"},
	}, func(ctx context.Context, _ *struct{}) (*AIStatusOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		pending, _ := s.Queries.CountPendingEnrichmentForUser(ctx, u.ID)
		out := &AIStatusOutput{}
		if s.AI != nil {
			out.Body.Configured = s.AI.Configured()
			out.Body.Model = s.AI.ModelName()
		}
		out.Body.PendingCount = pending
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "re-enrich-item",
		Method:      http.MethodPost,
		Path:        "/api/v1/items/{id}/enrich",
		Tags:        []string{"AI"},
	}, func(ctx context.Context, input *struct {
		ID uuid.UUID `path:"id"`
	}) (*struct{}, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if !aiLimiter.AllowKey("enrich:" + u.ID.String()) {
			return nil, huma.Error429TooManyRequests("too many AI requests, try again shortly")
		}
		if _, err := s.Queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{ID: input.ID, UserID: u.ID}); err != nil {
			return nil, huma.Error404NotFound("item not found")
		}
		_ = s.Queries.ResetItemEnrichment(ctx, input.ID)
		if s.AI != nil {
			s.AI.Wake()
		}
		return &struct{}{}, nil
	})

	// Inbox Triage preview
	huma.Register(api, huma.Operation{
		OperationID: "preview-inbox-triage",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/triage-inbox",
		Tags:        []string{"AI"},
	}, func(ctx context.Context, _ *struct{}) (*TriagePreviewOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if s.AI == nil {
			return nil, huma.Error503ServiceUnavailable("AI service unavailable")
		}
		if !aiLimiter.AllowKey("triage:" + u.ID.String()) {
			return nil, huma.Error429TooManyRequests("too many AI requests, try again shortly")
		}
		inbox, err := s.Queries.GetInboxSpace(ctx, u.ID)
		if err != nil {
			return nil, huma.Error404NotFound("inbox space not found")
		}
		items, err := s.Queries.ListItemsBySpaceRaw(ctx, inbox.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError("list inbox items", err)
		}
		spaces, err := s.Queries.ListWritableSpacesForUser(ctx, u.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError("list spaces", err)
		}
		if len(items) > 30 {
			items = items[:30]
		}
		suggestions, mode, err := s.AI.SuggestInboxTriage(ctx, items, spaces)
		if err != nil {
			return nil, huma.Error500InternalServerError("triage failed", err)
		}
		out := &TriagePreviewOutput{}
		out.Body.Mode = mode
		out.Body.Suggestions = suggestions
		return out, nil
	})

	// Inbox Triage apply
	huma.Register(api, huma.Operation{
		OperationID: "apply-inbox-triage",
		Method:      http.MethodPost,
		Path:        "/api/v1/ai/apply-triage",
		Tags:        []string{"AI"},
	}, func(ctx context.Context, input *ApplyTriageInput) (*ApplyTriageOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		tx, err := s.Pool.Begin(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("begin triage transaction", err)
		}
		defer tx.Rollback(ctx)
		q := s.Queries.WithTx(tx)

		out := &ApplyTriageOutput{}
		for _, mv := range input.Body.Moves {
			if _, err := q.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{ID: mv.ItemID, UserID: u.ID}); err != nil {
				continue
			}
			if _, err := q.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: mv.TargetSpaceID, UserID: u.ID}); err != nil {
				continue
			}
			if _, err := q.MoveItemToSpaceAndSection(ctx, db.MoveItemToSpaceAndSectionParams{
				ID:           mv.ItemID,
				SpaceID:      mv.TargetSpaceID,
				SectionID:    uuid.NullUUID{},
				CanvasPlaced: false,
			}); err == nil {
				out.Body.Moved++
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, huma.Error500InternalServerError("commit triage", err)
		}
		return out, nil
	})

	// Canvas Auto-Organize preview
	huma.Register(api, huma.Operation{
		OperationID: "preview-auto-organize",
		Method:      http.MethodPost,
		Path:        "/api/v1/spaces/{space_id}/auto-organize",
		Tags:        []string{"AI", "Canvas"},
	}, func(ctx context.Context, input *AutoOrganizePreviewInput) (*AutoOrganizePreviewOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if s.AI == nil {
			return nil, huma.Error503ServiceUnavailable("AI service unavailable")
		}
		if !aiLimiter.AllowKey("organize:" + u.ID.String()) {
			return nil, huma.Error429TooManyRequests("too many AI requests, try again shortly")
		}
		if _, err := s.Queries.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: input.SpaceID, UserID: u.ID}); err != nil {
			return nil, huma.Error404NotFound("space not found or read-only")
		}
		allItems, err := s.Queries.ListItemsBySpaceRaw(ctx, input.SpaceID)
		if err != nil {
			return nil, huma.Error500InternalServerError("list space items", err)
		}
		filtered := make([]db.Item, 0, len(allItems))
		for _, it := range allItems {
			if input.Body.OnlyUnplaced && it.CanvasPlaced {
				continue
			}
			filtered = append(filtered, it)
		}
		sections, err := s.Queries.ListSectionsBySpace(ctx, input.SpaceID)
		if err != nil {
			return nil, huma.Error500InternalServerError("list sections", err)
		}
		plan, err := s.AI.BuildAutoOrganizePlan(ctx, filtered, sections)
		if err != nil {
			return nil, huma.Error500InternalServerError("build plan", err)
		}
		out := &AutoOrganizePreviewOutput{}
		out.Body.Plan = *plan
		return out, nil
	})

	// Canvas Auto-Organize apply
	huma.Register(api, huma.Operation{
		OperationID: "apply-auto-organize",
		Method:      http.MethodPost,
		Path:        "/api/v1/spaces/{space_id}/auto-organize/apply",
		Tags:        []string{"AI", "Canvas"},
	}, func(ctx context.Context, input *ApplyAutoOrganizeInput) (*ApplyAutoOrganizeOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if _, err := s.Queries.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: input.SpaceID, UserID: u.ID}); err != nil {
			return nil, huma.Error404NotFound("space not found or read-only")
		}

		tx, err := s.Pool.Begin(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("begin auto-organize transaction", err)
		}
		defer tx.Rollback(ctx)
		q := s.Queries.WithTx(tx)

		out := &ApplyAutoOrganizeOutput{}
		out.Body.CreatedSectionIDs = []uuid.UUID{}
		sectionByTitle := map[string]uuid.UUID{}

		for _, ps := range input.Body.Plan.Sections {
			secW := ps.Width
			if secW < 240 {
				secW = 640
			}
			secH := ps.Height
			if secH < 180 {
				secH = 420
			}
			secTitle := strings.TrimSpace(ps.Title)
			if secTitle == "" {
				secTitle = "Section"
			}
			secColor := strings.TrimSpace(ps.Color)
			if secColor == "" {
				secColor = "neutral"
			}
			if ps.ExistingID != nil && *ps.ExistingID != uuid.Nil {
				x, y, w, h := ps.X, ps.Y, secW, secH
				if updated, err := q.UpdateSectionScoped(ctx, db.UpdateSectionScopedParams{
					ID:      *ps.ExistingID,
					SpaceID: input.SpaceID,
					X:       &x,
					Y:       &y,
					Width:   &w,
					Height:  &h,
				}); err == nil {
					sectionByTitle[ps.Title] = updated.ID
					continue
				}
			}
			created, err := q.CreateSection(ctx, db.CreateSectionParams{
				ShortID: "sec_" + shortid.New(6),
				SpaceID: input.SpaceID,
				Title:   secTitle,
				X:       ps.X,
				Y:       ps.Y,
				Width:   secW,
				Height:  secH,
				Color:   secColor,
				ZIndex:  0,
			})
			if err == nil {
				sectionByTitle[ps.Title] = created.ID
				out.Body.CreatedSectionIDs = append(out.Body.CreatedSectionIDs, created.ID)
			}
		}

		for _, pl := range input.Body.Plan.Placements {
			secNull := uuid.NullUUID{}
			if id, ok := sectionByTitle[pl.SectionTitle]; ok {
				secNull = uuid.NullUUID{UUID: id, Valid: true}
			} else if pl.SectionID != nil && *pl.SectionID != uuid.Nil {
				if sec, sErr := q.GetSectionWritableByUser(ctx, db.GetSectionWritableByUserParams{ID: *pl.SectionID, UserID: u.ID}); sErr == nil && sec.SpaceID == input.SpaceID {
					secNull = uuid.NullUUID{UUID: sec.ID, Valid: true}
				}
			}
			w := pl.Width
			if w < 180 {
				w = 280
			}
			if _, err := q.UpdateItemCanvasPlacementScoped(ctx, db.UpdateItemCanvasPlacementScopedParams{
				ID:           pl.ItemID,
				SpaceID:      input.SpaceID,
				SectionID:    secNull,
				CanvasPlaced: true,
				CanvasX:      pl.X,
				CanvasY:      pl.Y,
				CanvasW:      w,
			}); err == nil {
				out.Body.UpdatedItems++
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, huma.Error500InternalServerError("commit auto-organize", err)
		}
		return out, nil
	})
}
