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

func testServerForIconPacks(t *testing.T) *Server {
	t.Helper()
	return &Server{cfg: Config{ProjectRoot: t.TempDir(), DataDir: t.TempDir()}}
}

// A fake app folder with a real (bytes-wise arbitrary) original icon.
func iconPackAppDir(t *testing.T, s *Server, id, name string) *App {
	t.Helper()
	dir := filepath.Join(s.cfg.ProjectRoot, "Apps", "Sample")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	original := []byte("ORIGINAL-ICON-BYTES")
	if err := os.WriteFile(filepath.Join(dir, "icon.png"), original, 0o644); err != nil {
		t.Fatal(err)
	}
	app := &App{ID: id, Name: name, Dir: dir, RawDir: "../Apps/Sample"}
	s.apps = []*App{app}
	s.byID = map[string]*App{id: app}
	return app
}

func buildIconPackZip(t *testing.T, files map[string]string) []byte {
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

func TestIconPackApplyAndRestore(t *testing.T) {
	s := testServerForIconPacks(t)
	app := iconPackAppDir(t, s, "sample", "Sample")
	s.apps = []*App{app}

	packDir := filepath.Join(s.iconPacksDir(), "dots")
	if err := os.MkdirAll(packDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packDir, "sample.png"), []byte("PACK-ICON-BYTES"), 0o644); err != nil {
		t.Fatal(err)
	}

	if n := s.applyIconPack("dots"); n != 1 {
		t.Fatalf("applied to %d apps, want 1", n)
	}
	got, err := os.ReadFile(filepath.Join(app.Dir, "icon.png"))
	if err != nil || string(got) != "PACK-ICON-BYTES" {
		t.Fatalf("icon after apply = %q (%v), want the pack bytes", got, err)
	}
	if readIconPackChoice(s.cfg.DataDir) != "dots" {
		t.Errorf("choice not persisted: %q", readIconPackChoice(s.cfg.DataDir))
	}
	// The backup holds the pre-pack artwork exactly once.
	bak, err := os.ReadFile(filepath.Join(s.iconOriginalsDir(), "sample.png"))
	if err != nil || string(bak) != "ORIGINAL-ICON-BYTES" {
		t.Fatalf("backup = %q (%v), want the original bytes", bak, err)
	}

	if n := s.applyIconPack(""); n != 1 {
		t.Fatalf("restored %d apps, want 1", n)
	}
	got, err = os.ReadFile(filepath.Join(app.Dir, "icon.png"))
	if err != nil || string(got) != "ORIGINAL-ICON-BYTES" {
		t.Fatalf("icon after restore = %q (%v), want the original bytes", got, err)
	}
	if readIconPackChoice(s.cfg.DataDir) != "" {
		t.Errorf("choice should be cleared after restore, got %q", readIconPackChoice(s.cfg.DataDir))
	}
}

func TestIconPackApplyOne(t *testing.T) {
	s := testServerForIconPacks(t)
	app := iconPackAppDir(t, s, "sample", "Sample")
	s.apps = []*App{app}
	packDir := filepath.Join(s.iconPacksDir(), "dots")
	if err := os.MkdirAll(packDir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(packDir, "sample.png"), []byte("ONE-ICON"), 0o644)

	body := `{"id":"sample","pack":"dots"}`
	req := httptest.NewRequest(http.MethodPost, "/api/iconpacks/apply-one", strings.NewReader(body))
	req.Header.Set("Content-Length", strconv.Itoa(len(body)))
	rec := httptest.NewRecorder()
	s.serveIconPackApplyOne(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply-one: %s", rec.Body.String())
	}
	got, _ := os.ReadFile(filepath.Join(app.Dir, "icon.png"))
	if string(got) != "ONE-ICON" {
		t.Fatalf("icon = %q, want ONE-ICON", got)
	}

	// pack "" puts the original back for just this app.
	body = `{"id":"sample","pack":"original"}`
	req = httptest.NewRequest(http.MethodPost, "/api/iconpacks/apply-one", strings.NewReader(body))
	req.Header.Set("Content-Length", strconv.Itoa(len(body)))
	rec = httptest.NewRecorder()
	s.serveIconPackApplyOne(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply-one restore: %s", rec.Body.String())
	}
	got, _ = os.ReadFile(filepath.Join(app.Dir, "icon.png"))
	if string(got) != "ORIGINAL-ICON-BYTES" {
		t.Fatalf("icon = %q, want the original back", got)
	}
}

