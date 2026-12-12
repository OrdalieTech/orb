package view

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func TestPreviewDoesNotReadOrWake(t *testing.T) {
	a := &App{visible: true, budget: 2, asked: map[*tab]bool{}}
	for _, id := range []string{"a", "b", "c", "d"} {
		a.tabs = append(a.tabs, &tab{a: a, Tab: Tab{ID: id, Online: true, Unread: 2}, running: true, wake: make(chan struct{}, 1)})
	}
	show := func(current, preview string) {
		t.Helper()
		_, err := a.now(intent{Do: "show", Tabs: []string{current}, Preview: []string{preview}})
		if err != nil {
			t.Fatal(err)
		}
	}
	show("a", "b")
	active, peer, other := a.tabs[0], a.tabs[1], a.tabs[2]
	if !active.watched || !active.wakes || active.Unread != 0 || !peer.follows || peer.watched || peer.wakes || peer.Unread != 2 || other.follows {
		t.Fatal("wrong read or follow set")
	}
	peer.ended = true
	a.alert()
	if peer.Unread != 3 {
		t.Fatal("preview swallowed a completion")
	}
	cancelled := 0
	active.cancelPoll = func() { cancelled++ }
	peer.cancelPoll = func() { cancelled++ }
	peer.Busy = true
	select {
	case <-peer.wake:
	default:
	}
	show("a", "b")
	if len(peer.wake) != 0 {
		t.Fatal("unchanged preview woke up")
	}
	show("b", "a")
	if len(peer.wake) == 0 {
		t.Fatal("promotion left the foreground waiting on the background throttle")
	}
	if cancelled != 0 || peer.Unread != 0 || !peer.watched || !peer.wakes {
		t.Fatalf("promotion cancelled %d live polls or didn't read the active tab", cancelled)
	}
	show("b", "c")
	if !other.follows || active.follows {
		t.Fatal("new neighbor didn't displace stale preview")
	}
	peer.stale = false
	peer.nextTry = time.Now().Add(time.Hour)
	_, _ = a.now(intent{Do: "tab.sync", Tab: "b"})
	if !peer.stale || !peer.nextTry.IsZero() {
		t.Fatal("explicit sync didn't refresh")
	}
}

func TestEntryIDsStayWithTheirRowsWhenDescribeLeadsEvents(t *testing.T) {
	tr := transcript{entryIDs: []string{"prior", "a"}}
	tr.load([]json.RawMessage{json.RawMessage(`{"role":"user","content":"first"}`)}, 20)
	tr.entryIDs = append(tr.entryIDs, "b")
	if rows, _ := tr.rows(); len(rows) != 1 || rows[0].EntryID != "a" {
		t.Fatalf("before event: %+v", rows)
	}
	tr.apply(json.RawMessage(`{"type":"message_end","message":{"role":"user","content":"second"}}`))
	if rows, _ := tr.rows(); len(rows) != 2 || rows[0].EntryID != "a" || rows[1].EntryID != "b" {
		t.Fatalf("after event: %+v", rows)
	}
}

func TestSnapshotPasses8192MessagesAndResumes(t *testing.T) {
	calls := 0
	a := &App{ctx: t.Context(), asked: map[*tab]bool{}, o: Options{Emit: func(any) {}, Call: func(_ context.Context, _ string, params, result any) error {
		r := params.(map[string]any)
		if r["method"] != "events.subscribe" {
			t.Fatalf("unexpected %v", r)
		}
		calls++
		p := r["params"].(map[string]any)
		if p["cursor"] == "live" {
			return json.Unmarshal([]byte(`{"cursor":"next","events":[]}`), result)
		}
		start := (calls - 1) * 128
		if start > 0 && p["offset"] != fmt.Sprint(start) {
			t.Fatalf("unexpected offset %v", p)
		}
		n := min(128, 8193-start)
		offset := ""
		if start+n < 8193 {
			offset = fmt.Sprint(start + n)
		}
		messages := make([]json.RawMessage, n)
		for i := range messages {
			messages[i] = json.RawMessage(`{"role":"user","content":"test"}`)
		}
		data, _ := json.Marshal(map[string]any{"cursor": "live", "snapshot_id": "snap", "offset": offset, "messages": messages})
		return json.Unmarshal(data, result)
	}}}
	tb := &tab{a: a, session: "session"}
	if !tb.snapshot() || calls != 65 || len(tb.tr.items) != 8193 || !tb.events(true) || tb.cursor != "next" {
		t.Fatalf("%d calls, %d items, cursor %q", calls, len(tb.tr.items), tb.cursor)
	}
}

func BenchmarkRetainedTranscript(b *testing.B) {
	a := &App{o: Options{Emit: func(any) {}}}
	tab := &tab{a: a}
	for i := range 2000 {
		tab.tr.add(&item{kind: "n", text: "unchanged conversation", key: string(rune(100 + i))})
	}
	tab.render()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		tab.render()
	}
}
