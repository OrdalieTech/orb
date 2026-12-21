import test from "node:test";
import assert from "node:assert/strict";
import { actionEffect, blockText, messageActions, messageTarget, tableText } from "../src/lib/actions.js";

const rows = [
  { k: "y1", kind: "you", entry_id: "e1", text: "Make the bucket lock-free.\nKeep p99 under 0.5 ms." },
  { k: "r1", kind: "run" },
  { k: "a.0", kind: "md", block: { type: "p", spans: [{ t: "Packed the count into one word, so " }, { t: "tryConsume", c: true }, { t: " never locks." }] } },
  { k: "a.1", kind: "md", block: { type: "code", lang: "go", text: "func f() {}\n" } },
  { k: "a.2", kind: "md", block: { type: "table", rows: [[[], [{ t: "before" }], [{ t: "after" }]], [[{ t: "p99" }], [{ t: "4.82 ms" }], [{ t: "0.19 ms" }]]] } },
  { k: "a.3", kind: "md", block: { type: "p", spans: [{ t: "Want me to wire it in?" }] } },
];
const labels = (t, o) => messageActions(t, o).map(i => i.label);

test("each kind of message offers its own actions, Share where the platform shares, Select text on touch", () => {
  const you = messageTarget(rows, 0), answer = messageTarget(rows, 2), code = messageTarget(rows, 3), table = messageTarget(rows, 4);
  assert.deepEqual([you.kind, answer.kind, code.kind, table.kind], ["you", "answer", "code", "table"]);
  assert.deepEqual(labels(answer), ["Copy", "Copy whole answer", "Quote in reply"]);
  assert.deepEqual(labels(answer, { share: true }), ["Copy", "Copy whole answer", "Quote in reply", "Share…"]);
  assert.deepEqual(labels(you, { share: true }), ["Copy", "Edit and branch", "Copy into the composer", "Share…"]);
  assert.deepEqual(labels({ ...you, entry: "" }), ["Copy", "Copy into the composer"], "no entry, nothing to branch from");
  assert.deepEqual(labels(code, { share: true }), ["Copy code", "Share…"]);
  assert.deepEqual(labels(table), ["Copy table"]);
  assert.deepEqual(labels(answer, { touch: true }).at(-1), "Select text");
  assert.equal(messageTarget(rows, 1), null, "a work line holds no message");
});

test("copying takes the paragraph held, the whole answer as markdown, a code block, a table as tab-separated text", () => {
  const answer = messageTarget(rows, 2);
  assert.deepEqual(actionEffect("copy", answer), { clipboard: "Packed the count into one word, so tryConsume never locks." });
  const whole = actionEffect("copy-answer", answer).clipboard;
  assert.match(whole, /^Packed the count into one word, so `tryConsume` never locks\.\n\n```go\nfunc f\(\) \{\}\n```\n\n\|/);
  assert.match(whole, /Want me to wire it in\?$/);
  assert.deepEqual(actionEffect("copy-code", messageTarget(rows, 3)), { clipboard: "func f() {}\n" });
  assert.deepEqual(actionEffect("copy-table", messageTarget(rows, 4)), { clipboard: "\tbefore\tafter\np99\t4.82 ms\t0.19 ms" });
  assert.equal(tableText([[[{ t: "a\tb" }], [{ t: "multi\nline" }]]]), "a b\tmulti line", "cells never break the grid");
  assert.equal(blockText({ type: "h", spans: [{ t: "Title" }] }), "Title");
});

test("quoting and copying into the composer, editing, sharing and selecting say what the view does", () => {
  const you = messageTarget(rows, 0), answer = messageTarget(rows, 2);
  assert.deepEqual(actionEffect("quote", answer), { composer: "> Packed the count into one word, so tryConsume never locks.\n\n" });
  assert.deepEqual(actionEffect("to-composer", you), { composer: "Make the bucket lock-free.\nKeep p99 under 0.5 ms." });
  assert.deepEqual(actionEffect("copy", you), { clipboard: you.text });
  assert.deepEqual(actionEffect("edit", you), { edit: "e1" });
  assert.match(actionEffect("share", answer).share, /Want me to wire it in\?$/, "an answer shares whole");
  assert.deepEqual(actionEffect("share", you), { share: you.text });
  assert.deepEqual(actionEffect("select", answer), { select: "a.0" });
  assert.deepEqual(actionEffect("nope", answer), {});
});
