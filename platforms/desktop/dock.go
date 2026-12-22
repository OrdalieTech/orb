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

// The dock floats over the composer, top to bottom: the process list, the running pill (or the
// new message chip in its place), and the messages queued behind the run. It sits in the pane's
// flow above the composer, so the log ends where the dock begins, whatever it holds.

// dockWidth is how wide the process list and the queued rows are at most.
const dockWidth = 620

// scrollGlide is how a click on the new message chip or the last-message band scrolls.
var scrollGlide = ui.Animation{Duration: 240 * time.Millisecond, Ease: easeOut}

func (a *app) dock(t *Tab, snap tabActivitySnapshot) {
	c := ui.Current()
	pill := pillOf(t, snap)
	rows := a.processRows(t.ID, snap, c)
	var listed []liveProcess
	for _, pr := range rows {
		if pr.Key != pill.current {
			listed = append(listed, pr)
		}
	}
	working := (t.Busy || t.Streaming) && !t.Waiting
	arrived := a.noteArrivals(t)
	if arrived || a.wasWorking[t.ID] && !working && t.Ask == nil && a.noteNewMessage(t) {
		// The chip is part of what makes the dock anew: make it again with the chip in its key, so
		// that letting the chip go makes it anew too.
		c.After(0, func() { a.bump() })
	}
	a.wasWorking[t.ID] = working
	chip := a.newMsg[t.ID] != ""
	ui.Column().Key("dock:"+t.ID).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Unselectable().PassThrough(true).Children(func() {
		if len(listed) > 0 && a.processesShown(t.ID, listed) {
			a.processList(t, listed)
		}
		switch {
		case chip:
			a.newMessageChip(t)
		case t.Ask != nil || t.Busy || t.Streaming:
			a.runningPill(t, pill, listed)
		}
		a.queuedRows(t)
	})
}

// dockLines are what a conversation says over its dock, folded into it: its sync, its status when
// it rests, and its plugins' widget lines, on the dock rows' fill, so nothing reads as a band of
// its own over the log.
func (a *app) dockLines(t *Tab) {
	var slots []Slot
	for _, sl := range t.Slots {
		if strings.ContainsFunc(ansi.ReplaceAllString(strings.Join(sl.Lines, ""), ""), func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			slots = append(slots, sl)
		}
	}
	status := t.Status
	if t.Busy {
		status = ""
	}
	if t.Sync == "" && status == "" && len(slots) == 0 {
		return
	}
	pal := p()
	ui.Column().Key("dock-lines").Style(s.Width(s.Fill), s.MaxWidth(dockWidth), s.Margin(0, s.AutoMargin), s.Padding(6, 12), s.Gap(2), s.Radius(rowR), s.Background(pal.float())).Children(func() {
		for _, line := range nonEmpty(t.Sync, status) {
			ui.Text(line).Style(s.Padding(2, 0), s.FontSize(labelSize), s.TextColor(pal.meta))
		}
		for _, sl := range slots {
			ink := pal.meta
			if sl.Alarm {
				ink = pal.ruptureInk
			}
			a.folded(strings.Join(sl.Lines, "\n"), ink)
		}
	})
}

// processesShown says whether the process list shows: as the pill last toggled it, else by
// itself whenever a subagent, a job or a peer runs (parallel tool calls alone stay folded).
func (a *app) processesShown(tabID string, rows []liveProcess) bool {
	if open, chosen := a.procsOpen[tabID]; chosen {
		return open
	}
	for _, pr := range rows {
		if pr.running() && !pr.step() {
			return true
		}
	}
	return false
}

// processRows are the tab's processes as its list shows them, the ones that just finished kept
// a moment with 完了; when the next of those leaves, the dock is made again.
func (a *app) processRows(tabID string, snap tabActivitySnapshot, c *ui.Context) []liveProcess {
	if a.procEnded[tabID] == nil {
		a.procEnded[tabID] = map[string]liveProcess{}
	}
	before := a.lingerCount(tabID, c.Now())
	rows, next := lingering(a.procPrev[tabID], snap.Processes, a.procEnded[tabID], c.Now())
	a.procPrev[tabID] = snap.Processes
	if a.lingerCount(tabID, c.Now()) != before {
		// What lingers is part of what makes the dock anew: make it again with it in its key, so
		// that a row leaving makes it anew too.
		c.After(0, func() { a.bump() })
	}
	if !next.IsZero() {
		c.After(next.Sub(c.Now())+10*time.Millisecond, func() { a.bump() })
	}
	return rows
}

