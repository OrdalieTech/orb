package main

import (
	"slices"
	"strings"
	"testing"
)

func TestSuggestName(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"# Rate limiter notes\n\nbody", "rate-limiter-notes.md"},
		{"", "untitled.md"},
		{"   \n\n", "untitled.md"},
		{"#", "untitled.md"},
		{"\n\n## Q3 plan: ship it!", "q3-plan-ship-it.md"},
		{"- [ ] buy milk", "buy-milk.md"},
		{"1. First step", "first-step.md"},
		{"> a quoted line", "a-quoted-line.md"},
		{"Café résumé", "café-résumé.md"},
		{"  spaced   out  ", "spaced-out.md"},
		{strings.Repeat("word ", 30), strings.TrimSuffix(strings.Repeat("word-", 12), "-") + ".md"}, // cut at a word, within 60
	} {
		if got := suggestName(c.text); got != c.want {
			t.Errorf("suggestName(%q) = %q, want %q", c.text, got, c.want)
		}
	}
	if got := suggestName(strings.Repeat("é", 80)); !strings.HasSuffix(got, ".md") || len(got) > slugMax+3 || !utf8Valid(got) {
		t.Errorf("a long first line of two-byte letters gives %q", got)
	}
}

func utf8Valid(s string) bool { return strings.ToValidUTF8(s, "�") == s }

func TestFreeName(t *testing.T) {
	taken := func(names ...string) func(string) bool {
		return func(n string) bool { return slices.Contains(names, n) }
	}
	for _, c := range []struct {
		name  string
		taken []string
		want  string
	}{
		{"notes.md", nil, "notes.md"},
		{"notes.md", []string{"notes.md"}, "notes-2.md"},
		{"notes.md", []string{"notes.md", "notes-2.md", "notes-3.md"}, "notes-4.md"},
		{"untitled.md", []string{"untitled.md"}, "untitled-2.md"},
		{"Makefile", []string{"Makefile"}, "Makefile-2"},
		{".env", []string{".env"}, ".env-2"},
	} {
		if got := freeName(c.name, taken(c.taken...)); got != c.want {
			t.Errorf("freeName(%q, %v) = %q, want %q", c.name, c.taken, got, c.want)
		}
	}
}

func TestDraftPath(t *testing.T) {
	for _, c := range []struct {
		folder, name string
		shared       bool
		want         string
	}{
		{"/home/me/notes", "plan.md", false, "/home/me/notes/plan.md"},
		{"/home/me/notes", "ideas/plan.md", false, "/home/me/notes/ideas/plan.md"},
		{"/home/me/notes", "../../etc/passwd", false, "/home/me/notes/etc/passwd"},
		{"/home/me/notes", "/abs.md", false, "/home/me/notes/abs.md"},
		{"~/notes", "a.md", false, "~/notes/a.md"},
		{"/home/me", " ", false, "/home/me/untitled.md"},
		{"", "plan.md", true, "plan.md"},
		{"notes", "week/plan.md", true, "notes/week/plan.md"},
		{"/notes", "plan.md", true, "notes/plan.md"},
	} {
		if got := draftPath(c.folder, c.name, c.shared); got != c.want {
			t.Errorf("draftPath(%q, %q, %v) = %q, want %q", c.folder, c.name, c.shared, got, c.want)
		}
	}
}

func TestContinueList(t *testing.T) {
	for _, c := range []struct {
		line   string
		col    int // -1: the end of the line
		insert string
		end    bool
		ok     bool
	}{
		{"- milk", -1, "\n- ", false, true},
		{"* milk", -1, "\n* ", false, true},
		{"  + nested", -1, "\n  + ", false, true},
		{"1. first", -1, "\n2. ", false, true},
		{"9) ninth", -1, "\n10) ", false, true},
		{"- [ ] task", -1, "\n- [ ] ", false, true},
		{"- [x] done", -1, "\n- [ ] ", false, true},
		{"- ", -1, "", true, true},
		{"  - ", -1, "", true, true},
		{"3. ", -1, "", true, true},
		{"- [ ] ", -1, "", true, true},
		{"- milk", 4, "\n- ", false, true}, // splitting an item continues it
		{"- milk", 1, "", false, false},    // inside the marker: a plain newline
		{"plain text", -1, "", false, false},
		{"-", -1, "", false, false},
		{"---", -1, "", false, false},
		{"- - -", -1, "", false, false},
		{"#hashtag", -1, "", false, false},
		{"1.5 million", -1, "", false, false},
	} {
		col := c.col
		if col < 0 {
			col = len(c.line)
		}
		insert, end, ok := continueList(c.line, col)
		if insert != c.insert || end != c.end || ok != c.ok {
			t.Errorf("continueList(%q, %d) = (%q, %v, %v), want (%q, %v, %v)", c.line, col, insert, end, ok, c.insert, c.end, c.ok)
		}
	}
}

