package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/net"
)

func TestParseSchedule(t *testing.T) {
	// Plain daily window.
	sc, err := parseSchedule("09:00-17:00")
	if err != nil {
		t.Fatalf("daily window rejected: %v", err)
	}
	for d := range sc.days {
		if !sc.days[d] {
			t.Errorf("daily window must cover every weekday, %d is off", d)
		}
	}
	if sc.from != 9*60 || sc.to != 17*60 {
		t.Errorf("from/to = %d/%d", sc.from, sc.to)
	}
	// Weekday range and list.
	sc, err = parseSchedule("Mon-Fri 08:30-18:00")
	if err != nil {
		t.Fatalf("weekday range rejected: %v", err)
	}
	if !sc.days[time.Monday] || !sc.days[time.Wednesday] || !sc.days[time.Friday] {
		t.Error("Mon-Fri must cover Mon, Wed, Fri")
	}
	if sc.days[time.Saturday] || sc.days[time.Sunday] {
		t.Error("Mon-Fri must exclude the weekend")
	}
	if sc.from != 8*60+30 {
		t.Errorf("from = %d", sc.from)
	}
	sc, err = parseSchedule("sat,sun 10:00-22:00")
	if err != nil {
		t.Fatalf("weekday list rejected: %v", err)
	}
	if !sc.days[time.Saturday] || !sc.days[time.Sunday] || sc.days[time.Monday] {
		t.Error("sat,sun list parsed wrong")
	}
	// Midnight crossing.
	sc, err = parseSchedule("22:00-02:00")
	if err != nil {
		t.Fatalf("midnight window rejected: %v", err)
	}
	near := time.Date(2026, 1, 5, 23, 30, 0, 0, time.Local) // a Monday night
	if !sc.contains(near) {
		t.Error("23:30 must sit inside a 22:00-02:00 window")
	}
	if sc.contains(time.Date(2026, 1, 6, 12, 0, 0, 0, time.Local)) {
		t.Error("noon must sit outside a 22:00-02:00 window")
	}
	// Errors.
	for _, bad := range []string{"", "9am-5pm", "09:00", "Mon-Fri", "Nodday 09:00-17:00", "09:00-25:00", "a b c"} {
		if _, err := parseSchedule(bad); err == nil {
			t.Errorf("parseSchedule(%q) accepted", bad)
		}
	}
}

func TestScheduleContainsWeekdays(t *testing.T) {
	sc, err := parseSchedule("Mon-Fri 09:00-17:00")
	if err != nil {
		t.Fatal(err)
	}
	// 2026-01-05 is a Monday; 2026-01-10 a Saturday.
	if !sc.contains(time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)) {
		t.Error("Monday 10:00 must be in-window")
	}
	if sc.contains(time.Date(2026, 1, 5, 18, 0, 0, 0, time.UTC)) {
		t.Error("Monday 18:00 must be out of a 09:00-17:00 window")
	}
	if sc.contains(time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC)) {
		t.Error("Saturday must be out of a Mon-Fri window")
	}
}

func TestBusyPorts(t *testing.T) {
	conns := []net.ConnectionStat{
		{Status: "ESTABLISHED", Laddr: net.Addr{Port: 24501}, Raddr: net.Addr{Port: 51234}},
		{Status: "ESTABLISHED", Raddr: net.Addr{Port: 24502}},
		{Status: "LISTEN", Laddr: net.Addr{Port: 24503}},
		{Status: "TIME_WAIT", Laddr: net.Addr{Port: 24501}},
	}
	busy := busyPorts(conns)
	// Both ends count: the app's accepted side shows the port as Laddr, and
	// the client process's own table entry shows it as Raddr. A LISTEN/TIME_WAIT
	// never counts. (The client's ephemeral 51234 lands in the set too — it is
	// never an app port, so matching against it is harmless.)
	if !busy[24501] || !busy[24502] || busy[24503] {
		t.Errorf("busy set wrong: %v", busy)
	}
}

