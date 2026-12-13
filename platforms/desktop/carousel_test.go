package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func carouselTestFixture(t *testing.T) *app {
	t.Helper()
	st := State{
		Self: self,
		Up:   true,
		Tabs: []Tab{
			{
				ID:    "ws-left",
				Title: "mitosis mesh sync",
				Peer:  self,
				Where: "macbook",
				CWD:   "~/orb-main",
				Model: "claude-opus-4-6",
				Busy:  true,
			},
			{
				ID:    "ws-center",
				Title: "carousel barillet",
				Peer:  self,
				Where: "macbook",
				CWD:   "~/orb-main/platforms/desktop",
				Model: "claude-opus-4-6",
			},
			{
				ID:     "ws-right",
				Title:  "web svelte build",
				Peer:   "orb:PEER001",
				Where:  "linux-box",
				CWD:    "~/orb-main/platforms/browser",
				Model:  "gpt-5.4",
				Unread: 2,
			},
		},
	}
	rows := map[string][]Row{
		"ws-left": {
			{Key: "l1", Kind: "you", Text: "verify peer discovery over LAN and Tailscale"},
			{Key: "l2", Kind: "run", What: "3 reads · 1 test"},
			{Key: "l3", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "Peer handshakes converged in 42ms with zero dropped frames."}}}},
		},
		"ws-center": {
			{Key: "c1", Kind: "you", Text: "Design the horizontal workspace carousel so single-pane sessions sit centered with live peeking neighbors."},
			{Key: "c2", Kind: "run", What: "4 reads · 2 edits"},
			{Key: "c3", Kind: "md", Block: &Block{Type: "p", Spans: []Span{
				{Text: "Centered stage is active at "},
				{Text: "780–840px", Bold: true},
				{Text: " with calm 1px hairline dividers and live edge-faded left/right peeks."},
			}}},
		},
		"ws-right": {
			{Key: "r1", Kind: "you", Text: "run npm test and verify the production bundle"},
			{Key: "r2", Kind: "run", What: "2 commands"},
			{Key: "r3", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "All 142 vitest checks passed and Vite build emitted clean chunks."}}}},
		},
	}
	a := testApp(t, testOrb(st, Home{}, rows))
	// Build 3 single-pane workspaces and select the middle one (index 1).
	t0 := &tile{tab: "ws-left", tabs: []string{"ws-left"}}
	t1 := &tile{tab: "ws-center", tabs: []string{"ws-center"}}
	t2 := &tile{tab: "ws-right", tabs: []string{"ws-right"}}
	a.workspaces = []*workspace{
		a.newWorkspace(t0),
		a.newWorkspace(t1),
		a.newWorkspace(t2),
	}
	a.home = false
	a.activeWS = 1
	a.root = t1
	a.active = t1
	a.tab = "ws-center"
	return a
}

func TestCarouselVerticalIntent(t *testing.T) {
	for _, tc := range []struct {
		name string
		path [][2]float32
	}{
		{"small lead-in", [][2]float32{{12, 0}, {8, 0}, {4, -26}}},
		{"diagonal start", [][2]float32{{11, -4}, {3, -18}, {14, -2}, {0, -30}}},
		{"lateral noise", [][2]float32{{1, -28}, {18, -1}, {15, 0}, {2, -18}, {-21, -1}, {3, -22}}},
		{"changing direction", [][2]float32{{6, -1}, {-7, 0}, {1, -16}, {-13, 0}, {18, -1}, {4, -22}}},
		{"top and bottom", [][2]float32{{4, 28}, {19, 1}, {1, -30}, {5, 50}, {3, 10}, {12, 0}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := carouselTestFixture(t)
			a.o.rows[a.tab] = []Row{{Key: "text", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: strings.Repeat("Reading. ", 1200)}}}}}
			tt := ui.NewTester(a.view, 1440, 800)
			frames(tt, a.o)
			tt.Advance(250 * time.Millisecond)
			center := ui.Point{X: 720, Y: 400}
			rail, chat := a.carouselScroll, a.chatScrollFor(a.tab)
			x := rail.X()
			if chat.MaxY() < 500 {
				t.Fatal("expected a scrollable transcript")
			}
			for _, delta := range tc.path {
				y := min(chat.MaxY(), max(0, chat.Y()+delta[1]))
				tt.Wheel(center, delta[0], delta[1], true, 0)
				tt.Advance(12 * time.Millisecond)
				if rail.X() != x || a.activeWS != 1 || abs32(chat.Y()-y) > 0.5 {
					t.Fatalf("after %v: workspace %d, x=%g want %g, y=%g want %g", delta, a.activeWS, rail.X(), x, chat.Y(), y)
				}
			}
			tt.Wheel(center, 20, -1, true, 0)
			if rail.X() != x || a.activeWS != 1 {
				t.Fatal("a single sideways bump moved the rail")
			}
			tt.Wheel(center, 18, 0, true, 0)
			tt.Wheel(center, 20, 1, true, 0)
			if a.activeWS != 2 {
				t.Fatal("deliberate change of axis required lifting the fingers")
			}
		})
	}
}

