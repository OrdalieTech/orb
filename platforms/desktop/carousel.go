package main

import (
	"fmt"
	"math"
	"strconv"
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
	carouselMountSpan         = 1 // mount ONLY visible cards (left, center, right) -> O(1) RAM & GPU VRAM even with 50 tabs
)

// carouselGlide is a snappy, magnetic 150ms critically-damped spring so every workspace
// switch (flick, drag release, Shift+Arrows, Top Bar click, side click) locks directly onto
// the destination without waiting or jumping.
var carouselGlide = ui.Animation{Spring: ui.SpringOptions{Duration: 150 * time.Millisecond}}

// desatShader is a native GPU ColorEffect (Metal / D3D11 / OpenGL / CPU fallback) that
// continuously desaturates unfocused carousel cards from 1.0 (full color at center) down
// to 0.0 (pure achromatic monochrome on the side). At rest in center (focus >= 0.99),
// Effect(nil) drops the offscreen layer completely, freeing GPU VRAM and preserving native text crispness.
var (
	desatShader = shader.MustCompile("package main\n\nvar Saturation float\n\nfunc ColorEffect(pos vec2, color vec4) vec4 {\n\tlum := dot(color.rgb, vec3(0.2126, 0.7152, 0.0722))\n\treturn vec4(mix(vec3(lum), color.rgb, Saturation), color.a)\n}\n")
	desatSatVar = desatShader.Uniform("Saturation")
)

// carouselSpanAt returns the scroll distance between workspace i and its adjacent neighbor so
// focus curves remain exact even when single-pane and wider split workspaces sit side by side.
func carouselSpanAt(targets []float32, i int, fallback float32) float32 {
	if i >= 0 && i < len(targets) {
		var span float32
		if i > 0 {
			span = abs32(targets[i] - targets[i-1])
		}
		if i+1 < len(targets) {
			right := abs32(targets[i+1] - targets[i])
			if span == 0 || (right > 0 && right < span) {
				span = right
			}
		}
		if span > 0 {
			return span
		}
	}
	if fallback > 0 {
		return fallback
	}
	return 840
}

// wsFocusProgress returns a reactive [0..1] focus level for workspace i driven directly by
// ScrollState.X() at 120Hz so Top Bar tabs progressively brighten and bold as you scroll.
func (a *app) wsFocusProgress(i int) float32 {
	if a.home || a.overview {
		return 0
	}
	if a.carouselScroll != nil && i >= 0 && i < len(a.carouselTargets) {
		span := carouselSpanAt(a.carouselTargets, i, a.carouselPitch)
		d := abs32(a.carouselScroll.X()-a.carouselTargets[i]) / span
		return min(max(1-d, 0), 1)
	}
	if i == a.activeWS {
		return 1
	}
	return 0
}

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
	wsSpec string // "id:s,id2:m" so splitting/closing updates card widths cleanly
	winW   int
	dark   bool
	rev    int // only included outside carousel mode
}

