package main

import (
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The text work of the file editor (docs/DESIGN.md, "Files and the editor"): naming a new file
// from its first line, and Markdown's lists, headings and code. Pure, so tests read them whole.

// slugMax caps a name taken from a first line, so a long sentence names a file, not a paragraph.
const slugMax = 60

// suggestName is the name a draft takes from its first line of words: "# Rate limiter notes"
// gives rate-limiter-notes.md, a draft with no words untitled.md.
func suggestName(text string) string {
	first := ""
	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(line) != "" {
			first = line
			break
		}
	}
	// What leads a line in Markdown (a heading's #, a list's marker, a quote) is no part of its words.
	first = strings.TrimLeft(strings.TrimSpace(first), "#>")
	if it, ok := parseListItem(strings.TrimSpace(first)); ok {
		first = strings.TrimSpace(first)[it.text:]
	}
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(first) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
			continue
		}
		dash = true
	}
	slug := b.String()
	if len(slug) > slugMax {
		cut := slug[:slugMax]
		for !utf8.ValidString(cut) {
			cut = cut[:len(cut)-1]
		}
		if i := strings.LastIndexByte(cut, '-'); i > slugMax/2 {
			cut = cut[:i]
		}
		slug = cut
	}
	if slug == "" {
		slug = "untitled"
	}
	return slug + ".md"
}

// freeName is name, or name with -2, -3… before its extension when a file of that name exists.
func freeName(name string, taken func(string) bool) string {
	if !taken(name) {
		return name
	}
	ext := path.Ext(name)
	base := strings.TrimSuffix(name, ext)
	if base == "" {
		base, ext = name, ""
	}
	for n := 2; ; n++ {
		if next := base + "-" + strconv.Itoa(n) + ext; !taken(next) {
			return next
		}
	}
}

// draftPath is where a draft named name is written in folder: a / in the name puts it in that
// subfolder, never above the folder. The Mitosis shared files have no leading slash.
func draftPath(folder, name string, shared bool) string {
	var parts []string
	for part := range strings.SplitSeq(name, "/") {
		if part = strings.TrimSpace(part); part != "" && part != "." && part != ".." {
			parts = append(parts, part)
		}
	}
	rel := strings.Join(parts, "/")
	if rel == "" {
		rel = "untitled.md"
	}
	if shared {
		return strings.TrimPrefix(path.Join(strings.TrimPrefix(folder, "/"), rel), "/")
	}
	return path.Join(folder, rel)
}

// listItem is the lead of a Markdown list item: its indentation, its marker (-, *, + or a number
// with . or )), whether a task box follows, and the byte where its text starts.
type listItem struct {
	indent string
	marker string
	task   bool
	text   int
}

// parseListItem reads a line as a list item, a thematic break (- - -) not being one.
func parseListItem(line string) (listItem, bool) {
	i := len(line) - len(strings.TrimLeft(line, " \t"))
	it := listItem{indent: line[:i]}
	rest := line[i:]
	switch {
	case rest == "":
		return it, false
	case strings.ContainsRune("-*+", rune(rest[0])):
		if thematicBreak(rest) {
			return it, false
		}
		it.marker = rest[:1]
	default:
		n := 0
		for n < len(rest) && n < 9 && rest[n] >= '0' && rest[n] <= '9' {
			n++
		}
		if n == 0 || n >= len(rest) || rest[n] != '.' && rest[n] != ')' {
			return it, false
		}
		it.marker = rest[:n+1]
	}
	after := rest[len(it.marker):]
	if after == "" || after[0] != ' ' && after[0] != '\t' {
		return it, false
	}
	it.text = i + len(it.marker) + len(after) - len(strings.TrimLeft(after, " \t"))
	if box := line[it.text:]; len(box) >= 3 && box[0] == '[' && strings.ContainsRune(" xX", rune(box[1])) && box[2] == ']' &&
		(len(box) == 3 || box[3] == ' ' || box[3] == '\t') {
		it.task = true
		it.text += 3
		it.text += len(line[it.text:]) - len(strings.TrimLeft(line[it.text:], " \t"))
	}
	return it, true
}

// thematicBreak says a line is three or more of one of - * _, spaces between.
func thematicBreak(s string) bool {
	n := 0
	for _, r := range s {
		switch {
		case r == rune(s[0]):
			n++
		case r != ' ' && r != '\t':
			return false
		}
	}
	return n >= 3
}

// continueList is what ⏎ at byte col of a Markdown line does to a list: insert is the new line's
// lead ("\n- ", "\n2. ", "\n- [ ] "); end says the item is empty, so ⏎ ends the list and takes
// its lead away instead. ok is false outside a list item's text, where ⏎ is a plain newline.
func continueList(line string, col int) (insert string, end, ok bool) {
	it, ok := parseListItem(line)
	if !ok || col < len(it.indent)+len(it.marker)+1 {
		return "", false, false
	}
	if strings.TrimSpace(line[it.text:]) == "" {
		return "", true, true
	}
	marker := it.marker
	if n, err := strconv.Atoi(marker[:len(marker)-1]); err == nil {
		marker = strconv.Itoa(n+1) + marker[len(marker)-1:]
	}
	insert = "\n" + it.indent + marker + " "
	if it.task {
		insert += "[ ] "
	}
	return insert, false, true
}

