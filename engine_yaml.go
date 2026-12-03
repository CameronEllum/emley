package main

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/PuerkitoBio/goquery"
)

// yamlEngine is a stateless Reformatter driven by declarative CSS-selector
// configuration (the frontpage/article sections of a site's YAML recipe).
type yamlEngine struct{}

// Compile-time check that yamlEngine satisfies Reformatter.
var _ Reformatter = (*yamlEngine)(nil)

// Extract dispatches to frontpage (index) or article extraction based on the
// selectors present in config, falling back to whichever section matches the
// fetched document.
func (y *yamlEngine) Extract(doc *goquery.Document, targetURL *url.URL, config map[string]any) (*PageResult, error) {
	if doc == nil {
		return nil, fmt.Errorf("yaml engine: no yaml recipe section matched for %s (nil document)", yamlTargetString(targetURL))
	}

	siteName := yamlString(config, "name")
	result := &PageResult{
		SiteName:  siteName,
		SourceURL: yamlTargetString(targetURL),
		Template:  yamlString(config, "template"),
	}

	fp, hasFP := config["frontpage"].(map[string]any)
	art, hasArt := config["article"].(map[string]any)

	// Gallery posts (image stacks separate from the article body) take
	// precedence when the recipe's gallery container matches.
	if gal, ok := extractYAMLGallery(doc, targetURL, config, result); ok {
		return gal, nil
	}

	// Article mode takes precedence when its container exists in the document
	// AND (if configured) the article title and byline selectors both match.
	// Generic containers like "main" or a section header <h1> also exist on
	// front/section pages, so the byline is the reliable discriminator.
	if hasArt {
		contentContainer := strings.TrimSpace(yamlString(art, "content_container"))
		titleSelector := strings.TrimSpace(yamlString(art, "title_selector"))
		bylineSelector := strings.TrimSpace(yamlString(art, "byline_selector"))
		titleMatches := titleSelector == "" || doc.Find(titleSelector).Length() > 0
		bylineMatches := bylineSelector == "" || doc.Find(bylineSelector).Length() > 0
		if contentContainer != "" && titleMatches && bylineMatches && doc.Find(contentContainer).Length() > 0 {
			y.extractArticle(doc, targetURL, result, art, contentContainer)
			return result, nil
		}
	}

	if hasFP {
		cardSelector := strings.TrimSpace(yamlString(fp, "card_selector"))
		if cardSelector != "" {
			y.extractIndex(doc, targetURL, result, fp, cardSelector, siteName)
			return result, nil
		}
	}

	return nil, fmt.Errorf("yaml engine: no yaml recipe section matched for %s", yamlTargetString(targetURL))
}

