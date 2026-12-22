// Deck tools (⚙): export the whole setup as a zip; import merges a deck
// export (existing installs are never overwritten). A modal, like Import and
// Logs — no floating menu over the cards.
$("#btn-gear").addEventListener("click", () => openSettings("general"));
// The reachability item doubles as a status light: the value text reads
// green while the dashboard is shared on the Wi-Fi, muted while it is
// limited to this computer. Re-read after every toggle so the light never lies.
function updateLanMenuItem(cur) {
  const val = $("#lan-mode-val");
  val.textContent = cur.dashboardLoopback ? "This computer only" : "Shared on the Wi-Fi";
  val.classList.toggle("on", !cur.dashboardLoopback);
}
function updateAppsVisibilityItem(cur) {
  const val = $("#apps-vis-val");
  val.textContent = cur.hideAppsInventory ? "This computer only" : "Visible on the Wi-Fi";
  val.classList.toggle("on", !cur.hideAppsInventory);
}
// Launch-at-login item doubles as a status light, like the reachability one.
function updateLoginItem(cur) {
  const val = $("#login-val");
  val.textContent = cur.launchAtLogin ? "On" : "Off";
  val.classList.toggle("on", cur.launchAtLogin);
}
async function refreshLoginItem() {
  try { updateLoginItem(await api("/api/launcher-settings")); } catch { /* older launcher */ }
}
$("#menu-launch-login").addEventListener("click", async () => {
  try {
    const cur = await api("/api/launcher-settings");
    const next = !cur.launchAtLogin;
    const res = await api("/api/launcher-settings", { launchAtLogin: next });
    toast(res.note || res.error || "", res.ok ? "ok" : "err");
    if (res.settings) updateLoginItem(res.settings);
  } catch (e) { toast(`Could not change it: ${e}`, "err"); }
});
// Menu bar companion item doubles as a status light, like the others. The
// launcher's GET never echoes trayIcon when it is absent — absent means on.
function updateTrayItem(cur) {
  const val = $("#tray-val");
  const on = cur.trayIcon === undefined ? true : !!cur.trayIcon;
  val.textContent = on ? "On" : "Off";
  val.classList.toggle("on", on);
}
async function refreshTrayItem() {
  try { updateTrayItem(await api("/api/launcher-settings")); } catch { /* older launcher */ }
}
$("#menu-tray-icon").addEventListener("click", async () => {
  try {
    const cur = await api("/api/launcher-settings");
    const next = cur.trayIcon === undefined ? false : !cur.trayIcon;
    const res = await api("/api/launcher-settings", { trayIcon: next });
    toast(res.note || res.error || "", res.ok ? "ok" : "err");
    if (res.settings) updateTrayItem(res.settings);
  } catch (e) { toast(`Could not change it: ${e}`, "err"); }
});
$("#menu-update-apps").addEventListener("click", () => { closeSettings(); updateAllFromOrigin(); });
// Removed payload apps: shown only when this machine uninstalled some. The
// record lives in the data dir and survives launcher updates; restoring
// clears it and unpacks the copy the executable already carries. Forgetting
// (per app, never in bulk) stops offering a removal back — the record itself
// stays for payload apps, so the app stays off the deck.
let removedShelf = { apps: [], forgotten: [] };
async function refreshRemovedApps() {
  const btn = $("#menu-restore-apps"), hint = $("#menu-restore-apps-hint");
  const fbtn = $("#menu-forgotten-apps"), fhint = $("#menu-forgotten-apps-hint");
  removedShelf = { apps: [], forgotten: [] };
  try { removedShelf = await api("/api/apps/removed"); } catch { /* older launcher */ }
  const list = removedShelf.apps || [];
  const flist = removedShelf.forgotten || [];
  const n = list.length, fn = flist.length;
  btn.style.display = n ? "" : "none";
  hint.style.display = n ? "" : "none";
  fbtn.style.display = fn ? "" : "none";
  fhint.style.display = fn ? "" : "none";
  if (n) { const t = document.getElementById("menu-restore-apps-t"); if (t) t.textContent = `Restore removed apps (${n})…`; }
  if (fn) { const t = document.getElementById("menu-forgotten-apps-t"); if (t) t.textContent = `Forgotten apps (${fn})…`; }
}
function openRemovedShelf() { renderRemovedShelf(); $("#removed-overlay").classList.add("show"); }
function removedRowHtml(a, isForgotten) {
  const name = escapeHtml(a.name || a.id);
  const forget = isForgotten ? "" : ` <button class="btn-ghost" data-act="forget" title="Keep it uninstalled — stop offering it here">Forget</button>`;
  return `<div class="removed-row" data-id="${escapeHtml(a.id)}"><span class="removed-name" title="${escapeHtml(a.id)}">${name}</span><button class="btn-ghost" data-act="restore">${svg("history", 14)} Restore</button>${forget}</div>`;
}
function renderRemovedShelf() {
  const list = removedShelf.apps || [], flist = removedShelf.forgotten || [];
  $("#removed-list").innerHTML = list.map((a) => removedRowHtml(a, false)).join("") || `<p class="muted">Nothing removed.</p>`;
  $("#forgotten-section").hidden = !flist.length;
  $("#forgotten-list").innerHTML = flist.map((a) => removedRowHtml(a, true)).join("");
}
async function removedShelfAction(act, id) {
  try {
    const res = await api(`/api/apps/${act}`, { ids: [id] });
    toast(res.note || res.error || act, res.ok ? "ok" : "err");
    if (res.ok) {
      await refreshRemovedApps();
      renderRemovedShelf();
      if (act === "restore") await refresh();
    }
  } catch (e) { toast(`Launcher unreachable: ${e}`, "err"); }
}
$("#menu-restore-apps").addEventListener("click", openRemovedShelf);
$("#menu-forgotten-apps").addEventListener("click", openRemovedShelf);
$("#removed-close").addEventListener("click", () => $("#removed-overlay").classList.remove("show"));
$("#removed-close2").addEventListener("click", () => $("#removed-overlay").classList.remove("show"));
$("#removed-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#removed-overlay").classList.remove("show"); });
$("#removed-list").addEventListener("click", (e) => {
  const act = e.target.closest("button[data-act]")?.dataset.act, row = e.target.closest(".removed-row");
  if (act && row) removedShelfAction(act, row.dataset.id);
});
$("#forgotten-list").addEventListener("click", (e) => {
  const act = e.target.closest("button[data-act]")?.dataset.act, row = e.target.closest(".removed-row");
  if (act && row) removedShelfAction(act, row.dataset.id);
});
$("#removed-restore-all").addEventListener("click", async () => {
  try {
    const res = await api("/api/apps/restore", { all: true });
    toast(res.note || res.error || "restored", res.ok ? "ok" : "err");
    if (res.ok) { await refreshRemovedApps(); renderRemovedShelf(); await refresh(); }
  } catch (e) { toast(`Launcher unreachable: ${e}`, "err"); }
});

