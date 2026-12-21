package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// demoSeries is a deterministic output trace (characters a second per ten seconds), as the
// prototype's: flat after a share when the conversation waits, zero after it when it stopped.
func demoSeries(n, seed int, mode string) []int {
	s := seed*9301 + 49297
	rnd := func() float64 { s = (s*9301 + 49297) % 233280; return float64(s) / 233280 }
	v := 0.4
	out := make([]int, n)
	stop := 0.25 + float64(seed%5)*0.1 // where a stopped conversation went quiet
	for i := range n {
		v += (rnd() - 0.5) * 0.35
		v = max(0.06, min(0.95, v))
		y := v
		if mode == "flat" && float64(i) > float64(n)*0.55 {
			y = 0.02
		}
		out[i] = max(1, int(y*180))
		if mode == "stop" && float64(i) > float64(n)*stop {
			out[i] = 0
		}
	}
	return out
}

func ms(v int64) *int64 { return &v }

// redesignDemo is the prototype's synthetic data: no real user data.
func redesignDemo(now time.Time, chatLive bool) (State, Home, map[string][]Row) {
	at := now.Truncate(10 * time.Second).UnixMilli()
	nowMS := now.UnixMilli()
	mac, prod, phone := "orb:ed25519:DEMO_MACBOOK_0001", "orb:ed25519:DEMO_PROD_EU_0002", "orb:ed25519:DEMO_IPHONE_0003"
	models := listed("anthropic/claude-opus-5-5", "anthropic/claude-sonnet-5", "openai-codex/gpt-6")
	levels := []string{"off", "low", "medium", "high", "xhigh"}
	usage := &Usage{Plan: "max", At: nowMS - 2*60_000, Windows: []Window{
		{Name: "5h", Left: 42, Resets: nowMS + (3*60+42)*60_000, Span: 5 * 3600_000},
		{Name: "7d", Left: 77, Resets: nowMS + 4*24*3600_000 + 7*3600_000, Span: 7 * 24 * 3600_000},
	}}
	tab := func(id, title, peer, where, cwd string) Tab {
		return Tab{ID: id, Title: title, Peer: peer, Where: where, Remote: peer != self, CWD: cwd, Loaded: true, Online: true,
			Model: "anthropic/claude-opus-5-5", Thinking: "high", Levels: levels, Models: models, ContextWindow: 200_000, Usage: usage}
	}
	rate := tab("rate", "Rate limiter refactor", mac, "MacBook Pro", "/Users/alex/code/acme-api")
	rate.Context, rate.Tokens, rate.Cost = 0.42, 84_000, 1.84
	rate.Trace = &Trace{At: at, CPS: demoSeries(60, 13, "stop")}
	pay := tab("pay", "Payments latency spike", prod, "prod-eu-1", "/srv/payments")
	pay.Busy, pay.Since, pay.Context, pay.Cost = true, nowMS-(12*60+40)*1000, 0.61, 2.40
	pay.Trace = &Trace{At: at, CPS: demoSeries(60, 3, "")}
	csm := tab("csm", "CSM", self, "", "/home/alex/orb-main")
	csm.Busy, csm.Since, csm.Context, csm.Cost = true, nowMS-(4*60+2)*1000, 0.18, 0.31
	csm.Trace = &Trace{At: at, CPS: demoSeries(60, 7, "")}
	pg := tab("pg", "Postgres index migration", mac, "MacBook Pro", "/Users/alex/code/acme-api")
	pg.Context, pg.Cost = 0.31, 0.96
	pg.Trace = &Trace{At: at, CPS: demoSeries(60, 11, "flat")}
	pg.Ask = &Ask{ID: "q1", Title: "Run the migration on staging now?",
		Message: "CREATE INDEX CONCURRENTLY invoices_paid_idx ON invoices (paid_at) WHERE status = 'paid'; about 4.2M rows, no table lock.",
		Choices: []string{"Run it on staging", "Show me the plan first", "Not now"}, Free: true}
	alp := tab("alp", "Alpine log parser", phone, "iPhone", "/workspace")
	alp.Context, alp.Cost = 0.18, 0.32
	alp.Trace = &Trace{At: at, CPS: demoSeries(60, 4, "stop")}
	pen := tab("pen", "Update Penpot on lab-3", self, "", "/home/alex/ops")
	pen.Context, pen.Cost = 0.27, 0.58
	pen.Trace = &Trace{At: at, CPS: demoSeries(60, 21, "stop")}
	// A chat-gateway bot's conversation: the view serves no bot identity, so it reads as any other.
	cos := tab("cos", "Chief of staff", self, "", "/home/alex/personal")
	cos.Busy, cos.Streaming, cos.Since, cos.Context, cos.Cost = true, true, nowMS-4_000, 0.12, 0.08
	cos.Trace = &Trace{At: at, CPS: demoSeries(60, 9, "")}

	if chatLive {
		rate.Busy, rate.Since = true, nowMS-58_000
		rate.Trace = &Trace{At: at, CPS: demoSeries(60, 5, "")}
	}
	state := State{Self: self, Up: true, Tabs: []Tab{rate, pay, csm, pg, alp, pen, cos}}

	entry := func(key, title, machine, where, folder, state string, hue int, modified int64, tab string) Entry {
		return Entry{Key: key, Title: title, Machine: machine, Where: where, Folder: folder, State: state, Hue: hue, Modified: modified, Tab: tab}
	}
	rateState := "done"
	if chatLive {
		rateState = "working"
	}
	entries := []Entry{
		entry("t:cos", "Chief of staff", self, "this computer", "personal", "working", 0, nowMS-4_000, "cos"),
		entry("t:pg", "Postgres index migration", mac, "MacBook Pro", "acme-api", "asking", 1, nowMS-20_000, "pg"),
		entry("t:pay", "Payments latency spike", prod, "prod-eu-1", "payments", "working", 2, nowMS-30_000, "pay"),
		entry("t:csm", "CSM", self, "this computer", "orb-main", "working", 0, nowMS-50_000, "csm"),
		entry("t:rate", "Rate limiter refactor", mac, "MacBook Pro", "acme-api", rateState, 1, nowMS-12*60_000, "rate"),
		entry("t:pen", "Update Penpot on lab-3", self, "this computer", "ops", "done", 0, nowMS-62*60_000, "pen"),
		entry("t:alp", "Alpine log parser", phone, "iPhone", "workspace", "failed", 3, nowMS-2*3600_000-60_000, "alp"),
		entry("t:dta", "Design token alignment", mac, "MacBook Pro", "orb-main", "idle", 1, nowMS-26*3600_000, ""),
	}
	entries[0].Detail, entries[0].Since, entries[0].Live = "writing", cos.Since, true
	entries[1].Detail = "Run the migration on staging now?"
	entries[5].From = &Origin{Key: "t:cos", Who: "mac · Better-orb"} // another agent started it
	entries[1].Asks = true
	entries[2].Detail, entries[2].Since, entries[2].Live = "go test -race ./internal/payments", pay.Since, true
	entries[3].Detail, entries[3].Since, entries[3].Live = "reading 4 files in platforms/desktop", csm.Since, true
	entries[4].Detail = "p99 4.82 ms → 0.19 ms, 42 tests pass under -race"
	entries[5].Detail = "Penpot stopped, OpenPencil Cloud serving design.ordalie.tech"
	entries[6].Detail = "jq exited 5 on a malformed line at 12,480"
	if chatLive {
		entries[4].Detail, entries[4].Since, entries[4].Live = "go test -race ./internal/gateway", rate.Since, true
		entries[4].Modified = nowMS - 5_000
		entries[1], entries[2], entries[3], entries[4] = entries[4], entries[1], entries[2], entries[3]
	}
	// Older conversations, stored, so the list runs past the window under every kind of date label.
	day := int64(24 * 3600_000)
	for _, old := range []struct {
		title, machine, where, folder string
		hue                           int
		days                          int64
	}{
		{"Flaky checkout e2e", mac, "MacBook Pro", "acme-web", 1, 3},
		{"Terraform state drift", prod, "prod-eu-1", "infra", 2, 5},
		{"Release notes for 0.35", self, "this computer", "orb-main", 0, 6},
		{"Webhook retry backoff", mac, "MacBook Pro", "acme-api", 1, 9},
		{"Sentry noise triage", self, "this computer", "ops", 0, 14},
		{"Postgres vacuum tuning", prod, "prod-eu-1", "payments", 2, 21},
		{"Onboarding copy pass", phone, "iPhone", "workspace", 3, 27},
		{"Grafana alert rules", self, "this computer", "ops", 0, 40},
		{"S3 lifecycle policy", prod, "prod-eu-1", "infra", 2, 52},
		{"Parser spike in Rust", mac, "MacBook Pro", "scratch", 1, 71},
		{"Kubernetes 1.31 upgrade", prod, "prod-eu-1", "infra", 2, 400},
	} {
		entries = append(entries, entry("t:old-"+old.folder+old.title[:4], old.title, old.machine, old.where, old.folder, "idle", old.hue, nowMS-old.days*day, ""))
	}
	// One answer finished out of sight: its row says so, from the view's count.
	entries[5].Unread = 1
	// The view serves its loaded conversations in the history's order, activity.
	byID := map[string]Tab{}
	for _, t := range state.Tabs {
		byID[t.ID] = t
	}
	state.Tabs = state.Tabs[:0]
	for _, e := range entries {
		if t, ok := byID[e.Tab]; ok {
			t.Unread = e.Unread
			state.Tabs = append(state.Tabs, t)
		}
	}
	home := Home{
		Machines: []Machine{
			{ID: self, Name: "lab-3", Self: true, Connected: true, Launch: true, Version: "0.35.1",
				Folders: []Folder{{CWD: "/home/alex/orb-main", Threads: 12}, {CWD: "/home/alex/ops", Threads: 4}}},
			{ID: mac, Name: "MacBook Pro", Connected: true, Launch: true, Hue: 1, Version: "0.35.1",
				Folders: []Folder{{CWD: "/Users/alex/code/acme-api", Threads: 18, Live: true}}},
			{ID: prod, Name: "prod-eu-1", Connected: true, Launch: true, Hue: 2, Version: "0.35.1"},
			{ID: phone, Name: "iPhone", Connected: true, Launch: true, Hue: 3, Version: "0.35.1"},
		},
		Entries: entries,
	}
	// The rows are as the view serves them: each run in place between pieces of prose, its sentence
	// of finished steps, its last test run's counts and its timed steps added up.
	cell := func(t string) []Span { return []Span{{Text: t}} }
	rateRows := []Row{
		{Key: "u1", Kind: "you", Text: "Make the token bucket lock-free under 64 goroutines and keep p99 under 0.5 ms."},
		{Key: "r1", Kind: "run", Say: []Span{{Text: "Read 3 files, edited "}, {Text: "bucket.go", Code: true}, {Text: ", ran tests twice"}},
			Passed: 42, MS: 11_400, Actions: []Action{
				{Key: "a1", Verb: "read", Did: "read", Target: "internal/ratelimit/bucket.go", Result: "148 ln", MS: ms(200)},
				{Key: "a2", Verb: "read", Did: "read", Target: "internal/ratelimit/refill.go", Result: "61 ln", MS: ms(150)},
				{Key: "a3", Verb: "read", Did: "read", Target: "internal/ratelimit/bucket_test.go", Result: "212 ln", MS: ms(250)},
				{Key: "a4", Verb: "edit", Did: "edited", Target: "internal/ratelimit/bucket.go", Result: "+38 -12", MS: ms(1400)},
				{Key: "a5", Verb: "bash", Did: "ran", Target: "go test ./internal/ratelimit", Result: "ok acme-api/internal/ratelimit 1.2s", MS: ms(4300)},
				{Key: "a6", Verb: "bash", Did: "ran", Target: "go test -race -v ./internal/ratelimit", Result: "96 ln", MS: ms(5100)},
			}},
		{Key: "m1", Kind: "md", Block: &Block{Type: "p", Spans: []Span{
			{Text: "Packed the token count and the last refill into one atomic word, so "}, {Text: "tryConsume", Code: true},
			{Text: " is a single compare-and-swap loop with no mutex. Under 64 goroutines p99 went from 4.82 ms to 0.19 ms, with zero allocations per call."},
		}}},
		{Key: "r2", Kind: "run", Say: []Span{{Text: "Read "}, {Text: "bucket_bench_test.go", Code: true}, {Text: ", edited "}, {Text: "bucket_bench_test.go", Code: true}, {Text: ", ran the benchmark"}},
			MS: 6_100, Actions: []Action{
				{Key: "c1", Verb: "read", Did: "read", Target: "internal/ratelimit/bucket_bench_test.go", Result: "64 ln", MS: ms(600)},
				{Key: "c2", Verb: "edit", Did: "edited", Target: "internal/ratelimit/bucket_bench_test.go", Result: "+18 -2", MS: ms(1400)},
				{Key: "c3", Verb: "bash", Did: "ran", Target: "go test -run '^$' -bench . -benchmem ./internal/ratelimit", Result: "12 ln", MS: ms(4100)},
			}},
		{Key: "m2", Kind: "md", Block: &Block{Type: "table", Rows: [][][]Span{
			{cell(""), cell("before"), cell("after")},
			{cell("p99, 64 goroutines"), cell("4.82 ms"), cell("0.19 ms")},
			{cell("throughput"), cell("2.1M ops/s"), cell("26.4M ops/s")},
			{cell("allocations per op"), cell("2"), cell("0")},
		}}},
		{Key: "m3", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Want me to wire the same bucket into the gateway middleware?"}}}},
	}
	if chatLive {
		// Live, the line says what is done, its list under it the command under way.
		rateRows = append(rateRows,
			Row{Key: "u2", Kind: "you", Text: "Yes, and benchmark it with 64 tenants."},
			Row{Key: "r3", Kind: "run", Live: true, Say: []Span{{Text: "Read 3 files, edited 2 files"}}, Now: "go test -race ./internal/gateway", Actions: []Action{
				{Key: "b1", Verb: "read", Did: "read", Target: "internal/gateway/middleware.go", Result: "182 ln", MS: ms(300)},
				{Key: "b2", Verb: "read", Did: "read", Target: "internal/gateway/tenant.go", Result: "77 ln", MS: ms(200)},
				{Key: "b3", Verb: "read", Did: "read", Target: "internal/ratelimit/bucket.go", Result: "148 ln", MS: ms(200)},
				{Key: "b4", Verb: "edit", Did: "edited", Target: "internal/gateway/middleware.go", Result: "+21 -4", MS: ms(1100)},
				{Key: "b5", Verb: "edit", Did: "edited", Target: "internal/gateway/tenant.go", Result: "+9 -2", MS: ms(800)},
				{Key: "b6", Verb: "bash", Did: "ran", Target: "go test -race ./internal/gateway", Live: true, Started: nowMS - 42_000},
			}},
		)
	}
	li := func(lead, rest string) Row {
		return Row{Key: "li:" + lead, Kind: "md", Block: &Block{Type: "li", Mark: "•", Spans: []Span{{Text: lead, Bold: true}, {Text: " " + rest}}}}
	}
	cosRows := []Row{
		{Key: "y1", Kind: "you", Text: "Remind me of my coding rules before I start the Folio sprint."},
		{Key: "s1", Kind: "run", Say: []Span{{Text: "Read 2 files"}}, MS: 800, Actions: []Action{
			{Key: "n1", Verb: "read", Did: "read", Target: "notes/coding-rules.md", Result: "24 ln", MS: ms(500)},
			{Key: "n2", Verb: "read", Did: "read", Target: "notes/folio-sprint.md", Result: "38 ln", MS: ms(300)},
		}},
		{Key: "w1", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Here are the rules you set for yourself."}}}},
		{Key: "w2", Kind: "md", Block: &Block{Type: "h", Level: 3, Spans: []Span{{Text: "Coding methodology"}}}},
		li("Minimal code:", "nothing grows without a reason, no complexity for later."),
		li("Fix at the source:", "no workaround unless it's an emergency."),
		li("One paradigm:", "reuse the low-level pieces instead of keeping two in parallel."),
		{Key: "li:merge", Kind: "md", Block: &Block{Type: "li", Mark: "•", Spans: []Span{{Text: "Strict merges:", Bold: true}, {Text: " no force-push, nothing merges until "}, {Text: "make check", Code: true}, {Text: " and every review comment are green."}}}},
		{Key: "y2", Kind: "you", Text: "What's on my plate today?"},
	}
	// Penpot's conversation was started by Chief of staff: the request came in from it, and the
	// answer went back.
	penRows := []Row{
		{Key: "e1", Kind: "peer", Exchange: &Exchange{Dir: "in", Scope: "peer", Who: "Chief of staff", Peer: self, Session: "cos",
			Text: "Stop Penpot on lab-3 and serve design.ordalie.tech from OpenPencil Cloud.", Status: "asked"}},
		{Key: "e2", Kind: "run", Say: []Span{{Text: "Ran "}, {Text: "docker compose", Code: true}, {Text: " twice, edited "}, {Text: "Caddyfile", Code: true}}, MS: 9_200, Actions: []Action{
			{Key: "p1", Verb: "bash", Did: "ran", Target: "docker compose -p penpot stop", Result: "6 stopped", MS: ms(4100)},
			{Key: "p2", Verb: "edit", Did: "edited", Target: "/etc/caddy/Caddyfile", Result: "+3 -3", MS: ms(600)},
			{Key: "p3", Verb: "bash", Did: "ran", Target: "systemctl reload caddy", Result: "ok", MS: ms(4500)},
		}},
		{Key: "e3", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Penpot is stopped with its volumes kept, and design.ordalie.tech now points at OpenPencil Cloud."}}}},
		{Key: "e4", Kind: "peer", Exchange: &Exchange{Dir: "out", Scope: "peer", Who: "Chief of staff", Peer: self, Session: "cos",
			Text: "Penpot stopped, OpenPencil Cloud serving design.ordalie.tech", Status: "replied"}},
	}
	rows := map[string][]Row{
		"rate": rateRows,
		"cos":  cosRows,
		"pen":  penRows,
		"pg": {
			{Key: "p1", Kind: "you", Text: "Add a partial index for paid invoices and migrate staging."},
			{Key: "p2", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "The migration is ready: one concurrent index build, no lock on invoices."}}}},
		},
	}
	return state, home, rows
}

