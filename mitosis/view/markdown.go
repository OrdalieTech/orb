package view

import (
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/OrdalieTech/orb/internal/mermaid"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// Block is one block of markdown an app lays out: a paragraph (p), heading (h), list item (li),
// quote, code, a drawn diagram (art), table, image, or rule. Items of nested lists and what follows
// their first paragraph carry a Depth; a quote holds blocks of its own.
type Block struct {
	Type   string     `json:"type"`
	Level  int        `json:"level,omitempty"`
	Mark   string     `json:"mark,omitempty"`
	Depth  int        `json:"depth,omitempty"`
	Spans  []Span     `json:"spans,omitempty"`
	Lang   string     `json:"lang,omitempty"`
	Text   string     `json:"text,omitempty"`
	Src    string     `json:"src,omitempty"`
	Blocks []Block    `json:"blocks,omitempty"`
	Rows   [][][]Span `json:"rows,omitempty"` // the first row is the header
}

// Span is a run of text in one style.
type Span struct {
	Text   string `json:"t"`
	Bold   bool   `json:"b,omitempty"`
	Italic bool   `json:"i,omitempty"`
	Code   bool   `json:"c,omitempty"`
	Strike bool   `json:"s,omitempty"`
	Href   string `json:"h,omitempty"`
}

// ponytail: goldmark keeps parse state per call, so one parser is safe to share.
var markdown = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList, extension.Linkify)).Parser()

// Blocks parses what a model wrote. A Mermaid block is drawn once its message is [done]; while
// it streams, and when it does not parse, it stays code.
func Blocks(md string, done bool) []Block {
	src := []byte(md)
	return children(markdown.Parse(text.NewReader(src)), src, 0, done)
}

func children(n ast.Node, src []byte, depth int, done bool) []Block {
	var out []Block
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		out = append(out, block(c, src, depth, done)...)
	}
	return out
}

func block(n ast.Node, src []byte, depth int, done bool) []Block {
	switch n := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		return paragraphBlocks(n, src, depth)
	case *ast.Heading:
		return []Block{{Type: "h", Level: n.Level, Depth: depth, Spans: spans(n, src)}}
	case *ast.ThematicBreak:
		return []Block{{Type: "rule", Depth: depth}}
	case *ast.Blockquote:
		return []Block{{Type: "quote", Depth: depth, Blocks: children(n, src, 0, done)}}
	case *ast.FencedCodeBlock:
		lang, code := string(n.Language(src)), raw(n, src)
		if lang == "mermaid" && done {
			if art := mermaid.Render(code); art != nil {
				return []Block{{Type: "art", Depth: depth, Text: strings.Join(art.Plain, "\n")}}
			}
		}
		return []Block{{Type: "code", Lang: lang, Depth: depth, Text: code}}
	case *ast.CodeBlock:
		return []Block{{Type: "code", Depth: depth, Text: raw(n, src)}}
	case *ast.HTMLBlock:
		return []Block{{Type: "p", Depth: depth, Spans: []Span{{Text: raw(n, src)}}}}
	case *ast.List:
		var out []Block
		number := n.Start
		for item := n.FirstChild(); item != nil; item = item.NextSibling() {
			li := Block{Type: "li", Mark: "·", Depth: depth}
			if n.IsOrdered() {
				li.Mark, number = strconv.Itoa(number)+string(n.Marker), number+1
			}
			c := item.FirstChild()
			var extra []Block
			if _, ok := c.(*ast.Paragraph); ok {
				parts := paragraphBlocks(c, src, depth+1)
				if len(parts) > 0 && parts[0].Type == "p" {
					li.Spans, extra = parts[0].Spans, parts[1:]
				} else {
					extra = parts
				}
				c = c.NextSibling()
			} else if _, ok := c.(*ast.TextBlock); ok {
				parts := paragraphBlocks(c, src, depth+1)
				if len(parts) > 0 && parts[0].Type == "p" {
					li.Spans, extra = parts[0].Spans, parts[1:]
				} else {
					extra = parts
				}
				c = c.NextSibling()
			}
			if len(li.Spans) > 0 || len(extra) == 0 {
				out = append(out, li)
			}
			out = append(out, extra...)
			for ; c != nil; c = c.NextSibling() {
				out = append(out, block(c, src, depth+1, done)...)
			}
		}
		return out
	case *extast.Table:
		table := Block{Type: "table", Depth: depth}
		for row := n.FirstChild(); row != nil; row = row.NextSibling() {
			var cells [][]Span
			for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
				cells = append(cells, spans(cell, src))
			}
			table.Rows = append(table.Rows, cells)
		}
		return []Block{table}
	}
	return nil
}