$("#menu-apps-visibility").addEventListener("click", async () => {
  let cur = { hideAppsInventory: false };
  try { cur = await api("/api/launcher-settings"); } catch { /* launcher answers below anyway */ }
  const next = !cur.hideAppsInventory;
  const ask = next
    ? "Limit the app list to this computer?\n\nDevices on the Wi-Fi will no longer be able to read which apps this deck runs (the dashboard itself keeps working; cross-port tools like Wi-Fi Guard lose the list from other devices)."
    : "Let the Wi-Fi read the app list again?\n\nAny device on this network will be able to see which apps this deck runs (names and ports only — no logs).";
  if (!(await uiConfirm(ask, { title: "App list on network", okText: "Confirm" }))) return;
  try {
    const res = await api("/api/launcher-settings", { hideAppsInventory: next });
    toast(res.note || res.error || "saved", res.ok ? "ok" : "err");
    if (res.ok) updateAppsVisibilityItem({ hideAppsInventory: next });
  } catch (e) { toast(`Launcher unreachable: ${e}`, "err"); }
});
api("/api/launcher-settings").then((cur) => { updateLanMenuItem(cur); updateAppsVisibilityItem(cur); }).catch(() => { /* light stays default until the first toggle */ });
$("#menu-lan-mode").addEventListener("click", async () => {
  let cur = { dashboardLoopback: true };
  try { cur = await api("/api/launcher-settings"); } catch { /* launcher answers below anyway */ }
  const next = !cur.dashboardLoopback;
  const ask = next
    ? "Limit the dashboard to this computer?\n\nFrom the Wi-Fi, the app list and app LOGS will no longer be visible — shared apps keep their own addresses and stay reachable."
    : "Make the dashboard reachable from the Wi-Fi?\n\nAnyone on this network will be able to see the app list, start/stop apps, and read app logs (restart AppDeck to apply if it started on 127.0.0.1).";
  if (!(await uiConfirm(ask, { title: "Dashboard reachability", okText: "Confirm" }))) return;
  try {
    const res = await api("/api/launcher-settings", { dashboardLoopback: next });
    toast(res.note || res.error || "saved", res.ok ? "ok" : "err");
    if (res.ok) updateLanMenuItem({ dashboardLoopback: next });
  } catch (e) { toast(`Launcher unreachable: ${e}`, "err"); }
});
$("#deck-close").addEventListener("click", () => $("#deck-overlay").classList.remove("show"));
$("#deck-overlay").addEventListener("click", (e) => {
  if (e.target === e.currentTarget) $("#deck-close").click();
});
$("#menu-deck-export").addEventListener("click", () => {
  $("#deck-overlay").classList.remove("show");
  toast("Packing your deck…");
  location.href = "/api/deck/export";
});
$("#menu-deck-import").addEventListener("click", () => {
  $("#deck-overlay").classList.remove("show");
  $("#deck-import-file").click();
});
{
  const di = document.createElement("input");
  di.type = "file";
  di.accept = ".zip";
  di.style.display = "none";
  di.addEventListener("change", async () => {
    const f = di.files[0];
    di.value = "";
    if (!f) return;
    toast(`Importing deck ${f.name}…`);
    busy.add("__deck__");
    try {
      const res = await fetch("/api/deck/import", { method: "POST", body: f });
      const out = await res.json();
      if (out.ok) toast(`Deck imported — ${out.applied} file(s) added, ${out.skipped} already present`, "ok");
      else toast(out.error || "Deck import failed", "err");
    } catch (err) { toast(`Deck import failed: ${err}`, "err"); }
    busy.delete("__deck__");
    await refresh();
  });
  document.body.appendChild(di);
}

