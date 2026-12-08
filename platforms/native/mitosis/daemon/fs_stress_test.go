package daemon

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/mitosis"
)

// TestStressHostFSFind2000Files builds a 2,000-file nested scratch tree and runs
// concurrent host.fs.find queries against it, measuring latency, throughput, allocs,
// and goroutine leaks.
func TestStressHostFSFind2000Files(t *testing.T) {
	numFiles := 2000
	workers := 8
	queriesPerWorker := 20
	if testing.Short() {
		numFiles = 200
		workers = 4
		queriesPerWorker = 5
	}

	s, p, _ := newTestFSService(t)
	ctx := t.Context()

	scratchRoot, err := os.MkdirTemp("", "orb-stress-mitosis-fs-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(scratchRoot) })

	// Create 2,000 files across 40 subdirectories (depth 2-3).
	for d := range 40 {
		dir := filepath.Join(scratchRoot, fmt.Sprintf("pkg-%02d", d/4), fmt.Sprintf("mod-%02d", d))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for i := range numFiles {
		d := i % 40
		rel := filepath.Join(fmt.Sprintf("pkg-%02d", d/4), fmt.Sprintf("mod-%02d", d), fmt.Sprintf("file_%04d.go", i))
		if err := os.WriteFile(filepath.Join(scratchRoot, rel), []byte("package stress\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	runtime.GC()
	var memBefore runtime.MemStats
	runtime.ReadMemStats(&memBefore)
	goroutinesBefore := runtime.NumGoroutine()
	start := time.Now()

	queries := []string{fmt.Sprintf("file_%04d.go", numFiles-1), "file_0042", "mod-15", "pkg-03/mod-12", ""}
	var totalMatches atomic.Int64
	var wg sync.WaitGroup

	for w := range workers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for q := range queriesPerWorker {
				query := queries[(worker+q)%len(queries)]
				raw, err := s.host(ctx, p, "host.fs.find", mitosis.JSON(map[string]any{
					"root":  scratchRoot,
					"query": query,
					"limit": 50,
				}))
				if err != nil {
					t.Errorf("host.fs.find(%q): %v", query, err)
					return
				}
				var res struct {
					Root    string        `json:"root"`
					Matches []fsFindMatch `json:"matches"`
				}
				if err := json.Unmarshal(raw, &res); err != nil {
					t.Errorf("unmarshal: %v", err)
					return
				}
				if len(res.Matches) == 0 {
					t.Errorf("host.fs.find(%q) returned 0 matches", query)
					return
				}
				totalMatches.Add(int64(len(res.Matches)))
			}
		}(w)
	}
	wg.Wait()

	elapsed := time.Since(start)
	runtime.GC()
	var memAfter runtime.MemStats
	runtime.ReadMemStats(&memAfter)
	goroutinesAfter := runtime.NumGoroutine()

	totalQueries := workers * queriesPerWorker
	t.Logf("host.fs.find stress (%d files, %d concurrent queries): total=%v (%.1f q/s, avg=%v/q), matches=%d, goroutines=%d->%d (delta=%+d), totalAlloc=%.2fMB",
		numFiles, totalQueries, elapsed,
		float64(totalQueries)/elapsed.Seconds(), elapsed/time.Duration(totalQueries),
		totalMatches.Load(), goroutinesBefore, goroutinesAfter, goroutinesAfter-goroutinesBefore,
		float64(memAfter.TotalAlloc-memBefore.TotalAlloc)/(1024*1024))
}
