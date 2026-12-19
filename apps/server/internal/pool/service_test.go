package pool

import (
	"slices"
	"testing"
)

func TestNormalizeTags(t *testing.T) {
	got := NormalizeTags([]string{" #UI ", "ui", "#Design-System", "", "  ", "design-system", "Typography"})
	want := []string{"ui", "design-system", "typography"}
	if !slices.Equal(got, want) {
		t.Fatalf("NormalizeTags = %v, want %v", got, want)
	}
}
