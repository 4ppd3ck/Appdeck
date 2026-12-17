package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// machoBytes is a minimal Mach-O 64 header (feedfacf little-endian) — enough
// for the looksExecutable sniff without shipping a real binary in tests.
var machoBytes = []byte{0xCF, 0xFA, 0xED, 0xFE, 0x00, 0x00, 0x00}

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o755); err != nil {
		t.Fatal(err)
	}
}

// Rebuild phase 1: installed folders without app.json get one generated from
// what is on disk — the folder-named binary, a hosted HTML folder, the legacy
// suffixed binary spelling. Folders that already describe themselves and
// folders with nothing recognizable are left alone.
func TestRebuildDeckGeneratesManifests(t *testing.T) {
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	container := filepath.Join(dataDir, "Apps")

	writeTestFile(t, filepath.Join(container, "chronostamp", "chronostamp"), machoBytes)
	writeTestFile(t, filepath.Join(container, "chronostamp", "icon.png"), []byte("png"))
	// The plain binary sorts before the suffixed one — the plain name must win.
	writeTestFile(t, filepath.Join(container, "investment", "invest-server"), machoBytes)
	writeTestFile(t, filepath.Join(container, "investment", "invest-server-darwin-arm64"), machoBytes)
	writeTestFile(t, filepath.Join(container, "webapp", "index.html"), []byte("<html>hi</html>"))
	writeTestFile(t, filepath.Join(container, "legacy", "legacy-"+runtime.GOOS+"-"+runtime.GOARCH), machoBytes)
	writeTestFile(t, filepath.Join(container, "already", "app.json"), []byte(`{"id":"already","name":"Already"}`))
	writeTestFile(t, filepath.Join(container, "empty", "notes.txt"), []byte("no app here"))
	writeTestFile(t, filepath.Join(container, "hiddenapp", "index.html"), []byte("<html>bye</html>"))

	s := &Server{
		cfg:  Config{DataDir: dataDir}, // ProjectRoot empty → the container is <dataDir>/Apps
		apps: []*App{{ID: "knownelsewhere"}},
		byID: map[string]*App{},
	}
	res, err := s.rebuildDeck("")
	if err != nil {
		t.Fatalf("rebuildDeck: %v", err)
	}
	if res["generated"] != 5 {
		t.Errorf("generated = %v, want 5 (chronostamp, investment, legacy, webapp, hiddenapp); notes: %v", res["generated"], res["notes"])
	}

	// The folder-named binary wins over a generic scan.
	app, err := loadAppManifest(filepath.Join(container, "chronostamp"))
	if err != nil {
		t.Fatalf("chronostamp manifest invalid: %v", err)
	}
	if app.Binary != "chronostamp" {
		t.Errorf("chronostamp binary = %q, want chronostamp", app.Binary)
	}

	// Two same-content binaries: the plain (sorted-first) name is picked.
	app, err = loadAppManifest(filepath.Join(container, "investment"))
	if err != nil {
		t.Fatalf("investment manifest invalid: %v", err)
	}
	if app.Binary != "invest-server" {
		t.Errorf("investment binary = %q, want invest-server (plain name)", app.Binary)
	}

	// The legacy suffixed spelling is recognized when nothing plainer exists.
	app, err = loadAppManifest(filepath.Join(container, "legacy"))
	if err != nil {
		t.Fatalf("legacy manifest invalid: %v", err)
	}
	if app.Binary != "legacy-"+runtime.GOOS+"-"+runtime.GOARCH {
		t.Errorf("legacy binary = %q, want the suffixed name", app.Binary)
	}

	// HTML-only folders become hosted apps.
	app, err = loadAppManifest(filepath.Join(container, "webapp"))
	if err != nil {
		t.Fatalf("webapp manifest invalid: %v", err)
	}
	if app.ServedBy != "launcher" {
		t.Errorf("webapp servedBy = %q, want launcher", app.ServedBy)
	}

	// Pre-existing manifests are never overwritten…
	data, err := os.ReadFile(filepath.Join(container, "already", "app.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"id":"already","name":"Already"}` {
		t.Errorf("existing app.json was rewritten: %s", data)
	}
	// A removal is not remembered anywhere: a removed folder is rebuilt like
	// any other, while a folder with nothing recognizable stays manifest-less.
	if _, err := os.Stat(filepath.Join(container, "hiddenapp", "app.json")); err != nil {
		t.Errorf("hiddenapp should have received a manifest like any other folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(container, "empty", "app.json")); err == nil {
		t.Errorf("empty should not have received a manifest")
	}
}

// Rebuild phase 2: an import path's app folders land in the container with
// their own (or a generated) manifest; apps already in the deck are skipped.
func TestRebuildDeckImportsFromPath(t *testing.T) {
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	container := filepath.Join(dataDir, "Apps")
	src := filepath.Join(dir, "tree")

	writeTestFile(t, filepath.Join(src, "DemoStatic", "index.html"), []byte("<html>hi</html>"))
	writeTestFile(t, filepath.Join(src, "DemoGo", "go.mod"), []byte("module demogo\n"))
	writeTestFile(t, filepath.Join(src, "DemoGo", "demogo"), machoBytes)
	writeTestFile(t, filepath.Join(src, "NothingThere", "readme.md"), []byte("not an app"))
	writeTestFile(t, filepath.Join(src, "KnownApp", "app.json"), []byte(`{"id":"knownapp","name":"Known"}`))

	s := &Server{
		cfg:  Config{DataDir: dataDir},
		apps: []*App{{ID: "knownapp", Name: "Known"}},
		byID: map[string]*App{"knownapp": {ID: "knownapp"}},
	}
	res, err := s.rebuildDeck(src)
	if err != nil {
		t.Fatalf("rebuildDeck: %v", err)
	}
	if res["imported"] != 2 {
		t.Errorf("imported = %v, want 2 (demostatic, demogo); notes: %v", res["imported"], res["notes"])
	}

	// The static app was copied and got a hosted manifest.
	app, err := loadAppManifest(filepath.Join(container, "demostatic"))
	if err != nil {
		t.Fatalf("demostatic manifest invalid: %v", err)
	}
	if app.ServedBy != "launcher" {
		t.Errorf("demostatic servedBy = %q, want launcher", app.ServedBy)
	}

	// The Go app copied with its binary; the rebuild marker flags the sources.
	if _, err := os.Stat(filepath.Join(container, "demogo", "demogo")); err != nil {
		t.Errorf("demogo binary missing after import: %v", err)
	}
	if !fileExists(filepath.Join(container, "demogo", rebuildMarker)) {
		t.Error("buildable import is missing the rebuild marker")
	}

	// The id-bearing source folder deduped against the live deck — no copy.
	if _, err := os.Stat(filepath.Join(container, "knownapp")); err == nil {
		t.Error("knownapp was imported despite being already in the deck")
	}
}

// writeAppManifest materializes a registry entry once: an existing manifest
// wins, the binary is folder-relative, desktop apps shed their port.
func TestWriteAppManifest(t *testing.T) {
	dir := t.TempDir()
	a := &App{
		ID: "demo", Name: "Demo", Icon: "📦", Port: 8123,
		Binary: "Apps/demo/demo", RawDir: "Apps/demo", Source: "registry",
		Args: []string{"{port}"},
	}
	if err := writeAppManifest(a, dir); err != nil {
		t.Fatalf("writeAppManifest: %v", err)
	}
	got, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("generated manifest does not validate: %v", err)
	}
	if got.Binary != "demo" {
		t.Errorf("manifest binary = %q, want the folder-relative base name", got.Binary)
	}
	if got.Port != 8123 || got.Desktop {
		t.Errorf("manifest port/desktop = %d/%v, want 8123/false", got.Port, got.Desktop)
	}

	// An existing manifest is authoritative — a second write is a no-op…
	desktop := &App{ID: "desk", Name: "Desk", Desktop: true, Port: 9000, Binary: "Apps/desk/desk"}
	if err := writeAppManifest(desktop, dir); err != nil {
		t.Fatalf("writeAppManifest (second): %v", err)
	}
	got2, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("manifest unreadable after second write: %v", err)
	}
	if got2.ID != "demo" {
		t.Errorf("existing manifest was overwritten: id=%q", got2.ID)
	}

	// …and a desktop app's manifest never carries a port.
	deskDir := t.TempDir()
	if err := writeAppManifest(desktop, deskDir); err != nil {
		t.Fatalf("writeAppManifest (desktop): %v", err)
	}
	if got, err := loadAppManifest(deskDir); err != nil {
		t.Errorf("desktop manifest does not validate (port not zeroed?): %v", err)
	} else if got.Port != 0 || !got.Desktop {
		t.Errorf("desktop manifest port/desktop = %d/%v, want 0/true", got.Port, got.Desktop)
	}
}

