package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
)

// Server-side "Save for later". Each approved device gets its own directory:
//
//	data/saved/<owner>/index.json
//	data/saved/<owner>/items/<id>.json
//	data/saved/<owner>/images/<id>/<hash>.<ext>
//
// The owner is the approved device id, or "local" for requests from this
// computer. Saving extracts the article through the normal pipeline, then
// copies the structured PageResult to disk. Images are cached in the
// background so the saved copy keeps working if the publisher removes it.

const (
	savedRoot      = "data/saved"
	savedIndexName = "index.json"
)

type savedEntry struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	SiteName  string    `json:"site_name,omitempty"`
	SourceURL string    `json:"source_url"`
	ViewHref  string    `json:"view_href"`
	Type      PageType  `json:"type"`
	HeroImage string    `json:"hero_image,omitempty"`
	SavedAt   time.Time `json:"saved_at"`
}

type savedRecord struct {
	Entry  savedEntry `json:"entry"`
	Result PageResult `json:"result"`
}

// savedEntryView is what the /saved template and JSON API expose.
type savedEntryView struct {
	ID, Title, SiteName, Href, HeroImage, When string
}

var savedMu sync.Mutex

var (
	ownerHexRe  = regexp.MustCompile(`^[a-f0-9]{16}$`)
	assetNameRe = regexp.MustCompile(`^[a-f0-9]{16}\.(jpg|png|webp|gif|avif)$`)
)

func validOwner(owner string) bool {
	return owner == "local" || ownerHexRe.MatchString(owner)
}

func validSavedID(id string) bool { return ownerHexRe.MatchString(id) }

// savedOwner identifies the current device. Approved LAN devices use their
// device id; this computer uses the stable "local" bucket.
func savedOwner(r *http.Request) string {
	if c, err := r.Cookie(deviceCookie); err == nil {
		if rec, ok := devices.lookup(c.Value); ok && rec.Status == statusApproved {
			return rec.id()
		}
	}
	if isLocalRequest(r) {
		return "local"
	}
	return ""
}

func ownerDir(owner string) string       { return filepath.Join(savedRoot, owner) }
func savedIndexPath(owner string) string { return filepath.Join(ownerDir(owner), savedIndexName) }
func savedItemPath(owner, id string) string {
	return filepath.Join(ownerDir(owner), "items", id+".json")
}
func savedImagesDir(owner, id string) string {
	return filepath.Join(ownerDir(owner), "images", id)
}

func savedID(sourceURL string) string {
	if u, err := url.Parse(sourceURL); err == nil {
		u.Fragment = ""
		sourceURL = u.String()
	}
	sum := sha256.Sum256([]byte(sourceURL))
	return hex.EncodeToString(sum[:])[:16]
}

func loadSavedIndex(owner string) []savedEntry {
	if !validOwner(owner) {
		return []savedEntry{}
	}
	raw, err := os.ReadFile(savedIndexPath(owner))
	if err != nil {
		return []savedEntry{}
	}
	var items []savedEntry
	if json.Unmarshal(raw, &items) != nil || items == nil {
		return []savedEntry{}
	}
	return items
}

func writeSavedIndex(owner string, items []savedEntry) error {
	if !validOwner(owner) {
		return fmt.Errorf("invalid saved owner")
	}
	raw, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(ownerDir(owner), 0o755); err != nil {
		return err
	}
	tmp := savedIndexPath(owner) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, savedIndexPath(owner))
}

func loadSavedRecord(owner, id string) (*savedRecord, error) {
	if !validOwner(owner) || !validSavedID(id) {
		return nil, fmt.Errorf("invalid saved id")
	}
	raw, err := os.ReadFile(savedItemPath(owner, id))
	if err != nil {
		return nil, err
	}
	var rec savedRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, err
	}
	return &rec, nil
}

