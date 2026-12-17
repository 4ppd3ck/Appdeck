package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func testStorageServer(t *testing.T) (*Server, *App, string) {
	t.Helper()
	data := t.TempDir()
	loc := t.TempDir()
	s := &Server{cfg: Config{ProjectRoot: t.TempDir(), DataDir: data, StateFile: filepath.Join(data, "state.json")}}
	appDir := filepath.Join(data, "Apps", "demo")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "app.json"), []byte(`{"id":"demo"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &App{ID: "demo", Name: "Demo", Dir: appDir}
	st := loadAppStorage(s.appStorageFile())
	st.Locations["ext"] = loc
	if err := saveAppStorage(s.appStorageFile(), st); err != nil {
		t.Fatal(err)
	}
	return s, a, loc
}

func TestMoveAppStorageDataMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the move is a copy (no symlink) on Windows — link/dangling assertions are POSIX-only")
	}
	s, a, loc := testStorageServer(t)
	home := s.appDataHome(a)
	if err := os.WriteFile(filepath.Join(home, "cache.db"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	note, err := s.moveAppStorage(a, "data", "ext")
	if err != nil {
		t.Fatalf("move: %v (%s)", err, note)
	}
	if _, isLink := dirLinkTarget(home); !isLink {
		t.Fatal("the data home should be a link after the move")
	}
	if !fileExists(filepath.Join(loc, "data", "demo", "cache.db")) {
		t.Fatal("the content should live on the location")
	}
	if got := s.appPlacement(a); got != "data:ext" {
		t.Fatalf("placement = %q, want data:ext", got)
	}
	// APPDECK_DATA rides through the link to the same canonical path.
	if home != filepath.Join(s.cfg.DataDir, "appdata", "demo", "appdata") {
		t.Fatalf("appDataHome = %q", home)
	}

	// Unplug: the target disappears, the link dangles, the start guard says why.
	away := filepath.Join(t.TempDir(), "unplugged")
	if err := os.Rename(filepath.Join(loc, "data"), away); err != nil {
		t.Fatal(err)
	}
	if !danglingLink(home) {
		t.Fatal("the link should dangle")
	}
	if msg := s.appStorageProblem(a); msg == "" || !strings.Contains(msg, "not connected") {
		t.Fatalf("appStorageProblem = %q, want the not-connected wording", msg)
	}

	// Replug and reset: content returns to a real local dir.
	if err := os.Rename(away, filepath.Join(loc, "data")); err != nil {
		t.Fatal(err)
	}
	if note, err = s.moveAppStorage(a, "local", ""); err != nil {
		t.Fatalf("reset: %v (%s)", err, note)
	}
	if _, isLink := dirLinkTarget(home); isLink {
		t.Fatal("the data home should be a real dir after reset")
	}
	if !fileExists(filepath.Join(home, "cache.db")) {
		t.Fatal("the content should be back locally")
	}
	if got := s.appPlacement(a); got != "local" {
		t.Fatalf("placement after reset = %q", got)
	}
}

func TestMoveAppStorageAppMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the move is a copy (no symlink) on Windows — link/dangling assertions are POSIX-only")
	}
	s, a, loc := testStorageServer(t)
	note, err := s.moveAppStorage(a, "app", "ext")
	if err != nil {
		t.Fatalf("move: %v (%s)", err, note)
	}
	if _, isLink := dirLinkTarget(a.Dir); !isLink {
		t.Fatal("the app folder should be a link")
	}
	if !fileExists(filepath.Join(loc, "apps", "demo", "app.json")) {
		t.Fatal("the app folder should live on the location")
	}
	// The kept previous copy must live outside the Apps container — a copy
	// beside the apps would surface as a duplicate id at the next scan.
	entries, err := os.ReadDir(filepath.Join(s.cfg.DataDir, "Apps"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), "appdeck-keep") {
			t.Fatalf("a keep copy leaked into the Apps container: %s", e.Name())
		}
	}
	if n := len(s.savedCopiesList(a)); n != 1 {
		t.Fatalf("saved copies = %d, want 1", n)
	}
	n, err := s.cleanupSavedCopies(a)
	if err != nil || n != 1 {
		t.Fatalf("cleanup = %d, %v", n, err)
	}
	if n := len(s.savedCopiesList(a)); n != 0 {
		t.Fatalf("saved copies after cleanup = %d", n)
	}
}

func TestMoveAppStorageRelocateBetweenLocations(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the move is a copy (no symlink) on Windows — link/dangling assertions are POSIX-only")
	}
	s, a, loc := testStorageServer(t)
	_ = loc // the first move stays on "ext"; the test relocates to "other"
	other := t.TempDir()
	s.mu.Lock()
	st := loadAppStorage(s.appStorageFile())
	st.Locations["other"] = other
	if err := saveAppStorage(s.appStorageFile(), st); err != nil {
		t.Fatal(err)
	}
	s.mu.Unlock()

	if _, err := s.moveAppStorage(a, "app", "ext"); err != nil {
		t.Fatalf("first move: %v", err)
	}
	keepsAfterMove := len(s.savedCopiesList(a))
	if keepsAfterMove != 1 {
		t.Fatalf("saved copies after the first move = %d, want 1", keepsAfterMove)
	}
	if _, err := s.moveAppStorage(a, "app", "other"); err != nil {
		t.Fatalf("relocation: %v", err)
	}
	target, isLink := dirLinkTarget(a.Dir)
	if !isLink || !strings.HasPrefix(target, other) {
		t.Fatalf("after relocation the folder should link into the second location, got %q", target)
	}
	if !fileExists(filepath.Join(other, "apps", "demo", "app.json")) {
		t.Fatal("the content should live on the second location")
	}
	// Relocating a link keeps nothing new: the count stays at the one keep
	// the first move made.
	if n := len(s.savedCopiesList(a)); n != keepsAfterMove {
		t.Fatalf("saved copies after relocation = %d, want %d", n, keepsAfterMove)
	}
}

func TestCopyTreeVerify(t *testing.T) {
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.bin"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "nested", "b.bin"), []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "out")
	if err := copyTreeVerify(src, dst); err != nil {
		t.Fatalf("copyTreeVerify: %v", err)
	}
	for _, p := range []string{"a.bin", filepath.Join("nested", "b.bin")} {
		if !fileExists(filepath.Join(dst, p)) {
			t.Errorf("%s missing in the copy", p)
		}
	}
}
