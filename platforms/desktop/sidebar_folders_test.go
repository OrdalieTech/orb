package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSidebarFoldersGroupingAndPersistence(t *testing.T) {
	o := testOrb(State{Self: self, Up: true}, Home{}, nil)
	a := testApp(t, o)
	tt := ui.NewTester(a.view, 1200, 800)
	frames(tt, o)
	now := time.Now()
	rows := []sbItem{
		{key: "t:me|a", title: "Alpha", modified: now.UnixMilli(), entry: Entry{Key: "t:me|a"}},
		{key: "t:me|b", title: "Beta", modified: now.UnixMilli(), entry: Entry{Key: "t:me|b"}},
		{key: "t:me|c", title: "Gamma", modified: now.UnixMilli(), entry: Entry{Key: "t:me|c"}},
	}
	keysOf := func(items []sbItem) []string {
		out := make([]string, len(items))
		for i, it := range items {
			out[i] = it.key
		}
		return out
	}

	// No folders: unchanged date grouping.
	if got := a.withFolders(rows, now); len(got) != 4 || got[0].group != "Today" {
		t.Fatalf("without folders got %+v", got)
	}

	// Create folders and assign conversations.
	a.folders = append(a.folders, sidebarFolder{Name: "Work"}, sidebarFolder{Name: "Personal"})
	a.moveItemToFolder("t:me|b", "Work", "")
	a.moveItemToFolder("t:me|c", "Work", "")
	grouped := a.withFolders(rows, now)
	if got, want := keysOf(grouped), []string{"folder:Work", "t:me|c", "t:me|b", "folder:Personal", "group:Today", "t:me|a"}; !slices.Equal(got, want) {
		t.Fatalf("grouped = %v, want %v", got, want)
	}
	if grouped[4].first {
		t.Fatal("first date label below folders kept first=true")
	}

	// Reorder both upward and downward (folders + conversations inside a folder).
	a.moveItemToFolder("t:me|b", "Work", "t:me|c")
	a.moveFolder("Personal", "Work")
	if got, want := keysOf(a.withFolders(rows, now)), []string{"folder:Personal", "folder:Work", "t:me|b", "t:me|c", "group:Today", "t:me|a"}; !slices.Equal(got, want) {
		t.Fatalf("upward = %v, want %v", got, want)
	}
	a.moveFolder("Personal", "Work")
	a.moveItemToFolder("t:me|b", "Work", "t:me|c")
	if got, want := keysOf(a.withFolders(rows, now)), []string{"folder:Work", "t:me|c", "t:me|b", "folder:Personal", "group:Today", "t:me|a"}; !slices.Equal(got, want) {
		t.Fatalf("downward = %v, want %v", got, want)
	}

	// Collapse, persist via tiles.json, reload, rename, and delete preserving conversations.
	a.folders[a.folderAt("Work")].Collapsed = true
	a.saveTiles()
	a.flushTiles()
	if got, want := keysOf(a.withFolders(rows, now)), []string{"folder:Work", "folder:Personal", "group:Today", "t:me|a"}; !slices.Equal(got, want) {
		t.Fatalf("collapsed = %v, want %v", got, want)
	}

	b := newApp()
	b.loadTiles()
	b.renameFolder("Work", "Ordalie")
	if b.folderOfKey("t:me|b") != "Ordalie" || !b.folders[b.folderAt("Ordalie")].Collapsed {
		t.Fatalf("rename lost state: %+v", b.folders)
	}
	b.folders = nil
	if got := b.withFolders(rows, now); len(got) != 4 || got[0].group != "Today" {
		t.Fatalf("after delete got %+v", got)
	}

	// Unstored instance (i:<session>) and temporary tab (tab:<id>) preserve folder membership
	// when Home later emits them as stored threads (t:<machine>|<session>).
	unstored := sbItem{key: "i:s1", machine: "me", modified: now.UnixMilli(), entry: Entry{Key: "i:s1", Machine: "me"}}
	tempTab := sbItem{key: "tab:tb1", tab: "tb1", machine: "me", modified: now.UnixMilli()}
	b.moveItemToFolder(folderKey(unstored), "Live", "")
	b.moveItemToFolder(folderKey(tempTab), "Live", "")
	stored := []sbItem{
		{key: "t:me|s1", machine: "me", modified: now.UnixMilli(), entry: Entry{Key: "t:me|s1", Machine: "me"}},
		{key: "t:me|s2", tab: "tb1", machine: "me", modified: now.UnixMilli(), entry: Entry{Key: "t:me|s2", Machine: "me", Tab: "tb1"}},
	}
	if got, want := keysOf(b.withFolders(stored, now)), []string{"folder:Live", "t:me|s2", "t:me|s1"}; !slices.Equal(got, want) {
		t.Fatalf("after key transitions = %v, want %v", got, want)
	}
}

