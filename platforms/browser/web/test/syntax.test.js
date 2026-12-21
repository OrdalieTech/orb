import test from "node:test";
import assert from "node:assert/strict";
import { highlight, syntaxLang } from "../src/lib/syntax.js";
import { rowDevice, rowSaid } from "../src/lib/instrument.js";

const runs = (code, lang) => highlight(code, lang).filter(r => r.c).map(r => `${r.c}:${r.t}`);

test("code blocks colour keywords, strings, comments and called names, and keep the text", () => {
  const go = "func (b *Bucket) tryConsume(now int64) bool {\n\treturn b.state.Load() // fast\n}";
  assert.equal(highlight(go, "go").map(r => r.t).join(""), go);
  assert.deepEqual(runs(go, "go"), ["kw:func", "fn:tryConsume", "kw:int64", "kw:bool", "kw:return", "fn:Load", "com:// fast"]);
  assert.deepEqual(runs("x = 'a # b'  # note", "python"), ["str:'a # b'", "com:# note"]);
  assert.deepEqual(runs("SELECT id FROM t -- all", "sql"), ["kw:SELECT", "kw:FROM", "com:-- all"]);
});

test("unknown languages and huge blocks stay plain", () => {
  assert.equal(syntaxLang("brainfuck"), "");
  assert.equal(syntaxLang("TSX"), "ts");
  assert.deepEqual(highlight("func x()", "text"), [{ t: "func x()", c: "" }]);
  const big = "func f() {}\n".repeat(3000);
  assert.equal(highlight(big, "go").length, 1);
});

test("a sidebar row says the question, the step or the failure after its device, else nothing", () => {
  assert.equal(rowSaid("asking", "Run the migration on staging now?"), "Run the migration on staging now?");
  assert.equal(rowSaid("working", "running go test -race ./internal/payments"), "running go test -race ./internal/payments");
  assert.equal(rowSaid("failed", "jq exited 5"), "Failed: jq exited 5");
  assert.equal(rowSaid("failed", ""), "Failed");
  assert.equal(rowSaid("done", "p99 4.82 ms → 0.19 ms"), "");
  assert.equal(rowSaid("idle", ""), "");

  // A one-line row names another device before its age, never this one.
  assert.equal(rowDevice({ where: "MacBook Pro" }, { self: false, name: "mac" }), "MacBook Pro");
  assert.equal(rowDevice({ where: "this computer" }, { self: true, name: "lab-3" }), "");
  assert.equal(rowDevice({}, { self: false, name: "lab-3" }), "lab-3");
  assert.equal(rowDevice({ where: "prod-eu" }, null), "prod-eu", "a device Home doesn't list yet");
  assert.equal(rowDevice({}, null), "");
});

test("held popovers close on Escape first, last opened first", async () => {
  const { holdEscape, closeHeld } = await import("../src/lib/overlay.js");
  const closed = [];
  const a = holdEscape(() => closed.push("a"));
  holdEscape(() => closed.push("b"));
  assert.equal(closeHeld(), true);
  a();
  assert.equal(closeHeld(), false);
  assert.deepEqual(closed, ["b"]);
});
