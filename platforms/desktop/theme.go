package main

import (
	"embed"
	"fmt"
	"log"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Web imports these same vector originals through Vite.
//
//go:embed *.svg
var illustrations embed.FS

func illustration(name string) *ui.SVG {
	data, err := illustrations.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(data)
}

var (
	ordalie      = illustration("ordalie.svg")
	fieldArt     = illustration("field.svg")
	intervention = illustration("intervention.svg")
)

var (
	texte = style.Hex("#FFFFFF")
	// rupture is the needs-you fill (stamp, question takeover); text on panes takes pal.ruptureInk.
	rupture  = style.LightDark(style.Hex("#EC401A"), style.Hex("#FF4E26"))
	blue     = style.Hex("#0044CC")
	charcoal = style.Hex("#161614")
)

// palette holds the tokens of docs/DESIGN.md for one theme. bg, rule and hover are the names the
// older screens use for panel, track and recessed.
type palette struct {
	side, panel, raised, recessed, sunk, track  style.Color
	fg, mute, meta, faint                       style.Color
	ruptureInk, crimson, amber, onAmber, active style.Color
	plus, minus                                 style.Color
	bg, rule, hover                             style.Color
}

func makePalette(pl palette) palette {
	pl.bg, pl.rule, pl.hover = pl.panel, pl.track, pl.recessed
	return pl
}

var (
	// Light is neutral aluminium grey, never beige or warm paper.
	light = makePalette(palette{
		side: style.Hex("#DADAD8"), panel: style.Hex("#E7E7E5"), raised: style.Hex("#F3F3F2"),
		recessed: style.Hex("#DCDCDA"), sunk: style.Hex("#CDCDCA"), track: style.Hex("#C2C2BF"),
		fg: style.Hex("#111111"), mute: style.Hex("#333333"), meta: style.Hex("#4F4F4D"), faint: style.Hex("#686866"),
		ruptureInk: style.Hex("#B8300F"), crimson: style.Hex("#A52D12"), amber: style.Hex("#B5480C"),
		onAmber: style.Hex("#FFFFFF"), active: style.Hex("#0F6B5C"), plus: style.Hex("#1E7E5B"), minus: style.Hex("#B23A1E"),
	})
	dark = makePalette(palette{
		side: style.Hex("#0A0B0A"), panel: style.Hex("#121312"), raised: style.Hex("#191A18"),
		recessed: style.Hex("#1F201D"), sunk: style.Hex("#2A2B27"), track: style.Hex("#34352F"),
		fg: style.Hex("#E8E6E0"), mute: style.Hex("#C9C7BF"), meta: style.Hex("#A5A29A"), faint: style.Hex("#85827B"),
		ruptureInk: style.Hex("#FF4E26"), crimson: style.Hex("#C73D1E"), amber: style.Hex("#F9AE77"),
		onAmber: style.Hex("#101110"), active: style.Hex("#5ABDAC"), plus: style.Hex("#5CC48F"), minus: style.Hex("#FF7A5C"),
	})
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

// Desktop sizes of docs/DESIGN.md: 12 caption, 12.5 previews and labels, 13.5 UI and step lines,
// 14 sidebar titles and nav, 15 messages, composer and titles, 15.5 prose.
const (
	title, body, small, labelSize = 15, 13.5, 13.5, 12
	secondary, navSize, prose     = 12.5, 14, 15.5
	medium, strong                = 500, 600
	margin                        = 16
	// Radius 2 for stamps and keys, 4 for rows, chips, code, buttons and the send button, 6 for
	// bubbles, choices and the composer. Floating controls are fully round: the running pill is a
	// capsule, its radius half its height. Nothing else is round.
	soft, pane, rowR, bubbleR, composerR = 2, 4, 4, 6, 6
	pillH                                = 30
	// Two voices: Orb Sans for what people read and write, Term Curly for what machines produce.
	sans, mono = "Orb Sans", "Iosevka Term Curly"
	human      = sans + ", " + mono + ", sans-serif"
	machine    = mono + ", monospace"
)

// float is the fill of what floats over content (composer, running pill, menus, sheets): one
// step brighter than what is under it, raised in light and recessed in dark. The composer, menus
// and sheets stay flat; only floating controls add a shadow.
func (pl *palette) float() style.Color {
	if pl == &dark {
		return pl.recessed
	}
	return pl.raised
}

// pillShadow is the one soft shadow the running pill and the new message chip lift with, the
// same in both themes: 0 1px 3px, black at 5%, lighter than other floating controls'. Floating over
// the log, over a code block of their own fill too, they keep a faint edge (floatEdge). Content
// surfaces never cast one.
var pillShadow = style.Shadow(floatEdge, style.BoxShadow{Y: 1, Blur: 3, Color: style.RGBA(0, 0, 0, 0.05)})

// floatShadow is a floating control's one soft shadow (the jump to latest key): 6%, lighter than
// the running pill's, with the same faint edge.
var floatShadow = style.Shadow(floatEdge, style.BoxShadow{Y: 2, Blur: 8, Color: style.RGBA(0, 0, 0, 0.06)})

// floatEdge is a floating control's edge over the log: 1px, black at 5% in light and white at 6% in
// dark, fainter than a panel's hairline, so a pill over a code block of the same fill still reads
// as over it.
var floatEdge = style.BoxShadow{Spread: 1, Color: style.LightDark(style.RGBA(0, 0, 0, 0.05), style.RGBA(255, 255, 255, 0.06))}

// A panel or window over content (the model panel, menus, pickers, the Settings window) has a
// hairline edge, 1px black at 9% in light and white at 8% in dark, drawn as a shadow so it follows
// the radius, and two shadows under it: panels 0 2px 6px and 0 8px 24px, windows 0 2px 6px and
// 0 18px 50px.
var (
	hairline     = style.BoxShadow{Spread: 1, Color: style.LightDark(style.RGBA(0, 0, 0, 0.09), style.RGBA(255, 255, 255, 0.08))}
	near         = style.BoxShadow{Y: 2, Blur: 6, Color: style.LightDark(style.RGBA(0, 0, 0, 0.06), style.RGBA(0, 0, 0, 0.40))}
	panelShadow  = style.Shadow(hairline, near, style.BoxShadow{Y: 8, Blur: 24, Color: style.LightDark(style.RGBA(0, 0, 0, 0.10), style.RGBA(0, 0, 0, 0.50))})
	windowShadow = style.Shadow(hairline, near, style.BoxShadow{Y: 18, Blur: 50, Color: style.LightDark(style.RGBA(0, 0, 0, 0.16), style.RGBA(0, 0, 0, 0.60))})
)

// panelMenu gives a menu drawn in the window the panel's edge and shadows, in place of MyGo's
// border; the system's menus take no style.
func panelMenu(fill func(*ui.Menu)) func(*ui.Menu) {
	return func(m *ui.Menu) {
		m.Style(style.BorderWidth(0), panelShadow)
		fill(m)
	}
}

// onFloat is a fill one step further up, for what sits on a floating surface: a hovered row, a
// key, a field.
func (pl *palette) onFloat() style.Color {
	if pl == &dark {
		return pl.sunk
	}
	return pl.recessed
}

// failInk is failure set as text: crimson on aluminium; on dark panes crimson reads under 4.5:1,
// so the red ink takes its place there. The 失敗 stamp keeps its crimson fill.
func (pl *palette) failInk() style.Color {
	if pl == &dark {
		return pl.ruptureInk
	}
	return pl.crimson
}

// code sets text in the machine voice.
func code() style.Attr { return style.Font(machine) }

// Motion, in Emil Kowalski's terms: strong curves rather than the built-in ones, and UI under 300 ms.
// Entering and pressing ease out; what moves on screen eases in and out. Nothing a key does animates.
var (
	easeOut   = ui.CubicBezier(0.23, 1, 0.32, 1)
	easeInOut = ui.CubicBezier(0.77, 0, 0.175, 1)
	drawer    = ui.CubicBezier(0.32, 0.72, 0, 1)

	pressing = ui.Animation{Duration: 100 * time.Millisecond, Ease: easeOut}                            // a press gives way
	hovering = ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.CubicBezier(0.25, 0.1, 0.25, 1)} // a colour, eased both ways
	opening  = ui.Animation{Duration: 160 * time.Millisecond, Ease: easeOut}                            // menus, pickers, folds
	// A tab's content coming in under its bar, by pointer only: quick and short.
	switching = ui.Animation{Duration: 180 * time.Millisecond, Ease: easeOut}
	// A passing note rises and sinks, softer than the rest.
	passing = ui.Animation{Duration: 400 * time.Millisecond, Ease: ui.CubicBezier(0.25, 0.1, 0.25, 1)}
	showing = ui.Animation{Duration: 250 * time.Millisecond, Ease: easeOut} // dialogs
	// Tiles taking new places, and a transcript following what streams in: a spring keeps its pace
	// when more comes on the way.
	moving = ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond}}
)

