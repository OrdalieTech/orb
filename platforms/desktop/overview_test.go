package main

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPinchToOverviewAndBack(t *testing.T) {
	a := &app{
		o:          &Orb{state: State{Tabs: []Tab{{ID: "t1", Title: "First"}}}},
		pinchScale: 1,
	}
	// Pinching inward (zoom out) across threshold opens Overview.
	for range 5 {
		a.onPinch(0.94)
	}
	if !a.overview {
		t.Fatalf("expected overview after inward pinch, scale=%v", a.pinchScale)
	}
	// Immediate residual momentum during cooldown must not flip Overview back.
	a.onPinch(1.4)
	if !a.overview {
		t.Fatal("cooldown failed to ignore residual momentum")
	}
	// After cooldown, pinching outward (zoom in) closes Overview.
	a.pinchCool = time.Now().Add(-time.Second)
	for range 5 {
		a.onPinch(1.06)
	}
	if a.overview {
		t.Fatalf("expected overview to close after outward pinch, scale=%v", a.pinchScale)
	}
}

func TestHandleInputReceivesRealMyGoPinchOverChildren(t *testing.T) {
	a := &app{
		o:          &Orb{state: State{Tabs: []Tab{{ID: "t1", Title: "First"}}}},
		pinchScale: 1,
	}
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).OnPinch(func(ev ui.Pinch) {
			a.onPinch(ev.Scale)
		}).Children(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Text("hello world").Style(s.Padding(20))
			})
		})
	}, 400, 300)
	tt.Frame()
	for range 5 {
		tt.Pinch(ui.Point{X: 200, Y: 150}, 0.94)
		tt.Frame()
	}
	if !a.overview {
		t.Fatalf("expected MyGo HandleInput to open overview on trackpad pinch, scale=%v", a.pinchScale)
	}
}

func TestOverviewTurnDetectsDoneFailuresAndKeyInfo(t *testing.T) {
	doneTab := Tab{
		ID: "done1", Title: "Billing refactor", Peer: self, Where: "lab-3", CWD: "/home/ordalie/orb-main",
		Model: "anthropic/claude-opus-4-6", Cost: 0.42, Tokens: 42100, Context: 0.64, Unread: 2, Loaded: true,
	}
	rows := []Row{
		{Kind: "you", Text: "Refactor indexes"},
		{Kind: "run", What: "2 reads · 1 edit · 1 command", Failed: 1},
		{Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Indexes updated and verified."}}}},
	}
	info := overviewTurn(doneTab, rows)
	if !info.finished || info.failed != 1 || info.work != "2 reads · 1 edit · 1 command" || info.answer != "Indexes updated and verified." {
		t.Fatalf("overviewTurn = %+v", info)
	}
	if got := overviewStateWithRows(doneTab, rows); got != "Done" {
		t.Fatalf("overviewStateWithRows = %q, want Done", got)
	}
	if got := overviewFolder(doneTab.CWD); got != "orb-main" {
		t.Fatalf("overviewFolder = %q", got)
	}
	if got := shortOverviewModel(doneTab.Model); got != "claude-opus-4-6" {
		t.Fatalf("shortOverviewModel = %q", got)
	}
	if got := overviewStateWithRows(Tab{ID: "blank", Loaded: true}, nil); got != "Idle" {
		t.Fatalf("blank tab state = %q, want Idle", got)
	}
}

func TestOverviewTailFormatsRows(t *testing.T) {
	rows := []Row{
		{Kind: "you", Text: "check the build\nsecond line"},
		{Kind: "run", What: "2 reads · 1 command"},
		{Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "All "}, {Text: "green", Bold: true}}}},
	}
	got := overviewTail(rows)
	want := "› check the build\nworked · 2 reads · 1 command\nAll **green**"
	if got != want {
		t.Fatalf("overviewTail = %q, want %q", got, want)
	}
}

func TestReorderTabWithinAndAcrossTiles(t *testing.T) {
	left := &tile{tabs: []string{"a", "b", "c"}, tab: "a"}
	right := &tile{tabs: []string{"d"}, tab: "d"}
	root := &tile{a: left, b: right, share: 50}
	a := &app{root: root, active: left}

	a.reorderTab(left, "a", 2)
	if got := left.tabs; len(got) != 3 || got[0] != "b" || got[1] != "c" || got[2] != "a" || left.tab != "a" {
		t.Fatalf("reorder within tile = %v (active %q)", got, left.tab)
	}
	a.reorderTab(left, "c", 0)
	if got := left.tabs; len(got) != 3 || got[0] != "c" || got[1] != "b" || got[2] != "a" {
		t.Fatalf("reorder to front = %v", got)
	}
	a.reorderTab(left, "d", 1)
	if got := left.tabs; len(got) != 4 || got[0] != "c" || got[1] != "d" || got[2] != "b" || got[3] != "a" {
		t.Fatalf("reorder across tiles = %v", got)
	}
}

