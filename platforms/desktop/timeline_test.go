package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"image/color"
	"math"
	"os"
	"sync"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func timedSteps(n int) []timelineStep {
	out := make([]timelineStep, n)
	for i := range out {
		out[i] = timelineStep{verb: "ran", ms: int64(400 + 100*(i%5))}
	}
	return out
}

// The run timeline draws at most the last 10 steps; a longer run comes in as a 28px dashed run-in
// standing for the earlier ones, and a live last segment stays amber.
func TestRunTimelineDrawsTheLastTenSteps(t *testing.T) {
	const left, right, floor = 4, 596, 76
	for _, n := range []int{1, 7, 10} {
		tl := layTimeline(timedSteps(n), 0, left, right, floor)
		if tl.cut != 0 || len(tl.steps) != n || len(tl.xs) != n+1 || tl.xs[0] != left || math.Abs(float64(tl.xs[n]-right)) > 0.01 {
			t.Fatalf("%d steps: cut %d, %d drawn, xs %v", n, tl.cut, len(tl.steps), tl.xs)
		}
	}

	all := timedSteps(36)
	tl := layTimeline(all, 0, left, right, floor)
	if tl.cut != 26 || len(tl.steps) != timelineCap || &tl.steps[0] != &all[26] {
		t.Fatalf("36 steps: cut %d, %d drawn", tl.cut, len(tl.steps))
	}
	if tl.xs[0] != left+timelineRunIn || math.Abs(float64(tl.xs[timelineCap]-right)) > 0.01 {
		t.Fatalf("the last 10 take the width after the run-in: xs %v", tl.xs)
	}

	now := time.Now()
	live := timedSteps(36)
	live[35] = timelineStep{verb: "ran", started: now.UnixMilli() - 2000}
	tl = layTimeline(live, now.UnixMilli(), left, right, floor)
	if !tl.running || tl.steps[timelineCap-1].started == 0 || tl.ms[timelineCap-1] != 2000 {
		t.Fatalf("a live last step: running %v, ms %v", tl.running, tl.ms)
	}

	// Drawn: dashes of meta on the run-in, 2 on and 3 off, and the live segment in amber.
	tt := ui.NewTesterWith(func() {
		ui.Row().Style(s.Width(600), s.Height(30), s.Background(light.panel)).Children(func() {
			runTimeline("live", live, false, false, light.panel)
		})
	}, 600, 40, ui.TesterOptions{Now: now})
	tt.SetScale(2)
	tt.Frame()
	img := tt.Image()
	at := func(x, y float32) [3]uint32 {
		r, g, b, _ := img.At(int(x*2), int(y*2)).RGBA()
		return [3]uint32{r >> 8, g >> 8, b >> 8}
	}
	rgb := func(c s.Color) [3]uint32 { return [3]uint32{uint32(c.R), uint32(c.G), uint32(c.B)} }
	near := func(got, want [3]uint32) bool {
		for i := range got {
			if d := int(got[i]) - int(want[i]); d < -24 || d > 24 {
				return false
			}
		}
		return true
	}
	y := float32(6.25)
	if got := at(5, y); !near(got, rgb(light.meta)) {
		t.Fatalf("no dash of the run-in at its start: %v, want meta %v", got, rgb(light.meta))
	}
	if got := at(7.5, y); !near(got, rgb(light.panel)) {
		t.Fatalf("no gap between dashes: %v", got)
	}
	drawn := layTimeline(live, now.UnixMilli(), 4, 596, floor)
	mid := (drawn.xs[timelineCap-1] + drawn.xs[timelineCap]) / 2
	if got := at(mid, y); !near(got, rgb(light.amber)) {
		t.Fatalf("the live last segment is %v, want amber %v", got, rgb(light.amber))
	}
}

// sentLines records what the app sends to `orb app`, answering asks with nothing.
func sentLines(t *testing.T, o *Orb) func() []map[string]any {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	o.in = w
	t.Cleanup(func() { _ = w.Close() })
	var (
		mu   sync.Mutex
		sent []map[string]any
	)
	go func() {
		defer r.Close()
		lines := bufio.NewScanner(r)
		for lines.Scan() {
			var in map[string]any
			if json.Unmarshal(lines.Bytes(), &in) != nil {
				continue
			}
			mu.Lock()
			sent = append(sent, in)
			mu.Unlock()
			if id, _ := in["id"].(string); id != "" {
				b, _ := json.Marshal(map[string]any{"t": "reply", "id": id})
				o.heard(b)
			}
		}
	}()
	return func() []map[string]any {
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]any(nil), sent...)
	}
}

