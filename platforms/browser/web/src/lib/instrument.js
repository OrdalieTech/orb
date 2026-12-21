// The instruments' arithmetic: what each drawn line encodes, from the values the view serves.
// Everything here is pure so it can be tested without a browser.

export const SAMPLE_MS = 10_000;
export const TRACE_SLOTS = 60;

const pad2 = n => String(n).padStart(2, "0");

// Running time: mm:ss under an hour, h:mm:ss above.
export function clock(ms) {
  if (!Number.isFinite(ms) || ms < 0) return "";
  const s = Math.floor(ms / 1000);
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  return h > 0 ? `${h}:${pad2(m)}:${pad2(s % 60)}` : `${pad2(m)}:${pad2(s % 60)}`;
}

// Age of an at-rest row: now, 2m, 1h, 6h, 2d. 0 or unknown is no age at all.
export function age(at, now = Date.now()) {
  if (!at) return "";
  const m = (now - at) / 60000;
  if (m < 1) return "now";
  if (m < 60) return `${Math.floor(m)}m`;
  if (m < 1440) return `${Math.floor(m / 60)}h`;
  return `${Math.floor(m / 1440)}d`;
}

// A step's duration under its timeline segment: 0.2s, 9.8s, 42s, then mm:ss. A step quicker
// than a tenth of a second says so rather than `0.0s`.
export function seconds(ms) {
  if (!Number.isFinite(ms) || ms < 0) return "";
  if (ms < 50) return "<0.1s";
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)}s`;
  return clock(ms);
}

export function money(usd) {
  if (!Number.isFinite(usd) || usd <= 0) return "";
  return `$${usd.toFixed(2)}`;
}

export function tokens(n) {
  if (!Number.isFinite(n) || n <= 0) return "";
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(n >= 10_000_000 ? 0 : 1)}M`;
  if (n >= 1000) return `${Math.round(n / 1000)}k`;
  return String(n);
}

// The stamp each state carries: its kanji, the one-character form and the plain word.
export const STAMPS = {
  asking: { kanji: "問", short: "問", word: "needs you" },
  working: { kanji: "作業中", short: "作", word: "working" },
  failed: { kanji: "失敗", short: "失", word: "failed" },
  done: { kanji: "完了", short: "完", word: "done" },
  idle: { kanji: "待機", short: "待", word: "idle" },
  approved: { kanji: "承認", short: "承", word: "approved" },
};

// How a row of Home stands, preferring the view's state and falling back to its older flags.
export function entryState(entry, tab) {
  const s = entry?.state;
  if (s && STAMPS[s]) return s;
  if (entry?.asks || tab?.ask) return "asking";
  if (entry?.live || tab?.busy) return "working";
  return "idle";
}

// A finished answer not seen yet: a dot on the row, unless it asks (its red `now` says more) or
// it is the conversation on screen (docs/DESIGN.md, Finished answers).
export function finishedDot(entry, tab, active = false) {
  return !active && entryState(entry, tab) !== "asking" && (entry?.unread ?? tab?.unread ?? 0) > 0;
}

// What waits for you, the app's badge: conversations with an unread answer or a question. Home's
// entries count them all, loaded or not.
export function waitingCount(entries) {
  return (entries || []).filter(e => (e.unread || 0) > 0 || entryState(e) === "asking").length;
}

// Overview orders by what needs attention first, then by latest activity.
export const STATE_RANK = { asking: 0, working: 1, failed: 2, done: 3, idle: 4 };

// The trace tone follows the row's state: amber while working, fg while asking, faint at rest.
export function traceTone(state) {
  return state === "working" ? "amber" : state === "asking" ? "fg" : "faint";
}

// Arc colour for a share: fg below half, amber from half, rupture from `hot`.
export function warmth(v, hot = 0.7) {
  if (!(v >= 0)) return "fg";
  return v >= hot ? "rupture" : v >= 0.5 ? "amber" : "fg";
}

