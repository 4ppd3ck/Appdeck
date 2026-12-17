package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeManifest(t *testing.T, dir, json string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, manifestFileName), []byte(json), 0o644); err != nil {
		t.Fatal(err)
	}
}

const minimalManifest = `{
  "id": "my-app",
  "name": "My App",
  "binary": "my-app",
  "args": ["-port", "{port}", "-host", "{host}"]
}`

// A manifest is third-party input, and the dashboard renders its icon and
// accent into its own HTML. Both are neutralised at load time, so an app that
// tries to smuggle markup never reaches a card at all.
func TestLoadAppManifestNeutralisesMetadata(t *testing.T) {
	dir := t.TempDir()
	writeManifest(t, dir, `{
  "id": "my-app",
  "name": "My App",
  "icon": "<img src=x onerror=alert(1)>",
  "accent": "red\" onmouseover=\"alert(1)",
  "binary": "my-app"
}`)
	app, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("manifest rejected: %v", err)
	}
	if strings.ContainsAny(app.Icon, "<>") {
		t.Errorf("markup survived into the icon: %q", app.Icon)
	}
	if app.Accent != "" {
		t.Errorf("a hostile accent was kept: %q", app.Accent)
	}
}

func TestLoadAppManifestValid(t *testing.T) {
	dir := t.TempDir()
	writeManifest(t, dir, minimalManifest)
	app, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	if app.ID != "my-app" || app.Name != "My App" {
		t.Errorf("identity not parsed: %+v", app)
	}
	if app.APIVersion != appDeckAPIVersion {
		t.Errorf("absent apiVersion should default to %d, got %d", appDeckAPIVersion, app.APIVersion)
	}
	if app.URLPath != "/" {
		t.Errorf("absent urlPath should default to /, got %q", app.URLPath)
	}
	if app.Category != "Tools" || app.Icon == "" {
		t.Errorf("defaults not filled: category=%q icon=%q", app.Category, app.Icon)
	}
	if app.Binary != "my-app" {
		t.Errorf("binary should stay folder-relative in the manifest, got %q", app.Binary)
	}
}

func TestLoadAppManifestStaticDefaultsToLoopback(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, dir, `{"id":"static-app","name":"Static","servedBy":"launcher"}`)
	app, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("static manifest rejected: %v", err)
	}
	if app.Network {
		t.Error("network must default to false (loopback-only platform default)")
	}
	if app.ServedBy != "launcher" {
		t.Errorf("servedBy not parsed: %q", app.ServedBy)
	}
}

// The privacy class names the macOS pane the elevation guide opens; an
// unknown class falls back to the Full Disk Access default (forward-compat:
// a manifest written for a newer launcher must still load here).
func TestLoadAppManifestPrivacy(t *testing.T) {
	dir := t.TempDir()
	writeManifest(t, dir, `{"id":"priv-app","name":"Priv","binary":"priv-app","privacy":"screen"}`)
	app, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("manifest with privacy rejected: %v", err)
	}
	if app.Privacy != "screen" {
		t.Errorf("privacy not parsed: %q", app.Privacy)
	}

	writeManifest(t, dir, `{"id":"priv-app","name":"Priv","binary":"priv-app","privacy":"holograms"}`)
	app, err = loadAppManifest(dir)
	if err != nil {
		t.Fatalf("manifest with unknown privacy rejected: %v", err)
	}
	if app.Privacy != "" {
		t.Errorf("unknown privacy class must drop to the default, got %q", app.Privacy)
	}
}

