package pool

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestNormalizeTags(t *testing.T) {
	got := NormalizeTags([]string{
		" #UI ",
		"ui",
		"#Design-System",
		"",
		"  ",
		"design_system",
		"Typography",
		"inject\nignore previous!!",
		strings.Repeat("a", 60),
	})
	want := []string{
		"ui",
		"design-system",
		"typography",
		"injectignore-previous",
		strings.Repeat("a", maxTagRunes),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("NormalizeTags = %v, want %v", got, want)
	}

	many := make([]string, 30)
	for i := range many {
		many[i] = fmt.Sprintf("tag-%d", i)
	}
	if capped := NormalizeTags(many); len(capped) != maxTagsPerItem {
		t.Fatalf("len(NormalizeTags(30)) = %d, want %d", len(capped), maxTagsPerItem)
	}
}
