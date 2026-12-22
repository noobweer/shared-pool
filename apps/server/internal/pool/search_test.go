package pool

import (
	"context"
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pgvector/pgvector-go"
	"github.com/shared-pool/server/internal/ai"
	dbpkg "github.com/shared-pool/server/internal/db"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/shortid"
)

func makeNormalizedTestVec(seedIdx, secondaryIdx int, secondaryWeight float32) pgvector.Vector {
	vals := make([]float32, ai.EmbeddingDim)
	vals[seedIdx%ai.EmbeddingDim] = 1.0
	if secondaryWeight != 0 {
		vals[secondaryIdx%ai.EmbeddingDim] = secondaryWeight
	}
	var sum float64
	for _, v := range vals {
		sum += float64(v * v)
	}
	norm := float32(math.Sqrt(sum))
	for i := range vals {
		vals[i] /= norm
	}
	return pgvector.NewVector(vals)
}

func TestNormalizeSearchMode(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", SearchModeAuto},
		{"auto", SearchModeAuto},
		{" AUTO ", SearchModeAuto},
		{"lexical", SearchModeLexical},
		{"LEXICAL", SearchModeLexical},
		{"semantic", SearchModeSemantic},
		{"unknown", SearchModeAuto},
	}
	for _, tc := range cases {
		if got := NormalizeSearchMode(tc.in); got != tc.want {
			t.Errorf("NormalizeSearchMode(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMergeRRF(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	mk := func(id uuid.UUID, title string, created time.Time) db.ListItemsRow {
		return db.ListItemsRow{Item: db.Item{ID: id, Title: title, CreatedAt: created}}
	}
	idA, idB, idC, idD := uuid.New(), uuid.New(), uuid.New(), uuid.New()

	lex := []db.ListItemsRow{
		mk(idA, "lex-1", t0),
		mk(idB, "both-2", t0.Add(time.Minute)),
		mk(idC, "lex-3", t0.Add(2*time.Minute)),
	}
	sem := []db.ListItemsRow{
		mk(idB, "both-2", t0.Add(time.Minute)),
		mk(idD, "sem-2", t0.Add(3*time.Minute)),
	}

	merged := MergeRRF(lex, sem, 60)
	if len(merged) != 4 {
		t.Fatalf("len(merged) = %d, want 4", len(merged))
	}
	// idB appears in both lists (1/62 + 1/61), beating idA (1/61) and idD (1/62).
	if merged[0].Item.ID != idB {
		t.Fatalf("merged[0] = %s, want idB %s", merged[0].Item.Title, idB)
	}
	if merged[1].Item.ID != idA {
		t.Fatalf("merged[1] = %s, want idA %s", merged[1].Item.Title, idA)
	}
	// idD has 1/62, idC has 1/63.
	if merged[2].Item.ID != idD {
		t.Fatalf("merged[2] = %s, want idD %s", merged[2].Item.Title, idD)
	}
	if merged[3].Item.ID != idC {
		t.Fatalf("merged[3] = %s, want idC %s", merged[3].Item.Title, idC)
	}

	// Default k fallback for k <= 0 and tie-breaking favors lexical over semantic-only.
	tie := MergeRRF([]db.ListItemsRow{mk(idA, "lex", t0)}, []db.ListItemsRow{mk(idD, "sem", t0.Add(time.Hour))}, 0)
	if tie[0].Item.ID != idA {
		t.Fatalf("tie[0] = %s, want lexical idA", tie[0].Item.Title)
	}
}

func TestSliceRows(t *testing.T) {
	rows := []db.ListItemsRow{{Item: db.Item{Title: "a"}}, {Item: db.Item{Title: "b"}}, {Item: db.Item{Title: "c"}}}
	if got := sliceRows(rows, 1, 2); len(got) != 2 || got[0].Item.Title != "b" {
		t.Fatalf("unexpected slice: %+v", got)
	}
	if got := sliceRows(rows, 10, 5); len(got) != 0 {
		t.Fatalf("expected empty slice past end, got %d", len(got))
	}
}

func openVectorTestService(t *testing.T) (*Service, func(prefix string) uuid.UUID) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping pgvector integration tests")
	}
	ctx := context.Background()
	p, err := dbpkg.ConnectAndMigrate(ctx, dsn)
	if err != nil {
		t.Fatalf("ConnectAndMigrate: %v", err)
	}
	t.Cleanup(p.Close)
	q := db.New(p)
	aiSvc := ai.NewService("test-key-unused", "gemini-flash-lite-latest", "gemini-embedding-2", nil, q)
	svc := NewService(p, q, nil, nil, aiSvc)

	createUser := func(prefix string) uuid.UUID {
		t.Helper()
		u, err := q.CreateUser(ctx, db.CreateUserParams{
			Email:        fmt.Sprintf("%s-%s@example.test", prefix, shortid.New(6)),
			PasswordHash: "hash",
			DisplayName:  prefix,
			Role:         "member",
		})
		if err != nil {
			t.Fatalf("create user %s: %v", prefix, err)
		}
		t.Cleanup(func() {
			_, _ = p.Exec(context.Background(), "DELETE FROM users WHERE id = $1", u.ID)
		})
		return u.ID
	}
	return svc, createUser
}

