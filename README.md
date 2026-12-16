<div align="center">

<img src="appdeck-icon.png" width="128" alt="AppDeck" />

# AppDeck

**One dashboard for every local app.**<br>
Start, stop, open, import, and expose local apps to the OS from a single Go executable.

[![Release](https://img.shields.io/github/v/release/4ppd3ck/Appdeck?label=release&color=6f42c1)](https://github.com/4ppd3ck/Appdeck/releases)
[![Stars](https://img.shields.io/github/stars/4ppd3ck/Appdeck?style=flat&color=eab308)](https://github.com/4ppd3ck/Appdeck/stargazers)
[![Downloads](https://img.shields.io/github/downloads/4ppd3ck/Appdeck/total?label=downloads&color=0ea5e9)](https://github.com/4ppd3ck/Appdeck/releases)
[![License](https://img.shields.io/badge/license-MIT-22c55e)](LICENSE)
[![OS](https://img.shields.io/badge/OS-Windows%20%C2%B7%20macOS%20%C2%B7%20Linux%20%C2%B7%20FreeBSD-555555)](#supported-platforms)
[![Arch](https://img.shields.io/badge/arch-amd64%20%C2%B7%20arm64%20%C2%B7%20386%20%C2%B7%20arm%20%C2%B7%20riscv64-555555)](#supported-platforms)

[⬇️ **Download**](https://github.com/4ppd3ck/Appdeck/releases) · [🌐 **Website**](https://4ppd3ck.github.io/Appdeck/) · [▶ **Watch the demo**](https://github.com/4ppd3ck/Apps/blob/main/demo-reel.mp4) · [📦 **Shipped Apps**](APPS.md) · [📖 **Authoring**](AUTHORING.md) · [🛠️ **Guide**](GUIDE.md) · [🔒 **Security**](SECURITY.md) · [🚀 **Running it**](#running-it)

</div>

---

AppDeck is a Go, stdlib-only launcher. Every app under `Apps/` gets a card on
one dashboard: web apps open in a tab or window, desktop apps launch and track
their process, and everything stays on this machine unless you explicitly flip
an app to Wi-Fi sharing. In its release form it is a **single executable**
that carries every app inside it, opens its own application window, and quits
cleanly when that window closes.

![select mode](docs/screenshots/select-mode.png)
![batch uninstall](docs/screenshots/batch-modal.png)

> ▶ **[Watch the demo reel](https://github.com/4ppd3ck/Apps/blob/main/demo-reel.mp4)** ([raw MP4](https://raw.githubusercontent.com/4ppd3ck/Apps/main/demo-reel.mp4))

## What the launcher does

- **Cards, not config** — an app is any folder with an `app.json` manifest
  beside its entrypoint. Drop the folder into `Apps/` and it appears; Go and
  Rust apps build on first start, Python apps set up a venv, static pages are
  hosted in-process.
- **Import anything** — the 📥 button (or `POST /api/import`) takes archives
  (zip/tar.gz/rar/7z, nested archives unwrapped), macOS dmg's, portable
  binaries, AppImages, single HTML pages, folders, git repositories and URLs.
  Whatever arrives without an `app.json` gets one generated.
- **Expose to the OS (🔗)** — any installed app can be surfaced to the
  operating system itself: a `/Applications` symlink on macOS (Spotlight,
  Finder, Launchpad — a bare binary is wrapped into its own `.app` first),
  a Start-menu pin on Windows, a `.desktop` entry on Linux. The deck keeps
  owning the folder; the link follows updates and dies with uninstall.
- **Security at import** — every payload is scanned before it lands;
  findings pause the install for review, and macOS code signatures are
  verified (broken seals re-signed ad hoc, with a badge on the card).
- **Loopback by default** — apps bind `127.0.0.1` unless a card is dragged
  to the Wi-Fi section; DNS-rebinding hardening and per-app tokens are part
  of the app contract.
- **A deck you can move** — themes, backgrounds, icon packs, deck
  export/import, storage on another drive, per-app logs and data folders.

Full app contract and import matrix: **[AUTHORING.md](AUTHORING.md)** ·
per-language folder skeletons: **[GUIDE.md](GUIDE.md)**.

---

## Card actions

Every app card has a row of quick action buttons (showing the stopped state on top and the running state below):

| Button | Stopped | Running | Action |
| --- | --- | --- | --- |
| **Start / Stop** | 🚀 Blue rocket | ⏹️ Red square | Starts or stops the app process. |
| **Expose to OS** | 🔗 Gray link | 🔗✓ Green link | Creates or removes an OS shortcut (`/Applications` symlink on macOS, Start-menu pin on Windows, `.desktop` entry on Linux). |
| **Elevated privileges** | 🛡️ Gray shield | 🛡️ Amber shield | Toggles launching the app with elevated privileges (`sudo` / Administrator). |
| **Open / Show** | — *(or on-demand)* | ↗️ Purple open | Opens a web app in a tab/window, or brings a desktop app window to the front. |
| **Uninstall** | 🗑️ Red trash | 🗑️ Red trash | Uninstalls the app from the deck and removes any OS shortcut. |
| **More** | `···` | `···` | Opens the card menu: **App details**, **Logs**, **Restart**, **Open terminal** (CLI apps), **Share on Wi-Fi / Keep on this computer**, **Lifecycle policy**, **Storage location**, **Open data folder**, **Start on another port**, and **Update from origin**. |

---

## Shipped Apps

AppDeck ships with 8 local apps in **[APPS.md](APPS.md)** (full descriptions and screenshots):

| App | Purpose |
| --- | --- |
| 🛡️ **[wTower](APPS.md#-wtower)** | Live system monitor for camera/mic usage, outbound connections, and blocking |
| 🚔 **[wGrid](APPS.md#-wgrid)** | Loopback CIDR intel feed for known providers (Google, Cloudflare, Apple, GitHub) |
| 💧 **[wPurge](APPS.md#-wpurge)** | Disk buildup report, app uninstaller, and startup manager (moves to Trash) |
| 🔎 **[wLens](APPS.md#-wlens)** | GitHub release & installer search with real download counts and one-click import |
| 🚨 **[wHawk](APPS.md#-whawk)** | Local host-compromise watchdog (listeners, ARP/DNS, persistence, firewall) |
| 🔭 **[wGauge](APPS.md#-wgauge)** | Concurrent disk usage explorer (sunburst, treemap, bars) |
| 🔥 **[Token Report](APPS.md#-token-report)** | Local dashboard over AI agent session logs, token mix, and cost estimates |
| 🛰️ **[Wi-Fi Guard](APPS.md#-wi-fi-guard)** | Live view of which apps are shared on Wi-Fi vs. kept local-only |

---

## Supported platforms

| OS | Architectures |
| --- | --- |
| Windows | `amd64`, `arm64`, `386` |
| macOS | `arm64`, `amd64` |
| Linux | `amd64`, `arm64`, `arm`, `riscv64` |
| FreeBSD | `amd64` |

## Running it

```sh
./build.sh          # builds every app for the host platform + the launcher
./appdeck           # the dashboard opens its own window
```

Dev loop: `./build.sh --app <name>` rebuilds one app, then restart it from
the card. Cross-platform release zips: `./release.sh`. Releases are cut by
the maintainer only — whoever has release access runs the scripts locally;
there is no CI.
