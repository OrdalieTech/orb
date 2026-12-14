#!/usr/bin/env node
// Programmatic screenshot compositor using Apple's official transparent Product Bezel PNGs
// (iPhone 18 Pro Max, iPhone Duo outer & inner, iPad Pro M5 13", MacBook Pro M5 16") fetched into
// .tools/apple-bezels/raw/ by scripts/screenshots/fetch-bezels.sh.
//
// Usage: node scripts/screenshots/frame.mjs <screenshots-dir>
import { spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, "../..");
const bezelsRoot = path.join(repoRoot, ".tools/apple-bezels/raw");
const rootDir = path.resolve(process.argv[2] || "dist/screenshots");
const framedDir = path.join(rootDir, "framed");
fs.mkdirSync(framedDir, { recursive: true });

function findChrome() {
  const candidates = [
    process.env.CHROME_PATH,
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
    "/Applications/Chromium.app/Contents/MacOS/Chromium",
    "/Applications/Helium.app/Contents/MacOS/Helium",
    "/Applications/Brave Browser.app/Contents/Brave Browser",
    "/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
    "/usr/bin/google-chrome",
    "/usr/bin/chromium",
    "/usr/bin/chromium-browser",
  ].filter(Boolean);
  for (const p of candidates) if (fs.existsSync(p)) return p;
  throw new Error("No Chromium/Chrome binary found for framing (set CHROME_PATH).");
}

// Measured exact pixel geometry of Apple's official transparent Product Bezel PNGs.
const BEZELS = {
  "iphone-6.9": {
    dark:  "iphone18/iPhone 18 Pro Max - Black - Portrait.png",
    light: "iphone18/iPhone 18 Pro Max - Silver - Portrait.png",
    w: 1470, h: 3000, x: 75, y: 66, sw: 1320, sh: 2868, clipRadiusPct: 12,
    outW: 1320, outH: 2868,
    eyebrowPx: 26, titlePx: 72, subPx: 40,
    padTop: 112, padSide: 88, padBot: 86, gap: 56, portrait: true,
  },
  "ipad-13": {
    dark:  "ipadpro/iPad Pro (M5) 13\" - Space Black - Portrait.png",
    light: "ipadpro/iPad Pro (M5) 13\" - Silver - Portrait.png",
    w: 2300, h: 3000, x: 118, y: 124, sw: 2064, sh: 2752, clipRadiusPct: 3.5,
    outW: 2064, outH: 2752,
    eyebrowPx: 28, titlePx: 86, subPx: 42,
    padTop: 108, padSide: 116, padBot: 86, gap: 54, portrait: true,
  },
  "iphone-duo-outer": {
    dark:  "duo/iPhone Duo - Night Sky - Outer Closed Portrait.png",
    light: "duo/iPhone Duo - Star White - Outer Closed Portrait.png",
    w: 1574, h: 2194, x: 88, y: 80, sw: 1398, sh: 2034, clipRadiusPct: 3,
    outW: 1620, outH: 2320,
    eyebrowPx: 24, titlePx: 70, subPx: 35,
    padTop: 94, padSide: 102, padBot: 76, gap: 48, portrait: true,
  },
  "iphone-duo-inner": {
    dark:  "duo/iPhone Duo - Night Sky - Inner Open Landscape.png",
    light: "duo/iPhone Duo - Star White - Inner Open Landscape.png",
    w: 3093, h: 2247, x: 120, y: 120, sw: 2853, sh: 2007, clipRadiusPct: 4.5,
    outW: 2880, outH: 2160,
    eyebrowPx: 26, titlePx: 74, subPx: 36,
    padTop: 88, padSide: 128, padBot: 76, gap: 46, portrait: false,
  },
  "desktop": {
    dark:  "macbookpro/MacBook Pro M5 16-inch Space Black.png",
    light: "macbookpro/MacBook Pro M5 16-inch Silver.png",
    w: 4260, h: 2840, x: 402, y: 303, sw: 3456, sh: 2234, clipRadiusPct: 1.5,
    outW: 2880, outH: 2020,
    eyebrowPx: 25, titlePx: 74, subPx: 36,
    padTop: 84, padSide: 128, padBot: 68, gap: 40, portrait: false, isMac: true,
  },
  "web": {
    dark:  "macbookpro/MacBook Pro M5 16-inch Space Black.png",
    light: "macbookpro/MacBook Pro M5 16-inch Silver.png",
    w: 4260, h: 2840, x: 402, y: 303, sw: 3456, sh: 2234, clipRadiusPct: 1.5,
    outW: 2880, outH: 2020,
    eyebrowPx: 25, titlePx: 74, subPx: 36,
    padTop: 84, padSide: 128, padBot: 68, gap: 40, portrait: false, isMac: true,
  },
};