// extractIndex collects story cards from a section/front page.
func (y *yamlEngine) extractIndex(doc *goquery.Document, targetURL *url.URL, result *PageResult, fp map[string]any, cardSelector, siteName string) {
	titleSelector := strings.TrimSpace(yamlString(fp, "title_selector"))
	linkSelector := strings.TrimSpace(yamlString(fp, "link_selector"))
	imageSelector := strings.TrimSpace(yamlString(fp, "image_selector"))
	snippetSelector := strings.TrimSpace(yamlString(fp, "snippet_selector"))
	scopeSelector := strings.TrimSpace(yamlString(fp, "scope_selector"))
	excludeSelectors := yamlSelectorList(fp, "exclude_selectors")

	var ignore []string
	if list, ok := fp["ignore_url_substrings"].([]any); ok {
		for _, item := range list {
			if s, ok := item.(string); ok && s != "" {
				ignore = append(ignore, s)
			}
		}
	}

	excluded := func(s *goquery.Selection) bool {
		for _, sel := range excludeSelectors {
			if s.Closest(sel).Length() > 0 {
				return true
			}
		}
		return false
	}

	seen := make(map[string]bool)
	var cards []StoryCard

	addCards := func(selection *goquery.Selection) {
		selection.Each(func(_ int, s *goquery.Selection) {
			if excluded(s) {
				return
			}
			title := ""
			if titleSelector != "" {
				title = strings.TrimSpace(s.Find(titleSelector).First().Text())
			}

			hrefRaw := ""
			if linkSelector != "" {
				if attr, ok := s.Find(linkSelector).First().Attr("href"); ok {
					hrefRaw = strings.TrimSpace(attr)
				}
			}
			if hrefRaw == "" {
				// The card element itself may be the anchor (EW, CBC cards).
				if attr, ok := s.Attr("href"); ok {
					hrefRaw = strings.TrimSpace(attr)
				}
			}
			if hrefRaw == "" {
				// Or the link may sit inside a non-anchor card container (CBC lead).
				if attr, ok := s.Find("a[href]").First().Attr("href"); ok {
					hrefRaw = strings.TrimSpace(attr)
				}
			}

			if title == "" || hrefRaw == "" {
				return
			}

			href := resolveURL(targetURL, hrefRaw)
			for _, sub := range ignore {
				if strings.Contains(href, sub) {
					return
				}
			}
			if seen[href] {
				return
			}
			seen[href] = true

			image := ""
			if imageSelector != "" {
				image = resolveURL(targetURL, yamlImageSource(s.Find(imageSelector).First()))
			}

			snippet := ""
			if snippetSelector != "" {
				snippet = strings.TrimSpace(s.Find(snippetSelector).First().Text())
			}

			cards = append(cards, StoryCard{
				Title:    title,
				Href:     viewURL(href),
				Image:    image,
				Snippet:  snippet,
				Category: "",
			})
		})
	}

	// scope_selector narrows the whole extraction to the main content region;
	// exclude_selectors removes sidebar/promo modules inside it.
	scope := doc.Selection
	if scopeSelector != "" {
		scope = doc.Find(scopeSelector)
		if scope.Length() == 0 {
			result.Type = PageTypeIndex
			result.Cards = nil
			return
		}
	}

	// Cards matching priority_selector are collected first (e.g. the news lead
	// container) so the hero starts with the site's main stories; the broad
	// card_selector then adds the remaining cards (deduped by URL).
	if prioritySelector := strings.TrimSpace(yamlString(fp, "priority_selector")); prioritySelector != "" {
		addCards(scope.Find(prioritySelector))
	}
	addCards(scope.Find(cardSelector))

	result.Type = PageTypeIndex
	if siteName != "" {
		result.Title = siteName + " Front Page"
	} else {
		result.Title = yamlTargetHost(targetURL)
	}
	result.Cards = cards
	result.Blocks = nil
}

// extractArticle collects headline, byline and body blocks from an article.
func (y *yamlEngine) extractArticle(doc *goquery.Document, targetURL *url.URL, result *PageResult, art map[string]any, contentContainer string) {
	if removeSelectors := strings.TrimSpace(yamlString(art, "remove_selectors")); removeSelectors != "" {
		doc.Find(removeSelectors).Remove()
	}

	title := ""
	if titleSelector := strings.TrimSpace(yamlString(art, "title_selector")); titleSelector != "" {
		title = strings.TrimSpace(doc.Find(titleSelector).First().Text())
	}

	byline := ""
	if bylineSelector := strings.TrimSpace(yamlString(art, "byline_selector")); bylineSelector != "" {
		byline = strings.TrimSpace(doc.Find(bylineSelector).First().Text())
	}
	// A structured byline block (time + author names/roles) overrides the raw
	// container text, which often includes share/save buttons and no spacing.
	if spec := cfgMap(art, "byline"); spec != nil {
		if formatted := formatByline(doc, spec); formatted != "" {
			byline = formatted
		}
	}

	scope := doc.Selection
	if contentContainer != "" {
		scope = doc.Find(contentContainer)
	}

	var blocks []ContentBlock
	if blockSelectors := strings.TrimSpace(yamlString(art, "block_selectors")); blockSelectors != "" {
		scope.Find(blockSelectors).Each(func(_ int, el *goquery.Selection) {
			tag := goquery.NodeName(el)
			if tag == "img" {
				imageURL := resolveURL(targetURL, yamlImageSource(el))
				if imageURL != "" {
					blocks = append(blocks, ContentBlock{Type: "image", ImageURL: imageURL})
				}
				return
			}

			text := strings.TrimSpace(el.Text())
			if text == "" {
				return
			}

			switch tag {
			case "h1", "h2", "h3", "h4", "h5", "h6":
				blocks = append(blocks, ContentBlock{Type: "subheading", Text: text})
			default:
				blocks = append(blocks, ContentBlock{Type: "text", Text: text})
			}
		})
	}

	result.Type = PageTypeArticle
	result.Title = title
	result.Byline = byline
	result.Blocks = blocks
	result.Cards = nil
}