// "+38 -12" as diff counts, the minus written either way.
export function diffCounts(result) {
  const m = /^\s*\+(\d+)\s+[-−](\d+)\s*$/.exec(String(result || ""));
  return m ? { plus: Number(m[1]), minus: Number(m[2]) } : null;
}

const P = (x, y) => `${x.toFixed(2)} ${y.toFixed(2)}`;

// Samples as points, the newest at `right` and each older one `step` further left; `max` reaches
// `span` above `bottom`.
function samplePoints(list, right, step, bottom, span, max) {
  return list.map((v, i) => [right - (list.length - 1 - i) * step, bottom - (Math.max(0, v) / max) * span]);
}

// One smooth line through the points: a cubic per gap, both control points at mid x.
export function smoothPath(pts) {
  let d = `M${P(...pts[0])}`;
  for (let i = 1; i < pts.length; i++) {
    const [x0, y0] = pts[i - 1], [x1, y1] = pts[i], mx = (x0 + x1) / 2;
    d += ` C${P(mx, y0)} ${P(mx, y1)} ${P(x1, y1)}`;
  }
  return d;
}

// Trace: the samples as one smooth line, newest on the right. The line is drawn with the newest
// sample on the right edge; the caller slides it left by `drift` sample widths as time passes.
export function tracePath(cps, w, h, slots = TRACE_SLOTS) {
  const list = Array.isArray(cps) ? cps.slice(-slots) : [];
  if (!list.length) return null;
  const step = (w - 4) / Math.max(1, slots - 1);
  const max = Math.max(1, ...list);
  const top = 2, bottom = h - 2.5;
  const pts = samplePoints(list, w - 2, step, bottom, bottom - top, max);
  return { d: smoothPath(pts), last: pts[pts.length - 1], first: pts[0], step, base: h - 1 };
}

// The traces Overview's activity field draws: every listed row whose conversation has samples,
// in its row's tone. None means no field.
export function fieldTraces(rows) {
  return (rows || [])
    .filter(r => r?.t?.trace?.cps?.length)
    .map(r => ({ key: r.t.id, trace: r.t.trace, tone: traceTone(r.state) }));
}

// Overview's activity field, w × h: a 16 band on top for the scale, the plot inset 4 at the
// sides and 26 above the bottom for the ruler. Registration crosses mark each minute (11
// columns) and each quarter of the scale (5 rows); the ruler ticks every 10 s, longer each
// minute, with numerals every other minute. All traces share one scale, the highest sample of
// any, and step plot width / 59 with the newest on the right edge; quiet ones come first so the
// live ones draw on top.
export function activityField(traces, w, h, slots = TRACE_SLOTS) {
  const top = 16, ruler = 26;
  const plot = { x: 4, y: top, w: Math.max(0, w - 8), h: Math.max(0, h - top - ruler) };
  const right = plot.x + plot.w, bottom = plot.y + plot.h;
  const lists = (traces || []).map(t => ({ ...t, cps: Array.isArray(t?.trace?.cps) ? t.trace.cps.slice(-slots) : [] }));
  const peak = Math.max(1, ...lists.flatMap(t => t.cps));
  const crosses = [];
  for (let c = 0; c <= 10; c++) {
    for (let r = 0; r <= 4; r++) crosses.push([plot.x + (plot.w * c) / 10, plot.y + (plot.h * r) / 4]);
  }
  const ticks = [];
  for (let t = 0; t <= 60; t++) {
    const minute = t % 6 === 0;
    ticks.push({
      x: plot.x + (plot.w * t) / 60,
      len: minute ? 6 : 3,
      minute,
      label: t % 12 ? "" : t === 60 ? "now" : `-${10 - t / 6}`,
      anchor: t === 0 ? "start" : t === 60 ? "end" : "middle",
    });
  }
  const step = plot.w / Math.max(1, slots - 1);
  const rank = { faint: 0, fg: 1, amber: 2 };
  const lines = lists
    .filter(t => t.cps.length)
    .sort((a, b) => (rank[a.tone] ?? 0) - (rank[b.tone] ?? 0))
    .map(t => {
      const pts = samplePoints(t.cps, right, step, bottom, plot.h, peak);
      return { key: t.key, at: t.trace.at || 0, tone: t.tone, d: smoothPath(pts), last: pts[pts.length - 1], width: t.tone === "faint" ? 1 : 1.4, dot: t.tone === "amber" };
    });
  return { plot, bottom, right, peak, scale: `${Math.round(peak)} c/s`, crosses, ticks, step, lines };
}

