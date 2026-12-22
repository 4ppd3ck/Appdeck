// ---- Page dialogs: workspace tools open in the content flow -----------------
// The dialog's modal is moved into #page-area (beside the sidebar, where the
// cards normally live) and moved back on close. The overlay wrapper stays
// hidden — no popup layer at all.
let pageOpenId = null;
function openPage(id) {
  const ov = document.getElementById(id);
  const modal = ov && ov.querySelector(":scope > .modal");
  const slot = document.getElementById("page-area");
  if (!ov || !modal || !slot) { if (ov) ov.classList.add("show"); return; }
  if (pageOpenId && pageOpenId !== id) closePage();
  if (pageOpenId === id) return;
  pageOpenId = id;
  slot.appendChild(modal);
  slot.hidden = false;
  document.body.classList.add("page-open");
  const x = modal.querySelector(".modal-head .x");
  if (x) x.onclick = () => closePage();
  const ch = document.getElementById("content-head");
  if (ch) ch.hidden = true;
  window.scrollTo(0, 0);
}
function closePage() {
  if (!pageOpenId) return;
  const ov = document.getElementById(pageOpenId);
  const modal = document.querySelector("#page-area > .modal");
  if (ov && modal) ov.appendChild(modal);
  document.body.classList.remove("page-open");
  const slot = document.getElementById("page-area");
  if (slot) slot.hidden = true;
  const ch = document.getElementById("content-head");
  if (ch) ch.hidden = !appsLoaded || !apps.length;
  pageOpenId = null;
}

// ---- Settings: one page, Prism-style section nav ------------------------------
// Every deck-level tool lives here as a section. A section's content is the
// body of its donor dialog, adopted in place (moved into the slot on visit,
// back to its donor on switch) — so each tool's existing markup and scripts
// keep working unchanged.
const SETTINGS_SECTIONS = {
  general:     { donor: "deck-overlay",       groups: ["layout", "tray", "updates"], label: "General", sub: "Sorting, card layout, the menu bar companion and how apps open.", load: () => refreshTrayItem() },
  featured:    { donor: "featured-overlay",   label: "Featured", sub: "Browse curated apps and starter templates.", load: () => loadFeatured() },
  import:      { donor: "import-overlay",     label: "Import app", sub: "Add an app from a file, folder or URL." },
  downloads:   { donor: "deck-overlay",       groups: ["downloads"], label: "Downloads", sub: "Choose where downloads go and when to ask.", load: () => refreshDownloadSettings() },
  privacy:     { donor: "deck-overlay",       groups: ["privacy"], label: "Network & privacy", sub: "Choose what the dashboard exposes on your network.", load: () => api("/api/launcher-settings").then(cur => { updateLanMenuItem(cur); updateAppsVisibilityItem(cur); if ($("#setting-port")) $("#setting-port").value = cur.dashboardPort || 9090; }).catch(() => {}) },
  startup:     { donor: "deck-overlay",       groups: ["startup"], label: "Startup & storage", sub: "Set launch behavior, app startup timing and storage.", load: () => { refreshLoginItem(); refreshStartWait(); refreshLogRetention(); } },
  backup:      { donor: "deck-overlay",       groups: ["backup"], label: "Backup & recovery", sub: "Export, import and recover your deck.", load: () => refreshRemovedApps() },
  appearance:  { donor: "theme-overlay",      label: "Theme packs",  sub: "Choose a theme, accent color and ambient appearance.",
                 load: () => loadThemePacks() },
  backgrounds: { donor: "background-overlay", label: "Backgrounds",   sub: "The backdrop behind the deck — packs, brightness, opacity.",
                 load: () => loadBackgrounds() },
  iconpacks:   { donor: "iconpack-overlay",   label: "Icon packs",    sub: "Artwork for the app cards — built-ins and imports.",
                 load: () => loadIconPacks() },
  security:    { donor: "security-overlay",   label: "Security",      sub: "Scan engines, findings and the self-test.",
                 load: () => loadSecurity() },
  prereqs:     { donor: "prereq-overlay",     label: "Prerequisites", sub: "The toolchains apps need — check, install or register them.",
                 load: () => loadPrereqs() },
  limits:      { donor: "limits-overlay",     label: "Import limits", sub: "Ceilings every import must fit — 0 = no limit.",
                 load: () => refreshLimits() },
  about:       { donor: null,                 label: "About",         sub: "This AppDeck — version, updates and where everything lives.",
                 load: () => refreshAboutSection() },
};
let settingsSection = "general";

function settingsSlotBody() {
  return document.querySelector("#settings-slot > .modal-body");
}

