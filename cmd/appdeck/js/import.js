// ---- import-progress dock ----
// The server streams milestone lines per import job (POST /api/import?jobid=
// … → GET /api/import/progress?id=…). watchImportJob() renders them live in
// the floating dock: auto-hide ~4s after success, stay open on failure.
const importDock = {
  id: null, timer: null, done: false, shown: 0,
  el: () => document.getElementById("import-dock"),
};
document.getElementById("import-dock-close").addEventListener("click", () => {
  const d = importDock.el(); if (d) d.hidden = true;
});
// Cancel while an import runs: the launcher kills the job's context (a
// running git clone or download dies at once) and every later step bails
// out, so the import request settles with "import canceled" quickly.
document.getElementById("import-dock-cancel").addEventListener("click", async () => {
  if (!importDock.id || importDock.done) return;
  const btn = document.getElementById("import-dock-cancel");
  btn.disabled = true;
  document.getElementById("import-dock-status").textContent = "canceling…";
  try { await api("/api/import/cancel", { id: importDock.id }); } catch { /* the import request settles on its own */ }
  // The cancel is honored locally no matter what the server answers: a job
  // the server no longer knows (it restarted mid-import) is by definition
  // not running — without this the dock used to spin on "working…" forever,
  // its cancel silently 404ing.
  importDock.done = true;
  importDockRender({ lines: [], done: true, ok: false, error: "canceled" },
    document.getElementById("import-dock-title").textContent);
});
function importDockRender(st, title) {
  const d = importDock.el(); if (!d) return;
  document.getElementById("import-dock-title").textContent = title;
  const log = document.getElementById("import-dock-log");
  // Replace the lines we have already shown; cheap for the ≤400-line cap.
  const cls = st.done ? (st.ok ? "ok" : "err") : "";
  // A WARNING milestone stays amber even in an all-green finished import —
  // e.g. an app whose code signature had to be re-signed ad hoc: installed,
  // but with a caveat the operator should know about.
  log.innerHTML = (st.lines || []).map(l => {
    let c = cls;
    if (cls !== "err" && /WARNING:/.test(l)) c = "warn";
    return `<div class="ln ${c}">${escapeHtml(l)}</div>`;
  }).join("");
  const spin = document.getElementById("import-dock-spin");
  spin.style.display = st.done ? "none" : "";
  const status = document.getElementById("import-dock-status");
  status.textContent = st.done ? (st.ok ? "done" : (st.error || "failed"))
    : (st.pendingSecurity ? "waiting for your decision…" : "working…");
  const cancel = document.getElementById("import-dock-cancel");
  cancel.hidden = st.done || st.pendingSecurity;
  cancel.disabled = false;
  // The paused security prompt: findings + the two explicit choices. The
  // buttons POST /api/security/confirm; the dock keeps polling the same
  // jobid, so "Install anyway" shows the resumed import finishing here.
  const secBox = document.getElementById("import-dock-security");
  if (st.pendingSecurity && !importDock.done) {
    document.getElementById("import-dock-findings").innerHTML = (st.findings || []).map(f =>
      `<div class="ln ${f.severity === "critical" ? "err" : "warn"}" style="white-space:normal">(${escapeHtml(f.severity)}) ${escapeHtml(f.detail)}${f.file ? ` <b>[${escapeHtml(f.file)}]</b>` : ""}</div>`).join("");
    secBox.hidden = false;
    document.getElementById("import-dock-install-anyway").onclick = async () => {
      secBox.hidden = true;
      status.textContent = "installing anyway…";
      try { await api("/api/security/confirm", { scanId: st.scanId, action: "install" }); } catch (e) { toast(`Confirm failed: ${e}`, "err"); }
    };
    document.getElementById("import-dock-discard").onclick = async () => {
      secBox.hidden = true;
      try { await api("/api/security/confirm", { scanId: st.scanId, action: "cancel" }); } catch { /* the job settles on its own */ }
    };
  } else {
    secBox.hidden = true;
  }
  d.hidden = false;
  log.scrollTop = log.scrollHeight;
}
// Starts watching a fresh job; returns the jobid to append to the request.
function watchImportJob(title) {
  const id = (crypto.randomUUID ? crypto.randomUUID() : `job-${Date.now()}-${Math.random().toString(36).slice(2)}`);
  watchImportJobById(id, title);
  return id;
}
// Watch a job someone else started: RepoLens hands its install to /api/import
// from its own port, so the dashboard never saw that response — the jobs list
// tells it, and the same dock renders the same live log.
function watchImportJobById(id, title) {
  importDock.id = id; importDock.done = false;
  importDockRender({ lines: [], done: false, ok: false }, title);
  clearInterval(importDock.timer);
  let misses = 0; // consecutive "unknown job" polls — 404s right after the
  // POST races job creation; sustained 404s mean the job is gone for good.
  importDock.timer = setInterval(async () => {
    if (importDock.id !== id || importDock.done) return clearInterval(importDock.timer);
    try {
      const res = await fetch(`/api/import/progress?id=${encodeURIComponent(id)}`);
      const st = await res.json().catch(() => ({}));
      if (res.status === 404) {
        if (++misses >= 5) {
          importDock.done = true;
          importDockRender({ lines: [], done: true, ok: false,
            error: "job not found — the launcher restarted while it ran; nothing is importing" }, title);
        }
        return;
      }
      misses = 0;
      importDockRender(st, title);
      if (st.done) {
        clearInterval(importDock.timer);
        importDock.done = true;
        if (st.ok) setTimeout(() => { if (importDock.id === id) importDock.el().hidden = true; }, 4000);
      }
    } catch { /* server busy mid-install — keep polling */ }
  }, 700);
  return id;
}