func TestCarouselHomeScrollAndFreshFlick(t *testing.T) {
	a := carouselTestFixture(t)
	a.home = true
	for i := range 40 {
		a.o.home.Entries = append(a.o.home.Entries, Entry{Key: fmt.Sprint(i), Title: "Thread", Machine: self})
	}
	tt := ui.NewTester(a.view, 1440, 800)
	frames(tt, a.o)
	center := ui.Point{X: 720, Y: 400}
	tt.Wheel(center, 3, 35, true, 0)
	tt.Wheel(center, 21, 1, true, 0)
	if y := a.scrollFor("home").Y(); y != 36 || !a.home || a.carouselScroll.X() != 0 {
		t.Fatalf("expected vertical Home scroll, got y=%g x=%g", y, a.carouselScroll.X())
	}
	tt.Advance(130 * time.Millisecond)
	tt.Wheel(center, 18, 0, true, 0)
	if a.home || a.activeWS != 0 {
		t.Fatal("previous vertical motion blocked a fresh flick")
	}
}

func TestCarouselVerticalScrollFollowsPointer(t *testing.T) {
	a := carouselTestFixture(t)
	a.o.rows[a.tab] = []Row{{Key: "text", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: strings.Repeat("Reading. ", 1200)}}}}}
	tt := ui.NewTester(a.view, 1440, 800)
	frames(tt, a.o)
	tt.Advance(250 * time.Millisecond)
	x := a.carouselScroll.X()
	tt.Wheel(ui.Point{X: 80, Y: 400}, 7, -21, true, 0)
	if a.carouselScroll.X() != x {
		t.Errorf("scrolling over the inert neighbor nudged the rail by %g", a.carouselScroll.X()-x)
	}

	a.o.state.Tabs = append(a.o.state.Tabs, Tab{ID: "short", Title: "Short", Peer: self, Loaded: true})
	a.insert(a.active, "right", &tile{tab: "short"})
	a.bump()
	frames(tt, a.o)
	tt.Advance(250 * time.Millisecond)
	x = a.carouselScroll.X()
	chat := a.chatScrollFor("ws-center")
	y := chat.Y()
	tt.Wheel(ui.Point{X: 420, Y: 400}, 5, -30, true, 0)
	if a.carouselScroll.X() != x || abs32(chat.Y()-(y-30)) > 0.5 || a.active.tab != "short" {
		t.Fatalf("expected scroll on left without focus change: tab=%s rail=%g chat=%g", a.active.tab, a.carouselScroll.X()-x, chat.Y()-y)
	}
}

