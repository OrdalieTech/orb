import test from "node:test";
import assert from "node:assert/strict";
import { bubbleRuns, bubbleSpace } from "../src/lib/bubbles.js";

const md = (k, type) => ({ k, kind: "md", block: { type } });

test("text blocks of one message share a bubble; a wide block ends it", () => {
  const rows = [
    { k: "u1", kind: "you", text: "Make it lock-free" },
    { k: "r1", kind: "run" },
    md("m1.0", "p"),
    md("m1.1", "li"),
    md("m1.2", "li"),
    md("m1.3", "code"),
    md("m1.4", "table"),
    md("m1.5", "p"),
    md("m1.6", "h"),
    md("m1.7", "quote"),
    md("m1.8", "image"),
    md("m1.9", "rule"),
    md("m1.10", "p"),
  ];
  assert.deepEqual(bubbleRuns(rows), ["", "", "first", "middle", "last", "", "", "first", "middle", "last", "", "", "single"]);
});

test("two messages of one answer get two bubbles, 4px apart; the space inside a bubble is its own", () => {
  const rows = [md("a.0", "p"), md("a.1", "p"), md("b.0", "p"), md("b.1", "li"), md("b.2", "li"), md("b.3", "code"), md("c.0", "p")];
  const runs = bubbleRuns(rows);
  assert.deepEqual(runs, ["first", "last", "first", "middle", "last", "", "single"]);
  assert.deepEqual(bubbleSpace(rows, runs, 1, 14), { gap: 0, inner: 8 });
  assert.deepEqual(bubbleSpace(rows, runs, 2, 14), { gap: 4, inner: 0 }, "a new message's bubble right under the last one");
  assert.deepEqual(bubbleSpace(rows, runs, 4, 14), { gap: 0, inner: 2 }, "list items sit closer");
  assert.deepEqual(bubbleSpace(rows, runs, 5, 14), { gap: 14, inner: 0 }, "a code block keeps the column's space");
  assert.deepEqual(bubbleSpace(rows, runs, 6, 14), { gap: 14, inner: 0 }, "after a wide block, the usual space");
  assert.deepEqual(bubbleRuns([]), []);
  assert.deepEqual(bubbleRuns([{ k: "x", kind: "peer" }, md("y", "p")]), ["", "single"]);
});