// Windows/tabs this dashboard opened, per app id, so Stop / Stop All can
// close them along with the app's server. (Tabs the launcher sent to the
// default browser — browser mode from the native window — live in another
// browser process and cannot be closed from here.)
const openWins = {};

// In-window tabs: each opened app gets an iframe plus a chip in the stage's
// tab bar. Closing a tab closes only the view — the app keeps running until
// Stop / Stop All, mirroring the separate-window behavior.
const openTabs = [];
let activeTabId = null;
// Set by the tab drag below so the click that ends a drag doesn't also
// switch tabs (same pattern as pillDragged on the floating pill).
let apptabDragged = false;

function closeAppWindow(id) {
  const w = openWins[id];
  if (w) {
    delete openWins[id];
    try { w.close(); } catch { /* browser refused — leave the tab */ }
  }
  closeAppTab(id);
}

function openApp(app) {
  if (openMode === "intab") { openInWindowTab(app); return; }
  if (openMode === "browser") {
    // Only the page inside the launcher's own window (PC loopback) has no
    // tabs — hand the URL to the default browser instead. Phones/dashboards
    // opened over Wi-Fi just open a normal tab locally.
    const onPC = location.hostname === "127.0.0.1" || location.hostname === "[::1]";
    if (hostWindow === "native" && onPC) {
      // Default browser: untrackable from here; launcher-hosted apps close
      // such tabs themselves via the injected watchdog once stopped.
      api("/api/open", { url: app.url }).catch(() => window.open(app.url, "_blank"));
      return;
    }
    openWins[app.id] = window.open(app.url, "_blank");
    return;
  }
  // No "noopener" on purpose: keeping the opener reference is what lets
  // Stop / Stop All close this window later.
  openWins[app.id] = window.open(app.url, "_blank", "width=1280,height=880");
}

function openInWindowTab(app) {
  let t = openTabs.find(t => t.id === app.id);
  if (!t) {
    t = { id: app.id, name: app.name, icon: app.icon, url: app.url };
    openTabs.push(t);
    const frame = document.createElement("iframe");
    frame.id = "apptab-frame-" + t.id;
    // Same-origin embed: WebKit blank-frames cross-origin apps (XFO/COEP
    // servers, storage- and service-worker-denied third-party frames), so
    // the tab loads the app through /embed/<id>/ on this origin. The token
    // busts WebKit's HTTP cache per page load: a launcher update that
    // changes embed headers must never be shadowed by a cached copy of the
    // old response (a 304 revalidation keeps stale headers alive forever).
    // Open-in-browser keeps the app's real URL — that path needs no shim.
    frame.src = "/embed/" + encodeURIComponent(app.id) + "/?_deck=" + Math.random().toString(36).slice(2);
    frame.title = t.name;
    $("#apptab-frames").appendChild(frame);
  }
  activeTabId = t.id;
  renderApptabs();
}

function closeAppTab(id) {
  const i = openTabs.findIndex(t => t.id === id);
  if (i < 0) return;
  openTabs.splice(i, 1);
  const f = document.getElementById("apptab-frame-" + id);
  if (f) f.remove();
  if (activeTabId === id) activeTabId = openTabs.length ? openTabs[openTabs.length - 1].id : null;
  renderApptabs();
}

