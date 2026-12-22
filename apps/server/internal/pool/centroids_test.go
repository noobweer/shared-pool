package pool

import (
	"context"
	"testing"

	db "github.com/shared-pool/server/internal/db/sqlc"
)

func TestComputeSpaceEmbeddingCentroidsLivePG(t *testing.T) {
	svc, createUser := openVectorTestService(t)
	ctx := context.Background()

	alice := createUser("alice-cent")
	bob := createUser("bob-cent")

	inbox, err := svc.Queries.CreateSpace(ctx, db.CreateSpaceParams{
		OwnerID:    alice,
		ShortID:    "inb001",
		Name:       "Inbox",
		Icon:       "inbox",
		IsInbox:    true,
		Visibility: "private",
	})
	if err != nil {
		t.Fatalf("create inbox: %v", err)
	}
	design, err := svc.CreateSpace(ctx, CreateSpaceInput{UserID: alice, Name: "Design", Icon: "layout", Visibility: "private"})
	if err != nil {
		t.Fatalf("create design space: %v", err)
	}
	small, err := svc.CreateSpace(ctx, CreateSpaceInput{UserID: alice, Name: "Small", Icon: "code", Visibility: "private"})
	if err != nil {
		t.Fatalf("create small space: %v", err)
	}
	bobSpace, err := svc.CreateSpace(ctx, CreateSpaceInput{UserID: bob, Name: "Bob Space", Icon: "lock", Visibility: "private"})
	if err != nil {
		t.Fatalf("create bob space: %v", err)
	}

	// Design has 3 embedded items (qualifies), plus 1 wrong-model item (ignored).
	insertVectorTestItem(t, svc, alice, design.ID, "D1", "image", []string{}, makeNormalizedTestVec(0, 1, 0), "gemini-embedding-2")
	insertVectorTestItem(t, svc, alice, design.ID, "D2", "image", []string{}, makeNormalizedTestVec(0, 1, 0.1), "gemini-embedding-2")
	insertVectorTestItem(t, svc, alice, design.ID, "D3", "image", []string{}, makeNormalizedTestVec(0, 1, 0.2), "gemini-embedding-2")
	insertVectorTestItem(t, svc, alice, design.ID, "D-old", "image", []string{}, makeNormalizedTestVec(10, 11, 0), "old-model")

	// Small has only 2 items (< 3 threshold, excluded).
	insertVectorTestItem(t, svc, alice, small.ID, "S1", "web", []string{}, makeNormalizedTestVec(5, 6, 0), "gemini-embedding-2")
	insertVectorTestItem(t, svc, alice, small.ID, "S2", "web", []string{}, makeNormalizedTestVec(5, 6, 0.1), "gemini-embedding-2")

	// Inbox has 3 items (excluded because is_inbox = TRUE).
	for i := 0; i < 3; i++ {
		insertVectorTestItem(t, svc, alice, inbox.ID, "I", "web", []string{}, makeNormalizedTestVec(2, 3, float32(i)*0.1), "gemini-embedding-2")
	}
	// Bob's space has 3 items (excluded because Alice has no write access).
	for i := 0; i < 3; i++ {
		insertVectorTestItem(t, svc, bob, bobSpace.ID, "B", "web", []string{}, makeNormalizedTestVec(4, 5, float32(i)*0.1), "gemini-embedding-2")
	}

	rows, err := svc.Queries.ComputeSpaceEmbeddingCentroids(ctx, db.ComputeSpaceEmbeddingCentroidsParams{
		UserID:         alice,
		EmbeddingModel: "gemini-embedding-2",
	})
	if err != nil {
		t.Fatalf("ComputeSpaceEmbeddingCentroids: %v", err)
	}
	if len(rows) != 1 || rows[0].SpaceID != design.ID || rows[0].ItemCount != 3 {
		t.Fatalf("expected only Design centroid with count=3, got %+v", rows)
	}
	if len(rows[0].Centroid.Slice()) != 768 {
		t.Fatalf("centroid dim = %d, want 768", len(rows[0].Centroid.Slice()))
	}
}