// lingerCount is how many finished rows a tab's process list still shows at now: part of what
// makes the dock anew, so a row leaves when its time is up.
func (a *app) lingerCount(tabID string, now time.Time) int {
	n := 0
	for _, pr := range a.procEnded[tabID] {
		if pr.Ended > 0 && now.Before(time.UnixMilli(pr.Ended).Add(lingerFor)) {
			n++
		}
	}
	return n
}

// runningPill floats centred 6 above the composer while the agent works, a capsule 30 tall lifted
// by one light shadow: 作業中 and the step under way in the present (`running go test ./...`) with
// `+N` for what else runs, in a slot of fixed width, the live trace, the running time in amber
// Light numerals, and esc to stop; its width never changes while it runs. Waiting on background
// work it says 待機, `waiting on` the newest task, and that task's time in meta. With a question
// put off it says 問 and the question, which it reopens. A click toggles the process list. It
// comes in with a 160 ms fade and 6px rise and leaves in 120 ms.
func (a *app) runningPill(t *Tab, line pillLine, listed []liveProcess) {
	pal := p()
	asking := t.Ask != nil
	rise := s.Of(s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0)),
		ui.Animate(&ui.Transition{Animation: pillIn, Opacity: true, Pose: true, ExitDuration: 120 * time.Millisecond}))
	if stillNow() {
		rise = s.Of()
	}
	pill := ui.Row().Key("pill").Style(s.Height(pillH), s.MaxWidth(s.Percent(100)), s.Padding(0, 10), s.Gap(10), s.Radius(pillH/2), s.Background(pal.float()), pillShadow, s.Align(s.Center), rise)
	pill.Children(func() {
		if asking {
			stamp("asking", true, 20)
			ui.Text(askLine(*t.Ask)).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(13), s.TextColor(pal.ruptureInk), s.SingleLine(true), s.Ellipsis("…"))
			keyCap("⏎", pal.onFloat(), pal.meta)
			ui.Text("answer").Style(s.FontSize(secondary), s.TextColor(pal.faint), s.SingleLine(true), s.Margin(0, 4, 0, 0))
			return
		}
		stamp(line.stamp, false, 20)
		a.pillStep(t, line)
		// The trace keeps its room while the agent works, drawn or not yet, so the pill keeps its
		// width; a narrow pane gives it to the step.
		if pane := a.paneWidth(); !line.waiting && (pane == 0 || pane >= 620) {
			if t.Trace != nil && len(t.Trace.CPS) > 0 {
				trace(t.Trace, pal.amber, true, 120, 18)
			} else {
				ui.Box().Style(s.Width(120), s.Height(18))
			}
		}
		ink := pal.amber
		if line.waiting {
			ink = pal.meta
		}
		if line.since > 0 {
			liveClock(line.since, 13.5, ink)
		} else {
			// The clock's room, as liveClock sizes 00:00, kept until its start is known.
			ui.Box().Style(s.Width(float32(len("00:00")+1)*13.5/2), s.Height(13.5*1.3), s.NoShrink(true))
		}
		stop := keyCap("esc", pal.onFloat(), pal.meta).Tooltip("Stop  esc")
		onPress(stop, func() { a.o.send("abort", "tab", t.ID) })
		// esc stops as the cap says: the run of the conversation in focus, else this one. A dialog
		// over it holds the key, a composer's open choices take it first.
		ui.Shortcut(0, ui.KeyEscape, func() {
			id := a.tab
			if f := a.o.tab(id); f == nil || !f.Busy {
				id = t.ID
			}
			a.o.send("abort", "tab", id)
			a.bump()
		})
	})
	if asking || len(listed) > 0 {
		onPress(pill, func() {
			if asking {
				a.answer(t.ID)
			} else {
				a.procsOpen[t.ID] = !a.processesShown(t.ID, listed)
				a.activityToggled[t.ID]++
			}
			a.bump()
		})
	}
}

// stepSlot is how wide the pill's step is: fixed, so the pill keeps its width while it runs, 150
// on a phone-narrow pane and 260 on wider ones.
func (a *app) stepSlot() float32 {
	if pane := a.paneWidth(); pane > 0 && pane < 480 {
		return 150
	}
	return 260
}

