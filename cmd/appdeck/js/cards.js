function cardHtml(a) {
  const isBusy = busy.has(a.id);
  const starting = a.running && a.healthy === false;
  const statusKey = !a.running ? (a.lastError ? "error" : "stopped") : starting ? "starting" : (a.health ? "ready" : "running");
  const statusLabel = { stopped: "Stopped", error: "Error", starting: "Starting", ready: "Ready", running: "Running" }[statusKey];
  const appKind = a.cli ? "CLI tool" : a.desktop ? "Desktop app" : a.servedBy === "launcher"
    ? "Hosted page" : "Web app";
  const description = String(a.desc || "").trim() || (a.cli
    ? "Run this command-line tool from its app folder."
    : a.desktop ? "Launch this desktop application from AppDeck."
      : a.servedBy === "launcher" ? "Open this page hosted by AppDeck."
        : a.network ? "Start this web service for devices on your Wi-Fi."
          : "Start this web service on this computer.");
  const hasStatusDetails = Boolean(a.lastError && !a.running);
  const extBadge = a.external ? `<span class="badge ext" title="${escapeHtml(a.proc || "")}">external</span>` : "";
  const autoBadge = a.autostart ? `<span class="badge auto" title="Starts automatically with AppDeck">auto</span>` : "";
  const storageBadge = a.storage ? `<span class="badge storage" title="Lives on the location “${escapeHtml(a.storage)}” — that drive must be connected to start it (Storage on the card moves it back)">${escapeHtml(a.storage)}</span>` : "";
  // Contract lint (server-side probe): a this-computer-only app whose port
  // answers on the LAN anyway — it ignored the launcher's APPDECK_HOST bind.
  const exposedBadge = (a.lanExposed && !a.network) ? `<span class="badge ext" title="This app is reachable from other devices on this Wi-Fi even though it is marked this-computer-only — it ignored the launcher's loopback bind. Fix the app, or drag its card to the Wi-Fi section to make the sharing explicit.">exposed</span>` : "";
  // macOS code-seal state from import — on the kind line, not the flag
  // row: alone it is the common case and need not cost the card a row. So a
  // later macOS security prompt
  // ("appdeck-tmp wants to…", a silently killed launch) has card context.
  const sig = a.signature ? {
    vendor:  ["signed",  "Developer-signed — its code signature was verified when it was imported."],
    adhoc:   ["ad-hoc",   "Its original code signature did not survive importing; AppDeck re-signed it ad hoc. It runs, but macOS no longer attributes it to its developer — if macOS shows a security prompt for this app, this is why."],
    invalid: ["unsigned", "Its code signature could not be verified when it was imported and could not be re-signed — macOS may block or kill it at launch. Re-import the vendor's original .dmg or .zip."],
  }[a.signature] : null;
  // A developer-signed app is the good case: a quiet ✍️ beside the pin
  // instead of a chip. The two problem states stay words on the kind line.
  const sigBadge = sig && a.signature !== "vendor" ? `<span class="badge sig-${a.signature}" title="${escapeHtml(sig[1])}">${sig[0]}</span>` : "";
  const sigMark = a.signature === "vendor" ? `<span class="card-sig" role="img" aria-label="Developer-signed" title="${escapeHtml(sig[1])}">✍️</span>` : "";
  const secBadge = a.security === "flagged"
    ? `<span class="badge error" title="Flagged by the security scan — open the security dialog for details, Start will ask first">flagged</span>`
    : a.security === "warn"
      ? `<span class="badge" title="The security scan noted warnings — open the security dialog for details">warn</span>` : "";
  // Permission badge: the card declares what it needs (permissions.go) —
  // the tooltip names them, the ⚠ variant marks ones never granted.
  const permBadge = a.permissions && a.permissions.length
    ? `<span class="badge${a.permissions.length === 5 ? "" : ""}" title="Declares permissions: ${escapeHtml(a.permissions.join(", "))} — Start asks once before the first launch">perm ${a.permissions.length}</span>`
    : "";
  // Sandbox badge: the card runs under the OS sandbox (seatbelt/bwrap/job).
  const sandboxBadge = a.sandboxed ? `<span class="badge" title="Runs under the OS sandbox — its file access is fenced to its own folder and data dir, and outbound network needs a declared permission (see AUTHORING.md)">sandbox</span>` : "";
  const accent = a.accent ? ` style="--app-accent:${escapeHtml(a.accent)}"` : "";
  const pinned = pinnedApps.has(a.id);
  // Lifecycle policy badge: the card's effective mode (manifest default or
  // operator override), so the way an app runs is visible without opening
  // the ⏱ dialog.
  const polBadge = a.policy && a.policy.mode ? {
    always: `<span class="badge auto" title="Always on — starts with AppDeck; the crash watchdog keeps it running">always on</span>`,
    onDemand: `<span class="badge auto" title="On-demand — stops ${a.policy.stopAfterIdle || 5} min after the last client disconnects">on-demand</span>`,
    scheduled: `<span class="badge auto" title="Scheduled — runs ${escapeHtml(a.policy.schedule || "")}">scheduled</span>`,
  }[a.policy.mode] || "" : "";
  const visibleFlags = [
    extBadge, autoBadge, storageBadge, permBadge, sandboxBadge,
    polBadge ? `<span class="card-flag policy">${escapeHtml(a.policy.mode === "always" ? "Always on" : a.policy.mode === "onDemand" ? "On demand" : "Scheduled")}</span>` : "",
    secBadge,
    exposedBadge,
  ].filter(Boolean).join("");
  const primaryAction = a.running
    ? `<button type="button" class="btn-stop icon-only-action" data-act="stop" data-id="${a.id}" aria-label="Stop ${escapeHtml(a.name)}" title="Stop ${escapeHtml(a.name)}" ${isBusy ? "disabled" : ""}>${isBusy ? '<span class="spinner"></span>' : svg("stop")}</button>`
    : `<button type="button" class="btn-start icon-only-action" data-act="start" data-id="${a.id}" aria-label="Start ${escapeHtml(a.name)}" title="Start ${escapeHtml(a.name)}" ${isBusy ? "disabled" : ""}>${isBusy ? '<span class="spinner"></span>' : svg("rocket")}</button>`;
  const openAction = a.running && !a.desktop
    ? `<button type="button" class="btn-primary icon-only-action" data-act="open" data-id="${a.id}" aria-label="Open ${escapeHtml(a.name)}" title="Open ${escapeHtml(a.name)}">${svg("external", 16)}</button>`
    : a.running && a.desktop && !a.cli
      ? `<button type="button" class="btn-primary icon-only-action" data-act="show" data-id="${a.id}" aria-label="Show ${escapeHtml(a.name)}" title="Show ${escapeHtml(a.name)}" ${isBusy ? "disabled" : ""}>${svg("monitor", 16)}</button>`
      : !a.running && !a.desktop && a.policy && a.policy.mode === "onDemand"
        ? `<button type="button" class="btn-ghost icon-only-action" data-act="open" data-id="${a.id}" aria-label="Open ${escapeHtml(a.name)} on demand" title="Open ${escapeHtml(a.name)} on demand">${svg("external", 16)}</button>`
        : "";
  const openSlot = openAction || `<span class="icon-only-action action-placeholder" aria-hidden="true"></span>`;
  const exposeLabel = a.exposed ? "Remove OS shortcut" : "Expose to the OS";
  const exposeAction = !hiddenCardActions.has("expose")
    ? `<button type="button" class="btn-ghost icon-only-action expose-action${a.exposed ? " expose-on" : ""}" data-act="expose" data-id="${a.id}" aria-label="${exposeLabel} for ${escapeHtml(a.name)}" aria-pressed="${a.exposed ? "true" : "false"}" title="${escapeHtml(exposeTip(a))}" ${a.exposeable ? "" : "disabled"}>${svg(a.exposed ? "linkCheck" : "link", 16)}</button>`
    : "";
  const privilegeAction = !hiddenCardActions.has("privilege") ? privilegeButton(a) : "";
  const uninstallAction = !hiddenCardActions.has("uninstall")
    ? `<button type="button" class="btn-ghost icon-only-action danger-action" data-act="uninstall" data-id="${a.id}" aria-label="Uninstall ${escapeHtml(a.name)}" title="Uninstall ${escapeHtml(a.name)}">${svg("trash", 16)}</button>`
    : "";
  const menuAction = (action, icon, label, title = label, disabled = false) =>
    `<button type="button" class="card-option" data-act="${action}" data-id="${a.id}" aria-label="${escapeHtml(label)} for ${escapeHtml(a.name)}" title="${escapeHtml(title)}" ${disabled ? "disabled" : ""}>${svg(icon, 16)}<span>${escapeHtml(label)}</span></button>`;
  const menuActions = [
    menuAction("verinfo", "info", "App details"),
    menuAction("logs", "logs", "Logs"),
    a.running ? menuAction("restart", "restart", "Restart", "Restart", isBusy) : "",
    a.cli && !hiddenCardActions.has("terminal") ? menuAction("terminal", "terminal", "Open terminal") : "",
    !a.desktop && !hiddenCardActions.has("network")
      ? menuAction("network-toggle", a.network ? "home" : "wifi", a.network ? "Keep on this computer" : "Share on Wi-Fi") : "",
    !hiddenCardActions.has("lifecycle") ? menuAction("lifecycle", "clock", "Lifecycle policy") : "",
    !hiddenCardActions.has("storage") ? menuAction("storage", "disk", "Storage location") : "",
    !hiddenCardActions.has("datafolder") ? menuAction("datafolder", "folder", "Open data folder") : "",
    !a.desktop && !a.running ? menuAction("port", "globe", "Start on another port") : "",
    a.origin && !hiddenCardActions.has("update") ? menuAction("update", "retry", "Update from origin", "Update from origin", isBusy) : "",
  ].filter(Boolean).join("");
  const icon = a.iconFile ? `<img src="${iconQuery(a.id)}" alt="">` : escapeHtml(a.icon || "📦");
  const wifiIndicator = a.network && !a.desktop
    ? `<span class="card-wifi-state" role="img" aria-label="Shared over Wi-Fi" title="Shared over Wi-Fi">${svg("wifi", 14)}</span>`
    : "";
  return `
  <article class="card ${a.running ? (starting ? "starting" : "running") : ""}${a.external ? " external" : ""}" id="card-${a.id}"${accent} data-id="${a.id}" data-net="${a.network ? "wifi" : "local"}"${a.desktop ? "" : ` draggable="true"`}>
    <div class="card-top">
      <div class="app-icon">${icon}</div>
      <div class="card-copy">
        <div class="card-title-row">
          <span class="card-state ${statusKey}" role="img" aria-label="Status: ${statusLabel}" title="${statusLabel}"><span class="dot" aria-hidden="true"></span></span>
          <div class="card-title">${escapeHtml(a.name)}</div>
          ${sigMark}
          <button class="pin ${pinned ? "on" : ""}" data-act="pin" data-id="${a.id}" aria-label="${pinned ? "Unpin" : "Pin"} ${escapeHtml(a.name)}" title="${pinned ? "Pinned — click to unpin" : "Pin to the top of its section"}">${pinned ? svg("starFilled") : svg("star")}</button>
          ${wifiIndicator}
        </div>
        <div class="card-kind">${appKind}${sigBadge}</div>
      </div>
      <label class="batch-check" title="Select for batch uninstall"><input type="checkbox" data-batch="${a.id}" ${batchSelected.has(a.id) ? "checked" : ""} aria-label="Select ${escapeHtml(a.name)} for batch uninstall"></label>
      <div class="actions" role="group" aria-label="Primary actions for ${escapeHtml(a.name)}">
        ${primaryAction}${exposeAction}${privilegeAction}${openSlot}${uninstallAction}
        <details class="card-options">
          <summary class="card-options-toggle icon-only-action" aria-label="Options for ${escapeHtml(a.name)}" aria-controls="card-options-${a.id}" title="Options for ${escapeHtml(a.name)}">${svg("more", 16)}</summary>
          <div class="card-options-menu" id="card-options-${a.id}" role="group" aria-label="More actions for ${escapeHtml(a.name)}">${menuActions}</div>
        </details>
      </div>
    </div>
    <div class="card-desc">${escapeHtml(description)}</div>
    ${hasStatusDetails ? `<div class="card-status-row">
      ${a.lastError && !a.running ? `<button type="button" class="card-alert" data-act="logs" data-id="${a.id}">${svg("warning", 13)} Last start failed · View log</button>` : ""}
    </div>` : ""}
    ${visibleFlags ? `<div class="card-flags">${visibleFlags}</div>` : ""}
  </article>`;
}

