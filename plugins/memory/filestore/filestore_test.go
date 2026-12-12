package filestore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/plugins/memory"
)

type countingDocument struct {
	inner  document.Memory
	writes atomic.Int64
	reads  atomic.Int64
}

func (d *countingDocument) Read(ctx context.Context) ([]byte, error) {
	d.reads.Add(1)
	return d.inner.Read(ctx)
}

func (d *countingDocument) Update(ctx context.Context, fn func([]byte) ([]byte, error)) error {
	return d.inner.Update(ctx, func(raw []byte) ([]byte, error) {
		before := append([]byte(nil), raw...)
		next, err := fn(raw)
		if err == nil && !bytes.Equal(before, next) {
			d.writes.Add(1)
		}
		return next, err
	})
}

type kvStore interface {
	memory.Store
	memory.BatchStore
}

func testStores(t *testing.T) []struct {
	name  string
	store kvStore
} {
	t.Helper()
	fs, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return []struct {
		name  string
		store kvStore
	}{
		{name: "FileStore", store: fs},
		{name: "Journal", store: Journal{Document: &document.Memory{}}},
	}
}

func TestCRUDAndBatch(t *testing.T) {
	ctx := context.Background()
	for _, tc := range testStores(t) {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.store

			// Missing key returns (nil, nil)
			if v, err := s.Get(ctx, "missing"); err != nil || v != nil {
				t.Fatalf("Get(missing) = %v, %v; want nil, nil", v, err)
			}

			// Put + Get (including binary and empty slice)
			bin := []byte{0x00, 0xff, 0x0a, '"', '\\'}
			if err := s.Put(ctx, "k/bin", bin); err != nil {
				t.Fatal(err)
			}
			if err := s.Put(ctx, "k/empty", []byte{}); err != nil {
				t.Fatal(err)
			}
			gotBin, err := s.Get(ctx, "k/bin")
			if err != nil || !bytes.Equal(gotBin, bin) {
				t.Fatalf("Get(k/bin) = %x, %v", gotBin, err)
			}
			gotEmpty, err := s.Get(ctx, "k/empty")
			if err != nil || gotEmpty == nil || len(gotEmpty) != 0 {
				t.Fatalf("Get(k/empty) = %#v, %v; want empty non-nil slice", gotEmpty, err)
			}

			// Overwrite + Delete
			if err := s.Put(ctx, "k/bin", []byte("updated")); err != nil {
				t.Fatal(err)
			}
			got, err := s.Get(ctx, "k/bin")
			if err != nil || string(got) != "updated" {
				t.Fatalf("Get after overwrite = %q, %v", got, err)
			}
			if err := s.Delete(ctx, "k/bin"); err != nil {
				t.Fatal(err)
			}
			if v, err := s.Get(ctx, "k/bin"); err != nil || v != nil {
				t.Fatalf("Get after Delete = %v, %v; want nil, nil", v, err)
			}

			// Atomic Batch (puts + delete)
			err = s.Batch(ctx, []memory.BatchOp{
				{Key: "b/1", Value: []byte("one")},
				{Key: "b/2", Value: []byte("two")},
				{Key: "k/empty", Value: nil},
			})
			if err != nil {
				t.Fatal(err)
			}
			if v, err := s.Get(ctx, "k/empty"); err != nil || v != nil {
				t.Fatalf("k/empty should be deleted, got %v, %v", v, err)
			}
			if v, err := s.Get(ctx, "b/2"); err != nil || string(v) != "two" {
				t.Fatalf("Get(b/2) = %q, %v", v, err)
			}
		})
	}
}

