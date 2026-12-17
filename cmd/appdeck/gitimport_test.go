package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseGitURL(t *testing.T) {
	cases := []struct {
		url     string
		ok      bool
		clone   string
		ref     string
		subpath string
		name    string
	}{
		{"https://github.com/4ppd3ck/Apps/tree/main/Sentinel", true,
			"https://github.com/4ppd3ck/Apps", "main", "Sentinel", "Apps"},
		{"https://github.com/owner/repo", true,
			"https://github.com/owner/repo", "", "", "repo"},
		{"https://github.com/owner/repo/", true,
			"https://github.com/owner/repo", "", "", "repo"},
		{"https://github.com/owner/repo.git", true,
			"https://github.com/owner/repo.git", "", "", "repo"},
		{"https://github.com/owner/repo/tree/main", true,
			"https://github.com/owner/repo", "main", "", "repo"},
		{"https://github.com/owner/repo/releases", false, "", "", "", ""},
		{"https://github.com/owner", false, "", "", "", ""},
		{"https://gitlab.com/group/proj", true,
			"https://gitlab.com/group/proj", "", "", "proj"},
		{"https://gitlab.com/group/proj/-/tree/main/x", false, "", "", "", ""},
		{"https://example.com/foo/bar.git", true,
			"https://example.com/foo/bar.git", "", "", "bar"},
		{"https://example.com/foo/bar", false, "", "", "", ""},
		{"https://github.com/o/r/tree/main/../evil", false, "", "", "", ""},
		{"ftp://github.com/owner/repo", false, "", "", "", ""},
		{"https://user:token@github.com/owner/repo", false, "", "", "", ""},
	}
	for _, c := range cases {
		src, ok := parseGitURL(c.url)
		if ok != c.ok {
			t.Errorf("parseGitURL(%q) ok = %v, want %v", c.url, ok, c.ok)
			continue
		}
		if !ok {
			continue
		}
		if src.cloneURL != c.clone || src.ref != c.ref || src.subpath != c.subpath || src.name != c.name {
			t.Errorf("parseGitURL(%q) = %+v, want clone=%q ref=%q subpath=%q name=%q",
				c.url, src, c.clone, c.ref, c.subpath, c.name)
		}
	}
}

