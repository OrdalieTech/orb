package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Sidebar length and row actions (DESIGN.md). Home lists a month: the list ends with `Older
// conversations · N`, and reaching it asks the view for the next 100. Under the pointer a row's
// age gives way to archive and delete keys: archive takes the row out at once, `Archived · undo`
// at the sidebar's foot for 5 s; delete asks in place first.

// archivedRow is the row just archived, which `Archived · undo` brings back to its place: its
// entry, and the row that was above it (prev, "" for the first). shown is when the line first
// showed, from which it lasts 5 s.
type archivedRow struct {
	key, title, prev string
	entry            Entry
	shown            time.Time
}

// foundOlder is what the view found for want over every conversation (the `search` intent): for
// q, entries.
type foundOlder struct {
	want, q string
	entries []Entry
}

// undoFor is how long `Archived · undo` stays.
const undoFor = 5 * time.Second

// olderLine ends the list while Home holds conversations back: `Older conversations · N` in the
// date labels' style. Drawn (in view, or within a screen of it) or clicked, it asks for the next
// 100.
func (a *app) olderLine(n int) {
	line := dateHead(fmt.Sprintf("Older conversations · %d", n), false).Label("Older conversations").Role(ui.RoleButton)
	onPress(line, a.askOlder)
	ui.Current().After(0, a.askOlder)
}

// askOlder asks the view for the next older conversations, once for what Home holds now.
func (a *app) askOlder() {
	if a.o.home.Older == 0 || a.olderAt == len(a.o.home.Entries) {
		return
	}
	a.olderAt = len(a.o.home.Entries)
	a.o.send("older")
}

// rowKeys are a row's archive and delete keys, over the end of its first line, seen while the
// pointer is over the row; delete only for a conversation the view can delete.
func (a *app) rowKeys(it sbItem) {
	pal := p()
	ui.Row().Style(s.Attach(s.AnchorTopRight, s.AnchorTopRight), s.Top(4), s.Right(6), s.Padding(0, 0, 0, 6), s.Gap(2), s.Radius(rowR),
		s.Background(pal.sunk), s.Opacity(0), s.GroupHover(s.Opacity(1)), ui.Animate(&ui.Transition{Animation: hovering, Opacity: true})).Unselectable().Children(func() {
		rowKey("archive", "Archive", func() { a.archiveRow(it) })
		if it.entry.Deletable {
			rowKey("trash", "Delete", func() { a.deleting = it.key; a.bump() })
		}
	})
}

// rowKey is a quiet 24 square key holding a 14px glyph, faint, fg under the pointer.
func rowKey(kind, tip string, fn func()) {
	pal := p()
	ui.Box().Label(tip).Role(ui.RoleButton).Style(s.Width(24), s.Height(24), s.Radius(rowR), s.NoShrink(true), s.Cursor(s.CursorPointer)).Draw(func(pt *ui.Painter, r ui.Rect) {
		ink := pal.faint
		if pt.Hovered() {
			ink = pal.fg
		}
		const g = 14
		drawIcon(pt, kind, ui.Rect{X: r.X + (r.W-g)/2, Y: r.Y + (r.H-g)/2, W: g, H: g}, ink)
	}).Tooltip(tip).OnClick(fn)
}

// archiveRow archives a row's conversation and takes the row out at once.
func (a *app) archiveRow(it sbItem) {
	a.o.send("archive", "key", it.entry.Key, "archived", true)
	a.tidied[it.entry.Key] = true
	u := &archivedRow{key: it.entry.Key, title: it.title, entry: it.entry}
	if i := slices.Index(a.sbHeld, it.key); i > 0 {
		u.prev = a.sbHeld[i-1]
	}
	a.unarchive = u
	if a.deleting == it.key {
		a.deleting = ""
	}
	a.bump()
}

// unarchiveRow brings the row just archived back to its place at once, the pointer over the
// sidebar or not: the held order is for what changes elsewhere, not for the person's own undo. It
// shows where it was until Home lists it again.
func (a *app) unarchiveRow() {
	u := a.unarchive
	if u == nil {
		return
	}
	a.o.send("archive", "key", u.key, "archived", false)
	delete(a.tidied, u.key)
	if !slices.Contains(a.sbHeld, u.key) {
		at := 0
		if i := slices.Index(a.sbHeld, u.prev); i >= 0 {
			at = i + 1
		}
		a.sbHeld = slices.Insert(a.sbHeld, at, u.key)
	}
	a.unarchive, a.restored = nil, u
	a.bump()
}

// withRestored puts the row just brought back after the row that was above it, while Home does
// not list it (it may have taken it out meanwhile); once Home lists it, Home places it.
func (a *app) withRestored(out []sbItem) []sbItem {
	r := a.restored
	if r == nil {
		return out
	}
	if slices.ContainsFunc(a.o.home.Entries, func(e Entry) bool { return e.Key == r.key }) {
		a.restored = nil
		return out
	}
	at := 0
	if i := slices.IndexFunc(out, func(it sbItem) bool { return it.key == r.prev }); i >= 0 {
		at = i + 1
	}
	return slices.Insert(out, at, a.entryItem(r.entry))
}

