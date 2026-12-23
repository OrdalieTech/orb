package view

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/OrdalieTech/orb/mitosis"
)

// A new tab's messages come beside its description: they show even while that is still on its way.
func TestFirstMessagesDoNotWaitForTheDescription(t *testing.T) {
	c := newClient()
	describe := make(chan struct{})
	a := New(t.Context(), Options{Emit: func(m any) { c.out <- mitosis.JSON(m) }, Call: func(ctx context.Context, method string, params, result any) error {
		reply := `{"peer_id":"me"}`
		if method == "remote" {
			reply = `{}`
			switch params.(map[string]any)["method"] {
			case "agent.describe":
				reply = `{"Items":[{"session_id":"s","title":"Tides","state":"idle"}]}`
			case "conversation.describe":
				select {
				case <-describe:
				case <-ctx.Done():
					return ctx.Err()
				}
				reply = `{"target":{"session_id":"s"},"waits":true,"entry_ids":["e1"]}`
			case "events.subscribe":
				if args := params.(map[string]any)["params"].(map[string]any); args["wait"] == true {
					<-ctx.Done() // nothing more happens in it
					return ctx.Err()
				}
				reply = `{"messages":[{"role":"user","content":"tides?","timestamp":1}],"from":0,"cursor":"c"}`
			}
		}
		return json.Unmarshal([]byte(reply), result)
	}})
	a.Do([]byte(`{"do":"hello","budget":4}`))
	a.Do([]byte(`{"do":"visible","on":true}`))
	c.until(t, "the running conversation", func() bool { return len(c.home) == 1 })
	a.Do([]byte(`{"id":"1","do":"open","key":"i:s"}`))
	c.until(t, "its tab", func() bool { return c.replies["1"] != nil })
	var opened struct{ Tab string }
	_ = json.Unmarshal(c.replies["1"], &opened)
	a.Do([]byte(`{"do":"show","tabs":["` + opened.Tab + `"]}`))
	c.until(t, "its messages before its description", func() bool { return len(c.rows[opened.Tab]) == 1 })
	close(describe)
	c.until(t, "the ids its description brings", func() bool { return c.rows[opened.Tab][0].EntryID == "e1" })
}

// Messages read again after others were sent elsewhere keep their own entries, whichever of the
// messages and the description comes first: an edit goes by them.
func TestMessagesKeepTheirEntriesWhicheverComesFirst(t *testing.T) {
	for _, slow := range []string{"conversation.describe", "events.subscribe"} {
		synctest.Test(t, func(t *testing.T) {
			a := &App{ctx: t.Context(), self: "me", asked: map[*tab]bool{}}
			a.o.Emit = func(any) {}
			a.o.Call = func(_ context.Context, _ string, params, result any) error {
				method := params.(map[string]any)["method"]
				if method == slow {
					synctest.Sleep(time.Second)
				}
				reply := `{"target":{"session_id":"s"},"waits":true,"entry_ids":["e0","e1","e2","e3"]}`
				if method == "events.subscribe" {
					reply = `{"messages":[{"role":"user","content":"m2","timestamp":1},{"role":"user","content":"m3","timestamp":2}],"from":2,"cursor":"c"}`
				}
				return json.Unmarshal([]byte(reply), result)
			}
			x := &tab{a: a, Tab: Tab{ID: "t", Peer: "me"}, session: "s", from: -1, running: true, stale: true, watched: true, wake: make(chan struct{}, 1), done: make(chan struct{})}
			x.tr.entryIDs = []string{"e0", "e1"}
			a.tabs = []*tab{x}
			x.step()
			if rows, _ := x.tr.rows(); len(rows) != 2 || rows[0].EntryID != "e2" || rows[1].EntryID != "e3" {
				t.Fatalf("%s last: %+v", slow, rows)
			}
		})
	}
}

// Home, which holds every row, gathers a run's steps; the run's end does not wait.
func TestHomeGathersTheStepsOfARun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		homes := 0
		var last string
		event := ""
		a := &App{ctx: t.Context(), self: "me", asked: map[*tab]bool{}, machines: []*machine{{id: "me", instances: []instance{{session: "s"}}}}}
		a.o.Emit = func(m any) {
			if raw, ok := m.(json.RawMessage); ok && string(raw[:8]) == `{"entrie` {
				homes++
				var h struct{ Entries []Entry }
				_ = json.Unmarshal(raw, &h)
				last = h.Entries[0].State + " " + h.Entries[0].Detail
			}
		}
		a.o.Call = func(_ context.Context, _ string, _, result any) error {
			return json.Unmarshal([]byte(`{"cursor":"c","events":[{"data":`+event+`}]}`), result)
		}
		x := &tab{a: a, Tab: Tab{ID: "t", Peer: "me", Loaded: true}, session: "s", cursor: "c", running: true, wake: make(chan struct{}, 1), done: make(chan struct{})}
		a.tabs = []*tab{x}
		send := func(e string) { event = e; x.events(true) }
		expect := func(what string, n int, row string) {
			t.Helper()
			a.mu.Lock() // which the timer sending Home holds
			defer a.mu.Unlock()
			if homes != n || last != row {
				t.Fatalf("%s: Home sent %d times, %q", what, homes, last)
			}
		}
		send(`{"type":"agent_start"}`)
		expect("a run began", 1, "working ")
		for i := range 10 {
			send(fmt.Sprintf(`{"type":"tool_execution_start","toolCallId":"%d","toolName":"bash","args":{"command":"step %d"}}`, i, i))
		}
		expect("ten steps at once", 1, "working ")
		synctest.Sleep(homePause)
		expect("a moment later", 2, "working running step 9")
		send(`{"type":"agent_end"}`)
		expect("the run ended", 3, "done ")
	})
}

