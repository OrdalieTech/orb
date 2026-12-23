package main

import "testing"

func TestCollectTabActivity(t *testing.T) {
	t.Run("nil or idle tab is empty", func(t *testing.T) {
		if snap := collectTabActivity(nil, nil); len(snap) != 0 {
			t.Fatalf("expected empty snapshot for nil tab, got %+v", snap)
		}
		tab := &Tab{ID: "t1", Title: "idle", Busy: false}
		rows := []Row{
			{Kind: "run", Live: true, Actions: []Action{{Key: "a1", Verb: "bash", Did: "ran", Target: "go test", Live: true}}},
		}
		procs := collectTabActivity(tab, rows)
		if len(procs) != 0 {
			t.Fatalf("expected empty snapshot for idle tab, got %+v", procs)
		}
	})

	t.Run("busy main thread with no live tools/subagents/input is empty", func(t *testing.T) {
		tab := &Tab{ID: "t-think", Title: "planning", Busy: true, Streaming: true, Status: "thinking…"}
		rows := []Row{
			{Kind: "run", Live: true, Now: "thinking…", Actions: []Action{{Key: "a1", Verb: "read", Did: "read", Target: "main.go", Live: false}}},
		}
		procs := collectTabActivity(tab, rows)
		if len(procs) != 0 {
			t.Fatalf("expected empty snapshot when no child process is live, got %+v", procs)
		}
		// Streaming with no step under way, the live line says it writes.
		if got := liveOf(tab, procs); got.text != "writing" || len(got.beside) != 0 {
			t.Fatalf("live line %+v, want writing", got)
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

		procs := collectTabActivity(tab, rows)
		if len(procs) == 0 {
			t.Fatal("expected non-empty snapshot")
		}
		if len(procs) != 2 {
			t.Fatalf("len(Processes) = %d, want 2", len(procs))
		}
		if procs[0].Verb != "running" || procs[0].Target != "go test ./..." || procs[0].Kind != "action" {
			t.Fatalf("unexpected first process: %+v", procs[0])
		}
		if procs[1].Verb != "scout" || procs[1].Target != "inspecting activity_bar.go" || procs[1].Detail != "reading model.go" || procs[1].Kind != "subagent" {
			t.Fatalf("unexpected subagent process: %+v", procs[1])
		}

		// The live list names the step under way in the present, the rest beside it.
		if got := liveOf(tab, procs); got.current.line() != "running go test ./..." || got.current.Key != "a2" || len(got.beside) != 1 {
			t.Fatalf("live line %+v, want running go test ./... and one beside", got)
		}
	})
}
