import { withDateLabels } from "./instrument.js";
import { fileIconName, named, tidy } from "./utils.js";

export function launcherShortcut(e, navigating) {
  if (e.shiftKey || e.isComposing) return "";
  const key = e.key.toLowerCase();
  if (e.altKey) return !e.metaKey && !e.ctrlKey && (key === "t" || e.code === "KeyT") ? "new" : "";
  if (!e.metaKey && !e.ctrlKey) return "";
  if (key === "t") return "new";
  if (key === "k" || (key === "p" && !(navigating && e.ctrlKey))) return "go";
  return "";
}

export const shared = { machine: "mitosis", name: "Shared files", root: "" };

export function fileScope(orb) {
  const tab = orb.getTab(orb.activeTabId());
  const peer = tab && orb.getMachine(tab.peer);
  if (!peer?.connected || peer.self || !tab.cwd || tab.cwd === "/" || orb.isPeerHidden(peer.id)) return shared;
  return { machine: peer.id, name: peer.name, root: tab.cwd };
}

export function fileSearch(text, scope) {
  const q = text.trim();
  if (q.startsWith("@shared:")) return { ...shared, query: q.slice(8).trim() };
  if (!q.startsWith("@") && !/^(?:[.~]?\/|[\w-]+\/)/.test(q)) return null;
  let query = q.replace(/^@\s*/, "").replace(/^\.\//, "");
  for (const root of [scope.root, tidy(scope.root)]) {
    if (root && query.startsWith(root + "/")) query = query.slice(root.length + 1);
  }
  return { ...scope, query };
}

// Cleanup also invalidates replies that have already left the browser.
export function loadResults(request, publish, delay = 0) {
  let stale = false;
  const timer = setTimeout(async () => {
    try {
      const result = await request();
      if (!stale) publish(result);
    } catch (error) {
      if (!stale) publish({ error: error.message || "Could not load results" });
    }
  }, delay);
  return () => {
    stale = true;
    clearTimeout(timer);
  };
}

function actions(orb) {
  return [
    { icon: "home", label: "Home", keywords: "all devices & threads", kbd: "Alt+H", run: () => orb.focus("") },
    { icon: "settings", label: "Settings", keywords: "general theme defaults shortcuts", kbd: "⌘,", run: () => orb.openSettings("", orb.defaultPeer()) },
    { icon: "options", label: "Model & reasoning", keywords: "switch model or effort", kbd: "Ctrl+M", run: () => orb.openModelDeck() },
    { icon: "grid", label: "Overview", keywords: "grid live cards of open tabs", kbd: "Ctrl+G", run: () => orb.toggleOverview() },
    { icon: "archive", label: "Archived threads", archived: true },
    ...(orb.getTab(orb.activeTabId()) ? [{ icon: "reload", label: "Refresh conversation", keywords: "sync reconnect", run: () => orb.send({ do: "tab.sync", tab: orb.activeTabId() }) }] : []),
    { icon: "split-h", label: "Toggle workspace carousel", detail: orb.carouselEnabled ? "on" : "off", kbd: "Alt+\\", run: () => orb.toggleCarousel() },
    { icon: "shared", label: "Mitosis map", detail: "devices and sessions", run: () => orb.toggleMitosisMap() },
    { icon: "split-h", label: "Split right", detail: "open a pane to the right", kbd: "⌘/Alt+D", run: () => orb.splitActiveTile("right") },
    { icon: "split-v", label: "Split down", detail: "open a pane below", kbd: "⌘/Alt+⇧D", run: () => orb.splitActiveTile("bottom") },
    ...(orb.isSplit
      ? [
          { icon: "grid", label: orb.zoomedTileId ? "Restore split" : "Zoom tile", detail: "expand active pane to full screen", kbd: "⌘⇧↩", run: () => orb.toggleZoomTile() },
          { icon: "split-h", label: "Even out tiles", detail: "equalize split pane sizes", kbd: "Alt+⇧=", run: () => orb.equalizeTiles() },
          { icon: "x", label: "Close split tile", detail: "close the active pane", kbd: "Alt+W", run: () => orb.closeTile() },
        ]
      : []),
    { icon: "options", label: "Cycle reasoning level", detail: "step thinking effort", kbd: "Shift+Tab", run: () => orb.cycleReasoning() },
    { icon: "terminal", label: "Toggle tool outputs", detail: "expand or collapse tool runs", kbd: "Ctrl+O", run: () => orb.toggleToolsExpanded() },
    { icon: "settings", label: "Settings · Providers", detail: "accounts, quotas, sign-in", run: () => orb.openSettings("providers", orb.defaultPeer()) },
    { icon: "settings", label: "Settings · Plugins", detail: "toggle capabilities", run: () => orb.openSettings("plugins", orb.defaultPeer()) },
    { icon: "terminal", label: "MCP servers", detail: "remote & local MCP tools, OAuth sign-in", run: () => orb.openSettings("mcp", "") },
    { icon: "shared", label: "Settings · Mitosis", detail: "devices, sync group, updates", run: () => orb.openSettings("mitosis", orb.defaultPeer()) },
    { icon: "reload", label: "Check for updates", detail: orb.latestRelease ? `latest ${orb.latestRelease}` : "release check", run: () => orb.checkForUpdates(true) },
    { icon: "shared", label: "Pair / Spread Mitosis", detail: "SSH spread, invite link, code, or join", run: () => (orb.spreadModalOpen = true) },
    { icon: "keyboard", label: "Keyboard shortcuts", detail: "full reference", kbd: "?", run: () => (orb.shortcutsOpen = true) },
    { icon: "options", label: `Navigation: ${orb.navMode === "sidebar" ? "Sidebar" : "Top bar"}`, detail: "switch between top bar and sidebar (⇧↑↓)", kbd: "⌘B", run: () => orb.setNavMode(orb.navMode === "sidebar" ? "topbar" : "sidebar") },
    { icon: "options", label: `Theme: ${orb.theme}`, detail: "cycle auto → light → dark", run: () => orb.applyTheme({ auto: "light", light: "dark", dark: "auto" }[orb.theme] || "auto") },
  ];
}

function matches(item, q) {
  return !q || [item.label, item.detail, item.kbd, item.keywords].some(s => s?.toLowerCase().includes(q));
}

export function rootItems(orb, mode, text, scope) {
  const q = text.trim().toLowerCase();
  const tabs = orb.state.tabs || [];
  const active = orb.activeTabId();
  const starts = [];
  const find = { icon: "search", label: "Find files", keywords: "recent files", detail: scope.name, kbd: "@", prefix: "@" };
  const write = {
    id: "new-file", icon: "plus", label: "New file", keywords: "create write note markdown",
    detail: scope === shared ? scope.name : `${scope.name} ${tidy(scope.root)}`,
    run: split => orb.newFile(scope.machine, scope.root, split),
  };
  const files = [{ icon: "shared", label: "Browse shared files", detail: "Mitosis pack", browse: shared }];
  if (scope !== shared) files.push({ icon: "search", label: "Find shared files", detail: "Mitosis pack", prefix: "@shared:" });
  const terminals = [];
  for (const m of orb.home.machines || []) {
    if (orb.isPeerHidden(m.id)) continue;
    if (m.self || (m.connected && m.launch)) {
      const start = cwd => ({
        id: "new:" + m.id + cwd, peer: m.id, hue: m.hue || 0,
        label: cwd ? "New chat in " + tidy(cwd).split("/").at(-1) : "New chat on " + m.name,
        detail: cwd ? m.name : "", keywords: "new conversation " + cwd,
        run(split) {
          orb.aimAt(m.id, cwd);
          if (split) orb.splitActiveTile(split);
          else orb.focus("");
          orb.bumpFocus();
        },
      });
      if (scope.machine === m.id && scope.root) starts.unshift(start(scope.root));
      starts.push(start(""));
    }
    if (m.self || !m.connected) continue;
    const tab = tabs.find(t => t.id === active && t.peer === m.id) || tabs.find(t => t.peer === m.id);
    if (tab) terminals.push({
      id: "terminal:" + m.id, icon: "terminal", label: "Terminal on " + m.name, detail: tidy(tab.cwd),
      run: () => (orb.terminalTab = tab.id),
    });
    files.push({
      id: "browse:" + m.id, icon: "folder", label: "Open file on " + m.name, detail: "browse files",
      browse: { machine: m.id, name: m.name, root: "" },
    });
    if (m.launch) files.push({
      id: "folder:" + m.id, icon: "folder", label: "Browse folders on " + m.name, detail: "start a chat",
      run: () => (orb.explorerPeer = m.id),
    });
  }

  const conversations = [];
  const priority = t => t.id === active ? 3 : t.ask ? 0 : t.unread ? 1 : 2;
  const ordered = q ? tabs : [...tabs].sort((a, b) => priority(a) - priority(b));
  for (const t of ordered) {
    const state = t.ask ? "needs you" : t.unread ? `${t.unread} unread` : "";
    const row = {
      id: "open:" + t.id, peer: t.peer, live: t.busy, asks: !!t.ask, label: named(t.title),
      detail: [state, t.where].filter(Boolean).join(" · "), keywords: "open conversation " + (t.cwd || ""),
      run: split => split ? orb.splitActiveTile(split, t.id) : orb.focus(t.id),
    };
    if (matches(row, q)) conversations.push(row);
    if (conversations.length >= 40) break;
  }
  for (const entry of orb.home.entries || []) {
    if (conversations.length >= 40) break;
    if (entry.tab || orb.isPeerHidden(entry.machine)) continue;
    const row = {
      id: "thread:" + entry.key, peer: entry.machine, live: entry.live, asks: entry.asks,
      label: named(entry.title), entry, keywords: "recent threads " + (entry.cwd || ""),
      detail: orb.getMachine(entry.machine)?.name || tidy(entry.cwd),
      run: split => orb.openEntry(entry.key, split),
    };
    if (matches(row, q)) conversations.push(row);
  }

  const options = mode === "new" ? [...starts, ...terminals, find, write, ...actions(orb), ...files] : [
    { icon: "plus", label: "New tab", kbd: "Alt+T", nextMode: "new" },
    ...actions(orb), find, write, ...terminals, ...files, ...starts,
  ];
  const filtered = options.filter(row => matches(row, q));
  if (mode === "new") return [...filtered, ...conversations.slice(0, q ? 40 : 8)];
  return [...conversations.slice(0, 4), ...filtered, ...conversations.slice(4)];
}

const words = s => String(s || "").toLowerCase().split(/[^\p{L}\p{N}]+/u);

// The search panel's conversations for `text`, best matches first: titles that start with it,
// then titles with a word that does, then titles holding it, then rows whose folder, device or
// preview line holds it. Ties keep Home's order; no text keeps them all.
export function searchConversations(entries, text) {
  const q = text.trim().toLowerCase();
  const list = entries || [];
  if (!q) return list.slice();
  const ranked = [];
  list.forEach((e, i) => {
    const title = named(e.title).toLowerCase();
    let rank = -1;
    if (title.startsWith(q)) rank = 0;
    else if (words(title).some(w => w && w.startsWith(q))) rank = 1;
    else if (title.includes(q)) rank = 2;
    else if ([e.folder, e.cwd, e.where, e.detail].some(x => String(x || "").toLowerCase().includes(q))) rank = 3;
    if (rank >= 0) ranked.push([rank, i, e]);
  });
  return ranked.sort((a, b) => a[0] - b[0] || a[1] - b[1]).map(r => r[2]);
}

function openEntry(orb, entry, split) {
  if (entry.tab && orb.getTab(entry.tab)) return split ? orb.splitActiveTile(split, entry.tab) : orb.focus(entry.tab);
  orb.openEntry(entry.key, split);
}

// The search panel (⌘K). Empty, it offers a new conversation and then every conversation under
// Home's date labels in Home's order; typing narrows the conversations (best first), then lists
// the commands and files that match under `Commands` and `Files` labels. A label is an item
// with `group`; `found` are the file matches the panel looked up for the text, and `older` the
// view's own matches over every conversation, listed under `Older` when Home doesn't hold them.
export function searchItems(orb, text, scope, { found = [], older = [], now = Date.now(), newKbd = "" } = {}) {
  const q = text.trim().toLowerCase();
  const entries = orb.activityEntries();
  const conversation = e => ({ id: "conv:" + e.key, entry: e, run: split => openEntry(orb, e, split) });
  if (!q) {
    const fresh = {
      id: "new", label: "New conversation", kbd: newKbd,
      run(split) {
        if (split) orb.splitActiveTile(split);
        else orb.focus("");
        orb.bumpFocus?.();
      },
    };
    return [fresh, ...withDateLabels(entries, now).map(x => (x.label && !x.key ? { id: "g:" + x.label, group: x.label } : conversation(x)))];
  }
  const out = searchConversations(entries, text).map(conversation);
  const held = new Set(entries.map(e => e.key));
  const old = (older || []).filter(e => !held.has(e.key) && !orb.isPeerHidden(e.machine));
  if (old.length) out.push({ id: "g:Older", group: "Older" }, ...old.map(conversation));
  const others = rootItems(orb, "go", "", scope).filter(row => !row.nextMode && !row.id?.startsWith("open:") && !row.id?.startsWith("thread:"));
  const commands = others.filter(row => matches(row, q));
  if (commands.length) out.push({ id: "g:Commands", group: "Commands" }, ...commands);
  const seen = new Set();
  const files = [];
  for (const f of orb.recentFiles || []) {
    if (orb.isPeerHidden(f.machine) || !String(f.name || f.path).toLowerCase().includes(q)) continue;
    const name = f.machine === "mitosis" ? shared.name : orb.getMachine(f.machine)?.name || f.machine;
    files.push(fileRow({ machine: f.machine, name }, { ...f, rel: tidy(f.path) }));
  }
  for (const f of found || []) files.push(fileRow(scope, f));
  const unique = files.filter(r => !seen.has(r.id) && seen.add(r.id));
  if (unique.length) out.push({ id: "g:Files", group: "Files" }, ...unique.slice(0, 12));
  return out;
}

export function fileRow(scope, file) {
  const label = file.rel || file.name;
  return {
    id: "file:" + scope.machine + "|" + file.path, label: file.dir ? label + "/" : label,
    icon: fileIconName(file.name, file.dir), detail: scope.name,
    browse: file.dir ? { ...scope, root: file.path } : null,
    complete: label, machine: scope.machine, path: file.path,
  };
}
