package main

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Sixty conversations the view keeps loaded: the strip scrolls and tracks the one shown, follows
// the view's order as activity reorders it, and loses and regains tabs as the view unloads and
// loads them. Nothing here closes, reopens or moves a conversation.
func TestTabsStress_SixtyWorkspacesFollowTheView(t *testing.T) {
	const total = 60
	tabs := make([]Tab, total)
	entries := make([]Entry, total)
	rows := map[string][]Row{}
	for i := range total {
		id := fmt.Sprintf("tab-%02d", i)
		tabs[i] = Tab{
			ID:     id,
			Title:  fmt.Sprintf("Workspace %02d", i),
			Peer:   "self",
			CWD:    "/tmp/orb",
			Loaded: true,
		}
		entries[i] = Entry{
			Key:   "key-" + id,
			Tab:   id,
			Title: tabs[i].Title,
		}
		rows[id] = []Row{{Key: "r1", Kind: "user", Text: "hello " + id}}
	}

	st := State{Up: true, Self: "self", Tabs: tabs}
	o := testOrb(st, Home{Entries: entries}, rows)
	a := testApp(t, o)
	a.syncTabs()
	if len(a.workspaces) != total {
		t.Fatalf("expected %d workspaces, got %d", total, len(a.workspaces))
	}
	a.selectWorkspace(0, false)

	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, a.o)

	// Verify horizontal tab strip has scrollable overflow and '+' remains visible on screen.
	wsScroll := a.scrollFor("ws-tabs")
	if wsScroll.MaxX() <= 0 {
		t.Fatalf("expected ws-tabs horizontal scroll MaxX > 0 with %d tabs, got %v", total, wsScroll.MaxX())
	}
	if !tt.HasText("+") {
		t.Fatal("expected '+' button to be visible")
	}

	// Scroll horizontal tab strip manually and verify it moves.
	wsScroll.ScrollTo(min(wsScroll.MaxX(), 600), 0)
	frames(tt, a.o)
	if wsScroll.X() <= 0 {
		t.Fatalf("expected ws-tabs ScrollX > 0 after ScrollTo, got %v", wsScroll.X())
	}

	// Select first, middle, and last workspaces and verify rendering + scroll-into-view tracking.
	for _, idx := range []int{0, total / 2, total - 1} {
		a.selectWorkspace(idx, false)
		a.bump()
		frames(tt, a.o)
		if a.activeWS != idx {
			t.Fatalf("expected activeWS=%d, got %d", idx, a.activeWS)
		}
		if a.wsLastScrolledID != a.workspaces[idx].id {
			t.Fatalf("expected wsLastScrolledID=%q, got %q", a.workspaces[idx].id, a.wsLastScrolledID)
		}
	}

	// The view reverses its order (activity): the strip follows, the one shown stays shown.
	a.selectWorkspace(0, false)
	shown := a.workspaces[0]
	reversed := slices.Clone(tabs)
	slices.Reverse(reversed)
	o.state.Tabs = reversed
	a.bump()
	frames(tt, a.o)
	if a.workspaces[0].root.tab != "tab-59" || a.workspaces[total-1] != shown || a.activeWS != total-1 {
		t.Fatalf("the strip did not follow the view: first %q, active %d", a.workspaces[0].root.tab, a.activeWS)
	}

	// The view unloads thirty (tab-00 to tab-29, last in its order): their tabs go, their history
	// rows stay.
	o.state.Tabs = reversed[:30]
	for i := range entries[:30] {
		entries[i].Tab = ""
	}
	a.bump()
	frames(tt, a.o)
	if len(a.workspaces) != 30 {
		t.Fatalf("expected 30 workspaces once the view unloaded 30, got %d", len(a.workspaces))
	}

	// Opening one asks the view; its tab shows once the view loads it again, first by activity.
	a.open("key-tab-05")
	o.state.Tabs = append([]Tab{tabs[5]}, o.state.Tabs...)
	entries[5].Tab = "tab-05"
	a.bump()
	frames(tt, a.o)
	if len(a.workspaces) != 31 || a.workspaces[0].root.tab != "tab-05" {
		t.Fatalf("a conversation loaded again: %d workspaces, first %q", len(a.workspaces), a.workspaces[0].root.tab)
	}
}

