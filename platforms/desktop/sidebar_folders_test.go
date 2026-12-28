package main

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestSidebarFoldersGroupingAndPersistence(t *testing.T) {
	dir := t.TempDir()
	fpath := filepath.Join(dir, "folders.json")

	a := newApp()
	a.foldersPath = fpath
	now := time.Now()
	rows := []sbItem{
		{key: "t:me|a", title: "Alpha", modified: now.UnixMilli(), entry: Entry{Key: "t:me|a"}},
		{key: "t:me|b", title: "Beta", modified: now.UnixMilli(), entry: Entry{Key: "t:me|b"}},
		{key: "t:me|c", title: "Gamma", modified: now.UnixMilli(), entry: Entry{Key: "t:me|c"}},
	}

	// No folders: unchanged date grouping.
	got := a.withFolders(rows, now)
	if len(got) != 4 || got[0].group != "Today" {
		t.Fatalf("without folders got %+v, want Today + 3 rows", got)
	}

	// Create folders and assign conversations.
	a.createFolder("Work")
	a.createFolder("Personal")
	a.setItemFolder("t:me|b", "Work")
	a.setItemFolder("t:me|c", "Work")

	got = a.withFolders(rows, now)
	var keys []string
	for _, it := range got {
		keys = append(keys, it.key)
	}
	want := []string{"folder:Work", "t:me|b", "t:me|c", "folder:Personal", "group:Today", "t:me|a"}
	if !slices.Equal(keys, want) {
		t.Fatalf("grouped keys = %v, want %v", keys, want)
	}
	if got[0].folderCount != 2 || got[1].inFolder != "Work" {
		t.Fatalf("unexpected folder header/item metadata: %+v / %+v", got[0], got[1])
	}

	// Collapse Work hides its rows while keeping count.
	a.toggleFolder("Work")
	got = a.withFolders(rows, now)
	keys = keys[:0]
	for _, it := range got {
		keys = append(keys, it.key)
	}
	wantCollapsed := []string{"folder:Work", "folder:Personal", "group:Today", "t:me|a"}
	if !slices.Equal(keys, wantCollapsed) || !got[0].folderClosed || got[0].folderCount != 2 {
		t.Fatalf("collapsed keys = %v (closed=%v count=%d), want %v", keys, got[0].folderClosed, got[0].folderCount, wantCollapsed)
	}

	// Reload from disk in a fresh app and verify rename + delete preserve conversations.
	b := newApp()
	b.foldersPath = fpath
	b.loadFolders()
	b.renameFolder("Work", "Ordalie")
	if b.folders.ByKey["t:me|b"] != "Ordalie" || !b.folders.Collapsed["Ordalie"] {
		t.Fatalf("rename did not carry assignments/collapsed state: %+v", b.folders)
	}
	b.deleteFolder("Ordalie")
	b.deleteFolder("Personal")
	got = b.withFolders(rows, now)
	if len(got) != 4 || got[0].group != "Today" {
		t.Fatalf("after deleting folders, all rows should return under Today, got %+v", got)
	}
}