// formatByline builds a clean "age · Name, Role and Name, Role" byline from a
// recipe's byline block: time_selector, name_selector, role_selector and an
// optional separator.
func formatByline(doc *goquery.Document, spec map[string]any) string {
	timeText := ""
	if sel := strings.TrimSpace(yamlString(spec, "time_selector")); sel != "" {
		timeText = strings.TrimSpace(doc.Find(sel).First().Text())
	}

	var names, roles []string
	if sel := strings.TrimSpace(yamlString(spec, "name_selector")); sel != "" {
		doc.Find(sel).Each(func(_ int, s *goquery.Selection) {
			if t := strings.TrimSpace(s.Text()); t != "" {
				names = append(names, t)
			}
		})
	}
	if sel := strings.TrimSpace(yamlString(spec, "role_selector")); sel != "" {
		doc.Find(sel).Each(func(_ int, s *goquery.Selection) {
			if t := strings.TrimSpace(s.Text()); t != "" {
				roles = append(roles, t)
			}
		})
	}

	authors := make([]string, 0, len(names))
	for i, name := range names {
		if i < len(roles) && roles[i] != "" {
			authors = append(authors, name+", "+roles[i])
		} else {
			authors = append(authors, name)
		}
	}

	var parts []string
	if timeText != "" {
		parts = append(parts, timeText)
	}
	if len(authors) > 0 {
		parts = append(parts, joinAuthors(authors))
	}
	sep := yamlString(spec, "separator")
	if strings.TrimSpace(sep) == "" {
		sep = " · "
	}
	return strings.Join(parts, sep)
}

func joinAuthors(authors []string) string {
	switch len(authors) {
	case 0:
		return ""
	case 1:
		return authors[0]
	case 2:
		return authors[0] + " and " + authors[1]
	default:
		return strings.Join(authors[:len(authors)-1], ", ") + " and " + authors[len(authors)-1]
	}
}

