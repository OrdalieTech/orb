import test from "node:test";
import assert from "node:assert/strict";
import {
  activityField,
  age,
  clock,
  dateLabel,
  entryLabel,
  entryState,
  fieldTraces,
  finishedDot,
  orbitWindows,
  resetSentence,
  seconds,
  timelineLayout,
  timelineRise,
  timelineSegment,
  timelineSteps,
  timelineView,
  traceDrift,
  tracePath,
  waitingCount,
  warmth,
  withDateLabels,
} from "../src/lib/instrument.js";
import { tailPreview } from "../src/lib/utils.js";
import { contextOf, planShare, starterName, usageAccounts } from "../src/lib/conversation.js";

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

test("a running step climbs past twice the median of the finished steps drawn, up to 8 at eight times", () => {
  const done = [{ ms: 3000 }, { ms: 1000 }, { ms: 2000 }];
  const at = ms => timelineRise([...done, { ms, live: true }]);
  assert.equal(at(4000), 0, "twice the median is not yet a climb");
  assert.ok(at(4100) > 0 && at(4100) < 0.1);
  assert.equal(at(10_000), 4, "five times: (5 - 2) / 6 of 8");
  assert.equal(at(16_000), 8);
  assert.equal(at(160_000), 8, "capped at 8");
  assert.equal(timelineRise([{ ms: 100 }, { ms: 300 }, { ms: 600, live: true }]), 0, "an even count takes the upper middle, as iOS does");
  assert.equal(timelineRise([{ ms: 9000, live: true }]), 0, "nothing finished, nothing to outlast");
  assert.equal(timelineRise(done), 0, "once the step ends the line is straight again");
  // Only the steps drawn count: the 11 quick ones cut behind the run-in would halve the median.
  const now = 900_000;
  const actions = [
    ...Array.from({ length: 20 }, (_, i) => ({ k: `s${i}`, did: "read", ms: i < 11 ? 100 : 500 })),
    { k: "l", did: "ran", live: true, started: now - 2500 },
  ];
  const all = timelineSteps(actions, now);
  const view = timelineView(all, 600);
  assert.equal(view.cut, 11);
  assert.equal(timelineRise(all), 8);
  assert.equal(timelineRise(view.steps), 4);
  assert.equal(timelineSegment(4, 104, 11), "M4.00 11.00 L104.00 11.00");
  assert.equal(timelineSegment(4, 104, 11, 8), "M4.00 11.00 Q69.00 11.00 104.00 3.00");
});

