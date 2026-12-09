import test from "node:test";
import assert from "node:assert/strict";
import { createMockPeer } from "../src/lib/mock.js";
import {
  allowsEmptyLoginAnswer,
  createBottomPullController,
  filterAccountsByQuery,
  handleListKeydown,
  providerHasAccount,
  providerLabel,
} from "../src/lib/utils.js";

function makeKeyEvent(key, extra = {}) {
  let prevented = false;
  return {
    key,
    ctrlKey: false,
    altKey: false,
    shiftKey: false,
    ...extra,
    preventDefault() {
      prevented = true;
    },
    get defaultPrevented() {
      return prevented;
    },
  };
}

function wait(ms) {
  return new Promise(resolve => setTimeout(resolve, ms));
}

test("handleListKeydown navigates, wraps, supports Ctrl+N/P, selects on Enter, and closes on Escape", () => {
  let idx = 0;
  let closed = false;
  let selected = -1;

  const down = makeKeyEvent("ArrowDown");
  const r1 = handleListKeydown(down, {
    count: 3,
    index: idx,
    onIndex: n => (idx = n),
    onSelect: i => (selected = i),
    onClose: () => (closed = true),
  });
  assert.equal(r1.handled, true);
  assert.equal(idx, 1);
  assert.equal(down.defaultPrevented, true);

  // Ctrl+N advances when ctrlNP is true (default)
  const ctrlN = makeKeyEvent("n", { ctrlKey: true });
  handleListKeydown(ctrlN, { count: 3, index: idx, onIndex: n => (idx = n) });
  assert.equal(idx, 2);

  // Wraps around to 0
  handleListKeydown(makeKeyEvent("ArrowDown"), { count: 3, index: idx, onIndex: n => (idx = n) });
  assert.equal(idx, 0);

  // Ctrl+P wraps backward to 2
  handleListKeydown(makeKeyEvent("p", { ctrlKey: true }), { count: 3, index: idx, onIndex: n => (idx = n) });
  assert.equal(idx, 2);

  // Ctrl+N ignored when ctrlNP is false
  const ignored = makeKeyEvent("n", { ctrlKey: true });
  const rIgnored = handleListKeydown(ignored, { count: 3, index: idx, ctrlNP: false, onIndex: n => (idx = n) });
  assert.equal(rIgnored.handled, false);
  assert.equal(idx, 2);

  // Enter selects current index
  const enter = makeKeyEvent("Enter");
  handleListKeydown(enter, { count: 3, index: idx, onSelect: i => (selected = i) });
  assert.equal(selected, 2);
  assert.equal(enter.defaultPrevented, true);

  // Escape calls onClose
  const esc = makeKeyEvent("Escape");
  handleListKeydown(esc, { count: 3, index: idx, onClose: () => (closed = true) });
  assert.equal(closed, true);
  assert.equal(esc.defaultPrevented, true);
});

test("provider/account selectors and allowsEmptyLoginAnswer handle all shapes", () => {
  assert.equal(providerHasAccount({ methods: [{ auth: "oauth", account: true }] }), true);
  assert.equal(providerHasAccount({ methods: [{ auth: "api_key" }] }), false);
  assert.equal(providerHasAccount(null), false);

  assert.equal(providerLabel({ name: "Mistral", id: "mistral" }), "Mistral");
  assert.equal(providerLabel({ provider_name: "Anthropic (Claude)", provider: "anthropic" }), "Anthropic");
  assert.equal(providerLabel({ id: "google" }), "google");
  assert.equal(providerLabel(null, "fallback"), "fallback");

  const accounts = [
    { id: "1", name: "work@ordalie.com", provider: "anthropic", provider_name: "Anthropic (Claude)" },
    { id: "2", name: "personal", provider: "openai-codex", provider_name: "OpenAI Codex" },
  ];
  assert.equal(filterAccountsByQuery(accounts, "").length, 2);
  assert.deepEqual(filterAccountsByQuery(accounts, "claude").map(a => a.id), ["1"]);
  assert.deepEqual(filterAccountsByQuery(accounts, "personal").map(a => a.id), ["2"]);

  // allowsEmptyLoginAnswer: explicit allow_empty, blank-in-prompt, and secret exclusion
  assert.equal(allowsEmptyLoginAnswer({ allow_empty: true }), true);
  assert.equal(allowsEmptyLoginAnswer({ prompt: { allow_empty: true } }), true);
  assert.equal(allowsEmptyLoginAnswer({ prompt: { kind: "text", message: "Leave blank for github.com" } }), true);
  assert.equal(allowsEmptyLoginAnswer({ secret: true, prompt: { kind: "secret", message: "Leave blank" } }), false);
  assert.equal(allowsEmptyLoginAnswer({ prompt: { kind: "secret", message: "Enter API key" } }), false);
});

