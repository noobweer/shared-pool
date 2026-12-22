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
	"github.com/shared-pool/server/internal/events"
	"github.com/shared-pool/server/internal/extract"
	poolmcp "github.com/shared-pool/server/internal/mcp"
	"github.com/shared-pool/server/internal/media"
	"github.com/shared-pool/server/internal/pool"
	"github.com/shared-pool/server/internal/telegram"
)

func main() {
	exportOpenAPI := flag.String("export-openapi", "", "Export OpenAPI 3.1 JSON to the given path and exit")
	cleanupOrphans := flag.Bool("cleanup-orphans", false, "Remove unreferenced media files older than 1 hour and exit")
	backfillEmbeddings := flag.Bool("backfill-embeddings", false, "Queue missing/outdated items for embedding generation and exit")
	flag.Parse()

	if *exportOpenAPI != "" {
		exportOpenAPISchema(*exportOpenAPI)
		return
	}

	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbPool, err := db.ConnectAndMigrate(ctx, cfg.DatabaseURL)
	if err != nil {
		slog.Error("database init failed", "err", err)
		os.Exit(1)
	}
	defer dbPool.Close()

	mediaStore, err := media.NewStore(cfg.MediaDir)
	if err != nil {
		slog.Error("media store init failed", "err", err)
		os.Exit(1)
	}

	queries := dbqueries.New(dbPool)
	if *cleanupOrphans {
		paths, err := queries.ListItemMediaPaths(ctx)
		if err != nil {
			slog.Error("list item media paths failed", "err", err)
			os.Exit(1)
		}
		keep := make(map[string]struct{}, len(paths)*2)
		for _, p := range paths {
			if p.MediaPath != "" {
				keep[p.MediaPath] = struct{}{}
			}
			if p.ThumbPath != "" {
				keep[p.ThumbPath] = struct{}{}
			}
		}
		removed, err := mediaStore.CleanOrphans(keep, time.Hour)
		if err != nil {
			slog.Error("orphan cleanup failed", "err", err)
			os.Exit(1)
		}
		slog.Info("media orphan cleanup finished", "removed", removed)
		return
	}

	eventBroker := events.NewBroker()
	authSvc := auth.NewService(dbPool, queries, eventBroker)
	aiSvc := ai.NewService(cfg.GeminiAPIKey, cfg.GeminiModel, cfg.GeminiEmbeddingModel, mediaStore, queries)
	aiSvc.SetEvents(eventBroker)
	if *backfillEmbeddings {
		n, err := aiSvc.RunEmbeddingBackfill(ctx)
		if err != nil {
			slog.Error("embedding backfill failed", "err", err)
			os.Exit(1)
		}
		slog.Info("queued items for embedding backfill", "count", n, "model", aiSvc.EmbeddingModelName())
		return
	}

	ext := extract.New()
	poolSvc := pool.NewService(dbPool, queries, ext, mediaStore, aiSvc)
	poolSvc.SetEvents(eventBroker)
	publicBaseURL := strings.TrimSpace(cfg.PublicBaseURL)
	tgBot := telegram.New(cfg.TelegramBotToken, authSvc, poolSvc)
	tgBot.SetPublicBaseURL(publicBaseURL)

	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		aiSvc.StartWorker(ctx)
	}()
	go func() {
		defer wg.Done()
		aiSvc.StartEmbeddingWorker(ctx)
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
		AuthSvc:       authSvc,
		PoolSvc:       poolSvc,
		Events:        eventBroker,
		PublicBaseURL: publicBaseURL,
		SecureCookies: strings.HasPrefix(strings.ToLower(publicBaseURL), "https://"),
	}

	mux := http.NewServeMux()
	api.NewHumaAPI(mux, srv)

	mcpHandler := poolmcp.NewHTTPHandler(poolmcp.Deps{
		PoolSvc: poolSvc,
		Media:   mediaStore,
	})
	mux.Handle("/mcp", mcpHandler)
	mux.Handle("/mcp/", mcpHandler)
	mux.Handle("GET /media/", mediaHandler(queries, mediaStore))

	if cfg.WebDistDir != "" {
		mux.Handle("/", spaHandler(cfg.WebDistDir))
	}

	authLimiter := auth.NewIPRateLimiter(20, 10)
	csrfGuardedMux := withSessionCSRFGuard(publicBaseURL, mux)
	handler := withRecover(withRequestLog(withHTTPDeadlines(withCORS(publicBaseURL, withAuthRateLimit(authLimiter, auth.Middleware(queries)(csrfGuardedMux))))))

	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	serverErrCh := make(chan error, 1)
	go func() {
		slog.Info("shared-pool server listening", "addr", "http://localhost:"+cfg.Port, "docs", "http://localhost:"+cfg.Port+"/docs", "mcp", "http://localhost:"+cfg.Port+"/mcp")
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErrCh <- err
		}
	}()

	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-serverErrCh:
		slog.Error("server error", "err", serveErr)
		stop()
	}

	eventBroker.Close()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		slog.Error("http server shutdown error", "err", err)
	}
	wg.Wait()
	if serveErr != nil {
		dbPool.Close()
		os.Exit(1)
	}
}

func exportOpenAPISchema(path string) {
	mux := http.NewServeMux()
	humaAPI := api.NewHumaAPI(mux, &api.Server{})
	b, err := json.MarshalIndent(humaAPI.OpenAPI(), "", "  ")
	if err != nil {
		slog.Error("marshal openapi", "err", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		slog.Error("mkdir openapi dir", "err", err)
		os.Exit(1)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		slog.Error("write openapi", "err", err)
		os.Exit(1)
	}
	slog.Info("exported openapi schema", "path", path)
}
