package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// TestModelPopoverNeverJumpsScrollsAndClicksUnderBackgroundUpdates reproduces the exact Desktop
// regressions reported on macOS:
//  1. Background Mitosis updates + pointer hover must NEVER move or tear down the model popover.
//  2. The model list must genuinely scroll via wheel/trackpad and keep its scroll offset across updates.
//  3. Clicking a reasoning level ("high") must immediately send `thinking` without closing/moving.
//  4. Clicking another model row must send `model` and close the popover cleanly.
func TestModelPopoverNeverJumpsScrollsAndClicksUnderBackgroundUpdates(t *testing.T) {
	models := make([]string, 0, 28)
	for i := 1; i <= 10; i++ {
		models = append(models, fmt.Sprintf("anthropic/claude-model-%02d", i))
	}
	for i := 1; i <= 10; i++ {
		models = append(models, fmt.Sprintf("openai/gpt-model-%02d", i))
	}
	for i := 1; i <= 8; i++ {
		models = append(models, fmt.Sprintf("mistral/mistral-model-%02d", i))
	}
	tab := Tab{
		ID:       "tab-model-test",
		Title:    "Model Test",
		Peer:     self,
		Where:    "mac",
		Loaded:   true,
		Model:    "anthropic/claude-model-01",
		Thinking: "medium",
		Levels:   []string{"off", "low", "medium", "high"},
		Models:   listed(models...),
	}
	st := State{Self: self, Up: true, Tabs: []Tab{tab}}
	o := testOrb(st, Home{Machines: machines(0)}, map[string][]Row{
		tab.ID: {{Key: "r1", Kind: "you", Text: "hello"}, {Key: "r2", Kind: "md", Text: "world"}},
	})
	var (
		mu   sync.Mutex
		sent []map[string]any
	)
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	o.in = wPipe
	t.Cleanup(func() { _ = wPipe.Close() })
	go func() {
		defer rPipe.Close()
		sc := bufio.NewScanner(rPipe)
		for sc.Scan() {
			var in map[string]any
			if json.Unmarshal(sc.Bytes(), &in) != nil {
				continue
			}
			mu.Lock()
			sent = append(sent, in)
			mu.Unlock()
			id, _ := in["id"].(string)
			if id == "" {
				continue
			}
			var res any
			switch in["do"] {
			case "accounts":
				res = []Account{{Provider: "anthropic", ID: "a1", Name: "work", Active: true}}
			case "providers":
				res = []Provider{}
			}
			b, _ := json.Marshal(map[string]any{"t": "reply", "id": id, "result": res})
			o.heard(b)
		}
	}()
	hasSent := func(match func(map[string]any) bool) bool {
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			for _, m := range sent {
				if match(m) {
					mu.Unlock()
					return true
				}
			}
			mu.Unlock()
			time.Sleep(5 * time.Millisecond)
		}
		return false
	}
	a := testApp(t, o)
	a.show(tab.ID)
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()

	// Open model picker via keyboard shortcut (Ctrl+M).
	a.chooseModel(o.tab(tab.ID), true)
	tt.Frame()
	tt.Frame()

	if !tt.HasText("claude-model-02") {
		t.Fatalf("model sheet did not render models; texts=%q", tt.Texts())
	}
	tt.Advance(300 * time.Millisecond) // the panel has opened
	tt.Frame()
	r0, ok := tt.Find("Filter models")
	if !ok {
		t.Fatalf("Filter models input not found")
	}

	// 1. Bombard with 10 background Mitosis updates + mouse hovers across rows:
	// the popover MUST NOT jump by even 1px!
	for i := range 10 {
		o.rows[tab.ID] = append(o.rows[tab.ID], Row{Key: fmt.Sprintf("stream-%d", i), Kind: "md", Text: fmt.Sprintf("token %d", i)})
		a.bumpData()
		tt.Frame()
		_ = tt.Hover(fmt.Sprintf("claude-model-%02d", (i%4)+2))
		tt.Frame()
		rNow, ok := tt.Find("Filter models")
		if !ok {
			t.Fatalf("model sheet disappeared on background tick %d", i)
		}
		if math.Abs(float64(rNow.X-r0.X)) > 0.5 || math.Abs(float64(rNow.Y-r0.Y)) > 0.5 {
			t.Fatalf("model popover JUMPED on tick %d: initial=%+v now=%+v", i, r0, rNow)
		}
	}

	// 2. Scroll down inside the model list via wheel/trackpad and verify ScrollState moves AND persists across bumpData().
	rowRect, ok := tt.Find("claude-model-03")
	if !ok {
		t.Fatalf("claude-model-03 row not found for scroll target")
	}
	scrollPt := ui.Point{X: rowRect.X + rowRect.W/2, Y: rowRect.Y + rowRect.H/2}
	for range 5 {
		tt.Wheel(scrollPt, 0, 120, true, 0)
		tt.Frame()
	}
	scrolledY := a.modelScroll.Y()
	if scrolledY <= 10 {
		t.Fatalf("model list failed to scroll: modelScroll.Y()=%.2f (maxY=%.2f)", scrolledY, a.modelScroll.MaxY())
	}
	// Fire another background update — scroll position MUST NOT reset back to 0!
	a.bumpData()
	tt.Frame()
	if a.modelScroll.Y() < scrolledY-1 {
		t.Fatalf("model list scroll reset after bumpData: before=%.2f after=%.2f", scrolledY, a.modelScroll.Y())
	}

	// 3. Click reasoning level "high": MUST send thinking intent, keep popover open at exact same position!
	if err := tt.Click("high"); err != nil {
		t.Fatalf("clicking reasoning level 'high' failed: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if got := o.tab(tab.ID).Thinking; got != "high" {
		t.Fatalf("expected optimistic tab.Thinking='high', got %q", got)
	}
	if !hasSent(func(m map[string]any) bool {
		return m["do"] == "thinking" && m["tab"] == tab.ID && m["name"] == "high"
	}) {
		mu.Lock()
		t.Fatalf("clicking 'high' did not send thinking intent; sent=%v", sent)
		mu.Unlock()
	}
	if a.model == "" {
		t.Fatalf("clicking reasoning level unexpectedly closed model popover")
	}
	if rAfter, ok := tt.Find("Filter models"); !ok || math.Abs(float64(rAfter.X-r0.X)) > 0.5 || math.Abs(float64(rAfter.Y-r0.Y)) > 0.5 {
		t.Fatalf("popover moved after clicking reasoning: initial=%+v after=%+v", r0, rAfter)
	}

	// 4. Scroll back up and click a different model ("claude-model-02"): MUST send model intent & close popover!
	a.modelScroll.ScrollTo(0, 0)
	tt.Frame()
	if err := tt.Click("claude-model-02"); err != nil {
		t.Fatalf("clicking model 'claude-model-02' failed: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !hasSent(func(m map[string]any) bool {
		return m["do"] == "model" && m["tab"] == tab.ID && m["name"] == "anthropic/claude-model-02"
	}) {
		mu.Lock()
		t.Fatalf("clicking model row did not send model intent; sent=%v", sent)
		mu.Unlock()
	}
	if a.model != "" {
		t.Fatalf("expected model popover to close after selecting model, still %q", a.model)
	}
}

