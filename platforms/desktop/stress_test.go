package main

import (
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func buildStressFixture(t *testing.T, numWorkspaces, rowsPerChat int) *app {
	t.Helper()
	var tabs []Tab
	rows := map[string][]Row{}
	files := map[string]*filePaneState{}

	makeChat := func(id, title string, busy bool) {
		tabs = append(tabs, Tab{
			ID:     id,
			Title:  title,
			Peer:   self,
			Where:  "macbook",
			CWD:    "~/orb-main",
			Model:  "claude-opus-4-6",
			Busy:   busy,
			Loaded: true,
		})
		rr := make([]Row, 0, rowsPerChat)
		for i := 0; i < rowsPerChat; i++ {
			switch i % 3 {
			case 0:
				rr = append(rr, Row{
					Key:  fmt.Sprintf("%s-u-%d", id, i),
					Kind: "you",
					Text: fmt.Sprintf("Turn %d: inspect module %d and verify invariants", i/3, i),
				})
			case 1:
				rr = append(rr, Row{
					Key:  fmt.Sprintf("%s-r-%d", id, i),
					Kind: "run",
					What: fmt.Sprintf("read file_%d.go", i),
				})
			default:
				rr = append(rr, Row{
					Key:  fmt.Sprintf("%s-m-%d", id, i),
					Kind: "md",
					Block: &Block{
						Type: "p",
						Spans: []Span{
							{Text: fmt.Sprintf("Checked module %d: all assertions hold with zero regressions.", i)},
						},
					},
				})
			}
		}
		rows[id] = rr
	}

	makeFile := func(id, name string) {
		files[id] = &filePaneState{
			path:         "/tmp/" + name,
			name:         name,
			content:      fmt.Sprintf("package main\n\n// %s\nfunc main() {}\n", name),
			savedContent: fmt.Sprintf("package main\n\n// %s\nfunc main() {}\n", name),
		}
	}

	st := State{
		Self: self,
		Up:   true,
	}

	a := testApp(t, testOrb(st, Home{}, rows))
	a.files = files

	var wss []*workspace
	for i := 0; i < numWorkspaces; i++ {
		switch {
		case i < 18:
			// Single-pane chat
			id := fmt.Sprintf("ws-chat-%02d", i)
			makeChat(id, fmt.Sprintf("chat %02d", i), i%4 == 0)
			leaf := &tile{tab: id, tabs: []string{id}}
			wss = append(wss, a.newWorkspace(leaf))
		case i < 24:
			// 2-pane split: chat + file (even) or chat + chat (odd)
			id1 := fmt.Sprintf("ws-s2a-%02d", i)
			makeChat(id1, fmt.Sprintf("split2-a %02d", i), false)
			l1 := &tile{tab: id1, tabs: []string{id1}}
			var l2 *tile
			if i%2 == 0 {
				fid := fileTabID(self, fmt.Sprintf("/tmp/doc_%02d.go", i))
				makeFile(fid, fmt.Sprintf("doc_%02d.go", i))
				l2 = &tile{tab: fid, tabs: []string{fid}}
			} else {
				id2 := fmt.Sprintf("ws-s2b-%02d", i)
				makeChat(id2, fmt.Sprintf("split2-b %02d", i), false)
				l2 = &tile{tab: id2, tabs: []string{id2}}
			}
			root := &tile{share: 0.5, a: l1, b: l2}
			wss = append(wss, a.newWorkspace(root))
		case i < 27:
			// 3-pane split
			id1 := fmt.Sprintf("ws-s3a-%02d", i)
			id2 := fmt.Sprintf("ws-s3b-%02d", i)
			id3 := fmt.Sprintf("ws-s3c-%02d", i)
			makeChat(id1, fmt.Sprintf("split3-a %02d", i), false)
			makeChat(id2, fmt.Sprintf("split3-b %02d", i), false)
			makeChat(id3, fmt.Sprintf("split3-c %02d", i), false)
			l1 := &tile{tab: id1, tabs: []string{id1}}
			l2 := &tile{tab: id2, tabs: []string{id2}}
			l3 := &tile{tab: id3, tabs: []string{id3}}
			right := &tile{below: true, share: 0.5, a: l2, b: l3}
			root := &tile{share: 0.5, a: l1, b: right}
			wss = append(wss, a.newWorkspace(root))
		default:
			// Standalone file workspace
			fid := fileTabID(self, fmt.Sprintf("/tmp/standalone_%02d.md", i))
			makeFile(fid, fmt.Sprintf("standalone_%02d.md", i))
			leaf := &tile{tab: fid, tabs: []string{fid}}
			wss = append(wss, a.newWorkspace(leaf))
		}
	}

	a.o.state.Tabs = tabs
	a.o.rows = rows
	a.workspaces = wss
	a.home = false
	a.activeWS = 0
	a.root = wss[0].root
	a.active = wss[0].active
	a.tab = wss[0].active.tab
	return a
}

func TestDesktopStress_30Workspaces_200Updates(t *testing.T) {
	numWS := 30
	rowsPerChat := 306
	numUpdates := 200
	if testing.Short() {
		rowsPerChat = 120
		numUpdates = 40
	}

	a := buildStressFixture(t, numWS, rowsPerChat)
	h := ui.NewTester(a.view, 1440, 900)
	h.Frame()
	h.Frame()

	runtime.GC()
	var memBefore runtime.MemStats
	runtime.ReadMemStats(&memBefore)
	goroutinesBefore := runtime.NumGoroutine()

	// 1. Focus prompt on workspace 0, type mid-paragraph text, and place caret in the middle.
	if !a.promptEl.Valid() {
		t.Fatal("expected active promptEl to be valid on workspace 0")
	}
	a.promptEl.Focus(ui.FocusOptions{PreventScroll: true})
	h.Frame()

	for _, ch := range "hello world" {
		h.Type(string(ch))
	}
	h.Frame()
	// Move caret 6 chars left (between "hello" and " world").
	for i := 0; i < 6; i++ {
		h.KeyPress(0, ui.KeyLeft)
	}
	h.Frame()

	// 2. Scroll up on workspace 0's transcript so it is no longer at the bottom.
	scroll0 := a.chatScrollFor("ws-chat-00")
	if scroll0.MaxY() <= 40 {
		t.Fatalf("expected scrollable transcript on ws-chat-00, got MaxY=%.1f", scroll0.MaxY())
	}
	h.Scroll(ui.Point{X: 720, Y: 400}, 0, -2000)
	h.Frame()
	if scroll0.MaxY()-scroll0.Y() <= 40 {
		t.Fatalf("expected transcript to scroll up away from bottom, got Y=%.1f MaxY=%.1f", scroll0.Y(), scroll0.MaxY())
	}
	var savedScrollY float32

	frameDurations := make([]time.Duration, 0, numUpdates)

	// 3. Run 200 rapid Mitosis bumpData() updates + mid-paragraph typing + scroll persistence +
	//    workspace switches + overlay open/close.
	midInsert := "X"
	for i := 0; i < numUpdates; i++ {
		t0 := time.Now()

		// Stream a new row into ws-chat-00.
		a.o.rows["ws-chat-00"] = append(a.o.rows["ws-chat-00"], Row{
			Key:  fmt.Sprintf("stream-%d", i),
			Kind: "md",
			Block: &Block{
				Type:  "p",
				Spans: []Span{{Text: fmt.Sprintf("Live Mitosis update #%d", i)}},
			},
		})
		a.bumpData()
		h.Frame()

		// Phase A (first 50 updates): stay on ws-chat-00, verify zero focus loss, zero caret jump, zero scroll reset.
		if i < 50 {
			if !a.active.boxAt.FocusWithin() {
				t.Fatalf("iter %d: prompt lost focus during live bumpData()", i)
			}
			if scroll0.MaxY()-scroll0.Y() <= 500 {
				t.Fatalf("iter %d: transcript scroll snapped back to bottom! Y=%.1f MaxY=%.1f", i, scroll0.Y(), scroll0.MaxY())
			}
			if i == 0 {
				savedScrollY = scroll0.Y()
			} else if math.Abs(float64(scroll0.Y()-savedScrollY)) > 4 {
				t.Fatalf("iter %d: transcript scroll drifted from %.1f to %.1f during live bumpData()", i, savedScrollY, scroll0.Y())
			}
			if i%10 == 0 {
				h.Type(midInsert)
				h.Frame()
				got := a.drafts["ws-chat-00"]
				if !strings.HasSuffix(got, " world") {
					t.Fatalf("iter %d: caret jumped during mid-paragraph typing! draft=%q", i, got)
				}
			}
		} else if i < 150 {
			// Phase B: rapid workspace switches across single-pane, 2-pane, 3-pane, and file workspaces.
			wsIdx := (i * 7) % numWS
			a.selectWorkspace(wsIdx, false)
			a.bump()
			h.Frame()
		} else {
			// Phase C: open/close ⌘K palette, Model popover, and Settings.
			switch i % 6 {
			case 0:
				a.palette = true
				a.bump()
			case 1:
				a.palette = false
				a.bump()
			case 2:
				a.model = a.tab
				a.bump()
			case 3:
				a.model = ""
				a.bump()
			case 4:
				a.open("settings")
				a.bump()
			case 5:
				a.stack = nil
				a.bump()
			}
			h.Frame()
		}

		frameDurations = append(frameDurations, time.Since(t0))
	}

	// 4. Switch back to workspace 0 and verify exact transcript scroll position was preserved!
	a.selectWorkspace(0, false)
	a.bump()
	h.Frame()
	h.Frame()
	restoredY := a.chatScrollFor("ws-chat-00").Y()
	restoredMaxY := a.chatScrollFor("ws-chat-00").MaxY()
	if restoredMaxY-restoredY <= 1000 || math.Abs(float64(restoredY-savedScrollY)) > 150 {
		t.Fatalf("expected ws-chat-00 scroll to restore near %.1f (well above MaxY=%.1f) after switching away & back, got %.1f", savedScrollY, restoredMaxY, restoredY)
	}

	runtime.GC()
	var memAfter runtime.MemStats
	runtime.ReadMemStats(&memAfter)
	goroutinesAfter := runtime.NumGoroutine()

	sort.Slice(frameDurations, func(i, j int) bool { return frameDurations[i] < frameDurations[j] })
	var sum time.Duration
	for _, d := range frameDurations {
		sum += d
	}
	avgMs := float64(sum.Microseconds()) / float64(len(frameDurations)) / 1000.0
	p95Idx := int(float64(len(frameDurations)-1) * 0.95)
	p95Ms := float64(frameDurations[p95Idx].Microseconds()) / 1000.0
	heapMB := float64(memAfter.HeapAlloc) / (1024 * 1024)
	goroutineDelta := goroutinesAfter - goroutinesBefore

	t.Logf("STRESS METRICS (%d workspaces, %d rows/chat, %d updates): avg=%.2f ms/frame, p95=%.2f ms/frame, heap=%.2f MB, goroutine_delta=%d",
		numWS, rowsPerChat, numUpdates, avgMs, p95Ms, heapMB, goroutineDelta)

	if goroutineDelta > 16 {
		t.Fatalf("possible goroutine leak: delta=%d (before=%d, after=%d)", goroutineDelta, goroutinesBefore, goroutinesAfter)
	}
}

func TestChatTranscriptPressAndSplitFilePress(t *testing.T) {
	// 1. Verify press() inside chat transcript DynamicOn ("earlier messages") works.
	st := State{
		Self: self,
		Up:   true,
		Tabs: []Tab{
			{ID: "t-chat", Title: "chat", Peer: self, Where: "macbook", Loaded: true, Earlier: true},
			{ID: "t-other", Title: "other", Peer: self, Where: "macbook", Loaded: true},
		},
	}
	rows := map[string][]Row{
		"t-chat": {
			{Key: "r1", Kind: "you", Text: "hello"},
		},
		"t-other": {
			{Key: "r2", Kind: "you", Text: "world"},
		},
	}
	a := testApp(t, testOrb(st, Home{}, rows))
	fid := fileTabID(self, "/tmp/split_test.go")
	a.files = map[string]*filePaneState{
		fid: {
			path:         "/tmp/split_test.go",
			name:         "split_test.go",
			content:      "package main\n",
			savedContent: "package main\n",
			conflict:     true,
		},
	}
	lChat := &tile{tab: "t-chat", tabs: []string{"t-chat"}}
	lFile := &tile{tab: fid, tabs: []string{fid}}
	ws0 := a.newWorkspace(&tile{share: 0.5, a: lChat, b: lFile})
	ws1 := a.newWorkspace(&tile{tab: "t-other", tabs: []string{"t-other"}})
	a.workspaces = []*workspace{ws0, ws1}
	a.home = false
	a.activeWS = 0
	a.root = ws0.root
	a.active = lChat
	a.tab = "t-chat"

	h := ui.NewTester(a.view, 1440, 900)
	h.Frame()
	h.Frame()

	// Click "earlier messages" inside the chat transcript DynamicOn.
	beforeChatRev := a.chatClickRev["t-chat"]
	h.Click("earlier messages")
	h.Frame()
	h.Frame()
	if a.chatClickRev["t-chat"] <= beforeChatRev {
		t.Fatalf("expected clicking 'earlier messages' inside chat transcript to increment chatClickRev, got %d -> %d", beforeChatRev, a.chatClickRev["t-chat"])
	}

	// Click "Reload" in the right-hand file pane of the same carousel card (after chat restored click scope).
	if !h.HasText("Reload") {
		t.Fatalf("expected 'Reload' button to be rendered in split file pane")
	}
	beforeCardRev := a.cardClickRev[ws0.id]
	h.Click("Reload")
	h.Frame()
	h.Frame()
	t.Logf("after Reload click: cardClickRev=%v err=%q loading=%v", a.cardClickRev, a.files[fid].err, a.files[fid].loading)
	if a.cardClickRev[ws0.id] <= beforeCardRev {
		t.Fatalf("expected clicking Reload on split file pane to increment cardClickRev[%s], got %d -> %d", ws0.id, beforeCardRev, a.cardClickRev[ws0.id])
	}
}

func TestCarouselRapidMultiFlickAndThemeSwitch(t *testing.T) {
	a := buildStressFixture(t, 8, 20)
	h := ui.NewTester(a.view, 1440, 900)
	h.Frame()
	h.Frame()

	// 3+ consecutive rapid flicks right
	for i := 0; i < 4; i++ {
		a.selectWorkspace(a.activeWS+1, false)
		a.bump()
		h.Frame()
	}
	if a.activeWS != 4 {
		t.Fatalf("expected activeWS=4 after 4 right flicks, got %d", a.activeWS)
	}

	// 3+ consecutive rapid flicks left
	for i := 0; i < 4; i++ {
		a.selectWorkspace(a.activeWS-1, false)
		a.bump()
		h.Frame()
	}
	if a.activeWS != 0 {
		t.Fatalf("expected activeWS=0 after 4 left flicks, got %d", a.activeWS)
	}

	// Live light/dark theme switch
	h.SetDark(false)
	h.Frame()
	h.SetDark(true)
	h.Frame()
	if a.activeWS != 0 {
		t.Fatalf("expected activeWS=0 preserved across theme switch, got %d", a.activeWS)
	}

	// Narrow window fallback & restore
	h.Resize(700, 800)
	h.Frame()
	if a.carouselScroll != nil {
		t.Fatal("expected narrow window (<960px) to fall back out of carousel mode")
	}
	h.Resize(1440, 900)
	h.Frame()
	if a.carouselScroll == nil {
		t.Fatal("expected wide window (1440px) to restore carousel mode")
	}
}
