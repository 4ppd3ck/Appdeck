package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRotateFileIfNeeded(t *testing.T) {
	dir := t.TempDir()
	appDir := filepath.Join(dir, "demo")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(appDir, "current.log")
	now := time.Date(2026, 12, 21, 11, 0, 0, 0, time.Local)

	// Same-day small file stays in place.
	if err := os.WriteFile(active, []byte("today\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(active, now, now)
	rotateFileIfNeeded(active, appDir, 1024, now)
	if _, err := os.Stat(active); err != nil {
		t.Fatalf("expected same-day small file to remain active: %v", err)
	}

	// Previous-day file rotates to YYYY-MM-DD.log.
	yesterday := now.AddDate(0, 0, -1)
	_ = os.Chtimes(active, yesterday, yesterday)
	rotateFileIfNeeded(active, appDir, 1024, now)
	if _, err := os.Stat(active); !os.IsNotExist(err) {
		t.Fatalf("expected previous-day active file to be rotated")
	}
	archived := filepath.Join(appDir, yesterday.Format("2006-01-02")+".log")
	if _, err := os.Stat(archived); err != nil {
		t.Fatalf("expected archived file %s: %v", archived, err)
	}

	// Same-day file exceeding maxBytes rotates and increments suffix if needed.
	if err := os.WriteFile(active, []byte(strings.Repeat("x", 200)), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(active, now, now)
	rotateFileIfNeeded(active, appDir, 100, now)
	if _, err := os.Stat(filepath.Join(appDir, now.Format("2006-01-02")+".log")); err != nil {
		t.Fatalf("expected size-rotated archive: %v", err)
	}
	if err := os.WriteFile(active, []byte(strings.Repeat("y", 200)), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(active, now, now)
	rotateFileIfNeeded(active, appDir, 100, now)
	if _, err := os.Stat(filepath.Join(appDir, now.Format("2006-01-02")+".1.log")); err != nil {
		t.Fatalf("expected second same-day archive (.1.log): %v", err)
	}
}

func TestPruneArchiveDir(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 21, 11, 0, 0, 0, time.Local)

	files := map[string]bool{
		"current.log":     true,  // active: always kept
		"current.log.err": true,  // active: always kept
		"2026-12-20.log":  true,  // 1 day old: kept
		"2026-12-15.log":  true,  // 6 days old: kept for 7-day window
		"2026-12-14.log":  false, // 7 days old (cutoff): deleted
		"2026-12-01.log":  false, // old: deleted
	}
	for name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("log\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 0 = keep forever.
	pruneArchiveDir(dir, 0, now)
	for name := range files {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("keepDays=0 must keep %s: %v", name, err)
		}
	}

	// 7-day retention.
	pruneArchiveDir(dir, 7, now)
	for name, wantKeep := range files {
		_, err := os.Stat(filepath.Join(dir, name))
		if wantKeep && err != nil {
			t.Errorf("expected %s to be kept: %v", name, err)
		}
		if !wantKeep && !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted", name)
		}
	}
}

func TestLogRetentionSettingsAPI(t *testing.T) {
	dataDir := t.TempDir()
	logDir := filepath.Join(dataDir, "logs")
	appArchive := filepath.Join(logDir, "demo")
	launcherArchive := filepath.Join(logDir, "appdeck")
	if err := os.MkdirAll(appArchive, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(launcherArchive, 0o755); err != nil {
		t.Fatal(err)
	}
	oldDate := time.Now().AddDate(0, 0, -10).Format("2006-01-02")
	oldAppLog := filepath.Join(appArchive, oldDate+".log")
	oldLauncherLog := filepath.Join(launcherArchive, oldDate+".log")
	_ = os.WriteFile(oldAppLog, []byte("old app\n"), 0o644)
	_ = os.WriteFile(oldLauncherLog, []byte("old launcher\n"), 0o644)

	s := &Server{
		cfg:  Config{DataDir: dataDir, LogDir: logDir, StateFile: filepath.Join(dataDir, "state.json")},
		byID: make(map[string]*App),
	}
	t.Cleanup(func() { resolveLogRetention(nil, nil) })

	// Out-of-range rejected.
	for _, body := range []string{`{"appLogRetentionDays":-1}`, `{"launcherLogRetentionDays":366}`} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/launcher-settings", strings.NewReader(body))
		req.Header.Set("Content-Length", strconv.Itoa(len(body)))
		req.RemoteAddr = "127.0.0.1:12345"
		s.serveLauncherSettings(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got %d", body, rec.Code)
		}
	}

	// Valid patch persists and prunes immediately.
	rec := httptest.NewRecorder()
	validBody := `{"appLogRetentionDays":5,"launcherLogRetentionDays":3}`
	req := httptest.NewRequest(http.MethodPost, "/api/launcher-settings", strings.NewReader(validBody))
	req.Header.Set("Content-Length", strconv.Itoa(len(validBody)))
	req.RemoteAddr = "127.0.0.1:12345"
	s.serveLauncherSettings(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK       bool             `json:"ok"`
		Settings launcherSettings `json:"settings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Settings.AppLogRetentionDays == nil || *resp.Settings.AppLogRetentionDays != 5 {
		t.Fatalf("expected appLogRetentionDays=5, got %v", resp.Settings.AppLogRetentionDays)
	}
	if resp.Settings.LauncherLogRetentionDays == nil || *resp.Settings.LauncherLogRetentionDays != 3 {
		t.Fatalf("expected launcherLogRetentionDays=3, got %v", resp.Settings.LauncherLogRetentionDays)
	}
	if _, err := os.Stat(oldAppLog); !os.IsNotExist(err) {
		t.Errorf("expected old app log to be pruned on save")
	}
	if _, err := os.Stat(oldLauncherLog); !os.IsNotExist(err) {
		t.Errorf("expected old launcher log to be pruned on save")
	}
}

func TestTailLogFallsBackToLatestArchive(t *testing.T) {
	logDir := t.TempDir()
	s := &Server{cfg: Config{LogDir: logDir}}
	a := &App{ID: "demo", Name: "Demo"}
	appDir := filepath.Dir(s.logPath(a))
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(appDir, "2026-12-20.log"), []byte("prev1\nprev2\n"), 0o644)
	_ = os.WriteFile(s.logPath(a), []byte("cur1\n"), 0o644)

	lines := s.tailLog(a, 5)
	if len(lines) != 3 || lines[0] != "prev1" || lines[2] != "cur1" {
		t.Fatalf("unexpected tailLog output: %v", lines)
	}
}
