package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// The removal record is what makes uninstall stick in an all-in-one build:
// one id per explicit uninstall, cleared one at a time.
func TestRemovedAppsRecordRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if len(readRemovedApps(dir)) != 0 {
		t.Fatal("a fresh data dir must have no removals")
	}
	for _, id := range []string{"recall", "joss"} {
		if err := markAppRemoved(dir, id); err != nil {
			t.Fatalf("markAppRemoved(%s): %v", id, err)
		}
	}
	// Idempotent: uninstalling twice must not duplicate the id.
	if err := markAppRemoved(dir, "recall"); err != nil {
		t.Fatalf("markAppRemoved twice: %v", err)
	}
	got := readRemovedApps(dir)
	if len(got) != 2 || !got["recall"] || !got["joss"] {
		t.Fatalf("removed = %v, want recall+joss", got)
	}

	// Restoring one keeps the other.
	restored, err := restoreRemovedApps(dir, []string{"recall"})
	if err != nil {
		t.Fatalf("restoreRemovedApps: %v", err)
	}
	if len(restored) != 1 || restored[0] != "recall" {
		t.Fatalf("restored = %v, want [recall]", restored)
	}
	if got := readRemovedApps(dir); len(got) != 1 || !got["joss"] {
		t.Fatalf("removed after restore = %v, want only joss", got)
	}

	// Restoring the unknown id is a no-op, not an error.
	if restored, err := restoreRemovedApps(dir, []string{"nosuchapp"}); err != nil || len(restored) != 0 {
		t.Fatalf("restore of an unknown id = %v, %v; want empty, nil", restored, err)
	}

	// Restoring everything removes the file: "nothing removed" is the
	// absence of a record.
	if restored, err := restoreRemovedApps(dir, nil); err != nil || len(restored) != 1 {
		t.Fatalf("restore all = %v, %v; want [joss]", restored, err)
	}
	if _, err := os.Stat(removedAppsPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("the record file should be gone, stat err = %v", err)
	}
}

