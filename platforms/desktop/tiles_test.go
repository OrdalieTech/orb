package main

import "testing"

func layoutOf(a *app) (tabs []string) {
	for _, t := range a.root.tiles(nil) {
		name := t.tab
		if t.shell {
			name += ">_"
		}
		tabs = append(tabs, name)
	}
	return tabs
}

func TestTiles(t *testing.T) {
	a := &app{root: &tile{tab: "a"}}
	a.active = a.root
	// Splitting right twice makes a line of three, shared evenly.
	a.split(a.active, "right", &tile{tab: "b"})
	a.split(a.active, "right", &tile{tab: "c"})
	if got := layoutOf(a); len(got) != 3 || got[0] != "a" || got[2] != "c" || a.tab != "c" {
		t.Fatalf("layout %v, active %q", got, a.tab)
	}
	if s := a.root.share; s < 33 || s > 34 {
		t.Fatalf("first column has %v%%, want a third", s)
	}
	// A terminal opens under its conversation and closes again.
	a.terminalOf("b")
	if got := layoutOf(a); len(got) != 4 || got[2] != "b>_" || a.active.tab != "b" || !a.active.shell {
		t.Fatalf("with b's terminal: %v", got)
	}
	a.terminalOf("b")
	if got := layoutOf(a); len(got) != 3 {
		t.Fatalf("terminal closed: %v", got)
	}
	// A conversation shows once: placing it again moves it.
	a.place(a.showing("a"), "bottom", "c", false)
	if got := layoutOf(a); len(got) != 3 || got[0] != "a" || got[1] != "c" || got[2] != "b" {
		t.Fatalf("c under a: %v", got)
	}
	// A terminal shown in its conversation's place moves as a terminal, its tile going.
	b := a.showing("b")
	b.shell = true
	a.dropped(a.showing("a"), "right", carried{tile: b})
	if got := layoutOf(a); len(got) != 3 || got[0] != "a" || got[1] != "b>_" || got[2] != "c" {
		t.Fatalf("b's terminal dragged right of a: %v", got)
	}
	a.terminalOf("b")
	// Closing tiles down to the last turns it Home.
	for !a.root.leaf() {
		a.unsplit(a.active)
	}
	a.unsplit(a.root)
	if a.root.tab != "" || a.active != a.root {
		t.Fatalf("last tile %q", a.root.tab)
	}
}

func TestTilesKeepTheirRoom(t *testing.T) {
	a := &app{root: &tile{tab: "a", width: 1000}}
	a.active = a.root
	a.split(a.active, "right", &tile{tab: "b"})
	a.root.room = 800
	// Three columns in 800 would be under 300 each: the third is refused.
	a.split(a.active, "right", &tile{tab: "c"})
	if got := layoutOf(a); len(got) != 2 {
		t.Fatalf("split past the room: %v", got)
	}
	// Closing a tile gives its room back to its whole line.
	a.root.room = 0
	a.split(a.active, "right", &tile{tab: "c"})
	a.unsplit(a.showing("a"))
	if s := a.root.share; s != 50 {
		t.Fatalf("after closing a, b has %v%%, want half", s)
	}
}

func TestArcWorkspaceSplitsAreIsolated(t *testing.T) {
	a := &app{root: &tile{}, home: true, activeWS: -1}
	a.active = a.root

	// Open two top-level workspace tabs: "t1" and "t2".
	a.show("t1")
	a.show("t2")
	if len(a.workspaces) != 2 || a.activeWS != 1 || a.tab != "t2" {
		t.Fatalf("expected 2 workspaces with activeWS=1 (t2), got len=%d activeWS=%d tab=%q", len(a.workspaces), a.activeWS, a.tab)
	}

	// Switch to workspace 0 (t1) and split it with a file tab.
	a.selectWorkspace(0, false)
	fID := fileTabID("mitosis", "notes/todo.md")
	a.place(a.active, "right", fID, false)
	if got := layoutOf(a); len(got) != 2 || got[0] != "t1" || got[1] != fID {
		t.Fatalf("workspace 0 after split = %v, want [t1 %s]", got, fID)
	}

	// Switching to workspace 1 (t2) shows ONLY t2 (unsplit!).
	a.selectWorkspace(1, false)
	if got := layoutOf(a); len(got) != 1 || got[0] != "t2" {
		t.Fatalf("workspace 1 should remain unsplit [t2], got %v", got)
	}

	// Switching back to workspace 0 restores its split intact!
	a.selectWorkspace(0, false)
	if got := layoutOf(a); len(got) != 2 || got[0] != "t1" || got[1] != fID {
		t.Fatalf("workspace 0 after switching back = %v, want [t1 %s]", got, fID)
	}

	// Cycling panes inside workspace 0 moves focus between t1 and fID.
	a.cycle(-1)
	if a.tab != "t1" {
		t.Fatalf("after cycle(-1) active tab = %q, want t1", a.tab)
	}

	// Closing the file sub-tab un-splits workspace 0 cleanly back to single-pane t1.
	a.closeWorkspacePane(0, a.showing(fID))
	if got := layoutOf(a); len(got) != 1 || got[0] != "t1" {
		t.Fatalf("workspace 0 after closing sub-tab = %v, want [t1]", got)
	}
	if len(a.workspaces) != 2 {
		t.Fatalf("expected 2 workspaces still open, got %d", len(a.workspaces))
	}

	// Closing the last pane of workspace 0 removes workspace 0 and switches to workspace 1 (t2).
	a.closeWorkspacePane(0, a.active)
	if len(a.workspaces) != 1 || a.tab != "t2" {
		t.Fatalf("after closing last pane of ws0: len=%d tab=%q, want 1 and t2", len(a.workspaces), a.tab)
	}
}
