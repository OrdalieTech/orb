import test from "node:test";
import assert from "node:assert/strict";
import { hopHeight, hopPaths, needleAngle, routeLayout } from "../src/lib/route.js";

const widths = layout => layout.map(s => s.w);
const gaps = layout => layout.slice(1).map((s, i) => s.x - (layout[i].x + layout[i].w));

test("route stops sit on an equal pitch while every natural width fits its share", () => {
  const layout = routeLayout(600, [80, 60, 110, 70]);
  assert.deepEqual(layout.map(s => s.c), [75, 225, 375, 525]);
  assert.deepEqual(widths(layout), [80, 60, 110, 70]);
  assert.deepEqual(layout.map(s => s.x), [35, 195, 320, 490]);
  // Exactly the share still counts as fitting.
  assert.deepEqual(routeLayout(400, [100, 40, 100, 40]).map(s => s.c), [50, 150, 250, 350]);
});

test("route stops take their natural widths when one exceeds its share, gaps equal and at least 12", () => {
  const layout = routeLayout(358, [86, 56, 120, 54]);
  assert.deepEqual(widths(layout), [86, 56, 120, 54]);
  assert.deepEqual(gaps(layout), [14, 14, 14]);
  assert.equal(layout[0].x, 0);
  assert.equal(layout[3].x + layout[3].w, 358);
  assert.deepEqual(layout.map(s => s.c), [43, 128, 230, 331]);

  // Gaps of exactly 12 leave every value whole.
  const tight = routeLayout(352, [90, 70, 120, 36]);
  assert.deepEqual(widths(tight), [90, 70, 120, 36]);
  assert.deepEqual(gaps(tight), [12, 12, 12]);
});

test("route overflow shrinks the model first, then the folder, the device and the reasoning, to 56", () => {
  // 86 over: the model gives 74 (down to 56), the folder the last 12.
  const some = routeLayout(300, [90, 70, 130, 60]);
  assert.deepEqual(widths(some), [90, 58, 56, 60]);
  assert.deepEqual(gaps(some), [12, 12, 12]);

  // A small overflow only costs the model.
  assert.deepEqual(widths(routeLayout(368, [90, 70, 130, 60])), [90, 70, 112, 60]);

  // Then the device gives way before the reasoning.
  assert.deepEqual(widths(routeLayout(290, [100, 56, 56, 70])), [72, 56, 56, 70]);
  assert.deepEqual(widths(routeLayout(270, [100, 56, 56, 70])), [56, 56, 56, 66]);

  // Nothing goes under 56 and the gaps stay 12, even if the bar then overflows.
  const all = routeLayout(240, [100, 80, 140, 70]);
  assert.deepEqual(widths(all), [56, 56, 56, 56]);
  assert.deepEqual(gaps(all), [12, 12, 12]);

  // Already narrow stops never grow, and with no reasoning stop the order skips it.
  assert.deepEqual(widths(routeLayout(150, [50, 120, 140])), [50, 56, 56]);
});

test("route hops rise 5% of their drawn length, between 4 and 8", () => {
  assert.equal(hopHeight(40), 4);
  assert.equal(hopHeight(120), 6);
  assert.equal(hopHeight(400), 8);
});

test("route hops stop 3 short of each ring, and of the orbit around the focused stop", () => {
  assert.deepEqual(hopPaths([75, 225]), ["M85 11Q150 -2 215 11"]);
  assert.deepEqual(hopPaths([75, 225], 1), ["M85 11Q145.5 -1.1 206 11"]);
  assert.deepEqual(hopPaths([75, 225, 375], 1), ["M85 11Q145.5 -1.1 206 11", "M244 11Q304.5 -1.1 365 11"]);
  // No room between the rings: no hop.
  assert.deepEqual(hopPaths([0, 15]), [""]);
});

test("route reasoning needle sweeps 270 degrees from 7:30 to 4:30, none for default or unknown", () => {
  const levels = ["off", "low", "medium", "high"];
  assert.equal(needleAngle("off", levels), 135);
  assert.equal(needleAngle("low", levels), 225);
  assert.equal(needleAngle("high", levels), 405);
  assert.equal(needleAngle("max", ["low", "medium", "high", "max"]), 405);
  assert.equal(needleAngle("only", ["only"]), 405);
  assert.equal(needleAngle("default", levels), null);
  assert.equal(needleAngle("", levels), null);
  assert.equal(needleAngle("xhigh", levels), null);
});