// safeImageSrc allows http(s) URLs or clean local/workspace file paths, rejecting
// executable schemes (javascript:, data:, vbscript:, file:, etc.).
func safeImageSrc(dest string) string {
	s := strings.TrimSpace(dest)
	if s == "" || strings.ContainsAny(s, "\r\n\x00") {
		return ""
	}
	if strings.Contains(s, "://") || strings.HasPrefix(strings.ToLower(s), "javascript:") || strings.HasPrefix(strings.ToLower(s), "data:") || strings.HasPrefix(strings.ToLower(s), "vbscript:") {
		return web(s)
	}
	if u, err := url.Parse(s); err == nil && u.Scheme != "" {
		// Reject unknown schemes (only Windows drive letters like C:\... have 1-letter schemes).
		if len(u.Scheme) > 1 {
			return ""
		}
	}
	return s
}

func imageAlt(img *ast.Image, src []byte) string {
	var b strings.Builder
	var walk func(ast.Node)
	walk = func(n ast.Node) {
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			switch c := c.(type) {
			case *ast.Text:
				b.Write(c.Segment.Value(src))
			case *ast.String:
				b.Write(c.Value)
			default:
				walk(c)
			}
		}
	}
	walk(img)
	return strings.TrimSpace(b.String())
}

// paragraphBlocks turns a paragraph into p blocks and standalone image blocks so
// `![Caption](/path/to/shot.png)` renders inline as real media across clients.
func paragraphBlocks(n ast.Node, src []byte, depth int) []Block {
	hasImage := false
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if _, ok := c.(*ast.Image); ok {
			hasImage = true
			break
		}
	}
	if !hasImage {
		return []Block{{Type: "p", Depth: depth, Spans: spans(n, src)}}
	}
	var out []Block
	var buf []Span
	flush := func() {
		for len(buf) > 0 && strings.TrimSpace(buf[0].Text) == "" {
			buf = buf[1:]
		}
		for len(buf) > 0 && strings.TrimSpace(buf[len(buf)-1].Text) == "" {
			buf = buf[:len(buf)-1]
		}
		if len(buf) > 0 {
			buf[0].Text = strings.TrimLeft(buf[0].Text, "\n")
			buf[len(buf)-1].Text = strings.TrimRight(buf[len(buf)-1].Text, "\n")
			out = append(out, Block{Type: "p", Depth: depth, Spans: buf})
			buf = nil
		}
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if img, ok := c.(*ast.Image); ok {
			if dst := safeImageSrc(string(img.Destination)); dst != "" {
				flush()
				out = append(out, Block{Type: "image", Depth: depth, Text: imageAlt(img, src), Src: dst})
				continue
			}
		}
		collectSpans(c, src, Span{}, &buf)
	}
	flush()
	return out
}

func collectSpans(c ast.Node, src []byte, style Span, out *[]Span) {
	add := func(st Span, s string) {
		if s == "" {
			return
		}
		if last := len(*out) - 1; last >= 0 {
			prev := (*out)[last]
			if prev.Bold == st.Bold && prev.Italic == st.Italic && prev.Code == st.Code && prev.Strike == st.Strike && prev.Href == st.Href {
				(*out)[last].Text += s
				return
			}
		}
		st.Text = s
		*out = append(*out, st)
	}
	switch c := c.(type) {
	case *ast.Text:
		add(style, string(c.Segment.Value(src)))
		if c.SoftLineBreak() || c.HardLineBreak() {
			add(style, "\n")
		}
	case *ast.String:
		add(style, string(c.Value))
	case *ast.CodeSpan:
		code := style
		code.Code = true
		var b strings.Builder
		for t := c.FirstChild(); t != nil; t = t.NextSibling() {
			if t, ok := t.(*ast.Text); ok {
				b.Write(t.Segment.Value(src))
			}
		}
		add(code, b.String())
	case *ast.Emphasis:
		em := style
		em.Bold, em.Italic = em.Bold || c.Level >= 2, em.Italic || c.Level == 1
		for ch := c.FirstChild(); ch != nil; ch = ch.NextSibling() {
			collectSpans(ch, src, em, out)
		}
	case *extast.Strikethrough:
		struck := style
		struck.Strike = true
		for ch := c.FirstChild(); ch != nil; ch = ch.NextSibling() {
			collectSpans(ch, src, struck, out)
		}
	case *ast.Link:
		link := style
		link.Href = web(string(c.Destination), "mailto")
		for ch := c.FirstChild(); ch != nil; ch = ch.NextSibling() {
			collectSpans(ch, src, link, out)
		}
	case *ast.AutoLink:
		link, href := style, string(c.URL(src))
		if c.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(href, "mailto:") {
			href = "mailto:" + href
		}
		link.Href = web(href, "mailto")
		add(link, string(c.Label(src)))
	case *ast.RawHTML:
		for i := 0; i < c.Segments.Len(); i++ {
			segment := c.Segments.At(i)
			add(style, string(segment.Value(src)))
		}
	case *extast.TaskCheckBox:
		add(style, map[bool]string{true: "☑ ", false: "☐ "}[c.IsChecked])
	default:
		for ch := c.FirstChild(); ch != nil; ch = ch.NextSibling() {
			collectSpans(ch, src, style, out)
		}
	}
}

// web is [href] when it leads to the web (or one of [also]'s schemes), "" otherwise: what a model
// writes, or a peer sends, never points an app at a file, a script or another app.
func web(href string, also ...string) string {
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil || u.Host == "" && u.Opaque == "" || !slices.Contains(append([]string{"http", "https"}, also...), strings.ToLower(u.Scheme)) {
		return ""
	}
	return u.String()
}

