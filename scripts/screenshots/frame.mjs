#!/usr/bin/env node
// Zero-dependency photorealistic hardware-frame compositor for Orb App Store & docs screenshots.
// Renders real titanium/aluminum bezels, physical side buttons, antenna bands, concentric iOS
// screen corners, iOS Home Indicators, and authentic macOS desktop chrome via headless Chromium.
//
// Usage: node scripts/screenshots/frame.mjs <screenshots-dir>
import { spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";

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

const COPY = {
  chat:     { title: "One agent across every machine", sub: "Multi-turn code, parallel subagents, and live benchmarks in sync." },
  home:     { title: "All your devices, one workspace", sub: "Jump between Mac, Linux servers, and local iPhone sessions." },
  overview: { title: "Monitor every session at a glance", sub: "Live monochrome tiles with instant swipe switching." },
  files:    { title: "Browse and edit remote files", sub: "Full git-aware repository tree over encrypted Mitosis P2P." },
  terminal: { title: "Native shell, local or remote", sub: "Embedded Alpine Linux on iPhone or direct PTY on paired hosts." },
  model:    { title: "Switch models and reasoning", sub: "Anthropic, Gemini, and OpenAI Codex with live quota bars." },
  split:    { title: "Side-by-side multi-agent splits", sub: "Compare live runs across machines in a single 120 Hz canvas." },
};

function detectScene(filename) {
  for (const key of Object.keys(COPY)) {
    if (filename.includes(key)) return key;
  }
  return "chat";
}

function buildHTML({ imgB64, kind, dark, title, sub, isMobileWeb }) {
  const bg = dark
    ? "radial-gradient(110% 85% at 50% 0%, #222320 0%, #121312 52%, #090A09 100%)"
    : "radial-gradient(110% 85% at 50% 0%, #FAF8F2 0%, #ECEAE3 55%, #DFDBD0 100%)";
  const fg = dark ? "#ECEAE3" : "#1B1B18";
  const mute = dark ? "#A5A29A" : "#5B5A55";

  const isPhone = kind === "iphone-6.9" || kind === "iphone-duo-outer";
  const isDuoOuter = kind === "iphone-duo-outer";
  const isDuoInner = kind === "iphone-duo-inner";
  const isIpad = kind === "ipad-13";
  const isDesktop = kind === "desktop" || kind === "web";

  // Brushed titanium / anodized aluminum metallic outer shell gradients.
  const titaniumShell = dark
    ? "linear-gradient(145deg, #4D4D4A 0%, #2B2B29 14%, #1A1A19 50%, #2E2E2C 86%, #454542 100%)"
    : "linear-gradient(145deg, #E2DFD7 0%, #C7C3B8 18%, #A9A59B 50%, #C9C5BB 84%, #DDDAD0 100%)";
  const buttonMetal = dark
    ? "linear-gradient(180deg, #52524F 0%, #2E2E2C 50%, #1F1F1E 100%)"
    : "linear-gradient(180deg, #D8D4CA 0%, #B7B3A9 50%, #9E9A90 100%)";
  const shellRim = dark ? "rgba(255,255,255,0.22)" : "rgba(255,255,255,0.65)";
  const shellOuterStroke = dark ? "rgba(0,0,0,0.85)" : "rgba(40,38,34,0.28)";
  const shadow = dark
    ? "0 60px 140px rgba(0,0,0,0.80), 0 18px 44px rgba(0,0,0,0.62)"
    : "0 52px 120px rgba(28,28,25,0.26), 0 14px 36px rgba(28,28,25,0.16)";

  // Concentric Apple hardware corner geometry (outer shell radius = inner screen radius + bezel + shell).
  const shellWidth = isPhone ? 7 : isDuoInner ? 8 : isIpad ? 8 : 0;
  const bezelWidth = isPhone ? (isDuoOuter ? 16 : 18) : isDuoInner ? 22 : isIpad ? 26 : 0;
  const innerRadius = isPhone ? (isDuoOuter ? 58 : 74) : isDuoInner ? 36 : isIpad ? 26 : 14;
  const bezelRadius = innerRadius + bezelWidth;
  const outerRadius = bezelRadius + shellWidth;

  const titleSize = isPhone ? "58px" : isIpad ? "66px" : "54px";
  const subSize = isPhone ? "27px" : isIpad ? "31px" : "24px";

  // Authentic physical buttons + antenna lines + camera / hinge cap details per device family.
  let hardwareDetails = "";
  if (isPhone) {
    hardwareDetails = `
      <div class="hw-btn left action"></div>
      <div class="hw-btn left vol-up"></div>
      <div class="hw-btn left vol-dn"></div>
      <div class="hw-btn right power"></div>
      ${isDuoOuter ? "" : '<div class="hw-btn right cam-ctrl"></div>'}
      <div class="antenna top-left"></div>
      <div class="antenna top-right"></div>
      <div class="antenna bot-left"></div>
      <div class="antenna bot-right"></div>
    `;
  } else if (isDuoInner) {
    // Subtle physical hinge caps strictly on the outer top/bottom metallic rim (never over the display).
    hardwareDetails = `
      <div class="hw-btn top vol-up-h"></div>
      <div class="hw-btn top vol-dn-h"></div>
      <div class="hw-btn right power-duo"></div>
      <div class="hinge-cap top"></div>
      <div class="hinge-cap bottom"></div>
      <div class="antenna top-left"></div>
      <div class="antenna top-right"></div>
      <div class="antenna bot-left"></div>
      <div class="antenna bot-right"></div>
    `;
  } else if (isIpad) {
    hardwareDetails = `
      <div class="hw-btn top ipad-power"></div>
      <div class="hw-btn right ipad-vol-up"></div>
      <div class="hw-btn right ipad-vol-dn"></div>
      <div class="ipad-cam"></div>
    `;
  }

  // Authentic iOS Home Indicator pill on mobile/tablet screens (and clean status bar on mobile Web).
  const homeIndicatorColor = dark ? "rgba(255,255,255,0.82)" : "rgba(20,20,18,0.78)";
  const showHomePill = isPhone || isIpad || isDuoInner;
  const homePillWidth = isIpad ? "34%" : isDuoInner ? "26%" : "36%";
  const homeIndicator = showHomePill
    ? `<div class="home-indicator" style="width:${homePillWidth}; background:${homeIndicatorColor};"></div>`
    : "";

  const mobileWebOverlay = isMobileWeb
    ? `<div class="fake-ios-status">
         <span class="time">9:41</span>
         <span class="island"></span>
         <span class="icons">
           <svg width="56" height="16" viewBox="0 0 56 16" fill="none">
             <rect x="0" y="9" width="3" height="5" rx="1" fill="currentColor"/>
             <rect x="4.5" y="6.5" width="3" height="7.5" rx="1" fill="currentColor"/>
             <rect x="9" y="4" width="3" height="10" rx="1" fill="currentColor"/>
             <rect x="13.5" y="1.5" width="3" height="12.5" rx="1" fill="currentColor"/>
             <path d="M23 11.5a1.5 1.5 0 1 0 3 0 1.5 1.5 0 0 0-3 0zm-2.8-2.6a5.6 5.6 0 0 1 8.6 0l-1.2 1.2a3.9 3.9 0 0 0-6.2 0l-1.2-1.2zm-2.6-2.6a9.3 9.3 0 0 1 13.8 0l-1.2 1.2a7.6 7.6 0 0 0-11.4 0l-1.2-1.2z" fill="currentColor"/>
             <rect x="36" y="2.5" width="17" height="10.5" rx="3" stroke="currentColor" stroke-width="1.3" opacity="0.5"/>
             <rect x="38" y="4.5" width="13" height="6.5" rx="1.4" fill="#30D158"/>
             <rect x="54" y="6" width="1.8" height="3.5" rx="0.9" fill="currentColor" opacity="0.5"/>
           </svg>
         </span>
       </div>`
    : "";

  if (isDesktop) {
    // Authentic macOS Tahoe desktop environment: translucent menu bar + rounded native window + ambient wallpaper.
    const desktopWall = dark
      ? "radial-gradient(120% 100% at 15% 0%, #262925 0%, #151715 48%, #0C0D0C 100%)"
      : "radial-gradient(120% 100% at 15% 0%, #F4EFE3 0%, #E7E2D6 48%, #D8D2C5 100%)";
    const menuBg = dark ? "rgba(22, 23, 21, 0.72)" : "rgba(246, 244, 238, 0.74)";
    const menuInk = dark ? "rgba(235, 233, 227, 0.92)" : "rgba(26, 26, 23, 0.90)";
    const winChromeBg = dark ? "#1A1B19" : "#EAE7DF";
    const winStroke = dark ? "rgba(255,255,255,0.14)" : "rgba(28,28,25,0.14)";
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
    display: flex; flex-direction: column; align-items: center;
    padding: 58px 82px 54px; gap: 36px;
  }
  .copy { text-align: center; display: flex; flex-direction: column; gap: 12px; }
  h1 { font-size: ${titleSize}; font-weight: 650; letter-spacing: -0.03em; line-height: 1.08; }
  p { font-size: ${subSize}; font-weight: 420; color: ${mute}; }
  .mac-screen {
    flex: 1; min-height: 0; width: 100%; max-width: 2660px;
    border-radius: 26px; overflow: hidden;
    background: ${desktopWall};
    box-shadow: ${shadow}, inset 0 0 0 1.5px ${shellRim};
    display: flex; flex-direction: column;
    position: relative;
  }
  .menubar {
    height: 38px; flex: 0 0 38px;
    background: ${menuBg};
    backdrop-filter: blur(20px);
    border-bottom: 1px solid ${winStroke};
    display: flex; align-items: center; justify-content: space-between;
    padding: 0 22px; color: ${menuInk};
    font-size: 14px; font-weight: 500;
  }
  .mb-left, .mb-right { display: flex; align-items: center; gap: 20px; }
  .mb-app { font-weight: 700; }
  .win-stage {
    flex: 1; min-height: 0; padding: 26px 34px 30px;
    display: flex; align-items: center; justify-content: center;
  }
  .mac-win {
    height: 100%; max-width: 100%;
    border-radius: 16px; overflow: hidden;
    display: flex; flex-direction: column;
    background: ${dark ? "#111211" : "#ECEAE3"};
    box-shadow: 0 36px 90px rgba(0,0,0,${dark ? "0.68" : "0.24"}), 0 0 0 1px ${winStroke};
  }
  .winbar {
    height: 36px; flex: 0 0 36px;
    background: ${winChromeBg};
    border-bottom: 1px solid ${winStroke};
    display: flex; align-items: center; gap: 9px; padding: 0 16px;
    position: relative;
  }
  .dot { width: 12px; height: 12px; border-radius: 50%; display: inline-block; box-shadow: inset 0 0 0 0.5px rgba(0,0,0,0.18); }
  .d1 { background: #FF5F56; } .d2 { background: #FFBD2E; } .d3 { background: #27C93F; }
  .wintitle {
    position: absolute; left: 50%; transform: translateX(-50%);
    font-size: 13px; font-weight: 600; color: ${mute};
  }
  .win-body { flex: 1; min-height: 0; display: flex; align-items: center; justify-content: center; overflow: hidden; }
  .win-body img { display: block; height: 100%; width: auto; max-width: 100%; max-height: 100%; object-fit: contain; }
</style></head>
<body>
  <div class="stage">
    <div class="copy">
      <h1>${title}</h1>
      <p>${sub}</p>
    </div>
    <div class="mac-screen">
      <div class="menubar">
        <div class="mb-left">
          <span></span><span class="mb-app">Orb</span><span>File</span><span>Edit</span><span>View</span><span>Session</span><span>Window</span>
        </div>
        <div class="mb-right">
          <span>Mitosis · 4 devices</span><span>100%</span><span>Mon Dec 14 &nbsp;9:41 AM</span>
        </div>
      </div>
      <div class="win-stage">
        <div class="mac-win">
          <div class="winbar">
            <span class="dot d1"></span><span class="dot d2"></span><span class="dot d3"></span>
            <span class="wintitle">Orb — MacBook Pro</span>
          </div>
          <div class="win-body">
            <img src="data:image/png;base64,${imgB64}" />
          </div>
        </div>
      </div>
    </div>
  </div>
</body></html>`;
  }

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
    display: flex; flex-direction: column; align-items: center;
    padding: ${isPhone ? "96px 64px 52px" : isIpad ? "82px 76px 56px" : "66px 80px 56px"};
    gap: ${isPhone ? "54px" : "40px"};
  }
  .copy {
    text-align: center; max-width: ${isPhone ? "94%" : "82%"};
    display: flex; flex-direction: column; gap: 14px;
  }
  h1 { font-size: ${titleSize}; font-weight: 650; letter-spacing: -0.03em; line-height: 1.08; color: ${fg}; }
  p { font-size: ${subSize}; font-weight: 420; letter-spacing: -0.01em; line-height: 1.34; color: ${mute}; }
  .device-wrap {
    flex: 1; min-height: 0; width: 100%;
    display: flex; align-items: center; justify-content: center;
    padding: 12px 18px;
  }
  .chassis {
    position: relative;
    height: 100%; max-width: 100%; max-height: 100%;
    padding: ${shellWidth}px;
    border-radius: ${outerRadius}px;
    background: ${titaniumShell};
    box-shadow: ${shadow}, inset 0 0 0 1.5px ${shellRim}, 0 0 0 1px ${shellOuterStroke};
    display: flex;
  }
  .bezel {
    position: relative;
    flex: 1; min-height: 0;
    padding: ${bezelWidth}px;
    border-radius: ${bezelRadius}px;
    background: #080808;
    box-shadow: inset 0 0 0 1px rgba(255,255,255,0.08);
    display: flex;
  }
  .screen {
    position: relative;
    flex: 1; min-height: 0;
    border-radius: ${innerRadius}px;
    overflow: hidden;
    display: flex; align-items: center; justify-content: center;
    background: ${dark ? "#111211" : "#ECEAE3"};
    box-shadow: inset 0 0 0 0.75px rgba(255,255,255,0.06);
  }
  .screen img {
    display: block;
    max-width: 100%; max-height: 100%;
    width: auto; height: 100%;
    object-fit: contain;
  }
  .screen-sheen {
    position: absolute; inset: 0; pointer-events: none;
    border-radius: ${innerRadius}px;
    background: linear-gradient(135deg, rgba(255,255,255,0.045) 0%, rgba(255,255,255,0) 34%);
  }
  .home-indicator {
    position: absolute; bottom: ${isIpad ? "12px" : "10px"}; left: 50%;
    transform: translateX(-50%);
    height: ${isIpad ? "6px" : "7px"};
    border-radius: 999px;
    pointer-events: none;
    opacity: 0.85;
  }
  /* Physical hardware buttons */
  .hw-btn {
    position: absolute;
    background: ${buttonMetal};
    box-shadow: inset 0 0 0 0.75px ${shellRim}, 0 1px 3px rgba(0,0,0,0.45);
  }
  .hw-btn.left { left: -6px; width: 6px; border-radius: 4px 0 0 4px; }
  .hw-btn.right { right: -6px; width: 6px; border-radius: 0 4px 4px 0; }
  .hw-btn.top { top: -6px; height: 6px; border-radius: 4px 4px 0 0; }
  .action { top: 17%; height: 3.4%; }
  .vol-up { top: 23.5%; height: 6.4%; }
  .vol-dn { top: 31.8%; height: 6.4%; }
  .power { top: 26%; height: 9.2%; }
  .cam-ctrl { top: 61%; height: 6.2%; opacity: 0.85; }
  .vol-up-h { left: 10%; width: 5.5%; }
  .vol-dn-h { left: 16.5%; width: 5.5%; }
  .power-duo { top: 22%; height: 9%; }
  .ipad-power { right: 6.5%; width: 5.5%; }
  .ipad-vol-up { top: 7%; height: 4.5%; }
  .ipad-vol-dn { top: 12.6%; height: 4.5%; }
  .ipad-cam {
    position: absolute; top: 10px; left: 50%; transform: translateX(-50%);
    width: 12px; height: 12px; border-radius: 50%;
    background: radial-gradient(circle at 38% 38%, #283652 0%, #0D111A 55%, #040507 100%);
    box-shadow: inset 0 0 0 1px rgba(255,255,255,0.14);
  }
  .hinge-cap {
    position: absolute; left: 50%; transform: translateX(-50%);
    width: 68px; height: ${shellWidth}px;
    background: linear-gradient(90deg, rgba(0,0,0,0.28), rgba(255,255,255,0.18), rgba(0,0,0,0.28));
    border-radius: 3px;
  }
  .hinge-cap.top { top: 0; }
  .hinge-cap.bottom { bottom: 0; }
  .antenna {
    position: absolute; width: ${shellWidth}px; height: 7px;
    background: rgba(120,120,115,0.35);
  }
  .antenna.top-left { left: 0; top: 11%; }
  .antenna.top-right { right: 0; top: 11%; }
  .antenna.bot-left { left: 0; bottom: 11%; }
  .antenna.bot-right { right: 0; bottom: 11%; }
  .fake-ios-status {
    position: absolute; top: 0; left: 0; right: 0; height: 64px;
    display: flex; align-items: center; justify-content: space-between;
    padding: 14px 36px 0;
    color: ${dark ? "#FFFFFF" : "#111211"};
    font-size: 20px; font-weight: 600;
    pointer-events: none;
  }
  .fake-ios-status .island {
    width: 156px; height: 42px; border-radius: 999px; background: #000;
  }
</style></head>
<body>
  <div class="stage">
    <div class="copy">
      <h1>${title}</h1>
      <p>${sub}</p>
    </div>
    <div class="device-wrap">
      <div class="chassis">
        ${hardwareDetails}
        <div class="bezel">
          <div class="screen">
            <img src="data:image/png;base64,${imgB64}" />
            ${mobileWebOverlay}
            ${homeIndicator}
            <div class="screen-sheen"></div>
          </div>
        </div>
      </div>
    </div>
  </div>
</body></html>`;
}

// Target output dimensions (exact App Store Connect requirements for iPhone 6.9" & iPad 13").
const SPECS = {
  "iphone-6.9":       { width: 1320, height: 2868 },
  "ipad-13":          { width: 2064, height: 2752 },
  "iphone-duo-outer": { width: 1500, height: 2400 },
  "iphone-duo-inner": { width: 2880, height: 2160 },
  "desktop":          { width: 2880, height: 1960 },
  "web":              { width: 2880, height: 1960 },
};

const jobs = [];
for (const [kind, spec] of Object.entries(SPECS)) {
  const srcDir = path.join(rootDir, kind);
  if (!fs.existsSync(srcDir)) continue;
  for (const name of fs.readdirSync(srcDir).filter(f => f.endsWith(".png")).sort()) {
    const isMobileWeb = kind === "web" && name.includes("mobile");
    const effectiveKind = isMobileWeb ? "iphone-6.9" : kind;
    const effectiveSpec = SPECS[effectiveKind];
    const scene = detectScene(name);
    const dark = !name.includes("light");
    const copy = COPY[scene] || COPY.chat;
    jobs.push({
      src: path.join(srcDir, name),
      dst: path.join(framedDir, kind, name),
      kind: effectiveKind,
      width: effectiveSpec.width,
      height: effectiveSpec.height,
      dark,
      isMobileWeb,
      title: copy.title,
      sub: copy.sub,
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
    const html = buildHTML({
      imgB64, kind: job.kind, dark: detectedDark,
      title: job.title, sub: job.sub, isMobileWeb: job.isMobileWeb,
    });
    await cdp.send("Emulation.setDeviceMetricsOverride", {
      width: job.width, height: job.height, deviceScaleFactor: 1, mobile: false,
    }, sessionId);
    await cdp.send("Page.setDocumentContent", { frameId: targetId, html }, sessionId);
    await new Promise(r => setTimeout(r, 120));
    const { data } = await cdp.send("Page.captureScreenshot", { format: "png" }, sessionId);
    fs.writeFileSync(job.dst, Buffer.from(data, "base64"));
    console.log(`Framed ${path.relative(rootDir, job.dst)} (${job.width}x${job.height})`);
  }
} finally {
  cdp.close();
  chrome.kill("SIGTERM");
  await new Promise(r => setTimeout(r, 250));
  try { fs.rmSync(userDataDir, { recursive: true, force: true, maxRetries: 3, retryDelay: 150 }); } catch {}
}
