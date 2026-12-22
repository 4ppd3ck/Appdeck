// Git import: POST /api/import?url=<repository url> clones a git repository
// (shallow, one branch) and installs it like a folder import. Repositories
// are code, not app packages: when the clone has no app.json one is
// generated from the project layout (Cargo workspace, Go module, Python or
// Node project, compose stack, or a root HTML page), and when there is no
// icon an image found in the repo is used
// or a lettered icon.svg is generated. Nothing is executed at import time —
// the clone only writes files.
//
// Platform gate: a repository whose releases, README or dependency
// manifests bind it to an OS this launcher is not running is refused with
// the evidence (platform.go) — ?force=1 imports anyway, the same override
// the dialog's pre-flight platform ask offers.
//
// Monorepos: GitHub's web-UI folder URL —
// https://github.com/<owner>/<repo>/tree/<branch>/<folder> — imports only
// that folder as the app. The whole repo is still fetched (shallow), but
// only the folder is validated and installed.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// gitCloneTimeout bounds one clone; shallow single-branch clones of app-sized
// repositories finish well inside it.
const gitCloneTimeout = 10 * time.Minute

// gitSource is what an import URL points at: a repository (whole, or one
// folder inside it) and the suggested app name. owner/repo name the project
// for the prebuilt-release lookup (releases.go).
type gitSource struct {
	cloneURL string
	ref      string // branch or tag to check out ("" = remote default)
	subpath  string // folder inside the repo to install ("" = whole repo)
	name     string // suggested app name
	host     string // e.g. github.com ("" when unknown)
	owner    string // repository owner ("" when unknown)
	repo     string // repository name ("" when unknown)
}

// parseGitURL recognizes the URL shapes an import can clone: the plain
// repository form on the known hosts (github.com/gitlab.com/bitbucket.org/
// codeberg.org/sr.ht), the explicit .git form everywhere else, and GitHub's
// /tree/<ref>/<folder> subfolder form. It returns false for anything else —
// release-asset links and raw files keep flowing through the ordinary
// download path.
func parseGitURL(rawurl string) (gitSource, bool) {
	u, err := url.Parse(strings.TrimSpace(rawurl))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return gitSource{}, false
	}
	host := strings.ToLower(u.Hostname())
	segs := nonEmptySegments(u.Path)
	if len(segs) == 0 {
		return gitSource{}, false
	}
	for _, s := range segs {
		// Subfolder paths come from user-typed URLs; keep them inside the
		// clone and out of Windows drive syntax.
		if s == "." || s == ".." || strings.ContainsAny(s, "\\/:") {
			return gitSource{}, false
		}
	}
	base := u.Scheme + "://" + u.Host
	switch {
	case host == "github.com":
		if len(segs) >= 4 && strings.EqualFold(segs[2], "tree") {
			return gitSource{
				cloneURL: base + "/" + segs[0] + "/" + segs[1],
				ref:      segs[3],
				subpath:  strings.Join(segs[4:], "/"),
				name:     stripGitSuffix(segs[1]),
				host:     host, owner: segs[0], repo: stripGitSuffix(segs[1]),
			}, true
		}
		if len(segs) == 2 {
			return gitSource{
				cloneURL: base + "/" + segs[0] + "/" + segs[1],
				name:     stripGitSuffix(segs[1]),
				host:     host, owner: segs[0], repo: stripGitSuffix(segs[1]),
			}, true
		}
		return gitSource{}, false
	case host == "gitlab.com" || host == "bitbucket.org" || host == "codeberg.org" || strings.HasSuffix(host, ".sr.ht"):
		if len(segs) == 2 {
			return gitSource{
				cloneURL: base + "/" + segs[0] + "/" + segs[1],
				name:     stripGitSuffix(segs[1]),
				host:     host, owner: segs[0], repo: stripGitSuffix(segs[1]),
			}, true
		}
		return gitSource{}, false
	}
	// Any other host: only the explicit .git form.
	last := segs[len(segs)-1]
	if len(segs) >= 2 && strings.HasSuffix(strings.ToLower(last), ".git") {
		name := stripGitSuffix(last)
		return gitSource{cloneURL: base + "/" + strings.Join(segs, "/"), name: name}, true
	}
	return gitSource{}, false
}

func stripGitSuffix(name string) string {
	if strings.HasSuffix(strings.ToLower(name), ".git") {
		return name[:len(name)-4]
	}
	return name
}

