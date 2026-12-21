package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The sidebar's row actions and its length, in light and dark, into ORB_SIDEBAR_SHOT_DIR: a hovered
// row, the delete confirm, Archived · undo, the older line at the list's end, and the search panel
// showing an older match.
func TestSidebarTidyShots(t *testing.T) {
	dir := os.Getenv("ORB_SIDEBAR_SHOT_DIR")
	if dir == "" {
		t.Skip("set ORB_SIDEBAR_SHOT_DIR to draw the sidebar's row actions and length")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	titles := []string{"Limiter under load", "Release notes for 0.36", "Flaky e2e on CI", "Sidebar date labels", "Usage page at 640",
		"Token bucket benchmark", "Pairing over Tailscale", "Android swipe back", "Buzz bot welcome", "Docs for the jobs plugin",
		"Migrate the invoices table", "Rename the session store", "Retry budget for providers", "Kanji stamps in dark", "Search panel debounce"}
	var entries []Entry
	for i, title := range titles {
		at := now.Add(-time.Duration(i*i) * 9 * time.Hour)
		e := Entry{Key: fmt.Sprintf("t:%s|s%02d", self, i), Title: title, Machine: self, Folder: "orb", CWD: "/home/me/orb", Modified: at.UnixMilli(), Deletable: true}
		switch i {
		case 0:
			e.State, e.Live, e.Since, e.Detail = "working", true, now.Add(-2*time.Minute).UnixMilli(), "running go test ./limiter/..."
			e.Deletable = false
		case 2:
			e.State, e.Asks, e.Detail = "asking", true, "Which database should I migrate first?"
			e.Deletable = false
		}
		entries = append(entries, e)
	}
	for i, title := range []string{"Bucket sketch", "Mitosis relay notes", "First desktop build"} {
		at := now.AddDate(0, -2-i, -3)
		entries = append(entries, Entry{Key: fmt.Sprintf("t:%s|o%02d", self, i), Title: title, Machine: self, Folder: "orb", Modified: at.UnixMilli(), Deletable: true})
	}
	open := func(dark bool) (*app, *ui.Tester, *Orb) {
		o := testOrb(State{Self: self, Up: true}, Home{Machines: machines(0), Entries: entries, Older: 312}, nil)
		answering(t, o, func(in map[string]any) any {
			if in["do"] == "search" {
				return []Entry{entries[0], {Key: "t:" + self + "|far", Title: "Limiter rewrite, first try", Machine: self, Folder: "orb", Modified: now.AddDate(-1, 0, 0).UnixMilli(), Detail: "Kept the mutex for now"}}
			}
			return nil
		})
		a := testApp(t, o)
		a.navMode, a.onboardDismissed = "sidebar", true
		tt := ui.NewTesterWith(a.view, 1280, 800, ui.TesterOptions{Now: now})
		tt.SetScale(2)
		tt.SetDark(dark)
		frames(tt, o)
		return a, tt, o
	}
	shot := func(tt *ui.Tester, name string, dark bool) {
		savePNG(t, filepath.Join(dir, name+"-"+map[bool]string{false: "light", true: "dark"}[dark]+".png"), tt.Image())
	}
	// press presses the key named name on the row titled title.
	press := func(tt *ui.Tester, name, title string) {
		row, _ := tt.Find(title)
		best, at := float32(1e9), ui.Point{}
		for _, n := range tt.AccessAll() {
			if n.Name != name {
				continue
			}
			if d := abs32(n.Bounds.Y + n.Bounds.H/2 - row.Y - row.H/2); d < best {
				best, at = d, ui.Point{X: n.Bounds.X + n.Bounds.W/2, Y: n.Bounds.Y + n.Bounds.H/2}
			}
		}
		tt.ClickAt(at)
	}
	for _, dark := range []bool{false, true} {
		_, tt, o := open(dark)
		_ = tt.Hover("Sidebar date labels")
		frames(tt, o)
		shot(tt, "row-hover", dark)

		press(tt, "Delete", "Sidebar date labels")
		frames(tt, o)
		shot(tt, "row-delete-confirm", dark)

		_, tt, o = open(dark)
		_ = tt.Hover("Usage page at 640")
		frames(tt, o)
		press(tt, "Archive", "Usage page at 640")
		frames(tt, o)
		shot(tt, "row-archived-undo", dark)

		_, tt, o = open(dark)
		for range 10 {
			tt.Scroll(ui.Point{X: 120, Y: 400}, 0, 2000)
		}
		frames(tt, o)
		shot(tt, "older-line", dark)

		a, tt, o := open(dark)
		a.openPalette()
		a.bump()
		frames(tt, o)
		_ = tt.Focus("Search conversations")
		tt.Type("limiter")
		frames(tt, o)
		for end := time.Now().Add(2 * time.Second); a.olderFound.q == "" && time.Now().Before(end); {
			time.Sleep(10 * time.Millisecond)
			frames(tt, o)
		}
		frames(tt, o)
		shot(tt, "search-older", dark)
	}
}
