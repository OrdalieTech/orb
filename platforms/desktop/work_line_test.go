package main

import (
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
	if tt.HasExactText("go test ./internal/gateway") || a.workOpen("w", r) {
		t.Fatalf("closing a failed run did not hold: %q", tt.Texts())
	}
}

func TestLiveWorkLineListsOnlyWhatIsDone(t *testing.T) {
	now := time.Now().UnixMilli()
	live := Row{Key: "r", Kind: "run", Live: true, Now: "go test -race ./internal/gateway", Actions: []Action{
		{Key: "b", Verb: "bash", Did: "ran", Target: "go test -race ./internal/gateway", Live: true, Started: now - 4_000},
	}}
	_, tt, o := workTab(t, []Row{{Key: "u", Kind: "you", Text: "go"}, live}, true, ui.TesterOptions{})
	// Nothing done yet: no line; the running pill carries the step, in the present.
	texts := tt.Texts()
	n := 0
	for _, s := range texts {
		if strings.Contains(s, "go test -race ./internal/gateway") {
			n++
		}
	}
	if n != 1 || !tt.HasExactText("running go test -race ./internal/gateway") {
		t.Fatalf("the running step shows %d times: %q", n, texts)
	}
	live.Say = spoken("Edited tenant.go")
	live.Actions = append([]Action{{Key: "e", Verb: "edit", Did: "edited", Target: "tenant.go", Result: "+9 -2", MS: ms(800)}}, live.Actions...)
	o.rows["w"] = []Row{{Key: "u", Kind: "you", Text: "go"}, live}
	rev := o.rowRevision("w")
	rev.Set(rev.Peek() + 1)
	frames(tt, o)
	if !tt.HasExactText("Edited tenant.go") || tt.HasExactText("0.8s") {
		t.Fatalf("live line should say only what is done, with no total: %q", tt.Texts())
	}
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
