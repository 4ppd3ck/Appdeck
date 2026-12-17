package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func writeRustProject(t *testing.T, dir, manifest string, mainSrc bool) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if mainSrc {
		if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "src", "main.rs"), []byte("fn main() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCargoPackagesIn(t *testing.T) {
	root := t.TempDir()

	// Virtual workspace root: no [package] — nothing to build from there.
	if err := os.WriteFile(filepath.Join(root, "Cargo.toml"), []byte("[workspace]\nmembers = [\"apps/tool\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if pkgs := cargoPackagesIn(root); len(pkgs) != 0 {
		t.Errorf("virtual manifest returned %d packages, want 0", len(pkgs))
	}

	// Member with an implicit src/main.rs bin.
	tool := filepath.Join(root, "apps", "tool")
	if err := os.MkdirAll(tool, 0o755); err != nil {
		t.Fatal(err)
	}
	writeRustProject(t, tool, "[package]\nname = \"tool\"\nversion = \"0.1.0\"\n", true)
	pkgs := cargoPackagesIn(tool)
	if len(pkgs) != 1 || pkgs[0].name != "tool" {
		t.Fatalf("packages = %+v, want one named tool", pkgs)
	}
	if len(pkgs[0].bins) != 1 || pkgs[0].bins[0] != "tool" {
		t.Errorf("bins = %v, want [tool]", pkgs[0].bins)
	}

	// Member with an explicit [[bin]] of a different name.
	cli := filepath.Join(root, "apps", "cli")
	if err := os.MkdirAll(cli, 0o755); err != nil {
		t.Fatal(err)
	}
	writeRustProject(t, cli, "[package]\nname = \"cli\"\nversion = \"0.1.0\"\n\n[[bin]]\nname = \"cli-tool\"\npath = \"src/main.rs\"\n", true)
	pkgs = cargoPackagesIn(cli)
	if len(pkgs) != 1 {
		t.Fatalf("packages = %+v, want one", pkgs)
	}
	if len(pkgs[0].bins) != 1 || pkgs[0].bins[0] != "cli-tool" {
		t.Errorf("bins = %v, want [cli-tool]", pkgs[0].bins)
	}
}

func TestCargoPackageForBin(t *testing.T) {
	root := t.TempDir()
	tool := filepath.Join(root, "apps", "tool")
	if err := os.MkdirAll(tool, 0o755); err != nil {
		t.Fatal(err)
	}
	writeRustProject(t, tool, "[package]\nname = \"tool\"\nversion = \"0.1.0\"\n", true)

	pkg, err := cargoPackageForBin(root, "tool")
	if err != nil || pkg != "tool" {
		t.Fatalf("cargoPackageForBin = %q, %v; want tool, nil", pkg, err)
	}
	if _, err := cargoPackageForBin(root, "missing"); err == nil {
		t.Error("expected an error for a binary no package produces")
	}
}

func TestDiscoverableProjectRust(t *testing.T) {
	dir := t.TempDir()
	writeRustProject(t, dir, "[package]\nname = \"myapp\"\nversion = \"0.1.0\"\n\ndivisions = \"ignored\"\n", false)

	if kind, entry := discoverableProject(dir); kind != "rust" || entry != "" {
		t.Errorf("discoverableProject = %q, %q; want rust, \"\"", kind, entry)
	}

	// A manifest depending on a known server crate is treated as a web app.
	web := t.TempDir()
	writeRustProject(t, web, "[dependencies]\naxum = \"0.8\"\n", false)
	if kind, _ := discoverableProject(web); kind != "rust-web" {
		t.Errorf("kind = %q, want rust-web", kind)
	}

	// go.mod still wins when both are present.
	both := t.TempDir()
	writeRustProject(t, both, "[package]\nname = \"x\"\n", false)
	if err := os.WriteFile(filepath.Join(both, "go.mod"), []byte("module x\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if kind, _ := discoverableProject(both); kind != "go" && kind != "" {
		t.Errorf("kind = %q, want the go kind (or \"\" when no HTTP entrypoint)", kind)
	}
}

func TestStageRustupInitUsesCanonicalName(t *testing.T) {
	downloaded := filepath.Join(t.TempDir(), "appdeck-dl-1234")
	if err := os.WriteFile(downloaded, []byte("installer"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir, staged, err := stageRustupInit(downloaded, "")
	if err != nil {
		t.Fatalf("stageRustupInit: %v", err)
	}
	defer os.RemoveAll(dir)
	if got := filepath.Base(staged); got != "rustup-init" {
		t.Errorf("staged installer name = %q, want rustup-init", got)
	}
	if _, err := os.Stat(downloaded); !os.IsNotExist(err) {
		t.Errorf("downloaded temp file still exists after staging: %v", err)
	}
	if data, err := os.ReadFile(staged); err != nil || string(data) != "installer" {
		t.Errorf("staged installer contents = %q, %v", data, err)
	}
}

// TestBuildRustBinary runs a real cargo build of a dependency-free hello
// project — the same flow resolveBinary triggers on first Start of a Rust
// app. Skipped where no cargo toolchain exists.
func TestBuildRustBinary(t *testing.T) {
	if _, err := cargoToolPath(); err != nil {
		t.Skip("no cargo toolchain on this machine")
	}
	dir := t.TempDir()
	writeRustProject(t, dir, "[package]\nname = \"helloapp\"\nversion = \"0.1.0\"\nedition = \"2021\"\n", true)

	output := filepath.Join(dir, "helloapp-"+runtime.GOOS+"-"+runtime.GOARCH)
	built, err := buildRustBinary(output, nil)
	if err != nil {
		t.Fatalf("buildRustBinary: %v", err)
	}
	if built != output {
		t.Errorf("built = %q, want %q", built, output)
	}
	info, err := os.Stat(output)
	if err != nil {
		t.Fatalf("stat output: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Error("built binary is not executable")
	}
}