func writeSavedRecord(owner string, rec *savedRecord) error {
	if !validOwner(owner) || !validSavedID(rec.Entry.ID) {
		return fmt.Errorf("invalid saved record")
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	path := savedItemPath(owner, rec.Entry.ID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// saveArticle copies an already-extracted result to this device's saved list.
// Image downloads run after the record is written so saving is instant.
func saveArticle(owner string, res *PageResult) (savedEntry, error) {
	if !validOwner(owner) {
		return savedEntry{}, fmt.Errorf("invalid saved owner")
	}
	if res == nil || (res.Type != PageTypeArticle && res.Type != PageTypeGallery) {
		return savedEntry{}, fmt.Errorf("only articles and galleries can be saved")
	}
	source := strings.TrimSpace(res.SourceURL)
	if source == "" {
		return savedEntry{}, fmt.Errorf("article has no source URL")
	}

	id := savedID(source)
	title := strings.TrimSpace(res.Title)
	if title == "" {
		title = source
	}
	entry := savedEntry{
		ID:        id,
		Title:     title,
		SiteName:  res.SiteName,
		SourceURL: source,
		ViewHref:  viewURL(source),
		Type:      res.Type,
		HeroImage: resultHeroImage(res),
		SavedAt:   time.Now(),
	}
	rec := savedRecord{Entry: entry, Result: *res}

	savedMu.Lock()
	err := writeSavedRecord(owner, &rec)
	if err == nil {
		items := loadSavedIndex(owner)
		next := make([]savedEntry, 0, len(items)+1)
		next = append(next, entry)
		for _, item := range items {
			if item.ID != id {
				next = append(next, item)
			}
		}
		err = writeSavedIndex(owner, next)
	}
	savedMu.Unlock()
	if err != nil {
		return savedEntry{}, err
	}

	if loadSettings().Saved.CacheImages {
		go cacheSavedImages(owner, id)
	}
	return entry, nil
}

func removeSaved(owner, id string) error {
	if !validOwner(owner) || !validSavedID(id) {
		return fmt.Errorf("invalid saved id")
	}
	savedMu.Lock()
	defer savedMu.Unlock()

	items := loadSavedIndex(owner)
	next := items[:0]
	for _, item := range items {
		if item.ID != id {
			next = append(next, item)
		}
	}
	if err := writeSavedIndex(owner, next); err != nil {
		return err
	}
	_ = os.Remove(savedItemPath(owner, id))
	_ = os.RemoveAll(savedImagesDir(owner, id))
	return nil
}

func resultHeroImage(res *PageResult) string {
	if res == nil {
		return ""
	}
	for _, img := range res.Gallery {
		if img.URL != "" {
			return img.URL
		}
	}
	base, _ := url.Parse(res.SourceURL)
	for _, block := range res.Blocks {
		if block.Type == "image" && block.ImageURL != "" {
			return resolveURL(base, block.ImageURL)
		}
	}
	if len(res.RawHTML) > 0 {
		if doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(res.RawHTML))); err == nil {
			if src, ok := doc.Find("img").First().Attr("src"); ok {
				return resolveURL(base, src)
			}
		}
	}
	return resolveURL(base, res.Logo)
}

// --- background image cache ---

type cachedImage struct {
	src   string
	local string
}

func imageFileExt(contentType string) string {
	switch strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0])) {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "image/avif":
		return ".avif"
	}
	return ""
}

func imageCacheName(src, ext string) string {
	sum := sha256.Sum256([]byte(src))
	return hex.EncodeToString(sum[:])[:16] + ext
}

func fetchImage(src, referer string) ([]byte, string, error) {
	req, err := http.NewRequest(http.MethodGet, src, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	limitBody(resp)
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("image status %s", resp.Status)
	}
	ext := imageFileExt(resp.Header.Get("Content-Type"))
	if ext == "" {
		return nil, "", fmt.Errorf("not an image: %s", resp.Header.Get("Content-Type"))
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}
	if len(body) == 0 {
		return nil, "", fmt.Errorf("empty image")
	}
	return body, ext, nil
}

