// The running pill and what sits over it (docs/DESIGN.md: Running pill, Waiting, Process list,
// Queued messages). Pure, so it is tested without a browser.

const LIVE = new Set(["running", "queued", "waiting"]);
export const isLive = p => LIVE.has(p?.state || "running");
const finished = p => !isLive(p);

// The newest by `started`; among equals (or unknown starts) the later in the view's order.
function newest(list) {
  return list.reduce((a, b) => ((b.started || 0) >= (a.started || 0) ? b : a), list[0]);
}

// What the pill says now, from the view's processes: the newest tool in the present
// (`running go test ./...`), `writing` while the answer streams, `thinking` before any tool, and
// `+N` for the rest. Never a count of verbs. A turn left open on background work (`waiting`)
// says `waiting on <the newest job>` with that job's start. `fallback` is a step read from the
// log when the view sends no processes.
export function pillState(tab, processes = [], fallback = "") {
  const live = (processes || []).filter(isLive);
  if (tab?.waiting) {
    const background = live.filter(p => p.kind !== "tool");
    const jobs = background.length ? background : live;
    const top = jobs.length ? newest(jobs) : null;
    return {
      waiting: true,
      text: top ? `waiting on ${top.target || top.verb}` : "waiting",
      mono: false,
      more: Math.max(0, jobs.length - 1),
      current: "",
      started: top?.started || 0,
    };
  }
  const tools = live.filter(p => p.kind === "tool");
  if (tools.length) {
    const t = newest(tools);
    return { waiting: false, text: [t.verb, t.target].filter(Boolean).join(" "), mono: true, more: live.length - 1, current: t.id, started: 0 };
  }
  if (tab?.streaming) return { waiting: false, text: "writing", mono: false, more: live.length, current: "", started: 0 };
  if (!live.length && fallback) return { waiting: false, text: fallback, mono: true, more: 0, current: "", started: 0 };
  return { waiting: false, text: "thinking", mono: false, more: live.length, current: "", started: 0 };
}

// The pill's step slot: fixed, so the pill keeps its width as steps change.
export function pillSlot(wide) {
  return wide ? 260 : 150;
}

// Whether the process list shows by itself: whenever a subagent, a job or a peer is live.
// Parallel tools alone stay folded behind the pill's `+N`.
export function listWanted(processes = []) {
  return (processes || []).some(p => p.kind !== "tool" && isLive(p));
}

export const LINGER_MS = 1500;

// The rows the list shows, from what it showed (`shown`) and what the view sends now (`next`),
// newest last. A process that finished, or left the view's list, stays LINGER_MS with its last
// state (completed when it simply left), then goes. `except` is the pill's own step.
export function listRows(shown = [], next = [], now = Date.now(), except = "") {
  const out = [];
  const seen = new Set();
  const before = new Map((shown || []).map(p => [p.id, p]));
  for (const p of next || []) {
    if (!p?.id || p.id === except) continue;
    seen.add(p.id);
    const was = before.get(p.id);
    if (finished(p)) {
      const doneAt = was?.doneAt || now;
      if (now - doneAt < LINGER_MS) out.push({ ...p, doneAt });
    } else out.push({ ...p, doneAt: 0 });
  }
  for (const p of shown || []) {
    if (seen.has(p.id) || p.id === except) continue;
    const doneAt = p.doneAt || now;
    if (now - doneAt < LINGER_MS) out.push({ ...p, state: finished(p) ? p.state : "completed", doneAt });
  }
  const order = p => p.started || 0;
  return out.sort((a, b) => order(a) - order(b));
}

// The stamp a row of the list carries.
export function rowStamp(state) {
  if (state === "failed" || state === "error") return "failed";
  if (state === "completed" || state === "done") return "done";
  if (state === "queued" || state === "waiting") return "idle";
  return "working";
}

// At most `max` rows, then `+N more` opens the rest.
export function capRows(rows, open = false, max = 4) {
  if (open || rows.length <= max) return { rows, more: 0 };
  return { rows: rows.slice(-max), more: rows.length - max };
}

// Messages sent during a run that have not landed, oldest first, at most `max` rows then
// `+N queued`.
// Each row keeps its key as the ones before it land, so it never redraws.
export function queuedRows(queued = [], max = 3) {
  const list = (queued || []).filter(q => String(q?.text || "").trim());
  const seen = new Map();
  const rows = list.slice(0, max).map(q => {
    const id = `${q.steer ? "s" : "q"}:${q.text}`;
    const n = (seen.get(id) || 0) + 1;
    seen.set(id, n);
    return { key: `${id}#${n}`, text: firstLine(q.text), steer: !!q.steer };
  });
  return { rows, more: Math.max(0, list.length - max) };
}

export function firstLine(text) {
  return String(text || "").split("\n").map(l => l.trim()).find(Boolean) || "";
}
