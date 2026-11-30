package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var execCommand = exec.Command

// Provider requests: any approved device (or localhost) can ask for a new
// provider. The owner sees them at /requests and can launch an opencode agent
// to create the recipe with one click.

const (
	requestsFile        = "data/requests.json"
	requestStatusNew    = "pending"
	requestStatusCreate = "creating"
	requestStatusDone   = "done"
	requestStatusDeny   = "declined"
	maxPendingRequests  = 100
	maxPendingPerOwner  = 5
)

type providerRequest struct {
	ID      string    `json:"id"`
	URL     string    `json:"url"`
	Name    string    `json:"name,omitempty"`
	Note    string    `json:"note,omitempty"`
	Status  string    `json:"status"`
	Owner   string    `json:"owner"`
	IP      string    `json:"ip"`
	Created time.Time `json:"created"`
}

type requestStore struct {
	mu    sync.Mutex
	path  string
	items []*providerRequest
}

var providerRequests = newRequestStore(requestsFile)

func newRequestStore(path string) *requestStore {
	s := &requestStore{path: path}
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &s.items)
	}
	return s
}

func (s *requestStore) saveLocked() {
	raw, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(s.path, raw, 0o600)
}

func (s *requestStore) list() []providerRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]providerRequest, 0, len(s.items))
	for i := len(s.items) - 1; i >= 0; i-- {
		out = append(out, *s.items[i])
	}
	return out
}

func (s *requestStore) pendingCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.items {
		if r.Status == requestStatusNew {
			n++
		}
	}
	return n
}

func (s *requestStore) create(rawURL, name, note, owner, ip string) (providerRequest, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return providerRequest{}, fmt.Errorf("enter a full http(s) URL")
	}
	name = strings.TrimSpace(name)
	if len(name) > 80 {
		name = name[:80]
	}
	note = strings.TrimSpace(note)
	if len(note) > 300 {
		note = note[:300]
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	pending, perOwner := 0, 0
	for _, r := range s.items {
		if r.Status == requestStatusNew {
			pending++
			if r.Owner == owner {
				perOwner++
			}
		}
	}
	if pending >= maxPendingRequests || perOwner >= maxPendingPerOwner {
		return providerRequest{}, fmt.Errorf("too many pending requests")
	}

	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return providerRequest{}, err
	}
	rec := &providerRequest{
		ID:      hex.EncodeToString(buf),
		URL:     u.String(),
		Name:    name,
		Note:    note,
		Status:  requestStatusNew,
		Owner:   owner,
		IP:      ip,
		Created: time.Now(),
	}
	s.items = append(s.items, rec)
	s.saveLocked()
	return *rec, nil
}

func (s *requestStore) setStatus(id, status string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.items {
		if r.ID == id {
			r.Status = status
			s.saveLocked()
			return nil
		}
	}
	return fmt.Errorf("no such request")
}

func (s *requestStore) get(id string) (providerRequest, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.items {
		if r.ID == id {
			return *r, true
		}
	}
	return providerRequest{}, false
}

func (s *requestStore) remove(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.items {
		if r.ID == id {
			s.items = append(s.items[:i], s.items[i+1:]...)
			s.saveLocked()
			return true
		}
	}
	return false
}

// ownerKey identifies the requester for "my requests" filtering.
func ownerKey(r *http.Request) string {
	if c, err := r.Cookie(deviceCookie); err == nil {
		if rec, ok := devices.lookup(c.Value); ok {
			return rec.id()
		}
	}
	return "ip:" + clientIP(r)
}

type requestView struct {
	ID, URL, Name, Note, Status, IP, Created, Host string
}

func toRequestViews(recs []providerRequest, local bool, owner string) []requestView {
	views := make([]requestView, 0, len(recs))
	for _, r := range recs {
		if !local && r.Owner != owner {
			continue
		}
		host := r.URL
		if u, err := url.Parse(r.URL); err == nil {
			host = u.Host
		}
		views = append(views, requestView{
			ID: r.ID, URL: r.URL, Name: r.Name, Note: r.Note, Status: r.Status,
			IP: r.IP, Created: r.Created.Local().Format("Jan 2, 3:04 PM"), Host: host,
		})
	}
	sort.SliceStable(views, func(i, j int) bool { return views[i].Created > views[j].Created })
	return views
}

