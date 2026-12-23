const POLL_MS = 4000;
let apps = [];
// Boot-time frame (injected by serveIndex): the native darwin window gets
// the mac-frame layout from the first paint — /api/health answers too late.
try {
  if (window.__bootFrame && window.__bootFrame.os === "darwin" && window.__bootFrame.window === "native") {
    document.body.classList.add("mac-frame");
  }
} catch {}
// Filter state lives here from the very top: the seg-sync code below
// renders on init, and the sidebar reads all three variables — they must
// never sit in the temporal dead zone when a render fires.
let stateFilter = "all";
let sectionFilter = "all";
let categoryFilter = "";
let busy = new Set();      // ids with an action in flight
let logApp = null;         // id whose logs are shown in the modal
let hostWindow = "browser"; // how this dashboard is hosted: native|app|browser|none
let hostOS = "";            // the launcher's OS (darwin/windows/linux) — gates OS-specific buttons
let hostArch = "";          // the launcher's arch (amd64/arm64/386) — pre-flight platform checks
let hostMode = "";          // "single-file" when every app lives inside the executable
let hostStarted = 0;        // the serving launcher's boot time — a restart hands over to a new process
let hostVersion = "dev";    // build stamp reported by /api/health
let hostRelease = "";       // release tag the running launcher reports ("" for dev builds)
// Update banner state, filled from /api/health (a pending install) and the
// update checks (a ready release). The launcher-update block below installs
// the renderer that turns this into the on-deck strip.
const updateBannerState = { pending: "", running: "", check: null };
let renderUpdateBanner = () => {};
let openUpdateDialog = null;

// Where apps open on "Open": as a tab inside this dashboard window (default),
// in a separate window, or as a tab in the default browser (from the native
// launcher window a browser-tab request goes through /api/open, because the
// WebView2 window itself has no tabs). The button and openApp() are wired
// further down, after the helpers are defined.
let openMode = "intab";
try {
  openMode = localStorage.getItem("launcher.openMode") || "intab";
  if (openMode === "tab") openMode = "browser"; // pre-in-window builds: "tab" meant the default browser
  if (!["intab", "window", "browser"].includes(openMode)) openMode = "intab";
} catch {}

// Card order inside each section: the registry's own order, alphabetical, or
// grouped by category (sub-headers, alphabetical inside). Cycled by the
// sort button next to Open-mode and remembered per browser.
const SORT_MODES = ["original", "az", "cat", "recent"];
let sortMode = "az";
try {
  const savedSort = localStorage.getItem("launcher.sortMode");
  if (savedSort && SORT_MODES.includes(savedSort)) sortMode = savedSort;
} catch {}

// Pinned apps (★ on each card) float to the top of their section.
let pinnedApps = new Set();
try { pinnedApps = new Set(JSON.parse(localStorage.getItem("launcher.pinned") || "[]")); } catch {}
function savePins() {
  try { localStorage.setItem("launcher.pinned", JSON.stringify([...pinnedApps])); } catch {}
}

const $ = (s) => document.querySelector(s);
const groupsEl = $("#groups");
// Collapsible sections, remembered per browser ("launcher.collapsed").
const collapsedSections = (() => {
  try {
    const saved = JSON.parse(localStorage.getItem("launcher.collapsed") || "[]");
    return new Set(Array.isArray(saved) ? saved : []);
  } catch {
    return new Set();
  }
})();
const saveCollapsed = () => { try { localStorage.setItem("launcher.collapsed", JSON.stringify([...collapsedSections])); } catch {} };
document.querySelectorAll(".overlay .modal").forEach((modal, index) => {
  const heading = modal.querySelector(".modal-head .mh, .modal-head > span");
  modal.setAttribute("role", "dialog");
  modal.setAttribute("aria-modal", "true");
  if (heading) {
    if (!heading.id) heading.id = `dialog-title-${index + 1}`;
    modal.setAttribute("aria-labelledby", heading.id);
  } else {
    modal.setAttribute("aria-label", "AppDeck dialog");
  }
});
groupsEl.addEventListener("click", (e) => {
  const label = e.target.closest(".group-label[data-collapse]");
  if (!label) return;
  const key = label.dataset.collapse;
  if (collapsedSections.has(key)) collapsedSections.delete(key); else collapsedSections.add(key);
  saveCollapsed();
  label.closest(".group").classList.toggle("collapsed");
});
let appsLoaded = false;     // skeleton until the first /api/apps answers
let firstPaintRender = true; // stagger entrance only once