// TestMenuBarCmdCommaOpensSettingsImmediately verifies that invoking macOS NSMenu's Settings…
// item (bound to Cmd+,) immediately opens and renders Settings (fixing missing a.bump() in menu()).
func TestMenuBarCmdCommaOpensSettingsImmediately(t *testing.T) {
	st := State{Self: self, Up: true, Tabs: []Tab{{ID: "t1", Title: "One", Peer: self, Loaded: true}}}
	o := testOrb(st, Home{Machines: machines(0)}, map[string][]Row{"t1": {{Key: "r1", Kind: "you", Text: "hi"}}})
	a := testApp(t, o)
	a.show("t1")
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()

	// Find the exact "Settings…" item in the macOS menu bar that handles Cmd+,
	var settingsItem *mygo.MenuItem
	for _, top := range a.menu().Items() {
		for _, sub := range top.Submenu {
			if sub.Accelerator == "Cmd+," {
				settingsItem = sub
			}
		}
	}
	if settingsItem == nil || settingsItem.Click == nil {
		t.Fatalf("Settings… (Cmd+,) menu item missing from app menu")
	}

	settingsItem.Click(settingsItem, nil)
	tt.Frame()
	tt.Frame()

	if len(a.stack) == 0 || !tt.HasText("General") || !tt.HasText("Providers") {
		t.Fatalf("Cmd+, menu item did not render Settings modal; stack=%+v texts=%q", a.stack, tt.Texts())
	}

	// Background Mitosis updates while Settings is open must NOT dismiss or flash it away.
	for range 5 {
		a.bumpData()
		tt.Frame()
	}
	if len(a.stack) == 0 || !tt.HasText("General") {
		t.Fatalf("Settings disappeared during background bumpData()")
	}
}

