// ---- Card inspector (🔎): everything about one app in one rail ---------------
let inspectorAppId = null;
function openInspector(a) {
  inspectorAppId = a.id;
  $("#insp-name").textContent = a.name || a.id;
  const rows = [];
  const kv = (k, v) => { if (v !== "" && v != null) rows.push(`<div class="k">${k}</div><div class="v">${v}</div>`); };
  kv("State", a.running ? (a.healthy === false ? "Starting…" : "Running" + (a.startedAt ? ` · ${fmtAge(a.startedAt) || "just now"}` : "")) : "Stopped");
  if (!a.desktop) kv("Port", `:${a.portOverride || a.port}`);
  if (a.url) kv("URL", `<a href="${escapeHtml(a.url)}" target="_blank" rel="noopener">${escapeHtml(a.url)}</a>`);
  if (a.pid) kv("PID", String(a.pid));
  if (a.resources) kv("RAM · CPU",
    `${a.resources.rssMB >= 100 ? Math.round(a.resources.rssMB) : a.resources.rssMB.toFixed(1)} MB · ${a.resources.cpuPercent >= 1 ? Math.round(a.resources.cpuPercent) + "%" : "idle"}` +
    (a.resources.procs ? ` · ${a.resources.procs} proc` : ""));
  kv("Category", escapeHtml(a.category || "Tools"));
  if (a.version) kv("Version", escapeHtml(a.version));
  if (a.source) kv("Source", escapeHtml(a.source));
  if (a.origin) kv("Origin", `<a href="${escapeHtml(a.origin)}" target="_blank" rel="noopener">${escapeHtml(a.origin)}</a>`);
  if (a.signature) kv("Code seal", { vendor: "vendor-signed", adhoc: "ad-hoc re-signed", invalid: "unverifiable" }[a.signature] || escapeHtml(a.signature));
  if (a.security) kv("Security", a.security === "flagged" ? "flagged" : "warnings");
  if (a.permissions && a.permissions.length) kv("Permissions", escapeHtml(a.permissions.join(", ")));
  if (a.policy) kv("Lifecycle", escapeHtml(`${a.policy.mode}${a.policy.schedule ? ` (${a.policy.schedule})` : ""}${a.policy.stopAfterIdle ? ` · idle stop ${a.policy.stopAfterIdle} min` : ""}`));
  if (a.sandboxed) kv("Sandbox", "OS sandbox active");
  if (a.storage) kv("Storage", escapeHtml(a.storage));
  if (a.servedBy === "launcher") kv("Hosting", "in-process static page");
  if (a.lastStarted) kv("Last started", new Date(a.lastStarted * 1000).toLocaleString());
  if (a.runCount) kv("Usage", `${a.runCount} run(s) · ${fmtDur(a.runSeconds)} total`);
  if (a.lastError && !a.running) kv("Last error", escapeHtml(a.lastError));
  $("#inspector-body").innerHTML = `<div class="kv">${rows.join("")}</div>` +
    `<div style="display:flex;gap:8px;margin-top:14px">` +
    `<button class="btn-ghost" data-insp="logs">${svg("logs", 14)} Logs</button>` +
    (a.running
      ? `<button class="btn-primary" data-insp="open">${svg("external", 14)} Open</button>`
      : `<button class="btn-primary" data-insp="start">${svg("play", 14)} Start</button>`) +
    `</div>`;
  $("#inspector-overlay").classList.add("show");
}
$("#insp-close").addEventListener("click", () => $("#inspector-overlay").classList.remove("show"));
$("#inspector-body").addEventListener("click", (e) => {
  const b = e.target.closest("[data-insp]");
  if (!b || !inspectorAppId) return;
  $("#inspector-overlay").classList.remove("show");
  if (b.dataset.insp === "logs") {
    // Reuse the card's own Logs button — one code path for the log viewer.
    const card = document.querySelector(`[data-act="logs"][data-id="${inspectorAppId}"]`);
    if (card) card.click();
  } else if (b.dataset.insp === "start") {
    act(inspectorAppId, "start");
  } else if (b.dataset.insp === "open") {
    const a = apps.find(x => x.id === inspectorAppId);
    if (a) openApp(a);
  }
});

// Accent presets: the Prism six. A preset swaps the whole accent palette
// (including the rgb triplet the ambient light and tints read); a custom
// picked color replaces it.
function hexToRgbTriplet(hex) {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex || "");
  if (!m) return null;
  const n = parseInt(m[1], 16);
  return `${(n >> 16) & 255} ${(n >> 8) & 255} ${n & 255}`;
}
function renderAccentDots() {
  const cur = document.documentElement.dataset.accent || "prism";
  document.querySelectorAll("#accent-dots [data-apreset]").forEach(b =>
    b.classList.toggle("active", b.dataset.apreset === cur));
}
function applyAccentPreset(name) {
  const root = document.documentElement;
  if (!name || name === "prism") root.removeAttribute("data-accent");
  else root.dataset.accent = name;
  // A preset replaces any custom picked color — the inline overrides would
  // otherwise sit on top of the preset's palette.
  root.style.removeProperty("--accent");
  root.style.removeProperty("--accent-2");
  root.style.removeProperty("--accent-rgb");
  try {
    localStorage.removeItem("launcher.accent");
    localStorage.setItem("launcher.accentPreset", name || "prism");
  } catch {}
  const inp = document.getElementById("accent-pick");
  if (inp) inp.value = { prism: "#8e8cff", cyan: "#4fd3ee", emerald: "#46d99c", amber: "#f5bd55", rose: "#ff8aa5", graphite: "#d6d9e2" }[name || "prism"] || "#8e8cff";
  renderAccentDots();
}
document.getElementById("accent-dots").addEventListener("click", (e) => {
  const b = e.target.closest("[data-apreset]");
  if (b) applyAccentPreset(b.dataset.apreset);
});
renderAccentDots();

