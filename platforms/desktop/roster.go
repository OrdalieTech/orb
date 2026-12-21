package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// rosterRow is a conversation of the overview's roster, as it draws it. Comparable, so a row is
// rebuilt only when what it shows changed.
type rosterRow struct {
	tab, title, state, detail string
	where                     string
	hue                       int
	since                     int64
	cost, context             float64
	trace                     *Trace
	mono                      bool // the detail is a step, set in Term Curly
	unread                    int  // answers given while it was not on screen
}

// stateRank orders the roster: what needs you, then what works, what failed, what is done.
var stateRank = map[string]int{"asking": 0, "working": 1, "failed": 2, "done": 3, "idle": 4}

// rosterRows lists the open conversations as the roster shows them, by state then by latest
// activity, filtered by the state counted in the header and by what / typed.
func (a *app) rosterRows() []rosterRow {
	o := a.o
	byTab := map[string]Entry{}
	rank := map[string]int{}
	for i, e := range o.home.Entries {
		if e.Tab != "" {
			byTab[e.Tab] = e
			rank[e.Tab] = i + 1
		}
	}
	q := strings.ToLower(strings.TrimSpace(a.overviewQuery))
	if a.overviewFilter != "" && overviewCountsWithRows(a.orderedTabs(), o.rows)[a.overviewFilter] == 0 {
		a.overviewFilter = "" // what it counted is gone: show them all again
	}
	var out []rosterRow
	for _, t := range a.orderedTabs() {
		if a.overviewFilter != "" && overviewStateWithRows(t, o.rows[t.ID]) != a.overviewFilter {
			continue
		}
		e, listed := byTab[t.ID]
		if !listed {
			e = Entry{Live: t.Busy || t.Streaming}
		}
		r := rosterRow{tab: t.ID, title: cmp.Or(t.Title, e.Title, "new session"), state: itemState(e, &t), detail: e.Detail,
			hue: o.hue(t.Peer), since: cmp.Or(e.Since, t.Since), cost: t.Cost, context: t.Context, trace: t.Trace, unread: t.Unread}
		r.where, _ = a.convWhere(&t)
		if e.Where != "" && t.Remote {
			r.where = e.Where
		}
		if r.state == "asking" && t.Ask != nil {
			r.detail = askLine(*t.Ask)
		}
		if r.detail == "" {
			info := overviewTurn(t, o.rows[t.ID])
			switch {
			case r.state == "working":
				r.detail = info.liveStep
			case info.answer != "":
				r.detail, _, _ = strings.Cut(info.answer, "\n")
			}
		}
		r.mono = r.state == "working" && r.detail != "" && !strings.Contains(r.detail, " files") && strings.ContainsAny(r.detail, "/.-_")
		if q != "" && !strings.Contains(strings.ToLower(r.title+" "+r.where+" "+r.detail), q) {
			continue
		}
		out = append(out, r)
	}
	slices.SortStableFunc(out, func(x, y rosterRow) int {
		if d := stateRank[x.state] - stateRank[y.state]; d != 0 {
			return d
		}
		rx, ry := rank[x.tab], rank[y.tab]
		if rx == 0 {
			rx = 1 << 30
		}
		if ry == 0 {
			ry = 1 << 30
		}
		return rx - ry
	})
	return out
}

// fieldTraces are the listed rows' traces that have samples, as the activity field draws them:
// rest first, then asking, then working, so the live ones sit on top. None hides the field.
func fieldTraces(rows []rosterRow) []fieldTrace {
	var out []fieldTrace
	for _, r := range rows {
		if r.trace == nil || len(r.trace.CPS) == 0 {
			continue
		}
		tone := "rest"
		if r.state == "working" || r.state == "asking" {
			tone = r.state
		}
		out = append(out, fieldTrace{tr: r.trace, tone: tone})
	}
	rank := map[string]int{"rest": 0, "asking": 1, "working": 2}
	slices.SortStableFunc(out, func(x, y fieldTrace) int { return rank[x.tone] - rank[y.tone] })
	return out
}

// rosterFit is what the roster's row holds for the pane's width: the device column's width, and
// whether the trace, the cost and the context show. Under 720 it drops the cost, then the context,
// then the trace, so the title keeps its room.
type rosterFit struct {
	device               float32
	trace, cost, context bool
}

func (a *app) rosterFit() rosterFit {
	w := a.paneWidth()
	f := rosterFit{device: rosterColumns[0], trace: true, cost: true, context: true}
	if w > 0 && w < 720 {
		f.cost, f.device = false, 120
	}
	if w > 0 && w < 620 {
		f.context = false
	}
	if w > 0 && w < 520 {
		f.trace = false
	}
	return f
}

