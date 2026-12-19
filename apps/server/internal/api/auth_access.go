package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/shortid"
)

type CreateTokenInput struct {
	Body struct {
		Name string `json:"name" minLength:"1" maxLength:"64"`
	}
}

type CreateTokenOutput struct {
	Body struct {
		Token    APITokenDTO `json:"token"`
		RawToken string      `json:"raw_token"`
	}
}

type ListTokensOutput struct {
	Body struct {
		Tokens []APITokenDTO `json:"tokens"`
	}
}

type ListInvitesOutput struct {
	Body struct {
		Invites []InviteDTO `json:"invites"`
	}
}

type CreateInviteOutput struct {
	Body struct {
		Invite InviteDTO `json:"invite"`
	}
}

func (s *Server) registerAccessManagement(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-api-tokens",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/tokens",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*ListTokensOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		rows, err := s.Queries.ListAPITokens(ctx, u.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError("list tokens", err)
		}
		out := &ListTokensOutput{}
		out.Body.Tokens = make([]APITokenDTO, 0, len(rows))
		for _, r := range rows {
			out.Body.Tokens = append(out.Body.Tokens, APITokenDTO{
				ID:         r.ID,
				Name:       r.Name,
				Prefix:     r.Prefix,
				LastUsedAt: r.LastUsedAt,
				CreatedAt:  r.CreatedAt,
			})
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-api-token",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/tokens",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *CreateTokenInput) (*CreateTokenOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		raw, prefix, hash, err := auth.GenerateAPIToken()
		if err != nil {
			return nil, huma.Error500InternalServerError("generate token", err)
		}
		row, err := s.Queries.CreateAPIToken(ctx, db.CreateAPITokenParams{
			UserID:    u.ID,
			Name:      strings.TrimSpace(input.Body.Name),
			TokenHash: hash,
			Prefix:    prefix,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("save token", err)
		}
		out := &CreateTokenOutput{}
		out.Body.RawToken = raw
		out.Body.Token = APITokenDTO{
			ID:        row.ID,
			Name:      row.Name,
			Prefix:    row.Prefix,
			CreatedAt: row.CreatedAt,
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-api-token",
		Method:      http.MethodDelete,
		Path:        "/api/v1/auth/tokens/{id}",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *struct {
		ID uuid.UUID `path:"id"`
	}) (*struct{}, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if err := s.Queries.DeleteAPIToken(ctx, db.DeleteAPITokenParams{ID: input.ID, UserID: u.ID}); err != nil {
			return nil, huma.Error500InternalServerError("delete api token", err)
		}
		return &struct{}{}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "unlink-telegram",
		Method:      http.MethodDelete,
		Path:        "/api/v1/auth/telegram",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if err := s.Queries.UnlinkTelegramUser(ctx, u.ID); err != nil {
			return nil, huma.Error500InternalServerError("unlink telegram", err)
		}
		return &struct{}{}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-invites",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/invites",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*ListInvitesOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if u.Role != "owner" {
			return nil, huma.Error403Forbidden("only owner can manage invites")
		}
		rows, err := s.Queries.ListInvitesByCreator(ctx, u.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError("list invites", err)
		}
		out := &ListInvitesOutput{}
		out.Body.Invites = make([]InviteDTO, 0, len(rows))
		for _, r := range rows {
			out.Body.Invites = append(out.Body.Invites, InviteDTO{
				Code:      r.Code,
				UsedAt:    r.UsedAt,
				ExpiresAt: r.ExpiresAt,
				CreatedAt: r.CreatedAt,
			})
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-invite",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/invites",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*CreateInviteOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if u.Role != "owner" {
			return nil, huma.Error403Forbidden("only owner can create invites")
		}
		row, err := s.Queries.CreateInvite(ctx, db.CreateInviteParams{
			Code:      shortid.New(10),
			CreatedBy: u.ID,
			ExpiresAt: time.Now().Add(7 * 24 * time.Hour),
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("create invite", err)
		}
		out := &CreateInviteOutput{}
		out.Body.Invite = InviteDTO{
			Code:      row.Code,
			ExpiresAt: row.ExpiresAt,
			CreatedAt: row.CreatedAt,
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-invite",
		Method:      http.MethodDelete,
		Path:        "/api/v1/auth/invites/{code}",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *struct {
		Code string `path:"code"`
	}) (*struct{}, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if u.Role != "owner" {
			return nil, huma.Error403Forbidden("only owner can delete invites")
		}
		deleted, err := s.Queries.DeleteInvite(ctx, db.DeleteInviteParams{
			Code:      strings.TrimSpace(input.Code),
			CreatedBy: u.ID,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("delete invite", err)
		}
		if deleted == 0 {
			return nil, huma.Error404NotFound("invite not found")
		}
		return &struct{}{}, nil
	})
}
