// Recursive binary split-tile layout tree for Web, aligned with platforms/desktop/tiles.go.
// A node is either a leaf { id, tab } (tab === "" renders Home) or a split
// { id, dir: "h" | "v", ratio: 0.18..0.82, a, b }.

export const FILE_TAB_PREFIX = "file:";

export function makeFileTabId(machine, path) {
  return `${FILE_TAB_PREFIX}${machine || "mitosis"}|${path || ""}`;
}

export function isFileTabId(id) {
  return typeof id === "string" && id.startsWith(FILE_TAB_PREFIX) && id.includes("|");
}

export function parseFileTabId(id) {
  if (!isFileTabId(id)) return null;
  const rest = id.slice(FILE_TAB_PREFIX.length);
  const idx = rest.indexOf("|");
  if (idx < 0) return null;
  const machine = rest.slice(0, idx);
  const path = rest.slice(idx + 1);
  const name = path.split("/").filter(Boolean).pop() || path || "file";
  return { machine, path, name };
}

let seq = 1;
function nextId(prefix = "t") {
  return `${prefix}${seq++}`;
}

export function isLeaf(node) {
  return !!node && !node.dir;
}

export function makeLeaf(tab = "", id = "") {
  return { id: id || nextId("tile-"), tab: tab || "" };
}

export function listLeaves(node, out = []) {
  if (!node) return out;
  if (isLeaf(node)) {
    out.push(node);
    return out;
  }
  listLeaves(node.a, out);
  listLeaves(node.b, out);
  return out;
}

export function findLeaf(node, id) {
  if (!node || !id) return null;
  if (isLeaf(node)) return node.id === id ? node : null;
  return findLeaf(node.a, id) || findLeaf(node.b, id);
}

export function findLeafByTab(node, tabId) {
  if (!node || !tabId) return null;
  if (isLeaf(node)) return node.tab === tabId ? node : null;
  return findLeafByTab(node.a, tabId) || findLeafByTab(node.b, tabId);
}

export function visibleTabIds(node) {
  const seen = new Set();
  const ids = [];
  for (const leaf of listLeaves(node)) {
    if (leaf.tab && !isFileTabId(leaf.tab) && !seen.has(leaf.tab)) {
      seen.add(leaf.tab);
      ids.push(leaf.tab);
    }
  }
  return ids;
}

export function setTileTab(node, tileId, tabId) {
  if (!node) return node;
  if (isLeaf(node)) {
    return node.id === tileId ? { ...node, tab: tabId || "" } : node;
  }
  const a = setTileTab(node.a, tileId, tabId);
  const b = setTileTab(node.b, tileId, tabId);
  if (a === node.a && b === node.b) return node;
  return { ...node, a, b };
}

// Split targetId on side ("right" | "left" | "bottom" | "top") with newTab.
// Caps at 6 tiles to keep panes readable, matching Desktop's room guard.
export function splitTile(tree, targetId, side = "right", newTab = "") {
  const leaves = listLeaves(tree);
  if (leaves.length >= 6) return { tree, createdId: "" };
  const dir = side === "top" || side === "bottom" ? "v" : "h";
  const before = side === "left" || side === "top";
  const created = makeLeaf(newTab);

  function walk(node) {
    if (!node) return node;
    if (isLeaf(node)) {
      if (node.id !== targetId) return node;
      return {
        id: nextId("split-"),
        dir,
        ratio: 0.5,
        a: before ? created : node,
        b: before ? node : created,
      };
    }
    const a = walk(node.a);
    const b = walk(node.b);
    if (a === node.a && b === node.b) return node;
    return { ...node, a, b };
  }

  const next = walk(tree);
  if (next === tree) return { tree, createdId: "" };
  return { tree: equalizeTree(next), createdId: created.id };
}