// Top-panel window controls (mac-frame): WKWebView covers the transparent
// titlebar, swallowing both system window drag and double-click-to-zoom.
// Wire both on every top-panel surface (header, #apptab-bar when an app
// tab is open, and .sb-brand beside the traffic lights).
(() => {
  const send = (action) => {
    try { window.webkit?.messageHandlers?.appdeckWindow?.postMessage({ action }); } catch {}
  };
  const isInteractive = (t) => !!t.closest("button, input, a, select, label, details, .apptab");
  let winDrag = null;
  for (const el of [document.querySelector("header"), $("#apptab-bar"), document.querySelector(".sb-brand")]) {
    if (!el) continue;
    el.addEventListener("dblclick", (e) => {
      if (!document.body.classList.contains("mac-frame") || isInteractive(e.target)) return;
      send("zoom");
    });
    el.addEventListener("mousedown", (e) => {
      if (e.button !== 0 || !document.body.classList.contains("mac-frame") || isInteractive(e.target)) return;
      winDrag = { x: e.screenX, y: e.screenY };
    });
  }
  window.addEventListener("mousemove", (e) => {
    if (!winDrag) return;
    if (!(e.buttons & 1)) { winDrag = null; return; }
    if (Math.hypot(e.screenX - winDrag.x, e.screenY - winDrag.y) < 3) return;
    winDrag = null;
    try { window.getSelection()?.removeAllRanges(); } catch {}
    send("drag");
  });
  window.addEventListener("mouseup", () => { winDrag = null; });
})();

async function refresh() {
  try {
    // Health first: OS-gated card buttons (the privilege toggle) need
    // hostOS at render time, not one refresh later.
    const h = await api("/api/health");
    if (h.window) hostWindow = h.window;
    if (h.os) hostOS = h.os;
    if (h.arch) hostArch = h.arch;
    if (h.mode) hostMode = h.mode;
    if (h.version) hostVersion = h.version;
    if (h.started) hostStarted = h.started;
    if (h.release) hostRelease = h.release;
    // Server truth on every poll: a pending install appears the moment its
    // commit returns and clears when the restart has handed over.
    updateBannerState.pending = h.pendingRelease || "";
    updateBannerState.running = h.release || "";
    renderUpdateBanner();
    // macOS native window: transparent titlebar — the glass runs to the
    // window's very top and the traffic lights float over the sidebar.
    document.body.classList.toggle("mac-frame", h.os === "darwin" && h.window === "native");
    $("#btn-firewall").style.display = h.os === "windows" ? "" : "none";
    apps = await api("/api/apps");
    appsLoaded = true;
    render();
    maybeTour();
    if (h.mode === "single-file") {
      $("#foot").innerHTML =
        `Single-file build — every app lives inside the launcher executable.<br>` +
        `Extracted apps, logs &amp; data: <code>${escapeHtml(h.dataDir || "")}</code>`;
    }
    // Registry warnings (invalid third-party manifests, port exhaustion):
    // toast each new one once, so a fix clears the noise on the next reload.
    (h.warnings || []).forEach(w => {
      if (shownWarnings.has(w)) return;
      shownWarnings.add(w);
      toast(w, "err");
    });
    const note = $("#lan-note");
    if (h.lanUrl) {
      // Prefer the HTTPS twin when the launcher serves TLS: the Wi-Fi link
      // should be the encrypted one (it asks for a one-click certificate
      // trust on first visit — see SECURITY.md).
      let url = h.lanUrl;
      if (h.tlsPort) {
        try {
          const u = new URL(h.lanUrl);
          u.protocol = "https:";
          u.port = h.tlsPort;
          url = u.toString();
        } catch { /* keep the http link */ }
      }
      note.dataset.url = url;
      note.title = `Launcher address: ${url}. Click to copy.`;
      note.setAttribute("aria-label", `Launcher address ${url}; click to copy`);
      note.innerHTML = svg("info", 16);
      note.style.display = "inline-flex";
    } else {
      note.style.display = "none";
    }
  } catch {
    const offEl = $("#summary") || $("#ch-sub");
    if (offEl) offEl.textContent = "Launcher offline — is it still running?";
  }
}
const shownWarnings = new Set();

