package main

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func buildBackgroundZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, data := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testServerForBackgrounds(t *testing.T) *Server {
	t.Helper()
	return &Server{cfg: Config{ProjectRoot: t.TempDir(), DataDir: t.TempDir()}}
}

func TestInstallBackgroundPack(t *testing.T) {
	s := testServerForBackgrounds(t)
	z := buildBackgroundZip(t, map[string]string{
		"SkyBg/background.css": "#bg-layer{background:linear-gradient(135deg,#111,#222)}",
		"SkyBg/bg.png":         "PNG",
		"__MACOSX/junk":        "x",
	})
	name, err := s.installBackgroundPack(z, "")
	if err != nil {
		t.Fatalf("installBackgroundPack: %v", err)
	}
	if name != "skybg" {
		t.Errorf("name = %q, want skybg", name)
	}
	dir := filepath.Join(s.cfg.DataDir, "backgrounds", "skybg")
	if !fileExists(filepath.Join(dir, "background.css")) {
		t.Error("background.css missing after install")
	}
	if !fileExists(filepath.Join(dir, "bg.png")) {
		t.Error("bg.png missing after install")
	}
	if fileExists(filepath.Join(dir, "__MACOSX")) {
		t.Error("macOS junk was extracted")
	}

	// A pack without background.css is refused.
	bad := buildBackgroundZip(t, map[string]string{"sky/other.css": "x"})
	if _, err := s.installBackgroundPack(bad, ""); err == nil {
		t.Error("pack without background.css should be refused")
	}
}

func TestBackgroundApplyRoundTrip(t *testing.T) {
	s := testServerForBackgrounds(t)
	packDir := filepath.Join(s.cfg.DataDir, "backgrounds", "userbg")
	os.MkdirAll(packDir, 0o755)
	os.WriteFile(filepath.Join(packDir, "background.css"), []byte("#bg-layer{}"), 0o644)

	req := httptest.NewRequest(http.MethodPost, "/api/backgrounds/apply", strings.NewReader(`{"name":"userbg"}`))
	req.Header.Set("Content-Length", "17")
	rec := httptest.NewRecorder()
	s.serveBackgroundApply(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply: %s", rec.Body.String())
	}
	if readBackgroundChoice(s.cfg.DataDir) != "userbg" {
		t.Error("choice not persisted")
	}
	// The pack list carries the stylesheet so the dashboard can preview
	// without a reload.
	var listed *backgroundPack
	for i, p := range s.listBackgroundPacks() {
		if p.Name == "userbg" {
			listed = &s.listBackgroundPacks()[i]
		}
	}
	if listed == nil || listed.CSS != "#bg-layer{}" {
		t.Errorf("listBackgroundPacks CSS = %+v, want the stylesheet", listed)
	}
	// A pack CSS the choice can no longer find falls back to none.
	os.Remove(filepath.Join(packDir, "background.css"))
	if readBackgroundChoice(s.cfg.DataDir) != "" {
		t.Error("choice without a pack on disk should fall back to none")
	}
	os.WriteFile(filepath.Join(packDir, "background.css"), []byte("#bg-layer{}"), 0o644)
	_ = os.WriteFile(backgroundChoicePath(s.cfg.DataDir), []byte("userbg"), 0o644)

	// Deleting the applied pack reverts the choice.
	req = httptest.NewRequest(http.MethodPost, "/api/backgrounds/delete", strings.NewReader(`{"name":"userbg"}`))
	req.Header.Set("Content-Length", "17")
	rec = httptest.NewRecorder()
	s.serveBackgroundDelete(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: %s", rec.Body.String())
	}
	if readBackgroundChoice(s.cfg.DataDir) != "" {
		t.Error("choice should revert when the applied pack is deleted")
	}
	if fileExists(packDir) {
		t.Error("pack folder should be removed")
	}

	// Built-in packs refuse deletion: they re-seed on next boot.
	builtin := filepath.Join(s.cfg.DataDir, "backgrounds", "aurora")
	os.MkdirAll(builtin, 0o755)
	os.WriteFile(filepath.Join(builtin, "background.css"), []byte("#bg-layer{}"), 0o644)
	req = httptest.NewRequest(http.MethodPost, "/api/backgrounds/delete", strings.NewReader(`{"name":"aurora"}`))
	req.Header.Set("Content-Length", "17")
	rec = httptest.NewRecorder()
	s.serveBackgroundDelete(rec, req)
	if rec.Code == http.StatusOK {
		t.Error("builtin pack deletion should be refused")
	}
	if !fileExists(filepath.Join(builtin, "background.css")) {
		t.Error("builtin pack was deleted")
	}
}