test("the activity field shows the listed traces on one scale, quiet ones under the live ones", () => {
  const rows = [
    { t: { id: "w", trace: { at: 10_000, cps: [10, 40, 20] } }, state: "working" },
    { t: { id: "a", trace: { at: 10_000, cps: Array.from({ length: 60 }, (_, i) => (i === 30 ? 200 : 5)) } }, state: "asking" },
    { t: { id: "d", trace: { at: 10_000, cps: [80, 0] } }, state: "done" },
    { t: { id: "e", trace: { at: 10_000, cps: [] } }, state: "working" },
    { t: { id: "n" }, state: "idle" },
  ];
  const traces = fieldTraces(rows);
  assert.deepEqual(traces.map(t => [t.key, t.tone]), [["w", "amber"], ["a", "fg"], ["d", "faint"]]);
  assert.deepEqual(fieldTraces(rows.slice(3)), [], "no samples listed, no field");

  const f = activityField(traces, 600, 136);
  assert.deepEqual(f.plot, { x: 4, y: 16, w: 592, h: 94 });
  assert.equal(f.scale, "200 c/s", "the highest sample of all traces");
  assert.equal(f.crosses.length, 11 * 5);
  assert.deepEqual(f.crosses[0], [4, 16]);
  assert.deepEqual(f.crosses.at(-1), [596, 110]);
  assert.equal(f.ticks.length, 61);
  assert.deepEqual(f.ticks.filter(t => t.minute).map(t => t.len), Array(11).fill(6));
  assert.ok(f.ticks.filter(t => !t.minute).every(t => t.len === 3));
  assert.deepEqual(f.ticks.filter(t => t.label).map(t => [t.label, t.anchor]), [
    ["-10", "start"], ["-8", "middle"], ["-6", "middle"], ["-4", "middle"], ["-2", "middle"], ["now", "end"],
  ]);
  assert.ok(Math.abs(f.step - 592 / 59) < 1e-9);
  assert.deepEqual(f.lines.map(l => [l.key, l.width, l.dot]), [["d", 1, false], ["a", 1.4, false], ["w", 1.4, true]]);
  const asking = f.lines[1];
  assert.match(asking.d, /^M4\.00 /, "sixty samples span the plot from its left edge");
  assert.ok(asking.d.includes(` ${(596 - 29 * f.step).toFixed(2)} 16.00`), "the peak reaches the top of the plot");
  assert.deepEqual(f.lines[2].last, [596, 110 - (20 / 200) * 94], "newest on the right edge, on the shared scale");
  assert.equal(activityField(traces, 360, 118).plot.h, 118 - 16 - 26);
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

test("rows take the view's state, else fall back to its older flags", () => {
  assert.equal(entryState({ state: "failed" }), "failed");
  assert.equal(entryState({ asks: true, live: true }), "asking");
  assert.equal(entryState({ live: true }), "working");
  assert.equal(entryState({}), "idle");
});

test("date labels follow the local calendar: today, yesterday, 7 and 30 days, then months", () => {
  const at = (...d) => new Date(...d).getTime();
  // Just past midnight, a minute earlier is yesterday.
  const morning = at(2026, 11, 20, 0, 5);
  assert.equal(dateLabel(at(2026, 11, 20, 0, 0), morning), "Today");
  assert.equal(dateLabel(at(2026, 11, 19, 23, 59), morning), "Yesterday");
  const now = at(2026, 11, 20, 15, 0);
  assert.equal(dateLabel(at(2026, 11, 18, 23, 59), now), "Last 7 days");
  assert.equal(dateLabel(at(2026, 11, 13, 0, 0), now), "Last 7 days", "seven days ago");
  assert.equal(dateLabel(at(2026, 11, 12, 23, 59), now), "Last 30 days", "eight days ago");
  assert.equal(dateLabel(at(2026, 10, 20, 9, 0), now), "Last 30 days", "thirty days ago");
  assert.equal(dateLabel(at(2026, 10, 19, 23, 59), now), "November");
  assert.equal(dateLabel(at(2026, 0, 1, 0, 0), now), "January");
  assert.equal(dateLabel(at(2025, 11, 31, 23, 59), now), "December 2025", "another year names it");
  // Across New Year: two days back is last week, last month carries its year.
  const newYear = at(2027, 0, 2, 0, 30);
  assert.equal(dateLabel(at(2026, 11, 31, 23, 59), newYear), "Last 7 days");
  assert.equal(dateLabel(at(2026, 10, 30, 12, 0), newYear), "November 2026");
  assert.equal(dateLabel(at(2026, 0, 1), now, true), "Today", "working rows are always Today");
  assert.equal(dateLabel(0, now), "");
  assert.equal(entryLabel({ state: "working", modified: at(2026, 11, 1) }, now), "Today");
  const list = withDateLabels([
    { key: "w", state: "working", modified: at(2026, 11, 1) },
    { key: "a", modified: at(2026, 11, 20, 9, 0) },
    { key: "b", modified: at(2026, 11, 19, 9, 0) },
    { key: "c", modified: at(2026, 9, 2) },
  ], now);
  assert.deepEqual(list.map(x => x.label || x.key), ["Today", "w", "a", "Yesterday", "b", "October", "c"]);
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

test("a started conversation names its starter by its title in Home, else by the title part of who", () => {
  const from = { key: "t:mac|s-better-orb", who: "mac · Better-orb" };
  assert.equal(starterName(from, [{ key: "t:mac|s-better-orb", title: "design tools move" }]), "Design tools move", "renamed since: the current title");
  assert.equal(starterName(from, [{ key: "t:other", title: "Other" }]), "Better-orb", "not in Home: who without its device");
  assert.equal(starterName({ key: "", who: "mac · Better-orb · notes" }, []), "Better-orb · notes", "only the first part goes");
  assert.equal(starterName({ key: "", who: "Better-orb" }, []), "Better-orb", "a who with no device stays whole");
  assert.equal(starterName(null, []), "");
});

test("a finished answer not seen yet dots its row, and the badge counts what waits", () => {
  assert.equal(finishedDot({ unread: 2 }, null), true);
  assert.equal(finishedDot({ unread: 2 }, null, true), false, "clears when it shows");
  assert.equal(finishedDot({ unread: 1, asks: true }, null), false, "a question keeps its red now and no dot");
  assert.equal(finishedDot({ unread: 1, state: "asking" }, null), false);
  assert.equal(finishedDot({ unread: 0 }, { unread: 3 }), false, "the view's entry count wins");
  assert.equal(finishedDot({}, { unread: 1 }), true, "a tab's count when the entry has none");
  assert.equal(finishedDot({ unread: 1, live: true }, null), true, "working again, still unseen");
  assert.equal(finishedDot(undefined, { unread: 0 }), false);

  const entries = [
    { key: "a", unread: 2 },
    { key: "b", asks: true },
    { key: "c", state: "asking", unread: 1 },
    { key: "d", unread: 0 },
    { key: "e", state: "done" },
  ];
  assert.equal(waitingCount(entries), 3, "unread or asking, each conversation once");
  assert.equal(waitingCount([]), 0);
  assert.equal(waitingCount(undefined), 0);
});
