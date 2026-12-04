package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
	"gopkg.in/yaml.v3"
)

// siteLink is a brand entry: one configured site (for the home list and the
// dashboard's top bar) or, for single-site pages, the site being viewed.
type siteLink struct {
	Name     string
	Key      string // configured hostname, used for drag ordering
	Href     string
	Logo     string        // resolved logo image URL (optional)
	LogoHTML template.HTML // sanitized inline SVG logo (optional)
	Text     string        // wordmark text
	Color    string        // brand colour, used for the wordmark and the top-bar gradient
	Private  bool          // private provider (localhost / permitted devices only)
	Health   healthView    // localhost recipe-health indicator (optional)
}

// sectionGroup is one news section (World, Politics, ...) on the dashboard.
type sectionGroup struct {
	Section string
	Cards   []StoryCard
	Err     string
}

// siteBlock is one site's block on the dashboard: a masthead plus its top
// stories, more top stories, and per-section story grids.
type siteBlock struct {
	Key      string
	Name     string
	Home     string // gateway link to the provider's own dashboard
	Logo     string
	LogoHTML template.HTML
	Text     string
	Color    string
	Hero     []StoryCard
	More     []StoryCard
	Sections []sectionGroup
	Err      string
	Health   healthView
}

// templateData is the single view model handed to every template.
type templateData struct {
	Mode            string // "home" | "dashboard" | "index" | "article" | "error"
	Title           string
	SiteName        string
	SourceURL       string
	Byline          string
	Cards           []StoryCard      // main story grid (live stories removed)
	Blocks          []ContentBlock   // article body
	RawHTML         template.HTML    // sanitized go-readability fallback
	Gallery         []GalleryImage   // gallery mode
	FetchedFrom     string           // archive badge text (optional)
	Sites           []siteLink       // home mode: configured sites
	Brand           siteLink         // single-site pages (and home)
	Brands          []siteLink       // dashboard mode: one entry per site
	Groups          []siteBlock      // dashboard mode: per-site blocks
	Live            []StoryCard      // live stories for the wide bar
	LiveMode        string           // "bar" | "hide"
	Error           string           // error mode
	Gateway         string           // gateway title from settings.yaml
	Favicon         string           // per-page favicon URL (forwarded from the provider)
	IsLocal         bool             // request came from this computer (shows admin controls)
	Devices         []deviceView     // devices mode
	PendingDevices  int              // local only: devices awaiting approval
	PendingRequests int              // local only: provider requests awaiting action
	ConnectURLs     []string         // devices mode: LAN URLs other devices can use
	LocalURL        string           // devices mode: localhost admin URL
	Requests        []requestView    // provider requests
	Saved           []savedEntryView // saved mode: this device's saved list
	SavedID         string           // saved mode: record being viewed
	Stats           statsPageData    // stats mode: visit counts and charts
	Host            string           // provider host for health lookups
	Health          healthView       // localhost health indicator
	Date            string           // dashboard: today's date label
	Themes          []themeInfo      // available themes (from themes/*.css)
	DefaultTheme    string           // gateway.default_theme from settings.yaml
}

const (
	recipesDir   = "recipes"
	templatesDir = "templates"
	baseTemplate = "base.html"
	liveCookie   = "gw_live"
)

// cacheTTL is set from settings.yaml at startup.
var cacheTTL = 3 * time.Minute

// httpClient is shared by every outbound fetch.
var httpClient = newSafeClient()

// registry maps a recipe's "type" to its extraction engine.
var registry = NewEngineRegistry()

// fallback handles any site without a usable recipe.
var fallback = &fallbackEngine{}

// cache holds extraction results for cacheTTL.
var cache = newTTLCache()

func main() {
	settings := loadSettings()
	cacheTTL = settings.cacheTTL()
	initVisits()

	registry.Register("yaml", &yamlEngine{})
	registry.Register("lua", &luaEngine{})
	registry.Register("rss", &rssEngine{})

	mux := http.NewServeMux()
	mux.HandleFunc("/", handleHome)
	mux.HandleFunc("/dashboard", handleDashboard)
	mux.HandleFunc("/view", handleView)
	mux.HandleFunc("/stats", handleStats)
	mux.HandleFunc("/saved", handleSavedPage)
	mux.HandleFunc("/saved/view", handleSavedView)
	mux.HandleFunc("/saved/assets/", handleSavedAsset)
	mux.HandleFunc("/api/saved", handleSavedAPI)
	mux.HandleFunc("/manifest.webmanifest", handleManifest)
	mux.HandleFunc("/sw.js", handleServiceWorker)
	mux.HandleFunc("/themes.css", handleThemesCSS)
	mux.HandleFunc("/api/recipes/check", handleRecipeCheck)
	mux.HandleFunc("/api/quit", handleQuit)
	mux.HandleFunc("/api/fix-recipe", handleFixRecipe)
	mux.HandleFunc("/devices", handleDevicesPage)
	mux.HandleFunc("/api/devices", handleDevicesAPI)
	mux.HandleFunc("/api/devices/pending", handleDevicesPendingAPI)
	mux.HandleFunc("/requests", handleRequestsPage)
	mux.HandleFunc("/api/provider-request", handleProviderRequestSubmit)
	mux.HandleFunc("/api/provider-request/action", handleProviderRequestAction)

	staticFiles := http.StripPrefix("/static/", http.FileServer(http.Dir("static")))
	mux.Handle("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		staticFiles.ServeHTTP(w, r)
	}))

	log.Printf("news-gateway listening on http://localhost:%d", settings.Gateway.Port)
	go startWarmer()
	log.Fatal(http.ListenAndServe(settings.listenAddr(), securityHeaders(accessGate(mux))))
}

// startWarmer refreshes providers on a staggered background loop. Each pass
// walks the recipe list one site at a time, pauses between sites, records
// extraction health, then sleeps for the cache TTL. Pages are served from the
// cache in the meantime (stale-while-revalidate), so requests stay instant.
func startWarmer() {
	if !loadSettings().Warm.Enabled {
		return
	}
	time.Sleep(800 * time.Millisecond)
	for {
		warmSites()
		interval := loadSettings().cacheTTL()
		if interval < time.Minute {
			interval = time.Minute
		}
		time.Sleep(interval)
	}
}

// warmSites fetches configured providers one at a time (politely staggered) so
// logos, dashboard data and health status stay current without blocking reads.
func warmSites() {
	sites, err := loadSites()
	if err != nil {
		return
	}
	settings := loadSettings()
	stagger := time.Duration(settings.Warm.StaggerSeconds) * time.Second
	for _, host := range sortedHosts(sites) {
		target, err := url.Parse(homeURL(host, sites[host]))
		if err != nil {
			continue
		}
		res, ferr := getPage(target, true, false)
		var issues []string
		if ferr == nil {
			issues = validateResult(res, sites[host])
		}
		health.record(host, res, ferr, issues)
		if stagger > 0 {
			time.Sleep(stagger)
		}
	}
}

