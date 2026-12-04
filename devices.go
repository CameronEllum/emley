package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Device access control.
//
// Requests from this computer (loopback) are always allowed. Any other client
// must be a device you approved. A device is identified by a random token kept
// in a cookie (only its SHA-256 is stored on disk). The first time an unknown
// device connects it is logged and held as "pending" until you approve it on
// the localhost-only /devices page.

const (
	deviceCookie    = "gw_device"
	devicesFile     = "data/devices.json"
	maxPendingTotal = 100
	maxPendingPerIP = 5
	touchInterval   = time.Minute
	statusPending   = "pending"
	statusApproved  = "approved"
	statusDenied    = "denied"
)

type deviceRec struct {
	Hash          string    `json:"hash"` // hex SHA-256 of the cookie token
	Name          string    `json:"name,omitempty"`
	Status        string    `json:"status"`
	PrivateAccess bool      `json:"private_access,omitempty"`
	FirstSeen     time.Time `json:"first_seen"`
	LastSeen      time.Time `json:"last_seen"`
	IP            string    `json:"ip"`
	MAC           string    `json:"mac,omitempty"`
	UserAgent     string    `json:"user_agent,omitempty"`
}

func (d *deviceRec) id() string   { return d.Hash[:16] }
func (d *deviceRec) code() string { return strings.ToUpper(d.Hash[:6]) }

type deviceStore struct {
	mu    sync.Mutex
	path  string
	items []*deviceRec
}

var devices = newDeviceStore(devicesFile)

var accessLogFile = "data/access.log"

func newDeviceStore(path string) *deviceStore {
	s := &deviceStore{path: path}
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &s.items)
	}
	return s
}

// saveLocked persists the store. Caller holds s.mu.
func (s *deviceStore) saveLocked() {
	raw, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, s.path)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// lookup returns a copy of the record for a cookie token and refreshes LastSeen.
func (s *deviceStore) lookup(token string) (deviceRec, bool) {
	if len(token) != 64 {
		return deviceRec{}, false
	}
	h := hashToken(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.items {
		if d.Hash == h {
			if now := time.Now(); now.Sub(d.LastSeen) > touchInterval {
				d.LastSeen = now
				s.saveLocked()
			}
			return *d, true
		}
	}
	return deviceRec{}, false
}

// create registers a new pending device, or reports false when limits are hit.
func (s *deviceStore) create(ip, mac, ua string) (token string, rec deviceRec, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending, perIP := 0, 0
	for _, d := range s.items {
		if d.Status == statusPending {
			pending++
			if d.IP == ip {
				perIP++
			}
		}
	}
	if pending >= maxPendingTotal || perIP >= maxPendingPerIP {
		return "", deviceRec{}, false
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", deviceRec{}, false
	}
	token = hex.EncodeToString(buf)
	if len(ua) > 200 {
		ua = ua[:200]
	}
	now := time.Now()
	d := &deviceRec{Hash: hashToken(token), Status: statusPending, FirstSeen: now, LastSeen: now, IP: ip, MAC: mac, UserAgent: ua}
	s.items = append(s.items, d)
	s.saveLocked()
	return token, *d, true
}

func (s *deviceStore) snapshot() []deviceRec {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]deviceRec, len(s.items))
	for i, d := range s.items {
		out[i] = *d
	}
	return out
}

func (s *deviceStore) pendingCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, d := range s.items {
		if d.Status == statusPending {
			n++
		}
	}
	return n
}

// apply performs an admin action on the device with the given id.
func (s *deviceStore) apply(action, id, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, d := range s.items {
		if d.id() != id {
			continue
		}
		switch action {
		case "approve":
			d.Status = statusApproved
		case "deny":
			d.Status = statusDenied
		case "forget":
			s.items = append(s.items[:i], s.items[i+1:]...)
		case "rename":
			name = strings.TrimSpace(name)
			if len(name) > 60 {
				name = name[:60]
			}
			d.Name = name
		case "private_on":
			d.PrivateAccess = true
		case "private_off":
			d.PrivateAccess = false
		default:
			return fmt.Errorf("unknown action %q", action)
		}
		s.saveLocked()
		logAccess("admin: %s device %s (%s)", action, d.code(), d.IP)
		return nil
	}
	return fmt.Errorf("no such device")
}

// logAccess writes to the console log and data/access.log.
func logAccess(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	log.Printf("access: %s", line)
	if err := os.MkdirAll(filepath.Dir(accessLogFile), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(accessLogFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), line)
}

var macRe = regexp.MustCompile(`(?i)\b[0-9a-f]{2}([:-])[0-9a-f]{2}(?:[:-][0-9a-f]{2}){4}\b`)

// lookupMAC does a best-effort ARP-table lookup for an IPv4 client on the same
// subnet. The result is informational only (MACs are spoofable/randomised).
func lookupMAC(ip string) string {
	if p := net.ParseIP(ip); p == nil || p.To4() == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "arp", "-a").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if fields[0] == ip || strings.Contains(line, "("+ip+")") {
			if m := macRe.FindString(line); m != "" {
				return strings.ToLower(strings.ReplaceAll(m, "-", ":"))
			}
		}
	}
	return ""
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// gateWriter lets renderTemplate know whether the current request is local.
type gateWriter struct {
	http.ResponseWriter
	local bool
}

func requestIsLocal(w http.ResponseWriter) bool {
	gw, ok := w.(*gateWriter)
	return ok && gw.local
}