// A list of threads over several pages is read again only once it changed.
func TestAnUnchangedListOfThreadsIsReadOnce(t *testing.T) {
	var pages atomic.Int32
	c := newClient()
	a := &App{ctx: t.Context(), self: "me", up: true, asked: map[*tab]bool{}}
	a.o.Emit = func(m any) { c.out <- mitosis.JSON(m) }
	a.o.Call = func(_ context.Context, _ string, params, result any) error {
		pages.Add(1)
		q := params.(map[string]any)["params"].(map[string]string)
		reply := `{"digest":"d","cursor":"2","items":[{"session_id":"a","first":"one","messages":1}]}`
		switch {
		case q["cursor"] != "":
			reply = `{"digest":"d","items":[{"session_id":"b","first":"two","messages":1}]}`
		case q["digest"] == "d":
			reply = `{"digest":"d","unchanged":true}`
		}
		return json.Unmarshal([]byte(reply), result)
	}
	m := &machine{id: "me", state: "connected", threadsAt: time.Now()}
	a.machines = []*machine{m}
	a.loadThreads(m, m.threadsDigest)
	a.loadThreads(m, m.threadsDigest)
	if len(m.threads) != 2 || pages.Load() != 3 {
		t.Fatalf("%d threads in %d pages", len(m.threads), pages.Load())
	}
}

// What a compaction left out still reads over the conversation: a page at once when little is left,
// older ones on request, each user message editable and each row keeping its key.
func TestMessagesBeforeACompactionStillRead(t *testing.T) {
	a := &App{ctx: t.Context(), self: "me", asked: map[*tab]bool{}}
	a.o.Emit = func(any) {}
	compacted, refuse := false, false
	var pages []int
	user := func(i int) string { return fmt.Sprintf(`{"role":"user","content":"m%d","timestamp":%d}`, i, i+1) }
	a.o.Call = func(_ context.Context, _ string, params, result any) error {
		p := params.(map[string]any)
		args, _ := p["params"].(map[string]any)
		reply := `{"target":{"session_id":"s"},"waits":true,"entry_ids":["e0","e1","e2","e3"]}`
		if p["method"] == "events.subscribe" {
			end, older := args["past"].(int)
			switch {
			case older && refuse:
				return mitosis.Fail("invalid_params")
			case older:
				pages = append(pages, end)
				reply = fmt.Sprintf(`{"messages":[%s],"from":%d}`, user(end-1), end-1)
			case compacted:
				reply = `{"messages":[{"role":"compactionSummary","summary":"sum","tokensBefore":9000},` + user(3) + `],"past":3,"cursor":"c"}`
			default:
				reply = `{"messages":[` + user(0) + `,` + user(1) + `,` + user(2) + `,` + user(3) + `],"cursor":"b"}`
			}
		}
		return json.Unmarshal([]byte(reply), result)
	}
	open := func() *tab {
		x := &tab{a: a, Tab: Tab{ID: "t", Peer: "me"}, session: "s", from: -1, running: true, stale: true, watched: true, wake: make(chan struct{}, 1), done: make(chan struct{})}
		a.tabs = []*tab{x}
		x.step()
		return x
	}
	said := func(x *tab) (out string, keys []string) {
		rows, _ := x.tr.rows()
		for _, r := range rows {
			out, keys = out+r.Text+"/"+r.EntryID+" ", append(keys, r.Key)
		}
		return
	}
	const note = "context compacted · from 9k tokens/ "

	// Compacted while it shows: its last messages never leave the screen.
	x := open()
	compacted, x.cursor, x.from = true, "", -1
	x.step()
	if got, _ := said(x); got != "m2/e2 "+note+"m3/e3 " || !x.Earlier {
		t.Fatalf("compacted on screen: %q earlier %v", got, x.Earlier)
	}

	// Opened after it: the conversation shows first, then a page of what came before.
	pages = nil
	x = open()
	if got, _ := said(x); got != note+"m3/e3 " || len(pages) != 0 {
		t.Fatalf("opened: %q, pages %v", got, pages)
	}
	x.step()
	_, before := said(x)
	for range 2 {
		x.earlier()
		x.step()
	}
	got, keys := said(x)
	if got != "m0/e0 m1/e1 m2/e2 "+note+"m3/e3 " || x.Earlier || !slices.Equal(pages, []int{3, 2, 1}) {
		t.Fatalf("read back: %q earlier %v pages %v", got, x.Earlier, pages)
	}
	if !slices.Equal(keys[2:], before) {
		t.Fatalf("rows changed keys: %v then %v", before, keys)
	}
	// Reloaded, it keeps what was read; one its Orb cannot read stops being offered.
	x.cursor = ""
	x.step()
	if again, _ := said(x); again != got || len(pages) != 3 {
		t.Fatalf("reloaded: %q pages %v", again, pages)
	}
	refuse = true
	x = open()
	x.step()
	if x.Earlier || x.Sync != "" {
		t.Fatalf("refused: earlier %v sync %q", x.Earlier, x.Sync)
	}
}