function renderApptabs() {
  // The tab bar is persistent: "⌂ Dashboard" is its first tab, open app tabs
  // sit beside it in the dragged order — switching works from both the
  // dashboard and the stage.
  const bar = $("#apptab-bar");
  bar.hidden = openTabs.length === 0;
  document.body.classList.toggle("tabbed", openTabs.length > 0);
  var pillEl = $("#apptab-pill");
  if (pillEl) pillEl.hidden = true; // superseded by the persistent bar
  const showStage = openTabs.length > 0 && activeTabId !== null;
  $("#apptab-stage").hidden = !showStage;
  if (!openTabs.length) return;
  const list = $("#apptab-list");
  list.innerHTML =
    '<button class="apptab ' + (activeTabId === null ? "active" : "") + '" data-tab="dashboard" title="AppDeck dashboard — double-click to reload">⌂ Dashboard</button>' +
    orderedOpenTabs().map(t => `
    <button class="apptab ${t.id === activeTabId ? "active" : ""}" data-tab="${t.id}" title="${escapeHtml(t.name)} — double-click to reload">
      <span>${iconArt(apps.find(a => a.id === t.id) || t)}</span><span class="name">${escapeHtml(t.name)}</span><span class="x" data-tabclose="${t.id}" title="Close tab">✕</span>
    </button>`).join("");
  list.querySelectorAll(".apptab").forEach(el => {
    el.addEventListener("click", (e) => {
      if (e.target.closest("[data-tabclose]")) return;
      if (apptabDragged) { apptabDragged = false; return; } // a drag must not count as a click
      activeTabId = el.dataset.tab === "dashboard" ? null : el.dataset.tab;
      renderApptabs();
    });
    el.addEventListener("dblclick", (e) => {
      if (e.target.closest("[data-tabclose]")) return;
      if (el.dataset.tab === "dashboard") { location.reload(); return; }
      const f = document.getElementById("apptab-frame-" + el.dataset.tab);
      if (f) { f.src = f.src; toast(el.dataset.tab + " page reloaded", "ok"); }
    });
  });
  list.querySelectorAll("[data-tabclose]").forEach(el => {
    el.addEventListener("click", (e) => { e.stopPropagation(); closeAppTab(el.dataset.tabclose); });
  });
  document.querySelectorAll("#apptab-frames iframe").forEach(f => {
    f.style.display = f.id === "apptab-frame-" + activeTabId ? "" : "none";
  });
  // Switching to a tab scrolled out of the bar must reveal it, not leave
  // the user staring at whichever chips happen to be in view.
  const act = list.querySelector(".apptab.active");
  if (act) act.scrollIntoView({ block: "nearest", inline: "nearest" });
}

// Dragged tab order, saved per browser (same store pattern as the pill
// position). Ids of tabs that are no longer open are ignored; tabs opened
// after the last drag keep their open order behind the saved ones.
function savedTabOrder() {
  try {
    const v = JSON.parse(localStorage.getItem("launcher.apptabOrder") || "[]");
    return Array.isArray(v) ? v.filter(x => typeof x === "string") : [];
  } catch { return []; }
}

function orderedOpenTabs() {
  const byId = new Map(openTabs.map(t => [t.id, t]));
  const saved = savedTabOrder().map(id => byId.get(id)).filter(Boolean);
  return saved.concat(openTabs.filter(t => !saved.includes(t)));
}

// Drag app tabs sideways to reorder them, or drag vertically out of the bar
// to tear off into a standalone window; Dashboard stays pinned first.
// Pointer events (like the pill drag above) rather than HTML5 drag-and-drop,
// so it behaves the same in the native window; mouse only — touch keeps
// tap-to-switch and the bar's horizontal scroll.
(() => {
  const list = $("#apptab-list");
  if (!list) return;
  let drag = null;

  const tabButtons = () =>
    Array.from(list.querySelectorAll('.apptab[data-tab]:not([data-tab="dashboard"])'));

  list.addEventListener("pointerdown", (e) => {
    const btn = e.target.closest('.apptab[data-tab]');
    // the close ✕ is a click affordance, never a drag handle: arming the
    // drag here would pointer-capture the chip and retarget the click away
    // from the ✕'s own handler, so the tab would switch instead of close
    if (!btn || e.target.closest("[data-tabclose]")) return;
    if (e.button !== 0 || e.pointerType !== "mouse" || btn.dataset.tab === "dashboard") return;
    drag = { id: btn.dataset.tab, btn, sx: e.clientX, sy: e.clientY, moved: false, detach: false };
    try { btn.setPointerCapture(e.pointerId); } catch { /* synthetic pointer — fine without capture */ }
  });

  list.addEventListener("pointermove", (e) => {
    if (!drag) return;
    if (!drag.moved && Math.hypot(e.clientX - drag.sx, e.clientY - drag.sy) < 5) return;
    drag.moved = true;
    drag.btn.classList.add("dragging");
    const barRect = $("#apptab-bar").getBoundingClientRect();
    const out = e.clientY > barRect.bottom + 24 || e.clientY < barRect.top - 24 ||
                e.clientX < -10 || e.clientX > innerWidth + 10;
    drag.detach = out;
    drag.btn.classList.toggle("detaching", out);
    if (out) return;
    // swap with whichever neighbour the pointer has crossed
    for (const b of tabButtons()) {
      if (b === drag.btn) continue;
      const r = b.getBoundingClientRect();
      if (e.clientX < r.left || e.clientX > r.right) continue;
      if (b.compareDocumentPosition(drag.btn) & Node.DOCUMENT_POSITION_FOLLOWING) {
        list.insertBefore(drag.btn, b); // dragged sits after b: moving left
      } else {
        list.insertBefore(drag.btn, b.nextSibling); // dragged before b: moving right
      }
      break;
    }
  });

  const finish = (e) => {
    if (!drag) return;
    const { id, moved, detach, btn } = drag;
    btn.classList.remove("dragging", "detaching");
    drag = null;
    if (!moved) return;
    if (detach && e.type === "pointerup") {
      const app = apps.find(a => a.id === id) || openTabs.find(t => t.id === id);
      closeAppTab(id);
      if (app && app.url) {
        openWins[app.id] = window.open(app.url, "_blank", "width=1280,height=880,left=1,top=1");
      }
      apptabDragged = true;
      setTimeout(() => { apptabDragged = false; }, 0);
      return;
    }
    // persist and sync the model so future renders keep the dragged order
    const order = tabButtons().map(b => b.dataset.tab);
    try { localStorage.setItem("launcher.apptabOrder", JSON.stringify(order)); } catch {}
    const byId = new Map(openTabs.map(t => [t.id, t]));
    openTabs.length = 0;
    order.forEach(tid => { const t = byId.get(tid); if (t) openTabs.push(t); });
    renderApptabs();
    apptabDragged = true;
    // the re-render detaches the dragged chip, so the gesture's trailing
    // click usually never fires; expire the flag so a later genuine click
    // (e.g. keyboard Enter, which has no pointerdown to reset it) isn't eaten
    setTimeout(() => { apptabDragged = false; }, 0);
  };
  list.addEventListener("pointerup", finish);
  list.addEventListener("pointercancel", finish);
})();

