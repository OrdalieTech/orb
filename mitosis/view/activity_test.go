package view

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/providers/faux"
	"github.com/OrdalieTech/orb/mitosis"
)

func replayed(messages ...string) transcript {
	var tr transcript
	raw := make([]json.RawMessage, len(messages))
	for i, m := range messages {
		raw[i] = json.RawMessage(m)
	}
	tr.load(raw, 0)
	return tr
}

func applied(tr *transcript, events ...string) {
	for _, e := range events {
		tr.apply(json.RawMessage(e))
	}
}

// Home is one list of every conversation on every machine, the one active last first: a message,
// a question, a finish, or a run beginning. Each row says where it is, how it stands, what it says
// under its title and, while it works, since when. Steps streaming into a run do not move it.
func TestHomeListsConversationsByLatestActivity(t *testing.T) {
	a := &App{self: "me", o: Options{Name: "this computer"}}
	me := &machine{id: "me", state: "connected", threads: []thread{
		{id: "old", title: "Old", cwd: "/home/u/ops", modified: 1000},
		{id: "done", title: "Done", cwd: "/home/u/api", modified: 2000},
		{id: "failed", title: "Failed", cwd: "/home/u/api", modified: 2400},
	}}
	peer := &machine{id: "peer:abc", host: "prod-eu-1", state: "connected", threads: []thread{
		{id: "ask", title: "Ask", cwd: "/srv/pay", modified: 3000},
		{id: "work", title: "Work", cwd: "/srv/pay", modified: 1500},
	}, instances: []instance{
		{session: "ask", asks: true, at: 4000},
		{session: "fresh", title: "Fresh", cwd: `C:\src\orb`, busy: true, seen: 7000, at: 7000, since: 7000},
	}}
	a.machines = []*machine{me, peer}

	done := &tab{a: a, Tab: Tab{ID: "t-done", Peer: "me"}, session: "done"}
	done.tr = replayed(
		`{"role":"user","content":"fix it","timestamp":4000}`,
		`{"role":"assistant","content":[{"type":"text","text":"## Fixed **the bug**\nand more"}],"stopReason":"stop","timestamp":4500,"durationMs":500}`,
	)
	failed := &tab{a: a, Tab: Tab{ID: "t-failed", Peer: "me"}, session: "failed"}
	failed.tr = replayed(
		`{"role":"user","content":"go","timestamp":2500}`,
		`{"role":"assistant","content":[],"stopReason":"error","errorMessage":"429 {\"error\":{\"message\":\"rate limited\"}}","timestamp":2550,"durationMs":50}`,
	)
	work := &tab{a: a, Tab: Tab{ID: "t-work", Peer: "peer:abc", Busy: true}, session: "work"}
	applied(&work.tr,
		`{"type":"agent_start"}`,
		`{"type":"message_start","message":{"role":"user","content":"test it","timestamp":6000}}`,
		`{"type":"message_end","message":{"role":"user","content":"test it","timestamp":6000}}`,
		`{"type":"message_start","message":{"role":"assistant","content":[],"timestamp":6100}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"toolCall","id":"x","name":"bash","arguments":{"command":"go test ./..."}}],"stopReason":"toolUse","timestamp":6100,"durationMs":200}}`,
		`{"type":"tool_execution_start","toolCallId":"x","toolName":"bash","args":{"command":"go test ./..."}}`,
	)
	a.tabs = []*tab{done, failed, work}

	machines, home := a.machinesState()
	var keys []string
	for _, e := range home {
		keys = append(keys, e.Key)
	}
	want := []string{"i:fresh", "t:peer:abc|work", "t:me|done", "t:peer:abc|ask", "t:me|failed", "t:me|old"}
	if !slices.Equal(keys, want) {
		t.Fatalf("order: %v, want %v", keys, want)
	}
	row := func(key string) Entry { return home[slices.Index(keys, key)] }
	peerHue := machines[1].Hue
	for _, c := range []struct {
		got  Entry
		want Entry
	}{
		{row("i:fresh"), Entry{Where: "prod-eu-1", Hue: peerHue, Folder: "orb", Modified: 7000, State: "working", Since: 7000, Live: true}},
		{row("t:peer:abc|work"), Entry{Where: "prod-eu-1", Hue: peerHue, Folder: "pay", Modified: 6300, State: "working", Since: 6000, Detail: "running go test ./...", Live: true, Tab: "t-work"}},
		{row("t:me|done"), Entry{Where: "this computer", Folder: "api", Modified: 5000, State: "done", Detail: "Fixed the bug", Tab: "t-done"}},
		{row("t:peer:abc|ask"), Entry{Where: "prod-eu-1", Hue: peerHue, Folder: "pay", Modified: 4000, State: "asking", Asks: true}},
		{row("t:me|failed"), Entry{Where: "this computer", Folder: "api", Modified: 2600, State: "failed", Detail: "429 · rate limited", Tab: "t-failed"}},
		{row("t:me|old"), Entry{Where: "this computer", Folder: "ops", Modified: 1000, State: "idle"}},
	} {
		got := Entry{Where: c.got.Where, Hue: c.got.Hue, Folder: c.got.Folder, Modified: c.got.Modified, State: c.got.State, Since: c.got.Since, Detail: c.got.Detail, Live: c.got.Live, Asks: c.got.Asks, Tab: c.got.Tab}
		if got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.got.Key, got, c.want)
		}
	}
	if peerHue == 0 {
		t.Fatal("a peer has a hue")
	}
	// The tab says the same of the run it follows, for its header and dock.
	if s := a.state(); s.Tabs[2].Since != 6000 || s.Tabs[0].Since != 0 {
		t.Fatalf("since: %d, at rest %d", s.Tabs[2].Since, s.Tabs[0].Since)
	}
	// A later step dates the row but keeps it where its run began, under the run that began after.
	applied(&work.tr,
		`{"type":"message_start","message":{"role":"assistant","content":[],"timestamp":8000}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"toolCall","id":"y","name":"bash","arguments":{"command":"go vet ./..."}}],"stopReason":"toolUse","timestamp":8000,"durationMs":100}}`,
	)
	if _, home = a.machinesState(); home[0].Key != "i:fresh" || home[1].Key != "t:peer:abc|work" || home[1].Modified != 8100 {
		t.Fatalf("after a step: %s, %s (modified %d), want i:fresh then the run that stepped, dated 8100", home[0].Key, home[1].Key, home[1].Modified)
	}
	// A conversation finished after both runs began still sits under them: working rows lead.
	me.threads = append(me.threads, thread{id: "later", title: "Later", cwd: "/home/u/api", modified: 9000})
	if _, home = a.machinesState(); home[0].Key != "i:fresh" || home[1].Key != "t:peer:abc|work" || home[2].Key != "t:me|later" {
		t.Fatalf("working rows do not lead: %s, %s, %s", home[0].Key, home[1].Key, home[2].Key)
	}
}

