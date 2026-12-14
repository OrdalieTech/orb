#!/usr/bin/env node
// Zero-dependency programmatic hardware-frame compositor for Orb App Store & docs screenshots.
// Wraps raw captures (iPhone 6.9", iPad 13", iPhone Duo folded & unfolded, Desktop, Web) into
// crisp studio-framed marketing cards at exact App Store / Retina pixel dimensions.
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

function buildHTML({ imgB64, kind, dark, title, sub }) {
  const bg = dark
    ? "radial-gradient(120% 90% at 50% 0%, #1C1D1B 0%, #111211 58%, #0B0C0B 100%)"
    : "radial-gradient(120% 90% at 50% 0%, #F7F5EE 0%, #ECEAE3 62%, #E1DDD3 100%)";
  const fg = dark ? "#E5E3DD" : "#1C1C19";
  const mute = dark ? "#9E9B93" : "#575653";
  const bezelBg = dark ? "#1A1B1A" : "#1B1C1B";
  const bezelRing = dark ? "rgba(255,255,255,0.16)" : "rgba(0,0,0,0.22)";
  const shadow = dark
    ? "0 46px 110px rgba(0,0,0,0.72), 0 12px 32px rgba(0,0,0,0.55)"
    : "0 40px 95px rgba(28,28,25,0.22), 0 10px 26px rgba(28,28,25,0.14)";

  const isPhone = kind === "iphone-6.9" || kind === "iphone-duo-outer";
  const isDuoInner = kind === "iphone-duo-inner";
  const isIpad = kind === "ipad-13";
  const isDesktop = kind === "desktop" || kind === "web";

  const framePadding = isPhone ? "16px" : isDuoInner ? "18px" : isIpad ? "22px" : "0px";
  const outerRadius = isPhone ? "68px" : isDuoInner ? "46px" : isIpad ? "42px" : "18px";
  const innerRadius = isPhone ? "54px" : isDuoInner ? "30px" : isIpad ? "24px" : "0px";

  const titleSize = isPhone ? "56px" : isIpad ? "66px" : "52px";
  const subSize = isPhone ? "27px" : isIpad ? "32px" : "24px";

  const windowBar = isDesktop
    ? `<div class="winbar">
         <span class="dot d1"></span><span class="dot d2"></span><span class="dot d3"></span>
         <span class="wintitle">Orb</span>
       </div>`
    : "";

  const hingeLine = isDuoInner ? `<div class="hinge"></div>` : "";

  return `<!doctype html>
<html><head><meta charset="utf-8"><style>
  * { box-sizing: border-box; margin: 0; padding: 0; }
  html, body {
    width: 100%; height: 100%; overflow: hidden;
    background: ${bg};
    color: ${fg};
    font-family: -apple-system, BlinkMacSystemFont, "SF Pro Display", "Inter", system-ui, sans-serif;
    -webkit-font-smoothing: antialiased;
  }
  .stage {
    width: 100%; height: 100%;
    display: flex; flex-direction: column; align-items: center;
    padding: ${isPhone ? "108px 72px 54px" : isIpad ? "92px 84px 64px" : isDuoInner ? "72px 84px 58px" : "68px 88px 64px"};
    gap: ${isPhone ? "64px" : "44px"};
  }
  .copy {
    text-align: center;
    max-width: ${isPhone ? "96%" : "82%"};
    display: flex; flex-direction: column; gap: 14px;
  }
  h1 {
    font-size: ${titleSize};
    font-weight: 650;
    letter-spacing: -0.03em;
    line-height: 1.08;
    color: ${fg};
  }
  p {
    font-size: ${subSize};
    font-weight: 420;
    letter-spacing: -0.01em;
    line-height: 1.35;
    color: ${mute};
  }
  .device-wrap {
    flex: 1; min-height: 0; width: 100%;
    display: flex; align-items: center; justify-content: center;
    overflow: hidden;
  }
  .device {
    position: relative;
    height: 100%;
    max-width: 100%; max-height: 100%;
    padding: ${framePadding};
    background: ${bezelBg};
    border-radius: ${outerRadius};
    box-shadow: ${shadow}, inset 0 0 0 2px ${bezelRing};
    display: flex; flex-direction: column;
    overflow: hidden;
  }
  .winbar {
    height: 36px; flex: 0 0 36px;
    background: ${dark ? "#191A18" : "#E6E3DA"};
    border-bottom: 1px solid ${dark ? "rgba(255,255,255,0.08)" : "rgba(0,0,0,0.08)"};
    display: flex; align-items: center; gap: 8px; padding: 0 16px;
    position: relative;
  }
  .dot { width: 12px; height: 12px; border-radius: 50%; display: inline-block; }
  .d1 { background: #FF5F56; } .d2 { background: #FFBD2E; } .d3 { background: #27C93F; }
  .wintitle {
    position: absolute; left: 50%; transform: translateX(-50%);
    font-size: 13px; font-weight: 600; color: ${mute}; letter-spacing: 0.01em;
  }
  .screen {
    position: relative;
    flex: 1; min-height: 0;
    border-radius: ${innerRadius};
    overflow: hidden;
    display: flex;
    align-items: center;
    justify-content: center;
    background: ${dark ? "#111211" : "#ECEAE3"};
  }
  .screen img {
    display: block;
    max-width: 100%; max-height: 100%;
    width: auto; height: 100%;
    object-fit: contain;
  }
  .hinge {
    position: absolute; top: 0; bottom: 0; left: 50%; width: 2px;
    transform: translateX(-50%);
    background: linear-gradient(90deg, rgba(0,0,0,0.06), rgba(255,255,255,0.05), rgba(0,0,0,0.06));
    pointer-events: none;
  }
</style></head>
<body>
  <div class="stage">
    <div class="copy">
      <h1>${title}</h1>
      <p>${sub}</p>
    </div>
    <div class="device-wrap">
      <div class="device">
        ${windowBar}
        <div class="screen">
          <img src="data:image/png;base64,${imgB64}" />
          ${hingeLine}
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
    // Skip mobile web inside desktop web spec (handled with iPhone spec if present).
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
    // Auto-detect dark vs light appearance from the screenshot's actual canvas luminance so
    // physical device captures (which may be in Light or Dark mode) always get a matching backdrop.
    await cdp.send("Page.setDocumentContent", {
      frameId: targetId,
      html: `<img id="i" src="data:image/png;base64,${imgB64}">`,
    }, sessionId);
    // Sample the top-left chrome strip (not the terminal canvas) so Light-mode Terminal shots
    // still receive the matching warm paper studio backdrop.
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
    const html = buildHTML({ imgB64, kind: job.kind, dark: detectedDark, title: job.title, sub: job.sub });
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