func TestIconPackImportAndList(t *testing.T) {
	s := testServerForIconPacks(t)
	app := iconPackAppDir(t, s, "sample", "Sample")
	s.apps = []*App{app}

	z := buildIconPackZip(t, map[string]string{
		"MyIcons/sample.png": "Z-PACK-ICON",
		"MyIcons/readme.txt": "not an icon",
		"__MACOSX/junk":      "x",
	})
	name, err := s.installIconPack(z, "")
	if err != nil {
		t.Fatalf("installIconPack: %v", err)
	}
	if name != "myicons" {
		t.Errorf("name = %q, want myicons", name)
	}
	if !fileExists(filepath.Join(s.iconPacksDir(), "myicons", "sample.png")) {
		t.Fatal("sample.png missing after install")
	}
	if fileExists(filepath.Join(s.iconPacksDir(), "myicons", "readme.txt")) {
		t.Error("non-icon file should not be installed")
	}

	packs := s.listIconPacks()
	if len(packs) != 1 || packs[0].Name != "myicons" || packs[0].Count != 1 {
		t.Fatalf("packs = %+v", packs)
	}

	// A zip with no <app-id>.png/svg at its root is refused.
	if _, err := s.installIconPack(buildIconPackZip(t, map[string]string{"notes.txt": "x"}), ""); err == nil {
		t.Error("a pack with no icons should be refused")
	}
}

func TestServeIconPackPreview(t *testing.T) {
	s := testServerForIconPacks(t)
	app := iconPackAppDir(t, s, "sample", "Sample")
	s.apps = []*App{app}
	packDir := filepath.Join(s.iconPacksDir(), "dots")
	os.MkdirAll(packDir, 0o755)
	os.WriteFile(filepath.Join(packDir, "sample.png"), []byte("PREVIEW-ICON"), 0o644)

	// ?pack= serves the pack bytes without touching the app folder.
	req := httptest.NewRequest(http.MethodGet, "/api/icon?id=sample&pack=dots", nil)
	rec := httptest.NewRecorder()
	s.serveIcon(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "PREVIEW-ICON" {
		t.Fatalf("preview serve: %d %q", rec.Code, rec.Body.String())
	}
	got, _ := os.ReadFile(filepath.Join(app.Dir, "icon.png"))
	if string(got) != "ORIGINAL-ICON-BYTES" {
		t.Fatal("preview must not modify the installed icon")
	}

	// No pack param: the app's own icon.
	req = httptest.NewRequest(http.MethodGet, "/api/icon?id=sample", nil)
	rec = httptest.NewRecorder()
	s.serveIcon(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "ORIGINAL-ICON-BYTES" {
		t.Fatalf("normal serve: %d %q", rec.Code, rec.Body.String())
	}
}

func TestSeedBuiltinIconPacks(t *testing.T) {
	dir := t.TempDir()
	seedBuiltinIconPacks(dir)
	for _, name := range []string{"monogram", "duotone"} {
		pack := filepath.Join(dir, "iconpacks", name)
		entries, err := os.ReadDir(pack)
		if err != nil || len(entries) == 0 {
			t.Errorf("built-in %s missing after seed (%v)", name, err)
			continue
		}
		if !isBuiltinIconPack(name) {
			t.Errorf("%s should be recognized as built-in", name)
		}
	}
	// Re-seeding is hands-off once the pack exists.
	icon := filepath.Join(dir, "iconpacks", "monogram", "descale.png")
	os.WriteFile(icon, []byte("operator-edit"), 0o644)
	seedBuiltinIconPacks(dir)
	got, _ := os.ReadFile(icon)
	if string(got) != "operator-edit" {
		t.Error("re-seed overwrote an operator-owned pack")
	}
}
