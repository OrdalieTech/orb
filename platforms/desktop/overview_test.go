package main

import (
	"slices"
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
		{Kind: "run", Say: spoken("2 reads · 1 edit · 1 command"), Failed: 1},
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
		{Kind: "run", Say: spoken("2 reads · 1 command")},
		{Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "All "}, {Text: "green", Bold: true}}}},
	}
	got := overviewTail(rows)
	want := "› check the build\n2 reads · 1 command\nAll **green**"
	if got != want {
		t.Fatalf("overviewTail = %q, want %q", got, want)
	}
}

// The view orders the conversations (activity); the Overview and the workspaces follow it, and
// nothing in the roster closes one.
func TestOverviewAndWorkspacesFollowTheView(t *testing.T) {
	tab := func(id string) Tab { return Tab{ID: id, Title: "conversation " + id, Peer: self, Loaded: true} }
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab("a"), tab("b"), tab("c")}}, Home{Machines: machines(0)}, nil)
	a := testApp(t, o)
	tt := ui.NewTester(a.view, 1280, 820)
	a.syncTabs()
	a.show("b")
	frames(tt, o)
	order := func() (ids []string) {
		for _, ws := range a.workspaces {
			ids = append(ids, ws.root.tab)
		}
		return ids
	}
	if got := order(); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("workspaces = %v", got)
	}
	o.state.Tabs = []Tab{tab("c"), tab("a"), tab("b")}
	a.bump()
	frames(tt, o)
	if got := order(); !slices.Equal(got, []string{"c", "a", "b"}) || a.tab != "b" {
		t.Fatalf("after the view reordered: workspaces %v, shown %q", got, a.tab)
	}
	var roster []string
	for _, r := range a.rosterRows() {
		roster = append(roster, r.tab)
	}
	if !slices.Equal(roster, []string{"c", "a", "b"}) {
		t.Fatalf("overview = %v, want the view's order", roster)
	}

	a.overview = true
	a.bump()
	frames(tt, o)
	if tt.HasText("close") {
		t.Fatalf("the overview offers to close a conversation: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyX)
	frames(tt, o)
	if len(a.workspaces) != 3 || len(o.state.Tabs) != 3 {
		t.Fatalf("x closed a conversation: %d workspaces", len(a.workspaces))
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

// The activity field heads Overview, 136 high and 16 above the roster, only while a listed
// conversation has a trace; it draws every trace on one scale, `N c/s` from the highest sample.
func TestActivityFieldHeadsOverviewWhileATraceIsListed(t *testing.T) {
	now := time.Now()
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{
		{ID: "w", Title: "Working", Peer: self, Loaded: true, Busy: true},
		{ID: "q", Title: "Asking", Peer: self, Loaded: true, Ask: &Ask{Title: "confirm"}},
	}}, Home{Machines: machines(0)}, nil)
	a := testApp(t, o)
	a.overview = true
	tt := ui.NewTesterWith(a.view, 1280, 820, ui.TesterOptions{Now: now, ReduceMotion: true})
	frames(tt, o)
	columns := func() float32 {
		r, ok := tt.Find("output, 10 min")
		if !ok {
			t.Fatalf("no roster columns: %q", tt.Texts())
		}
		return r.Y
	}
	bare := columns()
	o.state.Tabs[0].Trace = &Trace{At: now.UnixMilli(), CPS: []int{20, 180, 40}}
	a.bump()
	frames(tt, o)
	if got := columns(); got != bare+152 {
		t.Fatalf("with a trace the roster starts at %v, want %v under the field", got, bare+152)
	}
	// Filtered to what needs you, no listed conversation has a trace: the field goes.
	a.overviewFilter = "Needs you"
	a.bump()
	frames(tt, o)
	if got := columns(); got != bare {
		t.Fatalf("no listed trace, yet the roster starts at %v, not %v", got, bare)
	}

	ts := []fieldTrace{{tr: &Trace{At: now.UnixMilli(), CPS: []int{3, 7}}, tone: "rest"}, {tr: &Trace{At: now.UnixMilli(), CPS: []int{20, 180, 40, 180}}, tone: "working"}}
	if got := fieldScale(ts); got != 180 {
		t.Fatalf("scale %d c/s, want the highest sample, 180", got)
	}
	if got := fieldScale([]fieldTrace{{tr: &Trace{CPS: []int{0, 0}}}}); got != 1 {
		t.Fatalf("an all-zero field's scale is %d, want 1", got)
	}
	ft := ui.NewTesterWith(func() {
		ui.Row().Style(s.Width(800), s.Height(136), s.Background(light.panel)).Children(func() { activityField(ts, 136) })
	}, 800, 136, ui.TesterOptions{Now: now, ReduceMotion: true})
	ft.SetScale(2)
	ft.Frame()
	img := ft.Image()
	at := func(x, y float32) [3]uint32 {
		r, g, b, _ := img.At(int(x*2), int(y*2)).RGBA()
		return [3]uint32{r >> 8, g >> 8, b >> 8}
	}
	// The plot is 4 in at the sides, 16 down and 26 up from the bottom: x 4 to 796, y 16 to 110.
	for _, c := range []struct {
		what string
		x, y float32
		want s.Color
	}{
		{"a registration cross (1 minute, a quarter of the scale)", 83.2, 39.5, light.track},
		{"the baseline", 300, 110, light.track},
		{"a minute's tick, 6 long", 83.2, 115, light.faint},
		{"a 10 s tick, 3 long", 17.2, 111.5, light.track},
		{"under a 10 s tick", 17.2, 114.5, light.panel},
		{"the working trace's dot on its newest sample, the peak", 796, 16, light.amber},
	} {
		if got := at(c.x, c.y); !nearInk(got, rgb(c.want)) {
			t.Errorf("%s at (%v, %v): %v, want %v", c.what, c.x, c.y, got, rgb(c.want))
		}
	}
	inked := 0
	for x := float32(4); x < 70; x += 0.5 {
		for y := float32(0); y < 16; y += 0.5 {
			if nearInk(at(x, y), rgb(light.faint)) {
				inked++
			}
		}
	}
	if inked == 0 {
		t.Fatal("no scale in faint at the top left")
	}
}

// The roster lists what needs you, then what works, then the rest; within a state it keeps the
// order of activity, here the tabs' own.
func TestOverviewRosterOrdersByState(t *testing.T) {
	o := testOrb(State{Self: "m1", Up: true, Tabs: []Tab{
		{ID: "t1", Title: "Alpha-Asleep", Asleep: true, Tokens: 850, Context: 0.12, Cost: 0.02},
		{ID: "t2", Title: "Beta-Idle", Tokens: 14200, Context: 0.25, Cost: 0.14},
		{ID: "t3", Title: "Gamma-Busy", Busy: true, Tokens: 42100, Context: 0.50, Cost: 0.31},
		{ID: "t4", Title: "Delta-Asking", Ask: &Ask{Title: "confirm"}},
	}}, Home{}, nil)
	a := testApp(t, o)
	a.overview = true
	tt := ui.NewTester(a.view, 1200, 800)
	frames(tt, o)
	var ys []float32
	for _, title := range []string{"Delta-Asking", "Gamma-Busy", "Alpha-Asleep", "Beta-Idle"} {
		r, ok := tt.Find(title)
		if !ok {
			t.Fatalf("missing %s: %q", title, tt.Texts())
		}
		ys = append(ys, r.Y)
	}
	for i := 1; i < len(ys); i++ {
		if ys[i] <= ys[i-1] {
			t.Fatalf("roster out of order: %v", ys)
		}
	}
}

// In a narrow pane the roster drops the cost, then the context, then the trace, so each row keeps
// its title; a wide one shows them all.
func TestOverviewRosterFitsTheSmallestWindow(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{
		{ID: "t1", Title: "Payments latency spike", Peer: self, Loaded: true, Busy: true, Cost: 2.4, Context: 0.6},
		{ID: "t2", Title: "Postgres index migration", Peer: self, Loaded: true, Cost: 0.9, Context: 0.3},
	}}, Home{Machines: machines(0)}, nil)
	a := testApp(t, o)
	a.navMode = "sidebar"
	a.overview = true
	tt := ui.NewTester(a.view, 640, 480)
	frames(tt, o)
	for _, gone := range []string{"cost", "context", "output, 10 min"} {
		if tt.HasExactText(gone) {
			t.Fatalf("640 wide, the roster still shows %q", gone)
		}
	}
	r, ok := tt.Find("Payments latency spike")
	if !ok || r.W < 100 || r.X+r.W > 640 {
		t.Fatalf("640 wide, the title is cut away: %+v", r)
	}
	tt.Resize(1440, 900)
	a.bump()
	frames(tt, o)
	for _, want := range []string{"cost", "context", "output, 10 min"} {
		if !tt.HasExactText(want) {
			t.Fatalf("1440 wide, the roster lost %q", want)
		}
	}
}
