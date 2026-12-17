package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// imageMagickAssets are the real filenames of ImageMagick's 7.1.2-34 release
// (minus the cdx.json sidecars): Windows portable 7z archives and installer
// exes, Linux AppImages — and nothing for macOS, which is exactly why this
// repository motivated the prebuilt path.
func imageMagickAssets() []releaseAsset {
	names := []string{
		"ImageMagick-7.1.2-34-clang-x86_64.AppImage",
		"ImageMagick-7.1.2-34-gcc-x86_64.AppImage",
		"ImageMagick-7.1.2-34-portable-Q16-arm64.7z",
		"ImageMagick-7.1.2-34-portable-Q16-HDRI-arm64.7z",
		"ImageMagick-7.1.2-34-portable-Q16-HDRI-x64.7z",
		"ImageMagick-7.1.2-34-portable-Q16-HDRI-x86.7z",
		"ImageMagick-7.1.2-34-portable-Q16-x64.7z",
		"ImageMagick-7.1.2-34-portable-Q16-x86.7z",
		"ImageMagick-7.1.2-34-portable-Q8-arm64.7z",
		"ImageMagick-7.1.2-34-portable-Q8-x64.7z",
		"ImageMagick-7.1.2-34-Q16-arm64-dll.exe",
		"ImageMagick-7.1.2-34-Q16-arm64-static.exe",
		"ImageMagick-7.1.2-34-Q16-x64-dll.exe",
		"ImageMagick-7.1.2-34-Q16-x64-static.exe",
		"ImageMagick-7.1.2-34-Q16-x64-dll.cdx.json",
	}
	var assets []releaseAsset
	for i, n := range names {
		assets = append(assets, releaseAsset{Name: n, Size: int64(1 << 20 * (i + 1))})
	}
	return assets
}

func namesOf(assets []releaseAsset) string {
	var parts []string
	for _, a := range assets {
		parts = append(parts, a.Name)
	}
	return strings.Join(parts, ", ")
}

func TestRankReleaseAssetsWindowsX64(t *testing.T) {
	ranked := rankReleaseAssets(imageMagickAssets(), "windows", "amd64")
	if len(ranked) == 0 {
		t.Fatal("no candidates for windows/amd64")
	}
	// The explicitly-windows builds lead: the self-contained static exe is
	// the top pick, the dll-needing build trails it, and the OS-ambiguous
	// portable archives (no windows token in their names) follow as
	// byte-verified fallbacks. Cross-arch and metadata files drop out.
	for _, a := range ranked {
		lower := strings.ToLower(a.Name)
		if strings.Contains(lower, "arm64") || strings.Contains(lower, "q16-x86") || strings.Contains(lower, "hdri-x86") {
			t.Errorf("wrong-arch asset kept: %s", a.Name)
		}
		if strings.Contains(lower, "appimage") {
			t.Errorf("linux asset kept on windows: %s", a.Name)
		}
		if strings.HasSuffix(lower, ".cdx.json") {
			t.Errorf("metadata asset kept: %s", a.Name)
		}
	}
	// The explicitly-windows builds lead: the self-contained static exe is
	// the top pick, the dll-needing build trails it, and the OS-ambiguous
	// portable archives (no windows token in their names) follow as
	// byte-verified fallbacks.
	if !strings.Contains(ranked[0].Name, "Q16-x64-static.exe") {
		t.Errorf("top pick = %q, want the static windows exe", ranked[0].Name)
	}
	staticAt, dllAt, portableAt := -1, -1, -1
	for i, a := range ranked {
		switch {
		case strings.Contains(a.Name, "Q16-x64-static.exe"):
			staticAt = i
		case strings.Contains(a.Name, "Q16-x64-dll.exe"):
			dllAt = i
		case strings.Contains(a.Name, "portable-Q16-x64.7z"):
			portableAt = i
		}
	}
	if staticAt == -1 || dllAt == -1 || portableAt == -1 {
		t.Fatalf("expected static, dll and portable variants; got %s", namesOf(ranked))
	}
	if dllAt < staticAt || portableAt < staticAt {
		t.Errorf("ordering off (static=%d dll=%d portable=%d): %s", staticAt, dllAt, portableAt, namesOf(ranked))
	}
}

