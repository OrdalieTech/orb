package main

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The conversation of docs/DESIGN.md: a header, one centred reading column whose end says
// what is under way, and the composer.

// logPad is the main pane's side padding; logWidth the reading column's width.
const logPad, logWidth = 24, 740

// convWhere is where a conversation runs, as its header and rows name it.
func (a *app) convWhere(t *Tab) (where, folder string) {
	where = a.deviceName(cmp.Or(t.Peer, a.o.state.Self))
	if t.Remote && t.Where != "" {
		where = t.Where
	}
	return where, folderOf(t.CWD)
}

// starterName is who started a conversation, as its header names them: the starter's title while
// it is in Home, else from.who with its first part (the device) dropped.
func starterName(from Origin, home []Entry) string {
	if from.Key != "" {
		for _, e := range home {
			if e.Key == from.Key && e.Title != "" {
				return e.Title
			}
		}
	}
	if _, rest, ok := strings.Cut(from.Who, " · "); ok {
		return rest
	}
	return from.Who
}

// starterLink is `↳ <starter>` after the header's device and folder when another agent started
// the conversation: ↳ in faint, the starter in meta, opening the starter.
func (a *app) starterLink(t *Tab) {
	var from *Origin
	for _, e := range a.o.home.Entries {
		if e.Tab == t.ID {
			from = e.From
			break
		}
	}
	if from == nil {
		return
	}
	pal := p()
	name := starterName(*from, a.o.home.Entries)
	link := ui.Row().Key("starter").Label("Started by "+name).Style(s.Gap(5), s.Align(s.Center), s.Shrink(1), s.MinWidth(0)).Children(func() {
		ui.Text("↳").Style(s.FontSize(13), s.TextColor(pal.faint), s.SingleLine(true), s.NoShrink(true))
		ui.Text(name).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(13), s.TextColor(pal.meta), s.SingleLine(true), s.Ellipsis("…"))
	})
	if key := from.Key; key != "" {
		onPress(link, func() { a.open(key); a.bump() })
	} else {
		link.Disabled(true)
	}
}

// convHeader is the conversation's header: its title, its device diamond, device and folder (and
// `↳ <starter>` when another agent started it); at right its running time while it works and its
// cost, in Light numerals with lowercase captions, then its menu.
func (a *app) convHeader(t *Tab) {
	c := ui.Current()
	tb := c.TitleBar().Get()
	right := float32(16)
	if a.corner && tb.Right > 0 {
		right = tb.Right + 12
	}
	height := float32(52)
	if a.isSidebar() && a.sidebarSide == "right" && tb.Left > 0 {
		height = max(height, tb.Height)
	}
	bar := ui.Row().Key("head:"+t.ID).Group().Style(
		s.Width(s.Fill), s.Height(height), s.Padding(0, right, 0, logPad), s.Gap(12), s.Align(s.Center), s.NoShrink(true),
	).DragWindow()
	size := bar.Size()
	bar.Children(func() {
		// How much the bar holds: the title always (it gives way last), the device line next,
		// then the readings' captions and the cost.
		ui.DynamicOn(func() footRoom {
			w := size.Get().Width
			switch {
			case w <= 0 || w >= 620:
				return footFull
			case w >= 460:
				return footNarrow
			}
			return footTight
		}, func(room footRoom) { a.convHeaderIn(t, room) })
	})
	a.tileMenu(bar)
}

