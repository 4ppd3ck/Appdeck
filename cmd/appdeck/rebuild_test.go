package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A re-imported buildable app must not keep running its previous version:
// imports copy the folder as-is (stale binary included) and resolveBinary
// only builds when a binary is missing outright. The .appdeck-rebuild marker
// an import writes makes the next Start rebuild from the fresh sources.

func TestMarkRebuildOnImport(t *testing.T) {
	buildable := t.TempDir()
	os.WriteFile(filepath.Join(buildable, "go.mod"), []byte("module x\n"), 0o644)
	markRebuildOnImport(buildable)
	if !fileExists(filepath.Join(buildable, rebuildMarker)) {
		t.Error("buildable folder was not marked for rebuild")
	}

	static := t.TempDir()
	os.WriteFile(filepath.Join(static, "index.html"), []byte("<html>"), 0o644)
	markRebuildOnImport(static)
	if fileExists(filepath.Join(static, rebuildMarker)) {
		t.Error("non-buildable folder must not be marked for rebuild")
	}
}

func TestArchiveImportMarksBuildableForRebuild(t *testing.T) {
	s := testServerForInstall(t)
	zipBytes := buildZip(t, map[string]string{
		"app.json": `{"id":"srcapp","name":"SrcApp","binary":"srcapp"}`,
		"go.mod":   "module srcapp\n\ngo 1.21\n",
		"main.go":  "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"v2\") }\n",
	})
	app, err := s.installArchiveBytes(zipBytes, nil)
	if err != nil {
		t.Fatalf("install failed: %v", err)
	}
	dir := filepath.Join(s.cfg.ProjectRoot, "Apps", app.ID)
	if !fileExists(filepath.Join(dir, rebuildMarker)) {
		t.Error("buildable archive import was not marked for rebuild")
	}

	// Updating in place marks the swapped-in folder too.
	zipBytes = buildZip(t, map[string]string{
		"app.json": `{"id":"srcapp","name":"SrcApp","binary":"srcapp"}`,
		"go.mod":   "module srcapp\n\ngo 1.21\n",
		"main.go":  "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"v3\") }\n",
	})
	if _, err := s.installArchiveBytes(zipBytes, nil); err != nil {
		t.Fatalf("update install failed: %v", err)
	}
	if !fileExists(filepath.Join(dir, rebuildMarker)) {
		t.Error("buildable archive update was not marked for rebuild")
	}

	// Hosted/static apps never rebuild — no marker.
	zipBytes = buildZip(t, map[string]string{
		"app.json":   `{"id":"hosted","name":"Hosted","servedBy":"launcher"}`,
		"index.html": "<html></html>",
	})
	if _, err := s.installArchiveBytes(zipBytes, nil); err != nil {
		t.Fatalf("hosted install failed: %v", err)
	}
	if fileExists(filepath.Join(s.cfg.ProjectRoot, "Apps", "hosted", rebuildMarker)) {
		t.Error("hosted app must not be marked for rebuild")
	}
}

func TestFolderImportMarksBuildableForRebuild(t *testing.T) {
	s := &Server{cfg: Config{ProjectRoot: t.TempDir(), DataDir: t.TempDir()}}
	src := filepath.Join(t.TempDir(), "SrcApp")
	os.MkdirAll(src, 0o755)
	os.WriteFile(filepath.Join(src, manifestFileName),
		[]byte(`{"id":"srcapp2","name":"SrcApp2","binary":"srcapp2"}`), 0o644)
	os.WriteFile(filepath.Join(src, "go.mod"), []byte("module srcapp2\n\ngo 1.21\n"), 0o644)
	// The stale binary the source folder carries — today it would run forever.
	os.WriteFile(filepath.Join(src, "srcapp2"), []byte("#!/bin/sh\necho v1\n"), 0o755)

	rec := httptest.NewRecorder()
	s.importFolder(rec, src, nil)
	if rec.Code != 200 {
		t.Fatalf("importFolder: %d %s", rec.Code, rec.Body.String())
	}
	if !fileExists(filepath.Join(s.cfg.ProjectRoot, "Apps", "srcapp2", rebuildMarker)) {
		t.Error("buildable folder import was not marked for rebuild")
	}
	if !fileExists(filepath.Join(s.cfg.ProjectRoot, "Apps", "srcapp2", "srcapp2")) {
		t.Error("imported folder lost its carried binary (the rebuild path needs it as fallback)")
	}
}

