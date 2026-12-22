//go:build darwin

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTccShimScript(t *testing.T) {
	shim := tccShimScript("/data/app/launch.env", "/apps/sentinel", "/apps/sentinel/sentinel.app/Contents/MacOS/sentinel-bin", "/data/logs/sentinel.log")
	if !strings.HasPrefix(shim, "#!/bin/sh\n") {
		t.Errorf("shim lacks shebang: %q", shim)
	}
	if !strings.Contains(shim, `. "/data/app/launch.env"`) {
		t.Errorf("shim does not source the env file: %s", shim)
	}
	// The shim must cd to the app dir: Launch Services launches bundles with
	// cwd at /, and apps read their assets relative to it (the inherited
	// launch path sets cmd.Dir to the same directory).
	if !strings.Contains(shim, "cd \"/apps/sentinel\" || exit 1") {
		t.Errorf("shim does not cd to the app dir: %s", shim)
	}
	if !strings.Contains(shim, `exec "/apps/sentinel/sentinel.app/Contents/MacOS/sentinel-bin" "$@" >> "/data/logs/sentinel.log" 2>&1`) {
		t.Errorf("shim does not exec onto the in-bundle binary with the log redirect: %s", shim)
	}
	// Paths with single quotes survive: sh quote-escaping round-trips.
	weird := shEnvFile([]string{"APPDECK_TOKEN=abc'def"})
	if !strings.Contains(weird, `'abc'\''def'`) {
		t.Errorf("env file quote escaping broken: %s", weird)
	}
	// No dir (never expected) must not emit a cd into "".
	if strings.Contains(tccShimScript("/e", "", "/bin", "/l"), "cd ") {
		t.Error("empty dir must not produce a cd line")
	}
}

func TestTccInfoPlist(t *testing.T) {
	plist := tccInfoPlist("sentinel", "Sentinel & Friends <beta>", true, "7.1", "AppIcon")
	for _, want := range []string{
		"<key>CFBundleIdentifier</key><string>com.appdeck.sentinel</string>",
		"<key>CFBundleExecutable</key><string>sentinel</string>",
		"<key>CFBundleName</key><string>Sentinel &amp; Friends &lt;beta&gt;</string>",
		"<key>CFBundleIconFile</key><string>AppIcon</string>",
		"<key>LSUIElement</key><false/>", // GUI desktop app → Dock presence
	} {
		if !strings.Contains(plist, want) {
			t.Errorf("plist missing %q:\n%s", want, plist)
		}
	}
	faceless := tccInfoPlist("webby", "Webby", false, "", "AppDeck")
	if !strings.Contains(faceless, "<key>LSUIElement</key><true/>") {
		t.Error("faceless web app must hide from the Dock")
	}
}

func TestTccBundleIconUsesAppPng(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: 240, G: 30, B: 50, A: 255})
		}
	}
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "icon.png"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	name, icon := tccBundleIcon(&App{ID: "sentinel", Dir: dir})
	if name != "AppIcon" {
		t.Fatalf("icon name = %q, want AppIcon", name)
	}
	if len(icon) < 8 || string(icon[:4]) != "icns" {
		t.Fatalf("app icon is not ICNS data: %d bytes", len(icon))
	}
}

