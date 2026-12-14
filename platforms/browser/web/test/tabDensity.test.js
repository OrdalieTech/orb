import test from "node:test";
import assert from "node:assert/strict";
import { splitTabMinimums } from "../src/lib/tabDensity.js";

test("long titles do not push out siblings or the split controls", () => {
  const chat = { kind: "chat", title: "名".repeat(500) };
  const tabs = [chat, { ...chat, ask: true }, { kind: "file", dirty: true }];
  const active = splitTabMinimums(tabs, true);
  assert.deepEqual(active.panes, [64, 92, 80]);
  assert.equal(active.group, 262);
  assert.equal(splitTabMinimums(tabs, false).group, active.group - 24);
  assert.deepEqual(splitTabMinimums(tabs.map(t => ({ ...t, title: "A" })), true), active);
});
