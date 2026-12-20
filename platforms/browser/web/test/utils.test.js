import test from "node:test";
import assert from "node:assert/strict";
import {
  HUE_NAMES,
  formatTokens,
  stripAnsi,
  hasVisibleText,
  named,
  tidy,
  peerActivity,
  busyActivity,
  collectTabActivity,
  isSafeHref,
  tokenizeText,
  createImageCache,
  collectTabImages,
  openGalleryState,
  stepGallery,
  detectFilePath,
  numericColumns,
  extractInvitationFromURL,
  formatQuote,
  fileIconName,
  processIconName,
} from "../src/lib/utils.js";
import { qrToSvg } from "../src/lib/qrSvg.js";

test("stripAnsi removes CSI escape sequences and bare SGR codes", () => {
  assert.equal(stripAnsi("\x1b[1;32mhello\x1b[0m world"), "hello world");
  assert.equal(stripAnsi("[38;5;240mdim[0m"), "dim");
  assert.equal(stripAnsi(""), "");
});

test("hasVisibleText ignores lone status dots/ANSI and detects real text", () => {
  assert.equal(hasVisibleText(["○"]), false);
  assert.equal(hasVisibleText(["●"]), false);
  assert.equal(hasVisibleText(["\x1b[32m●\x1b[0m   "]), false);
  assert.equal(hasVisibleText([]), false);
  assert.equal(hasVisibleText(["○ 2 tasks"]), true);
  assert.equal(hasVisibleText(["\x1b[1mready\x1b[0m"]), true);
});

test("named capitalizes first character and defaults to New session", () => {
  assert.equal(named("deploy check"), "Deploy check");
  assert.equal(named(""), "New session");
  assert.equal(named(null), "New session");
});

test("tidy replaces /Users/<name> and /home/<name> with ~", () => {
  assert.equal(tidy("/Users/alice/dev/orb"), "~/dev/orb");
  assert.equal(tidy("/home/bob/work"), "~/work");
  assert.equal(tidy("/srv/agents/buzz"), "/srv/agents/buzz");
  assert.equal(tidy(""), "");
});

test("peerActivity distinguishes working agents from idle open processes", () => {
  assert.deepEqual(peerActivity(null), { working: 0, open: 0, label: "" });
  assert.deepEqual(peerActivity({ running: [] }), { working: 0, open: 0, label: "" });
  assert.deepEqual(
    peerActivity({ running: [{ busy: true }] }),
    { working: 1, open: 0, label: "1 working" },
  );
  assert.deepEqual(
    peerActivity({ running: [{ busy: true }, { busy: true }, { busy: false }] }),
    { working: 2, open: 1, label: "2 working · 1 open" },
  );
  assert.deepEqual(
    peerActivity({ running: [{ busy: false }, { busy: false }] }),
    { working: 0, open: 2, label: "2 open" },
  );
});

test("busyActivity returns active tool verb, live run now, tab status, or working", () => {
  assert.equal(busyActivity({ busy: false }, []), "");
  assert.equal(busyActivity({ busy: true }, []), "working");
  assert.equal(busyActivity({ busy: true, status: "analyzing diff…" }, []), "analyzing diff…");
  assert.equal(
    busyActivity({ busy: true }, [
      { kind: "run", live: true, now: "bash · running", actions: [] },
    ]),
    "bash · running",
  );
  assert.equal(
    busyActivity({ busy: true }, [
      {
        kind: "run",
        live: true,
        now: "",
        actions: [
          { verb: "read", did: "read", live: false },
          { verb: "bash", did: "ran", live: true },
        ],
      },
    ]),
    "ran · running",
  );
});

