package main

import (
	"cmp"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// composerFoot is the composer's foot: attach and where the conversation runs at left; at right
// the model with its level bars, the context mini dial, the plan mini orbits (which open Usage)
// and the square send button (stop while it runs, steer once something is written; ⌘⏎ queues).
// A new conversation's foot keeps attach, the ⇥ hint for the route's stops, the plan and send.
func (a *app) composerFoot(t *Tab, id string, tilePtr *tile, empty bool, sendNow func()) {
	foot := ui.Row().Key("composer-foot").Style(s.Width(s.Fill), s.Margin(10, 0, 0, -6), s.Gap(4), s.Align(s.Center))
	size := foot.Size()
	foot.Children(func() {
		ui.DynamicOn(func() footRoom {
			w := size.Get().Width
			if w <= 0 && a.windowWidth != nil {
				// Not laid out yet: the pane's width, less the composer's margins.
				w = a.windowWidth() - a.sidebarRenderedWidth() - 2*logPad - 24
			}
			return roomFor(w)
		}, func(room footRoom) { a.composerFootIn(t, id, tilePtr, empty, sendNow, room) })
	})
}

// footRoom is how much the composer's foot can show: everything, then without the percents beside
// the dial and the orbits and with the folder alone, then with the device's diamond alone and the
// model's name short. The send key always shows.
type footRoom int

const (
	footTight footRoom = iota
	footNarrow
	footFull
)

func roomFor(w float32) footRoom {
	switch {
	case w <= 0 || w >= 540:
		return footFull
	case w >= 400:
		return footNarrow
	}
	return footTight
}

func (a *app) composerFootIn(t *Tab, id string, tilePtr *tile, empty bool, sendNow func(), room footRoom) {
	o, pal := a.o, p()
	{
		attach := iconButton("attach", "plus", "Attach files  (or drop, or paste)")
		onPress(attach, func() { a.attachChosen(t, id) })
		if t != nil {
			where, folder := a.convWhere(t)
			wh := chipButton(func() {
				diamond(hue(o.hue(t.Peer), pal.fg), 8)
				said := strings.Join(nonEmpty(where, folder), " · ")
				if room == footNarrow {
					said = cmp.Or(folder, where)
				}
				if room > footTight {
					ui.Text(said).Style(s.FontSize(13), s.TextColor(pal.mute), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.MaxWidth(240), s.Ellipsis("…"))
				}
			}).Style(s.Shrink(1), s.MinWidth(0)).Label(strings.Join(nonEmpty(where, folder), " · ")).Tooltip(cmp.Or(tidy(t.CWD), where))
			if tilePtr != nil {
				wh.Ref(&tilePtr.whereAt)
			}
		} else {
			ui.Row().Style(s.Gap(7), s.Align(s.Center), s.Padding(0, 4)).Children(func() {
				keyCap("⇥", pal.onFloat(), pal.meta)
				ui.Text("next stop").Style(s.FontSize(secondary), s.TextColor(pal.faint), s.SingleLine(true))
			})
		}
		ui.Spacer()
		ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			if t != nil {
				model := chipButton(func() {
					name := cmp.Or(modelName(t.Model), "model")
					if t.Model == "" && len(t.Models) == 0 && t.Loaded {
						name = "connect a provider"
					}
					most := float32(200)
					if room == footTight {
						most = 96
					}
					ui.Text(name).Style(s.Font(machine), s.FontSize(13), s.TextColor(pal.mute), s.SingleLine(true), s.MaxWidth(most), s.Ellipsis("…"))
					levelBars(t)
				})
				if tilePtr != nil {
					model.Ref(&tilePtr.modelAt)
				}
				onPress(model.Tooltip("Model and reasoning  "+map[bool]string{true: "⌃M", false: "Ctrl+M"}[macKeys]), func() {
					a.activate(tilePtr)
					a.chooseModel(t, false)
				})
				if t.Context > 0 {
					tip := "Context window in use"
					if t.Tokens > 0 && t.ContextWindow > 0 {
						tip = fmt.Sprintf("%s of %s tokens", formatTokens(t.Tokens), formatTokens(t.ContextWindow))
					}
					ctx := chipButton(func() {
						dial("composer:"+t.ID, t.Context, 15, false)
						if room == footFull {
							ui.Text(fmt.Sprintf("%.0f%%", t.Context*100)).Style(s.Font(machine), s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true))
						}
					}).Tooltip(fmt.Sprintf("%.0f%% · %s", t.Context*100, tip))
					onPress(ctx, func() { a.contextInfo(t) })
				}
			}
			// The model's own provider's plan windows, else what the device spent on that provider
			// this week; never another provider's plan (DESIGN.md, Plan or spend).
			if u := a.planFor(t); u != nil {
				if ws := windowOrbits(u, time.Now()); len(ws) > 0 {
					tip := strings.Join(nonEmpty(planName(t, u), "plan windows"), " · ")
					plan := chipButton(func() {
						orbits(ws, 26, 14, false, nil)
						if room == footFull {
							ui.Text(fmt.Sprintf("%.0f%%", ws[0].used*100)).Style(s.Font(machine), s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true))
						}
					}).Label(tip).Tooltip(tip)
					onPress(plan, func() { a.openUsage() })
				}
			} else if d, provider := a.spendFor(t); d > 0 {
				peer, _ := a.planOf(t)
				tip := fmt.Sprintf("%s on %s this week, on %s", money(d), provider, a.deviceName(peer))
				spend := chipButton(func() {
					ui.Text(money(d)).Style(s.Font(machine), s.FontWeight(s.Light), s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true))
				}).Label(tip).Tooltip(tip)
				onPress(spend, func() { a.openUsage() })
			}
			busy := t != nil && t.Busy
			switch {
			case busy && empty:
				stop := sendButton("stop", pal.fg, pal.panel).Tooltip("Stop  esc")
				onPress(stop, func() { o.send("abort", "tab", id) })
			case busy:
				steer := chipButton(func() {
					ui.Text("steer").Style(s.FontSize(13), s.TextColor(pal.fg), s.SingleLine(true))
				}).Tooltip("Steer it now  ⏎ · queue for when the run ends  ⌘⏎")
				onPress(steer, sendNow)
			default:
				b := sendButton("up", pal.fg, pal.panel).Tooltip("Send  ⏎ · new line  ⇧⏎")
				if empty {
					b.Style(s.Opacity(0.3))
				} else {
					onPress(b, sendNow)
				}
			}
		})
	}
}

