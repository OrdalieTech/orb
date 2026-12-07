package main

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	carouselMinWidth  float32 = 1160
	carouselCenterMin float32 = 780
	carouselCenterMax float32 = 840
)

var carouselAnim = ui.Animation{Duration: 240 * time.Millisecond, Ease: easeOut}

// carouselActive reports whether the wide single-pane Horizontal Workspace Carousel ("Barillet")
// should be active for the current window width and workspace state.
func (a *app) carouselActive(winW float32) bool {
	if winW < carouselMinWidth || a.carouselOff || a.home || a.overview {
		return false
	}
	if len(a.workspaces) < 2 {
		return false
	}
	top := a.onScreen()
	return top != nil && top.leaf()
}

// workspaceStage renders either the exact full-width layout (narrow, split, Home, or disabled)
// or the centered single-pane Barillet carousel with live peeking left/right neighbor workspaces.
func (a *app) workspaceStage(top *tile) {
	c := ui.Current()
	ui.Dynamic(func() {
		winW := c.Size().Get().Width
		if !a.carouselActive(winW) {
			a.slideDir = 0
			ui.Column().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).Children(func() {
				a.layout(top, true, true)
			})
			return
		}
		a.renderCarousel(top, winW)
	})
}

func (a *app) renderCarousel(top *tile, winW float32) {
	pal := p()
	centerW := min(max(winW*0.58, carouselCenterMin), carouselCenterMax)
	peekW := max((winW-centerW)/2, 0)

	slide := a.slideDir
	a.slideDir = 0

	wsKey := "carousel-center"
	if a.activeWS >= 0 && a.activeWS < len(a.workspaces) {
		wsKey = "carousel-center-" + a.workspaces[a.activeWS].id
	}

	ui.Row().Key("carousel-stage").Style(
		style.Grow(1),
		style.Basis(0),
		style.Width(style.Fill),
		style.Background(pal.recessed),
		style.Overflow(style.Clip),
	).Children(func() {
		// Left peek margin (previous workspace)
		if a.activeWS > 0 {
			a.carouselPeek(a.activeWS-1, "left", peekW)
		} else {
			ui.Box().Key("carousel-empty-left").Style(style.Width(peekW), style.Height(style.Fill))
		}

		// Center stage (active workspace at ideal readable width, flanked by 1px hairline dividers)
		center := ui.Column().Key(wsKey).Style(
			style.Width(centerW),
			style.Height(style.Fill),
			style.Background(pal.bg),
			style.BorderWidth(0, 1, 0, 1),
			style.BorderColor(pal.rule.Alpha(0.75)),
			style.Overflow(style.Clip),
		)
		if slide != 0 {
			center.Style(
				style.Enter(style.X(float32(slide)*42)),
				ui.Animate(&ui.Transition{Animation: carouselAnim, Pose: true}),
			)
		}
		center.Children(func() {
			a.layout(top, true, true)
		})

		// Right peek margin (next workspace)
		if a.activeWS+1 < len(a.workspaces) {
			a.carouselPeek(a.activeWS+1, "right", peekW)
		} else {
			ui.Box().Key("carousel-empty-right").Style(style.Width(peekW), style.Height(style.Fill))
		}
	})
}

