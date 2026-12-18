package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLooksExecutable(t *testing.T) {
	cases := []struct {
		name string
		b    []byte
		want bool
	}{
		{"macho64le", []byte{0xCF, 0xFA, 0xED, 0xFE, 0x00, 0x00}, true},
		{"macho64be", []byte{0xFE, 0xED, 0xFA, 0xCF, 0x00, 0x00}, true},
		{"fat", []byte{0xCA, 0xFE, 0xBA, 0xBE, 0x00, 0x00}, true},
		{"elf", []byte{0x7F, 'E', 'L', 'F', 0x00, 0x00}, true},
		{"pe", []byte{'M', 'Z', 0x00, 0x00}, true},
		{"text", []byte("#!/bin/sh\nhello"), false},
		{"empty", []byte{}, false},
	}
	for _, c := range cases {
		if got := looksExecutable(c.b); got != c.want {
			t.Errorf("looksExecutable(%s) = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestFillUpdateCheckIncludesReleaseReviewDetails(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	tag := "v1.2.3/preview"
	out := map[string]any{}
	assetName := "AppDeck-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip"
	s.fillUpdateCheck(out, &ghReleaseInfo{
		Tag:  tag,
		Body: "## What's changed\n\n- update dialog shows release notes",
		Assets: []releaseAsset{{
			Name: assetName,
			URL:  "https://example.test/launcher.zip",
			Size: 1024,
		}},
	}, "v2.0.0")

	if out["tag"] != tag || out["latest"] != "v2.0.0" || out["isLatest"] != false {
		t.Fatalf("release version fields = %#v", out)
	}
	if out["platform"] != runtime.GOOS || out["architecture"] != runtime.GOARCH {
		t.Fatalf("platform details = %v/%v", out["platform"], out["architecture"])
	}
	if out["releaseURL"] != "https://github.com/"+updateGitHubOwner+"/"+updateGitHubRepo+"/releases/tag/v1.2.3%2Fpreview" {
		t.Fatalf("release URL = %v", out["releaseURL"])
	}
	asset, ok := out["asset"].(map[string]any)
	if !ok || asset["name"] != assetName || asset["size"] != int64(1024) {
		t.Fatalf("asset details = %#v", out["asset"])
	}
	// the release body rides along so the dialog can show what changed
	if out["notes"] == nil || !strings.Contains(out["notes"].(string), "update dialog shows release notes") {
		t.Fatalf("release notes = %#v", out["notes"])
	}

	// a scrape-sourced release has no body: the key is absent and the
	// dialog falls back to the release-page link
	empty := map[string]any{}
	s.fillUpdateCheck(empty, &ghReleaseInfo{Tag: tag, Assets: []releaseAsset{{
		Name: assetName, URL: "https://example.test/launcher.zip", Size: 1024,
	}}}, "v2.0.0")
	if _, present := empty["notes"]; present {
		t.Fatalf("a body-less release must carry no notes key, got %#v", empty["notes"])
	}
}

func TestReleaseFlavorClassification(t *testing.T) {
	cases := []struct{ tag, want string }{
		{"v1.2.3", "plain"},
		{"aio-v1.2.3", "aio"},
		{"AIO-V2", "aio"},
		{" aio-v3 ", "aio"},
		{"release-aio-1", "plain"}, // only a prefix marks the line
		{"", "plain"},
	}
	for _, c := range cases {
		if got := releaseFlavor(c.tag); got != c.want {
			t.Errorf("releaseFlavor(%q) = %q, want %q", c.tag, got, c.want)
		}
	}
}

func TestNewestReleaseForFlavor(t *testing.T) {
	list := []ghReleaseInfo{{Tag: "v2.0.0"}, {Tag: "aio-v1.9.0"}, {Tag: "v1.0.0"}}
	if rel, ok := newestReleaseForFlavor(list, "aio"); !ok || rel.Tag != "aio-v1.9.0" {
		t.Errorf("aio pick = %v (ok %v)", rel.Tag, ok)
	}
	if rel, ok := newestReleaseForFlavor(list, "plain"); !ok || rel.Tag != "v2.0.0" {
		t.Errorf("plain pick = %v (ok %v)", rel.Tag, ok)
	}
	// a line with no releases falls back to the newest overall, so the
	// dialog can warn about the mismatch instead of hiding the release
	plainOnly := []ghReleaseInfo{{Tag: "v2.0.0"}, {Tag: "v1.0.0"}}
	if rel, ok := newestReleaseForFlavor(plainOnly, "aio"); !ok || rel.Tag != "v2.0.0" {
		t.Errorf("empty-line fallback = %v (ok %v)", rel.Tag, ok)
	}
	if _, ok := newestReleaseForFlavor(nil, "plain"); ok {
		t.Error("an empty list has no newest release")
	}
}

// releaseArtifactPrefix mirrors release.sh: Windows zips are named in lower
// case, the macOS .app and Linux/FreeBSD bundles capitalize AppDeck.
func releaseArtifactPrefix() string {
	if runtime.GOOS == "windows" {
		return "appdeck"
	}
	return "AppDeck"
}

func TestAllInOneAssetName(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"appdeck-aio-windows-amd64.zip", true},
		{"AppDeck-aio-darwin-arm64.zip", true},
		{"AppDeck-aio-linux-amd64.zip", true},
		{"appdeck-allinone-windows-amd64.zip", true}, // releases before the rename
		{"appdeck-windows-amd64.zip", false},
		{"AppDeck-darwin-arm64.zip", false},
		{"appdeck-aiodev-linux-amd64.zip", false}, // aio inside another word is no marker
	}
	for _, c := range cases {
		if got := allInOneAssetName(c.name); got != c.want {
			t.Errorf("allInOneAssetName(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAssetFlavor(t *testing.T) {
	cases := []struct{ name, tag, want string }{
		{"appdeck-aio-windows-amd64.zip", "v1.0.0", "aio"},      // the asset's marker outranks a plain tag
		{"appdeck-allinone-windows-amd64.zip", "v1.0.0", "aio"}, // older releases' spelling, same line
		{"appdeck-windows-amd64.zip", "aio-v1.0.0", "aio"},      // unmarked asset: the tag names the line
		{"appdeck-windows-amd64.zip", "v1.0.0", "plain"},
	}
	for _, c := range cases {
		if got := assetFlavor(c.name, c.tag); got != c.want {
			t.Errorf("assetFlavor(%q, %q) = %q, want %q", c.name, c.tag, got, c.want)
		}
	}
}

func TestRankLauncherAssetsPrefersRunningFlavor(t *testing.T) {
	prefix := releaseArtifactPrefix()
	platform := "-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip"
	plain := releaseAsset{Name: prefix + platform, URL: "https://example.test/plain.zip"}
	// Both spellings the single-file marker has carried — the current aio and
	// the legacy allinone — must steer the pick the same way.
	for _, marker := range []string{"aio", "allinone"} {
		aio := releaseAsset{Name: prefix + "-" + marker + platform, URL: "https://example.test/aio.zip"}
		// A release carrying both lines' artifacts must not hand every install
		// the alphabetically smaller single-file name.
		if got := rankLauncherAssets([]releaseAsset{plain, aio}, "plain"); got[0].Name != plain.Name {
			t.Errorf("%s: plain flavor picked %s first", marker, got[0].Name)
		}
		if got := rankLauncherAssets([]releaseAsset{plain, aio}, "aio"); got[0].Name != aio.Name {
			t.Errorf("%s: aio flavor picked %s first", marker, got[0].Name)
		}
		// A single line's release is served as-is whatever the running flavor.
		if got := rankLauncherAssets([]releaseAsset{aio}, "plain"); len(got) != 1 || got[0].Name != aio.Name {
			t.Errorf("%s: no-preference release changed: %v", marker, got)
		}
	}
}

// TestFillUpdateCheckFlavorFields pins the check endpoint's flavor wiring:
// the picked asset follows the running flavor on a mixed release, and the
// mismatch flag compares the picked build's line against this build's.
func TestFillUpdateCheckFlavorFields(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	prefix := releaseArtifactPrefix()
	platform := "-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip"
	plainName := prefix + platform
	aioName := prefix + "-aio" + platform
	assets := []releaseAsset{
		{Name: plainName, URL: "https://example.test/plain.zip"},
		{Name: aioName, URL: "https://example.test/aio.zip"},
	}
	out := map[string]any{}
	s.fillUpdateCheck(out, &ghReleaseInfo{Tag: "aio-v1.0.0", Assets: assets}, "aio-v1.0.0")
	wantAsset := plainName
	if runningFlavor() == "aio" {
		wantAsset = aioName
	}
	asset, ok := out["asset"].(map[string]any)
	if !ok || asset["name"] != wantAsset {
		t.Fatalf("picked asset = %#v, want the %s build (%s)", out["asset"], runningFlavor(), wantAsset)
	}
	if out["flavor"] != "aio" {
		t.Fatalf("release flavor = %v", out["flavor"])
	}
	if mismatch, _ := out["flavorMismatch"].(bool); mismatch != (runningFlavor() != "aio") {
		t.Fatalf("flavorMismatch = %v (running flavor %s)", out["flavorMismatch"], runningFlavor())
	}

	// An older release: allinone-named build under a plain tag. The marker
	// says all-in-one, so the dialog must not call it a cross-line pick for
	// an all-in-one install — nor let a plain one install it unwarned.
	legacy := map[string]any{}
	s.fillUpdateCheck(legacy, &ghReleaseInfo{Tag: "v0.9.0", Assets: []releaseAsset{{
		Name: prefix + "-allinone" + platform, URL: "https://example.test/legacy.zip", Size: 1024,
	}}}, "v0.9.0")
	if legacy["flavor"] != "aio" {
		t.Fatalf("legacy allinone asset flavor = %v, want aio", legacy["flavor"])
	}
	if mismatch, _ := legacy["flavorMismatch"].(bool); mismatch != (runningFlavor() != "aio") {
		t.Fatalf("legacy flavorMismatch = %v (running flavor %s)", legacy["flavorMismatch"], runningFlavor())
	}
}

func TestStagedLauncherUpdateCanBeCancelledBeforeCommit(t *testing.T) {
	s := &Server{}
	token, err := s.stageLauncherUpdate([]byte("validated archive"), "test package", "v0.0.0-test")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.cancelStagedLauncherUpdate(token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.commitStagedLauncherUpdate(token); err == nil {
		t.Fatal("canceled update should not be committable")
	}
}

// nativeExeBytes returns a minimal executable image the running platform
// accepts — Mach-O on darwin, a 64-byte PE (MZ header, PE\0\0 signature with
// the AMD64 machine type) on Windows. The update picker refuses
// foreign-platform binaries by design, so update fixtures must carry the
// host's own format.
func nativeExeBytes() []byte {
	switch runtime.GOOS {
	case "windows":
		b := make([]byte, 0x46)
		b[0], b[1] = 'M', 'Z'
		binary.LittleEndian.PutUint32(b[0x3C:0x40], 0x40)
		copy(b[0x40:0x46], []byte{'P', 'E', 0x00, 0x00, 0x64, 0x86})
		return b
	case "darwin":
		return []byte{0xCF, 0xFA, 0xED, 0xFE, 0x01, 0x02, 0x03}
	default:
		return []byte{0x7F, 'E', 'L', 'F', 0x02, 0x01, 0x01, 0x00}
	}
}

func TestLauncherExecutableFromZip(t *testing.T) {
	machO := nativeExeBytes()

	// Bare single executable.
	z := buildZipBytes(t, map[string][]byte{"appdeck": machO})
	got, pick, err := launcherExecutableFromZip(zipReader(t, z))
	if err != nil || len(got) != len(machO) || pick == nil {
		t.Errorf("bare: %v, %v", len(got), err)
	}

	// App bundle: the MacOS executable wins over stray files.
	z = buildZipBytes(t, map[string][]byte{
		"AppDeck.app/Contents/Info.plist":     []byte("<plist/>"),
		"AppDeck.app/Contents/MacOS/AppDeck":  machO,
		"AppDeck.app/Contents/Resources/Info": []byte("x"),
		"readme.txt":                          []byte("hi"),
	})
	got, _, err = launcherExecutableFromZip(zipReader(t, z))
	if err != nil || len(got) != len(machO) {
		t.Errorf("bundle: %v, %v", len(got), err)
	}

	// Folder-mode release bundles also place dashboard files in MacOS.
	// They are not executables and must not make the launcher ambiguous.
	z = buildZipBytes(t, map[string][]byte{
		"AppDeck.app/Contents/Info.plist":             []byte("<plist/>"),
		"AppDeck.app/Contents/MacOS/AppDeck":          machO,
		"AppDeck.app/Contents/MacOS/index.html":       []byte("<html>dashboard</html>"),
		"AppDeck.app/Contents/MacOS/apps.json":        []byte(`{"apps":[]}`),
		"AppDeck.app/Contents/Resources/AppDeck.icns": []byte("icon"),
	})
	got, pick2, err := launcherExecutableFromZip(zipReader(t, z))
	if err != nil || !bytes.Equal(got, machO) {
		t.Errorf("folder-mode bundle: %v, %v", got, err)
	}
	if pick2 == nil || filepath.Base(pick2.Name) != "AppDeck" {
		t.Errorf("folder-mode pick = %v", pick2)
	}

	// Several bare files → ambiguous.
	z = buildZipBytes(t, map[string][]byte{"a": machO, "b": machO})
	if _, _, err := launcherExecutableFromZip(zipReader(t, z)); err == nil {
		t.Error("several bare executables should be refused")
	}

	// A single non-executable file → refused.
	z = buildZipBytes(t, map[string][]byte{"notes.md": []byte("hello")})
	if _, _, err := launcherExecutableFromZip(zipReader(t, z)); err == nil {
		t.Error("non-executable content should be refused")
	}

	// Nothing at root depth, no bundle → refused.
	z = buildZipBytes(t, map[string][]byte{"deep/dir/tool": machO})
	if _, _, err := launcherExecutableFromZip(zipReader(t, z)); err == nil {
		t.Error("nested-only files should be refused")
	}
}

// buildZip assembles an in-memory zip with binary file contents.
func buildZipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, data := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCustomToolPathRoundTrip(t *testing.T) {
	dir := t.TempDir()

	// Register a real binary inside a tool directory.
	binDir := filepath.Join(dir, "tools", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cargoName := "cargo"
	if runtime.GOOS == "windows" {
		cargoName = "cargo.exe" // tool lookup demands the executable suffix
	}
	cargo := filepath.Join(binDir, cargoName)
	if err := os.WriteFile(cargo, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	customToolMu.Lock()
	saved := customToolPaths
	customToolPaths = map[string]string{}
	customToolMu.Unlock()
	t.Cleanup(func() {
		customToolMu.Lock()
		customToolPaths = saved
		customToolMu.Unlock()
	})

	// A directory is resolved to the cargo binary inside it.
	if err := setCustomToolPath(dir, "rust", filepath.Dir(binDir)); err != nil {
		t.Fatalf("setCustomToolPath: %v", err)
	}
	if got := registeredToolPath("rust"); got != cargo {
		t.Errorf("registeredToolPath = %q, want %q", got, cargo)
	}

	// The registry persists and reloads.
	customToolMu.Lock()
	customToolPaths = map[string]string{}
	customToolMu.Unlock()
	loadCustomToolPaths(dir)
	if got := registeredToolPath("rust"); got != cargo {
		t.Errorf("after reload registeredToolPath = %q, want %q", got, cargo)
	}

	// Clearing works, and unknown tools are rejected.
	if err := setCustomToolPath(dir, "rust", ""); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if got := registeredToolPath("rust"); got != "" {
		t.Errorf("after clear = %q, want empty", got)
	}
	if err := setCustomToolPath(dir, "not-a-tool", "/bin/x"); err == nil {
		t.Error("unknown tool should be rejected")
	}

	// A nonexistent path registers nothing.
	if err := setCustomToolPath(dir, "go", "/no/such/dir"); err != nil {
		t.Fatal(err)
	}
	if got := registeredToolPath("go"); got != "" {
		t.Errorf("nonexistent path = %q, want empty", got)
	}
}

func TestInstalledToolBinary(t *testing.T) {
	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	if got := installedToolBinary("go", "/tmp/x"); got != filepath.Join("/tmp/x", "go", "bin", "go"+exe) {
		t.Errorf("go = %q", got)
	}
	if got := installedToolBinary("rust", ""); got != filepath.Join(toolsRoot(), "cargo", "bin", "cargo"+exe) {
		t.Errorf("rust = %q", got)
	}
	if got := installedToolBinary("nginx", "/tmp/x"); got != "" {
		t.Errorf("nginx = %q, want empty", got)
	}
}

func zipReader(t *testing.T, body []byte) *zip.Reader {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	return zr
}

// TestUpdateAcceptsFolderModeRelease pins the cross-mode update: a
// folder-mode release zip (runtime files beside the launcher inside
// Contents/MacOS/) is a valid update, and its runtime files land next to
// the installed exe — the Apps/ tree never overwrites existing files.
func TestUpdateAcceptsFolderModeRelease(t *testing.T) {
	machO := nativeExeBytes()
	z := buildZipBytes(t, map[string][]byte{
		"AppDeck.app/Contents/MacOS/AppDeck":                machO,
		"AppDeck.app/Contents/MacOS/index.html":             []byte("<html>dash</html>"),
		"AppDeck.app/Contents/MacOS/apps.json":              []byte(`{"apps":[]}`),
		"AppDeck.app/Contents/MacOS/Apps/newbie/index.html": []byte("x"),
	})
	zr := zipReader(t, z)
	_, pick, err := launcherExecutableFromZip(zr)
	if err != nil {
		t.Fatalf("folder-mode release refused: %v", err)
	}
	dest := t.TempDir()
	// An existing installed app must survive the companion install.
	os.MkdirAll(filepath.Join(dest, "Apps", "installed"), 0o755)
	os.WriteFile(filepath.Join(dest, "Apps", "installed", "keep.txt"), []byte("mine"), 0o644)
	n, err := installRuntimeCompanions(zr, pick, filepath.Join(dest, "AppDeck"))
	if err != nil {
		t.Fatalf("installRuntimeCompanions: %v", err)
	}
	if n != 3 {
		t.Errorf("companions written = %d, want 3 (index.html, apps.json, Apps/newbie/index.html)", n)
	}
	if got, _ := os.ReadFile(filepath.Join(dest, "index.html")); string(got) != "<html>dash</html>" {
		t.Errorf("index.html not installed: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dest, "Apps", "installed", "keep.txt")); string(got) != "mine" {
		t.Error("existing Apps/ contents were overwritten")
	}
	if !fileExists(filepath.Join(dest, "Apps", "newbie", "index.html")) {
		t.Error("new Apps/ entry not installed")
	}
}

// The registry beside the exe is operator state: companion installs must
// not overwrite an existing apps.json.
func TestCompanionsDoNotOverwriteAppsJSON(t *testing.T) {
	machO := nativeExeBytes()
	z := buildZipBytes(t, map[string][]byte{
		"AppDeck.app/Contents/MacOS/AppDeck":   machO,
		"AppDeck.app/Contents/MacOS/apps.json": []byte(`{"apps":[]}`),
	})
	zr, err := zip.NewReader(bytes.NewReader(z), int64(len(z)))
	if err != nil {
		t.Fatal(err)
	}
	_, pick, err := launcherExecutableFromZip(zr)
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	existing := filepath.Join(dest, "apps.json")
	os.WriteFile(existing, []byte(`{"apps":[{"id":"mine"}]}`), 0o644)
	n, err := installRuntimeCompanions(zr, pick, filepath.Join(dest, "AppDeck"))
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("companions written = %d, want 0 (apps.json exists)", n)
	}
	got, _ := os.ReadFile(existing)
	if string(got) != `{"apps":[{"id":"mine"}]}` {
		t.Errorf("apps.json was overwritten: %s", got)
	}
}

// ---- the two update channels -------------------------------------------------

// TestResolveLocalUpdateSource covers the dev channel's source shapes: a zip
// file, a bare built binary, a release folder (newest zip inside), and an
// AppDeck.app directory — each must come back as a zip the installer accepts.
func TestResolveLocalUpdateSource(t *testing.T) {
	machO := nativeExeBytes()
	dir := t.TempDir()

	// A zip file passes straight through.
	zipPath := filepath.Join(dir, "AppDeck-darwin-arm64.zip")
	zbody := buildZipBytes(t, map[string][]byte{"appdeck": machO})
	if err := os.WriteFile(zipPath, zbody, 0o644); err != nil {
		t.Fatal(err)
	}
	got, label, err := resolveLocalUpdateSource(zipPath)
	if err != nil || !bytes.Equal(got, zbody) || label != "AppDeck-darwin-arm64.zip" {
		t.Errorf("zip file: label=%q err=%v", label, err)
	}

	// A bare built binary is zipped as a single entry the picker accepts.
	binPath := filepath.Join(dir, "appdeck")
	if err := os.WriteFile(binPath, machO, 0o755); err != nil {
		t.Fatal(err)
	}
	got, label, err = resolveLocalUpdateSource(binPath)
	if err != nil {
		t.Fatalf("bare binary: %v", err)
	}
	data, _, err := launcherExecutableFromZip(zipReader(t, got))
	if err != nil || !bytes.Equal(data, machO) {
		t.Errorf("bare binary zip not installable: %v", err)
	}
	if label == "" {
		t.Error("bare binary label is empty")
	}

	// A directory with zips: the NEWEST one wins (release/ output flow).
	old := filepath.Join(dir, "release", "old.zip")
	new := filepath.Join(dir, "release", "new.zip")
	os.MkdirAll(filepath.Join(dir, "release"), 0o755)
	os.WriteFile(old, buildZipBytes(t, map[string][]byte{"old": machO}), 0o644)
	os.WriteFile(new, buildZipBytes(t, map[string][]byte{"appdeck": machO}), 0o644)
	past := time.Now().Add(-time.Hour)
	os.Chtimes(old, past, past)
	got, label, err = resolveLocalUpdateSource(filepath.Join(dir, "release"))
	if err != nil || label != "new.zip" {
		t.Errorf("release dir: label=%q err=%v — the newest zip must win", label, err)
	}

	// A directory holding ONE .app bundle zips with the bundle as root, so
	// the folder-mode shape survives and the installer accepts it.
	bundle := filepath.Join(dir, "stage", "AppDeck.app")
	os.MkdirAll(filepath.Join(bundle, "Contents", "MacOS"), 0o755)
	os.WriteFile(filepath.Join(bundle, "Contents", "MacOS", "AppDeck"), machO, 0o755)
	os.WriteFile(filepath.Join(bundle, "Contents", "MacOS", "index.html"), []byte("<html>dash</html>"), 0o644)
	got, label, err = resolveLocalUpdateSource(filepath.Join(dir, "stage"))
	if err != nil {
		t.Fatalf("bundle dir: %v", err)
	}
	if !zipHasFolderRuntime(got) {
		t.Error("bundled dir zip lost the folder-mode runtime layout")
	}
	if _, _, err := launcherExecutableFromZip(zipReader(t, got)); err != nil {
		t.Errorf("bundle dir zip not installable: %v", err)
	}
	if label == "" {
		t.Error("bundle dir label is empty")
	}

	// Errors: nothing given, path that does not exist, non-executable file.
	if _, _, err := resolveLocalUpdateSource("  "); err == nil {
		t.Error("empty path must error")
	}
	if _, _, err := resolveLocalUpdateSource(filepath.Join(dir, "nope")); err == nil {
		t.Error("missing path must error")
	}
	notes := filepath.Join(dir, "notes.md")
	os.WriteFile(notes, []byte("hello"), 0o644)
	if _, _, err := resolveLocalUpdateSource(notes); err == nil {
		t.Error("a text file is neither zip nor binary — must error")
	}
}

// TestUpdateUpToDate: versions are build dates (or "dev"), so the honest
// comparison is exact equality — the user decides on anything else.
func TestUpdateUpToDate(t *testing.T) {
	old, oldRelease := launcherVersion, launcherRelease
	t.Cleanup(func() { launcherVersion, launcherRelease = old, oldRelease })
	launcherVersion, launcherRelease = "2026-10-20", ""
	if !updateUpToDate("2026-10-20") {
		t.Error("exact match must be up to date")
	}
	if updateUpToDate("2026-10-19") {
		t.Error("a different tag must not count as up to date")
	}
	launcherVersion = "dev"
	if updateUpToDate("2026-10-20") {
		t.Error("a dev build is never the release")
	}
	// A build cut for a tagged release (release.sh RELEASE_TAG) is that
	// release, whatever its build date.
	launcherRelease = "v0.7.0"
	if !updateUpToDate("v0.7.0") {
		t.Error("the stamped release tag must be up to date")
	}
	if updateUpToDate("v0.8.0") {
		t.Error("a newer tag differs from the stamped release")
	}
}

// releaseState is what makes "up to date" true after a self-update, and
// what tells an install awaiting its restart from the release actually
// running. The record is keyed on the executable path (installs may share a
// data directory) and on the process that did the install.
func TestReleaseStateRunningVersusPending(t *testing.T) {
	oldRelease, oldStarted := launcherRelease, procStartedAt
	t.Cleanup(func() { launcherRelease, procStartedAt = oldRelease, oldStarted })
	launcherRelease = ""
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	if running, pending := s.releaseState(); running != "" || pending != "" {
		t.Fatalf("no record: release state = %q/%q, want none", running, pending)
	}

	s.recordInstalledRelease("v1.2.3")
	// The process that installed it still runs the old binary.
	running, pending := s.releaseState()
	if running != "" || pending != "v1.2.3" {
		t.Fatalf("right after the install: release state = %q/%q, want pending v1.2.3", running, pending)
	}
	if s.updateUpToDate("v1.2.3") {
		t.Error("a package that is installed but not running is not up to date yet")
	}

	// The next launcher process was started from that package.
	procStartedAt--
	if running, pending = s.releaseState(); running != "v1.2.3" || pending != "" {
		t.Fatalf("after the restart: release state = %q/%q, want running v1.2.3", running, pending)
	}
	if !s.updateUpToDate("v1.2.3") {
		t.Error("the recorded release must count as up to date once it is running")
	}
	if s.updateUpToDate("v1.2.4") {
		t.Error("another tag differs from the running release")
	}

	// The build's own stamp outranks a record: it describes exactly this
	// executable, the record only some process at this path.
	launcherRelease = "v1.3.0"
	if running, _ = s.releaseState(); running != "v1.3.0" {
		t.Fatalf("stamped build: running = %q, want the stamp v1.3.0", running)
	}
	launcherRelease = ""

	// A record another install left in a shared data directory is not this one's.
	other, _ := json.Marshal(installedRelease{Tag: "v0.1.0", Exe: filepath.Join(t.TempDir(), "other", "AppDeck"), PID: os.Getpid(), StartedAt: procStartedAt})
	if err := os.WriteFile(filepath.Join(s.cfg.DataDir, installedReleaseFile), other, 0o644); err != nil {
		t.Fatal(err)
	}
	if running, pending = s.releaseState(); running != "" || pending != "" {
		t.Fatalf("another install's record: release state = %q/%q, want none", running, pending)
	}
}

// The update endpoint replaces the program itself — it must refuse every
// non-loopback peer even when the dashboard is LAN-open.
func TestServeUpdateLoopbackOnly(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	post := func(remote, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/update", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Content-Length", strconv.Itoa(len(body)))
		r.RemoteAddr = remote
		w := httptest.NewRecorder()
		s.serveUpdate(w, r)
		return w
	}
	if w := post("192.0.2.5:4444", `{"path":"/tmp/x"}`); w.Code != http.StatusForbidden {
		t.Errorf("LAN peer status = %d, want 403", w.Code)
	}
	// A loopback peer gets past the guard (and then fails on the missing
	// path — 400, not 403).
	if w := post("127.0.0.1:4444", `{"path":"/tmp/x"}`); w.Code == http.StatusForbidden {
		t.Error("loopback peer was refused by the guard")
	}
}

func TestGithubTokenFromEnv(t *testing.T) {
	t.Setenv("GH_TOKEN", "tok-from-env")
	t.Setenv("GITHUB_TOKEN", "")
	if got := githubToken(); got != "tok-from-env" {
		t.Errorf("githubToken = %q, want the GH_TOKEN value", got)
	}
}

func TestNormalizeUpdateChannel(t *testing.T) {
	for in, want := range map[string]string{
		"": "github", "github": "github", "weird": "github", "local": "local",
	} {
		if got := normalizeUpdateChannel(in); got != want {
			t.Errorf("normalizeUpdateChannel(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestMaterializeFolderDeck verifies the all-in-one → folder-mode conversion
// logic. Test builds have an EMPTY embedded FS, so:
//   - Normal apps (binary-only, with on-disk Dir) → kept in the output registry.
//   - Hosted apps with Dir=="" (assets only inside the old exe) → extractTree
//     yields nothing → the app is DROPPED from the materialized registry.
func TestMaterializeFolderDeck(t *testing.T) {
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	exeDir := filepath.Join(dir, "bundle")
	exePath := filepath.Join(exeDir, "AppDeck")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}

	s := &Server{
		cfg: Config{DataDir: dataDir},
		apps: []*App{
			// Normal app with a binary on disk — should be kept.
			{ID: "descale", Name: "Descale", Port: 8212, RawDir: "Apps/descale"},
			// Another normal app (binary-only, no launcher hosting).
			{ID: "sentinel", Name: "Sentinel", Port: 9095, Binary: "sentinel", RawDir: "apps/sentinel"},
			// Hosted app with Dir="" — assets only inside the embedded FS.
			// In test builds (embeddedBuild=false, empty FS), extractTree
			// produces no files, so this app MUST be dropped.
			{ID: "gita", Name: "Gita", ServedBy: "launcher", Dir: ""},
			// Another hosted app with Dir="" — also dropped.
			{ID: "house", Name: "House", ServedBy: "launcher", Dir: ""},
			// A hosted app that HAS a Dir (assets already on disk) — kept.
			{ID: "recall", Name: "Recall", ServedBy: "launcher", Dir: "/some/path", RawDir: "Apps/recall"},
			// Nil entry — skipped silently.
			nil,
			// Empty ID — skipped.
			{ID: ""},
		},
		byID: make(map[string]*App),
	}
	for _, a := range s.apps {
		if a != nil && a.ID != "" {
			s.byID[a.ID] = a
		}
	}

	kept, err := s.materializeFolderDeck(exePath)
	if err != nil {
		t.Fatalf("materializeFolderDeck: %v", err)
	}

	// The two hosted apps with Dir=="" should be dropped (empty embedded FS
	// means no assets to unpack). Normal apps and hosted apps with Dir are kept.
	wantKept := 3 // descale, sentinel, recall
	if kept != wantKept {
		t.Errorf("kept = %d, want %d", kept, wantKept)
	}

	// Verify the registry file was written beside the exe.
	regPath := filepath.Join(exeDir, "apps.json")
	data, err := os.ReadFile(regPath)
	if err != nil {
		t.Fatalf("reading apps.json: %v", err)
	}

	// Parse and check the written registry.
	var reg struct {
		Apps []struct {
			ID       string `json:"id"`
			ServedBy string `json:"servedBy,omitempty"`
			RawDir   string `json:"dir"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(data, &reg); err != nil {
		t.Fatalf("unmarshal apps.json: %v\ncontent: %s", err, data)
	}
	if len(reg.Apps) != wantKept {
		t.Fatalf("registry has %d apps, want %d: %s", len(reg.Apps), wantKept, data)
	}

	ids := map[string]bool{}
	for _, a := range reg.Apps {
		ids[a.ID] = true
	}
	for _, want := range []string{"descale", "sentinel", "recall"} {
		if !ids[want] {
			t.Errorf("expected app %q in registry, not found", want)
		}
	}
	for _, dropped := range []string{"gita", "house"} {
		if ids[dropped] {
			t.Errorf("hosted app %q (Dir=\"\") should have been dropped", dropped)
		}
	}
}

func TestSameExePath(t *testing.T) {
	if !sameExePath(`C:\Users\mguri\Desktop\AppDeck.exe`, `C:\Users\mguri\Desktop\appdeck.exe`) {
		if runtime.GOOS == "windows" {
			t.Fatal("expected Windows exe comparison to ignore case")
		}
	} else if runtime.GOOS != "windows" {
		t.Fatal("expected non-Windows exe comparison to preserve case")
	}
}
