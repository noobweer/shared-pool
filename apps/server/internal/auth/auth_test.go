package auth

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestArgon2PasswordRoundTrip(t *testing.T) {
	hash, err := HashPassword("super-secret-pass-123")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !VerifyPassword("super-secret-pass-123", hash) {
		t.Fatal("VerifyPassword returned false for valid password")
	}
	if VerifyPassword("wrong-password", hash) {
		t.Fatal("VerifyPassword returned true for wrong password")
	}
	VerifyDummy("any-password")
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
