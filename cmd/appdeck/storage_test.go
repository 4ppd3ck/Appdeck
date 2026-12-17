package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func preserveStoragePointer(t *testing.T) {
	t.Helper()
	path := storagePointerPath()
	if path == "" {
		t.Fatal("cannot determine home directory for storage pointer")
	}
	data, err := os.ReadFile(path)
	present := err == nil
	t.Cleanup(func() {
		if present {
			_ = os.MkdirAll(filepath.Dir(path), 0o755)
			_ = os.WriteFile(path, data, 0o644)
			return
		}
		_ = os.Remove(path)
	})
	if present {
		t.Skip("real storage pointer already configured; skipping to avoid clobbering user state")
	}
}

func TestStoragePointerRoundTrip(t *testing.T) {
	preserveStoragePointer(t)

	dir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir data: %v", err)
	}
	if err := writeStoragePointer(dir); err != nil {
		t.Fatalf("write pointer: %v", err)
	}
	got, problem := readStoragePointer()
	if problem != "" {
		t.Fatalf("read pointer returned problem: %q", problem)
	}
	if got != dir {
		t.Fatalf("read pointer = %q, want %q", got, dir)
	}
}

func TestStoragePointerEmptyClears(t *testing.T) {
	preserveStoragePointer(t)

	path := storagePointerPath()
	if err := os.WriteFile(path, []byte("/tmp/appdeck-test"), 0o644); err != nil {
		t.Fatalf("seed pointer: %v", err)
	}
	if err := writeStoragePointer(""); err != nil {
		t.Fatalf("clear pointer: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("pointer still exists after clearing: %v", err)
	}
}

func TestReadStoragePointerFallbackWhenTargetMissing(t *testing.T) {
	preserveStoragePointer(t)

	missing := filepath.Join(t.TempDir(), "missing-storage")
	if err := os.WriteFile(storagePointerPath(), []byte(missing), 0o644); err != nil {
		t.Fatalf("write pointer: %v", err)
	}
	got, problem := readStoragePointer()
	if got != missing {
		t.Fatalf("read pointer = %q, want %q", got, missing)
	}
	if problem == "" {
		t.Fatal("expected missing target warning")
	}
}

func TestMoveDataDirCopiesTreePreservesExecBit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permission bits do not exist on Windows — every file reports 0666")
	}
	preserveStoragePointer(t)

	src := filepath.Join(t.TempDir(), "src")
	dst := filepath.Join(t.TempDir(), "dst")
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0o755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	binPath := filepath.Join(src, "nested", "app.sh")
	if err := os.WriteFile(binPath, []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatalf("write script: %v", err)
	}
	if err := moveDataDir(src, dst); err != nil {
		t.Fatalf("move data dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "nested", "app.sh")); err != nil {
		t.Fatalf("copied file missing: %v", err)
	}
	info, err := os.Stat(filepath.Join(dst, "nested", "app.sh"))
	if err != nil {
		t.Fatalf("stat copied file: %v", err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("copied file mode = %o, want 0755", info.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(dst, "nested")); err != nil {
		t.Fatal("nested dir missing after move")
	}
}

func TestMoveDataDirRejectsNonWritableDst(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a chmod-0555 directory stays writable on Windows — the rejection is POSIX-only")
	}
	preserveStoragePointer(t)

	src := filepath.Join(t.TempDir(), "src")
	dst := filepath.Join(t.TempDir(), "dst")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatalf("mkdir dst: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "file.txt"), []byte("data"), 0o644); err != nil {
		t.Fatalf("write source file: %v", err)
	}
	if err := os.Chmod(dst, 0o555); err != nil {
		t.Fatalf("chmod dst: %v", err)
	}
	defer os.Chmod(dst, 0o755)
	if err := moveDataDir(src, dst); err == nil {
		t.Fatal("moveDataDir accepted a non-writable destination")
	}
}
