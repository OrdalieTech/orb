package sqlite

import (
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

	"github.com/OrdalieTech/orb/plugins/memory"
)

func TestStressSQLiteConcurrentHammerAndReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(root, "orb.db")
	db, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	store := db.Memory("stress")
	shared := memory.Shared{Store: store}

	const workers = 8
	const turnsPerWorker = 20
	const totalTurns = workers * turnsPerWorker

	var errCount atomic.Int64
	var firstErrMu sync.Mutex
	var firstErr error
	recordErr := func(err error) {
		if err == nil {
			return
		}
		errCount.Add(1)
		firstErrMu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		firstErrMu.Unlock()
	}

	var wg sync.WaitGroup
	// 1. Concurrent AppendTurn goroutines.
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(wid int) {
			defer wg.Done()
			for i := 0; i < turnsPerWorker; i++ {
				if _, err := memory.AppendTurn(ctx, store, memory.Turn{
					Session: "stress-sess",
					Peer:    fmt.Sprintf("peer%d", wid),
					User:    fmt.Sprintf("worker-%d turn-%d 日本語🚀", wid, i),
					Work:    fmt.Sprintf("work-%d-%d", wid, i),
					Talk:    fmt.Sprintf("reply-%d-%d", wid, i),
				}); err != nil {
					recordErr(fmt.Errorf("AppendTurn(w=%d,i=%d): %w", wid, i, err))
					return
				}
			}
		}(w)
	}

	// 2. Concurrent PutNode, ProfileSet, and Shared.MergeShared goroutines.
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(wid int) {
			defer wg.Done()
			for i := 0; i < 15; i++ {
				ts := time.Now().UTC()
				if err := memory.PutNode(ctx, store, memory.SummaryNode{
					Level:   1,
					FirstTS: ts,
					LastTS:  ts,
					Text:    fmt.Sprintf("node-%d-%d 🚀", wid, i),
					TS:      ts,
				}); err != nil {
					recordErr(fmt.Errorf("PutNode: %w", err))
				}
				if _, err := memory.ProfileSet(ctx, store, fmt.Sprintf("prof-%d", wid), fmt.Sprintf("val-%d-%d", wid, i)); err != nil {
					recordErr(fmt.Errorf("ProfileSet: %w", err))
				}
				key := memory.NewNodeKey(2, ts)
				rawNode, _ := json.Marshal(memory.SummaryNode{
					ID:      key,
					Level:   2,
					FirstTS: ts,
					LastTS:  ts,
					Text:    fmt.Sprintf("merged-node-%d-%d", wid, i),
					TS:      ts,
				})
				if _, err := shared.MergeShared(ctx, []map[string]json.RawMessage{{
					key: rawNode,
				}}, false, nil); err != nil {
					recordErr(fmt.Errorf("MergeShared: %w", err))
				}
			}
		}(w)
	}
	wg.Wait()

	if errCount.Load() > 0 {
		t.Fatalf("concurrent SQLite hammer had %d errors; first: %v", errCount.Load(), firstErr)
	}

	turnCount, err := memory.CountPrefix(ctx, store, memory.PrefixTurn)
	if err != nil || turnCount != totalTurns {
		t.Fatalf("turn count = %d, %v; want %d", turnCount, err, totalTurns)
	}

	// BuildView + Compactor pass on SQLite store.
	comp := memory.NewCompactor(store, func(_ context.Context, _, input string) (string, error) {
		return "summary: " + memory.TruncateUTF8(strings.ReplaceAll(input, "\n", " "), 80), nil
	}, memory.CompactorOptions{Owner: "stress-owner"})
	if _, err := comp.CompactOnce(ctx, memory.MinViewBytes, 2); err != nil {
		t.Fatalf("CompactOnce: %v", err)
	}
	viewBefore, err := memory.BuildView(ctx, store, memory.DefaultViewBytes)
	if err != nil || len(viewBefore.Items) == 0 {
		t.Fatalf("BuildView before close = %v, %v", viewBefore, err)
	}

	// Snapshot all records before close.
	before, err := store.Scan(ctx, memory.ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// Close and reopen SQLite DB.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db2, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db2.Close() }()
	store2 := db2.Memory("stress")

	after, err := store2.Scan(ctx, memory.ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("record count after reopen = %d, want %d", len(after), len(before))
	}
	for i := range before {
		if before[i].Key != after[i].Key || string(before[i].Value) != string(after[i].Value) {
			t.Fatalf("mismatch at %d: %q != %q", i, before[i].Key, after[i].Key)
		}
	}
}