func TestSeedBuiltinBackgrounds(t *testing.T) {
	dir := t.TempDir()
	seedBuiltinBackgrounds(dir)
	for _, name := range []string{"aurora", "sunset", "ocean", "mint", "graphite", "nebula", "dawn", "depth"} {
		if !fileExists(filepath.Join(dir, "backgrounds", name, "background.css")) {
			t.Errorf("built-in %s missing after seed", name)
		}
		if !isBuiltinBackground(name) {
			t.Errorf("%s should be recognized as built-in", name)
		}
	}
	// Re-seeding is hands-off once the pack exists (operator edits survive).
	css := filepath.Join(dir, "backgrounds", "aurora", "background.css")
	os.WriteFile(css, []byte("#bg-layer{background:red}"), 0o644)
	seedBuiltinBackgrounds(dir)
	got, _ := os.ReadFile(css)
	if string(got) != "#bg-layer{background:red}" {
		t.Error("re-seed overwrote an operator-owned pack")
	}
}

func TestBackgroundConf(t *testing.T) {
	s := testServerForBackgrounds(t)
	if got := readBackgroundConf(s.cfg.DataDir); got != defaultBackgroundConf() {
		t.Errorf("missing file should read as defaults, got %+v", got)
	}

	body := `{"brightnessDark":90,"brightnessLight":55,"opacity":70,"transparency":40,"color1":"#2A1660","color2":"not-a-color"}`
	req := httptest.NewRequest(http.MethodPost, "/api/backgrounds/settings", strings.NewReader(body))
	req.Header.Set("Content-Length", strconv.Itoa(len(body)))
	rec := httptest.NewRecorder()
	s.serveBackgroundSettings(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings: %s", rec.Body.String())
	}
	conf := readBackgroundConf(s.cfg.DataDir)
	if conf.BrightnessDark != 90 || conf.BrightnessLight != 55 || conf.Opacity != 70 {
		t.Errorf("conf not persisted: %+v", conf)
	}
	if conf.Transparency != 40 {
		t.Errorf("transparency = %d, want 40", conf.Transparency)
	}
	if conf.Color1 != "#2a1660" {
		t.Errorf("color1 = %q, want lowercase #2a1660", conf.Color1)
	}
	if conf.Color2 != "" {
		t.Errorf("invalid color2 should drop to empty, got %q", conf.Color2)
	}

	// Out-of-range values clamp, and a corrupt file reads as defaults.
	body = `{"brightnessDark":500,"brightnessLight":1,"opacity":100,"transparency":95}`
	req = httptest.NewRequest(http.MethodPost, "/api/backgrounds/settings", strings.NewReader(body))
	req.Header.Set("Content-Length", strconv.Itoa(len(body)))
	rec = httptest.NewRecorder()
	s.serveBackgroundSettings(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings clamp: %s", rec.Body.String())
	}
	conf = readBackgroundConf(s.cfg.DataDir)
	if conf.BrightnessDark != 100 || conf.BrightnessLight != 20 {
		t.Errorf("clamping failed: %+v", conf)
	}
	if conf.Transparency != maxWindowTransparency {
		t.Errorf("transparency clamp = %d, want %d", conf.Transparency, maxWindowTransparency)
	}
	if got := setInitialWindowTransparencyForTest(-5); got != 0 {
		t.Errorf("negative transparency should clamp to 0, got %d", got)
	}
	os.WriteFile(backgroundConfPath(s.cfg.DataDir), []byte("{not json"), 0o644)
	if got := readBackgroundConf(s.cfg.DataDir); got != defaultBackgroundConf() {
		t.Errorf("corrupt file should read as defaults, got %+v", got)
	}
}

