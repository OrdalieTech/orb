package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// newAnswers counts the unread dots drawn, and says where they are.
func newAnswers(tt *ui.Tester) []ui.Rect {
	var at []ui.Rect
	for _, n := range tt.AccessAll() {
		if n.Name == "New answer" {
			at = append(at, n.Bounds)
		}
	}
	return at
}

// A conversation that answered out of sight has a dot after its age, in the sidebar and in the
// tab bar; not the one on screen, and not one asking, which keeps its red now.
func TestUnreadDotShowsForAnswersNotSeen(t *testing.T) {
	now := time.Now().UnixMilli()
	tabs := []Tab{{ID: "shown", Title: "Shown one", Peer: self, Loaded: true, Unread: 1}, {ID: "away", Title: "Answered away", Peer: self, Loaded: true, Unread: 2}}
	entries := []Entry{
		{Key: "i:away", Tab: "away", Title: "Answered away", Machine: self, Modified: now, Unread: 2},
		{Key: "i:shown", Tab: "shown", Title: "Shown one", Machine: self, Modified: now - 1000, Unread: 1},
		{Key: "t:" + self + "|q", Title: "Which database", Machine: self, Modified: now - 2000, Unread: 1, Asks: true, State: "asking", Detail: "staging or production?"},
		{Key: "t:" + self + "|old", Title: "Read long ago", Machine: self, Modified: now - 3000},
	}
	for _, nav := range []string{"sidebar", "topbar"} {
		o := testOrb(State{Self: self, Up: true, Tabs: slices.Clone(tabs)}, Home{Machines: machines(0), Entries: slices.Clone(entries)}, nil)
		a := testApp(t, o)
		a.navMode, a.onboardDismissed = nav, true
		a.show("shown")
		tt := ui.NewTesterWith(a.view, 1280, 800, ui.TesterOptions{Now: time.Now()})
		frames(tt, o)
		dots := newAnswers(tt)
		if len(dots) != 1 {
			t.Fatalf("%s: %d dots, want one, for the conversation that answered away: %q", nav, len(dots), tt.Texts())
		}
		title, _ := tt.Find("Answered away")
		if d := dots[0]; d.Y > title.Y+title.H || d.Y+d.H < title.Y || d.X < title.X {
			t.Fatalf("%s: the dot %v is not after the title %v", nav, d, title)
		}
		if nav == "sidebar" && !tt.HasExactText("now") {
			t.Fatal("the question lost its red now")
		}
		// Shown, it is seen: the view clears its count (the first one's too, seen before), and the
		// dot goes.
		o.state.Tabs[1].Unread, o.home.Entries[0].Unread = 0, 0
		o.state.Tabs[0].Unread, o.home.Entries[1].Unread = 0, 0
		a.show("away")
		a.bumpData()
		frames(tt, o)
		if n := len(newAnswers(tt)); n != 0 {
			t.Fatalf("%s: %d dots once it showed", nav, n)
		}
	}
}

// The Overview's roster has the dot too.
func TestUnreadDotInTheOverview(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "a", Title: "Answered away", Peer: self, Loaded: true, Unread: 1}, {ID: "b", Title: "Quiet", Peer: self, Loaded: true}}},
		Home{Machines: machines(0)}, nil)
	a := testApp(t, o)
	a.overview = true
	tt := ui.NewTesterWith(a.view, 1280, 800, ui.TesterOptions{Now: time.Now()})
	frames(tt, o)
	if n := len(newAnswers(tt)); n != 1 {
		t.Fatalf("%d dots in the roster, want 1: %q", n, tt.Texts())
	}
}

// The app's icon counts the conversations waiting for the person, answered unseen or asking, from
// Home (loaded or not), set only when the count changes, and cleared at zero.
func TestBadgeCountsWhatWaits(t *testing.T) {
	now := time.Now().UnixMilli()
	o := testOrb(State{Self: self, Up: true}, Home{Machines: machines(0), Entries: []Entry{
		{Key: "t:" + self + "|a", Title: "A", Machine: self, Modified: now, Unread: 3},
		{Key: "t:" + self + "|b", Title: "B", Machine: self, Modified: now, Asks: true, State: "asking"},
		{Key: "t:" + self + "|c", Title: "C", Machine: self, Modified: now},
	}}, nil)
	a := testApp(t, o)
	var set []int
	a.setBadge = func(n int) { set = append(set, n) }
	a.bumpData()
	a.bumpData() // nothing changed: the icon is not set again
	o.home.Entries[0].Unread = 0
	a.bumpData()
	o.home.Entries[1].Asks, o.home.Entries[1].State = false, ""
	a.bumpData()
	if want := []int{2, 1, 0}; !slices.Equal(set, want) {
		t.Fatalf("the badge was set to %v, want %v", set, want)
	}
}

// The sidebar with two conversations that answered out of sight and one asking, in light and
// dark, into ORB_UNREAD_SHOT_DIR.
func TestUnreadShots(t *testing.T) {
	dir := os.Getenv("ORB_UNREAD_SHOT_DIR")
	if dir == "" {
		t.Skip("set ORB_UNREAD_SHOT_DIR to draw the sidebar's unread dots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ago := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	entries := []Entry{
		{Key: "t:" + self + "|1", Title: "Limiter under load", Machine: self, Folder: "orb", Modified: ago(3 * time.Minute), Unread: 1},
		{Key: "t:" + self + "|2", Title: "Which database first", Machine: self, Folder: "orb", Modified: ago(9 * time.Minute), Asks: true, State: "asking", Detail: "Which database should I migrate first?"},
		{Key: "t:" + self + "|3", Title: "Release notes for 0.36", Machine: self, Folder: "orb", Modified: ago(40 * time.Minute)},
		{Key: "t:" + self + "|4", Title: "Flaky e2e on CI", Machine: self, Folder: "orb", Modified: ago(2 * time.Hour), Unread: 2},
		{Key: "t:" + self + "|5", Title: "Sidebar date labels", Machine: self, Folder: "orb", Modified: ago(26 * time.Hour)},
		{Key: "t:" + self + "|6", Title: "Usage page at 640", Machine: self, Folder: "orb", Modified: ago(4 * 24 * time.Hour)},
		{Key: "t:" + self + "|7", Title: "Token bucket benchmark", Machine: self, Folder: "orb", Modified: ago(9 * 24 * time.Hour)},
	}
	for _, dark := range []bool{false, true} {
		o := testOrb(State{Self: self, Up: true}, Home{Machines: machines(0), Entries: entries}, nil)
		a := testApp(t, o)
		a.navMode, a.onboardDismissed = "sidebar", true
		tt := ui.NewTesterWith(a.view, 1280, 800, ui.TesterOptions{Now: now})
		tt.SetScale(2)
		tt.SetDark(dark)
		frames(tt, o)
		savePNG(t, filepath.Join(dir, "sidebar-unread-"+map[bool]string{false: "light", true: "dark"}[dark]+".png"), tt.Image())
	}
}
