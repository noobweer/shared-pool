package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDefaultsAndPrecedence(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("PGHOST", "")
	t.Setenv("PORT", "")
	t.Setenv("MEDIA_DIR", "./tmp-media")
	t.Setenv("PUBLIC_BASE_URL", "  https://pool.example.com  ")

	cfg := Load()
	if cfg.Port != "8080" {
		t.Fatalf("default Port = %q, want 8080", cfg.Port)
	}
	if !filepath.IsAbs(cfg.MediaDir) {
		t.Fatalf("MediaDir should be absolute, got %q", cfg.MediaDir)
	}
	if cfg.PublicBaseURL != "https://pool.example.com" {
		t.Fatalf("PublicBaseURL not trimmed: %q", cfg.PublicBaseURL)
	}
	if !strings.HasPrefix(cfg.DatabaseURL, "postgres://sharedpool:sharedpool@127.0.0.1:5432/sharedpool") {
		t.Fatalf("unexpected default DatabaseURL: %q", cfg.DatabaseURL)
	}

	// PG* variables build properly URL-encoded DSN when DATABASE_URL is unset.
	t.Setenv("PGHOST", "db.internal")
	t.Setenv("PGPORT", "6432")
	t.Setenv("PGUSER", "appuser")
	t.Setenv("PGPASSWORD", "p@ss:/?#word")
	t.Setenv("PGDATABASE", "vault")
	t.Setenv("PGSSLMODE", "require")
	cfg = Load()
	if !strings.Contains(cfg.DatabaseURL, "db.internal:6432/vault?sslmode=require") {
		t.Fatalf("unexpected PG* DatabaseURL: %q", cfg.DatabaseURL)
	}
	if !strings.Contains(cfg.DatabaseURL, "p%40ss%3A%2F%3F%23word") {
		t.Fatalf("expected password to be URL-encoded in DSN, got %q", cfg.DatabaseURL)
	}

	// Explicit DATABASE_URL overrides PG* variables.
	want := "postgres://override:secret@10.0.0.1:5432/override?sslmode=disable"
	t.Setenv("DATABASE_URL", want)
	cfg = Load()
	if cfg.DatabaseURL != want {
		t.Fatalf("DATABASE_URL precedence failed: got %q, want %q", cfg.DatabaseURL, want)
	}
}