// writeRebuildFixture lays out an app whose binary is older than its sources
// and whose import left the rebuild marker.
func writeRebuildFixture(t *testing.T, mainGo string) (*Server, *App, string, string) {
	t.Helper()
	root := t.TempDir()
	appDir := filepath.Join(root, "Apps", "rebuilt")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(appDir, "go.mod"), []byte("module rebuilt\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(appDir, "main.go"), []byte(mainGo), 0o644)
	stale := filepath.Join(appDir, "rebuilt")
	if runtime.GOOS == "windows" {
		stale += ".exe" // go build writes the .exe spelling on Windows
	}
	os.WriteFile(stale, []byte("#!/bin/sh\necho v1\n"), 0o755)
	os.WriteFile(filepath.Join(appDir, rebuildMarker), []byte("x"), 0o644)
	s := &Server{cfg: Config{Root: root, LogDir: t.TempDir()}}
	a := &App{ID: "rebuilt", Binary: "Apps/rebuilt/rebuilt", Dir: appDir}
	marker := filepath.Join(appDir, rebuildMarker)
	return s, a, stale, marker
}

func TestResolveRebuildsAfterImport(t *testing.T) {
	s, a, stale, marker := writeRebuildFixture(t,
		"package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"v2\") }\n")
	got, err := s.resolveAppBinary(a)
	if err != nil {
		t.Fatalf("resolveAppBinary: %v", err)
	}
	if got != stale {
		t.Errorf("resolved %q, want the rebuilt binary at the configured path %q", got, stale)
	}
	data, rerr := os.ReadFile(got)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if strings.HasPrefix(string(data), "#!/bin/sh") {
		t.Error("stale binary still in place — the rebuild did not run")
	}
	if fileExists(marker) {
		t.Error("marker not removed after a successful rebuild")
	}
}

func TestResolveRebuildFallsBackOnBrokenSource(t *testing.T) {
	s, a, stale, marker := writeRebuildFixture(t,
		"package main\n\nfunc main( {\n") // syntax error — the build must fail
	got, err := s.resolveAppBinary(a)
	if err != nil {
		t.Fatalf("resolveAppBinary: %v", err)
	}
	if got != stale {
		t.Errorf("resolved %q, want the existing binary as fallback", got)
	}
	data, rerr := os.ReadFile(got)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if !strings.HasPrefix(string(data), "#!/bin/sh") {
		t.Error("existing binary was replaced despite the failed rebuild")
	}
	if !fileExists(marker) {
		t.Error("marker removed despite the failed rebuild — the retry-on-next-start promise is broken")
	}
	logData, rerr := os.ReadFile(filepath.Join(s.cfg.LogDir, a.ID+".log"))
	if rerr != nil || !strings.Contains(string(logData), "rebuild failed") {
		t.Errorf("rebuild failure not logged (err=%v)", rerr)
	}
}

// A bundled (.app) launcher must install imports into the data directory:
// its beside-exe container would sit inside the bundle's code-signature
// seal, and Gatekeeper rejects a bundle with unsealed contents.
func TestAppsContainerDirAvoidsAppBundle(t *testing.T) {
	data := t.TempDir()
	bundled := &Server{cfg: Config{
		DataDir:     data,
		ProjectRoot: filepath.Join(t.TempDir(), "AppDeck.app", "Contents", "MacOS"),
	}}
	got, err := bundled.appsContainerDir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(data, "Apps"); got != want {
		t.Errorf("bundled container = %q, want the data dir %q", got, want)
	}

	portable := &Server{cfg: Config{
		DataDir:     data,
		ProjectRoot: filepath.Join(t.TempDir(), "launch"),
	}}
	got, err = portable.appsContainerDir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(portable.cfg.ProjectRoot, "Apps"); got != want {
		t.Errorf("portable container = %q, want beside the launcher %q", got, want)
	}
}

// A source-only import (no carried binary) builds on first Start; the build
// itself satisfies the rebuild marker — the next Start must not rebuild the
// fresh binary again.
func TestFreshBuildConsumesRebuildMarker(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "Apps", "fresh")
	os.MkdirAll(appDir, 0o755)
	os.WriteFile(filepath.Join(appDir, "go.mod"), []byte("module fresh\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(appDir, "main.go"),
		[]byte("package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"v1\") }\n"), 0o644)
	os.WriteFile(filepath.Join(appDir, rebuildMarker), []byte("x"), 0o644)
	s := &Server{cfg: Config{Root: root, LogDir: t.TempDir()}}
	a := &App{ID: "fresh", Binary: "Apps/fresh/fresh", Dir: appDir}

	got, err := s.resolveAppBinary(a)
	if err != nil {
		t.Fatalf("resolveAppBinary: %v", err)
	}
	want := filepath.Join(appDir, "fresh")
	if runtime.GOOS == "windows" {
		want += ".exe"
	}
	if got != want {
		t.Errorf("resolved %q, want %q", got, want)
	}
	if fileExists(filepath.Join(appDir, rebuildMarker)) {
		t.Error("marker survived a fresh build — next start would rebuild the fresh binary again")
	}
}

// The boot sweep retro-marks apps imported before the rebuild marker existed
// (their import carried a stale binary nothing ever flagged). An imported app
// in folder mode can surface through apps.json as Source "registry" — the
// .appdeck-override marker in its folder is the mode-independent proof.
func TestSweepMarksLegacyImportedApps(t *testing.T) {
	data := t.TempDir()
	devTree := t.TempDir()
	s := &Server{cfg: Config{DataDir: data, ProjectRoot: t.TempDir()}}

	legacyDir := filepath.Join(data, "Apps", "legacy")
	os.MkdirAll(legacyDir, 0o755)
	os.WriteFile(filepath.Join(legacyDir, "go.mod"), []byte("module legacy\n"), 0o644)
	os.WriteFile(filepath.Join(legacyDir, "main.go"), []byte("package main\n"), 0o644)
	os.WriteFile(filepath.Join(legacyDir, "legacy"), []byte("#!/bin/sh\necho v1\n"), 0o755)
	os.WriteFile(filepath.Join(legacyDir, embeddedOverrideMarker), []byte("x"), 0o644)

	plainDir := filepath.Join(data, "Apps", "plain") // registry app, never imported
	os.MkdirAll(plainDir, 0o755)
	os.WriteFile(filepath.Join(plainDir, "go.mod"), []byte("module plain\n"), 0o644)
	os.WriteFile(filepath.Join(plainDir, "plain"), []byte("#!/bin/sh\n"), 0o755)

	staticDir := filepath.Join(data, "Apps", "hosted") // imported but not buildable
	os.MkdirAll(staticDir, 0o755)
	os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("<html>"), 0o644)
	os.WriteFile(filepath.Join(staticDir, embeddedOverrideMarker), []byte("x"), 0o644)

	devDir := filepath.Join(devTree, "DevApp") // manifest app outside the data dir
	os.MkdirAll(devDir, 0o755)
	os.WriteFile(filepath.Join(devDir, "go.mod"), []byte("module devapp\n"), 0o644)
	os.WriteFile(filepath.Join(devDir, "devapp"), []byte("#!/bin/sh\n"), 0o755)

	s.apps = []*App{
		{ID: "legacy", Source: "registry", Binary: "Apps/legacy/legacy", Dir: legacyDir},
		{ID: "plain", Source: "registry", Binary: "Apps/plain/plain", Dir: plainDir},
		{ID: "hosted", Source: "manifest", Dir: staticDir},
		{ID: "devapp", Source: "manifest", Binary: "devapp", Dir: devDir},
	}
	s.markLegacyImportsForRebuild()

	if !fileExists(filepath.Join(legacyDir, rebuildMarker)) {
		t.Error("legacy imported app was not flagged for rebuild")
	}
	if fileExists(filepath.Join(plainDir, rebuildMarker)) {
		t.Error("plain registry app must not be flagged (embedded builds refresh it)")
	}
	if fileExists(filepath.Join(staticDir, rebuildMarker)) {
		t.Error("non-buildable app must not be flagged")
	}
	if fileExists(filepath.Join(devDir, rebuildMarker)) {
		t.Error("dev-tree app outside the data dir must not be flagged")
	}
	if !fileExists(filepath.Join(data, rebuildSweepFile)) {
		t.Error("sweep guard not written")
	}

	// One-time: after the guard exists a fresh import-style folder (no
	// marker) stays untouched — only real imports mark from then on.
	freshDir := filepath.Join(data, "Apps", "fresh")
	os.MkdirAll(freshDir, 0o755)
	os.WriteFile(filepath.Join(freshDir, "go.mod"), []byte("module fresh\n"), 0o644)
	os.WriteFile(filepath.Join(freshDir, "fresh"), []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(freshDir, embeddedOverrideMarker), []byte("x"), 0o644)
	os.Remove(filepath.Join(legacyDir, rebuildMarker))
	s.markLegacyImportsForRebuild()
	if fileExists(filepath.Join(freshDir, rebuildMarker)) {
		t.Error("sweep ran a second time — the guard must make it one-shot")
	}
	if fileExists(filepath.Join(legacyDir, rebuildMarker)) {
		t.Error("sweep re-marked after its one pass")
	}
}

