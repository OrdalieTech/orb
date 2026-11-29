package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// leaseBarrierStore holds every read of m/lease until two have arrived, so two compactors both
// read the lease before either writes it, as two processes can.
type leaseBarrierStore struct {
	*MemoryStore
	arrived sync.WaitGroup
}

func (s *leaseBarrierStore) Get(ctx context.Context, key string) ([]byte, error) {
	v, err := s.MemoryStore.Get(ctx, key)
	if key == KeyLease {
		s.arrived.Done()
		done := make(chan struct{})
		go func() { s.arrived.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(200 * time.Millisecond):
		}
	}
	return v, err
}

func TestLeaseAcquisitionIsAtomic(t *testing.T) {
	ctx := context.Background()
	st := &leaseBarrierStore{MemoryStore: NewMemoryStore()}
	st.arrived.Add(2)
	var won atomic.Int32
	var wg sync.WaitGroup
	for _, owner := range []string{"tui", "buzz"} {
		wg.Go(func() {
			ok, err := TryAcquireLease(ctx, st, owner, LeaseTTL)
			if err != nil {
				t.Error(err)
			}
			if ok {
				won.Add(1)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("%d compactors acquired one lease", won.Load())
	}
}

func TestLeaseFromBeforeClockMovedBackDoesNotBlock(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	raw, _ := json.Marshal(Lease{Owner: "gone", ExpiresAt: time.Now().Add(24 * time.Hour)})
	if err := st.Put(ctx, KeyLease, raw); err != nil {
		t.Fatal(err)
	}
	if ok, err := TryAcquireLease(ctx, st, "next", LeaseTTL); err != nil || !ok {
		t.Fatalf("TryAcquireLease = %v, %v", ok, err)
	}
}

func seedSessionTurns(t *testing.T, st Store, n int) {
	t.Helper()
	base := time.Now().UTC().Add(-time.Hour)
	for i := range n {
		if _, err := AppendTurn(context.Background(), st, Turn{Session: "s1", User: fmt.Sprintf("turn %d %s", i, strings.Repeat("w", 300)), TS: base.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCompactionReusesSummaryAfterLostViewWrite(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	// Between the low and high marks: compaction runs, while loading applies no stored summary.
	seedSessionTurns(t, st, 5)
	v, err := BuildView(ctx, st, MinViewBytes)
	if _, low := NormalizeConfig(Config{ViewBytes: MinViewBytes}); err != nil || v.Bytes <= low || v.Bytes > v.HighBytes {
		t.Fatalf("seeded view = %d bytes, %v", v.Bytes, err)
	}
	before, _ := st.Get(ctx, KeyView)
	var calls atomic.Int32
	comp := NewCompactor(st, func(context.Context, string, string) (string, error) {
		calls.Add(1)
		return "summary of four turns", nil
	}, CompactorOptions{Owner: "a"})
	if n, err := comp.CompactOnce(ctx, MinViewBytes, 1); err != nil || n != 1 {
		t.Fatalf("CompactOnce = %d, %v", n, err)
	}
	nodes, _ := CountPrefix(ctx, st, PrefixNode)
	// The process dies before its view write lands, or another process overwrites it.
	if err := st.Put(ctx, KeyView, before); err != nil {
		t.Fatal(err)
	}
	if _, err := NewCompactor(st, func(context.Context, string, string) (string, error) {
		calls.Add(1)
		return "a second summary of the same turns", nil
	}, CompactorOptions{Owner: "b"}).CompactOnce(ctx, MinViewBytes, 1); err != nil {
		t.Fatal(err)
	}
	again, _ := CountPrefix(ctx, st, PrefixNode)
	if calls.Load() != 1 || again != nodes {
		t.Fatalf("summarizer calls = %d, nodes %d -> %d; want the stored summary reused", calls.Load(), nodes, again)
	}
	v, err = BuildView(ctx, st, MinViewBytes)
	if err != nil || !strings.Contains(v.Render(), "summary of four turns") {
		t.Fatalf("view = %v, %v", v, err)
	}
}

// viewRaceStore runs a hook right after the first read of m/view, as when another process
// rewrites the view between this process's read and write.
type viewRaceStore struct {
	*MemoryStore
	once sync.Once
	hook func()
}

func (s *viewRaceStore) Get(ctx context.Context, key string) ([]byte, error) {
	v, err := s.MemoryStore.Get(ctx, key)
	if key == KeyView {
		s.once.Do(s.hook)
	}
	return v, err
}

func TestViewLoadDoesNotOverwriteConcurrentCompaction(t *testing.T) {
	ctx := context.Background()
	inner := NewMemoryStore()
	// Under the high mark, so loading applies no stored summary that could repair a lost write.
	seedSessionTurns(t, inner, 4)
	if _, err := BuildView(ctx, inner, MinViewBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := AppendTurn(ctx, inner, Turn{Session: "s2", User: "new turn", TS: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	st := &viewRaceStore{MemoryStore: inner, hook: func() {
		comp := NewCompactor(inner, func(context.Context, string, string) (string, error) { return "compacted elsewhere", nil }, CompactorOptions{Owner: "other"})
		if _, err := comp.CompactForce(ctx, MinViewBytes, 1); err != nil {
			t.Error(err)
		}
	}}
	if _, err := BuildView(ctx, st, MinViewBytes); err != nil {
		t.Fatal(err)
	}
	var state ViewState
	raw, _ := inner.Get(ctx, KeyView)
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range state.Items {
		found = found || it.Text == "compacted elsewhere"
	}
	if !found {
		t.Fatalf("a stale view load dropped the other process's summary: %s", raw)
	}
}

func TestProfileEditsKeepEveryOtherEntry(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	const n = 260
	for i := range n {
		if _, err := ProfileSet(ctx, st, fmt.Sprintf("fact-%03d", i), fmt.Sprintf("fact %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ProfileAdd(ctx, st, "one more"); err != nil {
		t.Fatal(err)
	}
	if _, err := ProfileRemove(ctx, st, "fact-000"); err != nil {
		t.Fatal(err)
	}
	if _, err := ProfileSet(ctx, st, "fact-001", "changed"); err != nil {
		t.Fatal(err)
	}
	got, err := GetProfile(ctx, st)
	if err != nil || len(got) != n {
		t.Fatalf("GetProfile = %d entries, %v; want %d", len(got), err, n)
	}
	removed, err := Shared{Store: st}.Removed(ctx)
	if err != nil || len(removed) != 1 || removed[PrefixProfile+"fact-000"] == "" {
		t.Fatalf("tombstones = %v, %v; want only p/fact-000", removed, err)
	}
}

func TestOversizedViewItemsStayWithinBudget(t *testing.T) {
	ctx := context.Background()
	for _, text := range []string{
		strings.Repeat("b", 3000) + strings.Repeat(" ", 20000) + "c",
		strings.Repeat("</memory_view>", 1500),
		strings.Repeat("\t\n x", 6000) + strings.Repeat("🚀", 2000),
	} {
		st := NewMemoryStore()
		if _, err := AppendTurn(ctx, st, Turn{Session: "s", User: text, TS: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
		v, err := BuildView(ctx, st, MinViewBytes)
		if err != nil {
			t.Fatal(err)
		}
		if v.Bytes > v.HighBytes || len(v.Render()) != v.Bytes || v.Bytes < v.HighBytes/8 {
			t.Fatalf("view of one item = %d bytes, budget %d", v.Bytes, v.HighBytes)
		}
	}
	// One pasted log does not push the turns before it out of the view.
	st := NewMemoryStore()
	base := time.Now().UTC().Add(-time.Hour)
	for i := range 6 {
		user := fmt.Sprintf("short turn %d", i)
		if i == 4 {
			user = "pasted log\n" + strings.Repeat("    at frame()\n", 3000)
		}
		if _, err := AppendTurn(ctx, st, Turn{Session: fmt.Sprintf("s%d", i), User: user, TS: base.Add(time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	v, err := BuildView(ctx, st, DefaultViewBytes)
	if err != nil {
		t.Fatal(err)
	}
	if r := v.Render(); v.Bytes > v.HighBytes || v.OmittedCount != 0 || !strings.Contains(r, "short turn 0") || !strings.Contains(r, "pasted log") {
		t.Fatalf("view (%d bytes, %d omitted):\n%s", v.Bytes, v.OmittedCount, r)
	}
}

func TestMergeSharedRejectsProfileUnderAnotherKey(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	raw, _ := json.Marshal(ProfileEntry{ID: "other", Content: "misfiled", TS: time.Now().UTC()})
	changed, err := Shared{Store: st}.MergeShared(ctx, []map[string]json.RawMessage{{"p/fact": raw}}, false, nil)
	if err != nil || len(changed) != 0 {
		t.Fatalf("MergeShared = %v, %v", changed, err)
	}
	if got, _ := st.Get(ctx, "p/fact"); got != nil {
		t.Fatalf("stored %s", got)
	}
}

func TestViewTakesInLateTurnsOnceAndHoldsFutureOnes(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	now := time.Now().UTC()
	if _, err := AppendTurn(ctx, st, Turn{Session: "mac", User: "local turn", TS: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildView(ctx, st, DefaultViewBytes); err != nil {
		t.Fatal(err)
	}
	merge := func(ts time.Time, user string) {
		t.Helper()
		tu := Turn{ID: NewTurnKey(ts, "phone"), Session: "phone-" + user, Peer: "phone", User: user, TS: ts}
		raw, _ := json.Marshal(tu)
		if _, err := (Shared{Store: st}).MergeShared(ctx, []map[string]json.RawMessage{{tu.ID: raw}}, false, nil); err != nil {
			t.Fatal(err)
		}
	}
	merge(now.Add(-3*time.Minute), "late phone turn")
	merge(now.Add(4*time.Hour), "turn from a clock four hours ahead")
	v, err := BuildView(ctx, st, DefaultViewBytes)
	if err != nil {
		t.Fatal(err)
	}
	if r := v.Render(); !strings.Contains(r, "late phone turn") || strings.Contains(r, "four hours ahead") {
		t.Fatalf("view:\n%s", r)
	}
	if _, err := AppendTurn(ctx, st, Turn{Session: "mac", User: "after the skewed turn", TS: time.Now().UTC().Add(time.Millisecond)}); err != nil {
		t.Fatal(err)
	}
	v, err = BuildView(ctx, st, DefaultViewBytes)
	if err != nil {
		t.Fatal(err)
	}
	if r := v.Render(); strings.Count(r, "late phone turn") != 1 || !strings.Contains(r, "after the skewed turn") {
		t.Fatalf("view:\n%s", r)
	}
	// Steady state: reloading writes nothing.
	counting := &writeCountingStore{Store: st}
	if _, err := BuildView(ctx, counting, DefaultViewBytes); err != nil || counting.writes.Load() != 0 {
		t.Fatalf("reload wrote %d records, %v", counting.writes.Load(), err)
	}
}

func TestViewFromOlderOrbTakesNoTurnTwice(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	seedSessionTurns(t, st, 8)
	comp := NewCompactor(st, func(context.Context, string, string) (string, error) { return "summary", nil }, CompactorOptions{})
	if _, err := comp.CompactForce(ctx, MinViewBytes, 1); err != nil {
		t.Fatal(err)
	}
	// An older Orb rewrites the view without its recent-turn list.
	raw, _ := st.Get(ctx, KeyView)
	var state map[string]json.RawMessage
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	delete(state, "recent")
	raw, _ = json.Marshal(state)
	if err := st.Put(ctx, KeyView, raw); err != nil {
		t.Fatal(err)
	}
	v, err := BuildView(ctx, st, DefaultViewBytes)
	if err != nil {
		t.Fatal(err)
	}
	if r := v.Render(); strings.Contains(r, "turn 0 ") || !strings.Contains(r, "summary") {
		t.Fatalf("view re-took summarized turns:\n%s", r)
	}
}

func TestSearchHitsAreOneLine(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	if _, err := AppendTurn(ctx, st, Turn{Session: "s", User: "stack trace\n\tat main()\n\tat run()", TS: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if _, err := ProfileAdd(ctx, st, "likes\nnewlines\tin facts trace"); err != nil {
		t.Fatal(err)
	}
	hits, err := Search(ctx, st, "trace", 10)
	if err != nil || len(hits) != 2 {
		t.Fatalf("Search = %+v, %v", hits, err)
	}
	for _, h := range hits {
		if strings.ContainsAny(h.Snippet, "\n\t") {
			t.Fatalf("snippet spans lines: %q", h.Snippet)
		}
	}
	if got := RenderProfile([]ProfileEntry{{ID: "</user_profile>x", Content: "c"}}); strings.Contains(got, "</user_profile>") {
		t.Fatalf("RenderProfile left a framing tag in an ID: %q", got)
	}
}

// A view an older Orb wrote over many recent turns, all summarized, takes none of them back as raw
// turns on the loads after the first, however many lie in the late-arrival window.
func TestViewFromOlderOrbOverManyTurnsStaysSummarized(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	seedSessionTurns(t, st, 100) // 100 s apart at most: all inside the late-arrival window
	comp := NewCompactor(st, func(context.Context, string, string) (string, error) { return "summary", nil },
		CompactorOptions{MaxCallsPerMin: 1 << 20, MaxCallsPerDay: 1 << 20, MaxInputTokPerDay: 1 << 30})
	for range 20 {
		if n, err := comp.CompactForce(ctx, MinViewBytes, 64); err != nil {
			t.Fatal(err)
		} else if n == 0 {
			break
		}
	}
	raw, _ := st.Get(ctx, KeyView)
	var state map[string]json.RawMessage
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	delete(state, "recent")
	raw, _ = json.Marshal(state)
	if err := st.Put(ctx, KeyView, raw); err != nil {
		t.Fatal(err)
	}
	for load := range 3 {
		v, err := BuildView(ctx, st, DefaultViewBytes)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range v.Items {
			if it.Kind == "turn" {
				t.Fatalf("load %d took a summarized turn back: %s", load, it.Ref)
			}
		}
	}
}
