# Shipped Apps

Apps included in the [4ppd3ck/Apps](https://github.com/4ppd3ck/Apps) deck and all-in-one AppDeck builds.

---

### 🛡️ wTower

**See what your computer is really doing — and cut off anything you don't like.**

A live dashboard for your Mac, Windows PC or Linux box that answers three
questions in real time: *who is using my camera and mic?*, *which apps are
talking to the internet (and where)?*, and *how do I block them?* — all on one
page, all stored on your machine, nothing sent anywhere.

![dashboard](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wTower/docs/screenshots/dashboard.png)
![network + files](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wTower/docs/screenshots/files.png)
![privacy](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wTower/docs/screenshots/privacy.png)
![blocked](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wTower/docs/screenshots/blocked.png)
![battery](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wTower/docs/screenshots/battery.png)

### 🚔 wGrid

**The known-IP intel feed: the published network ranges of well-known
providers — Google, Cloudflare, Apple, GitHub — for wHawk's checks and
wTower's country blocks.**

One small loopback server: it fetches each provider's official IP list,
publishes them as CIDR tables over `/api/networks`, and lets you look up any
IP against the feed. wHawk labels or calms alerts on known endpoints, and
wTower's Blocked panel can block a whole provider from the same tables.

![intel](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wGrid/docs/screenshots/intel.png)
![apps](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wGrid/docs/screenshots/apps.png)

### 💧 wPurge

**The kettle-cleaner for your computer: buildup report, app uninstaller and
startup manager — and nothing is ever touched without your confirmation.**

Caches, logs, crash reports, leftover app traces, things that sneak into login
items… wPurge finds the scale, shows you exactly what it is, and moves it to
the Trash (never straight to deletion). Every session is journalled and
restorable.

![home](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wPurge/docs/screenshots/home.png)
![traces](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wPurge/docs/screenshots/traces.png)
![startup](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wPurge/docs/screenshots/startup.png)
![batch uninstall](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wPurge/docs/screenshots/batch-uninstall.png)

### 🔎 wLens

**Search GitHub for *apps*, not code — find a tool, see its real download
counts, grab the installer, run it.**

GitHub search finds repositories; wLens finds *runnable software*: it scans
releases for actual installers and artifacts (exe, dmg, apk, deb…), counts
real downloads from release data, filters by OS and maintenance, and downloads
what you pick — installing straight into the deck through AppDeck's import.

![search](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wLens/docs/screenshots/search.png)
![results](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wLens/docs/screenshots/results.png)

### 🦅 wHawk

**A host-compromise watchdog — RATs, MITM, rogue IPs, zombie processes,
keyloggers, exfiltration: checked every 15 seconds, alerted the moment they
appear.**

wHawk never talks to the internet. It watches *your own machine* —
processes, network listeners, ARP/DNS state, persistence locations, the
firewall — and enriches network findings with provider intelligence from
wGrid, its loopback-only partner.

![checks](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wHawk/docs/screenshots/checks.png)
![alerts](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wHawk/docs/screenshots/alerts.png)
![ports](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wHawk/docs/screenshots/ports.png)
![resources](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wHawk/docs/screenshots/resources.png)
![settings](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wHawk/docs/screenshots/settings.png)

### 🔭 wGauge

**What's eating your disk? Scan any folder or volume and see it — sunburst,
treemap or bars — then drill in, reveal, and trash the hogs.**

A DaisyDisk-style explorer with a concurrent Go scanner underneath:
multi-root scans, top-K biggest files ranked instantly, click-to-zoom
navigation, and a deletion story you can trust — everything goes to the OS
Trash, never straight to deletion. Read-mostly by design, all local.

![sunburst](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wGauge/docs/screenshots/sunburst.png)
![treemap](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wGauge/docs/screenshots/treemap.png)
![bars](https://raw.githubusercontent.com/4ppd3ck/Apps/main/wGauge/docs/screenshots/bars.png)

### 🔥 Token Report

**Which task burned the most tokens? — a local dashboard over your AI
agents' logs: cost estimates, token mix, peak hours, per-project totals.
Zero AI calls; everything is read from disk.**

Agents like Claude Code write structured session logs. Token Report scans
those folders locally, rebuilds every session, and answers the questions your
bill raises: which task, which project, which hours.

![dashboard](https://raw.githubusercontent.com/4ppd3ck/Apps/main/TokenReport/docs/screenshots/dashboard.png)
![token mix](https://raw.githubusercontent.com/4ppd3ck/Apps/main/TokenReport/docs/screenshots/token-mix.png)
![peak hours](https://raw.githubusercontent.com/4ppd3ck/Apps/main/TokenReport/docs/screenshots/peak-hours.png)

### 🛰️ Wi-Fi Guard

**What this deck shares with your Wi-Fi, at a glance — and what it
deliberately keeps local-only.**

One tiny page, live: it reads the launcher's app list every 5 seconds and
splits your apps into *shared on Wi-Fi* (reachable from other devices) vs.
*local-only* (hidden from the network by design). Flip sharing from the
dashboard and this page updates itself.

![shared](https://raw.githubusercontent.com/4ppd3ck/Apps/main/WifiGuard/docs/screenshots/shared.png)