// cacheSavedImages downloads the images referenced by a saved record and
// rewrites its URLs to /saved/assets/... so the copy survives upstream
// deletions. Runs after the save response has already been sent.
func cacheSavedImages(owner, id string) {
	rec, err := loadSavedRecord(owner, id)
	if err != nil {
		return
	}
	settings := loadSettings()
	if !settings.Saved.CacheImages {
		return
	}

	base, _ := url.Parse(rec.Result.SourceURL)
	referer := ""
	if base != nil && base.Host != "" {
		referer = base.Scheme + "://" + base.Host + "/"
	}

	seen := map[string]bool{}
	var sources []string
	add := func(raw string) {
		src := resolveURL(base, raw)
		if src == "" || seen[src] || !strings.HasPrefix(src, "http") {
			return
		}
		seen[src] = true
		sources = append(sources, src)
	}
	add(rec.Result.Logo)
	for _, block := range rec.Result.Blocks {
		if block.Type == "image" {
			add(block.ImageURL)
		}
	}
	for _, img := range rec.Result.Gallery {
		add(img.URL)
	}
	var rawDoc *goquery.Document
	if len(rec.Result.RawHTML) > 0 {
		if rawDoc, err = goquery.NewDocumentFromReader(strings.NewReader(string(rec.Result.RawHTML))); err == nil {
			rawDoc.Find("img").Each(func(_ int, s *goquery.Selection) {
				src, _ := s.Attr("src")
				if src == "" {
					src, _ = s.Attr("data-src")
				}
				add(src)
			})
		}
	}
	if len(sources) == 0 {
		return
	}
	if settings.Saved.MaxImages > 0 && len(sources) > settings.Saved.MaxImages {
		sources = sources[:settings.Saved.MaxImages]
	}

	dir := savedImagesDir(owner, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}

	jobs := make(chan string)
	results := make(chan cachedImage, len(sources))
	workers := 4
	if len(sources) < workers {
		workers = len(sources)
	}
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for src := range jobs {
				body, ext, err := fetchImage(src, referer)
				if err != nil {
					continue
				}
				name := imageCacheName(src, ext)
				if err := os.WriteFile(filepath.Join(dir, name), body, 0o600); err != nil {
					continue
				}
				results <- cachedImage{src: src, local: "/saved/assets/" + owner + "/" + id + "/" + name}
			}
		}()
	}
	go func() {
		for _, src := range sources {
			jobs <- src
		}
		close(jobs)
	}()
	wg.Wait()
	close(results)

	mapping := make(map[string]string, len(results))
	for item := range results {
		mapping[item.src] = item.local
	}
	if len(mapping) == 0 {
		return
	}

	if local, ok := mapping[rec.Result.Logo]; ok {
		rec.Result.Logo = local
	}
	for i := range rec.Result.Blocks {
		if local, ok := mapping[rec.Result.Blocks[i].ImageURL]; ok {
			rec.Result.Blocks[i].ImageURL = local
		}
	}
	for i := range rec.Result.Gallery {
		if local, ok := mapping[rec.Result.Gallery[i].URL]; ok {
			rec.Result.Gallery[i].URL = local
		}
	}
	if rawDoc != nil {
		rawDoc.Find("img").Each(func(_ int, s *goquery.Selection) {
			src, _ := s.Attr("src")
			if src == "" {
				src, _ = s.Attr("data-src")
			}
			abs := resolveURL(base, src)
			if local, ok := mapping[abs]; ok {
				s.SetAttr("src", local)
				s.RemoveAttr("srcset")
				s.RemoveAttr("data-src")
			}
		})
		if body := rawDoc.Find("body").First(); body.Length() > 0 {
			if html, err := body.Html(); err == nil {
				rec.Result.RawHTML = template.HTML(html)
			}
		}
	}
	if local, ok := mapping[rec.Entry.HeroImage]; ok {
		rec.Entry.HeroImage = local
	}

	savedMu.Lock()
	defer savedMu.Unlock()
	items := loadSavedIndex(owner)
	found := false
	for i := range items {
		if items[i].ID == id {
			items[i].HeroImage = rec.Entry.HeroImage
			found = true
			break
		}
	}
	if !found {
		return
	}
	if writeSavedRecord(owner, rec) == nil {
		_ = writeSavedIndex(owner, items)
	}
}

// --- HTTP handlers ---

