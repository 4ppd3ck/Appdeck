package main

import (
	"runtime"
	"testing"
)

func TestParseBrewInfo(t *testing.T) {
	fixture := []byte(`{"formulae":[{"name":"imagemagick","desc":"Tools and libraries to read, write, and process image files","versions":{"stable":"7.1.2-34"}}],"casks":[]}`)
	info, ok := parseBrewInfo(fixture)
	if !ok {
		t.Fatal("parseBrewInfo should find the formula")
	}
	if info.Name != "imagemagick" || info.Version != "7.1.2-34" || info.Manager != "Homebrew" {
		t.Fatalf("info = %+v", info)
	}
	if info.Desc == "" {
		t.Error("desc should carry through")
	}
	if _, ok := parseBrewInfo([]byte(`{"formulae":[],"casks":[]}`)); ok {
		t.Error("no formulae → not found")
	}
	if _, ok := parseBrewInfo([]byte(`not json`)); ok {
		t.Error("garbage → not found")
	}
}

func TestParseAptPolicy(t *testing.T) {
	out := `imagemagick:
  Installed: 8:6.9.12-98
  Candidate: 8:6.9.12-98
  Version table:`
	version, installed, found := parseAptPolicy(out)
	if !found || !installed || version != "8:6.9.12-98" {
		t.Fatalf("version=%q installed=%v found=%v", version, installed, found)
	}
	version, installed, found = parseAptPolicy("imagemagick:\n  Installed: (none)\n  Candidate: (none)")
	if found || installed {
		t.Fatalf("(none) candidate → not found, got version=%q found=%v", version, found)
	}
}

func TestPickPrimaryBinary(t *testing.T) {
	if got := pickPrimaryBinary([]string{"convert", "magick", "identify"}, "magick"); got != "magick" {
		t.Errorf("name match = %q, want magick", got)
	}
	if got := pickPrimaryBinary([]string{"convert", "magick", "identify"}, "imagemagick"); got != "magick" {
		t.Errorf("containment = %q, want magick", got)
	}
	if got := pickPrimaryBinary([]string{"rg"}, "ripgrep"); got != "rg" {
		t.Errorf("containment = %q, want rg", got)
	}
	if got := pickPrimaryBinary([]string{"ffmpeg", "ffprobe"}, "movtools"); got != "ffmpeg" {
		t.Errorf("first = %q, want ffmpeg", got)
	}
	if got := pickPrimaryBinary(nil, "solo"); got != "solo" {
		t.Errorf("empty = %q, want the name", got)
	}
}

func TestWritePkgAppManifest(t *testing.T) {
	dir := t.TempDir()
	info := pkgInfo{Manager: "Homebrew", Name: "imagemagick", Version: "7.1.2-34"}
	if err := writePkgAppManifest(dir, "imagemagick", "ImageMagick", info, "magick", "magick/convert/identify"); err != nil {
		t.Fatalf("writePkgAppManifest: %v", err)
	}
	a, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("loadAppManifest: %v", err)
	}
	if !a.Cli || !a.Desktop {
		t.Errorf("cli=%v desktop=%v, want a CLI card on the desktop lifecycle", a.Cli, a.Desktop)
	}
	if a.Cmd != "magick --version" {
		t.Errorf("cmd = %q, want the primary binary smoke test", a.Cmd)
	}
	if a.Version != "7.1.2-34" {
		t.Errorf("version = %q", a.Version)
	}
}

func TestWingetCommandName(t *testing.T) {
	for id, want := range map[string]string{
		"ImageMagick.ImageMagick":    "ImageMagick",
		"Git.Git":                    "Git",
		"Microsoft.VisualStudioCode": "VisualStudioCode",
		"wget":                       "wget",
	} {
		if got := wingetCommandName(id); got != want {
			t.Errorf("wingetCommandName(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestPkgInstallArgvShapes(t *testing.T) {
	if got := pkgInstallArgv("/opt/homebrew/bin/brew", "Homebrew", "wget"); len(got) != 3 || got[0] != "/opt/homebrew/bin/brew" || got[1] != "install" || got[2] != "wget" {
		t.Errorf("brew argv = %v", got)
	}
	if got := pkgInstallArgv("/usr/bin/winget", "winget", "Git.Git"); len(got) == 0 || got[0] != "/usr/bin/winget" || got[1] != "install" {
		t.Errorf("winget argv = %v", got)
	}
	// Off-Linux the bare shape stays unprefixed — the pkexec/sudo prefix is
	// a Linux-install concern living behind the GOOS guard.
	if runtime.GOOS != "linux" {
		if got := pkgInstallArgv("/usr/bin/apt-cache", "apt", "cowsay"); got[0] != "apt-get" || got[1] != "install" {
			t.Errorf("apt argv = %v", got)
		}
	}
}