function homeSettingsBody() {
  // Auto-revert unsaved theme/background previews when leaving a section or closing Settings.
  const tc = document.getElementById("theme-cancel");
  if (tc && !tc.disabled) tc.click();
  const bc = document.getElementById("background-cancel");
  if (bc && !bc.disabled) bc.click();
  // The visiting section body returns to its donor dialog (tagged when it
  // moved in), so each tool's markup always exists exactly once.
  const cur = settingsSlotBody();
  if (!cur) return;
  const donor = cur.getAttribute("data-sec-body");
  if (donor) {
    const donorModal = document.querySelector(`#${donor} > .modal`);
    if (donorModal) donorModal.appendChild(cur);
  }
}

function openSettings(section) {
  if (!SETTINGS_SECTIONS[section]) section = "general";
  // Leaving another page closes it first; the sheet itself floats.
  if (pageOpenId && pageOpenId !== "settings-overlay") closePage();
  homeSettingsBody();
  // About renders directly in the slot instead of borrowing a donor body.
  // Clear that markup when changing sections so "This deck" cannot linger
  // beneath General or any other settings page.
  const slot = document.getElementById("settings-slot");
  slot.replaceChildren();
  const def = SETTINGS_SECTIONS[section];
  if (def.donor) {
    const body = document.querySelector(`#${def.donor} > .modal > .modal-body`);
    if (body) {
      body.setAttribute("data-sec-body", def.donor);
      slot.appendChild(body);
      if (def.groups) body.querySelectorAll(".sgroup[data-settings-group]").forEach(group => {
        group.hidden = !def.groups.includes(group.dataset.settingsGroup);
      });
    }
  } else {
    slot.innerHTML = settingsAboutHTML();
  }
  settingsSection = section;
  document.body.classList.add("settings-open");
  $("#settings-title").textContent = def.label;
  $("#settings-sub").textContent = def.sub;
  document.querySelectorAll("#settings-nav [data-ssec]").forEach(b =>
    b.classList.toggle("active", b.dataset.ssec === section));
  if (def.load) def.load();
  // Prism-style floating sheet: the deck stays visible behind the scrim.
  document.getElementById("settings-overlay").classList.add("show");
  const sq = ($("#settings-search")?.value || "").trim().toLowerCase();
  if (sq) {
    const hit = [...slot.querySelectorAll(".sgroup:not([hidden]), .srow")]
      .find(el => el.textContent.toLowerCase().includes(sq));
    if (hit) {
      hit.scrollIntoView({ behavior: "smooth", block: "nearest" });
      hit.classList.remove("search-hit");
      void hit.offsetWidth;
      hit.classList.add("search-hit");
    }
  }
}

function closeSettings() {
  const ov = document.getElementById("settings-overlay");
  if (!ov || !ov.classList.contains("show")) return;
  ov.classList.remove("show");
  document.body.classList.remove("settings-open");
  homeSettingsBody();
}
document.getElementById("settings-close").addEventListener("click", closeSettings);
document.getElementById("settings-overlay").addEventListener("click", (e) => {
  if (e.target === e.currentTarget) closeSettings(); // scrim click
});

function settingsAboutHTML() {
  const n = apps.length;
  const rows = [
    ["Build", escapeHtml(hostVersion)],
    ["Mode", hostMode === "single-file" ? "single-file — every app lives inside the launcher executable" : "folder — apps live in the Apps container beside the launcher"],
    ["Platform", `${hostOS} · ${hostArch}`],
    ["Deck", `${n} app${n === 1 ? "" : "s"} installed`],
  ];
  return `<div class="about-hero">` +
    `<img class="about-logo" src="/favicon.svg" alt="">` +
    `<div class="about-name">AppDeck</div>` +
    `<div class="about-version" id="about-version">Version ${escapeHtml(hostRelease || hostVersion)}</div>` +
    `<div class="about-actions">` +
    `<button class="btn-ghost" id="about-check">${svg("retry", 14)} Check for updates</button>` +
    `<button class="btn-ghost" id="about-whatsnew">${svg("star", 14)} What's new</button>` +
    `</div></div>` +
    `<p class="about-desc">One dashboard for every local app — start, stop, open, import, expose to the OS.</p>` +
    `<p class="about-oss"><a href="https://github.com/4ppd3ck/Appdeck" target="_blank" rel="noopener">AppDeck is open source — star it on GitHub</a></p>` +
    `<p class="about-fine muted">Inter and JetBrains Mono are used under the SIL Open Font License.</p>` +
    `<div class="sgroup"><div class="sgroup-title">This deck</div><div class="scard pad">` +
    `<div class="kv">${rows.map(([k, v]) => `<div class="k">${k}</div><div class="v">${v}</div>`).join("")}</div>` +
    `<p class="muted" style="margin-top:14px">Everything else lives beside this page: the per-app logs and data directories, <code>apps.json</code>, the theme packs.</p>` +
    `</div></div>`;
}