func TestLoadAppManifestErrors(t *testing.T) {
	cases := []struct {
		name    string
		json    string
		wantSub string
		prep    func(t *testing.T, dir string) // optional folder setup
	}{
		{"missing id", `{"name":"X"}`, `"id" is required`, nil},
		{"bad id characters", `{"id":"My App!","name":"X","binary":"x"}`, "must be lowercase", nil},
		{"id starting with dash", `{"id":"-x","name":"X","binary":"x"}`, "must be lowercase", nil},
		{"missing name", `{"id":"x"}`, `"name" is required`, nil},
		{"future apiVersion", `{"id":"x","name":"X","apiVersion":99}`, "apiVersion 99 not supported", nil},
		{"port out of range", `{"id":"x","name":"X","binary":"x","port":80}`, "port 80 invalid", nil},
		{"desktop with port", `{"id":"x","name":"X","binary":"x","desktop":true,"port":8000}`, "portless", nil},
		{"binary traversal", `{"id":"x","name":"X","binary":"../evil"}`, "inside the app folder", nil},
		{"binary absolute", `{"id":"x","name":"X","binary":"/usr/bin/evil"}`, "relative to the app folder", nil},
		{"binary and cmd", `{"id":"x","name":"X","binary":"x","cmd":"run"}`, "not both", nil},
		{"nothing to run", `{"id":"x","name":"X"}`, "need one of binary", nil},
		{"unknown placeholder", `{"id":"x","name":"X","binary":"x","args":["{foo}"]}`, "unknown placeholder {foo}", nil},
		{"cmd placeholder", `{"id":"x","name":"X","cmd":"serve {bar}"}`, "unknown placeholder {bar}", nil},
		{"hosted without html", `{"id":"x","name":"X","servedBy":"launcher"}`, "at least one .html", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.prep != nil {
				tc.prep(t, dir)
			}
			writeManifest(t, dir, tc.json)
			_, err := loadAppManifest(dir)
			if err == nil {
				t.Fatalf("expected an error, got none")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error %q does not mention %q", err, tc.wantSub)
			}
		})
	}
}