// Import: one dialog, many sources. The launcher sniffs the bytes and routes
// to the right installer — archive, portable exe (wrapped), single html, or a
// downloaded file. Folders and URLs ride the same endpoint.
const importEl = (sel) => $(sel);
$("#btn-install").addEventListener("click", () => { $("#import-pkg-offer").hidden = true; openSettings("import"); });
$("#import-close").addEventListener("click", () => $("#import-overlay").classList.remove("show"));
$("#import-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#import-close").click(); });

let importFile = null;
function importFileName() {
  const f = importFile;
  if (f) return f.name;
  const url = $("#import-url").value.trim();
  if (url) return url.split(/[?#]/)[0].split(/[\/]/).pop() || "download.bin";
  return "";
}
function importAppName() {
  return $("#import-name").value.trim() ||
    importFileName().replace(/\.[^.]+$/, "").replace(/[._-]+/g, " ").trim();
}
function refreshImportDialog() {
  importFile = $("#import-file-input").files[0] || importFile;
  $("#import-filename").textContent = importFile ? importFile.name : "";
  const isExe = importFile && /\.(exe|msi)$/i.test(importFile.name);
  $("#exe-row").style.display = importFile ? "" : "none";
  const showSilent = Boolean(isExe && hostOS === "windows");
  $("#import-silent-row").style.display = showSilent ? "" : "none";
  if (!showSilent) $("#import-silent").checked = false;
  if (isExe && !$("#import-name").value) {
    $("#import-name").value = importFile.name.replace(/\.[^.]+$/, "").replace(/[._-]+/g, " ").trim();
  }
  const rawUrl = $("#import-url").value.trim();
  const urlValid = /^(https?:\/\/\S+|git@\S+:\S+|ssh:\/\/\S+)$/i.test(rawUrl);
  const urlHint = $("#import-url-hint");
  if (urlHint) {
    if (!rawUrl) {
      urlHint.hidden = true;
    } else if (!urlValid) {
      urlHint.hidden = false;
      urlHint.textContent = "Enter a valid http(s)://, ssh://, or git@ URL";
    } else {
      urlHint.hidden = false;
      const isGit = /(\.git(?:$|[?#])|^(?:git@|ssh:\/\/)|\/\/(?:github|gitlab|bitbucket)\.[^/]+\/[^/]+\/[^/]+(?:\/tree\/|$))/i.test(rawUrl);
      urlHint.textContent = isGit ? "Git repository — will clone and import" : "Direct download — archive or binary";
    }
  }
  $("#import-go").disabled = !importFile;
  $("#import-folder-go").disabled = !$("#import-folder").value.trim();
  $("#import-url-go").disabled = !urlValid;
  $("#port-row").style.display = $("#import-kind").value === "web" ? "" : "none";
}
$("#import-choose").addEventListener("click", () => $("#import-file-input").click());
{
  const fi = document.createElement("input");
  fi.type = "file"; fi.id = "import-file-input"; fi.style.display = "none";
  fi.addEventListener("change", () => { importFile = fi.files[0] || null; refreshImportDialog(); if (importFile) { const w = platformMismatch(importFile.name); if (w) toast(w, "err"); } });
  $("#import-body").appendChild(fi);
}
$("#import-kind").addEventListener("change", refreshImportDialog);
$("#import-name").addEventListener("input", () => {});
$("#import-folder").addEventListener("input", refreshImportDialog);
$("#import-url").addEventListener("input", refreshImportDialog);
$("#import-url").addEventListener("drop", (e) => {
  const txt = (e.dataTransfer && (e.dataTransfer.getData("text/uri-list") || e.dataTransfer.getData("text/plain"))) || "";
  if (txt.trim()) {
    e.preventDefault();
    $("#import-url").value = txt.trim().split(/\r?\n/)[0];
    refreshImportDialog();
  }
});
$("#import-folder-pick").addEventListener("click", async () => {
  const path = await prereqPick("import", "folder");
  if (!path) return;
  $("#import-folder").value = path;
  refreshImportDialog();
});
refreshImportDialog();
const dz = $("#drop-zone");
["dragover", "dragenter"].forEach((ev) => dz.addEventListener(ev, (e) => { e.preventDefault(); dz.classList.add("over"); }));
["dragleave", "drop"].forEach((ev) => dz.addEventListener(ev, (e) => { e.preventDefault(); dz.classList.remove("over"); }));
dz.addEventListener("drop", (e) => {
  const file = e.dataTransfer.files[0];
  if (!file) return;
  importFile = file;
  refreshImportDialog();
});
// Dropping a file anywhere on the deck opens Settings -> Import app with it pre-loaded.
document.body.addEventListener("dragover", (e) => {
  if (e.target.closest(".dropzone") || $(".overlay.show")) return;
  if (e.dataTransfer && [...(e.dataTransfer.types || [])].includes("Files")) e.preventDefault();
});
document.body.addEventListener("drop", (e) => {
  if (e.target.closest(".dropzone") || $(".overlay.show")) return;
  const file = e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0];
  if (!file) return;
  e.preventDefault();
  importFile = file;
  openSettings("import");
  refreshImportDialog();
  const w = platformMismatch(file.name);
  if (w) toast(w, "err");
});

