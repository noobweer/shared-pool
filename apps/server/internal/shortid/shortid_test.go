package shortid

import (
	"strings"
	"testing"
)

func TestNewLengthAndAlphabet(t *testing.T) {
	const wantAlphabet = "23456789abcdefghjkmnpqrstuvwxyz"
	const forbidden = "01ilo"

	if got := New(0); len(got) != 6 {
		t.Fatalf("len(New(0)) = %d, want default 6", len(got))
	}
	if got := New(-5); len(got) != 6 {
		t.Fatalf("len(New(-5)) = %d, want default 6", len(got))
	}

	for range 500 {
		id := New(12)
		if len(id) != 12 {
			t.Fatalf("len(New(12)) = %d, want 12", len(id))
		}
		for i := range len(id) {
			ch := id[i]
			if !strings.ContainsRune(wantAlphabet, rune(ch)) {
				t.Fatalf("unexpected char %q in %q (not in %q)", ch, id, wantAlphabet)
			}
			if strings.ContainsRune(forbidden, rune(ch)) {
				t.Fatalf("forbidden ambiguous char %q appeared in %q", ch, id)
			}
		}
	}
}
