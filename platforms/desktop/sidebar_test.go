package main

import (
	"encoding/json"
	"fmt"
	"slices"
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
	a.navMode = "" // as main makes it: the prefs say what it is
	tt := ui.NewTester(a.view, 1080, 760)
	frames(tt, o)
	if !a.isSidebar() || a.sidebarSide != "right" || a.sidebarWidth != 210 || a.showSidebarRecent() {
		t.Fatalf("failed to restore sidebar prefs: mode=%q side=%q w=%d recent=%v", a.navMode, a.sidebarSide, a.sidebarWidth, a.showSidebarRecent())
	}
}

// The sidebar has no nav: search and new conversation sit beside the wordmark, and the grid
// button at its foot opens Overview, Usage and Settings.
func TestSidebarSquaresAndGridMenu(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "t1", Peer: self, Title: "Billing index tuning", Loaded: true}}}, Home{Machines: machines(1)}, nil)
	a := testApp(t, o)
	a.navMode = "sidebar"
	a.onboardDismissed = true
	a.syncTabs()
	a.selectWorkspace(0, false)
	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, o)
	grid := func(item string) {
		t.Helper()
		if err := tt.Click("Overview, usage and settings"); err != nil {
			t.Fatal(err)
		}
		if got := tt.Menu(); len(got) != 4 || got[0] != "Overview" || got[1] != "Usage" || got[3] != "Settings" {
			t.Fatalf("grid menu = %q", got)
		}
		if err := tt.ChooseMenuItem(item); err != nil {
			t.Fatal(err)
		}
		frames(tt, o)
	}
	grid("Overview")
	if !a.overview {
		t.Fatal("the grid menu did not open the overview")
	}
	grid("Settings")
	if !a.settingsOpen() {
		t.Fatal("the grid menu did not open Settings")
	}
	a.stack = nil
	a.overview = false
	a.bump()
	frames(tt, o)
	tt.Advance(400 * time.Millisecond) // Settings leaves before what was under it takes clicks
	tt.Frame()
	if err := tt.Click("New conversation  " + keys("N")); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if !a.home {
		t.Fatal("the new square did not start a conversation")
	}
	if err := tt.Click("Search  " + keys("K")); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if !a.palette {
		t.Fatal("the search square did not open the search panel")
	}
}

// A row is one line: the starter and the folder are the conversation header's to say, not the
// row's (DESIGN.md, Sidebar); the search panel's rows still say who started it.
func TestSidebarRowLeavesTheStarterToTheHeader(t *testing.T) {
	var e Entry
	raw := `{"key":"t:pen","title":"Update Penpot","machine":"` + self + `","where":"this computer","folder":"ops","modified":1,"from":{"key":"t:cos","who":"mac · Better-orb"}}`
	if err := json.Unmarshal([]byte(raw), &e); err != nil || e.From == nil || e.From.Who != "mac · Better-orb" || e.From.Key != "t:cos" {
		t.Fatalf("from decodes as %+v (%v)", e.From, err)
	}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "pen", Peer: self, Title: "Update Penpot", Loaded: true}}}, Home{Machines: machines(1), Entries: []Entry{e}}, nil)
	o.home.Entries[0].Tab = "pen"
	a := testApp(t, o)
	a.navMode = "sidebar"
	a.onboardDismissed = true
	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, o)
	if tt.HasText("from mac · Better-orb") || tt.HasText("ops") || tt.HasText("this computer · ") {
		t.Fatalf("the row says more than its title and age: %q", tt.Texts())
	}
	a.showHome(true)
	frames(tt, o)
	if a.tab == "pen" {
		t.Fatal("the conversation shows before its row is clicked")
	}
	if err := tt.Click("Update Penpot"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if a.tab != "pen" {
		t.Fatalf("clicking the row shows %q", a.tab)
	}
}

