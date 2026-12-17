package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSubstitutePlaceholders(t *testing.T) {
	got := substitutePlaceholders("-host {host} -port {port}", 8145, "127.0.0.1")
	if got != "-host 127.0.0.1 -port 8145" {
		t.Errorf("got %q", got)
	}
	if got := substitutePlaceholders("no placeholders", 1, "h"); got != "no placeholders" {
		t.Errorf("got %q", got)
	}
}

func TestBindHostFor(t *testing.T) {
	if got := bindHostFor(&App{Network: false}); got != "127.0.0.1" {
		t.Errorf("loopback default broken: %q", got)
	}
	if got := bindHostFor(&App{Network: true}); got != "0.0.0.0" {
		t.Errorf("opt-in LAN share broken: %q", got)
	}
}

func TestChildEnvContract(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir(), Port: 9090}}
	a := &App{ID: "alpha", Port: 8123, Network: false}
	env := map[string]string{}
	for _, kv := range s.childEnv(a, "tok123") {
		i := strings.Index(kv, "=")
		env[kv[:i]] = kv[i+1:]
	}
	want := map[string]string{
		"PORT":                 "8123",
		"APPDECK_PORT":         "8123",
		"APPDECK_HOST":         "127.0.0.1",
		"APPDECK_APP_ID":       "alpha",
		"APPDECK_TOKEN":        "tok123",
		"APPDECK_LAUNCHER_URL": "http://127.0.0.1:9090",
	}
	for k, v := range want {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
	if !strings.HasPrefix(env["APPDECK_DATA"], filepath.Join(s.cfg.DataDir, "appdata", "alpha")) {
		t.Errorf("APPDECK_DATA = %q, want the per-app data dir", env["APPDECK_DATA"])
	}
	if _, set := env["APPDECK_NETWORK"]; set {
		t.Error("APPDECK_NETWORK must be absent when Wi-Fi sharing is off")
	}
}

func TestChildEnvNetworkOn(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	env := map[string]string{}
	for _, kv := range s.childEnv(&App{ID: "x", Port: 1, Network: true, Env: map[string]string{
		"MYAPP_BIND": "{host}:{port}",
	}}, "") {
		i := strings.Index(kv, "=")
		env[kv[:i]] = kv[i+1:]
	}
	if env["APPDECK_HOST"] != "0.0.0.0" || env["APPDECK_NETWORK"] != "1" {
		t.Errorf("LAN share env wrong: host=%q network=%q", env["APPDECK_HOST"], env["APPDECK_NETWORK"])
	}
	if env["APPDECK_TOKEN"] != "" {
		t.Error("no token must be injected when none is generated")
	}
	if env["MYAPP_BIND"] != "0.0.0.0:1" {
		t.Errorf("app env placeholder substitution broken: %q", env["MYAPP_BIND"])
	}
}

