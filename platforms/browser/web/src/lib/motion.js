// Motion rules from docs/DESIGN.md. Frequent actions stay instant; openings animate once.

export const EASE_OUT = "cubic-bezier(0.23, 1, 0.32, 1)";
export const EASE_IN_OUT = "cubic-bezier(0.77, 0, 0.175, 1)";
export const EASE_DRAWER = "cubic-bezier(0.32, 0.72, 0, 1)";

const media = typeof window !== "undefined" && window.matchMedia
  ? window.matchMedia("(prefers-reduced-motion: reduce)")
  : null;

export function reduced() {
  return !!media?.matches;
}

// The frequency gate: an entrance that plays on the first opening of a session and never again,
// so a screen opened many times a day stops moving.
const seen = new Set();
export function firstThisSession(key) {
  if (seen.has(key)) return false;
  seen.add(key);
  try {
    if (sessionStorage.getItem(`orb.motion.${key}`)) return false;
    sessionStorage.setItem(`orb.motion.${key}`, "1");
  } catch {}
  return true;
}

export function resetMotionMemory() {
  seen.clear();
}

// cubic-bezier easing as a function for Svelte transitions.
function bezier(x1, y1, x2, y2) {
  const cx = 3 * x1, bx = 3 * (x2 - x1) - cx, ax = 1 - cx - bx;
  const cy = 3 * y1, by = 3 * (y2 - y1) - cy, ay = 1 - cy - by;
  const sx = t => ((ax * t + bx) * t + cx) * t;
  const sy = t => ((ay * t + by) * t + cy) * t;
  const dx = t => (3 * ax * t + 2 * bx) * t + cx;
  return x => {
    let t = x;
    for (let i = 0; i < 6; i++) {
      const e = sx(t) - x, d = dx(t);
      if (Math.abs(e) < 1e-5 || Math.abs(d) < 1e-6) break;
      t -= e / d;
    }
    return sy(Math.max(0, Math.min(1, t)));
  };
}
export const easeOut = bezier(0.23, 1, 0.32, 1);
export const easeInOut = bezier(0.77, 0, 0.175, 1);
export const easeDrawer = bezier(0.32, 0.72, 0, 1);
export const easeIn = bezier(0.55, 0, 1, 0.45);

// Svelte transitions that cut to the end under reduced motion.
export function fadeT(node, { duration = 150, delay = 0, easing = easeOut } = {}) {
  if (reduced()) return { duration: 0 };
  const o = +getComputedStyle(node).opacity;
  return { duration, delay, easing, css: t => `opacity: ${t * o}` };
}

// List rows slide to their new place (FLIP) without the stretch svelte's flip adds when a row
// changes height as it moves (a one-line row losing its second line).
export function slideTo(node, { from, to }, { duration = 180, easing = easeOut } = {}) {
  const dx = from.left - to.left;
  const dy = from.top - to.top;
  const ms = typeof duration === "function" ? duration(Math.hypot(dx, dy)) : duration;
  if ((!dx && !dy) || !ms) return { duration: 0 };
  return { duration: ms, easing, css: (t, u) => `transform: translate(${u * dx}px, ${u * dy}px)` };
}

// Menus and pickers: 160 ms in from their anchor (scale 0.98 and fade), 120 ms out.
export function menuT(node, { duration = 0, origin = "" } = {}, opts = {}) {
  if (reduced()) return { duration: 0 };
  if (origin) node.style.transformOrigin = origin;
  const ms = duration || (opts.direction === "out" ? 120 : 160);
  return { duration: ms, easing: easeOut, css: t => `opacity: ${t}; transform: scale(${0.98 + 0.02 * t})` };
}
