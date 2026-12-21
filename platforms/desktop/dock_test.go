package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The pill says the step under way in the present, the newest of several with +N for the rest,
// never counting verbs; waiting on background work it says 待機 and `waiting on` the newest task,
// whose time it shows.
func TestPillSaysTheStepInThePresent(t *testing.T) {
	now := time.Now().UnixMilli()
	tools := &Tab{Busy: true, Processes: []Process{
		{ID: "t1", Kind: "tool", Verb: "editing", Target: "sidebar.go", State: "running", Started: now - 9000},
		{ID: "t2", Kind: "tool", Verb: "running", Target: "go test ./...", State: "running", Started: now - 4000},
		{ID: "t3", Kind: "tool", Verb: "running", Target: "go vet ./...", State: "running", Started: now - 2000},
	}}
	if got := pillOf(tools, collectTabActivity(tools, nil)); got.text != "running go vet ./..." || got.more != 2 || got.stamp != "working" || got.since != now-2000 {
		t.Fatalf("three tools: %+v", got)
	}
	// A view that still sends the past tense reads in the present.
	old := &Tab{Busy: true, Since: now - 60_000, Processes: []Process{{ID: "t1", Kind: "tool", Verb: "ran", Target: "make check", State: "running"}}}
	if got := pillOf(old, collectTabActivity(old, nil)); got.text != "running make check" || got.more != 0 || got.since != now-60_000 {
		t.Fatalf("past tense: %+v", got)
	}
	for _, c := range []struct {
		tab  Tab
		want string
	}{
		{Tab{Busy: true}, "thinking"},
		{Tab{Busy: true, Streaming: true}, "writing"},
		{Tab{Busy: true, Status: "compacting"}, "compacting"},
	} {
		if got := pillOf(&c.tab, collectTabActivity(&c.tab, nil)); got.text != c.want || got.more != 0 {
			t.Errorf("%+v: %+v, want %q", c.tab, got, c.want)
		}
	}
	// A job beside a step is counted, not named.
	beside := &Tab{Busy: true, Processes: []Process{
		{ID: "j1", Kind: "job", Verb: "job", Target: "gh run watch", State: "running", Started: now - 90_000},
		{ID: "t1", Kind: "tool", Verb: "reading", Target: "go.mod", State: "running"},
	}}
	if got := pillOf(beside, collectTabActivity(beside, nil)); got.text != "reading go.mod" || got.more != 1 || got.current != "t1" {
		t.Fatalf("a step beside a job: %+v", got)
	}

	waiting := &Tab{Busy: true, Waiting: true, Since: now - 300_000, Processes: []Process{
		{ID: "j1", Kind: "job", Verb: "job", Target: "npm run build", State: "running", Started: now - 200_000},
		{ID: "j2", Kind: "job", Verb: "job", Target: "gh run watch 4821", State: "running", Started: now - 90_000},
	}}
	if got := pillOf(waiting, collectTabActivity(waiting, nil)); !got.waiting || got.stamp != "idle" || got.text != "waiting on gh run watch 4821" || got.more != 1 || got.since != now-90_000 {
		t.Fatalf("waiting: %+v", got)
	}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "w", Title: "Work", Peer: self, Loaded: true, Busy: true, Waiting: true, Processes: waiting.Processes}}}, Home{Machines: machines(0)},
		map[string][]Row{"w": {{Key: "u", Kind: "you", Text: "ship it"}, {Key: "m", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Pushed; I'll watch CI."}}}}}})
	a := testApp(t, o)
	a.show("w")
	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, o)
	for _, want := range []string{"待機", "waiting on gh run watch 4821", "+1", "npm run build"} {
		if !tt.HasExactText(want) {
			t.Fatalf("waiting shows no %q: %q", want, tt.Texts())
		}
	}
	if tt.HasExactText("作業中") && !tt.HasExactText("npm run build") {
		t.Fatal("waiting still says it works")
	}
}

// A process that ends stays a moment with 完了, then leaves; one already ended when first seen
// never shows; the list shows at most 4, then +N more opens the rest.
func TestProcessListLingersAndCaps(t *testing.T) {
	at := time.UnixMilli(time.Now().UnixMilli())
	a := liveProcess{Key: "a", Kind: "job", State: "running"}
	b := liveProcess{Key: "b", Kind: "job", State: "running"}
	ended := map[string]liveProcess{}
	rows, _ := lingering(nil, []liveProcess{a, b}, ended, at)
	if len(rows) != 2 {
		t.Fatalf("two running: %+v", rows)
	}
	rows, next := lingering([]liveProcess{a, b}, []liveProcess{b}, ended, at.Add(time.Second))
	if len(rows) != 2 || rows[0].Key != "a" || rows[0].State != "completed" || next != at.Add(time.Second+lingerFor) {
		t.Fatalf("a just ended: %+v, next %v", rows, next)
	}
	if rows, _ = lingering([]liveProcess{b}, []liveProcess{b}, ended, at.Add(time.Second+lingerFor)); len(rows) != 1 || rows[0].Key != "b" {
		t.Fatalf("after 1.5 s a left: %+v", rows)
	}
	done := liveProcess{Key: "c", Kind: "job", State: "completed"}
	if rows, _ = lingering(nil, []liveProcess{done}, map[string]liveProcess{}, at); len(rows) != 0 {
		t.Fatalf("ended when first seen: %+v", rows)
	}
	failed := b
	failed.State = "failed"
	rows, _ = lingering([]liveProcess{b}, []liveProcess{failed}, ended, at.Add(3*time.Second))
	if len(rows) != 1 || rows[0].State != "failed" {
		t.Fatalf("b failed: %+v", rows)
	}

	var jobs []Process
	for i := range 6 {
		jobs = append(jobs, Process{ID: fmt.Sprintf("j%d", i), Kind: "job", Verb: "job", Target: fmt.Sprintf("watch %d", i), State: "running", Started: time.Now().UnixMilli() - 5000})
	}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "w", Title: "Work", Peer: self, Loaded: true, Busy: true, Processes: jobs}}}, Home{Machines: machines(0)}, nil)
	app := testApp(t, o)
	app.show("w")
	tt := ui.NewTester(app.view, 1280, 820)
	frames(tt, o)
	if tt.HasExactText("watch 1") || !tt.HasExactText("watch 2") || !tt.HasExactText("watch 5") || !tt.HasExactText("+2 more") {
		t.Fatalf("six jobs show the last 4 and +2 more: %q", tt.Texts())
	}
	if err := tt.Click("+2 more"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if !tt.HasExactText("watch 0") || tt.HasExactText("+2 more") {
		t.Fatalf("+2 more did not open the rest: %q", tt.Texts())
	}
	// One ends: it stays with 完了 for 1.5 s, then leaves.
	o.state.Tabs[0].Processes = jobs[1:]
	app.bumpData()
	frames(tt, o)
	if !tt.HasExactText("watch 0") || !tt.HasExactText("完了") {
		t.Fatalf("the ended job left at once: %q", tt.Texts())
	}
	tt.Advance(2 * time.Second)
	frames(tt, o)
	if tt.HasExactText("watch 0") {
		t.Fatalf("the ended job stayed past 1.5 s: %q", tt.Texts())
	}
}