/* ---------- imports started elsewhere (RepoLens → AppDeck) ---------- */

setInterval(async () => {
  if (importDock.id && !importDock.done) return; // already watching one
  let jobs = [];
  try { jobs = (await api("/api/import/jobs")).jobs || []; } catch { return; }
  const live = jobs.filter(j => !j.done).sort((a, b) => (b.startedAt || 0) - (a.startedAt || 0));
  if (!live.length) return;
  const job = live[0];
  if (job.id === importDock.id) return;
  watchImportJobById(job.id, job.label ? `${job.label} — installing…` : "Installing…");
}, 2000);

/* ---------- downloads in the native window ---------- */

// The WKWebView download delegate calls window.__deckDownload for every
// browser-mode download (start → progress → done|error). Rendering lives here,
// so the deck owns the feedback instead of a silent beep.
const dlItems = new Map();
function dlBridge(msg) {
  try { window.webkit.messageHandlers.appdeckDownload.postMessage(msg); } catch { /* browser: no bridge */ }
}
function dlShort(n) {
  if (!n) return "";
  if (n > 1073741824) return (n / 1073741824).toFixed(1) + " GB";
  if (n > 1048576) return (n / 1048576).toFixed(1) + " MB";
  return Math.round(n / 1024) + " KB";
}
window.__deckDownload = function (ev) {
  if (!ev || !ev.id) return;
  const cur = dlItems.get(ev.id) || { id: ev.id, name: ev.name || "download", pct: 0 };
  Object.assign(cur, ev);
  dlItems.set(ev.id, cur);
  renderDownloads();
  if (ev.state === "done" || ev.state === "error") {
    setTimeout(() => { dlItems.delete(ev.id); renderDownloads(); }, 25000);
  }
};
function renderDownloads() {
  const box = document.getElementById("dl-stack");
  if (!box) return;
  const items = [...dlItems.values()];
  box.hidden = items.length === 0;
  box.innerHTML = items.map((d) => {
    const cls = d.state === "done" ? "done" : d.state === "error" ? "err" : "";
    const pct = d.state === "done" ? 100 : Math.max(0, Math.min(100, d.pct || 0));
    const running = d.state !== "done" && d.state !== "error";
    const sub = d.state === "error" ? escapeHtml(d.error || "failed")
      : d.state === "done" ? `saved · ${dlShort(d.total || d.done)}`
      : `${dlShort(d.done)}${d.total ? " / " + dlShort(d.total) : ""} · ${Math.round(pct)}%`;
    const action = d.state === "done"
      ? `<button class="btn-primary" data-dl-reveal="${escapeHtml(d.path || "")}" title="Show the file in Finder">Show in Finder</button>`
      : running ? `<button class="btn-ghost" data-dl-cancel="${d.id}" title="Stop this download">Cancel</button>` : "";
    return `<div class="dl-row ${cls}">
      <div class="dl-top">${svg("arrowDown", 13)}<span class="dl-name" title="${escapeHtml(d.name || "")}">${escapeHtml(d.name || "download")}</span>
        <span class="muted">${running ? "downloading" : d.state === "done" ? svg("check", 11) : svg("warning", 11)}</span></div>
      <div class="dl-bar"><div class="dl-fill" style="width:${pct}%"></div></div>
      <div class="dl-sub"><span>${sub}</span>${action}</div></div>`;
  }).join("");
}
document.getElementById("dl-stack").addEventListener("click", (e) => {
  const reveal = e.target.closest("[data-dl-reveal]");
  if (reveal && reveal.dataset.dlReveal) { dlBridge({ action: "reveal", path: reveal.dataset.dlReveal }); return; }
  const cancel = e.target.closest("[data-dl-cancel]");
  if (cancel) dlBridge({ action: "cancel", id: Number(cancel.dataset.dlCancel) });
});