func TestEnsureTccBundleRegeneratesOnChange(t *testing.T) {
	dir := t.TempDir()
	s := &Server{cfg: Config{Root: dir, DataDir: t.TempDir(), LogDir: t.TempDir()}}
	bin := filepath.Join(dir, "sentinel")
	content := []byte("#!/bin/sh\nexit 0\n")
	if err := os.WriteFile(bin, content, 0o755); err != nil {
		t.Fatal(err)
	}
	a := &App{ID: "sentinel", Name: "Sentinel", Dir: dir, Binary: "sentinel", Version: "1"}
	envFile := filepath.Join(dir, "launch.env")
	_ = os.WriteFile(envFile, []byte("export X=1\n"), 0o644)

	bundle, execPath, err := s.ensureTccBundle(a, envFile, bin)
	if err != nil {
		t.Fatalf("ensureTccBundle: %v", err)
	}
	if !strings.HasSuffix(bundle, "sentinel.app") {
		t.Fatalf("bundle path = %q", bundle)
	}
	// The exec'd image must live INSIDE the bundle: TCC attributes a process
	// to its bundle only while the executing image stays inside it, so grants
	// on the bundle match nothing else (the raw binary used to be exec'd by
	// path and bundle grants silently did nothing).
	inBundle := filepath.Join(bundle, "Contents", "MacOS", "sentinel-bin")
	if execPath != inBundle {
		t.Fatalf("exec path = %q, want the in-bundle binary %q", execPath, inBundle)
	}
	st, err := os.Stat(inBundle)
	if err != nil {
		t.Fatalf("in-bundle binary missing: %v", err)
	}
	if st.Mode().Perm()&0o111 == 0 {
		t.Error("in-bundle binary is not executable")
	}
	// The binary MOVES: its one copy lives inside the bundle — a folder
	// duplicate would double the weight and invite the copies to drift.
	if fileExists(bin) {
		t.Error("folder binary still present — the bundle copy duplicates it")
	}
	moved, err := os.ReadFile(inBundle)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(content, moved) {
		t.Error("in-bundle binary differs from what the folder binary carried")
	}
	shim, _ := os.ReadFile(filepath.Join(bundle, "Contents", "MacOS", "sentinel"))
	if !strings.Contains(string(shim), inBundle) {
		t.Errorf("shim does not exec the in-bundle binary:\n%s", shim)
	}
	if _, err := os.Stat(filepath.Join(bundle, "Contents", "Info.plist")); err != nil {
		t.Errorf("plist missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(bundle, "Contents", "Resources", "AppDeck.icns")); err != nil {
		t.Errorf("fallback bundle icon missing: %v", err)
	}
	stamp1, _ := os.ReadFile(bundle + ".stamp")

	// Steady state: the folder binary is gone, so resolution serves the
	// in-bundle one — an app switched back to inherited runs it from the
	// bundle contents.
	resolved, err := s.resolveAppBinary(a)
	if err != nil {
		t.Fatalf("resolveAppBinary after the move: %v", err)
	}
	if resolved != inBundle {
		t.Errorf("resolved %q, want the in-bundle binary %q", resolved, inBundle)
	}

	// Same inputs → no rewrite (the stamp matches).
	if _, execPath2, err := s.ensureTccBundle(a, envFile, inBundle); err != nil {
		t.Fatalf("second ensureTccBundle: %v", err)
	} else if execPath2 != inBundle {
		t.Errorf("second exec path = %q, want %q", execPath2, inBundle)
	}
	stamp2, _ := os.ReadFile(bundle + ".stamp")
	if string(stamp1) != string(stamp2) {
		t.Error("unchanged inputs must not re-sign (stamp drifted)")
	}

	// A rebuilt binary lands in the folder (beside app.json) → the stamp
	// drifts, the fresh binary moves in, and the bundle is re-signed.
	rebuilt := []byte("#!/bin/sh\nexit 0\n# now bigger\n")
	if err := os.WriteFile(bin, rebuilt, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ensureTccBundle(a, envFile, bin); err != nil {
		t.Fatalf("third ensureTccBundle: %v", err)
	}
	stamp3, _ := os.ReadFile(bundle + ".stamp")
	if string(stamp1) == string(stamp3) {
		t.Error("changed binary must re-sign")
	}
	if fileExists(bin) {
		t.Error("rebuilt folder binary was not moved into the bundle")
	}
	moved, err = os.ReadFile(inBundle)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rebuilt, moved) {
		t.Error("rebuilt binary did not replace the in-bundle one")
	}

	// And the result actually verifies as a signed bundle.
	out, err := exec.Command("/usr/bin/codesign", "--verify", bundle).CombinedOutput()
	if err != nil {
		t.Errorf("codesign --verify: %v: %s", err, out)
	}
}

// Un-elevating restores the pre-elevated layout: the binary moves back
// beside app.json and the wrapper bundle — a shell without its binary — is
// removed with its stamp.
func TestRestoreBundleBinary(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir(), LogDir: t.TempDir()}}
	dir := t.TempDir()
	bin := filepath.Join(dir, "sentinel")
	content := []byte("#!/bin/sh\nexit 0\n")
	if err := os.WriteFile(bin, content, 0o755); err != nil {
		t.Fatal(err)
	}
	a := &App{ID: "sentinel", Name: "Sentinel", Dir: dir, Binary: "sentinel", Version: "1"}
	envFile := filepath.Join(dir, "launch.env")
	_ = os.WriteFile(envFile, []byte("export X=1\n"), 0o644)
	if _, _, err := s.ensureTccBundle(a, envFile, bin); err != nil {
		t.Fatalf("ensureTccBundle: %v", err)
	}
	if fileExists(bin) {
		t.Fatal("setup: the binary did not move into the bundle")
	}

	restoreBundleBinary(a)

	got, err := os.ReadFile(bin)
	if err != nil {
		t.Fatalf("binary not restored beside app.json: %v", err)
	}
	if !bytes.Equal(content, got) {
		t.Error("restored binary differs from the one the bundle held")
	}
	if st, err := os.Stat(bin); err != nil || st.Mode().Perm()&0o111 == 0 {
		t.Error("restored binary is not executable")
	}
	if _, err := os.Stat(filepath.Join(dir, "sentinel.app")); !os.IsNotExist(err) {
		t.Error("wrapper bundle survived the restore")
	}
	if _, err := os.Stat(filepath.Join(dir, "sentinel.app.stamp")); !os.IsNotExist(err) {
		t.Error("bundle stamp survived the restore")
	}

	// No bundle → a no-op, not an error.
	restoreBundleBinary(a)
}

