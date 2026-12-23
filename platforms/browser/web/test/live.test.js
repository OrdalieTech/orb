import test from "node:test";
import assert from "node:assert/strict";
import { isWorking, liveRowKey, liveState, logRows, queuedRows } from "../src/lib/live.js";
import { arrivals, firstLine, lastYouIndex, newMessageStart } from "../src/lib/log.js";

const tool = (id, verb, target, started) => ({ id: `tool:${id}`, kind: "tool", verb, target, state: "running", started });
const step = (k, more = {}) => ({ k, verb: "read", did: "read", target: `${k}.go`, ms: 10, ...more });

test("the live list ends on the newest step in the present, the other processes beside it", () => {
  const tab = { busy: true, since: 500, processes: [
    { id: "act:jobs:1", kind: "job", verb: "job", target: "make", detail: "linking", state: "running", started: 100 },
    { id: "act:jobs:2", kind: "job", verb: "job", target: "upload", state: "queued" },
    tool("t1", "running", "go test ./...", 1000), tool("t2", "editing", "sidebar.go", 3000),
  ] };
  const actions = [step("t0"), step("t1", { live: true, ms: undefined }), step("t2", { live: true, ms: undefined })];
  const s = liveState(tab, [], actions);
  assert.deepEqual([s.now.k, s.now.target, s.now.stamp, s.now.started, s.since], ["t2", "editing sidebar.go", "working", 3000, 500]);
  assert.deepEqual(s.steps.map(a => a.k), ["t0"], "a step under way is never listed as done too");
  assert.deepEqual(s.beside.map(p => [p.k, p.stamp, p.result]), [["act:jobs:1", "working", "linking"], ["t1", "working", ""], ["act:jobs:2", "idle", ""]]);
  assert.equal(s.beside[0].given, "make\nlinking", "a job opens what it was given and returned");
  assert.equal(s.beside[1].given, "", "a tool call's detail is fetched");
});

test("with no tool the live line thinks, or writes once the answer's words come", () => {
  const md = [{ k: "m", kind: "md" }];
  assert.equal(liveState({ busy: true }, []).now.target, "thinking");
  assert.equal(liveState({ busy: true, streaming: true }, [{ k: "y", kind: "you" }]).now.target, "thinking");
  assert.equal(liveState({ busy: true, streaming: true }, md).now.target, "writing");
  assert.equal(liveState({ busy: true, processes: [{ ...tool("t", "running", "make", 1), state: "completed" }] }).now.target, "thinking");
  const thought = { k: "s:t", verb: "thought", did: "thought", live: true };
  const s = liveState({ busy: true }, [], [step("a"), thought]);
  assert.deepEqual([s.now.k, s.steps.map(a => a.k)], ["s:t", ["a"]]);
});

test("a turn left open on background work waits on its newest job", () => {
  const tab = { waiting: true, processes: [
    { id: "j1", kind: "job", verb: "job", target: "make release-artifacts", state: "running", started: 5000 },
    { id: "s1", kind: "subagent", verb: "scout", target: "Map the gateway", state: "running", started: 9000 },
    { id: "s2", kind: "subagent", verb: "scout", target: "Old", state: "failed", started: 10000 },
  ] };
  const s = liveState(tab);
  assert.equal(isWorking(tab), true);
  assert.deepEqual([s.now.stamp, s.now.target, s.since], ["idle", "waiting on Map the gateway", 9000]);
  assert.deepEqual(s.beside.map(p => p.stamp), ["working", "working"], "what an earlier run started is gone");
  assert.deepEqual(liveState({ ...tab, since: 10000 }).beside.map(p => p.stamp), ["failed", "working", "working"], "what this run started and ended comes first");
  assert.equal(liveState({ waiting: true }).now.target, "waiting");
});

test("the last group is the live one until prose follows, the run ends or it only waits", () => {
  const run = { k: "r", kind: "run", live: true, say: [{ t: "Read a.go" }] };
  const tab = { busy: true };
  assert.equal(liveRowKey([run], tab), "r");
  assert.equal(liveRowKey([{ ...run, live: false }], tab, "r"), "r", "between two steps");
  assert.equal(liveRowKey([{ ...run, live: false }], tab, ""), "", "the last turn's group never reopens");
  assert.equal(liveRowKey([run, { k: "m", kind: "md" }], tab, "r"), "");
  assert.equal(liveRowKey([run], { busy: false }, "r"), "");
  assert.equal(liveRowKey([run], { busy: true, waiting: true }, "r"), "");
});

test("the log leaves out a run with nothing to say and a subagent the live list shows", () => {
  const rows = [{ k: "r0", kind: "run" }, { k: "p", kind: "peer", exchange: { scope: "subagent", live: true } }, { k: "r1", kind: "run", live: true }];
  assert.deepEqual(logRows(rows, { busy: true, processes: [{ kind: "subagent", state: "running" }] }).map(r => r.k), ["r1"]);
  assert.deepEqual(logRows(rows, { busy: true }).map(r => r.k), ["p", "r1"], "not listed: its row stays");
  assert.deepEqual(logRows(rows, {}).map(r => r.k), ["p"]);
});

test("every queued message shows, and keeps its key as the ones before it land", () => {
  const before = queuedRows([{ text: "a" }, { text: "b" }, { text: "b", steer: true }, { text: "b" }, { text: "  " }]);
  assert.deepEqual(before.map(q => [q.text, q.steer]), [["a", false], ["b", false], ["b", true], ["b", false]]);
  assert.equal(new Set(before.map(q => q.k)).size, 4);
  const after = queuedRows([{ text: "b" }, { text: "b", steer: true }, { text: "b" }]);
  assert.deepEqual(after.map(q => q.k), before.slice(1).map(q => q.k));
  assert.equal(firstLine("\n  first line\nsecond"), "first line");
});

test("the band recalls the latest message; the jump key points at the start of the new answer", () => {
  const rows = [
    { k: "y1", kind: "you", text: "first" },
    { k: "m1.0", kind: "md" },
    { k: "y2", kind: "you", text: "second" },
    { k: "r1", kind: "run" },
    { k: "m2.0", kind: "md" },
    { k: "r2", kind: "run" },
    { k: "m3.0", kind: "md" },
    { k: "m3.1", kind: "md" },
  ];
  assert.equal(lastYouIndex(rows), 2);
  assert.equal(newMessageStart(rows), 6, "the last answer's first bubble");
  assert.equal(newMessageStart(rows.slice(0, 6)), 4, "a turn that ended on a step: its last words");
  assert.equal(newMessageStart(rows.slice(0, 4)), -1, "nothing said since the message");
  assert.equal(lastYouIndex([]), -1);
  const more = [...rows, { k: "y3", kind: "you", text: "from the phone" }, { k: "x", kind: "md" }, { k: "p", kind: "peer", exchange: { dir: "in" } }];
  assert.deepEqual(arrivals(more, "m3.1"), [8, 10]);
  assert.deepEqual(arrivals(more, "gone"), []);
  assert.deepEqual(arrivals(more, "m3.1", t => t === "from the phone"), [10], "what this app sent is not an arrival");
  assert.deepEqual(arrivals([...more, { k: "v", kind: "you", via: "mitosis", text: "from the phone" }], "m3.1", () => true), [10, 11], "a peer's message always is");
});