/* ---------- download destination (Deck tools) ---------- */

async function refreshDownloadSettings() {
  let s = {};
  try { s = await api("/api/launcher-settings"); } catch { return; }
  const dir = s.downloadDir || "";
  const label = document.getElementById("menu-download-dir");
  if (label) {
    label.title = dir ? `Saved downloads go to ${dir}` : "Saved downloads go to ~/Downloads";
    const val = document.getElementById("download-dir-val");
    if (val) val.textContent = dir ? dir.replace(/^\/Users\/[^/]+/, "~") : "~/Downloads";
  }
  const ask = document.getElementById("menu-download-ask");
  if (ask) {
    ask.title = s.downloadAsk ? "Asking for a destination before every download — click to stop" : "Ask for a destination before every download";
    const val = document.getElementById("download-ask-val");
    if (val) { val.textContent = s.downloadAsk ? "On" : "Off"; val.classList.toggle("on", !!s.downloadAsk); }
  }
}
document.getElementById("menu-download-dir").addEventListener("click", async () => {
  try {
    const res = await api("/api/downloads/pick", {});
    if (res.canceled) return;
    if (!res.ok) { toast(res.error || "Could not set the folder", "err"); return; }
    toast(`Downloads now go to ${res.dir}`, "ok");
    refreshDownloadSettings();
  } catch (e) { toast(`Folder picker failed: ${e.message}`, "err"); }
});
document.getElementById("menu-download-ask").addEventListener("click", async () => {
  try {
    const cur = await api("/api/launcher-settings");
    const next = !cur.downloadAsk;
    await api("/api/launcher-settings", { downloadAsk: next });
    toast(next ? "Downloads will ask where to save" : "Downloads save straight to the folder", "ok");
    refreshDownloadSettings();
  } catch (e) { toast(`Could not change it: ${e.message}`, "err"); }
});
document.getElementById("btn-gear").addEventListener("click", () => { refreshDownloadSettings(); refreshRemovedApps(); refreshLoginItem(); refreshStartWait(); });
refreshDownloadSettings();

/* ---------- app start timeout (Deck tools) ---------- */

async function refreshStartWait() {
  let s = {};
  try { s = await api("/api/launcher-settings"); } catch { return; }
  const input = document.getElementById("menu-start-wait");
  if (input && document.activeElement !== input) {
    input.value = s.startWaitSeconds || 30;
  }
}
document.getElementById("menu-start-wait").addEventListener("change", async () => {
  const input = document.getElementById("menu-start-wait");
  const n = parseInt(input.value, 10);
  if (!Number.isFinite(n)) { refreshStartWait(); return; }
  try {
    const res = await api("/api/launcher-settings", { startWaitSeconds: n });
    if (res.ok === false) { toast(res.error || "Could not save the timeout", "err"); }
    else { toast(res.note || `App start timeout set to ${n} s`, "ok"); }
  } catch (e) { toast(`Could not change it: ${e.message}`, "err"); }
  refreshStartWait();
});

/* ---------- import limits (Deck tools) ---------- */

const LIMIT_UNITS = { KB: 1024, MB: 1024 * 1024, GB: 1024 * 1024 * 1024 };
const limitsState = { ranges: null, defaults: null, dirty: false };

