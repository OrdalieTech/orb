import test from "node:test";
import assert from "node:assert/strict";
import {
  createMobilePagerController,
  createPinchOverviewController,
} from "../src/lib/utils.js";
import { createMockPeer } from "../src/lib/mock.js";

test("createMobilePagerController locks horizontally, rejects vertical scroll, and rubber-bands at edges", () => {
  const pager = createMobilePagerController();

  // Vertical scroll rejects pager for the rest of the gesture.
  pager.start({ x: 200, y: 300, width: 400, canPrev: true, canNext: true, enabled: true, now: 0 });
  const v = pager.move({ x: 204, y: 270, now: 16 });
  assert.equal(v.active, false);
  assert.equal(v.locked, false);
  const afterReject = pager.move({ x: 60, y: 270, now: 32 });
  assert.equal(afterReject.active, false);
  assert.deepEqual(pager.end(), { committed: false, dir: 0 });

  pager.start({ x: 200, y: 300, canNext: true });
  assert.equal(pager.move({ x: 183, y: 290 }).active, false);
  assert.equal(pager.move({ x: 180, y: 265 }).active, false);
  assert.equal(pager.end().committed, false);

  // Horizontal swipe beyond 28% width commits to next (+1).
  pager.start({ x: 300, y: 300, width: 400, canPrev: true, canNext: true, enabled: true, now: 100 });
  const m1 = pager.move({ x: 280, y: 302, now: 120 });
  assert.equal(m1.locked, true);
  assert.equal(m1.dx, -20);
  const m2 = pager.move({ x: 170, y: 304, now: 220 }); // dx = -130 (> 112px = 28% of 400)
  assert.equal(m2.active, true);
  assert.equal(m2.dx, -130);
  assert.deepEqual(pager.end(), { committed: true, dir: 1 });

  // Edge rubber-band (0.22x) when canPrev is false does not commit.
  pager.start({ x: 100, y: 300, width: 400, canPrev: false, canNext: true, enabled: true, now: 300 });
  const edge = pager.move({ x: 200, y: 302, now: 320 });
  assert.equal(edge.locked, true);
  assert.ok(Math.abs(edge.dx - 22) < 0.01);
  assert.deepEqual(pager.end(), { committed: false, dir: 0 });
});

test("createMobilePagerController commits quick flick (>= 0.45 px/ms & >= 24px) even below 28% width", () => {
  const pager = createMobilePagerController();
  pager.start({ x: 200, y: 300, width: 400, canPrev: true, canNext: true, enabled: true, now: 0 });
  pager.move({ x: 215, y: 300, now: 10 }); // locks
  pager.move({ x: 245, y: 300, now: 30 }); // +30px in 20ms = 1.5 px/ms, total dx = +45px (< 112px)
  assert.deepEqual(pager.end(), { committed: true, dir: -1 });
});

test("createPinchOverviewController shrinks workspace on inward pinch, fires 42% detent, and auto-commits at 85%", () => {
  const pinch = createPinchOverviewController();

  // Enter Overview: inward pinch
  pinch.start({ dist: 300, mode: "enter", enabled: true });
  assert.equal(pinch.isActive(), true);

  // Small pinch: below 42% detent
  const r1 = pinch.move({ dist: 270 });
  assert.equal(r1.active, true);
  assert.equal(r1.armed, false);
  assert.equal(r1.crossedDetent, false);
  assert.ok(r1.scale < 1 && r1.scale > 0.78);
  assert.ok(r1.radius > 0 && r1.radius < 20);

  // Cross 42% detent
  const r2 = pinch.move({ dist: 230 });
  assert.equal(r2.armed, true);
  assert.equal(r2.crossedDetent, true);
  assert.equal(r2.autoCommitted, false);

  // Release while armed commits enter
  assert.deepEqual(pinch.end(), { committed: true, mode: "enter" });

  // Auto-commit mid-gesture at >= 85%
  pinch.start({ dist: 300, mode: "enter", enabled: true });
  const rAuto = pinch.move({ dist: 170 }); // progress ~ 1.0
  assert.equal(rAuto.autoCommitted, true);
  assert.equal(rAuto.scale, 0.78);
  assert.equal(rAuto.radius, 20);
  assert.equal(pinch.isActive(), false);
  // Subsequent end() does not double-commit
  assert.deepEqual(pinch.end(), { committed: false, mode: "enter" });

  // Exit Overview: outward pinch
  pinch.start({ dist: 160, mode: "exit", enabled: true });
  const out = pinch.move({ dist: 220 });
  assert.equal(out.armed, true);
  assert.equal(out.crossedDetent, true);
  assert.deepEqual(pinch.end(), { committed: true, mode: "exit" });
});

test("createMockPeer seeds 50 tabs x 1000 rows for high-volume benchmark mode", () => {
  globalThis.window ??= {};
  const events = [];
  const peer = createMockPeer({
    tabCount: 50,
    rowCount: 1000,
    emit: raw => events.push(JSON.parse(raw)),
  });

  peer.app(JSON.stringify({ do: "hello", budget: 6 }));
  const stateEv = events.find(e => e.t === "state");
  assert.ok(stateEv, "expected initial state event");
  assert.equal(stateEv.tabs.length, 50);

  // Verify first, middle, and last tabs each hydrate 1,000 realistic rows on show.
  const sampleIds = [stateEv.tabs[0].id, stateEv.tabs[24].id, stateEv.tabs[49].id];
  peer.app(JSON.stringify({ do: "show", tabs: sampleIds }));

  for (const id of sampleIds) {
    const rowsEv = events.find(e => e.t === "rows" && e.tab === id);
    assert.ok(rowsEv, `expected rows event for ${id}`);
    assert.equal(rowsEv.rows.length, 1000);
    assert.equal(rowsEv.rows[0].kind, "you");
    assert.equal(rowsEv.rows[1].kind, "run");
    assert.equal(rowsEv.rows[4].kind, "md");
    assert.equal(rowsEv.rows[4].block.type, "code");
  }
});
