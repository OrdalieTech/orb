package files_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/internal/jsonwire"
	"github.com/OrdalieTech/orb/plugins/files"
)

type countingStore struct {
	files.Store
	puts    int
	deletes int
}

func (c *countingStore) Put(ctx context.Context, e files.Entry) error {
	c.puts++
	return c.Store.Put(ctx, e)
}

func (c *countingStore) Delete(ctx context.Context, p string) error {
	c.deletes++
	return c.Store.Delete(ctx, p)
}

func TestCleanPath(t *testing.T) {
	valid := []string{
		"notes/todo.md",
		"skills/foo/SKILL.md",
		"README.md",
		".env",
		"a/b/c.txt",
	}
	for _, p := range valid {
		got, err := files.CleanPath(p)
		if err != nil || got != p {
			t.Errorf("CleanPath(%q) = (%q, %v), want (%q, nil)", p, got, err, p)
		}
	}

	invalid := []string{
		"",
		"/etc/passwd",
		"a//b",
		"a/",
		"../secret",
		"a/../b",
		"./a",
		"a\\b",
		"a\x00b",
		"a\nb",
		".orb-pack.json",
		"sub/.orb-pack.json",
		".git",
		".git/config",
		"sub/.git/HEAD",
	}
	for _, p := range invalid {
		if got, err := files.CleanPath(p); err == nil {
			t.Errorf("CleanPath(%q) = %q, want error", p, got)
		}
	}
}

func TestCapsAndWireEncoding(t *testing.T) {
	ctx := t.Context()
	store := files.NewDocumentStore(&document.Memory{})
	pack := files.New(store, files.Config{
		MaxBytes:     20,
		MaxFileBytes: 12,
		MaxFiles:     2,
	})

	// Text file should use "text" field without base64 bloat.
	if _, err := pack.WriteFile(ctx, "a.md", []byte("hello world!"), 1000); err != nil {
		t.Fatalf("WriteFile a.md: %v", err)
	}
	// Exceeds MaxFileBytes (12).
	if _, err := pack.WriteFile(ctx, "big.md", []byte("0123456789abc"), 1000); !errors.Is(err, files.ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge for big file, got %v", err)
	}
	// Exceeds MaxBytes (12 + 10 > 20).
	if _, err := pack.WriteFile(ctx, "b.md", []byte("0123456789"), 1000); !errors.Is(err, files.ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge for pack cap, got %v", err)
	}
	// Binary file fits (12 + 4 <= 20).
	bin := []byte{0x89, 0x50, 0x4e, 0x00}
	if _, err := pack.WriteFile(ctx, "img.png", bin, 2000); err != nil {
		t.Fatalf("WriteFile img.png: %v", err)
	}
	// Exceeds MaxFiles (2).
	if _, err := pack.WriteFile(ctx, "c.md", []byte("x"), 3000); !errors.Is(err, files.ErrTooMany) {
		t.Fatalf("expected ErrTooMany, got %v", err)
	}

	shared, err := pack.Shareable(ctx)
	if err != nil {
		t.Fatalf("Shareable: %v", err)
	}
	if len(shared) != 2 {
		t.Fatalf("Shareable count = %d, want 2", len(shared))
	}
	if !strings.Contains(string(shared["a.md"]), `"text":"hello world!"`) || strings.Contains(string(shared["a.md"]), `"data":`) {
		t.Fatalf("expected compact text wire for a.md, got %s", shared["a.md"])
	}
	if !strings.Contains(string(shared["img.png"]), `"data":`) {
		t.Fatalf("expected base64 data wire for img.png, got %s", shared["img.png"])
	}
}

