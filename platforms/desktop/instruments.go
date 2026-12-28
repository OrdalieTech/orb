package main

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The instruments of docs/DESIGN.md: stamps, device diamonds, traces, dials, plan orbits, the run
// timeline and the route. Every line drawn here carries a value the view sent; a missing value
// draws nothing.

// kanjiFace is the platform's serif CJK face; kanji draw at weight 800, squeezed to 80%.
const kanjiFace = "Hiragino Mincho ProN, Yu Mincho, Noto Serif CJK JP, Noto Serif CJK SC, serif"

// stroke is the width of every drawn value line.
const stroke = 1.25

// macKeys writes shortcuts as macOS does (⌘N); the screenshots set it to show the Mac app.
var macKeys = runtime.GOOS == "darwin"

// icon draws one of the app's small line icons (16 units, 1.4 strokes, round caps): plus,
// grid, search, more (three dots), chevron (pointing right), down (a caret), up (an arrow),
// stop (a square), attach.
func icon(kind string, size float32, ink s.Color) ui.Element {
	return ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
		drawIcon(pt, kind, r, ink)
	})
}

// drawIcon paints an icon of icon's set into r.
func drawIcon(pt *ui.Painter, kind string, r ui.Rect, ink s.Color) {
	k := r.W / 16
	x := func(v float32) float32 { return r.X + v*k }
	y := func(v float32) float32 { return r.Y + v*k }
	w := 1.4 * max(k, 0.8)
	line := func(pts ...float32) {
		var path ui.Path
		path.MoveTo(x(pts[0]), y(pts[1]))
		for i := 2; i+1 < len(pts); i += 2 {
			path.LineTo(x(pts[i]), y(pts[i+1]))
		}
		pt.StrokePath(&path, w, ink)
	}
	switch kind {
	case "plus":
		line(8, 3, 8, 13)
		line(3, 8, 13, 8)
	case "grid":
		for _, o := range [][2]float32{{2, 2}, {9, 2}, {2, 9}, {9, 9}} {
			line(o[0], o[1], o[0]+5, o[1], o[0]+5, o[1]+5, o[0], o[1]+5, o[0], o[1])
		}
	case "search":
		var c ui.Path
		pt.StrokePath(c.Circle(x(7), y(7), 5*k), w, ink)
		line(11, 11, 14.5, 14.5)
	case "more":
		for _, cx := range []float32{3, 8, 13} {
			var d ui.Path
			pt.FillPath(d.Circle(x(cx), y(8), 1.3*k), ink)
		}
	case "archive":
		// A box under its lid, a handle on its front.
		line(2, 3, 14, 3, 14, 6, 2, 6, 2, 3)
		line(3, 6, 3, 13.5, 13, 13.5, 13, 6)
		line(6.5, 9, 9.5, 9)
	case "trash":
		line(2.5, 4, 13.5, 4)
		line(6, 4, 6, 2.5, 10, 2.5, 10, 4)
		line(3.8, 4, 4.6, 13.5, 11.4, 13.5, 12.2, 4)
		line(6.6, 6.8, 6.6, 11)
		line(9.4, 6.8, 9.4, 11)
	case "chevron":
		line(6, 3.5, 10.5, 8, 6, 12.5)
	case "down":
		line(3.5, 6, 8, 10.5, 12.5, 6)
	case "up":
		line(8, 13, 8, 3)
		line(3.5, 7.5, 8, 3, 12.5, 7.5)
	case "below":
		line(8, 3, 8, 13)
		line(3.5, 8.5, 8, 13, 12.5, 8.5)
	case "stop":
		pt.Fill(ui.Rect{X: x(3), Y: y(3), W: 10 * k, H: 10 * k}, ink, 1.5*k)
	case "attach":
		line(8, 3, 8, 13)
		line(3, 8, 13, 8)
	case "folder":
		line(1.5, 4, 6, 4, 7.5, 6, 14.5, 6, 14.5, 13, 1.5, 13, 1.5, 4)
	}
}

