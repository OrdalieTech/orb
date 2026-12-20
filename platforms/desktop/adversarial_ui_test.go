package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func assertCarouselInvariants(t *testing.T, a *app, context string) {
	t.Helper()
	if a.carouselScroll != nil {
		x := a.carouselScroll.X()
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			t.Fatalf("%s: carouselScroll.X() is invalid: %v", context, x)
		}
	}
	if len(a.workspaces) > 0 {
		if a.activeWS < 0 || a.activeWS >= len(a.workspaces) {
			t.Fatalf("%s: activeWS=%d out of range [0,%d)", context, a.activeWS, len(a.workspaces))
		}
	}
	for i := range a.workspaces {
		p := a.wsFocusProgress(i)
		if math.IsNaN(float64(p)) || math.IsInf(float64(p), 0) || p < 0 || p > 1 {
			t.Fatalf("%s: wsFocusProgress(%d)=%v out of [0,1]", context, i, p)
		}
	}
}

func makeAdversarialApp(t *testing.T, numWS int) *app {
	t.Helper()
	tabs := make([]Tab, 0, numWS)
	rows := make(map[string][]Row, numWS)
	for i := 0; i < numWS; i++ {
		id := fmt.Sprintf("adv-ws-%02d", i)
		tabs = append(tabs, Tab{
			ID:     id,
			Title:  fmt.Sprintf("workspace %02d", i),
			Peer:   self,
			Where:  "macbook",
			CWD:    "~/orb-main",
			Model:  "claude-opus-4-6",
			Models: []string{"claude-opus-4-6", "claude-sonnet-4-5", "gpt-5.4"},
			Loaded: true,
			Busy:   i%3 == 0,
		})
		rows[id] = []Row{
			{Key: id + "-u0", Kind: "you", Text: fmt.Sprintf("Prompt for workspace %02d", i)},
			{Key: id + "-r0", Kind: "run", Say: spoken("2 reads")},
			{Key: id + "-m0", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: fmt.Sprintf("Response for workspace %02d is ready.", i)}}}},
		}
	}
	st := State{
		Self: self,
		Up:   true,
		Tabs: tabs,
	}
	home := Home{
		Machines: []Machine{
			{ID: self, Name: "macbook", Self: true, Connected: true},
			{ID: "orb:PEER001", Name: "linux-box", Connected: true},
		},
		Entries: []Entry{
			{Key: "rec-1", Title: "recent thread alpha", CWD: "~/orb-main", Machine: self},
			{Key: "rec-2", Title: "recent thread beta", CWD: "~/orb-main/platforms/desktop", Machine: "orb:PEER001"},
		},
	}
	a := testApp(t, testOrb(st, home, rows))
	a.workspaces = nil
	for i := 0; i < numWS; i++ {
		id := fmt.Sprintf("adv-ws-%02d", i)
		leaf := &tile{tab: id, tabs: []string{id}}
		a.workspaces = append(a.workspaces, a.newWorkspace(leaf))
	}
	if numWS > 0 {
		a.home = false
		a.activeWS = min(1, numWS-1)
		a.root = a.workspaces[a.activeWS].root
		a.active = a.workspaces[a.activeWS].active
		a.tab = a.active.tab
	}
	return a
}

