package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// appImageFixture assembles the smallest body that satisfies isAppImageBody:
// the ELF magic plus "AI" + format version at bytes 8–10.
func appImageFixture(version byte) []byte {
	b := make([]byte, 64)
	b[0], b[1], b[2], b[3] = 0x7f, 'E', 'L', 'F'
	b[8], b[9], b[10] = 'A', 'I', version
	return b
}

// elfFixture is a plain ELF body — a bare Linux binary, not an AppImage.
func elfFixture() []byte {
	b := make([]byte, 64)
	b[0], b[1], b[2], b[3] = 0x7f, 'E', 'L', 'F'
	return b
}

func TestIsAppImageBody(t *testing.T) {
	cases := []struct {
		name string
		body []byte
		want bool
	}{
		{"appimage v1", appImageFixture(0x01), true},
		{"appimage v3", appImageFixture(0x03), true},
		{"version byte too high", appImageFixture(0x04), false},
		{"version byte zero", appImageFixture(0x00), false},
		{"plain elf", elfFixture(), false},
		{"pe", []byte("MZ........"), false},
		{"empty", nil, false},
		{"too short", []byte{0x7f, 'E', 'L'}, false},
	}
	for _, tc := range cases {
		if got := isAppImageBody(tc.body); got != tc.want {
			t.Errorf("%s: isAppImageBody = %v, want %v", tc.name, got, tc.want)
		}
	}
	if !isELFBody(elfFixture()) {
		t.Error("plain elf: isELFBody = false, want true")
	}
}

// postImport drives POST /api/import with a raw body, the way the dialog
// and drag-and-drop do.
func postImport(t *testing.T, s *Server, query string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/import"+query, strings.NewReader(string(body)))
	rec := httptest.NewRecorder()
	s.serveImport(rec, req)
	return rec
}