// Direct, plain-spoken copy + distinct editorial layouts per card.
// Always uses a contrasting backdrop (light mineral stone for dark app; deep nocturnal slate for
// light app) so the hardware and UI never blend into the canvas background.
const SCENES = {
  chat: {
    eyebrow: "iPhone · iPad · Android · Mac · Linux · Web",
    title: "Native on every platform",
    sub: "Real native apps on every device — fast, local, and never a web wrapper.",
    layout: "hero-left",
    // Dark app -> warm alabaster stone; Light app -> deep graphite slate
    bgForDarkApp:  "radial-gradient(125% 90% at 15% 0%, #F7F3EA 0%, #EBE4D6 56%, #DDD4C3 100%)",
    bgForLightApp: "radial-gradient(125% 90% at 15% 0%, #24282E 0%, #15181C 56%, #0B0D10 100%)",
  },
  model: {
    eyebrow: "Bring your own subscriptions",
    title: "Use every plan you pay for",
    sub: "Claude, ChatGPT, Gemini, Copilot, local models, or API keys — no extra Orb plan.",
    layout: "bottom-left",
    bgForDarkApp:  "radial-gradient(125% 90% at 85% 0%, #EEF2F5 0%, #DFE6EC 56%, #CFD9E2 100%)",
    bgForLightApp: "radial-gradient(125% 90% at 85% 0%, #1E2530 0%, #11161E 56%, #080B10 100%)",
  },
  home: {
    eyebrow: "Direct encrypted peer-to-peer",
    title: "Truly decentralized",
    sub: "Your phone, laptop, and servers talk directly. No central server ever sees your code or keys.",
    layout: "center-top",
    bgForDarkApp:  "radial-gradient(125% 90% at 50% 0%, #EDF2EC 0%, #DDE6DC 56%, #CCD8CA 100%)",
    bgForLightApp: "radial-gradient(125% 90% at 50% 0%, #1D2722 0%, #111714 56%, #080C0A 100%)",
  },
  terminal: {
    eyebrow: "Built-in Linux & remote shells",
    title: "A real Linux shell in your pocket",
    sub: "Run Alpine Linux right on iPhone, or attach straight into your Mac and servers.",
    layout: "bleed-bottom",
    bgForDarkApp:  "radial-gradient(125% 90% at 20% 100%, #F5F0E6 0%, #E8DFD0 56%, #D8CCB8 100%)",
    bgForLightApp: "radial-gradient(125% 90% at 20% 100%, #29241E 0%, #181511 56%, #0C0A09 100%)",
  },
  files: {
    eyebrow: "Zero cloud copies",
    title: "Your code, straight from the source",
    sub: "Browse repositories, inspect git changes, and edit files directly peer-to-peer.",
    layout: "bottom-left",
    bgForDarkApp:  "radial-gradient(125% 90% at 80% 100%, #F2F2EF 0%, #E4E4DF 56%, #D4D4CD 100%)",
    bgForLightApp: "radial-gradient(125% 90% at 80% 100%, #24262B 0%, #15171A 56%, #0B0C0E 100%)",
  },
  overview: {
    eyebrow: "Every machine, one view",
    title: "Jump across live sessions",
    sub: "Keep track of work running on your phone, Mac, and Linux hosts without losing context.",
    layout: "center-top",
    bgForDarkApp:  "radial-gradient(125% 90% at 50% 100%, #F5EDE8 0%, #E8DCD5 56%, #DACAC0 100%)",
    bgForLightApp: "radial-gradient(125% 90% at 50% 100%, #272126 0%, #171316 56%, #0C0A0C 100%)",
  },
  split: {
    eyebrow: "Desktop & web",
    title: "Same workspace on every screen",
    sub: "Put live sessions from different machines side by side over direct peer-to-peer.",
    layout: "hero-left",
    bgForDarkApp:  "radial-gradient(125% 90% at 25% 0%, #EFF1F4 0%, #E0E4EA 56%, #D0D7E0 100%)",
    bgForLightApp: "radial-gradient(125% 90% at 25% 0%, #20262E 0%, #12161C 56%, #090C10 100%)",
  },
};