// refreshAboutSection keeps the About hero honest: the release tag the
// running launcher reports (or its build stamp), plus an installed-update
// hint while a self-update is waiting for its restart.
async function refreshAboutSection() {
  let line = hostRelease || hostVersion || "dev";
  try {
    const h = await api("/api/health");
    if (h.started) hostStarted = h.started;
    if (h.release) hostRelease = h.release;
    updateBannerState.pending = h.pendingRelease || "";
    updateBannerState.running = h.release || "";
    renderUpdateBanner();
    if (h.release) line = h.release;
    else if (h.version) line = h.version;
    if (h.pendingRelease) line += ` — ${h.pendingRelease} installed, restart to run it`;
  } catch { /* keep the build stamp */ }
  const el = document.getElementById("about-version");
  if (el) el.textContent = `Version ${line}`;
}

// showWhatsNew reads the latest release's notes (from a check result when
// one is at hand, a fresh /api/update/check otherwise) into a small dialog.
async function showWhatsNew(info = null) {
  const ov = $("#whatsnew-overlay");
  const body = $("#whatsnew-body"), meta = $("#whatsnew-meta"), fb = $("#whatsnew-fallback");
  const link = $("#whatsnew-link"), upd = $("#whatsnew-update");
  ov.classList.add("show");
  body.hidden = true; fb.hidden = true; link.hidden = true; upd.hidden = true;
  meta.textContent = info && info.tag ? "" : "Loading the latest release notes…";
  let data = info && info.tag ? info : null;
  if (!data) {
    try { data = await api("/api/update/check"); } catch (e) { data = { error: String(e) }; }
  }
  meta.textContent = "";
  if (!data || data.error) {
    fb.hidden = false;
    fb.textContent = data && data.error ? `Could not load release notes: ${data.error}` : "Could not load release notes.";
    return;
  }
  if (!data.found) { fb.hidden = false; fb.textContent = "No releases published yet."; return; }
  $("#whatsnew-title").textContent = `What's new in ${data.tag}`;
  meta.textContent = `AppDeck ${data.current || hostVersion} → ${data.tag}` +
    (data.latest && data.latest !== data.tag ? ` (newest release: ${data.latest})` : "");
  if (data.notes) { body.hidden = false; body.textContent = data.notes; }
  else { fb.hidden = false; fb.textContent = "This release carries no notes in its publish data — the release page has the details."; }
  if (data.releaseURL) { link.hidden = false; link.href = data.releaseURL; }
  if (data.asset && !data.upToDate) {
    upd.hidden = false;
    upd.textContent = `Get ${data.tag}`;
    upd.onclick = () => { ov.classList.remove("show"); $("#btn-update-launcher").click(); };
  }
}
$("#whatsnew-close").addEventListener("click", () => $("#whatsnew-overlay").classList.remove("show"));
$("#whatsnew-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#whatsnew-close").click(); });
// About's buttons are re-created on every render — delegate from the slot.
document.getElementById("settings-slot").addEventListener("click", async (e) => {
  if (e.target.closest("#about-check")) {
    // The update dialog is the check surface: open it, then ask the GitHub
    // channel for a fresh result (the local channel keeps its pane).
    $("#btn-update-launcher").click();
    try {
      const s = await api("/api/launcher-settings");
      if (s.updateChannel !== "local") $("#update-check").click();
    } catch { /* the dialog still opened */ }
  } else if (e.target.closest("#about-whatsnew")) {
    showWhatsNew();
  }
});

// Settings search: filters the section list by label, subtitle, and keywords; Enter opens the first match.
const SETTINGS_KEYWORDS = {
  general:     "sort layout grid list window browser tab card buttons menu bar tray updates",
  featured:    "curated templates store starter",
  import:      "file folder url git clone zip tar rar exe appimage html installer",
  downloads:   "save directory ask destination",
  privacy:     "lan wifi reachability port firewall network",
  startup:     "login autostart timeout storage move drive volume",
  backup:      "export import deck update origin restore removed forgotten",
  appearance:  "theme pack accent color preset",
  backgrounds: "backdrop gradient brightness opacity transparency",
  iconpacks:   "icons restyle",
  security:    "scan clamav virustotal api key self-test",
  prereqs:     "toolchains python node go rust uv git",
  limits:      "size ceiling memory disk body expanded html",
  about:       "version build mode platform",
};
$("#settings-search").addEventListener("input", (e) => {
  const q = e.target.value.trim().toLowerCase();
  document.querySelectorAll("#settings-nav [data-ssec]").forEach(b => {
    const key = b.dataset.ssec;
    const def = SETTINGS_SECTIONS[key] || {};
    const hay = `${b.textContent} ${def.sub || ""} ${SETTINGS_KEYWORDS[key] || ""}`.toLowerCase();
    b.style.display = !q || hay.includes(q) ? "" : "none";
  });
});
$("#settings-search").addEventListener("keydown", (e) => {
  if (e.key !== "Enter") return;
  const first = [...document.querySelectorAll("#settings-nav [data-ssec]")]
    .find(b => b.style.display !== "none");
  if (first) { first.click(); e.target.value = ""; e.target.dispatchEvent(new Event("input")); }
});
document.getElementById("settings-nav").addEventListener("click", (e) => {
  const b = e.target.closest("[data-ssec]");
  if (b) openSettings(b.dataset.ssec);
});