// carouselPeek renders a live, clickable preview of neighbor workspace wsIdx in the left or right margin.
func (a *app) carouselPeek(wsIdx int, side string, width float32) {
	if wsIdx < 0 || wsIdx >= len(a.workspaces) || width <= 0 {
		return
	}
	o, pal := a.o, p()
	ws := a.workspaces[wsIdx]
	panes := ws.root.tiles(nil)
	if len(panes) == 0 {
		return
	}
	pane := panes[0]

	title, subtitle, preview, hue, busy, asking, unread := a.carouselPeekMeta(pane, len(panes))
	chevron := "‹"
	if side == "right" {
		chevron = "›"
	}

	peek := ui.Column().Key("carousel-peek-"+side+"-"+ws.id).Style(
		style.Width(width),
		style.Height(style.Fill),
		style.Background(pal.bg),
		style.Padding(18, 18, 18, 18),
		style.Gap(12),
		style.Overflow(style.Clip),
		style.Cursor(style.CursorPointer),
		style.Opacity(0.46),
		style.Hover(style.Opacity(0.76)),
		ui.Animate(&ui.Transition{Animation: hovering, Opacity: true}),
	).Tooltip(fmt.Sprintf("Switch to %s (%d)", title, wsIdx+1))

	peek.Children(func() {
		// Header row: machine hue pip, title, live status badge, and quiet edge chevron
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			if side == "left" {
				ui.Text(chevron).Style(style.FontSize(14), style.TextColor(pal.meta), style.NoShrink(true))
			}
			where(hue, busy, asking, pal.mute)
			ui.Text(title).Style(
				style.Grow(1),
				style.Basis(0),
				style.MinWidth(0),
				style.FontSize(small),
				style.FontWeight(style.Weight(strong)),
				style.TextColor(pal.fg),
				style.SingleLine(true),
			)
			switch {
			case asking:
				ui.Text("asks").Style(style.FontSize(11), style.FontWeight(style.Weight(medium)), style.TextColor(rupture), style.NoShrink(true))
			case busy:
				ui.Text("live").Style(style.FontSize(11), style.TextColor(pal.meta), style.NoShrink(true))
			case unread > 0:
				ui.Text("("+strconv.Itoa(unread)+")").Style(style.FontSize(11), style.FontWeight(style.Weight(strong)), style.TextColor(pal.meta), style.NoShrink(true))
			}
			if side == "right" {
				ui.Text(chevron).Style(style.FontSize(14), style.TextColor(pal.meta), style.NoShrink(true))
			}
		})

		if subtitle != "" {
			ui.Text(subtitle).Style(
				style.Width(style.Fill),
				style.FontSize(11),
				style.TextColor(pal.meta),
				style.SingleLine(true),
			)
		}

		// Subtle 1px hairline separator
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(pal.rule.Alpha(0.55)))

		// Live conversation tail or file snippet
		ui.Column().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.Gap(6), style.Overflow(style.Clip)).Children(func() {
			for i, line := range strings.Split(preview, "\n") {
				if i >= 18 {
					break
				}
				ink := pal.mute
				if strings.HasPrefix(line, "› ") {
					ink = pal.fg
				} else if strings.HasPrefix(line, "worked · ") {
					ink = pal.meta
				}
				ui.Text(line).Style(
					style.Width(style.Fill),
					style.FontSize(12),
					style.LineHeight(1.45),
					style.TextColor(ink),
				)
			}
		})

		// Quiet footer index pill
		footerJustify := style.End
		if side == "left" {
			footerJustify = style.Start
		}
		ui.Row().Style(style.Width(style.Fill), style.Justify(footerJustify), style.Align(style.Center)).Children(func() {
			ui.Text(strconv.Itoa(wsIdx+1)+" / "+strconv.Itoa(len(a.workspaces))).Style(
				style.FontSize(11),
				style.TextColor(pal.meta),
			)
		})
	})

	// Click to slide neighbor into center stage and restore prompt focus
	onPress(peek, func() {
		a.selectWorkspace(wsIdx, true)
		a.bump()
	})

	// Horizontal trackpad wheel/swipe on peek margins steps workspaces smoothly (debounced)
	peek.OnScroll(func(ev ui.ScrollEvent) bool {
		if ev.Momentum || ev.DX == 0 {
			return false
		}
		if abs32(ev.DX) < 18 || abs32(ev.DX) < abs32(ev.DY)*1.2 {
			return false
		}
		now := time.Now()
		if now.Sub(a.carouselWheelAt) < 260*time.Millisecond {
			return true
		}
		a.carouselWheelAt = now
		if ev.DX > 0 {
			a.move(1)
		} else {
			a.move(-1)
		}
		a.bump()
		return true
	})

	_ = o
}

// carouselPeekMeta extracts live title, subtitle, preview text, machine hue, and live status
// for a peeking workspace tile (conversation, file, terminal, or split workspace).
func (a *app) carouselPeekMeta(pane *tile, paneCount int) (title, subtitle, preview string, hue int, busy, asking bool, unread int) {
	o := a.o
	hue = -1
	if pane.shell {
		title = ">_ terminal"
		subtitle = "interactive shell"
		preview = "Live terminal session"
		return
	}
	if isClientTab(pane.tab) {
		var tip string
		title, tip, hue, _ = a.clientTabMeta(pane.tab)
		subtitle = tip
		if isFileTab(pane.tab) {
			if st := a.files[pane.tab]; st != nil && st.content != "" {
				lines := strings.Split(st.content, "\n")
				if len(lines) > 16 {
					lines = lines[:16]
				}
				preview = strings.Join(lines, "\n")
			} else {
				preview = "Open file"
			}
		} else {
			preview = "Standalone terminal"
		}
		return
	}
	if tab := o.tab(pane.tab); tab != nil {
		title = cmp.Or(tab.Title, "new session")
		parts := nonEmpty(tab.Where, tidy(tab.CWD), tab.Model)
		if paneCount > 1 {
			parts = append([]string{fmt.Sprintf("%d panes", paneCount)}, parts...)
		}
		subtitle = strings.Join(parts, " · ")
		hue = o.hue(tab.Peer)
		busy = tab.Busy || strings.TrimSpace(tab.Status) != ""
		asking = tab.Ask != nil
		unread = tab.Unread
		preview = overviewTail(o.rows[tab.ID])
		if preview == "" {
			if tab.Status != "" {
				preview = tab.Status
			} else {
				preview = "Ready for your next prompt."
			}
		}
		return
	}
	title = "new session"
	preview = "Start a conversation…"
	return
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