func TestWideTableOwnsHorizontalScroll(t *testing.T) {
	a := carouselTestFixture(t)
	columns := [][]Span{{{Text: "First column"}}, {{Text: "Second column"}}, {{Text: "Third column"}}}
	for range 8 {
		columns = append(columns, []Span{{Text: "Wide comparison column"}})
	}
	columns = append(columns, []Span{{Text: "Last column"}})
	a.o.rows[a.tab] = []Row{
		{Key: "prompt", Kind: "you", Text: "Compare"},
		{Key: "text", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: strings.Repeat("Earlier paragraph. ", 240)}}}},
		{Key: "small", Kind: "md", Block: &Block{Type: "table", Rows: [][][]Span{{{{Text: "Narrow table"}}}}}},
		{Key: "wide", Kind: "md", Block: &Block{Type: "table", Rows: [][][]Span{columns}}},
	}
	tt := ui.NewTester(a.view, 1440, 860)
	frames(tt, a.o)
	tt.Advance(250 * time.Millisecond)
	cell := func(text string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(text)
		if !ok || r.Y < 0 || r.Y > 860 {
			t.Fatalf("missing table cell %q: %+v", text, r)
		}
		return r
	}
	start := cell("Second column")
	point := ui.Point{X: start.X + 8, Y: start.Y + 8}
	rail := a.carouselScroll.X()
	stable := func() {
		t.Helper()
		if a.activeWS != 1 || a.home || a.carouselScroll.X() != rail {
			t.Fatalf("scroll over table moved workspace: home=%v workspace=%d rail=%.1f, want %.1f", a.home, a.activeWS, a.carouselScroll.X(), rail)
		}
	}
	tt.Wheel(point, 64, 3, true, 0)
	stable()
	if x := cell("Second column").X; abs32(start.X-x-64) > 1 {
		t.Fatalf("table did not follow trackpad: %.1f -> %.1f", start.X, x)
	}
	tt.Wheel(point, 4000, 0, true, 0)
	tt.Wheel(point, 80, 0, true, 0)
	stable()
	if r := cell("Last column"); r.X < point.X || r.X+r.W > (1440+carouselCardWidth(nil, 1440))/2 {
		t.Fatalf("last column not visible: %+v", r)
	}
	tt.Wheel(point, -4000, 0, true, 0)
	tt.Wheel(point, -80, 0, true, 0)
	stable()
	if x := cell("Second column").X; x != start.X {
		t.Fatalf("table did not return to its start: %.1f, want %.1f", x, start.X)
	}
	tt.Wheel(point, 0, 40, false, ui.Shift)
	if cell("Second column").X >= start.X {
		t.Fatal("Shift+wheel did not scroll the table")
	}
	stable()
	chat := a.chatScrollFor(a.tab)
	y := chat.Y()
	tt.Wheel(point, 0, -72, true, 0)
	if chat.Y() >= y {
		t.Fatal("vertical wheel did not scroll the transcript")
	}
	stable()
	tt.Advance(220 * time.Millisecond)
	narrow := cell("Narrow table")
	tt.Wheel(ui.Point{X: narrow.X + 8, Y: narrow.Y + 8}, 64, 0, true, 0)
	if a.activeWS != 2 {
		t.Fatal("a table that fits should not intercept a workspace flick")
	}
}

