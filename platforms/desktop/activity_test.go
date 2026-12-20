package main

import "testing"

func TestPeerActivityLabel(t *testing.T) {
	tests := []struct {
		name        string
		running     []Running
		wantText    string
		wantWorking int
	}{
		{
			name:        "none running",
			running:     nil,
			wantText:    "0 open",
			wantWorking: 0,
		},
		{
			name: "idle open only",
			running: []Running{
				{Instance: "a", Busy: false},
				{Instance: "b", Busy: false},
			},
			wantText:    "2 open",
			wantWorking: 0,
		},
		{
			name: "one working",
			running: []Running{
				{Instance: "a", Busy: true},
			},
			wantText:    "1 working",
			wantWorking: 1,
		},
		{
			name: "two working and one open",
			running: []Running{
				{Instance: "a", Busy: true},
				{Instance: "b", Busy: false},
				{Instance: "c", Busy: true},
			},
			wantText:    "2 working · 1 open",
			wantWorking: 2,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotText, gotWorking := peerActivityLabel(tc.running)
			if gotText != tc.wantText || gotWorking != tc.wantWorking {
				t.Fatalf("peerActivityLabel() = (%q, %d), want (%q, %d)", gotText, gotWorking, tc.wantText, tc.wantWorking)
			}
		})
	}
}

func TestTabBusyLabel(t *testing.T) {
	tests := []struct {
		name string
		tab  Tab
		rows []Row
		want string
	}{
		{
			name: "idle tab",
			tab:  Tab{Busy: false, Status: "thinking"},
			rows: []Row{{Kind: "run", Live: true, Actions: []Action{{Verb: "bash", Did: "ran", Live: true}}}},
			want: "",
		},
		{
			name: "busy with no rows",
			tab:  Tab{Busy: true},
			rows: nil,
			want: "working",
		},
		{
			name: "busy with live action",
			tab:  Tab{Busy: true, Status: "running turn"},
			rows: []Row{
				{
					Kind: "run",
					Live: true,
					Actions: []Action{
						{Verb: "read", Did: "read", Live: false},
						{Verb: "bash", Did: "ran", Live: true},
					},
				},
			},
			want: "ran · running",
		},
		{
			name: "busy with live run row now text",
			tab:  Tab{Busy: true},
			rows: []Row{
				{Kind: "run", Live: true, Now: "editing theme.go", Say: spoken("3 edits")},
			},
			want: "editing theme.go",
		},
		{
			name: "busy with live run row what text",
			tab:  Tab{Busy: true},
			rows: []Row{
				{Kind: "run", Live: true, Say: spoken("reading files")},
			},
			want: "reading files",
		},
		{
			name: "busy with status text",
			tab:  Tab{Busy: true, Status: "compacting context"},
			rows: []Row{{Kind: "md", Live: false}},
			want: "compacting context",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tabBusyLabel(tc.tab, tc.rows); got != tc.want {
				t.Fatalf("tabBusyLabel() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCollectTabActivity(t *testing.T) {
	t.Run("nil or idle tab is empty", func(t *testing.T) {
		if snap := collectTabActivity(nil, nil); !snap.empty() {
			t.Fatalf("expected empty snapshot for nil tab, got %+v", snap)
		}
		tab := &Tab{ID: "t1", Title: "idle", Busy: false}
		rows := []Row{
			{Kind: "run", Live: true, Actions: []Action{{Key: "a1", Verb: "bash", Did: "ran", Target: "go test", Live: true}}},
		}
		snap := collectTabActivity(tab, rows)
		if !snap.empty() {
			t.Fatalf("expected empty snapshot for idle tab, got %+v", snap)
		}
		if got := tabActivitySummary(snap); got != "" {
			t.Fatalf("tabActivitySummary(empty) = %q, want empty", got)
		}
	})

	t.Run("busy main thread with no live tools/subagents/input is empty", func(t *testing.T) {
		tab := &Tab{ID: "t-think", Title: "planning", Busy: true, Streaming: true, Status: "thinking…"}
		rows := []Row{
			{Kind: "run", Live: true, Now: "thinking…", Actions: []Action{{Key: "a1", Verb: "read", Did: "read", Target: "main.go", Live: false}}},
		}
		snap := collectTabActivity(tab, rows)
		if !snap.empty() {
			t.Fatalf("expected empty snapshot when no child process is live, got %+v", snap)
		}
		if got := tabActivitySummary(snap); got != "" {
			t.Fatalf("tabActivitySummary() = %q, want empty", got)
		}
	})

	t.Run("captures live tools and live subagents on the active tab only", func(t *testing.T) {
		tab := &Tab{ID: "t-tools", Title: "tests", Busy: true}
		rows := []Row{
			{
				Kind: "run",
				Live: true,
				Actions: []Action{
					{Key: "a1", Verb: "read", Did: "read", Target: "main.go", Live: false},
					{Key: "a2", Verb: "bash", Did: "ran", Target: "go test ./...", Live: true},
				},
			},
			{
				Kind: "peer",
				Key:  "p1",
				Exchange: &Exchange{
					Scope:  "subagent",
					Who:    "scout",
					Text:   "inspecting activity_bar.go",
					Steps:  "reading model.go\ngrep ui.Row",
					Status: "working",
					Live:   true,
				},
			},
		}

		snap := collectTabActivity(tab, rows)
		if snap.empty() {
			t.Fatal("expected non-empty snapshot")
		}
		if snap.Input != nil {
			t.Fatalf("expected nil Input, got %+v", snap.Input)
		}
		if len(snap.Processes) != 2 {
			t.Fatalf("len(Processes) = %d, want 2", len(snap.Processes))
		}
		if snap.Processes[0].Verb != "ran" || snap.Processes[0].Target != "go test ./..." || snap.Processes[0].Kind != "action" {
			t.Fatalf("unexpected first process: %+v", snap.Processes[0])
		}
		if snap.Processes[1].Verb != "scout" || snap.Processes[1].Target != "inspecting activity_bar.go" || snap.Processes[1].Detail != "reading model.go" || snap.Processes[1].Kind != "subagent" {
			t.Fatalf("unexpected subagent process: %+v", snap.Processes[1])
		}

		wantSummary := "ran · scout"
		if got := tabActivitySummary(snap); got != wantSummary {
			t.Fatalf("tabActivitySummary() = %q, want %q", got, wantSummary)
		}
	})

	t.Run("captures pending input on active tab", func(t *testing.T) {
		tab := &Tab{
			ID:    "t-ask",
			Title: "deploy",
			Ask:   &Ask{ID: "a1", Title: "Approve production push?"},
		}
		snap := collectTabActivity(tab, nil)
		if snap.empty() || snap.Input == nil {
			t.Fatalf("expected input in snapshot, got %+v", snap)
		}
		if snap.Input.Prompt != "Approve production push?" {
			t.Fatalf("Input.Prompt = %q, want %q", snap.Input.Prompt, "Approve production push?")
		}
		if got := tabActivitySummary(snap); got != "input · Approve production push?" {
			t.Fatalf("tabActivitySummary() = %q, want %q", got, "input · Approve production push?")
		}
	})
}
