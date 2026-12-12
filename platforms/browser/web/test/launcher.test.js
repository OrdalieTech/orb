import test from "node:test";
import assert from "node:assert/strict";
import { fileRow, fileScope, fileSearch, launcherShortcut, loadResults, rootItems, shared } from "../src/lib/launcher.js";

const peer = { id: "p", name: "Laptop", connected: true, launch: true };
const tab = { id: "t", peer: peer.id, title: "Budget", cwd: "/home/me/work" };
const orb = {
  state: { tabs: [tab] },
  home: { machines: [peer], entries: [{ key: "t", open: true }, { key: "u", title: "Other" }] },
  activeTabId: () => tab.id,
  getTab: () => tab,
  getMachine: () => peer,
  isPeerHidden: () => false,
};

test("launcher chords leave Ctrl+P to an open list and Alt+Shift+T to reopen", () => {
  for (const modifier of ["metaKey", "ctrlKey"]) {
    assert.equal(launcherShortcut({ key: "k", [modifier]: true }, "new"), "go");
    assert.equal(launcherShortcut({ key: "t", [modifier]: true }, "go"), "new");
  }
  assert.equal(launcherShortcut({ key: "†", code: "KeyT", altKey: true }), "new");
  assert.equal(launcherShortcut({ key: "t", altKey: true, shiftKey: true }), "");
  assert.equal(launcherShortcut({ key: "p", ctrlKey: true }), "go");
  assert.equal(launcherShortcut({ key: "p", ctrlKey: true }, "go"), "");
  assert.equal(launcherShortcut({ key: "k", metaKey: true, isComposing: true }), "");
});

test("local results prioritize the mode, retain actions and route splits to the right tab", () => {
  const calls = [];
  const app = { ...orb, splitActiveTile: (...args) => calls.push(args) };
  const go = rootItems(app, "go", "", shared);
  const start = rootItems(app, "new", "", shared);
  assert.deepEqual(go.slice(0, 2).map(row => row.label), ["Budget", "Other"]);
  assert.equal(start[0].label, "New chat on Laptop");
  for (const rows of [go, start]) {
    assert.ok(rows.some(row => row.archived));
    assert.ok(rows.some(row => row.browse === shared));
    assert.ok(rows.some(row => row.label === "Split right"));
    assert.ok(!rows.some(row => row.path));
    rows.find(row => row.icon === "terminal" && row.id).run();
    assert.equal(app.terminalTab, "t");
  }
  go[0].run("bottom");
  assert.deepEqual(calls, [["bottom", "t"]]);
});

test("Go to offers waiting and unread conversations before the current one and keeps their machine cues", () => {
  const tabs = [tab, { id: "idle", peer: "a" }, { id: "news", peer: "b", unread: 2 }, { id: "question", peer: "c", ask: {}, busy: true }];
  const rows = rootItems({ ...orb, state: { tabs } }, "go", "", shared);
  assert.deepEqual(rows.slice(0, 4).map(r => r.peer), ["c", "b", "a", peer.id]);
  assert.ok(rows[0].asks && rows[0].live);
  assert.equal(rows[1].detail, "2 unread");
  assert.equal(rootItems(orb, "new", "", shared)[0].peer, peer.id);
});

test("only explicit file queries select a single working directory or shared pack", () => {
  const scope = fileScope(orb);
  for (const text of ["", "budget", "model switch", "Pair / Spread", "https://example.org"]) {
    assert.equal(fileSearch(text, scope), null);
  }
  for (const text of ["@src/app", "./src/app", "src/app", "~/work/src/app", "/home/me/work/src/app"]) {
    assert.deepEqual(fileSearch(text, scope), { machine: "p", name: "Laptop", root: tab.cwd, query: "src/app" });
  }
  assert.deepEqual(fileSearch("@shared:notes", scope), { ...shared, query: "notes" });
  assert.equal(fileScope({ ...orb, getTab: () => ({ ...tab, cwd: "" }) }), shared);
  assert.equal(fileScope({ ...orb, isPeerHidden: () => true }), shared);
  const dir = fileRow(scope, { dir: true, name: "lib", rel: "src/lib", path: "/work/src/lib" });
  assert.equal(dir.browse.root, "/work/src/lib");
  assert.equal(dir.complete, "src/lib");
});

test("changing query or mode cancels pending work and ignores late replies", async () => {
  const seen = [];
  const cancel = loadResults(() => seen.push("started"), value => seen.push(value), 1);
  cancel();
  const started = Promise.withResolvers();
  const pending = Promise.withResolvers();
  const leave = loadResults(() => { started.resolve(); return pending.promise; }, value => seen.push(value));
  await started.promise;
  leave();
  pending.resolve("old");
  await new Promise(resolve => loadResults(() => "latest", value => { seen.push(value); resolve(); }));
  assert.deepEqual(seen, ["latest"]);
});
