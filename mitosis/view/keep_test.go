package view

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/mitosis"
)

// keeper is a shown app over two machines whose Orbs answer nothing but host.launch: what it
// keeps loaded follows only from what the machines report and what the app shows. Its fields are
// written by the view with the lock held, and read with it held.
type keeper struct {
	*App
	home     []Entry
	state    State
	replies  map[string]string // the error each intent with an id was answered
	saved    []byte
	alerts   []string     // the system notifications, by text
	launches atomic.Int32 // host.launch, or an inspect reopening a conversation: an Orb started
}

// keeping is that app; this machine stores the threads s0 … s<threads-1>, active in an order
// unlike their numbers.
func keeping(t *testing.T, threads int) *keeper {
	k := &keeper{replies: map[string]string{}}
	k.App = &App{ctx: t.Context(), self: "me", visible: true, budget: 4, asked: map[*tab]bool{}, refreshNow: make(chan struct{}, 1), o: Options{
		Name: "this computer",
		Call: func(_ context.Context, method string, params, result any) error {
			var req struct {
				Method string
				Params struct {
					SessionID string `json:"session_id"`
					Method    string
				}
			}
			_ = json.Unmarshal(mitosis.JSON(params), &req)
			switch {
			case method == "remote" && req.Method == "host.launch":
				k.launches.Add(1)
				return json.Unmarshal(mitosis.JSON(map[string]string{"session_id": req.Params.SessionID}), result)
			case method == "remote" && req.Method == "agent.call" && req.Params.Method == "inspect":
				k.launches.Add(1)
			}
			return mitosis.Fail("unavailable")
		},
		SaveTabs: func(b []byte) { k.saved = b },
		Emit: func(m any) {
			raw := mitosis.JSON(m)
			var got struct {
				T, ID, Error, Text string
				Entries            []Entry
			}
			_ = json.Unmarshal(raw, &got)
			switch got.T {
			case "alert":
				k.alerts = append(k.alerts, got.Text)
			case "home":
				k.home = got.Entries
			case "state":
				k.state = State{}
				_ = json.Unmarshal(raw, &k.state)
			case "reply":
				k.replies[got.ID] = got.Error
			}
		},
	}}
	me := &machine{id: "me", state: "connected", read: true}
	for n := range threads {
		me.threads = append(me.threads, thread{id: fmt.Sprint("s", n), title: fmt.Sprint("S", n), cwd: "/w", modified: int64(1000 * ((n*5)%threads + 1))})
	}
	k.machines = []*machine{me, {id: "pc", host: "pc", state: "connected", read: true}}
	return k
}

// tabs loads s0 … s<n-1> here, each seen a minute after the one before it, an hour ago.
func (k *keeper) tabs(n int) []*tab {
	var tabs []*tab
	for i := range n {
		t := k.newTab("me", "this computer", fmt.Sprint("s", i), true)
		t.seen = time.Now().Add(-time.Hour).Add(time.Duration(i) * time.Minute)
		tabs = append(tabs, t)
	}
	return tabs
}

func (k *keeper) loaded(tabs ...*tab) (ids []string) {
	for _, t := range tabs {
		if k.tab(t.ID) == t {
			ids = append(ids, t.session)
		}
	}
	return ids
}

