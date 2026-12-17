// ---- permission prompt (🔑) -----------------------------------------------------
// A card that declares permissions refuses its first start with
// {pending: …}; this dialog collects the verdict (mobile-style: allow once,
// always, or not now) and the caller retries the start (permissions.go).

const permLabels = {
  "network": "Talk to the internet (outbound requests)",
  "lan": "Reach other machines on this network",
  "fs-read": "Read files outside its own data folder",
  "fs-write": "Write files outside its own data folder",
  "exec": "Run other programs / shell commands",
};
let permRetry = null;
let permAppId = null;

function openPermPrompt(pending, onAllow) {
  permRetry = onAllow || null;
  permAppId = pending.id;
  $("#perm-app-name").textContent = pending.name || pending.id;
  $("#perm-app-name2").textContent = pending.name || pending.id;
  const list = $("#perm-list");
  list.innerHTML = (pending.needed || []).map(p => `
    <label style="display:flex;gap:8px;align-items:flex-start;padding:6px 0">
      <input type="checkbox" data-perm="${escapeHtml(p)}" checked style="margin-top:3px">
      <span><b>${escapeHtml(p)}</b> — ${escapeHtml(permLabels[p] || "Declared access")}</span>
    </label>`).join("");
  $("#perm-foot").textContent = pending.declared && pending.declared.length > pending.needed.length
    ? `Already granted: ${pending.declared.filter(p => !pending.needed.includes(p)).join(", ")}`
    : "Unchecked entries stay ungranted — the start refuses until they are allowed.";
  $("#perm-overlay").classList.add("show");
}

async function decidePerms(mode) {
  const allow = [...$("#perm-list").querySelectorAll("input[data-perm]:checked")].map(c => c.dataset.perm);
  if (mode !== "deny" && !allow.length) {
    toast("nothing selected — the start stays refused", "err");
    return;
  }
  try {
    if (allow.length) {
      const res = await api("/api/permissions", { id: permAppId, allow, mode });
      if (res.error) { toast(res.error, "err"); return; }
    }
  } catch (e) {
    toast(`Could not record the verdict: ${e}`, "err");
    return;
  }
  $("#perm-overlay").classList.remove("show");
  if (permRetry) {
    const retry = permRetry;
    permRetry = null;
    await retry();
  }
}

// ---- featured gallery (✨) -------------------------------------------------------
// Curated one-click store (featured.go): templates scaffolded locally,
// catalog cards installed through the ordinary import flow. Every entry's
// `requires` chips carry this machine's live tool status, so a card never
// installs half-working.

const featuredReqLabels = {
  go: "Go", rust: "Rust", git: "git", python: "Python", node: "Node.js",
  docker: "Docker", nginx: "nginx",
};

async function loadFeatured() {
  try {
    const data = await api("/api/featured");
    renderFeatured(data);
  } catch (e) {
    $("#featured-cards").innerHTML = "";
    $("#featured-note").hidden = false;
    $("#featured-note").textContent = `Could not load the gallery: ${e}`;
  }
}

async function openFeatured() {
  closeSettings();
  openPage("featured-overlay");
  await loadFeatured();
}

function featuredReqChips(requires, tools) {
  if (!requires || !requires.length) return "";
  return `<div class="fc-reqs">` + requires.map(r => {
    const ok = tools && tools[r] && tools[r].installed;
    const ver = ok && tools[r].version ? ` (${escapeHtml(tools[r].version)})` : "";
    return `<span class="fc-req ${ok ? "ok" : "miss"}" title="${ok ? "present on this machine" : "missing on this machine — see Prerequisites"}">${ok ? svg("check", 10) : svg("close", 10)} ${escapeHtml(featuredReqLabels[r] || r)}${ver}</span>`;
  }).join("") + `</div>`;
}