// Pressing earlier messages never moves what is on screen: it says it is loading and cannot be
// pressed again, the older rows come in above with the row on screen where it was, and after
// 10 s with nothing it can be pressed again.
func TestEarlierMessagesKeepWhatIsOnScreen(t *testing.T) {
	turn := func(prefix string, i int) []Row {
		return []Row{
			{Key: fmt.Sprintf("%s-u%02d", prefix, i), Kind: "you", Text: fmt.Sprintf("%s question %02d", prefix, i)},
			{Key: fmt.Sprintf("%s-m%02d", prefix, i), Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: fmt.Sprintf("%s answer %02d, a line long enough to read as an answer.", prefix, i)}}}},
		}
	}
	var rows []Row
	for i := range 30 {
		rows = append(rows, turn("Recent", i)...)
	}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Title: "Long", Peer: self, Loaded: true, Earlier: true}}},
		Home{Machines: machines(0)}, map[string][]Row{"x": rows})
	sent := sentLines(t, o)
	earlierSent := func() (n int) {
		for _, m := range sent() {
			if m["do"] == "earlier" {
				n++
			}
		}
		return n
	}
	a := testApp(t, o)
	a.navMode = "sidebar"
	tt := ui.NewTester(a.view, 1280, 820)
	a.show("x")
	frames(tt, o)
	for range 40 {
		tt.Scroll(ui.Point{X: 900, Y: 400}, 0, -2000)
	}
	frames(tt, o)
	if _, ok := tt.Find("earlier messages"); !ok {
		t.Fatalf("scrolled to the top, no earlier messages: %q", tt.Texts())
	}
	before, ok := tt.Find("Recent question 01")
	if !ok {
		t.Fatal("the second turn is not on screen at the top")
	}

	if err := tt.Click("earlier messages"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if !tt.HasText("Loading earlier messages") || earlierSent() != 1 {
		t.Fatalf("after the press: %d asks, texts %q", earlierSent(), tt.Texts())
	}
	_ = tt.Click("Loading earlier messages")
	frames(tt, o)
	if n := earlierSent(); n != 1 {
		t.Fatalf("loading earlier messages could be pressed again: %d asks", n)
	}
	if now, _ := tt.Find("Recent question 01"); math.Abs(float64(now.Y-before.Y)) > 1 {
		t.Fatalf("the press moved what is on screen: %v to %v", before.Y, now.Y)
	}

	// The view answers with twenty older turns, above.
	var older []Row
	for i := range 20 {
		older = append(older, turn("Older", i)...)
	}
	o.rows["x"] = append(older, rows...)
	o.rowRevision("x").Set(1)
	a.bumpData()
	frames(tt, o)
	after, ok := tt.Find("Recent question 01")
	if !ok || math.Abs(float64(after.Y-before.Y)) > 1 {
		t.Fatalf("the row on screen moved as older ones came: %v to %v (shown %v)", before.Y, after.Y, ok)
	}
	if tt.HasText("Loading earlier messages") {
		t.Fatal("still loading once the older messages came")
	}

	// Asked again, nothing comes: after 10 s it can be pressed again.
	tt.Advance(2 * time.Second)
	for range 40 {
		tt.Scroll(ui.Point{X: 900, Y: 400}, 0, -2000)
	}
	frames(tt, o)
	if err := tt.Click("earlier messages"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if !tt.HasText("Loading earlier messages") {
		t.Fatal("the second press does not say it loads")
	}
	tt.Advance(earlierGiveUp)
	frames(tt, o)
	if tt.HasText("Loading earlier messages") || !tt.HasText("earlier messages") || earlierSent() != 2 {
		t.Fatalf("after 10 s with nothing: %d asks, texts %q", earlierSent(), tt.Texts())
	}
}

// A step list past 8 steps shows the last 8 and folds the earlier ones behind "N earlier steps",
// one click away; a failed step never hides behind the fold.
func TestStepListFoldsEarlierSteps(t *testing.T) {
	steps := func(n int) []Action {
		out := make([]Action, n)
		for i := range out {
			out[i] = Action{Key: fmt.Sprintf("s%02d", i), Verb: "bash", Did: "ran", Target: fmt.Sprintf("step %02d", i), MS: ms(100)}
		}
		return out
	}
	if got := foldedSteps(steps(8), false); len(got) != 8 {
		t.Fatalf("8 steps fold to %d", len(got))
	}
	all := steps(36)
	if got := foldedSteps(all, false); len(got) != 8 || got[0].Key != "s28" {
		t.Fatalf("36 steps show %d from %s", len(got), got[0].Key)
	}
	if got := foldedSteps(all, true); len(got) != 36 {
		t.Fatal("unfolded, the list does not show every step")
	}
	failed := steps(36)
	failed[3].Failed = true
	if got := foldedSteps(failed, false); len(got) != 36 {
		t.Fatal("a failed step hid behind the fold")
	}

	rows := []Row{{Key: "u", Kind: "you", Text: "go"}, {Key: "long", Kind: "run", Say: spoken("Ran 36 commands"), Actions: all}}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Title: "Long", Peer: self, Loaded: true}}}, Home{Machines: machines(0)}, map[string][]Row{"x": rows})
	a := testApp(t, o)
	a.expanded["x\x00long"] = true
	tt := ui.NewTester(a.view, 1280, 1400)
	a.show("x")
	frames(tt, o)
	if !tt.HasText("28 earlier steps") || tt.HasText("step 27") || !tt.HasText("step 28") || !tt.HasText("step 35") {
		t.Fatalf("folded list: %q", tt.Texts())
	}
	if err := tt.Click("28 earlier steps"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if tt.HasText("earlier steps") || !tt.HasText("step 00") {
		t.Fatalf("one click did not unfold the list: %q", tt.Texts())
	}
}

