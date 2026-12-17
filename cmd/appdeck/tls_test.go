package main

import (
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func parseCertPEM(t *testing.T, pemBytes []byte) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode(pemBytes)
	if block == nil || block.Type != "CERTIFICATE" {
		t.Fatal("no certificate PEM block")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	return cert
}

func TestGenerateServerCert(t *testing.T) {
	certPEM, keyPEM, leaf, err := generateServerCert()
	if err != nil {
		t.Fatalf("generateServerCert: %v", err)
	}
	parsed := parseCertPEM(t, certPEM)
	if parsed.Subject.CommonName != "AppDeck" {
		t.Errorf("CN = %q, want AppDeck", parsed.Subject.CommonName)
	}
	if !leaf.Equal(parsed) {
		t.Error("returned leaf does not match the PEM")
	}
	// Loopback must be in the SANs: browsers connect by 127.0.0.1 too.
	sawLoopback := false
	for _, ip := range parsed.IPAddresses {
		if ip.String() == "127.0.0.1" {
			sawLoopback = true
		}
	}
	if !sawLoopback {
		t.Errorf("SANs missing 127.0.0.1: %v", parsed.IPAddresses)
	}
	// Roughly the CA/Browser Forum ceiling for server certificates.
	if days := parsed.NotAfter.Sub(parsed.NotBefore).Hours() / 24; days < 390 || days > 400 {
		t.Errorf("validity = %.0f days, want ~397", days)
	}
	// The key half must parse as ECDSA and match the certificate's key.
	kb, _ := pem.Decode(keyPEM)
	if kb == nil || kb.Type != "PRIVATE KEY" {
		t.Fatal("no private key PEM block")
	}
	anyKey, err := x509.ParsePKCS8PrivateKey(kb.Bytes)
	if err != nil {
		t.Fatalf("parse key: %v", err)
	}
	ecKey, ok := anyKey.(*ecdsa.PrivateKey)
	if !ok {
		t.Fatalf("key is %T, want *ecdsa.PrivateKey", anyKey)
	}
	if ecKey.PublicKey.X.Cmp(parsed.PublicKey.(*ecdsa.PublicKey).X) != 0 {
		t.Error("private key does not match the certificate")
	}

	// A second generation must produce a different key (the compromise-
	// response property: regenerating invalidates the old one).
	certPEM2, keyPEM2, _, err := generateServerCert()
	if err != nil {
		t.Fatalf("second generateServerCert: %v", err)
	}
	if string(certPEM) == string(certPEM2) || string(keyPEM) == string(keyPEM2) {
		t.Error("two generations produced identical material")
	}
}

func TestEnsureServerCertAndRegen(t *testing.T) {
	dataDir := t.TempDir()
	prov, err := ensureServerCert(dataDir)
	if err != nil {
		t.Fatalf("ensureServerCert: %v", err)
	}
	certPath := filepath.Join(tlsCertDir(dataDir), "cert.pem")
	keyPath := filepath.Join(tlsCertDir(dataDir), "key.pem")
	if !fileExists(certPath) || !fileExists(keyPath) {
		t.Fatal("pair not written on first boot")
	}
	// The private key file must be owner-only.
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("key.pem mode = %v, want 0600", info.Mode().Perm())
	}
	// Windows has no chmod bits: owner-only isolation is ACL work, covered
	// by the certificate generation itself (the pair above must exist).
	// The provider hands out the stored certificate.
	if _, err := prov.getCertificate(nil); err != nil {
		t.Errorf("getCertificate: %v", err)
	}

	// Loading again must not overwrite the existing pair.
	before, _ := os.ReadFile(certPath)
	if _, err := ensureServerCert(dataDir); err != nil {
		t.Fatalf("second ensureServerCert: %v", err)
	}
	after, _ := os.ReadFile(certPath)
	if string(before) != string(after) {
		t.Error("second boot regenerated the certificate")
	}

	// Regeneration swaps in a new cert live and rewrites the files.
	s := &Server{cfg: Config{DataDir: dataDir}, tlsProv: prov}
	summary, err := s.regenServerCert()
	if err != nil {
		t.Fatalf("regenServerCert: %v", err)
	}
	if !strings.Contains(summary, "serial") {
		t.Errorf("summary = %q, want a serial mention", summary)
	}
	regenerated, _ := os.ReadFile(certPath)
	if string(regenerated) == string(before) {
		t.Error("regeneration kept the old certificate file")
	}
	live, err := prov.getCertificate(nil)
	if err != nil {
		t.Fatalf("getCertificate after regen: %v", err)
	}
	if disk := parseCertPEM(t, regenerated); string(live.Certificate[0]) != string(disk.Raw) {
		t.Error("live provider still serves the old certificate")
	}

	// Without a provider, regeneration is refused, not crashed.
	none := &Server{cfg: Config{DataDir: dataDir}}
	if _, err := none.regenServerCert(); err == nil {
		t.Error("regen without TLS should fail")
	}
}

