// ---- backgrounds (🖼 header button: packs + brightness/opacity/colors) ----
// Everything previews live: the pack's stylesheet (delivered with the pack
// list) rewrites the injected <style data-background-pack> slot and the
// knobs ride on CSS variables — the page never reloads. Apply persists
// (settings choice in one go); Cancel reverts to the last applied state.
function backgroundSelectHtml(packs) {
  let opts = `<option value="">None — flat theme background</option>`;
  for (const b of packs) opts += `<option value="${escapeHtml(b.name)}" ${b.applied ? "selected" : ""}>${escapeHtml(b.name)}</option>`;
  return opts;
}
let bgPacks = [];
let bgApplied = "";  // pack the launcher injected at page load
let bgPending = "";  // pack currently previewed
let bgSaved = null;  // last applied knob values
let bgConf = { brightnessDark: 100, brightnessLight: 100, opacity: 100, transparency: 0, color1: "", color2: "" };
const bgKeys = ["brightnessDark", "brightnessLight", "opacity", "transparency", "color1", "color2"];
const bgSlot = () => {
  let el = document.querySelector("style[data-background-pack]");
  if (!el) {
    el = document.createElement("style");
    el.setAttribute("data-background-pack", "");
    document.head.appendChild(el);
  }
  return el;
};
function bgApplyLive() {
  const rs = document.documentElement.style;
  rs.setProperty("--bg-opacity", bgConf.opacity / 100);
  rs.setProperty("--bg-brightness-dark", bgConf.brightnessDark / 100);
  rs.setProperty("--bg-brightness-light", bgConf.brightnessLight / 100);
  // Inline style beats the pack stylesheet — custom colors override packs.
  $("#bg-layer").style.background = (bgConf.color1 && bgConf.color2)
    ? `linear-gradient(135deg, ${bgConf.color1}, ${bgConf.color2})` : "";
}
function bgDirty() {
  if (bgPending !== bgApplied) return true;
  if (!bgSaved) return false;
  return bgKeys.some((k) => bgConf[k] !== bgSaved[k]);
}
let bgApplying = false;
function bgRefreshButtons() {
  const dirty = bgDirty();
  $("#background-apply").disabled = !dirty || bgApplying;
  $("#background-cancel").disabled = !dirty || bgApplying;
  $("#background-preview-hint").style.display = dirty ? "" : "none";
  document.querySelectorAll("#background-pack-list [data-bg-preview]").forEach(button => {
    const selected = button.dataset.bgPreview === bgPending;
    button.classList.toggle("btn-primary", selected);
    button.classList.toggle("ghost", !selected);
    button.setAttribute("aria-pressed", String(selected));
    button.textContent = `${selected ? "✓ " : ""}${button.dataset.bgPreview}`;
  });
}
function bgPreviewPack() {
  bgSlot().textContent = (bgPacks.find((p) => p.name === bgPending) || {}).css || "";
}
// One brightness bar for both modes: it edits whichever mode the 🌙/☀️
// toggle is in right now — the label says which.
function bgModeKey() {
  return document.documentElement.dataset.theme === "light" ? "brightnessLight" : "brightnessDark";
}
function bgSyncMode() {
  const key = bgModeKey();
  $("#bg-br-mode").textContent = key === "brightnessLight" ? "light mode" : "dark mode";
  $("#bg-br").value = bgConf[key];
  $("#bg-br-val").textContent = bgConf[key] + "%";
  bgSliderFill($("#bg-br"));
}
document.addEventListener("themechange", bgSyncMode);
function bgConfUi() {
  bgSyncMode();
  $("#bg-op").value = bgConf.opacity;
  $("#bg-op-val").textContent = bgConf.opacity + "%";
  bgSliderFill($("#bg-op"));
  $("#bg-tr").value = bgConf.transparency || 0;
  $("#bg-tr-val").textContent = (bgConf.transparency || 0) + "%";
  bgSliderFill($("#bg-tr"));
  const trOff = !bgWindowBridge;
  $("#bg-tr-row").classList.toggle("bg-knob-off", trOff);
  $("#bg-tr").disabled = trOff;
  if (trOff) $("#bg-tr-hint").textContent = "(native app window only — a browser window cannot go transparent)";
  $("#background-c1").value = bgConf.color1 || "#2a1660";
  $("#background-c2").value = bgConf.color2 || "#a12d64";
  $("#background-colors-off").style.display = (bgConf.color1 && bgConf.color2) ? "" : "none";
}
async function loadBackgrounds() {
  const sel = $("#background-pick");
  const list = $("#background-pack-list");
  try {
    const res = await api("/api/backgrounds");
    bgPacks = res.packs || [];
    if (res.settings) bgConf = { ...bgConf, ...res.settings };
    bgApplied = (bgPacks.find((p) => p.applied) || {}).name || "";
    bgPending = bgApplied;
    bgSaved = { ...bgConf };
    sel.innerHTML = backgroundSelectHtml(bgPacks);
    if (bgPacks.length) {
      // Button strip: preview on click, 🗑 for imported packs.
      list.innerHTML = `<div style="display:flex;flex-wrap:wrap;gap:8px">` + bgPacks.map(b =>
        `<span style="display:inline-flex;gap:6px;align-items:center">` +
        `<button class="btn ${b.applied ? "btn-primary" : "ghost"}" data-bg-preview="${escapeHtml(b.name)}" aria-pressed="${b.applied}" title="Preview ${escapeHtml(b.name)}">${b.applied ? "✓ " : ""}${escapeHtml(b.name)}</button>` +
        (b.builtin ? "" : `<button class="btn-ghost" data-bg-delete="${escapeHtml(b.name)}" title="Delete ${escapeHtml(b.name)}" aria-label="Delete">${svg("trash", 13)}</button>`) +
        `</span>`).join("") + `</div>`;
    } else {
      list.innerHTML = `<p class="muted">No background packs installed.</p>`;
    }
    list.querySelectorAll("[data-bg-preview]").forEach(b => b.addEventListener("click", () => {
      bgPending = b.dataset.bgPreview;
      $("#background-pick").value = bgPending;
      bgPreviewPack(); bgRefreshButtons();
    }));
    list.querySelectorAll("[data-bg-delete]").forEach(b => b.addEventListener("click", async () => {
      if (!(await uiConfirm(`Delete background "${b.dataset.bgDelete}"?`, { title: "Delete background", okText: "Delete", danger: true }))) return;
      const res = await api("/api/backgrounds/delete", { name: b.dataset.bgDelete });
      toast(res.note || res.error || "removed", res.ok ? "ok" : "err");
      if (res.ok) await loadBackgrounds(); // resets the preview to the applied state
    }));
    bgPreviewPack(); bgConfUi(); bgRefreshButtons();
  } catch (e) {
    list.innerHTML = `<p class="muted">Could not load backgrounds: ${e}</p>`;
  }
}
$("#background-pick").addEventListener("change", (e) => {
  bgPending = e.target.value;
  bgPreviewPack(); bgRefreshButtons();
});
// Sliders: fill the accent track up to the thumb, and while one is dragged
// mark #bg-layer .bg-live (transition: none) so the preview tracks the
// thumb 1:1 — no easing lag. Release (change) restores the ease.
function bgSliderFill(el) {
  el.style.setProperty("--fill", ((el.value - el.min) / (el.max - el.min) * 100) + "%");
}
function bgSliderWire(el) {
  el.addEventListener("pointerdown", () => $("#bg-layer").classList.add("bg-live"));
  el.addEventListener("input", () => $("#bg-layer").classList.add("bg-live"));
  el.addEventListener("change", () => $("#bg-layer").classList.remove("bg-live"));
  bgSliderFill(el);
}
$("#bg-br").addEventListener("input", (e) => {
  bgConf[bgModeKey()] = Number(e.target.value);
  $("#bg-br-val").textContent = e.target.value + "%";
  bgSliderFill(e.target); bgApplyLive(); bgRefreshButtons();
});
$("#bg-op").addEventListener("input", (e) => {
  bgConf.opacity = Number(e.target.value);
  $("#bg-op-val").textContent = e.target.value + "%";
  bgSliderFill(e.target); bgApplyLive(); bgRefreshButtons();
});
// Window transparency rides a native bridge: the WKWebView script message
// handler on macOS, a webview2 binding on Windows. The slider pushes every
// drag step through it; browser and --app windows have no such bridge and
// the knob renders disabled (bgConfUi). Declared here, after bgConfUi's
// definition but before first use at dialog-open time.
const bgWindowBridge = (() => {
  try {
    const h = window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.appdeckTransparency;
    if (h) return (pct) => h.postMessage(pct);
  } catch {}
  try {
    if (typeof window.appdeckSetTransparency === "function")
      return (pct) => { try { window.appdeckSetTransparency(pct); } catch {} };
  } catch {}
  return null;
})();
$("#bg-tr").addEventListener("input", (e) => {
  bgConf.transparency = Number(e.target.value);
  $("#bg-tr-val").textContent = e.target.value + "%";
  bgSliderFill(e.target);
  if (bgWindowBridge) bgWindowBridge(bgConf.transparency);
  bgRefreshButtons();
});
bgSliderWire($("#bg-br"));
bgSliderWire($("#bg-op"));
bgSliderWire($("#bg-tr"));
function bgColorsChanged() {
  bgConf.color1 = $("#background-c1").value;
  bgConf.color2 = $("#background-c2").value;
  $("#background-colors-off").style.display = "";
  bgApplyLive(); bgRefreshButtons();
}
$("#background-c1").addEventListener("input", bgColorsChanged);
$("#background-c2").addEventListener("input", bgColorsChanged);
$("#background-colors-off").addEventListener("click", () => {
  bgConf.color1 = ""; bgConf.color2 = "";
  bgConfUi(); bgApplyLive(); bgRefreshButtons();
});
$("#background-apply").addEventListener("click", async () => {
  if (bgApplying) return;
  bgApplying = true;
  bgRefreshButtons();
  try {
    const res = await api("/api/backgrounds/apply", { name: bgPending, settings: bgConf });
    if (!res.ok) { toast(res.error || "Background could not be applied", "err"); return; }
    bgApplied = bgPending;
    bgSaved = { ...bgConf };
    toast(res.note || (bgApplied ? "Background applied" : "Background settings saved"), "ok");
    bgRefreshButtons();
    if (document.getElementById("settings-overlay").classList.contains("show") && settingsSection === "backgrounds") closeSettings();
    else $("#background-close").click();
  } catch (e) { toast(`Apply failed: ${e}`, "err"); }
  finally { bgApplying = false; bgRefreshButtons(); }
});
$("#background-cancel").addEventListener("click", () => {
  if (bgSaved) bgConf = { ...bgSaved };
  bgPending = bgApplied;
  bgApplyLive(); bgPreviewPack(); bgConfUi(); bgRefreshButtons();
  if (bgWindowBridge) bgWindowBridge(bgConf.transparency || 0); // revert the live window blend too
  if (document.getElementById("settings-overlay").classList.contains("show") && settingsSection === "backgrounds") closeSettings();
  else $("#background-close").click();
});
$("#btn-backgrounds").addEventListener("click", () => openSettings("backgrounds"));
$("#background-close").addEventListener("click", () => $("#background-overlay").classList.remove("show"));
$("#background-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#background-close").click(); });

