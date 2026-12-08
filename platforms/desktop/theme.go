package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
)

// ordalie is the maker's mark, kept small and faint where the app waits on you, as the TUI's
// empty chat shows it.
//
//go:embed ordalie.svg
var ordalieSVG []byte
var ordalie = ui.MustParseSVG(ordalieSVG)

// Ordalie tokens, as on Android (ui/Theme.kt), Apple (Theme.swift) and Web: pure teenage
// engineering (OP-1 field warm aluminum light & OP-XY matte-black dark) × Evangelion NERV.
var (
	texte    = style.Hex("#FFFFFF")
	rupture  = style.Hex("#EB431E")
	blue     = style.Hex("#0044CC")
	charcoal = style.Hex("#161614")
)

// palette is OP-1 field bead-blasted aluminum paper in light, OP-XY matte-black in dark.
type palette struct{ bg, fg, mute, meta, rule, raised, hover, recessed style.Color }

var (
	light = palette{
		bg:       style.Hex("#ECEAE3"),
		fg:       style.Hex("#1C1C19"),
		mute:     style.Hex("#575650"),
		meta:     style.Hex("#7F7D76"),
		rule:     style.Hex("#D3CFC6"),
		raised:   style.Hex("#F6F5F0"),
		hover:    style.Hex("#DDD9CF"),
		recessed: style.Hex("#E3E0D8"),
	}
	dark = palette{
		bg:       style.Hex("#111211"),
		fg:       style.Hex("#E5E3DD"),
		mute:     style.Hex("#A19F98"),
		meta:     style.Hex("#73726C"),
		rule:     style.Hex("#2B2D29"),
		raised:   style.Hex("#191A18"),
		hover:    style.Hex("#232522"),
		recessed: style.Hex("#0D0E0D"),
	}
	// A peer's hue (1 to 8, as the view assigns them; 0 = auto / ink): eight distinct
	// matte Teenage Engineering encoder-cap tones apart from signal vermilion, light then dark.
	hues = [][2]string{
		{"#2563BE", "#5B9BE6"}, // 1. cobalt
		{"#1E7E5B", "#3DBB86"}, // 2. emerald
		{"#B27219", "#DDA43B"}, // 3. amber
		{"#6D4BB8", "#A78BE8"}, // 4. violet
		{"#177B8F", "#45BED4"}, // 5. cyan
		{"#AD3A72", "#DC6EA3"}, // 6. magenta
		{"#BF5A2B", "#E48554"}, // 7. tangerine
		{"#657D1E", "#A5CA42"}, // 8. lime
	}
	hueNames = []string{"cobalt", "emerald", "amber", "violet", "cyan", "magenta", "tangerine", "lime"}
)

// One scale, denser than the phone's: title 18 · body 14 · small 13 · label 10; three weights:
// regular reads, medium marks, semibold names. One face, the Android app's: Ubuntu Sans Mono, set
// without tracking at reading sizes (a monospace's cells are already tight), opened up for small
// caps, closed a little for titles.
const (
	title, body, small, labelSize = 18, 14, 13, 10
	medium, strong                = 500, 600
	soft, pane                    = 2, 3 // machined teenage engineering aluminum chamfer
	margin                        = 16
	mono                          = "Ubuntu Sans Mono"
)

// Motion, in Emil Kowalski's terms: strong curves rather than the built-in ones, and UI under 300 ms.
// Entering and pressing ease out; what moves on screen eases in and out. Nothing a key does animates.
var (
	easeOut = ui.CubicBezier(0.23, 1, 0.32, 1)

	pressing = ui.Animation{Duration: 120 * time.Millisecond, Ease: easeOut}                            // a press gives way
	hovering = ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.CubicBezier(0.25, 0.1, 0.25, 1)} // a colour, eased both ways
	opening  = ui.Animation{Duration: 200 * time.Millisecond, Ease: easeOut}                            // popovers, folds
	// A tab's content coming in under its bar, by pointer only: quick and short.
	switching = ui.Animation{Duration: 180 * time.Millisecond, Ease: easeOut}
	// A passing note rises and sinks, softer than the rest.
	passing = ui.Animation{Duration: 400 * time.Millisecond, Ease: ui.CubicBezier(0.25, 0.1, 0.25, 1)}
	showing = ui.Animation{Duration: 250 * time.Millisecond, Ease: easeOut} // dialogs
	// Tiles taking new places, and a transcript following what streams in: a spring keeps its pace
	// when more comes on the way.
	moving = ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond}}
)

