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

// Pure-polarity tight tab layout: no prefix squares on chat tabs, tight padding/gaps,
// short titles at exact natural width, active hero + neighbor priority, and a readable
// word floor with clean horizontal scrolling once full.
export function computeTabLayout(workspaces, stripWidth, mobile = false) {
  const n = workspaces.length;
  if (n === 0) return { gap: 2, crowded: false, veryCrowded: false, items: [] };
  const width = stripWidth > 0 ? stripWidth : (mobile ? 260 : 960);
  const perTab = width / n;
  const spacious = perTab >= (mobile ? 128 : 160);
  const crowded = perTab < (mobile ? 82 : 108);
  const veryCrowded = perTab < (mobile ? 60 : 82);
  const gap = veryCrowded ? 1 : (crowded ? 2 : (spacious ? (mobile ? 4 : 5) : 3));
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
        const pl = crowded ? 4 : 6;
        const pr = crowded ? 4 : 5;
        const ig = crowded ? 3 : 4;
        const xW = p.active ? 18 + ig : 0;
        const icoW = p.kind === "file" ? 12 + ig : 0;
        const dirtyW = p.dirty ? 8 + ig : 0;
        const ch = pl + pr + 2 + icoW + xW + dirtyW + 2;
        const nat = ch + paneLabels[pi].length * CHAR_W;
        const minP = Math.min(nat, p.active ? (mobile ? 88 : 108) : (crowded ? 54 : 66));
        const maxP = Math.min(nat, p.active ? (mobile ? 132 : 162) : (crowded ? 90 : 126));
        return { pl, pr, ig, label: paneLabels[pi], minP: Math.max(46, minP), maxP: Math.max(46, maxP) };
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
    const ig = veryCrowded ? 3 : 4;
    const icoW = ws.kind === "file" ? 12 + ig : 0;
    const dirtyW = ws.dirty ? 8 + ig : 0;
    const unrW = !isAct && !isAsk && ws.unread > 0 ? (badgeMode === "text" ? 18 : 12) + ig : 0;

    if (isAct) {
      const pl = spacious ? 10 : (crowded ? 6 : 8);
      const pr = spacious ? 6 : (crowded ? 4 : 5);
      const label = mobile ? smartTabLabel(title, allTitles, true) : title;
      const ch = pl + pr + 2 + icoW + 18 + ig + dirtyW + 2;
      const nat = ch + label.length * CHAR_W;
      const heroFloor = mobile ? Math.min(140, Math.max(92, width * 0.52)) : Math.min(172, Math.max(112, width * 0.24));
      const fl = Math.min(nat, heroFloor);
      const cp = Math.min(nat, mobile ? 180 : 240);
      mins.push(Math.max(44, fl));
      wants.push(Math.max(44, fl, cp));
      weights.push(2.4);
      specs.push({ mode: "full", padL: pl, padR: pr, innerGap: ig, label, badgeMode });
    } else {
      const pl = spacious ? 9 : (veryCrowded ? 4 : (crowded ? 5 : 7));
      const pr = pl;
      const label = smartTabLabel(title, allTitles, crowded);
      const ch = pl + pr + 2 + icoW + unrW + dirtyW + 2;
      const nat = ch + label.length * CHAR_W;
      const baseFloor = mobile ? (isNear ? 70 : 58) : (isNear ? 92 : 70);
      const baseCap = mobile ? (isNear ? 108 : 90) : (isNear ? 144 : 164);
      const fl = Math.min(nat, baseFloor + unrW);
      const cp = Math.min(nat, baseCap + unrW);
      mins.push(Math.max(26, fl));
      wants.push(Math.max(26, fl, cp));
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
