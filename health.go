package main

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// Recipe health monitoring. The background warmer records one status per
// provider, so localhost pages can flag a broken recipe next to "Fix recipe"
// instead of waiting for a blank section.

type healthView struct {
	Known   bool
	Status  string // ok | empty | archive | suspect | error | unknown
	Label   string
	Detail  string
	Checked string
	Tooltip string
	Cards   int
	LastOK  string
}

type healthRecord struct {
	Status  string
	Detail  string
	Cards   int
	Checked time.Time
	LastOK  time.Time
}

type healthStore struct {
	mu    sync.Mutex
	items map[string]healthRecord
}

var health = &healthStore{items: make(map[string]healthRecord)}

func (h *healthStore) record(host string, res *PageResult, err error, issues []string) {
	if host == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	rec := h.items[host]
	now := time.Now()
	rec.Checked = now

	if err != nil {
		rec.Status = "error"
		rec.Detail = shortErr(err)
		if !rec.LastOK.IsZero() {
			rec.Detail += " · last good " + rec.LastOK.Local().Format("Jan 2, 3:04 PM")
		}
	} else if res != nil {
		rec.Cards = len(res.Cards)
		switch {
		case res.FetchedFrom != "":
			rec.Status = "archive"
			rec.Detail = res.FetchedFrom
		case len(res.Cards) == 0:
			rec.Status = "empty"
			rec.Detail = "0 story cards extracted"
		case len(issues) > 0:
			rec.Status = "suspect"
			rec.Detail = strings.Join(issues, " · ")
		default:
			rec.Status = "ok"
			rec.Detail = ""
		}
		if rec.Status == "ok" || rec.Status == "archive" {
			rec.LastOK = now
		}
	}
	h.items[host] = rec
}

func (h *healthStore) get(host string) healthView {
	h.mu.Lock()
	defer h.mu.Unlock()

	rec, ok := h.items[host]
	if !ok {
		return healthView{Status: "unknown", Label: "Not checked yet"}
	}
	v := healthView{
		Known:   true,
		Status:  rec.Status,
		Detail:  rec.Detail,
		Cards:   rec.Cards,
		Checked: rec.Checked.Local().Format("Jan 2, 3:04 PM"),
	}
	switch rec.Status {
	case "ok":
		v.Label = fmt.Sprintf("%d stories", rec.Cards)
	case "empty":
		v.Label = "0 stories extracted"
	case "archive":
		v.Label = fmt.Sprintf("Archive fallback · %d stories", rec.Cards)
	case "suspect":
		v.Label = fmt.Sprintf("Recipe needs review · %d stories", rec.Cards)
	case "error":
		v.Label = "Live fetch failed"
	default:
		v.Label = "Not checked yet"
	}
	if !rec.LastOK.IsZero() {
		v.LastOK = rec.LastOK.Local().Format("Jan 2, 3:04 PM")
	}

	parts := []string{v.Label}
	if v.Detail != "" {
		parts = append(parts, v.Detail)
	}
	if v.Checked != "" {
		parts = append(parts, "checked "+v.Checked)
	}
	v.Tooltip = strings.Join(parts, " · ")
	return v
}