func writeGoModule(t *testing.T, dir, main string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example/app\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateAppManifestRust(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Cargo.toml"), []byte("[workspace]\nmembers = [\"apps/*\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(root, "apps", "tool")
	if err := os.MkdirAll(tool, 0o755); err != nil {
		t.Fatal(err)
	}
	writeRustProject(t, tool, "[package]\nname = \"tool\"\nversion = \"0.1.0\"\n", true)
	cli := filepath.Join(root, "apps", "tool-cli")
	if err := os.MkdirAll(cli, 0o755); err != nil {
		t.Fatal(err)
	}
	writeRustProject(t, cli, "[package]\nname = \"tool-cli\"\nversion = \"0.1.0\"\n\n[[bin]]\nname = \"tool-cli\"\npath = \"src/main.rs\"\n", true)

	// The repo name matches one binary — that one wins, desktop by default.
	if err := generateAppManifest(root, "tool"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	app, err := loadAppManifest(root)
	if err != nil {
		t.Fatalf("generated manifest invalid: %v", err)
	}
	if app.Binary != "tool" || !app.Desktop || app.Port != 0 {
		t.Errorf("manifest = binary %q desktop %v port %d; want tool, true, 0", app.Binary, app.Desktop, app.Port)
	}

	// No binary named like the app and several available → refuse loudly.
	if err := generateAppManifest(root, "unrelated"); err == nil {
		t.Error("expected an error when several binaries exist and none matches")
	} else if !strings.Contains(err.Error(), "several binaries") {
		t.Errorf("error = %v, want it to name the ambiguity", err)
	}
}

func TestGenerateAppManifestGo(t *testing.T) {
	dir := t.TempDir()
	writeGoModule(t, dir, "package main\n\nimport \"net/http\"\n\nfunc main() { http.ListenAndServe(\":0\", nil) }\n")
	if err := generateAppManifest(dir, "My Web App"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	app, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("generated manifest invalid: %v", err)
	}
	if app.Desktop || app.Binary != "my-web-app-launcher" {
		t.Errorf("web app = desktop %v binary %q; want false, my-web-app-launcher", app.Desktop, app.Binary)
	}

	cli := t.TempDir()
	writeGoModule(t, cli, "package main\n\nfunc main() {}\n")
	if err := generateAppManifest(cli, "tool"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	if app, err = loadAppManifest(cli); err != nil || !app.Desktop {
		t.Errorf("cli app = %+v, %v; want desktop", app, err)
	}
}

func TestGenerateAppManifestStatic(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><p>hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generateAppManifest(dir, "page"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	app, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("generated manifest invalid: %v", err)
	}
	if app.ServedBy != "launcher" || app.URLPath != "/" {
		t.Errorf("servedBy %q urlPath %q; want launcher, /", app.ServedBy, app.URLPath)
	}

	alt := t.TempDir()
	if err := os.WriteFile(filepath.Join(alt, "start.html"), []byte("<!doctype html><p>hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generateAppManifest(alt, "page"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	if app, err := loadAppManifest(alt); err != nil || app.URLPath != "/start.html" {
		t.Errorf("urlPath = %q, %v; want /start.html", app.URLPath, err)
	}
}

func TestGenerateAppManifestSkill(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, data string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("SKILL.md", "---\nname: anatomy\ndescription: Builds crafted, interactive isometric SVG figures that explain a technical idea as a real physical object.\n---\n\n# Anatomy\n")
	write("examples/dial-indicator/dial-indicator.html", "<!doctype html><p>dial")
	write("examples/dial-indicator/dial-indicator-light.html", "<!doctype html><p>dial light")
	write("examples/raptor-engine/raptor-engine.html", "<!doctype html><p>raptor")
	write("references/kit.md", "# kit")

	if err := generateAppManifest(dir, "anatomy"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	app, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("generated manifest invalid: %v", err)
	}
	if app.ServedBy != "launcher" || app.URLPath != "/" {
		t.Errorf("servedBy %q urlPath %q; want launcher, /", app.ServedBy, app.URLPath)
	}
	if app.Name != "anatomy" {
		t.Errorf("name %q; want the SKILL.md frontmatter name", app.Name)
	}
	if !strings.Contains(app.Desc, "isometric SVG figures") {
		t.Errorf("desc %q; want the SKILL.md description", app.Desc)
	}
	index, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		t.Fatalf("generated front page missing: %v", err)
	}
	page := string(index)
	// Two tiles: the dial indicator's dark and light builds share one, the
	// raptor engine has only a dark build ("-light" sorts before its twin,
	// so the pairing must not depend on page order).
	if got := strings.Count(page, `class="card"`); got != 2 {
		t.Errorf("index.html has %d tiles; want 2", got)
	}
	for _, want := range []string{
		`href="examples/dial-indicator/dial-indicator.html"`,
		`href="examples/dial-indicator/dial-indicator-light.html"`,
		`href="examples/raptor-engine/raptor-engine.html"`,
		`href="references/kit.md"`,
		"Dial Indicator",
		"Raptor Engine",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("generated index.html missing %q", want)
		}
	}
}

func TestGenerateAppManifestNoLayout(t *testing.T) {
	dir := t.TempDir()
	if err := generateAppManifest(dir, "mystery"); err == nil {
		t.Error("expected an error for a repository with no recognizable layout")
	}

	// A Node project is named as such in the refusal — "package.json" found
	// must not read as "no layout" (a Next.js site and an empty folder are
	// different problems).
	node := t.TempDir()
	if err := os.WriteFile(filepath.Join(node, "package.json"), []byte(`{"name":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	err := generateAppManifest(node, "webby")
	if err == nil || !strings.Contains(err.Error(), "Node.js") {
		t.Errorf("error = %v, want a named Node.js refusal", err)
	}
}

func TestEnsureAppIcon(t *testing.T) {
	// Nothing found → a lettered icon.svg is generated.
	dir := t.TempDir()
	if err := ensureAppIcon(dir, "Sentinel"); err != nil {
		t.Fatalf("ensureAppIcon: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "icon.svg"))
	if err != nil || !strings.HasPrefix(string(data), "<svg") {
		t.Errorf("icon.svg missing or malformed: %v", err)
	}
	if !strings.Contains(string(data), ">S</text>") {
		t.Errorf("icon.svg should carry the app's initial, got: %s", data)
	}

	// A repo logo is preferred over generation.
	withLogo := t.TempDir()
	if err := os.WriteFile(filepath.Join(withLogo, "logo.png"), []byte("PNGDATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureAppIcon(withLogo, "sentinel"); err != nil {
		t.Fatalf("ensureAppIcon: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(withLogo, "icon.png")); err != nil || string(got) != "PNGDATA" {
		t.Errorf("icon.png = %q, %v; want the repo logo copied", got, err)
	}

	// An existing icon is never replaced.
	keep := t.TempDir()
	if err := os.WriteFile(filepath.Join(keep, "icon.png"), []byte("MINE"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureAppIcon(keep, "other"); err != nil {
		t.Fatalf("ensureAppIcon: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(keep, "icon.png")); string(got) != "MINE" {
		t.Errorf("existing icon.png was overwritten: %q", got)
	}
}

func TestPrepareGeneratedAppKeepsValidManifest(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"id":"sentinel","name":"Sentinel","desktop":true,"binary":"sentinel"}`
	if err := os.WriteFile(filepath.Join(dir, manifestFileName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := prepareGeneratedApp(dir, "sentinel"); err != nil {
		t.Fatalf("prepareGeneratedApp: %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, manifestFileName))
	if string(got) != manifest {
		t.Errorf("existing app.json was rewritten:\n%s", got)
	}
	if !fileExists(filepath.Join(dir, "icon.svg")) {
		t.Error("icon was not generated for a repo without one")
	}

	// An invalid app.json is reported, not clobbered.
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, manifestFileName), []byte(`{"id":"X!"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := prepareGeneratedApp(bad, "x"); err == nil {
		t.Error("expected an error for an invalid existing app.json")
	}
}

func TestGenerateAppManifestPython(t *testing.T) {
	// A Flask app: requirements + main.py → web card, venv + pip in the cmd.
	web := t.TempDir()
	if err := os.WriteFile(filepath.Join(web, "requirements.txt"), []byte("flask==3.0\nrequests\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(web, "main.py"), []byte("from flask import Flask\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generateAppManifest(web, "myweb"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	app, err := loadAppManifest(web)
	if err != nil {
		t.Fatalf("generated manifest invalid: %v", err)
	}
	if app.Desktop || app.Port != 0 || app.Cmd == "" {
		t.Errorf("web python = desktop %v port %d cmd %q", app.Desktop, app.Port, app.Cmd)
	}
	for _, want := range []string{".venv", "pip", "requirements.txt", "main.py", "APPDECK_DATA"} {
		if !strings.Contains(app.Cmd, want) {
			t.Errorf("cmd %q missing %q", app.Cmd, want)
		}
	}
	if bad := unknownPlaceholder(app.Cmd); bad != "" {
		// ${VAR} shell expansions are fine; only unknown bare {x} placeholders
		// are rejected.
		t.Errorf("cmd contains unknown placeholder %s: %q", bad, app.Cmd)
	}

	// A CLI tool with no web framework → desktop card.
	cli := t.TempDir()
	if err := os.WriteFile(filepath.Join(cli, "requirements.txt"), []byte("rich\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cli, "app.py"), []byte("print('hi')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generateAppManifest(cli, "tool"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	app, err = loadAppManifest(cli)
	if err != nil || app == nil || !app.Desktop {
		t.Fatalf("cli python = %+v, %v; want desktop", app, err)
	}

	// pyproject-only project installs editable.
	py := t.TempDir()
	if err := os.WriteFile(filepath.Join(py, "pyproject.toml"), []byte("[project]\nname = 'x'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(py, "run.py"), []byte("print()\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generateAppManifest(py, "xtool"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	pyApp, err := loadAppManifest(py)
	if err != nil || pyApp == nil || !strings.Contains(pyApp.Cmd, "-e .") {
		t.Errorf("pyproject cmd = %q, %v; want editable install", pyApp.Cmd, err)
	}

	// No entrypoint script → refusal that names what it looked for.
	bare := t.TempDir()
	if err := os.WriteFile(filepath.Join(bare, "requirements.txt"), []byte("rich\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bare, "lib.py"), []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = generateAppManifest(bare, "nopy")
	if err == nil || !strings.Contains(err.Error(), "entrypoint") {
		t.Errorf("error = %v, want an entrypoint refusal", err)
	}
}

// A C source repository (the ImageMagick shape: configure scripts, C files,
// and a root index.html that is only a redirect) must refuse honestly as a
// C/C++ project — never fall into the static-site branch over one HTML file.
func TestGenerateAppManifestCProjectRefusal(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"configure", "Makefile.am", "index.html", "README.txt"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	err := generateAppManifest(dir, "imagemagick")
	if err == nil || !strings.Contains(err.Error(), "C/C++") {
		t.Fatalf("error = %v, want a named C/C++ refusal", err)
	}

	// The classifier side of the same rule: C indicators beat a root .html.
	if kind, _ := discoverableProject(dir); kind != "" {
		t.Errorf("discoverableProject = %q for a C tree with a root index.html; want no kind", kind)
	}

	// …while a real static folder (nothing but pages) still classifies.
	site := t.TempDir()
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<p>hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if kind, entry := discoverableProject(site); kind != "static" || entry != "index.html" {
		t.Errorf("discoverableProject(site) = %q,%q; want static,index.html", kind, entry)
	}
}

func TestGenerateAppManifestNode(t *testing.T) {
	// An Express app: package.json + server.js → web card, npm install in
	// the cmd, node declared as a prerequisite.
	web := t.TempDir()
	if err := os.WriteFile(filepath.Join(web, "package.json"),
		[]byte(`{"name":"mysite","dependencies":{"express":"^4.19.0"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(web, "server.js"), []byte("console.log(1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generateAppManifest(web, "mysite"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	app, err := loadAppManifest(web)
	if err != nil {
		t.Fatalf("generated manifest invalid: %v", err)
	}
	if app.Desktop || app.Port != 0 || app.Cmd == "" {
		t.Errorf("web node = desktop %v port %d cmd %q", app.Desktop, app.Port, app.Cmd)
	}
	for _, want := range []string{"npm install --omit=dev", "node server.js", "node_modules"} {
		if !strings.Contains(app.Cmd, want) {
			t.Errorf("cmd %q missing %q", app.Cmd, want)
		}
	}
	if bad := unknownPlaceholder(app.Cmd); bad != "" {
		// ${VAR} shell expansions are fine; only unknown bare {x} placeholders
		// are rejected.
		t.Errorf("cmd contains unknown placeholder %s: %q", bad, app.Cmd)
	}
	if len(app.Requires) != 1 || app.Requires[0] != "node" {
		t.Errorf("requires = %v, want [node]", app.Requires)
	}

	// A CLI tool with a bin field → desktop card running that file.
	cli := t.TempDir()
	if err := os.WriteFile(filepath.Join(cli, "package.json"),
		[]byte(`{"name":"rea","bin":{"rea":"dist/cli.js"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cli, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cli, "dist", "cli.js"), []byte("console.log(1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generateAppManifest(cli, "rea"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	app, err = loadAppManifest(cli)
	if err != nil || app == nil || !app.Desktop {
		t.Fatalf("cli node = %+v, %v; want desktop", app, err)
	}
	if !strings.Contains(app.Cmd, "node dist/cli.js") {
		t.Errorf("cli cmd = %q, want the bin entry", app.Cmd)
	}

	// scripts.start wins over main and conventional files.
	start := t.TempDir()
	if err := os.WriteFile(filepath.Join(start, "package.json"),
		[]byte(`{"name":"x","main":"lib/entry.js","scripts":{"start":"node build/serve.js"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"lib/entry.js", "build/serve.js"} {
		p := filepath.Join(start, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := generateAppManifest(start, "x"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	app, err = loadAppManifest(start)
	if err != nil || !strings.Contains(app.Cmd, "npm start") {
		t.Errorf("scripts.start cmd = %q, %v; want npm start", app.Cmd, err)
	}

	// A compose file beside a Node app is dev infrastructure — the Node app
	// still wins.
	infra := t.TempDir()
	if err := os.WriteFile(filepath.Join(infra, "package.json"),
		[]byte(`{"name":"api","dependencies":{"fastify":"^4"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(infra, "server.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(infra, "docker-compose.yml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generateAppManifest(infra, "api"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	app, err = loadAppManifest(infra)
	if err != nil || app.Desktop || !strings.Contains(app.Cmd, "node server.js") {
		t.Errorf("node+compose = %+v, %v; want the node app", app, err)
	}

	// No entrypoint anywhere → refusal that names what it looked for.
	bare := t.TempDir()
	if err := os.WriteFile(filepath.Join(bare, "package.json"), []byte(`{"name":"nul"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	err = generateAppManifest(bare, "nul")
	if err == nil || !strings.Contains(err.Error(), "entrypoint") {
		t.Errorf("error = %v, want an entrypoint refusal", err)
	}
}

func TestGenerateAppManifestCompose(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env.example"), []byte("KEY=\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generateAppManifest(dir, "pentagi"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	app, err := loadAppManifest(dir)
	if err != nil {
		t.Fatalf("generated manifest invalid: %v", err)
	}
	if !app.Desktop || app.Cmd != "docker compose up" {
		t.Errorf("compose app = desktop %v cmd %q; want desktop + docker compose up", app.Desktop, app.Cmd)
	}
	if len(app.Requires) != 1 || app.Requires[0] != "docker" {
		t.Errorf("requires = %v, want [docker]", app.Requires)
	}
	if !fileExists(filepath.Join(dir, ".env")) {
		t.Error(".env was not seeded from .env.example")
	}
}

func TestGenerateManifestMarksMCPPackageAsCli(t *testing.T) {
	dir := t.TempDir()
	// A Node package whose start runs an MCP stdio server and that ships
	// the npm MCP registry's server.json — the rea-agents shape.
	pkg := `{"name":"rea-agents","version":"6.7.0","scripts":{"start":"node scripts/rea.mjs mcp"}}`
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "scripts", "rea.mjs"), []byte("// mcp"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "server.json"), []byte(`{"name":"io.x/rea","transport":{"type":"stdio"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generateAppManifest(dir, "rea-agents"); err != nil {
		t.Fatalf("generateAppManifest: %v", err)
	}
	a, err := loadAppManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Cli {
		t.Error("an MCP stdio package (server.json, no web deps) must generate as a CLI app")
	}
	if !a.Desktop {
		t.Error("CLI apps ride the desktop lifecycle (PID liveness, no port)")
	}
}