// handleQuit stops the gateway: the browser gets a response first, then the
// process exits shortly after so the tab can show a "stopped" message.
func handleQuit(w http.ResponseWriter, r *http.Request) {
	if !requireLocalAPI(w, r) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"shutting_down"}`))
	go func() {
		time.Sleep(300 * time.Millisecond)
		os.Exit(0)
	}()
}

// isLocalRequest reports whether the request came from the loopback interface.
func isLocalRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// handleFixRecipe starts an opencode session (configured in settings.yaml)
// with a prompt describing the page the user wants fixed.
func handleFixRecipe(w http.ResponseWriter, r *http.Request) {
	if !requireLocalAPI(w, r) {
		return
	}

	var body struct {
		Page   string `json:"page"`
		Target string `json:"target"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body)

	settings := loadSettings()
	prompt := buildFixPrompt(settings, body.Page, body.Target)

	if settings.FixRecipe.DryRun {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "dry_run", "prompt": prompt})
		return
	}

	args := append(append([]string{}, settings.FixRecipe.Args...), prompt)
	cmd := exec.Command(settings.FixRecipe.Command, args...)
	if wd, err := os.Getwd(); err == nil {
		cmd.Dir = wd
	}
	if err := cmd.Start(); err != nil {
		http.Error(w, "could not start opencode: "+err.Error(), http.StatusInternalServerError)
		return
	}
	go func() { _ = cmd.Wait() }()

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"started"}`))
}

// buildFixPrompt fills the hot-reloadable prompt template from settings.yaml.
func buildFixPrompt(settings *Settings, page, target string) string {
	host, site, engine, recipe, pageType := "", "", "", "recipes/*.yaml", "unknown"
	if u, err := url.Parse(target); err == nil && u.Host != "" {
		host = u.Host
		if sites, err := loadSites(); err == nil {
			if cfg, ok := sites[u.Host]; ok {
				site = siteName(u.Host, cfg)
				engine = cfgString(cfg, "type")
				if script := strings.TrimSpace(cfgString(cfg, "script")); script != "" {
					recipe = script
				} else if file := recipeFileFor(u.Host); file != "" {
					recipe = file
				}
			}
		}
		if res, ok := cache.Get(target); ok {
			pageType = string(res.Type)
		}
	}
	if site == "" {
		site = host
	}
	if page == "" {
		page = "/"
	}

	project := ""
	if wd, err := os.Getwd(); err == nil {
		project = wd
	}

	replacer := strings.NewReplacer(
		"{project}", project,
		"{page}", page,
		"{target}", target,
		"{site}", site,
		"{host}", host,
		"{engine}", engine,
		"{recipe}", recipe,
		"{type}", pageType,
		"{date}", time.Now().Format("2006-01-02"),
	)
	return replacer.Replace(settings.FixRecipe.Prompt)
}

// loadSites reads every YAML file in recipes/ (each may define one or many
// sites) and merges them by hostname, so recipes can be split per site or
// grouped however you like.
func loadSites() (map[string]map[string]any, error) {
	files := recipeFiles()
	if len(files) == 0 {
		return nil, fmt.Errorf("no recipe files found in %s/", recipesDir)
	}

	merged := make(map[string]map[string]any)
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		var parsed struct {
			Sites map[string]map[string]any `yaml:"sites"`
		}
		if err := yaml.Unmarshal(raw, &parsed); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		for host, cfg := range parsed.Sites {
			merged[host] = cfg
		}
	}
	if len(merged) == 0 {
		return nil, fmt.Errorf("no sites defined in %s/", recipesDir)
	}
	return merged, nil
}

// recipeFiles lists the recipe YAML files in deterministic order. Public
// recipes live in recipes/; private recipes live in recipes/private/ (which is
// gitignored) and are loaded last so they can override a public entry.
func recipeFiles() []string {
	var public, private []string
	for _, pattern := range []string{"*.yaml", "*.yml"} {
		if matches, err := filepath.Glob(filepath.Join(recipesDir, pattern)); err == nil {
			public = append(public, matches...)
		}
		if matches, err := filepath.Glob(filepath.Join(recipesDir, "private", pattern)); err == nil {
			private = append(private, matches...)
		}
	}
	sort.Strings(public)
	sort.Strings(private)
	return append(public, private...)
}

// recipeFileFor returns the YAML file that defines host, for prompts/tooling.
func recipeFileFor(host string) string {
	for _, path := range recipeFiles() {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var parsed struct {
			Sites map[string]map[string]any `yaml:"sites"`
		}
		if yaml.Unmarshal(raw, &parsed) != nil {
			continue
		}
		if _, ok := parsed.Sites[host]; ok {
			return path
		}
	}
	return ""
}

// --- small typed accessors for the loosely-typed recipe maps ---

func cfgString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return v
}

func cfgMap(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	v, _ := m[key].(map[string]any)
	return v
}

func cfgList(m map[string]any, key string) []any {
	if m == nil {
		return nil
	}
	v, _ := m[key].([]any)
	return v
}

func cfgStrings(m map[string]any, key string) []string {
	var out []string
	for _, v := range cfgList(m, key) {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func cfgInt(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	return 0
}

func cfgBool(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	v, _ := m[key].(bool)
	return v
}

func siteName(host string, cfg map[string]any) string {
	if name := strings.TrimSpace(cfgString(cfg, "name")); name != "" {
		return name
	}
	return host
}

// homeURL returns the site page used for links and dashboard fetches.
func homeURL(host string, cfg map[string]any) string {
	if home := strings.TrimSpace(cfgString(cfg, "home")); home != "" {
		return home
	}
	return "https://" + host + "/"
}

func sortedHosts(sites map[string]map[string]any) []string {
	hosts := make([]string, 0, len(sites))
	for host := range sites {
		hosts = append(hosts, host)
	}
	sort.Strings(hosts)
	return hosts
}

// brandTextColor returns the configured wordmark text and brand colour.
func brandTextColor(cfg map[string]any) (string, string) {
	text, color := "", "#1a1a1a"
	if lg := cfgMap(cfg, "logo"); lg != nil {
		if t := strings.TrimSpace(cfgString(lg, "text")); t != "" {
			text = t
		}
		if c := strings.TrimSpace(cfgString(lg, "color")); c != "" {
			color = c
		}
	}
	return text, color
}

// brandFromCfg builds the top-bar brand for a single-site page.
func brandFromCfg(name string, cfg map[string]any, logoURL string) siteLink {
	b := siteLink{Name: name, Text: name, Color: "#1a1a1a", Logo: logoURL}
	if text, color := brandTextColor(cfg); cfg != nil {
		if text != "" {
			b.Text = text
		}
		b.Color = color
	}
	return b
}

// logoImages resolves the site's logo from its recipe: a selector against the
// fetched document (an <img> src, or an inline <svg> mark), then a configured
// static URL. SVG marks are sanitized before being embedded in the page.
func logoImages(doc *goquery.Document, base *url.URL, cfg map[string]any) (string, template.HTML) {
	lg := cfgMap(cfg, "logo")
	if lg == nil {
		return "", ""
	}
	if sel := strings.TrimSpace(cfgString(lg, "selector")); sel != "" && doc != nil {
		el := doc.Find(sel).First()
		if el.Length() > 0 {
			if goquery.NodeName(el) == "svg" {
				// Some logos (CNN) ship fill="none" on the root, which children
				// inherit and render invisible.
				if fill, ok := el.Attr("fill"); ok && strings.EqualFold(strings.TrimSpace(fill), "none") {
					el.SetAttr("fill", "currentColor")
				}
				// Sprite-based logos (EW) reference a <symbol> via <use>; inline
				// the referenced content so the mark is self-contained.
				clone := el.Clone()
				inlineSVGSprites(clone, doc)
				if mark := sanitizeSVG(clone); mark != "" && hasDrawableSVG(string(mark)) {
					return "", mark
				}
			} else if src := yamlImageSource(el); src != "" {
				if resolved := resolveURL(base, src); resolved != "" {
					return resolved, ""
				}
			}
		}
	}
	return strings.TrimSpace(cfgString(lg, "url")), ""
}

// inlineSVGSprites replaces <use href="#id"> references inside an SVG with the
// referenced <symbol>/<g> content, so extracted logos render standalone.
func inlineSVGSprites(el *goquery.Selection, doc *goquery.Document) {
	el.Find("use").Each(func(_ int, u *goquery.Selection) {
		ref, _ := u.Attr("href")
		if ref == "" {
			ref, _ = u.Attr("xlink:href")
		}
		if !strings.HasPrefix(ref, "#") {
			return
		}
		sym := doc.Find(ref).First()
		if sym.Length() == 0 {
			return
		}
		if vb, ok := sym.Attr("viewBox"); ok {
			if _, has := el.Attr("viewBox"); !has {
				el.SetAttr("viewBox", vb)
			}
		}
		inner, err := sym.Html()
		if err != nil || strings.TrimSpace(inner) == "" {
			return
		}
		// Some sprites wrap the artwork in a nested <svg> with its own viewBox
		// (e.g. EW). Hoist that viewBox and its children so the mark scales.
		if nested := sym.ChildrenFiltered("svg").First(); nested.Length() > 0 {
			if vb, ok := nested.Attr("viewBox"); ok {
				if _, has := el.Attr("viewBox"); !has {
					el.SetAttr("viewBox", vb)
				}
			}
			if nestedInner, nerr := nested.Html(); nerr == nil && strings.TrimSpace(nestedInner) != "" {
				inner = nestedInner
			}
		}
		u.ReplaceWithHtml("<g>" + inner + "</g>")
	})
}

// hasDrawableSVG reports whether an SVG string contains drawable content.
func hasDrawableSVG(s string) bool {
	for _, tag := range []string{"<path", "<circle", "<rect", "<polygon", "<polyline", "<line", "<ellipse", "<text"} {
		if strings.Contains(s, tag) {
			return true
		}
	}
	return false
}

// sanitizeSVG clones an inline SVG, strips scripts/foreign content and event
// handler or javascript: attributes, and returns its outer HTML.
func sanitizeSVG(el *goquery.Selection) template.HTML {
	clone := el.Clone()
	clone.Find("script, foreignObject, iframe").Remove()
	clone.Find("*").AddBack().Each(func(_ int, s *goquery.Selection) {
		node := s.Get(0)
		if node == nil {
			return
		}
		attrs := node.Attr[:0]
		for _, attr := range node.Attr {
			key := strings.ToLower(attr.Key)
			if strings.HasPrefix(key, "on") {
				continue
			}
			if (key == "href" || key == "xlink:href") &&
				strings.HasPrefix(strings.ToLower(strings.TrimSpace(attr.Val)), "javascript:") {
				continue
			}
			attrs = append(attrs, attr)
		}
		node.Attr = attrs
	})
	out, err := goquery.OuterHtml(clone)
	if err != nil {
		return ""
	}
	return template.HTML(out)
}

// --- HTTP fetching ---

// fetchURL GETs raw with desktop browser headers and parses the HTML.
func fetchURL(raw string) (*goquery.Document, error) {
	req, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	limitBody(resp)

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %s", resp.Status)
	}
	doc, err := goquery.NewDocumentFromResponse(resp)
	if err != nil {
		return nil, err
	}
	return doc, nil
}

func fetchDocument(target *url.URL) (*goquery.Document, error) {
	if target == nil {
		return nil, fmt.Errorf("fetch: nil target URL")
	}
	doc, err := fetchURL(target.String())
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", target, err)
	}
	return doc, nil
}

// --- cache ---

type cacheEntry struct {
	result  *PageResult
	expires time.Time
}

type ttlCache struct {
	mu         sync.RWMutex
	entries    map[string]cacheEntry
	refreshing map[string]bool
}

func newTTLCache() *ttlCache {
	return &ttlCache{entries: make(map[string]cacheEntry), refreshing: make(map[string]bool)}
}

func (c *ttlCache) Get(key string) (*PageResult, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.entries[key]
	if !ok || time.Now().After(entry.expires) {
		return nil, false
	}
	return entry.result, true
}

func (c *ttlCache) Set(key string, res *PageResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = cacheEntry{result: res, expires: time.Now().Add(cacheTTL)}
}

// GetWithin returns a cached result even after its TTL, as long as it is no
// older than maxAge past expiry. Used to keep showing a provider when a live
// fetch fails (e.g. upstream 403).
func (c *ttlCache) GetWithin(key string, maxAge time.Duration) (*PageResult, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.entries[key]
	if !ok || time.Since(entry.expires) > maxAge {
		return nil, false
	}
	return entry.result, true
}

// GetStale returns an expired entry as long as it is no older than maxAge
// beyond its expiry (used for stale-while-revalidate serving).
func (c *ttlCache) GetStale(key string, maxAge time.Duration) (*PageResult, bool) {
	return c.GetWithin(key, maxAge)
}

// BeginRefresh marks key as being refreshed in the background, returning false
// when a refresh is already in flight.
func (c *ttlCache) BeginRefresh(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refreshing[key] {
		return false
	}
	c.refreshing[key] = true
	return true
}

func (c *ttlCache) EndRefresh(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.refreshing, key)
}

// --- errors ---

type pageError struct {
	status int
	msg    string
}

func (e *pageError) Error() string { return e.msg }

func statusFor(err error) int {
	if pe, ok := err.(*pageError); ok {
		return pe.status
	}
	return http.StatusInternalServerError
}

func shortErr(err error) string {
	s := err.Error()
	if len(s) > 220 {
		s = s[:220] + "â€¦"
	}
	return s
}

// --- extraction ---

// isProviderHome reports whether target is the provider's configured home page.
func isProviderHome(target *url.URL, cfg map[string]any) bool {
	if target == nil {
		return false
	}
	return strings.TrimSuffix(homeURL(target.Host, cfg), "/") == strings.TrimSuffix(target.String(), "/")
}

// yamlOverrideForTarget reports whether an RSS site should use its declarative
// YAML selectors instead of the feed for this target: articles always do, and
// the home page does when the recipe defines a frontpage block (so editorial
// homepage ordering can be reproduced while sections keep using their feeds).
func yamlOverrideForTarget(target *url.URL, cfg map[string]any) bool {
	if target == nil || cfg == nil || !strings.EqualFold(cfgString(cfg, "type"), "rss") {
		return false
	}
	if isArticleURL(target, cfg) && cfgMap(cfg, "article") != nil {
		return true
	}
	return cfgMap(cfg, "frontpage") != nil && isProviderHome(target, cfg)
}

// extractBest runs the configured engine, then the readability fallback.
func extractBest(doc *goquery.Document, target *url.URL, cfg map[string]any, matched bool) *PageResult {
	var res *PageResult
	if matched {
		typ := strings.ToLower(strings.TrimSpace(cfgString(cfg, "type")))
		// Feed-backed sites still extract articles with their declarative
		// article selectors, and can override the home page with frontpage
		// selectors while sections keep using their feeds.
		if yamlOverrideForTarget(target, cfg) {
			typ = "yaml"
		}
		if typ != "" {
			if engine, ok := registry.Get(typ); ok {
				if r, err := engine.Extract(doc, target, cfg); err == nil && r != nil {
					res = r
				}
			}
		}
	}
	if res == nil {
		var fbCfg map[string]any
		if matched {
			fbCfg = cfg
		}
		if r, err := fallback.Extract(doc, target, fbCfg); err == nil {
			res = r
		}
	}
	if res == nil {
		return nil
	}
	if matched {
		res.Logo, res.LogoHTML = logoImages(doc, target, cfg)
		if target != nil {
			logoStore.set(target.Host, res.Logo, res.LogoHTML)
		}
	}
	markLive(res.Cards, cfg)
	return res
}

// markLive flags live/rolling coverage cards. Patterns come from the recipe's
// live_substrings plus a few generic ones; titles that start with "Live" count.
func markLive(cards []StoryCard, cfg map[string]any) {
	if len(cards) == 0 {
		return
	}
	patterns := []string{"live-news", "live-updates", "liveblog", "/live/"}
	patterns = append(patterns, cfgStrings(cfg, "live_substrings")...)

	for i := range cards {
		href, err := url.QueryUnescape(cards[i].Href)
		if err != nil {
			href = cards[i].Href
		}
		href = strings.ToLower(href)
		for _, p := range patterns {
			if p != "" && strings.Contains(href, strings.ToLower(p)) {
				cards[i].Live = true
				break
			}
		}
		if cards[i].Live {
			continue
		}
		title := strings.ToLower(strings.TrimSpace(cards[i].Title))
		if strings.HasPrefix(title, "live ") || strings.HasPrefix(title, "live:") || strings.HasPrefix(title, "live -") {
			cards[i].Live = true
		}
	}
}

// thinResult reports whether an extraction produced too little content to be
// worth showing â€” the signal to try an archive fallback. minChars is the
// recipe's minimum article length (default 300).
func thinResult(res *PageResult, minChars int) bool {
	if minChars <= 0 {
		minChars = 300
	}
	switch PageType(res.Type) {
	case PageTypeIndex:
		return len(res.Cards) == 0
	case PageTypeGallery:
		return len(res.Gallery) == 0
	case PageTypeArticle:
		textLen := 0
		for _, b := range res.Blocks {
			textLen += len(b.Text)
		}
		if textLen < minChars && len(res.RawHTML) < minChars {
			return true
		}
	}
	return false
}

// --- archive fallback ---

type archiveCfg struct {
	Provider  string
	Overrides map[string]any
}

func archiveConfigs(cfg map[string]any) []archiveCfg {
	var out []archiveCfg
	for _, raw := range cfgList(cfg, "archive") {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		ac := archiveCfg{
			Provider:  strings.ToLower(strings.TrimSpace(cfgString(m, "provider"))),
			Overrides: map[string]any{},
		}
		if v := cfgMap(m, "frontpage"); v != nil {
			ac.Overrides["frontpage"] = v
		}
		if v := cfgMap(m, "article"); v != nil {
			ac.Overrides["article"] = v
		}
		if s := strings.TrimSpace(cfgString(m, "script")); s != "" {
			ac.Overrides["script"] = s
		}
		if ac.Provider != "" {
			out = append(out, ac)
		}
	}
	return out
}

// defaultArchiveConfigs is used when an article looks paywalled/stubbed and
// the recipe does not declare its own archive providers.
func defaultArchiveConfigs() []archiveCfg {
	return []archiveCfg{{Provider: "wayback"}, {Provider: "archive.is"}}
}

// Paywall/stub detection. Recipes can add more markers and/or a selector;
// these generic phrases catch the common "subscribe to continue" walls.
var defaultPaywallMarkers = []string{
	"subscribe to continue reading",
	"subscribe to read the full",
	"this article is for subscribers",
	"this content is for subscribers",
	"this content is available to subscribers",
	"subscriber-only",
	"subscribers only",
	"already a subscriber",
	"sign in to continue reading",
	"create a free account to continue",
	"you've reached your limit",
	"you have reached your limit",
}

func articleText(res *PageResult) string {
	if res == nil {
		return ""
	}
	var b strings.Builder
	for _, block := range res.Blocks {
		if block.Text != "" {
			b.WriteString(block.Text)
			b.WriteString("\n")
		}
	}
	if len(res.RawHTML) > 0 {
		if doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(res.RawHTML))); err == nil {
			b.WriteString(doc.Text())
		}
	}
	return b.String()
}

func wordCount(s string) int { return len(strings.Fields(s)) }

// isArticleStub reports whether an article extraction looks paywalled or too
// short to be the full piece (default: fewer than 120 words).
func isArticleStub(res *PageResult, cfg map[string]any, doc *goquery.Document) bool {
	if res == nil || res.Type != PageTypeArticle {
		return false
	}
	minWords := 120
	if n := cfgInt(cfg, "min_article_words"); n > 0 {
		minWords = n
	}
	text := articleText(res)
	if wordCount(text) < minWords {
		return true
	}
	lower := strings.ToLower(text)
	markers := append([]string{}, defaultPaywallMarkers...)
	markers = append(markers, cfgStrings(cfg, "paywall_markers")...)
	for _, marker := range markers {
		marker = strings.ToLower(strings.TrimSpace(marker))
		if marker != "" && strings.Contains(lower, marker) {
			return true
		}
	}
	if sel := strings.TrimSpace(cfgString(cfg, "paywall_selector")); sel != "" && doc != nil {
		if doc.Find(sel).Length() > 0 {
			return true
		}
	}
	return false
}

func cfgWithOverrides(cfg map[string]any, overrides map[string]any) map[string]any {
	out := make(map[string]any, len(cfg)+len(overrides))
	for k, v := range cfg {
		out[k] = v
	}
	for k, v := range overrides {
		out[k] = v
	}
	return out
}

func fetchArchived(provider string, target *url.URL) (*goquery.Document, string, error) {
	switch provider {
	case "wayback":
		return fetchWayback(target)
	case "archive.is", "archive.ph", "archive.today":
		return fetchArchiveIs(target)
	default:
		return nil, "", fmt.Errorf("unknown archive provider %q", provider)
	}
}

func fetchWayback(target *url.URL) (*goquery.Document, string, error) {
	api := "https://archive.org/wayback/available?url=" + url.QueryEscape(target.String())
	resp, err := httpClient.Get(api)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	limitBody(resp)
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("wayback availability: %s", resp.Status)
	}

	var payload struct {
		ArchivedSnapshots struct {
			Closest struct {
				Available bool   `json:"available"`
				URL       string `json:"url"`
				Timestamp string `json:"timestamp"`
			} `json:"closest"`
		} `json:"archived_snapshots"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, "", err
	}
	closest := payload.ArchivedSnapshots.Closest
	if !closest.Available || closest.URL == "" || closest.Timestamp == "" {
		return nil, "", fmt.Errorf("no wayback snapshot for %s", target)
	}

	raw := strings.Replace(closest.URL, "/web/"+closest.Timestamp+"/", "/web/"+closest.Timestamp+"id_/", 1)
	doc, err := fetchURL(raw)
	if err != nil {
		return nil, "", err
	}
	return doc, "via web.archive.org Â· " + formatWaybackTS(closest.Timestamp), nil
}

