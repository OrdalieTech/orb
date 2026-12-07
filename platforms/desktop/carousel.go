package main

import (
	"cmp"
	"fmt"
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
)

// carouselGlide is a crisp, critically-damped 185ms spring so every screen switch
// (flick, Shift+Arrows, Top Bar click, side click) glides smoothly without ever jumping.
var carouselGlide = ui.Animation{Spring: ui.SpringOptions{Duration: 185 * time.Millisecond}}

// desatShader is a native GPU ColorEffect (Metal / D3D11 / OpenGL / CPU fallback) that
// continuously desaturates unfocused carousel cards from 1.0 (full color at center) down
// to 0.0 (pure achromatic monochrome on the side) as the native ScrollSnap rail glides.
var (
	desatShader = shader.MustCompile("package main\n\nvar Saturation float\n\nfunc ColorEffect(pos vec2, color vec4) vec4 {\n\tlum := dot(color.rgb, vec3(0.2126, 0.7152, 0.0722))\n\treturn vec4(mix(vec3(lum), color.rgb, Saturation), color.a)\n}\n")
	desatSatVar = desatShader.Uniform("Saturation")
)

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

// stageKey uniquely identifies the structural workspace mode. In carousel mode it intentionally
// excludes a.rev and a.activeWS so the native ScrollSnap rail NEVER unmounts or interrupts its
// spring glide when scrolling, switching tabs, typing, or streaming live agent updates.
type stageKey struct {
	mode  string
	wsIDs string
	winW  int
	dark  bool
	rev   int // only included outside carousel mode
}

func (a *app) currentStageKey(winW float32, darkMode bool) stageKey {
	rev := a.bothRev()
	if a.overview {
		return stageKey{mode: "overview", dark: darkMode, rev: rev}
	}
	if a.carouselActive(winW) {
		ids := make([]string, len(a.workspaces))
		for i, ws := range a.workspaces {
			ids[i] = ws.id
		}
		return stageKey{
			mode:  "carousel",
			wsIDs: strings.Join(ids, ","),
			winW:  int(winW),
			dark:  darkMode,
		}
	}
	return stageKey{mode: "plain", dark: darkMode, rev: rev}
}

