#!/usr/bin/env node
// Automated Chromium headless performance benchmark for the static Svelte Orb web app.
// Drives real Chromium via CDP over raw WebSocket (zero npm dependencies!) against a local static
// server serving `.tools/browser` in `?bench=1` mode with heavy conversations (2,000 & 5,000 rows).
//
// Measures:
//   - Initial render time & mounted DOM node count for 2,000-row and 5,000-row conversations
//   - Sustained scroll smoothness (frame P50/P95/P99 & FPS across 60 rapid scroll steps)
//   - High-frequency token streaming (100 chunks @ 16ms) frame P50/P95/P99 & JS heap delta
//   - Tab switching latency & Overview / Command Palette / Interrupt interactive checks
//   - Optional screenshot capture (--screenshots <dir>) for visual inspection

import { spawn } from "node:child_process";
import { createServer } from "node:http";
import { existsSync, mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { extname, join, resolve } from "node:path";
import { homedir } from "node:os";
import { parseArgs } from "node:util";

const { values: args } = parseArgs({
  options: {
    dir: { type: "string", default: ".tools/browser" },
    rows: { type: "string", default: "2000,5000" },
    screenshots: { type: "string", default: "" },
  },
});

const staticDir = resolve(args.dir);
const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
  ".gz": "application/gzip",
};

function findChromium() {
  const candidates = [
    process.env.CHROME_PATH,
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
    "/Applications/Chromium.app/Contents/MacOS/Chromium",
    "/usr/bin/chromium",
    "/usr/bin/google-chrome",
  ].filter(Boolean);
  for (const c of candidates) if (existsSync(c)) return c;

  // Check Playwright browser cache
  for (const base of [join(homedir(), "Library/Caches/ms-playwright"), join(homedir(), ".cache/ms-playwright")]) {
    if (!existsSync(base)) continue;
    for (const d of readdirSync(base).sort().reverse()) {
      if (!d.startsWith("chromium")) continue;
      for (const rel of [
        "chrome-headless-shell-mac-arm64/chrome-headless-shell",
        "chrome-headless-shell-mac-x64/chrome-headless-shell",
        "chrome-headless-shell-linux64/chrome-headless-shell",
        "chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing",
        "chrome-linux/chrome",
      ]) {
        const p = join(base, d, rel);
        if (existsSync(p)) return p;
      }
    }
  }
  throw new Error("No Chromium / chrome-headless-shell binary found (set CHROME_PATH)");
}

function startStaticServer(dir) {
  return new Promise(resolveServer => {
    const server = createServer((req, res) => {
      const clean = (req.url || "/").split("?")[0];
      const filePath = join(dir, clean === "/" ? "index.html" : clean);
      if (!existsSync(filePath) || statSync(filePath).isDirectory()) {
        res.writeHead(404);
        res.end("not found");
        return;
      }
      res.writeHead(200, { "Content-Type": MIME[extname(filePath)] || "application/octet-stream" });
      res.end(readFileSync(filePath));
    });
    server.listen(0, "127.0.0.1", () => {
      const { port } = server.address();
      resolveServer({ server, url: `http://127.0.0.1:${port}` });
    });
  });
}

