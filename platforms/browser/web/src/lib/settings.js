// What the Settings window and the model panel say (docs/DESIGN.md, "Settings (設定)" and
// "Model selector"). Each section maps settings and screens the web already has.

import { fuzzyFilterModels } from "./modelSearch.js";

export const SECTIONS = [
  { id: "general", kanji: "一般", name: "General" },
  { id: "providers", kanji: "接続", name: "Providers" },
  { id: "usage", kanji: "活動限界", name: "Usage" },
  { id: "mitosis", kanji: "同期", name: "Mitosis" },
  { id: "plugins", kanji: "拡張", name: "Plugins" },
  { id: "mcp", kanji: "連携", name: "MCP" },
  { id: "shortcuts", kanji: "鍵盤", name: "Shortcuts" },
];

// Monoline icons, one stroke weight, drawn on a 16px grid.
export const ICONS = {
  general: '<circle cx="8" cy="8" r="2.4"/><path d="M8 1.5v2M8 12.5v2M1.5 8h2M12.5 8h2M3.4 3.4l1.4 1.4M11.2 11.2l1.4 1.4M3.4 12.6l1.4-1.4M11.2 4.8l1.4-1.4"/>',
  providers: '<rect x="2" y="3" width="12" height="4" rx="1"/><rect x="2" y="9" width="12" height="4" rx="1"/><path d="M5 5h.01M5 11h.01"/>',
  usage: '<ellipse cx="8" cy="8" rx="6" ry="3.2"/><circle cx="12.6" cy="9.6" r="1" fill="currentColor"/>',
  plugins: '<rect x="2" y="2" width="5" height="5" rx="1"/><rect x="9" y="2" width="5" height="5" rx="1"/><rect x="2" y="9" width="5" height="5" rx="1"/><rect x="9" y="9" width="5" height="5" rx="1" fill="currentColor"/>',
  mcp: '<path d="M6 10l4-4"/><path d="M7 4.5l1.5-1.5a2.5 2.5 0 013.5 3.5L10.5 8M9 11.5L7.5 13a2.5 2.5 0 01-3.5-3.5L5.5 8"/>',
  mitosis: '<circle cx="5.5" cy="8" r="3.5"/><circle cx="10.5" cy="8" r="3.5"/>',
  shortcuts: '<rect x="1.5" y="4" width="13" height="8" rx="1"/><path d="M4 7h.01M6.5 7h.01M9 7h.01M11.5 7h.01M5 9.5h6"/>',
};

/**
 * How much of a provider's 5-hour window its account in use has spent, as the model panel's
 * group header says it (amber from 50%). null when no window is known.
 */
export function windowUsed(accounts, provider) {
  const mine = (accounts || []).filter(a => a.provider === provider);
  const acct = mine.find(a => a.active) || mine[0];
  const wins = (acct?.windows || []).filter(w => Number.isFinite(w?.left));
  if (!wins.length) return null;
  const w = wins.find(x => /^5\s*h/i.test(x.name || "")) || wins[0];
  const pct = Math.round(Math.max(0, Math.min(100, 100 - w.left)));
  return { name: w.name || "5h", pct, amber: pct >= 50 };
}

/**
 * The model panel's list, grouped by provider, the current model's provider first and the rest
 * in the order they come (best match first while filtering). Older models are left out and
 * counted in `hidden`, except the current and the default one, until `older` unfolds them;
 * typing searches them all.
 */
export function modelGroups(models, { query = "", current = "", def = "", older = false, providerName } = {}) {
  const all = models || [];
  const shown = query.trim() ? fuzzyFilterModels(all, query, providerName)
    : older ? all
      : all.filter(m => !m.older || m.id === current || m.id === def);
  const groups = new Map();
  for (const m of shown) {
    const p = m.id.includes("/") ? m.id.slice(0, m.id.indexOf("/")) : "";
    if (!groups.has(p)) groups.set(p, []);
    groups.get(p).push(m);
  }
  const mine = (current || "").split("/")[0];
  return {
    groups: [...groups]
      .sort(([a], [b]) => Number(b === mine) - Number(a === mine))
      .map(([provider, list]) => ({ provider, models: list })),
    hidden: query.trim() ? 0 : all.length - shown.length,
  };
}

/** A model's name as the list it comes from has it, else its id without the provider. */
export const modelName = (id, models) =>
  (models || []).find(m => m.id === id)?.name || (id || "").split("/").slice(1).join("/") || id || "";
