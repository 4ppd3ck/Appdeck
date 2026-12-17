//go:build darwin

package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestWrapSandboxDarwinRewritesArgv(t *testing.T) {
	dir := t.TempDir()
	s := &Server{cfg: Config{DataDir: dir}}
	a := &App{ID: "alpha", Name: "Alpha", Sandbox: true}
	cmd := exec.Command("/Apps/alpha/alpha-bin", "-port", "24501")
	if err := s.wrapSandbox(a, cmd); err != nil {
		t.Fatal(err)
	}
	if cmd.Path != "/usr/bin/sandbox-exec" {
		t.Errorf("path = %s, want sandbox-exec", cmd.Path)
	}
	if len(cmd.Args) < 4 || cmd.Args[0] != "sandbox-exec" || cmd.Args[1] != "-f" {
		t.Errorf("argv = %v", cmd.Args)
	}
	// The original command survived as the tail: [sandbox-exec, -f, profile,
	// <binary>, <args…>].
	if len(cmd.Args) < 5 || cmd.Args[3] != "/Apps/alpha/alpha-bin" || cmd.Args[4] != "-port" {
		t.Errorf("original command lost: %v", cmd.Args)
	}
	// The profile file exists, is launcher-owned and carries the fence.
	profile := cmd.Args[2]
	data, err := os.ReadFile(profile)
	if err != nil || !strings.Contains(string(data), "(deny default)") {
		t.Errorf("profile unreadable or wrong: %v", err)
	}
	if !strings.HasPrefix(profile, dir) {
		t.Errorf("profile must live under the data dir, got %s", profile)
	}
	if want := `(subpath "` + s.effectiveAppDataDir(a) + `")`; !strings.Contains(string(data), want) {
		t.Errorf("profile missing the app data fence %s", want)
	}
}
