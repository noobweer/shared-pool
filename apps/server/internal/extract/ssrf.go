package extract

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
)

var ErrBlockedHost = errors.New("target address is blocked by SSRF policy")

var trackingParams = map[string]bool{
	"utm_source": true, "utm_medium": true, "utm_campaign": true,
	"utm_term": true, "utm_content": true, "utm_id": true,
	"fbclid": true, "gclid": true, "igshid": true, "si": true,
	"ref": true, "ref_src": true, "ref_url": true, "s": true, "t": true,
}

func isPublicAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsValid() {
		return false
	}
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() ||
		addr.IsInterfaceLocalMulticast() {
		return false
	}
	// Block carrier-grade NAT 100.64.0.0/10 and cloud metadata / reserved ranges.
	if addr.Is4() {
		b := addr.As4()
		if b[0] == 100 && b[1] >= 64 && b[1] <= 127 {
			return false
		}
		if b[0] == 0 || b[0] >= 240 {
			return false
		}
	}
	return addr.IsGlobalUnicast()
}

func safeDialControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return ErrBlockedHost
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || !isPublicAddr(addr) {
		return ErrBlockedHost
	}
	return nil
}

func CanonicalizeURL(raw string) (normalized string, canonical string, domain string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", "", fmt.Errorf("empty url")
	}
	lowerRaw := strings.ToLower(trimmed)
	if strings.Contains(lowerRaw, "://") {
		if !strings.HasPrefix(lowerRaw, "http://") && !strings.HasPrefix(lowerRaw, "https://") {
			return "", "", "", fmt.Errorf("unsupported scheme: %q", raw)
		}
	} else if strings.HasPrefix(lowerRaw, "javascript:") || strings.HasPrefix(lowerRaw, "data:") || strings.HasPrefix(lowerRaw, "file:") || strings.HasPrefix(lowerRaw, "vbscript:") {
		return "", "", "", fmt.Errorf("unsupported scheme: %q", raw)
	} else {
		trimmed = "https://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", "", "", fmt.Errorf("invalid url: %q", raw)
	}
	hostLower := strings.TrimRight(strings.ToLower(u.Hostname()), ".")
	if hostLower == "" || hostLower == "localhost" || strings.HasSuffix(hostLower, ".local") || strings.HasSuffix(hostLower, ".internal") {
		return "", "", "", ErrBlockedHost
	}
	if ip, parseErr := netip.ParseAddr(hostLower); parseErr == nil {
		if !isPublicAddr(ip) {
			return "", "", "", ErrBlockedHost
		}
	} else if !strings.Contains(hostLower, ".") {
		return "", "", "", fmt.Errorf("invalid host: %q", raw)
	}

	u.Host = strings.ToLower(u.Host)
	domain = strings.TrimPrefix(hostLower, "www.")
	normalized = u.String()

	cu := *u
	cu.Fragment = ""
	q := cu.Query()
	for k := range q {
		if trackingParams[strings.ToLower(k)] {
			q.Del(k)
		}
	}
	cu.RawQuery = q.Encode()
	cu.Path = strings.TrimRight(cu.Path, "/")
	canonical = cu.String()
	return normalized, canonical, domain, nil
}

func DetectKind(domain string, rawURL string) string {
	d := strings.ToLower(domain)
	switch {
	case d == "youtube.com" || d == "m.youtube.com" || d == "youtu.be" || strings.HasSuffix(d, ".youtube.com"):
		return "youtube"
	case d == "pinterest.com" || d == "pin.it" || strings.HasPrefix(d, "pinterest.") || strings.Contains(d, ".pinterest."):
		return "pinterest"
	case d == "x.com" || d == "twitter.com" || d == "mobile.twitter.com" || d == "fxtwitter.com" || d == "vxtwitter.com":
		return "x"
	case d == "reddit.com" || d == "old.reddit.com" || d == "redd.it" || strings.HasSuffix(d, ".reddit.com"):
		return "reddit"
	default:
		lower := strings.ToLower(rawURL)
		for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif"} {
			if strings.HasSuffix(strings.Split(lower, "?")[0], ext) {
				return "image"
			}
		}
		return "web"
	}
}