// iconArt prefers the app's icon.png/svg artwork (served by /api/icon) and
// falls back to its manifest emoji where no file exists.
const iconArt = (a) => a && a.iconFile
  ? `<img class="mini-icon" src="${iconQuery(a.id)}" alt="">`
  : `<span>${escapeHtml((a && a.icon) || "📦")}</span>`;

// privilegeButton is the per-app privilege toggle, icon-only: 👮 for an app
// under the launcher's identity, 💀 for one with its own elevation. One
// concept, three OS mechanisms — macOS TCC identity (Elevated/Inherited),
// Windows admin launch (Admin/Standard), Linux root launch (Root/User) — the
// tooltip carries the OS-specific wording. On every OS the elevation belongs
// to the app alone; the launcher never gains anything.
function privilegeButton(a) {
  // Elevation wraps the app's own binary (macOS identity bundle / Windows
  // UAC / Linux pkexec): static and shell-cmd apps run under the launcher
  // and have nothing to elevate. The button still renders (disabled, at the
  // row's faded opacity) so the action column lines up on every card — only
  // an old elevation that must stay revocable keeps it clickable.
  const applicable = a.elevated || a.hasBinary;
  const label = a.elevated ? svg("shieldCheck") : svg("shield");
  let tip;
  if (!applicable) {
    tip = a.servedBy === "launcher"
      ? "Hosted by the launcher itself — no separate binary, so there is nothing to elevate or inherit."
      : "Runs inside the launcher with no separate binary — nothing to elevate or inherit.";
  } else if (hostOS === "windows") {
    tip = a.elevated
      ? "Admin — starts through its own UAC elevation; the admin token is this app's alone. Click to run it as a standard app again."
      : "Standard — runs under your normal user token. Click to make it start as administrator: Windows shows the app its own UAC prompt at each start. AppDeck never gains admin rights.";
  } else if (hostOS === "linux") {
    tip = a.elevated
      ? "Root — starts through pkexec/sudo authorization; root access is this app's alone. Click to run it as your normal user again."
      : "User — runs under your normal user. Click to make it start as root: the desktop asks to authorize the app at each start. AppDeck never gains root.";
  } else {
    tip = a.elevated
      ? "Elevated — launches with its own macOS identity; its Full Disk Access grants are this app's alone. Click to lock it back to the launcher's inherited identity."
      : "Inherited — runs under the launcher's macOS identity, so its privacy grants are the launcher's. Click to elevate it: AppDeck builds the app its own .app (icon included) and opens it in Finder next to the Full Disk Access pane to drag in once. The launcher keeps no grants.";
  }
  const action = !applicable ? "Privilege unavailable" : a.elevated ? "Switch to standard identity" : "Run with elevation";
  return `<button type="button" class="btn-ghost icon-only-action privilege-action${a.elevated ? " priv-on" : ""}" data-act="privilege" data-id="${a.id}" aria-label="${action} for ${escapeHtml(a.name)}" ${applicable ? "" : "disabled"} title="${escapeHtml(tip)}">${label}</button>`;
}

