package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// workTab is one conversation holding rows, shown at 1280x820.
func workTab(t *testing.T, rows []Row, busy bool, opts ui.TesterOptions) (*app, *ui.Tester, *Orb) {
	t.Helper()
	tab := Tab{ID: "w", Title: "Work", Peer: self, Loaded: true, Busy: busy}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{}, map[string][]Row{tab.ID: rows})
	a := testApp(t, o)
	a.show(tab.ID)
	tt := ui.NewTesterWith(a.view, 1280, 820, opts)
	frames(tt, o)
	return a, tt, o
}

func TestWorkLineSaysTheViewsSentenceInPlace(t *testing.T) {
	rows := []Row{
		{Key: "u", Kind: "you", Text: "Make it lock-free"},
		{Key: "r1", Kind: "run", Say: []Span{{Text: "Read 3 files, edited "}, {Text: "bucket.go", Code: true}, {Text: ", ran tests twice"}},
			Passed: 42, MS: 11_400, Actions: []Action{
				{Key: "a1", Verb: "read", Did: "read", Target: "bucket.go", MS: ms(200)},
				{Key: "a2", Verb: "bash", Did: "ran", Target: "go test -v ./...", Result: "96 ln", MS: ms(11_200)},
			}},
		{Key: "m1", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Packed into one word."}}}},
		{Key: "r2", Kind: "run", Say: spoken("Ran the benchmark"), MS: 6_100, Actions: []Action{{Key: "b1", Verb: "bash", Did: "ran", Target: "go test -bench .", MS: ms(6_100)}}},
		{Key: "m2", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Twelve times faster."}}}},
	}
	_, tt, _ := workTab(t, rows, false, ui.TesterOptions{})
	for _, want := range []string{"Read 3 files, edited bucket.go, ran tests twice", "42 passed", "11.4s", "Ran the benchmark", "6.1s"} {
		if !tt.HasExactText(want) {
			t.Fatalf("missing %q: %q", want, tt.Texts())
		}
	}
	// Each run sits where it happened: the benchmark's line between the two pieces of prose.
	first, _ := tt.Find("Packed into one word.")
	bench, _ := tt.Find("Ran the benchmark")
	last, _ := tt.Find("Twelve times faster.")
	if !(first.Y < bench.Y && bench.Y < last.Y) {
		t.Fatalf("work line out of place: %v %v %v", first, bench, last)
	}
	// Collapsed, a line carries no stamp, no timeline and no step.
	if tt.HasExactText("承認") || tt.HasExactText("go test -v ./...") {
		t.Fatalf("collapsed line shows its steps or stamp: %q", tt.Texts())
	}
	if err := tt.Click("Read 3 files, edited bucket.go, ran tests twice"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	// Opened: the steps, past-tense verbs, and 承認 for the passing test run.
	for _, want := range []string{"go test -v ./...", "ran", "read", "承認", "11.2s"} {
		if !tt.HasExactText(want) {
			t.Fatalf("opened list misses %q: %q", want, tt.Texts())
		}
	}
}

func TestFailedWorkLineOpensItselfAndStaysAsLeft(t *testing.T) {
	r := Row{Key: "r", Kind: "run", Say: spoken("Ran tests"), Failed: 2, Open: true, Actions: []Action{
		{Key: "x", Verb: "bash", Did: "ran", Target: "go test ./internal/gateway", Result: "exit 1", Failed: true, MS: ms(3_000)},
	}}
	a, tt, o := workTab(t, []Row{{Key: "u", Kind: "you", Text: "test it"}, r}, false, ui.TesterOptions{})
	if !tt.HasExactText("go test ./internal/gateway") || !tt.HasExactText("2 failed") || !tt.HasExactText("失敗") {
		t.Fatalf("failed run did not open itself: %q", tt.Texts())
	}
	if err := tt.Click("Ran tests"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if tt.HasExactText("go test ./internal/gateway") || a.workOpen("w", r, false) {
		t.Fatalf("closing a failed run did not hold: %q", tt.Texts())
	}
}

// The turn's last work line is live: it says what is done and the run's time, its step list open
// under it with the step under way last, in the present. When prose follows, it folds to its quiet
// line and the end of the log says what goes on; when the run ends nothing does.
func TestLiveWorkLine(t *testing.T) {
	now := time.Now().UnixMilli()
	you := Row{Key: "u", Kind: "you", Text: "go"}
	live := Row{Key: "r", Kind: "run", Live: true, Now: "go test -race ./internal/gateway", Actions: []Action{
		{Key: "b", Verb: "bash", Did: "ran", Target: "go test -race ./internal/gateway", Live: true, Started: now - 4_000},
	}}
	a, tt, o := workTab(t, []Row{you}, true, ui.TesterOptions{})
	set := func(rows ...Row) {
		o.rows["w"] = rows
		rev := o.rowRevision("w")
		rev.Set(rev.Peek() + 1)
		frames(tt, o)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasExactText("thinking") || !tt.HasExactText("作業中") {
		t.Fatalf("before the first tool, no live line: %q", tt.Texts())
	}
	const step = "running go test -race ./internal/gateway"
	set(you, live)
	if !tt.HasExactText(step) || tt.HasExactText("thinking") {
		t.Fatalf("the first step is not under the live line: %q", tt.Texts())
	}
	live.Say = spoken("Edited 6 files")
	var done []Action
	for i := range 6 {
		done = append(done, Action{Key: fmt.Sprintf("e%d", i), Verb: "edit", Did: "edited", Target: fmt.Sprintf("f%d.go", i), Result: "+9 -2", MS: ms(800)})
	}
	live.Actions = append(done, live.Actions...)
	set(you, live)
	if !tt.HasExactText("Edited 6 files") || !tt.HasExactText("+2 earlier") || tt.HasExactText("f1.go") || !tt.HasExactText("f2.go") {
		t.Fatalf("the live list is not the last steps behind +2 earlier: %q", tt.Texts())
	}
	last, _ := tt.Find("f4.go")
	current, _ := tt.Find(step)
	if current.Y <= last.Y {
		t.Fatalf("the step under way is not last: %v then %v", last, current)
	}
	// Between two steps, the list says it thinks, so it keeps its height.
	idle := live
	idle.Live, idle.Actions = false, done
	set(you, idle)
	if between, ok := tt.Find("thinking"); !ok || between.Y != current.Y {
		t.Fatalf("between two steps: %v, want it at %v: %q", between, current, tt.Texts())
	}
	prose := Row{Key: "m", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Both limiters agree."}}}}
	o.state.Tabs[0].Streaming = true
	set(you, idle, prose)
	if tt.HasExactText("f4.go") || !tt.HasExactText("Edited 6 files") || !tt.HasExactText("writing") {
		t.Fatalf("prose did not fold the group into its line: %q", tt.Texts())
	}
	o.state.Tabs[0].Streaming, o.state.Tabs[0].Busy = false, false
	set(you, idle, prose)
	if tt.HasExactText("writing") || tt.HasExactText("作業中") {
		t.Fatalf("at rest something still runs: %q", tt.Texts())
	}

	// A run that ends on its steps folds them, unless someone opened them.
	for _, opened := range []bool{false, true} {
		o.state.Tabs[0].Busy = true
		delete(a.expanded, "w\x00r")
		a.bumpData()
		set(you, live)
		if opened {
			for range 2 {
				if err := tt.Click("Edited 6 files"); err != nil {
					t.Fatal(err)
				}
				frames(tt, o)
			}
		}
		o.state.Tabs[0].Busy = false
		a.bumpData()
		set(you, idle)
		if tt.HasExactText("f4.go") != opened {
			t.Fatalf("opened by the person %v, the ended run shows its steps: %v", opened, !opened)
		}
	}
}

// The log stays at its end while the live list grows; scrolled up, neither its growth nor its
// folding moves what is being read.
func TestLiveListKeepsTheLogsPlace(t *testing.T) {
	rows := append(longAnswer(30), Row{Key: "u2", Kind: "you", Text: "go"})
	a, tt, o := workTab(t, rows, true, ui.TesterOptions{ReduceMotion: true})
	set := func(more ...Row) {
		o.rows["w"] = append(rows[:len(rows):len(rows)], more...)
		rev := o.rowRevision("w")
		rev.Set(rev.Peek() + 1)
		frames(tt, o)
	}
	run := Row{Key: "r", Kind: "run", Live: true, Say: spoken("Read some files")}
	grow := func(n int) {
		for range n {
			run.Actions = append(run.Actions, Action{Key: fmt.Sprintf("s%d", len(run.Actions)), Verb: "read", Did: "read", Target: "a.go", MS: ms(100)})
			set(run)
		}
	}
	grow(6)
	if !a.transcripts["w"].AtEnd() {
		t.Fatal("the log left its end as the live list grew")
	}
	tt.Scroll(ui.Point{X: 700, Y: 400}, 0, -900)
	frames(tt, o)
	var read string
	var at ui.Rect
	log := a.transcripts["w"].Element.Bounds()
	for _, s := range tt.Texts() {
		if r, ok := tt.Find(s); ok && strings.HasPrefix(s, "Paragraph") && r.Y > log.Y+60 {
			read, at = s, r
			break
		}
	}
	if read == "" {
		t.Fatalf("nothing to read scrolled up: %q", tt.Texts())
	}
	still := func(when string) {
		t.Helper()
		if r, ok := tt.Find(read); !ok || r.Y != at.Y {
			t.Fatalf("%s moved what is being read: %v then %v", when, at, r)
		}
	}
	grow(3)
	still("the live list growing")
	run.Live = false
	set(run, Row{Key: "m", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Done."}}}})
	still("the group folding")
	o.state.Tabs[0].Busy = false
	a.bumpData()
	frames(tt, o)
	still("the run ending")
}

func TestStepListCutsToItsEndUnderReducedMotion(t *testing.T) {
	rows := []Row{
		{Key: "u", Kind: "you", Text: "go"},
		{Key: "r", Kind: "run", Say: spoken("Read 2 files"), Actions: []Action{
			{Key: "a", Verb: "read", Did: "read", Target: "a.go", MS: ms(100)}, {Key: "b", Verb: "read", Did: "read", Target: "b.go", MS: ms(100)},
		}},
		{Key: "m", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "After the steps."}}}},
	}
	gap := func(tt *ui.Tester) float32 {
		line, _ := tt.Find("Read 2 files")
		after, _ := tt.Find("After the steps.")
		return after.Y - line.Y
	}
	for _, still := range []bool{true, false} {
		_, tt, o := workTab(t, rows, false, ui.TesterOptions{ReduceMotion: still})
		closed := gap(tt)
		if err := tt.Click("Read 2 files"); err != nil {
			t.Fatal(err)
		}
		drain(o)
		tt.Advance(60 * time.Millisecond)
		tt.Frame()
		early := gap(tt)
		tt.Advance(600 * time.Millisecond)
		tt.Frame()
		open := gap(tt)
		if open <= closed {
			t.Fatalf("reduce=%v: the list did not open: %v -> %v", still, closed, open)
		}
		if still && early != open {
			t.Fatalf("under reduced motion the list moved: %v at 60 ms, %v at its end", early, open)
		}
		// ponytail: with motion, only check the list never shrinks on its way open. Whether it is
		// still mid-ease at 60 ms depends on wall time the click's work takes, which a loaded CI
		// runner can stretch past the 180 ms ease; the cut under reduced motion above is exact.
		if !still && !(early > closed && early <= open) {
			t.Fatalf("the list did not open with motion: %v, %v at 60 ms, %v at its end", closed, early, open)
		}
	}
}