// p is the palette of the appearance the system shows.
func p() *palette {
	c := ui.Current()
	if c.Theme().Dark {
		return &dark
	}
	return &light
}

func hue(n int, here style.Color) style.Color {
	c := ui.Current()
	if n <= 0 {
		return here
	}
	h := hues[(n-1)%len(hues)]
	if c.Theme().Dark {
		return style.Hex(h[1])
	}
	return style.Hex(h[0])
}

// loadFont registers Ubuntu Sans Mono, the face the apps share, from the app's resources; the
// system's monospaced font stands in without it.
func loadFont() {
	dir, err := mygo.App.Path(mygo.PathResources)
	if err != nil {
		return
	}
	if b, err := os.ReadFile(filepath.Join(dir, "ubuntu_sans_mono.ttf")); err == nil {
		_ = ui.RegisterFont(b, mono)
		if face, err := font.ParseTTF(bytes.NewReader(b)); err == nil {
			face.SetVariations([]font.Variation{{Tag: ot.MustNewTag("wght"), Value: 700}})
			bold = face
		}
	}
}

// bold is Ubuntu Sans Mono Bold, whose outlines the title cards draw; nil without the font.
var bold *font.Face

// theme makes the system's light or dark theme Orb's: its face, its paper and ink.
func makeTheme(isDark bool) *ui.Theme {
	var base ui.Theme
	var pal *palette
	if isDark {
		base = *ui.DarkTheme()
		pal = &dark
	} else {
		base = *ui.LightTheme()
		pal = &light
	}
	base.Dark = isDark
	base.Font, base.FontSize, base.Radius = mono+", monospace", body, soft
	base.Background, base.Text, base.TextMuted, base.Border = pal.bg, pal.fg, pal.meta, pal.rule
	base.Surface, base.SurfaceHover, base.SurfacePressed = pal.raised, pal.raised.Mix(pal.fg, 0.04), pal.raised.Mix(pal.fg, 0.08)
	base.Accent, base.AccentHover, base.AccentPressed, base.AccentText = pal.fg, pal.fg, pal.mute, pal.bg
	base.Danger, base.Focus, base.Selection = rupture, pal.mute, pal.fg.Alpha(0.18)
	base.Inverse, base.InverseText = pal.fg, pal.bg
	return &base
}

func theme() {
	c := ui.Current()
	c.SetThemes(makeTheme(false), makeTheme(true))
}

// label is small caps in medium weight, tracked out as small text wants; everything else is
// sentence case.
func label(s string) ui.Element {
	// TODO(mygo 1.0): .TextColor(p().meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Text(s).Style(style.FontSize(labelSize+1), style.FontWeight(style.Weight(medium)), style.TextColor(p().meta), style.SingleLine(true))
}

// onPress makes e give way under the pointer the moment it goes down (scaled to 0.98), and runs fn on click.
func onPress(e ui.Element, fn func()) ui.Element {
	return e.Style(
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Scale(0.98)),
		ui.Animate(&ui.Transition{Animation: pressing, Pose: true}),
	).OnClick(fn)
}

// clickBridge bridges immediate-mode `if press(e) { ... }` / `btn(...)` / `link(...)` callers
// onto MyGo 1.0's retained OnClick handlers, scoped per *ui.Context so parallel tests stay isolated.
type clickBridge struct {
	bump    func(scope string)
	scope   string
	pending string
	seen    map[string]int
}

var (
	clickMu      sync.Mutex
	clickBridges = map[*ui.Context]*clickBridge{}
)

func bindClickBridge(c *ui.Context, bump func(scope string)) {
	clickMu.Lock()
	defer clickMu.Unlock()
	b := clickBridges[c]
	if b == nil {
		b = &clickBridge{seen: map[string]int{}}
		clickBridges[c] = b
	}
	b.bump = bump
}

