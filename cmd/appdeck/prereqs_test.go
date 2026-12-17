package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolveToolPathSubfolders(t *testing.T) {
	dir := t.TempDir()
	// sbin subfolder (Homebrew keeps nginx there)
	sb := filepath.Join(dir, "sbin")
	if err := os.MkdirAll(sb, 0o755); err != nil {
		t.Fatal(err)
	}
	nginx := "nginx"
	if runtime.GOOS == "windows" {
		nginx = "nginx.exe" // toolBinaryNames demands the executable suffix
	}
	if err := os.WriteFile(filepath.Join(sb, nginx), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolveToolPath("nginx", dir); got != filepath.Join(sb, nginx) {
		t.Errorf("sbin resolution = %q", got)
	}
	// cmd subfolder (Git for Windows keeps git.exe there)
	cm := filepath.Join(dir, "cmd")
	if err := os.MkdirAll(cm, 0o755); err != nil {
		t.Fatal(err)
	}
	git := "git"
	if runtime.GOOS == "windows" {
		git = "git.exe"
	}
	if err := os.WriteFile(filepath.Join(cm, git), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolveToolPath("git", dir); got != filepath.Join(cm, git) {
		t.Errorf("cmd resolution = %q", got)
	}
	// A non-executable candidate found while walking a folder must not
	// resolve (a directly-named file would be trusted — that is a
	// registration — but a dir walk demands the exec bit). Unix-only:
	// Windows has no exec bit, so a regular file with the tool's name is
	// the tool there.
	if runtime.GOOS != "windows" {
		nodir := filepath.Join(dir, "nosbin", "sbin")
		if err := os.MkdirAll(nodir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(nodir, nginx), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := resolveToolPath("nginx", filepath.Dir(nodir)); got != "" {
			t.Errorf("non-executable dir-walk hit resolved to %q", got)
		}
	}
}

func TestFindToolPathRegisteredWins(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "cargo")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	customToolMu.Lock()
	old := customToolPaths["rust"]
	customToolPaths["rust"] = fake
	customToolMu.Unlock()
	defer func() {
		customToolMu.Lock()
		if old == "" {
			delete(customToolPaths, "rust")
		} else {
			customToolPaths["rust"] = old
		}
		customToolMu.Unlock()
	}()

	if got := findToolPath("rust", "cargo"); got != fake {
		t.Errorf("registered path must win: got %q, want %q", got, fake)
	}
	// A registered path that no longer exists falls through instead of
	// pinning the tool to a ghost (toolpaths.json outliving an uninstalled
	// toolchain must not hide a real install elsewhere).
	customToolMu.Lock()
	customToolPaths["rust"] = filepath.Join(dir, "gone", "cargo")
	customToolMu.Unlock()
	if got := findToolPath("rust", "cargo"); got == filepath.Join(dir, "gone", "cargo") {
		t.Error("a dead registered path must not be returned as-is")
	}
}

func TestToolWellKnownDirsCoverBuildTools(t *testing.T) {
	for _, tool := range []string{"go", "rust", "git"} {
		if dirs := toolWellKnownDirs(tool); len(dirs) == 0 {
			t.Errorf("toolWellKnownDirs(%q) is empty on %s — builds would only find PATH tools", tool, runtime.GOOS)
		}
	}
	// nvm layouts must come back newest-first (version dirs sort lexically
	// within a formatting generation).
	if runtime.GOOS != "windows" {
		home, _ := os.UserHomeDir()
		nvmRoot := filepath.Join(home, ".nvm", "versions", "node")
		if _, err := os.Stat(nvmRoot); err == nil {
			dirs := toolWellKnownDirs("node")
			found := false
			for _, d := range dirs {
				if strings.HasPrefix(d, nvmRoot+string(filepath.Separator)) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("nvm version dirs missing from node candidates: %v", dirs)
			}
		}
	}
}

func TestExtendPathAppendsWithoutShadowing(t *testing.T) {
	sep := string(os.PathListSeparator)
	got := extendPath(strings.Join([]string{"/bin", "/usr/bin"}, sep), []string{"/opt/homebrew/bin", "/bin"})
	want := strings.Join([]string{"/bin", "/usr/bin", "/opt/homebrew/bin"}, sep)
	if got != want {
		t.Errorf("extendPath = %q, want %q (existing order intact, dupes dropped)", got, want)
	}
	if got := extendPath("", []string{"/x"}); got != "/x" {
		t.Errorf("empty base = %q", got)
	}
}

// TestPresetProbesHonorRegistrations pins the probe tool-id to the registry
// key: every preset's probe must consult the registration stored under its
// OWN id — the rust probe used to pass "cargo" and never saw the "rust"
// registration, showing "not installed" while the 🧰 registration (and the
// cargo build path) pointed at a working toolchain.
func TestPresetProbesHonorRegistrations(t *testing.T) {
	// Strip PATH so only the registration can answer — otherwise a real
	// toolchain on PATH masks the id mismatch the test exists to catch.
	t.Setenv("PATH", "")
	dir := t.TempDir()
	for _, preset := range toolPresets {
		fake := filepath.Join(dir, preset.ID+"-bin")
		if err := os.WriteFile(fake, []byte("#!/bin/sh\necho \"fake 1.0\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		customToolMu.Lock()
		customToolPaths[preset.ID] = fake
		customToolMu.Unlock()
	}
	defer func() {
		customToolMu.Lock()
		customToolPaths = map[string]string{}
		customToolMu.Unlock()
	}()
	for _, preset := range toolPresets {
		if _, _, ok := preset.probe(); !ok {
			t.Errorf("preset %q probe does not honor its %q registration — a tool-id mismatch hides installed tools", preset.ID, preset.ID)
		}
	}
}

func TestChildEnvPathCarriesToolDirs(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	env := s.childEnv(&App{ID: "x", Port: 1}, "")
	var path string
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			path = kv[len("PATH="):]
		}
	}
	if path == "" {
		t.Fatal("child PATH is empty")
	}
	dirs := filepath.SplitList(path)
	home, _ := os.UserHomeDir()
	want := filepath.Join(home, ".cargo", "bin")
	if runtime.GOOS == "windows" {
		want = filepath.Join(home, ".cargo", "bin")
	}
	found := false
	for _, d := range dirs {
		if d == want {
			found = true
		}
	}
	if !found {
		t.Errorf("child PATH %q lacks the rustup bin dir %q", path, want)
	}
}

// The APPDECK_PYTHON resolver must return a real, executable python3 when the
// machine has one, newest-first: a double-clicked launcher's PATH puts the
// CLT 3.9 stub ahead of every newer install, so the resolver searches by
// versioned name instead of trusting PATH order.
func TestAppPythonPath(t *testing.T) {
	got := appPythonPath()
	if got == "" {
		t.Skip("no python on this machine")
	}
	if !filepath.IsAbs(got) {
		t.Errorf("appPythonPath = %q, want an absolute path", got)
	}
	if _, err := os.Stat(got); err != nil {
		t.Errorf("appPythonPath = %q, which does not exist", got)
	}
	base := filepath.Base(got)
	if !strings.HasPrefix(base, "python3") && base != "python" {
		t.Errorf("appPythonPath = %q, want a python binary", got)
	}
}