func TestAdversarialCarouselResizeSplitCloseChaos(t *testing.T) {
	a := makeAdversarialApp(t, 5)
	tt := ui.NewTester(a.view, 1440, 860)
	frames(tt, a.o)
	assertCarouselInvariants(t, a, "initial 1440")

	// 1. Rapidly resize across the 1160px threshold mid-glide while editing text in prompt box.
	initialTab := a.tab
	tt.Type("hello carousel")
	frames(tt, a.o)
	if a.drafts[initialTab] != "hello carousel" {
		t.Fatalf("expected prompt draft to contain typed text, got %q", a.drafts[initialTab])
	}

	// Start a glide to workspace 3, then hammer window resizes mid-glide!
	a.selectWorkspace(3, false)
	a.bump()
	tt.Advance(30 * time.Millisecond)

	widths := []float32{1440, 900, 1440, 1159, 1160, 640, 1920, 1440}
	for _, w := range widths {
		tt.Resize(w, 860)
		tt.Advance(20 * time.Millisecond)
		frames(tt, a.o)
		assertCarouselInvariants(t, a, fmt.Sprintf("resize-%v", w))
	}
	if a.drafts[initialTab] != "hello carousel" {
		t.Fatalf("prompt draft lost during resize chaos: got %q", a.drafts[initialTab])
	}

	// 2. Toggle Overview during resize chaos.
	a.overview = true
	a.bump()
	for _, w := range []float32{900, 1160, 1440, 640, 1440} {
		tt.Resize(w, 860)
		frames(tt, a.o)
		assertCarouselInvariants(t, a, fmt.Sprintf("overview-resize-%v", w))
	}
	a.overview = false
	a.bump()
	frames(tt, a.o)

	// 3. Split workspaces at index 0, middle, and last (2-way and 3-way), resize across threshold, zoom/unzoom, close one tile of 3-way split.
	for _, idx := range []int{0, 2, len(a.workspaces) - 1} {
		a.selectWorkspace(idx, false)
		a.bump()
		frames(tt, a.o)

		// 2-way split
		a.split(a.active, "right", &tile{tab: a.tab, tabs: []string{a.tab}})
		a.bump()
		frames(tt, a.o)
		assertCarouselInvariants(t, a, fmt.Sprintf("split2-idx-%d", idx))

		// 3-way split
		a.split(a.active, "bottom", &tile{tab: a.tab, tabs: []string{a.tab}})
		a.bump()
		frames(tt, a.o)
		assertCarouselInvariants(t, a, fmt.Sprintf("split3-idx-%d", idx))

		// Resize across 1160 while 3-way split
		tt.Resize(900, 860)
		frames(tt, a.o)
		tt.Resize(1440, 860)
		frames(tt, a.o)

		// Zoom and unzoom
		a.zoom(a.active)
		a.bump()
		frames(tt, a.o)
		assertCarouselInvariants(t, a, fmt.Sprintf("zoom-idx-%d", idx))

		a.zoom(a.active)
		a.bump()
		frames(tt, a.o)
		assertCarouselInvariants(t, a, fmt.Sprintf("unzoom-idx-%d", idx))

		// Close one tile of the 3-way split
		a.unsplit(a.active)
		a.bump()
		frames(tt, a.o)
		assertCarouselInvariants(t, a, fmt.Sprintf("unsplit-idx-%d", idx))
	}

	// 4. The view reorders its conversations by activity while the carousel is active: the
	// workspaces follow, the one shown stays shown, and carouselOff toggles mid-glide.
	a.selectWorkspace(2, false)
	a.bump()
	tt.Advance(30 * time.Millisecond)
	shown := a.workspaces[a.activeWS]

	tabs := a.o.state.Tabs
	a.o.state.Tabs = append([]Tab{tabs[len(tabs)-1]}, tabs[:len(tabs)-1]...)
	a.bump()
	frames(tt, a.o)
	assertCarouselInvariants(t, a, "view-order-last-to-first")
	if a.workspaces[a.activeWS] != shown {
		t.Fatal("the view's order moved the workspace shown away")
	}

	a.o.state.Tabs = tabs
	a.bump()
	frames(tt, a.o)
	assertCarouselInvariants(t, a, "view-order-back")

	// Start glide and toggle carouselOff mid-glide via shortcut
	a.selectWorkspace(1, false)
	a.bump()
	tt.Advance(25 * time.Millisecond)
	tt.Key(cmd, ui.KeyBackslash)
	frames(tt, a.o)
	assertCarouselInvariants(t, a, "carouselOff-on-mid-glide")
	if !a.carouselOff {
		t.Fatal("expected Cmd+\\ to toggle carouselOff=true")
	}
	tt.Key(cmd, ui.KeyBackslash)
	frames(tt, a.o)
	assertCarouselInvariants(t, a, "carouselOff-off-mid-glide")
	if a.carouselOff {
		t.Fatal("expected Cmd+\\ to toggle carouselOff=false")
	}

	// 5. Closing is a layout action only: a lone conversation pane stays, mid-glide or not. The
	// view unloading conversations is what takes their workspaces, one at a time down to Home.
	a.selectWorkspace(len(a.workspaces)-1, false)
	a.bump()
	tt.Advance(25 * time.Millisecond)
	before := len(a.workspaces)
	a.closeWorkspacePane(a.activeWS, a.workspaces[a.activeWS].active)
	a.bump()
	frames(tt, a.o)
	assertCarouselInvariants(t, a, "close-active-mid-glide")
	if len(a.workspaces) != before {
		t.Fatalf("closing a lone conversation pane took its workspace: %d of %d", len(a.workspaces), before)
	}
	for len(a.o.state.Tabs) > 0 {
		a.o.state.Tabs = a.o.state.Tabs[1:]
		a.bump()
		frames(tt, a.o)
		assertCarouselInvariants(t, a, fmt.Sprintf("unloaded-to-%d", len(a.o.state.Tabs)))
	}
	if len(a.workspaces) != 0 || !a.home {
		t.Fatalf("expected Home once the view keeps nothing loaded, %d workspaces", len(a.workspaces))
	}

	// 6. Recreate / open back up to 12 workspaces from 0!
	for i := 0; i < 12; i++ {
		id := fmt.Sprintf("reborn-ws-%02d", i)
		a.o.state.Tabs = append(a.o.state.Tabs, Tab{
			ID:     id,
			Title:  fmt.Sprintf("reborn %02d", i),
			Peer:   self,
			Where:  "macbook",
			CWD:    "~/orb-main",
			Model:  "claude-opus-4-6",
			Loaded: true,
		})
		a.o.rows[id] = []Row{{Key: id + "-u", Kind: "you", Text: "reborn " + id}}
		a.show(id)
		a.bump()
		frames(tt, a.o)
		assertCarouselInvariants(t, a, fmt.Sprintf("recreate-%d", i))
	}
	if len(a.workspaces) != 12 {
		t.Fatalf("expected 12 workspaces after recreate, got %d", len(a.workspaces))
	}
}

