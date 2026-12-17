package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// exposeTestApp builds a fake bundle-style app in a temp container — the
// shape an mpv-style wrap installs (bundle at the folder root, manifest
// binary pointing into Contents/MacOS).
func exposeTestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "Fake.app", "Contents", "MacOS")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "run"), []byte{0xCF, 0xFA, 0xED, 0xFE}, 0o755); err != nil {
		t.Fatal(err)
	}
	return &App{ID: "fake", Name: "Fake", Dir: dir, Binary: "Fake.app/Contents/MacOS/run", Desktop: true}
}

// postExpose drives POST /api/expose against a server that knows app.
func postExpose(t *testing.T, s *Server, a *App, body string) *httptest.ResponseRecorder {
	t.Helper()
	s.mu.Lock()
	s.apps = []*App{a}
	s.mu.Unlock()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/expose", strings.NewReader(body))
	s.serveExpose(rec, req)
	return rec
}

// TestExposeDarwinLink drives POST /api/expose end to end against a fake
// expose dir: link, idempotent re-link, state, remove. Darwin only — the
// artifact is a symlink in /Applications (LAUNCHER_EXPOSE_DIR here).
func TestExposeDarwinLink(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the symlink backend is darwin-only")
	}
	s := testServerForInstall(t)
	expose := filepath.Join(t.TempDir(), "Applications")
	t.Setenv("LAUNCHER_EXPOSE_DIR", expose)
	a := exposeTestApp(t)

	exposeable, linked := s.exposeInfo(a)
	if !exposeable || linked {
		t.Fatalf("exposeable=%v linked=%v, want true false", exposeable, linked)
	}

	if rec := postExpose(t, s, a, `{"id":"fake"}`); rec.Code != http.StatusOK {
		t.Fatalf("expose status %d: %s", rec.Code, rec.Body.String())
	}
	link := filepath.Join(expose, "Fake.app")
	cur, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("symlink not created: %v", err)
	}
	if want := filepath.Join(a.Dir, "Fake.app"); filepath.Clean(cur) != want {
		t.Errorf("link = %q, want %q", cur, want)
	}
	if _, linked = s.exposeInfo(a); !linked {
		t.Error("exposeInfo = not linked after expose")
	}
	// Idempotent: linking again answers ok, still one symlink.
	if rec := postExpose(t, s, a, `{"id":"fake"}`); rec.Code != http.StatusOK {
		t.Errorf("re-link status %d: %s", rec.Code, rec.Body.String())
	}
	// Remove, then remove again — idempotent both ways.
	for _, body := range []string{`{"id":"fake","off":true}`, `{"id":"fake","off":true}`} {
		if rec := postExpose(t, s, a, body); rec.Code != http.StatusOK {
			t.Fatalf("%s status %d: %s", body, rec.Code, rec.Body.String())
		}
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Error("symlink survived expose off")
	}
	// Uninstall cleanup removes a link made before the folder goes away.
	if rec := postExpose(t, s, a, `{"id":"fake"}`); rec.Code != http.StatusOK {
		t.Fatalf("re-link status %d: %s", rec.Code, rec.Body.String())
	}
	s.exposeRemoveForApp(a)
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Error("exposeRemoveForApp left the link behind")
	}
}

