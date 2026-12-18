//go:build windows

// Windows process helpers for the launcher (mirrors the IS_WINDOWS branches of
// server.py: tasklist/netstat/powershell probes, taskkill kills, and the
// CREATE_NEW_PROCESS_GROUP | CREATE_NO_WINDOW creation flags).

package main

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	ntdll                     = syscall.NewLazyDLL("ntdll.dll")
	ntQueryInformationProcess = ntdll.NewProc("NtQueryInformationProcess")
	kernel32DLL               = syscall.NewLazyDLL("kernel32.dll")
	procGetExitCodeProcess    = kernel32DLL.NewProc("GetExitCodeProcess")
)

const (
	processQueryLimitedInfo  = 0x1000
	processCommandLineInfo   = 60 // PROCESSINFOCLASS ProcessCommandLineInformation
	statusInfoLengthMismatch = 0xC0000004
	stillActiveExitCode      = 259
	errorInvalidParameter    = syscall.Errno(87)
)

// nativeCmdline reads a process's command line without spawning anything:
// OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION) — the one right even an
// unelevated caller gets to an elevated process — then
// NtQueryInformationProcess(ProcessCommandLineInformation). "" when the
// process is gone, protected, or older than Windows 8.1.
func nativeCmdline(pid int) string {
	if pid <= 0 {
		return ""
	}
	h, err := syscall.OpenProcess(processQueryLimitedInfo, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)
	// UNICODE_STRING { USHORT Length; USHORT MaximumLength; PWSTR Buffer; }
	size := uintptr(1024)
	for range 4 {
		buf := make([]byte, size)
		var n uintptr
		st, _, _ := ntQueryInformationProcess.Call(
			uintptr(h), processCommandLineInfo,
			uintptr(unsafe.Pointer(&buf[0])), size, uintptr(unsafe.Pointer(&n)))
		if st == statusInfoLengthMismatch {
			size += 4096
			continue
		}
		if st != 0 || n < 16 {
			return ""
		}
		length := *(*uint16)(unsafe.Pointer(&buf[0]))
		ptr := *(**uint16)(unsafe.Pointer(&buf[8]))
		if ptr == nil || length == 0 {
			return ""
		}
		return strings.TrimSpace(syscall.UTF16ToString(unsafe.Slice(ptr, int(length)/2)))
	}
	return ""
}

// createNoWindow is subprocess.CREATE_NO_WINDOW from the Python version
// (not exported by Go's syscall package).
const createNoWindow = 0x08000000

// appBinaryProblem gates Windows app starts on windowsExeProblem
// (priv_common.go): a binary Windows cannot load fails with a diagnosis
// instead of the opaque "%1 is not a valid Win32 application".
func appBinaryProblem(path string) string { return windowsExeProblem(path) }

// junctionFallback backs up makeDirLink (appstorage.go) when os.Symlink is
// refused — symlinks need developer mode or admin on Windows, directory
// junctions need neither and behave the same for whole-directory indirection.
func junctionFallback(link, target string, symErr error) error {
	cmd := exec.Command("cmd", "/d", "/c", "mklink", "/j", link, target)
	hideWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("symlink: %v; junction: %v (%s)", symErr, err, lastN(strings.TrimSpace(string(out)), 160))
	}
	return nil
}

// hideWindow keeps helper commands (tasklist, netstat, powershell, the
// browser opener, go build) from flashing a console window. It matters most in
// the windowsgui build, where the launcher itself has no console and every
// console child would otherwise allocate a visible one.
func hideWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}

// showErrorMessage surfaces fatal startup errors in the windowsgui build,
// where there is no console to print them to. No-op cost in console builds.
func showErrorMessage(title, msg string) {
	user32 := syscall.NewLazyDLL("user32.dll")
	box := user32.NewProc("MessageBoxW")
	tptr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	mptr, err := syscall.UTF16PtrFromString(msg)
	if err != nil {
		return
	}
	// HWND 0, MB_ICONERROR (0x10) — fire and forget.
	_, _, _ = box.Call(0, uintptr(unsafe.Pointer(mptr)), uintptr(unsafe.Pointer(tptr)), 0x10)
}

