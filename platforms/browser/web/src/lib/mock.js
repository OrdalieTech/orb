// Synthetic Mitosis peer mock for `?bench=1` and automated headless performance benchmarking.
// Exposes realistic multi-device state, heavy conversations (2,000–10,000 rows), high-frequency
// streaming simulation, folder browsing, models, providers, accounts, plugins, and remote terminal.

const BUILTIN_COMMANDS = [
  { name: "new", hint: "fresh session · optional first message" },
  { name: "compact", hint: "summarize to free context · optional focus" },
  { name: "name", hint: "name this session" },
  { name: "model", hint: "model and reasoning", now: true },
  { name: "copy", hint: "copy the last answer", now: true },
  { name: "sessions", hint: "all sessions", now: true },
  { name: "pair", hint: "Mitosis: scan or share a code", now: true },
  { name: "login", hint: "providers and accounts", now: true },
  { name: "plugins", hint: "turn plugins on and off", now: true },
  { name: "mcp", hint: "manage MCP servers", now: true },
];

// The screen a command opens, as the view's navigation() answers it ({nav}); the rest go to the Orb.
const NAVIGATION = {
  model: "model", sessions: "home", resume: "home", mitosis: "pair", pair: "pair",
  login: "providers", providers: "providers", accounts: "providers", plugins: "plugins", mcp: "mcp",
};

// The models the mock's Orbs run, as the view describes them; the scores are the Artificial Analysis
// Intelligence Index of 2026-12-21.
const MODELS = {
  "anthropic/claude-opus-5-6": { name: "Claude Opus 5.6" },
  "anthropic/claude-sonnet-5-6": { name: "Claude Sonnet 5.6" },
  "anthropic/claude-opus-5-5": { name: "Claude Opus 5.5", score: 55, older: true },
  "openai/gpt-5.4": { name: "GPT-5.4" },
  "openai/gpt-5.4-mini": { name: "GPT-5.4 mini" },
  "openai-codex/gpt-6.3-astra": { name: "GPT-6.3 Astra", score: 61 },
  "openai-codex/gpt-5.3-codex": { name: "GPT-5.3 Codex", older: true },
  "google/gemini-4-neon": { name: "Gemini 4 Neon", score: 59 },
  "google/gemini-4-argon": { name: "Gemini 4 Argon" },
  "google/gemini-3-pro": { name: "Gemini 3 Pro", older: true },
  "google/gemini-2.5-pro": { name: "Gemini 2.5 Pro" },
  "google/gemini-2.5-flash": { name: "Gemini 2.5 Flash", older: true },
  "mistral/mistral-large-latest": { name: "Mistral Large" },
  "openrouter/anthropic/claude-sonnet-5-6": { name: "Claude Sonnet 5.6" },
};
const listed = ids => ids.map(id => ({ id, name: id.slice(id.indexOf("/") + 1), ...MODELS[id] }));

export function generateHeavyRows(count = 2000, prefix = "r") {
  const rows = [];
  const langs = ["go", "ts", "sql", "bash"];
  for (let i = 0; i < count; i++) {
    const mod = i % 6;
    if (mod === 0) {
      rows.push({
        k: `${prefix}-${i}`,
        entry_id: `e-${prefix}-${i}`,
        kind: "you",
        text: `Turn #${(i / 6) | 0}: inspect @platforms/browser/web/src/App.svelte and /skill:perf-audit for frame budget regressions (#${i})`,
      });
    } else if (mod === 1) {
      rows.push({
        k: `${prefix}-${i}`,
        kind: "run",
        live: false,
        say: [{ t: "Read " }, { t: "VirtualTranscript.svelte", c: true }, { t: ", edited " }, { t: "store.svelte.js", c: true }, { t: ", ran tests" }],
        now: "",
        ...(i % 36 === 1 ? { failed: 1, open: true } : {}),
        actions: [
          { k: `${prefix}-${i}-t`, verb: "thought", did: "thought", target: "planning virtualizer height cache and prefix sums", live: false, failed: false },
          { k: `${prefix}-${i}-a1`, verb: "read", did: "read", target: "platforms/browser/web/src/components/VirtualTranscript.svelte", result: "194 ln", live: false, failed: false },
          { k: `${prefix}-${i}-a2`, verb: "edit", did: "edited", target: "platforms/browser/web/src/lib/store.svelte.js", result: "+14 -6", live: false, failed: false },
          { k: `${prefix}-${i}-a3`, verb: "bash", did: "ran", target: "go test ./mitosis/view/...", result: i % 36 === 1 ? "exit 1" : "ok  	github.com/OrdalieTech/orb/mitosis/view	0.42s", live: false, failed: i % 36 === 1 },
        ],
      });
    } else if (mod === 2) {
      rows.push({
        k: `${prefix}-${i}`,
        kind: "md",
        block: {
          type: "h",
          level: 2,
          spans: [{ t: `Analysis step ${i}` }],
        },
      });
    } else if (mod === 3) {
      rows.push({
        k: `${prefix}-${i}`,
        kind: "md",
        block: {
          type: "p",
          spans: [
            { t: "Measured layout pass on " },
            { t: "VirtualTranscript.svelte", c: true },
            { t: " with " },
            { t: `${count} rows`, b: true },
            { t: ": keeping DOM nodes bounded below 30 ensures steady 120 Hz scrolling and sub-millisecond streaming updates across " },
            { t: "Mitosis", i: true },
            { t: " frames." },
          ],
        },
      });
    } else if (mod === 4) {
      const lang = langs[i % langs.length];
      rows.push({
        k: `${prefix}-${i}`,
        kind: "md",
        block: {
          type: "code",
          lang,
          text: `// benchmark sample block ${i}\nfunction measureRange(scrollTop, viewportHeight, offsets) {\n  const start = lowerBound(offsets, scrollTop) - 6;\n  const end = lowerBound(offsets, scrollTop + viewportHeight) + 8;\n  return [Math.max(0, start), Math.min(offsets.length - 1, end)];\n}`,
        },
      });
    } else {
      rows.push({
        k: `${prefix}-${i}`,
        kind: "md",
        block: {
          type: "table",
          rows: [
            [[{ t: "Metric" }], [{ t: "Baseline" }], [{ t: "Svelte Virtual" }]],
            [[{ t: "DOM nodes" }], [{ t: `${count * 4}` }], [{ t: "24" }]],
            [[{ t: "Frame P95" }], [{ t: "48.2 ms" }], [{ t: "2.1 ms" }]],
          ],
        },
      });
    }
  }
  return rows;
}

