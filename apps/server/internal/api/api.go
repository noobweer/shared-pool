package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shared-pool/server/internal/ai"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/extract"
	"github.com/shared-pool/server/internal/media"
	"github.com/shared-pool/server/internal/shortid"
)

type Server struct {
	Pool          *pgxpool.Pool
	Queries       *db.Queries
	Extractor     *extract.Extractor
	Media         *media.Store
	AI            *ai.Service
	SecureCookies bool
}

func NewHumaAPI(mux *http.ServeMux, s *Server) huma.API {
	cfg := huma.DefaultConfig("Shared Pool API", "0.2.0")
	cfg.DocsPath = "/docs"
	cfg.OpenAPIPath = "/openapi"
	api := humago.New(mux, cfg)

	s.registerHealth(api)
	s.registerAuth(api)
	s.registerSpaces(api)
	s.registerItems(api)
	s.registerCanvasAndAI(api)
	s.registerUploadHandler(mux)

	return api
}

// --- Health ---

type HealthOutput struct {
	Body struct {
		Status string `json:"status"`
	}
}

func (s *Server) registerHealth(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "health-check",
		Method:      http.MethodGet,
		Path:        "/api/v1/health",
		Tags:        []string{"System"},
	}, func(ctx context.Context, input *struct{}) (*HealthOutput, error) {
		if s.Pool != nil {
			pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			if err := s.Pool.Ping(pingCtx); err != nil {
				return nil, huma.Error503ServiceUnavailable("database unavailable", err)
			}
		}
		out := &HealthOutput{}
		out.Body.Status = "ok"
		return out, nil
	})
}

// --- Auth ---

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

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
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
		// Validate invite BEFORE running 64MB Argon2id or exposing email uniqueness (prevents enumeration + DoS).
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

		// Lock and re-verify invite before inserting user so invalid/raced invites always return 400 (never 409).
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
		_ = s.Queries.DeleteAPIToken(ctx, db.DeleteAPITokenParams{ID: input.ID, UserID: u.ID})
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
		code := shortid.New(10)
		row, err := s.Queries.CreateInvite(ctx, db.CreateInviteParams{
			Code:      code,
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
}

// --- Spaces ---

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
		out := &SpaceOutput{}
		out.Body.Space = SpaceDTO{
			ID:         row.ID,
			ShortID:    row.ShortID,
			Name:       row.Name,
			Icon:       row.Icon,
			IsInbox:    row.IsInbox,
			Visibility: row.Visibility,
			SortOrder:  row.SortOrder,
			CreatedAt:  row.CreatedAt,
		}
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
		out := &SpaceOutput{}
		out.Body.Space = SpaceDTO{
			ID:         row.ID,
			ShortID:    row.ShortID,
			Name:       row.Name,
			Icon:       row.Icon,
			IsInbox:    row.IsInbox,
			Visibility: row.Visibility,
			SortOrder:  row.SortOrder,
			CreatedAt:  row.CreatedAt,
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
		return &struct{}{}, nil
	})
}

// --- Items ---

type ListItemsInput struct {
	SpaceID string `query:"space_id"`
	Kind    string `query:"kind"`
	Tag     string `query:"tag"`
	Query   string `query:"q"`
	Limit   int32  `query:"limit" default:"60" minimum:"1" maximum:"200"`
	Offset  int32  `query:"offset" default:"0" minimum:"0"`
}

type ListItemsOutput struct {
	Body struct {
		Items []ItemDTO `json:"items"`
	}
}

type CreateItemInput struct {
	Body struct {
		URL      string     `json:"url" minLength:"3"`
		SpaceID  *uuid.UUID `json:"space_id,omitempty"`
		Title    string     `json:"title,omitempty"`
		UserNote string     `json:"user_note,omitempty"`
		Tags     []string   `json:"tags,omitempty"`
		Force    bool       `json:"force,omitempty"`
	}
}

type ItemOutput struct {
	Body struct {
		Item      ItemDTO `json:"item"`
		Duplicate bool    `json:"duplicate,omitempty"`
	}
}

type UpdateItemInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		SpaceID      *uuid.UUID `json:"space_id,omitempty"`
		Title        *string    `json:"title,omitempty"`
		UserNote     *string    `json:"user_note,omitempty"`
		Tags         []string   `json:"tags,omitempty"`
		CanvasPlaced *bool      `json:"canvas_placed,omitempty"`
		CanvasX      *float64   `json:"canvas_x,omitempty"`
		CanvasY      *float64   `json:"canvas_y,omitempty"`
		CanvasW      *float64   `json:"canvas_w,omitempty"`
	}
}

type ListTagsOutput struct {
	Body struct {
		Tags []TagCountDTO `json:"tags"`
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

func normalizeTags(tags []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		c := strings.ToLower(strings.TrimSpace(t))
		c = strings.TrimPrefix(c, "#")
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

func (s *Server) registerItems(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "list-items",
		Method:      http.MethodGet,
		Path:        "/api/v1/items",
		Tags:        []string{"Items"},
	}, func(ctx context.Context, input *ListItemsInput) (*ListItemsOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}

		params := db.ListItemsParams{
			UserID:      u.ID,
			LimitCount:  input.Limit,
			OffsetCount: input.Offset,
		}
		if input.SpaceID != "" {
			if id, err := uuid.Parse(input.SpaceID); err == nil {
				params.SpaceID = uuid.NullUUID{UUID: id, Valid: true}
			}
		}
		if input.Kind != "" {
			k := input.Kind
			params.Kind = &k
		}
		if input.Tag != "" {
			t := strings.ToLower(strings.TrimSpace(input.Tag))
			params.Tag = &t
		}
		if q := strings.TrimSpace(input.Query); q != "" {
			params.Query = &q
		}

		rows, err := s.Queries.ListItems(ctx, params)
		if err != nil {
			return nil, huma.Error500InternalServerError("list items", err)
		}
		out := &ListItemsOutput{}
		out.Body.Items = make([]ItemDTO, 0, len(rows))
		for _, r := range rows {
			item := db.Item{
				ID: r.ID, ShortID: r.ShortID, SpaceID: r.SpaceID, SectionID: r.SectionID,
				CreatedBy: r.CreatedBy, Kind: r.Kind, Url: r.Url, CanonicalUrl: r.CanonicalUrl,
				Domain: r.Domain, Title: r.Title, AiSummary: r.AiSummary, UserNote: r.UserNote,
				UserNoteEn: r.UserNoteEn, Tags: r.Tags, MediaPath: r.MediaPath, ThumbPath: r.ThumbPath,
				MediaWidth: r.MediaWidth, MediaHeight: r.MediaHeight, CanvasPlaced: r.CanvasPlaced,
				CanvasX: r.CanvasX, CanvasY: r.CanvasY, CanvasW: r.CanvasW,
				EnrichmentStatus: r.EnrichmentStatus, RawMeta: r.RawMeta,
				CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			}
			out.Body.Items = append(out.Body.Items, toItemDTO(item, r.SpaceName, r.SpaceShortID))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create-item",
		Method:      http.MethodPost,
		Path:        "/api/v1/items",
		Tags:        []string{"Items"},
	}, func(ctx context.Context, input *CreateItemInput) (*ItemOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}

		spaceID, spaceName, spaceShortID, err := s.resolveWritableSpace(ctx, u.ID, input.Body.SpaceID)
		if err != nil {
			return nil, err
		}

		extracted, err := s.Extractor.Extract(ctx, input.Body.URL)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid url", err)
		}

		// Soft deduplication check unless force=true.
		if !input.Body.Force {
			canon := extracted.CanonicalURL
			existing, err := s.Queries.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{
				UserID:       u.ID,
				CanonicalUrl: &canon,
			})
			if err == nil {
				item := db.Item{
					ID: existing.ID, ShortID: existing.ShortID, SpaceID: existing.SpaceID, SectionID: existing.SectionID,
					CreatedBy: existing.CreatedBy, Kind: existing.Kind, Url: existing.Url, CanonicalUrl: existing.CanonicalUrl,
					Domain: existing.Domain, Title: existing.Title, AiSummary: existing.AiSummary, UserNote: existing.UserNote,
					UserNoteEn: existing.UserNoteEn, Tags: existing.Tags, MediaPath: existing.MediaPath, ThumbPath: existing.ThumbPath,
					MediaWidth: existing.MediaWidth, MediaHeight: existing.MediaHeight, CanvasPlaced: existing.CanvasPlaced,
					CanvasX: existing.CanvasX, CanvasY: existing.CanvasY, CanvasW: existing.CanvasW,
					EnrichmentStatus: existing.EnrichmentStatus, RawMeta: existing.RawMeta,
					CreatedAt: existing.CreatedAt, UpdatedAt: existing.UpdatedAt,
				}
				out := &ItemOutput{}
				out.Body.Duplicate = true
				out.Body.Item = toItemDTO(item, existing.SpaceName, existing.SpaceShortID)
				return out, nil
			}
		}

		sid := shortid.New(6)
		var mediaPath, thumbPath string
		var mediaW, mediaH int32
		if extracted.ImageURL != "" {
			if rc, err := s.Extractor.DownloadImage(ctx, extracted.ImageURL, extracted.URL); err == nil {
				if stored, err := s.Media.SaveImage(sid, rc); err == nil {
					mediaPath = stored.MediaPath
					thumbPath = stored.ThumbPath
					mediaW = int32(stored.Width)
					mediaH = int32(stored.Height)
				}
				rc.Close()
			}
		}

		title := strings.TrimSpace(input.Body.Title)
		if title == "" {
			title = extracted.Title
		}
		summary := extracted.Summary
		if extracted.Kind == "youtube" {
			summary = "" // Per spec: minimal YouTube card (no description bloat)
		}

		rawMetaBytes, _ := json.Marshal(extracted.RawMeta)
		urlPtr := &extracted.URL
		canonPtr := &extracted.CanonicalURL

		created, err := s.Queries.CreateItem(ctx, db.CreateItemParams{
			ShortID:          sid,
			SpaceID:          spaceID,
			CreatedBy:        u.ID,
			Kind:             extracted.Kind,
			Url:              urlPtr,
			CanonicalUrl:     canonPtr,
			Domain:           extracted.Domain,
			Title:            title,
			AiSummary:        summary,
			UserNote:         strings.TrimSpace(input.Body.UserNote),
			UserNoteEn:       "",
			Tags:             normalizeTags(input.Body.Tags),
			MediaPath:        mediaPath,
			ThumbPath:        thumbPath,
			MediaWidth:       mediaW,
			MediaHeight:      mediaH,
			CanvasPlaced:     false,
			CanvasX:          0,
			CanvasY:          0,
			CanvasW:          280,
			EnrichmentStatus: "pending",
			RawMeta:          rawMetaBytes,
		})
		if err != nil {
			s.Media.Delete(mediaPath, thumbPath)
			return nil, huma.Error500InternalServerError("create item", err)
		}

		if s.AI != nil {
			s.AI.Wake()
		}

		out := &ItemOutput{}
		out.Body.Item = toItemDTO(created, spaceName, spaceShortID)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-item",
		Method:      http.MethodGet,
		Path:        "/api/v1/items/{id}",
		Tags:        []string{"Items"},
	}, func(ctx context.Context, input *struct {
		ID string `path:"id"`
	}) (*ItemOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		ref := strings.TrimPrefix(strings.TrimSpace(input.ID), "pool:")
		if uid, parseErr := uuid.Parse(ref); parseErr == nil {
			row, err := s.Queries.GetItemByIDForUser(ctx, db.GetItemByIDForUserParams{ID: uid, UserID: u.ID})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil, huma.Error404NotFound("item not found")
				}
				return nil, huma.Error500InternalServerError("get item", err)
			}
			item := db.Item{
				ID: row.ID, ShortID: row.ShortID, SpaceID: row.SpaceID, SectionID: row.SectionID,
				CreatedBy: row.CreatedBy, Kind: row.Kind, Url: row.Url, CanonicalUrl: row.CanonicalUrl,
				Domain: row.Domain, Title: row.Title, AiSummary: row.AiSummary, UserNote: row.UserNote,
				UserNoteEn: row.UserNoteEn, Tags: row.Tags, MediaPath: row.MediaPath, ThumbPath: row.ThumbPath,
				MediaWidth: row.MediaWidth, MediaHeight: row.MediaHeight, CanvasPlaced: row.CanvasPlaced,
				CanvasX: row.CanvasX, CanvasY: row.CanvasY, CanvasW: row.CanvasW,
				EnrichmentStatus: row.EnrichmentStatus, RawMeta: row.RawMeta,
				CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
			}
			out := &ItemOutput{}
			out.Body.Item = toItemDTO(item, row.SpaceName, row.SpaceShortID)
			return out, nil
		}

		row, err := s.Queries.GetItemByShortIDForUser(ctx, db.GetItemByShortIDForUserParams{ShortID: ref, UserID: u.ID})
		if err != nil {
			return nil, huma.Error404NotFound("item not found")
		}
		item := db.Item{
			ID: row.ID, ShortID: row.ShortID, SpaceID: row.SpaceID, SectionID: row.SectionID,
			CreatedBy: row.CreatedBy, Kind: row.Kind, Url: row.Url, CanonicalUrl: row.CanonicalUrl,
			Domain: row.Domain, Title: row.Title, AiSummary: row.AiSummary, UserNote: row.UserNote,
			UserNoteEn: row.UserNoteEn, Tags: row.Tags, MediaPath: row.MediaPath, ThumbPath: row.ThumbPath,
			MediaWidth: row.MediaWidth, MediaHeight: row.MediaHeight, CanvasPlaced: row.CanvasPlaced,
			CanvasX: row.CanvasX, CanvasY: row.CanvasY, CanvasW: row.CanvasW,
			EnrichmentStatus: row.EnrichmentStatus, RawMeta: row.RawMeta,
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		}
		out := &ItemOutput{}
		out.Body.Item = toItemDTO(item, row.SpaceName, row.SpaceShortID)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-item",
		Method:      http.MethodPatch,
		Path:        "/api/v1/items/{id}",
		Tags:        []string{"Items"},
	}, func(ctx context.Context, input *UpdateItemInput) (*ItemOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		existing, err := s.Queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{ID: input.ID, UserID: u.ID})
		if err != nil {
			return nil, huma.Error404NotFound("item not found")
		}

		params := db.UpdateItemParams{
			ID:           existing.ID,
			Title:        input.Body.Title,
			UserNote:     input.Body.UserNote,
			CanvasPlaced: input.Body.CanvasPlaced,
			CanvasX:      input.Body.CanvasX,
			CanvasY:      input.Body.CanvasY,
			CanvasW:      input.Body.CanvasW,
		}
		spaceName := existing.SpaceName
		spaceShortID := existing.SpaceShortID
		if input.Body.SpaceID != nil {
			sp, err := s.Queries.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: *input.Body.SpaceID, UserID: u.ID})
			if err != nil {
				return nil, huma.Error404NotFound("target space not found or read-only")
			}
			params.SpaceID = uuid.NullUUID{UUID: sp.ID, Valid: true}
			spaceName = sp.Name
			spaceShortID = sp.ShortID
		}
		if input.Body.Tags != nil {
			params.Tags = normalizeTags(input.Body.Tags)
		}

		updated, err := s.Queries.UpdateItem(ctx, params)
		if err != nil {
			return nil, huma.Error500InternalServerError("update item", err)
		}
		out := &ItemOutput{}
		out.Body.Item = toItemDTO(updated, spaceName, spaceShortID)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-item",
		Method:      http.MethodDelete,
		Path:        "/api/v1/items/{id}",
		Tags:        []string{"Items"},
	}, func(ctx context.Context, input *struct {
		ID uuid.UUID `path:"id"`
	}) (*struct{}, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		existing, err := s.Queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{ID: input.ID, UserID: u.ID})
		if err != nil {
			return nil, huma.Error404NotFound("item not found")
		}
		if err := s.Queries.DeleteItemScoped(ctx, db.DeleteItemScopedParams{ID: existing.ID, SpaceID: existing.SpaceID}); err != nil {
			return nil, huma.Error500InternalServerError("delete item", err)
		}
		s.Media.Delete(existing.MediaPath, existing.ThumbPath)
		return &struct{}{}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-tags",
		Method:      http.MethodGet,
		Path:        "/api/v1/tags",
		Tags:        []string{"Items"},
	}, func(ctx context.Context, input *struct {
		SpaceID string `query:"space_id"`
	}) (*ListTagsOutput, error) {
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		params := db.ListTagsForUserParams{UserID: u.ID}
		if input.SpaceID != "" {
			if id, err := uuid.Parse(input.SpaceID); err == nil {
				params.SpaceID = uuid.NullUUID{UUID: id, Valid: true}
			}
		}
		rows, err := s.Queries.ListTagsForUser(ctx, params)
		if err != nil {
			return nil, huma.Error500InternalServerError("list tags", err)
		}
		out := &ListTagsOutput{}
		out.Body.Tags = make([]TagCountDTO, 0, len(rows))
		for _, r := range rows {
			out.Body.Tags = append(out.Body.Tags, TagCountDTO{Tag: r.Tag, Count: r.Count})
		}
		return out, nil
	})
}