export function closeTile(tree, targetId) {
  if (!tree) return { tree: makeLeaf(""), nextActiveId: "" };
  if (isLeaf(tree)) {
    if (tree.id !== targetId) return { tree, nextActiveId: tree.id };
    const cleared = { ...tree, tab: "" };
    return { tree: cleared, nextActiveId: cleared.id };
  }

  let promoted = null;
  function walk(node) {
    if (isLeaf(node)) return node;
    if (isLeaf(node.a) && node.a.id === targetId) {
      promoted = listLeaves(node.b)[0] || null;
      return node.b;
    }
    if (isLeaf(node.b) && node.b.id === targetId) {
      promoted = listLeaves(node.a).at(-1) || null;
      return node.a;
    }
    const a = walk(node.a);
    const b = walk(node.b);
    if (a === node.a && b === node.b) return node;
    return { ...node, a, b };
  }

  const next = walk(tree);
  const equalized = next === tree ? tree : equalizeTree(next);
  const leaves = listLeaves(equalized);
  const nextActiveId = promoted?.id || leaves[0]?.id || "";
  return { tree: equalized, nextActiveId };
}

export function setSplitRatio(node, splitId, ratio) {
  if (!node || isLeaf(node) || !Number.isFinite(ratio)) return node;
  const clamped = Math.max(0.18, Math.min(0.82, ratio));
  if (node.id === splitId) {
    return { ...node, ratio: clamped };
  }
  const a = setSplitRatio(node.a, splitId, clamped);
  const b = setSplitRatio(node.b, splitId, clamped);
  if (a === node.a && b === node.b) return node;
  return { ...node, a, b };
}

// Count contiguous panes along axis dir so a 3-way split gets 1/3 + 2/3 -> 1/2 + 1/2 = 1/3 each.
function axisSpan(node, dir) {
  if (!node || isLeaf(node) || node.dir !== dir) return 1;
  return axisSpan(node.a, dir) + axisSpan(node.b, dir);
}

export function equalizeTree(node) {
  if (!node || isLeaf(node)) return node;
  const a = equalizeTree(node.a);
  const b = equalizeTree(node.b);
  const sa = axisSpan(a, node.dir);
  const sb = axisSpan(b, node.dir);
  return { ...node, ratio: Math.max(0.18, Math.min(0.82, sa / (sa + sb))), a, b };
}

export function pruneTree(node, validTabIds) {
  if (!node) return node;
  if (isLeaf(node)) {
    return node.tab && !validTabIds.has(node.tab) ? { ...node, tab: "" } : node;
  }
  const a = pruneTree(node.a, validTabIds);
  const b = pruneTree(node.b, validTabIds);
  if (a === node.a && b === node.b) return node;
  return { ...node, a, b };
}

export function serializeTree(node) {
  if (!node) return null;
  if (isLeaf(node)) return { tab: node.tab || "" };
  return {
    dir: node.dir,
    ratio: Math.round((node.ratio ?? 0.5) * 1000) / 1000,
    a: serializeTree(node.a),
    b: serializeTree(node.b),
  };
}

export function deserializeTree(raw) {
  if (!raw || typeof raw !== "object") return null;
  if (raw.dir === "h" || raw.dir === "v") {
    const a = deserializeTree(raw.a);
    const b = deserializeTree(raw.b);
    if (!a || !b) return a || b || null;
    const ratio = Number.isFinite(raw.ratio) ? Math.max(0.18, Math.min(0.82, raw.ratio)) : 0.5;
    return { id: nextId("split-"), dir: raw.dir, ratio, a, b };
  }
  return makeLeaf(typeof raw.tab === "string" ? raw.tab : "");
}

// Arc-style Workspace Groups: each top-level tab is a workspace { id, tree, activeTileId }.
// Splits live INSIDE a workspace's tree without affecting any other top-level tab.

export function makeWorkspace(tabId = "", id = "") {
  const leaf = makeLeaf(tabId);
  return { id: id || nextId("ws-"), tree: leaf, activeTileId: leaf.id };
}

export function findWorkspaceByTab(workspaces, tabId) {
  if (!tabId || !Array.isArray(workspaces)) return null;
  for (const workspace of workspaces) {
    const leaf = findLeafByTab(workspace.tree, tabId);
    if (leaf) return { workspace, leaf };
  }
  return null;
}

