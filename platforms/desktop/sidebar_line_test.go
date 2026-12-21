package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// A row is one line, 34 tall with 2 below: the title and the age; another device's name before
// the age, this one's never, nor the folder. Working, asking or failed, a second line says the
// step, the question or the failure, and the row is 52.
func TestSidebarRowsAreOneLine(t *testing.T) {
	now := time.Now()
	ms := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	peer := machines(1)[1].ID
	o := testOrb(State{Self: self, Up: true}, Home{Machines: machines(1), Entries: []Entry{
		{Key: "t:" + self + "|w", Title: "Working one", Machine: self, Folder: "orb", Modified: ms(time.Minute), State: "working", Live: true, Since: ms(2 * time.Minute), Detail: "running go test ./..."},
		{Key: "t:" + self + "|a", Title: "Asking one", Machine: self, Folder: "orb", Modified: ms(2 * time.Minute), State: "asking", Asks: true, Detail: "Which database first?"},
		{Key: "t:" + self + "|f", Title: "Failed one", Machine: self, Folder: "orb", Modified: ms(3 * time.Minute), State: "failed", Detail: "exit status 1"},
		{Key: "t:" + self + "|i", Title: "Idle here", Machine: self, Folder: "orb", Modified: ms(4 * time.Minute)},
		{Key: "t:" + peer + "|p", Title: "Idle there", Machine: peer, Where: "MacBook Pro", Folder: "site", Modified: ms(5 * time.Minute)},
		{Key: "t:" + self + "|z", Title: "Last one", Machine: self, Folder: "orb", Modified: ms(6 * time.Minute)},
		{Key: "t:" + peer + "|q", Title: "Far one", Machine: peer, Where: "Baudouin's studio workstation upstairs", Modified: ms(7 * time.Minute)},
	}}, nil)
	a := testApp(t, o)
	a.navMode, a.onboardDismissed = "sidebar", true
	tt := ui.NewTesterWith(a.view, 1280, 800, ui.TesterOptions{Now: now})
	frames(tt, o)
	for _, want := range []string{"running go test ./...", "Which database first?", "Failed: exit status 1", "MacBook Pro"} {
		if !tt.HasExactText(want) {
			t.Fatalf("no %q: %q", want, tt.Texts())
		}
	}
	for _, never := range []string{"orb", "site", "this computer · orb"} {
		if tt.HasExactText(never) {
			t.Fatalf("a row says %q: %q", never, tt.Texts())
		}
	}
	y := func(title string) float32 {
		r, ok := tt.Find(title)
		if !ok {
			t.Fatalf("no row %q", title)
		}
		return r.Y
	}
	for _, c := range []struct {
		from, to string
		step     float32
	}{
		{"Working one", "Asking one", 54}, {"Asking one", "Failed one", 54}, {"Failed one", "Idle here", 54},
		{"Idle here", "Idle there", 36}, {"Idle there", "Last one", 36},
	} {
		if d := y(c.to) - y(c.from); d < c.step-0.5 || d > c.step+0.5 {
			t.Errorf("from %q to %q is %v, want %v", c.from, c.to, d, c.step)
		}
	}
	// Another device's name takes at most 84, whole when it fits (MacBook Pro), whatever the
	// row's width.
	if r, _ := tt.Find("MacBook Pro"); r.W >= 84 || r.W < 40 {
		t.Errorf("MacBook Pro is %v wide, want it whole under 84", r.W)
	}
	if r, _ := tt.Find("Baudouin's studio workstation upstairs"); r.W > 84.5 || r.W < 83.5 {
		t.Errorf("a long device name is %v wide, want 84", r.W)
	}
	// Alone, the foot offers to pair a device.
	if !tt.HasExactText("1 device") {
		t.Fatalf("with a device paired the foot says %q", tt.Texts())
	}
	o.home.Machines = machines(0)
	a.bumpData()
	frames(tt, o)
	if !tt.HasExactText("pair a device") {
		t.Fatalf("alone, the foot does not offer to pair: %q", tt.Texts())
	}
}

// A title too long for its row is cut after a whole word, with an ellipsis; a single word too
// long, within it.
func TestCutAtWord(t *testing.T) {
	width := func(s string) float32 { return float32(utf8.RuneCountInString(s)) * 7 }
	for _, c := range []struct {
		text string
		w    float32
		want string
	}{
		{"Short title", 200, "Short title"},
		{"Make check.sh pass without touching the script", 140, "Make check.sh pass…"},
		{"Rate limiter, token bucket and the retry budget", 105, "Rate limiter…"},
		{"Supercalifragilistic", 70, "Supercali…"},
	} {
		if got := cutAtWord(c.text, c.w, width); got != c.want || width(got) > c.w {
			t.Errorf("cutAtWord(%q, %v) = %q, want %q", c.text, c.w, got, c.want)
		}
	}
}

