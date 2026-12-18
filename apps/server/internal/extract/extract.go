package extract

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/html"
)

var ErrBlockedHost = errors.New("target address is blocked by SSRF policy")

type Result struct {
	Kind         string
	URL          string
	CanonicalURL string
	Domain       string
	Title        string
	Summary      string
	ImageURL     string
	RawMeta      map[string]any
}

type Extractor struct {
	client *http.Client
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
	// Block carrier-grade NAT 100.64.0.0/10 and cloud metadata / reserved ranges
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

func New() *Extractor {
	dialer := &net.Dialer{
		Timeout:   8 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   safeDialControl,
	}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		MaxIdleConns:          32,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	}
	return &Extractor{
		client: &http.Client{
			Timeout:   12 * time.Second,
			Transport: transport,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("too many redirects")
				}
				if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
					return ErrBlockedHost
				}
				return nil
			},
		},
	}
}

var trackingParams = map[string]bool{
	"utm_source": true, "utm_medium": true, "utm_campaign": true,
	"utm_term": true, "utm_content": true, "utm_id": true,
	"fbclid": true, "gclid": true, "igshid": true, "si": true,
	"ref": true, "ref_src": true, "ref_url": true, "s": true, "t": true,
}

func CanonicalizeURL(raw string) (normalized string, canonical string, domain string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", "", fmt.Errorf("empty url")
	}
	lowerRaw := strings.ToLower(trimmed)
	// Reject explicit non-HTTP(S) schemes before falling back to https:// for bare domains.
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

func (e *Extractor) Extract(ctx context.Context, rawURL string) (*Result, error) {
	norm, canon, domain, err := CanonicalizeURL(rawURL)
	if err != nil {
		return nil, err
	}

	kind := DetectKind(domain, norm)
	res := &Result{
		Kind:         kind,
		URL:          norm,
		CanonicalURL: canon,
		Domain:       domain,
		Title:        domain,
		RawMeta:      map[string]any{},
	}

	switch kind {
	case "youtube":
		e.extractYouTube(ctx, res)
	case "pinterest":
		e.extractPinterest(ctx, res)
	case "x":
		e.extractX(ctx, res)
	case "reddit":
		e.extractReddit(ctx, res)
	case "image":
		res.ImageURL = norm
		parts := strings.Split(strings.Split(norm, "?")[0], "/")
		if len(parts) > 0 && parts[len(parts)-1] != "" {
			res.Title = parts[len(parts)-1]
		}
	default:
		e.extractWeb(ctx, res)
	}

	res.Title = strings.TrimSpace(res.Title)
	if res.Title == "" {
		res.Title = domain
	}
	return res, nil
}

func (e *Extractor) DownloadImage(ctx context.Context, imgURL string, referer string) (io.ReadCloser, error) {
	u, err := url.Parse(imgURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, ErrBlockedHost
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imgURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUA)
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, fmt.Errorf("image status %d", resp.StatusCode)
	}
	return resp.Body, nil
}

const browserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36"

var ytIDRegex = regexp.MustCompile(`(?:v=|youtu\.be/|shorts/|embed/)([A-Za-z0-9_-]{11})`)

// extractYouTube captures ONLY title + thumbnail + link per product spec.
func (e *Extractor) extractYouTube(ctx context.Context, res *Result) {
	oembedURL := "https://www.youtube.com/oembed?format=json&url=" + url.QueryEscape(res.URL)
	var data struct {
		Title        string `json:"title"`
		ThumbnailURL string `json:"thumbnail_url"`
	}
	if err := e.fetchJSON(ctx, oembedURL, &data); err == nil {
		if data.Title != "" {
			res.Title = data.Title
		}
		if data.ThumbnailURL != "" {
			res.ImageURL = data.ThumbnailURL
		}
	}
	if m := ytIDRegex.FindStringSubmatch(res.URL); len(m) == 2 {
		vid := m[1]
		maxRes := fmt.Sprintf("https://i.ytimg.com/vi/%s/maxresdefault.jpg", vid)
		if e.headOK(ctx, maxRes) {
			res.ImageURL = maxRes
		} else if res.ImageURL == "" {
			res.ImageURL = fmt.Sprintf("https://i.ytimg.com/vi/%s/hqdefault.jpg", vid)
		}
	}
}

var pinSizeRegex = regexp.MustCompile(`/(236x|474x|564x|736x)/`)

func (e *Extractor) extractPinterest(ctx context.Context, res *Result) {
	e.extractWeb(ctx, res)
	if res.ImageURL != "" {
		if pu, err := url.Parse(res.ImageURL); err == nil {
			h := strings.ToLower(pu.Hostname())
			if h == "pinimg.com" || strings.HasSuffix(h, ".pinimg.com") {
				orig := pinSizeRegex.ReplaceAllString(res.ImageURL, "/originals/")
				if orig != res.ImageURL && e.headOK(ctx, orig) {
					res.ImageURL = orig
				}
			}
		}
	}
}

