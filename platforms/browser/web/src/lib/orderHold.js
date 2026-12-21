// Lists ordered by activity hold their order while someone is about to tap them (docs/DESIGN.md,
// Motion, "Sidebar order"). The view keeps serving the true order; the hold is the app's.

/**
 * The order shown while holding: `shown` as it was, without the keys that are gone, and the new
 * ones after it, in the order the view gives them. `back` (key -> index) puts a row the user
 * brought back (an undone archive) at its old place at once (docs/DESIGN.md, Row actions).
 */
export function heldOrder(shown, next, back = new Map()) {
  const live = new Set(next);
  const kept = shown.filter(k => live.has(k));
  for (const [k, at] of [...back].sort((a, b) => a[1] - b[1])) {
    if (live.has(k) && !kept.includes(k)) kept.splice(Math.min(at, kept.length), 0, k);
  }
  const known = new Set(kept);
  return [...kept, ...next.filter(k => !known.has(k))];
}

const same = (a, b) => a.length === b.length && a.every((k, i) => k === b[i]);

/** Touch is the main input here: the touch timings apply. */
export function touchFirst() {
  return typeof matchMedia !== "undefined" && matchMedia("(pointer: coarse)").matches;
}

/**
 * A list's order over time. order() gives the keys to show and how many ms to wait before asking
 * again (0: nothing pending). While `holding` (a finger down, the pointer over the list, focus in
 * it, a search) the order holds; touched() starts the quiet time again (a touch, a scroll). Once
 * free, the true order applies `quiet` ms after the last touch and at most once every `every` ms.
 * Pointer lists use { quiet: 0, every: 0 }: the order applies as soon as the pointer leaves.
 */
export function createOrderHold({ quiet = 1500, every = 2000 } = {}) {
  let shown = null;
  let lastTouch = -Infinity;
  let lastApply = -Infinity;
  // Where the rows that left last stood, so an undo can put one back.
  const left = new Map();
  const remember = keys => {
    const live = new Set(keys);
    shown?.forEach((k, i) => {
      if (live.has(k)) return;
      left.delete(k);
      left.set(k, i);
      if (left.size > 20) left.delete(left.keys().next().value);
    });
  };
  return {
    touched(now) {
      lastTouch = now;
    },
    // restored: the key of a row the user just brought back, placed where it stood.
    order(keys, holding, now, restored = "") {
      const held = shown ? heldOrder(shown, keys, left.has(restored) ? new Map([[restored, left.get(restored)]]) : undefined) : keys;
      remember(keys);
      if (same(held, keys)) {
        shown = keys;
        return { keys, held: false, wait: 0 };
      }
      const due = Math.max(lastTouch + quiet, lastApply + every);
      if (!holding && now >= due) {
        shown = keys;
        lastApply = now;
        return { keys, held: false, wait: 0 };
      }
      shown = held;
      return { keys: held, held: true, wait: holding ? 0 : due - now };
    },
  };
}
