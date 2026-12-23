// ---- app security (🛡 header button: engines, self-test, deck scan) ----
async function loadSecurity() {
  try {
    const res = await api("/api/security");
    $("#security-engines").innerHTML = (res.engines || []).map(e =>
      `<div style="display:flex;gap:8px;align-items:baseline;padding:4px 0">` +
      `<b style="min-width:130px">${e.ok ? svg("check", 13) : svg("minus", 13)} ${escapeHtml(e.name)}</b>` +
      `<span class="muted">${escapeHtml(e.detail)}</span></div>`).join("");
  } catch (e) { $("#security-engines").innerHTML = `<p class="muted">Could not load: ${e}</p>`; }
}
$("#btn-security").addEventListener("click", () => openSettings("security"));
$("#security-close").addEventListener("click", () => $("#security-overlay").classList.remove("show"));
$("#security-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#security-close").click(); });
$("#security-vtkey-save").addEventListener("click", async () => {
  try {
    await api("/api/launcher-settings", { virusTotalKey: $("#security-vtkey").value.trim() });
    toast("VirusTotal key saved", "ok");
    loadSecurity();
  } catch (e) { toast(`Save failed: ${e}`, "err"); }
});
$("#security-selftest-go").addEventListener("click", async () => {
  const btn = $("#security-selftest-go");
  btn.disabled = true;
  $("#security-selftest-result").textContent = "running…";
  try {
    const res = await api("/api/security/selftest", {});
    const all = res.passed === res.total;
    $("#security-selftest-result").textContent = `passed ${res.passed}/${res.total} tests` + (all ? " ✓" : " — FAILURES BELOW");
    $("#security-selftest-cases").innerHTML = (res.cases || []).map(c =>
      `<div style="display:flex;gap:8px;align-items:baseline;padding:2px 0">` +
      `<span>${c.pass ? svg("check", 13) : svg("close", 13)}</span><b style="min-width:230px">${escapeHtml(c.name)}</b>` +
      `<span class="muted">${c.pass ? escapeHtml(c.expect) : escapeHtml(c.error || "failed")}</span></div>`).join("");
    toast(`Self-test: passed ${res.passed}/${res.total} tests`, all ? "ok" : "err");
  } catch (e) {
    $("#security-selftest-result").textContent = "";
    toast(`Self-test failed to run: ${e}`, "err");
  }
  btn.disabled = false;
});
$("#security-scanall-go").addEventListener("click", async () => {
  const btn = $("#security-scanall-go");
  btn.disabled = true;
  $("#security-scanall-status").textContent = "scanning…";
  try {
    const res = await api("/api/security/scan", {});
    const apps = res.apps || [];
    const flagged = apps.filter(a => a.level === "flagged").length;
    const warned = apps.filter(a => a.level === "warn").length;
    $("#security-scanall-status").textContent =
      `${apps.length} scanned · ${flagged} flagged · ${warned} with warnings`;
    $("#security-results").innerHTML = apps.map(a => {
      const ic = a.level === "flagged" ? svg("warning", 14) : a.level === "warn" ? svg("shield", 14) : svg("check", 14);
      const det = (a.findings || []).map(f => escapeHtml(`(${f.severity}) ${f.detail}`)).join("<br>") || "no findings";
      return `<details style="padding:3px 0;border-bottom:1px solid var(--border)">` +
        `<summary style="cursor:pointer">${ic} <b>${escapeHtml(a.name)}</b> <span class="muted">— ${escapeHtml(a.level)}</span></summary>` +
        `<div class="muted" style="padding:4px 0 8px 24px;font-size:12.5px">${det}</div></details>`;
    }).join("");
    toast(`Deck scan: ${apps.length} apps, ${flagged} flagged`, flagged ? "err" : "ok");
    refresh(); // refresh the cards so the failed badges match
  } catch (e) { $("#security-scanall-status").textContent = ""; toast(`Scan failed: ${e}`, "err"); }
  btn.disabled = false;
});
$("#iconpack-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#iconpack-close").click(); });
$("#background-git-go").addEventListener("click", async () => {
  const url = $("#background-git").value.trim();
  if (!url) return;
  toast("Cloning background…");
  try {
    const res = await api(`/api/backgrounds/import?url=${encodeURIComponent(url)}`);
    const note = $("#background-note");
    note.style.display = ""; note.textContent = res.note || res.error || "";
    toast(res.note || res.error || "imported", res.ok ? "ok" : "err");
    if (res.ok) { $("#background-git").value = ""; await loadBackgrounds(); }
  } catch (e) { toast(`Import failed: ${e}`, "err"); }
});
{
  let backgroundFile = null;
  const fi = document.createElement("input");
  fi.type = "file"; fi.accept = ".zip"; fi.style.display = "none";
  fi.addEventListener("change", () => {
    backgroundFile = fi.files[0] || null;
    $("#background-filename").textContent = backgroundFile ? backgroundFile.name : "";
    $("#background-zip-go").disabled = !backgroundFile;
  });
  $("#background-drop").appendChild(fi);
  $("#background-choose").addEventListener("click", () => fi.click());
  const bdz = $("#background-drop");
  ["dragover", "dragenter"].forEach((ev) => bdz.addEventListener(ev, (e) => { e.preventDefault(); bdz.classList.add("over"); }));
  ["dragleave", "drop"].forEach((ev) => bdz.addEventListener(ev, (e) => { e.preventDefault(); bdz.classList.remove("over"); }));
  bdz.addEventListener("drop", (e) => {
    const f = e.dataTransfer.files[0];
    if (!f) return;
    backgroundFile = f;
    $("#background-filename").textContent = f.name;
    $("#background-zip-go").disabled = false;
  });
  $("#background-zip-go").addEventListener("click", async () => {
    if (!backgroundFile) return;
    toast("Importing background zip…");
    try {
      const res = await fetch(`/api/backgrounds/import?name=${encodeURIComponent(backgroundFile.name.replace(/\.zip$/i, ""))}`, { method: "POST", body: await backgroundFile.arrayBuffer() });
      const out = await res.json();
      const note = $("#background-note");
      note.style.display = ""; note.textContent = out.note || out.error || "";
      toast(out.note || out.error || "imported", out.ok ? "ok" : "err");
      if (out.ok) { backgroundFile = null; $("#background-filename").textContent = ""; $("#background-zip-go").disabled = true; await loadBackgrounds(); }
    } catch (e) { toast(`Import failed: ${e}`, "err"); }
  });
}