// What is sent during a run waits over the composer, oldest first, `queued` or `steering`, at most
// 3 then +N queued; ⏎ queues and ⌘⏎ steers.
func TestQueuedMessagesWaitOverTheComposer(t *testing.T) {
	tab := Tab{ID: "w", Title: "Work", Peer: self, Loaded: true, Busy: true, Since: time.Now().UnixMilli() - 5000, Queued: []Queued{
		{Text: "Also bump the version\nand tag it"}, {Text: "Use the staging bucket", Steer: true}, {Text: "Then open the PR"}, {Text: "and ping me"},
	}}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(0)}, map[string][]Row{"w": {{Key: "u", Kind: "you", Text: "release it"}}})
	sent := sentLines(t, o)
	a := testApp(t, o)
	a.show("w")
	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, o)
	for _, want := range []string{"Also bump the version", "Use the staging bucket", "Then open the PR", "steering", "+1 queued"} {
		if !tt.HasExactText(want) {
			t.Fatalf("missing %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("and tag it") || tt.HasText("and ping me") {
		t.Fatalf("a queued row shows more than its first line, or a fourth row: %q", tt.Texts())
	}
	if err := tt.Focus("Steer the run, or ⌘⏎ to queue for its end"); err != nil {
		t.Fatal(err)
	}
	tt.Type("later")
	frames(tt, o)
	if !tt.HasExactText("steer") {
		t.Fatalf("with a draft during a run, the send key does not read steer: %q", tt.Texts())
	}
	tt.Key(cmd, ui.KeyEnter)
	tt.Type("now")
	tt.Key(0, ui.KeyEnter)
	var did []string
	for _, m := range sent() {
		if m["do"] == "send" || m["do"] == "steer" {
			did = append(did, fmt.Sprint(m["do"], ":", m["text"]))
		}
	}
	if !slices.Equal(did, []string{"send:later", "steer:now"}) {
		t.Fatalf("⌘⏎ and ⏎ sent %q, want a queued send then a steer", did)
	}
}

// longAnswer is a conversation whose answer runs past the window, under the person's message.
func longAnswer(n int) []Row {
	rows := []Row{{Key: "u1", Kind: "you", Text: "Summarise the release notes"}}
	for i := range n {
		rows = append(rows, Row{Key: fmt.Sprintf("m%d.0", i), Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: fmt.Sprintf("Paragraph %d of the answer, long enough to wrap over a couple of lines in the reading column of the conversation.", i)}}}})
	}
	return rows
}