func TestRankReleaseAssetsLinuxAmd64(t *testing.T) {
	ranked := rankReleaseAssets(imageMagickAssets(), "linux", "amd64")
	if len(ranked) == 0 {
		t.Fatal("no candidates for linux/amd64")
	}
	if !strings.Contains(ranked[0].Name, "AppImage") {
		t.Errorf("top pick = %q, want an AppImage", ranked[0].Name)
	}
	for _, a := range ranked {
		if strings.HasSuffix(strings.ToLower(a.Name), ".exe") {
			t.Errorf("windows-declared asset kept on linux: %s", a.Name)
		}
	}
}

func TestRankReleaseAssetsDarwinArm64Empty(t *testing.T) {
	// ImageMagick ships nothing for macOS: no candidate may carry a real
	// platform statement. What survives are the OS-ambiguous archives
	// (rank 3), which install-time byte verification then rejects — the
	// import falls through to source with the releases-page hint.
	ranked := rankReleaseAssets(imageMagickAssets(), "darwin", "arm64")
	for _, a := range ranked {
		if kind := assetOSKind(strings.ToLower(a.Name)); kind != "" {
			t.Errorf("asset %s declares %q on darwin; only ambiguous files may remain", a.Name, kind)
		}
	}
}

func TestRankReleaseAssetsGenericRules(t *testing.T) {
	assets := []releaseAsset{
		{Name: "app-1.0-macos-arm64.tar.gz"},        // strict match
		{Name: "app-1.0-macos.tar.gz"},              // OS-only
		{Name: "app-1.0-linux-x64.tar.gz"},          // wrong OS
		{Name: "app-1.0-win32-setup.exe"},           // installer
		{Name: "app-1.0-source.tar.gz"},             // source
		{Name: "app-1.0-checksums.txt"},             // metadata
		{Name: "app-1.0-x64.msi"},                   // installer package
		{Name: "app-1.0-windows-x64.zip", Size: 10}, // ambiguous-name cousin
		{Name: "bundle.tar.xz"},                     // no OS statement at all
	}
	ranked := rankReleaseAssets(assets, "darwin", "arm64")
	if len(ranked) == 0 {
		t.Fatal("no candidates for darwin/arm64")
	}
	if ranked[0].Name != "app-1.0-macos-arm64.tar.gz" {
		t.Errorf("top = %q, want the strict macos/arm64 match", ranked[0].Name)
	}
	got := namesOf(ranked)
	for _, banned := range []string{"linux", "setup", "source", "checksums", ".msi"} {
		if strings.Contains(got, banned) {
			t.Errorf("rejected asset kept (%s): %s", banned, got)
		}
	}
}

// aniCe motivated the list-form reply: every release it publishes is a
// prerelease, so /releases/latest 404s and the fallback reads the listing —
// which GitHub answers with an array, not the object /releases/latest
// returns. Its two assets are a mac zip (the installable one) and an
// Android apk (unrankable by OS token, kept only as an ambiguous fallback).
func aniCeAssets() []releaseAsset {
	return []releaseAsset{
		{Name: "aniCe-android.apk", URL: "https://github.com/anisharyal09/aniCe/releases/download/v0.9.0-beta.3/aniCe-android.apk", Size: 30_900_000},
		{Name: "aniCe-mac.zip", URL: "https://github.com/anisharyal09/aniCe/releases/download/v0.9.0-beta.3/aniCe-mac.zip", Size: 6_100_000},
	}
}

