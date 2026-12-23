import {
  HOME_COMMANDS,
  HUE_NAMES,
  createImageCache,
  extractInvitationFromURL,
  formatQuote,
  named,
  quotePath,
  shortPeer,
  tabName,
  toBase64,
} from "./utils.js";
import {
  collectGalleryItems,
  parseFileRef,
} from "./assets.js";
import {
  CAROUSEL_MIN_VIEWPORT_WIDTH,
  closeWorkspaceLeaf,
  createShowSync,
  detachWorkspaceLeaf,
  deserializeWorkspaces,
  equalizeTree,
  findLeaf,
  findLeafByTab,
  findWorkspaceByTab,
  focusWorkspaceTab,
  isFileTabId,
  isLeaf,
  listLeaves,
  makeFileTabId,
  makeLeaf,
  parseFileTabId,
  placeSplitSession,
  removeTabFromWorkspaces,
  serializeWorkspaces,
  setSplitRatio as setSplitRatioNode,
  splitWorkspace,
  syncWorkspaces,
  unsplitWorkspace as unsplitWorkspaceNode,
  visibleTabIds,
} from "./tiles.js";
import { dirOf, joinPath } from "./editor.js";
import { patchRows } from "./log.js";
import { waitingCount } from "./instrument.js";
import { showBadge } from "./badge.js";

// Code-mode sandboxed iframe + worker (opaque origin, 2-min timeout, nested tool calls).
function sandboxWorker() {
  const out = [];
  const show = v => (typeof v === "string" ? v : JSON.stringify(v, null, 2) ?? String(v));
  const waiting = new Map();
  for (const k of ["log", "info", "warn", "error"]) {
    console[k] = (...a) => out.push(a.map(show).join(" "));
  }
  let next = 0;
  const call = (name, args) =>
    new Promise((ok, no) => {
      waiting.set(++next, { ok, no });
      postMessage({ call: { k: next, name, args } });
    });
  onmessage = async ({ data }) => {
    if (data.reply) {
      const { ok, no } = waiting.get(data.reply.k);
      waiting.delete(data.reply.k);
      return data.reply.failed ? no(new Error(data.reply.text)) : ok(data.reply.text);
    }
    const tools = Object.fromEntries(data.names.map(name => [name, args => call(name, args ?? {})]));
    try {
      const value = await (0, eval)("(async tools => {" + data.code + "\n})")(tools);
      postMessage({ out, value: value === undefined ? undefined : show(value) });
    } catch (error) {
      postMessage({ out, error: String(error?.stack || error) });
    }
  };
}

function sandboxFrame(source) {
  const runs = new Map();
  onmessage = ({ data }) => {
    if (data.reply) return runs.get(data.id)?.postMessage({ reply: data.reply });
    const worker = new Worker(URL.createObjectURL(new Blob([source])));
    const end = reply => {
      clearTimeout(timer);
      worker.terminate();
      runs.delete(data.id);
      parent.postMessage({ id: data.id, ...reply }, "*");
    };
    const timer = setTimeout(() => end({ error: "stopped after 2 min" }), 120000);
    runs.set(data.id, worker);
    worker.onmessage = event =>
      event.data.call ? parent.postMessage({ id: data.id, call: event.data.call }, "*") : end(event.data);
    worker.onerror = event => {
      event.preventDefault();
      end({ error: event.message });
    };
    worker.postMessage({ code: data.code, names: data.names });
  };
}

let sandboxEl = null;
let sandboxReady = null;
let nextSandboxRun = 0;
const sandboxRuns = new Map();

function runCodeMode(code, names, call) {
  if (!sandboxEl) {
    sandboxEl = Object.assign(document.createElement("iframe"), {
      hidden: true,
      srcdoc: `<script>(${sandboxFrame})(${JSON.stringify(`(${sandboxWorker})()`)})<\/script>`,
    });
    sandboxEl.setAttribute("sandbox", "allow-scripts");
    sandboxReady = new Promise(resolve => (sandboxEl.onload = resolve));
    document.body.append(sandboxEl);
  }
  return sandboxReady.then(
    () =>
      new Promise(resolve => {
        const id = ++nextSandboxRun;
        sandboxRuns.set(id, { resolve, call });
        sandboxEl.contentWindow.postMessage({ id, code, names: JSON.parse(names) }, "*");
      }),
  );
}

if (typeof window !== "undefined") {
  window.addEventListener("message", ({ source, data }) => {
    const ongoing = source === sandboxEl?.contentWindow && sandboxRuns.get(data?.id);
    if (!ongoing) return;
    if (data.call) {
      const reply = answer =>
        sandboxEl.contentWindow.postMessage({ id: data.id, reply: { k: data.call.k, ...answer } }, "*");
      ongoing
        .call(data.call.name, JSON.stringify(data.call.args))
        .then(
          answer => JSON.parse(answer),
          error => ({ text: error.message, failed: true }),
        )
        .then(reply);
      return;
    }
    ongoing.resolve(JSON.stringify({ out: data.out || [], value: data.value, error: data.error }));
    sandboxRuns.delete(data.id);
  });
}