// chipButton is a quiet control of the composer's foot: its content on no fill until the pointer
// is over it.
func chipButton(body func()) ui.Element {
	pal := p()
	return ui.Row().Style(
		s.Height(30), s.Padding(0, 9), s.Gap(8), s.Radius(rowR), s.Align(s.Center), s.NoShrink(true),
		s.Hover(s.Background(pal.onFloat())), ui.Animate(&ui.Transition{Animation: hovering, Colors: true, Pose: true}),
	).Children(body)
}

// sendButton is the composer's square action: send (an arrow) or stop (a square), fg on panel.
func sendButton(kind string, fill, ink s.Color) ui.Element {
	size := float32(11)
	if kind == "up" {
		size = 14
	}
	return ui.Row().Key("send-"+kind).Style(s.Width(34), s.Height(34), s.Margin(0, 0, 0, 6), s.Radius(rowR), s.Background(fill), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		icon(kind, size, ink)
	})
}

// attachChosen asks for files to attach with the system's dialog, as dropping them does.
func (a *app) attachChosen(t *Tab, id string) {
	machine := a.promptMachine(t)
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Attach files", Multiple: true})
		if err != nil || len(paths) == 0 || a.o == nil || a.o.win == nil {
			return
		}
		a.o.win.Update(func() {
			for _, f := range paths {
				a.attachFile(id, machine, f)
			}
			a.bumpData()
		})
	}()
}

// The route of a new conversation: its stops on one line, each a control. The reasoning stop
// shows only when the model has levels.
var routeStops = []string{"device", "folder", "model", "reasoning"}

// The route's measures: a column per stop of its 16 caption row, 6, the 22 lane its ring sits in,
// 6 and its value; rings 14 across; a hop stops 3 short of a ring, or of the focused stop's 32×13
// orbit. The route spans the composer under it, at most 700.
const (
	routeCaption, routeLane, routeSpace = 16, 22, 6
	routeRing, routeClear               = 7, 3
	routeOrbitW, routeOrbitH            = 32, 13
	routeMinGap, routeMinStop           = 12, 56
	routeMaxWidth                       = 700
)

// routeShrink is the order the stops give way in when the route overflows: model, folder, device,
// reasoning.
var routeShrink = []int{2, 1, 0, 3}