// processSysProcAttr keeps managed apps out of the launcher's console and in
// their own process group; closing the launcher console must not deliver
// CTRL_CLOSE_EVENT to the apps (Python _app_creationflags).
func processSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | createNoWindow,
	}
}

// shellCommand mirrors Python _shell_command on Windows.
func shellCommand(cmd string) []string {
	return []string{"cmd.exe", "/d", "/s", "/c", cmd}
}

// normalizeAppCommand mirrors Python _normalize_app_command on Windows.
func normalizeAppCommand(cmd string) string {
	fixed := strings.Replace(cmd, "exec ", "", 1)
	return strings.ReplaceAll(fixed, "python3", "python")
}

// shellSafePath returns an 8.3 short path when the path contains spaces, so
// the command string survives cmd.exe quote stripping (callers build
// "<path> --args" style command lines).
func shellSafePath(p string) string {
	if !strings.Contains(p, " ") {
		return p
	}
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	getShort := kernel32.NewProc("GetShortPathNameW")
	ptr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return p
	}
	buf := make([]uint16, 1024)
	n, _, _ := getShort.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if n == 0 || n > uintptr(len(buf)) {
		return p
	}
	return syscall.UTF16ToString(buf[:n])
}

// nativePidAlive checks whether pid is running without spawning tasklist.
// OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION) works even for elevated
// child processes; ERROR_INVALID_PARAMETER means the PID does not exist.
func nativePidAlive(pid int) (alive, ok bool) {
	if pid <= 0 {
		return false, true
	}
	h, err := syscall.OpenProcess(processQueryLimitedInfo, false, uint32(pid))
	if err != nil {
		if errors.Is(err, errorInvalidParameter) {
			return false, true
		}
		return false, false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	r1, _, _ := procGetExitCodeProcess.Call(uintptr(h), uintptr(unsafe.Pointer(&code)))
	if r1 == 0 {
		return false, false
	}
	return code == stillActiveExitCode, true
}

// pidAlive reports whether pid is currently alive on Windows. It uses the
// fast native Win32 check first and falls back to `tasklist /FO CSV /NH`
// only when OpenProcess cannot inspect the PID (e.g. access denied).
func pidAlive(pid int) bool {
	if alive, ok := nativePidAlive(pid); ok {
		return alive
	}
	out, err := runCommand(5*time.Second, "tasklist", "/FO", "CSV", "/NH")
	if err != nil {
		return false
	}
	want := strconv.Itoa(pid)
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, `"PID"`) {
			continue
		}
		csv := strings.Trim(strings.TrimSpace(line), `"`)
		parts := strings.Split(csv, `","`)
		if len(parts) >= 2 && strings.TrimSpace(parts[1]) == want {
			return true
		}
	}
	return false
}

var (
	netstatMu    sync.Mutex
	netstatOut   string
	netstatOK    bool
	netstatAt    time.Time
	netstatSleep bool
)

// netstatSnapshot returns the `netstat -ano -p tcp` table, shared for a
// short moment: a status poll asks for every running app's listener PIDs
// back to back, and one netstat run (~0.3 s) answering them all keeps
// GET /api/apps well under the 2-3 s sibling apps allow for peer
// discovery. A call arriving mid-refresh reuses the previous table rather
// than queue behind it.
const netstatCacheTTL = 2 * time.Second

func netstatSnapshot() (string, bool) {
	netstatMu.Lock()
	if netstatOK && time.Since(netstatAt) < netstatCacheTTL {
		out := netstatOut
		netstatMu.Unlock()
		return out, true
	}
	if netstatSleep {
		out, ok := netstatOut, netstatOK
		netstatMu.Unlock()
		return out, ok
	}
	netstatSleep = true
	netstatMu.Unlock()
	out, err := runCommand(5*time.Second, "netstat", "-ano", "-p", "tcp")
	netstatMu.Lock()
	netstatSleep = false
	netstatAt = time.Now()
	if err == nil {
		netstatOut, netstatOK = out, true
	} else {
		netstatOK = false // never serve a stale table as current on failure
	}
	netstatMu.Unlock()
	return out, err == nil
}