// setInitialWindowTransparencyForTest exercises the initial-value clamp
// without touching the package variable the native window reads.
func setInitialWindowTransparencyForTest(pct int) int {
	saved := initialWindowTransparency
	setInitialWindowTransparency(pct)
	got := initialWindowTransparency
	initialWindowTransparency = saved
	return got
}

func TestBackgroundVarsCSS(t *testing.T) {
	conf := defaultBackgroundConf()
	conf.BrightnessLight = 50
	conf.Color1 = "#111111"
	conf.Color2 = "#222222"
	css := conf.varsCSS()
	for _, want := range []string{
		"--bg-opacity:1.00", "--bg-brightness-dark:1.00", "--bg-brightness-light:0.50",
		`linear-gradient(135deg,#111111,#222222)`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("varsCSS missing %q:\n%s", want, css)
		}
	}
	// Without both colors there is no gradient override to inject.
	conf.Color2 = ""
	if strings.Contains(conf.varsCSS(), "linear-gradient") {
		t.Error("half-set colors must not emit a gradient")
	}
}

func TestInjectBackgroundCSS(t *testing.T) {
	body := []byte("<html><head><style>base</style></head><body></body></html>")
	out := string(injectBackgroundCSS(body, "#bg-layer{background:url(x)}", ":root{--bg-opacity:1}"))
	if !strings.Contains(out, "<style data-background-pack>\n#bg-layer{background:url(x)}") ||
		!strings.Contains(out, "<style data-background-user>\n:root{--bg-opacity:1}") {
		t.Errorf("styles not injected: %s", out)
	}
	if strings.Index(out, "data-background-pack") > strings.Index(out, "data-background-user") {
		t.Error("user style must land after the pack style (it overrides)")
	}
	if string(injectBackgroundCSS(body, "", "")) != string(body) {
		t.Error("empty css must not modify the body")
	}
}

func TestServeIndexInjectsBackground(t *testing.T) {
	s := testServerForBackgrounds(t)
	s.cfg.IndexFile = "index.html" // the real dashboard shipped beside the tests
	pack := filepath.Join(s.cfg.DataDir, "backgrounds", "aurora")
	os.MkdirAll(pack, 0o755)
	os.WriteFile(filepath.Join(pack, "background.css"), []byte("#bg-layer{background:test}"), 0o644)
	_ = os.WriteFile(backgroundChoicePath(s.cfg.DataDir), []byte("aurora"), 0o644)
	writeBackgroundConf(s.cfg.DataDir, backgroundConf{BrightnessDark: 100, BrightnessLight: 60, Opacity: 80, Color1: "#111111", Color2: "#222222"})

	rec := httptest.NewRecorder()
	s.serveIndex(rec)
	body := rec.Body.String()
	for _, want := range []string{
		"<style data-background-pack>", "#bg-layer{background:test}",
		"<style data-background-user>", "--bg-brightness-light:0.60", "--bg-opacity:0.80",
		"linear-gradient(135deg,#111111,#222222)",
		`id="bg-layer"`, `id="btn-theme"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("served dashboard missing %q", want)
		}
	}
	if strings.Contains(body, "theme-seg") {
		t.Error("the old 3-way theme segment is still being served")
	}
}

func TestServeBackgroundFile(t *testing.T) {
	s := testServerForBackgrounds(t)
	packDir := filepath.Join(s.cfg.DataDir, "backgrounds", "picbg")
	os.MkdirAll(packDir, 0o755)
	os.WriteFile(filepath.Join(packDir, "background.css"), []byte("#bg-layer{}"), 0o644)
	os.WriteFile(filepath.Join(packDir, "bg.png"), []byte("PNGDATA"), 0o644)

	get := func(rest string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/backgrounds/file/"+rest, nil)
		rec := httptest.NewRecorder()
		s.serveBackgroundFile(rec, req, rest)
		return rec
	}
	rec := get("picbg/bg.png")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("png: status %d, type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, rest := range []string{
		"picbg/background.css", // not an image
		"picbg/../../secret.txt",
		"picbg/missing.png",
		"/etc/passwd",
	} {
		if rec := get(rest); rec.Code != http.StatusNotFound {
			t.Errorf("%q should 404, got %d", rest, rec.Code)
		}
	}
}
