package dirstore

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/plugins/files"
)

func TestDirStoreStatCache(t *testing.T) {
	ctx := t.Context()
	root := filepath.Join(t.TempDir(), "shared")
	store, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	if err := store.Put(ctx, files.Entry{Path: "a.txt", Data: []byte("hello world")}); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, files.Entry{Path: "sub/b.txt", Data: []byte("second file")}); err != nil {
		t.Fatal(err)
	}

	// First List populates the cache from disk.
	entries, err := store.List(ctx)
	if err != nil {
		t.Fatalf("List 1: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if store.diskReads != 2 || store.cacheHits != 0 {
		t.Fatalf("after List 1: diskReads=%d cacheHits=%d, want 2/0", store.diskReads, store.cacheHits)
	}

	// Mutating returned slice must not corrupt cached bytes.
	entries[0].Data[0] = 'X'

	// Second List hits cache for both files with zero disk reads.
	entries2, err := store.List(ctx)
	if err != nil {
		t.Fatalf("List 2: %v", err)
	}
	if store.diskReads != 2 || store.cacheHits != 2 {
		t.Fatalf("after List 2: diskReads=%d cacheHits=%d, want 2/2", store.diskReads, store.cacheHits)
	}
	for _, e := range entries2 {
		if e.Path == "a.txt" && string(e.Data) != "hello world" {
			t.Fatalf("cache was mutated: got %q", e.Data)
		}
	}

	// External modification on disk is detected via (ModTime, Size).
	aPath := filepath.Join(root, "a.txt")
	if err := os.WriteFile(aPath, []byte("hello world updated!"), 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(aPath, future, future)

	entries3, err := store.List(ctx)
	if err != nil {
		t.Fatalf("List 3: %v", err)
	}
	if store.diskReads != 3 || store.cacheHits != 3 {
		t.Fatalf("after List 3: diskReads=%d cacheHits=%d, want 3/3", store.diskReads, store.cacheHits)
	}
	for _, e := range entries3 {
		if e.Path == "a.txt" && string(e.Data) != "hello world updated!" {
			t.Fatalf("expected updated content, got %q", e.Data)
		}
	}

	// External deletion prunes cache entry on next List.
	if err := os.Remove(filepath.Join(root, "sub", "b.txt")); err != nil {
		t.Fatal(err)
	}
	entries4, err := store.List(ctx)
	if err != nil {
		t.Fatalf("List 4: %v", err)
	}
	if len(entries4) != 1 {
		t.Fatalf("expected 1 entry after deletion, got %d", len(entries4))
	}
	if _, stillCached := store.cache["sub/b.txt"]; stillCached {
		t.Fatalf("deleted path sub/b.txt was not pruned from cache")
	}

	// Delete invalidates cache directly.
	if err := store.Delete(ctx, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if _, stillCached := store.cache["a.txt"]; stillCached {
		t.Fatalf("a.txt should be invalidated by Delete")
	}
}
