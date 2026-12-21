package main

import (
	"bufio"
	"encoding/json"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// answering records what the app asks the view, answering each question with what answer says
// (nil for an empty reply).
func answering(t *testing.T, o *Orb, answer func(in map[string]any) any) func() []map[string]any {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	o.in = w
	t.Cleanup(func() { _ = w.Close() })
	var (
		mu   sync.Mutex
		sent []map[string]any
	)
	go func() {
		defer r.Close()
		lines := bufio.NewScanner(r)
		for lines.Scan() {
			var in map[string]any
			if json.Unmarshal(lines.Bytes(), &in) != nil {
				continue
			}
			mu.Lock()
			sent = append(sent, in)
			mu.Unlock()
			if id, _ := in["id"].(string); id != "" {
				reply := map[string]any{"t": "reply", "id": id}
				if v := answer(in); v != nil {
					reply["result"] = v
				}
				b, _ := json.Marshal(reply)
				o.heard(b)
			}
		}
	}()
	return func() []map[string]any {
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]any(nil), sent...)
	}
}

// did is what the app asked of the view with name, in order.
func did(sent []map[string]any, name string) []map[string]any {
	var out []map[string]any
	for _, m := range sent {
		if m["do"] == name {
			out = append(out, m)
		}
	}
	return out
}

func tidyApp(t *testing.T, home Home) (*app, *ui.Tester, *Orb, func() []map[string]any) {
	t.Helper()
	o := testOrb(State{Self: self, Up: true}, home, nil)
	sent := answering(t, o, func(in map[string]any) any {
		if in["do"] == "search" {
			return []Entry{
				{Key: "t:" + self + "|recent", Title: "Limiter under load", Machine: self, Modified: time.Now().UnixMilli()},
				{Key: "t:" + self + "|old", Title: "Limiter rewrite, first try", Machine: self, Modified: time.Now().AddDate(0, -5, 0).UnixMilli(), Folder: "orb"},
			}
		}
		return nil
	})
	a := testApp(t, o)
	a.navMode, a.onboardDismissed = "sidebar", true
	tt := ui.NewTesterWith(a.view, 1280, 800, ui.TesterOptions{Now: time.Now()})
	frames(tt, o)
	return a, tt, o, sent
}

// The list ends with `Older conversations · N` while Home holds some back; reaching it asks for
// the next ones once, and the ones that come land under their month's label and ask again.
func TestOlderLineAsksForTheNextOnes(t *testing.T) {
	now := time.Now()
	entries := []Entry{
		{Key: "t:" + self + "|a", Title: "Limiter under load", Machine: self, Modified: now.UnixMilli(), Deletable: true},
		{Key: "t:" + self + "|b", Title: "Release notes", Machine: self, Modified: now.AddDate(0, 0, -3).UnixMilli(), Deletable: true},
	}
	a, tt, o, sent := tidyApp(t, Home{Machines: machines(0), Entries: entries, Older: 412})
	if !tt.HasExactText("Older conversations · 412") {
		t.Fatalf("no older line: %q", tt.Texts())
	}
	if n := len(did(sent(), "older")); n != 1 {
		t.Fatalf("the older line in view asked %d times, want once", n)
	}
	if err := tt.Click("Older conversations"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if n := len(did(sent(), "older")); n != 1 {
		t.Fatalf("asked again before the first answer: %d", n)
	}
	// The next ones come, from months back.
	back := now.AddDate(0, -3, 0)
	o.home.Entries = append(o.home.Entries, Entry{Key: "t:" + self + "|c", Title: "Bucket sketch", Machine: self, Modified: back.UnixMilli(), Deletable: true})
	o.home.Older = 411
	a.bumpData()
	frames(tt, o)
	month := dateLabel(back.UnixMilli(), now)
	head, ok1 := tt.Find(month)
	row, ok2 := tt.Find("Bucket sketch")
	if !ok1 || !ok2 || head.Y > row.Y || !tt.HasExactText("Older conversations · 411") {
		t.Fatalf("the older one is not under %q: %q", month, tt.Texts())
	}
	if n := len(did(sent(), "older")); n != 2 {
		t.Fatalf("the line still in view did not ask for the next ones: %d", n)
	}
	o.home.Older = 0
	a.bumpData()
	frames(tt, o)
	if tt.HasText("Older conversations") {
		t.Fatal("the older line stayed with nothing held back")
	}
}

// The search panel asks the view over every conversation and lists, under Older, the matches Home
// does not hold, never one twice.
func TestSearchListsOlderMatches(t *testing.T) {
	now := time.Now()
	entries := []Entry{{Key: "t:" + self + "|recent", Title: "Limiter under load", Machine: self, Modified: now.UnixMilli()}}
	a, tt, o, sent := tidyApp(t, Home{Machines: machines(0), Entries: entries, Older: 40})
	a.openPalette()
	a.bump()
	frames(tt, o)
	if err := tt.Focus("Search conversations"); err != nil {
		t.Fatal(err)
	}
	tt.Type("limiter")
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if n := len(did(sent(), "search")); n != 0 {
		t.Fatalf("searched before 150 ms passed: %d", n)
	}
	frames(tt, o)
	frames(tt, o)
	if got := did(sent(), "search"); len(got) != 1 || got[0]["text"] != "limiter" {
		t.Fatalf("search asked %v", got)
	}
	for end := time.Now().Add(2 * time.Second); a.olderFound.q == "" && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
		frames(tt, o)
	}
	frames(tt, o)
	if !tt.HasExactText("Older") || !tt.HasExactText("Limiter rewrite, first try") {
		t.Fatalf("no older match: %q", tt.Texts())
	}
	n := 0
	for _, s := range tt.Texts() {
		if s == "Limiter under load" {
			n++
		}
	}
	if n != 2 { // once in the sidebar, once in the panel
		t.Fatalf("a match Home holds shows %d times", n)
	}
}

