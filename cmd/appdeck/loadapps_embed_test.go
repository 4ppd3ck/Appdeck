//go:build embed

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Regression test for the embedded build's manifest discovery base: the scan
// must treat <data>/Apps itself as the base container. With the data
// directory as the base, the Apps container matches the "Apps" group-folder
// rule and every imported app's RawDir doubles to "Apps/Apps/<id>" — a path
// that exists nowhere on disk, so the binary resolver only ever looks in
// phantom folders (the imported pdfcraft install hit exactly that).
func TestEmbeddedManifestDiscoveryDoesNotDoubleAppsPrefix(t *testing.T) {
	dir := t.TempDir()
	appDir := filepath.Join(dir, "Apps", "pdfcraft")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"id":"pdfcraft","name":"PdfCraft","desktop":true,"binary":"pdfcraft"}`
	if err := os.WriteFile(filepath.Join(appDir, manifestFileName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		DataDir:   dir,
		PortsFile: filepath.Join(dir, "ports.json"),
	}
	apps, _, _, err := loadApps(cfg)
	if err != nil {
		t.Fatalf("loadApps: %v", err)
	}
	var got *App
	for _, a := range apps {
		if a.ID == "pdfcraft" {
			got = a
		}
	}
	if got == nil {
		t.Fatalf("pdfcraft not among discovered apps (%d apps)", len(apps))
	}
	if got.RawDir != "Apps/pdfcraft" {
		t.Errorf("RawDir = %q, want %q", got.RawDir, "Apps/pdfcraft")
	}
	if got.Binary != "Apps/pdfcraft/pdfcraft" {
		t.Errorf("Binary = %q, want %q", got.Binary, "Apps/pdfcraft/pdfcraft")
	}
	// Imported apps exist only on disk; their folder icon must be served
	// even though the embedded payload has no icon for their id.
	if err := os.WriteFile(filepath.Join(appDir, "icon.png"), []byte("\x89PNG\r\n\x1a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !appHasIconFile(got) {
		t.Error("appHasIconFile = false for an imported app with icon.png on disk")
	}
	if _, ctype, ok := appIcon(got); !ok || ctype != "image/png" {
		t.Errorf("appIcon = %q, %v; want image/png, true", ctype, ok)
	}
}

// Regression test for the duplicate-id warning storm after an all-in-one
// update: an earlier folder-mode episode (materializeFolderDeck) leaves every
// hosted app's folder in <data>/Apps/<id> complete with app.json but WITHOUT
// the .appdeck-override marker. The embedded registry entry for a hosted app
// carries dir "" and must still claim that slug folder so manifest discovery
// skips it silently — 23 "app id already used" warnings per boot otherwise.
func TestEmbeddedHostedAppFolderNotFlaggedDuplicate(t *testing.T) {
	dir := t.TempDir()
	// The leftover folder: manifest + assets, no override marker.
	appDir := filepath.Join(dir, "Apps", "panchangam")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"id":"panchangam","name":"Panchangam","servedBy":"launcher"}`
	if err := os.WriteFile(filepath.Join(appDir, manifestFileName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "index.html"), []byte("<html>p</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	// The registry as baked into an all-in-one exe: hosted app, dir "".
	saved := embeddedConfigJSON
	embeddedConfigJSON = func() ([]byte, error) {
		return []byte(`{"apps":[{"id":"panchangam","name":"Panchangam","servedBy":"launcher","port":0}]}`), nil
	}
	t.Cleanup(func() { embeddedConfigJSON = saved })

	cfg := Config{DataDir: dir, PortsFile: filepath.Join(dir, "ports.json")}
	apps, _, warnings, err := loadApps(cfg)
	if err != nil {
		t.Fatalf("loadApps: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none (the leftover folder is the app's own home)", warnings)
	}
	var got *App
	for _, a := range apps {
		if a.ID == "panchangam" {
			got = a
		}
	}
	if got == nil {
		t.Fatalf("panchangam not among apps (%d apps)", len(apps))
	}
	// The exe's copy still wins: the claim only silences discovery, it does
	// not redirect serving to the stale disk folder.
	if got.Dir != "" || got.RawDir != "" {
		t.Errorf("hosted app resolved to disk folder Dir=%q RawDir=%q, want the embedded copy", got.Dir, got.RawDir)
	}

	// With an override marker the folder is a genuine imported update and
	// must still replace the embedded app.
	if err := os.WriteFile(filepath.Join(appDir, embeddedOverrideMarker), []byte("AppDeck imported override\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	apps, _, warnings, err = loadApps(cfg)
	if err != nil {
		t.Fatalf("loadApps with override: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("override warnings = %v, want none", warnings)
	}
	for _, a := range apps {
		if a.ID == "panchangam" {
			wantDir := appDir
			if resolved, err := filepath.EvalSymlinks(appDir); err == nil {
				wantDir = resolved
			}
			if a.RawDir != "Apps/panchangam" || a.Dir != wantDir {
				t.Errorf("override not applied: RawDir=%q Dir=%q", a.RawDir, a.Dir)
			}
			return
		}
	}
	t.Fatalf("panchangam missing after override (%d apps)", len(apps))
}
