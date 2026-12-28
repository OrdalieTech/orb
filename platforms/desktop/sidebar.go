package main

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	defaultSidebarWidth   = 272
	collapsedSidebarWidth = 42
	minSidebarWidth       = 200
	maxSidebarWidth       = 420
)

// isSidebar: the desktop layout is the sidebar beside the main pane; the top bar stays a choice.
func (a *app) isSidebar() bool { return a.navMode != "topbar" }

// sidebarEffectiveWidth is the sidebar's width: as dragged (or the default), and on a small window
// at most a third of it, never under the minimum, so the conversation keeps its room.
func (a *app) sidebarEffectiveWidth() float32 {
	w := float32(defaultSidebarWidth)
	if a.sidebarWidth >= minSidebarWidth && a.sidebarWidth <= maxSidebarWidth {
		w = float32(a.sidebarWidth)
	}
	if a.windowWidth != nil {
		if win := a.windowWidth(); win > 0 {
			w = min(w, max(minSidebarWidth, win/3))
		}
	}
	return w
}

func (a *app) sidebarRenderedWidth() float32 {
	if !a.isSidebar() {
		return 0
	}
	if a.sidebarCollapsed {
		return collapsedSidebarWidth
	}
	return a.sidebarEffectiveWidth()
}

func (a *app) setNavMode(mode string) {
	if mode != "topbar" {
		mode = "sidebar"
	}
	if cmp.Or(a.navMode, "sidebar") == mode {
		return
	}
	a.navMode = mode
	if mode == "sidebar" {
		a.sidebarCollapsed = false
	}
	a.saveAppearance(ClientPrefs{NavMode: mode})
	a.bump()
}

func (a *app) setSidebarSide(side string) {
	if side != "right" {
		side = "left"
	}
	if cmp.Or(a.sidebarSide, "left") == side {
		return
	}
	a.sidebarSide = side
	a.saveAppearance(ClientPrefs{SidebarSide: side})
	a.bump()
}

func (a *app) setSidebarWidth(w int) {
	w = min(max(w, minSidebarWidth), maxSidebarWidth)
	if int(a.sidebarEffectiveWidth()) == w && a.sidebarWidth != 0 {
		return
	}
	a.sidebarWidth = w
	a.saveAppearance(ClientPrefs{SidebarWidth: w})
	a.bump()
}

func (a *app) showSidebarRecent() bool { return !a.sidebarHideRecent }

func (a *app) setSidebarRecent(show bool) {
	if a.showSidebarRecent() == show {
		return
	}
	a.sidebarHideRecent = !show
	v := show
	a.saveAppearance(ClientPrefs{SidebarRecent: &v})
	a.bump()
}

func (a *app) toggleSidebar() {
	if !a.isSidebar() {
		a.setNavMode("sidebar")
		return
	}
	a.sidebarCollapsed = !a.sidebarCollapsed
	a.bump()
}

// sbItem is a row of the sidebar: a conversation as the view lists it (stored or running), a file
// or terminal open here, or the time label over a group of them. Comparable, so a row is rebuilt
// only when what it shows changed.
type sbItem struct {
	key, tab, title        string
	machine, where, folder string
	state                  string // asking · working · failed · done · idle
	detail                 string // the question, the step, the error or the last result
	hue                    int
	modified, since        int64
	client                 string // "file" or "term" for a client tab
	group                  string // set on a date label alone: Today, Yesterday, Last 7 days, ...
	folderHead             string // set on a sidebar folder header row alone
	folderCount            int
	folderClosed           bool
	inFolder               string // set on rows grouped under a sidebar folder
	first                  bool   // the label heading the list
	unread                 int
	trace                  *Trace
	entry                  Entry
	older                  int // set on the list's last line alone: how many conversations Home holds back
}

// onSide is the fill a control takes on the sidebar: recessed on dark, sunk on aluminium, where
// recessed would vanish into the side.
func (pl *palette) onSide() s.Color {
	if pl == &dark {
		return pl.recessed
	}
	return pl.sunk
}

// itemState is a row's state: the view's, else what the tab says, else at rest.
func itemState(e Entry, t *Tab) string {
	switch {
	case t != nil && t.Ask != nil:
		return "asking"
	case e.State != "":
		return e.State
	case e.Asks:
		return "asking"
	case e.Live:
		return "working"
	}
	return "idle"
}

// sbItems is the sidebar's one flat list, ordered by latest activity as the view sends it, the
// device named in each row and never grouped by it, under sentence-case date labels. While the
// pointer is over the sidebar, the order holds.
func (a *app) sbItems() []sbItem {
	out := a.sbList(!a.showSidebarRecent())
	out = slices.DeleteFunc(out, func(it sbItem) bool { return a.sidebarPeer != "" && it.machine != a.sidebarPeer })
	if a.sbHolding() && len(a.sbHeld) > 0 {
		rank := map[string]int{}
		for i, k := range a.sbHeld {
			rank[k] = i + 1
		}
		slices.SortStableFunc(out, func(x, y sbItem) int { return cmp.Compare(rank[x.key], rank[y.key]) })
	} else {
		a.sbHeld = a.sbHeld[:0]
		for _, it := range out {
			a.sbHeld = append(a.sbHeld, it.key)
		}
	}
	out = a.withFolders(out, time.Now())
	if n := a.o.home.Older; n > 0 {
		out = append(out, sbItem{key: "older", older: n})
	}
	return out
}