export function removeTabFromWorkspaces(workspaces, tabId, exceptWorkspaceId = "") {
  if (!tabId || !Array.isArray(workspaces)) return workspaces || [];
  const next = [];
  for (const ws of workspaces) {
    if (ws.id === exceptWorkspaceId) {
      next.push(ws);
      continue;
    }
    let tree = ws.tree;
    let activeTileId = ws.activeTileId;
    let drop = false;
    while (true) {
      const leaf = findLeafByTab(tree, tabId);
      if (!leaf) break;
      if (isLeaf(tree)) {
        drop = true;
        break;
      }
      const res = closeTile(tree, leaf.id);
      tree = res.tree;
      if (activeTileId === leaf.id) activeTileId = res.nextActiveId;
    }
    if (!drop) {
      next.push(tree === ws.tree && activeTileId === ws.activeTileId ? ws : { ...ws, tree, activeTileId });
    }
  }
  return next;
}

export function syncWorkspaces(workspaces, orderedTabIds) {
  const validSet = new Set(orderedTabIds || []);
  const next = [];
  const covered = new Set();

  for (const ws of workspaces || []) {
    let tree = ws.tree;
    let activeTileId = ws.activeTileId;
    let drop = false;
    for (const leaf of listLeaves(tree)) {
      if (leaf.tab && !validSet.has(leaf.tab)) {
        if (isLeaf(tree)) {
          drop = true;
          break;
        }
        const res = closeTile(tree, leaf.id);
        tree = res.tree;
        if (activeTileId === leaf.id) activeTileId = res.nextActiveId;
      }
    }
    if (drop) continue;
    const leaves = listLeaves(tree);
    if (isLeaf(tree) && !tree.tab) continue;
    if (!findLeaf(tree, activeTileId)) activeTileId = leaves[0]?.id || "";
    for (const l of leaves) {
      if (l.tab) covered.add(l.tab);
    }
    next.push(tree === ws.tree && activeTileId === ws.activeTileId ? ws : { ...ws, tree, activeTileId });
  }

  for (const tabId of orderedTabIds || []) {
    if (tabId && !covered.has(tabId)) {
      next.push(makeWorkspace(tabId));
      covered.add(tabId);
    }
  }

  // Streaming state snapshots typically leave the entire workspace tree intact.
  return next.length === workspaces?.length && next.every((ws, i) => ws === workspaces[i]) ? workspaces : next;
}

export function focusWorkspaceTab(workspaces, activeWorkspaceId, tabId, explicitTileId = "") {
  const list = workspaces || [];
  if (!tabId && !explicitTileId) {
    return { workspaces: list, activeWorkspaceId: "" };
  }
  if (explicitTileId) {
    const activeWs = list.find(w => w.id === activeWorkspaceId);
    if (activeWs && findLeaf(activeWs.tree, explicitTileId)) {
      const cleaned = tabId ? removeTabFromWorkspaces(list, tabId, activeWs.id) : list;
      const updated = cleaned.map(w => {
        if (w.id !== activeWs.id) return w;
        let nextTree = w.tree;
        if (tabId) {
          for (const leaf of listLeaves(nextTree)) {
            if (leaf.id !== explicitTileId && leaf.tab === tabId) {
              nextTree = setTileTab(nextTree, leaf.id, "");
            }
          }
        }
        nextTree = setTileTab(nextTree, explicitTileId, tabId || "");
        return { ...w, tree: nextTree, activeTileId: explicitTileId };
      });
      return { workspaces: updated, activeWorkspaceId: activeWs.id };
    }
  }
  if (tabId) {
    const found = findWorkspaceByTab(list, tabId);
    if (found) {
      if (found.workspace.activeTileId === found.leaf.id) {
        return { workspaces: list, activeWorkspaceId: found.workspace.id };
      }
      const updated = list.map(w =>
        w.id === found.workspace.id ? { ...w, activeTileId: found.leaf.id } : w,
      );
      return { workspaces: updated, activeWorkspaceId: found.workspace.id };
    }
    const ws = makeWorkspace(tabId);
    return { workspaces: [...list, ws], activeWorkspaceId: ws.id };
  }
  return { workspaces: list, activeWorkspaceId: "" };
}

