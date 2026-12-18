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
