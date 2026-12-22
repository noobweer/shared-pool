package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/events"
	"github.com/shared-pool/server/internal/shortid"
)

var (
	ErrAlreadyInitialized  = errors.New("instance already initialized")
	ErrInvalidInvite       = errors.New("invalid or expired invite code")
	ErrEmailTaken          = errors.New("email already registered")
	ErrInvalidCredentials  = errors.New("invalid email or password")
	ErrForbidden           = errors.New("forbidden")
	ErrNotFound            = errors.New("not found")
	ErrInvalidInput        = errors.New("invalid input")
	ErrTelegramAlreadyUsed = errors.New("telegram account already linked to another user")
)

type AuthSessionResult struct {
	User     db.User
	RawToken string
}

type CreatedTokenResult struct {
	Token    db.ApiToken
	RawToken string
}

// Service encapsulates authentication, sessions, API tokens, invites, and Telegram account linking.
type Service struct {
	pool    *pgxpool.Pool
	queries *db.Queries
	events  *events.Broker
}

func NewService(pool *pgxpool.Pool, queries *db.Queries, broker *events.Broker) *Service {
	return &Service{
		pool:    pool,
		queries: queries,
		events:  broker,
	}
}

func (s *Service) IsInitialized(ctx context.Context) (bool, error) {
	count, err := s.queries.CountUsers(ctx)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *Service) SetupOwner(ctx context.Context, email, password, displayName string) (*AuthSessionResult, error) {
	count, err := s.queries.CountUsers(ctx)
	if err != nil {
		return nil, err
	}
	if count > 0 {
		return nil, ErrAlreadyInitialized
	}

	hash, err := HashPassword(password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin setup tx: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.queries.WithTx(tx)

	user, err := q.CreateUser(ctx, db.CreateUserParams{
		Email:        strings.TrimSpace(strings.ToLower(email)),
		PasswordHash: hash,
		DisplayName:  strings.TrimSpace(displayName),
		Role:         "owner",
	})
	if err != nil {
		if IsUniqueViolation(err) {
			return nil, ErrAlreadyInitialized
		}
		return nil, fmt.Errorf("%w: could not create owner", ErrInvalidInput)
	}
	if err := seedDefaultSpaces(ctx, q, user.ID); err != nil {
		return nil, fmt.Errorf("seed default spaces: %w", err)
	}
	rawToken, err := createSessionWithQueries(ctx, q, user.ID)
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit setup: %w", err)
	}
	return &AuthSessionResult{User: user, RawToken: rawToken}, nil
}

func (s *Service) RegisterWithInvite(ctx context.Context, inviteCode, email, password, displayName string) (*AuthSessionResult, error) {
	code := strings.TrimSpace(inviteCode)
	// Validate invite BEFORE running 64MB Argon2id or leaking email uniqueness.
	if _, err := s.queries.CheckInviteValid(ctx, code); err != nil {
		return nil, ErrInvalidInvite
	}

	hash, err := HashPassword(password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin register tx: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.queries.WithTx(tx)

	if _, err := q.LockValidInvite(ctx, code); err != nil {
		return nil, ErrInvalidInvite
	}
	user, err := q.CreateUser(ctx, db.CreateUserParams{
		Email:        strings.TrimSpace(strings.ToLower(email)),
		PasswordHash: hash,
		DisplayName:  strings.TrimSpace(displayName),
		Role:         "member",
	})
	if err != nil {
		if IsUniqueViolation(err) {
			return nil, ErrEmailTaken
		}
		return nil, fmt.Errorf("%w: could not register user", ErrInvalidInput)
	}
	if _, err := q.ClaimInvite(ctx, db.ClaimInviteParams{
		Code:   code,
		UsedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	}); err != nil {
		return nil, ErrInvalidInvite
	}
	if err := seedDefaultSpaces(ctx, q, user.ID); err != nil {
		return nil, fmt.Errorf("seed default spaces: %w", err)
	}
	rawToken, err := createSessionWithQueries(ctx, q, user.ID)
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit register: %w", err)
	}
	return &AuthSessionResult{User: user, RawToken: rawToken}, nil
}

