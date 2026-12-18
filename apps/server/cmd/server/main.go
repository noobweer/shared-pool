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
	aiSvc := ai.NewService(cfg.GeminiAPIKey, cfg.GeminiModel, cfg.GeminiEmbeddingModel, cfg.MediaDir, queries)
	go aiSvc.StartWorker(ctx)

	ext := extract.New()
	tgBot := telegram.New(cfg.TelegramBotToken, queries, ext, mediaStore, aiSvc)
	go tgBot.Start(ctx)

	srv := &api.Server{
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

	// Serve locally stored WebP media files with immutable caching.
	mediaFS := http.StripPrefix("/media/", http.FileServer(http.Dir(cfg.MediaDir)))
	mux.Handle("GET /media/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		mediaFS.ServeHTTP(w, r)
	}))

	// Serve built Vue SPA if WEB_DIST_DIR is configured (production container).
	if cfg.WebDistDir != "" {
		mux.Handle("/", spaHandler(cfg.WebDistDir))
	}

	handler := withCORS(cfg.PublicBaseURL, auth.Middleware(queries)(mux))

	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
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
}

func withCORS(allowedOrigin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && (origin == allowedOrigin || strings.HasPrefix(origin, "http://localhost:") || strings.HasPrefix(origin, "http://127.0.0.1:")) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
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
		http.ServeFile(w, r, filepath.Join(distDir, "index.html"))
	})
}
