package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// localPost builds a loopback POST the settings handlers accept.
func localPost(t *testing.T, path, body string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Length", strconv.Itoa(len(body)))
	req.RemoteAddr = "127.0.0.1:1234"
	return req
}

// Download destination settings: a folder patch wins over "ask", "ask" flips
// independently, and the JSON always carries both fields (a dashboard toggle
// must be able to read an explicit false).
func TestDownloadSettings(t *testing.T) {
	s := secTestServer(t)

	rec := httptest.NewRecorder()
	s.serveLauncherSettings(rec, localPost(t, "/api/launcher-settings", `{"downloadAsk":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body.String())
	}
	if !s.loadLauncherSettings().DownloadAsk {
		t.Fatal("downloadAsk did not persist")
	}
	var got struct {
		Settings struct {
			DownloadDir string `json:"downloadDir"`
			DownloadAsk bool   `json:"downloadAsk"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("settings reply: %v (%s)", err, rec.Body.String())
	}
	if !got.Settings.DownloadAsk {
		t.Errorf("reply lost downloadAsk: %s", rec.Body.String())
	}

	// "Ask each time" off again.
	rec = httptest.NewRecorder()
	s.serveLauncherSettings(rec, localPost(t, "/api/launcher-settings", `{"downloadAsk":false}`))
	if s.loadLauncherSettings().DownloadAsk {
		t.Error("downloadAsk did not turn off")
	}

	// A folder turns ask mode off by itself — an explicit destination answers
	// the question for good.
	dir := t.TempDir()
	rec = httptest.NewRecorder()
	s.serveLauncherSettings(rec, localPost(t, "/api/launcher-settings", `{"downloadAsk":true}`))
	rec = httptest.NewRecorder()
	s.serveLauncherSettings(rec, localPost(t, "/api/launcher-settings", `{"downloadDir":"`+dir+`"}`))
	ls := s.loadLauncherSettings()
	if ls.DownloadDir != dir {
		t.Errorf("downloadDir = %q, want %q", ls.DownloadDir, dir)
	}
	if ls.DownloadAsk {
		t.Error("an explicit folder must clear ask mode")
	}

	// The raw settings payload exposes both fields, so the dashboard can show
	// an off toggle without guessing what a missing key means.
	raw, err := json.Marshal(ls)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"downloadDir"`, `"downloadAsk"`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("settings JSON lacks %s: %s", key, raw)
		}
	}
}

// The jobs list is what lets the dashboard attach to an import another page
// started (RepoLens). Labels ride along, newest first.
func TestImportJobsList(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}, jobs: map[string]*jobLog{}}

	done := newJobLog()
	done.setLabel("first")
	done.finish("")
	live := newJobLog()
	live.setLabel("wordcraft")
	live.setLabel("second name is ignored")
	live.logf("downloading asset")

	s.jobsMu.Lock()
	s.jobs["job-old"] = done
	s.jobs["job-new"] = live
	s.jobsMu.Unlock()

	rec := httptest.NewRecorder()
	s.serveJobList(rec, httptest.NewRequest(http.MethodGet, "/api/import/jobs", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("jobs: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Jobs []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
			Done  bool   `json:"done"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("jobs json: %v (%s)", err, rec.Body.String())
	}
	if len(out.Jobs) != 2 {
		t.Fatalf("jobs = %d, want 2", len(out.Jobs))
	}
	byID := map[string]string{}
	for _, j := range out.Jobs {
		byID[j.ID] = j.Label
	}
	if byID["job-new"] != "wordcraft" {
		t.Errorf("live job label = %q, want wordcraft (first label wins)", byID["job-new"])
	}
	if byID["job-old"] != "first" {
		t.Errorf("finished job label = %q, want first", byID["job-old"])
	}
}
