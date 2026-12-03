package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type recipeCheckItem struct {
	Host    string   `json:"host"`
	Name    string   `json:"name"`
	Status  string   `json:"status"`
	Cards   int      `json:"cards"`
	Issues  []string `json:"issues,omitempty"`
	Error   string   `json:"error,omitempty"`
	Checked string   `json:"checked"`
}

// handleRecipeCheck fetches every provider live and reports card counts,
// validation issues and promo leakage. Localhost only; used by
// scripts/check-recipes.ps1.
func handleRecipeCheck(w http.ResponseWriter, r *http.Request) {
	if !isLocalRequest(r) || !isLoopbackHost(r.Host) {
		http.NotFound(w, r)
		return
	}
	sites, err := loadSites()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	hosts := sortedHosts(sites)
	if host := strings.TrimSpace(r.URL.Query().Get("host")); host != "" {
		if _, ok := sites[host]; !ok {
			http.Error(w, "unknown provider", http.StatusNotFound)
			return
		}
		hosts = []string{host}
	}

	items := make([]recipeCheckItem, 0, len(hosts))
	for _, host := range hosts {
		cfg := sites[host]
		item := recipeCheckItem{Host: host, Name: siteName(host, cfg)}
		target, perr := url.Parse(homeURL(host, cfg))
		if perr != nil {
			item.Status = "error"
			item.Error = perr.Error()
			item.Checked = time.Now().Format("Jan 2, 3:04 PM")
			items = append(items, item)
			continue
		}

		res, ferr := getPage(target, true, false)
		var issues []string
		if ferr != nil {
			item.Status = "error"
			item.Error = shortErr(ferr)
		} else {
			item.Cards = len(res.Cards)
			issues = validateResult(res, cfg)
			item.Issues = issues
			switch {
			case res.FetchedFrom != "":
				item.Status = "archive"
			case len(res.Cards) == 0:
				item.Status = "empty"
			case len(issues) > 0:
				item.Status = "suspect"
			default:
				item.Status = "ok"
			}
			health.record(host, res, nil, issues)
		}
		item.Checked = time.Now().Format("Jan 2, 3:04 PM")
		items = append(items, item)
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
}
