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

// overviewScreen draws every open agent conversation as a live streaming card grid,
// matching the Android & Web Overview grids with keyboard navigation, drag-to-reorder, and pinch-back.
func (a *app) overviewScreen() {
	c := ui.Current()
	o, pal := a.o, p()
	ui.Shortcut(0, ui.KeyEscape, func() { a.overview = false; a.bump() })

	// Always follow exact tab order so tiles never jump around while agents start/stop working.
	tabs := o.state.Tabs
	cardH := overviewCardHeight(len(tabs))

	tb := c.TitleBar().Get()
	left, right := float32(16), float32(16)
	if tb.Left > 0 {
		left = tb.Left + 16
	}
	if tb.Right > 0 {
		right = tb.Right + 12
	}

	ui.Column().Style(
		style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.bg),
		style.Enter(style.Scale(1.05), style.Opacity(0)),
		style.Exit(style.Scale(1.04), style.Opacity(0)),
		ui.Animate(&ui.Transition{Animation: overviewAnim, Pose: true, Opacity: true}),
	).Children(func() {
		// Minimal window titlebar: ORB (Home), compact +, and quiet Esc.
		ui.Row().Style(style.Width(style.Fill), style.Height(max(tb.Height, 44)), style.Padding(0, right, 0, left), style.Gap(8), style.Align(style.Center), style.BorderColor(pal.rule.Alpha(0.65)), style.BorderWidth(0, 0, 1, 0)).DragWindow().Children(func() {
			if press(hover(ui.Row().Style(style.Height(28), style.Padding(0, 8), style.Radius(6), style.Align(style.Center)), pal.hover).Children(func() {
				stretch("ORB", 15, pal.fg, 1)
			}).Tooltip("Home")) {
				a.overview = false
				a.show("")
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

		ui.ScrollView().Key("in:overview").Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.MaxWidth(1360), style.Margin(0, style.AutoMargin), style.Gap(16), style.Padding(20, 24, 36)).Children(func() {
				ui.Box().Style(style.Width(style.Fill), style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(12)).Children(func() {
					for idx, t := range tabs {
						a.overviewCard(t, idx, cardH)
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
	// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(pal.rule.Alpha(0.75)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	card := ui.Column().Key("ov:"+t.ID).Style(style.Height(cardH), style.Padding(10, 12), style.Gap(6), style.Radius(8), style.Background(bg), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.75)), style.Overflow(style.Clip))
	if t.Asleep {
		// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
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
		// Slim 1-line header: channel pip + title + monochrome loader if busy + quiet hover ×.
		ui.Row().Style(style.Width(style.Fill), style.Gap(7), style.Align(style.Center)).Children(func() {
			where(o.hue(t.Peer), false, t.Ask != nil, map[bool]style.Color{true: pal.fg, false: pal.mute}[active])
			ui.Text(cmp.Or(t.Title, "new session")).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(13), style.FontWeight(style.Weight(strong)), style.TextColor(pal.fg), style.SingleLine(true))
			if t.Busy {
				telemetryLoader(pal.mute, 12, 9)
			}
			if press(ui.Row().Style(style.Width(18), style.Height(18), style.Radius(4), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
				ui.Text("×").Style(style.FontSize(13), style.TextColor(pal.meta))
			}).Tooltip("Close · it runs on")) {
				a.close(t.ID)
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
		tail := ui.Column().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.Justify(style.End), style.Overflow(style.Clip))
		tail.Children(func() {
			// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(preview).Style(style.MaxWidth(style.Percent(100)), style.FontSize(11.5), style.LineHeight(1.42), style.TextColor(pal.mute), style.MaxLines(maxLines))
		})

		// Ultra-minimal 1-line footer: left "asks" when asking; right tokens + pct + 24px hairline bar.
		if t.Ask != nil || t.Tokens > 0 || t.Context > 0 {
			ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
				if t.Ask != nil {
					ui.Text("asks").Style(style.FontSize(10.5), style.FontWeight(style.Weight(medium)), style.TextColor(rupture), style.SingleLine(true))
				}
				ui.Spacer()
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
					// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(strings.Join(parts, " · ")).Style(style.FontSize(10.5), style.TextColor(ink), style.SingleLine(true))
				}
				if t.Context > 0 {
					fillInk := pal.mute
					if t.Context > 0.8 {
						fillInk = rupture
					}
					pct := min(max(t.Context, 0), 1)
					// TODO(mygo 1.0): .Background(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Width(24), style.Height(2), style.Radius(1), style.Background(pal.rule), style.Overflow(style.Clip)).Children(func() {
						// TODO(mygo 1.0): .Width(float32(24 * pct)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Background(fillInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Style(style.Width(float32(24*pct)), style.Height(2), style.Background(fillInk))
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
func (a *app) overviewButton() {
	pal := p()
	ink := pal.meta
	if a.overview {
		ink = pal.fg
	}
	btn := hover(ui.Row().Style(style.Width(28), style.Height(28), style.Radius(6), style.Justify(style.Center), style.Align(style.Center)), pal.hover)
	if a.overview {
		btn.Style(style.Background(pal.recessed))
	}
	btn.Children(func() {
		feather(icGrid, 14, ink)
	})
	if press(btn.Tooltip("Overview · live agent grid  " + keys("G") + " · pinch")) {
		a.overview = !a.overview
		a.pinchScale = 1
	}
}
