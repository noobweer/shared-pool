package db_test

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/shared-pool/server/internal/db"
)

func indexExistsAndValid(t *testing.T, ctx context.Context, p *pgxpool.Pool, name string) (exists bool, valid bool) {
	t.Helper()
	err := p.QueryRow(ctx, `
		SELECT c.relname IS NOT NULL, i.indisvalid
		FROM pg_class c
		JOIN pg_index i ON i.indexrelid = c.oid
		WHERE c.relname = $1
	`, name).Scan(&exists, &valid)
	if err != nil {
		return false, false
	}
	return exists, valid
}

func TestMigration0003DownAndUpLivePG(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping PostgreSQL migration rollback test")
	}
	ctx := context.Background()

	// Ensure migrated to latest first.
	p, err := db.ConnectAndMigrate(ctx, dsn)
	if err != nil {
		t.Fatalf("initial ConnectAndMigrate failed: %v", err)
	}
	defer p.Close()

	if exists, valid := indexExistsAndValid(t, ctx, p, "idx_items_enrichment_user_pending"); !exists || !valid {
		t.Fatalf("after Up: idx_items_enrichment_user_pending exists=%v valid=%v, want true/true", exists, valid)
	}
	if exists, valid := indexExistsAndValid(t, ctx, p, "idx_users_lower_email_uniq"); !exists || !valid {
		t.Fatalf("after Up: idx_users_lower_email_uniq exists=%v valid=%v, want true/true", exists, valid)
	}

	sqlDB := stdlib.OpenDBFromPool(p)
	defer sqlDB.Close()

	// Roll back 0003 (NO TRANSACTION + DROP/CREATE INDEX CONCURRENTLY).
	if err := goose.DownToContext(ctx, sqlDB, "migrations", 2); err != nil {
		t.Fatalf("goose DownTo 2 failed: %v", err)
	}
	if exists, _ := indexExistsAndValid(t, ctx, p, "idx_items_enrichment_user_pending"); exists {
		t.Fatal("after DownTo 2: expected idx_items_enrichment_user_pending to be dropped")
	}
	if exists, _ := indexExistsAndValid(t, ctx, p, "idx_users_lower_email_uniq"); exists {
		t.Fatal("after DownTo 2: expected idx_users_lower_email_uniq to be dropped")
	}
	if exists, valid := indexExistsAndValid(t, ctx, p, "idx_items_space_id"); !exists || !valid {
		t.Fatalf("after DownTo 2: expected restored idx_items_space_id, got exists=%v valid=%v", exists, valid)
	}

	// Re-apply 0003 back to latest.
	if err := goose.UpContext(ctx, sqlDB, "migrations"); err != nil {
		t.Fatalf("goose Up (re-apply 0003) failed: %v", err)
	}
	for _, idx := range []string{
		"idx_space_members_user_id",
		"idx_users_lower_email_uniq",
		"idx_spaces_owner_inbox",
		"idx_items_space_created_at",
		"idx_items_space_unplaced",
		"idx_items_section_canvas",
		"idx_items_enrichment_pending",
		"idx_items_enrichment_user_pending",
		"idx_items_enrichment_processing",
		"idx_items_enrichment_user_active",
		"idx_sections_space_order",
	} {
		if exists, valid := indexExistsAndValid(t, ctx, p, idx); !exists || !valid {
			t.Fatalf("after re-Up: index %s exists=%v valid=%v, want true/true", idx, exists, valid)
		}
	}
}
