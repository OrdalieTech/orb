package main

import (
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// manyEntries is a history of n conversations, one every 6 hours back from now.
func manyEntries(n int, now time.Time) []Entry {
	out := make([]Entry, n)
	for i := range out {
		at := now.Add(-time.Duration(i) * 6 * time.Hour)
		out[i] = Entry{Key: fmt.Sprintf("t:%s|s%04d", self, i), Title: fmt.Sprintf("Conversation %d about the limiter", i), Machine: self,
			CWD: "/home/me/orb", Folder: "orb", Modified: at.UnixMilli(), Detail: "Raised the rate to 20 in limit.conf", Deletable: true}
	}
	return out
}

// What the sidebar costs with a long history: the heap it holds once drawn, how long its first
// frame takes, and a frame after the history changes. ORB_MEASURE=1 runs it.
func TestSidebarCost(t *testing.T) {
	if os.Getenv("ORB_MEASURE") != "1" {
		t.Skip("set ORB_MEASURE=1 to measure the sidebar with 2,000 conversations")
	}
	now := time.Now()
	for _, n := range []int{100, 2000} {
		runtime.GC()
		var before runtime.MemStats
		runtime.ReadMemStats(&before)
		o := testOrb(State{Self: self, Up: true}, Home{Machines: machines(0), Entries: manyEntries(n, now)}, nil)
		a := testApp(t, o)
		a.navMode, a.onboardDismissed = "sidebar", true
		start := time.Now()
		tt := ui.NewTesterWith(a.view, 1280, 800, ui.TesterOptions{Now: now})
		tt.Frame()
		first := time.Since(start)
		drain(o)
		tt.Frame()
		o.home.Entries[0].Title = "Renamed"
		a.bumpData()
		start = time.Now()
		tt.Frame()
		again := time.Since(start)
		start = time.Now()
		tt.Resize(1200, 800) // every row laid out anew
		tt.Frame()
		resized := time.Since(start)
		start = time.Now()
		for range 20 {
			tt.Scroll(ui.Point{X: 120, Y: 400}, 0, 600)
		}
		scrolled := time.Since(start) / 20
		runtime.GC()
		var after runtime.MemStats
		runtime.ReadMemStats(&after)
		t.Logf("%d conversations: heap held %.1f MB, first frame %v, after a change %v, after a resize %v, a scroll step %v, rows made %d",
			n, float64(int64(after.HeapAlloc)-int64(before.HeapAlloc))/(1<<20), first.Round(time.Millisecond), again.Round(100*time.Microsecond),
			resized.Round(100*time.Microsecond), scrolled.Round(100*time.Microsecond), countRows(tt))
		runtime.KeepAlive(tt)
	}
}

// countRows is how many conversation rows the sidebar made.
func countRows(tt *ui.Tester) int {
	n := 0
	for _, s := range tt.Texts() {
		if len(s) > 13 && s[:13] == "Conversation " {
			n++
		}
	}
	return n
}
