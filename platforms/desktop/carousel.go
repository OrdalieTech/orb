package main

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

const (
	carouselMinWidth  float32 = 1160
	carouselCenterMin float32 = 760
	carouselCenterMax float32 = 860
	carouselGap       float32 = 24
	carouselMountSpan         = 2 // mount real components for |idx - activeWS| <= 2 (O(1) RAM even with 50 tabs)
)

// carouselGlide is a snappy, magnetic 155ms critically-damped spring so every workspace
// switch (flick, drag release, Shift+Arrows, Top Bar click, side click) locks directly onto
// the destination without waiting or jumping.
var carouselGlide = ui.Animation{Spring: ui.SpringOptions{Duration: 155 * time.Millisecond}}

// wsFocusProgress returns a reactive [0..1] focus level for workspace i driven directly by
// ScrollState.X() at 120Hz so Top Bar tabs progressively brighten and bold as you scroll.
func (a *app) wsFocusProgress(i int) float32 {
	if a.carouselScroll != nil && i >= 0 && i < len(a.carouselTargets) {
		span := a.carouselPitch
		if span <= 0 {
			span = 840
		}
		d := abs32(a.carouselScroll.X()-a.carouselTargets[i]) / span
		return min(max(1-d, 0), 1)
	}
	if !a.home && i == a.activeWS {
		return 1
	}
	return 0
}

// desatShader is a native GPU ColorEffect (Metal / D3D11 / OpenGL / CPU fallback) that
// continuously desaturates unfocused carousel cards from 1.0 (full color at center) down
// to 0.0 (pure achromatic monochrome on the side) over the card's cached GPU layer (<0.1ms/frame).
var (
	desatShader = shader.MustCompile("package main\n\nvar Saturation float\n\nfunc ColorEffect(pos vec2, color vec4) vec4 {\n\tlum := dot(color.rgb, vec3(0.2126, 0.7152, 0.0722))\n\treturn vec4(mix(vec3(lum), color.rgb, Saturation), color.a)\n}\n")
	desatSatVar = desatShader.Uniform("Saturation")
)

// carouselActive reports whether the Horizontal Workspace Carousel ("Barillet") should be active.
// Wide windows (>= 1160px) with >= 2 workspaces keep ALL workspaces — single-pane AND multi-pane
// splits — genuinely mounted side-by-side on the native horizontal rail.
func (a *app) carouselActive(winW float32) bool {
	if winW < carouselMinWidth || a.carouselOff || a.home || a.overview {
		return false
	}
	return len(a.workspaces) >= 2 && a.onScreen() != nil
}

// carouselCardWidth returns the natural horizontal reading width of workspace ws inside a
// winW-wide viewport: single-pane workspaces use the calm 760–860px column; split workspaces
// expand cleanly so all 2–3 tiles stay usable while adjacent workspaces still peek at the edges.
func carouselCardWidth(ws *workspace, winW float32) float32 {
	if ws != nil && ws.root != nil && !ws.root.leaf() {
		return min(max(winW*0.82, 960), max(winW-110, carouselCenterMin))
	}
	return min(max(winW*0.58, carouselCenterMin), carouselCenterMax)
}

// carouselGeometry computes per-card widths, exact centered scroll offsets, and edge padding
// so both single-pane and multi-pane split workspaces align cleanly at viewport center.
func (a *app) carouselGeometry(winW float32) (widths, targets []float32, leftPad, rightPad float32) {
	n := len(a.workspaces)
	widths = make([]float32, n)
	targets = make([]float32, n)
	if n == 0 {
		return
	}
	for i, ws := range a.workspaces {
		widths[i] = carouselCardWidth(ws, winW)
	}
	leftPad = max((winW-widths[0])/2, 0)
	rightPad = max((winW-widths[n-1])/2, 0)
	x := leftPad
	for i := range n {
		cx := x + widths[i]/2
		targets[i] = max(cx-winW/2, 0)
		x += widths[i] + carouselGap
	}
	return
}

// stageKey uniquely identifies the structural workspace mode. In carousel mode it intentionally
// excludes a.rev, a.dataRev, and a.activeWS so the native ScrollSnap rail NEVER unmounts or
// interrupts its spring glide when scrolling, switching tabs, typing, or streaming live updates.
type stageKey struct {
	mode   string
	wsSpec string // "id:leaf,id2:split" so splitting/closing updates card widths cleanly
	winW   int
	dark   bool
	rev    int // only included outside carousel mode
}