// exposeTip is the 🔗 button's tooltip — the artifact name differs per OS,
// the trade-off (findable outside the deck, but no launcher environment)
// is the same everywhere. Disabled cards explain why, like the privilege
// button does.
function exposeTip(a) {
  if (!a.exposeable) {
    return "Nothing to expose — this app runs inside the launcher (a hosted page or a shell command) and has no program of its own to hand to the OS.";
  }
  const where = hostOS === "darwin" ? "/Applications" : hostOS === "windows" ? "the Start menu" : "the applications menu";
  const what = hostOS === "darwin" ? "Spotlight, Finder and Launchpad" : hostOS === "windows" ? "Windows search" : "your desktop's search";
  const gen = hostOS === "darwin" && !a.exposed
    ? " A bare binary is wrapped into its own .app first — the same wrapper the elevation feature builds, so the two share one bundle and never override each other."
    : "";
  if (a.exposed) return `Linked into ${where} right now — ${what} see it, and Start launches the app through that bundle. Click to remove the link (the app itself stays in the deck).`;
  return `Expose to ${where} — a link ${what} will find, so you can open the app without AppDeck.${gen} The deck keeps owning the folder: updates and uninstall stay here. Launched standalone the app runs without the launcher's environment (ports, data dir) — ideal for self-contained apps.`;
}