// TestExposeDarwinGeneratesBundle: exposing a bare-binary app wraps the
// binary into its own .app first — the elevation flow's generator — and
// links that. The binary moves into the bundle (its one copy), the link
// points at the wrapper, and a second click is a no-op that never rebuilds
// what elevation or a previous expose left consistent.
func TestExposeDarwinGeneratesBundle(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the bundle generator is darwin-only")
	}
	dir := t.TempDir()
	s := &Server{cfg: Config{Root: dir, DataDir: t.TempDir(), LogDir: t.TempDir()}}
	expose := filepath.Join(t.TempDir(), "Applications")
	t.Setenv("LAUNCHER_EXPOSE_DIR", expose)
	bin := filepath.Join(dir, "sleeper")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := &App{ID: "sleeper", Name: "Sleeper", Dir: dir, Binary: "sleeper", Desktop: true}

	exposeable, exposed := s.exposeInfo(a)
	if !exposeable {
		t.Fatal("a bare-binary app must be exposeable (it can be wrapped)")
	}
	if exposed {
		t.Fatal("not exposed yet")
	}
	if rec := postExpose(t, s, a, `{"id":"sleeper"}`); rec.Code != http.StatusOK {
		t.Fatalf("expose status %d: %s", rec.Code, rec.Body.String())
	}

	// The wrapper exists, the binary moved in (its one copy), and the link
	// points at the wrapper.
	wrapper := filepath.Join(dir, "sleeper.app")
	if info, err := os.Stat(wrapper); err != nil || !info.IsDir() {
		t.Fatalf("wrapper bundle missing: %v", err)
	}
	if fileExists(bin) {
		t.Error("folder binary still present — the wrapper must hold the one copy")
	}
	if !fileExists(bundleBinaryPath(dir, "sleeper")) {
		t.Error("in-bundle binary missing")
	}
	link := filepath.Join(expose, "sleeper.app")
	if cur, err := os.Readlink(link); err != nil || !sameLink(cur, wrapper) {
		t.Errorf("link = %q err %v, want %q", cur, err, wrapper)
	}
	if exposeable, exposed = s.exposeInfo(a); !exposeable || !exposed {
		t.Errorf("exposeInfo = %v/%v, want true/true after generate+link", exposeable, exposed)
	}

	// A second expose click is a no-op on the bundle: the wrapper's stamp and
	// binary stay untouched (no re-sign, no move) — the no-override contract
	// with elevation, which shares this bundle.
	stamp1, _ := os.ReadFile(wrapper + ".stamp")
	if rec := postExpose(t, s, a, `{"id":"sleeper"}`); rec.Code != http.StatusOK {
		t.Fatalf("re-expose status %d: %s", rec.Code, rec.Body.String())
	}
	stamp2, _ := os.ReadFile(wrapper + ".stamp")
	if string(stamp1) != string(stamp2) {
		t.Error("re-expose re-signed the wrapper — expose must not override the shared bundle")
	}

	// Removing the link leaves the wrapper (a bundle is a feature, not
	// fallout): the app launches from the bundle contents afterwards.
	if rec := postExpose(t, s, a, `{"id":"sleeper","off":true}`); rec.Code != http.StatusOK {
		t.Fatalf("off status %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Error("link survived expose off")
	}
	if _, err := os.Stat(wrapper); err != nil {
		t.Error("wrapper bundle was removed with the link")
	}
}

// TestExposeDarwinLaunchGate: the start path launches through a bundle when
// the app owns one — the manifest-named vendor bundle always, the elevation
// wrapper when populated, and whatever an active /Applications link pins
// (the no-override rule). A bare-binary app and a stray .app folder the
// manifest does not use fall back to the ordinary binary start; a dangling
// link is skipped.
func TestExposeDarwinLaunchGate(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the launch gate is darwin-only")
	}
	s := testServerForInstall(t)
	expose := filepath.Join(t.TempDir(), "Applications")
	t.Setenv("LAUNCHER_EXPOSE_DIR", expose)
	if err := os.MkdirAll(expose, 0o755); err != nil {
		t.Fatal(err)
	}
	a := exposeTestApp(t)
	bundle := filepath.Join(a.Dir, "Fake.app")

	// The manifest's binary names the bundle: the gate serves it with no
	// link and no exposure — that is what fixes CLI-first players (mpv),
	// whose bare binary answers a direct exec with its usage text.
	if got := s.launchableBundle(a); !sameLink(got, bundle) {
		t.Errorf("vendor bundle: gate = %q, want %q", got, bundle)
	}

	// An active link pins its target over the resolution.
	if err := os.Symlink(bundle, filepath.Join(expose, "Fake.app")); err != nil {
		t.Fatal(err)
	}
	if got := s.launchableBundle(a); !sameLink(got, bundle) {
		t.Errorf("linked: gate = %q, want %q", got, bundle)
	}
	// A dangling link is skipped; the manifest-named bundle still serves.
	if err := os.Remove(filepath.Join(expose, "Fake.app")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(a.Dir, "gone.app"), filepath.Join(expose, "gone.app")); err != nil {
		t.Fatal(err)
	}
	if got := s.launchableBundle(a); !sameLink(got, bundle) {
		t.Errorf("dangling link: gate = %q, want %q", got, bundle)
	}
	if err := os.Remove(filepath.Join(expose, "gone.app")); err != nil {
		t.Fatal(err)
	}

	// A bare-binary app: no gate. A populated elevation wrapper IS the gate.
	bare := &App{ID: "sleeper", Name: "Sleeper", Dir: t.TempDir(), Binary: "sleeper", Desktop: true}
	if got := s.launchableBundle(bare); got != "" {
		t.Errorf("bare binary: gate = %q, want \"\"", got)
	}
	wrapperBin := filepath.Join(bare.Dir, "sleeper.app", "Contents", "MacOS")
	if err := os.MkdirAll(wrapperBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wrapperBin, "sleeper-bin"), []byte{1}, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := s.launchableBundle(bare); !sameLink(got, filepath.Join(bare.Dir, "sleeper.app")) {
		t.Errorf("wrapper: gate = %q, want the wrapper", got)
	}

	// A stray .app folder the manifest does not use must not hijack: a
	// bare-binary app whose folder carries an unrelated X.app stays on the
	// ordinary start.
	stray := &App{ID: "tool", Name: "Tool", Dir: t.TempDir(), Binary: "tool", Desktop: true}
	if err := os.MkdirAll(filepath.Join(stray.Dir, "Other.app", "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stray.Dir, "tool"), []byte{1}, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := s.launchableBundle(stray); got != "" {
		t.Errorf("stray .app folder: gate = %q, want \"\"", got)
	}

	// exposeOff still cleans dangling links up (cleanup is by where they
	// point, so the foreign gone.app goes).
	if note, err := s.exposeOff(a); err != nil {
		t.Errorf("exposeOff: %v", err)
	} else if note == "" {
		t.Error("exposeOff note empty")
	}
	if _, err := os.Lstat(filepath.Join(expose, "gone.app")); !os.IsNotExist(err) {
		t.Error("dangling link survived exposeOff")
	}
}