// stepFly is what a tab's pill said before its step changed, and when it changed: the dock is
// made anew with each change, so its slot paints the flight itself.
type stepFly struct {
	from, to string
	at       time.Time
}

// pillStep is the pill's step in its slot, cut with an ellipsis, `+N` after it: a new step flies
// in from below as the old one leaves upward, both clipped by the slot, over 160 ms; cut under
// reduced motion.
func (a *app) pillStep(t *Tab, line pillLine) {
	pal := p()
	if a.pillFly == nil {
		a.pillFly = map[string]*stepFly{}
	}
	f := a.pillFly[t.ID]
	switch {
	case f == nil:
		f = &stepFly{to: line.text}
		a.pillFly[t.ID] = f
	case f.to != line.text:
		f.from, f.to, f.at = f.to, line.text, ui.Current().Now()
	}
	still, slot := stillNow(), a.stepSlot()
	look := s.Of(s.Font(machine), s.FontSize(secondary), s.SingleLine(true), s.Ellipsis("…"))
	ui.Row().Key("pill-slot").Style(s.Width(slot), s.Height(20), s.NoShrink(true), s.Overflow(s.Clip), s.Align(s.Center), s.Gap(8)).Children(func() {
		// The words are laid out here, to be read and found; the slot paints them, flying.
		ui.Text(line.text).Style(look, s.Shrink(1), s.MinWidth(0), s.TextColor(pal.mute.Alpha(0))).Tooltip(line.text).DrawOver(func(pt *ui.Painter, r ui.Rect) {
			k := float32(1)
			if !still && !f.at.IsZero() && f.from != "" {
				k = easeOut(min(1, float32(pt.Now().Sub(f.at))/float32(pillIn.Duration)))
			}
			// One line, cut with an ellipsis where it would pass most.
			paint := func(words string, most, dy, alpha float32) {
				l := pt.ShapeText(words, look, 0)
				if l.Width > most+0.5 {
					rs := []rune(words)
					lo, hi := 0, len(rs)
					for lo < hi {
						if mid := (lo + hi + 1) / 2; pt.ShapeText(string(rs[:mid])+"…", look, 0).Width <= most {
							lo = mid
						} else {
							hi = mid - 1
						}
					}
					l = pt.ShapeText(strings.TrimRight(string(rs[:lo]), " ")+"…", look, 0)
				}
				pt.Text(l, r.X, r.Y+(r.H-l.Height)/2+dy, pal.mute.Alpha(alpha))
			}
			if k < 1 {
				paint(f.from, slot, -14*k, 1-k)
				pt.RepaintAfter(16 * time.Millisecond)
			}
			paint(f.to, r.W, 14*(1-k), k)
		})
		if line.more > 0 {
			ui.Text(fmt.Sprintf("+%d", line.more)).Style(s.Font(machine), s.FontSize(secondary), s.TextColor(pal.faint), s.SingleLine(true), s.NoShrink(true))
		}
	})
}

// processList is what runs in a turn besides its current step, one quiet row each on the pill's
// fill, newest last: its stamp (作業中, 待機 queued, 完了, 失敗), the verb in Orb Sans faint, the
// command or title in Term Curly, its latest progress line in meta when there is room, and its
// time from when it started. At most 4 rows, then `+N more` opens the rest; a row opens what it
// was given and returned. A finished row leaves with a 120 ms fade.
func (a *app) processList(t *Tab, rows []liveProcess) {
	pal := p()
	all := a.expanded["procs-all:"+t.ID]
	shown := rows
	if !all && len(rows) > 4 {
		shown = rows[len(rows)-4:]
	}
	ui.ScrollView().Key("procs").Style(s.Width(s.Fill), s.MaxWidth(dockWidth), s.MaxHeight(260), foldIn()).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
			if n := len(rows) - len(shown); n > 0 {
				more := ui.Row().Key("procs-more").Style(s.Height(26), s.Padding(0, 10), s.Align(s.Center)).Children(func() {
					ui.Text(fmt.Sprintf("+%d more", n)).Style(s.Font(machine), s.FontSize(labelSize), s.TextColor(pal.faint), s.SingleLine(true))
				})
				onPress(more, func() { a.expanded["procs-all:"+t.ID] = true; a.activityToggled[t.ID]++; a.bump() })
			}
			for _, pr := range shown {
				a.processRow(t, pr)
			}
		})
	})
}