// platformMismatch inspects a file or asset name for OS/arch markers and
// returns a warning string when it clearly was not built for this launcher
// ("", or an empty/unknown name, means no opinion). Best-effort pre-flight:
// the server still verifies the actual binary headers after upload.
function platformMismatch(name) {
  if (!name) return "";
  const n = name.toLowerCase();
  const markers = {
    darwin:  ["macos", "darwin", "osx", ".dmg"],
    windows: ["windows", "win32", "win64", ".exe", ".msi"],
    linux:   ["linux", ".appimage", ".deb", ".rpm"],
  };
  let fileOS = null;
  for (const [os, marks] of Object.entries(markers)) {
    if (marks.some(m => n.includes(m))) { fileOS = os; break; }
  }
  if (fileOS && hostOS && fileOS !== hostOS) {
    return `This looks like a ${fileOS} build, but this launcher runs on ${hostOS}.`;
  }
  // Arch markers (checked only within the right OS — a "windows-arm64"
  // name on a darwin host is already reported above).
  const isArm = n.includes("arm64") || n.includes("aarch64");
  const isAmd = n.includes("amd64") || n.includes("x86_64") || n.includes("x64");
  const is386 = n.includes("386") || n.includes("i686");
  const universal = n.includes("universal");
  if (hostArch && (isArm || isAmd || is386) && !universal) {
    const arm64 = hostArch === "arm64", amd64 = hostArch === "amd64";
    const compatible = (isArm && arm64) || (isAmd && amd64) ||
      (is386 && amd64) ||                    // 32-bit x86 runs on amd64
      (isAmd && arm64 && hostOS === "darwin"); // Rosetta 2 runs amd64 on arm64 Macs
    if (!compatible) {
      return `This looks like a ${fileOS || hostOS} ${isArm ? "arm64" : is386 ? "386" : "amd64"} build, but this launcher runs on ${hostOS}/${hostArch}.`;
    }
  }
  return "";
}

// confirmPlatform checks a file name pre-flight and, on a mismatch, asks
// the user whether to continue anyway. Returns false when declined.
async function confirmPlatform(name, what) {
  const warn = platformMismatch(name);
  if (!warn) return true;
  return uiConfirm(`${warn}\n\nIt will most likely fail to install or run.\n\nContinue with ${what || name} anyway?`, { title: "Platform mismatch", okText: "Continue anyway" });
}

// flavorWarning describes a cross-line pick — plain launcher (folder mode)
// vs all-in-one single-file build: installing it switches this install to
// the other release line, which changes where the deck lives. "" when the
// lines agree.
function flavorWarning(info) {
  if (!info || !info.flavorMismatch) return "";
  const line = (f) => f === "aio" ? "the all-in-one single-file build" : "the plain launcher (folder mode)";
  return `Release ${info.tag} is ${line(info.flavor)}, but this install runs ${line(info.runningFlavor)} — installing it switches release lines.`;
}
// confirmFlavor is the click-time gate for a cross-line install, the same
// shape confirmPlatform gives wrong-platform files.
async function confirmFlavor(info) {
  const warn = flavorWarning(info);
  if (!warn) return true;
  return uiConfirm(`${warn}\n\nContinue anyway?`, { title: "Switch release line", okText: "Continue anyway" });
}