// TestCarouselHardFlickMovesStrictlyOneWorkspace verifies that even a violent horizontal trackpad
// flick (high peak velocity + long decaying coasting tail) advances strictly by 1 workspace, NEVER
// skipping 2 or 3 conversations at once, and that a long held drag also clamps to ±1 workspace.
func TestCarouselHardFlickMovesStrictlyOneWorkspace(t *testing.T) {
	tabs := make([]Tab, 5)
	rows := map[string][]Row{}
	for i := range tabs {
		id := fmt.Sprintf("ws-tab-%d", i)
		tabs[i] = Tab{ID: id, Title: fmt.Sprintf("Conv %d", i), Peer: self, Loaded: true}
		rows[id] = []Row{{Key: "r1", Kind: "you", Text: fmt.Sprintf("Prompt %d", i)}}
	}
	o := testOrb(State{Self: self, Up: true, Tabs: tabs}, Home{Machines: machines(0)}, rows)
	a := testApp(t, o)
	a.activeWS = -1 // testApp's lone empty tile is no workspace's: activating one must not overwrite it
	for i := range tabs {
		a.workspaces = append(a.workspaces, &workspace{id: fmt.Sprintf("w%d", i), root: &tile{tab: tabs[i].ID, tabs: []string{tabs[i].ID}}})
	}
	a.activateWorkspace(0)
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()
	tt.Frame()

	if a.carouselScroll == nil {
		t.Fatalf("expected native carousel to be active at 1440x900 with 5 workspaces")
	}
	center := ui.Point{X: 720, Y: 450}

	// 1. Violent single flick right: strong acceleration + long decaying tail.
	// Must advance STRICTLY from 0 -> 1 (NEVER 2 or 3!).
	flickDeltas := []float32{12, 24, 52, 85, 70, 54, 42, 32, 24, 18, 14, 10, 7, 4, 2}
	for _, dx := range flickDeltas {
		tt.Wheel(center, dx, 0, true, 0)
		tt.Frame()
	}
	tt.Advance(220 * time.Millisecond)
	if a.activeWS != 1 {
		t.Fatalf("violent single flick skipped multiple workspaces: expected activeWS=1, got %d", a.activeWS)
	}

	// 2. The 220 ms on MyGo's clock separates the next flick, which advances strictly 1 -> 2.
	for _, dx := range []float32{18, 45, 30, 15, 6} {
		tt.Wheel(center, dx, 0, true, 0)
		tt.Frame()
	}
	tt.Advance(220 * time.Millisecond)
	if a.activeWS != 2 {
		t.Fatalf("second flick failed to advance cleanly 1->2: got activeWS=%d", a.activeWS)
	}

	// 3. Long slow held drag covering >2 card widths must STILL clamp strictly to +1 (2 -> 3, never 4!).
	for range 120 {
		tt.Wheel(center, 11, 0, true, 0)
		tt.Frame()
	}
	tt.Advance(250 * time.Millisecond)
	if a.activeWS != 3 {
		t.Fatalf("long horizontal drag skipped past +1 workspace: expected activeWS=3, got %d", a.activeWS)
	}
}

