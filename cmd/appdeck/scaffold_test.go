package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestScaffoldGoApp(t *testing.T) {
	target := filepath.Join(t.TempDir(), "my-app")
	app, err := scaffoldApp("My App", "go", "", target)
	if err != nil {
		t.Fatalf("scaffold failed: %v", err)
	}
	if app.ID != "my-app" {
		t.Errorf("id = %q, want my-app", app.ID)
	}
	for _, name := range []string{"app.json", "go.mod", "main.go", "README.md"} {
		if !fileExists(filepath.Join(target, name)) {
			t.Errorf("template file %s missing", name)
		}
	}
	// Placeholders must be gone everywhere.
	if err := filepath.Walk(target, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), "__APP") {
			t.Errorf("%s still contains an unrendered placeholder", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestScaffoldGoAppBuilds compiles the generated module — the template must
// never drift out of compilability. Slow (a real go build); skipped with
// -short.
func TestScaffoldGoAppBuilds(t *testing.T) {
	if testing.Short() {
		t.Skip("go build is slow")
	}
	target := filepath.Join(t.TempDir(), "buildable")
	if _, err := scaffoldApp("Buildable", "go", "", target); err != nil {
		t.Fatalf("scaffold failed: %v", err)
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(t.TempDir(), "bin"), ".")
	cmd.Dir = target
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("scaffolded module does not compile: %v\n%s", err, out)
	}
}

func TestScaffoldHTMLApp(t *testing.T) {
	target := filepath.Join(t.TempDir(), "my-page")
	app, err := scaffoldApp("My Page", "html", "A test page", target)
	if err != nil {
		t.Fatalf("scaffold failed: %v", err)
	}
	if app.Network {
		t.Error("scaffolded apps must default to loopback-only")
	}
	if !fileExists(filepath.Join(target, "index.html")) {
		t.Error("index.html missing")
	}
}

func TestScaffoldRefusesNonEmptyTarget(t *testing.T) {
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "keep.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := scaffoldApp("My App", "go", "", target); err == nil {
		t.Fatal("scaffold must refuse a non-empty target")
	}
	if !fileExists(filepath.Join(target, "keep.txt")) {
		t.Error("refused scaffold must not have touched the folder")
	}
}

func TestScaffoldRejectsUnusableName(t *testing.T) {
	if _, err := scaffoldApp("Иванов", "go", "", filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("a name without a usable slug must be rejected")
	}
}
