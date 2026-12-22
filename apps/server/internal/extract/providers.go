package extract

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/shared-pool/server/internal/textutil"
	"golang.org/x/net/html"
)

var (
	ytIDValid    = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	pinSizeRegex = regexp.MustCompile(`/(236x|474x|564x|736x)/`)
)

func parseYouTubeVideoID(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if host == "youtu.be" {
		id := strings.Trim(u.Path, "/")
		if ytIDValid.MatchString(id) {
			return id
		}
		return ""
	}
	if v := u.Query().Get("v"); ytIDValid.MatchString(v) {
		return v
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) >= 2 && (parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "live") && ytIDValid.MatchString(parts[1]) {
		return parts[1]
	}
	return ""
}

func parseXStatus(rawURL string) (handle, statusID string, ok bool) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", "", false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	host = strings.TrimPrefix(host, "mobile.")
	switch host {
	case "x.com", "twitter.com", "fxtwitter.com", "vxtwitter.com":
	default:
		return "", "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 3 || parts[1] != "status" {
		return "", "", false
	}
	for _, r := range parts[2] {
		if r < '0' || r > '9' {
			return "", "", false
		}
	}
	if parts[0] == "" || parts[2] == "" {
		return "", "", false
	}
	return parts[0], parts[2], true
}

// extractYouTube captures ONLY title + thumbnail + link per product spec.
func (e *Extractor) extractYouTube(ctx context.Context, res *Result) error {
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
	} else if errors.Is(err, ErrBlockedHost) {
		return err
	}
	if vid := parseYouTubeVideoID(res.URL); vid != "" {
		esc := url.PathEscape(vid)
		maxRes := fmt.Sprintf("https://i.ytimg.com/vi/%s/maxresdefault.jpg", esc)
		if e.headOK(ctx, maxRes) {
			res.ImageURL = maxRes
		} else if res.ImageURL == "" {
			res.ImageURL = fmt.Sprintf("https://i.ytimg.com/vi/%s/hqdefault.jpg", esc)
		}
	}
	return nil
}

func (e *Extractor) extractPinterest(ctx context.Context, res *Result) error {
	if err := e.extractWeb(ctx, res); errors.Is(err, ErrBlockedHost) {
		return err
	}
	if res.ImageURL != "" {
		if pu, err := url.Parse(res.ImageURL); err == nil {
			h := strings.ToLower(pu.Hostname())
			if h == "pinimg.com" || strings.HasSuffix(h, ".pinimg.com") {
				newPath := pinSizeRegex.ReplaceAllString(pu.Path, "/originals/")
				if newPath != pu.Path {
					pu.Path = newPath
					orig := pu.String()
					if e.headOK(ctx, orig) {
						res.ImageURL = orig
					}
				}
			}
		}
	}
	return nil
}

func (e *Extractor) extractX(ctx context.Context, res *Result) error {
	if handle, statusID, ok := parseXStatus(res.URL); ok {
		apiURL := fmt.Sprintf("https://api.fxtwitter.com/%s/status/%s", url.PathEscape(handle), url.PathEscape(statusID))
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
			res.Title = textutil.TruncateEllipsis(payload.Tweet.Text, 140)
			res.Summary = payload.Tweet.Text
			res.RawMeta["author"] = payload.Tweet.Author.ScreenName
			res.RawMeta["author_name"] = payload.Tweet.Author.Name
			if len(payload.Tweet.Media.Photos) > 0 {
				res.ImageURL = payload.Tweet.Media.Photos[0].URL
			} else if len(payload.Tweet.Media.Videos) > 0 {
				res.ImageURL = payload.Tweet.Media.Videos[0].ThumbnailURL
			}
			return nil
		} else if errors.Is(err, ErrBlockedHost) {
			return err
		}
	}
	return e.extractWeb(ctx, res)
}

