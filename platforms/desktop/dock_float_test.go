package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// codeAnswer is a long answer whose last block is code, under the person's message.
func codeAnswer(n int) []Row {
	rows := longAnswer(n)
	return append(rows, Row{Key: fmt.Sprintf("m%d.0", n), Kind: "md", Block: &Block{Type: "code", Lang: "go", Text: "func (b *Bucket) tryConsume(n uint32) bool {\n\tfor {\n\t\told := b.state.Load()\n\t\ttokens, at := unpack(old)\n\t\ttokens = refill(tokens, at, b.rate, b.burst)\n\t\tif tokens < n {\n\t\t\treturn false\n\t\t}\n\t\tif b.state.CompareAndSwap(old, pack(tokens-n, now())) {\n\t\t\treturn true\n\t\t}\n\t}\n}"}})
}

// floatApp is a conversation with a long answer, drawn at w×h.
func floatApp(t *testing.T, tab Tab, rows []Row, w, h float32) (*app, *ui.Tester, *Orb) {
	t.Helper()
	tab.ID, tab.Peer, tab.Loaded = "w", self, true
	if tab.Title == "" {
		tab.Title = "Release notes"
	}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(0)}, map[string][]Row{"w": rows})
	a := testApp(t, o)
	a.navMode, a.onboardDismissed = "sidebar", true
	a.show("w")
	tt := ui.NewTesterWith(a.view, w, h, ui.TesterOptions{Now: time.Now(), ReduceMotion: true})
	frames(tt, o)
	return a, tt, o
}

// The dock floats: the log's scroll area runs down to the composer and the dock lies over it,
// the pointer reaching the log through what the dock leaves empty; at rest, the log's last line
// clears the dock by 12.
func TestDockFloatsOverTheLog(t *testing.T) {
	now := time.Now().UnixMilli()
	a, tt, o := floatApp(t, Tab{Busy: true, Since: now - 5000, Queued: []Queued{{Text: "Then tag the release"}}}, longAnswer(30), 1280, 820)
	list := a.transcripts["w"]
	if list == nil || !list.Valid() {
		t.Fatal("no log")
	}
	log := list.Bounds()
	box := a.active.boxAt.Bounds()
	if log.Y+log.H < box.Y-0.5 {
		t.Fatalf("the log ends %v above the composer: a band between them", box.Y-(log.Y+log.H))
	}
	pill, ok1 := tt.Find("作業中")
	queued, ok2 := tt.Find("queued")
	if !ok1 || !ok2 {
		t.Fatalf("no pill or queued row: %q", tt.Texts())
	}
	if pill.Y < log.Y || queued.Y+queued.H > log.Y+log.H {
		t.Fatalf("the dock %v..%v is not over the log %v", pill, queued, log)
	}
	if gap := box.Y - (queued.Y + queued.H); gap < 6 || gap > 14 {
		t.Fatalf("the dock's last row is %v above the composer, want about 6 plus the row's own padding", gap)
	}
	// At rest, the last line clears the dock.
	last, ok := tt.Find("Paragraph 29 of the answer, long enough to wrap over a couple of lines in the reading column of the conversation.")
	if !ok {
		t.Fatalf("the last paragraph is not drawn: %q", tt.Texts())
	}
	if gap := pill.Y - 6 - (last.Y + last.H); gap < 11 {
		t.Fatalf("the last line is %v from the dock, want it clear by 12", gap)
	}
	// The wheel over the dock's empty sides scrolls the log under it.
	at := a.chatScrollFor("w")
	before := at.Y()
	tt.Scroll(ui.Point{X: log.X + 40, Y: pill.Y + pill.H/2}, 0, -300)
	frames(tt, o)
	if at.Y() >= before {
		t.Fatalf("the wheel beside the pill did not scroll the log: %v then %v", before, at.Y())
	}
}

