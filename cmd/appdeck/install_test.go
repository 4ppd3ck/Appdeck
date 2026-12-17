package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// buildZip assembles an in-memory zip for install tests.
func buildZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, data := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testServerForInstall(t *testing.T) *Server {
	t.Helper()
	return &Server{cfg: Config{ProjectRoot: t.TempDir(), DataDir: t.TempDir()}}
}

func TestInstallZipHappyPath(t *testing.T) {
	s := testServerForInstall(t)
	zipBytes := buildZip(t, map[string]string{
		"my-app/app.json":   `{"id":"my-app","name":"My App","servedBy":"launcher"}`,
		"my-app/index.html": "<html></html>",
	})
	app, err := s.installArchiveBytes(zipBytes, nil)
	if err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if app.ID != "my-app" || app.Source != "manifest" {
		t.Errorf("unexpected app: %+v", app)
	}
	// The single wrapping folder is stripped; files land in Apps/<id>.
	dir := filepath.Join(s.cfg.ProjectRoot, "Apps", "my-app")
	if !fileExists(filepath.Join(dir, "index.html")) {
		t.Errorf("index.html not extracted to %s", dir)
	}
	if !fileExists(filepath.Join(dir, manifestFileName)) {
		t.Errorf("manifest not extracted to %s", dir)
	}
}

func TestInstallZipFlatArchive(t *testing.T) {
	s := testServerForInstall(t)
	zipBytes := buildZip(t, map[string]string{
		"app.json":   `{"id":"flat","name":"Flat","servedBy":"launcher"}`,
		"index.html": "<html></html>",
	})
	if _, err := s.installArchiveBytes(zipBytes, nil); err != nil {
		t.Fatalf("flat archive rejected: %v", err)
	}
	if !fileExists(filepath.Join(s.cfg.ProjectRoot, "Apps", "flat", "index.html")) {
		t.Error("flat archive not extracted under Apps/flat")
	}
}

func TestInstallZipOverwriteUpdates(t *testing.T) {
	s := testServerForInstall(t)
	zipBytes := buildZip(t, map[string]string{
		"app.json":   `{"id":"dupe","name":"Dupe","servedBy":"launcher"}`,
		"index.html": "<html>v1</html>",
	})
	if _, err := s.installArchiveBytes(zipBytes, nil); err != nil {
		t.Fatalf("first install failed: %v", err)
	}
	// second install of the same id: update in place
	zipBytes = buildZip(t, map[string]string{
		"app.json":   `{"id":"dupe","name":"Dupe","servedBy":"launcher"}`,
		"index.html": "<html>v2</html>",
		"about.txt":  "new file",
	})
	app, err := s.installArchiveBytes(zipBytes, nil)
	if err != nil {
		t.Fatalf("update install failed: %v", err)
	}
	if app.ID != "dupe" {
		t.Fatalf("update id = %q", app.ID)
	}
	dir := filepath.Join(s.cfg.ProjectRoot, "Apps", "dupe")
	got, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil || string(got) != "<html>v2</html>" {
		t.Fatalf("updated index.html wrong: %v %s", err, string(got))
	}
	if !fileExists(filepath.Join(dir, "about.txt")) {
		t.Error("update did not carry the new file")
	}
	for _, leftover := range []string{"dupe.importing", ".dupe.previous"} {
		if fileExists(filepath.Join(s.cfg.ProjectRoot, "Apps", leftover)) {
			t.Errorf("leftover folder %s survived", leftover)
		}
	}
}

