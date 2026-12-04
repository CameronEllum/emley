package main

import (
	"fmt"
	"net"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

const settingsPath = "settings.yaml"

// Settings is the app-level configuration (settings.yaml at the repo root).
type Settings struct {
	Gateway struct {
		Title           string `yaml:"title"`
		Host            string `yaml:"host"`
		Port            int    `yaml:"port"`
		CacheTTLMinutes int    `yaml:"cache_ttl_minutes"`
		DefaultTheme    string `yaml:"default_theme"`
	} `yaml:"gateway"`
	Live struct {
		DefaultMode string `yaml:"default_mode"`
	} `yaml:"live"`
	Layout struct {
		HeroCount      int `yaml:"hero_count"`
		MoreCount      int `yaml:"more_count"`
		SectionCount   int `yaml:"section_count"`
		DashboardCount int `yaml:"dashboard_count"`
	} `yaml:"layout"`
	Access struct {
		Mode string `yaml:"mode"` // "approve" (default) | "open"
	} `yaml:"access"`
	Saved struct {
		CacheImages bool `yaml:"cache_images"`
		MaxImages   int  `yaml:"max_images"`
	} `yaml:"saved"`
	Warm struct {
		Enabled        bool `yaml:"enabled"`
		StaggerSeconds int  `yaml:"stagger_seconds"`
	} `yaml:"warm"`
	FixRecipe struct {
		Command string   `yaml:"command"`
		Args    []string `yaml:"args"`
		DryRun  bool     `yaml:"dry_run"`
		Prompt  string   `yaml:"prompt"`
	} `yaml:"fix_recipe"`
	ProviderRequests struct {
		Prompt string `yaml:"prompt"`
	} `yaml:"provider_requests"`
}

// loadSettings reads settings.yaml fresh (hot-reload) and fills defaults for
// anything missing.
func loadSettings() *Settings {
	s := &Settings{}
	// Defaults applied before unmarshalling so explicit zero values survive:
	// more_count 0 means "all remaining stories"; section_count 0 means all.
	s.Layout.HeroCount = 7
	s.Layout.MoreCount = 0
	s.Layout.SectionCount = 6
	s.Layout.DashboardCount = 8
	s.Saved.CacheImages = true
	s.Saved.MaxImages = 40
	s.Warm.Enabled = true
	s.Warm.StaggerSeconds = 2
	raw, err := os.ReadFile(settingsPath)
	if err == nil {
		_ = yaml.Unmarshal(raw, s)
	}

	if s.Gateway.Title == "" {
		s.Gateway.Title = "Local News Gateway"
	}
	if s.Gateway.Port == 0 {
		s.Gateway.Port = 18080
	}
	if s.Gateway.CacheTTLMinutes <= 0 {
		s.Gateway.CacheTTLMinutes = 3
	}
	if s.Gateway.DefaultTheme == "" {
		s.Gateway.DefaultTheme = "default"
	}
	if s.Access.Mode != "open" {
		s.Access.Mode = "approve"
	}
	if s.Live.DefaultMode != "bar" && s.Live.DefaultMode != "hide" {
		s.Live.DefaultMode = "bar"
	}
	if s.Layout.HeroCount <= 0 {
		s.Layout.HeroCount = 7
	}
	if s.Layout.MoreCount < 0 {
		s.Layout.MoreCount = 0
	}
	if s.Layout.SectionCount < 0 {
		s.Layout.SectionCount = 6
	}
	if s.Layout.DashboardCount <= 0 {
		s.Layout.DashboardCount = 8
	}
	if s.Saved.MaxImages <= 0 {
		s.Saved.MaxImages = 40
	}
	if s.Warm.StaggerSeconds <= 0 {
		s.Warm.StaggerSeconds = 2
	}
	if s.FixRecipe.Command == "" {
		s.FixRecipe.Command = "cmd"
		s.FixRecipe.Args = []string{"/C", "start", "", "opencode", "run"}
	}
	if s.FixRecipe.Prompt == "" {
		s.FixRecipe.Prompt = "Fix the news-gateway recipe for {site} ({target}). Recipe: {recipe}."
	}
	return s
}

func (s *Settings) cacheTTL() time.Duration {
	return time.Duration(s.Gateway.CacheTTLMinutes) * time.Minute
}

func (s *Settings) listenAddr() string {
	// Empty host = all interfaces (LAN-reachable); "127.0.0.1" = this machine only.
	return net.JoinHostPort(s.Gateway.Host, fmt.Sprintf("%d", s.Gateway.Port))
}