class CDP {
  constructor(wsUrl) {
    this.ws = new WebSocket(wsUrl);
    this.seq = 0;
    this.pending = new Map();
    this.ready = new Promise((ok, no) => {
      this.ws.onopen = ok;
      this.ws.onerror = no;
    });
    this.ws.onmessage = ({ data }) => {
      const msg = JSON.parse(data);
      if (msg.method === "Runtime.exceptionThrown") {
        console.error("PAGE EXCEPTION:", JSON.stringify(msg.params.exceptionDetails));
      } else if (msg.method === "Runtime.consoleAPICalled" && msg.params.type === "error") {
        console.error("CONSOLE ERROR:", msg.params.args.map(a => a.value ?? a.description).join(" "));
      }
      if (msg.id && this.pending.has(msg.id)) {
        const { ok, no } = this.pending.get(msg.id);
        this.pending.delete(msg.id);
        msg.error ? no(new Error(msg.error.message)) : ok(msg.result);
      }
    };
  }
  async send(method, params = {}) {
    await this.ready;
    const id = ++this.seq;
    return new Promise((ok, no) => {
      this.pending.set(id, { ok, no });
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }
  async eval(expression) {
    const res = await this.send("Runtime.evaluate", {
      expression,
      awaitPromise: true,
      returnByValue: true,
    });
    if (res.exceptionDetails) {
      throw new Error(res.exceptionDetails.exception?.description || res.exceptionDetails.text);
    }
    return res.result?.value;
  }
  close() {
    this.ws.close();
  }
}

function stats(arr) {
  if (!arr.length) return { p50: 0, p95: 0, p99: 0, max: 0, avg: 0 };
  const s = [...arr].sort((a, b) => a - b);
  const pick = q => +s[Math.min(s.length - 1, Math.floor(s.length * q))].toFixed(2);
  const avg = +(s.reduce((a, b) => a + b, 0) / s.length).toFixed(2);
  return { p50: pick(0.5), p95: pick(0.95), p99: pick(0.99), max: +s[s.length - 1].toFixed(2), avg };
}

const chromeBin = findChromium();
const { server, url } = await startStaticServer(staticDir);
const debugPort = 9333 + Math.floor(Math.random() * 500);
const chromeArgs = [
  ...(chromeBin.includes("chrome-headless-shell") ? [] : ["--headless=new"]),
  "--disable-gpu",
  "--no-sandbox",
  "--window-size=1360,860",
  `--remote-debugging-port=${debugPort}`,
  "about:blank",
];
const chrome = spawn(chromeBin, chromeArgs, { stdio: ["ignore", "ignore", "pipe"] });
let chromeErr = "";
chrome.stderr.on("data", d => (chromeErr += d));

let cdp;
try {
  // Wait for CDP endpoint
  let target;
  for (let i = 0; i < 60; i++) {
    try {
      const list = await (await fetch(`http://127.0.0.1:${debugPort}/json/list`)).json();
      target = list.find(t => t.type === "page");
      if (target) break;
    } catch {}
    await new Promise(r => setTimeout(r, 150));
  }
  if (!target) throw new Error("Timed out waiting for Chromium CDP:\n" + chromeErr);

  cdp = new CDP(target.webSocketDebuggerUrl);
  await cdp.send("Page.enable");
  await cdp.send("Runtime.enable");
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 1360, height: 860, deviceScaleFactor: 2, mobile: false });

  const rowCounts = args.rows.split(",").map(s => parseInt(s.trim(), 10)).filter(Boolean);
  const results = {};

  for (const rowCount of rowCounts) {
    console.error(`[bench] measuring ${rowCount} rows...`);
    const tNav = performance.now();
    await cdp.send("Page.navigate", { url: `${url}/?bench=1&rows=${rowCount}&open=heavy` });
    await cdp.eval(`new Promise((resolve, reject) => {
      const deadline = Date.now() + 12000;
      const check = () => {
        if (document.querySelectorAll(".carousel-card.active .virt-row").length > 5 && window.__orbBench) resolve();
        else if (Date.now() > deadline) reject(new Error("timeout waiting for .virt-row; html=" + document.body.innerHTML.slice(0, 400)));
        else setTimeout(check, 20);
      };
      check();
    })`);
    const mountMs = +(performance.now() - tNav).toFixed(1);

    const domSnapshot = await cdp.eval(`({
      totalElements: document.querySelectorAll("*").length,
      mountedRows: document.querySelectorAll(".virt-row").length,
      heapMB: performance.memory ? +(performance.memory.usedJSHeapSize / 1048576).toFixed(2) : null,
    })`);

    // Scroll benchmark: 60 steps across the full scrollHeight measuring real rAF frame times
    const scrollFrames = await cdp.eval(`new Promise(resolve => {
      const el = document.querySelector(".carousel-card.active .transcript");
      const max = el.scrollHeight - el.clientHeight;
      const frames = [];
      let step = 0, last = performance.now();
      function next() {
        const now = performance.now();
        if (step > 0) frames.push(now - last);
        last = now;
        if (step >= 60) return resolve(frames);
        el.scrollTop = Math.round((max * (60 - step)) / 60);
        step++;
        requestAnimationFrame(next);
      }
      requestAnimationFrame(next);
    })`);

    // Streaming burst benchmark: 100 token chunks at 16ms while pinned to bottom
    const streamResult = await cdp.eval(`(async () => {
      const el = document.querySelector(".carousel-card.active .transcript");
      el.scrollTop = el.scrollHeight;
      await new Promise(r => requestAnimationFrame(r));
      const frames = [];
      let running = true, last = performance.now();
      function track() {
        const now = performance.now();
        frames.push(now - last);
        last = now;
        if (running) requestAnimationFrame(track);
      }
      requestAnimationFrame(track);
      await window.__orbBench.startStreamBurst("tab-heavy", 100, 16);
      running = false;
      await new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
      if (!el.innerText.includes('token_99')) throw new Error('Final token missing from the active transcript');
      return {
        frames,
        mountedRowsAfter: document.querySelectorAll(".virt-row").length,
        heapMBAfter: performance.memory ? +(performance.memory.usedJSHeapSize / 1048576).toFixed(2) : null,
      };
    })()`);

    results[`rows_${rowCount}`] = {
      mountMs,
      ...domSnapshot,
      scrollFrameMs: stats(scrollFrames),
      streamFrameMs: stats(streamResult.frames),
      mountedRowsAfterStream: streamResult.mountedRowsAfter,
      heapMBAfterStream: streamResult.heapMBAfter,
    };
  }