// Native popup dock-in bridge: dragging a popped-out app window onto the
// main window's top bar highlights the drop target and docks it back as a tab.
window.__appdeckDockHighlight = (on) => {
  $("#apptab-bar")?.classList.toggle("dock-target", !!on);
  document.querySelector("header")?.classList.toggle("dock-target", !!on);
};
window.__appdeckDockURL = (rawUrl) => {
  if (!rawUrl) return;
  let origin = "";
  try { origin = new URL(rawUrl).origin; } catch {}
  const app = apps.find(a => {
    if (!a.url) return false;
    if (origin) {
      try { if (new URL(a.url).origin === origin) return true; } catch {}
    }
    return rawUrl.startsWith(a.url);
  });
  if (!app) return;
  delete openWins[app.id];
  openInWindowTab(app);
};

// Focus/open an app tab when a background app notification asks AppDeck to
// bring that app to the front (e.g. clicking a wHawk desktop alert).
(() => {
  if (typeof EventSource === "undefined") return;
  const es = new EventSource("/api/bus/events?topics=deck/ui");
  es.onmessage = (ev) => {
    try {
      const msg = JSON.parse(ev.data);
      if (msg.type !== "open-tab" || !msg.data?.id) return;
      const app = apps.find(a => a.id === msg.data.id) || openTabs.find(t => t.id === msg.data.id);
      if (app) openInWindowTab(app);
    } catch {}
  };
})();

// Drag the pill anywhere and it stays there (saved per browser). A plain
// click still returns to the open tabs; double-click resets the position.
let pillDragged = false;
(() => {
  const pill = $("#apptab-pill");
  const clamp = (x, y) => [
    Math.min(Math.max(0, x), innerWidth - pill.offsetWidth),
    Math.min(Math.max(0, y), innerHeight - pill.offsetHeight),
  ];
  try {
    const pos = JSON.parse(localStorage.getItem("launcher.tabPill") || "null");
    if (pos && Number.isFinite(pos.x) && Number.isFinite(pos.y)) {
      const [x, y] = clamp(pos.x, pos.y);
      pill.style.left = x + "px";
      pill.style.top = y + "px";
      pill.style.right = "auto";
      pill.style.bottom = "auto";
    }
  } catch {}
  let drag = null;
  pill.addEventListener("pointerdown", (e) => {
    if (e.button !== 0) return;
    const r = pill.getBoundingClientRect();
    drag = { dx: e.clientX - r.left, dy: e.clientY - r.top, sx: e.clientX, sy: e.clientY, moved: false };
    pill.setPointerCapture(e.pointerId);
  });
  pill.addEventListener("pointermove", (e) => {
    if (!drag) return;
    if (!drag.moved && Math.hypot(e.clientX - drag.sx, e.clientY - drag.sy) < 5) return;
    drag.moved = true;
    pill.style.cursor = "grabbing";
    const [x, y] = clamp(e.clientX - drag.dx, e.clientY - drag.dy);
    pill.style.left = x + "px";
    pill.style.top = y + "px";
    pill.style.right = "auto";
    pill.style.bottom = "auto";
  });
  const finish = () => {
    if (!drag) return;
    pillDragged = drag.moved;
    pill.style.cursor = "";
    if (drag.moved) {
      try {
        localStorage.setItem("launcher.tabPill", JSON.stringify({
          x: parseFloat(pill.style.left) || 0, y: parseFloat(pill.style.top) || 0,
        }));
      } catch {}
    }
    drag = null;
  };
  pill.addEventListener("pointerup", finish);
  pill.addEventListener("pointercancel", finish);
  pill.addEventListener("dblclick", () => {
    try { localStorage.removeItem("launcher.tabPill"); } catch {}
    pill.style.left = pill.style.top = pill.style.right = pill.style.bottom = "";
  });
})();