// sbList is every row the sidebar can list, in the view's order: conversations not listed yet
// lead, then the view's entries (stored idle ones left out when hideIdle), and files and terminals
// open here fall in by when they opened.
func (a *app) sbList(hideIdle bool) []sbItem {
	o := a.o
	listed := map[string]bool{}
	var out []sbItem
	// Once Home leaves a row out it says it all: one brought back later, from search or another
	// device, shows.
	maps.DeleteFunc(a.tidied, func(key string, _ bool) bool {
		return !slices.ContainsFunc(o.home.Entries, func(e Entry) bool { return e.Key == key })
	})
	for _, e := range o.home.Entries {
		if a.hiddenPeers[e.Machine] || a.tidied[e.Key] {
			continue
		}
		if e.Tab != "" {
			listed[e.Tab] = true
		}
		it := a.entryItem(e)
		if hideIdle && it.tab == "" && it.state == "idle" {
			continue
		}
		out = append(out, it)
	}
	out = a.withRestored(out)
	var lead []sbItem
	for _, t := range o.state.Tabs {
		if listed[t.ID] || t.Archived {
			continue
		}
		it := sbItem{
			key: "tab:" + t.ID, tab: t.ID, title: cmp.Or(t.Title, "new session"), machine: cmp.Or(t.Peer, o.state.Self),
			folder: folderOf(t.CWD), hue: o.hue(t.Peer), since: t.Since, trace: t.Trace, unread: t.Unread,
			state: itemState(Entry{Live: t.Busy}, &t),
		}
		if t.Ask != nil {
			it.detail = askLine(*t.Ask)
		}
		it.where = a.deviceName(it.machine)
		if t.Remote && t.Where != "" {
			it.where = t.Where
		}
		lead = append(lead, it)
	}
	out = append(lead, out...)
	if a.clientSince == nil {
		a.clientSince = map[string]int64{}
	}
	for _, ws := range a.workspaces {
		if ws == nil || ws.root == nil {
			continue
		}
		for _, pane := range ws.root.tiles(nil) {
			id := pane.tab
			if !isClientTab(id) || slices.ContainsFunc(out, func(x sbItem) bool { return x.key == id }) {
				continue
			}
			since, ok := a.clientSince[id]
			if !ok {
				since = time.Now().UnixMilli()
				a.clientSince[id] = since
			}
			title, _, h, _ := a.clientTabMeta(id)
			it := sbItem{key: id, tab: id, title: title, hue: max(h, 0), modified: since, state: "idle", client: "term"}
			if machine, p, ok := parseFileTab(id); ok {
				it.client, it.machine, it.folder = "file", machine, folderOf(path.Dir(p))
			} else if st := a.terms[id]; st != nil {
				it.machine, it.folder = st.peer, folderOf(st.cwd)
			}
			it.machine = cmp.Or(it.machine, o.state.Self)
			it.where = a.deviceName(it.machine)
			at := slices.IndexFunc(out, func(x sbItem) bool { return x.modified > 0 && x.modified < since })
			if at < 0 {
				at = len(out)
			}
			out = slices.Insert(out, at, it)
		}
	}
	return out
}

// entryItem is a conversation the view lists, as a row says it.
func (a *app) entryItem(e Entry) sbItem {
	t := a.o.tab(e.Tab)
	it := sbItem{
		key: e.Key, tab: e.Tab, title: cmp.Or(e.Title, "new session"), machine: e.Machine,
		where: cmp.Or(e.Where, a.deviceName(e.Machine)), folder: cmp.Or(e.Folder, folderOf(e.CWD)),
		hue: e.Hue, modified: e.Modified, since: e.Since, detail: e.Detail, unread: e.Unread, entry: e,
	}
	if t == nil {
		it.tab = ""
	} else {
		it.trace, it.unread = t.Trace, t.Unread
		if it.since == 0 {
			it.since = t.Since
		}
	}
	it.state = itemState(e, t)
	if it.state == "asking" && t != nil && t.Ask != nil && it.detail == "" {
		it.detail = askLine(*t.Ask)
	}
	return it
}

// dateLabel names when a row was last active, as the date labels split the list: Today, Yesterday,
// Last 7 days, Last 30 days, then the month, with its year when it is not now's; "" when unknown.
// Days are calendar days in now's location, so a label turns at local midnight.
func dateLabel(ms int64, now time.Time) string {
	if ms <= 0 {
		return ""
	}
	loc := now.Location()
	at := time.UnixMilli(ms).In(loc)
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, loc)
	switch {
	case !at.Before(today):
		return "Today"
	case !at.Before(today.AddDate(0, 0, -1)):
		return "Yesterday"
	case !at.Before(today.AddDate(0, 0, -7)):
		return "Last 7 days"
	case !at.Before(today.AddDate(0, 0, -30)):
		return "Last 30 days"
	case at.Year() == y:
		return at.Month().String()
	}
	return fmt.Sprintf("%s %d", at.Month(), at.Year())
}