func writePruneFixture(t *testing.T, dir string) {
	t.Helper()
	for _, f := range []struct {
		path string
		data []byte
	}{
		{"app.json", []byte(`{"id":"demo"}`)},
		{"demo", []byte("binary")},
		{"icon.png", []byte("png")},
		{"go.mod", []byte("module demo\n")},
		{"go.sum", []byte("sum\n")},
		{"README.md", []byte("docs\n")},
		{"build.sh", []byte("#!/bin/sh\n")},
		{"cmd/demo/main.go", []byte("package main\n")},
		{"internal/pkg/a.go", []byte("package pkg\n")},
		{"docs/guide.md", []byte("guide\n")},
		{"index.html", []byte("<html>")},
		{"css/app.css", []byte("body{}")},
		{"rules/r.json", []byte("{}")},
		{"dist/site.js", []byte("js")},
		{"Scripts/run.sh", []byte("#!/bin/sh\n")},
	} {
		p := filepath.Join(dir, f.path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, f.data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPruneBuildInputs(t *testing.T) {
	dir := t.TempDir()
	writePruneFixture(t, dir)
	if err := pruneBuildInputs(dir); err != nil {
		t.Fatalf("pruneBuildInputs: %v", err)
	}
	for _, gone := range []string{
		"go.mod", "go.sum", "README.md", "build.sh",
		"cmd", "internal", "docs", // dirs emptied or on the build-input list
		filepath.Join("cmd", "demo", "main.go"),
	} {
		if _, err := os.Stat(filepath.Join(dir, gone)); err == nil {
			t.Errorf("%s survived the prune", gone)
		}
	}
	for _, stay := range []string{
		"app.json", "demo", "icon.png", "index.html",
		filepath.Join("css", "app.css"), filepath.Join("rules", "r.json"),
		filepath.Join("dist", "site.js"), filepath.Join("Scripts", "run.sh"),
	} {
		if !fileExists(filepath.Join(dir, stay)) {
			t.Errorf("%s must stay — it is runtime surface", stay)
		}
	}

	// A pending rebuild marker means the sources are still needed.
	marked := t.TempDir()
	writePruneFixture(t, marked)
	os.WriteFile(filepath.Join(marked, rebuildMarker), []byte("x"), 0o644)
	if err := pruneBuildInputs(marked); err != nil {
		t.Fatalf("pruneBuildInputs with marker: %v", err)
	}
	if !fileExists(filepath.Join(marked, "go.mod")) {
		t.Error("a pending rebuild marker must hold the prune")
	}
}

func TestPruneImportedSourcesContainerGuard(t *testing.T) {
	root := t.TempDir() // the container lives under ProjectRoot/Apps
	s := &Server{cfg: Config{ProjectRoot: root, LogDir: t.TempDir()}}

	imported := filepath.Join(root, "Apps", "demo")
	os.MkdirAll(imported, 0o755)
	writePruneFixture(t, imported)
	s.pruneImportedSources(&App{ID: "demo", Dir: imported})
	if fileExists(filepath.Join(imported, "go.mod")) {
		t.Error("an installed app's build inputs must be pruned")
	}

	// A dev-tree app (its folder is the live source project) stays intact.
	dev := filepath.Join(t.TempDir(), "Apps", "devapp")
	os.MkdirAll(dev, 0o755)
	writePruneFixture(t, dev)
	s.pruneImportedSources(&App{ID: "devapp", Dir: dev})
	if !fileExists(filepath.Join(dev, "go.mod")) {
		t.Error("a dev-tree app's sources must never be pruned")
	}
}

func TestPruneImportedSourcesSweep(t *testing.T) {
	data := t.TempDir()
	built := filepath.Join(data, "Apps", "built")
	unbuilt := filepath.Join(data, "Apps", "unbuilt")
	pending := filepath.Join(data, "Apps", "pending")
	for _, d := range []string{built, unbuilt, pending} {
		os.MkdirAll(d, 0o755)
		writePruneFixture(t, d)
	}
	os.WriteFile(filepath.Join(pending, rebuildMarker), []byte("x"), 0o644)
	os.Remove(filepath.Join(unbuilt, "demo")) // never built

	s := &Server{cfg: Config{DataDir: data}, apps: []*App{
		// the fixture's binary is named "demo" in every folder
		{ID: "built", Binary: "Apps/built/demo", Dir: built, Source: "manifest"},
		{ID: "unbuilt", Binary: "Apps/unbuilt/demo", Dir: unbuilt, Source: "manifest"},
		{ID: "pending", Binary: "Apps/pending/demo", Dir: pending, Source: "manifest"},
	}}
	s.pruneImportedSourcesSweep()

	if fileExists(filepath.Join(built, "go.mod")) {
		t.Error("a built import must be pruned by the sweep")
	}
	if !fileExists(filepath.Join(unbuilt, "go.mod")) {
		t.Error("a never-built import keeps its sources until its build")
	}
	if !fileExists(filepath.Join(pending, "go.mod")) {
		t.Error("a pending rebuild marker must hold the sweep")
	}
	if !fileExists(filepath.Join(data, pruneSourcesSweepFile)) {
		t.Error("sweep guard not written")
	}
	// One-time: the second pass changes nothing.
	os.WriteFile(filepath.Join(built, "go.mod"), []byte("module again\n"), 0o644)
	s.pruneImportedSourcesSweep()
	if !fileExists(filepath.Join(built, "go.mod")) {
		t.Error("sweep ran a second time — the guard must make it one-shot")
	}
}