  // Interactive E2E assertions: TUI shortcuts (incl. AZERTY Ctrl+M), global Esc on every modal,
  // and sending messages even when Notification.requestPermission() returns undefined (Safari).
  await cdp.eval(`localStorage.clear()`);
  await cdp.send("Page.navigate", { url: `${url}/?bench=1&rows=200&open=heavy` });
  await cdp.eval(`new Promise((r, no) => { const dl = Date.now() + 8000; const c = () => document.querySelector(".virt-row") ? r() : Date.now() > dl ? no(new Error("timeout")) : setTimeout(c, 25); c(); })`);
  const interactive = await cdp.eval(`(async () => {
    const wait = (ms = 60) => new Promise(r => setTimeout(r, ms));
    const press = (key, opts = {}) => {
      const target = document.activeElement || document.body;
      target.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...opts }));
    };

    // 1. Ctrl+M on AZERTY keyboard (e.code === "Semicolon", e.key === "m") opens Model Deck; Esc closes even when blurred.
    const counts = window.__orbBench.requests;
    const before = { ...counts };
    press("m", { code: "Semicolon", ctrlKey: true });
    await wait();
    const azertyModelOpened = !!document.querySelector(".deck");
    const singlePickerLoad = ["models", "providers", "accounts"].every(k => counts[k] === (before[k] || 0) + 1);
    document.activeElement?.blur?.();
    press("Escape", { code: "Escape" });
    await wait();
    const modelClosedOnEsc = !document.querySelector(".deck");

    // 2. Ctrl+P opens Command Palette; Esc closes.
    press("p", { code: "KeyP", ctrlKey: true });
    await wait();
    const ctrlPOpened = !!document.querySelector(".sheet.wide");
    document.activeElement?.blur?.();
    press("Escape", { code: "Escape" });
    await wait();
    const palClosedOnEsc = !document.querySelector(".sheet.wide");

    const editor = document.querySelector('.carousel-card.active [data-prompt-key="tab-heavy"] .prompt-input');
    function typeIn(field, text) {
      field.value = text;
      field.dispatchEvent(new Event("input", { bubbles: true }));
    }
    editor.focus();
    typeIn(editor, "keep my draft");
    editor.setSelectionRange(2, 6);
    const fileCalls = () => (counts["fs.find"] || 0) + (counts["fs.list"] || 0);
    const initialCalls = fileCalls();
    press("k", { metaKey: true });
    await wait(0);
    const field = document.querySelector("dialog.launcher[open] input");
    const goFocused = field === document.activeElement && field.getAttribute("aria-label") === "Go to";
    const peerSquare = document.querySelector("#pal-0 .led");
    const conversationColor = peerSquare && getComputedStyle(peerSquare).backgroundColor !== "rgba(0, 0, 0, 0)";
    press("PageDown");
    await wait(0);
    const advanced = Number(document.querySelector('#pal-list .on')?.dataset.index) > 1;
    press("PageUp");
    await wait(0);
    const pages = advanced && document.querySelector('#pal-list .on')?.id === 'pal-0';
    typeIn(field, "split");
    await wait(0);
    press("ArrowDown");
    await wait(0);
    const activeRow = () => document.querySelector("#pal-list .on");
    const selected = activeRow();
    document.querySelector("#pal-list .sheet-row").dispatchEvent(new PointerEvent("pointermove", { bubbles: true }));
    await window.__orbBench.startStreamBurst("tab-heavy", 2, 10);
    await wait(200);
    const selectionStable = selected?.id === "pal-1" && selected === activeRow() && field.value === "split";
    press("p", { ctrlKey: true });
    await wait(0);
    const ctrlPNavigates = activeRow()?.id === "pal-0";
    press("t", { metaKey: true });
    await wait(0);
    const newFocused = field === document.activeElement && field.getAttribute("aria-label") === "New tab" &&
      field.value === "" && activeRow()?.textContent.includes("New chat") && document.querySelectorAll(".sheet.wide").length === 1;
    const localOnly = fileCalls() === initialCalls;
    typeIn(field, "@shared:todo");
    await wait(280);
    const scopedFind = fileCalls() === initialCalls + 1 && activeRow()?.textContent.includes("todo.md");
    press("Tab");
    await wait(0);
    const pathCompleted = field.value === "@shared:notes/todo.md";
    press("k", { metaKey: true });
    await wait(0);
    const goAgain = field === document.activeElement && field.value === "" && field.getAttribute("aria-label") === "Go to";
    press("Escape");
    await wait(220);
    const draftRestored = document.activeElement === editor && editor.value === "keep my draft" &&
      editor.selectionStart === 2 && editor.selectionEnd === 6 && fileCalls() === initialCalls + 1;
    typeIn(editor, "");
    editor.blur();

    // 3. ? opens Keyboard Shortcuts (even with no input inside); Esc closes reliably.
    document.activeElement?.blur?.();
    press("?", { code: "Slash", shiftKey: true });
    await wait();
    const shortcuts = '[role="dialog"][aria-label="Keyboard shortcuts"]';
    const shortcutsOpened = document.querySelector(shortcuts)?.innerText.includes("Workspace & tabs") && !!document.querySelector(shortcuts + ' .kbd-row');
    press("Escape", { code: "Escape" });
    await wait();
    const shortcutsClosedOnEsc = !document.querySelector(shortcuts);

    // 4. Shift+Tab cycles reasoning level.
    const beforeLit = document.querySelectorAll(".meter i.lit").length;
    press("Tab", { code: "Tab", shiftKey: true });
    await wait();
    const afterLit = document.querySelectorAll(".meter i.lit").length;
    const shiftTabCycled = beforeLit !== afterLit;

    // 5. Ctrl+O expands & collapses tool outputs.
    press("o", { code: "KeyO", ctrlKey: true });
    await wait(100);
    const expandedCount = document.querySelectorAll(".act-pane, .run-body").length;
    press("o", { code: "KeyO", ctrlKey: true });
    await wait(100);
    const collapsedCount = document.querySelectorAll(".act-pane, .run-body").length;

    // 6. Sending a message works even when Notification.requestPermission() returns undefined (Safari).
    const origNotif = window.Notification;
    Object.defineProperty(window, "Notification", {
      configurable: true,
      value: { permission: "default", requestPermission: () => undefined },
    });
    const ta = document.querySelector('.carousel-card.active [data-prompt-key="tab-heavy"] .prompt-input');
    ta.focus();
    ta.value = "bench send test safari";
    ta.dispatchEvent(new Event("input", { bubbles: true }));
    await wait();
    ta.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", code: "Enter", bubbles: true, cancelable: true }));
    await wait(120);
    const sentCleared = ta.value === "";
    const sentRendered = document.querySelector('.carousel-card.active .transcript').innerText.includes('bench send test safari');
    Object.defineProperty(window, "Notification", { configurable: true, value: origNotif });

    return {
      azertyModelOpened,
      singlePickerLoad,
      singleEditor: document.querySelectorAll('[data-prompt-key="tab-heavy"]').length === 1,
      modelClosedOnEsc,
      ctrlPOpened,
      goFocused, conversationColor, pages, selectionStable, ctrlPNavigates, newFocused, localOnly, scopedFind, pathCompleted, goAgain, draftRestored,
      palClosedOnEsc,
      shortcutsOpened,
      shortcutsClosedOnEsc,
      shiftTabCycled,
      ctrlOToggled: expandedCount > 0 && collapsedCount === 0,
      sentCleared,
      sentRendered,
    };
  })()`);
  await cdp.eval(`(() => {
    const input = document.querySelector('.carousel-card.active .prompt-input');
    input.focus();
    input.value = 'resize draft';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    input.setSelectionRange(2, 5);
    window.__orbBench.editor = input;
  })()`);
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 320, height: 640, deviceScaleFactor: 2, mobile: true });
  interactive.retainedEditor = await cdp.eval(`(async () => {
    await new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
    const input = window.__orbBench.editor;
    return input === document.activeElement && input.clientWidth > 0 && input.value === 'resize draft' &&
      input.selectionStart === 2 && input.selectionEnd === 5 && document.querySelectorAll('.transcript').length === 1;
  })()`);
  await cdp.send("Page.navigate", { url: `${url}/?bench=1&demo=running&open=tab-running` });
  Object.assign(interactive, await cdp.eval(`(async () => {
    const frame = () => new Promise(requestAnimationFrame);
    const deadline = Date.now() + 8000;
    while (!document.querySelector('.prompt-deck[data-prompt-key="tab-running"]')) {
      if (Date.now() > deadline) throw new Error("running prompt not mounted");
      await frame();
    }
    await frame();
    const input = [...document.querySelectorAll('[data-prompt-key="tab-running"] .prompt-input')].find(el => el.clientWidth);
    input.focus();
    input.value = 'next request';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await frame();
    const bar = input.closest('form').querySelector('.deck-bar');
    const centers = [...bar.querySelectorAll('button')].map(button => {
      const r = button.getBoundingClientRect();
      return r.y + r.height / 2;
    });
    const singleRow = !!bar.querySelector('.deck-queue') && bar.scrollWidth <= bar.clientWidth && Math.max(...centers) - Math.min(...centers) < 1;
    window.__orbBench.triggerInterrupt(true, '1 / 2');
    await frame();
    document.querySelector('dialog.interrupt .choice').click();
    window.__orbBench.triggerInterrupt(true, '2 / 2');
    await frame();
    const panel = document.querySelector('dialog.interrupt:modal');
    const freshQuestion = !panel.querySelector('.choice[aria-pressed=true]');
    const takeover = panel?.clientHeight === innerHeight && panel.clientWidth === innerWidth;
    panel.querySelector('.choice').click();
    await frame();
    const checked = !!panel.querySelector('.choice[aria-pressed=true]');
    panel.querySelector('button[type=submit]').click();
    await frame();
    while (panel.isConnected && Date.now() < deadline) await frame();
    const promptRestored = document.activeElement === input && input.value === 'next request';
    window.__orbBench.showImages('tab-running');
    while (document.querySelectorAll('.pic-btn').length < 3 && Date.now() < deadline) await frame();
    const thumbs = [...document.querySelectorAll('.pic-btn')];
    thumbs[1].focus();
    thumbs[1].click();
    await frame();
    const key = name => document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: name, bubbles: true, cancelable: true }));
    let gallery = !!document.querySelector('dialog.img-backdrop:modal');
    for (const [arrow, index] of [['ArrowRight', 2], ['ArrowRight', 2], ['ArrowLeft', 1], ['ArrowLeft', 0], ['ArrowLeft', 0]]) {
      key(arrow);
      await frame();
      gallery &&= document.querySelector('.img-count')?.textContent === (index + 1) + ' / 3' &&
        document.querySelector('.img-backdrop img')?.src === thumbs[index].querySelector('img').src;
    }
    key('Escape');
    await frame();
    gallery &&= !document.querySelector('.img-backdrop') && document.activeElement === thumbs[1] && input.value === 'next request';
    document.querySelector('.overview-toggle').click();
    await frame();
    const filters = document.querySelectorAll('.channels button');
    filters[1].click();
    await frame();
    const runningOnly = document.querySelectorAll('.ov-card').length === 2 && document.querySelectorAll('.ov-card .signal.run').length === 2;
    filters[2].click();
    await frame();
    const waitingOnly = document.querySelectorAll('.ov-card').length === 1 && !!document.querySelector('.ov-card[data-tab-id="tab-ask"] .signal.ask');
    return { singleRow, takeover, checked, freshQuestion, promptRestored, gallery, runningOnly, waitingOnly };
  })()`));
  await cdp.send("Emulation.setDeviceMetricsOverride", { width: 1360, height: 860, deviceScaleFactor: 2, mobile: false });
  await cdp.eval(`localStorage.clear()`);
  await cdp.send("Page.navigate", { url: `${url}/?bench=1&rows=500&open=heavy` });
  Object.assign(interactive, await cdp.eval(`(async () => {
    const frame = () => new Promise(requestAnimationFrame);
    const deadline = Date.now() + 8000;
    const active = s => document.querySelector('.carousel-card.active ' + s);
    while (!active('[data-prompt-key="tab-heavy"]') && Date.now() < deadline) await frame();
    const history = active('.transcript');
    await document.fonts.ready;
    await frame(); await frame();
    history.dispatchEvent(new WheelEvent('wheel', { deltaY: -1400, bubbles: true }));
    history.scrollTop = history.scrollHeight / 2;
    await frame(); await frame();
    const head = [...history.querySelectorAll('.run-head')].find(el => el.getBoundingClientRect().y >= 0);
    head.scrollIntoView({ block: 'center' });
    await frame(); await frame();
    const group = head.closest('.run-group');
    head.click(); await frame();
    const edit = group.querySelectorAll('.act-line')[2];
    edit.click(); await frame();
    await window.__orbBench.startStreamBurst('tab-heavy', 2, 10);
    await frame();
    let historyToggle = history.scrollTop > 0 && history.scrollTop + history.clientHeight < history.scrollHeight &&
      group.querySelectorAll('.act-pane').length === 1 && !!group.querySelector('.diff-line');
    edit.click(); await frame();
    historyToggle &&= !group.querySelector('.act-pane') && head.ariaExpanded === 'true';
    head.click(); await frame();
    historyToggle &&= !group.querySelector('.act-line') && head.ariaExpanded === 'false';
    const tabs = () => document.querySelectorAll('.tab-strip > .tab-chip, .tab-strip > .tab-group').length;
    const before = tabs();
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'd', metaKey: true }));
    await frame();
    active('.home .peer-select').click();
    await frame();
    const input = active('.home .prompt-input');
    input.focus();
    input.value = 'In this split';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
    while (active('.home') && Date.now() < deadline) await frame();
    const splitSend = before === tabs() && !!active('[data-prompt-key="tab-heavy"]') &&
      document.querySelector('.tab-group').textContent.includes('In this split') && active('.focused .prompt-input') === document.activeElement;
    return { historyToggle, splitSend };
  })()`));
  await cdp.eval(`localStorage.clear()`);
  await cdp.send("Page.navigate", { url: `${url}/?bench=1&demo=running` });
  Object.assign(interactive, await cdp.eval(`(async () => {
    const frame = () => new Promise(requestAnimationFrame);
    const deadline = Date.now() + 8000;
    const home = selector => document.querySelector('.home ' + selector);
    const threads = () => [...document.querySelectorAll('.home .thread-open')];
    while (!document.querySelector('[aria-label="Home"]') && Date.now() < deadline) await frame();
    document.querySelector('[aria-label="Home"]').click();
    while ((threads().length < 7 || home('.thread-open').closest('[inert]')) && Date.now() < deadline) await frame();
    const [first, second] = threads();
    const homePriority = !!first.querySelector('.question') && second.textContent.includes('1 unread');
    first.focus();
    first.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }));
    const homeArrows = document.activeElement === second;
    const input = home('.prompt-input');
    input.value = 'draft on Home';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    home('.peer-select').click();
    await frame();
    const device = threads().length === 3 && home('.peer-select').ariaPressed === 'true';
    home('.folder-pill:nth-child(2)').click();
    await frame();
    const scoped = threads().length === 2 && input.placeholder.includes('orb');
    home('.clear-scope').click();
    await frame();
    const homeScope = device && scoped && threads().length === 7 && input === home('.prompt-input') && input.value === 'draft on Home';
    const track = document.querySelector('.carousel-track');
    const origin = track.style.transform;
    const wheel = async (deltaX, deltaY) => {
      const event = new WheelEvent('wheel', { deltaX, deltaY, bubbles: true, cancelable: true });
      document.querySelector('.carousel-card.active').dispatchEvent(event);
      await Promise.resolve();
      return event.defaultPrevented;
    };
    let verticalStable = true;
    for (const [x, y] of [[11, 4], [2, 20], [18, 1], [15, 0], [1, 25], [-19, 1], [3, 17], [20, 1]]) {
      const taken = await wheel(x, y);
      if ((taken && y) || track.style.transform !== origin) verticalStable = false;
    }
    await wheel(18, 0);
    await wheel(20, 1);
    await frame();
    const active = () => [...document.querySelectorAll('.carousel-card')].findIndex(c => c.classList.contains('active'));
    const turnedSideways = active() === 1;
    for (const dx of [52, 85, 70, 54, 42, 32, 24, 18, 14, 10, 7, 4, 2]) await wheel(dx, 0);
    const oneStep = active() === 1;
    await wheel(-42, 0);
    const reversed = active() === 0;
    return { homePriority, homeArrows, homeScope, verticalStable, turnedSideways, oneStep, reversed };
  })()`));
  await cdp.send("Page.navigate", { url: `${url}/?bench=1&swarm=1` });
  interactive.offlineDraft = await cdp.eval(`(async () => {
    const frame = () => new Promise(requestAnimationFrame);
    const deadline = Date.now() + 8000;
    while (!document.querySelector('.magi-map') && Date.now() < deadline) await frame();
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await frame();
    document.querySelector('.home .peer-select .down').closest('button').click();
    await frame();
    const input = document.querySelector('.home .prompt-input');
    input.value = 'keep this offline';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await frame();
    const send = document.querySelector('.home button[aria-label="Send"]');
    const blocked = send.disabled;
    input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
    await frame();
    document.querySelector('.home .clear-scope').click();
    await frame();
    const requests = window.__orbBench.requests;
    return blocked && !send.disabled && !requests.start && !requests.send && input.value === 'keep this offline';
  })()`);
  interactive.monoGrid = await cdp.eval(`(async () => {
    const family = getComputedStyle(document.documentElement).getPropertyValue('--font-mono').trim();
    const ctx = document.createElement('canvas').getContext('2d');
    const sample = 'iMW01l éÀœç→⇧↩…╭─┬╮│▼!=->';
    for (const weight of [400, 500, 600, 700]) {
      ctx.font = weight + ' 16px ' + family;
      const [face] = await document.fonts.load(ctx.font, sample);
      if (!face || face.status !== 'loaded' || face.weight !== String(weight)) return false;
      if (ctx.measureText(sample).width !== sample.length * 8) return false;
    }
    return true;
  })()`);
  results.interactive = interactive;
  for (const [k, v] of Object.entries(interactive)) {
    if (!v) throw new Error(`Interactive assertion failed: ${k} = ${v}`);
  }

  console.log(JSON.stringify(results, null, 2));

  // Optional visual screenshots (light & dark, Home, Chat, Overview, Interrupt, Settings)
  if (args.screenshots) {
    mkdirSync(args.screenshots, { recursive: true });
    const snap = async name => {
      await new Promise(r => setTimeout(r, 200));
      const { data } = await cdp.send("Page.captureScreenshot", { format: "png" });
      writeFileSync(join(args.screenshots, `${name}.png`), Buffer.from(data, "base64"));
    };
    await cdp.eval(`localStorage.clear()`);
    await cdp.send("Page.navigate", { url: `${url}/?bench=1&rows=2000` });
    await cdp.eval(`new Promise((r, no) => { const dl = Date.now() + 8000; const c = () => document.querySelector(".magi-unit") ? r() : Date.now() > dl ? no(new Error("no .magi-unit")) : setTimeout(c, 25); c(); })`);
    await cdp.eval(`document.documentElement.setAttribute("data-theme", "light")`);
    await snap("01-home-light");
    await cdp.eval(`document.documentElement.setAttribute("data-theme", "dark")`);
    await snap("02-home-dark");
    await cdp.eval(`document.querySelector(".tab-chip")?.click()`);
    await snap("03-chat-dark");
    await cdp.eval(`document.documentElement.setAttribute("data-theme", "light")`);
    await snap("04-chat-light");
    await cdp.eval(`document.querySelector('.overview-toggle').click()`);
    await snap("05-overview-light");
    await cdp.eval(`document.querySelector('[aria-label="Settings"]')?.click()`);
    await snap("06-settings-light");
    await cdp.eval(`document.querySelector(".back-btn")?.click()`);
    await new Promise(r => setTimeout(r, 100));
    await cdp.eval(`document.querySelector(".tab-chip")?.click(); window.__orbBench.triggerInterrupt(false);`);
    await snap("07-interrupt");
    await cdp.eval(`window.__orbBench.clearInterrupt()`);
  }
} finally {
  cdp?.close();
  chrome.kill("SIGKILL");
  server.closeAllConnections?.();
  server.close();
}
process.exit(0);
