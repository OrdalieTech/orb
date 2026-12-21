package main

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Message actions (DESIGN.md): a right-click on a message, or its quiet ⋯ on hover, opens the
// system's menu with what can be done with it. An answer copies the paragraph under the pointer,
// copies the whole answer as Markdown, or quotes the paragraph in the reply; the person's own
// message copies, opens for editing (sending it branches), or goes back into the composer; a code
// block copies its code and a table copies as tab-separated text. A copy says `copied` in place
// for 1.2 s. The text stays selectable, and with words selected, Copy and Quote take those.

// action is one item of a message's menu.
type action struct {
	label string
	do    func()
}

// actionMenu fills a menu with the actions acts gives as it opens.
func actionMenu(acts func() []action) func(*ui.Menu) {
	return panelMenu(func(m *ui.Menu) {
		for _, x := range acts() {
			m.Item(x.label).OnClick(x.do)
		}
	})
}

// copier writes to the clipboard and says `copied` where it was made for 1.2 s.
type copier struct {
	c      *ui.Context
	copied *ui.Signal[bool]
	n      *int
}

func newCopier() copier { return copier{ui.Current(), ui.NewSignal(false), new(int)} }

func (cp copier) copy(text string) {
	cp.c.Clipboard().SetText(text)
	*cp.n++
	n := *cp.n
	cp.copied.Set(true)
	cp.c.After(1200*time.Millisecond, func() {
		if *cp.n == n {
			cp.copied.Set(false)
		}
	})
}

// more is a message's quiet ⋯, seen while the pointer is over the message (its group): a click
// opens the menu a right-click does. `copied` takes its place for 1.2 s after a copy.
func more(cp copier, acts func() []action, place ...s.Attr) {
	pal := p()
	ui.Row().Style(s.Of(place...), s.Height(22), s.Align(s.Center)).Unselectable().Children(func() {
		ui.Show(cp.copied.Get, func() {
			ui.Text("copied").Style(s.Padding(0, 6), s.FontSize(labelSize), s.TextColor(pal.fg), s.SingleLine(true))
		}, func() {
			ui.Row().Label("More actions").Role(ui.RoleButton).Style(s.Height(22), s.Padding(0, 6), s.Radius(soft), s.Align(s.Center),
				s.Opacity(0), s.GroupHover(s.Opacity(1)), s.Hover(s.Background(pal.recessed)), s.Cursor(s.CursorPointer),
				ui.Animate(&ui.Transition{Animation: hovering, Opacity: true, Colors: true})).
				Menu(actionMenu(acts)).Children(func() {
				ui.Text("⋯").Style(s.FontSize(14), s.TextColor(pal.meta))
			})
		})
	})
}

// copiedNote is `copied` over the top end of what has no ⋯ (a table), for 1.2 s after a copy.
func copiedNote(cp copier) {
	pal := p()
	ui.Show(cp.copied.Get, func() {
		ui.Text("copied").Style(s.Attach(s.AnchorTopRight, s.AnchorBottomRight), s.Padding(1, 6), s.Radius(soft), s.Background(pal.float()),
			s.FontSize(labelSize), s.TextColor(pal.fg), s.SingleLine(true)).Unselectable()
	})
}

// answer is what an answer's actions need besides the paragraph: its Markdown, and the words
// selected in it.
type answer struct {
	whole, selected func() string
}

// answerActions are an answer's: Copy the paragraph (or the words selected), Copy whole answer as
// Markdown, Quote in reply.
func (a *app) answerActions(cp copier, t *Tab, para string, ans answer) []action {
	text := para
	if ans.selected != nil {
		if sel := ans.selected(); sel != "" {
			text = sel
		}
	}
	var acts []action
	if text != "" {
		acts = append(acts, action{"Copy", func() { cp.copy(text) }})
	}
	if ans.whole != nil {
		if md := ans.whole(); md != "" {
			acts = append(acts, action{"Copy whole answer", func() { cp.copy(md) }})
		}
	}
	if text != "" && t != nil {
		acts = append(acts, action{"Quote in reply", func() { a.toComposer(t.ID, quoteSelected(text)) }})
	}
	return acts
}

// youActions are the person's own message's: Copy (or the words selected), Edit and branch,
// Copy into the composer.
func (a *app) youActions(cp copier, t *Tab, you Row, selected func() string) []action {
	text := you.Text
	if sel := selected(); sel != "" {
		text = sel
	}
	var acts []action
	if strings.TrimSpace(text) != "" {
		acts = append(acts, action{"Copy", func() { cp.copy(text) }})
	}
	if you.EntryID != "" {
		acts = append(acts, action{"Edit and branch", func() { a.startEditMessage(t.ID, you.EntryID, you.Text); a.bump() }})
	}
	if strings.TrimSpace(you.Text) != "" {
		acts = append(acts, action{"Copy into the composer", func() { a.toComposer(t.ID, you.Text) }})
	}
	return acts
}

// toComposer puts text in the composer of the conversation shown, after a draft already there,
// the caret at its end, and gives it the keys, as ⌘L quotes a selection.
func (a *app) toComposer(tabID, text string) {
	if draft := a.drafts[tabID]; strings.TrimSpace(draft) != "" {
		text = strings.Repeat("\n", 2-min(2, len(draft)-len(strings.TrimRight(draft, "\n")))) + text
	}
	a.typed += text
	a.focus++
	a.bump()
}

// spansText is spans as plain text.
func spansText(sp []Span) string {
	var b strings.Builder
	for _, x := range sp {
		b.WriteString(x.Text)
	}
	return b.String()
}

// blockText is a block as plain text: a list item without its mark, a quote's blocks, a code
// block's code, a table tab-separated.
func blockText(b Block) string {
	switch b.Type {
	case "p", "h", "li":
		return spansText(b.Spans)
	case "quote":
		return blocksText(b.Blocks)
	case "code", "art":
		return b.Text
	case "table":
		return tableTSV(b.Rows)
	}
	return ""
}

// blocksText is blocks as plain text, a blank line between them, list items one a line with their
// marks.
func blocksText(blocks []Block) string {
	var out strings.Builder
	prev := ""
	for _, b := range blocks {
		text := blockText(b)
		if text == "" {
			continue
		}
		if b.Type == "li" {
			mark := b.Mark + " "
			if b.Mark == "·" || b.Mark == "" {
				mark = "- "
			}
			text = strings.Repeat("  ", b.Depth) + mark + text
		}
		if out.Len() > 0 {
			if b.Type == "li" && prev == "li" {
				out.WriteString("\n")
			} else {
				out.WriteString("\n\n")
			}
		}
		out.WriteString(text)
		prev = b.Type
	}
	return out.String()
}

// tableTSV is a table as tab-separated text, a row a line, so it pastes into a sheet as a table.
func tableTSV(rows [][][]Span) string {
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		cells := make([]string, len(row))
		for i, c := range row {
			cells[i] = strings.NewReplacer("\t", " ", "\n", " ").Replace(spansText(c))
		}
		lines = append(lines, strings.Join(cells, "\t"))
	}
	return strings.Join(lines, "\n")
}
