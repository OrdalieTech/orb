package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// actionRows is a conversation with every kind of message: the person's, and an answer of prose,
// a list, code and a table.
func actionRows() []Row {
	return []Row{
		{Key: "0.0", Kind: "you", EntryID: "e1", Text: "Why is the limiter slow under load?"},
		{Key: "1.0.0", Kind: "md", Block: &Block{Type: "p", Spans: []Span{{Text: "The bucket took a "}, {Text: "lock", Code: true}, {Text: " on every call."}}}},
		{Key: "1.0.1", Kind: "md", Block: &Block{Type: "li", Mark: "·", Spans: []Span{{Text: "Each call now swaps one word."}}}},
		{Key: "1.0.2", Kind: "md", Block: &Block{Type: "li", Mark: "·", Spans: []Span{{Text: "A lost race retries."}}}},
		{Key: "1.0.3", Kind: "md", Block: &Block{Type: "code", Lang: "go", Text: "b.state.CompareAndSwap(old, next)"}},
		{Key: "1.0.4", Kind: "md", Block: &Block{Type: "table", Rows: [][][]Span{
			{{{Text: "case"}}, {{Text: "p99"}}},
			{{{Text: "64 goroutines"}}, {{Text: "0.19 ms"}}},
		}}},
	}
}

func actionsApp(t *testing.T) (*app, *ui.Tester, *Orb) {
	t.Helper()
	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{{ID: "w", Title: "Limiter", Peer: self, Loaded: true}}}, Home{Machines: machines(0)},
		map[string][]Row{"w": actionRows()})
	a := testApp(t, o)
	a.show("w")
	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, o)
	return a, tt, o
}

// menu right-clicks what shows text and says the items of the menu it opens.
func menu(t *testing.T, tt *ui.Tester, text string) []string {
	t.Helper()
	if err := tt.RightClick(text); err != nil {
		t.Fatalf("right-click %q: %v", text, err)
	}
	return tt.Menu()
}

func choose(t *testing.T, tt *ui.Tester, o *Orb, text, item string) {
	t.Helper()
	menu(t, tt, text)
	tt.SetClipboard("")
	if err := tt.ChooseMenuItem(item); err != nil {
		t.Fatalf("%q on %q: %v (menu %q)", item, text, err, tt.Menu())
	}
	frames(tt, o)
}

// Each kind of message has its own actions, and each copies what it says: the paragraph under the
// pointer as text, the whole answer as Markdown, the code, the table tab-separated; `copied` shows
// in place for 1.2 s.
func TestMessageActionsCopyWhatTheySay(t *testing.T) {
	_, tt, o := actionsApp(t)
	para, item := "The bucket took a lock on every call.", "Each call now swaps one word."

	for _, c := range []struct {
		on   string
		want []string
	}{
		{para, []string{"Copy", "Copy whole answer", "Quote in reply"}},
		{item, []string{"Copy", "Copy whole answer", "Quote in reply"}},
		{"Why is the limiter slow under load?", []string{"Copy", "Edit and branch", "Copy into the composer"}},
		{"b.state.CompareAndSwap(old, next)", []string{"Copy code"}},
		{"0.19 ms", []string{"Copy table"}},
	} {
		if got := menu(t, tt, c.on); !slices.Equal(got, c.want) {
			t.Errorf("the menu on %q is %q, want %q", c.on, got, c.want)
		}
		tt.CloseMenu()
	}

	for _, c := range []struct{ on, item, want string }{
		{para, "Copy", para},
		{item, "Copy", item},
		{para, "Copy whole answer", "The bucket took a `lock` on every call.\n\n- Each call now swaps one word.\n- A lost race retries.\n\n```go\nb.state.CompareAndSwap(old, next)\n```\n\n| case | p99 |\n| --- | --- |\n| 64 goroutines | 0.19 ms |"},
		{"Why is the limiter slow under load?", "Copy", "Why is the limiter slow under load?"},
		{"b.state.CompareAndSwap(old, next)", "Copy code", "b.state.CompareAndSwap(old, next)"},
		{"0.19 ms", "Copy table", "case\tp99\n64 goroutines\t0.19 ms"},
	} {
		choose(t, tt, o, c.on, c.item)
		if got := tt.Clipboard(); got != c.want {
			t.Errorf("%q on %q copied %q, want %q", c.item, c.on, got, c.want)
		}
		if !tt.HasExactText("copied") {
			t.Errorf("%q on %q says nothing in place: %q", c.item, c.on, tt.Texts())
		}
		tt.Advance(1300 * time.Millisecond)
		tt.Frame()
		if tt.HasExactText("copied") {
			t.Errorf("%q on %q still says copied after 1.2 s", c.item, c.on)
		}
	}
}

// Quote in reply puts the paragraph in the composer as a quote, after a draft already there, and
// the composer takes the keys; Copy into the composer puts the person's message there; Edit and
// branch opens it for editing.
func TestMessageActionsReachTheComposer(t *testing.T) {
	a, tt, o := actionsApp(t)
	choose(t, tt, o, "The bucket took a lock on every call.", "Quote in reply")
	if got := a.drafts["w"]; got != "> The bucket took a lock on every call.\n\n" {
		t.Fatalf("quoted %q", got)
	}
	tt.Type("why a lock?")
	frames(tt, o)
	if got := a.drafts["w"]; got != "> The bucket took a lock on every call.\n\nwhy a lock?" {
		t.Fatalf("the reply did not go under the quote, in the composer: %q", got)
	}

	choose(t, tt, o, "Why is the limiter slow under load?", "Copy into the composer")
	if got := a.drafts["w"]; !strings.HasSuffix(got, "why a lock?\n\nWhy is the limiter slow under load?") {
		t.Fatalf("copied into the composer: %q", got)
	}

	choose(t, tt, o, "Why is the limiter slow under load?", "Edit and branch")
	if a.editingTab != "w" || a.editingEntry != "e1" || !tt.HasExactText("⏎ send · ⇧⏎ new line · esc cancel") {
		t.Fatalf("Edit and branch did not open the message for editing: %q", tt.Texts())
	}
}

// The quiet ⋯ of a message opens the menu a right-click does.
func TestMessageMoreOpensTheMenu(t *testing.T) {
	_, tt, _ := actionsApp(t)
	if err := tt.Click("More actions"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Menu(); !slices.Equal(got, []string{"Copy", "Edit and branch", "Copy into the composer"}) {
		t.Fatalf("the person's ⋯ opens %q", got)
	}
}