// shortLanUrl renders a LAN URL as :port/path — the port chip next to it
// already names the app, and full URLs wrapped mid-word in the cards.
function shortLanUrl(u) {
  try {
    const p = new URL(u);
    return `:${p.port}${p.pathname === "/" ? "" : p.pathname}`;
  } catch { return u; }
}


function escapeHtml(s) {
  return String(s).replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

// The 4 s status poll calls render() constantly; swapping in identical markup
// was the deck's flicker (icons re-decode, tooltips and selections die). The
// last rendered signature gates the DOM writes — see the tail of render().
let lastRenderSig;
function renderResourceSummary() {
  const measured = apps.filter(a => a.running && a.resources);
  const cpu = measured.reduce((n, a) => n + (Number(a.resources.cpuPercent) || 0), 0);
  const ram = measured.reduce((n, a) => n + (Number(a.resources.rssMB) || 0), 0);
  const cpuEl = document.getElementById("sb-usage-cpu");
  const ramEl = document.getElementById("sb-usage-ram");
  if (cpuEl) cpuEl.textContent = (cpu >= 10 ? Math.round(cpu) : cpu.toFixed(1)) + "%";
  if (ramEl) ramEl.textContent = ram >= 1024 ? (ram / 1024).toFixed(1) + " GB" : Math.round(ram) + " MB";
}

function render() {
  renderResourceSummary();
  const running = apps.filter(a => a.running).length;
  const wifiCount = apps.filter(a => a.network).length;

  // Filters: free-text (name/category/description) AND state (all/running/
  // stopped). The summary keeps counting every app so totals never lie.
  const q = filterText;
  const wantRunning = stateFilter === "running";
  const visible = apps.filter(a =>
    (!q || `${a.name} ${a.category} ${a.desc}`.toLowerCase().includes(q)) &&
    (!categoryFilter || ((a.category || "Tools").trim() || "Tools") === categoryFilter) &&
    (stateFilter === "pinned" ? pinnedApps.has(a.id)
      : stateFilter === "all" || a.running === wantRunning));

  const wifi = visible.filter(a => a.network && !a.desktop);
  // Hosted static pages get their own section (the sidebar's Web pages):
  // the launcher serves them in-process, so they are neither Wi-Fi-exposed
  // by a port of their own nor desktop apps.
  const web = visible.filter(a => a.servedBy === "launcher");
  const local = visible.filter(a => !a.network && !a.desktop && a.servedBy !== "launcher");
  // CLI tools (an MCP stdio server, a command toolkit) are desktop-lifecycle
  // apps without a window: their own section, their own action.
  const cli = visible.filter(a => a.cli);
  const desktop = visible.filter(a => a.desktop && !a.cli);
  // Developer-signed apps (macOS code seal verified at import) cut across
  // the sections above — the sidebar's Signed apps lists them together.
  const signed = visible.filter(a => a.signature === "vendor");
  const byName = (a, b) => String(a.name).localeCompare(String(b.name), undefined, { sensitivity: "base" });
  const byCategory = (a, b) => String(a.category || "Tools").localeCompare(String(b.category || "Tools"), undefined, { sensitivity: "base" }) || byName(a, b);
  const byRecent = (a, b) => ((b.lastStarted || 0) - (a.lastStarted || 0)) || byName(a, b);
  const pinFirst = (arr) => arr.sort((a, b) => (pinnedApps.has(b.id) ? 1 : 0) - (pinnedApps.has(a.id) ? 1 : 0));
  if (sortMode === "az") { wifi.sort(byName); local.sort(byName); desktop.sort(byName); web.sort(byName); }
  if (sortMode === "cat") { wifi.sort(byCategory); local.sort(byCategory); desktop.sort(byCategory); web.sort(byCategory); }
  if (sortMode === "recent") { wifi.sort(byRecent); local.sort(byRecent); desktop.sort(byRecent); web.sort(byRecent); }
  pinFirst(wifi);
  pinFirst(local);
  pinFirst(desktop);
  pinFirst(web);
  // Category sorting orders cards in place without repeating category headers;
  // the sidebar is the single place to browse and filter categories.
  const sectionInner = (list) => {
    if (!list.length) return `<div class="drop-here">drag a web app here</div>`;
    return `<div class="grid">${list.map(cardHtml).join("")}</div>`;
  };
  // Sections: the two web zones are always rendered as drop zones — dragging
  // a web app between them flips its Wi-Fi sharing (see the drop handler
  // below). The desktop section carries no drag semantics (desktop apps have
  // no port to share) and only renders when it has apps.
  const zone = (key, label, list, drop = true) => `
    <div class="group${collapsedSections.has(key) ? " collapsed" : ""}"${drop ? ` data-drop="${key}"` : ""}>
      <div class="group-label" data-collapse="${key}">${label}${list.length ? ` <span class="muted">(${list.length})</span>` : ""}<span class="chev">${svg("chevronDown", 12)}</span></div>
      ${sectionInner(list)}
    </div>`;
  let html = "";
  if (!appsLoaded) {
    // Skeleton first paint: instant feedback while /api/apps is in flight —
    // never a flash of the "deck is empty" state on a loaded deck.
    html = `<div class="grid">` +
      `<div class="card skel-card"><div class="skel skel-icon"></div><div class="skel skel-line w40"></div><div class="skel skel-line w90"></div><div class="skel skel-line w70"></div></div>`.repeat(6) +
      `</div>`;
  } else if (!apps.length) {
    html = `
      <div class="empty-deck">
        <div class="ed-icon">${svg("all", 44)}</div>
        <p class="ed-title">Start building your app deck</p>
        <p>Bring in an app you already use, or start with a featured card.</p>
        <div class="ed-actions"><button class="btn-primary" data-act="open-import">${svg("import", 15)} Import an app</button><button class="btn-ghost" data-act="open-featured">${svg("star", 15)} Browse featured</button></div>
        <p class="ed-hint">You can also drop an app folder containing <code>app.json</code> into <code>Apps/</code>.</p>
      </div>`;
  } else if (visible.length) {
    if (sectionFilter === "all") {
      html += zone("wifi", `${svg("wifi", 13)} Wi-Fi — open these from other devices`, wifi);
      html += zone("local", `${svg("home", 13)} This computer only`, local);
      if (web.length) html += zone("web", `${svg("globe", 13)} Web pages — hosted by the launcher`, web, false);
      if (desktop.length) html += zone("desktop", `${svg("monitor", 13)} Desktop apps`, desktop, false);
      if (cli.length) html += zone("cli", `${svg("terminal", 13)} CLI tools — run them from a terminal`, cli, false);
    } else {
      const bySection = { wifi, local, desktop, cli, web, signed };
      const label = { wifi: `${svg("wifi", 13)} Wi-Fi — open these from other devices`,
                      local: `${svg("home", 13)} This computer only`,
                      desktop: `${svg("monitor", 13)} Desktop apps`,
                      cli: `${svg("terminal", 13)} CLI tools — run them from a terminal`,
                      web: `${svg("globe", 13)} Web pages — hosted by the launcher`,
                      signed: `${svg("check", 13)} Signed apps — developer-signed, verified at import` }[sectionFilter];
      const list = bySection[sectionFilter];
      if (list.length) {
        html += zone(sectionFilter, label, list, sectionFilter !== "desktop" && sectionFilter !== "web" && sectionFilter !== "cli" && sectionFilter !== "signed");
      } else {
        html += `<div class="group"><div class="group-label">${label}</div>` +
          `<div class="drop-here">no apps match this filter</div></div>`;
      }
    }
  } else {
    html += `<div class="group-label">No apps match the current filters — Esc to clear</div>`;
  }
  // Skip the DOM writes when nothing visible changed: html already carries
  // every input (running states, ages, badges, spinners, pins, filters), and
  // the counters below derive from the same data. A rebuild now happens only
  // when the deck would actually look different — e.g. a running age ticking
  // "59s" → "1m" — never just because the poll fired.
  const sig = `${running}/${apps.length}/${wifiCount}/${busy.size}\n${html}`;
  if (sig === lastRenderSig) return;
  lastRenderSig = sig;
  renderSidebar();
  renderContentHead(visible.length, { wifi: wifi.length, local: local.length,
    web: web.length, desktop: desktop.length, cli: cli.length });
  // Hero stat tiles: the deck's numbers where the content begins (the
  // sidebar navigates; these count). Hidden while the deck is empty.
  const heroEl = document.getElementById("hero-strip");
  if (heroEl) {
    if (!appsLoaded || !apps.length) heroEl.hidden = true;
    else {
      heroEl.hidden = false;
      const tile = (label, n, unit) =>
        `<div class="hero-tile"><span class="ht-label">${label}</span><b>${n}</b>${unit ? `<span class="ht-unit">${unit}</span>` : ""}</div>`;
      heroEl.innerHTML =
        tile("Running now", running, running === 1 ? "app" : "apps") +
        tile("Stopped", apps.length - running, (apps.length - running) === 1 ? "app" : "apps") +
        tile("Apps in deck", apps.length, "total") +
        tile("Shared on Wi-Fi", wifiCount, wifiCount === 1 ? "app" : "apps");
    }
  }
  // The hero tiles are the deck's counters now; the header carries none.
  $("#btn-stop-all").disabled = running === 0 || busy.size > 0;
  $("#btn-start-all").disabled = running === apps.length || busy.size > 0;
  groupsEl.innerHTML = html;
  if (!appsLoaded) return;
  // First paint with real apps: a short stagger gives the deck a finished
  // entrance; later re-renders (the 2 s poll) paint in place.
  if (firstPaintRender) {
    firstPaintRender = false;
    groupsEl.querySelectorAll(".grid > .card").forEach((c, i) => {
      if (i < 10) c.style.animation = `cardin .3s ${i * 25}ms ease backwards`;
    });
  }
}

// Filter box: typing filters instantly; "/" focuses it from anywhere and Esc
// leaves it (a second Esc clears the box via the native search behavior).
let filterText = "";
const filterInput = $("#filter");
filterInput.addEventListener("input", () => {
  filterText = filterInput.value.trim().toLowerCase();
  render();
});
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && document.body.classList.contains("mobile-nav-open")) {
    closeMobileNav(true);
    return;
  }
  const activeTag = document.activeElement?.tagName;
  const isEditing = activeTag === "INPUT" || activeTag === "TEXTAREA" || activeTag === "SELECT" || document.activeElement?.isContentEditable;
  if (e.key === "/" && !isEditing && !e.metaKey && !e.ctrlKey && !e.altKey) {
    e.preventDefault();
    filterInput.focus();
  } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
    // ⌘K / Ctrl+K: the quick switcher, from anywhere.
    e.preventDefault();
    if ($("#palette-overlay").classList.contains("show")) closePalette();
    else openPalette();
  } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "r" && activeTabId) {
    // ⌘R / Ctrl+R: reload the active app tab's page. The iframe is
    // cross-origin (a different port), so the reload is a src reassignment —
    // no frame access needed.
    e.preventDefault();
    const f = document.getElementById("apptab-frame-" + activeTabId);
    if (f) f.src = f.src;
  } else if (e.key === "Escape") {
    const confirmOv = document.getElementById("confirm-overlay");
    if (confirmOv && confirmOv.classList.contains("show")) { resolveConfirm(false); return; }
    const cardOptions = document.querySelector(".card-options[open]");
    if (cardOptions) {
      e.preventDefault();
      cardOptions.open = false;
      cardOptions.querySelector("summary")?.focus();
      return;
    }
    if (document.body.classList.contains("page-open")) { closePage(); return; }
    const sheet = document.getElementById("settings-overlay");
    if (sheet && sheet.classList.contains("show")) { closeSettings(); return; }
    if (categoryFilter) { applyCategory(""); return; }
    if (document.activeElement === filterInput) filterInput.blur();
    document.querySelectorAll(".overlay.show").forEach(o => o.classList.remove("show"));
  }
});

