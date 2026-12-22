// Prebuilt release assets: when a GitHub repository import could instead run
// a binary the project already publishes, it should — no clone, no toolchain,
// no build. This file finds and ranks a release's assets for the current
// OS/arch, and installs the best candidate through the same wrap path a
// portable .exe upload takes (writeWrapManifest), or — for archives without
// an app.json — by extracting and wrapping the runnable inside.
//
// Discovery is layered around the GitHub API's anonymous rate limit: the API
// first (precise, but ~60 req/hr per IP), then — when the quota is spent —
// the same redirect + expanded_assets scrape shields.io uses, which costs no
// quota. Both failing falls back to the ordinary clone import with a hint
// that names the releases page, so the manual path (download the asset, drop
// it into the import dialog) is always one click away.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// releaseAsset is one downloadable file of a GitHub release.
type releaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

// ghReleaseInfo is the slice of a release the importer cares about. Body
// is the release notes markdown (GitHub API "body") — empty on the
// quota-free HTML-scrape path, where the update dialog falls back to the
// release-page link.
type ghReleaseInfo struct {
	Tag    string
	Assets []releaseAsset
	Body   string
}

var (
	errGitHubRateLimited = errors.New("github api rate limit hit")
	errGitHubNotFound    = errors.New("no releases found")
)

// fetchBestGitHubRelease returns the release to source a prebuilt from, or
// (nil, nil) when the repository genuinely has none. Rate limits and network
// errors fall through to the quota-free HTML scrape before giving up.
func fetchBestGitHubRelease(owner, repo string) (*ghReleaseInfo, error) {
	info, err := fetchGitHubReleaseAPI(owner, repo)
	if err == nil {
		return info, nil
	}
	if errors.Is(err, errGitHubNotFound) {
		return nil, nil
	}
	if scraped, serr := fetchGitHubReleaseHTML(owner, repo); serr == nil && scraped != nil {
		return scraped, nil
	}
	return nil, err
}

// fetchBestRelease returns the release to source a prebuilt from for the
// source's forge: GitHub (fetchBestGitHubRelease, with its rate-limit
// fallbacks), GitLab, Codeberg (a Gitea instance) and Bitbucket. Hosts
// without a usable release API — and unrecognized hosts — return (nil, nil)
// so the import falls through to the clone path with its hint.
func fetchBestRelease(src gitSource) (*ghReleaseInfo, error) {
	switch src.host {
	case "github.com":
		return fetchBestGitHubRelease(src.owner, src.repo)
	case "gitlab.com":
		return fetchGitLabRelease(src.owner, src.repo)
	case "codeberg.org":
		return fetchGiteaRelease(src.host, src.owner, src.repo)
	case "bitbucket.org":
		return fetchBitbucketRelease(src.owner, src.repo)
	}
	return nil, nil
}

