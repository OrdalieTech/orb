package theme

import (
	"fmt"
	"maps"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/internal/themefile"
	"github.com/OrdalieTech/orb/tui"
)

var backgroundTokens = map[string]bool{
	"selectedBg": true, "scrollbarThumb": true, "searchMatchBg": true, "userMessageBg": true, "customMessageBg": true,
	"toolPendingBg": true, "toolSuccessBg": true, "toolErrorBg": true,
	"diffAddedBg": true, "diffRemovedBg": true, "diffGutterBg": true, "modalBackdropBg": true, "mdCodeBlockBg": true,
}

type Theme struct {
	terminalPalette *atomic.Pointer[Theme]
	Name            string
	SourcePath      string
	SourceInfo      *extensions.SourceInfo
	mode            ColorMode
	foreground      map[string]string
	background      map[string]string
	resolved        map[string]themefile.Color
	export          map[string]themefile.Color
	appearance      string
}

func Parse(label string, data []byte, mode ColorMode) (*Theme, error) {
	parsed, err := themefile.Parse(label, data)
	if err != nil {
		return nil, err
	}
	return FromFile(parsed, mode), nil
}

// FromFile renders a parsed theme resource for a terminal color mode.
func FromFile(source *themefile.Theme, mode ColorMode) *Theme {
	if mode == "" {
		mode = DetectColorMode(nil)
	}
	theme := &Theme{
		Name: source.Name, SourcePath: source.SourcePath, mode: mode, appearance: source.Appearance,
		foreground: map[string]string{}, background: map[string]string{}, resolved: map[string]themefile.Color{}, export: map[string]themefile.Color{},
	}
	for name, color := range source.Colors {
		theme.resolved[name] = color
		if backgroundTokens[name] {
			theme.background[name] = ansiBackground(color, mode)
		} else {
			theme.foreground[name] = ansiForeground(color, mode)
		}
	}
	maps.Copy(theme.export, source.Export)
	return theme
}

func terminalTheme(mode ColorMode) *Theme {
	theme := &Theme{terminalPalette: &atomic.Pointer[Theme]{}, Name: "terminal", mode: mode, foreground: map[string]string{}, background: map[string]string{}, resolved: map[string]themefile.Color{}}
	colors := map[string]int{
		"accent": 6, "borderAccent": 6, "mdHeading": 6, "mdLink": 6, "mdCode": 6, "syntaxFunction": 6, "thinkingMedium": 6, "thinkingHigh": 5, "thinkingXhigh": 5, "thinkingMax": 5,
		"success": 2, "toolDiffAdded": 2, "syntaxString": 2,
		"error": 1, "toolDiffRemoved": 1,
		"warning": 3, "syntaxNumber": 3,
		"customMessageLabel": 5, "syntaxKeyword": 5,
	}
	for _, name := range append(append([]string{}, themefile.RequiredColors...), "thinkingMax", "searchMatchText", "scrollbarThumb", "searchMatchBg", "diffAddedBg", "diffRemovedBg", "diffGutterBg", "modalBackdropBg", "modalBackdropText", "mdCodeBlockBg") {
		color := themefile.Color{}
		if index, ok := colors[name]; ok {
			color = themefile.Color{Index: &index}
		}
		theme.resolved[name] = color
		if backgroundTokens[name] {
			theme.background[name] = ansiBackground(color, mode)
		} else {
			theme.foreground[name] = ansiForeground(color, mode)
		}
	}
	for _, name := range []string{"selectedBg", "searchMatchBg", "scrollbarThumb"} {
		theme.background[name] = "\x1b[4m"
	}
	return theme
}