// Category filter (the sidebar's CATEGORIES group and the clickable
// category labels): combines with the text and state filters like they do.
// Declared first — the seg syncs below render() on init, and the sidebar
// reads this variable.
categoryFilter = "";
// Sidebar category sort direction — alphabetical both ways, remembered.
let catSortDir = "asc";
try { if (localStorage.getItem("appdeck.catSort") === "desc") catSortDir = "desc"; } catch {}
const collapsedSidebar = new Set(["categories"]);
try {
  const saved = JSON.parse(localStorage.getItem("appdeck.sidebarCollapsed") || "null");
  if (Array.isArray(saved)) { collapsedSidebar.clear(); saved.forEach(key => collapsedSidebar.add(key)); }
} catch {}
const saveSidebarCollapse = () => {
  try { localStorage.setItem("appdeck.sidebarCollapsed", JSON.stringify([...collapsedSidebar])); } catch {}
};
const sbBlock = (key, label, items, extra = "") => {
  const closed = collapsedSidebar.has(key);
  return `<section class="sb-block${closed ? " collapsed" : ""}">` +
    `<div class="sb-cap"><span class="sb-cap-title">${label}</span>${extra}` +
    `<button type="button" class="sb-cap-toggle" data-sb-collapse="${key}" aria-label="${closed ? "Expand" : "Collapse"} ${label}" title="${closed ? "Expand" : "Collapse"} ${label}">${svg(closed ? "plus" : "minus", 12)}</button></div>` +
    `<div class="sb-block-items"${closed ? " hidden" : ""}>${items}</div></section>`;
};
try {
  const saved = localStorage.getItem("appdeck.categoryFilter");
  if (saved) categoryFilter = saved;
} catch {}
function applyCategory(next) {
  categoryFilter = next || "";
  try { localStorage.setItem("appdeck.categoryFilter", categoryFilter); } catch {}
  render();
}