func (a *app) currentStageKey(winW float32, darkMode bool) stageKey {
	_ = a.bothRev()
	if a.overview {
		return stageKey{mode: "overview", dark: darkMode, rev: a.bothRev()}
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
	// Plain mode (1 tab, narrow window, or carousel off): keep stage structural so live
	// streaming bumpData() ticks NEVER destroy promptBox, inline message editors, or FilePane!
	// Home screen still rebuilds on bothRev so live peer/thread lists stay fresh.
	if a.home || a.onScreen() == nil {
		return stageKey{mode: "plain-home", dark: darkMode, rev: a.bothRev()}
	}
	var sb strings.Builder
	sb.Grow(96)
	fmt.Fprintf(&sb, "ws%d|", a.activeWS)
	if a.dragging {
		sb.WriteString("D|")
	}
	if a.zoomed != nil {
		fmt.Fprintf(&sb, "Z%p|", a.zoomed)
	}
	if a.cardClickRev != nil {
		if r := a.cardClickRev["plain"]; r != 0 {
			fmt.Fprintf(&sb, "C%d|", r)
		}
	}
	top := a.onScreen()
	for _, pane := range top.tiles(nil) {
		fmt.Fprintf(&sb, "%p:%s", pane, pane.tab)
		if pane.shell {
			sb.WriteString(":sh")
		}
		if pane == a.active {
			sb.WriteString(":f")
		}
		if isFileTab(pane.tab) {
			if st := a.files[pane.tab]; st != nil {
				fmt.Fprintf(&sb, ":F%d:%v:%v:%v:%d:%d", len(st.content), st.loading, st.content != st.savedContent, st.saving, len(st.err), len(st.name))
			}
		} else if a.o != nil && a.o.tab(pane.tab) != nil {
			sb.WriteString(":T")
		}
		sb.WriteByte(';')
	}
	return stageKey{mode: "plain", wsSpec: sb.String(), dark: darkMode}
}

// cardRenderKey is a per-workspace reactive fingerprint so switching activeWS or streaming
// tokens in one workspace NEVER triggers Go layout rebuilds in other workspaces!
type cardRenderKey struct {
	mounted bool
	sig     string
}

func (a *app) wsCardRenderKey(idx int) cardRenderKey {
	// Read reactive signals so this card re-evaluates only when mount window or data changes.
	_ = a.bothRev()
	if idx < 0 || idx >= len(a.workspaces) {
		return cardRenderKey{}
	}
	mountCenter := a.activeWS
	if a.carouselMountWS != nil {
		mountCenter = a.carouselMountWS.Get()
	}
	dist := idx - mountCenter
	if dist < 0 {
		dist = -dist
	}
	// Keep neighbors of BOTH the settled mount center AND the active destination mounted so
	// adjacent conversations never drop out or show blank while gliding or switching rapidly.
	activeDist := idx - a.activeWS
	if activeDist < 0 {
		activeDist = -activeDist
	}
	mounted := dist <= carouselMountSpan || activeDist <= carouselMountSpan
	if !mounted {
		return cardRenderKey{mounted: false}
	}

	ws := a.workspaces[idx]
	var sb strings.Builder
	sb.Grow(96)
	if a.dragging {
		sb.WriteString("D|")
	}
	if a.zoomed != nil && idx == a.activeWS {
		fmt.Fprintf(&sb, "Z%p|", a.zoomed)
	}
	if a.cardClickRev != nil {
		if r := a.cardClickRev[ws.id]; r != 0 {
			sb.WriteString("C")
			sb.WriteString(strconv.Itoa(r))
			sb.WriteByte('|')
		}
	}
	// Purely structural workspace key: conversation streaming & status ticks update inside
	// conversation()'s own transcript DynamicOn so promptBox & TextArea NEVER unmount or
	// jump the caret to the end while editing mid-paragraph!
	for _, pane := range ws.root.tiles(nil) {
		sb.WriteString(pane.tab)
		if pane.shell {
			sb.WriteString(":sh")
		}
		if idx == a.activeWS && pane == a.active {
			sb.WriteString(":f")
		}
		if isFileTab(pane.tab) {
			if st := a.files[pane.tab]; st != nil {
				fmt.Fprintf(&sb, ":F%d:%v:%v:%v:%d:%d", len(st.content), st.loading, st.content != st.savedContent, st.saving, len(st.err), len(st.name))
			}
		} else if t := a.o.tab(pane.tab); t != nil {
			// Only rebuild outer card if tab transitions from missing -> present.
			sb.WriteString(":T")
		}
		sb.WriteByte(';')
	}
	return cardRenderKey{mounted: true, sig: sb.String()}
}

// scheduleCarouselSettle guarantees carouselTarget, carouselMountWS, and Top Bar focus settle
// cleanly after any animated glide (whether initiated by touchpad swipe, side click, or Top Bar).
func (a *app) scheduleCarouselSettle(scroll *ui.ScrollState, target int) {
	if scroll == nil || a.o == nil || a.o.win == nil {
		return
	}
	expected := target
	var settle func(int)
	settle = func(tries int) {
		if a.carouselScroll != scroll || a.activeWS != expected {
			return
		}
		if scroll.Scrolling() && tries > 0 {
			time.AfterFunc(60*time.Millisecond, func() {
				if a.o != nil && a.o.win != nil {
					a.o.win.Update(func() { settle(tries - 1) })
				}
			})
			return
		}
		if expected >= 0 && expected < len(a.carouselTargets) && abs32(scroll.X()-a.carouselTargets[expected]) > 1.5 {
			scroll.ScrollTo(a.carouselTargets[expected], 0)
		}
		a.carouselTarget = -1
		if a.carouselActiveWS != nil && a.carouselActiveWS.Peek() != expected {
			a.carouselActiveWS.Set(expected)
		}
		if a.carouselMountWS != nil && a.carouselMountWS.Peek() != expected {
			a.carouselMountWS.Set(expected)
		}
		a.scrollActiveTabIntoView()
		a.syncShownTabs()
		a.bump()
	}
	time.AfterFunc(200*time.Millisecond, func() {
		if a.o != nil && a.o.win != nil {
			a.o.win.Update(func() { settle(6) })
		}
	})
}

// syncCarouselScroll smoothly glides the persistent native ScrollSnap rail to workspace idx
// using card.ScrollIntoView (which routes through MyGo's native snap.reveal so layout bumps
// inside cards never cancel the 150ms spring glide).
func (a *app) syncCarouselScroll(idx int, instant bool) {
	if a.carouselActiveWS != nil {
		a.carouselActiveWS.Set(idx)
	}
	if a.carouselScroll == nil || idx < 0 || idx >= len(a.workspaces) {
		if a.carouselMountWS != nil {
			a.carouselMountWS.Set(idx)
		}
		return
	}
	targetX := float32(0)
	if idx < len(a.carouselTargets) {
		targetX = a.carouselTargets[idx]
	}
	if abs32(a.carouselScroll.X()-targetX) < 1 {
		a.carouselTarget = -1
		if a.carouselMountWS != nil {
			a.carouselMountWS.Set(idx)
		}
		return
	}
	if idx < len(a.carouselCards) {
		if instant {
			a.carouselTarget = -1
			a.carouselCards[idx].ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Center})
			if a.carouselMountWS != nil {
				a.carouselMountWS.Set(idx)
			}
			return
		}
		a.carouselTarget = idx
		anim := carouselGlide
		a.carouselCards[idx].ScrollIntoView(ui.ScrollIntoViewOptions{
			Align:     style.Center,
			Animation: &anim,
		})
		a.scheduleCarouselSettle(a.carouselScroll, idx)
		return
	}
	if instant {
		a.carouselTarget = -1
		a.carouselScroll.ScrollTo(targetX, 0)
		if a.carouselMountWS != nil {
			a.carouselMountWS.Set(idx)
		}
		return
	}
	a.carouselTarget = idx
	a.carouselScroll.ScrollTo(targetX, 0, carouselGlide)
	a.scheduleCarouselSettle(a.carouselScroll, idx)
}