// rowLabel is the date label a row falls under: a working one always Today, one whose activity is
// unknown under the label above it (cur), else by its latest activity.
func rowLabel(it sbItem, cur string, now time.Time) string {
	if it.state == "working" {
		return "Today"
	}
	return cmp.Or(dateLabel(it.modified, now), cur, "Today")
}

// withGroups puts a date label over each run of rows under one label. A label that comes again
// (the order holding under the pointer) keeps a key of its own.
func withGroups(rows []sbItem, now time.Time) []sbItem {
	out := make([]sbItem, 0, len(rows)+3)
	cur := ""
	seen := map[string]int{}
	for _, it := range rows {
		if g := rowLabel(it, cur, now); g != cur {
			key := "group:" + g
			if n := seen[g]; n > 0 {
				key = fmt.Sprintf("%s#%d", key, n)
			}
			seen[g]++
			out = append(out, sbItem{key: key, group: g, first: len(out) == 0})
			cur = g
		}
		out = append(out, it)
	}
	return out
}

// sbHolding says the sidebar's order holds: the pointer is over it.
func (a *app) sbHolding() bool { return a.sbHover }

// deviceName is a device as rows name it: this computer for this one, else its name.
func (a *app) deviceName(peer string) string {
	if peer == "" || peer == a.o.state.Self {
		return device
	}
	if m := a.o.machine(peer); m != nil {
		return m.Name
	}
	return ""
}

