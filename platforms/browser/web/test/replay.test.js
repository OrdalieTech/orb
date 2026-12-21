import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createReplayPeer, parseRecording, replayFrames } from "../src/lib/replay.js";
import { patchRows } from "../src/lib/log.js";
import { liveState, logRows, queuedRows } from "../src/lib/live.js";
import { STAMPS } from "../src/lib/instrument.js";

// Recordings of a real view (platforms/desktop/live_test.go, ORB_LIVE_LINES): long-run runs tools
// in parallel and a background job that outlives the answer; queue-steer queues a message and
// steers mid-run. The fixtures drop only the slash-command and shortcut lists from state frames.
function play(name) {
  const lines = parseRecording(readFileSync(new URL(`./fixtures/replay/${name}.jsonl`, import.meta.url), "utf8"));
  const timers = [];
  const model = { tabs: [], rows: {} };
  const moments = [];
  const now = Date.now();
  const peer = createReplayPeer({
    lines,
    speed: Infinity,
    clock: { setTimeout: fn => timers.push(fn), clearTimeout() {} },
    emit: frame => {
      if (frame.t === "state") model.tabs = frame.tabs || [];
      if (frame.t === "rows") model.rows[frame.tab] = patchRows(model.rows[frame.tab], [{ at: frame.at, rows: frame.rows }]);
      const tab = model.tabs.find(t => t.id === peer.facts.tab) || null;
      moments.push({ t: frame.t, tab, rows: model.rows[peer.facts.tab] || [] });
    },
  });
  peer.start(now);
  for (const fn of timers) fn();
  return { peer, moments, now };
}

const you = rows => rows.filter(r => r.kind === "you").map(r => r.text);

test("long-run: the live line says what runs in the present, waiting shows 待機, the job's end is a plain note", () => {
  const { peer, moments, now } = play("long-run");
  assert.equal(peer.played, peer.frames.length);
  assert.ok(peer.facts.tab, "the conversation the recording opened");
  let tools = 0, waits = 0;
  for (const m of moments.filter(m => m.t === "state" && m.tab)) {
    const ps = liveState(m.tab, m.rows).now;
    assert.ok(!/\b\d+ \w+s\b/.test(ps.target), `never a count of verbs: ${ps.target}`);
    if (m.tab.waiting) {
      waits++;
      assert.equal(ps.stamp, "idle");
      assert.match(ps.target, /^waiting on \S/);
      assert.equal(STAMPS.idle.kanji, "待機");
    } else if (m.tab.busy) {
      assert.match(ps.target, /^(writing|thinking|\w+ing \S)/, `present tense: ${ps.target}`);
      if (/^running /.test(ps.target)) tools++;
    }
    // Stamps moved onto the replay's clock: a run under way began a little before now, never after.
    if (m.tab.since) assert.ok(now - m.tab.since >= 0 && now - m.tab.since < 15_000, `since ${now - m.tab.since} ms ago`);
  }
  assert.ok(tools > 0, "a tool named while it runs");
  assert.ok(waits > 0, "the turn waits on its job after the answer");
  const rows = moments.at(-1).rows;
  const end = rows.find(r => r.kind === "note" && /done after/.test(r.text || ""));
  assert.ok(end, "the job's end arrives as a note");
  assert.ok(!/(^|[\s'"(])(~|\/[\w.-]+\/)/.test(end.text), `no path in ${end.text}`);
  assert.ok(moments.some(m => logRows(m.rows).length < m.rows.length), "a run that has said nothing yet draws no space");
});

test("queue-steer: queued rows leave as their messages land, the steer first, nothing twice", () => {
  const { moments } = play("queue-steer");
  const baseline = new Map(); // text -> how many of your rows had it when it was queued
  const seen = [];
  for (const m of moments.filter(m => m.tab)) {
    const landed = you(m.rows);
    for (const q of queuedRows(m.tab.queued)) {
      if (!baseline.has(q.text)) {
        baseline.set(q.text, landed.filter(t => t === q.text).length);
        seen.push(q);
      }
      assert.equal(landed.filter(t => t === q.text).length, baseline.get(q.text), `"${q.text}" shown queued and landed at once`);
    }
  }
  assert.deepEqual(seen.map(q => [q.text, q.steer]), [["Then add it to the changelog.", false], ["Use the staging database, not the default one.", true]]);
  const final = you(moments.at(-1).rows);
  const order = seen.map(q => final.indexOf(q.text));
  assert.ok(order.every(i => i > 0), "every queued message landed");
  assert.ok(order[1] < order[0], "the steer lands before the queued message");
  assert.equal(queuedRows(moments.at(-1).tab.queued).length, 0);
});

test("a recording that reconnects plays only the view it reconnected to", () => {
  const lines = [
    { at: 0, app: { do: "hello" } },
    { at: 1, app: { do: "open", id: "2" } },
    { at: 2, view: { t: "reply", id: "2", result: { tab: "old" } } },
    { at: 3, view: { t: "state", tabs: [{ id: "old" }] } },
    { at: 4, app: { do: "hello" } },
    { at: 5, app: { do: "open", id: "2" } },
    { at: 6, view: { t: "state", tabs: [{ id: "new" }] } },
    { at: 6, view: { t: "reply", id: "2", result: { tab: "new" } } },
    { at: 7, view: { t: "state", tabs: [{ id: "old" }] } },
    { at: 8, view: { t: "rows", tab: "old", at: 0, rows: [] } },
    { at: 9, view: { t: "rows", tab: "new", at: 0, rows: [] } },
  ];
  assert.deepEqual(replayFrames(lines).map(l => l.at), [3, 6, 9]);
});
