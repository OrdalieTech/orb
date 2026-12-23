package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The live list says the step under way in the present, the newest of several with the rest beside
// it, never counting verbs; waiting on background work it says 待機 and `waiting on` the newest
// task, whose time it shows.
func TestLiveLineSaysTheStepInThePresent(t *testing.T) {
	now := time.Now().UnixMilli()
	tools := &Tab{Busy: true, Processes: []Process{
		{ID: "tool:t1", Kind: "tool", Verb: "editing", Target: "sidebar.go", State: "running", Started: now - 9000},
		{ID: "tool:t2", Kind: "tool", Verb: "running", Target: "go test ./...", State: "running", Started: now - 4000},
		{ID: "tool:t3", Kind: "tool", Verb: "running", Target: "go vet ./...", State: "running", Started: now - 2000},
	}}
	if got := liveOf(tools, collectTabActivity(tools, nil)); got.current.line() != "running go vet ./..." || got.current.Key != "t3" || len(got.beside) != 2 || got.stamp != "working" || got.since != now-2000 {
		t.Fatalf("three tools: %+v", got)
	}
	// A view that still sends the past tense reads in the present.
	old := &Tab{Busy: true, Since: now - 60_000, Processes: []Process{{ID: "t1", Kind: "tool", Verb: "ran", Target: "make check", State: "running"}}}
	if got := liveOf(old, collectTabActivity(old, nil)); got.current.line() != "running make check" || len(got.beside) != 0 || got.since != now-60_000 {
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
		if got := liveOf(&c.tab, collectTabActivity(&c.tab, nil)); got.text != c.want || len(got.beside) != 0 {
			t.Errorf("%+v: %+v, want %q", c.tab, got, c.want)
		}
	}
	// What ended is listed when it began in this run, before what still runs.
	ended := &Tab{Busy: true, Since: now - 60_000, Processes: []Process{
		{ID: "j1", Kind: "job", Target: "yesterday's", State: "completed", Started: now - 90_000},
		{ID: "j2", Kind: "job", Target: "gh run watch", State: "running", Started: now - 50_000},
		{ID: "j3", Kind: "job", Target: "npm run build", State: "failed", Started: now - 40_000},
	}}
	if got := liveOf(ended, collectTabActivity(ended, nil)).beside; len(got) != 2 || got[0].Key != "j3" || got[1].Key != "j2" {
		t.Fatalf("ended jobs: %+v", got)
	}

	waiting := &Tab{Busy: true, Waiting: true, Processes: []Process{
		{ID: "j0", Kind: "job", Verb: "job", Target: "npm run build", State: "running", Started: now - 120_000},
		{ID: "j1", Kind: "job", Verb: "job", Target: "gh run watch 4821", State: "running", Started: now - 90_000},
	}}
	if got := liveOf(waiting, collectTabActivity(waiting, nil)); got.stamp != "idle" || got.text != "waiting on gh run watch 4821" || len(got.beside) != 2 || got.since != now-90_000 {
		t.Fatalf("waiting: %+v", got)
	}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "w", Title: "Work", Peer: self, Loaded: true, Busy: true, Waiting: true, Processes: waiting.Processes}}}, Home{Machines: machines(0)},
		map[string][]Row{"w": {{Key: "u", Kind: "you", Text: "ship it"}, {Key: "m", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Pushed; I'll watch CI."}}}}}})
	a := testApp(t, o)
	a.show("w")
	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, o)
	for _, want := range []string{"待機", "waiting on gh run watch 4821", "npm run build", "gh run watch 4821"} {
		if !tt.HasExactText(want) {
			t.Fatalf("waiting shows no %q: %q", want, tt.Texts())
		}
	}
}

// What runs beside the steps shows at most 4 rows, the newest last, then +N more opens the rest; a
// row opens to all it was given.
func TestBesideRowsCap(t *testing.T) {
	var jobs []Process
	for i := range 6 {
		jobs = append(jobs, Process{ID: fmt.Sprintf("j%d", i), Kind: "job", Verb: "job", Target: fmt.Sprintf("watch %d", i), Detail: "tick", State: "running", Started: time.Now().UnixMilli() - 5000})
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
	if err := tt.Click("watch 3"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if !tt.HasExactText("tick") {
		t.Fatalf("a job's row did not open: %q", tt.Texts())
	}
	o.state.Tabs[0].Processes = jobs[1:]
	app.bumpData()
	frames(tt, o)
	if tt.HasExactText("watch 0") {
		t.Fatalf("a job the view dropped stayed: %q", tt.Texts())
	}
	// The next run's rows fold again, however this one's were left.
	for _, busy := range []bool{false, true} {
		o.state.Tabs[0].Busy, o.state.Tabs[0].Processes = busy, jobs
		app.bumpData()
		frames(tt, o)
	}
	if !tt.HasExactText("+2 more") {
		t.Fatalf("the next run kept the last one's rows open: %q", tt.Texts())
	}
}

// A question put off is a line at the end of the log that reopens it; esc stops a run.
func TestQuestionPutOffAndEscape(t *testing.T) {
	tab := Tab{ID: "w", Title: "Work", Peer: self, Loaded: true, Busy: true, Ask: &Ask{ID: "q", Title: "Which database?", Choices: []string{"staging"}}}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(0)}, map[string][]Row{"w": {{Key: "u", Kind: "you", Text: "migrate"}}})
	sent := sentLines(t, o)
	a := testApp(t, o)
	a.later = map[string]string{"w": "q"}
	a.show("w")
	tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{ReduceMotion: true})
	frames(tt, o)
	log := a.transcripts["w"].Element.Bounds()
	line, ok := tt.Find("Which database?")
	if !ok || line.Y < log.Y || line.Y+line.H > log.Y+log.H || tt.HasExactText("staging") {
		t.Fatalf("the question put off is not a line in the log: %v in %v, %q", line, log, tt.Texts())
	}
	if err := tt.Click("Which database?"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if !tt.HasExactText("staging") {
		t.Fatalf("its line did not reopen the question: %q", tt.Texts())
	}
	o.state.Tabs[0].Ask = nil
	a.bumpData()
	frames(tt, o)
	tt.Key(0, ui.KeyEscape)
	if !slices.ContainsFunc(sent(), func(m map[string]any) bool { return m["do"] == "abort" && m["tab"] == "w" }) {
		t.Fatal("esc did not stop the run")
	}
}

// What is sent during a run waits at the end of the log as the person's bubble, oldest first,
// `queued` or `steering` under it; ⌘⏎ queues and ⏎ steers.
func TestQueuedMessagesWaitInTheLog(t *testing.T) {
	texts := []string{"Also bump the version\nand tag it", "Use the staging bucket", "Then open the PR", "and ping me"}
	tab := Tab{ID: "w", Title: "Work", Peer: self, Loaded: true, Busy: true, Since: time.Now().UnixMilli() - 5000}
	for i, text := range texts {
		tab.Queued = append(tab.Queued, Queued{Text: text, Steer: i == 1})
	}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(0)}, map[string][]Row{"w": {{Key: "u", Kind: "you", Text: "release it"}}})
	sent := sentLines(t, o)
	a := testApp(t, o)
	a.show("w")
	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, o)
	above, _ := tt.Find("thinking")
	for _, want := range texts {
		r, ok := tt.Find(want)
		if !ok || r.Y <= above.Y {
			t.Fatalf("%q is not under what is before it: %v, %v: %q", want, r, above, tt.Texts())
		}
		above = r
	}
	if !tt.HasExactText("steering") || !tt.HasExactText("queued") {
		t.Fatalf("nothing says when they land: %q", tt.Texts())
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

// scrollLog scrolls the log by dy, up when negative, further than any test's log.
func scrollLog(tt *ui.Tester, o *Orb, dy float32) {
	for range 20 {
		tt.Scroll(ui.Point{X: 700, Y: 400}, 0, dy)
	}
	frames(tt, o)
}

// An answer whose run ended below while the log was scrolled up puts the unread dot on the jump
// key, which then goes to its start; one followed to its end puts none, and sending clears it.
func TestJumpKeyCarriesTheNewAnswer(t *testing.T) {
	before := append(longAnswer(30), Row{Key: "u2", Kind: "you", Text: "And the risks?"})
	rows := slices.Clone(before)
	for i := range 20 {
		rows = append(rows, Row{Key: fmt.Sprintf("n%d.0", i), Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: fmt.Sprintf("Risk %d.", i)}}}})
	}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "w", Title: "Work", Peer: self, Loaded: true, Busy: true, Streaming: true}}}, Home{Machines: machines(0)}, map[string][]Row{"w": rows})
	a := testApp(t, o)
	a.show("w")
	tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{ReduceMotion: true})
	frames(tt, o)
	busy := func(on bool) {
		o.state.Tabs[0].Busy, o.state.Tabs[0].Streaming = on, on
		a.bumpData()
		frames(tt, o)
	}
	dotted := func() bool { _, ok := tt.Find("New below"); return ok }
	busy(false)
	if _, ok := tt.Find("Jump to latest"); ok || a.newMsg["w"] != "" {
		t.Fatal("an answer followed to its end left something new below")
	}
	busy(true)
	scrollLog(tt, o, -2000)
	if dotted() {
		t.Fatal("the dot shows before anything new")
	}
	busy(false)
	if !dotted() {
		t.Fatalf("a run that ended below put no dot: %q", a.newMsg["w"])
	}
	if err := tt.Click("Jump to latest"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	start, ok := tt.Find("Risk 0.")
	if log := a.transcripts["w"].Element.Bounds(); !ok || start.Y < log.Y || start.Y > log.Y+60 {
		t.Fatalf("the click did not bring the answer's first line under the header: %+v in %+v", start, log)
	}
	if dotted() {
		t.Fatal("the dot stayed once the answer was seen")
	}
	busy(true)
	scrollLog(tt, o, -2000)
	busy(false)
	a.sendFrom(o.tab("w"), nil, "thanks")
	a.bump()
	frames(tt, o)
	if a.newMsg["w"] != "" {
		t.Fatal("sending a message left the dot")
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

// Nothing sits between the log and the composer, and no blank band: the last line is right above
// the live line while a run waits on background work, and right above the composer at rest,
// whatever the answer's length or the window's width.
func TestLogEndsAtTheComposer(t *testing.T) {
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
			composer, _ := tt.Find("Message, or / for commands")
			below := composer
			if waiting {
				composer, _ = tt.Find("Steer the run, or ⌘⏎ to queue for its end")
				below, _ = tt.Find("待機")
			}
			if log := a.transcripts["w"].Element.Bounds(); composer.Y-(log.Y+log.H) > 30 {
				t.Fatalf("%v wide, waiting %v: something sits between the log %v and the composer %v", width, waiting, log, composer)
			}
			// The bubble's padding, the turn's and the log's end.
			if gap := below.Y - (last.Y + last.H); gap > 60 {
				t.Fatalf("%v wide, waiting %v: %v blank under the last line", width, waiting, gap)
			}
		}
	}
}

