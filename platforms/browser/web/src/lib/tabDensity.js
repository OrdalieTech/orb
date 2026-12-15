const STOP_WORDS = new Set([
  "fix", "add", "update", "implement", "investigate", "refactor", "debug",
  "audit", "check", "test", "review", "optimize", "verify", "draft",
  "polish", "migrate", "benchmark", "the", "a", "an",
]);

const CHAR_W = 6.2;

function firstMeaningfulWord(title) {
  const words = (title || "").trim().split(/\s+/).filter(Boolean);
  if (words.length >= 2 && STOP_WORDS.has(words[0].toLowerCase())) {
    return words[1].toLowerCase();
  }
  return (words[0] || "").toLowerCase();
}

// Strip redundant leading action verbs and shared sibling prefixes when tabs are squeezed.
export function smartTabLabel(title, allTitles, tight = false) {
  const clean = (title || "").trim();
  if (!tight || clean.length <= 8) return clean;
  let words = clean.split(/\s+/).filter(Boolean);
  if (words.length >= 3 && STOP_WORDS.has(words[0].toLowerCase())) {
    words = words.slice(1);
  }
  if (words.length >= 2 && Array.isArray(allTitles) && allTitles.length > 1) {
    const lead = words[0].toLowerCase();
    let shared = 0;
    for (const other of allTitles) {
      if (firstMeaningfulWord(other) === lead) shared++;
      if (shared >= 2) break;
    }
    if (shared >= 2) words = words.slice(1);
  }
  return words.join(" ") || clean;
}

// The outer flex row needs the sum of the pane floors, including both borders
// and the active group's fixed 24px unsplit button. Titles can give up the rest.
export function splitTabMinimums(tabs, active) {
  const panes = tabs.map(tab => 64 + (tab.ask ? 28 : 0) + (tab.kind === "file" ? 6 : 0) + (tab.dirty ? 10 : 0));
  const group = panes.reduce((sum, width) => sum + width, 2 + (active ? 24 : 0));
  return { panes, group };
}

function waterfill(wants, mins, weights, budget) {
  const n = wants.length;
  const w = mins.slice();
  let rem = budget - w.reduce((s, v) => s + v, 0);
  if (rem <= 0) return w;
  const caps = wants.map((want, i) => Math.max(0, want - w[i]));
  let alive = [];
  for (let i = 0; i < n; i++) if (caps[i] > 0.1) alive.push(i);
  while (rem > 0.5 && alive.length > 0) {
    const tw = alive.reduce((s, i) => s + weights[i], 0);
    const next = [];
    let spent = 0;
    for (const i of alive) {
      const add = Math.min(caps[i], rem * (weights[i] / tw));
      w[i] += add;
      caps[i] -= add;
      spent += add;
      if (caps[i] > 0.1) next.push(i);
    }
    if (spent <= 0.05) break;
    rem -= spent;
    alive = next;
  }
  return w;
}

