//go:build windows

package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The per-app status calls (listener PIDs, command line) used to spawn one
// netstat and one PowerShell each; a dashboard poll over the running apps
// then took longer than sibling apps allow for peer discovery (2-3 s).
// One snapshot must answer the whole burst, and the command line must come
// from the native read, not PowerShell.
//
// Whether listenerPIDs finds a given listener is the OS's call: some
// Insider builds hide LISTENING rows from non-elevated enumeration (the
// launcher's running-detection uses a TCP connect and is unaffected).
func TestStatusProbesFastBurst(t *testing.T) {
	start := time.Now()
	if _, ok := netstatSnapshot(); !ok {
		t.Fatal("netstat snapshot failed")
	}
	if cold := time.Since(start); cold > 2500*time.Millisecond {
		t.Errorf("cold netstat snapshot took %s", cold)
	}

	start = time.Now()
	for range 10 {
		_ = listenerPIDs(1) // rows or not, every call must hit the snapshot
	}
	if burst := time.Since(start); burst > 500*time.Millisecond {
		t.Errorf("10 listenerPIDs calls took %s; the netstat snapshot is not shared", burst)
	}

	// fail-fast mid-refresh: a call while a snapshot is being taken reuses
	// the previous table instead of queueing behind it
	go func() { _, _ = netstatSnapshot() }()
	if _, ok := netstatSnapshot(); !ok {
		t.Error("concurrent snapshot call failed instead of reusing the table")
	}

	cmd := exec.Command(os.Args[0], "-test.run=TestHelperProcess")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	start = time.Now()
	line := procCmdline(cmd.Process.Pid)
	if el := time.Since(start); el > time.Second {
		t.Errorf("procCmdline took %s; the PowerShell fallback ran instead of the native read", el)
	}
	if want := "-test.run=TestHelperProcess"; !strings.Contains(line, want) {
		t.Errorf("procCmdline = %q, want it to contain %q", line, want)
	}
	if procCmdline(0) != "" || nativeCmdline(0) != "" {
		t.Error("pid 0 has no command line")
	}
	if gone := nativeCmdline(-1); gone != "" {
		t.Errorf("nativeCmdline(-1) = %q, want \"\"", gone)
	}
}

// TestHelperProcess exists so the test can spawn a child whose command line
// is known (go test runs it as a no-op with this -test.run value).
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_KILL_HELPER") == "1" {
		time.Sleep(15 * time.Second)
	}
}

func TestTaskkillRefusedSoft(t *testing.T) {
	if !taskkillRefusedSoft(os.Getpid(), 128, "Reason: This process can only be terminated forcefully (with /F option).") {
		t.Fatal("expected /F hint to trigger soft-kill refusal")
	}
	if taskkillRefusedSoft(os.Getpid(), 0, "") {
		t.Fatal("expected exit code 0 not to trigger refusal")
	}
}

func TestKillTreeConsoleFast(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(os.Environ(), "GO_WANT_KILL_HELPER=1")
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()

	start := time.Now()
	killTree(cmd.Process.Pid)
	select {
	case <-waitDone:
	case <-time.After(3 * time.Second):
		out, code, rerr := runTaskkillOutput("/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
		_ = cmd.Process.Kill()
		t.Fatalf("killTree did not terminate console child within 3s (elapsed=%v forceOut=%q code=%d err=%v)", time.Since(start), out, code, rerr)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("killTree took %v on console child, expected immediate /F escalation", elapsed)
	}
}

func TestNativePidAlive(t *testing.T) {
	if alive, ok := nativePidAlive(os.Getpid()); !ok || !alive {
		t.Fatalf("nativePidAlive(self) = (%v, %v), want (true, true)", alive, ok)
	}
	if alive, ok := nativePidAlive(0); !ok || alive {
		t.Fatalf("nativePidAlive(0) = (%v, %v), want (false, true)", alive, ok)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	_ = cmd.Wait()
	start := time.Now()
	alive, ok := nativePidAlive(pid)
	if el := time.Since(start); el > 100*time.Millisecond {
		t.Errorf("nativePidAlive took %s, want fast native lookup", el)
	}
	if !ok || alive {
		t.Fatalf("nativePidAlive(exited %d) = (%v, %v), want (false, true)", pid, alive, ok)
	}
}
