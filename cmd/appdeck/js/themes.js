// ---- theme packs (🎨 header button + manager) ----
// Picking a pack previews it live: the pack's stylesheet (delivered with
// the pack list) rewrites the injected <style data-theme-pack> slot, so
// the page never reloads. Apply persists the choice; Cancel reverts.
let themePacks = [];
let themeApplied = "";  // pack the launcher injected at page load
let themePending = "";  // pack currently previewed
const themeSlot = () => {
  let el = document.querySelector("style[data-theme-pack]");
  if (!el) {
    el = document.createElement("style");
    el.setAttribute("data-theme-pack", "");
    document.head.appendChild(el);
  }
  return el;
};
function themeSelectHtml(packs) {
  let opts = `<option value="">Base dashboard (built-in)</option>`;
  for (const t of packs) opts += `<option value="${escapeHtml(t.name)}" ${t.applied ? "selected" : ""}>${escapeHtml(t.name)}${t.hasIcons ? " · has icons" : ""}</option>`;
  return opts;
}
function themeRefreshUi() {
  $("#theme-pick").value = themePending;
  $("#theme-pack-list").querySelectorAll("[data-theme-preview]").forEach(b =>
    b.classList.toggle("btn-primary", b.dataset.themePreview === themePending));
  const dirty = themePending !== themeApplied;
  $("#theme-apply").disabled = !dirty;
  $("#theme-cancel").disabled = !dirty;
  $("#theme-preview-hint").style.display = dirty ? "" : "none";
}
function themePreview(name) {
  themePending = name;
  themeSlot().textContent = (themePacks.find((p) => p.name === name) || {}).css || "";
  themeRefreshUi();
}
async function loadThemePacks() {
  const sel = $("#theme-pick");
  const list = $("#theme-pack-list");
  try {
    themePacks = await api("/api/themes");
    themeApplied = (themePacks.find((p) => p.applied) || {}).name || "";
    sel.innerHTML = themeSelectHtml(themePacks);
    if (themePacks.length) {
      // Button strip: preview on click, 🗑 for imported packs. A pack that
      // ships preview.png/svg shows it as a thumbnail (/api/themes/preview).
      list.innerHTML = `<div style="display:flex;flex-wrap:wrap;gap:8px">` + themePacks.map(t =>
        `<span style="display:inline-flex;gap:6px;align-items:center">` +
        `<button class="btn ${t.applied ? "btn-primary" : "ghost"}" data-theme-preview="${escapeHtml(t.name)}" title="Preview ${escapeHtml(t.name)}${t.hasIcons ? " (pack also has app icons — those land on Apply)" : ""}">${t.hasPreview ? `<img class="theme-thumb" src="/api/themes/preview/${encodeURIComponent(t.name)}" alt="">` : ""}${t.applied ? "● " : ""}${escapeHtml(t.name)}</button>` +
        (t.builtin ? "" : `<button class="btn-ghost" data-theme-delete="${escapeHtml(t.name)}" title="Delete ${escapeHtml(t.name)}" aria-label="Delete">${svg("trash", 13)}</button>`) +
        `</span>`).join("") + `</div>`;
    } else {
      list.innerHTML = `<p class="muted">No custom packs yet — import one below.</p>`;
    }
    list.querySelectorAll("[data-theme-preview]").forEach(b => b.addEventListener("click", () => themePreview(b.dataset.themePreview)));
    list.querySelectorAll("[data-theme-delete]").forEach(b => b.addEventListener("click", async () => {
      if (!(await uiConfirm(`Delete theme "${b.dataset.themeDelete}"?`, { title: "Delete theme", okText: "Delete", danger: true }))) return;
      const res = await api("/api/themes/delete", { name: b.dataset.themeDelete });
      toast(res.note || res.error || "removed", res.ok ? "ok" : "err");
      if (res.ok) await loadThemePacks(); // resets the preview to the applied state
    }));
    themePreview(themeApplied);
  } catch (e) {
    list.innerHTML = `<p class="muted">Could not load themes: ${e}</p>`;
  }
}
$("#theme-pick").addEventListener("change", (e) => themePreview(e.target.value));
$("#theme-apply").addEventListener("click", async () => {
  try {
    const res = await api("/api/themes/apply", { name: themePending });
    if (!res.ok) { toast(res.error || "apply failed", "err"); return; }
    themeApplied = themePending;
    themeRefreshUi();
    toast(res.note || "theme applied", "ok");
    $("#theme-close").click(); // done — back to the deck; 🎨 reopens any time
  } catch (e) { toast(`Apply failed: ${e}`, "err"); }
});
$("#theme-cancel").addEventListener("click", () => {
  themePreview(themeApplied); // revert the live preview, then leave
  $("#theme-close").click();
});
$("#btn-themes").addEventListener("click", () => openSettings("appearance"));
$("#theme-close").addEventListener("click", () => $("#theme-overlay").classList.remove("show"));
$("#theme-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#theme-close").click(); });
$("#theme-git-go").addEventListener("click", async () => {
  const url = $("#theme-git").value.trim();
  if (!url) return;
  toast("Cloning theme…");
  try {
    const res = await api(`/api/themes/import?url=${encodeURIComponent(url)}`);
    const note = $("#theme-note");
    note.style.display = ""; note.textContent = res.note || res.error || "";
    toast(res.note || res.error || "imported", res.ok ? "ok" : "err");
    if (res.ok) { $("#theme-git").value = ""; await loadThemePacks(); }
  } catch (e) { toast(`Import failed: ${e}`, "err"); }
});
{
  let themeFile = null;
  const fi = document.createElement("input");
  fi.type = "file"; fi.accept = ".zip"; fi.style.display = "none";
  fi.addEventListener("change", () => {
    themeFile = fi.files[0] || null;
    $("#theme-filename").textContent = themeFile ? themeFile.name : "";
    $("#theme-zip-go").disabled = !themeFile;
  });
  $("#theme-drop").appendChild(fi);
  $("#theme-choose").addEventListener("click", () => fi.click());
  const tdz = $("#theme-drop");
  ["dragover", "dragenter"].forEach((ev) => tdz.addEventListener(ev, (e) => { e.preventDefault(); tdz.classList.add("over"); }));
  ["dragleave", "drop"].forEach((ev) => tdz.addEventListener(ev, (e) => { e.preventDefault(); tdz.classList.remove("over"); }));
  tdz.addEventListener("drop", (e) => {
    const f = e.dataTransfer.files[0];
    if (!f) return;
    themeFile = f;
    $("#theme-filename").textContent = f.name;
    $("#theme-zip-go").disabled = false;
  });
  $("#theme-zip-go").addEventListener("click", async () => {
    if (!themeFile) return;
    toast("Importing theme zip…");
    try {
      const res = await fetch(`/api/themes/import?name=${encodeURIComponent(themeFile.name.replace(/\.zip$/i, ""))}`, { method: "POST", body: await themeFile.arrayBuffer() });
      const out = await res.json();
      const note = $("#theme-note");
      note.style.display = ""; note.textContent = out.note || out.error || "";
      toast(out.note || out.error || "imported", out.ok ? "ok" : "err");
      if (out.ok) { themeFile = null; $("#theme-filename").textContent = ""; $("#theme-zip-go").disabled = true; await loadThemePacks(); }
    } catch (e) { toast(`Import failed: ${e}`, "err"); }
  });
}

