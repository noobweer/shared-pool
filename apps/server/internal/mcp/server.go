package poolmcp

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shared-pool/server/internal/ai"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/extract"
	"github.com/shared-pool/server/internal/media"
	"github.com/shared-pool/server/internal/pool"
)

type Deps struct {
	Queries   *db.Queries
	Extractor *extract.Extractor
	Media     *media.Store
	AI        *ai.Service
	PoolSvc   *pool.Service
}

func NewHTTPHandler(deps Deps) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "shared-pool",
		Version: "0.3.0",
	}, nil)

	registerItemTools(server, deps)
	registerSpaceTools(server, deps)

	mcpHandler := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return server
	}, &mcp.StreamableHTTPOptions{
		Stateless:                  true,
		JSONResponse:               true,
		DisableLocalhostProtection: true,
	})

	// Strictly require Bearer API token authentication on /mcp (no cookie auth).
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := auth.RequireBearerUser(r.Context()); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized","detail":"Provide Authorization: Bearer <api_token>"}`))
			return
		}
		mcpHandler.ServeHTTP(w, r)
	})
}