// fetchGitLabRelease reads a GitLab release list
// (/api/v4/projects/<owner>%2F<repo>/releases) into the shared shape: the
// uploaded binary links become assets (the auto-generated source archives
// are skipped — the ranking rejects archives without runnable binaries
// anyway, but naming only links keeps the pick predictable).
func fetchGitLabRelease(owner, repo string) (*ghReleaseInfo, error) {
	project := url.PathEscape(owner) + "%2F" + url.PathEscape(repo)
	req, err := http.NewRequest(http.MethodGet,
		"https://gitlab.com/api/v4/projects/"+project+"/releases?per_page=5", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AppDeck")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("gitlab api: HTTP %d", resp.StatusCode)
	}
	var releases []struct {
		TagName     string `json:"tag_name"`
		Description string `json:"description"`
		Assets      struct {
			Links []struct {
				Name string `json:"name"`
				URL  string `json:"direct_asset_url"`
			} `json:"links"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&releases); err != nil {
		return nil, err
	}
	if len(releases) == 0 {
		return nil, nil
	}
	r := releases[0]
	info := &ghReleaseInfo{Tag: r.TagName, Body: r.Description}
	for _, l := range r.Assets.Links {
		info.Assets = append(info.Assets, releaseAsset{Name: l.Name, URL: l.URL})
	}
	if len(usableAssets(info.Assets)) == 0 {
		return nil, nil // a release without uploaded binaries cannot install
	}
	return info, nil
}

// fetchGiteaRelease reads a Gitea release list (Codeberg and any other
// Gitea instance): /api/v1/repos/<owner>/<repo>/releases?limit=5, whose
// shape already matches the shared one closely.
func fetchGiteaRelease(host, owner, repo string) (*ghReleaseInfo, error) {
	req, err := http.NewRequest(http.MethodGet,
		"https://"+host+"/api/v1/repos/"+owner+"/"+repo+"/releases?limit=5", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AppDeck")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("gitea api: HTTP %d", resp.StatusCode)
	}
	var releases []struct {
		TagName string `json:"tag_name"`
		Body    string `json:"body"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&releases); err != nil {
		return nil, err
	}
	for _, r := range releases {
		info := &ghReleaseInfo{Tag: r.TagName, Body: r.Body}
		for _, a := range r.Assets {
			info.Assets = append(info.Assets, releaseAsset{Name: a.Name, URL: a.URL})
		}
		if len(usableAssets(info.Assets)) > 0 {
			return info, nil // the newest release that ships binaries
		}
	}
	return nil, nil
}

// fetchBitbucketRelease wraps the Bitbucket downloads endpoint
// (/2.0/repositories/<owner>/<repo>/downloads) into the shared shape.
// Bitbucket has no release objects — the downloads page is a flat file
// list — so everything becomes one pseudo-release: the ranking still
// picks the file matching this platform, which is the best the API offers.
func fetchBitbucketRelease(owner, repo string) (*ghReleaseInfo, error) {
	req, err := http.NewRequest(http.MethodGet,
		"https://api.bitbucket.org/2.0/repositories/"+owner+"/"+repo+"/downloads?pagelen=100", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AppDeck")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("bitbucket api: HTTP %d", resp.StatusCode)
	}
	var listing struct {
		Values []struct {
			Name string `json:"name"`
			Href string `json:"href"`
			Size int64  `json:"size"`
		} `json:"values"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&listing); err != nil {
		return nil, err
	}
	info := &ghReleaseInfo{}
	for _, f := range listing.Values {
		info.Assets = append(info.Assets, releaseAsset{Name: f.Name, URL: f.Href, Size: f.Size})
	}
	if len(usableAssets(info.Assets)) == 0 {
		return nil, nil
	}
	return info, nil
}

// fetchGitHubReleaseAPI reads the latest release, with a fallback to the
// listing (releases/latest 404s for repositories whose newest release is a
// prerelease).
func fetchGitHubReleaseAPI(owner, repo string) (*ghReleaseInfo, error) {
	info, err := ghAPIRelease(owner, repo, "/releases/latest")
	if errors.Is(err, errGitHubNotFound) {
		if listed, lerr := ghAPIRelease(owner, repo, "/releases?per_page=5"); lerr == nil {
			return listed, nil
		}
	}
	return info, err
}

func ghAPIRelease(owner, repo, apiPath string) (*ghReleaseInfo, error) {
	req, err := http.NewRequest(http.MethodGet,
		"https://api.github.com/repos/"+owner+"/"+repo+apiPath, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AppDeck")
	req.Header.Set("Accept", "application/vnd.github+json")
	// A token already trusted on this machine lifts the anonymous 60 req/hr
	// API cap to 5,000 req/hr — no setup beyond having logged in once with
	// the gh CLI (or set GITHUB_TOKEN). Absent a token every call stays
	// anonymous and the existing fallbacks apply.
	if t := githubToken(); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusNotFound:
		return nil, errGitHubNotFound
	case resp.StatusCode == http.StatusForbidden:
		// Anonymous quota: X-RateLimit-Remaining hits 0. A private repo also
		// 403s on some API surfaces — either way the HTML scrape or the clone
		// path is the next move, so both map onward distinctly.
		if remaining, perr := strconv.Atoi(resp.Header.Get("X-RateLimit-Remaining")); perr == nil && remaining == 0 {
			return nil, errGitHubRateLimited
		}
		return nil, errGitHubNotFound
	default:
		return nil, fmt.Errorf("github api: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return parseGitHubReleaseReply(body)
}

// usableAssets drops the asset entries GitHub fills in without a download
// URL or name — they cannot be installed.
func usableAssets(assets []releaseAsset) []releaseAsset {
	var out []releaseAsset
	for _, a := range assets {
		if strings.TrimSpace(a.URL) != "" && strings.TrimSpace(a.Name) != "" {
			out = append(out, a)
		}
	}
	return out
}

// parseGitHubReleaseReply decodes one GitHub release reply. Two shapes flow
// through here: a single release object (/releases/latest,
// /releases/tags/…) and the release listing (/releases?per_page=N) that
// fetchGitHubReleaseAPI's prerelease fallback reads — GitHub answers that
// one with an array, newest first. A list picks the first release that
// actually carries assets; a release with no downloadable files is as
// useless as no release at all.
func parseGitHubReleaseReply(body []byte) (*ghReleaseInfo, error) {
	trimmed := bytes.TrimLeft(body, " \t\r\n")
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var listed []struct {
			TagName string         `json:"tag_name"`
			Body    string         `json:"body"`
			Assets  []releaseAsset `json:"assets"`
		}
		if err := json.Unmarshal(trimmed, &listed); err != nil {
			return nil, fmt.Errorf("github api reply: %v", err)
		}
		for _, p := range listed {
			if assets := usableAssets(p.Assets); len(assets) > 0 {
				return &ghReleaseInfo{Tag: p.TagName, Assets: assets, Body: p.Body}, nil
			}
		}
		return nil, errGitHubNotFound
	}
	var payload struct {
		TagName string         `json:"tag_name"`
		Body    string         `json:"body"`
		Assets  []releaseAsset `json:"assets"`
	}
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return nil, fmt.Errorf("github api reply: %v", err)
	}
	assets := usableAssets(payload.Assets)
	if len(assets) == 0 {
		return nil, errGitHubNotFound
	}
	return &ghReleaseInfo{Tag: payload.TagName, Assets: assets, Body: payload.Body}, nil
}

// fetchGitHubReleaseHTML scrapes what the releases page itself loads: the
// /releases/latest redirect carries the tag, and the expanded_assets fragment
// lists the download links. Costs no API quota; any surprise (GitHub changes
// the markup, the redirect, …) just errors out and the caller moves on.
func fetchGitHubReleaseHTML(owner, repo string) (*ghReleaseInfo, error) {
	noRedirect := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := noRedirect.Get("https://github.com/" + owner + "/" + repo + "/releases/latest")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 300 || resp.StatusCode > 399 {
		return nil, fmt.Errorf("releases/latest: HTTP %d", resp.StatusCode)
	}
	loc, err := resp.Location()
	if err != nil || loc == nil {
		return nil, errors.New("releases/latest sent no location")
	}
	tag := path.Base(strings.TrimSuffix(loc.Path, "/"))
	if tag == "" || tag == "releases" {
		return nil, nil // repository has no releases at all
	}
	return fetchGitHubTagHTML(owner, repo, tag)
}

// fetchGitHubTagHTML scrapes one release's expanded_assets fragment — the
// quota-free path to a SPECIFIC tag's download links (the downgrade path:
// the API's /releases/tags/… answered first, this when the quota is spent).
func fetchGitHubTagHTML(owner, repo, tag string) (*ghReleaseInfo, error) {
	page, err := (&http.Client{Timeout: 30 * time.Second}).Get(
		"https://github.com/" + owner + "/" + repo + "/releases/expanded_assets/" + url.PathEscape(tag))
	if err != nil {
		return nil, err
	}
	defer page.Body.Close()
	if page.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("expanded_assets: HTTP %d", page.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(page.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return parseExpandedAssets(body, owner, repo, tag)
}

// fetchGitHubReleaseList returns the repository's recent releases, newest
// first — the tag dropdown a client picks a (possibly older) release from.
// The API carries each release's assets; the quota-free fallback scrapes the
// releases page for tag names only, and the caller resolves a chosen tag's
// assets on demand.
func fetchGitHubReleaseList(owner, repo string) ([]ghReleaseInfo, error) {
	req, err := http.NewRequest(http.MethodGet,
		"https://api.github.com/repos/"+owner+"/"+repo+"/releases?per_page=20", nil)
	if err == nil {
		req.Header.Set("User-Agent", "AppDeck")
		req.Header.Set("Accept", "application/vnd.github+json")
		if t := githubToken(); t != "" {
			req.Header.Set("Authorization", "Bearer "+t)
		}
		resp, rerr := (&http.Client{Timeout: 30 * time.Second}).Do(req)
		if rerr == nil {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
			resp.Body.Close()
			if readErr == nil && resp.StatusCode == http.StatusOK {
				var payload []struct {
					TagName string         `json:"tag_name"`
					Body    string         `json:"body"`
					Assets  []releaseAsset `json:"assets"`
				}
				if json.Unmarshal(body, &payload) == nil {
					out := make([]ghReleaseInfo, 0, len(payload))
					for _, p := range payload {
						if strings.TrimSpace(p.TagName) == "" {
							continue
						}
						// The body rides along: the list is where the update
						// check reads its release, and "What's new" needs it.
						out = append(out, ghReleaseInfo{Tag: p.TagName, Assets: usableAssets(p.Assets), Body: p.Body})
					}
					if len(out) > 0 {
						return out, nil
					}
					return nil, errGitHubNotFound
				}
			}
		}
	}
	// Quota or API trouble: scrape the releases page for tag names.
	return scrapeGitHubReleaseTags(owner, repo)
}

// releaseTagHrefRe matches the per-release anchors on the releases page.
var releaseTagHrefRe = regexp.MustCompile(`href="/[^"/]+/[^"/]+/releases/tag/([^"#?]+)"`)

// scrapeGitHubReleaseTags reads the releases page (newest first) for tags.
func scrapeGitHubReleaseTags(owner, repo string) ([]ghReleaseInfo, error) {
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Get(
		"https://github.com/" + owner + "/" + repo + "/releases")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("releases page: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []ghReleaseInfo
	for _, m := range releaseTagHrefRe.FindAllSubmatch(body, -1) {
		tag, err := url.PathUnescape(string(m[1]))
		if err != nil || tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, ghReleaseInfo{Tag: tag})
	}
	if len(out) == 0 {
		return nil, errGitHubNotFound
	}
	return out, nil
}

// fetchGitHubTag resolves ONE release by tag: the API first, the
// expanded_assets scrape when the quota is spent. Empty tag = latest.
func fetchGitHubTag(owner, repo, tag string) (*ghReleaseInfo, error) {
	if strings.TrimSpace(tag) == "" {
		return fetchBestGitHubRelease(owner, repo)
	}
	rel, err := ghAPIRelease(owner, repo, "/releases/tags/"+url.PathEscape(strings.TrimSpace(tag)))
	if err == nil {
		return rel, nil
	}
	if errors.Is(err, errGitHubNotFound) {
		return nil, fmt.Errorf("no release tagged %q", tag)
	}
	if scraped, serr := fetchGitHubTagHTML(owner, repo, strings.TrimSpace(tag)); serr == nil && scraped != nil {
		return scraped, nil
	}
	return nil, err
}

// githubToken discovers a GitHub token already trusted on this machine, so
// authenticated API calls lift the anonymous 60 req/hr rate limit without the
// user configuring anything: environment first, then the gh CLI's stored
// login (its keychain entry via `gh auth token`, then its hosts.yml), then
// git's credential store for github.com. "" when nothing is available —
// every caller must work anonymously. Not cached: checks are rare and this
// stays honest about what is on the machine right now.
func githubToken() string {
	for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if t := strings.TrimSpace(os.Getenv(k)); t != "" {
			return t
		}
	}
	if out, err := runWithTimeout(exec.Command("gh", "auth", "token"), 5*time.Second); err == nil {
		if t := strings.TrimSpace(out); t != "" && !strings.ContainsAny(t, " \n\r") {
			return t
		}
	}
	if home, herr := os.UserHomeDir(); herr == nil {
		if data, err := os.ReadFile(filepath.Join(home, ".config", "gh", "hosts.yml")); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				kv := strings.TrimSpace(line)
				if strings.HasPrefix(kv, "oauth_token:") {
					if t := strings.TrimSpace(strings.TrimPrefix(kv, "oauth_token:")); t != "" {
						return t
					}
				}
			}
		}
	}
	// git's credential store (osxkeychain on macOS, manager on Windows) —
	// whatever the user pushes to github.com with. Prompts are disabled: a
	// missing credential must return fast, not hang on an askpass helper.
	if out, err := gitCredentialGithub(); err == nil {
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "password=") {
				if t := strings.TrimSpace(strings.TrimPrefix(line, "password=")); t != "" {
					return t
				}
			}
		}
	}
	return ""
}