test("collectTabActivity returns empty when idle or plain thinking with no child processes", () => {
  assert.deepEqual(collectTabActivity(null, []), { input: null, processes: [], summary: "" });

  const idle = collectTabActivity(
    { id: "t1", title: "idle", busy: false, ask: null },
    [{ k: "r1", kind: "run", live: true, actions: [{ k: "a1", verb: "bash", did: "ran", target: "go test", live: true }] }],
  );
  assert.equal(idle.input, null);
  assert.deepEqual(idle.processes, []);
  assert.equal(idle.summary, "");

  const thinking = collectTabActivity(
    { id: "t-bg", title: "audit SQL", busy: true, streaming: true, ask: null, status: "analyzing diff…" },
    [{ k: "r1", kind: "run", live: true, actions: [{ k: "a1", verb: "read", did: "read", target: "a.go", live: false }] }],
  );
  assert.equal(thinking.input, null);
  assert.deepEqual(thinking.processes, []);
  assert.equal(thinking.summary, "");
});

test("collectTabActivity collects live tools, live subagents, and pending input for a single tab", () => {
  const tab = { id: "t-run", title: "refactor auth", busy: true, ask: null, status: "" };
  const rows = [
    {
      k: "r1",
      kind: "run",
      live: true,
      actions: [
        { k: "a1", verb: "read", did: "read", target: "auth.go", live: false },
        { k: "a2", verb: "bash", did: "ran", target: "go test -race ./internal/auth/...", live: true },
      ],
    },
    {
      k: "r2",
      kind: "peer",
      live: true,
      exchange: { scope: "subagent", who: "scout", text: "inspect locks", steps: "read auth.go", live: true },
    },
  ];

  const res = collectTabActivity(tab, rows);
  assert.equal(res.input, null);
  assert.equal(res.processes.length, 2);
  assert.equal(res.processes[0].verb, "ran");
  assert.equal(res.processes[0].target, "go test -race ./internal/auth/...");
  assert.equal(res.processes[0].kind, "action");
  assert.equal(res.processes[1].kind, "subagent");
  assert.equal(res.processes[1].verb, "scout");
  assert.equal(res.summary, "ran: go test -race ./internal/auth/... · scout");

  const askRes = collectTabActivity(
    { id: "t-ask", title: "release preflight", busy: false, ask: { title: "Approve migration lock check?" } },
    [],
  );
  assert.deepEqual(askRes.input, { prompt: "Approve migration lock check?" });
  assert.deepEqual(askRes.processes, []);
  assert.equal(askRes.summary, "input · Approve migration lock check?");
});

test("collectTabActivity decomposes tab.processes directly without collapsing parallel scouts", () => {
  const tab = {
    id: "t-decomp",
    title: "polish pass",
    busy: true,
    ask: null,
    processes: [
      { key: "p1", kind: "subagent", verb: "scout", target: "inspect Ghostty", detail: "reading tile CSS", state: "running" },
      { key: "p2", kind: "subagent", verb: "scout", target: "audit shortcuts", detail: "checking actions", state: "running" },
      { key: "p3", kind: "job", verb: "job", target: "npm run build", detail: "bundling web", state: "running" },
    ],
  };

  const res = collectTabActivity(tab, []);
  assert.equal(res.input, null);
  assert.equal(res.processes.length, 3);
  assert.deepEqual(
    res.processes.map(p => [p.key, p.verb, p.target, p.detail, p.kind, p.state]),
    [
      ["p1", "scout", "inspect Ghostty", "reading tile CSS", "subagent", "running"],
      ["p2", "scout", "audit shortcuts", "checking actions", "subagent", "running"],
      ["p3", "job", "npm run build", "bundling web", "job", "running"],
    ],
  );
  assert.equal(res.summary, "2 scouts · 1 job");
  assert.ok(!res.summary.includes("scout, scout"));

  const single = collectTabActivity(
    {
      id: "t-one",
      busy: true,
      processes: [{ key: "s1", kind: "subagent", verb: "scout", target: "inspect Ghostty", state: "running" }],
    },
    [],
  );
  assert.equal(single.processes.length, 1);
  assert.equal(single.summary, "scout · inspect Ghostty");
});

