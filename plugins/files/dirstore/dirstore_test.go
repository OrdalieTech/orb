package dirstore_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/OrdalieTech/orb/plugins/files"
	"github.com/OrdalieTech/orb/plugins/files/dirstore"
)

func TestDirStoreRoundTripAndAtomicWrites(t *testing.T) {
	ctx := t.Context()
	root := filepath.Join(t.TempDir(), "shared")
	store, err := dirstore.Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	pack := files.New(store, files.Config{})

	if _, err := pack.WriteFile(ctx, "notes/hello.md", []byte("# Hello\n"), 1700000000000); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	// File exists directly on disk as a normal file.
	diskData, err := os.ReadFile(filepath.Join(root, "notes", "hello.md"))
	if err != nil || string(diskData) != "# Hello\n" {
		t.Fatalf("disk file = (%q, %v)", diskData, err)
	}

	got, found, err := pack.ReadFile(ctx, "notes/hello.md")
	if err != nil || !found || string(got.Data) != "# Hello\n" {
		t.Fatalf("ReadFile = (%+v, %v, %v)", got, found, err)
	}

	// Delete removes file, prunes empty dir, and records tombstone in .orb-pack.json.
	if err := pack.DeleteFile(ctx, "notes/hello.md"); err != nil {
		t.Fatalf("DeleteFile: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "notes")); !os.IsNotExist(err) {
		t.Fatalf("expected empty parent dir to be pruned, stat err = %v", err)
	}
	tombstones, err := pack.Removed(ctx)
	if err != nil || tombstones["notes/hello.md"] == "" {
		t.Fatalf("expected tombstone for notes/hello.md, got %v (err=%v)", tombstones, err)
	}
}

func TestDirStoreRejectsSymlinkEscape(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	outside := filepath.Join(base, "outside.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "shared")
	store, err := dirstore.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape.txt")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}

	if _, _, err := store.Get(ctx, "escape.txt"); err == nil {
		t.Fatal("expected Get to reject symlink")
	}
	if err := store.Put(ctx, files.Entry{Path: "escape.txt", Data: []byte("pwnd")}); err == nil {
		t.Fatal("expected Put to reject symlink")
	}
	// List should skip symlinks cleanly.
	entries, err := store.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected symlink to be skipped in List, got %v", entries)
	}
}
