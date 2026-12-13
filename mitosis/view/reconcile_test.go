package view

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/OrdalieTech/orb/mitosis"
)

func TestCatalogRecoversAfterLostSecondPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &machine{id: "remote", state: "connected"}
		pass := 0
		a := &App{ctx: t.Context(), machines: []*machine{m}, o: Options{Emit: func(any) {}, Call: func(_ context.Context, _ string, params, result any) error {
			q := params.(map[string]any)["params"].(map[string]string)
			if q["digest"] != "" {
				t.Error("first page digest short-circuited the whole catalog")
			}
			if q["cursor"] == "" {
				return json.Unmarshal([]byte(`{"cursor":"2","digest":"fixed","items":[{"session_id":"new"}]}`), result)
			}
			if pass == 1 {
				return mitosis.Fail("unavailable")
			}
			return json.Unmarshal([]byte(fmt.Sprintf(`{"items":[{"session_id":"old","name":"name%d"}]}`, pass)), result)
		}}}
		for pass = 0; pass < 3; pass++ {
			a.mu.Lock()
			if pass == 2 {
				_, _ = a.now(intent{Do: "threads.sync", Machine: m.id})
			} else {
				a.readCatalog(m)
			}
			a.mu.Unlock()
			synctest.Wait()
			machines, _ := a.machinesState()
			if machines[0].Reading || machines[0].Stale != (pass == 1) || len(m.threads) != 2 || m.threads[1].title != []string{"name0", "name0", "name2"}[pass] {
				t.Fatalf("pass %d: %+v", pass, m)
			}
		}
	})
}

func TestDelayedReplayCannotReplaceAnotherSession(t *testing.T) {
	a := &App{ctx: t.Context(), o: Options{Emit: func(any) {}}}
	tb := &tab{a: a, session: "first", cursor: "before"}
	a.o.Call = func(_ context.Context, _ string, _ any, result any) error {
		a.mu.Lock()
		tb.session, tb.cursor = "second", "current"
		a.mu.Unlock()
		return json.Unmarshal([]byte(`{"cursor":"late","messages":[{"role":"user","content":"wrong"}],"events":[{"data":{"type":"agent_start"}}]}`), result)
	}
	for _, run := range []func() bool{tb.snapshot, func() bool { return tb.events(true) }} {
		tb.session, tb.cursor = "first", "before"
		run()
		if tb.cursor != "current" || tb.Busy || len(tb.tr.items) > 0 {
			t.Fatal("late response crossed sessions")
		}
	}
}

func TestNewSessionDoesNotInheritReopenBackoff(t *testing.T) {
	a := &App{ctx: t.Context(), machines: []*machine{{id: "peer"}}, o: Options{Emit: func(any) {}}}
	tb := &tab{a: a, Tab: Tab{Peer: "peer"}, running: true, session: "old"}
	tb.info.Target.Session = "old"
	a.o.Call = func(_ context.Context, _ string, params, result any) error {
		p := params.(map[string]any)
		if call, ok := p["params"].(mitosis.AgentCall); ok && call.Method == "session.new" {
			// The runtime has already switched when the follower looks for the old session.
			tb.describe()
			tb.reopen("")
			return json.Unmarshal([]byte(`{"session_id":"new"}`), result)
		}
		return mitosis.Fail("not_found")
	}
	tb.call("session.new", struct{}{})
	if tb.session != "new" || tb.gone || !tb.nextTry.IsZero() || tb.Status != "" {
		t.Fatalf("session %q: gone=%v retry=%v status=%q", tb.session, tb.gone, tb.nextTry, tb.Status)
	}
}

func TestCatalogRefreshTracksOnlyChangedPeer(t *testing.T) {
	for _, ms := range []int{20, 100, 300, 800} {
		t.Run(fmt.Sprint(ms), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var peers []string
				states := map[string]string{}
				for i := range 19 {
					id := fmt.Sprintf("peer%d", i)
					peers = append(peers, id)
					states[id] = "connected"
				}
				status := mitosis.JSON(map[string]any{"peer_id": "self", "peers": peers, "peer_names": states, "peer_states": states})
				var reads, active, peak atomic.Int32
				delay := time.Duration(ms) * time.Millisecond
				a := &App{ctx: t.Context(), visible: true, asked: map[*tab]bool{}, o: Options{Emit: func(any) {}, Call: func(_ context.Context, method string, params, result any) error {
					if method == "status" {
						return json.Unmarshal(status, result)
					}
					p := params.(map[string]any)
					if p["method"] == "host.sessions" {
						reads.Add(1)
						if p["peer_id"] == peers[0] {
							n := active.Add(1)
							peak.Store(max(peak.Load(), n))
							defer active.Add(-1)
						}
					}
					time.Sleep(delay)
					return nil
				}}}
				a.refresh(true)
				time.Sleep(delay)
				synctest.Wait()
				if reads.Swap(0) != 20 {
					t.Fatal("cold load did not read every catalog")
				}
				tb := &tab{a: a, Tab: Tab{Peer: peers[0]}}
				a.tabs = []*tab{tb}
				end := func() {
					a.mu.Lock()
					tb.ended = true
					a.alert()
					a.mu.Unlock()
					a.refresh(false)
					synctest.Wait()
				}
				end()
				time.Sleep(delay)
				synctest.Wait()
				one := reads.Swap(0)
				for range 5 {
					end()
				}
				time.Sleep(2 * delay)
				synctest.Wait()
				t.Logf("one turn: %d reads; five concurrent invalidations: %d reads, peak %d", one, reads.Load(), peak.Load())
				if one != 1 || reads.Load() != 2 || peak.Load() != 1 {
					t.Error("refresh fanned out, overlapped or lost latest invalidation")
				}
				time.Sleep(time.Minute + time.Second)
				reads.Store(0)
				a.refresh(false)
				time.Sleep(delay)
				synctest.Wait()
				if reads.Load() != 20 {
					t.Fatalf("periodic recovery read %d catalogs", reads.Load())
				}
			})
		})
	}
}