// Messages arriving from elsewhere while the log is scrolled up put the dot on the jump key, which
// goes to the first; one sent from here that lands later does not, nor any while the log follows
// its end.
func TestMessagesFromElsewherePutTheDot(t *testing.T) {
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
	arrive(Row{Key: "e0", Kind: "you", Text: "From the phone: and the changelog?"})
	if a.newMsg["w"] != "" {
		t.Fatal("a message at the end of the log counts as new below")
	}
	scrollLog(tt, o, -2000)
	arrive(Row{Key: "e1", Kind: "you", Text: "From the phone: also bump the version"})
	arrive(Row{Key: "e2", Kind: "peer", Exchange: &Exchange{Dir: "in", Scope: "peer", Who: "Chief of staff", Peer: "orb:PEER000", Session: "s", Text: "Can you look at the release?"}})
	if _, ok := tt.Find("New below"); !ok || a.newMsg["w"] != "e1" {
		t.Fatalf("messages from elsewhere while scrolled up: new %q, dot %v", a.newMsg["w"], ok)
	}
	if err := tt.Click("Jump to latest"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	// Near the end of the log, the first arrival comes as far up as the end lets it: on screen.
	first, ok := tt.Find("From the phone: also bump the version")
	if log := a.transcripts["w"].Element.Bounds(); !ok || first.Y < log.Y || first.Y+first.H > log.Y+log.H {
		t.Fatalf("the click did not bring the first arrival on screen: %+v in %+v", first, log)
	}

	a.sendFrom(o.tab("w"), nil, "Queued from here")
	frames(tt, o)
	scrollLog(tt, o, -2000)
	arrive(Row{Key: "e3", Kind: "you", Text: "Queued from here"})
	if a.newMsg["w"] != "" {
		t.Fatal("a message sent from here counts as new as it landed")
	}
}

// Scrolled up from the end, a round key in the log's bottom right corner jumps to the latest; at
// the end it goes.
func TestJumpToLatest(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "w", Title: "Work", Peer: self, Loaded: true}}}, Home{Machines: machines(0)}, map[string][]Row{"w": longAnswer(30)})
	a := testApp(t, o)
	a.show("w")
	tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{ReduceMotion: true})
	frames(tt, o)
	if _, ok := tt.Find("Jump to latest"); ok {
		t.Fatal("the jump key shows at the end of the log")
	}
	scrollLog(tt, o, -2000)
	key, ok := tt.Find("Jump to latest")
	log := a.transcripts["w"].Element.Bounds()
	if !ok || key.W != 32 || key.H != 32 || key.X+key.W != log.X+log.W-16 || key.Y+key.H != log.Y+log.H-16 {
		t.Fatalf("scrolled up, no round key 16 from the log's corner: %+v in %+v", key, log)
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
}
