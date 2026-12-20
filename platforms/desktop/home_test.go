package main

import (
	"slices"
	"testing"
	"time"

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
	a.navMode = "sidebar"
	a.home = true
	a.onboardDismissed = true
	tt := ui.NewTester(a.view, float32(width), 850)
	frames(tt, o)
	return a, tt
}

// The new conversation's route: the device stop chooses where it starts, the folder stop opens
// the explorer, and the route names what it chose.
func TestHomeTargetAndClear(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width int
	}{{"plain", 980}, {"carousel", 1560}} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := homeTester(t, tc.width)
			peer := a.o.home.Machines[1].ID
			if err := tt.Click("device"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.picker == nil || a.picker.title != "start on" {
				t.Fatalf("device stop opened %+v", a.picker)
			}
			a.picker.pick("a folder on peer 0  ›")
			a.picker = nil
			tt.Frame()
			if a.exploring != peer {
				t.Fatalf("choosing a device's folder explored %q", a.exploring)
			}
			a.exploring = ""
			a.aimHome(peer, "/work/alpha")
			a.bump()
			frames(tt, a.o)
			if !tt.HasExactText("peer 0") || !tt.HasExactText("alpha") {
				t.Fatalf("route does not name the target: %q", tt.Texts())
			}
			if err := tt.Click("folder"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.exploring != peer {
				t.Fatalf("folder stop explored %q", a.exploring)
			}
			a.exploring = ""
			a.aimHome("", "")
			a.bump()
			frames(tt, a.o)
			if !tt.HasExactText("this computer") || tt.HasExactText("alpha") {
				t.Fatalf("clearing the target left %q", tt.Texts())
			}
		})
	}
}

func TestHomeClickAcrossRefresh(t *testing.T) {
	for _, label := range []string{"device", "folder", "Alpha thread", "Filter conversations  ·  " + keys("K") + " goes to any", "Overview, usage and settings"} {
		t.Run(label, func(t *testing.T) {
			a, tt := homeTester(t, 980)
			m := &a.o.home.Machines[1]
			r, ok := tt.Find(label)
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
			case "device":
				ok = a.picker != nil && a.picker.title == "start on"
			case "folder":
				ok = a.exploring == a.o.state.Self
			case "Alpha thread":
				ok = !a.home || a.opening != ""
			case "Overview, usage and settings":
				// The grid button's menu, chosen from after the refresh.
				ok = slices.Contains(tt.Menu(), "Overview")
				if ok {
					if err := tt.ChooseMenuItem("Usage"); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					ok = a.usageOpen
				}
			default:
				ok = a.sbFiltering
			}
			if !ok {
				t.Fatalf("live update swallowed click on %q", label)
			}
		})
	}
}

// The keys of a new conversation: ⇥ moves between the route's stops, ⏎ on an empty composer
// opens the stop it is on; the sidebar says what waits on you.
func TestHomeKeyboardAndScope(t *testing.T) {
	a, tt := homeTester(t, 980)
	a.o.state.Tabs = append(a.o.state.Tabs, Tab{ID: "waiting", Title: "Release", Peer: self, Ask: &Ask{Title: "Run the checks?"}}, Tab{ID: "update", Title: "Review changes", Peer: self, Unread: 2})
	a.o.onUpdate()
	tt.Frame()
	if !tt.HasText("Run the checks?") {
		t.Fatalf("missing the question waiting: %q", tt.Texts())
	}
	if err := tt.Focus("Start a conversation, or / for commands"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if a.routeStop != 1 {
		t.Fatalf("⇥ moved to stop %d", a.routeStop)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.exploring != a.o.state.Self {
		t.Fatalf("⏎ on the folder stop explored %q", a.exploring)
	}
	a.exploring = ""
	a.bump()
	tt.Advance(300 * time.Millisecond) // a new row of the sidebar fades in
	if err := tt.Click("Review changes"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.tab != "update" {
		t.Fatalf("selected %q, want the unread conversation", a.tab)
	}
}

func TestHomeSendUsesSelectedFolder(t *testing.T) {
	a, tt := homeTester(t, 980)
	sent := wireCapture(t, a.o, nil)
	if err := tt.Click("device"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.picker.pick("a folder on peer 0  ›")
	a.picker, a.exploring = nil, ""
	peer := a.o.home.Machines[1].ID
	a.aimHome(peer, "/work/alpha")
	tt.Frame()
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

// A device's menu, from the sidebar's foot: hiding it takes its conversations out of the
// sidebar until it is shown again.
func TestHomeHideAndRestorePeer(t *testing.T) {
	a, tt := homeTester(t, 980)
	peer := a.o.home.Machines[1].ID
	menu := func(path ...string) {
		t.Helper()
		if err := tt.Click("Devices"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(path...); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	menu("peer 0", "Target for new sessions")
	if a.target[0] != peer {
		t.Fatal("the device menu did not target it")
	}
	menu("peer 0", "Hide peer")
	if !a.hiddenPeers[peer] || a.target != [2]string{} || tt.HasExactText("Alpha thread") {
		t.Fatal("hidden peer still listed or targeted")
	}
	menu("peer 0 · hidden", "Unhide peer")
	if a.hiddenPeers[peer] || !tt.HasExactText("Alpha thread") {
		t.Fatal("peer was not restored")
	}
}
