// What a conversation's chrome reads from the view: its model and reasoning, its context, its
// plan. Shared by the status line, the phone's compact row, the Usage page and the route.
import { tokens } from "./instrument.js";
import { named, resetsAt } from "./utils.js";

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

// The composer's usage instrument belongs to the provider the model runs on, never another's
// (docs/DESIGN.md, Plan or spend): the conversation's own windows; else that provider's plan on
// the device (`machines[].plans`); else, paid by API key, what the device spent on it over the
// last 7 days (`machines[].spend`); else nothing. On New: the route's device and default model.
export function planOrSpend(tab, machine, model) {
  if (tab?.usage?.windows?.length) return { usage: tab.usage };
  const provider = String(model || "").split("/")[0];
  if (!provider || !machine) return null;
  const plan = machine.plans?.[provider];
  if (plan?.windows?.length) return { usage: plan };
  const spent = spentOn(machine, provider);
  if (spent <= 0) return null;
  const text = dollars(spent);
  return { spend: spent, text, label: `${text} on ${provider} this week, on ${machine.name || "this computer"}` };
}

export function instrumentOf(orb, tab) {
  const machine = tab ? orb.getMachine(tab.peer) : orb.getAim().machine;
  return planOrSpend(tab, machine, modelOf(orb, tab).model);
}

// The plan windows the conversation (or New's route) draws on, for the orbits and percentages.
export function usageOf(orb, tab) {
  return instrumentOf(orb, tab)?.usage || null;
}

// Dollars as the instrument shows them: cents under $100, whole dollars from there, `<$0.01`
// below a cent.
export function dollars(n) {
  if (!(n >= 0.01)) return "<$0.01";
  const cents = Math.round(n * 100) / 100;
  return cents < 100 ? `$${cents.toFixed(2)}` : `$${Math.round(n)}`;
}

// What the device spent on a provider over the last 7 days, in dollars.
export function spentOn(machine, provider) {
  return Math.max(0, Number(machine?.spend?.providers?.[provider]) || 0);
}

// Usage shows spend on the account it belongs to; only a provider with spend and no account
// listed (nor the current one) gets a row of its own: `google · API key`, `$4.21 this week`.
export function spendRows(machine, accounts, current = null) {
  const listed = new Set([...(accounts || []).map(a => a?.provider), current?.provider].filter(Boolean));
  return Object.entries(machine?.spend?.providers || {})
    .filter(([p, n]) => Number(n) > 0 && !listed.has(p) && !machine?.plans?.[p]?.windows?.length)
    .sort((a, b) => b[1] - a[1])
    .map(([provider, n]) => ({ provider, label: `${provider} · API key`, value: `${dollars(Number(n))} this week` }));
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
    ? { provider, provider_name: cur?.provider_name || provider, name: cur?.name || "", plan: cur?.plan || tab?.usage?.plan || "", windows: cur?.paused === "refused" ? [] : windows, paused: cur?.paused, due: cur?.due }
    : null;
  const providers = new Set(list.map(a => a.provider));
  if (current) providers.add(provider);
  return {
    current,
    others: list.filter(a => a !== cur).map(a => (a.paused === "refused" ? { ...a, windows: [] } : a)),
    accounts: list.length + (current && !cur ? 1 : 0),
    providers: providers.size,
    read,
  };
}

// What an account's Usage row says when it has no window to draw, so no row is ever empty: its
// windows were read and are empty, or its device's accounts have not been read yet.
export function usageNote(account, read) {
  if ((account?.windows || []).some(w => Number.isFinite(w?.left))) return "";
  return pauseWords(account) || (read ? "no limits reported" : "not read yet");
}

// Why Orb leaves an account out and when it tries it again; empty while it uses it.
export function pauseWords(account) {
  const why = { refused: "not connected", limit: "limit reached" }[account?.paused];
  return why ? `${why}, next try ${resetsAt(account.due)}` : "";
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
