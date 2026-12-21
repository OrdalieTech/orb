// The app's badge (docs/DESIGN.md, Finished answers): how many conversations wait for you, on the
// installed app's icon where the Badging API exists, and as a dot in `active` ink on the favicon.
let link = null;
let plain = "";
const dotted = new Map(); // ink -> data URL
let want = false;

function drawDot(ink) {
  const img = new Image();
  img.onload = () => {
    const c = document.createElement("canvas");
    c.width = c.height = 64;
    const g = c.getContext("2d");
    g.drawImage(img, 0, 0, 64, 64);
    // A ring cut out around the dot keeps it apart from the mark.
    g.globalCompositeOperation = "destination-out";
    g.beginPath();
    g.arc(50, 14, 17, 0, 2 * Math.PI);
    g.fill();
    g.globalCompositeOperation = "source-over";
    g.fillStyle = ink;
    g.beginPath();
    g.arc(50, 14, 13, 0, 2 * Math.PI);
    g.fill();
    dotted.set(ink, c.toDataURL("image/png"));
    if (want) link.href = dotted.get(ink);
  };
  img.src = plain;
}

export function showBadge(count) {
  if (typeof document === "undefined") return;
  if (typeof navigator !== "undefined" && navigator.setAppBadge) {
    (count > 0 ? navigator.setAppBadge(count) : navigator.clearAppBadge()).catch(() => {});
  }
  link ||= document.querySelector('link[rel="icon"]');
  if (!link) return;
  plain ||= link.href;
  want = count > 0;
  if (!want) {
    link.href = plain;
    return;
  }
  const ink = getComputedStyle(document.documentElement).getPropertyValue("--active").trim() || "#0F6B5C";
  if (dotted.has(ink)) link.href = dotted.get(ink);
  else drawDot(ink);
}
