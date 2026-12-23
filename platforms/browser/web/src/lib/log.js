// Where things are in a conversation's log, for the band that recalls the user's last message and
// the key that jumps to a new one (docs/DESIGN.md, Your last message, Jump to latest).

// The user's latest message.
export function lastYouIndex(rows = []) {
  for (let i = rows.length - 1; i >= 0; i--) if (rows[i]?.kind === "you") return i;
  return -1;
}

// Where the agent's new message starts: the first block of its last answer since the user's
// latest message (the bubbles of one answer are consecutive markdown rows). -1 when the turn
// said nothing.
export function newMessageStart(rows = []) {
  const from = lastYouIndex(rows) + 1;
  let i = rows.length - 1;
  while (i >= from && rows[i]?.kind !== "md") i--;
  if (i < from) return -1;
  while (i - 1 >= from && rows[i - 1]?.kind === "md") i--;
  return i;
}

// Messages that arrived at the end of the log after the row keyed `lastKey`: what someone sent
// from elsewhere, or an incoming exchange. Rows inserted above it (earlier messages) are not new,
// nor what this app sent itself (`mine(text)`, a queued message landing).
export function arrivals(rows = [], lastKey = "", mine = () => false) {
  if (!lastKey) return [];
  const at = rows.findIndex(r => r?.k === lastKey);
  if (at < 0) return [];
  const out = [];
  for (let i = at + 1; i < rows.length; i++) {
    const r = rows[i];
    if ((r?.kind === "you" && (r.via || !mine(String(r.text || "").trim()))) || (r?.kind === "peer" && r.exchange?.dir === "in")) out.push(i);
  }
  return out;
}

export function firstLine(text) {
  return String(text || "").split("\n").map(l => l.trim()).find(Boolean) || "";
}

// A conversation's rows after `rows` frames from the view, applied in order: each replaces what
// was from its `at` on (a row being written is sent again whole) and appends past the end.
export function patchRows(list, patches) {
  if (!patches?.length) return list || [];
  const arr = (list || []).slice(0, patches[0].at);
  for (const p of patches) {
    if (p.at <= arr.length) arr.length = p.at;
    for (const r of p.rows || []) arr.push(r);
  }
  return arr;
}
