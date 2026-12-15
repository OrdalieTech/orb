#!/usr/bin/env node
// Programmatic screenshot compositor using Apple's official transparent Product Bezel PNGs
// (iPhone 18 Pro Max, iPhone Duo outer & inner, iPad Pro M5 13", MacBook Pro M5 16") fetched into
// .tools/apple-bezels/raw/ by scripts/screenshots/fetch-bezels.sh.
//
// Four curated zero-gradient Orb brand styles varied across scenes (Swiss engineering grid,
// industrial dot-matrix with vermilion accent, and stark print poster with hairline frame),
// set in bundled Iosevka Term Curly Medium and always inverted against the app's own theme.
//
// Usage: node scripts/screenshots/frame.mjs <screenshots-dir>
import { spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, "../..");
const bezelsRoot = path.join(repoRoot, ".tools/apple-bezels/raw");
const fontDir = path.join(repoRoot, "platforms/desktop/assets/font");
const iosevkaRegB64 = fs.readFileSync(path.join(fontDir, "iosevka_regular.ttf")).toString("base64");
const iosevkaMedB64 = fs.readFileSync(path.join(fontDir, "iosevka_medium.ttf")).toString("base64");
const rootDir = path.resolve(process.argv[2] || "dist/screenshots");
const framedDir = path.join(rootDir, "framed");
fs.mkdirSync(framedDir, { recursive: true });

function findChrome() {
  const candidates = [
    process.env.CHROME_PATH,
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
    "/Applications/Chromium.app/Contents/MacOS/Chromium",
    "/Applications/Helium.app/Contents/MacOS/Helium",
    "/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
    "/usr/bin/google-chrome",
    "/usr/bin/chromium",
    "/usr/bin/chromium-browser",
  ].filter(Boolean);
  for (const p of candidates) if (fs.existsSync(p)) return p;
  throw new Error("No Chromium/Chrome binary found for framing (set CHROME_PATH).");
}

// Measured exact pixel geometry of Apple's official transparent Product Bezel PNGs.
// clipRadiusPx is a circular corner radius in native bezel pixels sitting dead-center inside
// each bezel's opaque frame (never elliptical %, which distorts tall portrait screens).
const BEZELS = {
  "iphone-6.9": {
    dark:  "iphone18/iPhone 18 Pro Max - Black - Portrait.png",
    light: "iphone18/iPhone 18 Pro Max - Silver - Portrait.png",
    w: 1470, h: 3000, x: 75, y: 66, sw: 1320, sh: 2868, clipRadiusPx: 140,
    outW: 1320, outH: 2868, titlePx: 62, metaPx: 25, framePad: 64, gap: 44, portrait: true,
  },
  "ipad-13": {
    dark:  "ipadpro/iPad Pro (M5) 13\" - Space Black - Portrait.png",
    light: "ipadpro/iPad Pro (M5) 13\" - Silver - Portrait.png",
    w: 2300, h: 3000, x: 118, y: 124, sw: 2064, sh: 2752, clipRadiusPx: 30,
    outW: 2064, outH: 2752, titlePx: 70, metaPx: 27, framePad: 76, gap: 44, portrait: true,
  },
  "iphone-duo-outer": {
    dark:  "duo/iPhone Duo - Night Sky - Outer Closed Portrait.png",
    light: "duo/iPhone Duo - Star White - Outer Closed Portrait.png",
    w: 1574, h: 2194, x: 88, y: 80, sw: 1398, sh: 2034, clipRadiusPx: 12,
    outW: 1620, outH: 2320, titlePx: 58, metaPx: 24, framePad: 60, gap: 40, portrait: true,
  },
  "iphone-duo-inner": {
    dark:  "duo/iPhone Duo - Night Sky - Inner Open Landscape.png",
    light: "duo/iPhone Duo - Star White - Inner Open Landscape.png",
    w: 3093, h: 2247, x: 120, y: 120, sw: 2853, sh: 2007, clipRadiusPx: 90,
    outW: 2880, outH: 2160, titlePx: 60, metaPx: 24, framePad: 64, gap: 38, portrait: false,
  },
  "desktop": {
    dark:  "macbookpro/MacBook Pro M5 16-inch Space Black.png",
    light: "macbookpro/MacBook Pro M5 16-inch Silver.png",
    w: 4260, h: 2840, x: 402, y: 303, sw: 3456, sh: 2234, clipRadiusPx: 16,
    outW: 2880, outH: 2020, titlePx: 60, metaPx: 24, framePad: 64, gap: 36, portrait: false, isMac: true,
  },
  "web": {
    dark:  "macbookpro/MacBook Pro M5 16-inch Space Black.png",
    light: "macbookpro/MacBook Pro M5 16-inch Silver.png",
    w: 4260, h: 2840, x: 402, y: 303, sw: 3456, sh: 2234, clipRadiusPx: 16,
    outW: 2880, outH: 2020, titlePx: 60, metaPx: 24, framePad: 64, gap: 36, portrait: false, isMac: true,
  },
};