// Archive takes the row out at once and says `Archived · undo` for 5 s; undo brings it back.
// Neither opens the conversation.
func TestArchiveTakesTheRowOutAndUndoBringsItBack(t *testing.T) {
	now := time.Now()
	key := "t:" + self + "|a"
	a, tt, o, sent := tidyApp(t, Home{Machines: machines(0), Entries: []Entry{
		{Key: key, Title: "Limiter under load", Machine: self, Modified: now.UnixMilli(), Deletable: true},
	}})
	if err := tt.Hover("Limiter under load"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if err := tt.Click("Archive"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	got := did(sent(), "archive")
	if len(got) != 1 || got[0]["key"] != key || got[0]["archived"] != true {
		t.Fatalf("archive sent %v", got)
	}
	if tt.HasText("Limiter under load") || !tt.HasExactText("Archived") || !tt.HasExactText("undo") {
		t.Fatalf("the row did not leave with undo at the foot: %q", tt.Texts())
	}
	if len(did(sent(), "open")) != 0 || a.tab != "" {
		t.Fatal("archiving opened the conversation")
	}
	if err := tt.Click("Undo archive"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	got = did(sent(), "archive")
	if len(got) != 2 || got[1]["key"] != key || got[1]["archived"] != false || !tt.HasText("Limiter under load") || tt.HasExactText("undo") {
		t.Fatalf("undo did not bring it back: %v %q", got, tt.Texts())
	}
	// Archived again, the line goes by itself after 5 s.
	_ = tt.Hover("Limiter under load")
	frames(tt, o)
	_ = tt.Click("Archive")
	frames(tt, o)
	tt.Advance(5100 * time.Millisecond)
	frames(tt, o)
	if tt.HasExactText("undo") {
		t.Fatal("Archived · undo stayed past 5 s")
	}
}

// Delete asks in place first: nothing is deleted until the second click on delete; keep leaves
// it be.
func TestDeleteNeedsTheConfirm(t *testing.T) {
	now := time.Now()
	key := "t:" + self + "|a"
	_, tt, o, sent := tidyApp(t, Home{Machines: machines(0), Entries: []Entry{
		{Key: key, Title: "Limiter under load", Machine: self, Modified: now.UnixMilli(), Deletable: true},
		{Key: "i:running", Title: "A running Orb", Machine: self, Modified: now.UnixMilli()},
	}})
	_ = tt.Hover("Limiter under load")
	frames(tt, o)
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if !tt.HasExactText("Delete forever?") || len(did(sent(), "delete")) != 0 {
		t.Fatalf("delete did not ask first: %q", tt.Texts())
	}
	if err := tt.Click("keep"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	if tt.HasExactText("Delete forever?") || len(did(sent(), "delete")) != 0 || !tt.HasText("Limiter under load") {
		t.Fatalf("keep did not leave it be: %q", tt.Texts())
	}
	_ = tt.Hover("Limiter under load")
	frames(tt, o)
	_ = tt.Click("Delete")
	frames(tt, o)
	if err := tt.Click("delete"); err != nil {
		t.Fatal(err)
	}
	frames(tt, o)
	got := did(sent(), "delete")
	if len(got) != 1 || got[0]["key"] != key || tt.HasText("Limiter under load") {
		t.Fatalf("delete sent %v, rows %q", got, tt.Texts())
	}
	// A conversation the view cannot delete has no delete key.
	_ = tt.Hover("A running Orb")
	frames(tt, o)
	if slices.ContainsFunc(tt.AccessAll(), func(n ui.AccessInfo) bool { return n.Name == "Delete" }) {
		t.Fatal("a running Orb offers delete")
	}
}

// An undone archive comes back to its place at once with the pointer over the sidebar, whose order
// otherwise holds: when Home still lists it, when Home took it out meanwhile, and when the held
// order was made again without it while the pointer was away.
func TestUndoneArchiveComesBackToItsPlace(t *testing.T) {
	now := time.Now()
	row := func(key, title string, ago time.Duration) Entry {
		return Entry{Key: "t:" + self + "|" + key, Title: title, Machine: self, Modified: now.Add(-ago).UnixMilli(), Deletable: true}
	}
	a1, b, c := row("a", "Alpha conversation", time.Hour), row("b", "Bravo conversation", 2*time.Hour), row("c", "Charlie conversation", 3*time.Hour)
	inPlace := func(t *testing.T, tt *ui.Tester, when string) {
		t.Helper()
		ra, ok1 := tt.Find("Alpha conversation")
		rb, ok2 := tt.Find("Bravo conversation")
		rc, ok3 := tt.Find("Charlie conversation")
		if !ok1 || !ok2 || !ok3 || !(ra.Y < rb.Y && rb.Y < rc.Y) {
			t.Fatalf("%s: the undone row is not back between its neighbours: %v %v %v %q", when, ra, rb, rc, tt.Texts())
		}
	}
	for _, c3 := range []struct {
		name                string
		homeDrops, awayBack bool
	}{{"Home still lists it", false, false}, {"Home took it out", true, false}, {"the order was made again", true, true}} {
		t.Run(c3.name, func(t *testing.T) {
			a, tt, o, _ := tidyApp(t, Home{Machines: machines(0), Entries: []Entry{a1, b, c}})
			_ = tt.Hover("Bravo conversation")
			frames(tt, o)
			if !a.sbHover {
				t.Fatal("the pointer is not over the sidebar")
			}
			r, _ := tt.Find("Bravo conversation")
			best, at := float32(1e9), ui.Point{}
			for _, n := range tt.AccessAll() {
				if d := abs32(n.Bounds.Y + n.Bounds.H/2 - r.Y - r.H/2); n.Name == "Archive" && d < best {
					best, at = d, ui.Point{X: n.Bounds.X + n.Bounds.W/2, Y: n.Bounds.Y + n.Bounds.H/2}
				}
			}
			tt.ClickAt(at)
			frames(tt, o)
			if tt.HasText("Bravo conversation") {
				t.Fatal("archive left the row")
			}
			if c3.homeDrops {
				o.home.Entries = []Entry{a1, c}
				a.bumpData()
				frames(tt, o)
			}
			if c3.awayBack {
				tt.MoveTo(ui.Point{X: 900, Y: 400}) // out of the sidebar: its order is made again
				frames(tt, o)
			}
			if err := tt.Click("Undo archive"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !a.sbHover {
				t.Fatal("undo was not pressed over the sidebar")
			}
			inPlace(t, tt, "at once")
			frames(tt, o)
			inPlace(t, tt, "a moment later")
		})
	}
}

// An archived conversation still open leaves the list; brought back from elsewhere, it is listed.
func TestArchivedWhileOpenStaysOffTheSidebar(t *testing.T) {
	row := Entry{Key: "t:" + self + "|a", Title: "Limiter under load", Machine: self, Modified: time.Now().UnixMilli(), Tab: "T1"}
	a, _, o, _ := tidyApp(t, Home{Machines: machines(0), Entries: []Entry{row}})
	titles := func() (out []string) {
		for _, it := range a.sbList(false) {
			out = append(out, it.title)
		}
		return
	}
	o.state.Tabs = []Tab{{ID: "T1", Title: row.Title, Peer: self}, {ID: "T2", Title: "Just started", Peer: self}}
	a.archiveRow(a.entryItem(row))
	o.home.Entries, o.state.Tabs[0].Archived = nil, true
	if got := titles(); !slices.Equal(got, []string{"Just started"}) {
		t.Fatalf("archived: %q", got)
	}
	o.home.Entries, o.state.Tabs[0].Archived = []Entry{row}, false
	if got := titles(); !slices.Equal(got, []string{"Just started", row.Title}) {
		t.Fatalf("brought back: %q", got)
	}
}