// The bottom of a conversation, in light and dark, into ORB_DOCK_SHOT_DIR: the chip over text after
// a run ended scrolled up, the pill while an answer streams over code, queued rows under a
// process list of four, a narrow window, and a split pane.
func TestDockFloatShots(t *testing.T) {
	dir := os.Getenv("ORB_DOCK_SHOT_DIR")
	if dir == "" {
		t.Skip("set ORB_DOCK_SHOT_DIR to draw the floating dock")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	procs := []Process{
		{ID: "a", Kind: "subagent", Verb: "scout", Target: "inspect the payments client", Detail: "read transport.go", State: "running", Started: now - 40_000},
		{ID: "b", Kind: "job", Verb: "job", Target: "go test -race ./internal/payments", State: "running", Started: now - 30_000},
		{ID: "c", Kind: "subagent", Verb: "reviewer", Target: "review the retry budget", State: "running", Started: now - 20_000},
		{ID: "d", Kind: "tool", Verb: "reading", Target: "internal/payments/retry.go", State: "running", Started: now - 9000},
		{ID: "e", Kind: "tool", Verb: "running", Target: "go vet ./...", State: "running", Started: now - 3000},
	}
	for _, dark := range []bool{false, true} {
		theme := map[bool]string{false: "light", true: "dark"}[dark]
		shoot := func(name string, a *app, tt *ui.Tester, o *Orb) {
			tt.SetScale(2)
			tt.SetDark(dark)
			a.bump()
			frames(tt, o)
			savePNG(t, filepath.Join(dir, name+"-"+theme+".png"), tt.Image())
		}
		// The chip over text: the run ends while the log is scrolled up.
		a, tt, o := floatApp(t, Tab{Busy: true, Streaming: true}, longAnswer(30), 1280, 800)
		for range 3 {
			tt.Scroll(ui.Point{X: 900, Y: 400}, 0, -500)
		}
		frames(tt, o)
		o.state.Tabs[0].Busy, o.state.Tabs[0].Streaming = false, false
		a.bumpData()
		frames(tt, o)
		shoot("chip-over-text", a, tt, o)

		// The chip over code: a long answer ending in code finished, its start off screen.
		a, tt, o = floatApp(t, Tab{Busy: true, Streaming: true}, codeAnswer(10), 1280, 800)
		o.state.Tabs[0].Busy, o.state.Tabs[0].Streaming = false, false
		a.bumpData()
		frames(tt, o)
		tt.Scroll(ui.Point{X: 900, Y: 400}, 0, -90)
		frames(tt, o)
		shoot("chip-over-code", a, tt, o)

		// The pill while an answer streams, over code.
		a, tt, o = floatApp(t, Tab{Busy: true, Streaming: true, Since: now - 64_000}, codeAnswer(6), 1280, 800)
		tt.Scroll(ui.Point{X: 900, Y: 400}, 0, -90)
		frames(tt, o)
		shoot("pill-streaming", a, tt, o)

		// Queued rows under a process list of four (the fifth behind +1 more).
		a, tt, o = floatApp(t, Tab{Busy: true, Since: now - 64_000, Processes: procs,
			Queued: []Queued{{Text: "Then open the PR"}, {Text: "Use the staging bucket", Steer: true}}}, longAnswer(12), 1280, 800)
		tt.Scroll(ui.Point{X: 900, Y: 400}, 0, -260) // scrolled up: the log goes on under the dock
		frames(tt, o)
		shoot("queued-and-processes", a, tt, o)

		// The band of the person's last message over text scrolling under it.
		a, tt, o = floatApp(t, Tab{}, longAnswer(30), 1280, 800)
		tt.Scroll(ui.Point{X: 900, Y: 400}, 0, -110)
		frames(tt, o)
		shoot("band-over-text", a, tt, o)

		// The top of a long conversation: earlier messages, then its first message under the header.
		a, tt, o = floatApp(t, Tab{Earlier: true}, longAnswer(30), 1280, 800)
		for range 20 {
			tt.Scroll(ui.Point{X: 900, Y: 400}, 0, -2000)
		}
		frames(tt, o)
		shoot("log-top", a, tt, o)

		// The assets tray open: the dock floats over the log, above the tray.
		rows := append(longAnswer(10), Row{Key: "m10.0", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Wrote "}, {Text: "notes/release-0.36.md", Code: true}, {Text: " and "}, {Text: "docs/limits.png", Code: true}, {Text: "."}}}})
		a, tt, o = floatApp(t, Tab{Busy: true, Since: now - 64_000, CWD: "/home/me/orb", Queued: []Queued{{Text: "Then open the PR"}}}, rows, 1280, 800)
		if a.assetsOpen == nil {
			a.assetsOpen = map[string]bool{}
		}
		a.assetsOpen["w"] = true
		a.bumpData()
		frames(tt, o)
		shoot("assets-open", a, tt, o)

		// A narrow window, the pill and a queued row.
		a, tt, o = floatApp(t, Tab{Busy: true, Since: now - 64_000, Processes: procs[3:], Queued: []Queued{{Text: "Then open the PR"}}}, codeAnswer(8), 640, 480)
		shoot("narrow", a, tt, o)

		// A split pane: the conversation beside another.
		a, tt, o = floatApp(t, Tab{Busy: true, Streaming: true, Since: now - 64_000}, longAnswer(12), 1440, 800)
		o.state.Tabs = append(o.state.Tabs, Tab{ID: "x", Title: "Docs pass", Peer: self, Loaded: true})
		o.rows["x"] = longAnswer(4)
		a.bumpData()
		frames(tt, o)
		a.place(a.active, "right", "x", false)
		a.show("w")
		frames(tt, o)
		shoot("split", a, tt, o)
	}
}
