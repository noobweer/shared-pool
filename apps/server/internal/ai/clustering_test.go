package ai

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pgvector/pgvector-go"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

func testUnitVec(axis int, secondary int, weight float32) *pgvector.Vector {
	vals := make([]float32, EmbeddingDim)
	vals[axis%EmbeddingDim] = 1
	if weight != 0 {
		vals[secondary%EmbeddingDim] = weight
	}
	var sum float64
	for _, v := range vals {
		sum += float64(v * v)
	}
	norm := float32(math.Sqrt(sum))
	for i := range vals {
		vals[i] /= norm
	}
	v := pgvector.NewVector(vals)
	return &v
}

func TestCosineSimilarityAndRankCandidateSpaces(t *testing.T) {
	a := testUnitVec(0, 1, 0).Slice()
	b := testUnitVec(0, 1, 0).Slice()
	c := testUnitVec(1, 2, 0).Slice()

	if sim := CosineSimilarity(a, b); math.Abs(sim-1.0) > 1e-5 {
		t.Fatalf("identical cosine = %f, want 1.0", sim)
	}
	if sim := CosineSimilarity(a, c); math.Abs(sim) > 1e-5 {
		t.Fatalf("orthogonal cosine = %f, want 0.0", sim)
	}
	if sim := CosineSimilarity(a, []float32{1, 2}); sim != 0 {
		t.Fatalf("mismatched length cosine = %f, want 0", sim)
	}
	if sim := CosineSimilarity(make([]float32, EmbeddingDim), a); sim != 0 {
		t.Fatalf("zero vector cosine = %f, want 0", sim)
	}

	sp1, sp2, sp3 := uuid.New(), uuid.New(), uuid.New()
	ranked := RankCandidateSpaces(a, []SpaceCentroid{
		{SpaceID: sp2, SpaceName: "Design", Centroid: testUnitVec(0, 1, 0.3).Slice()},
		{SpaceID: sp1, SpaceName: "UI", Centroid: a},
		{SpaceID: sp3, SpaceName: "Code", Centroid: c},
	}, 2)
	if len(ranked) != 2 {
		t.Fatalf("len(ranked) = %d, want 2", len(ranked))
	}
	if ranked[0].SpaceID != sp1 || ranked[1].SpaceID != sp2 {
		t.Fatalf("unexpected ranking: %+v", ranked)
	}
}

func TestClusterByCosineDeterministic(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	mk := func(idx int, axis int, w float32, tag string) db.Item {
		return db.Item{
			ID:              uuid.New(),
			Title:           tag,
			Kind:            "image",
			Tags:            []string{tag},
			Embedding:       testUnitVec(axis, axis+1, w),
			EmbeddingStatus: "done",
			EmbeddingModel:  "gemini-embedding-2",
			CreatedAt:       t0.Add(time.Duration(idx) * time.Minute),
		}
	}

	items := []db.Item{
		mk(0, 0, 0.0, "ui"),
		mk(1, 0, 0.05, "ui"),
		mk(2, 0, 0.1, "ui"),
		mk(3, 10, 0.0, "type"),
		mk(4, 10, 0.05, "type"),
		mk(5, 10, 0.1, "type"),
		mk(6, 20, 0.0, "motion"),
		mk(7, 20, 0.05, "motion"),
		mk(8, 20, 0.1, "motion"),
		{
			ID:              uuid.New(),
			Title:           "unembedded",
			Kind:            "web",
			EmbeddingStatus: "pending",
			CreatedAt:       t0.Add(9 * time.Minute),
		},
	}

	clusters, unemb := ClusterByCosine(items, "gemini-embedding-2", 0.72, 5)
	if len(clusters) != 3 {
		t.Fatalf("got %d clusters, want 3", len(clusters))
	}
	if len(unemb) != 1 || unemb[0].Title != "unembedded" {
		t.Fatalf("unexpected unembedded slice: %+v", unemb)
	}

	// Shuffled input order must yield identical cluster sizes because of CreatedAt/ID sorting.
	reversed := make([]db.Item, len(items))
	for i := range items {
		reversed[i] = items[len(items)-1-i]
	}
	clusters2, _ := ClusterByCosine(reversed, "gemini-embedding-2", 0.72, 5)
	if len(clusters2) != len(clusters) {
		t.Fatalf("shuffled cluster count mismatch: %d vs %d", len(clusters2), len(clusters))
	}
	for i := range clusters {
		if len(clusters2[i]) != len(clusters[i]) {
			t.Fatalf("cluster %d size mismatch: %d vs %d", i, len(clusters2[i]), len(clusters[i]))
		}
	}
}