// p is the palette of the window's current appearance.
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

//go:embed assets/font/iosevka_thin.ttf assets/font/iosevka_light.ttf assets/font/iosevka_regular.ttf
//go:embed assets/font/iosevka_medium.ttf assets/font/iosevka_semibold.ttf assets/font/iosevka_bold.ttf
//go:embed assets/font/orb_sans_*.ttf
var fonts embed.FS

// Register before MyGo measures any view, including in a standalone binary and the tester.
func init() {
	for _, weight := range []string{"thin", "light", "regular", "medium", "semibold", "bold"} {
		data, err := fonts.ReadFile("assets/font/iosevka_" + weight + ".ttf")
		if err != nil {
			panic(err)
		}
		if err := ui.RegisterFont(data, mono); err != nil {
			log.Printf("register %s %s: %v", mono, weight, err)
		}
	}
	for _, weight := range []string{"regular", "medium", "semibold"} {
		data, err := fonts.ReadFile("assets/font/orb_sans_" + weight + ".ttf")
		if err != nil {
			panic(err)
		}
		if err := ui.RegisterFont(data, sans); err != nil {
			log.Printf("register %s %s: %v", sans, weight, err)
		}
	}
}

// makeTheme gives MyGo Orb's face, paper and ink.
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
	base.Font, base.FontSize, base.Radius = human, body, rowR
	base.Background, base.Text, base.TextMuted, base.Border = pal.bg, pal.fg, pal.meta, pal.rule
	base.Surface, base.SurfaceHover, base.SurfacePressed = pal.raised, pal.raised.Mix(pal.fg, 0.04), pal.raised.Mix(pal.fg, 0.08)
	base.Accent, base.AccentHover, base.AccentPressed, base.AccentText = pal.fg, pal.fg, pal.mute, pal.bg
	base.Danger, base.Focus, base.Selection = rupture, pal.mute, pal.fg.Alpha(0.18)
	base.Inverse, base.InverseText = pal.fg, pal.bg
	return &base
}

