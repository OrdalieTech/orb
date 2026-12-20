// Key glyphs as this platform types them. Browsers keep ⌘N / Ctrl+N for themselves, so Orb's web
// app binds Alt there; the label says so.
export const isMac =
  typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent || "");

export function modKey(k, browserReserved = false) {
  if (browserReserved) return isMac ? `⌥${k}` : `alt ${k}`;
  return isMac ? `⌘${k}` : `ctrl ${k}`;
}
