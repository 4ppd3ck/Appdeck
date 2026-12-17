package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The guard runs in front of the router, so a rebound request never reaches a
// loopback-only handler. These tests pin the two directions: a name this
// machine owns passes untouched, a foreign name gets 421 and the wrapped
// handler is never called.
func TestGuardHosts(t *testing.T) {
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})
	h := guardHosts(next)

	ok := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9090/api/apps", nil)
	ok.Host = "127.0.0.1:9090"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, ok)
	if rec.Code != http.StatusOK || !called {
		t.Fatalf("loopback Host rejected: code=%d called=%v", rec.Code, called)
	}

	called = false
	rebound := httptest.NewRequest(http.MethodPost, "http://rebind.attacker.tld:9090/api/update", nil)
	rebound.Host = "rebind.attacker.tld:9090"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, rebound)
	if rec.Code != http.StatusMisdirectedRequest {
		t.Fatalf("foreign Host got %d, want 421", rec.Code)
	}
	if called {
		t.Fatal("a foreign Host reached the handler")
	}
	if !strings.Contains(rec.Body.String(), "LAUNCHER_ALLOWED_HOSTS") {
		t.Errorf("421 body does not explain the escape hatch: %q", rec.Body.String())
	}
}

// A pack stylesheet may not close the <style> element it is inlined into; the
// CSS escape keeps the declaration valid while removing the end tag.
func TestSanitizePackCSS(t *testing.T) {
	in := `body{color:red} </style><img src=x onerror=alert(1)>`
	out := sanitizePackCSS(in)
	if strings.Contains(strings.ToLower(out), "</style") {
		t.Fatalf("sanitized CSS still closes the style element: %q", out)
	}
	if !strings.Contains(out, `<\/style`) {
		t.Errorf("expected the CSS-escaped form, got %q", out)
	}
	if got := sanitizePackCSS("body{color:red}"); got != "body{color:red}" {
		t.Errorf("clean CSS was rewritten: %q", got)
	}
	if got := sanitizePackCSS(""); got != "" {
		t.Errorf("empty CSS = %q, want empty", got)
	}
}

// A manifest is untrusted input: icons stay plain text and accents stay legal
// CSS colours, so neither can leave the attribute it is rendered into.
func TestManifestMetadataSanitized(t *testing.T) {
	if got := sanitizeIconText(`<img src=x onerror=alert(1)>`); strings.ContainsAny(got, "<>\"'&") {
		t.Errorf("markup survived icon sanitizing: %q", got)
	}
	if got := sanitizeIconText("🐳"); got != "🐳" {
		t.Errorf("a normal emoji was changed: %q", got)
	}
	if got := sanitizeIconText(strings.Repeat("a", 40)); len([]rune(got)) != 16 {
		t.Errorf("icon length = %d runes, want 16", len([]rune(got)))
	}

	for _, good := range []string{"#fff", "#0f9d58", "rgb(12, 34, 56)", "hsl(210, 50%, 40%)", "tomato"} {
		if safeAccent(good) != good {
			t.Errorf("safeAccent(%q) rejected a legal colour", good)
		}
	}
	for _, bad := range []string{`red" onmouseover="x`, "url(javascript:1)", "red;background:url(x)", "}body{", strings.Repeat("a", 41)} {
		if got := safeAccent(bad); got != "" {
			t.Errorf("safeAccent(%q) = %q, want empty", bad, got)
		}
	}
}

// The start gate's override is a local confirmation. A remote caller that
// simply asserts securityOverride must not get past it — that was the bug:
// the loopback check sat inside the !SecurityOverride branch.
func TestSecurityOverrideRefusedRemotely(t *testing.T) {
	s := &Server{cfg: Config{StateFile: filepath.Join(t.TempDir(), "state.json")}}
	s.apps = []*App{{ID: "bad", Name: "Bad", Security: "flagged"}}
	s.byID = map[string]*App{"bad": s.apps[0]}

	body := `{"id":"bad","securityOverride":true}`
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:9090/api/start", strings.NewReader(body))
	r.Host = "127.0.0.1:9090"
	r.Header.Set("Content-Length", strconv.Itoa(len(body))) // readBodyInto reads the header
	r.RemoteAddr = "192.0.2.55:51234"                       // a peer on the LAN
	rec := httptest.NewRecorder()
	s.serveStartStop(rec, r, true)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("remote override got %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
}

// The listener caps mutation bodies; imports keep their large ceiling because
// their readers enforce the real archive limits.
func TestBodyLimitFor(t *testing.T) {
	if got := bodyLimitFor("/api/start"); got != 8<<20 {
		t.Errorf("mutation cap = %d, want 8 MiB", got)
	}
	if got := bodyLimitFor("/api/import"); got != 1<<30 {
		t.Errorf("import cap = %d, want 1 GiB", got)
	}
	// The launcher update route takes the new bundle as a raw body: an
	// all-in-one zip is tens of MB and used to die at the 8 MiB default with
	// "http: request body too large".
	if got := bodyLimitFor("/api/update"); got != 1<<30 {
		t.Errorf("update cap = %d, want 1 GiB", got)
	}
}