// demoModels are the models the Settings and model panel shots list.
var demoModels = []Model{
	{ID: "claude-sessions/fable", Name: "Claude Fable 5.2", Score: 62},
	{ID: "claude-sessions/opus", Name: "Claude Opus 5.6"},
	{ID: "claude-sessions/sonnet", Name: "Claude Sonnet 5.6"},
	{ID: "claude-sessions/haiku", Name: "Claude Haiku 5.5", Score: 34},
	{ID: "claude-sessions/claude-opus-5-5", Name: "Claude Opus 5.5", Score: 55, Older: true},
	{ID: "claude-sessions/claude-opus-4-8", Name: "Claude Opus 4.8", Older: true},
	{ID: "openai-codex/gpt-6.3-astra", Name: "GPT-6.3 Astra", Score: 61},
	{ID: "openai-codex/gpt-6.2-sol", Name: "GPT-6.2 Sol", Score: 54},
	{ID: "openai-codex/gpt-6-luna", Name: "GPT-6 Luna", Score: 24, Older: true},
	{ID: "google/gemini-4-neon", Name: "Gemini 4 Neon", Score: 59},
	{ID: "google/gemini-2.5-pro", Name: "Gemini 2.5 Pro", Older: true},
}

// demoAccounts are the accounts the shots sign in with, each provider's windows used.
func demoAccounts() []Account {
	now := time.Now().UnixMilli()
	h, d := int64(3600_000), int64(24*3600_000)
	return []Account{
		{Provider: "anthropic", ProviderName: "Anthropic (Claude)", ID: "a1", Name: "alex@acme.dev", Active: true, Plan: "max",
			Windows: []Window{{Name: "5h", Left: 58, Span: 5 * h}, {Name: "7d", Left: 77, Span: 7 * d}}},
		{Provider: "anthropic", ProviderName: "Anthropic (Claude)", ID: "a2", Name: "alex@personal.dev", Plan: "pro",
			Windows: []Window{{Name: "5h", Left: 88, Resets: now + h + 5*60_000, Span: 5 * h}, {Name: "7d", Left: 60, Resets: now + 4*d + 9*h, Span: 7 * d}}},
		{Provider: "openai-codex", ProviderName: "OpenAI Codex (ChatGPT)", ID: "o1", Name: "alex@acme.dev", Active: true, Plan: "pro",
			Windows: []Window{{Name: "5h", Left: 33, Resets: now + 2*h + 18*60_000, Span: 5 * h}, {Name: "7d", Left: 69, Resets: now + 5*d + 2*h, Span: 7 * d}}},
		{Provider: "google", ProviderName: "Google (Gemini)", ID: "g1", Name: "alex@acme.dev", Active: true, Plan: "AI Pro",
			Windows: []Window{{Name: "5h", Left: 22, Resets: now + 3*h, Span: 5 * h}}},
		// An API key reports no plan windows: its row says so.
		{Provider: "mistral", ProviderName: "Mistral", ID: "m1", Name: "alex.martin-delacroix@acme-research.example", Active: true},
	}
}