// Only a document this launcher wrote may hide an app. This is the guard
// against the old silent-deck regression: a foreign list, an older build's
// shape or a corrupt file must read as "nothing removed".
func TestForeignRemovalRecordIgnored(t *testing.T) {
	bodies := []string{
		`["joss"]`,
		`{"build":"20260101T000000Z","ids":["joss"]}`,
		`{"ids":["joss"],"note":"hand written"}`,
		`{"version":2,"apps":[{"id":"joss"}]}`,
		`{"version":0,"apps":[{"id":"joss"}]}`,
		`not json at all`,
	}
	for _, body := range bodies {
		dir := t.TempDir()
		if err := os.WriteFile(removedAppsPath(dir), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := readRemovedApps(dir); len(got) != 0 {
			t.Errorf("%s hid %v — only a version-1 record counts", body, got)
		}
	}
}

// Forgetting an app the payload still carries must keep the record: the entry
// is the only thing keeping that app off the deck. It only loses its shelf
// offer, and forgetting twice changes nothing.
func TestForgetCarriedKeepsBlocking(t *testing.T) {
	dir := t.TempDir()
	if err := markAppRemoved(dir, "joss"); err != nil {
		t.Fatalf("markAppRemoved: %v", err)
	}
	carried := func(string) bool { return true }
	forgotten, dropped, unknown, err := forgetRemovedApps(dir, []string{"joss"}, carried)
	if err != nil || len(forgotten) != 1 || len(dropped) != 0 || len(unknown) != 0 {
		t.Fatalf("forget = %v, %v, %v, %v; want [joss], nil, nil, nil", forgotten, dropped, unknown, err)
	}
	doc := readRemovedAppsDoc(dir)
	if len(doc.Apps) != 1 || doc.Apps[0].ID != "joss" || !doc.Apps[0].Forgotten {
		t.Fatalf("doc = %+v, want joss flagged forgotten", doc.Apps)
	}
	if got := readRemovedApps(dir); !got["joss"] {
		t.Fatal("a forgotten entry must still block extraction and the deck")
	}
	if forgotten, _, _, err := forgetRemovedApps(dir, []string{"joss"}, carried); err != nil || len(forgotten) != 1 {
		t.Fatalf("forget twice = %v, %v; want [joss], nil", forgotten, err)
	}
}

// An entry whose app this build no longer carries has nothing left to block —
// a stale record from an older build — so forgetting it drops the record
// outright. The file itself goes away with the last entry.
func TestForgetStaleDropsRecord(t *testing.T) {
	dir := t.TempDir()
	for _, id := range []string{"joss", "recall"} {
		if err := markAppRemoved(dir, id); err != nil {
			t.Fatalf("markAppRemoved(%s): %v", id, err)
		}
	}
	if _, dropped, _, err := forgetRemovedApps(dir, []string{"joss"}, func(string) bool { return false }); err != nil || len(dropped) != 1 {
		t.Fatalf("forget stale = %v, %v; want dropped [joss]", nil, dropped)
	}
	if doc := readRemovedAppsDoc(dir); len(doc.Apps) != 1 || doc.Apps[0].ID != "recall" {
		t.Fatalf("doc = %+v, want only recall left", doc.Apps)
	}
	if _, dropped, _, err := forgetRemovedApps(dir, []string{"recall"}, nil); err != nil || len(dropped) != 1 {
		t.Fatalf("forget last stale = %v, %v; want dropped [recall]", nil, dropped)
	}
	if _, err := os.Stat(removedAppsPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("the record file should be gone, stat err = %v", err)
	}
}

// Unknown ids are reported, never written: forgetting cannot create a record.
func TestForgetUnknownReported(t *testing.T) {
	dir := t.TempDir()
	forgotten, dropped, unknown, err := forgetRemovedApps(dir, []string{"joss"}, func(string) bool { return true })
	if err != nil || len(forgotten) != 0 || len(dropped) != 0 || len(unknown) != 1 {
		t.Fatalf("forget on an empty record = %v, %v, %v, %v", forgotten, dropped, unknown, err)
	}
	if _, err := os.Stat(removedAppsPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("no record file should exist, stat err = %v", err)
	}
}

// A fresh uninstall of an app whose record was forgotten makes it visible on
// the shelf again: the operator uninstalled that app just now.
func TestReUninstallRevivesForgotten(t *testing.T) {
	dir := t.TempDir()
	if err := markAppRemoved(dir, "joss"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := forgetRemovedApps(dir, []string{"joss"}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if err := markAppRemoved(dir, "joss"); err != nil {
		t.Fatal(err)
	}
	doc := readRemovedAppsDoc(dir)
	if len(doc.Apps) != 1 || doc.Apps[0].Forgotten {
		t.Fatalf("doc = %+v, want joss visible again", doc.Apps)
	}
}

// Restoring works from the forgotten state too: the record is cleared and the
// id comes back, exactly like a plain removal.
func TestRestoreForgottenEntry(t *testing.T) {
	dir := t.TempDir()
	if err := markAppRemoved(dir, "joss"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := forgetRemovedApps(dir, []string{"joss"}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	restored, err := restoreRemovedApps(dir, []string{"joss"})
	if err != nil || len(restored) != 1 || restored[0] != "joss" {
		t.Fatalf("restore forgotten = %v, %v; want [joss], nil", restored, err)
	}
	if got := readRemovedApps(dir); len(got) != 0 {
		t.Fatalf("removed after restore = %v, want empty", got)
	}
}

// The forget endpoint: loopback-only, explicit ids only (no forget-all), and
// in a plain build nothing is carried, so a named entry is dropped as stale.
func TestServeForgetAppsEndpoint(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	post := func(body, addr string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/apps/forget", strings.NewReader(body))
		r.RemoteAddr = addr
		w := httptest.NewRecorder()
		s.serveForgetApps(w, r)
		return w
	}
	if w := post(`{"ids":["joss"]}`, "10.1.2.3:5000"); w.Code != http.StatusForbidden {
		t.Fatalf("non-loopback status = %d, want 403", w.Code)
	}
	if w := post(`{"ids":[]}`, "127.0.0.1:4242"); w.Code != http.StatusBadRequest {
		t.Fatalf("empty ids status = %d, want 400 (there is no forget-all)", w.Code)
	}
	if w := post(`{}`, "127.0.0.1:4242"); w.Code != http.StatusBadRequest {
		t.Fatalf("missing ids status = %d, want 400", w.Code)
	}
	if err := markAppRemoved(s.cfg.DataDir, "joss"); err != nil {
		t.Fatal(err)
	}
	w := post(`{"ids":["joss","nosuch"]}`, "127.0.0.1:4242")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var out struct {
		OK        bool     `json:"ok"`
		Dropped   []string `json:"dropped"`
		Unknown   []string `json:"unknown"`
		Forgotten []string `json:"forgotten"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || len(out.Dropped) != 1 || out.Dropped[0] != "joss" || len(out.Unknown) != 1 || len(out.Forgotten) != 0 {
		t.Fatalf("out = %+v, want joss dropped (nothing is carried in a plain build), nosuch unknown", out)
	}
	if got := readRemovedApps(s.cfg.DataDir); len(got) != 0 {
		t.Fatalf("removed after forget = %v, want empty", got)
	}
}