// raw is a block's own lines, as written.
func raw(n ast.Node, src []byte) string {
	var b strings.Builder
	for i := 0; i < n.Lines().Len(); i++ {
		line := n.Lines().At(i)
		b.Write(line.Value(src))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// spans flattens a block's inline content into styled runs; a line break inside a paragraph is
// kept, as chat writers mean it.
func spans(n ast.Node, src []byte) []Span {
	var out []Span
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		collectSpans(c, src, Span{}, &out)
	}
	return out
}

// BlocksMarkdown serializes parsed blocks back into clean Markdown.
// Adjacent list items are joined with a single newline; other blocks are separated by a blank line.
func BlocksMarkdown(blocks []Block) string {
	type item struct {
		kind string
		text string
	}
	var out []item
	for _, b := range blocks {
		if txt := b.Markdown(); txt != "" {
			out = append(out, item{b.Type, txt})
		}
	}
	var buf strings.Builder
	for i, it := range out {
		if i > 0 {
			if it.kind == "li" && out[i-1].kind == "li" {
				buf.WriteString("\n")
			} else {
				buf.WriteString("\n\n")
			}
		}
		buf.WriteString(it.text)
	}
	return buf.String()
}

// Markdown serializes a single block back into clean Markdown.
func (b Block) Markdown() string {
	switch b.Type {
	case "p":
		return SpansMarkdown(b.Spans)
	case "h":
		lvl := max(1, min(6, b.Level))
		return strings.Repeat("#", lvl) + " " + SpansMarkdown(b.Spans)
	case "li":
		mark := b.Mark
		if mark == "" || mark == "·" {
			mark = "-"
		}
		return strings.Repeat("  ", max(0, b.Depth)) + mark + " " + SpansMarkdown(b.Spans)
	case "quote":
		return quotePrefix(BlocksMarkdown(b.Blocks))
	case "code", "art":
		lang := b.Lang
		if b.Type == "art" && lang == "" {
			lang = "text"
		}
		return fenceCode(lang, b.Text)
	case "table":
		return TableMarkdown(b.Rows)
	case "image":
		if b.Src == "" {
			return b.Text
		}
		return "![" + b.Text + "](" + b.Src + ")"
	case "rule":
		return "---"
	}
	return ""
}

// SpansMarkdown serializes styled inline spans back into clean Markdown.
func SpansMarkdown(ss []Span) string {
	var out strings.Builder
	for _, s := range ss {
		out.WriteString(formatSpanMarkdown(s))
	}
	return out.String()
}

// TableMarkdown serializes table rows (header first) as a clean GFM Markdown table.
func TableMarkdown(rows [][][]Span) string {
	if len(rows) == 0 {
		return ""
	}
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	if cols == 0 {
		return ""
	}
	lines := make([]string, 0, len(rows)+1)
	for ri, row := range rows {
		vals := make([]string, cols)
		for ci := range cols {
			if ci < len(row) {
				vals[ci] = escapeTableCell(SpansMarkdown(row[ci]))
			}
		}
		lines = append(lines, "| "+strings.Join(vals, " | ")+" |")
		if ri == 0 {
			sep := make([]string, cols)
			for ci := range sep {
				sep[ci] = "---"
			}
			lines = append(lines, "| "+strings.Join(sep, " | ")+" |")
		}
	}
	return strings.Join(lines, "\n")
}

func formatSpanMarkdown(s Span) string {
	text := s.Text
	if text == "" {
		return ""
	}
	if s.Code {
		ticks := "`"
		for strings.Contains(text, ticks) {
			ticks += "`"
		}
		if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
			text = " " + text + " "
		}
		inner := ticks + text + ticks
		if s.Href != "" {
			return "[" + inner + "](" + s.Href + ")"
		}
		return inner
	}
	// Keep surrounding whitespace outside emphasis delimiters so Markdown remains valid.
	lead := len(text) - len(strings.TrimLeft(text, " \t\n"))
	trail := len(text) - len(strings.TrimRight(text, " \t\n"))
	if lead+trail >= len(text) {
		return text
	}
	core := text[lead : len(text)-trail]
	switch {
	case s.Bold && s.Italic:
		core = "***" + core + "***"
	case s.Bold:
		core = "**" + core + "**"
	case s.Italic:
		core = "*" + core + "*"
	}
	if s.Strike {
		core = "~~" + core + "~~"
	}
	if s.Href != "" {
		core = "[" + core + "](" + s.Href + ")"
	}
	return text[:lead] + core + text[len(text)-trail:]
}

func fenceCode(lang, text string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + lang + "\n" + text + "\n" + fence
}

func escapeTableCell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\n", "<br>")
	return strings.TrimSpace(s)
}

func quotePrefix(text string) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if line == "" {
			lines[i] = ">"
		} else {
			lines[i] = "> " + line
		}
	}
	return strings.Join(lines, "\n")
}
