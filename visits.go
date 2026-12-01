package main

import (
	"database/sql"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
	_ "modernc.org/sqlite"
)

// Visit tracking. One row per successful /view request, grouped for the stats
// page by the registrable ("root") domain and by the requesting device.
const visitsDBPath = "data/visits.db"

var (
	visitDB    *sql.DB
	visitDBErr error
)

func initVisits() {
	if err := os.MkdirAll("data", 0o755); err != nil {
		visitDBErr = err
		log.Printf("visits: %v", err)
		return
	}
	db, err := sql.Open("sqlite", visitsDBPath)
	if err != nil {
		visitDBErr = err
		log.Printf("visits: %v", err)
		return
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		visitDBErr = err
		log.Printf("visits: %v", err)
		_ = db.Close()
		return
	}
	for _, stmt := range []string{
		`PRAGMA journal_mode = WAL`,
		`PRAGMA busy_timeout = 5000`,
		`CREATE TABLE IF NOT EXISTS visits (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ts INTEGER NOT NULL,
			day TEXT NOT NULL,
			owner TEXT NOT NULL,
			domain TEXT NOT NULL,
			host TEXT NOT NULL,
			url TEXT NOT NULL,
			kind TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_visits_owner_day ON visits(owner, day)`,
		`CREATE INDEX IF NOT EXISTS idx_visits_domain_day ON visits(domain, day)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			visitDBErr = err
			log.Printf("visits: schema: %v", err)
			_ = db.Close()
			return
		}
	}
	visitDB = db
	log.Printf("visits: tracking enabled at %s", visitsDBPath)
}

// rootDomain returns the registrable domain for a host, e.g.
// www.theguardian.com -> theguardian.com.
func rootDomain(host string) string {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" {
		return ""
	}
	if domain, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return domain
	}
	return host
}

// visitOwner identifies the device for stats. Localhost is "local"; approved
// LAN devices use their device id; open-mode clients share "anonymous".
func visitOwner(r *http.Request) string {
	if owner := savedOwner(r); owner != "" {
		return owner
	}
	return "anonymous"
}

func recordVisit(r *http.Request, target *url.URL, res *PageResult) {
	if visitDB == nil || target == nil || res == nil {
		return
	}
	domain := rootDomain(target.Hostname())
	if domain == "" {
		return
	}
	now := time.Now()
	_, err := visitDB.Exec(
		`INSERT INTO visits (ts, day, owner, domain, host, url, kind) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		now.Unix(), now.Format("2006-01-02"), visitOwner(r), domain, target.Host, target.Host+target.Path, string(res.Type),
	)
	if err != nil {
		log.Printf("visits: insert: %v", err)
	}
}

type statsBar struct {
	Label   string
	Date    string
	Count   int
	Percent int
}

type statsDomainRow struct {
	Domain   string
	Today    int
	Week     int
	Month    int
	Total    int
	Last     string
	Selected bool
}

type statsOwnerRow struct {
	Scope    string
	Label    string
	Detail   string
	Today    int
	Week     int
	Total    int
	Last     string
	Selected bool
}

type statsPageData struct {
	Available  bool
	Error      string
	Scope      string
	ScopeLabel string
	All        bool
	CanSeeAll  bool
	Selected   string
	Total      int
	Domains    int
	Today      int
	Week       int
	Daily      []statsBar
	Weekly     []statsBar
	Rows       []statsDomainRow
	OwnerRows  []statsOwnerRow
}

// statsScope resolves ?scope=all|local|anonymous|<device id>, defaulting to the
// current request's owner.
func statsScope(r *http.Request) string {
	requested := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scope")))
	switch requested {
	case "", "device":
		return visitOwner(r)
	case "all", "local", "anonymous":
		return requested
	default:
		if validOwner(requested) {
			return requested
		}
		return visitOwner(r)
	}
}

