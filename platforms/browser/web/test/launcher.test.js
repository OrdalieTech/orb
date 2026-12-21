import test from "node:test";
import assert from "node:assert/strict";
import { fileRow, fileScope, fileSearch, launcherShortcut, loadResults, rootItems, searchConversations, searchItems, shared } from "../src/lib/launcher.js";

const peer = { id: "p", name: "Laptop", connected: true, launch: true };
const tab = { id: "t", peer: peer.id, title: "Budget", cwd: "/home/me/work" };
const orb = {
  state: { tabs: [tab] },
  home: { machines: [peer], entries: [{ key: "t", tab: "t" }, { key: "u", title: "Other" }] },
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

test("the search panel lists a new conversation and Home under date labels, then ranks matches", () => {
  const now = new Date(2026, 11, 20, 15, 0).getTime();
  const entries = [
    { key: "w", title: "Payments latency spike", where: "prod-eu-1", folder: "payments", state: "working", since: now - 60_000, modified: now - 5 * 86_400_000 },
    { key: "a", title: "Rate limiter refactor", where: "MacBook Pro", folder: "acme-api", detail: "p99 under 0.5 ms", modified: now - 3_600_000 },
    { key: "b", title: "Audit SQL migrations", where: "lab-3", folder: "ordalie-back", modified: now - 86_400_000 },
    { key: "c", title: "Refresh token rotation", where: "MacBook Pro", folder: "web-studio", modified: new Date(2026, 9, 2).getTime() },
  ];
  const opened = [];
  const app = { ...orb, activityEntries: () => entries, recentFiles: [{ machine: "mitosis", path: "notes/rate.md", name: "rate.md" }], focus: id => opened.push(id), bumpFocus() {} };
  const empty = searchItems(app, "", shared, { now, newKbd: "⌥N" });
  assert.deepEqual(empty.map(r => r.group || r.entry?.key || r.label), ["New conversation", "Today", "w", "a", "Yesterday", "b", "October", "c"]);
  assert.equal(empty[0].kbd, "⌥N");
  empty[0].run();
  assert.deepEqual(opened, [""]);

  // Title start, then a word start, then inside the title, then folder, device or preview.
  assert.deepEqual(searchConversations(entries, "r").map(e => e.key), ["a", "c", "b", "w"], "w matches on its device alone");
  assert.deepEqual(searchConversations(entries, "re").map(e => e.key), ["c", "a"], "a title start beats a word start");
  assert.deepEqual(searchConversations(entries, "macbook").map(e => e.key), ["a", "c"]);
  assert.deepEqual(searchConversations(entries, "0.5").map(e => e.key), ["a"]);
  assert.deepEqual(searchConversations(entries, "").map(e => e.key), ["w", "a", "b", "c"]);

  const typed = searchItems(app, "rate", shared, { now, found: [{ name: "rate_test.go", path: "/srv/rate_test.go" }] });
  const groups = typed.filter(r => r.group).map(r => r.group);
  assert.deepEqual(typed.filter(r => r.entry).map(r => r.entry.key), ["a"]);
  assert.deepEqual(groups, ["Files"], "no command says rate; files follow under their label");
  assert.deepEqual(typed.slice(typed.findIndex(r => r.group === "Files") + 1).map(r => r.label), ["notes/rate.md", "rate_test.go"]);
  // The view's matches over every conversation: what Home holds stays above, the rest under Older.
  const older = [entries[1], { key: "old", title: "Rate card import", where: "lab-3", modified: now - 90 * 86_400_000 }];
  const withOlder = searchItems(app, "rate", shared, { now, older });
  assert.deepEqual(withOlder.map(r => r.group || r.entry?.key || r.label).slice(0, 3), ["a", "Older", "old"]);
  assert.deepEqual(searchItems(app, "rate", shared, { now, older: [entries[1]] }).filter(r => r.group === "Older"), [], "no label when Home holds them all");
  const split = searchItems(app, "split", shared, { now });
  assert.equal(split[0].group, "Commands");
  assert.ok(split.some(r => r.label === "Split right"));
});