// gitCredentialGithub asks the configured credential helper for a github.com
// credential. Never prompts: terminal prompts are off and the askpass helper
// is neutered, so only an already-stored credential comes back.
func gitCredentialGithub() (string, error) {
	cmd := exec.Command("git", "credential", "fill")
	hideWindow(cmd)
	cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\n\n")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/usr/bin/true")
	return runWithTimeout(cmd, 5*time.Second)
}

// assetHrefRe matches the download anchors inside an expanded_assets
// fragment (plain hrefs, no query strings on GitHub release downloads).
var assetHrefRe = regexp.MustCompile(`href="(/[^"/]+/[^"/]+/releases/download/[^"]+)"`)

// parseExpandedAssets pulls the download links out of the fragment's HTML.
// The shape is stable (plain anchors), so a targeted regexp beats an HTML
// dependency; misses simply produce no assets.
func parseExpandedAssets(body []byte, owner, repo, tag string) (*ghReleaseInfo, error) {
	info := &ghReleaseInfo{Tag: tag}
	prefix := "/" + owner + "/" + repo + "/releases/download/"
	seen := map[string]bool{}
	for _, m := range assetHrefRe.FindAllSubmatch(body, -1) {
		href := string(m[1])
		if !strings.HasPrefix(href, prefix) {
			continue
		}
		name, err := url.PathUnescape(path.Base(href))
		if err != nil || name == "" || seen[name] {
			continue
		}
		seen[name] = true
		info.Assets = append(info.Assets, releaseAsset{
			Name: name,
			URL:  "https://github.com" + href,
		})
	}
	if len(info.Assets) == 0 {
		return nil, errors.New("expanded_assets: no download links")
	}
	return info, nil
}