// demoSettings fills what Settings reads on this computer: providers and accounts, plugins, and
// MCP servers, one waiting for a sign-in.
func demoSettings(a *app) {
	*a.providerPage(self) = providerPage{loaded: true, accounts: demoAccounts(), providers: []Provider{
		{ID: "anthropic", Name: "Anthropic", Ready: true, Holds: "Claude Max account", Models: 3, Methods: []Method{{Auth: "oauth", Account: true}, {Auth: "api_key"}}},
		{ID: "openai-codex", Name: "OpenAI Codex", Ready: true, Holds: "ChatGPT Pro account", Models: 2, Methods: []Method{{Auth: "oauth", Account: true}}},
		{ID: "google", Name: "Google", Ready: true, Holds: "API key", Models: 1, Methods: []Method{{Auth: "api_key"}}},
		{ID: "github-copilot", Name: "GitHub Copilot", Methods: []Method{{Auth: "oauth", Account: true}}},
		{ID: "mistral", Name: "Mistral", Methods: []Method{{Auth: "api_key"}}},
		{ID: "openrouter", Name: "OpenRouter", Methods: []Method{{Auth: "api_key"}}},
	}}
	var plugins []Plugin
	for i, name := range []string{"memory", "files", "web", "browser", "mail", "wake", "subagents", "todo", "sandbox", "voice", "secrets", "spread", "notes", "calendar", "image", "pdf", "maps"} {
		plugins = append(plugins, Plugin{Name: name, On: i < 14})
	}
	pluginPages[self] = &pluginPage{loaded: true, list: plugins}
	*a.mcpPage(self) = mcpPage{loaded: true, servers: []MCPServer{
		{Name: "linear", Transport: "http", URL: "https://mcp.linear.app/mcp", Enabled: true, OAuth: true, SignedIn: true, Synced: true},
		{Name: "figma", Transport: "http", URL: "https://mcp.figma.com/mcp", Enabled: true, OAuth: true},
	}}
}

