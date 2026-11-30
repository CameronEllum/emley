package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestAccessGateFlow(t *testing.T) {
	devices = newDeviceStore(filepath.Join(t.TempDir(), "devices.json"))
	accessLogFile = filepath.Join(t.TempDir(), "access.log")
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("REAL")) })
	h := accessGate(ok)

	req := func(remote string, cookie *http.Cookie, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = remote
		r.Header.Set("Accept", "text/html")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// loopback always allowed
	if w := req("127.0.0.1:1", nil, "/"); w.Body.String() != "REAL" {
		t.Fatal("loopback should pass")
	}

	// unknown LAN device: blocked, cookie issued, device logged as pending
	w := req("192.168.1.20:4000", nil, "/view?url=x")
	if w.Code != 403 || strings.Contains(w.Body.String(), "REAL") {
		t.Fatalf("unknown device should be blocked, got %d", w.Code)
	}
	cs := w.Result().Cookies()
	if len(cs) != 1 || cs[0].Name != deviceCookie {
		t.Fatal("expected device cookie")
	}
	if devices.pendingCount() != 1 {
		t.Fatal("expected 1 pending device")
	}

	// same device again: still pending, no duplicate
	if w := req("192.168.1.20:4001", cs[0], "/"); w.Code != 403 {
		t.Fatal("still pending")
	}
	if devices.pendingCount() != 1 {
		t.Fatal("no duplicate pending entry expected")
	}

	// IP change does not matter; approve, then allowed from any IP with the cookie
	id := devices.snapshot()[0].id()
	if err := devices.apply("approve", id, ""); err != nil {
		t.Fatal(err)
	}
	if w := req("192.168.1.99:5", cs[0], "/"); w.Body.String() != "REAL" {
		t.Fatal("approved device should pass regardless of IP")
	}
	// but a different device (no cookie) from the same IP is still blocked
	if w := req("192.168.1.20:4002", nil, "/"); w.Code != 403 {
		t.Fatal("new device must be blocked even from an approved IP")
	}
	// remote clients never see admin endpoints
	if w := req("192.168.1.99:5", cs[0], "/devices"); w.Code != 404 {
		t.Fatalf("/devices must be 404 remotely, got %d", w.Code)
	}
	// revoke
	_ = devices.apply("deny", id, "")
	if w := req("192.168.1.99:5", cs[0], "/"); w.Code != 403 {
		t.Fatal("revoked device must be blocked")
	}
}

func TestPendingFloodLimited(t *testing.T) {
	devices = newDeviceStore(filepath.Join(t.TempDir(), "devices.json"))
	accessLogFile = filepath.Join(t.TempDir(), "access.log")
	for i := 0; i < maxPendingPerIP+3; i++ {
		devices.create("10.0.0.7", "", "ua")
	}
	if n := devices.pendingCount(); n != maxPendingPerIP {
		t.Fatalf("pending per IP = %d want %d", n, maxPendingPerIP)
	}
}

func TestRemoteHidesFixButton(t *testing.T) {
	render := func(local bool) string {
		w := httptest.NewRecorder()
		renderTemplate(&gateWriter{ResponseWriter: w, local: local}, 200, baseTemplate, templateData{Mode: "article"})
		return w.Body.String()
	}
	if !strings.Contains(render(true), `class="fix"`) {
		t.Error("local page should show fix button")
	}
	if strings.Contains(render(false), `class="fix"`) {
		t.Error("remote page must not show fix button")
	}
	w := httptest.NewRecorder()
	renderTemplate(&gateWriter{ResponseWriter: w, local: true}, 200, baseTemplate, templateData{Mode: "devices", Devices: []deviceView{{ID: "x", Code: "ABC123", Status: "pending", IP: "1.2.3.4"}}})
	if !strings.Contains(w.Body.String(), "ABC123") {
		t.Error("devices page should render")
	}
}
