package main

import (
	"encoding/json"
	"html/template"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// logoStore keeps resolved provider logos on disk so the gateway list is
// consistent across restarts and independent of the story cache's short TTL.
type storedLogo struct {
	URL     string    `json:"url,omitempty"`
	HTML    string    `json:"html,omitempty"`
	Updated time.Time `json:"updated"`
}

type logoStoreT struct {
	mu    sync.RWMutex
	path  string
	items map[string]storedLogo
}

var logoStore = newLogoStore(filepath.Join("data", "logos.json"))

func newLogoStore(path string) *logoStoreT {
	s := &logoStoreT{path: path, items: make(map[string]storedLogo)}
	s.load()
	return s
}

func (s *logoStoreT) load() {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var parsed map[string]storedLogo
	if json.Unmarshal(raw, &parsed) == nil {
		s.items = parsed
	}
}

func (s *logoStoreT) get(host string) (string, template.HTML) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.items[host]
	if !ok {
		return "", ""
	}
	return item.URL, template.HTML(item.HTML)
}

func (s *logoStoreT) set(host, url string, html template.HTML) {
	if host == "" || (url == "" && html == "") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.items[host]
	if current.URL == url && current.HTML == string(html) {
		return
	}
	s.items[host] = storedLogo{URL: url, HTML: string(html), Updated: time.Now()}
	s.saveLocked()
}

func (s *logoStoreT) saveLocked() {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return
	}
	raw, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(s.path, raw, 0o644)
}
