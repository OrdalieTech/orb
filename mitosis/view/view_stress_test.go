package view

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestStressViewTabsPrefsAndVersionCheck stresses mitosis/view with:
// - 45 tabs with decomposed Tab.Processes (parallel subagents + jobs)
// - Rapid show() / visibility flips via "visible" intent & concurrent tab mutations
// - Concurrent State.Prefs updates via prefs.set
// - version.check offline failure + online retry behavior
func TestStressViewTabsPrefsAndVersionCheck(t *testing.T) {
	numTabs := 45
	flipRounds := 200
	prefsWriters := 8
	prefsPerWriter := 40
	if testing.Short() || runtime.GOARCH == "wasm" {
		numTabs = 12
		flipRounds = 30
		prefsWriters = 4
		prefsPerWriter = 10
	}

	runtime.GC()
	var memBefore runtime.MemStats
	runtime.ReadMemStats(&memBefore)
	goroutinesBefore := runtime.NumGoroutine()
	startTotal := time.Now()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var emittedStates atomic.Int64
	var lastStateMu sync.Mutex
	var lastState State
	replies := make(chan map[string]any, 256)

	var online atomic.Bool
	var latestCalls atomic.Int64

	a := &App{
		ctx:        ctx,
		self:       "self-peer",
		visible:    true,
		asked:      map[*tab]bool{},
		refreshNow: make(chan struct{}, 1),
		machines:   []*machine{{id: "self-peer", state: "connected"}},
		o: Options{
			Name: "stress-view",
			Latest: func(context.Context) string {
				latestCalls.Add(1)
				if !online.Load() {
					return ""
				}
				return "0.99.0"
			},
			Emit: func(v any) {
				switch m := v.(type) {
				case map[string]any:
					if m["t"] == "reply" {
						select {
						case replies <- m:
						default:
						}
					}
				case json.RawMessage:
					var hdr struct {
						T string `json:"t"`
					}
					if json.Unmarshal(m, &hdr) == nil && hdr.T == "state" {
						var st State
						if json.Unmarshal(m, &st) == nil {
							emittedStates.Add(1)
							lastStateMu.Lock()
							lastState = st
							lastStateMu.Unlock()
						}
					}
				}
			},
		},
	}

	// 1. Populate 45 working tabs (so all stay in the working set) with decomposed Tab.Processes via
	// widget:activity wire records.
	a.mu.Lock()
	for i := range numTabs {
		wire := []activityWireRecord{
			{ID: fmt.Sprintf("t%d/a1", i), Source: "Orb", Kind: "agent", Title: "scout · inspect", Detail: fmt.Sprintf("read file-%d.go", i), State: "running"},
			{ID: fmt.Sprintf("t%d/a2", i), Source: "Orb", Kind: "agent", Title: "worker · build", Detail: "go test ./...", State: "queued"},
			{ID: fmt.Sprintf("t%d/j1", i), Source: "Orb", Kind: "process", Title: "make check", Detail: "running", State: "running"},
		}
		b, _ := json.Marshal(wire)
		tb := &tab{
			running: true,
			Tab: Tab{
				ID:    fmt.Sprintf("tab-%02d", i),
				Peer:  "self-peer",
				Title: fmt.Sprintf("Session %d", i),
				Busy:  true,
				Slots: []Slot{
					{Key: "widget:activity", Lines: []string{activitySlotPrefix + string(b)}},
				},
			},
		}
		tb.activityProcs, tb.Slots = extractActivityProcesses(tb.Slots)
		tb.info.Generation = "1"
		tb.info.Target.Session = tb.ID
		tb.info.Target.Revision = "1"
		a.tabs = append(a.tabs, tb)
	}
	a.flush()
	a.mu.Unlock()

	// Verify decomposed Tab.Processes on initial state snapshot.
	lastStateMu.Lock()
	snap := lastState
	lastStateMu.Unlock()
	if len(snap.Tabs) != numTabs {
		t.Fatalf("len(snap.Tabs) = %d, want %d", len(snap.Tabs), numTabs)
	}
	for i, tb := range snap.Tabs {
		if len(tb.Processes) != 3 {
			t.Fatalf("tab %d len(Processes) = %d, want 3", i, len(tb.Processes))
		}
	}

	// 2. Concurrent rapid flush()/visibility flips + prefs.set + tab mutations under load.
	var wg sync.WaitGroup

	// Rapid visibility flips + flush().
	wg.Add(1)
	go func() {
		defer wg.Done()
		for r := range flipRounds {
			on := r%2 == 0
			a.Do([]byte(fmt.Sprintf(`{"do":"visible","on":%v}`, on)))
		}
	}()

	// Concurrent State.Prefs updates via prefs.set.
	for w := range prefsWriters {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range prefsPerWriter {
				theme := "light"
				if (worker+i)%2 == 0 {
					theme = "dark"
				}
				scale := 0.8 + float64(i%5)*0.15
				a.Do([]byte(fmt.Sprintf(`{"do":"prefs.set","prefs":{"theme":%q,"font_scale":%.2f,"auto_update":%v}}`, theme, scale, i%2 == 0)))
			}
		}(w)
	}

	// Concurrent tab revision mutations + flush().
	wg.Add(1)
	go func() {
		defer wg.Done()
		for r := range flipRounds {
			a.mu.Lock()
			tb := a.tabs[r%numTabs]
			tb.info.Target.Revision = fmt.Sprintf("%d", r+2)
			a.flush()
			a.mu.Unlock()
		}
	}()

	wg.Wait()
	a.mu.Lock()
	a.flush()
	a.mu.Unlock()

	// Verify final Prefs state is valid.
	lastStateMu.Lock()
	finalState := lastState
	lastStateMu.Unlock()
	if finalState.Prefs.Theme != "dark" && finalState.Prefs.Theme != "light" {
		t.Fatalf("unexpected final Prefs.Theme = %q", finalState.Prefs.Theme)
	}
	if finalState.Prefs.FontScale < 0.75 || finalState.Prefs.FontScale > 1.6 {
		t.Fatalf("unexpected final Prefs.FontScale = %v", finalState.Prefs.FontScale)
	}

	// 3. version.check offline -> online retry behavior.
	online.Store(false)
	a.Do([]byte(`{"id":"vc-offline","do":"version.check"}`))
	select {
	case rep := <-replies:
		res, _ := rep["result"].(map[string]string)
		if res["latest"] != "" {
			t.Fatalf("offline version.check = %#v, want empty latest", rep)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for offline version.check reply")
	}

	online.Store(true)
	a.Do([]byte(`{"id":"vc-online","do":"version.check"}`))
	select {
	case rep := <-replies:
		res, _ := rep["result"].(map[string]string)
		if res["latest"] != "0.99.0" {
			t.Fatalf("online version.check = %#v, want 0.99.0", rep)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for online version.check reply")
	}

	cancel()
	time.Sleep(50 * time.Millisecond)
	runtime.GC()
	var memAfter runtime.MemStats
	runtime.ReadMemStats(&memAfter)
	goroutinesAfter := runtime.NumGoroutine()

	elapsed := time.Since(startTotal)
	t.Logf("View stress (%d tabs, %d flips, %d prefs.set): emittedStates=%d, latestCalls=%d, total=%v, goroutines=%d->%d (delta=%+d), totalAlloc=%.2fMB",
		numTabs, flipRounds, prefsWriters*prefsPerWriter,
		emittedStates.Load(), latestCalls.Load(), elapsed,
		goroutinesBefore, goroutinesAfter, goroutinesAfter-goroutinesBefore,
		float64(memAfter.TotalAlloc-memBefore.TotalAlloc)/(1024*1024))
}