func loadStats(r *http.Request) statsPageData {
	data := statsPageData{
		Available: visitDB != nil,
		CanSeeAll: isLocalRequest(r),
	}
	if visitDB == nil {
		if visitDBErr != nil {
			data.Error = "Visit tracking is unavailable: " + shortErr(visitDBErr)
		} else {
			data.Error = "Visit tracking is unavailable."
		}
		return data
	}

	scope := statsScope(r)
	data.Scope = scope
	data.All = scope == "all"
	data.Selected = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	now := time.Now()
	today := now.Format("2006-01-02")
	weekStart := startOfWeek(now).Format("2006-01-02")
	monthStart := now.AddDate(0, 0, -29).Format("2006-01-02")
	startDay := now.AddDate(0, 0, -55).Format("2006-01-02")

	ownerWhere, ownerArgs := "", []any{}
	if !data.All {
		ownerWhere = " WHERE owner = ?"
		ownerArgs = append(ownerArgs, scope)
	}

	totals := map[string]int{}
	lastSeen := map[string]int64{}
	rows, err := visitDB.Query(`SELECT domain, COUNT(*), MAX(ts) FROM visits`+ownerWhere+` GROUP BY domain`, ownerArgs...)
	if err != nil {
		data.Available = false
		data.Error = "Could not read visit stats: " + shortErr(err)
		return data
	}
	for rows.Next() {
		var domain string
		var count int
		var last int64
		if err := rows.Scan(&domain, &count, &last); err != nil {
			continue
		}
		totals[domain] = count
		lastSeen[domain] = last
	}
	_ = rows.Close()

	// 56 days covers the 14-day daily chart, 8-week weekly chart and 30-day
	// table column.
	dailyWhere := " WHERE day >= ?"
	dailyArgs := []any{startDay}
	if !data.All {
		dailyWhere += " AND owner = ?"
		dailyArgs = append(dailyArgs, scope)
	}
	daily := map[string]map[string]int{}
	overall := map[string]int{}
	rows, err = visitDB.Query(`SELECT domain, day, COUNT(*) FROM visits`+dailyWhere+` GROUP BY domain, day`, dailyArgs...)
	if err != nil {
		data.Available = false
		data.Error = "Could not read visit stats: " + shortErr(err)
		return data
	}
	for rows.Next() {
		var domain, day string
		var count int
		if err := rows.Scan(&domain, &day, &count); err != nil {
			continue
		}
		if daily[domain] == nil {
			daily[domain] = map[string]int{}
		}
		daily[domain][day] += count
		overall[day] += count
	}
	_ = rows.Close()

	data.Domains = len(totals)
	for domain, total := range totals {
		row := statsDomainRow{
			Domain:   domain,
			Total:    total,
			Last:     formatVisitTime(lastSeen[domain]),
			Selected: domain == data.Selected,
		}
		for day, count := range daily[domain] {
			if day == today {
				row.Today += count
			}
			if day >= weekStart {
				row.Week += count
			}
			if day >= monthStart {
				row.Month += count
			}
		}
		data.Rows = append(data.Rows, row)
	}
	sort.Slice(data.Rows, func(i, j int) bool {
		if data.Rows[i].Total != data.Rows[j].Total {
			return data.Rows[i].Total > data.Rows[j].Total
		}
		return data.Rows[i].Domain < data.Rows[j].Domain
	})

	scopeDaily := overall
	if data.Selected != "" {
		scopeDaily = daily[data.Selected]
		if total, ok := totals[data.Selected]; ok {
			data.Total = total
		}
	} else {
		for _, total := range totals {
			data.Total += total
		}
	}
	for day, count := range scopeDaily {
		if day == today {
			data.Today += count
		}
		if day >= weekStart {
			data.Week += count
		}
	}

	ownerRows, scopeLabel, oerr := loadOwnerRows(scope, startDay, today, weekStart)
	if oerr != nil {
		log.Printf("visits: owner stats: %v", oerr)
		data.Error = "Could not read device stats: " + shortErr(oerr)
	}
	data.OwnerRows = ownerRows
	data.ScopeLabel = scopeLabel

	data.Daily = buildDailyBars(scopeDaily, now, 14)
	data.Weekly = buildWeeklyBars(scopeDaily, now, 8)
	return data
}

