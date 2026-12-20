import test from "node:test";
import assert from "node:assert/strict";
import { clampView, FIT, fitSize, panBy, stepZoom, toggleAt, wheelFactor, zoomAt, zoomLabel } from "../src/lib/zoom.js";

const near = (a, b) => assert.ok(Math.abs(a - b) < 1e-9, `${a} ≈ ${b}`);
const box = { w: 1000, h: 800 };

test("an image fits inside the window less its inset, never above its own pixels", () => {
  assert.deepEqual(fitSize({ w: 2000, h: 1000 }, box, 24), { w: 952, h: 476 });
  assert.deepEqual(fitSize({ w: 1000, h: 4000 }, box, 0), { w: 200, h: 800 });
  assert.deepEqual(fitSize({ w: 300, h: 200 }, box, 24), { w: 300, h: 200 }, "small images stay at their size");
  assert.deepEqual(fitSize({ w: 0, h: 0 }, box, 24), { w: 0, h: 0 });
});

test("zooming keeps the point under the pointer still, between fit and 8x", () => {
  const fit = { w: 800, h: 600 };
  const p = { x: 200, y: -100 };
  const v = zoomAt(FIT, 2, p, fit, box);
  // The image point under p was (p - centre) / k = (200, -100); at 2x it is drawn at x + 2 * that.
  near(v.x + 2 * ((p.x - FIT.x) / FIT.k), p.x);
  near(v.y + 2 * ((p.y - FIT.y) / FIT.k), p.y);
  assert.equal(zoomAt(FIT, 20, p, fit, box).k, 8);
  assert.deepEqual(zoomAt(v, 0.2, p, fit, box), FIT, "out past fit lands on fit, centred");
});

test("panning stops at the image's edges, and a side smaller than the window stays centred", () => {
  const fit = { w: 800, h: 300 };
  const v = { k: 2, x: 0, y: 0 }; // 1600 x 600 in a 1000 x 800 window
  assert.deepEqual(panBy(v, 1000, 50, fit, box), { k: 2, x: 300, y: 0 });
  assert.deepEqual(panBy(v, -1000, 0, fit, box), { k: 2, x: -300, y: 0 });
  assert.deepEqual(clampView({ k: 4, x: 0, y: 900 }, fit, box), { k: 4, x: 0, y: 200 });
});

test("double click toggles fit and 2.5x there; keys step by 1.5x; the label shows only when zoomed", () => {
  const fit = { w: 800, h: 600 };
  const z = toggleAt(FIT, { x: 100, y: 50 }, fit, box);
  assert.equal(z.k, 2.5);
  near(z.x, 100 - 100 * 2.5);
  assert.deepEqual(toggleAt(z, { x: 0, y: 0 }, fit, box), FIT);
  assert.equal(stepZoom(FIT, 1, fit, box).k, 1.5);
  near(stepZoom(stepZoom(FIT, 1, fit, box), 1, fit, box).k, 2.25);
  assert.deepEqual(stepZoom(FIT, -1, fit, box), FIT);
  assert.equal(zoomLabel(1), "");
  assert.equal(zoomLabel(2.5), "250%");
  assert.ok(wheelFactor(-100) > 1 && wheelFactor(100) < 1, "wheel up zooms in");
  near(wheelFactor(-3, 1), wheelFactor(-99));
  near(wheelFactor(-4) * wheelFactor(4), 1);
});