func decodeImportResponse(t *testing.T, rec *httptest.ResponseRecorder) (ok bool, id, errMsg string) {
	t.Helper()
	var out struct {
		OK    bool   `json:"ok"`
		ID    string `json:"id"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("response is not JSON: %v (%q)", err, rec.Body.String())
	}
	return out.OK, out.ID, out.Error
}

// TestImportAppImage sends an AppImage through the raw-upload path. On a
// Linux deck it wraps into a desktop card; elsewhere the import is refused
// with the platform notice (AppImages cannot run there).
func TestImportAppImage(t *testing.T) {
	s := &Server{cfg: Config{ProjectRoot: t.TempDir(), DataDir: t.TempDir()}}
	rec := postImport(t, s, "?name=MyTool.AppImage&appname=MyTool", appImageFixture(0x02))
	ok, id, errMsg := decodeImportResponse(t, rec)

	if runtime.GOOS != "linux" {
		if rec.Code != http.StatusBadRequest || ok || !strings.Contains(errMsg, "run on Linux") {
			t.Fatalf("non-Linux host: status %d, ok=%v, error=%q — want 400 with the Linux notice", rec.Code, ok, errMsg)
		}
		if _, err := os.Stat(filepath.Join(s.cfg.ProjectRoot, "Apps")); !os.IsNotExist(err) {
			t.Errorf("non-Linux host should not create the Apps container, stat error = %v", err)
		}
		return
	}

	if rec.Code != http.StatusOK || !ok {
		t.Fatalf("status %d, ok=%v, error=%q", rec.Code, ok, errMsg)
	}
	dir := filepath.Join(s.cfg.ProjectRoot, "Apps", id)
	binPath := filepath.Join(dir, "MyTool.AppImage")
	info, err := os.Stat(binPath)
	if err != nil {
		t.Fatalf("uploaded AppImage not installed at %s: %v", binPath, err)
	}
	if info.Mode().Perm()&0o100 == 0 {
		t.Errorf("%s is not executable (mode %v)", binPath, info.Mode())
	}
	var app App
	data, err := os.ReadFile(filepath.Join(dir, manifestFileName))
	if err != nil {
		t.Fatalf("manifest missing: %v", err)
	}
	if err := json.Unmarshal(data, &app); err != nil {
		t.Fatalf("manifest unreadable: %v", err)
	}
	if app.Binary != "MyTool.AppImage" || !app.Desktop {
		t.Errorf("manifest Binary = %q, Desktop = %v — want the uploaded name and a desktop card", app.Binary, app.Desktop)
	}
}

// TestImportLinuxBinary skips the installer heuristics: a bare ELF (and an
// AppImage) must import even when the file name looks like an installer —
// NSIS/Inno lore only applies to Windows PE bodies.
func TestImportLinuxBinarySkipsInstallerHeuristics(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("binary import only completes on a Linux host")
	}
	cases := []struct {
		name string
		body []byte
	}{
		{"AppImage named like an installer", appImageFixture(0x02)}, // MyTool-Setup.AppImage
		{"bare ELF with setup in the name", elfFixture()},           // setup-tool
	}
	for _, tc := range cases {
		s := &Server{cfg: Config{ProjectRoot: t.TempDir(), DataDir: t.TempDir()}}
		query := "?name=MyTool-Setup.AppImage&appname=MyTool"
		if strings.HasPrefix(tc.name, "bare") {
			query = "?name=setup-tool&appname=SetupTool"
		}
		rec := postImport(t, s, query, tc.body)
		ok, id, errMsg := decodeImportResponse(t, rec)
		if rec.Code != http.StatusOK || !ok {
			t.Errorf("%s: status %d, ok=%v, error=%q — installer heuristics must not fire on ELF", tc.name, rec.Code, ok, errMsg)
			continue
		}
		if _, err := os.Stat(filepath.Join(s.cfg.ProjectRoot, "Apps", id, manifestFileName)); err != nil {
			t.Errorf("%s: manifest missing: %v", tc.name, err)
		}
	}
}

// machOFixture is a bare arm64 Mach-O body — the magic plus a plausible
// cputype, like spotDL's extension-less spotdl-x.y.z-darwin release asset.
func machOFixture() []byte {
	b := make([]byte, 64)
	b[0], b[1], b[2], b[3] = 0xcf, 0xfa, 0xed, 0xfe // MH_MAGIC_64, little-endian
	b[4], b[5], b[6], b[7] = 0x0c, 0x00, 0x00, 0x01 // CPU_TYPE_ARM64
	return b
}

// TestImportMachOBinary sends a bare macOS binary through the raw-upload
// path — the way wLens hands a downloaded darwin release asset to the
// launcher. On a darwin deck it wraps into a desktop card; elsewhere the
// import is refused with the platform notice.
func TestImportMachOBinary(t *testing.T) {
	s := &Server{cfg: Config{ProjectRoot: t.TempDir(), DataDir: t.TempDir()}}
	rec := postImport(t, s, "?name=spotdl-4.6.0-darwin&appname=spotdl", machOFixture())
	ok, id, errMsg := decodeImportResponse(t, rec)

	if runtime.GOOS != "darwin" {
		if rec.Code != http.StatusBadRequest || ok || !strings.Contains(errMsg, "run on macOS") {
			t.Fatalf("non-darwin host: status %d, ok=%v, error=%q — want 400 with the macOS notice", rec.Code, ok, errMsg)
		}
		return
	}

	if rec.Code != http.StatusOK || !ok {
		t.Fatalf("status %d, ok=%v, error=%q", rec.Code, ok, errMsg)
	}
	dir := filepath.Join(s.cfg.ProjectRoot, "Apps", id)
	binPath := filepath.Join(dir, "spotdl-4.6.0-darwin")
	info, err := os.Stat(binPath)
	if err != nil {
		t.Fatalf("uploaded Mach-O not installed at %s: %v", binPath, err)
	}
	if info.Mode().Perm()&0o100 == 0 {
		t.Errorf("%s is not executable (mode %v)", binPath, info.Mode())
	}
	var app App
	data, err := os.ReadFile(filepath.Join(dir, manifestFileName))
	if err != nil {
		t.Fatalf("manifest missing: %v", err)
	}
	if err := json.Unmarshal(data, &app); err != nil {
		t.Fatalf("manifest unreadable: %v", err)
	}
	if app.Binary != "spotdl-4.6.0-darwin" || !app.Desktop {
		t.Errorf("manifest Binary = %q, Desktop = %v — want the uploaded name and a desktop card", app.Binary, app.Desktop)
	}
}

// tinyPNG is a 1×1 transparent PNG used as the embedded icon fixture.
var tinyPNG = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89" +
	"\x00\x00\x00\nIDATx\x9cc\x00\x01\x00\x00\x05\x00\x01\r\n-\xb4\x00\x00\x00\x00IEND\xaeB`\x82")

// buildTestAppImage assembles a minimal type-2 AppImage: a 4 KB ELF stub
// carrying the AppImage magic at bytes 8–10, followed by a SquashFS payload
// built with the system mksquashfs. With dirIconSymlink set, .DirIcon is a
// symlink into the icon tree, mirroring real AppImages.
func buildTestAppImage(t *testing.T, dirIconSymlink bool) []byte {
	t.Helper()
	root := t.TempDir()
	iconDir := filepath.Join(root, "payload", "usr", "share", "icons", "hicolor", "256x256", "apps")
	if err := os.MkdirAll(iconDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(iconDir, "brave.png"), tinyPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	dirIcon := filepath.Join(root, "payload", ".DirIcon")
	if dirIconSymlink {
		if err := os.Symlink("usr/share/icons/hicolor/256x256/apps/brave.png", dirIcon); err != nil {
			t.Fatal(err)
		}
	} else if err := os.WriteFile(dirIcon, tinyPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	sq := filepath.Join(root, "payload.squashfs")
	cmd := exec.Command("mksquashfs", filepath.Join(root, "payload"), sq,
		"-no-progress", "-noappend", "-all-root", "-comp", "gzip")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mksquashfs: %v: %s", err, out)
	}
	sqBytes, err := os.ReadFile(sq)
	if err != nil {
		t.Fatal(err)
	}
	img := append(make([]byte, 4096), sqBytes...)
	copy(img, "\x7fELF")
	img[8], img[9], img[10] = 'A', 'I', 0x02
	return img
}

// TestExtractAppImageIcon reads the icon out of a real SquashFS-backed
// AppImage via the system unsquashfs, without executing the image.
func TestExtractAppImageIcon(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("AppImage icon extraction runs on Linux")
	}
	for _, tool := range []string{"mksquashfs", "unsquashfs"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not on PATH (squashfs-tools)", tool)
		}
	}
	for _, tc := range []struct {
		name           string
		dirIconSymlink bool
	}{
		{"symlinked DirIcon", true},
		{"regular-file DirIcon", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := buildTestAppImage(t, tc.dirIconSymlink)
			imgPath := filepath.Join(t.TempDir(), "App.AppImage")
			if err := os.WriteFile(imgPath, body, 0o755); err != nil {
				t.Fatal(err)
			}
			dest := t.TempDir()
			extractAppImageIcon(body, imgPath, dest)
			data, err := os.ReadFile(filepath.Join(dest, "icon.png"))
			if err != nil {
				t.Fatalf("icon.png not extracted: %v", err)
			}
			if !bytes.Equal(data, tinyPNG) {
				t.Errorf("icon.png content differs from the embedded icon (%d vs %d bytes)", len(data), len(tinyPNG))
			}
		})
	}
	// A body with no SquashFS payload produces no icon and no error.
	dest := t.TempDir()
	extractAppImageIcon(elfFixture(), filepath.Join(dest, "x.AppImage"), dest)
	if _, err := os.Stat(filepath.Join(dest, "icon.png")); !os.IsNotExist(err) {
		t.Errorf("plain ELF should not produce an icon, stat err = %v", err)
	}
}