// sqButton is one of the sidebar's square controls: 32px, radius 8, one fill step up from the
// side, its glyph in mute brightening to fg under the pointer.
func sqButton(key, kind, tip string) ui.Element {
	pal := p()
	return ui.Box().Key(key).Label(tip).Role(ui.RoleButton).Style(
		s.Width(32), s.Height(32), s.Radius(rowR), s.Background(pal.float()), s.NoShrink(true),
		s.Cursor(s.CursorPointer), s.Pressed(s.Scale(0.97)), ui.Animate(&ui.Transition{Animation: pressing, Pose: true}),
	).Draw(func(pt *ui.Painter, r ui.Rect) {
		ink := pal.mute
		if pt.Hovered() {
			ink = pal.fg
		}
		const g = 15
		drawIcon(pt, kind, ui.Rect{X: r.X + (r.W-g)/2, Y: r.Y + (r.H-g)/2, W: g, H: g}, ink)
	}).Tooltip(tip)
}

// kanji draws text in the kanji face, squeezed horizontally to 80% inside a box of its squeezed width.
func kanji(text string, size float32, ink s.Color) ui.Element {
	w := float32(utf8.RuneCountInString(text)) * size * 0.8
	return ui.Row().Style(s.Width(w), s.Height(size), s.NoShrink(true), s.Align(s.Center)).Unselectable().Children(func() {
		ui.Text(text).Style(
			s.Font(kanjiFace), s.FontSize(size), s.FontWeight(800), s.LineHeight(1), s.TextColor(ink),
			s.NoWrap(true), s.NoShrink(true), s.Origin(0, 0.5), s.ScaleX(0.8),
		)
	})
}

// titleCard is a kanji with its plain word beside it, on one baseline.
func titleCard(k string, size float32, word string, wordSize float32, ink, wordInk s.Color) ui.Element {
	return ui.Row().Style(s.Align(s.End), s.Gap(max(12, size*0.22)), s.NoShrink(true)).Children(func() {
		kanji(k, size, ink)
		ui.Text(word).Style(s.FontSize(wordSize), s.TextColor(wordInk), s.SingleLine(true), s.Margin(0, 0, size*0.06, 0))
	})
}

// stampLook is a state's stamp: its kanji, the one-character form and its colours.
type stampLook struct {
	text, short string
	fill, ink   s.Color
}

func stampOf(state string) (stampLook, bool) {
	pal := p()
	switch state {
	case "asking":
		return stampLook{"問", "問", rupture, texte}, true
	case "working":
		return stampLook{"作業中", "作", pal.amber, pal.onAmber}, true
	case "failed":
		return stampLook{"失敗", "失", pal.crimson, texte}, true
	case "approved":
		return stampLook{"承認", "承", pal.active, pal.panel}, true
	case "done":
		return stampLook{"完了", "完", pal.sunk, pal.meta}, true
	case "idle":
		return stampLook{"待機", "待", pal.sunk, pal.meta}, true
	}
	return stampLook{}, false
}

// stamp is a state's kanji on a filled 2px block; short takes the one-character form. A change of
// state cross-fades in 150 ms.
func stamp(state string, short bool, h float32) ui.Element {
	look, ok := stampOf(state)
	if !ok {
		return ui.Box()
	}
	text := look.text
	if short {
		text = look.short
	}
	fs := max(12, h*0.6)
	return ui.Row().Key("stamp:"+state).Style(
		s.Height(h), s.MinWidth(h), s.Padding(0, max(4, h*0.25)), s.Radius(soft), s.Background(look.fill),
		s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true), crossFade(),
	).Children(func() { kanji(text, fs, look.ink) })
}

// diamond is a device: a square turned 45°, in its hue; this computer's is fg.
func diamond(ink s.Color, d float32) ui.Element {
	return ui.Box().Style(s.Width(d), s.Height(d), s.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		var path ui.Path
		path.MoveTo(cx, r.Y).LineTo(r.X+r.W, cy).LineTo(cx, r.Y+r.H).LineTo(r.X, cy).Close()
		pt.FillPath(&path, ink)
	})
}

// keyCap is a key's glyph in Term Curly on a radius-2 block, 20px tall.
func keyCap(key string, fill, ink s.Color) ui.Element {
	return ui.Row().Style(s.Height(20), s.MinWidth(20), s.Padding(0, 5), s.Radius(soft), s.Background(fill), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(key).Style(s.Font(machine), s.FontSize(12), s.FontWeight(s.Weight(strong)), s.TextColor(ink), s.SingleLine(true))
	})
}

