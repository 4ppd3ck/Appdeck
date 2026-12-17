package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func limPtr(v int64) *int64 { return &v }

// resetLimits puts the hot limit caches back to the shipped defaults after a
// test that moved them; the globals are process-wide.
func resetLimits(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { resolveLimits(nil, nil, nil) })
}

func TestResolveLimits(t *testing.T) {
	resetLimits(t)
	resolveLimits(nil, nil, nil)
	if importMaxBytes() != int64(512)<<20 || expandMaxBytes() != int64(2)<<30 || importMaxHTML() != 20<<20 {
		t.Fatalf("defaults not resolved: %d %d %d", importMaxBytes(), expandMaxBytes(), importMaxHTML())
	}
	resolveLimits(limPtr(0), limPtr(int64(6)<<30), limPtr(64<<10))
	if importMaxBytes() != 0 || expandMaxBytes() != int64(6)<<30 || importMaxHTML() != 64<<10 {
		t.Fatalf("stored values not resolved (0 must stay uncapped): %d %d %d", importMaxBytes(), expandMaxBytes(), importMaxHTML())
	}
}

func TestValidateLimits(t *testing.T) {
	cases := []struct {
		name               string
		body, expand, html int64
		ok                 bool
	}{
		{"defaults", int64(512) << 20, int64(2) << 30, 20 << 20, true},
		{"all unlimited", 0, 0, 0, true},
		{"body unlimited only", 0, 1 << 20, 1 << 20, true},
		{"below body range", (1 << 20) - 1, int64(2) << 30, 20 << 20, false},
		{"above body range", int64(64)<<30 + 1, int64(2) << 30, 20 << 20, false},
		{"expand below body", 1 << 30, (1 << 20), 20 << 20, false},
		{"html at floor", 1 << 20, 1 << 20, 64 << 10, true},
		{"html below floor", 1 << 20, 1 << 20, (64 << 10) - 1, false},
		{"html unlimited", 1 << 20, 1 << 20, 0, true},
	}
	for _, c := range cases {
		err := validateLimits(c.body, c.expand, c.html)
		if (err == nil) != c.ok {
			t.Errorf("%s: validateLimits(%d,%d,%d) = %v, want ok=%v", c.name, c.body, c.expand, c.html, err, c.ok)
		}
	}
}

