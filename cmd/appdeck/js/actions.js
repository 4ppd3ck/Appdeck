// ---- prerequisites (🧰) ----
function prereqRowHtml(t) {
  const status = t.installed
    ? `<span class="muted">${svg("check", 12)} ${t.version || "installed"}${t.custom ? " · registered path" : ""}</span><br><code class="muted" style="font-size:11px">${t.path}</code>`
    : `<span class="muted">not installed</span>`;
  const installRow = t.installable
    ? `<div style="display:flex;gap:6px;flex-wrap:wrap;margin:6px 0">
         <button class="btn-ghost" data-prereq-install="${t.id}">Install — default location</button>
         <button class="btn-ghost" data-prereq-install-pick="${t.id}">Install to folder…</button>
       </div>`
    : (t.installNote ? `<p class="muted" style="margin:4px 0">${t.installNote}</p>` : "");
  const reqBy = t.requiredBy && t.requiredBy.length
    ? `<p class="muted" style="margin:4px 0">needed by: ${t.requiredBy.join(", ")}</p>` : "";
  const pathRow = t.installed || true
    ? `<div style="display:flex;gap:6px;flex-wrap:wrap;align-items:center;margin-top:6px">
         <button class="btn-ghost" data-prereq-register-pick="${t.id}">Register path…</button>
         ${t.custom ? `<button class="btn-ghost" data-prereq-clear="${t.id}">Clear</button>` : ""}
         ${t.removable ? `<button class="btn-ghost" data-prereq-remove="${t.id}" title="Delete the copy the launcher installed and clear its path"><span data-ic="trash" data-ics="13"></span> Remove installed copy</button>` : ""}
       </div>
       <p class="muted" style="margin:4px 0 0;font-size:11px">Registering: ${t.pointHint}</p>`
    : "";
  return `<div style="border:1px solid var(--btn-border,#333);border-radius:8px;padding:10px;margin:8px 0">
    <div style="display:flex;justify-content:space-between;gap:8px;align-items:baseline">
      <b>${t.name}</b>${status}
    </div>
    <p class="muted" style="margin:4px 0">${t.desc}</p>
    ${reqBy}
    ${installRow}
    ${pathRow}
  </div>`;
}
async function prereqPick(tool, kind) {
  toast("Choose the folder in the dialog on your screen…");
  const out = await api("/api/pick-path", { tool, kind });
  if (out.error) {
    if (out.error !== "cancelled") toast(out.error, "err");
    return null;
  }
  return out.path;
}
async function loadPrereqs() {
  const list = $("#prereq-list");
  try {
    const res = await fetch("/api/presets");
    const tools = await res.json();
    list.innerHTML = tools.map(prereqRowHtml).join("") || "<p class='muted'>No prerequisites defined.</p>";
    list.querySelectorAll("[data-prereq-install]").forEach((btn) => btn.addEventListener("click", async () => {
      const id = btn.dataset.prereqInstall;
      toast(`Installing ${id} to the default location… (this can take a while)`);
      btn.disabled = true;
      try {
        const out = await api("/api/presets/install", { tool: id });
        toast(out.ok ? (out.note || "installed") : (out.error || "install failed"), out.ok ? "ok" : "err");
      } catch (e) { toast(`Install failed: ${e}`, "err"); }
      await loadPrereqs();
    }));
    list.querySelectorAll("[data-prereq-install-pick]").forEach((btn) => btn.addEventListener("click", async () => {
      const id = btn.dataset.prereqInstallPick;
      const dir = await prereqPick(id, "install");
      if (!dir) return;
      toast(`Installing ${id} to ${dir}… (this can take a while)`);
      btn.disabled = true;
      try {
        const out = await api("/api/presets/install", { tool: id, dir });
        toast(out.ok ? (out.note || "installed") : (out.error || "install failed"), out.ok ? "ok" : "err");
      } catch (e) { toast(`Install failed: ${e}`, "err"); }
      await loadPrereqs();
    }));
    list.querySelectorAll("[data-prereq-register-pick]").forEach((btn) => btn.addEventListener("click", async () => {
      const id = btn.dataset.prereqRegisterPick;
      const path = await prereqPick(id, "register");
      if (!path) return;
      try {
        const out = await api("/api/presets/path", { tool: id, path });
        toast(out.ok ? `${id}: ${out.note}` : (out.error || "failed"), out.ok ? "ok" : "err");
      } catch (e) { toast(`Failed: ${e}`, "err"); }
      await loadPrereqs();
    }));
    list.querySelectorAll("[data-prereq-clear]").forEach((btn) => btn.addEventListener("click", async () => {
      try { await api("/api/presets/path", { tool: btn.dataset.prereqClear, path: "" }); }
      catch (e) { toast(`Failed: ${e}`, "err"); }
      await loadPrereqs();
    }));
    list.querySelectorAll("[data-prereq-remove]").forEach((btn) => btn.addEventListener("click", async () => {
      const id = btn.dataset.prereqRemove;
      if (!(await uiConfirm(`Remove the ${id} copy the launcher installed (delete its files and clear the path)?`, { title: "Remove prerequisite", okText: "Remove", danger: true }))) return;
      try {
        const out = await api("/api/presets/remove", { tool: id });
        toast(out.ok ? (out.note || "removed") : (out.error || "remove failed"), out.ok ? "ok" : "err");
      } catch (e) { toast(`Remove failed: ${e}`, "err"); }
      await loadPrereqs();
    }));
  } catch (e) {
    list.innerHTML = `<p class="muted">Could not load prerequisites: ${e}</p>`;
  }
}
$("#btn-prereqs").addEventListener("click", () => openSettings("prereqs"));
$("#prereq-close").addEventListener("click", () => $("#prereq-overlay").classList.remove("show"));
$("#prereq-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#prereq-close").click(); });