// Inline SVG glyphs for the UI chrome — one consistent set across macOS,
// Windows and Linux (emoji controls render differently per OS and size).
// App icons stay as authored (emoji/artwork): those are content, not chrome.
// Icon geometry: the Prism icon set (MIT — prism-download-manager), 24×24
// grid, 1.75 stroke, round caps/joins, currentColor. A few deck-specific
// glyphs (wifi, home, terminal, logs, themeAuto, starFilled, shieldCheck)
// keep hand-drawn paths in the same visual style.
const _gear = '<path d="M9.36 5.63A0.37 0.37 0 0 0 9.57 5.38L10.09 3.48A0.75 0.75 0 0 1 10.81 2.92L13.19 2.92A0.75 0.75 0 0 1 13.91 3.48L14.43 5.38A0.37 0.37 0 0 0 14.64 5.63L14.64 5.63A0.37 0.37 0 0 0 14.96 5.61L16.67 4.62A0.75 0.75 0 0 1 17.58 4.74L19.26 6.42A0.75 0.75 0 0 1 19.38 7.33L18.39 9.04A0.37 0.37 0 0 0 18.37 9.36L18.37 9.36A0.37 0.37 0 0 0 18.62 9.57L20.52 10.09A0.75 0.75 0 0 1 21.08 10.81L21.08 13.19A0.75 0.75 0 0 1 20.52 13.91L18.62 14.43A0.37 0.37 0 0 0 18.37 14.64L18.37 14.64A0.37 0.37 0 0 0 18.39 14.96L19.38 16.67A0.75 0.75 0 0 1 19.26 17.58L17.58 19.26A0.75 0.75 0 0 1 16.67 19.38L14.96 18.39A0.37 0.37 0 0 0 14.64 18.37L14.64 18.37A0.37 0.37 0 0 0 14.43 18.62L13.91 20.52A0.75 0.75 0 0 1 13.19 21.08L10.81 21.08A0.75 0.75 0 0 1 10.09 20.52L9.57 18.62A0.37 0.37 0 0 0 9.36 18.37L9.36 18.37A0.37 0.37 0 0 0 9.04 18.39L7.33 19.38A0.75 0.75 0 0 1 6.42 19.26L4.74 17.58A0.75 0.75 0 0 1 4.62 16.67L5.61 14.96A0.37 0.37 0 0 0 5.63 14.64L5.63 14.64A0.37 0.37 0 0 0 5.38 14.43L3.48 13.91A0.75 0.75 0 0 1 2.92 13.19L2.92 10.81A0.75 0.75 0 0 1 3.48 10.09L5.38 9.57A0.37 0.37 0 0 0 5.63 9.36L5.63 9.36A0.37 0.37 0 0 0 5.61 9.04L4.62 7.33A0.75 0.75 0 0 1 4.74 6.42L6.42 4.74A0.75 0.75 0 0 1 7.33 4.62L9.04 5.61A0.37 0.37 0 0 0 9.36 5.63Z"/><circle cx="12" cy="12" r="2.75"/>';
const _other = '<circle cx="8" cy="8" r="3.75"/><rect x="13" y="13" width="7" height="7" rx="1.75"/><path d="M15.81 4.66A0.8 0.8 0 0 1 17.19 4.66L19.78 9.04A0.8 0.8 0 0 1 19.1 10.25L13.9 10.25A0.8 0.8 0 0 1 13.22 9.04Z"/><path d="M4.5 16.5h7M8 13v7"/>';
const _options = '<path d="M4 7h9M17 7h3M4 17h3M11 17h9"/><circle cx="15" cy="7" r="2"/><circle cx="9" cy="17" r="2"/>';
const _more = '<circle cx="5" cy="12" r="1.5"/><circle cx="12" cy="12" r="1.5"/><circle cx="19" cy="12" r="1.5"/>';
const _star = '<path d="M11.28 4.76A0.8 0.8 0 0 1 12.72 4.76L14.41 8.3A0.8 0.8 0 0 0 15.04 8.75L18.81 9.2A0.8 0.8 0 0 1 19.27 10.57L16.51 13.2A0.8 0.8 0 0 0 16.28 13.93L16.99 17.74A0.8 0.8 0 0 1 15.82 18.59L12.38 16.71A0.8 0.8 0 0 0 11.62 16.71L8.18 18.59A0.8 0.8 0 0 1 7.01 17.74L7.72 13.93A0.8 0.8 0 0 0 7.49 13.2L4.73 10.57A0.8 0.8 0 0 1 5.19 9.2L8.96 8.75A0.8 0.8 0 0 0 9.59 8.3Z"/>';
const ICONS = {
  // actions
  play: '<circle cx="12" cy="12" r="9"/><path d="M10.4 10.11A0.9 0.9 0 0 1 11.77 9.34L14.85 11.23A0.9 0.9 0 0 1 14.85 12.77L11.77 14.66A0.9 0.9 0 0 1 10.4 13.89Z"/>',
  rocket: '<path d="M4.6 16.6c-1.4 1.2-2.1 4.8-2.1 4.8s3.6-.7 4.8-2.1a2 2 0 0 0-2.7-2.7Z"/><path d="m12 15-3-3c1.6-3.8 4.7-7.2 12-9-.6 7.3-4 10.4-7.8 12Z"/><path d="M9 12H4.5s.6-3.3 4.1-4.5M12 15v4.5s3.3-.6 4.5-4.1"/><circle cx="16.5" cy="7.5" r="1"/>',
  pause: '<rect x="6.25" y="5" width="4" height="14" rx="1.25"/><rect x="13.75" y="5" width="4" height="14" rx="1.25"/>',
  resume: '<path d="M8 7.56A1.6 1.6 0 0 1 10.41 6.18L17.92 10.62A1.6 1.6 0 0 1 17.92 13.38L10.41 17.82A1.6 1.6 0 0 1 8 16.44Z"/>',
  stop: '<rect x="5.5" y="5.5" width="13" height="13" rx="2.5"/>',
  restart: '<path d="M20 12a8 8 0 1 1-2.34-5.66"/><path d="M20.25 3.75V8H16"/>',
  retry: '<path d="M20 12a8 8 0 1 1-2.34-5.66"/><path d="M20.25 3.75V8H16"/>',
  power: '<path d="M12 3.5v8"/><path d="M7.05 6.4A7.85 7.85 0 1 0 16.95 6.4"/>',
  check: '<path d="M5 12.5l4.5 4.5L19 7.5"/>',
  close: '<path d="M6.5 6.5l11 11M17.5 6.5l-11 11"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  copy: '<rect x="8.5" y="8.5" width="12" height="12" rx="2.5"/><path d="M15.5 8.5V6A2.5 2.5 0 0 0 13 3.5H6A2.5 2.5 0 0 0 3.5 6v7A2.5 2.5 0 0 0 6 15.5h2.5"/>',
  external: '<path d="M14 4.5h5.5V10M19.5 4.5L11 13"/><path d="M18 14v3.5a2.5 2.5 0 0 1-2.5 2.5h-9A2.5 2.5 0 0 1 4 17.5v-9A2.5 2.5 0 0 1 6.5 6H10"/>',
  arrowDown: '<path d="M12 4.5v15M6 13.5l6 6 6-6"/>',
  chevronDown: '<path d="M6.5 9.25l5.5 5.5 5.5-5.5"/>',
  minus: '<path d="M5 12h14"/>',
  sortAsc: '<path d="M7 19.5v-15M3.5 8L7 4.5 10.5 8"/><path d="M13.5 6.5h3M13.5 11.5h5M13.5 16.5h7"/>',
  sortDesc: '<path d="M7 4.5v15M3.5 16L7 19.5l3.5-3.5"/><path d="M13.5 6.5h7M13.5 11.5h5M13.5 16.5h3"/>',
  // chrome
  gear: _gear,
  settings: _gear,
  tune: _options,
  options: _options,
  more: _more,
  shapes: _other,
  other: _other,
  search: '<circle cx="10.75" cy="10.75" r="6.5"/><path d="M15.5 15.5l4.75 4.75"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v5.5"/><circle cx="12" cy="7.9" r="1.15" fill="currentColor" stroke="none"/>',
  warning: '<path d="M10.26 6.6A2 2 0 0 1 13.74 6.6L19.32 16.52A2 2 0 0 1 17.58 19.5L6.42 19.5A2 2 0 0 1 4.68 16.52Z"/><path d="M12 9.5v4.25"/><circle cx="12" cy="16.6" r="1.1" fill="currentColor" stroke="none"/>',
  moon: '<path d="M19.73 13.03A8.25 8.25 0 1 1 10.97 4.27A6.75 6.75 0 0 0 19.73 13.03Z"/>',
  sun: '<circle cx="12" cy="12" r="3.75"/><path d="M12 5.4L12 3.25M16.67 7.33L18.19 5.81M18.6 12L20.75 12M16.67 16.67L18.19 18.19M12 18.6L12 20.75M7.33 16.67L5.81 18.19M5.4 12L3.25 12M7.33 7.33L5.81 5.81"/>',
  themeAuto: '<circle cx="12" cy="12" r="9"/><path d="M12 3a9 9 0 0 0 0 18z" fill="currentColor" stroke="none"/>',
  palette: _other,
  image: '<rect x="3.5" y="4.5" width="17" height="15" rx="2.5"/><circle cx="9" cy="9.75" r="1.75"/><path d="M3.75 16.75l4.4-4.4a1.2 1.2 0 0 1 1.7 0l6.65 6.65M14 15l1.65-1.65a1.2 1.2 0 0 1 1.7 0L20.25 16.25"/>',
  images: '<rect x="3.5" y="4.5" width="17" height="15" rx="2.5"/><circle cx="9" cy="9.75" r="1.75"/><path d="M3.75 16.75l4.4-4.4a1.2 1.2 0 0 1 1.7 0l6.65 6.65M14 15l1.65-1.65a1.2 1.2 0 0 1 1.7 0L20.25 16.25"/>',
  puzzle: '<path d="M6 6h3.75a2.25 2.25 0 0 1 4.5 0h2.25A1.5 1.5 0 0 1 18 7.5v2.25a2.25 2.25 0 0 1 0 4.5V18a1.5 1.5 0 0 1-1.5 1.5H6A1.5 1.5 0 0 1 4.5 18V7.5A1.5 1.5 0 0 1 6 6z"/>',
  programs: '<path d="M11.31 3.39A1.4 1.4 0 0 1 12.69 3.39L19.29 7.1A1.4 1.4 0 0 1 20 8.32L20 15.68A1.4 1.4 0 0 1 19.29 16.9L12.69 20.61A1.4 1.4 0 0 1 11.31 20.61L4.71 16.9A1.4 1.4 0 0 1 4 15.68L4 8.32A1.4 1.4 0 0 1 4.71 7.1Z"/><path d="M4.4 7.75L12 12l7.6-4.25M12 12v8.6"/>',
  import: '<path d="M14 4.5h3.5A2.5 2.5 0 0 1 20 7v10a2.5 2.5 0 0 1-2.5 2.5H14"/><path d="M4 12h11M11 8l4 4-4 4"/>',
  speedLimiter: '<path d="M4.64 16.75A8.5 8.5 0 1 1 19.36 16.75"/><path d="M12 12.5l3.75-4.25"/><circle cx="12" cy="12.5" r="1.25"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3.5 2"/>',
  history: '<path d="M3.5 12a8.5 8.5 0 1 0 2.5-6"/><path d="M6 2.75V6H2.75"/><path d="M12 8v4.5l3 1.75"/>',
  // places / views
  wifi: '<path d="M5 12.5a10 10 0 0 1 14 0"/><path d="M8.5 15.5a5.5 5.5 0 0 1 7 0"/><circle cx="12" cy="18.5" r="1" fill="currentColor" stroke="none"/>',
  home: '<path d="M3 11l9-8 9 8"/><path d="M5 10v10h14V10"/>',
  globe: '<circle cx="12" cy="12" r="9"/><ellipse cx="12" cy="12" rx="3.75" ry="9"/><path d="M3 12h18"/>',
  monitor: '<rect x="3" y="4" width="18" height="12.5" rx="2.5"/><path d="M8.5 20h7M12 16.5V20"/>',
  grid: '<rect x="4" y="4" width="6.75" height="6.75" rx="2"/><rect x="13.25" y="4" width="6.75" height="6.75" rx="2"/><rect x="4" y="13.25" width="6.75" height="6.75" rx="2"/><rect x="13.25" y="13.25" width="6.75" height="6.75" rx="2"/>',
  all: '<rect x="4" y="4" width="6.75" height="6.75" rx="2"/><rect x="13.25" y="4" width="6.75" height="6.75" rx="2"/><rect x="4" y="13.25" width="6.75" height="6.75" rx="2"/><rect x="13.25" y="13.25" width="6.75" height="6.75" rx="2"/>',
  list: '<circle cx="5" cy="6.5" r="1.15" fill="currentColor" stroke="none"/><circle cx="5" cy="12" r="1.15" fill="currentColor" stroke="none"/><circle cx="5" cy="17.5" r="1.15" fill="currentColor" stroke="none"/><path d="M9.5 6.5h10M9.5 12h10M9.5 17.5h10"/>',
  columns: '<rect x="3.5" y="4.5" width="17" height="15" rx="2.5"/><path d="M9.25 4.5v15M14.75 4.5v15"/>',
  maximize: '<rect x="5.5" y="5.5" width="13" height="13" rx="2"/>',
  sidebar: '<rect x="3" y="4.5" width="18" height="15" rx="2.5"/><path d="M9.5 4.5v15"/>',
  logs: '<path d="M4 6h16M4 12h10M4 18h13"/>',
  terminal: '<polyline points="4 17 10 11 4 5"/><line x1="12" y1="19" x2="20" y2="19"/>',
  folder: '<path d="M3.5 7A2.5 2.5 0 0 1 6 4.5h3.17a1.5 1.5 0 0 1 1.06.44L12 6.75h6a2.5 2.5 0 0 1 2.5 2.5v8.25A2.5 2.5 0 0 1 18 20H6a2.5 2.5 0 0 1-2.5-2.5z"/>',
  trash: '<path d="M4 6.5h16"/><path d="M9.5 6.5V5A1.5 1.5 0 0 1 11 3.5h2A1.5 1.5 0 0 1 14.5 5v1.5"/><path d="M6 6.5l.9 12.1a2 2 0 0 0 2 1.9h6.2a2 2 0 0 0 2-1.9L18 6.5"/>',
  disk: '<rect x="3" y="13" width="18" height="7" rx="2.5"/><path d="M3.6 13.4l2.3-6.9A2 2 0 0 1 7.8 5.2h8.4a2 2 0 0 1 1.9 1.3l2.3 6.9"/><circle cx="16.75" cy="16.5" r="1.05" fill="currentColor" stroke="none"/><path d="M6.75 16.5h4.5"/>',
  upload: '<path d="M12 14.5v-11M7.5 8L12 3.5 16.5 8"/><path d="M4.5 15.5V18A2.5 2.5 0 0 0 7 20.5h10a2.5 2.5 0 0 0 2.5-2.5v-2.5"/>',
  lock: '<rect x="5" y="10.5" width="14" height="10" rx="2.5"/><path d="M8 10.5V8a4 4 0 0 1 8 0v2.5"/><path d="M12 14.5v2"/>',
  lockOpen: '<rect x="5" y="10.5" width="14" height="10" rx="2.5"/><path d="M8 10.5V8a4 4 0 0 1 7.75-1.4"/>',
  tag: '<path d="M3.5 12.1V5.5a2 2 0 0 1 2-2h6.6a2 2 0 0 1 1.4.6l7.4 7.4a2 2 0 0 1 0 2.8l-6.6 6.6a2 2 0 0 1-2.8 0l-7.4-7.4a2 2 0 0 1-.6-1.4z"/><circle cx="8" cy="8" r="1.3" fill="currentColor" stroke="none"/>',
  pin: '<path d="M9 3.5h6M10 3.5v6L7 13h10l-3-3.5v-6M12 13v7.5"/>',
  // status / identity
  shield: '<path d="M12 3.25l7.25 2.9v5.6c0 4.3-3 7.9-7.25 9.25-4.25-1.35-7.25-4.95-7.25-9.25v-5.6z"/><path d="M9 12.25l2.1 2.1 4-4.1"/>',
  // Elevated: solid shield with the check knocked out in the backdrop color.
  // An outline shield + hairline tick was indistinguishable from the plain
  // shield at 15px — the filled silhouette is what carries the state.
  shieldCheck: '<path d="M12 3l7 3v6c0 4.5-3 7.5-7 9-4-1.5-7-4.5-7-9V6z" fill="currentColor" stroke="none"/><polyline points="9 12 11 14 15 10" style="stroke:var(--bg)"/>',
  star: _star,
  starFilled: _star.replace("/>", ' fill="currentColor" stroke="none"/>'),
  link: '<path d="M9 15l6-6"/><path d="M11 6.5l1.2-1.2a4 4 0 0 1 5.6 5.6L16.6 12.1"/><path d="M13 17.5l-1.2 1.2a4 4 0 0 1-5.6-5.6L7.4 11.9"/>',
  linkCheck: '<path d="M9 15l6-6"/><path d="M11 6.5l1.2-1.2a4 4 0 0 1 5.6 5.6L16.6 12.1"/><path d="M13 17.5l-1.2 1.2a4 4 0 0 1-5.6-5.6L7.4 11.9"/><path d="M15.5 18.5l2 2 3.5-3.5"/>',
  // brand
  prism: '<path d="M8.81 6.96A1.3 1.3 0 0 1 11.19 6.96L15.45 16.68A1.3 1.3 0 0 1 14.26 18.5L5.74 18.5A1.3 1.3 0 0 1 4.55 16.68Z"/><path d="M1.75 14L6 12.6"/><path d="M14.6 11.4L21.5 8.5M15.3 13.3H21.5M16 15.2l5.5 2.8"/>',
};
const svg = (n, s = 15) => `<svg class="ic" width="${s}" height="${s}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[n] || ""}</svg>`;
// Any element with [data-ic="name"] gets that glyph; static markup uses it
// instead of emoji chrome. Optional [data-ics="18"] sizes it.
document.querySelectorAll("[data-ic]").forEach(el => {
  el.innerHTML = svg(el.dataset.ic, parseInt(el.dataset.ics || "16", 10));
});
// Static chrome buttons trade their leading emoji for the shared glyphs.
for (const [id, ic, label] of [
  ["btn-install", "import", " Import app"], ["btn-prereqs", "programs", " Prerequisites"],
  ["btn-gear", "settings", ""], ["btn-themes", "other", ""], ["btn-backgrounds", "images", ""], ["btn-iconpacks", "puzzle", ""], ["btn-security", "shield", ""],
  ["btn-stop-all", "stop", " Stop All"], ["btn-start-all", "rocket", " Start All"],
  ["btn-select-mode", "check", " Select"],
  ["btn-quit", "power", " Quit"],
]) { const b = document.getElementById(id); if (b) b.innerHTML = svg(ic) + label; }
for (const b of document.querySelectorAll("#state-seg [data-state]")) {
  b.innerHTML = svg(b.dataset.state === "running" ? "play"
    : b.dataset.state === "stopped" ? "stop"
    : b.dataset.state === "pinned" ? "star" : "grid");
}
for (const b of document.querySelectorAll("#section-seg [data-section]")) {
  b.innerHTML = svg(b.dataset.section === "wifi" ? "wifi"
    : b.dataset.section === "local" ? "home"
    : b.dataset.section === "desktop" ? "monitor"
    : b.dataset.section === "cli" ? "terminal" : "grid");
}