// longRunRows are a conversation whose run took 36 steps, as the long-run shot shows it.
func longRunRows() []Row {
	verbs := []struct {
		verb, did, target, result string
		took                      int64
	}{
		{"read", "read", "internal/auth/refresh.ts", "120 ln", 140},
		{"edit", "edited", "src/auth/refresh.ts", "+6 -2", 900},
		{"bash", "ran", "vitest run src/auth", "18 passed", 3100},
	}
	var actions []Action
	var total int64
	for i := range 36 {
		v := verbs[i%3]
		d := v.took + int64(i*37%400)
		total += d
		actions = append(actions, Action{Key: fmt.Sprintf("l%d", i), Verb: v.verb, Did: v.did, Target: v.target, Result: v.result, MS: ms(d)})
	}
	return []Row{
		{Key: "lu", Kind: "you", Text: "Make sure OAuth refresh token rotation cancels duplicate concurrent refreshes cleanly."},
		{Key: "long", Kind: "run", Say: []Span{{Text: "Read 12 files, edited 12 files, ran tests 12 times"}}, Passed: 18, MS: total, Actions: actions},
		{Key: "lm", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Coalesced in-flight refreshes per account, 18 of 18 tests pass. Parallel tabs no longer invalidate each other's rotated token."}}}},
	}
}

// TestRedesignScreenshots captures the redesigned desktop app at 1440x900, Retina, when
// ORB_SHOWCASE_SHOT_DIR is set: conversation, the running run's live step list (its step has
// overrun, so its timeline climbs), waiting on background work, a subagent running, messages
// queued, scrolled up with something new below, a bot conversation, overview with its activity field, new (and
// new with ⇥ on the model stop), usage, question and settings in both themes, and the
// conversation with one finished step list opened in dark.
func TestRedesignScreenshots(t *testing.T) {
	dir := os.Getenv("ORB_SHOWCASE_SHOT_DIR")
	if dir == "" {
		t.Skip("set ORB_SHOWCASE_SHOT_DIR to capture the redesign screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	macKeys = true
	t.Cleanup(func() { macKeys = runtime.GOOS == "darwin" })
	now := time.Now()
	both := []string{"dark", "light"}
	for _, shot := range []struct {
		scene  string
		themes []string
	}{{"conversation", both}, {"conversation-steps", []string{"dark"}}, {"conversation-running", both}, {"conversation-long", []string{"dark"}}, {"bot", both}, {"overview", both}, {"new", both}, {"new-focus", both}, {"usage", both}, {"question", both}, {"settings-general", both}, {"settings-providers", []string{"light"}}, {"model-panel", both},
		{"sidebar-dates", both}, {"search", both}, {"search-filtered", both}, {"image-zoom", both}, {"relations", both},
		{"waiting", both}, {"subagent", both}, {"queued", both}, {"jump", both}} {
		for _, theme := range shot.themes {
			savePNG(t, filepath.Join(dir, shot.scene+"-"+theme+".png"), shootScene(t, shot.scene, theme, now, 1440, 900, 2))
		}
	}
}

// shootScene draws one scene of the demo, w by h at scale, as the screenshots show it: the scene's
// state set up, laid out, and left to settle.
func shootScene(t *testing.T, scene, theme string, now time.Time, w, h, scale float32) image.Image {
	t.Helper()
	state, home, rows := redesignDemo(now, scene == "conversation" || scene == "conversation-steps" || scene == "conversation-running" || scene == "subagent" || scene == "queued")
	o := testOrb(state, home, rows)
	a := testApp(t, o)
	a.navMode = "sidebar"
	a.onboardDismissed = true
	a.syncTabs()
	show := func(id string) {
		for i, ws := range a.workspaces {
			if ws.root != nil && ws.root.tab == id {
				a.selectWorkspace(i, false)
			}
		}
	}
	switch scene {
	case "conversation":
		show("rate")
	case "conversation-steps":
		show("rate")
		a.expanded["rate\x00r2"] = true
	case "conversation-running":
		// The test run has gone 42 s against a median of 0.3 s: its segment has climbed.
		show("rate")
	case "conversation-long":
		// A long run opened: its timeline shows the last 10 steps after a dashed run-in, its
		// list every step.
		o.rows["rate"] = longRunRows()
		show("rate")
		a.expanded["rate\x00long"] = true
	case "bot":
		show("cos")
	case "overview":
		show("rate")
		a.overview = true
		a.overviewSel = 1
	case "new", "new-focus":
		mac := "orb:ed25519:DEMO_MACBOOK_0001"
		a.defaults[mac] = &Tab{Peer: mac, Where: "MacBook Pro", Loaded: true, Model: "anthropic/claude-opus-5-5", Thinking: "high",
			Levels: []string{"off", "low", "medium", "high", "xhigh"}, Models: listed("anthropic/claude-opus-5-5")}
		a.showHome(true)
		a.aimHome(mac, "/Users/alex/code/acme-api")
		delete(a.reading, mac) // the test Orb answers no models: keep the demo default
		a.drafts[""] = "Profile the gateway under 64 tenants"
		if scene == "new-focus" {
			a.routeKeyed, a.routeStop = true, 2 // ⇥ twice: the model stop has the keys
		}
	case "usage", "usage-accounts", "usage-unread":
		show("rate")
		a.openUsage()
		// The test Orb answers nothing: Usage reads the demo's accounts on the conversation's device.
		time.Sleep(50 * time.Millisecond)
		drain(o)
		read := time.Now().UnixMilli() - 2*60_000
		if scene == "usage-unread" {
			// Before the first reading: the rows say so.
			read = 0
			for i := range o.state.Tabs {
				if u := o.state.Tabs[i].Usage; u != nil {
					u.At = 0
				}
			}
		}
		*a.providerPage("orb:ed25519:DEMO_MACBOOK_0001") = providerPage{loaded: true, accounts: demoAccounts(), read: read}
	case "question":
		show("pg")
	case "relations":
		show("pen")
	case "jump":
		o.rows["rate"] = longAnswer(30)
		show("rate")
	case "waiting", "subagent", "queued":
		show("rate")
		rate, at := o.tab("rate"), now.UnixMilli()
		switch scene {
		case "waiting":
			rate.Busy, rate.Waiting, rate.Since = true, true, at-90_000
			rate.Processes = []Process{
				{ID: "act:jobs:1", Kind: "job", Verb: "job", Target: "docker compose build gateway", Detail: "layer 7 of 12", State: "running", Started: at - 74_000},
				{ID: "act:jobs:2", Kind: "job", Verb: "job", Target: "gh run watch 4821", State: "running", Started: at - 61_000},
			}
		case "subagent":
			rate.Processes = []Process{
				{ID: "act:agents:0", Kind: "subagent", Verb: "scout", Target: "find every caller of tryConsume", State: "completed", Started: at - 50_000},
				{ID: "act:agents:1", Kind: "subagent", Verb: "reviewer", Target: "check the refill maths for overflow", Detail: "reading refill.go", State: "running", Started: at - 31_000},
				{ID: "tool:b6", Kind: "tool", Verb: "running", Target: "go test -race ./internal/gateway", State: "running", Started: at - 42_000},
			}
		case "queued":
			rate.Queued = []Queued{{Text: "Use 128 tenants instead", Steer: true}, {Text: "Then add it to the changelog"}}
		}
	case "sidebar-dates", "search", "search-filtered":
		show("rate")
		if scene != "sidebar-dates" {
			mac := "orb:ed25519:DEMO_MACBOOK_0001"
			a.recordRecentFile(mac, "/Users/alex/code/acme-api/internal/ratelimit/bucket.go")
			a.recordRecentFile(mac, "/Users/alex/code/acme-api/docs/rate-limiter.md")
			a.openPalette()
		}
	case "image-zoom":
		// The picture is the app's own Overview, drawn as a screenshot is.
		s2, h2, r2 := redesignDemo(now, false)
		o2 := testOrb(s2, h2, r2)
		a2 := testApp(t, o2)
		a2.navMode, a2.onboardDismissed, a2.overview = "sidebar", true, true
		a2.syncTabs()
		inner := ui.NewTesterWith(a2.view, 1440, 900, ui.TesterOptions{Now: now, Dark: theme == "dark"})
		inner.SetScale(2)
		frames(inner, o2)
		inner.Advance(800 * time.Millisecond)
		inner.Frame()
		a.pics["shot:2048"] = ui.NewBitmap(inner.Image())
		show("rate")
		a.viewing, a.viewRefs, a.viewLabels = [2]string{"shot", "rate"}, []string{"shot"}, []string{"overview.png"}
	case "files":
		show("rate")
		mac := "orb:ed25519:DEMO_MACBOOK_0001"
		file := "/Users/alex/code/acme-api/internal/ratelimit/bucket.go"
		id := fileTabID(mac, file)
		a.ensurePaneMaps()
		a.files[id] = &filePaneState{machine: mac, path: file, name: filepath.Base(file), content: demoCode, savedContent: demoCode, modTime: 1, zoom: 1}
		a.show(id)
	case "settings-general", "settings-providers", "settings-usage", "settings-mitosis", "settings-plugins", "settings-mcp", "settings-shortcuts":
		show("rate")
		// The test Orb answers nothing: Settings reads the demo's providers, plugins and servers.
		a.fresh = &Tab{Peer: self, Loaded: true, Model: "claude-sessions/opus", Thinking: "high", Models: demoModels, Levels: []string{"off", "low", "medium", "high"}}
		a.defaults[self] = a.fresh
		demoSettings(a)
		a.settings()
		if sec := strings.TrimPrefix(scene, "settings-"); sec != "general" {
			a.openSection(sec)
		}
		// Opening rereads them; the test Orb answers nothing, and its refusals land first.
		time.Sleep(50 * time.Millisecond)
		drain(o)
		demoSettings(a)
	case "model-panel":
		for i := range o.state.Tabs {
			if o.state.Tabs[i].ID == "rate" {
				o.state.Tabs[i].Models, o.state.Tabs[i].Model = demoModels, "claude-sessions/opus"
				o.state.Tabs[i].Levels = []string{"off", "low", "medium", "high"}
			}
		}
		show("rate") // the panel opens once the composer's chip is laid out, below
	}
	tt := ui.NewTesterWith(a.view, w, h, ui.TesterOptions{Now: now, Dark: theme == "dark"})
	tt.SetScale(scale)
	a.bump()
	frames(tt, o)
	if scene == "model-panel" {
		mac := "orb:ed25519:DEMO_MACBOOK_0001"
		a.chooseModel(o.tab("rate"), true)
		drain(o)
		delete(a.reading, mac) // the test Orb answers no default: keep the demo's
		a.defaults[mac] = &Tab{Peer: mac, Loaded: true, Model: "claude-sessions/opus", Thinking: "high", Models: demoModels}
		a.accountsOf, a.accounts = mac, demoAccounts()
		a.bump()
		frames(tt, o)
	}
	switch scene {
	case "jump":
		// Scrolled up from the end: the round key in the corner jumps back to the latest.
		for range 4 {
			tt.Scroll(ui.Point{X: w * 0.6, Y: h / 2}, 0, -400)
		}
		tt.MoveTo(ui.Point{X: w - 8, Y: 8})
		frames(tt, o)
		o.rows["rate"] = append(o.rows["rate"], Row{Key: "new", Kind: "you", Text: "And the changelog?"})
		o.rowRevision("rate").Set(1)
		a.bumpData()
		frames(tt, o)
	case "usage-accounts", "usage-unread":
		// Down to the other accounts, the pointer then resting where it hovers nothing.
		tt.Scroll(ui.Point{X: w - 200, Y: h / 2}, 0, 3000)
		tt.MoveTo(ui.Point{X: w - 8, Y: 8})
		frames(tt, o)
	case "search-filtered":
		tt.Type("rate")
		frames(tt, o)
	case "sidebar-dates":
		// Scrolled partway, the list fades both ways.
		tt.Scroll(ui.Point{X: 200, Y: 500}, 0, 260)
		tt.MoveTo(ui.Point{X: 900, Y: 450})
		frames(tt, o)
	case "image-zoom":
		// 2.5× about the activity field, as a double click there zooms.
		z := &a.viewZoom
		t0 := z.target()
		z.show(zoomAbout(t0, 2.5, t0.x+z.fw*0.62, t0.y+z.fh*0.2, z.vw, z.vh, z.fw, z.fh), false, now)
		a.bump()
		frames(tt, o)
	}
	if scene == "conversation-long" {
		for range 40 {
			tt.Scroll(ui.Point{X: 900, Y: 400}, 0, -2000) // up to the run's timeline
		}
		tt.MoveTo(ui.Point{X: 230, Y: 650}) // the pointer rests on the sidebar's empty foot, hovering nothing
		frames(tt, o)
	}
	tt.Advance(800 * time.Millisecond)
	drain(o)
	tt.Frame()
	return tt.Image()
}

// demoMarkdown and demoCode are the files the editor shots show: synthetic, as the rest of the demo.
const demoMarkdown = "# Rate limiter\n\nOne atomic word holds the token count and the last refill, so `tryConsume` is a single\ncompare-and-swap loop with no mutex.\n\n## Numbers under 64 goroutines\n\n- p99 went from 4.82 ms to 0.19 ms\n- zero allocations per call\n- throughput 26.4M ops/s\n\n## Next\n\n- [x] benchmark the bucket alone\n- [ ] wire it into the gateway middleware\n  - one bucket per tenant\n  - refill on read, never on a timer\n\n```go\nok := bucket.tryConsume(1)\n```\n"

const demoCode = "package ratelimit\n\nimport (\n\t\"sync/atomic\"\n\t\"time\"\n)\n\n// Bucket packs the tokens left and the last refill into one word, so taking a token is a\n// single compare-and-swap.\ntype Bucket struct {\n\tstate atomic.Uint64\n\trate  uint32 // tokens a second\n\tburst uint32\n}\n\nfunc (b *Bucket) tryConsume(n uint32) bool {\n\tfor {\n\t\told := b.state.Load()\n\t\ttokens, at := unpack(old)\n\t\ttokens = refill(tokens, at, b.rate, b.burst)\n\t\tif tokens < n {\n\t\t\treturn false\n\t\t}\n\t\tif b.state.CompareAndSwap(old, pack(tokens-n, now())) {\n\t\t\treturn true\n\t\t}\n\t}\n}\n\nfunc now() uint32 { return uint32(time.Now().UnixMilli()) }\n"

// TestFilesScreenshots captures the file editor at 1440x900, Retina, when ORB_SHOWCASE_SHOT_DIR
// is set: a new draft with its first line typed and the name it suggests, a Markdown file in dark,
// a Go file, and a file changed elsewhere.
func TestFilesScreenshots(t *testing.T) {
	dir := os.Getenv("ORB_SHOWCASE_SHOT_DIR")
	if dir == "" {
		t.Skip("set ORB_SHOWCASE_SHOT_DIR to capture the file editor screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	macKeys = true
	t.Cleanup(func() { macKeys = runtime.GOOS == "darwin" })
	now := time.Now()
	mac := "orb:ed25519:DEMO_MACBOOK_0001"
	open := func(a *app, file, text string, conflict bool) {
		id := fileTabID(mac, file)
		a.ensurePaneMaps()
		a.files[id] = &filePaneState{machine: mac, path: file, name: filepath.Base(file), content: text, savedContent: text, modTime: 1, zoom: 1, conflict: conflict}
		a.show(id)
	}
	for _, shot := range []struct{ scene, theme string }{
		{"files-new", "light"}, {"files-edit-markdown", "dark"}, {"files-edit-code", "light"}, {"files-conflict", "light"},
	} {
		state, home, rows := redesignDemo(now, false)
		o := testOrb(state, home, rows)
		a := testApp(t, o)
		a.navMode = "sidebar"
		a.onboardDismissed = true
		a.syncTabs()
		tt := ui.NewTesterWith(a.view, 1440, 900, ui.TesterOptions{Now: now, Dark: shot.theme == "dark"})
		tt.SetScale(2)
		frames(tt, o)
		switch shot.scene {
		case "files-new":
			a.newDraft(mac, "/Users/alex/code/acme-api/docs", "", "")
			a.bump()
			frames(tt, o)
			tt.Type("# Rate limiter notes\n\nOne atomic word holds the tokens and the last refill, so taking one is a")
		case "files-edit-markdown":
			open(a, "/Users/alex/code/acme-api/docs/rate-limiter.md", demoMarkdown, false)
		case "files-edit-code":
			open(a, "/Users/alex/code/acme-api/internal/ratelimit/bucket.go", demoCode, false)
		case "files-conflict":
			open(a, "/Users/alex/code/acme-api/docs/rate-limiter.md", demoMarkdown, true)
		}
		a.bump()
		frames(tt, o)
		if st := a.files[a.tab]; st != nil && st.ed != nil && shot.scene != "files-new" {
			// The caret rests in the text, where it was left.
			at := strings.Index(st.text(), "gateway")
			if at < 0 {
				at = strings.Index(st.text(), "tokens < n") + len("tokens < n")
			}
			st.ed.Select(at, at)
			st.ed.Refresh()
		}
		tt.Advance(200 * time.Millisecond) // the caret's blink shows it
		drain(o)
		tt.Frame()
		savePNG(t, filepath.Join(dir, shot.scene+"-"+shot.theme+".png"), tt.Image())
	}
}

// sizes are the window sizes every screen is checked at (docs/DESIGN.md, Layout).
var sizes = [][2]float32{{640, 480}, {800, 600}, {1024, 700}, {1280, 800}, {1440, 900}, {1920, 1080}, {2560, 1440}}

// TestSizesContactSheets draws every screen at every size in light, when ORB_SIZES_DIR is set: one
// PNG per screen and size, and a contact sheet per screen with its sizes side by side.
func TestSizesContactSheets(t *testing.T) {
	dir := os.Getenv("ORB_SIZES_DIR")
	if dir == "" {
		t.Skip("set ORB_SIZES_DIR to draw every screen at every size")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	macKeys = true
	t.Cleanup(func() { macKeys = runtime.GOOS == "darwin" })
	now := time.Now()
	screens := []string{"conversation", "conversation-running", "new", "overview", "usage", "search", "search-filtered", "model-panel", "files", "question", "image-zoom",
		"settings-general", "settings-providers", "settings-usage", "settings-mitosis", "settings-plugins", "settings-mcp", "settings-shortcuts"}
	if only := os.Getenv("ORB_SIZES_ONLY"); only != "" {
		screens = strings.Split(only, ",")
	}
	for _, scene := range screens {
		var shots []image.Image
		width, height := 0, 0
		for _, sz := range sizes {
			img := shootScene(t, scene, "light", now, sz[0], sz[1], 1)
			savePNG(t, filepath.Join(dir, fmt.Sprintf("%s-%dx%d.png", scene, int(sz[0]), int(sz[1]))), img)
			shots = append(shots, img)
			width += img.Bounds().Dx() + 40
			height = max(height, img.Bounds().Dy())
		}
		sheet := image.NewRGBA(image.Rect(0, 0, width+40, height+80))
		draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.RGBA{0x9a, 0x9a, 0x97, 0xff}), image.Point{}, draw.Src)
		x := 40
		for _, img := range shots {
			draw.Draw(sheet, img.Bounds().Add(image.Point{x, 40}), img, img.Bounds().Min, draw.Src)
			x += img.Bounds().Dx() + 40
		}
		savePNG(t, filepath.Join(dir, scene+"-sheet.png"), sheet)
	}
}