// routeLayout lays stops across w from their natural widths (the wider of caption and value): an
// equal pitch while each fits its share, otherwise each at its natural width with the gaps sharing
// what is left, at least 12. When even that overflows, the stops give way in routeShrink's order,
// each down to 56, and their values end in "…". It returns each stop's width and the gap between.
func routeLayout(w float32, natural []float32) (widths []float32, gap float32) {
	n := len(natural)
	if n == 0 {
		return nil, 0
	}
	pitch := w / float32(n)
	if !slices.ContainsFunc(natural, func(v float32) bool { return v > pitch }) {
		return slices.Repeat([]float32{pitch}, n), 0
	}
	widths = slices.Clone(natural)
	sum := func() (t float32) {
		for _, v := range widths {
			t += v
		}
		return t
	}
	over := sum() + routeMinGap*float32(n-1) - w
	for _, i := range routeShrink {
		if i < n && over > 0 {
			give := min(over, max(0, widths[i]-routeMinStop))
			widths[i] -= give
			over -= give
		}
	}
	if n > 1 {
		gap = max(routeMinGap, (w-sum())/float32(n-1))
	}
	return widths, gap
}

// routeCenters returns where each stop's ring sits along the route.
func routeCenters(widths []float32, gap float32) []float32 {
	xs := make([]float32, len(widths))
	x := float32(0)
	for i, v := range widths {
		xs[i] = x + v/2
		x += v + gap
	}
	return xs
}

// routeWidth is the route's width in a pane room wide: the composer's under it, which keeps the
// pane's 24 margins and its own.
func routeWidth(room float32) float32 {
	if room <= 0 {
		return routeMaxWidth
	}
	return max(min(routeMaxWidth, room-2*24-2*logPad), 0)
}

// routeCount is how many stops the route has: the reasoning stop only for a model with levels.
func routeCount(on *Tab) int {
	if on != nil && len(on.Levels) > 0 {
		return len(routeStops)
	}
	return len(routeStops) - 1
}

// hopHeight is how high a hop rises over the length it draws: 5%, kept between 4 and 8.
func hopHeight(span float32) float32 { return min(8, max(4, span*0.05)) }

// textWidth is how wide text sets in a style, rounded up.
func textWidth(text string, st s.Attr) float32 {
	return float32(math.Ceil(float64(ui.ShapeText(text, st, 0).Width)))
}