// Color theme: one toggle, three states — 🌙 dark → ☀️ light → 🌗 auto
// (follows this Mac's appearance live). "auto" is the default on first
// visit; every choice is stored under "launcher.theme" so it sticks.
const themeBtn = $("#btn-theme");
const themeMq = window.matchMedia ? matchMedia("(prefers-color-scheme: light)") : null;
let themeMode = "auto";
try {
  const saved = localStorage.getItem("launcher.theme");
  if (saved === "dark" || saved === "light" || saved === "auto") themeMode = saved;
} catch {}
function syncThemeBtn() {
  const m = themeMode === "dark" ? [svg("moon"), "Dark theme — click for light"]
    : themeMode === "light" ? [svg("sun"), "Light theme — click to follow this Mac's appearance"]
    : [svg("themeAuto"), "Follows this Mac's appearance — click for dark"];
  themeBtn.innerHTML = m[0];
  themeBtn.title = m[1];
}
function applyTheme() {
  const resolved = themeMode === "auto" ? (themeMq && themeMq.matches ? "light" : "dark") : themeMode;
  document.documentElement.dataset.theme = resolved;
  syncThemeBtn();
  // The brightness slider in the 🖼 dialog follows the active mode.
  document.dispatchEvent(new Event("themechange"));
}
themeBtn.addEventListener("click", () => {
  themeMode = themeMode === "dark" ? "light" : themeMode === "light" ? "auto" : "dark";
  try { localStorage.setItem("launcher.theme", themeMode); } catch {}
  applyTheme();
});
if (themeMq) themeMq.addEventListener?.("change", () => { if (themeMode === "auto") applyTheme(); });
applyTheme();

