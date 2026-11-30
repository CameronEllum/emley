package main

import (
	"net/http"
	"os"
	"path/filepath"
)

// PWA manifest is served from the site root so its scope covers the whole
// gateway and the Android share sheet can target /view.
func handleManifest(w http.ResponseWriter, r *http.Request) {
	raw, err := os.ReadFile(filepath.Join("static", "manifest.webmanifest"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "max-age=3600")
	_, _ = w.Write(raw)
}

// Service worker is served at /sw.js so it can control the root scope.
func handleServiceWorker(w http.ResponseWriter, r *http.Request) {
	raw, err := os.ReadFile(filepath.Join("static", "sw.js"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Service-Worker-Allowed", "/")
	_, _ = w.Write(raw)
}