$("#apptab-pill").addEventListener("click", () => {
  if (pillDragged) { pillDragged = false; return; } // a drag must not count as a click
  activeTabId = openTabs.length ? openTabs[openTabs.length - 1].id : null;
  renderApptabs();
});

$("#btn-start-all").addEventListener("click", async () => {
  toast("Starting all stopped apps…");
  await api("/api/all/start", {});
  await refresh();
  toast("Start All done", "ok");
});
$("#btn-stop-all").addEventListener("click", async () => {
  toast("Stopping all running apps…");
  await api("/api/all/stop", {});
  await refresh();
  // Close the windows/tabs of everything that is no longer running.
  apps.forEach(a => { if (!a.running) closeAppWindow(a.id); });
  toast("Stop All done", "ok");
});

// Quit: stops the apps the launcher started, then the launcher exits. The
// launcher window closes with it in window mode.
$("#btn-quit").addEventListener("click", async () => {
  // The launcher's own WKWebView window shows no JS confirm() dialogs (no
  // JS UIDelegate is implemented), so confirm() would silently return false
  // and the button would do nothing; browser/app-window hosts keep the
  // confirmation.
  if (!(await uiConfirm("Quit the launcher?\n\nApps it started will be stopped.", { title: "Quit AppDeck", okText: "Quit", danger: true }))) return;
  // Best effort: close the app windows/tabs this page opened before quitting.
  Object.keys(openWins).forEach(closeAppWindow);
  openTabs.slice().forEach(t => closeAppTab(t.id));
  try { await api("/api/shutdown", {}); } catch { /* already gone */ }
  toast("Launcher stopping…", "ok");
  setTimeout(() => window.close(), 600);
});

// One-time firewall fix: adds allow-rules for the launcher + every network
// app through a single Windows admin prompt, so individual apps stop asking.
$("#btn-firewall").addEventListener("click", async () => {
  toast("Approve the admin prompt to whitelist every app at once…");
  try {
    const res = await api("/api/firewall", {});
    if (res.ok) toast(res.note || "Done — apps will stop asking for network permission", "ok");
    else toast(res.error || "Could not start the firewall fix", "err");
  } catch (e) {
    toast(`Launcher unreachable: ${e}`, "err");
  }
});

// Window-mode keepalive: an open dashboard holds the launcher alive; closing
// the last one (pagehide) fires a bye beacon so the launcher shuts down.
setInterval(() => { fetch("/api/heartbeat", { method: "POST" }).catch(() => {}); }, 4000);
addEventListener("pagehide", () => {
  navigator.sendBeacon?.("/api/heartbeat?bye=1");
});

// ---- per-app storage (💾 card action, between privilege and datafolder) ----
// Local (default), Data only, or Whole app onto a named location. The
// backend swaps the canonical path to a link; this dialog reports the live
// sizes (so the right choice is obvious) and posts the user's pick.
let storageApp = null;
const fmtMB = (n) => !n ? "0" : n >= 1024 ** 3 ? (n / 1024 ** 3).toFixed(1) + " GB"
  : n >= 1024 ** 2 ? Math.round(n / 1024 ** 2) + " MB" : Math.max(1, Math.round(n / 1024)) + " KB";
