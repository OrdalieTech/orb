import test from "node:test";
import assert from "node:assert/strict";
import { createOrderHold, heldOrder } from "../src/lib/orderHold.js";
import { slideTo } from "../src/lib/motion.js";

test("a held order drops what is gone and puts what is new at its end", () => {
  assert.deepEqual(heldOrder(["a", "b", "c"], ["c", "a", "b"]), ["a", "b", "c"]);
  assert.deepEqual(heldOrder(["a", "b", "c"], ["c", "a"]), ["a", "c"]);
  assert.deepEqual(heldOrder(["a", "b"], ["n", "b", "a", "m"]), ["a", "b", "n", "m"]);
});

test("an undone archive comes back to its old place at once, even while held", () => {
  assert.deepEqual(heldOrder(["a", "c"], ["n", "a", "b", "c"], new Map([["b", 1]])), ["a", "b", "c", "n"]);
  assert.deepEqual(heldOrder(["a"], ["a", "b"], new Map([["b", 9]])), ["a", "b"], "past the end it goes last");

  for (const opts of [{ quiet: 0, every: 0 }, {}]) {
    const list = createOrderHold(opts);
    list.order(["a", "b", "c", "d"], false, 0);
    // b is archived under the pointer (or finger), and the list closes up.
    assert.deepEqual(list.order(["a", "c", "d"], true, 10).keys, ["a", "c", "d"]);
    // Meanwhile n is new from elsewhere; undo brings b back: b at its place, n held at the end.
    assert.deepEqual(list.order(["n", "a", "b", "c", "d"], true, 20, "b").keys, ["a", "b", "c", "d", "n"]);
    // Without the undo a returning row waits at the end like any other.
    const other = createOrderHold(opts);
    other.order(["a", "b", "c"], false, 0);
    other.order(["a", "c"], true, 10);
    assert.deepEqual(other.order(["a", "b", "c"], true, 20).keys, ["a", "c", "b"]);
  }
});

test("touch: the order holds while a finger is down and for 1.5 s after the last touch", () => {
  const list = createOrderHold();
  assert.deepEqual(list.order(["a", "b", "c"], false, 0).keys, ["a", "b", "c"]);

  // A finger lands; c starts working and moves up in the view's order.
  list.touched(10_000);
  let r = list.order(["c", "a", "b"], true, 10_000);
  assert.deepEqual(r, { keys: ["a", "b", "c"], held: true, wait: 0 });
  r = list.order(["c", "a", "b"], true, 14_000);
  assert.deepEqual(r.keys, ["a", "b", "c"], "still down: still held");

  // It lifts at 14 s: the order holds 1.5 s more, then applies.
  list.touched(14_000);
  r = list.order(["c", "a", "b"], false, 14_000);
  assert.deepEqual(r, { keys: ["a", "b", "c"], held: true, wait: 1500 });
  r = list.order(["c", "a", "b"], false, 15_499);
  assert.equal(r.held, true);
  r = list.order(["c", "a", "b"], false, 15_500);
  assert.deepEqual(r, { keys: ["c", "a", "b"], held: false, wait: 0 });
});

test("touch: a scroll counts as a touch, and new order applies at most once every 2 s", () => {
  const list = createOrderHold();
  list.order(["a", "b", "c"], false, 0);
  assert.deepEqual(list.order(["b", "a", "c"], false, 5_000).keys, ["b", "a", "c"], "idle: applies");
  let r = list.order(["c", "b", "a"], false, 5_400);
  assert.deepEqual(r, { keys: ["b", "a", "c"], held: true, wait: 1600 }, "within 2 s of the last change");
  r = list.order(["c", "b", "a"], false, 7_000);
  assert.deepEqual(r.keys, ["c", "b", "a"]);

  list.touched(7_500); // scrolling
  r = list.order(["a", "c", "b"], false, 7_600);
  assert.deepEqual(r, { keys: ["c", "b", "a"], held: true, wait: 1400 });
  list.touched(8_500); // still scrolling
  assert.equal(list.order(["a", "c", "b"], false, 9_100).wait, 900);
  assert.deepEqual(list.order(["a", "c", "b"], false, 10_000).keys, ["a", "c", "b"]);
});

test("while held, a removed conversation leaves at once and a new one waits at the end", () => {
  const list = createOrderHold();
  list.order(["a", "b", "c"], false, 0);
  list.touched(1_000);
  let r = list.order(["c", "a"], true, 1_000);
  assert.deepEqual(r.keys, ["a", "c"], "b is gone at once; c stays where it was");
  r = list.order(["n", "c", "a"], true, 1_200);
  assert.deepEqual(r.keys, ["a", "c", "n"], "n joins at the end instead of jumping in");
  // Nothing moved but a removal: nothing is held, no wait.
  const quiet = createOrderHold();
  quiet.order(["a", "b", "c"], false, 0);
  assert.deepEqual(quiet.order(["a", "c"], true, 10), { keys: ["a", "c"], held: false, wait: 0 });
});

test("pointer: the order holds while the pointer is over the list and applies as it leaves", () => {
  const list = createOrderHold({ quiet: 0, every: 0 });
  list.order(["a", "b"], false, 0);
  assert.deepEqual(list.order(["b", "a"], true, 100).keys, ["a", "b"]);
  assert.deepEqual(list.order(["b", "a"], false, 101), { keys: ["b", "a"], held: false, wait: 0 });
  assert.deepEqual(list.order(["a", "b"], false, 102).keys, ["a", "b"], "no throttle without touch");
});

test("rows slide to their new place and are never stretched when their height changes", () => {
  const box = (top, height) => ({ left: 0, top, height, width: 240 });
  const move = slideTo(null, { from: box(100, 52), to: box(64, 34) }, { duration: () => 180 });
  assert.equal(move.duration, 180);
  assert.equal(move.css(0, 1), "transform: translate(0px, 36px)");
  assert.equal(move.css(1, 0), "transform: translate(0px, 0px)");
  assert.equal(slideTo(null, { from: box(64, 52), to: box(64, 34) }).duration, 0, "losing a line in place moves nothing");
  assert.equal(slideTo(null, { from: box(100, 34), to: box(64, 34) }, { duration: () => 0 }).duration, 0, "reduced motion");
});