func (s *Service) Login(ctx context.Context, email, password string) (*AuthSessionResult, error) {
	user, err := s.queries.GetUserByEmail(ctx, strings.TrimSpace(email))
	if err != nil {
		VerifyDummy(password)
		return nil, ErrInvalidCredentials
	}
	if !VerifyPassword(password, user.PasswordHash) {
		return nil, ErrInvalidCredentials
	}
	// Transparently upgrade legacy hash format / older cost parameters to PHC format.
	if NeedsRehash(user.PasswordHash) {
		if nextHash, hErr := HashPassword(password); hErr == nil {
			_ = s.queries.UpdateUserPasswordHash(ctx, db.UpdateUserPasswordHashParams{
				ID:           user.ID,
				PasswordHash: nextHash,
			})
		}
	}
	rawToken, err := createSessionWithQueries(ctx, s.queries, user.ID)
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	return &AuthSessionResult{User: user, RawToken: rawToken}, nil
}

func (s *Service) Logout(ctx context.Context, rawSession string, fallbackUserID uuid.UUID) {
	if rawSession == "" {
		return
	}
	hash := HashToken(rawSession)
	sessionUserID, err := s.queries.DeleteSession(ctx, hash)
	if err != nil {
		sessionUserID = fallbackUserID
	}
	if s.events != nil && sessionUserID != uuid.Nil {
		s.events.DisconnectCredential(sessionUserID, hash)
	}
}

func (s *Service) UpdateDisplayName(ctx context.Context, userID uuid.UUID, displayName string) (db.User, error) {
	name := strings.TrimSpace(displayName)
	if name == "" {
		return db.User{}, fmt.Errorf("%w: display_name cannot be empty", ErrInvalidInput)
	}
	return s.queries.UpdateUserDisplayName(ctx, db.UpdateUserDisplayNameParams{
		ID:          userID,
		DisplayName: name,
	})
}

func (s *Service) ListAPITokens(ctx context.Context, userID uuid.UUID) ([]db.ListAPITokensRow, error) {
	return s.queries.ListAPITokens(ctx, userID)
}

const (
	maxAPITokensPerUser   = 25
	maxActiveInvitesOwner = 20
)

func (s *Service) CreateAPIToken(ctx context.Context, userID uuid.UUID, name string) (*CreatedTokenResult, error) {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, fmt.Errorf("%w: token name cannot be empty", ErrInvalidInput)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	q := s.queries.WithTx(tx)

	if _, err := q.LockUserForUpdate(ctx, userID); err != nil {
		return nil, err
	}
	count, err := q.CountAPITokens(ctx, userID)
	if err != nil {
		return nil, err
	}
	if count >= maxAPITokensPerUser {
		return nil, fmt.Errorf("%w: maximum number of API tokens (%d) reached", ErrInvalidInput, maxAPITokensPerUser)
	}
	raw, prefix, hash, err := GenerateAPIToken()
	if err != nil {
		return nil, fmt.Errorf("generate token: %w", err)
	}
	row, err := q.CreateAPIToken(ctx, db.CreateAPITokenParams{
		UserID:    userID,
		Name:      cleanName,
		TokenHash: hash,
		Prefix:    prefix,
	})
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &CreatedTokenResult{Token: row, RawToken: raw}, nil
}