const TOAST_MAX = 5;
let toastPaused = false;
let toastStackWired = false;

function toastDuration(msg) {
  const len = String(msg || "").length;
  return Math.min(12000, Math.max(4000, 3200 + len * 45));
}

function wireToastStack(stack) {
  if (toastStackWired || !stack) return;
  toastStackWired = true;
  const syncTimers = () => {
    for (const el of stack.children) {
      if (toastPaused) pauseToast(el);
      else resumeToast(el);
    }
  };
  stack.addEventListener("mouseenter", () => {
    toastPaused = true;
    syncTimers();
  });
  stack.addEventListener("mouseleave", () => {
    if (!stack.matches(":focus-within")) {
      toastPaused = false;
      syncTimers();
    }
  });
  stack.addEventListener("focusin", () => {
    toastPaused = true;
    syncTimers();
  });
  stack.addEventListener("focusout", () => {
    requestAnimationFrame(() => {
      if (!stack.matches(":hover") && !stack.matches(":focus-within")) {
        toastPaused = false;
        syncTimers();
      }
    });
  });
}

function pauseToast(el) {
  const st = el._toast;
  if (!st || st.isErr || !st.timer) return;
  clearTimeout(st.timer);
  st.timer = null;
  st.remaining = Math.max(0, st.remaining - (Date.now() - st.startedAt));
}