func TestNewToken(t *testing.T) {
	a, b := newToken(), newToken()
	if a == b || len(a) != 64 {
		t.Errorf("tokens must be 64 hex chars and unique: %q vs %q", a, b)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	if _, exists, err := s.readAppSettings("app"); err != nil || exists {
		t.Fatalf("empty store read: exists=%v err=%v", exists, err)
	}
	if err := s.writeAppSettings("app", []byte(`{"theme":"dark"}`)); err != nil {
		t.Fatalf("write: %v", err)
	}
	doc, exists, err := s.readAppSettings("app")
	if err != nil || !exists || string(doc) != `{"theme":"dark"}` {
		t.Fatalf("round trip: exists=%v doc=%s err=%v", exists, doc, err)
	}
	if err := s.writeAppSettings("app", []byte("{not json")); err == nil {
		t.Fatal("invalid JSON must be rejected")
	}
}

func TestAppCommandSubstitutesPlaceholders(t *testing.T) {
	s := &Server{cfg: Config{Root: t.TempDir()}}
	// cmd path: the shell string carries both placeholders.
	cmd, err := s.appCommand(&App{ID: "x", Port: 8123, Cmd: "serve {host} --port {port}"})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(cmd.Args, " ")
	if !strings.Contains(joined, "127.0.0.1") || !strings.Contains(joined, "8123") {
		t.Errorf("cmd substitution broken: %q", joined)
	}
	// LAN-shared apps substitute the wide host.
	cmd, err = s.appCommand(&App{ID: "x", Port: 8123, Network: true, Cmd: "bind {host}"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(cmd.Args, " "), "0.0.0.0") {
		t.Errorf("LAN host substitution broken: %q", strings.Join(cmd.Args, " "))
	}
}

func TestHostAllowedName(t *testing.T) {
	// The old helper prefix-matched the string, so "127.0.0.1.attacker.tld"
	// passed as loopback. The guard now compares the parsed host against the
	// names this machine actually owns.
	for host, want := range map[string]bool{
		"127.0.0.1:9090":            true,
		"[::1]:9090":                true,
		"127.0.0.1":                 true,
		"localhost:9090":            true,
		"LOCALHOST:9090":            true,
		"":                          true, // HTTP/1.0: no Host to rebind
		"203.0.113.9:9090":          false,
		"evil.example:80":           false,
		"127.0.0.1.attacker.tld:80": false,
	} {
		if got := hostAllowedName(host); got != want {
			t.Errorf("hostAllowedName(%q) = %v, want %v", host, got, want)
		}
	}
	if got := normalizeHost("[fe80::1%25en0]:9090"); got != "fe80::1" {
		t.Errorf("normalizeHost zone/bracket handling = %q, want fe80::1", got)
	}
	if got := normalizeHost("MacBook.local."); got != "macbook.local" {
		t.Errorf("normalizeHost trailing dot = %q, want macbook.local", got)
	}
}

func TestValidAppID(t *testing.T) {
	for id, want := range map[string]bool{
		"a": true, "my-app": true, "app-2": true, "0app": true,
		"app-": true, // trailing dash fits the documented pattern
		"":     false, "-app": false, "App": false, "my_app": false,
		strings.Repeat("a", 64): false, strings.Repeat("a", 63): true,
	} {
		if got := validAppID(id); got != want {
			t.Errorf("validAppID(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestSingleRootFolder(t *testing.T) {
	// Decision table over entry names directly (no archive needed).
	if prefix, ok := singleRootFolderNames([]string{"a/x", "a/y", "a/z/"}); !ok || prefix != "a" {
		t.Errorf("single wrapper folder: prefix=%q ok=%v", prefix, ok)
	}
	if _, ok := singleRootFolderNames([]string{"a/x", "b/y"}); ok {
		t.Error("two root folders must not count as one wrapper")
	}
	if _, ok := singleRootFolderNames([]string{"loose.txt", "a/x"}); ok {
		t.Error("a file at the root means no wrapping folder")
	}
	if _, ok := singleRootFolderNames([]string{"a/x", ".hidden/y"}); ok {
		t.Error("a hidden root folder must not count as a wrapper")
	}
	if _, ok := singleRootFolderNames(nil); ok {
		t.Error("empty archive must report no wrapper")
	}
}

func TestManifestRelPath(t *testing.T) {
	sep := string(filepath.Separator)
	for in, want := range map[string]string{
		"bin/app.exe": "bin" + sep + "app.exe",
		"app":         "app",
	} {
		got, err := manifestRelPath(in)
		if err != nil || got != want {
			t.Errorf("manifestRelPath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	// Backslash input is normalized per-platform (a literal backslash is a
	// legal file-name character on unix, but manifests mean windows paths).
	got, err := manifestRelPath("a\\b")
	if err != nil {
		t.Fatalf("backslash path rejected: %v", err)
	}
	if got != filepath.Join("a", "b") && got != filepath.Join("a\\b") {
		t.Errorf("backslash normalization: %q", got)
	}
	for _, bad := range []string{"", "   ", "..", "../evil", "a/../../evil"} {
		if _, err := manifestRelPath(bad); err == nil {
			t.Errorf("manifestRelPath(%q) must fail", bad)
		}
	}
	// Absolute paths are rejected per-platform rules: "/abs" is absolute on
	// unix; a drive path is rejected everywhere by the drive-letter guard.
	if _, err := manifestRelPath("C:\\abs"); err == nil {
		t.Error("drive-letter path must fail")
	}
	if runtime.GOOS != "windows" {
		if _, err := manifestRelPath("/abs"); err == nil {
			t.Error("unix absolute path must fail")
		}
	}
}

func TestSniffBinaryKind(t *testing.T) {
	goServer := []byte("junk\x00main.http.ListenAndServe\x00more junk padding to pass the minimum")
	if got := sniffBinaryKind(goServer); got != "web" {
		t.Errorf("Go server binary sniffed as %q, want web", got)
	}
	rustServer := []byte("\xCF\xFA\xED\xFE payload axum-router symbols")
	if got := sniffBinaryKind(rustServer); got != "web" {
		t.Errorf("Rust server binary sniffed as %q, want web", got)
	}
	plain := []byte("\xCF\xFA\xED\xFE a plain GUI binary with no server markers at all")
	if got := sniffBinaryKind(plain); got != "desktop" {
		t.Errorf("GUI binary sniffed as %q, want desktop", got)
	}
}

func TestUsageTextExit(t *testing.T) {
	yes := []string{
		// mpv's actual no-file shape: banner, then the usage block
		"mpv v0.41.0-dev Copyright ...\nUsage:   mpv [options] [url|path/]filename\n\n" +
			"Basic options:\n --start=<time>    seek to given position\n --fs              fullscreen playback\n",
		// an argparse-style error that also carries the real reason
		"error: unknown flag --frobnicate\nusage: prog [options]\n  --mode one of a,b\n",
		// usage beyond the 4096-byte window still counts (the tail is what ships)
		strings.Repeat("banner\n", 1000) + "Usage: mpv [options]\n --fs fullscreen\n",
	}
	for _, in := range yes {
		if !usageTextExit(in) {
			t.Errorf("usageTextExit(tail %q) = false, want true", lastN(in, 60))
		}
	}
	no := []string{
		"",
		"listen tcp 127.0.0.1:8123: bind: address already in use\n",
		"panic: runtime error: index out of range\n",
		"usage: prog [options]\n", // no flag listed — not certain enough to hint
	}
	for _, in := range no {
		if usageTextExit(in) {
			t.Errorf("usageTextExit(%q) = true, want false", lastN(in, 60))
		}
	}
}

// A CLI-first player imported bare (mpv on Windows is the reported case)
// starts with no arguments, answers with its usage block and exits — the
// card's error must name the missing-arguments fix instead of surfacing the
// usage tail as if it were a crash.
func TestStartDesktopAppUsageExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture is a sh script; the hint logic itself is platform-independent")
	}
	dir := t.TempDir()
	data := t.TempDir()
	s := &Server{cfg: Config{
		DataDir:   data,
		Root:      dir,
		StateFile: filepath.Join(data, "state.json"),
		LogDir:    filepath.Join(data, "logs"),
	}}
	writeApp := func(name, body string) *App {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
		return &App{ID: slugify(name), Name: name, Dir: dir, Binary: name, Desktop: true}
	}

	a := writeApp("usageplayer", `echo "mpv v0.41.0 Copyright ..."; echo "Usage:   mpv [options] [url|path/]filename"; echo " --fs              fullscreen playback"; exit 2`)
	resp := s.startDesktopApp(a)
	if resp.OK {
		t.Fatalf("a usage-printing exit must fail the start: %+v", resp)
	}
	if !strings.Contains(resp.Error, "usage text") || !strings.Contains(resp.Error, `app.json "args"`) {
		t.Errorf("error must name the missing-arguments fix, got %q", resp.Error)
	}

	b := writeApp("crashy", `echo "panic: runtime error: index out of range" >&2; exit 1`)
	resp = s.startDesktopApp(b)
	if resp.OK {
		t.Fatalf("a crashing app must fail the start: %+v", resp)
	}
	if !strings.Contains(resp.Error, "index out of range") || strings.Contains(resp.Error, "usage text") {
		t.Errorf("a real error must surface its output without the usage hint, got %q", resp.Error)
	}
}
