package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func homeTester(t *testing.T, width int) (*app, *ui.Tester) {
	t.Helper()
	ms := machines(2)
	ms[1].Folders = []Folder{{CWD: "/work/alpha", Threads: 2}, {CWD: "/work/beta", Threads: 1}}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "live", Title: "Open conversation", Peer: self, Loaded: true}}}, Home{Machines: ms, Entries: []Entry{
		{Key: "one", Machine: ms[1].ID, CWD: "/work/alpha", Title: "Alpha thread"},
		{Key: "two", Machine: ms[1].ID, CWD: "/work/beta", Title: "Beta thread"},
	}}, nil)
	a := testApp(t, o)
	a.home = true
	a.onboardDismissed = true
	tt := ui.NewTester(a.view, float32(width), 850)
	frames(tt, o)
	return a, tt
}

func TestHomeTargetAndClear(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width int
	}{{"plain", 980}, {"carousel", 1560}} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := homeTester(t, tc.width)
			peer := a.o.home.Machines[1].ID
			click := func(label, machine, cwd string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if a.target != [2]string{machine, cwd} {
					t.Fatalf("clicked %q: target %q, want %q %q", label, a.target, machine, cwd)
				}
			}
			click("peer 0", peer, "")
			click("alpha", peer, "/work/alpha")
			if !tt.HasExactText("Alpha thread") || tt.HasExactText("Beta thread") {
				t.Fatalf("filtered threads: %q", tt.Texts())
			}
			click("alpha", peer, "")
			click("beta", peer, "/work/beta")
			click("all", peer, "")
			click("peer 0", "", "")
			if !tt.HasExactText("Open conversation") {
				t.Fatal("clearing the peer did not restore local threads")
			}
		})
	}
}

func TestHomeClickAcrossRefresh(t *testing.T) {
	for _, label := range []string{"peer 0", "alpha", "+ pair device", "Open conversation", "settings", "all threads"} {
		t.Run(label, func(t *testing.T) {
			a, tt := homeTester(t, 980)
			m := &a.o.home.Machines[1]
			if label == "alpha" {
				a.start(m.ID, "")
				a.bump()
				frames(tt, a.o)
			}
			r, ok := tt.Find(label)
			if label == "Open conversation" {
				// The top bar also shows the title. Hit the Home row via its status.
				r, ok = tt.Find("live")
			}
			if !ok {
				t.Fatalf("missing %q: %q", label, tt.Texts())
			}
			tt.Press(r.Center(), 0)
			m.Running[0].Busy = !m.Running[0].Busy
			m.Folders[0].Threads++
			a.o.state.Tabs[0].Busy = true
			a.o.onUpdate()
			tt.Frame()
			tt.Release(r.Center())
			tt.Frame()
			switch label {
			case "peer 0":
				ok = a.target[0] == m.ID && !tt.HasExactText("orb")
			case "alpha":
				ok = a.target == [2]string{m.ID, "/work/alpha"}
			case "+ pair device":
				ok = a.picker != nil && a.picker.title == "pair device"
			case "Open conversation":
				ok = a.tab == "live" && !a.home
			case "settings":
				ok = a.settingsOpen()
			case "all threads":
				ok = a.palette
			}
			if !ok {
				t.Fatalf("live update swallowed click on %q", label)
			}
		})
	}
}

func TestHomeKeyboardAndScope(t *testing.T) {
	a, tt := homeTester(t, 980)
	a.o.state.Tabs = append(a.o.state.Tabs, Tab{ID: "waiting", Title: "Release", Peer: self, Ask: &Ask{Title: "Run the checks?"}}, Tab{ID: "update", Title: "Review changes", Peer: self, Unread: 2})
	a.o.onUpdate()
	tt.Frame()
	if !tt.HasText("Run the checks?") || !tt.HasText("2 unread") {
		t.Fatalf("missing context: %q", tt.Texts())
	}
	if err := tt.Focus("peer 0"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if err := tt.Focus("alpha"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyEnter)
	if a.target[1] != "/work/beta" {
		t.Fatalf("keyboard folder target: %q", a.target)
	}
	if err := tt.Click("‹ All devices"); err != nil {
		t.Fatal(err)
	}
	if a.target != [2]string{} {
		t.Fatalf("scope not cleared %q", a.target)
	}
	if err := tt.Focus("Run the checks?"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if a.tab != "update" {
		t.Fatalf("selected %q, want the unread conversation", a.tab)
	}
}

func TestHomeSendUsesSelectedFolder(t *testing.T) {
	a, tt := homeTester(t, 980)
	sent := wireCapture(t, a.o, nil)
	for _, label := range []string{"peer 0", "alpha"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	peer := a.o.home.Machines[1].ID
	if a.promptMachine(nil) != peer {
		t.Fatal("paste and send target different machines")
	}
	a.send(nil, "from Home")
	if !sent(func(m map[string]any) bool {
		return m["do"] == "start" && m["machine"] == peer && m["cwd"] == "/work/alpha" && m["text"] == "from Home"
	}) {
		t.Fatal("missing remote folder start")
	}
	a.aimHome(self, "")
	a.send(nil, "local")
	if !sent(func(m map[string]any) bool { return m["do"] == "send" && m["text"] == "local" }) {
		t.Fatal("selecting this machine should use local send")
	}
}

func TestHomeAttachmentsStayOnTheirMachine(t *testing.T) {
	a, _ := homeTester(t, 980)
	peer := a.o.home.Machines[1].ID
	a.aimHome(peer, "")
	a.attachments = map[string][]pendingAttachment{"": {{id: "one", path: "/work/report"}, {id: "two", uploading: true}}}
	a.aimHome(peer, "/work/alpha")
	if len(a.attachments[""]) != 2 {
		t.Fatal("same-machine folder change lost files")
	}
	a.aimHome("", "")
	a.finishAttachment("", "two", "/work/later")
	if len(a.attachments[""]) != 0 || a.composeMessage("", "hello") != "hello" {
		t.Fatal("peer paths crossed machines")
	}
}

func TestHomeHideAndRestorePeer(t *testing.T) {
	a, tt := homeTester(t, 980)
	peer := a.o.home.Machines[1].ID
	menu := func(action string) {
		t.Helper()
		if err := tt.RightClick("peer 0"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(action); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	menu("Target for new sessions")
	menu("Hide peer")
	if !a.hiddenPeers[peer] || a.target != [2]string{} || tt.HasExactText("peer 0") {
		t.Fatal("hidden peer still visible or targeted")
	}
	if err := tt.Click("1 hidden · show"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu("Unhide peer")
	if a.hiddenPeers[peer] || !tt.HasExactText("peer 0") {
		t.Fatal("peer was not restored")
	}
}
