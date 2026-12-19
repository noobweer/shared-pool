package main

import (
	"context"
	"encoding/json"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/shared-pool/server/internal/ai"
	"github.com/shared-pool/server/internal/api"
	"github.com/shared-pool/server/internal/auth"
	"github.com/shared-pool/server/internal/config"
	"github.com/shared-pool/server/internal/db"
	dbqueries "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/extract"
	poolmcp "github.com/shared-pool/server/internal/mcp"
	"github.com/shared-pool/server/internal/media"
	"github.com/shared-pool/server/internal/telegram"
)

func main() {
	exportOpenAPI := flag.String("export-openapi", "", "Export OpenAPI 3.1 JSON to the given path and exit")
	flag.Parse()

	if *exportOpenAPI != "" {
		mux := http.NewServeMux()
		humaAPI := api.NewHumaAPI(mux, &api.Server{})
		b, err := json.MarshalIndent(humaAPI.OpenAPI(), "", "  ")
		if err != nil {
			slog.Error("marshal openapi", "err", err)
			os.Exit(1)
		}
		if err := os.MkdirAll(filepath.Dir(*exportOpenAPI), 0o755); err != nil {
			slog.Error("mkdir openapi dir", "err", err)
			os.Exit(1)
		}
		if err := os.WriteFile(*exportOpenAPI, b, 0o644); err != nil {
			slog.Error("write openapi", "err", err)
			os.Exit(1)
		}
		slog.Info("exported openapi schema", "path", *exportOpenAPI)
		return
	}

	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.ConnectAndMigrate(ctx, cfg.DatabaseURL)
	if err != nil {
		slog.Error("database init failed", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	mediaStore, err := media.NewStore(cfg.MediaDir)
	if err != nil {
		slog.Error("media store init failed", "err", err)
		os.Exit(1)
	}

	queries := dbqueries.New(pool)
	aiSvc := ai.NewService(cfg.GeminiAPIKey, cfg.GeminiModel, cfg.GeminiEmbeddingModel, mediaStore, queries)
	ext := extract.New()
	tgBot := telegram.New(cfg.TelegramBotToken, queries, ext, mediaStore, aiSvc)
	tgBot.SetPublicBaseURL(cfg.PublicBaseURL)

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		aiSvc.StartWorker(ctx)
	}()
	go func() {
		defer wg.Done()
		tgBot.Start(ctx)
	}()
	go func() {
		defer wg.Done()
		runSessionPruner(ctx, queries)
	}()

	srv := &api.Server{
		Pool:          pool,
		Queries:       queries,
		Extractor:     ext,
		Media:         mediaStore,
		AI:            aiSvc,
		SecureCookies: strings.HasPrefix(strings.ToLower(cfg.PublicBaseURL), "https://"),
	}

	mux := http.NewServeMux()
	api.NewHumaAPI(mux, srv)

	// Mount native MCP server (Streamable HTTP with Bearer API token auth).
	mcpHandler := poolmcp.NewHTTPHandler(poolmcp.Deps{
		Queries:   queries,
		Extractor: srv.Extractor,
		Media:     mediaStore,
		AI:        aiSvc,
	})
	mux.Handle("/mcp", mcpHandler)
	mux.Handle("/mcp/", mcpHandler)

	// Auth-gated media serving: prevents unauthenticated access and cross-tenant enumeration.
	mux.Handle("GET /media/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		allowed, err := queries.CanUserAccessMediaPath(r.Context(), dbqueries.CanUserAccessMediaPathParams{
			UserID:    u.ID,
			MediaPath: rel,
		})
		if err != nil || !allowed {
			http.NotFound(w, r)
			return
		}
		abs, err := mediaStore.SafeAbsPath(rel)
		if err != nil {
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
	}))

	// Optional built Vue SPA fallback (when running single-binary mode without Caddy).
	if cfg.WebDistDir != "" {
		mux.Handle("/", spaHandler(cfg.WebDistDir))
	}

	authLimiter := auth.NewIPRateLimiter(20, 10)
	// Rate-limit auth endpoints BEFORE hitting DB in auth.Middleware; enforce CSRF Origin on cookie writes.
	csrfGuardedMux := withSessionCSRFGuard(cfg.PublicBaseURL, mux)
	handler := withCORS(cfg.PublicBaseURL, withAuthRateLimit(authLimiter, auth.Middleware(queries)(csrfGuardedMux)))

	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	go func() {
		slog.Info("shared-pool server listening", "addr", "http://localhost:"+cfg.Port, "docs", "http://localhost:"+cfg.Port+"/docs", "mcp", "http://localhost:"+cfg.Port+"/mcp")
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
	wg.Wait()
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
	normalized := strings.TrimRight(strings.TrimSpace(allowedOrigin), "/")
	isHTTPSProd := strings.HasPrefix(strings.ToLower(normalized), "https://")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if auth.SourceFromContext(r.Context()) == auth.SourceSession {
				origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
				secFetch := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
				if origin != "" {
					isLocalDev := !isHTTPSProd && (strings.HasPrefix(origin, "http://localhost:") || strings.HasPrefix(origin, "http://127.0.0.1:"))
					if origin != normalized && !isLocalDev {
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
	normalized := strings.TrimRight(strings.TrimSpace(allowedOrigin), "/")
	isHTTPSProd := strings.HasPrefix(strings.ToLower(normalized), "https://")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Add("Vary", "Origin")
			isExtension := strings.HasPrefix(origin, "chrome-extension://") || strings.HasPrefix(origin, "moz-extension://")
			isLocalDev := !isHTTPSProd && (strings.HasPrefix(origin, "http://localhost:") || strings.HasPrefix(origin, "http://127.0.0.1:"))

			if origin == normalized || isLocalDev {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
			} else if isExtension {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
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