test("isSafeHref allows http, https, and mailto and rejects unsafe schemes", () => {
  assert.equal(isSafeHref("https://example.com"), true);
  assert.equal(isSafeHref("http://localhost:8080/a"), true);
  assert.equal(isSafeHref("mailto:team@example.com"), true);
  assert.equal(isSafeHref("javascript:alert(1)"), false);
  assert.equal(isSafeHref("data:text/html,hi"), false);
  assert.equal(isSafeHref(""), false);
});

test("tokenizeText linkifies bare URLs with trailing punctuation and balanced parens without breaking tokens", () => {
  assert.deepEqual(
    tokenizeText("check https://example.com/a, and http://orb.dev/docs#top!"),
    [
      { kind: "text", text: "check " },
      { kind: "link", text: "https://example.com/a", href: "https://example.com/a" },
      { kind: "text", text: ", and " },
      { kind: "link", text: "http://orb.dev/docs#top", href: "http://orb.dev/docs#top" },
      { kind: "text", text: "!" },
    ],
  );

  assert.deepEqual(
    tokenizeText("see (https://en.wikipedia.org/wiki/Rust_(programming_language))."),
    [
      { kind: "text", text: "see (" },
      {
        kind: "link",
        text: "https://en.wikipedia.org/wiki/Rust_(programming_language)",
        href: "https://en.wikipedia.org/wiki/Rust_(programming_language)",
      },
      { kind: "text", text: ")." },
    ],
  );

  assert.deepEqual(
    tokenizeText("use @src/app.js /skill:commit #42 https://example.com/x;"),
    [
      { kind: "text", text: "use " },
      { kind: "file", text: "@src/app.js" },
      { kind: "text", text: " " },
      { kind: "skill", text: "/skill:commit" },
      { kind: "text", text: " " },
      { kind: "ref", text: "#42" },
      { kind: "text", text: " " },
      { kind: "link", text: "https://example.com/x", href: "https://example.com/x" },
      { kind: "text", text: ";" },
    ],
  );
});

test("createImageCache deduplicates in-flight loads, respects mime_type, falls back to 384px, and bounds size", async () => {
  const cache = createImageCache(2);
  let calls = 0;
  const fetcher = async () => {
    calls++;
    return { data: "QUJD", mime_type: "image/jpeg" };
  };

  const [u1, u2] = await Promise.all([
    cache.load("img1", 384, fetcher),
    cache.load("img1", 384, fetcher),
  ]);
  assert.equal(calls, 1);
  assert.equal(u1, "data:image/jpeg;base64,QUJD");
  assert.equal(u2, u1);

  // 2048px falls back to 384px until loaded
  assert.equal(cache.get("img1", 2048), "data:image/jpeg;base64,QUJD");

  const hi = await cache.load("img1", 2048, async () => ({ data: "WFla" }));
  assert.equal(hi, "data:image/png;base64,WFla");
  assert.equal(cache.get("img1", 2048), "data:image/png;base64,WFla");

  // Bounded eviction at maxEntries = 2
  cache.set("img2", 384, "data:image/png;base64,MQ==");
  assert.equal(cache.size(), 2);
  assert.equal(cache.getExact("img1", 384), "");
  assert.equal(cache.getExact("img1", 2048), "data:image/png;base64,WFla");
});

test("gallery helpers collect tab images in order and step with clamping", () => {
  const rows = [
    { kind: "you", images: ["a", "b"] },
    { kind: "md", block: { type: "p", spans: [] } },
    { kind: "run", images: ["c"] },
  ];
  assert.deepEqual(collectTabImages(rows), ["a", "b", "c"]);

  const v = openGalleryState("t1", rows, "b");
  assert.deepEqual(v, { tabId: "t1", refs: ["a", "b", "c"], index: 1 });

  const next = stepGallery(v, 1);
  assert.equal(next.index, 2);
  assert.equal(stepGallery(next, 1), next); // clamped at end

  const prev = stepGallery(v, -1);
  assert.equal(prev.index, 0);
  assert.equal(stepGallery(prev, -1), prev); // clamped at start
});

