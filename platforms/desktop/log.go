package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// scrollGlide is how a click on the jump key or the last-message band scrolls.
var scrollGlide = ui.Animation{Duration: 240 * time.Millisecond, Ease: easeOut}

// logEnd is the end of the log, under its last turn: the live work line when the turn's last row
// is not itself a run of steps, a question put off, what waits to land, and what the conversation
// says of itself (its sync, its status, its plugins' lines).
func (a *app) logEnd(t *Tab, list *transcriptList) {
	pal := p()
	reading().Style(s.Padding(8, logPad, 14, logPad), s.Gap(14)).Children(func() {
		if a.liveRun(t) == liveEnd {
			a.workLine(Row{Key: liveEnd, Kind: "run"}, t, list)
		}
		if t.Ask != nil {
			ask := ui.Row().Key("ask").Style(s.AlignSelf(s.Start), s.MaxWidth(s.Percent(100)), s.Height(24), s.Gap(10), s.Align(s.Center)).Unselectable().Children(func() {
				stamp("asking", true, 20)
				ui.Text(askLine(*t.Ask)).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(13), s.TextColor(pal.ruptureInk), s.SingleLine(true), s.Ellipsis("…"))
				icon("chevron", 9, pal.faint)
			}).Tooltip("Answer")
			onPress(ask, func() { a.answer(t.ID); a.bump() })
		}
		for i, q := range t.Queued {
			a.queuedMessage(i, q, t, list)
		}
		if t.Sync != "" {
			ui.Text(t.Sync).Style(s.FontSize(labelSize), s.TextColor(pal.meta))
		}
		if t.Status != "" && !t.Busy {
			ui.Text(t.Status).Style(s.FontSize(labelSize), s.TextColor(pal.meta))
		}
		for _, slot := range t.Slots {
			lines := strings.Join(slot.Lines, "\n")
			if !strings.ContainsFunc(ansi.ReplaceAllString(lines, ""), func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
				continue
			}
			ink := pal.meta
			if slot.Alarm {
				ink = pal.ruptureInk
			}
			a.folded(lines, ink)
		}
	})
}

// queuedMessage is a message sent during the run that waits to land: the person's bubble at 60%,
// and under it `steering` (lands after the current step) or `queued` (lands when the run ends).
func (a *app) queuedMessage(i int, q Queued, t *Tab, list *transcriptList) {
	word := "queued"
	if q.Steer {
		word = "steering"
	}
	ui.Column().Key(fmt.Sprintf("queued:%d", i)).Style(s.Width(s.Fill), s.Gap(4), s.Align(s.End)).Children(func() {
		you := ui.Column().Style(s.Width(s.Fill), s.Align(s.End), s.Opacity(0.6)).Selectable()
		a.youBody(you, Row{Kind: "you", Text: q.Text}, false, t, list)
		ui.Text(word).Style(s.Font(machine), s.FontSize(labelSize), s.TextColor(p().faint), s.SingleLine(true)).Unselectable()
	})
}