func TestParseGitHubReleaseReplyList(t *testing.T) {
	// The shape ghAPIRelease's prerelease fallback meets: an array of
	// releases, newest first, each carrying assets.
	body := []byte(`[
		{"tag_name": "v0.9.0-beta.3", "prerelease": true,
		 "assets": [
		   {"name": "aniCe-android.apk", "browser_download_url": "https://github.com/anisharyal09/aniCe/releases/download/v0.9.0-beta.3/aniCe-android.apk", "size": 30900000},
		   {"name": "aniCe-mac.zip", "browser_download_url": "https://github.com/anisharyal09/aniCe/releases/download/v0.9.0-beta.3/aniCe-mac.zip", "size": 6100000}
		 ]},
		{"tag_name": "v0.9.0-beta.2", "prerelease": true, "assets": []}
	]`)
	info, err := parseGitHubReleaseReply(body)
	if err != nil {
		t.Fatalf("parseGitHubReleaseReply: %v", err)
	}
	if info.Tag != "v0.9.0-beta.3" || len(info.Assets) != 2 {
		t.Fatalf("tag=%q assets=%d, want v0.9.0-beta.3 and 2 assets", info.Tag, len(info.Assets))
	}
	if info.Assets[0].URL != "https://github.com/anisharyal09/aniCe/releases/download/v0.9.0-beta.3/aniCe-android.apk" {
		t.Errorf("asset URL = %q", info.Assets[0].URL)
	}
}

func TestParseGitHubReleaseReplyListPicksFirstWithAssets(t *testing.T) {
	// A newest release without downloadable files must not shadow an older
	// one that has them — the list walks down to the first usable release.
	body := []byte(`[
		{"tag_name": "v2.0", "assets": []},
		{"tag_name": "v1.9", "assets": [{"name": "app-linux.zip", "browser_download_url": "https://github.com/x/y/releases/download/v1.9/app-linux.zip"}]}
	]`)
	info, err := parseGitHubReleaseReply(body)
	if err != nil {
		t.Fatalf("parseGitHubReleaseReply: %v", err)
	}
	if info.Tag != "v1.9" || len(info.Assets) != 1 {
		t.Fatalf("tag=%q assets=%d, want v1.9 and 1 asset", info.Tag, len(info.Assets))
	}
}

func TestParseGitHubReleaseReplyEmptyAndBroken(t *testing.T) {
	// A release whose asset entries all lack a download URL is as useless as
	// no release at all (the same verdict the single-object form gives) —
	// and asset entries without a URL drop out instead of poisoning the
	// install when a usable one stands beside them.
	body := []byte(`[
		{"tag_name": "v1.0", "assets": [{"name": "app.zip"}]}
	]`)
	if _, err := parseGitHubReleaseReply(body); !errors.Is(err, errGitHubNotFound) {
		t.Errorf("all-unusable list: err = %v, want errGitHubNotFound", err)
	}
	mixed := []byte(`[
		{"tag_name": "v1.0", "assets": [{"name": "app.zip"}, {"name": "real.zip", "browser_download_url": "https://github.com/x/y/releases/download/v1.0/real.zip"}]}
	]`)
	info, err := parseGitHubReleaseReply(mixed)
	if err != nil {
		t.Fatalf("mixed list: %v", err)
	}
	if len(info.Assets) != 1 || info.Assets[0].Name != "real.zip" {
		t.Errorf("assets = %v, want only real.zip", info.Assets)
	}
	if _, err := parseGitHubReleaseReply([]byte(`not json at all`)); err == nil {
		t.Error("garbage payload parsed without error")
	}
}

func TestParseGitHubReleaseReplyObject(t *testing.T) {
	// /releases/latest and /releases/tags/… answer with one object — the
	// shape that must keep parsing exactly as before.
	body := []byte(`{"tag_name": "v1.2", "assets": [{"name": "app-mac.zip", "browser_download_url": "https://github.com/x/y/releases/download/v1.2/app-mac.zip"}]}`)
	info, err := parseGitHubReleaseReply(body)
	if err != nil {
		t.Fatalf("parseGitHubReleaseReply: %v", err)
	}
	if info.Tag != "v1.2" || len(info.Assets) != 1 {
		t.Fatalf("tag=%q assets=%d, want v1.2 and 1 asset", info.Tag, len(info.Assets))
	}
}

func TestRankReleaseAssetsAniCeDarwinArm64(t *testing.T) {
	// The mac zip declares its OS (rank 2, archive boost) and must lead; the
	// apk carries no recognizable OS word and only trails as an ambiguous
	// fallback that byte verification would reject.
	ranked := rankReleaseAssets(aniCeAssets(), "darwin", "arm64")
	if len(ranked) != 2 {
		t.Fatalf("kept %d assets, want 2: %s", len(ranked), namesOf(ranked))
	}
	if ranked[0].Name != "aniCe-mac.zip" {
		t.Errorf("top pick = %q, want aniCe-mac.zip", ranked[0].Name)
	}
}

