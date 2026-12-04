package main

import (
	"cmp"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// overviewAnim is the crisp ease-out curve shared by the Overview grid and workspace handoff.
var overviewAnim = ui.Animation{Duration: 220 * time.Millisecond, Ease: easeOut}

// onPinch handles continuous macOS/Wayland trackpad magnification (ui.InputZoom).
// Pinching inward shrinks the workspace 1:1 into the Agent Overview grid; pinching outward in
// Overview zooms back into the active conversation.
func (a *app) onPinch(ev ui.InputEvent) {
	if ev.Kind != ui.InputZoom || ev.Scale <= 0 {
		return
	}
	// Ignore pinches while a blocking modal, viewer, terminal, or settings screen is open.
	if a.picker != nil || a.palette || a.exploring != "" || a.model != "" || a.rename != nil || a.viewing[0] != "" || len(a.stack) > 0 {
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
	a.pinchScale = min(max(a.pinchScale*ev.Scale, 0.55), 1.55)
	a.pinchAt = now

	if !a.overview && a.pinchScale <= 0.78 {
		a.overview = true
		a.pinchScale = 1
		a.pinchCool = now.Add(380 * time.Millisecond)
		return
	}
	if a.overview && a.pinchScale >= 1.24 {
		a.overview = false
		a.pinchScale = 1
		a.pinchCool = now.Add(380 * time.Millisecond)
	}
}

// settlePinch springs an uncommitted pinch smoothly back to 1.0 once the user lifts their fingers.
func (a *app) settlePinch(c *ui.Context) float32 {
	if a.pinchScale == 0 {
		a.pinchScale = 1
	}
	if a.pinchScale != 1 {
		const idle = 150 * time.Millisecond
		if elapsed := time.Since(a.pinchAt); elapsed >= idle {
			a.pinchScale = 1
		} else {
			c.After(idle - elapsed + 10*time.Millisecond)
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

// overviewScreen draws every open agent conversation as a live streaming card grid,
// matching the Android & Web Overview grids with keyboard navigation, drag-to-reorder, and pinch-back.
func (a *app) overviewScreen(c *ui.Context) {
	o, pal := a.o, p(c)
	c.OnShortcut(0, ui.KeyEscape, func() { a.overview = false })

	// Always follow exact tab order so tiles never jump around while agents start/stop working.
	tabs := o.state.Tabs
	cardH := overviewCardHeight(len(tabs))

	tb := c.TitleBar()
	left, right := float32(16), float32(16)
	if tb.Left > 0 {
		left = tb.Left + 16
	}
	if tb.Right > 0 {
		right = tb.Right + 12
	}

	ui.Column(c).Fill().Background(pal.bg).Transition(ui.ElementTransition{
		Enter:     &ui.Motion{Scale: 1.05, Opacity: 0},
		Exit:      &ui.Motion{Scale: 1.04, Opacity: 0},
		Animation: &overviewAnim,
	}).Children(func() {
		// Minimal window titlebar: ORB (Home), compact +, and quiet Esc.
		ui.Row(c).FillWidth().Height(max(tb.Height, 44)).Padding(0, right, 0, left).Gap(8).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.rule.Alpha(0.65)).DragWindow().Children(func() {
			if press(hover(ui.Row(c).Height(28).Padding(0, 8).Radius(6).AlignItems(ui.Center), pal.hover).Children(func() {
				stretch(c, "ORB", 15, pal.fg, 1)
			}).Tooltip("Home")) {
				a.overview = false
				a.show("")
			}
			ui.Spacer(c)
			if press(hover(ui.Row(c).Size(28, 28).Radius(6).Justify(ui.Center).AlignItems(ui.Center), pal.hover).Children(func() {
				ui.Text(c, "+").FontSize(17).TextColor(pal.mute)
			}).Tooltip("New session  " + keys("N"))) {
				a.overview = false
				a.newSession()
			}
			if press(hover(ui.Row(c).Height(28).Padding(0, 8).Radius(6).AlignItems(ui.Center), pal.hover).Children(func() {
				ui.Text(c, "Esc").FontSize(11.5).TextColor(pal.meta).SingleLine()
			}).Tooltip("Close overview  Esc")) {
				a.overview = false
			}
		})

		w, _ := c.Size()
		cols := 3
		switch {
		case w < 640:
			cols = 1
		case w < 980:
			cols = 2
		case w >= 1400:
			cols = 4
		}

		ui.Scroll(c.Key("in:overview")).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().MaxWidth(1360).Margin(0, ui.Auto).Padding(20, 24, 36).Gap(16).Children(func() {
				ui.Grid(c).FillWidth().Columns(cols).Gap(12).Children(func() {
					for idx, t := range tabs {
						a.overviewCard(c, t, idx, cardH)
					}
				})
			})
		})
	})
}

func (a *app) overviewCard(c *ui.Context, t Tab, idx int, cardH float32) {
	o, pal := a.o, p(c)
	active := t.ID == a.tab
	bg := pal.raised
	if active {
		bg = pal.recessed
	}
	card := ui.Column(c.Key("ov:"+t.ID)).Height(cardH).Padding(10, 12).Gap(6).Radius(8).
		Background(bg).Border(1, pal.rule.Alpha(0.75)).Clip()
	if t.Asleep {
		card.Opacity(0.72)
	}
	card.Drag(overviewDrag{tab: t.ID})
	if v, ok := ui.DragOver[overviewDrag](card); ok && v.tab != t.ID {
		card.Background(pal.hover)
	}
	if v, ok := ui.Drop[overviewDrag](card); ok && v.tab != t.ID {
		a.moveTab(v.tab, idx)
	}
	hovered := card.Hovered()
	hover(card, pal.hover)
	card.ContextMenu(func(m *ui.Menu) {
		if m.Item("Open").Chosen() {
			a.overview = false
			a.show(t.ID)
		}
		if m.Item("Open in split right").Chosen() {
			a.overview = false
			a.place(a.active, "right", t.ID, false)
		}
		if m.Item("Rename…").Chosen() {
			a.overview = false
			a.renameTab(t)
		}
		if m.Item("Close").Shortcut(cmd, ui.KeyW).Chosen() {
			a.close(t.ID)
		}
	})
	card.Children(func() {
		// Slim 1-line header: channel pip + title + monochrome loader if busy + quiet hover ×.
		ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Children(func() {
			where(c, o.hue(t.Peer), false, t.Ask != nil, map[bool]ui.Color{true: pal.fg, false: pal.mute}[active])
			ui.Text(c, cmp.Or(t.Title, "new session")).Grow(1).Basis(0).MinWidth(0).FontSize(13).FontWeight(strong).TextColor(pal.fg).SingleLine()
			if t.Busy {
				telemetryLoader(c, pal.mute, 12, 9)
			}
			if hovered {
				if press(ui.Row(c).Size(18, 18).Radius(4).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "×").FontSize(13).TextColor(pal.meta)
				}).Tooltip("Close · it runs on")) {
					a.close(t.ID)
				}
			}
		})

		// Live transcript tail directly on pal.raised (~80% of the tile is readable live text).
		preview := overviewTail(o.rows[t.ID])
		if preview == "" {
			switch {
			case t.Ask != nil:
				preview = cmp.Or(t.Ask.Title, "waiting for approval")
			case t.Busy:
				preview = cmp.Or(tabBusyLabel(t, o.rows[t.ID]), "working…")
			case t.Asleep:
				preview = "asleep"
			default:
				preview = "ready"
			}
		}
		maxLines := 9
		if cardH <= 176 {
			maxLines = 6
		}
		if cardH <= 148 {
			maxLines = 4
		}
		tail := ui.Column(c).Grow(1).Basis(0).FillWidth().Justify(ui.End).Clip()
		tail.Children(func() {
			ui.Text(c, preview).MaxWidthPercent(100).FontSize(11.5).LineHeight(1.42).TextColor(pal.mute).MaxLines(maxLines)
		})

		// Ultra-minimal 1-line footer: left "asks" when asking; right tokens + pct + 24px hairline bar.
		if t.Ask != nil || t.Tokens > 0 || t.Context > 0 {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				if t.Ask != nil {
					ui.Text(c, "asks").FontSize(10.5).FontWeight(medium).TextColor(rupture).SingleLine()
				}
				ui.Spacer(c)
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
					ui.Text(c, strings.Join(parts, " · ")).FontSize(10.5).TextColor(ink).SingleLine()
				}
				if t.Context > 0 {
					fillInk := pal.mute
					if t.Context > 0.8 {
						fillInk = rupture
					}
					pct := min(max(t.Context, 0), 1)
					ui.Box(c).Width(24).Height(2).Radius(1).Background(pal.rule).Clip().Children(func() {
						ui.Box(c).Width(float32(24 * pct)).Height(2).Background(fillInk)
					})
				}
			})
		}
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

// overviewButton draws the quiet 4-square grid icon in the title bar.
func (a *app) overviewButton(c *ui.Context) {
	pal := p(c)
	ink := pal.meta
	if a.overview {
		ink = pal.fg
	}
	btn := hover(ui.Row(c).Size(28, 28).Radius(6).Justify(ui.Center).AlignItems(ui.Center), pal.hover)
	if a.overview {
		btn.Background(pal.recessed)
	}
	btn.Children(func() {
		ui.Box(c).Size(12, 12).Draw(func(pt *ui.Painter, r ui.Rect) {
			s := float32(4.5)
			gap := r.W - 2*s
			for _, off := range [][2]float32{{0, 0}, {s + gap, 0}, {0, s + gap}, {s + gap, s + gap}} {
				cell := ui.Rect{X: r.X + off[0], Y: r.Y + off[1], W: s, H: s}
				if a.overview {
					pt.Fill(cell, ink, 1)
				} else {
					pt.Stroke(cell, ink, 1.2, 1)
				}
			}
		})
	})
	if press(btn.Tooltip("Overview · live agent grid  " + keys("G") + " · pinch")) {
		a.overview = !a.overview
		a.pinchScale = 1
	}
}