function renderFeatured(data) {
  const note = $("#featured-note");
  note.hidden = !data.catalogNote;
  note.textContent = data.catalogNote || "";
  // Templates: create with a name prompt.
  $("#featured-templates").innerHTML = (data.templates || []).map(c => `
    <div class="featured-card">
      <div class="fc-head"><span class="fc-icon">${escapeHtml(c.icon || "📦")}</span><span class="fc-name">${escapeHtml(c.name)}</span></div>
      <div class="fc-desc">${escapeHtml(c.desc)}</div>
      <div class="fc-actions"><button class="btn-primary" data-feat="template" data-template="${escapeHtml(c.template)}" data-name="${escapeHtml(c.name)}">Create…</button></div>
    </div>`).join("");
  // Catalog cards: install via import, or mark installed.
  const cards = data.cards || [];
  $("#featured-empty").hidden = cards.length > 0;
  $("#featured-cards").innerHTML = cards.map(c => {
    const installed = data.installed && data.installed[c.id];
    const missing = (c.requires || []).filter(r => !(data.tools && data.tools[r] && data.tools[r].installed));
    const blocked = missing.length > 0;
    return `
    <div class="featured-card">
      ${c.shot ? `<img class="fc-shot" loading="lazy" src="${escapeHtml(c.shot)}" alt="" onerror="this.remove()">` : ""}
      <div class="fc-head"><span class="fc-icon">${escapeHtml(c.icon || "📦")}</span><span class="fc-name">${escapeHtml(c.name)}</span>${c.version ? `<span class="badge">${escapeHtml(c.version)}</span>` : ""}</div>
      <div class="fc-desc">${escapeHtml(c.desc)}</div>
      ${featuredReqChips(c.requires, data.tools)}
      <div class="fc-actions">
        ${installed
          ? `<span class="badge auto" title="This card is already on the deck">${svg("check", 10)} Installed</span>`
          : blocked
            ? `<button class="btn-ghost" disabled title="Missing: ${escapeHtml(missing.map(r => featuredReqLabels[r] || r).join(", "))} — install the tools from Prerequisites first">Install</button>`
            : `<button class="btn-primary" data-feat="install" data-id="${escapeHtml(c.id)}" data-name="${escapeHtml(c.name)}" data-source="${escapeHtml(c.source)}">Install</button>`}
      </div>
    </div>`;
  }).join("");
}

document.body.addEventListener("click", async (e) => {
  const btn = e.target.closest("button[data-feat]");
  if (!btn) return;
  const kind = btn.dataset.feat;
  if (kind === "template") {
    const name = prompt(`Name for the new card (from the ${btn.dataset.name} template):`, btn.dataset.name);
    if (!name || !name.trim()) return;
    try {
      const res = await api("/api/featured/template", { name: name.trim(), template: btn.dataset.template });
      if (res.error) { toast(res.error, "err"); return; }
      toast(`${res.name} created — it appears on the deck now`, "ok");
      closePage();
      await refresh();
    } catch (err) {
      toast(`Could not scaffold: ${err}`, "err");
    }
  } else if (kind === "install") {
    const id = btn.dataset.id, name = btn.dataset.name, source = btn.dataset.source;
    if (!source) { toast("this entry has no installable source", "err"); return; }
    const jobId = watchImportJob(`Installing ${name}…`);
    try {
      const res = await fetch(`/api/import?jobid=${encodeURIComponent(jobId)}&appname=${encodeURIComponent(name)}&url=${encodeURIComponent(source)}`, { method: "POST", body: "" });
      const out = await res.json();
      if (out.ok) {
        toast(`${name} installed`, "ok");
        closePage();
        await refresh();
      } else if (!out.pendingSecurity) {
        toast(out.error || `Install of ${name} failed`, "err");
      }
    } catch (err) {
      toast(`Install of ${name} failed: ${err}`, "err");
    }
  }
});

$("#btn-featured").addEventListener("click", openFeatured);
$("#featured-close").addEventListener("click", () => {
  closePage();
  try { localStorage.setItem("featuredSeen", "1"); } catch (_) {}
});

// Guided onboarding: a brand-new deck (no cards at all) opens the gallery
// once — the fastest path from "empty dashboard" to a working card.
function maybeOnboardFeatured() {
  if (apps.length === 0 && !$("#featured-overlay").classList.contains("show")) {
    let seen = false;
    try { seen = !!localStorage.getItem("featuredSeen"); } catch (_) {}
    if (!seen) {
      try { localStorage.setItem("featuredSeen", "1"); } catch (_) {}
      openFeatured();
    }
  }
}