// ---- Reusable DOM confirm modal (works in WKWebView / WebView2 / WebKitGTK / browsers) ----
let _confirmResolve = null;
function resolveConfirm(val) {
  $("#confirm-overlay").classList.remove("show");
  if (_confirmResolve) { const r = _confirmResolve; _confirmResolve = null; r(val); }
}
function uiConfirm(message, { title = "Confirm", okText = "Continue", cancelText = "Cancel", danger = false } = {}) {
  if (_confirmResolve) resolveConfirm(false);
  $("#confirm-title").textContent = title;
  $("#confirm-msg").textContent = message;
  const ok = $("#confirm-ok"), cancel = $("#confirm-cancel");
  ok.textContent = okText;
  cancel.textContent = cancelText;
  ok.className = danger ? "btn-danger" : "btn-primary";
  $("#confirm-overlay").classList.add("show");
  ok.focus();
  return new Promise(res => { _confirmResolve = res; });
}
$("#confirm-ok").addEventListener("click", () => resolveConfirm(true));
$("#confirm-cancel").addEventListener("click", () => resolveConfirm(false));
$("#confirm-close").addEventListener("click", () => resolveConfirm(false));
$("#confirm-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) resolveConfirm(false); });

// ---- Duration formatter (hero tile + inspector usage) ------------------------
function fmtDur(sec) {
  sec = Math.max(0, Math.round(sec || 0));
  if (sec < 60) return sec + "s";
  const m = Math.floor(sec / 60), h = Math.floor(m / 60);
  if (h) return `${h}h ${m % 60}m`;
  return `${m}m`;
}

// ---- Onboarding: the one-time start → open → pin strip -----------------------
function maybeTour() {
  const el = document.getElementById("tour-strip");
  if (!el) return;
  let done = false;
  try { done = !!localStorage.getItem("appdeck.tourDone"); } catch {}
  if (done || !apps.length) { el.hidden = true; return; }
  el.innerHTML = `<span>New deck? The whole loop:</span>` +
    `<span class="ts-step">${svg("play", 14)} <b>Start</b> a card</span>` +
    `<span class="ts-step">${svg("external", 14)} Open it in a tab</span>` +
    `<span class="ts-step">${svg("pin", 14)} <b>Pin</b> it to the top</span>` +
    `<button class="btn-ghost ts-x" id="tour-done">Got it</button>`;
  el.hidden = false;
  const b = document.getElementById("tour-done");
  if (b) b.addEventListener("click", () => {
    try { localStorage.setItem("appdeck.tourDone", "1"); } catch {}
    el.hidden = true;
  });
}

// ---- Spectral burst: a card that just came up healthy pulses the beam -------
function sparkle(id) {
  const el = document.getElementById("card-" + id);
  if (!el) return;
  el.classList.remove("just-ready");
  void el.offsetWidth; // restart the animation even on quick restarts
  el.classList.add("just-ready");
  setTimeout(() => el.classList.remove("just-ready"), 1800);
}

// ---- Log retention settings -------------------------------------------------
async function refreshLogRetention() {
  let s = {};
  try { s = await api("/api/launcher-settings"); } catch { return; }
  const appIn = document.getElementById("menu-app-log-days");
  if (appIn && document.activeElement !== appIn) {
    appIn.value = s.appLogRetentionDays != null ? s.appLogRetentionDays : 7;
  }
  const lnchIn = document.getElementById("menu-launcher-log-days");
  if (lnchIn && document.activeElement !== lnchIn) {
    lnchIn.value = s.launcherLogRetentionDays != null ? s.launcherLogRetentionDays : 7;
  }
}
for (const [id, key] of [["menu-app-log-days", "appLogRetentionDays"], ["menu-launcher-log-days", "launcherLogRetentionDays"]]) {
  const el = document.getElementById(id);
  if (!el) continue;
  el.addEventListener("change", async () => {
    const n = parseInt(el.value, 10);
    if (!Number.isFinite(n)) { refreshLogRetention(); return; }
    try {
      const res = await api("/api/launcher-settings", { [key]: n });
      if (res.ok === false) { toast(res.error || "Could not save log retention", "err"); }
      else { toast(res.note || "Saved", "ok"); }
    } catch (e) { toast(`Could not change it: ${e.message}`, "err"); }
    refreshLogRetention();
  });
}

