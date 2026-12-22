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

	// Force: true with nil Body must return ErrInvalidInput (never panic).
	if _, err := svc.IngestImage(ctx, IngestImageInput{
		UserID:  alice,
		SpaceID: aliceSpace.ID,
		Domain:  "upload",
		Force:   true,
		Body:    nil,
	}); err == nil {
		t.Fatal("expected error for Force:true with nil Body")
	}

	// Near-duplicate thresholds: cosine similarity ~0.95 triggers for image (0.94) but not web (0.96).
	w := float32(math.Sqrt(1/(0.95*0.95) - 1)) // 1/sqrt(1+w^2) == 0.95
	srcImg := insertVectorTestItem(t, svc, alice, aliceSpace.ID, "Src Img", "image", []string{}, makeNormalizedTestVec(0, 1, 0), "gemini-embedding-2")
	ownNear := insertVectorTestItem(t, svc, alice, aliceSpace.ID, "Sim 0.95", "image", []string{}, makeNormalizedTestVec(0, 1, w), "gemini-embedding-2")

	// Share Alice's space with Bob and add an identical-vector collaborator item:
	// it must NOT be flagged IsNearDuplicate for Alice, and must NOT crowd out Alice's own match.
	if _, err := svc.Pool.Exec(ctx, "INSERT INTO space_members (space_id, user_id, role) VALUES ($1, $2, 'editor')", aliceSpace.ID, bob); err != nil {
		t.Fatalf("add bob as editor: %v", err)
	}
	bobCollab := insertVectorTestItem(t, svc, bob, aliceSpace.ID, "Bob Collab Exact", "image", []string{}, makeNormalizedTestVec(0, 1, 0), "gemini-embedding-2")

	simAll, err := svc.FindSimilarItems(ctx, alice, srcImg, 10, 0.35)
	if err != nil {
		t.Fatalf("FindSimilarItems with collaborator: %v", err)
	}
	var sawBob, sawOwn bool
	for _, sm := range simAll {
		if sm.Item.ID == bobCollab {
			sawBob = true
			if sm.IsNearDuplicate {
				t.Fatal("collaborator item must NOT have IsNearDuplicate=true")
			}
		}
		if sm.Item.ID == ownNear {
			sawOwn = true
			if !sm.IsNearDuplicate {
				t.Fatal("own near-duplicate item must have IsNearDuplicate=true")
			}
		}
	}
	if !sawBob || !sawOwn {
		t.Fatalf("expected both bobCollab (%v) and ownNear (%v) in similar results", sawBob, sawOwn)
	}

	imgDups, err := svc.FindNearDuplicates(ctx, alice, srcImg, "image", 1)
	if err != nil || len(imgDups) != 1 || imgDups[0].Item.ID != ownNear {
		t.Fatalf("expected Alice's ownNear %s even with closer collaborator item, got %+v err=%v", ownNear, imgDups, err)
	}
	webDups, err := svc.FindNearDuplicates(ctx, alice, srcImg, "web", 5)
	if err != nil || len(webDups) != 0 {
		t.Fatalf("expected 0 near-duplicates for web at 0.95, got %d err=%v", len(webDups), err)
	}
}