// Drag a web app between the two sections to flip its Wi-Fi sharing. The
// server saves a per-app override (network.json) and restarts a running app
// so the new bind host takes effect immediately. Desktop apps can't be
// dragged — they have no web page to share. Cards also carry a 🛜/모 toggle
// button that flips the same setting (drag-and-drop does not fire inside the
// native WKWebView window, so the button is the reliable path there).
async function flipNetwork(id, enabled) {
  busy.add(id);
  render();
  try {
    const res = await api("/api/network", { id, enabled });
    if (res.busy) toast(`${id}: another action is still running`, "");
    else if (res.error) toast(`${id}: ${res.error}`, "err");
    else toast(res.note || (enabled ? "Shared on the Wi-Fi" : "Back to this computer only"), "ok");
  } catch (err) { toast(`Could not change Wi-Fi sharing: ${err}`, "err"); }
  busy.delete(id);
  await refresh();
}
// Auto-scroll while dragging: with many apps per section the other drop
// zone can be a full page away, and WebKit does not auto-scroll during an
// HTML5 drag — so nudge the window toward the pointer whenever it nears a
// viewport edge. dragover keeps firing for the whole drag session (WebKit
// emits it on a timer, even for a stationary pointer); the rAF loop scrolls
// between events and stops when the drag ends or the stream goes quiet.
let dragPointerY = -1, dragLastSeen = 0, dragScrollRaf = 0;
function endDragSession() {
  dragPointerY = -1;
  if (dragScrollRaf) { cancelAnimationFrame(dragScrollRaf); dragScrollRaf = 0; }
  $("#drag-hint").hidden = true;
}
document.addEventListener("dragover", (e) => { dragPointerY = e.clientY; dragLastSeen = performance.now(); }, true);
document.addEventListener("dragstart", (e) => {
  const card = e.target.closest ? e.target.closest(".card[data-net]") : null;
  const app = card && apps.find(a => a.id === card.dataset.id);
  $("#drag-hint").textContent = app
    ? `Dragging “${app.name}” — drop it in the other section to change Wi-Fi sharing · hold near a window edge to auto-scroll`
    : "Drop the card in the other section to change Wi-Fi sharing · hold near a window edge to auto-scroll";
  $("#drag-hint").hidden = false;
  if (!dragScrollRaf) dragScrollRaf = requestAnimationFrame(dragScrollTick);
}, true);
function dragScrollTick() {
  const fresh = performance.now() - dragLastSeen < 1500;
  if (dragPointerY < 0 || !fresh) { dragScrollRaf = 0; return; }
  const margin = 90, h = innerHeight;
  let v = 0;
  if (dragPointerY < margin) v = -Math.ceil((margin - dragPointerY) / 6) - 2;
  else if (dragPointerY > h - margin) v = Math.ceil((dragPointerY - (h - margin)) / 6) + 2;
  if (v) window.scrollBy(0, v);
  dragScrollRaf = requestAnimationFrame(dragScrollTick);
}
document.addEventListener("drop", endDragSession, true);
document.addEventListener("dragend", endDragSession, true);
groupsEl.addEventListener("dragstart", (e) => {
  const card = e.target.closest(".card[data-net]");
  if (!card) { e.preventDefault(); return; }
  e.dataTransfer.setData("text/plain", card.dataset.id);
  e.dataTransfer.effectAllowed = "move";
});
groupsEl.addEventListener("dragover", (e) => {
  const zone = e.target.closest(".group[data-drop]");
  if (!zone) return;
  e.preventDefault();
  e.dataTransfer.dropEffect = "move";
  zone.classList.add("dragover");
});
groupsEl.addEventListener("dragleave", (e) => {
  const zone = e.target.closest(".group[data-drop]");
  if (zone) zone.classList.remove("dragover");
});
groupsEl.addEventListener("drop", async (e) => {
  const zone = e.target.closest(".group[data-drop]");
  if (!zone) return;
  e.preventDefault();
  document.querySelectorAll(".group.dragover").forEach(z => z.classList.remove("dragover"));
  const id = e.dataTransfer.getData("text/plain");
  const card = document.getElementById(`card-${id}`);
  if (!card || card.dataset.net === zone.dataset.drop) return; // no change
  const app = apps.find(a => a.id === id);
  if (!app || app.desktop) return;
  const enabled = zone.dataset.drop === "wifi";
  if (enabled && !(await uiConfirm(`Put “${app.name}” on the Wi-Fi?\nEvery device on this network will be able to open it.`, { title: "Share on Wi-Fi", okText: "Share" }))) return;
  flipNetwork(id, enabled);
});
groupsEl.addEventListener("click", (e) => {
  const cat = e.target.closest(".cat-label");
  if (cat) {
    const f = $("#filter");
    f.value = cat.dataset.cat;
    f.dispatchEvent(new Event("input", { bubbles: true }));
    return;
  }
});

