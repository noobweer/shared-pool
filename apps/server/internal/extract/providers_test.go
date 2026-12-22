package extract

import (
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestParseYouTubeVideoIDAndXStatus(t *testing.T) {
	ytCases := map[string]string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ": "dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ":                "dQw4w9WgXcQ",
		"https://www.youtube.com/shorts/dQw4w9WgXcQ":  "dQw4w9WgXcQ",
		"https://www.youtube.com/embed/dQw4w9WgXcQ":   "dQw4w9WgXcQ",
		"https://www.youtube.com/watch?v=too-short":   "",
	}
	for raw, want := range ytCases {
		if got := parseYouTubeVideoID(raw); got != want {
			t.Fatalf("parseYouTubeVideoID(%q) = %q, want %q", raw, got, want)
		}
	}

	h, id, ok := parseXStatus("https://x.com/alice/status/1234567890")
	if !ok || h != "alice" || id != "1234567890" {
		t.Fatalf("parseXStatus valid got (%q, %q, %v)", h, id, ok)
	}
	if _, _, ok := parseXStatus("https://x.com/alice/status/notanumber"); ok {
		t.Fatal("expected non-numeric status ID to fail")
	}
	if _, _, ok := parseXStatus("https://evil.example/alice/status/1234567890"); ok {
		t.Fatal("expected spoofed non-X host to fail parseXStatus")
	}
	if _, canon, _, err := CanonicalizeURL("example.com/page?next=https://other.example/x"); err != nil || !strings.Contains(canon, "example.com/page") {
		t.Fatalf("expected schemeless URL with :// in query to canonicalize cleanly, got canon=%q err=%v", canon, err)
	}
}

func TestIsPinterestDomainAndSafeImageReferer(t *testing.T) {
	if !isPinterestDomain("pinterest.com") || !isPinterestDomain("www.pinterest.co.uk") {
		t.Fatal("expected pinterest domains to match")
	}
	if isPinterestDomain("notpinterest.com") || isPinterestDomain("pinterest.evil.com") {
		t.Fatal("expected spoofed pinterest domains to be rejected")
	}

	imgURL, _ := url.Parse("https://cdn.example.com/assets/photo.jpg")
	if got := safeImageReferer(imgURL, "https://user:pass@cdn.example.com/page/123?secret=1#frag"); got != "https://cdn.example.com/page/123" {
		t.Fatalf("safeImageReferer same-host got %q, want userinfo/query/fragment stripped URL", got)
	}
	if got := safeImageReferer(imgURL, "https://other.example.com/page"); got != "" {
		t.Fatalf("safeImageReferer should reject cross-host referer, got %q", got)
	}
	if got := safeImageReferer(imgURL, "javascript:alert(1)"); got != "" {
		t.Fatalf("safeImageReferer should reject non-http referer, got %q", got)
	}
}

func TestParseHTMLMetadataStopsAtBody(t *testing.T) {
	markup := `<html><head><title>Head Title</title><meta property="og:image" content="https://cdn.example/og.jpg"></head><body><title>Injected Body Title</title><meta property="og:title" content="Body OG"></body></html>`
	doc, err := html.Parse(strings.NewReader(markup))
	if err != nil {
		t.Fatal(err)
	}
	meta := parseHTMLMetadata(doc)
	if meta.pageTitle != "Head Title" {
		t.Fatalf("meta.pageTitle = %q, want %q", meta.pageTitle, "Head Title")
	}
	if meta.ogImage != "https://cdn.example/og.jpg" {
		t.Fatalf("meta.ogImage = %q", meta.ogImage)
	}
	if meta.ogTitle != "" {
		t.Fatalf("meta.ogTitle should be empty when tag is inside body, got %q", meta.ogTitle)
	}
}
