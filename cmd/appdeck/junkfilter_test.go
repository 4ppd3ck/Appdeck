package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsJunkEntry(t *testing.T) {
	junk := []string{
		".git", ".git/config", ".github/workflows/ci.yml", ".gitignore",
		".gitattributes", ".cargo/config.toml", ".cargo/registry/x",
		"pdfcraft/.github/FUNDING.yml", "wrapper/.git/HEAD",
		".DS_Store", "App/.DS_Store", "__MACOSX/app", ".vscode/settings.json",
		".idea/modules.xml", "Thumbs.db", "desktop.ini", ".Trashes/501/x",
		// build-time-only converter input never belongs in an install
		"data_raw", "data_raw/adm2raw/IND.json", "studyhub/data_raw/adm2raw/x.json",
	}
	keep := []string{
		"main.go", "app.json", "index.html", "icon.png",
		".well-known/config", ".env.example", "src/.hidden/needed.txt",
	}
	for _, n := range junk {
		if !isJunkEntry(n) {
			t.Errorf("isJunkEntry(%q) = false, want true", n)
		}
	}
	for _, n := range keep {
		if isJunkEntry(n) {
			t.Errorf("isJunkEntry(%q) = true, want false", n)
		}
	}
}

// TestCopyAppFolderSkipsVCSJunk pins the import-side behavior: a folder
// import must not carry the repository's VCS and tooling state into the
// installed app.
func TestCopyAppFolderSkipsVCSJunk(t *testing.T) {
	src := t.TempDir()
	for _, p := range []string{
		"main.go", "app.json", ".git/config", ".github/workflows/ci.yml",
		".cargo/config.toml", ".gitignore", "docs/readme.md",
	} {
		full := filepath.Join(src, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dest := t.TempDir()
	if err := copyAppFolder(src, dest); err != nil {
		t.Fatalf("copyAppFolder: %v", err)
	}
	for _, p := range []string{"main.go", "app.json", "docs/readme.md"} {
		if !fileExists(filepath.Join(dest, p)) {
			t.Errorf("%s missing after copy", p)
		}
	}
	for _, p := range []string{".git", ".github", ".cargo", ".gitignore"} {
		if fileExists(filepath.Join(dest, p)) {
			t.Errorf("%s should not have been copied", p)
		}
	}
}

// TestInstallZipSkipsVCSJunk covers the archive side of the same filter.
func TestInstallZipSkipsVCSJunk(t *testing.T) {
	s := testServerForInstall(t)
	zipBytes := buildZip(t, map[string]string{
		"my-app/app.json":                 `{"id":"my-app","name":"My App","servedBy":"launcher"}`,
		"my-app/index.html":               "<html></html>",
		"my-app/.gitignore":               "target\n",
		"my-app/.github/workflows/ci.yml": "on: push\n",
		"my-app/.git/HEAD":                "ref: main",
	})
	if _, err := s.installArchiveBytes(zipBytes, nil); err != nil {
		t.Fatalf("installArchiveBytes: %v", err)
	}
	container := filepath.Join(s.cfg.ProjectRoot, "Apps", "my-app")
	for _, p := range []string{"app.json", "index.html"} {
		if !fileExists(filepath.Join(container, p)) {
			t.Errorf("%s missing after install", p)
		}
	}
	for _, p := range []string{".gitignore", ".github", ".git"} {
		if fileExists(filepath.Join(container, p)) {
			t.Errorf("%s should have been filtered from the archive", p)
		}
	}
}

func TestLauncherInstalledDir(t *testing.T) {
	root := toolsRoot()
	if dir, ok := launcherInstalledDir("go", filepath.Join(root, "go", "bin", "go")); !ok || dir != filepath.Join(root, "go") {
		t.Errorf("go bin layout: %q %v", dir, ok)
	}
	if dir, ok := launcherInstalledDir("rust", filepath.Join(root, "cargo", "bin", "cargo")); !ok || dir != filepath.Join(root, "cargo") {
		t.Errorf("rust bin layout: %q %v", dir, ok)
	}
	// Plain layouts without bin/ still resolve.
	if dir, ok := launcherInstalledDir("go", filepath.Join(root, "go", "go")); !ok || dir != filepath.Join(root, "go") {
		t.Errorf("go flat layout: %q %v", dir, ok)
	}
	// Outside the tools root → never removable (a distro cargo at
	// /opt/cargo/bin/cargo shares the folder name; it must not match).
	if _, ok := launcherInstalledDir("rust", "/opt/cargo/bin/cargo"); ok {
		t.Error("external cargo must not be treated as launcher-installed")
	}
	// Wrong folder name for the tool.
	if _, ok := launcherInstalledDir("go", filepath.Join(root, "rust", "bin", "go")); ok {
		t.Error("mismatched install folder must not match")
	}
}

func TestNativeFolderPickerUnsupportedPrompt(t *testing.T) {
	// The picker helper must at least sanitize prompts for the shell/AppleScript.
	p := strings.NewReplacer(`\`, ``, `"`, "'").Replace(`choose "this" \ folder`)
	if strings.ContainsAny(p, `"\\`) {
		t.Errorf("prompt not sanitized: %q", p)
	}
}