// How many sample widths the line has moved since its newest sample ended.
export function traceDrift(at, now = Date.now()) {
  if (!at) return 0;
  return Math.max(0, Math.min(2, (now - at) / SAMPLE_MS));
}

// Dial: 270° open at the bottom; t in 0..1 maps to an angle in radians.
export function dialAngle(t) {
  return ((135 + 270 * Math.max(0, Math.min(1, t))) * Math.PI) / 180;
}

export function arcPath(c, r, t0, t1) {
  const a0 = dialAngle(t0), a1 = dialAngle(t1);
  const p0 = [c + r * Math.cos(a0), c + r * Math.sin(a0)];
  const p1 = [c + r * Math.cos(a1), c + r * Math.sin(a1)];
  const large = 270 * (t1 - t0) > 180 ? 1 : 0;
  return `M${P(...p0)} A${r} ${r} 0 ${large} 1 ${P(...p1)}`;
}

export function dialTicks(size, count = 31) {
  const c = size / 2, r1 = c - 1, r2 = c - size * 0.13;
  const out = [];
  for (let i = 0; i < count; i++) {
    const t = i / (count - 1), a = dialAngle(t), long = i % 5 === 0, r0 = long ? r2 - 4 : r2;
    out.push({ t, x1: c + r0 * Math.cos(a), y1: c + r0 * Math.sin(a), x2: c + r1 * Math.cos(a), y2: c + r1 * Math.sin(a) });
  }
  return out;
}

// Plan windows as orbits, shortest inside. Used share is 100 - left; a window without a span
// has no start to measure now from, so it carries no now-ring.
export function orbitWindows(windows, now = Date.now()) {
  const list = (windows || [])
    .filter(w => w && Number.isFinite(w.left))
    .map(w => {
      const used = Math.max(0, Math.min(1, (100 - w.left) / 100));
      let at = null;
      if (w.span > 0 && w.resets > 0) {
        const start = w.resets - w.span;
        at = Math.max(0, Math.min(1, (now - start) / w.span));
      }
      return { name: w.name, used, at, resets: w.resets || 0, span: w.span || 0, left: w.left };
    });
  return list.sort((a, b) => (a.span || Infinity) - (b.span || Infinity));
}

export function orbitPoint(cx, cy, rx, ry, t) {
  const a = ((-90 + 360 * t) * Math.PI) / 180;
  return [cx + rx * Math.cos(a), cy + ry * Math.sin(a)];
}

export function orbitArc(cx, cy, rx, ry, used) {
  const steps = Math.max(2, Math.round(96 * used));
  let d = "";
  for (let k = 0; k <= steps; k++) d += (k ? " L" : "M") + P(...orbitPoint(cx, cy, rx, ry, (used * k) / steps));
  return d;
}

// The window that binds: the one with the most used.
export function bindingWindow(windows, now = Date.now()) {
  const list = orbitWindows(windows, now);
  return list.reduce((best, w) => (!best || w.used > best.used ? w : best), null);
}

// A window's name in a sentence: "5-hour", "weekly", "Opus weekly", "30-day".
export function windowWords(w) {
  const span = w?.span || 0;
  const name = String(w?.name || "");
  const prefix = name.replace(/\s*\S+$/, "");
  let core = "";
  if (span === 7 * 86_400_000) core = "weekly";
  else if (span >= 86_400_000 && span % 86_400_000 === 0) core = `${span / 86_400_000}-day`;
  else if (span >= 3_600_000 && span % 3_600_000 === 0) core = `${span / 3_600_000}-hour`;
  else if (span > 0) core = `${Math.round(span / 60_000)}-minute`;
  else return `${name} window`;
  return `${prefix ? `${prefix} ` : ""}${core} window`;
}

const DAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
const hm = d => `${pad2(d.getHours())}:${pad2(d.getMinutes())}`;

// "resets in 3 h 42 min, at 22:24" within a day, "resets Thursday at 09:00" beyond. brief drops
// the clock time within a day, for Usage's account rows.
export function resetSentence(resets, now = Date.now(), brief = false) {
  if (!resets) return "";
  const left = resets - now;
  if (left <= 0) return "resets now";
  const at = new Date(resets);
  if (left < 86_400_000) {
    const h = Math.floor(left / 3_600_000), m = Math.floor((left % 3_600_000) / 60_000);
    return `resets in ${h ? `${h} h ` : ""}${m} min${brief ? "" : `, at ${hm(at)}`}`;
  }
  return `resets ${DAYS[at.getDay()]} at ${hm(at)}`;
}

// The status line's short form: hh:mm left within a day, the weekday and time beyond.
export function resetShort(resets, now = Date.now()) {
  if (!resets) return "";
  const left = resets - now;
  if (left <= 0) return "now";
  if (left < 86_400_000) {
    const h = Math.floor(left / 3_600_000), m = Math.floor((left % 3_600_000) / 60_000);
    return `${pad2(h)}:${pad2(m)}`;
  }
  const at = new Date(resets);
  return `${DAYS[at.getDay()].slice(0, 3).toLowerCase()} ${hm(at)}`;
}

// Run timeline: a node per step boundary. Only steps with a real duration are drawn: a timed
// tool call or thought, or the tool call running now.
export function timelineSteps(actions, now = Date.now()) {
  const out = [];
  for (const a of actions || []) {
    if (Number.isFinite(a?.ms)) out.push({ key: a.k, verb: a.did, ms: a.ms, live: false });
    else if (a?.live && a.started > 0) out.push({ key: a.k, verb: a.did, ms: Math.max(0, now - a.started), live: true });
  }
  return out;
}

// Segments are spaced by duration over a minimum gap, in `max` px or, when their labels need
// more, up to `room`. Every segment carries "verb 0.2s" when they all fit; a run too long for
// that keeps a small gap and labels only the segments wide enough for theirs.
export function timelineLayout(steps, room, { x0 = 4, charW = 6.1, pad = 14, max = 420 } = {}) {
  if (!steps.length) return null;
  const labels = steps.map(s => `${s.verb} ${seconds(s.ms)}`);
  const wants = labels.map(l => l.length * charW + pad);
  const need = Math.max(...wants);
  const width = Math.max(x0 + 8, Math.min(room, Math.max(max, need * steps.length + x0 + 4)));
  const avail = width - x0 - 4;
  const floor = need * steps.length <= avail ? need : Math.min(10, avail / steps.length);
  const total = steps.reduce((n, s) => n + s.ms, 0);
  const span = Math.max(0, avail - floor * steps.length);
  const xs = [x0];
  let acc = x0;
  for (const s of steps) {
    acc += floor + (total > 0 ? (span * s.ms) / total : span / steps.length);
    xs.push(acc);
  }
  const shown = steps.map((_, i) => xs[i + 1] - xs[i] >= wants[i] - 2);
  return { xs, labels, shown, total, end: xs[xs.length - 1] };
}

// The line draws at most the last `cap` steps, so it stays legible with its labels instead of
// becoming a chain of dots: a longer run arrives from the left as a dashed run-in `lead` px long
// standing for the earlier ones (cut), and the steps shown share the rest of the room.
export function timelineView(steps, room, { cap = 10, lead = 28 } = {}) {
  const cut = Math.max(0, steps.length - cap);
  const shown = cut ? steps.slice(cut) : steps;
  const shift = cut ? lead : 0;
  const lay = timelineLayout(shown, Math.max(0, room - shift));
  if (!lay) return null;
  return { ...lay, steps: shown, cut, lead: shift, xs: lay.xs.map(x => x + shift), end: lay.end + shift };
}