// The state frame creates a standalone workspace before start/open replies.
// Only move that provisional tab. The user may have changed either pane since submitting.
export function placeSplitSession(workspaces, activeWorkspaceId, tileId, tabId) {
  const source = findWorkspaceByTab(workspaces, tabId)?.workspace;
  if (!source || !isLeaf(source.tree) || source.id === activeWorkspaceId) return workspaces;
  const target = workspaces.find(w => findLeaf(w.tree, tileId)?.tab === "");
  if (!target) return workspaces;
  return workspaces.filter(w => w !== source).map(w =>
    w === target ? { ...w, tree: setTileTab(w.tree, tileId, tabId) } : w,
  );
}

export function splitWorkspace(workspaces, activeWorkspaceId, side = "right", newTab = "", tileId = "") {
  let list = workspaces || [];
  let ws = list.find(w => w.id === activeWorkspaceId);
  if (!ws) {
    ws = makeWorkspace("");
    list = [...list, ws];
  }
  const targetId = tileId && findLeaf(ws.tree, tileId) ? tileId : ws.activeTileId;
  if (newTab) {
    const existingLeaf = findLeafByTab(ws.tree, newTab);
    if (existingLeaf) {
      const updated = list.map(w => (w.id === ws.id ? { ...w, activeTileId: existingLeaf.id } : w));
      return { workspaces: updated, activeWorkspaceId: ws.id, createdId: "" };
    }
    list = removeTabFromWorkspaces(list, newTab, ws.id);
  }
  const res = splitTile(ws.tree, targetId, side, newTab);
  if (!res.createdId) {
    return { workspaces: list, activeWorkspaceId: ws.id, createdId: "" };
  }
  const updated = list.map(w =>
    w.id === ws.id ? { ...w, tree: res.tree, activeTileId: res.createdId } : w,
  );
  return { workspaces: updated, activeWorkspaceId: ws.id, createdId: res.createdId };
}

export function closeWorkspaceLeaf(workspaces, activeWorkspaceId, workspaceId, leafId) {
  const list = workspaces || [];
  const idx = list.findIndex(w => w.id === workspaceId);
  if (idx < 0) return { workspaces: list, activeWorkspaceId, closedTab: "", removedWorkspace: false };
  const ws = list[idx];
  const leaf = findLeaf(ws.tree, leafId);
  if (!leaf) return { workspaces: list, activeWorkspaceId, closedTab: "", removedWorkspace: false };
  const closedTab = leaf.tab || "";

  if (isLeaf(ws.tree)) {
    const nextList = list.filter(w => w.id !== workspaceId);
    let nextActive = activeWorkspaceId;
    if (activeWorkspaceId === workspaceId) {
      const fallback = nextList[idx] || nextList[idx - 1] || null;
      nextActive = fallback ? fallback.id : "";
    }
    return { workspaces: nextList, activeWorkspaceId: nextActive, closedTab, removedWorkspace: true };
  }

  const res = closeTile(ws.tree, leafId);
  const nextActiveTile = ws.activeTileId === leafId ? res.nextActiveId : ws.activeTileId;
  const nextList = list.map(w =>
    w.id === workspaceId ? { ...w, tree: res.tree, activeTileId: nextActiveTile } : w,
  );
  return { workspaces: nextList, activeWorkspaceId, closedTab, removedWorkspace: false };
}

export function detachWorkspaceLeaf(workspaces, activeWorkspaceId, workspaceId, leafId) {
  const list = workspaces || [];
  const idx = list.findIndex(w => w.id === workspaceId);
  if (idx < 0) return { workspaces: list, activeWorkspaceId };
  const ws = list[idx];
  if (isLeaf(ws.tree)) return { workspaces: list, activeWorkspaceId };
  const leaf = findLeaf(ws.tree, leafId);
  if (!leaf) return { workspaces: list, activeWorkspaceId };

  const res = closeTile(ws.tree, leafId);
  const nextActiveTile = ws.activeTileId === leafId ? res.nextActiveId : ws.activeTileId;
  const remaining = { ...ws, tree: res.tree, activeTileId: nextActiveTile };
  const detached = makeWorkspace(leaf.tab || "");
  const nextList = [...list.slice(0, idx), remaining, detached, ...list.slice(idx + 1)];
  return { workspaces: nextList, activeWorkspaceId: detached.id };
}