// Convrt's release zip motivated releaseRootPrefix: its single root folder
// IS the .app bundle (Convrt.app/Contents/…), and stripping that root landed
// a naked Contents/ tree — the app still launched but macOS no longer saw a
// bundle, and the 🔗 expose flow had nothing to link.
func TestReleaseRootPrefix(t *testing.T) {
	bundle := []archiveHeader{
		{name: "Convrt.app/", mode: os.ModeDir},
		{name: "Convrt.app/Contents/MacOS/Convrt", size: 4769888, mode: 0o755},
		{name: "Convrt.app/Contents/Info.plist", size: 2108, mode: 0o644},
	}
	if got := releaseRootPrefix(bundle); got != "" {
		t.Errorf("a .app root must extract whole, got strip prefix %q", got)
	}
	wrapped := []archiveHeader{
		{name: "Convrt-macOS/Convrt.app/Contents/MacOS/Convrt", size: 4769888, mode: 0o755},
	}
	if got := releaseRootPrefix(wrapped); got != "Convrt-macOS" {
		t.Errorf("wrapper folder strip = %q, want Convrt-macOS", got)
	}
	loose := []archiveHeader{{name: "tool-linux-amd64", size: 1 << 20, mode: 0o755}}
	if got := releaseRootPrefix(loose); got != "" {
		t.Errorf("no wrapping folder: strip prefix = %q, want \"\"", got)
	}
}

// machoMagic returns bytes a darwin release binary starts with, padded past
// findRunnableBinary's 4 KB floor.
func machoMagic(size int) []byte {
	b := make([]byte, size)
	copy(b, []byte{0xcf, 0xfa, 0xed, 0xfe}) // MH_MAGIC_64
	return b
}

func TestFindRunnableBinaryDarwin(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("darwin ranking")
	}
	write := func(t *testing.T, files map[string]int) string {
		t.Helper()
		dest := t.TempDir()
		for path, size := range files {
			full := filepath.Join(dest, filepath.FromSlash(path))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, machoMagic(size), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return dest
	}
	t.Run("bundle program beats a bigger helper dylib", func(t *testing.T) {
		dest := write(t, map[string]int{
			"App.app/libfat.dylib":               1 << 20,
			"App.app/Contents/MacOS/App":         1 << 18,
			"App.app/Contents/Resources/bin.car": 1 << 20, // not Mach-O: never runnable
		})
		bin, err := findRunnableBinary(dest)
		if err != nil {
			t.Fatalf("findRunnableBinary: %v", err)
		}
		if bin != "App.app/Contents/MacOS/App" {
			t.Errorf("pick = %q, want the bundle program over the bigger dylib", bin)
		}
	})
	t.Run("bundle program beats a shallower bare binary", func(t *testing.T) {
		dest := write(t, map[string]int{
			"cli":                        1 << 20,
			"App.app/Contents/MacOS/App": 1 << 18,
		})
		bin, err := findRunnableBinary(dest)
		if err != nil {
			t.Fatalf("findRunnableBinary: %v", err)
		}
		if bin != "App.app/Contents/MacOS/App" {
			t.Errorf("pick = %q, want the bundle program (the tar path's rule)", bin)
		}
	})
	t.Run("bare binary alone still wraps", func(t *testing.T) {
		dest := write(t, map[string]int{"tool-darwin": 1 << 16})
		bin, err := findRunnableBinary(dest)
		if err != nil {
			t.Fatalf("findRunnableBinary: %v", err)
		}
		if bin != "tool-darwin" {
			t.Errorf("pick = %q, want tool-darwin", bin)
		}
	})
}