// ---- icon packs (🧩 header button: deck-wide sets + a per-app picker) ----
// iconQuery lets a pack preview ride the normal icon endpoint (?pack=name)
// so the deck shows the candidate artwork live — render() and iconArt()
// build every icon URL through it, and only this section flips the preview.
let iconPackPreview = null; // pack name shown on the deck without applying
let iconPacks = [];
let iconPackChoice = "";
const iconQuery = (id) => `/api/icon?id=${encodeURIComponent(id)}` +
  (iconPackPreview ? `&pack=${encodeURIComponent(iconPackPreview)}` : "");
function iconPackRefreshButtons() {
  const previewing = !!iconPackPreview;
  $("#iconpack-apply").disabled = !(iconPackPreview && iconPackPreview !== iconPackChoice);
  $("#iconpack-apply-name").textContent = iconPackPreview ? `"${iconPackPreview}"` : "";
  $("#iconpack-preview-hint").style.display = previewing ? "" : "none";
}
function iconPackRenderVariants() {
  const box = $("#iconpack-variants");
  const id = $("#iconpack-app").value;
  if (!id) { box.innerHTML = `<span class="muted">pick an app above</span>`; return; }
  const bust = Date.now();
  const tile = (pack, label) => `<button class="btn-ghost" data-ip-one="${escapeHtml(pack)}" title="Give this app the ${escapeHtml(label)} icon" style="padding:6px;line-height:0">` +
    `<img src="/api/icon?id=${encodeURIComponent(id)}${pack ? `&pack=${encodeURIComponent(pack)}` : ""}&t=${bust}" alt="" style="width:40px;height:40px;border-radius:9px;display:block" onerror="this.replaceWith(document.createTextNode('📦'))">` +
    `</button>`;
  let html = tile("original", "original (backed-up)");
  for (const p of iconPacks) html += tile(p.name, `"${p.name}"`);
  box.innerHTML = html;
  box.querySelectorAll("[data-ip-one]").forEach(b => b.addEventListener("click", async () => {
    const res = await api("/api/iconpacks/apply-one", { id, pack: b.dataset.ipOne });
    toast(res.note || res.error || "done", res.ok ? "ok" : "err");
    render();
    iconPackRenderVariants();
  }));
}
function iconPackFillAppSelect() {
  const sel = $("#iconpack-app");
  const cur = sel.value;
  sel.innerHTML = [...apps].sort((a, b) => a.name.localeCompare(b.name))
    .map(a => `<option value="${escapeHtml(a.id)}">${escapeHtml(a.name)} (${escapeHtml(a.id)})</option>`).join("");
  if (cur && apps.some(a => a.id === cur)) sel.value = cur;
}
async function loadIconPacks() {
  const list = $("#iconpack-list");
  try {
    const res = await api("/api/iconpacks");
    iconPacks = res.packs || [];
    iconPackChoice = res.choice || "";
    if (!iconPacks.length) {
      list.innerHTML = `<p class="muted">No icon packs installed.</p>`;
    } else {
      list.innerHTML = `<div style="display:flex;flex-wrap:wrap;gap:8px">` + iconPacks.map(p =>
        `<span style="display:inline-flex;gap:6px;align-items:center">` +
        `<button class="btn ${iconPackPreview === p.name || (!iconPackPreview && p.applied) ? "btn-primary" : "ghost"}" data-ip-preview="${escapeHtml(p.name)}" title="Preview ${escapeHtml(p.name)} — ${p.count} icons">${(!iconPackPreview && p.applied) ? "● " : ""}${escapeHtml(p.name)}</button>` +
        (p.builtin ? "" : `<button class="btn-ghost" data-ip-delete="${escapeHtml(p.name)}" title="Delete ${escapeHtml(p.name)}" aria-label="Delete">${svg("trash", 13)}</button>`) +
        `</span>`).join("") + `</div>`;
      list.querySelectorAll("[data-ip-preview]").forEach(b => b.addEventListener("click", () => {
        iconPackPreview = iconPackPreview === b.dataset.ipPreview ? null : b.dataset.ipPreview;
        render();          // the deck re-renders its icon <img>s through iconQuery
        loadIconPacks();   // refresh the button strip's active state
        iconPackRenderVariants();
      }));
      list.querySelectorAll("[data-ip-delete]").forEach(b => b.addEventListener("click", async () => {
        if (!(await uiConfirm(`Delete icon pack "${b.dataset.ipDelete}"?`, { title: "Delete icon pack", okText: "Delete", danger: true }))) return;
        const res = await api("/api/iconpacks/delete", { name: b.dataset.ipDelete });
        toast(res.note || res.error || "removed", res.ok ? "ok" : "err");
        if (res.ok) await loadIconPacks();
      }));
    }
    iconPackFillAppSelect();
    iconPackRenderVariants();
    iconPackRefreshButtons();
  } catch (e) {
    list.innerHTML = `<p class="muted">Could not load icon packs: ${e}</p>`;
  }
}
$("#iconpack-app").addEventListener("change", iconPackRenderVariants);
$("#iconpack-apply").addEventListener("click", async () => {
  if (!iconPackPreview) return;
  const res = await api("/api/iconpacks/apply", { name: iconPackPreview });
  toast(res.note || res.error || "applied", res.ok ? "ok" : "err");
  if (res.ok) { iconPackChoice = iconPackPreview; iconPackPreview = null; render(); await loadIconPacks(); }
});
$("#iconpack-original").addEventListener("click", async () => {
  const res = await api("/api/iconpacks/apply", { name: "" });
  toast(res.note || res.error || "restored", res.ok ? "ok" : "err");
  if (res.ok) { iconPackChoice = ""; iconPackPreview = null; render(); await loadIconPacks(); }
});
$("#iconpack-git-go").addEventListener("click", async () => {
  const u = $("#iconpack-git").value.trim();
  if (!u) return;
  toast("Cloning icon pack…");
  try {
    const res = await api(`/api/iconpacks/import?url=${encodeURIComponent(u)}`, {});
    const note = $("#iconpack-note");
    note.style.display = ""; note.textContent = res.note || res.error || "";
    toast(res.note || res.error || "imported", res.ok ? "ok" : "err");
    if (res.ok) { $("#iconpack-git").value = ""; await loadIconPacks(); }
  } catch (e) { toast(`Import failed: ${e}`, "err"); }
});
{
  let packFile = null;
  const fi = document.createElement("input");
  fi.type = "file"; fi.accept = ".zip"; fi.style.display = "none";
  fi.addEventListener("change", () => {
    packFile = fi.files[0] || null;
    $("#iconpack-filename").textContent = packFile ? packFile.name : "";
    $("#iconpack-zip-go").disabled = !packFile;
  });
  $("#iconpack-drop").appendChild(fi);
  $("#iconpack-choose").addEventListener("click", () => fi.click());
  const dz = $("#iconpack-drop");
  ["dragover", "dragenter"].forEach((ev) => dz.addEventListener(ev, (e) => { e.preventDefault(); dz.classList.add("over"); }));
  ["dragleave", "drop"].forEach((ev) => dz.addEventListener(ev, (e) => { e.preventDefault(); dz.classList.remove("over"); }));
  dz.addEventListener("drop", (e) => {
    const f = e.dataTransfer.files[0];
    if (!f) return;
    packFile = f;
    $("#iconpack-filename").textContent = f.name;
    $("#iconpack-zip-go").disabled = false;
  });
  $("#iconpack-zip-go").addEventListener("click", async () => {
    if (!packFile) return;
    toast("Importing icon pack…");
    try {
      const res = await fetch(`/api/iconpacks/import?name=${encodeURIComponent(packFile.name.replace(/\.zip$/i, ""))}`, { method: "POST", body: await packFile.arrayBuffer() });
      const out = await res.json();
      const note = $("#iconpack-note");
      note.style.display = ""; note.textContent = out.note || out.error || "";
      toast(out.note || out.error || "imported", out.ok ? "ok" : "err");
      if (out.ok) { packFile = null; $("#iconpack-filename").textContent = ""; $("#iconpack-zip-go").disabled = true; await loadIconPacks(); }
    } catch (e) { toast(`Import failed: ${e}`, "err"); }
  });
}
$("#btn-iconpacks").addEventListener("click", () => openSettings("iconpacks"));
$("#iconpack-close").addEventListener("click", () => {
  $("#iconpack-overlay").classList.remove("show");
  if (iconPackPreview) { iconPackPreview = null; render(); } // drop the preview, keep applied icons
});
$("#iconpack-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#iconpack-close").click(); });

