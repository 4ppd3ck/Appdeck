package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPrivilegedStartNotes(t *testing.T) {
	if off := privilegedStartNote(false, ""); !strings.Contains(off, "Inherited") {
		t.Errorf("off note = %q, want the Inherited wording on every OS", off)
	}
	var want string
	switch runtime.GOOS {
	case "windows":
		want = "UAC"
	case "linux":
		want = "pkexec"
	default:
		want = "System Settings"
	}
	if on := privilegedStartNote(true, ""); !strings.Contains(on, want) {
		t.Errorf("on note on %s = %q, want it to mention %s", runtime.GOOS, on, want)
	}
	// The privacy class names the pane — on darwin the note quotes it;
	// elsewhere the wording ignores it (admin/root covers every category).
	note := privilegedStartNote(true, "screen")
	if runtime.GOOS == "darwin" {
		if !strings.Contains(note, "Screen Recording") {
			t.Errorf("screen-privacy note = %q, want it to name the pane", note)
		}
	} else if strings.Contains(note, "Screen Recording") {
		t.Errorf("privacy class must not shape the %s note: %q", runtime.GOOS, note)
	}
}

func TestPrivilegedLaunchNote(t *testing.T) {
	note := privilegedLaunchNote("")
	if note == "" {
		t.Fatal("launch note must not be empty")
	}
	var want string
	switch runtime.GOOS {
	case "windows":
		want = "administrator"
	case "linux":
		want = "root"
	default:
		want = "macOS identity"
	}
	if !strings.Contains(note, want) {
		t.Errorf("launch note on %s = %q, want it to mention %s", runtime.GOOS, note, want)
	}
}

func TestAdminLaunchScript(t *testing.T) {
	script := adminLaunchScript(`C:\Apps\X x\tool.exe`, `C:\Apps\X x`,
		[]string{"--port", "8080", "-n", "a b", `q"v`},
		[]string{"PORT=8080", "APPDECK_MSG=it's here", "=bad", "NOEQ"},
		`C:\data\app.log`, `C:\data\app.pid`, true)

	for _, want := range []string{
		// Env: single-quoted values with quote doubling; malformed entries skipped.
		`${env:PORT} = '8080'`,
		`${env:APPDECK_MSG} = 'it''s here'`,
		// Binary as a PS literal, args as pre-quoted Windows tokens (a
		// space-bearing arg must stay one argument after the 5.1 join).
		`-FilePath 'C:\Apps\X x\tool.exe'`,
		`'"-n"','"a b"','"q\"v"'`,
		// Working directory, pidfile, and the elevated-only plumbing.
		`-WorkingDirectory 'C:\Apps\X x' -PassThru -WindowStyle Hidden`,
		`-RedirectStandardOutput 'C:\data\app.log' -RedirectStandardError 'C:\data\app.log.err'`,
		`Set-Content -LiteralPath 'C:\data\app.pid' -Value $p.Id`,
		`$p.WaitForExit()`,
		"could not start the app as administrator",
		// The catch line names the binary so a bad one is identifiable
		// straight from the app log.
		`' (' + 'C:\Apps\X x\tool.exe' + ')'`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "=bad") || strings.Contains(script, "NOEQ") {
		t.Error("malformed env entries must be skipped")
	}

	plain := adminLaunchScript("tool", "", nil, nil, "log", "pid", false)
	if strings.Contains(plain, "-WindowStyle Hidden") {
		t.Error("a desktop (visible) app must not start hidden")
	}
	if strings.Contains(plain, "-ArgumentList") {
		t.Error("no args → no -ArgumentList")
	}
}