// SetTerminalBackground swaps an immutable palette so existing render closures
// adopt terminal appearance changes without rebuilding conversation components.
func (theme *Theme) SetTerminalBackground(background tui.RgbColor) {
	if theme.terminalPalette == nil {
		return
	}
	next := terminalTheme(theme.mode)
	bg := fmt.Sprintf("#%02x%02x%02x", background.R, background.G, background.B)
	light := BackgroundAppearance(background) == Light
	next.appearance = string(Dark)
	if light {
		next.appearance = string(Light)
	}
	ink, accent, purple, green, red, amber := "#eeeeee", "#70c9bf", "#c4a7e7", "#91c789", "#ed9993", "#dfba73"
	if light {
		ink, accent, purple, green, red, amber = "#202428", "#087f83", "#8552a0", "#387348", "#b04040", "#916018"
	}
	blend := func(a, b string, amount float64) string {
		ar, ag, ab, _ := themefile.ParseHex(a)
		br, bg, bb, _ := themefile.ParseHex(b)
		return fmt.Sprintf("#%02x%02x%02x", int(float64(ar)*(1-amount)+float64(br)*amount), int(float64(ag)*(1-amount)+float64(bg)*amount), int(float64(ab)*(1-amount)+float64(bb)*amount))
	}
	displayed := func(value string) float64 {
		if theme.mode == Color256 {
			r, g, b, _ := themefile.ParseHex(value)
			value = themefile.ANSI256ToHex(rgbTo256(r, g, b))
		}
		return luminanceHex(value)
	}
	contrast := func(foreground, surface string) float64 {
		x, y := displayed(foreground), displayed(surface)
		ratio := (max(x, y) + .05) / (min(x, y) + .05)
		if surface == bg {
			// The terminal's unpainted background is not quantized by Orb.
			y = luminanceHex(bg)
			ratio = min(ratio, (max(x, y)+.05)/(min(x, y)+.05))
		}
		return ratio
	}
	if contrast(ink, bg) < 4.5 {
		ink = "#ffffff"
		if light {
			ink = "#000000"
		}
	}
	surface := func(amount float64) string {
		paper := "#000000"
		if light {
			paper = "#ffffff"
		}
		value := blend(bg, ink, amount)
		for range 32 {
			if contrast(ink, value) >= 4.5 {
				return value
			}
			value = blend(value, paper, .06)
		}
		return paper
	}
	accent, purple = blend(accent, ink, .4), blend(purple, ink, .3)
	panel, selected := surface(.045), surface(.10)
	backdrop := blend(bg, "#000000", .14)
	set := func(names, value string) {
		for _, name := range strings.Fields(names) {
			color := themefile.Color{Text: value}
			next.resolved[name] = color
			if backgroundTokens[name] {
				next.background[name] = ansiBackground(color, theme.mode)
			} else {
				next.foreground[name] = ansiForeground(color, theme.mode)
			}
		}
	}
	// readable darkens or lightens value toward ink until it reaches ratio
	// against every surface it sits on.
	readableAt := func(value string, ratio float64) string {
		for range 32 {
			minimum := 21.0
			for _, surface := range []string{bg, panel, selected} {
				minimum = min(minimum, contrast(value, surface))
			}
			if minimum >= ratio {
				return value
			}
			value = blend(value, ink, .12)
		}
		return ink
	}
	readable := func(value string) string { return readableAt(value, 4.5) }
	set("accent borderAccent mdHeading mdLink mdCode syntaxFunction syntaxType thinkingLow thinkingMedium", readable(accent))
	set("customMessageLabel syntaxKeyword", readable(purple))
	set("success toolDiffAdded syntaxString", readable(green))
	set("error toolDiffRemoved", readable(red))
	set("warning syntaxNumber bashMode", readable(amber))
	// Text steps down in three levels: ink for what was said, muted for what
	// supports it (reasoning, tool output, quotes), dim for chrome (hints,
	// times, labels); rules and rails fade further, being only structure.
	set("muted thinkingText syntaxComment mdLinkUrl mdQuote toolOutput toolDiffContext thinkingOff thinkingMinimal thinkingHigh thinkingXhigh thinkingMax", readable(blend(bg, ink, .65)))
	set("dim border mdCodeBlockBorder", readableAt(blend(bg, ink, .42), 3))
	set("borderMuted mdQuoteBorder mdHr", blend(bg, ink, .22))
	set("text searchMatchText toolTitle userMessageText customMessageText mdCodeBlock syntaxVariable syntaxOperator syntaxPunctuation", ink)
	set("toolPendingBg userMessageBg customMessageBg mdCodeBlockBg", panel)
	set("selectedBg searchMatchBg scrollbarThumb", selected)
	set("toolSuccessBg diffAddedBg", blend(bg, green, .09))
	set("toolErrorBg diffRemovedBg", blend(bg, red, .09))
	set("diffGutterBg", bg)
	set("modalBackdropBg", backdrop)
	set("modalBackdropText", blend(backdrop, ink, .38))
	next.export = map[string]themefile.Color{"pageBg": {Text: bg}, "cardBg": {Text: panel}, "infoBg": {Text: panel}}
	theme.terminalPalette.Store(next)
}

// BackgroundAppearance uses the crossover where black and white have equal contrast.
func BackgroundAppearance(background tui.RgbColor) TerminalTheme {
	if luminance(background.R, background.G, background.B) > .179 {
		return Light
	}
	return Dark
}

func (theme *Theme) ColorMode() ColorMode { return theme.mode }