// ---- ranking ----------------------------------------------------------------

// releaseRejectExts are file types a card can never run: installers that need
// an OS wizard (msi/dmg/pkg), OS packages (deb/rpm/snap), and the metadata
// projects attach to releases (checksums, signatures, SBOMs, release notes).
var releaseRejectExts = map[string]bool{
	".txt": true, ".md": true, ".json": true, ".sig": true, ".asc": true,
	".pem": true, ".pub": true, ".sha256": true, ".sha512": true, ".md5": true,
	".sbom": true, ".torrent": true, ".yml": true, ".yaml": true, ".xml": true,
	".html": true, ".htm": true, ".pdf": true,
	".msi": true, ".pkg": true, ".deb": true, ".rpm": true,
	".snap": true, ".flatpak": true, ".appinstaller": true, ".iso": true,
	// .dmg is NOT rejected: installReleaseAsset mounts it with hdiutil and
	// lifts the .app's program (darwin only — other OSes never rank it).
	".zsync": true, ".b3": true, ".rsp": true,
}

// releaseRejectTokens reject by word: source tarballs, installers, debug
// symbol packages, headers/devel bundles. Token match is on separators
// (_, -, ., space), so "dev" never hits "devdrive".
var releaseRejectTokens = map[string]bool{
	"source": true, "sources": true, "src": true,
	"installer": true, "installers": true, "setup": true,
	"update": true, "updater": true, "upgrade": true,
	"devel": true, "dev": true, "debug": true, "symbols": true,
	"headers": true, "header": true,
	"doc": true, "docs": true, "manual": true, "man": true,
	"license": true, "licenses": true, "checksums": true, "checksum": true,
}

