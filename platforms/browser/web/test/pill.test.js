import test from "node:test";
import assert from "node:assert/strict";
import { capRows, LINGER_MS, listRows, listWanted, pillSlot, pillState, queuedRows, rowStamp } from "../src/lib/pill.js";
import { answerStart, arrivals, chipLabel, lastYouIndex, newMessageStart } from "../src/lib/log.js";

const tool = (id, verb, target, started) => ({ id, kind: "tool", verb, target, state: "running", started });

test("the pill names the newest step in the present and adds +N, never counting verbs", () => {
  const procs = [tool("t1", "running", "go test ./...", 1000), tool("t2", "editing", "sidebar.go", 3000), tool("t3", "running", "go vet ./...", 2000)];
  const s = pillState({ busy: true }, procs);
  assert.equal(s.text, "editing sidebar.go");
  assert.equal(s.more, 2);
  assert.equal(s.current, "t2");
  assert.ok(!/\d+ \w+s\b/.test(s.text), "no `2 rans`");
  assert.equal(pillState({ busy: true }, []).text, "thinking");
  assert.equal(pillState({ busy: true, streaming: true }, []).text, "writing");
  assert.equal(pillState({ busy: true }, [], "go test ./x").text, "go test ./x", "an older view's step from the log");
  // A finished tool is not the step.
  assert.equal(pillState({ busy: true }, [{ ...tool("t1", "running", "make", 1), state: "completed" }]).text, "thinking");
});

test("a turn left open on background work waits on its newest job", () => {
  const procs = [
    { id: "j1", kind: "job", verb: "job", target: "make release-artifacts", state: "running", started: 5000 },
    { id: "j2", kind: "job", verb: "job", target: "upload to the CDN", state: "queued" },
    { id: "s1", kind: "subagent", verb: "scout", target: "Map the gateway", state: "running", started: 9000 },
  ];
  const s = pillState({ busy: true, waiting: true }, procs);
  assert.equal(s.waiting, true);
  assert.equal(s.text, "waiting on Map the gateway");
  assert.equal(s.more, 2);
  assert.equal(s.started, 9000);
  assert.equal(pillState({ busy: true, waiting: true }, []).text, "waiting");
});

test("the process list shows by itself for subagents, jobs and peers, not for parallel tools alone", () => {
  assert.equal(listWanted([tool("a", "reading", "x", 1), tool("b", "reading", "y", 2)]), false);
  assert.equal(listWanted([{ id: "j", kind: "job", state: "running" }]), true);
  assert.equal(listWanted([{ id: "j", kind: "job", state: "completed" }]), false);
  assert.equal(listWanted([{ id: "p", kind: "peer", state: "running" }]), true);
});

test("a finished process stays 1.5 s with 完了, then goes; the pill's own step is not listed", () => {
  const job = { id: "j", kind: "job", target: "make", state: "running", started: 100 };
  const t = tool("t", "running", "go test", 200);
  let rows = listRows([], [job, t], 1000, "t");
  assert.deepEqual(rows.map(r => r.id), ["j"]);
  // The view drops the job: it lingers, completed.
  rows = listRows(rows, [t], 2000, "t");
  assert.deepEqual(rows.map(r => [r.id, r.state, r.doneAt]), [["j", "completed", 2000]]);
  assert.equal(rowStamp(rows[0].state), "done");
  rows = listRows(rows, [t], 2000 + LINGER_MS - 1, "t");
  assert.equal(rows.length, 1);
  rows = listRows(rows, [t], 2000 + LINGER_MS, "t");
  assert.equal(rows.length, 0);
  // A failed one the view still lists keeps 失敗 for its linger too.
  const failed = listRows([], [{ ...job, state: "failed" }], 5000);
  assert.equal(rowStamp(failed[0].state), "failed");
  assert.equal(listRows(failed, [{ ...job, state: "failed" }], 5000 + LINGER_MS).length, 0);
  assert.equal(rowStamp("queued"), "idle");
  assert.equal(rowStamp("running"), "working");
});

test("at most 4 rows, newest last, then +N more; queued messages cap at 3", () => {
  const many = Array.from({ length: 6 }, (_, i) => ({ id: `j${i}`, started: i }));
  const c = capRows(many);
  assert.deepEqual([c.rows.map(r => r.id), c.more], [["j2", "j3", "j4", "j5"], 2]);
  assert.equal(capRows(many, true).rows.length, 6);
  const q = queuedRows([{ text: "\n  first line\nsecond" }, { text: "steer now", steer: true }, { text: "c" }, { text: "d" }, { text: "  " }]);
  assert.equal(q.rows.length, 3);
  assert.equal(q.rows[1].steer, true);
  assert.equal(q.more, 1);
  assert.equal(queuedRows([{ text: "line one\nline two" }]).rows[0].text, "line one");
  // Keys stay put as the first lands, and twice the same text still gets two keys.
  const before = queuedRows([{ text: "a" }, { text: "b" }, { text: "b" }]).rows.map(r => r.key);
  const after = queuedRows([{ text: "b" }, { text: "b" }]).rows.map(r => r.key);
  assert.deepEqual(after, before.slice(1));
  assert.equal(new Set(before).size, 3);
});

test("the band recalls the latest message; the chip points at the start of the new answer", () => {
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
  assert.equal(chipLabel(1), "New message");
  assert.equal(chipLabel(2), "2 new messages");
});

test("an answer can be copied whole from under its last block, once it stops streaming", () => {
  const rows = [{ kind: "you" }, { kind: "md" }, { kind: "md" }, { kind: "run" }, { kind: "md" }];
  assert.equal(answerStart(rows, 2), 1);
  assert.equal(answerStart(rows, 1), -1, "not the last block");
  assert.equal(answerStart(rows, 3), -1, "a step is not an answer");
  assert.equal(answerStart(rows, 4), 4);
  assert.equal(answerStart(rows, 4, true), -1, "still streaming");
  assert.equal(answerStart(rows, 2, true), 1, "an earlier answer is done");
});

test("the pill's step has a fixed slot, whatever the step says", () => {
  assert.equal(pillSlot(true), 260);
  assert.equal(pillSlot(false), 150);
  // The slot depends on the pane alone: steps of any length share it (cut with an ellipsis).
  const steps = ["thinking", "running go test -race -count=1 ./internal/gateway/... -run TestAllowUnderContention", pillState({ busy: true, waiting: true }, [{ id: "j", kind: "job", target: "make release-artifacts", state: "running", started: 1 }]).text];
  assert.deepEqual(steps.map(() => pillSlot(true)), [260, 260, 260]);
});
