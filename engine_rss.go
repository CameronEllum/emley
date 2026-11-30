package main

import (
	"encoding/xml"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

// rssEngine builds story cards from a site's RSS/Atom-style feed. It is used
// for sites whose front pages are client-rendered (the fetched document is an
// empty shell), e.g. The Globe and Mail.
type rssEngine struct{}

var _ Reformatter = (*rssEngine)(nil)

type rssFeed struct {
	Channel struct {
		Title string    `xml:"title"`
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
}

type rssItem struct {
	Title       string     `xml:"title"`
	Link        string     `xml:"link"`
	Description string     `xml:"description"`
	Encoded     string     `xml:"encoded"`
	Media       []rssMedia `xml:"content"`
	Enclosures  []rssMedia `xml:"enclosure"`
}

type rssMedia struct {
	URL  string `xml:"url,attr"`
	Type string `xml:"type,attr"`
}

var tagPattern = regexp.MustCompile(`(?s)<[^>]*>`)

func (r *rssEngine) Extract(doc *goquery.Document, target *url.URL, cfg map[string]any) (*PageResult, error) {
	feedURL := strings.TrimSpace(cfgString(cfg, "feed"))
	if feedURL == "" {
		return nil, fmt.Errorf("rss: no feed configured")
	}
	if target != nil && isArticleURL(target, cfg) {
		// Article pages are handled by the readability/archive path.
		return nil, fmt.Errorf("rss: %s is an article page, not a feed page", target)
	}

	feed, err := fetchFeed(feedURL)
	if err != nil {
		return nil, err
	}

	var cards []StoryCard
	for _, item := range feed.Channel.Items {
		title := strings.TrimSpace(item.Title)
		link := strings.TrimSpace(item.Link)
		if title == "" || link == "" {
			continue
		}
		cards = append(cards, StoryCard{
			Title:   title,
			Href:    viewURL(link),
			Image:   feedImage(item),
			Snippet: feedSnippet(item),
		})
	}
	if len(cards) == 0 {
		return nil, fmt.Errorf("rss: no usable items in %s", feedURL)
	}

	siteName := strings.TrimSpace(cfgString(cfg, "name"))
	title := strings.TrimSpace(feed.Channel.Title)
	if title == "" {
		title = siteName
	}
	source := feedURL
	if target != nil {
		source = target.String()
	}
	return &PageResult{
		Type:      PageTypeIndex,
		SiteName:  siteName,
		SourceURL: source,
		Title:     title,
		Cards:     cards,
	}, nil
}

// isArticleURL reports whether target looks like an article (so RSS should not
// answer for it). Patterns come from article_path_substrings, defaulting to
// "/article-".
func isArticleURL(target *url.URL, cfg map[string]any) bool {
	patterns := cfgStrings(cfg, "article_path_substrings")
	if len(patterns) == 0 {
		patterns = []string{"/article-"}
	}
	path := strings.ToLower(target.Path)
	for _, p := range patterns {
		if p != "" && strings.Contains(path, strings.ToLower(p)) {
			return true
		}
	}
	return false
}

// articleDatePathRe matches date-based article URLs such as
// /world/2026/nov/30/slug and /2026/11/30/slug (Guardian, WordPress, etc.).
var articleDatePathRe = regexp.MustCompile(`/(?:19|20)\d{2}/(?:[a-z]{3,9}|\d{1,2})/\d{1,2}(?:/|$)`)

// looksLikeArticleURL catches article URLs that returned an index/front page
// (moved, paywalled or not found) so the gateway does not silently render the
// provider dashboard under an article link.
func looksLikeArticleURL(target *url.URL, cfg map[string]any) bool {
	if target == nil {
		return false
	}
	if isArticleURL(target, cfg) {
		return true
	}
	return articleDatePathRe.MatchString(strings.ToLower(target.Path))
}

func fetchFeed(feedURL string) (*rssFeed, error) {
	req, err := http.NewRequest(http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "application/rss+xml,application/xml;q=0.9,*/*;q=0.8")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	limitBody(resp)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("feed %s: unexpected status %s", feedURL, resp.Status)
	}

	var feed rssFeed
	if err := xml.NewDecoder(resp.Body).Decode(&feed); err != nil {
		return nil, fmt.Errorf("feed %s: %w", feedURL, err)
	}
	return &feed, nil
}

// feedImage picks the best image for an item: media:content, then enclosure,
// then the first <img> embedded in content:encoded or the description.
func feedImage(item rssItem) string {
	for _, media := range item.Media {
		if media.URL != "" && (media.Type == "" || strings.HasPrefix(media.Type, "image/")) {
			return media.URL
		}
	}
	for _, enc := range item.Enclosures {
		if enc.URL != "" && (enc.Type == "" || strings.HasPrefix(enc.Type, "image/")) {
			return enc.URL
		}
	}
	for _, raw := range []string{item.Encoded, item.Description} {
		if m := regexp.MustCompile(`<img[^>]+src="([^"]+)"`).FindStringSubmatch(raw); m != nil {
			return html.UnescapeString(m[1])
		}
	}
	return ""
}

func feedSnippet(item rssItem) string {
	text := strings.TrimSpace(stripHTML(item.Description))
	if text == "" {
		text = strings.TrimSpace(stripHTML(item.Encoded))
	}
	if len(text) > 300 {
		text = text[:300] + "…"
	}
	return text
}

func stripHTML(raw string) string {
	s := tagPattern.ReplaceAllString(raw, " ")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}
