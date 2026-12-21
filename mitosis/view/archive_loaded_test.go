package view

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/mitosis"
)

// A conversation its device still has loaded leaves Home when archived: it is stored, so the
// device's running copy is not a new, unstored conversation to list again at the top.
func TestArchivingALoadedConversationTakesItOffHome(t *testing.T) {
	t.Run("after its Orbs are read", func(t *testing.T) { archiveLoaded(t, false) })
	t.Run("before", func(t *testing.T) { archiveLoaded(t, true) })
}

func archiveLoaded(t *testing.T, early bool) {
	described := make(chan struct{})
	if !early {
		close(described)
	}
	host := &fakeArchiveHost{archived: map[string]bool{}}
	host.sessions = append(host.sessions, struct {
		ID       string `json:"session_id"`
		Name     string `json:"name"`
		CWD      string `json:"cwd"`
		First    string `json:"first"`
		Modified int64  `json:"modified"`
	}{ID: "s1", Name: "Old one", CWD: "/work/a", Modified: recentBase + 100}, struct {
		ID       string `json:"session_id"`
		Name     string `json:"name"`
		CWD      string `json:"cwd"`
		First    string `json:"first"`
		Modified int64  `json:"modified"`
	}{ID: "s2", Name: "Newer", CWD: "/work/b", Modified: recentBase + 200})
	call := func(ctx context.Context, method string, params, result any) error {
		raw, _ := json.Marshal(params)
		var p struct {
			Peer   string `json:"peer_id"`
			Method string `json:"method"`
		}
		_ = json.Unmarshal(raw, &p)
		if method == "remote" && p.Peer == "p0" && p.Method == "agent.describe" {
			select {
			case <-described:
			case <-ctx.Done():
				return ctx.Err()
			}
			return json.Unmarshal([]byte(`{"items":[{"session_id":"s1","title":"Old one","cwd":"/work/a","state":"idle"}]}`), result)
		}
		return host.call(ctx, method, params, result)
	}
	c := newClient()
	app := New(t.Context(), Options{Call: call, Name: "mac", Emit: func(msg any) { c.out <- mitosis.JSON(msg) }, SaveTabs: func(b []byte) { c.saved.Store(&b) }})
	c.until(t, "both on Home", func() bool {
		return slices.ContainsFunc(c.home, func(e Entry) bool { return e.Key == "t:p0|s1" }) &&
			slices.ContainsFunc(c.home, func(e Entry) bool { return e.Key == "t:p0|s2" })
	})
	read := func() {
		c.until(t, "its Orbs read", func() bool {
			app.mu.Lock()
			defer app.mu.Unlock()
			m := app.machine("p0")
			return m != nil && len(m.instances) == 1
		})
	}
	if !early {
		read()
	}
	app.Do(mitosis.JSON(map[string]any{"id": "a1", "do": "archive", "key": "t:p0|s1"}))
	c.until(t, "the archive reply", func() bool { _, ok := c.replies["a1"]; return ok })
	if early {
		close(described)
		read()
	}
	app.Do(mitosis.JSON(map[string]any{"id": "r", "do": "probe"}))
	c.until(t, "s1 gone from Home", func() bool {
		return !slices.ContainsFunc(c.home, func(e Entry) bool { return strings.HasSuffix(e.Key, "s1") })
	})
	app.mu.Lock()
	held := app.archived["p0|s1"]
	app.mu.Unlock()
	if !held {
		t.Fatal("the view does not remember s1 was archived while its Orb holds it")
	}
	saved := c.saved.Load()
	if saved == nil || !strings.Contains(string(*saved), `"Archived":true`) {
		t.Fatalf("the working set does not keep the archived conversation: %s", deref(saved))
	}
}

func deref(b *[]byte) string {
	if b == nil {
		return ""
	}
	return string(*b)
}

// Home lists a conversation an Orb holds but its machine does not store, unless it was archived
// from here: that one stays off unless it asks, after the app restarts too.
func TestHomeLeavesOutHeldConversationsArchivedFromHere(t *testing.T) {
	saved := mitosis.JSON([]savedTab{{Peer: "me", Session: "archived", Archived: true}, {Peer: "me", Session: "archived-asks", Archived: true}})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	restored := New(ctx, Options{Name: "this computer", Tabs: saved, Emit: func(any) {}, Call: func(context.Context, string, any, any) error { return context.Canceled }})
	restored.mu.Lock()
	tabs, marks := len(restored.tabs), len(restored.archived)
	restored.mu.Unlock()
	if tabs != 0 || marks != 2 {
		t.Fatalf("restored %d tabs and %d archived marks, want 0 and 2", tabs, marks)
	}
	a := &App{self: "me", o: Options{Name: "this computer"}, archived: map[string]bool{"me|archived": true, "me|archived-asks": true}}
	a.machines = []*machine{{id: "me", state: "connected", launch: true, instances: []instance{
		{session: "archived", seen: 9000},
		{session: "archived-asks", asks: true, seen: 9000, at: 9100},
		{session: "undated"},
		{session: "fresh", seen: 9500},
	}}}
	_, home := a.machinesState()
	var keys []string
	for _, e := range home {
		keys = append(keys, e.Key)
	}
	slices.Sort(keys)
	if want := []string{"i:archived-asks", "i:fresh", "i:undated"}; !slices.Equal(keys, want) {
		t.Fatalf("home = %v, want %v", keys, want)
	}
}

// An open conversation missing from its machine's list is archived, not new, when it was open
// before the app closed or the list held it before: archived here, on another device, or while the
// app was closed. One just started is neither, and one brought back is listed again.
func TestAnOpenConversationKnowsItIsArchived(t *testing.T) {
	stored := `[{"session_id":"kept"},{"session_id":"elsewhere"}]`
	a := &App{ctx: t.Context(), self: "me", asked: map[*tab]bool{}}
	a.o.Emit, a.o.SaveTabs = func(any) {}, func([]byte) {}
	a.o.Call = func(_ context.Context, _ string, params, result any) error {
		if params.(map[string]any)["method"] != "host.sessions" {
			return json.Unmarshal([]byte(`{"items":[]}`), result)
		}
		return json.Unmarshal([]byte(`{"items":`+stored+`}`), result)
	}
	m := &machine{id: "me", state: "connected"}
	a.machines = []*machine{m}
	for _, id := range []string{"kept", "elsewhere", "closed", "new"} {
		a.tabs = append(a.tabs, &tab{a: a, Tab: Tab{ID: id, Peer: "me"}, session: id, restored: id != "new"})
	}
	archived := func() (out []string) {
		m.loading, m.threadsAt = true, time.Now()
		a.loadThreads(m, "")
		m.fetching = true
		a.fetch(m)
		for _, t := range a.state().Tabs {
			if t.Archived {
				out = append(out, t.ID)
			}
		}
		slices.Sort(out)
		return out
	}
	if got := archived(); !slices.Equal(got, []string{"closed"}) {
		t.Fatalf("after launch: %v", got)
	}
	stored = `[{"session_id":"kept"}]`
	if got := archived(); !slices.Equal(got, []string{"closed", "elsewhere"}) {
		t.Fatalf("archived elsewhere: %v", got)
	}
	stored = `[{"session_id":"kept"},{"session_id":"closed"}]`
	if got := archived(); !slices.Equal(got, []string{"elsewhere"}) {
		t.Fatalf("one brought back: %v", got)
	}
}