func (a *app) processRow(t *Tab, pr liveProcess) {
	pal := p()
	pKey := "livep:" + t.ID + ":" + pr.Key
	pOpen := a.expanded[pKey]
	state := "working"
	switch pr.State {
	case "failed", "error":
		state = "failed"
	case "completed", "done":
		state = "done"
	case "queued", "waiting", "pending":
		state = "idle"
	}
	leave := s.Of(s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: fadeQuick, Opacity: true, ExitDuration: 120 * time.Millisecond}))
	if stillNow() {
		leave = s.Of()
	}
	ui.Column().Key(pKey).Style(s.Width(s.Fill), s.Gap(2), leave).Children(func() {
		row := ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 10), s.Gap(10), s.Radius(bubbleR), s.Background(pal.float()), s.Align(s.Center)).Children(func() {
			stamp(state, false, 18)
			ui.Text(pr.Verb).Style(s.FontSize(secondary), s.TextColor(pal.faint), s.SingleLine(true), s.NoShrink(true))
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center)).Children(func() {
				ui.Text(cmp.Or(pr.Target, pr.Detail)).Style(s.Font(machine), s.Shrink(1), s.MinWidth(0), s.FontSize(secondary), s.TextColor(pal.mute), s.SingleLine(true), s.Ellipsis("…"))
				if pr.Detail != "" && pr.Target != "" {
					ui.Text(" · "+pr.Detail).Style(s.Shrink(100), s.MinWidth(0), s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true), s.Ellipsis("…"))
				}
			})
			switch {
			case pr.Started > 0 && pr.Ended > 0:
				numeral(clock(time.Duration(pr.Ended-pr.Started)*time.Millisecond), secondary, pal.meta)
			case pr.Started > 0:
				liveClock(pr.Started, secondary, pal.meta)
			}
		}).Tooltip(strings.Join(nonEmpty(pr.Verb, pr.Target, pr.Detail), " · "))
		onPress(row, func() {
			a.expanded[pKey] = !pOpen
			if !pOpen && pr.step() && pr.Key != "" {
				delete(a.details, t.ID+"\x00"+pr.Key)
			}
			a.activityToggled[t.ID]++
			a.bump()
		})
		if !pOpen {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(rowR), s.Background(pal.recessed), s.Gap(4), foldIn()).Children(func() {
			if pr.step() && pr.Key != "" {
				detail := a.actionDetail(t.ID, pr.Key, pr.running())
				ui.Dynamic(func() {
					d := detail.Get()
					if d == nil {
						ui.Text("…").Style(s.FontSize(labelSize), s.TextColor(pal.meta))
						return
					}
					if args := strings.TrimSpace(d["args"]); args != "" {
						ui.Text(args).Style(s.Font(machine), s.FontSize(labelSize), s.TextColor(pal.mute))
					}
					if out := strings.TrimSpace(cmp.Or(d["output"], d["text"])); out != "" {
						ui.Text(out).Style(s.Font(machine), s.FontSize(labelSize), s.TextColor(pal.fg))
					}
				})
				return
			}
			if pr.Target != "" {
				ui.Text(pr.Target).Style(s.Font(machine), s.FontSize(labelSize), s.TextColor(pal.fg))
			}
			if pr.Detail != "" {
				ui.Text(pr.Detail).Style(s.FontSize(labelSize), s.TextColor(pal.mute))
			}
		})
	})
}

