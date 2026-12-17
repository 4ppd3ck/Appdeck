package main

import (
	"path/filepath"
	"testing"
	"time"
)

// Usage stats: a start bumps count + lastStarted, a stop folds wall time in,
// and both survive a reload from disk. Everything routes through the same
// usage.json the /api/apps fields read.
func TestUsageRecording(t *testing.T) {
	dir := t.TempDir()
	s := &Server{cfg: Config{DataDir: dir}}

	s.recordAppStart("alpha")
	s.recordAppStart("alpha")
	s.recordAppStop("alpha", float64(time.Now().Add(-90*time.Second).UnixNano())/1e9)

	u := s.readUsage("alpha")
	if u.RunCount != 2 {
		t.Errorf("RunCount = %d, want 2", u.RunCount)
	}
	if u.LastStarted <= 0 {
		t.Error("LastStarted was not recorded")
	}
	if u.SecondsRun < 80 || u.SecondsRun > 95 {
		t.Errorf("SecondsRun = %.1f, want ~90", u.SecondsRun)
	}

	// A stop without a state entry (external instance) records nothing.
	s.recordAppStop("beta", 0)
	if u := s.readUsage("beta"); u.SecondsRun != 0 || u.RunCount != 0 {
		t.Errorf("beta should have empty stats, got %+v", u)
	}

	// Persisted: a fresh server over the same data dir sees the same row.
	if got := loadUsage(dir)["alpha"]; got.RunCount != 2 {
		t.Errorf("usage.json did not persist RunCount, got %+v", got)
	}
	if filepath.Base(usagePath(dir)) != "usage.json" {
		t.Error("usage file lives beside state.json as usage.json")
	}
}
