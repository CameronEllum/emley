package main

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	themesDir        = "themes"
	privateThemesDir = "themes/private"
)

// themeInfo describes an available visual theme. Every theme supports both
// light and dark modes (controlled by data-theme="light|dark"), while the
// theme itself is selected via data-style="<ID>" on <html>.
type themeInfo struct {
	ID         string
	Name       string
	LightColor string
	DarkColor  string
	CSS        string
}

var (
	themeIDRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	themeMetaRe = regexp.MustCompile(`(?m)^\s*/\*\s*(name|light|dark)\s*:\s*([^*]+?)\s*\*/`)
	hexColorRe  = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)
)

// loadThemes scans themes/*.css and themes/private/*.css on disk (hot-reloaded
// per request). The built-in "default" theme is always returned first.
func loadThemes() []themeInfo {
	out := []themeInfo{{
		ID:         "default",
		Name:       "Default",
		LightColor: "#ffffff",
		DarkColor:  "#0e1013",
	}}

	seen := map[string]bool{"default": true}
	var custom []themeInfo
	for _, dir := range []string{themesDir, privateThemesDir} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".css") {
				continue
			}
			id := strings.ToLower(strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name())))
			if !themeIDRe.MatchString(id) || seen[id] {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				continue
			}
			seen[id] = true
			custom = append(custom, parseThemeFile(id, string(raw)))
		}
	}

	sort.Slice(custom, func(i, j int) bool {
		return strings.ToLower(custom[i].Name) < strings.ToLower(custom[j].Name)
	})
	return append(out, custom...)
}

func parseThemeFile(id, raw string) themeInfo {
	info := themeInfo{
		ID:         id,
		Name:       titleCaseID(id),
		LightColor: "#ffffff",
		DarkColor:  "#0e1013",
		CSS:        raw,
	}
	// Only inspect the leading portion for metadata comments.
	head := raw
	if len(head) > 1024 {
		head = head[:1024]
	}
	for _, m := range themeMetaRe.FindAllStringSubmatch(head, -1) {
		key := strings.ToLower(strings.TrimSpace(m[1]))
		val := strings.TrimSpace(m[2])
		switch key {
		case "name":
			if val != "" && len(val) <= 40 {
				info.Name = val
			}
		case "light":
			if hexColorRe.MatchString(val) {
				info.LightColor = val
			}
		case "dark":
			if hexColorRe.MatchString(val) {
				info.DarkColor = val
			}
		}
	}
	return info
}

func titleCaseID(id string) string {
	parts := strings.FieldsFunc(id, func(r rune) bool { return r == '-' || r == '_' })
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	if len(parts) == 0 {
		return id
	}
	return strings.Join(parts, " ")
}

// handleThemesCSS serves all custom themes concatenated in one hot-reloaded
// stylesheet so switching themes in the browser requires zero network requests.
func handleThemesCSS(w http.ResponseWriter, r *http.Request) {
	themes := loadThemes()
	var buf bytes.Buffer
	for _, t := range themes {
		if t.CSS == "" {
			continue
		}
		buf.WriteString("/* theme: ")
		buf.WriteString(t.ID)
		buf.WriteString(" */\n")
		buf.WriteString(t.CSS)
		if !strings.HasSuffix(t.CSS, "\n") {
			buf.WriteByte('\n')
		}
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}
