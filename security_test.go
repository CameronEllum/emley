package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsPublicIP(t *testing.T) {
	for ip, want := range map[string]bool{
		"8.8.8.8": true, "1.1.1.1": true, "2606:4700::1111": true,
		"127.0.0.1": false, "10.0.0.5": false, "192.168.1.1": false, "172.16.0.1": false,
		"169.254.169.254": false, "100.64.0.1": false, "0.0.0.0": false, "::1": false, "fe80::1": false, "fc00::1": false,
	} {
		if got := isPublicIP(net.ParseIP(ip)); got != want {
			t.Errorf("isPublicIP(%s)=%v want %v", ip, got, want)
		}
	}
}

func TestSafeClientBlocksLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	if _, err := newSafeClient().Get(srv.URL); err == nil {
		t.Fatal("expected loopback fetch to be blocked")
	}
}

func TestRequireLocalAPI(t *testing.T) {
	mk := func(host, hdr, origin string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/api/quit", nil)
		r.RemoteAddr, r.Host = "127.0.0.1:5555", host
		if hdr != "" {
			r.Header.Set("X-Gateway-Request", hdr)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		return r
	}
	cases := []struct {
		name string
		r    *http.Request
		ok   bool
	}{
		{"same-origin ok", mk("localhost:18080", "1", "http://localhost:18080"), true},
		{"no header (simple cross-site POST)", mk("localhost:18080", "", "http://evil.example"), false},
		{"evil origin", mk("localhost:18080", "1", "http://evil.example"), false},
		{"dns rebinding host", mk("evil.example:18080", "1", ""), false},
	}
	for _, c := range cases {
		if got := requireLocalAPI(httptest.NewRecorder(), c.r); got != c.ok {
			t.Errorf("%s: got %v want %v", c.name, got, c.ok)
		}
	}
	r := mk("localhost:18080", "1", "")
	r.RemoteAddr = "192.168.1.9:5555"
	if requireLocalAPI(httptest.NewRecorder(), r) {
		t.Error("LAN client should be refused")
	}
}