func TestTabsStress_SplitsDetachUnsplitResplit(t *testing.T) {
	st := State{
		Up:   true,
		Self: "self",
		Tabs: []Tab{
			{ID: "t1", Title: "Alpha", Peer: "self", Loaded: true},
			{ID: "t2", Title: "Beta", Peer: "self", Loaded: true},
			{ID: "t3", Title: "Gamma", Peer: "self", Loaded: true},
			{ID: "t4", Title: "Delta", Peer: "self", Loaded: true},
		},
	}
	o := testOrb(st, Home{}, map[string][]Row{
		"t1": {{Key: "r1", Kind: "user", Text: "alpha"}},
		"t2": {{Key: "r2", Kind: "user", Text: "beta"}},
		"t3": {{Key: "r3", Kind: "user", Text: "gamma"}},
		"t4": {{Key: "r4", Kind: "user", Text: "delta"}},
	})
	a := testApp(t, o)
	a.syncTabs()
	a.selectWorkspace(0, false)

	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, a.o)

	// 2-way split on workspace 0: Alpha | Beta
	a.place(a.active, "right", "t2", false)
	if len(a.workspaces) != 3 {
		t.Fatalf("expected 3 workspaces after 2-way split, got %d", len(a.workspaces))
	}
	if got := len(a.workspaces[0].root.tiles(nil)); got != 2 {
		t.Fatalf("expected 2 panes in ws 0, got %d", got)
	}
	a.bump()
	frames(tt, a.o)

	// 3-way split on workspace 0: Alpha | Beta | Gamma
	a.place(a.active, "bottom", "t3", false)
	if len(a.workspaces) != 2 {
		t.Fatalf("expected 2 workspaces after 3-way split, got %d", len(a.workspaces))
	}
	panes3 := a.workspaces[0].root.tiles(nil)
	if len(panes3) != 3 {
		t.Fatalf("expected 3 panes in ws 0, got %d", len(panes3))
	}
	a.bump()
	frames(tt, a.o)

	// Detach active pane while a stale carouselTarget is in flight: detached pane moves to its own tab
	// right after ws 0, and ws 0 MUST retain exactly its 2 remaining panes (no syncWorkspace clobber!).
	a.carouselTarget = 99
	detached := panes3[2] // Gamma (active)
	a.detachPane(0, detached)
	if a.carouselTarget == 99 {
		t.Fatalf("expected stale carouselTarget cleared after detachPane, still %d", a.carouselTarget)
	}
	if len(a.workspaces) != 3 {
		t.Fatalf("expected 3 workspaces after detachPane, got %d", len(a.workspaces))
	}
	if got := len(a.workspaces[0].root.tiles(nil)); got != 2 {
		t.Fatalf("expected ws 0 to keep 2 panes after detachPane, got %d", got)
	}
	if got := a.workspaces[1].root.tiles(nil); len(got) != 1 || got[0].tab != detached.tab {
		t.Fatalf("expected ws 1 to hold detached tab %q alone, got %+v", detached.tab, got)
	}
	if a.activeWS != 1 {
		t.Fatalf("expected activeWS=1 on detached tab, got %d", a.activeWS)
	}
	a.bump()
	frames(tt, a.o)

	// Detach an inactive pane from inactive ws 0 (while activeWS == 1).
	ws0Panes := a.workspaces[0].root.tiles(nil)
	a.detachPane(0, ws0Panes[1])
	if len(a.workspaces) != 4 {
		t.Fatalf("expected 4 workspaces after second detachPane, got %d", len(a.workspaces))
	}
	if got := len(a.workspaces[0].root.tiles(nil)); got != 1 {
		t.Fatalf("expected ws 0 to have 1 pane left, got %d", got)
	}
	a.bump()
	frames(tt, a.o)

	// Re-split into a 3-way split on ws 0, then unsplitWorkspace on active ws 0. It lays out once
	// shown, so the split measures its real width.
	a.selectWorkspace(0, false)
	a.bump()
	frames(tt, a.o)
	a.place(a.active, "right", "t2", false)
	a.place(a.active, "bottom", "t3", false)
	if got := len(a.workspaces[0].root.tiles(nil)); got != 3 {
		t.Fatalf("expected 3 panes after re-split, got %d", got)
	}
	a.carouselTarget = 99
	a.unsplitWorkspace(0)
	if a.carouselTarget == 99 {
		t.Fatalf("expected stale carouselTarget cleared after unsplitWorkspace, still %d", a.carouselTarget)
	}
	if len(a.workspaces) != 4 {
		t.Fatalf("expected 4 standalone workspaces after unsplitWorkspace, got %d", len(a.workspaces))
	}
	for i, ws := range a.workspaces {
		if got := len(ws.root.tiles(nil)); got != 1 {
			t.Fatalf("expected workspace %d to be standalone (1 pane), got %d", i, got)
		}
	}
	a.bump()
	frames(tt, a.o)

	// Re-split one more time with a.split to verify empty-leaf split works cleanly after unsplit.
	a.selectWorkspace(0, false)
	a.split(a.active, "right", &tile{})
	if got := len(a.workspaces[0].root.tiles(nil)); got != 2 {
		t.Fatalf("expected 2 panes after a.split, got %d", got)
	}
	a.bump()
	frames(tt, a.o)
}