// rankReleaseAssets orders a release's downloadable files by how well they
// fit this launcher: strict OS+arch matches first, arch-neutral OS matches
// next, and genuinely ambiguous files (no OS hint in the name — like
// ImageMagick's "portable-Q16-x64.7z") last, because their real platform only
// shows in the contents and gets verified at install time. Rejected outright:
// wrong-OS/wrong-arch files, installers, and metadata.
func rankReleaseAssets(assets []releaseAsset, goos, goarch string) []releaseAsset {
	type scored struct {
		asset releaseAsset
		rank  int
		boost int
	}
	var kept []scored
	for _, a := range assets {
		name := strings.ToLower(filepath.Base(strings.ReplaceAll(a.Name, "\\", "/")))
		if ext := filepath.Ext(name); ext != "" && releaseRejectExts[ext] {
			continue
		}
		if tokens := releaseNameTokens(name); anyReleaseToken(tokens, releaseRejectTokens) {
			continue
		}
		osKind := assetOSKind(name)
		if osKind != "" && osKind != goos {
			continue
		}
		arch := assetArchKind(name)
		if arch != "" && arch != goarch {
			continue
		}
		sc := scored{asset: a}
		switch {
		case osKind == "":
			sc.rank = 3 // ambiguous: verify from the bytes at install time
		case arch == "":
			sc.rank = 2 // right OS, no arch statement
		default:
			sc.rank = 0
		}
		for _, t := range releaseNameTokens(name) {
			if t == "portable" || t == "standalone" || t == "static" {
				sc.boost = 2
				break
			}
		}
		if sc.boost == 0 && (isArchiveName(name) || isBareBinaryName(name, goos)) {
			sc.boost = 1
		}
		kept = append(kept, sc)
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if kept[i].rank != kept[j].rank {
			return kept[i].rank < kept[j].rank
		}
		if kept[i].boost != kept[j].boost {
			return kept[i].boost > kept[j].boost
		}
		return kept[i].asset.Name < kept[j].asset.Name
	})
	out := make([]releaseAsset, 0, len(kept))
	for _, k := range kept {
		out = append(out, k.asset)
	}
	return out
}

func releaseNameTokens(name string) []string {
	return strings.FieldsFunc(name, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
}

func anyReleaseToken(tokens []string, banned map[string]bool) bool {
	for _, t := range tokens {
		if banned[t] {
			return true
		}
	}
	return false
}

// assetOSKind names the platform a filename declares: by extension first
// (bytes cannot lie about .exe), then by OS word tokens.
func assetOSKind(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".exe", ".msi":
		return "windows"
	case ".appimage":
		return "linux"
	case ".dmg", ".pkg":
		return "darwin"
	}
	tokens := releaseNameTokens(name)
	for _, t := range tokens {
		switch t {
		case "win", "windows", "win32", "win64", "mingw", "mingw64", "cygwin", "msvc":
			return "windows"
		case "mac", "macos", "macosx", "osx", "darwin", "apple":
			return "darwin"
		case "linux", "ubuntu", "debian", "fedora", "arch", "centos", "opensuse", "appimage", "manylinux":
			return "linux"
		}
	}
	return ""
}

// assetArchKind names the CPU a filename declares. Compound forms are checked
// as substrings before their prefixes ("x86_64" before "x86"); an absent
// statement is "" — neutral, never a mismatch.
func assetArchKind(name string) string {
	for _, s := range []string{"x86_64", "x86-64", "amd64", "x64", "win64"} {
		if strings.Contains(name, s) {
			return "amd64"
		}
	}
	for _, s := range []string{"arm64", "aarch64", "silicon"} {
		if strings.Contains(name, s) {
			return "arm64"
		}
	}
	for _, s := range []string{"i386", "i686", "win32", "x86"} {
		if strings.Contains(name, s) {
			return "386"
		}
	}
	return ""
}