// Each privacy class deep-links to its own Privacy & Security pane; an
// unknown class lands on Full Disk Access, the default.
func TestPrivacyPaneLink(t *testing.T) {
	cases := map[string]string{
		"":              "Privacy_AllFiles",
		"accessibility": "Privacy_Accessibility",
		"screen":        "Privacy_ScreenCapture",
		"input":         "Privacy_ListenEvent",
		"appManagement": "Privacy_AppBundles",
		"holograms":     "Privacy_AllFiles", // unknown → the default pane
	}
	for privacy, want := range cases {
		if got := privacyPaneLink(privacy); !strings.HasSuffix(got, want) {
			t.Errorf("privacyPaneLink(%q) = %q, want it to end in %s", privacy, got, want)
		}
	}
	// The display name tracks the class for the notes and guidance.
	if got := privacyName("appManagement"); got != "App Management" {
		t.Errorf("privacyName(appManagement) = %q", got)
	}
	if got := privacyName("nonsense"); got != "Full Disk Access" {
		t.Errorf("privacyName(nonsense) = %q, want the default", got)
	}
}

func TestParseFirstPID(t *testing.T) {
	if got := parseFirstPID("  4242 /apps/x/y\n  9999 /other\n"); got != 4242 {
		t.Errorf("parseFirstPID = %d, want 4242", got)
	}
	if got := parseFirstPID("no pids here"); got != 0 {
		t.Errorf("parseFirstPID(garbage) = %d, want 0", got)
	}
}

// TestMain pins every wrapper the suite builds to ad-hoc signing. Without
// it ensureTccBundle resolves the per-app identity through the login
// keychain: a fixture named after a real installed app ("Sleeper",
// "Sentinel") made codesign prompt for that app's private key, and any
// other name silently imported a new self-signed certificate.
func TestMain(m *testing.M) {
	signingIdentityFor = func(*App) string { return "-" }
	os.Exit(m.Run())
}

func TestWrapperIdentityName(t *testing.T) {
	cases := map[string]string{
		"Descale":                "AppDeck App Wrapper: Descale",
		`We"ird \ th/ing`:        "AppDeck App Wrapper: Weird thing",
		"  spaced   out  ":       "AppDeck App Wrapper: spaced out",
		"":                       "AppDeck App Wrapper", // no name AND no id
		strings.Repeat("x", 100): "AppDeck App Wrapper: " + strings.Repeat("x", 40),
	}
	for in, want := range cases {
		if got := wrapperIdentityName(&App{Name: in}); got != want {
			t.Errorf("wrapperIdentityName(%q) = %q, want %q", in, got, want)
		}
	}
	// No name → the id labels the identity.
	if got := wrapperIdentityName(&App{ID: "sentinel"}); got != "AppDeck App Wrapper: sentinel" {
		t.Errorf("id fallback = %q", got)
	}
	// The full name stays inside the 64-character commonName budget.
	if n := wrapperIdentityName(&App{Name: strings.Repeat("y", 100)}); len(n) > 64 {
		t.Errorf("identity name %q exceeds the CN budget (%d chars)", n, len(n))
	}
}