const SCENES = {
  chat: {
    index: "01", rightMeta: "ios · android · mac · linux · web",
    title: "native everywhere because web wrappers were a mistake.",
    style: "grid", layout: "top-left",
  },
  model: {
    index: "02", rightMeta: "claude · codex · gemini · local",
    title: "use the plans you already pay for instead of another wrapper.",
    style: "dots", layout: "bottom-left",
  },
  home: {
    index: "03", rightMeta: "mitosis p2p",
    title: "no random server in the middle holding your keys.",
    style: "poster", layout: "top-left",
  },
  terminal: {
    index: "04", rightMeta: "alpine linux · remote pty",
    title: "real linux on your phone so you can finally go touch grass.",
    style: "grid", layout: "bleed-bottom",
  },
  files: {
    index: "05", rightMeta: "direct filesystem",
    title: "your files stay on your own disk where they belong.",
    style: "grid", layout: "bottom-left",
  },
  overview: {
    index: "06", rightMeta: "06 / 06",
    title: "six sessions on four machines while you are outside.",
    style: "poster", layout: "top-left",
  },
  split: {
    index: "01", rightMeta: "desktop · web",
    title: "two machines side by side on one screen like a normal person.",
    style: "dots", layout: "top-left",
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
    throw new Error(`Missing Apple bezel ${full} - run scripts/screenshots/fetch-bezels.sh first.`);
  }
  const b64 = fs.readFileSync(full).toString("base64");
  bezelCache.set(relPath, b64);
  return b64;
}

function surfaceTokens(style, lightCanvas) {
  if (style === "grid") {
    return lightCanvas
      ? {
          bg: "#ECEAE3",
          bgCss: "background-image: linear-gradient(to right, rgba(27,27,24,0.065) 1px, transparent 1px), linear-gradient(to bottom, rgba(27,27,24,0.065) 1px, transparent 1px); background-size: 44px 44px;",
          fg: "#1B1B18", meta: "#6F6E69", accent: "#1B1B18", rule: "rgba(27,27,24,0.16)", border: null,
          shadow: "drop-shadow(0 36px 56px rgba(0,0,0,0.22))",
        }
      : {
          bg: "#0D0E0D",
          bgCss: "background-image: linear-gradient(to right, rgba(236,234,227,0.055) 1px, transparent 1px), linear-gradient(to bottom, rgba(236,234,227,0.055) 1px, transparent 1px); background-size: 44px 44px;",
          fg: "#ECEAE3", meta: "#878580", accent: "#ECEAE3", rule: "rgba(236,234,227,0.15)", border: null,
          shadow: "drop-shadow(0 40px 64px rgba(0,0,0,0.82))",
        };
  }
  if (style === "dots") {
    return lightCanvas
      ? {
          bg: "#ECEAE3",
          bgCss: "background-image: radial-gradient(rgba(27,27,24,0.16) 1.5px, transparent 1.5px); background-size: 28px 28px;",
          fg: "#1B1B18", meta: "#6F6E69", accent: "#D14D41", rule: "rgba(27,27,24,0.15)", border: null,
          shadow: "drop-shadow(0 38px 60px rgba(0,0,0,0.22))",
        }
      : {
          bg: "#161716",
          bgCss: "background-image: radial-gradient(rgba(236,234,227,0.14) 1.5px, transparent 1.5px); background-size: 28px 28px;",
          fg: "#ECEAE3", meta: "#878580", accent: "#D14D41", rule: "rgba(236,234,227,0.14)", border: null,
          shadow: "drop-shadow(0 44px 72px rgba(0,0,0,0.85))",
        };
  }
  // poster: stark white / matte black with crisp 2px hairline frame
  return lightCanvas
    ? {
        bg: "#FFFFFF", bgCss: "",
        fg: "#111211", meta: "#767676", accent: "#111211", rule: null, border: "#DCDCDC",
        shadow: "drop-shadow(0 28px 44px rgba(0,0,0,0.14))",
      }
    : {
        bg: "#0D0E0D", bgCss: "",
        fg: "#ECEAE3", meta: "#878580", accent: "#ECEAE3", rule: null, border: "#2B2B28",
        shadow: "drop-shadow(0 40px 64px rgba(0,0,0,0.84))",
      };
}

