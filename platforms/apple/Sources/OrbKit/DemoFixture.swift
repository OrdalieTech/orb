import Foundation

/// Curated synthetic dataset for automated App Store & documentation screenshots (`--demo <scene>`).
/// Contains zero personal or client data and decodes through the exact same `OrbKit` wire models
/// used at runtime, so screenshots stay faithful across future releases.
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
            "google/gemini-4-neon",
            "google/gemini-4-argon",
            "openai-codex/gpt-6.3-astra",
            "openai-codex/gpt-6.1-sol",
        ]

        let decoder = JSONDecoder()

        let stateJSON = """
        {
          "self": "\(selfID)",
          "up": true,
          "summary": "working · Payments latency spike",
          "commands": [
            {"name": "new", "hint": "fresh session", "now": false},
            {"name": "compact", "hint": "summarize to free context", "now": false},
            {"name": "model", "hint": "model and reasoning", "now": true}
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
              "model": "anthropic/claude-opus-5-5",
              "thinking": "high",
              "levels": ["off", "low", "medium", "high"],
              "context": 0.42,
              "tokens": 54000,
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
              "tokens": 78200,
              "context_window": 128000,
              "cost": 2.40,
              "unread": 1,
              "processes": [
                {"id": "p1", "kind": "tool", "verb": "bash", "target": "go test -race ./internal/payments"}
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
                {"cwd": "/workspace", "threads": 3, "modified": \(nowMillis - 4 * 60_000), "live": false}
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
                {"cwd": "\(cwd)", "threads": 14, "modified": \(nowMillis - 60_000), "live": true},
                {"cwd": "/Users/alex/code/web-studio", "threads": 6, "modified": \(nowMillis - 3_600_000), "live": false}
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
                {"cwd": "/srv/payments", "threads": 8, "modified": \(nowMillis - 20_000), "live": true}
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
            {"key": "t:\(macID):s5", "title": "OAuth PKCE rotation cleanup", "machine": "\(macID)", "cwd": "\(cwd)", "modified": \(nowMillis - 3 * 3_600_000), "live": false, "open": false},
            {"key": "t:\(srvID):s6", "title": "Nightly backup retention audit", "machine": "\(srvID)", "cwd": "/srv/payments", "modified": \(nowMillis - 6 * 3_600_000), "live": false, "open": false},
            {"key": "t:\(macID):s7", "title": "Design token hairline alignment", "machine": "\(macID)", "cwd": "/Users/alex/code/web-studio", "modified": \(nowMillis - 26 * 3_600_000), "live": false, "open": false}
          ]
        }
        """

        let tab1RowsJSON = """
        [
          {"k": "t1-1", "kind": "you", "text": "Replace the global mutex in @internal/ratelimit/bucket.go with lock-free per-tenant buckets and benchmark p99 under 64 goroutines.", "entry_id": "e1"},
          {"k": "t1-2", "kind": "run", "what": "2 edits · 2 commands", "actions": [
            {"k": "a1", "verb": "read", "target": "internal/ratelimit/bucket.go", "result": "148 ln"},
            {"k": "a2", "verb": "edit", "target": "internal/ratelimit/bucket.go", "result": "+48 -19"},
            {"k": "a3", "verb": "bash", "target": "go test -race -bench=. ./internal/ratelimit", "result": "PASS 0.42s"}
          ]},
          {"k": "t1-3", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Sharded the token buckets into "},
            {"t": "64", "c": true},
            {"t": " striped maps with atomic CAS refill in "},
            {"t": "internal/ratelimit/bucket.go", "c": true},
            {"t": ". Zero race warnings under "},
            {"t": "go test -race", "c": true},
            {"t": "."}
          ]}},
          {"k": "t1-4", "kind": "md", "block": {"type": "table", "rows": [
            [[{"t": "Metric", "b": true}], [{"t": "Before", "b": true}], [{"t": "After", "b": true}]],
            [[{"t": "p50 latency"}], [{"t": "410 ns"}], [{"t": "38 ns"}]],
            [[{"t": "p99 (64 goroutines)"}], [{"t": "4.82 ms"}], [{"t": "0.19 ms"}]],
            [[{"t": "Allocations / op"}], [{"t": "2 allocs"}], [{"t": "0 allocs"}]]
          ]}},
          {"k": "t1-5", "kind": "md", "block": {"type": "code", "lang": "go", "text": "func (s *Shard) Allow(tenant string, now int64) bool {\\n    b := s.loadOrCreate(tenant)\\n    return b.tryConsume(now, 1)\\n}"}},
          {"k": "t1-6", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Ready to merge — p99 dropped "},
            {"t": "25×", "b": true},
            {"t": " with zero heap allocations on the hot path."}
          ]}}
        ]
        """

        let tab2RowsJSON = """
        [
          {"k": "t2-1", "kind": "you", "text": "Trace why EU webhook retries spiked at 09:10 UTC and run two parallel checks on connection pool & TLS handshakes."},
          {"k": "t2-2", "kind": "peer", "exchange": {
            "dir": "out", "scope": "subagent", "who": "parallel · 2 agents", "live": true,
            "children": [
              {"agent": "scout", "prompt": "Inspect pgxpool wait durations", "step": "grep pool_wait_ms", "state": "done"},
              {"agent": "reviewer", "prompt": "Check outbound TLS keep-alive", "step": "read transport.go", "state": "running"}
            ]
          }},
          {"k": "t2-3", "kind": "run", "live": true, "what": "1 command", "now": "go test -race ./internal/payments", "actions": [
            {"k": "a10", "verb": "bash", "target": "go test -race ./internal/payments", "live": true}
          ]},
          {"k": "t2-4", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Found it: "},
            {"t": "MaxIdleConnsPerHost", "c": true},
            {"t": " defaulted to 2 on the webhook client, forcing fresh TLS handshakes during bursts."}
          ]}}
        ]
        """

        let tab3RowsJSON = """
        [
          {"k": "t3-1", "kind": "you", "text": "Parse the local latency sample in /workspace with jq and print the top 3 slow routes."},
          {"k": "t3-2", "kind": "run", "what": "1 command", "actions": [
            {"k": "a20", "verb": "bash", "target": "jq -r 'sort_by(-.ms)[:3] | .[] | \"\\(.route) \\(.ms)ms\"' /workspace/sample.json", "result": "3 ln"}
          ]},
          {"k": "t3-3", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Ran locally inside embedded Alpine Linux on iPhone:"}
          ]}},
          {"k": "t3-4", "kind": "md", "block": {"type": "li", "mark": "·", "spans": [{"t": "POST /v1/invoices/export", "c": true}, {"t": " — 412 ms"}]}},
          {"k": "t3-5", "kind": "md", "block": {"type": "li", "mark": "·", "spans": [{"t": "GET /v1/ledger/search", "c": true}, {"t": " — 184 ms"}]}},
          {"k": "t3-6", "kind": "md", "block": {"type": "li", "mark": "·", "spans": [{"t": "POST /v1/webhooks/replay", "c": true}, {"t": " — 96 ms"}]}}
        ]
        """

        let tab4RowsJSON = """
        [
          {"k": "t4-1", "kind": "you", "text": "Add a concurrent partial index on invoices(org_id, settled_at) WHERE status = 'paid'."},
          {"k": "t4-2", "kind": "md", "block": {"type": "p", "spans": [
            {"t": "Created migration "},
            {"t": "0042_invoices_paid_idx.sql", "c": true},
            {"t": " with "},
            {"t": "CREATE INDEX CONCURRENTLY", "c": true},
            {"t": " so zero writes block during deploy."}
          ]}}
        ]
        """

        let fsListJSON = """
        {
          "path": "\(cwd)",
          "parent": "/Users/alex/code",
          "entries": [
            {"name": "cmd", "dir": true, "size": 0, "mod_time": \(nowMillis - 600_000)},
            {"name": "internal", "dir": true, "size": 0, "mod_time": \(nowMillis - 60_000)},
            {"name": "migrations", "dir": true, "size": 0, "mod_time": \(nowMillis - 3_600_000)},
            {"name": "orb-ios", "dir": true, "size": 0, "mod_time": \(nowMillis - 120_000), "git": true},
            {"name": "go.mod", "dir": false, "size": 1482, "mod_time": \(nowMillis - 86_400_000)},
            {"name": "Makefile", "dir": false, "size": 2190, "mod_time": \(nowMillis - 7_200_000)},
            {"name": "README.md", "dir": false, "size": 4810, "mod_time": \(nowMillis - 14_400_000)}
          ]
        }
        """

        let fsFileJSON = """
        {
          "path": "\(cwd)/internal/ratelimit/bucket.go",
          "name": "bucket.go",
          "size": 1240,
          "mod_time": \(nowMillis - 60_000),
          "binary": false,
          "mime": "text/plain",
          "content": "package ratelimit\\n\\nimport \\"sync/atomic\\"\\n\\ntype Bucket struct {\\n\\ttokens atomic.Int64\\n\\tlast   atomic.Int64\\n}\\n"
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
        ]
        let modelsReply = (try? decoder.decode(ModelsReply.self, from: Data("""
        {"models":\(jsonArray(models)),"default":"anthropic/claude-opus-5-5","thinking":"high","levels":["off","low","medium","high"]}
        """.utf8))) ?? .zero
        let accounts = (try? decoder.decode([Account].self, from: Data(accountsJSON.utf8))) ?? []
        let fsList = (try? decoder.decode(FsList.self, from: Data(fsListJSON.utf8))) ?? .zero
        let fsFile = (try? decoder.decode(FsFile.self, from: Data(fsFileJSON.utf8))) ?? .zero

        let term = "\u{1B}[1;32malex@macbook\u{1B}[0m \u{1B}[36m~/code/acme-api\u{1B}[0m $ git status -sb\r\n"
            + "## main...origin/main\r\n"
            + " M internal/ratelimit/bucket.go\r\n"
            + " M internal/ratelimit/bucket_test.go\r\n\r\n"
            + "\u{1B}[1;32malex@macbook\u{1B}[0m \u{1B}[36m~/code/acme-api\u{1B}[0m $ go test -race -bench=. ./internal/ratelimit\r\n"
            + "BenchmarkShardAllow-12   31248910   38.2 ns/op   0 B/op   0 allocs/op\r\n"
            + "\u{1B}[32mPASS\u{1B}[0m\r\n"
            + "ok   acme.dev/api/internal/ratelimit  0.421s\r\n\r\n"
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