test("HUE_NAMES exposes 8 distinct channel hue names", () => {
  assert.deepEqual(HUE_NAMES, [
    "cobalt",
    "emerald",
    "amber",
    "violet",
    "cyan",
    "magenta",
    "tangerine",
    "lime",
  ]);
  assert.equal(new Set(HUE_NAMES).size, 8);
});

test("formatTokens formats token counts compactly", () => {
  assert.equal(formatTokens(0), "");
  assert.equal(formatTokens(-10), "");
  assert.equal(formatTokens(null), "");
  assert.equal(formatTokens(undefined), "");
  assert.equal(formatTokens(NaN), "");
  assert.equal(formatTokens(42), "42");
  assert.equal(formatTokens(999), "999");
  assert.equal(formatTokens(1000), "1k");
  assert.equal(formatTokens(1250), "1.3k");
  assert.equal(formatTokens(9500), "9.5k");
  assert.equal(formatTokens(12400), "12k");
  assert.equal(formatTokens(128400), "128k");
  assert.equal(formatTokens(1000000), "1M");
  assert.equal(formatTokens(1500000), "1.5M");
});

test("detectFilePath recognizes real file paths and excludes URLs and non-paths", () => {
  assert.equal(detectFilePath("platforms/desktop/chat.go"), "platforms/desktop/chat.go");
  assert.equal(detectFilePath("chat.go:42"), "chat.go");
  assert.equal(detectFilePath("chat.go:42:10"), "chat.go");
  assert.equal(detectFilePath("/abs/path"), "/abs/path");
  assert.equal(detectFilePath("~/notes/todo.md"), "~/notes/todo.md");
  assert.equal(detectFilePath("./foo.ts"), "./foo.ts");
  assert.equal(detectFilePath("notes/todo.md"), "notes/todo.md");

  assert.equal(detectFilePath("https://example.com/a/b.go"), null);
  assert.equal(detectFilePath("http://localhost:3000/app.js"), null);
  assert.equal(detectFilePath("mailto:user@example.com"), null);
  assert.equal(detectFilePath("hello"), null);
  assert.equal(detectFilePath("2025/04/12"), null);
  assert.equal(detectFilePath(""), null);
});

test("detectFilePath leaves rates and unit abbreviations alone", () => {
  for (const unit of ["ops/s", "req/s", "km/h", "I/O", "ns/op", "allocs/op", "B/op", "MB/s", "tok/s", "m/s"]) {
    assert.equal(detectFilePath(unit), null, unit);
  }
  assert.equal(detectFilePath("cmd/orb"), "cmd/orb");
  assert.equal(detectFilePath("src/lib/utils.js"), "src/lib/utils.js");
  assert.equal(detectFilePath("internal/ratelimit"), "internal/ratelimit");
});

test("numericColumns marks the columns whose body cells all read as quantities", () => {
  const cell = t => (t === null ? [] : [{ t }]);
  const table = list => list.map(r => r.map(cell));
  assert.deepEqual(numericColumns(table([
    [null, "before", "after"],
    ["p99, 64 goroutines", "4.82 ms", "0.19 ms"],
    ["throughput", "2.1M ops/s", "26.4M ops/s"],
    ["allocations per op", "2", "0"],
  ])), [false, true, true]);
  assert.deepEqual(numericColumns(table([
    ["metric", "share", "speedup", "cost", "delta"],
    ["a", "42%", "12.5x", "$1,024.50", "-0.5"],
    ["b", "—", "3×", "$3", "+18"],
  ])), [false, true, true, true, true]);
  // A column with words, versions, dates or times in it stays text.
  assert.deepEqual(numericColumns(table([
    ["name", "version", "date", "time", "note"],
    ["orb", "v1.2.3", "2025-04-12", "12:40", "4.82 ms then 0.19 ms"],
    ["pi", "1.8", "2025-04-13", "09:10", "fast"],
  ])), [false, false, false, false, false]);
  assert.deepEqual(numericColumns([]), []);
  assert.deepEqual(numericColumns(table([["only", "a header"]])), [false, false]);
});

