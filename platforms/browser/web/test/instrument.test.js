import test from "node:test";
import assert from "node:assert/strict";
import {
  age,
  clock,
  dayGroup,
  entryState,
  orbitWindows,
  resetSentence,
  seconds,
  timelineLayout,
  timelineSteps,
  timelineView,
  traceDrift,
  tracePath,
  warmth,
} from "../src/lib/instrument.js";
import { tailPreview } from "../src/lib/utils.js";
import { contextOf, planShare, usageAccounts } from "../src/lib/conversation.js";

const run = [
  { k: "a1", verb: "read", did: "read", target: "bucket.go", result: "148 ln", ms: 200 },
  { k: "a2", verb: "edit", did: "edited", target: "bucket.go", result: "+38 -12", ms: 1400 },
  { k: "a3", verb: "bash", did: "ran", target: "go test -race -v ./internal/ratelimit", result: "86 ln", ms: 9800 },
];

test("running times are mm:ss under an hour and h:mm:ss above; ages are now, 2m, 1h, 1d", () => {
  assert.equal(clock(42_000), "00:42");
  assert.equal(clock(21 * 60_000 + 9_000), "21:09");
  assert.equal(clock(3_600_000 + 61_000), "1:01:01");
  const now = 1_000_000_000_000;
  assert.equal(age(now - 10_000, now), "now");
  assert.equal(age(now - 12 * 60_000, now), "12m");
  assert.equal(age(now - 2 * 3_600_000, now), "2h");
  assert.equal(age(0, now), "");
});

test("a run row's line is the view's sentence: previews flatten it, never compose their own", () => {
  const rows = [{ kind: "run", say: [{ t: "Read 3 files, edited " }, { t: "bucket.go", c: true }, { t: ", ran tests twice" }], passed: 42, ms: 11400 }];
  assert.equal(tailPreview(rows), "· Read 3 files, edited bucket.go, ran tests twice");
  assert.equal(tailPreview([{ kind: "run", live: true, now: "go test ./x", say: [{ t: "Read 1 file" }] }]), "· go test ./x");
});

test("the run timeline spaces nodes by duration, times thoughts, and grows the live step", () => {
  const steps = timelineSteps([{ k: "t", verb: "thought", did: "thought", ms: 8000 }, ...run, { k: "u", verb: "thought", did: "thought" }]);
  assert.deepEqual(steps.map(s => s.ms), [8000, 200, 1400, 9800]);
  assert.deepEqual(steps.map(s => s.verb), ["thought", "read", "edited", "ran"]);
  const lay = timelineLayout(steps.slice(1), 700);
  assert.equal(lay.xs.length, 4);
  assert.deepEqual(lay.labels, ["read 0.2s", "edited 1.4s", "ran 9.8s"]);
  assert.ok(lay.shown.every(Boolean));
  assert.ok(lay.xs[3] - lay.xs[2] > lay.xs[2] - lay.xs[1]);
  assert.ok(Math.abs(lay.end - 416) < 0.01, "three labels fit in 420");
  const now = 50_000;
  const live = timelineSteps([...run, { k: "l", verb: "bash", did: "ran", live: true, started: now - 4000 }], now);
  assert.equal(live.at(-1).ms, 4000);
  assert.equal(live.at(-1).live, true);
  assert.equal(timelineSteps([{ verb: "read", did: "read" }]).length, 0);
});

test("a run too long to label every segment keeps its spacing and labels the ones that fit", () => {
  const many = Array.from({ length: 30 }, (_, i) => ({ key: String(i), verb: "read", ms: i === 29 ? 60_000 : 100 }));
  const lay = timelineLayout(many, 600);
  assert.ok(lay.end <= 600);
  assert.equal(lay.shown.filter(Boolean).length, 1);
  assert.equal(lay.shown[29], true);
});

test("a run of more than 10 steps draws its last 10 after a dashed run-in; shorter ones are unchanged", () => {
  const verbs = ["read", "edited", "ran"];
  const actions = Array.from({ length: 36 }, (_, i) => ({ k: `l${i}`, did: verbs[i % 3], ms: [140, 900, 3100][i % 3] + ((i * 37) % 400) }));
  const short = timelineSteps(actions.slice(0, 10));
  const same = timelineView(short, 600);
  assert.equal(same.cut, 0);
  assert.equal(same.lead, 0);
  assert.deepEqual(same.steps, short);
  assert.deepEqual(same.xs, timelineLayout(short, 600).xs);

  const now = 900_000;
  const long = timelineSteps([...actions.slice(0, 35), { k: "l35", did: "ran", live: true, started: now - 2500 }], now);
  assert.equal(long.length, 36);
  const view = timelineView(long, 600);
  assert.equal(view.cut, 26);
  assert.equal(view.steps.length, 10);
  assert.deepEqual(view.steps.map(s => s.key), long.slice(26).map(s => s.key));
  assert.equal(view.lead, 28);
  assert.equal(view.xs[0], 28 + 4, "the first node sits after the run-in");
  assert.equal(view.xs.length, 11);
  assert.ok(view.end <= 600, "the ten steps share what the run-in leaves");
  assert.equal(view.steps.at(-1).live, true, "the live last segment still grows in amber");
  const alone = timelineLayout(long.slice(26), 572).xs;
  assert.ok(view.xs.every((x, i) => Math.abs(x - 28 - alone[i]) < 1e-9), "laid out in the remaining width");
});

