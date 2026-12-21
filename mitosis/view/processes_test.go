package view

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/OrdalieTech/orb/mitosis"
)

func TestExtractActivityProcessesDecomposesParallelSubagentsAndJobs(t *testing.T) {
	wire := []activityWireRecord{
		{ID: "ns1/child", Source: "Orb", Kind: "agent", Title: "scout · inspect Ghostty", Detail: "read src/apprt/action.zig", State: "running"},
		{ID: "ns2/child", Source: "Orb", Kind: "agent", Title: "scout · audit Orb chrome", Detail: "grep chat.go", State: "queued"},
		{ID: "ns3/job1", Source: "Orb", Kind: "process", Title: "go test ./...", Detail: "running tests", State: "running"},
		{ID: "ns4/done", Source: "Orb", Kind: "agent", Title: "worker · old", State: "completed"},
		{ID: "ns5/gone", Source: "Orb", Kind: "agent", Title: "worker · cancelled", State: "cancelled"},
	}
	b, _ := json.Marshal(wire)
	slots := []Slot{
		{Key: "widget:activity", Lines: []string{activitySlotPrefix + string(b)}},
		{Key: "widget:tasks", Lines: []string{"1. build"}},
	}
	procs, kept := extractActivityProcesses(slots)
	if len(kept) != 1 || kept[0].Key != "widget:tasks" {
		t.Fatalf("kept slots = %+v, want only widget:tasks", kept)
	}
	if len(procs) != 4 {
		t.Fatalf("len(procs) = %d (%+v), want 4 decomposed processes (including completed sibling)", len(procs), procs)
	}
	if procs[0].Kind != "subagent" || procs[0].Verb != "scout" || procs[0].Target != "inspect Ghostty" || procs[0].Detail != "read src/apprt/action.zig" {
		t.Fatalf("procs[0] = %+v", procs[0])
	}
	if procs[1].Kind != "subagent" || procs[1].Verb != "scout" || procs[1].State != "queued" {
		t.Fatalf("procs[1] = %+v", procs[1])
	}
	if procs[2].Kind != "job" || procs[2].Target != "go test ./..." {
		t.Fatalf("procs[2] = %+v", procs[2])
	}
	if procs[3].Kind != "subagent" || procs[3].Verb != "worker" || procs[3].State != "completed" {
		t.Fatalf("procs[3] = %+v", procs[3])
	}
}

func TestBuildTabProcessesFallbackDecomposesParallelSubagents(t *testing.T) {
	tr := &transcript{}
	tr.items = append(tr.items, &item{
		key:     "k1",
		kind:    "t",
		rawName: "subagent",
		rawArgs: map[string]any{
			"mode": "parallel",
			"tasks": []any{
				map[string]any{"agent": "scout", "task": "Inspect Ghostty"},
				map[string]any{"agent": "scout", "task": "Audit Orb"},
			},
		},
		rawResult: "[1] read src/config/Config.zig\n[2] grep strip",
		live:      true,
	}, &item{
		key:     "k2",
		kind:    "t",
		rawName: "bash",
		verb:    "bash",
		target:  "make test",
		live:    true,
	})

	procs := buildTabProcesses(nil, tr)
	if len(procs) != 3 {
		t.Fatalf("fallback procs = %+v, want 3 (2 individual scouts + 1 bash)", procs)
	}
	if procs[0].Verb != "scout" || procs[0].Target != "Inspect Ghostty" || procs[0].Detail != "read src/config/Config.zig" {
		t.Fatalf("procs[0] = %+v", procs[0])
	}
	if procs[1].Verb != "scout" || procs[1].Target != "Audit Orb" || procs[1].Detail != "grep strip" {
		t.Fatalf("procs[1] = %+v", procs[1])
	}
	if procs[2].Kind != "tool" || procs[2].Verb != "running" {
		t.Fatalf("procs[2] = %+v", procs[2])
	}

	// When activityProcs already carries subagents, parent subagent tool is NOT duplicated.
	withAct := buildTabProcesses([]Process{{ID: "act:1", Kind: "subagent", Verb: "scout", Target: "Inspect Ghostty", State: "running"}}, tr)
	if len(withAct) != 2 {
		t.Fatalf("with activity subagent, len = %d (%+v), want 2 (1 subagent + 1 bash)", len(withAct), withAct)
	}
}