func (e *Extractor) extractReddit(ctx context.Context, res *Result) error {
	oembedURL := "https://www.reddit.com/oembed?url=" + url.QueryEscape(res.URL)
	var data struct {
		Title string `json:"title"`
	}
	hasOEmbedTitle := false
	if err := e.fetchJSON(ctx, oembedURL, &data); err == nil && data.Title != "" {
		res.Title = data.Title
		hasOEmbedTitle = true
	} else if errors.Is(err, ErrBlockedHost) {
		return err
	}
	savedTitle := res.Title
	err := e.extractWeb(ctx, res)
	if hasOEmbedTitle && savedTitle != "" {
		res.Title = savedTitle
	}
	return err
}

func (e *Extractor) extractWeb(ctx context.Context, res *Result) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, res.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")

	resp, err := e.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}

	finalURL := resp.Request.URL
	ct := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	if strings.HasPrefix(ct, "image/") {
		res.Kind = "image"
		res.ImageURL = finalURL.String()
		return nil
	}
	if ct != "" && ct != "text/html" && ct != "application/xhtml+xml" {
		return nil
	}

	meta := parseHTMLMetadata(io.LimitReader(resp.Body, 512<<10))
	if meta.ogTitle != "" {
		res.Title = meta.ogTitle
	} else if meta.pageTitle != "" && (res.Title == "" || res.Title == res.Domain) {
		res.Title = meta.pageTitle
	}

	if res.Kind != "youtube" {
		if meta.ogDesc != "" {
			res.Summary = meta.ogDesc
		} else if meta.metaDesc != "" {
			res.Summary = meta.metaDesc
		}
	}

	imgCandidate := meta.ogImage
	if imgCandidate == "" {
		imgCandidate = meta.twImage
	}
	if imgCandidate != "" && finalURL != nil {
		if parsed, err := url.Parse(imgCandidate); err == nil {
			resolved := finalURL.ResolveReference(parsed)
			if resolved.Scheme == "http" || resolved.Scheme == "https" {
				res.ImageURL = resolved.String()
			}
		}
	}
	return nil
}

type htmlMeta struct {
	pageTitle, ogTitle, ogDesc, metaDesc, ogImage, twImage string
}

func parseHTMLMetadata(r io.Reader) htmlMeta {
	var m htmlMeta
	z := html.NewTokenizer(r)
	inTitle := false
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return m
		case html.StartTagToken, html.SelfClosingTagToken:
			tn, hasAttr := z.TagName()
			tag := strings.ToLower(string(tn))
			if tag == "body" {
				return m
			}
			if tag == "title" && tt == html.StartTagToken {
				inTitle = true
				continue
			}
			if tag == "meta" && hasAttr {
				var prop, name, content string
				for {
					k, v, more := z.TagAttr()
					key := strings.ToLower(string(k))
					val := string(v)
					switch key {
					case "property":
						prop = strings.ToLower(strings.TrimSpace(val))
					case "name":
						name = strings.ToLower(strings.TrimSpace(val))
					case "content":
						content = strings.TrimSpace(val)
					}
					if !more {
						break
					}
				}
				if content != "" {
					switch prop {
					case "og:title":
						if m.ogTitle == "" {
							m.ogTitle = content
						}
					case "og:description":
						if m.ogDesc == "" {
							m.ogDesc = content
						}
					case "og:image", "og:image:secure_url":
						if m.ogImage == "" {
							m.ogImage = content
						}
					}
					switch name {
					case "description":
						if m.metaDesc == "" {
							m.metaDesc = content
						}
					case "twitter:image", "twitter:image:src":
						if m.twImage == "" {
							m.twImage = content
						}
					}
				}
			}
		case html.TextToken:
			if inTitle && m.pageTitle == "" {
				m.pageTitle = strings.TrimSpace(string(z.Text()))
			}
		case html.EndTagToken:
			tn, _ := z.TagName()
			tag := strings.ToLower(string(tn))
			if tag == "title" {
				inTitle = false
			} else if tag == "head" {
				return m
			}
		}
	}
}
