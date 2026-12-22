package textutil

import "testing"

func TestTruncateRunes(t *testing.T) {
	if got := TruncateRunes("  hello  ", 10); got != "hello" {
		t.Fatalf("got %q, want %q", got, "hello")
	}
	if got := TruncateRunes("  Привет мир  ", 6); got != "Привет" {
		t.Fatalf("cyrillic got %q, want %q", got, "Привет")
	}
	if got := TruncateRunes("ab cd", 3); got != "ab" {
		t.Fatalf("trailing space trim got %q, want %q", got, "ab")
	}
	if got := TruncateRunes("abc", 0); got != "" {
		t.Fatalf("maxLen=0 got %q, want empty", got)
	}
}

func TestTruncateEllipsis(t *testing.T) {
	if got := TruncateEllipsis("hello", 5); got != "hello" {
		t.Fatalf("exact boundary got %q, want %q", got, "hello")
	}
	if got := TruncateEllipsis("Привет мир", 6); got != "Привет…" {
		t.Fatalf("cyrillic ellipsis got %q, want %q", got, "Привет…")
	}
	if got := TruncateEllipsis("🔥🚀✨💡", 2); got != "🔥🚀…" {
		t.Fatalf("emoji ellipsis got %q, want %q", got, "🔥🚀…")
	}
}
