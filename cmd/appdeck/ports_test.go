package main

import (
	"path/filepath"
	"testing"
)

func TestPortRegistryStableAssignment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ports.json")
	r := newPortRegistry(path)
	app := &App{ID: "alpha", Port: 0}
	r.ensureAssigned(app, app.ID, map[int]bool{9090: true})
	if app.Port < autoPortLo || app.Port > autoPortHi {
		t.Fatalf("assigned port %d outside reserved range %d–%d", app.Port, autoPortLo, autoPortHi)
	}

	// A fresh registry (restart) must hand the same app the same port.
	r2 := newPortRegistry(path)
	app2 := &App{ID: "alpha", Port: 0}
	r2.ensureAssigned(app2, app2.ID, map[int]bool{9090: true})
	if app2.Port != app.Port {
		t.Fatalf("assignment not stable across restarts: %d then %d", app.Port, app2.Port)
	}
}

func TestPortRegistrySkipsTakenAndLauncherPort(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ports.json")
	r := newPortRegistry(path)
	taken := map[int]bool{9090: true, autoPortLo: true, autoPortLo + 1: true}

	apps := []*App{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	for _, a := range apps {
		r.ensureAssigned(a, a.ID, taken)
		taken[a.Port] = true
	}
	seen := map[int]bool{}
	for _, a := range apps {
		if a.Port == 0 || a.Port == 9090 || seen[a.Port] {
			t.Fatalf("bad assignment for %s: port %d", a.ID, a.Port)
		}
		if a.Port == autoPortLo || a.Port == autoPortLo+1 {
			t.Errorf("assigned a taken port to %s: %d", a.ID, a.Port)
		}
		seen[a.Port] = true
	}
}

func TestPortRegistryLeavesDesktopAndExplicitPorts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ports.json")
	r := newPortRegistry(path)
	desktop := &App{ID: "gui", Port: 0, Desktop: true}
	pinned := &App{ID: "web", Port: 8140}
	r.ensureAssigned(desktop, desktop.ID, map[int]bool{})
	r.ensureAssigned(pinned, pinned.ID, map[int]bool{})
	if desktop.Port != 0 || pinned.Port != 8140 {
		t.Errorf("registry must not touch desktop or explicitly pinned ports: %d, %d",
			desktop.Port, pinned.Port)
	}
}

func TestPortRegistryPrune(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ports.json")
	r := newPortRegistry(path)
	app := &App{ID: "gone", Port: 0}
	r.ensureAssigned(app, app.ID, map[int]bool{})
	if app.Port == 0 {
		t.Fatal("setup failed: no assignment made")
	}
	r.prune(map[string]bool{"other": true})
	r2 := newPortRegistry(path)
	if len(r2.data.Assignments) != 0 {
		t.Errorf("pruned assignment should be forgotten, still holds %v", r2.data.Assignments)
	}
}