func TestAnswerWordsShareABubbleAndCodeBreaksOut(t *testing.T) {
	p := func(key, text string) Row {
		return Row{Key: key, Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: text}}}}
	}
	rows := []Row{
		{Key: "u", Kind: "you", Text: "go"},
		p("m1.0", "first words"), p("m1.1", "second words"),
		{Key: "m1.2", Kind: "md", Block: &Block{Type: "code", Text: "x := 1"}},
		p("m1.3", "after the code"), p("m2.0", "next message"),
	}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "x", Title: "Words", Peer: self, Loaded: true}}}, Home{Machines: machines(0)}, map[string][]Row{"x": rows})
	a := testApp(t, o)
	tt := ui.NewTester(a.view, 1280, 1000)
	tt.SetDark(false)
	a.show("x")
	frames(tt, o)
	find := func(text string) ui.Rect {
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("%q not drawn: %q", text, tt.Texts())
		}
		return r
	}
	first, second, code, after, next := find("first words"), find("second words"), find("x := 1"), find("after the code"), find("next message")
	img := tt.Image()
	at := func(x, y float32) color.RGBA { return img.RGBAAt(int(x), int(y)) }
	fill := func(c s.Color) color.RGBA { return color.RGBA{c.R, c.G, c.B, 255} }
	if got := at(first.X-5, (first.Y+first.H+second.Y)/2); got != fill(light.recessed) {
		t.Fatalf("two paragraphs of one message do not share a recessed bubble: %v", got)
	}
	// A bubble stops at 620; the code block runs on past it, to the column's edge.
	if got := at(first.X-15+650, code.Y+code.H/2); got != fill(light.raised) || code.W < 650 {
		t.Fatalf("the code block does not run the column's full width: %v, %+v", got, code)
	}
	if gap := next.Y - (after.Y + after.H); gap < 22+4-1 || gap > 22+4+1 {
		t.Fatalf("consecutive bubbles of one answer are %g apart, not 4", gap-22)
	}
	if got := at(after.X-5, (after.Y+after.H+next.Y)/2); got != fill(light.panel) {
		t.Fatalf("the next message does not start its own bubble: %v", got)
	}
}
