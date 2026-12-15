package main

import (
	"cmp"
	"fmt"
	"math"
	"path"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// overviewAnim is the crisp ease-out curve shared by the Overview grid and workspace handoff.
var overviewAnim = ui.Animation{Duration: 220 * time.Millisecond, Ease: easeOut}

// onPinch handles continuous macOS/Wayland trackpad magnification.
// Pinching inward shrinks the workspace 1:1 into the Agent Overview grid; pinching outward in
// Overview zooms back into the active conversation.
func (a *app) onPinch(scale float32) {
	if scale <= 0 {
		return
	}
	// Ignore pinches while a blocking modal, viewer, terminal, or settings screen is open.
	if a.picker != nil || a.palette || a.launcher.open || a.exploring != "" || a.model != "" || a.rename != nil || a.viewing[0] != "" || len(a.stack) > 0 {
		return
	}
	if a.active != nil && a.active.shell {
		return
	}
	if len(a.o.state.Tabs) == 0 && !a.overview {
		return
	}
	now := time.Now()
	if now.Before(a.pinchCool) {
		return
	}
	if a.pinchScale == 0 || now.Sub(a.pinchAt) > 220*time.Millisecond {
		a.pinchScale = 1
	}
	a.pinchScale = min(max(a.pinchScale*scale, 0.55), 1.55)
	a.pinchAt = now

	if !a.overview && a.pinchScale <= 0.78 {
		a.overview = true
		a.pinchScale = 1
		a.pinchCool = now.Add(380 * time.Millisecond)
		a.bump()
		return
	}
	if a.overview && a.pinchScale >= 1.24 {
		a.overview = false
		a.pinchScale = 1
		a.pinchCool = now.Add(380 * time.Millisecond)
		a.bump()
	}
}

// settlePinch springs an uncommitted pinch smoothly back to 1.0 once the user lifts their fingers.
func (a *app) settlePinch() float32 {
	c := ui.Current()
	if a.pinchScale == 0 {
		a.pinchScale = 1
	}
	if a.pinchScale != 1 {
		const idle = 150 * time.Millisecond
		if elapsed := time.Since(a.pinchAt); elapsed >= idle {
			a.pinchScale = 1
		} else {
			c.After(idle-elapsed+10*time.Millisecond, func() { a.bump() })
		}
	}
	return a.pinchScale
}

// overviewCardHeight scales tile height adaptively as the number of open tabs grows.
func overviewCardHeight(count int) float32 {
	switch {
	case count <= 4:
		return 220
	case count <= 8:
		return 176
	default:
		return 148
	}
}

// formatTokens formats a token count compactly: 850, 14.2k, 1.2M.
func formatTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

type overviewDrag struct {
	tab string
}

// orderedTabs returns open tabs in the exact visual order of the Top Bar workspaces
// (including after drag-reordering, splitting, detaching, or unsplitting), followed by any
// tab in o.state.Tabs not currently attached to a workspace.
func (a *app) orderedTabs() []Tab {
	o := a.o
	if o == nil || len(o.state.Tabs) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(o.state.Tabs))
	out := make([]Tab, 0, len(o.state.Tabs))
	for _, ws := range a.workspaces {
		if ws == nil || ws.root == nil {
			continue
		}
		for _, pane := range ws.root.tiles(nil) {
			if pane.shell || pane.tab == "" || isClientTab(pane.tab) || seen[pane.tab] {
				continue
			}
			if t := o.tab(pane.tab); t != nil {
				out = append(out, *t)
				seen[pane.tab] = true
			}
		}
	}
	for _, t := range o.state.Tabs {
		if !seen[t.ID] {
			out = append(out, t)
			seen[t.ID] = true
		}
	}
	return out
}

// overviewTurnInfo extracts key operational signals from a tab's latest turn without extra RPCs.
type overviewTurnInfo struct {
	finished   bool   // latest turn completed with assistant output or actions
	failed     int    // failed tool count in the latest turn
	work       string // compact action summary (e.g. "2 reads · 3 edits")
	liveStep   string // active tool/subagent target when running
	answer     string // final assistant answer excerpt
	hasContent bool
}