// The view keeps loaded the conversations shown, every one under way on any machine, and the
// eight seen last; Home's order is theirs. A run on another device appears without anyone opening
// it and only observes; once it ends unseen it goes, and opening it brings it back as it was.
func TestTheWorkingSetIsWhatShowsWhatRunsAndWhatWasSeenLast(t *testing.T) {
	k := keeping(t, 13)
	k.mu.Lock()
	defer k.mu.Unlock()
	tabs := k.tabs(11)
	shown, working := tabs[0], tabs[1]
	shown.watched = true  // seen first of all, but on screen
	working.Busy = true   // a run under way here
	tabs[2].Unread = 2    // the one seen least of the others
	pc := k.machine("pc") // a run another device started there
	pc.threads = []thread{{id: "away", title: "Away", cwd: "/srv", modified: 6500}}
	pc.instances = []instance{{session: "away", title: "Away", busy: true}}
	k.flush()

	away := k.threadTab("pc", "away")
	if away == nil || !away.running || away.wakes || !shown.wakes || k.launches.Load() != 0 {
		t.Fatalf("the run there: %+v; it wakes %v, the one shown %v; Orbs started %d", away, away != nil && away.wakes, shown.wakes, k.launches.Load())
	}
	if got, want := k.loaded(tabs...), []string{"s0", "s1", "s3", "s4", "s5", "s6", "s7", "s8", "s9", "s10"}; !slices.Equal(got, want) {
		t.Fatalf("loaded %v, want %v", got, want)
	}
	var order, listed []string
	for _, tb := range k.state.Tabs {
		order = append(order, tb.ID)
	}
	for _, e := range k.home {
		if e.Tab != "" {
			listed = append(listed, e.Tab)
		}
	}
	if len(order) != 11 || !slices.Equal(order, listed) {
		t.Fatalf("tabs %v, Home's order %v", order, listed)
	}

	// It ends out of sight: an unread answer, and among the others it was seen least.
	pc.instances[0].busy = false
	away.Busy, away.ended = false, true
	k.flush()
	if k.tab(away.ID) != nil || away.Unread != 1 || slices.ContainsFunc(k.home, func(e Entry) bool { return e.Tab == away.ID }) {
		t.Fatalf("a finished run seen least stays loaded (unread %d)", away.Unread)
	}

	// Opened again it is the one seen last, with its id and its unread answer; a stored thread
	// comes back at once, its Orb started only once it shows.
	k.mu.Unlock()
	opened, err := k.open("i:away")
	k.mu.Lock()
	back := k.threadTab("pc", "away")
	if err != nil || back == nil || back == away || opened.(map[string]string)["tab"] != away.ID || back.ID != away.ID || back.Unread != 1 || !back.seen.After(tabs[10].seen) {
		t.Fatalf("reopened: %v %v, %+v", opened, err, back)
	}
	if got := k.loaded(tabs[3]); got != nil {
		t.Fatalf("the one seen least stays: %v", got)
	}
	k.mu.Unlock()
	opened, err = k.open("t:me|s2")
	k.mu.Lock()
	s2 := k.threadTab("me", "s2")
	if err != nil || s2 == nil || s2.ID != tabs[2].ID || s2.Unread != 2 || s2.running || k.launches.Load() != 0 {
		t.Fatalf("stored thread reopened: %v %v, %+v, Orbs started %d", opened, err, s2, k.launches.Load())
	}
	if _, err := k.now(intent{Do: "show", Tabs: []string{s2.ID}}); err != nil || s2.Unread != 0 {
		t.Fatalf("shown, unread %d (%v)", s2.Unread, err)
	}
}

// With the app away, a run it only loaded because another device ran it finishes quietly (its
// unread mark, no notification), while one looked at here still notifies, and a question always does.
func TestRunsFromElsewhereFinishWithoutNotifying(t *testing.T) {
	k := keeping(t, 2)
	k.mu.Lock()
	defer k.mu.Unlock()
	k.visible = false
	mine := k.tabs(1)[0] // looked at here an hour ago
	pc := k.machine("pc")
	pc.threads = []thread{{id: "away", title: "Away", cwd: "/srv", modified: 6500}, {id: "asks", title: "Asks", cwd: "/srv", modified: 6400}}
	pc.instances = []instance{{session: "away", title: "Away", busy: true}, {session: "asks", title: "Asks", busy: true}}
	mine.Busy = true
	k.flush()
	k.flush() // the runs loaded in the first pass are now known to have no question
	away, asks := k.threadTab("pc", "away"), k.threadTab("pc", "asks")
	if away == nil || asks == nil || !away.seen.IsZero() {
		t.Fatalf("runs there not loaded: %+v %+v", away, asks)
	}

	asks.Ask = &Ask{Title: "Deploy now?"}
	k.flush()
	away.Busy, away.ended = false, true
	mine.Busy, mine.ended = false, true
	k.flush()
	if away.Unread != 1 || mine.Unread != 1 {
		t.Fatalf("unread: away %d, mine %d", away.Unread, mine.Unread)
	}
	if len(k.alerts) != 2 || !slices.ContainsFunc(k.alerts, func(s string) bool { return s == "Needs you · Deploy now?" }) || slices.Contains(k.alerts, "Away") {
		t.Fatalf("alerts %q: want the question and the finish of the one looked at, not the run from elsewhere", k.alerts)
	}
}

// A run that failed out of sight keeps its conversation loaded however long ago it was seen, and
// across a restart, until it shows; then it is one of the others.
func TestAFailedRunKeepsItsConversationLoadedUntilShown(t *testing.T) {
	k := keeping(t, 13)
	k.mu.Lock()
	defer k.mu.Unlock()
	tabs := k.tabs(10)
	failed := tabs[0]
	failed.tr = replayed(
		`{"role":"user","content":"go","timestamp":2500}`,
		`{"role":"assistant","content":[],"stopReason":"error","errorMessage":"429 rate limited","timestamp":2550,"durationMs":50}`,
	)
	failed.ended = true
	k.flush()
	if got, want := k.loaded(tabs...), []string{"s0", "s2", "s3", "s4", "s5", "s6", "s7", "s8", "s9"}; !slices.Equal(got, want) || !failed.failed {
		t.Fatalf("loaded %v, want %v (failed %v)", got, want, failed.failed)
	}

	var saved []savedTab
	_ = json.Unmarshal(k.saved, &saved)
	at := slices.IndexFunc(saved, func(s savedTab) bool { return s.ID == failed.ID })
	if len(saved) != 9 || at < 0 || !saved[at].Failed || saved[at].Seen != failed.seen.UnixMilli() || saved[at].Unread != 1 {
		t.Fatalf("saved %s", k.saved)
	}
	restarted := New(t.Context(), Options{Tabs: k.saved, Emit: func(any) {}, Call: func(context.Context, string, any, any) error { return mitosis.Fail("unavailable") }})
	restarted.mu.Lock()
	back := restarted.tab(failed.ID)
	if back == nil || !back.failed || back.Unread != 1 || !back.seen.Equal(time.UnixMilli(saved[at].Seen)) {
		t.Fatalf("restored %+v", back)
	}
	restarted.mu.Unlock()

	if _, err := k.now(intent{Do: "show", Tabs: []string{failed.ID}}); err != nil || failed.failed {
		t.Fatalf("shown, still failed unseen (%v)", err)
	}
	_, _ = k.now(intent{Do: "show"})
	for _, tb := range tabs[2:] {
		tb.seen = time.Now().Add(time.Minute)
	}
	k.flush()
	if k.tab(failed.ID) != nil {
		t.Fatal("seen and then seen least, it stays loaded")
	}
}