function resumeToast(el) {
  const st = el._toast;
  if (!st || st.isErr || st.timer || toastPaused) return;
  if (st.remaining <= 0) {
    removeToast(el);
    return;
  }
  st.startedAt = Date.now();
  st.timer = setTimeout(() => removeToast(el), st.remaining);
}

function removeToast(el) {
  if (!el) return;
  if (el._toast && el._toast.timer) {
    clearTimeout(el._toast.timer);
    el._toast.timer = null;
  }
  const stack = el.parentElement;
  el.remove();
  if (stack) layoutToasts(stack);
}

function layoutToasts(stack) {
  const items = [...stack.children];
  const n = items.length;
  for (let i = 0; i < n; i++) {
    const el = items[i];
    const depth = (n - 1) - i;
    el.style.zIndex = String(i + 1);
    el.dataset.stackDepth = String(Math.min(depth, 3));
    if (depth === 0) {
      el.style.removeProperty("--toast-collapse");
    } else {
      const h = el.offsetHeight || 42;
      const collapse = depth >= 3 ? -(h + 8) : -(h - 2);
      el.style.setProperty("--toast-collapse", `${collapse}px`);
    }
  }
}

function bumpToastCount(el) {
  el._count = (el._count || 1) + 1;
  let badge = el.querySelector(".toast-count");
  if (!badge) {
    badge = document.createElement("span");
    badge.className = "toast-count";
    const firstAction = el.querySelector(".btn-ghost, .x");
    if (firstAction) el.insertBefore(badge, firstAction);
    else el.appendChild(badge);
  }
  badge.textContent = `×${el._count}`;
  badge.classList.remove("bump");
  void badge.offsetWidth;
  badge.classList.add("bump");
}