$("#lan-note").addEventListener("click", async () => {
  const url = $("#lan-note").dataset.url;
  if (!url) return;
  try {
    await navigator.clipboard.writeText(url);
    toast(url, "ok");
  } catch { toast(url, ""); }
});

async function act(id, action, port, securityOverride) {
  busy.add(id);
  render();
  try {
    const body = port ? { id, port } : { id };
    if (securityOverride) body.securityOverride = true;
    const res = await api(`/api/${action}`, body);
    if (res.busy) { toast(`${id}: another action is still running`, ""); }
    else if (res.pending) {
      // Permission gate: the card declares permissions nobody granted yet —
      // show the checklist; a verdict retries the same start automatically.
      busy.delete(id);
      render();
      openPermPrompt(res.pending, () => act(id, action, port));
      return;
    }
    else if (res.securityHold) {
      // Start-gate: the app is flagged — show what was found and ask.
      const why = (res.findings || []).map(f => `• (${f.severity}) ${f.detail}`).join("\n") || "critical security findings";
      if (await uiConfirm(`"${res.name || id}" is flagged by the security scan:\n\n${why}\n\nStart it anyway?`, { title: "Security warning", okText: "Start anyway", danger: true })) {
        busy.delete(id);
        return act(id, action, port, true);
      }
    }
    else if (res.removed) {
      // The server uninstalled the app after a platform-incompatible start
      // failure; the card vanishes on the refresh below.
      toast(res.note || `${id} was removed — it cannot run on this machine`, "err", id);
    }
    else if (res.error) { toast(`${id}: ${res.error}`, "err", id); }
    else if (action === "start" && res.ok === false) {
      toast(`Start failed for ${id} — see Logs`, "err", id);
    } else if (action === "start") {
      const on = res.status && res.status.portOverride;
      toast(res.note || (res.alreadyRunning ? `${id} was already running`
        : res.slow ? `${id} starting slowly — check logs`
        : `${id} started${on ? ` on port ${on}` : ""}`), res.ok ? "ok" : "err");
      if (res.ok && !res.alreadyRunning && !res.slow) sparkle(id);
    } else {
      if (res.ok) closeAppWindow(id);
      toast(res.ok ? `${id} stopped` : `${id}: could not fully stop (still up)`, res.ok ? "ok" : "err", id);
    }
  } catch (e) {
    toast(`Launcher unreachable: ${e}`, "err");
  }
  busy.delete(id);
  await refresh();
}

