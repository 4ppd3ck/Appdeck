package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func networkTestServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	return &Server{cfg: Config{
		ProjectRoot: dir,
		DataDir:     dir,
		StateFile:   filepath.Join(dir, "state.json"),
	}}
}

// postNetwork drives serveNetworkSet with an explicit client address —
// fromLocalMachine judges the TCP peer (RemoteAddr), not the Host header.
func postNetwork(s *Server, remote, host, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/network", strings.NewReader(body))
	req.Header.Set("Content-Length", strconv.Itoa(len(body))) // readBodyInto parses the header, not the field
	req.RemoteAddr = remote
	req.Host = host
	rec := httptest.NewRecorder()
	s.serveNetworkSet(rec, req)
	return rec
}

const localAddr = "127.0.0.1:54321"

func TestNetworkFlipSavesOverrideAndWins(t *testing.T) {
	s := networkTestServer(t)
	app := &App{ID: "webapp", Name: "Web App", Port: 24500}
	s.apps = []*App{app}
	s.byID = map[string]*App{"webapp": app}

	rec := postNetwork(s, localAddr, "127.0.0.1:9777", `{"id":"webapp","enabled":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("flip to wifi: %d %s", rec.Code, rec.Body.String())
	}
	if !app.Network {
		t.Fatal("enabled=true did not reach the registered app")
	}
	if !s.loadNetworkOverrides()["webapp"] {
		t.Fatal("override not saved")
	}

	// The user's choice wins over the manifest default on every reload.
	reloaded := &App{ID: "webapp", Network: false}
	s.applyNetworkOverrides([]*App{reloaded})
	if !reloaded.Network {
		t.Fatal("override must win over the manifest default")
	}

	// Explicit false flips a network:true app back off — and persists.
	rec = postNetwork(s, localAddr, "127.0.0.1:9777", `{"id":"webapp","enabled":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("flip back: %d %s", rec.Code, rec.Body.String())
	}
	if app.Network {
		t.Fatal("enabled=false did not reach the registered app")
	}
	shared := &App{ID: "webapp", Network: true}
	s.applyNetworkOverrides([]*App{shared})
	if shared.Network {
		t.Fatal("explicit false override must win over a network:true manifest")
	}
}

func TestNetworkGuards(t *testing.T) {
	s := networkTestServer(t)
	app := &App{ID: "tool", Name: "Tool", Desktop: true}
	s.apps = []*App{app}
	s.byID = map[string]*App{"tool": app}

	// A LAN peer is forbidden...
	if rec := postNetwork(s, "192.168.1.5:5000", "192.168.1.5:9090", `{"id":"tool","enabled":true}`); rec.Code != http.StatusForbidden {
		t.Fatalf("LAN request must be forbidden, got %d", rec.Code)
	}
	// ...even when it spoofs the Host header to look local — the gate reads
	// the real peer address, which is the whole point of the fix.
	if rec := postNetwork(s, "192.168.1.5:5000", "127.0.0.1:9090", `{"id":"tool","enabled":true}`); rec.Code != http.StatusForbidden {
		t.Fatalf("spoofed Host header must be forbidden, got %d", rec.Code)
	}
	if rec := postNetwork(s, localAddr, "127.0.0.1:9777", `{"id":"nope","enabled":true}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown id must 404, got %d", rec.Code)
	}
	if rec := postNetwork(s, localAddr, "127.0.0.1:9777", `{"id":"tool","enabled":true}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("desktop app must be rejected, got %d %s", rec.Code, rec.Body.String())
	}
	if app.Network {
		t.Fatal("desktop app must not be flipped")
	}
	if s.loadNetworkOverrides()["tool"] {
		t.Fatal("rejected requests must not save an override")
	}
}

// TestHostPortOpenLANExposure covers the contract-lint probe: a listener on
// all interfaces answers on the LAN address; a loopback-only listener does
// not. Skips when the machine has no LAN address (offline CI).
func TestHostPortOpenLANExposure(t *testing.T) {
	wide, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Skipf("cannot bind 0.0.0.0: %v", err)
	}
	defer wide.Close()
	widePort := wide.Addr().(*net.TCPAddr).Port

	lo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot bind 127.0.0.1: %v", err)
	}
	defer lo.Close()
	loPort := lo.Addr().(*net.TCPAddr).Port

	if !hostPortOpen("127.0.0.1", widePort, time.Second) {
		t.Error("wide listener should answer on loopback")
	}
	if lan := lanIP(); lan != "" {
		if !hostPortOpen(lan, widePort, time.Second) {
			t.Errorf("wide listener should answer on the LAN address %s", lan)
		}
		if hostPortOpen(lan, loPort, time.Second) {
			t.Errorf("loopback-only listener must not answer on the LAN address %s", lan)
		}
	} else {
		t.Log("no LAN address — LAN-side assertions skipped")
	}
}

// TestAppStatusLanExposedGating: the verdict only appears for running,
// non-desktop, non-network apps the prober has an opinion about.
func TestAppStatusLanExposedGating(t *testing.T) {
	s := networkTestServer(t)
	lo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot bind: %v", err)
	}
	defer lo.Close()
	port := lo.Addr().(*net.TCPAddr).Port

	local := &App{ID: "localapp", Name: "Local", Port: port}
	shared := &App{ID: "wifiapp", Name: "Wi-Fi", Port: port, Network: true}
	s.apps = []*App{local, shared}
	s.lanExposed = map[string]bool{"localapp": true, "wifiapp": true}

	st := stateMap{"localapp": {}, "wifiapp": {}}
	if out := s.appStatus(local, st); out.LanExposed == nil || !*out.LanExposed {
		t.Error("probed local app should carry lanExposed=true")
	}
	if out := s.appStatus(shared, st); out.LanExposed != nil {
		t.Error("network app must not carry the contract-lint verdict")
	}

	unprobed := &App{ID: "fresh", Name: "Fresh", Port: port}
	s.apps = append(s.apps, unprobed)
	if out := s.appStatus(unprobed, st); out.LanExposed != nil {
		t.Error("unprobed app must not carry the contract-lint verdict")
	}
}