func nonEmptySegments(path string) []string {
	var segs []string
	for _, s := range strings.Split(path, "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	return segs
}

// gitToolPath locates the git binary through the shared lookup (a
// user-registered path from the 🧰 tab wins; then PATH; then the well-known
// locations — double-clicked .app launches get a minimal PATH, the same
// problem goToolPath works around).
func gitToolPath() (string, error) {
	if p := findToolPath("git", "git"); p != "" {
		return p, nil
	}
	return "", exec.ErrNotFound
}

// importGit clones src and installs it: the whole repository, or — when the
// URL named a folder — just that folder. A missing app.json is generated and
// a missing icon backfilled before the folder-import validation runs, so a
// plain code repository imports with zero app-side changes.
//
// GitHub repositories try the prebuilt path first (releases.go): a binary the
// project already published installs instantly; ?source=1 opts out and always
// imports from source.
func (s *Server) importGit(w http.ResponseWriter, src gitSource, qs map[string]string, job *jobLog) {
	if importCanceled(w, job) {
		return
	}
	releasesHint := ""
	var rel *ghReleaseInfo
	var relErr error
	if src.owner != "" && qs["source"] != "1" {
		rel, relErr = fetchBestRelease(src)
		if rel != nil {
			appname := strings.TrimSpace(qs["appname"])
			if appname == "" {
				appname = src.name
				if src.subpath != "" {
					appname = filepath.Base(src.subpath)
				}
			}
			// The tag is what this import installs — the success tail stamps
			// it into the manifest next to origin.
			job.setVersion(rel.Tag)
			if handled, why := s.importReleaseAssets(w, rel, src.owner+"/"+src.repo, appname, qs, job); handled {
				return
			} else if why != "" {
				releasesHint = why
			}
		} else if relErr != nil {
			releasesHint = relErr.Error()
		}
	}
	git, err := gitToolPath()
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "git toolchain not found — install git (https://git-scm.com) and try again"})
		return
	}
	tmp, err := os.MkdirTemp("", "appdeck-git-")
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer os.RemoveAll(tmp)
	job.logf("cloning %s…", src.name)
	job.logf("$ git clone --depth 1 --single-branch %s", src.cloneURL)
	if err := gitClone(git, src, tmp, job); err != nil {
		job.finish(err.Error())
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if importCanceled(w, job) {
		return
	}
	appDir := tmp
	if src.subpath != "" {
		sub := filepath.Join(append([]string{tmp}, strings.Split(src.subpath, "/")...)...)
		clean, err := filepath.Abs(sub)
		tmpAbs, _ := filepath.Abs(tmp)
		if err != nil || !strings.HasPrefix(clean, tmpAbs+string(filepath.Separator)) {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid folder in URL"})
			return
		}
		if info, err := os.Stat(clean); err != nil || !info.IsDir() {
			where := "the repository"
			if src.ref != "" {
				where = "branch " + src.ref + " of the repository"
			}
			s.writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": fmt.Sprintf("%s has no folder %q — check the URL", where, src.subpath)})
			return
		}
		// Only the named folder becomes the app: move it into its own temp
		// dir (same volume, so this is a rename) and install from there.
		stage, err := os.MkdirTemp("", "appdeck-app-")
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		defer os.RemoveAll(stage)
		if err := os.Rename(clean, filepath.Join(stage, "app")); err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		appDir = filepath.Join(stage, "app")
	} else {
		// Read the commit before the history goes: the short SHA is the
		// version stamp for a source import.
		job.setVersion(gitHeadSHA(git, appDir))
		os.RemoveAll(filepath.Join(appDir, ".git")) // history never installs
		// Monorepo auto-detection: the URL named the whole repository but
		// the root carries no layout the launcher runs at all. A nested
		// folder that looks like an app (app.json, go.mod, package.json, …)
		// becomes the app instead — the GitHub web-UI /tree/<ref>/<folder>
		// behavior, discovered from the tree itself. The name follows the
		// folder the way an explicit subfolder URL would. A root that is
		// itself runnable (even only as a static page) is never overridden:
		// the author's top level is the more deliberate choice.
		if layoutRank(appDir) == -1 {
			if sub, _ := nestedAppDir(appDir); sub != "" {
				job.logf("no app at the repository root — installing the nested app in %s",
					strings.TrimPrefix(strings.TrimPrefix(sub, appDir), string(filepath.Separator)))
				appDir = sub
				src.name = filepath.Base(sub)
				os.RemoveAll(filepath.Join(appDir, ".git"))
			}
		}
	}
	// What this import installed, when the prebuilt path was not taken: the
	// cloned commit's short SHA. A tag/branch URL re-imports the same ref,
	// so the SHA is the honest version stamp for a source import.

	// Platform gate: a repository whose releases, README or dependency
	// manifests bind it to another OS installs only a card that can never
	// start here. Refuse with the evidence — ?force=1 overrides, the same
	// way the dialog's pre-flight platform ask does.
	if qs["force"] != "1" {
		if c := detectPlatformConflict(appDir, rel, runtime.GOOS); c != nil {
			for _, line := range c.evidence {
				job.logf("platform check: %s", line)
			}
			job.finish(c.message)
			s.writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":           c.message,
				"platformBlocked": c.os,
			})
			return
		}
	}
	// The repository's social-preview image is the icon the author chose for
	// GitHub — a far better tile than a generated letter. Fetched before the
	// icon backfill runs so a successful download wins over the fallbacks.
	if src.host == "github.com" && src.owner != "" {
		fetchRepoSocialIcon(src.owner, src.repo, appDir)
	}
	name := strings.TrimSpace(qs["appname"])
	if name == "" {
		name = src.name
		if src.subpath != "" {
			name = filepath.Base(src.subpath)
		}
	}
	if err := prepareGeneratedApp(appDir, name); err != nil {
		msg := err.Error()
		if hint := releasesFailureHint(releasesHint, src); hint != "" {
			msg += "\n\n" + hint
		}
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
		return
	}
	s.importFolder(w, appDir, job)
}

// releasesFailureHint turns a skipped prebuilt lookup into the actionable
// next step: the project's releases page, where a binary for this platform
// may exist even when the automated lookup found none.
func releasesFailureHint(reason string, src gitSource) string {
	if src.owner == "" {
		return ""
	}
	what := "no prebuilt release asset matched " + runtime.GOOS + "/" + runtime.GOARCH
	if reason != "" {
		what = reason
	}
	switch src.host {
	case "github.com":
		return "Prebuilt binaries, if the project ships any: " +
			"https://github.com/" + src.owner + "/" + src.repo + "/releases — " +
			"download one for this platform and drop it into the import dialog (" + what + ")"
	case "gitlab.com":
		return "Prebuilt binaries, if the project ships any: " +
			"https://gitlab.com/" + src.owner + "/" + src.repo + "/-/releases — " +
			"download one for this platform and drop it into the import dialog (" + what + ")"
	case "codeberg.org":
		return "Prebuilt binaries, if the project ships any: " +
			"https://codeberg.org/" + src.owner + "/" + src.repo + "/releases — " +
			"download one for this platform and drop it into the import dialog (" + what + ")"
	case "bitbucket.org":
		return "Prebuilt binaries, if the project ships any: " +
			"https://bitbucket.org/" + src.owner + "/" + src.repo + "/downloads — " +
			"download one for this platform and drop it into the import dialog (" + what + ")"
	}
	return ""
}

// nestedAppDir looks one and two levels below root for a folder that looks
// like an app, for plain repository URLs whose app lives in a subfolder
// (a monorepo the author did not link with a /tree/… URL). It returns the
// best candidate folder and its layout rank; ("", -1) when nothing looks
// like an app. Hidden folders, node_modules and build output are skipped.
// Ties prefer the shallowest folder, then the alphabetically first — a
// stable, explainable choice.
func nestedAppDir(root string) (string, int) {
	best, bestRank, bestDepth := "", -1, 0
	consider := func(dir string, depth int) {
		r := layoutRank(dir)
		if r >= 0 && (best == "" || r < bestRank || (r == bestRank && depth < bestDepth)) {
			best, bestRank, bestDepth = dir, r, depth
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", -1
	}
	for _, e := range entries {
		if !e.IsDir() || skipNestedDir(e.Name()) {
			continue
		}
		sub := filepath.Join(root, e.Name())
		consider(sub, 1)
		inner, err := os.ReadDir(sub)
		if err != nil {
			continue
		}
		for _, ie := range inner {
			if !ie.IsDir() || skipNestedDir(ie.Name()) {
				continue
			}
			consider(filepath.Join(sub, ie.Name()), 2)
		}
	}
	return best, bestRank
}

// skipNestedDir names the folders that are never an app home: dependency
// trees, build output, tests, CI scaffolding, anything hidden.
func skipNestedDir(name string) bool {
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
		return true
	}
	switch strings.ToLower(name) {
	case "node_modules", "vendor", "target", "dist", "build", "bin", "obj",
		"test", "tests", "testdata", "docs", "examples", "tools",
		"internal", "pkg", "cmd", "src-tauri":
		return true
	}
	return false
}

// layoutRank scores how readily a folder is an app the launcher can run:
// lower is better, -1 is "no recognizable layout". The ranks mirror
// generateAppManifest's switch order — an explicit manifest outranks a
// toolchain manifest, which outranks a bare HTML page.
func layoutRank(dir string) int {
	switch {
	case fileExists(filepath.Join(dir, manifestFileName)):
		return 0
	case composeFile(dir) != "":
		return 1
	case fileExists(filepath.Join(dir, "Cargo.toml")):
		return 2
	case fileExists(filepath.Join(dir, "go.mod")):
		return 3
	case fileExists(filepath.Join(dir, "package.json")):
		return 4
	case isPythonProject(dir):
		return 5
	case hasRootHTML(dir):
		return 6
	}
	return -1
}

