package main

import (
	"fmt"
	"html/template"
	"net/url"
	"strings"

	"codeberg.org/readeck/go-readability/v2"
	"github.com/PuerkitoBio/goquery"
)

// fallbackEngine extracts articles automatically via go-readability when no
// site recipe matches the requested domain.
type fallbackEngine struct{}

// Compile-time check that fallbackEngine satisfies Reformatter.
var _ Reformatter = (*fallbackEngine)(nil)

// Extract runs go-readability over doc and returns a single sanitized article
// page. In-content links keep their upstream absolute URLs; the gateway only
// rewrites Href on StoryCard values.
func (f *fallbackEngine) Extract(doc *goquery.Document, targetURL *url.URL, config map[string]any) (*PageResult, error) {
	target := ""
	if targetURL != nil {
		target = targetURL.String()
	}

	if doc == nil {
		return nil, fmt.Errorf("fallback: nil document for %q", target)
	}
	if len(doc.Nodes) == 0 {
		return nil, fmt.Errorf("fallback: document has no root node for %q", target)
	}

	// readability.FromDocument accepts the underlying *html.Node directly, so
	// pass the goquery document's root node. ParseDocument clones the input,
	// leaving the caller's document untouched.
	article, err := readability.FromDocument(doc.Nodes[0], targetURL)
	if err != nil {
		return nil, fmt.Errorf("fallback: readability failed for %q: %w", target, err)
	}

	title := strings.TrimSpace(article.Title())
	byline := strings.TrimSpace(article.Byline())

	if article.Node == nil {
		return nil, fmt.Errorf("fallback: no readable article content found for %q", target)
	}

	content := goquery.NewDocumentFromNode(article.Node)
	content.Find("script, style, iframe, noscript, form, button").Remove()

	// Drop every on* event-handler attribute from every remaining element,
	// including the extracted content's root element.
	content.Find("*").AddBack().Each(func(_ int, s *goquery.Selection) {
		node := s.Get(0)
		if node == nil {
			return
		}
		attrs := node.Attr[:0]
		for _, attr := range node.Attr {
			if strings.HasPrefix(strings.ToLower(attr.Key), "on") {
				continue
			}
			attrs = append(attrs, attr)
		}
		node.Attr = attrs
	})

	content.Find("img").Each(func(_ int, s *goquery.Selection) {
		if src, ok := s.Attr("src"); ok && src != "" {
			s.SetAttr("src", resolveURL(targetURL, src))
		}
	})
	content.Find("a").Each(func(_ int, s *goquery.Selection) {
		if href, ok := s.Attr("href"); ok && href != "" {
			s.SetAttr("href", resolveURL(targetURL, href))
		}
	})

	raw, err := goquery.OuterHtml(content.Selection)
	if err != nil {
		return nil, fmt.Errorf("fallback: serialize content for %q: %w", target, err)
	}

	result := &PageResult{
		Type:      PageTypeArticle,
		SourceURL: target,
		Title:     title,
		Byline:    byline,
		Cards:     nil,
		Blocks:    nil,
		RawHTML:   template.HTML(raw),
	}
	if name, ok := config["name"].(string); ok {
		result.SiteName = name
	}
	if tmpl, ok := config["template"].(string); ok {
		result.Template = tmpl
	}

	return result, nil
}