func overviewTurn(t Tab, rows []Row) overviewTurnInfo {
	var info overviewTurnInfo
	if len(rows) > 0 {
		info.hasContent = true
	}
	// Scan from the last user message forward so work/failed/answer describe the latest turn.
	turnStart := 0
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].Kind == "you" {
			turnStart = i + 1
			break
		}
	}
	var answerParts []string
	for _, r := range rows[turnStart:] {
		switch r.Kind {
		case "run":
			info.failed += r.Failed
			if r.What != "" {
				info.work = r.What
			}
			if r.Live && r.Now != "" {
				info.liveStep = r.Now
			}
		case "md":
			if r.Block != nil {
				if txt := strings.TrimSpace(blockToMarkdown(*r.Block)); txt != "" {
					answerParts = append(answerParts, txt)
				}
			}
		case "note":
			if txt := strings.TrimSpace(r.Text); txt != "" {
				answerParts = append(answerParts, txt)
			}
		case "peer":
			if r.Exchange != nil && r.Exchange.Live && r.Exchange.Who != "" {
				info.liveStep = r.Exchange.Who
			}
		}
	}
	if len(answerParts) > 0 {
		info.answer = excerptText(strings.Join(answerParts, "\n"), 360)
	}
	if !t.Busy && !t.Streaming && t.Ask == nil && !t.Asleep {
		if t.Unread > 0 || len(answerParts) > 0 || info.work != "" {
			info.finished = true
		}
	}
	if t.Busy || t.Streaming {
		if info.liveStep == "" {
			if act := collectTabActivity(&t, rows); len(act.Processes) > 0 {
				if len(act.Processes) > 1 {
					info.liveStep = fmt.Sprintf("%d running · %s", len(act.Processes), cmp.Or(act.Processes[0].Target, act.Processes[0].Verb))
				} else {
					p0 := act.Processes[0]
					info.liveStep = strings.Join(nonEmpty(p0.Verb, p0.Target), " · ")
				}
			} else if s := strings.TrimSpace(t.Status); s != "" {
				info.liveStep = s
			}
		}
	}
	return info
}

func shortOverviewModel(raw string) string {
	if raw == "" {
		return ""
	}
	if _, id, ok := strings.Cut(raw, "/"); ok {
		return id
	}
	return raw
}

func overviewFolder(cwd string) string {
	clean := strings.TrimRight(strings.TrimSpace(cwd), "/")
	if clean == "" || clean == "/" {
		return ""
	}
	return path.Base(clean)
}

func overviewState(t Tab) string {
	if t.Ask != nil {
		return "Needs you"
	}
	if t.Busy || t.Streaming {
		return "Running"
	}
	return "Idle"
}

func overviewStateWithRows(t Tab, rows []Row) string {
	if s := overviewState(t); s != "Idle" {
		return s
	}
	if overviewTurn(t, rows).finished {
		return "Done"
	}
	return "Idle"
}

func overviewCounts(tabs []Tab) map[string]int {
	counts := map[string]int{"": len(tabs)}
	for _, t := range tabs {
		counts[overviewState(t)]++
	}
	return counts
}

func overviewCountsWithRows(tabs []Tab, rowsByTab map[string][]Row) map[string]int {
	counts := map[string]int{"": len(tabs)}
	for _, t := range tabs {
		counts[overviewStateWithRows(t, rowsByTab[t.ID])]++
	}
	return counts
}