func TestClientPrefsMergeAndNormalize(t *testing.T) {
	dim := 0.2 // too low, must clamp to 0.50
	scale := 3.0
	theme := "dark"
	peers := []string{"p1", "p2", "p1"}
	nav := "sidebar"
	side := "right"
	sw := 999
	recent := false
	got := (ClientPrefs{}).Merge(ClientPrefsPatch{
		Theme:         &theme,
		FontScale:     &scale,
		UnfocusedDim:  &dim,
		HiddenPeers:   &peers,
		NavMode:       &nav,
		SidebarSide:   &side,
		SidebarWidth:  &sw,
		SidebarRecent: &recent,
	})
	if got.Theme != "dark" || got.FontScale != 1.6 || *got.UnfocusedDim != 0.50 || len(got.HiddenPeers) != 2 ||
		got.NavMode != "sidebar" || got.SidebarSide != "right" || got.SidebarWidth != 360 || got.SidebarRecent == nil || *got.SidebarRecent {
		t.Fatalf("normalized prefs = %+v", got)
	}
}

func TestDefaultActionsCatalog(t *testing.T) {
	acts := DefaultActions()
	if len(acts) < 20 {
		t.Fatalf("expected full canonical action catalog, got %d", len(acts))
	}
	seen := map[string]bool{}
	for _, a := range acts {
		if a.ID == "" || a.Group == "" || a.Title == "" {
			t.Fatalf("incomplete action spec: %+v", a)
		}
		if seen[a.ID] {
			t.Fatalf("duplicate action ID: %s", a.ID)
		}
		seen[a.ID] = true
	}
}

func TestInviteWithBrowserPopulatesBrowserFields(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var gotState State
	done := make(chan struct{}, 1)
	app := New(ctx, Options{
		Call: func(_ context.Context, method string, _ any, result any) error {
			switch method {
			case "invite":
				inv := mitosis.Invitation{
					ID:      "inv-1",
					PeerID:  "orb:ed25519:testpeer",
					Locator: "tcp://127.0.0.1:4242",
					Expires: 1900000000,
				}
				return json.Unmarshal(mitosis.JSON(inv), result)
			case "browser":
				return json.Unmarshal(mitosis.JSON(map[string]string{
					"locator": "wss://mitosis.example.com/ws",
				}), result)
			default:
				return mitosis.Fail("unavailable")
			}
		},
		Emit: func(msg any) {
			b, _ := json.Marshal(msg)
			var env struct {
				T string `json:"t"`
			}
			_ = json.Unmarshal(b, &env)
			if env.T == "state" {
				var st State
				if json.Unmarshal(b, &st) == nil && st.Invitation != nil {
					gotState = st
					select {
					case done <- struct{}{}:
					default:
					}
				}
			}
		},
	})

	app.Do([]byte(`{"id":"1","do":"invite","browser":true}`))
	<-done

	inv := gotState.Invitation
	if inv == nil {
		t.Fatal("expected invitation in state")
	}
	if !strings.HasPrefix(inv.BrowserCode, "orb-mitosis:v1:") {
		t.Fatalf("BrowserCode = %q, want orb-mitosis:v1:...", inv.BrowserCode)
	}
	wantPrefix := BrowserJoinPage + "#join=orb-mitosis:v1:"
	if !strings.HasPrefix(inv.BrowserURL, wantPrefix) {
		t.Fatalf("BrowserURL = %q, want prefix %q", inv.BrowserURL, wantPrefix)
	}
	if !inv.BrowserRemote {
		t.Fatal("BrowserRemote = false, want true for wss:// locator")
	}
}

