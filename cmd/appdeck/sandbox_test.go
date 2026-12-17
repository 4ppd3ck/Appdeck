package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSandboxEnabled(t *testing.T) {
	if sandboxEnabled(&App{Sandbox: true, ServedBy: "launcher"}) {
		t.Error("hosted static pages have no process to sandbox")
	}
	if sandboxEnabled(&App{}) {
		t.Error("default is unsandboxed")
	}
	if !sandboxEnabled(&App{Sandbox: true}) {
		t.Error("manifest sandbox flag lost")
	}
}

func TestDarwinSandboxProfile(t *testing.T) {
	base := darwinSandboxProfile(&App{ID: "a"}, "/Apps/a", "/data/a")
	for _, want := range []string{
		"(deny default)",
		`(subpath "/Apps/a")`,
		`(subpath "/data/a")`,
		`(allow network-bind (local ip "127.0.0.1:*"))`,
		`$HOME`,
	} {
		if want == `$HOME` {
			if home, err := os.UserHomeDir(); err == nil && home != "" && strings.Contains(base, `"`+home+`"`) {
				t.Error("profile must never grant a home directory subpath")
			}
			continue
		}
		if !strings.Contains(base, want) {
			t.Errorf("profile missing %q", want)
		}
	}
	if strings.Contains(base, "(allow network-outbound)\n") {
		t.Error("a permission-less card must not get blanket outbound network")
	}
	wide := darwinSandboxProfile(&App{ID: "a", Permissions: []string{"network"}}, "/Apps/a", "/data/a")
	if !strings.Contains(wide, "(allow network-outbound)\n") {
		t.Error("the network permission must open outbound")
	}
}

func TestLinuxBwrapArgs(t *testing.T) {
	// A portless desktop app with no permissions runs fully offline.
	offline := linuxBwrapArgs(&App{ID: "a", Desktop: true}, "/Apps/a", "/data/a")
	if !contains(offline, "--unshare-net") {
		t.Errorf("offline desktop app missing --unshare-net: %v", offline)
	}
	// A web app must keep its loopback listener reachable.
	web := linuxBwrapArgs(&App{ID: "a", Port: 24501}, "/Apps/a", "/data/a")
	if contains(web, "--unshare-net") {
		t.Errorf("a web app cannot serve from a net-unshared namespace: %v", web)
	}
	if !contains(web, "--ro-bind") || !contains(web, "/Apps/a") {
		t.Errorf("app folder not bound: %v", web)
	}
	// The data dir is writable, the app folder is not.
	if !bindIsWritable(web, "/data/a") || bindIsWritable(web, "/Apps/a") {
		t.Errorf("bind modes wrong: %v", web)
	}
	// A desktop app with the network permission keeps the net.
	online := linuxBwrapArgs(&App{ID: "a", Desktop: true, Permissions: []string{"network"}}, "/Apps/a", "/data/a")
	if contains(online, "--unshare-net") {
		t.Errorf("declared network must keep the namespace online: %v", online)
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// bindIsWritable reports whether path is bound read-write (a "--bind" pair)
// rather than "--ro-bind".
func bindIsWritable(args []string, path string) bool {
	for i := 0; i+2 < len(args); i++ {
		if args[i] == "--bind" && args[i+2] == path {
			return true
		}
	}
	return false
}

func TestSandboxManifestLoad(t *testing.T) {
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "app.json"),
		[]byte(`{"id":"a","name":"A","cmd":"x","sandbox":true,"permissions":["network"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := loadAppManifest(d)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Sandbox || len(a.Permissions) != 1 {
		t.Errorf("sandbox=%v perms=%v", a.Sandbox, a.Permissions)
	}
}
