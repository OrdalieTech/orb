package view

import (
	"encoding/json"
	"testing"
)

func TestExtractActivityProcessesDecomposesParallelSubagentsAndJobs(t *testing.T) {
	wire := []activityWireRecord{
		{ID: "ns1/child", Source: "Orb", Kind: "agent", Title: "scout · inspect Ghostty", Detail: "read src/apprt/action.zig", State: "running"},
		{ID: "ns2/child", Source: "Orb", Kind: "agent", Title: "scout · audit Orb chrome", Detail: "grep chat.go", State: "queued"},
		{ID: "ns3/job1", Source: "Orb", Kind: "process", Title: "go test ./...", Detail: "running tests", State: "running"},
		{ID: "ns4/done", Source: "Orb", Kind: "agent", Title: "worker · old", State: "completed"},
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
	if len(procs) != 3 {
		t.Fatalf("len(procs) = %d (%+v), want 3 live decomposed processes", len(procs), procs)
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
	got := (ClientPrefs{}).Merge(ClientPrefsPatch{
		Theme:        &theme,
		FontScale:    &scale,
		UnfocusedDim: &dim,
		HiddenPeers:  &peers,
	})
	if got.Theme != "dark" || got.FontScale != 1.6 || *got.UnfocusedDim != 0.50 || len(got.HiddenPeers) != 2 {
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