func TestAdversarialModalOverlayKeyboardCollisionChaos(t *testing.T) {
	a := makeAdversarialApp(t, 4)
	tt := ui.NewTester(a.view, 1440, 860)
	frames(tt, a.o)

	// 1. Open Cmd+K palette -> type query -> press Cmd+, (Settings) -> Escape
	tt.Key(cmd, ui.KeyK)
	frames(tt, a.o)
	if !a.palette {
		t.Fatal("expected Cmd+K to open palette")
	}
	tt.Type("split")
	frames(tt, a.o)

	tt.Key(cmd, ui.KeyComma)
	frames(tt, a.o)
	tt.Key(0, ui.KeyEscape)
	frames(tt, a.o)
	tt.Key(0, ui.KeyEscape)
	frames(tt, a.o)

	// 2. Open shortcuts (?) -> type filter -> Escape
	tt.Key(cmd, ui.KeySlash)
	frames(tt, a.o)
	if !a.shortcutsOpen {
		t.Fatal("expected Cmd+/ to open shortcuts overlay")
	}
	a.shortcutsQuery = "carousel"
	a.bump()
	frames(tt, a.o)
	tt.Key(0, ui.KeyEscape)
	frames(tt, a.o)

	// 3. Open Cmd+T launcher -> browse -> Escape
	tt.Key(cmd, ui.KeyT)
	frames(tt, a.o)
	tt.Key(0, ui.KeyEscape)
	frames(tt, a.o)

	// 4. Open Model popover (Ctrl+M) -> type filter -> live streaming + active tab removal -> Escape
	tt.Key(ui.Ctrl, ui.KeyM)
	frames(tt, a.o)
	if a.model == "" {
		t.Fatal("expected Ctrl+M to open model popover")
	}
	tt.Type("opus")
	a.bumpData()
	frames(tt, a.o)

	// Remove active tab from o.state.Tabs WHILE model popover is open!
	activeID := a.tab
	var kept []Tab
	for _, tb := range a.o.state.Tabs {
		if tb.ID != activeID {
			kept = append(kept, tb)
		}
	}
	a.o.state.Tabs = kept
	a.bumpData()
	frames(tt, a.o)
	tt.Key(0, ui.KeyEscape)
	frames(tt, a.o)

	// Restore active tab for Rename test
	a.o.state.Tabs = append(a.o.state.Tabs, Tab{
		ID: activeID, Title: "restored", Peer: self, Where: "macbook", CWD: "~/orb-main", Model: "claude-opus-4-6", Loaded: true,
	})
	a.bumpData()
	frames(tt, a.o)

	// 5. Open Rename (Cmd+R) with empty / unicode / 200-char string + live streaming + active tab removal!
	tt.Key(cmd, ui.KeyR)
	frames(tt, a.o)
	if a.rename == nil {
		t.Fatal("expected Cmd+R to open rename modal")
	}
	for _, candidate := range []string{
		"",
		"🚀 日本語 émojis & symbols — αβγ",
		strings.Repeat("x", 200),
	} {
		a.rename.name = candidate
		a.bumpData()
		frames(tt, a.o)
	}
	// Remove active tab while Rename modal is open!
	a.o.state.Tabs = kept
	a.bumpData()
	frames(tt, a.o)
	tt.Key(0, ui.KeyEscape)
	frames(tt, a.o)

	// 6. Home screen interactions: empty state (0 machines, 0 tabs, offline daemon)
	a.o.state.Up = false
	a.o.state.Tabs = nil
	a.o.home = Home{}
	a.workspaces = nil
	a.root = nil
	a.active = nil
	a.home = true
	a.bump()
	frames(tt, a.o)

	// Press shortcuts while on empty Home screen (a.active may be nil or empty)
	tt.Key(cmd, ui.KeyK)
	frames(tt, a.o)
	tt.Key(0, ui.KeyEscape)
	frames(tt, a.o)
	tt.Key(cmd, ui.KeyG)
	frames(tt, a.o)
	tt.Key(cmd, ui.KeySlash)
	frames(tt, a.o)
	tt.Key(0, ui.KeyEscape)
	frames(tt, a.o)
}