func formatWaybackTS(ts string) string {
	if len(ts) >= 8 {
		return ts[0:4] + "-" + ts[4:6] + "-" + ts[6:8]
	}
	return ts
}

func fetchArchiveIs(target *url.URL) (*goquery.Document, string, error) {
	doc, err := fetchURL("https://archive.ph/newest/" + target.String())
	if err != nil {
		return nil, "", err
	}
	return doc, "via archive.ph", nil
}

// --- page pipeline ---

// homeHostForURL returns the provider host when target is a recipe's home page.
func homeHostForURL(target *url.URL) string {
	if target == nil {
		return ""
	}
	sites, err := loadSites()
	if err != nil {
		return ""
	}
	want := strings.TrimSuffix(target.String(), "/")
	for host, cfg := range sites {
		if strings.TrimSuffix(homeURL(host, cfg), "/") == want {
			return host
		}
	}
	return ""
}

// refreshInBackground re-extracts a stale page without making the request wait.
func refreshInBackground(target *url.URL, cfg map[string]any, withCfg bool) {
	if target == nil {
		return
	}
	key := target.String()
	if !cache.BeginRefresh(key) {
		return
	}
	go func() {
		defer cache.EndRefresh(key)
		var res *PageResult
		var err error
		if withCfg {
			res, err = getPageWithCfg(target, cfg, true)
		} else {
			res, err = getPage(target, true, false)
		}
		if host := homeHostForURL(target); host != "" {
			var issues []string
			if err == nil {
				if sites, serr := loadSites(); serr == nil {
					issues = validateResult(res, sites[host])
				}
			}
			health.record(host, res, err, issues)
		}
	}()
}