func TestServeTLSRegenerateLoopbackOnly(t *testing.T) {
	dataDir := t.TempDir()
	prov, err := ensureServerCert(dataDir)
	if err != nil {
		t.Fatalf("ensureServerCert: %v", err)
	}
	s := &Server{cfg: Config{DataDir: dataDir}, tlsProv: prov}

	// A LAN caller is refused — this is the button that responds to a
	// network snooper, so it must stay local.
	req := httptest.NewRequest(http.MethodPost, "/api/tls/regenerate", nil)
	req.RemoteAddr = "192.168.1.50:4444"
	rec := httptest.NewRecorder()
	s.serveTLSRegenerate(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("LAN caller: status %d, want 403", rec.Code)
	}

	// Loopback works and reports the new certificate.
	req = httptest.NewRequest(http.MethodPost, "/api/tls/regenerate", nil)
	req.RemoteAddr = "127.0.0.1:5000"
	rec = httptest.NewRecorder()
	s.serveTLSRegenerate(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("loopback caller: status %d, body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "certificate") {
		t.Errorf("response missing certificate note: %s", rec.Body.String())
	}
}

func TestTLSPortFromEnv(t *testing.T) {
	t.Setenv("LAUNCHER_TLS", "")
	t.Setenv("LAUNCHER_TLS_PORT", "")
	if got := tlsPortFromEnv(); got != 9443 {
		t.Errorf("default = %d, want 9443", got)
	}
	t.Setenv("LAUNCHER_TLS_PORT", "8443")
	if got := tlsPortFromEnv(); got != 8443 {
		t.Errorf("override = %d, want 8443", got)
	}
	t.Setenv("LAUNCHER_TLS", "0")
	if got := tlsPortFromEnv(); got != 0 {
		t.Errorf("LAUNCHER_TLS=0 = %d, want 0", got)
	}
	t.Setenv("LAUNCHER_TLS", "1")
	t.Setenv("LAUNCHER_TLS_PORT", "99999")
	if got := tlsPortFromEnv(); got != 0 {
		t.Errorf("out-of-range port = %d, want 0", got)
	}
}

// makeLeaf stages a parsed leaf expiring in d — enough for the window math.
func makeLeaf(d time.Duration) *x509.Certificate {
	return &x509.Certificate{NotAfter: time.Now().Add(d)}
}

// The rotation decision: inside the window (or a missing leaf) means rotate,
// outside means keep.
func TestCertExpiringSoon(t *testing.T) {
	window := 30 * 24 * time.Hour
	if !certExpiringSoon(nil, window) {
		t.Fatal("a missing leaf must count as expiring")
	}
	if !certExpiringSoon(makeLeaf(29*24*time.Hour), window) {
		t.Fatal("29 days left, window 30 — must rotate")
	}
	if certExpiringSoon(makeLeaf(31*24*time.Hour), window) {
		t.Fatal("31 days left, window 30 — must keep")
	}
}

// ensureServerCert rotates a pair sitting inside the rotation window and
// keeps a fresh one untouched: a stable certificate must not churn, since
// every rotation re-asks browsers to trust it. The rotated pair must be
// persisted, not just swapped in memory.
func TestEnsureServerCertRotation(t *testing.T) {
	dir := t.TempDir()

	cPEM, kPEM, stale, err := generateServerCertWith(10 * 24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeTLSPair(dir, cPEM, kPEM); err != nil {
		t.Fatal(err)
	}
	p, err := ensureServerCert(dir)
	if err != nil {
		t.Fatalf("ensureServerCert: %v", err)
	}
	leaf := p.loadLeaf()
	if leaf == nil {
		t.Fatal("no leaf stored in the provider")
	}
	if !leaf.NotAfter.After(time.Now().Add(300 * 24 * time.Hour)) {
		t.Fatalf("near-expiry certificate was not rotated — still expires %s", leaf.NotAfter)
	}
	if leaf.SerialNumber.Cmp(stale.SerialNumber) == 0 {
		t.Fatal("the rotated certificate kept the old serial")
	}
	if onDisk, err := os.ReadFile(filepath.Join(tlsCertDir(dir), "cert.pem")); err != nil || len(onDisk) == 0 {
		t.Fatalf("rotated pair not persisted: %v", err)
	}

	// A fresh 397-day certificate loads as-is.
	fPEM, kPEM, fresh, err := generateServerCertWith(397 * 24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeTLSPair(dir, fPEM, kPEM); err != nil {
		t.Fatal(err)
	}
	p2, err := ensureServerCert(dir)
	if err != nil {
		t.Fatalf("ensureServerCert (fresh): %v", err)
	}
	if got := p2.loadLeaf(); got == nil || got.NotAfter != fresh.NotAfter {
		t.Fatal("a fresh certificate was rotated unnecessarily")
	}

	// The window is env-tunable: LAUNCHER_TLS_ROTATE_DAYS=400 rotates even a
	// brand-new 397-day certificate.
	t.Setenv("LAUNCHER_TLS_ROTATE_DAYS", "400")
	if got := tlsRotateWindow(); got != 400*24*time.Hour {
		t.Fatalf("LAUNCHER_TLS_ROTATE_DAYS=400 ignored: %s", got)
	}
	p3, err := ensureServerCert(dir)
	if err != nil {
		t.Fatalf("ensureServerCert (forced window): %v", err)
	}
	if p3.loadLeaf().SerialNumber.Cmp(fresh.SerialNumber) == 0 {
		t.Fatal("a 400-day rotation window must rotate a 397-day certificate")
	}
}