func (a *app) overviewScreen() {
	c := ui.Current()
	pal := p()
	ui.Shortcut(0, ui.KeyEscape, func() { a.overview = false; a.bump() })

	// Always follow exact Top Bar workspace/tab order so tiles match the Top Bar 1:1.
	tabs := a.orderedTabs()
	counts := overviewCountsWithRows(tabs, a.o.rows)
	tb := c.TitleBar().Get()
	left, right := float32(16), float32(16)
	if tb.Left > 0 {
		left = tb.Left + 16
	}
	if tb.Right > 0 {
		right = tb.Right + 12
	}
	showFilters := len(tabs) > 1 && c.Size().Get().Width-left-right >= 450
	if !showFilters || counts[a.overviewFilter] == 0 {
		a.overviewFilter = ""
	}
	cardH := overviewCardHeight(counts[a.overviewFilter])

	ui.Column().Style(
		style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.bg),
	).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(max(tb.Height, 44)), style.Padding(0, right, 0, left), style.Gap(6), style.Align(style.Center)).DragWindow().Children(func() {
			if press(hover(ui.Row().Style(style.Height(28), style.Padding(0, 8), style.Align(style.Center)), pal.hover).Children(func() {
				wordmark(pal.fg)
			}).Tooltip("Home")) {
				a.overview = false
				a.show("")
			}
			if showFilters {
				for _, key := range []string{"", "Running", "Needs you", "Done"} {
					bg, fg := pal.bg, pal.mute
					switch {
					case a.overviewFilter == key:
						bg, fg = pal.fg, pal.bg
					case counts[key] == 0:
						fg = pal.meta.Alpha(0.55)
					case key == "Needs you":
						fg = rupture
					case key == "Running":
						fg = pal.fg
					case key == "Done":
						fg = pal.active
					}
					b := ui.Row().Key("filter:"+key).Style(style.Height(26), style.Padding(0, 9), style.Background(bg), style.Align(style.Center)).Children(func() {
						ui.Textf("%s %d", cmp.Or(key, "All"), counts[key]).Style(style.FontSize(12), style.FontWeight(style.Weight(strong)), style.LetterSpacing(-0.15), style.TextColor(fg), style.SingleLine(true))
					})
					if counts[key] > 0 && press(b) {
						a.overviewFilter = key
						a.bump()
					}
				}
			}
			ui.Spacer()
			if press(hover(ui.Row().Style(style.Width(28), style.Height(28), style.Justify(style.Center), style.Align(style.Center)), pal.hover).Children(func() {
				ui.Text("+").Style(style.FontSize(17), style.TextColor(pal.mute))
			}).Tooltip("New session  " + keys("N"))) {
				a.overview = false
				a.newSession()
			}
			if press(hover(ui.Row().Style(style.Height(28), style.Padding(0, 8), style.Align(style.Center)), pal.hover).Children(func() {
				ui.Text("Esc").Style(style.FontSize(11.5), style.TextColor(pal.meta), style.SingleLine(true))
			}).Tooltip("Close overview  Esc")) {
				a.overview = false
			}
		})

		w := c.Size().Get().Width
		cols := 3
		switch {
		case w < 640:
			cols = 1
		case w < 980:
			cols = 2
		case w >= 1400:
			cols = 4
		}

		ui.ScrollView().Key("in:overview").TrackScroll(a.scrollFor("overview")).Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.MaxWidth(1360), style.Margin(0, style.AutoMargin), style.Gap(16), style.Padding(16, 24, 36)).Children(func() {
				ui.Box().Style(style.Width(style.Fill), style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(12)).Children(func() {
					for idx, t := range tabs {
						if a.overviewFilter == "" || overviewStateWithRows(t, a.o.rows[t.ID]) == a.overviewFilter {
							a.overviewCard(t, idx, cardH)
						}
					}
				})
			})
		})
	})
}

