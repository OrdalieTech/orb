package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func searchTester(t *testing.T) (*app, *ui.Tester) {
	t.Helper()
	tab := Tab{ID: "one", Title: "Project discussion", Peer: self, CWD: "/work", Loaded: true}
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{Machines: machines(0)}, nil)
	a := testApp(t, o)
	a.show(tab.ID)
	tt := ui.NewTester(a.view, 1120, 760)
	tt.Frame()
	return a, tt
}

func TestSearchSwitchKeepsDraftAndRestoresCaret(t *testing.T) {
	a, tt := searchTester(t)
	if err := tt.Focus("Message, or / for commands"); err != nil {
		t.Fatal(err)
	}
	tt.Type("abcd")
	tt.Key(0, ui.KeyLeft)
	tt.Key(cmd, ui.KeyK)
	tt.Type("split")
	tt.Frame()
	if !a.palette || a.launcher.open || a.search != "split" {
		t.Fatalf("Go to lost the first input, query %q", a.search)
	}
	tt.Key(cmd, ui.KeyT)
	tt.Type("ter")
	a.bumpData()
	a.bump()
	tt.Type("minal")
	tt.Frame()
	if a.palette || !a.launcher.open || a.launcher.query != "terminal" || !a.launcher.input.Focused() {
		t.Fatalf("New tab lost focus or shared the query, got %q", a.launcher.query)
	}
	tt.Key(cmd|ui.Shift, ui.KeyP)
	tt.Type("settings")
	tt.Frame()
	if !a.palette || a.launcher.open || a.search != "settings" || a.drafts["one"] != "abcd" {
		t.Fatalf("Go to query %q, draft %q", a.search, a.drafts["one"])
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.palette || a.launcher.open || !a.promptEl.Focused() {
		t.Fatal("one Escape should return to the original prompt")
	}
	tt.Type("!")
	if got := a.drafts["one"]; got != "abc!d" {
		t.Fatalf("original caret or draft moved, got %q", got)
	}
}

// Empty, the search panel lists New conversation, then every conversation in the sidebar's order
// under its date labels, as the sidebar's two-line rows; the pick follows its row as the view
// reorders, and ⏎ opens it.
func TestSearchListsNewConversationThenTheSidebarsOrder(t *testing.T) {
	a, tt := searchTester(t)
	a.o.home.Machines = append(a.o.home.Machines, Machine{ID: "there", Name: "remote", Hue: 5})
	a.o.state.Tabs = append(a.o.state.Tabs, Tab{ID: "idle", Title: "idle"}, Tab{ID: "news", Title: "news", Unread: 2}, Tab{ID: "ask", Peer: "there", Title: "waiting", Ask: &Ask{Title: "question"}})
	tt.Key(cmd, ui.KeyK)
	tt.Frame()
	var titles []string
	for _, r := range a.launcherTopItems() {
		titles = append(titles, r.title)
	}
	if want := []string{"New conversation", "Project discussion", "idle", "news", "waiting"}; !slices.Equal(titles, want) {
		t.Fatalf("empty search lists %q, want %q", titles, want)
	}
	rows := a.launcherTopItems()
	if rows[0].meta != keys("N") || rows[1].head != "Today" || rows[2].head != "" || rows[4].row == nil || rows[4].row.state != "asking" || rows[4].row.detail != "question" {
		t.Fatalf("New conversation, the date label or the asking row: %+v", rows)
	}
	if !tt.HasExactText("Today") || !tt.HasExactText("New conversation") || !tt.HasExactText("question") {
		t.Fatalf("the panel shows %q", tt.Texts())
	}
	for range 3 {
		tt.Key(ui.Ctrl, ui.KeyN)
	}
	news := a.o.state.Tabs[2]
	a.o.state.Tabs = append([]Tab{news}, slices.Delete(a.o.state.Tabs, 2, 3)...)
	a.bumpData()
	tt.Frame()
	if a.pick != 1 {
		t.Fatalf("the pick did not follow news to the top: %d", a.pick)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.tab != "news" || a.palette {
		t.Fatalf("selected %q after background update", a.tab)
	}
}

// Typed, the panel lists the conversations that match first, then the matching commands under
// Commands and files under Files.
func TestSearchGroupsCommandsAndFilesAfterConversations(t *testing.T) {
	a, tt := searchTester(t)
	a.o.state.Tabs = append(a.o.state.Tabs, Tab{ID: "set", Title: "Settings sync bug", Peer: self, Loaded: true})
	a.recordRecentFile(self, "/work/settings.json")
	tt.Key(cmd, ui.KeyK)
	tt.Type("settings")
	tt.Frame()
	rows := a.launcherTopItems()
	at := func(title string) int {
		return slices.IndexFunc(rows, func(r launcherItem) bool { return r.title == title })
	}
	conv, cmdRow, file := at("Settings sync bug"), at("Settings"), at("settings.json")
	if conv != 0 || rows[conv].row == nil || cmdRow <= conv || file <= cmdRow {
		t.Fatalf("order: conversation %d, command %d, file %d in %+v", conv, cmdRow, file, rows)
	}
	if first := slices.IndexFunc(rows, func(r launcherItem) bool { return r.row == nil }); rows[first].head != "Commands" {
		t.Fatalf("the first command is not under Commands: %+v", rows[first])
	}
	if first := slices.IndexFunc(rows, func(r launcherItem) bool { return r.file }); rows[first].head != "Files" {
		t.Fatalf("the first file is not under Files: %+v", rows[first])
	}
	if at("Project discussion") >= 0 {
		t.Fatal("a conversation that does not match is listed")
	}
	if !tt.HasExactText("Commands") || !tt.HasExactText("Files") {
		t.Fatalf("the group labels do not show: %q", tt.Texts())
	}
}

func TestSearchPageAndArchiveKeys(t *testing.T) {
	a, tt := searchTester(t)
	fakeView(t, a.o, func(in map[string]any) (any, error) {
		if in["do"] == "threads.archived" {
			return struct{ Entries []Entry }{[]Entry{{Key: "past", Title: "A past thread"}}}, nil
		}
		return nil, nil
	})
	for _, id := range []string{"two", "three", "four"} {
		a.o.state.Tabs = append(a.o.state.Tabs, Tab{ID: id, Title: id + " more", Peer: self, Loaded: true})
	}
	tt.Key(cmd, ui.KeyK)
	tt.Key(0, ui.KeyPageDown)
	if a.pick < 2 {
		t.Fatal("PageDown did not advance selection")
	}
	tt.Key(0, ui.KeyPageUp)
	if a.pick != 0 {
		t.Fatal("PageUp did not return to first result")
	}
	tt.Type("Archived threads")
	tt.Key(0, ui.KeyEnter)
	until(t, tt, a.o, "opened archived conversations", func() bool { return tt.HasText("A past thread") })
	tt.Key(0, ui.KeyBackspace)
	if a.showArchived || !tt.HasText("Project discussion") || !a.launcher.input.Focused() {
		t.Fatal("Backspace didn't return to search")
	}
}

func TestSearchIntentAndOrdering(t *testing.T) {
	a, tt := searchTester(t)
	for i := range 20 {
		a.recordRecentFile(self, fmt.Sprintf("/work/report%d.md", i))
	}
	for _, key := range []ui.Key{ui.KeyK, ui.KeyT} {
		tt.Key(cmd, key)
		tt.Frame()
		items := a.launcherTopItems()
		first := "New conversation"
		if key == ui.KeyT {
			first = "New conversation in work"
		}
		if len(items) == 0 || !strings.HasPrefix(items[0].title, first) || tt.HasText("report19.md") {
			t.Fatalf("wrong opening results for %v: %v", key, tt.Texts())
		}
		tt.Type("report")
		tt.Advance(time.Second)
		if a.launcher.request != nil || a.launcher.cancel != nil {
			t.Fatal("ordinary typing scheduled file I/O")
		}
		files := 0
		for _, it := range a.launcherTopItems() {
			if it.file {
				files++
			}
		}
		if files != 3 {
			t.Fatalf("expected three matching recent files, got %d", files)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}
}

func TestSearchPathScopeAndBoundedSuggestions(t *testing.T) {
	a := &app{o: &Orb{state: State{Self: self}}, target: [2]string{"peer", "/work"}}
	for _, q := range []string{"", "release notes", "https://example.org", "find a/b"} {
		if req, _ := a.lookupFor(q); req.peer != "" {
			t.Fatalf("%q selected a filesystem: %+v", q, req)
		}
	}
	for q, want := range map[string]fileLookup{
		"/":            {peer: "peer", dir: "/"},
		"src/ma":       {peer: "peer", dir: "/work/src"},
		"~/notes/":     {peer: "peer", dir: "~/notes"},
		"@main":        {peer: "peer", dir: "/work", find: "main"},
		"@shared:main": {peer: "mitosis", find: "main"},
	} {
		if got, _ := a.lookupFor(q); got != want {
			t.Fatalf("scope for %q = %+v, want %+v", q, got, want)
		}
	}
	for i := range 100 {
		a.launcher.browseList.Entries = append(a.launcher.browseList.Entries, FSEntry{Name: fmt.Sprintf("file%d", i)})
	}
	a.launcher.browseList.Entries = append(a.launcher.browseList.Entries, FSEntry{Name: "main.go"})
	if got := len(a.directoryItems("peer", "./", false)); got != fileResultLimit {
		t.Fatalf("directory offered %d suggestions", got)
	}
	if rows := a.directoryItems("peer", "./ma", false); len(rows) != 1 || rows[0].completePath != "./main.go" {
		t.Fatal("filtering must reach entries past the initial suggestions")
	}
}

func TestSearchScopedLookupAndTabCompletion(t *testing.T) {
	a, tt := searchTester(t)
	calls := make(chan map[string]any, 16)
	fakeView(t, a.o, func(in map[string]any) (any, error) {
		switch in["do"] {
		case "fs.list":
			calls <- in
			return FSList{Path: "/work/src", Entries: []FSEntry{{Name: "main.go"}}}, nil
		case "fs.find":
			calls <- in
			var result FSFindResult
			for i := range 30 {
				result.Matches = append(result.Matches, FSFindMatch{Name: fmt.Sprintf("note%d", i)})
			}
			return result, nil
		}
		return nil, nil
	})
	tt.Key(cmd, ui.KeyK)
	tt.Type("@no")
	tt.Advance(50 * time.Millisecond)
	tt.Type("te")
	tt.Advance(200 * time.Millisecond)
	until(t, tt, a.o, "received scoped matches", func() bool { return tt.HasExactText("note0") })
	req := <-calls
	if req["machine"] != self || req["path"] != "/work" || req["query"] != "note" || req["limit"] != float64(fileResultLimit) {
		t.Fatalf("unexpected search request %v", req)
	}
	if got := len(a.launcherTopItems()); got != fileResultLimit {
		t.Fatalf("unbounded search returned %d rows", got)
	}
	tt.Key(cmd, ui.KeyT)
	tt.Type("./src/ma")
	tt.Advance(200 * time.Millisecond)
	until(t, tt, a.o, "listed one directory", func() bool { return tt.HasExactText("main.go") })
	req = <-calls
	if req["do"] != "fs.list" || req["machine"] != self || req["path"] != "/work/src" {
		t.Fatalf("unexpected path request %v", req)
	}
	tt.Key(0, ui.KeyTab)
	tt.Type("!")
	if got := a.launcher.query; got != "./src/main.go!" {
		t.Fatalf("completion did not update the actual field and caret, got %q", got)
	}
}

func TestSearchIgnoresResultsAfterSwitch(t *testing.T) {
	a, tt := searchTester(t)
	started, release := make(chan struct{}, 1), make(chan struct{})
	fakeView(t, a.o, func(in map[string]any) (any, error) {
		if in["do"] == "fs.find" {
			started <- struct{}{}
			<-release
			return FSFindResult{Matches: []FSFindMatch{{Name: "stale.md"}}}, nil
		}
		return nil, nil
	})
	tt.Key(cmd, ui.KeyT)
	tt.Type("@shared:notes")
	tt.Advance(200 * time.Millisecond)
	until(t, tt, a.o, "started shared search", func() bool { return len(started) != 0 })
	tt.Key(cmd, ui.KeyK)
	tt.Type("@shared:notes")
	before := a.o.rpcSeq
	close(release)
	until(t, tt, a.o, "delivered old reply", func() bool { return a.o.rpcSeq > before })
	if len(a.launcher.matches) != 0 || !a.launcher.loading || tt.HasExactText("stale.md") {
		t.Fatal("old result replaced the new mode's pending request")
	}
	tt.Key(0, ui.KeyEscape)
}