// When the agent finishes while the start of its new message is off screen, the chip takes the
// pill's place; a click glides the message's first line under the header and the chip goes; a
// message sent lets it go too. A finish with the start in view brings none.
func TestNewMessageChip(t *testing.T) {
	rows := longAnswer(30)
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "w", Title: "Work", Peer: self, Loaded: true, Busy: true, Streaming: true}}}, Home{Machines: machines(0)}, map[string][]Row{"w": rows})
	a := testApp(t, o)
	a.show("w")
	tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{ReduceMotion: true})
	frames(tt, o)
	finish := func() {
		o.state.Tabs[0].Busy, o.state.Tabs[0].Streaming = false, false
		a.bumpData()
		frames(tt, o)
	}
	finish()
	if !tt.HasExactText("↓ New message") || a.newMsg["w"] != "m0.0" {
		t.Fatalf("finishing at the end of a long answer brought no chip: %q %q", a.newMsg["w"], tt.Texts())
	}
	if err := tt.Click("New message"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	start, ok := tt.Find("Paragraph 0 of the answer, long enough to wrap over a couple of lines in the reading column of the conversation.")
	list := a.transcripts["w"].Element.Bounds()
	if !ok || start.Y < list.Y || start.Y > list.Y+40 {
		t.Fatalf("the click did not bring the answer's first line under the header: line %+v, log %+v", start, list)
	}
	if tt.HasExactText("↓ New message") || a.newMsg["w"] != "" {
		t.Fatal("the chip stayed once the first line was seen")
	}

	// Again, then a message sent lets it go.
	o.state.Tabs[0].Busy = true
	a.bumpData()
	frames(tt, o)
	for range 20 {
		tt.Scroll(ui.Point{X: 700, Y: 400}, 0, 2000)
	}
	frames(tt, o)
	finish()
	if !tt.HasExactText("↓ New message") {
		t.Fatalf("no chip the second time: %q", tt.Texts())
	}
	a.sendFrom(o.tab("w"), nil, "thanks")
	a.bump()
	frames(tt, o)
	if tt.HasExactText("↓ New message") {
		t.Fatal("sending a message left the chip")
	}

	// A short answer seen whole brings none.
	short := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "s", Title: "Short", Peer: self, Loaded: true, Busy: true}}}, Home{Machines: machines(0)}, map[string][]Row{"s": longAnswer(1)})
	b := testApp(t, short)
	b.show("s")
	st := ui.NewTester(b.view, 1280, 820)
	frames(st, short)
	short.state.Tabs[0].Busy = false
	b.bumpData()
	frames(st, short)
	if st.HasExactText("↓ New message") {
		t.Fatal("a short answer on screen brought the chip")
	}
}

