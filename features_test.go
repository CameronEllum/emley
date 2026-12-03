package main

import (
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"gopkg.in/yaml.v3"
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

func TestRootDomain(t *testing.T) {
	cases := map[string]string{
		"www.theguardian.com":  "theguardian.com",
		"www.bbc.co.uk":        "bbc.co.uk",
		"cnn.com":              "cnn.com",
		"news.ycombinator.com": "ycombinator.com",
		"192.168.0.1":          "192.168.0.1",
	}
	for host, want := range cases {
		if got := rootDomain(host); got != want {
			t.Fatalf("rootDomain(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestStartOfWeek(t *testing.T) {
	got := startOfWeek(time.Date(2026, 12, 2, 15, 30, 0, 0, time.Local))
	want := time.Date(2026, 11, 30, 0, 0, 0, 0, time.Local)
	if !got.Equal(want) {
		t.Fatalf("startOfWeek = %v, want %v", got, want)
	}
}

func TestBuildDailyBars(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.Local)
	scope := map[string]int{
		"2026-12-01": 2,
		"2026-12-02": 1,
	}
	bars := buildDailyBars(scope, now, 3)
	if len(bars) != 3 {
		t.Fatalf("got %d bars, want 3", len(bars))
	}
	if bars[0].Count != 0 || bars[1].Count != 2 || bars[2].Count != 1 {
		t.Fatalf("unexpected counts: %#v", bars)
	}
	if bars[1].Percent != 100 || bars[2].Percent != 50 {
		t.Fatalf("unexpected percents: %#v", bars)
	}
}

func recipeCfg(t *testing.T, file, host string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Sites map[string]map[string]any `yaml:"sites"`
	}
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	cfg := parsed.Sites[host]
	if cfg == nil {
		t.Fatalf("%s has no site %s", file, host)
	}
	return cfg
}

func TestYAMLScopeAndExclude(t *testing.T) {
	html := `<main class="main">
		<article class="card story"><a href="/a"><h3>Story A</h3></a></article>
		<article class="card promo"><a href="/promo"><h3>Promo</h3></a></article>
	</main>
	<article class="card story"><a href="/outside"><h3>Outside</h3></a></article>`
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		t.Fatal(err)
	}
	cfg := map[string]any{"frontpage": map[string]any{
		"scope_selector":    "main.main",
		"card_selector":     "article.card",
		"title_selector":    "h3",
		"link_selector":     "a",
		"exclude_selectors": []any{".promo"},
	}}
	u, _ := url.Parse("https://example.com/")
	res, err := (&yamlEngine{}).Extract(doc, u, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 1 || res.Cards[0].Title != "Story A" {
		t.Fatalf("scope/exclude cards = %#v", res.Cards)
	}
}

func TestBBCExcludesPromoCards(t *testing.T) {
	cfg := recipeCfg(t, "recipes/bbc.yaml", "www.bbc.com")
	html := `<div data-testid="dundee-card">
		<a data-testid="internal-link" href="/news/real-story"><span data-testid="card-headline">Real story</span></a>
	</div>
	<div data-testid="dundee-card" class="dundee-customCard">
		<a data-testid="internal-link" href="/promo"><span data-testid="card-headline">Newsletter promo</span></a>
	</div>`
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse("https://www.bbc.com/")
	res, err := (&yamlEngine{}).Extract(doc, u, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 1 || res.Cards[0].Title != "Real story" {
		t.Fatalf("BBC cards = %#v", res.Cards)
	}
}

func TestCNNExcludesSidebarModules(t *testing.T) {
	cfg := recipeCfg(t, "recipes/cnn.yaml", "www.cnn.com")
	html := `<div class="container__item container_streaming-carousel__item"><span class="container__headline-text">CNN Headlines</span></div>
	<div class="container__item container_standard__item"><a class="container__link" href="/main-a"><span class="container__headline-text">Main A</span></a></div>
	<div class="container__item container_standard__item"><a class="container__link" data-link-type="video" href="/video/story"><span class="container__headline-text">Video story</span></a><span class="container__video-duration">3:14</span></div>
	<div class="container__item container_developing__item"><span class="container__headline-text">Developing story</span></div>
	<div class="container__item container_lead-plus-headlines-with-images__item"><span class="container__headline-text">Across coverage</span></div>
	<div class="container__item container_grid-3__item"><a class="container__link" href="/main-b"><span class="container__headline-text">Main B</span></a></div>`
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse("https://www.cnn.com/")
	res, err := (&luaEngine{}).Extract(doc, u, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, card := range res.Cards {
		titles = append(titles, card.Title)
	}
	if strings.Join(titles, "|") != "Main A|Main B" {
		t.Fatalf("CNN cards = %#v", titles)
	}
}

func TestValidateResult(t *testing.T) {
	res := &PageResult{Type: PageTypeIndex, Cards: []StoryCard{{Title: "One"}, {Title: "Two"}}}
	if issues := validateResult(res, map[string]any{"min_cards": 3}); len(issues) == 0 {
		t.Fatal("expected a min_cards issue")
	}
	res.Cards = append(res.Cards, StoryCard{Title: "Newsletter signup"})
	issues := validateResult(res, map[string]any{
		"min_cards":     1,
		"promo_markers": []any{"newsletter"},
	})
	if !strings.Contains(strings.Join(issues, " "), "promo") {
		t.Fatalf("expected a promo issue, got %#v", issues)
	}
	if issues := validateResult(res, map[string]any{"min_cards": 1}); len(issues) != 0 {
		t.Fatalf("unexpected issues: %#v", issues)
	}
}