// gitHeadSHA returns the short SHA of the clone at dir ("" when git or the
// clone is unavailable — the version stamp is best effort).
func gitHeadSHA(git, dir string) string {
	cmd := exec.Command(git, "-C", dir, "rev-parse", "--short", "HEAD")
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// fetchRepoSocialIcon downloads a repository's GitHub social-preview image
// (the open-graph card the author configures) into the app folder as
// icon.png. Best effort by design: a failure leaves the icon backfill to
// run — repo file candidates, then the generated letter.
func fetchRepoSocialIcon(owner, repo, dir string) {
	for _, ic := range appIconNames {
		if fileExists(filepath.Join(dir, ic.name)) {
			return // an icon already exists — the author's or the repo's
		}
	}
	req, err := http.NewRequest(http.MethodGet,
		"https://opengraph.githubassets.com/1/"+owner+"/"+repo, nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", "AppDeck")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK ||
		!strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
		return // the repository has no configured social image (404/HTML)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || len(data) == 0 || !bytes.HasPrefix(data, []byte("\x89PNG")) {
		return // only real PNGs: the dashboard tiles render raster icons
	}
	_ = os.WriteFile(filepath.Join(dir, "icon.png"), data, 0o644)
}

// gitClone runs a shallow single-branch clone into dest. The job's context
// is the parent (Cancel button, no-progress watchdog) with the clone's own
// hard timeout on top; --progress streams git's own counters (counting,
// receiving) into the import log, which both shows movement for big repos
// and keeps the watchdog's clock alive.
//
// A GitHub clone that fails for want of credentials is retried once with
// the token this machine already trusts (gh CLI, GITHUB_TOKEN, git
// credential helper — the same discovery the release API uses), so private
// repositories import without the user having to do anything. The token
// never appears in the log: the retry prints the redacted URL.
func gitClone(git string, src gitSource, dest string, job *jobLog) error {
	err := runGitClone(git, src.cloneURL, src.ref, dest, job)
	if err == nil || !gitCloneNeedsAuth(err) || src.host != "github.com" || src.owner == "" {
		return err
	}
	token := githubToken()
	if token == "" {
		return err
	}
	authed := "https://x-access-token:" + token + "@" + src.host + "/" + src.owner + "/" + stripGitSuffix(src.repo)
	job.logf("clone needs credentials — retrying with this machine's GitHub token")
	return runGitClone(git, authed, src.ref, dest, job)
}

// gitCloneNeedsAuth reports whether a clone failure looks like a private
// repository (or an anonymous rate limit) rather than a bad URL or a
// missing network — the shapes a stored token can actually fix.
func gitCloneNeedsAuth(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, marker := range []string{
		"authentication failed", "could not read username", "terminal prompts disabled",
		"403", "404", "requested upstream", "repository not found",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// runGitClone runs one git clone invocation (the anonymous one, or the
// token-authenticated retry). The URL is logged redacted: anything between
// a scheme and the following @ is a credential.
func runGitClone(git, cloneURL, ref, dest string, job *jobLog) error {
	args := []string{"clone", "--depth", "1", "--single-branch", "--progress"}
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	args = append(args, cloneURL, dest)
	baseCtx := context.Background()
	if job != nil {
		baseCtx = job.Context()
	}
	ctx, cancel := context.WithTimeout(baseCtx, gitCloneTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, git, args...)
	// A canceled clone kills git itself, but its helper (git-remote-https)
	// can keep the output pipe open and stall Run() past the kill. WaitDelay
	// makes Run return once the process is dead even if the pipe lingers.
	cmd.WaitDelay = 5 * time.Second
	hideWindow(cmd)
	var out bytes.Buffer
	if job != nil {
		cmd.Stdout = &out
		cmd.Stderr = io.MultiWriter(&out, &cloneProgress{job: job})
	} else {
		cmd.Stdout = &out
		cmd.Stderr = &out
	}
	if err := cmd.Run(); err != nil {
		if job != nil && job.Canceled() {
			return errImportCanceled
		}
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("git clone timed out after %s", gitCloneTimeout)
		}
		message := strings.TrimSpace(out.String())
		if message == "" {
			message = err.Error()
		}
		return fmt.Errorf("git clone failed: %s", lastLines(message, 8))
	}
	return nil
}

// cloneProgress turns git's --progress stderr stream into import-log lines:
// git rewrites one line per tick ("Receiving objects:  47% (123/261)"), so
// only the 10% milestones of each counter are logged — enough movement in
// the dock (and for the no-progress watchdog) without flooding it. Anything
// that is not a progress line (warnings, errors) logs once, verbatim.
type cloneProgress struct {
	job     *jobLog
	lastPct map[string]int
}

func (c *cloneProgress) Write(p []byte) (int, error) {
	n := len(p)
	// git rewrites progress lines with \r; treat both as line breaks.
	for _, line := range strings.Split(strings.ReplaceAll(string(p), "\r", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		counter, pct, ok := strings.Cut(line, ":")
		if !ok || !strings.Contains(line, "%") {
			c.job.logf("git: %s", line)
			continue
		}
		pctVal := progressPercent(pct)
		if pctVal < 0 {
			continue // an intermediate rewrite of the same counter
		}
		if c.lastPct == nil {
			c.lastPct = map[string]int{}
		}
		if last, seen := c.lastPct[counter]; !seen || pctVal/10 != last/10 || pctVal == 100 {
			c.lastPct[counter] = pctVal
			c.job.logf("git: %s", line)
		}
	}
	return n, nil
}

// progressPercent pulls the integer percentage out of a git progress tail
// ("  47% (123/261), 900 KiB" → 47; -1 when there is none).
func progressPercent(rest string) int {
	j := strings.Index(rest, "%")
	if j <= 0 {
		return -1
	}
	pct := 0
	for _, r := range rest[:j] {
		if r < '0' || r > '9' {
			return -1
		}
		pct = pct*10 + int(r-'0')
	}
	return pct
}

// lastLines keeps the tail of a long command output — the part that carries
// the actual error.
func lastLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// prepareGeneratedApp backfills what a plain code repository lacks: an
// app.json generated from the project layout when none exists, and an icon
// (found in the repo, else generated) when there is none. An existing
// manifest is validated but never overwritten.
func prepareGeneratedApp(dir, name string) error {
	manifestPath := filepath.Join(dir, manifestFileName)
	if _, err := os.Stat(manifestPath); err == nil {
		if _, err := loadAppManifest(dir); err != nil {
			return fmt.Errorf("the repository has an app.json but it is not valid: %v", err)
		}
	} else if err := generateAppManifest(dir, name); err != nil {
		return err
	}
	return ensureAppIcon(dir, name)
}

// generateAppManifest writes an app.json for a repository that has none,
// deriving the launch mode from the layout: a Cargo workspace builds with
// cargo (desktop unless it serves HTTP), a Go module with go (same rule), a
// Python project installs a venv on first start, a Node project runs
// npm install + the package entrypoint, a root HTML page is hosted
// in-process, a compose-only repository runs through the docker CLI.
// Anything else is refused with what the author needs to add.
func generateAppManifest(dir, name string) error {
	id := slugify(name)
	if id == "" {
		return fmt.Errorf("%q produces no valid app id", name)
	}
	a := App{ID: id, Name: name, Category: "Tools", Icon: "📦", URLPath: "/"}
	// Mine the repository's own words before the layout switch fills the
	// structural fields: the README's first paragraph is the description,
	// and package.json / Cargo.toml / pyproject.toml carry a version the
	// generated manifest would otherwise omit.
	a.Desc, a.Version = mineProjectMetadata(dir)
	switch {
	case fileExists(filepath.Join(dir, "Cargo.toml")):
		bin, err := pickRustBinary(dir, id)
		if err != nil {
			return err
		}
		a.Binary = bin
		if rustHTTPProject(dir) {
			a.Port = 0
		} else {
			a.Desktop = true
		}
	case fileExists(filepath.Join(dir, "go.mod")):
		if err := checkGoToolchain(dir); err != nil {
			return err
		}
		a.Binary = id + "-launcher"
		a.Requires = []string{"go"}
		if !goHTTPEntrypoint(dir) {
			a.Desktop = true
		}
	case isPythonProject(dir):
		cmdLine, web, err := generatePythonRun(dir)
		if err != nil {
			return err
		}
		a.Cmd = cmdLine
		a.Icon = "🐍"
		if web {
			a.Port = 0
		} else {
			a.Desktop = true
		}
	case fileExists(filepath.Join(dir, "package.json")):
		cmdLine, web, err := generateNodeRun(dir)
		if err != nil {
			return err
		}
		a.Cmd = cmdLine
		a.Icon = "⬢"
		a.Requires = []string{"node"}
		if web {
			a.Port = 0
		} else {
			a.Desktop = true
			// An MCP stdio server / CLI toolkit (the npm registry's
			// server.json is its manifest) has no service mode and no
			// window: it belongs with the ⌨ CLI tools, not among windowed
			// desktop apps.
			if fileExists(filepath.Join(dir, "server.json")) {
				a.Cli = true
				a.Icon = "⌨"
			}
		}
	case dotnetProject(dir):
		// .NET: dotnet run builds on first start and runs the root project;
		// ASP.NET Core references mark the web shape (everything else is a
		// desktop card — console tools, WPF/WinForms, Avalonia).
		a.Cmd = "dotnet run"
		a.Icon = "🔷"
		a.Requires = []string{"dotnet"}
		if dotnetWebProject(dir) {
			a.Port = 0
		} else {
			a.Desktop = true
		}
	case fileExists(filepath.Join(dir, "pom.xml")):
		// Maven: build once when the target jar does not exist, then run it.
		// Spring Boot's starter in the pom marks the web shape.
		a.Cmd = `if [ ! -d target ]; then mvn -q -DskipTests package; fi; ` +
			`exec java -jar "$(find target -maxdepth 1 -name '*.jar' | head -1)"`
		a.Icon = "☕"
		a.Requires = []string{"java"}
		if specContains(dir, "pom.xml", "spring-boot") {
			a.Port = 0
		} else {
			a.Desktop = true
		}
	case gradleProject(dir):
		// Gradle: the wrapper runs whatever the build script's run task does.
		a.Cmd = "./gradlew run"
		a.Icon = "☕"
		a.Requires = []string{"java"}
		a.Desktop = true
	case fileExists(filepath.Join(dir, "Gemfile")):
		// Ruby: bundler installs the gem set, then bundler exec runs the
		// entrypoint (bundle check is a fast no-op once gems are in).
		entry, err := rubyEntry(dir)
		if err != nil {
			return err
		}
		a.Cmd = `bundle check >/dev/null 2>&1 || bundle install; exec bundle exec ruby ` + entry
		a.Icon = "💎"
		a.Requires = []string{"ruby"}
		if specContains(dir, "Gemfile", "sinatra") || specContains(dir, "Gemfile", "rails") ||
			specContains(dir, "Gemfile.lock", "sinatra") || specContains(dir, "Gemfile.lock", "rails") {
			a.Port = 0
		} else {
			a.Desktop = true
		}
	case fileExists(filepath.Join(dir, "build.zig")):
		a.Cmd = "zig build run"
		a.Icon = "⚡"
		a.Requires = []string{"zig"}
		a.Desktop = true
	default:
		kind, entry := discoverableProject(dir)
		if kind == "static" {
			a.ServedBy = "launcher"
			if entry != "index.html" {
				a.URLPath = "/" + entry
			}
			break
		}
		// An agent-skill repository (a root SKILL.md — the Claude Code,
		// Codex, OpenCode, Antigravity and MiniMax Code convention) is
		// instructions plus example pages, not a process: host it
		// in-process and generate a front page that links the pages and
		// docs the repository ships.
		if skillPath := skillManifestPath(dir); skillPath != "" {
			skillName, skillDesc := skillFrontmatter(skillPath)
			if skillName != "" {
				a.Name = skillName
			}
			if skillDesc != "" {
				a.Desc = truncateRunes(skillDesc, 180)
			}
			a.Icon = "🧩"
			a.ServedBy = "launcher"
			a.URLPath = "/"
			if err := generateSkillIndex(dir, skillName, skillDesc); err != nil {
				return err
			}
			break
		}
		// A compose-only repository (no other recognized layout) runs
		// through the docker CLI: the tracked process is `compose up`
		// itself, so the card stops when the stack stops. Config comes from
		// the project's own .env template when the repo ships one.
		if composeFile(dir) != "" {
			a.Cmd = "docker compose up"
			a.Icon = "🐳"
			a.Desktop = true
			a.Requires = []string{"docker"}
			copyComposeEnv(dir)
			break
		}
		// Name the layouts the launcher cannot run yet — a refusal that
		// says what was found is actionable, one that says "no layout" is
		// not (a Next.js site and an empty folder currently read the same).
		if files := cProjectIndicators(dir); len(files) > 0 {
			return fmt.Errorf("the repository is a C/C++ source project (%s) — AppDeck cannot "+
				"build C/C++ from source; import a prebuilt binary from the project's releases "+
				"instead, or add an app.json with a cmd field to run it yourself",
				strings.Join(files[:min(3, len(files))], ", "))
		}
		return fmt.Errorf("the repository has no app.json and no recognizable layout " +
			"(Cargo.toml, go.mod, package.json, or a root .html page) — add an app.json describing the app")
	}
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, manifestFileName), data, 0o644)
}

// isPythonProject reports whether the repository is a Python project by its
// dependency manifests (requirements.txt, pyproject.toml, setup.py).
func isPythonProject(dir string) bool {
	return fileExists(filepath.Join(dir, "requirements.txt")) ||
		fileExists(filepath.Join(dir, "pyproject.toml")) ||
		fileExists(filepath.Join(dir, "setup.py"))
}

// mineProjectMetadata reads the project's own metadata files for the
// description and version a generated manifest would otherwise omit: the
// README's first prose paragraph and the version field of package.json,
// Cargo.toml or pyproject.toml. Everything is best effort — ("", "") when
// nothing is found, and the manifest switch may overwrite the version with
// a more specific source later.
func mineProjectMetadata(dir string) (desc, version string) {
	desc = readmeFirstParagraph(dir)
	for _, v := range []string{packageJSONVersion(dir), cargoVersion(dir), pyprojectVersion(dir)} {
		if v != "" {
			version = v
			break
		}
	}
	return desc, version
}

// readmeFiles are the root spellings tried, in priority order.
var readmeFiles = []string{"README.md", "Readme.md", "readme.md", "README.txt", "README"}

// readmeFirstParagraph returns the README's first paragraph that carries
// prose: not a heading, not a badge row, not an image or code fence. Only
// the first 64 KiB are read — the interesting paragraph is always at the
// top, and some READMEs are enormous.
func readmeFirstParagraph(dir string) string {
	var data []byte
	for _, name := range readmeFiles {
		var err error
		data, err = os.ReadFile(filepath.Join(dir, name))
		if err == nil {
			break
		}
		data = nil
	}
	if data == nil {
		return ""
	}
	if len(data) > 64*1024 {
		data = data[:64*1024]
	}
	var b strings.Builder
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			if b.Len() > 0 {
				break // the paragraph ended
			}
			continue
		}
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, "```") ||
			strings.HasPrefix(line, "!") || strings.HasPrefix(line, "<") ||
			strings.HasPrefix(line, "|") || strings.HasPrefix(line, ">") ||
			strings.HasPrefix(line, "[!") {
			continue // heading, fence, image, HTML, table, quote, GitHub alert
		}
		// A line that is only badge images ("[![…](…)](…) …") is skipped.
		if stripped := strings.TrimSpace(badgeLinePattern.ReplaceAllString(line, "")); stripped == "" {
			continue
		}
		b.WriteString(line)
		b.WriteString(" ")
		if b.Len() > 300 {
			break // enough for a card description
		}
	}
	return truncateRunes(strings.TrimSpace(b.String()), 180)
}

