package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

// stageOverrideInstall lays down an imported app folder the way the import
// flow leaves it: manifest, a binary, and the override marker.
func stageOverrideInstall(t *testing.T, dataDir, id, version string) string {
	t.Helper()
	appDir := filepath.Join(dataDir, "Apps", id)
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{"id": id, "name": "Imported " + id, "binary": id}
	if version != "" {
		manifest["version"] = version
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, manifestFileName), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, id), []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, embeddedOverrideMarker), []byte("AppDeck imported override\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return appDir
}

// payloadApp is the embedded registry entry the "release" carries.
func payloadApp(id, version string) *App {
	return &App{ID: id, Name: id, Binary: id, Version: version, RawDir: "Apps/" + id}
}

func payloadFS(binary string) fs.FS {
	return fstest.MapFS{
		"embedded/bin/monitor":               &fstest.MapFile{Data: []byte(binary)},
		"embedded/assets/monitor/index.html": &fstest.MapFile{Data: []byte("<html>new</html>")},
	}
}

func readInstalledManifest(t *testing.T, appDir string) *App {
	t.Helper()
	app, err := loadAppManifest(appDir)
	if err != nil {
		t.Fatalf("loadAppManifest: %v", err)
	}
	return app
}

// The override marker never shields an app the build packages: whatever
// versions the two sides carry — including none at all, or an import that
// claims to be newer than the release — the packaged copy replaces the
// import wholesale and the folder is adopted.
func TestExtractAppsReplacesImportedFolder(t *testing.T) {
	for _, tc := range []struct{ installed, packaged string }{
		{"", "1.1"},
		{"1.0", "1.1"},
		{"1.1", "1.1"},
		{"9.9-fork", "1.1"},
		{"", ""},
	} {
		dataDir := t.TempDir()
		appDir := stageOverrideInstall(t, dataDir, "monitor", tc.installed)

		if err := extractApps(dataDir, payloadFS("new binary"), []*App{payloadApp("monitor", tc.packaged)}); err != nil {
			t.Fatalf("extractApps(installed=%q, packaged=%q): %v", tc.installed, tc.packaged, err)
		}

		if bin, err := os.ReadFile(filepath.Join(appDir, "monitor")); err != nil || string(bin) != "new binary" {
			t.Errorf("installed=%q packaged=%q: binary not replaced by the packaged copy (err=%v)", tc.installed, tc.packaged, err)
		}
		if html, err := os.ReadFile(filepath.Join(appDir, "index.html")); err != nil || string(html) != "<html>new</html>" {
			t.Errorf("installed=%q packaged=%q: packaged assets not extracted (err=%v)", tc.installed, tc.packaged, err)
		}
		if _, err := os.Stat(filepath.Join(appDir, embeddedOverrideMarker)); !os.IsNotExist(err) {
			t.Errorf("installed=%q packaged=%q: override marker survived — the folder would never become deck-managed", tc.installed, tc.packaged)
		}
		installed := readInstalledManifest(t, appDir)
		if installed.Version != tc.packaged {
			t.Errorf("installed=%q packaged=%q: adopted manifest version = %q", tc.installed, tc.packaged, installed.Version)
		}
	}
}

// Folders without the marker keep the plain extraction rules: the binary and
// assets refresh every boot, but an existing manifest (a hand edit) is never
// overwritten and no marker is invented.
func TestExtractAppsKeepsPlainFolderManifest(t *testing.T) {
	dataDir := t.TempDir()
	appDir := filepath.Join(dataDir, "Apps", "monitor")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"id":"monitor","name":"My Monitor","binary":"monitor","version":"custom"}`
	if err := os.WriteFile(filepath.Join(appDir, manifestFileName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "monitor"), []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := extractApps(dataDir, payloadFS("new binary"), []*App{payloadApp("monitor", "1.1")}); err != nil {
		t.Fatalf("extractApps: %v", err)
	}
	if bin, _ := os.ReadFile(filepath.Join(appDir, "monitor")); string(bin) != "new binary" {
		t.Error("plain folder binary not refreshed")
	}
	if installed := readInstalledManifest(t, appDir); installed.Version != "custom" || installed.Name != "My Monitor" {
		t.Errorf("hand-edited manifest was overwritten: %+v", installed)
	}
	if _, err := os.Stat(filepath.Join(appDir, embeddedOverrideMarker)); !os.IsNotExist(err) {
		t.Error("marker invented for a plain folder")
	}
}

func TestExtractAppsRemovedRecordStopsReplacement(t *testing.T) {
	dataDir := t.TempDir()
	appDir := stageOverrideInstall(t, dataDir, "monitor", "1.0")
	record := `{"version":1,"apps":[{"id":"monitor"}]}`
	if err := os.WriteFile(filepath.Join(dataDir, removedAppsFileName), []byte(record), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := extractApps(dataDir, payloadFS("new binary"), []*App{payloadApp("monitor", "1.1")}); err != nil {
		t.Fatalf("extractApps: %v", err)
	}
	if bin, _ := os.ReadFile(filepath.Join(appDir, "monitor")); string(bin) != "old binary" {
		t.Error("uninstalled app was refreshed — the removal record must also stop a replacement")
	}
}


func TestExtractAppsPrunesStaleWebAssetsForSelfContainedBinary(t *testing.T) {
	dataDir := t.TempDir()
	appDir := stageOverrideInstall(t, dataDir, "wgauge", "1.1")
	if err := os.WriteFile(filepath.Join(appDir, "index.html"), []byte("<html>stale</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(appDir, "js"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "js", "app.js"), []byte("// stale"), 0o644); err != nil {
		t.Fatal(err)
	}

	selfContained := fstest.MapFS{
		"embedded/bin/wgauge": &fstest.MapFile{Data: []byte("new binary")},
	}
	if err := extractApps(dataDir, selfContained, []*App{payloadApp("wgauge", "1.2")}); err != nil {
		t.Fatalf("extractApps: %v", err)
	}
	if _, err := os.Stat(filepath.Join(appDir, "index.html")); !os.IsNotExist(err) {
		t.Error("stale index.html survived — would shadow binary's embedded UI")
	}
	if _, err := os.Stat(filepath.Join(appDir, "js")); !os.IsNotExist(err) {
		t.Error("stale js/ survived — would shadow binary's embedded UI")
	}
}