func (s *Service) DeleteAPIToken(ctx context.Context, userID, tokenID uuid.UUID) error {
	hash, err := s.queries.DeleteAPIToken(ctx, db.DeleteAPITokenParams{ID: tokenID, UserID: userID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if s.events != nil && hash != "" {
		s.events.DisconnectCredential(userID, hash)
	}
	return nil
}

func (s *Service) ListInvites(ctx context.Context, user *db.User) ([]db.Invite, error) {
	if user.Role != "owner" {
		return nil, ErrForbidden
	}
	return s.queries.ListInvitesByCreator(ctx, user.ID)
}

func (s *Service) CreateInvite(ctx context.Context, user *db.User) (db.Invite, error) {
	if user.Role != "owner" {
		return db.Invite{}, ErrForbidden
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.Invite{}, err
	}
	defer tx.Rollback(ctx)
	q := s.queries.WithTx(tx)

	if _, err := q.LockUserForUpdate(ctx, user.ID); err != nil {
		return db.Invite{}, err
	}
	active, err := q.CountActiveInvitesByCreator(ctx, user.ID)
	if err != nil {
		return db.Invite{}, err
	}
	if active >= maxActiveInvitesOwner {
		return db.Invite{}, fmt.Errorf("%w: maximum number of active invites (%d) reached", ErrInvalidInput, maxActiveInvitesOwner)
	}
	inv, err := q.CreateInvite(ctx, db.CreateInviteParams{
		Code:      shortid.New(10),
		CreatedBy: user.ID,
		ExpiresAt: time.Now().Add(7 * 24 * time.Hour),
	})
	if err != nil {
		return db.Invite{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return db.Invite{}, err
	}
	return inv, nil
}

func (s *Service) DeleteInvite(ctx context.Context, user *db.User, code string) error {
	if user.Role != "owner" {
		return ErrForbidden
	}
	deleted, err := s.queries.DeleteInvite(ctx, db.DeleteInviteParams{
		Code:      strings.TrimSpace(code),
		CreatedBy: user.ID,
	})
	if err != nil {
		return err
	}
	if deleted == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) GetUserByTelegramID(ctx context.Context, tgID int64) (db.User, error) {
	return s.queries.GetUserByTelegramID(ctx, &tgID)
}

func (s *Service) LinkTelegramByToken(ctx context.Context, rawToken string, tgID int64) (db.User, error) {
	tokenHash := HashToken(rawToken)
	u, err := s.queries.GetUserByAPITokenHash(ctx, tokenHash)
	if err != nil {
		return db.User{}, ErrInvalidCredentials
	}
	_ = s.queries.TouchAPIToken(ctx, tokenHash)
	affected, err := s.queries.LinkTelegramUser(ctx, db.LinkTelegramUserParams{
		ID:             u.ID,
		TelegramUserID: &tgID,
	})
	if err != nil {
		if IsUniqueViolation(err) {
			return db.User{}, ErrTelegramAlreadyUsed
		}
		return db.User{}, err
	}
	if affected == 0 {
		fresh, fErr := s.queries.GetUserByID(ctx, u.ID)
		if fErr != nil {
			return db.User{}, fErr
		}
		if fresh.TelegramUserID != nil && *fresh.TelegramUserID == tgID {
			return fresh, nil
		}
		return db.User{}, ErrTelegramAlreadyUsed
	}
	tgCopy := tgID
	u.TelegramUserID = &tgCopy
	return u, nil
}

func (s *Service) UnlinkTelegram(ctx context.Context, userID uuid.UUID) error {
	return s.queries.UnlinkTelegramUser(ctx, userID)
}

func createSessionWithQueries(ctx context.Context, q *db.Queries, userID uuid.UUID) (string, error) {
	raw, err := GenerateRandomToken(32)
	if err != nil {
		return "", err
	}
	if _, err := q.CreateSession(ctx, db.CreateSessionParams{
		TokenHash: HashToken(raw),
		UserID:    userID,
		ExpiresAt: time.Now().Add(SessionTTL),
	}); err != nil {
		return "", err
	}
	return raw, nil
}

func seedDefaultSpaces(ctx context.Context, q *db.Queries, userID uuid.UUID) error {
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
		var lastErr error
		for range 5 {
			_, err := q.CreateSpace(ctx, db.CreateSpaceParams{
				ShortID:    shortid.New(6),
				OwnerID:    userID,
				Name:       d.name,
				Icon:       d.icon,
				IsInbox:    d.isInbox,
				Visibility: "private",
				SortOrder:  d.order,
			})
			if err == nil {
				lastErr = nil
				break
			}
			if !IsUniqueViolation(err) {
				return err
			}
			lastErr = err
		}
		if lastErr != nil {
			return fmt.Errorf("seed default space %q: %w", d.name, lastErr)
		}
	}
	return nil
}

func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