// resolveBinaryLogged keeps one binary per folder: a legacy suffixed sibling
// is renamed to the plain name when the plain one is missing, and removed
// when both exist (the plain name is the one that runs). On Windows the
// plain spelling carries .exe — the canonical name every start path
// (CreateProcess, Start-Process elevated) can execute.
func TestResolveBinarySuffixedSibling(t *testing.T) {
	dir := t.TempDir()
	platform := "myapp-" + runtime.GOOS + "-" + runtime.GOARCH
	plain := filepath.Join(dir, "myapp")
	if runtime.GOOS == "windows" {
		platform += ".exe"
		plain += ".exe"
	}

	// Only the suffixed binary exists → renamed to the plain name.
	writeTestFile(t, filepath.Join(dir, platform), machoBytes)
	got, err := resolveBinaryLogged(dir, "myapp", nil)
	if err != nil {
		t.Fatalf("resolveBinaryLogged (rename): %v", err)
	}
	if got != plain {
		t.Errorf("resolved = %q, want the plain name", got)
	}
	if fileExists(filepath.Join(dir, platform)) {
		t.Error("suffixed binary still present after rename")
	}

	// Both exist → the plain one runs, the suffixed sibling is removed.
	writeTestFile(t, plain, machoBytes)
	writeTestFile(t, filepath.Join(dir, platform), machoBytes)
	if _, err := resolveBinaryLogged(dir, "myapp", nil); err != nil {
		t.Fatalf("resolveBinaryLogged (cleanup): %v", err)
	}
	if fileExists(filepath.Join(dir, platform)) {
		t.Error("suffixed sibling was not removed")
	}
	if !fileExists(plain) {
		t.Error("the plain binary vanished")
	}
}