// hint is a key and what it does, as the hints under a screen say it.
func hint(key, what string) ui.Element {
	pal := p()
	return ui.Row().Style(s.Gap(7), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		keyCap(key, pal.recessed, pal.meta)
		ui.Text(what).Style(s.FontSize(secondary), s.TextColor(pal.faint), s.SingleLine(true))
	})
}

// numeral is a number in Light, as headers and rows set their numbers.
func numeral(text string, size float32, ink s.Color) ui.Element {
	return ui.Text(text).Style(s.Font(machine), s.FontSize(size), s.FontWeight(s.Light), s.TextColor(ink), s.SingleLine(true), s.NoShrink(true))
}

// clock says a running time: mm:ss under an hour, h:mm:ss above.
func clock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d / time.Second)
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}

// age is how long ago, as rows at rest say it: now, 2m, 1h, 6h, 2d; "" when unknown.
func age(ms int64, now time.Time) string {
	if ms <= 0 {
		return ""
	}
	m := now.Sub(time.UnixMilli(ms)).Minutes()
	switch {
	case m < 1:
		return "now"
	case m < 60:
		return fmt.Sprintf("%dm", int(m))
	case m < 1440:
		return fmt.Sprintf("%dh", int(m/60))
	}
	return fmt.Sprintf("%dd", int(m/1440))
}

// warmth is the colour of a share on a dial or orbit: fg below half, amber from half, rupture
// from alarm.
func warmth(v, alarm float64) s.Color {
	pal := p()
	switch {
	case v >= alarm:
		return rupture
	case v >= 0.5:
		return pal.amber
	}
	return pal.fg
}

// motion says whether a drawing animates: never under Reduce Motion.
func motion(pt *ui.Painter) bool { return !pt.ReduceMotion() && !pt.Preferences().ReduceMotion }

// tween is a value easing to its latest target, kept across paints by key.
type tween struct {
	from, to, shown float64
	start           time.Time
	seen            bool
}

var (
	tweenMu sync.Mutex
	tweens  = map[string]*tween{}
)

// eased returns where a value keyed by key shows now on its way to v over d, asking for frames
// until it arrives; the first paint shows v at once.
func eased(pt *ui.Painter, key string, v float64, d time.Duration) float64 {
	tweenMu.Lock()
	defer tweenMu.Unlock()
	t := tweens[key]
	now := pt.Now()
	if t == nil {
		t = &tween{from: v, to: v, shown: v, start: now, seen: true}
		tweens[key] = t
		return v
	}
	if v != t.to {
		t.from, t.to, t.start = t.shown, v, now
	}
	if !motion(pt) {
		t.shown = v
		return v
	}
	k := float64(now.Sub(t.start)) / float64(d)
	if k >= 1 {
		t.shown = t.to
		return t.to
	}
	pt.AnimationFrame()
	t.shown = t.from + (t.to-t.from)*float64(easeOut(float32(max(k, 0))))
	return t.shown
}

// arcPath is an arc of a circle from angle a0 to a1 (degrees, clockwise from +x).
func arcPath(cx, cy, r, a0, a1 float32) *ui.Path {
	var path ui.Path
	n := max(2, int(math.Abs(float64(a1-a0))/4))
	for i := 0; i <= n; i++ {
		a := float64(a0+(a1-a0)*float32(i)/float32(n)) * math.Pi / 180
		x, y := cx+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a))
		if i == 0 {
			path.MoveTo(x, y)
		} else {
			path.LineTo(x, y)
		}
	}
	return &path
}

