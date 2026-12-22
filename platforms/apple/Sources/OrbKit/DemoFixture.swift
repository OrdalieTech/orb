import Foundation

/// Curated, multi-turn synthetic dataset for automated App Store & documentation screenshots
/// (`--demo <scene>`). Contains zero personal or client data and decodes through the exact same
/// `OrbKit` wire models used at runtime. It carries what `mitosis/view` serves the redesigned apps:
/// each row's state, detail, device name, hue, folder and running time, the tabs' output traces,
/// the steps' durations and the usage windows' spans, so every drawn line shows a value. Run rows
/// carry the view's own sentence (`say`), test counts, total time and `open`, worded as
/// mitosis/view/work.go words them: a finished group with 42 passing tests, a running one, and a
/// failed one that opens itself.
public enum DemoScene: String, CaseIterable, Sendable {
    /// Phones: Home (nav, activity list, route and composer). Wide: the New conversation page.
    case home
    /// A conversation with a finished turn, a running turn and the composer.
    case chat
    /// The roster of open conversations.
    case overview
    case files
    case terminal
    case model
    /// The vermilion question takeover.
    case ask
    /// The plan orbits, window numerals and context dial (a sheet on phones).
    case usage
    /// A conversation whose failed work line opens itself with timeline, 失敗 and exit 5.
    case failed
    /// The top of the main conversation with its flat Markdown benchmark table visible.
    case table
    /// A code file open in the editor, with line numbers.
    case editor
    /// A new Markdown note as a draft, its name suggested from its first line.
    case note
    /// A long finished run opened: its timeline starts dashed and shows the last steps.
    case long
    /// A running step that outlasts the others, its segment climbing.
    case running
    /// A conversation another agent started, its starter named in the header and its first row.
    case started
    /// Settings: the section list on phones, General on wide layouts; `--setting <section>` opens
    /// that section's page instead.
    case settings
    /// Search, open over Home with the field focused.
    case search
}

public struct DemoBundle: Sendable {
    /// What the `note` scene's draft holds.
    public static let note = "# Rate limiter notes\n\nThe gateway shares one map lock across tenants.\n\n- [x] profile with 64 goroutines\n- [ ] wire the lock-free bucket into `middleware.go`\n- [ ] benchmark with 64 tenants\n"

    public let state: ViewState
    public let home: Home
    public let rowsByTab: [String: [Row]]
    public let modelsReply: ModelsReply
    public let accounts: [Account]
    public let providers: [Provider]
    public let plugins: [Plugin]
    public let mcp: MCPListReply
    public let fsList: FsList
    public let fsFile: FsFile
    public let terminalOutput: String
    public let defaultTabID: String
    /// The conversation whose question the `ask` scene opens.
    public let askingTabID: String
    /// The conversation whose failed work line opens itself for the `failed` scene.
    public let failedTabID: String
    public let macPeerID: String
    public let projectCWD: String