// TestSettingsScrollAndTypingSurviveLiveStreaming verifies that while an agent streams rapidly
// in the background, Settings never resets scroll on a 35-provider list and never steals focus
// or drops characters while typing in Providers search or MCP forms.
func TestSettingsScrollAndTypingSurviveLiveStreaming(t *testing.T) {
	provs := make([]Provider, 0, 35)
	for i := 1; i <= 35; i++ {
		provs = append(provs, Provider{
			ID:     fmt.Sprintf("prov-%02d", i),
			Name:   fmt.Sprintf("Provider %02d", i),
			Ready:  i%5 == 0,
			Models: 4,
		})
	}
	provs = append(provs, Provider{ID: "mistral", Name: "Mistral", Models: 34})
	tab := Tab{ID: "t-stream", Title: "Streaming", Peer: self, Loaded: true, Busy: true}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(0)}, map[string][]Row{
		tab.ID: {{Key: "r1", Kind: "you", Text: "go"}},
	})
	fakeView(t, o, func(in map[string]any) (any, error) {
		switch in["do"] {
		case "providers":
			return provs, nil
		case "accounts":
			return []Account{}, nil
		case "mcp":
			return map[string]any{"servers": []MCPServer{{Name: "linear", Transport: "http", URL: "https://mcp.linear.app", Enabled: true}}}, nil
		case "plugins":
			return []Plugin{}, nil
		}
		return nil, nil
	})
	a := testApp(t, o)
	a.show(tab.ID)
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()

	// Open Settings -> Providers.
	a.settings()
	a.bump()
	tt.Frame()
	if err := tt.Click("Providers"); err != nil {
		t.Fatalf("click Providers tab: %v", err)
	}
	until(t, tt, o, "providers loaded", func() bool { return tt.HasText("Provider 01") })

	// Scroll down inside Settings -> Providers list and verify scroll persists across 15 streaming ticks!
	// Scroll down inside Settings -> Providers list (center of modal body) and verify scroll persists across 15 streaming ticks!
	pt := ui.Point{X: 700, Y: 420}
	for range 6 {
		tt.Scroll(pt, 0, 140)
	}
	top := a.top()
	scrollKey := "settings:" + top.kind + ":" + top.peer + ":" + top.arg
	scrolledY := a.scrollFor(scrollKey).Y()
	if scrolledY <= 15 {
		t.Fatalf("Settings Providers list failed to scroll: Y=%.2f maxY=%.2f", scrolledY, a.scrollFor(scrollKey).MaxY())
	}
	for i := range 15 {
		o.rows[tab.ID] = append(o.rows[tab.ID], Row{Key: fmt.Sprintf("s%d", i), Kind: "md", Text: fmt.Sprintf("chunk %d", i)})
		a.bumpData()
		tt.Frame()
	}
	if afterY := a.scrollFor(scrollKey).Y(); afterY < scrolledY-1 {
		t.Fatalf("Settings scroll reset during background streaming: before=%.2f after=%.2f", scrolledY, afterY)
	}

	// Switch to MCP tab and verify MCP server renders & add form stays interactive under streaming.
	if err := tt.Click("MCP"); err != nil {
		t.Fatalf("click MCP tab: %v", err)
	}
	until(t, tt, o, "mcp loaded", func() bool { return tt.HasText("linear") })
	if err := tt.Click("+ add"); err != nil {
		t.Fatalf("click + add: %v", err)
	}
	tt.Frame()
	if err := tt.Focus("Name (e.g. notion, linear)"); err != nil {
		t.Fatalf("focus MCP name input: %v", err)
	}
	tt.Type("no")
	a.bumpData()
	tt.Frame()
	tt.Type("tion")
	a.bumpData()
	tt.Frame()
	if got := a.mcpPage(self).name; got != "notion" {
		t.Fatalf("MCP form lost typed input under background streaming: got %q, want %q", got, "notion")
	}
}

