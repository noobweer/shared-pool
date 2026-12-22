package ai

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

func TestTriageHeuristicWholeWordSpaceMatch(t *testing.T) {
	generalID := uuid.New()
	mobileID := uuid.New()
	targets := []db.ListWritableSpacesForUserRow{
		{ID: generalID, Name: "Happy Thoughts"},
		{ID: mobileID, Name: "Mobile App"},
	}
	items := []db.Item{
		{
			ID:     uuid.New(),
			Title:  "iOS onboarding screen",
			Kind:   "image",
			Domain: "upload",
			Tags:   []string{"ios", "mobile"},
		},
	}
	got := triageHeuristic(items, targets)
	if len(got) != 1 || got[0].TargetSpaceID != mobileID {
		t.Fatalf("expected 'Mobile App' (not substring match 'Happy Thoughts'), got %+v", got)
	}
}

func TestBuildEnrichPartsTextOnlyAndTruncation(t *testing.T) {
	svc := NewService("", "gemini-test", "", nil, nil)
	longTitle := strings.Repeat("T", 500)
	longNote := strings.Repeat("N", 1000)
	items := []db.Item{
		{
			ID:        uuid.New(),
			Kind:      "web",
			Title:     longTitle,
			UserNote:  longNote,
			ThumbPath: "2026/01/missing.webp",
		},
	}
	parts := svc.buildEnrichPartsWithOptions(items, []string{"ui"}, false)
	if len(parts) != 1 {
		t.Fatalf("text-only retry should return 1 part, got %d", len(parts))
	}
	if strings.Contains(parts[0].Text, strings.Repeat("T", 300)) {
		t.Fatal("expected long Title to be truncated in prompt")
	}
	if strings.Contains(parts[0].Text, strings.Repeat("N", 700)) {
		t.Fatal("expected long UserNote to be truncated in prompt")
	}
}
