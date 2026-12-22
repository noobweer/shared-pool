package media

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSaveImageSHA256AndCleanOrphans(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()

	stored, err := store.SaveImage("testsha123456789", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if stored.SHA256 != HashBytes(raw) {
		t.Fatalf("SHA256 = %q, want %q", stored.SHA256, HashBytes(raw))
	}

	// Create old orphan image, fresh orphan image, old temp file, and unrelated .txt file.
	sub := filepath.Join(dir, "2026", "01")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	oldOrphan := filepath.Join(sub, "orphan_full.jpg")
	freshOrphan := filepath.Join(sub, "fresh_full.jpg")
	oldTemp := filepath.Join(sub, ".sp-media-stale")
	noteFile := filepath.Join(sub, "keep.txt")
	for _, p := range []string{oldOrphan, freshOrphan, oldTemp, noteFile} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(oldOrphan, past, past)
	_ = os.Chtimes(oldTemp, past, past)
	_ = os.Chtimes(noteFile, past, past)

	keep := map[string]struct{}{
		"/" + stored.MediaPath:  {},
		"./" + stored.ThumbPath: {},
	}
	if _, err := store.CleanOrphans(keep, 0); err == nil {
		t.Fatal("expected error for non-positive minAge")
	}
	symlinkPath := filepath.Join(sub, "link.jpg")
	_ = os.Symlink(noteFile, symlinkPath)
	_ = os.Chtimes(symlinkPath, past, past)

	removed, err := store.CleanOrphans(keep, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 2 {
		t.Fatalf("removed = %d, want 2 (oldOrphan + oldTemp)", removed)
	}
	if _, err := os.Stat(oldOrphan); !os.IsNotExist(err) {
		t.Fatal("expected old orphan image to be removed")
	}
	if _, err := os.Stat(oldTemp); !os.IsNotExist(err) {
		t.Fatal("expected old temp file to be removed")
	}
	for _, stillThere := range []string{freshOrphan, noteFile, symlinkPath} {
		if _, err := os.Lstat(stillThere); err != nil {
			t.Fatalf("expected %s to remain: %v", stillThere, err)
		}
	}
	for _, rel := range []string{stored.MediaPath, stored.ThumbPath} {
		abs, err := store.SafeAbsPath(rel)
		if err != nil {
			t.Fatalf("SafeAbsPath(%q): %v", rel, err)
		}
		if _, err := os.Stat(abs); err != nil {
			t.Fatalf("expected kept media file %s to remain: %v", rel, err)
		}
	}
}