// shiftItem is the indentation ⇥ (deeper) or ⇧⇥ gives a list item, from the lines above it
// (nearest last): one level in sits under the text of the item above, so the item nests as
// CommonMark reads it ("- " is 2 columns, "1. " 3); one level out goes back to its parent's.
// A list indented with tabs moves a tab at a time. ok is false when the item can go no further.
func shiftItem(above []string, line string, deeper bool) (indent string, ok bool) {
	it, isItem := parseListItem(line)
	if !isItem {
		return "", false
	}
	cur := columns(it.indent)
	for i := len(above) - 1; i >= 0; i-- {
		prev, isPrev := parseListItem(above[i])
		if !isPrev {
			if strings.TrimSpace(above[i]) == "" || columns(above[i][:len(above[i])-len(strings.TrimLeft(above[i], " \t"))]) > 0 {
				continue
			}
			break // a paragraph at the margin ends the list
		}
		at := columns(prev.indent)
		tabs := strings.Contains(prev.indent+it.indent, "\t")
		if deeper {
			if at > cur {
				continue
			}
			if tabs {
				return it.indent + "\t", true
			}
			under := columns(above[i][:prev.text])
			if prev.task {
				under = columns(above[i][:len(prev.indent)+len(prev.marker)+1])
			}
			if under <= cur {
				return "", false
			}
			return strings.Repeat(" ", under), true
		}
		if at < cur {
			return prev.indent, true
		}
	}
	if !deeper && cur > 0 {
		return "", true
	}
	return "", false
}

// columns is how wide leading white space is, a tab to the next stop of 4.
func columns(ws string) int {
	n := 0
	for _, r := range ws {
		if r == '\t' {
			n += 4 - n%4
		} else {
			n++
		}
	}
	return n
}

// mdMarks are what a Markdown text sets apart: its headings by line and level, the lines of its
// fenced code blocks, and its code spans as byte ranges of the text.
type mdMarks struct {
	headings map[int]int
	code     []int
	spans    [][2]int
}

// markdownMarks reads src's headings, fenced code and code spans.
func markdownMarks(src string) mdMarks {
	m := mdMarks{headings: map[int]int{}}
	fence := ""
	off := 0
	for i, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		switch {
		case fence != "":
			m.code = append(m.code, i)
			if strings.HasPrefix(trimmed, fence) && strings.TrimSpace(strings.TrimLeft(trimmed, fence[:1])) == "" {
				fence = ""
			}
		case len(line)-len(trimmed) < 4 && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")):
			fence = trimmed[:3]
			m.code = append(m.code, i)
		default:
			if level := headingLevel(trimmed); level > 0 && len(line)-len(trimmed) < 4 {
				m.headings[i] = level
			}
			m.spans = append(m.spans, codeSpans(line, off)...)
		}
		off += len(line) + 1
	}
	return m
}

// headingLevel is an ATX heading's level, 0 for a line that is none.
func headingLevel(line string) int {
	n := 0
	for n < len(line) && line[n] == '#' {
		n++
	}
	if n == 0 || n > 6 || n < len(line) && line[n] != ' ' && line[n] != '\t' {
		return 0
	}
	return n
}

// codeSpans are the `code` spans of a line, from off, backticks included: a run of backticks
// opens one that the next run of as many closes.
func codeSpans(line string, off int) [][2]int {
	run := func(i int) int {
		n := 0
		for i+n < len(line) && line[i+n] == '`' {
			n++
		}
		return n
	}
	var out [][2]int
	for i := 0; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		n, end := run(i), -1
		for j := i + run(i); j < len(line); {
			if line[j] != '`' {
				j++
				continue
			}
			if m := run(j); m == n {
				end = j
				break
			} else {
				j += m
			}
		}
		if end < 0 {
			i += n
			continue
		}
		out = append(out, [2]int{off + i, off + end + n})
		i = end + n
	}
	return out
}

// inFence says the line after before (the text up to that line) sits in a fenced code block.
func inFence(before string) bool {
	fence := ""
	for line := range strings.SplitSeq(before, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) && strings.TrimSpace(strings.TrimLeft(trimmed, fence[:1])) == "" {
				fence = ""
			}
			continue
		}
		if len(line)-len(trimmed) < 4 && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")) {
			fence = trimmed[:3]
		}
	}
	return fence != ""
}

// isMarkdown says a file is edited as prose.
func isMarkdown(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".md", ".markdown", ".mdown", ".mkd", ".txt":
		return true
	}
	return false
}