// The machines' conversations are dated only by what the view saw happen between two reads: a
// first read dates nothing; a question stays in the run that asks it.
func TestObservedConversationsAreDatedByWhatChanged(t *testing.T) {
	found := []instance{{session: "a", busy: true}, {session: "b"}}
	observe(nil, found, false, 100)
	if found[0].at != 0 || found[0].since != 0 || found[1].seen != 0 {
		t.Fatalf("a first read dated %+v", found)
	}
	was := []instance{{session: "a"}, {session: "b", busy: true, at: 5, since: 5}, {session: "e", busy: true, at: 7, since: 7}}
	found = []instance{{session: "a", busy: true}, {session: "b", asks: true}, {session: "c"}, {session: "d", busy: true}, {session: "e"}}
	observe(was, found, true, 100)
	for i, want := range []instance{
		{session: "a", busy: true, at: 100, since: 100},
		{session: "b", asks: true, at: 100, since: 5},
		{session: "c", seen: 100},
		{session: "d", busy: true, seen: 100, at: 100, since: 100},
		{session: "e", at: 100},
	} {
		if found[i] != want {
			t.Errorf("got %+v, want %+v", found[i], want)
		}
	}
	// A machine that says when a run began is believed: a first read dates it, and a later one
	// keeps its start rather than the moment the change was seen.
	told := []instance{{session: "f", busy: true, since: 40}, {session: "g", since: 40}}
	observe(nil, told, false, 100)
	if told[0].since != 40 || told[0].at != 40 || told[1].since != 0 {
		t.Fatalf("a first read of told runs: %+v", told)
	}
	later := []instance{{session: "f", asks: true, since: 40}, {session: "g", busy: true, since: 90}}
	observe(told, later, true, 200)
	if later[0].since != 40 || later[1].since != 90 || later[1].at != 200 {
		t.Fatalf("a later read of told runs: %+v", later)
	}
	// A start from a clock ahead of this one is no later than the read.
	ahead := []instance{{session: "h", busy: true, since: 500}}
	observe(nil, ahead, false, 300)
	if ahead[0].since != 300 {
		t.Fatalf("a start from a clock ahead: %+v", ahead)
	}
}