func TestTabsStress_ToastAutoDismissAndRapidReplacement(t *testing.T) {
	o := testOrb(State{Up: true, Self: "self"}, Home{}, nil)
	a := testApp(t, o)
	a.rev = ui.NewSignal(0)
	a.noticeTTL = 40 * time.Millisecond

	// Simulate window.Update dispatch safely under -race.
	var mu sync.Mutex
	done := make(chan struct{}, 16)
	runUpdate := func(fn func()) {
		mu.Lock()
		defer mu.Unlock()
		fn()
		select {
		case done <- struct{}{}:
		default:
		}
	}

	// Test 1: offer + dismissNotice cancels stale expiry.
	rev0 := a.rev.Get()
	a.offer("first notice", nil)
	if a.notice != "first notice" || a.rev.Get() <= rev0 {
		t.Fatalf("expected notice set and rev bumped, got notice=%q rev=%d", a.notice, a.rev.Get())
	}
	rev1 := a.rev.Get()
	a.dismissNotice()
	if a.notice != "" || a.rev.Get() <= rev1 {
		t.Fatalf("expected notice cleared and rev bumped, got notice=%q rev=%d", a.notice, a.rev.Get())
	}

	// Test 2: rapid replacement increments noticeSeq so stale timers never clear newer toast,
	// and final timer expires and bumps a.rev.
	mu.Lock()
	a.noticeSeq++
	staleSeq := a.noticeSeq
	a.notice = "stale"
	a.noticeSeq++
	freshSeq := a.noticeSeq
	a.notice = "fresh"
	revBefore := a.rev.Get()
	mu.Unlock()

	time.AfterFunc(15*time.Millisecond, func() {
		runUpdate(func() {
			if a.noticeSeq == staleSeq && a.notice != "" {
				a.notice, a.undo = "", nil
				a.bump()
			}
		})
	})
	<-done
	mu.Lock()
	if a.notice != "fresh" {
		mu.Unlock()
		t.Fatalf("stale timer cleared newer notice! got %q", a.notice)
	}
	mu.Unlock()

	time.AfterFunc(15*time.Millisecond, func() {
		runUpdate(func() {
			if a.noticeSeq == freshSeq && a.notice != "" {
				a.notice, a.undo = "", nil
				a.bump()
			}
		})
	})
	<-done
	mu.Lock()
	defer mu.Unlock()
	if a.notice != "" {
		t.Fatalf("expected fresh notice to expire, still %q", a.notice)
	}
	if a.rev.Get() <= revBefore {
		t.Fatalf("expected expired toast to bump a.rev (before=%d after=%d)", revBefore, a.rev.Get())
	}
}

