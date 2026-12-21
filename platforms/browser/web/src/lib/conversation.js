// What a conversation's chrome reads from the view: its model and reasoning, its context, its
// plan. Shared by the status line, the phone's compact row, the Usage page and the route.
import { tokens } from "./instrument.js";
import { named } from "./utils.js";

export function shortModel(raw) {
  if (!raw) return "";
  const i = raw.indexOf("/");
  return i >= 0 ? raw.slice(i + 1) : raw;
}

// Reasoning as lit bars: the levels the model takes, "off" left out.
export function levelBars(levels, thinking) {
  const shown = (levels || []).filter(l => l !== "off");
  return { count: shown.length, lit: shown.indexOf(thinking) + 1 };
}

// The model and reasoning a message would go to: the conversation's, or on New the aim's default.
export function modelOf(orb, tab) {
  if (tab) return { model: tab.model || "", thinking: tab.thinking || "", levels: tab.levels || [] };
  const aim = orb.getAim();
  const d = aim.machine ? orb.defaultsByPeer[aim.machine.id] : null;
  return { model: d?.default || "", thinking: d?.thinking || "", levels: d?.levels || [] };
}

export function contextOf(tab) {
  if (!tab || !(tab.context >= 0) || tab.context === undefined) return null;
  const used = tab.tokens > 0 ? tokens(tab.tokens) : "";
  const of = tab.context_window > 0 ? tokens(tab.context_window) : "";
  return { value: tab.context, used, of };
}

// The plan the conversation draws on. Home borrows the latest conversation on the same device
// that reported one, since a plan belongs to the account, not the conversation.
export function usageOf(orb, tab) {
  if (tab?.usage?.windows?.length) return tab.usage;
  if (tab) return null;
  const peer = orb.getAim().machine?.id;
  const t = (orb.state.tabs || []).find(x => x.peer === peer && x.usage?.windows?.length);
  return t?.usage || null;
}

// Usage (活動限界): every connected account on the conversation's device, the one it runs on
// first. That is its provider's account in use (the active one), read from the tab's own windows,
// the freshest. accounts is undefined until the device's accounts were read once: the
// conversation's own provider still leads then, so the page is never blank while it reads.
export function usageAccounts(accounts, tab) {
  const read = Array.isArray(accounts);
  const list = (accounts || []).filter(a => a?.provider);
  const provider = String(tab?.model || "").split("/")[0];
  const mine = list.filter(a => a.provider === provider);
  const cur = mine.find(a => a.active) || mine[0];
  const windows = tab?.usage?.windows?.length ? tab.usage.windows : cur?.windows || [];
  const current = cur || windows.length || (!read && provider)
    ? { provider, provider_name: cur?.provider_name || provider, name: cur?.name || "", plan: cur?.plan || tab?.usage?.plan || "", windows }
    : null;
  const providers = new Set(list.map(a => a.provider));
  if (current) providers.add(provider);
  return {
    current,
    others: list.filter(a => a !== cur),
    accounts: list.length + (current && !cur ? 1 : 0),
    providers: providers.size,
    read,
  };
}

// What an account's Usage row says when it has no window to draw, so no row is ever empty: its
// windows were read and are empty, or its device's accounts have not been read yet.
export function usageNote(account, read) {
  if ((account?.windows || []).some(w => Number.isFinite(w?.left))) return "";
  return read ? "no limits reported" : "not read yet";
}

// An account name (an email, mostly) in the pieces it may wrap between when it has to: before
// its @, then after the dots before it, so a narrow row never cuts `ordalie.co` from `m`.
export function nameParts(name) {
  const s = String(name || "");
  const at = s.indexOf("@");
  if (at <= 0) return s.split(/(?<=\.)(?=.)/);
  return [...s.slice(0, at).split(/(?<=\.)(?=.)/), s.slice(at)];
}

// Usage eases each window's used share from what it showed to what was just read; a window
// that was not on screen starts at its value. Shares are keyed by account and window.
export function shareStep(from, to) {
  return t => Object.fromEntries(Object.entries(to || {}).map(([k, v]) => {
    const a = from?.[k];
    return [k, Number.isFinite(a) ? a + (v - a) * t : v];
  }));
}

export function readAgo(at, now = Date.now()) {
  if (!at) return "";
  const m = Math.floor((now - at) / 60000);
  if (m < 1) return "read now";
  if (m < 60) return `read ${m} min ago`;
  const h = Math.floor(m / 60);
  return h < 24 ? `read ${h} h ago` : `read ${Math.floor(h / 24)} d ago`;
}

// The share the nav and composer show beside the mini orbits: the 5-hour window when the plan
// has one, else its shortest window.
export function planShare(usage, now = Date.now()) {
  const wins = (usage?.windows || []).filter(w => Number.isFinite(w?.left));
  if (!wins.length) return null;
  const five = wins.find(w => w.span === 18_000_000 || /^5\s*h/i.test(w.name || ""));
  const pick = five || [...wins].sort((a, b) => (a.span || Infinity) - (b.span || Infinity))[0];
  const used = Math.max(0, Math.min(100, 100 - pick.left));
  return { pct: Math.round(used), win: pick, now };
}

// The conversation that started this one (`entries[].from`), named as the lists name it now: its
// title while it is in Home, else what the starting message called it, `who` without its first
// ` · ` part (the device).
export function starterName(from, entries = []) {
  if (!from) return "";
  const e = from.key ? (entries || []).find(x => x.key === from.key) : null;
  if (e) return named(e.title);
  const parts = String(from.who || "").split(" · ");
  return parts.length > 1 ? parts.slice(1).join(" · ") : parts[0];
}