// besideRow is work beside the turn's steps, a subagent, a background job or a peer, as a row of
// their list: its stamp (作業中, 待機 queued, 完了, 失敗), the verb in Orb Sans faint, the title in
// Term Curly, its latest progress in meta when there is room, and its time. It opens to what it
// was given and last said in full.
func (a *app) besideRow(pr liveProcess, t *Tab, list *transcriptList) {
	pal := p()
	key := t.ID + "\x00" + pr.Key
	state := "working"
	switch pr.State {
	case "failed", "error":
		state = "failed"
	case "completed", "done":
		state = "done"
	case "queued", "waiting", "pending":
		state = "idle"
	}
	ui.Column().Key("step:"+pr.Key).Style(s.Width(s.Fill), stepIn()).Children(func() {
		a.disclosure(key, func(open bool) {
			row := ui.Row().Style(s.Width(s.Fill), s.Height(24), s.Gap(10), s.Align(s.Center), s.Radius(rowR), s.Padding(0, 6), s.Margin(0, -6)).Children(func() {
				stamp(state, false, 18)
				ui.Text(pr.Verb).Style(s.FontSize(secondary), s.TextColor(pal.faint), s.SingleLine(true), s.NoShrink(true))
				ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center)).Children(func() {
					ui.Text(cmp.Or(pr.Target, pr.Detail)).Style(s.Font(machine), s.Shrink(1), s.MinWidth(0), s.FontSize(secondary), s.TextColor(pal.mute), s.SingleLine(true), s.Ellipsis("…"))
					if pr.Detail != "" && pr.Target != "" {
						ui.Text(" · "+pr.Detail).Style(s.Shrink(100), s.MinWidth(0), s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true), s.Ellipsis("…"))
					}
				})
				if pr.Started > 0 && pr.running() {
					liveClock(pr.Started, secondary, pal.meta)
				}
			}).Tooltip(strings.Join(nonEmpty(pr.Verb, pr.Target, pr.Detail), " · "))
			list.toggle(hover(row, pal.onFloat()), func() { a.expanded[key] = !open; a.bump() })
			if !open {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Margin(2, 0, 6, 0), s.Radius(pane), s.Background(pal.panel), s.Gap(4), foldIn()).Selectable().Children(func() {
				if pr.Target != "" {
					ui.Text(pr.Target).Style(s.Font(machine), s.FontSize(labelSize), s.TextColor(pal.fg))
				}
				if pr.Detail != "" {
					ui.Text(pr.Detail).Style(s.FontSize(labelSize), s.TextColor(pal.mute))
				}
			})
		})
	})
}

// newMessageStart is the key of the newest answer's turn, or "" when the conversation's last turn
// is the person's own.
func newMessageStart(rows []Row, earlier bool) string {
	spans := turns(rows, earlier, false)
	for i := len(spans) - 1; i >= 0; i-- {
		sp := spans[i]
		if sp.from < 0 || sp.from >= sp.to {
			continue
		}
		if rows[sp.from].Kind == "you" {
			return ""
		}
		return sp.key
	}
	return ""
}

// lastYou is the person's latest message: its key, first line and index among the list's rows.
func lastYou(rows []Row, earlier bool) (key, line string, index int) {
	spans := turns(rows, earlier, false)
	for i := len(spans) - 1; i >= 0; i-- {
		sp := spans[i]
		if sp.from >= 0 && sp.from < sp.to && rows[sp.from].Kind == "you" {
			first, _, _ := strings.Cut(strings.TrimSpace(rows[sp.from].Text), "\n")
			return sp.key, first, i
		}
	}
	return "", "", -1
}

// noteNews remembers the first thing that arrived below while the log was scrolled up from its
// end: an answer whose run ended with its start off screen, a message of the person's from
// elsewhere (a steer from another device), or a peer's. What was sent from here, landing later (a
// queued message), is not one.
func (a *app) noteNews(t *Tab) {
	rows := a.o.rows[t.ID]
	working := (t.Busy || t.Streaming) && !t.Waiting
	ended := a.wasWorking[t.ID] && !working && t.Ask == nil
	if working != a.wasWorking[t.ID] {
		// The live line at the log's end has one key for every run: each opens anew.
		delete(a.expanded, t.ID+"\x00"+liveEnd)
		delete(a.expanded, t.ID+"\x00"+liveEnd+"\x00beside")
	}
	a.wasWorking[t.ID] = working
	prev, had := a.lastRow[t.ID]
	if len(rows) > 0 {
		a.lastRow[t.ID] = rows[len(rows)-1].Key
	}
	first := ""
	if from := slices.IndexFunc(rows, func(r Row) bool { return r.Key == prev }); had && from >= 0 {
		sent := a.sentTexts[t.ID]
		for _, r := range rows[from+1:] {
			text := strings.TrimSpace(r.Text)
			switch {
			case r.Kind == "you" && sent[text]:
				delete(sent, text) // sent from here, and landed
			case first == "" && (r.Kind == "you" || r.Kind == "peer" && r.Exchange != nil && r.Exchange.Dir == "in"):
				first = r.Key
			}
		}
	}
	if first == "" && ended {
		if key := newMessageStart(rows, a.hasEarlier(t)); key != "" && a.startShown(t.ID, key) != 0 {
			first = key
		}
	}
	l := a.transcripts[t.ID]
	if first == "" || a.newMsg[t.ID] != "" || l == nil || !l.Valid() || l.AtEnd() {
		return
	}
	a.newMsg[t.ID] = first
	ui.Current().After(0, a.bump)
}

