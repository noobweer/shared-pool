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

func TestEXIFOrientationParseAndRotate(t *testing.T) {
	// Minimal JPEG with APP1 Exif TIFF (little-endian) setting Orientation = 6 (90 CW).
	tiff := []byte{
		'I', 'I', 0x2A, 0x00, 0x08, 0x00, 0x00, 0x00,
		0x01, 0x00, // 1 entry
		0x12, 0x01, // tag 0x0112 (Orientation)
		0x03, 0x00, // type SHORT
		0x01, 0x00, 0x00, 0x00, // count 1
		0x06, 0x00, 0x00, 0x00, // value 6
		0x00, 0x00, 0x00, 0x00, // next IFD
	}
	segLen := 2 + 6 + len(tiff)
	raw := []byte{0xFF, 0xD8, 0xFF, 0xE1, byte(segLen >> 8), byte(segLen)}
	raw = append(raw, []byte("Exif\x00\x00")...)
	raw = append(raw, tiff...)
	raw = append(raw, 0xFF, 0xD9)

	if got := parseJPEGOrientation(raw); got != 6 {
		t.Fatalf("parseJPEGOrientation = %d, want 6", got)
	}
	src := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	rotated := applyOrientation(src, 6)
	if rotated.Bounds().Dx() != 20 || rotated.Bounds().Dy() != 40 {
		t.Fatalf("expected swapped dims 20x40, got %dx%d", rotated.Bounds().Dx(), rotated.Bounds().Dy())
	}
}
