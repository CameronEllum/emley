package main

import (
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

func TestFirstURLInText(t *testing.T) {
	cases := map[string]string{
		"Look: https://example.com/a?b=1. Done": "https://example.com/a?b=1",
		"(https://example.com/x)":               "https://example.com/x",
		"no link here":                          "",
		"http://a.test":                         "http://a.test",
	}
	for in, want := range cases {
		if got := firstURLInText(in); got != want {
			t.Fatalf("firstURLInText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsArticleStub(t *testing.T) {
	longText := strings.Repeat("word ", 150)
	long := &PageResult{Type: PageTypeArticle, Blocks: []ContentBlock{{Type: "text", Text: longText}}}
	if isArticleStub(long, nil, nil) {
		t.Fatal("a 150-word article should not be a stub")
	}

	short := &PageResult{Type: PageTypeArticle, Blocks: []ContentBlock{{Type: "text", Text: "too short"}}}
	if !isArticleStub(short, nil, nil) {
		t.Fatal("a short article should be a stub")
	}

	wall := &PageResult{Type: PageTypeArticle, Blocks: []ContentBlock{{Type: "text", Text: longText + " Subscribe to continue reading"}}}
	if !isArticleStub(wall, nil, nil) {
		t.Fatal("a paywall phrase should mark the article as a stub")
	}

	extra := &PageResult{Type: PageTypeArticle, Blocks: []ContentBlock{{Type: "text", Text: longText + " members-only"}}}
	cfg := map[string]any{"paywall_markers": []any{"members-only"}}
	if !isArticleStub(extra, cfg, nil) {
		t.Fatal("a recipe paywall marker should mark the article as a stub")
	}

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(`<html><body><div class="wall"></div></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	selCfg := map[string]any{"paywall_selector": ".wall"}
	if !isArticleStub(long, selCfg, doc) {
		t.Fatal("a matching paywall selector should mark the article as a stub")
	}

	if isArticleStub(&PageResult{Type: PageTypeIndex}, nil, nil) {
		t.Fatal("index pages are not articles")
	}
}

func TestSavedIDStable(t *testing.T) {
	first := savedID("https://example.com/story#fragment")
	second := savedID("https://example.com/story")
	if first != second {
		t.Fatalf("fragments should not change the id: %q vs %q", first, second)
	}
	if !regexp.MustCompile(`^[a-f0-9]{16}$`).MatchString(first) {
		t.Fatalf("unexpected saved id %q", first)
	}
}

func TestImageFileExt(t *testing.T) {
	cases := map[string]string{
		"image/jpeg; charset=binary": ".jpg",
		"image/png":                  ".png",
		"image/webp":                 ".webp",
		"image/svg+xml":              "",
		"text/html":                  "",
	}
	for in, want := range cases {
		if got := imageFileExt(in); got != want {
			t.Fatalf("imageFileExt(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLooksLikeArticleURL(t *testing.T) {
	cfg := map[string]any{}
	cases := map[string]bool{
		"https://www.theguardian.com/world/2026/nov/30/triumph-right-in-spain-shockwaves-europe": true,
		"https://www.example.com/2026/11/30/story-slug":                                          true,
		"https://www.example.com/article-123":                                                    true,
		"https://www.theguardian.com/international":                                              false,
		"https://www.example.com/world/":                                                         false,
	}
	for raw, want := range cases {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := looksLikeArticleURL(u, cfg); got != want {
			t.Fatalf("looksLikeArticleURL(%q) = %v, want %v", raw, got, want)
		}
	}

	u, _ := url.Parse("https://www.example.com/story/abc")
	if !looksLikeArticleURL(u, map[string]any{"article_path_substrings": []any{"/story/"}}) {
		t.Fatal("recipe article_path_substrings should be honoured")
	}
}

func TestSplitFrontPagePreserveOrder(t *testing.T) {
	cards := []StoryCard{
		{Title: "a", Href: "/a"},
		{Title: "b", Href: "/b", Image: "b.jpg"},
		{Title: "c", Href: "/c"},
	}
	hero, more := splitFrontPage(cards, 2, 0, true)
	if len(hero) != 2 || hero[0].Title != "a" || hero[1].Title != "b" {
		t.Fatalf("preserve-order hero = %#v", hero)
	}
	if len(more) != 1 || more[0].Title != "c" {
		t.Fatalf("preserve-order more = %#v", more)
	}

	hero, more = splitFrontPage(cards, 2, 0, false)
	if len(hero) != 2 || hero[0].Title != "b" || hero[1].Title != "a" {
		t.Fatalf("image-first hero = %#v", hero)
	}
	if len(more) != 1 || more[0].Title != "c" {
		t.Fatalf("image-first more = %#v", more)
	}
}

func TestYAMLOverrideForTarget(t *testing.T) {
	cfg := map[string]any{
		"type":      "rss",
		"home":      "https://example.com/",
		"frontpage": map[string]any{"card_selector": "article"},
		"article":   map[string]any{"content_container": "article"},
	}
	home, _ := url.Parse("https://example.com/")
	if !yamlOverrideForTarget(home, cfg) {
		t.Fatal("a recipe frontpage block should override the RSS home feed")
	}
	section, _ := url.Parse("https://example.com/world/")
	if yamlOverrideForTarget(section, cfg) {
		t.Fatal("section pages should keep using their RSS feed")
	}
	article, _ := url.Parse("https://example.com/world/article-foo/")
	if !yamlOverrideForTarget(article, cfg) {
		t.Fatal("article pages should use YAML selectors")
	}
	if yamlOverrideForTarget(home, map[string]any{"type": "yaml"}) {
		t.Fatal("non-RSS recipes do not need an override")
	}
}
