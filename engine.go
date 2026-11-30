package main

import (
	"html/template"
	"net/url"
	"sync"

	"github.com/PuerkitoBio/goquery"
)

// PageType distinguishes a section/front page from a single article.
type PageType string

const (
	PageTypeIndex   PageType = "index"
	PageTypeArticle PageType = "article"
	PageTypeGallery PageType = "gallery"
)

// GalleryImage is one image in a gallery page.
type GalleryImage struct {
	URL     string `json:"url"`
	Caption string `json:"caption,omitempty"`
}

// StoryCard is a single linked story teaser on an index page.
type StoryCard struct {
	Title    string `json:"title"`
	Href     string `json:"href"`               // Rewritten to /view?url=<encoded_target>
	Image    string `json:"image,omitempty"`    // Resolved absolute image URL (optional)
	Snippet  string `json:"snippet,omitempty"`  // Summary/deck text (optional)
	Category string `json:"category,omitempty"` // Section badge (optional)
	Live     bool   `json:"live,omitempty"`     // True when the story is a live/rolling update
}

// ContentBlock is one rendered piece of an article body.
type ContentBlock struct {
	Type     string `json:"type"` // "text" | "image" | "subheading"
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
	Caption  string `json:"caption,omitempty"`
}

// PageResult is the normalized output of an extraction, ready for rendering.
type PageResult struct {
	Type        PageType       `json:"type"`
	SiteName    string         `json:"site_name,omitempty"`
	SourceURL   string         `json:"source_url,omitempty"`
	Title       string         `json:"title,omitempty"`
	Byline      string         `json:"byline,omitempty"`
	Cards       []StoryCard    `json:"cards,omitempty"`        // Populated when Type == PageTypeIndex
	Blocks      []ContentBlock `json:"blocks,omitempty"`       // Populated when Type == PageTypeArticle
	RawHTML     template.HTML  `json:"raw_html,omitempty"`     // Used only for sanitized go-readability fallback
	Template    string         `json:"template,omitempty"`     // Optional custom template filename (defaults to "base.html")
	Gallery     []GalleryImage `json:"gallery,omitempty"`      // Populated when Type == PageTypeGallery
	Logo        string         `json:"logo,omitempty"`         // Resolved provider logo image URL (optional)
	LogoHTML    template.HTML  `json:"logo_html,omitempty"`    // Sanitized inline SVG logo (optional)
	FetchedFrom string         `json:"fetched_from,omitempty"` // Non-empty when served from an archive fallback
}

// Reformatter extracts a normalized PageResult from a fetched document.
type Reformatter interface {
	Extract(doc *goquery.Document, targetURL *url.URL, config map[string]any) (*PageResult, error)
}

// EngineRegistry maps engine type names to Reformatter implementations.
// It is safe for concurrent use.
type EngineRegistry struct {
	mu      sync.RWMutex
	engines map[string]Reformatter
}

// NewEngineRegistry returns a ready-to-use registry.
func NewEngineRegistry() *EngineRegistry {
	return &EngineRegistry{engines: make(map[string]Reformatter)}
}

// Register adds (or replaces) the Reformatter registered under name.
func (r *EngineRegistry) Register(name string, re Reformatter) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.engines == nil {
		r.engines = make(map[string]Reformatter)
	}
	r.engines[name] = re
}

// Get returns the Reformatter registered under name, and whether it was found.
func (r *EngineRegistry) Get(name string) (Reformatter, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	re, ok := r.engines[name]
	return re, ok
}

// resolveURL resolves a possibly relative raw URL (e.g. "/politics/story"
// or "//cdn.example.com/img.jpg") against base, returning an absolute URL string.
func resolveURL(base *url.URL, raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if u.IsAbs() {
		return u.String()
	}
	if base == nil {
		return ""
	}
	resolved := base.ResolveReference(u)
	if resolved == nil {
		return ""
	}
	return resolved.String()
}

// viewURL wraps an absolute target URL in the gateway's /view route,
// e.g. viewURL("https://www.cnn.com/politics") -> "/view?url=https%3A%2F%2Fwww.cnn.com%2Fpolitics".
func viewURL(target string) string {
	if target == "" {
		return ""
	}
	return "/view?url=" + url.QueryEscape(target)
}