// Unloaded, a conversation keeps on Home what the view knew of it, its unread answers and how its
// last run ended, until its machine counts more messages in it; opened again, it has the same
// answers unread, once.
func TestAnUnloadedConversationKeepsWhatItLeftOnHome(t *testing.T) {
	k := keeping(t, 13)
	k.mu.Lock()
	defer k.mu.Unlock()
	me := k.machine("me")
	for n := range me.threads {
		me.threads[n].messages = 4
	}
	tabs := k.tabs(10)
	failed, done := tabs[0], tabs[1] // seen least: the two unloaded
	failed.tr = replayed(
		`{"role":"user","content":"go","timestamp":2500}`,
		`{"role":"assistant","content":[],"stopReason":"error","errorMessage":"429 rate limited","timestamp":2550,"durationMs":50}`,
	)
	done.tr = replayed(
		`{"role":"user","content":"fix it","timestamp":3000}`,
		`{"role":"assistant","content":[{"type":"text","text":"Fixed it"}],"stopReason":"stop","timestamp":3100,"durationMs":100}`,
	)
	failed.Unread, done.Unread = 3, 1
	_, failedDetail := failed.standing()
	k.flush()
	entry := func(key string) (found []Entry) {
		for _, e := range k.home {
			if e.Key == key {
				found = append(found, e)
			}
		}
		return found
	}
	if k.tab(failed.ID) != nil || k.tab(done.ID) != nil {
		t.Fatal("the two seen least stay loaded")
	}
	if e := entry("t:me|s0"); len(e) != 1 || e[0].Tab != "" || e[0].State != "failed" || e[0].Detail != failedDetail || e[0].Unread != 3 {
		t.Fatalf("unloaded failed run on Home: %+v", e)
	}
	if e := entry("t:me|s1"); len(e) != 1 || e[0].State != "done" || e[0].Detail != "Fixed it" || e[0].Unread != 1 {
		t.Fatalf("unloaded answer on Home: %+v", e)
	}

	// Its machine counts more messages: how it stands now is not known here, its unread answers are.
	me.threads[1].messages = 6
	k.flush()
	if e := entry("t:me|s1"); len(e) != 1 || e[0].State != "idle" || e[0].Detail != "" || e[0].Unread != 1 {
		t.Fatalf("moved on there: %+v", e)
	}

	k.mu.Unlock()
	_, err := k.open("t:me|s0")
	k.mu.Lock()
	back := k.threadTab("me", "s0")
	if err != nil || back == nil || back.ID != failed.ID || back.Unread != 3 {
		t.Fatalf("reopened: %v %+v", err, back)
	}
	if _, kept := k.unloaded["me|s0"]; kept {
		t.Fatal("what it left is kept twice")
	}
	k.flush()
	if e := entry("t:me|s0"); len(e) != 1 || e[0].Tab != back.ID || e[0].State != "failed" || e[0].Unread != 3 || slices.ContainsFunc(k.state.Tabs, func(tb Tab) bool { return tb.ID == back.ID && tb.Unread != 3 }) {
		t.Fatalf("reopened on Home: %+v", e)
	}
}

// Conversations are neither closed nor ordered by hand any more: both intents are unknown, and
// the conversation stays.
func TestCloseAndMoveAreGone(t *testing.T) {
	k := keeping(t, 1)
	k.mu.Lock()
	id := k.tabs(1)[0].ID
	k.mu.Unlock()
	k.Do([]byte(`{"id":"c","do":"close","tab":"` + id + `"}`))
	k.Do([]byte(`{"id":"m","do":"move","tab":"` + id + `","to":0}`))
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.replies["c"] != `unknown intent "close"` || k.replies["m"] != `unknown intent "move"` || k.tab(id) == nil {
		t.Fatalf("replies %v, loaded %v", k.replies, k.tab(id) != nil)
	}
}
