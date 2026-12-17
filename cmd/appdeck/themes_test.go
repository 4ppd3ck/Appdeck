package main

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildThemeZip(t *testing.T, files map[string]string) []byte {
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

func testServerForThemes(t *testing.T) *Server {
	t.Helper()
	return &Server{cfg: Config{ProjectRoot: t.TempDir(), DataDir: t.TempDir()}}
}

func TestInstallThemePack(t *testing.T) {
	s := testServerForThemes(t)
	z := buildThemeZip(t, map[string]string{
		"MyTheme/theme.css":          "body { border-radius: 0; }",
		"MyTheme/icons/pdfcraft.png": "PNG",
		"__MACOSX/junk":              "x",
	})
	name, err := s.installThemePack(z, "")
	if err != nil {
		t.Fatalf("installThemePack: %v", err)
	}
	if name != "mytheme" {
		t.Errorf("name = %q, want mytheme", name)
	}
	dir := filepath.Join(s.cfg.DataDir, "themes", "mytheme")
	if !fileExists(filepath.Join(dir, "theme.css")) {
		t.Error("theme.css missing after install")
	}
	if !fileExists(filepath.Join(dir, "icons", "pdfcraft.png")) {
		t.Error("icons/pdfcraft.png missing after install")
	}
	if fileExists(filepath.Join(dir, "__MACOSX")) {
		t.Error("macOS junk was extracted")
	}

	// A pack without theme.css is refused.
	bad := buildThemeZip(t, map[string]string{"skin/other.css": "x"})
	if _, err := s.installThemePack(bad, ""); err == nil {
		t.Error("pack without theme.css should be refused")
	}
}

func TestThemeApplyRoundTrip(t *testing.T) {
	s := testServerForThemes(t)
	themeDir := filepath.Join(s.cfg.DataDir, "themes", "userpack")
	os.MkdirAll(filepath.Join(themeDir, "icons"), 0o755)
	os.WriteFile(filepath.Join(themeDir, "theme.css"), []byte("body{}"), 0o644)
	os.WriteFile(filepath.Join(themeDir, "icons", "pdfcraft.png"), []byte("THEMEICON"), 0o644)

	// An installed app with its own icon.
	appDir := filepath.Join(s.cfg.DataDir, "Apps", "pdfcraft")
	os.MkdirAll(appDir, 0o755)
	os.WriteFile(filepath.Join(appDir, "icon.png"), []byte("ORIGINAL"), 0o644)
	s.apps = []*App{{ID: "pdfcraft", Name: "PdfCraft", Dir: appDir}}
	s.byID = map[string]*App{"pdfcraft": s.apps[0]}

	if err := os.WriteFile(themeChoicePath(s.cfg.DataDir), []byte("userpack"), 0o644); err != nil {
		t.Fatal(err)
	}
	if n := s.applyThemeIcons("userpack"); n != 1 {
		t.Fatalf("applyThemeIcons = %d, want 1", n)
	}
	got, _ := os.ReadFile(filepath.Join(appDir, "icon.png"))
	if string(got) != "THEMEICON" {
		t.Errorf("icon.png = %q, want the theme icon", got)
	}
	if readThemeChoice(s.cfg.DataDir) != "userpack" {
		t.Error("choice not persisted")
	}
	// The pack list carries the stylesheet so the dashboard can preview
	// without a reload.
	var listed *themePack
	for i, p := range s.listThemePacks() {
		if p.Name == "userpack" {
			listed = &s.listThemePacks()[i]
		}
	}
	if listed == nil || listed.CSS != "body{}" {
		t.Errorf("listThemePacks CSS = %+v, want the stylesheet", listed)
	}

	// Deleting the applied pack reverts the choice.
	req := httptest.NewRequest(http.MethodPost, "/api/themes/delete", strings.NewReader(`{"name":"userpack"}`))
	req.Header.Set("Content-Length", "19")
	rec := httptest.NewRecorder()
	s.serveThemeDelete(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: %s", rec.Body.String())
	}
	if readThemeChoice(s.cfg.DataDir) != "" {
		t.Error("choice should revert when the applied pack is deleted")
	}
	if fileExists(themeDir) {
		t.Error("pack folder should be removed")
	}

	// Built-in packs refuse deletion: they re-seed on next boot.
	builtin := filepath.Join(s.cfg.DataDir, "themes", "classic")
	os.MkdirAll(builtin, 0o755)
	os.WriteFile(filepath.Join(builtin, "theme.css"), []byte("body{}"), 0o644)
	os.WriteFile(themeChoicePath(s.cfg.DataDir), []byte("classic"), 0o644)
	req2 := httptest.NewRequest(http.MethodPost, "/api/themes/delete", strings.NewReader(`{"name":"classic"}`))
	req2.Header.Set("Content-Length", "18")
	rec2 := httptest.NewRecorder()
	s.serveThemeDelete(rec2, req2)
	if rec2.Code == http.StatusOK {
		t.Error("builtin pack deletion should be refused")
	}
	if !fileExists(filepath.Join(builtin, "theme.css")) {
		t.Error("builtin pack was deleted")
	}
}

func TestInjectThemeCSS(t *testing.T) {
	body := []byte("<html><head><style>base</style></head><body></body></html>")
	out := string(injectThemeCSS(body, "body{color:red}"))
	if !strings.Contains(out, "<style data-theme-pack>\nbody{color:red}") || !strings.Contains(out, "</head>") {
		t.Errorf("CSS not injected before </head>: %s", out)
	}
	if string(injectThemeCSS(body, "")) != string(body) {
		t.Error("empty css must not modify the body")
	}
}