// badgeLinePattern strips markdown badge-image links ("[![ci](…)](…)")
// from a candidate paragraph line.
var badgeLinePattern = regexp.MustCompile(`\[!\[[^\]]*\]\([^)]*\)\]\([^)]*\)`)

// packageJSONVersion reads the "version" field of package.json.
func packageJSONVersion(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return ""
	}
	var p struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(data, &p) != nil {
		return ""
	}
	return strings.TrimSpace(p.Version)
}

// cargoVersion reads the [package] version of Cargo.toml. Nested workspace
// member versions are out of scope — this runs on a directory that was
// already identified as the project root.
func cargoVersion(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "Cargo.toml"))
	if err != nil {
		return ""
	}
	return tomlTopLevelValue(string(data), "version", "[package]")
}

// pyprojectVersion reads the [project] version of pyproject.toml.
func pyprojectVersion(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "pyproject.toml"))
	if err != nil {
		return ""
	}
	return tomlTopLevelValue(string(data), "version", "[project]")
}

// tomlTopLevelValue pulls one key's quoted value from a TOML table
// ("version" inside the named table header). Tables before the target one
// are skipped, so a top-level `version` never leaks in.
func tomlTopLevelValue(data, key, table string) string {
	inTable := table == ""
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			inTable = strings.EqualFold(strings.TrimSpace(line), table)
			continue
		}
		if !inTable {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), key) {
			continue
		}
		return strings.Trim(strings.TrimSpace(v), `"'`)
	}
	return ""
}

