package auth

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"golang.org/x/crypto/argon2"
)

func TestArgon2PasswordRoundTrip(t *testing.T) {
	hash, err := HashPassword("super-secret-pass-123")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=4$") {
		t.Fatalf("expected PHC argon2id hash, got %q", hash)
	}
	if NeedsRehash(hash) {
		t.Fatal("fresh PHC hash should not need rehash")
	}
	if !VerifyPassword("super-secret-pass-123", hash) {
		t.Fatal("VerifyPassword returned false for valid password")
	}
	if VerifyPassword("wrong-password", hash) {
		t.Fatal("VerifyPassword returned true for wrong password")
	}
	// Legacy format must still verify and report NeedsRehash == true.
	salt := []byte("0123456789abcdef")
	raw := argon2.IDKey([]byte("legacy-pass"), salt, 3, 64*1024, 4, 32)
	legacy := "argon2id$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(raw)
	if !VerifyPassword("legacy-pass", legacy) {
		t.Fatal("legacy hash failed verification")
	}
	if !NeedsRehash(legacy) {
		t.Fatal("legacy hash should trigger rehash")
	}
	// Corrupted/zero-length hashes must fail closed.
	for _, bad := range []string{"", "argon2id$$", "argon2id$AAAA$", "$argon2id$v=19$m=65536,t=3,p=4$AAAA$"} {
		if VerifyPassword("anything", bad) {
			t.Fatalf("VerifyPassword accepted malformed hash %q", bad)
		}
	}
	VerifyDummy("any-password")
}

func TestIsAllowedOriginAndRequireSessionUser(t *testing.T) {
	if !IsAllowedOrigin("https://pool.example.com/", "https://pool.example.com") {
		t.Fatal("expected exact HTTPS origin with trailing slash to pass")
	}
	if IsAllowedOrigin("http://localhost:5173", "https://pool.example.com") {
		t.Fatal("expected localhost origin to be rejected in HTTPS prod mode")
	}
	if !IsAllowedOrigin("http://localhost:5173", "http://localhost:8080") {
		t.Fatal("expected localhost origin to pass in HTTP dev mode")
	}

	u := &db.User{ID: uuid.New()}
	bearerCtx := WithUser(context.Background(), u, SourceBearer)
	if _, err := RequireSessionUser(bearerCtx); err == nil {
		t.Fatal("RequireSessionUser must reject Bearer auth")
	}
	sessionCtx := WithUser(context.Background(), u, SourceSession)
	if got, err := RequireSessionUser(sessionCtx); err != nil || got.ID != u.ID {
		t.Fatalf("RequireSessionUser failed for session user: got=%v err=%v", got, err)
	}
}

func TestClientIPProxySpoofing(t *testing.T) {
	// 1. Direct public client cannot spoof X-Forwarded-For
	r1 := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	r1.RemoteAddr = "203.0.113.50:54321"
	r1.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := ClientIP(r1); got != "203.0.113.50" {
		t.Fatalf("direct public ClientIP = %q, want 203.0.113.50", got)
	}

	// 2. Behind Traefik -> Caddy (private proxies): attacker injects spoofed leftmost IP;
	// right-to-left walk must pick the real public client IP (198.51.100.22), NOT spoofed 9.9.9.9!
	r2 := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	r2.RemoteAddr = "172.18.0.3:40000"
	r2.Header.Set("X-Forwarded-For", "9.9.9.9, 198.51.100.22, 172.18.0.2")
	if got := ClientIP(r2); got != "198.51.100.22" {
		t.Fatalf("proxied ClientIP = %q, want 198.51.100.22", got)
	}
}

func TestIPRateLimiterBoundedAndThrottles(t *testing.T) {
	rl := NewIPRateLimiter(60, 2)
	rl.maxEntries = 10

	if !rl.AllowKey("ip-a") || !rl.AllowKey("ip-a") {
		t.Fatal("first 2 burst requests should be allowed")
	}
	if rl.AllowKey("ip-a") {
		t.Fatal("3rd immediate request should be rate-limited")
	}

	// Verify hard cap prevents unbounded map growth under header flood
	for i := range 30 {
		rl.AllowKey(fmt.Sprintf("flood-%d", i))
	}
	if len(rl.limiters) > rl.maxEntries {
		t.Fatalf("limiter map exceeded cap: got %d > %d", len(rl.limiters), rl.maxEntries)
	}
}
