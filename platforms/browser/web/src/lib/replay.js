// Dev only (`?replay=<scenario>`): plays back what a real view emitted, recorded by the desktop's
// live harness (platforms/desktop/live_test.go, ORB_LIVE_LINES). Each line is `{at, view}`, a
// frame the view sent `at` ms into the recording, or `{at, app}`, an intent the desktop sent it.
// The view's frames are fed to the app at their pace; its replies are left out (they answer the
// desktop's ids, not this app's), and this app's own intents get minimal answers so nothing waits.

export function parseRecording(text) {
  const lines = [];
  for (const raw of String(text || "").split("\n")) {
    if (!raw.trim()) continue;
    try {
      const line = JSON.parse(raw);
      if (line && typeof line.at === "number") lines.push(line);
    } catch {
      // A torn last line from an interrupted recording.
    }
  }
  return lines.sort((a, b) => a.at - b.at);
}

// What the recording says beyond its frames: the conversations the desktop opened (a recording
// can reconnect and open again), the device it ran on, and what was typed there (sent, steered,
// stopped, answered), each with when.
export function recordingFacts(lines) {
  const asked = new Map();
  const opened = [];
  let self = "";
  const typed = [];
  for (const l of lines) {
    if (l.app?.do === "hello") asked.clear();
    if (l.app?.id) asked.set(String(l.app.id), l.app);
    if (l.view?.t === "reply" && asked.get(String(l.view.id))?.do === "open" && l.view.result?.tab) opened.push({ at: l.at, tab: l.view.result.tab });
    if (l.view?.t === "state" && l.view.self) self = self || l.view.self;
    if (l.app && ["send", "steer", "abort", "answer"].includes(l.app.do)) typed.push({ at: l.at, ...l.app });
  }
  return { tab: opened[opened.length - 1]?.tab || "", opened, self, typed };
}

// The view stamps times on its own clock (Unix ms: since, started, modified, trace.at...). The
// recording began at about the latest `stamp - at` it holds; `shiftTimes` moves every stamp by
// `by` so a replay's clocks read what they read live.
const isStamp = v => typeof v === "number" && v > 1e12 && v < 1e13;
export function recordingStart(lines) {
  let start = 0;
  const visit = (v, at) => {
    if (isStamp(v)) start = Math.max(start, v - at);
    else if (v && typeof v === "object") for (const k in v) visit(v[k], at);
  };
  for (const l of lines) if (l.view) visit(l.view, l.at);
  return start;
}
export function shiftTimes(v, by) {
  if (isStamp(v)) return v + by;
  if (Array.isArray(v)) return v.map(x => shiftTimes(x, by));
  if (v && typeof v === "object") {
    const out = {};
    for (const k in v) out[k] = shiftTimes(v[k], by);
    return out;
  }
  return v;
}

// The frames to feed, in order: everything the view emitted except its replies. A recording that
// reconnects (a second `hello`) can still hold lines from the view it left, which goes on running
// in the harness: once a session starts, frames about only an earlier session's tabs are left out,
// as an app attached to the new view never hears them.
export function replayFrames(lines) {
  const out = [];
  const asked = new Map();
  const tabSession = new Map();
  let session = 0;
  for (const l of lines) {
    if (l.app?.do === "hello") {
      session++;
      asked.clear();
    }
    if (l.app?.id) asked.set(String(l.app.id), l.app);
    const v = l.view;
    if (!v) continue;
    if (v.t === "reply") {
      if (asked.get(String(v.id))?.do === "open" && v.result?.tab) tabSession.set(v.result.tab, session);
      continue;
    }
    for (const t of (v.t === "state" && v.tabs) || []) if (t?.id && !tabSession.has(t.id)) tabSession.set(t.id, session);
    const old = id => tabSession.has(id) && tabSession.get(id) < session;
    if (v.t === "rows" && old(v.tab)) continue;
    if (v.t === "state" && v.tabs?.length && v.tabs.every(t => old(t.id))) continue;
    out.push(l);
  }
  return out;
}

// Plays a recording into `emit(frame)` at `speed` (1 the recorded pace; Infinity at once), and
// `onTyped(intent)` when the recording's user typed something. `app(line)` takes this app's
// intents and answers those that wait for a reply.
const wallClock = { setTimeout: (fn, ms) => setTimeout(fn, ms), clearTimeout: t => clearTimeout(t) };

export function createReplayPeer({ lines, emit, onTyped = () => {}, onOpen = () => {}, speed = 1, clock = wallClock }) {
  const frames = replayFrames(lines);
  const facts = recordingFacts(lines);
  const timers = [];
  let started = false;
  const began = recordingStart(lines);
  function start(now = Date.now()) {
    if (started) return;
    started = true;
    const at = l => (Number.isFinite(speed) && speed > 0 ? l.at / speed : 0);
    // Stamps land where they would have: as long after this start as after the recording's.
    const shift = f => (began ? shiftTimes(f.view, now + at(f) - (began + f.at)) : f.view);
    for (const f of frames) {
      timers.push(clock.setTimeout(() => {
        // A frame the app cannot take is a finding, not the end of the replay.
        try {
          emit(shift(f));
        } catch (err) {
          peer.errors.push({ at: f.at, t: f.view?.t, error: String(err?.stack || err) });
        }
        peer.played++;
      }, at(f)));
    }
    for (const t of facts.typed) timers.push(clock.setTimeout(() => onTyped(t), at(t)));
    for (const o of facts.opened) timers.push(clock.setTimeout(() => onOpen(o.tab), at(o)));
  }
  function stop() {
    for (const t of timers.splice(0)) clock.clearTimeout(t);
  }
  // This app's intents: opening the recorded conversation gives its tab; reads the recording
  // has nothing for answer empty; the rest just ends.
  function app(line) {
    let m;
    try {
      m = JSON.parse(line);
    } catch {
      return;
    }
    if (!m?.id) return;
    const reply = result => emit({ t: "reply", id: m.id, result });
    if (m.do === "open") reply({ tab: facts.tab });
    else if (m.do === "models" || m.do === "accounts" || m.do === "providers") emit({ t: "reply", id: m.id, error: "unavailable" });
    else reply({});
  }
  const peer = { start, stop, app, facts, frames, played: 0, errors: [], get done() { return peer.played >= frames.length; } };
  return peer;
}