test("createMockPeer supports Mistral OAuth + API key, GitHub Copilot blank submit + code, Anthropic OAuth + multi-account switch, and cancel/error", async () => {
  globalThis.window ??= { location: { search: "" } };
  let lastState = null;
  const replies = new Map();
  const peer = createMockPeer({
    emit(raw) {
      const ev = JSON.parse(raw);
      if (ev.t === "state") lastState = ev;
      if (ev.t === "reply" && ev.id) replies.set(ev.id, ev);
    },
    rowCount: 12,
  });

  // 1. Mistral OAuth polling flow: starting -> browser (with instructions, no prompt) -> done
  peer.app(JSON.stringify({ do: "login", machine: "peer-1", provider: "mistral", auth: "oauth" }));
  assert.equal(lastState.login.state, "starting");
  await wait(90);
  assert.equal(lastState.login.state, "browser");
  assert.match(lastState.login.instructions, /Mistral/i);
  assert.match(lastState.login.url, /mistral\.ai/);
  assert.equal(lastState.login.prompt, null);
  await wait(340);
  assert.equal(lastState.login.state, "done");
  peer.app(JSON.stringify({ do: "login.cancel" }));
  assert.equal(lastState.login, undefined);

  // 2. Mistral API key flow: starting -> asking (secret) -> submit key -> done
  peer.app(JSON.stringify({ do: "login", machine: "peer-1", provider: "mistral", auth: "api_key" }));
  await wait(90);
  assert.equal(lastState.login.state, "asking");
  assert.equal(lastState.login.prompt.kind, "secret");
  peer.app(JSON.stringify({ do: "login.answer", text: "msk-test-key" }));
  assert.equal(lastState.login.state, "done");
  peer.app(JSON.stringify({ do: "login.cancel" }));

  // 3. GitHub Copilot: asking with allow_empty: true -> blank submit "" -> code -> done
  peer.app(JSON.stringify({ do: "login", machine: "peer-1", provider: "github-copilot", auth: "oauth" }));
  await wait(90);
  assert.equal(lastState.login.state, "asking");
  assert.equal(allowsEmptyLoginAnswer(lastState.login), true);
  peer.app(JSON.stringify({ do: "login.answer", text: "" }));
  assert.equal(lastState.login.state, "code");
  assert.equal(lastState.login.code, "ABCD-1234");
  assert.match(lastState.login.url, /github\.com\/login\/device/);
  await wait(260);
  assert.equal(lastState.login.state, "done");
  peer.app(JSON.stringify({ do: "login.cancel" }));

  // 4. Anthropic OAuth + error + success + multi-account switch
  peer.app(JSON.stringify({ do: "login", machine: "peer-1", provider: "anthropic", auth: "oauth" }));
  await wait(90);
  assert.equal(lastState.login.state, "browser");
  assert.ok(lastState.login.instructions);
  peer.app(JSON.stringify({ do: "login.answer", text: "fail-code" }));
  assert.equal(lastState.login.state, "failed");

  peer.app(JSON.stringify({ do: "login", machine: "peer-1", provider: "anthropic", auth: "oauth" }));
  await wait(90);
  peer.app(JSON.stringify({ do: "login.answer", text: "valid-auth-code" }));
  assert.equal(lastState.login.state, "done");
  peer.app(JSON.stringify({ do: "login.cancel" }));

  // Multi-account switch on Anthropic
  peer.app(JSON.stringify({ do: "accounts", id: "acc-before" }));
  const before = replies.get("acc-before").result.filter(a => a.provider === "anthropic");
  assert.equal(before.length, 2);
  assert.equal(before.find(a => a.active).id, "acc-1");

  peer.app(JSON.stringify({ do: "account", id: "acc-switch", provider: "anthropic", account: "acc-3" }));
  assert.equal(replies.get("acc-switch").result.ok, true);

  peer.app(JSON.stringify({ do: "accounts", id: "acc-after" }));
  const after = replies.get("acc-after").result.filter(a => a.provider === "anthropic");
  assert.equal(after.find(a => a.active).id, "acc-3");
});

test("createBottomPullController requires starting at bottom and honors deadzone + hysteresis", () => {
  const ctrl = createBottomPullController({ deadzone: 28, commit: 128 });

  // Starting NOT at bottom must never activate.
  ctrl.start({ x: 200, y: 600, atBottom: false, enabled: true });
  assert.equal(ctrl.move({ x: 200, y: 400 }).active, false);
  assert.equal(ctrl.release(), false);

  // Starting at bottom with horizontal swipe aborts cleanly.
  ctrl.start({ x: 200, y: 600, atBottom: true, enabled: true });
  assert.equal(ctrl.move({ x: 260, y: 580 }).active, false);
  assert.equal(ctrl.release(), false);

  // Starting at bottom: inside deadzone -> 0 progress; past deadzone -> shrinks; past commit -> detent + commit.
  ctrl.start({ x: 200, y: 600, atBottom: true, enabled: true });
  let r = ctrl.move({ x: 200, y: 580 }); // 20px pull (inside 28px deadzone)
  assert.equal(r.progress, 0);
  assert.equal(r.armed, false);

  r = ctrl.move({ x: 200, y: 510 }); // 90px pull
  assert.ok(r.progress > 0.3 && r.progress < 0.85);
  assert.equal(r.armed, false);

  r = ctrl.move({ x: 200, y: 465 }); // 135px pull -> crosses 128px detent
  assert.equal(r.armed, true);
  assert.equal(r.crossedDetent, true);

  // Pulling back down disarms via hysteresis.
  r = ctrl.move({ x: 200, y: 520 }); // 80px pull (< 128 * 0.86)
  assert.equal(r.armed, false);
  assert.equal(ctrl.release(), false);

  // Fresh pull past threshold commits cleanly on release.
  ctrl.start({ x: 200, y: 600, atBottom: true, enabled: true });
  assert.equal(ctrl.move({ x: 200, y: 450 }).armed, true);
  assert.equal(ctrl.release(), true);
});
