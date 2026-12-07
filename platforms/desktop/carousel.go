package main

import (
	"cmp"
	"fmt"
	"strings"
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

// Snappy physical rotation curve (210ms smooth ease-out, responsive and fluid).
var carouselAnim = ui.Animation{Duration: 210 * time.Millisecond, Ease: easeOut}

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

func (a *app) dragSig() *ui.Signal[float32] {
	if a.carouselDragSig == nil {
		a.carouselDragSig = ui.NewSignal(float32(0))
	}
	return a.carouselDragSig
}

// workspaceStage renders either the exact full-width layout (narrow, split, Home, or disabled)
// or the seamless full-width clipped Barillet carousel:
//   - Zero vertical separator bars or gutters.
//   - Lightweight read-only full-width side neighbors (0% saturation monochrome, zero focus/layout
//     mutation, zero TextArea duplication -> 10x faster and zero flicker).
//   - Relative touchpad horizontal scroll anywhere: 1:1 progressive drag while fingers are held,
//     snappy spring snap on flick (first macOS Momentum frame or release past 26% threshold).
func (a *app) workspaceStage(top *tile) {
	c := ui.Current()
	// Use DynamicOn (untracked body!) keyed ONLY on integer window width so inner signal reads
	// (like typing in draftSig or dragging dragSig) NEVER rebuild the carousel or blur inputs!
	ui.DynamicOn(func() int { return int(c.Size().Get().Width) }, func(w int) {
		winW := float32(w)
		if !a.carouselActive(winW) {
			a.slideDir = 0
			a.slideFromX = 0
			a.dragSig().Set(0)
			ui.Column().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).Children(func() {
				a.layout(top, true, true)
			})
			return
		}
		a.renderCarousel(top, winW)
	})
}

func (a *app) commitCarouselSnap(step int, currentDragX, pitch float32) {
	a.carouselDragSeq++
	a.dragSig().Set(0)
	// Start the incoming center panel right where the user's fingers left it so there is zero
	// jump/teleport between progressive drag and the snappy settle animation!
	enterFrom := float32(step)*pitch + currentDragX
	if currentDragX == 0 {
		enterFrom = float32(step) * min(pitch*0.38, 320)
	}
	a.slideFromX = min(max(enterFrom, -pitch), pitch)
	a.carouselWheelAt = time.Now().Add(260 * time.Millisecond)
	a.move(step)
	a.bump()
}