// While the person's latest message is scrolled above the log, a band under the header shows its
// first line; a click glides back to it, and the band goes.
func TestLastMessageBand(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "w", Title: "Work", Peer: self, Loaded: true}}}, Home{Machines: machines(0)}, map[string][]Row{"w": longAnswer(30)})
	a := testApp(t, o)
	a.show("w")
	tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{ReduceMotion: true})
	frames(tt, o)
	band, ok := tt.Find("Your last message")
	if !ok || !tt.HasExactText("Summarise the release notes") {
		t.Fatalf("at the end of a long answer, no band: %q", tt.Texts())
	}
	head, _ := tt.Find("Work")
	if band.H != 28 || band.Y < head.Y {
		t.Fatalf("the band is not 28 tall under the header: %+v", band)
	}
	if err := tt.Click("Your last message"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if _, ok := tt.Find("Your last message"); ok {
		t.Fatal("the band stayed with the message on screen")
	}
	if msg, ok := tt.Find("Summarise the release notes"); !ok || msg.Y > a.transcripts["w"].Element.Bounds().Y+60 {
		t.Fatalf("the click did not bring the message under the header: %+v", msg)
	}
}

// The log ends at the dock: the last line sits right above the pill while a run waits on
// background work, and right above the composer at rest, with no blank band, whatever the answer's
// length or the window's width.
func TestLogEndsAtTheDock(t *testing.T) {
	long := strings.Repeat("With the Mac disconnected, I've rewritten the note in the shared hand-off folder so it can pick up from that alone. ", 6)
	for _, width := range []float32{1280, 760} {
		for _, waiting := range []bool{true, false} {
			tab := Tab{ID: "w", Title: "Work", Peer: self, Loaded: true}
			if waiting {
				tab.Busy, tab.Waiting = true, true
				tab.Processes = []Process{{ID: "j", Kind: "job", Verb: "job", Target: "gh run watch", State: "running", Started: time.Now().UnixMilli() - 60_000}}
			}
			rows := []Row{
				{Key: "u", Kind: "you", Text: "and the notes?"},
				{Key: "m1.0", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: long}}}},
				{Key: "m1.1", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "I'll ask you about merging once CI passes."}}}},
			}
			o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(0)}, map[string][]Row{"w": rows})
			a := testApp(t, o)
			a.show("w")
			tt := ui.NewTester(a.view, width, 820)
			frames(tt, o)
			last, ok := tt.Find("I'll ask you about merging once CI passes.")
			if !ok {
				t.Fatalf("%v: no last line: %q", width, tt.Texts())
			}
			below, _ := tt.Find("Steer the run, or ⌘⏎ to queue for its end")
			if waiting {
				// The process list over the pill: its row's stamp.
				below, _ = tt.Find("作業中")
			} else {
				below, _ = tt.Find("Message, or / for commands")
			}
			// The bubble's padding, the turn's, the log's end and, at rest, the dock's own.
			if gap := below.Y - (last.Y + last.H); gap > 60 {
				t.Fatalf("%v wide, waiting %v: %v blank between the last line and the dock", width, waiting, gap)
			}
		}
	}
}

