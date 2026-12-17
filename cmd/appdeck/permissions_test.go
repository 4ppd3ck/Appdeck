package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestPendingPermissions(t *testing.T) {
	dir := t.TempDir()
	s := &Server{cfg: Config{DataDir: dir}}
	s.permGrants = map[string]permGrant{}
	s.permOnce = map[string][]string{}

	if got := s.pendingPermissions(&App{ID: "a"}); got != nil {
		t.Errorf("undeclared app must not gate: %v", got)
	}
	a := &App{ID: "alpha", Permissions: []string{"network", "fs-read"}}
	if got := s.pendingPermissions(a); len(got) != 2 {
		t.Errorf("declared app must gate on both: %v", got)
	}
	// A persisted grant covering one halves the list.
	s.permGrants["alpha"] = permGrant{Allowed: []string{"network"}}
	got := s.pendingPermissions(a)
	if len(got) != 1 || got[0] != "fs-read" {
		t.Errorf("partial grant wrong: %v", got)
	}
	// A session grant covers the rest.
	s.permOnce["alpha"] = []string{"fs-read"}
	if got := s.pendingPermissions(a); got != nil {
		t.Errorf("once grant must clear the gate: %v", got)
	}
	// The deck-wide opt-out answers for every card.
	os.WriteFile(filepath.Join(dir, "launcher.json"), []byte(`{"skipPermissionPrompts":true}`), 0o644)
	s.permOnce = map[string][]string{}
	if got := s.pendingPermissions(a); got != nil {
		t.Errorf("opt-out must auto-grant: %v", got)
	}
}

func TestGrantPermissionsPersistence(t *testing.T) {
	dir := t.TempDir()
	s := &Server{cfg: Config{DataDir: dir}}
	s.permGrants = loadPermGrants(s.permissionsPath())
	s.permOnce = map[string][]string{}

	if err := s.grantPermissions("alpha", []string{"network", "quantum", "exec"}, "always"); err != nil {
		t.Fatal(err)
	}
	// Unknown names dropped, the rest persisted.
	if g := s.permGrants["alpha"]; len(g.Allowed) != 2 {
		t.Errorf("grants = %+v, want network+exec", g)
	}
	// A fresh Server reads the same verdict.
	s2 := &Server{cfg: Config{DataDir: dir}}
	s2.permGrants = loadPermGrants(s2.permissionsPath())
	s2.permOnce = map[string][]string{}
	a := &App{ID: "alpha", Permissions: []string{"network", "exec", "fs-read"}}
	if got := s2.pendingPermissions(a); len(got) != 1 || got[0] != "fs-read" {
		t.Errorf("persistence lost: %v", got)
	}
	// "once" never lands on disk.
	if err := s.grantPermissions("beta", []string{"lan"}, "once"); err != nil {
		t.Fatal(err)
	}
	if _, exists := loadPermGrants(s.permissionsPath())["beta"]; exists {
		t.Error("a once grant must not persist")
	}
}

func TestPermissionsRoute(t *testing.T) {
	dir := t.TempDir()
	a := &App{ID: "alpha", Name: "Alpha", Permissions: []string{"network"}}
	s := &Server{cfg: Config{DataDir: dir}}
	s.apps = []*App{a}
	s.byID = map[string]*App{"alpha": a}
	s.permGrants = map[string]permGrant{}
	s.permOnce = map[string][]string{}

	body, _ := json.Marshal(map[string]any{"id": "alpha", "allow": []string{"network"}, "mode": "always"})
	rec := httptest.NewRecorder()
	s.servePermissionsSet(rec, httptest.NewRequest(http.MethodPost, "/api/permissions", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST = %d: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	s.servePermissionsGet(rec)
	var out struct {
		Apps map[string]struct {
			Declared []string `json:"declared"`
			Granted  []string `json:"granted"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	ap := out.Apps["alpha"]
	if ap.Declared == nil || ap.Granted == nil || len(ap.Granted) != 1 {
		t.Errorf("GET after POST wrong: %+v", ap)
	}
	// Validation: bad mode, unknown permission, unknown app.
	for _, tc := range []struct {
		body map[string]any
		want int
	}{
		{map[string]any{"id": "alpha", "allow": []string{"network"}, "mode": "forever"}, 400},
		{map[string]any{"id": "alpha", "allow": []string{"quantum"}, "mode": "once"}, 400},
		{map[string]any{"id": "ghost", "allow": []string{"network"}, "mode": "once"}, 404},
	} {
		b, _ := json.Marshal(tc.body)
		rec := httptest.NewRecorder()
		s.servePermissionsSet(rec, httptest.NewRequest(http.MethodPost, "/api/permissions", bytes.NewReader(b)))
		if rec.Code != tc.want {
			t.Errorf("%v → %d, want %d", tc.body, rec.Code, tc.want)
		}
	}
}

func TestStartGateOnPermissions(t *testing.T) {
	dir := t.TempDir()
	a := &App{ID: "alpha", Name: "Alpha", Port: 24599, Permissions: []string{"network"}}
	s := &Server{cfg: Config{DataDir: dir, StateFile: filepath.Join(dir, "state.json")}}
	s.apps = []*App{a}
	s.byID = map[string]*App{"alpha": a}
	s.permGrants = map[string]permGrant{}
	s.permOnce = map[string][]string{}
	s.inflight = map[string]struct{}{}
	s.health = map[string]bool{}
	s.lanExposed = map[string]bool{}

	res := s.startAppLocked(a)
	if res.OK || res.Pending == nil {
		t.Fatalf("ungated start: %+v", res)
	}
	if len(res.Pending.Needed) != 1 || res.Pending.Needed[0] != "network" {
		t.Errorf("pending payload wrong: %+v", res.Pending)
	}
	// The verdict lets the start proceed past the gate (it will fail later
	// on the missing binary — the gate is what this test watches).
	if err := s.grantPermissions("alpha", []string{"network"}, "always"); err != nil {
		t.Fatal(err)
	}
	res = s.startAppLocked(a)
	if res.Pending != nil {
		t.Fatalf("granted start still gated: %+v", res)
	}
}

func TestManifestPermissionFilter(t *testing.T) {
	d := t.TempDir()
	manifest := `{"id":"a","name":"A","cmd":"x","permissions":["network","quantum"," fs-write ","exec"]}`
	if err := os.WriteFile(filepath.Join(d, "app.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := loadAppManifest(d)
	if err != nil {
		t.Fatal(err)
	}
	// Known names kept (trimmed), unknown dropped.
	if len(a.Permissions) != 3 {
		t.Errorf("permissions = %v, want network+fs-write+exec", a.Permissions)
	}
	for _, want := range []string{"network", "fs-write", "exec"} {
		found := false
		for _, p := range a.Permissions {
			if p == want {
				found = true
			}
		}
		if !found {
			t.Errorf("%s missing from %v", want, a.Permissions)
		}
	}
}
