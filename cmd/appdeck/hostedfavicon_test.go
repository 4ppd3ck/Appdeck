package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// Hosted pages without a favicon of their own must answer /favicon.ico with
// the app's artwork (Chromium --app popups fall back to that URL; a 404 gave
// the popup the OS's generic taskbar icon) and pass through when there is
// none — the app's own answer, including its own favicon, stands.
func TestHostedPageFaviconFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "icon.png"), []byte("PNGDATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	a := &App{ID: "favtest", Name: "FavTest", Dir: dir}
	h := hostedHandler(s, http.NotFoundHandler(), a)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/favicon.ico", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("favicon.ico = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("favicon.ico content type = %q, want image/png", ct)
	}
	if rec.Body.String() != "PNGDATA" {
		t.Fatalf("favicon.ico body = %q, want the app icon bytes", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/index.html", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("non-favicon path = %d, want pass-through 404", rec.Code)
	}
}
