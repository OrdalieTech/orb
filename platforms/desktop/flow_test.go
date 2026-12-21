package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestAWholeConversation uses the app as a person would, through one conversation: it sends,
// watches the answer stream and the tools run, queues and steers mid-run, sees the answer land
// and the run wait on background work, scrolls up and comes back by the new message chip, loads
// earlier messages, opens Usage, Settings and search, and narrows and widens the window. With
// ORB_FLOW_DIR set it saves what each step shows.
func TestAWholeConversation(t *testing.T) {
	dir := os.Getenv("ORB_FLOW_DIR")
	now := time.Now()
	nowMS := now.UnixMilli()
	var rows []Row
	for i := range 6 {
		rows = append(rows,
			Row{Key: fmt.Sprintf("h-u%d", i), Kind: "you", Text: fmt.Sprintf("Earlier question %d about the gateway", i)},
			Row{Key: fmt.Sprintf("h-m%d", i), Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: fmt.Sprintf("Earlier answer %d: the gateway's limiter keeps one bucket per tenant and refills on read.", i)}}}},
		)
	}
	usage := &Usage{Plan: "max", At: nowMS - 60_000, Windows: []Window{{Name: "5h", Left: 55, Resets: nowMS + 2*3600_000, Span: 5 * 3600_000}, {Name: "7d", Left: 80, Span: 7 * 24 * 3600_000}}}
	tab := Tab{ID: "g", Title: "Gateway rate limits", Peer: self, CWD: "/home/me/acme-api", Loaded: true, Earlier: true,
		Model: "anthropic/claude-opus-5-5", Thinking: "high", Levels: []string{"off", "low", "medium", "high"}, Models: []string{"anthropic/claude-opus-5-5"},
		Context: 0.34, ContextWindow: 200_000, Tokens: 68_000, Cost: 0.42, Usage: usage}
	entries := []Entry{{Key: "t:g", Tab: "g", Title: tab.Title, Machine: self, Folder: "acme-api", Modified: nowMS - 60_000}}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(1), Entries: entries}, map[string][]Row{"g": rows})
	sent := sentLines(t, o)
	a := testApp(t, o)
	a.navMode, a.onboardDismissed = "sidebar", true
	a.syncTabs()
	a.show("g")
	tt := ui.NewTesterWith(a.view, 1280, 800, ui.TesterOptions{Now: now})
	frames(tt, o)
	step := 0
	shot := func(what string) {
		t.Helper()
		step++
		if dir != "" {
			savePNG(t, filepath.Join(dir, fmt.Sprintf("%02d-%s.png", step, what)), tt.Image())
		}
	}
	update := func(change func(t *Tab)) {
		change(&o.state.Tabs[0])
		o.rowRevision("g").Set(o.rowRevision("g").Peek() + 1)
		a.bumpData()
		frames(tt, o)
	}
	did := func(do string) []string {
		var out []string
		for _, m := range sent() {
			if m["do"] == do {
				out = append(out, fmt.Sprint(m["text"]))
			}
		}
		return out
	}
	must := func(what string, ok bool) {
		t.Helper()
		if !ok {
			shot("failed")
			t.Fatalf("%s: %q", what, tt.Texts())
		}
	}
	shot("start")

	// 1. Send.
	must("focus the composer", tt.Focus("Message, or / for commands") == nil)
	tt.Type("Make the gateway's limiter lock-free and benchmark it with 64 tenants.")
	tt.Key(0, ui.KeyEnter)
	must("send", slices.Contains(did("send"), "Make the gateway's limiter lock-free and benchmark it with 64 tenants."))
	o.rows["g"] = append(o.rows["g"], Row{Key: "u1", Kind: "you", Text: "Make the gateway's limiter lock-free and benchmark it with 64 tenants."})
	update(func(t *Tab) { t.Busy, t.Since = true, nowMS })
	must("thinking", tt.HasExactText("thinking"))
	shot("thinking")

	// 2. Tools: a read, then two at once.
	update(func(t *Tab) {
		t.Processes = []Process{{ID: "t1", Kind: "tool", Verb: "reading", Target: "internal/gateway/limiter.go", State: "running", Started: nowMS}}
	})
	must("reading", tt.HasExactText("reading internal/gateway/limiter.go"))
	o.rows["g"] = append(o.rows["g"], Row{Key: "r1", Kind: "run", Live: true, Say: spoken("Read limiter.go"), Actions: []Action{
		{Key: "a1", Verb: "read", Did: "read", Target: "internal/gateway/limiter.go", Result: "212 ln", MS: ms(300)},
		{Key: "a2", Verb: "edit", Did: "edited", Target: "internal/gateway/limiter.go", Live: true, Started: nowMS},
		{Key: "a3", Verb: "bash", Did: "ran", Target: "go vet ./internal/gateway", Live: true, Started: nowMS},
	}})
	update(func(t *Tab) {
		t.Processes = []Process{
			{ID: "a2", Kind: "tool", Verb: "editing", Target: "internal/gateway/limiter.go", State: "running", Started: nowMS},
			{ID: "a3", Kind: "tool", Verb: "running", Target: "go vet ./internal/gateway", State: "running", Started: nowMS},
		}
	})
	must("two tools: the newest and +1", tt.HasExactText("running go vet ./internal/gateway") && tt.HasExactText("+1"))
	must("parallel tools alone keep the list folded", !tt.HasExactText("editing"))
	shot("two-tools")

	// 3. A long run: a benchmark job in the background and a scout.
	update(func(t *Tab) {
		t.Processes = []Process{
			{ID: "j1", Kind: "job", Verb: "job", Target: "go test -bench . -benchtime 30s ./internal/gateway", Detail: "BenchmarkLimiter/64-tenants", State: "running", Started: nowMS - 40_000},
			{ID: "s1", Kind: "subagent", Verb: "scout", Target: "find every caller of the old limiter", Detail: "reading internal/api/routes.go", State: "running", Started: nowMS - 20_000},
			{ID: "a4", Kind: "tool", Verb: "running", Target: "go build ./...", State: "running", Started: nowMS},
		}
	})
	must("the process list shows by itself", tt.HasExactText("find every caller of the old limiter") && tt.HasExactText("running go build ./..."))
	shot("long-run")

	// 4. Queue a follow-up and steer.
	must("focus while running", tt.Focus("Steer the run, or ⌘⏎ to queue for its end") == nil)
	tt.Type("Then open a PR with the numbers.")
	tt.Key(cmd, ui.KeyEnter)
	tt.Type("Use 128 tenants for the benchmark instead.")
	tt.Key(0, ui.KeyEnter)
	must("queued and steered", slices.Contains(did("send"), "Then open a PR with the numbers.") && slices.Contains(did("steer"), "Use 128 tenants for the benchmark instead."))
	update(func(t *Tab) {
		t.Queued = []Queued{{Text: "Then open a PR with the numbers."}, {Text: "Use 128 tenants for the benchmark instead.", Steer: true}}
	})
	must("queued rows", tt.HasExactText("Then open a PR with the numbers.") && tt.HasExactText("steering"))
	shot("queued")

	// 5. The steer lands, the answer streams.
	o.rows["g"] = append(o.rows["g"], Row{Key: "u2", Kind: "you", Text: "Use 128 tenants for the benchmark instead."})
	var answer []Row
	for i := range 14 {
		answer = append(answer, Row{Key: fmt.Sprintf("m1.%d", i), Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: fmt.Sprintf("Part %d of the answer: the bucket packs tokens and the last refill in one word, so taking one is a single compare-and-swap, and under 128 tenants p99 stays under half a millisecond.", i)}}}})
	}
	o.rows["g"] = append(o.rows["g"], answer...)
	update(func(t *Tab) {
		t.Streaming = true
		t.Queued = t.Queued[:1]
		t.Processes = t.Processes[:2]
	})
	must("writing", tt.HasExactText("writing"))
	shot("streaming")

	// 6. Scroll up while it writes, then it answers and waits on the benchmark: the chip.
	for range 6 {
		tt.Scroll(ui.Point{X: 800, Y: 400}, 0, -600)
	}
	frames(tt, o)
	shot("scrolled-up")
	update(func(t *Tab) {
		t.Streaming, t.Waiting = false, true
		t.Processes = t.Processes[:1]
	})
	must("waiting", tt.HasExactText("waiting on go test -bench . -benchtime 30s ./internal/gateway") || tt.HasExactText("↓ New message"))
	shot("answered-waiting")
	if tt.HasExactText("↓ New message") {
		must("the chip opens the answer", tt.Click("New message") == nil)
		frames(tt, o)
		must("the chip goes once seen", !tt.HasExactText("↓ New message"))
	}
	must("waiting pill", tt.HasExactText("待機"))
	shot("read-the-answer")

	// Sent while scrolled up, a message brings the log to its end, where it lands.
	for range 10 {
		tt.Scroll(ui.Point{X: 800, Y: 400}, 0, -800)
	}
	frames(tt, o)
	must("focus while waiting", tt.Focus("Steer the run, or ⌘⏎ to queue for its end") == nil)
	tt.Type("Also note the allocations.")
	tt.Key(0, ui.KeyEnter)
	o.rows["g"] = append(o.rows["g"], Row{Key: "u-s", Kind: "you", Text: "Also note the allocations."})
	update(func(*Tab) {})
	sentRow, shown := tt.Find("Also note the allocations.")
	must(fmt.Sprintf("the message sent is on screen (%+v)", sentRow), shown && sentRow.Y > 0 && sentRow.Y+sentRow.H < 800)
	shot("sent-while-scrolled-up")

	// 7. The run ends; the queued message lands.
	o.rows["g"] = append(o.rows["g"], Row{Key: "u3", Kind: "you", Text: "Then open a PR with the numbers."})
	update(func(t *Tab) { t.Busy, t.Waiting, t.Processes, t.Queued = false, false, nil, nil })
	must("no pill at rest", !tt.HasExactText("待機") && !tt.HasExactText("作業中"))
	shot("at-rest")

	// 8. Load earlier messages.
	for range 40 {
		tt.Scroll(ui.Point{X: 800, Y: 400}, 0, -2000)
	}
	frames(tt, o)
	must("earlier messages", tt.Click("earlier messages") == nil)
	frames(tt, o)
	before, _ := tt.Find("Earlier question 0 about the gateway")
	var older []Row
	for i := range 4 {
		older = append(older, Row{Key: fmt.Sprintf("o-u%d", i), Kind: "you", Text: fmt.Sprintf("Older question %d", i)}, Row{Key: fmt.Sprintf("o-m%d", i), Kind: "md", Block: &Block{Type: "code", Lang: "go", Text: "bucket.tryConsume(1)"}})
	}
	o.rows["g"] = append(older, o.rows["g"]...)
	update(func(t *Tab) { t.Earlier = false })
	after, _ := tt.Find("Earlier question 0 about the gateway")
	must(fmt.Sprintf("the row on screen held (%v to %v)", before.Y, after.Y), before.Y == after.Y)
	shot("earlier")

	// 9. Usage, Settings, search.
	must("usage", tt.Click("Claude Max · plan windows") == nil)
	tt.Frame()
	must("usage at once", a.usageOpen && tt.HasExactText("Usage"))
	frames(tt, o)
	shot("usage")
	a.openUsage()
	frames(tt, o)
	tt.Key(cmd, ui.KeyComma)
	frames(tt, o)
	must("settings", a.settingsOpen())
	shot("settings")
	tt.Key(0, ui.KeyEscape)
	frames(tt, o)
	tt.Key(cmd, ui.KeyK)
	tt.Type("gateway")
	frames(tt, o)
	must("search finds the conversation", tt.HasExactText("Gateway rate limits"))
	shot("search")
	tt.Key(0, ui.KeyEscape)
	frames(tt, o)

	// 10. Narrow and wide.
	for _, sz := range [][2]float32{{640, 480}, {2560, 1440}} {
		tt.Resize(sz[0], sz[1])
		a.bump()
		frames(tt, o)
		send, ok := tt.Find("Send  ⏎ · new line  ⇧⏎")
		if !ok {
			send, ok = tt.Find("Message, or / for commands")
		}
		must(fmt.Sprintf("%v: the composer fits", sz), ok && send.X+send.W <= sz[0])
		for _, txt := range tt.Texts() {
			if strings.HasPrefix(txt, "Gateway rate limits") {
				r, _ := tt.Find(txt)
				must(fmt.Sprintf("%v: the title fits", sz), r.X+r.W <= sz[0])
			}
		}
		shot(fmt.Sprintf("%dx%d", int(sz[0]), int(sz[1])))
	}
}