// renderNativeCarousel mounts ONE persistent MyGo 1.0 ScrollSnap horizontal strip containing
// the REAL workspace components (single chats, files, terminals, and 2/3-pane splits) on a
// seamless pal.bg canvas — strictly bounded to 3 visible cards, zero rebuilds during glides,
// velocity-envelope flick unlock (no 1–2s lockout!), and strict vertical/horizontal axis-lock.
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
	if a.carouselActiveWS == nil {
		a.carouselActiveWS = ui.NewSignal(initialIdx)
	} else {
		a.carouselActiveWS.Set(initialIdx)
	}
	if a.carouselMountWS == nil {
		a.carouselMountWS = ui.NewSignal(initialIdx)
	} else {
		a.carouselMountWS.Set(initialIdx)
	}
	scroll.ScrollTo(targets[initialIdx], 0)
	if targets[initialIdx] > 1 {
		a.carouselTarget = initialIdx
		c.After(120*time.Millisecond, func() {
			if a.carouselScroll == scroll && a.carouselTarget == initialIdx {
				a.carouselTarget = -1
			}
		})
	} else {
		a.carouselTarget = -1
	}
	if !a.home && !isClientTab(a.tab) && a.active != nil && !a.active.shell {
		a.focus++
	}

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
			if abs32(x-targets[a.carouselTarget]) < 12 {
				settled := a.carouselTarget
				a.carouselTarget = -1
				if a.carouselActiveWS != nil && a.carouselActiveWS.Peek() != settled {
					a.carouselActiveWS.Set(settled)
				}
				if a.carouselMountWS != nil && a.carouselMountWS.Peek() != settled {
					a.carouselMountWS.Set(settled)
				}
				a.scrollActiveTabIntoView()
				a.syncShownTabs()
				a.bump()
			}
			return
		}
		idx := nearestIdx(x)
		if idx < len(targets) && abs32(x-targets[idx]) < 12 {
			if a.carouselMountWS != nil && a.carouselMountWS.Peek() != idx {
				a.carouselMountWS.Set(idx)
			}
			if idx != a.activeWS {
				a.selectWorkspaceFromCarousel(idx)
			}
		}
	}
	ui.Watch(scroll.X, func(x, _ float32) {
		if a.carouselScroll == scroll && len(a.workspaces) > 0 {
			// Keep Top Bar scroll following the currently centered workspace in real time during drags.
			if idx := nearestIdx(x); idx >= 0 && idx < len(a.workspaces) {
				if el, ok := a.wsTabEls[a.workspaces[idx].id]; ok && a.wsLastScrolledID != a.workspaces[idx].id {
					a.wsLastScrolledID = a.workspaces[idx].id
					el.ScrollIntoView(ui.ScrollIntoViewOptions{})
				}
			}
		}
		syncFromScroll(x)
	})
	ui.Watch(scroll.Scrolling, func(scrolling, was bool) {
		if !scrolling && was {
			syncFromScroll(scroll.X())
		}
	})

	// Native-momentum 1-card-per-flick + zero-lockout rapid multi-swipe + rock-solid progressive drag:
	//   - Vertical gestures lock immediately (zero sideways drift even at top/bottom of a chat).
	//   - Horizontal mode unlocks on clear horizontal intent (>10px & >2.2:1 dx/dy).
	//   - Quick flick snaps IMMEDIATELY in-flight (0ms wait!) by STRICTLY ±1 workspace via our 150ms
	//     spring WITHOUT rebuilding any cards mid-glide.
	//   - macOS inertial coasting (ev.Momentum == true) after a snap is ALWAYS swallowed completely,
	//     so one hard trackpad flick can NEVER skip 2 or 3 conversations!
	//   - The VERY INSTANT fingers touch back down (!ev.Momentum after momentum, or direction flip,
	//     or >140ms pause), a fresh ±1 swipe unlocks immediately with zero lockout.
	var (
		axisLock         int // 0=undecided, 1=vertical, 2=horizontal
		lastEventAt      time.Time
		gestureStart     time.Time
		snappedInGesture bool
		sawMomentum      bool
		snappedDir       float32 // -1 or +1
		peakAbsDX        float32
		accAbsX          float32
		accAbsY          float32
		dragDeltaX       float32
		dragSeq          int
		dragStartWS      int
		liveX            float32
	)
	maxScrollX := targets[n-1]

	clampStep := func(base, target int) int {
		if target > base+1 {
			target = base + 1
		} else if target < base-1 {
			target = base - 1
		}
		return min(max(target, 0), len(targets)-1)
	}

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

	// glideTo switches active workspace and launches the 150ms magnetic spring WITHOUT rebuilding
	// card subtrees during the glide (zero stutter!). Neighbor mounting and Top Bar active state
	// settle cleanly once landed via scheduleCarouselSettle.
	glideTo := func(target int) {
		target = min(max(target, 0), len(targets)-1)
		if target != a.activeWS {
			a.selectWorkspaceQuiet(target)
		} else {
			// Spring back cleanly to the exact centered offset when a small drag cancels.
			a.carouselTarget = target
			scroll.ScrollTo(targets[target], 0, carouselGlide)
			a.scheduleCarouselSettle(scroll, target)
		}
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
		target := clampStep(base, nearestIdx(liveX))
		cardSpan := widths[base] + carouselGap
		if target == base && abs32(dragDeltaX) >= cardSpan*0.18 {
			if dragDeltaX > 0 && base+1 < len(targets) {
				target = base + 1
			} else if dragDeltaX < 0 && base-1 >= 0 {
				target = base - 1
			}
		}
		glideTo(target)
	}

	// Outer Clip container guarantees nothing inside the scrolling rail can ever bleed onto the Top Bar,
	// and anchors the subtle Linear-style left/right edge atmospheric fade strips.
	clipHost := ui.Box().Style(
		style.Position(style.Relative),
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
				dx, dy := ev.DX, ev.DY
				if !ev.Precise {
					dx, dy = ev.Distance()
				}
				adx, ady := abs32(dx), abs32(dy)

				if !ev.Momentum && now.Sub(lastEventAt) > 150*time.Millisecond {
					axisLock = 0
					snappedInGesture = false
					sawMomentum = false
					peakAbsDX = 0
					accAbsX, accAbsY = 0, 0
					dragDeltaX = 0
					gestureStart = now
					dragStartWS = a.activeWS
					liveX = scroll.X()
				}
				lastEventAt = now

				// Once a flick has snapped by ±1, NEVER allow the same stroke or its macOS inertial
				// momentum tail (ev.Momentum == true) to skip a 2nd or 3rd conversation!
				// Unlock immediately only on genuine new user input: fingers returning after momentum
				// (!ev.Momentum && sawMomentum), explicit direction reversal while touching, or pause.
				if snappedInGesture {
					if ev.Momentum {
						sawMomentum = true
						if adx > ady*1.2 {
							return true
						}
						if ady >= 0.5 && canActiveScrollY(dy) {
							return false
						}
						return true
					}
					reversed := dx*snappedDir < -2.0
					freshTouchAfterMomentum := sawMomentum && adx >= 2.0
					if reversed || freshTouchAfterMomentum {
						snappedInGesture = false
						sawMomentum = false
						peakAbsDX = 0
						axisLock = 0
						accAbsX, accAbsY = 0, 0
						dragDeltaX = 0
						gestureStart = now
						dragStartWS = a.activeWS
						liveX = scroll.X()
					} else {
						if adx > peakAbsDX {
							peakAbsDX = adx
						}
						if adx > ady*1.2 {
							return true
						}
						if ady >= 0.5 && canActiveScrollY(dy) {
							return false
						}
						return true
					}
				}

				// If inertial momentum arrives mid-horizontal-drag (fingers just lifted off trackpad),
				// commit the ±1 snap ONCE right now and swallow the rest of the momentum coast!
				if ev.Momentum {
					if axisLock == 2 {
						sawMomentum = true
						snappedInGesture = true
						if dragDeltaX >= 0 {
							snappedDir = 1
						} else {
							snappedDir = -1
						}
						base := min(max(dragStartWS, 0), len(targets)-1)
						target := clampStep(base, nearestIdx(liveX))
						if target == base && (abs32(dragDeltaX) >= 24 || adx >= 5) {
							if dx > 0 || dragDeltaX > 0 {
								target = clampStep(base, base+1)
							} else if dx < 0 || dragDeltaX < 0 {
								target = clampStep(base, base-1)
							}
						}
						dragSeq++
						glideTo(target)
						return true
					}
					if axisLock == 1 || (ady >= adx*0.8 && canActiveScrollY(dy)) {
						return false
					}
					return true
				}

				accAbsX += adx
				accAbsY += ady

				if axisLock == 0 {
					switch {
					case accAbsX >= 10 && accAbsX > accAbsY*2.2:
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

				// Locked horizontal: snap IMMEDIATELY in-flight on a quick flick by STRICTLY ±1!
				a.carouselTarget = -1
				dragDeltaX += dx
				elapsed := now.Sub(gestureStart)
				if adx >= 14 || (elapsed < 160*time.Millisecond && abs32(dragDeltaX) >= 34) {
					nextIdx := dragStartWS
					dir := float32(0)
					if dragDeltaX > 0 && nextIdx+1 < len(targets) {
						nextIdx++
						dir = 1
					} else if dragDeltaX < 0 && nextIdx-1 >= 0 {
						nextIdx--
						dir = -1
					}
					if dir != 0 {
						snappedInGesture = true
						sawMomentum = false
						snappedDir = dir
						peakAbsDX = adx
						dragSeq++
						glideTo(nextIdx)
						return true
					}
				}

				// Slow held progressive drag: smooth 1:1 finger tracking strictly bounded within
				// ±1 adjacent workspace from dragStartWS so one drag never skips multiple conversations.
				base := min(max(dragStartWS, 0), len(targets)-1)
				minX := targets[max(base-1, 0)]
				maxX := targets[min(base+1, len(targets)-1)]
				nextX := liveX + dx
				if nextX < minX {
					nextX = minX
				} else if nextX > maxX {
					nextX = maxX
				}
				if nextX < 0 {
					nextX = 0
				} else if nextX > maxScrollX {
					nextX = maxScrollX
				}
				liveX = nextX
				scroll.ScrollTo(liveX, 0)

				dragSeq++
				seq := dragSeq
				c.After(120*time.Millisecond, func() {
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
				span := carouselSpanAt(targets, idx, cardW+carouselGap)

				focusOf := func() float32 {
					d := abs32(scroll.X()-targetX) / span
					return min(max(1-d, 0), 1)
				}

				// Dedicated per-card GPU uniform buffer for continuous saturation (0% side -> 100% center).
				// No static card.Cache(): Effect(fx) allocates an offscreen GPU layer ONLY when off-center,
				// and Effect(nil) frees that VRAM immediately when centered!
				vals := desatShader.NewValues().Float(desatSatVar, 1)
				fx := desatShader.Effect(shader.Options{Values: vals})

				card := ui.Box().
					Key("carousel-card-"+ws.id).
					Style(
						style.Width(cardW),
						style.Height(style.Fill),
						style.NoShrink(true),
						style.SnapAlign(style.Center),
						style.Background(pal.bg),
						style.Overflow(style.Clip),
						style.Opacity(func() float32 { return 0.34 + 0.66*focusOf() }),
					)
				a.carouselCards[idx] = card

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
					// Persistent wrapper: inner layout rebuilds ONLY when THIS card's own data or
					// mount state changes — NEVER just because another workspace streamed or focused!
					ui.Box().Style(
						style.Position(style.Relative),
						style.Width(style.Fill),
						style.Height(style.Fill),
					).Children(func() {
						ui.DynamicOn(func() cardRenderKey {
							return a.wsCardRenderKey(idx)
						}, func(k cardRenderKey) {
							if !k.mounted || idx >= len(a.workspaces) {
								return
							}
							curWS := a.workspaces[idx]
							isCenter := idx == a.activeWS
							defer beginClickScope(c, "card:"+curWS.id)()

							prevNeighbor := a.carouselNeighbor
							prevRoot := a.carouselRoot
							prevQuiet := quietAnim
							a.carouselNeighbor = !isCenter
							a.carouselRoot = curWS.root
							quietAnim = !isCenter
							defer func() {
								a.carouselNeighbor = prevNeighbor
								a.carouselRoot = prevRoot
								quietAnim = prevQuiet
							}()

							ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
								a.layout(curWS.root, isCenter, isCenter)
							})
						})

						// Lightweight 1-node click cover toggled reactively by activeWSSig without
						// EVER tearing down or rebuilding the card's real conversation underneath!
						ui.Show(func() bool {
							return a.carouselActiveWS != nil && a.carouselActiveWS.Get() != idx
						}, func() {
							cover := ui.Box().Key("carousel-hit-"+ws.id).Style(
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

		// Subtle Linear-style atmospheric edge fade (softens outer 110px into pal.bg without
		// dropping borders to zero opacity; IgnoreInput lets clicks & scrolls pass right through).
		ui.Box().IgnoreInput(true).Style(
			style.Position(style.Absolute),
			style.Top(0),
			style.Bottom(0),
			style.Left(0),
			style.Width(110),
			ui.GradientFill(ui.LinearGradient{
				From:  pal.bg.Alpha(0.58),
				To:    pal.bg.Alpha(0),
				Angle: 90,
			}),
		)
		ui.Box().IgnoreInput(true).Style(
			style.Position(style.Absolute),
			style.Top(0),
			style.Bottom(0),
			style.Right(0),
			style.Width(110),
			ui.GradientFill(ui.LinearGradient{
				From:  pal.bg.Alpha(0),
				To:    pal.bg.Alpha(0.58),
				Angle: 90,
			}),
		)
	})
}

// selectWorkspaceQuiet switches active workspace state and launches the smooth 150ms spring glide
// WITHOUT triggering a global a.bump() on Frame 0 (zero stutter during touchpad glides!).
func (a *app) selectWorkspaceQuiet(i int) {
	if !a.activateWorkspace(i) {
		return
	}
	a.syncCarouselScroll(i, false)
}

// selectWorkspaceFromCarousel updates active workspace state after native ScrollSnap settles
// on card idx, without issuing a redundant ScrollIntoView.
func (a *app) selectWorkspaceFromCarousel(i int) {
	if i == a.activeWS || !a.activateWorkspace(i) {
		return
	}
	if a.carouselActiveWS != nil {
		a.carouselActiveWS.Set(i)
	}
	if a.carouselMountWS != nil {
		a.carouselMountWS.Set(i)
	}
	a.bump()
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
