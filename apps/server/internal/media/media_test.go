package media

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
)

func TestSafeAbsPathBlocksTraversal(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	valid, err := store.SafeAbsPath("2026/12/abc_full.webp")
	if err != nil || valid == "" {
		t.Fatalf("expected valid path, got err=%v", err)
	}

	badPaths := []string{
		"",
		".",
		"../secret.txt",
		"2026/../../etc/passwd",
		"bad\x00name.webp",
	}
	for _, p := range badPaths {
		if _, err := store.SafeAbsPath(p); err == nil {
			t.Errorf("SafeAbsPath(%q) should have failed", p)
		}
	}
}

func TestSaveImageAndDelete(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	img := image.NewNRGBA(image.Rect(0, 0, 120, 80))
	for y := range 80 {
		for x := range 120 {
			img.Set(x, y, color.NRGBA{R: 40, G: 120, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}

	stored, err := store.SaveImage("test01", &buf)
	if err != nil {
		t.Fatalf("SaveImage: %v", err)
	}
	if stored.Width != 120 || stored.Height != 80 {
		t.Fatalf("unexpected dims %dx%d", stored.Width, stored.Height)
	}

	fullAbs, err := store.SafeAbsPath(stored.MediaPath)
	if err != nil {
		t.Fatalf("SafeAbsPath full: %v", err)
	}
	if _, err := os.Stat(fullAbs); err != nil {
		t.Fatalf("stored full file missing: %v", err)
	}

	store.Delete(stored.MediaPath, stored.ThumbPath)
	if _, err := os.Stat(fullAbs); !os.IsNotExist(err) {
		t.Fatalf("expected file to be deleted")
	}
}