func TestCarouselWideNarrowSplitToggleAndClick(t *testing.T) {
	a := carouselTestFixture(t)

	// 1. Wide 1440x860 window renders both left and right peek neighbors.
	tt := ui.NewTester(a.view, 1440, 860)
	frames(tt, a.o)

	if !a.carouselActive(1440) {
		t.Fatal("expected carouselActive(1440) to be true")
	}
	if !tt.HasText("Peer handshakes converged") {
		t.Fatalf("expected left peek preview text in wide carousel, got texts: %v", tt.Texts())
	}
	if !tt.HasText("All 142 vitest checks passed") {
		t.Fatalf("expected right peek preview text in wide carousel, got texts: %v", tt.Texts())
	}

	// Optional Retina PNG capture when ORB_CAROUSEL_SHOT_DIR is set.
	if dir := os.Getenv("ORB_CAROUSEL_SHOT_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		tt.SetScale(2)
		tt.SetDark(false)
		frames(tt, a.o)
		savePNG(t, filepath.Join(dir, "01-desktop-carousel-light.png"), tt.Image())

		tt.SetDark(true)
		a.bump()
		frames(tt, a.o)
		savePNG(t, filepath.Join(dir, "02-desktop-carousel-dark.png"), tt.Image())

		tt.SetDark(false)
		a.bump()
		tt.SetScale(1)
		frames(tt, a.o)
	}

	// 2. Narrow 900x760 window hides carousel cleanly.
	tt.Resize(900, 760)
	frames(tt, a.o)
	if a.carouselActive(900) {
		t.Fatal("expected carouselActive(900) to be false")
	}
	if tt.HasText("Peer handshakes converged") || tt.HasText("All 142 vitest checks passed") {
		t.Fatal("expected peek neighbors to be hidden on narrow 900px window")
	}

	// Restore wide window.
	tt.Resize(1440, 860)
	frames(tt, a.o)

	// 3. Clicking the left peek neighbor switches a.activeWS from 1 to 0 and glides smoothly
	// along the 185ms spring curve (never jumping instantaneously in 1-2 frames).
	tt.ClickAt(ui.Point{X: 120, Y: 360})
	tt.Frame()
	if a.activeWS != 0 || a.tab != "ws-left" {
		t.Fatalf("clicking left peek: activeWS=%d tab=%q, want 0 / ws-left", a.activeWS, a.tab)
	}
	// Mid-glide check: at 65ms into the spring, scrollX must be strictly in transit between targets[1] and targets[2].
	tt.Advance(65 * time.Millisecond)
	midX := a.carouselScroll.X()
	lo, hi := a.carouselTargets[1]+10, a.carouselTargets[2]-10
	if midX <= lo || midX >= hi {
		t.Fatalf("expected smooth mid-glide scrollX in (%.1f, %.1f) at 65ms, got %.1f", lo, hi, midX)
	}
	// Advance past the spring glide so ws[0] (rail slot 1) settles cleanly in center.
	tt.Advance(350 * time.Millisecond)
	frames(tt, a.o)
	if a.carouselScroll != nil && abs32(a.carouselScroll.X()-a.carouselTargets[1]) > 2 {
		t.Fatalf("expected carousel scroll to settle near targets[1]=%.1f, got X=%.1f", a.carouselTargets[1], a.carouselScroll.X())
	}

	// Clicking the far-left peek neighbor from ws[0] glides cleanly onto the ORB Home page (rail slot 0).
	tt.ClickAt(ui.Point{X: 120, Y: 360})
	tt.Frame()
	if !a.home || a.carouselRailIndex() != 0 {
		t.Fatalf("clicking left peek from ws[0]: home=%v railIdx=%d, want true / 0", a.home, a.carouselRailIndex())
	}
	tt.Advance(350 * time.Millisecond)
	frames(tt, a.o)
	// Clicking the right peek neighbor from Home glides smoothly back to ws[0].
	tt.ClickAt(ui.Point{X: 1320, Y: 360})
	tt.Frame()
	if a.home || a.activeWS != 0 {
		t.Fatalf("clicking right peek from Home: home=%v activeWS=%d, want false / 0", a.home, a.activeWS)
	}
	tt.Advance(350 * time.Millisecond)
	frames(tt, a.o)

	// Clicking the right peek neighbor glides smoothly back to 1.
	tt.ClickAt(ui.Point{X: 1320, Y: 360})
	frames(tt, a.o)
	if a.activeWS != 1 || a.tab != "ws-center" {
		t.Fatalf("clicking right peek: activeWS=%d tab=%q, want 1 / ws-center", a.activeWS, a.tab)
	}
	tt.Advance(350 * time.Millisecond)
	frames(tt, a.o)

	// 4. Toggling carouselOff disables carousel even on wide window.
	a.carouselOff = true
	a.bump()
	frames(tt, a.o)
	if a.carouselActive(1440) {
		t.Fatal("expected carouselActive to be false when carouselOff=true")
	}
	if tt.HasText("Peer handshakes converged") {
		t.Fatal("expected peeks to be hidden when carouselOff=true")
	}

	// 5. Re-enable carousel, preserve a real draft on a side workspace, and split the active
	// workspace: ALL real components (including both split tiles & side drafts!) stay on the rail.
	a.carouselOff = false
	a.drafts["ws-left"] = "Keep this real draft visible"
	a.insert(a.active, "right", &tile{tab: fileTabID("mitosis", "notes.md")})
	if a.files == nil {
		a.files = map[string]*filePaneState{}
	}
	a.files[fileTabID("mitosis", "notes.md")] = &filePaneState{
		name:    "notes.md",
		content: "# Split tile on carousel\n\nBoth tiles remain genuine components.",
	}
	a.bump()
	frames(tt, a.o)
	if !a.carouselActive(1440) {
		t.Fatal("expected carouselActive to remain true for split workspaces on wide window")
	}
	if a.drafts["ws-left"] != "Keep this real draft visible" {
		t.Fatalf("expected side workspace draft to stay preserved, got %q", a.drafts["ws-left"])
	}
	if !tt.HasText("notes.md") || !tt.HasText("Save") {
		t.Fatalf("expected split file tile to render inside carousel workspace, got texts: %v", tt.Texts())
	}
	if dir := os.Getenv("ORB_CAROUSEL_SHOT_DIR"); dir != "" {
		tt.SetScale(2)
		tt.SetDark(true)
		a.bump()
		frames(tt, a.o)
		savePNG(t, filepath.Join(dir, "03-desktop-carousel-split-dark.png"), tt.Image())
		tt.SetDark(false)
		tt.SetScale(1)
		a.bump()
		frames(tt, a.o)
	}

	// 6. Strict vertical axis-lock: vertical/diagonal scroll must NEVER drift the carousel sideways.
	startX := a.carouselScroll.X()
	for range 8 {
		tt.Scroll(ui.Point{X: 720, Y: 400}, 2, 18)
	}
	tt.Frame()
	if abs32(a.carouselScroll.X()-startX) > 1 {
		t.Fatalf("vertical/diagonal scroll drifted carousel horizontally: startX=%.1f now=%.1f", startX, a.carouselScroll.X())
	}
}

func savePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	if img == nil {
		t.Fatalf("nil image for %s", path)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode %s: %v", path, err)
	}
}

func TestTypingInPromptBoxNeverLosesFocusInCarousel(t *testing.T) {
	tabs := []Tab{
		{ID: "ws-left", Title: "left", Peer: self, Where: "macbook", Loaded: true},
		{ID: "ws-center", Title: "center", Peer: self, Where: "this computer", Loaded: true},
		{ID: "ws-right", Title: "right", Peer: self, Where: "linux", Loaded: true},
	}
	o := testOrb(State{Self: self, Up: true, Tabs: tabs}, Home{Machines: machines(1)}, map[string][]Row{
		"ws-left":   {{Key: "l1", Kind: "you", Text: "left msg"}},
		"ws-center": {{Key: "c1", Kind: "you", Text: "center msg"}},
		"ws-right":  {{Key: "r1", Kind: "you", Text: "right msg"}},
	})
	a := testApp(t, o)
	a.syncTabs()
	a.selectWorkspace(1, true)
	tt := ui.NewTester(a.view, 1440, 860)
	frames(tt, a.o)

	revBefore := a.rev.Get()
	tt.Type("hello")
	frames(tt, a.o)
	if a.rev.Get() != revBefore {
		t.Fatalf("typing inside focused prompt caused full-window rev bump (%d -> %d)", revBefore, a.rev.Get())
	}
	if a.drafts["ws-center"] != "hello" {
		t.Fatalf("draft after typing = %q, want hello", a.drafts["ws-center"])
	}
	if !a.active.boxAt.FocusWithin() {
		t.Fatal("prompt box lost focus after typing characters in carousel")
	}

	// Even if a live Mitosis state update triggers a.bump() mid-sentence, prompt keeps focus!
	a.bump()
	frames(tt, a.o)
	tt.Type(" world")
	frames(tt, a.o)
	if a.drafts["ws-center"] != "hello world" {
		t.Fatalf("draft after mid-sentence bump = %q, want %q", a.drafts["ws-center"], "hello world")
	}
	if !a.active.boxAt.FocusWithin() {
		t.Fatal("prompt box lost focus across live bump in carousel")
	}
}

