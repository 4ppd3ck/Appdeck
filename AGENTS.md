# AppDeck launcher — working rules

The launcher source (Go): `cmd/appdeck/` (server, dashboard, import/update machinery),
`tools/genembedded` (release packing), `tools/webapp` (Go-app template). App-authoring
contracts live in AUTHORING.md + GUIDE.md — read before touching app manifests or
packaging. Not a git repository: never run git commands here.

## Lean mode (how to work here)

- Plan edits before touching files; batch related changes into as few Edit/Write calls
  as possible — prefer one large write over many small edits.
- Never re-read a file already in context. Grep with line numbers or a targeted
  `sed -n` for one span instead of full reads.
- No confirmation greps or "verify" commands after an edit the tool already reported
  successful.
- Build and test once per milestone, not after each change. One gate:
  `gofmt -l cmd/appdeck tools/genembedded && go vet ./... && go build ./... && go test ./...`
  plus `go test -tags embed -count=1 ./cmd/appdeck/` when embed-mode code changed.
- Report only what changed and what remains — no restating file contents, plans, or
  prior findings. Keep replies short; detail only on request.
- Don't edit docs (`*.md`) unless asked.
- If an approach needs rework more than once, stop and pick the simplest alternative
  instead of patching again.
- Tests that hit the network (git clone, GitHub) can flake; re-run once with
  `-count=1` before investigating.

## Facts that save time

- Two build modes: folder (dev) and single-file (`-tags embed`, payload staged by
  `release.sh` via `tools/genembedded`). Both test suites must pass.
- Installed apps live in `../Apps/<Folder>` (dev) and `<data>/Apps/<id>` (installed);
  the launcher data dir on macOS is `~/Library/Application Support/AppDeck` (logs/,
  imports.log, per-app logs).
- The import dock's job log (`joblog.go`) is in-memory plus persisted to
  `logs/imports.log`; every jobLog method is nil-receiver-safe — tests pass `nil` jobs.
- macOS quirks: no `timeout` command; `echo ===` trips zsh's `=word` expansion (quote
  it); `hdiutil`/`codesign` exist only on darwin (guard with `runtime.GOOS`).
- Imports never execute downloaded code by default: a portable binary is wrapped
  in place, an archive is extracted, a git repo is cloned — none of it runs. The
  one exception is the explicit Windows silent-install flow (`&silent=1`, the
  import dialog's installer checkbox), which runs the installer the user chose,
  after the security scan. The other exec'd tools are git, hdiutil, codesign and
  bsdtar/7z/unrar (rar).