// ---- accent color (🎨 panel): an operator tint over any theme ----
// Inline on <html>, so it beats both the base stylesheet and the applied
// pack regardless of load order; stored per browser like the theme mode.
// --accent-2 is the darker companion most gradients pair --accent with.
function hexToRgb(h) {
  const n = parseInt(h.slice(1), 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}
function shadeAccent(hex, f) {
  const [r, g, b] = hexToRgb(hex);
  const dark = (v) => Math.round(v * (1 - f));
  return "#" + [r, g, b].map((v) => dark(v).toString(16).padStart(2, "0")).join("");
}
function applyAccent(hex) {
  const root = document.documentElement;
  if (!hex) {
    root.style.removeProperty("--accent");
    root.style.removeProperty("--accent-2");
    root.style.removeProperty("--accent-rgb");
    renderAccentDots();
    return;
  }
  root.style.setProperty("--accent", hex);
  root.style.setProperty("--accent-2", shadeAccent(hex, 0.15));
  const rgb = hexToRgbTriplet(hex);
  if (rgb) root.style.setProperty("--accent-rgb", rgb);
  // A custom color replaces the named preset.
  root.removeAttribute("data-accent");
  renderAccentDots();
}
$("#accent-pick").addEventListener("input", (e) => applyAccent(e.target.value));
$("#accent-pick").addEventListener("change", (e) => {
  try {
    localStorage.setItem("launcher.accent", e.target.value);
    localStorage.removeItem("launcher.accentPreset");
  } catch {}
  toast("Accent color saved");
});
$("#accent-reset").addEventListener("click", () => {
  applyAccent("");
  try {
    localStorage.removeItem("launcher.accent");
    const p = localStorage.getItem("launcher.accentPreset");
    if (p && p !== "prism") document.documentElement.dataset.accent = p;
  } catch {}
  toast("Accent color reset — the theme's own is back");
});
try {
  const savedAccent = localStorage.getItem("launcher.accent");
  if (savedAccent && /^#[0-9a-f]{6}$/i.test(savedAccent)) {
    applyAccent(savedAccent);
    $("#accent-pick").value = savedAccent;
  } else {
    const p = localStorage.getItem("launcher.accentPreset");
    if (p && p !== "prism") document.documentElement.dataset.accent = p;
  }
} catch {}

// ---- ⌘K quick switcher: keyboard-only start/open/logs ----
