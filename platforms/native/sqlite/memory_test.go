package sqlite

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/plugins/memory"
)

func openTestMemoryDB(t *testing.T) *DB {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := Open(context.Background(), filepath.Join(root, "orb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestMemoryStoreCRUDScanAndBatch(t *testing.T) {
	ctx := context.Background()
	db := openTestMemoryDB(t)
	store := db.Memory("personal")
	other := db.Memory("other")

	// Missing Get returns nil, nil.
	if got, err := store.Get(ctx, "missing"); err != nil || got != nil {
		t.Fatalf("Get missing = %v, %v; want nil, nil", got, err)
	}
	// Missing Delete is a no-op.
	if err := store.Delete(ctx, "missing"); err != nil {
		t.Fatalf("Delete missing = %v", err)
	}

	// Put, Get, idempotent Put, and namespace isolation.
	if err := store.Put(ctx, "e/001", []byte(`{"id":"e/001"}`)); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "e/001", []byte(`{"id":"e/001"}`)); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(ctx, "e/001"); err != nil || string(got) != `{"id":"e/001"}` {
		t.Fatalf("Get e/001 = %q, %v", got, err)
	}
	if got, err := other.Get(ctx, "e/001"); err != nil || got != nil {
		t.Fatalf("namespace leak: %v, %v", got, err)
	}

	// Batch put + delete + no-op idempotency.
	ops := []memory.BatchOp{
		{Key: "e/002", Value: []byte("v2")},
		{Key: "e/003", Value: []byte("v3")},
		{Key: "p/a", Value: []byte("pa")},
		{Key: "p/b", Value: []byte("pb")},
		{Key: "z/\xff", Value: []byte("ff1")},
		{Key: "z/\xff/a", Value: []byte("ff2")},
		{Key: "\xff\xff/a", Value: []byte("max1")},
		{Key: "missing-del", Value: nil},
	}
	if err := store.Batch(ctx, ops); err != nil {
		t.Fatal(err)
	}
	// Identical batch is a no-op.
	if err := store.Batch(ctx, ops); err != nil {
		t.Fatal(err)
	}

	// Forward scan with prefix + StartAfter + Limit.
	recs, err := store.Scan(ctx, memory.ScanOptions{Prefix: "e/", Limit: 2})
	if err != nil || len(recs) != 2 || recs[0].Key != "e/001" || recs[1].Key != "e/002" {
		t.Fatalf("Scan forward page 1 = %+v, %v", recs, err)
	}
	recs, err = store.Scan(ctx, memory.ScanOptions{Prefix: "e/", StartAfter: "e/002", Limit: 2})
	if err != nil || len(recs) != 1 || recs[0].Key != "e/003" {
		t.Fatalf("Scan forward page 2 = %+v, %v", recs, err)
	}

	// Reverse scan with prefix + StartAfter + Limit.
	recs, err = store.Scan(ctx, memory.ScanOptions{Prefix: "e/", Reverse: true, Limit: 2})
	if err != nil || len(recs) != 2 || recs[0].Key != "e/003" || recs[1].Key != "e/002" {
		t.Fatalf("Scan reverse page 1 = %+v, %v", recs, err)
	}
	recs, err = store.Scan(ctx, memory.ScanOptions{Prefix: "e/", StartAfter: "e/002", Reverse: true, Limit: 2})
	if err != nil || len(recs) != 1 || recs[0].Key != "e/001" {
		t.Fatalf("Scan reverse page 2 = %+v, %v", recs, err)
	}

	// Edge cases: empty prefix, 0xff prefix, all-0xff prefix, Limit <= 0.
	all, err := store.Scan(ctx, memory.ScanOptions{Limit: 0})
	if err != nil || len(all) != 8 {
		t.Fatalf("Scan empty prefix = %d, %v; want 8", len(all), err)
	}
	ffRecs, err := store.Scan(ctx, memory.ScanOptions{Prefix: "z/\xff"})
	if err != nil || len(ffRecs) != 2 {
		t.Fatalf("Scan z/\\xff = %+v, %v; want 2", ffRecs, err)
	}
	maxRecs, err := store.Scan(ctx, memory.ScanOptions{Prefix: "\xff\xff"})
	if err != nil || len(maxRecs) != 1 || maxRecs[0].Key != "\xff\xff/a" {
		t.Fatalf("Scan \\xff\\xff = %+v, %v; want 1", maxRecs, err)
	}

	// Delete + verify removal.
	if err := store.Delete(ctx, "e/002"); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(ctx, "e/002"); err != nil || got != nil {
		t.Fatalf("Get after Delete = %v, %v", got, err)
	}
}

func TestMemoryImportJournal(t *testing.T) {
	ctx := context.Background()
	db := openTestMemoryDB(t)
	store := db.Memory("personal")

	journal := []byte(`{"k":"p/1","v":{"id":"1","content":"prefers Go"}}` + "\n" +
		`{"k":"e/001","v":{"id":"e/001","user":"hi"}}` + "\n")
	if err := store.importJournal(ctx, journal); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(ctx, "p/1")
	if err != nil || !bytes.Equal(got, []byte(`{"id":"1","content":"prefers Go"}`)) {
		t.Fatalf("imported p/1 = %q, %v", got, err)
	}
}

func TestMemoryConcurrentWrites(t *testing.T) {
	ctx := context.Background()
	db := openTestMemoryDB(t)
	store := db.Memory("personal")

	var wg sync.WaitGroup
	for w := range 4 {
		wg.Go(func() {
			for i := range 10 {
				if _, err := memory.AppendTurn(ctx, store, memory.Turn{
					Session: "s1",
					Peer:    "p",
					User:    "u",
					Talk:    string(rune('a'+w)) + string(rune('0'+i)),
				}); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	n, err := memory.CountPrefix(ctx, store, memory.PrefixTurn)
	if err != nil || n != 40 {
		t.Fatalf("CountPrefix(e/) = %d, %v; want 40", n, err)
	}
}

func TestMemorySharedMitosisSync(t *testing.T) {
	ctx := context.Background()
	dbA := openTestMemoryDB(t)
	dbB := openTestMemoryDB(t)
	storeA := dbA.Memory("personal")
	storeB := dbB.Memory("personal")

	ts := time.Date(2026, 4, 1, 15, 0, 0, 0, time.UTC)
	if _, err := memory.AppendTurn(ctx, storeA, memory.Turn{Session: "s1", User: "sync me", TS: ts}); err != nil {
		t.Fatal(err)
	}
	if err := memory.PutNode(ctx, storeA, memory.SummaryNode{Level: 1, FirstTS: ts, LastTS: ts, Text: "node 0", TS: ts}); err != nil {
		t.Fatal(err)
	}
	if _, err := memory.ProfileSet(ctx, storeA, "p1", "likes go"); err != nil {
		t.Fatal(err)
	}

	sharedA := memory.Shared{Store: storeA}
	sharedB := memory.Shared{Store: storeB}

	outA, err := sharedA.Shareable(ctx)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := sharedB.MergeShared(ctx, []map[string]json.RawMessage{outA}, false, nil)
	if err != nil || len(changed) != 3 {
		t.Fatalf("MergeShared A->B = %v, %v; want 3 changes", changed, err)
	}
	// Second merge is a no-op.
	changed, err = sharedB.MergeShared(ctx, []map[string]json.RawMessage{outA}, false, nil)
	if err != nil || len(changed) != 0 {
		t.Fatalf("idempotent MergeShared = %v, %v; want 0", changed, err)
	}

	// Delete profile entry on A and propagate removal to B.
	if ok, err := memory.ProfileRemove(ctx, storeA, "p1"); err != nil || !ok {
		t.Fatalf("ProfileRemove = %v, %v", ok, err)
	}
	removedA, err := sharedA.Removed(ctx)
	if err != nil || len(removedA) == 0 {
		t.Fatalf("Removed(A) = %v, %v", removedA, err)
	}
	var delKeys []string
	for k := range removedA {
		delKeys = append(delKeys, k)
	}
	if _, err := sharedB.MergeShared(ctx, nil, false, delKeys); err != nil {
		t.Fatal(err)
	}
	profB, err := memory.GetProfile(ctx, storeB)
	if err != nil || len(profB) != 0 {
		t.Fatalf("Profile(B) after removal = %+v, %v; want empty", profB, err)
	}
}