// limitParts picks a display unit the value divides into cleanly (GB, then
// MB, then KB); one decimal covers everything in between.
function limitParts(bytes) {
  if (bytes >= LIMIT_UNITS.GB) {
    const gb = bytes / LIMIT_UNITS.GB;
    return { v: Number.isInteger(gb) ? gb : Math.round(gb * 10) / 10, u: "GB" };
  }
  if (bytes >= LIMIT_UNITS.MB) {
    const mb = bytes / LIMIT_UNITS.MB;
    return { v: Number.isInteger(mb) ? mb : Math.round(mb * 10) / 10, u: "MB" };
  }
  return { v: Math.ceil(bytes / LIMIT_UNITS.KB), u: "KB" };
}

function limitsRows() {
  return [
    ["importBody", "limits-body", "limits-body-unit"],
    ["expand", "limits-expand", "limits-expand-unit"],
    ["importHTML", "limits-html", "limits-html-unit"],
  ];
}

async function refreshLimits() {
  let d;
  try { d = await api("/api/limits"); } catch { return; }
  limitsState.ranges = d.ranges;
  limitsState.defaults = d.defaults;
  for (const [key, inId, selId] of limitsRows()) {
    const p = limitParts((d.current || {})[key] || 0);
    $(`#${inId}`).value = p.v;
    $(`#${selId}`).value = p.u;
  }
  limitsState.dirty = false;
  limitsError("");
  updateLimitsUI();
}

// collectLimitsBytes reads the three rows into bytes (null = absent never
// happens here — all three are always sent), or returns null after showing
// why the values are unusable.
function collectLimitsBytes() {
  const out = {};
  for (const [key, inId, selId] of limitsRows()) {
    const v = parseFloat($(`#${inId}`).value);
    if (!Number.isFinite(v) || v < 0) { limitsError("Enter a number (0 or more) in every row."); return null; }
    const bytes = Math.round(v * LIMIT_UNITS[$(`#${selId}`).value]);
    if (v > 0 && limitsState.ranges) {
      const r = limitsState.ranges[key];
      if (r && (bytes < r.min || bytes > r.max)) {
        limitsError(`That ${key === "expand" ? "expanded bundle" : key === "importHTML" ? "HTML app" : "import body"} limit must be 0 (no limit) or between ${limitParts(r.min).v} ${limitParts(r.min).u} and ${limitParts(r.max).v} ${limitParts(r.max).u}.`);
        return null;
      }
    }
    out[key] = bytes;
  }
  if (out.importBody > 0 && out.expand > 0 && out.expand < out.importBody) {
    limitsError("The expanded bundle limit cannot be below the import body limit — every archive expands to at least its own size.");
    return null;
  }
  return out;
}

function limitsError(msg) {
  const el = $("#limits-error");
  el.textContent = msg;
  el.style.display = msg ? "" : "none";
}

function updateLimitsUI() {
  const anyZero = limitsRows().some(([, inId]) => parseFloat($(`#${inId}`).value) === 0);
  $("#limits-unlimited-warn").style.display = anyZero ? "" : "none";
  $("#limits-save").disabled = !limitsState.dirty;
  $("#limits-hint").style.display = limitsState.dirty ? "" : "none";
}

$("#limits-close").addEventListener("click", () => $("#limits-overlay").classList.remove("show"));
$("#limits-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#limits-close").click(); });
for (const [, inId, selId] of limitsRows()) {
  $(`#${inId}`).addEventListener("input", () => { limitsState.dirty = true; limitsError(""); updateLimitsUI(); });
  $(`#${selId}`).addEventListener("change", () => { limitsState.dirty = true; limitsError(""); updateLimitsUI(); });
}
$("#limits-save").addEventListener("click", async () => {
  const bytes = collectLimitsBytes();
  if (!bytes) return;
  try {
    const res = await api("/api/launcher-settings", {
      importBodyBytes: bytes.importBody,
      importExpandBytes: bytes.expand,
      importHTMLBytes: bytes.importHTML,
    });
    if (!res.ok) { limitsError(res.error || "Could not save the limits."); return; }
    toast("Import limits saved", "ok");
    refreshLimits();
  } catch (e) { limitsError(`Could not save the limits: ${e.message}`); }
});
$("#limits-reset").addEventListener("click", async () => {
  if (!limitsState.defaults) return;
  try {
    const res = await api("/api/launcher-settings", {
      importBodyBytes: limitsState.defaults.importBody,
      importExpandBytes: limitsState.defaults.expand,
      importHTMLBytes: limitsState.defaults.importHTML,
    });
    if (!res.ok) { limitsError(res.error || "Could not reset the limits."); return; }
    toast("Import limits restored to the defaults", "ok");
    refreshLimits();
  } catch (e) { limitsError(`Could not reset the limits: ${e.message}`); }
});