    public static func make(nowMillis: Int64 = Int64(Date.now.timeIntervalSince1970 * 1000), selfName: String = "iPhone") -> DemoBundle {
        let selfID = "orb:ed25519:DEMO_IPHONE_LOCAL_0001"
        let macID = "orb:ed25519:DEMO_MACBOOK_PRO_0002"
        let srvID = "orb:ed25519:DEMO_PROD_EU_0003"
        let androidID = "orb:ed25519:DEMO_PIXEL_0004"
        let cwd = "/Users/alex/code/acme-api"
        let here = selfName.replacingOccurrences(of: "\"", with: "")

        // Ages on the calendar, so Today, Yesterday and Earlier fall where the list expects them.
        let now = Date(timeIntervalSince1970: Double(nowMillis) / 1000)
        let today = Int64(Calendar.current.startOfDay(for: now).timeIntervalSince1970 * 1000)
        let hour: Int64 = 3_600_000
        let day: Int64 = 24 * hour
        let traceAt = nowMillis / 10_000 * 10_000

        let models = """
        [
          {"id": "anthropic/claude-fable-5-2", "name": "Claude Fable 5.2", "score": 62},
          {"id": "anthropic/claude-opus-5-6", "name": "Claude Opus 5.6"},
          {"id": "anthropic/claude-sonnet-5-6", "name": "Claude Sonnet 5.6"},
          {"id": "anthropic/claude-haiku-5-5", "name": "Claude Haiku 5.5", "score": 34},
          {"id": "anthropic/claude-opus-5-5", "name": "Claude Opus 5.5", "score": 55, "older": true},
          {"id": "anthropic/claude-opus-4-8", "name": "Claude Opus 4.8", "older": true},
          {"id": "google/gemini-4-neon", "name": "Gemini 4 Neon", "score": 59},
          {"id": "google/gemini-2.5-pro", "name": "Gemini 2.5 Pro", "older": true},
          {"id": "openai-codex/gpt-6.3-astra", "name": "GPT-6.3 Astra", "score": 61},
          {"id": "openai-codex/gpt-6.2-sol", "name": "GPT-6.2 Sol", "score": 54},
          {"id": "openai-codex/gpt-6-luna", "name": "GPT-6 Luna", "score": 24, "older": true}
        ]
        """

        let decoder = JSONDecoder()

        let stateJSON = """
        {
          "self": "\(selfID)",
          "up": true,
          "summary": "3 working · 1 needs you",
          "commands": [
            {"name": "new", "hint": "fresh session, optional first message", "now": false},
            {"name": "compact", "hint": "summarize to free context", "now": false},
            {"name": "model", "hint": "model and reasoning", "now": true},
            {"name": "copy", "hint": "copy last answer", "now": true}
          ],
          "tabs": [
            {
              "id": "demo-tab-1",
              "title": "Rate limiter refactor",
              "peer": "\(macID)",
              "where": "MacBook Pro",
              "remote": true,
              "cwd": "\(cwd)",
              "busy": true,
              "since": \(nowMillis - 42_000),
              "trace": {"at": \(traceAt), "cps": \(ints(series(60, seed: 5, peak: 180)))},
              "online": true,
              "loaded": true,
              "earlier": true,
              "streaming": true,
              "model": "anthropic/claude-opus-5-6",
              "thinking": "high",
              "levels": ["off", "low", "medium", "high"],
              "context": 0.42,
              "tokens": 84000,
              "context_window": 200000,
              "cost": 1.84,
              "usage": {
                "plan": "max",
                "at": \(nowMillis - 120_000),
                "windows": [
                  {"name": "5h", "left": 42, "resets": \(nowMillis + 3 * hour + 42 * 60_000), "span": 18000000},
                  {"name": "7d", "left": 77, "resets": \(nowMillis + 4 * day + 2 * hour), "span": 604800000}
                ]
              },
              "processes": [
                {"id": "tool:a10", "kind": "tool", "verb": "running", "target": "go test -race ./internal/gateway", "state": "running", "started": \(nowMillis - 9_000)},
                {"id": "p2", "kind": "subagent", "verb": "reviewer", "target": "check the refill maths", "detail": "reading bucket.go", "state": "running", "started": \(nowMillis - 31_000)}
              ],
              "queued": [{"text": "Then add a benchmark with 64 tenants", "steer": true}],
              "models": \(models)
            },
            {
              "id": "demo-tab-2",
              "title": "Payments latency spike",
              "peer": "\(srvID)",
              "where": "prod-eu-1",
              "remote": true,
              "cwd": "/srv/payments",
              "busy": true,
              "since": \(nowMillis - 760_000),
              "trace": {"at": \(traceAt), "cps": \(ints(series(60, seed: 3, peak: 220)))},
              "online": true,
              "loaded": true,
              "model": "google/gemini-4-neon",
              "thinking": "high",
              "levels": ["low", "medium", "high"],
              "context": 0.61,
              "tokens": 78400,
              "context_window": 128000,
              "cost": 2.40,
              "unread": 2,
              "processes": [
                {"id": "p1", "kind": "subagent", "verb": "reviewer", "target": "read transport.go"},
                {"id": "tool:a11", "kind": "tool", "verb": "running", "target": "go test -race ./internal/payments"}
              ],
              "models": \(models)
            },
            {
              "id": "demo-tab-3",
              "title": "Alpine log parser",
              "peer": "\(selfID)",
              "where": "\(here)",
              "remote": false,
              "cwd": "/workspace",
              "busy": false,
              "online": true,
              "loaded": true,
              "model": "openai-codex/gpt-6.3-astra",
              "thinking": "medium",
              "levels": ["low", "medium", "high"],
              "context": 0.18,
              "tokens": 23400,
              "context_window": 128000,
              "cost": 0.32,
              "models": \(models)
            },
            {
              "id": "demo-tab-4",
              "title": "Postgres index migration",
              "peer": "\(macID)",
              "where": "MacBook Pro",
              "remote": true,
              "cwd": "\(cwd)",
              "busy": true,
              "since": \(nowMillis - 231_000),
              "trace": {"at": \(traceAt), "cps": \(ints(series(60, seed: 11, peak: 160, flatFrom: 0.62)))},
              "online": true,
              "loaded": true,
              "model": "anthropic/claude-sonnet-5-6",
              "thinking": "medium",
              "levels": ["off", "low", "medium", "high"],
              "context": 0.31,
              "tokens": 39800,
              "context_window": 128000,
              "cost": 0.96,
              "ask": {
                "id": "ask-1",
                "owner": "questions",
                "title": "Run the migration on staging now?",
                "message": "CREATE INDEX CONCURRENTLY invoices_paid_idx ON invoices (paid_at) WHERE status = 'paid'; about 4.2M rows, no table lock.",
                "choices": ["Run it on staging", "Show me the plan first", "Not now"],
                "free": true
              },
              "models": \(models)
            },
            {
              "id": "demo-tab-5",
              "title": "OAuth PKCE rotation",
              "peer": "\(macID)",
              "where": "MacBook Pro",
              "remote": true,
              "cwd": "/Users/alex/code/web-studio",
              "busy": false,
              "online": true,
              "loaded": true,
              "model": "anthropic/claude-sonnet-5-6",
              "thinking": "low",
              "levels": ["off", "low", "medium", "high"],
              "context": 0.24,
              "tokens": 31200,
              "context_window": 128000,
              "cost": 0.68,
              "models": \(models)
            },
            {
              "id": "demo-tab-6",
              "title": "Webhook replay worker",
              "peer": "\(srvID)",
              "where": "prod-eu-1",
              "remote": true,
              "cwd": "/srv/worker",
              "busy": false,
              "trace": {"at": \(traceAt), "cps": \(ints(series(60, seed: 23, peak: 140, flatFrom: 0.7)))},
              "online": true,
              "loaded": true,
              "model": "google/gemini-4-neon",
              "thinking": "medium",
              "levels": ["low", "medium", "high"],
              "context": 0.53,
              "tokens": 68100,
              "context_window": 128000,
              "cost": 1.15,
              "models": \(models)
            }
          ]
        }
        """

        let homeJSON = """
        {
          "older": 412,
          "machines": [
            {
              "id": "\(selfID)",
              "name": "\(here)",
              "self": true,
              "connected": true,
              "launch": true,
              "version": "0.35.1",
              "folders": [
                {"cwd": "/workspace", "threads": 4, "modified": \(nowMillis - 2 * hour), "live": false}
              ]
            },
            {
              "id": "\(macID)",
              "name": "MacBook Pro",
              "connected": true,
              "launch": true,
              "hue": 1,
              "version": "0.35.1",
              "plans": {"anthropic": {"plan": "max", "at": \(nowMillis - 120_000), "windows": [
                {"name": "5h", "left": 42, "resets": \(nowMillis + 3 * hour + 42 * 60_000), "span": 18000000},
                {"name": "7d", "left": 77, "resets": \(nowMillis + 4 * day + 2 * hour), "span": 604800000}
              ]}},
              "spend": {"providers": {"openrouter": 4.21}},
              "folders": [
                {"cwd": "\(cwd)", "threads": 18, "modified": \(nowMillis - 6_000), "live": true},
                {"cwd": "/Users/alex/code/web-studio", "threads": 9, "modified": \(nowMillis - hour), "live": false},
                {"cwd": "/Users/alex/code/infra-k8s", "threads": 6, "modified": \(today - 3 * day), "live": false}
              ]
            },
            {
              "id": "\(srvID)",
              "name": "prod-eu-1",
              "connected": true,
              "launch": true,
              "hue": 2,
              "version": "0.35.1",
              "folders": [
                {"cwd": "/srv/payments", "threads": 11, "modified": \(nowMillis - 12_000), "live": true},
                {"cwd": "/srv/worker", "threads": 7, "modified": \(nowMillis - 180_000), "live": false}
              ]
            },
            {
              "id": "\(androidID)",
              "name": "Pixel 9",
              "connected": true,
              "launch": false,
              "hue": 3,
              "version": "0.35.1"
            }
          ],
          "entries": [
            {"key": "t:\(macID)|s1", "title": "Rate limiter refactor", "machine": "\(macID)", "where": "MacBook Pro", "hue": 1, "cwd": "\(cwd)", "folder": "acme-api", "modified": \(nowMillis - 6_000), "state": "working", "since": \(nowMillis - 42_000), "detail": "go test -race ./internal/gateway", "live": true, "tab": "demo-tab-1"},
            {"key": "t:\(srvID)|s2", "title": "Payments latency spike", "machine": "\(srvID)", "where": "prod-eu-1", "hue": 2, "cwd": "/srv/payments", "folder": "payments", "modified": \(nowMillis - 12_000), "state": "working", "since": \(nowMillis - 760_000), "detail": "go test -race ./internal/payments", "live": true, "tab": "demo-tab-2"},
            {"key": "t:\(macID)|s4", "title": "Postgres index migration", "machine": "\(macID)", "where": "MacBook Pro", "hue": 1, "cwd": "\(cwd)", "folder": "acme-api", "modified": \(nowMillis - 20_000), "state": "asking", "detail": "Run the migration on staging now?", "live": true, "asks": true, "tab": "demo-tab-4"},
            {"key": "t:\(srvID)|s6", "title": "Webhook replay worker", "machine": "\(srvID)", "where": "prod-eu-1", "hue": 2, "cwd": "/srv/worker", "folder": "worker", "modified": \(nowMillis - 180_000), "state": "done", "detail": "Jittered backoff and a dead-letter inspector with safe replay", "unread": 1, "from": {"key": "t:\(srvID)|s2", "who": "prod-eu-1 · Payments latency spike"}, "tab": "demo-tab-6", "deletable": true},
            {"key": "t:\(macID)|s5", "title": "OAuth PKCE rotation", "machine": "\(macID)", "where": "MacBook Pro", "hue": 1, "cwd": "/Users/alex/code/web-studio", "folder": "web-studio", "modified": \(nowMillis - hour), "state": "done", "detail": "Coalesced in-flight refreshes per account, 18 of 18 tests pass", "tab": "demo-tab-5", "deletable": true},
            {"key": "t:\(selfID)|s3", "title": "Alpine log parser", "machine": "\(selfID)", "where": "\(here)", "cwd": "/workspace", "folder": "workspace", "modified": \(nowMillis - 2 * hour), "state": "failed", "detail": "jq exited 5 on a malformed line at 12,480", "tab": "demo-tab-3", "deletable": true},
            {"key": "t:\(macID)|s7", "title": "Design token alignment", "machine": "\(macID)", "where": "MacBook Pro", "hue": 1, "cwd": "/Users/alex/code/web-studio", "folder": "web-studio", "modified": \(today - 4 * hour), "state": "idle", "deletable": true},
            {"key": "t:\(srvID)|s8", "title": "Nightly backup retention audit", "machine": "\(srvID)", "where": "prod-eu-1", "hue": 2, "cwd": "/srv/payments", "folder": "payments", "modified": \(today - 9 * hour), "state": "idle", "deletable": true},
            {"key": "t:\(macID)|s9", "title": "Deadline propagation in API gateway", "machine": "\(macID)", "where": "MacBook Pro", "hue": 1, "cwd": "\(cwd)", "folder": "acme-api", "modified": \(today - day - 6 * hour), "state": "idle", "deletable": true},
            {"key": "t:\(selfID)|s10", "title": "Quick jq script for CSV reconciliation", "machine": "\(selfID)", "where": "\(here)", "cwd": "/workspace", "folder": "workspace", "modified": \(today - 2 * day - 3 * hour), "state": "idle", "deletable": true},
            {"key": "t:\(macID)|s11", "title": "Terraform state lock recovery", "machine": "\(macID)", "where": "MacBook Pro", "hue": 1, "cwd": "/Users/alex/code/infra-k8s", "folder": "infra-k8s", "modified": \(today - 3 * day), "state": "idle", "deletable": true},
            {"key": "t:\(srvID)|s12", "title": "Stripe idempotency key deduplication", "machine": "\(srvID)", "where": "prod-eu-1", "hue": 2, "cwd": "/srv/payments", "folder": "payments", "modified": \(today - 4 * day), "state": "idle", "deletable": true},
            {"key": "t:\(macID)|s13", "title": "SSE reconnect jitter and backoff tuning", "machine": "\(macID)", "where": "MacBook Pro", "hue": 1, "cwd": "/Users/alex/code/web-studio", "folder": "web-studio", "modified": \(today - 5 * day), "state": "idle", "deletable": true}
          ]
        }
        """

        let tab1RowsJSON = """
        [
          {"k": "t1-1", "kind": "you", "text": "Profile @internal/ratelimit/bucket.go under 64 concurrent tenants. p99 jumped above 4 ms during the morning spikes.", "entry_id": "e0"},
          {"k": "t1-2", "kind": "run", "say": [{"t": "Read "}, {"t": "bucket.go", "c": true}, {"t": ", ran the benchmark"}], "ms": 6580, "actions": [
            {"k": "a0", "verb": "read", "did": "read", "target": "internal/ratelimit/bucket.go", "result": "148 lines", "ms": 180},
            {"k": "a1", "verb": "bash", "did": "ran", "target": "go test -bench=BenchmarkAllow -cpuprofile=/tmp/cpu.out ./internal/ratelimit", "result": "4.82 ms p99", "ms": 6400}
          ]},
          {"k": "t1-3", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "78% of CPU time sits inside "},
            {"t": "sync.Mutex.Lock", "c": true},
            {"t": " in "},
            {"t": "Limiter.Allow()", "c": true},
            {"t": ". Every tenant shares one map lock, so goroutines queue behind it once concurrency passes 16."}
          ]}},
          {"k": "t1-4", "kind": "md", "block": {"type": "table", "rows": [
            [[{"t": "Metric", "b": true}], [{"t": "Now", "b": true}]],
            [[{"t": "p50 latency"}], [{"t": "410 ns"}]],
            [[{"t": "p99, 64 goroutines"}], [{"t": "4.82 ms"}]],
            [[{"t": "Allocations per call"}], [{"t": "2"}]]
          ]}},
          {"k": "t1-5", "kind": "peer", "exchange": {
            "dir": "out", "scope": "subagent", "who": "2 agents in parallel", "live": false,
            "children": [
              {"agent": "scout", "prompt": "Audit every Allow() caller across gateway and middleware", "step": "12 callers verified", "state": "done"},
              {"agent": "reviewer", "prompt": "Check CAS wrap-around and monotonic clock safety", "step": "0 issues", "state": "done"}
            ]
          }},
          {"k": "t1-6", "kind": "you", "text": "Make the token bucket lock-free under 64 goroutines and keep p99 under 0.5 ms.", "entry_id": "e1"},
          {"k": "t1-7", "kind": "run", "say": [{"t": "Read "}, {"t": "bucket.go", "c": true}, {"t": ", edited "}, {"t": "bucket.go", "c": true}, {"t": ", ran tests"}], "passed": 42, "ms": 11400, "actions": [
            {"k": "a2", "verb": "read", "did": "read", "target": "internal/ratelimit/bucket.go", "result": "148 lines", "ms": 200},
            {"k": "a3", "verb": "edit", "did": "edited", "target": "internal/ratelimit/bucket.go", "result": "+38 -12", "ms": 1400},
            {"k": "a4", "verb": "bash", "did": "ran", "target": "go test -race -v ./internal/ratelimit", "result": "42 passed", "ms": 9800}
          ]},
          {"k": "t1-8", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Packed the token count and the last refill into one atomic word, so "},
            {"t": "tryConsume", "c": true},
            {"t": " is a single compare-and-swap loop with no mutex. Under 64 goroutines p99 went from 4.82 ms to 0.19 ms, with zero allocations per call."}
          ]}},
          {"k": "t1-9", "kind": "md", "block": {"type": "code", "lang": "go", "text": "func (b *Bucket) tryConsume(now, n int64) bool {\\n    for {\\n        cur := b.state.Load()\\n        next, ok := refill(cur, now, n, b.cap)\\n        if !ok { return false }\\n        if b.state.CompareAndSwap(cur, next) { return true }\\n    }\\n}"}},
          {"k": "t1-10", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Want me to wire the same bucket into the gateway middleware?"}
          ]}},
          {"k": "t1-11", "kind": "you", "text": "Yes, and benchmark it with 64 tenants.", "entry_id": "e2"},
          {"k": "t1-12", "kind": "run", "live": true, "say": [{"t": "Read 3 files, edited 2 files"}], "ms": 4120, "now": "go test -race ./internal/gateway", "actions": [
            {"k": "a5", "verb": "read", "did": "read", "target": "internal/gateway/limiter.go", "result": "96 lines", "ms": 120},
            {"k": "a6", "verb": "read", "did": "read", "target": "internal/gateway/middleware.go", "result": "212 lines", "ms": 140},
            {"k": "a7", "verb": "read", "did": "read", "target": "internal/ratelimit/bucket.go", "result": "174 lines", "ms": 160},
            {"k": "a8", "verb": "edit", "did": "edited", "target": "internal/gateway/middleware.go", "result": "+24 -6", "ms": 2100},
            {"k": "a9", "verb": "edit", "did": "edited", "target": "internal/gateway/bench_test.go", "result": "+41", "ms": 1600},
            {"k": "a10", "verb": "bash", "did": "ran", "target": "go test -race ./internal/gateway", "live": true, "started": \(nowMillis - 9_000)}
          ]}
        ]
        """

        let tab2RowsJSON = """
        [
          {"k": "t2-1", "kind": "you", "text": "Trace why EU webhook deliveries went from 45 ms to 680 ms at 09:10 UTC. Check pgxpool waits and outbound TLS handshakes."},
          {"k": "t2-2", "kind": "peer", "exchange": {
            "dir": "out", "scope": "subagent", "who": "2 agents in parallel", "live": true,
            "children": [
              {"agent": "scout", "prompt": "Inspect pgxpool acquire durations in logs", "step": "pool_wait p99 = 3.1 ms (clean)", "state": "done"},
              {"agent": "reviewer", "prompt": "Audit outbound HTTP transport pooling", "step": "reading internal/payments/transport.go", "state": "running"}
            ]
          }},
          {"k": "t2-3", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Root cause: "},
            {"t": "http.DefaultTransport", "c": true},
            {"t": " keeps "},
            {"t": "MaxIdleConnsPerHost = 2", "c": true},
            {"t": ". During bursts of 40 deliveries to the same endpoint, 38 connections closed after each request and renegotiated TLS."}
          ]}},
          {"k": "t2-4", "kind": "run", "live": true, "open": true, "say": [{"t": "Searched for "}, {"t": "MaxIdleConnsPerHost", "c": true}], "ms": 300, "now": "go test -race ./internal/payments", "actions": [
            {"k": "a10", "verb": "grep", "did": "searched", "target": "MaxIdleConnsPerHost internal/payments", "result": "0 matches", "ms": 300},
            {"k": "a11", "verb": "bash", "did": "ran", "target": "go test -race ./internal/payments", "live": true, "started": \(nowMillis - 31_000)}
          ]}
        ]
        """

        let tab3RowsJSON = """
        [
          {"k": "t3-1", "kind": "you", "text": "Parse /workspace/access-sample.jsonl here with jq and show the 4 slowest endpoints with p95."},
          {"k": "t3-2", "kind": "run", "say": [{"t": "Read "}, {"t": "access-sample.jsonl", "c": true}, {"t": ", ran "}, {"t": "wc -l /workspace/access-sample.jsonl", "c": true}], "ms": 200, "actions": [
            {"k": "a19", "verb": "read", "did": "read", "target": "/workspace/access-sample.jsonl:1-40", "result": "40 lines", "ms": 110},
            {"k": "a20", "verb": "bash", "did": "ran", "target": "wc -l /workspace/access-sample.jsonl", "result": "12480", "ms": 90}
          ]},
          {"k": "t3-3", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "12,480 requests over six hours, one JSON object per line. Grouping by "},
            {"t": "route", "c": true},
            {"t": " and taking the 95th percentile of "},
            {"t": "ms", "c": true},
            {"t": " next."}
          ]}},
          {"k": "t3-4", "kind": "run", "say": [{"t": "Ran 1 command"}], "failed": 1, "open": true, "ms": 4400, "actions": [
            {"k": "a21:t", "verb": "thought", "did": "thought", "target": "Grouping by route with jq", "ms": 2100},
            {"k": "a21", "verb": "bash", "did": "ran", "target": "jq -s 'group_by(.route) | map({route: .[0].route, p95: (sort_by(.ms)[(length * 0.95 | floor)].ms)})' /workspace/access-sample.jsonl", "result": "exit 5", "failed": true, "ms": 2300}
          ]},
          {"k": "t3-5", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "jq exited 5 on a malformed line at 12,480: the record is cut off mid-object. Drop it with "},
            {"t": "jq -R 'fromjson?'", "c": true},
            {"t": " and run again?"}
          ]}}
        ]
        """

        let tab4RowsJSON = """
        [
          {"k": "t4-1", "kind": "you", "text": "Add a zero-downtime partial index on invoices(paid_at) WHERE status = 'paid'."},
          {"k": "t4-2", "kind": "run", "live": true, "say": [{"t": "Edited "}, {"t": "0042_invoices_paid_idx.sql", "c": true}, {"t": ", ran "}, {"t": "make migrate-check", "c": true}], "ms": 5600, "now": "Run the migration on staging now?", "actions": [
            {"k": "a30", "verb": "write", "did": "edited", "target": "migrations/0042_invoices_paid_idx.sql", "result": "+14 lines", "ms": 400},
            {"k": "a31", "verb": "bash", "did": "ran", "target": "make migrate-check", "result": "PASS", "ms": 5200},
            {"k": "a32", "verb": "ask", "did": "asked", "target": "Run the migration on staging now?", "live": true}
          ]},
          {"k": "t4-3", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "The migration uses "},
            {"t": "CREATE INDEX CONCURRENTLY", "c": true},
            {"t": " outside the transaction wrapper; the check passes and the planner switches to an index-only scan."}
          ]}}
        ]
        """

        // A long run, 36 steps, for the `long` scene's timeline.
        let longVerbs = [("read", "read", "internal/auth/refresh.ts", "120 lines", 140), ("edit", "edited", "src/auth/refresh.ts", "+6 -2", 900), ("bash", "ran", "vitest run src/auth", "18 passed", 3100)]
        let longActions = (0..<36).map { i -> String in
            let v = longVerbs[i % 3]
            return #"{"k": "l\#(i)", "verb": "\#(v.0)", "did": "\#(v.1)", "target": "\#(v.2)", "result": "\#(v.3)", "ms": \#(v.4 + (i * 37) % 400)}"#
        }.joined(separator: ",")
        let tab5RowsJSON = """
        [
          {"k": "t5-1", "kind": "you", "text": "Make sure OAuth refresh token rotation cancels duplicate concurrent refreshes cleanly."},
          {"k": "t5-2", "kind": "run", "say": [{"t": "Read 12 files, edited 12 files, ran tests 12 times"}], "passed": 18, "ms": 48200, "open": true, "actions": [\(longActions)]},
          {"k": "t5-3", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Coalesced in-flight refreshes per account, 18 of 18 tests pass. Parallel tabs no longer invalidate each other's rotated token."}
          ]}}
        ]
        """

        let tab6RowsJSON = """
        [
          {"k": "t6-1", "kind": "peer", "exchange": {"dir": "in", "scope": "peer", "who": "prod-eu-1 · Payments latency spike", "peer": "\(srvID)", "session": "s2", "text": "Add bounded exponential backoff and a dead-letter inspection command to the webhook replay worker."}},
          {"k": "t6-2", "kind": "run", "say": [{"t": "Edited "}, {"t": "replay.go", "c": true}, {"t": ", ran tests"}], "ms": 11500, "actions": [
            {"k": "a50", "verb": "edit", "did": "edited", "target": "internal/worker/replay.go", "result": "+51 -18", "ms": 2600},
            {"k": "a51", "verb": "bash", "did": "ran", "target": "go test -race ./internal/worker", "result": "ok 0.89s", "ms": 8900}
          ]},
          {"k": "t6-3", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Jittered backoff and a dead-letter inspector with safe replay: "},
            {"t": "worker dlq inspect --limit 20", "c": true},
            {"t": " lists the failed deliveries and replays one by its ID."}
          ]}}
        ]
        """

        let fsListJSON = """
        {
          "path": "\(cwd)",
          "parent": "/Users/alex/code",
          "entries": [
            {"name": "cmd", "dir": true, "size": 0, "mod_time": \(nowMillis - 600_000)},
            {"name": "deploy", "dir": true, "size": 0, "mod_time": \(nowMillis - 12 * hour)},
            {"name": "docs", "dir": true, "size": 0, "mod_time": \(nowMillis - 5 * hour)},
            {"name": "internal", "dir": true, "size": 0, "mod_time": \(nowMillis - 60_000)},
            {"name": "migrations", "dir": true, "size": 0, "mod_time": \(nowMillis - hour)},
            {"name": "pkg", "dir": true, "size": 0, "mod_time": \(nowMillis - 2 * hour)},
            {"name": "scripts", "dir": true, "size": 0, "mod_time": \(nowMillis - 8 * hour)},
            {"name": "web-studio", "dir": true, "size": 0, "mod_time": \(nowMillis - 120_000), "git": true},
            {"name": "Dockerfile", "dir": false, "size": 1120, "mod_time": \(nowMillis - 24 * hour)},
            {"name": "Makefile", "dir": false, "size": 3420, "mod_time": \(nowMillis - 2 * hour)},
            {"name": "README.md", "dir": false, "size": 6840, "mod_time": \(nowMillis - 4 * hour)},
            {"name": "docker-compose.yml", "dir": false, "size": 2180, "mod_time": \(nowMillis - 30 * hour)},
            {"name": "go.mod", "dir": false, "size": 2482, "mod_time": \(nowMillis - 48 * hour)},
            {"name": "go.sum", "dir": false, "size": 18420, "mod_time": \(nowMillis - 48 * hour)}
          ]
        }
        """

        let fsFileJSON = """
        {
          "path": "\(cwd)/internal/ratelimit/bucket.go",
          "name": "bucket.go",
          "size": 1640,
          "mod_time": \(nowMillis - 60_000),
          "binary": false,
          "mime": "text/plain",
          "content": "package ratelimit\\n\\nimport \\"sync/atomic\\"\\n\\ntype Bucket struct {\\n\\tstate atomic.Uint64\\n\\tcap   int64\\n\\trate  int64\\n}\\n"
        }
        """

        let accountsJSON = """
        [
          {
            "provider": "anthropic",
            "provider_name": "Anthropic",
            "id": "acct-1",
            "name": "alex@acme.dev",
            "active": true,
            "plan": "max",
            "windows": [
              {"name": "5h", "left": 42, "resets": \(nowMillis + 3 * hour + 42 * 60_000), "span": 18000000},
              {"name": "7d", "left": 77, "resets": \(nowMillis + 4 * day + 2 * hour), "span": 604800000}
            ]
          },
          {
            "provider": "anthropic",
            "provider_name": "Anthropic",
            "id": "acct-4",
            "name": "alex@personal.dev",
            "active": false,
            "plan": "pro",
            "windows": [
              {"name": "5h", "left": 88, "resets": \(nowMillis + 1 * hour + 5 * 60_000), "span": 18000000},
              {"name": "7d", "left": 60, "resets": \(nowMillis + 2 * day + 9 * hour), "span": 604800000}
            ]
          },
          {
            "provider": "google",
            "provider_name": "Google",
            "id": "acct-2",
            "name": "alex@acme.dev",
            "active": true,
            "plan": "pro",
            "windows": [
              {"name": "24h", "left": 78, "resets": \(nowMillis + 11 * hour), "span": 86400000}
            ]
          },
          {
            "provider": "openai-codex",
            "provider_name": "OpenAI Codex",
            "id": "acct-3",
            "name": "alex@acme.dev",
            "active": true,
            "plan": "plus",
            "windows": [
              {"name": "5h", "left": 67, "resets": \(nowMillis + 2 * hour), "span": 18000000}
            ]
          }
        ]
        """

        let state = (try? decoder.decode(ViewState.self, from: Data(stateJSON.utf8))) ?? .blank
        let home = (try? decoder.decode(Home.self, from: Data(homeJSON.utf8))) ?? .blank
        let rowsByTab: [String: [Row]] = [
            "demo-tab-1": (try? decoder.decode([Row].self, from: Data(tab1RowsJSON.utf8))) ?? [],
            "demo-tab-2": (try? decoder.decode([Row].self, from: Data(tab2RowsJSON.utf8))) ?? [],
            "demo-tab-3": (try? decoder.decode([Row].self, from: Data(tab3RowsJSON.utf8))) ?? [],
            "demo-tab-4": (try? decoder.decode([Row].self, from: Data(tab4RowsJSON.utf8))) ?? [],
            "demo-tab-5": (try? decoder.decode([Row].self, from: Data(tab5RowsJSON.utf8))) ?? [],
            "demo-tab-6": (try? decoder.decode([Row].self, from: Data(tab6RowsJSON.utf8))) ?? [],
        ]
        let modelsReply = (try? decoder.decode(ModelsReply.self, from: Data("""
        {"models":\(models),"default":"anthropic/claude-opus-5-6","thinking":"high","levels":["off","low","medium","high"]}
        """.utf8))) ?? .zero
        let accounts = (try? decoder.decode([Account].self, from: Data(accountsJSON.utf8))) ?? []
        let providers = (try? decoder.decode([Provider].self, from: Data("""
        [
          {"id": "anthropic", "name": "Anthropic", "methods": [{"auth": "oauth", "label": "Claude Pro or Max", "about": "Your subscription", "account": true}], "models": 3, "ready": true, "holds": "alex@acme.dev", "status": "oauth", "source": "stored"},
          {"id": "openai-codex", "name": "OpenAI Codex", "methods": [{"auth": "oauth", "label": "ChatGPT Plus or Pro", "about": "Your subscription", "account": true}], "models": 2, "ready": true, "holds": "alex@acme.dev", "status": "oauth", "source": "stored"},
          {"id": "google", "name": "Google", "methods": [{"auth": "oauth", "label": "Gemini", "about": "Your Google account", "account": true}], "models": 1, "ready": true, "holds": "alex@acme.dev", "status": "oauth", "source": "stored"},
          {"id": "github-copilot", "name": "GitHub Copilot", "methods": [{"auth": "oauth", "label": "Copilot", "about": "Your subscription", "account": true}], "models": 0, "ready": false, "holds": "", "status": "", "source": ""},
          {"id": "openrouter", "name": "OpenRouter", "methods": [{"auth": "key", "label": "API key", "about": "", "account": false}], "models": 0, "ready": false, "holds": "", "status": "", "source": ""}
        ]
        """.utf8))) ?? []
        let plugins = (try? decoder.decode([Plugin].self, from: Data("""
        [
          {"name": "memtree", "on": true, "about": "Remembers what a conversation learned, as a tree it can search.", "choices": [{"key": "scope", "values": ["folder", "machine"], "value": "folder"}]},
          {"name": "web", "on": true, "about": "Search and read the web.", "choices": []},
          {"name": "subagents", "on": true, "about": "Hand a task to another Orb and read its answer.", "choices": []},
          {"name": "review", "on": false, "about": "A second model reviews each change before it lands.", "choices": []}
        ]
        """.utf8))) ?? []
        let mcp = (try? decoder.decode(MCPListReply.self, from: Data("""
        {"servers": [
          {"name": "linear", "transport": "http", "url": "https://mcp.linear.app/sse", "enabled": true, "oauth": true, "signed_in": false},
          {"name": "github", "transport": "http", "url": "https://api.githubcopilot.com/mcp", "enabled": true, "oauth": true, "signed_in": true},
          {"name": "filesystem", "transport": "stdio", "command": "npx -y @modelcontextprotocol/server-filesystem .", "enabled": false}
        ], "errors": []}
        """.utf8))) ?? .zero
        let fsList = (try? decoder.decode(FsList.self, from: Data(fsListJSON.utf8))) ?? .zero
        let fsFile = (try? decoder.decode(FsFile.self, from: Data(fsFileJSON.utf8))) ?? .zero

        let term = "\u{1B}[1;32malex@macbook\u{1B}[0m \u{1B}[36m~/code/acme-api\u{1B}[0m $ git status -sb\r\n"
            + "## feat/sharded-ratelimit...origin/main\r\n"
            + " M internal/ratelimit/bucket.go\r\n"
            + " M internal/ratelimit/bucket_test.go\r\n"
            + " M cmd/gateway/middleware.go\r\n\r\n"
            + "\u{1B}[1;32malex@macbook\u{1B}[0m \u{1B}[36m~/code/acme-api\u{1B}[0m $ git log --oneline -4\r\n"
            + "\u{1B}[33m8f3a2c1\u{1B}[0m perf: lock-free CAS token bucket\r\n"
            + "\u{1B}[33m4b91e07\u{1B}[0m test: burst and clock-skew property tests\r\n"
            + "\u{1B}[33m2e7c4a9\u{1B}[0m fix: webhook MaxIdleConnsPerHost=64\r\n"
            + "\u{1B}[33m91d0f82\u{1B}[0m feat: concurrent partial invoice index\r\n\r\n"
            + "\u{1B}[1;32malex@macbook\u{1B}[0m \u{1B}[36m~/code/acme-api\u{1B}[0m $ go test -race -v ./internal/ratelimit\r\n"
            + "=== RUN   TestBucketBurstRefill\r\n"
            + "--- \u{1B}[32mPASS\u{1B}[0m: TestBucketBurstRefill (0.01s)\r\n"
            + "=== RUN   TestShardContention64\r\n"
            + "--- \u{1B}[32mPASS\u{1B}[0m: TestShardContention64 (0.14s)\r\n"
            + "=== RUN   TestLazyEvictionMemory\r\n"
            + "--- \u{1B}[32mPASS\u{1B}[0m: TestLazyEvictionMemory (0.08s)\r\n"
            + "\u{1B}[32mPASS\u{1B}[0m\r\n"
            + "ok   acme.dev/internal/ratelimit  0.421s\r\n\r\n"
            + "\u{1B}[1;32malex@macbook\u{1B}[0m \u{1B}[36m~/code/acme-api\u{1B}[0m $ go test -bench=ShardAllow -benchmem\r\n"
            + "goos: darwin  goarch: arm64  cpu: M4 Max\r\n"
            + "ShardAllow-12  31248910  38.2 ns/op  0 allocs\r\n"
            + "\u{1B}[32mPASS\u{1B}[0m\r\n"
            + "ok   acme.dev/internal/ratelimit  1.284s\r\n\r\n"
            + "\u{1B}[1;32malex@macbook\u{1B}[0m \u{1B}[36m~/code/acme-api\u{1B}[0m $ "

        return DemoBundle(
            state: state,
            home: home,
            rowsByTab: rowsByTab,
            modelsReply: modelsReply,
            accounts: accounts,
            providers: providers,
            plugins: plugins,
            mcp: mcp,
            fsList: fsList,
            fsFile: fsFile,
            terminalOutput: term,
            defaultTabID: "demo-tab-1",
            askingTabID: "demo-tab-4",
            failedTabID: "demo-tab-3",
            macPeerID: macID,
            projectCWD: cwd
        )
    }

    /// A smooth synthetic output trace (characters per second per 10 s), newest last. From
    /// `flatFrom` (a share of the samples) on, nothing streamed: the line drops flat.
    static func series(_ n: Int, seed: Int, peak: Int, flatFrom: Double? = nil) -> [Int] {
        var s = seed * 9301 + 49297
        var v = 0.4
        var out: [Int] = []
        for i in 0..<n {
            s = (s * 9301 + 49297) % 233280
            v += (Double(s) / 233280 - 0.5) * 0.35
            v = min(max(v, 0.06), 0.95)
            if let f = flatFrom, Double(i) >= Double(n) * f {
                out.append(0)
            } else {
                out.append(max(1, Int((v * Double(peak)).rounded(.up))))
            }
        }
        return out
    }

    private static func ints(_ items: [Int]) -> String {
        "[" + items.map { String($0) }.joined(separator: ",") + "]"
    }
}