// How high the running step's segment has climbed, from the steps drawn: nothing until it has
// taken twice the median of the finished ones, then up to 8 px by eight times. A run with nothing
// finished yet has no median to outlast.
export function timelineRise(steps) {
  const live = [...(steps || [])].reverse().find(s => s.live);
  if (!live) return 0;
  const done = steps.filter(s => !s.live).map(s => s.ms).sort((a, b) => a - b);
  if (!done.length) return 0;
  const median = Math.max(done[Math.floor(done.length / 2)], 1);
  const ratio = live.ms / median;
  return ratio <= 2 ? 0 : Math.min(1, (ratio - 2) / 6) * 8;
}

// A timeline segment: straight, or for a step that has climbed `rise`, a quadratic from (x0, y)
// to (x1, y - rise) with its control point flat at 0.35 of the way back from the end.
export function timelineSegment(x0, x1, y, rise = 0) {
  if (!(rise > 0)) return `M${P(x0, y)} L${P(x1, y)}`;
  return `M${P(x0, y)} Q${P(x1 - 0.35 * (x1 - x0), y)} ${P(x1, y - rise)}`;
}

// Which rows open a turn in the two-column log: "you" for what someone said, "orb" for the first
// thing Orb did after it.
export function turnLeads(rows) {
  const out = new Array(rows.length).fill("");
  for (let i = 0; i < rows.length; i++) {
    const r = rows[i];
    if (r?.kind === "you") out[i] = "you";
    else if (i === 0 || rows[i - 1]?.kind === "you") out[i] = r?.kind === "peer" && r.exchange?.dir === "in" ? "peer" : "orb";
  }
  return out;
}

// The step a conversation is on now, from its last run row: the live action, else the row's now.
export function liveStep(rows) {
  for (let i = (rows?.length || 0) - 1; i >= 0; i--) {
    const r = rows[i];
    if (r?.kind === "you") return null;
    if (r?.kind === "run" && r.live) {
      const a = [...(r.actions || [])].reverse().find(x => x.live);
      return { verb: a ? a.did : "", target: a?.target || r.now || "", started: a?.started || 0, key: a?.k || "" };
    }
  }
  return null;
}

// What a row says on its second line: the question when it needs you, the step while working,
// the failure; nothing otherwise (the search panel then shows the starter or the folder).
// The device a sidebar or Home row names before its age: another device's, never this one's
// (docs/DESIGN.md, Sidebar).
export function rowDevice(entry, machine) {
  if (machine?.self) return "";
  return entry?.where || machine?.name || "";
}

export function rowSaid(state, detail) {
  const d = String(detail || "");
  if (state === "asking" || state === "working") return d;
  if (state === "failed") return d ? `Failed: ${d}` : "Failed";
  return "";
}

const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

// The date label a row of the list falls under, by the local calendar day of its latest
// activity: Today, Yesterday, Last 7 days, Last 30 days, then its month ("November", with the
// year when it is not this one). A working row is always Today. No date, no label.
export function dateLabel(at, now = Date.now(), working = false) {
  if (working) return "Today";
  if (!at) return "";
  const day = d => {
    const x = new Date(d);
    return new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  };
  const diff = Math.round((day(now) - day(at)) / 86_400_000);
  if (diff <= 0) return "Today";
  if (diff === 1) return "Yesterday";
  if (diff <= 7) return "Last 7 days";
  if (diff <= 30) return "Last 30 days";
  const d = new Date(at);
  const month = MONTHS[d.getMonth()];
  return d.getFullYear() === new Date(now).getFullYear() ? month : `${month} ${d.getFullYear()}`;
}

// A row of Home's date label: working rows lead the list and always fall under Today.
export function entryLabel(entry, now = Date.now()) {
  return dateLabel(entry?.modified, now, entryState(entry) === "working");
}

// Home's rows in their order with a label item ({ label }) ahead of each run of one date label.
export function withDateLabels(entries, now = Date.now()) {
  const out = [];
  let last = "";
  for (const e of entries || []) {
    const label = entryLabel(e, now);
    if (label && label !== last) out.push({ label });
    if (label) last = label;
    out.push(e);
  }
  return out;
}