// dial is the context dial: a 270° arc open at the bottom. Small, a thin track, the value arc and a
// needle; large, 31 ticks lit up to the value and a needle with its centre dot. The value eases to
// a new reading in 240 ms; v < 0 draws the dial without a value.
func dial(key string, v float64, size float32, big bool) ui.Element {
	pal := p()
	return ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		ang := func(t float64) float32 { return float32(135 + 270*t) }
		at := func(rad float32, t float64) (float32, float32) {
			a := float64(ang(t)) * math.Pi / 180
			return cx + rad*float32(math.Cos(a)), cy + rad*float32(math.Sin(a))
		}
		have := v >= 0
		shown := v
		if have {
			shown = eased(pt, "dial:"+key, min(max(v, 0), 1), 240*time.Millisecond)
		}
		ink := warmth(shown, 0.7)
		if big {
			r1, r2 := size/2-1, size/2-size*0.13
			for i := range 31 {
				t := float64(i) / 30
				r0 := r2
				if i%5 == 0 {
					r0 = r2 - 4
				}
				tick := pal.track
				if have && t <= shown+1e-6 {
					tick = ink
				}
				x0, y0 := at(r0, t)
				x1, y1 := at(r1, t)
				var path ui.Path
				path.MoveTo(x0, y0).LineTo(x1, y1)
				pt.StrokePath(&path, stroke, tick)
			}
			if have {
				x, y := at(r2-10, shown)
				var needle ui.Path
				needle.MoveTo(cx, cy).LineTo(x, y)
				pt.StrokePath(&needle, stroke, pal.fg)
				var hub ui.Path
				pt.FillPath(hub.Circle(cx, cy, 2.5), pal.fg)
			}
			return
		}
		rad := size/2 - 1.2
		pt.StrokePath(arcPath(cx, cy, rad, ang(0), ang(1)), stroke, pal.track)
		if have {
			pt.StrokePath(arcPath(cx, cy, rad, ang(0), ang(max(shown, 0.004))), stroke, ink)
			x, y := at(rad-1, shown)
			var needle ui.Path
			needle.MoveTo(cx, cy).LineTo(x, y)
			pt.StrokePath(&needle, stroke, pal.fg)
		}
	})
}

// traceSpan is how much a trace shows: the last ten minutes, one sample each ten seconds.
const (
	tracePeriod  = 10 * time.Second
	traceSamples = 60
)

// trace is a conversation's streamed output over the last ten minutes: a smooth line through the
// samples (newest at the right) over a track baseline, sliding left continuously as time passes,
// with a dot on the newest sample while live. Without samples it draws nothing.
func trace(tr *Trace, ink s.Color, live bool, w, h float32) ui.Element {
	pal := p()
	e := ui.Box().Style(s.Width(w), s.Height(h), s.NoShrink(true))
	if tr == nil || len(tr.CPS) == 0 {
		return e
	}
	cps := append([]int(nil), tr.CPS...)
	at := tr.At
	// A small trace draws the mean of each run of samples, one point per two pixels or so, so its
	// line stays a line; the newest point still ends at the newest sample.
	group := max(1, int(math.Ceil(float64(len(cps))/float64(max(w/2, 4)))))
	if group > 1 {
		var means []int
		for end := len(cps); end > 0; end -= group {
			start := max(end-group, 0)
			sum := 0
			for _, v := range cps[start:end] {
				sum += v
			}
			means = append([]int{(sum + (end - start) - 1) / (end - start)}, means...)
		}
		cps = means
	}
	samples := float32(traceSamples) / float32(group)
	period := tracePeriod * time.Duration(group)
	return e.Draw(func(pt *ui.Painter, r ui.Rect) {
		base := r.Y + r.H - 1.5
		left, right := r.X+1, r.X+r.W-4
		var track ui.Path
		track.MoveTo(left, base).LineTo(right, base)
		pt.StrokePath(&track, 1, pal.track)
		sw := (right - left - 2) / max(samples-1, 1)
		shift := traceSlide(pt, at, period, sw)
		peak := 60
		for _, v := range cps {
			peak = max(peak, v)
		}
		dot := float32(0)
		if live {
			dot = min(2.4, r.H/5)
		}
		pt.Clip(ui.Rect{X: left - 1, Y: r.Y - 3, W: right - left + 6, H: r.H + 6}, 0, func() {
			traceLine(pt, cps, peak, right-2-shift, r.Y+r.H-2.5, r.H-5, sw, stroke, ink, dot)
		})
		if live {
			traceRepaint(pt, period, sw)
		}
	})
}

// traceSlide is how far a trace has slid left since its newest sample ended at `at`: a step sw per
// period, at most two while the next sample is late, none under Reduce Motion.
func traceSlide(pt *ui.Painter, at int64, period time.Duration, sw float32) float32 {
	if !motion(pt) {
		return 0
	}
	shift := float32(pt.Now().Sub(time.UnixMilli(at))) / float32(period) * sw
	return min(max(shift, 0), sw*2)
}