// Custom tooltip for the ⓘ tag — delegated, so card re-renders (the 4-second
// poll) cannot kill it the way they kill native title tooltips.
const verTip = document.createElement("div");
verTip.className = "tip";
verTip.hidden = true;
document.body.appendChild(verTip);
document.addEventListener("mouseover", (e) => {
  const el = e.target.closest ? e.target.closest(".ver-info") : null;
  if (!el) { verTip.hidden = true; return; }
  const app = apps.find(a => a.id === el.dataset.id);
  verTip.textContent = app && app.version ? `${app.name} · version ${app.version}` : "version unknown";
  const rect = el.getBoundingClientRect();
  verTip.style.left = Math.max(8, Math.min(rect.left + rect.width / 2, innerWidth - verTip.offsetWidth - 8)) + "px";
  verTip.style.top = (rect.bottom + 6) + "px";
  verTip.hidden = false;
});
document.addEventListener("scroll", () => { verTip.hidden = true; }, true);

// Card actions are delegated from the stable deck container, including the
// per-card options that are rebuilt during status polling.
document.addEventListener("click", (e) => {
  document.querySelectorAll(".card-options[open]").forEach((details) => {
    if (!details.contains(e.target)) details.open = false;
  });
});
groupsEl.addEventListener("click", async (e) => {
  const btn = e.target.closest("button[data-act]");
  if (!btn) return;
  const options = btn.closest(".card-options");
  if (options) {
    options.open = false;
    options.querySelector("summary")?.focus();
  }
  const { act: action, id } = btn.dataset;
  if (action === "open-import") { $("#btn-install").click(); return; }
  if (action === "open-featured") { $("#btn-featured").click(); return; }
  const app = apps.find(a => a.id === id);
  if (!app) return;
  if (action === "verinfo") { openInspector(app); return; }
  if (action === "update") { await updateFromOrigin(app); return; }
  if (action === "storage") { openStorage(app); return; }
  if (action === "lifecycle") { openLifecycle(app); return; }
  if (action === "terminal") {
    // ⌨ CLI tools: their home is a shell in the app's folder.
    try {
      const res = await api("/api/terminal", { id });
      toast(res.note || res.error || "", res.ok ? "ok" : "err");
    } catch (e) { toast(`Could not open a terminal: ${e}`, "err"); }
    return;
  }
  if (action === "open") {
    // On-demand cards spin up on click: a stopped on-demand app starts
    // first, then opens — the tray's menu rows already behave this way.
    if (!app.running && app.policy && app.policy.mode === "onDemand") {
      await act(id, "start");
      app = apps.find(a => a.id === id) || app;
    }
    openApp(app);
  } else if (action === "restart") {
    // Composed from the existing stop/start actions — the server needs no
    // restart endpoint and keeps its busy/toast/reporting behavior. A custom
    // port the app is running on is kept across the restart.
    const keep = app.portOverride;
    await act(id, "stop");
    await act(id, "start", keep || undefined);
  } else if (action === "pin") {
    const nowPinned = !pinnedApps.has(id);
    if (nowPinned) pinnedApps.add(id);
    else pinnedApps.delete(id);
    savePins();
    render();
    if (nowPinned) {
      const pinBtn = groupsEl.querySelector(`.pin[data-id="${CSS.escape(id)}"]`);
      if (pinBtn) {
        pinBtn.classList.add("just-pinned");
        setTimeout(() => pinBtn.classList.remove("just-pinned"), 520);
      }
    }
    return;
  } else if (action === "start" || action === "stop") {
    await act(id, action);
  } else if (action === "port") {
    const raw = prompt(`Custom port for ${app.name} (configured: ${app.port})`, "");
    if (raw == null) return;
    const p = parseInt(raw, 10);
    if (!Number.isInteger(p) || p < 1024 || p > 65535) {
      toast(`${id}: port must be a number between 1024 and 65535`, "err");
      return;
    }
    await act(id, "start", p);
  } else if (action === "network-toggle") {
    // The Wi-Fi option flips sharing state and moves the card between
    // sections, just like dragging the card to the other section.
    if (app.desktop) return;
    const enabled = !app.network;
    if (enabled && !(await uiConfirm(`Put “${app.name}” on the Wi-Fi?\nEvery device on this network will be able to open it.`, { title: "Share on Wi-Fi", okText: "Share" }))) return;
    await flipNetwork(id, enabled);
  } else if (action === "privilege") {
    // 🔓 per-app privilege: on = the app launches with its own OS-level
    // elevation (macOS TCC identity bundle / Windows UAC / Linux
    // pkexec-sudo); off = back under the launcher's identity. AppDeck
    // itself never gains anything on any OS.
    const enable = !app.elevated;
    let msg;
    if (hostOS === "windows") {
      msg = `Make “${app.name}” start as administrator?\n\nWindows will show the app its own UAC prompt at every start — approve it there. The admin token belongs to the app alone; AppDeck itself never gains admin rights, and other apps keep running as your normal user.`;
    } else if (hostOS === "linux") {
      msg = `Make “${app.name}” start as root?\n\nThe desktop will ask to authorize the app (pkexec, or sudo with NOPASSWD) at every start. Root access belongs to the app alone; AppDeck itself never gains root, and other apps keep running as your user.`;
    } else {
      msg = `Elevate “${app.name}” out of the launcher's macOS identity?\n\nIts privacy grants (Full Disk Access etc.) will belong to the app alone. macOS never asks for these — AppDeck opens the app's own ${app.id}.app in Finder next to the Full Disk Access pane; drag it in there once. AppDeck itself never gains access, and other apps stay Inherited under the launcher's identity.`;
    }
    if (app.running) msg += `\n\n${app.name} is running — it will be stopped and started again right away, so the change applies now.`;
    if (enable && !(await uiConfirm(msg, { title: "Elevate app", okText: "Elevate" }))) return;
    const res = await api("/api/privilege", { id, enabled: enable });
    toast(res.note || res.error || "saved", res.ok ? "ok" : "err");
    await refresh();
  } else if (action === "show") {
    // Desktop equivalent of Open: bring the app's window to the front.
    if (!app.running) { toast(`${app.name} is not running`, "err"); return; }
    try {
      const res = await api("/api/show", { id });
      if (res.error) toast(`${app.name}: ${res.error}`, "err");
    } catch (e) { toast(`Could not focus ${app.name}: ${e}`, "err"); }
  } else if (action === "expose") {
    // 🔗 expose to the OS: the /Applications link, the Start-menu pin or the
    // .desktop entry (per OS). One toggle icon; the glyph's brightness
    // carries the state, like the Wi-Fi toggle beside it.
    const off = !!app.exposed;
    try {
      const res = await api("/api/expose", { id, off });
      toast(res.note || res.error || "", res.ok ? "ok" : "err");
    } catch (e) { toast(`Could not ${off ? "remove" : "create"} the link: ${e}`, "err"); }
    await refresh();
  } else if (action === "logs") {
    openLogs(app);
  } else if (action === "datafolder") {
    const res = await api("/api/datafolder", { id });
    if (res.error) toast(res.error, "err");
  } else if (action === "uninstall") {
    // Registry apps: in a folder build the launcher drops their apps.json
    // entry itself; a payload app cannot be deleted from the executable, so
    // there uninstall means the deck stops offering it (restorable from
    // ⚙ Deck tools). Say which one is about to happen.
    const ask = app.source === "registry"
      ? (hostMode === "single-file"
          ? `Uninstall ${app.name}?\n\nThis app is packed inside the launcher. It is removed from the deck and stays removed — restore it any time from Deck tools.`
          : `Uninstall ${app.name}?\n\nThis app is registered in apps.json. Uninstalling removes its entry there and deletes the app folder.`)
      : `Uninstall ${app.name}?\n\nThe app folder will be removed.`;
    if (!(await uiConfirm(ask, { title: "Uninstall app", okText: "Uninstall", danger: true }))) return;
    const removeData = await uiConfirm("Also delete the app's data folder?\n(databases/settings under AppDeck's appdata)", { title: "App data", okText: "Delete data", cancelText: "Keep data", danger: true });
    const res = await api("/api/uninstall", { id, removeData });
    if (res.error) { toast(res.error, "err"); return; }
    toast(res.note || `${id} uninstalled`, "ok");
    await refresh();
  }
});

