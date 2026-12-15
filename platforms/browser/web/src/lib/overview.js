import { base, tailPreview } from "./utils.js";

function blockText(block) {
  if (!block) return "";
  if (block.text) return String(block.text).trim();
  if (Array.isArray(block.spans)) {
    return block.spans.map(s => s.t || "").join("").trim();
  }
  if (Array.isArray(block.blocks)) {
    return block.blocks.map(blockText).filter(Boolean).join("\n");
  }
  return "";
}

export function shortModel(raw) {
  if (!raw) return "";
  const idx = raw.indexOf("/");
  return idx >= 0 ? raw.slice(idx + 1) : raw;
}

export function overviewFolder(cwd) {
  const clean = (cwd || "").trim().replace(/\/+$/, "");
  if (!clean || clean === "/") return "";
  return base(clean) || "";
}

// Extract key turn signals from a tab's loaded rows (last turn only, zero extra RPCs).
export function overviewTurn(tab, rows = []) {
  let turnStart = 0;
  for (let i = rows.length - 1; i >= 0; i--) {
    if (rows[i]?.kind === "you") {
      turnStart = i + 1;
      break;
    }
  }
  let failed = 0;
  let work = "";
  let liveStep = "";
  const answerParts = [];

  for (let i = turnStart; i < rows.length; i++) {
    const r = rows[i];
    if (!r) continue;
    if (r.kind === "run") {
      failed += r.failed || 0;
      if (r.what) work = r.what;
      if (r.live && r.now) liveStep = r.now;
    } else if (r.kind === "md") {
      const txt = blockText(r.block);
      if (txt) answerParts.push(txt);
    } else if (r.kind === "note") {
      const txt = (r.text || "").trim();
      if (txt) answerParts.push(txt);
    } else if (r.kind === "peer" && r.exchange?.live && r.exchange?.who) {
      liveStep = r.exchange.who;
    }
  }

  const busy = !!(tab?.busy || tab?.streaming);
  if (busy && !liveStep) {
    const procs = tab?.processes || [];
    if (procs.length > 1) {
      liveStep = `${procs.length} running · ${procs[0].target || procs[0].verb || "agent"}`;
    } else if (procs.length === 1) {
      liveStep = [procs[0].verb, procs[0].target].filter(Boolean).join(" · ");
    } else if (tab?.status?.trim()) {
      liveStep = tab.status.trim();
    }
  }

  const answer = answerParts.join("\n").trim();
  const finished = !busy && !tab?.ask && !tab?.asleep && (
    (tab?.unread || 0) > 0 || answerParts.length > 0 || work !== ""
  );

  let status = "idle";
  if (tab?.ask) status = "input";
  else if (busy) status = "running";
  else if (finished) status = "done";

  let preview = "";
  if (tab?.ask) {
    preview = tab.ask.title || tab.ask.message || "waiting for input";
  } else if (answer) {
    preview = answer.length > 360 ? `${answer.slice(0, 360)}…` : answer;
  } else if (busy) {
    preview = tailPreview(rows, 5) || liveStep || "";
  } else {
    preview = tailPreview(rows, 5) || "";
  }

  return { status, finished, failed, work, liveStep, answer, preview };
}