function detectScene(filename) {
  for (const key of Object.keys(SCENES)) {
    if (filename.includes(key)) return key;
  }
  return "chat";
}

const bezelCache = new Map();
function loadBezelB64(relPath) {
  if (bezelCache.has(relPath)) return bezelCache.get(relPath);
  const full = path.join(bezelsRoot, relPath);
  if (!fs.existsSync(full)) {
    throw new Error(`Missing Apple bezel ${full} — run scripts/screenshots/fetch-bezels.sh first.`);
  }
  const b64 = fs.readFileSync(full).toString("base64");
  bezelCache.set(relPath, b64);
  return b64;
}

function buildHTML({ imgB64, bezelB64, bezel, appDark, scene, isMobileWeb }) {
  // Always invert canvas light/dark against the app's own theme so the backdrop never matches the app.
  const lightCanvas = appDark;
  const bg = lightCanvas ? scene.bgForDarkApp : scene.bgForLightApp;
  const fg = lightCanvas ? "#141412" : "#F5F3EC";
  const mute = lightCanvas ? "#45433D" : "#BDB9AE";
  const pillBg = lightCanvas ? "rgba(20, 20, 18, 0.065)" : "rgba(245, 243, 236, 0.09)";
  const pillBorder = lightCanvas ? "rgba(20, 20, 18, 0.14)" : "rgba(245, 243, 236, 0.18)";
  const pillFg = lightCanvas ? "#2B2A26" : "#DDD9CE";

  // Keep landscape Macs/Duo-inner top-header clean; vary all 4 editorial layouts on portrait phones/tablets.
  const layout = bezel.portrait
    ? scene.layout
    : (scene.layout === "center-top" ? "center-top" : "hero-left");

  const leftPct = ((bezel.x / bezel.w) * 100).toFixed(4);
  const topPct = ((bezel.y / bezel.h) * 100).toFixed(4);
  const widthPct = ((bezel.sw / bezel.w) * 100).toFixed(4);
  const heightPct = ((bezel.sh / bezel.h) * 100).toFixed(4);

  // Reserve generous room for eyebrow + 1-2 line headline + 2-3 line large subtitle.
  const titleLines = bezel.portrait ? (scene.title.length > 24 ? 2 : 1) : 1;
  const subLines = bezel.portrait ? 3 : 2;
  const copyH = Math.ceil(
    (bezel.eyebrowPx + 24) + 18 +
    bezel.titlePx * 1.08 * titleLines + 18 +
    bezel.subPx * 1.32 * subLines
  );

  const availW = bezel.outW - bezel.padSide * 2;
  const availH = bezel.outH - bezel.padTop - bezel.padBot - copyH - bezel.gap;

  let boxW, boxH;
  if (layout === "bleed-bottom" && bezel.portrait) {
    // Bold intentional bottom bleed so monospace terminal text is extra large and crisp.
    const bleedScale = Math.min((availW * 1.09) / bezel.w, (availH * 1.24) / bezel.h);
    boxW = Math.round(bezel.w * bleedScale);
    boxH = Math.round(bezel.h * bleedScale);
  } else {
    const fitScale = Math.min(availW / bezel.w, availH / bezel.h);
    boxW = Math.round(bezel.w * fitScale);
    boxH = Math.round(bezel.h * fitScale);
  }

  const desktopWall = appDark
    ? "radial-gradient(120% 100% at 20% 0%, #272B30 0%, #15171A 55%, #0C0D0F 100%)"
    : "radial-gradient(120% 100% at 20% 0%, #F5F1E6 0%, #E7E2D6 55%, #D8D2C5 100%)";
  const menuBg = appDark ? "rgba(22, 23, 21, 0.82)" : "rgba(246, 244, 238, 0.84)";
  const menuInk = appDark ? "rgba(235, 233, 227, 0.92)" : "rgba(26, 26, 23, 0.90)";
  const winChromeBg = appDark ? "#1A1B19" : "#EAE7DF";
  const winStroke = appDark ? "rgba(255,255,255,0.14)" : "rgba(28,28,25,0.14)";
  const winTitleFg = appDark ? "#A5A29A" : "#5B5A55";

  const screenContent = bezel.isMac
    ? `<div class="mac-desktop">
         <div class="mac-menubar">
           <div class="mb-l"><span></span><b>Orb</b><span>File</span><span>Edit</span><span>View</span><span>Session</span><span>Window</span></div>
           <div class="mb-r"><span>Mitosis · 4 devices</span><span>100%</span><span>Mon Dec 14 &nbsp;9:41 AM</span></div>
         </div>
         <div class="mac-win-wrap">
           <div class="mac-win">
             <div class="mac-winbar">
               <span class="dot d1"></span><span class="dot d2"></span><span class="dot d3"></span>
               <span class="mac-title">Orb — MacBook Pro</span>
             </div>
             <div class="mac-winbody">
               <img src="data:image/png;base64,${imgB64}" />
             </div>
           </div>
         </div>
       </div>`
    : `<img class="shot" src="data:image/png;base64,${imgB64}" />
       ${isMobileWeb ? `<div class="fake-status"><span>9:41</span><span>5G · 100%</span></div>` : ""}`;

  const isCentered = layout === "center-top";
  const isBottomCopy = layout === "bottom-left";
  const isBleed = layout === "bleed-bottom" && bezel.portrait;

  const copyBlock = `
    <div class="copy ${isCentered ? "copy-center" : "copy-left"}">
      <div class="eyebrow">${scene.eyebrow}</div>
      <h1>${scene.title}</h1>
      <p>${scene.sub}</p>
    </div>`;

  const deviceBlock = `
    <div class="device-wrap ${isBleed ? "device-bleed" : ""}">
      <div class="device-box">
        <div class="screen-slot">${screenContent}</div>
        <img class="bezel-png" src="data:image/png;base64,${bezelB64}" />
      </div>
    </div>`;

  const shadow = lightCanvas
    ? "drop-shadow(0 46px 76px rgba(18, 17, 14, 0.28)) drop-shadow(0 12px 24px rgba(18, 17, 14, 0.14))"
    : "drop-shadow(0 52px 86px rgba(0, 0, 0, 0.72)) drop-shadow(0 10px 24px rgba(0, 0, 0, 0.40))";

  return `<!doctype html>
<html><head><meta charset="utf-8"><style>
  * { box-sizing: border-box; margin: 0; padding: 0; }
  html, body {
    width: 100%; height: 100%; overflow: hidden;
    background: ${bg}; color: ${fg};
    font-family: -apple-system, BlinkMacSystemFont, "SF Pro Display", system-ui, sans-serif;
    -webkit-font-smoothing: antialiased;
  }
  .stage {
    width: 100%; height: 100%;
    display: flex; flex-direction: column; align-items: stretch;
    padding: ${bezel.padTop}px ${bezel.padSide}px ${isBleed ? 0 : bezel.padBot}px;
    gap: ${bezel.gap}px;
  }
  .copy {
    display: flex; flex-direction: column;
    gap: 18px; flex: 0 0 auto;
  }
  .copy-left {
    align-items: flex-start; text-align: left;
  }
  .copy-center {
    align-items: center; text-align: center;
  }
  .eyebrow {
    display: inline-flex; align-items: center;
    padding: 10px 22px; border-radius: 999px;
    background: ${pillBg};
    border: 1.5px solid ${pillBorder};
    color: ${pillFg};
    font-size: ${bezel.eyebrowPx}px;
    font-weight: 560;
    letter-spacing: -0.01em;
    line-height: 1.1;
  }
  h1 {
    font-size: ${bezel.titlePx}px;
    font-weight: 700;
    letter-spacing: -0.036em;
    line-height: 1.05;
    text-wrap: balance;
    max-width: ${bezel.portrait ? "100%" : "88%"};
  }
  p {
    font-size: ${bezel.subPx}px;
    font-weight: 460;
    letter-spacing: -0.014em;
    line-height: 1.32;
    color: ${mute};
    text-wrap: balance;
    max-width: ${bezel.portrait ? "98%" : "78%"};
  }
  .device-wrap {
    flex: 1; min-height: 0; width: 100%;
    display: flex; align-items: center; justify-content: center;
  }
  .device-bleed {
    align-items: flex-start;
    overflow: visible;
  }
  .device-box {
    position: relative;
    width: ${boxW}px;
    height: ${boxH}px;
    flex: 0 0 auto;
    filter: ${shadow};
  }
  .screen-slot {
    position: absolute;
    left: ${leftPct}%; top: ${topPct}%;
    width: ${widthPct}%; height: ${heightPct}%;
    border-radius: ${bezel.clipRadiusPct}%;
    overflow: hidden;
    background: ${appDark ? "#111211" : "#ECEAE3"};
    z-index: 1;
  }
  .shot {
    display: block; width: 100%; height: 100%;
    object-fit: fill;
  }
  .bezel-png {
    position: absolute; inset: 0;
    width: 100%; height: 100%;
    display: block; pointer-events: none;
    z-index: 2;
  }
  .fake-status {
    position: absolute; top: 0; left: 0; right: 0; height: 4.5%;
    display: flex; align-items: center; justify-content: space-between;
    padding: 0 7%; font-size: 20px; font-weight: 600;
    color: ${appDark ? "#FFFFFF" : "#111211"};
  }
  /* Authentic macOS desktop inside the real MacBook Pro M5 16" bezel */
  .mac-desktop {
    width: 100%; height: 100%;
    display: flex; flex-direction: column;
    background: ${desktopWall};
  }
  .mac-menubar {
    height: 3.6%; flex: 0 0 3.6%;
    background: ${menuBg};
    border-bottom: 1px solid ${winStroke};
    display: flex; align-items: center; justify-content: space-between;
    padding: 0 1.4%; color: ${menuInk};
    font-size: 16px; font-weight: 500;
  }
  .mb-l, .mb-r { display: flex; align-items: center; gap: 18px; }
  .mac-win-wrap {
    flex: 1; min-height: 0; padding: 2.2% 3.2% 2.8%;
    display: flex; align-items: center; justify-content: center;
  }
  .mac-win {
    height: 100%; aspect-ratio: 16 / 10.35; max-width: 100%;
    border-radius: 14px; overflow: hidden;
    display: flex; flex-direction: column;
    background: ${appDark ? "#111211" : "#ECEAE3"};
    box-shadow: 0 28px 70px rgba(0,0,0,${appDark ? "0.62" : "0.22"}), 0 0 0 1px ${winStroke};
  }
  .mac-winbar {
    height: 28px; flex: 0 0 28px;
    background: ${winChromeBg};
    border-bottom: 1px solid ${winStroke};
    display: flex; align-items: center; gap: 7px; padding: 0 12px;
    position: relative;
  }
  .dot { width: 10px; height: 10px; border-radius: 50%; display: inline-block; }
  .d1 { background: #FF5F56; } .d2 { background: #FFBD2E; } .d3 { background: #27C93F; }
  .mac-title {
    position: absolute; left: 50%; transform: translateX(-50%);
    font-size: 11.5px; font-weight: 600; color: ${winTitleFg};
  }
  .mac-winbody { flex: 1; min-height: 0; overflow: hidden; display: flex; align-items: center; justify-content: center; }
  .mac-winbody img { display: block; width: 100%; height: 100%; object-fit: contain; }
</style></head>
<body>
  <div class="stage">
    ${isBottomCopy ? deviceBlock + copyBlock : copyBlock + deviceBlock}
  </div>
</body></html>`;
}