// The one-line sidebar from fixtures, in light and dark, into ORB_ONELINE_SHOT_DIR: a run under
// way, a question, a failure, two unread answers, a long title, two other devices (one with a
// long name), a hovered row with its keys, and a row asked to delete.
func TestOneLineShots(t *testing.T) {
	dir := os.Getenv("ORB_ONELINE_SHOT_DIR")
	if dir == "" {
		t.Skip("set ORB_ONELINE_SHOT_DIR to draw the one-line sidebar")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ms := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	ms2 := machines(2)
	ms2[1].Name, ms2[2].Name = "MacBook Pro", "Baudouin's studio workstation upstairs"
	mac, studio := ms2[1].ID, ms2[2].ID
	entries := []Entry{
		{Key: "t:" + self + "|w", Title: "Build the release", Machine: self, Modified: ms(time.Minute), State: "working", Live: true, Since: ms(2*time.Minute + 14*time.Second), Detail: "running go test ./limiter/..."},
		{Key: "t:" + self + "|a", Title: "Migrate the invoices table", Machine: self, Modified: ms(3 * time.Minute), State: "asking", Asks: true, Detail: "Which database should I migrate first?"},
		{Key: "t:" + self + "|u", Title: "Summarize the limiter change", Machine: self, Modified: ms(8 * time.Minute), Unread: 1, Deletable: true},
		{Key: "t:" + mac + "|p", Title: "Check the site build", Machine: mac, Where: "MacBook Pro", Modified: ms(12 * time.Minute), Unread: 2},
		{Key: "t:" + self + "|f", Title: "Deploy to staging", Machine: self, Modified: ms(25 * time.Minute), State: "failed", Detail: "401 · invalid api key", Deletable: true},
		{Key: "t:" + self + "|l", Title: "Make check.sh pass without touching the script, and keep the burst at sixty-four", Machine: self, Modified: ms(50 * time.Minute), Deletable: true},
		{Key: "t:" + studio + "|s", Title: "Render the onboarding video", Machine: studio, Where: "Baudouin's studio workstation upstairs", Modified: ms(3 * time.Hour)},
		{Key: "t:" + self + "|y", Title: "Sidebar date labels", Machine: self, Modified: ms(26 * time.Hour), Deletable: true},
		{Key: "t:" + self + "|r", Title: "Release notes for 0.36", Machine: self, Modified: ms(30 * time.Hour), Deletable: true},
		{Key: "t:" + self + "|t", Title: "Token bucket benchmark", Machine: self, Modified: ms(4 * 24 * time.Hour), Deletable: true},
		{Key: "t:" + self + "|k", Title: "Kanji stamps in dark", Machine: self, Modified: ms(12 * 24 * time.Hour), Deletable: true},
	}
	for _, dark := range []bool{false, true} {
		theme := map[bool]string{false: "light", true: "dark"}[dark]
		open := func(w float32) (*app, *ui.Tester, *Orb) {
			o := testOrb(State{Self: self, Up: true}, Home{Machines: ms2, Entries: entries, Older: 128}, nil)
			a := testApp(t, o)
			a.navMode, a.onboardDismissed = "sidebar", true
			tt := ui.NewTesterWith(a.view, w, 800, ui.TesterOptions{Now: now})
			tt.SetScale(2)
			tt.SetDark(dark)
			frames(tt, o)
			return a, tt, o
		}
		_, tt, o := open(1280)
		savePNG(t, filepath.Join(dir, "sidebar-"+theme+".png"), tt.Image())
		_ = tt.Hover("Sidebar date labels")
		frames(tt, o)
		savePNG(t, filepath.Join(dir, "sidebar-hover-"+theme+".png"), tt.Image())
		r, _ := tt.Find("Sidebar date labels")
		for _, n := range tt.AccessAll() {
			if n.Name == "Delete" && abs32(n.Bounds.Y+n.Bounds.H/2-r.Y-r.H/2) < 12 {
				tt.ClickAt(ui.Point{X: n.Bounds.X + n.Bounds.W/2, Y: n.Bounds.Y + n.Bounds.H/2})
			}
		}
		frames(tt, o)
		savePNG(t, filepath.Join(dir, "sidebar-delete-confirm-"+theme+".png"), tt.Image())
		_, tt, _ = open(640)
		savePNG(t, filepath.Join(dir, "sidebar-640-"+theme+".png"), tt.Image())
	}
}
