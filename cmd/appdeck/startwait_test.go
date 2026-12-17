package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func resetStartWait(t *testing.T) {
	t.Helper()
	prev := startWaitSecondsCache.Load()
	t.Cleanup(func() { startWaitSecondsCache.Store(prev) })
	startWaitSecondsCache.Store(defaultStartWait)
}

func postStartWait(t *testing.T, s *Server, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/launcher-settings", strings.NewReader(body))
	req.Header.Set("Content-Length", strconv.Itoa(len(body)))
	req.RemoteAddr = "127.0.0.1:1" // writes are loopback-only
	rec := httptest.NewRecorder()
	s.serveLauncherSettings(rec, req)
	return rec
}

func TestLauncherSettingsStartWaitPatch(t *testing.T) {
	resetStartWait(t)
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	post := func(body string) *httptest.ResponseRecorder { return postStartWait(t, s, body) }

	// a valid value saves and refreshes the cache the start path reads
	if rec := post(`{"startWaitSeconds":45}`); rec.Code != http.StatusOK {
		t.Fatalf("valid patch rejected: %d %s", rec.Code, rec.Body.String())
	}
	if got := startWaitSecondsCache.Load(); got != 45 {
		t.Fatalf("cache after patch = %d, want 45", got)
	}

	// out-of-range values are a 400 and leave the previous setting alone
	for _, bad := range []string{"3", "400"} {
		if rec := post(`{"startWaitSeconds":` + bad + `}`); rec.Code != http.StatusBadRequest {
			t.Fatalf("patch %s = %d, want 400", bad, rec.Code)
		}
	}
	if got := startWaitSecondsCache.Load(); got != 45 {
		t.Fatalf("a rejected patch moved the cache: %d", got)
	}

	// the GET echoes the saved field
	rec := s.serveLauncherSettingsGet(t)
	var doc struct {
		StartWaitSeconds *int `json:"startWaitSeconds"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.StartWaitSeconds == nil || *doc.StartWaitSeconds != 45 {
		t.Fatalf("GET startWaitSeconds = %v, want 45", doc.StartWaitSeconds)
	}
}

func TestManifestStartWait(t *testing.T) {
	write := func(t *testing.T, body string) (*App, error) {
		t.Helper()
		dir := t.TempDir()
		writeManifest(t, dir, body)
		return loadAppManifest(dir)
	}
	app, err := write(t, `{"apiVersion":1,"id":"slow","name":"Slow","binary":"slow","startWait":45}`)
	if err != nil {
		t.Fatalf("startWait 45 rejected: %v", err)
	}
	if app.StartWait != 45 {
		t.Errorf("StartWait = %d, want 45", app.StartWait)
	}
	// absent keeps the deck-wide default
	app, err = write(t, minimalManifest)
	if err != nil {
		t.Fatalf("minimal manifest rejected: %v", err)
	}
	if app.StartWait != 0 {
		t.Errorf("absent StartWait = %d, want 0", app.StartWait)
	}
	for _, bad := range []string{"-5", "400"} {
		if _, err := write(t, `{"apiVersion":1,"id":"slow","name":"Slow","binary":"slow","startWait":`+bad+`}`); err == nil {
			t.Errorf("startWait %s accepted", bad)
		}
	}
}

func TestWaitForAppReady(t *testing.T) {
	app := &App{ID: "web", Port: 24599}
	openPort := func(port int, timeout time.Duration) bool { return true }
	closedPort := func(port int, timeout time.Duration) bool { return false }
	exitedOpen := make(chan struct{})

	// TCP open + HTTP answering: ready at once
	res := waitForAppReady(app, 1, 2*time.Second, exitedOpen, openPort, func(*App) bool { return true })
	if res == nil || !res.OK || res.Slow || res.Note != "" {
		t.Fatalf("ready app = %+v, want plain OK", res)
	}

	// TCP open but HTTP never answers: expiry with the "web UI" note
	res = waitForAppReady(app, 1, time.Second, exitedOpen, openPort, func(*App) bool { return false })
	if res == nil || !res.OK || !res.Slow ||
		!strings.Contains(res.Note, "web UI did not respond within 1 s") {
		t.Fatalf("tcp-only expiry = %+v, want slow with the web-UI note", res)
	}

	// port never opens: expiry with the port note
	res = waitForAppReady(app, 1, time.Second, exitedOpen, closedPort, func(*App) bool { return false })
	if res == nil || !res.OK || !res.Slow {
		t.Fatalf("never-open expiry = %+v, want slow", res)
	}
	if !strings.Contains(res.Note, "port did not answer within 1 s") {
		t.Fatalf("never-open note = %q", res.Note)
	}

	// the process exiting mid-wait is a failure, not a slow start
	exited := make(chan struct{})
	close(exited)
	res = waitForAppReady(app, 1, 5*time.Second, exited, closedPort, func(*App) bool { return false })
	if res == nil || res.OK || !strings.Contains(res.Error, "process exited during startup") {
		t.Fatalf("exited app = %+v, want the startup failure", res)
	}
}

// serveLauncherSettingsGet is the GET half of the settings endpoint, used by
// tests that only read back what a patch saved.
func (s *Server) serveLauncherSettingsGet(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	s.serveLauncherSettings(rec, httptest.NewRequest(http.MethodGet, "/api/launcher-settings", nil))
	return rec
}