// dotnetProject reports a .NET project: any root .csproj or solution file.
func dotnetProject(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".csproj", ".fsproj", ".sln":
			return true
		}
	}
	return false
}

// dotnetWebProject reports whether the project references ASP.NET Core —
// the marker of a web app in the .NET world.
func dotnetWebProject(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext == ".csproj" || ext == ".fsproj" {
			if specContains(dir, e.Name(), "Microsoft.AspNetCore") || specContains(dir, e.Name(), "Swashbuckle") {
				return true
			}
		}
	}
	return false
}

// gradleProject reports a Gradle project with a checked-in wrapper — the
// only form that runs without a separately installed Gradle.
func gradleProject(dir string) bool {
	return (fileExists(filepath.Join(dir, "build.gradle")) ||
		fileExists(filepath.Join(dir, "build.gradle.kts"))) &&
		fileExists(filepath.Join(dir, "gradlew"))
}

// rubyEntry picks the entrypoint a Ruby project runs, mirroring the
// conventional Python list.
func rubyEntry(dir string) (string, error) {
	for _, c := range []string{"main.rb", "app.rb", "server.rb", "run.rb", "start.rb", "bot.rb"} {
		if fileExists(filepath.Join(dir, c)) {
			return c, nil
		}
	}
	return "", fmt.Errorf("the repository is a Ruby project without a recognizable " +
		"entrypoint (looked for main.rb, app.rb, server.rb, run.rb, start.rb, bot.rb) — add an app.json with a cmd field")
}

// specContains reports whether the named file in dir contains the token —
// the cheap shape check the web-vs-desktop guesses use (no parser, files
// are small manifests).
func specContains(dir, file, token string) bool {
	data, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(data)), strings.ToLower(token))
}

// checkGoToolchain compares the go directive in go.mod against the
// installed Go: a repository that declares a newer toolchain than this
// machine has cannot build on first start, and the failure would only
// surface as a cryptic compile error. The refusal names both versions.
// Repositories without a go directive (or with no Go installed, which the
// build reports in its own words) pass.
func checkGoToolchain(dir string) error {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return nil
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) != 2 || fields[0] != "go" {
			continue
		}
		want, ok := goVersionParts(fields[1])
		if !ok {
			return nil
		}
		goBin, gerr := goToolPath()
		if gerr != nil {
			return nil // the build's own error names the missing toolchain
		}
		cmd := exec.Command(goBin, "version")
		hideWindow(cmd)
		out, err := cmd.Output()
		if err != nil {
			return nil
		}
		have, ok := goVersionParts(strings.TrimPrefix(strings.TrimSpace(string(out)), "go version "))
		if !ok {
			return nil
		}
		if have[0] < want[0] || (have[0] == want[0] && have[1] < want[1]) {
			return fmt.Errorf("the repository requires Go %s but this machine has Go %s — "+
				"upgrade Go (🧰 tab) to import it from source", fields[1], strings.TrimPrefix(strings.TrimSpace(string(out)), "go version "))
		}
		return nil
	}
	return nil
}

// goVersionParts parses a Go version ("1.24.3", or the leading "go1.24.3"
// of `go version` output) into [major, minor]; ok=false when unparseable.
func goVersionParts(v string) ([2]int, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "go")
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 {
		return [2]int{}, false
	}
	var out [2]int
	for i := 0; i < 2; i++ {
		n, err := strconv.Atoi(strings.TrimSpace(parts[i]))
		if err != nil {
			return [2]int{}, false
		}
		out[i] = n
	}
	return out, true
}

// pythonWebCrates are the server frameworks whose presence in a Python
// project's dependency files marks it as a web app (the rest — CLIs, bots,
// scripts — become desktop cards).
var pythonWebCrates = []string{
	"flask", "fastapi", "uvicorn", "django", "tornado", "bottle",
	"sanic", "quart", "starlette", "gradio", "streamlit",
}

