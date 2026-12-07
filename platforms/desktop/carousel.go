package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	carouselMinWidth  float32 = 1160
	carouselCenterMin float32 = 760
	carouselCenterMax float32 = 860
	carouselGap       float32 = 14
)

// Snappy physical rotation curve (165ms, zero sluggishness).
var carouselAnim = ui.Animation{Duration: 165 * time.Millisecond, Ease: easeOut}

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
// or the true full-width clipped Barillet carousel: every workspace keeps its real full reading
// width (760–860px) on a horizontal rail, so left/right neighbors are naturally clipped by the
// window edges and rotate snappily into center stage on click, Shift+Arrow, or horizontal scroll.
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
	cardW := min(max(winW*0.58, carouselCenterMin), carouselCenterMax)
	peekW := max((winW-cardW-2*carouselGap)/2, 0)

	dir := a.slideDir
	a.slideDir = 0

	// Root rail background uses pal.recessed so the full-width cards stand cleanly separated by gap + hairline.
	ui.Row().Key("carousel-stage").Style(
		style.Grow(1),
		style.Basis(0),
		style.Width(style.Fill),
		style.Background(pal.recessed),
		style.Gap(carouselGap),
		style.Overflow(style.Clip),
	).Children(func() {
		// Left clipped full-width neighbor: aligned to its RIGHT edge so its left side is truncated by the window.
		if peekW > 0 {
			if a.activeWS > 0 {
				a.carouselNeighbor(a.activeWS-1, "left", peekW, cardW)
			} else {
				ui.Box().Key("carousel-empty-left").Style(style.Width(peekW), style.Height(style.Fill))
			}
		}

		// Center stage: active workspace at full reading width and 100% opacity, with snappy directional slide.
		centerKey := "carousel-center"
		if a.activeWS >= 0 && a.activeWS < len(a.workspaces) {
			centerKey = "carousel-center-" + a.workspaces[a.activeWS].id
		}
		attrs := []style.Attr{
			style.Width(cardW),
			style.Height(style.Fill),
			style.Background(pal.bg),
			style.BorderWidth(0, 1, 0, 1),
			style.BorderColor(pal.rule.Alpha(0.75)),
			style.Overflow(style.Clip),
		}
		if dir != 0 {
			attrs = append(attrs,
				style.Enter(style.X(float32(dir)*72)),
				ui.Animate(&ui.Transition{Animation: carouselAnim, Pose: true}),
			)
		}
		ui.Column().Key(centerKey).Style(attrs...).Children(func() {
			a.layout(top, true, true)
		})

		// Right clipped full-width neighbor: aligned to its LEFT edge so its right side is truncated by the window.
		if peekW > 0 {
			if a.activeWS+1 < len(a.workspaces) {
				a.carouselNeighbor(a.activeWS+1, "right", peekW, cardW)
			} else {
				ui.Box().Key("carousel-empty-right").Style(style.Width(peekW), style.Height(style.Fill))
			}
		}
	})
}

// carouselNeighbor renders the REAL neighbor workspace at its full cardW width inside a peekW
// viewport clipped by the window edge, with calm uniform reduced opacity (no progressive fade)
// and a transparent click/scroll hit cover to rotate it snappily into center stage.
func (a *app) carouselNeighbor(wsIdx int, side string, peekW, cardW float32) {
	if wsIdx < 0 || wsIdx >= len(a.workspaces) || peekW <= 0 {
		return
	}
	pal := p()
	ws := a.workspaces[wsIdx]
	if ws == nil || ws.root == nil {
		return
	}
	title := a.carouselWorkspaceTitle(ws)

	// Outer clipped viewport sitting flush against the window edge.
	slot := ui.Box().Key("carousel-peek-"+side+"-"+ws.id).Style(
		style.Width(peekW),
		style.Height(style.Fill),
		style.Overflow(style.Clip),
		style.Cursor(style.CursorPointer),
		style.Opacity(0.45),
		style.Hover(style.Opacity(0.74)),
		ui.Animate(&ui.Transition{Animation: hovering, Opacity: true}),
	).Tooltip(fmt.Sprintf("Switch to %s (%d)", title, wsIdx+1))

	// Position the real full-width cardW panel so the window naturally truncates its outer edge:
	// left neighbor shifts left by (peekW - cardW) so its right portion is visible;
	// right neighbor starts at x=0 so its left portion is visible.
	offsetX := float32(0)
	if side == "left" {
		offsetX = peekW - cardW
	}

	slot.Children(func() {
		ui.Column().Style(
			style.Position(style.Absolute),
			style.Top(0),
			style.Bottom(0),
			style.Left(offsetX),
			style.Width(cardW),
			style.Background(pal.bg),
			style.BorderWidth(0, 1, 0, 1),
			style.BorderColor(pal.rule.Alpha(0.75)),
			style.Overflow(style.Clip),
		).Children(func() {
			a.layout(ws.root, false, false)
		})

		// Full-cover transparent hit layer so clicking anywhere on the clipped neighbor rotates
		// it into center stage without accidentally interacting with inputs/buttons inside it.
		cover := ui.Box().Key("carousel-hit-"+side+"-"+ws.id).Style(
			style.Position(style.Absolute),
			style.Top(0),
			style.Right(0),
			style.Bottom(0),
			style.Left(0),
			style.Cursor(style.CursorPointer),
		)
		onPress(cover, func() {
			a.selectWorkspace(wsIdx, true)
			a.bump()
		})
		cover.OnScroll(func(ev ui.ScrollEvent) bool {
			if ev.Momentum || ev.DX == 0 {
				return false
			}
			if abs32(ev.DX) < 18 || abs32(ev.DX) < abs32(ev.DY)*1.2 {
				return false
			}
			now := time.Now()
			if now.Sub(a.carouselWheelAt) < 200*time.Millisecond {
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
	})
}

func (a *app) carouselWorkspaceTitle(ws *workspace) string {
	panes := ws.root.tiles(nil)
	if len(panes) == 0 {
		return "workspace"
	}
	pane := panes[0]
	if isFileTab(pane.tab) {
		if st := a.files[pane.tab]; st != nil && st.name != "" {
			return st.name
		}
		_, pth, _ := parseFileTab(pane.tab)
		return pth
	}
	if t := a.o.tab(pane.tab); t != nil && t.Title != "" {
		return t.Title
	}
	return "session"
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