// queuedRows are the messages sent during the run that wait to land, oldest first: one compact row
// each on the pill's fill, `queued` (lands when the run ends) or `steering` (lands after the
// current step) in Term Curly before the message's first line. At most 3, then `+N queued`.
func (a *app) queuedRows(t *Tab) {
	if len(t.Queued) == 0 {
		return
	}
	pal := p()
	ui.Column().Key("queued").Style(s.Width(s.Fill), s.MaxWidth(dockWidth), s.Gap(2)).Children(func() {
		for i, q := range t.Queued[:min(3, len(t.Queued))] {
			first, _, _ := strings.Cut(strings.TrimSpace(q.Text), "\n")
			ui.Row().Key(fmt.Sprintf("queued:%d", i)).Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 12), s.Gap(10), s.Radius(bubbleR), s.Background(pal.float()), s.Align(s.Center)).Children(func() {
				word := "queued"
				if q.Steer {
					word = "steering"
				}
				ui.Text(word).Style(s.Font(machine), s.FontSize(labelSize), s.TextColor(pal.faint), s.SingleLine(true), s.NoShrink(true))
				ui.Text(first).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(13), s.TextColor(pal.fg), s.SingleLine(true), s.Ellipsis("…"))
			}).Tooltip(q.Text)
		}
		if n := len(t.Queued) - 3; n > 0 {
			ui.Text(fmt.Sprintf("+%d queued", n)).Style(s.Padding(2, 12), s.Font(machine), s.FontSize(labelSize), s.TextColor(pal.faint), s.SingleLine(true))
		}
	})
}

// newMessageChip takes the pill's place when the agent finished while the start of its new
// message is off screen, or messages came from elsewhere while the log was scrolled up: `↓ New
// message`, `↓ 2 new messages` when more came, on the pill's fill, with the device diamond when
// the conversation is not this computer's. A click glides the first one's first line under the
// header.
func (a *app) newMessageChip(t *Tab) {
	pal := p()
	words := "New message"
	if n := a.newCount[t.ID]; n > 1 {
		words = fmt.Sprintf("%d new messages", n)
	}
	rise := s.Of(s.Enter(s.Opacity(0), s.Y(6)), ui.Animate(&ui.Transition{Animation: pillIn, Opacity: true, Pose: true}))
	if stillNow() {
		rise = s.Of()
	}
	chip := ui.Row().Key("new-message").Label(words).Style(s.Height(pillH), s.Padding(0, 16), s.Gap(8), s.Radius(pillH/2), s.Background(pal.float()), pillShadow, s.Align(s.Center), rise).Children(func() {
		if t.Peer != "" && t.Peer != a.o.state.Self {
			diamond(hue(a.o.hue(t.Peer), pal.fg), 8)
		}
		ui.Text("↓ "+words).Style(s.FontSize(13), s.TextColor(pal.fg), s.SingleLine(true))
	})
	onPress(chip, func() {
		a.showNewMessage(t.ID)
		a.bump()
	})
}