func beginClickScope(c *ui.Context, scope string) func() {
	clickMu.Lock()
	b := clickBridges[c]
	if b == nil {
		clickMu.Unlock()
		return func() {}
	}
	prevScope := b.scope
	prevSeen := b.seen
	b.scope = scope
	b.seen = map[string]int{}
	clickMu.Unlock()
	return func() {
		clickMu.Lock()
		b.scope = prevScope
		b.seen = prevSeen
		clickMu.Unlock()
	}
}

func triggerClickBump(c *ui.Context) {
	clickMu.Lock()
	b := clickBridges[c]
	clickMu.Unlock()
	if b != nil && b.bump != nil {
		b.bump("")
	}
}

func pressAt(e ui.Element, skip int) bool {
	e.Style(
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Scale(0.98)),
		ui.Animate(&ui.Transition{Animation: pressing, Pose: true}),
	)
	c := ui.Current()
	clickMu.Lock()
	b := clickBridges[c]
	if b == nil {
		clickMu.Unlock()
		return false
	}
	scope := b.scope
	_, file, line, _ := runtime.Caller(skip)
	site := fmt.Sprintf("%s|%s:%d", scope, file, line)
	n := b.seen[site]
	b.seen[site] = n + 1
	token := fmt.Sprintf("%s#%d", site, n)
	matched := b.pending == token
	if matched {
		b.pending = ""
	}
	bump := b.bump
	clickMu.Unlock()

	e.OnClick(func() {
		clickMu.Lock()
		b.pending = token
		clickMu.Unlock()
		if bump != nil {
			bump(scope)
		}
	})
	if matched && bump != nil {
		// Re-render on the next frame so any state mutated inside `if press(e) { ... }` shows at once.
		c.After(0, func() { bump(scope) })
	}
	return matched
}

// press makes e give way under the pointer the moment it goes down (scaled to 0.98),
// and returns true on the reactive rebuild triggered when e is clicked.
func press(e ui.Element) bool {
	return pressAt(e, 2)
}

// hover is the ground an element takes under the pointer, eased in and out.
func hover(e ui.Element, on style.Color) ui.Element {
	return e.Style(style.Hover(style.Background(on)), ui.Animate(&ui.Transition{Animation: hovering, Colors: true}))
}

// link is a small action in words, unlike the labels it sits by: sentence case, its keycap after
// it, a ground under the pointer; its words stay on the column's edge.
func link(text, key string) bool {
	pal := p()
	return pressAt(hover(ui.Row().Style(style.Height(24), style.Padding(0, 8), style.Margin(0, -8), style.Gap(8), style.Radius(soft), style.Align(style.Center)), pal.hover).Children(func() {
		ui.Text(text).Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(pal.mute))
		if key != "" {
			keycap(key)
		}
	}), 2)
}

// keycap renders a shortcut legend like a miniature hardware keycap.
func keycap(key string) ui.Element {
	pal := p()
	// TODO(mygo 1.0): .Background(pal.raised) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(pal.rule.Alpha(0.85)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Style(style.Padding(1, 5), style.Radius(3), style.Background(pal.raised), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.85))).Children(func() {
		// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(key).Style(style.FontSize(10), style.FontWeight(style.Weight(medium)), style.TextColor(pal.meta), style.SingleLine(true))
	})
}

// empty says a list has nothing to show, and why, where its rows would be.
func empty(text string) ui.Element {
	// TODO(mygo 1.0): .TextColor(p().meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Text(text).Style(style.FontSize(12), style.TextColor(p().meta), style.Padding(10, 0, 10, 0))
}

// rule is a hairline separating regions (turns, rows of a table, the prompt), never words.
func rule(color style.Color) ui.Element {
	return ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(color))
}

// btn is the one button: an outline that fills when it matters; it reports a click.
func btn(text string, inverted bool, color, on style.Color) bool {
	e := ui.Row().Style(style.Padding(7, 14), style.Radius(soft), style.BorderWidth(1), style.BorderColor(color), style.Justify(style.Center))
	fg := color
	if inverted {
		e.Style(style.Background(color))
		fg = on
	}
	e.Children(func() {
		ui.Text(text).Style(style.FontSize(small), style.FontWeight(style.Weight(strong)), style.TextColor(fg), style.SingleLine(true))
	})
	return pressAt(e, 2)
}

