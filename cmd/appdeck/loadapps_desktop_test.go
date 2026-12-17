//go:build !embed

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Folder-mode registry lift: a central apps.json entry that omits "desktop"
// while the app's own app.json sets it launches portless (the chronostamp
// bug — the registry entry predated the flag, so the GUI app got web-app
// machinery: an invented port and a {port} argument it rejects at startup).
// The folder layout mirrors a real deck: <root>/Launcher/apps.json with the
// app in <root>/Apps/ChronoStamp, "dir": "../Apps/ChronoStamp".
func TestLoadAppsLiftsDesktopFromFolderManifest(t *testing.T) {
	dir := t.TempDir()
	appsDir := filepath.Join(dir, "Apps", "ChronoStamp")
	launcherDir := filepath.Join(dir, "Launcher")
	for _, d := range []string{appsDir, launcherDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(appsDir, manifestFileName),
		[]byte(`{"id":"chronostamp","name":"ChronoStamp","desktop":true,"binary":"chronostamp"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	appsFile := filepath.Join(launcherDir, "apps.json")
	if err := os.WriteFile(appsFile,
		[]byte(`{"apps":[{"id":"chronostamp","name":"ChronoStamp","dir":"../Apps/ChronoStamp","binary":"../Apps/ChronoStamp/chronostamp","args":["{port}"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		ProjectRoot: dir,
		Root:        launcherDir,
		AppsFile:    appsFile,
		PortsFile:   filepath.Join(launcherDir, "ports.json"),
	}
	apps, _, _, err := loadApps(cfg)
	if err != nil {
		t.Fatalf("loadApps: %v", err)
	}
	var got *App
	for _, a := range apps {
		if a.ID == "chronostamp" {
			got = a
		}
	}
	if got == nil {
		t.Fatal("chronostamp not loaded")
	}
	if got.Source != "registry" {
		t.Fatalf("app source = %q — the registry entry did not claim its folder (test layout wrong)", got.Source)
	}
	if !got.Desktop {
		t.Error("registry entry did not lift desktop:true from the folder manifest")
	}
	if got.Port != 0 {
		t.Errorf("desktop app must be portless, got port %d", got.Port)
	}
	for _, arg := range got.Args {
		if arg == "{port}" || arg == "0" {
			t.Errorf("desktop app must not carry port args, got %q in %v", arg, got.Args)
		}
	}
}