// TestExposeDarwinRefusals: the link never clobbers anything that is not
// ours — a real folder or a foreign symlink at the target path are refused,
// not replaced.
func TestExposeDarwinRefusals(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the symlink backend is darwin-only")
	}
	s := testServerForInstall(t)
	expose := filepath.Join(t.TempDir(), "Applications")
	t.Setenv("LAUNCHER_EXPOSE_DIR", expose)
	a := exposeTestApp(t)

	// A real install with the same name is never touched.
	real := filepath.Join(expose, "Fake.app")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if rec := postExpose(t, s, a, `{"id":"fake"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("real-dir clobber: status %d, want 400", rec.Code)
	}
	if info, err := os.Lstat(real); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Error("the pre-existing real folder was modified")
	}
	if err := os.RemoveAll(real); err != nil {
		t.Fatal(err)
	}

	// A foreign symlink at the target path is refused too.
	if err := os.Symlink(t.TempDir(), real); err != nil {
		t.Fatal(err)
	}
	if rec := postExpose(t, s, a, `{"id":"fake"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("foreign-symlink clobber: status %d, want 400", rec.Code)
	}
	cur, err := os.Readlink(real)
	if err != nil || filepath.Clean(cur) == filepath.Join(a.Dir, "Fake.app") {
		t.Error("the foreign symlink was replaced")
	}
	// …and exposeOff never touches it: cleanup is by where a link POINTS,
	// so a foreign link is invisible to it (a no-op "was not linked"), and
	// the file stays exactly where it was.
	if rec := postExpose(t, s, a, `{"id":"fake","off":true}`); rec.Code != http.StatusOK {
		t.Errorf("unlink with only a foreign link present: status %d, want 200 no-op", rec.Code)
	}
	if _, err := os.Lstat(real); err != nil {
		t.Error("the foreign symlink was removed")
	}
}

// TestExposeContentBuilders: the per-OS artifact content the backends render,
// pure functions so every OS's shape is checked everywhere.
func TestExposeContentBuilders(t *testing.T) {
	body := desktopEntryBody("My App", "does things", desktopExecQuote("/opt/Apps/my-app/bin/my-app"), "/opt/Apps/my-app", "/opt/Apps/my-app/icon.png")
	for _, want := range []string{
		"[Desktop Entry]", "Type=Application", "Name=My App", "Comment=does things",
		`Exec="/opt/Apps/my-app/bin/my-app"`, "Path=/opt/Apps/my-app",
		"Icon=/opt/Apps/my-app/icon.png", "Terminal=false",
	} {
		if !strings.Contains(body, want) {
			t.Errorf(".desktop missing %q:\n%s", want, body)
		}
	}
	if got := desktopExecQuote(`/a "quoted" $path`); got != `"/a \"quoted\" \$path"` {
		t.Errorf("desktopExecQuote = %q", got)
	}
	script := shortcutScript(`/menu/My App.lnk`, `/apps/tool.exe`, `/apps`, "")
	for _, want := range []string{`CreateShortcut('/menu/My App.lnk')`, `$s.TargetPath = '/apps/tool.exe'`, // IconLocation is one single-quoted "path,index" string
		`$s.IconLocation = '/apps/tool.exe,0'`, `$s.Save()`} {
		if !strings.Contains(script, want) {
			t.Errorf("shortcut script missing %q:\n%s", want, script)
		}
	}
	// A converted .ico wins over the exe's embedded icon when given.
	withIcon := shortcutScript(`/m/a.lnk`, `/apps/tool.exe`, `/apps`, `/data/appdata/a/icon.ico`)
	if !strings.Contains(withIcon, `$s.IconLocation = '/data/appdata/a/icon.ico,0'`) {
		t.Errorf("ico icon location missing:\n%s", withIcon)
	}
	ico := icoScript(`/apps/icon.png`, `/data/appdata/a/icon.ico`)
	for _, want := range []string{`FromFile('/apps/icon.png')`, `[System.IO.File]::Create('/data/appdata/a/icon.ico')`, `$icon.Save($stream)`} {
		if !strings.Contains(ico, want) {
			t.Errorf("ico script missing %q:\n%s", want, ico)
		}
	}
}