func TestCleanBinaryAppName(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Brave-nightly-v1.100.13-x86_64", "Brave"},
		{"Brave-stable-v1.98.58-x86_64", "Brave"},
		{"Firefox-125.0.1", "Firefox"},
		{"Telegram-4.16.8-x64", "Telegram"},
		{"Blender-v4.1-linux-arm64", "Blender"},
		{"app-1.2.3-linux-amd64", "App"},
		{"visual-studio-code", "Visual Studio Code"},
		{"my-portable-tool", "My Tool"},
		{"MyTool", "MyTool"},
		{"iPhone-Tools", "iPhone Tools"}, // mixed case is kept verbatim
		{"1.2.3", "1.2.3"},               // every token is noise → stem unchanged
		{"", ""},
	}
	for _, tc := range cases {
		if got := cleanBinaryAppName(tc.in); got != tc.want {
			t.Errorf("cleanBinaryAppName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestImportAppImageAutoName checks the URL-import shape: only ?name= comes
// from the download's basename, and the display name is the cleaned product
// name, not the release-file noise.
func TestImportAppImageAutoName(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("binary import only completes on a Linux host")
	}
	s := &Server{cfg: Config{ProjectRoot: t.TempDir(), DataDir: t.TempDir()}}
	rec := postImport(t, s, "?name=Brave-nightly-v1.100.13-x86_64.AppImage", appImageFixture(0x02))
	ok, id, errMsg := decodeImportResponse(t, rec)
	if rec.Code != http.StatusOK || !ok {
		t.Fatalf("status %d, ok=%v, error=%q", rec.Code, ok, errMsg)
	}
	var out struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("response is not JSON: %v (%q)", err, rec.Body.String())
	}
	if out.Name != "Brave" {
		t.Errorf("display name = %q, want %q", out.Name, "Brave")
	}
	if id != "brave" {
		t.Errorf("app id = %q, want %q", id, "brave")
	}
}