// route is where a new conversation starts, read like a hardware panel: device, folder, model and
// reasoning as stops on one hairline that hops from ring to ring. Each stop is a column centred on
// its ring, its lowercase caption in Term Curly above and its value in Orb Sans below. The line and
// every ring share one ink (faint) and one 1px stroke, and each hop stops 3 short of the rings it
// joins; only the device's hue dot and the focused stop carry colour. The focus (an amber ring in
// a tilted amber orbit) shows only once ⇥ has moved through the stops, so the pointer never sees an
// arbitrary highlighted stop. A click on a stop, or ⏎ on an empty composer, opens its control.
func (a *app) route(w float32) {
	o, pal := a.o, p()
	peer := cmp.Or(a.target[0], o.state.Self)
	on := a.nextOn(peer)
	deviceName := device
	if m := o.machine(peer); m != nil && !m.Self {
		deviceName = m.Name
	}
	folder := "home"
	if a.target[1] != "" {
		folder = path.Base(strings.ReplaceAll(a.target[1], `\`, "/"))
	}
	model, level := "model", "default"
	var levels []string
	if on != nil {
		model = cmp.Or(modelName(on.Model), model)
		if on.Model == "" && len(on.Models) == 0 && on.Loaded {
			model = "connect a provider"
		}
		level = cmp.Or(on.Thinking, level)
		levels = on.Levels
	}
	values := []string{deviceName, folder, model, level}[:routeCount(on)]
	n := len(values)
	focus := -1
	if a.routeKeyed {
		focus = min(max(a.routeStop, 0), n-1)
	}
	// The encoder's needle: the level's share of the levels, none for an unknown or default level.
	needle := -1.0
	if i := slices.Index(levels, level); i >= 0 {
		needle = 1
		if len(levels) > 1 {
			needle = float64(i) / float64(len(levels)-1)
		}
	}
	dot := pal.fg
	if peer != o.state.Self {
		dot = hue(o.hue(peer), pal.fg)
	}
	captionFont := s.Of(s.Font(machine), s.FontSize(labelSize))
	valueFont := s.Of(s.Font(human), s.FontSize(14.5))
	natural := make([]float32, n)
	for i, v := range values {
		natural[i] = max(textWidth(routeStops[i], captionFont), textWidth(v, valueFont))
	}
	widths, gap := routeLayout(w, natural)
	xs := routeCenters(widths, gap)
	// How far each stop shows the focus, easing in and out over 120 ms: the ring fills, the orbit
	// grows from 0.8 and fades in, and the hops beside it step back to clear the orbit.
	lit := func(pt *ui.Painter, i int) float32 {
		v := 0.0
		if i == focus {
			v = 1
		}
		return float32(eased(pt, fmt.Sprintf("route:%p:%d", a, i), v, 120*time.Millisecond))
	}
	clear := func(pt *ui.Painter, i int) float32 {
		return routeRing + (routeOrbitW/2-routeRing)*lit(pt, i) + routeClear
	}
	ui.Row().Key("route").Style(s.Width(w), s.Gap(gap), s.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
		y := r.Y + routeCaption + routeSpace + routeLane/2
		var hops ui.Path
		drawn := false
		for i := 0; i+1 < n; i++ {
			x0, x1 := r.X+xs[i]+clear(pt, i), r.X+xs[i+1]-clear(pt, i+1)
			if x1 <= x0 {
				continue
			}
			// A quadratic curve peaks at half its control point's offset.
			hops.MoveTo(x0, y).QuadTo((x0+x1)/2, y-2*hopHeight(x1-x0), x1, y)
			drawn = true
		}
		if drawn {
			pt.StrokePath(&hops, 1, pal.faint)
		}
	}).Children(func() {
		for i, v := range values {
			stop := ui.Column().Key(routeStops[i]).Style(s.Width(widths[i]), s.NoShrink(true), s.Align(s.Center), s.Gap(routeSpace)).Children(func() {
				ui.Row().Style(s.Height(routeCaption), s.Align(s.Center)).Children(func() {
					ui.Text(routeStops[i]).Style(captionFont, s.TextColor(pal.faint), s.SingleLine(true))
				})
				ui.Box().Style(s.Width(s.Fill), s.Height(routeLane)).Draw(func(pt *ui.Painter, r ui.Rect) {
					cx, cy := r.X+r.W/2, r.Y+r.H/2
					on := lit(pt, i)
					ink := pal.fg.Mix(pal.onAmber, on)
					drawRouteRing(pt, cx, cy, on)
					switch i {
					case 0:
						var d ui.Path
						pt.FillPath(d.Circle(cx, cy, 2), dot.Mix(pal.onAmber, on))
					case 3:
						if needle >= 0 {
							t := eased(pt, fmt.Sprintf("route:%p:needle", a), needle, 200*time.Millisecond)
							ang := (135 + 270*t) * math.Pi / 180
							const reach = routeRing - 2.5
							var line ui.Path
							line.MoveTo(cx, cy).LineTo(cx+reach*float32(math.Cos(ang)), cy+reach*float32(math.Sin(ang)))
							pt.StrokePath(&line, stroke, ink)
						}
					}
				})
				ui.Text(v).Style(valueFont, s.TextColor(pal.fg), s.SingleLine(true), s.MaxWidth(widths[i]), s.Ellipsis("…"))
			}).Tooltip(map[int]string{0: "Device", 1: cmp.Or(tidy(a.target[1]), "Folder"), 2: "Model", 3: "Reasoning"}[i])
			switch i {
			case 0:
				stop.Ref(&a.routeWhere)
			case 2:
				stop.Ref(&a.routeModel)
			}
			onPress(stop, func() {
				a.routeStop = i
				a.openStop(i)
			})
		}
	})
}

// drawRouteRing paints a stop's ring centred on (cx, cy): 14 across, its 1px border inside in the
// line's ink. on (0 to 1) is how far it shows the focus: filled amber, its border amber, over an
// amber orbit tilted -20° that scales from 0.8 as it fades in.
func drawRouteRing(pt *ui.Painter, cx, cy, on float32) {
	pal := p()
	if on > 0 {
		k := 0.8 + 0.2*on
		rx, ry := float64(routeOrbitW/2*k), float64(routeOrbitH/2*k)
		sin, cos := math.Sincos(-20 * math.Pi / 180)
		var orbit ui.Path
		for j := 0; j <= 64; j++ {
			t := float64(j) / 64 * 2 * math.Pi
			ex, ey := rx*math.Cos(t), ry*math.Sin(t)
			x, y := cx+float32(ex*cos-ey*sin), cy+float32(ex*sin+ey*cos)
			if j == 0 {
				orbit.MoveTo(x, y)
			} else {
				orbit.LineTo(x, y)
			}
		}
		orbit.Close()
		pt.StrokePath(&orbit, 1, pal.amber.Alpha(on))
		var fill ui.Path
		pt.FillPath(fill.Circle(cx, cy, routeRing), pal.amber.Alpha(on))
	}
	var ring ui.Path
	pt.StrokePath(ring.Circle(cx, cy, routeRing-0.5), 1, pal.faint.Mix(pal.amber, on))
}

// routeKey is what the route shows, as its rebuilds are keyed.
func (a *app) routeKey(dark bool, w float32) string {
	o := a.o
	peer := cmp.Or(a.target[0], o.state.Self)
	key := fmt.Sprintf("%s|%s|%d|%v|%d|%v|%.0f", peer, a.target[1], a.routeStop, a.routeKeyed, o.hue(peer), dark, w)
	if m := o.machine(peer); m != nil {
		key += "|" + m.Name
	}
	if on := a.nextOn(peer); on != nil {
		key += fmt.Sprintf("|%s|%s|%v|%d|%s", on.Model, on.Thinking, on.Loaded, len(on.Models), strings.Join(on.Levels, ","))
	}
	return key
}

// routeLen is how many stops the route of a new conversation has now.
func (a *app) routeLen() int {
	return routeCount(a.nextOn(cmp.Or(a.target[0], a.o.state.Self)))
}

// openStop opens the control of a stop of the route.
func (a *app) openStop(i int) {
	peer := cmp.Or(a.target[0], a.o.state.Self)
	switch i {
	case 0:
		a.chooseWhere()
	case 1:
		a.explore(peer)
	case 2, 3:
		a.chooseModel(nil, false)
	}
	a.bump()
}

// newScreen is 新規: everything centred, the kanji title, the route, and the composer just below.
func (a *app) newScreen() {
	c := ui.Current()
	pal := p()
	pane := ui.Column().Key("in:home").Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.Background(pal.panel), a.entering)
	pane.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(52), s.NoShrink(true)).DragWindow()
		// It scrolls in a window too short for it, and centres in one tall enough.
		list := ui.ScrollView().Key("in:home:scroll").TrackScroll(a.scrollFor("home"))
		if a.building != nil {
			a.building.listAt = list
		}
		room := list.Size()
		list.Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MinHeight(func() s.Length { return s.Px(room.Get().Height) }), s.Align(s.Center), s.Justify(s.Center), s.Gap(30), s.Padding(0, 24, 112, 24)).Children(func() {
				ui.Row().Style(s.Align(s.End), s.Gap(14)).Children(func() {
					kanji("新規", 56, pal.fg)
					ui.Text("New conversation").Style(s.FontSize(16), s.TextColor(pal.meta), s.SingleLine(true), s.Margin(0, 0, 4, 0))
				})
				// The route is built again only when what it shows changes, so a click on a stop
				// survives the live updates around it.
				ui.DynamicOn(func() string { _ = a.bothRev(); return a.routeKey(c.Theme().Dark, routeWidth(room.Get().Width)) }, func(string) {
					a.route(routeWidth(room.Peek().Width))
				})
				ui.Column().Style(s.Width(s.Fill)).Children(func() { a.promptBox(nil) })
				ui.Column().Style(s.Width(s.Fill), s.MaxWidth(700), s.Gap(10)).Children(a.newNotes)
			})
		})
		a.dropOverlay(pane)
	})
	a.handleDroppedFiles(pane, nil)
}

// newNotes is what a new conversation needs to know before it starts, when it does: Mitosis
// starting, a device launching, an update, a provider to connect.
func (a *app) newNotes() {
	o, pal := a.o, p()
	ui.Show(func() bool { _ = a.bothRev(); return !o.state.Up }, func() {
		ui.Text(func() string { _ = a.bothRev(); return cmp.Or(o.state.Summary, "starting Mitosis…") }).Style(s.FontSize(secondary), s.TextColor(pal.faint))
	})
	ui.DynamicOn(a.bothRev, func(int) {
		a.launching()
		a.boot()
	})
	a.homeOnboarding()
}