// getPage fetches, extracts and caches one target URL, with archive fallback.
func getPage(target *url.URL, refresh, forceArchive bool) (*PageResult, error) {
	key := target.String()

	if !refresh && !forceArchive {
		if res, ok := cache.Get(key); ok {
			return res, nil
		}
		// Serve a stale copy immediately while a background pass refreshes it.
		if res, ok := cache.GetStale(key, 24*time.Hour); ok {
			refreshInBackground(target, nil, false)
			return res, nil
		}
	}

	sites, err := loadSites()
	if err != nil {
		return nil, &pageError{status: http.StatusInternalServerError, msg: err.Error()}
	}
	cfg, matched := sites[target.Host]

	// Feed-backed sites (RSS engine) do not need the document fetch at all,
	// unless the recipe overrides this target with YAML selectors.
	if matched && strings.EqualFold(cfgString(cfg, "type"), "rss") && !yamlOverrideForTarget(target, cfg) {
		if res := extractBest(nil, target, cfg, true); res != nil && !thinResult(res, cfgInt(cfg, "min_article_chars")) {
			cache.Set(key, res)
			return res, nil
		}
	}

	var origin *PageResult
	var originDoc *goquery.Document
	var fetchErr error
	if !forceArchive {
		doc, err := fetchDocument(target)
		if err != nil {
			fetchErr = err
		} else if res := extractBest(doc, target, cfg, matched); res != nil {
			origin = res
			originDoc = doc
			// An article-shaped URL must not be accepted as an index page: the
			// site probably served a front page for a moved/paywalled article.
			wrongShape := matched && looksLikeArticleURL(target, cfg) && res.Type == PageTypeIndex
			if !thinResult(res, cfgInt(cfg, "min_article_chars")) && !(matched && isArticleStub(res, cfg, doc)) && !wrongShape {
				cache.Set(key, res)
				return res, nil
			}
		}
	}

	if matched {
		acs := archiveConfigs(cfg)
		wrongShape := origin != nil && origin.Type == PageTypeIndex && looksLikeArticleURL(target, cfg)
		if len(acs) == 0 && ((origin != nil && isArticleStub(origin, cfg, originDoc)) || wrongShape || forceArchive) {
			acs = defaultArchiveConfigs()
		}
		for _, ac := range acs {
			doc, label, err := fetchArchived(ac.Provider, target)
			if err != nil {
				continue
			}
			eff := cfgWithOverrides(cfg, ac.Overrides)
			if res := extractBest(doc, target, eff, true); res != nil {
				if looksLikeArticleURL(target, cfg) && res.Type == PageTypeIndex {
					continue
				}
				res.FetchedFrom = label
				cache.Set(key, res)
				return res, nil
			}
		}
	}

	if origin != nil {
		if matched && looksLikeArticleURL(target, cfg) && origin.Type == PageTypeIndex {
			return nil, &pageError{
				status: http.StatusBadGateway,
				msg:    "the site returned its front page instead of this article (the article may have moved, be paywalled, or be unavailable â€” try the original link or ?archive=1)",
			}
		}
		// Do not cache thin results: a transient upstream variation should not
		// stick for the whole TTL.
		return origin, nil
	}
	if fetchErr != nil {
		return nil, &pageError{status: http.StatusBadGateway, msg: fetchErr.Error()}
	}
	return nil, &pageError{status: http.StatusInternalServerError, msg: fmt.Sprintf("could not extract %q", key)}
}