// deleteRow deletes a row's conversation for good, after `Delete forever?` was answered.
func (a *app) deleteRow(it sbItem) {
	a.o.send("delete", "key", it.entry.Key)
	a.tidied[it.entry.Key] = true
	a.deleting = ""
	a.bump()
}

// deleteAsk is the subtitle of a row asked to delete: `Delete forever?` in crimson, then the
// delete and keep keys; only delete deletes.
func (a *app) deleteAsk(it sbItem) {
	pal := p()
	ui.Text("Delete forever?").Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(secondary), s.TextColor(pal.failInk()), s.SingleLine(true))
	word := func(text string, ink s.Color, fn func()) {
		ui.Text(text).Label(text).Role(ui.RoleButton).Style(s.Padding(0, 5), s.Radius(soft), s.FontSize(secondary), s.FontWeight(s.Weight(medium)), s.TextColor(ink), s.SingleLine(true), s.NoShrink(true),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(pal.onSide())), ui.Animate(&ui.Transition{Animation: hovering, Colors: true})).Unselectable().OnClick(fn)
	}
	word("delete", pal.failInk(), func() { a.deleteRow(it) })
	word("keep", pal.mute, func() { a.deleting = ""; a.bump() })
}

// undoLine is `Archived · undo` at the sidebar's foot, for 5 s after a row is archived.
func (a *app) undoLine() {
	u := a.unarchive
	if u == nil {
		return
	}
	c, pal := ui.Current(), p()
	if u.shown.IsZero() {
		u.shown = c.Now()
	}
	left := undoFor - c.Now().Sub(u.shown)
	if left <= 0 {
		a.unarchive = nil
		return
	}
	c.After(left, func() {
		if a.unarchive == u {
			a.unarchive = nil
			a.bump()
		}
	})
	ui.Row().Key("sb-undo").Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 8), s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text("Archived").Style(s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true)).Tooltip(u.title)
		ui.Text("·").Style(s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true))
		undo := ui.Text("undo").Label("Undo archive").Role(ui.RoleButton).Style(s.FontSize(secondary), s.FontWeight(s.Weight(medium)), s.TextColor(pal.fg), s.SingleLine(true))
		onPress(undo, a.unarchiveRow)
	})
}

// waiting is how many conversations wait for the person: those with an answer not seen yet and
// those asking, as Home lists them (loaded or not), less those archived or deleted here.
func (a *app) waiting() int {
	n := 0
	for _, e := range a.o.home.Entries {
		if !a.tidied[e.Key] && (e.Unread > 0 || e.Asks || e.State == "asking") {
			n++
		}
	}
	return n
}

// syncBadge puts how many conversations wait on the app's icon, when it changed: absent at zero.
func (a *app) syncBadge() {
	if a.setBadge == nil || a.o == nil {
		return
	}
	if n := a.waiting(); n != a.badge {
		a.badge = n
		a.setBadge(n)
	}
}

// unreadDot is the 7px dot of a conversation that answered while it was not on screen.
func unreadDot(attrs ...s.Attr) ui.Element {
	return dot(p().active, 7, false, false).Style(s.NoShrink(true), s.Of(attrs...)).Label("New answer")
}

// findAll asks the view, 150 ms after the person stops typing, for the conversations matching q
// among all of them, so search reaches what Home no longer lists.
func (a *app) findAll(c *ui.Context, q string) {
	q = strings.TrimSpace(q)
	a.olderFound.want = q
	if q == "" {
		a.olderFound.q, a.olderFound.entries = "", nil
		return
	}
	c.After(150*time.Millisecond, func() {
		if a.olderFound.want != q {
			return
		}
		then(a.o, func(entries []Entry, err error) {
			if err != nil || a.olderFound.want != q {
				return
			}
			a.olderFound.q, a.olderFound.entries = q, entries
			a.bumpOverlayFilter()
		}, "search", "text", q)
	})
}

// olderMatches are the conversations the view found for q that Home does not list, under an
// `Older` label, as the search panel shows them after Home's.
func (a *app) olderMatches(q string) []launcherItem {
	f := a.olderFound
	if f.q == "" || f.q != strings.TrimSpace(q) {
		return nil
	}
	listed := map[string]bool{}
	for _, e := range a.o.home.Entries {
		listed[e.Key] = true
	}
	var out []launcherItem
	for _, e := range f.entries {
		if listed[e.Key] || a.tidied[e.Key] {
			continue
		}
		row, entry := a.entryItem(e), e
		li := launcherItem{id: "older:" + e.Key, title: row.title, row: &row, thread: &entry, open: func(side string) { a.openRow(row, side) }}
		if len(out) == 0 {
			li.head = "Older"
		}
		out = append(out, li)
	}
	return out
}