// generatePythonRun builds the shell command that sets up and runs a Python
// repository, plus whether it should be a web card. The per-app virtual
// environment lives under APPDECK_DATA — the app's writable directory, so
// re-imports keep the installed environment — and is created plus filled on
// first Start. Deliberately brace-free: the manifest validator treats {…}
// tokens as placeholders, and POSIX cmd strings run under /bin/sh -c.
func generatePythonRun(dir string) (string, bool, error) {
	entry := ""
	for _, c := range []string{"main.py", "app.py", "server.py", "run.py", "bot.py", "start.py"} {
		if fileExists(filepath.Join(dir, c)) {
			entry = c
			break
		}
	}
	if entry == "" {
		return "", false, fmt.Errorf("the repository is a Python project without a recognizable " +
			"entrypoint (looked for main.py, app.py, server.py, run.py, bot.py, start.py) — add an app.json with a cmd field")
	}
	spec := ""
	if data, err := os.ReadFile(filepath.Join(dir, "requirements.txt")); err == nil {
		spec += strings.ToLower(string(data)) + "\n"
	}
	if data, err := os.ReadFile(filepath.Join(dir, "pyproject.toml")); err == nil {
		spec += strings.ToLower(string(data)) + "\n"
	}
	web := false
	for _, crate := range pythonWebCrates {
		if strings.Contains(spec, crate) {
			web = true
			break
		}
	}
	install := ""
	switch {
	case fileExists(filepath.Join(dir, "requirements.txt")):
		install = `-r requirements.txt`
	case fileExists(filepath.Join(dir, "pyproject.toml")) || fileExists(filepath.Join(dir, "setup.py")):
		install = `-e .`
	}
	var cmdLine string
	if runtime.GOOS == "windows" {
		py := `%APPDECK_DATA%\.venv\Scripts`
		setup := `python -m venv "%APPDECK_DATA%\.venv"`
		if install != "" {
			setup += ` && "` + py + `\pip" install -q ` + install
		}
		cmdLine = `if not exist "` + py + `\python.exe" (` + setup + `) & "` + py + `\python" ` + entry
	} else {
		setup := `${APPDECK_PYTHON:-python3} -m venv "$V"`
		if install != "" {
			setup += ` && "$V/bin/pip" install -q ` + install
		}
		cmdLine = `V="$APPDECK_DATA/.venv"; if [ ! -x "$V/bin/python" ]; then ` + setup + `; fi; exec "$V/bin/python" ` + entry
	}
	return cmdLine, web, nil
}

// nodeBuiltEntryFiles are the compiled-output entrypoints accepted before
// the build that produces them has run (build script present).
var nodeBuiltEntryFiles = []string{
	"dist/index.js", "dist/server.js", "dist/main.js", "lib/index.js",
}

// nodeWebCrates are the npm packages whose presence in package.json marks a
// project as a web app (the rest — CLIs, MCP servers, bots — become desktop
// cards).
var nodeWebCrates = []string{
	"express", "fastify", "koa", "hapi", "next", "nuxt", "hono",
	"polka", "restify", "@nestjs/core", "astro", "remix",
}

// nodeEntryFiles are the conventional entrypoints tried, in order, when
// package.json names none.
var nodeEntryFiles = []string{
	"server.js", "app.js", "index.js", "src/index.js", "src/server.js",
	"src/main.js", "dist/index.js", "dist/server.js", "lib/index.js",
}

// packageJSON is the slice of package.json the generator needs.
type packageJSON struct {
	Name    string            `json:"name"`
	Scripts map[string]string `json:"scripts"`
	Main    string            `json:"main"`
	Bin     json.RawMessage   `json:"bin"` // npm allows a string or a {"name": "file"} map
	Deps    map[string]string `json:"dependencies"`
	DevDeps map[string]string `json:"devDependencies"`
}

// generateNodeRun builds the shell command that installs dependencies on
// first start and runs a Node repository, plus whether it should be a web
// card. Dependencies install into the app folder itself (node_modules), so
// unlike Python there is no per-app environment to recreate — re-imports
// keep it. Deliberately brace-free: the manifest validator treats {…}
// tokens as placeholders, and POSIX cmd strings run under /bin/sh -c.
func generateNodeRun(dir string) (string, bool, error) {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return "", false, err
	}
	var p packageJSON
	if err := json.Unmarshal(data, &p); err != nil {
		return "", false, fmt.Errorf("package.json is not valid JSON: %v", err)
	}
	entry := ""
	if p.Scripts["start"] != "" {
		entry = "start" // npm start runs the author's own script
	}
	if entry == "" {
		var bin string
		if err := json.Unmarshal(p.Bin, &bin); err == nil && bin != "" &&
			fileExists(filepath.Join(dir, bin)) {
			entry = bin
		}
	}
	if entry == "" {
		var bins map[string]string
		if err := json.Unmarshal(p.Bin, &bins); err == nil {
			for _, bin := range bins {
				if bin != "" && fileExists(filepath.Join(dir, bin)) {
					entry = bin
					break
				}
			}
		}
	}
	if entry == "" && p.Main != "" && fileExists(filepath.Join(dir, p.Main)) {
		entry = p.Main
	}
	if entry == "" {
		for _, c := range nodeEntryFiles {
			if fileExists(filepath.Join(dir, c)) {
				entry = c
				break
			}
		}
	}
	// Build-step projects (TypeScript, Vite, Next.js): the compiled entry
	// lives in dist/ or lib/, which does not exist until `npm run build`
	// runs — so those candidates are accepted without the file existing,
	// as long as the package has a build script that will produce it.
	hasBuild := p.Scripts["build"] != ""
	if entry == "" && hasBuild {
		for _, c := range nodeBuiltEntryFiles {
			entry = c
			break
		}
	}
	if entry == "" {
		return "", false, fmt.Errorf("the repository is a Node.js project without a recognizable " +
			"entrypoint (looked for scripts.start, bin and main in package.json, and server.js, " +
			"app.js, index.js in the folder) — add an app.json with a cmd field")
	}
	isWebCrate := func(name string) bool {
		for _, c := range nodeWebCrates {
			if name == c || strings.HasPrefix(name, c+"/") {
				return true
			}
		}
		return false
	}
	web := false
	for _, names := range []map[string]string{p.Deps, p.DevDeps} {
		for name := range names {
			if isWebCrate(name) {
				web = true
				break
			}
		}
		if web {
			break
		}
	}
	run := "node " + entry
	if entry == "start" {
		run = "npm start"
	}
	// Built entries (and `npm start` on a project with a build script —
	// Next.js's start needs a production build in place) get a build step:
	// for dist/lib entries it runs when the output file is missing (so
	// re-imports that kept node_modules still rebuild after the sources
	// were replaced), otherwise it piggybacks on the fresh-install branch.
	builtEntry := strings.HasPrefix(entry, "dist/") || strings.HasPrefix(entry, "lib/")
	needBuild := hasBuild && (builtEntry || entry == "start" || fileExists(filepath.Join(dir, "tsconfig.json")))
	var cmdLine string
	if runtime.GOOS == "windows" {
		install := `if not exist node_modules npm install --omit=dev`
		switch {
		case needBuild && builtEntry:
			cmdLine = install + ` & if not exist ` + entry + ` npm run build & ` + run
		case needBuild:
			cmdLine = `if not exist node_modules (` + install + ` & npm run build) & ` + run
		default:
			cmdLine = install + ` & ` + run
		}
	} else {
		install := `if [ ! -d node_modules ]; then npm install --omit=dev; fi`
		switch {
		case needBuild && builtEntry:
			cmdLine = install + `; if [ ! -f ` + entry + ` ]; then npm run build; fi; exec ` + run
		case needBuild:
			cmdLine = `if [ ! -d node_modules ]; then npm install --omit=dev && npm run build; fi; exec ` + run
		default:
			cmdLine = install + `; exec ` + run
		}
	}
	return cmdLine, web, nil
}