func isArchiveName(name string) bool {
	for _, ext := range []string{".zip", ".7z", ".tar", ".gz", ".bz2", ".xz", ".zst", ".rar"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

// isBareBinaryName covers the run-directly files each OS ships as assets:
// .exe on Windows, .AppImage on Linux; macOS release binaries are typically
// extensionless and land here unnamed (their bytes get sniffed instead).
func isBareBinaryName(name, goos string) bool {
	switch goos {
	case "windows":
		return strings.HasSuffix(name, ".exe")
	case "linux":
		return strings.HasSuffix(name, ".appimage")
	}
	return false
}

// ---- binary sniffing --------------------------------------------------------

func isELFBody(body []byte) bool {
	return len(body) >= 4 && body[0] == 0x7f && body[1] == 'E' && body[2] == 'L' && body[3] == 'F'
}

// isAppImageBody: an AppImage is an ELF whose bytes 8–10 carry "AI" + format
// version (0x01–0x03).
func isAppImageBody(body []byte) bool {
	return isELFBody(body) && len(body) >= 11 && body[8] == 'A' && body[9] == 'I' &&
		body[10] >= 0x01 && body[10] <= 0x03
}

func isMachOBody(body []byte) bool {
	if len(body) < 4 {
		return false
	}
	magic := []byte{body[0], body[1], body[2], body[3]}
	for _, m := range [][]byte{
		{0xfe, 0xed, 0xfa, 0xce}, {0xfe, 0xed, 0xfa, 0xcf}, // MH_MAGIC(64)
		{0xce, 0xfa, 0xed, 0xfe}, {0xcf, 0xfa, 0xed, 0xfe}, // byte-swapped
		{0xca, 0xfe, 0xba, 0xbe}, {0xbe, 0xba, 0xfe, 0xca}, // fat binaries
	} {
		if bytes.Equal(magic, m) {
			return true
		}
	}
	return false
}

// isMachOFile is isMachOBody for a file on disk (reads the 4 magic bytes;
// missing/unreadable file → false).
func isMachOFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	magic := make([]byte, 4)
	if _, err := io.ReadFull(f, magic); err != nil {
		return false
	}
	return isMachOBody(magic)
}

// isHostBinary reports whether the bytes are a program this OS can exec:
// PE on Windows, Mach-O on macOS, ELF (AppImages included) on Linux.
func isHostBinary(body []byte) bool {
	switch runtime.GOOS {
	case "windows":
		return len(body) >= 2 && body[0] == 'M' && body[1] == 'Z'
	case "darwin":
		return isMachOBody(body)
	case "linux":
		return isELFBody(body)
	}
	return false
}

// ---- install ----------------------------------------------------------------

// importReleaseAssets tries the ranked candidates (top three — a misranked
// name falls through to the next) and installs the first that verifies.
// Returns whether an install happened, plus a human reason when it did not.
func (s *Server) importReleaseAssets(w http.ResponseWriter, rel *ghReleaseInfo, repo, appname string, qs map[string]string, job *jobLog) (bool, string) {
	candidates := rankReleaseAssets(rel.Assets, runtime.GOOS, runtime.GOARCH)
	if len(candidates) == 0 {
		return false, fmt.Sprintf("release %s has no prebuilt asset for %s/%s",
			rel.Tag, runtime.GOOS, runtime.GOARCH)
	}
	job.logf("release %s — best asset for %s/%s: %s", rel.Tag, runtime.GOOS, runtime.GOARCH, candidates[0].Name)
	var lastErr error
	for i, asset := range candidates {
		if i >= 3 {
			break
		}
		job.logf("downloading %s…", asset.Name)
		body, _, err := fetchForImportCtx(job.Context(), asset.URL, job)
		if err != nil {
			lastErr = fmt.Errorf("%s: %v", asset.Name, err)
			job.logf("download failed: %v", err)
			if job.Canceled() {
				break // the Cancel button or the no-progress watchdog — stop trying candidates
			}
			continue
		}
		job.logf("verifying checksum of %s…", asset.Name)
		if err := verifyReleaseChecksum(rel, asset, body, job); err != nil {
			lastErr = fmt.Errorf("%s: %v", asset.Name, err)
			job.logf("checksum failed: %v", err)
			continue
		}
		app, err := s.installReleaseAsset(asset, body, appname, qs, job)
		if err != nil {
			lastErr = fmt.Errorf("%s: %v", asset.Name, err)
			job.logf("install failed: %v", err)
			continue
		}
		if app.Dir != "" {
			writeReleaseProvenance(app.Dir, repo, rel, asset, body)
		}
		note := fmt.Sprintf("installed prebuilt %s from release %s — it appears on the dashboard now",
			asset.Name, rel.Tag)
		if releaseHasChecksum(rel, asset) {
			note += " (sha256 verified)"
		}
		s.importDoneNote(w, app, note, job)
		return true, ""
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no usable prebuilt asset for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	return false, fmt.Sprintf("prebuilt install failed (%s)", lastErr)
}

// releaseHasChecksum reports whether the release carries a .sha256 sidecar
// for the asset (many projects publish one next to each download).
func releaseHasChecksum(rel *ghReleaseInfo, asset releaseAsset) bool {
	_, ok := releaseChecksumAsset(rel, asset)
	return ok
}

func releaseChecksumAsset(rel *ghReleaseInfo, asset releaseAsset) (releaseAsset, bool) {
	want := strings.ToLower(asset.Name) + ".sha256"
	for _, a := range rel.Assets {
		if strings.ToLower(a.Name) == want {
			return a, true
		}
	}
	// The deck's own releases (release.sh) publish one sha256sum-format
	// bundle instead of per-asset sidecars; it verifies the same way once
	// the matching line is picked out.
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, "SHA256SUMS") {
			return a, true
		}
	}
	return releaseAsset{}, false
}

// verifyReleaseChecksum checks the downloaded bytes against the release's
// .sha256 sidecar when one exists — no sidecar, no check (the provenance
// record still carries the hash we observed).
func verifyReleaseChecksum(rel *ghReleaseInfo, asset releaseAsset, body []byte, job *jobLog) error {
	sidecar, ok := releaseChecksumAsset(rel, asset)
	if !ok {
		return nil
	}
	data, _, err := fetchForImportCtx(job.Context(), sidecar.URL, job)
	if err != nil {
		return fmt.Errorf("fetching %s: %v", sidecar.Name, err)
	}
	want := ""
	if strings.EqualFold(sidecar.Name, "SHA256SUMS") {
		// sha256sum bundle: "<hex>  <name>" lines; find ours. A bundle
		// without an entry for this asset is not an error — the release
		// simply doesn't cover it.
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(strings.TrimSpace(line))
			if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == asset.Name {
				want = fields[0]
				break
			}
		}
		if want == "" {
			return nil
		}
	} else {
		fields := strings.Fields(string(data))
		if len(fields) > 0 {
			want = fields[0]
		}
	}
	if len(want) != 64 {
		return fmt.Errorf("%s is not a sha256 sum file", sidecar.Name)
	}
	sum := sha256.Sum256(body)
	if !strings.EqualFold(want, hex.EncodeToString(sum[:])) {
		return fmt.Errorf("sha256 mismatch against %s — the download is not what the release published", sidecar.Name)
	}
	return nil
}

