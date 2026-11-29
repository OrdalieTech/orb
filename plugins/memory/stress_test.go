package memory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHardViewCap1000TurnsNoCompactor(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	for i := 0; i < 1000; i++ {
		_, err := AppendTurn(ctx, st, Turn{
			Session: "s1",
			Peer:    "mac",
			User:    fmt.Sprintf("turn %d: %s", i, strings.Repeat("alpha ", 40)),
			Talk:    fmt.Sprintf("reply %d: %s", i, strings.Repeat("beta ", 40)),
			TS:      base.Add(time.Duration(i) * time.Minute),
		})
		if err != nil {
			t.Fatalf("AppendTurn %d: %v", i, err)
		}
	}

	view, err := BuildView(ctx, st, DefaultViewBytes)
	if err != nil {
		t.Fatalf("BuildView: %v", err)
	}
	rendered := view.Render()
	if view.Bytes != len(rendered) {
		t.Fatalf("view.Bytes (%d) != len(Render()) (%d)", view.Bytes, len(rendered))
	}
	if view.Bytes > DefaultViewBytes {
		t.Fatalf("HARD CAP VIOLATED: %d > %d", view.Bytes, DefaultViewBytes)
	}
	if view.OmittedCount == 0 || !strings.Contains(rendered, "earlier items — use memory(search/zoom)") {
		t.Fatalf("expected omission header when capping 1000 turns")
	}
}

func TestHardViewCapFailingCompactor(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	for i := 0; i < 60; i++ {
		_, _ = AppendTurn(ctx, st, Turn{
			Session: "s1",
			User:    fmt.Sprintf("msg %d %s", i, strings.Repeat("q", 300)),
			TS:      base.Add(time.Duration(i) * time.Minute),
		})
	}

	comp := NewCompactor(st, func(_ context.Context, _, _ string) (string, error) {
		return "", errors.New("http 429")
	}, CompactorOptions{})
	_, _ = comp.CompactOnce(ctx, MinViewBytes, 4)

	view, err := BuildView(ctx, st, MinViewBytes)
	if err != nil {
		t.Fatalf("BuildView: %v", err)
	}
	if view.Bytes > MinViewBytes {
		t.Fatalf("HARD CAP VIOLATED with failing compactor: %d > %d", view.Bytes, MinViewBytes)
	}
}

func TestConcurrentCompactorsLeaseRace(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	for i := 0; i < 8; i++ {
		_, _ = AppendTurn(ctx, st, Turn{
			Session: "s1",
			User:    fmt.Sprintf("item %d %s", i, strings.Repeat("m", 200)),
			TS:      base.Add(time.Duration(i) * time.Minute),
		})
	}

	var inFlight atomic.Int32
	var maxConcurrent atomic.Int32
	var wg sync.WaitGroup

	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			comp := NewCompactor(st, func(_ context.Context, _, _ string) (string, error) {
				cur := inFlight.Add(1)
				for {
					prev := maxConcurrent.Load()
					if cur <= prev || maxConcurrent.CompareAndSwap(prev, cur) {
						break
					}
				}
				time.Sleep(5 * time.Millisecond)
				inFlight.Add(-1)
				return fmt.Sprintf("summary by %d", id), nil
			}, CompactorOptions{Owner: fmt.Sprintf("worker-%d", id)})
			_, _ = comp.CompactForce(ctx, DefaultViewBytes, 1)
		}(g)
	}
	wg.Wait()

	// Note: MemoryStore.Get+Put isn't CAS-atomic across goroutines, so this primarily verifies
	// zero data races under -race and clean lease acquisition/release.
	if maxConcurrent.Load() == 0 {
		t.Fatalf("expected at least 1 compactor call to run")
	}
}

func TestBoundedSearchLargeScale(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	for i := 0; i < 2000; i++ {
		msg := fmt.Sprintf("regular turn %d", i)
		if i == 1995 {
			msg = "needle-in-haystack deployment checklist"
		}
		_, _ = AppendTurn(ctx, st, Turn{
			Session: "s1",
			User:    msg,
			TS:      base.Add(time.Duration(i) * time.Second),
		})
	}

	hits, err := Search(ctx, st, "needle-in-haystack", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(hits) != 1 || !strings.Contains(hits[0].Snippet, "needle-in-haystack") {
		t.Fatalf("expected 1 hit for needle-in-haystack, got %+v", hits)
	}
}

func TestMitosisVaultCapLargeScale(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	for i := 0; i < 500; i++ {
		_, _ = AppendTurn(ctx, st, Turn{
			Session: "s1",
			User:    fmt.Sprintf("turn-%d %s", i, strings.Repeat("z", 1024)),
			TS:      base.Add(time.Duration(i) * time.Second),
		})
	}

	const capBytes = 64 * 1024
	sh := Shared{Store: st, MaxVaultBytes: capBytes, RecentTurns: 200}
	exported, err := sh.Shareable(ctx)
	if err != nil {
		t.Fatalf("Shareable: %v", err)
	}
	total := 0
	for k, v := range exported {
		total += len(k) + len(v) + 8
	}
	if total > capBytes {
		t.Fatalf("Shareable exceeded MaxVaultBytes: %d > %d", total, capBytes)
	}
	if len(exported) > 200 {
		t.Fatalf("Shareable exceeded RecentTurns cap: %d > 200", len(exported))
	}
}