function buildHTML({ imgB64, bezelB64, bezel, appDark, scene, isMobileWeb }) {
  // Always contrast canvas light/dark against the app's own theme.
  const lightCanvas = appDark;
  const tok = surfaceTokens(scene.style, lightCanvas);

  const layout = bezel.portrait ? scene.layout : "top-left";
  const isBottomCopy = layout === "bottom-left";
  const isBleed = layout === "bleed-bottom" && bezel.portrait;

  const leftPct = ((bezel.x / bezel.w) * 100).toFixed(4);
  const topPct = ((bezel.y / bezel.h) * 100).toFixed(4);
  const widthPct = ((bezel.sw / bezel.w) * 100).toFixed(4);
  const heightPct = ((bezel.sh / bezel.h) * 100).toFixed(4);

  const innerPadX = tok.border ? 64 : 24;
  const innerPadTop = tok.border ? 60 : 42;
  const innerPadBot = isBleed ? 0 : (tok.border ? 52 : 24);
  const metaH = bezel.metaPx + (tok.rule ? 26 : 6);
  const titleLines = bezel.portrait ? 2.6 : 1.5;
  const copyH = Math.ceil(metaH + bezel.gap + bezel.titlePx * 1.15 * titleLines);

  const availW = bezel.outW - bezel.framePad * 2 - innerPadX * 2;
  const availH = bezel.outH - bezel.framePad * 2 - innerPadTop - innerPadBot - copyH - bezel.gap;

  let scale;
  if (isBleed) {
    scale = Math.min((availW * 1.07) / bezel.w, (availH * 1.22) / bezel.h);
  } else {
    scale = Math.min(availW / bezel.w, availH / bezel.h);
  }
  const boxW = Math.round(bezel.w * scale);
  const boxH = Math.round(bezel.h * scale);
  const clipRadius = Math.round(bezel.clipRadiusPx * scale);

  // Flat neutral macOS desktop wall inside MacBook Pro M5 bezel (no gradients, no blue tint)
  const desktopWall = appDark ? "#1B1C1B" : "#E3E1DA";
  const menuBg = appDark ? "rgba(20, 21, 20, 0.90)" : "rgba(236, 234, 227, 0.92)";
  const menuInk = appDark ? "rgba(236, 234, 227, 0.92)" : "rgba(27, 27, 24, 0.90)";
  const winChromeBg = appDark ? "#191A19" : "#E5E3DC";
  const winStroke = appDark ? "rgba(255,255,255,0.14)" : "rgba(27,27,24,0.14)";
  const winTitleFg = appDark ? "#9E9B93" : "#5B5A55";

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
               <span class="mac-title">Orb · MacBook Pro</span>
             </div>
             <div class="mac-winbody">
               <img src="data:image/png;base64,${imgB64}" />
             </div>
           </div>
         </div>
       </div>`
    : `<img class="shot" src="data:image/png;base64,${imgB64}" />
       ${isMobileWeb ? `<div class="fake-status"><span>9:41</span><span>5G · 100%</span></div>` : ""}`;

  const leftLabel = scene.style === "dots"
    ? `<span style="color:${tok.accent}">● orb</span>`
    : (scene.style === "poster" ? `<span>orb</span>` : `<span>${scene.index} / orb</span>`);
  const rightLabel = scene.style === "poster"
    ? `<span>${scene.index}</span>`
    : `<span>${scene.rightMeta}</span>`;

  const metaBar = `<div class="meta-row">${leftLabel}${rightLabel}</div>`;
  const heading = `<h1>${scene.title}</h1>`;
  const deviceBlock = `
    <div class="device-wrap ${isBleed ? "device-bleed" : ""}">
      <div class="device-box">
        <div class="screen-slot">${screenContent}</div>
        <img class="bezel-png" src="data:image/png;base64,${bezelB64}" />
      </div>
    </div>`;

  return `<!doctype html>
<html><head><meta charset="utf-8"><style>
  @font-face {
    font-family: "OrbIosevka";
    src: url("data:font/ttf;base64,${iosevkaRegB64}") format("truetype");
    font-weight: 400;
  }
  @font-face {
    font-family: "OrbIosevka";
    src: url("data:font/ttf;base64,${iosevkaMedB64}") format("truetype");
    font-weight: 500;
  }
  * { box-sizing: border-box; margin: 0; padding: 0; }
  html, body {
    width: 100%; height: 100%; overflow: hidden;
    background-color: ${tok.bg};
    ${tok.bgCss}
    color: ${tok.fg};
    font-family: "OrbIosevka", monospace;
    -webkit-font-smoothing: antialiased;
  }
  .frame {
    width: 100%; height: 100%;
    padding: ${bezel.framePad}px ${bezel.framePad}px ${isBleed ? 0 : bezel.framePad}px;
    display: flex; flex-direction: column;
  }
  .inner {
    flex: 1; min-height: 0;
    display: flex; flex-direction: column;
    ${tok.border ? `border: 2px solid ${tok.border};` : ""}
    padding: ${innerPadTop}px ${innerPadX}px ${innerPadBot}px;
    gap: ${bezel.gap}px;
  }
  .meta-row {
    display: flex; justify-content: space-between; align-items: center;
    font-size: ${bezel.metaPx}px; font-weight: 400; color: ${tok.meta};
    ${tok.rule ? `padding-bottom: 22px; border-bottom: 2px solid ${tok.rule};` : ""}
    flex: 0 0 auto;
  }
  h1 {
    font-size: ${bezel.titlePx}px;
    font-weight: 500;
    letter-spacing: -0.02em;
    line-height: 1.15;
    text-wrap: balance;
    max-width: ${bezel.portrait ? "98%" : "82%"};
    flex: 0 0 auto;
  }
  .device-wrap {
    flex: 1; min-height: 0; width: 100%;
    display: flex; align-items: center; justify-content: center;
  }
  .device-bleed { align-items: flex-start; overflow: visible; }
  .device-box {
    position: relative;
    width: ${boxW}px;
    height: ${boxH}px;
    flex: 0 0 auto;
    filter: ${tok.shadow};
  }
  .screen-slot {
    position: absolute;
    left: ${leftPct}%; top: ${topPct}%;
    width: ${widthPct}%; height: ${heightPct}%;
    border-radius: ${clipRadius}px;
    overflow: hidden;
    background: ${appDark ? "#111211" : "#ECEAE3"};
    z-index: 1;
  }
  .shot { display: block; width: 100%; height: 100%; object-fit: fill; }
  .bezel-png { position: absolute; inset: 0; width: 100%; height: 100%; display: block; pointer-events: none; z-index: 2; }
  .fake-status {
    position: absolute; top: 0; left: 0; right: 0; height: 4.5%;
    display: flex; align-items: center; justify-content: space-between;
    padding: 0 7%; font-size: 20px; font-weight: 600;
    color: ${appDark ? "#FFFFFF" : "#111211"};
  }
  .mac-desktop { width: 100%; height: 100%; display: flex; flex-direction: column; background: ${desktopWall}; }
  .mac-menubar {
    height: 3.6%; flex: 0 0 3.6%;
    background: ${menuBg}; border-bottom: 1px solid ${winStroke};
    display: flex; align-items: center; justify-content: space-between;
    padding: 0 1.4%; color: ${menuInk};
    font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", system-ui, sans-serif;
    font-size: 16px; font-weight: 500;
  }
  .mb-l, .mb-r { display: flex; align-items: center; gap: 18px; }
  .mac-win-wrap { flex: 1; min-height: 0; padding: 2.2% 3.2% 2.8%; display: flex; align-items: center; justify-content: center; }
  .mac-win {
    height: 100%; aspect-ratio: 16 / 10.35; max-width: 100%;
    border-radius: 14px; overflow: hidden; display: flex; flex-direction: column;
    background: ${appDark ? "#111211" : "#ECEAE3"};
    box-shadow: 0 28px 70px rgba(0,0,0,${appDark ? "0.62" : "0.22"}), 0 0 0 1px ${winStroke};
  }
  .mac-winbar {
    height: 28px; flex: 0 0 28px; background: ${winChromeBg};
    border-bottom: 1px solid ${winStroke};
    display: flex; align-items: center; gap: 7px; padding: 0 12px; position: relative;
  }
  .dot { width: 10px; height: 10px; border-radius: 50%; display: inline-block; }
  .d1 { background: #FF5F56; } .d2 { background: #FFBD2E; } .d3 { background: #27C93F; }
  .mac-title {
    position: absolute; left: 50%; transform: translateX(-50%);
    font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", system-ui, sans-serif;
    font-size: 11.5px; font-weight: 600; color: ${winTitleFg};
  }
  .mac-winbody { flex: 1; min-height: 0; overflow: hidden; display: flex; align-items: center; justify-content: center; }
  .mac-winbody img { display: block; width: 100%; height: 100%; object-fit: contain; }
</style></head>
<body>
  <div class="frame"><div class="inner">
    ${metaBar}
    ${isBottomCopy ? deviceBlock + heading : heading + deviceBlock}
  </div></div>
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
    await new Promise(r => setTimeout(r, 150));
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