test("the trace is right-aligned, newest last, and slides by elapsed sample widths", () => {
  const geo = tracePath([1, 5, 3], 120, 18);
  assert.ok(geo.last[0] > geo.first[0]);
  assert.ok(Math.abs(geo.last[0] - 118) < 0.01);
  assert.equal(tracePath([], 120, 18), null);
  assert.equal(traceDrift(100_000, 105_000), 0.5);
  assert.equal(traceDrift(0), 0);
});

test("plan windows sort shortest inside, place now only when the span is known", () => {
  const now = 10 * 3_600_000;
  const wins = orbitWindows(
    [
      { name: "7d", left: 77, resets: now + 3 * 86_400_000, span: 604_800_000 },
      { name: "5h", left: 42, resets: now + 2 * 3_600_000, span: 18_000_000 },
      { name: "month", left: 90, resets: 0 },
    ],
    now,
  );
  assert.deepEqual(wins.map(w => w.name), ["5h", "7d", "month"]);
  assert.ok(Math.abs(wins[0].used - 0.58) < 1e-9);
  assert.ok(Math.abs(wins[0].at - 0.6) < 1e-9);
  assert.equal(wins[2].at, null);
  assert.deepEqual(planShare({ windows: [{ name: "7d", left: 77, span: 604_800_000 }, { name: "5h", left: 42, span: 18_000_000 }] }).pct, 58);
  assert.equal(planShare(null), null);
});

test("arcs warm from half and turn red past the threshold; unknown context draws no value", () => {
  assert.equal(warmth(0.42), "fg");
  assert.equal(warmth(0.61), "amber");
  assert.equal(warmth(0.71), "rupture");
  assert.equal(warmth(0.8, 0.9), "amber");
  assert.equal(contextOf({ context_window: 200000 }), null);
  assert.deepEqual(contextOf({ context: 0.42, tokens: 84000, context_window: 200000 }), { value: 0.42, used: "84k", of: "200k" });
});

test("rows take the view's state, else fall back to its older flags; time labels follow the calendar", () => {
  assert.equal(entryState({ state: "failed" }), "failed");
  assert.equal(entryState({ asks: true, live: true }), "asking");
  assert.equal(entryState({ live: true }), "working");
  assert.equal(entryState({}), "idle");
  const now = new Date(2026, 11, 20, 15, 0).getTime();
  assert.equal(dayGroup(new Date(2026, 11, 20, 0, 5).getTime(), now), "Today");
  assert.equal(dayGroup(new Date(2026, 11, 19, 23, 55).getTime(), now), "Yesterday");
  assert.equal(dayGroup(new Date(2026, 11, 17).getTime(), now), "Earlier");
  assert.equal(dayGroup(0, now), "Earlier");
});

test("Usage lists every account, the one the conversation runs on first", () => {
  const accounts = [
    { id: "a1", provider: "anthropic", provider_name: "Anthropic", name: "work", active: true, plan: "max", windows: [{ name: "5h", left: 90 }] },
    { id: "a2", provider: "anthropic", provider_name: "Anthropic", name: "personal", plan: "pro", windows: [{ name: "5h", left: 88 }] },
    { id: "c1", provider: "openai-codex", provider_name: "OpenAI Codex", name: "acme", active: true, plan: "pro", windows: [{ name: "5h", left: 33 }] },
    { id: "g1", provider: "google", provider_name: "Google", name: "acme", active: true, plan: "AI Pro", windows: [{ name: "24h", left: 78 }] },
  ];
  const tab = { model: "anthropic/claude-opus-5-5", usage: { plan: "Claude Max", windows: [{ name: "5h", left: 42 }, { name: "7d", left: 77 }] } };
  const u = usageAccounts(accounts, tab);
  assert.equal(u.current.name, "work");
  assert.equal(u.current.plan, "max");
  assert.deepEqual(u.current.windows.map(w => w.left), [42, 77]); // the tab's reading wins
  assert.deepEqual(u.others.map(a => a.id), ["a2", "c1", "g1"]);
  assert.deepEqual([u.accounts, u.providers], [4, 3]);
  // With the second Anthropic account in use, that one comes first.
  const flipped = accounts.map(a => (a.provider === "anthropic" ? { ...a, active: a.id === "a2" } : a));
  assert.deepEqual([usageAccounts(flipped, tab).current.name, usageAccounts(flipped, tab).others[0].id], ["personal", "a1"]);
  // A provider with no account listed still shows the tab's own reading.
  const alone = usageAccounts([], { model: "mistral/large", usage: { plan: "Pro", windows: [{ name: "5h", left: 50 }] } });
  assert.deepEqual([alone.current.provider_name, alone.accounts, alone.providers, alone.others.length], ["mistral", 1, 1, 0]);
  assert.equal(usageAccounts([], null).current, null);
});

test("a reset reads as a sentence, without the clock time when brief", () => {
  const now = new Date(2026, 11, 20, 18, 0).getTime();
  assert.equal(resetSentence(now + (3 * 60 + 42) * 60000, now), "resets in 3 h 42 min, at 21:42");
  assert.equal(resetSentence(now + 65 * 60000, now, true), "resets in 1 h 5 min");
  assert.equal(resetSentence(now + 2 * 86400000, now, true), "resets Tuesday at 18:00");
});