// loadOwnerRows builds the household table: every known device (even with zero
// visits), this computer, anonymous clients, and the all-devices aggregate.
func loadOwnerRows(scope, startDay, today, weekStart string) ([]statsOwnerRow, string, error) {
	ownerTotals := map[string]int{}
	ownerLast := map[string]int64{}
	rows, err := visitDB.Query(`SELECT owner, COUNT(*), MAX(ts) FROM visits GROUP BY owner`)
	if err != nil {
		return nil, "", err
	}
	for rows.Next() {
		var owner string
		var count int
		var last int64
		if err := rows.Scan(&owner, &count, &last); err != nil {
			continue
		}
		ownerTotals[owner] = count
		ownerLast[owner] = last
	}
	_ = rows.Close()

	ownerDaily := map[string]map[string]int{}
	rows, err = visitDB.Query(`SELECT owner, day, COUNT(*) FROM visits WHERE day >= ? GROUP BY owner, day`, startDay)
	if err != nil {
		return nil, "", err
	}
	for rows.Next() {
		var owner, day string
		var count int
		if err := rows.Scan(&owner, &day, &count); err != nil {
			continue
		}
		if ownerDaily[owner] == nil {
			ownerDaily[owner] = map[string]int{}
		}
		ownerDaily[owner][day] += count
	}
	_ = rows.Close()

	type deviceInfo struct {
		name, code, ip, status string
	}
	byID := map[string]deviceInfo{}
	for _, d := range devices.snapshot() {
		byID[d.id()] = deviceInfo{name: d.Name, code: d.code(), ip: d.IP, status: d.Status}
	}

	owners := map[string]bool{"local": true}
	for owner := range ownerTotals {
		owners[owner] = true
	}
	for owner := range ownerDaily {
		owners[owner] = true
	}
	for id := range byID {
		owners[id] = true
	}
	if scope != "all" && scope != "local" && scope != "anonymous" {
		owners[scope] = true
	}
	if ownerTotals["anonymous"] > 0 || scope == "anonymous" {
		owners["anonymous"] = true
	}

	rowsOut := make([]statsOwnerRow, 0, len(owners))
	all := statsOwnerRow{Scope: "all", Label: "All devices", Detail: "Every device and browser", Selected: scope == "all"}
	var allLast int64
	for owner := range owners {
		row := statsOwnerRow{Scope: owner, Selected: owner == scope}
		switch owner {
		case "local":
			row.Label = "This computer"
			row.Detail = "localhost"
		case "anonymous":
			row.Label = "Anonymous"
			row.Detail = "open-mode clients"
		default:
			if info, ok := byID[owner]; ok {
				if strings.TrimSpace(info.name) != "" {
					row.Label = info.name
				} else {
					row.Label = "Device " + info.code
				}
				var details []string
				if info.name != "" && info.code != "" {
					details = append(details, "Device "+info.code)
				}
				if info.ip != "" {
					details = append(details, info.ip)
				}
				if info.status != "" && info.status != "approved" {
					details = append(details, info.status)
				}
				row.Detail = strings.Join(details, " · ")
			} else {
				label := owner
				if len(label) > 6 {
					label = label[:6]
				}
				row.Label = "Device " + strings.ToUpper(label)
				row.Detail = "forgotten device"
			}
		}
		row.Total = ownerTotals[owner]
		row.Last = formatVisitTime(ownerLast[owner])
		for day, count := range ownerDaily[owner] {
			if day == today {
				row.Today += count
			}
			if day >= weekStart {
				row.Week += count
			}
		}
		all.Total += row.Total
		all.Today += row.Today
		all.Week += row.Week
		if ownerLast[owner] > allLast {
			allLast = ownerLast[owner]
		}
		rowsOut = append(rowsOut, row)
	}
	all.Last = formatVisitTime(allLast)

	sort.Slice(rowsOut, func(i, j int) bool {
		if rowsOut[i].Total != rowsOut[j].Total {
			return rowsOut[i].Total > rowsOut[j].Total
		}
		return rowsOut[i].Label < rowsOut[j].Label
	})
	out := append([]statsOwnerRow{all}, rowsOut...)
	label := "this device"
	for _, row := range out {
		if row.Selected {
			label = row.Label
			break
		}
	}
	return out, label, nil
}

func buildDailyBars(scope map[string]int, now time.Time, days int) []statsBar {
	bars := make([]statsBar, 0, days)
	for i := days - 1; i >= 0; i-- {
		day := now.AddDate(0, 0, -i)
		key := day.Format("2006-01-02")
		bars = append(bars, statsBar{
			Label: day.Format("Mon 2"),
			Date:  day.Format("Mon, Jan 2"),
			Count: scope[key],
		})
	}
	setBarPercents(bars)
	return bars
}

func buildWeeklyBars(scope map[string]int, now time.Time, weeks int) []statsBar {
	current := startOfWeek(now)
	bars := make([]statsBar, 0, weeks)
	for i := weeks - 1; i >= 0; i-- {
		start := current.AddDate(0, 0, -7*i)
		end := start.AddDate(0, 0, 6)
		startKey := start.Format("2006-01-02")
		endKey := end.Format("2006-01-02")
		count := 0
		for day, n := range scope {
			if day >= startKey && day <= endKey {
				count += n
			}
		}
		bars = append(bars, statsBar{
			Label: start.Format("Jan 2"),
			Date:  "Week of " + start.Format("Jan 2"),
			Count: count,
		})
	}
	setBarPercents(bars)
	return bars
}

func setBarPercents(bars []statsBar) {
	max := 0
	for _, bar := range bars {
		if bar.Count > max {
			max = bar.Count
		}
	}
	if max == 0 {
		return
	}
	for i := range bars {
		bars[i].Percent = (bars[i].Count*100 + max/2) / max
		if bars[i].Count > 0 && bars[i].Percent < 2 {
			bars[i].Percent = 2
		}
	}
}

func startOfWeek(t time.Time) time.Time {
	t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	weekday := int(t.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	return t.AddDate(0, 0, -(weekday - 1))
}

func formatVisitTime(ts int64) string {
	if ts <= 0 {
		return "—"
	}
	return time.Unix(ts, 0).Local().Format("Jan 2, 3:04 PM")
}

func handleStats(w http.ResponseWriter, r *http.Request) {
	if !isLocalRequest(r) || !isLoopbackHost(r.Host) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	renderTemplate(w, http.StatusOK, baseTemplate, templateData{
		Mode:  "stats",
		Title: "Reading stats",
		Stats: loadStats(r),
		Date:  time.Now().Format("Monday, January 2"),
	})
}
