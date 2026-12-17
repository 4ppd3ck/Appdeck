// Package hostguard provides loopback hardening for AppDeck app HTTP APIs:
// DNS-rebinding Host validation, cross-site mutation guards (Sec-Fetch-Site
// and Origin), and the non-loopback X-AppDeck-Token fence.
//
// This is the single canonical shared guard. Standalone apps under Apps/ sync
// their local copy from this file via Appdeck/tools/sync-hostguard.sh so each
// app folder remains self-contained and zippable without drift.
package hostguard

import (
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// Guard wraps next with DNS-rebinding and cross-site mutation protection.
func Guard(bindHost string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !HostAllowed(r.Host, bindHost) {
			reject(w, "rejected: Host header does not name this server (DNS-rebinding guard)\n")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if sfs := r.Header.Get("Sec-Fetch-Site"); sfs != "" &&
				sfs != "same-origin" && sfs != "same-site" && sfs != "none" {
				reject(w, "rejected: cross-site request to a loopback API (Sec-Fetch-Site guard)\n")
				return
			}
			if org := r.Header.Get("Origin"); org != "" &&
				(org == "null" || !OriginAllowed(URLHost(org), r.Host, bindHost)) {
				reject(w, "rejected: cross-origin request to a loopback API (Origin guard)\n")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// TokenFence enforces the launcher's non-loopback token rule: when token is
// non-empty, state-changing /api/ requests from non-loopback callers must carry
// it in X-AppDeck-Token (constant-time compare). Loopback callers are exempt.
func TokenFence(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token != "" && r.Method != http.MethodGet && r.Method != http.MethodHead &&
			r.Method != http.MethodOptions && strings.HasPrefix(r.URL.Path, "/api/") &&
			!FromLoopback(r) &&
			subtle.ConstantTimeCompare([]byte(r.Header.Get("X-AppDeck-Token")), []byte(token)) != 1 {
			http.Error(w, "missing or wrong X-AppDeck-Token", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func reject(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(msg))
}

// FromLoopback reports whether r's TCP peer is a loopback IP address.
func FromLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// URLHost extracts host[:port] from an Origin URL string.
func URLHost(origin string) string {
	u, err := url.Parse(origin)
	if err != nil {
		return origin
	}
	return u.Host
}

// HostAllowed reports whether hostPort names localhost, a loopback IP,
// bindHost, or any IP literal (a domain cannot be rebound into an IP literal).
func HostAllowed(hostPort, bindHost string) bool {
	if hostPort == "" { // HTTP/1.0 request: no Host to rebind
		return true
	}
	host := Hostname(hostPort)
	return localHost(host, bindHost) || net.ParseIP(host) != nil
}

// OriginAllowed is stricter than HostAllowed: an arbitrary IP literal must not
// pass as Origin when Sec-Fetch-Site is absent. The Origin must name loopback,
// bindHost, or the exact Host the request is addressed to.
func OriginAllowed(originHost, reqHost, bindHost string) bool {
	return strings.EqualFold(originHost, reqHost) || localHost(Hostname(originHost), bindHost)
}

// Hostname extracts the bare host without :port or IPv6 brackets.
func Hostname(hostPort string) string {
	host := hostPort
	if h, _, err := net.SplitHostPort(hostPort); err == nil {
		host = h
	}
	return strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
}

func localHost(host, bindHost string) bool {
	if host == "" || strings.EqualFold(host, "localhost") ||
		(bindHost != "" && strings.EqualFold(host, bindHost)) {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