func TestShiftItem(t *testing.T) {
	for _, c := range []struct {
		above  []string
		line   string
		deeper bool
		indent string
		ok     bool
	}{
		{[]string{"- one"}, "- two", true, "  ", true},
		{[]string{"1. one"}, "2. two", true, "   ", true},
		{[]string{"10. ten"}, "11. eleven", true, "    ", true},
		{[]string{"- [ ] one"}, "- [ ] two", true, "  ", true},
		{[]string{"- one", "  - two"}, "  - three", true, "    ", true},
		{[]string{"- one", "  - two"}, "- three", true, "  ", true},
		{[]string{"- one", "  - two", "    - deep"}, "  - back", true, "    ", true},
		{nil, "- first", true, "", false},                          // the first item has nothing to sit under
		{[]string{"- one", "  - two"}, "    - x", true, "", false}, // already as deep as it goes
		{[]string{"intro", ""}, "- first", true, "", false},
		{[]string{"- one", "  - two"}, "  - three", false, "", true},
		{[]string{"1. one", "   - a"}, "   - b", false, "", true},
		{[]string{"- one", "  - two", "    - three"}, "    - four", false, "  ", true},
		{nil, "  - stray", false, "", true},
		{nil, "- top", false, "", false},
		{[]string{"\t- one"}, "\t- two", true, "\t\t", true},
		{[]string{"- one", "\t- two"}, "\t- three", false, "", true},
		{[]string{"- one"}, "not an item", true, "", false},
	} {
		indent, ok := shiftItem(c.above, c.line, c.deeper)
		if indent != c.indent || ok != c.ok {
			t.Errorf("shiftItem(%q, %q, deeper %v) = (%q, %v), want (%q, %v)", c.above, c.line, c.deeper, indent, ok, c.indent, c.ok)
		}
	}
}

func TestMarkdownMarks(t *testing.T) {
	src := "# Title\n\nSome `code` and ``a`b`` here.\n\n## Part\n```go\n# not a heading\nx := `raw`\n```\n####### seven\n#tag\n    # indented code\n~~~\n~~~\nend `open"
	m := markdownMarks(src)
	if want := map[int]int{0: 1, 4: 2}; len(m.headings) != len(want) || m.headings[0] != 1 || m.headings[4] != 2 {
		t.Fatalf("headings = %v, want %v", m.headings, want)
	}
	if want := []int{5, 6, 7, 8, 12, 13}; !slices.Equal(m.code, want) {
		t.Fatalf("code lines = %v, want %v", m.code, want)
	}
	var spans []string
	for _, sp := range m.spans {
		spans = append(spans, src[sp[0]:sp[1]])
	}
	if want := []string{"`code`", "``a`b``"}; !slices.Equal(spans, want) {
		t.Fatalf("code spans = %q, want %q", spans, want)
	}
	if !inFence("text\n```\ncode\n") || inFence("text\n```\ncode\n```\n") || inFence("") || !inFence("~~~\n") {
		t.Fatal("inFence misreads a fence")
	}
}

func TestIsMarkdown(t *testing.T) {
	for name, want := range map[string]bool{"a.md": true, "B.MARKDOWN": true, "notes.txt": true, "main.go": false, "Makefile": false, "x.json": false} {
		if isMarkdown(name) != want {
			t.Errorf("isMarkdown(%q) = %v", name, !want)
		}
	}
}
