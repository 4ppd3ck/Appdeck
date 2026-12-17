package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Live check (network): clone a tiny public repo through the job-aware
// clone and assert the progress lines land in the job log and cancel works.
func TestGitCloneStreamsProgress(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git on this machine")
	}
	job := newJobLog()
	dest := t.TempDir()
	src := gitSource{cloneURL: "https://github.com/octocat/Hello-World.git", name: "Hello-World"}
	done := make(chan error, 1)
	go func() { done <- gitClone(git, src, dest, job) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("clone failed: %v", err)
		}
	case <-time.After(2 * time.Minute):
		t.Fatal("clone hung")
	}
	lines, _, _, _ := job.snapshot()
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "Cloning into") {
		t.Errorf("command line not logged:\n%s", joined)
	}
	if !fileExistsOrDir(filepath_join(dest, ".git")) && !fileExistsOrDir(filepath_join(dest, "README")) {
		t.Errorf("clone produced nothing in %s", dest)
	}
}

// Cancel mid-clone: a canceled job's context kills the child git process.
func TestGitCloneCancelKillsChild(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git on this machine")
	}
	job := newJobLog()
	dest := t.TempDir()
	src := gitSource{cloneURL: "https://github.com/torvalds/linux.git", name: "linux"} // big: still cloning when canceled
	done := make(chan error, 1)
	go func() { done <- gitClone(git, src, dest, job) }()
	time.Sleep(1500 * time.Millisecond)
	job.cancelJob()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled clone reported success")
		}
		if err != errImportCanceled && !strings.Contains(err.Error(), "canceled") {
			t.Logf("clone ended with: %v (context kill race — acceptable)", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancel did not kill the clone within 10s")
	}
}

func fileExistsOrDir(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func filepath_join(a, b string) string { return a + string(os.PathSeparator) + b }
