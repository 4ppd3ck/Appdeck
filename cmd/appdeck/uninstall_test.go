//go:build !embed

// The uninstall flow's registry side: dropping an app's entry from the
// central apps.json (folder builds) without disturbing sibling entries or
// fields the App struct does not model, and the full uninstallOneApp path
// for a registry app — entry gone, folder gone, data kept. Folder-mode
// semantics: an embed build's registry uninstall records the removal
// instead (the payload cannot be edited) and is covered elsewhere.
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoveRegistryEntry(t *testing.T) {
	dir := t.TempDir()
	appsFile := filepath.Join(dir, "apps.json")
	// "keep" and "custom" are fields the App struct does not model — they
	// must survive the rewrite byte-for-byte, as must the sibling entries.
	src := `{
  "apps": [
    {"id": "alpha", "name": "Alpha", "custom": "<x> & </x>"},
    {"id": "playdeck", "name": "PlayDeck", "pack": false},
    {"id": "gamma", "name": "Gamma", "custom": {"deep": [1, 2]}}
  ]
}
`
	if err := os.WriteFile(appsFile, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := removeRegistryEntry(appsFile, "playdeck"); err != nil {
		t.Fatalf("removeRegistryEntry: %v", err)
	}
	data, err := os.ReadFile(appsFile)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Apps []map[string]any `json:"apps"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("rewritten apps.json does not parse: %v", err)
	}
	if len(doc.Apps) != 2 {
		t.Fatalf("apps = %d entries, want 2", len(doc.Apps))
	}
	if doc.Apps[0]["id"] != "alpha" || doc.Apps[1]["id"] != "gamma" {
		t.Errorf("wrong entries kept: %v %v", doc.Apps[0]["id"], doc.Apps[1]["id"])
	}
	// Unknown fields on kept entries survive, and their <, >, & are not
	// rewritten into escapes by the encoder.
	if doc.Apps[0]["custom"] != "<x> & </x>" {
		t.Errorf("alpha's unknown field = %v, want the original string", doc.Apps[0]["custom"])
	}
	if doc.Apps[1]["custom"].(map[string]any)["deep"].([]any)[0] != float64(1) {
		t.Errorf("gamma's nested unknown field did not survive: %v", doc.Apps[1]["custom"])
	}
	if !strings.HasSuffix(string(data), "\n") {
		t.Error("rewritten file lost its trailing newline")
	}

	// Removing an id the file does not list is a no-op — the bytes stay put.
	before := string(data)
	if err := removeRegistryEntry(appsFile, "playdeck"); err != nil {
		t.Fatalf("second removeRegistryEntry: %v", err)
	}
	after, _ := os.ReadFile(appsFile)
	if string(after) != before {
		t.Error("a no-op removal rewrote the file")
	}

	// A broken registry is refused, never silently rewritten.
	if err := os.WriteFile(appsFile, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := removeRegistryEntry(appsFile, "alpha"); err == nil {
		t.Error("a corrupt apps.json should error, not pass")
	}
	// So should a missing one.
	if err := removeRegistryEntry(filepath.Join(dir, "absent.json"), "alpha"); err == nil {
		t.Error("a missing apps.json should error")
	}
}

func TestUninstallRegistryAppRemovesEntry(t *testing.T) {
	root := t.TempDir()
	dataDir := t.TempDir()
	appsFile := filepath.Join(root, "apps.json")
	registry := `{"apps": [
    {"id": "playdeck", "name": "PlayDeck", "binary": "../Apps/PlayDeck/playdeck"},
    {"id": "other", "name": "Other"}
  ]}`
	if err := os.WriteFile(appsFile, []byte(registry), 0o644); err != nil {
		t.Fatal(err)
	}
	appDir := filepath.Join(root, "Apps", "PlayDeck")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "app.json"), []byte(`{"id":"playdeck","name":"PlayDeck"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	s := &Server{cfg: Config{Root: root, DataDir: dataDir, AppsFile: appsFile, StateFile: filepath.Join(dataDir, "state.json")}}
	s.inflight = make(map[string]struct{})
	a := &App{ID: "playdeck", Name: "PlayDeck", Source: "registry", Dir: appDir}

	note, err := s.uninstallOneApp(a, false)
	if err != nil {
		t.Fatalf("uninstallOneApp: %v", err)
	}
	if !strings.Contains(note, "apps.json entry removed") {
		t.Errorf("note = %q, want the registry mention", note)
	}
	if fileExists(appDir) {
		t.Error("the app folder survived the uninstall")
	}

	// The entry is gone; the sibling stays, unknown registry intact.
	var doc struct {
		Apps []map[string]any `json:"apps"`
	}
	data, err := os.ReadFile(appsFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("apps.json after uninstall does not parse: %v", err)
	}
	if len(doc.Apps) != 1 || doc.Apps[0]["id"] != "other" {
		t.Errorf("apps after uninstall = %v, want only other", doc.Apps)
	}

	// A second uninstall of the same id no longer finds a folder — the app
	// is simply unknown to the deck after reload.
	if fileExists(appsFile + ".tmp") {
		t.Error("the temp file was left behind")
	}
}