func TestClickTabsModelSelectorAndMagneticFlick(t *testing.T) {
	tabs := []Tab{
		{ID: "ws-left", Title: "alpha tab", Peer: self, Where: "this computer", Model: "anthropic/claude-opus-4-6", Models: []string{"anthropic/claude-opus-4-6", "openai/gpt-5.4"}, Loaded: true},
		{ID: "ws-center", Title: "beta tab", Peer: self, Where: "this computer", Model: "anthropic/claude-opus-4-6", Models: []string{"anthropic/claude-opus-4-6", "openai/gpt-5.4"}, Loaded: true},
		{ID: "ws-right", Title: "gamma tab", Peer: self, Where: "this computer", Model: "openai/gpt-5.4", Models: []string{"anthropic/claude-opus-4-6", "openai/gpt-5.4"}, Loaded: true},
	}
	o := testOrb(State{Up: true, Self: self, Tabs: tabs}, Home{Machines: machines(1)}, map[string][]Row{
		"ws-left":   {{Key: "l1", Kind: "you", Text: "left msg"}},
		"ws-center": {{Key: "c1", Kind: "you", Text: "center msg"}},
		"ws-right":  {{Key: "r1", Kind: "you", Text: "right msg"}},
	})
	a := testApp(t, o)
	a.syncTabs()
	a.selectWorkspace(1, true)

	tt := ui.NewTester(a.view, 1440, 860)
	frames(tt, a.o)

	// 1. Clicking a Top Bar tab chip switches workspace cleanly via press() bridge.
	tt.Click("alpha tab")
	frames(tt, a.o)
	if a.activeWS != 0 || a.tab != "ws-left" {
		t.Fatalf("clicking top bar tab: activeWS=%d tab=%q, want 0 / ws-left", a.activeWS, a.tab)
	}
	if got := a.wsFocusProgress(0); got < 0.95 {
		t.Fatalf("expected reactive wsFocusProgress(0) near 1.0 after settling, got %.2f", got)
	}

	// 2. Clicking the model selector in the prompt bar actually opens the model popover,
	// clicking an option inside it works, and clicking outside / Escape closes it cleanly!
	tt.Click("claude-opus-4-6")
	frames(tt, a.o)
	if a.model != "ws-left" {
		t.Fatalf("clicking model selector: a.model=%q, want %q", a.model, "ws-left")
	}
	if !tt.HasText("gpt-5.4") {
		t.Fatalf("expected model popover to show gpt-5.4 option, got texts: %v", tt.Texts())
	}
	// Clicking outside the popover closes it cleanly.
	tt.ClickAt(ui.Point{X: 40, Y: 100})
	frames(tt, a.o)
	if a.model != "" {
		t.Fatalf("clicking outside model popover: a.model=%q, want empty", a.model)
	}
	// Re-open and verify Escape closes it too.
	tt.Click("claude-opus-4-6")
	frames(tt, a.o)
	if a.model != "ws-left" {
		t.Fatalf("re-opening model selector: a.model=%q, want %q", a.model, "ws-left")
	}
	tt.KeyPress(0, ui.KeyEscape)
	frames(tt, a.o)
	if a.model != "" {
		t.Fatalf("pressing Escape on model popover: a.model=%q, want empty", a.model)
	}

	// 3. Quick horizontal flick commits immediately in-flight (magnetic snap, no waiting state!).
	tt.Scroll(ui.Point{X: 720, Y: 400}, 18, 0)
	tt.Frame()
	if a.activeWS != 1 {
		t.Fatalf("expected immediate magnetic flick to workspace 1, got activeWS=%d", a.activeWS)
	}
	// Mid-glide at 60ms: wsFocusProgress(1) is progressively rising between 0 and 1!
	tt.Advance(60 * time.Millisecond)
	p1 := a.wsFocusProgress(1)
	if p1 <= 0.05 || p1 >= 0.99 {
		t.Fatalf("expected progressive wsFocusProgress(1) in (0.05, 0.99) mid-glide, got %.2f", p1)
	}

	// 4. Rapid opposite-direction flick unlocks immediately (ZERO 1–2s freeze!).
	tt.Scroll(ui.Point{X: 720, Y: 400}, -18, 0)
	tt.Frame()
	if a.activeWS != 0 {
		t.Fatalf("expected rapid reverse flick to unlock immediately back to 0, got activeWS=%d", a.activeWS)
	}
}

