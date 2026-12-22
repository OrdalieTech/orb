package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestDesktopShowcaseScreenshots renders full-height, multi-turn Retina (2880x1800) Desktop
// screenshots from synthetic demo data when ORB_SHOWCASE_SHOT_DIR is set (zero personal data).
func TestDesktopShowcaseScreenshots(t *testing.T) {
	dir := os.Getenv("ORB_SHOWCASE_SHOT_DIR")
	if dir == "" {
		t.Skip("set ORB_SHOWCASE_SHOT_DIR to capture Desktop showcase screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}

	now := time.Now().UnixMilli()
	macID := self
	srvID := "orb:ed25519:DEMO_PROD_EU_0003"
	phoneID := "orb:ed25519:DEMO_IPHONE_0001"
	pixelID := "orb:ed25519:DEMO_PIXEL_0004"
	cwd := "/Users/alex/code/acme-api"

	models := []string{
		"anthropic/claude-opus-5-5",
		"anthropic/claude-sonnet-4-6",
		"google/gemini-4-neon",
		"openai-codex/gpt-6.3-astra",
	}

	tabs := []Tab{
		{
			ID: "demo-1", Title: "Rate limiter refactor", Peer: macID, Where: "MacBook Pro", CWD: cwd,
			Loaded: true, Online: true, Earlier: true, Model: "anthropic/claude-opus-5-5", Thinking: "high",
			Levels: []string{"off", "low", "medium", "high"}, Context: 0.42, Tokens: 54200, Cost: 1.84, Models: models,
			Usage: &Usage{Plan: "Max", At: now - 120_000, Windows: []Window{{Name: "5h", Left: 84, Resets: now + 3*3600_000}}},
		},
		{
			ID: "demo-2", Title: "Payments latency spike", Peer: srvID, Where: "prod-eu-1", Remote: true, CWD: "/srv/payments",
			Loaded: true, Online: true, Busy: true, Model: "google/gemini-4-neon", Thinking: "high",
			Levels: []string{"low", "medium", "high"}, Context: 0.61, Tokens: 78400, Cost: 2.40, Unread: 2, Models: models,
			Processes: []Process{
				{ID: "p1", Kind: "subagent", Verb: "reviewer", Target: "read internal/payments/transport.go", State: "running"},
				{ID: "p2", Kind: "tool", Verb: "bash", Target: "go test -race ./internal/payments", State: "running"},
			},
		},
		{
			ID: "demo-3", Title: "Alpine log parser", Peer: phoneID, Where: "iPhone Duo", Remote: true, CWD: "/workspace",
			Loaded: true, Online: true, Model: "openai-codex/gpt-6.3-astra", Thinking: "medium",
			Context: 0.18, Tokens: 23400, Cost: 0.32, Models: models,
		},
		{
			ID: "demo-4", Title: "Postgres index migration", Peer: macID, Where: "MacBook Pro", CWD: cwd,
			Loaded: true, Online: true, Asleep: true, Model: "anthropic/claude-sonnet-4-6", Thinking: "medium",
			Context: 0.31, Tokens: 39800, Cost: 0.96, Models: models,
		},
		{
			ID: "demo-5", Title: "OAuth PKCE rotation", Peer: macID, Where: "MacBook Pro", CWD: "/Users/alex/code/web-studio",
			Loaded: true, Online: true, Asleep: true, Model: "anthropic/claude-sonnet-4-6", Thinking: "low",
			Context: 0.24, Tokens: 31200, Cost: 0.68, Models: models,
		},
		{
			ID: "demo-6", Title: "Webhook replay worker", Peer: srvID, Where: "prod-eu-1", Remote: true, CWD: "/srv/worker",
			Loaded: true, Online: true, Asleep: true, Model: "google/gemini-4-argon", Thinking: "medium",
			Context: 0.53, Tokens: 68100, Cost: 1.15, Models: models,
		},
	}

	home := Home{
		Machines: []Machine{
			{ID: macID, Name: "MacBook Pro", Self: true, Connected: true, Launch: true, Version: "0.34.8",
				Folders: []Folder{{CWD: cwd, Threads: 18, Modified: now - 60_000, Live: true}, {CWD: "/Users/alex/code/web-studio", Threads: 9, Modified: now - 3600_000}},
				Plans:   map[string]Usage{"anthropic": *tabs[0].Usage}},
			// The Gemini conversation runs on an API key: its composer says what it cost this week.
			{ID: srvID, Name: "prod-eu-1", Connected: true, Launch: true, Hue: 2, Version: "0.34.8",
				Folders: []Folder{{CWD: "/srv/payments", Threads: 11, Modified: now - 20_000, Live: true}},
				Spend:   &Spend{Since: now - 7*24*3600_000, At: now - 60_000, Providers: map[string]float64{"google": 4.21}}},
			{ID: phoneID, Name: "iPhone Duo", Connected: true, Launch: true, Hue: 1, Version: "0.34.8",
				Folders: []Folder{{CWD: "/workspace", Threads: 4, Modified: now - 240_000}}},
			{ID: pixelID, Name: "Pixel 9", Connected: true, Hue: 3, Version: "0.34.8"},
		},
		Entries: []Entry{
			{Key: "t:2", Title: "Payments latency spike", Machine: srvID, CWD: "/srv/payments", Modified: now - 15_000, Live: true, Tab: "demo-2"},
			{Key: "t:1", Title: "Rate limiter refactor", Machine: macID, CWD: cwd, Modified: now - 90_000, Tab: "demo-1"},
			{Key: "t:3", Title: "Alpine log parser", Machine: phoneID, CWD: "/workspace", Modified: now - 8*60_000, Tab: "demo-3"},
			{Key: "t:4", Title: "Postgres index migration", Machine: macID, CWD: cwd, Modified: now - 42*60_000, Tab: "demo-4"},
			{Key: "t:5", Title: "OAuth PKCE rotation", Machine: macID, CWD: "/Users/alex/code/web-studio", Modified: now - 2*3600_000, Tab: "demo-5"},
			{Key: "t:6", Title: "Webhook replay worker", Machine: srvID, CWD: "/srv/worker", Modified: now - 4*3600_000, Tab: "demo-6"},
			{Key: "s:7", Title: "Design token hairline alignment", Machine: macID, CWD: "/Users/alex/code/web-studio", Modified: now - 6*3600_000},
			{Key: "s:8", Title: "Nightly backup retention audit", Machine: srvID, CWD: "/srv/payments", Modified: now - 9*3600_000},
			{Key: "s:9", Title: "Deadline propagation in API gateway", Machine: macID, CWD: cwd, Modified: now - 18*3600_000},
			{Key: "s:10", Title: "Quick jq script for CSV reconciliation", Machine: phoneID, CWD: "/workspace", Modified: now - 26*3600_000},
			{Key: "s:11", Title: "Terraform state lock recovery", Machine: macID, CWD: "/Users/alex/code/infra-k8s", Modified: now - 34*3600_000},
			{Key: "s:12", Title: "Stripe idempotency key deduplication", Machine: srvID, CWD: "/srv/payments", Modified: now - 52*3600_000},
		},
	}

	rows := map[string][]Row{
		"demo-1": {
			{Key: "u1", Kind: "you", Text: "Replace the global mutex in @internal/ratelimit/bucket.go with 64-way sharded CAS buckets, verify under -race, and benchmark 64 concurrent tenants."},
			{Key: "p1", Kind: "peer", Exchange: &Exchange{
				Dir: "out", Scope: "subagent", Who: "2 subagents", Status: "2 done", Live: false,
				Children: []Child{
					{Agent: "scout", Prompt: "Audit every Allow() caller across gateway & middleware", Step: "12 callers verified", State: "completed"},
					{Agent: "reviewer", Prompt: "Verify atomic CAS wrap-around & monotonic clock safety", Step: "approved · 0 issues", State: "completed"},
				},
			}},
			{Key: "r1", Kind: "run", Say: spoken("2 edits · 2 commands"), Actions: []Action{
				{Key: "a1", Verb: "edit", Did: "edited", Target: "internal/ratelimit/bucket.go", Result: "+64 -27"},
				{Key: "a2", Verb: "edit", Did: "edited", Target: "internal/ratelimit/bucket_test.go", Result: "+92 -11"},
				{Key: "a3", Verb: "bash", Did: "ran", Target: "go test -race -bench=BenchmarkShardAllow -benchmem ./internal/ratelimit", Result: "PASS 0.42s"},
			}},
			{Key: "m1", Kind: "md", Block: &Block{Type: "h", Level: 2, Spans: []Span{{Text: "Sharded lock-free bucket results"}}}},
			{Key: "m2", Kind: "md", Block: &Block{Type: "p", Spans: []Span{
				{Text: "Replaced the global mutex with "}, {Text: "64", Code: true},
				{Text: " FNV-hashed shards and an atomic CAS refill loop in "}, {Text: "internal/ratelimit/bucket.go", Code: true},
				{Text: ". Added a randomized burst-refill property test covering monotonic clock skew and 64-goroutine contention."},
			}}},
			{Key: "m3", Kind: "md", Block: &Block{Type: "table", Rows: [][][]Span{
				{{{Text: "Metric", Bold: true}}, {{Text: "Before", Bold: true}}, {{Text: "After", Bold: true}}},
				{{{Text: "p50 latency"}}, {{Text: "410 ns"}}, {{Text: "38 ns"}}},
				{{{Text: "p99 (64 goroutines)"}}, {{Text: "4.82 ms"}}, {{Text: "0.19 ms"}}},
				{{{Text: "Throughput"}}, {{Text: "2.1M ops/s"}}, {{Text: "26.4M ops/s"}}},
				{{{Text: "Allocations / op"}}, {{Text: "2 allocs"}}, {{Text: "0 allocs"}}},
			}}},
			{Key: "m4", Kind: "md", Block: &Block{Type: "code", Lang: "go", Text: "func (b *Bucket) tryConsume(now, n int64) bool {\n    for {\n        cur := b.state.Load()\n        next, ok := refill(cur, now, n, b.cap)\n        if !ok { return false }\n        if b.state.CompareAndSwap(cur, next) { return true }\n    }\n}"}},
			{Key: "u2", Kind: "you", Text: "How does memory scale at 50k idle tenants? Do we need a background sweeper goroutine?"},
			{Key: "m5", Kind: "md", Block: &Block{Type: "p", Spans: []Span{
				{Text: "No background sweeper needed. Each bucket packs tokens + timestamp into one "}, {Text: "uint64", Code: true},
				{Text: " atomic word (~5.2 MiB at 50k tenants), with lazy eviction on insert and "}, {Text: "42/42", Bold: true},
				{Text: " tests passing under "}, {Text: "-race", Code: true}, {Text: "."},
			}}},
		},
		"demo-2": {
			{Key: "t2-1", Kind: "you", Text: "Trace why EU webhook deliveries spiked to 680 ms at 09:10 UTC."},
			{Key: "t2-2", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Isolated MaxIdleConnsPerHost=2 causing fresh TLS 1.3 handshakes during 40-way webhook bursts. Raised to 64; p99 dropped to 34 ms."}}}},
		},
		"demo-3": {
			{Key: "t3-1", Kind: "you", Text: "Parse /workspace/access-sample.jsonl locally on iPhone with jq."},
			{Key: "t3-2", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "POST /v1/invoices/export p95 412 ms, GET /v1/ledger/search 184 ms, POST /v1/webhooks/replay 96 ms."}}}},
		},
		"demo-4": {
			{Key: "t4-1", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Added CREATE INDEX CONCURRENTLY on invoices(org_id, settled_at DESC) WHERE status = 'paid' (184 ms -> 2.4 ms)."}}}},
		},
		"demo-5": {
			{Key: "t5-1", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Coalesced concurrent OAuth PKCE refresh promises per account ID with a 5s grace window; 18/18 Vitest pass."}}}},
		},
		"demo-6": {
			{Key: "t6-1", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Wired jittered exponential backoff (2s -> 15m cap, max 8 attempts) and worker dlq inspect --limit 20."}}}},
		},
	}

	o := testOrb(State{Self: macID, Up: true, Summary: "working · Payments latency spike", Tabs: tabs}, home, rows)
	a := testApp(t, o)
	a.syncTabs()

	tt := ui.NewTester(a.view, 1440, 900)
	tt.SetScale(2)

	// 1. Dark full-height Chat
	a.overview = false
	a.selectWorkspace(0, true)
	tt.SetDark(true)
	a.bump()
	frames(tt, o)
	savePNG(t, filepath.Join(dir, "desktop-dark-chat.png"), tt.Image())

	// 2. Light full-height Chat
	tt.SetDark(false)
	a.bump()
	frames(tt, o)
	savePNG(t, filepath.Join(dir, "desktop-light-chat.png"), tt.Image())

	// 3. Dark Overview Grid
	tt.SetDark(true)
	a.overview = true
	a.bump()
	frames(tt, o)
	savePNG(t, filepath.Join(dir, "desktop-dark-overview.png"), tt.Image())

	// 4. Dark Home
	a.overview = false
	a.showHome(false)
	a.bump()
	frames(tt, o)
	savePNG(t, filepath.Join(dir, "desktop-dark-home.png"), tt.Image())
}
