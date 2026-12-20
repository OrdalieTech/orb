// The New screen's route ("hop"): device, folder, model and reasoning as stops on one hairline
// that hops from ring to ring. Geometry follows the iOS RouteBar (platforms/apple Home.swift); units
// are CSS px.

export const CAPTION = 16;
export const LANE = 22;
export const RING = 14;
export const ORBIT = { w: 32, h: 13 };
/** What a hop leaves between its end and the ring (or the focus orbit) it reaches. */
const GAP = 3;
const MIN_GAP = 12;
const MIN_WIDTH = 56;
/** Who gives way when the stops overflow, by stop index: model, folder, device, reasoning. */
const SHRINK = [2, 1, 0, 3];

const sum = xs => xs.reduce((a, b) => a + b, 0);

/**
 * Places the stops across `width`: on an equal pitch while every natural width fits its share,
 * otherwise at their natural widths with the gaps sharing the rest equally (at least 12). When even
 * that overflows, the model, then the folder, the device and the reasoning give way, each down to
 * 56 at most, and the value is cut at its end. Returns each stop's left edge, width and centre.
 */
export function routeLayout(width, natural) {
  const n = natural.length;
  if (!n) return [];
  const pitch = width / n;
  if (natural.every(w => w <= pitch)) {
    return natural.map((w, i) => {
      const c = pitch * (i + 0.5);
      return { x: c - w / 2, w, c };
    });
  }
  const widths = [...natural];
  let over = sum(widths) + MIN_GAP * (n - 1) - width;
  for (const i of SHRINK) {
    if (i >= n || over <= 0) continue;
    const give = Math.min(over, Math.max(0, widths[i] - MIN_WIDTH));
    widths[i] -= give;
    over -= give;
  }
  const gap = n > 1 ? Math.max(MIN_GAP, (width - sum(widths)) / (n - 1)) : 0;
  let x = 0;
  return widths.map(w => {
    const stop = { x, w, c: x + w / 2 };
    x += w + gap;
    return stop;
  });
}

/** How high a hop rises over the length it draws: 5%, kept between 4 and 8. */
export function hopHeight(span) {
  return Math.min(8, Math.max(4, span * 0.05));
}

const r2 = v => Math.round(v * 100) / 100;

/**
 * The hops between ring centres as SVG path data on the lane's centre line, each a quadratic curve
 * whose control point sits 2h above its midpoint so it peaks h above the line, and each stopping 3
 * short of its rings, or of the orbit around the focused stop. A hop with no room left is "".
 */
export function hopPaths(centers, focus = -1, y = LANE / 2) {
  const clear = i => (i === focus ? ORBIT.w : RING) / 2 + GAP;
  const paths = [];
  for (let i = 0; i + 1 < centers.length; i++) {
    const x0 = centers[i] + clear(i);
    const x1 = centers[i + 1] - clear(i + 1);
    paths.push(x1 > x0 ? `M${r2(x0)} ${y}Q${r2((x0 + x1) / 2)} ${r2(y - 2 * hopHeight(x1 - x0))} ${r2(x1)} ${y}` : "");
  }
  return paths;
}

/**
 * The reasoning encoder's needle, in degrees clockwise from +x with y down: 135 (7:30) at the
 * lowest level through 405 (4:30) at the highest, sweeping over the top. Null when the level is
 * unknown or the default, which draw no needle.
 */
export function needleAngle(level, levels) {
  const i = level && level !== "default" ? (levels || []).indexOf(level) : -1;
  if (i < 0) return null;
  return 135 + 270 * (levels.length > 1 ? i / (levels.length - 1) : 1);
}