func (a *app) convHeaderIn(t *Tab, room footRoom) {
	o, pal := a.o, p()
	where, folder := a.convWhere(t)
	if folder == t.Title {
		folder = "" // a conversation still titled by its folder does not say it twice
	}
	ui.Text(cmp.Or(t.Title, "new session")).Style(s.Shrink(1), s.MinWidth(min(float32(len([]rune(t.Title)))*8, 150)), s.FontSize(title), s.FontWeight(s.Weight(strong)), s.TextColor(pal.fg), s.SingleLine(true), s.Ellipsis("…"), s.Cursor(s.CursorPointer)).Tooltip(t.Title).OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks >= 2 {
			a.renameTab(*t)
			a.bump()
		}
	})
	ui.Row().Style(s.Gap(7), s.Align(s.Center), s.Shrink(20), s.MinWidth(0)).Children(func() {
		diamond(hue(o.hue(t.Peer), pal.fg), 8)
		if room > footTight {
			ui.Text(strings.Join(nonEmpty(where, folder), " · ")).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(13), s.TextColor(pal.meta), s.SingleLine(true), s.Ellipsis("…")).Tooltip(cmp.Or(tidy(t.CWD), where))
			a.starterLink(t)
		}
	}).Tooltip(strings.Join(nonEmpty(where, tidy(t.CWD)), " · "))
	ui.Spacer()
	reading := func(value func(), caption string) {
		ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			value()
			if room == footFull {
				ui.Text(caption).Style(s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true))
			}
		})
	}
	ui.Row().Style(s.Gap(18), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		if t.Busy && t.Since > 0 {
			reading(func() { liveClock(t.Since, title, pal.mute) }, "elapsed")
		}
		if t.Cost > 0 && room > footTight {
			reading(func() { numeral(fmt.Sprintf("$%.2f", t.Cost), title, pal.mute) }, "cost")
		}
	})
	more := iconButton("head-more", "more", "Conversation")
	more.Menu(panelMenu(func(m *ui.Menu) { a.conversationMenu(m, t) }))
}

// conversationMenu is the header's menu: the conversation's own actions, then the tile's layout.
func (a *app) conversationMenu(m *ui.Menu, t *Tab) {
	x := a.building
	if x != nil {
		a.activate(x)
	}
	a.refreshItem(m, t.ID)
	m.Item("Rename…").Shortcut(cmd, ui.KeyR).OnClick(func() { a.renameTab(*t); a.bump() })
	m.Item("Terminal").Shortcut(cmd, ui.KeyJ).OnClick(func() { a.terminalOf(t.ID); a.bump() })
	if n := collectConversationAssets(a.o.rows[t.ID], t.CWD).total(); n > 0 {
		m.Item(fmt.Sprintf("Media and files · %d", n)).OnClick(func() { a.toggleAssets(t.ID); a.bump() })
	}
	m.Item("Usage").OnClick(func() { a.openUsage(); a.bump() })
	m.Separator()
	if x != nil {
		a.appendTileLayoutItems(m, x, a.root != nil && !a.root.leaf())
	}
	// Archive and delete tidy the history; nothing closes a conversation.
	for _, e := range a.o.home.Entries {
		if e.Tab == t.ID {
			m.Separator()
			a.tidyItems(m, e)
			break
		}
	}
}

// proseWidth is how wide prose reads at size: some 70 characters of Orb Sans.
func proseWidth(size float32) float32 { return 70 * 0.6 * size }

// said is a run's sentence as plain text, for assistive technology and the lists that quote it.
func said(say []Span) string {
	var b strings.Builder
	for _, sp := range say {
		b.WriteString(sp.Text)
	}
	return b.String()
}

// runSteps is a run's timeline: its timed steps in order, then the newest one under way, growing
// from when it was seen starting (one line draws one step at a time; the list has the others). A
// step its Orb did not time (a thought whose answer also wrote prose) is left out rather than
// guessed.
func runSteps(r Row) []timelineStep {
	var steps, running []timelineStep
	for _, x := range r.Actions {
		switch {
		case x.Live && x.Started > 0:
			running = []timelineStep{{verb: x.Did, started: x.Started}}
		case !x.Live && x.MS != nil:
			steps = append(steps, timelineStep{verb: x.Did, ms: *x.MS})
		}
	}
	return append(steps, running...)
}

// workOpen is whether a run's step list shows: as someone last left it, else open while the run is
// the live one or when one of its steps failed, so nothing that went wrong hides.
func (a *app) workOpen(tab string, r Row, live bool) bool {
	if open, chosen := a.expanded[tab+"\x00"+r.Key]; chosen {
		return open
	}
	return live || r.Open
}