const jobs = [];
for (const [kind, bezel] of Object.entries(BEZELS)) {
  const srcDir = path.join(rootDir, kind);
  if (!fs.existsSync(srcDir)) continue;
  for (const name of fs.readdirSync(srcDir).filter(f => f.endsWith(".png")).sort()) {
    const isMobileWeb = kind === "web" && name.includes("mobile");
    const effectiveBezel = isMobileWeb ? BEZELS["iphone-6.9"] : bezel;
    const sceneKey = detectScene(name);
    const dark = !name.includes("light");
    const scene = SCENES[sceneKey] || SCENES.chat;
    jobs.push({
      src: path.join(srcDir, name),
      dst: path.join(framedDir, kind, name),
      bezel: effectiveBezel,
      dark,
      isMobileWeb,
      scene,
    });
  }
}

if (jobs.length === 0) {
  console.log("No raw screenshots found to frame in", rootDir);
  process.exit(0);
}

const chromePath = findChrome();
const userDataDir = fs.mkdtempSync("/tmp/orb-frame-chrome-");
const chrome = spawn(chromePath, [
  "--headless=new", "--disable-gpu", "--no-sandbox", "--disable-dev-shm-usage",
  "--hide-scrollbars", "--remote-debugging-port=0", `--user-data-dir=${userDataDir}`, "about:blank",
], { stdio: ["ignore", "pipe", "pipe"] });

