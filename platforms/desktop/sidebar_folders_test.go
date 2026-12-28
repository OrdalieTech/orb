package main

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestSidebarFoldersGroupingAndPersistence(t *testing.T) {
	fpath := filepath.Join(t.TempDir(), "folders.json")
	prev := foldersFile
	foldersFile = func() string { return fpath }
	t.Cleanup(func() { foldersFile = prev })

	a := newApp()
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
	a.createFolder("Work")
	a.createFolder("Personal")
	a.moveItemToFolder("t:me|b", "Work", "")
	a.moveItemToFolder("t:me|c", "Work", "")
	if got, want := keysOf(a.withFolders(rows, now)), []string{"folder:Work", "t:me|c", "t:me|b", "folder:Personal", "group:Today", "t:me|a"}; !slices.Equal(got, want) {
		t.Fatalf("grouped = %v, want %v", got, want)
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

	// Collapse, reload from disk, rename, and delete preserving conversations.
	a.editFolders(func() { a.folders[a.folderIndex("Work")].Collapsed = true })
	if got, want := keysOf(a.withFolders(rows, now)), []string{"folder:Work", "folder:Personal", "group:Today", "t:me|a"}; !slices.Equal(got, want) {
		t.Fatalf("collapsed = %v, want %v", got, want)
	}

	b := newApp()
	b.loadFolders()
	b.renameFolder("Work", "Ordalie")
	if b.folderOfKey("t:me|b") != "Ordalie" || !b.folders[b.folderIndex("Ordalie")].Collapsed {
		t.Fatalf("rename lost state: %+v", b.folders)
	}
	b.deleteFolder("Ordalie")
	b.deleteFolder("Personal")
	if got := b.withFolders(rows, now); len(got) != 4 || got[0].group != "Today" {
		t.Fatalf("after delete got %+v", got)
	}

	// Unstored instance (i:<session>) and temporary tab (tab:<id>) preserve folder membership
	// when Home later emits them as stored threads (t:<machine>|<session>).
	b.createFolder("Live")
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