// workLine is a run of steps folded into one quiet line where it happened in the turn: the view's
// sentence of its finished steps in faint Orb Sans (a named file or command in Term Curly), the
// outcome (passed in active, failed in crimson), the duration in Light numerals and a chevron.
// The turn's last one is live while the run lasts: its time runs in amber, its step list is open
// under it, and with nothing done yet it says what goes on after its stamp. Clicking it opens or
// folds the step list, its height easing over 180 ms.
func (a *app) workLine(r Row, t *Tab, list *transcriptList) {
	key := t.ID + "\x00" + r.Key
	pal := p()
	var now *underWay
	if a.liveRun(t) == r.Key {
		l := liveOf(t, collectTabActivity(t, a.o.rows[t.ID]))
		now = &l
	}
	steps := r.Actions
	if now != nil {
		steps = slices.DeleteFunc(slices.Clone(steps), func(x Action) bool { return x.Live })
	}
	listed := len(steps) > 0 || now != nil && (now.current.Key != "" || len(now.beside) > 0)
	ui.Column().Key("work:"+r.Key).Style(s.Width(s.Fill), s.Gap(8)).Unselectable().Children(func() {
		// Opened, and its earlier steps unfolded: either rebuilds the list.
		ui.DynamicOn(func() [3]bool {
			a.rev.Get()
			return [3]bool{listed && a.workOpen(t.ID, r, now != nil), a.expanded[key+"\x00earlier"], a.expanded[key+"\x00beside"]}
		}, func(state [3]bool) {
			open := state[0]
			if len(r.Say) == 0 && !open && now == nil {
				return
			}
			ink := pal.faint
			if now != nil {
				ink = pal.meta
			}
			words := said(r.Say)
			if words == "" && now != nil {
				words = cmp.Or(now.text, "working")
				if now.current.Key != "" {
					words = "Working" // its step says the rest
				}
			}
			top := ui.Row().Key("top").Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Center))
			var line ui.Element
			top.Children(func() {
				line = ui.Row().Group().Label(words)
				if now != nil && !t.Waiting {
					ui.Spacer()
					a.liveTrace(t.ID)
				}
			})
			line.Style(
				s.Shrink(1), s.MinWidth(0), s.MaxWidth(s.Percent(100)), s.Height(24), s.Gap(10), s.Align(s.Center),
				s.Radius(rowR), s.Padding(0, 6), s.Margin(0, -6),
			)
			line.Children(func() {
				if len(r.Say) > 0 {
					sentence(r.Say, ink).Style(s.Shrink(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
				} else if now != nil {
					if now.current.Key == "" {
						stamp(now.stamp, false, 20)
					}
					ui.Text(words).Style(s.Shrink(1), s.MinWidth(0), s.FontSize(13), s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…"))
				}
				if r.Passed > 0 {
					ui.Text(fmt.Sprintf("%d passed", r.Passed)).Style(s.FontSize(13), s.TextColor(pal.active), s.SingleLine(true), s.NoShrink(true))
				}
				if r.Failed > 0 {
					ui.Text(fmt.Sprintf("%d failed", r.Failed)).Style(s.FontSize(13), s.TextColor(pal.failInk()), s.SingleLine(true), s.NoShrink(true))
				}
				switch {
				case now != nil && now.since > 0:
					clockInk := pal.amber
					if t.Waiting {
						clockInk = pal.meta
					}
					liveClock(now.since, 13, clockInk)
				case now == nil && r.MS > 0 && !r.Live:
					ui.Text(stepSecs(r.MS)).Style(s.Font(machine), s.FontSize(secondary), s.FontWeight(s.Light), s.TextColor(pal.faint),
						s.GroupHover(s.TextColor(pal.meta)), s.SingleLine(true), s.NoShrink(true))
				}
				if !listed {
					return
				}
				turn := s.Of()
				if !stillNow() {
					turn = ui.Animate(&ui.Transition{Animation: folding, Pose: true})
				}
				ui.Box().Style(s.Width(9), s.Height(9), s.NoShrink(true), s.Rotate(map[bool]float32{true: 90, false: 0}[open]), turn).Children(func() {
					icon("chevron", 9, pal.faint)
				})
			})
			if listed {
				list.toggle(line.Role(ui.RoleButton).Expanded(open), func() {
					a.expanded[key] = !open
					if often("work-line") {
						a.instant = true
					}
					a.bump()
				})
			}
			if open {
				a.stepList(r, steps, now, t, list)
			}
		})
		// What the tools showed the model stays in view, even while their steps are folded.
		a.pictures(r.Images, t)
	})
}

// liveTrace is what the turn under way streams, over the last ten minutes, at the end of its live
// line; a narrow pane leaves the line to its words.
func (a *app) liveTrace(tab string) {
	ui.DynamicOn(func() int64 {
		a.bothRev()
		if t := a.o.tab(tab); t != nil && t.Trace != nil {
			return t.Trace.At
		}
		return 0
	}, func(int64) {
		if t := a.o.tab(tab); t != nil && (a.paneWidth() == 0 || a.paneWidth() >= 620) {
			trace(t.Trace, p().amber, true, 120, 18)
		}
	})
}

// sentence draws a work line's words: plain spans in Orb Sans 13, a named file, command, pattern
// or tool in Term Curly meta. The words brighten to meta under the pointer.
func sentence(say []Span, ink s.Color) ui.Element {
	pal := p()
	return ui.RichText(func() {
		for _, sp := range say {
			e := ui.Text(sp.Text)
			if sp.Code {
				e.Style(s.Font(machine), s.FontSize(secondary), s.TextColor(pal.meta))
			}
		}
	}).Style(s.FontSize(13), s.TextColor(ink), s.GroupHover(s.TextColor(pal.meta)), ui.Animate(&ui.Transition{Animation: hovering, Colors: true}))
}

// stepList is a run's steps, opened under its work line on a block one fill step up: the labelled
// run timeline across its top when there are two steps or more, one saying no more than its row
// (承認 at its end when the run finished and its last test run passed with none failing), then one
// row per step, each opening to what it was given and returned. Live, the timeline grows from the
// first step, the last finished steps lead to the one under way, and what runs beside it follows.
func (a *app) stepList(r Row, done []Action, now *underWay, t *Tab, list *transcriptList) {
	pal := p()
	key := t.ID + "\x00" + r.Key
	timed := runSteps(r)
	approved := now == nil && !r.Live && r.Passed > 0 && r.Failed == 0
	lined := len(timed) > 1 || now != nil && len(timed) > 0
	ui.Column().Key("steps").Style(s.Width(s.Fill), s.Padding(12, 14, 10, 14), s.Radius(pane), s.Background(pal.float()), s.Gap(2), foldIn()).Children(func() {
		if lined || approved {
			ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Start), s.Margin(0, 0, 6, 0)).Children(func() {
				if lined {
					last := r.Actions[len(r.Actions)-1]
					runTimeline(key, timed, now == nil && !r.Live, last.Failed, pal.float())
				} else {
					ui.Spacer()
				}
				if approved {
					stamp("approved", false, 20)
				}
			})
		}
		// more is the quiet line that unfolds what a list leaves out.
		more := func(key, words string) {
			fold := ui.Row().Key(key).Group().Role(ui.RoleButton).Style(
				s.AlignSelf(s.Start), s.Height(28), s.Gap(8), s.Align(s.Center), s.Radius(rowR), s.Padding(0, 6), s.Margin(0, -6),
			).Children(func() {
				ui.Text(words).Style(s.FontSize(13), s.TextColor(pal.faint), s.GroupHover(s.TextColor(pal.meta)), s.SingleLine(true))
				icon("chevron", 9, pal.faint)
			})
			list.toggle(fold, func() {
				a.expanded[key] = true
				a.bump()
			})
		}
		shown := foldedSteps(done, now != nil, a.expanded[key+"\x00earlier"])
		if folded := len(done) - len(shown); folded > 0 {
			words := fmt.Sprintf("%d %s", folded, plural(folded, "earlier step", "earlier steps"))
			if now != nil {
				words = fmt.Sprintf("+%d earlier", folded)
			}
			more(key+"\x00earlier", words)
		}
		for _, x := range shown {
			a.action(x, t, list)
		}
		if now == nil {
			return
		}
		// The step under way, or, once some are done, what goes on between two of them.
		running := func(pr liveProcess) {
			if !pr.step() {
				a.besideRow(pr, t, list)
				return
			}
			a.action(Action{Key: pr.Key, Did: pr.Verb, Target: pr.Target, Live: true, Started: pr.Started}, t, list)
		}
		if now.current.Key != "" {
			running(now.current)
		} else if len(r.Say) > 0 && now.text != "" {
			if i := slices.IndexFunc(r.Actions, func(x Action) bool { return x.Live }); i >= 0 {
				x := r.Actions[i] // a thought, which opens to its text so far
				x.Did, x.Target = now.text, ""
				a.action(x, t, list)
			} else {
				stepRow(Action{Did: now.text, Live: true}, false)
			}
		}
		beside := now.beside
		if n := len(beside) - besideFold; n > 0 && !a.expanded[key+"\x00beside"] {
			beside = beside[n:]
			more(key+"\x00beside", fmt.Sprintf("+%d more", n))
		}
		for _, pr := range beside {
			running(pr)
		}
	})
}