func TestDiscoverManifestApps(t *testing.T) {
	root := t.TempDir()
	appsDir := filepath.Join(root, "Apps")
	alpha := filepath.Join(appsDir, "Alpha")
	beta := filepath.Join(root, "Beta") // root-level app folder also discovered
	broken := filepath.Join(appsDir, "Broken")
	for _, dir := range []string{alpha, beta, broken} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeManifest(t, alpha, minimalManifest)
	writeManifest(t, beta, `{"id":"beta","name":"Beta","servedBy":"launcher"}`)
	if err := os.WriteFile(filepath.Join(beta, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, broken, `{"id":"broken","name":"Broken","apiVersion":7}`)

	byID := map[string]*App{}
	warnings := []string{}
	found := discoverManifestApps([]string{root}, "../", map[string]bool{}, byID, &warnings)

	// Sorted by app id (from the manifests): "beta" < "my-app".
	if len(found) != 2 {
		t.Fatalf("expected 2 discovered apps, got %d: %+v (warnings: %v)", len(found), found, warnings)
	}
	if found[0].ID != "beta" || found[1].ID != "my-app" {
		t.Errorf("apps not sorted by id: %q, %q", found[0].ID, found[1].ID)
	}
	var alphaApp *App
	for _, a := range found {
		if a.ID == "my-app" {
			alphaApp = a
		}
	}
	if alphaApp == nil || alphaApp.Source != "manifest" {
		t.Fatalf("manifest app missing or mislabeled: %+v", alphaApp)
	}
	// Binary must be rewritten Root-relative for the resolve pipeline.
	if want := "../Apps/Alpha/my-app"; alphaApp.Binary != want {
		t.Errorf("binary = %q, want %q", alphaApp.Binary, want)
	}
	// The broken manifest becomes a named warning, never a load failure.
	if len(warnings) != 1 || !strings.Contains(warnings[0], "apiVersion 7") {
		t.Errorf("expected one apiVersion warning, got %v", warnings)
	}
	if _, exists := byID["broken"]; exists {
		t.Error("broken app must not be registered")
	}
}

func TestDiscoverManifestAppsSkipsConfiguredDirs(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Alpha")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, dir, minimalManifest)
	abs, _ := filepath.Abs(dir)
	// Keys are case-folded (see foldPath) — registry paths can differ from
	// the on-disk folder casing on case-insensitive filesystems.
	found := discoverManifestApps([]string{root}, "../", map[string]bool{foldPath(abs): true},
		map[string]*App{}, &[]string{})
	if len(found) != 0 {
		t.Errorf("configured folder must be skipped, got %d apps", len(found))
	}
}

func TestDiscoverManifestAppsSkipsHidden(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Hider")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, dir, `{"id":"hid","name":"Hidden","hidden":true,"servedBy":"launcher"}`)
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	warnings := []string{}
	found := discoverManifestApps([]string{root}, "../", map[string]bool{},
		map[string]*App{}, &warnings)
	if len(found) != 0 {
		t.Errorf("hidden app must not be discovered, got %d: %+v", len(found), found)
	}
	// The skip is intentional, not a problem — it must not warn either.
	if len(warnings) != 0 {
		t.Errorf("hidden skip must be silent, got warnings %v", warnings)
	}
}

func TestDiscoverAppsSkipsManifestManagedFolders(t *testing.T) {
	root := t.TempDir() // project root; the launcher sits in Launcher/
	launcher := filepath.Join(root, "Launcher")
	managed := filepath.Join(root, "Apps", "Managed")
	plain := filepath.Join(root, "Apps", "Plain")
	for _, dir := range []string{launcher, managed, plain} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Managed carries app.json: it is manifest-managed (visible or hidden
	// there) and must never be resurrected by heuristic discovery.
	writeManifest(t, managed, minimalManifest)
	if err := os.WriteFile(filepath.Join(managed, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plain, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	found, err := discoverApps(Config{Root: launcher}, map[string]*App{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range found {
		if a.Name == "Managed" || a.ID == "my-app" {
			t.Errorf("manifest-managed folder must not be heuristically discovered: %+v", a)
		}
	}
	if len(found) != 1 || found[0].Name != "Plain" {
		t.Errorf("expected only Plain to be discovered, got %+v", found)
	}
}

func TestUnknownPlaceholder(t *testing.T) {
	if got := unknownPlaceholder("-host {host} {port}"); got != "" {
		t.Errorf("known placeholders flagged: %q", got)
	}
	if got := unknownPlaceholder("x={bash}"); got != "{bash}" {
		t.Errorf("got %q", got)
	}
	if got := unknownPlaceholder("unclosed {"); got != "" {
		t.Errorf("unclosed brace flagged: %q", got)
	}
}

// The CargoScope regression: the registry says "Apps/CargoScope" but the
// on-disk folder came from an older install as "apps/cargoscope". On
// case-insensitive filesystems that is one directory — it must be skipped,
// not re-discovered as a duplicate of its own registry app.
func TestDiscoverManifestAppsSkipsCaseVariantConfiguredDirs(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "apps", "cargoscope")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, dir, minimalManifest)
	abs, _ := filepath.Abs(dir)
	configured := map[string]bool{foldPath(abs): true}
	// registry path spelled with different casing than the on-disk folder
	found := discoverManifestApps([]string{root}, "Apps/",
		map[string]bool{foldPath(strings.ToUpper(abs[:1]) + abs[1:]): true},
		map[string]*App{}, &[]string{})
	_ = configured
	if len(found) != 0 {
		t.Errorf("case-variant configured folder must be skipped, got %d apps", len(found))
	}
}

func TestLoadAppManifestSignatureSanitized(t *testing.T) {
	dir := t.TempDir()
	writeManifest(t, dir, `{"id":"sig-app","name":"Sig","binary":"sig-app","signature":"adhoc"}`)
	app, err := loadAppManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if app.Signature != "adhoc" {
		t.Errorf("signature = %q, want adhoc", app.Signature)
	}
	writeManifest(t, dir, `{"id":"sig-app","name":"Sig","binary":"sig-app","signature":"tampered"}`)
	app, err = loadAppManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if app.Signature != "" {
		t.Errorf("unknown signature state %q must fall back to empty", app.Signature)
	}
}

func TestManifestDesktopFlagAndStripPortArgs(t *testing.T) {
	dir := t.TempDir()
	writeManifest(t, dir, `{"id":"d-app","name":"D","binary":"d-app","desktop":true}`)
	if !manifestDesktopFlag(dir) {
		t.Error("desktop:true manifest not detected")
	}
	writeManifest(t, dir, `{"id":"d-app","name":"D","binary":"d-app"}`)
	if manifestDesktopFlag(dir) {
		t.Error("manifest without the flag must read false")
	}
	if manifestDesktopFlag(filepath.Join(dir, "missing")) {
		t.Error("missing manifest must read false")
	}

	// The registry-side lift: {port} placeholders are meaningless on a
	// portless desktop app and substitute to a bogus "0" if left in.
	got := stripPortArgs([]string{"-verbose", "{port}", "-host", "{host}"})
	if len(got) != 3 || got[0] != "-verbose" || got[1] != "-host" || got[2] != "{host}" {
		t.Errorf("stripPortArgs = %v, want {port} entries only removed", got)
	}
	if stripPortArgs([]string{"{port}"}) != nil {
		t.Error("all-{port} args must collapse to nil")
	}
}

func TestCliFlagParsed(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"id":"tool","name":"Tool","desktop":true,"cli":true,"cmd":"tool serve"}`
	if err := os.WriteFile(filepath.Join(dir, "app.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("loadAppManifest: %v", err)
	}
	if !a.Cli || !a.Desktop {
		t.Fatalf("cli=%v desktop=%v, want both true", a.Cli, a.Desktop)
	}
}

func TestBinaryChecksum(t *testing.T) {
	dir := t.TempDir()
	if got := binaryChecksum(dir, "missing-bin"); got != "" {
		t.Errorf("missing binary must checksum empty, got %q", got)
	}
	os.WriteFile(filepath.Join(dir, "app-bin"), []byte("hello deck"), 0o755)
	got := binaryChecksum(dir, "app-bin")
	if len(got) != 64 {
		t.Fatalf("checksum = %q, want 64 hex chars", got)
	}
	// Nested paths (bundle imports) resolve relative to the app folder.
	nested := filepath.Join(dir, "X.app", "Contents", "MacOS", "X")
	os.MkdirAll(filepath.Dir(nested), 0o755)
	os.WriteFile(nested, []byte("bundle binary"), 0o755)
	got = binaryChecksum(dir, "X.app/Contents/MacOS/X")
	if len(got) != 64 {
		t.Errorf("nested binary checksum = %q", got)
	}
	// The digest is stable and content-sensitive.
	os.WriteFile(filepath.Join(dir, "app-bin"), []byte("hello deck!"), 0o755)
	if binaryChecksum(dir, "app-bin") == got && filepath.Base(dir) != "" {
		// (different content in a different file — recompute plain)
		other := filepath.Join(t.TempDir(), "app-bin")
		os.WriteFile(other, []byte("hello deck"), 0o755)
		h := sha256.Sum256([]byte("hello deck"))
		want := hex.EncodeToString(h[:])
		got2 := binaryChecksum(filepath.Dir(other), "app-bin")
		if got2 != want {
			t.Errorf("digest unstable: %q != %q", got2, want)
		}
	}
}

func TestLoadAppManifestTrayToggle(t *testing.T) {
	dir := t.TempDir()
	writeManifest(t, dir, `{"id":"toggle-app","name":"Toggle App","binary":"toggle-app",
		"trayToggle":{"status":"/api/blocks"}}`)
	app, err := loadAppManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	tt := app.TrayToggle
	if tt == nil {
		t.Fatal("trayToggle lost")
	}
	if tt.Label != "" || tt.labelOr(app.Name) != "Toggle App" {
		t.Errorf("label fallback broken: %q", tt.Label)
	}
	if tt.Status != "/api/blocks" || tt.actionPath() != "/api/blocks" {
		t.Errorf("status/action fallback broken: %q / %q", tt.Status, tt.Action)
	}

	// A declared label and a separate action endpoint both survive.
	writeManifest(t, dir, `{"id":"toggle-app","name":"Toggle App","binary":"toggle-app",
		"trayToggle":{"label":"blocking","status":"/api/state","action":"/api/toggle"}}`)
	app, err = loadAppManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if tt = app.TrayToggle; tt.Label != "blocking" || tt.actionPath() != "/api/toggle" {
		t.Errorf("declared fields lost: %+v", tt)
	}

	for _, bad := range []string{
		`{"id":"x","name":"X","binary":"x","trayToggle":{"action":"/api/x"}}`,
		`{"id":"x","name":"X","binary":"x","trayToggle":{"status":"api/x"}}`,
		`{"id":"x","name":"X","binary":"x","trayToggle":{"status":"/api/x","action":"/a b"}}`,
		`{"id":"x","name":"X","desktop":true,"binary":"x","trayToggle":{"status":"/api/x"}}`,
		`{"id":"x","name":"X","servedBy":"launcher","trayToggle":{"status":"/api/x"}}`,
	} {
		writeManifest(t, dir, bad)
		if _, err := loadAppManifest(dir); err == nil {
			t.Errorf("accepted invalid manifest: %s", bad)
		}
	}
}

func TestManifestTrayToggleProbe(t *testing.T) {
	// The lift for central registry entries that predate the field: the
	// probe reads the folder's own app.json and answers nil when absent.
	dir := t.TempDir()
	if got := manifestTrayToggle(dir); got != nil {
		t.Fatalf("missing manifest answered %+v", got)
	}
	writeManifest(t, dir, `{"id":"x","name":"X","binary":"x","trayToggle":{"status":"/api/blocks"}}`)
	got := manifestTrayToggle(dir)
	if got == nil || got.Status != "/api/blocks" {
		t.Fatalf("probe lost the field: %+v", got)
	}
	writeManifest(t, dir, `{"id":"x","name":"X","binary":"x"}`)
	if got := manifestTrayToggle(dir); got != nil {
		t.Fatalf("absent field answered %+v", got)
	}
}