function toast(msg, cls = "", appId = null) {
  const stack = $("#toasts");
  wireToastStack(stack);
  const key = `${cls}\0${appId || ""}\0${msg}`;

  // Repeats get a count: collapse duplicate active toasts into one with ×N.
  const existing = [...stack.children].find(el => el._toastKey === key);
  if (existing) {
    bumpToastCount(existing);
    stack.appendChild(existing);
    if (!existing._toast.isErr) {
      const dur = toastDuration(msg);
      pauseToast(existing);
      existing._toast.remaining = dur;
      existing.style.setProperty("--toast-dur", `${dur}ms`);
      existing.classList.add("is-resetting");
      void existing.offsetWidth;
      existing.classList.remove("is-resetting");
      resumeToast(existing);
    }
    layoutToasts(stack);
    return;
  }

  // Cap the stack without evicting error toasts (Error Stay).
  while (stack.children.length >= TOAST_MAX) {
    const victim = [...stack.children].find(el => !el.classList.contains("err"));
    if (!victim) break;
    removeToast(victim);
  }

  const t = document.createElement("div");
  t.className = "toast " + cls;
  t._toastKey = key;
  t._count = 1;
  if (cls === "ok") t.innerHTML = svg("check") + " ";
  t.appendChild(document.createTextNode(msg));

  if (cls === "err") {
    // Errors stay until dismissed — the reason often needs a second read,
    // and when an app is involved its log is one click away.
    t._toast = { isErr: true, remaining: Infinity, startedAt: 0, timer: null };
    const app = appId && apps.find(a => a.id === appId);
    if (app) {
      const view = document.createElement("button");
      view.className = "btn-ghost";
      view.innerHTML = svg("logs") + " Log";
      view.title = "Open this app's log";
      view.addEventListener("click", () => { openLogs(app); removeToast(t); });
      t.appendChild(view);
    }
    const x = document.createElement("button");
    x.className = "x";
    x.innerHTML = svg("close", 13);
    x.title = "Dismiss";
    x.addEventListener("click", () => removeToast(t));
    t.appendChild(x);
    stack.appendChild(t);
    layoutToasts(stack);
    return;
  }

  const dur = toastDuration(msg);
  t.style.setProperty("--toast-dur", `${dur}ms`);
  t._toast = { isErr: false, remaining: dur, startedAt: 0, timer: null };
  stack.appendChild(t);
  layoutToasts(stack);
  resumeToast(t);
}

async function api(path, body) {
  const res = await fetch(path, body
    ? { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }
    : undefined);
  return res.json();
}

function fmtAge(ts) {
  if (!ts) return "";
  const s = Math.floor(Date.now() / 1000 - ts);
  if (s < 60) return `${s}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m`;
  if (s < 86400) return `${Math.floor(s / 3600)}h`;
  return `${Math.floor(s / 86400)}d`;
}