var lightTheme, darkTheme = makeTheme(false), makeTheme(true)

func theme() { ui.Current().SetThemes(lightTheme, darkTheme) }

func applyTheme(c *ui.Context, mode string) {
	switch mode {
	case "light":
		c.SetTheme(lightTheme)
	case "dark":
		c.SetTheme(darkTheme)
	default:
		c.SetTheme(nil) // Resume the custom pair installed when the window opened.
	}
}

// label is a plain lowercase label: 12.5, meta, never tracked out or set in capitals.
func label(s string) ui.Element {
	return ui.Text(s).Style(style.FontSize(secondary), style.TextColor(p().meta), style.SingleLine(true))
}

// onPress makes e give way under the pointer the moment it goes down (scaled to 0.98), and runs fn on click.
func onPress(e ui.Element, fn func()) ui.Element {
	return e.Style(
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Scale(0.97)),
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
		style.Pressed(style.Scale(0.97)),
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
	return pressAt(linkElement(text, key), 2)
}

func linkElement(text, key string) ui.Element {
	pal := p()
	return hover(ui.Row().Style(style.Height(26), style.Padding(0, 8), style.Margin(0, -8), style.Gap(8), style.Radius(rowR), style.Align(style.Center)), pal.recessed).Children(func() {
		ui.Text(text).Style(style.FontSize(secondary), style.TextColor(pal.mute))
		if key != "" {
			keycap(key)
		}
	})
}

// keycap is a key's glyph on its recessed block, as the hints by an action show it.
func keycap(key string) ui.Element {
	pal := p()
	return keyCap(key, pal.onFloat(), pal.meta)
}

// empty says a list has nothing to show, and why, where its rows would be.
func empty(text string) ui.Element {
	return ui.Text(text).Style(style.FontSize(secondary), style.TextColor(p().faint), style.Padding(10, 0, 10, 0))
}