// chip is a small mark: inverted, outlined or quiet.
func chip(text string, kind int) ui.Element {
	pal := p()
	bg, fg, edge := style.Transparent, pal.fg, pal.fg
	switch kind {
	case inverted:
		bg, fg = pal.fg, pal.bg
	case quiet:
		fg, edge = pal.mute, pal.rule
	}
	// TODO(mygo 1.0): .Border(edge) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Style(style.Padding(2, 8), style.Radius(soft), style.Background(bg), style.BorderWidth(1), style.BorderColor(edge)).Children(func() {
		// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(text).Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(fg), style.SingleLine(true))
	})
}

const (
	outline = iota
	inverted
	quiet
)

// field is the one text field: a round outline that firms up once it holds something.
func field(value *string, hint string, secret bool) *ui.TextInputElement {
	pal := p()
	edge := pal.rule
	if *value != "" {
		edge = pal.fg
	}
	sig := ui.NewSignal(*value)
	in := ui.TextInputBase(sig).Placeholder(hint).OnChange(func() { *value = sig.Get() })
	in.Style(style.PlaceholderColor(pal.meta), style.Padding(6, 10), style.Radius(soft), style.BorderWidth(1), style.BorderColor(edge), style.FontSize(body))
	if secret {
		in.Password(true)
	}
	return in
}

// beat is the period of a dot's pulse, and beatRate the frames a second its fade looks as smooth
// at as at the display's: something works for minutes, and the window draws only the dot meanwhile.
const beat, beatRate = 1400 * time.Millisecond, 20

// peerActivityLabel summarizes a peer's running processes, separating actively working agents
// from idle open sessions.
func peerActivityLabel(running []Running) (text string, working int) {
	for _, r := range running {
		if r.Busy {
			working++
		}
	}
	idle := len(running) - working
	switch {
	case len(running) == 0:
		return "0 open", 0
	case working == 0:
		return fmt.Sprintf("%d open", idle), 0
	case idle == 0:
		return fmt.Sprintf("%d working", working), working
	default:
		return fmt.Sprintf("%d working · %d open", working, idle), working
	}
}

// tabBusyLabel returns a concise active step label for a busy conversation (e.g., "bash · running"
// or "working"), or "" when the conversation is idle.
func tabBusyLabel(t Tab, rows []Row) string {
	if !t.Busy {
		return ""
	}
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if !r.Live {
			continue
		}
		if r.Kind == "run" {
			for j := len(r.Actions) - 1; j >= 0; j-- {
				if r.Actions[j].Live && r.Actions[j].Verb != "" {
					return r.Actions[j].Verb + " · running"
				}
			}
			if len(r.Actions) == 1 && r.Actions[0].Verb != "" {
				return r.Actions[0].Verb + " · running"
			}
			if s := strings.TrimSpace(r.Now); s != "" {
				return s
			}
			if s := strings.TrimSpace(r.What); s != "" {
				return s
			}
		}
		if r.Kind == "peer" && r.Exchange != nil && r.Exchange.Who != "" {
			return r.Exchange.Who + " · running"
		}
	}
	if s := strings.TrimSpace(t.Status); s != "" {
		return s
	}
	return "working"
}

// quietAnim pauses continuous per-frame loader/pulse repaints inside off-center desaturated
// carousel cards so GPU shader layers never re-rasterize 20–120 times/sec while resting on the side.
var quietAnim bool

// telemetryLoader draws 4 crisp vertical micro-bars animating smoothly in a staggered harmonic
// wave (or a calm static level meter when Reduce Motion or quietAnim is active). Painted directly
// so it never rebuilds the view tree.
func telemetryLoader(color style.Color, w, h float32) ui.Element {
	c := ui.Current()
	static := c.Preferences().ReduceMotion || quietAnim
	return ui.Box().Style(style.Width(w), style.Height(h)).Draw(func(pt *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		const bars = 4
		gap := max(r.W*0.12, 1.25)
		bw := (r.W - gap*float32(bars-1)) / float32(bars)
		if bw < 1 {
			bw = 1
		}
		rad := min(bw/2, 1)
		t := float64(pt.Now().UnixNano()) / 1e9
		for i := range bars {
			var norm float64
			if static {
				norm = []float64{0.45, 0.85, 0.65, 0.35}[i]
			} else {
				phase := t*4.2 - float64(i)*0.75
				norm = 0.22 + 0.78*(0.5+0.5*math.Sin(phase))
			}
			bh := max(r.H*float32(norm), 2)
			x := r.X + float32(i)*(bw+gap)
			y := r.Y + r.H - bh
			alpha := float32(0.45 + 0.55*norm)
			pt.Fill(ui.Rect{X: x, Y: y, W: bw, H: bh}, color.Alpha(alpha), rad)
		}
		if !static {
			pt.AnimationFrameRate(24)
		}
	})
}

