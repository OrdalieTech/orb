package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSidebarToggleNavigationAndConfig(t *testing.T) {
	now := time.Now().UnixMilli()
	tabs := []Tab{
		{ID: "t1", Peer: self, Title: "Mitosis sync backoff", Loaded: true, Busy: true, Model: "anthropic/claude-opus-4-6"},
		{ID: "t2", Peer: self, Title: "OAuth PKCE rotation", Loaded: true, Unread: 2, Model: "openai/gpt-5.4"},
		{ID: "t3", Peer: self, Title: "Billing index tuning", Loaded: true, Model: "google/gemini-2.5-pro"},
		{ID: "t4", Peer: self, Title: "Postgres migration", Loaded: true, Ask: &Ask{ID: "a1", Title: "Approve migration?"}},
	}
	entries := []Entry{
		{Key: "t:recent-1", Title: "Archived audit notes", Machine: self, Modified: now - 3600_000},
	}
	o := testOrb(State{Self: self, Up: true, Tabs: tabs}, Home{Machines: machines(1), Entries: entries}, nil)
	read := captureOrbMessages(t, o)
	a := testApp(t, o)
	a.onboardDismissed = true
	a.syncTabs()
	a.selectWorkspace(0, false)
	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, o)

	// Cmd+B switches from Top bar into Sidebar view.
	tt.Key(cmd, ui.KeyB)
	frames(tt, o)
	if !a.isSidebar() || a.sidebarCollapsed {
		t.Fatalf("expected expanded sidebar after Cmd+B, got mode=%q collapsed=%v", a.navMode, a.sidebarCollapsed)
	}
	if !tt.HasText("Mitosis sync backoff") || !tt.HasText("Postgres migration") || !tt.HasText("Archived audit notes") {
		t.Fatalf("sidebar missing expected rows: %q", tt.Texts())
	}

	// Shift+Down and Shift+Up step through workspaces vertically in sidebar order.
	tt.Key(ui.Shift, ui.KeyDown)
	frames(tt, o)
	if a.tab != "t2" {
		t.Fatalf("Shift+Down moved to %q, want t2", a.tab)
	}
	tt.Key(ui.Shift, ui.KeyDown)
	frames(tt, o)
	if a.tab != "t3" {
		t.Fatalf("second Shift+Down moved to %q, want t3", a.tab)
	}
	tt.Key(ui.Shift, ui.KeyUp)
	frames(tt, o)
	if a.tab != "t2" {
		t.Fatalf("Shift+Up moved to %q, want t2", a.tab)
	}

	// Cmd+B again collapses to the 42px channel rail, and once more expands back.
	tt.Key(cmd, ui.KeyB)
	frames(tt, o)
	if !a.sidebarCollapsed || a.sidebarRenderedWidth() != collapsedSidebarWidth {
		t.Fatalf("expected collapsed rail, got collapsed=%v w=%v", a.sidebarCollapsed, a.sidebarRenderedWidth())
	}
	tt.Key(cmd, ui.KeyB)
	frames(tt, o)
	if a.sidebarCollapsed || a.sidebarRenderedWidth() != defaultSidebarWidth {
		t.Fatalf("expected expanded sidebar back, got collapsed=%v w=%v", a.sidebarCollapsed, a.sidebarRenderedWidth())
	}

	// Sidebar configuration persists cleanly via prefs.set.
	a.setSidebarSide("right")
	a.setSidebarWidth(310)
	a.setSidebarRecent(false)
	frames(tt, o)
	if tt.HasText("Archived audit notes") {
		t.Fatal("hiding recent threads did not remove them from sidebar")
	}
	var gotNav, gotSide, gotWidth, gotRecent bool
	for _, m := range read() {
		if m["do"] != "prefs.set" {
			continue
		}
		p, _ := m["prefs"].(map[string]any)
		if p["nav_mode"] == "sidebar" {
			gotNav = true
		}
		if p["sidebar_side"] == "right" {
			gotSide = true
		}
		if p["sidebar_width"] == float64(310) {
			gotWidth = true
		}
		if v, ok := p["sidebar_recent"].(bool); ok && !v {
			gotRecent = true
		}
	}
	if !gotNav || !gotSide || !gotWidth || !gotRecent {
		t.Fatalf("missing prefs.set patches: nav=%v side=%v width=%v recent=%v", gotNav, gotSide, gotWidth, gotRecent)
	}
}

func TestSidebarRestoresFromPrefs(t *testing.T) {
	hide := false
	o := testOrb(State{
		Self: self, Up: true,
		Prefs: ClientPrefs{NavMode: "sidebar", SidebarSide: "right", SidebarWidth: 210, SidebarRecent: &hide},
	}, Home{}, nil)
	a := testApp(t, o)
	tt := ui.NewTester(a.view, 1080, 760)
	frames(tt, o)
	if !a.isSidebar() || a.sidebarSide != "right" || a.sidebarWidth != 210 || a.showSidebarRecent() {
		t.Fatalf("failed to restore sidebar prefs: mode=%q side=%q w=%d recent=%v", a.navMode, a.sidebarSide, a.sidebarWidth, a.showSidebarRecent())
	}
}