// ---- launcher self-update (⚙ ▸ ⬆ Update launcher…) — two ways ----
{
  let updateFile = null;

let ghInfo = null; // last /api/update/check response
const updateCheckDay = 24 * 60 * 60 * 1000;
const updateCheckPreferenceKey = "launcher.updateCheckEnabled";
const updateCheckTimeKey = "launcher.updateCheckAt";
const updateCheckResultKey = "launcher.updateCheckResult";
let updateCheckPromise = null;
const readCachedUpdate = () => {
  try {
    const info = JSON.parse(localStorage.getItem(updateCheckResultKey) || "null");
    return info && typeof info === "object" ? info : null;
  } catch { return null; }
};
const parseSemver = (tag) => {
  const m = String(tag || "").match(/(\d+)\.(\d+)\.(\d+)/);
  return m ? [Number(m[1]), Number(m[2]), Number(m[3])] : null;
};
const isOlderVersion = (candidateTag, currentTag) => {
  const a = parseSemver(candidateTag), b = parseSemver(currentTag);
  if (!a || !b) return false;
  for (let i = 0; i < 3; i++) {
    if (a[i] !== b[i]) return a[i] < b[i];
  }
  return false;
};
const isRunningRelease = (tag) => !!tag && (tag === updateBannerState.running || tag === hostRelease || (typeof hostVersion !== "undefined" && tag === hostVersion));
const clearCachedUpdate = () => {
  updateBannerState.check = null;
  try {
    localStorage.removeItem(updateCheckResultKey);
    localStorage.removeItem(updateCheckTimeKey);
  } catch {}
  const badge = $("#sb-update-badge"), button = $("#sb-update");
  if (badge) badge.hidden = true;
  if (button) {
    button.title = "Update AppDeck launcher";
    button.setAttribute("aria-label", "Update launcher");
  }
};
const isStaleUpdateCheck = (info) => {
  if (!info) return false;
  if (info.flavorMismatch) return true;
  if (isRunningRelease(info.tag)) return true;
  const running = updateBannerState.running || hostRelease;
  if (running && (info.runningRelease || "") !== running) return true;
  if (running && isOlderVersion(info.tag, running)) return true;
  return false;
};
const applyUpdateBadge = (info) => {
  if (isStaleUpdateCheck(info)) {
    clearCachedUpdate();
    renderUpdateBanner();
    return;
  }
  const badge = $("#sb-update-badge"), button = $("#sb-update");
  const available = !!(info && info.found && info.asset && !info.upToDate);
  badge.hidden = !available;
  button.title = available ? `Update available: ${info.tag}` : "Update AppDeck launcher";
  button.setAttribute("aria-label", available ? `Update launcher; version ${info.tag} available` : "Update launcher");
  if (info && !info.error) updateBannerState.check = info;
  renderUpdateBanner();
};
const saveUpdateCheck = (info) => {
  if (!info || info.error || info.flavorMismatch) return;
  const running = updateBannerState.running || hostRelease || info.runningRelease || "";
  if (running && isOlderVersion(info.tag, running)) return;
  const checked = { ...info, checkedAt: Date.now() };
  try {
    localStorage.setItem(updateCheckResultKey, JSON.stringify(checked));
    localStorage.setItem(updateCheckTimeKey, String(checked.checkedAt));
  } catch {}
  applyUpdateBadge(checked);
};
let stagedUpdateToken = "";
let stagedUpdateSource = "";
let stagedUpdateButton = null;
let stagedUpdateButtonLabel = "";
let stagedUpdateFile = null;
const resetStagedUpdate = () => {
  if (stagedUpdateButton) stagedUpdateButton.textContent = stagedUpdateButtonLabel;
  stagedUpdateButton = null;
  stagedUpdateButtonLabel = "";
  stagedUpdateFile = null;
  stagedUpdateToken = "";
  stagedUpdateSource = "";
};
const updateProgress = (message, state = "busy", cancellable = false) => {
  const box = $("#update-progress");
  box.hidden = !message;
  box.classList.remove("busy", "error", "success");
  $("#update-cancel").hidden = !message || !cancellable;
  if (!message) {
    box.removeAttribute("aria-busy");
    return;
  }
  box.classList.add(state);
  box.setAttribute("aria-busy", state === "busy" ? "true" : "false");
  $("#update-progress-text").textContent = message;
};
const acceptStagedUpdate = (result, button, file = null) => {
  if (!result.ok || !result.token) throw new Error(result.error || "The update package could not be staged.");
  stagedUpdateToken = result.token;
  stagedUpdateSource = result.source || "";
  stagedUpdateButton = button;
  stagedUpdateButtonLabel = button.textContent;
  stagedUpdateFile = file;
  button.textContent = "Install now";
  const source = result.source ? ` (${result.source})` : "";
  updateProgress(`Package downloaded and validated${source}. Install now to replace the launcher, or cancel to discard it.`, "success", true);
};
const prepareUpdate = async (request, button, message, file = null) => {
  if (stagedUpdateToken) {
    await cancelStagedUpdate();
    if (stagedUpdateToken) return false;
  }
  button.disabled = true;
  updateProgress(message);
  try {
    acceptStagedUpdate(await request(), button, file);
    return true;
  } catch (e) {
    updateProgress(`Could not prepare update: ${e}`, "error");
    toast(`Update preparation failed: ${e}`, "err");
    return false;
  } finally { button.disabled = false; }
};
const cancelStagedUpdate = async () => {
  if (!stagedUpdateToken) return;
  const token = stagedUpdateToken;
  const cancel = $("#update-cancel");
  cancel.disabled = true;
  try {
    const result = await api("/api/update?phase=cancel", { token });
    if (!result.ok) throw new Error(result.error || "The staged update could not be canceled.");
    resetStagedUpdate();
    updateProgress("Staged update canceled. The installed launcher was not changed.", "success");
    return true;
  } catch (e) {
    updateProgress(`Could not cancel staged update: ${e}`, "error", true);
    return false;
  } finally { cancel.disabled = false; }
};
const commitStagedUpdate = async (button, restart = false) => {
  if (!stagedUpdateToken) return;
  const token = stagedUpdateToken;
  const file = stagedUpdateFile;
  button.disabled = true;
  updateProgress("Installing the validated launcher. This final step cannot be canceled.");
  try {
    const result = await api("/api/update?phase=commit", { token, restart });
    if (!result.ok) {
      updateProgress(`Install failed: ${result.error || "unknown error"}. You can retry or cancel the staged package.`, "error", true);
      return;
    }
    if (button.id === "update-go" && file && updateFile === file) {
      updateFile = null;
      $("#update-filename").textContent = "";
    }
    resetStagedUpdate();
    clearCachedUpdate();
    updateBannerState.pending = result.pendingRelease || updateBannerState.pending;
    renderUpdateBanner();
    if (result.restarting) {
      // The launcher is already handing over; ride the restart to a reload.
      updateProgress("Update installed — restarting AppDeck…", "success");
      if (await awaitNewLauncher(hostStarted)) {
        toast("New launcher is up — reloading the dashboard", "ok");
        location.reload();
      } else {
        updateProgress("The new launcher did not come up — check the launcher log, or restart from the prompt.", "error", true);
        await offerUpdateRestart(result.note || "Launcher updated.");
      }
      return;
    }
    if (result.restartError) {
      updateProgress(`Installed, but the automatic restart failed: ${result.restartError}`, "error");
    } else {
      updateProgress("Update installed. Choose Restart Now or Later to finish.", "success");
    }
    await offerUpdateRestart(result.note || "Launcher updated.");
  } catch (e) {
    updateProgress(`Could not confirm the update result. Check the running version before retrying. (${e})`, "error", true);
    toast(`Update failed: ${e}`, "err");
  } finally { button.disabled = false; }
};
$("#update-cancel").addEventListener("click", cancelStagedUpdate);
const updateCheckInput = $("#update-auto-check");
try { updateCheckInput.checked = localStorage.getItem(updateCheckPreferenceKey) === "1"; } catch {}
const cachedUpdateInfo = readCachedUpdate();
if (cachedUpdateInfo) applyUpdateBadge(cachedUpdateInfo);

  // offerUpdateRestart: after a successful self-update, hand the dashboard
  // to the new launcher. Confirms (skip in the native window — its WKWebView
  // shows no confirm dialogs), asks the dying launcher to spawn its
  // replacement, then polls until the fresh one answers and reloads.
  // Cancel = "Later": the running launcher's process identity (its boot
  // time — the version string alone never changes across a dev restart)
  // is remembered per browser, and a reminder bar (restartFlow behind ⏻)
  // returns on every load while that same process is still serving.
  const pendingKey = "launcher.pendingRestart";
  const restartFlow = async () => {
    try { localStorage.removeItem(pendingKey); } catch {}
    $("#update-pending").hidden = true;
    toast("Restarting AppDeck…", "ok");
    try { await api("/api/restart", {}); } catch { /* server already going away */ }
    if (await awaitNewLauncher(hostStarted)) { toast("New launcher is up — reloading the dashboard", "ok"); location.reload(); }
    else toast("Still waiting for the new launcher — reopen the dashboard in a moment", "err");
  };
  // awaitNewLauncher polls until a launcher whose boot time differs from
  // oldStarted answers /api/health — the old one keeps serving for a moment
  // after a restart request, so identity, not reachability, is the signal.
  const awaitNewLauncher = async (oldStarted) => {
    for (let i = 0; i < 90; i++) {
      await new Promise((res) => setTimeout(res, 1000));
      try {
        const h = await api("/api/health");
        if (h && h.ok && (!oldStarted || Number(h.started) !== Number(oldStarted))) return true;
      } catch { /* still down */ }
    }
    return false;
  };
  const offerUpdateRestart = async (note) => {
    // A styled dialog instead of confirm(): the native window's WKWebView
    // shows no confirm dialogs, so asking there used to auto-restart
    // without offering Later. The dialog that triggered this (⬆ Update
    // launcher) is still open and stacks above this prompt — both are
    // fixed overlays at z-index 50 and this one sits earlier in the DOM —
    // so it is closed here first, and #restart-overlay carries a higher
    // z-index for any other caller.
    $("#update-overlay").classList.remove("show");
    $("#restart-note").textContent = note || "Launcher updated.";
    $("#restart-overlay").classList.add("show");
  };
  $("#restart-now").addEventListener("click", () => {
    $("#restart-overlay").classList.remove("show");
    restartFlow();
  });
  const restartLater = async () => {
    $("#restart-overlay").classList.remove("show");
    try {
      const h = await api("/api/health");
      localStorage.setItem(pendingKey, String(h.started || h.version || "unknown"));
    } catch { /* the reminder bar needs the identity only to clear itself later */ }
    $("#update-pending").hidden = false;
  };
  $("#restart-later").addEventListener("click", restartLater);
  $("#restart-close").addEventListener("click", restartLater);
  $("#restart-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) restartLater(); });
  const checkPendingRestart = async () => {
    let h = null;
    try { h = await api("/api/health"); } catch { return; /* launcher down — nothing to show */ }
    if (!h) return;
    if (h.started) hostStarted = h.started;
    if (h.release) hostRelease = h.release;
    updateBannerState.pending = h.pendingRelease || "";
    updateBannerState.running = h.release || "";
    renderUpdateBanner();
    if (h.pendingRelease) { $("#update-pending").hidden = false; return; }
    // Older flow: a "Later" on the restart prompt is remembered per browser
    // and cleared once a different launcher process is serving.
    let pending = null;
    try { pending = localStorage.getItem(pendingKey); } catch {}
    if (!pending) return;
    const current = String(h.started || h.version || "unknown");
    if (current === pending) $("#update-pending").hidden = false;
    else { try { localStorage.removeItem(pendingKey); } catch {} }
  };
  checkPendingRestart();
  $("#update-pending-go").addEventListener("click", restartFlow);
  $("#update-pending-later").addEventListener("click", () => { $("#update-pending").hidden = true; });

  // ---- update banner: the Prism-style strip on the deck --------------------
  // Two states, server truth wins: a release this very process installed that
  // is waiting for its restart ("Restart & update" = the restart), and a
  // ready release from the update checks ("Restart & update" = download,
  // install and restart in one click). ✕ dismisses until the state changes.
  const bannerDismissKey = "launcher.updateBannerDismissed";
  const bannerGo = $("#update-banner-go");
  const oneClickUpdate = async (info) => {
    if (stagedUpdateToken) { await commitStagedUpdate(bannerGo, true); return; }
    if (!info || !info.asset) return;
    if (!(await confirmPlatform(info.asset.name, `release ${info.tag}`))) return;
    if (!(await confirmFlavor(info))) return;
    bannerGo.disabled = true;
    const label = bannerGo.textContent;
    bannerGo.textContent = "Downloading…";
    updateProgress(`Downloading ${info.tag} and validating it…`);
    let result;
    try {
      result = await api("/api/update?phase=prepare", { source: "github", tag: info.tag, stall: 10 });
    } catch (e) { result = { ok: false, error: String(e) }; }
    bannerGo.disabled = false;
    bannerGo.textContent = label;
    if (!result.ok || !result.token) {
      updateProgress(`Could not prepare update: ${result.error || "unknown error"}`, "error", true);
      toast(`Update preparation failed: ${result.error || "unknown error"}`, "err");
      return;
    }
    stagedUpdateToken = result.token;
    stagedUpdateSource = result.source || "";
    await commitStagedUpdate(bannerGo, true);
  };
  renderUpdateBanner = () => {
    const banner = $("#update-banner");
    if (!banner) return;
    let dismissed = "";
    try { dismissed = sessionStorage.getItem(bannerDismissKey) || ""; } catch {}
    const st = updateBannerState;
    if (st.pending) {
      if (dismissed === "installed:" + st.pending) { banner.hidden = true; return; }
      $("#update-banner-title").textContent = `AppDeck ${st.pending} is installed.`;
      $("#update-banner-sub").textContent = ` You are running ${st.running || hostVersion}. Restart to finish the update.`;
      const bar = $("#update-pending-text");
      if (bar) bar.textContent = `Update installed — restart AppDeck to run ${st.pending}`;
      $("#update-banner-whatsnew").hidden = true;
      bannerGo.textContent = "Restart & update";
      bannerGo.disabled = false;
      bannerGo.onclick = () => restartFlow();
      banner.hidden = false;
      return;
    }
    if (st.check && isStaleUpdateCheck(st.check)) {
      clearCachedUpdate();
    }
    const info = st.check;
    if (info && info.found && info.asset && !info.upToDate && !info.error) {
      if (dismissed === "ready:" + info.tag) { banner.hidden = true; return; }
      $("#update-banner-title").textContent = `AppDeck ${info.tag} is ready.`;
      const fm = flavorWarning(info);
      $("#update-banner-sub").textContent = ` You have ${info.current || hostVersion}.` + (fm ? ` ${fm}` : "");
      $("#update-banner-whatsnew").hidden = !(info.notes || info.releaseURL);
      bannerGo.textContent = "Restart & update";
      bannerGo.disabled = false;
      bannerGo.onclick = () => oneClickUpdate(info);
      banner.hidden = false;
      return;
    }
    banner.hidden = true;
  };
  $("#update-banner-close").addEventListener("click", () => {
    const st = updateBannerState;
    const key = st.pending ? "installed:" + st.pending
      : st.check && st.check.tag && !st.check.upToDate ? "ready:" + st.check.tag : "";
    if (key) { try { sessionStorage.setItem(bannerDismissKey, key); } catch {} }
    $("#update-banner").hidden = true;
  });
  $("#update-banner-whatsnew").addEventListener("click", (e) => {
    e.preventDefault();
    if (updateBannerState.check) showWhatsNew(updateBannerState.check);
  });
  const setNote = (t) => { const n = $("#update-note"); n.style.display = t ? "" : "none"; n.textContent = t || ""; };
  const setChannel = async (ch, save) => {
    $("#update-github-pane").style.display = ch === "github" ? "" : "none";
    $("#update-local-pane").style.display = ch === "local" ? "" : "none";
    $("#update-ch-github").classList.toggle("on", ch === "github");
    $("#update-ch-local").classList.toggle("on", ch === "local");
    if (!save) return;
    try {
      const cur = await api("/api/launcher-settings");
      await api("/api/launcher-settings", { ...cur, updateChannel: ch });
    } catch { /* persistence is best-effort */ }
  };
  const openUpdate = async (autoCheck = false) => {
    closeSettings();
    openPage("update-overlay");
    ghInfo = null;
    $("#update-gh-box").style.display = "none";
    $("#update-check").disabled = false;
    $("#update-tag").value = "";
    setNote("");
    if (stagedUpdateToken) {
      const source = stagedUpdateSource ? ` (${stagedUpdateSource})` : "";
      updateProgress(`A validated package is staged${source}. Install now to replace the launcher, or cancel to discard it.`, "success", true);
    } else updateProgress("");
    try {
      const h = await api("/api/health");
      const ver = h.release || h.version || "dev";
      $("#update-current").textContent = h.release && h.version ? `Running version: ${h.release} (${h.version})` : `Running version: ${ver}`;
    } catch {}
    try {
      const s = await api("/api/launcher-settings");
      await setChannel(s.updateChannel === "local" ? "local" : "github", false);
      if (autoCheck && s.updateChannel !== "local") {
        await ghCheck("");
        return;
      }
      const cached = readCachedUpdate();
      if (s.updateChannel !== "local" && cached) {
        ghInfo = cached;
        if (cached.releases) ghReleases = cached.releases;
        const fl = cached.flavor || cached.runningFlavor || (hostMode === "single-file" ? "aio" : "plain");
        $("#update-flavor").value = fl === "aio" ? "aio" : "plain";
        populateVersionDropdown(cached.tag || "");
        $("#update-gh-box").style.display = "";
        $("#update-tag").value = ghInfo.tag || "";
        ghRender();
      }
    } catch { await setChannel("github", false); }
  };
  openUpdateDialog = openUpdate;
  $("#btn-update-launcher").addEventListener("click", () => openUpdate(false));
  $("#update-close").addEventListener("click", () => $("#update-overlay").classList.remove("show"));
  $("#update-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#update-close").click(); });
  $("#update-ch-github").addEventListener("click", () => setChannel("github", true));
  $("#update-ch-local").addEventListener("click", () => setChannel("local", true));

  // GitHub channel: check → pick a tag (dropdown or typed, downgrades
  // included) → load its asset → download & install.
  const ghRender = () => {
    const info = $("#update-gh-info"), inst = $("#update-gh-install");
    inst.disabled = true;
    if (!ghInfo) { info.textContent = ""; return; }
    if (ghInfo.error) { info.textContent = ghInfo.error; return; }
    if (!ghInfo.found) { info.textContent = "No releases published yet."; return; }
    const a = ghInfo.asset;
    const pm = a ? platformMismatch(a.name) : "";
    const fm = flavorWarning(ghInfo);
    const latest = ghInfo.latest || ghInfo.tag;
    const runLabel = ghInfo.runningFlavor === "aio" ? " (all-in-one)" : ghInfo.runningFlavor === "plain" ? " (plain)" : "";
    info.innerHTML = `AppDeck ${escapeHtml(ghInfo.current || "?")}${runLabel} → <b>${escapeHtml(ghInfo.tag)}</b>` +
      `<br>${escapeHtml(ghInfo.platform || "?")}/${escapeHtml(ghInfo.architecture || "?")}` +
      (a ? ` · ${escapeHtml(a.name)} · ${(a.size / 1048576).toFixed(1)} MB` : "") +
      (ghInfo.isLatest === false ? `<br><span class="update-warning">Older release selected; latest is ${escapeHtml(latest)}. Installing may downgrade AppDeck.</span>` : "") +
      (ghInfo.notes
        ? `<details class="update-notes"><summary>What's changed in ${escapeHtml(ghInfo.tag)}</summary><pre>${escapeHtml(ghInfo.notes)}</pre></details>`
        : "") +
      (ghInfo.releaseURL ? `<br><a href="${escapeHtml(ghInfo.releaseURL)}" target="_blank" rel="noopener">Release notes on GitHub</a>` : "") +
      (fm ? `<br><span class="update-warning">${svg("warning", 12)} ${escapeHtml(fm)}</span>` : "") +
      (pm ? `<br><span class="update-error">${svg("warning", 12)} ${escapeHtml(pm)}</span>` : "");
    inst.disabled = !a || !!ghInfo.upToDate;
    if (ghInfo.upToDate) info.innerHTML += "<br>This release is already installed.";
  };
  let ghReleases = [];
  const releaseTagFlavor = (tag) => String(tag || "").toLowerCase().startsWith("aio-") ? "aio" : "plain";
  const populateVersionDropdown = (selectedTag = "") => {
    const flavorSel = $("#update-flavor");
    const verSel = $("#update-version-select");
    if (!flavorSel || !verSel) return;
    const fl = flavorSel.value || "plain";
    const matching = ghReleases.filter((t) => releaseTagFlavor(t) === fl).slice(0, 5);
    verSel.innerHTML = matching.map((t, i) =>
      `<option value="${escapeHtml(t)}">${escapeHtml(t)}${i === 0 ? " (latest)" : ""}</option>`
    ).join("") + `<option value="">Other version…</option>`;
    if (selectedTag && matching.includes(selectedTag)) {
      verSel.value = selectedTag;
    } else if (selectedTag) {
      verSel.value = "";
    } else if (matching.length > 0) {
      verSel.value = matching[0];
    }
  };
  const ghCheck = async (tag, flavor = "") => {
    if (stagedUpdateToken && !(await cancelStagedUpdate())) return;
    $("#update-gh-box").style.display = "";
    $("#update-gh-info").textContent = "Checking for a release…";
    $("#update-check").disabled = true;
    setNote("");
    updateProgress("Checking GitHub releases…");
    const fl = flavor || ($("#update-flavor") ? $("#update-flavor").value : "") || (hostMode === "single-file" ? "aio" : "plain");
    if ($("#update-flavor") && !flavor && !tag) {
      $("#update-flavor").value = fl === "aio" ? "aio" : "plain";
    }
    const qs = [];
    if (tag) qs.push(`tag=${encodeURIComponent(tag)}`);
    if (fl) qs.push(`flavor=${encodeURIComponent(fl)}`);
    try {
      ghInfo = await api("/api/update/check" + (qs.length ? `?${qs.join("&")}` : ""));
      if (ghInfo.releases) {
        ghReleases = ghInfo.releases;
      }
      if (ghInfo.tag) {
        $("#update-tag").value = ghInfo.tag;
      }
      populateVersionDropdown(ghInfo.tag || "");
      ghRender();
      if (!tag) saveUpdateCheck(ghInfo);
      if (ghInfo.error) updateProgress(ghInfo.error, "error");
      else if (ghInfo.upToDate) updateProgress(`You're up to date — AppDeck ${ghInfo.tag || hostRelease || hostVersion} is the latest release.`, "success");
      else updateProgress("");
    } catch (e) {
      setNote(`Check failed: ${e}`);
      updateProgress(`Check failed: ${e}`, "error");
    } finally { $("#update-check").disabled = false; }
  };
  const checkLauncherUpdates = async (force = false) => {
    if (!updateCheckInput.checked) return;
    if (updateCheckPromise) return updateCheckPromise;
    let lastCheck = 0;
    try { lastCheck = Number(localStorage.getItem(updateCheckTimeKey)) || 0; } catch {}
    if (!force && Date.now() - lastCheck < updateCheckDay) return;
    updateCheckPromise = (async () => {
      try {
        const settings = await api("/api/launcher-settings");
        if (settings.updateChannel !== "local") {
          const result = await api("/api/update/check");
          if (!result.error) {
            ghInfo = result;
            saveUpdateCheck(result);
            if ($("#update-overlay").classList.contains("show")) {
              $("#update-gh-box").style.display = "";
              $("#update-tag").value = result.tag || "";
              ghRender();
            }
          }
        }
      } catch {
        // A failed automatic check is quiet and can be retried on the next daily check.
      } finally {
        try { localStorage.setItem(updateCheckTimeKey, String(Date.now())); } catch {}
        updateCheckPromise = null;
      }
    })();
    return updateCheckPromise;
  };
  updateCheckInput.addEventListener("change", () => {
    try { localStorage.setItem(updateCheckPreferenceKey, updateCheckInput.checked ? "1" : "0"); } catch {}
    if (updateCheckInput.checked) void checkLauncherUpdates(true);
  });
  setTimeout(() => { void checkLauncherUpdates(); }, 1200);
  $("#update-check").addEventListener("click", () => { $("#update-tag").value = ""; ghCheck("", $("#update-flavor").value); });
  $("#update-flavor").addEventListener("change", () => {
    const fl = $("#update-flavor").value;
    populateVersionDropdown("");
    const picked = $("#update-version-select").value || "";
    $("#update-tag").value = picked;
    ghCheck(picked, fl);
  });
  $("#update-version-select").addEventListener("change", () => {
    const picked = $("#update-version-select").value;
    if (!picked) { $("#update-tag").focus(); return; }
    $("#update-tag").value = picked;
    ghCheck(picked, $("#update-flavor").value);
  });
  let tagLookupTimer = null;
  $("#update-tag").addEventListener("input", () => {
    clearTimeout(tagLookupTimer);
    const val = $("#update-tag").value.trim();
    if (!val) return;
    tagLookupTimer = setTimeout(() => { ghCheck(val, $("#update-flavor").value); }, 500);
  });
  $("#update-tag-fetch").addEventListener("click", () => { clearTimeout(tagLookupTimer); ghCheck($("#update-tag").value.trim(), $("#update-flavor").value); });
  $("#update-tag").addEventListener("change", () => { clearTimeout(tagLookupTimer); ghCheck($("#update-tag").value.trim(), $("#update-flavor").value); });
  $("#update-gh-install").addEventListener("click", async () => {
    const button = $("#update-gh-install");
    if (stagedUpdateToken) { await commitStagedUpdate(button); return; }
    if (!ghInfo || !ghInfo.asset) return;
    if (!(await confirmPlatform(ghInfo.asset.name, `release ${ghInfo.tag}`))) return;
    if (!(await confirmFlavor(ghInfo))) return;
    await prepareUpdate(
      () => api("/api/update?phase=prepare", {
        source: "github",
        tag: (ghInfo && ghInfo.tag) || $("#update-tag").value.trim(),
        flavor: $("#update-flavor").value,
        stall: parseInt($("#update-stall").value, 10) || 0,
      }),
      button,
      "Downloading and validating the selected release…",
    );
  });

  // Deck rebuild: regenerate missing app.json manifests from the installed
  // folders (after an update shrank the deck), optionally importing app
  // folders from an external path.
  $("#rebuild-go").addEventListener("click", async () => {
    const btn = $("#rebuild-go");
    btn.disabled = true;
    const note = $("#rebuild-note");
    note.style.display = "";
    note.textContent = "Rebuilding…";
    try {
      const res = await api("/api/deck/rebuild", { path: $("#rebuild-path").value.trim() });
      if (res.ok) {
        const parts = [];
        if (res.generated) parts.push(`${res.generated} manifest(s) generated`);
        if (res.imported) parts.push(`${res.imported} folder(s) imported`);
        note.textContent = parts.length
          ? `Deck rebuilt: ${parts.join(", ")}.`
          : "Nothing to do — every installed folder already has an app.json.";
        if (res.notes && res.notes.length) note.textContent += "\n" + res.notes.join("\n");
        await refresh();
        toast("Deck rebuilt", "ok");
      } else {
        note.textContent = res.error || "Rebuild failed";
        toast(res.error || "Rebuild failed", "err");
      }
    } catch (e) { note.textContent = `Rebuild failed: ${e}`; }
    btn.disabled = false;
  });

  // …or the classic upload: drop / choose a zip.
  const udz = $("#update-drop");
  const fi = document.createElement("input");
  fi.type = "file"; fi.accept = ".zip"; fi.style.display = "none";
  fi.addEventListener("change", async () => {
    const chosen = fi.files[0] || null;
    if (stagedUpdateFile && stagedUpdateFile !== chosen && !(await cancelStagedUpdate())) return;
    updateFile = chosen;
    $("#update-filename").textContent = updateFile ? updateFile.name : "";
    $("#update-go").disabled = !updateFile;
    if (updateFile) { const w = platformMismatch(updateFile.name); if (w) toast(w + " — it will fail at install time", "err"); }
  });
  $("#update-drop").appendChild(fi);
  $("#update-choose").addEventListener("click", () => fi.click());
  ["dragover", "dragenter"].forEach((ev) => udz.addEventListener(ev, (e) => { e.preventDefault(); udz.classList.add("over"); }));
  ["dragleave", "drop"].forEach((ev) => udz.addEventListener(ev, (e) => { e.preventDefault(); udz.classList.remove("over"); }));
  udz.addEventListener("drop", async (e) => {
    const f = e.dataTransfer.files[0];
    if (!f) return;
    if (stagedUpdateFile && stagedUpdateFile !== f && !(await cancelStagedUpdate())) return;
    updateFile = f;
    $("#update-filename").textContent = f.name;
    $("#update-go").disabled = false;
    { const w = platformMismatch(f.name); if (w) toast(w + " — it will fail at install time", "err"); }
  });
  $("#update-go").addEventListener("click", async () => {
    const button = $("#update-go");
    if (stagedUpdateToken) { await commitStagedUpdate(button); return; }
    if (!updateFile) return;
    if (!(await confirmPlatform(updateFile.name, updateFile.name))) return;
    const file = updateFile;
    await prepareUpdate(
      async () => {
        const res = await fetch("/api/update?phase=prepare", { method: "POST", body: await file.arrayBuffer() });
        return res.json();
      },
      button,
      "Uploading, validating, and staging the selected launcher…",
      file,
    );
  });
}

