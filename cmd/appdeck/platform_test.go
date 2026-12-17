package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeTestText(t *testing.T, path, text string) {
	t.Helper()
	writeTestFile(t, path, []byte(text))
}

// releaseWith builds a ghReleaseInfo carrying the named assets.
func releaseWith(tag string, names ...string) *ghReleaseInfo {
	rel := &ghReleaseInfo{Tag: tag}
	for _, n := range names {
		rel.Assets = append(rel.Assets, releaseAsset{
			Name: n, URL: "https://github.com/o/r/releases/download/" + tag + "/" + n})
	}
	return rel
}

func TestDetectPlatformConflictReleaseAssets(t *testing.T) {
	c := detectPlatformConflict(t.TempDir(),
		releaseWith("v1.0", "App-Setup-1.0.exe", "App-Setup-1.0.exe.sha256"), "darwin")
	if c == nil || c.os != "windows" {
		t.Fatalf("an exe-only release on darwin: got %v, want a windows conflict", c)
	}
	if !strings.Contains(c.message, "App-Setup-1.0.exe") || !strings.Contains(c.message, "none for macOS") {
		t.Errorf("message = %q, want the asset named and macOS excluded", c.message)
	}
	if detectPlatformConflict(t.TempDir(), releaseWith("v1.0", "App-Setup-1.0.exe", "App-1.0.dmg"), "darwin") != nil {
		t.Error("a release carrying a macOS build must not conflict")
	}
	if detectPlatformConflict(t.TempDir(), releaseWith("v1.0", "App-1.0.tar.gz"), "darwin") != nil {
		t.Error("a source-only release names no OS and must not conflict")
	}
	if detectPlatformConflict(t.TempDir(), nil, "darwin") != nil {
		t.Error("no release at all must not conflict")
	}
}

func TestDetectPlatformConflictReadme(t *testing.T) {
	dir := t.TempDir()
	writeTestText(t, filepath.Join(dir, "README.md"),
		"# StellarHub\n\nThe control center for your Windows PC.\n\n"+
			"## Requirements\n\nRequires Windows 10 (1809) or 11, 64-bit.\n")
	c := detectPlatformConflict(dir, nil, "darwin")
	if c == nil || c.os != "windows" {
		t.Fatalf("a README binding to Windows: got %v, want a windows conflict", c)
	}
	if !strings.Contains(c.message, `"requires Windows"`) {
		t.Errorf("message = %q, want the README phrase", c.message)
	}
	// The same README on Windows names the running OS — no conflict.
	if detectPlatformConflict(dir, nil, "windows") != nil {
		t.Error("a Windows claim on a Windows host must not conflict")
	}
	// A support matrix naming other OSes is not a Windows bind: the weaker
	// "requires …" phrasing is suppressed when the README is not single-OS.
	writeTestText(t, filepath.Join(dir, "README.md"),
		"- Windows: requires Windows 10 or later\n- macOS: requires macOS 12 or later\n- Linux: glibc 2.31+\n")
	if detectPlatformConflict(dir, nil, "darwin") != nil {
		t.Error("a support matrix must not read as a Windows-only claim")
	}
	// Explicit exclusivity binds even with other OSes mentioned.
	writeTestText(t, filepath.Join(dir, "README.md"), "Windows only. macOS builds are not planned.\n")
	if c := detectPlatformConflict(dir, nil, "darwin"); c == nil || c.os != "windows" {
		t.Errorf(`"Windows only" on darwin: got %v, want a windows conflict`, c)
	}
	// Exclude claims fire only against the excluded OS.
	writeTestText(t, filepath.Join(dir, "README.md"), "Not supported on macOS.\n")
	if c := detectPlatformConflict(dir, nil, "darwin"); c == nil || c.os != "darwin" {
		t.Errorf("an exclude claim against darwin: got %v, want a conflict", c)
	}
	if detectPlatformConflict(dir, nil, "windows") != nil {
		t.Error("an exclude claim against darwin must not conflict on windows")
	}
	// Cross-platform mentions never fire.
	writeTestText(t, filepath.Join(dir, "README.md"), "Runs on Windows, macOS and Linux.\n")
	if detectPlatformConflict(dir, nil, "windows") != nil || detectPlatformConflict(dir, nil, "darwin") != nil {
		t.Error("a cross-platform statement must never conflict")
	}
}