// A trace is the output a conversation streamed in each ten seconds since the view followed it,
// oldest first, for ten minutes at most; without any, there is none.
func TestTraceSamplesStreamedOutput(t *testing.T) {
	start := time.UnixMilli(1_700_000_000_000) // a period's start
	p := period(start)
	var o output
	if o.trace(start) != nil {
		t.Fatal("a trace before following")
	}
	o.add(start.Add(time.Second), 0)
	if o.trace(start.Add(15*time.Second)) != nil {
		t.Fatal("a trace without output")
	}
	o.add(start.Add(12*time.Second), 25)
	o.add(start.Add(31*time.Second), 400)
	o.add(start.Add(42*time.Second), 7) // the period under way is not drawn yet
	tr := o.trace(start.Add(45 * time.Second))
	if tr == nil || tr.At != (p+4)*10_000 || !slices.Equal(tr.CPS, []int{0, 3, 0, 40}) {
		t.Fatalf("trace: %+v", tr)
	}
	if tr := o.trace(start.Add(9*time.Minute + 45*time.Second)); tr == nil || len(tr.CPS) != 58 || tr.CPS[3] != 40 || tr.CPS[4] != 1 {
		t.Fatalf("nine minutes on: %+v", tr)
	}
	if tr := o.trace(start.Add(10*time.Minute + 55*time.Second)); tr != nil {
		t.Fatalf("ten minutes after the output: %+v", tr)
	}
	// Two hours later, what streamed long ago never comes back as the ring wraps.
	o.add(start.Add(2*time.Hour), 9)
	tr = o.trace(start.Add(2*time.Hour + 10*time.Second))
	if tr == nil || len(tr.CPS) != traceSamples || tr.CPS[traceSamples-1] != 1 {
		t.Fatalf("after a gap: %+v", tr)
	}
	sum := 0
	for _, n := range tr.CPS {
		sum += n
	}
	if sum != 1 {
		t.Fatalf("stale samples: %v", tr.CPS)
	}
}

