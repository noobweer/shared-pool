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

type AuthStatusOutput struct {
	Body struct {
		Initialized bool `json:"initialized"`
	}
}

type SetupInput struct {
	Body struct {
		Email       string `json:"email" minLength:"3" format:"email"`
		Password    string `json:"password" minLength:"8"`
		DisplayName string `json:"display_name" minLength:"1"`
	}
}

type RegisterInput struct {
	Body struct {
		InviteCode  string `json:"invite_code" minLength:"4"`
		Email       string `json:"email" minLength:"3" format:"email"`
		Password    string `json:"password" minLength:"8"`
		DisplayName string `json:"display_name" minLength:"1"`
	}
}

type LoginInput struct {
	Body struct {
		Email    string `json:"email" minLength:"3"`
		Password string `json:"password" minLength:"1"`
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

func (s *Server) createSessionCookie(ctx context.Context, userID uuid.UUID) (http.Cookie, error) {
	raw, err := auth.GenerateRandomToken(32)
	if err != nil {
		return http.Cookie{}, err
	}
	if _, err := s.Queries.CreateSession(ctx, db.CreateSessionParams{
		TokenHash: auth.HashToken(raw),
		UserID:    userID,
		ExpiresAt: time.Now().Add(auth.SessionTTL),
	}); err != nil {
		return http.Cookie{}, err
	}
	return http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    raw,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.SecureCookies,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(auth.SessionTTL.Seconds()),
	}, nil
}

func (s *Server) seedDefaultSpaces(ctx context.Context, q *db.Queries, userID uuid.UUID) error {
	defaults := []struct {
		name    string
		icon    string
		isInbox bool
		order   int32
	}{
		{"Inbox", "inbox", true, 0},
		{"Mobile Design", "smartphone", false, 1},
		{"Desktop Design", "monitor", false, 2},
		{"References", "bookmark", false, 3},
	}
	for _, d := range defaults {
		if _, err := q.CreateSpace(ctx, db.CreateSpaceParams{
			ShortID:    shortid.New(6),
			OwnerID:    userID,
			Name:       d.name,
			Icon:       d.icon,
			IsInbox:    d.isInbox,
			Visibility: "private",
			SortOrder:  d.order,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) registerAuth(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "auth-status",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/status",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*AuthStatusOutput, error) {
		count, err := s.Queries.CountUsers(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to check status", err)
		}
		out := &AuthStatusOutput{}
		out.Body.Initialized = count > 0
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "auth-setup",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/setup",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *SetupInput) (*AuthUserOutput, error) {
		count, err := s.Queries.CountUsers(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to check users", err)
		}
		if count > 0 {
			return nil, huma.Error409Conflict("instance already initialized")
		}
		hash, err := auth.HashPassword(input.Body.Password)
		if err != nil {
			return nil, huma.Error500InternalServerError("hash password", err)
		}

		tx, err := s.Pool.Begin(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("begin setup transaction", err)
		}
		defer tx.Rollback(ctx)
		q := s.Queries.WithTx(tx)

		user, err := q.CreateUser(ctx, db.CreateUserParams{
			Email:        strings.TrimSpace(strings.ToLower(input.Body.Email)),
			PasswordHash: hash,
			DisplayName:  strings.TrimSpace(input.Body.DisplayName),
			Role:         "owner",
		})
		if err != nil {
			if isUniqueViolation(err) {
				return nil, huma.Error409Conflict("instance already initialized")
			}
			return nil, huma.Error400BadRequest("could not create owner", err)
		}
		if err := s.seedDefaultSpaces(ctx, q, user.ID); err != nil {
			return nil, huma.Error500InternalServerError("seed default spaces", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, huma.Error500InternalServerError("commit setup", err)
		}

		cookie, err := s.createSessionCookie(ctx, user.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError("create session", err)
		}
		out := &AuthUserOutput{SetCookie: cookie}
		out.Body.User = toUserDTO(user)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "auth-register",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/register",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *RegisterInput) (*AuthUserOutput, error) {
		inviteCode := strings.TrimSpace(input.Body.InviteCode)
		// Validate invite BEFORE running 64MB Argon2id or exposing email uniqueness.
		if _, err := s.Queries.CheckInviteValid(ctx, inviteCode); err != nil {
			return nil, huma.Error400BadRequest("invalid or expired invite code")
		}
		hash, err := auth.HashPassword(input.Body.Password)
		if err != nil {
			return nil, huma.Error500InternalServerError("hash password", err)
		}

		tx, err := s.Pool.Begin(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("begin registration transaction", err)
		}
		defer tx.Rollback(ctx)
		q := s.Queries.WithTx(tx)

		if _, err := q.LockValidInvite(ctx, inviteCode); err != nil {
			return nil, huma.Error400BadRequest("invalid or expired invite code")
		}
		user, err := q.CreateUser(ctx, db.CreateUserParams{
			Email:        strings.TrimSpace(strings.ToLower(input.Body.Email)),
			PasswordHash: hash,
			DisplayName:  strings.TrimSpace(input.Body.DisplayName),
			Role:         "member",
		})
		if err != nil {
			if isUniqueViolation(err) {
				return nil, huma.Error409Conflict("email already registered")
			}
			return nil, huma.Error400BadRequest("could not register user", err)
		}
		if _, err := q.ClaimInvite(ctx, db.ClaimInviteParams{
			Code:   inviteCode,
			UsedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
		}); err != nil {
			return nil, huma.Error400BadRequest("invalid or expired invite code")
		}
		if err := s.seedDefaultSpaces(ctx, q, user.ID); err != nil {
			return nil, huma.Error500InternalServerError("seed default spaces", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, huma.Error500InternalServerError("commit registration", err)
		}

		cookie, err := s.createSessionCookie(ctx, user.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError("create session", err)
		}
		out := &AuthUserOutput{SetCookie: cookie}
		out.Body.User = toUserDTO(user)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "auth-login",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/login",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *LoginInput) (*AuthUserOutput, error) {
		user, err := s.Queries.GetUserByEmail(ctx, strings.TrimSpace(input.Body.Email))
		if err != nil {
			auth.VerifyDummy(input.Body.Password)
			return nil, huma.Error401Unauthorized("invalid email or password")
		}
		if !auth.VerifyPassword(input.Body.Password, user.PasswordHash) {
			return nil, huma.Error401Unauthorized("invalid email or password")
		}
		cookie, err := s.createSessionCookie(ctx, user.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError("create session", err)
		}
		out := &AuthUserOutput{SetCookie: cookie}
		out.Body.User = toUserDTO(user)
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
		if input.Session != "" {
			_ = s.Queries.DeleteSession(ctx, auth.HashToken(input.Session))
		}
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
		name := strings.TrimSpace(input.Body.DisplayName)
		if name == "" {
			return nil, huma.Error400BadRequest("display_name cannot be empty")
		}
		updated, err := s.Queries.UpdateUserDisplayName(ctx, db.UpdateUserDisplayNameParams{
			ID:          u.ID,
			DisplayName: name,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("update profile", err)
		}
		out := &MeOutput{}
		out.Body.User = toUserDTO(updated)
		return out, nil
	})
}
