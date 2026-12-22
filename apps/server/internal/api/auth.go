package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
)

type AuthStatusOutput struct {
	Body struct {
		Initialized bool `json:"initialized"`
	}
}

type SetupInput struct {
	Body struct {
		Email       string `json:"email" minLength:"3" maxLength:"254" format:"email"`
		Password    string `json:"password" minLength:"8" maxLength:"256"`
		DisplayName string `json:"display_name" minLength:"1" maxLength:"64"`
	}
}

type RegisterInput struct {
	Body struct {
		InviteCode  string `json:"invite_code" minLength:"4" maxLength:"64"`
		Email       string `json:"email" minLength:"3" maxLength:"254" format:"email"`
		Password    string `json:"password" minLength:"8" maxLength:"256"`
		DisplayName string `json:"display_name" minLength:"1" maxLength:"64"`
	}
}

type LoginInput struct {
	Body struct {
		Email    string `json:"email" minLength:"3" maxLength:"254"`
		Password string `json:"password" minLength:"1" maxLength:"256"`
	}
}

type AuthUserOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      struct {
		User UserDTO `json:"user"`
	}
}

type MeOutput struct {
	Body struct {
		User UserDTO `json:"user"`
	}
}

type UpdateMeInput struct {
	Body struct {
		DisplayName string `json:"display_name" minLength:"1" maxLength:"64"`
	}
}

func (s *Server) sessionCookie(rawToken string) http.Cookie {
	return http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    rawToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.SecureCookies,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(auth.SessionTTL.Seconds()),
	}
}

func (s *Server) registerAuth(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "auth-status",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/status",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*AuthStatusOutput, error) {
		initialized, err := s.AuthSvc.IsInitialized(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to check status", err)
		}
		out := &AuthStatusOutput{}
		out.Body.Initialized = initialized
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "auth-setup",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/setup",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *SetupInput) (*AuthUserOutput, error) {
		res, err := s.AuthSvc.SetupOwner(ctx, input.Body.Email, input.Body.Password, input.Body.DisplayName)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrAlreadyInitialized):
				return nil, huma.Error409Conflict("instance already initialized")
			case errors.Is(err, auth.ErrInvalidInput):
				return nil, huma.Error400BadRequest("could not create owner")
			default:
				return nil, huma.Error500InternalServerError("setup failed", err)
			}
		}
		out := &AuthUserOutput{SetCookie: s.sessionCookie(res.RawToken)}
		out.Body.User = toUserDTO(res.User)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "auth-register",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/register",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *RegisterInput) (*AuthUserOutput, error) {
		res, err := s.AuthSvc.RegisterWithInvite(ctx, input.Body.InviteCode, input.Body.Email, input.Body.Password, input.Body.DisplayName)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrInvalidInvite):
				return nil, huma.Error400BadRequest("invalid or expired invite code")
			case errors.Is(err, auth.ErrEmailTaken):
				return nil, huma.Error409Conflict("email already registered")
			case errors.Is(err, auth.ErrInvalidInput):
				return nil, huma.Error400BadRequest("could not register user")
			default:
				return nil, huma.Error500InternalServerError("registration failed", err)
			}
		}
		out := &AuthUserOutput{SetCookie: s.sessionCookie(res.RawToken)}
		out.Body.User = toUserDTO(res.User)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "auth-login",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/login",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *LoginInput) (*AuthUserOutput, error) {
		res, err := s.AuthSvc.Login(ctx, input.Body.Email, input.Body.Password)
		if err != nil {
			if errors.Is(err, auth.ErrInvalidCredentials) {
				return nil, huma.Error401Unauthorized("invalid email or password")
			}
			return nil, huma.Error500InternalServerError("login failed", err)
		}
		out := &AuthUserOutput{SetCookie: s.sessionCookie(res.RawToken)}
		out.Body.User = toUserDTO(res.User)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "auth-logout",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/logout",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *struct {
		Session string `cookie:"sp_session"`
	}) (*struct {
		SetCookie http.Cookie `header:"Set-Cookie"`
	}, error) {
		s.AuthSvc.Logout(ctx, input.Session, uuid.Nil)
		return &struct {
			SetCookie http.Cookie `header:"Set-Cookie"`
		}{
			SetCookie: http.Cookie{
				Name:     auth.SessionCookieName,
				Value:    "",
				Path:     "/",
				HttpOnly: true,
				Secure:   s.SecureCookies,
				SameSite: http.SameSiteLaxMode,
				MaxAge:   -1,
			},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "auth-me",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/me",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*MeOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		out := &MeOutput{}
		out.Body.User = toUserDTO(*u)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "auth-update-me",
		Method:      http.MethodPatch,
		Path:        "/api/v1/auth/me",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *UpdateMeInput) (*MeOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		updated, err := s.AuthSvc.UpdateDisplayName(ctx, u.ID, input.Body.DisplayName)
		if err != nil {
			if errors.Is(err, auth.ErrInvalidInput) {
				return nil, huma.Error400BadRequest("display_name cannot be empty")
			}
			return nil, huma.Error500InternalServerError("update profile", err)
		}
		out := &MeOutput{}
		out.Body.User = toUserDTO(updated)
		return out, nil
	})
}