// A closed folder still says that a conversation in it asks or has an answer not seen yet.
func TestClosedFolderSaysWhatWaits(t *testing.T) {
	a := newApp()
	now := time.Now()
	rows := []sbItem{{key: "asks", state: "asking", modified: now.UnixMilli()}, {key: "unread", unread: 2, modified: now.UnixMilli()}, {key: "idle", state: "idle", modified: now.UnixMilli()}}
	for _, r := range rows {
		a.folders = append(a.folders, sidebarFolder{Name: r.key, Items: []string{r.key}, Collapsed: true})
	}
	got := a.withFolders(rows, now)
	if len(got) != 3 || got[0].state != "asking" || got[1].unread != 2 || got[1].state != "" || got[2].unread != 0 || got[2].state != "" {
		t.Fatalf("closed folders = %+v", got)
	}
}

// Dragging a row files it in a folder, then takes it out over the rest of the list.
func TestDragFilesAndTakesOut(t *testing.T) {
	key := "t:" + self + "|a"
	o := testOrb(State{Self: self, Up: true}, Home{Machines: machines(0), Entries: []Entry{{Key: key, Title: "Alpha", Machine: self, Modified: time.Now().UnixMilli()}}}, nil)
	a := testApp(t, o)
	a.navMode, a.onboardDismissed = "sidebar", true
	a.folders = []sidebarFolder{{Name: "Work"}}
	tt := ui.NewTester(a.view, 1200, 800)
	frames(tt, o)
	at := func(name string) ui.Point {
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("no %q in %v", name, tt.Texts())
		}
		return ui.Point{X: r.X + 20, Y: r.Y + r.H/2}
	}
	tt.Drag(at("Alpha"), at("Folder Work"))
	frames(tt, o)
	if got := a.folderOfKey(key); got != "Work" {
		t.Fatalf("dropped on Work, it is in %q", got)
	}
	tt.Drag(at("Alpha"), ui.Point{X: 120, Y: 600})
	frames(tt, o)
	if got := a.folderOfKey(key); got != "" {
		t.Fatalf("dropped on the empty list, it stays in %q", got)
	}
}

// The header's title opens rename on a double click, and still drags the window.
func TestHeaderTitleRenamesAndDragsTheWindow(t *testing.T) {
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "tb", Title: "Alpha"}}}, Home{Machines: machines(0)}, nil)
	a := testApp(t, o)
	tt := ui.NewTester(a.view, 1200, 800)
	frames(tt, o)
	a.show("tb")
	a.navMode, a.sidebarCollapsed = "sidebar", true // the title is then only in the header
	a.bump()
	frames(tt, o)
	r, ok := tt.Find("Alpha")
	if !ok {
		t.Fatalf("no title in %v", tt.Texts())
	}
	at := ui.Point{X: r.X + 5, Y: r.Y + r.H/2}
	tt.Drag(at, ui.Point{X: at.X + 50, Y: at.Y + 50})
	if tt.WindowDrags() != 1 {
		t.Fatal("dragging the title did not move the window")
	}
	tt.ClickCount(at, 1)
	tt.ClickCount(at, 2)
	if a.rename == nil || a.rename.name != "Alpha" || tt.TitleBarDoubleClicks() != 0 {
		t.Fatalf("a double click on the title: rename=%+v, zooms=%d", a.rename, tt.TitleBarDoubleClicks())
	}
}
