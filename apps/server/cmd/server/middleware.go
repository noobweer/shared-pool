package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"time"

	"github.com/shared-pool/server/internal/api"
	"github.com/shared-pool/server/internal/auth"
	dbqueries "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/media"
	"github.com/shared-pool/server/internal/shortid"
)

var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

func withRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("http panic recovered",
					"panic", rec,
					"method", r.Method,
					"path", r.URL.Path,
					"stack", string(debug.Stack()),
				)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"detail":"internal server error"}`))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func withRequestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := r.Header.Get("X-Request-ID")
		if !validRequestID.MatchString(reqID) {
			reqID = shortid.New(8)
		}
		w.Header().Set("X-Request-ID", reqID)

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(rec, r)

		// Skip noisy 200 health checks, long-lived SSE streams, and static asset hits from info logs.
		if (r.URL.Path == "/api/v1/health" || r.URL.Path == "/api/v1/events") && rec.status < 400 {
			return
		}
		attrs := []any{
			"req_id", reqID,
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"ms", time.Since(start).Milliseconds(),
		}
		if rec.status >= 500 {
			slog.Error("http request", attrs...)
		} else if rec.status >= 400 {
			slog.Warn("http request", attrs...)
		} else if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/mcp") {
			slog.Info("http request", attrs...)
		}
	})
}

func runSessionPruner(ctx context.Context, queries *dbqueries.Queries) {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()
	_ = queries.DeleteExpiredSessions(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = queries.DeleteExpiredSessions(ctx)
		}
	}
}

// mediaHandler serves stored media strictly to authenticated users with read access to the owning space.
func mediaHandler(queries *dbqueries.Queries, mediaStore *media.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := auth.RequireUser(r.Context())
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"detail":"authentication required"}`))
			return
		}
		rel := strings.TrimPrefix(r.URL.Path, "/media/")
		if rel == "" || strings.HasSuffix(rel, "/") {
			http.NotFound(w, r)
			return
		}
		abs, err := mediaStore.SafeAbsPath(rel)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		allowed, err := queries.CanUserAccessMediaPath(r.Context(), dbqueries.CanUserAccessMediaPathParams{
			UserID:    u.ID,
			MediaPath: rel,
		})
		if err != nil || !allowed {
			http.NotFound(w, r)
			return
		}
		info, err := os.Stat(abs)
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		http.ServeFile(w, r, abs)
	})
}

func withHTTPDeadlines(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// SSE manages per-frame write deadlines inside handleEventsStream.
		if r.URL.Path != "/api/v1/events" {
			rc := http.NewResponseController(w)
			deadline := 30 * time.Second
			if r.URL.Path == "/api/v1/items/upload" || strings.HasPrefix(r.URL.Path, "/mcp") || strings.Contains(r.URL.Path, "/ai/") || strings.Contains(r.URL.Path, "/auto-organize") {
				deadline = 90 * time.Second
			}
			_ = rc.SetReadDeadline(time.Now().Add(deadline))
			_ = rc.SetWriteDeadline(time.Now().Add(deadline))
			if r.Method == http.MethodPost && r.URL.Path == "/api/v1/items/upload" {
				r.Body = http.MaxBytesReader(w, r.Body, api.MaxUploadBodyBytes)
			}
		}
		next.ServeHTTP(w, r)
	})
}

func withAuthRateLimit(limiter *auth.IPRateLimiter, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && (r.URL.Path == "/api/v1/auth/login" || r.URL.Path == "/api/v1/auth/register" || r.URL.Path == "/api/v1/auth/setup") {
			if !limiter.Allow(r) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Retry-After", "60")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"detail":"too many authentication attempts, try again shortly"}`))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func withSessionCSRFGuard(allowedOrigin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if r.Method == http.MethodPost && r.URL.Path == "/api/v1/items/upload" {
				// Reject unauthenticated uploads BEFORE Huma spills multipart files (>8 KiB) to /tmp.
				if _, err := auth.RequireUser(r.Context()); err != nil {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = w.Write([]byte(`{"detail":"authentication required"}`))
					return
				}
				defer func() {
					if r.MultipartForm != nil {
						_ = r.MultipartForm.RemoveAll()
					}
				}()
			}
			if auth.SourceFromContext(r.Context()) == auth.SourceSession {
				origin := r.Header.Get("Origin")
				secFetch := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
				if strings.TrimSpace(origin) != "" {
					if !auth.IsAllowedOrigin(origin, allowedOrigin) {
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusForbidden)
						_, _ = w.Write([]byte(`{"detail":"cross-origin cookie write blocked"}`))
						return
					}
				} else if secFetch == "cross-site" {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusForbidden)
					_, _ = w.Write([]byte(`{"detail":"cross-site cookie write blocked"}`))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func withCORS(allowedOrigin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Add("Vary", "Origin")
			isExtension := strings.HasPrefix(origin, "chrome-extension://") || strings.HasPrefix(origin, "moz-extension://")

			if auth.IsAllowedOrigin(origin, allowedOrigin) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Max-Age", "600")
			} else if isExtension {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Max-Age", "600")
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func spaHandler(distDir string) http.Handler {
	fs := http.FileServer(http.Dir(distDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/media/") || strings.HasPrefix(r.URL.Path, "/mcp") {
			http.NotFound(w, r)
			return
		}
		p := filepath.Join(distDir, filepath.Clean(r.URL.Path))
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			if strings.HasPrefix(r.URL.Path, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fs.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(distDir, "index.html"))
	})
}