// dot marks what lives: round, or square for where a session runs; it pulses while it works.
func dot(color style.Color, size float32, pulse, square bool) ui.Element {
	c := ui.Current()
	e := ui.Box().Style(style.Width(size), style.Height(size))
	radius := size / 2
	if square {
		radius = 0
	}
	// Reduce Motion or off-center side card keeps it still: avoids continuous GPU layer repaints.
	if !pulse || quietAnim || c.Preferences().ReduceMotion {
		return e.Style(style.Background(color), style.Radius(radius))
	}
	// Painted, not built: a pulse built into the view (Element.Loop) builds the whole view every frame.
	return e.Draw(func(p *ui.Painter, r ui.Rect) {
		// It breathes: down and back up again in each beat.
		at := float32(p.Now().UnixNano()%int64(beat)) / float32(beat)
		p.Fill(r, color.Alpha(0.25+0.75*ui.EaseInOut(abs(1-2*at))), radius)
		p.AnimationFrameRate(beatRate)
	})
}

// monoRender desaturates unfocused parallel panes (carousel neighbors and unfocused splits)
// to 0% saturation so full color returns smoothly only on the focused pane.
var monoRender bool

func signalInk(c style.Color) style.Color {
	if monoRender {
		return p().mute
	}
	return c
}

// where is where a session runs, as a square: the ink for this computer, a paired device's own hue,
// red while it asks you something; it pulses while it works. Tabs, rows and the prompt box share it.
func where(n int, live, asks bool, here style.Color) ui.Element {
	color := hue(n, here)
	if asks {
		color = rupture
	}
	if monoRender {
		color = p().mute
	}
	return dot(color, 7, live, true)
}

// stretch is the EVA title card: Ubuntu Sans Mono Bold stretched ×1.9 tall, squeezed as needed;
// reserved for events and identities.
//
// The capitals are the font's own outlines, stretched as vectors and filled at the screen's
// resolution: text laid out and then scaled would stretch its pixels.
func stretch(text string, height float32, color style.Color, squeeze float32) ui.Element {
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if bold == nil {
		size := height / 1.9 / 0.7 // the cap height of Ubuntu Sans Mono is about 0.7em
		return ui.Row().Style(style.Height(height)).Children(func() {
			ui.Text(text).Style(style.FontSize(size), style.FontWeight(style.Bold), style.FixedLineHeight(size), style.TextColor(color), style.NoWrap(true), style.ScaleX(squeeze), style.ScaleY(1.9), style.Origin(0, 0.5))
		})
	}
	h, _ := bold.NominalGlyph('H')
	caps, _ := bold.GlyphExtents(h)
	sy := height / caps.YBearing // font units to DIPs, capitals filling the height
	sx := sy / 1.9 * squeeze
	// Letters are set by their ink, a fixed gap apart, as Matisse is: the mono's equal advances
	// would leave an I or an S floating in its cell.
	em := float32(bold.Upem())
	set := func(at func(g ot.GID, x float32)) (x float32) {
		for i, r := range text {
			if r == ' ' {
				x += 0.3 * em
				continue
			}
			g, _ := bold.NominalGlyph(r)
			ink, _ := bold.GlyphExtents(g)
			if i > 0 && text[i-1] != ' ' {
				x += 0.035 * em
			}
			at(g, x-ink.XBearing)
			x += ink.Width
		}
		return x
	}
	return ui.Box().Style(style.Width(set(func(ot.GID, float32) {})*sx), style.Height(height)).Label(text).Draw(func(p *ui.Painter, b ui.Rect) {
		var path ui.Path
		set(func(g ot.GID, gx float32) {
			x := b.X + gx*sx
			if o, ok := bold.GlyphDataOutline(g); ok {
				for _, s := range o.Segments {
					a := s.Args
					px := func(i int) (float32, float32) { return x + a[i].X*sx, b.Y + height - a[i].Y*sy }
					switch s.Op {
					case ot.SegmentOpMoveTo:
						path.MoveTo(px(0))
					case ot.SegmentOpLineTo:
						path.LineTo(px(0))
					case ot.SegmentOpQuadTo:
						x1, y1 := px(0)
						x2, y2 := px(1)
						path.QuadTo(x1, y1, x2, y2)
					case ot.SegmentOpCubeTo:
						x1, y1 := px(0)
						x2, y2 := px(1)
						x3, y3 := px(2)
						path.CubeTo(x1, y1, x2, y2, x3, y3)
					}
				}
			}
		})
		p.FillPath(&path, color)
	})
}