test("formatQuote formats trimmed selection as blockquote with trailing blank line", () => {
  assert.equal(formatQuote("  hello world  "), "> hello world\n\n");
  assert.equal(formatQuote("line 1\n\nline 2\n"), "> line 1\n>\n> line 2\n\n");
  assert.equal(formatQuote("   "), "");
});

test("fileIconName maps dirs and extensions to icon names", () => {
  assert.equal(fileIconName("src", true), "folder");
  assert.equal(fileIconName("photo.png", false), "image");
  assert.equal(fileIconName("clip.mp4", false), "video");
  assert.equal(fileIconName("App.svelte", false), "file-code");
  assert.equal(fileIconName("notes.md", false), "file-code");
  assert.equal(fileIconName("archive.bin", false), "file");
});

test("processIconName maps live process kinds and verbs to Bytesize icon names", () => {
  assert.equal(processIconName("subagent", "scout"), "eye");
  assert.equal(processIconName("subagent", "SCOUT"), "eye");
  assert.equal(processIconName("subagent", "worker"), "lightning");
  assert.equal(processIconName("subagent", ""), "lightning");
  assert.equal(processIconName("job", "npm run build"), "activity");
  assert.equal(processIconName("peer", "ask"), "send");
  assert.equal(processIconName("action", "bash"), "terminal");
  assert.equal(processIconName("", ""), "terminal");
});

test("extractInvitationFromURL supports #join=, #orb-mitosis:v1:, ?join=, and ignores normal URLs", () => {
  const token = "orb-mitosis:v1:eyJwZWVyX2lkIjoib3JiOmVkMjU1MTk6QUJDIiwidG9rZW4iOiJ0b2siLCJsb2NhdG9yIjoid3NzOi8vcmVsYXkifQ";
  assert.equal(extractInvitationFromURL({ hash: `#join=${token}`, search: "" }), token);
  assert.equal(extractInvitationFromURL({ hash: `#${token}`, search: "" }), token);
  assert.equal(extractInvitationFromURL({ hash: "", search: `?join=${token}` }), token);
  assert.equal(extractInvitationFromURL({ hash: "", search: `?mock=1&join=${encodeURIComponent(token)}` }), token);
  assert.equal(extractInvitationFromURL({ hash: "#section-1", search: "?foo=bar" }), "");
  assert.equal(extractInvitationFromURL({ hash: "", search: "" }), "");
});

test("collectTabActivity decomposes stacked peer ex.children and preserves state", () => {
  const act = collectTabActivity(
    { id: "t1", busy: true },
    [
      {
        k: "peer-batch",
        kind: "peer",
        live: true,
        exchange: {
          scope: "subagent",
          who: "3 subagents",
          live: true,
          children: [
            { key: "c1", who: "scout", text: "Map URL hash handlers", steps: "grep store.svelte.js", state: "completed", live: false },
            { key: "c2", who: "worker", text: "Build stacked UI rows", steps: "edit LiveActivityBar.svelte", state: "running", live: true },
            { key: "c3", who: "reviewer", text: "Verify mobile Safari", steps: "npm test", state: "queued", live: false },
          ],
        },
      },
    ],
  );
  assert.equal(act.processes.length, 3);
  assert.deepEqual(
    act.processes.map(p => [p.verb, p.state, p.target]),
    [
      ["scout", "completed", "Map URL hash handlers"],
      ["worker", "running", "Build stacked UI rows"],
      ["reviewer", "queued", "Verify mobile Safari"],
    ],
  );
});

test("qrToSvg generates a valid SVG QR code for pairing URLs", () => {
  const svg = qrToSvg("https://ordalietech.github.io/orb/#join=orb-mitosis:v1:DEMO-TEST-PAYLOAD");
  assert.ok(svg.startsWith("<svg "));
  assert.ok(svg.includes("</svg>"));
  assert.ok(svg.includes("<path d=\"M"));
});
