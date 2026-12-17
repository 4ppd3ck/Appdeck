//go:build !embed

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Folder-mode registry lift for hosted HTML apps: a central apps.json static
// entry carries no binary and no cmd. The single-file build's generated
// registry marks such entries servedBy "launcher" (hosted in-process), but
// the plain registry never did — Start exec'd an empty command and the card
// failed with "process exited during startup". The folder's app.json is the
// contract, exactly like the desktop lift next to it in loadApps.
func TestLoadAppsLiftsServedByLauncherFromFolderManifest(t *testing.T) {
	dir := t.TempDir()
	appsDir := filepath.Join(dir, "Apps", "Joss")
	launcherDir := filepath.Join(dir, "Launcher")
	for _, d := range []string{appsDir, launcherDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(appsDir, "index.html"), []byte("<html>joss</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appsDir, manifestFileName),
		[]byte(`{"id":"joss","name":"Joss","servedBy":"launcher","urlPath":"/"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	appsFile := filepath.Join(launcherDir, "apps.json")
	if err := os.WriteFile(appsFile,
		[]byte(`{"apps":[{"id":"joss","name":"Joss","dir":"../Apps/Joss","urlPath":"/"}]}`), 0o644); err != nil {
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
		if a.ID == "joss" {
			got = a
		}
	}
	if got == nil {
		t.Fatal("joss not loaded")
	}
	if got.Source != "registry" {
		t.Fatalf("app source = %q — the registry entry did not claim its folder (test layout wrong)", got.Source)
	}
	if got.ServedBy != "launcher" {
		t.Fatalf("registry static entry not lifted: servedBy = %q", got.ServedBy)
	}
	if got.Port < autoPortLo || got.Port > autoPortHi {
		t.Errorf("portless hosted app must get an auto-assigned port in [%d,%d], got %d",
			autoPortLo, autoPortHi, got.Port)
	}
}

// The lift must never claim a folder whose app.json runs a binary, even one
// with index.html at its root (a Go web app's page is its UI shell, not the
// app — hosting it would serve a dashboard with a dead backend).
func TestLoadAppsDoesNotLiftBinaryApps(t *testing.T) {
	dir := t.TempDir()
	appsDir := filepath.Join(dir, "Apps", "GoApp")
	launcherDir := filepath.Join(dir, "Launcher")
	for _, d := range []string{appsDir, launcherDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(appsDir, "index.html"), []byte("<html>ui shell</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appsDir, manifestFileName),
		[]byte(`{"id":"goapp","name":"GoApp","binary":"goapp","args":["{port}"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	appsFile := filepath.Join(launcherDir, "apps.json")
	if err := os.WriteFile(appsFile,
		[]byte(`{"apps":[{"id":"goapp","name":"GoApp","dir":"../Apps/GoApp"}]}`), 0o644); err != nil {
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
	for _, a := range apps {
		if a.ID == "goapp" && a.ServedBy == "launcher" {
			t.Fatal("binary app was lifted to servedBy launcher — its UI page would be hosted without the app behind it")
		}
	}
}

// A launcher installed inside a macOS .app bundle imports into the data
// directory's Apps container (appsContainerDir redirects there — Contents/
// is a sealed region no install may write into). Discovery must scan that
// container too, or every imported app vanishes from the deck on the next
// reload: the project tree holds only the bundle. The RawDir comes out
// DataDir-relative, the spelling the registry fallback resolves.
func TestLoadAppsFindsImportsOfBundledLauncher(t *testing.T) {
	outer := t.TempDir()
	bundleMacOS := filepath.Join(outer, "Sonic.app", "Contents", "MacOS")
	if err := os.MkdirAll(bundleMacOS, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleMacOS, "apps.json"),
		[]byte(`{"apps":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	appDir := filepath.Join(dataDir, "Apps", "sonicshift")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, manifestFileName),
		[]byte(`{"id":"sonicshift","name":"SonicShift","cmd":"python3 main.py"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := Config{
		ProjectRoot: filepath.Dir(bundleMacOS),
		Root:        bundleMacOS,
		AppsFile:    filepath.Join(bundleMacOS, "apps.json"),
		DataDir:     dataDir,
		PortsFile:   filepath.Join(dataDir, "ports.json"),
		StateFile:   filepath.Join(dataDir, "state.json"),
	}
	apps, _, warnings, err := loadApps(cfg)
	if err != nil {
		t.Fatalf("loadApps: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	var found *App
	for _, a := range apps {
		if a.ID == "sonicshift" {
			found = a
		}
	}
	if found == nil {
		ids := []string{}
		for _, a := range apps {
			ids = append(ids, a.ID)
		}
		t.Fatalf("the imported app was not discovered; deck = %v", ids)
	}
	if found.RawDir != "Apps/sonicshift" {
		t.Errorf("RawDir = %q, want the DataDir-relative spelling", found.RawDir)
	}
	wantDir, err := filepath.EvalSymlinks(appDir)
	if err != nil {
		t.Fatal(err)
	}
	if found.Dir != wantDir {
		t.Errorf("Dir = %q, want %q", found.Dir, wantDir)
	}
}

// A plain folder-mode launcher (not inside a bundle) keeps importing into
// the project tree's own Apps container — the data-dir container stays
// unscanned there, so a folder that only exists in the data dir is not
// silently adopted.
func TestLoadAppsPlainLayoutIgnoresDataDirContainer(t *testing.T) {
	outer := t.TempDir()
	launcherDir := filepath.Join(outer, "Launcher")
	if err := os.MkdirAll(launcherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(launcherDir, "apps.json"),
		[]byte(`{"apps":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	appDir := filepath.Join(dataDir, "Apps", "sonicshift")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, manifestFileName),
		[]byte(`{"id":"sonicshift","name":"SonicShift","cmd":"python3 main.py"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := Config{
		ProjectRoot: outer,
		Root:        launcherDir,
		AppsFile:    filepath.Join(launcherDir, "apps.json"),
		DataDir:     dataDir,
		PortsFile:   filepath.Join(dataDir, "ports.json"),
		StateFile:   filepath.Join(dataDir, "state.json"),
	}
	apps, _, warnings, err := loadApps(cfg)
	if err != nil {
		t.Fatalf("loadApps: %v", err)
	}
	_ = warnings // a data-dir-only app is not a warning in the plain layout
	for _, a := range apps {
		if a.ID == "sonicshift" {
			t.Error("a plain folder-mode launcher adopted a data-dir-only app")
		}
	}
}

// A bundled launcher keeps its registry in the data dir: DefaultConfig seeds
// <data>/apps.json once from the bundle's copy and points AppsFile there, so
// uninstalls never write inside the .app seal and a launcher update can
// never resurrect a removed entry.
func TestBundledLauncherRegistryLivesInDataDir(t *testing.T) {
	outer := t.TempDir()
	bundleMacOS := filepath.Join(outer, "Deck.app", "Contents", "MacOS")
	if err := os.MkdirAll(bundleMacOS, 0o755); err != nil {
		t.Fatal(err)
	}
	seed := `{"apps":[{"id":"monitor","name":"AppScope Monitor","dir":"Apps/monitor"}]}`
	if err := os.WriteFile(filepath.Join(bundleMacOS, "apps.json"), []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()

	t.Setenv("LAUNCHER_ROOT", bundleMacOS)
	t.Setenv("LAUNCHER_DATA_DIR", dataDir)
	cfg := DefaultConfig()

	if cfg.AppsFile != filepath.Join(dataDir, "apps.json") {
		t.Errorf("AppsFile = %q, want the data-dir registry", cfg.AppsFile)
	}
	got, err := os.ReadFile(cfg.AppsFile)
	if err != nil {
		t.Fatalf("seeded registry: %v", err)
	}
	if string(got) != seed {
		t.Errorf("seeded registry = %q, want the bundle copy", got)
	}

	// The data-dir copy is the only registry from here on: an operator edit
	// survives re-config, and the bundle seed is never read again.
	if err := os.WriteFile(cfg.AppsFile, []byte(`{"apps":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg2 := DefaultConfig()
	got2, _ := os.ReadFile(cfg2.AppsFile)
	if string(got2) != `{"apps":[]}` {
		t.Error("re-config re-seeded over the data-dir registry")
	}
	if seedGot, _ := os.ReadFile(filepath.Join(bundleMacOS, "apps.json")); string(seedGot) != seed {
		t.Error("the bundle seed was modified")
	}
}

// A plain folder-mode launcher keeps its hand-curated registry beside the
// exe — the data-dir migration is a bundle-layout rule only.
func TestPlainLayoutRegistryStaysBesideExe(t *testing.T) {
	outer := t.TempDir()
	launcherDir := filepath.Join(outer, "Launcher")
	if err := os.MkdirAll(launcherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(launcherDir, "apps.json"),
		[]byte(`{"apps":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LAUNCHER_ROOT", launcherDir)
	t.Setenv("LAUNCHER_DATA_DIR", filepath.Join(outer, "data"))
	cfg := DefaultConfig()
	if cfg.AppsFile != filepath.Join(launcherDir, "apps.json") {
		t.Errorf("AppsFile = %q, want it beside the exe", cfg.AppsFile)
	}
}
