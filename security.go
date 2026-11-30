package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// maxBodyBytes caps how much of any remote response is read into memory.
const maxBodyBytes = 10 << 20 // 10 MiB

// maxRedirects caps redirect chains on outbound fetches.
const maxRedirects = 5

// newSafeClient returns the shared outbound HTTP client. Because the gateway
// may listen on the LAN, /view must not become a proxy into the local network:
// every connection (including redirect hops and DNS results) is checked at dial
// time and refused when it targets a loopback, private, link-local, multicast
// or otherwise non-public address.
func newSafeClient() *http.Client {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || !isPublicIP(ip) {
				return fmt.Errorf("blocked: %s is not a public address", host)
			}
			return nil
		},
	}
	transport := &http.Transport{
		// Direct connections only, so the check above sees the real target.
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		MaxIdleConns:          20,
		IdleConnTimeout:       60 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("blocked redirect to scheme %q", req.URL.Scheme)
			}
			return nil
		},
	}
}

// isPublicIP reports whether ip is a globally routable unicast address.
func isPublicIP(ip net.IP) bool {
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
		// Carrier-grade NAT 100.64.0.0/10 and 0.0.0.0/8.
		if ip4[0] == 100 && ip4[1]&0xC0 == 64 {
			return false
		}
		if ip4[0] == 0 {
			return false
		}
	}
	return ip.IsGlobalUnicast() &&
		!ip.IsPrivate() &&
		!ip.IsLoopback() &&
		!ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() &&
		!ip.IsMulticast() &&
		!ip.IsUnspecified()
}

// limitBody caps resp.Body at maxBodyBytes.
func limitBody(resp *http.Response) {
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.LimitReader(resp.Body, maxBodyBytes), resp.Body}
}

// requireLocalAPI protects state-changing endpoints (quit, fix-recipe). It
// allows only requests that (1) come from the loopback interface, (2) address
// the gateway by a loopback host name (defeats DNS rebinding), (3) carry the
// custom X-Gateway-Request header, which a cross-site page cannot send without
// a CORS preflight that the gateway never approves, and (4) if they carry an
// Origin header, come from the gateway's own origin. It writes the error
// response itself and returns false when the request is refused.
func requireLocalAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return false
	}
	if !isLocalRequest(r) || !isLoopbackHost(r.Host) {
		http.Error(w, "forbidden", http.StatusForbidden)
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

// requireSameOriginAPI protects state-changing endpoints that approved LAN
// devices may call (e.g. /api/saved). It requires a POST, the custom
// X-Gateway-Request header (which forces a CORS preflight the gateway never
// approves), and same-origin Origin/Sec-Fetch-Site headers when present.
func requireSameOriginAPI(w http.ResponseWriter, r *http.Request) bool {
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

// isLoopbackHost reports whether a Host header names the local machine.
func isLoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// securityHeaders adds defensive headers to every response.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}
