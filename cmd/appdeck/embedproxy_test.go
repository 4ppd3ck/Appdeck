package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// embedBackend is a stand-in app server: strict embedding headers, a base
// tag, and a redirect — the exact surface the shim must relax or re-root.
// /web/style.css and /api/echo stand for the root-absolute references an
// embedded page's runtime calls produce (the fallback's customers).
func embedBackend(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Cross-Origin-Embedder-Policy", "require-corp")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!DOCTYPE html><html><head><base href="/"></head><body>app</body></html>`))
	})
	mux.HandleFunc("/web/style.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		w.Write([]byte("body{color:red}"))
	})
	mux.HandleFunc("/api/echo", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"method":%q,"path":%q,"body":%q}`, r.Method, r.URL.Path, string(body))
	})
	// a route the deck has too — the name clash embedAppFirst exists for
	mux.HandleFunc("/api/permissions", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"app":"permissions","method":%q,"body":%q}`, r.Method, string(body))
	})
	mux.HandleFunc("/go-home", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "http://"+r.Host+"/")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/rel-go-home", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/relative")
		w.WriteHeader(http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func embedTestServer(t *testing.T, network bool) (*Server, *httptest.Server) {
	t.Helper()
	backend := embedBackend(t)
	port := portOf(backend.URL)
	s := &Server{cfg: Config{DataDir: t.TempDir(), Port: 9090}}
	s.apps = []*App{{ID: "testapp", Name: "TestApp", Port: port, URLPath: "/", Network: network}}
	s.byID = map[string]*App{"testapp": s.apps[0]}
	return s, backend
}

// portOf pulls the listening port out of an httptest server URL.
func portOf(raw string) int {
	u, err := url.Parse(raw)
	if err != nil {
		panic(err)
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil {
		panic(err)
	}
	return p
}

func TestEmbedProxyRelaxesHeadersAndRewritesBase(t *testing.T) {
	s, _ := embedTestServer(t, false)
	req := httptest.NewRequest("GET", "/embed/testapp/", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	s.route(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	h := rec.Header()
	for _, blocked := range []string{"X-Frame-Options", "Cross-Origin-Embedder-Policy", "Cross-Origin-Opener-Policy"} {
		if h.Get(blocked) != "" {
			t.Errorf("%s survived the embed: %q", blocked, h.Get(blocked))
		}
	}
	body := rec.Body.String()
	if !strings.Contains(body, `<base href="/embed/testapp/">`) {
		t.Errorf("base tag not re-rooted: %s", body)
	}
}

func TestEmbedProxyRewritesRedirects(t *testing.T) {
	s, _ := embedTestServer(t, false)
	for _, path := range []string{"/embed/testapp/rel-go-home", "/embed/testapp/go-home"} {
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "127.0.0.1:5555"
		rec := httptest.NewRecorder()
		s.route(rec, req)
		if rec.Code != http.StatusFound {
			t.Fatalf("%s: status = %d, want 302", path, rec.Code)
		}
		if loc := rec.Header().Get("Location"); !strings.HasPrefix(loc, "/embed/testapp/") {
			t.Errorf("%s: Location = %q, want it re-rooted under /embed/testapp/", path, loc)
		}
	}
}

func TestEmbedProxyGatesLANPeers(t *testing.T) {
	s, _ := embedTestServer(t, false) // not Wi-Fi shared
	req := httptest.NewRequest("GET", "/embed/testapp/", nil)
	req.RemoteAddr = "192.0.2.1:4444" // non-loopback peer
	rec := httptest.NewRecorder()
	s.route(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("LAN peer to a local-only app: status = %d, want 403", rec.Code)
	}

	shared, _ := embedTestServer(t, true)
	req2 := httptest.NewRequest("GET", "/embed/testapp/", nil)
	req2.RemoteAddr = "192.0.2.1:4444"
	rec2 := httptest.NewRecorder()
	shared.route(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("LAN peer to a Wi-Fi-shared app: status = %d, want 200", rec2.Code)
	}
}

func TestEmbedProxyUnknownOrPortlessApp(t *testing.T) {
	s, _ := embedTestServer(t, false)
	req := httptest.NewRequest("GET", "/embed/whoever/", nil)
	rec := httptest.NewRecorder()
	s.route(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown id: status = %d, want 404", rec.Code)
	}
	s.apps = []*App{{ID: "testapp", Desktop: true}}
	s.byID["testapp"] = s.apps[0]
	req2 := httptest.NewRequest("GET", "/embed/testapp/", nil)
	req2.RemoteAddr = "127.0.0.1:5555"
	rec2 := httptest.NewRecorder()
	s.route(rec2, req2)
	if rec2.Code != http.StatusNotFound {
		t.Fatalf("portless desktop app: status = %d, want 404", rec2.Code)
	}
}

func TestEmbedProxyStopsTrailingSlashEscape(t *testing.T) {
	s, _ := embedTestServer(t, false)
	req := httptest.NewRequest("GET", "/embed/testapp", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	s.route(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/embed/testapp/" {
		t.Fatalf("bare prefix redirect = %d %q, want 302 → /embed/testapp/", rec.Code, rec.Header().Get("Location"))
	}
}

func TestRewriteEmbedURLForeignTargetUntouched(t *testing.T) {
	got := rewriteEmbedURL("/embed/x", "127.0.0.1:24506", "https://example.com/away")
	if got != "https://example.com/away" {
		t.Errorf("foreign redirect rewritten: %q", got)
	}
}

// Absolute-path apps: an embedded page's root-absolute asset and API calls
// land on the launcher's bare paths and would 404 — the referer-keyed
// fallback re-routes them into the app's shim.
func TestEmbedFallbackRescuesAbsolutePaths(t *testing.T) {
	s, _ := embedTestServer(t, false)
	req := httptest.NewRequest("GET", "/web/style.css", nil)
	req.Host = "127.0.0.1:9090" // a real browser's referer is same-host
	req.RemoteAddr = "127.0.0.1:5555"
	req.Header.Set("Referer", "http://127.0.0.1:9090/embed/testapp/")
	rec := httptest.NewRecorder()
	s.route(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "body{color:red}" {
		t.Fatalf("fallback GET = %d %q, want the app's stylesheet", rec.Code, rec.Body.String())
	}
}

func TestEmbedFallbackCarriesMethodAndBody(t *testing.T) {
	s, _ := embedTestServer(t, false)
	req := httptest.NewRequest("POST", "/api/echo", strings.NewReader(`{"x":1}`))
	req.Host = "127.0.0.1:9090"
	req.RemoteAddr = "127.0.0.1:5555"
	req.Header.Set("Referer", "http://127.0.0.1:9090/embed/testapp/")
	rec := httptest.NewRecorder()
	s.route(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("fallback POST = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"method":"POST"`) ||
		!strings.Contains(rec.Body.String(), `"body":"{\"x\":1}"`) {
		t.Fatalf("POST did not reach the app whole: %s", rec.Body.String())
	}
}

// A page embedded in the deck asking for a bare /api path the deck defines
// too gets its own app's answer — the deck's /api/permissions answered for an
// app's own, and the app's tab rendered nothing. A route only the deck has
// still reaches the deck's handler, and the dashboard itself (no embed
// referer) keeps the deck's route.
func TestEmbedAppFirstWinsNameClashes(t *testing.T) {
	s, _ := embedTestServer(t, false)
	call := func(method, path, body, referer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "127.0.0.1:9090"
		req.RemoteAddr = "127.0.0.1:5555"
		req.Header.Set("Referer", referer)
		rec := httptest.NewRecorder()
		s.route(rec, req)
		return rec
	}
	const fromApp = "http://127.0.0.1:9090/embed/testapp/"
	if rec := call("GET", "/api/permissions", "", fromApp); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"app":"permissions"`) {
		t.Fatalf("the app's /api/permissions from its page = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call("POST", "/api/permissions", `{"a":1}`, fromApp); !strings.Contains(rec.Body.String(), `"body":"{\"a\":1}"`) {
		t.Fatalf("the POST body did not reach the app whole: %s", rec.Body.String())
	}
	if rec := call("GET", "/api/apps", "", fromApp); rec.Code != http.StatusOK ||
		strings.Contains(rec.Body.String(), `"app":"permissions"`) || !strings.Contains(rec.Body.String(), "testapp") {
		t.Fatalf("a deck-only route = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call("GET", "/api/permissions", "", "http://127.0.0.1:9090/"); strings.Contains(rec.Body.String(), `"app":"permissions"`) {
		t.Fatalf("the dashboard's own call reached the app: %s", rec.Body.String())
	}
}

func TestEmbedFallbackDeclines(t *testing.T) {
	s, _ := embedTestServer(t, false)
	cases := []struct {
		name    string
		referer string
		peer    string
	}{
		{"no referer", "", "127.0.0.1:5555"},
		{"unknown app in referer", "http://127.0.0.1:9090/embed/whoever/", "127.0.0.1:5555"},
		{"foreign referer host", "http://evil.example/embed/testapp/", "127.0.0.1:5555"},
		{"LAN peer, local-only app", "http://127.0.0.1:9090/embed/testapp/", "192.0.2.1:4444"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest("GET", "/web/style.css", nil)
		req.Host = "127.0.0.1:9090"
		req.RemoteAddr = tc.peer
		if tc.referer != "" {
			req.Header.Set("Referer", tc.referer)
		}
		rec := httptest.NewRecorder()
		s.route(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", tc.name, rec.Code)
		}
	}
}

// The shim's own routes never fall back into the fallback — no loops.
func TestEmbedFallbackNeverRecurses(t *testing.T) {
	s, _ := embedTestServer(t, false)
	req := httptest.NewRequest("GET", "/embed/whoever/", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	req.Header.Set("Referer", "http://127.0.0.1:9090/embed/testapp/")
	rec := httptest.NewRecorder()
	s.route(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("/embed path with referer: status = %d, want the shim's own 404", rec.Code)
	}
}

// Embedded pages POST back through the shim itself (forms, app fetches that
// already use relative paths) — the route is not GET-only.
func TestEmbedProxyCarriesNonGET(t *testing.T) {
	s, _ := embedTestServer(t, false)
	req := httptest.NewRequest("POST", "/embed/testapp/api/echo", strings.NewReader("hi"))
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	s.route(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"method":"POST"`) {
		t.Fatalf("POST through the shim = %d %q, want it proxied", rec.Code, rec.Body.String())
	}
}

// The baseline middleware pre-sets X-Frame-Options: DENY on the
// ResponseWriter — a value the proxied response can no longer delete. The
// embed route must be exempt at the middleware level, or every embed frame
// refuses itself regardless of what the app sends.
func TestSecureHeadersSparesEmbedRoute(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, embedPrefix) {
			w.Header().Del("X-Frame-Options") // what the embed shim effectively does
		}
		w.WriteHeader(http.StatusOK)
	})
	h := secureHeaders(next)

	req := httptest.NewRequest("GET", "/embed/testapp/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("X-Frame-Options") != "" {
		t.Errorf("embed response frame-blocked by the baseline middleware: %q", rec.Header().Get("X-Frame-Options"))
	}

	req2 := httptest.NewRequest("GET", "/", nil)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Header().Get("X-Frame-Options") != "DENY" {
		t.Errorf("dashboard lost its frame refusal: %q", rec2.Header().Get("X-Frame-Options"))
	}
}
