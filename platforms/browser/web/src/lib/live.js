// The live end of a conversation (docs/DESIGN.md: Under way, Beside the step). Pure, so it is
// tested without a browser.

const LIVE = new Set(["running", "queued", "waiting"]);
const isLive = p => LIVE.has(p?.state || "running");

// The newest by `started`; among equals (or unknown starts) the later in the view's order.
const newest = list => list.reduce((a, b) => ((b.started || 0) >= (a?.started || 0) ? b : a), null);

export const isWorking = tab => !!(tab?.busy || tab?.waiting);

// The log without what says nothing there: a run whose steps have nothing to say yet, unless it is
// the live one at the end, and a subagent still at work that the live list already shows.
export function logRows(rows = [], tab = null) {
  const listed = (tab?.processes || []).some(p => p.kind === "subagent" && isLive(p));
  const out = rows.filter(r => !(listed && r.kind === "peer" && r.exchange?.scope === "subagent" && r.exchange.live));
  return out.filter((r, i) => r.kind !== "run" || r.say?.length || r.passed > 0 || r.failed > 0 || r.open || (isWorking(tab) && i === out.length - 1));
}

// The key of the group of steps that is the live work line: the last row while the run goes on,
// from its first step until prose follows. `held` is the one that was live, for the moments
// between two steps when none runs; "" when the live line has no steps to show.
export function liveRowKey(rows = [], tab = null, held = "") {
  const last = rows[rows.length - 1];
  return isWorking(tab) && !tab.waiting && last?.kind === "run" && (last.live || last.k === held) ? last.k : "";
}

function stampOf(state) {
  if (state === "failed" || state === "error") return "failed";
  if (state === "completed" || state === "done") return "done";
  if (state === "queued" || state === "waiting") return "idle";
  return "working";
}

// What the agent does now, from the view's processes: the newest tool in the present, `writing`
// once the answer's words come, else `thinking`; a turn left open on background work is `waiting
// on` its newest job. Around it, the group's steps already done and every other process as a row
// of the same list; the view keeps what ended, so only what this run started shows, before what
// still runs. A step that ran is never read as what runs now.
export function liveState(tab, rows = [], actions = []) {
  const procs = (tab?.processes || []).map((p, i) => ({ ...p, id: p.id || `p${i}` }));
  const keyOf = p => p.id.replace(/^tool:/, "");
  const tools = procs.filter(p => p.kind === "tool" && isLive(p));
  const tool = tab?.waiting ? null : newest(tools);
  const thought = actions.find(a => a.live && a.verb === "thought");
  let now;
  if (tab?.waiting) {
    const live = procs.filter(isLive);
    const background = live.filter(p => p.kind !== "tool");
    const top = newest(background.length ? background : live);
    now = { k: "now", stamp: "idle", target: top ? `waiting on ${top.target || top.verb}` : "waiting", started: top?.started || 0 };
  } else if (tool) {
    now = { k: keyOf(tool), stamp: "working", target: [tool.verb, tool.target].filter(Boolean).join(" "), started: tool.started || 0, live: true };
  } else {
    const writing = tab?.streaming && rows[rows.length - 1]?.kind === "md";
    now = { k: thought?.k || "now", stamp: "working", verb: "thought", target: writing ? "writing" : "thinking", started: thought?.started || 0, live: true };
  }
  const running = new Set(tools.map(keyOf));
  return {
    now,
    since: tab?.waiting ? now.started : tab?.since || 0,
    waiting: !!tab?.waiting,
    trace: tab?.waiting ? null : tab?.trace || null,
    steps: actions.filter(a => a !== thought && !running.has(a.k)),
    tool: !!tool,
    beside: procs.filter(p => p !== tool && (isLive(p) || tab.since > 0 && p.started >= tab.since)).sort((a, b) => isLive(a) - isLive(b) || (a.started || Infinity) - (b.started || Infinity) || 0).map(p => ({
      k: keyOf(p),
      stamp: stampOf(p.state),
      did: p.verb || "",
      target: p.target || p.verb || "",
      result: p.detail || "",
      started: isLive(p) ? p.started || 0 : 0,
      live: isLive(p),
      // Only a tool call has more to fetch.
      given: p.kind === "tool" ? "" : [p.target, p.detail].filter(Boolean).join("\n"),
    })),
  };
}

// Messages sent during a run that have not landed, oldest first. Each keeps its key as the ones
// before it land, so it never redraws.
export function queuedRows(queued = []) {
  const seen = new Map();
  return (queued || []).filter(q => String(q?.text || "").trim()).map(q => {
    const id = `${q.steer ? "s" : "q"}:${q.text}`;
    const n = (seen.get(id) || 0) + 1;
    seen.set(id, n);
    return { k: `${id}#${n}`, kind: "you", text: q.text, steer: !!q.steer };
  });
}