// rosterColumns are the widths of the roster's fixed columns after the title: device, output over
// the last ten minutes, elapsed, cost and context.
var rosterColumns = [...]float32{150, 136, 60, 56, 64}

// overviewScreen is the overview (一覧): a roster, one row per conversation, each starting with its
// title (never a stamp, icon or mark), rows transparent with a raised fill on hover and selection;
// the header counts what works in amber and what needs you in red ink; between the header and the
// roster the activity field, while a listed conversation has a trace; keyboard hints under the
// roster. On its first opening in a session the rows fade and rise 4px over 180 ms, 20 ms apart;
// later openings are instant.
func (a *app) overviewScreen() {
	c := ui.Current()
	pal := p()
	ui.Shortcut(0, ui.KeyEscape, func() {
		if a.overviewFiltering || a.overviewQuery != "" {
			a.overviewFiltering, a.overviewQuery = false, ""
		} else {
			a.overview = false
		}
		a.bump()
	})
	first := once("overview")
	reveal := ui.NewSignal(!first || c.Preferences().ReduceMotion)
	if !reveal.Peek() {
		c.After(16*time.Millisecond, func() { reveal.Set(true) })
	}
	rows := ui.NewMemoFunc(func() []rosterRow {
		_ = a.bothRev()
		if !reveal.Get() {
			return nil
		}
		// A row's result follows its transcript's patches, which bump no global revision.
		for _, t := range a.o.state.Tabs {
			_ = a.o.rowRevision(t.ID).Get()
		}
		return a.rosterRows()
	}, slices.Equal[[]rosterRow])
	move := func(by int) {
		n := len(rows.Peek())
		if n == 0 {
			return
		}
		a.overviewSel = min(max(a.overviewSel+by, 0), n-1)
		a.bump()
	}
	selected := func() *rosterRow {
		rs := rows.Peek()
		if a.overviewSel >= 0 && a.overviewSel < len(rs) {
			return &rs[a.overviewSel]
		}
		return nil
	}
	ui.DynamicOn(func() bool { _ = a.rev.Get(); return a.overviewFiltering }, func(filtering bool) {
		if filtering {
			return
		}
		ui.Shortcut(0, ui.KeyUp, func() { move(-1) })
		ui.Shortcut(0, ui.KeyDown, func() { move(1) })
		ui.Shortcut(0, ui.KeyEnter, func() {
			if r := selected(); r != nil {
				a.overview = false
				a.instant = true
				a.show(r.tab)
				a.bump()
			}
		})
		ui.Shortcut(0, ui.KeyA, func() {
			if r := selected(); r != nil && r.state == "asking" {
				a.overview = false
				a.answer(r.tab)
			} else {
				a.overview = false
				a.answerNext()
			}
			a.bump()
		})
		ui.Shortcut(0, ui.KeySlash, func() {
			a.overviewFiltering = true
			a.bump()
		})
	})

	// The roster keeps its reading width on a wide window, centred.
	ui.Column().Key("overview").Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(pal.panel), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(1280+2*28), s.Height(s.Fill), s.MinHeight(0), s.Padding(0, 28)).Children(func() {
			// The counts go to a second line rather than cut, in a narrow pane.
			ui.Row().Style(s.Width(s.Fill), s.Padding(26, 4, 18, 4), s.Gap(16), s.Wrap(true), s.Align(s.End), s.NoShrink(true)).DragWindow().Children(func() {
				kanji("一覧", 34, pal.fg)
				ui.Text("Overview").Style(s.FontSize(16), s.FontWeight(s.Weight(strong)), s.TextColor(pal.fg), s.SingleLine(true), s.Margin(0, 0, 1, 0))
				ui.DynamicOn(a.bothRev, func(int) {
					defer beginClickScope(c, "overview-counts")()
					a.rosterCounts()
				})
				ui.Spacer()
				ui.DynamicOn(func() bool { _ = a.rev.Get(); return a.overviewFiltering || a.overviewQuery != "" }, func(on bool) {
					if !on {
						return
					}
					ui.Row().Style(s.Width(240), s.Height(30), s.Padding(0, 10), s.Gap(8), s.Radius(rowR), s.Background(pal.recessed), s.Align(s.Center)).Children(func() {
						keyCap("/", pal.raised, pal.faint)
						q := a.strSig("overview-filter", &a.overviewQuery)
						in := ui.TextInputBase(q).Placeholder("filter").OnChange(func() {
							a.overviewQuery = q.Get()
							a.overviewSel = 0
							a.bump()
						})
						in.Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(small), s.TextColor(pal.fg), s.PlaceholderColor(pal.faint), s.CaretColor(pal.amber))
						in.AutoFocus()
						in.OnTextKey(func(k ui.TextKey) bool {
							switch k.Key {
							case ui.KeyEscape:
								a.overviewFiltering, a.overviewQuery = false, ""
								a.bump()
								return true
							case ui.KeyEnter, ui.KeyDown:
								a.overviewFiltering = false
								a.bump()
								return true
							}
							return false
						})
					})
				})
			})
			ui.Dynamic(func() {
				if ts := fieldTraces(rows.Get()); len(ts) > 0 {
					// 136 high, 32 from the pane's sides (the column's 28 and 4), 16 above the roster.
					ui.Row().Key("activity-field").Style(s.Width(s.Fill), s.Padding(0, 4, 16, 4), s.NoShrink(true)).Children(func() {
						activityField(ts, 136)
					})
				}
			})
			label := func(text string, w float32, right bool) {
				e := ui.Text(text).Style(s.FontSize(secondary), s.TextColor(pal.faint), s.SingleLine(true))
				if w > 0 {
					e.Style(s.Width(w), s.NoShrink(true))
				} else {
					e.Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
				}
				if right {
					e.Style(s.TextAlign(s.End))
				}
			}
			ui.DynamicOn(a.rosterFit, func(fit rosterFit) {
				ui.Row().Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 12), s.Gap(16), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					label("conversation", 0, false)
					label("device", fit.device, false)
					if fit.trace {
						label("output, 10 min", rosterColumns[1], false)
					}
					label("elapsed", rosterColumns[2], true)
					if fit.cost {
						label("cost", rosterColumns[3], true)
					}
					if fit.context {
						label("context", rosterColumns[4], true)
					}
				})
			})
			ui.ScrollView().Key("in:overview").TrackScroll(a.scrollFor("overview")).Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					ui.ForStore(rows.Get, func(r rosterRow) string { return r.tab }, func(item *ui.Store[rosterRow]) {
						a.rosterRowView(item, rows, first)
					})
					ui.Show(func() bool { return reveal.Get() && len(rows.Get()) == 0 }, func() {
						ui.Text(func() string {
							if a.overviewQuery != "" || a.overviewFilter != "" {
								return "Nothing matches."
							}
							return "No conversations yet."
						}).Style(s.Padding(16, 12), s.FontSize(small), s.TextColor(pal.faint))
					})
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(18), s.Padding(16, 4, 20, 4), s.NoShrink(true)).Children(func() {
				hint("↑↓", "select")
				hint("⏎", "open")
				hint("a", "answer")
				hint("/", "filter")
			})
		})
	})
}

