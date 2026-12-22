package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/ai"
	"github.com/shared-pool/server/internal/auth"
	"github.com/shared-pool/server/internal/pool"
)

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

func (s *Server) registerAI(api huma.API) {
	aiLimiter := auth.NewIPRateLimiter(15, 6)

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
		st := s.PoolSvc.AIStatus(ctx, u.ID)
		out := &AIStatusOutput{}
		out.Body.Configured = st.Configured
		out.Body.Model = st.Model
		out.Body.PendingCount = st.PendingCount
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
		if err := s.PoolSvc.ReEnrichItem(ctx, u.ID, input.ID); err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, huma.Error404NotFound("item not found")
			}
			return nil, huma.Error500InternalServerError("reset enrichment", err)
		}
		return &struct{}{}, nil
	})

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
		if !aiLimiter.AllowKey("triage:" + u.ID.String()) {
			return nil, huma.Error429TooManyRequests("too many AI requests, try again shortly")
		}
		suggestions, mode, err := s.PoolSvc.PreviewInboxTriage(ctx, u.ID)
		if err != nil {
			switch {
			case errors.Is(err, pool.ErrUnavailable):
				return nil, huma.Error503ServiceUnavailable("AI service unavailable")
			case errors.Is(err, pool.ErrNotFound):
				return nil, huma.Error404NotFound("inbox space not found")
			default:
				return nil, huma.Error500InternalServerError("triage failed", err)
			}
		}
		out := &TriagePreviewOutput{}
		out.Body.Mode = mode
		out.Body.Suggestions = suggestions
		return out, nil
	})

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
		moves := make([]pool.TriageMove, len(input.Body.Moves))
		for i, mv := range input.Body.Moves {
			moves[i] = pool.TriageMove{ItemID: mv.ItemID, TargetSpaceID: mv.TargetSpaceID}
		}
		moved, err := s.PoolSvc.ApplyInboxTriage(ctx, u.ID, moves)
		if err != nil {
			return nil, huma.Error500InternalServerError("apply triage", err)
		}
		out := &ApplyTriageOutput{}
		out.Body.Moved = moved
		return out, nil
	})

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
		if !aiLimiter.AllowKey("organize:" + u.ID.String()) {
			return nil, huma.Error429TooManyRequests("too many AI requests, try again shortly")
		}
		plan, err := s.PoolSvc.PreviewAutoOrganize(ctx, u.ID, input.SpaceID, input.Body.OnlyUnplaced)
		if err != nil {
			switch {
			case errors.Is(err, pool.ErrUnavailable):
				return nil, huma.Error503ServiceUnavailable("AI service unavailable")
			case errors.Is(err, pool.ErrNotFound):
				return nil, huma.Error404NotFound("space not found or read-only")
			default:
				return nil, huma.Error500InternalServerError("build plan", err)
			}
		}
		out := &AutoOrganizePreviewOutput{}
		out.Body.Plan = *plan
		return out, nil
	})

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
		if len(input.Body.Plan.Sections) > 50 || len(input.Body.Plan.Placements) > 200 {
			return nil, huma.Error400BadRequest("auto-organize plan exceeds maximum allowed size (50 sections, 200 placements)")
		}
		res, err := s.PoolSvc.ApplyAutoOrganize(ctx, u.ID, input.SpaceID, input.Body.Plan)
		if err != nil {
			switch {
			case errors.Is(err, pool.ErrNotFound):
				return nil, huma.Error404NotFound("space not found or read-only")
			case errors.Is(err, pool.ErrInvalidInput):
				return nil, huma.Error400BadRequest(err.Error())
			default:
				return nil, huma.Error500InternalServerError("apply auto-organize", err)
			}
		}
		out := &ApplyAutoOrganizeOutput{}
		out.Body.CreatedSectionIDs = res.CreatedSectionIDs
		out.Body.UpdatedItems = res.UpdatedItems
		return out, nil
	})
}