const wsUrl = await new Promise((resolve, reject) => {
  const timeout = setTimeout(() => reject(new Error("Chrome DevTools timeout")), 20000);
  let stderr = "";
  chrome.stderr.on("data", chunk => {
    stderr += chunk.toString();
    const m = stderr.match(/DevTools listening on (ws:\/\/[^\s]+)/);
    if (m) { clearTimeout(timeout); resolve(m[1]); }
  });
});

class CDP {
  constructor(url) {
    this.ws = new WebSocket(url);
    this.id = 0;
    this.pending = new Map();
    this.ready = new Promise((r, j) => { this.ws.addEventListener("open", r); this.ws.addEventListener("error", j); });
    this.ws.addEventListener("message", ev => {
      const m = JSON.parse(ev.data.toString());
      if (m.id && this.pending.has(m.id)) {
        const { resolve, reject } = this.pending.get(m.id);
        this.pending.delete(m.id);
        m.error ? reject(new Error(m.error.message)) : resolve(m.result);
      }
    });
  }
  async send(method, params = {}, sessionId = undefined) {
    await this.ready;
    const id = ++this.id;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      this.ws.send(JSON.stringify(sessionId ? { id, method, params, sessionId } : { id, method, params }));
    });
  }
  close() { this.ws.close(); }
}

