package ai

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/HugoSmits86/nativewebp"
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

func TestPrepareEmbedImageBytesWebPToPNG(t *testing.T) {
	// JPEG passes through untouched.
	rawJPG := []byte{0xff, 0xd8, 0xff}
	out, mime, ok := prepareEmbedImageBytes(rawJPG, "image/jpeg")
	if !ok || mime != "image/jpeg" || !bytes.Equal(out, rawJPG) {
		t.Fatalf("jpeg passthrough failed: ok=%v mime=%q", ok, mime)
	}

	// WebP is decoded and re-encoded to valid PNG bytes for Gemini Developer API compatibility.
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	var webpBuf bytes.Buffer
	if err := nativewebp.Encode(&webpBuf, img, nil); err != nil {
		t.Fatalf("encode webp: %v", err)
	}
	pngBytes, pngMIME, ok := prepareEmbedImageBytes(webpBuf.Bytes(), "image/webp")
	if !ok || pngMIME != "image/png" {
		t.Fatalf("webp conversion failed: ok=%v mime=%q", ok, pngMIME)
	}
	if _, err := png.Decode(bytes.NewReader(pngBytes)); err != nil {
		t.Fatalf("converted bytes are not valid png: %v", err)
	}

	// Corrupt WebP gracefully skips image part instead of crashing.
	if _, _, ok := prepareEmbedImageBytes([]byte("not-a-webp"), "image/webp"); ok {
		t.Fatal("expected corrupt webp to return ok=false")
	}
}
