package extract

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const browserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36"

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

func New() *Extractor {
	dialer := &net.Dialer{
		Timeout:   8 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   safeDialControl,
	}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   16,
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

	var extractErr error
	switch kind {
	case "youtube":
		extractErr = e.extractYouTube(ctx, res)
	case "pinterest":
		extractErr = e.extractPinterest(ctx, res)
	case "x":
		extractErr = e.extractX(ctx, res)
	case "reddit":
		extractErr = e.extractReddit(ctx, res)
	case "image":
		res.ImageURL = norm
		pathStr := strings.Split(strings.Split(norm, "?")[0], "#")[0]
		if pu, pErr := url.Parse(norm); pErr == nil && pu.Path != "" {
			pathStr = pu.Path
		}
		parts := strings.Split(pathStr, "/")
		if len(parts) > 0 && parts[len(parts)-1] != "" {
			if unescaped, uErr := url.PathUnescape(parts[len(parts)-1]); uErr == nil {
				res.Title = unescaped
			} else {
				res.Title = parts[len(parts)-1]
			}
		}
	default:
		extractErr = e.extractWeb(ctx, res)
	}
	if errors.Is(extractErr, ErrBlockedHost) {
		return nil, ErrBlockedHost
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
	if ref := safeImageReferer(u, referer); ref != "" {
		req.Header.Set("Referer", ref)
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

func safeImageReferer(imgURL *url.URL, rawReferer string) string {
	if rawReferer == "" || imgURL == nil {
		return ""
	}
	ref, err := url.Parse(rawReferer)
	if err != nil || (ref.Scheme != "http" && ref.Scheme != "https") {
		return ""
	}
	if !strings.EqualFold(ref.Hostname(), imgURL.Hostname()) {
		return ""
	}
	ref.User = nil
	ref.RawQuery = ""
	ref.Fragment = ""
	return ref.String()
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