// composeManifests are the root file names the docker CLI auto-detects.
var composeManifests = []string{
	"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml",
}

// composeFile returns the compose manifest at the repository root, or "".
func composeFile(dir string) string {
	for _, name := range composeManifests {
		if fileExists(filepath.Join(dir, name)) {
			return name
		}
	}
	return ""
}

// copyComposeEnv seeds .env from .env.example when the repository ships the
// example but no real env file: compose stacks (pentagi-style) keep their
// whole configuration there and refuse to start without it, and the example
// is the project's own template.
func copyComposeEnv(dir string) {
	if fileExists(filepath.Join(dir, ".env")) {
		return
	}
	if data, err := os.ReadFile(filepath.Join(dir, ".env.example")); err == nil {
		_ = os.WriteFile(filepath.Join(dir, ".env"), data, 0o644)
	}
}

// repoIconCandidates are the conventional places an icon hides in a
// repository, in priority order. Only well-named files are used — a random
// root screenshot would make a worse tile than a generated letter. .ico
// candidates sit last: the dashboard's general icon lookup serves them,
// but a PNG/SVG of the same mark renders better.
var repoIconCandidates = []string{
	"icon.png", "logo.png", "logo.svg", "icon.svg", "favicon.png",
	"assets/icon.png", "assets/icon.svg", "assets/logo.png", "assets/logo.svg",
	"docs/icon.png", "docs/logo.png", "images/logo.png", "images/icon.png",
	".github/logo.png", ".github/logo.svg", "resources/icon.png", "res/icon.png",
	"src-tauri/icons/icon.png", "public/favicon.png", "public/logo.png",
	"static/favicon.png", "static/logo.png", "web/logo.png",
	"favicon.ico", "assets/favicon.ico", "assets/icon.ico",
}

// ensureAppIcon gives an imported folder an icon: an existing icon.png/svg
// wins, else a suitably-named image from the repo is copied, else a lettered
// icon.svg is generated. Without any of these the dashboard falls back to an
// emoji.
func ensureAppIcon(dir, name string) error {
	for _, ic := range appIconNames {
		if fileExists(filepath.Join(dir, ic.name)) {
			return nil
		}
	}
	if fileExists(filepath.Join(dir, "icon.ico")) {
		return nil // the general icon lookup serves .ico too
	}
	if src := findRepoIcon(dir); src != "" {
		if data, err := os.ReadFile(src); err == nil {
			switch strings.ToLower(filepath.Ext(src)) {
			case ".svg":
				return os.WriteFile(filepath.Join(dir, "icon.svg"), data, 0o644)
			case ".ico":
				return os.WriteFile(filepath.Join(dir, "icon.ico"), data, 0o644)
			default:
				return os.WriteFile(filepath.Join(dir, "icon.png"), data, 0o644)
			}
		}
	}
	return generateIconSVG(dir, name)
}

// findRepoIcon returns the path of the first conventional icon file in the
// repository ("" when there is none).
func findRepoIcon(dir string) string {
	for _, rel := range repoIconCandidates {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if fileExists(p) {
			return p
		}
	}
	return ""
}

