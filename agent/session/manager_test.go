package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPersistedSessionFlushesOnFirstUserMessage(t *testing.T) {
	dir := t.TempDir()
	now := fixedTestTime(t)
	manager, err := Create(
		dir,
		filepath.Join(dir, "sessions"),
		WithSessionID("session-fixed"),
		WithClock(func() time.Time { return now }),
		WithEntryIDGenerator(sequenceIDGenerator("00000001", "00000002", "00000003")),
	)
	if err != nil {
		t.Fatal(err)
	}
	path := manager.GetSessionFile()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("new session file exists before messages: %v", err)
	}
	if _, err := manager.AppendMessage(json.RawMessage(`{"role":"user","content":"hello"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("session file missing after the first user message: %v", err)
	}
	if _, err := manager.AppendMessage(json.RawMessage(`{"role":"assistant","content":[]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".lock"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lock residue left after write: %v", err)
	}
	entries, err := LoadEntriesFromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("persisted entries = %d, want header + 2 messages", len(entries))
	}
	if _, err := manager.AppendMessage(json.RawMessage(`{"role":"user","content":"again"}`)); err != nil {
		t.Fatal(err)
	}
	entries, err = LoadEntriesFromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 4 {
		t.Fatalf("post-flush entries = %d, want 4", len(entries))
	}
}