async function postImport(query, body) {
  // Pre-flight platform check: the file/URL name often tells the story
  // ("…-windows-amd64.zip" on a Mac). A mismatch asks before wasting the
  // upload; the server still verifies binary headers as the hard gate.
  const params = new URLSearchParams(query.replace(/^\?/, ""));
  const probeName = params.get("name") || (params.get("url") || "").split("/").filter(Boolean).pop() || "";
  if (!(await confirmPlatform(decodeURIComponent(probeName), probeName))) return null;
  const jobId = watchImportJob(`Importing…`);
  const sep = query.includes("?") ? "&" : "?";
  const res = await fetch(`/api/import${query}${sep}jobid=${encodeURIComponent(jobId)}`, { method: "POST", body });
  const out = await res.json();
  if (out.ok) {
    toast(`${out.name || out.id} imported — it appears on the dashboard now`, "ok");
    $("#import-overlay").classList.remove("show");
    $("#import-pkg-offer").hidden = true;
    importFile = null; $("#import-name").value = ""; $("#import-url").value = "";
    $("#import-folder").value = ""; $("#import-args").value = "";
    refreshImportDialog();
    await refresh();
  } else if (out.pendingSecurity) {
    // The dock is already showing the findings with Install anyway /
    // Cancel — no error toast, this is a pause, not a failure.
    $("#import-overlay").classList.remove("show");
  } else if (out.platformBlocked) {
    // The server's platform gate refused the import with the evidence in
    // out.error; the user can still force a source import, the same way
    // the pre-flight platform ask can be overridden.
    if (!(await uiConfirm(`${out.error}\n\nImport it anyway and try from source?`, { title: "Platform mismatch", okText: "Import anyway" }))) return null;
    return postImport(`${query}${sep}force=1`, body);
  } else {
    toast(out.error || "Import failed", "err");
    maybeOfferPackage(params, out.error || "");
  }
  return out;
}

/* ---------- update-from-origin (↻ on cards that remember their import URL) ---------- */

// One app: re-run the same import the app originally arrived through. The
// server stops a running instance, swaps the folder in place, and the dock
// streams the milestones — the identical machinery as a manual re-import.
// force skips the server's platform gate, set after the user confirms it.
async function updateFromOrigin(app, wasRunning, force = false) {
  const jobId = watchImportJob(`Updating ${app.name}…`);
  try {
    const res = await fetch(`/api/import?jobid=${encodeURIComponent(jobId)}&appname=${encodeURIComponent(app.name)}&url=${encodeURIComponent(app.origin)}${force ? "&force=1" : ""}`, { method: "POST", body: "" });
    const out = await res.json();
    if (out.ok) {
      toast(`${app.name} updated from its origin`, "ok");
      await refresh();
      if (wasRunning) await act(app.id, "start");
    } else if (out.platformBlocked) {
      if (!(await uiConfirm(`${out.error}\n\nImport it anyway and try from source?`, { title: "Platform mismatch", okText: "Import anyway" }))) return false;
      return updateFromOrigin(app, wasRunning, true);
    } else if (!out.pendingSecurity) {
      toast(out.error || `Update of ${app.name} failed`, "err");
    }
    return out.ok;
  } catch (e) {
    toast(`Update of ${app.name} failed: ${e}`, "err");
    return false;
  }
}

// Every app that remembers where it came from, one after another so the
// stop/update/swap steps never race each other.
async function updateAllFromOrigin() {
  const list = apps.filter(a => a.origin);
  if (!list.length) {
    toast("No apps remember an origin yet — git and URL imports do", "err");
    return;
  }
  const names = list.map(a => `  · ${a.name}`).join("\n");
  if (!(await uiConfirm(`Update ${list.length} app(s) from their origins?\n\n${names}\n\nEach one is stopped, re-imported in place, and started again if it was running. Watch the progress dock.`, { title: "Update apps", okText: "Update all" }))) return;
  let done = 0;
  for (const app of list) {
    const wasRunning = app.running;
    if (await updateFromOrigin(app, wasRunning)) done++;
  }
  toast(`Updated ${done} of ${list.length} app(s) from their origins`, done === list.length ? "ok" : "err");
}