// A live tool says what it does now, in the present, and since when; a job carries its start.
func TestLiveProcessesSpeakInThePresentAndKeepTheirStart(t *testing.T) {
	tr := &transcript{}
	applied(tr,
		`{"type":"agent_start"}`,
		`{"type":"message_end","message":{"role":"user","content":"go","timestamp":1000}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"toolCall","id":"e","name":"edit","arguments":{"path":"a.go","oldText":"x","newText":"y"}},{"type":"toolCall","id":"b","name":"bash","arguments":{"command":"go test ./..."}}],"stopReason":"toolUse","timestamp":1100}}`,
		`{"type":"tool_execution_start","toolCallId":"e","toolName":"edit","args":{"path":"a.go"}}`,
		`{"type":"tool_execution_start","toolCallId":"b","toolName":"bash","args":{"command":"go test ./..."}}`,
	)
	wire, _ := json.Marshal([]activityWireRecord{{ID: "j", Source: "Orb", Kind: "process", Title: "Wait for CI", State: "running", Started: 4242}})
	jobs, _ := extractActivityProcesses([]Slot{{Key: "widget:activity", Lines: []string{activitySlotPrefix + string(wire)}}})
	procs := buildTabProcesses(jobs, tr)
	var verbs []string
	for _, p := range procs {
		verbs = append(verbs, p.Verb)
		if p.Kind == "tool" && p.Started == 0 {
			t.Fatalf("a started tool has no start: %+v", p)
		}
	}
	if strings.Join(verbs, ",") != "job,editing,running" {
		t.Fatalf("verbs %v, want job,editing,running", verbs)
	}
	if procs[0].Started != 4242 {
		t.Fatalf("the job lost its start: %+v", procs[0])
	}
}

// A run that answered while its background work goes on waits: it is not "working" any more.
func TestATabThatAnsweredWaitsOnItsBackgroundWork(t *testing.T) {
	a := &App{self: "me", o: Options{Name: "this computer"}}
	a.machines = []*machine{{id: "me", state: "connected"}}
	w := &tab{a: a, Tab: Tab{ID: "w", Peer: "me", Busy: true}, session: "w"}
	applied(&w.tr,
		`{"type":"agent_start"}`,
		`{"type":"message_end","message":{"role":"user","content":"watch CI","timestamp":1000}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"I'll tell you when it's green."}],"stopReason":"stop","timestamp":1200}}`,
	)
	a.tabs = []*tab{w}
	if a.state().Tabs[0].Waiting {
		t.Fatal("waiting with nothing in the background")
	}
	w.activityProcs = []Process{{ID: "act:j", Kind: "job", Verb: "job", Target: "Wait for CI", State: "running", Started: 1300}}
	if s := a.state(); !s.Tabs[0].Waiting {
		t.Fatalf("an answered run with a job under way does not wait: %+v", s.Tabs[0])
	}
	// Steps again: the run goes on, it works.
	applied(&w.tr,
		`{"type":"message_end","message":{"role":"user","content":"and deploy","timestamp":2000}}`,
	)
	if a.state().Tabs[0].Waiting {
		t.Fatal("a run under way again still waits")
	}
}

// A message sent during a run waits over the composer, not in the log, and goes once it lands.
func TestQueuedMessagesWaitOverTheComposerUntilTheyLand(t *testing.T) {
	tr := replayed(`{"role":"user","content":"go","timestamp":1000}`)
	tr.sent = append(tr.sent, "and the tests", "stop after this step")
	tr.waiting("and the tests", false)
	tr.waiting("stop after this step", true)
	if q := tr.queued(); len(q) != 2 || q[0].Text != "and the tests" || q[0].Steer || !q[1].Steer {
		t.Fatalf("queued: %+v", q)
	}
	rows, _ := tr.rows()
	for _, r := range rows {
		if r.Kind == "note" {
			t.Fatalf("a queued message shows as a note in the log: %+v", r)
		}
	}
	applied(&tr, `{"type":"message_end","message":{"role":"user","content":"stop after this step","timestamp":2000}}`)
	if q := tr.queued(); len(q) != 1 || q[0].Text != "and the tests" {
		t.Fatalf("after one landed: %+v", q)
	}
}