func TestOpenHandlesEmptyInvalidAndMissingFiles(t *testing.T) {
	dir := t.TempDir()
	now := fixedTestTime(t)
	options := []Option{
		WithClock(func() time.Time { return now }),
		WithSessionIDGenerator(func(time.Time) (string, error) { return "opened", nil }),
		WithEntryIDGenerator(sequenceIDGenerator("00000001")),
	}

	empty := filepath.Join(dir, "empty.jsonl")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := Open(empty, "", options...)
	if err != nil {
		t.Fatal(err)
	}
	if manager.GetSessionFile() != empty || manager.GetSessionID() != "opened" {
		t.Fatalf("opened empty file as path %q id %q", manager.GetSessionFile(), manager.GetSessionID())
	}
	entries, err := LoadEntriesFromFile(empty)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Header == nil {
		t.Fatalf("empty file was not initialized: %#v", entries)
	}

	invalid := filepath.Join(dir, "invalid.jsonl")
	original := []byte("this is not a session\n")
	if err := os.WriteFile(invalid, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(invalid, "", options...); err == nil || !strings.Contains(err.Error(), "Session file is not a valid orb session") {
		t.Fatalf("invalid file error = %v", err)
	}
	unchanged, err := os.ReadFile(invalid)
	if err != nil {
		t.Fatal(err)
	}
	if string(unchanged) != string(original) {
		t.Fatalf("invalid file was modified: %q", unchanged)
	}

	missing := filepath.Join(dir, "missing.jsonl")
	missingManager, err := Open(missing, "", options...)
	if err != nil {
		t.Fatal(err)
	}
	if missingManager.GetSessionFile() != missing {
		t.Fatalf("missing explicit path = %q, want %q", missingManager.GetSessionFile(), missing)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing session was eagerly created: %v", err)
	}
}

func TestOpenHandlesSessionsBeyondHeaderDiscoveryLimit(t *testing.T) {
	dir := t.TempDir()
	storedCWD := filepath.Join(dir, "stored")
	overrideCWD := filepath.Join(dir, "override")
	for _, test := range []struct {
		name, id, prefix string
	}{
		{name: "large-header", id: strings.Repeat("a", maxSessionHeaderScanBytes+1)},
		{name: "large-prefix", id: "large-prefix", prefix: strings.Repeat("x", maxSessionHeaderScanBytes+1) + "\n"},
	} {
		path := filepath.Join(dir, test.name+".jsonl")
		header := fmt.Sprintf(`{"type":"session","version":3,"id":%q,"timestamp":"2026-07-20T00:00:00Z","cwd":%q}`, test.id, storedCWD)
		if err := os.WriteFile(path, []byte(test.prefix+header+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		manager, err := Open(path, dir)
		if err != nil {
			t.Fatal(err)
		}
		if manager.GetSessionID() != test.id || manager.GetCWD() != storedCWD {
			t.Fatalf("%s opened id=%q cwd=%q", test.name, manager.GetSessionID(), manager.GetCWD())
		}
		manager, err = Open(path, dir, WithCwdOverride(overrideCWD))
		if err != nil {
			t.Fatal(err)
		}
		if manager.GetSessionID() != test.id || manager.GetCWD() != overrideCWD {
			t.Fatalf("%s override id=%q cwd=%q", test.name, manager.GetSessionID(), manager.GetCWD())
		}
	}
}

func TestBranchTraversalLabelsAndLeafSurviveOpen(t *testing.T) {
	dir := t.TempDir()
	now := fixedTestTime(t)
	manager, err := Create(
		dir,
		filepath.Join(dir, "sessions"),
		WithSessionID("tree"),
		WithClock(func() time.Time { return now }),
		WithEntryIDGenerator(sequenceIDGenerator(
			"00000001", "00000002", "00000003", "00000004", "00000005", "00000006",
		)),
	)
	if err != nil {
		t.Fatal(err)
	}
	root, err := manager.AppendMessage(json.RawMessage(`{"role":"user","content":"root"}`))
	if err != nil {
		t.Fatal(err)
	}
	originalChild, err := manager.AppendMessage(json.RawMessage(`{"role":"assistant","content":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Branch(root); err != nil {
		t.Fatal(err)
	}
	branchChild, err := manager.AppendModelChange("openai", "branch")
	if err != nil {
		t.Fatal(err)
	}
	manager.ResetLeaf()
	secondRoot, err := manager.AppendThinkingLevelChange("low")
	if err != nil {
		t.Fatal(err)
	}
	summary, err := manager.BranchWithSummary(&root, "alternate")
	if err != nil {
		t.Fatal(err)
	}
	label := "checkpoint"
	labelEntry, err := manager.AppendLabelChange(root, &label)
	if err != nil {
		t.Fatal(err)
	}

	children := manager.GetChildren(root)
	if got := entryIDs(children); got != strings.Join([]string{originalChild, branchChild, summary}, ",") {
		t.Fatalf("children = %s", got)
	}
	if got := entryIDs(manager.GetBranch()); got != strings.Join([]string{root, summary, labelEntry}, ",") {
		t.Fatalf("active branch = %s", got)
	}
	if got := manager.GetLabel(root); got == nil || *got != label {
		t.Fatalf("label = %v", got)
	}
	tree := manager.GetTree()
	if len(tree) != 2 || tree[0].Entry.ID != root || tree[1].Entry.ID != secondRoot {
		t.Fatalf("roots = %#v", tree)
	}
	if tree[0].Label == nil || *tree[0].Label != label {
		t.Fatalf("tree label = %v", tree[0].Label)
	}

	reopened, err := Open(manager.GetSessionFile(), "")
	if err != nil {
		t.Fatal(err)
	}
	if leaf := reopened.GetLeafID(); leaf == nil || *leaf != labelEntry {
		t.Fatalf("reopened leaf = %v, want %s", leaf, labelEntry)
	}
	if got := reopened.GetLabel(root); got == nil || *got != label {
		t.Fatalf("reopened label = %v", got)
	}
}

func entryIDs(entries []SessionEntry) string {
	ids := make([]string, len(entries))
	for index := range entries {
		ids[index] = entries[index].ID
	}
	return strings.Join(ids, ",")
}

func TestLatestCompactionTimestampFollowsActiveBranch(t *testing.T) {
	now := fixedTestTime(t)
	manager, err := InMemory(t.TempDir(), WithClock(func() time.Time {
		now = now.Add(time.Second)
		return now
	}))
	if err != nil {
		t.Fatal(err)
	}
	root, err := manager.AppendMessage(json.RawMessage(`{"role":"user","content":"root"}`))
	if err != nil {
		t.Fatal(err)
	}
	compaction, err := manager.AppendCompaction("summary", root, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AppendMessage(json.RawMessage(`{"role":"assistant","content":[]}`)); err != nil {
		t.Fatal(err)
	}
	want := manager.GetEntry(compaction).Timestamp
	if got, ok := manager.GetLatestCompactionTimestamp(); !ok || got != want {
		t.Fatalf("latest compaction = %q, %v; want %q", got, ok, want)
	}
	if err := manager.Branch(root); err != nil {
		t.Fatal(err)
	}
	if got, ok := manager.GetLatestCompactionTimestamp(); ok {
		t.Fatalf("root branch latest compaction = %q", got)
	}
}

func TestNewSessionResetsStateAndValidatesExplicitID(t *testing.T) {
	manager, err := InMemory(t.TempDir(), WithSessionID("first"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AppendCustomEntry("state"); err != nil {
		t.Fatal(err)
	}
	bad := "-bad"
	if _, err := manager.NewSession(NewSessionOptions{ID: &bad}); err == nil {
		t.Fatal("invalid explicit session id was accepted")
	}
	valid := "second.session"
	parent := "/parent.jsonl"
	if _, err := manager.NewSession(NewSessionOptions{ID: &valid, ParentSession: &parent}); err != nil {
		t.Fatal(err)
	}
	if manager.GetSessionID() != valid || len(manager.GetEntries()) != 0 || manager.GetLeafID() != nil {
		t.Fatalf("new session did not reset state: id=%q entries=%d leaf=%v", manager.GetSessionID(), len(manager.GetEntries()), manager.GetLeafID())
	}
	header := manager.GetHeader()
	if header == nil || header.ParentSession == nil || *header.ParentSession != parent {
		t.Fatalf("new header = %#v", header)
	}
}

func TestConcurrentManagersAppendValidLockedJSONL(t *testing.T) {
	dir := t.TempDir()
	manager, err := Create(
		dir,
		filepath.Join(dir, "sessions"),
		WithSessionID("concurrent"),
		WithEntryIDGenerator(sequenceIDGenerator("00000001")),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AppendMessage(json.RawMessage(`{"role":"assistant","content":[]}`)); err != nil {
		t.Fatal(err)
	}
	path := manager.GetSessionFile()
	left, err := Open(path, "", WithEntryIDGenerator(prefixedIDGenerator("a")))
	if err != nil {
		t.Fatal(err)
	}
	right, err := Open(path, "", WithEntryIDGenerator(prefixedIDGenerator("b")))
	if err != nil {
		t.Fatal(err)
	}

	const perManager = 40
	errors := make(chan error, 2)
	var wait sync.WaitGroup
	appendMany := func(manager *SessionManager, prefix string) {
		defer wait.Done()
		for index := 0; index < perManager; index++ {
			if _, err := manager.AppendCustomEntry(prefix, index); err != nil {
				errors <- err
				return
			}
		}
	}
	wait.Add(2)
	go appendMany(left, "left")
	go appendMany(right, "right")
	wait.Wait()
	close(errors)
	for err := range errors {
		t.Fatal(err)
	}
	entries, err := LoadEntriesFromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := 2 + 2*perManager; len(entries) != want {
		t.Fatalf("concurrent file has %d entries, want %d", len(entries), want)
	}
}

func prefixedIDGenerator(prefix string) IDGenerator {
	index := 0
	return func() (string, error) {
		index++
		return fmt.Sprintf("%s%07d", prefix, index), nil
	}
}

// pi 1.8: an opened session creates new sessions in its cwd's default directory, not the file's
// folder, and the directory appears with the first session file.
func TestOpenWithoutSessionDirUsesTheCWDDefault(t *testing.T) {
	root := t.TempDir()
	agentDir, oldCWD, newCWD := filepath.Join(root, "agent"), filepath.Join(root, "old"), filepath.Join(root, "new")
	custom, err := Create(oldCWD, filepath.Join(root, "custom"), WithAgentDir(agentDir))
	if err != nil {
		t.Fatal(err)
	}
	if custom.UsesDefaultSessionDir() || custom.GetCustomSessionDir() != filepath.Join(root, "custom") {
		t.Fatalf("custom dir = %q", custom.GetCustomSessionDir())
	}
	if _, err := custom.AppendMessage(json.RawMessage(`{"role":"user","content":"hi"}`)); err != nil {
		t.Fatal(err)
	}
	opened, err := Open(custom.GetSessionFile(), "", WithAgentDir(agentDir), WithCwdOverride(newCWD))
	if err != nil {
		t.Fatal(err)
	}
	defaultDir, err := DefaultSessionDirPath(newCWD, agentDir)
	if err != nil {
		t.Fatal(err)
	}
	if !opened.UsesDefaultSessionDir() || opened.GetSessionDir() != defaultDir {
		t.Fatalf("opened session dir = %q custom=%q, want default %q", opened.GetSessionDir(), opened.GetCustomSessionDir(), defaultDir)
	}
	// The default directory given as a custom one, spelled differently, is still the default.
	if spelled, err := Create(newCWD, defaultDir+string(filepath.Separator)+".", WithAgentDir(agentDir)); err != nil || !spelled.UsesDefaultSessionDir() {
		t.Fatalf("default dir spelled differently: custom=%q err=%v", spelled.GetCustomSessionDir(), err)
	}
	if _, err := opened.NewSession(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(defaultDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("session dir exists before the first write: %v", err)
	}
	if _, err := opened.AppendMessage(json.RawMessage(`{"role":"user","content":"hi"}`)); err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(opened.GetSessionFile()) != defaultDir {
		t.Fatalf("new session file = %q", opened.GetSessionFile())
	}
	if _, err := os.Stat(opened.GetSessionFile()); err != nil {
		t.Fatal(err)
	}
}
