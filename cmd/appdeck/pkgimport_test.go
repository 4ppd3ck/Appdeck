package main

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// hostProgramBytes builds a minimal loader image this host accepts — the
// magic plus the arch fields foreignBinaryReason/foreignArchReason read.
func hostProgramBytes(t *testing.T) []byte {
	t.Helper()
	switch runtime.GOOS {
	case "darwin":
		b := []byte{0xCF, 0xFA, 0xED, 0xFE, 0, 0, 0, 0, 0, 0, 0, 0}
		cpu := uint32(0x01000007) // x86_64
		if runtime.GOARCH == "arm64" {
			cpu = 0x0100000C
		}
		binary.LittleEndian.PutUint32(b[4:8], cpu)
		return b
	case "linux":
		b := []byte{0x7F, 'E', 'L', 'F', 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
		machine := uint16(62) // EM_X86_64
		if runtime.GOARCH == "arm64" {
			machine = 183
		}
		binary.LittleEndian.PutUint16(b[18:20], machine)
		return b
	default: // windows: MZ with a PE header naming its machine
		b := make([]byte, 0x46)
		copy(b, "MZ")
		binary.LittleEndian.PutUint32(b[0x3C:0x40], 0x40)
		copy(b[0x40:], "PE\x00\x00")
		machine := uint16(0x8664)
		if runtime.GOARCH == "arm64" {
			machine = 0xAA64
		}
		binary.LittleEndian.PutUint16(b[0x44:0x46], machine)
		return b
	}
}

// foreignProgramBytes is an image for another OS, so the picker's platform
// guard rejects it on every host.
func foreignProgramBytes(t *testing.T) []byte {
	t.Helper()
	if runtime.GOOS == "darwin" {
		return []byte{0x7F, 'E', 'L', 'F', 1, 2, 3, 4}
	}
	return []byte{0xCF, 0xFA, 0xED, 0xFE, 1, 2, 3, 4} // Mach-O off macOS
}

func TestZipProgramFromArchive(t *testing.T) {
	native := hostProgramBytes(t)
	foreign := foreignProgramBytes(t)

	// Folder-wrapped release zip (the wordcraft shape): the binary sits in a
	// directory, with docs beside it — root-level-only pickers miss it.
	z := buildZipBytes(t, map[string][]byte{
		"wordcraft-cli-0.9.0-macos-universal/wordcraft": native,
		"wordcraft-cli-0.9.0-macos-universal/README.md": []byte("# wordcraft"),
		"wordcraft-cli-0.9.0-macos-universal/LICENSE":   []byte("MIT"),
	})
	data, pick, err := zipProgramFromArchive(zipReader(t, z))
	if err != nil || !bytes.Equal(data, native) {
		t.Fatalf("folder-wrapped: data=%d bytes, err=%v", len(data), err)
	}
	if pick == nil || filepath.Base(pick.Name) != "wordcraft" {
		t.Errorf("folder-wrapped pick = %v, want wordcraft", pick)
	}

	// Multi-platform zip: the runnable build wins over a bigger foreign one.
	bigForeign := append(append([]byte{}, foreign...), bytes.Repeat([]byte{9}, 64)...)
	z = buildZipBytes(t, map[string][]byte{
		"pkg/tool-other-os": bigForeign,
		"pkg/tool":          native,
	})
	data, pick, err = zipProgramFromArchive(zipReader(t, z))
	if err != nil || !bytes.Equal(data, native) {
		t.Fatalf("multi-platform: data=%d bytes, err=%v", len(data), err)
	}
	if pick == nil || filepath.Base(pick.Name) != "tool" {
		t.Errorf("multi-platform pick = %v, want tool", pick)
	}

	// Several same-platform programs: the largest wins (tar-path behavior).
	small := native
	big := append(append([]byte{}, native...), bytes.Repeat([]byte{7}, 32)...)
	z = buildZipBytes(t, map[string][]byte{"bin/small": small, "bin/big": big})
	data, pick, err = zipProgramFromArchive(zipReader(t, z))
	if err != nil || !bytes.Equal(data, big) || pick == nil || filepath.Base(pick.Name) != "big" {
		t.Errorf("largest: data=%d pick=%v err=%v", len(data), pick, err)
	}

	// Only foreign builds → a named platform error, not a silent wrap.
	z = buildZipBytes(t, map[string][]byte{"pkg/tool": foreign})
	if _, _, err := zipProgramFromArchive(zipReader(t, z)); err == nil ||
		!strings.Contains(err.Error(), "send the build for this platform") {
		t.Errorf("foreign-only: err = %v, want the platform hint", err)
	}

	// Docs-only archive: nothing to wrap.
	z = buildZipBytes(t, map[string][]byte{"docs/readme.md": []byte("hi")})
	if _, _, err := zipProgramFromArchive(zipReader(t, z)); err == nil {
		t.Error("no-program archive should be refused")
	}
}

// TestInstallBareArchiveKeepsAppBundle: a zip whose program lives inside a
// .app bundle imports the whole bundle — the lifted binary alone would break
// the developer's code seal (and macOS kills it at launch). The manifest
// points at Contents/MacOS inside the bundle.
func TestInstallBareArchiveKeepsAppBundle(t *testing.T) {
	s := testServerForInstall(t)
	prog := append(append([]byte{}, hostProgramBytes(t)...), bytes.Repeat([]byte{1}, 64)...)
	z := buildZipBytes(t, map[string][]byte{
		"wrapper/PdfCraft.app/Contents/MacOS/PdfCraft":     prog,
		"wrapper/PdfCraft.app/Contents/Info.plist":         []byte("<plist/>"),
		"wrapper/PdfCraft.app/Contents/Resources/app.icns": []byte("icns"),
		"wrapper/README.md":                                []byte("# pdfcraft"),
	})
	rec := httptest.NewRecorder()
	if !s.installBareArchive(rec, z, map[string]string{}, nil) {
		t.Fatalf("wrap refused: %s", rec.Body.String())
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("import status %d: %s", rec.Code, rec.Body.String())
	}
	dir := filepath.Join(s.cfg.ProjectRoot, "Apps", "pdfcraft")
	for _, p := range []string{
		"PdfCraft.app/Contents/MacOS/PdfCraft",
		"PdfCraft.app/Contents/Info.plist",
		"PdfCraft.app/Contents/Resources/app.icns",
		manifestFileName,
	} {
		if !fileExists(filepath.Join(dir, filepath.FromSlash(p))) {
			t.Errorf("%s not extracted", p)
		}
	}
	info, err := os.Stat(filepath.Join(dir, "PdfCraft.app", "Contents", "MacOS", "PdfCraft"))
	if err != nil {
		t.Fatalf("binary missing: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Error("bundle binary lost its exec bit")
	}
	app, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("generated manifest invalid: %v", err)
	}
	if app.Binary != "PdfCraft.app/Contents/MacOS/PdfCraft" {
		t.Errorf("binary = %q, want the in-bundle path", app.Binary)
	}
	if !app.Desktop || app.Port != 0 {
		t.Errorf("wrap must be a portless desktop app, got %+v", app)
	}
	// A garbage test binary carries no vendor seal, but the re-sign fallback
	// repairs any Mach-O: never "vendor", never silent. Other platforms
	// never checked.
	if runtime.GOOS == "darwin" && (app.Signature == "vendor" || app.Signature == "") {
		t.Errorf("signature = %q, want adhoc or invalid (unsignable test binary)", app.Signature)
	}
	if runtime.GOOS != "darwin" && app.Signature != "" {
		t.Errorf("signature = %q on %s, want empty", app.Signature, runtime.GOOS)
	}
}

// TestInstallBareArchiveBareBinary: the flat-program wrap keeps working —
// one binary at (or under) the archive root becomes a desktop app as before.
func TestInstallBareArchiveBareBinary(t *testing.T) {
	s := testServerForInstall(t)
	z := buildZipBytes(t, map[string][]byte{
		"tool-cli-1.0-macos/tool-cli": hostProgramBytes(t),
		"tool-cli-1.0-macos/README":   []byte("hi"),
	})
	rec := httptest.NewRecorder()
	if !s.installBareArchive(rec, z, map[string]string{}, nil) {
		t.Fatalf("wrap refused: %s", rec.Body.String())
	}
	app, err := loadAppManifest(filepath.Join(s.cfg.ProjectRoot, "Apps", "tool-cli"))
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if app.Binary != "tool-cli" || !app.Desktop {
		t.Errorf("unexpected wrap: %+v", app)
	}
}

// TestInstallBareArchiveNodeZip: a source zip with no executable but a root
// package.json (the GitHub tag zip shape, one wrapping folder) imports as a
// generated Node app instead of "wrap abandoned".
func TestInstallBareArchiveNodeZip(t *testing.T) {
	s := testServerForInstall(t)
	z := buildZipBytes(t, map[string][]byte{
		"rea-agents-6.7.0/package.json":  []byte(`{"name":"rea-agents","bin":{"rea":"dist/cli.js"}}`),
		"rea-agents-6.7.0/dist/cli.js":   []byte("console.log(1)\n"),
		"rea-agents-6.7.0/README.md":     []byte("# rea"),
		"rea-agents-6.7.0/src/lib.ts":    []byte("export const x = 1\n"),
		"rea-agents-6.7.0/tsconfig.json": []byte("{}"),
	})
	rec := httptest.NewRecorder()
	if !s.installBareArchive(rec, z, map[string]string{}, nil) {
		t.Fatalf("node zip refused: %s", rec.Body.String())
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("import status %d: %s", rec.Code, rec.Body.String())
	}
	dir := filepath.Join(s.cfg.ProjectRoot, "Apps", "rea-agents")
	app, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if !app.Desktop || !strings.Contains(app.Cmd, "node dist/cli.js") {
		t.Errorf("unexpected node app: %+v", app)
	}
	if len(app.Requires) != 1 || app.Requires[0] != "node" {
		t.Errorf("requires = %v, want [node]", app.Requires)
	}
	for _, p := range []string{"dist/cli.js", "src/lib.ts", "README.md"} {
		if !fileExists(filepath.Join(dir, filepath.FromSlash(p))) {
			t.Errorf("%s not extracted", p)
		}
	}
}

// TestInstallBareArchiveComposeZip: a zip that is really a compose stack
// (the pentagi shape: a vendored Linux binary and a compose file, nothing
// runnable here) refuses with the compose guidance, not the ELF error.
func TestInstallBareArchiveComposeZip(t *testing.T) {
	s := testServerForInstall(t)
	z := buildZipBytes(t, map[string][]byte{
		"pentagi-2.2.0/docker-compose.yml":                   []byte("services: {}\n"),
		"pentagi-2.2.0/vendor/jaeger-clickhouse-linux-amd64": foreignProgramBytes(t),
	})
	rec := httptest.NewRecorder()
	if !s.installBareArchive(rec, z, map[string]string{}, nil) {
		t.Fatalf("compose zip not handled: %s", rec.Body.String())
	}
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Docker Compose") {
		t.Fatalf("status %d body %s, want the compose refusal", rec.Code, rec.Body.String())
	}
}

