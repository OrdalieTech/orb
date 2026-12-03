package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/OrdalieTech/orb/ai"
)

func TestSummaryUsagePersistsInUpstreamOrderAndReloads(t *testing.T) {
	cacheWrite1h, reasoning := int64(5), int64(6)
	var usage ai.Usage
	if err := json.Unmarshal([]byte(`{"input":1,"output":2,"cacheRead":3,"cacheWrite":4,"cacheWrite1h":5,"reasoning":6,"totalTokens":21,"cost":{"input":1,"output":2,"cacheRead":3,"cacheWrite":4,"total":10}}`), &usage); err != nil {
		t.Fatal(err)
	}
	fromHook := true
	entries := []SessionEntry{
		{Type: "compaction", ID: "compact", Timestamp: "2026-07-20T00:00:01Z", Summary: "summary", FirstKeptEntryID: "kept", TokensBefore: 100, Details: []byte(`{"kind":"compact"}`), Usage: &usage, FromHook: &fromHook},
		{Type: "branch_summary", ID: "branch", Timestamp: "2026-07-20T00:00:02Z", FromID: "root", Summary: "branch summary", Details: []byte(`{"kind":"branch"}`), Usage: &usage, FromHook: &fromHook},
	}
	want := []string{
		`{"type":"compaction","id":"compact","parentId":null,"timestamp":"2026-07-20T00:00:01Z","summary":"summary","firstKeptEntryId":"kept","tokensBefore":100,"details":{"kind":"compact"},"usage":{"input":1,"output":2,"cacheRead":3,"cacheWrite":4,"cacheWrite1h":5,"reasoning":6,"totalTokens":21,"cost":{"input":1,"output":2,"cacheRead":3,"cacheWrite":4,"total":10}},"fromHook":true}`,
		`{"type":"branch_summary","id":"branch","parentId":null,"timestamp":"2026-07-20T00:00:02Z","fromId":"root","summary":"branch summary","details":{"kind":"branch"},"usage":{"input":1,"output":2,"cacheRead":3,"cacheWrite":4,"cacheWrite1h":5,"reasoning":6,"totalTokens":21,"cost":{"input":1,"output":2,"cacheRead":3,"cacheWrite":4,"total":10}},"fromHook":true}`,
	}

	dir := t.TempDir()
	version := CurrentVersion
	header, err := newHeaderRecord(SessionHeader{Type: "session", Version: &version, ID: "usage", Timestamp: "2026-07-20T00:00:00Z", CWD: dir}).Raw()
	if err != nil {
		t.Fatal(err)
	}
	file := append(header, '\n')
	for index, entry := range entries {
		raw, err := newEntryRecord(entry).Raw()
		if err != nil {
			t.Fatal(err)
		}
		if string(raw) != want[index] {
			t.Fatalf("entry %d = %s\nwant    = %s", index, raw, want[index])
		}
		file = append(file, raw...)
		file = append(file, '\n')
	}
	path := filepath.Join(dir, "usage.jsonl")
	if err := os.WriteFile(path, file, 0o600); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.GetEntries()
	if len(got) != 2 {
		t.Fatalf("entries = %d, want 2", len(got))
	}
	for _, entry := range got {
		if entry.Usage == nil || entry.Usage.CacheWrite1h == nil || *entry.Usage.CacheWrite1h != cacheWrite1h || entry.Usage.Reasoning == nil || *entry.Usage.Reasoning != reasoning {
			t.Fatalf("reloaded usage = %#v", entry.Usage)
		}
	}
}

// A usage entry (pi.appendUsage, pi's cache warmer) keeps pi's bytes, counts in the totals and
// never reaches the model.
func TestUsageEntryRoundTripsCountsAndStaysOutOfContext(t *testing.T) {
	dir := t.TempDir()
	written := `{"type":"usage","id":"u1","parentId":"m1","timestamp":"2026-12-03T00:00:01.000Z","kind":"cache_warm","provider":"anthropic","model":"claude-x","usage":{"input":1,"output":2,"cacheRead":3,"cacheWrite":4,"totalTokens":10,"cost":{"input":0.1,"output":0.2,"cacheRead":0.3,"cacheWrite":0.4,"total":1}},"note":"idle 5m","extra":true}`
	file := `{"type":"session","version":3,"id":"s","timestamp":"2026-12-03T00:00:00.000Z","cwd":"` + filepath.ToSlash(dir) + `"}` + "\n" +
		`{"type":"message","id":"m1","parentId":null,"timestamp":"2026-12-03T00:00:00.500Z","message":{"role":"user","content":"hi","timestamp":1}}` + "\n" + written + "\n"
	path := filepath.Join(dir, "s.jsonl")
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := Open(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	jsonl, err := manager.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	if string(jsonl) != file {
		t.Fatalf("rewritten session =\n%s\nwant\n%s", jsonl, file)
	}
	if _, err := manager.AppendUsage("subagent", "openai", "gpt-y", ai.Usage{Input: 5, Cost: ai.Cost{Total: 2}}, ""); err != nil {
		t.Fatal(err)
	}
	if stats, _ := manager.AggregateStats(); stats.InputTokens != 6 || stats.Cost != 3 {
		t.Fatalf("aggregate = %+v, want both usage entries counted", stats)
	}
	if messages := manager.BuildSessionContext().Messages; len(messages) != 1 {
		t.Fatalf("context messages = %d, want only the user message", len(messages))
	}
	branch := manager.GetBranch()
	appended, err := branch[len(branch)-1].MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	var shape struct {
		Kind, Provider, Model string
		Note                  *string
	}
	if json.Unmarshal(appended, &shape) != nil || shape.Kind != "subagent" || shape.Model != "gpt-y" || shape.Note != nil {
		t.Fatalf("appended usage entry = %s", appended)
	}
	preview, err := manager.BranchPreview()
	if err != nil {
		t.Fatal(err)
	}
	if entry := preview.GetEntry("u1"); entry == nil || entry.Kind != "cache_warm" || entry.Note != "idle 5m" {
		t.Fatalf("branch preview lost the usage entry fields: %+v", entry)
	}
}
