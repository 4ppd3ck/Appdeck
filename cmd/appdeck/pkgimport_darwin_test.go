//go:build darwin

// Real end-to-end coverage for the dmg import on macOS: a synthetic .app
// bundle (an actual Apple-signed system binary, ad-hoc sealed as a bundle),
// packed into a .dmg with hdiutil, run through dmgStage — the exact shape
// the pdfcraft/wordcraft imports broke. Non-darwin tests cover the shared
// wrapping logic; this file only asserts what macOS itself decides.
package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// makeSignedTestBundle builds <dir>/Dummy.app — Contents/MacOS/Dummy is a
// copy of /bin/echo (a genuinely signed Mach-O) — and ad-hoc seals the
// bundle the way a developer build is. Skips the test when codesign is
// unavailable (a stripped macOS install).
func makeSignedTestBundle(t *testing.T, dir string) string {
	t.Helper()
	app := filepath.Join(dir, "Dummy.app")
	binDir := filepath.Join(app, "Contents", "MacOS")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	echo, err := os.ReadFile("/bin/echo")
	if err != nil {
		t.Skipf("no /bin/echo to build a real bundle from: %v", err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "Dummy"), echo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"),
		[]byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
	<key>CFBundleExecutable</key><string>Dummy</string>
	<key>CFBundleIdentifier</key><string>com.example.dummy</string>
</dict></plist>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/usr/bin/codesign", "--force", "--sign", "-", app).CombinedOutput(); err != nil {
		t.Skipf("codesign unavailable: %v (%s)", err, out)
	}
	return app
}

// makeTestDmg packs bundleDir's parent (holding the .app) into a .dmg.
func makeTestDmg(t *testing.T, bundleParent string) []byte {
	t.Helper()
	dmg := filepath.Join(t.TempDir(), "test.dmg")
	if out, err := exec.Command("hdiutil", "create", "-ov", "-volname", "TestBundle",
		"-srcfolder", bundleParent, "-format", "UDZO", dmg).CombinedOutput(); err != nil {
		t.Fatalf("hdiutil create: %v (%s)", err, out)
	}
	data, err := os.ReadFile(dmg)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDmgImportPreservesSignedBundle(t *testing.T) {
	app := makeSignedTestBundle(t, t.TempDir())
	dmg := makeTestDmg(t, filepath.Dir(app))

	s := testServerForInstall(t)
	job := &jobLog{}
	appOut, _, finalize, err := s.dmgStage(dmg, map[string]string{}, job)
	if err != nil {
		t.Fatalf("dmgStage: %v", err)
	}
	if finalize != nil {
		if err := finalize(); err != nil {
			t.Fatalf("finalize: %v", err)
		}
	}

	// The bundle lands whole, the manifest points inside it, and the
	// developer's seal survives the copy — the pdfcraft bug, asserted fixed.
	dir := filepath.Join(s.cfg.ProjectRoot, "Apps", "dummy")
	for _, p := range []string{
		"Dummy.app/Contents/MacOS/Dummy",
		"Dummy.app/Contents/Info.plist",
		manifestFileName,
	} {
		if !fileExists(filepath.Join(dir, filepath.FromSlash(p))) {
			t.Errorf("%s not extracted", p)
		}
	}
	if appOut.Binary != "Dummy.app/Contents/MacOS/Dummy" {
		t.Errorf("binary = %q, want the in-bundle path", appOut.Binary)
	}
	loaded, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("generated manifest invalid: %v", err)
	}
	if !loaded.Desktop {
		t.Error("dmg wrap must be a desktop app")
	}
	if loaded.Signature != "vendor" {
		t.Errorf("signature = %q, want vendor (the bundle was copied verbatim)", loaded.Signature)
	}
	// And the imported binary actually launches — the old flow died with
	// SIGKILL here.
	if err := verifyCodeSignature(filepath.Join(dir, "Dummy.app"), nil); err != nil {
		t.Errorf("imported bundle does not verify: %v", err)
	}
	jobLines := func() string { l, _, _, _ := job.snapshot(); return strings.Join(l, "\n") }
	if !strings.Contains(jobLines(), "app.json was missing — generated one") {
		t.Errorf("import log never explains the generated manifest:\n%s", jobLines())
	}
}

// TestImportSignatureStateRepairsLiftedBinary: the binary alone, lifted out
// of its sealed bundle, fails verification — the re-sign fallback brings it
// back to life ("adhoc"). This is precisely what importing pdfcraft's dmg
// used to produce, minus the repair.
func TestImportSignatureStateRepairsLiftedBinary(t *testing.T) {
	app := makeSignedTestBundle(t, t.TempDir())
	lifted := filepath.Join(t.TempDir(), "Dummy")
	data, err := os.ReadFile(filepath.Join(app, "Contents", "MacOS", "Dummy"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lifted, data, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := verifyCodeSignature(lifted, nil); err == nil {
		t.Skip("this macOS validates the lifted binary standalone — nothing to repair")
	}
	job := &jobLog{}
	if got := importSignatureState(lifted, false, job); got != "adhoc" {
		l, _, _, _ := job.snapshot()
		t.Fatalf("state = %q, want adhoc (log:\n%s)", got, strings.Join(l, "\n"))
	}
	if err := verifyCodeSignature(lifted, nil); err != nil {
		t.Errorf("re-signed binary still fails verification: %v", err)
	}
}