// While the app shows a trace, its samples move on every period with nothing streaming, until the
// last output leaves the window: the app is told it left, and the view stops waking for it.
func TestTracesMoveOnWithNothingStreaming(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var traces []*Trace
		a := &App{ctx: t.Context(), visible: true, asked: map[*tab]bool{}, o: Options{Emit: func(m any) {
			var s struct {
				T    string
				Tabs []Tab
			}
			if json.Unmarshal(mitosis.JSON(m), &s) == nil && s.T == "state" {
				traces = append(traces, s.Tabs[0].Trace)
			}
		}}}
		tb := &tab{a: a, Tab: Tab{ID: "x"}}
		a.tabs = []*tab{tb}
		a.mu.Lock()
		tb.streamed.add(time.Now(), 100)
		a.tick()
		a.mu.Unlock()
		// The view emits with its lock held.
		sent := func() ([]*Trace, bool) {
			a.mu.Lock()
			defer a.mu.Unlock()
			return slices.Clone(traces), a.ticking
		}
		time.Sleep(25 * time.Second)
		synctest.Wait()
		if got, _ := sent(); len(got) != 2 || !slices.Equal(got[0].CPS, []int{10}) || !slices.Equal(got[1].CPS, []int{10, 0}) || got[1].At-got[0].At != 10_000 {
			t.Fatalf("traces: %s", mitosis.JSON(got))
		}
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if got, ticking := sent(); got[len(got)-1] != nil || ticking || len(got) != traceSamples+1 {
			t.Fatalf("after ten minutes: %d states, last %s, ticking %v", len(got), mitosis.JSON(got[len(got)-1]), ticking)
		}
	})
}

// What an answer streams is counted as it grows: its text, its thinking and its tool calls'
// arguments; a snapshot's history is not.
func TestStreamedOutputCountsWhatGrew(t *testing.T) {
	var tr transcript
	applied(&tr,
		`{"type":"message_start","message":{"role":"assistant","content":[]}}`,
		`{"type":"message_update","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hmm"}]}}`,
		`{"type":"message_update","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hmm"},{"type":"text","text":"héllo"}]}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hmm"},{"type":"text","text":"héllo"},{"type":"toolCall","id":"a","name":"read","arguments":{"path":"x"}}],"stopReason":"toolUse"}}`,
	)
	if want := 3 + 5 + len(`{"path":"x"}`); tr.out != want {
		t.Fatalf("streamed %d, want %d", tr.out, want)
	}
}

// A tool step carries how long it ran once it finished, live or replayed, and when it started
// while it runs, so a run's timeline can be drawn.
func TestToolStepsCarryTheirDuration(t *testing.T) {
	var tr transcript
	before := time.Now().UnixMilli()
	applied(&tr,
		`{"type":"message_start","message":{"role":"assistant","content":[]}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"toolCall","id":"a","name":"read","arguments":{"path":"bucket.go"}},{"type":"toolCall","id":"b","name":"bash","arguments":{"command":"go test"}}],"stopReason":"toolUse"}}`,
		`{"type":"tool_execution_start","toolCallId":"a","toolName":"read","args":{"path":"bucket.go"}}`,
		`{"type":"tool_execution_end","toolCallId":"a","toolName":"read","result":{"content":[{"type":"text","text":"package x"}]},"isError":false,"durationMs":180}`,
	)
	listed := tr.tools["b"].face()
	applied(&tr, `{"type":"tool_execution_start","toolCallId":"b","toolName":"bash","args":{"command":"go test"}}`)
	if tr.tools["b"].face() == listed {
		t.Fatal("a step starting leaves its row as it was")
	}
	rows, _ := tr.rows()
	steps := rows[0].Actions
	if steps[0].MS == nil || *steps[0].MS != 180 || steps[0].Started != 0 {
		t.Fatalf("finished step: %+v", steps[0])
	}
	if !steps[1].Live || steps[1].MS != nil || steps[1].Started < before || steps[1].Started > time.Now().UnixMilli() {
		t.Fatalf("running step: %+v", steps[1])
	}
	// An end without a duration leaves it to the stored result.
	applied(&tr,
		`{"type":"tool_execution_end","toolCallId":"b","toolName":"bash","result":{"content":[{"type":"text","text":"ok"}]},"isError":false}`,
		`{"type":"message_end","message":{"role":"toolResult","toolCallId":"b","toolName":"bash","content":[{"type":"text","text":"ok"}],"isError":false,"durationMs":9800,"timestamp":1}}`,
	)
	rows, _ = tr.rows()
	if s := rows[0].Actions[1]; s.Live || s.MS == nil || *s.MS != 9800 || s.Started != 0 {
		t.Fatalf("finished later: %+v", s)
	}
	again := replayed(
		`{"role":"assistant","content":[{"type":"toolCall","id":"c","name":"edit","arguments":{"path":"a.go"}},{"type":"toolCall","id":"d","name":"ls","arguments":{"path":"."}},{"type":"toolCall","id":"e","name":"read","arguments":{"path":"b.go"}}],"stopReason":"toolUse"}`,
		`{"role":"toolResult","toolCallId":"c","content":[{"type":"text","text":"ok"}],"durationMs":1400}`,
		`{"role":"toolResult","toolCallId":"d","content":[{"type":"text","text":"a.go"}],"durationMs":0}`,
		`{"role":"toolResult","toolCallId":"e","content":[{"type":"text","text":"x"}]}`,
	)
	rows, _ = again.rows()
	encoded := string(mitosis.JSON(rows[0].Actions))
	if !strings.Contains(encoded, `"ms":1400`) || !strings.Contains(encoded, `"ms":0`) || strings.Count(encoded, `"ms"`) != 2 || strings.Contains(encoded, "started") {
		t.Fatalf("replayed steps: %s", encoded)
	}
}