$("#perm-once").addEventListener("click", () => decidePerms("once"));
$("#perm-always").addEventListener("click", () => decidePerms("always"));
$("#perm-deny").addEventListener("click", () => {
  $("#perm-overlay").classList.remove("show");
  permRetry = null;
  toast("start refused — the card's permissions stay ungranted", "err");
});
$("#perm-close").addEventListener("click", () => {
  $("#perm-overlay").classList.remove("show");
  permRetry = null;
});

// ---- lifecycle (⏱): per-card policy overrides ---------------------------------
// The card's effective policy arrives on /api/apps (a.policy); the dialog
// edits the operator override (POST /api/lifecycle) — empty fields inherit
// the manifest, "Back to the manifest" removes the override entirely. The
// enforcement loop picks the change up on its next 30 s tick.

let lifecycleAppId = null;

function openLifecycle(app) {
  lifecycleAppId = app.id;
  $("#lifecycle-app-name").textContent = app.name;
  const p = app.policy || {};
  $("#lifecycle-mode").value = p.mode || "";
  $("#lifecycle-idle").value = p.source === "override" && p.stopAfterIdle ? p.stopAfterIdle : "";
  $("#lifecycle-schedule").value = p.schedule || "";
  syncLifecycleRows(p);
  $("#lifecycle-overlay").classList.add("show");
}

function syncLifecycleRows(p) {
  const mode = $("#lifecycle-mode").value;
  $("#lifecycle-idle-row").hidden = mode !== "onDemand";
  $("#lifecycle-schedule-row").hidden = mode !== "scheduled";
  const note = $("#lifecycle-note");
  if (mode === "onDemand") {
    note.hidden = false;
    note.textContent = "Client presence = an open TCP connection on the app's port. An open browser tab keeps it busy; a closed one goes idle and the app stops after the budget. Static pages with no live connection can go idle immediately.";
  } else if (mode === "scheduled") {
    note.hidden = false;
    note.textContent = "Weekdays are Mon Tue Wed Thu Fri Sat Sun (ranges like Mon-Fri, lists like Sat,Sun). The window can cross midnight (22:00-02:00). Inside the window the app starts; outside it stops.";
  } else if (mode === "always") {
    note.hidden = false;
    note.textContent = "Starts when AppDeck starts and restarts when the process crashes — up to the manifest's keepAliveLimit (default 5) so a crash loop stays visible. A Stop you click stays stopped until the next window/app start.";
  } else {
    note.hidden = true;
    note.textContent = "";
  }
  if (p && p.source === "override") {
    note.hidden = false;
    note.textContent += (note.textContent ? " " : "") + "An operator override is active.";
  }
}

$("#lifecycle-mode").addEventListener("change", () => {
  const app = apps.find(a => a.id === lifecycleAppId);
  syncLifecycleRows(app && app.policy || {});
});

async function saveLifecycle(clear) {
  if (!lifecycleAppId) return;
  const body = { id: lifecycleAppId };
  if (!clear) {
    body.mode = $("#lifecycle-mode").value;
    const idle = parseInt($("#lifecycle-idle").value, 10);
    if (Number.isInteger(idle)) body.stopAfterIdle = idle;
    body.schedule = $("#lifecycle-schedule").value.trim();
  } else {
    body.clear = true;
  }
  try {
    const res = await api("/api/lifecycle", body);
    if (res.error) { toast(res.error, "err"); return; }
    toast(clear ? "back to the manifest's policy" : "lifecycle saved — the deck applies it within 30 s", "ok");
    $("#lifecycle-overlay").classList.remove("show");
    await refresh();
  } catch (e) {
    toast(`Could not save the policy: ${e}`, "err");
  }
}

$("#lifecycle-save").addEventListener("click", () => saveLifecycle(false));
$("#lifecycle-clear").addEventListener("click", () => saveLifecycle(true));
$("#lifecycle-close").addEventListener("click", () => $("#lifecycle-overlay").classList.remove("show"));