// releaseProvenance is the audit record written into an installed app's
// folder: where these bytes came from, when, and their observed hash —
// "arbitrary binary from the internet" becomes an answerable supply chain.
type releaseProvenance struct {
	Source     string `json:"source"`
	Repo       string `json:"repo"`
	Tag        string `json:"tag"`
	Asset      string `json:"asset"`
	URL        string `json:"url"`
	SHA256     string `json:"sha256"`
	Size       int64  `json:"size"`
	Verified   bool   `json:"checksumVerified"`
	ImportedAt string `json:"importedAt"`
}

func writeReleaseProvenance(dir, repo string, rel *ghReleaseInfo, asset releaseAsset, body []byte) {
	sum := sha256.Sum256(body)
	p := releaseProvenance{
		Source:     "github-release",
		Repo:       repo,
		Tag:        rel.Tag,
		Asset:      asset.Name,
		URL:        asset.URL,
		SHA256:     hex.EncodeToString(sum[:]),
		Size:       int64(len(body)),
		Verified:   releaseHasChecksum(rel, asset),
		ImportedAt: time.Now().UTC().Format(time.RFC3339),
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, "provenance.json"), data, 0o644)
}

// sniffReleaseArchiveKind decides whether an extracted release archive is a
// self-hosted web app rather than a CLI/GUI program: either the runnable
// carries its compiler's web-server markers (sniffBinaryKind — Go's net/http
// and the Rust frameworks), or the archive bundles the built frontend beside
// the server (a web/, public/, static/ or dist/ folder holding an index.html
// — Dart AOT self-host servers ship this shape and embed no markers at all).
// Returns the signal's human-readable reason, or "" to keep the desktop
// default. Best effort by design: a false "web" merely gives the card a port
// it never uses, and an explicit kind from the dialog always wins.
func sniffReleaseArchiveKind(dest, bin string) string {
	if f, err := os.Open(filepath.Join(dest, filepath.FromSlash(bin))); err == nil {
		body, err := io.ReadAll(io.LimitReader(f, 2<<20)) // same cap sniffBinaryKind scans
		f.Close()
		if err == nil && sniffBinaryKind(body) == "web" {
			return "the binary carries web-server markers"
		}
	}
	dir := filepath.Dir(filepath.Join(dest, filepath.FromSlash(bin)))
	for _, name := range []string{"web", "public", "static", "dist"} {
		if _, err := os.Stat(filepath.Join(dir, name, "index.html")); err == nil {
			return fmt.Sprintf("%s/index.html ships beside the server", name)
		}
	}
	return ""
}

// installReleaseAsset lands one asset in the deck: a bare binary is verified
// against this OS and wrapped as-is; an archive (release archives carry no
// app.json) is extracted and its runnable for this OS becomes the app. The
// staging/swap semantics of importDest apply — an existing install is only
// replaced after the new one fully validates.
func (s *Server) installReleaseAsset(asset releaseAsset, body []byte, appname string, qs map[string]string, job *jobLog) (*App, error) {
	name := filepath.Base(strings.ReplaceAll(asset.Name, "\\", "/"))
	// The import dialog's kind=auto is a portable-exe notion; release
	// binaries are CLI/GUI programs, so they wrap as desktop cards — unless
	// an extracted archive proves a self-hosted web app (below).
	kindAsked := qs["kind"]
	if kindAsked == "auto" {
		qs["kind"] = "desktop"
	}
	if looksLikeDmg(name, body) {
		if runtime.GOOS != "darwin" {
			return nil, fmt.Errorf("%s is a macOS disk image — grab the build for %s", name, runtime.GOOS)
		}
		app, dest, finalize, err := s.dmgStage(body, qs, job)
		if err != nil {
			return nil, err
		}
		return app, s.finishReleaseImport(dest, app, finalize, job)
	}
	dest, finalize, err := s.stageImportDest(appname)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*App, error) {
		os.RemoveAll(dest)
		return nil, err
	}

	if detectArchiveFormat(body) != "" {
		opener, err := archiveOpener(body)
		if err != nil {
			return fail(err)
		}
		entries, _, err := scanArchive(opener)
		if err != nil {
			return fail(err)
		}
		if err := extractArchiveTree(opener, releaseRootPrefix(entries), dest, entries); err != nil {
			return fail(err)
		}
		bin, err := findRunnableBinary(dest)
		if err != nil {
			return fail(err)
		}
		if runtime.GOOS == "windows" {
			extractExeIconPNG(filepath.Join(dest, filepath.FromSlash(bin)), filepath.Join(dest, "icon.png"))
		}
		// The archive extracted whole — a .app bundle inside keeps its seal;
		// only a bare Mach-O ever needs the re-sign fallback.
		sig := ""
		if isMachOFile(filepath.Join(dest, filepath.FromSlash(bin))) {
			sig = importSignatureState(filepath.Join(dest, filepath.FromSlash(bin)), strings.Contains(bin, ".app/"), job)
		}
		// kind was defaulted to desktop above; an auto (or omitted) kind
		// defers to the extracted tree's own web-app signals.
		if kindAsked == "auto" || kindAsked == "" {
			if why := sniffReleaseArchiveKind(dest, bin); why != "" {
				job.logf("%s: %s — wrapping as a web card", name, why)
				qs["kind"] = "web"
			}
		}
		// A .app bundle pick ships its icon: the largest .icns in the
		// bundle's Resources becomes the dashboard's icon.png (the same
		// treatment the upload path gives imported bundles).
		if i := strings.Index(strings.ToLower(bin), ".app/"); i >= 0 {
			if png := appBundleIcon(filepath.Join(dest, filepath.FromSlash(bin[:i+len(".app")]))); len(png) > 0 {
				_ = os.WriteFile(filepath.Join(dest, "icon.png"), png, 0o644)
			}
		}
		app, err := writeWrapManifest(dest, bin, appname, qs, job, sig)
		if err != nil {
			return fail(err)
		}
		return app, s.finishReleaseImport(dest, app, finalize, job)
	}

	if kind := installerKind(name, body); kind != "" {
		return fail(fmt.Errorf("looks like an installer (%s) — skipped", kind))
	}
	if !isHostBinary(body) {
		return fail(fmt.Errorf("not a %s/%s binary or an archive", runtime.GOOS, runtime.GOARCH))
	}
	if err := os.WriteFile(filepath.Join(dest, name), body, 0o755); err != nil {
		return fail(err)
	}
	if runtime.GOOS == "windows" {
		extractExeIconPNG(filepath.Join(dest, name), filepath.Join(dest, "icon.png"))
	} else if isAppImageBody(body) {
		extractAppImageIcon(body, filepath.Join(dest, name), dest)
	}
	sig := ""
	if isMachOBody(body) {
		sig = importSignatureState(filepath.Join(dest, name), false, job)
	}
	app, err := writeWrapManifest(dest, name, appname, qs, job, sig)
	if err != nil {
		return fail(err)
	}
	return app, s.finishReleaseImport(dest, app, finalize, job)
}

