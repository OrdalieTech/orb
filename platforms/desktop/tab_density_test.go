package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWorkspaceTabDensity(t *testing.T) {
	const count = 12
	tabs := make([]Tab, count)
	for i := range tabs {
		id := fmt.Sprintf("tab-%d", i)
		tabs[i] = Tab{ID: id, Peer: self, Loaded: true, Title: id + strings.Repeat("長い名前", 30)}
	}
	tabs[0].Title = "A"
	o := testOrb(State{Self: self, Up: true, Tabs: tabs}, Home{}, nil)
	a := testApp(t, o)
	a.syncTabs()
	a.selectWorkspace(count-1, false)
	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, o)
	scroll := a.scrollFor("ws-tabs")
	chip := func(i int) ui.Element { return a.wsTabEls[a.workspaces[i].id] }
	checkVisible := func(i int) {
		t.Helper()
		el := chip(i)
		if w := el.Bounds().W; w < 24 || el.Shown().W < w-1 {
			t.Fatalf("tab %d has bounds %+v, visible portion %+v", i, el.Bounds(), el.Shown())
		}
	}
	if scroll.MaxX() > 1 {
		t.Fatalf("twelve tabs should fit at 1280, overflow %v", scroll.MaxX())
	}
	for i := range count {
		checkVisible(i)
	}
	dense := chip(1).Bounds().W
	activeW := chip(count - 1).Bounds().W
	if short := chip(0).Bounds().W; short >= dense || activeW <= dense {
		t.Fatalf("short title took %v, inactive long took %v, active took %v", short, dense, activeW)
	}

	tt.Resize(760, 820)
	frames(tt, o)
	if scroll.MaxX() <= 0 || scroll.X() <= 0 {
		t.Fatalf("expected horizontal scroll with readable word floor at 760, got %v of %v", scroll.X(), scroll.MaxX())
	}
	checkVisible(count - 1)
	// Focusing a different tab expands the newly focused tab and shrinks the previously focused one.
	prevActiveW := chip(count - 1).Bounds().W
	a.selectWorkspace(2, false)
	a.bump()
	frames(tt, o)
	if chip(2).Bounds().W <= prevActiveW*0.7 || chip(count-1).Bounds().W >= prevActiveW {
		t.Fatalf("focus switch did not reallocate active hero width: old=%v->%v new=%v", prevActiveW, chip(count-1).Bounds().W, chip(2).Bounds().W)
	}
	a.reorderWorkspace(2, 0)
	a.bump()
	frames(tt, o)
	checkVisible(0)
	if err := tt.Click("×"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if len(a.workspaces) != count-1 {
		t.Fatalf("close in crowded strip left %d workspaces", len(a.workspaces))
	}

	tt.Resize(1760, 820)
	frames(tt, o)
	if wide := chip(2).Bounds().W; wide <= dense || wide > 248 || scroll.MaxX() > 1 {
		t.Fatalf("after widening, tab grew from %v to %v, overflow %v", dense, wide, scroll.MaxX())
	}
	a.selectWorkspace(0, false)
	a.place(a.active, "right", a.workspaces[1].root.tab, false)
	a.bump()
	frames(tt, o)
	group := chip(0).Bounds().W
	tt.Resize(1040, 820)
	frames(tt, o)
	if w := chip(0).Bounds().W; w >= group || w < 140 {
		t.Fatalf("split resized from %v to %v", group, w)
	}
	checkVisible(0)
	if err := tt.Click("×"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if !a.workspaces[0].root.leaf() || len(a.workspaces) != count-2 {
		t.Fatal("close should remove only the focused pane from the split")
	}
}

func TestRuleDTabLayoutMath(t *testing.T) {
	titles := []string{
		"Fix Mitosis sync reconnection backoff",
		"Fix Mitosis protocol compression",
		"Fix Mitosis peer catalog refresh",
		"CLI",
	}
	if got := smartTabLabel(titles[0], titles, true); got != "sync reconnection backoff" {
		t.Fatalf("smartTabLabel = %q", got)
	}
	if got := smartTabLabel("CLI", titles, true); got != "CLI" {
		t.Fatalf("short label trimmed = %q", got)
	}
	inputs := make([]tabLayoutInput, 24)
	for i := range inputs {
		title := fmt.Sprintf("Fix Mitosis task %d description", i)
		if i == 0 {
			title = "CLI"
		} else if i == 7 {
			title = "iOS"
		}
		inputs[i] = tabLayoutInput{title: title, active: i == 5, asking: i == 6, unread: map[bool]int{true: 2}[i == 3]}
	}
	res := computeTabLayout(inputs, 1100)
	if res.items[5].w < 156 || res.items[4].w < 90 || res.items[20].w < 70 || res.items[20].mode != "smart" {
		t.Fatalf("unexpected readable-floor layout: active=%+v near=%+v far=%+v", res.items[5], res.items[4], res.items[20])
	}
	if res.items[0].label != "CLI" || res.items[0].w >= res.items[20].w {
		t.Fatalf("short title should keep natural width: %+v vs %+v", res.items[0], res.items[20])
	}
	spacious := computeTabLayout(inputs[:4], 1100)
	if spacious.gap <= res.gap || spacious.items[0].padL <= res.items[0].padL {
		t.Fatalf("padding and gap should relax when spacious: spacious=(gap %v, pad %v) crowded=(gap %v, pad %v)",
			spacious.gap, spacious.items[0].padL, res.gap, res.items[0].padL)
	}
}