// A run begins with what someone said and goes on through the steps and the messages steering
// it; the next message after its answer begins another.
func TestARunBeginsWithWhatSomeoneSaid(t *testing.T) {
	tr := replayed(
		`{"role":"user","content":"go","timestamp":1000}`,
		`{"role":"assistant","content":[{"type":"toolCall","id":"a","name":"read","arguments":{"path":"x"}}],"stopReason":"toolUse","timestamp":1100}`,
		`{"role":"toolResult","toolCallId":"a","content":[{"type":"text","text":"x"}],"timestamp":1500}`,
		`{"role":"user","content":"also this","timestamp":1600}`,
	)
	if !tr.going || tr.since != 1000 || tr.latest != 1600 {
		t.Fatalf("a run steered: going %v since %d latest %d", tr.going, tr.since, tr.latest)
	}
	tb := &tab{Tab: Tab{Busy: true}, tr: tr}
	if tb.since() != 1000 {
		t.Fatalf("since %d", tb.since())
	}
	applied(&tb.tr, `{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"ok"}],"stopReason":"stop","timestamp":1700,"durationMs":300}}`)
	tb.Busy = false
	if tb.tr.going || tb.since() != 0 || tb.tr.latest != 2000 {
		t.Fatalf("a run answered: going %v since %d latest %d", tb.tr.going, tb.since(), tb.tr.latest)
	}
	tb.Busy = true
	applied(&tb.tr, `{"type":"agent_start"}`)
	if tb.since() != 0 {
		t.Fatal("a run under way is dated before its message")
	}
	applied(&tb.tr, `{"type":"message_start","message":{"role":"user","content":"next","timestamp":3000}}`)
	if tb.since() != 3000 {
		t.Fatalf("the next run: since %d", tb.since())
	}
}