func TestScanPagination(t *testing.T) {
	ctx := context.Background()
	for _, tc := range testStores(t) {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.store
			ops := []memory.BatchOp{
				{Key: "e/001", Value: []byte("1")},
				{Key: "e/002", Value: []byte("2")},
				{Key: "e/003", Value: []byte("3")},
				{Key: "e/004", Value: []byte("4")},
				{Key: "p/a", Value: []byte("pa")},
				{Key: "p/b", Value: []byte("pb")},
			}
			if err := s.Batch(ctx, ops); err != nil {
				t.Fatal(err)
			}

			// Forward pagination with Prefix + StartAfter + Limit
			p1, err := s.Scan(ctx, memory.ScanOptions{Prefix: "e/", Limit: 2})
			if err != nil || len(p1) != 2 || p1[0].Key != "e/001" || p1[1].Key != "e/002" {
				t.Fatalf("forward page 1 = %#v, %v", p1, err)
			}
			p2, err := s.Scan(ctx, memory.ScanOptions{Prefix: "e/", StartAfter: p1[1].Key, Limit: 2})
			if err != nil || len(p2) != 2 || p2[0].Key != "e/003" || p2[1].Key != "e/004" {
				t.Fatalf("forward page 2 = %#v, %v", p2, err)
			}
			p3, err := s.Scan(ctx, memory.ScanOptions{Prefix: "e/", StartAfter: p2[1].Key, Limit: 2})
			if err != nil || len(p3) != 0 {
				t.Fatalf("forward page 3 = %#v, %v", p3, err)
			}

			// Reverse pagination with Prefix + StartAfter + Limit
			r1, err := s.Scan(ctx, memory.ScanOptions{Prefix: "e/", Reverse: true, Limit: 2})
			if err != nil || len(r1) != 2 || r1[0].Key != "e/004" || r1[1].Key != "e/003" {
				t.Fatalf("reverse page 1 = %#v, %v", r1, err)
			}
			r2, err := s.Scan(ctx, memory.ScanOptions{Prefix: "e/", StartAfter: r1[1].Key, Reverse: true, Limit: 2})
			if err != nil || len(r2) != 2 || r2[0].Key != "e/002" || r2[1].Key != "e/001" {
				t.Fatalf("reverse page 2 = %#v, %v", r2, err)
			}
			r3, err := s.Scan(ctx, memory.ScanOptions{Prefix: "e/", StartAfter: r2[1].Key, Reverse: true, Limit: 2})
			if err != nil || len(r3) != 0 {
				t.Fatalf("reverse page 3 = %#v, %v", r3, err)
			}
		})
	}
}

func TestZeroWriteNoOps(t *testing.T) {
	ctx := context.Background()

	// Journal with countingDocument
	doc := &countingDocument{}
	j := Journal{Document: doc}
	if err := j.Put(ctx, "k1", []byte("v1")); err != nil {
		t.Fatal(err)
	}
	writesAfterInit := doc.writes.Load()
	if writesAfterInit != 1 {
		t.Fatalf("writes after initial Put = %d, want 1", writesAfterInit)
	}
	if err := j.Put(ctx, "k1", []byte("v1")); err != nil {
		t.Fatal(err)
	}
	if err := j.Delete(ctx, "nonexistent"); err != nil {
		t.Fatal(err)
	}
	if err := j.Batch(ctx, []memory.BatchOp{
		{Key: "k1", Value: []byte("v1")},
		{Key: "nonexistent", Value: nil},
	}); err != nil {
		t.Fatal(err)
	}
	if got := doc.writes.Load(); got != writesAfterInit {
		t.Fatalf("Journal writes after no-ops = %d, want %d", got, writesAfterInit)
	}

	// FileStore file size check
	dir := t.TempDir()
	fs, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := fs.Put(ctx, "k1", []byte("v1")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "memory.jsonl")
	info1, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := fs.Put(ctx, "k1", []byte("v1")); err != nil {
		t.Fatal(err)
	}
	if err := fs.Delete(ctx, "nonexistent"); err != nil {
		t.Fatal(err)
	}
	if err := fs.Batch(ctx, []memory.BatchOp{
		{Key: "k1", Value: []byte("v1")},
		{Key: "nonexistent", Value: nil},
	}); err != nil {
		t.Fatal(err)
	}
	info2, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info2.Size() != info1.Size() {
		t.Fatalf("FileStore size grew on no-ops: %d -> %d", info1.Size(), info2.Size())
	}
}

