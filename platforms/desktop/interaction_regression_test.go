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
		Models:   models,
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
	r0, ok := tt.Find("Search models")
	if !ok {
		t.Fatalf("Search models input not found")
	}

	// 1. Bombard with 10 background Mitosis updates + mouse hovers across rows:
	// the popover MUST NOT jump by even 1px!
	for i := range 10 {
		o.rows[tab.ID] = append(o.rows[tab.ID], Row{Key: fmt.Sprintf("stream-%d", i), Kind: "md", Text: fmt.Sprintf("token %d", i)})
		a.bumpData()
		tt.Frame()
		_ = tt.Hover(fmt.Sprintf("claude-model-%02d", (i%4)+2))
		tt.Frame()
		rNow, ok := tt.Find("Search models")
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
	if rAfter, ok := tt.Find("Search models"); !ok || math.Abs(float64(rAfter.X-r0.X)) > 0.5 || math.Abs(float64(rAfter.Y-r0.Y)) > 0.5 {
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
	for i := range tabs {
		a.workspaces = append(a.workspaces, &workspace{id: fmt.Sprintf("w%d", i), root: &tile{tab: tabs[i].ID}})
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

	// 2. After a brief real pause (>160ms), a second flick advances strictly 1 -> 2.
	time.Sleep(170 * time.Millisecond)
	for _, dx := range []float32{18, 45, 30, 15, 6} {
		tt.Wheel(center, dx, 0, true, 0)
		tt.Frame()
	}
	tt.Advance(220 * time.Millisecond)
	if a.activeWS != 2 {
		t.Fatalf("second flick failed to advance cleanly 1->2: got activeWS=%d", a.activeWS)
	}

	// 3. Long slow held drag covering >2 card widths must STILL clamp strictly to +1 (2 -> 3, never 4!).
	time.Sleep(170 * time.Millisecond)
	for range 120 {
		tt.Wheel(center, 11, 0, true, 0)
		tt.Frame()
	}
	tt.Advance(250 * time.Millisecond)
	if a.activeWS != 3 {
		t.Fatalf("long horizontal drag skipped past +1 workspace: expected activeWS=3, got %d", a.activeWS)
	}
}