// startShown says where the first line of a row is against the log's view: 0 on screen, -1
// above it, 1 below it (or not laid out).
func (a *app) startShown(tabID, key string) int {
	l := a.transcripts[tabID]
	if l == nil || !l.Valid() {
		return 1
	}
	el, ok := l.rows[key]
	if !ok || !el.Valid() {
		index := a.spanIndex(tabID, key)
		if first, _ := l.Visible(); index >= 0 && index < first {
			return -1
		}
		return 1
	}
	r, view := el.Bounds(), l.Element.Bounds()
	// A turn's first line sits 18 below its top, under its padding; a row inside one starts it.
	top := r.Y
	if a.spanIndex(tabID, key) >= 0 {
		top += 18
	}
	switch {
	case r.H == 0:
		return 1
	case top < view.Y-1:
		return -1
	case top+20 > view.Y+view.H:
		return 1
	}
	return 0
}

// spanIndex is the index of the row of key among the tab's transcript list rows, -1 for none.
func (a *app) spanIndex(tabID, key string) int {
	t := a.o.tab(tabID)
	if t == nil {
		return -1
	}
	for i, sp := range turns(a.o.rows[tabID], a.hasEarlier(t), false) {
		if sp.key == key {
			return i
		}
	}
	return -1
}

// glideTo scrolls the log so the turn of key, or the row of key inside a turn, starts under the
// header (at once under reduced motion).
func (a *app) glideTo(tabID, key string) {
	l := a.transcripts[tabID]
	if l == nil || !l.Valid() {
		return
	}
	if i := a.spanIndex(tabID, key); i >= 0 {
		l.ScrollTo(i, s.Start, scrollGlide)
		return
	}
	if el, ok := l.rows[key]; ok && el.Valid() && el.Bounds().H > 0 {
		at := a.chatScrollFor(tabID)
		at.ScrollTo(0, max(at.Y()+el.Bounds().Y-l.Element.Bounds().Y-12, 0), scrollGlide)
	}
}

// jump glides the log to the start of what arrived below, or to its end when nothing did.
func (a *app) jump(tabID string) {
	l := a.transcripts[tabID]
	t := a.o.tab(tabID)
	if l == nil || !l.Valid() || t == nil {
		return
	}
	key := a.newMsg[tabID]
	delete(a.newMsg, tabID)
	if key != "" && a.startShown(tabID, key) > 0 {
		a.glideTo(tabID, key)
		return
	}
	l.ScrollTo(len(turns(a.o.rows[tabID], a.hasEarlier(t), false))-1, s.End, scrollGlide)
}

// jumpToLatest is the round ↓ key in the log's bottom right corner while it is scrolled up from its
// end, on the floating fill with one soft shadow; it carries the unread dot when something new
// arrived below.
func (a *app) jumpToLatest(tabID string, l *transcriptList) {
	pal := p()
	fade := s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: fadeQuick, Opacity: true, ExitDuration: 120 * time.Millisecond}))
	if stillNow() {
		fade = s.Of()
	}
	ui.Show(func() bool { return !l.AtEnd() }, func() {
		key := ui.Row().Key("jump").Label("Jump to latest").Style(
			s.Attach(s.AnchorBottomRight, s.AnchorBottomRight), s.Bottom(16), s.Right(16), s.Width(32), s.Height(32), s.Radius(16),
			s.Background(pal.float()), floatShadow, s.Justify(s.Center), s.Align(s.Center), fade,
		).Children(func() {
			icon("below", 14, pal.mute)
			ui.Show(func() bool { _ = a.rev.Get(); return a.newMsg[tabID] != "" }, func() {
				dot(pal.active, 7, false, false).Label("New below").Style(s.Attach(s.AnchorTopRight, s.AnchorTopRight), s.Top(2), s.Right(2))
			})
		}).Tooltip("Jump to latest")
		onPress(key, func() { a.jump(tabID); a.bump() })
	})
}