// actionLine is one line per action (a tool call, a thought, a group of them): a mark, the verb,
// what it acted on, what came of it. Settled rows sit quiet in mute/meta; live actions get the
// pulsing dot and full ink; failures surface in rupture.
func actionLine(verb, target, result string, live, failed bool, open *bool) ui.Element {
	pal := p()
	verbInk, targetInk := pal.mute, pal.meta
	if live || (open != nil && *open) {
		verbInk, targetInk = pal.fg, pal.mute
	}
	return ui.Row().Style(style.Width(style.Fill), style.Padding(3, 0, 3, 0), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Width(16), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch {
			case live:
				telemetryLoader(pal.fg, 12, 10)
			case failed:
				ink := rupture
				ui.Box().Style(style.Width(10), style.Height(10)).Draw(func(pt *ui.Painter, r ui.Rect) {
					p0, p1 := r.X+2.2, r.X+r.W-2.2
					q0, q1 := r.Y+2.2, r.Y+r.H-2.2
					pt.Line(p0, q0, p1, q1, 1.5, ink)
					pt.Line(p1, q0, p0, q1, 1.5, ink)
				})
			case open != nil:
				opened := *open
				ink := pal.meta.Alpha(0.8)
				ui.Box().Style(style.Width(10), style.Height(10)).Draw(func(pt *ui.Painter, r ui.Rect) {
					cx, cy := r.X+r.W/2, r.Y+r.H/2
					if opened {
						pt.StrokePolyline([][2]float32{
							{cx - 3.2, cy - 1.5},
							{cx, cy + 1.8},
							{cx + 3.2, cy - 1.5},
						}, 1.5, ink)
					} else {
						pt.StrokePolyline([][2]float32{
							{cx - 1.5, cy - 3.2},
							{cx + 1.8, cy},
							{cx - 1.5, cy + 3.2},
						}, 1.5, ink)
					}
				})
			}
		})
		// TODO(mygo 1.0): .TextColor(verbInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(verb).Style(style.MinWidth(68), style.MarginEnd(8), style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(verbInk), style.SingleLine(true))
		// TODO(mygo 1.0): .TextColor(targetInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(target).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(12), style.TextColor(targetInk), style.SingleLine(true)).Tooltip(target)
		if result != "" {
			r := pal.meta
			if failed {
				r = rupture
			}
			// TODO(mygo 1.0): .TextColor(r) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(result).Style(style.MaxWidth(style.Percent(30)), style.MarginStart(8), style.FontSize(11), style.TextColor(r), style.SingleLine(true))
		}
	})
}

// header is the bar of every screen below Home and its conversations: back, the name, what it
// shows, actions at right.
func header(name, sub string, back func(), right func()) {
	pal := p()
	// Without a way back, the name starts on the body's edge.
	// TODO(mygo 1.0): .Padding(map[bool]float32{true: 4, false: margin}[back != nil]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Width(style.Fill), style.Padding(6, 12, 10, map[bool]float32{true: 4, false: margin}[back != nil]), style.Gap(4)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if back != nil && press(ui.Row().Style(style.Padding(0, 10, 0, 10)).Children(func() {
			// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("‹").Style(style.FontSize(26), style.TextColor(pal.fg))
		})) {
			back()
		}
		ui.Column().Style(style.Grow(1), style.Basis(0)).Children(func() {
			ui.Text(name).Style(style.FontSize(title), style.FontWeight(style.Weight(strong)), style.SingleLine(true))
			if sub != "" {
				// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(sub).Style(style.FontSize(small), style.TextColor(pal.meta), style.SingleLine(true))
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if right != nil {
			ui.Row().Style(style.Gap(8)).Children(right)
		}
	})
}