func TestCarouselTabFocusFollowsSideFocusAndUpdatesShownNeighbors(t *testing.T) {
	st := State{
		Up:   true,
		Self: "self",
		Tabs: []Tab{
			{ID: "t0", Title: "Alpha", Peer: "self", Online: true, Loaded: true},
			{ID: "t1", Title: "Beta", Peer: "self", Online: true, Loaded: true},
			{ID: "t2", Title: "Gamma", Peer: "self", Online: true, Loaded: true},
			{ID: "t3", Title: "Delta", Peer: "self", Online: true, Loaded: true},
		},
	}
	rows := map[string][]Row{
		"t0": {{Key: "r0", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "left-0"}}}}},
		"t1": {{Key: "r1", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "center-1"}}}}},
		"t2": {{Key: "r2", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "right-2"}}}}},
		"t3": {{Key: "r3", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "far-3"}}}}},
	}
	o := testOrb(st, Home{}, rows)
	a := testApp(t, o)
	a.syncTabs()
	a.selectWorkspace(1, false)

	tt := ui.NewTester(a.view, 1440, 900)
	frames(tt, a.o)

	// Switching via carousel must immediately update o.shown to include the new ±1 neighbors
	// and bump Top Bar state so tab focus follows side focus.
	revBefore := a.rev.Get()
	a.selectRailFromCarousel(3)
	frames(tt, a.o)

	if a.activeWS != 2 || a.tab != "t2" {
		t.Fatalf("expected activeWS=2 tab=t2, got ws=%d tab=%q", a.activeWS, a.tab)
	}
	if a.rev.Get() <= revBefore {
		t.Fatalf("expected selectRailFromCarousel to bump Top Bar rev")
	}
	for _, want := range []string{"t1", "t2", "t3"} {
		if !slices.Contains(a.o.shown, want) {
			t.Fatalf("expected o.shown to include neighbor/center %q, got %v", want, a.o.shown)
		}
	}
	for _, idx := range []int{1, 2, 3} {
		if k := a.wsCardRenderKey(idx); !k.mounted {
			t.Fatalf("expected workspace %d to remain mounted around activeWS=2", idx)
		}
	}
}

func TestOnlyForegroundQuestionsInterruptOnStateUpdates(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "a", Title: "First", Peer: self}, {ID: "b", Title: "Next", Peer: self}}}, Home{}, nil)
	a := testApp(t, o)
	a.syncTabs()
	a.selectWorkspace(0, false)
	tt := ui.NewTester(a.view, 1440, 800)
	frames(tt, o)
	state := func(title string) {
		t.Helper()
		ask := "null"
		if title != "" {
			ask = fmt.Sprintf(`{"id":"same","title":%q,"choices":["allow","deny"]}`, title)
		}
		o.heard([]byte(fmt.Sprintf(`{"t":"state","self":%q,"up":true,"tabs":[{"id":"a","title":"First","peer":%q,"ask":%s},{"id":"b","title":"Next","peer":%q,"ask":{"id":"other","title":"Other request","choices":["neighbor choice"]}}]}`, self, self, ask, self)))
		frames(tt, o)
		if tt.HasText("neighbor choice") || tt.HasExactText("質問") != (title != "") || title != "" && !tt.HasExactText(title) {
			t.Fatalf("foreground %q, got %v", title, tt.Texts())
		}
	}
	state("")
	state("First request")
	state("Next request")
	state("")
}

func TestTurnSpansKeepTheLastTenCompleteTurns(t *testing.T) {
	var rows []Row
	for i := range 40 {
		kind := "md"
		if i%5 < 2 {
			kind = "you"
		}
		rows = append(rows, Row{Key: fmt.Sprint(i), Kind: kind})
		full := turns(rows, false, false)
		preview := turns(rows, true, true)
		if preview[0].from != -1 || !slices.Equal(preview[1:], full[max(0, len(full)-11):]) {
			t.Fatalf("%d rows: preview %v, full %v", len(rows), preview, full)
		}
	}
}