func (a *app) overviewCard(t Tab, idx int, cardH float32) {
	o, pal := a.o, p()
	rows := o.rows[t.ID]
	info := overviewTurn(t, rows)
	state := overviewStateWithRows(t, rows)
	active := t.ID == a.tab
	peerColor := hue(o.hue(t.Peer), pal.fg)

	bg := pal.raised
	border := style.Transparent
	switch state {
	case "Needs you":
		border = rupture
	case "Running":
		border = peerColor
	case "Done":
		if t.Unread > 0 {
			border = pal.active
		}
	default:
		if active {
			border = pal.rule
		}
	}
	if active && state == "Idle" {
		bg = pal.recessed
	}
	card := ui.Column().Key("ov:"+t.ID).Style(
		style.Height(cardH), style.Padding(12, 14, 10, 14), style.Gap(6),
		style.BorderWidth(1), style.BorderColor(border), style.Background(bg), style.Overflow(style.Clip),
	)
	if t.Asleep {
		card.Style(ui.LiveOpacity(0.62))
	}
	card.Drag(overviewDrag{tab: t.ID})
	card.OnDrop(func(v overviewDrag, _ ui.Point) {
		if v.tab != t.ID {
			a.moveTab(v.tab, idx)
			a.bump()
		}
	})
	hover(card, pal.hover)
	card.ContextMenu(func(m *ui.Menu) {
		m.Item("Open").OnClick(func() {
			a.overview = false
			a.show(t.ID)
			a.bump()
		})
		m.Item("Open in split right").OnClick(func() {
			a.overview = false
			a.place(a.active, "right", t.ID, false)
			a.bump()
		})
		m.Item("Rename…").OnClick(func() {
			a.overview = false
			a.renameTab(t)
			a.bump()
		})
		m.Item("Close").Shortcut(cmd, ui.KeyW).OnClick(func() {
			a.close(t.ID)
			a.bump()
		})
	})
	card.Children(func() {
		// 1. Header: title + clear status stamp + close
		statusText := "ready"
		statusColor := pal.meta
		switch state {
		case "Needs you":
			statusText = "needs you"
			statusColor = rupture
		case "Running":
			statusText = "working"
			statusColor = peerColor
		case "Done":
			statusText = "✓ done"
			if t.Unread > 0 {
				statusText = fmt.Sprintf("✓ done · %d", t.Unread)
			}
			statusColor = pal.active
		default:
			if t.Asleep {
				statusText = "asleep"
			}
		}

		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(cmp.Or(t.Title, "new session")).Style(
				style.Grow(1), style.Basis(0), style.MinWidth(0),
				style.FontSize(14), style.FontWeight(style.Bold), style.LetterSpacing(-0.3),
				style.TextColor(pal.fg), style.SingleLine(true), style.Ellipsis("…"),
			)
			ui.Text(statusText).Style(
				style.FontSize(11), style.FontWeight(style.Bold), style.LetterSpacing(0.25),
				style.TextColor(statusColor), style.SingleLine(true), style.NoShrink(true),
			)
			if press(ui.Row().Style(style.Width(18), style.Height(18), style.Justify(style.Center), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				ui.Text("×").Style(style.FontSize(13), style.TextColor(pal.meta))
			}).Tooltip("Close")) {
				a.close(t.ID)
			}
		})

		// 2. Key info line: machine · folder · model
		whereLabel := cmp.Or(t.Where, device)
		folder := overviewFolder(t.CWD)
		model := shortOverviewModel(t.Model)
		ui.Row().Style(style.Width(style.Fill), style.Gap(5), style.Align(style.Center)).Children(func() {
			whereInk := pal.meta
			if t.Remote {
				whereInk = peerColor
			}
			ui.Text(whereLabel).Style(style.FontSize(10.5), style.FontWeight(style.Weight(medium)), style.LetterSpacing(0.3), style.TextColor(whereInk), style.SingleLine(true))
			metaParts := nonEmpty(folder, model)
			if len(metaParts) > 0 {
				ui.Text("· "+strings.Join(metaParts, " · ")).Style(
					style.Grow(1), style.Basis(0), style.MinWidth(0),
					style.FontSize(10.5), style.LetterSpacing(0.3), style.TextColor(pal.meta), style.SingleLine(true), style.Ellipsis("…"),
				)
			}
		})

		// 3. Body excerpt: question / live step + answer / final answer
		previewInk := pal.mute
		if state == "Needs you" {
			previewInk = rupture
		}
		preview := func() string {
			_ = o.rowRevision(t.ID).Get()
			liveRows := o.rows[t.ID]
			curInfo := overviewTurn(t, liveRows)
			if t.Ask != nil {
				return cmp.Or(strings.TrimSpace(t.Ask.Title), strings.TrimSpace(t.Ask.Message), "waiting for approval")
			}
			if state == "Running" {
				if curInfo.answer != "" {
					return curInfo.answer
				}
				if tail := overviewTail(liveRows); tail != "" {
					return tail
				}
				return cmp.Or(curInfo.liveStep, tabBusyLabel(t, liveRows), "working…")
			}
			if curInfo.answer != "" {
				return curInfo.answer
			}
			if text := overviewTail(liveRows); text != "" {
				return text
			}
			return ""
		}
		maxLines := 6
		if cardH <= 176 {
			maxLines = 4
		}
		if cardH <= 148 {
			maxLines = 3
		}
		tail := ui.Column().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.Justify(style.Start), style.Padding(2, 0, 0, 0), style.Overflow(style.Clip))
		tail.Children(func() {
			ui.Text(preview).Style(style.MaxWidth(style.Percent(100)), style.FontSize(12), style.LineHeight(1.42), style.TextColor(previewInk), style.MaxLines(maxLines))
		})

		// 4. Footer: last turn action/error summary on left, cost · tokens · context on right
		ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
			if info.failed > 0 {
				ui.Text(fmt.Sprintf("%d failed", info.failed)).Style(style.FontSize(10.5), style.FontWeight(style.Bold), style.TextColor(rupture), style.SingleLine(true))
			} else if info.liveStep != "" && state == "Running" {
				ui.Text(info.liveStep).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(10.5), style.FontWeight(style.Weight(medium)), style.TextColor(peerColor), style.SingleLine(true), style.Ellipsis("…"))
			} else if info.work != "" {
				ui.Text(info.work).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(10.5), style.TextColor(pal.meta), style.SingleLine(true), style.Ellipsis("…"))
			}
			ui.Spacer()
			var parts []string
			if t.Cost >= 0.01 {
				parts = append(parts, fmt.Sprintf("$%.2f", t.Cost))
			}
			if t.Tokens > 0 {
				parts = append(parts, formatTokens(t.Tokens))
			}
			if t.Context > 0 {
				parts = append(parts, fmt.Sprintf("%d%%", int(math.Round(t.Context*100))))
			}
			if len(parts) > 0 {
				ink := pal.meta
				if t.Context > 0.8 {
					ink = rupture
				}
				ui.Text(strings.Join(parts, " · ")).Style(style.FontSize(10.5), style.TextColor(ink), style.SingleLine(true))
			}
			if t.Context > 0 {
				gauge(t.Context, 0.8)
			}
		})
	})
	if press(card) {
		a.overview = false
		a.show(t.ID)
	}
}