// rosterCounts is the header's count: all, working in amber, needs you in red ink, failed; each
// count filters the roster to its state, and again shows them all.
func (a *app) rosterCounts() {
	o, pal := a.o, p()
	tabs := a.orderedTabs()
	counts := map[string]int{}
	byTab := map[string]Entry{}
	for _, e := range o.home.Entries {
		if e.Tab != "" {
			byTab[e.Tab] = e
		}
	}
	for _, t := range tabs {
		e, listed := byTab[t.ID]
		if !listed {
			e = Entry{Live: t.Busy || t.Streaming}
		}
		counts[itemState(e, &t)]++
	}
	if a.overviewFilter != "" && overviewCountsWithRows(tabs, o.rows)[a.overviewFilter] == 0 {
		a.overviewFilter = ""
	}
	ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Margin(0, 0, 2, 0)).Children(func() {
		part := func(text string, ink s.Color, weight int, filter string) {
			e := ui.Text(text).Style(s.FontSize(13), s.FontWeight(s.Weight(weight)), s.TextColor(ink), s.SingleLine(true), s.Cursor(s.CursorPointer))
			if a.overviewFilter == filter && filter != "" {
				e.Style(s.Underline(true))
			}
			onPress(e, func() {
				if a.overviewFilter == filter {
					a.overviewFilter = ""
				} else {
					a.overviewFilter = filter
				}
				a.overviewSel = 0
				a.bump()
			})
		}
		dotSep := func() { ui.Text("·").Style(s.FontSize(13), s.TextColor(pal.meta), s.SingleLine(true)) }
		n := len(tabs)
		part(fmt.Sprintf("%d %s", n, plural(n, "conversation", "conversations")), pal.meta, 400, "")
		if v := counts["working"]; v > 0 {
			dotSep()
			part(fmt.Sprintf("%d working", v), pal.amber, strong, "Running")
		}
		if v := counts["asking"]; v > 0 {
			dotSep()
			part(fmt.Sprintf("%d needs you", v), pal.ruptureInk, strong, "Needs you")
		}
		if v := counts["failed"]; v > 0 {
			dotSep()
			part(fmt.Sprintf("%d failed", v), pal.meta, 400, "")
		}
	})
}

