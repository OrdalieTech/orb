package main

import (
	"cmp"
	"fmt"
	"math"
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

// overviewScreen draws every open agent conversation as a live streaming card grid,
// matching the Android & Web Overview grids with keyboard navigation, drag-to-reorder, and pinch-back.
func overviewState(t Tab) string {
	if t.Ask != nil {
		return "Needs you"
	}
	if t.Busy || t.Streaming {
		return "Running"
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

func (a *app) overviewScreen() {
	c := ui.Current()
	pal := p()
	ui.Shortcut(0, ui.KeyEscape, func() { a.overview = false; a.bump() })

	// Always follow exact Top Bar workspace/tab order so tiles match the Top Bar 1:1.
	tabs := a.orderedTabs()
	counts := overviewCounts(tabs)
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
		ui.Row().Style(style.Width(style.Fill), style.Height(max(tb.Height, 44)), style.Padding(0, right, 0, left), style.Gap(8), style.Align(style.Center)).DragWindow().Children(func() {
			if press(hover(ui.Row().Style(style.Height(28), style.Padding(0, 8), style.Radius(6), style.Align(style.Center)), pal.hover).Children(func() {
				wordmark(pal.fg)
			}).Tooltip("Home")) {
				a.overview = false
				a.show("")
			}
			if showFilters {
				for _, key := range []string{"", "Running", "Needs you"} {
					bg, fg := pal.bg, pal.mute
					switch {
					case a.overviewFilter == key:
						bg, fg = pal.violet, pal.bg
					case counts[key] == 0:
						fg = pal.meta
					case key == "Needs you":
						fg = pal.amber
					case key == "Running":
						fg = pal.active
					}
					b := ui.Row().Key("filter:"+key).Style(style.Height(28), style.Padding(0, 10), style.Radius(soft), style.Background(bg), style.Align(style.Center)).Children(func() {
						ui.Textf("%s %d", cmp.Or(key, "All"), counts[key]).Style(style.FontSize(12), style.FontWeight(style.Weight(strong)), style.TextColor(fg), style.SingleLine(true))
					})
					if counts[key] > 0 && press(b) {
						a.overviewFilter = key
						a.bump()
					}
				}
			}
			ui.Spacer()
			if press(hover(ui.Row().Style(style.Width(28), style.Height(28), style.Radius(6), style.Justify(style.Center), style.Align(style.Center)), pal.hover).Children(func() {
				ui.Text("+").Style(style.FontSize(17), style.TextColor(pal.mute))
			}).Tooltip("New session  " + keys("N"))) {
				a.overview = false
				a.newSession()
			}
			if press(hover(ui.Row().Style(style.Height(28), style.Padding(0, 8), style.Radius(6), style.Align(style.Center)), pal.hover).Children(func() {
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
			ui.Column().Style(style.Width(style.Fill), style.MaxWidth(1360), style.Margin(0, style.AutoMargin), style.Gap(16), style.Padding(20, 24, 36)).Children(func() {
				ui.Box().Style(style.Width(style.Fill), style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(12)).Children(func() {
					for idx, t := range tabs {
						if a.overviewFilter == "" || overviewState(t) == a.overviewFilter {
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
	active := t.ID == a.tab
	bg := pal.raised
	if active {
		bg = pal.recessed
	}
	if t.Ask != nil {
		bg = pal.raised.Mix(pal.amber, 0.11)
	}
	card := ui.Column().Key("ov:"+t.ID).Style(style.Height(cardH), style.Padding(10, 12), style.Gap(6), style.Radius(soft), style.Background(bg), style.Overflow(style.Clip))
	if t.Asleep {
		card.Style(ui.LiveOpacity(0.72))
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
		ui.Row().Style(style.Width(style.Fill), style.Gap(7), style.Align(style.Center)).Children(func() {
			agentSignal(t.Busy || t.Streaming, t.Ask != nil)
			ui.Text(cmp.Or(t.Title, "new session")).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(13), style.FontWeight(style.Weight(strong)), style.TextColor(pal.fg), style.SingleLine(true))
			if press(ui.Row().Style(style.Width(18), style.Height(18), style.Radius(4), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
				ui.Text("×").Style(style.FontSize(13), style.TextColor(pal.meta))
			}).Tooltip("Close · it runs on")) {
				a.close(t.ID)
			}
		})

		previewInk := pal.mute
		if t.Ask != nil {
			previewInk = pal.amber
		}
		preview := func() string {
			if t.Ask != nil {
				return cmp.Or(t.Ask.Title, t.Ask.Message, "waiting for approval")
			}
			_ = o.rowRevision(t.ID).Get()
			rows := o.rows[t.ID]
			if text := overviewTail(rows); text != "" {
				return text
			}
			if t.Busy {
				return cmp.Or(tabBusyLabel(t, rows), "working…")
			}
			if t.Asleep {
				return "asleep"
			}
			return "ready"
		}
		maxLines := 9
		if cardH <= 176 {
			maxLines = 6
		}
		if cardH <= 148 {
			maxLines = 4
		}
		tail := ui.Column().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.Justify(style.End), style.Overflow(style.Clip))
		tail.Children(func() {
			ui.Text(preview).Style(style.MaxWidth(style.Percent(100)), style.FontSize(11.5), style.LineHeight(1.42), style.TextColor(previewInk), style.MaxLines(maxLines))
		})

		ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
			where(o.hue(t.Peer), false, false, pal.mute)
			ui.Text(t.Where).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(11), style.TextColor(pal.meta), style.SingleLine(true), style.Ellipsis("…"))
			var parts []string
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