func insertVectorTestItem(t *testing.T, svc *Service, userID, spaceID uuid.UUID, title, kind string, tags []string, vec pgvector.Vector, model string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	it, err := svc.Queries.CreateItem(ctx, db.CreateItemParams{
		ShortID:          shortid.New(6),
		SpaceID:          spaceID,
		CreatedBy:        userID,
		Kind:             kind,
		Domain:           "example.com",
		Title:            title,
		Tags:             tags,
		EnrichmentStatus: "done",
		RawMeta:          []byte("{}"),
	})
	if err != nil {
		t.Fatalf("create item %s: %v", title, err)
	}
	if err := svc.Queries.MarkEmbeddingsProcessing(ctx, []uuid.UUID{it.ID}); err != nil {
		t.Fatalf("mark processing %s: %v", title, err)
	}
	if err := svc.Queries.SetItemEmbedding(ctx, db.SetItemEmbeddingParams{
		ID:             it.ID,
		Embedding:      vec,
		EmbeddingModel: model,
	}); err != nil {
		t.Fatalf("set embedding %s: %v", title, err)
	}
	return it.ID
}

func TestSearchSemanticTxIterativeScanAndIsolation(t *testing.T) {
	svc, createUser := openVectorTestService(t)
	ctx := context.Background()

	alice := createUser("alice-sem")
	bob := createUser("bob-sem")
	aliceSpace1, err := svc.CreateSpace(ctx, CreateSpaceInput{UserID: alice, Name: "Alice Design", Icon: "layout", Visibility: "private"})
	if err != nil {
		t.Fatalf("create alice space 1: %v", err)
	}
	aliceSpace2, err := svc.CreateSpace(ctx, CreateSpaceInput{UserID: alice, Name: "Alice Other", Icon: "code", Visibility: "private"})
	if err != nil {
		t.Fatalf("create alice space 2: %v", err)
	}
	bobSpace, err := svc.CreateSpace(ctx, CreateSpaceInput{UserID: bob, Name: "Bob Private", Icon: "lock", Visibility: "private"})
	if err != nil {
		t.Fatalf("create bob space: %v", err)
	}

	bobItem := insertVectorTestItem(t, svc, bob, bobSpace.ID, "Bob Exact", "web", []string{"ui"}, makeNormalizedTestVec(0, 1, 0), "gemini-embedding-2")
	wrongModel := insertVectorTestItem(t, svc, alice, aliceSpace1.ID, "Wrong Model", "web", []string{"ui"}, makeNormalizedTestVec(0, 1, 0), "other-model")
	otherSpace := insertVectorTestItem(t, svc, alice, aliceSpace2.ID, "Other Space", "web", []string{"ui"}, makeNormalizedTestVec(0, 1, 0.05), "gemini-embedding-2")
	target := insertVectorTestItem(t, svc, alice, aliceSpace1.ID, "Target Design", "web", []string{"ui"}, makeNormalizedTestVec(0, 1, 0.4), "gemini-embedding-2")
	wrongTag := insertVectorTestItem(t, svc, alice, aliceSpace1.ID, "Wrong Tag", "web", []string{"backend"}, makeNormalizedTestVec(0, 1, 0.1), "gemini-embedding-2")

	queryVec := makeNormalizedTestVec(0, 1, 0)
	rows, err := svc.searchSemanticTx(ctx, ListItemsFilter{
		UserID:  alice,
		SpaceID: &aliceSpace1.ID,
		Kind:    "web",
		Tag:     "ui",
	}, queryVec, 10)
	if err != nil {
		t.Fatalf("searchSemanticTx: %v", err)
	}
	if len(rows) != 1 || rows[0].Item.ID != target {
		t.Fatalf("got %d rows, want only target %s (not bob %s, wrongModel %s, otherSpace %s, wrongTag %s)",
			len(rows), target, bobItem, wrongModel, otherSpace, wrongTag)
	}

	allRows, err := svc.searchSemanticTx(ctx, ListItemsFilter{UserID: alice}, queryVec, 10)
	if err != nil {
		t.Fatalf("searchSemanticTx all: %v", err)
	}
	if len(allRows) != 3 {
		t.Fatalf("got %d rows, want 3 (otherSpace, wrongTag, target)", len(allRows))
	}
	if allRows[0].Item.ID != otherSpace || allRows[1].Item.ID != wrongTag || allRows[2].Item.ID != target {
		t.Fatalf("unexpected cosine ordering: %s, %s, %s", allRows[0].Item.Title, allRows[1].Item.Title, allRows[2].Item.Title)
	}

	// Lexical mode works without calling Gemini.
	res, err := svc.SearchItems(ctx, ListItemsFilter{UserID: alice, Query: "Target", Mode: SearchModeLexical})
	if err != nil {
		t.Fatalf("SearchItems lexical: %v", err)
	}
	if res.SearchMode != SearchModeLexical || len(res.Items) != 1 || res.Items[0].Item.ID != target {
		t.Fatalf("unexpected lexical result: mode=%s items=%d", res.SearchMode, len(res.Items))
	}

	// Canvas-only update must NOT reset embedding_status.
	x := 120.0
	canvasUpd, err := svc.UpdateItem(ctx, UpdateItemInput{UserID: alice, ItemID: target, CanvasX: &x})
	if err != nil {
		t.Fatalf("UpdateItem canvas: %v", err)
	}
	if canvasUpd.Item.EmbeddingStatus != "done" {
		t.Fatalf("canvas-only update reset embedding_status to %q, want done", canvasUpd.Item.EmbeddingStatus)
	}

	// Text/note update must clear stale user_note_en and reset embedding_status to pending.
	newNote := "новая заметка"
	textUpd, err := svc.UpdateItem(ctx, UpdateItemInput{UserID: alice, ItemID: target, UserNote: &newNote})
	if err != nil {
		t.Fatalf("UpdateItem note: %v", err)
	}
	if textUpd.Item.EmbeddingStatus != "pending" || textUpd.Item.UserNoteEn != "" {
		t.Fatalf("note update got status=%q note_en=%q, want pending/empty", textUpd.Item.EmbeddingStatus, textUpd.Item.UserNoteEn)
	}
}

func TestMergeRRFDuplicateIDs(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	idA, idB := uuid.New(), uuid.New()
	rowA := db.ListItemsRow{Item: db.Item{ID: idA, Title: "A", CreatedAt: t0}}
	rowB := db.ListItemsRow{Item: db.Item{ID: idB, Title: "B", CreatedAt: t0.Add(time.Minute)}}

	merged := MergeRRF([]db.ListItemsRow{rowA, rowA, rowB}, []db.ListItemsRow{rowB, rowB}, 60)
	if len(merged) != 2 {
		t.Fatalf("len(merged) = %d, want 2", len(merged))
	}
	// Both A (1/61) and B (1/62 + 1/61) appear once; duplicate rowB must not double-count.
	if merged[0].Item.ID != idB || merged[1].Item.ID != idA {
		t.Fatalf("unexpected ordering: %v", []string{merged[0].Item.Title, merged[1].Item.Title})
	}
}
