import test from "node:test";
import assert from "node:assert/strict";
import {
  createEdgeBack,
  createPinchOverviewController,
} from "../src/lib/utils.js";
import { createMockPeer } from "../src/lib/mock.js";

test("back is a swipe from the left edge only: mid-screen sideways swipes do nothing", () => {
  const back = createEdgeBack();
  // Mid-screen, however far and fast: not the gesture.
  back.start({ x: 200, y: 300, width: 390, now: 0 });
  assert.equal(back.move({ x: 380, y: 300, now: 40 }).locked, false);
  assert.deepEqual(back.end(), { back: false });
  // From the edge, the page follows the finger; past a third of the width it goes back.
  back.start({ x: 12, y: 300, width: 390, now: 0 });
  assert.equal(back.move({ x: 16, y: 301, now: 16 }).locked, false, "not yet a swipe");
  const m = back.move({ x: 80, y: 304, now: 200 });
  assert.equal(m.locked, true);
  assert.equal(m.dx, 68);
  back.move({ x: 160, y: 306, now: 700 });
  assert.deepEqual(back.end(), { back: true }, "past a third of 390");
  // Short of a third and slow: it settles back.
  back.start({ x: 4, y: 300, width: 390, now: 0 });
  back.move({ x: 40, y: 300, now: 300 });
  back.move({ x: 100, y: 300, now: 900 });
  assert.deepEqual(back.end(), { back: false });
  // The page never moves left of where it was.
  back.start({ x: 20, y: 300, width: 390, now: 0 });
  back.move({ x: 40, y: 300, now: 20 });
  assert.equal(back.move({ x: 5, y: 300, now: 60 }).dx, 0);
  back.cancel();
});

test("an edge swipe goes back on a flick, and a vertical scroll from the edge is left to the scroll", () => {
  const back = createEdgeBack();
  back.start({ x: 10, y: 300, width: 390, now: 0 });
  back.move({ x: 30, y: 300, now: 20 });
  back.move({ x: 70, y: 300, now: 40 }); // 2 px/ms, 60 px in
  assert.deepEqual(back.end(), { back: true });
  back.start({ x: 10, y: 300, width: 390, now: 0 });
  assert.equal(back.move({ x: 14, y: 340, now: 20 }).locked, false);
  assert.equal(back.move({ x: 200, y: 340, now: 60 }).locked, false, "rejected for the rest of the touch");
  assert.deepEqual(back.end(), { back: false });
  back.start({ x: 10, y: 300, width: 390, enabled: false });
  assert.equal(back.move({ x: 200, y: 300 }).locked, false);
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

test("createMockPeer seeds 50 conversations x 1000 rows; the view keeps its working set loaded", () => {
  globalThis.window ??= {};
  const events = [];
  const peer = createMockPeer({
    tabCount: 50,
    rowCount: 1000,
    emit: raw => events.push(JSON.parse(raw)),
  });

  peer.app(JSON.stringify({ do: "hello", budget: 6 }));
  const stateEv = events.find(e => e.t === "state");
  const homeEv = events.find(e => e.t === "home");
  assert.ok(stateEv, "expected initial state event");
  assert.equal(homeEv.entries.filter(e => /^t:tab-/.test(e.key)).length, 50);
  // The eight seen last and every working one: tab-live and every seventh bench tab.
  assert.equal(stateEv.tabs.length, 8 + 6);

  // A loaded one, and two the view unloaded, each hydrate 1,000 realistic rows once open.
  const sampleIds = [stateEv.tabs[0].id, "tab-bench-25", "tab-bench-49"];
  for (const id of sampleIds.slice(1)) peer.app(JSON.stringify({ do: "open", key: `t:${id}` }));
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