const cdp = new CDP(wsUrl);
const { targetId } = await cdp.send("Target.createTarget", { url: "about:blank" });
const { sessionId } = await cdp.send("Target.attachToTarget", { targetId, flatten: true });
await cdp.send("Page.enable", {}, sessionId);

try {
  for (const job of jobs) {
    fs.mkdirSync(path.dirname(job.dst), { recursive: true });
    const imgB64 = fs.readFileSync(job.src).toString("base64");
    await cdp.send("Page.setDocumentContent", {
      frameId: targetId,
      html: `<img id="i" src="data:image/png;base64,${imgB64}">`,
    }, sessionId);
    const { result: lumRes } = await cdp.send("Runtime.evaluate", {
      expression: `(() => {
        const img = document.getElementById('i');
        const c = document.createElement('canvas'); c.width = 16; c.height = 16;
        const ctx = c.getContext('2d');
        ctx.drawImage(img, 0, 0, Math.max(1, img.naturalWidth * 0.25), Math.max(1, img.naturalHeight * 0.12), 0, 0, 16, 16);
        const d = ctx.getImageData(0, 0, 16, 16).data;
        let sum = 0;
        for (let k = 0; k < d.length; k += 4) sum += 0.299*d[k] + 0.587*d[k+1] + 0.114*d[k+2];
        return sum / (d.length / 4);
      })()`,
      returnByValue: true,
    }, sessionId);
    const detectedDark = typeof lumRes?.value === "number" ? lumRes.value < 128 : job.dark;
    const bezelB64 = loadBezelB64(detectedDark ? job.bezel.dark : job.bezel.light);
    const html = buildHTML({
      imgB64, bezelB64, bezel: job.bezel, appDark: detectedDark,
      scene: job.scene, isMobileWeb: job.isMobileWeb,
    });
    await cdp.send("Emulation.setDeviceMetricsOverride", {
      width: job.bezel.outW, height: job.bezel.outH, deviceScaleFactor: 1, mobile: false,
    }, sessionId);
    await cdp.send("Page.setDocumentContent", { frameId: targetId, html }, sessionId);
    await new Promise(r => setTimeout(r, 140));
    const { data } = await cdp.send("Page.captureScreenshot", { format: "png" }, sessionId);
    fs.writeFileSync(job.dst, Buffer.from(data, "base64"));
    console.log(`Framed ${path.relative(rootDir, job.dst)} (${job.bezel.outW}x${job.bezel.outH})`);
  }
} finally {
  cdp.close();
  chrome.kill("SIGTERM");
  await new Promise(r => setTimeout(r, 250));
  try { fs.rmSync(userDataDir, { recursive: true, force: true, maxRetries: 3, retryDelay: 150 }); } catch {}
}
