package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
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
	accessLimiter := auth.NewIPRateLimiter(20, 10)

	huma.Register(api, huma.Operation{
		OperationID: "list-api-tokens",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/tokens",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*ListTokensOutput, error) {
		u, err := auth.RequireSessionUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("session authentication required")
		}
		rows, err := s.AuthSvc.ListAPITokens(ctx, u.ID)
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
		u, err := auth.RequireSessionUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("session authentication required")
		}
		if !accessLimiter.AllowKey("tok:" + u.ID.String()) {
			return nil, huma.Error429TooManyRequests("too many token requests, try again shortly")
		}
		res, err := s.AuthSvc.CreateAPIToken(ctx, u.ID, input.Body.Name)
		if err != nil {
			if errors.Is(err, auth.ErrInvalidInput) {
				return nil, huma.Error400BadRequest(err.Error())
			}
			return nil, huma.Error500InternalServerError("create token", err)
		}
		out := &CreateTokenOutput{}
		out.Body.RawToken = res.RawToken
		out.Body.Token = APITokenDTO{
			ID:        res.Token.ID,
			Name:      res.Token.Name,
			Prefix:    res.Token.Prefix,
			CreatedAt: res.Token.CreatedAt,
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
		u, err := auth.RequireSessionUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("session authentication required")
		}
		if err := s.AuthSvc.DeleteAPIToken(ctx, u.ID, input.ID); err != nil {
			if errors.Is(err, auth.ErrNotFound) {
				return nil, huma.Error404NotFound("api token not found")
			}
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
		u, err := auth.RequireSessionUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("session authentication required")
		}
		if err := s.AuthSvc.UnlinkTelegram(ctx, u.ID); err != nil {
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
		u, err := auth.RequireSessionUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("session authentication required")
		}
		rows, err := s.AuthSvc.ListInvites(ctx, u)
		if err != nil {
			if errors.Is(err, auth.ErrForbidden) {
				return nil, huma.Error403Forbidden("only owner can manage invites")
			}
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
		u, err := auth.RequireSessionUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("session authentication required")
		}
		if !accessLimiter.AllowKey("inv:" + u.ID.String()) {
			return nil, huma.Error429TooManyRequests("too many invite requests, try again shortly")
		}
		row, err := s.AuthSvc.CreateInvite(ctx, u)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrForbidden):
				return nil, huma.Error403Forbidden("only owner can create invites")
			case errors.Is(err, auth.ErrInvalidInput):
				return nil, huma.Error400BadRequest(err.Error())
			default:
				return nil, huma.Error500InternalServerError("create invite", err)
			}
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
		u, err := auth.RequireSessionUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("session authentication required")
		}
		if err := s.AuthSvc.DeleteInvite(ctx, u, input.Code); err != nil {
			if errors.Is(err, auth.ErrForbidden) {
				return nil, huma.Error403Forbidden("only owner can delete invites")
			}
			if errors.Is(err, auth.ErrNotFound) {
				return nil, huma.Error404NotFound("invite not found")
			}
			return nil, huma.Error500InternalServerError("delete invite", err)
		}
		return &struct{}{}, nil
	})
}
