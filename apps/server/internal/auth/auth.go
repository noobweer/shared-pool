package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"golang.org/x/crypto/argon2"
)

const (
	SessionCookieName = "sp_session"
	SessionTTL        = 30 * 24 * time.Hour
	tokenPrefix       = "sp_live_"
)

type ctxKey struct{}

func WithUser(ctx context.Context, u *db.User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

func UserFromContext(ctx context.Context) (*db.User, bool) {
	u, ok := ctx.Value(ctxKey{}).(*db.User)
	return u, ok && u != nil
}

func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(password), salt, 3, 64*1024, 4, 32)
	return fmt.Sprintf("argon2id$%s$%s",
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 3 || parts[0] != "argon2id" {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, 3, 64*1024, 4, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func GenerateRandomToken(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func GenerateAPIToken() (raw string, prefix string, hash string, err error) {
	secret, err := GenerateRandomToken(24)
	if err != nil {
		return "", "", "", err
	}
	raw = tokenPrefix + secret
	prefix = raw[:14]
	hash = HashToken(raw)
	return raw, prefix, hash, nil
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func SetSessionCookie(w http.ResponseWriter, r *http.Request, rawToken string) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    rawToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(SessionTTL.Seconds()),
	})
}

func ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// Middleware authenticates requests via Bearer API token or HttpOnly session cookie.
// It does not reject unauthenticated requests; individual handlers require auth as needed.
func Middleware(queries *db.Queries) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()

			if authHeader := r.Header.Get("Authorization"); strings.HasPrefix(authHeader, "Bearer ") {
				raw := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
				if raw != "" {
					hash := HashToken(raw)
					if u, err := queries.GetUserByAPITokenHash(ctx, hash); err == nil {
						_ = queries.TouchAPIToken(ctx, hash)
						next.ServeHTTP(w, r.WithContext(WithUser(ctx, &u)))
						return
					}
				}
			}

			if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
				hash := HashToken(cookie.Value)
				if u, err := queries.GetUserBySessionHash(ctx, hash); err == nil {
					next.ServeHTTP(w, r.WithContext(WithUser(ctx, &u)))
					return
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}

var ErrUnauthorized = errors.New("unauthorized")

func RequireUser(ctx context.Context) (*db.User, error) {
	u, ok := UserFromContext(ctx)
	if !ok || u.ID == uuid.Nil {
		return nil, ErrUnauthorized
	}
	return u, nil
}