// watchSeen follows the log's scroll: the unread dot goes once what is new is seen or the log
// reaches its end, and the last-message band shows while the person's latest message is above the view.
func (a *app) watchSeen(tabID string, l *transcriptList, at *ui.ScrollState) {
	ui.Watch(func() [2]float32 { return [2]float32{at.Y(), at.MaxY()} }, func(_, _ [2]float32) {
		if key := a.newMsg[tabID]; key != "" && (l.AtEnd() || a.startShown(tabID, key) == 0) {
			delete(a.newMsg, tabID)
			a.bump()
		}
		band := ""
		if t := a.o.tab(tabID); t != nil {
			if key, line, _ := lastYou(a.o.rows[tabID], a.hasEarlier(t)); key != "" && a.aboveView(tabID, key) {
				band = cmp.Or(line, "your message")
			}
		}
		if l.band.Peek() != band {
			l.band.Set(band)
		}
	})
}

// aboveView says whether the row of key lies wholly above the log's view.
func (a *app) aboveView(tabID, key string) bool {
	l := a.transcripts[tabID]
	if l == nil || !l.Valid() {
		return false
	}
	if el, ok := l.rows[key]; ok && el.Valid() {
		r, view := el.Bounds(), l.Element.Bounds()
		return r.H > 0 && r.Y+r.H <= view.Y+1
	}
	index := a.spanIndex(tabID, key)
	first, _ := l.Visible()
	return index >= 0 && index < first
}

// lastMessageBand sits under the header while the person's latest message is scrolled above the
// log: a row 28 tall, the column's width, on the composer's fill, `↑` and the message's first line. A click glides that message under the header. It fades in and out in 120 ms.
func (a *app) lastMessageBand(tabID string, l *transcriptList) {
	pal := p()
	ui.Show(func() bool { return l.band.Get() != "" }, func() {
		fade := s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: fadeQuick, Opacity: true, ExitDuration: 120 * time.Millisecond}))
		if stillNow() {
			fade = s.Of()
		}
		{
			// Attached to the log's top, its own width: the column's, so the log's edges stay reachable.
			band := ui.Row().Key("last-message").Label("Your last message").Style(
				s.Attach(s.AnchorTop, s.AnchorTop), fade,
				s.Width(func() s.Length {
					w := l.width.Get()
					if w <= 0 {
						return s.Px(column)
					}
					return s.Px(min(column, w-2*logPad))
				}),
				s.Height(28), s.Padding(0, 12), s.Gap(8), s.Align(s.Center),
				s.Radius(rowR), s.Background(pal.float()), s.Cursor(s.CursorPointer),
			).Children(func() {
				ui.Text("↑").Style(s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true), s.NoShrink(true))
				ui.Text(func() string { return l.band.Get() }).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true), s.Ellipsis("…"))
			})
			onPress(band, func() {
				if t := a.o.tab(tabID); t != nil {
					key, _, _ := lastYou(a.o.rows[tabID], a.hasEarlier(t))
					a.glideTo(tabID, key)
				}
			})
		}
	})
}

// paneWidth is the main pane's width: the window's less the sidebar's, 0 when not known.
func (a *app) paneWidth() float32 {
	if a.windowWidth == nil {
		return 0
	}
	return max(a.windowWidth()-a.sidebarRenderedWidth(), 0)
}