// traceLine draws samples as a trace: the newest at x right, each older one sw further left, a
// sample of peak standing h above base, smoothed by a cubic per pair with both control points at
// mid x. dot > 0 ends it in a dot of that radius.
func traceLine(pt *ui.Painter, cps []int, peak int, right, base, h, sw, width float32, ink s.Color, dot float32) {
	n := len(cps)
	var line ui.Path
	var x, y float32
	for i, v := range cps {
		x1 := right - float32(n-1-i)*sw
		y1 := base - float32(v)/float32(peak)*h
		if i == 0 {
			line.MoveTo(x1, y1)
		} else {
			mx := (x + x1) / 2
			line.CubeTo(mx, y, mx, y1, x1, y1)
		}
		x, y = x1, y1
	}
	if n == 1 {
		line.LineTo(x+0.01, y)
	}
	pt.StrokePath(&line, width, ink)
	if dot > 0 {
		var d ui.Path
		pt.FillPath(d.Circle(x, y, dot), ink)
	}
}

// traceRepaint asks for the next frame of a sliding trace: a quarter of a device pixel's slide at a
// time, about twice a second for a roster trace at 2x.
func traceRepaint(pt *ui.Painter, period time.Duration, sw float32) {
	if motion(pt) && sw > 0 {
		step := time.Duration(float32(period) / (sw * 4 * max(pt.Scale(), 1)))
		pt.RepaintAfter(max(step, 50*time.Millisecond))
	}
}

// fieldTrace is a listed conversation's trace as the activity field draws it, in its tone:
// "working" (amber), "asking" (fg) or "rest" (faint).
type fieldTrace struct {
	tr   *Trace
	tone string
}

// fieldScale is the activity field's one scale: the highest sample of all its traces, at least 1.
func fieldScale(ts []fieldTrace) int {
	peak := 1
	for _, ft := range ts {
		for _, v := range ft.tr.CPS {
			peak = max(peak, v)
		}
	}
	return peak
}

// activityField is Overview's head: the last ten minutes of output from every listed conversation
// on one time axis and one shared scale, so their heights compare. A 16 band on top carries the
// scale (`N c/s`); the plot, inset 4 at each side and 26 above the bottom, holds registration
// crosses in track (a column per minute, a row per quarter of the scale) over a track baseline; the
// ruler under it ticks every 10 s, longer each minute, with numerals every other minute. Each trace
// steps plot width / 59 per sample, newest at the right edge, and slides as a live trace does.
// ts come quiet ones first, so the live ones draw on top; working traces end in a 4.8 dot.
func activityField(ts []fieldTrace, h float32) ui.Element {
	pal := p()
	peak := fieldScale(ts)
	scale := fmt.Sprintf("%d c/s", peak)
	return ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(h)).Draw(func(pt *ui.Painter, r ui.Rect) {
		const top, ruler = 16, 26
		plot := ui.Rect{X: r.X + 4, Y: r.Y + top, W: r.W - 8, H: r.H - top - ruler}
		bottom := plot.Y + plot.H
		line := func(x0, y0, x1, y1 float32, ink s.Color) {
			var path ui.Path
			path.MoveTo(x0, y0).LineTo(x1, y1)
			pt.StrokePath(&path, 1, ink)
		}
		for c := range 11 {
			for row := range 5 {
				x, y := plot.X+plot.W*float32(c)/10, plot.Y+plot.H*float32(row)/4
				line(x-3, y, x+3, y, pal.track)
				line(x, y-3, x, y+3, pal.track)
			}
		}
		font := s.Of(s.FontSize(12), s.Font(machine))
		pt.Text(pt.ShapeText(scale, font, 0), plot.X, r.Y, pal.faint)
		line(plot.X, bottom, plot.X+plot.W, bottom, pal.track)
		for t := range 61 {
			x := plot.X + plot.W*float32(t)/60
			if t%6 == 0 {
				line(x, bottom, x, bottom+6, pal.faint)
			} else {
				line(x, bottom, x, bottom+3, pal.track)
			}
			if t%12 == 0 {
				text := "now"
				if t < 60 {
					text = fmt.Sprintf("-%d", 10-t/6)
				}
				l := pt.ShapeText(text, font, 0)
				lx := x - l.Width/2
				switch t {
				case 0:
					lx = x
				case 60:
					lx = x - l.Width
				}
				pt.Text(l, lx, r.Y+r.H-l.Height, pal.faint)
			}
		}
		sw := plot.W / 59
		sliding := false
		pt.Clip(r, 0, func() {
			for _, ft := range ts {
				ink, width, dot := pal.faint, float32(1), float32(0)
				switch ft.tone {
				case "working":
					ink, width, dot = pal.amber, 1.4, 2.4
				case "asking":
					ink, width = pal.fg, 1.4
				}
				shift := traceSlide(pt, ft.tr.At, tracePeriod, sw)
				sliding = sliding || shift < 2*sw
				traceLine(pt, ft.tr.CPS, peak, plot.X+plot.W-shift, bottom, plot.H, sw, width, ink, dot)
			}
		})
		if sliding {
			traceRepaint(pt, tracePeriod, sw)
		}
	})
}