// syncCarouselScroll smoothly glides the persistent native ScrollSnap rail to workspace idx
// using card.ScrollIntoView (which routes through MyGo's native snap.reveal so layout bumps
// inside cards never cancel the 185ms spring glide).
func (a *app) syncCarouselScroll(idx int, instant bool) {
	if a.carouselScroll == nil || a.carouselPitch <= 0 || idx < 0 || idx >= len(a.workspaces) {
		return
	}
	targetX := float32(idx) * a.carouselPitch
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

// renderNativeCarousel mounts ONE persistent MyGo 1.0 ScrollSnap(SnapMandatory) horizontal strip
// containing every workspace at its real full reading width (760–860px) on a single seamless
// pal.bg canvas — zero vertical separators, native macOS touchpad physics & spring easing, and
// live GPU shader desaturation driven continuously by ScrollState.X().
func (a *app) renderNativeCarousel(winW float32) {
	pal := p()
	cardW := min(max(winW*0.58, carouselCenterMin), carouselCenterMax)
	pitch := cardW + carouselGap
	sidePad := max((winW-cardW)/2, 0)

	scroll := ui.NewScrollState()
	a.carouselScroll = scroll
	a.carouselPitch = pitch
	a.carouselTarget = -1
	n := len(a.workspaces)
	a.carouselCards = make([]ui.Element, n)

	// Position immediately at the active workspace on first layout (zero frame-1 jump!).
	initialIdx := min(max(a.activeWS, 0), max(0, n-1))
	scroll.ScrollTo(float32(initialIdx)*pitch, 0)

	// Sync a.activeWS whenever native ScrollSnap finishes a touchpad swipe or spring glide.
	syncFromScroll := func(x float32) {
		if a.carouselScroll != scroll || len(a.workspaces) == 0 || scroll.Scrolling() {
			return
		}
		if a.carouselTarget >= 0 {
			wantX := float32(a.carouselTarget) * pitch
			if abs32(x-wantX) < 4 {
				a.carouselTarget = -1
			}
			return
		}
		idx := int(math.Round(float64(x / pitch)))
		idx = min(max(idx, 0), len(a.workspaces)-1)
		targetX := float32(idx) * pitch
		if abs32(x-targetX) < 4 && idx != a.activeWS {
			a.selectWorkspaceFromCarousel(idx)
		}
	}
	ui.Watch(scroll.X, func(x, _ float32) {
		syncFromScroll(x)
	})
	ui.Watch(scroll.Scrolling, func(scrolling, was bool) {
		if !scrolling && was {
			syncFromScroll(scroll.X())
		}
	})

	// Native MyGo 1.0 horizontal snap scroll container — handles touchpad drag, momentum fling,
	// rubber-banding, and spring snap completely natively in the engine!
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
			style.Padding(0, sidePad),
		)

	strip.Children(func() {
		for idx := range a.workspaces {
			idx := idx
			ws := a.workspaces[idx]
			targetX := float32(idx) * pitch
			title := a.carouselWorkspaceTitle(ws)

			focusOf := func() float32 {
				d := abs32(scroll.X()-targetX) / pitch
				return min(max(1-d, 0), 1)
			}

			// Dedicated per-card GPU uniform buffer for continuous saturation (0% side -> 100% center).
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
					style.Opacity(func() float32 { return 0.44 + 0.56*focusOf() }),
				)
			a.carouselCards[idx] = card

			// Apply GPU grayscale ColorEffect whenever the card is off-center (focus < 0.99);
			// drop the effect at rest in center stage so text renders at native crispness with zero overhead!
			applySat := func(f float32) {
				if f >= 0.99 {
					card.Effect(nil)
					return
				}
				vals.Float(desatSatVar, f)
				card.Effect(fx)
				card.Repaint()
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
				// Inner card body reacts to UI & Mitosis data updates WITHOUT ever
				// unmounting the outer ScrollSnap strip or interrupting its native spring!
				ui.DynamicOn(a.bothRev, func(int) {
					if idx >= len(a.workspaces) {
						return
					}
					curWS := a.workspaces[idx]
					if idx == a.activeWS {
						ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
							a.layout(curWS.root, true, true)
						})
						return
					}
					// Off-center card: lightweight read-only full-width mirror (no duplicate TextArea/Shortcuts).
					// Clicking anywhere on the side workspace glides it smoothly into center!
					side := ui.Box().Key("carousel-hit-"+curWS.id).Style(
						style.Width(style.Fill),
						style.Height(style.Fill),
						style.Cursor(style.CursorPointer),
					).Tooltip(fmt.Sprintf("Switch to %s (%d)", title, idx+1))
					onPress(side, func() {
						a.selectWorkspace(idx, true)
						a.bump()
					})
					side.Children(func() {
						a.renderNeighborMirror(curWS)
					})
				})
			})
		}
	})
}

// selectWorkspaceFromCarousel updates active workspace state after native ScrollSnap settles
// on card idx, without issuing a redundant ScrollTo.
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

// renderNeighborMirror draws a neighbor workspace's real conversation or file at full reading
// width without mounting interactive inputs or mutating a.building. True GPU grayscale is
// applied cleanly by desatShader on the enclosing card.
func (a *app) renderNeighborMirror(ws *workspace) {
	pal := p()
	panes := ws.root.tiles(nil)
	if len(panes) == 0 {
		return
	}
	pane := panes[0]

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

	t := a.o.tab(pane.tab)
	rows := a.o.rows[pane.tab]
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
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

		whereLabel := device
		modelLabel := ""
		busy := false
		asking := false
		hueIdx := 0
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
			asking = t.Ask != nil
			hueIdx = a.o.hue(t.Peer)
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
					where(hueIdx, false, asking, pal.fg)
					ui.Text(whereLabel).Style(style.FontSize(small), style.TextColor(pal.mute), style.SingleLine(true))
					if modelLabel != "" {
						ui.Text(modelLabel).Style(style.FontSize(small), style.TextColor(pal.meta), style.SingleLine(true))
					}
					ui.Spacer()
					btnBg, glyph := pal.fg.Alpha(0.35), "↑"
					if busy {
						btnBg, glyph = rupture, "■"
					}
					ui.Row().Style(style.Width(28), style.Height(28), style.Radius(99), style.Background(btnBg), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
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

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
