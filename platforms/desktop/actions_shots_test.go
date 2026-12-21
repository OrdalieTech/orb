package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The message menus (an answer's, the person's message's, a table's) drawn in the window, the ⋯
// a message shows under the pointer, and the pill mid-way through a new step flying into its
// slot, in light and dark, into ORB_ACTIONS_SHOT_DIR.
func TestActionsShots(t *testing.T) {
	dir := os.Getenv("ORB_ACTIONS_SHOT_DIR")
	if dir == "" {
		t.Skip("set ORB_ACTIONS_SHOT_DIR to draw the message menus and the pill")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rows := []Row{
		{Key: "0.0", Kind: "you", EntryID: "e1", Text: "Why is the limiter slow under load?"},
		{Key: "1.0.0", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "The bucket took a "}, {Text: "lock", Code: true}, {Text: " on every call, so 64 goroutines queued behind one mutex. It now packs the tokens left and the last refill into one 64-bit word, and taking a token is a single compare-and-swap."}}}},
		{Key: "1.0.1", Kind: "md", Block: &Block{Type: "li", Mark: "·", Spans: []Span{{Text: "Each call reads the word, refills it, and swaps the new one in."}}}},
		{Key: "1.0.2", Kind: "md", Block: &Block{Type: "li", Mark: "·", Spans: []Span{{Text: "A lost race retries with the word it read; nothing waits."}}}},
		{Key: "1.0.3", Kind: "md", Block: &Block{Type: "table", Rows: [][][]Span{
			{{{Text: ""}}, {{Text: "before"}}, {{Text: "after"}}},
			{{{Text: "p99 at 64 goroutines"}}, {{Text: "4.82 ms"}}, {{Text: "0.19 ms"}}},
			{{{Text: "allocations per call"}}, {{Text: "2"}}, {{Text: "0"}}},
		}}},
		{Key: "1.0.4", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "The only cost is a burst capped at 2^32 tokens, far above any real limit."}}}},
	}
	open := func(dark bool) (*app, *ui.Tester, *Orb) {
		o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "w", Title: "Limiter under load", Peer: self, Loaded: true, CWD: "/home/me/orb"}}}, Home{Machines: machines(0)},
			map[string][]Row{"w": rows})
		a := testApp(t, o)
		a.navMode, a.onboardDismissed = "sidebar", true
		a.show("w")
		tt := ui.NewTesterWith(a.view, 1280, 800, ui.TesterOptions{Now: time.Now()})
		tt.SetSystemMenus(false)
		tt.SetScale(2)
		tt.SetDark(dark)
		frames(tt, o)
		return a, tt, o
	}
	for _, dark := range []bool{false, true} {
		theme := map[bool]string{false: "light", true: "dark"}[dark]
		for _, c := range []struct{ name, on string }{
			{"answer-menu", "Each call reads the word, refills it, and swaps the new one in."},
			{"you-menu", "Why is the limiter slow under load?"},
			{"table-menu", "4.82 ms"},
		} {
			_, tt, o := open(dark)
			r, ok := tt.Find(c.on)
			if !ok {
				t.Fatalf("no %q: %q", c.on, tt.Texts())
			}
			at := ui.Point{X: r.X + min(r.W/2, 140), Y: r.Y + r.H/2}
			tt.MoveTo(at)
			frames(tt, o)
			if c.name != "table-menu" {
				savePNG(t, filepath.Join(dir, c.name[:len(c.name)-len("-menu")]+"-hover-"+theme+".png"), tt.Image())
			}
			tt.RightClickAt(at)
			frames(tt, o)
			savePNG(t, filepath.Join(dir, c.name+"-"+theme+".png"), tt.Image())
		}

		// The pill: one step, then the next flying in, caught half-way.
		now := time.Now().UnixMilli()
		a, tt, o := open(dark)
		o.state.Tabs[0].Busy, o.state.Tabs[0].Since = true, now-42_000
		o.state.Tabs[0].Trace = &Trace{At: now, CPS: []int{0, 0, 40, 180, 260, 210, 90, 30, 0, 0, 120, 240, 300, 220, 60, 0, 0, 0, 80, 140}}
		o.state.Tabs[0].Processes = []Process{{ID: "t1", Kind: "tool", Verb: "running", Target: "go test ./limiter/...", State: "running", Started: now - 3000}}
		a.bumpData()
		frames(tt, o)
		savePNG(t, filepath.Join(dir, "pill-step-"+theme+".png"), tt.Image())
		o.state.Tabs[0].Processes = []Process{{ID: "t2", Kind: "tool", Verb: "editing", Target: "limiter/bucket.go", State: "running", Started: now}}
		a.bumpData()
		tt.Frame()
		tt.Advance(8 * time.Millisecond)
		tt.Frame()
		savePNG(t, filepath.Join(dir, "pill-flying-"+theme+".png"), tt.Image())
	}
}