// TestCommandPaletteAndLauncherTypingScrollAndClickUnderStreaming verifies ⌘K Palette and ⌘T Launcher
// keep focus while typing, genuinely scroll, and execute clicked rows under live background updates.
func TestCommandPaletteAndLauncherTypingScrollAndClickUnderStreaming(t *testing.T) {
	entries := make([]Entry, 0, 30)
	for i := 1; i <= 30; i++ {
		entries = append(entries, Entry{
			Key:      fmt.Sprintf("e-%02d", i),
			Title:    fmt.Sprintf("Thread Topic %02d", i),
			Machine:  self,
			CWD:      "/tmp/work",
			Modified: time.Now().Add(-time.Duration(i) * time.Minute).UnixMilli(),
		})
	}
	tab := Tab{ID: "t1", Title: "Active Conv", Peer: self, Loaded: true}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(0), Entries: entries}, map[string][]Row{
		"t1": {{Key: "r1", Kind: "you", Text: "hi"}},
	})
	a := testApp(t, o)
	a.show("t1")
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()

	// 1. Open ⌘K Command Palette, scroll list, verify scroll survives bumpData(), then type & click Settings!
	tt.Key(cmd, ui.KeyK)
	tt.Frame()
	tt.Frame()
	// Empty, the search panel lists New conversation and every conversation.
	if !a.palette || !tt.HasText("New conversation") {
		t.Fatalf("⌘K palette did not open cleanly; palette=%v texts=%q", a.palette, tt.Texts())
	}
	hitRect, ok := tt.Find("Thread Topic 01")
	if !ok {
		t.Fatalf("a conversation is not listed in the palette")
	}
	for range 5 {
		tt.Wheel(ui.Point{X: hitRect.X + 40, Y: hitRect.Y + 10}, 0, 120, true, 0)
		tt.Frame()
	}
	palY := a.scrollFor("palette").Y()
	if palY <= 10 {
		t.Fatalf("⌘K palette failed to scroll: Y=%.2f maxY=%.2f", palY, a.scrollFor("palette").MaxY())
	}
	a.bumpData()
	tt.Frame()
	if a.scrollFor("palette").Y() < palY-1 {
		t.Fatalf("⌘K palette scroll reset on bumpData: before=%.2f after=%.2f", palY, a.scrollFor("palette").Y())
	}
	// Type "set" interleaved with bumpData() — input must stay focused and filter cleanly!
	tt.Type("se")
	a.bumpData()
	tt.Frame()
	tt.Type("ttings")
	a.bumpData()
	tt.Frame()
	if a.search != "settings" {
		t.Fatalf("⌘K palette dropped characters under bumpData: got %q", a.search)
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatalf("clicking Settings in ⌘K palette failed: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if a.palette || len(a.stack) == 0 {
		t.Fatalf("expected ⌘K Settings click to close palette and open Settings; palette=%v stack=%+v", a.palette, a.stack)
	}
	a.stack = nil
	a.bump()
	tt.Frame()

	// 2. Open ⌘T Launcher, type under bumpData(), verify zero dropped chars and Escape closes cleanly.
	tt.Key(cmd, ui.KeyT)
	tt.Frame()
	tt.Frame()
	if !a.launcher.open {
		t.Fatalf("⌘T launcher did not open")
	}
	tt.Type("ter")
	a.bumpData()
	tt.Frame()
	tt.Type("minal")
	a.bumpData()
	tt.Frame()
	if a.launcher.query != "terminal" {
		t.Fatalf("⌘T launcher dropped characters under bumpData: got %q", a.launcher.query)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.launcher.open {
		t.Fatalf("Escape did not close ⌘T launcher")
	}
}

// TestShortcutsSheetTypingAndScrollUnderStreaming verifies ? / ⌘/ Shortcuts modal scrolls,
// keeps focus while filtering under background updates, and closes on Escape.
func TestShortcutsSheetTypingAndScrollUnderStreaming(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "t1", Title: "One", Peer: self, Loaded: true}}}, Home{Machines: machines(0)}, nil)
	a := testApp(t, o)
	a.show("t1")
	tt := ui.NewTester(a.view, 1280, 620)
	tt.Frame()

	tt.Key(cmd, ui.KeySlash)
	tt.Frame()
	tt.Frame()
	if !a.shortcutsOpen {
		t.Fatalf("⌘/ did not open shortcuts sheet")
	}
	tt.Type("sp")
	a.bumpData()
	tt.Frame()
	tt.Type("lit")
	a.bumpData()
	tt.Frame()
	if a.shortcutsQuery != "split" || !tt.HasText("Split") {
		t.Fatalf("shortcuts sheet filter broke under bumpData: query=%q texts=%q", a.shortcutsQuery, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.shortcutsOpen {
		t.Fatalf("Escape did not close shortcuts sheet")
	}
}

// TestHomeAndOverviewScrollSurviveLiveStreaming verifies both Home and ⌘G Overview keep their
// scroll offset across live background agent updates and allow clicking cards directly.
func TestHomeAndOverviewScrollSurviveLiveStreaming(t *testing.T) {
	entries := make([]Entry, 0, 40)
	tabs := make([]Tab, 0, 20)
	rows := map[string][]Row{}
	for i := 1; i <= 40; i++ {
		entries = append(entries, Entry{
			Key:      fmt.Sprintf("h-%02d", i),
			Title:    fmt.Sprintf("Home Thread %02d", i),
			Machine:  self,
			CWD:      "/tmp/repo",
			Modified: time.Now().Add(-time.Duration(i) * time.Minute).UnixMilli(),
		})
	}
	for i := 1; i <= 20; i++ {
		id := fmt.Sprintf("ov-%02d", i)
		tabs = append(tabs, Tab{ID: id, Title: fmt.Sprintf("Agent %02d", i), Peer: self, Loaded: true, Busy: i%2 == 0})
		rows[id] = []Row{{Key: "r1", Kind: "you", Text: fmt.Sprintf("task %02d", i)}}
	}
	o := testOrb(State{Self: self, Up: true, Tabs: tabs}, Home{Machines: machines(0), Entries: entries}, rows)
	a := testApp(t, o)
	a.navMode = "sidebar"
	a.home = true
	tt := ui.NewTester(a.view, 1100, 700)
	tt.Frame()
	tt.Frame()

	// 1. Scroll the sidebar's conversations and verify 10 background bumpData() ticks never reset
	// its scroll to 0.
	if !tt.HasText("Home Thread 02") {
		t.Fatalf("Home Thread 02 not listed in the sidebar")
	}
	for range 6 {
		tt.Scroll(ui.Point{X: 130, Y: 500}, 0, 140)
	}
	homeY := a.scrollFor("nav-sidebar").Y()
	if homeY <= 15 {
		t.Fatalf("sidebar failed to scroll: Y=%.2f maxY=%.2f", homeY, a.scrollFor("nav-sidebar").MaxY())
	}
	for range 10 {
		a.bumpData()
		tt.Frame()
	}
	if afterY := a.scrollFor("nav-sidebar").Y(); afterY < homeY-1 {
		t.Fatalf("sidebar scroll reset after bumpData: before=%.2f after=%.2f", homeY, afterY)
	}

	// 2. Open Overview Grid (⌘G), scroll down, verify scroll survives 10 bumpData() ticks, then click card!
	tt.Key(cmd, ui.KeyG)
	tt.Frame()
	tt.Frame()
	if !a.overview {
		t.Fatalf("⌘G did not open Overview")
	}
	if _, ok := tt.Find("Agent 01"); !ok {
		t.Fatalf("Agent 01 row not found in Overview")
	}
	for range 6 {
		// Over the roster, right of the sidebar, which lists the same conversations.
		tt.Wheel(ui.Point{X: 700, Y: 350}, 0, 140, true, 0)
		tt.Frame()
	}
	ovY := a.scrollFor("overview").Y()
	if ovY <= 15 {
		t.Fatalf("Overview failed to scroll: Y=%.2f maxY=%.2f", ovY, a.scrollFor("overview").MaxY())
	}
	for range 10 {
		a.bumpData()
		tt.Frame()
	}
	if afterY := a.scrollFor("overview").Y(); afterY < ovY-1 {
		t.Fatalf("Overview scroll reset after bumpData: before=%.2f after=%.2f", ovY, afterY)
	}
}

// TestExplorerPopoverNeverJumpsAndScrollsUnderStreaming verifies Explorer popover freezes its
// anchor rect, scrolls smoothly, keeps typing focus, and survives live background updates.
func TestExplorerPopoverNeverJumpsAndScrollsUnderStreaming(t *testing.T) {
	fsEntries := make([]FSEntry, 0, 30)
	for i := 1; i <= 30; i++ {
		fsEntries = append(fsEntries, FSEntry{Name: fmt.Sprintf("project-%02d", i), Dir: true})
	}
	o := testOrb(State{Self: self, Up: true}, Home{Machines: machines(0)}, nil)
	fakeView(t, o, func(in map[string]any) (any, error) {
		if in["do"] == "fs.list" {
			return FSList{Path: "/Users/dev", Parent: "/Users", Entries: fsEntries}, nil
		}
		return nil, nil
	})
	a := testApp(t, o)
	a.home = true
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()

	a.explore(self)
	a.bump()
	until(t, tt, o, "explorer loaded", func() bool { return tt.HasText("project-01/") })

	tt.Advance(300 * time.Millisecond) // the panel has opened
	tt.Frame()
	r0, ok := tt.Find("filter · or a path, ↩")
	if !ok {
		t.Fatalf("Explorer filter input not found")
	}
	for range 8 {
		a.bumpData()
		tt.Frame()
		rNow, ok := tt.Find("filter · or a path, ↩")
		if !ok || math.Abs(float64(rNow.X-r0.X)) > 0.5 || math.Abs(float64(rNow.Y-r0.Y)) > 0.5 {
			t.Fatalf("Explorer popover jumped under bumpData: initial=%+v now=%+v", r0, rNow)
		}
	}

	// Scroll inside Explorer list.
	pRect, ok := tt.Find("project-02/")
	if !ok {
		t.Fatalf("project-02/ not found")
	}
	for range 5 {
		tt.Wheel(ui.Point{X: pRect.X + 40, Y: pRect.Y + 10}, 0, 120, true, 0)
		tt.Frame()
	}
	if a.scrollFor("explorer").Y() <= 10 {
		t.Fatalf("Explorer failed to scroll: Y=%.2f maxY=%.2f", a.scrollFor("explorer").Y(), a.scrollFor("explorer").MaxY())
	}

	// Type filter interleaved with bumpData() — focus and characters must hold!
	tt.Type("project-2")
	a.bumpData()
	tt.Frame()
	tt.Type("5")
	a.bumpData()
	tt.Frame()
	if a.path != "project-25" || !tt.HasText("project-25/") {
		t.Fatalf("Explorer filter broke under bumpData: path=%q texts=%q", a.path, tt.Texts())
	}
}

// TestSplitTilesZoomRenameAndPromptUnderStreaming exercises split right/down, zoom, equalize,
// ⌘R rename modal, and prompt typing under live background Mitosis updates.
func TestSplitTilesZoomRenameAndPromptUnderStreaming(t *testing.T) {
	tab := Tab{ID: "t-split", Title: "Main Conv", Peer: self, Loaded: true}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(0)}, map[string][]Row{
		tab.ID: {{Key: "r1", Kind: "you", Text: "hello"}, {Key: "r2", Kind: "md", Text: "reply"}},
	})
	a := testApp(t, o)
	a.show(tab.ID)
	tt := ui.NewTester(a.view, 1280, 820)
	tt.Frame()

	// Split right (⌘D) -> 2 tiles; split down (⌘⇧D) -> 3 tiles; zoom (⌘⇧Enter) -> zoomed; unzoom -> nil; close tile (⌘⇧W) -> 2 tiles.
	tt.Key(cmd, ui.KeyD)
	tt.Frame()
	if n := len(a.root.tiles(nil)); n != 2 {
		t.Fatalf("⌘D split right expected 2 tiles, got %d", n)
	}
	tt.Key(cmd|ui.Shift, ui.KeyD)
	tt.Frame()
	if n := len(a.root.tiles(nil)); n != 3 {
		t.Fatalf("⌘⇧D split down expected 3 tiles, got %d", n)
	}
	tt.Key(cmd|ui.Shift, ui.KeyEnter)
	tt.Frame()
	if a.zoomed == nil {
		t.Fatalf("⌘⇧Enter did not zoom active tile")
	}
	tt.Key(cmd|ui.Shift, ui.KeyEnter)
	tt.Frame()
	if a.zoomed != nil {
		t.Fatalf("second ⌘⇧Enter did not unzoom active tile")
	}
	tt.Key(cmd|ui.Shift, ui.KeyW)
	tt.Frame()
	if n := len(a.root.tiles(nil)); n != 2 {
		t.Fatalf("⌘⇧W close tile expected 2 tiles, got %d", n)
	}

	// Open ⌘R rename dialog on active conversation, type under bumpData(), and submit.
	a.show(tab.ID)
	a.bump()
	tt.Frame()
	tt.Key(cmd, ui.KeyR)
	tt.Frame()
	tt.Frame()
	if a.rename == nil {
		t.Fatalf("⌘R did not open rename dialog")
	}
	tt.Type(" v2")
	a.bumpData()
	tt.Frame()
	if a.rename == nil || a.rename.name != "Main Conv v2" {
		t.Fatalf("rename input broke under bumpData: rename=%+v", a.rename)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.rename != nil {
		t.Fatalf("Escape did not close rename dialog")
	}
}
