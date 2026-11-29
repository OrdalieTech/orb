package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/plugins/memory"
	"github.com/OrdalieTech/orb/plugins/memory/filestore"
)

func seedMemoryStore(t *testing.T, ctx context.Context, store memory.Store) []memory.Turn {
	t.Helper()
	base := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	inputs := []memory.Turn{
		{User: "We decided to deploy OptChat memory on Tuesday.", Peer: "ana", Session: "s1", TS: base},
		{Talk: "Confirmed: OptChat memory uses a b=4 summary tree.", Peer: "orb", Session: "s1", TS: base.Add(time.Minute)},
		{Work: "Implemented filestore journal and SQLite store.", Peer: "orb", Session: "s1", TS: base.Add(2 * time.Minute)},
		{Talk: "Release checklist verified with race detector.", Peer: "orb", Session: "s1", TS: base.Add(3 * time.Minute)},
	}
	turns := make([]memory.Turn, 0, len(inputs))
	for _, turn := range inputs {
		saved, err := memory.AppendTurn(ctx, store, turn)
		if err != nil {
			t.Fatalf("AppendTurn: %v", err)
		}
		turns = append(turns, saved)
	}
	if err := memory.SaveProfile(ctx, store, []memory.ProfileEntry{
		{ID: "p1", Content: "Prefers concise Go code.", TS: base},
	}); err != nil {
		t.Fatalf("SaveProfile: %v", err)
	}
	return turns
}

func runMemoryCLI(t *testing.T, ctx context.Context, argv []string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := runCLI(ctx, argv, cliStreams{Stdout: &stdout, Stderr: &stderr})
	return code, stdout.String(), stderr.String()
}

func TestMemoryCLIHelp(t *testing.T) {
	agentDir := t.TempDir()
	t.Setenv(config.EnvAgentDir, agentDir)

	code, out, errOut := runMemoryCLI(t, context.Background(), []string{"memory", "--help"})
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	for _, want := range []string{"Usage: orb memory", "status", "view", "compact", "search", "zoom"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help output missing %q:\n%s", want, out)
		}
	}
}