async function openStorage(a) {
  storageApp = a;
  $("#app-storage-title").innerHTML = `${svg("disk", 16)} Storage — ${iconArt(a)} ${escapeHtml(a.name)}`;
  openPage("app-storage-overlay");
  await refreshStorage();
}
async function refreshStorage() {
  const body = $("#app-storage-body");
  body.innerHTML = `<p class="muted">Reading sizes…</p>`;
  try {
    renderStorage(await api(`/api/appstorage?id=${encodeURIComponent(storageApp.id)}`));
  } catch (e) {
    body.innerHTML = `<p class="muted">Could not read storage info: ${e}</p>`;
  }
}
function renderStorage(st) {
  const ext = st.mode && st.mode !== "local";
  const haveLocs = st.locations && st.locations.length;
  const locOpts = (haveLocs ? st.locations : []).map(l =>
    `<option value="${escapeHtml(l.name)}" ${l.name === st.location ? "selected" : ""}>${escapeHtml(l.name)} — ${escapeHtml(l.path)}</option>`).join("");
  const radio = (v, lab, sub, dis) =>
    `<label class="chk" style="align-items:flex-start;gap:8px"><input type="radio" name="st-mode" value="${v}" ${dis ? "disabled" : ""}>` +
    `<span><b>${lab}</b><br><span class="muted" style="font-size:12px">${sub}</span></span></label>`;
  $("#app-storage-body").innerHTML = `
    <p class="muted">Now: <b>${ext ? escapeHtml(st.location) : "local disk"}</b> · program folder ${fmtMB(st.programBytes)} · app data ${fmtMB(st.dataBytes)} · the app log always stays local.</p>
    ${radio("local", "Local (default)", "everything on this disk")}
    ${radio("data", "Data only → chosen location", "the binary stays local; the app's data dir (APPDECK_DATA) moves", !haveLocs)}
    ${radio("app", "Whole app → chosen location", "program folder + data move; the drive must be connected to start the app", !haveLocs)}
    ${haveLocs
      ? `<select id="st-loc" class="modal-input" style="width:100%" aria-label="Location">${locOpts}</select>`
      : `<p class="muted">No locations yet — add one below (an external drive, another volume).</p>`}
    <div class="preview-bar">
      <button class="btn-primary" id="st-go"><span data-ic="disk" data-ics="14"></span> Apply</button>
      ${ext ? `<button class="btn-ghost" id="st-reset" title="Move everything back to this disk (the external copy stays on its drive)"><span data-ic="retry" data-ics="14"></span> Reset to local</button>` : ""}
      ${st.savedCopies && st.savedCopies.length ? `<button class="btn-ghost" id="st-cleanup" title="Delete the kept copies of the previous placement"><span data-ic="trash" data-ics="14"></span> Saved copies (${st.savedCopies.length})</button>` : ""}
    </div>
    <hr>
    <label>Add a location — a short name and its folder (mount the drive first)
      <span style="display:flex;gap:8px">
        <input id="st-newname" class="modal-input" placeholder="T7" style="flex:1">
        <input id="st-newpath" class="modal-input" placeholder="/Volumes/T7/…" style="flex:2">
        <button class="btn-ghost" id="st-addloc">Add</button>
      </span>
    </label>`;
  document.querySelector(`input[name=st-mode][value=${ext ? st.mode : "local"}]`)?.click();
  const storageOp = async (payload, what) => {
    try {
      const res = await api("/api/appstorage", Object.assign({ id: storageApp.id }, payload));
      toast(res.note || res.error || what, res.ok ? "ok" : "err");
      if (res.ok) await refreshStorage();
    } catch (e) { toast(`${what} failed: ${e}`, "err"); }
  };
  $("#st-go").addEventListener("click", () => {
    const picked = document.querySelector("input[name=st-mode]:checked");
    if (!picked) return;
    if (picked.value !== "local" && !$("#st-loc")) { toast("Add a location first", "err"); return; }
    storageOp({ op: "move", mode: picked.value, location: $("#st-loc") ? $("#st-loc").value : "" }, "Move");
  });
  $("#st-reset")?.addEventListener("click", () => storageOp({ op: "reset" }, "Reset"));
  $("#st-cleanup")?.addEventListener("click", async () => {
    if (await uiConfirm("Delete the saved copies of this app's previous placement?", { title: "Cleanup", okText: "Delete", danger: true }))
      storageOp({ op: "cleanup" }, "Cleanup");
  });
  $("#st-addloc").addEventListener("click", async () => {
    try {
      const res = await api("/api/appstorage", { op: "location", name: $("#st-newname").value, path: $("#st-newpath").value });
      toast(res.note || res.error || "", res.ok ? "ok" : "err");
      if (res.ok) await refreshStorage();
    } catch (e) { toast(`Adding the location failed: ${e}`, "err"); }
  });
}
$("#app-storage-close").addEventListener("click", () => $("#app-storage-overlay").classList.remove("show"));
$("#app-storage-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#app-storage-close").click(); });