func TestWindowsExeProblem(t *testing.T) {
	dir := t.TempDir()
	file := func(name string, content []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, content, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pe := func(machine uint16) []byte {
		b := make([]byte, 0x48)
		copy(b, "MZ")
		binary.LittleEndian.PutUint32(b[0x3c:], 0x40)
		copy(b[0x40:], "PE\x00\x00")
		binary.LittleEndian.PutUint16(b[0x44:], machine)
		return b
	}
	cases := []struct {
		name, file, want string
	}{
		{"linux build", file("elf", append([]byte("\x7fELF"), make([]byte, 32)...)), "Linux"},
		{"macos build", file("macho", append([]byte{0xCF, 0xFA, 0xED, 0xFE}, make([]byte, 32)...)), "macOS"},
		{"script", file("run", []byte("#!/bin/sh\necho hi\n")), "script"},
		{"unextracted zip", file("z", []byte("PK\x03\x04rest")), "zip"},
		{"saved web page", file("dl", []byte("<html>oops</html>")), "web page"},
		{"empty file", file("e", nil), "empty"},
		{"plain text", file("t", []byte("just some text")), "no Windows executable header"},
		{"dos-era stub", file("dos", []byte("MZ\x90\x00\x03\x00")), "no PE header"},
		{"itanium pe", file("ia64", pe(0x0200)), "Itanium"},
	}
	for _, c := range cases {
		if got := windowsExeProblem(c.file); !strings.Contains(got, c.want) {
			t.Errorf("%s: windowsExeProblem = %q, want it to mention %q", c.name, got, c.want)
		}
	}
	// Runnables stay runnable: a .bat launcher whatever its bytes, and a PE
	// this host can run (native or emulated) must never be blocked.
	if got := windowsExeProblem(file("go.bat", []byte("@echo off"))); got != "" {
		t.Errorf("bat launcher: windowsExeProblem = %q, want \"\"", got)
	}
	if runnable := peRunnableOn[runtime.GOARCH]; runnable[0x8664] {
		if got := windowsExeProblem(file("x64.exe", pe(0x8664))); got != "" {
			t.Errorf("x64 pe on %s: windowsExeProblem = %q, want \"\"", runtime.GOARCH, got)
		}
	}
}

func TestWindowsArgToken(t *testing.T) {
	cases := map[string]string{
		"8080":  `"8080"`,
		"a b":   `"a b"`,
		`q"v`:   `"q\"v"`,
		`a\b`:   `"a\b"`,
		`a b\`:  `"a b\\"`,
		`tr\"`:  `"tr\\\""`,
		"":      `""`,
		"plain": `"plain"`,
	}
	for in, want := range cases {
		if got := windowsArgToken(in); got != want {
			t.Errorf("windowsArgToken(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestUACDeclined(t *testing.T) {
	if !uacDeclined("Start-Process : This operation was canceled by the user") {
		t.Error("the UAC-decline message must map to a decline")
	}
	if !uacDeclined("The operation was cancelled by the user") {
		t.Error("British spelling must map too")
	}
	if uacDeclined("Access is denied") || uacDeclined("") {
		t.Error("other failures are not declines")
	}
}

func TestElevatedUnixArgs(t *testing.T) {
	t.Setenv("DISPLAY", ":0")
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")

	env := []string{"PORT=8080", "APPDECK_TOKEN=abc", "WEIRD=a=b=c", "=bad", "NOEQ"}
	got := elevatedUnixArgs(env, "/apps/tool/bin", []string{"--port", "8080"}, "")

	// env(1) leads (pkexec runs no VAR=value assignments), then the own env
	// prefix, forwarded session vars, the binary, and its args.
	want := []string{"/usr/bin/env", "PORT=8080", "APPDECK_TOKEN=abc", "WEIRD=a=b=c",
		"DISPLAY=:0", "XDG_RUNTIME_DIR=/run/user/1000", "/apps/tool/bin", "--port", "8080"}
	if len(got) != len(want) {
		t.Fatalf("argv = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("argv = %q, want %q", got, want)
		}
	}

	// With a working directory the app is exec'd through a cd-shell, still
	// after the env prefix (which keeps the forwarded session vars) and
	// before the binary.
	withDir := elevatedUnixArgs([]string{"PORT=1"}, "/bin/tool", nil, "/apps/tool")
	joined := strings.Join(withDir, " ")
	if !strings.HasPrefix(joined, "/usr/bin/env PORT=1 ") || !strings.Contains(joined, " /bin/sh -c ") {
		t.Errorf("dir mode must start with the env prefix + shell: %q", withDir)
	}
	if !strings.HasSuffix(joined, `sh /apps/tool /bin/tool`) {
		t.Errorf("dir mode must pass the dir as $1 and the binary as the command: %q", withDir)
	}
}
