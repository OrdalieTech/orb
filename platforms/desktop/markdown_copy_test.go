package main

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSpansSliceToMarkdown(t *testing.T) {
	ss := []Span{
		{Text: "Use "},
		{Text: "go test", Code: true},
		{Text: " with "},
		{Text: "race detection", Bold: true},
		{Text: " (see "},
		{Text: "docs", Href: "https://example.com"},
		{Text: ")."},
	}
	got := spansToMarkdown(ss)
	want := "Use `go test` with **race detection** (see [docs](https://example.com))."
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// Partial slice across bold + code boundaries ("go test with race").
	partial := spansSliceToMarkdown(ss, 4, 21)
	if partial != "`go test` with **race**" {
		t.Fatalf("partial = %q", partial)
	}
}

func TestTableToMarkdown(t *testing.T) {
	rows := [][][]Span{
		{{{Text: "Name"}}, {{Text: "Flags"}}},
		{{{Text: "read", Code: true}}, {{Text: "a | b"}}},
	}
	got := tableToMarkdown(rows)
	want := "| Name | Flags |\n| --- | --- |\n| `read` | a \\| b |"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestNumericColumns(t *testing.T) {
	table := func(rows ...[]string) [][][]Span {
		out := make([][][]Span, len(rows))
		for r, row := range rows {
			for _, text := range row {
				out[r] = append(out[r], []Span{{Text: text}})
			}
		}
		return out
	}
	for _, tc := range []struct {
		name string
		rows [][][]Span
		want []bool
	}{
		{"benchmark", table(
			[]string{"", "before", "after"},
			[]string{"p99, 64 goroutines", "4.82 ms", "0.19 ms"},
			[]string{"throughput", "2.1M ops/s", "26.4M ops/s"},
			[]string{"allocations per op", "2", "0"},
		), []bool{false, true, true}},
		{"signs, units and a placeholder", table(
			[]string{"metric", "share", "speedup", "cost", "delta"},
			[]string{"a", "42%", "12.5x", "$1,024.50", "-0.5"},
			[]string{"b", "\u2014", "3\u00d7", "$3", "+18"},
		), []bool{false, true, true, true, true}},
		{"words, versions, dates and times", table(
			[]string{"name", "version", "date", "time", "note"},
			[]string{"orb", "v1.2.3", "2025-04-12", "12:40", "4.82 ms then 0.19 ms"},
			[]string{"pi", "1.8", "2025-04-13", "09:10", "fast"},
		), []bool{false, false, false, false, false}},
		{"header only", table([]string{"only", "a header"}), []bool{false, false}},
		{"empty", nil, []bool{}},
	} {
		if got := numericColumns(tc.rows); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCopyRecorderMultiBlockAndPartialTable(t *testing.T) {
	rec := newCopyRecorder()
	var els [11]ui.Element
	tt := ui.NewTester(func() {
		for i := 1; i <= 10; i++ {
			els[i] = ui.Text("")
		}
	}, 400, 300)
	tt.Frame()
	rec.record(els[1], mdPart{kind: "h", level: 2, spans: []Span{{Text: "Summary"}}})
	rec.record(els[2], mdPart{kind: "li", mark: "·", depth: 0, spans: []Span{{Text: "First "}, {Text: "item", Bold: true}}})
	rec.record(els[3], mdPart{kind: "li", mark: "·", depth: 1, spans: []Span{{Text: "Nested"}}})
	rec.record(els[4], mdPart{kind: "cell", tableID: 1, row: 0, col: 0, spans: []Span{{Text: "Col A"}}})
	rec.record(els[5], mdPart{kind: "cell", tableID: 1, row: 0, col: 1, spans: []Span{{Text: "Col B"}}})
	rec.record(els[6], mdPart{kind: "cell", tableID: 1, row: 1, col: 0, spans: []Span{{Text: "val1", Code: true}}})
	rec.record(els[7], mdPart{kind: "cell", tableID: 1, row: 1, col: 1, spans: []Span{{Text: "val2"}}})
	rec.record(els[8], mdPart{kind: "code", lang: "go", text: "fmt.Println(1)"})

	got := rec.format([]ui.SelectedText{
		{Element: els[1], Text: "Summary", Start: 0, End: 7},
		{Element: els[2], Text: "First item", Start: 0, End: 10},
		{Element: els[3], Text: "Nested", Start: 0, End: 6},
		{Element: els[4], Text: "Col A", Start: 0, End: 5},
		{Element: els[5], Text: "Col B", Start: 0, End: 5},
		{Element: els[6], Text: "val1", Start: 0, End: 4},
		{Element: els[7], Text: "val2", Start: 0, End: 4},
		{Element: els[8], Text: "fmt.Println(1)", Start: 0, End: 14},
	})
	want := "## Summary\n\n- First **item**\n  - Nested\n\n| Col A | Col B |\n| --- | --- |\n| `val1` | val2 |\n\n```go\nfmt.Println(1)\n```"
	if got != want {
		t.Fatalf("got:\n%s\n\nwant:\n%s", got, want)
	}

	// Partial selection inside a single code block copies plain code without fences.
	sub := rec.format([]ui.SelectedText{{Element: els[8], Text: "fmt.Println(1)", Start: 4, End: 11}})
	if sub != "Println" {
		t.Fatalf("partial code = %q, want %q", sub, "Println")
	}

	// Full selection of a single code block also copies clean trimmed code without fences.
	rec.record(els[9], mdPart{kind: "code", lang: "go", text: "\n  fmt.Println(1)\n\n"})
	fullCode := rec.format([]ui.SelectedText{{Element: els[9], Text: "\n  fmt.Println(1)\n\n", Start: 0, End: 19}})
	if fullCode != "fmt.Println(1)" {
		t.Fatalf("full single code = %q, want %q", fullCode, "fmt.Println(1)")
	}

	// Selecting an entire inline code span inside a paragraph omits surrounding backticks.
	rec.record(els[10], mdPart{kind: "p", spans: []Span{
		{Text: "Edit "},
		{Text: "internal/auth/middleware.go", Code: true},
		{Text: " next."},
	}})
	inlineCode := rec.format([]ui.SelectedText{{Element: els[10], Text: "Edit internal/auth/middleware.go next.", Start: 5, End: 32}})
	if inlineCode != "internal/auth/middleware.go" {
		t.Fatalf("single inline code = %q, want %q", inlineCode, "internal/auth/middleware.go")
	}

	// Single cell selection with inline code copies clean text without backticks or 1x1 pipe table.
	cell := rec.format([]ui.SelectedText{{Element: els[6], Text: "val1", Start: 0, End: 4}})
	if cell != "val1" {
		t.Fatalf("single cell = %q, want %q", cell, "val1")
	}
}