func TestPolicyForOverrideLayering(t *testing.T) {
	dir := t.TempDir()
	s := &Server{cfg: Config{DataDir: dir}}
	s.policyOverrides = map[string]policyOverride{}
	a := &App{ID: "alpha", Lifecycle: "onDemand", StopAfterIdle: 9}
	p := s.policyFor(a)
	if p.Mode != "onDemand" || p.StopAfterIdle != 9 || p.Source != "" {
		t.Errorf("manifest defaults lost: %+v", p)
	}
	s.policyOverrides["alpha"] = policyOverride{Mode: "scheduled", Schedule: "09:00-17:00"}
	p = s.policyFor(a)
	if p.Mode != "scheduled" || p.StopAfterIdle != 9 || p.Schedule != "09:00-17:00" || p.Source != "override" {
		t.Errorf("override layering wrong: %+v", p)
	}
	// Unset manifest values inherit through zero override fields.
	b := &App{ID: "beta"}
	s.policyOverrides["beta"] = policyOverride{StopAfterIdle: 2}
	p = s.policyFor(b)
	if p.Mode != "" || p.StopAfterIdle != 2 || p.idleBudget() != 2*time.Minute {
		t.Errorf("partial override wrong: %+v", p)
	}
}

func TestPolicyOverridePersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "policies.json")
	if got := loadPolicyOverrides(path); len(got) != 0 {
		t.Fatalf("absent file must load empty, got %v", got)
	}
	os.WriteFile(path, []byte(`{"apps":{"alpha":{"mode":"onDemand","stopAfterIdle":7}}}`), 0o644)
	got := loadPolicyOverrides(path)
	if ov := got["alpha"]; ov.Mode != "onDemand" || ov.StopAfterIdle != 7 {
		t.Errorf("round trip lost the override: %+v", ov)
	}
	// A mode written by a newer launcher falls back to inherit, not crash.
	os.WriteFile(path, []byte(`{"apps":{"alpha":{"mode":"quantum"}}}`), 0o644)
	if ov := loadPolicyOverrides(path)["alpha"]; ov.Mode != "" {
		t.Errorf("unknown mode must fall back to inherit, got %q", ov.Mode)
	}
}