// At rest, a conversation is failed when its last run ended on an error, done once Orb answered,
// and idle when nothing ran since someone last spoke; asking and working come first.
func TestAConversationStands(t *testing.T) {
	for _, c := range []struct {
		name          string
		tr            transcript
		state, detail string
	}{
		{"empty", transcript{}, "idle", ""},
		{"unanswered", replayed(`{"role":"user","content":"hi"}`), "idle", ""},
		{"answered", replayed(`{"role":"user","content":"hi"}`, `{"role":"assistant","content":[{"type":"text","text":"> **Hello** there\nmore"}],"stopReason":"stop"}`), "done", "Hello there"},
		{"stopped", replayed(`{"role":"user","content":"hi"}`, `{"role":"assistant","content":[{"type":"text","text":"partial"}],"stopReason":"aborted"}`), "done", "partial"},
		{"failed", replayed(`{"role":"user","content":"hi"}`, `{"role":"assistant","content":[],"stopReason":"error","errorMessage":"overloaded"}`), "failed", "overloaded"},
		{"answered after failing", replayed(`{"role":"user","content":"hi"}`, `{"role":"assistant","content":[],"stopReason":"error","errorMessage":"overloaded"}`, `{"role":"user","content":"again"}`, `{"role":"assistant","content":[{"type":"text","text":"ok"}],"stopReason":"stop"}`), "done", "ok"},
	} {
		if state, detail := c.tr.rest(); state != c.state || detail != c.detail {
			t.Errorf("%s: %s %q, want %s %q", c.name, state, detail, c.state, c.detail)
		}
	}
	failing := replayed(`{"role":"user","content":"hi"}`, `{"role":"assistant","content":[],"stopReason":"error","errorMessage":"overloaded"}`)
	failing.waiting("try again", false)
	if state, _ := failing.rest(); state != "failed" {
		t.Fatalf("a message waiting hides the failure: %s", state)
	}
	tb := &tab{Tab: Tab{Busy: true}}
	applied(&tb.tr,
		`{"type":"message_start","message":{"role":"user","content":"go"}}`,
		`{"type":"message_start","message":{"role":"assistant","content":[]}}`,
		`{"type":"message_update","message":{"role":"assistant","content":[{"type":"thinking","thinking":"**Plan** it"}]}}`,
	)
	if state, detail := tb.standing(); state != "working" || detail != "thinking" {
		t.Fatalf("thinking: %s %q", state, detail)
	}
	applied(&tb.tr, `{"type":"message_update","message":{"role":"assistant","content":[{"type":"thinking","thinking":"**Plan** it"},{"type":"text","text":"So"}]}}`)
	if _, detail := tb.standing(); detail != "writing" {
		t.Fatalf("writing: %q", detail)
	}
	tb.Ask = &Ask{Title: "Run the migration on staging now?"}
	if state, detail := tb.standing(); state != "asking" || detail != tb.Ask.Title {
		t.Fatalf("asking: %s %q", state, detail)
	}
}

// A usage window says how long it lasts when its name does, and a context its Orb cannot read
// yet (just compacted) shows no tokens rather than the total spent.
func TestUsageWindowsAndContextAsTheOrbReadsThem(t *testing.T) {
	for name, want := range map[string]time.Duration{"5h": 5 * time.Hour, "7d": 7 * 24 * time.Hour, "Opus 7d": 7 * 24 * time.Hour, "2h30m0s": 150 * time.Minute, "rolling": 0, "month": 0, "": 0, "d": 0} {
		if got := span(name); got != want.Milliseconds() {
			t.Errorf("span(%q) = %d, want %d", name, got, want.Milliseconds())
		}
	}
	resets := time.Now().Add(3 * time.Hour).UTC().Format(time.RFC3339)
	inUse := `{"tokens":null,"contextWindow":200000,"percent":null}`
	a := &App{ctx: t.Context(), asked: map[*tab]bool{}, o: Options{Emit: func(any) {}, Call: func(_ context.Context, _ string, _, result any) error {
		return json.Unmarshal([]byte(`{"target":{"session_id":"s"},"stats":{"cost":1.84,"tokens":{"total":1200000},"contextUsage":`+inUse+`},
			"usage":{"plan":"max","windows":[{"name":"5h","remaining":42,"resets_at":"`+resets+`"},{"name":"rolling","remaining":80}],"checked_at":"`+resets+`"}}`), result)
	}}}
	tb := &tab{a: a, session: "s"}
	a.tabs = []*tab{tb}
	if !tb.describe() {
		t.Fatal("not described")
	}
	if tb.Tokens != 0 || tb.Context != 0 || tb.ContextWindow != 200000 || tb.Cost != 1.84 {
		t.Fatalf("context unknown: tokens %d share %v window %d", tb.Tokens, tb.Context, tb.ContextWindow)
	}
	w := tb.Usage.Windows
	if tb.Usage.Plan != "max" || len(w) != 2 || w[0].Span != (5*time.Hour).Milliseconds() || w[0].Left != 42 || w[0].Resets == 0 || w[1].Span != 0 {
		t.Fatalf("usage: %+v", tb.Usage)
	}
	inUse = `{"tokens":84000,"contextWindow":200000,"percent":42}`
	tb.describe()
	if tb.Tokens != 84000 || tb.Context != 0.42 {
		t.Fatalf("context read: tokens %d share %v", tb.Tokens, tb.Context)
	}
}