func TestDetectPlatformConflictPythonDeps(t *testing.T) {
	dir := t.TempDir()
	writeTestText(t, filepath.Join(dir, "requirements.txt"),
		"pywebview>=6.2\npsutil>=7.0\npywin32>=1.0\n# helpers below\n")
	c := detectPlatformConflict(dir, nil, "darwin")
	if c == nil || c.os != "windows" || !strings.Contains(c.message, "pywin32") {
		t.Fatalf("pywin32 in requirements on darwin: got %v, want a windows conflict naming it", c)
	}
	if detectPlatformConflict(dir, nil, "windows") != nil {
		t.Error("Windows-only deps on a Windows host must not conflict")
	}
	// A comment mentioning the package is not a dependency.
	comments := t.TempDir()
	writeTestText(t, filepath.Join(comments, "requirements.txt"), "# pywin32 is optional on Windows\npywebview\n")
	if detectPlatformConflict(comments, nil, "darwin") != nil {
		t.Error("a comment about pywin32 must not conflict")
	}
	// Boundary check: an unrelated package containing "wmi" must not match.
	boundary := t.TempDir()
	writeTestText(t, filepath.Join(boundary, "requirements.txt"), "swmidget\n")
	if detectPlatformConflict(boundary, nil, "darwin") != nil {
		t.Error("swmidget must not read as the wmi package")
	}
	// An environment marker declares it without any Windows-only name.
	marker := t.TempDir()
	writeTestText(t, filepath.Join(marker, "pyproject.toml"),
		"[project]\ndependencies = [\"somepkg; sys_platform == 'win32'\"]\n")
	if c := detectPlatformConflict(marker, nil, "linux"); c == nil || c.os != "windows" {
		t.Errorf("a sys_platform == 'win32' marker off Windows: got %v, want a windows conflict", c)
	}
}

func TestDetectPlatformConflictStructureNeverBlocks(t *testing.T) {
	dir := t.TempDir()
	writeTestText(t, filepath.Join(dir, "run.bat"), "python run.py\r\n")
	writeTestText(t, filepath.Join(dir, "installer.iss"), "[Setup]\n")
	if detectPlatformConflict(dir, nil, "darwin") != nil {
		t.Error("packaging hints alone must not block")
	}
	// With a strong signal present they corroborate.
	writeTestText(t, filepath.Join(dir, "README.md"), "Windows only.\n")
	c := detectPlatformConflict(dir, nil, "darwin")
	if c == nil || !strings.Contains(c.message, ".bat") || !strings.Contains(c.message, ".iss") {
		t.Fatalf("weak evidence missing from the message: %v", c)
	}
}

func TestPlatformIncompatibleFailure(t *testing.T) {
	os, ok := platformIncompatibleFailure("process exited during startup: StellarHub only runs on Windows.")
	if want := runtime.GOOS != "windows"; os != "windows" || ok != want {
		t.Errorf("got (%q, %v), want (windows, %v)", os, ok, want)
	}
	if _, ok := platformIncompatibleFailure("only runs on macOS"); ok != (runtime.GOOS != "darwin") {
		t.Errorf("an app naming darwin must conflict everywhere but darwin (ok=%v)", ok)
	}
	if _, ok := platformIncompatibleFailure("port 8080 is already used by other"); ok {
		t.Error("a port clash must never read as a platform conflict")
	}
	if _, ok := platformIncompatibleFailure("Requires Windows 10 or later."); ok {
		t.Error("requires-phrasing in program output must not remove an app: help text can say it")
	}
}

func TestRemoveIfIncompatible(t *testing.T) {
	root := t.TempDir()
	dataDir := t.TempDir()
	logDir := filepath.Join(dataDir, "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	appDir := filepath.Join(root, "Apps", "stellarhub")
	writeTestText(t, filepath.Join(appDir, "app.json"),
		`{"id":"stellarhub","name":"StellarHub","cmd":"python run.py","desktop":true}`)
	s := &Server{cfg: Config{Root: root, DataDir: dataDir,
		LogDir: logDir, StateFile: filepath.Join(dataDir, "state.json")}}
	s.inflight = make(map[string]struct{})
	a := &App{ID: "stellarhub", Name: "StellarHub", Desktop: true, Dir: appDir}
	// The previous run's output stays out of the verdict: the marker splits runs.
	writeTestText(t, s.logPath(a),
		"===== started 2026-11-19 20:00:00 =====\nold attempt noise\n"+
			"===== started 2026-11-19 20:25:35 =====\nStellarHub only runs on Windows.\n")
	res := &actionResp{OK: false, Error: "process exited during startup: StellarHub only runs on Windows."}
	note := s.removeIfIncompatible(a, res)
	if note == "" || !strings.Contains(note, "only runs on Windows") {
		t.Fatalf("note = %q, want the removal reason", note)
	}
	if dirExists(appDir) {
		t.Error("the app folder survived the incompatible start")
	}
	if s.removeIfIncompatible(a, res) != "" {
		t.Error("a second call after removal must be a no-op")
	}
	// Failures the classifier cannot pin on an OS never remove anything.
	keep := filepath.Join(root, "Apps", "clashy")
	writeTestText(t, filepath.Join(keep, "app.json"), `{"id":"clashy","name":"Clashy"}`)
	b := &App{ID: "clashy", Name: "Clashy", Dir: keep}
	if got := s.removeIfIncompatible(b, &actionResp{OK: false, Error: "port 8080 is already used by other"}); got != "" || !dirExists(keep) {
		t.Errorf("a port clash must not remove the app (note %q)", got)
	}
	// A non-startup failure mode (timeout note) is out of scope too.
	if got := s.removeIfIncompatible(b, &actionResp{OK: true, Slow: true, Note: "still starting"}); got != "" || !dirExists(keep) {
		t.Errorf("a slow start must not remove the app (note %q)", got)
	}
}