func (a *app) currentStageKey(winW float32, darkMode bool) stageKey {
	rev := a.bothRev()
	if a.overview {
		return stageKey{mode: "overview", dark: darkMode, rev: rev}
	}
	if a.carouselActive(winW) {
		parts := make([]string, len(a.workspaces))
		for i, ws := range a.workspaces {
			kind := "s"
			if ws.root != nil && !ws.root.leaf() {
				kind = "m"
			}
			parts[i] = ws.id + ":" + kind
		}
		return stageKey{
			mode:   "carousel",
			wsSpec: strings.Join(parts, ","),
			winW:   int(winW),
			dark:   darkMode,
		}
	}
	return stageKey{mode: "plain", dark: darkMode, rev: rev}
}

// syncCarouselScroll smoothly glides the persistent native ScrollSnap rail to workspace idx
// using card.ScrollIntoView (which routes through MyGo's native snap.reveal so layout bumps
// inside cards never cancel the 175ms spring glide).
func (a *app) syncCarouselScroll(idx int, instant bool) {
	if a.carouselScroll == nil || idx < 0 || idx >= len(a.workspaces) {
		return
	}
	targetX := float32(0)
	if idx < len(a.carouselTargets) {
		targetX = a.carouselTargets[idx]
	}
	if abs32(a.carouselScroll.X()-targetX) < 1 {
		a.carouselTarget = -1
		return
	}
	if idx < len(a.carouselCards) {
		if instant {
			a.carouselTarget = -1
			a.carouselCards[idx].ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Center})
			return
		}
		a.carouselTarget = idx
		anim := carouselGlide
		a.carouselCards[idx].ScrollIntoView(ui.ScrollIntoViewOptions{
			Align:     style.Center,
			Animation: &anim,
		})
		return
	}
	if instant {
		a.carouselTarget = -1
		a.carouselScroll.ScrollTo(targetX, 0)
		return
	}
	a.carouselTarget = idx
	a.carouselScroll.ScrollTo(targetX, 0, carouselGlide)
}