// End to end: once a turn that ran a command ends, Home says the conversation is done with the
// first line of its answer, never before the stream brought that answer (its Orb, describing
// itself, can say the run ended first), and its run says how long the command took.
func TestATurnEndsDoneWithItsStepsTimed(t *testing.T) {
	app, c, session := orb(t, 0,
		faux.AssistantMessage(ai.AssistantContent{faux.ToolCall("bash", map[string]any{"command": "echo hi"})}, faux.AssistantMessageOptions{StopReason: ai.StopReasonToolUse}),
		faux.AssistantMessage("All **done**\nsecond line"),
	)
	c.until(t, "the Orb on Home", func() bool { return len(c.home) > 0 })
	app.Do([]byte(`{"id":"1","do":"open","key":"i:` + session + `"}`))
	c.until(t, "the tab", func() bool { return c.replies["1"] != nil })
	var opened struct{ Tab string }
	_ = json.Unmarshal(c.replies["1"], &opened)
	app.Do([]byte(`{"do":"show","tabs":["` + opened.Tab + `"]}`))
	c.until(t, "ready", func() bool { return c.tab(opened.Tab).Loaded })
	app.Do([]byte(`{"do":"send","tab":"` + opened.Tab + `","text":"say hi"}`))
	entry := func() Entry {
		for _, e := range c.home {
			if e.Tab == opened.Tab {
				return e
			}
		}
		return Entry{}
	}
	c.until(t, "done on Home", func() bool { return entry().State == "done" && !c.tab(opened.Tab).Busy })
	if e := entry(); e.Detail != "All done" || e.Where != "this phone" || e.Folder == "" || e.Modified == 0 || e.Since != 0 {
		t.Fatalf("entry: %+v\nrows: %s", e, mitosis.JSON(c.rows[opened.Tab]))
	}
	c.until(t, "the command timed", func() bool {
		for _, r := range c.rows[opened.Tab] {
			for _, s := range r.Actions {
				if s.Verb == "bash" && s.MS != nil && !s.Live {
					return true
				}
			}
		}
		return false
	})
}

// An account Orb stopped using says why and until when; one in use says nothing.
func TestAccountsSayWhyTheyArePaused(t *testing.T) {
	until := time.Now().Add(time.Hour).Truncate(time.Second)
	got := accounts([]json.RawMessage{
		json.RawMessage(`{"provider":"claude-sessions","id":"dead","name":"a@example.com","pause":{"reason":"refused","message":"login expired","until":"` + until.UTC().Format(time.RFC3339) + `","failures":2}}`),
		json.RawMessage(`{"provider":"claude-sessions","id":"fine","name":"b@example.com","active":true}`),
	})
	if len(got) != 2 || got[0].Paused != "refused" || got[0].Refusal != "login expired" || got[0].Due != until.UnixMilli() || got[1].Paused != "" || got[1].Due != 0 {
		t.Fatalf("accounts = %+v", got)
	}
}