func TestParseExpandedAssets(t *testing.T) {
	page := `
		<div class="Box Box--condensed">
		  <include-fragment waiting>
		  <a href="/imagemagick/imagemagick/releases/download/7.1.2-34/ImageMagick-7.1.2-34-portable-Q16-x64.7z">x</a>
		  <a href="/imagemagick/imagemagick/releases/download/7.1.2-34/ImageMagick%20HDRI.7z">x</a>
		  <a href="/imagemagick/imagemagick/releases/download/7.1.2-34/ImageMagick-7.1.2-34-portable-Q16-x64.7z">dup</a>
		  <a href="/imagemagick/imagemagick/releases/tag/7.1.2-34">not a download</a>
		  <a href="/somebody/else/releases/download/1.0/other.7z">other repo</a>
		</div>`
	info, err := parseExpandedAssets([]byte(page), "imagemagick", "imagemagick", "7.1.2-34")
	if err != nil {
		t.Fatalf("parseExpandedAssets: %v", err)
	}
	if info.Tag != "7.1.2-34" || len(info.Assets) != 2 {
		t.Fatalf("tag=%q assets=%d, want 7.1.2-34 and 2 assets", info.Tag, len(info.Assets))
	}
	if info.Assets[0].URL != "https://github.com/imagemagick/imagemagick/releases/download/7.1.2-34/ImageMagick-7.1.2-34-portable-Q16-x64.7z" {
		t.Errorf("asset URL = %q", info.Assets[0].URL)
	}
	if info.Assets[1].Name != "ImageMagick HDRI.7z" {
		t.Errorf("escaped name = %q, want %q", info.Assets[1].Name, "ImageMagick HDRI.7z")
	}
}

func TestParseGitURLCarriesOwnerRepo(t *testing.T) {
	src, ok := parseGitURL("https://github.com/imagemagick/imagemagick")
	if !ok {
		t.Fatal("expected a match")
	}
	if src.host != "github.com" || src.owner != "imagemagick" || src.repo != "imagemagick" {
		t.Errorf("host/owner/repo = %q/%q/%q", src.host, src.owner, src.repo)
	}
	tree, ok := parseGitURL("https://github.com/4ppd3ck/Apps/tree/main/Sentinel")
	if !ok || tree.owner != "4ppd3ck" || tree.repo != "Apps" {
		t.Errorf("tree URL owner/repo = %q/%q (ok=%v)", tree.owner, tree.repo, ok)
	}
	if src, ok := parseGitURL("https://example.com/foo/bar.git"); !ok || src.owner != "" {
		t.Errorf("non-github host should carry no owner, got %+v", src)
	}
}

// GymMane's self-host release motivated sniffReleaseArchiveKind: a Dart AOT
// server (gymmane-server) that carries none of the Go/Rust web markers plus
// the built Flutter frontend in web/ beside it. The tree shape is the only
// signal that shape ever gives.
func TestSniffReleaseArchiveKind(t *testing.T) {
	write := func(t *testing.T, files map[string]string) string {
		t.Helper()
		dest := t.TempDir()
		for path, body := range files {
			full := filepath.Join(dest, filepath.FromSlash(path))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return dest
	}
	cases := []struct {
		name  string
		files map[string]string
		bin   string
		want  string
	}{
		{
			name:  "Dart AOT server with the Flutter web build beside it (GymMane shape)",
			files: map[string]string{"gymmane-server": "\x00magic dart aot\x00", "web/index.html": "<!DOCTYPE html>", "web/main.dart.js": "// js"},
			bin:   "gymmane-server",
			want:  "web/index.html ships beside the server",
		},
		{
			name:  "Go server: markers in the binary itself",
			files: map[string]string{"server": "plain payload net/http ListenAndServe payload"},
			bin:   "server",
			want:  "the binary carries web-server markers",
		},
		{
			name:  "frontend under public/ instead of web/",
			files: map[string]string{"app-bin": "\x00\x01\x02", "public/index.html": "<html>"},
			bin:   "app-bin",
			want:  "public/index.html ships beside the server",
		},
		{
			name:  "plain CLI: no markers, no bundled frontend",
			files: map[string]string{"wordcraft-cli": "just a cli"},
			bin:   "wordcraft-cli",
			want:  "",
		},
		{
			name:  "web/ folder without an index.html is not a frontend",
			files: map[string]string{"tool": "cli", "web/notes.txt": "not a build"},
			bin:   "tool",
			want:  "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dest := write(t, tc.files)
			if got := sniffReleaseArchiveKind(dest, tc.bin); got != tc.want {
				t.Errorf("sniffReleaseArchiveKind = %q, want %q", got, tc.want)
			}
		})
	}
}