func TestHiddenWindowSuspendsUntilFocus(t *testing.T) {
	o := testOrb(State{}, Home{}, nil)
	sent := wireCapture(t, o, nil)
	o.setVisible(true)
	o.show([]string{"a", "b"}, 1)
	o.suspend()
	o.suspend()
	o.show([]string{"b", "c"}, 1)
	o.setVisible(true)
	if _, err := o.ask("barrier"); err != nil {
		t.Fatal(err)
	}
	var shows []string
	sent(func(m map[string]any) bool {
		if m["do"] == "show" {
			shows = append(shows, fmt.Sprint(m["tabs"], m["preview"]))
		}
		return m["do"] == "barrier"
	})
	if !slices.Equal(shows, []string{"[a] [b]", "<nil> <nil>", "[b] [c]"}) {
		t.Fatalf("show sequence: %v", shows)
	}
}

func TestRowsPatchUpdatesOnlyMountedReaders(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "a", Title: "First", Peer: self, Loaded: true}, {ID: "b", Title: "Next", Peer: self, Loaded: true}}}, Home{}, nil)
	a := testApp(t, o)
	a.syncTabs()
	a.selectWorkspace(0, false)
	tt := ui.NewTester(a.view, 1440, 800)
	frames(tt, o)
	if !slices.Equal(o.shown, []string{"a", "b"}) || o.activeCount != 1 {
		t.Fatalf("initial shown %v active %d", o.shown, o.activeCount)
	}
	stream := func(text string) {
		t.Helper()
		rev := a.dataRev.Peek()
		o.heard([]byte(fmt.Sprintf(`{"t":"rows","tab":"a","at":0,"rows":[{"k":"same","kind":"md","block":{"type":"p","spans":[{"t":%q}]}}]}`, text)))
		drain(o)
		tt.Frame()
		if !tt.HasText(text) || a.dataRev.Peek() != rev {
			t.Fatalf("patch %q missing or triggered a global refresh", text)
		}
	}
	stream("first answer")
	stream("later answer")
	tt.Resize(930, 800)
	frames(tt, o)
	if !slices.Equal(o.shown, []string{"a"}) || o.activeCount != 1 {
		t.Fatalf("narrow window kept previews: %v", o.shown)
	}
	a.overview = true
	a.bump()
	frames(tt, o)
	if len(o.shown) != 0 {
		t.Fatalf("Overview opened tabs %v", o.shown)
	}
	stream("overview answer")
}

func TestCarouselNeighborsRenderLiveStreamingProgression(t *testing.T) {
	st := State{
		Up:   true,
		Self: "self",
		Tabs: []Tab{
			{ID: "t0", Title: "Left", Peer: "self", Online: true, Loaded: true, Busy: true, Streaming: true},
			{ID: "t1", Title: "Center", Peer: "self", Online: true, Loaded: true},
			{ID: "t2", Title: "Right", Peer: "self", Online: true, Loaded: true, Busy: true, Streaming: true},
		},
	}
	rows := map[string][]Row{
		"t0": {{Key: "p0", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "step 1"}}}}},
		"t1": {{Key: "p1", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "center"}}}}},
		"t2": {{Key: "p2", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "alpha"}}}}},
	}
	o := testOrb(st, Home{}, rows)
	for _, id := range []string{"t0", "t1", "t2"} {
		o.rowRevision(id).Set(1)
	}
	a := testApp(t, o)
	a.syncTabs()
	a.selectWorkspace(1, false)

	tt := ui.NewTester(a.view, 1440, 900)
	frames(tt, a.o)

	kLeftBefore := a.tabTranscriptKey("t0", true)
	kRightBefore := a.tabTranscriptKey("t2", true)

	// Simulate streaming token arrival inside an existing Markdown paragraph span (len(rows)
	// and len(Block.Text) stay unchanged; only Block.Spans + o.rowRev + Processes update).
	a.o.rows["t0"][0].Block.Spans[0].Text = "step 1 -> step 2 live progress"
	a.o.rowRevision("t0").Set(2)
	a.o.state.Tabs[2].Processes = []Process{{ID: "sub-1", Kind: "subagent", Verb: "worker", Detail: "running tests", State: "running"}}
	a.o.rows["t2"][0].Block.Spans[0].Text = "alpha -> beta live progress"
	a.o.rowRevision("t2").Set(2)
	a.bumpData()
	frames(tt, a.o)

	if a.tabTranscriptKey("t0", true) == kLeftBefore {
		t.Fatal("left neighbor tabTranscriptKey did not change on streaming span update")
	}
	if a.tabTranscriptKey("t2", true) == kRightBefore {
		t.Fatal("right neighbor tabTranscriptKey did not change on streaming span + process update")
	}
	if !tt.HasText("step 2 live progress") {
		t.Fatal("left neighbor failed to render live streaming progression")
	}
	if !tt.HasText("beta live progress") {
		t.Fatal("right neighbor failed to render live streaming progression")
	}
}

