import test from "node:test";
import assert from "node:assert/strict";
import { computeTabLayout, smartTabLabel, splitTabMinimums } from "../src/lib/tabDensity.js";

test("splitTabMinimums tracks pane indicators and the active unsplit control", () => {
  const tabs = [
    { kind: "chat", ask: false, dirty: false },
    { kind: "file", ask: false, dirty: true },
    { kind: "chat", ask: true, dirty: false },
  ];
  const active = splitTabMinimums(tabs, true);
  assert.deepEqual(active.panes, [64, 80, 92]);
  assert.equal(active.group, 262);
  assert.equal(splitTabMinimums(tabs, false).group, active.group - 24);
  assert.deepEqual(splitTabMinimums(tabs.map(t => ({ ...t, title: "A" })), true), active);
});

test("smartTabLabel strips redundant leading verbs and shared sibling prefixes", () => {
  const siblings = [
    "Fix Mitosis sync reconnection backoff",
    "Fix Mitosis protocol compression",
    "Fix Mitosis peer catalog refresh",
    "CLI",
  ];
  assert.equal(smartTabLabel(siblings[0], siblings, true), "sync reconnection backoff");
  assert.equal(smartTabLabel(siblings[1], siblings, true), "protocol compression");
  assert.equal(smartTabLabel("CLI", siblings, true), "CLI");
  assert.equal(smartTabLabel(siblings[0], siblings, false), siblings[0]);
});

test("computeTabLayout keeps every tab readable and scrolls cleanly when crowded", () => {
  const tabs = Array.from({ length: 24 }, (_, i) => ({
    title: i === 0 ? "CLI" : i === 7 ? "iOS" : `Fix Mitosis task number ${i} long description`,
    active: i === 5,
    ask: i === 6,
    unread: i === 3 ? 2 : 0,
    kind: "chat",
    dirty: false,
  }));
  const layout = computeTabLayout(tabs, 1100, false);
  assert.ok(layout.items[5].w >= 156, `active tab should stay hero-sized, got ${layout.items[5].w}`);
  assert.ok(layout.items[4].w >= 88, `neighbor tab should stay readable, got ${layout.items[4].w}`);
  assert.ok(layout.items[20].w >= 68, `distant tab must keep readable word floor, got ${layout.items[20].w}`);
  assert.equal(layout.items[20].mode, "smart");
  assert.equal(layout.items[0].label, "CLI");
  assert.ok(layout.items[0].w < layout.items[20].w, "short tab should not waste space");
  const spacious = computeTabLayout(tabs.slice(0, 4), 1100, false);
  assert.ok(spacious.gap > layout.gap && spacious.items[0].padL > layout.items[0].padL, "spacious bars should relax padding and gap");
});

test("computeTabLayout keeps readable word labels on mobile and scrolls smoothly", () => {
  const tabs = Array.from({ length: 12 }, (_, i) => ({
    title: `Implement OAuth PKCE token worker ${i}`,
    active: i === 2,
    ask: i === 3,
    kind: "chat",
    dirty: false,
  }));
  const layout = computeTabLayout(tabs, 248, true);
  assert.ok(layout.items[2].w >= 120, `mobile active width ${layout.items[2].w}`);
  assert.ok(!layout.items[2].label.startsWith("Implement "), `mobile active label should trim verb: ${layout.items[2].label}`);
  assert.ok(layout.items[8].w >= 56, `mobile distant tab must stay readable, got ${layout.items[8].w}`);
  assert.equal(layout.items[8].mode, "smart");
});