var xStatusRegex = regexp.MustCompile(`(?:x\.com|twitter\.com|fxtwitter\.com|vxtwitter\.com)/([^/]+)/status/(\d+)`)

func (e *Extractor) extractX(ctx context.Context, res *Result) {
	if m := xStatusRegex.FindStringSubmatch(res.URL); len(m) == 3 {
		apiURL := fmt.Sprintf("https://api.fxtwitter.com/%s/status/%s", m[1], m[2])
		var payload struct {
			Tweet struct {
				Text   string `json:"text"`
				Author struct {
					Name       string `json:"name"`
					ScreenName string `json:"screen_name"`
				} `json:"author"`
				Media struct {
					Photos []struct {
						URL string `json:"url"`
					} `json:"photos"`
					Videos []struct {
						ThumbnailURL string `json:"thumbnail_url"`
					} `json:"videos"`
				} `json:"media"`
			} `json:"tweet"`
		}
		if err := e.fetchJSON(ctx, apiURL, &payload); err == nil && payload.Tweet.Text != "" {
			title := payload.Tweet.Text
			if len([]rune(title)) > 140 {
				title = string([]rune(title)[:140]) + "…"
			}
			res.Title = title
			res.Summary = payload.Tweet.Text
			res.RawMeta["author"] = payload.Tweet.Author.ScreenName
			res.RawMeta["author_name"] = payload.Tweet.Author.Name
			if len(payload.Tweet.Media.Photos) > 0 {
				res.ImageURL = payload.Tweet.Media.Photos[0].URL
			} else if len(payload.Tweet.Media.Videos) > 0 {
				res.ImageURL = payload.Tweet.Media.Videos[0].ThumbnailURL
			}
			return
		}
	}
	e.extractWeb(ctx, res)
}

func (e *Extractor) extractReddit(ctx context.Context, res *Result) {
	oembedURL := "https://www.reddit.com/oembed?url=" + url.QueryEscape(res.URL)
	var data struct {
		Title string `json:"title"`
	}
	if err := e.fetchJSON(ctx, oembedURL, &data); err == nil && data.Title != "" {
		res.Title = data.Title
	}
	e.extractWeb(ctx, res)
}

func (e *Extractor) extractWeb(ctx context.Context, res *Result) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, res.URL, nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")

	resp, err := e.client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return
	}

	finalURL := resp.Request.URL
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "image/") {
		res.Kind = "image"
		res.ImageURL = finalURL.String()
		return
	}

	doc, err := html.Parse(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return
	}

	var pageTitle, ogTitle, ogDesc, metaDesc, ogImage, twImage string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "title":
				if pageTitle == "" && n.FirstChild != nil {
					pageTitle = strings.TrimSpace(n.FirstChild.Data)
				}
			case "meta":
				var prop, name, content string
				for _, a := range n.Attr {
					switch strings.ToLower(a.Key) {
					case "property":
						prop = strings.ToLower(strings.TrimSpace(a.Val))
					case "name":
						name = strings.ToLower(strings.TrimSpace(a.Val))
					case "content":
						content = strings.TrimSpace(a.Val)
					}
				}
				if content != "" {
					switch prop {
					case "og:title":
						if ogTitle == "" {
							ogTitle = content
						}
					case "og:description":
						if ogDesc == "" {
							ogDesc = content
						}
					case "og:image", "og:image:secure_url":
						if ogImage == "" {
							ogImage = content
						}
					}
					switch name {
					case "description":
						if metaDesc == "" {
							metaDesc = content
						}
					case "twitter:image", "twitter:image:src":
						if twImage == "" {
							twImage = content
						}
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)

	if ogTitle != "" {
		res.Title = ogTitle
	} else if pageTitle != "" && (res.Title == "" || res.Title == res.Domain) {
		res.Title = pageTitle
	}

	if res.Kind != "youtube" {
		if ogDesc != "" {
			res.Summary = ogDesc
		} else if metaDesc != "" {
			res.Summary = metaDesc
		}
	}

	imgCandidate := ogImage
	if imgCandidate == "" {
		imgCandidate = twImage
	}
	if imgCandidate != "" && finalURL != nil {
		if parsed, err := url.Parse(imgCandidate); err == nil {
			resolved := finalURL.ResolveReference(parsed)
			if resolved.Scheme == "http" || resolved.Scheme == "https" {
				res.ImageURL = resolved.String()
			}
		}
	}
}

func (e *Extractor) fetchJSON(ctx context.Context, target string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out)
}

func (e *Extractor) headOK(ctx context.Context, target string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, target, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", browserUA)
	resp, err := e.client.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}