func TestInstallZipNoManifestRejected(t *testing.T) {
	s := testServerForInstall(t)
	zipBytes := buildZip(t, map[string]string{"index.html": "<html></html>"})
	_, err := s.installArchiveBytes(zipBytes, nil)
	if err == nil || !strings.Contains(err.Error(), manifestFileName) {
		t.Fatalf("expected missing-manifest error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.cfg.ProjectRoot, "Apps")); err == nil {
		if entries, _ := os.ReadDir(filepath.Join(s.cfg.ProjectRoot, "Apps")); len(entries) > 0 {
			t.Error("rejected install must not leave folders behind")
		}
	}
}

func TestInstallZipInvalidManifestRejected(t *testing.T) {
	s := testServerForInstall(t)
	zipBytes := buildZip(t, map[string]string{
		"app.json": `{"id":"bad","name":"Bad","apiVersion":42}`,
	})
	_, err := s.installArchiveBytes(zipBytes, nil)
	if err == nil || !strings.Contains(err.Error(), "apiVersion") {
		t.Fatalf("expected apiVersion rejection, got %v", err)
	}
}

func TestInstallZipSlipRejected(t *testing.T) {
	s := testServerForInstall(t)
	zipBytes := buildZip(t, map[string]string{
		"app.json":         `{"id":"slip","name":"Slip","servedBy":"launcher"}`,
		"../evil.txt":      "outside",
		"app.json/../../x": "also outside",
	})
	_, err := s.installArchiveBytes(zipBytes, nil)
	if err == nil {
		t.Fatal("zip with traversal entries must be rejected")
	}
	// Nothing may have escaped the destination — check the parent dirs.
	parent := s.cfg.ProjectRoot
	if fileExists(filepath.Join(parent, "evil.txt")) {
		t.Error("zip-slip: file escaped the destination")
	}
	if fileExists(filepath.Join(filepath.Dir(parent), "x")) {
		t.Error("zip-slip: file escaped above the container")
	}
}

func TestInstallZipNotAZip(t *testing.T) {
	s := testServerForInstall(t)
	if _, err := s.installArchiveBytes([]byte("this is not a zip"), nil); err == nil {
		t.Fatal("garbage upload must be rejected")
	}
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"My App":      "my-app",
		"  Spaces  ":  "spaces",
		"Under_score": "under-score",
		"Иванов":      "", // non-ASCII → empty, callers reject
	}
	for in, want := range cases {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

// ---- tar.gz / tar ----------------------------------------------------------

// buildTar assembles an in-memory tar (gzip-wrapped when gz) from entries;
// mode 0 means "symlink to Linkname".
type tarEntry struct {
	name string
	data string
	mode int64
	link string
}

func buildTar(t *testing.T, gz bool, entries []tarEntry) []byte {
	t.Helper()
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: e.mode}
		switch {
		case e.mode == 0:
			hdr.Typeflag = tar.TypeSymlink
			hdr.Linkname = e.link
		case strings.HasSuffix(e.name, "/"):
			hdr.Typeflag = tar.TypeDir
		default:
			hdr.Typeflag = tar.TypeReg
			hdr.Size = int64(len(e.data))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if hdr.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.data)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if !gz {
		return raw.Bytes()
	}
	var out bytes.Buffer
	gw := gzip.NewWriter(&out)
	if _, err := gw.Write(raw.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestInstallTarGzHappyPath(t *testing.T) {
	s := testServerForInstall(t)
	archive := buildTar(t, true, []tarEntry{
		{name: "tar-app/"},
		{name: "tar-app/app.json", data: `{"id":"tar-app","name":"Tar App","servedBy":"launcher"}`, mode: 0o644},
		{name: "tar-app/index.html", data: "<html></html>", mode: 0o644},
		{name: "tar-app/run.sh", data: "#!/bin/sh\necho hi\n", mode: 0o755},
	})
	app, err := s.installArchiveBytes(archive, nil)
	if err != nil {
		t.Fatalf("tar.gz install failed: %v", err)
	}
	if app.ID != "tar-app" {
		t.Errorf("id = %q", app.ID)
	}
	dir := filepath.Join(s.cfg.ProjectRoot, "Apps", "tar-app")
	if !fileExists(filepath.Join(dir, "index.html")) || !fileExists(filepath.Join(dir, manifestFileName)) {
		t.Error("files not extracted")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, "run.sh"))
		if err != nil || info.Mode().Perm()&0o100 == 0 {
			t.Error("exec bit did not survive the tar install")
		}
	}
}

func TestInstallPlainTar(t *testing.T) {
	s := testServerForInstall(t)
	archive := buildTar(t, false, []tarEntry{
		{name: "app.json", data: `{"id":"plaintar","name":"Plain","servedBy":"launcher"}`, mode: 0o644},
		{name: "index.html", data: "<html></html>", mode: 0o644},
	})
	if _, err := s.installArchiveBytes(archive, nil); err != nil {
		t.Fatalf("plain tar install failed: %v", err)
	}
	if !fileExists(filepath.Join(s.cfg.ProjectRoot, "Apps", "plaintar", "index.html")) {
		t.Error("plain tar not extracted")
	}
}

func TestInstallTarSkipsSymlinks(t *testing.T) {
	s := testServerForInstall(t)
	archive := buildTar(t, true, []tarEntry{
		{name: "app.json", data: `{"id":"links","name":"Links","servedBy":"launcher"}`, mode: 0o644},
		{name: "index.html", data: "<html></html>", mode: 0o644},
		{name: "outside", mode: 0, link: "/etc/passwd"},
	})
	app, err := s.installArchiveBytes(archive, nil)
	if err != nil {
		t.Fatalf("symlink-bearing install must succeed without the link: %v", err)
	}
	if fileExists(filepath.Join(s.cfg.ProjectRoot, "Apps", "links", "outside")) {
		t.Error("symlink was extracted")
	}
	if app == nil {
		t.Fatal("no app returned")
	}
}

func TestInstallTarGzMacJunk(t *testing.T) {
	// Finder-made archives carry a __MACOSX metadata root and .DS_Store
	// files; they must not break wrapper detection or land on disk.
	s := testServerForInstall(t)
	archive := buildTar(t, true, []tarEntry{
		{name: "__MACOSX/"},
		{name: "__MACOSX/my-app/_app.json", data: "junk"},
		{name: "my-app/"},
		{name: "my-app/app.json", data: `{"id":"mymac","name":"Mac","servedBy":"launcher"}`, mode: 0o644},
		{name: "my-app/index.html", data: "<html></html>", mode: 0o644},
		{name: "my-app/.DS_Store", data: "junk", mode: 0o644},
	})
	if _, err := s.installArchiveBytes(archive, nil); err != nil {
		t.Fatalf("mac-junk archive rejected: %v", err)
	}
	dir := filepath.Join(s.cfg.ProjectRoot, "Apps", "mymac")
	if !fileExists(filepath.Join(dir, "index.html")) {
		t.Error("files not extracted")
	}
	if fileExists(filepath.Join(dir, ".DS_Store")) || fileExists(filepath.Join(s.cfg.ProjectRoot, "Apps", "__MACOSX")) {
		t.Error("junk entries were extracted")
	}
}

func TestDetectArchiveFormat(t *testing.T) {
	gz := buildTar(t, true, []tarEntry{{name: "app.json", data: "{}"}})
	plain := buildTar(t, false, []tarEntry{{name: "app.json", data: "{}"}})
	cases := map[string]string{
		string(gz):                        "tar.gz",
		string(plain):                     "tar",
		"PK\x03\x04 rest does not matter": "zip",
		"garbage":                         "",
		"":                                "",
	}
	for in, want := range cases {
		if got := detectArchiveFormat([]byte(in)); got != want {
			t.Errorf("detectArchiveFormat(%q…) = %q, want %q", in[:min(8, len(in))], got, want)
		}
	}
}
