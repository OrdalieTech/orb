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
		if w := el.Bounds().W; w < 67 || el.Shown().W < w-1 {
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
	if short := chip(0).Bounds().W; short >= dense || dense > 112 {
		t.Fatalf("short title took %v, long title took %v", short, dense)
	}

	tt.Resize(760, 820)
	frames(tt, o)
	if scroll.MaxX() <= 0 || scroll.X() <= 0 {
		t.Fatalf("expected scroll to last tab after resize, got %v of %v", scroll.X(), scroll.MaxX())
	}
	checkVisible(count - 1)
	a.reorderWorkspace(count-1, 0)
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
	if w := chip(0).Bounds().W; w >= group || w < 140 || scroll.MaxX() > 1 {
		t.Fatalf("split resized from %v to %v, overflow %v", group, w, scroll.MaxX())
	}
	if err := tt.Click("×"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if !a.workspaces[0].root.leaf() || len(a.workspaces) != count-2 {
		t.Fatal("close should remove only the focused pane from the split")
	}
}