// generateIconSVG writes a simple lettered tile — SVG is text, so no image
// toolchain is needed, and the deck serves icon.svg natively. The color is
// derived from the app id, so different apps get different tiles.
func generateIconSVG(dir, name string) error {
	id := slugify(name)
	letter := "?"
	for _, r := range strings.ToUpper(strings.TrimSpace(name)) {
		if r != ' ' {
			letter = string(r)
			break
		}
	}
	letter = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(letter)
	palette := []string{
		"#4A6FA5", "#5B8C5A", "#B0684C", "#7B6CA8",
		"#3E8C84", "#A85B63", "#8C7A3E", "#4C7A9B",
	}
	sum := sha256.Sum256([]byte(id))
	color := palette[hex.EncodeToString(sum[:])[0]%byte(len(palette))]
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="256" height="256" viewBox="0 0 256 256">
<rect width="256" height="256" rx="48" fill="%s"/>
<text x="128" y="132" font-family="system-ui,-apple-system,'Segoe UI',sans-serif" font-size="136" font-weight="600" fill="#ffffff" text-anchor="middle" dominant-baseline="central">%s</text>
</svg>
`, color, letter)
	return os.WriteFile(filepath.Join(dir, "icon.svg"), []byte(svg), 0o644)
}

// skillPage is one relative link on a generated skill front page.
type skillPage struct{ label, href string }

// skillCard is one tile on that page: a figure and, when the repository
// ships both, its dark and light builds.
type skillCard struct {
	title string
	pages []skillPage
}

// skillManifestPath returns the agent-skill manifest at the repository root
// ("" when there is none). SKILL.md is the convention shared by Claude
// Code, Codex, OpenCode, Antigravity and MiniMax Code skills.
func skillManifestPath(dir string) string {
	for _, name := range []string{"SKILL.md", "skill.md"} {
		if fileExists(filepath.Join(dir, name)) {
			return filepath.Join(dir, name)
		}
	}
	return ""
}

// skillFrontmatter reads the small YAML header an agent skill carries
// between --- lines: the skill's name and description. Anything the parser
// does not understand is skipped — the repository name stays the fallback.
func skillFrontmatter(path string) (name, desc string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	if len(data) > 32*1024 {
		data = data[:32*1024]
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", ""
	}
	for _, line := range lines[1:] {
		line = strings.TrimRight(line, "\r")
		if t := strings.TrimSpace(line); t == "---" || t == "..." {
			break
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(key, " ") || strings.HasPrefix(key, "\t") {
			continue // a nested key, not ours
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		switch strings.TrimSpace(key) {
		case "name":
			if name == "" {
				name = value
			}
		case "description":
			if desc == "" {
				desc = value
			}
		}
	}
	return name, desc
}

// truncateRunes shortens s to max runes, cutting at the last space and
// adding an ellipsis when something was dropped.
func truncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[:max])
	if i := strings.LastIndexAny(cut, " \t"); i > max/2 {
		cut = cut[:i]
	}
	return strings.TrimSpace(cut) + "…"
}

// generateSkillIndex writes the front page a skill repository lacks: the
// name and description from SKILL.md, a tile per HTML page the repository
// ships (a skill's built examples; a "-light" build shares its dark twin's
// tile) and links to the docs. The page is self-contained inline HTML, so
// it works in every hosting mode.
func generateSkillIndex(dir, name, desc string) error {
	if name == "" {
		name = "Agent skill"
	}
	cards := skillCards(collectSkillPages(dir))
	docs := collectSkillDocs(dir)
	esc := html.EscapeString
	var b strings.Builder
	b.WriteString(fmt.Sprintf(skillIndexHead, esc(name), esc(name), esc(desc)))
	if len(cards) > 0 {
		b.WriteString("<h2>Pages</h2>" + "\n" + `<div class="grid">` + "\n")
		for _, c := range cards {
			b.WriteString(`<div class="card"><h3>` + esc(c.title) + `</h3>`)
			for _, p := range c.pages {
				b.WriteString(`<a href="` + skillHref(p.href) + `">` + esc(p.label) + `</a>`)
			}
			b.WriteString("</div>\n")
		}
		b.WriteString("</div>\n")
	}
	if len(docs) > 0 {
		b.WriteString("<h2>Docs</h2>\n" + `<ul class="docs">` + "\n")
		for _, d := range docs {
			b.WriteString(`<li><a href="` + skillHref(d.href) + `">` + esc(d.label) + `</a></li>` + "\n")
		}
		b.WriteString("</ul>\n")
	}
	b.WriteString(skillIndexFoot)
	return os.WriteFile(filepath.Join(dir, "index.html"), []byte(b.String()), 0o644)
}

// skillIndexHead is the fixed head and style of a generated skill front
// page: name in the title, name in the h1, description in the lead. Dark
// and quiet to sit beside the figures the skill builds.
const skillIndexHead = `<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><title>%s — agent skill</title>
<style>
:root{color-scheme:dark}
body{margin:0;background:#0b0b0b;color:#a3a3a3;font:15px/1.6 system-ui,-apple-system,'Segoe UI',sans-serif}
main{max-width:880px;margin:0 auto;padding:48px 24px 64px}
h1{color:#e6e6e6;font-size:26px;margin:0 0 10px}
.lead{margin:0 0 8px;max-width:66em}
h2{color:#e6e6e6;font-size:12px;letter-spacing:.14em;text-transform:uppercase;margin:36px 0 14px}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(230px,1fr));gap:12px}
.card{background:#131313;border:1px solid #242424;border-radius:10px;padding:13px 16px}
.card h3{margin:0 0 8px;color:#e6e6e6;font-size:14px;font-weight:600}
.card a{display:inline-block;margin:0 14px 0 0;color:#7ab0ff;text-decoration:none;font-size:13px}
.card a:hover{text-decoration:underline}
ul.docs{list-style:none;margin:0;padding:0;columns:2;column-gap:32px}
ul.docs li{margin:3px 0;break-inside:avoid}
ul.docs a{color:#7ab0ff;text-decoration:none;font-size:13px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace}
ul.docs a:hover{text-decoration:underline}
footer{margin-top:44px;color:#6e6e6e;font-size:12.5px;border-top:1px solid #1e1e1e;padding-top:16px}
code{background:#191919;border-radius:4px;padding:1px 5px}
</style></head><body><main><h1>%s</h1><p class="lead">%s</p>`

const skillIndexFoot = `<footer>This repository is an AI agent skill: <code>SKILL.md</code> is the instruction file a coding agent follows. The tiles above are the pages the repository ships — the skill's built examples.</footer></main></body></html>`

// collectSkillPages gathers every HTML page the repository ships (a
// skill's built examples), excluding the root front page itself, hidden
// folders and node_modules; the walk stops after 48 pages so a stray tree
// cannot slow the import.
func collectSkillPages(dir string) []skillPage {
	var pages []skillPage
	n := 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != dir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".html") {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return nil
		}
		if strings.EqualFold(rel, "index.html") {
			return nil // the front page this generator writes
		}
		pages = append(pages, skillPage{label: rel, href: rel})
		if n++; n >= 48 {
			return fs.SkipAll
		}
		return nil
	})
	sort.Slice(pages, func(i, j int) bool { return pages[i].href < pages[j].href })
	return pages
}

// skillCards turns the repository's HTML pages into front-page tiles: the
// "-light" build of a page shares its dark twin's tile, everything else
// gets its own.
func skillCards(pages []skillPage) []skillCard {
	all := map[string]bool{}
	for _, p := range pages {
		all[p.href] = true
	}
	lightOf := map[string]string{}
	for _, p := range pages {
		if strings.HasSuffix(p.href, "-light.html") {
			if dark := strings.TrimSuffix(p.href, "-light.html") + ".html"; all[dark] {
				lightOf[dark] = p.href
			}
		}
	}
	var cards []skillCard
	used := map[string]bool{}
	for _, p := range pages {
		if used[p.href] {
			continue
		}
		if strings.HasSuffix(p.href, "-light.html") {
			if dark := strings.TrimSuffix(p.href, "-light.html") + ".html"; all[dark] {
				continue // the dark twin's tile carries this build
			}
		}
		used[p.href] = true
		card := skillCard{title: skillCardTitle(p.href)}
		if light, ok := lightOf[p.href]; ok {
			card.pages = append(card.pages, skillPage{"dark", p.href}, skillPage{"light", light})
			used[light] = true
		} else {
			label := "open"
			if strings.HasSuffix(p.href, "-light.html") {
				label = "light"
			}
			card.pages = append(card.pages, skillPage{label, p.href})
		}
		cards = append(cards, card)
	}
	return cards
}

// skillCardTitle prettifies a page's file stem into a tile title
// ("dial-indicator" → "Dial Indicator").
func skillCardTitle(href string) string {
	base := href[strings.LastIndex(href, "/")+1:]
	base = strings.TrimSuffix(base, ".html")
	base = strings.TrimSuffix(base, "-light")
	if base == "" {
		base = "page"
	}
	return prettifyName(base)
}

// collectSkillDocs names the documentation a skill repository ships:
// SKILL.md and README at the root, then the .md guides inside a
// references/ or docs/ folder (capped at 20).
func collectSkillDocs(dir string) []skillPage {
	var docs []skillPage
	seen := map[string]bool{}
	add := func(rel string) {
		if !seen[rel] {
			seen[rel] = true
			docs = append(docs, skillPage{label: rel, href: rel})
		}
	}
	for _, name := range []string{"SKILL.md", "skill.md", "README.md", "readme.md"} {
		if fileExists(filepath.Join(dir, name)) {
			add(name)
		}
	}
	for _, sub := range []string{"references", "docs"} {
		entries, err := os.ReadDir(filepath.Join(dir, sub))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if len(docs) >= 20 {
				return docs
			}
			if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".md") {
				continue
			}
			add(sub + "/" + e.Name())
		}
	}
	return docs
}

// skillHref turns a repository-relative path into a relative URL.
func skillHref(rel string) string {
	segs := strings.Split(strings.ReplaceAll(rel, string(filepath.Separator), "/"), "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}

// prettifyName turns a file stem into a display title
// ("dial-indicator" → "Dial Indicator").
func prettifyName(s string) string {
	words := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' || r == ' ' })
	if len(words) == 0 {
		return s
	}
	for i, w := range words {
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}