// ---- storage (💾) ----
{
  const storageBytes = (n) => {
    if (!Number.isFinite(n) || n <= 0) return "0 B";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let v = n;
    let i = 0;
    while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
    return `${v >= 10 || i === 0 ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`;
  };
  const refreshStorage = async () => {
    try {
      const out = await api("/api/storage");
      const node = $("#storage-status");
      const warn = $("#storage-warning");
      node.textContent = `Current data dir: ${out.dataDir || "(unset)"}\nDefault dir: ${out.defaultDir || "(unset)"}\nSize: ${storageBytes(out.bytes || 0)}`;
      if (out.warning) {
        warn.textContent = out.warning;
        warn.style.display = "";
      } else {
        warn.textContent = "";
        warn.style.display = "none";
      }
      $("#storage-note").style.display = "none";
      $("#storage-note").textContent = "";
    } catch (e) {
      $("#storage-status").textContent = `Storage status unavailable: ${e}`;
    }
  };
  const openStorage = async () => {
    $("#deck-overlay").classList.remove("show");
    closeSettings();
    $("#storage-overlay").classList.add("show");
    await refreshStorage();
  };
  $("#menu-storage").addEventListener("click", () => openStorage());
  $("#storage-close").addEventListener("click", () => $("#storage-overlay").classList.remove("show"));
  $("#storage-overlay").addEventListener("click", (e) => { if (e.target === e.currentTarget) $("#storage-close").click(); });
  $("#storage-move").addEventListener("click", async () => {
    try {
      toast("Choose the destination folder in the dialog…");
      const out = await api("/api/pick-path", { tool: "storage", kind: "install" });
      if (out.error) {
        if (out.error !== "cancelled") toast(out.error, "err");
        return;
      }
      const res = await api("/api/storage/move", { path: out.path });
      const note = $("#storage-note");
      note.style.display = "";
      note.textContent = res.note || res.error || "Storage move failed.";
      if (res.ok) {
        toast("Storage move queued — restart AppDeck to use the new location", "ok");
      } else {
        toast(res.error || "Storage move failed", "err");
      }
      await refreshStorage();
    } catch (e) {
      const note = $("#storage-note");
      note.style.display = "";
      note.textContent = `Move failed: ${e}`;
      toast(`Storage move failed: ${e}`, "err");
    }
  });
}

