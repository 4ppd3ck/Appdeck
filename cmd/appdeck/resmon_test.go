package main

import (
	"os"
	"testing"
	"time"
)

func TestTreeClosure(t *testing.T) {
	// sh shim → python → worker; an unrelated proc; an orphan whose parent
	// (999) is not in the table; pid 1/init always out unless rooted there.
	parent := map[int]int{
		100: 1,   // app root (sh shim)
		101: 100, // python child
		102: 101, // grandchild
		200: 1,   // unrelated
		300: 999, // orphaned grandchild — unreachable from the root
	}
	got := treeClosure(parent, []int{100})
	want := []int{100, 101, 102}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	// A cycle (pid 5 ↔ pid 6) must not hang or duplicate.
	cyc := map[int]int{5: 6, 6: 5, 5 - 1: 0}
	got = treeClosure(cyc, []int{5})
	if len(got) != 2 || got[0] != 5 || got[1] != 6 {
		t.Errorf("cycle walk broken: %v", got)
	}
}

func TestSamplePIDSelf(t *testing.T) {
	smp, ok := samplePID(os.Getpid())
	if !ok {
		t.Fatal("sampling our own process failed")
	}
	if smp.rssBytes == 0 {
		t.Error("RSS is 0 for a live process")
	}
	if smp.createdMS <= 0 || smp.createdMS > time.Now().UnixMilli()+60_000 {
		t.Errorf("createTime implausible: %d", smp.createdMS)
	}
	if smp.threads <= 0 {
		t.Error("thread count implausible")
	}
	// A dead/never PID reads as gone — pid 0 is never a real process here.
	if _, ok := samplePID(0); ok {
		t.Error("pid 0 sampled as alive")
	}
}

func TestResmonCacheRoundTrip(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	s.resCache = map[string]appResources{"alpha": {PID: 42, RSSMB: 12.5, CPUPercent: 3}}
	s.resCPULast = map[int]float64{42: 1.25}
	s.resLast = time.Now()
	if r := s.appResFor("alpha"); r == nil || r.PID != 42 || r.RSSMB != 12.5 {
		t.Errorf("appResFor = %+v", r)
	}
	if r := s.appResFor("missing"); r != nil {
		t.Errorf("unknown app returned %+v", r)
	}
	snap := s.resourcesSnapshot()
	if len(snap) != 1 || snap["alpha"].PID != 42 {
		t.Errorf("snapshot = %+v", snap)
	}
	// Mutating the copy must not touch the cache.
	mut := snap["alpha"]
	mut.RSSMB = 0
	snap["alpha"] = mut
	if s.appResFor("alpha").RSSMB != 12.5 {
		t.Error("snapshot is not a copy")
	}
	if s.resUpdatedAt() == 0 {
		t.Error("resUpdatedAt stayed 0 despite a stored tick")
	}
}

func TestAppStatusCarriesResources(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	s.resCache = map[string]appResources{}
	s.resCPULast = map[int]float64{}
	// A desktop app "running" = its process alive — our own PID, stamped now.
	a := &App{ID: "desk", Name: "Desk", Desktop: true}
	st := stateMap{"desk": {PID: os.Getpid(), StartedAt: float64(time.Now().Unix())}}
	out := s.appStatus(a, st)
	if out.Resources != nil {
		t.Errorf("fresh server must report no sample, got %+v", out.Resources)
	}
	s.resCache["desk"] = appResources{PID: os.Getpid(), RSSMB: 3.25, Procs: 1}
	out = s.appStatus(a, st)
	if out.Resources == nil || out.Resources.RSSMB != 3.25 {
		t.Errorf("cached sample not embedded: %+v", out.Resources)
	}
	// A stopped app never carries a sample.
	st["desk"] = stateEntry{PID: 0}
	out = s.appStatus(a, st)
	if out.Running || out.Resources != nil {
		t.Errorf("stopped app reports running=%v res=%+v", out.Running, out.Resources)
	}
}