// A source-only project the launcher cannot build (C/C++ autotools and
// friends) may still be packaged by the OS's package manager — probe by the
// project name and, when it is, offer the one-click consented install that
// ends as a ⌨ CLI app card. Nothing installs without the click.
async function maybeOfferPackage(params, errText) {  const box = $("#import-pkg-offer");
  box.hidden = true;
  box.innerHTML = "";
  if (!/cannot build C\/C\+\+|no recognizable layout/.test(errText)) return;
  const raw = params.get("appname") || params.get("name") ||
    (params.get("url") || "").split("/").filter(Boolean).pop() || "";
  const proj = decodeURIComponent(raw).replace(/\.git$/, "").replace(/[.\-](zip|tar\.gz|tgz|7z|tar\.xz)$/i, "");
  if (!proj) return;
  let res;
  try { res = await api(`/api/pkg/probe?name=${encodeURIComponent(proj)}`); }
  catch { return; /* probe failed — the plain refusal stands */ }
  if (!res.found || !res.package || !res.package.name) return;
  const p = res.package;
  box.innerHTML = `
    <hr>
    <div class="pkg-offer">
      <span><b>${escapeHtml(proj)}</b> is source AppDeck can't build — but it's packaged for this machine.</span>
      <span class="muted" style="font-size:12px">${escapeHtml(p.manager)}: <b>${escapeHtml(p.name)}</b>` +
        `${p.version ? ` ${escapeHtml(p.version)}` : ""}${p.desc ? ` — ${escapeHtml(p.desc)}` : ""}` +
        `${p.installed ? " (already installed — only the card is added)" : " — installs system-wide software; the package's version may differ from the imported tag"}.</span>
      <button class="btn-primary" id="import-pkg-go">${p.installed
        ? `Add ${escapeHtml(p.name)} as a CLI app`
        : `Install with ${escapeHtml(p.manager)} and add a CLI app`}</button>
    </div>`;
  box.hidden = false;
  $("#import-pkg-go").addEventListener("click", () => {
    const q = new URLSearchParams({ install: "pkg", pkgname: p.name, appname: proj });
    postImport(`?${q.toString().replace(/\+/g, "%20")}`);
  });
}

$("#import-go").addEventListener("click", async () => {
  if (!importFile) return;
  const q = new URLSearchParams({ name: importFile.name });
  const appname = importAppName();
  if (appname) q.set("appname", appname);
  const kindSel = $("#import-kind").value;
  if (kindSel === "web") q.set("kind", "web"), q.set("port", $("#import-port").value.trim());
  else q.set("kind", kindSel); // "auto" sniffs the binary server-side
  const args = $("#import-args").value.trim();
  if (args) q.set("args", args);
  const iconEmoji = $("#import-icon").value.trim();
  if (iconEmoji) q.set("icon", iconEmoji);
  if ($("#import-silent").checked) q.set("silent", "1");
  toast(`Importing ${importFile.name}…`);
  // URLSearchParams encodes spaces as "+" and the server keeps "+" literal
  // (file names may contain plus), so re-encode spaces as %20 — every real
  // plus already left as %2B, making the swap unambiguous.
  try { await postImport(`?${q.toString().replace(/\+/g, "%20")}`, await importFile.arrayBuffer()); }
  catch (e) { toast(`Import failed: ${e}`, "err"); }
});

$("#import-folder-go").addEventListener("click", async () => {
  const folder = $("#import-folder").value.trim();
  if (!folder) return;
  toast(`Importing folder ${folder}…`);
  try { await postImport(`?folder=${encodeURIComponent(folder)}`); }
  catch (e) { toast(`Import failed: ${e}`, "err"); }
});

$("#import-url-go").addEventListener("click", async () => {
  const url = $("#import-url").value.trim();
  if (!url) return;
  toast("Downloading…");
  // The no-progress watchdog: cancel automatically when nothing logs for
  // this long (0 = no limit — for repos/sources that legitimately stall).
  try { await postImport(`?url=${encodeURIComponent(url)}&stall=${encodeURIComponent($("#import-stall").value)}`); }
  catch (e) { toast(`Import failed: ${e}`, "err"); }
});


