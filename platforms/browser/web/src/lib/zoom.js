// The image viewer's zoom (docs/DESIGN.md, Image viewer). A view is { k, x, y }: k the zoom over
// fit (1 to 8), x and y where the image's centre sits from the window's centre. Points are
// given from the window's centre too. Pure, so the arithmetic is tested without a browser.

export const MAX_ZOOM = 8;
export const DOUBLE_ZOOM = 2.5;
export const KEY_STEP = 1.5;
export const FIT = Object.freeze({ k: 1, x: 0, y: 0 });

// The image's size at fit: inside the window less `pad` all round, never above its own pixels.
export function fitSize(natural, box, pad = 0) {
  if (!(natural?.w > 0 && natural?.h > 0 && box?.w > 0 && box?.h > 0)) return { w: 0, h: 0 };
  const s = Math.min(1, Math.max(0, box.w - 2 * pad) / natural.w, Math.max(0, box.h - 2 * pad) / natural.h);
  return { w: natural.w * s, h: natural.h * s };
}

// Keeps the zoom between fit and 8×, and the image's edges from coming inside the window's: a
// side smaller than the window stays centred on it.
export function clampView(view, fit, box) {
  const k = Math.max(1, Math.min(MAX_ZOOM, view.k || 1));
  const mx = Math.max(0, (fit.w * k - box.w) / 2);
  const my = Math.max(0, (fit.h * k - box.h) / 2);
  const x = Math.max(-mx, Math.min(mx, view.x || 0));
  const y = Math.max(-my, Math.min(my, view.y || 0));
  return { k, x: x || 0, y: y || 0 };
}

// Zooms to `k` about point p, so what is under p stays there (as far as the edges allow).
export function zoomAt(view, k, p, fit, box) {
  const next = Math.max(1, Math.min(MAX_ZOOM, k));
  const r = next / view.k;
  return clampView({ k: next, x: p.x - (p.x - view.x) * r, y: p.y - (p.y - view.y) * r }, fit, box);
}

export function panBy(view, dx, dy, fit, box) {
  return clampView({ k: view.k, x: view.x + dx, y: view.y + dy }, fit, box);
}

// A double click or double tap: from fit to 2.5× about the point, and back to fit.
export function toggleAt(view, p, fit, box) {
  return view.k > 1.001 ? FIT : zoomAt(view, DOUBLE_ZOOM, p, fit, box);
}

// `+` and `-` step by 1.5× about the window's centre.
export function stepZoom(view, dir, fit, box) {
  return zoomAt(view, view.k * KEY_STEP ** dir, { x: 0, y: 0 }, fit, box);
}

// How much a wheel event zooms: a trackpad pinch (ctrl with the wheel in browsers) sends small
// deltas, a wheel notch about 100 pixels or 3 lines; up zooms in.
export function wheelFactor(deltaY, deltaMode = 0) {
  const px = deltaMode === 1 ? deltaY * 33 : deltaMode === 2 ? deltaY * 400 : deltaY;
  return Math.exp(-Math.max(-300, Math.min(300, px)) / 200);
}

// The zoom as it is shown, nothing at fit.
export function zoomLabel(k) {
  return k > 1.001 ? `${Math.round(k * 100)}%` : "";
}