func handleRequestsPage(w http.ResponseWriter, r *http.Request) {
	owner := ownerKey(r)
	local := requestIsLocal(w)
	w.Header().Set("Cache-Control", "no-store")
	renderTemplate(w, http.StatusOK, baseTemplate, templateData{
		Mode:     "requests",
		Title:    "Provider requests",
		Requests: toRequestViews(providerRequests.list(), local, owner),
	})
}

// requireRequestAPI allows same-origin POSTs from any client the access gate
// admitted (approved devices and localhost).
func requireRequestAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return false
	}
	if r.Header.Get("X-Gateway-Request") != "1" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return false
		}
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	return true
}

func handleProviderRequestSubmit(w http.ResponseWriter, r *http.Request) {
	if !requireRequestAPI(w, r) {
		return
	}
	var body struct {
		URL  string `json:"url"`
		Name string `json:"name"`
		Note string `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	rec, err := providerRequests.create(body.URL, body.Name, body.Note, ownerKey(r), clientIP(r))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	logAccess("provider request %s from %s: %s", rec.ID, clientIP(r), rec.URL)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "id": rec.ID})
}

func handleProviderRequestAction(w http.ResponseWriter, r *http.Request) {
	if !requireLocalAPI(w, r) {
		return
	}
	var body struct {
		ID     string `json:"id"`
		Action string `json:"action"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	switch body.Action {
	case "decline":
		if err := providerRequests.setStatus(body.ID, requestStatusDeny); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	case "done":
		if err := providerRequests.setStatus(body.ID, requestStatusDone); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	case "delete":
		if !providerRequests.remove(body.ID) {
			http.Error(w, "no such request", http.StatusBadRequest)
			return
		}
	case "create":
		rec, ok := providerRequests.get(body.ID)
		if !ok {
			http.Error(w, "no such request", http.StatusBadRequest)
			return
		}
		settings := loadSettings()
		if err := launchAgent(settings, buildProviderPrompt(settings, rec)); err != nil {
			http.Error(w, "could not start opencode: "+err.Error(), http.StatusInternalServerError)
			return
		}
		_ = providerRequests.setStatus(body.ID, requestStatusCreate)
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

// launchAgent spawns the configured opencode command with the prompt appended.
func launchAgent(settings *Settings, prompt string) error {
	args := append(append([]string{}, settings.FixRecipe.Args...), prompt)
	cmd := execCommand(settings.FixRecipe.Command, args...)
	if wd, err := os.Getwd(); err == nil {
		cmd.Dir = wd
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// buildProviderPrompt fills the hot-reloadable provider-request prompt.
func buildProviderPrompt(settings *Settings, rec providerRequest) string {
	project := ""
	if wd, err := os.Getwd(); err == nil {
		project = wd
	}
	host := rec.URL
	if u, err := url.Parse(rec.URL); err == nil {
		host = u.Host
	}
	name := rec.Name
	if name == "" {
		name = host
	}
	replacer := strings.NewReplacer(
		"{project}", project,
		"{url}", rec.URL,
		"{host}", host,
		"{name}", name,
		"{note}", rec.Note,
		"{date}", time.Now().Format("2006-01-02"),
	)
	prompt := strings.TrimSpace(replacer.Replace(settings.ProviderRequests.Prompt))
	if prompt == "" {
		prompt = defaultProviderPrompt
		prompt = strings.NewReplacer("{project}", project, "{url}", rec.URL, "{host}", host).Replace(prompt)
	}
	return prompt
}

const defaultProviderPrompt = `You are working in the news-gateway Go project at {project}.

Create a provider recipe for {url} (host {host}).

Read recipes/README.md first and follow it. Create one new YAML file in recipes/
with visibility "public" unless the request says otherwise. Choose selectors for
the front page and articles, then verify with go build ./... and go vet ./... and
by fetching http://localhost:18080/view?url=<encoded url>&refresh=1 until the
provider page and an article render correctly. Do not modify other recipes,
settings.yaml, or go_news_gateway_implementation_plan.md. Report the selectors
and what the page renders.`