// The date labels split the list by the row's latest activity in local calendar days: Today,
// Yesterday, Last 7 days, Last 30 days, then the month, with its year when not this one.
func TestDateLabelTurnsAtLocalMidnight(t *testing.T) {
	loc := time.FixedZone("UTC+9", 9*3600)
	at := func(y int, m time.Month, d, h, min, sec int) int64 {
		return time.Date(y, m, d, h, min, sec, 0, loc).UnixMilli()
	}
	now := time.Date(2026, 12, 20, 0, 0, 30, 0, loc)
	for _, c := range []struct {
		ms   int64
		want string
	}{
		{0, ""},
		{at(2026, 12, 21, 9, 0, 0), "Today"}, // a clock ahead of ours
		{at(2026, 12, 20, 0, 0, 0), "Today"},
		{at(2026, 12, 19, 23, 59, 59), "Yesterday"},
		{at(2026, 12, 19, 0, 0, 0), "Yesterday"},
		{at(2026, 12, 18, 23, 59, 59), "Last 7 days"},
		{at(2026, 12, 13, 0, 0, 0), "Last 7 days"},
		{at(2026, 12, 12, 23, 59, 59), "Last 30 days"},
		{at(2026, 11, 20, 0, 0, 0), "Last 30 days"},
		{at(2026, 11, 19, 23, 59, 59), "November"},
		{at(2026, 1, 1, 0, 0, 0), "January"},
		{at(2025, 12, 31, 23, 59, 59), "December 2025"},
		// 16:00 UTC on the 19th is 01:00 on the 20th here: today in local time.
		{time.Date(2026, 12, 19, 16, 0, 0, 0, time.UTC).UnixMilli(), "Today"},
	} {
		if got := dateLabel(c.ms, now); got != c.want {
			t.Errorf("%v: %q, want %q", time.UnixMilli(c.ms).In(loc), got, c.want)
		}
	}
	// Past a new year, last year's months carry the year.
	newYear := time.Date(2027, 1, 1, 0, 10, 0, 0, loc)
	if got := dateLabel(at(2026, 12, 31, 23, 59, 0), newYear); got != "Yesterday" {
		t.Errorf("new year's eve from new year's day: %q", got)
	}
	if got := dateLabel(at(2026, 11, 15, 12, 0, 0), newYear); got != "November 2026" {
		t.Errorf("last November from January: %q", got)
	}

	// A working row is always Today; one with no known activity stays under the label above; a
	// label that comes again keeps a key of its own.
	rows := withGroups([]sbItem{
		{key: "w", state: "working", modified: at(2026, 10, 1, 0, 0, 0)},
		{key: "y", modified: at(2026, 12, 19, 8, 0, 0)},
		{key: "u"},
		{key: "t", modified: at(2026, 12, 20, 0, 0, 1)},
	}, now)
	var got []string
	for _, r := range rows {
		got = append(got, r.key)
	}
	want := []string{"group:Today", "w", "group:Yesterday", "y", "u", "group:Today#1", "t"}
	if !slices.Equal(got, want) || !rows[0].first || rows[2].first {
		t.Fatalf("grouped as %q, want %q", got, want)
	}
}

// The starter is named by its title while it is in Home, else by the starting message's who
// without its device.
func TestStarterNameRule(t *testing.T) {
	home := []Entry{{Key: "t:cos", Title: "Chief of staff"}, {Key: "t:blank"}}
	for _, c := range []struct {
		from Origin
		want string
	}{
		{Origin{Key: "t:cos", Who: "mac · Better-orb"}, "Chief of staff"},
		{Origin{Key: "t:gone", Who: "mac · Better-orb"}, "Better-orb"},
		{Origin{Key: "t:blank", Who: "mac · Better-orb"}, "Better-orb"},
		{Origin{Who: "mac · Better-orb · v2"}, "Better-orb · v2"},
		{Origin{Who: "Better-orb"}, "Better-orb"},
	} {
		if got := starterName(c.from, home); got != c.want {
			t.Errorf("%+v: %q, want %q", c.from, got, c.want)
		}
	}
}

// `↳ <starter>` in the header opens the starter (open with from.key), and does nothing without a
// key; an exchange with another conversation links to it, starter › incoming and open › outgoing,
// opening t:<peer>|<session>.
func TestRelationLinksSendOpen(t *testing.T) {
	for _, key := range []string{"t:cos", ""} {
		rows := []Row{
			{Key: "x1", Kind: "peer", Exchange: &Exchange{Dir: "in", Scope: "peer", Who: "Chief of staff", Peer: "orb:PEER000", Session: "s-in", Text: "Move Penpot"}},
			{Key: "x2", Kind: "peer", Exchange: &Exchange{Dir: "out", Scope: "peer", Who: "Chief of staff", Peer: "orb:PEER000", Session: "s-out", Text: "Done"}},
		}
		entries := []Entry{
			{Key: "t:pen", Tab: "pen", Title: "Update Penpot", Machine: self, From: &Origin{Key: key, Who: "mac · Better-orb"}},
			{Key: "t:cos", Title: "Chief of staff", Machine: self},
		}
		o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "pen", Title: "Update Penpot", Peer: self, Loaded: true}}}, Home{Machines: machines(1), Entries: entries}, map[string][]Row{"pen": rows})
		sent := sentLines(t, o)
		a := testApp(t, o)
		a.show("pen")
		tt := ui.NewTester(a.view, 1280, 820)
		frames(tt, o)
		opened := func() (keys []string) {
			for _, m := range sent() {
				if m["do"] == "open" {
					keys = append(keys, fmt.Sprint(m["key"]))
				}
			}
			return keys
		}
		name := map[string]string{"t:cos": "Chief of staff", "": "Better-orb"}[key]
		_ = tt.Click("Started by " + name)
		frames(tt, o)
		want := []string{"t:cos"}
		if key == "" {
			want = nil
		}
		if got := opened(); !slices.Equal(got, want) {
			t.Fatalf("from.key %q: the starter link opened %q, want %q", key, got, want)
		}
		if key == "" {
			continue
		}
		for _, label := range []string{"Open the conversation that started this one", "Open that conversation"} {
			if err := tt.Click(label); err != nil {
				t.Fatalf("%s: %v (%q)", label, err, tt.Texts())
			}
			frames(tt, o)
		}
		if got := opened(); !slices.Equal(got, []string{"t:cos", "t:orb:PEER000|s-in", "t:orb:PEER000|s-out"}) {
			t.Fatalf("the exchange links opened %q", got)
		}
		if !tt.HasExactText("starter") || !tt.HasExactText("open") || !tt.HasExactText("↳") {
			t.Fatalf("the links do not read starter, open and ↳: %q", tt.Texts())
		}
	}
}