function createOrbStore() {
  // Core reactive state (shallow / raw for heavy collections to avoid Svelte deep proxy overhead).
  let screen = $state("boot"); // boot | invite | approve | app | settings | elsewhere
  let elsewhereText = $state("");
  let me = $state("");
  let error = $state("");
  let state = $state.raw({ self: "", up: false, tabs: [], commands: [], summary: "", launching: "", login: null, latest: "" });
  let home = $state.raw({ machines: [], entries: [] });
  // Map tabId -> raw array of immutable Row objects; replaced by shallow copy on patch so only
  // the affected tab's VirtualTranscript re-evaluates.
  let rowsByTab = $state.raw({});

  // UI Navigation & Layout state (Arc-style Workspace Groups: splits live inside top-level tabs)
  const homeLeaf = makeLeaf("", "home");
  let workspaces = $state.raw([]);
  let activeWorkspaceId = $state("");
  let carouselEnabled = $state((() => {
    try {
      return localStorage.getItem("orb.tab.carousel") !== "off";
    } catch {
      return true;
    }
  })());
  let carouselDir = $state(0);
  let zoomedTileId = $state("");
  let restoreLayout = (() => {
    try {
      return JSON.parse(localStorage.getItem("orb.tab.layout") || "null");
    } catch {
      return null;
    }
  })();
  let overview = $state(false);
  let usageOpen = $state(false);
  // Questions put off with esc ("later"): their takeover stays closed until opened again.
  let deferredAsks = $state.raw([]);
  const wideQuery = typeof window !== "undefined" ? window.matchMedia("(min-width: 800px)") : null;
  let wide = $state(wideQuery ? wideQuery.matches : true);
  wideQuery?.addEventListener("change", e => {
    wide = e.matches;
    syncVisibleTabs();
  });
  let mitosisMap = $state(typeof location !== "undefined" && new URLSearchParams(location.search).get("swarm") === "1");
  let deviceFilter = $state("");
  let hiddenPeers = $state.raw(
    (() => {
      try {
        const raw = JSON.parse(localStorage.getItem("orb.tab.hiddenPeers") || "[]");
        return Array.isArray(raw) ? raw.filter(x => typeof x === "string") : [];
      } catch {
        return [];
      }
    })(),
  );
  let dismissedLaunch = $state("");
  // Dark is the default; auto follows the system, light is aluminium.
  const initialTheme = localStorage.getItem("orb.tab.theme") || "dark";
  let theme = $state(initialTheme); // auto | light | dark
  let sidebarSide = $state(localStorage.getItem("orb.tab.sidebarSide") === "right" ? "right" : "left");
  let sidebarWidth = $state(Math.max(200, Math.min(420, Number(localStorage.getItem("orb.tab.sidebarWidth")) || 272)));
  let sidebarCollapsed = $state(false);
  let navPrefsSeeded = false;

  // Settings navigation
  let settingsPage = $state({ name: "general", peer: "", vendor: "" });
  let latestRelease = $state("");
  let lastUpdateCheckAt = 0;
  let checkingUpdates = false;
  let updateSnoozeVer = $state(localStorage.getItem("orb.update.snoozeVer") || "");
  let updateSnoozeUntil = $state(Number(localStorage.getItem("orb.update.snoozeUntil") || "0"));

  function semverNewer(candidate, current) {
    if (!candidate || !current) return false;
    const parts = v => String(v).replace(/^v/, "").split("-")[0].split(".").map(n => parseInt(n, 10) || 0);
    const a = parts(candidate), b = parts(current);
    for (let i = 0; i < 3; i++) {
      if ((a[i] || 0) !== (b[i] || 0)) return (a[i] || 0) > (b[i] || 0);
    }
    return false;
  }

  async function checkForUpdates(force = false) {
    if (isBench || checkingUpdates) return;
    const now = Date.now();
    const curLatest = latestRelease || state.latest || "";
    if (!force && curLatest && now - lastUpdateCheckAt < 15 * 60_000) return;
    checkingUpdates = true;
    lastUpdateCheckAt = now;
    if (force) {
      updateSnoozeUntil = 0;
      try { localStorage.removeItem("orb.update.snoozeUntil"); } catch {}
    }
    if (state.up) send({ do: "version.check" });
    try {
      const r = await fetch("https://api.github.com/repos/OrdalieTech/orb/releases/latest", {
        headers: { Accept: "application/vnd.github+json" },
      });
      const data = r.ok ? await r.json() : null;
      if (data?.tag_name) {
        const ver = data.tag_name.replace(/^v/, "").trim();
        if (ver) latestRelease = ver;
      }
      if (force) {
        const lat = latestRelease || state.latest || "";
        const outdated = (home.machines || []).filter(m => m.connected && m.version && semverNewer(lat, m.version));
        if (outdated.length > 0) showToast(`Orb ${lat} available (${outdated.length} device${outdated.length > 1 ? "s" : ""})`);
        else if (lat) showToast(`Up to date (${lat})`);
        else showToast("Could not check for updates");
      }
    } catch {
      if (force) showToast("Could not check for updates");
    } finally {
      checkingUpdates = false;
    }
  }

  // Modals & Drawers
  let modelDeckOpen = $state(false);
  let modelDeckTab = $state(null); // null = use active conversation or Home aim
  // The model panel's anchor (the rect of what opened it) and, from Settings, the machine whose
  // default it sets when no conversation is in hand.
  let modelDeckAnchor = null;
  let modelDeckPeer = $state("");
  let launcherMode = $state("");
  let shortcutsOpen = $state(false);
  let spreadModalOpen = $state(false);
  let explorerPeer = $state("");
  let terminalTab = $state("");
  let viewerImage = $state(null); // { tabId, refs, index }
  let pickerState = $state(null); // { title, options, field, value, hint, resolve }
  let inlinePaletteOpen = $state(false);
  let editingEntry = $state(null); // { tabId, entryId }
  // Open files, drafts included ({ draft, folder } until a draft is first written). Their text
  // lives with the file pane (FilePane.svelte), unwritten text in sessionStorage.
  let openFiles = $state.raw(
    (() => {
      try {
        const raw = JSON.parse(localStorage.getItem("orb.tab.openFiles") || "[]");
        return Array.isArray(raw) ? raw.filter(f => f && isFileTabId(f.id)).map(f => ({ ...f, dirty: false })) : [];
      } catch {
        return [];
      }
    })(),
  );
  let recentFiles = $state.raw(
    (() => {
      try {
        const raw = JSON.parse(localStorage.getItem("orb.tab.recentFiles") || "[]");
        return Array.isArray(raw) ? raw.filter(f => f && f.machine && f.path).slice(0, 12) : [];
      } catch {
        return [];
      }
    })(),
  );
  let toolsToggleSeq = $state(0);
  let toolsDefaultExpanded = $state(false);

  // Toast
  let toastState = $state(null); // { text }
  let toastTimer = null;

  // Caches (kept reactive via plain objects replaced shallowly)
  let defaultsByPeer = $state.raw({});
  let providersByPeer = $state.raw({});
  let accountsByPeer = $state.raw({});

  // Drafts & Prompt history (non-reactive map for zero keystroke re-render churn, plus reactive mirror for active)
  const drafts = new Map();
  const promptDropHandlers = new Map();
  let promptHistory = [];
  let focusTick = $state(0);
  let pendingQuote = $state(null);
  let messageMenuClose = null;

  // Worker peer handle & RPC correlation
  let tab = null;
  let askedSeq = 0;
  const replies = new Map();
  const waitingOnline = [];
  let restoreTab = localStorage.getItem("orb.tab.shown") || "";
  let joinedAt = 0;
  let isBench = false;

  // rAF-coalesced batching for high-frequency streaming row patches from peer.wasm worker.
  // State and home frames apply synchronously in wire order so reply callbacks (start/open/waitOnline)
  // always observe the updated tab list before focus() runs.
  const pendingRows = new Map(); // tabId -> list of { at, rows }
  let flushScheduled = false;

  // BroadcastChannel for single-tab storage ownership (WhatsApp Web pattern)
  const moves = typeof BroadcastChannel !== "undefined" ? new BroadcastChannel("orb-tab") : null;

  function applyTheme(next) {
    theme = ["auto", "light", "dark"].includes(next) ? next : "dark";
    localStorage.setItem("orb.tab.theme", theme);
    document.documentElement.setAttribute("data-theme", theme);
  }
  applyTheme(initialTheme);

  function saveNavPref(patch) {
    if (tab) send({ do: "prefs.set", prefs: patch });
  }

  function setSidebarSide(next) {
    const side = next === "right" ? "right" : "left";
    sidebarSide = side;
    try { localStorage.setItem("orb.tab.sidebarSide", side); } catch {}
    saveNavPref({ sidebar_side: side });
  }

  function setSidebarWidth(px, persist = true) {
    const clamped = Math.max(200, Math.min(420, Math.round(Number(px) || 272)));
    sidebarWidth = clamped;
    if (persist) {
      try { localStorage.setItem("orb.tab.sidebarWidth", String(clamped)); } catch {}
      saveNavPref({ sidebar_width: clamped });
    }
  }

  function toggleSidebarCollapse() {
    sidebarCollapsed = !sidebarCollapsed;
  }

  function toggleSidebar() {
    sidebarCollapsed = !sidebarCollapsed;
  }

  function showError(msg) {
    error = msg || "";
  }

  function showToast(text) {
    clearTimeout(toastTimer);
    toastState = { text };
    toastTimer = setTimeout(() => {
      toastState = null;
    }, 2200);
  }

  function dismissToast() {
    clearTimeout(toastTimer);
    toastState = null;
  }

  function send(intent) {
    if (!tab) return;
    tab.app(JSON.stringify(intent));
  }

  function ask(name, args = {}) {
    const id = `p${++askedSeq}`;
    return new Promise((resolve, reject) => {
      replies.set(id, m => (m.error ? reject(new Error(m.error)) : resolve(m.result)));
      send({ do: name, id, ...args });
    });
  }

  const imageCache = createImageCache(128);
  const fileImageCache = new Map();
  const fileImageInFlight = new Map();

  function getFileImage(machine, path) {
    const key = `${machine}\0${path}`;
    if (fileImageCache.has(key)) return Promise.resolve(fileImageCache.get(key));
    if (fileImageInFlight.has(key)) return fileImageInFlight.get(key);
    const pending = ask("fs.read", { machine, path })
      .then(res => {
        if (!res || res.error) return "";
        const mime = res.mime || "";
        let url = "";
        if (res.binary && mime.startsWith("image/") && res.content) {
          url = `data:${mime};base64,${res.content}`;
        } else if (mime === "image/svg+xml" && res.content) {
          url = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(res.content)}`;
        }
        if (url) {
          fileImageCache.set(key, url);
          if (fileImageCache.size > 48) {
            const oldest = fileImageCache.keys().next().value;
            if (oldest !== undefined) fileImageCache.delete(oldest);
          }
        }
        return url;
      })
      .catch(() => "")
      .finally(() => fileImageInFlight.delete(key));
    fileImageInFlight.set(key, pending);
    return pending;
  }

  function getCachedImage(ref, px = 384) {
    const parsed = parseFileRef(ref);
    if (parsed?.kind === "url") return parsed.url;
    if (parsed?.kind === "file") {
      for (const [k, v] of fileImageCache) {
        if (k.endsWith(`\0${parsed.path}`)) return v;
      }
      return "";
    }
    return imageCache.get(ref, px);
  }

  function getImage(tabId, ref, px = 384) {
    const parsed = parseFileRef(ref);
    if (parsed?.kind === "url") return Promise.resolve(parsed.url);
    if (parsed?.kind === "file") {
      const peer = getTab(tabId)?.peer || "mitosis";
      return getFileImage(peer, parsed.path);
    }
    return imageCache.load(ref, px, () => ask("image", { tab: tabId, ref, px }));
  }

  function openImageViewer(tabId, ref) {
    const tab = getTab(tabId);
    const { refs, labels } = collectGalleryItems(rowsByTab[tabId] || [], tab?.cwd || "");
    const list = refs.includes(ref) ? refs : [ref, ...refs];
    const lbls = refs.includes(ref) ? labels : ["", ...labels];
    const index = Math.max(0, list.indexOf(ref));
    viewerImage = { tabId, refs: list, labels: lbls, index };
  }

  function flushRows() {
    flushScheduled = false;
    if (pendingRows.size === 0) return;
    const nextMap = { ...rowsByTab };
    for (const [tabId, patches] of pendingRows) nextMap[tabId] = patchRows(nextMap[tabId], patches);
    pendingRows.clear();
    rowsByTab = nextMap;
  }

  function applyState(m) {
    const next = { ...m, tabs: m.tabs || [] };
    state = next;
    if (!navPrefsSeeded && next.prefs) {
      navPrefsSeeded = true;
      if (!localStorage.getItem("orb.tab.sidebarSide") && (next.prefs.sidebar_side === "left" || next.prefs.sidebar_side === "right")) {
        sidebarSide = next.prefs.sidebar_side;
      }
      if (!localStorage.getItem("orb.tab.sidebarWidth") && next.prefs.sidebar_width >= 200) {
        sidebarWidth = Math.min(420, next.prefs.sidebar_width);
      }
    }

    // Prune rows for closed tabs
    const tabIds = new Set(next.tabs.map(t => t.id));
    for (const id of pendingRows.keys()) if (!tabIds.has(id)) pendingRows.delete(id);
    let pruned;
    for (const id of Object.keys(rowsByTab)) {
      if (!tabIds.has(id)) {
        pruned ??= { ...rowsByTab };
        delete pruned[id];
      }
    }
    if (pruned) rowsByTab = pruned;

    const orderedIds = [...next.tabs.map(t => t.id), ...openFiles.map(f => f.id)];
    const validIds = new Set(orderedIds);
    const restored = restoreLayout && deserializeWorkspaces(restoreLayout);
    restoreLayout = null;
    const previous = workspaces;
    workspaces = syncWorkspaces(restored?.workspaces || workspaces, orderedIds);
    if (restored?.activeWorkspaceId && workspaces.some(w => w.id === restored.activeWorkspaceId)) {
      activeWorkspaceId = restored.activeWorkspaceId;
    } else if (restoreTab && validIds.has(restoreTab)) {
      const res = focusWorkspaceTab(workspaces, activeWorkspaceId, restoreTab);
      workspaces = res.workspaces;
      activeWorkspaceId = res.activeWorkspaceId;
    }
    restoreTab = "";
    if (activeWorkspaceId && !workspaces.some(w => w.id === activeWorkspaceId)) {
      activeWorkspaceId = "";
    }
    if (zoomedTileId && !findLeaf(currentTree(), zoomedTileId)) zoomedTileId = "";
    if (terminalTab && !tabIds.has(terminalTab)) terminalTab = "";
    if (previous !== workspaces) syncVisibleTabs();

    for (const w of waitingOnline.splice(0)) {
      const found = next.tabs.find(t => t.id === w.id);
      if (found?.online) w.resolve();
      else waitingOnline.push(w);
    }

    updateTitle();
  }

  function heard(m) {
    if (m.t === "reply") {
      flushRows();
      const cb = replies.get(m.id);
      replies.delete(m.id);
      cb?.(m);
      return;
    }
    if (m.t === "alert") {
      notify(m);
      return;
    }
    if (m.t === "state") {
      applyState(m);
      return;
    }
    if (m.t === "home") {
      const prevConnected = new Set((home.machines || []).filter(x => !x.self && x.connected).map(x => x.id));
      home = m;
      updateTitle();
      const newlyConnected = (m.machines || []).filter(x => !x.self && x.connected && !prevConnected.has(x.id));
      if (newlyConnected.length > 0 && tab && state.self) {
        // Peers may have changed accounts offline. Fetch only the selected peer now.
        const defaults = { ...defaultsByPeer };
        for (const { id } of newlyConnected) {
          invalidateMeta(id);
          delete defaults[id];
        }
        defaultsByPeer = defaults;
        const target = modelDeckTab?.peer || defaultPeer();
        if (target === state.self || newlyConnected.some(peer => peer.id === target)) {
          if (modelDeckOpen) refreshPeerMeta(target);
          else ensureDefaults(target, true);
        }
      }
      return;
    }
    if (m.t === "rows") {
      let q = pendingRows.get(m.tab);
      if (!q) {
        q = [];
        pendingRows.set(m.tab, q);
      }
      q.push({ at: m.at, rows: m.rows || [] });
      if (!flushScheduled) {
        flushScheduled = true;
        requestAnimationFrame(flushRows);
      }
    }
  }

  function notify(m) {
    if (typeof Notification === "undefined" || Notification.permission !== "granted") return;
    const n = new Notification(m.title, { body: m.text, tag: m.tab, icon: "ordalie.svg" });
    n.onclick = () => {
      window.focus();
      focus(m.tab);
      n.close();
    };
  }

  // The tab title and the app's badge count what waits for you, from Home's entries: they cover
  // conversations that aren't loaded (docs/DESIGN.md, Finished answers).
  let waiting = -1;
  function updateTitle() {
    const t = getTab(activeTabId());
    const n = waitingCount(activityEntries());
    document.title = `${n ? `(${n}) ` : ""}${t ? named(t.title) : "Orb"}`;
    if (n !== waiting) showBadge((waiting = n));
  }

  function getTab(id) {
    return (state.tabs || []).find(t => t.id === id) || null;
  }

  function getMachine(id) {
    return (home.machines || []).find(m => m.id === id) || null;
  }

  function activeWorkspace() {
    return workspaces.find(w => w.id === activeWorkspaceId) || null;
  }

  function currentTree() {
    return activeWorkspace()?.tree || homeLeaf;
  }

  function displayTree() {
    const tree = currentTree();
    // A phone has room for one pane: a split opened on a wide window shows the one in use.
    const only = wide ? zoomedTileId : currentActiveTileId();
    return (only && findLeaf(tree, only)) || tree;
  }

  function currentActiveTileId() {
    return activeWorkspace()?.activeTileId || homeLeaf.id;
  }

  function activeTabId() {
    const ws = activeWorkspace();
    return ws ? (findLeaf(ws.tree, ws.activeTileId)?.tab || "") : "";
  }

  function isSplit() {
    const ws = activeWorkspace();
    return ws ? !isLeaf(ws.tree) : false;
  }

  function persistLayout() {
    try {
      localStorage.setItem("orb.tab.layout", JSON.stringify(serializeWorkspaces(workspaces, activeWorkspaceId)));
      localStorage.setItem("orb.tab.shown", activeTabId());
    } catch {}
  }

  const showSync = createShowSync(send);

  function syncVisibleTabs() {
    if (document.hidden) return showSync.sync({});
    showSync.sync({
      overview: overview || (usageOpen && wide),
      mitosisMap,
      currentTree: displayTree(),
      carouselEnabled: false,
      activeWorkspaceId,
      workspaces,
      viewportWidth: window.innerWidth,
    });
  }

  function toggleCarousel() {
    carouselEnabled = !carouselEnabled;
    try {
      localStorage.setItem("orb.tab.carousel", carouselEnabled ? "on" : "off");
    } catch {}
    syncVisibleTabs();
  }

  function stepWorkspace(dir) {
    if (!workspaces.length) return;
    const step = dir < 0 ? -1 : 1;
    // Unified rail order matching mobile & desktop: [Home (0), ws[0] (1), ..., ws[n-1] (n)].
    const curRail = !activeWorkspaceId ? 0 : (workspaces.findIndex(w => w.id === activeWorkspaceId) + 1);
    const total = workspaces.length + 1;
    const nextRail = Math.max(0, Math.min(total - 1, curRail + step));
    if (nextRail === curRail) return;
    carouselDir = step;
    if (nextRail === 0) {
      focus("");
    } else {
      focusWorkspacePane(workspaces[nextRail - 1].id);
    }
    focusTick++;
  }

  function focusTile(tileId) {
    const ws = activeWorkspace();
    if (!ws) return;
    const leaf = findLeaf(ws.tree, tileId);
    if (!leaf || ws.activeTileId === leaf.id) return;
    workspaces = workspaces.map(w => (w.id === ws.id ? { ...w, activeTileId: leaf.id } : w));
    updateTitle();
    persistLayout();
  }

  function focusWorkspacePane(workspaceId, leafId) {
    const ws = workspaces.find(w => w.id === workspaceId);
    if (!ws) return;
    const leaf = findLeaf(ws.tree, leafId || ws.activeTileId) || listLeaves(ws.tree)[0];
    if (!leaf) return;
    const next = ws.activeTileId === leaf.id ? workspaces :
      workspaces.map(w => w === ws ? { ...w, activeTileId: leaf.id } : w);
    activateWorkspace({ workspaces: next, activeWorkspaceId: ws.id });
  }

  function storeOpenFiles() {
    try {
      localStorage.setItem("orb.tab.openFiles", JSON.stringify(openFiles.map(({ dirty: _d, ...rest }) => rest)));
    } catch {}
  }

  function forgetFile(id) {
    openFiles = openFiles.filter(f => f.id !== id);
    storeOpenFiles();
  }

  function closeWorkspacePane(workspaceId, leafId) {
    const res = closeWorkspaceLeaf(workspaces, activeWorkspaceId, workspaceId, leafId);
    workspaces = res.workspaces;
    activeWorkspaceId = res.activeWorkspaceId;
    if (zoomedTileId && !findLeaf(currentTree(), zoomedTileId)) zoomedTileId = "";
    // A pane closes as layout only: its conversation stops showing and the view decides whether
    // it stays loaded. A file has no other home, so it closes with its pane.
    if (res.closedTab && isFileTabId(res.closedTab)) forgetFile(res.closedTab);
    syncVisibleTabs();
    persistLayout();
    updateTitle();
  }

  function cycleTile(delta) {
    const ws = activeWorkspace();
    if (!ws) return;
    const leaves = listLeaves(ws.tree);
    if (leaves.length < 2) return;
    const at = Math.max(0, leaves.findIndex(l => l.id === ws.activeTileId));
    const next = leaves[(at + delta + leaves.length) % leaves.length];
    if (next) {
      if (zoomedTileId) zoomedTileId = next.id;
      focusTile(next.id);
    }
  }

  function focus(id, tileId = "") {
    activateWorkspace(focusWorkspaceTab(workspaces, activeWorkspaceId, id || "", tileId || ""));
  }

  function activateWorkspace(res) {
    showError("");
    overview = false;
    usageOpen = false;
    mitosisMap = false;
    if (screen === "settings") screen = "app";
    const prevIdx = workspaces.findIndex(w => w.id === activeWorkspaceId);
    workspaces = res.workspaces;
    activeWorkspaceId = res.activeWorkspaceId;
    const nextIdx = workspaces.findIndex(w => w.id === activeWorkspaceId);
    if (prevIdx >= 0 && nextIdx >= 0 && prevIdx !== nextIdx) {
      carouselDir = nextIdx > prevIdx ? 1 : -1;
    }
    if (zoomedTileId && !findLeaf(currentTree(), zoomedTileId)) zoomedTileId = "";
    syncVisibleTabs();
    persistLayout();
    updateTitle();
  }

  function toggleOverview() {
    if (screen === "settings") screen = "app";
    mitosisMap = false;
    usageOpen = false;
    overview = !overview;
    syncVisibleTabs();
  }

  // Usage (活動限界): a page beside the conversation on wide screens, a sheet on phones. It keeps
  // following the conversation it was opened from.
  function toggleUsage(on = !usageOpen) {
    if (screen === "settings") screen = "app";
    mitosisMap = false;
    overview = false;
    usageOpen = !!on;
    syncVisibleTabs();
  }

  // The visible Home rows in the order the view gives: latest activity first, every device.
  function activityEntries() {
    return (home.entries || []).filter(e => !isPeerHidden(e.machine));
  }

  // ⇧↑/⇧↓ walk the activity list the sidebar shows.
  function stepActivity(dir) {
    const list = activityEntries();
    if (!list.length) return;
    const cur = activeTabId();
    const at = cur ? list.findIndex(e => e.tab === cur) : -1;
    const next = list[Math.max(0, Math.min(list.length - 1, at < 0 ? (dir > 0 ? 0 : list.length - 1) : at + (dir > 0 ? 1 : -1)))];
    if (!next || (next.tab && next.tab === cur)) return;
    if (next.tab && getTab(next.tab)) focus(next.tab);
    else openEntry(next.key);
  }

  function deferAsk(tabId, askId) {
    const key = `${tabId}\0${askId || ""}`;
    if (!deferredAsks.includes(key)) deferredAsks = [...deferredAsks, key];
  }

  function isAskDeferred(t) {
    return !!t?.ask && deferredAsks.includes(`${t.id}\0${t.ask.id || ""}`);
  }

  // Bring a waiting question back: its conversation in front and the takeover over it.
  function openAsk(tabId) {
    const t = getTab(tabId);
    if (!t) return;
    deferredAsks = deferredAsks.filter(k => !k.startsWith(`${tabId}\0`));
    focus(tabId);
  }

  function toggleMitosisMap() {
    if (screen === "settings") screen = "app";
    overview = false;
    usageOpen = false;
    mitosisMap = !mitosisMap;
    syncVisibleTabs();
  }

  function splitActiveTile(side = "right", targetTab = "", tileId = "") {
    const res = splitWorkspace(workspaces, activeWorkspaceId, side, targetTab, tileId);
    if (!res.createdId) {
      showToast("maximum split tiles reached");
      return;
    }
    workspaces = res.workspaces;
    activeWorkspaceId = res.activeWorkspaceId;
    zoomedTileId = "";
    overview = false;
    mitosisMap = false;
    syncVisibleTabs();
    persistLayout();
    updateTitle();
    focusTick++;
  }

  function detachWorkspacePane(wsId, leafId) {
    const res = detachWorkspaceLeaf(workspaces, activeWorkspaceId, wsId, leafId);
    workspaces = res.workspaces;
    activeWorkspaceId = res.activeWorkspaceId;
    syncVisibleTabs();
    persistLayout();
    updateTitle();
    focusTick++;
  }

  function unsplitWorkspace(wsId) {
    const res = unsplitWorkspaceNode(workspaces, activeWorkspaceId, wsId);
    workspaces = res.workspaces;
    activeWorkspaceId = res.activeWorkspaceId;
    syncVisibleTabs();
    persistLayout();
    updateTitle();
    focusTick++;
  }

  function closeTileById(tileId = "") {
    const ws = activeWorkspace();
    if (!ws) return;
    const targetId = tileId && findLeaf(ws.tree, tileId) ? tileId : ws.activeTileId;
    closeWorkspacePane(ws.id, targetId);
  }

  function toggleSplit(targetId = "") {
    if (!targetId && isSplit()) {
      closeTileById(currentActiveTileId());
      return;
    }
    splitActiveTile("right", targetId);
  }

  function setSplitRatioById(splitId, ratio) {
    const ws = activeWorkspace();
    if (!ws) return;
    workspaces = workspaces.map(w =>
      w.id === ws.id ? { ...w, tree: setSplitRatioNode(w.tree, splitId, ratio) } : w,
    );
    persistLayout();
  }

  function equalizeTiles() {
    const ws = activeWorkspace();
    if (!ws || isLeaf(ws.tree)) return;
    workspaces = workspaces.map(w => (w.id === ws.id ? { ...w, tree: equalizeTree(w.tree) } : w));
    persistLayout();
  }

  function toggleZoomTile(tileId = "") {
    if (!isSplit()) return;
    const targetId = tileId || currentActiveTileId();
    zoomedTileId = zoomedTileId === targetId ? "" : targetId;
    syncVisibleTabs();
  }

  function dropTabOnTile(tabId, tileId, zone = "center") {
    if (!tabId || !findLeaf(currentTree(), tileId)) return;
    if (zone === "center") {
      focus(tabId, tileId);
      return;
    }
    splitActiveTile(zone, tabId, tileId);
  }

  function launchers() {
    return (home.machines || []).filter(m => !m.self && m.launch && m.connected && !isPeerHidden(m.id));
  }

  function getAim() {
    let saved = {};
    try {
      saved = JSON.parse(localStorage.getItem("orb.tab.aim") || "{}");
    } catch {}
    // A disconnected device can still be browsed. Never silently reroute its draft.
    const selected = deviceFilter && getMachine(deviceFilter);
    if (selected) return { machine: selected, cwd: selected.id === saved.machine ? saved.cwd || "" : "" };
    const all = launchers();
    const self = getMachine(state.self);
    if (saved.machine === state.self && self) return { machine: self, cwd: "" };
    const m =
      all.find(d => d.id === saved.machine) ||
      all.find(d => d.id === localStorage.getItem("orb.tab.owner")) ||
      all[0];
    return m ? { machine: m, cwd: m.id === saved.machine ? saved.cwd || "" : "" } : { machine: self, cwd: "" };
  }

  let aimVersion = $state(0);
  function aimAt(id, cwd = "") {
    deviceFilter = id;
    localStorage.setItem("orb.tab.aim", JSON.stringify({ machine: id, cwd }));
    aimVersion++;
    if (id === state.self || getMachine(id)?.connected) ensureDefaults(id);
  }

  function defaultPeer() {
    return getTab(activeTabId())?.peer || getAim().machine?.id || state.self;
  }

  function waitOnline(id) {
    if (getTab(id)?.online) return Promise.resolve();
    return new Promise(resolve => waitingOnline.push({ id, resolve }));
  }

  async function openEntry(keyOrEntry, pane = "") {
    const key = typeof keyOrEntry === "string" ? keyOrEntry : keyOrEntry?.key;
    if (!key) return;
    try {
      const r = await ask("open", { key });
      if (r?.tab) {
        if (pane === "right" || pane === "bottom" || pane === "left" || pane === "top") {
          splitActiveTile(pane, r.tab);
        } else {
          focus(r.tab, pane === "primary" ? "" : pane);
        }
      }
    } catch (err) {
      if (err.message !== state.launching) showError(err.message);
    }
  }

  async function openExchange(ex) {
    if (!ex || ex.scope !== "peer") return;
    const entries = home.entries || [];
    const key = ex.session && ex.peer
      ? (entries.find(e => e.key === `i:${ex.session}`)?.key || `t:${ex.peer}|${ex.session}`)
      : ex.session
        ? `i:${ex.session}`
        : "";
    if (key) await openEntry(key);
  }

  async function startSession(text, tileId) {
    const { machine: m, cwd } = getAim();
    if (!m) throw new Error("no device to start on yet");
    const origin = activeWorkspaceId;
    const split = isSplit();
    const previousTabs = state.tabs;
    const own = m.self && m.running?.[0];
    if (m.self && !(defaultsByPeer[m.id]?.models?.length)) {
      throw new Error("Add an API key or pair a device first.");
    }
    if (m.self && !own) throw new Error("this tab's Orb is still starting");
    const result = own
      ? await ask("open", { key: `i:${own.instance}` })
      : await ask("start", { machine: m.id, cwd, text });
    const id = result?.tab;
    if (!id) return;
    if (split) {
      // /new replaces the session followed by an existing local tab.
      if (own && (previousTabs.some(t => t.id === id) ||
          !isLeaf(findWorkspaceByTab(workspaces, id)?.workspace.tree))) {
        throw new Error("This tab's Orb is already open. Choose another device for this pane.");
      }
      const placed = placeSplitSession(workspaces, activeWorkspaceId, tileId, id);
      if (placed !== workspaces) {
        if (getDraft(tileId)) setDraft(id, getDraft(tileId));
        drafts.delete(tileId);
        workspaces = placed;
        if (currentActiveTileId() === tileId) focusTick++;
      }
      syncVisibleTabs();
      persistLayout();
      updateTitle();
    } else if (activeWorkspaceId === origin) {
      focus(id);
    }
    if (!own) return;
    await waitOnline(id);
    await ask("send", { tab: id, text: `/new ${text}` });
  }

  function stepTab(by) {
    const list = (state.tabs || []).map(c => c.id);
    if (list.length === 0) return;
    const cur = activeTabId();
    const at = list.indexOf(cur);
    let nextId;
    if (at < 0) {
      nextId = by >= 0 ? list[0] : list[list.length - 1];
    } else {
      nextId = list[(at + by + list.length) % list.length];
    }
    focus(nextId);
  }

  function getDraft(id) {
    return drafts.get(id || "") || "";
  }

  function setDraft(id, val) {
    drafts.set(id || "", val);
  }

  function pushHistory(text) {
    promptHistory = [...promptHistory.filter(h => h !== text), text].slice(-50);
  }

  function getHistory() {
    return promptHistory;
  }

  async function submitMessage(tabId, text, mode = "send", tileId = currentActiveTileId()) {
    try {
      const t = tabId ? getTab(tabId) : null;
      const trimmed = (text || "").trim();
      if (t?.busy && !trimmed) {
        send({ do: "abort", tab: t.id });
        return true;
      }
      if (!trimmed) return false;
      if (!tab) throw new Error("Orb is still connecting, try again in a moment");
      showError("");
      pushHistory(trimmed);
      if (typeof Notification !== "undefined" && Notification.permission === "default") {
        try {
          Promise.resolve(Notification.requestPermission()).catch(() => {});
        } catch {}
      }
      const name = /^\/(\S+)/.exec(trimmed)?.[1];
      if (t?.busy && mode !== "queue" && !(state.commands || []).some(c => c.name === name)) {
        send({ do: "steer", tab: t.id, text: trimmed });
        return true;
      }
      if (!t && name && name !== "new" && HOME_COMMANDS.has(name)) {
        handleOutcome(await ask("send", { text: trimmed }));
        return true;
      }
      if (!t) {
        await startSession(name === "new" ? trimmed.slice(4).trim() : trimmed, tileId);
        return true;
      }
      handleOutcome(await ask("send", { tab: t.id, text: trimmed }));
      return true;
    } catch (err) {
      showError(err?.message || String(err));
      throw err;
    }
  }

  function handleOutcome(r) {
    if (r?.copy) {
      try {
        Promise.resolve(navigator.clipboard?.writeText(r.copy))
          .then(() => showToast("copied the last answer"))
          .catch(() => {});
      } catch {}
    }
    if (r?.nav) {
      if (r.nav === "model") openModelDeck();
      else if (r.nav === "home") focus("");
      else openSettings({ providers: "providers", plugins: "plugins", mcp: "mcp", pair: "mitosis" }[r.nav] || "general", defaultPeer());
    }
  }

  function registerPromptDrop(tabKey, handler) {
    const key = tabKey || "";
    promptDropHandlers.set(key, handler);
    return () => {
      if (promptDropHandlers.get(key) === handler) {
        promptDropHandlers.delete(key);
      }
    };
  }

  function dispatchDroppedFiles(files, targetKey) {
    const list = [...(files || [])];
    if (!list.length) return false;
    const activeKey = activeTabId() || currentActiveTileId();
    const handler = promptDropHandlers.get(targetKey ?? activeKey) || promptDropHandlers.get(activeKey) || promptDropHandlers.values().next().value;
    if (!handler) return false;
    handler(list);
    return true;
  }

  // File & Image attachment (supports remote machines via host.attach, this tab's /workspace, and mock/bench mode).
  async function attachFiles(peerId, files) {
    const list = [...(files || [])];
    return Promise.all(
      list.map(async file => {
        const name = file.name || "attachment";
        if (file.size > 12 * 1024 * 1024) {
          return { name, path: "", error: `${name} is over 12 MiB` };
        }
        if (isBench) {
          return { name, path: quotePath(`attachments/${name}`), error: "" };
        }
        try {
          const buf = new Uint8Array(await file.arrayBuffer());
          const r = await ask("attach", {
            machine: peerId || state.self,
            name,
            data: toBase64(buf),
          });
          if (r?.path) return { name, path: quotePath(r.path), error: "" };
          return { name, path: "", error: `failed to attach ${name}` };
        } catch (err) {
          return { name, path: "", error: err?.message || `failed to attach ${name}` };
        }
      }),
    );
  }

  // Settings, the composer and the model deck can request the same data in one frame.
  const loading = { models: new Map(), providers: new Map(), accounts: new Map() };
  function invalidateMeta(peer) {
    for (const reads of Object.values(loading)) reads.delete(peer);
  }

  function readMeta(peer, kind) {
    const reads = loading[kind];
    if (reads.has(peer)) return reads.get(peer);
    const local = peer === state.self;
    const read = local ? tab[kind]() : ask(kind, { machine: peer });
    const pending = read.then(async value => {
      if (reads.get(peer) !== pending) return;
      if (kind === "models") {
        defaultsByPeer = { ...defaultsByPeer, [peer]: value || { models: [] } };
        if (local && value?.models?.length) await ensureLocalModel(value.models);
      } else if (kind === "providers") {
        providersByPeer = { ...providersByPeer, [peer]: value || [] };
      } else {
        accountsByPeer = { ...accountsByPeer, [peer]: value || [] };
      }
    }).finally(() => {
      if (reads.get(peer) === pending) reads.delete(peer);
    });
    reads.set(peer, pending);
    return pending;
  }

  function ensureDefaults(peer, refresh = false) {
    if (!peer || !tab || (!refresh && defaultsByPeer[peer])) return;
    return readMeta(peer, "models").catch(() => {});
  }

  function refreshPeerMeta(peer) {
    if (!peer || !tab) return;
    ensureDefaults(peer, true);
    readMeta(peer, "accounts").catch(() => {});
    readMeta(peer, "providers").catch(() => {});
  }

  async function saveLocalKey(provider, apiKey) {
    if (!tab?.setKey) throw new Error("Orb is still starting");
    const d = await tab.setKey(provider, apiKey);
    invalidateMeta(state.self);
    if (d) {
      defaultsByPeer = { ...defaultsByPeer, [state.self]: d };
      if (d.models?.length) await ensureLocalModel(d.models);
    }
    await Promise.all([
      readMeta(state.self, "accounts").catch(() => {}),
      readMeta(state.self, "providers").catch(() => {}),
    ]);
    return d;
  }

  async function removeLocalAccount(provider, accountId) {
    if (!tab?.removeAccount) throw new Error("Orb is still starting");
    const d = await tab.removeAccount(provider, accountId);
    invalidateMeta(state.self);
    defaultsByPeer = { ...defaultsByPeer, [state.self]: d || { models: [] } };
    await Promise.all([
      readMeta(state.self, "accounts").catch(() => {}),
      readMeta(state.self, "providers").catch(() => {}),
    ]);
    return d;
  }

  async function setDefaultModel(peerId, name, level = "") {
    try {
      if (peerId === state.self) {
        const [provider, ...rest] = name.split("/");
        const d = await tab.models(provider, rest.join("/"), level);
        loading.models.delete(peerId);
        if (d) defaultsByPeer = { ...defaultsByPeer, [state.self]: d };
      } else {
        await ask("default", { machine: peerId, name, level });
        loading.models.delete(peerId);
        await ensureDefaults(peerId, true);
      }
    } catch (err) {
      showError(err.message);
    }
  }

  async function switchAccount(peerId, provider, accountId) {
    try {
      if (peerId === state.self) {
        const list = await tab.accounts(provider, accountId);
        loading.accounts.delete(peerId);
        accountsByPeer = { ...accountsByPeer, [state.self]: list || [] };
      } else {
        await ask("account", { machine: peerId, provider, account: accountId });
        loading.accounts.delete(peerId);
        await readMeta(peerId, "accounts");
      }
    } catch (err) {
      showError(err.message);
    }
  }

  function cycleReasoning() {
    const t = getTab(activeTabId());
    if (t) {
      const levels = t.levels || [];
      if (levels.length < 2) return;
      const next = levels[(levels.indexOf(t.thinking) + 1) % levels.length];
      send({ do: "thinking", tab: t.id, name: next });
      showToast(`reasoning · ${next}`);
      return;
    }
    const { machine: m } = getAim();
    const def = m ? defaultsByPeer[m.id] : null;
    const levels = def?.levels || [];
    if (!m || !def?.default || levels.length < 2) return;
    const next = levels[(levels.indexOf(def.thinking) + 1) % levels.length];
    setDefaultModel(m.id, def.default, next);
    showToast(`default reasoning · ${next}`);
  }

  function toggleToolsExpanded() {
    toolsDefaultExpanded = !toolsDefaultExpanded;
    toolsToggleSeq++;
    showToast(toolsDefaultExpanded ? "tool outputs expanded" : "tool outputs collapsed");
  }

  function openModelDeck(explicitTab = null, { anchor = null, peer = "" } = {}) {
    const from = anchor || (typeof document !== "undefined" ? document.activeElement : null);
    modelDeckAnchor = null;
    if (from && from !== document.body && from.getBoundingClientRect) {
      // Right-aligned to what opened it, and above the composer it sits in.
      const r = from.getBoundingClientRect();
      const box = from.closest?.(".composer")?.getBoundingClientRect();
      modelDeckAnchor = { left: r.left, right: r.right, top: box ? box.top : r.top, bottom: r.bottom };
    }
    modelDeckPeer = peer;
    modelDeckTab = explicitTab;
    modelDeckOpen = true;
  }

  function startLogin(machine, provider, auth = "oauth") {
    send({ do: "login", machine, provider, auth });
  }

  // name "": the start, which is the nav on phones and General on wide screens.
  function openSettings(name = "", peer = "", vendor = "") {
    showError("");
    let targetPeer = peer || defaultPeer();
    if (name === "mcp" && !peer && (!targetPeer || targetPeer === state.self)) {
      const remote = (home.machines || []).find(m => !m.self && m.connected);
      if (remote) targetPeer = remote.id;
    }
    settingsPage = { name, peer: targetPeer, vendor };
    screen = "settings";
    if (name === "mitosis" && !isBench) {
      checkForUpdates(false);
    }
  }

  function pick(title, options, opts = {}) {
    return new Promise(resolve => {
      pickerState = {
        title,
        options,
        field: !!opts.field,
        value: opts.value || "",
        hint: opts.hint || "",
        resolve: val => {
          pickerState = null;
          resolve(val);
        },
      };
    });
  }

  async function renamePrompt(title, apply) {
    const name = (await pick("rename", [], { field: true, value: title }))?.trim();
    if (name) apply(name);
  }

  async function openTabMenu(c) {
    const found = findWorkspaceByTab(workspaces, c.id);
    const inSplit = !!found && !isLeaf(found.workspace.tree);
    const what = await pick(named(c.title), [
      { label: "rename" },
      { label: "refresh conversation" },
      ...(c.remote ? [{ label: "open terminal" }] : []),
      ...(inSplit ? [{ label: "move to own tab" }, { label: "separate all tabs" }] : []),
      { label: "split right" },
      { label: "split down" },
      ...(inSplit ? [{ label: "close tile" }] : []),
    ]);
    if (what === "rename") renamePrompt(c.title, name => send({ do: "rename", tab: c.id, name }));
    if (what === "refresh conversation") send({ do: "tab.sync", tab: c.id });
    if (what === "open terminal") terminalTab = c.id;
    if (what === "move to own tab" && found) detachWorkspacePane(found.workspace.id, found.leaf.id);
    if (what === "separate all tabs" && found) unsplitWorkspace(found.workspace.id);
    if (what === "split right") {
      if (found) focusWorkspacePane(found.workspace.id, found.leaf.id);
      splitActiveTile("right", "", found?.leaf.id || "");
    }
    if (what === "split down") {
      if (found) focusWorkspacePane(found.workspace.id, found.leaf.id);
      splitActiveTile("bottom", "", found?.leaf.id || "");
    }
    if (what === "close tile" && found) {
      closeWorkspacePane(found.workspace.id, found.leaf.id);
    }
  }

  async function archiveEntry(key, archived = true) {
    return ask("archive", { key, archived }).catch(err => showError(err.message));
  }

  // Archiving from a row or its menu puts `Archived · undo` at the sidebar's foot for 5 s
  // (docs/DESIGN.md, Row actions).
  let archivedUndo = $state.raw(null);
  // The row an undo brings back returns to its place at once, even under the pointer.
  let restored = $state("");
  let undoTimer = 0;
  function archiveWithUndo(key) {
    restored = "";
    archiveEntry(key, true);
    clearTimeout(undoTimer);
    archivedUndo = { key };
    undoTimer = setTimeout(() => (archivedUndo = null), 5000);
  }
  function undoArchive() {
    if (!archivedUndo) return;
    restored = archivedUndo.key;
    archiveEntry(archivedUndo.key, false);
    clearTimeout(undoTimer);
    archivedUndo = null;
  }

  async function openThreadMenu(e) {
    const what = await pick(named(e.title), [
      { label: "rename" },
      ...(!e.unstored ? [{ label: "archive" }] : []),
      ...(e.deletable ? [{ label: "delete forever" }] : []),
    ]);
    if (what === "rename") {
      renamePrompt(e.title, name => ask("rename", { key: e.key, name }).catch(err => showError(err.message)));
    }
    if (what === "archive") archiveWithUndo(e.key);
    if (
      what === "delete forever" &&
      (await pick(`delete ${named(e.title)}? it cannot come back`, [{ label: "keep it" }, { label: "delete forever" }])) ===
        "delete forever"
    ) {
      send({ do: "delete", key: e.key });
    }
  }

  function saveHiddenPeers(next) {
    hiddenPeers = next;
    try {
      localStorage.setItem("orb.tab.hiddenPeers", JSON.stringify(next));
    } catch {}
  }

  function isPeerHidden(id) {
    return hiddenPeers.includes(id);
  }

  function hidePeer(id) {
    if (!id || hiddenPeers.includes(id)) return;
    saveHiddenPeers([...hiddenPeers, id]);
    if (deviceFilter === id) deviceFilter = "";
  }

  function unhidePeer(id) {
    if (!id || !hiddenPeers.includes(id)) return;
    saveHiddenPeers(hiddenPeers.filter(x => x !== id));
  }

  function setMachineHue(machineId, hue) {
    if (!machineId) return;
    const n = Number.isInteger(hue) && hue >= 0 && hue <= 8 ? hue : 0;
    send({ do: "hue", machine: machineId, hue: n });
    if (isBench) {
      home = {
        ...home,
        machines: (home.machines || []).map(m => (m.id === machineId ? { ...m, hue: n } : m)),
      };
    }
  }

  async function pickMachineHue(m) {
    if (!m) return;
    const opts = [
      { label: "auto", detail: !m.hue ? "current" : "default", hue: 0 },
      ...HUE_NAMES.map((name, i) => ({
        label: name,
        detail: m.hue === i + 1 ? "current" : "",
        hue: i + 1,
      })),
    ];
    const what = await pick(`color · ${m.self ? "this tab" : m.name}`, opts);
    if (!what) return;
    if (what === "auto") {
      setMachineHue(m.id, 0);
      return;
    }
    const idx = HUE_NAMES.indexOf(what);
    if (idx >= 0) setMachineHue(m.id, idx + 1);
  }

  async function openDeviceMenu(m) {
    const hidden = isPeerHidden(m.id);
    const what = await pick(m.self ? "this tab" : m.name, [
      { label: "refresh conversations" },
      ...(!m.self && m.launch && m.connected ? [{ label: "browse folders" }] : []),
      { label: "change color", detail: m.hue ? HUE_NAMES[m.hue - 1] || "" : "auto", hue: m.hue || 0 },
      { label: "providers & accounts" },
      { label: "plugins" },
      ...(m.self ? [] : [{ label: "rename" }]),
      { label: hidden ? "unhide peer" : "hide peer", detail: hidden ? "show on home" : "hide from home" },
      ...(m.self ? [] : [{ label: "forget", detail: "revoke this device’s access" }]),
    ]);
    if (what === "refresh conversations") send({ do: "threads.sync", machine: m.id });
    if (what === "browse folders") explorerPeer = m.id;
    if (what === "change color") pickMachineHue(m);
    if (what === "providers & accounts") openSettings("providers", m.id);
    if (what === "plugins") openSettings("plugins", m.id);
    if (what === "rename") renamePrompt(m.name, name => send({ do: "rename", machine: m.id, name }));
    if (what === "hide peer") hidePeer(m.id);
    if (what === "unhide peer") unhidePeer(m.id);
    if (
      what === "forget" &&
      (await pick(`forget ${m.name}?`, [{ label: "keep it" }, { label: "forget" }])) === "forget"
    ) {
      ask("forget", { machine: m.id }).catch(err => showError(err.message));
    }
  }

  // Boot & Pairing lifecycle
  async function boot() {
    const params = new URLSearchParams(location.search);
    // Dev only: a recording of a real view played back (src/lib/replay.js). `?replay=<scenario>`
    // reads replay/<scenario>.jsonl (the dev server serves ORB_REPLAY_DIR there) or a URL;
    // `&speed=4` plays faster, `&speed=fast` at once.
    if (params.has("replay")) {
      isBench = true;
      const themeParam = params.get("theme");
      if (themeParam === "dark" || themeParam === "light" || themeParam === "auto") applyTheme(themeParam);
      const name = params.get("replay") || "";
      const src = /[/.]/.test(name) ? name : `replay/${name}.jsonl`;
      const { parseRecording, createReplayPeer } = await import("./replay.js");
      const text = await fetch(src).then(r => (r.ok ? r.text() : Promise.reject(new Error(`no recording at ${src}`))));
      const speedParam = params.get("speed");
      const peer = createReplayPeer({
        lines: parseRecording(text),
        speed: speedParam === "fast" ? Infinity : Number(speedParam) || 1,
        emit: frame => heard(JSON.parse(JSON.stringify(frame))),
        // What the recording's user typed counts as typed here.
        onTyped: t => {
          if ((t.do === "send" || t.do === "steer") && t.text) pushHistory(String(t.text).trim());
        },
        // Each conversation the recording opened opens here as soon as the view lists it.
        onOpen: id => {
          let tries = 0;
          const attempt = () => {
            if (getTab(id)) focus(id);
            else if (++tries < 250) setTimeout(attempt, 20);
          };
          attempt();
        },
      });
      window.__orbReplay = peer;
      const none = async () => [];
      tab = {
        admin: async method => (method === "self" ? { peer_id: peer.facts.self } : {}),
        app: line => peer.app(line),
        plugins: none, models: none, providers: none, accounts: none,
        setKey: async () => ({}), removeAccount: async () => ({}), rpc: async () => ({}),
      };
      me = peer.facts.self;
      screen = "app";
      send({ do: "hello", budget: 6 });
      send({ do: "visible", on: true });
      peer.start();
      return true;
    }
    if (params.has("bench") || params.has("mock")) {
      const benchOnly = params.has("bench");
      isBench = true;
      const themeParam = params.get("theme");
      if (themeParam === "dark" || themeParam === "light" || themeParam === "auto") {
        applyTheme(themeParam);
      }
      const rowCount = parseInt(params.get("rows") || "2000", 10) || 2000;
      const tabCount = parseInt(params.get("tabs") || "0", 10) || 0;
      const demo = params.get("demo") || "";
      const { createMockPeer } = await import("./mock.js");
      const mock = createMockPeer({
        rowCount,
        tabCount,
        demo,
        emit: text => heard(JSON.parse(text)),
      });
      tab = {
        admin: async (method, p = {}) => {
          if (!benchOnly && method === "sync") return { in_sync: false, group_id: "" };
          return JSON.parse(await mock.mitosisAdmin(method, JSON.stringify(p), ""));
        },
        app: line => mock.app(line),
        plugins: async (...args) => JSON.parse(await mock.plugins(...args)),
        models: async (...args) => JSON.parse(await mock.models(...args)),
        providers: async (...args) => JSON.parse(await mock.providers(...args)),
        accounts: async (...args) => JSON.parse(await mock.accounts(...args)),
        setKey: async (...args) => JSON.parse(await mock.setKey(...args)),
        removeAccount: async (...args) => JSON.parse(await mock.removeAccount(...args)),
        rpc: async (type, p = {}) => {
          if (!benchOnly && type === "get_available_models") return { models: [] };
          let ans;
          await mock.command(JSON.stringify({ id: "b1", type, ...p }));
          return ans || { models: [{ provider: "anthropic", id: "claude-sonnet-4-6" }] };
        },
      };
      ({ peer_id: me } = await tab.admin("self"));
      latestRelease = "0.27.0";
      if (!benchOnly) return true;
      send({ do: "hello", budget: 6 });
      send({ do: "visible", on: true });
      screen = "app";
      const openParam = params.get("open");
      if (openParam === "heavy") {
        setTimeout(() => focus("tab-heavy"), 30);
      } else if (openParam === "overview") {
        setTimeout(() => { overview = true; }, 40);
      } else if (openParam && (openParam === "usage" || openParam.startsWith("usage:"))) {
        setTimeout(() => {
          const from = openParam.slice(6);
          if (from) focus(from);
          usageOpen = true;
          syncVisibleTabs();
        }, 40);
      } else if (openParam === "split") {
        setTimeout(() => {
          focus("demo-tab-1");
          splitActiveTile("right", "demo-tab-2");
        }, 40);
      } else if (openParam) {
        setTimeout(() => focus(openParam), 30);
      } else if (tabCount >= 4) {
        setTimeout(() => {
          focus("tab-live");
          splitActiveTile("right", "tab-heavy");
          focus("tab-bench-3");
          focus("tab-heavy");
        }, 40);
      }
      const settingsParam = params.get("settings");
      if (settingsParam && ["general", "providers", "plugins", "mcp", "mitosis"].includes(settingsParam)) {
        setTimeout(() => openSettings(settingsParam, ""), 30);
      }
      return true;
    }

    const take = sessionStorage.getItem("orb.take");
    sessionStorage.removeItem("orb.take");
    if (take) {
      showError("taking your Orb over from the other tab…");
      moves?.postMessage("take");
    }
    let releaseLock = null;
    const held = await new Promise(resolve =>
      navigator.locks.request("orb-tab", take ? {} : { ifAvailable: true }, lock => {
        resolve(!!lock);
        return lock && new Promise(done => { releaseLock = done; });
      }),
    );
    if (!held) {
      elsewhereText = "Your Orb is open in another tab of this page.";
      screen = "elsewhere";
      return false;
    }
    try {
    showError("");
    if (moves) {
      moves.onmessage = ({ data }) => {
        if (data === "take") {
          sessionStorage.setItem("orb.moved", "1");
          location.reload();
        }
      };
    }

    const peerURL = new URL("peer.js", document.baseURI).href;
    const [{ spawnPeer }, response] = await Promise.all([
      import(/* @vite-ignore */ peerURL),
      fetch("peer.wasm.gz"),
    ]);
    if (!response.ok) throw new Error(`Wasm download failed: ${response.status}`);
    const answers = new Map();
    let rpcSeq = 0;

    const peer = spawnPeer({
      wasm: await new Response(response.body.pipeThrough(new DecompressionStream("gzip"))).arrayBuffer(),
      storage: "orb-tab",
      name: tabName(),
      env: { ORB_SETTINGS: JSON.stringify({ plugins: { memory: true } }) },
      emit: text => {
        const frame = JSON.parse(text);
        if (frame.t) return heard(frame);
        if (frame.type === "response" && answers.has(frame.id)) {
          answers.get(frame.id)(frame);
          answers.delete(frame.id);
        }
      },
      exit: () => {
        tab = null;
        releaseLock?.();
        showError("This tab's Orb stopped. Reload the page.");
      },
      run: runCodeMode,
    });

    tab = {
      admin: async (method, p = {}) => JSON.parse(await peer.mitosisAdmin(method, JSON.stringify(p), "")),
      app: line => peer.app(line),
      plugins: async (...args) => JSON.parse(await peer.plugins(...args)),
      models: async (...args) => JSON.parse(await peer.models(...args)),
      providers: async (...args) => JSON.parse(await peer.providers(...args)),
      accounts: async (...args) => JSON.parse(await peer.accounts(...args)),
      setKey: async (...args) => JSON.parse(await peer.setKey(...args)),
      removeAccount: async (...args) => JSON.parse(await peer.removeAccount(...args)),
      rpc: (type, p = {}) =>
        new Promise((resolve, reject) => {
          const id = `tab-${++rpcSeq}`;
          answers.set(id, frame => (frame.success ? resolve(frame.data) : reject(new Error(frame.error))));
          peer.command(JSON.stringify({ id, type, ...p })).then(refused => {
            if (refused) {
              answers.delete(id);
              reject(new Error(refused));
            }
          }, reject);
        }),
    };

    ({ peer_id: me } = await tab.admin("self"));
    approval();
    return true;
    } catch (err) {
      releaseLock?.();
      throw err;
    }
  }

  async function ensureLocalModel(available) {
    const { model } = await tab.rpc("get_state");
    if (model && model.provider !== "unknown") return;
    const models = available ?? (await tab.rpc("get_available_models")).models;
    if (models.length) await tab.rpc("new_session");
  }

  async function approval() {
    try {
      const owner = localStorage.getItem("orb.tab.owner");
      if (!owner) {
        // Browser runs its own Wasm agent locally without requiring Mitosis pairing first.
        await ensureLocalModel();
        showSync.reset();
        send({ do: "hello", budget: 6 });
        send({ do: "visible", on: !document.hidden });
        syncVisibleTabs();
        if (screen !== "settings") screen = "app";
        return;
      }
      const sync = tab.admin("sync").catch(() => null).then(async res => {
        if (!res?.group_id) await tab?.admin("trust", { peer_id: owner }).catch(() => {});
        else if (!joinedAt) joinedAt = Date.now();
        return res;
      });
      if (localStorage.getItem("orb.tab.approved")) {
        // A returning tab can resume its local session while the group reconnects.
        await ensureLocalModel();
      } else {
        const [synced, { models }] = await Promise.all([sync, tab.rpc("get_available_models")]);
        const ready = synced?.in_sync || models.length || (synced?.group_id &&
          Date.now() - joinedAt > 12000 &&
          await tab.admin("remote", { peer_id: owner, method: "agent.describe", params: {} })
            .then(() => true, () => false));
        if (!ready) {
          screen = "approve";
          setTimeout(approval, 2000);
          return;
        }
        if (models.length) await ensureLocalModel(models);
        localStorage.setItem("orb.tab.approved", "1");
      }
      showSync.reset();
      send({ do: "hello", budget: 6 });
      send({ do: "visible", on: !document.hidden });
      syncVisibleTabs();
      if (screen !== "settings") screen = "app";
    } catch (err) {
      showError(err.message);
      setTimeout(approval, 3000);
    }
  }

  function cancelApproval() {
    localStorage.removeItem("orb.tab.owner");
    joinedAt = 0;
    showError("");
    approval();
  }

  function parseInvitationCode(text) {
    try {
      const value = (text || "").trim();
      if (!value) return null;
      const code = value.split("orb-mitosis:v1:")[1]?.split(/\s/)[0];
      const inv = JSON.parse(code ? atob(code.replace(/-/g, "+").replace(/_/g, "/")) : value);
      if (!inv?.peer_id || !inv?.token) return null;
      return inv;
    } catch {
      return null;
    }
  }

  async function joinInvitation(text, additional = false) {
    showError("");
    const inv = parseInvitationCode(text);
    if (!inv) throw new Error("Paste the code orb mitosis --browser shows.");
    if (inv.expires && inv.expires * 1000 <= Date.now()) {
      throw new Error("This invitation expired. Generate a new QR code on your computer.");
    }
    if (!/^wss?:\/\//.test(inv.locator ?? "")) {
      throw new Error("That code is for the apps. For this tab, run orb mitosis --browser.");
    }
    if (!tab && !(await boot())) return;
    await tab.admin("join", inv);
    await tab.admin("trust", { peer_id: inv.peer_id });
    if (additional) {
      showToast("claimed · approve this tab on that device");
      return;
    }
    localStorage.setItem("orb.tab.owner", inv.peer_id);
    screen = "approve";
    approval();
  }

  function pairDevicePrompt() {
    spreadModalOpen = true;
  }

  async function forgetTab() {
    if (
      (await pick("forget this tab? its conversations here go with it", [
        { label: "keep it" },
        { label: "forget this tab" },
      ])) !== "forget this tab"
    ) {
      return;
    }
    await Promise.race([
      tab?.admin("sync", { remove: me }).catch(() => {}),
      new Promise(r => setTimeout(r, 3000)),
    ]);
    localStorage.setItem("orb.tab.forget", "1");
    location.reload();
  }

  function takeOverTab() {
    sessionStorage.setItem("orb.take", "1");
    location.reload();
  }

  function consumeHash() {
    const code = extractInvitationFromURL({ hash: location.hash, search: location.search });
    if (!code) return "";
    const params = new URLSearchParams(location.search);
    params.delete("join");
    const nextSearch = params.toString();
    history.replaceState(null, "", location.pathname + (nextSearch ? `?${nextSearch}` : ""));
    return code;
  }

  async function init() {
    if (localStorage.getItem("orb.tab.forget")) {
      for (const key of Object.keys(localStorage)) {
        if (key.startsWith("orb.tab.")) localStorage.removeItem(key);
      }
      await new Promise(resolve =>
        Object.assign(indexedDB.deleteDatabase("orb-tab"), {
          onsuccess: resolve,
          onerror: resolve,
          onblocked: resolve,
        }),
      );
    }

    window.matchMedia(`(min-width: ${CAROUSEL_MIN_VIEWPORT_WIDTH}px)`).addEventListener("change", syncVisibleTabs);
    document.addEventListener("visibilitychange", () => {
      send({ do: "visible", on: !document.hidden });
      syncVisibleTabs();
      if (!document.hidden) checkForUpdates(false);
    });
    if (!isBench) {
      checkForUpdates(false);
      setInterval(() => checkForUpdates(false), 30 * 60_000);
    }
    window.addEventListener("hashchange", () => {
      const code = consumeHash();
      if (!code.startsWith("orb-mitosis:v1:")) return;
      joinInvitation(code, !!localStorage.getItem("orb.tab.owner")).catch(err => showError(err.message));
    });

    const params = new URLSearchParams(location.search);
    if (params.has("bench")) {
      boot().catch(err => showError(err.message));
      return;
    }

    const linked = consumeHash();
    if (sessionStorage.getItem("orb.moved")) {
      sessionStorage.removeItem("orb.moved");
      elsewhereText = "Your Orb moved to another tab of this page.";
      screen = "elsewhere";
    } else {
      boot()
        .then(ok => {
          if (ok && linked.startsWith("orb-mitosis:v1:")) {
            return joinInvitation(linked, !!localStorage.getItem("orb.tab.owner"));
          }
        })
        .catch(err => showError(err.message));
    }
  }

  function maybeRestoreFocus() {
    if (
      screen === "app" &&
      !overview &&
      !mitosisMap &&
      !modelDeckOpen &&
      !launcherMode &&
      !shortcutsOpen &&
      !spreadModalOpen &&
      !explorerPeer &&
      !terminalTab &&
      !viewerImage &&
      !pickerState &&
      !isFileTabId(activeTabId())
    ) {
      focusTick++;
    }
  }

  return {
    get screen() { return screen; },
    set screen(v) { screen = v; },
    get elsewhereText() { return elsewhereText; },
    get me() { return me; },
    get fingerprint() { return shortPeer(me); },
    get error() { return error; },
    get state() { return state; },
    get home() { return home; },
    get rowsByTab() { return rowsByTab; },
    get workspaces() {
      return workspaces.map(ws => ({
        id: ws.id,
        tree: ws.tree,
        activeTileId: ws.activeTileId,
        leaves: listLeaves(ws.tree),
        isSplit: !isLeaf(ws.tree),
      }));
    },
    get activeWorkspaceId() { return activeWorkspaceId; },
    get isHome() { return !activeWorkspaceId; },
    get carouselEnabled() { return carouselEnabled; },
    get carouselDir() { return carouselDir; },
    toggleCarousel,
    stepWorkspace,
    get tileTree() { return currentTree(); },
    get activeTileId() { return currentActiveTileId(); },
    get zoomedTileId() { return zoomedTileId; },
    get isSplit() { return wide && isSplit(); },
    get displayTree() { return displayTree(); },
    get visibleTabs() { return overview || mitosisMap || (usageOpen && wide) ? [] : visibleTabIds(displayTree()); },
    get shown() { return activeTabId(); },
    get splitTab() {
      const tree = currentTree();
      const actId = currentActiveTileId();
      const leaves = listLeaves(tree);
      return leaves.length > 1 ? (leaves.find(l => l.id !== actId)?.tab || leaves[1]?.tab || "") : "";
    },
    get overview() { return overview; },
    set overview(v) {
      const next = !!v;
      if (overview === next) return;
      overview = next;
      if (overview) mitosisMap = usageOpen = false;
      syncVisibleTabs();
    },
    get usageOpen() { return usageOpen; },
    get wide() { return wide; },
    get deferredAsks() { return deferredAsks; },
    toggleUsage,
    activityEntries,
    stepActivity,
    deferAsk,
    isAskDeferred,
    openAsk,
    get mitosisMap() { return mitosisMap; },
    get deviceFilter() { return deviceFilter; },
    set deviceFilter(v) { deviceFilter = v; },
    get dismissedLaunch() { return dismissedLaunch; },
    set dismissedLaunch(v) { dismissedLaunch = v; },
    get theme() { return theme; },
    // The wide layout is always the sidebar; phones have their own.
    get navMode() { return "sidebar"; },
    get sidebarSide() { return sidebarSide; },
    get sidebarWidth() { return sidebarWidth; },
    get sidebarCollapsed() { return sidebarCollapsed; },
    get isBench() { return isBench; },
    get settingsPage() { return settingsPage; },
    get latestRelease() { return latestRelease || state.latest || ""; },
    get outdatedMachines() {
      const lat = latestRelease || state.latest || "";
      if (!lat) return [];
      return (home.machines || []).filter(m => m.connected && m.version && semverNewer(lat, m.version));
    },
    get shouldShowUpdatePill() {
      const lat = latestRelease || state.latest || "";
      if (!lat || isBench) return false;
      if (updateSnoozeVer === lat && updateSnoozeUntil > Date.now()) return false;
      return (home.machines || []).some(m => m.connected && m.version && semverNewer(lat, m.version));
    },
    dismissUpdatePill() {
      const lat = latestRelease || state.latest || "";
      const until = Date.now() + 12 * 60 * 60_000;
      updateSnoozeVer = lat;
      updateSnoozeUntil = until;
      try {
        localStorage.setItem("orb.update.snoozeVer", lat);
        localStorage.setItem("orb.update.snoozeUntil", String(until));
      } catch {}
    },
    checkForUpdates,
    get modelDeckOpen() { return modelDeckOpen; },
    set modelDeckOpen(v) {
      const was = modelDeckOpen;
      modelDeckOpen = v;
      if (was && !v) maybeRestoreFocus();
    },
    get modelDeckTab() { return modelDeckTab; },
    get modelDeckAnchor() { return modelDeckAnchor; },
    get modelDeckPeer() { return modelDeckPeer; },
    get launcherMode() { return launcherMode; },
    set launcherMode(mode) {
      launcherMode = mode;
      if (mode) {
        modelDeckOpen = shortcutsOpen = spreadModalOpen = false;
        explorerPeer = "";
      }
    },
    get editingEntry() { return editingEntry; },
    get openFiles() { return openFiles; },
    get recentFiles() { return recentFiles; },
    get shortcutsOpen() { return shortcutsOpen; },
    set shortcutsOpen(v) {
      const was = shortcutsOpen;
      shortcutsOpen = v;
      if (was && !v) maybeRestoreFocus();
    },
    get spreadModalOpen() { return spreadModalOpen; },
    set spreadModalOpen(v) { spreadModalOpen = v; },
    get explorerPeer() { return explorerPeer; },
    set explorerPeer(v) { explorerPeer = v; },
    get terminalTab() { return terminalTab; },
    set terminalTab(v) { terminalTab = v; },
    toggleTerminal(id) {
      terminalTab = terminalTab === id ? "" : (id || "");
    },
    get viewerImage() { return viewerImage; },
    set viewerImage(v) { viewerImage = v; },
    get pickerState() { return pickerState; },
    get inlinePaletteOpen() { return inlinePaletteOpen; },
    set inlinePaletteOpen(v) { inlinePaletteOpen = v; },
    get toolsToggleSeq() { return toolsToggleSeq; },
    get toolsDefaultExpanded() { return toolsDefaultExpanded; },
    get toastState() { return toastState; },
    get defaultsByPeer() { return defaultsByPeer; },
    get providersByPeer() { return providersByPeer; },
    get accountsByPeer() { return accountsByPeer; },
    get hiddenPeers() { return hiddenPeers; },
    get aimVersion() { return aimVersion; },
    get focusTick() { return focusTick; },
    get pendingQuote() { return pendingQuote; },
    get rawTab() { return tab; },

    init,
    applyTheme,
    setSidebarSide,
    setSidebarWidth,
    toggleSidebarCollapse,
    toggleSidebar,
    showError,
    showToast,
    dismissToast,
    send,
    ask,
    getCachedImage,
    getImage,
    openImageViewer,
    getTab,
    getMachine,
    activeTabId,
    focus,
    focusTile,
    focusWorkspacePane,
    closeWorkspacePane,
    detachWorkspacePane,
    unsplitWorkspace,
    cycleTile,
    toggleOverview,
    toggleMitosisMap,
    toggleSplit,
    splitActiveTile,
    closeTile: closeTileById,
    setSplitRatio: setSplitRatioById,
    equalizeTiles,
    toggleZoomTile,
    dropTabOnTile,
    launchers,
    getAim,
    aimAt,
    defaultPeer,
    openEntry,
    archiveEntry,
    archiveWithUndo,
    undoArchive,
    get archivedUndo() { return archivedUndo; },
    get restored() { return restored; },
    openExchange,
    stepTab,
    getDraft,
    setDraft,
    getHistory,
    submitMessage,
    registerPromptDrop,
    dispatchDroppedFiles,
    attachFiles,
    readMeta,
    invalidateMeta,
    ensureDefaults,
    refreshPeerMeta,
    setDefaultModel,
    switchAccount,
    saveLocalKey,
    removeLocalAccount,
    cycleReasoning,
    toggleToolsExpanded,
    openModelDeck,
    startLogin,
    openSettings,
    pick,
    renamePrompt,
    openTabMenu,
    openThreadMenu,
    openDeviceMenu,
    setMachineHue,
    pickMachineHue,
    hidePeer,
    unhidePeer,
    isPeerHidden,
    parseInvitationCode,
    joinInvitation,
    cancelApproval,
    pairDevicePrompt,
    forgetTab,
    takeOverTab,
    bumpFocus() { focusTick++; },
    quoteIntoPrompt(text) {
      const formatted = formatQuote(text);
      if (!formatted) {
        focusTick++;
        return;
      }
      const targetTabId = activeTabId() || currentActiveTileId();
      pendingQuote = { tabId: targetTabId, text: formatted, nonce: Date.now() + Math.random() };
      focusTick++;
    },
    // An open message menu's close, so Escape closes it first (App's overlay stack).
    get messageMenuClose() { return messageMenuClose; },
    set messageMenuClose(fn) { messageMenuClose = fn || null; },
    // The same way in, as is: a message copied back into the composer, focused.
    insertIntoPrompt(text) {
      const raw = String(text || "").trim();
      if (!raw) return;
      pendingQuote = { tabId: activeTabId() || currentActiveTileId(), text: raw, nonce: Date.now() + Math.random() };
      focusTick++;
    },
    consumeQuote(tabId) {
      if (!pendingQuote) return "";
      if (pendingQuote.tabId && tabId && pendingQuote.tabId !== tabId) return "";
      const txt = pendingQuote.text;
      pendingQuote = null;
      return txt;
    },
    setAccounts(peer, list) { accountsByPeer = { ...accountsByPeer, [peer]: list }; },
    fsList(machine, path = "") {
      return ask("fs.list", { machine, path });
    },
    fsFind(machine, root = "", query = "", limit = 40) {
      return ask("fs.find", { machine, path: root, query, limit });
    },
    fsRead(machine, path) {
      return ask("fs.read", { machine, path });
    },
    fsWrite(machine, path, content, { binary = false, modTime = 0 } = {}) {
      return ask("fs.write", { machine, path, content, binary, mod_time: modTime });
    },
    fsDelete(machine, path) {
      return ask("fs.delete", { machine, path });
    },
    openFile(machine, path, splitSide = "") {
      const written = openFiles.find(f => f.machine === machine && f.path === path && !f.draft);
      const id = written?.id || makeFileTabId(machine, path);
      const parsed = parseFileTabId(id);
      if (!written && !openFiles.some(f => f.id === id)) {
        openFiles = [...openFiles, { id, ...parsed, dirty: false }];
        storeOpenFiles();
      }
      const nextRecent = [{ machine: parsed.machine, path: parsed.path, name: parsed.name }, ...recentFiles.filter(f => !(f.machine === parsed.machine && f.path === parsed.path))].slice(0, 12);
      recentFiles = nextRecent;
      try {
        localStorage.setItem("orb.tab.recentFiles", JSON.stringify(nextRecent));
      } catch {}
      if (splitSide === "right" || splitSide === "bottom" || splitSide === "left" || splitSide === "top") {
        splitActiveTile(splitSide, id);
      } else {
        focus(id);
      }
      return id;
    },
    closeFileTab(id) {
      forgetFile(id);
      const prevIdx = workspaces.findIndex(w => findLeafByTab(w.tree, id));
      workspaces = removeTabFromWorkspaces(workspaces, id);
      if (activeWorkspaceId && !workspaces.some(w => w.id === activeWorkspaceId)) {
        const fallback = workspaces[prevIdx] || workspaces[prevIdx - 1] || null;
        activeWorkspaceId = fallback ? fallback.id : "";
      }
      if (zoomedTileId && !findLeaf(currentTree(), zoomedTileId)) zoomedTileId = "";
      syncVisibleTabs();
      persistLayout();
      updateTitle();
    },
    // A new file opens at once as an empty draft in `folder`; it is written when left.
    newFile(machine, folder = "", splitSide = "", name = "") {
      const id = makeFileTabId(machine, joinPath(folder, `+new-${Date.now().toString(36)}`));
      openFiles = [...openFiles, { id, machine, path: "", folder, name, named: !!name, draft: true, dirty: false }];
      storeOpenFiles();
      if (["right", "bottom", "left", "top"].includes(splitSide)) splitActiveTile(splitSide, id);
      else focus(id);
      return id;
    },
    // ⌘N in a file: a new one beside it.
    newFileBeside(id) {
      const f = openFiles.find(x => x.id === id);
      if (!f) return "";
      return this.newFile(f.machine, f.draft ? f.folder : dirOf(f.path));
    },
    updateFile(id, fields) {
      const file = openFiles.find(f => f.id === id);
      if (!file || Object.entries(fields).every(([k, v]) => file[k] === v)) return;
      openFiles = openFiles.map(f => f === file ? { ...file, ...fields } : f);
      storeOpenFiles();
    },
    async editMessage(tabId, entryId, text) {
      const res = await ask("edit", { tab: tabId, entry_id: entryId, text });
      editingEntry = null;
      return res;
    },
    async switchBranch(tabId, entryId) {
      return ask("branch", { tab: tabId, entry_id: entryId });
    },
    startEditingEntry(tabId, entryId) {
      editingEntry = { tabId, entryId };
    },
    stopEditingEntry() {
      editingEntry = null;
    },
  };
}

export const orb = createOrbStore();
