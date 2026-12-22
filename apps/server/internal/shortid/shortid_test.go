package shortid

import (
	"testing"
)

func TestNewLengthAndAlphabet(t *testing.T) {
	const allowed = "0123456789abcdefghijklmnopqrstuvwxyz"
	isAllowed := func(b byte) bool {
		for i := range len(allowed) {
			if allowed[i] == b {
				return true
			}
		}
		return false
	}

	id := New(10)
	if len(id) != 10 {
		t.Fatalf("len(New(10)) = %d, want 10", len(id))
	}
	for i := range len(id) {
		if !isAllowed(id[i]) {
			t.Fatalf("unexpected char %q in %q", id[i], id)
		}
	}

	seen := make(map[string]struct{}, 32)
	for range 32 {
		v := New(12)
		if _, dup := seen[v]; dup {
			t.Fatalf("unexpected collision for shortid %q", v)
		}
		seen[v] = struct{}{}
	}
}
