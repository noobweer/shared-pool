package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/shared-pool/server/internal/auth"
	"github.com/shared-pool/server/internal/events"
	"github.com/shared-pool/server/internal/pool"
)

// Server is the thin HTTP/Huma delivery layer. All persistence, transactions,
// media lifecycle, and event fan-out live in AuthSvc and PoolSvc.
type Server struct {
	AuthSvc       *auth.Service
	PoolSvc       *pool.Service
	Events        *events.Broker
	PublicBaseURL string
	SecureCookies bool
}

func NewHumaAPI(mux *http.ServeMux, s *Server) huma.API {
	cfg := huma.DefaultConfig("Shared Pool API", pool.ServerVersion)
	cfg.DocsPath = "/docs"
	cfg.OpenAPIPath = "/openapi"
	api := humago.New(mux, cfg)

	itemsLimiter := auth.NewIPRateLimiter(60, 20)

	s.registerHealth(api)
	s.registerAuth(api)
	s.registerAccessManagement(api)
	s.registerSpaces(api)
	s.registerItems(api, itemsLimiter)
	s.registerUpload(api, itemsLimiter)
	s.registerCanvas(api)
	s.registerAI(api)
	s.registerEventsHandler(mux)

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
		if s.PoolSvc != nil {
			if err := s.PoolSvc.Ping(ctx); err != nil {
				return nil, unavailErr("health database ping", err)
			}
		}
		out := &HealthOutput{}
		out.Body.Status = "ok"
		return out, nil
	})
}

func internalErr(op string, err error) error {
	slog.Error(op, "err", err)
	return huma.Error500InternalServerError("internal server error")
}

func unavailErr(op string, err error) error {
	slog.Error(op, "err", err)
	return huma.Error503ServiceUnavailable("service unavailable")
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