func TestAdversarialPromptEditingScrollFileThemeChaos(t *testing.T) {
	a := makeAdversarialApp(t, 5)
	// Populate workspace 0 with 200 rows for scroll retention testing.
	ws0ID := "adv-ws-00"
	bigRows := make([]Row, 0, 200)
	for i := 0; i < 200; i++ {
		bigRows = append(bigRows, Row{
			Key:  fmt.Sprintf("big-%03d", i),
			Kind: "md",
			Block: &Block{
				Type:  "p",
				Spans: []Span{{Text: fmt.Sprintf("Conversation row %03d with enough text to occupy vertical space.", i)}},
			},
		})
	}
	a.o.rows[ws0ID] = bigRows
	a.selectWorkspace(0, false)

	tt := ui.NewTester(a.view, 1440, 860)
	frames(tt, a.o)

	// 1. Type text, move caret to middle, stream 30 live rows + status updates, type more characters, verify exact caret preservation!
	tt.Type("hello world")
	frames(tt, a.o)
	for i := 0; i < 6; i++ {
		tt.Key(0, ui.KeyLeft)
	}
	frames(tt, a.o)

	for i := 0; i < 30; i++ {
		a.o.rows[ws0ID] = append(a.o.rows[ws0ID], Row{
			Key:  fmt.Sprintf("stream-%02d", i),
			Kind: "md",
			Block: &Block{
				Type:  "p",
				Spans: []Span{{Text: fmt.Sprintf("Live streamed chunk %02d", i)}},
			},
		})
		a.o.state.Tabs[0].Status = fmt.Sprintf("thinking step %d...", i)
		a.bumpData()
		tt.Frame()
	}
	tt.Type(" brave")
	frames(tt, a.o)
	if a.drafts[ws0ID] != "hello brave world" {
		t.Fatalf("caret lost or shifted during 30 live streaming ticks: got %q, want %q", a.drafts[ws0ID], "hello brave world")
	}

	// 2. Slash command, @ mention, huge paste, send while busy, abort while busy.
	a.typed = "/help"
	a.bump()
	frames(tt, a.o)
	a.typed = "@app.go"
	a.bump()
	frames(tt, a.o)
	a.typed = strings.Repeat("huge pasted payload ", 250)
	a.bump()
	frames(tt, a.o)

	if tb := a.o.tab(ws0ID); tb != nil {
		tb.Busy = true
		a.send(tb, "steer while busy")
		a.bumpData()
		frames(tt, a.o)
		tt.Key(cmd, ui.KeyPeriod) // abort while busy
		frames(tt, a.o)
	}

	// 3. Scroll up in 200-row conversation, stream 20 new rows, switch 3 workspaces away and back.
	if sc := a.chatScrollFor(ws0ID); sc != nil {
		sc.ScrollTo(0, 120)
		frames(tt, a.o)
		savedY := sc.Y()
		for i := 0; i < 20; i++ {
			a.o.rows[ws0ID] = append(a.o.rows[ws0ID], Row{
				Key:  fmt.Sprintf("after-scroll-%02d", i),
				Kind: "md",
				Block: &Block{
					Type:  "p",
					Spans: []Span{{Text: fmt.Sprintf("Post-scroll row %02d", i)}},
				},
			})
			a.bumpData()
			tt.Frame()
		}
		// Switch to workspace 4 (past carouselMountSpan=1) and back to 0.
		a.selectWorkspace(4, false)
		a.bump()
		frames(tt, a.o)
		a.selectWorkspace(0, false)
		a.bump()
		frames(tt, a.o)
		if sc2 := a.chatScrollFor(ws0ID); sc2 != nil && savedY > 0 {
			if math.IsNaN(float64(sc2.Y())) || math.IsInf(float64(sc2.Y()), 0) {
				t.Fatalf("scroll Y became invalid after workspace round-trip: %v", sc2.Y())
			}
		}
	}

	// 4. File pane chaos: open real temp file, edit, save, reload, open missing file, close dirty file.
	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "adversarial.go")
	if err := os.WriteFile(tmpFile, []byte("package main\n\nfunc hello() {}\n"), 0o644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	fid := fileTabID(self, tmpFile)
	if a.files == nil {
		a.files = map[string]*filePaneState{}
	}
	a.files[fid] = &filePaneState{
		path:         tmpFile,
		name:         "adversarial.go",
		content:      "package main\n\nfunc hello() {}\n",
		savedContent: "package main\n\nfunc hello() {}\n",
	}
	a.show(fid)
	a.bump()
	frames(tt, a.o)

	// Edit file content (dirty)
	a.files[fid].content = "package main\n\nfunc hello() { println(\"edited\") }\n"
	a.bump()
	frames(tt, a.o)

	// Save file pane
	a.saveFilePane(fid, false)
	a.bump()
	frames(tt, a.o)

	// Open a missing/error file pane
	missingID := fileTabID(self, filepath.Join(tmpDir, "does-not-exist.go"))
	a.files[missingID] = &filePaneState{
		path: filepath.Join(tmpDir, "does-not-exist.go"),
		name: "does-not-exist.go",
		err:  "open does-not-exist.go: no such file or directory",
	}
	a.show(missingID)
	a.bump()
	frames(tt, a.o)

	// Switch between Light and Dark themes mid-session!
	for _, dark := range []bool{true, false, true, false} {
		tt.SetDark(dark)
		a.bump()
		frames(tt, a.o)
		assertCarouselInvariants(t, a, fmt.Sprintf("theme-dark-%v", dark))
	}
}