// registerUploadHandler handles multipart image/screenshot uploads (Ctrl+V, drag-and-drop).
func (s *Server) registerUploadHandler(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/items/upload", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		u, err := auth.RequireUser(ctx)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"detail": "authentication required"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 26<<20)
		if err := r.ParseMultipartForm(25 << 20); err != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"detail": "file too large or invalid multipart form"})
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		file, header, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "missing file field"})
			return
		}
		defer file.Close()

		var spacePtr *uuid.UUID
		if sidStr := strings.TrimSpace(r.FormValue("space_id")); sidStr != "" {
			if parsed, err := uuid.Parse(sidStr); err == nil {
				spacePtr = &parsed
			}
		}
		spaceID, spaceName, spaceShortID, err := s.resolveWritableSpace(ctx, u.ID, spacePtr)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"detail": "target space not found"})
			return
		}

		sid := shortid.New(6)
		stored, err := s.Media.SaveImage(sid, file)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "unsupported or invalid image"})
			return
		}

		title := strings.TrimSpace(r.FormValue("title"))
		if title == "" {
			title = strings.TrimSpace(header.Filename)
		}
		if title == "" {
			title = "Image " + sid
		}
		note := strings.TrimSpace(r.FormValue("user_note"))
		var tags []string
		if rawTags := strings.TrimSpace(r.FormValue("tags")); rawTags != "" {
			tags = normalizeTags(strings.Split(rawTags, ","))
		} else {
			tags = []string{}
		}

		created, err := s.Queries.CreateItem(ctx, db.CreateItemParams{
			ShortID:          sid,
			SpaceID:          spaceID,
			CreatedBy:        u.ID,
			Kind:             "image",
			Domain:           "upload",
			Title:            title,
			UserNote:         note,
			Tags:             tags,
			MediaPath:        stored.MediaPath,
			ThumbPath:        stored.ThumbPath,
			MediaWidth:       int32(stored.Width),
			MediaHeight:      int32(stored.Height),
			CanvasPlaced:     false,
			CanvasX:          0,
			CanvasY:          0,
			CanvasW:          280,
			EnrichmentStatus: "pending",
			RawMeta:          []byte(`{}`),
		})
		if err != nil {
			s.Media.Delete(stored.MediaPath, stored.ThumbPath)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": "failed to save item"})
			return
		}

		if s.AI != nil {
			s.AI.Wake()
		}

		writeJSON(w, http.StatusCreated, map[string]any{
			"item": toItemDTO(created, spaceName, spaceShortID),
		})
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
