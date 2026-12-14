package main

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSubmitInSplit(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		width                    float32
		down, remote, stateFirst bool
		move                     string
	}{
		{"right", 980, false, false, false, ""},
		{"bottom remote", 1440, true, true, true, ""},
		{"other pane", 1440, false, false, true, "pane"},
		{"other workspace", 980, true, true, false, "workspace"},
		{"closed pane", 1440, false, false, true, "close"},
		{"refused", 980, false, true, false, "fail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := carouselTestFixture(t)
			o := a.o
			a.onboardDismissed = true
			requests := make(chan map[string]any, 1)
			reply := make(chan struct{})
			defer close(reply)
			fakeView(t, o, func(in map[string]any) (any, error) {
				if in["do"] != "start" && in["do"] != "send" {
					return nil, nil
				}
				requests <- in
				<-reply
				if tc.move == "fail" {
					return nil, errors.New("offline")
				}
				return map[string]string{"tab": "new"}, nil
			})
			if tc.remote {
				a.aimHome("remote", "/project")
			}
			tt := ui.NewTester(a.view, tc.width, 860)
			frames(tt, o)
			first, ws := a.active, a.workspaces[a.activeWS]
			mod := cmd
			if tc.down {
				mod |= ui.Shift
			}
			tt.Key(mod, ui.KeyD)
			frames(tt, o)
			x := a.active
			if x == first || x.tab != "" || ws.root.below != tc.down {
				t.Fatal("missing new pane")
			}
			tt.Type("hello split")
			tt.Key(0, ui.KeyEnter)
			until(t, tt, o, "message submitted from empty split", func() bool { return len(requests) > 0 })
			in := <-requests
			if in["text"] != "hello split" || tc.remote && (in["do"] != "start" || in["machine"] != "remote" || in["cwd"] != "/project") || !tc.remote && (in["do"] != "send" || in["tab"] != "") {
				t.Fatalf("wrong destination: %v", in)
			}
			switch tc.move {
			case "pane":
				tt.Type("next draft")
				tt.Key(0, ui.KeyEnter)
				a.cycle(-1)
			case "workspace":
				a.selectWorkspace(0, true)
			case "close":
				a.unsplit(x)
			}
			a.bump()
			frames(tt, o)
			stay := a.active
			list := func() {
				peer := self
				if tc.remote {
					peer = "remote"
				}
				o.state.Tabs = append(o.state.Tabs, Tab{ID: "new", Title: "New result", Loaded: true, Peer: peer})
				o.onUpdate()
				tt.Frame()
			}
			if tc.stateFirst {
				list()
				if n := len(a.workspaces); n != 3 && tc.move != "close" {
					t.Errorf("state before reply flashed a fourth tab: %d", n)
				}
			}
			reply <- struct{}{}
			until(t, tt, o, "split reply", func() bool { return x.starting == "" })
			if tc.move == "fail" {
				if a.active != x || x.tab != "" || len(a.workspaces) != 3 || a.notice != "offline" || x.draft.Peek() != "hello split" {
					t.Fatalf("failed send lost draft or pane: %q", tt.Texts())
				}
				tt.Key(0, ui.KeyEnter)
				until(t, tt, o, "retry", func() bool { return len(requests) > 0 })
				if retry := <-requests; retry["text"] != in["text"] {
					t.Fatalf("retry: %v", retry)
				}
				return
			}
			if !tc.stateFirst {
				list()
			}
			frames(tt, o)
			if a.active != stay || first.tab != "ws-center" {
				t.Fatalf("reply stole focus or overwrote original: active %q, original %q", a.tab, first.tab)
			}
			if tc.move == "close" {
				if i, _ := a.workspaceOf("new"); i < 0 || len(a.workspaces) != 4 {
					t.Fatal("lost conversation after closing pane")
				}
				return
			}
			if i, pane := a.workspaceOf("new"); i != 1 || pane != x || len(a.workspaces) != 3 || ws.root.a != first || ws.root.b != x {
				t.Fatalf("reply escaped split: ws=%d count=%d layout=%v", i, len(a.workspaces), layoutOf(a))
			}
			if tc.move == "pane" && (a.drafts["new"] != "next draft" || len(requests) > 0) {
				t.Fatalf("follow-up sent outside the split or lost: %v", a.drafts)
			}
			if tc.move == "" {
				tt.Type("next message")
				if a.drafts["new"] != "next message" {
					t.Fatalf("new pane lost keyboard focus: %v", a.drafts)
				}
			}
		})
	}
}
