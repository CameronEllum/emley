package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

// wordpressEngine is a hybrid YAML engine for WordPress sites. Front pages and
// section pages use the recipe's YAML selectors; article pages use the origin
// selectors first, then fall back to the site's WordPress REST API when the
// article is paywalled or truncated.
type wordpressEngine struct{}

var _ Reformatter = (*wordpressEngine)(nil)

func init() { registry.Register("wordpress", &wordpressEngine{}) }

func (w *wordpressEngine) Extract(doc *goquery.Document, target *url.URL, cfg map[string]any) (*PageResult, error) {
	base, err := (&yamlEngine{}).Extract(doc, target, cfg)
	if err != nil {
		return nil, err
	}
	if base == nil {
		return nil, fmt.Errorf("wordpress engine: no yaml result for %s", target)
	}
	if base.Type != PageTypeArticle {
		return base, nil
	}
	// Always prefer the REST body for articles: it is complete even when the
	// rendered page is paywalled or truncated.
	if api := extractWordPressArticle(target, cfg, base); api != nil {
		return api, nil
	}
	return base, nil
}

type wpPost struct {
	Link  string `json:"link"`
	Title struct {
		Rendered string `json:"rendered"`
	} `json:"title"`
	Content struct {
		Rendered string `json:"rendered"`
	} `json:"content"`
	Excerpt struct {
		Rendered string `json:"rendered"`
	} `json:"excerpt"`
}

func extractWordPressArticle(target *url.URL, cfg map[string]any, base *PageResult) *PageResult {
	if target == nil {
		return nil
	}
	api := cfgMap(cfg, "article_api")
	if api == nil {
		return nil
	}
	tmpl := strings.TrimSpace(yamlString(api, "url"))
	if tmpl == "" {
		return nil
	}
	slug := path.Base(strings.TrimSuffix(target.Path, "/"))
	if slug == "" || slug == "." || slug == "/" {
		return nil
	}
	apiURL := strings.NewReplacer(
		"{slug}", url.QueryEscape(slug),
		"{path}", url.PathEscape(strings.TrimPrefix(target.Path, "/")),
		"{host}", target.Host,
		"{url}", url.QueryEscape(target.String()),
	).Replace(tmpl)

	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	limitBody(resp)
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}

	var posts []wpPost
	if json.Unmarshal(body, &posts) != nil || len(posts) == 0 {
		var one wpPost
		if json.Unmarshal(body, &one) == nil && strings.TrimSpace(one.Content.Rendered) != "" {
			posts = []wpPost{one}
		}
	}
	if len(posts) == 0 {
		return nil
	}
	post := &posts[0]
	want := strings.TrimSuffix(strings.TrimSpace(target.String()), "/")
	for i := range posts {
		if strings.TrimSuffix(strings.TrimSpace(posts[i].Link), "/") == want {
			post = &posts[i]
			break
		}
	}

	contentDoc, err := goquery.NewDocumentFromReader(strings.NewReader(post.Content.Rendered))
	if err != nil {
		return nil
	}
	var blocks []ContentBlock
	contentDoc.Find("p, h2, h3, h4, blockquote, figure img, .wp-block-image img, p img, figcaption").Each(func(_ int, s *goquery.Selection) {
		switch goquery.NodeName(s) {
		case "img":
			src := yamlImageSource(s)
			if src == "" {
				return
			}
			blocks = append(blocks, ContentBlock{Type: "image", ImageURL: resolveURL(target, src)})
		case "figcaption":
			if text := strings.TrimSpace(s.Text()); text != "" {
				blocks = append(blocks, ContentBlock{Type: "text", Text: text})
			}
		case "h2", "h3", "h4":
			if text := strings.TrimSpace(s.Text()); text != "" {
				blocks = append(blocks, ContentBlock{Type: "subheading", Text: text})
			}
		default:
			if text := strings.TrimSpace(s.Text()); text != "" {
				blocks = append(blocks, ContentBlock{Type: "text", Text: text})
			}
		}
	})
	if len(blocks) == 0 {
		return nil
	}

	title := plainText(post.Title.Rendered)
	res := &PageResult{
		Type:      PageTypeArticle,
		SourceURL: target.String(),
		Title:     title,
		Blocks:    blocks,
	}
	if base != nil {
		if title == "" {
			res.Title = strings.TrimSpace(base.Title)
		}
		res.Byline = strings.TrimSpace(base.Byline)
		res.SiteName = base.SiteName
		res.Logo = base.Logo
		res.LogoHTML = base.LogoHTML
		res.Template = base.Template
	}
	if res.SiteName == "" {
		res.SiteName = cfgString(cfg, "name")
	}
	return res
}

func plainText(raw string) string {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(raw))
	if err != nil {
		return strings.TrimSpace(raw)
	}
	return strings.TrimSpace(doc.Text())
}
