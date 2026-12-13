package view

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

// Regression tests for remote-session switching, wake-on-send, and compacted-offset snapshots:
// ensures switching between remote tabs or sending a prompt on an asleep remote session never
// wipes the visible transcript cache.

func TestRemoteReopenAndCompactedSnapshotNeverWipesTranscript(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var mu sync.Mutex
	var emittedRows [][]json.RawMessage
	subscribeCount := 0
	lastOffset := ""

	userMsg := json.RawMessage(`{"role":"user","content":[{"type":"text","text":"hello remote"}]}`)
	assistantMsg := json.RawMessage(`{"role":"assistant","content":[{"type":"text","text":"hi from server"}]}`)

	app := New(ctx, Options{
		Name: "iPhone Duo",
		CWD:  "/workspace",
		Call: func(_ context.Context, method string, params, result any) error {
			if method == "status" {
				raw, _ := json.Marshal(map[string]any{
					"peer_id":     "self-iphone",
					"peers":       []string{"peer-srv"},
					"peer_states": map[string]string{"peer-srv": "connected"},
					"peer_names":  map[string]string{"peer-srv": "ordalie-lab-3"},
				})
				return json.Unmarshal(raw, result)
			}
			if method != "remote" {
				return nil
			}
			pb, _ := json.Marshal(params)
			var req struct {
				PeerID string          `json:"peer_id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			_ = json.Unmarshal(pb, &req)
			switch req.Method {
			case "events.subscribe":
				var q struct {
					Offset string `json:"offset"`
					Tail   int    `json:"tail"`
				}
				_ = json.Unmarshal(req.Params, &q)
				mu.Lock()
				subscribeCount++
				lastOffset = q.Offset
				mu.Unlock()
				// If a stale offset > 0 is requested on a compacted session, server returns empty.
				if q.Offset != "" {
					raw, _ := json.Marshal(map[string]any{
						"messages": []json.RawMessage{},
						"cursor":   "cur-empty",
						"from":     0,
					})
					return json.Unmarshal(raw, result)
				}
				raw, _ := json.Marshal(map[string]any{
					"messages": []json.RawMessage{userMsg, assistantMsg},
					"cursor":   "cur-1",
					"from":     0,
				})
				return json.Unmarshal(raw, result)
			}
			return nil
		},
		Emit: func(m any) {
			b, _ := json.Marshal(m)
			var env struct {
				T    string            `json:"t"`
				Rows []json.RawMessage `json:"rows"`
			}
			if json.Unmarshal(b, &env) == nil && env.T == "rows" {
				mu.Lock()
				emittedRows = append(emittedRows, env.Rows)
				mu.Unlock()
			}
		},
	})

	// Seed a remote tab whose earlier host.read loaded messages starting at offset 180.
	app.mu.Lock()
	tab := &tab{
		a:       app,
		Tab:     Tab{ID: "tab-remote", Peer: "peer-srv", Where: "ordalie-lab-3", Remote: true, Online: true, Loaded: true},
		session: "sess-1",
		from:    180,
		watched: true,
		follows: true,
		running: true,
		done:    make(chan struct{}),
		wake:    make(chan struct{}, 1),
	}
	tab.tr.load([]json.RawMessage{userMsg, assistantMsg}, 180)
	tab.info.Waits = true
	app.tabs = append(app.tabs, tab)
	app.flush()
	app.mu.Unlock()

	// Snapshot with stale offset 180 gets empty page from compacted server: must NOT wipe items!
	ok := tab.snapshot()
	if !ok {
		t.Fatal("snapshot returned false on compacted offset")
	}
	app.mu.Lock()
	itemsAfterFirst := len(tab.tr.items)
	fromAfterFirst := tab.from
	app.mu.Unlock()
	if itemsAfterFirst == 0 {
		t.Fatal("transcript was wiped to 0 items when compacted offset returned empty messages")
	}
	if fromAfterFirst != -1 {
		t.Fatalf("expected tab.from reset to -1 for tail recovery, got %d", fromAfterFirst)
	}

	// Next snapshot fetches cleanly from tail (offset == "") and restores full messages.
	if !tab.snapshot() {
		t.Fatal("tail recovery snapshot failed")
	}
	app.mu.Lock()
	itemsAfterSecond := len(tab.tr.items)
	app.mu.Unlock()
	if itemsAfterSecond != 2 {
		t.Fatalf("expected 2 items after tail recovery, got %d", itemsAfterSecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if lastOffset != "" || subscribeCount < 2 {
		t.Fatalf("expected second subscribe from tail (offset=''), got count=%d lastOffset=%q", subscribeCount, lastOffset)
	}
	for i, batch := range emittedRows {
		if len(batch) == 0 {
			t.Fatalf("emitted empty row wipe at patch #%d", i)
		}
	}
}

func TestRemoteSwitchPreservesRowsAcrossBudget(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var mu sync.Mutex
	rowCounts := map[string]int{}

	app := New(ctx, Options{
		Name: "iPhone Duo",
		CWD:  "/workspace",
		Call: func(_ context.Context, method string, params, result any) error {
			if method == "status" {
				raw, _ := json.Marshal(map[string]any{"peer_id": "self-iphone"})
				return json.Unmarshal(raw, result)
			}
			return nil
		},
		Emit: func(m any) {
			b, _ := json.Marshal(m)
			var env struct {
				T    string            `json:"t"`
				Tab  string            `json:"tab"`
				At   int               `json:"at"`
				Rows []json.RawMessage `json:"rows"`
			}
			if json.Unmarshal(b, &env) == nil && env.T == "rows" {
				mu.Lock()
				rowCounts[env.Tab] = env.At + len(env.Rows)
				mu.Unlock()
			}
		},
	})

	msg := json.RawMessage(`{"role":"user","content":[{"type":"text","text":"kept message"}]}`)
	app.mu.Lock()
	app.visible = true
	for _, id := range []string{"t1", "t2", "t3"} {
		tb := &tab{
			a:       app,
			Tab:     Tab{ID: id, Peer: "peer-srv", Online: true, Loaded: true},
			session: "s-" + id,
			running: true,
			done:    make(chan struct{}),
			wake:    make(chan struct{}, 1),
		}
		tb.tr.load([]json.RawMessage{msg}, 0)
		app.tabs = append(app.tabs, tb)
	}
	app.mu.Unlock()

	for _, id := range []string{"t1", "t2", "t3", "t1", "t2"} {
		b, _ := json.Marshal(map[string]any{"do": "show", "tabs": []string{id}})
		app.Do(b)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		c1, c2, c3 := rowCounts["t1"], rowCounts["t2"], rowCounts["t3"]
		mu.Unlock()
		if c1 > 0 && c2 > 0 && c3 > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	t.Fatalf("expected all switched tabs to keep rows, got %v", rowCounts)
}
