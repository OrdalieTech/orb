// Where things are in a conversation's log, for the band that recalls the user's last message and
// the chip that points at a new one (docs/DESIGN.md, Your last message, New message chip).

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

export function chipLabel(count) {
  return count > 1 ? `${count} new messages` : "New message";
}

// Where the answer ending at row i starts, when row i is an answer's last block (the bubbles of
// one answer are consecutive markdown rows); -1 otherwise, or while that answer still streams.
export function answerStart(rows = [], i, streaming = false) {
  if (rows[i]?.kind !== "md" || rows[i + 1]?.kind === "md") return -1;
  if (streaming && i === rows.length - 1) return -1;
  let s = i;
  while (s > 0 && rows[s - 1]?.kind === "md") s--;
  return s;
}

// A work line with nothing to say yet (a run whose first step has not ended): it draws nothing, so
// it takes no space either; the pill says what runs.
export function silentRow(r) {
  return r?.kind === "run" && !r.say?.length && !(r.passed > 0) && !(r.failed > 0) && !r.open;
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
