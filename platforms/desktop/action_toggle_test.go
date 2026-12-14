package main

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestActionTogglesWhileReadingHistory(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			tab := Tab{ID: "work", Peer: self, Title: "History", Loaded: true, Busy: stream, Streaming: stream}
			var rows []Row
			for i := range 80 {
				n := fmt.Sprint(i)
				rows = append(rows, Row{Key: "q" + n, Kind: "you", Text: "Change " + n}, Row{Key: "run:" + n, Kind: "run", What: "Group " + n, Failed: 1, Actions: []Action{
					{Key: n, Verb: "bash", Target: "test " + n, Failed: true, Result: "exit 1"},
					{Key: "e" + n, Verb: "edit", Target: "file" + n + ".go", Result: "+12 -4"},
					{Key: "r" + n, Verb: "read", Target: "result" + n + ".go"},
				}})
			}
			o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{}, map[string][]Row{tab.ID: rows})
			fakeView(t, o, func(in map[string]any) (any, error) {
				if in["do"] == "detail" {
					return map[string]string{"diff": "+updated"}, nil
				}
				return nil, nil
			})
			a := testApp(t, o)
			a.show(tab.ID)
			tt := ui.NewTester(a.view, 1440, 840)
			frames(tt, o)
			s := a.chatScrollFor(tab.ID)
			for range 12 {
				tt.Wheel(ui.Point{X: 720, Y: 320}, 0, -160, true, 0)
			}
			frames(tt, o)
			if s.Y() < 300 || s.MaxY()-s.Y() < 500 {
				t.Fatalf("not reading history: %v/%v", s.Y(), s.MaxY())
			}
			var n string
			for i := 10; i < 80; i++ {
				if r, ok := tt.Find(fmt.Sprintf("Group %d", i)); ok && r.Y > 130 && r.Y < 345 && tt.HasExactText(fmt.Sprintf("Group %d", i)) {
					n = fmt.Sprint(i)
					break
				}
			}
			if n == "" {
				t.Fatalf("no visible group %q", tt.Texts())
			}
			group, edit := "Group "+n, "file"+n+".go"
			click := func(label string) {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("lost %s: %q", label, tt.Texts())
				}
				point := ui.Point{X: r.X - 85, Y: r.Center().Y}
				tt.Press(point, 0)
				if stream {
					o.rows[tab.ID] = append(o.rows[tab.ID], Row{Kind: "note", Key: fmt.Sprint(len(o.rows[tab.ID])), Text: "continued"})
					rev := o.rowRevision(tab.ID)
					rev.Set(rev.Peek() + 1)
					tt.Frame()
				}
				tt.Release(point)
				frames(tt, o)
				if after, ok := tt.Find(label); !ok || after.Y != r.Y {
					t.Fatalf("%s moved from %v to %v (scroll %v/%v)", label, r, after, s.Y(), s.MaxY())
				}
			}
			for range 2 {
				click(group)
				if !tt.HasExactText(edit) {
					t.Fatalf("%s did not open", group)
				}
				head, _ := tt.Find(group)
				for _, label := range []string{"test " + n, edit, "result" + n + ".go"} {
					child, ok := tt.Find(label)
					if !ok || child.X != head.X+16 {
						t.Fatalf("inconsistent indent %s: %v vs %v", label, child, head)
					}
				}
				click(edit)
				until(t, tt, o, "open edit", func() bool { return tt.HasExactText("+updated") })
				click(edit)
				if tt.HasExactText("+updated") {
					t.Fatal("edit stayed open")
				}
				click(group)
				if tt.HasExactText(edit) {
					t.Fatal("group stayed open")
				}
			}
		})
	}
}

