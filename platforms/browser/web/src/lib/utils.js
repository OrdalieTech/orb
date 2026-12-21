// Pure formatting, tokenizing, ANSI stripping, and keyboard helper utilities.

const ANSI_RE = /\x1b\[[0-9;?]*[ -/]*[@-~]|\[[0-9;]+m/g;
const TOKEN_RE = /(https?:\/\/[^\s<>"]+)|(?:^|\s)(\/skill:[\w.-]+|@[^\s]+|#[\w-]+)/g;

export const HUE_NAMES = ["cobalt", "emerald", "amber", "violet", "cyan", "magenta", "tangerine", "lime"];

export function formatTokens(n) {
  if (!Number.isFinite(n) || n <= 0) return "";
  if (n < 1000) return `${Math.round(n)}`;
  if (n < 10000) return `${(n / 1000).toFixed(1).replace(/\.0$/, "")}k`;
  if (n < 1000000) return `${Math.round(n / 1000)}k`;
  return `${(n / 1000000).toFixed(1).replace(/\.0$/, "")}M`;
}

export function isSafeHref(href) {
  return typeof href === "string" && /^(https?:|mailto:)/i.test(href.trim());
}

function trimUrlTrailing(raw) {
  let url = raw;
  while (url.length > 0) {
    const last = url[url.length - 1];
    if (".,;:!?'\"]".includes(last)) {
      url = url.slice(0, -1);
    } else if (last === ")") {
      let opens = 0;
      let closes = 0;
      for (let i = 0; i < url.length; i++) {
        if (url[i] === "(") opens++;
        else if (url[i] === ")") closes++;
      }
      if (closes > opens) url = url.slice(0, -1);
      else break;
    } else {
      break;
    }
  }
  return url;
}

export function stripAnsi(text) {
  return (text || "").replace(ANSI_RE, "");
}

export function hasVisibleText(lines) {
  return /[\p{L}\p{N}]/u.test(stripAnsi((lines || []).join("")));
}

export function named(title) {
  return (title || "new session").replace(/^./, c => c.toUpperCase());
}

export function base(path) {
  return (path || "").split("/").filter(Boolean).at(-1) || path || "";
}

export function tidy(path) {
  return (path || "").replace(/^\/(Users|home)\/[^/]+/, "~");
}

export function shortPeer(id) {
  return id?.split(":").at(-1)?.slice(0, 8) || id || "";
}

const IMAGE_EXTS = new Set(["png", "jpg", "jpeg", "gif", "webp", "svg", "ico", "bmp", "avif", "heic"]);
const VIDEO_EXTS = new Set(["mp4", "webm", "mov", "mkv", "avi", "m4v", "ogv"]);
const CODE_EXTS = new Set([
  "js", "jsx", "ts", "tsx", "mjs", "cjs", "svelte", "vue", "go", "rs", "py", "rb", "php",
  "java", "kt", "c", "h", "cpp", "hpp", "cc", "cs", "swift", "sh", "bash", "zsh", "fish",
  "json", "yaml", "yml", "toml", "xml", "html", "htm", "css", "scss", "less", "sql",
  "graphql", "gql", "md", "mdx", "lua", "zig", "ex", "exs", "erl", "hs", "ml", "clj",
  "r", "proto", "tf", "nix", "makefile", "dockerfile", "env", "ini", "conf",
]);
const FILE_EXTS = new Set([
  ...IMAGE_EXTS, ...VIDEO_EXTS, ...CODE_EXTS,
  "txt", "pdf", "csv", "tsv", "log", "lock", "sum", "mod", "mp3", "wav", "ogg", "m4a", "flac",
  "zip", "tar", "gz", "tgz", "woff", "woff2", "ttf", "otf",
]);

export function fileIconName(name, dir = false) {
  if (dir) return "folder";
  const baseName = base(name).toLowerCase();
  if (!baseName) return "file";
  if (baseName === "makefile" || baseName === "dockerfile" || baseName === "justfile" || baseName.startsWith(".env")) {
    return "file-code";
  }
  const dot = baseName.lastIndexOf(".");
  if (dot <= 0 || dot === baseName.length - 1) return "file";
  const ext = baseName.slice(dot + 1);
  if (IMAGE_EXTS.has(ext)) return "image";
  if (VIDEO_EXTS.has(ext)) return "video";
  if (CODE_EXTS.has(ext)) return "file-code";
  return "file";
}

export function processIconName(kind, verb = "") {
  const k = String(kind || "").toLowerCase();
  const v = String(verb || "").toLowerCase();
  if (k === "subagent") {
    return v.includes("scout") ? "eye" : "lightning";
  }
  if (k === "job") return "activity";
  if (k === "peer") return "send";
  return "terminal";
}

// Rates and abbreviations that only look like relative paths: ops/s, req/s, km/h, ns/op, I/O.
const UNIT_RE = /^(?:[A-Za-zµ]{1,6}\/(?:[smhd]|ms|us|µs|ns|op|min|sec)|[A-Z]\/[A-Z])$/;

// A table cell that reads as a quantity: digits with an optional sign or currency, separators, a
// decimal point and a short unit (4.82 ms, 26.4M ops/s, 42%, 12x).
const NUMERIC_CELL_RE = /^[+\-\u2212±~≈]?[$€£¥]?\d(?:[,_']?\d)*(?:\.\d+)?(?:\s?(?:%|×|[A-Za-zµ°]{1,6}(?:\/[A-Za-z]{1,6})?(?:\s[A-Za-z]{1,6}(?:\/[A-Za-z]{1,6})?)?))?$/;

// numericColumns says which columns of a table (header row first) hold quantities: every body
// cell that says something reads as one. Those set right-aligned in Term Curly, their header too.
export function numericColumns(rows) {
  const list = rows || [];
  const cols = Math.max(0, ...list.map(r => r?.length || 0));
  return Array.from({ length: cols }, (_, c) => {
    let any = false;
    for (const row of list.slice(1)) {
      const text = (row?.[c] || []).map(s => s?.t || "").join("").trim();
      if (!text || /^[-\u2013\u2014]$/.test(text)) continue;
      if (!NUMERIC_CELL_RE.test(text)) return false;
      any = true;
    }
    return any;
  });
}

export function detectFilePath(raw) {
  if (typeof raw !== "string") return null;
  const s = raw.trim();
  if (!s || s.length > 260 || /\s/.test(s)) return null;
  if (/^(?:https?:|mailto:|ftp:|ws:|wss:|data:|javascript:|\/\/)/i.test(s)) return null;
  if (/[<>"|?*]/.test(s)) return null;

  // Strip optional :line or :line:col suffix
  const clean = s.replace(/:\d+(?::\d+)?$/, "");
  if (!clean || clean === "/" || clean === "~" || clean === "~/" || clean === "." || clean === "./" || clean === "..") {
    return null;
  }

  // Explicit path prefixes: /abs/path, ~/notes/todo.md, ./foo.ts, ../bar.go
  if (/^(?:\/|~\/|\.\.?\/)/.test(clean)) {
    return /[a-zA-Z0-9_.-]/.test(clean.replace(/^(?:\/|~\/|\.\.?\/)/, "")) ? clean : null;
  }

  // Relative path with slash: platforms/desktop/chat.go, notes/todo.md
  if (clean.includes("/")) {
    if (/^\d+\/\d+(?:\/\d+)?$/.test(clean)) return null; // dates or fractions
    if (UNIT_RE.test(clean)) return null;
    if (!/[a-zA-Z]/.test(clean)) return null;
    if (clean.startsWith("-") || clean.endsWith("/")) return null;
    return clean;
  }

  // Bare filename with known extension: chat.go, todo.md, App.svelte
  const dot = clean.lastIndexOf(".");
  if (dot > 0 && dot < clean.length - 1) {
    const ext = clean.slice(dot + 1).toLowerCase();
    if (FILE_EXTS.has(ext) && /^[a-zA-Z0-9_.-]+$/.test(clean)) {
      return clean;
    }
  }
  return null;
}

export function formatQuote(text) {
  const trimmed = (text || "").trim();
  if (!trimmed) return "";
  return trimmed.split(/\r?\n/).map(line => (line ? `> ${line}` : ">")).join("\n") + "\n\n";
}

export function quotePath(p) {
  return /\s/.test(p) ? `"${p}"` : p;
}

export function ago(ms) {
  if (!ms) return "";
  const m = (Date.now() - ms) / 60000;
  if (m < 1) return "now";
  if (m < 60) return `${m | 0}m`;
  if (m < 1440) return `${(m / 60) | 0}h`;
  if (m < 7 * 1440) return `${(m / 1440) | 0}d`;
  const d = new Date(ms);
  return d.getFullYear() === new Date().getFullYear()
    ? d.toLocaleDateString([], { month: "short", day: "numeric" })
    : d.toLocaleDateString([], { month: "short", year: "numeric" });
}

export function resetsAt(ms) {
  if (!ms || ms <= 0) return "";
  const at = new Date(ms);
  const hours = (ms - Date.now()) / 3600000;
  if (hours < 20) return at.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
  if (hours < 6 * 24) return at.toLocaleString([], { weekday: "short", hour: "2-digit", minute: "2-digit", hour12: false });
  return at.toLocaleDateString([], { day: "numeric", month: "short" });
}

export function word(t) {
  if (!t) return "";
  if (t.ask) return "asks";
  if (t.busy) return "working";
  if (t.asleep) return "asleep";
  if (!t.online) return t.remote ? "offline" : "waking…";
  return "";
}

export function peerActivity(machine) {
  const list = machine?.running || [];
  let working = 0;
  let open = 0;
  for (const r of list) {
    if (r?.busy) working++;
    else open++;
  }
  let label = "";
  if (working > 0 && open > 0) label = `${working} working · ${open} open`;
  else if (working > 0) label = `${working} working`;
  else if (open > 0) label = `${open} open`;
  return { working, open, label };
}

export function busyActivity(tab, rows = []) {
  if (!tab?.busy) return "";
  for (let i = rows.length - 1; i >= 0; i--) {
    const r = rows[i];
    if (r?.kind === "run" && r.live) {
      if (r.now) return r.now;
      const actions = r.actions || [];
      for (let j = actions.length - 1; j >= 0; j--) {
        if (actions[j]?.live) {
          return `${actions[j].did} · running`;
        }
      }
    }
    if (r?.kind === "peer" && r.live && r.exchange?.who) {
      return r.exchange.status ? `${r.exchange.who} · ${r.exchange.status}` : `${r.exchange.who} · working`;
    }
  }
  if (tab.status) return tab.status;
  return "working";
}

function clipText(str, max = 48) {
  const s = (str || "").replace(/\s+/g, " ").trim();
  if (!s || s.length <= max) return s;
  return s.slice(0, max - 1) + "…";
}

function pluralizeVerb(verb) {
  if (!verb) return "tasks";
  if (/(s|x|z|ch|sh)$/i.test(verb)) return `${verb}es`;
  return `${verb}s`;
}

export function activitySummary(input, processes = []) {
  const parts = [];
  if (input) parts.push(`input · ${clipText(input.prompt, 48)}`);
  if (processes.length === 0) return parts.join(" · ");

  if (processes.length === 1) {
    const p = processes[0];
    if (!input) {
      const target = clipText(p.target, 48);
      parts.push(target ? `${p.verb} · ${target}` : p.verb);
    } else {
      parts.push(p.verb);
    }
    return parts.join(" · ");
  }

  // Group by verb to avoid "scout · scout" duplication when parallel processes run.
  const counts = new Map();
  for (const p of processes) {
    const v = p.verb || p.kind || "task";
    counts.set(v, (counts.get(v) || 0) + 1);
  }
  const hasGrouped = [...counts.values()].some(c => c > 1);
  if (hasGrouped) {
    for (const [verb, count] of counts) {
      parts.push(count > 1 ? `${count} ${pluralizeVerb(verb)}` : `1 ${verb}`);
    }
    return parts.join(" · ");
  }

  for (let i = 0; i < processes.length; i++) {
    const p = processes[i];
    if (i === 0 && !input) {
      const target = clipText(p.target, 48);
      parts.push(target ? `${p.verb}: ${target}` : p.verb);
    } else {
      parts.push(p.verb);
    }
  }
  return parts.join(" · ");
}

export function collectTabActivity(tab, rows = []) {
  if (!tab) return { input: null, processes: [], summary: "" };

  const input = tab.ask
    ? { prompt: tab.ask.title || tab.ask.question || tab.ask.text || "needs input" }
    : null;

  const processes = [];
  if (Array.isArray(tab.processes) && tab.processes.length > 0) {
    for (let i = 0; i < tab.processes.length; i++) {
      const p = tab.processes[i];
      if (!p) continue;
      processes.push({
        key: p.key || p.id || `proc-${i}`,
        verb: p.verb || p.who || p.kind || "task",
        target: p.target || p.title || p.text || "",
        detail: p.detail || p.status || p.steps || "",
        kind: p.kind || "task",
        state: p.state || "running",
      });
    }
  } else if (tab.busy || tab.streaming) {
    for (const r of rows || []) {
      if (!r) continue;
      if (r.kind === "run" && r.live) {
        for (const a of r.actions || []) {
          if (a?.live) {
            processes.push({
              key: a.k || "",
              verb: a.did,
              target: a.target || "",
              detail: a.result || "",
              kind: "action",
              state: "running",
            });
          }
        }
      } else if (r.kind === "action" && r.action?.live) {
        const a = r.action;
        processes.push({
          key: a.k || r.k || "",
          verb: a.did,
          target: a.target || "",
          detail: a.result || "",
          kind: "action",
          state: "running",
        });
      } else if (r.kind === "peer" && r.exchange) {
        const ex = r.exchange;
        const children = Array.isArray(ex.children) ? ex.children : [];
        if (children.length > 0 && (ex.live || children.some(c => c?.live || c?.state === "running" || c?.state === "queued" || c?.state === "waiting"))) {
          for (let ci = 0; ci < children.length; ci++) {
            const c = children[ci];
            if (!c) continue;
            processes.push({
              key: c.key || c.id || `${r.k || "peer"}-${ci}`,
              verb: c.who || c.role || ex.who || (ex.scope === "subagent" ? "subagent" : "peer"),
              target: c.text || c.prompt || c.title || c.status || "",
              detail: c.steps || c.detail || c.status || "",
              kind: c.kind || (ex.scope === "subagent" ? "subagent" : "peer"),
              state: c.state || (c.failed ? "failed" : c.live === false ? "completed" : "running"),
            });
          }
        } else if (ex.live) {
          processes.push({
            key: r.k || "",
            verb: ex.who || (ex.scope === "subagent" ? "subagent" : "peer"),
            target: ex.text || ex.status || "",
            detail: ex.steps || "",
            kind: ex.scope === "subagent" ? "subagent" : "peer",
            state: ex.state || (ex.failed ? "failed" : "running"),
          });
        }
      }
    }
  }

  return {
    input,
    processes,
    summary: activitySummary(input, processes),
  };
}

export function tightestWindow(usage) {
  if (!usage?.windows?.length) return null;
  let min = usage.windows[0];
  for (let i = 1; i < usage.windows.length; i++) {
    if (usage.windows[i].left < min.left) min = usage.windows[i];
  }
  return min;
}

export function usageLabel(usage) {
  const w = tightestWindow(usage);
  if (!w) return "";
  const reset = w.resets ? ` · ${new Date(w.resets).toTimeString().slice(0, 5)}` : "";
  return `${w.name} ${Math.round(w.left)}%${reset}`;
}

export function newerVersion(a, b) {
  if (!a || !b) return false;
  const parse = v =>
    v.replace(/^v/, "").split("-")[0].split(".").slice(0, 3).map(n => parseInt(n, 10) || 0);
  const x = parse(a), y = parse(b);
  for (let i = 0; i < 3; i++) {
    if ((x[i] || 0) !== (y[i] || 0)) return (x[i] || 0) > (y[i] || 0);
  }
  return false;
}

// Split user message text into plain, link, and highlighted token segments (/skill:…, @file, #ref).
export function tokenizeText(text) {
  const src = text || "";
  const out = [];
  let at = 0;
  TOKEN_RE.lastIndex = 0;
  let m;
  while ((m = TOKEN_RE.exec(src)) !== null) {
    if (m[1]) {
      const start = m.index;
      const url = trimUrlTrailing(m[1]);
      const minLen = url.startsWith("https://") ? 8 : 7;
      if (url.length <= minLen) continue;
      if (start > at) out.push({ kind: "text", text: src.slice(at, start) });
      out.push({ kind: "link", text: url, href: url });
      at = start + url.length;
    } else {
      const tok = m[2];
      const start = m.index + m[0].length - tok.length;
      if (start > at) out.push({ kind: "text", text: src.slice(at, start) });
      const kind = tok.startsWith("/skill:") ? "skill" : tok.startsWith("@") ? "file" : "ref";
      out.push({ kind, text: tok });
      at = start + tok.length;
    }
  }
  if (at < src.length) out.push({ kind: "text", text: src.slice(at) });
  return out;
}

// Bounded LRU image data-URL cache with in-flight request deduplication.
export function createImageCache(maxEntries = 128) {
  const cache = new Map();
  const inFlight = new Map();

  function getExact(ref, px) {
    const key = `${ref}@${px}`;
    if (!cache.has(key)) return "";
    const val = cache.get(key);
    cache.delete(key);
    cache.set(key, val);
    return val;
  }

  function get(ref, px = 384) {
    const exact = getExact(ref, px);
    if (exact) return exact;
    if (px > 384) return getExact(ref, 384);
    return "";
  }

  function set(ref, px, url) {
    if (!url) return;
    const key = `${ref}@${px}`;
    if (cache.has(key)) cache.delete(key);
    cache.set(key, url);
    while (cache.size > maxEntries) {
      const oldest = cache.keys().next().value;
      cache.delete(oldest);
    }
  }

  function load(ref, px, fetcher) {
    const exact = getExact(ref, px);
    if (exact) return Promise.resolve(exact);
    const key = `${ref}@${px}`;
    if (inFlight.has(key)) return inFlight.get(key);
    const p = Promise.resolve()
      .then(() => fetcher())
      .then(r => {
        if (!r?.data) return "";
        const url = `data:${r.mime_type || "image/png"};base64,${r.data}`;
        set(ref, px, url);
        return url;
      })
      .finally(() => {
        inFlight.delete(key);
      });
    inFlight.set(key, p);
    return p;
  }

  return {
    get,
    getExact,
    set,
    load,
    size: () => cache.size,
  };
}

// Collect all image refs in a tab's transcript rows in order.
export function collectTabImages(rows) {
  const refs = [];
  for (const r of rows || []) {
    if (r?.images?.length) {
      for (const ref of r.images) refs.push(ref);
    }
  }
  return refs;
}

export function openGalleryState(tabId, rows, clickedRef) {
  const refs = collectTabImages(rows);
  let index = refs.indexOf(clickedRef);
  if (index === -1 && clickedRef) {
    refs.push(clickedRef);
    index = refs.length - 1;
  }
  return { tabId, refs, index: Math.max(0, index) };
}

export function stepGallery(viewer, delta) {
  if (!viewer?.refs?.length) return viewer;
  const next = viewer.index + delta;
  if (next < 0 || next >= viewer.refs.length) return viewer;
  return { ...viewer, index: next };
}

// Tail preview lines of a conversation for Overview / Home live cards.
export function tailPreview(list, maxLines = 10) {
  if (!list?.length) return "";
  const slice = list.slice(-8);
  const parts = [];
  for (const r of slice) {
    let s = "";
    if (r.kind === "you") s = `› ${r.text || ""}`;
    else if (r.kind === "md") s = blockPlain(r.block);
    else if (r.kind === "run") s = `· ${r.now || (r.say || []).map(x => x.t).join("")}`;
    else if (r.kind === "note") s = stripAnsi(r.text || "");
    s = s.trim();
    if (s) parts.push(s);
  }
  return parts.join("\n").split("\n").slice(-maxLines).join("\n");
}

function blockPlain(b) {
  if (!b) return "";
  const bits = [];
  if (b.text) bits.push(b.text);
  if (b.spans?.length) bits.push(b.spans.map(s => s.t).join(""));
  if (b.blocks?.length) bits.push(b.blocks.map(blockPlain).join("\n"));
  if (b.rows?.length) bits.push(b.rows.map(r => r.map(c => c.map(s => s.t).join("")).join("  ")).join("\n"));
  return bits.filter(Boolean).join("\n");
}

export function crumbs(p) {
  if (!p) return [];
  const t = tidy(p);
  const out = [];
  let rest = "";
  let at = "";
  if (t.startsWith("~")) {
    at = p.slice(0, p.length - t.length + 1);
    out.push({ label: "~", path: at });
    rest = t.slice(1).replace(/^\/+/, "");
  } else {
    out.push({ label: "/", path: "/" });
    rest = p.replace(/^\/+/, "");
  }
  if (!rest) return out;
  for (const seg of rest.split("/").filter(Boolean)) {
    at = at === "/" ? `/${seg}` : `${at}/${seg}`;
    out.push({ label: seg, path: at });
  }
  return out;
}

export function toBase64(bytes) {
  let binary = "";
  const chunk = 0x8000;
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunk));
  }
  return btoa(binary);
}

// isExternalFileTransfer reports whether a drag/drop event carries external files (images, docs)
// rather than an internal Orb tab drag. Handles Finder, Chrome, Safari, and Screenshot drags.
export function isExternalFileTransfer(e) {
  const dt = e?.dataTransfer;
  if (!dt) return false;
  const types = Array.from(dt.types || []);
  if (types.includes("text/orb-tab")) return false;
  if (types.includes("Files")) return true;
  if (dt.files?.length > 0) return true;
  if (dt.items?.length > 0) {
    for (const item of dt.items) {
      if (item?.kind === "file") return true;
    }
  }
  return false;
}

// extractTransferFiles pulls all File objects from a DataTransfer, checking both dt.files and
// dt.items (needed on macOS Safari/Chrome when dragging screenshots or images from other apps).
export function extractTransferFiles(dt) {
  if (!dt) return [];
  const out = [];
  if (dt.files?.length) {
    for (const f of dt.files) {
      if (f) out.push(f);
    }
  }
  if (out.length === 0 && dt.items?.length) {
    for (const item of dt.items) {
      if (item?.kind === "file") {
        const f = item.getAsFile?.();
        if (f) out.push(f);
      }
    }
  }
  return out;
}

export function tabName() {
  const ua = navigator.userAgent || "";
  if (/iPhone|iPad/.test(ua)) return "Browser (iOS)";
  if (/Android/.test(ua)) return "Browser (Android)";
  if (/Mac OS X|Macintosh/.test(ua)) return "Browser (Mac)";
  if (/Windows/.test(ua)) return "Browser (Windows)";
  if (/Linux/.test(ua)) return "Browser (Linux)";
  return "Browser";
}

export const REASONING = {
  off: "no thinking",
  minimal: "barely",
  low: "light",
  medium: "balanced",
  high: "thorough",
  xhigh: "very thorough",
  max: "as long as it takes",
};

export const PLUGIN_ABOUT = {
  titles: "Name each session after its first exchange",
  tasks: "Live session task list and todo tool",
  questions: "Ask the user questions with choices and custom answers",
  memory: "Bounded persistent remember, recall, replace, and forget tools",
};

// Commands Home takes: /new, which starts a session, and those the view answers with a screen ({nav}).
export const HOME_COMMANDS = new Set([
  "new", "model", "sessions", "resume", "pair", "mitosis", "login", "providers", "accounts", "plugins", "mcp",
]);

// The view's mcp.toggle intent reads the wanted state from `on`, as every app sends it.
export function mcpToggle(machine, server) {
  return { machine, name: server.name, on: !server.enabled };
}

// The code of the invitation a view state holds ({code, expires in seconds}); "" once it lapses.
export function invitationCode(invitation, now = Date.now()) {
  const { code = "", expires = 0 } = invitation || {};
  return typeof code === "string" && (!expires || expires * 1000 > now) ? code : "";
}

// Extract an orb-mitosis:v1:... invitation token from URL hash or query string.
// Supports #join=orb-mitosis:v1:..., #orb-mitosis:v1:..., and ?join=orb-mitosis:v1:...
export function extractInvitationFromURL({ hash = "", search = "" } = {}) {
  const tryTrim = raw => {
    if (!raw) return "";
    const trimmed = raw.trim();
    return trimmed.startsWith("orb-mitosis:v1:") ? trimmed : "";
  };
  const tryDecode = raw => {
    if (!raw) return "";
    let decoded = raw;
    try {
      decoded = decodeURIComponent(raw);
    } catch {}
    return tryTrim(decoded);
  };

  if (hash) {
    const rawHash = hash.startsWith("#") ? hash.slice(1) : hash;
    const direct = tryDecode(rawHash);
    if (direct) return direct;
    // URLSearchParams already percent-decodes values once; do not decode a second time.
    try {
      const hp = new URLSearchParams(rawHash);
      const joined = tryTrim(hp.get("join") || "");
      if (joined) return joined;
    } catch {}
    if (rawHash.startsWith("join=")) {
      const joined = tryDecode(rawHash.slice(5));
      if (joined) return joined;
    }
  }

  if (search) {
    const rawSearch = search.startsWith("?") ? search.slice(1) : search;
    try {
      const sp = new URLSearchParams(rawSearch);
      const joined = tryTrim(sp.get("join") || "");
      if (joined) return joined;
    } catch {}
  }

  return "";
}

export const LAUNCHER_SHORTCUTS = {
  "tab.launcher": ["⌘T / Ctrl + T / Alt + T", "New tab (chat, file, shared pack, terminal)"],
  "palette.open": ["⌘K / Ctrl + K / Ctrl + P", "Go to a conversation or action, @ to find files"],
};

export const SHORTCUT_GROUPS = [
  {
    title: "Workspace & tabs",
    items: [
      ...Object.values(LAUNCHER_SHORTCUTS),
      ["↑ / ↓ or Ctrl+P / N", "Move through results in Go to or New tab"],
      ["Alt + 1–9", "Jump to tab 1–8 or last tab"],
      ["Shift + ← / →", "Previous / next workspace tab"],
      ["Ctrl + G / Alt + G", "Agent overview grid"],
      ["Alt + W", "Close the focused pane of a split"],
      ["Alt + H / Alt + 0", "Home"],
      ["⌘,", "Settings"],
    ],
  },
  {
    title: "Splits & files",
    items: [
      ["⌘ / Alt + D", "Split right inside active tab"],
      ["⌘ / Alt + ⇧D", "Split down inside active tab"],
      ["⌘[ / ⌘]", "Focus previous / next pane in split"],
      ["⌘⇧↩", "Zoom / restore active split pane"],
      ["⌥ + Click / ⌥↵", "Open file, link, or thread in right split"],
      ["⌥⇧ + Click / ⌥⇧↵", "Open file, link, or thread in bottom split"],
      ["⌘S / Ctrl + S", "Save open file"],
      ["Tab", "Autocomplete path in launcher or @file in prompt"],
    ],
  },
  {
    title: "Conversation",
    items: [
      ["⌘L / Ctrl + L", "Quote selected text (or focus prompt)"],
      ["← / →", "Previous / next image in the viewer"],
      ["↑  (empty input)", "Edit last user message (creates branch)"],
      ["Enter / ⇧Enter", "Send or steer · insert newline"],
      ["⌘Enter / Ctrl + Enter", "Queue for when the running turn ends"],
      ["Ctrl + M / Alt + M", "Model & reasoning selector"],
      ["Shift + Tab", "Cycle reasoning level"],
      ["Ctrl + O", "Expand / collapse tool outputs"],
      ["Ctrl + R / Alt + R", "Rename active conversation"],
      ["Esc", "Close sheet or stop running turn"],
    ],
  },
  {
    title: "Terminals & view",
    items: [
      ["Ctrl + J / Alt + J", "Toggle remote terminal"],
      ["Ctrl + X", "Copy last reply (when nothing selected)"],
      ["PageUp / PageDown", "Scroll transcript"],
      ["End", "Jump to bottom & re-pin follow"],
      ["? / ⌘/", "Keyboard shortcuts"],
    ],
  },
];

// Shared list navigation keydown handler for modals/palettes/launchers/explorers.
export function handleListKeydown(e, { count, index = 0, onIndex, onSelect, onClose, ctrlNP = true } = {}) {
  if (e.key === "Escape") {
    e.preventDefault();
    onClose?.();
    return { handled: true, index };
  }
  const key = (e.key || "").toLowerCase();
  const isDown = e.key === "ArrowDown" || (ctrlNP && e.ctrlKey && key === "n");
  const isUp = e.key === "ArrowUp" || (ctrlNP && e.ctrlKey && key === "p");
  if (isDown && count > 0) {
    e.preventDefault();
    const next = index < 0 ? 0 : (index + 1) % count;
    onIndex?.(next);
    return { handled: true, index: next };
  }
  if (isUp && count > 0) {
    e.preventDefault();
    const next = index < 0 ? count - 1 : (index - 1 + count) % count;
    onIndex?.(next);
    return { handled: true, index: next };
  }
  if (e.key === "Enter" && onSelect && count > 0) {
    e.preventDefault();
    const clamped = Math.max(0, Math.min(count - 1, index));
    onSelect(clamped, e);
    return { handled: true, index: clamped };
  }
  return { handled: false, index };
}

// Shared provider/account selectors (used in Settings and ModelDeck).
export function providerHasAccount(provider) {
  return !!provider?.methods?.some(m => m.account);
}

export function providerLabel(provider, fallback = "") {
  if (!provider) return fallback;
  if (typeof provider === "string") return provider;
  return provider.name || provider.provider_name?.split(" (")[0] || provider.id || provider.provider || fallback;
}

export function filterAccountsByQuery(accounts, query) {
  const list = Array.isArray(accounts) ? accounts : [];
  const q = (query || "").trim().toLowerCase();
  if (!q) return list;
  return list.filter(a => `${a.name || ""} ${a.provider_name || a.provider || ""}`.toLowerCase().includes(q));
}

// Whether an active login flow's "asking" step permits submitting an empty string "" (e.g. GitHub Copilot domain).
export function allowsEmptyLoginAnswer(flow) {
  if (!flow) return false;
  if (flow.allow_empty || flow.prompt?.allow_empty) return true;
  const isSecret = !!flow.secret || flow.prompt?.kind === "secret";
  const promptText =
    typeof flow.prompt === "string"
      ? flow.prompt
      : `${flow.prompt?.message || ""} ${flow.prompt?.placeholder || ""}`;
  return !isSecret && /blank/i.test(promptText);
}

// Pure state machine for bottom-overscroll pull-up to Overview Grid View on mobile touch screens.
// Only engages when a touch gesture begins while the scrollable list is ALREADY resting at the bottom.
export function createBottomPullController({ deadzone = 28, commit = 128 } = {}) {
  let tracking = false;
  let startX = 0;
  let startY = 0;
  let rawPull = 0;
  let armed = false;

  function dampedProgress() {
    if (rawPull <= deadzone || commit <= deadzone) return 0;
    const effective = (rawPull - deadzone) / (commit - deadzone);
    const p =
      effective <= 1
        ? effective * 0.85
        : 0.85 + 0.15 * (1 - Math.exp(-(effective - 1) * 1.8));
    return Math.max(0, Math.min(1, p));
  }

  return {
    start({ x, y, atBottom, enabled }) {
      rawPull = 0;
      armed = false;
      tracking = !!(atBottom && enabled);
      startX = x;
      startY = y;
    },
    move({ x, y }) {
      if (!tracking) return { active: false, progress: 0, armed: false, crossedDetent: false };
      const dy = startY - y; // positive when dragging upward
      const dx = Math.abs(x - startX);
      if (rawPull === 0 && (dy < 0 || (dy > 8 && dx > dy * 0.65))) {
        // User scrolled up into the list or swiped horizontally — abort pull-to-grid for this gesture.
        tracking = false;
        return { active: false, progress: 0, armed: false, crossedDetent: false };
      }
      rawPull = Math.max(0, Math.min(dy, commit * 2.2));
      let crossedDetent = false;
      if (!armed && rawPull >= commit) {
        armed = true;
        crossedDetent = true;
      } else if (armed && rawPull < commit * 0.86) {
        armed = false;
      }
      const progress = dampedProgress();
      return { active: rawPull > 0, progress, armed, crossedDetent };
    },
    release() {
      const shouldCommit = tracking && armed;
      tracking = false;
      rawPull = 0;
      armed = false;
      return shouldCommit;
    },
  };
}

// Back by a swipe from the left edge (docs/DESIGN.md, phones): it starts within `edge` px of the
// edge and only there, the page follows the finger rightward, and it goes back past a third of
// the width or on a flick. A sideways swipe anywhere else is not this gesture.
export function createEdgeBack({ edge = 24, share = 1 / 3, flickVelocity = 0.45, flickMinDx = 24, lockMinDx = 8 } = {}) {
  let state = "idle"; // "idle" | "pending" | "locked" | "rejected"
  let startX = 0;
  let startY = 0;
  let lastX = 0;
  let lastAt = 0;
  let width = 390;
  let dx = 0;
  let velocity = 0;
  const reset = () => {
    state = "idle";
    dx = 0;
    velocity = 0;
  };
  return {
    start({ x, y, width: w = 390, enabled = true, now = 0 }) {
      reset();
      if (!enabled || x > edge) {
        state = "rejected";
        return;
      }
      state = "pending";
      startX = lastX = x;
      startY = y;
      lastAt = now;
      width = Math.max(1, w);
    },
    move({ x, y, now = 0 }) {
      if (state === "idle" || state === "rejected") return { locked: false, dx: 0, progress: 0 };
      const rawDx = x - startX;
      const rawDy = y - startY;
      if (state === "pending") {
        if (Math.abs(rawDy) >= lockMinDx && Math.abs(rawDy) > Math.abs(rawDx)) {
          state = "rejected";
          return { locked: false, dx: 0, progress: 0 };
        }
        if (rawDx < lockMinDx || rawDx <= Math.abs(rawDy)) return { locked: false, dx: 0, progress: 0 };
        state = "locked";
      }
      const dt = Math.max(1, now - lastAt);
      velocity = (x - lastX) / dt;
      lastX = x;
      lastAt = now;
      dx = Math.max(0, Math.min(width, rawDx));
      return { locked: true, dx, progress: dx / width };
    },
    end() {
      if (state !== "locked") {
        reset();
        return { back: false };
      }
      const back = dx >= width * share || (velocity >= flickVelocity && dx >= flickMinDx);
      reset();
      return { back };
    },
    cancel() {
      reset();
    },
    isLocked() {
      return state === "locked";
    },
  };
}

// Pure state machine for 2-finger pinch-to-overview (mirrors Android's PinchOverviewHost).
// mode: "enter" (pinch inward to shrink workspace -> Overview) or "exit" (pinch outward from Overview).
export function createPinchOverviewController({
  detent = 0.42,
  autoCommit = 0.85,
  minScale = 0.78,
  maxRadius = 20,
} = {}) {
  let active = false;
  let mode = "enter";
  let startDist = 0;
  let progress = 0;
  let armed = false;
  let autoCommitted = false;

  function reset() {
    active = false;
    startDist = 0;
    progress = 0;
    armed = false;
    autoCommitted = false;
  }

  return {
    start({ dist, mode: m = "enter", enabled = true }) {
      reset();
      if (!enabled || !(dist > 10)) return;
      active = true;
      mode = m === "exit" ? "exit" : "enter";
      startDist = dist;
    },
    move({ dist }) {
      if (!active || autoCommitted) {
        return { active: false, mode, progress: 0, scale: 1, radius: 0, armed: false, crossedDetent: false, autoCommitted: false };
      }
      let p = 0;
      if (mode === "enter") {
        const span = Math.max(40, startDist * 0.42);
        p = Math.max(0, Math.min(1, (startDist - dist) / span));
      } else {
        const span = Math.max(80, startDist * 0.55);
        p = Math.max(0, Math.min(1, (dist - startDist) / span));
      }
      progress = p;
      let crossedDetent = false;
      if (!armed && progress >= detent) {
        armed = true;
        crossedDetent = true;
      } else if (armed && progress < detent * 0.82) {
        armed = false;
      }
      const scale = mode === "enter" ? 1 - (1 - minScale) * progress : 1 + 0.08 * progress;
      const radius = mode === "enter" ? maxRadius * progress : 0;
      const hitAuto = progress >= autoCommit;
      if (hitAuto) {
        autoCommitted = true;
        active = false;
      }
      return { active: !hitAuto, mode, progress, scale, radius, armed, crossedDetent, autoCommitted: hitAuto };
    },
    end() {
      const committed = active && armed && !autoCommitted;
      const finalMode = mode;
      reset();
      return { committed, mode: finalMode };
    },
    cancel() {
      reset();
      return { committed: false, mode };
    },
    isActive() {
      return active;
    },
  };
}