func TestZeroWriteIdempotentConvergence(t *testing.T) {
	ctx := t.Context()
	base := files.NewDocumentStore(&document.Memory{})
	cs := &countingStore{Store: base}
	packA := files.New(cs, files.Config{})
	packB := files.New(files.NewDocumentStore(&document.Memory{}), files.Config{})

	if _, err := packB.WriteFile(ctx, "notes/todo.md", []byte("- ship files sync\n"), 1000); err != nil {
		t.Fatal(err)
	}
	sharedB, err := packB.Shareable(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// First merge writes 1 file.
	changed, err := packA.MergeShared(ctx, []map[string]json.RawMessage{sharedB}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 1 || changed[0] != "notes/todo.md" {
		t.Fatalf("first merge changed = %v, want [notes/todo.md]", changed)
	}
	if cs.puts != 1 {
		t.Fatalf("puts = %d, want 1", cs.puts)
	}

	// Repeat merge with identical content must perform ZERO writes.
	changed, err = packA.MergeShared(ctx, []map[string]json.RawMessage{sharedB}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 0 {
		t.Fatalf("second merge changed = %v, want empty", changed)
	}
	if cs.puts != 1 || cs.deletes != 0 {
		t.Fatalf("expected zero writes on converged merge, got puts=%d deletes=%d", cs.puts, cs.deletes)
	}
}

func TestConflictPreservationIdempotent(t *testing.T) {
	ctx := t.Context()
	owner := files.New(files.NewDocumentStore(&document.Memory{}), files.Config{})
	memberA := files.New(files.NewDocumentStore(&document.Memory{}), files.Config{})
	memberB := files.New(files.NewDocumentStore(&document.Memory{}), files.Config{})

	// Initial synced version reaches both members cleanly.
	if _, err := owner.WriteFile(ctx, "notes/plan.md", []byte("v1 base"), 1000); err != nil {
		t.Fatal(err)
	}
	baseShared, _ := owner.Shareable(ctx)
	if _, err := memberA.MergeShared(ctx, []map[string]json.RawMessage{baseShared}, false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := memberB.MergeShared(ctx, []map[string]json.RawMessage{baseShared}, false, nil); err != nil {
		t.Fatal(err)
	}

	// Normal sequential update from owner -> memberA takes it with ZERO conflict files.
	if _, err := owner.WriteFile(ctx, "notes/plan.md", []byte("v2 owner"), 1500); err != nil {
		t.Fatal(err)
	}
	v2Shared, _ := owner.Shareable(ctx)
	if mChanged, err := memberA.MergeShared(ctx, []map[string]json.RawMessage{v2Shared}, false, nil); err != nil || len(mChanged) != 1 || mChanged[0] != "notes/plan.md" {
		t.Fatalf("normal remote update spawned unexpected changes: %v, err=%v", mChanged, err)
	}

	// Two members edit concurrently offline: owner takes first batch and preserves second as conflict sibling.
	if _, err := memberA.WriteFile(ctx, "notes/plan.md", []byte("member A version"), 2000); err != nil {
		t.Fatal(err)
	}
	if _, err := memberB.WriteFile(ctx, "notes/plan.md", []byte("member B version"), 2100); err != nil {
		t.Fatal(err)
	}
	sharedA, _ := memberA.Shareable(ctx)
	sharedB, _ := memberB.Shareable(ctx)
	changed, err := owner.MergeShared(ctx, []map[string]json.RawMessage{sharedA, sharedB}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	var conflictName string
	for _, c := range changed {
		if strings.HasPrefix(c, "notes/plan.conflict-") && strings.HasSuffix(c, ".md") {
			conflictName = c
		}
	}
	if conflictName == "" {
		t.Fatalf("expected conflict sibling in %v", changed)
	}
	e, ok, _ := owner.ReadFile(ctx, "notes/plan.md")
	if !ok || string(e.Data) != "member A version" {
		t.Fatalf("owner primary = %q, want member A version", e.Data)
	}
	ce, ok, _ := owner.ReadFile(ctx, conflictName)
	if !ok || string(ce.Data) != "member B version" {
		t.Fatalf("conflict sibling = %q, want member B version", ce.Data)
	}

	// Repeating the same merge does NOT duplicate or rewrite the conflict sibling.
	changed2, err := owner.MergeShared(ctx, []map[string]json.RawMessage{sharedA, sharedB}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed2) != 0 {
		t.Fatalf("repeat conflict merge changed = %v, want empty", changed2)
	}

	// Member B (holding uncommitted offline edit) takes owner's version: preserves its own as conflict sibling.
	ownerShared, _ := owner.Shareable(ctx)
	mChanged, err := memberB.MergeShared(ctx, []map[string]json.RawMessage{ownerShared}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(mChanged) < 2 {
		t.Fatalf("member conflict merge changed = %v, want main file + conflict sibling", mChanged)
	}
	me, ok, _ := memberB.ReadFile(ctx, "notes/plan.md")
	if !ok || !bytes.Equal(me.Data, []byte("member A version")) {
		t.Fatalf("member plan.md = %q, want member A version", me.Data)
	}
}

func TestTombstonePropagation(t *testing.T) {
	ctx := t.Context()
	packA := files.New(files.NewDocumentStore(&document.Memory{}), files.Config{})
	packB := files.New(files.NewDocumentStore(&document.Memory{}), files.Config{})

	if _, err := packA.WriteFile(ctx, "draft.md", []byte("hello"), 1000); err != nil {
		t.Fatal(err)
	}
	sharedA, _ := packA.Shareable(ctx)
	expectedDigest := jsonwire.Digest(sharedA["draft.md"])

	if _, err := packB.MergeShared(ctx, []map[string]json.RawMessage{sharedA}, false, nil); err != nil {
		t.Fatal(err)
	}

	// Delete on A records a tombstone with matching jsonwire.Digest.
	if err := packA.DeleteFile(ctx, "draft.md"); err != nil {
		t.Fatal(err)
	}
	removedA, err := packA.Removed(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if removedA["draft.md"] != expectedDigest {
		t.Fatalf("tombstone digest = %q, want %q", removedA["draft.md"], expectedDigest)
	}

	// Applying removed=["draft.md"] on B deletes the file cleanly.
	changed, err := packB.MergeShared(ctx, nil, false, []string{"draft.md"})
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 1 || changed[0] != "draft.md" {
		t.Fatalf("changed = %v, want [draft.md]", changed)
	}
	if _, found, _ := packB.ReadFile(ctx, "draft.md"); found {
		t.Fatal("draft.md should be deleted on B")
	}
}

func TestPackConcurrentWriteDeleteMerge(t *testing.T) {
	ctx := t.Context()
	pack := files.New(files.NewDocumentStore(&document.Memory{}), files.Config{})

	// Seed files so concurrent writes, deletes, and MergeShared rounds race on tombstones & entries.
	for i := range 20 {
		name := "file-" + string(rune('a'+i)) + ".md"
		if _, err := pack.WriteFile(ctx, name, []byte("seed"), 1000); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	for g := range 6 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for step := range 25 {
				name := "file-" + string(rune('a'+(id*7+step)%20)) + ".md"
				switch step % 4 {
				case 0:
					_, _ = pack.WriteFile(ctx, name, []byte("edit"), int64(2000+step))
				case 1:
					_ = pack.DeleteFile(ctx, name)
				case 2:
					shared, err := pack.Shareable(ctx)
					if err == nil {
						_, _ = pack.MergeShared(ctx, []map[string]json.RawMessage{shared}, false, nil)
					}
				case 3:
					_, _ = pack.Removed(ctx)
				}
			}
		}(g)
	}
	wg.Wait()

	// Verify final delete tombstone is never lost under serialization.
	if _, err := pack.WriteFile(ctx, "final.md", []byte("bye"), 9000); err != nil {
		t.Fatal(err)
	}
	if err := pack.DeleteFile(ctx, "final.md"); err != nil {
		t.Fatal(err)
	}
	removed, err := pack.Removed(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if removed["final.md"] == "" {
		t.Fatal("expected final.md tombstone to be preserved")
	}
}
