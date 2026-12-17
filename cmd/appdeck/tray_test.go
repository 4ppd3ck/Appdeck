package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTraySnapshotCarriesFilterAndURL(t *testing.T) {
	// The ◐ filter and the dashboard URL ride the snapshot so every
	// platform's menu builder renders the toggle state and the search
	// entry without extra plumbing. trayRefresh fills these from the
	// live flag; here the wire contract is what's under test.
	trayMu.Lock()
	trayModel = traySnapshot{
		RunningOnly:  true,
		DashboardURL: "http://127.0.0.1:24500",
		Apps:         []trayApp{{ID: "alpha", Name: "Alpha", Running: true}},
		Toggles:      []trayToggle{{ID: "wtower", Label: "wTower blocking", Running: true, Paused: false}},
	}
	trayMu.Unlock()
	t.Cleanup(func() {
		trayMu.Lock()
		trayModel = traySnapshot{}
		trayMu.Unlock()
	})

	snap := traySnapshotCopy()
	if !snap.RunningOnly || snap.DashboardURL != "http://127.0.0.1:24500" {
		t.Fatalf("snapshot fields lost: %+v", snap)
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		RunningOnly  bool         `json:"running_only"`
		DashboardURL string       `json:"dashboard_url"`
		Toggles      []trayToggle `json:"toggles"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if !doc.RunningOnly || doc.DashboardURL != "http://127.0.0.1:24500" {
		t.Errorf("json contract broken: %s", raw)
	}
	if len(doc.Toggles) != 1 || doc.Toggles[0].Label != "wTower blocking" || doc.Toggles[0].Err != "" {
		t.Errorf("toggles contract broken: %s", raw)
	}
	// trayRefresh stamps the flag and URL from the live values (nil server
	// is a no-op, so seed the model directly and check the flag plumbing).
	trayRunningOnly.Store(true)
	t.Cleanup(func() { trayRunningOnly.Store(false) })
	if !trayRunningOnly.Load() {
		t.Fatal("filter flag did not stick")
	}
}

func TestTrayRunningOnlyToggle(t *testing.T) {
	before := trayRunningOnly.Load()
	trayRunningOnly.Store(!before)
	if trayRunningOnly.Load() == before {
		t.Fatal("toggle did not flip")
	}
	trayRunningOnly.Store(before)
}

func TestTrayRunTogglePostsAction(t *testing.T) {
	// The quick-action contract: POST {"action":"pause"|"resume"} to the
	// app's manifest-declared endpoint, from loopback, then re-probe. The
	// stub enforcer records the last action and answers the status probe.
	got := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			json.NewEncoder(w).Encode(map[string]bool{"paused": got["action"] == "pause"})
		case http.MethodPost:
			var body struct {
				Action string `json:"action"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("bad body: %v", err)
			}
			got["action"] = body.Action
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	trayMu.Lock()
	trayModel = traySnapshot{Toggles: []trayToggle{{ID: "stub", Label: "stub blocking", Running: true}}}
	trayToggleTargets = map[string]trayToggleTarget{
		"stub": {base: srv.URL, spec: &TrayToggleSpec{Label: "stub blocking", Status: "/api/blocks"}},
	}
	trayMu.Unlock()
	t.Cleanup(func() {
		trayMu.Lock()
		trayModel = traySnapshot{}
		trayToggleTargets = map[string]trayToggleTarget{}
		trayMu.Unlock()
	})

	trayRunToggle("stub", true)
	if got["action"] != "pause" {
		t.Fatalf("action = %q, want pause", got["action"])
	}
	snap := traySnapshotCopy()
	if len(snap.Toggles) != 1 || !snap.Toggles[0].Paused || snap.Toggles[0].Err != "" {
		t.Fatalf("snapshot after pause = %+v", snap.Toggles)
	}

	trayRunToggle("stub", false)
	if got["action"] != "resume" {
		t.Fatalf("action = %q, want resume", got["action"])
	}
	if snap := traySnapshotCopy(); snap.Toggles[0].Paused {
		t.Fatal("snapshot still paused after resume")
	}

	// Unknown id: no target, a silent no-op (a stale menu row must not panic).
	trayRunToggle("gone", true)
}

func TestTrayRunToggleReportsRefusal(t *testing.T) {
	// A non-2xx from the app's endpoint (e.g. its loopback guard) sets Err
	// instead of leaving a toggle that claims success.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		json.NewEncoder(w).Encode(map[string]bool{"paused": false})
	}))
	defer srv.Close()

	trayMu.Lock()
	trayModel = traySnapshot{Toggles: []trayToggle{{ID: "stub", Label: "stub blocking", Running: true}}}
	trayToggleTargets = map[string]trayToggleTarget{
		"stub": {base: srv.URL, spec: &TrayToggleSpec{Status: "/api/blocks"}},
	}
	trayMu.Unlock()
	t.Cleanup(func() {
		trayMu.Lock()
		trayModel = traySnapshot{}
		trayToggleTargets = map[string]trayToggleTarget{}
		trayMu.Unlock()
	})

	trayRunToggle("stub", true)
	snap := traySnapshotCopy()
	if snap.Toggles[0].Err == "" {
		t.Fatal("refused toggle did not set Err")
	}
	if snap.Toggles[0].Paused {
		t.Fatal("optimistic flip survived a refused POST")
	}
}

func TestTrayAppsPoolFilterAndOrder(t *testing.T) {
	snap := traySnapshot{
		Apps: []trayApp{
			{ID: "a", Name: "A", Running: true},
			{ID: "b", Name: "B", Running: false},
			{ID: "c", Name: "C", Running: true},
		},
	}
	pool := trayAppsPool(snap)
	if len(pool) != 2 || pool[0].ID != "a" || pool[1].ID != "c" {
		t.Fatalf("default pool = %+v, want running only", pool)
	}
	snap.RunningOnly = true
	pool = trayAppsPool(snap)
	if len(pool) != 3 || pool[0].ID != "a" || pool[2].ID != "b" {
		t.Fatalf("filtered pool = %+v, want all with running first", pool)
	}
	if trayRowLabel(pool[0]) != "● A" || trayRowLabel(pool[2]) != "○ B" {
		t.Fatalf("row labels wrong: %q / %q", trayRowLabel(pool[0]), trayRowLabel(pool[2]))
	}
}