// overviewTail builds a multi-line excerpt of the latest activity in a conversation.
func overviewTail(rows []Row) string {
	start := max(0, len(rows)-8)
	var out []string
	for _, r := range rows[start:] {
		switch r.Kind {
		case "you":
			if s := strings.TrimSpace(r.Text); s != "" {
				line, _, _ := strings.Cut(s, "\n")
				out = append(out, "› "+excerptText(line, 160))
			}
		case "md":
			if r.Block != nil {
				if s := strings.TrimSpace(blockToMarkdown(*r.Block)); s != "" {
					out = append(out, excerptText(s, 420))
				}
			}
		case "run":
			if r.What != "" {
				verb := "worked"
				if r.Live {
					verb = "working"
				}
				out = append(out, verb+" · "+r.What)
			} else if len(r.Actions) == 1 {
				a := r.Actions[0]
				out = append(out, excerptText(strings.TrimSpace(a.Verb+" "+a.Target), 140))
			}
		case "note":
			if s := strings.TrimSpace(r.Text); s != "" {
				out = append(out, excerptText(s, 200))
			}
		}
	}
	return strings.Join(out, "\n")
}

func excerptText(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxRunes {
		return string(r[:maxRunes]) + "…"
	}
	return s
}

// The nine cells fill in attention order: requests, active agents, then idle tabs.
func (a *app) overviewButton() {
	pal := p()
	counts := overviewCounts(a.o.state.Tabs)
	waiting, running := counts["Needs you"], counts["Running"]
	btn := hover(ui.Row().Style(style.Width(28), style.Height(28), style.Radius(6), style.Justify(style.Center), style.Align(style.Center)), pal.hover)
	if a.overview {
		btn.Style(style.Background(pal.recessed))
	}
	btn.Children(func() {
		ui.Box().Style(style.Width(16), style.Height(16)).Draw(func(pt *ui.Painter, r ui.Rect) {
			for i := range 9 {
				ink := pal.rule
				switch {
				case i < waiting:
					ink = pal.amber
				case i < waiting+running:
					ink = pal.active
				case i < counts[""]:
					ink = pal.meta
				}
				pt.Fill(ui.Rect{X: r.X + float32(i%3)*6, Y: r.Y + float32(i/3)*6, W: 4, H: 4}, ink, 0)
			}
		})
	})
	if press(btn.Tooltip(fmt.Sprintf("Overview  %s · %d running · %d need input", keys("G"), running, waiting))) {
		a.overview = !a.overview
		a.pinchScale = 1
	}
}