// State filter segments (All / ▶ running / ■ stopped), remembered per device.
stateFilter = "all";
try {
  const saved = localStorage.getItem("appdeck.stateFilter");
  if (saved === "running" || saved === "stopped") stateFilter = saved;
} catch {}
function applyStateFilter(next) {
  stateFilter = next;
  try { localStorage.setItem("appdeck.stateFilter", next); } catch {}
  render();
}
applyStateFilter(stateFilter); // sync the pressed state with the loaded value

// Section filter: all sections, or just the Wi-Fi / This computer / Desktop
// group. Independent of the state filter above — both apply at once.
sectionFilter = "all";
try {
  const saved = localStorage.getItem("appdeck.sectionFilter");
  if (["wifi", "local", "desktop", "cli", "web", "signed"].includes(saved)) sectionFilter = saved;
} catch {}
function applySectionFilter(next) {
  sectionFilter = next;
  try { localStorage.setItem("appdeck.sectionFilter", next); } catch {}
  render();
}
applySectionFilter(sectionFilter);



// ---- Sidebar: the Prism-style filter rail ----------------------------------------
// One glass rail that consolidates what the header segments do (state,
// section) and adds what they had no room for: per-category counts, the
// launcher-hosted web pages. Items set the SAME filter
// variables the header segments use — the two stay in sync by construction.