// stepFold is how many steps a finished step list shows before it folds the earlier ones, liveFold
// how many finished ones lead to the step under way, and besideFold how many rows show of what
// runs beside it.
const stepFold, liveFold, besideFold = 8, 4, 4

// foldedSteps are the finished steps a step list shows: all of a run of 8 or fewer, or once
// unfolded; else the last 8, the earlier ones behind "N earlier steps", where a failed step never
// hides. Live, the last 4, so the list keeps its height, the line counting what failed. One step
// alone never folds: its row takes the room of the words that would hide it.
func foldedSteps(steps []Action, live, unfolded bool) []Action {
	fold := stepFold
	if live {
		fold = liveFold
	}
	if unfolded || len(steps) <= fold+1 || !live && slices.ContainsFunc(steps[:len(steps)-fold], func(x Action) bool { return x.Failed }) {
		return steps
	}
	return steps[len(steps)-fold:]
}

var diffCounts = regexp.MustCompile(`^\+(\d+)\s+[-−](\d+)$`)

// stepRow is a step of the opened list: its verb in Orb Sans faint, its target in Term Curly (a
// thought's title in Orb Sans), its result (diff counts in their colours, 失敗 and the error in
// crimson when it failed) and its duration in Light numerals. Under way it is 作業中, the step in
// the present in Term Curly (`running go test ./...`), and its own time in amber.
func stepRow(x Action, open bool) ui.Element {
	pal := p()
	mono := s.Font(machine)
	if x.Live {
		words := strings.Join(nonEmpty(presentVerb(x.Did), x.Target), " ")
		return ui.Row().Style(s.Width(s.Fill), s.Height(24), s.Gap(10), s.Align(s.Center), s.Radius(rowR), s.Padding(0, 6), s.Margin(0, -6)).Children(func() {
			stamp("working", false, 18)
			ui.Text(words).Style(mono, s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(secondary), s.TextColor(pal.fg), s.SingleLine(true), s.Ellipsis("…")).Tooltip(words)
			if x.Started > 0 {
				liveClock(x.Started, secondary, pal.amber)
			}
		})
	}
	targetInk := pal.mute
	if open {
		targetInk = pal.fg
	}
	return ui.Row().Style(s.Width(s.Fill), s.Height(24), s.Gap(14), s.Align(s.Center), s.Radius(rowR), s.Padding(0, 6), s.Margin(0, -6)).Children(func() {
		ui.Text(x.Did).Style(s.Width(64), s.FontSize(secondary), s.TextColor(pal.faint), s.SingleLine(true), s.Ellipsis("…"), s.NoShrink(true))
		target := ui.Text(x.Target).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(secondary), s.TextColor(targetInk), s.SingleLine(true), s.Ellipsis("…"))
		if x.Verb != "thought" {
			target.Style(mono)
		}
		target.Tooltip(x.Target)
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true), s.MaxWidth(s.Percent(40))).Children(func() {
			res := strings.TrimSpace(x.Result)
			switch {
			case x.Failed:
				stamp("failed", false, 18)
				if res != "" {
					ui.Text(res).Style(mono, s.Shrink(1), s.MinWidth(0), s.FontSize(secondary), s.TextColor(pal.failInk()), s.SingleLine(true), s.Ellipsis("…"))
				}
			default:
				if m := diffCounts.FindStringSubmatch(res); m != nil {
					ui.Text("+"+m[1]).Style(mono, s.FontSize(secondary), s.TextColor(pal.plus), s.SingleLine(true))
					ui.Text("−"+m[2]).Style(mono, s.FontSize(secondary), s.TextColor(pal.minus), s.SingleLine(true))
				} else if res != "" {
					ui.Text(res).Style(mono, s.Shrink(1), s.MinWidth(0), s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true), s.Ellipsis("…"))
				}
			}
		})
		ui.Row().Style(s.Width(48), s.Justify(s.End), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			if x.MS != nil {
				numeral(stepSecs(*x.MS), secondary, pal.faint)
			}
		})
	})
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