const OPEN_MODE_TOAST = {
  intab: "Apps will open as tabs inside this window",
  window: "Apps will open in their own window",
  browser: "Apps will open as tabs in your default browser"
};
function applyOpenModeBtn() {
  $("#openmode-ic").innerHTML = svg({ intab: "columns", window: "maximize", browser: "globe" }[openMode], 15);
  $("#setting-openmode").value = openMode;
}
$("#setting-openmode").addEventListener("change", (e) => {
  openMode = e.target.value;
  try { localStorage.setItem("launcher.openMode", openMode); } catch {}
  applyOpenModeBtn();
  toast(OPEN_MODE_TOAST[openMode]);
});
applyOpenModeBtn();

// Sort-order button: cycles original → A–Z → category → recently used,
// remembered per browser like the open-mode setting.
const SORT_TOAST = {
  original: "Apps in their original order",
  az: "Apps sorted alphabetically",
  cat: "Apps sorted by category within each section",
  recent: "Most recently used first (usage recorded by this launcher)"
};
function applySortBtn() {
  $("#sortmode-ic").innerHTML = svg({ original: "list", az: "sortAsc", cat: "tag", recent: "history" }[sortMode], 15);
  $("#setting-sortmode").value = sortMode;
}
$("#setting-port-save")?.addEventListener("click", async () => {
  const raw = ($("#setting-port")?.value || "").trim();
  const port = raw === "" ? 0 : Number(raw);
  if (raw !== "" && (!Number.isInteger(port) || port < 1024 || port > 65535)) {
    toast("Port must be 1024–65535", "err");
    return;
  }
  try {
    const res = await api("/api/launcher-settings", { dashboardPort: port });
    if (res.error) throw new Error(res.error);
    toast("Dashboard port saved — restart AppDeck to apply", "ok");
  } catch (e) {
    toast("Failed to save port: " + e.message, "err");
  }
});