function sbItem(kind, val, icon, label, count, active) {
  return `<button class="sb-item${active ? " active" : ""}" data-sb="${kind}" data-val="${escapeHtml(val)}"` +
    `${count === null ? "" : ` data-count="${count}"`}>` +
    `<span class="sb-ic">${icon}</span><span>${escapeHtml(label)}</span>` +
    `${count === null ? "" : `<span class="sb-count">${count}</span>`}</button>`;
}

function renderSidebar() {
  // Looked up per call: the filter vars below initialize before this
  // function's const would, and the early seg-sync renders hit here first.
  const sbNav = document.getElementById("sb-nav");
  if (!sbNav) return;
  const n = (fn) => apps.filter(fn).length;
  const running = n(a => a.running);
  const heroN = $("#sb-hero-n"), heroU = $("#sb-hero-unit");
  if (heroN) heroN.textContent = running;
  if (heroU) heroU.textContent = running === 1 ? "app live" : "apps live";

  const counts = {
    all: apps.length,
    running,
    stopped: apps.length - running,
    pinned: apps.filter(a => pinnedApps.has(a.id)).length,
    wifi: n(a => a.network && !a.desktop),
    local: n(a => !a.network && !a.desktop && a.servedBy !== "launcher"),
    desktop: n(a => a.desktop && !a.cli),
    cli: n(a => a.cli),
    web: n(a => a.servedBy === "launcher" && !a.desktop),
    signed: n(a => a.signature === "vendor"),
  };
  const noCat = !categoryFilter;
  const plainState = noCat && sectionFilter === "all";

  let h = "";
  const appLinks = [
    sbItem("all", "all", svg("all", 16), "All apps", counts.all, plainState && stateFilter === "all"),
    sbItem("state", "running", svg("play", 16), "Running", counts.running, plainState && stateFilter === "running"),
    sbItem("state", "stopped", svg("stop", 16), "Stopped", counts.stopped, plainState && stateFilter === "stopped"),
    sbItem("state", "pinned", svg("pin", 16), "Pinned", counts.pinned, plainState && stateFilter === "pinned"),
  ].join("");
  h += sbBlock("apps", "Apps", appLinks);
  const sectionLinks = [
    sbItem("section", "wifi", svg("wifi", 16), "Wi-Fi", counts.wifi, noCat && sectionFilter === "wifi"),
    sbItem("section", "local", svg("home", 16), "This computer", counts.local, noCat && sectionFilter === "local"),
    sbItem("section", "web", svg("globe", 16), "Web pages", counts.web, noCat && sectionFilter === "web"),
    sbItem("section", "desktop", svg("monitor", 16), "Desktop apps", counts.desktop, noCat && sectionFilter === "desktop"),
    sbItem("section", "cli", svg("terminal", 16), "CLI tools", counts.cli, noCat && sectionFilter === "cli"),
    sbItem("section", "signed", svg("check", 16), "Signed apps", counts.signed, noCat && sectionFilter === "signed"),
  ].join("");
  h += sbBlock("sections", "Sections", sectionLinks);

  // Categories: plain alphabetical (the caption's ↑/↓ toggles direction) —
  // selecting one never reorders the list.
  const cats = new Map();
  for (const a of apps) {
    const c = (a.category || "Tools").trim() || "Tools";
    cats.set(c, (cats.get(c) || 0) + 1);
  }
  const catDir = catSortDir === "desc" ? -1 : 1;
  const catList = [...cats.entries()].sort((x, y) =>
    catDir * x[0].localeCompare(y[0], undefined, { sensitivity: "base" }));
  if (catList.length) {
    const categoryLinks = catList.map(([c, k]) =>
      sbItem("category", c, svg("tag", 16), c, k, categoryFilter === c)).join("");
    const sort = `<button type="button" class="sb-sort" data-sbsort title="Toggle category order" aria-label="Sort categories ${catSortDir === "desc" ? "ascending" : "descending"}">${svg(catSortDir === "desc" ? "sortDesc" : "sortAsc", 12)}</button>`;
    h += sbBlock("categories", "Categories", categoryLinks, sort);
  }

  sbNav.innerHTML = h;
}

// The brand is Home: an open page closes, back to the cards.
document.getElementById("sb-brand").addEventListener("click", () => {
  closeMobileNav();
  if (document.body.classList.contains("page-open")) closePage();
  closeSettings(); // the floating sheet leaves with any navigation
});