// TestInstallBareArchiveTarAppBundle: a tar-family archive whose program
// lives inside a .app bundle (the mpv macOS shape once the release zip's
// inner mpv.tar.gz is unwrapped) imports the whole bundle. The bundle ships
// dylibs in MacOS/lib that dwarf the program — the pick must be the largest
// DIRECT Contents/MacOS child, not the largest executable anywhere.
func TestInstallBareArchiveTarAppBundle(t *testing.T) {
	s := testServerForInstall(t)
	prog := append(append([]byte{}, hostProgramBytes(t)...), bytes.Repeat([]byte{1}, 64)...)
	bigDylib := append(append([]byte{}, hostProgramBytes(t)...), bytes.Repeat([]byte{2}, 512)...)
	targz := buildTar(t, true, []tarEntry{
		{name: "mpv.app/", mode: 0o755},
		{name: "mpv.app/Contents/", mode: 0o755},
		{name: "mpv.app/Contents/MacOS/", mode: 0o755},
		{name: "mpv.app/Contents/MacOS/mpv", data: string(prog), mode: 0o755},
		{name: "mpv.app/Contents/MacOS/lib/", mode: 0o755},
		{name: "mpv.app/Contents/MacOS/lib/libavcodec.dylib", data: string(bigDylib), mode: 0o755},
		{name: "mpv.app/Contents/Info.plist", data: "<plist/>", mode: 0o644},
		{name: "mpv.app/Contents/Resources/", mode: 0o755},
		{name: "mpv.app/Contents/Resources/icon.icns", data: "icns", mode: 0o644},
	})
	rec := httptest.NewRecorder()
	if !s.installBareArchive(rec, targz, map[string]string{}, nil) {
		t.Fatalf("wrap refused: %s", rec.Body.String())
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("import status %d: %s", rec.Code, rec.Body.String())
	}
	dir := filepath.Join(s.cfg.ProjectRoot, "Apps", "mpv")
	for _, p := range []string{
		"mpv.app/Contents/MacOS/mpv",
		"mpv.app/Contents/MacOS/lib/libavcodec.dylib",
		"mpv.app/Contents/Info.plist",
		"mpv.app/Contents/Resources/icon.icns",
		manifestFileName,
	} {
		if !fileExists(filepath.Join(dir, filepath.FromSlash(p))) {
			t.Errorf("%s not extracted", p)
		}
	}
	info, err := os.Stat(filepath.Join(dir, "mpv.app", "Contents", "MacOS", "mpv"))
	if err != nil {
		t.Fatalf("binary missing: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Error("bundle binary lost its exec bit")
	}
	app, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("generated manifest invalid: %v", err)
	}
	if app.Binary != "mpv.app/Contents/MacOS/mpv" {
		t.Errorf("binary = %q, want the in-bundle program (not the bigger lib dylib)", app.Binary)
	}
	if !app.Desktop || app.Port != 0 {
		t.Errorf("wrap must be a portless desktop app, got %+v", app)
	}
	if runtime.GOOS == "darwin" && (app.Signature == "vendor" || app.Signature == "") {
		t.Errorf("signature = %q, want adhoc or invalid (unsignable test binary)", app.Signature)
	}
	if runtime.GOOS != "darwin" && app.Signature != "" {
		t.Errorf("signature = %q on %s, want empty", app.Signature, runtime.GOOS)
	}
}