// page is a screen's header and its scrolling body, in a column of reading width.
func page(top func(), body func()) {
	ui.Column().Style(style.Width(style.Fill), style.MaxWidth(760), style.Margin(0, style.AutoMargin)).Children(top)
	ui.ScrollView().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MaxWidth(760), style.Margin(0, style.AutoMargin), style.Gap(10), style.Padding(0, margin, 24)).Children(body)
	})
}

// section is a labelled region of a screen: a rule, its name, its state at right.
func section(name, state string, body func()) {
	pal := p()
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		rule(pal.rule)
		ui.Row().Style(style.Width(style.Fill), style.Padding(12, 0, 8, 0)).Children(func() {
			label(name).Style(style.Grow(1))
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(state).Style(style.FontSize(labelSize), style.TextColor(pal.meta))
		})
		body()
	})
}

// ago is how long ago, in a word, and a date past a week, which "45d" says worse.
func ago(ms int64) string {
	at := time.UnixMilli(ms)
	m := time.Since(at).Minutes()
	switch {
	case m < 1:
		return "now"
	case m < 60:
		return strconv.Itoa(int(m)) + "m"
	case m < 1440:
		return strconv.Itoa(int(m/60)) + "h"
	case m < 7*1440:
		return strconv.Itoa(int(m/1440)) + "d"
	case at.Year() == time.Now().Year():
		return at.Format("Jan 2")
	}
	return at.Format("Jan 2006")
}

func abs(x float32) float32 { return max(x, -x) }

// The NERV look, after Evangelion's interfaces: spent where it carries meaning (focus, a takeover,
// a gauge, a title card), never on every row.

// reveal is 0 to 1 over 260 ms, easing out, the first time e is built with key: what wipes or
// draws in plays it once. Reduce Motion skips to the end.
func reveal(e ui.Element, key any, delay time.Duration) float32 {
	return 1
}

// wipe hides what of e is right of v (0 to 1) under its ground, so e is uncovered from the left.
func wipe(e ui.Element, v float32, ground style.Color) {
	if v < 1 {
		e.DrawOver(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X + r.W*v, Y: r.Y - 4, W: r.W*(1-v) + 1, H: r.H + 8}, ground, 0)
		})
	}
}

// hazard is a band of warning stripes: ink slanting over ground.
func hazard(height float32, ground, ink style.Color) ui.Element {
	return ui.Box().Style(style.Width(style.Fill), style.Height(height), style.Background(ground), ui.GradientFill(ui.Stripes{Color: ink, Width: 6, Gap: 6, Angle: 45}))
}

// gauge is a reading in segments, as Evangelion shows a synchronisation rate and a TE synth shows
// level: housed in a recessed bay, lit up to value (0 to 1), vermilion past alarm.
func gauge(value float64, alarm float64) ui.Element {
	pal := p()
	const segments = 10
	lit := int(value*segments + 0.5)
	// TODO(mygo 1.0): .Background(pal.recessed) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(pal.rule.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Style(style.Gap(2), style.Padding(3, 4), style.Radius(3), style.Background(pal.recessed), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.55)), style.NoShrink(true)).Children(func() {
		for i := range segments {
			ink := pal.rule.Alpha(0.45)
			switch {
			case i < lit && value > alarm:
				ink = rupture
			case i < lit:
				ink = pal.fg
			}
			// A change runs along the segments, 15 ms apart, as a reading climbs on a NERV screen.
			ui.Box().Key(i).Style(style.Width(3), style.Height(9), style.Radius(1), style.Background(ink), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: easeOut, Delay: time.Duration(i) * 15 * time.Millisecond}, Colors: true}))
		}
	})
}

// hudLabel is a plain normal-case section heading with an optional trailing state.
func hudLabel(_ int, name, state string) ui.Element {
	pal := p()
	return ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(name).Style(style.FontSize(small), style.FontWeight(style.Weight(strong)), style.TextColor(pal.fg), style.Shrink(1), style.MinWidth(0))
		ui.Spacer()
		if state != "" {
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(state).Style(style.FontSize(small), style.TextColor(pal.meta), style.NoShrink(true))
		}
	})
}