// Readable-floor elastic tab layout:
// - Short titles take only their natural width and donate unused room to long titles.
// - Padding, gaps and badges tighten progressively as crowding increases.
// - Active tab gets a wide hero budget and immediate neighbors/asking tabs get a subtle boost.
// - Every tab keeps a readable word floor (~72-84px desktop, ~64px mobile); beyond that the strip scrolls cleanly.
export function computeTabLayout(workspaces, stripWidth, mobile = false) {
  const n = workspaces.length;
  if (n === 0) return { gap: 3, crowded: false, veryCrowded: false, items: [] };
  const width = stripWidth > 0 ? stripWidth : (mobile ? 260 : 960);
  const perTab = width / n;
  const crowded = perTab < (mobile ? 88 : 112);
  const veryCrowded = perTab < (mobile ? 64 : 84);
  const gap = !crowded ? 4 : (!veryCrowded ? 3 : 2);
  const avail = Math.max(0, width - gap * Math.max(0, n - 1));
  const activeIdx = workspaces.findIndex(w => w.active);
  const allTitles = workspaces.map(w => w.title || "");
  const badgeMode = veryCrowded ? "compact" : "text";

  const mins = [];
  const wants = [];
  const weights = [];
  const specs = [];

  for (let i = 0; i < n; i++) {
    const ws = workspaces[i];
    const d = activeIdx >= 0 ? Math.abs(i - activeIdx) : 99;
    if (ws.panes && ws.panes.length > 1) {
      const paneTitles = ws.panes.map(p => p.title || "");
      const paneLabels = ws.panes.map(p => smartTabLabel(p.title || "", paneTitles, !p.active || mobile));
      const paneSpecs = ws.panes.map((p, pi) => {
        const pl = crowded ? 5 : 7;
        const pr = crowded ? 4 : 5;
        const ig = crowded ? 3 : 4;
        const xW = p.active ? 18 : 0;
        const askW = p.ask ? (badgeMode === "text" ? 26 : 12) : 0;
        const icoW = p.kind === "file" ? 12 : 6;
        const dirtyW = p.dirty ? 8 : 0;
        const ch = pl + pr + icoW + ig + xW + askW + dirtyW + 2;
        const nat = ch + paneLabels[pi].length * CHAR_W;
        const minP = Math.min(nat, p.active ? (mobile ? 92 : 116) : (crowded ? 60 : 72));
        const maxP = Math.min(nat, p.active ? (mobile ? 136 : 168) : (crowded ? 96 : 132));
        return { pl, pr, ig, label: paneLabels[pi], minP: Math.max(52, minP), maxP: Math.max(52, maxP) };
      });
      const unsplitW = ws.active ? 24 : 0;
      const groupMin = paneSpecs.reduce((s, p) => s + p.minP, 2 + unsplitW);
      const groupMax = paneSpecs.reduce((s, p) => s + p.maxP, 2 + unsplitW);
      mins.push(groupMin);
      wants.push(Math.max(groupMin, groupMax));
      weights.push(ws.active ? 2.2 : 1.0);
      specs.push({ mode: "split", padL: 0, padR: 0, innerGap: 0, label: "", badgeMode, paneSpecs, unsplitW });
      continue;
    }

    const isAct = !!ws.active;
    const isAsk = !!ws.ask;
    const isNear = d === 1 || isAsk;
    const title = ws.title || "";
    const icoW = ws.kind === "file" ? 12 : 6;
    const dirtyW = ws.dirty ? 8 : 0;
    const askW = isAsk ? (badgeMode === "text" ? 26 : 12) : 0;
    const unrW = !isAct && !isAsk && ws.unread > 0 ? (badgeMode === "text" ? 20 : 12) : 0;

    if (isAct) {
      const pl = crowded ? 7 : 9;
      const pr = crowded ? 4 : 5;
      const ig = 4;
      const label = mobile ? smartTabLabel(title, allTitles, true) : title;
      const ch = pl + pr + icoW + ig + 18 + askW + dirtyW + 4;
      const nat = ch + label.length * CHAR_W;
      const heroFloor = mobile ? Math.min(144, Math.max(96, width * 0.52)) : Math.min(176, Math.max(116, width * 0.24));
      const fl = Math.min(nat, heroFloor);
      const cp = Math.min(nat, mobile ? 184 : 244);
      mins.push(Math.max(52, fl));
      wants.push(Math.max(52, fl, cp));
      weights.push(2.4);
      specs.push({ mode: "full", padL: pl, padR: pr, innerGap: ig, label, badgeMode });
    } else {
      const pl = veryCrowded ? 5 : (crowded ? 6 : 8);
      const pr = veryCrowded ? 5 : (crowded ? 6 : 7);
      const ig = veryCrowded ? 3 : 4;
      const label = smartTabLabel(title, allTitles, crowded);
      const ch = pl + pr + icoW + ig + askW + unrW + dirtyW + 4;
      const nat = ch + label.length * CHAR_W;
      // Readable word floor: every tab keeps ~8-11 visible chars on desktop (~7-9 on mobile),
      // while short titles (CLI, iOS, API) stay at their natural width.
      const baseFloor = mobile ? (isNear ? 76 : 64) : (isNear ? 98 : 76);
      const baseCap = mobile ? (isNear ? 112 : 96) : (isNear ? 152 : 172);
      const fl = Math.min(nat, baseFloor + askW + unrW);
      const cp = Math.min(nat, baseCap + askW + unrW);
      mins.push(Math.max(32, fl));
      wants.push(Math.max(32, fl, cp));
      weights.push(isNear ? 1.4 : 1.0);
      specs.push({ mode: "smart", padL: pl, padR: pr, innerGap: ig, label, badgeMode });
    }
  }

  const widths = waterfill(wants, mins, weights, avail);
  const items = specs.map((sp, i) => {
    const w = Math.floor(widths[i] * 10) / 10;
    if (sp.mode === "split") {
      const innerAvail = Math.max(0, w - 2 - sp.unsplitW);
      const pMins = sp.paneSpecs.map(p => p.minP);
      const pMaxs = sp.paneSpecs.map(p => p.maxP);
      const pWeights = sp.paneSpecs.map((_, pi) => (workspaces[i].panes[pi].active ? 1.8 : 1.0));
      const pWidths = waterfill(pMaxs, pMins, pWeights, innerAvail);
      return {
        ...sp,
        w,
        panes: sp.paneSpecs.map((p, pi) => ({
          w: Math.floor(pWidths[pi] * 10) / 10,
          padL: p.pl,
          padR: p.pr,
          innerGap: p.ig,
          label: p.label,
        })),
      };
    }
    return { ...sp, w };
  });

  return { gap, crowded, veryCrowded, items };
}