// TestInstallUploadUnwrapsNestedArchive: a release zip whose only entry is
// another archive (mpv's macOS builds ship mpv.tar.gz inside the zip) is
// peeled and the inner archive is installed — no "no app.json at the
// archive root" dead end. Two shells deep also peels; a zip with several
// payload entries does not.
func TestInstallUploadUnwrapsNestedArchive(t *testing.T) {
	appTar := buildTar(t, true, []tarEntry{
		{name: "mpv.app/Contents/MacOS/mpv", data: string(hostProgramBytes(t)), mode: 0o755},
		{name: "mpv.app/Contents/Info.plist", data: "<plist/>", mode: 0o644},
	})

	// The mpv shape: zip → mpv.tar.gz → mpv.app.
	s := testServerForInstall(t)
	z := buildZipBytes(t, map[string][]byte{"mpv.tar.gz": appTar})
	rec := httptest.NewRecorder()
	s.installUpload(rec, z, map[string]string{}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("nested zip install status %d: %s", rec.Code, rec.Body.String())
	}
	dir := filepath.Join(s.cfg.ProjectRoot, "Apps", "mpv")
	if !fileExists(filepath.Join(dir, "mpv.app", "Contents", "MacOS", "mpv")) {
		t.Error("bundle not extracted from the nested archive")
	}
	if app, err := loadAppManifest(dir); err != nil || app.Binary != "mpv.app/Contents/MacOS/mpv" {
		t.Errorf("manifest = %+v err %v, want the wrapped bundle binary", app, err)
	}

	// Two shells deep: tar.gz → zip → tar.gz → mpv.app still unwraps.
	s2 := testServerForInstall(t)
	z = buildZipBytes(t, map[string][]byte{"mpv.tar.gz": appTar})
	outer := buildTar(t, true, []tarEntry{
		{name: "mpv.zip", data: string(z), mode: 0o644},
	})
	rec = httptest.NewRecorder()
	s2.installUpload(rec, outer, map[string]string{}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("double-nested install status %d: %s", rec.Code, rec.Body.String())
	}
	if !fileExists(filepath.Join(s2.cfg.ProjectRoot, "Apps", "mpv", "mpv.app", "Contents", "MacOS", "mpv")) {
		t.Error("bundle not extracted from the double-nested archive")
	}

	// Two payload entries: not a single-entry shell, the outer zip is the
	// payload and the wrap is abandoned — the original app.json error stays.
	s3 := testServerForInstall(t)
	z = buildZipBytes(t, map[string][]byte{
		"mpv.tar.gz": appTar,
		"README.md":  []byte("# mpv"),
	})
	rec = httptest.NewRecorder()
	s3.installUpload(rec, z, map[string]string{}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), manifestFileName) {
		t.Fatalf("multi-entry zip: status %d body %s, want the app.json refusal", rec.Code, rec.Body.String())
	}
}
