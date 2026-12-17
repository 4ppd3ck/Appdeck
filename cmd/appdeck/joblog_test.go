package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The dock colors a finished job by j.ok: a success note passed to finish
// made every green import render red (the "successfully installed but red"
// bug). succeed() is the success tail — note as a line, finish("") — and
// onDone persists whatever the outcome.
func TestJobLogSucceedIsGreenFinishIsRed(t *testing.T) {
	j := &jobLog{}
	j.logf("working…")
	_, done, _, _ := j.snapshot()
	if done {
		t.Fatal("job finished before finish/succeed was called")
	}
	j.succeed("imported and discovered — it appears on the dashboard now")
	lines, done, ok, errText := j.snapshot()
	if !done || !ok || errText != "" {
		t.Fatalf("after succeed: done=%v ok=%v errText=%q", done, ok, errText)
	}
	last := lines[len(lines)-1]
	if !strings.Contains(last, "imported and discovered") {
		t.Errorf("success note not logged as a line: %q", last)
	}

	bad := &jobLog{}
	bad.finish("no app.json at the archive root")
	_, done, ok, errText = bad.snapshot()
	if !done || ok || errText == "" {
		t.Fatalf("after finish(error): done=%v ok=%v errText=%q", done, ok, errText)
	}
}

// Every finished import appends its full log to <logs>/imports.log — the
// onDone hook wires it, the status header says ok/FAILED.
func TestPersistImportLog(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, importsLogName)
	persistImportLog(path, []string{"10:00:00  first", "10:00:01  second"}, true, "")
	persistImportLog(path, []string{"10:01:00  boom"}, false, "hdiutil attach failed")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"first", "second", "boom", "— ok =====", "FAILED: hdiutil attach failed"} {
		if !strings.Contains(text, want) {
			t.Errorf("imports.log missing %q:\n%s", want, text)
		}
	}
}

// Cancel semantics: cancelJob kills the context (a running git clone or
// download dies with it), a second cancel is a no-op, and importCanceled
// settles the import request with the named error.
func TestJobLogCancel(t *testing.T) {
	j := newJobLog()
	if j.Canceled() {
		t.Fatal("fresh job reports canceled")
	}
	select {
	case <-j.Context().Done():
		t.Fatal("fresh job context already canceled")
	default:
	}
	if !j.cancelJob() {
		t.Fatal("cancelJob on a running job must report true")
	}
	if !j.Canceled() {
		t.Fatal("canceled flag not set")
	}
	select {
	case <-j.Context().Done():
	default:
		t.Fatal("context not canceled")
	}
	if j.cancelJob() {
		t.Error("second cancelJob must report false")
	}
	j.succeed("done anyway")
	if j.cancelJob() {
		t.Error("canceling a finished job must report false")
	}
	_, done, ok, errText := j.snapshot()
	if !done || !ok || errText != "" {
		t.Fatalf("finish after cancel still settles the job: done=%v ok=%v errText=%q", done, ok, errText)
	}

	// The shared checkpoint answers the import request with 400 "import
	// canceled" and finishes the job red.
	rec := httptest.NewRecorder()
	c := newJobLog()
	c.cancelJob()
	if !importCanceled(rec, c) {
		t.Fatal("checkpoint ignored a canceled job")
	}
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "import canceled") {
		t.Errorf("checkpoint response: %d %s", rec.Code, rec.Body.String())
	}
	_, done, ok, _ = c.snapshot()
	if !done || ok {
		t.Fatalf("canceled job not finished red: done=%v ok=%v", done, ok)
	}
	// A live job passes the checkpoint untouched.
	rec2 := httptest.NewRecorder()
	if importCanceled(rec2, newJobLog()) {
		t.Error("checkpoint tripped on a live job")
	}
}

// The no-progress watchdog: a job that logs nothing for its stall limit
// cancels itself; a job that keeps logging never trips it.
func TestJobLogStallWatchdog(t *testing.T) {
	j := newJobLog()
	j.setStall(400 * time.Millisecond)
	j.startWatchdog()
	deadline := time.Now().Add(5 * time.Second)
	for !j.Canceled() && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if !j.Canceled() {
		t.Fatal("watchdog never canceled a silent job")
	}
	lines, _, _, _ := j.snapshot()
	if !strings.Contains(strings.Join(lines, "\n"), "no progress for") {
		t.Errorf("watchdog did not explain the auto-cancel:\n%s", strings.Join(lines, "\n"))
	}

	alive := newJobLog()
	alive.setStall(300 * time.Millisecond)
	alive.startWatchdog()
	for i := 0; i < 6; i++ {
		time.Sleep(150 * time.Millisecond)
		alive.logf("still working %d", i) // resets the clock
	}
	if alive.Canceled() {
		t.Error("watchdog canceled a job that was logging progress")
	}
	alive.finish("")
}
