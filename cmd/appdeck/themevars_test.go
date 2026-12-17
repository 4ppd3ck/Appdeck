// The theme variable contract: packs are plain CSS that overrides variables,
// so the set of variable names is an interface. These tests keep it honest —
// a rename in the dashboard that strands a variable would silently break
// every pack written against the old name.
package main

import (
	"io/fs"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

var (
	// Only var(--x) with no fallback counts as a hard dependency —
	// var(--x, fallback) is legal on an undefined variable by design.
	cssVarUse    = regexp.MustCompile(`var\(\s*(--[a-zA-Z0-9-]+)\s*\)`)
	cssVarDef    = regexp.MustCompile(`(--[a-zA-Z0-9-]+)\s*:`)
	webkitPrefix = regexp.MustCompile(`::-[a-z]`) // ::-webkit-* pseudo-elements are not variables
)

// definedCSSVars collects variable names defined in a stylesheet (a var()
// use has no colon after the name, so one regex separates them).
func definedCSSVars(css string) map[string]bool {
	out := map[string]bool{}
	for _, m := range cssVarDef.FindAllStringSubmatch(css, -1) {
		out[m[1]] = true
	}
	return out
}

// usedCSSVars collects variable names read through var() in a stylesheet.
func usedCSSVars(css string) map[string]bool {
	out := map[string]bool{}
	for _, m := range cssVarUse.FindAllStringSubmatch(css, -1) {
		out[m[1]] = true
	}
	return out
}

// varsSetByScript are variables assigned from JavaScript (setProperty or an
// inline style) rather than defined in the stylesheet — used-but-not-defined
// is their normal state.
var varsSetByScript = map[string]bool{
	"--app-accent":          true,
	"--bg-brightness":       true,
	"--bg-brightness-dark":  true,
	"--bg-brightness-light": true,
	"--bg-opacity":          true,
	"--accent":              true, // accent picker (inline on <html>)
	"--accent-2":            true,
	"--fill":                true, // inline svg progress fill
}

// Every variable the dashboard reads must be defined somewhere: the base
// stylesheet or the script. A var that lost its definition renders as unset
// and every theme built on it silently loses a color.
func TestDashboardCSSVarsAreDefined(t *testing.T) {
	defs := definedCSSVars(string(dashboardHTML))
	defs["--bg-brightness"] = true // set via the brightness slider's filter string
	for v := range varsSetByScript {
		defs[v] = true
	}
	for v := range usedCSSVars(string(dashboardHTML)) {
		// Pseudo-element prefixes sneak into the use regex as names; skip.
		if strings.HasPrefix(v, "--webkit") || webkitPrefix.MatchString(v) {
			continue
		}
		if !defs[v] && !varsSetByScript[v] {
			t.Errorf("index.html uses %s but nothing defines it", v)
		}
	}
}

// Every variable a built-in pack reads must be defined by the base dashboard
// or by the pack itself. This is the drift guard for the pack contract.
func TestBuiltinThemePacksUseKnownVars(t *testing.T) {
	defs := definedCSSVars(string(dashboardHTML))
	for v := range varsSetByScript {
		defs[v] = true
	}
	entries, err := fs.ReadDir(builtinThemeFS, "theme")
	if err != nil {
		t.Fatalf("reading embedded themes: %v", err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		css, err := fs.ReadFile(builtinThemeFS, "theme/"+e.Name()+"/theme.css")
		if err != nil {
			t.Fatalf("reading theme %s: %v", e.Name(), err)
		}
		pack := definedCSSVars(string(css))
		for v := range usedCSSVars(string(css)) {
			if !defs[v] && !pack[v] {
				t.Errorf("theme %s uses %s but neither the dashboard nor the pack defines it", e.Name(), v)
			}
		}
	}
}

// Packs cannot make the dashboard page fetch anything from the network:
// @import rules vanish and remote url() references become dead values, while
// local references (data:, the pack's own files) and the style-end-tag
// escape keep working.
func TestSanitizePackCSSNetworkPulls(t *testing.T) {
	cases := []struct{ name, in, want, notWant string }{
		{"import url", `@import url(https://evil.example/x.css); body{color:red}`, "body{color:red}", "@import"},
		{"import string", `@import "https://evil.example/x.css"; body{color:red}`, "body{color:red}", "evil.example"},
		{"remote url", `body{background:url(https://evil.example/t.png)}`, "url(about:invalid)", "evil.example"},
		{"protocol-relative url", `body{background:url(//evil.example/t.png)}`, "url(about:invalid)", "evil.example"},
		{"quoted remote url", `body{background:url("https://evil.example/t.png")}`, "url(about:invalid)", "evil.example"},
		{"data url stays", `body{background:url(data:image/png;base64,AAA)}`, "url(data:image/png;base64,AAA)", ""},
		{"relative url stays", `body{background:url(bg.png)}`, "url(bg.png)", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := sanitizePackCSS(tc.in)
			if tc.want != "" && !strings.Contains(out, tc.want) {
				t.Errorf("output %q does not keep %q", out, tc.want)
			}
			if tc.notWant != "" && strings.Contains(out, tc.notWant) {
				t.Errorf("output %q still carries %q", out, tc.notWant)
			}
		})
	}
}

// packHasPreview drives the 🎨 thumbnails; serveThemePreview serves the file
// with the right content type and refuses traversal-shaped names.
func TestThemePreview(t *testing.T) {
	dir := t.TempDir()
	pack := func(name string, files map[string]string) {
		t.Helper()
		for f, content := range files {
			if err := os.MkdirAll(dir+"/themes/"+name, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dir+"/themes/"+name+"/"+f, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	pack("svgy", map[string]string{"theme.css": ":root{}", "preview.svg": "<svg/>"})
	pack("plain", map[string]string{"theme.css": ":root{}"})

	if packHasPreview(dir + "/themes/plain") {
		t.Error("a pack without a preview image reports one")
	}
	if !packHasPreview(dir + "/themes/svgy") {
		t.Error("a pack with preview.svg is not detected")
	}

	s := &Server{cfg: Config{DataDir: dir}}
	get := func(target string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.serveThemePreview(rec, strings.TrimPrefix(target, "/api/themes/preview/"))
		return rec
	}
	rec := get("/api/themes/preview/svgy")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Errorf("svg preview: code=%d type=%s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("Content-Security-Policy") != "sandbox" {
		t.Error("svg previews must ride the sandbox CSP like app icons")
	}
	rec = get("/api/themes/preview/plain")
	if rec.Code != 404 {
		t.Errorf("pack without a preview should 404, got %d", rec.Code)
	}
	rec = get("/api/themes/preview/../../etc")
	if rec.Code != 404 {
		t.Errorf("a traversal name must never serve a file, got %d", rec.Code)
	}
}
