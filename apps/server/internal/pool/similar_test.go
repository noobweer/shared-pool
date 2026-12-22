package pool

import (
	"context"
	"errors"
	"testing"

	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/shortid"
)

func TestFindSimilarItemsLivePG(t *testing.T) {
	svc, createUser := openVectorTestService(t)
	ctx := context.Background()

	alice := createUser("alice-sim")
	bob := createUser("bob-sim")
	aliceSpace, err := svc.CreateSpace(ctx, CreateSpaceInput{UserID: alice, Name: "Refs", Icon: "layout", Visibility: "private"})
	if err != nil {
		t.Fatalf("create alice space: %v", err)
	}
	bobSpace, err := svc.CreateSpace(ctx, CreateSpaceInput{UserID: bob, Name: "Bob Refs", Icon: "lock", Visibility: "private"})
	if err != nil {
		t.Fatalf("create bob space: %v", err)
	}

	source := insertVectorTestItem(t, svc, alice, aliceSpace.ID, "Source Card", "image", []string{"ui"}, makeNormalizedTestVec(0, 1, 0), "gemini-embedding-2")
	near := insertVectorTestItem(t, svc, alice, aliceSpace.ID, "Very Similar", "image", []string{"ui"}, makeNormalizedTestVec(0, 1, 0.2), "gemini-embedding-2")
	far := insertVectorTestItem(t, svc, alice, aliceSpace.ID, "Far Away", "web", []string{"code"}, makeNormalizedTestVec(5, 6, 0), "gemini-embedding-2")
	wrongModel := insertVectorTestItem(t, svc, alice, aliceSpace.ID, "Wrong Model", "image", []string{"ui"}, makeNormalizedTestVec(0, 1, 0), "other-model")
	bobItem := insertVectorTestItem(t, svc, bob, bobSpace.ID, "Bob Identical", "image", []string{"ui"}, makeNormalizedTestVec(0, 1, 0), "gemini-embedding-2")

	// Unembedded item exists -> empty slice, no error.
	unembedded, err := svc.Queries.CreateItem(ctx, db.CreateItemParams{
		ShortID:          shortid.New(6),
		SpaceID:          aliceSpace.ID,
		CreatedBy:        alice,
		Kind:             "web",
		Domain:           "example.com",
		Title:            "Pending Embed",
		Tags:             []string{},
		EnrichmentStatus: "done",
		RawMeta:          []byte("{}"),
	})
	if err != nil {
		t.Fatalf("create unembedded item: %v", err)
	}
	if empty, err := svc.FindSimilarItems(ctx, alice, unembedded.ID, 8, 0.35); err != nil || len(empty) != 0 {
		t.Fatalf("expected empty slice for unembedded item, got len=%d err=%v", len(empty), err)
	}

	// Bob cannot inspect Alice's item similarity.
	if _, err := svc.FindSimilarItems(ctx, bob, source, 8, 0.35); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-user item, got %v", err)
	}

	got, err := svc.FindSimilarItems(ctx, alice, source, 8, 0.35)
	if err != nil {
		t.Fatalf("FindSimilarItems: %v", err)
	}
	if len(got) != 1 || got[0].Item.ID != near {
		t.Fatalf("got %d similar items, want only near %s (excluding self %s, far %s, wrongModel %s, bob %s)",
			len(got), near, source, far, wrongModel, bobItem)
	}
	if got[0].Similarity < 0.95 {
		t.Fatalf("expected similarity >= 0.95, got %f", got[0].Similarity)
	}
}