// newMessageStart is the newest answer's turn: its key and its index among the list's rows, or
// "" when the conversation's last turn is the person's own.
func newMessageStart(rows []Row, earlier bool) (string, int) {
	spans := turns(rows, earlier, false)
	for i := len(spans) - 1; i >= 0; i-- {
		sp := spans[i]
		if sp.from < 0 || sp.from >= sp.to {
			continue
		}
		if rows[sp.from].Kind == "you" {
			return "", -1
		}
		return sp.key, i
	}
	return "", -1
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

// noteNewMessage puts up the chip when the agent finished while the start of its new message is
// not on screen, or counts it in when the chip shows already for messages before it; it says
// whether it did.
func (a *app) noteNewMessage(t *Tab) bool {
	key, _ := newMessageStart(a.o.rows[t.ID], a.hasEarlier(t))
	if key == "" || a.startShown(t.ID, key) == 0 {
		return false
	}
	switch first := a.newMsg[t.ID]; {
	case first == "":
		a.newMsg[t.ID], a.newCount[t.ID] = key, 1
	case first != key:
		a.newCount[t.ID]++
	}
	return true
}

// noteArrivals counts the messages that came since the dock last looked while the log was
// scrolled up from its end: the person's from elsewhere (a steer from another device) and a
// peer's. What was sent from here, landing later (a queued message), is not one. The chip stands
// for them and goes to the first. It says whether it counted any.
func (a *app) noteArrivals(t *Tab) bool {
	rows := a.o.rows[t.ID]
	prev, had := a.lastRow[t.ID]
	if len(rows) > 0 {
		a.lastRow[t.ID] = rows[len(rows)-1].Key
	}
	from := slices.IndexFunc(rows, func(r Row) bool { return r.Key == prev })
	if !had || from < 0 {
		return false
	}
	sent := a.sentTexts[t.ID]
	n, first := 0, ""
	for _, r := range rows[from+1:] {
		text := strings.TrimSpace(r.Text)
		switch {
		case r.Kind == "you" && sent[text]:
			delete(sent, text) // sent from here, and landed
		case r.Kind == "you", r.Kind == "peer" && r.Exchange != nil && r.Exchange.Dir == "in":
			n++
			if first == "" {
				first = r.Key
			}
		}
	}
	l := a.transcripts[t.ID]
	if n == 0 || l == nil || !l.Valid() || l.AtEnd() {
		return false
	}
	if a.newMsg[t.ID] == "" {
		a.newMsg[t.ID], a.newCount[t.ID] = first, 0
	}
	a.newCount[t.ID] += n
	return true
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

// showNewMessage glides the new message's first line under the header and lets the chip go.
func (a *app) showNewMessage(tabID string) {
	key := a.newMsg[tabID]
	delete(a.newMsg, tabID)
	delete(a.newCount, tabID)
	a.glideTo(tabID, key)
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

// jumpToEnd glides the log to its end.
func (a *app) jumpToEnd(tabID string) {
	l := a.transcripts[tabID]
	t := a.o.tab(tabID)
	if l == nil || !l.Valid() || t == nil {
		return
	}
	spans := turns(a.o.rows[tabID], a.hasEarlier(t), false)
	l.ScrollTo(len(spans)-1, s.End, scrollGlide)
}

// jumpToLatest is the round key over the foot of the log while it is scrolled up from its end and
// no new message chip shows: ↓ on the floating fill with one soft shadow. A click glides to the
// end, where the key goes.
func (a *app) jumpToLatest(tabID string, l *transcriptList, dockH func() float32) {
	pal := p()
	ui.Show(func() bool { _ = a.rev.Get(); return !l.AtEnd() && a.newMsg[tabID] == "" }, func() {
		fade := s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: fadeQuick, Opacity: true, ExitDuration: 120 * time.Millisecond}))
		if stillNow() {
			fade = s.Of()
		}
		key := ui.Row().Key("jump").Label("Jump to latest").Style(
			s.Attach(s.AnchorBottom, s.AnchorBottom), s.Bottom(func() s.Length { return s.Px(dockH() + dockOver + 8) }), s.Width(32), s.Height(32), s.Radius(16),
			s.Background(pal.float()), floatShadow, s.Justify(s.Center), s.Align(s.Center), fade,
		).Children(func() { icon("below", 14, pal.mute) }).Tooltip("Jump to latest")
		onPress(key, func() { a.jumpToEnd(tabID) })
	})
}

// watchSeen follows the log's scroll: the new message chip goes once its first line is seen, and
// the last-message band shows while the person's latest message is above the view.
func (a *app) watchSeen(tabID string, l *transcriptList, at *ui.ScrollState) {
	ui.Watch(func() [2]float32 { return [2]float32{at.Y(), at.MaxY()} }, func(_, _ [2]float32) {
		if key := a.newMsg[tabID]; key != "" && a.startShown(tabID, key) == 0 {
			delete(a.newMsg, tabID)
			delete(a.newCount, tabID)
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
// log: 28 tall, the column's width, the pill's fill at 92% over a hairline, `↑` and the message's
// first line. A click glides that message under the header. It fades in and out in 120 ms.
func (a *app) lastMessageBand(tabID string, l *transcriptList) {
	pal := p()
	ui.Show(func() bool { return l.band.Get() != "" }, func() {
		// It fades in and out in 120 ms.
		fade := s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: easeOut}, Opacity: true}))
		if stillNow() {
			fade = s.Of()
		}
		{
			// Attached to the log's top, its own width: the column's, so the log's edges stay reachable.
			// Opaque on the pill's fill, so the text scrolling under it never shows through its words,
			// a hairline under it, and the log fading under it over 12.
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
				s.Background(pal.float()), s.Cursor(s.CursorPointer),
			).Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, pal.rule, 0)
			}).Children(func() {
				ui.Text("↑").Style(s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true), s.NoShrink(true))
				ui.Text(func() string { return l.band.Get() }).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true), s.Ellipsis("…"))
				ui.Box().Style(s.Attach(s.AnchorBottomLeft, s.AnchorTopLeft), s.Width(s.Percent(100)), s.Height(12)).PassThrough(true).Draw(func(pt *ui.Painter, r ui.Rect) {
					pt.FillGradient(r, ui.LinearGradient{From: pal.panel, To: pal.panel.Alpha(0), Angle: 180}, 0)
				})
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
