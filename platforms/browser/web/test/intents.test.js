import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { HOME_COMMANDS, invitationCode, mcpToggle } from "../src/lib/utils.js";

// The view the page talks to (mitosis/view): its intent fields and the commands it answers with a screen.
const view = readFileSync(new URL("../../../../mitosis/view/view.go", import.meta.url), "utf8");
const intentFields = new Set(
  [...view.slice(view.indexOf("type intent struct"), view.indexOf("\n}\n", view.indexOf("type intent struct"))).matchAll(/json:"([^",]+)/g)].map(m => m[1]),
);
const navigation = view.slice(view.indexOf("func navigation("), view.indexOf("\n}\n", view.indexOf("func navigation(")));
const navCommands = [...navigation.matchAll(/^\s*case (.+):$/gm)].flatMap(m => [...m[1].matchAll(/"([^"]+)"/g)].map(q => q[1]));

test("mcpToggle sends the wanted state in `on`, the field the view's mcp.toggle reads", () => {
  assert.deepEqual(mcpToggle("peer-1", { name: "notion", enabled: true }), { machine: "peer-1", name: "notion", on: false });
  assert.deepEqual(mcpToggle("peer-1", { name: "linear", enabled: false }), { machine: "peer-1", name: "linear", on: true });
  for (const key of Object.keys(mcpToggle("p", { name: "x", enabled: true }))) {
    assert.ok(intentFields.has(key), `mitosis/view intent has no "${key}" field`);
  }
});

test("invitationCode reads the {code, expires} invitation the view's state holds", () => {
  const now = Date.parse("2026-11-29T12:00:00Z");
  const code = "orb-mitosis:v1:abc";
  assert.equal(invitationCode({ code, expires: now / 1000 + 600 }, now), code);
  assert.equal(invitationCode({ code, expires: now / 1000 - 1 }, now), "", "a lapsed invitation is minted again");
  assert.equal(invitationCode({ code }, now), code);
  assert.equal(invitationCode(null, now), "");
  assert.equal(invitationCode(undefined, now), "");
});

test("Home sends every command the view answers with a screen, /mcp included", () => {
  assert.ok(navCommands.includes("mcp"), "navigation() in mitosis/view/view.go lists mcp");
  for (const name of navCommands) {
    assert.ok(HOME_COMMANDS.has(name), `/${name} on Home must reach the view, not start a session`);
  }
  assert.ok(HOME_COMMANDS.has("new"));
});
