package exchange

import "testing"

func TestFormatAndParseIncomingRoundTrip(t *testing.T) {
	wire := FormatIncoming("orb:ed25519:kmUVCF6YvJHHyEIy90yc0t6PqIN6qr_89q-1zybjRqU", "sess-1", "Refactor, v2", "MacBook", "Is deploy green?")
	want := "Message from Orb agent orb:ed25519:kmUVCF6YvJHHyEIy90yc0t6PqIN6qr_89q-1zybjRqU, conversation sess-1 (Refactor, v2, MacBook):\n\nIs deploy green?"
	if wire != want {
		t.Fatalf("wire = %q, want %q", wire, want)
	}
	msg, ok := ParseIncoming(wire)
	if !ok {
		t.Fatal("ParseIncoming returned false")
	}
	if msg.Dir != DirIn || msg.Scope != ScopePeer || msg.Who != "MacBook · Refactor, v2" ||
		msg.Peer != "orb:ed25519:kmUVCF6YvJHHyEIy90yc0t6PqIN6qr_89q-1zybjRqU" || msg.Session != "sess-1" || msg.Text != "Is deploy green?" {
		t.Fatalf("parsed = %+v", msg)
	}

	short, ok := ParseIncoming("Message from an Orb conversation (fedora):\n\nHello there")
	if !ok || short.Who != "fedora" || short.Text != "Hello there" {
		t.Fatalf("short parsed = %+v, ok=%v", short, ok)
	}

	if _, ok := ParseIncoming("Just a normal user message"); ok {
		t.Fatal("plain user message parsed as peer exchange")
	}
}

func TestFromToolAgentsAndSubagent(t *testing.T) {
	// Exploration calls stay out of peer exchanges.
	if _, ok := FromTool("agents", map[string]any{"action": "list"}, "", nil, false, false); ok {
		t.Fatal("agents list should not become an exchange")
	}
	if _, ok := FromTool("agents", map[string]any{"action": "read", "agent": "fedora"}, "", nil, false, false); ok {
		t.Fatal("agents read should not become an exchange")
	}

	// Outgoing peer send uses enriched details when present and degrades cleanly without them.
	sent, ok := FromTool("agents",
		map[string]any{"action": "send", "agent": "ordalie-lab-3", "text": "Check staging"},
		"Queued: conversation s2 reads it after its current turn.",
		map[string]any{"who": "ordalie-lab-3 · Deploy", "peer": "orb:ed25519:abc", "session": "s2", "status": "queued"},
		false, false,
	)
	if !ok || sent.Dir != DirOut || sent.Scope != ScopePeer || sent.Who != "ordalie-lab-3 · Deploy" || sent.Status != "queued" || sent.Text != "Check staging" {
		t.Fatalf("sent = %+v, ok=%v", sent, ok)
	}

	// Single local subagent.
	sub, ok := FromTool("subagent",
		map[string]any{"mode": "single", "agent": "reviewer", "task": "Check race conditions"},
		"All clean.",
		map[string]any{"steps": "read a.go\nrun tests"},
		false, false,
	)
	if !ok || sub.Dir != DirOut || sub.Scope != ScopeSubagent || sub.Who != "reviewer" || sub.Status != "2 steps" || sub.Reply != "All clean." {
		t.Fatalf("sub = %+v, ok=%v", sub, ok)
	}

	// Parallel local subagents.
	par, ok := FromTool("subagent",
		map[string]any{
			"mode": "parallel",
			"tasks": []any{
				map[string]any{"agent": "scout", "task": "Find callers"},
				map[string]any{"agent": "reviewer", "task": "Audit locks"},
			},
		},
		"", nil, true, false,
	)
	if !ok || par.Who != "scout, reviewer" || par.Status != "working" || !par.Live {
		t.Fatalf("par = %+v, ok=%v", par, ok)
	}
}

func TestFromToolParallelSubagentChildren(t *testing.T) {
	args := map[string]any{
		"mode": "parallel",
		"tasks": []any{
			map[string]any{"agent": "scout", "task": "Inspect auth middleware"},
			map[string]any{"agent": "reviewer", "task": "Audit lock ordering"},
			map[string]any{"agent": "worker", "task": "Run integration suite"},
		},
	}

	// Live execution with [1]/[2]/[3] partial updates and mixed states.
	liveMsg, ok := FromTool("subagent", args,
		"[1] read auth.go\n[2] completed\n[3] error: timeout running suite",
		nil, true, false,
	)
	if !ok || len(liveMsg.Children) != 3 {
		t.Fatalf("liveMsg = %+v, ok=%v", liveMsg, ok)
	}
	if liveMsg.Children[0].Agent != "scout" || liveMsg.Children[0].Prompt != "Inspect auth middleware" ||
		liveMsg.Children[0].Step != "read auth.go" || liveMsg.Children[0].State != "running" || liveMsg.Children[0].Error {
		t.Fatalf("child[0] = %+v", liveMsg.Children[0])
	}
	if liveMsg.Children[1].Agent != "reviewer" || liveMsg.Children[1].Prompt != "Audit lock ordering" ||
		liveMsg.Children[1].State != "completed" || liveMsg.Children[1].Error {
		t.Fatalf("child[1] = %+v", liveMsg.Children[1])
	}
	if liveMsg.Children[2].Agent != "worker" || liveMsg.Children[2].Prompt != "Run integration suite" ||
		liveMsg.Children[2].State != "failed" || !liveMsg.Children[2].Error {
		t.Fatalf("child[2] = %+v", liveMsg.Children[2])
	}

	// Completed execution with mixed completed + failed from report sections & details["steps"].
	doneMsg, ok := FromTool("subagent", args,
		"[1] scout\nFound 3 handlers\n\n[2] reviewer\nNo deadlocks\n\n[3] worker\nerror: exit status 1",
		map[string]any{
			"steps": "[1] read auth.go\n[2] grep mutex\n[3] bash go test ./...",
		},
		false, true,
	)
	if !ok || len(doneMsg.Children) != 3 {
		t.Fatalf("doneMsg = %+v, ok=%v", doneMsg, ok)
	}
	if doneMsg.Children[0].State != "completed" || doneMsg.Children[0].Error || doneMsg.Children[0].Step != "read auth.go" {
		t.Fatalf("done child[0] = %+v", doneMsg.Children[0])
	}
	if doneMsg.Children[1].State != "completed" || doneMsg.Children[1].Error || doneMsg.Children[1].Step != "grep mutex" {
		t.Fatalf("done child[1] = %+v", doneMsg.Children[1])
	}
	if doneMsg.Children[2].State != "failed" || !doneMsg.Children[2].Error || doneMsg.Children[2].Step != "bash go test ./..." {
		t.Fatalf("done child[2] = %+v", doneMsg.Children[2])
	}
}