// rosterRowView is one row of the roster: the title with the question (red ink), the step (Term
// Curly), the failure (crimson) or the result under it; the device; the output trace; elapsed;
// cost; the context dial and its percent. Text alone says the state: no stamp leads the row.
func (a *app) rosterRowView(item *ui.Store[rosterRow], rows *ui.Memo[[]rosterRow], first bool) {
	pal := p()
	idx := slices.IndexFunc(rows.Peek(), func(r rosterRow) bool { return r.tab == item.Peek().tab })
	enter := s.Of()
	if first {
		enter = s.Of(s.Enter(s.Opacity(0), s.Y(4)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: rosterRise.Duration, Ease: rosterRise.Ease, Delay: time.Duration(max(idx, 0)) * 20 * time.Millisecond}, Opacity: true, Pose: true}))
	}
	row := ui.Row().Key("ov:"+item.Peek().tab).Style(
		s.Width(s.Fill), s.MinHeight(60), s.Padding(8, 12), s.Gap(16), s.Radius(rowR), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.Background(func() s.Color {
			_ = a.rev.Get()
			rs := rows.Get()
			if a.overviewSel >= 0 && a.overviewSel < len(rs) && rs[a.overviewSel].tab == item.Get().tab {
				return pal.raised
			}
			return s.Transparent
		}),
		s.Hover(s.Background(pal.raised)), ui.Animate(&ui.Transition{Animation: hovering, Colors: true}),
		enter,
	)
	row.Children(func() {
		type cells struct {
			r   rosterRow
			fit rosterFit
		}
		ui.DynamicOn(func() cells { return cells{item.Get(), a.rosterFit()} }, func(c cells) { a.rosterCells(c.r, c.fit) })
	})
	onPress(row, func() {
		a.overview = false
		a.instant = true
		a.show(item.Peek().tab)
		a.bump()
	})
	row.ContextMenu(panelMenu(func(m *ui.Menu) {
		id := item.Peek().tab
		if t := a.o.tab(id); t != nil {
			m.Item("Rename…").OnClick(func() { a.renameTab(*t); a.bump() })
		}
	}))
}

func (a *app) rosterCells(r rosterRow, fit rosterFit) {
	pal := p()
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(3)).Children(func() {
		w, ink := s.Weight(strong), pal.fg
		fresh := r.unread > 0 && r.state != "asking"
		if (r.state == "done" || r.state == "idle") && !fresh {
			w, ink = s.Weight(medium), pal.mute
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(r.title).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(14.5), s.FontWeight(w), s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…"))
			// An answer it gave out of sight: the dot, as the sidebar's rows have it.
			if fresh {
				unreadDot()
			}
		})
		detail := r.detail
		if r.state == "failed" && detail == "" {
			detail = "Failed"
		}
		if detail != "" {
			ink := pal.meta
			switch r.state {
			case "asking":
				ink = pal.ruptureInk
			case "failed":
				ink = pal.failInk()
			}
			e := ui.Text(detail).Key(r.state+"\x00"+detail).Style(s.FontSize(13), s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…"), crossFade())
			if r.mono {
				e.Style(s.Font(machine), s.FontSize(12.5))
			}
		}
	})
	ui.Row().Style(s.Width(fit.device), s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(func() {
		diamond(hue(r.hue, pal.fg), 8)
		ui.Text(r.where).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(13), s.TextColor(pal.mute), s.SingleLine(true), s.Ellipsis("…"))
	})
	if fit.trace {
		ui.Row().Style(s.Width(rosterColumns[1]), s.NoShrink(true)).Children(func() {
			ink, live := pal.faint, false
			switch r.state {
			case "working":
				ink, live = pal.amber, true
			case "asking":
				ink = pal.fg
			}
			trace(r.trace, ink, live, rosterColumns[1], 22)
		})
	}
	ui.Row().Style(s.Width(rosterColumns[2]), s.NoShrink(true), s.Justify(s.End)).Children(func() {
		switch {
		case r.state == "asking":
			ui.Text("now").Key("now").Style(s.FontSize(14), s.TextColor(pal.ruptureInk), s.SingleLine(true), s.NoShrink(true), crossFade())
		case r.state == "working" && r.since > 0:
			liveClock(r.since, 14, pal.amber)
		}
	})
	if fit.cost {
		ui.Row().Style(s.Width(rosterColumns[3]), s.NoShrink(true), s.Justify(s.End)).Children(func() {
			if r.cost > 0 {
				numeral(fmt.Sprintf("$%.2f", r.cost), 14, pal.mute)
			}
		})
	}
	if !fit.context {
		return
	}
	ui.Row().Style(s.Width(rosterColumns[4]), s.NoShrink(true), s.Justify(s.End), s.Gap(7), s.Align(s.Center)).Children(func() {
		if r.context > 0 {
			dial("roster:"+r.tab, r.context, 17, false)
			ui.Text(fmt.Sprintf("%.0f", r.context*100)).Style(s.Font(machine), s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true))
		}
	})
}