// folderOf is the last element of a folder, Windows paths included.
func folderOf(cwd string) string {
	cwd = strings.TrimRight(strings.ReplaceAll(cwd, `\`, "/"), "/")
	if cwd == "" {
		return ""
	}
	return path.Base(cwd)
}

// askLine is a question in one line, as previews quote it.
func askLine(q Ask) string {
	first, _, _ := strings.Cut(strings.TrimSpace(cmp.Or(q.Title, q.Message)), "\n")
	return first
}

// sbActive says whether a row is the conversation the main pane shows.
func (a *app) sbActive(it sbItem) bool {
	return it.tab != "" && !a.home && !a.overview && !a.usageOpen && a.tab == it.tab
}

// liveClock is a running time since a moment in Light numerals, painted so it ticks each second
// without a rebuild.
func liveClock(since int64, size float32, ink s.Color) ui.Element {
	text := clock(time.Since(time.UnixMilli(since)))
	w := float32(len(text)+1) * size / 2
	return ui.Box().Style(s.Width(w), s.Height(size*1.3), s.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
		now := pt.Now()
		l := pt.ShapeText(clock(now.Sub(time.UnixMilli(since))), s.Of(s.FontSize(size), s.FontWeight(s.Light), s.Font(machine)), 0)
		pt.Text(l, r.X+r.W-l.Width, r.Y+(r.H-l.Height)/2, ink)
		elapsed := now.Sub(time.UnixMilli(since))
		pt.RepaintAfter(time.Second - elapsed%time.Second)
	})
}

// sbRowView draws one row, 2 below it: a line with nothing in front (sbLine). The row shown and
// the hovered one take a fill; the shown one's title is semibold. A row new to the list fades in
// over 150 ms; one coming back into view as the list scrolls shows at once.
func (a *app) sbRowView(it sbItem) {
	if it.older > 0 {
		a.olderLine(it.older)
		return
	}
	pal := p()
	slot := ui.Column().Key("sb:"+it.key).Style(s.Width(s.Fill), s.Padding(0, 0, 2, 0))
	if it.folderHead != "" {
		slot.Children(func() { a.folderHeadRow(it) })
		return
	}
	if it.group != "" {
		slot.Children(func() { dateHead(it.group, it.first) })
		return
	}
	known := a.sbKnown[it.key]
	a.sbKnown[it.key] = true
	if it.inFolder != "" {
		a.attachRowDrop(slot, it)
	}
	item := ui.NewStore(it)
	slot.Children(func() {
		fade := ui.Column().Style(s.Width(s.Fill))
		if !known {
			fade.Style(s.Enter(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: fadeQuick, Opacity: true}))
		}
		fade.Children(func() { a.sbRow(item, pal.sunk) })
	})
}

// dateHead is a date label over a run of rows, as the sidebar and the search panel set it: caption
// size, faint, no line or fill, 14 above each but the first.
func dateHead[V ui.StringValue](text V, first bool) ui.Element {
	top := float32(14)
	if first {
		top = 6
	}
	return ui.Text(text).Style(s.Padding(top, 8, 4, 8), s.FontSize(labelSize), s.TextColor(p().faint), s.SingleLine(true))
}

// sbRow is a row's pressable body, with its menu and its drag.
func (a *app) sbRow(item *ui.Store[sbItem], active s.Color) {
	pal := p()
	{
		row := ui.Row().Group().Style(
			s.Width(s.Fill), s.Padding(0, 10), s.Radius(rowR), s.Align(s.Start),
			s.Dynamic(func() s.Attr {
				_ = a.rev.Get()
				it := item.Get()
				if a.folderDrop == "row:"+it.key {
					return s.Of(s.Background(pal.track))
				}
				if a.sbActive(it) {
					return s.Of(s.Background(active), s.Hover(s.Background(active)))
				}
				return s.Of(s.Background(s.Transparent), s.Hover(s.Background(pal.sunk)))
			}),
			s.Cursor(s.CursorPointer), s.Pressed(s.Scale(0.97)),
			ui.Animate(&ui.Transition{Animation: hovering, Colors: true, Pose: true}),
		)
		type look struct {
			it               sbItem
			active, deleting bool
		}
		keyed := item.Peek().entry.Key != "" && item.Peek().client == ""
		row.Children(func() {
			ui.DynamicOn(func() look {
				_ = a.rev.Get()
				it := item.Get()
				return look{it, a.sbActive(it), a.deleting == it.key}
			}, func(l look) { a.sbLine(l.it, l.active, l.deleting, keyed) })
			if keyed {
				a.rowKeys(item.Peek())
			}
		})
		row.Tooltip(func() string {
			it := item.Get()
			return strings.Join(nonEmpty(it.where, tidy(cmp.Or(it.entry.CWD, it.folder))), " · ")
		})
		onPress(row, func() {
			it := item.Peek()
			sp := clickSplit(row)
			a.usageOpen, a.overview = false, false
			switch {
			case it.tab != "" && sp != "":
				a.place(a.active, sp, it.tab, false)
			case it.tab != "":
				a.show(it.tab)
			case sp != "":
				a.dropped(a.active, sp, carried{key: it.key})
			default:
				a.open(it.key)
			}
			a.instant = true // switching conversations is instant
			a.bump()
		})
		row.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks >= 2 {
				it := item.Peek()
				if t := a.o.tab(it.tab); t != nil {
					a.renameTab(*t)
					a.bump()
				} else if it.client == "" && it.entry.Key != "" {
					a.renameThread(it.entry)
					a.bump()
				}
			}
		})
		it := item.Peek()
		a.carry(row, carried{tab: it.tab, key: it.key})
		row.ContextMenu(panelMenu(func(m *ui.Menu) {
			it := item.Peek()
			t := a.o.tab(it.tab)
			switch {
			case t != nil:
				a.refreshItem(m, t.ID)
				m.Item("Rename…").OnClick(func() { a.renameTab(*t); a.bump() })
				a.folderMenu(m, folderKey(it))
				m.Item("Terminal").Shortcut(cmd, ui.KeyJ).OnClick(func() { a.terminalOf(t.ID); a.bump() })
				if e := it.entry; e.Key != "" {
					m.Separator()
					a.tidyItems(m, e)
				}
			case it.client != "":
				m.Item("Close").Shortcut(cmd, ui.KeyW).OnClick(func() { a.close(it.tab); a.bump() })
			default:
				a.folderMenu(m, folderKey(it))
				a.threadMenu(m, it.entry)
			}
		}))
	}
}

// sbLine is a sidebar row (DESIGN.md, Sidebar): one line, 34 tall, with nothing in front: the
// title, cut at a word with an ellipsis, and at its right another device's name in faint caption
// (cut past a fixed 84, which holds `MacBook Pro`, so a wider sidebar gives its room to titles;
// this device's is never said, nor the folder), the age, the amber running time or the red now,
// then the unread dot. A second caption line opens, the row 52 tall,
// only while there is something to say: the step while it works (muted), the question while it
// asks (red), the failure (crimson), or `Delete forever?`.
//
// With keyed (a conversation's row), the device and the age give way to the archive and delete
// keys under the pointer.
func (a *app) sbLine(it sbItem, active, deleting, keyed bool) {
	pal := p()
	underKeys := s.Of()
	if keyed {
		underKeys = s.Of(s.GroupHover(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: hovering, Opacity: true}))
	}
	second, ink := "", pal.mute
	switch {
	case deleting || it.client != "":
	case it.state == "asking":
		second, ink = it.detail, pal.ruptureInk
	case it.state == "working":
		second = it.detail
	case it.state == "failed":
		second, ink = "Failed", pal.failInk()
		if it.detail != "" {
			second = "Failed: " + it.detail
		}
	}
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(8, 0), s.Gap(2)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(18), s.Gap(6), s.Align(s.Center)).Children(func() {
			// Answers that finished out of sight (the view's count, loaded or not) set the title in
			// semibold and the age in fg, as a question does.
			weight := s.Weight(400)
			if active || it.state == "asking" || it.unread > 0 {
				weight = s.Weight(strong)
			}
			wordTitle(it.title, s.Of(s.Font(human), s.FontSize(navSize), s.FontWeight(weight)), pal.fg).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			if it.client == "" && it.machine != "" && it.machine != a.o.state.Self && it.where != "" {
				ui.Text(it.where).Style(s.MaxWidth(84), s.Shrink(1), s.MinWidth(0), s.FontSize(labelSize), s.TextColor(pal.faint), s.SingleLine(true), s.Ellipsis("…"), underKeys)
			}
			switch {
			case it.state == "asking":
				// A question keeps its red now, and no dot.
				ui.Text("now").Style(s.FontSize(labelSize), s.TextColor(pal.ruptureInk), s.SingleLine(true), s.NoShrink(true), underKeys)
			case it.state == "working" && it.since > 0:
				liveClock(it.since, labelSize, pal.amber).Style(underKeys)
			default:
				if ago := age(it.modified, time.Now()); ago != "" {
					ageInk := pal.faint
					if it.unread > 0 && !active {
						ageInk = pal.fg
					}
					ui.Text(ago).Style(s.FontSize(labelSize), s.TextColor(ageInk), s.SingleLine(true), s.NoShrink(true), underKeys)
				}
			}
			// An answer it gave out of sight: a dot after the age, until the conversation shows.
			if it.unread > 0 && !active && it.state != "asking" {
				unreadDot(underKeys)
			}
		})
		switch {
		case deleting:
			ui.Row().Style(s.Width(s.Fill), s.Height(16), s.Align(s.Center)).Children(func() { a.deleteAsk(it) })
		case second != "":
			ui.Text(second).Key(it.state+"\x00"+second).Style(s.Width(s.Fill), s.Height(16), s.FontSize(labelSize), s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…"), crossFade())
		}
	})
}

// wordTitle is a title on one line, cut at a word with an ellipsis where it does not fit: laid out
// as a text, to be read and found, and painted cut (a text element cuts within a word).
func wordTitle(text string, look s.Attr, ink s.Color) ui.Element {
	return ui.Text(text).Style(look, s.SingleLine(true), s.Ellipsis("…"), s.TextColor(ink.Alpha(0))).DrawOver(func(pt *ui.Painter, r ui.Rect) {
		l := pt.ShapeText(text, look, 0)
		if l.Width > r.W+0.5 {
			l = pt.ShapeText(cutAtWord(text, r.W, func(s string) float32 { return pt.ShapeText(s, look, 0).Width }), look, 0)
		}
		pt.Text(l, r.X, r.Y+(r.H-l.Height)/2, ink)
	})
}

// cutAtWord is text cut to fit w where width measures it: the most whole words with an ellipsis
// after them, or, when not even the first word fits, as many letters of it.
func cutAtWord(text string, w float32, width func(string) float32) string {
	if width(text) <= w {
		return text
	}
	words := strings.Fields(text)
	for n := len(words) - 1; n > 0; n-- {
		if cut := strings.TrimRight(strings.Join(words[:n], " "), ",;:.-") + "…"; width(cut) <= w {
			return cut
		}
	}
	rs := []rune(text)
	for n := len(rs) - 1; n > 0; n-- {
		if cut := string(rs[:n]) + "…"; width(cut) <= w {
			return cut
		}
	}
	return "…"
}

// sbRowBody is a conversation as the search panel lists it, on two lines, with no prefix of any
// kind: the title and, at right, the age, the running time in amber Light numerals while it works,
// or now in red ink when it needs you, then the unread dot; then a plain subtitle: the device
// (and folder when nothing else is said), then the question in red ink, the current step, or the
// failure in crimson.
func (a *app) sbRowBody(it sbItem, active bool) {
	pal := p()
	now := time.Now()
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(3)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			weight := s.Weight(400)
			if active || it.state == "asking" || it.unread > 0 {
				weight = s.Weight(strong)
			}
			ui.Text(it.title).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(navSize), s.FontWeight(weight), s.TextColor(pal.fg), s.SingleLine(true), s.Ellipsis("…"))
			switch {
			case it.state == "asking":
				ui.Text("now").Style(s.FontSize(labelSize), s.TextColor(pal.ruptureInk), s.SingleLine(true), s.NoShrink(true))
			case it.state == "working" && it.since > 0:
				liveClock(it.since, labelSize, pal.amber)
			default:
				if ago := age(it.modified, now); ago != "" {
					ink := pal.faint
					if it.unread > 0 && !active {
						ink = pal.fg
					}
					ui.Text(ago).Style(s.FontSize(labelSize), s.TextColor(ink), s.SingleLine(true), s.NoShrink(true))
				}
			}
			if it.unread > 0 && !active && it.state != "asking" {
				unreadDot()
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(0), s.Align(s.Center)).Children(func() {
			lead := it.where
			switch it.client {
			case "file":
				lead = strings.Join(nonEmpty("file", it.where), " · ")
			case "term":
				lead = strings.Join(nonEmpty("terminal", it.where), " · ")
			}
			said, ink := "", pal.meta
			switch {
			case it.client != "":
			case it.state == "asking" && it.detail != "":
				said, ink = it.detail, pal.ruptureInk
			case it.state == "working" && it.detail != "":
				said = it.detail
			case it.state == "failed":
				said, ink = "Failed", pal.failInk()
				if it.detail != "" {
					said = "Failed: " + it.detail
				}
			}
			if said == "" {
				// Nothing else is said: the folder follows the device, or who started it in its
				// place, when another agent did.
				then := it.folder
				if then == it.title {
					then = "" // a conversation still titled by its folder does not say it twice
				}
				if f := it.entry.From; f != nil && f.Who != "" {
					then = "from " + f.Who
				}
				ui.Text(strings.Join(nonEmpty(lead, then), " · ")).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true), s.Ellipsis("…"))
				return
			}
			if lead != "" {
				ui.Text(lead).Style(s.Shrink(0), s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true), s.MaxWidth(130), s.Ellipsis("…"))
				ui.Text("·").Style(s.Shrink(0), s.Padding(0, 5), s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true))
			}
			ui.Text(said).Key(it.state+"\x00"+said).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(secondary), s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…"), crossFade())
		})
	})
}

// sidebar is the column of conversations: search and new conversation at the top, one
// flat list ordered by activity, and this computer at its foot beside the grid button (overview,
// usage, settings). Its width follows its edge, dragged; no line separates it from the pane, only
// its tone.
func (a *app) sidebar() {
	c := ui.Current()
	pal := p()
	tb := c.TitleBar().Get()
	rightEdge := a.sidebarSide == "right"

	if a.sidebarCollapsed {
		topPad := float32(10)
		if tb.Height > 0 && !rightEdge && tb.Left > 0 {
			topPad = max(tb.Height, 36)
		}
		a.sidebarRail(topPad, rightEdge)
		return
	}

	// The width is bound, not built in: a rebuild mid-drag would drop the edge and its pointer.
	col := ui.Column().Key("nav-sidebar").Style(
		s.Width(func() s.Length { _ = a.rev.Get(); return s.Px(a.sidebarEffectiveWidth()) }), s.Height(s.Fill), s.NoShrink(true), s.Background(pal.side), s.Position(s.Relative),
		s.Padding(0, 10),
	).OnHover(func(in bool) {
		if a.sbHover != in {
			a.sbHover = in
			if !in {
				a.bump() // what changed while it held shows in its place now
			}
		}
	})

	col.Children(func() {
		headH, padL := float32(60), float32(8)
		if !rightEdge && tb.Left > 0 {
			headH, padL = max(tb.Height, 60), tb.Left+6
		}
		ui.Row().Key("sb-head").Style(
			s.Width(s.Fill), s.Height(headH), s.Padding(0, 2, 0, padL), s.Gap(6), s.Align(s.Center), s.NoShrink(true),
		).DragWindow().Children(func() {
			// No wordmark: beside macOS's window buttons it only crowded them (owner, 2026-12-21).
			// The empty head still drags the window.
			ui.Box().Style(s.Grow(1), s.Basis(0))
			sqButton("sb-search", "search", "Search  "+keys("K")).OnClick(func() { a.openPalette(); a.bump() })
			sqButton("sb-new", "plus", "New conversation  "+keys("N")).OnClick(func() { a.newConversation(); a.bump() })
		})

		ui.Show(func() bool { _ = a.rev.Get(); return a.sidebarPeer != "" }, func() {
			ui.Row().Key("sb-peer").Style(s.Width(s.Fill), s.Padding(0, 8, 6, 8), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				diamond(hue(a.o.hue(a.sidebarPeer), pal.fg), 8)
				ui.Text(func() string { _ = a.rev.Get(); return "only " + a.deviceName(a.sidebarPeer) }).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true))
				all := ui.Text("show all").Style(s.FontSize(secondary), s.TextColor(pal.mute), s.SingleLine(true))
				onPress(all, func() { a.sidebarPeer = ""; a.bump() })
			})
		})

		// The list fades into the top bar over its first 32 and into the footer over its last 32,
		// each as more of it lies that way, reaching full strength 32 in.
		at := a.scrollFor("nav-sidebar")
		// Rows are made lazily, those in view and about a screen around (16 rows each way), so a long
		// history costs what a short one does; they glide to new places in 180 ms.
		list := ui.List(func() []sbItem { _ = a.bothRev(); return a.sbItems() }, func(it sbItem) string { return it.key },
			func(it sbItem, _ ui.ListRow) { a.sbRowView(it) }).
			Overscan(16).EstimatedRowHeight(36).MoveAnimation(rowSlide).RowStyle(s.Radius(0))
		list.Key("sb-scroll").Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.Padding(0, 0, 12, 0))
		list.ContextMenu(panelMenu(func(m *ui.Menu) {
			m.Item("New folder…").OnClick(func() { a.promptNewFolder(""); a.bump() })
		}))
		onDrop(a, list.Element, "list", func() s.Color { return p().onSide() },
			func(v carried) bool { k := a.carriedKey(v); return k != "" && a.folderOfKey(k) != "" },
			func(v carried) { a.moveItemToFolder(a.carriedKey(v), "", "") })
		list.TrackScroll(at).DrawOver(func(pt *ui.Painter, r ui.Rect) {
			if k := min(at.Y(), 32) / 32; k > 0 {
				pt.FillGradient(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 32}, ui.LinearGradient{From: pal.side.Alpha(k), To: pal.side.Alpha(0), Angle: 180}, 0)
			}
			if k := min(at.MaxY()-at.Y(), 32) / 32; k > 0 {
				pt.FillGradient(ui.Rect{X: r.X, Y: r.Y + r.H - 32, W: r.W, H: 32}, ui.LinearGradient{From: pal.side.Alpha(0), To: pal.side.Alpha(k), Angle: 180}, 0)
			}
		})

		ui.Show(func() bool { _ = a.bothRev(); return a.shouldRemindUpdate() || a.upd.updating || a.upd.needsDownload }, func() {
			ui.Row().Key("sb-update").Style(s.Width(s.Fill), s.Padding(4, 0, 2, 6)).Children(func() {
				ui.DynamicOn(a.bothRev, func(int) {
					defer beginClickScope(c, "sb-update")()
					a.topBarUpdatePill()
				})
			})
		})

		// The foot: this computer and the device count, opening devices, pairing and settings.
		ui.DynamicOn(func() [2]int { return [2]int{a.bothRev(), int(a.sidebarEffectiveWidth())} }, func([2]int) {
			defer beginClickScope(c, "sb-foot")()
			a.undoLine()
			a.sidebarFoot()
		})

		// The edge drags the sidebar's width.
		edge := ui.Box().Key("sb-edge").Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Width(6), s.Cursor(s.CursorResizeEW)).Label("Resize the sidebar")
		if rightEdge {
			edge.Style(s.Left(-3))
		} else {
			edge.Style(s.Right(-3))
		}
		var fromX, fromW float32
		edge.OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				fromX, fromW = ev.Window.X, a.sidebarEffectiveWidth()
			case ui.PointerMove:
				if fromW == 0 {
					return
				}
				dx := ev.Window.X - fromX
				if rightEdge {
					dx = -dx
				}
				if w := int(min(max(fromW+dx, minSidebarWidth), maxSidebarWidth)); w != a.sidebarWidth {
					a.sidebarWidth = w
					a.bump()
				}
			case ui.PointerRelease, ui.PointerCancel:
				if fromW != 0 {
					fromW = 0
					w := a.sidebarWidth
					a.sidebarWidth = 0
					a.setSidebarWidth(w)
				}
			}
		})
	})
}

// sidebarFoot is this computer and how many devices it reaches, opening devices and pairing,
// and the square grid button opening Overview, Usage and Settings.
func (a *app) sidebarFoot() {
	o, pal := a.o, p()
	n := 0
	for _, m := range o.home.Machines {
		if !m.Self && !a.hiddenPeers[m.ID] {
			n++
		}
	}
	ui.Row().Key("sb-foot").Style(
		s.Width(s.Fill), s.Height(56), s.Padding(0, 8, 0, 0), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
	).Children(func() {
		devices := ui.Row().Key("sb-devices").Label("Devices").Style(
			s.Height(32), s.Padding(0, 8), s.Gap(8), s.Radius(rowR), s.Align(s.Center), s.Shrink(1), s.MinWidth(0),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(pal.sunk)), ui.Animate(&ui.Transition{Animation: hovering, Colors: true}),
		).Children(func() {
			ui.Text(device).Style(s.NoShrink(true), s.FontSize(small), s.TextColor(pal.mute), s.SingleLine(true), s.Ellipsis("…"))
			count := "pair a device"
			switch n {
			case 0:
			case 1:
				count = "1 device"
			default:
				count = fmt.Sprintf("%d devices", n)
			}
			// A narrow sidebar keeps "this computer" whole and leaves the count to the tooltip.
			if a.sidebarEffectiveWidth() >= 240 {
				ui.Text(count).Style(s.Font(machine), s.FontSize(labelSize), s.TextColor(pal.faint), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…")) // this computer stays whole
			}
		}).Tooltip(cmp.Or(o.state.Summary, fmt.Sprintf("Devices · %d", n)))
		devices.Menu(panelMenu(func(m *ui.Menu) { a.deviceMenu(m) }))
		ui.Spacer()
		sqButton("sb-grid", "grid", "Overview, usage and settings").Menu(panelMenu(func(m *ui.Menu) { a.gridMenu(m) }))
	})
}

// gridMenu is what the sidebar's grid button opens: Overview, Usage and Settings.
func (a *app) gridMenu(m *ui.Menu) {
	ov := m.Item("Overview").OnClick(func() {
		if !a.overview {
			a.toggleOverview()
		}
		a.bump()
	})
	if macKeys {
		ov.Shortcut(cmd, ui.KeyO)
	} else {
		ov.Shortcut(cmd, ui.KeyG)
	}
	m.Item("Usage").OnClick(func() { a.openUsage(); a.bump() })
	m.Separator()
	m.Item("Settings").Shortcut(cmd, ui.KeyComma).OnClick(func() {
		a.settings()
		a.bump()
	})
}

// deviceMenu is what this computer at the sidebar's foot opens: devices and pairing, then this
// computer's providers, plugins and MCP.
func (a *app) deviceMenu(m *ui.Menu) {
	o := a.o
	peer := o.state.Self
	if t := o.tab(a.tab); t != nil && !a.home {
		peer = t.Peer
	}
	m.Item("Devices").OnClick(func() {
		reread()
		a.stack = []screen{{kind: "mitosis", peer: o.state.Self}}
		a.bump()
	})
	m.Item("Pair a device…").OnClick(a.pairDevice)
	if len(o.home.Machines) > 0 {
		m.Separator()
		for _, d := range o.home.Machines {
			name := cmp.Or(d.Name, fingerprint(d.ID, 6))
			if d.Self {
				name = device
			}
			if a.hiddenPeers[d.ID] {
				name += " · hidden"
			}
			m.Submenu(name, func(sub *ui.Menu) {
				sub.Item("Only its conversations").Checked(a.sidebarPeer == d.ID).OnClick(func() {
					if a.sidebarPeer == d.ID {
						a.sidebarPeer = ""
					} else {
						a.sidebarPeer = d.ID
					}
					a.bump()
				})
				sub.Separator()
				a.peerMenu(sub, d)
			})
		}
	}
	m.Separator()
	m.Item("Providers · " + a.machineName(peer)).OnClick(func() {
		reread()
		a.stack = []screen{{kind: "providers", peer: peer}}
		a.bump()
	})
	m.Item("Plugins · " + a.machineName(peer)).OnClick(func() {
		reread()
		a.stack = []screen{{kind: "plugins", peer: peer}}
		a.bump()
	})
	m.Item("MCP · " + a.machineName(peer)).OnClick(func() {
		reread()
		a.stack = []screen{{kind: "mcp", peer: peer}}
		a.bump()
	})
	m.Item("A folder on " + a.machineName(peer) + "…").OnClick(func() {
		a.explore(peer)
		a.bump()
	})
}

// newConversation shows the start of a new conversation (新規) in the main pane.
func (a *app) newConversation() {
	a.overview, a.usageOpen = false, false
	a.show("")
}

// overviewKey is the overview's shortcut as menus and hints show it: ⌘O on macOS; elsewhere Ctrl+O
// expands tool outputs, as in the TUI, so it keeps Ctrl+G.
func overviewKey() string {
	if macKeys {
		return keys("O")
	}
	return keys("G")
}

// toggleOverview opens the roster, or leaves it for what showed before.
func (a *app) toggleOverview() {
	a.overview = !a.overview
	a.usageOpen = false
	a.pinchScale = 1
}

// sidebarRail is the collapsed sidebar: new and expand, then each conversation open
// as the first letter of its title in its state's ink, with the grid menu and the devices menu at
// its foot.
func (a *app) sidebarRail(topPad float32, rightEdge bool) {
	o, pal := a.o, p()
	rail := ui.Column().Key("nav-sidebar-rail").Style(
		s.Width(collapsedSidebarWidth), s.Height(s.Fill), s.NoShrink(true),
		s.Background(pal.side), s.Align(s.Center), s.Padding(topPad, 0, 10, 0), s.Gap(2),
	)
	rail.Children(func() {
		if sbIcon("rail-new", icPlus, 14, "New conversation  "+keys("N")) {
			a.newConversation()
		}
		if sbIcon("rail-expand", icSidebar, 15, "Expand  "+keys("B")) {
			a.sidebarCollapsed = false
		}
		// Collapsed, the rail keeps only controls: a conversation is never drawn as a mark.
		ui.Column().Style(s.Grow(1), s.Basis(0))
		ui.Row().Style(s.Width(28), s.Height(28), s.Radius(rowR), s.Justify(s.Center), s.Align(s.Center), s.Cursor(s.CursorPointer)).Children(func() {
			icon("grid", 14, pal.meta)
		}).Tooltip("Overview, usage and settings").Menu(panelMenu(func(m *ui.Menu) { a.gridMenu(m) }))
		foot := ui.Row().Style(s.Width(28), s.Height(28), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
			diamond(hue(o.hue(o.state.Self), pal.fg), 9)
		}).Tooltip(device)
		foot.Menu(panelMenu(func(m *ui.Menu) { a.deviceMenu(m) }))
	})
}

// sbIcon is a quiet 28px control holding one glyph.
func sbIcon(key string, icon *ui.SVG, size float32, tip string) bool {
	pal := p()
	b := hover(ui.Row().Key(key).Style(s.Width(28), s.Height(28), s.Radius(rowR), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)), pal.onSide()).Children(func() {
		feather(icon, size, pal.mute)
	}).Tooltip(tip)
	return press(b)
}

// iconButton is a quiet 30px square holding a drawn glyph, with a fill under the pointer.
func iconButton(key, kind, tip string) ui.Element {
	pal := p()
	e := ui.Row().Key(key).Style(
		s.Width(30), s.Height(30), s.Radius(rowR), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true),
		s.Hover(s.Background(pal.onFloat())), ui.Animate(&ui.Transition{Animation: hovering, Colors: true, Pose: true}),
	).Children(func() { icon(kind, 15, pal.meta) })
	if tip != "" {
		e.Tooltip(tip)
	}
	return e
}