export function unsplitWorkspace(workspaces, activeWorkspaceId, workspaceId) {
  const list = workspaces || [];
  const idx = list.findIndex(w => w.id === workspaceId);
  if (idx < 0) return { workspaces: list, activeWorkspaceId };
  const ws = list[idx];
  const leaves = listLeaves(ws.tree);
  if (leaves.length <= 1) return { workspaces: list, activeWorkspaceId };

  let focusOffset = 0;
  const created = leaves.map((leaf, i) => {
    if (leaf.id === ws.activeTileId) focusOffset = i;
    return makeWorkspace(leaf.tab || "");
  });
  const nextList = [...list.slice(0, idx), ...created, ...list.slice(idx + 1)];
  const nextActive = activeWorkspaceId === workspaceId ? created[focusOffset].id : activeWorkspaceId;
  return { workspaces: nextList, activeWorkspaceId: nextActive };
}

export function serializeWorkspaces(workspaces, activeWorkspaceId) {
  return {
    v: 2,
    activeWorkspaceId: activeWorkspaceId || "",
    workspaces: (workspaces || []).map(w => ({
      id: w.id,
      tree: serializeTree(w.tree),
    })),
  };
}

export function deserializeWorkspaces(raw) {
  if (!raw || typeof raw !== "object") return null;
  if (raw.v === 2 && Array.isArray(raw.workspaces)) {
    const workspaces = [];
    for (const item of raw.workspaces) {
      const tree = deserializeTree(item?.tree);
      if (!tree) continue;
      const leaves = listLeaves(tree);
      if (!leaves.length) continue;
      workspaces.push({
        id: typeof item.id === "string" && item.id ? item.id : nextId("ws-"),
        tree,
        activeTileId: leaves[0].id,
      });
    }
    return {
      workspaces,
      activeWorkspaceId: typeof raw.activeWorkspaceId === "string" ? raw.activeWorkspaceId : "",
    };
  }
  // Legacy single-tree migration
  const tree = deserializeTree(raw);
  if (!tree) return null;
  const leaves = listLeaves(tree);
  if (!leaves.some(l => l.tab)) return null;
  const ws = { id: nextId("ws-"), tree, activeTileId: leaves[0].id };
  return { workspaces: [ws], activeWorkspaceId: ws.id };
}

export const CAROUSEL_MIN_VIEWPORT_WIDTH = 1160;

export function computeShownTabs({
  overview = false,
  mitosisMap = false,
  currentTree = null,
  carouselEnabled = false,
  activeWorkspaceId = "",
  workspaces = [],
  viewportWidth = CAROUSEL_MIN_VIEWPORT_WIDTH,
}) {
  // Overview and Map use tab metadata and the previews already in memory.
  if (overview || mitosisMap) return { tabs: [] };
  const tabs = visibleTabIds(currentTree);
  if (!carouselEnabled || viewportWidth < CAROUSEL_MIN_VIEWPORT_WIDTH) return { tabs };
  const idx = workspaces.findIndex(w => w.id === activeWorkspaceId);
  if (activeWorkspaceId && idx < 0) return { tabs };
  const preview = [];
  for (const i of [idx - 1, idx + 1]) {
    if (!workspaces[i]) continue;
    for (const id of visibleTabIds(workspaces[i].tree)) {
      if (!tabs.includes(id) && !preview.includes(id)) preview.push(id);
    }
  }
  return preview.length ? { tabs, preview } : { tabs };
}

export function createShowSync(send) {
  let lastShownKey = null;
  return {
    sync(opts) {
      const shown = computeShownTabs(opts);
      const key = JSON.stringify(shown);
      if (key === lastShownKey) return false;
      lastShownKey = key;
      send({ do: "show", ...shown });
      return true;
    },
    reset() {
      lastShownKey = null;
    },
  };
}
