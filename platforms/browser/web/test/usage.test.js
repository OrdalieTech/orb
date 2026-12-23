import { test } from "node:test";
import assert from "node:assert/strict";
import { nameParts, pauseWords, shareStep, usageAccounts, usageNote } from "../src/lib/conversation.js";

test("an account with no window read says why, never an empty row", () => {
  const read = { provider: "mistral", windows: [] };
  const missing = { provider: "github-copilot" };
  const drawn = { provider: "anthropic", windows: [{ name: "5h", left: 42 }] };
  assert.equal(usageNote(drawn, true), "");
  assert.equal(usageNote(drawn, false), "");
  assert.equal(usageNote(read, true), "no limits reported");
  assert.equal(usageNote(missing, true), "no limits reported");
  assert.equal(usageNote(read, false), "not read yet");
  assert.equal(usageNote(null, false), "not read yet");
  // A window the view could not measure draws nothing, so it counts as none.
  assert.equal(usageNote({ windows: [{ name: "5h" }] }, true), "no limits reported");
});

test("a paused account says why and when it is tried again", () => {
  const due = Date.now() + 3600000;
  const refused = { provider: "claude-sessions", active: true, paused: "refused", due, windows: [{ name: "5h", left: 42 }] };
  const spent = { provider: "claude-sessions", paused: "limit", due, windows: [] };
  assert.match(pauseWords(refused), /^not connected, next try \S+/);
  assert.match(pauseWords(spent), /^limit reached, next try \S+/);
  assert.equal(pauseWords({ windows: [] }), "");
  // The last windows read say nothing about a login that no longer works.
  const page = usageAccounts([refused, spent], { model: "claude-sessions/opus" });
  assert.equal(usageNote(page.current, true), pauseWords(refused));
  assert.equal(usageNote(page.others[0], true), pauseWords(spent));
});

test("before the first read the conversation's provider still leads Usage", () => {
  const tab = { model: "anthropic/claude-opus-5-5" };
  const before = usageAccounts(undefined, tab);
  assert.equal(before.read, false);
  assert.deepEqual([before.current.provider, before.current.windows.length, before.others.length], ["anthropic", 0, 0]);
  assert.equal(usageNote(before.current, before.read), "not read yet");
  // Read and empty: nothing is invented for a provider no account was listed for.
  const after = usageAccounts([], tab);
  assert.equal(after.read, true);
  assert.equal(after.current, null);
  assert.equal(usageAccounts(undefined, null).current, null);
});

test("an account name wraps before its @ and after its dots", () => {
  assert.deepEqual(nameParts("baudouin.arbaretier@ordalie.com"), ["baudouin.", "arbaretier", "@ordalie.com"]);
  assert.deepEqual(nameParts("netapy"), ["netapy"]);
  assert.deepEqual(nameParts("a.b."), ["a.", "b."]);
  assert.deepEqual(nameParts("@handle"), ["@handle"]);
  assert.equal(nameParts("b.arbaretier@ordalie.tech").join(""), "b.arbaretier@ordalie.tech");
});

test("shares ease from what showed to what was read; new ones start in place", () => {
  const step = shareStep({ "a|5h": 0.2, "a|7d": 0.5 }, { "a|5h": 0.6, "b|24h": 0.3 });
  assert.deepEqual(step(0), { "a|5h": 0.2, "b|24h": 0.3 });
  assert.deepEqual(step(1), { "a|5h": 0.6, "b|24h": 0.3 });
  assert.ok(Math.abs(step(0.5)["a|5h"] - 0.4) < 1e-9);
  assert.deepEqual(shareStep(undefined, { x: 1 })(0.3), { x: 1 });
});

test("the composer's instrument is the model's provider's: its windows, its plan, its week's spend, never another's", async () => {
  const { planOrSpend, dollars, spendRows, spentOn } = await import("../src/lib/conversation.js");
  const claude = { plan: "max", windows: [{ name: "5h", left: 16 }] };
  const lab = { name: "ordalie-lab-3", plans: { anthropic: claude }, spend: { since: 0, at: 0, providers: { google: 4.213, anthropic: 12, mistral: 0 } } };
  const self = { name: "this computer", self: true, plans: { anthropic: claude }, spend: { providers: { google: 0.004 } } };

  const own = { usage: { windows: [{ name: "7d", left: 70 }] } };
  assert.equal(planOrSpend(own, lab, "google/gemini-4-neon").usage, own.usage, "the tab's own windows first");
  assert.equal(planOrSpend(null, lab, "anthropic/claude-opus-5-5").usage, claude, "else the device's plan for that provider");
  // The owner's case: a Google API key on a device whose Claude plan is at 84%.
  const g = planOrSpend(null, lab, "google/gemini-4-neon");
  assert.equal(g.usage, undefined, "never another provider's plan");
  assert.deepEqual([g.text, g.label], ["$4.21", "$4.21 on google this week, on ordalie-lab-3"]);
  assert.equal(planOrSpend(null, self, "google/gemini-4-neon").label, "<$0.01 on google this week, on this computer");
  assert.equal(planOrSpend(null, lab, "mistral/large"), null, "no windows and nothing spent: no instrument");
  assert.equal(planOrSpend(null, lab, ""), null);
  assert.equal(planOrSpend(null, null, "google/gemini-4-neon"), null);
  assert.equal(planOrSpend({ usage: { windows: [] } }, lab, "openai/gpt"), null);

  assert.deepEqual([0.004, 0.01, 4.213, 99.99, 99.996, 128.4, 1203].map(dollars), ["<$0.01", "$0.01", "$4.21", "$99.99", "$100", "$128", "$1203"]);

  // Usage: spend shows on its account; only a provider with spend and no account listed gets a
  // row of its own, so none shows twice.
  assert.equal(spentOn(lab, "google"), 4.213);
  assert.equal(spentOn(lab, "mistral"), 0);
  assert.equal(spentOn(null, "google"), 0);
  assert.deepEqual(spendRows(lab, []), [{ provider: "google", label: "google · API key", value: "$4.21 this week" }]);
  assert.deepEqual(spendRows(lab, [{ provider: "google", name: "Google key", windows: [] }]), [], "the key's account carries it");
  assert.deepEqual(spendRows(lab, [], { provider: "google" }), [], "the current account carries it");
  assert.deepEqual(spendRows({}, []), []);
});
