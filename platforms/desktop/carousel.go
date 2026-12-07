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
	carouselGap       float32 = 24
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
// or the seamless full-width clipped Barillet carousel: zero vertical separator bars, 0%-saturation
// monochrome side neighbors that bloom back to color on focus, and relative touchpad horizontal
// scroll (flick to snap immediately, or hold for smooth progressive scrolling).
func (a *app) dragSig() *ui.Signal[float32] {
	if a.carouselDragSig == nil {
		a.carouselDragSig = ui.NewSignal(float32(0))
	}
	return a.carouselDragSig
}

func (a *app) workspaceStage(top *tile) {
	c := ui.Current()
	ui.Dynamic(func() {
		winW := c.Size().Get().Width
		if !a.carouselActive(winW) {
			a.slideDir = 0
			a.dragSig().Set(0)
			ui.Column().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).Children(func() {
				a.layout(top, true, true)
			})
			return
		}
		a.renderCarousel(top, winW)
	})
}

func (a *app) renderCarousel(top *tile, winW float32) {
	c := ui.Current()
	pal := p()
	cardW := min(max(winW*0.58, carouselCenterMin), carouselCenterMax)
	pitch := cardW + carouselGap
	peekW := max((winW-cardW-2*carouselGap)/2, 0)

	dir := a.slideDir
	a.slideDir = 0
	dragSig := a.dragSig()

	// Seamless single-ground canvas: zero vertical separator bars or recessed gutters.
	stage := ui.Row().Key("carousel-stage").Style(
		style.Grow(1),
		style.Basis(0),
		style.Width(style.Fill),
		style.Background(pal.bg),
		style.Gap(carouselGap),
		style.Overflow(style.Clip),
	)

	// Relative touchpad horizontal scroll anywhere on the carousel stage:
	// - Updates dragSig directly (zero tree rebuild -> 120Hz GPU translateX under your fingers).
	// - Ignores momentum frames (ev.Momentum) and vertical scrolls.
	// - Quick flick snaps immediately to the adjacent workspace; held drag settles after 110ms idle.
	stage.OnScroll(func(ev ui.ScrollEvent) bool {
		if ev.Momentum || ev.DX == 0 {
			return false
		}
		if abs32(ev.DX) < 1.5 || abs32(ev.DX) <= abs32(ev.DY)*1.15 {
			return false
		}
		now := time.Now()
		if now.Before(a.carouselWheelAt) {
			return true
		}

		canLeft := a.activeWS > 0
		canRight := a.activeWS+1 < len(a.workspaces)
		cur := dragSig.Get()
		next := cur - ev.DX
		if (next > 0 && !canLeft) || (next < 0 && !canRight) {
			next = min(max(cur-ev.DX*0.22, -64), 64)
		} else {
			next = min(max(next, -pitch*0.92), pitch*0.92)
		}
		dragSig.Set(next)

		// Snappy flick: immediately rotate to the next/previous workspace.
		if abs32(ev.DX) >= 34 && abs32(next) >= 24 {
			step := 1
			if next > 0 {
				step = -1
			}
			if (step > 0 && canRight) || (step < 0 && canLeft) {
				dragSig.Set(0)
				a.carouselDragSeq++
				a.carouselWheelAt = now.Add(300 * time.Millisecond)
				a.move(step)
				a.bump()
				return true
			}
		}

		// Progressive held drag: settle cleanly 110ms after the user lifts their fingers.
		a.carouselDragSeq++
		seq := a.carouselDragSeq
		c.After(110*time.Millisecond, func() {
			if a.carouselDragSeq != seq {
				return
			}
			dx := dragSig.Get()
			if dx == 0 {
				return
			}
			threshold := pitch * 0.24
			dragSig.Set(0)
			if dx < -threshold && a.activeWS+1 < len(a.workspaces) {
				a.carouselWheelAt = time.Now().Add(260 * time.Millisecond)
				a.move(1)
				a.bump()
			} else if dx > threshold && a.activeWS > 0 {
				a.carouselWheelAt = time.Now().Add(260 * time.Millisecond)
				a.move(-1)
				a.bump()
			}
		})
		return true
	})

	stage.Children(func() {
		// Left clipped full-width neighbor (0% saturation monochrome, no border separator).
		if peekW > 0 {
			if a.activeWS > 0 {
				a.carouselNeighbor(a.activeWS-1, "left", peekW, cardW, dragSig)
			} else {
				ui.Box().Key("carousel-empty-left").Style(style.Width(peekW), style.Height(style.Fill))
			}
		}

		// Center stage: active workspace at full reading width and full color, zero-rebuild drag X.
		centerKey := "carousel-center"
		if a.activeWS >= 0 && a.activeWS < len(a.workspaces) {
			centerKey = "carousel-center-" + a.workspaces[a.activeWS].id
		}
		attrs := []style.Attr{
			style.Width(cardW),
			style.Height(style.Fill),
			style.Background(pal.bg),
			style.Overflow(style.Clip),
			style.X(dragSig.Get),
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

		// Right clipped full-width neighbor (0% saturation monochrome, no border separator).
		if peekW > 0 {
			if a.activeWS+1 < len(a.workspaces) {
				a.carouselNeighbor(a.activeWS+1, "right", peekW, cardW, dragSig)
			} else {
				ui.Box().Key("carousel-empty-right").Style(style.Width(peekW), style.Height(style.Fill))
			}
		}
	})
}

// carouselNeighbor renders the REAL neighbor workspace at full cardW width inside a peekW
// viewport clipped by the window edge, completely desaturated (monoRender = true) with calm
// uniform opacity and zero vertical divider lines.
func (a *app) carouselNeighbor(wsIdx int, side string, peekW, cardW float32, dragSig *ui.Signal[float32]) {
	if wsIdx < 0 || wsIdx >= len(a.workspaces) || peekW <= 0 {
		return
	}
	pal := p()
	ws := a.workspaces[wsIdx]
	if ws == nil || ws.root == nil {
		return
	}
	title := a.carouselWorkspaceTitle(ws)

	slot := ui.Box().Key("carousel-peek-"+side+"-"+ws.id).Style(
		style.Width(peekW),
		style.Height(style.Fill),
		style.Overflow(style.Clip),
		style.Cursor(style.CursorPointer),
		style.Opacity(0.45),
		style.Hover(style.Opacity(0.72)),
		ui.Animate(&ui.Transition{Animation: hovering, Opacity: true}),
	).Tooltip(fmt.Sprintf("Switch to %s (%d)", title, wsIdx+1))

	baseX := float32(0)
	if side == "left" {
		baseX = peekW - cardW
	}

	slot.Children(func() {
		ui.Column().Style(
			style.Position(style.Absolute),
			style.Top(0),
			style.Bottom(0),
			style.Left(baseX),
			style.X(dragSig.Get),
			style.Width(cardW),
			style.Background(pal.bg),
			style.Overflow(style.Clip),
		).Children(func() {
			prevMono := monoRender
			monoRender = true
			a.layout(ws.root, false, false)
			monoRender = prevMono
		})

		cover := ui.Box().Key("carousel-hit-"+side+"-"+ws.id).Style(
			style.Position(style.Absolute),
			style.Top(0),
			style.Right(0),
			style.Bottom(0),
			style.Left(0),
			style.Cursor(style.CursorPointer),
		)
		onPress(cover, func() {
			dragSig.Set(0)
			a.selectWorkspace(wsIdx, true)
			a.bump()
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