func TestMidParagraphEditNeverJumpsCaretDuringLiveUpdates(t *testing.T) {
	tabs := []Tab{
		{ID: "ws-left", Title: "left", Peer: self, Where: "this computer", Loaded: true},
		{ID: "ws-center", Title: "center", Peer: self, Where: "this computer", Loaded: true, Busy: true},
		{ID: "ws-right", Title: "right", Peer: self, Where: "this computer", Loaded: true},
	}
	o := testOrb(State{Up: true, Self: self, Tabs: tabs}, Home{Machines: machines(1)}, map[string][]Row{
		"ws-center": {{Key: "r1", Kind: "md", Block: &Block{Type: "p", Text: "streaming response"}}},
	})
	a := testApp(t, o)
	a.syncTabs()
	a.selectWorkspace(1, true)
	tt := ui.NewTester(a.view, 1440, 860)
	frames(tt, a.o)

	tt.Type("hello world")
	tt.Frame()
	// Move caret into the middle (before " world").
	for range 6 {
		tt.KeyPress(0, ui.KeyLeft)
	}
	tt.Frame()

	// Simulate live streaming tokens + background Mitosis updates arriving while editing mid-paragraph!
	o.rows["ws-center"] = append(o.rows["ws-center"], Row{Key: "r2", Kind: "md", Block: &Block{Type: "p", Text: "more streamed tokens"}})
	o.state.Tabs[1].Status = "reading files…"
	a.bumpData()
	tt.Frame()
	a.bump()
	tt.Frame()

	// Typing now MUST insert at the middle caret, NEVER jumping to the end!
	tt.Type(" dear")
	tt.Frame()
	if got := a.drafts["ws-center"]; got != "hello dear world" {
		t.Fatalf("caret jumped during live updates: draft = %q, want %q", got, "hello dear world")
	}
}

func TestHomePromptNeverJumpsCaretDuringLiveUpdates(t *testing.T) {
	o := testOrb(State{Up: true, Self: self, Tabs: []Tab{
		{ID: "bg-1", Title: "bg", Peer: self, Where: "this computer", Loaded: true, Busy: true},
	}}, Home{Machines: machines(1)}, map[string][]Row{})
	a := testApp(t, o)
	a.syncTabs()
	a.showHome(true)
	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, a.o)

	tt.Type("hello world")
	tt.Frame()
	for range 6 {
		tt.KeyPress(0, ui.KeyLeft)
	}
	tt.Frame()

	// Fire repeated background Mitosis updates + UI bumps while typing mid-sentence on Home!
	for i := range 5 {
		o.state.Tabs[0].Status = "streaming tick " + string(rune('0'+i))
		a.bumpData()
		tt.Frame()
		a.bump()
		tt.Frame()
	}

	tt.Type(" sweet")
	tt.Frame()
	if got := a.drafts[""]; got != "hello sweet world" {
		t.Fatalf("Home prompt caret jumped during live updates: draft = %q, want %q", got, "hello sweet world")
	}
}