func TestCompactionAndReopenDurability(t *testing.T) {
	ctx := context.Background()
	payload := strings.Repeat("x", 2048)

	// FileStore compaction + reopen
	dir := t.TempDir()
	fs, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 200 {
		val := fmt.Sprintf("%03d-%s", i, payload)
		if err := fs.Put(ctx, "k/churn", []byte(val)); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(filepath.Join(dir, "memory.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() >= compactAt {
		t.Fatalf("FileStore did not compact: size = %d, want < %d", info.Size(), compactAt)
	}
	// Reopen and verify exact live value
	reopened, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%03d-%s", 199, payload)
	got, err := reopened.Get(ctx, "k/churn")
	if err != nil || string(got) != want {
		t.Fatalf("reopened Get = %q (len %d), err=%v; want len %d", string(got[:min(16, len(got))]), len(got), err, len(want))
	}

	// Journal compaction + ParseJournal
	doc := &document.Memory{}
	j := Journal{Document: doc}
	for i := range 200 {
		val := fmt.Sprintf("%03d-%s", i, payload)
		if err := j.Put(ctx, "k/churn", []byte(val)); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := doc.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) >= compactAt {
		t.Fatalf("Journal did not compact: size = %d, want < %d", len(raw), compactAt)
	}
	parsed, err := ParseJournal(raw)
	if err != nil || string(parsed["k/churn"]) != want {
		t.Fatalf("ParseJournal mismatch: err=%v, len=%d", err, len(parsed["k/churn"]))
	}
}

func TestConvergedMemoryReadsJournalOnce(t *testing.T) {
	doc := &countingDocument{}
	j := Journal{Document: doc}
	shared := memory.Shared{Store: j, RecentTurns: 1000}
	var ops []memory.BatchOp
	for i := range 1000 {
		ts := time.Unix(1700000000+int64(i), 0).UTC()
		k := memory.NewTurnKey(ts, "peer")
		v, _ := json.Marshal(memory.Turn{ID: k, Peer: "peer", User: "hello", Talk: "world", TS: ts})
		ops = append(ops, memory.BatchOp{Key: k, Value: v})
	}
	if err := j.Batch(t.Context(), ops); err != nil {
		t.Fatal(err)
	}
	snap, err := shared.Shareable(t.Context())
	if err != nil || len(snap) != len(ops) {
		t.Fatalf("snapshot: %d %v", len(snap), err)
	}
	doc.reads.Store(0)
	start := time.Now()
	changed, err := shared.MergeShared(t.Context(), []map[string]json.RawMessage{snap}, false, nil)
	t.Logf("1000 turns: %d reads, %v", doc.reads.Load(), time.Since(start))
	if err != nil || len(changed) != 0 || doc.reads.Load() != 1 || doc.writes.Load() != 1 {
		t.Fatalf("merge: %d changes, %v", len(changed), err)
	}
}

func TestSharedMitosisSyncAndZeroSteadyStateWrites(t *testing.T) {
	ctx := context.Background()
	base := time.Date(2026, 7, 23, 12, 0, 0, 0, time.UTC)

	docA := &countingDocument{}
	docB := &countingDocument{}
	jA := Journal{Document: docA}
	jB := Journal{Document: docB}

	// Populate peer A
	p1, _ := json.Marshal(memory.ProfileEntry{ID: "p1", Content: "likes Go", TS: base})
	t1Key := memory.NewTurnKey(base, "peerA")
	t1, _ := json.Marshal(memory.Turn{ID: t1Key, Peer: "peerA", User: "hi", Talk: "hello", TS: base})
	if err := jA.Batch(ctx, []memory.BatchOp{
		{Key: memory.PrefixProfile + "p1", Value: p1},
		{Key: t1Key, Value: t1},
	}); err != nil {
		t.Fatal(err)
	}

	// Populate peer B
	p2, _ := json.Marshal(memory.ProfileEntry{ID: "p2", Content: "uses Linux", TS: base.Add(time.Second)})
	n1Key := memory.NewNodeKey(1, base.Add(2*time.Second))
	n1, _ := json.Marshal(memory.SummaryNode{ID: n1Key, Level: 1, Text: "summary", TS: base.Add(2 * time.Second)})
	if err := jB.Batch(ctx, []memory.BatchOp{
		{Key: memory.PrefixProfile + "p2", Value: p2},
		{Key: n1Key, Value: n1},
	}); err != nil {
		t.Fatal(err)
	}

	sharedA := memory.Shared{Store: jA}
	sharedB := memory.Shared{Store: jB}

	syncOnce := func(src, dst memory.Shared) {
		t.Helper()
		snap, err := src.Shareable(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := dst.MergeShared(ctx, []map[string]json.RawMessage{snap}, true, nil); err != nil {
			t.Fatal(err)
		}
	}

	// Converge A <-> B
	syncOnce(sharedA, sharedB)
	syncOnce(sharedB, sharedA)

	snapA, err := sharedA.Shareable(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snapB, err := sharedB.Shareable(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapA) != 4 || len(snapB) != 4 {
		t.Fatalf("converged len(A)=%d, len(B)=%d; want 4", len(snapA), len(snapB))
	}
	for k, vA := range snapA {
		if !bytes.Equal(vA, snapB[k]) {
			t.Fatalf("key %q diverged: A=%s B=%s", k, vA, snapB[k])
		}
	}

	// Steady-state sync must produce 0 writes on both peers
	writesA := docA.writes.Load()
	writesB := docB.writes.Load()
	syncOnce(sharedA, sharedB)
	syncOnce(sharedB, sharedA)
	if docA.writes.Load() != writesA || docB.writes.Load() != writesB {
		t.Fatalf("steady-state sync wrote: A %d->%d, B %d->%d", writesA, docA.writes.Load(), writesB, docB.writes.Load())
	}
}

func TestConcurrentAccess(t *testing.T) {
	ctx := context.Background()
	for _, tc := range testStores(t) {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.store
			var wg sync.WaitGroup
			for g := range 8 {
				wg.Add(1)
				go func(id int) {
					defer wg.Done()
					for i := range 10 {
						k := fmt.Sprintf("c/%d/%02d", id, i)
						if err := s.Put(ctx, k, []byte(k)); err != nil {
							t.Errorf("Put(%s): %v", k, err)
							return
						}
						if _, err := s.Scan(ctx, memory.ScanOptions{Prefix: "c/", Limit: 5}); err != nil {
							t.Errorf("Scan: %v", err)
							return
						}
					}
				}(g)
			}
			wg.Wait()
			recs, err := s.Scan(ctx, memory.ScanOptions{Prefix: "c/"})
			if err != nil || len(recs) != 80 {
				t.Fatalf("concurrent Scan count = %d, %v; want 80", len(recs), err)
			}
		})
	}
}

func TestTornTailFromCrashedAppendIsDropped(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	fs, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := fs.Put(ctx, "e/1", []byte(`{"id":"e/1"}`)); err != nil {
		t.Fatal(err)
	}
	// A process killed mid-append leaves half a line behind.
	f, err := os.OpenFile(filepath.Join(dir, "memory.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"k":"e/2","v":"eyJp`); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := fs.Get(ctx, "e/1"); err != nil || string(got) != `{"id":"e/1"}` {
		t.Fatalf("Get after torn append = %q, %v", got, err)
	}
	if err := fs.Put(ctx, "e/3", []byte(`{"id":"e/3"}`)); err != nil {
		t.Fatalf("Put after torn append: %v", err)
	}
	recs, err := fs.Scan(ctx, memory.ScanOptions{})
	if err != nil || len(recs) != 2 || recs[0].Key != "e/1" || recs[1].Key != "e/3" {
		t.Fatalf("Scan after torn append = %+v, %v", recs, err)
	}
	// A complete last line that only lacks its newline is kept.
	f, err = os.OpenFile(filepath.Join(dir, "memory.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"k":"e/4","v":"e30="}`); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := fs.Put(ctx, "e/5", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if recs, err := fs.Scan(ctx, memory.ScanOptions{}); err != nil || len(recs) != 4 {
		t.Fatalf("Scan after unterminated line = %+v, %v", recs, err)
	}
}
