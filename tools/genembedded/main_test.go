package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// writeTestFile is os.WriteFile with directories made and a fatal error.
func writeTestFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// mergeFolderDesktop carries the folder's own "desktop": true onto a
// central-registry entry that omits the flag — the chronostamp bug: the
// registry entry predated the flag, so the packaged app shipped configured
// as a web server (invented port + {port} args) and could not start.
func TestMergeFolderDesktop(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "ChronoStamp"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Registry omits the flag, folder manifest sets it → lifted.
	writeTestFile(t, filepath.Join(root, "ChronoStamp", "app.json"),
		`{"id":"chronostamp","name":"ChronoStamp","desktop":true}`)
	got := mergeFolderDesktop(&appEntry{ID: "chronostamp", Name: "Chrono"}, root, "ChronoStamp")
	if !got.Desktop {
		t.Error("registry entry missing the flag must inherit desktop from the folder manifest")
	}

	// Registry sets it (false is Go's zero — an explicit "desktop": false
	// entry reads the same and is overridden by the manifest, the flag being
	// structural); a registry-true entry is untouched.
	got = mergeFolderDesktop(&appEntry{ID: "x", Desktop: true}, root, "ChronoStamp")
	if !got.Desktop {
		t.Error("registry desktop:true must stay")
	}

	// No folder manifest → registry entry unchanged.
	got = mergeFolderDesktop(&appEntry{ID: "y"}, root, "NoSuchFolder")
	if got.Desktop {
		t.Error("missing manifest must not invent desktop:true")
	}
	if got.ID != "y" {
		t.Errorf("entry mutated: %+v", got)
	}

	// Manifest without the flag → unchanged.
	writeTestFile(t, filepath.Join(root, "Plain", "app.json"), `{"id":"plain"}`)
	if err := os.MkdirAll(filepath.Join(root, "Plain"), 0o755); err != nil {
		t.Fatal(err)
	}
	got = mergeFolderDesktop(&appEntry{ID: "plain"}, root, "Plain")
	if got.Desktop {
		t.Error("manifest without the flag must not set it")
	}

	// Broken manifest JSON → unchanged, never a crash.
	writeTestFile(t, filepath.Join(root, "Broken", "app.json"), `{not json`)
	got = mergeFolderDesktop(&appEntry{ID: "broken"}, root, "Broken")
	if got.Desktop || got.ID != "broken" {
		t.Errorf("broken manifest must be ignored, got %+v", got)
	}
}

// readManifest returns the folder's entry; a manifest without an id is
// unusable metadata and reads as nil (defaults take over downstream).
func TestReadManifestNeedsID(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "NoID", "app.json"), `{"name":"No ID"}`)
	if e := readManifest(root, "NoID"); e != nil {
		t.Errorf("manifest without id must read as nil, got %+v", e)
	}
	writeTestFile(t, filepath.Join(root, "WithID", "app.json"), `{"id":"with-id","name":"With ID"}`)
	if e := readManifest(root, "WithID"); e == nil || e.ID != "with-id" {
		t.Errorf("valid manifest misread: %+v", e)
	}
}

// The generated entry JSON keeps desktop on round-trip (the field's whole
// point: it rides the embedded registry into writeAppManifest).
func TestAppEntryDesktopRoundTrip(t *testing.T) {
	data, err := json.Marshal(&appEntry{ID: "chronostamp", Desktop: true})
	if err != nil {
		t.Fatal(err)
	}
	var e appEntry
	if err := json.Unmarshal(data, &e); err != nil {
		t.Fatal(err)
	}
	if !e.Desktop {
		t.Error("desktop:true lost on JSON round-trip")
	}
}