// A palette over the live app list; fuzzy subsequence match on name (then
// category), Enter fires the primary action — start when stopped, open (or
// Show for desktop apps) when running, ⌥↵ always opens the log.
function fuzzyScore(q, text) {
  q = q.toLowerCase();
  const t = text.toLowerCase();
  if (!q) return 1;
  let qi = 0, score = 0, streak = 0;
  for (const ch of t) {
    if (qi < q.length && ch === q[qi]) { qi++; streak++; score += 2 + streak; }
    else streak = 0;
  }
  return qi === q.length ? score : 0;
}
let paletteRows = [], paletteSel = 0;
function paletteRender() {
  const q = $("#palette-input").value.trim();
  const scored = apps
    .map((a) => ({ a, s: Math.max(fuzzyScore(q, a.name), fuzzyScore(q, a.category || "") * 0.5) }))
    .filter((x) => x.s > 0)
    .sort((x, y) => y.s - x.s || byNameCmp(x.a, y.a));
  paletteRows = scored.map((x) => x.a).slice(0, 12);
  paletteSel = 0;
  $("#palette-list").innerHTML = paletteRows.length
    ? paletteRows.map((a, i) => `
      <div class="pal-row${i === paletteSel ? " sel" : ""}" data-pal="${a.id}">
        <span class="app-icon">${a.iconFile ? `<img src="${iconQuery(a.id)}" alt="">` : escapeHtml(a.icon)}</span>
        <span class="pal-name">${escapeHtml(a.name)}</span>
        <span class="pal-hint">${a.running ? (a.desktop && !a.cli ? "show" : "open") : "start"}</span>
      </div>`).join("")
    : `<p class="muted" style="padding:8px 10px">no apps match — esc to close</p>`;
}
function paletteSyncSel() {
  $("#palette-list").querySelectorAll(".pal-row").forEach((r, i) => r.classList.toggle("sel", i === paletteSel));
  const sel = $("#palette-list .pal-row.sel");
  if (sel) sel.scrollIntoView({ block: "nearest" });
}
async function paletteGo(app, logs) {
  closePalette();
  if (logs) return void openLogs(app);
  if (app.desktop) {
    if (app.cli) return void document.querySelector(`#card-${app.id} [data-act="terminal"]`)?.click();
    if (app.running) {
      try {
        const res = await api("/api/show", { id: app.id });
        if (res.error) toast(`${app.name}: ${res.error}`, "err");
      } catch (e) { toast(`Could not focus ${app.name}: ${e}`, "err"); }
      return;
    }
    return void act(app.id, "start");
  }
  if (app.running) return void openApp(app);
  return void act(app.id, "start");
}
function openPalette() {
  $("#palette-overlay").classList.add("show");
  const input = $("#palette-input");
  input.value = "";
  paletteRender();
  input.focus();
}
function closePalette() { $("#palette-overlay").classList.remove("show"); }
const byNameCmp = (a, b) => String(a.name).localeCompare(String(b.name), undefined, { sensitivity: "base" });
$("#palette-input").addEventListener("input", paletteRender);
$("#palette-input").addEventListener("keydown", (e) => {
  if (e.key === "ArrowDown") { e.preventDefault(); paletteSel = Math.min(paletteSel + 1, paletteRows.length - 1); paletteSyncSel(); }
  else if (e.key === "ArrowUp") { e.preventDefault(); paletteSel = Math.max(paletteSel - 1, 0); paletteSyncSel(); }
  else if (e.key === "Enter") {
    e.preventDefault();
    const app = paletteRows[paletteSel];
    if (app) paletteGo(app, e.altKey);
  } else if (e.key === "Escape") closePalette();
});
$("#palette-list").addEventListener("click", (e) => {
  const row = e.target.closest("[data-pal]");
  if (row) { const app = apps.find((a) => a.id === row.dataset.pal); if (app) paletteGo(app, e.altKey); }
});
$("#palette-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) closePalette(); });

