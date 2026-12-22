package db_test

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pgvector/pgvector-go"
	"github.com/pressly/goose/v3"
	"github.com/shared-pool/server/internal/db"
	sqlc "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/shortid"
)

func TestMigration0004EmbeddingsAndQueueLivePG(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping PostgreSQL 0004 migration test")
	}
	ctx := context.Background()
	p, err := db.ConnectAndMigrate(ctx, dsn)
	if err != nil {
		t.Fatalf("ConnectAndMigrate: %v", err)
	}
	defer p.Close()

	for _, idx := range []string{
		"idx_items_media_path",
		"idx_items_thumb_path",
		"idx_items_media_sha256",
		"idx_items_embedding_pending",
		"idx_items_embedding_processing",
		"idx_items_embedding_hnsw",
	} {
		if exists, valid := indexExistsAndValid(t, ctx, p, idx); !exists || !valid {
			t.Fatalf("index %s exists=%v valid=%v, want true/true", idx, exists, valid)
		}
	}

	q := sqlc.New(p)
	u, err := q.CreateUser(ctx, sqlc.CreateUserParams{
		Email: fmt.Sprintf("emb-%s@example.test", shortid.New(6)), PasswordHash: "h", DisplayName: "Emb", Role: "member",
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = p.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID)
	})
	sp, err := q.CreateSpace(ctx, sqlc.CreateSpaceParams{
		ShortID: shortid.New(6), OwnerID: u.ID, Name: "Emb Space", Icon: "layers", Visibility: "private",
	})
	if err != nil {
		t.Fatalf("create space: %v", err)
	}

	// Item still enriching MUST NOT appear in pending embeddings queue.
	pendingEnrich, err := q.CreateItem(ctx, sqlc.CreateItemParams{
		ShortID: shortid.New(6), SpaceID: sp.ID, CreatedBy: u.ID, Kind: "web", Domain: "example.test",
		Title: "Wait Enrich", Tags: []string{}, CanvasW: 280, EnrichmentStatus: "pending", RawMeta: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("create pending item: %v", err)
	}
	rows, err := q.ListPendingEmbeddingsForNextUser(ctx, 10)
	if err != nil {
		t.Fatalf("ListPendingEmbeddingsForNextUser: %v", err)
	}
	for _, r := range rows {
		if r.ID == pendingEnrich.ID {
			t.Fatal("item with enrichment_status=pending must wait before embedding")
		}
	}

	// After enrich finishes, item enters embedding queue and accepts a 768-dim vector.
	if err := q.MergeItemEnrichment(ctx, sqlc.MergeItemEnrichmentParams{
		ID: pendingEnrich.ID, Title: "Ready", AiSummary: "Summary", UserNoteEn: "", Tags: []string{"ui"}, EnrichmentStatus: "done",
	}); err != nil {
		t.Fatalf("MergeItemEnrichment: %v", err)
	}
	rows, err = q.ListPendingEmbeddingsForNextUser(ctx, 10)
	if err != nil {
		t.Fatalf("ListPendingEmbeddingsForNextUser after enrich: %v", err)
	}
	found := false
	for _, r := range rows {
		if r.ID == pendingEnrich.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("expected item to enter embedding queue after enrichment done")
	}

	vec := make([]float32, 768)
	vec[0] = 1
	// SetItemEmbedding must NOT overwrite rows that are still 'pending' (prevents stale vector races).
	if err := q.SetItemEmbedding(ctx, sqlc.SetItemEmbeddingParams{
		ID: pendingEnrich.ID, Embedding: pgvector.NewVector(vec), EmbeddingModel: "gemini-embedding-2",
	}); err != nil {
		t.Fatalf("SetItemEmbedding pending guard: %v", err)
	}
	var st string
	if err := p.QueryRow(ctx, "SELECT embedding_status FROM items WHERE id = $1", pendingEnrich.ID).Scan(&st); err != nil || st != "pending" {
		t.Fatalf("expected status to stay pending before MarkEmbeddingsProcessing, got %q err=%v", st, err)
	}
	if err := q.MarkEmbeddingsProcessing(ctx, []uuid.UUID{pendingEnrich.ID}); err != nil {
		t.Fatalf("MarkEmbeddingsProcessing: %v", err)
	}
	if err := q.SetItemEmbedding(ctx, sqlc.SetItemEmbeddingParams{
		ID: pendingEnrich.ID, Embedding: pgvector.NewVector(vec), EmbeddingModel: "gemini-embedding-2",
	}); err != nil {
		t.Fatalf("SetItemEmbedding: %v", err)
	}
	if err := p.QueryRow(ctx, "SELECT embedding_status FROM items WHERE id = $1", pendingEnrich.ID).Scan(&st); err != nil || st != "done" {
		t.Fatalf("expected status done after SetItemEmbedding, got %q err=%v", st, err)
	}
	// Backfill for the SAME model must NOT re-queue already-'done' items.
	if n, err := q.ResetAllEmbeddingsPending(ctx, "gemini-embedding-2"); err != nil || n != 0 {
		t.Fatalf("ResetAllEmbeddingsPending same model got n=%d err=%v, want 0", n, err)
	}
	// Backfill for a DIFFERENT model must re-queue mismatched 'done' items.
	n, err := q.ResetAllEmbeddingsPending(ctx, "gemini-embedding-3")
	if err != nil || n != 1 {
		t.Fatalf("ResetAllEmbeddingsPending model mismatch got n=%d err=%v, want 1", n, err)
	}
	if err := p.QueryRow(ctx, "SELECT embedding_status FROM items WHERE id = $1", pendingEnrich.ID).Scan(&st); err != nil || st != "pending" {
		t.Fatalf("expected status pending after model-mismatch backfill, got %q err=%v", st, err)
	}
	if err := q.MarkEmbeddingsProcessing(ctx, []uuid.UUID{pendingEnrich.ID}); err != nil {
		t.Fatalf("MarkEmbeddingsProcessing 2: %v", err)
	}
	if err := p.QueryRow(ctx, "SELECT embedding_status FROM items WHERE id = $1", pendingEnrich.ID).Scan(&st); err != nil || st != "processing" {
		t.Fatalf("expected status processing, got %q err=%v", st, err)
	}

	// Verify 0004 rollback and re-apply.
	sqlDB := stdlib.OpenDBFromPool(p)
	defer sqlDB.Close()
	if err := goose.DownToContext(ctx, sqlDB, "migrations", 3); err != nil {
		t.Fatalf("goose DownTo 3: %v", err)
	}
	if exists, _ := indexExistsAndValid(t, ctx, p, "idx_items_embedding_hnsw"); exists {
		t.Fatal("expected idx_items_embedding_hnsw to be dropped on DownTo 3")
	}
	if err := goose.UpContext(ctx, sqlDB, "migrations"); err != nil {
		t.Fatalf("goose re-Up 4: %v", err)
	}
	if exists, valid := indexExistsAndValid(t, ctx, p, "idx_items_embedding_hnsw"); !exists || !valid {
		t.Fatalf("after re-Up: idx_items_embedding_hnsw exists=%v valid=%v", exists, valid)
	}
}