// requestPrivateAllowed reports whether the requester may use private
// providers: always on localhost, otherwise only approved devices that the
// owner has granted private access.
func requestPrivateAllowed(r *http.Request) bool {
	if isLocalRequest(r) {
		return true
	}
	c, err := r.Cookie(deviceCookie)
	if err != nil {
		return false
	}
	rec, ok := devices.lookup(c.Value)
	return ok && rec.Status == statusApproved && rec.PrivateAccess
}

// accessGate enforces device approval for every non-local request.
func accessGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		local := isLocalRequest(r)
		gw := &gateWriter{ResponseWriter: w, local: local}
		if local || loadSettings().Access.Mode == "open" {
			next.ServeHTTP(gw, r)
			return
		}

		// The stylesheets are needed by the pending page and are harmless.
		if r.URL.Path == "/static/style.css" || r.URL.Path == "/themes.css" {
			next.ServeHTTP(gw, r)
			return
		}

		// The localhost-only admin surface does not exist for remote clients,
		// except the provider-request submission endpoint (approved devices may
		// ask for providers; managing requests stays local).
		if r.URL.Path == "/devices" ||
			(strings.HasPrefix(r.URL.Path, "/api/") &&
				!strings.HasPrefix(r.URL.Path, "/api/provider-request") &&
				!strings.HasPrefix(r.URL.Path, "/api/saved")) {
			http.NotFound(w, r)
			return
		}

		var rec deviceRec
		known := false
		if c, err := r.Cookie(deviceCookie); err == nil {
			rec, known = devices.lookup(c.Value)
		}
		if known && rec.Status == statusApproved {
			next.ServeHTTP(gw, r)
			return
		}
		if known && rec.Status == statusDenied {
			http.Error(w, "Access denied.", http.StatusForbidden)
			return
		}

		if !known {
			ip := clientIP(r)
			token, created, ok := devices.create(ip, lookupMAC(ip), r.UserAgent())
			if !ok {
				http.Error(w, "Too many pending requests. Try again later.", http.StatusTooManyRequests)
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name: deviceCookie, Value: token, Path: "/",
				MaxAge: 2 * 365 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteLaxMode,
			})
			rec = created
			logAccess("NEW DEVICE pending code=%s ip=%s mac=%s ua=%q path=%s - approve at http://localhost:%d/devices",
				rec.code(), ip, orDash(rec.MAC), rec.UserAgent, r.URL.Path, loadSettings().Gateway.Port)
		}

		if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprintf(w, pendingPage, html.EscapeString(loadSettings().Gateway.Title), rec.code())
			return
		}
		http.Error(w, "Device pending approval.", http.StatusForbidden)
	})
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// pendingPage is shown to unapproved devices. It reloads itself so the real
// page appears as soon as the device is approved.
const pendingPage = `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<meta http-equiv="refresh" content="8">
<title>Waiting for approval</title>
<link rel="stylesheet" href="/static/style.css"></head>
<body><main>
<div class="error-page">
<p class="kicker">%s</p>
<h1>This device is waiting for approval</h1>
<p>The request has been logged. The owner needs to approve this device before it can use the gateway. This page will reload automatically.</p>
<p>Device code: <strong class="device-code">%s</strong></p>
</div></main></body></html>`

// ---- localhost-only admin ----

type deviceView struct {
	ID, Code, Name, Status, IP, MAC, UserAgent, FirstSeen, LastSeen string
	PrivateAccess                                                   bool
}

func toDeviceViews() []deviceView {
	recs := devices.snapshot()
	views := make([]deviceView, 0, len(recs))
	for i := len(recs) - 1; i >= 0; i-- { // newest first
		d := recs[i]
		views = append(views, deviceView{
			ID: d.id(), Code: d.code(), Name: d.Name, Status: d.Status, IP: d.IP,
			MAC: d.MAC, UserAgent: d.UserAgent, PrivateAccess: d.PrivateAccess,
			FirstSeen: d.FirstSeen.Local().Format("Jan 2, 3:04 PM"),
			LastSeen:  d.LastSeen.Local().Format("Jan 2, 3:04 PM"),
		})
	}
	return views
}

// signature summarises the device set for change detection (auto-refresh).
func (s *deviceStore) signature() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := sha256.New()
	for _, d := range s.items {
		fmt.Fprintf(h, "%s|%s\n", d.id(), d.Status)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// handleDevicesPendingAPI reports the pending-device signature to the local
// devices page so it can refresh itself without a manual reload.
func handleDevicesPendingAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !isLocalRequest(r) || !isLoopbackHost(r.Host) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"pending":   devices.pendingCount(),
		"signature": devices.signature(),
	})
}

func handleDevicesPage(w http.ResponseWriter, r *http.Request) {
	if !isLocalRequest(r) || !isLoopbackHost(r.Host) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	renderTemplate(w, http.StatusOK, baseTemplate, templateData{
		Mode:        "devices",
		Title:       "Devices",
		Devices:     toDeviceViews(),
		ConnectURLs: lanURLs(),
		LocalURL:    localAdminURL(),
	})
}

// lanURLs lists the gateway addresses other devices on the same network can use.
func lanURLs() []string {
	port := loadSettings().Gateway.Port
	seen := map[string]bool{}
	var out []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			u := fmt.Sprintf("http://%s:%d", ip4.String(), port)
			if !seen[u] {
				seen[u] = true
				out = append(out, u)
			}
		}
	}
	sort.Strings(out)
	return out
}

func localAdminURL() string {
	return fmt.Sprintf("http://localhost:%d/devices", loadSettings().Gateway.Port)
}

func handleDevicesAPI(w http.ResponseWriter, r *http.Request) {
	if !requireLocalAPI(w, r) {
		return
	}
	var body struct {
		Action string `json:"action"`
		ID     string `json:"id"`
		Name   string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := devices.apply(body.Action, body.ID, body.Name); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}