// extractYAMLGallery builds a gallery page when the recipe's gallery container
// matches and contains enough images.
func extractYAMLGallery(doc *goquery.Document, target *url.URL, cfg map[string]any, base *PageResult) (*PageResult, bool) {
	g := cfgMap(cfg, "gallery")
	if g == nil {
		return nil, false
	}
	container := strings.TrimSpace(yamlString(g, "container"))
	linkSel := strings.TrimSpace(yamlString(g, "link_selector"))
	if container == "" && linkSel == "" {
		return nil, false
	}

	// Don't turn a normal article into a gallery: only use gallery mode when
	// the article body is thin (gallery posts have little or no prose).
	maxChars := 1500
	if n := intValue(g["max_article_chars"]); n > 0 {
		maxChars = n
	}
	if art := cfgMap(cfg, "article"); art != nil {
		if cc := strings.TrimSpace(yamlString(art, "content_container")); cc != "" {
			if body := doc.Find(cc).First(); body.Length() > 0 {
				if len(strings.TrimSpace(body.Text())) > maxChars {
					return nil, false
				}
			}
		}
	}

	imgSel := strings.TrimSpace(yamlString(g, "image_selector"))
	if imgSel == "" {
		imgSel = "img"
	}
	minImages := 3
	if n := intValue(g["min_images"]); n > 0 {
		minImages = n
	}
	captionSel := strings.TrimSpace(yamlString(g, "caption_selector"))

	var images []GalleryImage
	seenImages := map[string]bool{}
	collect := func(scope *goquery.Selection, base *url.URL) {
		scope.Find(imgSel).Each(func(_ int, el *goquery.Selection) {
			src := resolveURL(base, yamlImageSource(el))
			if src == "" || seenImages[src] {
				return
			}
			seenImages[src] = true
			caption := ""
			if captionSel != "" {
				if c := el.Parent().Find(captionSel).First(); c.Length() > 0 {
					caption = strings.TrimSpace(c.Text())
				}
			}
			images = append(images, GalleryImage{URL: src, Caption: caption})
		})
	}

	if container != "" {
		if scope := doc.Find(container); scope.Length() > 0 {
			collect(scope, target)
		}
	}

	// Paginated gallery: follow the gallery link from the post and then the
	// "next" link, collecting one or more images per page.
	if len(images) == 0 && linkSel != "" {
		start := ""
		if a := doc.Find(linkSel).First(); a.Length() > 0 {
			if href, ok := a.Attr("href"); ok {
				start = resolveURL(target, href)
			}
		}
		maxImages := 30
		if n := intValue(g["max_images"]); n > 0 {
			maxImages = n
		}
		nextSel := strings.TrimSpace(yamlString(g, "next_selector"))
		prevSel := strings.TrimSpace(yamlString(g, "prev_selector"))
		visited := map[string]bool{}
		queue := []string{start}

		for len(queue) > 0 && len(images) < maxImages {
			batch := queue
			queue = nil
			if len(batch) > 6 {
				batch = batch[:6]
			}

			type pageResult struct {
				url string
				doc *goquery.Document
				err error
			}
			results := make(chan pageResult, len(batch))
			var wg sync.WaitGroup
			for _, pageURL := range batch {
				if pageURL == "" || visited[pageURL] {
					continue
				}
				visited[pageURL] = true
				wg.Add(1)
				go func(u string) {
					defer wg.Done()
					doc, err := fetchURL(u)
					results <- pageResult{url: u, doc: doc, err: err}
				}(pageURL)
			}
			wg.Wait()
			close(results)

			for r := range results {
				if r.err != nil || r.doc == nil {
					continue
				}
				base, err := url.Parse(r.url)
				if err != nil {
					continue
				}
				collect(r.doc.Selection, base)

				for _, sel := range []string{nextSel, prevSel} {
					if sel == "" {
						continue
					}
					if a := r.doc.Find(sel).First(); a.Length() > 0 {
						if href, ok := a.Attr("href"); ok {
							if next := resolveURL(base, href); next != "" && !visited[next] {
								queue = append(queue, next)
							}
						}
					}
				}
			}
		}
	}

	if len(images) < minImages {
		return nil, false
	}

	// Keep any article prose on gallery posts (intro/description) so the page
	// doesn't lose its text.
	var textBlocks []ContentBlock
	if art := cfgMap(cfg, "article"); art != nil {
		if cc := strings.TrimSpace(yamlString(art, "content_container")); cc != "" {
			if scope := doc.Find(cc); scope.Length() > 0 {
				if blockSel := strings.TrimSpace(yamlString(art, "block_selectors")); blockSel != "" {
					scope.Find(blockSel).Each(func(_ int, el *goquery.Selection) {
						if goquery.NodeName(el) == "img" {
							return
						}
						text := strings.TrimSpace(el.Text())
						if text == "" {
							return
						}
						switch goquery.NodeName(el) {
						case "h1", "h2", "h3", "h4", "h5", "h6":
							textBlocks = append(textBlocks, ContentBlock{Type: "subheading", Text: text})
						default:
							textBlocks = append(textBlocks, ContentBlock{Type: "text", Text: text})
						}
					})
				}
			}
		}
	}

	// Reuse the article selectors for title/byline when present.
	title, byline := "", ""
	if art := cfgMap(cfg, "article"); art != nil {
		if sel := strings.TrimSpace(yamlString(art, "title_selector")); sel != "" {
			title = strings.TrimSpace(doc.Find(sel).First().Text())
		}
		if sel := strings.TrimSpace(yamlString(art, "byline_selector")); sel != "" {
			byline = strings.TrimSpace(doc.Find(sel).First().Text())
		}
		if spec := cfgMap(art, "byline"); spec != nil {
			if formatted := formatByline(doc, spec); formatted != "" {
				byline = formatted
			}
		}
	}

	result := *base
	result.Type = PageTypeGallery
	result.Title = title
	result.Byline = byline
	result.Gallery = images
	result.Blocks = textBlocks
	result.Cards = nil
	return &result, true
}

