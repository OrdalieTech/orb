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
	if procs[2].Kind != "tool" || procs[2].Verb != "bash" {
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