// Messages arriving from elsewhere while the log is scrolled up bring the chip, counted, going to
// the first; one sent from here that lands later does not, nor any while the log follows its end.
func TestMessagesFromElsewhereBringTheChip(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "w", Title: "Work", Peer: self, Loaded: true}}}, Home{Machines: machines(1)}, map[string][]Row{"w": longAnswer(30)})
	a := testApp(t, o)
	a.show("w")
	tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{ReduceMotion: true})
	frames(tt, o)
	arrive := func(r Row) {
		o.rows["w"] = append(o.rows["w"], r)
		o.rowRevision("w").Set(o.rowRevision("w").Peek() + 1)
		a.bumpData()
		frames(tt, o)
	}
	// At the end, the log follows: no chip.
	arrive(Row{Key: "e0", Kind: "you", Text: "From the phone: and the changelog?"})
	if tt.HasText("new message") || tt.HasText("New message") {
		t.Fatal("a message at the end of the log brought the chip")
	}
	scrollUp := func() {
		for range 10 {
			tt.Scroll(ui.Point{X: 700, Y: 400}, 0, -2000)
		}
		frames(tt, o)
	}
	scrollUp()
	arrive(Row{Key: "e1", Kind: "you", Text: "From the phone: also bump the version"})
	if !tt.HasExactText("↓ New message") {
		t.Fatalf("a message from elsewhere while scrolled up brought no chip: %q", tt.Texts())
	}
	arrive(Row{Key: "e2", Kind: "peer", Exchange: &Exchange{Dir: "in", Scope: "peer", Who: "Chief of staff", Peer: "orb:PEER000", Session: "s", Text: "Can you look at the release?"}})
	if !tt.HasExactText("↓ 2 new messages") {
		t.Fatalf("a second arrival did not count: %q", tt.Texts())
	}
	if err := tt.Click("2 new messages"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	// Near the end of the log, the first arrival comes as far up as the end lets it: on screen.
	first, ok := tt.Find("From the phone: also bump the version")
	if log := a.transcripts["w"].Element.Bounds(); !ok || first.Y < log.Y || first.Y+first.H > log.Y+log.H {
		t.Fatalf("the click did not bring the first arrival on screen: %+v in %+v", first, log)
	}
	if tt.HasText("new messages") || a.newMsg["w"] != "" || a.newCount["w"] != 0 {
		t.Fatal("the chip stayed once its message was seen")
	}

	// Sent from here, it lands while scrolled up: not from elsewhere.
	a.sendFrom(o.tab("w"), nil, "Queued from here")
	frames(tt, o)
	scrollUp()
	arrive(Row{Key: "e3", Kind: "you", Text: "Queued from here"})
	if tt.HasText("New message") || tt.HasText("new messages") {
		t.Fatal("a message sent from here brought the chip as it landed")
	}
}

// Scrolled up from the end with no chip showing, a round key jumps to the latest; at the end it
// goes, and it gives way to the chip.
func TestJumpToLatest(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "w", Title: "Work", Peer: self, Loaded: true}}}, Home{Machines: machines(0)}, map[string][]Row{"w": longAnswer(30)})
	a := testApp(t, o)
	a.show("w")
	tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{ReduceMotion: true})
	frames(tt, o)
	if _, ok := tt.Find("Jump to latest"); ok {
		t.Fatal("the jump key shows at the end of the log")
	}
	for range 10 {
		tt.Scroll(ui.Point{X: 700, Y: 400}, 0, -2000)
	}
	frames(tt, o)
	key, ok := tt.Find("Jump to latest")
	composer, _ := tt.Find("Message, or / for commands")
	if !ok || key.W != 32 || key.H != 32 || key.Y+key.H > composer.Y || key.X+key.W/2 < 600 {
		t.Fatalf("scrolled up, no round key over the dock: %+v (composer %+v)", key, composer)
	}
	if err := tt.Click("Jump to latest"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if !a.transcripts["w"].AtEnd() {
		t.Fatal("the jump key did not bring the log to its end")
	}
	if _, ok := tt.Find("Jump to latest"); ok {
		t.Fatal("the jump key stayed at the end")
	}
	// The chip, when it shows, takes its place.
	for range 10 {
		tt.Scroll(ui.Point{X: 700, Y: 400}, 0, -2000)
	}
	frames(tt, o)
	o.rows["w"] = append(o.rows["w"], Row{Key: "x", Kind: "you", Text: "From the phone"})
	o.rowRevision("w").Set(1)
	a.bumpData()
	frames(tt, o)
	if _, ok := tt.Find("Jump to latest"); ok || !tt.HasExactText("↓ New message") {
		t.Fatalf("with the chip showing, the jump key shows too: %q", tt.Texts())
	}
}
