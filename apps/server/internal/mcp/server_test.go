package poolmcp

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

func TestNewHTTPHandlerRequiresBearerAndRateLimits(t *testing.T) {
	h := NewHTTPHandler(Deps{})

	// Unauthenticated request returns 401.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth /mcp status = %d, want 401", rec.Code)
	}

	// Session cookie user (not Bearer API token) must be rejected with 401.
	user := &db.User{ID: uuid.New(), Role: "owner"}
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req = req.WithContext(auth.WithUser(req.Context(), user, auth.SourceSession))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("session-only /mcp status = %d, want 401", rec.Code)
	}

	// Bearer token burst beyond 20 hits 429 rate limit.
	got429 := false
	for range 25 {
		req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		req = req.WithContext(auth.WithUser(req.Context(), user, auth.SourceBearer))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("expected /mcp rate limiter to return 429 after burst of 20")
	}
}
