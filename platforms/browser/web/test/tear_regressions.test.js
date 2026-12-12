import test from "node:test";
import assert from "node:assert/strict";
import {
  makeLeaf,
  listLeaves,
  setSplitRatio,
  equalizeTree,
  deserializeTree,
  focusWorkspaceTab,
  splitWorkspace,
  computeShownTabs,
} from "../src/lib/tiles.js";
import {
  extractInvitationFromURL,
  handleListKeydown,
  isExternalFileTransfer,
  extractTransferFiles,
} from "../src/lib/utils.js";

test("splitWorkspace and focusWorkspaceTab never duplicate a tab inside the active workspace", () => {
  let st = focusWorkspaceTab([], "", "tab-1");
  const wsId = st.activeWorkspaceId;

  // Splitting with the tab already open in this workspace focuses it instead of duplicating.
  const splitSame = splitWorkspace(st.workspaces, wsId, "right", "tab-1", "");
  assert.equal(splitSame.createdId, "");
  assert.deepEqual(listLeaves(splitSame.workspaces[0].tree).map(l => l.tab), ["tab-1"]);

  // Split with a second tab, then explicitly assign tab-1 to the second leaf: must clear duplicate.
  const split2 = splitWorkspace(st.workspaces, wsId, "right", "tab-2", "");
  const secondLeafId = split2.createdId;
  const focused = focusWorkspaceTab(split2.workspaces, wsId, "tab-1", secondLeafId);
  const tabsInWs = listLeaves(focused.workspaces[0].tree).map(l => l.tab).filter(Boolean);
  assert.deepEqual(tabsInWs, ["tab-1"]);
});

test("equalizeTree clamps 6-way split ratios within [0.18, 0.82]", () => {
  let st = focusWorkspaceTab([], "", "t0");
  const wsId = st.activeWorkspaceId;
  for (let i = 1; i <= 5; i++) {
    st = splitWorkspace(st.workspaces, wsId, i === 5 ? "left" : "right", `t${i}`, "");
  }
  const tree = equalizeTree(st.workspaces[0].tree);
  function check(node) {
    if (!node || !node.dir) return;
    assert.ok(Number.isFinite(node.ratio) && node.ratio >= 0.18 && node.ratio <= 0.82, `ratio out of bounds: ${node.ratio}`);
    check(node.a);
    check(node.b);
  }
  check(tree);
});

test("setSplitRatio and deserializeTree reject NaN and non-finite ratios", () => {
  const tree = deserializeTree({ dir: "h", ratio: NaN, a: { tab: "a" }, b: { tab: "b" } });
  assert.equal(tree.ratio, 0.5);
  const updated = setSplitRatio(tree, tree.id, NaN);
  assert.equal(updated.ratio, 0.5);
  const updatedInf = setSplitRatio(tree, tree.id, Infinity);
  assert.equal(updatedInf.ratio, 0.5);
});

test("computeShownTabs does not leak workspaces[0] when activeWorkspaceId is not found", () => {
  const wsA = { id: "ws-a", tree: makeLeaf("a"), activeTileId: "a" };
  const wsB = { id: "ws-b", tree: makeLeaf("b"), activeTileId: "b" };
  const shown = computeShownTabs({
    currentTree: makeLeaf(""),
    carouselEnabled: true,
    activeWorkspaceId: "ws-missing",
    isSplit: false,
    workspaces: [wsA, wsB],
    viewportWidth: 1400,
  });
  assert.deepEqual(shown, { tabs: [] });
});

test("extractInvitationFromURL does not double-decode percent-encoded tokens", () => {
  const token = "orb-mitosis:v1:abc%0adef%20ghi";
  assert.equal(extractInvitationFromURL({ hash: `#join=${encodeURIComponent(token)}` }), token);
  assert.equal(extractInvitationFromURL({ search: `?join=${encodeURIComponent(token)}` }), token);
});

test("handleListKeydown clamps out-of-bounds index on Enter when filtered list shrinks", () => {
  let picked = -1;
  const res = handleListKeydown(
    { key: "Enter", preventDefault() {} },
    { count: 1, index: 4, onSelect: idx => { picked = idx; } },
  );
  assert.equal(res.handled, true);
  assert.equal(picked, 0);
  assert.equal(res.index, 0);
});

test("isExternalFileTransfer and extractTransferFiles ignore null entries in dt.items", () => {
  const dt = { types: [], files: [], items: [null, undefined] };
  assert.equal(isExternalFileTransfer({ dataTransfer: dt }), false);
  assert.deepEqual(extractTransferFiles(dt), []);
});