func savedEntryViews(items []savedEntry) []savedEntryView {
	views := make([]savedEntryView, 0, len(items))
	for _, item := range items {
		views = append(views, savedEntryView{
			ID:        item.ID,
			Title:     item.Title,
			SiteName:  item.SiteName,
			Href:      "/saved/view?id=" + item.ID,
			HeroImage: item.HeroImage,
			When:      item.SavedAt.Local().Format("Jan 2, 3:04 PM"),
		})
	}
	return views
}

func handleSavedPage(w http.ResponseWriter, r *http.Request) {
	owner := savedOwner(r)
	if owner == "" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	renderTemplate(w, http.StatusOK, baseTemplate, templateData{
		Mode:  "saved",
		Title: "Saved for later",
		Saved: savedEntryViews(loadSavedIndex(owner)),
		Date:  time.Now().Format("Monday, January 2"),
	})
}

func handleSavedView(w http.ResponseWriter, r *http.Request) {
	owner := savedOwner(r)
	if owner == "" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	rec, err := loadSavedRecord(owner, id)
	if err != nil {
		renderTemplate(w, http.StatusNotFound, baseTemplate, templateData{
			Mode:  "error",
			Title: "Saved item not found",
			Error: "This saved item does not exist on this device.",
		})
		return
	}

	var cfg map[string]any
	if sites, err := loadSites(); err == nil {
		if u, err := url.Parse(rec.Result.SourceURL); err == nil {
			cfg = sites[u.Host]
		}
	}
	data := dataForResult(&rec.Result, cfg, liveMode(r))
	data.SavedID = rec.Entry.ID
	renderTemplate(w, http.StatusOK, baseTemplate, data)
}

func handleSavedAsset(w http.ResponseWriter, r *http.Request) {
	owner := savedOwner(r)
	if owner == "" {
		http.NotFound(w, r)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/saved/assets/")
	parts := strings.Split(rest, "/")
	if len(parts) != 3 || parts[0] != owner ||
		!validOwner(parts[0]) || !validSavedID(parts[1]) || !assetNameRe.MatchString(parts[2]) {
		http.NotFound(w, r)
		return
	}
	file := filepath.Join(savedImagesDir(parts[0], parts[1]), parts[2])
	if info, err := os.Stat(file); err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeFile(w, r, file)
}

func hrefTarget(href string) string {
	href = strings.TrimSpace(href)
	if href == "" {
		return ""
	}
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if u.Path == "/view" {
		return strings.TrimSpace(u.Query().Get("url"))
	}
	if u.Scheme == "http" || u.Scheme == "https" {
		return u.String()
	}
	return ""
}

func handleSavedAPI(w http.ResponseWriter, r *http.Request) {
	owner := savedOwner(r)
	if owner == "" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": loadSavedIndex(owner)})
		return
	case http.MethodPost:
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !requireSameOriginAPI(w, r) {
		return
	}

	var body struct {
		Action string `json:"action"`
		Href   string `json:"href"`
		URL    string `json:"url"`
		ID     string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	switch body.Action {
	case "save":
		raw := strings.TrimSpace(body.URL)
		if raw == "" {
			raw = hrefTarget(body.Href)
		}
		target, err := url.Parse(raw)
		if err != nil || target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") {
			http.Error(w, "invalid article URL", http.StatusBadRequest)
			return
		}
		if sites, err := loadSites(); err == nil {
			if cfg, ok := sites[target.Host]; ok && !siteAllowed(cfg, requestPrivateAllowed(r)) {
				http.Error(w, "private provider", http.StatusForbidden)
				return
			}
		}
		res, err := getPage(target, false, false)
		if err != nil {
			http.Error(w, shortErr(err), http.StatusBadGateway)
			return
		}
		if res.Type == PageTypeIndex {
			http.Error(w, "that link is a section, not an article", http.StatusBadRequest)
			return
		}
		entry, err := saveArticle(owner, res)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":     "saved",
			"id":         entry.ID,
			"view_href":  entry.ViewHref,
			"source_url": entry.SourceURL,
		})
	case "delete":
		if !validSavedID(body.ID) {
			http.Error(w, "invalid saved id", http.StatusBadRequest)
			return
		}
		if err := removeSaved(owner, body.ID); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"removed"}`))
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
	}
}