func TestServeLimits(t *testing.T) {
	resetLimits(t)
	s := &Server{cfg: Config{DataDir: t.TempDir()}}
	rec := httptest.NewRecorder()
	s.serveLimits(rec, httptest.NewRequest(http.MethodGet, "/api/limits", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var doc struct {
		Current  map[string]int64 `json:"current"`
		Defaults map[string]int64 `json:"defaults"`
		Ranges   map[string]struct {
			Min, Max int64
		} `json:"ranges"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Current["importBody"] != int64(512)<<20 || doc.Defaults["expand"] != int64(2)<<30 {
		t.Fatalf("unexpected payload: %s", rec.Body.String())
	}
	if doc.Ranges["importBody"].Max != int64(64)<<30 {
		t.Fatalf("body range missing: %s", rec.Body.String())
	}
}

func TestLauncherSettingsLimitsPatch(t *testing.T) {
	resetLimits(t)
	data := t.TempDir()
	s := &Server{cfg: Config{DataDir: data}}
	post := func(t *testing.T, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/launcher-settings", strings.NewReader(body))
		// readBodyInto parses the Content-Length header, which httptest
		// leaves unset even when the field is filled in.
		req.Header.Set("Content-Length", strconv.Itoa(len(body)))
		req.RemoteAddr = "127.0.0.1:1" // writes are loopback-only
		rec := httptest.NewRecorder()
		s.serveLauncherSettings(rec, req)
		return rec
	}
	if rec := post(t, `{"importBodyBytes":1073741824,"importExpandBytes":2147483648}`); rec.Code != http.StatusOK {
		t.Fatalf("patch rejected: %d %s", rec.Code, rec.Body.String())
	}
	if importMaxBytes() != 1<<30 || expandMaxBytes() != 2<<30 {
		t.Fatalf("accessors not updated by the patch: %d %d", importMaxBytes(), expandMaxBytes())
	}
	var saved launcherSettings
	if err := json.Unmarshal(readTestFile(t, filepath.Join(data, "launcher.json")), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.ImportBodyBytes == nil || *saved.ImportBodyBytes != 1<<30 || saved.ImportHTMLBytes != nil {
		t.Fatalf("launcher.json limits wrong: %+v", saved)
	}
	// Out-of-range and cross-violating patches are refused and change nothing.
	for _, body := range []string{
		`{"importHTMLBytes":100}`, // below the html floor
		`{"importBodyBytes":2147483648,"importExpandBytes":1073741824}`, // expand < body
	} {
		if rec := post(t, body); rec.Code != http.StatusBadRequest {
			t.Fatalf("patch %s accepted: %d %s", body, rec.Code, rec.Body.String())
		}
	}
	if importMaxBytes() != 1<<30 {
		t.Fatalf("refused patch moved the live limit: %d", importMaxBytes())
	}
}

func TestLoadLauncherSettingsCorruptLimits(t *testing.T) {
	resetLimits(t)
	for _, doc := range []string{
		`{"importBodyBytes": "banana"}`,          // non-number → zeroed pointer hazard
		`{"importExpandBytes": true}`,            // wrong type again
		`this file is not json at all`,           // whole document garbage
		`{"importBodyBytes": 2147483648, "x": 1`, // truncated json
	} {
		data := t.TempDir()
		if err := os.WriteFile(filepath.Join(data, "launcher.json"), []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		s := &Server{cfg: Config{DataDir: data}}
		_ = s.loadLauncherSettings()
		if importMaxBytes() != int64(512)<<20 || expandMaxBytes() != int64(2)<<30 || importMaxHTML() != 20<<20 {
			t.Fatalf("corrupt doc %q did not fall back to defaults: %d %d %d", doc, importMaxBytes(), expandMaxBytes(), importMaxHTML())
		}
	}
	// The valid doc next door still loads.
	data := t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "launcher.json"), []byte(`{"importBodyBytes":1073741824}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: Config{DataDir: data}}
	_ = s.loadLauncherSettings()
	if importMaxBytes() != 1<<30 {
		t.Fatalf("valid limit not loaded: %d", importMaxBytes())
	}
}

// readTestFile reads a file for assertions in this test file.
func readTestFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// patchZipDeclaredSize rewrites the central directory's uncompressed size for
// a single-entry zip — the "header lied" shape the extraction integrity check
// exists for.
func patchZipDeclaredSize(t *testing.T, zipBytes []byte, declared uint32) []byte {
	t.Helper()
	i := bytes.Index(zipBytes, []byte("PK\x01\x02"))
	if i < 0 {
		t.Fatal("no central directory in test zip")
	}
	binary.LittleEndian.PutUint32(zipBytes[i+24:i+28], declared)
	return zipBytes
}

func bundleZip(t *testing.T, extra map[string]string) []byte {
	t.Helper()
	files := map[string]string{"Voice.app/Contents/MacOS/Voice": string(hostProgramBytes(t))}
	for k, v := range extra {
		files[k] = v
	}
	return buildZip(t, files)
}

func TestExtractZipAppBundleSizeChecks(t *testing.T) {
	resetLimits(t)
	zr := func(t *testing.T, body []byte) *zip.Reader {
		t.Helper()
		r, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	dest := t.TempDir()

	// Declared expansion past the limit is refused before any read.
	resolveLimits(limPtr(512<<20), limPtr(10), limPtr(20<<20))
	if _, _, err := extractZipAppBundle(zr(t, bundleZip(t, map[string]string{"Voice.app/Contents/Resources/big.dat": strings.Repeat("x", 64)})), "Voice.app", dest); err == nil || !strings.Contains(err.Error(), "expands past") {
		t.Fatalf("oversized bundle accepted: %v", err)
	}

	// A header that lies about its size is refused instead of installed
	// short — the zip layer EOFs while chasing the declared size, and the
	// declared-size integrity check is the second net under it.
	resolveLimits(nil, nil, nil)
	truncated := patchZipDeclaredSize(t, buildZip(t, map[string]string{"Voice.app/Contents/MacOS/Voice": string(hostProgramBytes(t))}), 1<<20)
	if _, _, err := extractZipAppBundle(zr(t, truncated), "Voice.app", t.TempDir()); err == nil {
		t.Fatal("truncated entry installed")
	}

	// readZipEntryRaw's cap truncates silently (LimitReader semantics) —
	// exactly why the extraction integrity check compares what arrived
	// against what the header declared.
	resolveLimits(nil, nil, nil)
	small := buildZip(t, map[string]string{"Voice.app/Contents/MacOS/Voice": string(hostProgramBytes(t))})
	sr, err := zip.NewReader(bytes.NewReader(small), int64(len(small)))
	if err != nil {
		t.Fatal(err)
	}
	data, err := readZipEntryRaw(sr.File[0], 4)
	if err != nil || len(data) != 4 {
		t.Fatalf("read cap contract broken: %d bytes, err %v", len(data), err)
	}

	// The happy path still installs.
	files, total, err := extractZipAppBundle(zr(t, bundleZip(t, nil)), "Voice.app", dest)
	if err != nil {
		t.Fatalf("clean bundle refused: %v", err)
	}
	if files == 0 || total == 0 {
		t.Fatalf("nothing extracted: files=%d total=%d", files, total)
	}
}

func TestZipProgramSkipsOversized(t *testing.T) {
	resetLimits(t)
	body := buildZip(t, map[string]string{"tool": string(hostProgramBytes(t)) + strings.Repeat("y", 200)})
	r, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	// Unlimited body limit reads it whole.
	resolveLimits(limPtr(0), nil, nil)
	if _, _, err := zipProgramFromArchive(r); err != nil {
		t.Fatalf("unlimited limit refused a small program: %v", err)
	}
	// A body limit below the program's size skips it with an actionable reason.
	resolveLimits(limPtr(100), nil, nil)
	r2, _ := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	_, _, err = zipProgramFromArchive(r2)
	if err == nil || !strings.Contains(err.Error(), "raise the import body limit") {
		t.Fatalf("oversized candidate not skipped with a reason: %v", err)
	}
}