// renderNativeCarousel mounts ONE persistent MyGo 1.0 ScrollSnap horizontal strip containing
// the REAL workspace components (single chats, files, terminals, and 2/3-pane splits) on a
// seamless pal.bg canvas — memory-bounded to nearby cards, GPU-cached with live Metal shader
// desaturation, and strict Apple-style gesture axis-locking so vertical scroll never drifts sideways.
func (a *app) renderNativeCarousel(winW float32) {
	c := ui.Current()
	pal := p()
	widths, targets, leftPad, rightPad := a.carouselGeometry(winW)
	n := len(a.workspaces)
	if n == 0 {
		return
	}

	scroll := ui.NewScrollState()
	a.carouselScroll = scroll
	a.carouselTargets = targets
	a.carouselPitch = widths[0] + carouselGap
	a.carouselTarget = -1
	a.carouselCards = make([]ui.Element, n)

	initialIdx := min(max(a.activeWS, 0), n-1)
	scroll.ScrollTo(targets[initialIdx], 0)

	nearestIdx := func(x float32) int {
		best, bestDist := 0, float32(math.MaxFloat32)
		for i, tx := range targets {
			if d := abs32(x - tx); d < bestDist {
				best, bestDist = i, d
			}
		}
		return best
	}

	syncFromScroll := func(x float32) {
		if a.carouselScroll != scroll || len(a.workspaces) == 0 || scroll.Scrolling() {
			return
		}
		if a.carouselTarget >= 0 && a.carouselTarget < len(targets) {
			if abs32(x-targets[a.carouselTarget]) < 4 {
				a.carouselTarget = -1
			}
			return
		}
		idx := nearestIdx(x)
		if idx < len(targets) && abs32(x-targets[idx]) < 4 && idx != a.activeWS {
			a.selectWorkspaceFromCarousel(idx)
		}
	}
	ui.Watch(scroll.X, func(x, _ float32) { syncFromScroll(x) })
	ui.Watch(scroll.Scrolling, func(scrolling, was bool) {
		if !scrolling && was {
			syncFromScroll(scroll.X())
		}
	})

	// Strict Apple-style gesture axis-lock + instant magnetic flick:
	//   - Vertical gestures stay 100% vertical (zero sideways drift even at top/bottom of a chat).
	//   - Horizontal carousel only engages on unmistakably horizontal movement (>12px & >2.4:1 dx/dy).
	//   - Quick flicks commit IMMEDIATELY in-flight to the next workspace with a crisp 155ms magnetic
	//     spring and absorb macOS's momentum tail — zero awkward waiting/drifting state!
	//   - Slow held drags track fingers 1:1 and magnetically lock on release (50ms settle).
	var (
		axisLock          int // 0=undecided, 1=vertical, 2=horizontal
		lastEventAt       time.Time
		gestureStart      time.Time
		momentumLockUntil time.Time
		snappedInGesture  bool
		accAbsX           float32
		accAbsY           float32
		dragDeltaX        float32
		dragSeq           int
		dragStartWS       int
		liveX             float32
	)
	maxScrollX := targets[n-1]

	canActiveScrollY := func(dy float32) bool {
		st := a.activeChatScroll
		if st == nil {
			return true
		}
		y, maxY := st.Y(), st.MaxY()
		if maxY <= 0.5 {
			return false
		}
		if dy > 0 {
			return y < maxY-1
		}
		if dy < 0 {
			return y > 1
		}
		return false
	}

	commitTarget := func(target int) {
		target = min(max(target, 0), len(targets)-1)
		if target != a.activeWS {
			a.selectWorkspace(target, false)
			a.bump()
			return
		}
		a.syncCarouselScroll(target, false)
	}

	finishHorizontalGesture := func(seq int) {
		if seq != dragSeq || a.carouselScroll != scroll {
			return
		}
		axisLock = 0
		if snappedInGesture {
			return
		}
		base := min(max(dragStartWS, 0), len(targets)-1)
		target := nearestIdx(liveX)
		cardSpan := widths[base] + carouselGap
		if target == base && abs32(dragDeltaX) >= cardSpan*0.18 {
			if dragDeltaX > 0 && base+1 < len(targets) {
				target = base + 1
			} else if dragDeltaX < 0 && base-1 >= 0 {
				target = base - 1
			}
		}
		commitTarget(target)
	}

	// Outer Clip container guarantees nothing inside the scrolling rail can ever bleed onto the Top Bar.
	clipHost := ui.Column().Style(
		style.Grow(1),
		style.Basis(0),
		style.Width(style.Fill),
		style.Height(style.Fill),
		style.Overflow(style.Clip),
	)
	clipHost.Children(func() {
		strip := ui.Row().
			Key("native-carousel-strip").
			ScrollSnap(style.SnapMandatory).
			Scrollbars(false).
			TrackScroll(scroll).
			Style(
				style.Grow(1),
				style.Basis(0),
				style.Width(style.Fill),
				style.Height(style.Fill),
				style.Background(pal.bg),
				style.Overflow(style.ScrollX),
				style.Gap(carouselGap),
				style.Padding(0, rightPad, 0, leftPad),
			).
			OnScroll(func(ev ui.ScrollEvent) bool {
				// Ignore while a modal/overlay is open.
				if a.picker != nil || a.palette || a.launcher.open || a.shortcutsOpen ||
					a.exploring != "" || a.model != "" || a.rename != nil || a.viewing[0] != "" || len(a.stack) > 0 {
					return false
				}
				now := time.Now()
				if now.Sub(lastEventAt) > 160*time.Millisecond {
					axisLock = 0
					snappedInGesture = false
					accAbsX, accAbsY = 0, 0
					dragDeltaX = 0
					gestureStart = now
					dragStartWS = a.activeWS
					liveX = scroll.X()
				}
				lastEventAt = now

				dx, dy := ev.DX, ev.DY
				if !ev.Precise {
					dx, dy = ev.Distance()
				}
				adx, ady := abs32(dx), abs32(dy)

				// Absorb decaying macOS momentum tail right after a magnetic flick snap.
				if snappedInGesture || now.Before(momentumLockUntil) {
					if adx > ady*1.2 {
						return true
					}
					if ady >= 0.5 && canActiveScrollY(dy) {
						return false
					}
					return true
				}

				accAbsX += adx
				accAbsY += ady

				if axisLock == 0 {
					switch {
					case accAbsX >= 12 && accAbsX > accAbsY*2.4:
						axisLock = 2
						dragStartWS = a.activeWS
						liveX = scroll.X()
					case accAbsY >= 5 && accAbsY >= accAbsX*0.75:
						axisLock = 1
					default:
						if ady >= adx*0.6 && canActiveScrollY(dy) {
							return false
						}
						return true
					}
				}

				if axisLock == 1 {
					if ady >= 0.5 && canActiveScrollY(dy) {
						return false
					}
					return true
				}

				// Locked horizontal: track fingers 1:1, and snap IMMEDIATELY in-flight on a quick flick!
				a.carouselTarget = -1
				dragDeltaX += dx
				elapsed := now.Sub(gestureStart)
				if adx >= 13 || (elapsed < 180*time.Millisecond && abs32(dragDeltaX) >= 38) {
					nextIdx := dragStartWS
					if dragDeltaX > 0 && nextIdx+1 < len(targets) {
						nextIdx++
					} else if dragDeltaX < 0 && nextIdx-1 >= 0 {
						nextIdx--
					}
					snappedInGesture = true
					momentumLockUntil = now.Add(420 * time.Millisecond)
					dragSeq++
					commitTarget(nextIdx)
					return true
				}

				liveX = min(max(liveX+dx, 0), maxScrollX)
				scroll.ScrollTo(liveX, 0)

				dragSeq++
				seq := dragSeq
				c.After(50*time.Millisecond, func() {
					finishHorizontalGesture(seq)
				})
				return true
			})

		strip.Children(func() {
			for idx := range a.workspaces {
				idx := idx
				ws := a.workspaces[idx]
				cardW := widths[idx]
				targetX := targets[idx]
				span := cardW + carouselGap

				focusOf := func() float32 {
					d := abs32(scroll.X()-targetX) / span
					return min(max(1-d, 0), 1)
				}

				// Dedicated per-card GPU uniform buffer for continuous saturation (0% side -> 100% center).
				vals := desatShader.NewValues().Float(desatSatVar, 1)
				fx := desatShader.Effect(shader.Options{Values: vals})

				card := ui.Box().
					Key("carousel-card-"+ws.id).
					Cache().
					Style(
						style.Width(cardW),
						style.Height(style.Fill),
						style.NoShrink(true),
						style.SnapAlign(style.Center),
						style.Background(pal.bg),
						style.Overflow(style.Clip),
						style.Opacity(func() float32 { return 0.48 + 0.52*focusOf() }),
					)
				a.carouselCards[idx] = card

				// Update ONLY the GPU shader uniform (Effect calls dirtyRedraw, NEVER dirtyPaint),
				// reusing card.Cache()'s GPU texture so scrolling stays <0.1ms/frame on Metal!
				applySat := func(f float32) {
					if f >= 0.99 {
						card.Effect(nil)
						return
					}
					vals.Float(desatSatVar, f)
					card.Effect(fx)
				}
				initialFocus := float32(0)
				if idx == initialIdx {
					initialFocus = 1
				}
				applySat(initialFocus)
				ui.Watch(focusOf, func(f, _ float32) {
					applySat(f)
				})

				card.Children(func() {
					// Inner card body mounts the REAL workspace components (conversations with real
					// virtualized transcripts + real drafts, files, terminals, and 2/3-pane splits!)
					// for nearby cards (|idx - activeWS| <= 2), keeping memory strictly O(1).
					ui.DynamicOn(a.bothRev, func(int) {
						if idx >= len(a.workspaces) {
							return
						}
						dist := idx - a.activeWS
						if dist < 0 {
							dist = -dist
						}
						if dist > carouselMountSpan {
							return
						}
						curWS := a.workspaces[idx]
						isCenter := idx == a.activeWS
						beginClickScope(c, "card:"+curWS.id)

						prevNeighbor := a.carouselNeighbor
						prevRoot := a.carouselRoot
						a.carouselNeighbor = !isCenter
						a.carouselRoot = curWS.root
						defer func() {
							a.carouselNeighbor = prevNeighbor
							a.carouselRoot = prevRoot
						}()

						if isCenter {
							ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
								a.layout(curWS.root, true, true)
							})
							return
						}

						// Genuine real components rendered underneath + transparent click-to-focus cover
						// (no floating tooltip over the card so scrolling never spawns white labels over tabs).
						ui.Box().Style(
							style.Position(style.Relative),
							style.Width(style.Fill),
							style.Height(style.Fill),
						).Children(func() {
							ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
								a.layout(curWS.root, false, false)
							})
							cover := ui.Box().Key("carousel-hit-"+curWS.id).Style(
								style.Position(style.Absolute),
								style.Top(0),
								style.Right(0),
								style.Bottom(0),
								style.Left(0),
								style.Cursor(style.CursorPointer),
							)
							onPress(cover, func() {
								a.selectWorkspace(idx, true)
								a.bump()
							})
						})
					})
				})
			}
		})
	})
}

// selectWorkspaceFromCarousel updates active workspace state after native ScrollSnap settles
// on card idx, without issuing a redundant ScrollIntoView.
func (a *app) selectWorkspaceFromCarousel(i int) {
	if i < 0 || i >= len(a.workspaces) || i == a.activeWS {
		return
	}
	a.syncWorkspace()
	a.home = false
	a.activeWS = i
	ws := a.workspaces[i]
	a.root = ws.root
	if ws.active == nil || !a.contains(ws.active) {
		ws.active = a.root.tiles(nil)[0]
	}
	a.active = ws.active
	a.tab = a.active.tab
	a.zoomed = nil
	a.overview = false
	a.stack, a.fresh = nil, nil
	if !isClientTab(a.tab) {
		a.focus++
	}
	a.saveTiles()
	a.bump()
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