// listenerPIDs mirrors Python listener_pids on Windows: parse
// `netstat -ano -p tcp`, dedupe while preserving order.
func listenerPIDs(port int) []int {
	out, ok := netstatSnapshot()
	if !ok {
		return nil
	}
	want := strconv.Itoa(port)
	seen := make(map[int]bool)
	var pids []int
	for _, line := range strings.Split(out, "\n") {
		parts := strings.Fields(line)
		if len(parts) < 5 || parts[0] != "TCP" {
			continue
		}
		if !strings.Contains(parts[1], ":") {
			continue
		}
		if local := parts[1][strings.LastIndex(parts[1], ":")+1:]; local != want {
			continue
		}
		if parts[3] != "LISTENING" {
			continue
		}
		pid, convErr := strconv.Atoi(parts[4])
		if convErr != nil {
			continue
		}
		if !seen[pid] {
			seen[pid] = true
			pids = append(pids, pid)
		}
	}
	return pids
}

// procCmdline mirrors Python proc_cmdline on Windows: the raw command line,
// or "" when unavailable (rendered as null in JSON). Read straight from the
// process (NtQueryInformationProcess) — the PowerShell fallback costs about
// a second per call, which multiplied by the running apps put GET /api/apps
// over sibling apps' peer-discovery timeouts.
func procCmdline(pid int) string {
	if cmdline := nativeCmdline(pid); cmdline != "" {
		return cmdline
	}
	out, err := runCommand(5*time.Second, "powershell", "-NoProfile", "-Command",
		fmt.Sprintf(`(Get-CimInstance Win32_Process -Filter "ProcessId = %d").CommandLine`, pid))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// runTaskkillOutput executes taskkill hidden, returning combined output and
// spawn errors while collapsing expected *exec.ExitError (non-zero taskkill
// exit such as PID already gone or soft-kill refused) into exitCode.
func runTaskkillOutput(args ...string) (out string, exitCode int, err error) {
	cmd := exec.Command("taskkill", args...)
	hideWindow(cmd)
	raw, runErr := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		return string(raw), exitErr.ExitCode(), nil
	}
	return string(raw), 0, runErr
}

// runTaskkill ignores nonzero exit codes (Python check=False) but reports
// spawn failures (Python OSError).
func runTaskkill(args ...string) error {
	_, _, err := runTaskkillOutput(args...)
	return err
}

// taskkillRefusedSoft reports whether a soft taskkill (without /F) refused to
// signal the process — e.g. console/background Go services with no window loop
// immediately exit 128 ("This process can only be terminated forcefully (with /F option)").
func taskkillRefusedSoft(pid int, exitCode int, out string) bool {
	if exitCode == 0 {
		return false
	}
	return strings.Contains(out, "/F") || (exitCode == 128 && pidAlive(pid))
}

// killTree is Python _kill_group on Windows. Without /F taskkill asks the
// app to close (WM_CLOSE), giving GUI apps a chance to save. Headless console
// processes immediately refuse soft taskkill (exit 128, "/F" required); escalate
// to killTreeForce right away instead of burning stopApp's 5s grace poll.
func killTree(pid int) {
	out, code, _ := runTaskkillOutput("/PID", strconv.Itoa(pid), "/T")
	if taskkillRefusedSoft(pid, code, out) {
		killTreeForce(pid)
	}
}

// killTreeForce is the "still alive after the graceful close" escalation:
// the forced tree kill.
func killTreeForce(pid int) { _ = runTaskkill("/PID", strconv.Itoa(pid), "/T", "/F") }

// killProc kills a single listener PID (graceful, no /F, no /T), escalating
// immediately if Windows refuses a soft kill on a console/headless process.
func killProc(pid int) error {
	out, code, err := runTaskkillOutput("/PID", strconv.Itoa(pid))
	if err != nil {
		return err
	}
	if taskkillRefusedSoft(pid, code, out) {
		return runTaskkill("/PID", strconv.Itoa(pid), "/F")
	}
	return nil
}

// killProcForce is the listener escalation: the forced kill.
func killProcForce(pid int) { _ = runTaskkill("/PID", strconv.Itoa(pid), "/F") }