let logLines = [];             // the raw tail, kept for the filter
let logFollow = true;          // autoscroll only while the user is at the bottom anyway
function openLogs(app) {
  logApp = app.id;
  $("#log-filter").value = "";
  $("#log-title").innerHTML = `${iconArt(app)} ${escapeHtml(app.name)} — log`;
  openPage("overlay");
  loadLog();
}
async function loadLog() {
  if (!logApp) return;
  try {
    const res = await api(`/api/logs?id=${logApp}`);
    logLines = res.lines || [];
    renderLog();
  } catch { /* launcher restarted */ }
}
function renderLog() {
  const pre = $("#log-body");
  const q = $("#log-filter").value.trim().toLowerCase();
  const lines = q ? logLines.filter(l => l.toLowerCase().includes(q)) : logLines;
  // Follow only when the reader was at the bottom — scrolling up to read
  // history must not be yanked back down by the 2 s refresh.
  const atBottom = pre.scrollHeight - pre.scrollTop - pre.clientHeight < 40;
  pre.textContent = lines.length ? lines.join("\n")
    : (q ? "(no lines match the filter)" : "(no log output yet)");
  if (logFollow && atBottom) pre.scrollTop = pre.scrollHeight;
}
$("#log-filter").addEventListener("input", renderLog);
$("#log-wrap").addEventListener("click", (e) => {
  $("#log-body").classList.toggle("nowrap");
  e.currentTarget.classList.toggle("on");
});
$("#log-follow").addEventListener("click", (e) => {
  logFollow = !logFollow;
  e.currentTarget.classList.toggle("on", logFollow);
  if (logFollow) $("#log-body").scrollTop = $("#log-body").scrollHeight;
});
$("#log-copy").addEventListener("click", async () => {
  try {
    await navigator.clipboard.writeText(logLines.join("\n"));
    toast("Log copied to the clipboard", "ok");
  } catch { toast("Copy failed — the browser blocked clipboard access", "err"); }
});
$("#log-close").addEventListener("click", () => { logApp = null; $("#overlay").classList.remove("show"); });
$("#overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#log-close").click(); });

/* ---------- batch uninstall (select mode) ---------- */
let selectMode = false;
const batchSelected = new Set();

$("#btn-select-mode").addEventListener("click", () => {
  selectMode = !selectMode;
  document.body.classList.toggle("select-mode", selectMode);
  $("#btn-select-mode").innerHTML = selectMode ? svg("close") + " Exit select" : svg("check") + " Select";
  if (!selectMode) batchSelected.clear();
  renderSidebar();
  syncBatchUI();
});

document.addEventListener("change", (e) => {
  const cb = e.target.closest("input[data-batch]");
  if (!cb) return;
  if (cb.checked) batchSelected.add(cb.dataset.batch); else batchSelected.delete(cb.dataset.batch);
  syncBatchUI();
});

function syncBatchUI() {
  const bar = $("#batch-bar");
  const n = batchSelected.size;
  // The bar mirrors select mode itself: out the moment Select is clicked,
  // gone the moment it exits — not tied to whether anything is checked yet.
  bar.hidden = !selectMode;
  $("#batch-count").textContent = n === 0 ? "Select apps to uninstall" : n === 1 ? "1 app selected" : `${n} apps selected`;
  $("#batch-uninstall").disabled = n === 0;
}

function exitSelectMode() {
  selectMode = false;
  document.body.classList.remove("select-mode");
  $("#btn-select-mode").innerHTML = svg("check") + " Select";
  batchSelected.clear();
  renderSidebar();
  syncBatchUI();
}
$("#batch-cancel").addEventListener("click", exitSelectMode);

$("#batch-uninstall").addEventListener("click", () => {
  if (!batchSelected.size) return;
  $("#batch-list").innerHTML = [...batchSelected].map((id) => {
    const a = apps.find((x) => x.id === id);
    return `<div class="batch-row"><span>${a ? escapeHtml(a.name) : escapeHtml(id)}</span>
      <span class="muted">${a && a.running ? "running — will be stopped first" : "stopped"}</span></div>`;
  }).join("");
  $("#batch-data-modal").checked = false;
  $("#batch-overlay").classList.add("show");
});
$("#batch-close").addEventListener("click", () => $("#batch-overlay").classList.remove("show"));
$("#batch-cancel2").addEventListener("click", () => $("#batch-overlay").classList.remove("show"));
$("#batch-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#batch-overlay").classList.remove("show"); });
$("#batch-go").addEventListener("click", async () => {
  const removeData = $("#batch-data-modal").checked;
  $("#batch-overlay").classList.remove("show");
  const ids = [...batchSelected];
  try {
    const res = await api("/api/uninstall/batch", { ids, removeData });
    const skipped = (res.results || []).filter((r) => !r.ok);
    const firstErr = skipped[0] ? ` — ${skipped[0].name || skipped[0].id}: ${skipped[0].error}` : "";
    toast(`Uninstalled ${res.uninstalled} app${res.uninstalled === 1 ? "" : "s"}${skipped.length ? ` · ${skipped.length} skipped${firstErr}` : ""}`,
      skipped.length ? "err" : "ok");
    exitSelectMode();
    refresh();
  } catch (e) { toast("Batch uninstall failed: " + e.message, "err"); }
});

refresh();

// The tray's "Search apps…" item opens the dashboard with #palette: the
// quick switcher auto-opens (and the hash is cleaned so a reload doesn't
// re-pop it).
if (location.hash === "#palette") {
  history.replaceState(null, "", location.pathname + location.search);
  setTimeout(openPalette, 150);
}

// Guided onboarding runs after the first load knows whether the deck is empty.
setTimeout(maybeOnboardFeatured, 800);

setInterval(() => { if (!busy.size) refresh(); }, POLL_MS);
setInterval(() => { if (logApp && $("#overlay").classList.contains("show")) loadLog(); }, 2000);