export function createMockPeer({ emit, rowCount = 2000, tabCount = 0, demo = "" }) {
  const search = typeof location !== "undefined" ? new URLSearchParams(location.search) : null;
  const swarmMode = search?.get("swarm") === "1";
  const demoMode = demo || search?.get("demo") || "";
  const runningMode = demoMode === "running";
  const subagentsMode = demoMode === "subagents";
  const onboardMode = demoMode === "onboard";
  const showcaseMode = demoMode === "showcase";
  const standaloneMode = demoMode === "standalone";
  const instrumentMode = demoMode === "instrument";
  let localKeys = new Map();
  const requestedTabs = tabCount > 0 ? tabCount : (parseInt(search?.get("tabs") || "0", 10) || 0);
  const selfId = "orb:ed25519:TABBENCH00000000000000000000000000000000001";
  const macId = "orb:ed25519:MACBOOKP00000000000000000000000000000000002";
  const boxId = "orb:ed25519:SERVERBX00000000000000000000000000000000003";
  const labId = "orb:ed25519:ORDLAB0300000000000000000000000000000000004";
  const fedId = "orb:ed25519:FEDORAWK00000000000000000000000000000000005";
  const phnId = "orb:ed25519:ONEPLS1500000000000000000000000000000000006";
  const botId = "orb:ed25519:GROKVM0000000000000000000000000000000000007";

  const now = Date.now();
  // Devices that pay a provider by API key: machine id -> [provider, default model]. They answer
  // `accounts` with that key alone and `models` with that model (instrument demo).
  const keyed = new Map();
  const heavyRows = generateHeavyRows(swarmMode ? 12 : rowCount, "heavy");
  const lightRows = generateHeavyRows(swarmMode ? 12 : 48, "light");

  const machines = [
    {
      id: selfId,
      name: "this tab",
      self: true,
      connected: true,
      version: "0.27.0",
      launch: false,
      hue: 0,
      running: [{ instance: "inst-tab", label: "scratch", busy: false }],
      folders: [],
    },
    {
      id: macId,
      name: "MacBook Pro",
      self: false,
      connected: true,
      version: "0.27.0",
      launch: true,
      hue: 1,
      running: [
        { instance: "inst-1", label: "orb · heavy benchmark", busy: false },
        { instance: "inst-2", label: "ordalie-back · deploy", busy: true },
      ],
      folders: [
        { cwd: "/Users/baudouin/Documents/GitHub/orb", threads: 24, modified: now - 120000, live: true },
        { cwd: "/Users/baudouin/Documents/GitHub/ordalie-back", threads: 11, modified: now - 3600000, live: false },
        { cwd: "/Users/baudouin/Documents/GitHub/mygo", threads: 6, modified: now - 86400000, live: false },
      ],
    },
    {
      id: boxId,
      name: "hetzner-01",
      self: false,
      connected: true,
      version: "0.26.0",
      launch: true,
      hue: 2,
      running: [],
      folders: [
        { cwd: "/srv/agents/buzz", threads: 8, modified: now - 7200000, live: false },
      ],
    },
  ];

  const branchSnapshots = new Map();
  const mockSharedFiles = new Map([
    [
      "notes/todo.md",
      {
        content: "# Mitosis Shared Notes\n\n- [x] Wire shared file pack\n- [ ] Test offline edits\n- [ ] Sync across MacBook Pro and browser\n",
        binary: false,
        mime: "text/markdown",
        mod_time: now - 120000,
      },
    ],
    [
      "notes/design.md",
      {
        content: "# Architecture\n\nShared files sync via Mitosis class `files`.\n",
        binary: false,
        mime: "text/markdown",
        mod_time: now - 360000,
      },
    ],
  ]);
  const mockPeerFiles = new Map([
    [
      "~/orb/README.md",
      {
        content: "# Orb\n\nDistributed AI agent workspace.\n",
        binary: false,
        mime: "text/markdown",
        mod_time: now - 600000,
      },
    ],
    [
      "~/orb/notes/gateway-rollout.md",
      {
        content: [
          "# Gateway rollout",
          "",
          "The token bucket ships behind `RATE_LIMIT_V2`, one region at a time. Each tenant keeps its own bucket in `internal/gateway/bucket.go`, refilled lazily on read.",
          "",
          "## Before Friday",
          "",
          "- [x] Benchmark with 64 tenants",
          "- [x] Move the refill into `tryConsume`",
          "- [ ] Canary on prod-eu-1",
          "- [ ] Watch p99 for a day",
          "",
          "## Numbers",
          "",
          "1. p99 latency 4.82 ms before, 0.19 ms after",
          "2. No allocations on the hot path",
          "",
          "```sh",
          "go test -race ./internal/gateway",
          "```",
          "",
        ].join("\n"),
        binary: false,
        mime: "text/markdown",
        mod_time: now - 3600000,
      },
    ],
    [
      "~/orb/internal/gateway/bucket.go",
      {
        content: [
          "package gateway",
          "",
          "import (",
          "\t\"sync/atomic\"",
          "\t\"time\"",
          ")",
          "",
          "// Bucket is a token bucket refilled lazily on read, so an idle tenant costs nothing.",
          "type Bucket struct {",
          "\trate  int64 // tokens per second",
          "\tburst int64",
          "\tstate atomic.Int64 // tokens<<32 | last refill in ms",
          "}",
          "",
          "func NewBucket(rate, burst int64) *Bucket {",
          "\tb := &Bucket{rate: rate, burst: burst}",
          "\tb.state.Store(burst << 32)",
          "\treturn b",
          "}",
          "",
          "func (b *Bucket) tryConsume(now time.Time) bool {",
          "\tfor {",
          "\t\told := b.state.Load()",
          "\t\ttokens, last := old>>32, old&0xffffffff",
          "\t\tms := now.UnixMilli() & 0xffffffff",
          "\t\ttokens = min(b.burst, tokens+(ms-last)*b.rate/1000)",
          "\t\tif tokens < 1 {",
          "\t\t\treturn false",
          "\t\t}",
          "\t\tif b.state.CompareAndSwap(old, (tokens-1)<<32|ms) {",
          "\t\t\treturn true",
          "\t\t}",
          "\t}",
          "}",
          "",
        ].join("\n"),
        binary: false,
        mime: "text/x-go",
        mod_time: now - 5400000,
      },
    ],
    [
      "~/orb/src/main.go",
      {
        content: "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hello orb\")\n}\n",
        binary: false,
        mime: "text/x-go",
        mod_time: now - 900000,
      },
    ],
  ]);

  const tabs = [
    {
      id: "tab-heavy",
      title: `Heavy conversation (${rowCount} rows)`,
      peer: macId,
      where: "MacBook Pro",
      remote: true,
      cwd: "/Users/baudouin/Documents/GitHub/orb",
      busy: false,
      acting: false,
      online: true,
      asleep: false,
      loaded: true,
      earlier: true,
      streaming: false,
      status: "",
      model: "anthropic/claude-sonnet-5-6",
      thinking: "high",
      levels: ["off", "low", "medium", "high", "max"],
      context: 0.64,
      tokens: 128000,
      cost: 1.42,
      usage: {
        plan: "Max 20x",
        at: now - 60000,
        windows: [
          { name: "5h", left: 74, resets: now + 3 * 3600000 },
          { name: "7d", left: 41, resets: now + 4 * 86400000 },
        ],
      },
      ask: null,
      slots: [{ key: "tasks", lines: ["[x] Profile virtualizer", "[ ] Measure streaming P99"], alarm: false }],
      unread: 0,
      commands: [{ name: "review", hint: "code review current diff" }],
      models: listed([
        "anthropic/claude-sonnet-5-6",
        "anthropic/claude-opus-5-5",
        "openai/gpt-5.4",
        "openai-codex/gpt-5.3-codex",
        "google/gemini-3-pro",
      ]),
    },
    {
      id: "tab-live",
      title: "Deploy pipeline check",
      peer: macId,
      where: "MacBook Pro",
      remote: true,
      cwd: "/Users/baudouin/Documents/GitHub/ordalie-back",
      busy: true,
      acting: false,
      online: true,
      asleep: false,
      loaded: true,
      earlier: false,
      streaming: true,
      status: "running tests…",
      model: "openai-codex/gpt-5.3-codex",
      thinking: "medium",
      levels: ["off", "low", "medium", "high"],
      context: 0.86,
      tokens: 172000,
      cost: 0.38,
      usage: {
        plan: "Pro",
        at: now - 120000,
        windows: [{ name: "5h", left: 12, resets: now + 90 * 60000 }],
      },
      ask: null,
      slots: [],
      unread: 2,
      commands: [],
      models: listed(["openai-codex/gpt-5.3-codex", "anthropic/claude-sonnet-5-6"]),
    },
  ];

  // The view's working set (see balance), set up once every mode has filled tabs and entries.
  let known = null; // every conversation the view has loaded once, by tab id
  let entryTab = null; // history key -> its tab id, loaded or not
  let seenAt = null; // tab id -> when it last showed
  let shownIds = new Set();
  const parked = []; // [entry key, tab]: conversations the view has unloaded, open brings them back
  let stallEarlier = false; // bench: the view never answers `earlier`
  let writeDelay = 0; // bench: fs.write answers this many ms later
  const entries = [
    { key: "t:tab-heavy", title: tabs[0].title, machine: macId, cwd: tabs[0].cwd, modified: now - 60000, live: false, asks: false, tab: "tab-heavy", deletable: false },
    { key: "t:tab-live", title: tabs[1].title, machine: macId, cwd: tabs[1].cwd, modified: now - 30000, live: true, asks: false, tab: "tab-live", deletable: false },
    ...Array.from({ length: 120 }, (_, i) => ({
      key: `s:thread-${i}`,
      title: `Archived session #${i + 1} · ${["refactor", "mitosis", "tui", "wasm", "deploy", "mcp"][i % 6]}`,
      machine: i % 3 === 0 ? boxId : macId,
      cwd: i % 3 === 0 ? "/srv/agents/buzz" : "/Users/baudouin/Documents/GitHub/orb",
      modified: now - (i + 2) * 3600000,
      live: false,
      asks: false,
      tab: "",
      deletable: true,
    })),
  ];

  const rowMap = new Map([
    ["tab-heavy", heavyRows],
    ["tab-live", lightRows],
  ]);

  // High-volume benchmark mode (`?bench=1&tabs=50&rows=1000`):
  // Seed `requestedTabs` realistic workspaces, each with `rowCount` mixed rows.
  if (requestedTabs > 2) {
    // Also scale tab-live to `rowCount` so all benchmark tabs have uniform row volume.
    rowMap.set("tab-live", generateHeavyRows(rowCount, "tab-live"));
    const topics = [
      "virtualizer audit",
      "mitosis sync",
      "wasm bridge",
      "carousel physics",
      "deploy pipeline",
      "sql migrations",
      "mcp tools",
      "terminal pty",
    ];
    const models = listed([
      "anthropic/claude-sonnet-5-6",
      "anthropic/claude-opus-5-5",
      "openai/gpt-5.4",
      "openai-codex/gpt-5.3-codex",
      "google/gemini-3-pro",
    ]);
    for (let idx = 2; idx < requestedTabs; idx++) {
      const id = `tab-bench-${idx + 1}`;
      const isBox = idx % 3 === 0;
      const peer = isBox ? boxId : macId;
      const where = isBox ? "hetzner-01" : "MacBook Pro";
      const cwd = isBox ? "/srv/agents/buzz" : "/Users/baudouin/Documents/GitHub/orb";
      const title = `Bench #${idx + 1} · ${topics[idx % topics.length]}`;
      tabs.push({
        id,
        title,
        peer,
        where,
        remote: true,
        cwd,
        busy: idx % 7 === 0,
        acting: false,
        online: true,
        asleep: false,
        loaded: true,
        earlier: true,
        streaming: false,
        status: idx % 7 === 0 ? "working…" : "",
        model: models[idx % models.length].id,
        thinking: idx % 2 === 0 ? "high" : "medium",
        levels: ["off", "low", "medium", "high", "max"],
        context: Number((0.15 + ((idx * 13) % 75) / 100).toFixed(2)),
        tokens: 24000 + idx * 3200,
        cost: Number((0.12 + idx * 0.04).toFixed(2)),
        usage: null,
        ask: null,
        slots: [],
        unread: idx % 5 === 0 ? 1 : 0,
        commands: [],
        models,
      });
      entries.splice(idx, 0, {
        key: `t:${id}`,
        title,
        machine: peer,
        cwd,
        modified: now - (idx + 1) * 15000,
        live: idx % 7 === 0,
        asks: false,
        tab: id,
        deletable: false,
      });
      rowMap.set(id, generateHeavyRows(rowCount, id));
    }
  }

  if (swarmMode) {
    machines.length = 0;
    tabs.length = 0;
    entries.length = 0;
    rowMap.clear();

    const makeTab = (id, title, peer, where, cwd, opts = {}) => ({
      id,
      title,
      peer,
      where,
      remote: peer !== selfId,
      cwd,
      busy: !!opts.busy,
      acting: false,
      online: true,
      asleep: !!opts.asleep,
      loaded: true,
      earlier: false,
      streaming: !!opts.busy,
      status: opts.status || "",
      model: opts.model || "google/gemini-4-neon",
      thinking: "high",
      levels: ["off", "low", "medium", "high"],
      context: opts.context || 0.28,
      tokens: opts.tokens || Math.round((opts.context || 0.28) * 200000),
      cost: opts.cost || 0.24,
      usage: null,
      ask: opts.ask || null,
      slots: [],
      unread: opts.unread || 0,
      commands: [],
      models: listed(["google/gemini-4-neon", "anthropic/claude-opus-5-6"]),
    });

    machines.push(
      { id: selfId, name: "this tab", self: true, connected: true, version: "0.28.0", launch: false, hue: 0, running: [], folders: [] },
      { id: macId, name: "MacBook Pro", self: false, connected: true, version: "0.28.0", launch: true, hue: 1, running: [
        { instance: "s-mac-1", label: "orb · Mitosis protocol perf", busy: true },
        { instance: "s-mac-2", label: "orb · TUI layout cleanup", busy: true },
        { instance: "s-mac-3", label: "longboy · ingest worker", busy: false },
        { instance: "s-mac-4", label: "ordalie-front · drawer polish", busy: false },
      ], folders: [{ cwd: "/Users/baudouin/Documents/GitHub/orb", threads: 24, modified: now - 30000, live: true }] },
      { id: labId, name: "ordalie-lab-3", self: false, connected: true, version: "0.28.0", launch: true, hue: 2, running: [
        { instance: "s-lab-1", label: "ordalie-back · staging deploy", busy: true },
        { instance: "s-lab-2", label: "ordalie-back · sqlc migration 042", busy: true },
        { instance: "s-lab-3", label: "longboy · clickhouse rollup", busy: false },
        { instance: "s-lab-4", label: "ops · cert renewal", busy: false },
      ], folders: [{ cwd: "/home/ordalie/ordalie-back", threads: 18, modified: now - 40000, live: true }] },
      { id: fedId, name: "fedora", self: false, connected: true, version: "0.28.0", launch: true, hue: 3, running: [
        { instance: "s-fed-1", label: "orb · linux e2e matrix", busy: true },
        { instance: "s-fed-2", label: "orb · fixtures-check", busy: false },
        { instance: "s-fed-3", label: "bench · tailcat throughput", busy: true },
      ], folders: [{ cwd: "/home/b-arbaretier/orb", threads: 12, modified: now - 90000, live: true }] },
      { id: phnId, name: "OnePlus 15", self: false, connected: true, version: "0.28.0", launch: true, hue: 4, running: [
        { instance: "s-phn-1", label: "notes · client brief Ledoux", busy: false },
        { instance: "s-phn-2", label: "android · APK smoke test", busy: true },
      ], folders: [{ cwd: "/data/data/tech.ordalie.orb/files/linux/files/home", threads: 5, modified: now - 180000, live: false }] },
      { id: botId, name: "grok-bot-vm", self: false, connected: false, version: "0.27.0", launch: true, hue: 5, running: [], folders: [{ cwd: "/srv/bot", threads: 4, modified: now - 3600000, live: false }] },
    );

    const swarmTabs = [
      makeTab("tab-coord", "Swarm coordinator", selfId, "this tab", "/workspace", { busy: true, context: 0.34 }),
      makeTab("tab-mac-1", "Mitosis protocol perf", macId, "MacBook Pro", "/Users/baudouin/Documents/GitHub/orb", { busy: true, context: 0.72 }),
      makeTab("tab-mac-2", "TUI layout cleanup", macId, "MacBook Pro", "/Users/baudouin/Documents/GitHub/orb", { busy: true, context: 0.51 }),
      makeTab("tab-mac-3", "Longboy ingest worker", macId, "MacBook Pro", "/Users/baudouin/Documents/GitHub/longboy", { busy: false, context: 0.22 }),
      makeTab("tab-lab-1", "Staging deploy", labId, "ordalie-lab-3", "/home/ordalie/ordalie-back", { busy: true, context: 0.84, ask: { id: "a1", owner: "permissions", title: "Run docker compose up on staging?", choices: ["approve", "deny"] } }),
      makeTab("tab-lab-2", "SQLC migration 042", labId, "ordalie-lab-3", "/home/ordalie/ordalie-back", { busy: true, context: 0.61 }),
      makeTab("tab-lab-3", "ClickHouse rollup", labId, "ordalie-lab-3", "/home/ordalie/longboy", { busy: false, context: 0.19 }),
      makeTab("tab-fed-1", "Linux e2e matrix", fedId, "fedora", "/home/b-arbaretier/orb", { busy: true, context: 0.48 }),
      makeTab("tab-fed-2", "Fixtures check", fedId, "fedora", "/home/b-arbaretier/orb", { busy: false, context: 0.15 }),
      makeTab("tab-phn-1", "Client brief Ledoux", phnId, "OnePlus 15", "/data/data/tech.ordalie.orb/files/linux/files/home", { busy: false, context: 0.12 }),
    ];
    tabs.push(...swarmTabs);

    const sessByTab = {
      "tab-coord": "s-coord",
      "tab-mac-1": "s-mac-1",
      "tab-mac-2": "s-mac-2",
      "tab-mac-3": "s-mac-3",
      "tab-lab-1": "s-lab-1",
      "tab-lab-2": "s-lab-2",
      "tab-lab-3": "s-lab-3",
      "tab-fed-1": "s-fed-1",
      "tab-fed-2": "s-fed-2",
      "tab-phn-1": "s-phn-1",
    };
    for (const t of swarmTabs) {
      entries.push({
        key: `t:${t.peer}|${sessByTab[t.id]}`,
        title: t.title,
        machine: t.peer,
        cwd: t.cwd,
        modified: now - 15000,
        live: t.busy,
        asks: !!t.ask,
        tab: t.id,
        deletable: false,
      });
    }
    // Add a couple of asleep/archived threads on offline & online peers
    entries.push(
      { key: `t:${botId}|s-bot-1`, title: "Nightly scraper run", machine: botId, cwd: "/srv/bot", modified: now - 7200000, live: false, asks: false, tab: "", deletable: false },
      { key: `t:${botId}|s-bot-2`, title: "Digest summary", machine: botId, cwd: "/srv/bot", modified: now - 14400000, live: false, asks: false, tab: "", deletable: false },
      { key: `t:${macId}|s-mac-old`, title: "Bench relay throughput", machine: macId, cwd: "/Users/baudouin/Documents/GitHub/orb", modified: now - 3600000, live: false, asks: false, tab: "", deletable: false },
    );

    // Populate peer-to-peer exchanges & local subagents so synapses and micro-spores light up!
    rowMap.set("tab-coord", [
      { k: "c1", kind: "peer", text: "Run benchmarks on protocol.Write", live: true, exchange: { dir: "out", scope: "peer", who: "MacBook Pro · Mitosis protocol perf", peer: macId, session: "s-mac-1", text: "Run benchmarks on protocol.Write", status: "sent", live: true } },
      { k: "c2", kind: "peer", text: "Verify staging deploy once migration 042 lands", live: false, exchange: { dir: "out", scope: "peer", who: "ordalie-lab-3 · Staging deploy", peer: labId, session: "s-lab-1", text: "Verify staging deploy once migration 042 lands", status: "queued" } },
      { k: "c3", kind: "peer", text: "Kick off Linux e2e matrix", live: false, exchange: { dir: "out", scope: "peer", who: "fedora · Linux e2e matrix", peer: fedId, session: "s-fed-1", text: "Kick off Linux e2e matrix", status: "sent" } },
    ]);
    rowMap.set("tab-mac-1", [
      { k: "m1", kind: "peer", text: "Audit sync.Pool races in protocol.go", live: true, exchange: { dir: "out", scope: "subagent", who: "reviewer", text: "Audit sync.Pool races in protocol.go", status: "working", live: true } },
      { k: "m2", kind: "peer", text: "Profile Validate() allocations", live: false, exchange: { dir: "out", scope: "subagent", who: "scout", text: "Profile Validate() allocations", status: "3 steps", reply: "0 B/op confirmed across 128B–256KiB." } },
      { k: "m3", kind: "peer", text: "Run fixtures-check against new protocol.go", live: false, exchange: { dir: "out", scope: "peer", who: "fedora · Fixtures check", peer: fedId, session: "s-fed-2", text: "Run fixtures-check against new protocol.go", status: "sent" } },
    ]);
    rowMap.set("tab-lab-2", [
      { k: "l1", kind: "peer", text: "Migration 042 verified, safe to deploy", live: true, exchange: { dir: "out", scope: "peer", who: "ordalie-lab-3 · Staging deploy", peer: labId, session: "s-lab-1", text: "Migration 042 verified, safe to deploy", status: "sent", live: true } },
      { k: "l2", kind: "peer", text: "Check index lock duration", live: true, exchange: { dir: "out", scope: "subagent", who: "worker", text: "Check index lock duration", status: "working", live: true } },
    ]);
    rowMap.set("tab-fed-1", [
      { k: "f1", kind: "peer", text: "Run F9 case-sensitive suite", live: true, exchange: { dir: "out", scope: "subagent", who: "runner-f9", text: "Run F9 case-sensitive suite", status: "working", live: true } },
      { k: "f2", kind: "peer", text: "Run Wasm portability checks", live: false, exchange: { dir: "out", scope: "subagent", who: "runner-wasm", text: "Run Wasm portability checks", status: "done", reply: "All Wasm packages pass." } },
    ]);
    rowMap.set("tab-phn-1", [
      { k: "p1", kind: "peer", text: "Summary pushed to MacBook memory", live: false, exchange: { dir: "out", scope: "peer", who: "MacBook Pro · Longboy ingest worker", peer: macId, session: "s-mac-3", text: "Summary pushed to MacBook memory", status: "sent" } },
    ]);
  }

  let summaryText = "1 working · Deploy pipeline check";

  if (subagentsMode) {
    machines.length = 0;
    tabs.length = 0;
    entries.length = 0;
    rowMap.clear();

    machines.push(
      {
        id: selfId,
        name: "this tab",
        self: true,
        connected: true,
        version: "0.28.0",
        launch: false,
        hue: 0,
        running: [],
        folders: [],
      },
      {
        id: labId,
        name: "ordalie-lab-3",
        self: false,
        connected: true,
        version: "0.28.0",
        launch: true,
        hue: 2,
        running: [
          { instance: "inst-sub-1", label: "orb · Parallel subagent audit", busy: true },
        ],
        folders: [
          { cwd: "/home/ordalie/orb", threads: 18, modified: now - 12000, live: true },
        ],
      },
    );

    const subProcesses = [
      {
        key: "sub-scout-1",
        verb: "scout",
        target: "Map all Mitosis invitation parsing & URL hash handlers across web and Go",
        detail: "grep · platforms/browser/web/src/lib/store.svelte.js",
        kind: "subagent",
        state: "completed",
      },
      {
        key: "sub-worker-2",
        verb: "worker",
        target: "Implement stacked multi-subagent rows in WorkLine and TranscriptRow",
        detail: "edit · src/components/WorkLine.svelte",
        kind: "subagent",
        state: "running",
      },
      {
        key: "sub-reviewer-3",
        verb: "reviewer",
        target: "Verify mobile 390px viewport layout, QR contrast, and unit test coverage",
        detail: "bash · npm test && npm run build",
        kind: "subagent",
        state: "running",
      },
    ];

    tabs.push({
      id: "tab-subagents",
      title: "Parallel subagent audit",
      peer: labId,
      where: "ordalie-lab-3",
      remote: true,
      cwd: "/home/ordalie/orb",
      busy: true,
      acting: false,
      online: true,
      asleep: false,
      loaded: true,
      earlier: false,
      streaming: false,
      status: "3 subagents · 2 running, 1 done",
      model: "anthropic/claude-sonnet-5-6",
      thinking: "high",
      levels: ["off", "low", "medium", "high", "max"],
      context: 0.36,
      tokens: 72000,
      cost: 0.44,
      usage: {
        plan: "Max 20x",
        at: now - 30000,
        windows: [{ name: "5h", left: 82, resets: now + 3 * 3600000 }],
      },
      ask: null,
      slots: [],
      unread: 0,
      processes: subProcesses,
      commands: [],
      models: listed(["anthropic/claude-sonnet-5-6"]),
    });

    entries.push({
      key: "t:tab-subagents",
      title: "Parallel subagent audit",
      machine: labId,
      cwd: "/home/ordalie/orb",
      modified: now - 10000,
      live: true,
      asks: false,
      tab: "tab-subagents",
      deletable: false,
    });

    rowMap.set("tab-subagents", [
      {
        k: "sub-u1",
        kind: "you",
        text: "Audit the web subagents UI and browser QR pairing flow in parallel.",
        entry_id: "e-sub-1",
      },
      {
        k: "sub-a1",
        kind: "md",
        block: {
          kind: "p",
          spans: [
            { text: "Dispatching three parallel subagents, a " },
            { text: "scout", style: "b" },
            { text: ", a " },
            { text: "worker", style: "b" },
            { text: ", and a " },
            { text: "reviewer", style: "b" },
            { text: ", to cover discovery, implementation, and verification simultaneously." },
          ],
        },
      },
      {
        k: "sub-peer-1",
        kind: "peer",
        live: true,
        exchange: {
          scope: "subagent",
          dir: "out",
          who: "3 subagents",
          status: "2 running · 1 completed",
          live: true,
          children: [
            {
              key: "sub-scout-1",
              who: "scout",
              text: "Map all Mitosis invitation parsing & URL hash handlers across web and Go",
              steps: "grep · platforms/browser/web/src/lib/store.svelte.js",
              state: "completed",
              live: false,
            },
            {
              key: "sub-worker-2",
              who: "worker",
              text: "Implement stacked multi-subagent rows in WorkLine and TranscriptRow",
              steps: "edit · src/components/WorkLine.svelte",
              state: "running",
              live: true,
            },
            {
              key: "sub-reviewer-3",
              who: "reviewer",
              text: "Verify mobile 390px viewport layout, QR contrast, and unit test coverage",
              steps: "bash · npm test && npm run build",
              state: "running",
              live: true,
            },
          ],
        },
      },
    ]);

    summaryText = "3 subagents · Parallel subagent audit";
  }

  if (showcaseMode) {
    machines.length = 0;
    tabs.length = 0;
    entries.length = 0;
    rowMap.clear();
    const cwd = "/Users/alex/code/acme-api";
    const showcaseModels = listed([
      "anthropic/claude-opus-5-6",
      "anthropic/claude-sonnet-5-6",
      "google/gemini-4-neon",
      "google/gemini-4-argon",
      "openai-codex/gpt-6.3-astra",
    ]);

    machines.push(
      { id: selfId, name: "this browser", self: true, connected: true, version: "0.34.8", launch: false, hue: 0, running: [], folders: [] },
      {
        id: macId, name: "MacBook Pro", self: false, connected: true, version: "0.34.8", launch: true, hue: 1,
        running: [{ instance: "inst-1", label: "acme-api · Rate limiter refactor", busy: false }],
        folders: [
          { cwd, threads: 18, modified: now - 60000, live: true },
          { cwd: "/Users/alex/code/web-studio", threads: 9, modified: now - 3600000, live: false },
          { cwd: "/Users/alex/code/infra-k8s", threads: 6, modified: now - 12 * 3600000, live: false },
        ],
      },
      {
        id: boxId, name: "prod-eu-1", self: false, connected: true, version: "0.34.8", launch: true, hue: 2,
        running: [{ instance: "inst-2", label: "payments · Payments latency spike", busy: true }],
        folders: [
          { cwd: "/srv/payments", threads: 11, modified: now - 20000, live: true },
          { cwd: "/srv/worker", threads: 7, modified: now - 4 * 3600000, live: false },
        ],
      },
      { id: phnId, name: "iPhone", self: false, connected: true, version: "0.34.8", launch: true, hue: 3, running: [], folders: [{ cwd: "/workspace", threads: 4, modified: now - 4 * 60000, live: false }] },
    );

    tabs.push(
      {
        id: "demo-tab-1", title: "Rate limiter refactor", peer: macId, where: "MacBook Pro", remote: true, cwd,
        busy: false, acting: false, online: true, asleep: false, loaded: true, earlier: true, streaming: false, status: "",
        model: "anthropic/claude-opus-5-6", thinking: "high", levels: ["off", "low", "medium", "high"],
        context: 0.42, tokens: 54200, cost: 1.84,
        usage: { plan: "Max", at: now - 120000, windows: [{ name: "5h", left: 84, resets: now + 3 * 3600000 }, { name: "7d", left: 91, resets: now + 4 * 86400000 }] },
        ask: null, slots: [], unread: 0, commands: [], models: showcaseModels,
      },
      {
        id: "demo-tab-2", title: "Payments latency spike", peer: boxId, where: "prod-eu-1", remote: true, cwd: "/srv/payments",
        busy: true, acting: false, online: true, asleep: false, loaded: true, earlier: false, streaming: false, status: "running tests…",
        model: "google/gemini-4-neon", thinking: "high", levels: ["low", "medium", "high"],
        context: 0.61, tokens: 78400, cost: 2.40, usage: null, ask: null, slots: [], unread: 2, commands: [], models: showcaseModels,
        processes: [
          { id: "p1", kind: "subagent", verb: "reviewer", target: "read transport.go" },
          { id: "p2", kind: "tool", verb: "bash", target: "go test -race ./internal/payments" },
        ],
      },
      {
        id: "demo-tab-3", title: "Alpine log parser", peer: phnId, where: "iPhone", remote: true, cwd: "/workspace",
        busy: false, acting: false, online: true, asleep: false, loaded: true, earlier: false, streaming: false, status: "",
        model: "openai-codex/gpt-6.3-astra", thinking: "medium", levels: ["low", "medium", "high"],
        context: 0.18, tokens: 23400, cost: 0.32, usage: null, ask: null, slots: [], unread: 0, commands: [], models: showcaseModels,
      },
      {
        id: "demo-tab-4", title: "Postgres index migration", peer: macId, where: "MacBook Pro", remote: true, cwd,
        busy: false, acting: false, online: true, asleep: true, loaded: true, earlier: false, streaming: false, status: "",
        model: "anthropic/claude-sonnet-5-6", thinking: "medium", levels: ["off", "low", "medium", "high"],
        context: 0.31, tokens: 39800, cost: 0.96, usage: null, ask: null, slots: [], unread: 0, commands: [], models: showcaseModels,
      },
      {
        id: "demo-tab-5", title: "OAuth PKCE rotation", peer: macId, where: "MacBook Pro", remote: true, cwd: "/Users/alex/code/web-studio",
        busy: false, acting: false, online: true, asleep: true, loaded: true, earlier: false, streaming: false, status: "",
        model: "anthropic/claude-sonnet-5-6", thinking: "low", levels: ["off", "low", "medium", "high"],
        context: 0.24, tokens: 31200, cost: 0.68, usage: null, ask: null, slots: [], unread: 0, commands: [], models: showcaseModels,
      },
      {
        id: "demo-tab-6", title: "Webhook replay worker", peer: boxId, where: "prod-eu-1", remote: true, cwd: "/srv/worker",
        busy: false, acting: false, online: true, asleep: true, loaded: true, earlier: false, streaming: false, status: "",
        model: "google/gemini-4-argon", thinking: "medium", levels: ["low", "medium", "high"],
        context: 0.53, tokens: 68100, cost: 1.15, usage: null, ask: null, slots: [], unread: 0, commands: [], models: showcaseModels,
      },
    );

    entries.push(
      { key: "t:demo-tab-2", title: "Payments latency spike", machine: boxId, cwd: "/srv/payments", modified: now - 15000, live: true, asks: false, tab: "demo-tab-2", deletable: false },
      { key: "t:demo-tab-1", title: "Rate limiter refactor", machine: macId, cwd, modified: now - 90000, live: false, asks: false, tab: "demo-tab-1", deletable: false },
      { key: "t:demo-tab-3", title: "Alpine log parser", machine: phnId, cwd: "/workspace", modified: now - 8 * 60000, live: false, asks: false, tab: "demo-tab-3", deletable: false },
      { key: "t:demo-tab-4", title: "Postgres index migration", machine: macId, cwd, modified: now - 42 * 60000, live: false, asks: false, tab: "demo-tab-4", deletable: false },
      { key: "t:demo-tab-5", title: "OAuth PKCE rotation", machine: macId, cwd: "/Users/alex/code/web-studio", modified: now - 2 * 3600000, live: false, asks: false, tab: "demo-tab-5", deletable: false },
      { key: "t:demo-tab-6", title: "Webhook replay worker", machine: boxId, cwd: "/srv/worker", modified: now - 4 * 3600000, live: false, asks: false, tab: "demo-tab-6", deletable: false },
      { key: "s:show-7", title: "Design token hairline alignment", machine: macId, cwd: "/Users/alex/code/web-studio", modified: now - 6 * 3600000, live: false, asks: false, tab: "", deletable: true },
      { key: "s:show-8", title: "Nightly backup retention audit", machine: boxId, cwd: "/srv/payments", modified: now - 9 * 3600000, live: false, asks: false, tab: "", deletable: true },
      { key: "s:show-9", title: "Deadline propagation in API gateway", machine: macId, cwd, modified: now - 18 * 3600000, live: false, asks: false, tab: "", deletable: true },
      { key: "s:show-10", title: "Quick jq script for CSV reconciliation", machine: phnId, cwd: "/workspace", modified: now - 26 * 3600000, live: false, asks: false, tab: "", deletable: true },
      { key: "s:show-11", title: "Terraform state lock recovery", machine: macId, cwd: "/Users/alex/code/infra-k8s", modified: now - 34 * 3600000, live: false, asks: false, tab: "", deletable: true },
      { key: "s:show-12", title: "Stripe idempotency key deduplication", machine: boxId, cwd: "/srv/payments", modified: now - 52 * 3600000, live: false, asks: false, tab: "", deletable: true },
    );

    rowMap.set("demo-tab-1", [
      { k: "t1-1", kind: "you", text: "Profile @internal/ratelimit/bucket.go under 64 concurrent tenants, p99 jumped above 4 ms during morning traffic spikes." },
      { k: "t1-2", kind: "run", say: [{ t: "Read " }, { t: "bucket.go", c: true }, { t: ", ran the benchmark" }], actions: [
        { k: "a0", verb: "read", did: "read", target: "internal/ratelimit/bucket.go", result: "148 ln" },
        { k: "a1", verb: "bash", did: "ran", target: "go test -bench=BenchmarkAllow -cpuprofile=/tmp/cpu.out ./internal/ratelimit", result: "4.82 ms p99" },
      ] },
      { k: "t1-3", kind: "md", block: { type: "p", spans: [{ t: "78% of CPU time sits inside " }, { t: "sync.Mutex.Lock", c: true }, { t: " in " }, { t: "Limiter.Allow()", c: true }, { t: ". Every tenant shares one global map lock, creating a lock convoy once concurrency exceeds 16 goroutines." }] } },
      { k: "t1-4", kind: "you", text: "Replace the global mutex with 64-way sharded buckets and atomic CAS refill. Keep 0 allocs/op on the hot path and verify under -race." },
      { k: "t1-5", kind: "peer", exchange: {
        dir: "out", scope: "subagent", who: "parallel · 2 agents", live: false,
        children: [
          { agent: "scout", prompt: "Audit every Allow() caller across gateway & middleware", step: "12 callers verified", state: "done" },
          { agent: "reviewer", prompt: "Verify atomic CAS wrap-around & monotonic clock safety", step: "approved · 0 issues", state: "done" },
        ],
      } },
      { k: "t1-6", kind: "run", say: [{ t: "Edited 2 files, ran the benchmark" }], actions: [
        { k: "a2", verb: "edit", did: "edited", target: "internal/ratelimit/bucket.go", result: "+64 -27" },
        { k: "a3", verb: "edit", did: "edited", target: "internal/ratelimit/bucket_test.go", result: "+92 -11" },
        { k: "a4", verb: "bash", did: "ran", target: "go test -race -bench=BenchmarkShardAllow -benchmem ./internal/ratelimit", result: "PASS 0.42s" },
      ] },
      { k: "t1-7", kind: "md", block: { type: "h", level: 2, spans: [{ t: "Sharded lock-free bucket results" }] } },
      { k: "t1-8", kind: "md", block: { type: "p", spans: [{ t: "Replaced the global mutex with " }, { t: "64", c: true }, { t: " FNV-hashed shards and an atomic CAS token-refill loop in " }, { t: "internal/ratelimit/bucket.go", c: true }, { t: ". Added a randomized burst-refill property test covering monotonic clock skew and 64-goroutine contention." }] } },
      { k: "t1-9", kind: "md", block: { type: "table", rows: [
        [[{ t: "Metric", b: true }], [{ t: "Before", b: true }], [{ t: "After", b: true }]],
        [[{ t: "p50 latency" }], [{ t: "410 ns" }], [{ t: "38 ns" }]],
        [[{ t: "p99 (64 goroutines)" }], [{ t: "4.82 ms" }], [{ t: "0.19 ms" }]],
        [[{ t: "Throughput" }], [{ t: "2.1M ops/s" }], [{ t: "26.4M ops/s" }]],
        [[{ t: "Allocations / op" }], [{ t: "2 allocs" }], [{ t: "0 allocs" }]],
      ] } },
      { k: "t1-10", kind: "md", block: { type: "code", lang: "go", text: "func (b *Bucket) tryConsume(now, n int64) bool {\n    for {\n        cur := b.state.Load()\n        next, ok := refill(cur, now, n, b.cap)\n        if !ok { return false }\n        if b.state.CompareAndSwap(cur, next) {\n            return true\n        }\n    }\n}" } },
      { k: "t1-11", kind: "you", text: "How does memory scale at 50k idle tenants? Do we need a background sweeper goroutine?" },
      { k: "t1-12", kind: "md", block: { type: "p", spans: [{ t: "No background sweeper needed. Each bucket packs tokens + last-refill timestamp into a single " }, { t: "uint64", c: true }, { t: " atomic word (~5.2 MiB for 50k active tenants), with lazy eviction on new-tenant insert and " }, { t: "42/42", b: true }, { t: " tests passing under " }, { t: "-race", c: true }, { t: "." }] } },
    ]);

    rowMap.set("demo-tab-2", [
      { k: "t2-1", kind: "you", text: "Trace why EU webhook deliveries spiked from 45 ms to 680 ms at 09:10 UTC and inspect both pgxpool waits and outbound TLS handshakes." },
      { k: "t2-2", kind: "peer", exchange: {
        dir: "out", scope: "subagent", who: "parallel · 2 agents", live: true,
        children: [
          { agent: "scout", prompt: "Inspect pgxpool acquire durations in logs", step: "pool_wait p99 = 3.1 ms (clean)", state: "done" },
          { agent: "reviewer", prompt: "Audit outbound HTTP transport pooling", step: "reading internal/payments/transport.go", state: "running" },
        ],
      } },
      { k: "t2-3", kind: "run", live: true, say: [{ t: "Searched for " }, { t: "MaxIdleConnsPerHost", c: true }], now: "go test -race ./internal/payments", actions: [
        { k: "a10", verb: "grep", did: "searched", target: "MaxIdleConnsPerHost internal/payments", result: "0 matches" },
        { k: "a11", verb: "bash", did: "ran", target: "go test -race ./internal/payments", live: true },
      ] },
      { k: "t2-4", kind: "md", block: { type: "p", spans: [{ t: "Root cause isolated: " }, { t: "http.DefaultTransport", c: true }, { t: " leaves " }, { t: "MaxIdleConnsPerHost = 2", c: true }, { t: ", forcing fresh TLS 1.3 handshakes during 40-way webhook bursts." }] } },
      { k: "t2-5", kind: "md", block: { type: "code", lang: "go", text: "tr := http.DefaultTransport.(*http.Transport).Clone()\ntr.MaxIdleConns = 128\ntr.MaxIdleConnsPerHost = 64\ntr.IdleConnTimeout = 90 * time.Second\ntr.ForceAttemptHTTP2 = true" } },
      { k: "t2-6", kind: "you", text: "Does HTTP/2 multiplexing stay safe if a single PSP stalls one stream?" },
      { k: "t2-7", kind: "md", block: { type: "p", spans: [{ t: "Yes, added a " }, { t: "10 s", c: true }, { t: " per-delivery request context timeout plus " }, { t: "ReadIdleTimeout: 30s", c: true }, { t: " health pings so dead sockets recycle automatically. Staging replay dropped p99 from " }, { t: "680 ms → 34 ms", b: true }, { t: "." }] } },
    ]);

    rowMap.set("demo-tab-3", [
      { k: "t3-1", kind: "you", text: "Parse /workspace/access-sample.jsonl locally on iPhone with jq and show the top 4 slowest routes." },
      { k: "t3-2", kind: "md", block: { type: "p", spans: [{ t: "Analyzed 12,480 log lines locally inside embedded Alpine Linux: POST /v1/invoices/export (p95 412 ms), GET /v1/ledger/search (184 ms), POST /v1/webhooks/replay (96 ms)." }] } },
    ]);
    rowMap.set("demo-tab-4", [
      { k: "t4-1", kind: "you", text: "Add a zero-downtime partial index on invoices(org_id, settled_at DESC) WHERE status = 'paid'." },
      { k: "t4-2", kind: "md", block: { type: "p", spans: [{ t: "Created migration 0042_invoices_paid_idx.sql with CREATE INDEX CONCURRENTLY, query dropped from 184 ms to 2.4 ms on 4.2M rows." }] } },
    ]);
    rowMap.set("demo-tab-5", [
      { k: "t5-1", kind: "you", text: "Verify OAuth refresh token rotation cancels duplicate concurrent refreshes cleanly." },
      { k: "t5-2", kind: "md", block: { type: "p", spans: [{ t: "Coalesced in-flight refresh promises per account ID with a 5-second grace window; 18/18 Vitest suites pass." }] } },
    ]);
    rowMap.set("demo-tab-6", [
      { k: "t6-1", kind: "you", text: "Add bounded exponential backoff + dead-letter inspection CLI to the webhook replay worker." },
      { k: "t6-2", kind: "md", block: { type: "p", spans: [{ t: "Wired jittered backoff (2s → 15m cap, max 8 attempts) and worker dlq inspect --limit 20." }] } },
    ]);

    summaryText = "working · Payments latency spike";
  }

  if (runningMode) {
    machines.length = 0;
    tabs.length = 0;
    entries.length = 0;
    rowMap.clear();

    machines.push(
      {
        id: selfId,
        name: "this tab",
        self: true,
        connected: true,
        version: "0.28.0",
        launch: false,
        hue: 0,
        running: [],
        folders: [],
      },
      {
        id: labId,
        name: "ordalie-lab-3",
        self: false,
        connected: true,
        version: "0.28.0",
        launch: true,
        hue: 2,
        running: [
          { instance: "inst-lab-1", label: "orb · Refactor auth middleware", busy: true },
          { instance: "inst-lab-2", label: "orb · Docs cleanup", busy: false },
        ],
        folders: [
          { cwd: "/home/ordalie/orb", threads: 16, modified: now - 25000, live: true },
          { cwd: "/home/ordalie/ordalie-back", threads: 9, modified: now - 720000, live: false },
        ],
      },
      {
        id: macId,
        name: "macbook-pro",
        self: false,
        connected: true,
        version: "0.28.0",
        launch: true,
        hue: 1,
        running: [
          { instance: "inst-mac-1", label: "ordalie-back · Schema notes", busy: false },
          { instance: "inst-mac-remote", label: "Deploy worker", busy: true },
        ],
        folders: [
          { cwd: "/Users/baudouin/Documents/GitHub/orb", threads: 14, modified: now - 7200000, live: false },
        ],
      },
    );

    tabs.push(
      {
        id: "tab-running",
        title: "Refactor auth middleware",
        peer: labId,
        where: "ordalie-lab-3",
        remote: true,
        cwd: "/home/ordalie/orb",
        busy: true,
        acting: false,
        online: true,
        asleep: false,
        loaded: true,
        earlier: false,
        streaming: false,
        status: "",
        model: "anthropic/claude-sonnet-5-6",
        thinking: "high",
        levels: ["off", "low", "medium", "high", "max"],
        context: 0.42,
        tokens: 84000,
        cost: 0.56,
        usage: {
          plan: "Max 20x",
          at: now - 60000,
          windows: [{ name: "5h", left: 78, resets: now + 3 * 3600000 }],
        },
        ask: null,
        slots: [],
        unread: 0,
        commands: [],
        models: listed(["anthropic/claude-sonnet-5-6", "anthropic/claude-opus-5-5"]),
      },
      {
        id: "tab-bg",
        title: "Audit SQL migrations",
        peer: labId,
        where: "ordalie-lab-3",
        remote: true,
        cwd: "/home/ordalie/ordalie-back",
        busy: true,
        acting: false,
        online: true,
        asleep: false,
        loaded: true,
        earlier: false,
        streaming: false,
        status: "analyzing diff…",
        model: "openai-codex/gpt-5.3-codex",
        thinking: "medium",
        levels: ["off", "low", "medium", "high"],
        context: 0.31,
        tokens: 62000,
        cost: 0.19,
        usage: null,
        ask: null,
        slots: [],
        unread: 1,
        commands: [],
        models: listed(["openai-codex/gpt-5.3-codex", "anthropic/claude-sonnet-5-6"]),
      },
      {
        id: "tab-ask",
        title: "Release preflight",
        peer: macId,
        where: "macbook-pro",
        remote: true,
        cwd: "/Users/baudouin/Documents/GitHub/orb",
        busy: false,
        acting: false,
        online: true,
        asleep: false,
        loaded: true,
        earlier: false,
        streaming: false,
        status: "",
        model: "anthropic/claude-sonnet-5-6",
        thinking: "medium",
        levels: ["off", "low", "medium", "high"],
        context: 0.24,
        tokens: 48000,
        cost: 0.14,
        usage: null,
        ask: {
          id: "ask-preflight",
          owner: "questions",
          title: "Approve migration lock check?",
          message: "Run ALTER TABLE dry-run on staging?",
          choices: ["Approve dry-run", "Skip"],
          free: true,
        },
        slots: [],
        unread: 1,
        commands: [],
        models: listed(["anthropic/claude-sonnet-5-6"]),
      },
      {
        id: "tab-idle",
        title: "Schema notes",
        peer: macId,
        where: "macbook-pro",
        remote: true,
        cwd: "/Users/baudouin/Documents/GitHub/orb",
        busy: false,
        acting: false,
        online: true,
        asleep: false,
        loaded: true,
        earlier: false,
        streaming: false,
        status: "",
        model: "anthropic/claude-sonnet-5-6",
        thinking: "medium",
        levels: ["off", "low", "medium", "high"],
        context: 0.18,
        tokens: 36000,
        cost: 0.08,
        usage: null,
        ask: null,
        slots: [],
        unread: 0,
        commands: [],
        models: listed(["anthropic/claude-sonnet-5-6"]),
      },
    );

    entries.push(
      { key: "t:tab-running", title: "Refactor auth middleware", machine: labId, cwd: "/home/ordalie/orb", modified: now - 15000, live: true, asks: false, tab: "tab-running", deletable: false },
      { key: "t:tab-bg", title: "Audit SQL migrations", machine: labId, cwd: "/home/ordalie/ordalie-back", modified: now - 45000, live: true, asks: false, tab: "tab-bg", deletable: false },
      { key: "t:tab-ask", title: "Release preflight", machine: macId, cwd: "/Users/baudouin/Documents/GitHub/orb", modified: now - 25000, live: false, asks: true, tab: "tab-ask", deletable: false },
      { key: "t:tab-idle", title: "Schema notes", machine: macId, cwd: "/Users/baudouin/Documents/GitHub/orb", modified: now - 12 * 60000, live: false, asks: false, tab: "tab-idle", deletable: false },
      { key: "s:resting-1", title: "Tighten WebSocket reconnect backoff", machine: labId, cwd: "/home/ordalie/orb", modified: now - 12 * 60000, live: false, asks: false, tab: "", deletable: true },
      { key: "s:resting-2", title: "Migrate session store to WAL mode", machine: macId, cwd: "/Users/baudouin/Documents/GitHub/orb", modified: now - 2 * 3600000, live: false, asks: false, tab: "", deletable: true },
      { key: "s:resting-3", title: "Fix mobile viewport safe-area padding", machine: macId, cwd: "/Users/baudouin/Documents/GitHub/orb", modified: now - 5 * 3600000, live: false, asks: false, tab: "", deletable: true },
    );

    rowMap.set("tab-running", [
      {
        k: "run-1",
        kind: "you",
        text: "Refactor the JWT middleware to validate key rotation without blocking active requests, then run the full auth test suite.",
      },
      {
        k: "run-2",
        kind: "md",
        block: {
          type: "p",
          spans: [
            { t: "I've updated " },
            { t: "internal/auth/middleware.go", c: true },
            { t: " to swap JWKS snapshots atomically with " },
            { t: "atomic.Pointer", c: true },
            { t: " and removed the read-path mutex contention. Running the auth package tests now." },
          ],
        },
      },
      {
        k: "run-3",
        kind: "run",
        live: true,
        say: [{ t: "Read " }, { t: "middleware.go", c: true }, { t: ", edited " }, { t: "middleware.go", c: true }],
        now: "go test -race ./internal/auth/...",
        failed: 0,
        actions: [
          { k: "run-3-a1", verb: "read", did: "read", target: "internal/auth/middleware.go", result: "184 ln", live: false, failed: false },
          { k: "run-3-a2", verb: "edit", did: "edited", target: "internal/auth/middleware.go", result: "+28 -19", live: false, failed: false },
          { k: "run-3-a3", verb: "bash", did: "ran", target: "go test -race ./internal/auth/...", result: "", live: true, failed: false },
        ],
      },
      {
        k: "run-4",
        kind: "peer",
        live: true,
        exchange: {
          scope: "subagent",
          dir: "out",
          who: "scout",
          status: "scanning locks",
          text: "inspect middleware read-path locks",
          steps: "read internal/auth/middleware.go\ngrep sync.RWMutex ./internal/auth",
          live: true,
          failed: false,
        },
      },
    ]);

    rowMap.set("tab-ask", [
      { k: "ask-1", kind: "you", text: "Run release preflight checks before tagging v0.28.1." },
    ]);

    rowMap.set("tab-bg", [
      { k: "bg-1", kind: "you", text: "Check migration 042 for any table locks on orders." },
      {
        k: "bg-2",
        kind: "run",
        live: true,
        now: "migrations/042_orders.sql",
        failed: 0,
        actions: [{ k: "bg-2-a1", verb: "read", did: "read", target: "migrations/042_orders.sql", result: "", live: true, failed: false }],
      },
    ]);

    rowMap.set("tab-idle", [
      { k: "idle-1", kind: "you", text: "Summarize the current index layout." },
      { k: "idle-2", kind: "md", block: { type: "p", spans: [{ t: "All primary indexes are covering and aligned with the query planner." }] } },
    ]);

    summaryText = "2 working · Refactor auth middleware, Audit SQL migrations";
  }


  // The design prototype's six conversations (docs/DESIGN.md), with every field the view serves
  // for the instruments: state, detail, since, traces, step timings and plan windows.
  let instrument = null;
  if (instrumentMode) {
    machines.length = 0;
    tabs.length = 0;
    entries.length = 0;
    rowMap.clear();
    const acme = "/Users/alex/code/acme-api";
    const nowAt = Math.floor(now / 10000) * 10000;
    // Deterministic output in characters per second, so renders are stable. "flat" stops the
    // output from `from` of the way along.
    const series = (n, seed, mode = "", from = 0.58) => {
      let st = seed * 9301 + 49297, v = 0.45;
      const rnd = () => (st = (st * 9301 + 49297) % 233280) / 233280;
      const out = [];
      for (let i = 0; i < n; i++) {
        v = Math.max(0.08, Math.min(0.95, v + (rnd() - 0.5) * 0.35));
        let y = Math.ceil(v * 340);
        if (mode === "flat" && i > n * from) y = 0;
        out.push(y);
      }
      return out;
    };
    const nextThursday = (() => {
      const d = new Date(now);
      d.setDate(d.getDate() + ((4 - d.getDay() + 7) % 7 || 7));
      d.setHours(9, 0, 0, 0);
      return d.getTime();
    })();
    const plan = {
      plan: "Claude Max",
      at: now - 2 * 60000,
      windows: [
        { name: "5h", left: 42, resets: now + 3 * 3600000 + 42 * 60000, span: 18000000 },
        { name: "7d", left: 77, resets: nextThursday, span: 604800000 },
      ],
    };
    const models = listed(["anthropic/claude-opus-5-6", "anthropic/claude-sonnet-5-6", "google/gemini-4-neon", "openai-codex/gpt-6.3-astra"]);
    const base = {
      remote: true, acting: false, online: true, asleep: false, loaded: true, earlier: false, streaming: false, status: "",
      model: "anthropic/claude-opus-5-6", thinking: "high", levels: ["off", "low", "medium", "high", "max"],
      context_window: 200000, usage: plan, ask: null, slots: [], unread: 0, commands: [], models,
    };
    machines.push(
      { id: selfId, name: "this computer", self: true, connected: true, version: "0.35.1", launch: true, hue: 0, plans: { anthropic: plan }, running: [{ instance: "inst-self", label: "orb-main · CSM", busy: true }], folders: [{ cwd: "/home/alex/orb-main", threads: 12, modified: now - 50000, live: true }, { cwd: "/home/alex/ops", threads: 5, modified: now - 3600000, live: false }] },
      { id: macId, name: "MacBook Pro", self: false, connected: true, version: "0.35.1", launch: true, hue: 1, plans: { anthropic: plan }, running: [], folders: [{ cwd: acme, threads: 18, modified: now - 15000, live: true }, { cwd: "/Users/alex/code/orb-main", threads: 9, modified: now - 6 * 3600000, live: false }] },
      { id: boxId, name: "ordalie-prod-eu-west-1", self: false, connected: true, version: "0.35.1", launch: true, hue: 2, running: [], folders: [{ cwd: "/srv/payments", threads: 11, modified: now - 30000, live: true }],
        // Paid by a Google API key: no plan, what it spent this week.
        plans: {}, spend: { since: now - 7 * 86400000, at: now - 60000, providers: { google: 4.21 } } },
      { id: phnId, name: "Baudouin's iPhone 15 Pro", self: false, connected: true, version: "0.35.1", launch: true, hue: 3, running: [], folders: [{ cwd: "/workspace", threads: 4, modified: now - 2 * 3600000, live: false }] },
    );
    keyed.set(boxId, ["google", "google/gemini-4-neon"]);
    tabs.push(
      { ...base, id: "demo-pg", title: "Postgres index migration", peer: macId, where: "MacBook Pro", cwd: acme, busy: true, since: now - (3 * 60 + 51) * 1000,
        context: 0.31, tokens: 62000, cost: 0.96, model: "anthropic/claude-sonnet-5-6", thinking: "medium",
        trace: { at: nowAt, cps: series(40, 11, "flat") },
        ask: { id: "ask-pg", owner: "questions", title: "Run the migration on staging now?", message: "CREATE INDEX CONCURRENTLY invoices_paid_idx ON invoices (paid_at) WHERE status = 'paid'; about 4.2M rows, no table lock.", choices: ["Run it on staging", "Show me the plan first", "Not now"], free: true } },
      { ...base, id: "demo-pay", title: "Payments latency spike on EU webhook deliveries after the 09:10 deploy", peer: boxId, where: "ordalie-prod-eu-west-1", cwd: "/srv/payments", busy: true, since: now - (12 * 60 + 40) * 1000,
        // A Google API key: no plan windows of its own (docs/DESIGN.md, Plan or spend).
        context: 0.61, tokens: 122000, cost: 2.40, model: "google/gemini-4-neon", usage: null, trace: { at: nowAt, cps: series(60, 3) },
        // As the view serves them: the running tool in the present, a subagent and a background
        // job, each with when it started.
        processes: [
          { id: "act:subagents:rv1", kind: "subagent", verb: "reviewer", target: "Audit outbound HTTP transport pooling", detail: "reading internal/payments/transport.go", state: "running", started: now - 95000 },
          { id: "act:jobs:pp1", kind: "job", verb: "job", target: "pprof capture on prod for 5 min", detail: "2.1 MB written", state: "running", started: now - 3 * 60000 - 12000 },
          { id: "tool:pay-a2", kind: "tool", verb: "running", target: "go test -race ./internal/payments", state: "running", started: now - 38000 },
        ] },
      { ...base, id: "demo-csm", title: "CSM", peer: selfId, where: "this computer", remote: false, cwd: "/home/alex/orb-main", busy: true, since: now - (4 * 60 + 2) * 1000,
        context: 0.18, tokens: 36000, cost: 0.31, trace: { at: nowAt, cps: series(25, 7) },
        // Parallel tool calls alone: the live line's current step is the newest, the other sits beside it.
        processes: [
          { id: "tool:csm-a4", kind: "tool", verb: "reading", target: "platforms/desktop/icons.go", state: "running", started: now - 6000 },
          { id: "tool:csm-a3", kind: "tool", verb: "reading", target: "platforms/desktop/fonts.py", state: "running", started: now - 4000 },
        ] },
      // The run answered, but its turn stays open on background jobs: waiting, not working.
      { ...base, id: "demo-rel", title: "Cut the 0.36 release", peer: selfId, where: "this computer", remote: false, cwd: "/home/alex/orb-main", busy: true, waiting: true, since: now - (9 * 60 + 30) * 1000,
        context: 0.24, tokens: 48000, cost: 0.66, model: "anthropic/claude-sonnet-5-6", thinking: "medium",
        processes: [
          { id: "act:jobs:rel1", kind: "job", verb: "job", target: "make release-artifacts", detail: "linking orb-darwin-arm64", state: "running", started: now - (4 * 60 + 12) * 1000 },
          { id: "act:jobs:rel2", kind: "job", verb: "job", target: "upload the artifacts to the CDN", state: "queued" },
        ] },
      { ...base, id: "demo-rl", title: "Rate limiter refactor", unread: 2, peer: macId, where: "MacBook Pro", cwd: acme, busy: false,
        context: 0.42, tokens: 84000, cost: 1.84 },
      { ...base, id: "demo-pen", title: "Update Penpot on lab-3", unread: 1, peer: selfId, where: "this computer", remote: false, cwd: "/home/alex/ops", busy: false,
        context: 0.27, tokens: 54000, cost: 0.58 },
      { ...base, id: "demo-alp", title: "Alpine log parser", peer: phnId, where: "iPhone", cwd: "/workspace", busy: false,
        context: 0.18, tokens: 36000, cost: 0.32, model: "openai-codex/gpt-6.3-astra", thinking: "medium", usage: null },
      // A chat-gateway bot's conversation: the view serves no bot name or seal, so it reads like
      // any other, by its title, device and folder.
      { ...base, id: "demo-cos", title: "Chief of staff", peer: selfId, where: "this computer", remote: false, cwd: "/home/alex/personal", busy: false,
        context: 0.12, tokens: 24000, cost: 0.08, model: "anthropic/claude-sonnet-5-6", thinking: "medium",
        trace: { at: nowAt, cps: series(60, 9, "flat", 0.93) } },
    );
    const entry = (t, folder, state, modified, detail, extra = {}) => {
      const m = machines.find(x => x.id === t.peer);
      return {
        key: `t:${t.id}`, title: t.title, machine: t.peer, where: m.name, ...(m.hue ? { hue: m.hue } : {}), cwd: t.cwd, folder,
        modified, state, ...(state === "working" && t.since ? { since: t.since } : {}), ...(detail ? { detail } : {}),
        live: !!t.busy, asks: !!t.ask, tab: t.id, deletable: false, ...extra,
      };
    };
    const [pg, pay, csm, rel, rl, pen, alp, cos] = tabs;
    entries.push(
      entry(cos, "personal", "done", now - 8000, "Here are the rules you set for yourself."),
      entry(pg, "acme-api", "asking", now - 15000, "Run the migration on staging now?"),
      // A working row's step is worded like the live line's: the verb in lowercase, then its target.
      entry(pay, "payments", "working", now - 30000, "running go test -race ./internal/payments"),
      entry(csm, "orb-main", "working", now - 50000, "reading platforms/desktop/icons.go"),
      entry(rel, "orb-main", "working", now - 70000, "waiting on make release-artifacts"),
      entry(rl, "acme-api", "done", now - 12 * 60000, "p99 4.82 ms → 0.19 ms, 42 tests pass under -race"),
      // Another agent started this one: its row names the starter at rest.
      entry(pen, "ops", "done", now - 62 * 60000, "Penpot stopped, OpenPencil Cloud serving design.ordalie.tech", { key: `t:${selfId}|s-penpot`, from: { key: `t:${macId}|s-better-orb`, who: "mac · Better-orb" } }),
      // The conversation on the Mac that started it, unloaded until opened.
      { key: `t:${macId}|s-better-orb`, title: "Better-orb", machine: macId, where: "MacBook Pro", hue: 1, cwd: "/Users/alex/code/orb-main", folder: "orb-main", modified: now - 58 * 60000, state: "done", live: false, asks: false, tab: "", deletable: false },
      entry(alp, "workspace", "failed", now - 2 * 3600000, "jq exited 5 on a malformed line at 12,480"),
      { key: `t:${macId}|s-design`, title: "Design token alignment", machine: macId, where: "MacBook Pro", hue: 1, cwd: "/Users/alex/code/orb-main", folder: "orb-main", modified: now - 26 * 3600000, state: "idle", live: false, asks: false, tab: "", deletable: false },
      { key: `t:${boxId}|s-webhook`, title: "Webhook replay worker", machine: boxId, where: "ordalie-prod-eu-west-1", hue: 2, cwd: "/srv/worker", folder: "worker", modified: now - 50 * 3600000, state: "idle", live: false, asks: false, tab: "", deletable: true },
      { key: `t:${macId}|s-oauth`, title: "OAuth PKCE rotation", machine: macId, where: "MacBook Pro", hue: 1, cwd: "/Users/alex/code/web-studio", folder: "web-studio", modified: now - 74 * 3600000, state: "idle", live: false, asks: false, tab: "", deletable: true },
      // Older ones, for the date labels past last week: last 30 days, a month, last year.
      { key: `t:${boxId}|s-invoice`, title: "Invoice PDF renderer", machine: boxId, where: "ordalie-prod-eu-west-1", hue: 2, cwd: "/srv/invoices", folder: "invoices", modified: now - 12 * 86400000, state: "idle", live: false, asks: false, tab: "", deletable: true },
      { key: `t:${macId}|s-k8s`, title: "Node pool upgrade to 1.31", machine: macId, where: "MacBook Pro", hue: 1, cwd: "/Users/alex/code/infra", folder: "infra", modified: now - 45 * 86400000, state: "idle", live: false, asks: false, tab: "", deletable: false },
      { key: `t:${selfId}|s-mail`, title: "Onboarding email sequence", machine: selfId, where: "this computer", cwd: "/home/alex/ops", folder: "ops", modified: now - 400 * 86400000, state: "idle", live: false, asks: false, tab: "", deletable: false },
    );
    const p = (k, spans) => ({ k, kind: "md", block: { type: "p", spans } });
    // Run rows as the view words them (say, passed, failed, open, ms) and step results as it
    // sums them up ("148 ln", "+38 -12", "exit 5").
    rowMap.set("demo-rl", [
      { k: "rl-1", kind: "you", text: "Make the token bucket lock-free under 64 goroutines and keep p99 under 0.5 ms." },
      { k: "run:rl-a1", kind: "run", say: [{ t: "Read 3 files, edited " }, { t: "bucket.go", c: true }, { t: ", ran tests twice" }], passed: 42, ms: 11400, actions: [
        { k: "rl-a1", verb: "read", did: "read", target: "internal/ratelimit/bucket.go", result: "148 ln", ms: 200 },
        { k: "rl-a2", verb: "read", did: "read", target: "internal/ratelimit/bucket_test.go", result: "212 ln", ms: 150 },
        { k: "rl-a3", verb: "read", did: "read", target: "internal/ratelimit/clock.go", result: "41 ln", ms: 100 },
        { k: "rl-a4", verb: "edit", did: "edited", target: "internal/ratelimit/bucket.go", result: "+38 -12", ms: 1400 },
        { k: "rl-a5", verb: "bash", did: "ran", target: "go test ./internal/ratelimit", result: "ok  	acme/internal/ratelimit	0.412s", ms: 2100 },
        { k: "rl-a6", verb: "edit", did: "edited", target: "internal/ratelimit/bucket.go", result: "+4 -1", ms: 450 },
        { k: "rl-a7", verb: "bash", did: "ran", target: "go test -race -v ./internal/ratelimit", result: "86 ln", ms: 7000 },
      ] },
      p("rl-3", [{ t: "Packed the token count and the last refill into one atomic word, so " }, { t: "tryConsume", c: true }, { t: " is a single compare-and-swap loop with no mutex. Under 64 goroutines p99 went from 4.82 ms to 0.19 ms, with zero allocations per call." }]),
      { k: "rl-4", kind: "md", block: { type: "code", lang: "go", text: "func (b *Bucket) tryConsume(now, n int64) bool {\n    for cur := b.state.Load(); ; cur = b.state.Load() {\n        next, ok := refill(cur, now, n, b.cap)\n        if !ok || b.state.CompareAndSwap(cur, next) { return ok }\n    }\n}" } },
      { k: "run:rl-b1", kind: "run", say: [{ t: "Edited " }, { t: "bucket_bench_test.go", c: true }, { t: ", ran the benchmark" }], ms: 5700, actions: [
        { k: "rl-b1:t", verb: "thought", did: "thought", target: "Benchmarking against the mutex baseline", ms: 1200 },
        { k: "rl-b2", verb: "write", did: "edited", target: "internal/ratelimit/bucket_bench_test.go", result: "+64 ln", ms: 400 },
        { k: "rl-b3", verb: "bash", did: "ran", target: "go test -bench . -benchmem ./internal/ratelimit", result: "9 ln", ms: 4100 },
      ] },
      { k: "rl-5", kind: "md", block: { type: "table", rows: [
        [[], [{ t: "before" }], [{ t: "after" }]],
        [[{ t: "p99, 64 goroutines" }], [{ t: "4.82 ms" }], [{ t: "0.19 ms" }]],
        [[{ t: "throughput" }], [{ t: "2.1M ops/s" }], [{ t: "26.4M ops/s" }]],
        [[{ t: "allocations per op" }], [{ t: "2" }], [{ t: "0" }]],
      ] } },
      p("rl-6", [{ t: "Want me to wire the same bucket into the gateway middleware?" }]),
    ]);
    rowMap.set("demo-pg", [
      { k: "pg-1", kind: "you", text: "Add a zero-downtime partial index on invoices(paid_at) WHERE status = 'paid'." },
      { k: "run:pg-a1", kind: "run", say: [{ t: "Listed " }, { t: "migrations", c: true }, { t: ", edited " }, { t: "0042_invoices_paid_idx.sql", c: true }, { t: ", ran " }, { t: "psql \"$STAGING_URL\" -f explain.sql", c: true }], ms: 2520, actions: [
        { k: "pg-a1", verb: "ls", did: "listed", target: "migrations", result: "41 ln", ms: 120 },
        { k: "pg-a2", verb: "write", did: "edited", target: "migrations/0042_invoices_paid_idx.sql", result: "+6 ln", ms: 300 },
        { k: "pg-a3", verb: "bash", did: "ran", target: "psql \"$STAGING_URL\" -f explain.sql", result: "18 ln", ms: 2100 },
      ] },
      p("pg-3", [{ t: "The migration is ready. It needs a yes before it touches staging." }]),
    ]);
    rowMap.set("demo-pay", [
      { k: "pay-1", kind: "you", text: "Trace why EU webhook deliveries spiked from 45 ms to 680 ms at 09:10 UTC." },
      // Opened, as the iOS demo has it: the running test has outlasted the 0.3 s search by far,
      // so its segment climbs.
      { k: "run:pay-a1", kind: "run", live: true, open: true, say: [{ t: "Searched for " }, { t: "MaxIdleConnsPerHost", c: true }], ms: 300, now: "go test -race ./internal/payments", actions: [
        { k: "pay-a1", verb: "grep", did: "searched", target: "MaxIdleConnsPerHost internal/payments", result: "No matches found", ms: 300 },
        { k: "pay-a2", verb: "bash", did: "ran", target: "go test -race ./internal/payments", live: true, started: now - 38000 },
      ] },
    ]);
    rowMap.set("demo-csm", [
      { k: "csm-1", kind: "you", text: "Read the desktop sidebar and list what differs from DESIGN.md." },
      { k: "run:csm-a1", kind: "run", live: true, say: [{ t: "Read 2 files" }], ms: 230, now: "platforms/desktop/fonts.py", actions: [
        { k: "csm-a1", verb: "read", did: "read", target: "platforms/desktop/sidebar.go", result: "612 ln", ms: 140 },
        { k: "csm-a2", verb: "read", did: "read", target: "platforms/desktop/icons.go", result: "88 ln", ms: 90 },
        { k: "csm-a3", verb: "read", did: "read", target: "platforms/desktop/fonts.py", live: true, started: now - 4000 },
      ] },
    ]);
    rowMap.set("demo-rel", [
      { k: "rel-1", kind: "you", text: "Cut the 0.36 release: notes, then the artifacts and the upload." },
      { k: "run:rel-a1", kind: "run", say: [{ t: "Read " }, { t: "CHANGELOG.md", c: true }, { t: ", edited it, started 2 jobs" }], ms: 9400, actions: [
        { k: "rel-a1", verb: "read", did: "read", target: "CHANGELOG.md", result: "212 ln", ms: 300 },
        { k: "rel-a2", verb: "edit", did: "edited", target: "CHANGELOG.md", result: "+41 -3", ms: 2100 },
        { k: "rel-a3", verb: "bash", did: "ran", target: "make release-artifacts &", result: "job started", ms: 7000 },
      ] },
      p("rel-3", [{ t: "The notes for 0.36 are in " }, { t: "CHANGELOG.md", c: true }, { t: ". The artifacts build in the background and upload when they are done; I'll report the checksums then." }]),
    ]);
    rowMap.set("demo-pen", [
      // Started by another agent: its message arrives as an exchange, linking back to the starter.
      { k: "pen-1", kind: "peer", text: "Update Penpot on lab-3: stop Penpot and serve design.ordalie.tech from OpenPencil Cloud.", exchange: { dir: "in", scope: "peer", who: "MacBook Pro · Better-orb", peer: macId, session: "s-better-orb", text: "Update Penpot on lab-3: stop Penpot and serve design.ordalie.tech from OpenPencil Cloud." } },
      { k: "run:pen-a1", kind: "run", say: [{ t: "Ran 2 commands" }], ms: 4500, actions: [
        { k: "pen-a1", verb: "bash", did: "ran", target: "docker compose -f penpot.yml down", result: "6 ln", ms: 4200 },
        { k: "pen-a2", verb: "bash", did: "ran", target: "systemctl status openpencil", result: "12 ln", ms: 300 },
      ] },
      p("pen-3", [{ t: "Penpot stopped, OpenPencil Cloud serving design.ordalie.tech." }]),
    ]);
    // The starter's side: the exchange that started Update Penpot, opening it.
    rowMap.set("demo-better", [
      { k: "bo-1", kind: "you", text: "Move our design tools off Penpot. Have lab-3 switch to OpenPencil Cloud." },
      { k: "bo-2", kind: "peer", text: "Update Penpot on lab-3: stop Penpot and serve design.ordalie.tech from OpenPencil Cloud.", exchange: { dir: "out", scope: "peer", who: "this computer · Update Penpot on lab-3", peer: selfId, session: "s-penpot", text: "Update Penpot on lab-3: stop Penpot and serve design.ordalie.tech from OpenPencil Cloud.", status: "replied" } },
      p("bo-3", [{ t: "lab-3 confirmed it: Penpot is stopped and OpenPencil Cloud serves design.ordalie.tech." }]),
    ]);
    // A failed step opens its work line by itself.
    rowMap.set("demo-alp", [
      { k: "alp-1", kind: "you", text: "Parse /workspace/access-sample.jsonl with jq and show the top 4 slowest routes." },
      { k: "run:alp-a1", kind: "run", say: [{ t: "Ran " }, { t: "jq -s 'sort_by(.ms) | reverse | .[:4]' access-sample.jsonl", c: true }], failed: 1, open: true, ms: 1700, actions: [
        { k: "alp-a1", verb: "bash", did: "ran", target: "jq -s 'sort_by(.ms) | reverse | .[:4]' access-sample.jsonl", result: "exit 5", failed: true, ms: 1700 },
      ] },
      { k: "alp-3", kind: "note", alarm: true, text: "jq exited 5 on a malformed line at 12,480" },
    ]);
    rowMap.set("demo-cos", [
      { k: "cos-1", kind: "you", text: "Remind me of my coding rules before I start the Folio sprint." },
      { k: "run:cos-a1", kind: "run", say: [{ t: "Read 2 files" }], ms: 800, actions: [
        { k: "cos-a1", verb: "read", did: "read", target: "notes/coding-rules.md", result: "38 ln", ms: 300 },
        { k: "cos-a2", verb: "read", did: "read", target: "notes/folio-sprint.md", result: "22 ln", ms: 500 },
      ] },
      p("cos-3", [{ t: "Here are the rules you set for yourself." }]),
      { k: "cos-4", kind: "md", block: { type: "h", level: 3, spans: [{ t: "Coding methodology" }] } },
      { k: "cos-5", kind: "md", block: { type: "li", mark: "·", spans: [{ t: "Minimal code:", b: true }, { t: " nothing grows without a reason, no complexity for later." }] } },
      { k: "cos-6", kind: "md", block: { type: "li", mark: "·", spans: [{ t: "Fix at the source:", b: true }, { t: " no workaround unless it's an emergency." }] } },
      { k: "cos-7", kind: "md", block: { type: "li", mark: "·", spans: [{ t: "One paradigm:", b: true }, { t: " reuse the low-level pieces instead of keeping two in parallel." }] } },
      { k: "cos-8", kind: "md", block: { type: "li", mark: "·", spans: [{ t: "Strict merges:", b: true }, { t: " no force-push, nothing merges until " }, { t: "make check", c: true }, { t: " and every review comment are green." }] } },
    ]);
    // A long history past Home's 30 days, held back by the view until asked (`older`).
    const topics = ["Rotate the staging TLS certificates", "Profile the invoice exporter", "Draft the Q3 incident review", "Migrate cron jobs to systemd timers", "Fix flaky e2e login test", "Tune Postgres autovacuum", "Upgrade the Go toolchain", "Audit S3 bucket policies", "Bisect the memory regression", "Write the onboarding checklist", "Split the payments service", "Port the CLI to cobra", "Clean up feature flags", "Benchmark the JSON encoder", "Review the API rate limits", "Debug the websocket reconnect"];
    const folders = ["acme-api", "ordalie-back", "orb-main", "infra", "payments", "web-studio"];
    const homes = [[macId, "MacBook Pro", 1], [boxId, "ordalie-prod-eu-west-1", 2], [selfId, "this computer", 0]];
    for (let i = 0; i < 420; i++) {
      const [machine, where, hue] = homes[i % 3];
      const folder = folders[i % folders.length];
      entries.push({ key: `t:${machine}|s-old-${i}`, title: `${topics[i % topics.length]}${i >= topics.length ? ` (${Math.floor(i / topics.length) + 1})` : ""}`, machine, where, ...(hue ? { hue } : {}), cwd: `/srv/${folder}`, folder, modified: now - (31 + i * 1.7) * 86400000, state: "idle", live: false, asks: false, tab: "", deletable: true });
    }
    // `?homeLoad=2000`: that many conversations within the month, to measure a long list.
    const heavy = parseInt(search?.get("homeLoad") || "0", 10) || 0;
    for (let i = 0; i < heavy; i++) {
      const [machine, where, hue] = homes[i % 3];
      entries.push({ key: `t:${machine}|s-load-${i}`, title: `${topics[i % topics.length]} #${i + 1}`, machine, where, ...(hue ? { hue } : {}), cwd: `/srv/${folders[i % folders.length]}`, folder: folders[i % folders.length], modified: now - 2 * 86400000 - i * 1100000, state: "idle", live: false, asks: false, tab: "", deletable: true });
    }
    summaryText = "1 needs you · Postgres index migration";
    instrument = { series, tabs: { pg, pay, csm, rl, cos } };
    // As the view keys them: the markdown blocks of one answer share its key, `<key>.<n>`.
    for (const id of ["demo-pg", "demo-pay", "demo-csm", "demo-rel", "demo-rl", "demo-pen", "demo-better", "demo-alp", "demo-cos"]) {
      const list = rowMap.get(id);
      if (!list) continue;
      let head = "";
      let n = 0;
      rowMap.set(id, list.map(r => {
        if (r.kind !== "md") {
          head = "";
          return r;
        }
        if (!head) {
          head = r.k;
          n = 0;
        }
        return { ...r, k: `${head}.${n++}` };
      }));
    }

    // A long finished run, unloaded until opened: its timeline draws the last 10 of 36 steps after
    // a dashed run-in, and it has earlier messages to load.
    const longVerbs = [["read", "read", "src/auth/refresh.ts", "120 lines", 140], ["edit", "edited", "src/auth/refresh.ts", "+6 -2", 900], ["bash", "ran", "vitest run src/auth", "18 passed", 3100]];
    const longActions = Array.from({ length: 36 }, (_, i) => {
      const [verb, did, target, result, ms] = longVerbs[i % 3];
      return { k: `oa-a${i}`, verb, did, target, result, ms: ms + ((i * 37) % 400) };
    });
    parked.push([`t:${macId}|s-better-orb`, {
      ...base, id: "demo-better", title: "Better-orb", peer: macId, where: "MacBook Pro", cwd: "/Users/alex/code/orb-main",
      busy: false, context: 0.22, tokens: 44000, cost: 0.41,
    }]);
    parked.push([`t:${macId}|s-oauth`, {
      ...base, id: "demo-oauth", title: "OAuth PKCE rotation", peer: macId, where: "MacBook Pro", cwd: "/Users/alex/code/web-studio",
      busy: false, earlier: true, context: 0.38, tokens: 76000, cost: 1.12, model: "anthropic/claude-opus-5-6", thinking: "high",
    }]);
    rowMap.set("demo-oauth", [
      { k: "oa-1", kind: "you", text: "Make sure OAuth refresh token rotation cancels duplicate concurrent refreshes cleanly." },
      { k: "oa-2", kind: "run", say: [{ t: "Read 12 files, edited " }, { t: "refresh.ts", c: true }, { t: " 12 times, ran tests 12 times" }], passed: 18, ms: longActions.reduce((n, a) => n + a.ms, 0), open: true, actions: longActions },
      { k: "oa-3", kind: "md", block: { type: "p", spans: [{ t: "Coalesced in-flight refreshes per account: a second refresh waits on the first instead of rotating again, so parallel tabs no longer invalidate each other's token. 18 of 18 tests pass." }] } },
    ]);
  }

  let streamTimer = null;
  let invitation = null; // { code, expires (seconds) }, as the view's state holds it
  let login = null; // the sign-in the view runs: { machine, provider, state, url, prompt, detail }
  let loginTimer = null;

  function emitState() {
    balance();
    emit(JSON.stringify({
      t: "state",
      self: selfId,
      up: true,
      tabs,
      ...(invitation ? { invitation } : {}),
      ...(login ? { login } : {}),
      summary: summaryText,
      latest: "0.27.0",
      commands: BUILTIN_COMMANDS,
    }));
  }

  function setLogin(next) {
    login = next && { ...login, ...next };
    emitState();
  }

  // Home in the view's order (mitosis/view machinesState): working rows, those with a run under
  // way (`since`), lead with the newest run first; the rest follow by latest activity.
  function viewOrder() {
    const placed = e => (e.since > 0 ? e.since : e.modified || 0);
    entries.sort((a, b) => Number(b.since > 0) - Number(a.since > 0) || placed(b) - placed(a));
  }

  // Home as the view windows it (mitosis/view homeWindow): the last 30 days, plus whatever works,
  // asks, is unread or open, then the `older` pages asked for; `older` counts the rest.
  let olderShown = 0;
  function homeWindow() {
    const since = Date.now() - 30 * 86400000;
    const shown = [];
    let more = olderShown, hidden = 0;
    for (const e of entries) {
      if (!e.modified || e.key.startsWith("i:") || e.modified >= since || e.since > 0 || e.asks || e.live || e.unread > 0 || e.tab) shown.push(e);
      else if (more > 0) {
        shown.push(e);
        more--;
      } else hidden++;
    }
    return { shown, hidden };
  }
  // Up to n conversations, over all of them, holding every word of text.
  function searchAll(text, n = 50) {
    const words = String(text || "").toLowerCase().split(/\s+/).filter(Boolean);
    if (!words.length) return [];
    const out = [];
    for (const e of entries) {
      const hay = `${e.title} ${e.folder || ""} ${e.where || ""} ${e.detail || ""}`.toLowerCase();
      if (words.every(w => hay.includes(w))) out.push(e);
      if (out.length === n) break;
    }
    return out;
  }

  function emitHome() {
    viewOrder();
    balance();
    const { shown, hidden } = homeWindow();
    emit(JSON.stringify({ t: "home", machines, entries: shown, ...(hidden ? { older: hidden } : {}) }));
  }

  // Traces move on at every 10 s boundary, as the view sends a new state while visible.
  if (instrumentMode && typeof setTimeout !== "undefined") {
    const tick = () => {
      const at = Math.floor(Date.now() / 10000) * 10000;
      let changed = false;
      for (const t of tabs) {
        if (!t.trace || t.trace.at >= at) continue;
        const add = Math.round((at - t.trace.at) / 10000);
        for (let i = 0; i < add; i++) {
          const prev = t.trace.cps[t.trace.cps.length - 1] || 120;
          t.trace.cps.push(t.busy && !t.ask ? Math.max(1, Math.round(prev * (0.75 + ((at / 10000 + i) % 7) / 12))) : 0);
        }
        t.trace = { at, cps: t.trace.cps.slice(-60) };
        changed = true;
      }
      if (changed) emitState();
      setTimeout(tick, 10000 - (Date.now() % 10000) + 20);
    };
    setTimeout(tick, 10000 - (Date.now() % 10000) + 20);
  }

  function emitRows(tabId, at = 0, list = rowMap.get(tabId) || []) {
    emit(JSON.stringify({ t: "rows", tab: tabId, at, rows: list }));
  }

  // The instrument demo's runs, as the view serves one: the step in the present with when it
  // started, a background job that outlives the answer (the turn then waits on it), the answer
  // streaming in, and what is sent meanwhile queued (`tabs[].queued`): a steer lands after the
  // current step, the rest when the run ends, each starting the next turn.
  const runs = new Map(); // tab id -> { timers, row }
  let runSeq = 0;
  function runEntry(t, fields) {
    const e = entries.find(x => x.tab === t.id);
    if (e) Object.assign(e, fields);
  }
  function landYou(t, text, via = "") {
    const list = rowMap.get(t.id) || [];
    rowMap.set(t.id, list);
    const at = list.length;
    const msg = { k: `sent-${t.id}-${++runSeq}`, entry_id: `e-sent-${runSeq}`, kind: "you", text, ...(via ? { via } : {}) };
    list.push(msg);
    emitRows(t.id, at, [msg]);
  }
  function stopRun(t) {
    const r = runs.get(t.id);
    if (r) r.timers.forEach(clearTimeout);
    runs.delete(t.id);
    Object.assign(t, { busy: false, waiting: false, streaming: false, since: 0, processes: [] });
  }
  function startRun(t, text) {
    const list = rowMap.get(t.id) || [];
    rowMap.set(t.id, list);
    const seq = ++runSeq;
    const at = Date.now();
    const r = { timers: [] };
    runs.set(t.id, r);
    const later = (ms, fn) => r.timers.push(setTimeout(() => { if (runs.get(t.id) === r) fn(); }, ms));
    const patch = row => {
      const i = list.indexOf(row);
      if (i >= 0) emitRows(t.id, i, list.slice(i));
    };
    const job = { id: `act:jobs:bench${seq}`, kind: "job", verb: "job", target: "go test -bench=. -benchtime=20s ./internal/gateway", detail: "", state: "running", started: 0 };
    const steers = () => {
      const keep = [];
      for (const q of t.queued || []) (q.steer ? landYou(t, q.text) : keep.push(q));
      const landed = keep.length < (t.queued || []).length;
      t.queued = keep;
      return landed;
    };
    Object.assign(t, { busy: true, waiting: false, streaming: false, since: at, processes: [], queued: t.queued || [] });
    runEntry(t, { state: "working", live: true, since: at, modified: at, detail: "thinking" });
    emitState();
    emitHome();
    const group = n => ({ k: `run:sim-${seq}-${n}`, kind: "run", live: true, say: [], ms: 0, now: "", actions: [] });
    let run = group(0);
    const step = (verb, did, doing, target, ms, result) => ({ verb, did, doing, target, ms, result });
    const plan = [
      step("read", "read", "reading", "internal/gateway/limiter.go", 1100, "212 ln"),
      step("bash", "ran", "running", "go test -race ./internal/gateway", 2500, "ok  0.84s"),
      step("edit", "edited", "editing", "internal/gateway/limiter.go", 1500, "+18 -6"),
    ];
    let clock = 900;
    later(clock, () => {
      list.push(run);
      emitRows(t.id, list.length - 1, [run]);
    });
    plan.forEach((a, n) => {
      later(clock, () => {
        // A steer lands between two steps: what follows it is a group of its own.
        if (n > 0 && steers()) {
          run.live = false;
          patch(run);
          list.push((run = group(n)));
        }
        const started = Date.now();
        const act = { k: `sim-${seq}-a${n}`, verb: a.verb, did: a.did, target: a.target, live: true, started };
        run.actions = [...run.actions.map(x => ({ ...x, live: false })), act];
        run.now = a.target;
        t.processes = [
          ...(job.started ? [job] : []),
          { id: `tool:${act.k}`, kind: "tool", verb: a.doing, target: a.target, state: "running", started },
        ];
        if (n === 1 && !job.started) {
          job.started = started;
          t.processes.unshift(job);
        }
        runEntry(t, { detail: `${a.doing} ${a.target}` });
        patch(run);
        emitState();
        emitHome();
      });
      clock += a.ms;
      later(clock, () => {
        const last = run.actions[run.actions.length - 1];
        Object.assign(last, { live: false, ms: a.ms, result: a.result });
        run.ms += a.ms;
        run.say = run.actions.flatMap((x, i) => [{ t: i ? `, ${x.did} ` : `${x.did[0].toUpperCase()}${x.did.slice(1)} ` }, { t: x.target.split("/").pop(), c: true }]);
        patch(run);
      });
    });
    // The answer streams in while the job keeps running, then the turn waits on the job.
    const answer = [
      { type: "p", spans: [{ t: "The limiter now refills lazily on read, so a tenant that goes quiet costs nothing, and " }, { t: "Allow", c: true }, { t: " is one compare-and-swap with no mutex on the hot path." }] },
      { type: "li", mark: "·", spans: [{ t: "p99 under 64 tenants: ", b: true }, { t: "4.82 ms before, 0.19 ms after." }] },
      { type: "li", mark: "·", spans: [{ t: "Race detector: ", b: true }, { t: "clean across 42 tests." }] },
      { type: "code", lang: "go", text: "func (l *Limiter) Allow(tenant string) bool {\n    b := l.bucket(tenant)\n    for cur := b.Load(); ; cur = b.Load() {\n        next, ok := refill(cur, l.now(), l.rate)\n        if !ok || b.CompareAndSwap(cur, next) {\n            return ok\n        }\n    }\n}" },
      { type: "p", spans: [{ t: "The 20 s benchmark keeps running in the background; I'll add its numbers to the PR when it ends." }] },
    ];
    later(clock + 200, () => {
      run.live = false;
      run.passed = 42;
      t.processes = [job];
      t.streaming = true;
      runEntry(t, { detail: "writing" });
      patch(run);
      emitState();
      emitHome();
    });
    answer.forEach((block, n) => {
      later(clock + 500 + n * 450, () => {
        const row = { k: `ans-${seq}.${n}`, kind: "md", block };
        list.push(row);
        emitRows(t.id, list.length - 1, [row]);
      });
    });
    const answered = clock + 500 + answer.length * 450;
    later(answered, () => {
      t.streaming = false;
      t.waiting = true;
      job.detail = "BenchmarkAllow-12 running";
      t.processes = [job];
      runEntry(t, { detail: `waiting on ${job.target}` });
      emitState();
      emitHome();
    });
    later(answered + 4000, () => {
      t.processes = [{ ...job, state: "completed", detail: "BenchmarkAllow-12  41.2 ns/op" }];
      emitState();
    });
    later(answered + 4300, () => {
      stopRun(t);
      runEntry(t, { state: "done", live: false, since: 0, modified: Date.now(), detail: "The limiter now refills lazily on read." });
      const next = (t.queued || []).shift();
      emitState();
      emitHome();
      if (next) {
        landYou(t, next.text);
        startRun(t, next.text);
      }
    });
  }

  // Expose benchmark hooks on window so bench.mjs can drive streaming bursts directly.
  const requests = {};
  window.__orbBench = {
    rowCount, requests,
    // The view stops answering `earlier`, to see the control come back after 10 s.
    stallEarlier(on = true) {
      stallEarlier = on;
    },
    // What a file holds now, and slow writes, to type while a save is in flight.
    fileText(machine, path) {
      return (machine === "mitosis" ? mockSharedFiles : mockPeerFiles).get(path)?.content ?? null;
    },
    slowWrites(ms) {
      writeDelay = ms;
    },
    // Another device saves a file: its modification time moves on.
    touchFile(machine, path, content) {
      const store = machine === "mitosis" ? mockSharedFiles : mockPeerFiles;
      const f = store.get(path);
      if (!f) return false;
      store.set(path, { ...f, content: content ?? f.content, mod_time: Math.max(Date.now(), f.mod_time + 1) });
      return true;
    },
    patchTab(tabId, fields) {
      const t = tabs.find(x => x.id === tabId);
      if (!t) return false;
      Object.assign(t, fields);
      emitState();
      return true;
    },
    // The instrument demo's live scenes: Rate limiter refactor goes back to work on the gateway,
    // Chief of staff writes an answer; their headers, work lines and dock run live.
    continueRun(tabId = "demo-rl") {
      const t = tabs.find(x => x.id === tabId);
      const list = rowMap.get(tabId);
      if (!t || !list) return false;
      const at = Date.now();
      const bot = tabId === "demo-cos";
      t.busy = true;
      t.since = at - (bot ? 4000 : 42000);
      if (!bot) t.processes = [{ id: "tool:rl-c6", kind: "tool", verb: "running", target: "go test -race ./internal/gateway", state: "running", started: at - 38000 }];
      t.trace = { at: Math.floor(at / 10000) * 10000, cps: (instrument?.series || (() => []))(bot ? 30 : 52, bot ? 9 : 5) };
      const next = bot
        ? [{ k: "cos-9", kind: "you", text: "What's on my plate today?" }]
        : [
          { k: "rl-7", kind: "you", text: "Yes, and benchmark it with 64 tenants." },
          { k: "run:rl-c1", kind: "run", live: true, say: [{ t: "Read 3 files, edited 2 files" }], ms: 2500, now: "go test -race ./internal/gateway", actions: [
            { k: "rl-c1", verb: "read", did: "read", target: "internal/gateway/middleware.go", result: "212 ln", ms: 150 },
            { k: "rl-c2", verb: "read", did: "read", target: "internal/gateway/tenant.go", result: "96 ln", ms: 120 },
            { k: "rl-c3", verb: "read", did: "read", target: "internal/gateway/bench_test.go", result: "64 ln", ms: 130 },
            { k: "rl-c4", verb: "edit", did: "edited", target: "internal/gateway/middleware.go", result: "+14 -3", ms: 1100 },
            { k: "rl-c5", verb: "edit", did: "edited", target: "internal/gateway/bench_test.go", result: "+31 -0", ms: 1000 },
            { k: "rl-c6", verb: "bash", did: "ran", target: "go test -race ./internal/gateway", live: true, started: at - 38000 },
          ] },
        ];
      if (!list.some(r => r.k === next[0].k)) list.push(...next);
      const e = entries.find(x => x.tab === tabId);
      if (e) Object.assign(e, { state: "working", since: t.since, live: true, modified: at, detail: bot ? "writing" : "go test -race ./internal/gateway" });
      emitHome();
      emitState();
      emitRows(tabId, 0, list);
      return true;
    },
    showImages(tabId) {
      const rows = rowMap.get(tabId);
      const row = { k: 'photos', kind: 'you', images: ['first', 'second', 'third'] };
      rows.push(row);
      emitRows(tabId, rows.length - 1, [row]);
    },
    startStreamBurst(tabId = "tab-heavy", chunks = 120, intervalMs = 16) {
      return new Promise(resolve => {
        const list = rowMap.get(tabId) || [];
        const baseIdx = list.length;
        let text = "";
        let n = 0;
        tabs[0].busy = true;
        tabs[0].streaming = true;
        emitState();
        const frameTimes = [];
        let last = performance.now();
        clearInterval(streamTimer);
        streamTimer = setInterval(() => {
          const t0 = performance.now();
          frameTimes.push(t0 - last);
          last = t0;
          text += ` token_${n} streaming chunk from benchmark harness;`;
          const row = {
            k: `stream-${baseIdx}`,
            kind: "md",
            block: { type: "p", spans: [{ t: text }] },
          };
          list[baseIdx] = row;
          emitRows(tabId, baseIdx, [row]);
          n++;
          if (n >= chunks) {
            clearInterval(streamTimer);
            tabs[0].busy = false;
            tabs[0].streaming = false;
            emitState();
            resolve({ chunks: n, frameTimes });
          }
        }, intervalMs);
      });
    },
    triggerInterrupt(multi = false, step = '') {
      tabs[0].ask = {
        id: step ? 'series' : `ask-${Date.now()}`,
        owner: multi ? "questions" : "permissions",
        title: multi ? "Which build targets should we verify?" : "Allow bash command?\ngit push origin main",
        message: step || (multi ? "Select one or more platforms" : "Working directory: ~/Documents/GitHub/orb"),
        choices: multi ? ["web (svelte)", "desktop (mygo)", "android (kotlin)", "ios (swift)"] : ["y allow once", "a allow session", "n deny"],
        free: true,
        multi,
      };
      emitState();
    },
    clearInterrupt() {
      tabs[0].ask = null;
      emitState();
    },
  };

  // As the view: it keeps loaded the conversations shown, every one working or asking on any
  // machine, one whose last run failed until it shows, and the eight seen last, in the order of
  // the history. The rest unload (their entry keeps no tab) and come back with `open`, under the
  // same tab id and with the same unread count.
  known = new Map([...tabs, ...parked.map(([, t]) => t)].map(t => [t.id, t]));
  entryTab = new Map([...entries.filter(e => e.tab).map(e => [e.key, e.tab]), ...parked.map(([key, t]) => [key, t.id])]);
  seenAt = new Map();
  entries.forEach((e, i) => {
    if (e.tab && e.state !== "failed") seenAt.set(e.tab, now - i);
  });

  function materialize(entry) {
    const machine = machines.find(x => x.id === entry.machine) || machines[0];
    const like = known.values().next().value || {};
    const id = `tab-${entry.key.replace(/[^\w-]+/g, "-")}`;
    known.set(id, {
      id, title: entry.title, peer: machine.id, where: machine.name, remote: !machine.self, cwd: entry.cwd || "",
      busy: !!entry.live, acting: false, online: true, asleep: false, loaded: true, earlier: false, streaming: false,
      status: "", model: like.model, thinking: like.thinking, levels: like.levels || [], context: 0, tokens: 0, cost: 0,
      usage: null, ask: null, slots: [], unread: entry.unread || 0, commands: like.commands || [], models: like.models || [],
    });
    entryTab.set(entry.key, id);
    if (!rowMap.has(id)) rowMap.set(id, []);
    return id;
  }

  function balance() {
    if (!known) return;
    for (const e of entries) if ((e.live || e.asks) && !entryTab.has(e.key)) materialize(e);
    const live = new Set(entries.filter(e => e.live || e.asks).map(e => entryTab.get(e.key)));
    const failed = new Set(entries.filter(e => e.state === "failed").map(e => entryTab.get(e.key)));
    const recent = new Set([...seenAt].sort((a, b) => b[1] - a[1]).slice(0, 8).map(([id]) => id));
    const keep = t => shownIds.has(t.id) || t.busy || t.ask || live.has(t.id) || recent.has(t.id) || (failed.has(t.id) && !seenAt.has(t.id));
    const order = new Map(entries.map((e, i) => [entryTab.get(e.key), i]));
    const at = t => order.get(t.id) ?? Infinity;
    const loaded = [...known.values()].filter(keep).sort((a, b) => at(a) - at(b));
    tabs.splice(0, tabs.length, ...loaded);
    const ids = new Set(loaded.map(t => t.id));
    for (const e of entries) {
      const t = known.get(entryTab.get(e.key));
      e.tab = t && ids.has(t.id) ? t.id : "";
      if (t) e.unread = shownIds.has(t.id) ? 0 : t.unread || 0;
    }
  }

  // open: t:<peer>|<session> (or the mock's t:<tab id>) or i:<session> of a running Orb.
  function resolve(key) {
    if (entryTab.has(key)) return entryTab.get(key);
    const bare = key.replace(/^t:/, "");
    if (known.has(bare)) return bare;
    let entry = entries.find(e => e.key === key);
    if (!entry && key.startsWith("i:")) {
      const session = key.slice(2);
      const machine = machines.find(x => (x.running || []).some(r => r.instance === session));
      const run = machine?.running.find(r => r.instance === session);
      if (!run) return "";
      const title = (run.label || "").split(" · ").pop() || "new thread";
      entry = entries.find(e => e.machine === machine.id && (e.key.endsWith(`|${session}`) || e.title === title));
      if (!entry) {
        entry = { key, title, machine: machine.id, where: machine.name, cwd: "", modified: Date.now(), state: run.busy ? "working" : "idle", live: !!run.busy, asks: false, unstored: true };
        entries.unshift(entry);
      }
      if (entryTab.has(entry.key)) return entryTab.get(entry.key);
    }
    return entry ? materialize(entry) : "";
  }
  const archivedEntries = [];
  const machineDefaults = new Map();
  const remotePlugins = [
    { name: "memory", on: true, about: "OptChat summary tree and curated user profile with one unified memory tool", choices: [] },
    { name: "tasks", on: true, about: "Live task list", choices: [] },
    { name: "permissions", on: true, about: "Tool approval policy", choices: [{ key: "mode", value: "auto", values: ["enforce", "auto", "log"] }] },
  ];
  const mockProviders = [
    { id: "anthropic", name: "Anthropic", ready: true, holds: "account", status: "oauth", models: 4, methods: [{ auth: "oauth", label: "Claude Pro / Max", about: "OAuth sign-in", account: true }, { auth: "api_key", label: "API key", about: "console.anthropic.com" }] },
    { id: "openai-codex", name: "OpenAI Codex", ready: true, holds: "account", status: "oauth", models: 3, methods: [{ auth: "oauth", label: "ChatGPT Plus / Pro", about: "OAuth sign-in", account: true }] },
    { id: "mistral", name: "Mistral", ready: false, models: 4, methods: [{ auth: "oauth", label: "Mistral account", about: "Le Chat / La Plateforme OAuth", account: true }, { auth: "api_key", label: "API key", about: "console.mistral.ai" }] },
    { id: "github-copilot", name: "GitHub Copilot", ready: false, models: 3, methods: [{ auth: "oauth", label: "GitHub Copilot", about: "Device code sign-in", account: true }] },
    { id: "google", name: "Google Gemini", ready: true, holds: "account", status: "oauth", source: "stored", models: 5, methods: [{ auth: "oauth", label: "Google account", about: "Gemini plan sign-in", account: true }, { auth: "api_key", label: "API key", about: "aistudio.google.com" }] },
  ];
  // 7 accounts on 5 providers, as Usage (活動限界) lists them, with real-length names: two
  // Anthropic accounts, the first in use; Codex, Google, and two that report no limits.
  const H = 3600000, D = 86400000;
  const mockAccounts = [
    { id: "acc-1", provider: "anthropic", provider_name: "Anthropic", name: "baudouin.arbaretier@ordalie.com", active: true, plan: "max", windows: [{ name: "5h", left: 42, resets: now + 3 * H + 42 * 60000, span: 5 * H }, { name: "7d", left: 77, resets: now + 4 * D, span: 7 * D }] },
    { id: "acc-3", provider: "anthropic", provider_name: "Anthropic", name: "netapy8@gmail.com", active: false, plan: "pro", windows: [{ name: "5h", left: 88, resets: now + 65 * 60000, span: 5 * H }, { name: "7d", left: 60, resets: now + 2 * D + 15 * H, span: 7 * D }] },
    { id: "acc-2", provider: "openai-codex", provider_name: "OpenAI Codex", name: "baudouin@ordalie.com", active: true, plan: "pro", windows: [{ name: "5h", left: 33, resets: now + 2 * H + 18 * 60000, span: 5 * H }, { name: "7d", left: 9, resets: now + 5 * D + 2 * H, span: 7 * D }] },
    { id: "acc-5", provider: "openai-codex", provider_name: "OpenAI Codex", name: "lea.marchand@ordalie.com", active: false, plan: "plus", windows: [], paused: "refused", due: now + 15 * 60000, refusal: "token has been revoked" },
    { id: "acc-4", provider: "google", provider_name: "Google", name: "Default", active: true, plan: "AI Pro", windows: [{ name: "24h", left: 78, resets: now + 14 * H, span: D }] },
    { id: "acc-6", provider: "mistral", provider_name: "Mistral", name: "b.arbaretier@ordalie.tech", active: true, plan: "Le Chat Pro", windows: [] },
    { id: "acc-7", provider: "github-copilot", provider_name: "GitHub Copilot", name: "netapy", active: true, plan: "business", windows: [] },
  ];
  function markProviderReady(providerId, auth = "oauth") {
    const p = mockProviders.find(x => x.id === providerId);
    if (!p) return;
    p.ready = true;
    p.holds = auth === "api_key" ? "api key" : "account";
    p.status = auth === "api_key" ? "api_key" : "oauth";
    p.source = "stored";
    if (!mockAccounts.some(a => a.provider === providerId)) {
      mockAccounts.push({
        id: `acc-${providerId}`,
        provider: providerId,
        provider_name: p.name,
        name: auth === "api_key" ? `${p.name} key` : `user@${providerId}.example`,
        active: true,
        auth,
        plan: auth === "api_key" ? "api" : "pro",
        windows: [],
      });
    }
  }
  const mcpServers = [
    {
      name: "notion",
      url: "https://mcp.notion.com/mcp",
      oauth: true,
      signed_in: true,
      synced: true,
      enabled: true,
    },
    {
      name: "linear",
      url: "https://mcp.linear.app/mcp",
      oauth: true,
      signed_in: false,
      synced: true,
      enabled: true,
    },
    {
      name: "filesystem",
      command: "npx",
      args: ["-y", "@modelcontextprotocol/server-filesystem"],
      oauth: false,
      signed_in: false,
      synced: false,
      enabled: true,
    },
  ];
  let termBuf = "\x1b[1;32morb@macbook\x1b[0m:\x1b[1;34m~/orb\x1b[0m$ ";
  let termLine = "";
  let termWaiters = [];
  function pushTerm(chunk) {
    termBuf += chunk;
    const ws = termWaiters.splice(0);
    for (const w of ws) w();
  }

  if (onboardMode) {
    tabs.length = 0;
    entries.length = 0;
    machines.length = 0;
    machines.push(
      { id: selfId, name: "this tab", self: true, connected: true, launch: false, hue: 0, running: [], folders: [] },
      { id: macId, name: "MacBook Pro", self: false, connected: true, launch: true, hue: 1, running: [], folders: [] },
    );
  }
  if (standaloneMode) {
    tabs.length = 0;
    entries.length = 0;
    machines.length = 0;
    machines.push(
      { id: selfId, name: "this tab", self: true, connected: true, launch: false, hue: 0, running: [{ instance: "inst-local", label: "this tab", busy: false }], folders: [] },
    );
  }
  return {
    async mitosisAdmin(method, paramsJSON) {
      const p = JSON.parse(paramsJSON || "{}");
      if (method === "self") return JSON.stringify({ peer_id: selfId });
      if (method === "sync") {
        return JSON.stringify({
          group_id: "grp-bench",
          in_sync: true,
          owners: [macId],
          members: [macId, boxId, selfId],
          names: { [macId]: "MacBook Pro", [boxId]: "hetzner-01", [selfId]: "Browser (Bench)" },
        });
      }
      if (method === "remote") {
        if (p.method === "host.terminal.open") {
          termBuf = "\x1b[1;32morb@macbook\x1b[0m:\x1b[1;34m~/orb\x1b[0m$ ";
          termLine = "";
          return JSON.stringify({ terminal_id: "term-1" });
        }
        if (p.method === "host.terminal.read") {
          const off = p.params?.offset || 0;
          if (off < termBuf.length) {
            const chunk = termBuf.slice(off);
            return JSON.stringify({ data: btoa(chunk), offset: termBuf.length, done: false });
          }
          await new Promise(resolve => {
            const timer = setTimeout(resolve, 600);
            termWaiters.push(() => { clearTimeout(timer); resolve(); });
          });
          if (off < termBuf.length) {
            const chunk = termBuf.slice(off);
            return JSON.stringify({ data: btoa(chunk), offset: termBuf.length, done: false });
          }
          return JSON.stringify({ data: "", offset: termBuf.length, done: false });
        }
        if (p.method === "host.terminal.write") {
          const raw = p.params?.data ? atob(p.params.data) : "";
          for (const ch of raw) {
            if (ch === "\r" || ch === "\n") {
              const cmd = termLine.trim();
              termLine = "";
              let reply = "\r\n";
              if (cmd) reply += `(demo shell) ${cmd}\r\n`;
              reply += "\x1b[1;32morb@macbook\x1b[0m:\x1b[1;34m~/orb\x1b[0m$ ";
              pushTerm(reply);
            } else if (ch === "\x7f" || ch === "\b") {
              if (termLine.length > 0) {
                termLine = termLine.slice(0, -1);
                pushTerm("\b \b");
              }
            } else if (ch === "\x03") {
              termLine = "";
              pushTerm("^C\r\n\x1b[1;32morb@macbook\x1b[0m:\x1b[1;34m~/orb\x1b[0m$ ");
            } else if (ch >= " ") {
              termLine += ch;
              pushTerm(ch);
            }
          }
          return JSON.stringify({});
        }
        if (p.method === "host.terminal.resize") return JSON.stringify({});
        if (p.method === "host.terminal.close") return JSON.stringify({});
      }
      return JSON.stringify({});
    },
    app(line) {
      const m = JSON.parse(line);
      requests[m.do] = (requests[m.do] || 0) + 1;
      const reply = (result, error) => {
        if (!m.id) return;
        emit(JSON.stringify({ t: "reply", id: m.id, ...(error ? { error } : { result }) }));
      };
      if (m.do === "hello") {
        emitHome();
        emitState();
        for (const t of tabs) {
          if (rowMap.has(t.id)) emitRows(t.id);
        }
        return;
      }
      // The tabs on screen: they stay loaded and their answers count as read.
      if (m.do === "show") {
        shownIds = new Set([...(m.tabs || []), ...(m.preview || [])]);
        for (const id of m.tabs || []) {
          seenAt.set(id, Date.now());
          const t = known.get(id);
          if (t) t.unread = 0;
        }
        emitState();
        emitHome();
        return;
      }
      if (m.do === "open") {
        const id = resolve(m.key || "");
        if (!id) {
          reply(undefined, "nothing to open there");
          return;
        }
        const wasLoaded = tabs.some(t => t.id === id);
        seenAt.set(id, Date.now());
        emitState();
        emitHome();
        if (!wasLoaded) emitRows(id);
        reply({ tab: id });
        return;
      }
      if (m.do === "steer" || m.do === "abort") {
        const live = tabs.find(x => x.id === m.tab);
        if (live && m.do === "steer" && live.busy) {
          live.queued = [...(live.queued || []), { text: m.text, steer: true }];
          emitState();
        } else if (live && m.do === "abort" && runs.has(live.id)) {
          stopRun(live);
          live.queued = [];
          runEntry(live, { state: "idle", live: false, since: 0, detail: "" });
          emitState();
          emitHome();
        }
        reply({});
        return;
      }
      // Conversations are never closed and their order is the view's.
      if (m.do === "close" || m.do === "move") {
        reply(undefined, "unknown intent");
        return;
      }
      if (m.do === "rename") {
        const target = tabs.find(t => t.id === m.tab);
        if (target && m.name) {
          target.title = m.name;
          const entry = entries.find(e => e.tab === target.id);
          if (entry) entry.title = m.name;
          emitState();
          emitHome();
        }
        return;
      }
      if (m.do === "older") {
        olderShown += 100;
        emitHome();
        return;
      }
      if (m.do === "search") {
        reply(searchAll(m.text).map(e => ({ ...e })));
        return;
      }
      if (m.do === "delete") {
        const at = entries.findIndex(e => e.key === m.key);
        if (at >= 0) {
          entries.splice(at, 1);
          emitHome();
        }
        return;
      }
      if (m.do === "archive") {
        const archived = m.archived !== false;
        const matchesEntry = e => {
          if (m.key && e.key === m.key) return true;
          if (m.machine && m.session_id) {
            return (
              e.machine === m.machine &&
              (e.key === m.session_id || e.key.endsWith(`|${m.session_id}`) || e.key.endsWith(`:${m.session_id}`))
            );
          }
          return false;
        };
        if (archived) {
          const idx = entries.findIndex(matchesEntry);
          if (idx >= 0) {
            const [entry] = entries.splice(idx, 1);
            archivedEntries.unshift({ ...entry, tab: "", live: false });
            emitHome();
          }
        } else {
          const idx = archivedEntries.findIndex(matchesEntry);
          if (idx >= 0) {
            const [entry] = archivedEntries.splice(idx, 1);
            entries.push(entry);
            emitHome();
          }
        }
        reply({ ok: true });
        return;
      }
      if (m.do === "threads.archived") {
        reply({ entries: [...archivedEntries] });
        return;
      }
      if (m.do === "image") {
        // A 1600 x 1000 picture with fine detail (a grid labelled at every crossing), so zooming
        // shows something.
        const [a, b] = { first: ["#B4532A", "#2B2A28"], second: ["#2F7A5B", "#1C2B26"], third: ["#3A5FA8", "#1E2433"] }[m.ref] || ["#777", "#222"];
        let grid = "", labels = "";
        for (let x = 100; x < 1600; x += 100) grid += `M${x} 0V1000`;
        for (let y = 100; y < 1000; y += 100) grid += `M0 ${y}H1600`;
        for (let x = 100; x < 1600; x += 100) for (let y = 100; y < 1000; y += 100) labels += `<text x="${x + 6}" y="${y - 6}">${x},${y}</text>`;
        const data = btoa(`<svg xmlns="http://www.w3.org/2000/svg" width="1600" height="1000" viewBox="0 0 1600 1000"><defs><linearGradient id="g" x2="1" y2="1"><stop offset="0" stop-color="${a}"/><stop offset="1" stop-color="${b}"/></linearGradient></defs><rect width="1600" height="1000" fill="url(#g)"/><path d="${grid}" stroke="#fff" stroke-opacity="0.22" stroke-width="1.5"/><g font-family="monospace" font-size="11" fill="#fff" fill-opacity="0.7">${labels}</g><text x="80" y="170" font-family="monospace" font-size="96" fill="#fff">${m.ref}</text></svg>`);
        setTimeout(() => reply({ mime_type: 'image/svg+xml', data }), m.px === 2048 ? 100 : 0);
        return;
      }
      if (m.do === "detail") {
        if (m.key === "run-3-a3") {
          reply({
            args: JSON.stringify({ command: "go test -race ./internal/auth/...", timeout: 120 }, null, 2),
            output: "=== RUN   TestMiddlewareKeyRotation\n=== RUN   TestMiddlewareConcurrentReads\n--- PASS: TestMiddlewareKeyRotation (0.14s)\nrunning TestMiddlewareConcurrentReads…",
            diff: "",
          });
          return;
        }
        reply({
          text: "Considering virtualizer bounds, prefix sums, and zero-overhead Svelte 5 $state.raw arrays.",
          args: JSON.stringify({ path: "platforms/browser/web/src/components/VirtualTranscript.svelte" }, null, 2),
          output: "ok  github.com/OrdalieTech/orb/mitosis/view  0.412s",
          diff: m.key.endsWith("-a2")
            ? "@@ -12,4 +12,6 @@\n- let rows = $state([]);\n+ let rows = $state.raw([]);\n+ // avoid deep proxying thousands of immutable rows"
            : "",
        });
        return;
      }
      if (m.do === "dirs") {
        const cwd = m.cwd || "/Users/baudouin";
        reply({
          path: cwd,
          parent: cwd === "/" ? "" : cwd.split("/").slice(0, -1).join("/") || "/",
          dirs: [
            { name: "Documents", git: false },
            { name: "orb", git: true },
            { name: "ordalie-back", git: true },
            { name: "mygo", git: true },
          ],
        });
        return;
      }
      if (m.do === "models") {
        if (onboardMode) {
          reply({ default: "", thinking: "off", levels: [], models: [] });
          return;
        }
        const d = machineDefaults.get(m.machine) || {};
        reply({
          default: d.default || keyed.get(m.machine)?.[1] || "anthropic/claude-sonnet-5-6",
          thinking: d.thinking || "high",
          levels: ["off", "low", "medium", "high", "max"],
          models: tabs[0]?.models || [],
        });
        return;
      }
      // A machine's default model and reasoning for new conversations.
      if (m.do === "default") {
        const d = machineDefaults.get(m.machine) || {};
        machineDefaults.set(m.machine, { default: m.name || d.default, thinking: m.level || d.thinking });
        reply({ ok: true });
        return;
      }
      if (m.do === "providers") {
        reply(mockProviders.map(p => ({ ...p, methods: p.methods.map(x => ({ ...x })) })));
        return;
      }
      if (m.do === "accounts") {
        const key = keyed.get(m.machine);
        if (key) {
          reply([{ id: `key-${key[0]}`, provider: key[0], provider_name: "Google", name: "Google key", active: true, auth: "api_key", plan: "api", windows: [] }]);
          return;
        }
        reply(mockAccounts.map(a => ({ ...a, windows: (a.windows || []).map(w => ({ ...w })) })));
        return;
      }
      if (m.do === "account") {
        const matches = mockAccounts.filter(a => a.provider === m.provider);
        if (!matches.some(a => a.id === m.account)) {
          reply(null, `unknown account: ${m.account}`);
          return;
        }
        for (const a of matches) a.active = a.id === m.account;
        reply({ ok: true });
        return;
      }
      if (m.do === "logout") {
        const p = mockProviders.find(x => x.id === m.provider);
        if (p) {
          p.ready = false;
          delete p.holds;
          delete p.status;
        }
        reply({ ok: true });
        return;
      }
      if (m.do === "plugins") {
        reply(remotePlugins.map(p => ({ ...p, choices: p.choices.map(c => ({ ...c })) })));
        return;
      }
      // A machine's plugin turned on or off, or one of its choices set.
      if (m.do === "plugin") {
        const p = remotePlugins.find(x => x.name === m.name);
        if (!p) {
          reply(null, "no such plugin");
          return;
        }
        if (typeof m.on === "boolean") p.on = m.on;
        const c = m.key && p.choices.find(x => x.key === m.key);
        if (c && c.values.includes(m.value)) c.value = m.value;
        reply({ ok: true });
        return;
      }
      if (m.do === "mcp") {
        reply(mcpServers.map(s => ({ ...s, ...(s.args ? { args: [...s.args] } : {}) })));
        return;
      }
      if (m.do === "mcp.add") {
        const name = (m.name || "").trim();
        if (!name) {
          reply(null, "server name is required");
          return;
        }
        if (!m.url && !m.command) {
          reply(null, "url or command is required");
          return;
        }
        const entry = {
          name,
          ...(m.url ? { url: m.url } : { command: m.command, args: Array.isArray(m.args) ? [...m.args] : [] }),
          oauth: !!m.url && !m.headers?.Authorization,
          signed_in: false,
          synced: typeof m.url === "string" && m.url.startsWith("https://"),
          enabled: true,
        };
        const idx = mcpServers.findIndex(s => s.name === name);
        if (idx >= 0) mcpServers[idx] = entry;
        else mcpServers.push(entry);
        reply({ ok: true, server: entry });
        return;
      }
      if (m.do === "mcp.toggle") {
        if (!m.name || typeof m.on !== "boolean") {
          reply(null, "missing server name or enabled state");
          return;
        }
        const s = mcpServers.find(x => x.name === m.name);
        if (!s) {
          reply(null, `unknown MCP server: ${m.name}`);
          return;
        }
        s.enabled = m.on;
        reply({ ok: true, enabled: s.enabled });
        return;
      }
      if (m.do === "login") {
        clearTimeout(loginTimer);
        login = null;
        const auth = m.auth || "oauth";
        setLogin({ machine: m.machine || selfId, provider: m.provider, auth, state: "starting", detail: "starting sign-in…" });
        loginTimer = setTimeout(() => {
          if (login?.state !== "starting") return;
          if (auth === "api_key") {
            setLogin({
              state: "asking",
              detail: "",
              secret: true,
              prompt: { kind: "secret", message: `Enter your ${m.provider} API key`, placeholder: "paste API key" },
            });
            return;
          }
          if (m.provider === "github-copilot") {
            setLogin({
              state: "asking",
              detail: "",
              allow_empty: true,
              prompt: {
                kind: "text",
                message: "GitHub Enterprise domain (leave blank for github.com)",
                placeholder: "github.com",
                allow_empty: true,
              },
            });
            return;
          }
          if (m.provider === "mistral") {
            setLogin({
              state: "browser",
              detail: "",
              url: "https://console.mistral.ai/oauth/authorize?client=orb",
              instructions: "Sign in to Mistral in your browser, Orb will detect completion automatically.",
              prompt: null,
            });
            loginTimer = setTimeout(() => {
              if (login?.provider === "mistral" && login?.state === "browser") {
                markProviderReady("mistral", "oauth");
                setLogin({ state: "done", prompt: null, detail: "" });
              }
            }, 300);
            return;
          }
          if (m.provider === "openai-codex") {
            setLogin({
              state: "browser",
              detail: "",
              url: "https://auth.openai.com/oauth/authorize?client=orb",
              instructions: "Complete sign-in in your browser. Waiting for local callback…",
              prompt: { kind: "manual_code", message: "paste the code", placeholder: "paste code or redirect URL" },
            });
            return;
          }
          setLogin({
            state: "browser",
            detail: "",
            url: `https://auth.example.com/authorize?client=${encodeURIComponent(m.provider)}`,
            instructions: m.provider?.startsWith("mcp:")
              ? "Authorize the MCP server in your browser, then paste the code or redirect URL."
              : "Authorize Orb in your browser, then paste the code or redirect URL below.",
            prompt: { kind: "manual_code", message: "paste the code", placeholder: "paste code or redirect URL" },
          });
        }, 60);
        return;
      }
      if (m.do === "login.answer") {
        if (!login) return;
        const text = (m.text || "").trim();
        if (login.provider === "github-copilot" && login.state === "asking") {
          const host = text || "github.com";
          setLogin({
            state: "code",
            code: "ABCD-1234",
            url: `https://${host}/login/device`,
            detail: `Enter the code at ${host}/login/device`,
            prompt: null,
            allow_empty: false,
          });
          clearTimeout(loginTimer);
          loginTimer = setTimeout(() => {
            if (login?.provider === "github-copilot" && login?.state === "code") {
              markProviderReady("github-copilot", "oauth");
              setLogin({ state: "done", prompt: null, detail: "" });
            }
          }, 220);
          return;
        }
        if (!text || /fail/i.test(text)) {
          setLogin({ state: "failed", prompt: null, detail: "the code did not match" });
          return;
        }
        clearTimeout(loginTimer);
        const s = login.provider?.startsWith("mcp:") && mcpServers.find(x => x.name === login.provider.slice(4));
        if (s) s.signed_in = true;
        else markProviderReady(login.provider, login.auth || "oauth");
        setLogin({ state: "done", prompt: null, detail: "" });
        return;
      }
      if (m.do === "login.cancel") {
        clearTimeout(loginTimer);
        login = null;
        emitState();
        return;
      }
      if (m.do === "mcp.logout") {
        const s = mcpServers.find(x => x.name === m.name);
        if (!s) {
          reply(null, `unknown MCP server: ${m.name}`);
          return;
        }
        s.signed_in = false;
        reply({ ok: true });
        return;
      }
      if (m.do === "mcp.remove") {
        const idx = mcpServers.findIndex(x => x.name === m.name);
        if (idx < 0) {
          reply(null, `unknown MCP server: ${m.name}`);
          return;
        }
        mcpServers.splice(idx, 1);
        reply({ ok: true });
        return;
      }
      if (m.do === "complete") {
        reply([
          { text: "/skill:perf-audit", label: "perf-audit", detail: "Profile browser rendering" },
          { text: "@platforms/browser/web/src/App.svelte", label: "App.svelte", detail: "platforms/browser/web/src" },
        ]);
        return;
      }
      if (m.do === "earlier") {
        if (stallEarlier) return;
        // As over a network: the older rows arrive a moment later. The instrument demo's carry
        // code and pictures that lay out late (`?late=` makes a test server hold the picture).
        setTimeout(() => {
          const seq = Date.now();
          const rich = n => [
            { k: `er-${seq}-${n}-y`, kind: "you", text: `Earlier question ${n}: why does the refresh token rotate twice under load?` },
            { k: `er-${seq}-${n}-m.0`, kind: "md", block: { type: "p", spans: [{ t: "Two tabs refreshed at once, each with the same token, so the second rotation invalidated the first." }] } },
            { k: `er-${seq}-${n}-m.1`, kind: "md", block: { type: "code", lang: "ts", text: "const inflight = new Map<string, Promise<Token>>();\nexport function refresh(account: string) {\n  let p = inflight.get(account);\n  if (!p) {\n    p = rotate(account).finally(() => inflight.delete(account));\n    inflight.set(account, p);\n  }\n  return p;\n}" } },
            { k: `er-${seq}-${n}-m.2`, kind: "md", block: { type: "image", src: `${typeof location !== "undefined" ? location.origin : ""}/icon-512.png?late=${700 + n * 150}&n=${seq}-${n}`, text: `refresh timeline ${n}` } },
          ];
          const extra = instrumentMode ? [1, 2, 3, 4, 5].flatMap(rich) : generateHeavyRows(40, `earlier-${Date.now()}`);
          const next = extra.concat(rowMap.get(m.tab) || []);
          rowMap.set(m.tab, next);
          emitRows(m.tab, 0, next);
        }, 600);
        return;
      }
      if (m.do === "thinking") {
        const t = tabs.find(x => x.id === m.tab);
        if (t && m.name) {
          t.thinking = m.name;
          emitState();
        }
        return;
      }
      if (m.do === "model") {
        const t = tabs.find(x => x.id === m.tab);
        if (t && m.name) {
          t.model = m.name;
          emitState();
        }
        return;
      }
      if (m.do === "answer") {
        const t = tabs.find(x => x.id === m.tab);
        if (t) t.ask = null;
        emitState();
        return;
      }
      if (m.do === "send") {
        const nav = NAVIGATION[/^\/(\S+)/.exec(m.text || "")?.[1]];
        if (nav) {
          reply({ nav });
          return;
        }
        // The instrument demo runs a turn; sent during one, a message queues.
        const live = instrumentMode && tabs.find(x => x.id === m.tab);
        if (live) {
          if (live.busy) {
            live.queued = [...(live.queued || []), { text: m.text }];
            emitState();
          } else {
            landYou(live, m.text);
            startRun(live, m.text);
          }
          reply({});
          return;
        }
        const list = rowMap.get(m.tab) || [];
        const at = list.length;
        const msg = { k: `sent-${at}`, entry_id: `e-sent-${at}`, kind: "you", text: m.text };
        list.push(msg);
        emitRows(m.tab, at, [msg]);
        reply({});
        return;
      }
      if (m.do === "edit") {
        const list = rowMap.get(m.tab) || [];
        const idx = list.findIndex(r => r.entry_id === m.entry_id || r.k === m.entry_id);
        if (idx < 0) {
          reply({ error: "not_found" });
          return;
        }
        const orig = list[idx];
        const origId = orig.entry_id || orig.k;
        const branchId = `${origId}-b${(orig.branches?.length || 1) + 1}`;
        const prevBranches = orig.branches?.length ? [...orig.branches] : [origId];
        if (!branchSnapshots.has(origId)) {
          branchSnapshots.set(origId, list.slice(idx).map(r => ({ ...r })));
        }
        const branches = [...prevBranches, branchId];
        // Update branches list on all sibling snapshots
        for (const bid of prevBranches) {
          const snap = branchSnapshots.get(bid);
          if (snap?.[0]) snap[0] = { ...snap[0], branches };
        }
        const edited = { ...orig, k: branchId, entry_id: branchId, text: m.text, branch: branchId, branches };
        const nextList = [...list.slice(0, idx), edited];
        branchSnapshots.set(branchId, [edited]);
        rowMap.set(m.tab, nextList);
        emitRows(m.tab, 0, nextList);
        reply({ ok: true, entry_id: branchId });
        return;
      }
      if (m.do === "branch") {
        const list = rowMap.get(m.tab) || [];
        const snap = branchSnapshots.get(m.entry_id);
        if (!snap) {
          reply({ error: "not_found" });
          return;
        }
        const idx = list.findIndex(r => r.branches?.includes(m.entry_id));
        if (idx < 0) {
          reply({ error: "not_found" });
          return;
        }
        const nextList = [...list.slice(0, idx), ...snap.map(r => ({ ...r }))];
        rowMap.set(m.tab, nextList);
        emitRows(m.tab, 0, nextList);
        reply({ ok: true });
        return;
      }
      if (m.do === "fs.list") {
        const isShared = m.machine === "mitosis";
        const store = isShared ? mockSharedFiles : mockPeerFiles;
        const rawPath = (m.path || (isShared ? "" : "~/orb")).replace(/\/+$/, "");
        const dirs = new Map();
        const entriesOut = [];
        for (const [p, f] of store.entries()) {
          let rest = "";
          if (!rawPath) rest = p;
          else if (p.startsWith(rawPath + "/")) rest = p.slice(rawPath.length + 1);
          else continue;
          const slash = rest.indexOf("/");
          if (slash >= 0) {
            const name = rest.slice(0, slash);
            dirs.set(name, Math.max(dirs.get(name) || 0, f.mod_time));
          } else {
            entriesOut.push({ name: rest, dir: false, size: f.content.length, mod_time: f.mod_time });
          }
        }
        for (const [name, mod_time] of dirs.entries()) {
          entriesOut.push({ name, dir: true, size: 0, mod_time });
        }
        entriesOut.sort((a, b) => (a.dir !== b.dir ? (a.dir ? -1 : 1) : a.name.localeCompare(b.name)));
        const parent = rawPath.includes("/") ? rawPath.slice(0, rawPath.lastIndexOf("/")) : "";
        reply({ path: rawPath, parent, entries: entriesOut });
        return;
      }
      if (m.do === "fs.find") {
        const isShared = m.machine === "mitosis";
        const store = isShared ? mockSharedFiles : mockPeerFiles;
        const root = (m.path || (isShared ? "" : "~/orb")).replace(/\/+$/, "");
        const q = (m.query || "").trim().toLowerCase();
        const limit = Math.max(1, Math.min(200, Number(m.limit) || 40));
        const seenDirs = new Set();
        const candidates = [];

        for (const [p, f] of store.entries()) {
          let rel = "";
          if (!root) rel = p;
          else if (p.startsWith(root + "/")) rel = p.slice(root.length + 1);
          else continue;
          const parts = rel.split("/").filter(Boolean);
          // Collect intermediate directories
          for (let i = 1; i < parts.length; i++) {
            const dirRel = parts.slice(0, i).join("/");
            if (!seenDirs.has(dirRel)) {
              seenDirs.add(dirRel);
              const dirPath = root ? `${root}/${dirRel}` : dirRel;
              candidates.push({
                path: dirPath,
                rel: dirRel,
                name: parts[i - 1],
                dir: true,
                size: 0,
                mod_time: f.mod_time,
              });
            }
          }
          const name = parts[parts.length - 1] || rel;
          candidates.push({
            path: p,
            rel,
            name,
            dir: false,
            size: f.content.length,
            mod_time: f.mod_time,
          });
        }

        function scoreMatch(item) {
          if (!q) return 1;
          const relL = item.rel.toLowerCase();
          const nameL = item.name.toLowerCase();
          if (nameL === q || relL === q) return 100;
          if (nameL.startsWith(q)) return 80;
          if (relL.startsWith(q)) return 70;
          if (nameL.includes(q)) return 60;
          if (relL.includes(q)) return 50;
          // Ordered subsequence match
          let qi = 0;
          for (let i = 0; i < relL.length && qi < q.length; i++) {
            if (relL[i] === q[qi]) qi++;
          }
          return qi === q.length ? 30 : 0;
        }

        const matches = candidates
          .map(item => ({ item, score: scoreMatch(item) }))
          .filter(x => x.score > 0)
          .sort((a, b) => b.score - a.score || a.item.rel.length - b.item.rel.length || a.item.rel.localeCompare(b.item.rel))
          .slice(0, limit)
          .map(x => x.item);

        reply({ root, matches });
        return;
      }
      if (m.do === "fs.read") {
        const isShared = m.machine === "mitosis";
        const store = isShared ? mockSharedFiles : mockPeerFiles;
        const f = store.get(m.path);
        if (!f) {
          reply({ error: "not_found" });
          return;
        }
        const name = m.path.split("/").filter(Boolean).pop() || m.path;
        reply({
          path: m.path,
          name,
          size: f.content.length,
          mod_time: f.mod_time,
          binary: !!f.binary,
          mime: f.mime || "text/plain",
          content: f.content,
        });
        return;
      }
      if (m.do === "fs.write") {
        const write = () => {
          const isShared = m.machine === "mitosis";
          const store = isShared ? mockSharedFiles : mockPeerFiles;
          const existing = store.get(m.path);
          if (m.mod_time && existing && existing.mod_time !== m.mod_time) {
            reply({ error: "conflict" });
            return;
          }
          const mod_time = Math.max(Date.now(), (existing?.mod_time || 0) + 1);
          const mime = m.path.endsWith(".md") ? "text/markdown" : m.path.endsWith(".go") ? "text/x-go" : "text/plain";
          store.set(m.path, { content: m.content ?? "", binary: !!m.binary, mime, mod_time });
          reply({ path: m.path, size: (m.content ?? "").length, mod_time });
        };
        if (writeDelay > 0) setTimeout(write, writeDelay);
        else write();
        return;
      }
      if (m.do === "fs.delete") {
        if (m.machine !== "mitosis") {
          reply({ error: "unauthorized" });
          return;
        }
        mockSharedFiles.delete(m.path);
        reply({ ok: true });
        return;
      }
      if (m.do === "attach") {
        reply({ path: `/tmp/orb-attach/${m.name || "file"}` });
        return;
      }
      if (m.do === "spread.info") {
        reply({
          machine: macId,
          machine_name: "MacBook Pro",
          ssh_hosts: ["ordalie-lab-3", "hetzner-01"],
          clients: [
            { id: "claude", name: "Claude Code" },
            { id: "codex", name: "Codex" },
            { id: "pi", name: "Pi" },
          ],
        });
        return;
      }
      if (m.do === "spread.ssh") {
        reply({
          ok: true,
          target: m.target || "",
          output: "joined · Mitosis running",
        });
        return;
      }
      if (m.do === "start") {
        // A new conversation on a machine, its first message sent: the view answers with its tab.
        const machine = machines.find(x => x.id === m.machine) || machines[0];
        const id = `tab-new-${known.size + 1}`;
        const text = (m.text || "").trim();
        known.set(id, {
          ...(tabs.at(-1) || {}),
          id,
          title: text.slice(0, 64).trim(),
          peer: machine.id,
          where: machine.name,
          remote: !machine.self,
          cwd: m.cwd || "",
          busy: !!text,
          acting: false,
          online: true,
          asleep: false,
          loaded: true,
          earlier: false,
          streaming: false,
          ask: null,
          status: "",
          unread: 0,
          context: 0,
          cost: 0,
          slots: [],
          commands: [],
          // Nothing of the tab it was copied from runs in a new conversation.
          processes: [],
          queued: [],
          waiting: false,
          since: 0,
          trace: null,
        });
        entries.unshift({ key: `t:${id}`, title: text.slice(0, 64).trim(), machine: machine.id, cwd: m.cwd || "", modified: Date.now(), live: !!text, asks: false, tab: id, deletable: false });
        entryTab.set(`t:${id}`, id);
        seenAt.set(id, Date.now());
        rowMap.set(id, text ? [{ k: `${id}-0`, kind: "you", text }] : []);
        emitHome();
        emitState();
        emitRows(id);
        reply({ tab: id });
        if (instrumentMode && text) startRun(known.get(id), text);
        return;
      }
      if (m.do === "invite") {
        // The view keeps the minted invitation in its state, which goes out before the reply.
        const expires = Math.floor(Date.now() / 1000) + 600;
        const appCode = "orb-mitosis:v1:DEMO-INVITE-CODE-0001";
        const browserPayload = btoa(
          JSON.stringify({
            peer_id: macId,
            token: "DEMO-BROWSER-TOKEN-0001",
            locator: "wss://relay.ordalie.com/mitosis/demo",
            expires,
          }),
        )
          .replace(/\+/g, "-")
          .replace(/\//g, "_")
          .replace(/=+$/, "");
        const browserCode = `orb-mitosis:v1:${browserPayload}`;
        const browserUrl = `https://orb.ordalie.com/#join=${browserCode}`;
        invitation = m.browser
          ? {
              code: appCode,
              expires,
              browser_code: browserCode,
              browser_url: browserUrl,
              browser_remote: true,
            }
          : { code: appCode, expires };
        emitState();
        reply(
          m.browser
            ? {
                code: appCode,
                browser_code: browserCode,
                browser_url: browserUrl,
                browser_remote: true,
              }
            : { code: appCode },
        );
        return;
      }
      reply({});
    },
    async plugins() {
      return JSON.stringify({ memory: true, tasks: true, titles: true, questions: true });
    },
    async models() {
      if (standaloneMode) {
        if (localKeys.size === 0) {
          return JSON.stringify({ default: "", thinking: "off", levels: [], models: [] });
        }
        const first = [...localKeys.keys()][0];
        const sample = {
          anthropic: ["anthropic/claude-sonnet-5-6", "anthropic/claude-opus-5-5"],
          openai: ["openai/gpt-5.4", "openai/gpt-5.4-mini"],
          google: ["google/gemini-2.5-pro", "google/gemini-2.5-flash"],
          mistral: ["mistral/mistral-large-latest"],
          openrouter: ["openrouter/anthropic/claude-sonnet-5-6"],
        };
        const list = [...localKeys.keys()].flatMap(k => sample[k] || [`${k}/default`]);
        return JSON.stringify({
          default: list[0],
          thinking: "medium",
          levels: ["off", "low", "medium", "high"],
          models: listed(list),
        });
      }
      if (onboardMode) {
        return JSON.stringify({ default: "", thinking: "off", levels: [], models: [] });
      }
      return JSON.stringify({
        default: "anthropic/claude-sonnet-5-6",
        thinking: "high",
        levels: ["off", "low", "medium", "high", "max"],
        models: tabs[0]?.models || listed(["anthropic/claude-sonnet-5-6"]),
      });
    },
    async providers() {
      const list = [
        { id: "anthropic", name: "Anthropic", models: 12 },
        { id: "openai", name: "OpenAI", models: 18 },
        { id: "google", name: "Google", models: 14 },
        { id: "mistral", name: "Mistral", models: 10 },
        { id: "openrouter", name: "OpenRouter", models: 40 },
      ];
      return JSON.stringify(list.map(p => ({ ...p, ready: standaloneMode ? localKeys.has(p.id) : p.id === "anthropic" })));
    },
    async accounts() {
      if (standaloneMode) {
        return JSON.stringify(
          [...localKeys.keys()].map(p => ({ id: "default", provider: p, provider_name: p, name: "API key", auth: "api_key", active: true })),
        );
      }
      return JSON.stringify([
        { id: "acc-1", provider: "anthropic", provider_name: "Anthropic", name: "work@ordalie.com", auth: "oauth", active: true },
      ]);
    },
    async setKey(provider, key) {
      if (!provider || !String(key || "").trim()) throw new Error("provider and API key are required");
      localKeys.set(provider, String(key).trim());
      return this.models();
    },
    async removeAccount(provider) {
      localKeys.delete(provider);
      return this.models();
    },
    async command(raw) {
      const f = JSON.parse(raw);
      const hasLocal = !standaloneMode || localKeys.size > 0;
      emit(JSON.stringify({
        type: "response",
        id: f.id,
        success: true,
        data: hasLocal
          ? { models: [{ provider: "anthropic", id: "claude-sonnet-5-6" }], model: { provider: "anthropic", id: "claude-sonnet-5-6" } }
          : { models: [], model: null },
      }));
      return null;
    },
  };
}