func TestFormatTokens(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0"},
		{850, "850"},
		{1000, "1.0k"},
		{14200, "14.2k"},
		{1_200_000, "1.2M"},
	}
	for _, tc := range cases {
		if got := formatTokens(tc.in); got != tc.want {
			t.Errorf("formatTokens(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestOverviewCardHeightAdaptive(t *testing.T) {
	if got := overviewCardHeight(1); got != 220 {
		t.Fatalf("height(1) = %v, want 220", got)
	}
	if got := overviewCardHeight(4); got != 220 {
		t.Fatalf("height(4) = %v, want 220", got)
	}
	if got := overviewCardHeight(5); got != 176 {
		t.Fatalf("height(5) = %v, want 176", got)
	}
	if got := overviewCardHeight(8); got != 176 {
		t.Fatalf("height(8) = %v, want 176", got)
	}
	if got := overviewCardHeight(9); got != 148 {
		t.Fatalf("height(9) = %v, want 148", got)
	}
}

func TestEightDistinctHuesAndSelfPin(t *testing.T) {
	if len(hues) != 8 || len(hueNames) != 8 {
		t.Fatalf("expected 8 hues and 8 hueNames, got %d and %d", len(hues), len(hueNames))
	}
	seenLight, seenDark := map[string]bool{}, map[string]bool{}
	for i, pair := range hues {
		if seenLight[pair[0]] {
			t.Fatalf("duplicate light hue %q at index %d", pair[0], i)
		}
		if seenDark[pair[1]] {
			t.Fatalf("duplicate dark hue %q at index %d", pair[1], i)
		}
		seenLight[pair[0]] = true
		seenDark[pair[1]] = true
	}

	o := &Orb{
		state: State{Self: "self-id"},
		home: Home{Machines: []Machine{
			{ID: "self-id", Self: true, Hue: 0},
			{ID: "peer-id", Self: false, Hue: 5},
		}},
	}
	if got := o.hue("self-id"); got != 0 {
		t.Fatalf("unpinned self hue = %d, want 0", got)
	}
	if got := o.hue("peer-id"); got != 5 {
		t.Fatalf("peer hue = %d, want 5", got)
	}
	// Pinning a hue on self must be respected.
	o.home.Machines[0].Hue = 3
	if got := o.hue("self-id"); got != 3 {
		t.Fatalf("pinned self hue = %d, want 3", got)
	}

	msg := intent("hue", []any{"machine", "self-id", "hue", 5})
	if msg["do"] != "hue" || msg["machine"] != "self-id" || msg["hue"] != 5 {
		t.Fatalf("unexpected hue intent: %#v", msg)
	}
}

func TestOverviewAttentionTakesPriorityAndResets(t *testing.T) {
	tabs := []Tab{
		{ID: "a", Title: "Waiting", Busy: true, Ask: &Ask{Title: "Continue?"}},
		{ID: "b", Title: "Streaming", Streaming: true},
		{ID: "c", Title: "Ready"},
	}
	counts := overviewCounts(tabs)
	if counts[""] != 3 || counts["Needs you"] != 1 || counts["Running"] != 1 || counts["Idle"] != 1 {
		t.Fatalf("overlapping or missing states: %v", counts)
	}
	o := testOrb(State{Self: "m1", Up: true, Tabs: tabs}, Home{}, nil)
	a := testApp(t, o)
	a.overview, a.overviewFilter = true, "Needs you"
	tt := ui.NewTester(a.view, 980, 600)
	frames(tt, o)
	if _, ok := tt.Find("Continue?"); !ok {
		t.Fatal("request missing from filtered overview")
	}
	if _, ok := tt.Find("Streaming"); ok {
		t.Fatal("streaming tab shown in requests")
	}
	o.state.Tabs[0].Ask = nil
	o.onUpdate()
	frames(tt, o)
	if _, ok := tt.Find("Streaming"); !ok || a.overviewFilter != "" {
		t.Fatal("empty filter hid the other tabs")
	}
}

func TestOverviewPreservesStrictTabOrder(t *testing.T) {
	// Tabs deliberately ordered: asleep first, idle second, busy third, asking last.
	// Overview must NOT re-sort them by status.
	o := &Orb{
		state: State{
			Self: "m1",
			Up:   true,
			Tabs: []Tab{
				{ID: "t1", Title: "Alpha-Asleep", Asleep: true, Tokens: 850, Context: 0.12, Cost: 0.02},
				{ID: "t2", Title: "Beta-Idle", Tokens: 14200, Context: 0.25, Cost: 0.14},
				{ID: "t3", Title: "Gamma-Busy", Busy: true, Tokens: 42100, Context: 0.50, Cost: 0.31},
				{ID: "t4", Title: "Delta-Asking", Ask: &Ask{Title: "confirm"}},
			},
		},
		rows: map[string][]Row{},
	}
	a := &app{o: o, tab: "t2", overview: true}
	tt := ui.NewTester(func() {
		a.overviewScreen()
	}, 1200, 800)
	tt.Frame()

	alpha, okA := tt.Find("Alpha-Asleep")
	beta, okB := tt.Find("Beta-Idle")
	gamma, okG := tt.Find("Gamma-Busy")
	delta, okD := tt.Find("Delta-Asking")
	if !okA || !okB || !okG || !okD {
		t.Fatalf("expected all 4 overview cards to render: %v %v %v %v", okA, okB, okG, okD)
	}
	// In a 3-column grid: Alpha(col0,row0), Beta(col1,row0), Gamma(col2,row0), Delta(col0,row1).
	if !(alpha.X < beta.X && beta.X < gamma.X) {
		t.Fatalf("row 0 cards out of tab order: alpha.X=%v beta.X=%v gamma.X=%v", alpha.X, beta.X, gamma.X)
	}
	if !(delta.Y > alpha.Y) {
		t.Fatalf("expected Delta-Asking on row 1 below Alpha-Asleep: delta.Y=%v alpha.Y=%v", delta.Y, alpha.Y)
	}
}
