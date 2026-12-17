//go:build embed

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// Regression guard for "installed a new all-in-one and half the apps never came
// back": an older build's exclusion list (uninstalled.json) was honoured no
// matter what shape it had, so a stale file silently hid apps the executable
// still carried. Only a document this launcher wrote is honoured now — the
// file must carry "version": 1 — so a leftover or hand-written list hides
// nothing.
func TestStaleUninstallRecordHidesNothing(t *testing.T) {
	dir := t.TempDir()
	records := []string{
		`["joss","tarot"]`, // legacy bare list
		`{"build":"20260101T000000Z","ids":["joss"]}`,      // the scoped shape
		`{"ids":["joss"],"note":"hand written by a user"}`, // anything else
		`{"version":2,"apps":[{"id":"joss"}]}`,             // a future shape
	}
	for _, body := range records {
		if err := os.WriteFile(filepath.Join(dir, "uninstalled.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		saved := embeddedConfigJSON
		embeddedConfigJSON = func() ([]byte, error) {
			return []byte(`{"apps":[{"id":"joss","name":"Joss","servedBy":"launcher","port":0}]}`), nil
		}
		apps, _, warnings, err := loadApps(Config{DataDir: dir, PortsFile: filepath.Join(dir, "ports.json")})
		embeddedConfigJSON = saved
		if err != nil {
			t.Fatalf("loadApps with %s: %v", body, err)
		}
		if len(warnings) != 0 {
			t.Errorf("warnings = %v, want none for %s", warnings, body)
		}
		found := false
		for _, a := range apps {
			if a.ID == "joss" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s hid the app: a record this build did not write must be ignored", body)
		}
	}
}

// The point of the record: an app the operator uninstalled stays off the deck
// on every later boot, and comes back only when restored.
func TestRemovedAppStaysOffDeckUntilRestored(t *testing.T) {
	dir := t.TempDir()
	saved := embeddedConfigJSON
	embeddedConfigJSON = func() ([]byte, error) {
		return []byte(`{"apps":[{"id":"joss","name":"Joss","servedBy":"launcher","port":0}]}`), nil
	}
	t.Cleanup(func() { embeddedConfigJSON = saved })

	if err := markAppRemoved(dir, "joss"); err != nil {
		t.Fatalf("markAppRemoved: %v", err)
	}
	cfg := Config{DataDir: dir, PortsFile: filepath.Join(dir, "ports.json")}
	apps, _, warnings, err := loadApps(cfg)
	if err != nil {
		t.Fatalf("loadApps: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none (a removal is not a problem)", warnings)
	}
	for _, a := range apps {
		if a.ID == "joss" {
			t.Fatal("the removed app is still on the deck")
		}
	}

	restored, err := restoreRemovedApps(dir, nil)
	if err != nil {
		t.Fatalf("restoreRemovedApps: %v", err)
	}
	if len(restored) != 1 || restored[0] != "joss" {
		t.Fatalf("restored = %v, want [joss]", restored)
	}
	apps, _, _, err = loadApps(cfg)
	if err != nil {
		t.Fatalf("loadApps after restore: %v", err)
	}
	for _, a := range apps {
		if a.ID == "joss" {
			return
		}
	}
	t.Fatal("the app did not return after restore")
}

// Importing the app again is an explicit re-install: the override marker wins
// over the removal record, so a user who uninstalled and then reinstalled is
// never left with a missing card.
func TestImportedCopyBeatsRemoval(t *testing.T) {
	dir := t.TempDir()
	appDir := filepath.Join(dir, "Apps", "joss")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"id":"joss","name":"Joss","servedBy":"launcher"}`
	if err := os.WriteFile(filepath.Join(appDir, manifestFileName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "index.html"), []byte("<html>j</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, embeddedOverrideMarker), []byte("AppDeck imported override\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := markAppRemoved(dir, "joss"); err != nil {
		t.Fatalf("markAppRemoved: %v", err)
	}

	saved := embeddedConfigJSON
	embeddedConfigJSON = func() ([]byte, error) {
		return []byte(`{"apps":[{"id":"joss","name":"Joss","servedBy":"launcher","port":0}]}`), nil
	}
	t.Cleanup(func() { embeddedConfigJSON = saved })

	apps, _, warnings, err := loadApps(Config{DataDir: dir, PortsFile: filepath.Join(dir, "ports.json")})
	if err != nil {
		t.Fatalf("loadApps: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
	for _, a := range apps {
		if a.ID == "joss" {
			if a.Dir == "" {
				t.Error("the imported copy should own the card, not the payload entry")
			}
			return
		}
	}
	t.Fatal("an imported app was hidden by the removal record")
}

// Forgetting a payload app keeps it off the deck — the record is the only
// thing doing that — while the restore shelf stops offering it. The Forgotten
// list is what keeps the removal visible and reversible.
func TestForgottenAppStaysOffDeck(t *testing.T) {
	dir := t.TempDir()
	if err := markAppRemoved(dir, "joss"); err != nil {
		t.Fatalf("markAppRemoved: %v", err)
	}
	// This build carries joss (registry below), so forget flags the entry
	// instead of dropping it.
	forgotten, dropped, unknown, err := forgetRemovedApps(dir, []string{"joss"}, func(string) bool { return true })
	if err != nil || len(forgotten) != 1 || len(dropped) != 0 || len(unknown) != 0 {
		t.Fatalf("forget = %v, %v, %v, %v; want [joss], nil, nil, nil", forgotten, dropped, unknown, err)
	}
	saved := embeddedConfigJSON
	embeddedConfigJSON = func() ([]byte, error) {
		return []byte(`{"apps":[{"id":"joss","name":"Joss","servedBy":"launcher","port":0}]}`), nil
	}
	t.Cleanup(func() { embeddedConfigJSON = saved })
	cfg := Config{DataDir: dir, PortsFile: filepath.Join(dir, "ports.json")}
	apps, _, warnings, err := loadApps(cfg)
	if err != nil {
		t.Fatalf("loadApps: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none (a forgotten removal is not a problem)", warnings)
	}
	for _, a := range apps {
		if a.ID == "joss" {
			t.Fatal("a forgotten app resurfaced on the deck")
		}
	}
	// The shelf listing splits the forgotten entry out of the restorable list.
	s := &Server{cfg: Config{DataDir: dir}}
	r := httptest.NewRequest(http.MethodGet, "/api/apps/removed", nil)
	r.RemoteAddr = "127.0.0.1:4242"
	w := httptest.NewRecorder()
	s.serveRemovedApps(w, r)
	var out struct {
		Apps           []map[string]string `json:"apps"`
		ForgottenApps  []map[string]string `json:"forgotten"`
		ForgottenCount int                 `json:"forgottenCount"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Apps) != 0 || out.ForgottenCount != 1 || len(out.ForgottenApps) != 1 || out.ForgottenApps[0]["id"] != "joss" {
		t.Fatalf("shelf = %+v, want joss under forgotten only", out)
	}
}
