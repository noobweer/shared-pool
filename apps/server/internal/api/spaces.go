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

type ListSpacesOutput struct {
	Body struct {
		Spaces []SpaceDTO `json:"spaces"`
	}
}

type CreateSpaceInput struct {
	Body struct {
		Name       string `json:"name" minLength:"1" maxLength:"80"`
		Icon       string `json:"icon,omitempty"`
		Visibility string `json:"visibility,omitempty" enum:"private,shared,public_link"`
	}
}

type UpdateSpaceInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Name       *string `json:"name,omitempty"`
		Icon       *string `json:"icon,omitempty"`
		Visibility *string `json:"visibility,omitempty" enum:"private,shared,public_link"`
		SortOrder  *int32  `json:"sort_order,omitempty"`
	}
}

type SpaceOutput struct {
	Body struct {
		Space SpaceDTO `json:"space"`
	}
}

func (s *Server) resolveWritableSpace(ctx context.Context, userID uuid.UUID, spaceID *uuid.UUID) (uuid.UUID, string, string, error) {
	if spaceID != nil && *spaceID != uuid.Nil {
		sp, err := s.Queries.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: *spaceID, UserID: userID})
		if err != nil {
			return uuid.Nil, "", "", huma.Error404NotFound("target space not found or read-only")
		}
		return sp.ID, sp.Name, sp.ShortID, nil
	}
	inbox, err := s.Queries.GetInboxSpace(ctx, userID)
	if err != nil {
		return uuid.Nil, "", "", huma.Error404NotFound("inbox space not found")
	}
	return inbox.ID, inbox.Name, inbox.ShortID, nil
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
		rows, err := s.Queries.ListSpacesForUser(ctx, u.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError("list spaces", err)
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
		icon := strings.TrimSpace(input.Body.Icon)
		if icon == "" {
			icon = "layers"
		}
		vis := input.Body.Visibility
		if vis == "" {
			vis = "private"
		}
		row, err := s.Queries.CreateSpace(ctx, db.CreateSpaceParams{
			ShortID:    shortid.New(6),
			OwnerID:    u.ID,
			Name:       strings.TrimSpace(input.Body.Name),
			Icon:       icon,
			IsInbox:    false,
			Visibility: vis,
			SortOrder:  10,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("create space", err)
		}
		s.publishUserEvent(u.ID, events.Event{Topic: events.TopicSpacesChanged, SpaceID: row.ID.String()})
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
		row, err := s.Queries.UpdateSpace(ctx, db.UpdateSpaceParams{
			ID:         input.ID,
			OwnerID:    u.ID,
			Name:       input.Body.Name,
			Icon:       input.Body.Icon,
			Visibility: input.Body.Visibility,
			SortOrder:  input.Body.SortOrder,
		})
		if err != nil {
			return nil, huma.Error404NotFound("space not found")
		}
		s.publishSpaceEvent(ctx, row.ID, u.ID, events.Event{Topic: events.TopicSpacesChanged, SpaceID: row.ID.String()})
		out := &SpaceOutput{}
		out.Body.Space = toSpaceDTO(row)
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
		audience, _ := s.Queries.ListSpaceAudience(ctx, input.ID)
		mediaPaths, _ := s.Queries.ListSpaceMediaPaths(ctx, input.ID)
		deleted, err := s.Queries.DeleteSpace(ctx, db.DeleteSpaceParams{ID: input.ID, OwnerID: u.ID})
		if err != nil {
			return nil, huma.Error500InternalServerError("delete space", err)
		}
		if deleted == 0 {
			return nil, huma.Error404NotFound("space not found or cannot delete inbox")
		}
		for _, p := range mediaPaths {
			s.Media.Delete(p.MediaPath, p.ThumbPath)
		}
		if s.Events != nil {
			if len(audience) == 0 {
				audience = []uuid.UUID{u.ID}
			}
			s.Events.Publish(audience, events.Event{Topic: events.TopicSpacesChanged, SpaceID: input.ID.String()})
		}
		return &struct{}{}, nil
	})
}