func (s *Server) finishReleaseImport(dest string, app *App, finalize func() error, job *jobLog) error {
	if err := markEmbeddedOverride(dest, app.ID); err != nil {
		os.RemoveAll(dest)
		job.logf("cleanup: removed the partial install at %s", dest)
		return err
	}
	if finalize == nil {
		job.logf("install landed in %s", dest)
		return nil
	}
	job.logf("swapping the staged install into place…")
	if err := finalize(); err != nil {
		os.RemoveAll(dest)
		job.logf("cleanup: removed the staging folder at %s (the previous install is untouched)", dest)
		return err
	}
	job.logf("staged install swapped in; set-aside copy removed")
	return nil
}

// releaseRootPrefix returns the archive prefix extractArchiveTree strips
// before extraction: the single wrapping folder, when there is one — unless
// that folder IS a .app bundle. A bundle's folder name is its identity (the
// code seal, Launch Services, permission-bundle attribution all hang on it),
// so stripping it lands a naked Contents/ tree that runs but is no longer a
// bundle — Convrt's release zip ships exactly that shape. Wrapper folders
// like "Convrt-macOS/" keep stripping as before.
func releaseRootPrefix(entries []archiveHeader) string {
	root, ok := singleRootFolderNames(headerNames(entries))
	if !ok || strings.EqualFold(filepath.Ext(root), ".app") {
		return ""
	}
	return root
}

// findRunnableBinary picks the executable an extracted release archive should
// wrap, for the running OS: .app bundle programs outrank every other Mach-O
// (bundles ship helpers and dylibs that can dwarf the program — the rule the
// tar path applies), then shallow paths beat deep ones and the largest
// candidate wins.
func findRunnableBinary(dir string) (string, error) {
	type candidate struct {
		rel     string
		size    int64
		depth   int
		bundled bool
	}
	var best *candidate
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		lower := strings.ToLower(rel)
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		bundled := false
		var runnable bool
		switch runtime.GOOS {
		case "windows":
			runnable = strings.HasSuffix(lower, ".exe") && !strings.HasSuffix(lower, "uninstall.exe")
		case "darwin":
			// A .app bundle's real program lives in Contents/MacOS; wrapping
			// the inner binary keeps the card launchable.
			bundled = strings.Contains(lower, ".app/contents/macos/")
			runnable = bundled || fileHasMagic(p, isMachOBody)
		case "linux":
			runnable = fileHasMagic(p, isELFBody)
		}
		if !runnable || info.Size() < 4096 {
			return nil
		}
		c := candidate{rel: rel, size: info.Size(), depth: strings.Count(rel, "/"), bundled: bundled}
		switch {
		case best == nil:
			best = &c
		case c.bundled && !best.bundled:
			best = &c
		case c.bundled == best.bundled &&
			(c.depth < best.depth || (c.depth == best.depth && c.size > best.size)):
			best = &c
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if best == nil {
		return "", fmt.Errorf("the archive holds no runnable %s program", runtime.GOOS)
	}
	return best.rel, nil
}

func fileHasMagic(path string, match func([]byte) bool) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 16)
	n, _ := io.ReadFull(f, head)
	return match(head[:n])
}
