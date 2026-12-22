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

	"golang.org/x/net/html"
)

var (
	ytIDRegex    = regexp.MustCompile(`(?:v=|youtu\.be/|shorts/|embed/)([A-Za-z0-9_-]{11})`)
	pinSizeRegex = regexp.MustCompile(`/(236x|474x|564x|736x)/`)
	xStatusRegex = regexp.MustCompile(`(?:x\.com|twitter\.com|fxtwitter\.com|vxtwitter\.com)/([^/]+)/status/(\d+)`)
)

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
	if m := ytIDRegex.FindStringSubmatch(res.URL); len(m) == 2 {
		vid := m[1]
		maxRes := fmt.Sprintf("https://i.ytimg.com/vi/%s/maxresdefault.jpg", vid)
		if e.headOK(ctx, maxRes) {
			res.ImageURL = maxRes
		} else if res.ImageURL == "" {
			res.ImageURL = fmt.Sprintf("https://i.ytimg.com/vi/%s/hqdefault.jpg", vid)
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
				orig := pinSizeRegex.ReplaceAllString(res.ImageURL, "/originals/")
				if orig != res.ImageURL && e.headOK(ctx, orig) {
					res.ImageURL = orig
				}
			}
		}
	}
	return nil
}

func (e *Extractor) extractX(ctx context.Context, res *Result) error {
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
	if err := e.fetchJSON(ctx, oembedURL, &data); err == nil && data.Title != "" {
		res.Title = data.Title
	} else if errors.Is(err, ErrBlockedHost) {
		return err
	}
	return e.extractWeb(ctx, res)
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
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "image/") {
		res.Kind = "image"
		res.ImageURL = finalURL.String()
		return nil
	}

	doc, err := html.Parse(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}

	meta := parseHTMLMetadata(doc)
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

func parseHTMLMetadata(doc *html.Node) htmlMeta {
	var m htmlMeta
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "title":
				if m.pageTitle == "" && n.FirstChild != nil {
					m.pageTitle = strings.TrimSpace(n.FirstChild.Data)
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
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return m
}
