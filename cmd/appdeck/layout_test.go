package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// pruneLegacyBinDir retires the pre-standardization <data>/bin cache: files
// go away, stray nested folders (bin/Apps from an old import bug) go away,
// and the empty folder itself is removed. A missing bin/ is a no-op.
func TestPruneLegacyBinDir(t *testing.T) {
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(filepath.Join(binDir, "Apps", "apps", "sentinel"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"sentinel", "monitor", "Apps/apps/sentinel/sentinel"} {
		full := filepath.Join(binDir, f)
		if err := os.WriteFile(full, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	pruneLegacyBinDir(binDir, nil)

	if _, err := os.Stat(binDir); !os.IsNotExist(err) {
		t.Fatalf("bin/ should be fully removed, stat err = %v", err)
	}
}

func TestPruneLegacyBinDirMissing(t *testing.T) {
	pruneLegacyBinDir(filepath.Join(t.TempDir(), "bin"), nil) // must not panic
}

// resolveBinary finds the configured binary under its plain name — the
// app-folder layout shared by imports and embedded builds.
func TestResolveBinaryAppFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "Apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Apps", "x", "myapp"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := resolveBinary(dir, "Apps/x/myapp")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "Apps", "x", "myapp"); got != want {
		t.Fatalf("resolved %q, want %q", got, want)
	}
}

// A legacy platform-suffixed binary (<name>-<os>-<arch>) resolves to — and
// is renamed onto — the plain name: an app folder carries exactly one binary.
func TestResolveBinaryMigratesPlatformSuffix(t *testing.T) {
	dir := t.TempDir()
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	name := "myapp-" + runtime.GOOS + "-" + runtime.GOARCH + suffix
	if err := os.MkdirAll(filepath.Join(dir, "Apps", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Apps", "x", name), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := resolveBinary(dir, "Apps/x/myapp")
	if err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(dir, "Apps", "x", "myapp")
	if runtime.GOOS == "windows" {
		plain += ".exe"
	}
	if got != plain {
		t.Fatalf("resolved %q, want the plain name %q", got, plain)
	}
	if !fileExists(plain) {
		t.Error("plain-name binary missing — the suffixed binary was not renamed onto it")
	}
	if fileExists(filepath.Join(dir, "Apps", "x", name)) {
		t.Error("platform-suffixed binary still on disk after the migration")
	}
}
