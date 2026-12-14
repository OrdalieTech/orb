#!/usr/bin/env node
// Zero-dependency CDP screenshot capture for Orb Web (Desktop & Mobile viewports, Dark & Light)
// using Orb's built-in synthetic `?mock=1` dataset (zero personal/client data).
import { spawn } from "node:child_process";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, "../..");
const distDir = fs.existsSync(path.join(repoRoot, ".tools/browser/index.html"))
  ? path.join(repoRoot, ".tools/browser")
  : path.join(repoRoot, "platforms/browser/web/dist");
const outDir = process.argv[2] || path.join(repoRoot, "dist/screenshots/web");
fs.mkdirSync(outDir, { recursive: true });

if (!fs.existsSync(path.join(distDir, "index.html"))) {
  console.error(`Missing ${distDir}/index.html — run 'make browser-dist' first.`);
  process.exit(1);
}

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
  for (const p of candidates) {
    if (fs.existsSync(p)) return p;
  }
  throw new Error("No Chromium/Chrome browser found (set CHROME_PATH).");
}

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "application/javascript; charset=utf-8",
  ".mjs": "application/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".woff2": "font/woff2",
  ".json": "application/json",
  ".wasm": "application/wasm",
};

const server = http.createServer((req, res) => {
  const urlPath = (req.url || "/").split("?")[0];
  let filePath = path.join(distDir, urlPath === "/" ? "index.html" : urlPath);
  if (!fs.existsSync(filePath) || fs.statSync(filePath).isDirectory()) {
    filePath = path.join(distDir, "index.html");
  }
  const ext = path.extname(filePath).toLowerCase();
  res.writeHead(200, { "Content-Type": MIME[ext] || "application/octet-stream" });
  fs.createReadStream(filePath).pipe(res);
});

await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
const port = server.address().port;
const baseUrl = `http://127.0.0.1:${port}`;

const chromePath = findChrome();
const userDataDir = fs.mkdtempSync("/tmp/orb-shots-chrome-");
const chrome = spawn(chromePath, [
  "--headless=new",
  "--disable-gpu",
  "--no-sandbox",
  "--disable-dev-shm-usage",
  "--hide-scrollbars",
  "--remote-debugging-port=0",
  `--user-data-dir=${userDataDir}`,
  "about:blank",
], { stdio: ["ignore", "pipe", "pipe"] });

const wsUrl = await new Promise((resolve, reject) => {
  const timeout = setTimeout(() => reject(new Error("Timed out waiting for Chrome DevTools")), 20000);
  let stderr = "";
  chrome.stderr.on("data", chunk => {
    stderr += chunk.toString();
    const m = stderr.match(/DevTools listening on (ws:\/\/[^\s]+)/);
    if (m) { clearTimeout(timeout); resolve(m[1]); }
  });
  chrome.on("exit", code => {
    clearTimeout(timeout);
    reject(new Error(`Chrome exited (${code}): ${stderr.slice(-400)}`));
  });
});

class CDP {
  constructor(url) {
    this.ws = new WebSocket(url);
    this.id = 0;
    this.pending = new Map();
    this.ready = new Promise((resolve, reject) => {
      this.ws.addEventListener("open", resolve);
      this.ws.addEventListener("error", reject);
    });
    this.ws.addEventListener("message", ev => {
      const msg = JSON.parse(ev.data.toString());
      if (msg.id && this.pending.has(msg.id)) {
        const { resolve, reject } = this.pending.get(msg.id);
        this.pending.delete(msg.id);
        if (msg.error) reject(new Error(msg.error.message));
        else resolve(msg.result);
      }
    });
  }
  async send(method, params = {}, sessionId = undefined) {
    await this.ready;
    const id = ++this.id;
    const payload = sessionId ? { id, method, params, sessionId } : { id, method, params };
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      this.ws.send(JSON.stringify(payload));
    });
  }
  close() { this.ws.close(); }
}

const cdp = new CDP(wsUrl);
const { targetId } = await cdp.send("Target.createTarget", { url: "about:blank" });
const { sessionId } = await cdp.send("Target.attachToTarget", { targetId, flatten: true });
await cdp.send("Page.enable", {}, sessionId);
await cdp.send("Runtime.enable", {}, sessionId);

async function capture({ name, url, width, height, scale, dark, afterLoad }) {
  await cdp.send("Emulation.setDeviceMetricsOverride", {
    width, height, deviceScaleFactor: scale, mobile: width < 600,
  }, sessionId);
  await cdp.send("Emulation.setEmulatedMedia", {
    features: [{ name: "prefers-color-scheme", value: dark ? "dark" : "light" }],
  }, sessionId);
  await cdp.send("Page.navigate", { url }, sessionId);
  await new Promise(r => setTimeout(r, 2400));
  if (afterLoad) {
    await cdp.send("Runtime.evaluate", { expression: afterLoad, awaitPromise: true }, sessionId);
    await new Promise(r => setTimeout(r, 700));
  }
  const { data } = await cdp.send("Page.captureScreenshot", { format: "png" }, sessionId);
  const file = path.join(outDir, `${name}.png`);
  fs.writeFileSync(file, Buffer.from(data, "base64"));
  console.log(`Captured ${file} (${width * scale}x${height * scale})`);
}

try {
  await capture({
    name: "web-desktop-dark-chat",
    url: `${baseUrl}/?bench=1&demo=showcase&open=demo-tab-1&theme=dark`,
    width: 1440, height: 900, scale: 2, dark: true,
    afterLoad: `document.querySelectorAll('.transcript').forEach(el => { el.scrollTop = el.scrollHeight; })`,
  });
  await capture({
    name: "web-desktop-light-chat",
    url: `${baseUrl}/?bench=1&demo=showcase&open=demo-tab-1&theme=light`,
    width: 1440, height: 900, scale: 2, dark: false,
    afterLoad: `document.querySelectorAll('.transcript').forEach(el => { el.scrollTop = el.scrollHeight; })`,
  });
  await capture({
    name: "web-desktop-dark-split",
    url: `${baseUrl}/?bench=1&demo=showcase&open=split&theme=dark`,
    width: 1440, height: 900, scale: 2, dark: true,
    afterLoad: `document.querySelectorAll('.transcript').forEach(el => { el.scrollTop = el.scrollHeight; })`,
  });
  await capture({
    name: "web-desktop-dark-home",
    url: `${baseUrl}/?bench=1&demo=showcase&theme=dark`,
    width: 1440, height: 900, scale: 2, dark: true,
  });
  await capture({
    name: "web-desktop-dark-overview",
    url: `${baseUrl}/?bench=1&demo=showcase&open=overview&theme=dark`,
    width: 1440, height: 900, scale: 2, dark: true,
  });
  await capture({
    name: "web-mobile-dark-chat",
    url: `${baseUrl}/?bench=1&demo=showcase&open=demo-tab-1&theme=dark`,
    width: 430, height: 932, scale: 3, dark: true,
    afterLoad: `document.querySelectorAll('.transcript').forEach(el => { el.scrollTop = el.scrollHeight; })`,
  });
} finally {
  cdp.close();
  chrome.kill("SIGTERM");
  server.close();
  await new Promise(r => setTimeout(r, 250));
  try { fs.rmSync(userDataDir, { recursive: true, force: true, maxRetries: 3, retryDelay: 150 }); } catch {}
}