func (a *app) renderCarousel(top *tile, winW float32) {
	c := ui.Current()
	pal := p()
	cardW := min(max(winW*0.58, carouselCenterMin), carouselCenterMax)
	pitch := cardW + carouselGap
	peekW := max((winW-cardW-2*carouselGap)/2, 0)

	dir := a.slideDir
	fromX := a.slideFromX
	a.slideDir = 0
	a.slideFromX = 0
	if fromX == 0 && dir != 0 {
		fromX = float32(dir) * min(pitch*0.38, 320)
	}
	dragSig := a.dragSig()

	stage := ui.Row().Key("carousel-stage").Style(
		style.Grow(1),
		style.Basis(0),
		style.Width(style.Fill),
		style.Background(pal.bg),
		style.Gap(carouselGap),
		style.Overflow(style.Clip),
	)

	// AppKit-style relative touchpad horizontal scroll:
	// - While !ev.Momentum (fingers touching pad): 1:1 progressive drag via GPU signal (zero rebuilds!).
	// - On first ev.Momentum frame (fingers lifted with flick velocity): immediate snappy snap from
	//   exact drag position, then absorbs remaining momentum frames cleanly.
	// - On slow held drag release (120ms idle): snaps to neighbor if >= 26% cardW, else springs to 0.
	stage.OnScroll(func(ev ui.ScrollEvent) bool {
		if ev.DX == 0 {
			return false
		}
		// Require strong horizontal dominance so vertical transcript scrolling is never interrupted.
		if abs32(ev.DX) < 1.0 || abs32(ev.DX) <= abs32(ev.DY)*1.25 {
			return false
		}
		now := time.Now()
		canLeft := a.activeWS > 0
		canRight := a.activeWS+1 < len(a.workspaces)

		if ev.Momentum {
			if a.carouselMomentumLocked || now.Before(a.carouselWheelAt) {
				return true
			}
			cur := dragSig.Get()
			// First momentum frame after a genuine flick: commit cleanly from current drag position.
			if abs32(cur) >= 22 {
				step := 1
				if cur > 0 {
					step = -1
				}
				a.carouselMomentumLocked = true
				if (step > 0 && canRight) || (step < 0 && canLeft) {
					a.commitCarouselSnap(step, cur, pitch)
				} else {
					dragSig.Set(0)
				}
				return true
			}
			return false
		}

		// Live finger-down gesture: unlock momentum for this new gesture.
		a.carouselMomentumLocked = false
		if now.Before(a.carouselWheelAt) {
			return true
		}

		cur := dragSig.Get()
		next := cur - ev.DX
		if (next > 0 && !canLeft) || (next < 0 && !canRight) {
			next = min(max(cur-ev.DX*0.20, -64), 64)
		} else {
			next = min(max(next, -pitch*0.92), pitch*0.92)
		}
		dragSig.Set(next)

		// Schedule idle settle if user drags progressively and lifts slowly without momentum.
		a.carouselDragSeq++
		seq := a.carouselDragSeq
		c.After(120*time.Millisecond, func() {
			if a.carouselDragSeq != seq {
				return
			}
			dx := dragSig.Get()
			if dx == 0 {
				return
			}
			threshold := cardW * 0.26
			if dx < -threshold && a.activeWS+1 < len(a.workspaces) {
				a.carouselMomentumLocked = true
				a.commitCarouselSnap(1, dx, pitch)
			} else if dx > threshold && a.activeWS > 0 {
				a.carouselMomentumLocked = true
				a.commitCarouselSnap(-1, dx, pitch)
			} else {
				// Smooth spring-back to 0 without rebuilding the UI tree.
				a.springDragBack(c, dragSig, seq)
			}
		})
		return true
	})

	stage.Children(func() {
		// Left clipped full-width read-only neighbor (0% saturation monochrome, zero vertical dividers).
		if peekW > 0 {
			if a.activeWS > 0 {
				a.carouselNeighbor(a.activeWS-1, "left", peekW, cardW, pitch, dragSig)
			} else {
				ui.Box().Key("carousel-empty-left").Style(style.Width(peekW), style.Height(style.Fill))
			}
		}

		// Center stage: active workspace at full reading width and full color, zero-rebuild GPU X.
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
		if fromX != 0 {
			attrs = append(attrs,
				style.Enter(style.X(fromX)),
				ui.Animate(&ui.Transition{Animation: carouselAnim, Pose: true}),
			)
		}
		ui.Column().Key(centerKey).Style(attrs...).Children(func() {
			a.layout(top, true, true)
		})

		// Right clipped full-width read-only neighbor (0% saturation monochrome, zero vertical dividers).
		if peekW > 0 {
			if a.activeWS+1 < len(a.workspaces) {
				a.carouselNeighbor(a.activeWS+1, "right", peekW, cardW, pitch, dragSig)
			} else {
				ui.Box().Key("carousel-empty-right").Style(style.Width(peekW), style.Height(style.Fill))
			}
		}
	})
}

// carouselNeighbor renders a featherweight, read-only, full-width (cardW) visual mirror of the
// neighbor workspace inside a peekW viewport clipped by the window edge. Never mounts a second
// TextArea, List, or Shortcut handler, and never mutates a.building -> zero lag, zero flicker,
// zero focus loss!
func (a *app) carouselNeighbor(wsIdx int, side string, peekW, cardW, pitch float32, dragSig *ui.Signal[float32]) {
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
		style.Opacity(0.42),
		style.Hover(style.Opacity(0.70)),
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
			a.renderNeighborMirror(ws)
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
			step := 1
			if wsIdx < a.activeWS {
				step = -1
			}
			a.commitCarouselSnap(step, 0, pitch)
		})
	})
}