// getPageWithCfg extracts a page with an explicit (already-overridden) recipe.
// Used for dashboard sections, which may use different selectors per section.
func getPageWithCfg(target *url.URL, cfg map[string]any, refresh bool) (*PageResult, error) {
	key := target.String()
	if !refresh {
		if res, ok := cache.Get(key); ok {
			return res, nil
		}
		if res, ok := cache.GetStale(key, 24*time.Hour); ok {
			refreshInBackground(target, cfg, true)
			return res, nil
		}
	}
	if strings.EqualFold(cfgString(cfg, "type"), "rss") && !yamlOverrideForTarget(target, cfg) {
		if res := extractBest(nil, target, cfg, true); res != nil && !thinResult(res, cfgInt(cfg, "min_article_chars")) {
			cache.Set(key, res)
			return res, nil
		}
	}
	doc, err := fetchDocument(target)
	if err != nil {
		return nil, err
	}
	res := extractBest(doc, target, cfg, true)
	if res == nil {
		return nil, fmt.Errorf("no extraction result for %s", target)
	}
	cache.Set(key, res)
	return res, nil
}

// --- recipe structs ---

type sectionCfg struct {
	Name      string
	URL       string
	Overrides map[string]any
}

func sectionsOf(cfg map[string]any) []sectionCfg {
	var out []sectionCfg
	for _, raw := range cfgList(cfg, "sections") {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		sc := sectionCfg{
			Name: strings.TrimSpace(cfgString(m, "name")),
			URL:  strings.TrimSpace(cfgString(m, "url")),
		}
		if sc.Name == "" || sc.URL == "" {
			continue
		}
		overrides := map[string]any{}
		if v := cfgMap(m, "frontpage"); v != nil {
			overrides["frontpage"] = v
		}
		if v := cfgMap(m, "article"); v != nil {
			overrides["article"] = v
		}
		if feed := strings.TrimSpace(cfgString(m, "feed")); feed != "" {
			overrides["feed"] = feed
		}
		if len(overrides) > 0 {
			sc.Overrides = overrides
		}
		out = append(out, sc)
	}
	return out
}