// Appearance is the background the theme is designed for: declared in its
// file, else detected from its own colors, else the terminal's.
func (theme *Theme) Appearance() string {
	palette := theme.Palette()
	if palette.appearance != "" {
		return palette.appearance
	}
	var foreground, background []float64
	for name, color := range palette.resolved {
		// Terminal defaults and palette colors 0-15 follow the user's terminal.
		if color.Index != nil && *color.Index < 16 || color.Index == nil && color.Text == "" {
			continue
		}
		if hex, err := color.Hex(""); err == nil {
			if backgroundTokens[name] {
				background = append(background, luminanceHex(hex))
			} else {
				foreground = append(foreground, luminanceHex(hex))
			}
		}
	}
	average := func(values []float64) float64 {
		total := 0.0
		for _, value := range values {
			total += value
		}
		return total / float64(len(values))
	}
	switch {
	case len(foreground) > 0 && len(background) > 0 && average(background) < average(foreground),
		len(foreground) == 0 && len(background) > 0 && average(background) < .179,
		len(background) == 0 && len(foreground) > 0 && average(foreground) > .179:
		return string(Dark)
	case len(foreground) > 0 || len(background) > 0:
		return string(Light)
	}
	return string(DetectBackground(nil).Theme)
}

// Colors returns every token's concrete color as #rrggbb. Tokens left to the
// terminal default get the usual default color for the theme's appearance.
func (theme *Theme) Colors() map[string]string {
	foreground, background := "#e5e5e7", "#000000"
	if theme.Appearance() == string(Light) {
		foreground, background = "#000000", "#ffffff"
	}
	palette := theme.Palette()
	result := make(map[string]string, len(palette.resolved))
	for name, color := range palette.resolved {
		fallback := foreground
		if backgroundTokens[name] {
			fallback = background
		}
		if hex, err := color.Hex(fallback); err == nil {
			result[name] = strings.ToLower(hex)
		}
	}
	return result
}

// Palette identifies the immutable colors used by cached renderers.
func (theme *Theme) Palette() *Theme {
	if theme != nil && theme.terminalPalette != nil {
		if palette := theme.terminalPalette.Load(); palette != nil {
			return palette
		}
	}
	return theme
}

// ClearTerminalBackground restores terminal-native colors after a failed query.
func (theme *Theme) ClearTerminalBackground() {
	if theme.terminalPalette != nil {
		theme.terminalPalette.Store(nil)
	}
}

func (theme *Theme) ForegroundANSI(name string) (string, error) {
	theme = theme.Palette()
	value, ok := theme.foreground[name]
	if !ok {
		return "", fmt.Errorf("unknown theme color: %s", name)
	}
	return value, nil
}

func (theme *Theme) BackgroundANSI(name string) (string, error) {
	theme = theme.Palette()
	value, ok := theme.background[name]
	if !ok {
		return "", fmt.Errorf("unknown theme background color: %s", name)
	}
	return value, nil
}

func (theme *Theme) Foreground(name, value string) string {
	prefix, err := theme.ForegroundANSI(name)
	if err != nil {
		panic(err)
	}
	return prefix + value + "\x1b[39m"
}

func (theme *Theme) Background(name, value string) string {
	prefix, err := theme.BackgroundANSI(name)
	if err != nil {
		panic(err)
	}
	if prefix == "\x1b[4m" {
		return prefix + tui.ReopenAfterReset(prefix, value) + "\x1b[24m"
	}
	return prefix + value + "\x1b[49m"
}

func Bold(value string) string          { return "\x1b[1m" + value + "\x1b[22m" }
func Italic(value string) string        { return "\x1b[3m" + value + "\x1b[23m" }
func Underline(value string) string     { return "\x1b[4m" + value + "\x1b[24m" }
func Inverse(value string) string       { return "\x1b[7m" + value + "\x1b[27m" }
func Strikethrough(value string) string { return "\x1b[9m" + value + "\x1b[29m" }

func (theme *Theme) Markdown(codeBlockIndent string) tui.MarkdownTheme {
	return markdownTheme(func() *Theme { return theme }, codeBlockIndent)
}

func markdownTheme(current func() *Theme, codeBlockIndent string) tui.MarkdownTheme {
	style := func(name string) tui.StyleFunc {
		return func(value string) string { return current().Foreground(name, value) }
	}
	result := tui.MarkdownTheme{
		Heading: style("mdHeading"), Link: style("mdLink"), LinkURL: style("mdLinkUrl"), Code: style("mdCode"),
		CodeBlock: style("mdCodeBlock"), CodeBlockBorder: style("mdCodeBlockBorder"), Quote: style("mdQuote"),
		QuoteBorder: style("mdQuoteBorder"), HorizontalRule: style("mdHr"), TableRule: style("mdHr"), ListBullet: style("mdListBullet"),
		Bold: Bold, Italic: Italic, Underline: Underline, Strikethrough: Strikethrough,
		HighlightCode: func(code, language string) []string { return Highlight(code, language, current()) },
		CodeBlockBackground: func(value string) string {
			if prefix, err := current().BackgroundANSI("mdCodeBlockBg"); err == nil && prefix != "" {
				return prefix + value + "\x1b[49m"
			}
			return value
		},
		CodeBlockIndent: codeBlockIndent,
	}
	if result.CodeBlockIndent == "" {
		result.CodeBlockIndent = "  "
	}
	return result
}