func intValue(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}

// yamlString returns the string value stored under key, or "" when the key is
// missing or not a string.
func yamlString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return s
}

// yamlSelectorList accepts either a YAML list of selectors or a
// comma-separated string.
func yamlSelectorList(m map[string]any, key string) []string {
	var out []string
	add := func(s string) {
		for _, part := range strings.Split(s, ",") {
			if p := strings.TrimSpace(part); p != "" {
				out = append(out, p)
			}
		}
	}
	if s, ok := m[key].(string); ok {
		add(s)
	}
	for _, item := range cfgList(m, key) {
		if s, ok := item.(string); ok {
			add(s)
		}
	}
	return out
}

// yamlImageSource returns the best available source for an image element,
// preferring lazy-loading attributes over the plain src attribute.
func yamlImageSource(sel *goquery.Selection) string {
	if sel == nil || sel.Length() == 0 {
		return ""
	}
	for _, attr := range []string{"data-src", "data-src-large", "data-lazy-src"} {
		if v := strings.TrimSpace(sel.AttrOr(attr, "")); v != "" {
			return v
		}
	}
	if v := strings.TrimSpace(sel.AttrOr("srcset", "")); v != "" {
		if u := pickSrcset(v); u != "" {
			return u
		}
	}
	if src := strings.TrimSpace(sel.AttrOr("src", "")); src != "" && !strings.HasPrefix(strings.ToLower(src), "data:") {
		return src
	}
	return ""
}

// pickSrcset chooses a reasonable candidate from a srcset value: the smallest
// candidate at least 800px wide, else the largest available. URLs may contain
// commas (e.g. CBC's /ais/<uuid>,<timestamp>/ paths), so candidates are parsed
// by their "<url> <width>w" shape rather than by splitting on commas.
func pickSrcset(srcset string) string {
	matches := srcsetCandidate.FindAllStringSubmatch(srcset, -1)
	type candidate struct {
		url   string
		width int
	}
	var candidates []candidate
	for _, m := range matches {
		url := strings.Trim(m[1], ",")
		if url == "" {
			continue
		}
		width, _ := strconv.Atoi(m[2])
		candidates = append(candidates, candidate{url: url, width: width})
	}
	if len(candidates) == 0 {
		fields := strings.Fields(strings.TrimSpace(srcset))
		if len(fields) > 0 {
			return strings.Trim(fields[0], ",")
		}
		return ""
	}

	const target = 800
	best := candidate{}
	for _, c := range candidates {
		if c.width >= target && (best.url == "" || c.width < best.width) {
			best = c
		}
	}
	if best.url == "" {
		for _, c := range candidates {
			if c.width > best.width {
				best = c
			}
		}
	}
	return best.url
}

var srcsetCandidate = regexp.MustCompile(`(\S+)\s+(\d+)w`)

// yamlTargetString returns targetURL as a string, or "" when it is nil.
func yamlTargetString(targetURL *url.URL) string {
	if targetURL == nil {
		return ""
	}
	return targetURL.String()
}

// yamlTargetHost returns targetURL's host, or "" when it is nil.
func yamlTargetHost(targetURL *url.URL) string {
	if targetURL == nil {
		return ""
	}
	return targetURL.Host
}