// --- live-stories preference ---

// siteIsPrivate reports whether a provider is marked private in its recipe.
func siteIsPrivate(cfg map[string]any) bool {
	return strings.EqualFold(strings.TrimSpace(cfgString(cfg, "visibility")), "private")
}

// siteAllowed reports whether this viewer may see/use the provider.
func siteAllowed(cfg map[string]any, allowPrivate bool) bool {
	return allowPrivate || !siteIsPrivate(cfg)
}

func liveMode(r *http.Request) string {
	if v := r.URL.Query().Get("live"); v == "bar" || v == "hide" {
		return v
	}
	if c, err := r.Cookie(liveCookie); err == nil && (c.Value == "bar" || c.Value == "hide") {
		return c.Value
	}
	return loadSettings().Live.DefaultMode
}

// --- handlers ---

func handleHome(w http.ResponseWriter, r *http.Request) {
	if v := r.URL.Query().Get("live"); v == "bar" || v == "hide" {
		http.SetCookie(w, &http.Cookie{
			Name:     liveCookie,
			Value:    v,
			Path:     "/",
			MaxAge:   365 * 24 * 60 * 60,
			SameSite: http.SameSiteLaxMode,
		})
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	sites, err := loadSites()
	if err != nil {
		renderTemplate(w, http.StatusInternalServerError, baseTemplate, templateData{
			Mode:  "error",
			Title: "Local News Gateway",
			Error: err.Error(),
		})
		return
	}

	links := make([]siteLink, 0, len(sites))
	allowPrivate := requestPrivateAllowed(r)
	local := isLocalRequest(r)
	for _, host := range sortedHosts(sites) {
		if !siteAllowed(sites[host], allowPrivate) {
			continue
		}
		text, color := brandTextColor(sites[host])
		if text == "" {
			text = siteName(host, sites[host])
		}
		link := siteLink{
			Name:    siteName(host, sites[host]),
			Key:     host,
			Href:    viewURL(homeURL(host, sites[host])),
			Text:    text,
			Color:   color,
			Private: siteIsPrivate(sites[host]),
		}
		if local {
			link.Health = health.get(host)
		}
		// Prefer the persistent logo store, then any cached page result.
		link.Logo, link.LogoHTML = logoStore.get(host)
		if link.Logo == "" && link.LogoHTML == "" {
			if res, ok := cache.Get(homeURL(host, sites[host])); ok {
				link.Logo = res.Logo
				link.LogoHTML = res.LogoHTML
			}
		}
		links = append(links, link)
	}

	settings := loadSettings()
	renderTemplate(w, http.StatusOK, baseTemplate, templateData{
		Mode:     "home",
		Title:    settings.Gateway.Title,
		Sites:    links,
		Brand:    siteLink{},
		LiveMode: liveMode(r),
		Gateway:  settings.Gateway.Title,
		Date:     time.Now().Format("Monday, January 2"),
	})
}

func brandColor(cfg map[string]any) string {
	_, color := brandTextColor(cfg)
	return color
}

func handleDashboard(w http.ResponseWriter, r *http.Request) {
	live := liveMode(r)

	sites, err := loadSites()
	if err != nil {
		renderTemplate(w, http.StatusInternalServerError, baseTemplate, templateData{
			Mode:  "error",
			Title: "Morning Briefing",
			Error: err.Error(),
		})
		return
	}
	allowPrivate := requestPrivateAllowed(r)
	local := isLocalRequest(r)
	for host, cfg := range sites {
		if !siteAllowed(cfg, allowPrivate) {
			delete(sites, host)
		}
	}

	hosts := sortedHosts(sites)
	blocks := make([]siteBlock, len(hosts))
	liveLists := make([][]StoryCard, len(hosts))

	var wg sync.WaitGroup
	for i, host := range hosts {
		wg.Add(1)
		go func(i int, host string) {
			defer wg.Done()
			cfg := sites[host]

			block := siteBlock{
				Key:  host,
				Name: siteName(host, cfg),
				Home: viewURL(homeURL(host, cfg)),
			}
			if local {
				block.Health = health.get(host)
			}
			block.Text, block.Color = brandTextColor(cfg)
			if block.Text == "" {
				block.Text = block.Name
			}

			target, perr := url.Parse(homeURL(host, cfg))
			if perr != nil {
				block.Err = perr.Error()
				blocks[i] = block
				return
			}

			res, ferr := getPage(target, false, false)
			if ferr != nil {
				// Keep the provider usable when the live fetch fails: use the
				// persisted logo and any recent successful result.
				block.Logo, block.LogoHTML = logoStore.get(host)
				if cached, ok := cache.GetWithin(homeURL(host, cfg), 24*time.Hour); ok {
					counts := layoutCounts(cfg)
					block.Hero, _ = splitFrontPage(cached.Cards, counts.hero, 0, counts.preserveOrder)
					block.Err = "Showing a cached copy â€” live fetch failed: " + shortErr(ferr)
				} else {
					block.Err = shortErr(ferr)
				}
				blocks[i] = block
				return
			}
			block.Logo = res.Logo
			block.LogoHTML = res.LogoHTML

			for _, c := range res.Cards {
				if c.Live {
					liveLists[i] = append(liveLists[i], c)
				}
			}
			// The dashboard shows only each site's top stories; sections live on
			// the site's own page.
			counts := layoutCounts(cfg)
			block.Hero, _ = splitFrontPage(res.Cards, counts.hero, -1, counts.preserveOrder)

			blocks[i] = block
		}(i, host)
	}
	wg.Wait()

	renderTemplate(w, http.StatusOK, baseTemplate, templateData{
		Mode:     "dashboard",
		Title:    "Dashboard",
		Brand:    siteLink{},
		Groups:   blocks,
		Live:     dedupeLive(liveLists),
		LiveMode: live,
		Date:     time.Now().Format("Monday, January 2"),
	})
}

// layoutCountSet is the resolved presentation counts for a provider.
type layoutCountSet struct {
	hero          int
	more          int
	section       int
	dashboard     int
	preserveOrder bool
}

// layoutCounts resolves story counts from settings.yaml, with optional
// per-recipe overrides. Counts are presentation policy: every card is cached
// and slicing happens per request.
func layoutCounts(cfg map[string]any) layoutCountSet {
	s := loadSettings()
	out := layoutCountSet{
		hero:      s.Layout.HeroCount,
		more:      s.Layout.MoreCount,
		section:   s.Layout.SectionCount,
		dashboard: s.Layout.DashboardCount,
	}
	if n := cfgInt(cfg, "hero_count"); n > 0 {
		out.hero = n
	}
	if n := cfgInt(cfg, "more_count"); n > 0 {
		out.more = n
	}
	if n := cfgInt(cfg, "section_count"); n > 0 {
		out.section = n
	}
	if n := cfgInt(cfg, "dashboard_count"); n > 0 {
		out.dashboard = n
	}
	out.preserveOrder = cfgBool(cfg, "hero_preserve_order")
	return out
}

var heroCountComment = regexp.MustCompile(`hero-count:\s*(\d+)`)

// templateHeroCount reads a custom provider template's declared hero capacity
// from a {{/* hero-count: N */}} comment.
func templateHeroCount(templateName string) (int, bool) {
	name := filepath.Base(strings.TrimSpace(templateName))
	if name == "" || name == "." || name == baseTemplate {
		return 0, false
	}
	raw, err := os.ReadFile(filepath.Join(templatesDir, name))
	if err != nil {
		return 0, false
	}
	match := heroCountComment.FindSubmatch(raw)
	if match == nil {
		return 0, false
	}
	n, err := strconv.Atoi(string(match[1]))
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// splitFrontPage splits a site's front-page cards into the top-stories hero
// and a "more top stories" list. By default the hero prefers image-bearing
// stories; with preserveOrder it takes the first non-live cards in page order.
// Nothing between the two blocks is skipped.
func splitFrontPage(cards []StoryCard, heroN, moreN int, preserveOrder bool) (hero, more []StoryCard) {
	if heroN < 0 {
		heroN = 0
	}
	if moreN < 0 {
		moreN = 0
	}
	used := map[string]bool{}

	if preserveOrder {
		for _, c := range cards {
			if len(hero) >= heroN {
				break
			}
			if c.Live || used[c.Href] {
				continue
			}
			used[c.Href] = true
			hero = append(hero, c)
		}
	} else {
		for _, c := range cards {
			if len(hero) >= heroN {
				break
			}
			if c.Live || c.Image == "" || used[c.Href] {
				continue
			}
			used[c.Href] = true
			hero = append(hero, c)
		}

		// Fill any remaining hero slots with text stories so the count is exact.
		if len(hero) < heroN {
			for _, c := range cards {
				if len(hero) >= heroN {
					break
				}
				if c.Live || used[c.Href] {
					continue
				}
				used[c.Href] = true
				hero = append(hero, c)
			}
		}
	}

	for _, c := range cards {
		if moreN > 0 && len(more) >= moreN {
			break
		}
		if c.Live || used[c.Href] {
			continue
		}
		used[c.Href] = true
		more = append(more, c)
	}
	return hero, more
}

func dedupeLive(lists [][]StoryCard) []StoryCard {
	var out []StoryCard
	seen := map[string]bool{}
	for _, list := range lists {
		for _, c := range list {
			if seen[c.Href] {
				continue
			}
			seen[c.Href] = true
			out = append(out, c)
		}
	}
	return out
}

func handleView(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("url"))
	// PWA share targets often put the link in text= rather than url=.
	if raw == "" {
		raw = firstURLInText(r.URL.Query().Get("text"))
		if raw == "" {
			raw = firstURLInText(r.URL.Query().Get("title"))
		}
	}
	if raw == "" {
		renderTemplate(w, http.StatusBadRequest, baseTemplate, templateData{
			Mode:  "error",
			Title: "Bad Request",
			Error: "Missing required 'url' query parameter.",
		})
		return
	}

	target, err := url.Parse(raw)
	if err != nil || target.Host == "" {
		renderTemplate(w, http.StatusBadRequest, baseTemplate, templateData{
			Mode:  "error",
			Title: "Bad Request",
			Error: fmt.Sprintf("Could not parse %q as a URL.", raw),
		})
		return
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		renderTemplate(w, http.StatusBadRequest, baseTemplate, templateData{
			Mode:  "error",
			Title: "Bad Request",
			Error: fmt.Sprintf("Unsupported URL scheme %q: only http and https are allowed.", target.Scheme),
		})
		return
	}

	if sites, err := loadSites(); err == nil {
		if cfg, ok := sites[target.Host]; ok && !siteAllowed(cfg, requestPrivateAllowed(r)) {
			renderTemplate(w, http.StatusForbidden, baseTemplate, templateData{
				Mode:  "error",
				Title: "Private provider",
				Error: "This provider is private. Ask the gateway owner to allow this device.",
			})
			return
		}
	}

	refresh := r.URL.Query().Get("refresh") == "1"
	forceArchive := r.URL.Query().Get("archive") == "1"

	result, err := getPage(target, refresh, forceArchive)
	if err != nil {
		renderTemplate(w, statusFor(err), baseTemplate, templateData{
			Mode:     "error",
			Title:    "Could not load page",
			Error:    err.Error(),
			LiveMode: liveMode(r),
		})
		return
	}

	sites, _ := loadSites()
	var cfg map[string]any
	if sites != nil {
		cfg = sites[target.Host]
	}

	// A cached front page must never masquerade as an article. Try the archive
	// once, then show a clear error instead of the provider dashboard.
	if result.Type == PageTypeIndex && cfg != nil && looksLikeArticleURL(target, cfg) && !isConfiguredSection(target, cfg) {
		archived, aerr := getPage(target, true, true)
		if aerr == nil && archived.Type != PageTypeIndex {
			result = archived
		} else {
			renderTemplate(w, http.StatusBadGateway, baseTemplate, templateData{
				Mode:     "error",
				Title:    "Article not available",
				Error:    "The site returned its front page instead of this article. It may have moved, be paywalled, or be unavailable to the gateway. Try the original link or ?archive=1.",
				LiveMode: liveMode(r),
			})
			return
		}
	}

	live := liveMode(r)
	var data templateData
	if result.Type == PageTypeIndex && cfg != nil && !isConfiguredSection(target, cfg) {
		data = siteDashboardData(target, cfg, result, live)
	} else {
		data = dataForResult(result, cfg, live)
	}
	data.Host = target.Host
	recordVisit(r, target, result)
	renderTemplate(w, http.StatusOK, result.Template, data)
}

var urlInTextRe = regexp.MustCompile(`https?://[^\s<>"']+`)

// firstURLInText extracts the first http(s) URL from share-sheet text.
func firstURLInText(s string) string {
	match := urlInTextRe.FindString(s)
	return strings.TrimRight(match, ".,;:!?)]}")
}

// isConfiguredSection reports whether target is one of the site's configured
// section pages (which should render as a simple grid, not the full site page).
func isConfiguredSection(target *url.URL, cfg map[string]any) bool {
	want := strings.TrimSuffix(target.String(), "/")
	for _, sc := range sectionsOf(cfg) {
		if strings.TrimSuffix(sc.URL, "/") == want {
			return true
		}
	}
	return false
}

// siteDashboardData builds the per-site layout used on a site's own index page:
// a top-stories hero, a "more top stories" block, and the site's sections.
func siteDashboardData(target *url.URL, cfg map[string]any, res *PageResult, live string) templateData {
	name := res.SiteName
	if name == "" {
		name = siteName(target.Host, cfg)
	}
	block := siteBlock{
		Name:     name,
		Logo:     res.Logo,
		LogoHTML: res.LogoHTML,
		Text:     name,
		Color:    brandColor(cfg),
	}

	counts := layoutCounts(cfg)
	if n, ok := templateHeroCount(cfgString(cfg, "template")); ok {
		if override := cfgInt(cfg, "hero_count"); override > 0 && override != n {
			log.Printf("layout: %s template declares hero-count %d, overriding recipe hero_count %d", target.Host, n, override)
		}
		counts.hero = n
	}
	block.Hero, block.More = splitFrontPage(res.Cards, counts.hero, counts.more, counts.preserveOrder)

	secs := sectionsOf(cfg)
	groups := make([]sectionGroup, len(secs))
	var wg sync.WaitGroup
	for i, sc := range secs {
		wg.Add(1)
		go func(i int, sc sectionCfg) {
			defer wg.Done()
			group := sectionGroup{Section: sc.Name}
			sectionTarget, err := url.Parse(sc.URL)
			if err != nil {
				group.Err = err.Error()
				groups[i] = group
				return
			}
			eff := cfg
			if len(sc.Overrides) > 0 {
				eff = cfgWithOverrides(cfg, sc.Overrides)
			}
			sectionResult, err := getPageWithCfg(sectionTarget, eff, false)
			if err != nil {
				group.Err = shortErr(err)
				groups[i] = group
				return
			}
			for _, c := range sectionResult.Cards {
				if c.Live {
					continue
				}
				group.Cards = append(group.Cards, c)
				if counts.section > 0 && len(group.Cards) >= counts.section {
					break
				}
			}
			groups[i] = group
		}(i, sc)
	}
	wg.Wait()
	block.Sections = groups

	var liveCards []StoryCard
	for _, c := range res.Cards {
		if c.Live {
			liveCards = append(liveCards, c)
		}
	}

	brand := brandFromCfg(name, cfg, res.Logo)
	brand.LogoHTML = res.LogoHTML
	brand.Href = viewURL(target.String())

	return templateData{
		Mode:        "index",
		Title:       res.Title,
		SiteName:    res.SiteName,
		SourceURL:   res.SourceURL,
		FetchedFrom: res.FetchedFrom,
		Brand:       brand,
		Groups:      []siteBlock{block},
		Live:        liveCards,
		LiveMode:    live,
		Favicon:     faviconFor(target),
	}
}

func faviconFor(target *url.URL) string {
	if target == nil || target.Host == "" {
		return ""
	}
	return target.Scheme + "://" + target.Host + "/favicon.ico"
}

// dataForResult maps a PageResult onto the shared view model, separating live
// stories into the bar and everything else into the main grid.
func dataForResult(res *PageResult, cfg map[string]any, live string) templateData {
	data := templateData{
		Mode:        "article",
		Title:       res.Title,
		SiteName:    res.SiteName,
		SourceURL:   res.SourceURL,
		Byline:      res.Byline,
		Blocks:      res.Blocks,
		RawHTML:     res.RawHTML,
		FetchedFrom: res.FetchedFrom,
		LiveMode:    live,
	}
	if res.Type == PageTypeIndex {
		data.Mode = "index"
	} else if res.Type == PageTypeGallery {
		data.Mode = "gallery"
		data.Gallery = res.Gallery
	}
	if res.SourceURL != "" {
		if u, err := url.Parse(res.SourceURL); err == nil && u.Host != "" {
			data.Favicon = u.Scheme + "://" + u.Host + "/favicon.ico"
		}
	}

	name := res.SiteName
	if name == "" && cfg != nil {
		name = siteName("", cfg)
	}
	data.Brand = brandFromCfg(name, cfg, res.Logo)
	data.Brand.LogoHTML = res.LogoHTML
	if cfg != nil {
		if u, err := url.Parse(res.SourceURL); err == nil && u.Host != "" {
			data.Brand.Href = viewURL(homeURL(u.Host, cfg))
		}
	}

	for _, c := range res.Cards {
		if c.Live {
			data.Live = append(data.Live, c)
			continue
		}
		data.Cards = append(data.Cards, c)
	}
	return data
}

// renderTemplate renders a page from layout.html + partials.html + the page
// template for the current mode. An override (a recipe's template:) replaces
// the page template when that file exists. Templates are parsed fresh on every
// render, so edits are hot-reloaded.
func renderTemplate(w http.ResponseWriter, status int, override string, data templateData) {
	settings := loadSettings()
	if data.Gateway == "" {
		data.Gateway = settings.Gateway.Title
	}
	if data.DefaultTheme == "" {
		data.DefaultTheme = settings.Gateway.DefaultTheme
	}
	if data.Themes == nil {
		data.Themes = loadThemes()
	}

	data.IsLocal = requestIsLocal(w)
	if data.IsLocal {
		data.PendingDevices = devices.pendingCount()
		data.PendingRequests = providerRequests.pendingCount()
		if data.Host != "" {
			data.Health = health.get(data.Host)
		}
	}

	page := pageTemplateFor(data.Mode)
	if name := filepath.Base(strings.TrimSpace(override)); name != "" && name != "." && name != baseTemplate {
		if info, err := os.Stat(filepath.Join(templatesDir, name)); err == nil && !info.IsDir() {
			page = name
		}
	}

	files := []string{
		filepath.Join(templatesDir, "layout.html"),
		filepath.Join(templatesDir, "partials.html"),
		filepath.Join(templatesDir, page),
	}
	tmpl, err := template.ParseFiles(files...)
	if err != nil {
		log.Printf("render: parse %v: %v", files, err)
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)

	if err := tmpl.ExecuteTemplate(w, "layout.html", data); err != nil {
		log.Printf("render: execute %s: %v", page, err)
	}
}

// pageTemplateFor maps a view mode to its page template.
func pageTemplateFor(mode string) string {
	switch mode {
	case "home":
		return "home.html"
	case "dashboard":
		return "dashboard.html"
	case "index":
		return "provider.html"
	case "article":
		return "story.html"
	case "gallery":
		return "gallery.html"
	case "stats":
		return "stats.html"
	case "saved":
		return "saved.html"
	case "devices":
		return "devices.html"
	case "requests":
		return "requests.html"
	default:
		return "error.html"
	}
}