// rule once drew a hairline between regions; panes are separated by tone and space now, so it
// leaves a 2px gap.
func rule(style.Color) ui.Element {
	return ui.Box().Style(style.Height(2), style.Width(style.Fill))
}

// btn is the one button: a fill, the strong one inverted; it reports a click.
func btn(text string, inverted bool, color, on style.Color) bool {
	pal := p()
	e := ui.Row().Style(style.Height(32), style.Padding(0, 14), style.Radius(rowR), style.Justify(style.Center), style.Align(style.Center))
	fg := color
	if inverted {
		e.Style(style.Background(color))
		fg = on
	} else {
		fill := pal.onFloat()
		if color == texte {
			fill = texte.Alpha(0.16)
		}
		e.Style(style.Background(fill))
		hover(e, fill.Mix(pal.fg, 0.06))
	}
	e.Children(func() {
		ui.Text(text).Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(fg), style.SingleLine(true))
	})
	return pressAt(e, 2)
}

// chip is a small mark on a fill: inverted, plain or quiet.
func chip(text string, kind int) ui.Element {
	pal := p()
	bg, fg := pal.onFloat(), pal.fg
	switch kind {
	case inverted:
		bg, fg = pal.fg, pal.panel
	case quiet:
		fg = pal.meta
	}
	return ui.Row().Style(style.Height(22), style.Padding(0, 8), style.Radius(soft), style.Background(bg), style.Align(style.Center)).Children(func() {
		ui.Text(text).Style(style.FontSize(labelSize), style.TextColor(fg), style.SingleLine(true))
	})
}

const (
	outline = iota
	inverted
	quiet
)

// field is the one text field: a round outline that firms up once it holds something.
func field(value *string, hint string, secret bool) *ui.TextInputElement {
	sig := ui.NewSignal(*value)
	in := fieldInput(sig).Placeholder(hint).OnChange(func() { *value = sig.Peek() })
	if secret {
		in.Password(true)
	}
	return in
}

