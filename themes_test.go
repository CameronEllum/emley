package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseThemeFile(t *testing.T) {
	css := "/* name: Broadsheet */\n/* light: #f6f1e6 */\n/* dark: #181512 */\n:root[data-style=\"broadsheet\"] { --paper: #f6f1e6; }\n"
	info := parseThemeFile("broadsheet", css)
	if info.Name != "Broadsheet" {
		t.Errorf("Name = %q, want Broadsheet", info.Name)
	}
	if info.LightColor != "#f6f1e6" || info.DarkColor != "#181512" {
		t.Errorf("colors = (%q, %q), want (#f6f1e6, #181512)", info.LightColor, info.DarkColor)
	}

	// Invalid color falls back to defaults; missing name falls back to title-cased ID.
	fallback := parseThemeFile("yorkshire-moor", "/* light: notacolor */\n")
	if fallback.Name != "Yorkshire Moor" {
		t.Errorf("fallback Name = %q, want Yorkshire Moor", fallback.Name)
	}
	if fallback.LightColor != "#ffffff" || fallback.DarkColor != "#0e1013" {
		t.Errorf("fallback colors = (%q, %q)", fallback.LightColor, fallback.DarkColor)
	}
}

func TestLoadThemesAndHandler(t *testing.T) {
	themes := loadThemes()
	if len(themes) < 2 || themes[0].ID != "default" {
		t.Fatalf("expected default + starter themes, got %+v", themes)
	}
	found := map[string]bool{}
	for _, th := range themes {
		found[th.ID] = true
	}
	for _, want := range []string{"default", "broadsheet", "pennine", "slate"} {
		if !found[want] {
			t.Errorf("missing theme %q", want)
		}
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/themes.css", nil)
	handleThemesCSS(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/css") {
		t.Errorf("Content-Type = %q", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `data-style="broadsheet"`) || !strings.Contains(body, `[data-theme="dark"]`) {
		t.Errorf("expected broadsheet light+dark rules in /themes.css")
	}
}
