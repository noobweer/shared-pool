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
	"net"
	"net/http"
	"net/netip"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"golang.org/x/crypto/argon2"
	"golang.org/x/time/rate"
)

const (
	SessionCookieName = "sp_session"
	SessionTTL        = 30 * 24 * time.Hour
	tokenPrefix       = "sp_live_"
)

type AuthSource string

const (
	SourceNone    AuthSource = ""
	SourceSession AuthSource = "session"
	SourceBearer  AuthSource = "bearer"
)

type ctxKey struct{}
type sourceKey struct{}
type credHashKey struct{}

// Limit concurrent Argon2id hashes (64MB each) to prevent memory exhaustion DoS.
var argonSem = make(chan struct{}, max(2, runtime.GOMAXPROCS(0)))

// Precomputed valid dummy hash for constant-time missing-user login verification.
var dummyHash string

func init() {
	h, _ := HashPassword("shared-pool-dummy-constant-time-check")
	dummyHash = h
}

func WithUser(ctx context.Context, u *db.User, src AuthSource) context.Context {
	ctx = context.WithValue(ctx, ctxKey{}, u)
	return context.WithValue(ctx, sourceKey{}, src)
}

func WithCredentialHash(ctx context.Context, hash string) context.Context {
	return context.WithValue(ctx, credHashKey{}, hash)
}

func CredentialHashFromContext(ctx context.Context) string {
	h, _ := ctx.Value(credHashKey{}).(string)
	return h
}

func UserFromContext(ctx context.Context) (*db.User, bool) {
	u, ok := ctx.Value(ctxKey{}).(*db.User)
	return u, ok && u != nil
}

func SourceFromContext(ctx context.Context) AuthSource {
	src, _ := ctx.Value(sourceKey{}).(AuthSource)
	return src
}

func HashPassword(password string) (string, error) {
	argonSem <- struct{}{}
	defer func() { <-argonSem }()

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
	argonSem <- struct{}{}
	defer func() { <-argonSem }()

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

// VerifyDummy runs a full Argon2id check against dummyHash to equalize missing-user timing.
func VerifyDummy(password string) {
	_ = VerifyPassword(password, dummyHash)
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

// Middleware authenticates requests via Bearer API token or HttpOnly session cookie.
// It ONLY queries the database on /api/, /mcp, and /media/ (skipping static SPA assets).
// If an invalid Bearer header is supplied, it does NOT silently fall back to session cookies.
func Middleware(queries *db.Queries) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := r.URL.Path
			if !strings.HasPrefix(p, "/api/") && !strings.HasPrefix(p, "/mcp") && !strings.HasPrefix(p, "/media/") {
				next.ServeHTTP(w, r)
				return
			}

			ctx := r.Context()

			if authHeader := r.Header.Get("Authorization"); strings.HasPrefix(authHeader, "Bearer ") {
				raw := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
				if raw != "" {
					hash := HashToken(raw)
					if u, err := queries.GetUserByAPITokenHash(ctx, hash); err == nil {
						_ = queries.TouchAPIToken(ctx, hash)
						authedCtx := WithCredentialHash(WithUser(ctx, &u, SourceBearer), hash)
						next.ServeHTTP(w, r.WithContext(authedCtx))
						return
					}
				}
				// Explicit Bearer header failed; never silently fall back to cookie auth.
				next.ServeHTTP(w, r)
				return
			}

			if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
				hash := HashToken(cookie.Value)
				if u, err := queries.GetUserBySessionHash(ctx, hash); err == nil {
					authedCtx := WithCredentialHash(WithUser(ctx, &u, SourceSession), hash)
					next.ServeHTTP(w, r.WithContext(authedCtx))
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

func RequireBearerUser(ctx context.Context) (*db.User, error) {
	if SourceFromContext(ctx) != SourceBearer {
		return nil, ErrUnauthorized
	}
	return RequireUser(ctx)
}

// IPRateLimiter provides bounded, proxy-aware per-IP rate limiting for sensitive endpoints.
type IPRateLimiter struct {
	mu          sync.Mutex
	limiters    map[string]*visitor
	r           rate.Limit
	burst       int
	maxEntries  int
	lastCleanup time.Time
}

type visitor struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

func NewIPRateLimiter(perMinute int, burst int) *IPRateLimiter {
	return &IPRateLimiter{
		limiters:    make(map[string]*visitor),
		r:           rate.Limit(float64(perMinute) / 60.0),
		burst:       burst,
		maxEntries:  4096,
		lastCleanup: time.Now(),
	}
}

func (rl *IPRateLimiter) Allow(r *http.Request) bool {
	return rl.AllowKey(ClientIP(r))
}

func (rl *IPRateLimiter) AllowKey(key string) bool {
	now := time.Now()
	rl.mu.Lock()
	defer rl.mu.Unlock()

	if now.Sub(rl.lastCleanup) >= time.Minute {
		cutoff := now.Add(-10 * time.Minute)
		for k, v := range rl.limiters {
			if v.lastSeen.Before(cutoff) {
				delete(rl.limiters, k)
			}
		}
		rl.lastCleanup = now
	}

	v, ok := rl.limiters[key]
	if !ok {
		if len(rl.limiters) >= rl.maxEntries {
			// Hard cap: evict oldest entry to prevent unbounded memory growth under header-flood DoS.
			var oldestKey string
			var oldestTime time.Time
			for k, val := range rl.limiters {
				if oldestKey == "" || val.lastSeen.Before(oldestTime) {
					oldestKey = k
					oldestTime = val.lastSeen
				}
			}
			if oldestKey != "" {
				delete(rl.limiters, oldestKey)
			}
		}
		v = &visitor{limiter: rate.NewLimiter(rl.r, rl.burst)}
		rl.limiters[key] = v
	}
	v.lastSeen = now
	return v.limiter.Allow()
}

func isTrustedProxyIP(raw string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast()
}

// ClientIP walks X-Forwarded-For from right to left, only trusting proxy headers when
// RemoteAddr itself is a local/private reverse proxy (Traefik/Caddy), preventing leftmost spoof bypass.
func ClientIP(r *http.Request) string {
	remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || remoteHost == "" {
		remoteHost = r.RemoteAddr
	}
	if !isTrustedProxyIP(remoteHost) {
		return remoteHost
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			cand := strings.TrimSpace(parts[i])
			if cand == "" {
				continue
			}
			if !isTrustedProxyIP(cand) {
				return cand
			}
		}
		// All hops are private (e.g. local dev / LAN) — return leftmost valid IP
		if first := strings.TrimSpace(parts[0]); first != "" {
			return first
		}
	}
	return remoteHost
}
