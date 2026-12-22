package ai

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

func TestQueryVecCacheLRU(t *testing.T) {
	c := newQueryVecCache(2)
	c.set("a", []float32{1, 2})
	c.set("b", []float32{3, 4})
	if v, ok := c.get("a"); !ok || v[0] != 1 {
		t.Fatalf("expected cache hit for 'a', got %v %v", v, ok)
	}
	// Mutating returned slice must not corrupt cache.
	v, _ := c.get("a")
	v[0] = 999
	if v2, _ := c.get("a"); v2[0] != 1 {
		t.Fatalf("cache mutated externally: %v", v2)
	}
	// Adding 'c' evicts LRU ('b'), keeping 'a' and 'c'.
	c.set("c", []float32{5, 6})
	if _, ok := c.get("b"); ok {
		t.Fatal("expected 'b' to be evicted")
	}
	if _, ok := c.get("a"); !ok {
		t.Fatal("expected 'a' to stay cached")
	}
	if _, ok := c.get("c"); !ok {
		t.Fatal("expected 'c' to stay cached")
	}
}

func TestEmbedConfigAndValidation(t *testing.T) {
	cfg := embedConfig()
	if cfg.OutputDimensionality == nil || *cfg.OutputDimensionality != EmbeddingDim {
		t.Fatalf("OutputDimensionality = %v, want %d", cfg.OutputDimensionality, EmbeddingDim)
	}
	if cfg.TaskType != "" {
		t.Fatalf("TaskType must be empty for gemini-embedding-2, got %q", cfg.TaskType)
	}

	okVec := make([]float32, EmbeddingDim)
	okVec[0] = 0.5
	if err := validateEmbeddingVector(okVec); err != nil {
		t.Fatalf("valid 768-dim vector rejected: %v", err)
	}
	if err := validateEmbeddingVector([]float32{1, 2}); err == nil {
		t.Fatal("expected wrong dim vector to fail")
	}
}

func TestBuildItemEmbeddingTextHasNoTaskPrefix(t *testing.T) {
	txt := buildItemEmbeddingText(db.Item{
		ID:         uuid.New(),
		Kind:       "pinterest",
		Domain:     "pinterest.com",
		Title:      "Dark Bento Grid",
		Tags:       []string{"dark-ui", "grid"},
		AiSummary:  "Minimalist bento grid layout",
		UserNote:   "классная сетка",
		UserNoteEn: "great grid layout",
	})
	if strings.Contains(txt, "task:") {
		t.Fatalf("multimodal item text must NOT contain task instruction: %q", txt)
	}
	if !strings.Contains(txt, "great grid layout") || strings.Contains(txt, "классная сетка") {
		t.Fatalf("expected UserNoteEn to be preferred over raw UserNote: %q", txt)
	}
}