$("#setting-sortmode").addEventListener("change", (e) => {
  sortMode = e.target.value;
  try { localStorage.setItem("launcher.sortMode", sortMode); } catch {}
  applySortBtn();
  toast(SORT_TOAST[sortMode]);
  render();
});
applySortBtn();

// View selection only supports the two maintained layouts.
const VIEW_TOAST = {
  grid: "Grid view — full cards",
  list: "List view — one row per app"
};
let viewMode = "grid";
try {
  const savedView = localStorage.getItem("launcher.viewMode");
  if (savedView === "list") viewMode = "list";
} catch {}
function applyViewMode() {
  groupsEl.classList.remove("view-grid", "view-list");
  groupsEl.classList.add("view-" + viewMode);
  $("#viewmode-ic").innerHTML = svg({ grid: "grid", list: "list" }[viewMode], 15);
  $("#setting-viewmode").value = viewMode;
  document.querySelectorAll("#ch-view [data-view]").forEach(b =>
    b.classList.toggle("active", b.dataset.view === viewMode));
}
$("#setting-viewmode").addEventListener("change", (e) => {
  viewMode = e.target.value;
  try { localStorage.setItem("launcher.viewMode", viewMode); } catch {}
  applyViewMode();
  toast(VIEW_TOAST[viewMode]);
});
applyViewMode();