func TestActionDuringSameTurnPatch(t *testing.T) {
	tab := Tab{ID: "work", Peer: self, Title: "Changes", Loaded: true, Busy: true}
	r := Row{Key: "run:one", Kind: "run", What: "1 command", Live: true, Actions: []Action{{Key: "one", Verb: "bash", Target: "go test", Live: true}}}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{}, map[string][]Row{tab.ID: {r}})
	started := make(chan struct{}, 2)
	reply := make(chan string)
	defer close(reply)
	fakeView(t, o, func(in map[string]any) (any, error) {
		if in["do"] != "detail" {
			return nil, nil
		}
		started <- struct{}{}
		return map[string]string{"output": <-reply}, nil
	})
	a := testApp(t, o)
	a.show(tab.ID)
	tt := ui.NewTester(a.view, 980, 810)
	frames(tt, o)
	press := func(label string) ui.Point {
		t.Helper()
		b, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %s: %v", label, tt.Texts())
		}
		pt := ui.Point{X: b.X - 85, Y: b.Center().Y}
		tt.Press(pt, 0)
		return pt
	}
	patch := func() {
		raw, err := json.Marshal(map[string]any{"t": "rows", "tab": tab.ID, "rows": []Row{r}})
		if err != nil {
			t.Fatal(err)
		}
		o.heard(raw)
		drain(o)
		tt.Frame()
	}
	pt := press("go test")
	r.Actions = append(r.Actions, Action{Key: "two", Verb: "write", Target: "output.go"})
	r.What = "1 command · 1 edit"
	patch()
	tt.Release(pt)
	frames(tt, o)
	until(t, tt, o, "first detail request", func() bool { return len(started) == 1 })
	if !tt.HasExactText("output.go") {
		t.Fatal("second action hid the open command")
	}
	pt = press("go test")
	r.Actions[0].Live = false
	r.Live = false
	r.Actions[0].Result = "ok"
	patch()
	tt.Release(pt)
	frames(tt, o)
	if a.expanded["work\x00one"] {
		t.Fatal("command did not close while completing")
	}
	reply <- "partial"
	until(t, tt, o, "late reply", func() bool { return tt.HasExactText("output.go") && a.details["work\x00one"].Peek() != nil })
	if tt.HasExactText("partial") {
		t.Fatal("late reply reopened command")
	}
	tt.Release(press("go test"))
	frames(tt, o)
	until(t, tt, o, "completed detail request", func() bool { return len(started) == 2 })
	reply <- "finished"
	until(t, tt, o, "finished output", func() bool { return tt.HasExactText("finished") })
	tt.Release(press(r.What))
	frames(tt, o)
	if tt.HasExactText("go test") {
		t.Fatal("parent did not close")
	}
	tt.Release(press(r.What))
	frames(tt, o)
	if !tt.HasExactText("finished") {
		t.Fatal("parent forgot an open child")
	}
}

func TestActionTogglesStayIndependent(t *testing.T) {
	tab := Tab{ID: "work", Title: "Actions", Peer: self, Loaded: true}
	rows := []Row{{Key: "run:read", Kind: "run", What: "1 read · 1 command", Actions: []Action{
		{Key: "read", Verb: "read", Target: "file.go"}, {Key: "cmd", Verb: "bash", Target: "go test", Live: true},
	}}, {Key: "run:next", Kind: "run", Actions: []Action{{Key: "next", Verb: "read", Target: "other.go"}}}}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{}, map[string][]Row{tab.ID: rows})
	fakeView(t, o, func(in map[string]any) (any, error) {
		if in["do"] == "detail" {
			return map[string]string{"output": "result for " + in["key"].(string)}, nil
		}
		return nil, nil
	})
	a := testApp(t, o)
	a.show(tab.ID)
	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, o)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v, %q", label, err, tt.Texts())
		}
		frames(tt, o)
	}
	group := rows[0].What
	click(group)
	if !tt.HasExactText("file.go") || tt.HasExactText("…") {
		t.Fatalf("group opened a child: %q", tt.Texts())
	}
	for _, pair := range [][2]string{{"file.go", "read"}, {"go test", "cmd"}, {"other.go", "next"}} {
		label, key := pair[0], pair[1]
		out := "result for " + key
		click(label)
		until(t, tt, o, "detail "+key, func() bool { d := a.details[tab.ID+"\x00"+key]; return d != nil && d.Peek() != nil })
		frames(tt, o)
		if !tt.HasExactText(out) {
			t.Fatalf("detail did not render on arrival: %q", tt.Texts())
		}
		click(label)
		if tt.HasExactText(out) || !tt.HasExactText("file.go") {
			t.Fatalf("closing %s changed its parent or stayed open: %q", label, tt.Texts())
		}
	}
	click(group)
	if tt.HasExactText("file.go") || !tt.HasExactText("other.go") {
		t.Fatalf("collapse affected the wrong group: %q", tt.Texts())
	}
	click(group)
	if !tt.HasExactText("file.go") {
		t.Fatal("could not reopen group")
	}
}