func (theme *Theme) ResolvedColors(light bool) map[string]string {
	defaultText := "#e5e5e7"
	if light {
		defaultText = "#000000"
	}
	return themefile.HexColors(theme.Palette().resolved, defaultText)
}

// ─────────────────────────────────────────────────────────────
// Package-level current-theme accessors
// ─────────────────────────────────────────────────────────────

var (
	currentMu         sync.RWMutex
	currentTheme      *Theme
	currentRegistry   *Registry
	currentController *Controller
)

func SetCurrent(t *Theme) { currentMu.Lock(); currentTheme = t; currentMu.Unlock() }
func Current() *Theme     { currentMu.RLock(); defer currentMu.RUnlock(); return currentTheme }

// Initialize installs the production registry/controller used by package-level
// render helpers and extension theme APIs.
func Initialize(registry *Registry, setting string, terminal TerminalTheme, onChange func()) *Controller {
	controller := NewController(registry, setting, terminal, onChange)
	currentMu.Lock()
	currentRegistry, currentController = registry, controller
	currentTheme = controller.Current()
	currentMu.Unlock()
	return controller
}

func FG(color, text string) string {
	t := Current()
	if t == nil {
		return text
	}
	return t.Foreground(color, text)
}

func BG(color, text string) string {
	t := Current()
	if t == nil {
		return text
	}
	return t.Background(color, text)
}

func FGANSI(color string) string {
	t := Current()
	if t == nil {
		return ""
	}
	v, _ := t.ForegroundANSI(color)
	return v
}

func BGANSI(color string) string {
	t := Current()
	if t == nil {
		return ""
	}
	v, _ := t.BackgroundANSI(color)
	return v
}

func ColorModeGlobal() string {
	t := Current()
	if t == nil {
		return ""
	}
	return string(t.ColorMode())
}

func MarkdownTheme() tui.MarkdownTheme {
	t := Current()
	if t == nil {
		return tui.MarkdownTheme{}
	}
	return markdownTheme(Current, "")
}

func EditorTheme() tui.EditorTheme {
	return tui.EditorTheme{
		Selection:   func(s string) string { return BG("selectedBg", FG("text", s)) },
		BorderColor: func(s string) string { return FG("borderMuted", s) },
		SelectList: tui.SelectListTheme{
			SelectedPrefix: func(s string) string { return FG("accent", Bold(s)) },
			SelectedText:   func(s string) string { return BG("selectedBg", FG("accent", s)) },
			Description:    func(s string) string { return FG("muted", s) },
			ScrollInfo:     func(s string) string { return FG("dim", s) },
			NoMatch:        func(s string) string { return FG("warning", s) },
		},
	}
}

func ThinkingBorderColor(level engine.ThinkingLevel) func(string) string {
	key := "thinkingMedium"
	switch level {
	case "off":
		key = "thinkingOff"
	case "minimal":
		key = "thinkingMinimal"
	case "low":
		key = "thinkingLow"
	case "medium":
		key = "thinkingMedium"
	case "high":
		key = "thinkingHigh"
	case "xhigh":
		key = "thinkingXhigh"
	case "max":
		key = "thinkingXhigh"
	}
	return func(s string) string { return FG(key, s) }
}

func BashModeBorderColor() func(string) string {
	return func(s string) string { return FG("bashMode", s) }
}

func GetAllThemes() []extensions.ThemeInfo {
	currentMu.RLock()
	registry := currentRegistry
	currentMu.RUnlock()
	if registry == nil {
		return []extensions.ThemeInfo{}
	}
	result := make([]extensions.ThemeInfo, 0)
	for _, name := range registry.Available() {
		value, _ := registry.Get(name)
		var path *string
		if value != nil && value.SourcePath != "" {
			copy := value.SourcePath
			path = &copy
		}
		result = append(result, extensions.ThemeInfo{Name: name, Path: path})
	}
	return result
}

func SetTheme(name string) error {
	currentMu.RLock()
	controller := currentController
	currentMu.RUnlock()
	if controller == nil {
		return fmt.Errorf("theme controller is not initialized")
	}
	return controller.Set(name)
}

func GetTheme(name string) *Theme {
	currentMu.RLock()
	registry := currentRegistry
	currentMu.RUnlock()
	if registry == nil {
		return nil
	}
	value, _ := registry.Get(name)
	return value
}

func (theme *Theme) ExportColors() map[string]string {
	result := themefile.HexColors(theme.Palette().export, "")
	maps.DeleteFunc(result, func(_, value string) bool { return value == "" })
	return result
}
