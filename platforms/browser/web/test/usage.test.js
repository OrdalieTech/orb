import { test } from "node:test";
import assert from "node:assert/strict";
import { nameParts, shareStep, usageAccounts, usageNote } from "../src/lib/conversation.js";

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
