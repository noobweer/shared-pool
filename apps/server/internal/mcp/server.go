package poolmcp

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shared-pool/server/internal/auth"
	"github.com/shared-pool/server/internal/media"
	"github.com/shared-pool/server/internal/pool"
)

type Deps struct {
	PoolSvc *pool.Service
	Media   *media.Store
}

func NewHTTPHandler(deps Deps) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "shared-pool",
		Version: pool.ServerVersion,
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

	limiter := auth.NewIPRateLimiter(120, 40)

	// Strictly require Bearer API token authentication on /mcp (no cookie auth).
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := auth.RequireBearerUser(r.Context())
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized","detail":"Provide Authorization: Bearer <api_token>"}`))
			return
		}
		if !limiter.AllowKey("mcp:" + u.ID.String()) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate_limited","detail":"Too many MCP requests, try again shortly"}`))
			return
		}
		mcpHandler.ServeHTTP(w, r)
	})
}