func TestSuggestInboxTriageWithCentroidsAndAutoOrganize(t *testing.T) {
	svc := NewService("", "gemini-flash-lite-latest", "gemini-embedding-2", nil, nil)
	ctx := context.Background()

	spDesign := db.ListWritableSpacesForUserRow{ID: uuid.New(), Name: "Visual Lab", IsInbox: false}
	spCode := db.ListWritableSpacesForUserRow{ID: uuid.New(), Name: "Engineering", IsInbox: false}
	inboxItem := db.Item{
		ID:              uuid.New(),
		Title:           "Minimal Card Layout",
		Kind:            "web",
		Embedding:       testUnitVec(0, 1, 0),
		EmbeddingStatus: "done",
		EmbeddingModel:  "gemini-embedding-2",
	}

	suggestions, mode, err := svc.SuggestInboxTriageWithCentroids(
		ctx,
		[]db.Item{inboxItem},
		[]db.ListWritableSpacesForUserRow{spDesign, spCode},
		[]SpaceCentroid{
			{SpaceID: spDesign.ID, SpaceName: spDesign.Name, ItemCount: 4, Centroid: testUnitVec(0, 1, 0.1).Slice()},
			{SpaceID: spCode.ID, SpaceName: spCode.Name, ItemCount: 4, Centroid: testUnitVec(5, 6, 0).Slice()},
		},
	)
	if err != nil {
		t.Fatalf("SuggestInboxTriageWithCentroids: %v", err)
	}
	if mode != "centroid" || len(suggestions) != 1 || suggestions[0].TargetSpaceID != spDesign.ID {
		t.Fatalf("unexpected centroid triage: mode=%s suggestions=%+v", mode, suggestions)
	}

	// BuildAutoOrganizePlan switches to embeddings mode when >= 10 items and >= 70% embedded.
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	items := make([]db.Item, 0, 10)
	for i := 0; i < 5; i++ {
		items = append(items, db.Item{
			ID: uuid.New(), Title: "Card", Kind: "image", Tags: []string{"ui"},
			Embedding: testUnitVec(0, 1, float32(i)*0.02), EmbeddingStatus: "done", EmbeddingModel: "gemini-embedding-2",
			CreatedAt: t0.Add(time.Duration(i) * time.Minute),
		})
	}
	for i := 0; i < 5; i++ {
		items = append(items, db.Item{
			ID: uuid.New(), Title: "Type", Kind: "image", Tags: []string{"typography"},
			Embedding: testUnitVec(20, 21, float32(i)*0.02), EmbeddingStatus: "done", EmbeddingModel: "gemini-embedding-2",
			CreatedAt: t0.Add(time.Duration(i+5) * time.Minute),
		})
	}
	plan, err := svc.BuildAutoOrganizePlan(ctx, items, nil, false)
	if err != nil {
		t.Fatalf("BuildAutoOrganizePlan: %v", err)
	}
	if plan.Mode != "embeddings" || len(plan.Sections) != 2 || len(plan.Placements) != 10 {
		t.Fatalf("unexpected auto-organize plan: mode=%s sections=%d placements=%d", plan.Mode, len(plan.Sections), len(plan.Placements))
	}

	// Empty embeddingModel must NOT wildcard-match items into clustering.
	noModelSvc := NewService("", "gemini-flash-lite-latest", "", nil, nil)
	noModelPlan, err := noModelSvc.BuildAutoOrganizePlan(ctx, items, nil, false)
	if err != nil || noModelPlan.Mode != "heuristic" {
		t.Fatalf("expected heuristic fallback when embeddingModel is empty, got mode=%s err=%v", noModelPlan.Mode, err)
	}
}

func TestIsTransientEmbedError(t *testing.T) {
	if isTransientEmbedError(nil) {
		t.Fatal("nil error must not be transient")
	}
	for _, msg := range []string{"HTTP 429 RESOURCE_EXHAUSTED", "503 Service Unavailable", "401 API key invalid", "dial tcp: connection reset"} {
		if !isTransientEmbedError(errString(msg)) {
			t.Errorf("expected transient for %q", msg)
		}
	}
	if isTransientEmbedError(errString("invalid image payload")) {
		t.Error("expected non-transient for payload error")
	}
}

type errString string

func (e errString) Error() string { return string(e) }
