package pool

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/shared-pool/server/internal/media"
)

func makeSolidTestPNG(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	if err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	}); err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return n
}

func TestNearDuplicateThreshold(t *testing.T) {
	if got := NearDuplicateThreshold("image"); got != 0.94 {
		t.Fatalf("image threshold = %v, want 0.94", got)
	}
	if got := NearDuplicateThreshold("web"); got != 0.96 {
		t.Fatalf("web threshold = %v, want 0.96", got)
	}
}

func TestExactMediaSHA256AndNearDuplicatesLivePG(t *testing.T) {
	svc, createUser := openVectorTestService(t)
	ctx := context.Background()

	store, err := media.NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("new media store: %v", err)
	}
	svc.Media = store

	alice := createUser("alice-dup")
	bob := createUser("bob-dup")
	aliceSpace, err := svc.CreateSpace(ctx, CreateSpaceInput{UserID: alice, Name: "Alice Dup", Icon: "image", Visibility: "private"})
	if err != nil {
		t.Fatalf("create alice space: %v", err)
	}
	bobSpace, err := svc.CreateSpace(ctx, CreateSpaceInput{UserID: bob, Name: "Bob Dup", Icon: "image", Visibility: "private"})
	if err != nil {
		t.Fatalf("create bob space: %v", err)
	}

	rawPNG := makeSolidTestPNG(t, color.RGBA{R: 120, G: 80, B: 200, A: 255})
	first, err := svc.IngestImage(ctx, IngestImageInput{
		UserID:       alice,
		SpaceID:      aliceSpace.ID,
		SpaceName:    aliceSpace.Name,
		SpaceShortID: aliceSpace.ShortID,
		Domain:       "upload",
		Body:         bytes.NewReader(rawPNG),
	})
	if err != nil {
		t.Fatalf("first IngestImage: %v", err)
	}
	if first.Duplicate {
		t.Fatalf("first upload should not be duplicate")
	}
	filesAfterFirst := countFiles(t, store.RootDir)
	if filesAfterFirst == 0 {
		t.Fatalf("expected stored media files after first upload")
	}
	if first.Item.MediaSha256 != media.HashBytes(rawPNG) {
		t.Fatalf("media_sha256 mismatch: got %q", first.Item.MediaSha256)
	}

	// Second upload of identical bytes must return Duplicate: true without saving extra files.
	dup, err := svc.IngestImage(ctx, IngestImageInput{
		UserID:       alice,
		SpaceID:      aliceSpace.ID,
		SpaceName:    aliceSpace.Name,
		SpaceShortID: aliceSpace.ShortID,
		Domain:       "upload",
		Body:         bytes.NewReader(rawPNG),
	})
	if err != nil {
		t.Fatalf("dup IngestImage: %v", err)
	}
	if !dup.Duplicate || dup.Item.ID != first.Item.ID {
		t.Fatalf("expected Duplicate=true pointing to %s, got dup=%v id=%s", first.Item.ID, dup.Duplicate, dup.Item.ID)
	}
	if got := countFiles(t, store.RootDir); got != filesAfterFirst {
		t.Fatalf("expected no new files on duplicate upload: got %d, want %d", got, filesAfterFirst)
	}

	// Force: true bypasses exact dedup.
	forced, err := svc.IngestImage(ctx, IngestImageInput{
		UserID:       alice,
		SpaceID:      aliceSpace.ID,
		SpaceName:    aliceSpace.Name,
		SpaceShortID: aliceSpace.ShortID,
		Domain:       "upload",
		Force:        true,
		Body:         bytes.NewReader(rawPNG),
	})
	if err != nil || forced.Duplicate || forced.Item.ID == first.Item.ID {
		t.Fatalf("expected forced upload to create a new item, dup=%v err=%v", forced.Duplicate, err)
	}

	// Cross-user upload of identical bytes must NOT collide with Alice's item.
	bobRes, err := svc.IngestImage(ctx, IngestImageInput{
		UserID:       bob,
		SpaceID:      bobSpace.ID,
		SpaceName:    bobSpace.Name,
		SpaceShortID: bobSpace.ShortID,
		Domain:       "upload",
		Body:         bytes.NewReader(rawPNG),
	})
	if err != nil || bobRes.Duplicate {
		t.Fatalf("expected Bob's identical upload not to be flagged duplicate, dup=%v err=%v", bobRes.Duplicate, err)
	}

	// Near-duplicate thresholds: cosine similarity ~0.95 triggers for image (0.94) but not web (0.96).
	w := float32(math.Sqrt(1/(0.95*0.95) - 1)) // 1/sqrt(1+w^2) == 0.95
	srcImg := insertVectorTestItem(t, svc, alice, aliceSpace.ID, "Src Img", "image", []string{}, makeNormalizedTestVec(0, 1, 0), "gemini-embedding-2")
	_ = insertVectorTestItem(t, svc, alice, aliceSpace.ID, "Sim 0.95", "image", []string{}, makeNormalizedTestVec(0, 1, w), "gemini-embedding-2")

	imgDups, err := svc.FindNearDuplicates(ctx, alice, srcImg, "image", 5)
	if err != nil || len(imgDups) != 1 {
		t.Fatalf("expected 1 near-duplicate for image at 0.95, got %d err=%v", len(imgDups), err)
	}
	webDups, err := svc.FindNearDuplicates(ctx, alice, srcImg, "web", 5)
	if err != nil || len(webDups) != 0 {
		t.Fatalf("expected 0 near-duplicates for web at 0.95, got %d err=%v", len(webDups), err)
	}
}