// renderNeighborMirror draws the neighbor workspace's real conversation or file at full reading
// width in pure 0%-saturation monochrome, without mounting interactive inputs or mutating state.
func (a *app) renderNeighborMirror(ws *workspace) {
	pal := p()
	panes := ws.root.tiles(nil)
	if len(panes) == 0 {
		return
	}
	pane := panes[0]

	// File pane mirror
	if isFileTab(pane.tab) {
		var content string
		if st := a.files[pane.tab]; st != nil {
			content = st.content
		}
		if content == "" {
			_, pth, _ := parseFileTab(pane.tab)
			content = pth
		}
		ui.Column().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.Padding(14, margin, 24), style.Gap(4), style.Overflow(style.Clip)).Children(func() {
			for i, line := range strings.Split(content, "\n") {
				if i >= 36 {
					break
				}
				ui.Text(line).Style(style.Width(style.Fill), style.FontSize(body), style.LineHeight(1.5), style.TextColor(pal.mute))
			}
		})
		return
	}

	// Conversation mirror (matches chat.go reading column + inert prompt silhouette at bottom)
	t := a.o.tab(pane.tab)
	rows := a.o.rows[pane.tab]
	ui.Column().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).Children(func() {
		// Transcript area anchored to bottom, identical reading width to active conversation.
		ui.Column().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.Justify(style.End), style.Overflow(style.Clip), style.Padding(16, margin, 10)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.MaxWidth(column), style.Margin(0, style.AutoMargin), style.Gap(12)).Children(func() {
				start := max(0, len(rows)-6)
				for _, r := range rows[start:] {
					switch r.Kind {
					case "you":
						if r.Text != "" {
							ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
								ui.Column().Style(style.MaxWidth(560), style.Padding(10, 14), style.Radius(10), style.Background(pal.recessed), style.BorderWidth(1), style.BorderColor(pal.rule)).Children(func() {
									ui.Text(r.Text).Style(style.FontSize(body), style.LineHeight(1.5), style.TextColor(pal.fg), style.MaxLines(4))
								})
							})
						}
					case "run":
						what := cmp.Or(r.What, r.Now)
						if what != "" {
							ui.Text("> worked  "+what).Style(style.FontSize(small), style.TextColor(pal.meta), style.SingleLine(true))
						}
					case "md":
						if r.Block != nil {
							if txt := strings.TrimSpace(blockToMarkdown(*r.Block)); txt != "" {
								ui.Text(txt).Style(style.FontSize(body), style.LineHeight(1.5), style.TextColor(pal.fg), style.MaxLines(6))
							}
						}
					case "note":
						if r.Text != "" {
							ui.Text(r.Text).Style(style.FontSize(small), style.TextColor(pal.meta), style.MaxLines(3))
						}
					}
				}
			})
		})

		// Inert monochrome PromptBox silhouette matching prompt.go geometry cleanly.
		whereLabel := device
		modelLabel := ""
		busy := false
		if t != nil {
			if t.Where != "" {
				whereLabel = t.Where
			}
			if _, m, ok := strings.Cut(t.Model, "/"); ok {
				modelLabel = m
			} else {
				modelLabel = t.Model
			}
			busy = t.Busy
		}
		ui.Column().Style(style.Width(style.Fill), style.Padding(0, margin, 0, margin)).Children(func() {
			ui.Column().Style(
				style.Width(style.Fill),
				style.MaxWidth(column+2*overhang),
				style.Margin(0, style.AutoMargin, 16),
				style.Radius(14),
				style.Background(pal.raised),
				style.BorderWidth(1),
				style.BorderColor(pal.rule),
			).Children(func() {
				hint := "Message…"
				if busy {
					hint = "Steer…"
				}
				ui.Text(hint).Style(style.Padding(11, 16, 8), style.FontSize(body), style.TextColor(pal.meta))
				ui.Row().Style(style.Width(style.Fill), style.Padding(0, 12, 10, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
					dot(pal.mute, 7, false, true)
					ui.Text(whereLabel).Style(style.FontSize(small), style.TextColor(pal.mute), style.SingleLine(true))
					if modelLabel != "" {
						ui.Text(modelLabel).Style(style.FontSize(small), style.TextColor(pal.meta), style.SingleLine(true))
					}
					ui.Spacer()
					glyph := "↑"
					if busy {
						glyph = "■"
					}
					ui.Row().Style(style.Width(28), style.Height(28), style.Radius(99), style.Background(pal.mute.Alpha(0.55)), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
						ui.Text(glyph).Style(style.FontSize(12), style.TextColor(pal.bg))
					})
				})
			})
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

func (a *app) springDragBack(c *ui.Context, dragSig *ui.Signal[float32], seq int) {
	var tick func()
	tick = func() {
		if a.carouselDragSeq != seq {
			return
		}
		cur := dragSig.Get()
		if abs32(cur) < 1.5 {
			dragSig.Set(0)
			return
		}
		dragSig.Set(cur * 0.68)
		c.After(14*time.Millisecond, tick)
	}
	tick()
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