// Card buttons: hide what you don't use (Wi-Fi sharing, Elevated, Expose,
// Storage, Data folder, Update, Terminal, Uninstall). Per browser, like the
// view/theme settings — hidden keys persist in launcher.cardActions; hidden
// just removes the card button, the feature itself stays put.
const CARD_ACTIONS = [
  ["network",    "Wi-Fi sharing toggle", "The Wi-Fi button — share an app on the Wi-Fi or keep it on this computer"],
  ["privilege",  "Elevated (privilege)", "The privilege toggle — shows only on apps that can use it"],
  ["expose",     "Expose to the OS", "The link button — /Applications link, Start-menu or .desktop pin"],
  ["storage",    "Storage", "The storage button — move app data or the whole app to another drive"],
  ["datafolder", "Data folder", "The folder button — open this app's data folder"],
  ["update",     "Update from origin", "The restart button — only exists on apps imported from a URL"],
  ["terminal",   "Terminal (CLI apps)", "The terminal button — opens a terminal in CLI apps' folders"],
  ["uninstall",  "Uninstall", "The trash button — remove the app from the deck"],
];
let hiddenCardActions = new Set();
try { hiddenCardActions = new Set(JSON.parse(localStorage.getItem("launcher.cardActions") || "[]")); } catch {}
function applyCardActionChecks() {
  document.querySelectorAll("#cardact-details [data-cardact]").forEach(cb => {
    cb.checked = !hiddenCardActions.has(cb.dataset.cardact);
  });
  const shown = CARD_ACTIONS.length - hiddenCardActions.size;
  $("#btn-cardact .mi-label").textContent = `Card buttons — ${shown} of ${CARD_ACTIONS.length} shown`;
}
$("#cardact-details").addEventListener("change", (e) => {
  const cb = e.target.closest("[data-cardact]");
  if (!cb) return;
  cb.checked ? hiddenCardActions.delete(cb.dataset.cardact) : hiddenCardActions.add(cb.dataset.cardact);
  try { localStorage.setItem("launcher.cardActions", JSON.stringify([...hiddenCardActions])); } catch {}
  applyCardActionChecks();
  render();
});
applyCardActionChecks();

// App tab display: brightness + opacity over every embedded app tab (one
// CSS filter on the iframe stage — the apps themselves stay untouched).
// Persisted per browser like the theme. Transparency is the 🖼 dialog's
// window knob (bgConf.transparency) surfaced here for quick access while
// an app tab fills the window: the same native bridge drives it live and the same
// background.conf holds it — saved at once, since the popup has no Apply.
(() => {
  const pop = $("#display-pop"), frames = $("#apptab-frames");
  const bright = $("#dp-bright"), opacity = $("#dp-opacity");
  const bv = $("#dp-bright-v"), ov = $("#dp-opacity-v");
  const trans = $("#dp-trans"), transV = $("#dp-trans-v");
  let saved = { brightness: 100, opacity: 100 };
  try { Object.assign(saved, JSON.parse(localStorage.getItem("launcher.display") || "{}")); } catch {}
  function apply() {
    frames.style.transition = "filter .15s ease";
    frames.style.filter = `brightness(${saved.brightness}%) opacity(${saved.opacity}%)`;
    bright.value = saved.brightness; opacity.value = saved.opacity;
    bv.textContent = saved.brightness + "%"; ov.textContent = saved.opacity + "%";
    try { localStorage.setItem("launcher.display", JSON.stringify(saved)); } catch {}
  }
  function transUi() {
    trans.value = bgConf.transparency || 0;
    transV.textContent = (bgConf.transparency || 0) + "%";
  }
  // Without the native bridge the knob cannot work — grey it out with the
  // same hint the 🖼 dialog shows (bgConfUi does the matching there).
  if (!bgWindowBridge) {
    $("#dp-trans-row").classList.add("bg-knob-off");
    trans.disabled = true;
    $("#dp-trans-hint").hidden = false;
  }
  async function setTransparency(pct) {
    bgConf.transparency = pct;
    transUi();
    if (bgWindowBridge) bgWindowBridge(pct);
    const bg = $("#bg-tr"); // keep the 🖼 dialog's own slider in step
    if (bg) { bg.value = pct; $("#bg-tr-val").textContent = pct + "%"; bgSliderFill(bg); }
    // The settings POST replaces the whole conf, so it carries the applied
    // state (bgSaved) — a pending 🖼 preview must not leak into the save.
    const conf = { ...(bgSaved || bgConf), transparency: pct };
    try {
      const res = await api("/api/backgrounds/settings", conf);
      if (res.ok) bgSaved = conf;
    } catch {}
  }
  trans.addEventListener("input", () => setTransparency(+trans.value));
  $("#dp-reset").addEventListener("click", () => {
    saved = { brightness: 100, opacity: 100 };
    apply();
    if ((bgConf.transparency || 0) !== 0) setTransparency(0);
  });
  $("#apptab-display").addEventListener("click", async (e) => {
    e.stopPropagation();
    if (pop.hidden && bgWindowBridge && bgSaved === null) await loadBackgrounds(); // first open: fetch the applied conf
    transUi();
    pop.hidden = !pop.hidden;
  });
  pop.addEventListener("click", (e) => e.stopPropagation());
  document.addEventListener("click", () => { pop.hidden = true; });
  apply();
})();