// orbit is one plan window as the orbits draw it.
type orbit struct {
	name      string
	used, now float64 // shares of the window; now < 0 when the window's length is unknown
	rx, ry    float32
}

// windowOrbits returns a usage's windows as orbits, innermost (shortest) first, sized to fit w×h.
func windowOrbits(u *Usage, now time.Time) []orbit {
	if u == nil {
		return nil
	}
	var out []orbit
	for _, w := range u.Windows {
		o := orbit{name: w.Name, used: min(max((100-w.Left)/100, 0), 1), now: -1}
		if w.Span > 0 && w.Resets > 0 {
			start := w.Resets - w.Span
			o.now = min(max(float64(now.UnixMilli()-start)/float64(w.Span), 0), 1)
		}
		out = append(out, o)
	}
	spanOf := func(name string) int64 {
		for _, w := range u.Windows {
			if w.Name == name {
				if w.Span > 0 {
					return w.Span
				}
				return math.MaxInt64
			}
		}
		return math.MaxInt64
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && spanOf(out[j].name) < spanOf(out[j-1].name); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// orbits draws plan windows as nested ellipses: a track, a bright arc from the top clockwise for
// the share used (ending in a dot when big), a tick at the top where the window starts with its
// name, and a hollow ring where now sits in the window. Big orbits draw from their start to their
// value in 420 ms once per opening, inner first, the next 60 ms later.
func orbits(ws []orbit, w, h float32, big bool, opened *time.Time) ui.Element {
	pal := p()
	return ui.Box().Style(s.Width(w), s.Height(h), s.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		n := len(ws)
		if n == 0 {
			return
		}
		nowT := pt.Now()
		if big && opened != nil && opened.IsZero() {
			*opened = nowT
		}
		for i, o := range ws {
			// Inner to outer, sized by their place.
			k := float32(i+1) / float32(n)
			rx, ry := o.rx, o.ry
			if rx == 0 {
				if big {
					rx, ry = (r.W/2-24)*(0.55+0.45*k), (r.H/2-28)*(0.38+0.62*k)
				} else {
					// As the prototype's: the outer ellipse to the box's width, flatter than tall,
					// the inner one about half its size.
					ox, oy := r.W/2-0.5, min(r.H/2-1, (r.W/2-0.5)*0.72)
					rx, ry = ox*(0.57+0.43*(k-1/float32(n))*float32(n)/max(float32(n-1), 1)), oy*(0.48+0.52*(k-1/float32(n))*float32(n)/max(float32(n-1), 1))
					if n == 1 {
						rx, ry = ox, oy
					}
				}
			}
			pos := func(t float64) (float32, float32) {
				a := (-90 + 360*t) * math.Pi / 180
				return cx + rx*float32(math.Cos(a)), cy + ry*float32(math.Sin(a))
			}
			var ellipse ui.Path
			for j := 0; j <= 96; j++ {
				x, y := pos(float64(j) / 96)
				if j == 0 {
					ellipse.MoveTo(x, y)
				} else {
					ellipse.LineTo(x, y)
				}
			}
			ellipse.Close()
			pt.StrokePath(&ellipse, stroke, pal.track)
			used := o.used
			if big && opened != nil && motion(pt) {
				k := float64(nowT.Sub(opened.Add(time.Duration(i)*60*time.Millisecond))) / float64(420*time.Millisecond)
				if k < 1 {
					pt.AnimationFrame()
					used *= float64(easeOut(float32(min(max(k, 0), 1))))
				}
			}
			ink := warmth(o.used, 0.9)
			width := float32(stroke)
			if big {
				width = 2
			}
			if used > 0.001 {
				var arc ui.Path
				steps := max(2, int(96*used))
				for j := 0; j <= steps; j++ {
					x, y := pos(used * float64(j) / float64(steps))
					if j == 0 {
						arc.MoveTo(x, y)
					} else {
						arc.LineTo(x, y)
					}
				}
				pt.StrokePath(&arc, width, ink)
			}
			if big {
				if used > 0.001 {
					x, y := pos(used)
					var end ui.Path
					pt.FillPath(end.Circle(x, y, 3), ink)
				}
				var tick ui.Path
				tick.MoveTo(cx, cy-ry-6).LineTo(cx, cy-ry+6)
				pt.StrokePath(&tick, stroke, pal.fg)
				l := pt.ShapeText(o.name, s.Of(s.FontSize(secondary), s.Font(mono)), 0)
				pt.Text(l, cx-10-l.Width, cy-ry-9-l.Height+3, pal.meta)
			}
			if o.now >= 0 {
				x, y := pos(o.now)
				var ring ui.Path
				if big {
					pt.FillPath(ring.Circle(x, y, 4.5), pal.panel)
					var edge ui.Path
					pt.StrokePath(edge.Circle(x, y, 4.5), stroke, pal.fg)
				} else {
					pt.FillPath(ring.Circle(x, y, 1.6), pal.fg)
				}
			}
		}
	})
}

// timelineStep is a finished or running step of a turn, as the run timeline spaces it: ms as its
// Orb timed it, or, while it runs, since it started on this device's clock.
type timelineStep struct {
	verb    string
	ms      int64
	started int64
}

// nodeSince remembers when each node of a live turn first showed, for its 120 ms entrance.
var (
	nodeMu    sync.Mutex
	nodeSince = map[string]time.Time{}
)

// stepSecs says a step's or a turn's length: 0.2s, 14s, 02:10.
func stepSecs(ms int64) string {
	if ms < 60_000 {
		return fmt.Sprintf("%.1fs", float64(ms)/1000)
	}
	return clock(time.Duration(ms) * time.Millisecond)
}

// timelineCap is the most steps the run timeline draws; timelineRunIn the dashed run-in that
// stands for the earlier ones of a longer run, so the line stays legible with its labels instead
// of becoming a chain of dots. The step list below keeps every step.
const (
	timelineCap   = 10
	timelineRunIn = float32(28)
)

// timeline is a run timeline laid out: the steps it draws (the last timelineCap), how long each
// took (a running one, until now), the x of each node, how many earlier steps the run-in stands
// for, and how far a running step has climbed.
type timeline struct {
	steps   []timelineStep
	ms      []int64
	xs      []float32
	cut     int
	running bool
	rise    float32
}

// layTimeline places a run's last steps between left and right: each segment a floor wide plus
// its share of the rest by duration, after the run-in when steps were left out.
func layTimeline(steps []timelineStep, now int64, left, right, floor float32) timeline {
	tl := timeline{cut: max(0, len(steps)-timelineCap)}
	tl.steps = steps[tl.cut:]
	if tl.cut > 0 {
		left += timelineRunIn
	}
	n := len(tl.steps)
	tl.ms = make([]int64, n)
	var sum int64
	for i, st := range tl.steps {
		tl.ms[i] = st.ms
		if st.started > 0 {
			tl.ms[i] = max(now-st.started, 0)
			tl.running = true
		}
		sum += tl.ms[i]
	}
	gap := min(floor, (right-left)/float32(max(n, 1)))
	span := max(right-left-gap*float32(n), 0)
	tl.xs = []float32{left}
	acc := left
	for i := range tl.steps {
		share := float32(0)
		if sum > 0 {
			share = float32(tl.ms[i]) / float32(sum)
		}
		acc += gap + span*share
		tl.xs = append(tl.xs, acc)
	}
	tl.rise = overrun(tl.steps, tl.ms)
	return tl
}

// overrun is how high a running step's segment has climbed as it outlasts its neighbours: nothing
// until it has taken twice the median of the finished steps drawn, then up to 8 by eight times.
func overrun(steps []timelineStep, ms []int64) float32 {
	live := -1
	var done []int64
	for i, st := range steps {
		if st.started > 0 {
			live = i
		} else {
			done = append(done, ms[i])
		}
	}
	if live < 0 || len(done) == 0 {
		return 0
	}
	slices.Sort(done)
	ratio := float64(ms[live]) / max(float64(done[len(done)/2]), 1)
	if ratio <= 2 {
		return 0
	}
	return float32(min(1, (ratio-2)/6)) * 8
}

// runTimeline is a run's timeline across the top of its opened step list: one line, a node at
// each step boundary spaced by duration over a floor that leaves room for a label, and `verb
// 0.6s` under each segment (a label its segment cannot hold is left out). It draws the last 10
// steps; a longer run arrives from the left as a dashed run-in (meta, 2 on and 3 off). The end
// node is filled active when the run finished (crimson when its last step failed); while it
// runs, the last segment grows in amber and ends in an amber dot. A running step that outlasts its
// neighbours climbs (see overrun): its segment becomes a quadratic up to its end, the dot riding
// it, and goes straight again once the step ends. A node of a live run comes in with a 120 ms fade
// and scale from 0.6. ground is the fill under it, which hollow nodes take.
func runTimeline(key string, steps []timelineStep, done, failed bool, ground s.Color) ui.Element {
	pal := p()
	// The line sits low enough for a climbing step and its dot to stay inside.
	const h, line, floor = 34, float32(11), float32(76)
	n := min(len(steps), timelineCap)
	lead := float32(0)
	if len(steps) > timelineCap {
		lead = timelineRunIn
	}
	return ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxWidth(max(420, floor*float32(n)+8+lead)), s.Height(h)).Draw(func(pt *ui.Painter, r ui.Rect) {
		now := pt.Now()
		y := r.Y + line
		tl := layTimeline(steps, now.UnixMilli(), r.X+4, r.X+r.W-4, floor)
		xs, running := tl.xs, tl.running
		if tl.cut > 0 {
			for x := r.X + 4; x < xs[0]-3; x += 5 {
				pt.Fill(ui.Rect{X: x, Y: y - stroke/2, W: min(2, xs[0]-3-x), H: stroke}, pal.meta, 0)
			}
		}
		font := s.Of(s.FontSize(labelSize), s.Font(machine))
		for i, st := range tl.steps {
			ink := pal.meta
			if st.started > 0 {
				ink = pal.amber
			}
			var seg ui.Path
			seg.MoveTo(xs[i], y)
			if st.started > 0 && tl.rise > 0 {
				seg.QuadTo(xs[i+1]-0.35*(xs[i+1]-xs[i]), y, xs[i+1], y-tl.rise)
			} else {
				seg.LineTo(xs[i+1], y)
			}
			pt.StrokePath(&seg, stroke, ink)
			l := pt.ShapeText(st.verb+" "+stepSecs(tl.ms[i]), font, 0)
			if l.Width <= xs[i+1]-xs[i]-6 {
				pt.Text(l, (xs[i]+xs[i+1]-l.Width)/2, r.Y+h-2-l.Height, pal.faint)
			}
		}
		nodeMu.Lock()
		defer nodeMu.Unlock()
		for i, x := range xs {
			end := i == len(xs)-1
			// Nodes are known by the step they end, so a window sliding over a live run brings in
			// only its new last node.
			id := fmt.Sprintf("%s#%d", key, i+tl.cut)
			since, ok := nodeSince[id]
			if !ok {
				if !done {
					since = now // a node of a live run comes in; history shows at once
				}
				nodeSince[id] = since
			}
			scale, alpha := float32(1), float32(1)
			if !since.IsZero() && motion(pt) {
				k := float32(now.Sub(since)) / float32(120*time.Millisecond)
				if k < 1 {
					pt.AnimationFrame()
					e := easeOut(max(k, 0))
					scale, alpha = 0.6+0.4*e, e
				}
			}
			var node ui.Path
			switch {
			case end && running:
				pt.FillPath(node.Circle(x, y-tl.rise, 2.6*scale), pal.amber.Alpha(alpha))
			case end && done && failed:
				pt.FillPath(node.Circle(x, y, 3*scale), pal.crimson.Alpha(alpha))
			case end && done:
				pt.FillPath(node.Circle(x, y, 3*scale), pal.active.Alpha(alpha))
			default:
				node.Circle(x, y, 2.4*scale)
				pt.FillPath(&node, ground)
				pt.StrokePath(&node, stroke, pal.fg.Alpha(alpha))
			}
		}
		if running {
			pt.RepaintAfter(100 * time.Millisecond)
		}
	})
}
