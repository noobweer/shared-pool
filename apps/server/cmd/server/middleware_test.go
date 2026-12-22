package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

func TestWithSessionCSRFGuard(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := withSessionCSRFGuard("https://pool.example.com", okHandler)
	user := &db.User{ID: uuid.New(), Role: "member"}

	cases := []struct {
		name     string
		method   string
		src      auth.AuthSource
		origin   string
		secFetch string
		wantCode int
	}{
		{"cross-origin session write blocked", http.MethodPost, auth.SourceSession, "https://evil.example", "", http.StatusForbidden},
		{"same-origin session write allowed", http.MethodPost, auth.SourceSession, "https://pool.example.com", "", http.StatusOK},
		{"cross-site sec-fetch without origin blocked", http.MethodDelete, auth.SourceSession, "", "cross-site", http.StatusForbidden},
		{"same-site sec-fetch without origin allowed", http.MethodPatch, auth.SourceSession, "", "same-origin", http.StatusOK},
		{"bearer token bypasses cookie CSRF check", http.MethodPost, auth.SourceBearer, "https://evil.example", "cross-site", http.StatusOK},
		{"safe GET skips CSRF check", http.MethodGet, auth.SourceSession, "https://evil.example", "cross-site", http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/api/v1/items", nil)
			req = req.WithContext(auth.WithUser(req.Context(), user, tc.src))
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.secFetch != "" {
				req.Header.Set("Sec-Fetch-Site", tc.secFetch)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantCode, rec.Body.String())
			}
		})
	}
}

func TestWithCORS(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := withCORS("https://pool.example.com", okHandler)

	// Allowed web origin includes credentials.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/items", nil)
	req.Header.Set("Origin", "https://pool.example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://pool.example.com" {
		t.Fatalf("unexpected ACAO: %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
	if rec.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("expected Allow-Credentials=true")
	}
	if rec.Header().Get("Vary") != "Origin" {
		t.Fatalf("expected Vary: Origin, got %q", rec.Header().Get("Vary"))
	}

	// Browser extension origin allowed without credentials.
	req = httptest.NewRequest(http.MethodOptions, "/api/v1/items", nil)
	req.Header.Set("Origin", "chrome-extension://abcdefghijklmnop")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "chrome-extension://abcdefghijklmnop" {
		t.Fatalf("unexpected extension ACAO: %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
	if rec.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("extension origin must not receive Allow-Credentials")
	}

	// Disallowed origin gets no ACAO header.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/items", nil)
	req.Header.Set("Origin", "https://attacker.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("disallowed origin received ACAO: %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestWithRecoverAndRequestLog(t *testing.T) {
	panicHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		panic("boom")
	})
	h := withRecover(withRequestLog(panicHandler))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/boom", nil)
	req.Header.Set("X-Request-ID", "bad id with spaces!!")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "internal server error") {
		t.Fatalf("unexpected body: %q", rec.Body.String())
	}
	if gotID := rec.Header().Get("X-Request-ID"); gotID == "" || strings.Contains(gotID, " ") {
		t.Fatalf("expected sanitized request id, got %q", gotID)
	}
}

func TestWithAuthRateLimit(t *testing.T) {
	limiter := auth.NewIPRateLimiter(1, 1)
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := withAuthRateLimit(limiter, okHandler)

	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req1.RemoteAddr = "198.51.100.1:1234"
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("first login attempt status = %d, want 200", rec1.Code)
	}

	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req2.RemoteAddr = "198.51.100.1:1234"
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("second login attempt status = %d, want 429", rec2.Code)
	}
	if rec2.Header().Get("Retry-After") != "60" {
		t.Fatalf("expected Retry-After: 60, got %q", rec2.Header().Get("Retry-After"))
	}
}

func TestMediaHandlerUnauthorizedAndBadPath(t *testing.T) {
	h := mediaHandler(nil, nil)

	// Unauthenticated request returns 401.
	req := httptest.NewRequest(http.MethodGet, "/media/test.jpg", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth status = %d, want 401", rec.Code)
	}

	// Empty/directory path returns 404 before querying DB.
	user := &db.User{ID: uuid.New(), Role: "member"}
	for _, p := range []string{"/media/", "/media/folder/"} {
		req = httptest.NewRequest(http.MethodGet, p, nil)
		req = req.WithContext(auth.WithUser(req.Context(), user, auth.SourceSession))
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("path %s status = %d, want 404", p, rec.Code)
		}
	}
}

func TestSpaHandler(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><title>SP</title>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "app.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := spaHandler(dir)

	// API prefix must not fall back to index.html.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("/api fallback status = %d, want 404", rec.Code)
	}

	// Hashed asset gets immutable cache header.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset status=%d cc=%q", rec.Code, rec.Header().Get("Cache-Control"))
	}

	// SPA route falls back to index.html with no-cache.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/spaces/abc123", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("spa fallback status=%d cc=%q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}
