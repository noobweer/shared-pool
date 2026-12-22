package extract

import (
	"net/netip"
	"testing"
)

func TestIsPublicAddrSSRF(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"10.0.0.1",
		"172.16.5.10",
		"192.168.1.1",
		"169.254.169.254", // cloud metadata
		"100.64.0.1",      // CGNAT
		"0.0.0.0",
		"::1",
		"fc00::1",
		"fe80::1",
		"::ffff:127.0.0.1",       // IPv4-mapped loopback
		"::ffff:169.254.169.254", // IPv4-mapped metadata
	}
	for _, raw := range blocked {
		addr := netip.MustParseAddr(raw)
		if isPublicAddr(addr) {
			t.Errorf("isPublicAddr(%s) = true, want false (SSRF bypass!)", raw)
		}
	}

	allowed := []string{
		"1.1.1.1",
		"8.8.8.8",
		"93.184.216.34",
		"2606:4700:4700::1111",
	}
	for _, raw := range allowed {
		addr := netip.MustParseAddr(raw)
		if !isPublicAddr(addr) {
			t.Errorf("isPublicAddr(%s) = false, want true", raw)
		}
	}
}

func TestCanonicalizeAndDetectKind(t *testing.T) {
	norm, canon, domain, err := CanonicalizeURL("https://www.youtube.com/watch?v=dQw4w9WgXcQ&utm_source=twitter&fbclid=xyz")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if domain != "youtube.com" || DetectKind(domain, norm) != "youtube" {
		t.Fatalf("domain=%q kind=%q", domain, DetectKind(domain, norm))
	}
	if canon != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" {
		t.Fatalf("canon = %q", canon)
	}

	for _, bad := range []string{
		"http://localhost:8080/api",
		"http://127.0.0.1/secret",
		"http://169.254.169.254/latest/meta-data/",
		"file:///etc/passwd",
		"javascript:alert(1)",
	} {
		if _, _, _, err := CanonicalizeURL(bad); err == nil {
			t.Errorf("CanonicalizeURL(%q) succeeded, expected error", bad)
		}
	}
}

func TestCanonicalizePreservesTSAndDetectsEdgeKinds(t *testing.T) {
	_, canon, _, err := CanonicalizeURL("https://example.com/search?s=golang&t=123&utm_source=x#section")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if canon != "https://example.com/search?s=golang&t=123" {
		t.Fatalf("expected s and t preserved and fragment stripped, got %q", canon)
	}

	if got := DetectKind("pinterest.evil.com", "https://pinterest.evil.com/pin/1"); got != "web" {
		t.Fatalf("expected pinterest.evil.com -> web, got %q", got)
	}
	if got := DetectKind("ru.pinterest.com", "https://ru.pinterest.com/pin/1"); got != "pinterest" {
		t.Fatalf("expected ru.pinterest.com -> pinterest, got %q", got)
	}
	if got := DetectKind("pinterest.co.uk", "https://pinterest.co.uk/pin/1"); got != "pinterest" {
		t.Fatalf("expected pinterest.co.uk -> pinterest, got %q", got)
	}
	if got := DetectKind("cdn.example.com", "https://cdn.example.com/pic.png#v1"); got != "image" {
		t.Fatalf("expected image with fragment -> image, got %q", got)
	}
	if vid := parseYouTubeVideoID("https://www.youtube.com/watch?v=dQw4w9WgXcQ&list=PL1"); vid != "dQw4w9WgXcQ" {
		t.Fatalf("parseYouTubeVideoID = %q", vid)
	}
	if h, id, ok := parseXStatus("https://x.com/example_user/status/1234567890?s=20"); !ok || h != "example_user" || id != "1234567890" {
		t.Fatalf("parseXStatus = (%q, %q, %v)", h, id, ok)
	}
}