func TestMemoryCLISubcommandsFileBacked(t *testing.T) {
	ctx := context.Background()
	agentDir := t.TempDir()
	t.Setenv(config.EnvAgentDir, agentDir)

	store, err := filestore.NewFileStore(filepath.Join(agentDir, "memory"))
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	turns := seedMemoryStore(t, ctx, store)

	// 1. status (text + json)
	code, out, errOut := runMemoryCLI(t, ctx, []string{"memory", "status"})
	if code != 0 || !strings.Contains(out, "Turns: 4") || !strings.Contains(out, "Profile: 1 entries") {
		t.Fatalf("status: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runMemoryCLI(t, ctx, []string{"memory", "status", "--json"})
	if code != 0 {
		t.Fatalf("status --json: code=%d err=%q", code, errOut)
	}
	var status memoryStatusReport
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		t.Fatalf("unmarshal status: %v (%s)", err, out)
	}
	if status.Turns != 4 || status.Profile != 1 || status.HighBytes != memory.DefaultViewBytes || status.LowBytes <= 0 {
		t.Fatalf("unexpected status report: %+v", status)
	}

	// 2. compact (text + json)
	code, out, errOut = runMemoryCLI(t, ctx, []string{"memory", "compact", "--json"})
	if code != 0 {
		t.Fatalf("compact --json: code=%d err=%q", code, errOut)
	}
	var compacted memoryCompactReport
	if err := json.Unmarshal([]byte(out), &compacted); err != nil {
		t.Fatalf("unmarshal compact: %v (%s)", err, out)
	}
	if compacted.BuiltNodes < 1 {
		t.Fatalf("expected at least 1 built node, got %d", compacted.BuiltNodes)
	}

	// Second compact should build 0 nodes.
	code, out, errOut = runMemoryCLI(t, ctx, []string{"memory", "compact"})
	if code != 0 || !strings.Contains(out, "Compacted 0 node(s).") {
		t.Fatalf("second compact: code=%d out=%q err=%q", code, out, errOut)
	}

	// 3. view (text + json)
	code, out, errOut = runMemoryCLI(t, ctx, []string{"memory", "view"})
	if code != 0 || !strings.Contains(out, "USER PROFILE") || !strings.Contains(out, "Prefers concise Go code.") || !strings.Contains(out, "<memory_view>") {
		t.Fatalf("view: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runMemoryCLI(t, ctx, []string{"memory", "view", "--view-bytes", "4096", "--json"})
	if code != 0 {
		t.Fatalf("view --json: code=%d err=%q", code, errOut)
	}
	var viewReport memoryViewReport
	if err := json.Unmarshal([]byte(out), &viewReport); err != nil {
		t.Fatalf("unmarshal view: %v (%s)", err, out)
	}
	if viewReport.ItemCount < 1 || viewReport.HighBytes != 4096 || !strings.Contains(viewReport.Profile, "Prefers concise Go code.") {
		t.Fatalf("unexpected view report: %+v", viewReport)
	}

	// 4. search (text + json)
	code, out, errOut = runMemoryCLI(t, ctx, []string{"memory", "search", "OptChat"})
	if code != 0 || !strings.Contains(out, "OptChat") {
		t.Fatalf("search: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runMemoryCLI(t, ctx, []string{"memory", "search", "OptChat", "--limit", "1", "--json"})
	if code != 0 {
		t.Fatalf("search --json: code=%d err=%q", code, errOut)
	}
	var hits []memory.SearchHit
	if err := json.Unmarshal([]byte(out), &hits); err != nil {
		t.Fatalf("unmarshal search: %v (%s)", err, out)
	}
	if len(hits) != 1 {
		t.Fatalf("expected 1 hit with --limit 1, got %d", len(hits))
	}

	// 5. zoom: turn ref, summary node ref, --depth, --offset, --json
	code, out, errOut = runMemoryCLI(t, ctx, []string{"memory", "zoom", turns[0].ID})
	if code != 0 || !strings.Contains(out, "deploy OptChat memory on Tuesday") {
		t.Fatalf("zoom turn: code=%d out=%q err=%q", code, out, errOut)
	}
	nodeRecs, err := store.Scan(ctx, memory.ScanOptions{Prefix: memory.PrefixNode, Limit: 10})
	if err != nil || len(nodeRecs) == 0 {
		t.Fatalf("expected compacted summary node, got %d err=%v", len(nodeRecs), err)
	}
	summaryRef := nodeRecs[0].Key
	code, out, errOut = runMemoryCLI(t, ctx, []string{"memory", "zoom", summaryRef, "--depth", "1", "--json"})
	if code != 0 {
		t.Fatalf("zoom summary --json: code=%d err=%q", code, errOut)
	}
	var zoomed memoryZoomReport
	if err := json.Unmarshal([]byte(out), &zoomed); err != nil {
		t.Fatalf("unmarshal zoom: %v (%s)", err, out)
	}
	if zoomed.Ref != summaryRef || !strings.Contains(zoomed.Text, turns[0].ID) {
		t.Fatalf("unexpected zoom report: %+v", zoomed)
	}
	code, out, errOut = runMemoryCLI(t, ctx, []string{"memory", "zoom", turns[0].ID, "--offset", "10"})
	if code != 0 || out == "" {
		t.Fatalf("zoom --offset: code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestMemoryCLINativeSQLite(t *testing.T) {
	ctx := context.Background()
	agentDir := t.TempDir()
	t.Setenv(config.EnvAgentDir, agentDir)

	state, err := openNativeState(ctx, agentDir, false)
	if err != nil {
		t.Fatalf("openNativeState: %v", err)
	}
	defer func() { _ = state.Close() }()

	turns := seedMemoryStore(t, ctx, state.Memory())
	nativeCtx := context.WithValue(ctx, nativeStateKey{}, state)

	code, out, errOut := runMemoryCLI(t, nativeCtx, []string{"memory", "status", "--json"})
	if code != 0 {
		t.Fatalf("native status --json: code=%d err=%q", code, errOut)
	}
	var status memoryStatusReport
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		t.Fatalf("unmarshal status: %v (%s)", err, out)
	}
	if status.Turns != 4 || status.Profile != 1 {
		t.Fatalf("unexpected native status: %+v", status)
	}
	code, out, errOut = runMemoryCLI(t, nativeCtx, []string{"memory", "zoom", turns[0].ID})
	if code != 0 || !strings.Contains(out, "deploy OptChat memory on Tuesday") {
		t.Fatalf("native zoom: code=%d out=%q err=%q", code, out, errOut)
	}
}
