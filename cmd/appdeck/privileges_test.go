package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestPrivilegeOverridesLayering(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	s.byID = map[string]*App{}
	apps := []*App{
		{ID: "sentinel", Binary: "sentinel"},                                 // manifest-off, user-on
		{ID: "descale", Binary: "descale", Privileges: []string{"elevated"}}, // manifest-on, user-off
		{ID: "gone", Binary: "x"},                                            // override for a dead id
	}
	if err := os.WriteFile(s.privilegeOverridesFile(), []byte(`{"sentinel": true, "descale": false, "gone": true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s.applyPrivilegeOverrides(apps)

	if !apps[0].privilegeElevated() {
		t.Error("user-on override must elevate a manifest-off app")
	}
	if apps[1].privilegeElevated() {
		t.Error("user-off override must clear a manifest-on app")
	}
}

func TestPrivilegedLaunchGates(t *testing.T) {
	if !privilegedLaunch(&App{Binary: "x", Privileges: []string{"elevated"}}) {
		t.Error("elevated binary app must take the privileged path on every OS (TCC bundle / UAC / pkexec-sudo)")
	}
	if privilegedLaunch(&App{Privileges: []string{"elevated"}}) {
		t.Error("no binary → no privileged path (static/cmd apps launch as before)")
	}
	if privilegedLaunch(&App{Binary: "x"}) {
		t.Error("no privilege → no privileged launch")
	}
}

// TestServePrivilegeToggleSaved covers the not-running path of the toggle:
// the choice persists, the in-memory flag flips, and the note says the
// change lands at the app's next start. A busy app refuses instead of
// toggling mid-action.
func TestServePrivilegeToggleSaved(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	s.byID = map[string]*App{}
	// Dir must be absolute (a real app's folder always is): the privilege
	// bundle is derived from it, and a relative "" would drop sentinel.app
	// into the test's working directory.
	app := &App{ID: "sentinel", Binary: "sentinel", Dir: t.TempDir()}
	s.apps = []*App{app}
	s.byID[app.ID] = app

	post := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/privilege", strings.NewReader(body))
		// readBodyInto trusts the Content-Length header; NewRequest only
		// sets the field, so the header goes in by hand.
		r.Header.Set("Content-Length", strconv.Itoa(len(body)))
		r.RemoteAddr = "127.0.0.1:4242" // fromLocalMachine must see a loopback peer
		w := httptest.NewRecorder()
		s.servePrivilegeToggle(w, r)
		return w
	}

	w := post(`{"id":"sentinel","enabled":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var out struct {
		OK   bool   `json:"ok"`
		Note string `json:"note"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || !strings.Contains(out.Note, "next start") {
		t.Errorf("ok/note = %v / %q — a stopped app must get the applies-at-next-start note", out.OK, out.Note)
	}
	if !app.privilegeElevated() {
		t.Error("the toggle must flip the in-memory privilege")
	}
	if ov := s.loadPrivilegeOverrides(); !ov[app.ID] {
		t.Error("the choice must land in tcc.json")
	}

	s.inflight = map[string]struct{}{app.ID: {}}
	if w := post(`{"id":"sentinel","enabled":false}`); w.Code != http.StatusConflict {
		t.Errorf("busy toggle status = %d, want 409", w.Code)
	}
	if !app.privilegeElevated() {
		t.Error("a refused toggle must not change the app")
	}
}

// TestServePrivilegeToggleWithoutBinary covers the static/cmd-app path: the
// choice saves (an update that adds a binary picks it up) but the note says
// plainly that nothing elevates without a binary of the app's own — the
// toggle must never silently pretend a no-op worked.
func TestServePrivilegeToggleWithoutBinary(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	s.byID = map[string]*App{}
	app := &App{ID: "staticsite"} // no Binary — launcher-hosted static app
	s.apps = []*App{app}
	s.byID[app.ID] = app

	body := `{"id":"staticsite","enabled":true}`
	r := httptest.NewRequest(http.MethodPost, "/api/privilege", strings.NewReader(body))
	r.Header.Set("Content-Length", strconv.Itoa(len(body)))
	r.RemoteAddr = "127.0.0.1:4242"
	w := httptest.NewRecorder()
	s.servePrivilegeToggle(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var out struct {
		OK   bool   `json:"ok"`
		Note string `json:"note"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK {
		t.Errorf("ok = false: %s", w.Body.String())
	}
	if !strings.Contains(out.Note, "no binary of its own") {
		t.Errorf("note = %q — a binary-less app must be told elevation has no effect", out.Note)
	}
	if !app.privilegeElevated() {
		t.Error("the choice still saves in memory for when the app gains a binary")
	}
	if ov := s.loadPrivilegeOverrides(); !ov[app.ID] {
		t.Error("the choice still saves in tcc.json for when the app gains a binary")
	}
}

func TestLoadAppManifestFiltersUnknownPrivileges(t *testing.T) {
	dir := t.TempDir()
	m := `{"id":"x","name":"X","binary":"x.bin","privileges":["elevated","time-travel"]}`
	if err := os.WriteFile(filepath.Join(dir, "app.json"), []byte(m), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("loadAppManifest: %v", err)
	}
	if len(a.Privileges) != 1 || a.Privileges[0] != "elevated" {
		t.Errorf("privileges = %v, want [elevated] — unknown names drop, known ones keep working", a.Privileges)
	}
}

func TestLauncherSettingsRoundTrip(t *testing.T) {
	s := &Server{cfg: Config{DataDir: t.TempDir(), Host: "127.0.0.1"}}
	s.byID = map[string]*App{}
	init := s.loadLauncherSettings()
	if init.DashboardLoopback == nil || !*init.DashboardLoopback {
		t.Error("defaults must be loopback-only (this computer only)")
	}
	if !s.loopbackOnly.Load() {
		t.Error("request-path cache must default to loopback-only")
	}
	off := false
	s.saveLauncherSettings(launcherSettings{DashboardLoopback: &off})
	reloaded := s.loadLauncherSettings()
	if reloaded.DashboardLoopback == nil || *reloaded.DashboardLoopback {
		t.Error("saved network-access flag (dashboardLoopback=false) must reload")
	}
	if s.loopbackOnly.Load() {
		t.Error("the request-path cache must reflect network access switched on")
	}
	var got launcherSettings
	data, _ := os.ReadFile(s.launcherSettingsFile())
	_ = json.Unmarshal(data, &got)
	if got.DashboardLoopback == nil || *got.DashboardLoopback {
		t.Error("launcher.json on disk must carry dashboardLoopback=false")
	}
}

func TestDefaultConfigHostAndLANToken(t *testing.T) {
	t.Setenv("HOST", "")
	t.Setenv("LAUNCHER_LAN_TOKEN", "secret-token")
	cfg := DefaultConfig()
	if cfg.Host != "127.0.0.1" {
		t.Errorf("default Host = %q, want 127.0.0.1", cfg.Host)
	}
	if cfg.LANToken != "secret-token" {
		t.Errorf("LANToken = %q, want secret-token", cfg.LANToken)
	}
	t.Setenv("HOST", "0.0.0.0")
	cfg2 := DefaultConfig()
	if cfg2.Host != "0.0.0.0" {
		t.Errorf("HOST=0.0.0.0 override = %q, want 0.0.0.0", cfg2.Host)
	}
}

func TestLANTokenEnforcedOnDefaultConfig(t *testing.T) {
	t.Setenv("LAUNCHER_LAN_TOKEN", "lan-secret")
	cfg := DefaultConfig()
	s := &Server{cfg: cfg, byID: map[string]*App{}}

	for _, path := range []string{"/api/lifecycle", "/api/permissions", "/api/featured/template"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
		req.Host = "192.168.1.50:9090"
		req.RemoteAddr = "192.168.1.10:55555"
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("POST %s without token = %d, want 403 (embeddedBuild=%v)", path, rec.Code, embeddedBuild)
		}
	}
}

func TestForeignBinaryReason(t *testing.T) {
	elf := append([]byte{0x7F, 'E', 'L', 'F'}, make([]byte, 16)...)
	pe := append([]byte("MZ"), make([]byte, 64)...)
	macho := []byte{0xCF, 0xFA, 0xED, 0xFE, 0, 0, 0, 0}

	switch runtime.GOOS {
	case "darwin":
		if got := foreignBinaryReason(elf); got != "a Linux ELF binary" {
			t.Errorf("ELF on darwin = %q", got)
		}
		if got := foreignBinaryReason(pe); got != "a Windows PE binary" {
			t.Errorf("PE on darwin = %q", got)
		}
		if got := foreignBinaryReason(macho); got != "" {
			t.Errorf("Mach-O on darwin = %q, want accepted", got)
		}
	case "linux":
		if got := foreignBinaryReason(macho); got != "a macOS Mach-O binary" {
			t.Errorf("Mach-O on linux = %q", got)
		}
		if got := foreignBinaryReason(elf); got != "" {
			t.Errorf("ELF on linux = %q, want accepted", got)
		}
	case "windows":
		if got := foreignBinaryReason(elf); got != "a Linux ELF binary" {
			t.Errorf("ELF on windows = %q", got)
		}
		if got := foreignBinaryReason(pe); got != "" {
			t.Errorf("PE on windows = %q, want accepted", got)
		}
	}
}

func TestForeignArchReason(t *testing.T) {
	host := runtime.GOARCH

	// ELF e_machine amd64 (62) at offset 18.
	elfAMD := append([]byte{0x7F, 'E', 'L', 'F'}, make([]byte, 16)...)
	elfAMD[18], elfAMD[19] = 62, 0
	// ELF e_machine arm64 (183).
	elfARM := append([]byte{0x7F, 'E', 'L', 'F'}, make([]byte, 16)...)
	elfARM[18], elfARM[19] = 183, 0

	switch host {
	case "arm64":
		if got := foreignArchReason(elfAMD); got != "linux/amd64" {
			t.Errorf("amd64 ELF on arm64 = %q, want refused", got)
		}
		if got := foreignArchReason(elfARM); got != "" {
			t.Errorf("arm64 ELF on arm64 = %q, want accepted", got)
		}
	case "amd64":
		if got := foreignArchReason(elfARM); got != "linux/arm64" {
			t.Errorf("arm64 ELF on amd64 = %q, want refused", got)
		}
		if got := foreignArchReason(elfAMD); got != "" {
			t.Errorf("amd64 ELF on amd64 = %q, want accepted", got)
		}
	}

	// Mach-O thin arm64 (cputype 0x0100000C at offset 4, LE magic).
	machoARM := []byte{0xCF, 0xFA, 0xED, 0xFE, 0x0C, 0x00, 0x00, 0x01}
	machoX64 := []byte{0xCF, 0xFA, 0xED, 0xFE, 0x07, 0x00, 0x00, 0x01}
	if runtime.GOOS == "darwin" {
		switch host {
		case "arm64":
			if got := foreignArchReason(machoARM); got != "" {
				t.Errorf("arm64 Mach-O on arm64 = %q, want accepted", got)
			}
			if got := foreignArchReason(machoX64); got != "" {
				t.Errorf("x86_64 Mach-O on arm64 = %q, want accepted (Rosetta)", got)
			}
		case "amd64":
			if got := foreignArchReason(machoARM); got != "macOS arm64" {
				t.Errorf("arm64 Mach-O on amd64 = %q, want refused", got)
			}
			if got := foreignArchReason(machoX64); got != "" {
				t.Errorf("x86_64 Mach-O on amd64 = %q, want accepted", got)
			}
		}
	}

	// Windows PE machine field: e_lfanew → PE\0\0 → machine amd64 (0x8664).
	pe := make([]byte, 0x80)
	pe[0], pe[1] = 'M', 'Z'
	pe[0x3C] = 0x40 // e_lfanew = 0x40
	copy(pe[0x40:0x44], []byte("PE\x00\x00"))
	pe[0x44], pe[0x45] = 0x64, 0x86
	switch host {
	case "arm64":
		if runtime.GOOS == "windows" && foreignArchReason(pe) != "windows/amd64" {
			t.Errorf("amd64 PE on windows/arm64 = %q, want refused", foreignArchReason(pe))
		}
		// On darwin/linux the format check already refused the PE.
	case "amd64":
		if runtime.GOOS == "windows" && foreignArchReason(pe) != "" {
			t.Errorf("amd64 PE on windows/amd64 = %q, want accepted", foreignArchReason(pe))
		}
	}

	// Garbage stays fail-open.
	if got := foreignArchReason([]byte("not a binary at all")); got != "" {
		t.Errorf("garbage = %q, want empty", got)
	}
}

func TestVerifyReleaseChecksumAndProvenance(t *testing.T) {
	body := []byte("portable-binary-bytes")
	sum := sha256HexForTest(body)
	rel := &ghReleaseInfo{Tag: "1.2.3", Assets: []releaseAsset{
		{Name: "tool-1.2.3-x64.7z", URL: "http://x/tool.7z", Size: int64(len(body))},
		{Name: "tool-1.2.3-x64.7z.sha256", URL: "http://x/tool.7z.sha256"},
	}}
	asset := rel.Assets[0]

	if !releaseHasChecksum(rel, asset) {
		t.Fatal("sidecar not found")
	}
	// Point the fetcher at a local server serving the good and bad sums.
	good := sum + "  tool-1.2.3-x64.7z\n"
	bad := "0000...0000  tool-1.2.3-x64.7z\n"
	srv := newChecksumTestServer(t, map[string]string{
		"/tool.7z.sha256": good,
		"/bad.sha256":     bad,
	})
	defer srv.Close()
	rel.Assets[1].URL = srv.URL + "/tool.7z.sha256"
	if err := verifyReleaseChecksum(rel, asset, body, nil); err != nil {
		t.Errorf("matching checksum rejected: %v", err)
	}
	// Provenance lands in the app folder with the observed hash (written
	// while the good sidecar is wired, so Verified reflects a real check).
	dir := t.TempDir()
	writeReleaseProvenance(dir, "owner/repo", rel, asset, body)
	pdata, err := os.ReadFile(filepath.Join(dir, "provenance.json"))
	if err != nil {
		t.Fatalf("provenance.json: %v", err)
	}
	var p releaseProvenance
	if err := json.Unmarshal(pdata, &p); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if p.Repo != "owner/repo" || p.Tag != "1.2.3" || p.Asset != asset.Name || p.SHA256 != sum {
		t.Errorf("provenance = %+v", p)
	}
	if !p.Verified {
		t.Error("good sidecar existed — provenance must record Verified")
	}

	rel.Assets[1].URL = srv.URL + "/bad.sha256"
	if err := verifyReleaseChecksum(rel, asset, body, nil); err == nil {
		t.Error("mismatching checksum accepted")
	}

	// No sidecar → no verification, no failure.
	bare := &ghReleaseInfo{Tag: "1.2.3", Assets: []releaseAsset{asset}}
	if releaseHasChecksum(bare, asset) {
		t.Error("bare release must report no checksum")
	}
	if err := verifyReleaseChecksum(bare, asset, body, nil); err != nil {
		t.Errorf("no-sidecar verify = %v, want nil", err)
	}

}

func sha256HexForTest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// newChecksumTestServer serves tiny strings so verifyReleaseChecksum's
// sidecar fetch stays hermetic.
func newChecksumTestServer(t *testing.T, files map[string]string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	for path, body := range files {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		})
	}
	return httptest.NewServer(mux)
}
