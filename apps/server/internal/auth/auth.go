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
	"strconv"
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

	argonTime    uint32 = 3
	argonMemory  uint32 = 64 * 1024
	argonThreads uint8  = 4
	argonKeyLen  uint32 = 32
	minSaltLen          = 16
	minHashLen          = 16
	maxArgonMem  uint32 = 256 * 1024
	maxArgonTime uint32 = 10
	maxArgonPar  uint8  = 16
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

// Lazily computed valid dummy hash for constant-time missing-user login verification.
var (
	dummyOnce sync.Once
	dummyHash string
)

func getDummyHash() string {
	dummyOnce.Do(func() {
		h, _ := HashPassword("shared-pool-dummy-constant-time-check")
		dummyHash = h
	})
	return dummyHash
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

// HashPassword encodes a password using the standard PHC string format for Argon2id.
func HashPassword(password string) (string, error) {
	argonSem <- struct{}{}
	defer func() { <-argonSem }()

	salt := make([]byte, minSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// NeedsRehash reports whether a valid stored hash uses the legacy format or outdated parameters.
func NeedsRehash(encoded string) bool {
	return !strings.HasPrefix(encoded, fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$",
		argon2.Version, argonMemory, argonTime, argonThreads))
}

func VerifyPassword(password, encoded string) bool {
	var salt, expected []byte
	var m, t uint32
	var p uint8
	var err error

	switch {
	case strings.HasPrefix(encoded, "$argon2id$"):
		parts := strings.Split(encoded, "$")
		// ["", "argon2id", "v=19", "m=65536,t=3,p=4", "<salt>", "<hash>"]
		if len(parts) != 6 {
			return false
		}
		var ver int
		if _, err = fmt.Sscanf(parts[2], "v=%d", &ver); err != nil || ver != argon2.Version {
			return false
		}
		m, t, p, err = parseArgonParams(parts[3])
		if err != nil {
			return false
		}
		salt, err = base64.RawStdEncoding.DecodeString(parts[4])
		if err != nil || len(salt) < minSaltLen {
			return false
		}
		expected, err = base64.RawStdEncoding.DecodeString(parts[5])
		if err != nil || len(expected) < minHashLen || len(expected) > 128 {
			return false
		}
	case strings.HasPrefix(encoded, "argon2id$"):
		// Legacy format: argon2id$<salt>$<hash>
		parts := strings.Split(encoded, "$")
		if len(parts) != 3 {
			return false
		}
		salt, err = base64.RawStdEncoding.DecodeString(parts[1])
		if err != nil || len(salt) < minSaltLen {
			return false
		}
		expected, err = base64.RawStdEncoding.DecodeString(parts[2])
		if err != nil || len(expected) < minHashLen || len(expected) > 128 {
			return false
		}
		m, t, p = argonMemory, argonTime, argonThreads
	default:
		return false
	}

	argonSem <- struct{}{}
	defer func() { <-argonSem }()

	actual := argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func parseArgonParams(raw string) (mem uint32, iter uint32, par uint8, err error) {
	var seenM, seenT, seenP bool
	for _, kv := range strings.Split(raw, ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return 0, 0, 0, errors.New("invalid argon2 param")
		}
		n, parseErr := strconv.ParseUint(v, 10, 32)
		if parseErr != nil {
			return 0, 0, 0, parseErr
		}
		switch k {
		case "m":
			mem, seenM = uint32(n), true
		case "t":
			iter, seenT = uint32(n), true
		case "p":
			if n > 255 {
				return 0, 0, 0, errors.New("invalid parallelism")
			}
			par, seenP = uint8(n), true
		default:
			return 0, 0, 0, errors.New("unknown argon2 param")
		}
	}
	if !seenM || !seenT || !seenP || mem < 8*1024 || mem > maxArgonMem || iter == 0 || iter > maxArgonTime || par == 0 || par > maxArgonPar {
		return 0, 0, 0, errors.New("argon2 params out of range")
	}
	return mem, iter, par, nil
}

// VerifyDummy runs a full Argon2id check against dummyHash to equalize missing-user timing.
func VerifyDummy(password string) {
	_ = VerifyPassword(password, getDummyHash())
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

func RequireSessionUser(ctx context.Context) (*db.User, error) {
	if SourceFromContext(ctx) != SourceSession {
		return nil, ErrUnauthorized
	}
	return RequireUser(ctx)
}

// IsAllowedOrigin checks whether an Origin header matches publicBaseURL (or localhost in HTTP dev mode).
func IsAllowedOrigin(origin, publicBaseURL string) bool {
	normOrigin := strings.TrimRight(strings.TrimSpace(origin), "/")
	if normOrigin == "" {
		return false
	}
	normalized := strings.TrimRight(strings.TrimSpace(publicBaseURL), "/")
	if normOrigin == normalized {
		return true
	}
	isHTTPSProd := strings.HasPrefix(strings.ToLower(normalized), "https://")
	return !isHTTPSProd && (strings.HasPrefix(normOrigin, "http://localhost:") || strings.HasPrefix(normOrigin, "http://127.0.0.1:"))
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