func fieldInput(sig *ui.Signal[string]) *ui.TextInputElement {
	pal := p()
	in := ui.TextInputBase(sig)
	in.Style(style.PlaceholderColor(pal.faint), style.Padding(7, 10), style.Radius(rowR), style.Background(pal.onFloat()), style.FontSize(body), style.CaretColor(pal.amber))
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

// tabBusyLabel returns a concise active step label for a busy conversation (e.g., "ran · running"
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
				if r.Actions[j].Live {
					return r.Actions[j].Did + " · running"
				}
			}
			if len(r.Actions) == 1 {
				return r.Actions[0].Did + " · running"
			}
			if s := strings.TrimSpace(r.Now); s != "" {
				return s
			}
			if s := strings.TrimSpace(said(r.Say)); s != "" {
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

func agentSignal(live, waiting bool) {
	pal := p()
	ink, label := pal.meta, "Idle"
	if waiting {
		ink, label = pal.amber, "Needs input"
	} else if live {
		ink, label = pal.active, "Running"
	}
	ui.Box().Label(label).Style(style.Width(14), style.Height(16), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Draw(func(pt *ui.Painter, r ui.Rect) {
		var path ui.Path
		if waiting {
			pt.Fill(ui.Rect{X: r.X + 6, Y: r.Y, W: 2, H: 7}, ink, 0)
			pt.FillPath(path.Circle(r.X+7, r.Y+10, 4.5), ink)
		} else {
			pt.StrokePath(path.Circle(r.X+7, r.Y+8, 5), 1.4, ink)
		}
	}).Children(func() {
		if live && !waiting {
			dot(ink, 5, true, false)
		}
	})
}

func dotLeader() {
	ink := p().meta.Alpha(0.6)
	ui.Box().Style(style.Grow(1), style.Height(2)).Draw(func(pt *ui.Painter, r ui.Rect) {
		for x := float32(4); x < r.W-4; x += 6 {
			pt.Fill(ui.Rect{X: r.X + x, Y: r.Y, W: 2, H: 2}, ink, 1)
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
		p.Fill(r, color.Alpha(0.55+0.45*ui.EaseInOut(abs(1-2*at))), radius)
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

// where is where a session runs, as its device diamond: the ink for this computer, a paired
// device's own hue, amber when input is needed.
func where(n int, live, asks bool, here style.Color) ui.Element {
	color := hue(n, here)
	if asks {
		color = p().amber
	}
	if monoRender {
		color = p().mute
	}
	return diamond(color, 8)
}

func wordmark(ink style.Color) {
	ui.Text("ORB").Style(
		style.FontSize(16), style.FontWeight(style.Bold), style.TextColor(ink),
		style.NoWrap(true), style.Origin(0.5, 0.5), style.ScaleX(0.92), style.ScaleY(1.48),
	)
}

// header is the bar of every screen below Home and its conversations: back, the name, what it
// shows, actions at right.
func header(name, sub string, back func(), right func()) {
	pal := p()
	// Without a way back, the name starts on the body's edge.
	ui.Row().Style(style.Width(style.Fill), style.Padding(6, 12, 10, map[bool]float32{true: 4, false: margin}[back != nil]), style.Gap(4)).Children(func() {
		if back != nil && press(ui.Row().Style(style.Padding(0, 10, 0, 10)).Children(func() {
			ui.Text("‹").Style(style.FontSize(26), style.TextColor(pal.fg))
		})) {
			back()
		}
		ui.Column().Style(style.Grow(1), style.Basis(0)).Children(func() {
			ui.Text(name).Style(style.FontSize(title), style.FontWeight(style.Weight(strong)), style.SingleLine(true))
			if sub != "" {
				ui.Text(sub).Style(style.FontSize(secondary), style.TextColor(pal.meta), style.SingleLine(true))
			}
		})
		if right != nil {
			ui.Row().Style(style.Gap(8)).Children(right)
		}
	})
}

// activePageScroll optionally attaches a persistent ScrollState to page()'s ScrollView so
// Settings screens keep their scroll position across live login/Mitosis/RPC updates.
var activePageScroll *ui.ScrollState

// page is a screen's header and its scrolling body, in a column of reading width.
func page(top func(), body func()) {
	ui.Column().Style(style.Width(style.Fill), style.MaxWidth(760), style.Margin(0, style.AutoMargin)).Children(top)
	sv := ui.ScrollView().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill))
	if activePageScroll != nil {
		sv.TrackScroll(activePageScroll)
	}
	sv.Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.MaxWidth(760), style.Margin(0, style.AutoMargin), style.Gap(10), style.Padding(0, margin, 24)).Children(body)
	})
}

// section is a named region of a screen: its name, its state at right, then what it holds; space
// separates sections, never a line.
func section(name, state string, body func()) {
	pal := p()
	ui.Column().Style(style.Width(style.Fill), style.Margin(10, 0, 0, 0)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Padding(8, 0, 6, 0)).Children(func() {
			ui.Text(name).Style(style.Grow(1), style.FontSize(small), style.FontWeight(style.Weight(strong)), style.TextColor(pal.fg), style.SingleLine(true))
			ui.Text(state).Style(style.FontSize(secondary), style.TextColor(pal.faint))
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

// Context usage, in tenths of a full window.
func gauge(value float64, alarm float64) ui.Element {
	pal := p()
	const segments = 10
	lit := int(value*segments + 0.5)
	return ui.Row().Style(style.Gap(1), style.NoShrink(true)).Children(func() {
		for i := range segments {
			ink := pal.rule
			switch {
			case i < lit && value > alarm:
				ink = rupture
			case i < lit:
				ink = pal.fg
			}
			// A change runs along the segments, 15 ms apart, as a reading climbs on a NERV screen.
			ui.Box().Key(i).Style(style.Width(3), style.Height(8), style.Background(ink), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: easeOut, Delay: time.Duration(i) * 15 * time.Millisecond}, Colors: true}))
		}
	})
}

// hudLabel is a plain normal-case section heading with an optional trailing state.
func hudLabel(_ int, name, state string) ui.Element {
	pal := p()
	return ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		ui.Text(name).Style(style.FontSize(small), style.FontWeight(style.Weight(strong)), style.TextColor(pal.fg), style.Shrink(1), style.MinWidth(0))
		ui.Spacer()
		if state != "" {
			ui.Text(state).Style(style.FontSize(small), style.TextColor(pal.meta), style.NoShrink(true))
		}
	})
}