func TestLifecycleSetRoute(t *testing.T) {
	dir := t.TempDir()
	a := &App{ID: "alpha", Name: "Alpha", Port: 24501}
	s := &Server{
		cfg:             Config{DataDir: dir, StateFile: filepath.Join(dir, "state.json")},
		apps:            []*App{a},
		byID:            map[string]*App{"alpha": a},
		policyOverrides: map[string]policyOverride{},
	}
	s.policyIdle = map[string]time.Time{}
	s.policyLoopStarted = map[string]bool{}

	body, _ := json.Marshal(map[string]any{"id": "alpha", "mode": "onDemand", "stopAfterIdle": 12})
	rec := httptest.NewRecorder()
	s.serveLifecycleSet(rec, httptest.NewRequest(http.MethodPost, "/api/lifecycle", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/lifecycle = %d: %s", rec.Code, rec.Body.String())
	}

	// The override persisted to disk and answers on the GET path.
	rec = httptest.NewRecorder()
	s.serveLifecycleGet(rec)
	var out struct {
		Apps map[string]appPolicy `json:"apps"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if p := out.Apps["alpha"]; p.Mode != "onDemand" || p.StopAfterIdle != 12 {
		t.Errorf("GET after POST wrong: %+v", p)
	}
	// A fresh Server sees the same override from disk.
	s2 := &Server{cfg: Config{DataDir: dir}}
	s2.policyOverrides = loadPolicyOverrides(s2.policiesPath())
	if p := s2.policyFor(a); p.Mode != "onDemand" || p.StopAfterIdle != 12 || p.Source != "override" {
		t.Errorf("persistence lost across servers: %+v", p)
	}
	// Clear returns to the manifest.
	body, _ = json.Marshal(map[string]any{"id": "alpha", "clear": true})
	rec = httptest.NewRecorder()
	s.serveLifecycleSet(rec, httptest.NewRequest(http.MethodPost, "/api/lifecycle", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("clear = %d: %s", rec.Code, rec.Body.String())
	}
	if p := s.policyFor(a); p.Mode != "" {
		t.Errorf("override not cleared: %+v", p)
	}
	// Bad mode and bad schedule are named 400s, never stored; an unknown
	// app is a 404.
	for _, bad := range []struct {
		body map[string]any
		want int
	}{
		{map[string]any{"id": "alpha", "mode": "quantum"}, 400},
		{map[string]any{"id": "alpha", "mode": "scheduled", "schedule": "nope"}, 400},
		{map[string]any{"id": "ghost", "mode": "always"}, 404},
	} {
		b, _ := json.Marshal(bad.body)
		rec := httptest.NewRecorder()
		s.serveLifecycleSet(rec, httptest.NewRequest(http.MethodPost, "/api/lifecycle", bytes.NewReader(b)))
		if rec.Code != bad.want {
			t.Errorf("bad body %v → %d, want %d", bad.body, rec.Code, bad.want)
		}
	}
}

func TestManifestLifecycleValidation(t *testing.T) {
	write := func(t *testing.T, manifest string) error {
		t.Helper()
		d := t.TempDir()
		if err := os.WriteFile(filepath.Join(d, "app.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := loadAppManifest(d)
		return err
	}
	if err := write(t, `{"id":"a","name":"A","cmd":"x","lifecycle":"onDemand","stopAfterIdle":15}`); err != nil {
		t.Errorf("valid onDemand rejected: %v", err)
	}
	if err := write(t, `{"id":"a","name":"A","cmd":"x","lifecycle":"scheduled","schedule":"Mon-Fri 09:00-17:00"}`); err != nil {
		t.Errorf("valid scheduled rejected: %v", err)
	}
	for _, bad := range []string{
		`{"id":"a","name":"A","cmd":"x","lifecycle":"quantum"}`,
		`{"id":"a","name":"A","cmd":"x","lifecycle":"scheduled"}`,
		`{"id":"a","name":"A","cmd":"x","schedule":"nonsense"}`,
		`{"id":"a","name":"A","cmd":"x","stopAfterIdle":-5}`,
		`{"id":"a","name":"A","cmd":"x","keepAliveLimit":1000}`,
		`{"id":"a","name":"A","cmd":"x","keepAliveDelay":-3}`,
	} {
		if err := write(t, bad); err == nil {
			t.Errorf("bad manifest accepted: %s", bad)
		}
	}
}

func TestLifecycleTickOnDemand(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state.json")
	// A real child process: the idle-stop path actually terminates it.
	child := exec.Command("sleep", "60")
	if err := child.Start(); err != nil {
		t.Skipf("cannot spawn a child process here: %v", err)
	}
	defer func() {
		if child.Process != nil {
			_ = child.Process.Kill()
			_, _ = child.Process.Wait()
		}
	}()
	a := &App{ID: "alpha", Name: "Alpha", Port: 24599, Lifecycle: "onDemand", StopAfterIdle: 5}
	s := &Server{
		cfg:             Config{DataDir: dir, StateFile: state},
		apps:            []*App{a},
		byID:            map[string]*App{"alpha": a},
		policyOverrides: map[string]policyOverride{},
		inflight:        map[string]struct{}{},
		keepAlive:       map[string]chan struct{}{},
		health:          map[string]bool{},
		lanExposed:      map[string]bool{},
	}
	s.policyIdle = map[string]time.Time{}
	s.policyLoopStarted = map[string]bool{}
	// Busy table: the app's port has an established connection.
	s.netConns = func(string) ([]net.ConnectionStat, error) {
		return []net.ConnectionStat{
			{Status: "ESTABLISHED", Laddr: net.Addr{Port: 24599}},
		}, nil
	}
	saveState(state, stateMap{"alpha": {PID: child.Process.Pid, StartedAt: float64(time.Now().Add(-10 * time.Minute).Unix())}})
	s.lifecycleTick()
	if _, seen := s.policyIdle["alpha"]; !seen {
		t.Fatal("a busy app must be stamped as seen")
	}
	if !pidAlive(child.Process.Pid) {
		t.Fatal("a busy app must not be stopped")
	}
	// Quiet table + a fresh stamp: inside the budget, no stop attempt.
	s.netConns = func(string) ([]net.ConnectionStat, error) { return nil, nil }
	s.lifecycleTick()
	if !pidAlive(child.Process.Pid) {
		t.Fatal("an app inside its idle budget must not be stopped")
	}
	// Expire the budget: the tick stops the app for real. The child must be
	// reaped via Wait — a killed-but-unreaped child stays a zombie, which
	// pidAlive honestly reports as alive.
	s.policyIdle["alpha"] = time.Now().Add(-10 * time.Minute)
	s.lifecycleTick()
	done := make(chan error, 1)
	go func() { done <- child.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("the idle stop terminated the child cleanly — expected a signal")
		}
	case <-time.After(15 * time.Second):
		t.Error("an app past its idle budget was not stopped")
		_ = child.Process.Kill()
	}
}
