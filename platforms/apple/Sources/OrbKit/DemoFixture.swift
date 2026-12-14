import Foundation

/// Curated, multi-turn synthetic dataset for automated App Store & documentation screenshots
/// (`--demo <scene>`). Contains zero personal or client data and decodes through the exact same
/// `OrbKit` wire models used at runtime, filling 6.9" iPhone, 13" iPad, and iPhone Duo screens
/// naturally from top to bottom.
public enum DemoScene: String, CaseIterable, Sendable {
    case home
    case chat
    case overview
    case files
    case terminal
    case model
}

public struct DemoBundle: Sendable {
    public let state: ViewState
    public let home: Home
    public let rowsByTab: [String: [Row]]
    public let modelsReply: ModelsReply
    public let accounts: [Account]
    public let fsList: FsList
    public let fsFile: FsFile
    public let terminalOutput: String
    public let defaultTabID: String
    public let macPeerID: String
    public let projectCWD: String

    public static func make(nowMillis: Int64 = Int64(Date.now.timeIntervalSince1970 * 1000)) -> DemoBundle {
        let selfID = "orb:ed25519:DEMO_IPHONE_LOCAL_0001"
        let macID = "orb:ed25519:DEMO_MACBOOK_PRO_0002"
        let srvID = "orb:ed25519:DEMO_PROD_EU_0003"
        let androidID = "orb:ed25519:DEMO_PIXEL_0004"
        let cwd = "/Users/alex/code/acme-api"

        let models = [
            "anthropic/claude-opus-5-5",
            "anthropic/claude-sonnet-4-6",
            "anthropic/claude-haiku-4-5",
            "google/gemini-4-neon",
            "google/gemini-4-argon",
            "google/gemini-3.5-pro",
            "openai-codex/gpt-6.3-astra",
            "openai-codex/gpt-6.1-sol",
            "openai-codex/gpt-5.6-luna",
            "openrouter/qwen3-coder-480b",
            "openrouter/deepseek-r2",
        ]

        let decoder = JSONDecoder()

        let stateJSON = """
        {
          "self": "\(selfID)",
          "up": true,
          "summary": "working · Payments latency spike",
          "commands": [
            {"name": "new", "hint": "fresh session · optional first message", "now": false},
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
              "busy": false,
              "online": true,
              "loaded": true,
              "earlier": true,
              "model": "anthropic/claude-opus-5-5",
              "thinking": "high",
              "levels": ["off", "low", "medium", "high"],
              "context": 0.42,
              "tokens": 54200,
              "context_window": 128000,
              "cost": 1.84,
              "usage": {
                "plan": "Max",
                "at": \(nowMillis - 120_000),
                "windows": [
                  {"name": "5h", "left": 84, "resets": \(nowMillis + 3 * 3_600_000)},
                  {"name": "7d", "left": 91, "resets": \(nowMillis + 4 * 86_400_000)}
                ]
              },
              "models": \(jsonArray(models))
            },
            {
              "id": "demo-tab-2",
              "title": "Payments latency spike",
              "peer": "\(srvID)",
              "where": "prod-eu-1",
              "remote": true,
              "cwd": "/srv/payments",
              "busy": true,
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
                {"id": "p2", "kind": "tool", "verb": "bash", "target": "go test -race ./internal/payments"}
              ],
              "models": \(jsonArray(models))
            },
            {
              "id": "demo-tab-3",
              "title": "Alpine log parser",
              "peer": "\(selfID)",
              "where": "iPhone",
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
              "models": \(jsonArray(models))
            },
            {
              "id": "demo-tab-4",
              "title": "Postgres index migration",
              "peer": "\(macID)",
              "where": "MacBook Pro",
              "remote": true,
              "cwd": "\(cwd)",
              "busy": false,
              "online": true,
              "asleep": true,
              "loaded": true,
              "model": "anthropic/claude-sonnet-4-6",
              "thinking": "medium",
              "levels": ["off", "low", "medium", "high"],
              "context": 0.31,
              "tokens": 39800,
              "context_window": 128000,
              "cost": 0.96,
              "models": \(jsonArray(models))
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
              "asleep": true,
              "loaded": true,
              "model": "anthropic/claude-sonnet-4-6",
              "thinking": "low",
              "levels": ["off", "low", "medium", "high"],
              "context": 0.24,
              "tokens": 31200,
              "context_window": 128000,
              "cost": 0.68,
              "models": \(jsonArray(models))
            },
            {
              "id": "demo-tab-6",
              "title": "Webhook replay worker",
              "peer": "\(srvID)",
              "where": "prod-eu-1",
              "remote": true,
              "cwd": "/srv/worker",
              "busy": false,
              "online": true,
              "asleep": true,
              "loaded": true,
              "model": "google/gemini-4-argon",
              "thinking": "medium",
              "levels": ["low", "medium", "high"],
              "context": 0.53,
              "tokens": 68100,
              "context_window": 128000,
              "cost": 1.15,
              "models": \(jsonArray(models))
            }
          ]
        }
        """

        let homeJSON = """
        {
          "machines": [
            {
              "id": "\(selfID)",
              "name": "iPhone",
              "self": true,
              "connected": true,
              "launch": true,
              "version": "0.34.8",
              "folders": [
                {"cwd": "/workspace", "threads": 4, "modified": \(nowMillis - 4 * 60_000), "live": false}
              ]
            },
            {
              "id": "\(macID)",
              "name": "MacBook Pro",
              "connected": true,
              "launch": true,
              "hue": 1,
              "version": "0.34.8",
              "folders": [
                {"cwd": "\(cwd)", "threads": 18, "modified": \(nowMillis - 60_000), "live": true},
                {"cwd": "/Users/alex/code/web-studio", "threads": 9, "modified": \(nowMillis - 3_600_000), "live": false},
                {"cwd": "/Users/alex/code/infra-k8s", "threads": 6, "modified": \(nowMillis - 12 * 3_600_000), "live": false}
              ]
            },
            {
              "id": "\(srvID)",
              "name": "prod-eu-1",
              "connected": true,
              "launch": true,
              "hue": 2,
              "version": "0.34.8",
              "folders": [
                {"cwd": "/srv/payments", "threads": 11, "modified": \(nowMillis - 20_000), "live": true},
                {"cwd": "/srv/worker", "threads": 7, "modified": \(nowMillis - 4 * 3_600_000), "live": false}
              ]
            },
            {
              "id": "\(androidID)",
              "name": "Pixel 9",
              "connected": true,
              "launch": false,
              "hue": 3,
              "version": "0.34.8"
            }
          ],
          "entries": [
            {"key": "t:\(srvID):s2", "title": "Payments latency spike", "machine": "\(srvID)", "cwd": "/srv/payments", "modified": \(nowMillis - 15_000), "live": true, "open": true, "tab": "demo-tab-2"},
            {"key": "t:\(macID):s1", "title": "Rate limiter refactor", "machine": "\(macID)", "cwd": "\(cwd)", "modified": \(nowMillis - 90_000), "live": false, "open": true, "tab": "demo-tab-1"},
            {"key": "t:\(selfID):s3", "title": "Alpine log parser", "machine": "\(selfID)", "cwd": "/workspace", "modified": \(nowMillis - 8 * 60_000), "live": false, "open": true, "tab": "demo-tab-3"},
            {"key": "t:\(macID):s4", "title": "Postgres index migration", "machine": "\(macID)", "cwd": "\(cwd)", "modified": \(nowMillis - 42 * 60_000), "live": false, "open": true, "tab": "demo-tab-4"},
            {"key": "t:\(macID):s5", "title": "OAuth PKCE rotation", "machine": "\(macID)", "cwd": "/Users/alex/code/web-studio", "modified": \(nowMillis - 2 * 3_600_000), "live": false, "open": true, "tab": "demo-tab-5"},
            {"key": "t:\(srvID):s6", "title": "Webhook replay worker", "machine": "\(srvID)", "cwd": "/srv/worker", "modified": \(nowMillis - 4 * 3_600_000), "live": false, "open": true, "tab": "demo-tab-6"},
            {"key": "t:\(macID):s7", "title": "Design token hairline alignment", "machine": "\(macID)", "cwd": "/Users/alex/code/web-studio", "modified": \(nowMillis - 6 * 3_600_000), "live": false, "open": false},
            {"key": "t:\(srvID):s8", "title": "Nightly backup retention audit", "machine": "\(srvID)", "cwd": "/srv/payments", "modified": \(nowMillis - 9 * 3_600_000), "live": false, "open": false},
            {"key": "t:\(macID):s9", "title": "gRPC deadline propagation in gateway", "machine": "\(macID)", "cwd": "\(cwd)", "modified": \(nowMillis - 18 * 3_600_000), "live": false, "open": false},
            {"key": "t:\(selfID):s10", "title": "Quick jq script for CSV reconciliation", "machine": "\(selfID)", "cwd": "/workspace", "modified": \(nowMillis - 26 * 3_600_000), "live": false, "open": false},
            {"key": "t:\(macID):s11", "title": "Terraform state lock recovery", "machine": "\(macID)", "cwd": "/Users/alex/code/infra-k8s", "modified": \(nowMillis - 34 * 3_600_000), "live": false, "open": false},
            {"key": "t:\(srvID):s12", "title": "Stripe idempotency key deduplication", "machine": "\(srvID)", "cwd": "/srv/payments", "modified": \(nowMillis - 52 * 3_600_000), "live": false, "open": false},
            {"key": "t:\(macID):s13", "title": "SSE reconnect jitter & backoff tuning", "machine": "\(macID)", "cwd": "/Users/alex/code/web-studio", "modified": \(nowMillis - 74 * 3_600_000), "live": false, "open": false}
          ]
        }
        """

        let tab1RowsJSON = """
        [
          {"k": "t1-1", "kind": "you", "text": "Profile @internal/ratelimit/bucket.go under 64 concurrent tenants — p99 jumped above 4 ms during morning traffic spikes.", "entry_id": "e0"},
          {"k": "t1-2", "kind": "run", "what": "2 reads · 1 command", "actions": [
            {"k": "a0", "verb": "read", "target": "internal/ratelimit/bucket.go", "result": "148 ln"},
            {"k": "a1", "verb": "bash", "target": "go test -bench=BenchmarkAllow -cpuprofile=/tmp/cpu.out ./internal/ratelimit", "result": "4.82 ms p99"}
          ]},
          {"k": "t1-3", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "78% of CPU time sits inside "},
            {"t": "sync.Mutex.Lock", "c": true},
            {"t": " in "},
            {"t": "Limiter.Allow()", "c": true},
            {"t": ". Every tenant shares one global map lock, creating a lock convoy once concurrency exceeds 16 goroutines."}
          ]}},
          {"k": "t1-4", "kind": "you", "text": "Replace the global mutex with 64-way sharded buckets and atomic CAS refill. Keep 0 allocs/op on the hot path and verify under -race.", "entry_id": "e1"},
          {"k": "t1-5", "kind": "peer", "exchange": {
            "dir": "out", "scope": "subagent", "who": "parallel · 2 agents", "live": false,
            "children": [
              {"agent": "scout", "prompt": "Audit every Allow() caller across gateway & middleware", "step": "12 callers verified", "state": "done"},
              {"agent": "reviewer", "prompt": "Verify atomic CAS wrap-around & monotonic clock safety", "step": "approved · 0 issues", "state": "done"}
            ]
          }},
          {"k": "t1-6", "kind": "run", "what": "2 edits · 2 commands", "actions": [
            {"k": "a2", "verb": "edit", "target": "internal/ratelimit/bucket.go", "result": "+64 -27"},
            {"k": "a3", "verb": "edit", "target": "internal/ratelimit/bucket_test.go", "result": "+92 -11"},
            {"k": "a4", "verb": "bash", "target": "go test -race -bench=BenchmarkShardAllow -benchmem ./internal/ratelimit", "result": "PASS 0.42s"}
          ]},
          {"k": "t1-7", "kind": "md", "block": {"type": "h", "level": 2, "spans": [{"t": "Sharded lock-free bucket results"}]}},
          {"k": "t1-8", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Replaced the global mutex with "},
            {"t": "64", "c": true},
            {"t": " FNV-hashed shards and an atomic CAS token-refill loop in "},
            {"t": "internal/ratelimit/bucket.go", "c": true},
            {"t": ". Added a randomized burst-refill property test covering monotonic clock skew and 64-goroutine contention."}
          ]}},
          {"k": "t1-9", "kind": "md", "block": {"type": "table", "rows": [
            [[{"t": "Metric", "b": true}], [{"t": "Before", "b": true}], [{"t": "After", "b": true}]],
            [[{"t": "p50 latency"}], [{"t": "410 ns"}], [{"t": "38 ns"}]],
            [[{"t": "p99 (64 goroutines)"}], [{"t": "4.82 ms"}], [{"t": "0.19 ms"}]],
            [[{"t": "Throughput"}], [{"t": "2.1M ops/s"}], [{"t": "26.4M ops/s"}]],
            [[{"t": "Allocations / op"}], [{"t": "2 allocs"}], [{"t": "0 allocs"}]]
          ]}},
          {"k": "t1-10", "kind": "md", "block": {"type": "code", "lang": "go", "text": "func (b *Bucket) tryConsume(now, cost int64) bool {\\n    for {\\n        cur := b.state.Load()\\n        next, ok := refillAndTake(cur, now, cost, b.cap, b.rate)\\n        if !ok { return false }\\n        if b.state.CompareAndSwap(cur, next) { return true }\\n    }\\n}"}},
          {"k": "t1-11", "kind": "you", "text": "How does memory scale at 50k idle tenants? Do we need a background sweeper goroutine?", "entry_id": "e2"},
          {"k": "t1-12", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "No background sweeper needed. Each bucket packs tokens + last-refill timestamp into a single "},
            {"t": "uint64", "c": true},
            {"t": " atomic word (~104 B including map overhead, so "},
            {"t": "~5.2 MiB", "b": true},
            {"t": " for 50k active tenants):"}
          ]}},
          {"k": "t1-13", "kind": "md", "block": {"type": "li", "mark": "·", "spans": [{"t": "Lazy eviction", "b": true}, {"t": ": each shard caps at 2,048 entries and evicts one stale entry (>15 min idle) only on new-tenant insertion."}]}},
          {"k": "t1-14", "kind": "md", "block": {"type": "li", "mark": "·", "spans": [{"t": "Zero idle wakeups", "b": true}, {"t": ": no background ticker goroutines and zero GC scan overhead on the hot path."}]}},
          {"k": "t1-15", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "All "},
            {"t": "42/42", "b": true},
            {"t": " tests pass with "},
            {"t": "-race", "c": true},
            {"t": " — ready to open the PR whenever you want."}
          ]}}
        ]
        """

        let tab2RowsJSON = """
        [
          {"k": "t2-1", "kind": "you", "text": "Trace why EU webhook deliveries spiked from 45 ms to 680 ms at 09:10 UTC and inspect both pgxpool waits and outbound TLS handshakes."},
          {"k": "t2-2", "kind": "peer", "exchange": {
            "dir": "out", "scope": "subagent", "who": "parallel · 2 agents", "live": true,
            "children": [
              {"agent": "scout", "prompt": "Inspect pgxpool acquire durations in logs", "step": "pool_wait p99 = 3.1 ms (clean)", "state": "done"},
              {"agent": "reviewer", "prompt": "Audit outbound HTTP transport pooling", "step": "reading internal/payments/transport.go", "state": "running"}
            ]
          }},
          {"k": "t2-3", "kind": "run", "live": true, "what": "2 commands", "now": "go test -race ./internal/payments", "actions": [
            {"k": "a10", "verb": "grep", "target": "MaxIdleConnsPerHost internal/payments", "result": "0 matches"},
            {"k": "a11", "verb": "bash", "target": "go test -race ./internal/payments", "live": true}
          ]},
          {"k": "t2-4", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Root cause isolated: "},
            {"t": "http.DefaultTransport", "c": true},
            {"t": " leaves "},
            {"t": "MaxIdleConnsPerHost = 2", "c": true},
            {"t": ". During webhook bursts (40+ concurrent deliveries to the same PSP endpoint), 38 connections tore down after each request and renegotiated full TLS 1.3 handshakes."}
          ]}},
          {"k": "t2-5", "kind": "md", "block": {"type": "li", "mark": "·", "spans": [{"t": "Raised "}, {"t": "MaxIdleConnsPerHost", "c": true}, {"t": " to "}, {"t": "64", "c": true}, {"t": " with "}, {"t": "IdleConnTimeout: 90s", "c": true}, {"t": "."}]}},
          {"k": "t2-6", "kind": "md", "block": {"type": "li", "mark": "·", "spans": [{"t": "Added per-endpoint handshake latency histogram so regressions alert immediately."}]}}
        ]
        """

        let tab3RowsJSON = """
        [
          {"k": "t3-1", "kind": "you", "text": "Parse /workspace/access-sample.jsonl locally on this iPhone with jq and show the top 4 slowest endpoints with p95."},
          {"k": "t3-2", "kind": "run", "what": "2 commands", "actions": [
            {"k": "a20", "verb": "bash", "target": "wc -l /workspace/access-sample.jsonl", "result": "12480 ln"},
            {"k": "a21", "verb": "bash", "target": "jq -s 'group_by(.route) | map({route:.[0].route, n:length, p95:(sort_by(.ms)[(length*0.95|floor)].ms)}) | sort_by(-.p95)[:4]' /workspace/access-sample.jsonl", "result": "4 rows"}
          ]},
          {"k": "t3-3", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Analyzed 12,480 log lines locally inside embedded Alpine Linux on iPhone:"}
          ]}},
          {"k": "t3-4", "kind": "md", "block": {"type": "li", "mark": "·", "spans": [{"t": "POST /v1/invoices/export", "c": true}, {"t": " — p95 412 ms (642 req)"}]}},
          {"k": "t3-5", "kind": "md", "block": {"type": "li", "mark": "·", "spans": [{"t": "GET /v1/ledger/search", "c": true}, {"t": " — p95 184 ms (3,190 req)"}]}},
          {"k": "t3-6", "kind": "md", "block": {"type": "li", "mark": "·", "spans": [{"t": "POST /v1/webhooks/replay", "c": true}, {"t": " — p95 96 ms (815 req)"}]}},
          {"k": "t3-7", "kind": "md", "block": {"type": "li", "mark": "·", "spans": [{"t": "GET /v1/tenants/usage", "c": true}, {"t": " — p95 48 ms (5,410 req)"}]}}
        ]
        """

        let tab4RowsJSON = """
        [
          {"k": "t4-1", "kind": "you", "text": "Add a zero-downtime partial index on invoices(org_id, settled_at DESC) WHERE status = 'paid'."},
          {"k": "t4-2", "kind": "run", "what": "1 write · 1 command", "actions": [
            {"k": "a30", "verb": "write", "target": "migrations/0042_invoices_paid_idx.sql", "result": "+14 ln"},
            {"k": "a31", "verb": "bash", "target": "make migrate-check", "result": "PASS"}
          ]},
          {"k": "t4-3", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Added "},
            {"t": "CREATE INDEX CONCURRENTLY", "c": true},
            {"t": " outside the transaction wrapper and verified sequential scan drops to an index-only scan (184 ms → 2.4 ms on 4.2M rows)."}
          ]}}
        ]
        """

        let tab5RowsJSON = """
        [
          {"k": "t5-1", "kind": "you", "text": "Verify OAuth refresh token rotation cancels duplicate concurrent refreshes cleanly."},
          {"k": "t5-2", "kind": "run", "what": "1 edit · 1 command", "actions": [
            {"k": "a40", "verb": "edit", "target": "src/auth/refresh.ts", "result": "+28 -14"},
            {"k": "a41", "verb": "bash", "target": "vitest run src/auth/refresh.test.ts", "result": "18/18 PASS"}
          ]},
          {"k": "t5-3", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Coalesced in-flight refresh promises per account ID and added a 5-second grace window so parallel tabs never invalidate each other's rotated token."}
          ]}}
        ]
        """

        let tab6RowsJSON = """
        [
          {"k": "t6-1", "kind": "you", "text": "Add bounded exponential backoff + dead-letter inspection CLI to the webhook replay worker."},
          {"k": "t6-2", "kind": "run", "what": "2 edits · 1 command", "actions": [
            {"k": "a50", "verb": "edit", "target": "internal/worker/replay.go", "result": "+51 -18"},
            {"k": "a51", "verb": "bash", "target": "go test -race ./internal/worker", "result": "PASS 0.89s"}
          ]},
          {"k": "t6-3", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Wired jittered backoff (2s → 15m cap, max 8 attempts) and "},
            {"t": "worker dlq inspect --limit 20", "c": true},
            {"t": " with safe replay by delivery ID."}
          ]}}
        ]
        """

        let fsListJSON = """
        {
          "path": "\(cwd)",
          "parent": "/Users/alex/code",
          "entries": [
            {"name": "cmd", "dir": true, "size": 0, "mod_time": \(nowMillis - 600_000)},
            {"name": "deploy", "dir": true, "size": 0, "mod_time": \(nowMillis - 12 * 3_600_000)},
            {"name": "docs", "dir": true, "size": 0, "mod_time": \(nowMillis - 5 * 3_600_000)},
            {"name": "internal", "dir": true, "size": 0, "mod_time": \(nowMillis - 60_000)},
            {"name": "migrations", "dir": true, "size": 0, "mod_time": \(nowMillis - 3_600_000)},
            {"name": "pkg", "dir": true, "size": 0, "mod_time": \(nowMillis - 2 * 3_600_000)},
            {"name": "scripts", "dir": true, "size": 0, "mod_time": \(nowMillis - 8 * 3_600_000)},
            {"name": "web-studio", "dir": true, "size": 0, "mod_time": \(nowMillis - 120_000), "git": true},
            {"name": "Dockerfile", "dir": false, "size": 1120, "mod_time": \(nowMillis - 24 * 3_600_000)},
            {"name": "Makefile", "dir": false, "size": 3420, "mod_time": \(nowMillis - 7_200_000)},
            {"name": "README.md", "dir": false, "size": 6840, "mod_time": \(nowMillis - 14_400_000)},
            {"name": "docker-compose.yml", "dir": false, "size": 2180, "mod_time": \(nowMillis - 30 * 3_600_000)},
            {"name": "go.mod", "dir": false, "size": 2482, "mod_time": \(nowMillis - 48 * 3_600_000)},
            {"name": "go.sum", "dir": false, "size": 18420, "mod_time": \(nowMillis - 48 * 3_600_000)}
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
              {"name": "5h", "left": 84, "resets": \(nowMillis + 3 * 3_600_000)},
              {"name": "7d", "left": 91, "resets": \(nowMillis + 4 * 86_400_000)}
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
              {"name": "24h", "left": 78, "resets": \(nowMillis + 11 * 3_600_000)}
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
              {"name": "5h", "left": 67, "resets": \(nowMillis + 2 * 3_600_000)}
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
        {"models":\(jsonArray(models)),"default":"anthropic/claude-opus-5-5","thinking":"high","levels":["off","low","medium","high"]}
        """.utf8))) ?? .zero
        let accounts = (try? decoder.decode([Account].self, from: Data(accountsJSON.utf8))) ?? []
        let fsList = (try? decoder.decode(FsList.self, from: Data(fsListJSON.utf8))) ?? .zero
        let fsFile = (try? decoder.decode(FsFile.self, from: Data(fsFileJSON.utf8))) ?? .zero

        let term = "\u{1B}[1;32malex@macbook\u{1B}[0m \u{1B}[36m~/code/acme-api\u{1B}[0m $ git status -sb\r\n"
            + "## feat/sharded-ratelimit...origin/main\r\n"
            + " M internal/ratelimit/bucket.go\r\n"
            + " M internal/ratelimit/bucket_test.go\r\n"
            + " M cmd/gateway/middleware.go\r\n\r\n"
            + "\u{1B}[1;32malex@macbook\u{1B}[0m \u{1B}[36m~/code/acme-api\u{1B}[0m $ git log --oneline -4\r\n"
            + "\u{1B}[33m8f3a2c1\u{1B}[0m perf(ratelimit): 64-way sharded CAS token buckets\r\n"
            + "\u{1B}[33m4b91e07\u{1B}[0m test(ratelimit): add 64-goroutine burst & clock-skew property tests\r\n"
            + "\u{1B}[33m2e7c4a9\u{1B}[0m fix(payments): raise MaxIdleConnsPerHost to 64 on webhook transport\r\n"
            + "\u{1B}[33m91d0f82\u{1B}[0m feat(migrations): concurrent partial index on settled invoices\r\n\r\n"
            + "\u{1B}[1;32malex@macbook\u{1B}[0m \u{1B}[36m~/code/acme-api\u{1B}[0m $ go test -race -v ./internal/ratelimit\r\n"
            + "=== RUN   TestBucketBurstRefill\r\n"
            + "--- \u{1B}[32mPASS\u{1B}[0m: TestBucketBurstRefill (0.01s)\r\n"
            + "=== RUN   TestShardContention64Goroutines\r\n"
            + "--- \u{1B}[32mPASS\u{1B}[0m: TestShardContention64Goroutines (0.14s)\r\n"
            + "=== RUN   TestLazyEvictionBoundedMemory\r\n"
            + "--- \u{1B}[32mPASS\u{1B}[0m: TestLazyEvictionBoundedMemory (0.08s)\r\n"
            + "\u{1B}[32mPASS\u{1B}[0m\r\n"
            + "ok   acme.dev/api/internal/ratelimit  0.421s\r\n\r\n"
            + "\u{1B}[1;32malex@macbook\u{1B}[0m \u{1B}[36m~/code/acme-api\u{1B}[0m $ go test -bench=BenchmarkShardAllow -benchmem ./internal/ratelimit\r\n"
            + "goos: darwin   goarch: arm64   cpu: Apple M4 Max\r\n"
            + "BenchmarkShardAllow-12   31248910   38.2 ns/op   0 B/op   0 allocs/op\r\n"
            + "\u{1B}[32mPASS\u{1B}[0m\r\n"
            + "ok   acme.dev/api/internal/ratelimit  1.284s\r\n\r\n"
            + "\u{1B}[1;32malex@macbook\u{1B}[0m \u{1B}[36m~/code/acme-api\u{1B}[0m $ "

        return DemoBundle(
            state: state,
            home: home,
            rowsByTab: rowsByTab,
            modelsReply: modelsReply,
            accounts: accounts,
            fsList: fsList,
            fsFile: fsFile,
            terminalOutput: term,
            defaultTabID: "demo-tab-1",
            macPeerID: macID,
            projectCWD: cwd
        )
    }

    private static func jsonArray(_ items: [String]) -> String {
        let escaped = items.map { "\"\($0)\"" }.joined(separator: ",")
        return "[\(escaped)]"
    }
}