const mobileNavToggle = document.getElementById("mobile-nav-toggle");
function closeMobileNav(returnFocus = false) {
  document.body.classList.remove("mobile-nav-open");
  mobileNavToggle.setAttribute("aria-expanded", "false");
  mobileNavToggle.setAttribute("aria-label", "Open navigation");
  if (returnFocus) mobileNavToggle.focus();
}
mobileNavToggle.addEventListener("click", () => {
  const open = !document.body.classList.contains("mobile-nav-open");
  document.body.classList.toggle("mobile-nav-open", open);
  mobileNavToggle.setAttribute("aria-expanded", String(open));
  mobileNavToggle.setAttribute("aria-label", open ? "Close navigation" : "Open navigation");
  if (open) document.querySelector("#sb-nav button")?.focus();
});
document.getElementById("mobile-nav-scrim").addEventListener("click", () => closeMobileNav(true));
document.getElementById("mobile-nav-close").addEventListener("click", (e) => {
  e.stopPropagation();
  closeMobileNav(true);
});
document.querySelector(".sb-foot").addEventListener("click", (e) => {
  if (e.target.closest("button")) closeMobileNav();
});

// ---- Content head: title + status segment + view toggles (Prism pattern) -----
// The title names what the sidebar picked; the segment applies the state
// filter with live counts; the view buttons switch between grid and list.
function renderContentHead(visibleCount, secCounts) {
  const head = document.getElementById("content-head");
  if (!head) return;
  head.hidden = !appsLoaded || !apps.length || document.body.classList.contains("page-open");
  if (head.hidden) return;
  const secName = { wifi: "Wi-Fi", local: "This computer", web: "Web pages",
                    desktop: "Desktop apps", cli: "CLI tools", signed: "Signed apps" }[sectionFilter];
  const stateName = { all: "All apps", running: "Running", stopped: "Stopped", pinned: "Pinned" }[stateFilter] || "All apps";
  $("#ch-title").textContent = categoryFilter || secName || stateName;
  // When a section is picked the count answers for that section, like
  // Prism's "Video — 0 items".
  const shown = secCounts && secCounts[sectionFilter] != null ? secCounts[sectionFilter] : visibleCount;
  $("#ch-sub").textContent = `${shown} item${shown === 1 ? "" : "s"}` +
    (shown !== apps.length ? ` of ${apps.length}` : "");
  const run = apps.filter(a => a.running).length;
  const pinnedN = apps.filter(a => pinnedApps.has(a.id)).length;
  const seg = document.getElementById("ch-seg");
  seg.innerHTML = [["all", "All", apps.length], ["running", "Running", run],
                   ["stopped", "Stopped", apps.length - run], ["pinned", "Pinned", pinnedN]]
    .map(([k, label, n]) =>
      `<button data-chs="${k}" class="${stateFilter === k ? "active" : ""}">${label} <span class="n">${n}</span></button>`)
    .join("");
  document.querySelectorAll("#ch-view [data-view]").forEach(b =>
    b.classList.toggle("active", b.dataset.view === viewMode));
}
document.getElementById("ch-seg").addEventListener("click", (e) => {
  const b = e.target.closest("[data-chs]");
  if (b) applyStateFilter(b.dataset.chs);
});
document.getElementById("ch-view").addEventListener("click", (e) => {
  const b = e.target.closest("[data-view]");
  if (!b || b.dataset.view === viewMode) return;
  viewMode = b.dataset.view;
  try { localStorage.setItem("launcher.viewMode", viewMode); } catch {}
  applyViewMode();
});

document.getElementById("sb-nav").addEventListener("click", (e) => {
  const collapse = e.target.closest("[data-sb-collapse]");
  if (collapse) {
    const key = collapse.dataset.sbCollapse;
    if (collapsedSidebar.has(key)) collapsedSidebar.delete(key); else collapsedSidebar.add(key);
    saveSidebarCollapse();
    renderSidebar();
    return;
  }
  if (e.target.closest("[data-sbsort]")) {
    catSortDir = catSortDir === "desc" ? "asc" : "desc";
    try { localStorage.setItem("appdeck.catSort", catSortDir); } catch {}
    renderSidebar();
    document.querySelector("[data-sbsort]")?.focus();
    return;
  }
  const it = e.target.closest("[data-sb]");
  if (!it) return;
  closeMobileNav();
  // The sidebar is the navigator: any item leaves an open page first.
  if (document.body.classList.contains("page-open")) closePage();
  closeSettings();
  const kind = it.dataset.sb, val = it.dataset.val;
  if (kind === "all") {
    applyStateFilter("all"); applySectionFilter("all"); applyCategory("");
    return;
  }
  if (kind === "state") {
    applyStateFilter(val); applySectionFilter("all"); applyCategory("");
    return;
  }
  if (kind === "section") {
    applySectionFilter(val); applyStateFilter("all"); applyCategory("");
    return;
  }
  if (kind === "category") {
    applyCategory(val); applySectionFilter("all"); applyStateFilter("all");
  }
});

// Category labels on the cards (Category sort) participate too — they only
// ever advertised this via their tooltip.
groupsEl.addEventListener("click", (e) => {
  const c = e.target.closest(".cat-label");
  if (c && c.dataset.cat) { applyCategory(c.dataset.cat); applySectionFilter("all"); applyStateFilter("all"); }
});

// Sidebar shortcuts mirror their existing toolbar actions.
$("#sb-theme").addEventListener("click", () => $("#btn-theme").click());
$("#sb-update").addEventListener("click", () => $("#btn-update-launcher").click());
$("#sb-settings").addEventListener("click", () => $("#btn-gear").click());
$("#sb-quit").addEventListener("click", () => $("#btn-quit").click());

