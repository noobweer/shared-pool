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
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shared-pool/server/internal/ai"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/extract"
	"github.com/shared-pool/server/internal/media"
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
	s.registerAccessManagement(api)
	s.registerSpaces(api)
	s.registerItems(api)
	s.registerCanvas(api)
	s.registerAI(api)
	s.registerUploadHandler(mux)

	return api
}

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
	}, func(ctx context.Context, _ *struct{}) (*HealthOutput, error) {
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

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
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

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