func TestOverviewGridFollowsTheViewOrder(t *testing.T) {
	st := State{
		Up:   true,
		Self: "self",
		Tabs: []Tab{
			{ID: "t2", Title: "Third", Peer: "self", Online: true, Loaded: true},
			{ID: "t0", Title: "First", Peer: "self", Online: true, Loaded: true},
			{ID: "t1", Title: "Second", Peer: "self", Online: true, Loaded: true},
		},
	}
	o := testOrb(st, Home{}, map[string][]Row{})
	a := testApp(t, o)
	a.syncTabs()

	ordered := a.orderedTabs()
	if len(ordered) != 3 || ordered[0].ID != "t2" || ordered[1].ID != "t0" || ordered[2].ID != "t1" {
		t.Fatalf("expected overview order [t2 t0 t1], got [%s %s %s]", ordered[0].ID, ordered[1].ID, ordered[2].ID)
	}
	if a.workspaces[0].root.tab != "t2" || a.workspaces[2].root.tab != "t1" {
		t.Fatal("the workspaces do not follow the view's order")
	}
}

// A conversation's tab has no close; a pane of a split has one, which closes only the pane, its
// conversation getting its own tab again as the view keeps it.
func TestTopBarClosesPanesNeverConversations(t *testing.T) {
	st := State{
		Up:   true,
		Self: "self",
		Tabs: []Tab{
			{ID: "t0", Title: "Alpha", Peer: "self", Online: true, Loaded: true},
			{ID: "t1", Title: "Beta", Peer: "self", Online: true, Loaded: true},
			{ID: "t2", Title: "Gamma", Peer: "self", Online: true, Loaded: true},
		},
	}
	o := testOrb(st, Home{}, map[string][]Row{})
	a := testApp(t, o)
	a.onboardDismissed = true // its card's × is no tab's
	a.syncTabs()
	a.selectWorkspace(0, false)

	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, a.o)
	if _, ok := tt.Find("×"); ok {
		t.Fatalf("a conversation's tab offers to close it: %q", tt.Texts())
	}
	tt.Key(cmd, ui.KeyW)
	frames(tt, a.o)
	if len(a.workspaces) != 3 || a.home {
		t.Fatalf("⌘W on a lone conversation: %d workspaces, home %v", len(a.workspaces), a.home)
	}

	a.place(a.active, "right", "t1", false)
	a.bump()
	frames(tt, a.o)
	if len(a.workspaces) != 2 {
		t.Fatalf("placing t1 beside t0 left %d workspaces", len(a.workspaces))
	}
	if err := tt.Click("×"); err != nil {
		t.Fatalf("no close on a pane of the split: %v", err)
	}
	frames(tt, a.o)
	if len(a.workspaces) != 3 || !a.workspaces[0].root.leaf() {
		t.Fatalf("closing a pane: %d workspaces", len(a.workspaces))
	}
}
