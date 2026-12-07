package main

import (
	"cmp"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// promptPattern finds what the box draws as chips while you write; tokens stay plain text on the wire.
var (
	promptPattern      = regexp.MustCompile(`^/[\w:.-]+|(^|\s)(/skill:[\w.-]+|@[^\s]+|#[\w-]+)`)
	promptCodePattern  = regexp.MustCompile("`[^`\\n]+`")
	promptBoldPattern  = regexp.MustCompile(`\*\*[^*\n]+\*\*|__[^_\n]+__`)
	promptStrikePat    = regexp.MustCompile(`~~[^~\n]+~~`)
	promptItalicPat    = regexp.MustCompile(`(?:^|[^*])(\*[^*\n]+\*)(?:[^*]|$)`)
	promptHeadingPat   = regexp.MustCompile(`^#{1,6}\s+.+`)
	promptQuoteLinePat = regexp.MustCompile(`^>\s?.*`)
)

// promptTextRanges computes live styling ranges for /commands, @mentions, #refs, and inline Markdown.
func promptTextRanges(draft string, pal palette) []ui.TextRange {
	if draft == "" {
		return nil
	}
	var ranges []ui.TextRange
	byteToRune := func(idx int) int { return len([]rune(draft[:idx])) }

	// Line-level Markdown: headings and blockquotes.
	lineStart := 0
	for lineStart <= len(draft) {
		nl := strings.IndexByte(draft[lineStart:], '\n')
		lineEnd := len(draft)
		if nl >= 0 {
			lineEnd = lineStart + nl
		}
		line := draft[lineStart:lineEnd]
		switch {
		case promptHeadingPat.MatchString(line):
			ranges = append(ranges, ui.TextRange{
				Start:  byteToRune(lineStart),
				End:    byteToRune(lineEnd),
				Weight: strong,
			})
		case promptQuoteLinePat.MatchString(line):
			ranges = append(ranges, ui.TextRange{
				Start: byteToRune(lineStart),
				End:   byteToRune(lineEnd),
				Color: pal.mute,
			})
		}
		if nl < 0 {
			break
		}
		lineStart = lineEnd + 1
	}

	// Inline Markdown spans.
	for _, m := range promptBoldPattern.FindAllStringIndex(draft, -1) {
		ranges = append(ranges, ui.TextRange{
			Start:  byteToRune(m[0]),
			End:    byteToRune(m[1]),
			Weight: strong,
		})
	}
	for _, m := range promptItalicPat.FindAllStringSubmatchIndex(draft, -1) {
		if m[2] >= 0 {
			ranges = append(ranges, ui.TextRange{
				Start: byteToRune(m[2]),
				End:   byteToRune(m[3]),
				Color: pal.mute,
			})
		}
	}
	for _, m := range promptStrikePat.FindAllStringIndex(draft, -1) {
		ranges = append(ranges, ui.TextRange{
			Start: byteToRune(m[0]),
			End:   byteToRune(m[1]),
			Color: pal.meta,
		})
	}
	for _, m := range promptCodePattern.FindAllStringIndex(draft, -1) {
		ranges = append(ranges, ui.TextRange{
			Start:  byteToRune(m[0]),
			End:    byteToRune(m[1]),
			Color:  pal.fg,
			Weight: medium,
		})
	}

	// Prompt chips: /command, /skill:, @file, #ref.
	for _, m := range promptPattern.FindAllStringSubmatchIndex(draft, -1) {
		start, end := m[0], m[1]
		if m[4] >= 0 {
			start, end = m[4], m[5]
		}
		r := ui.TextRange{Start: byteToRune(start), End: byteToRune(end), Weight: medium}
		switch draft[start] {
		case '/':
			r.Weight = strong
		case '#':
			r.Color = pal.meta
		}
		ranges = append(ranges, r)
	}
	return ranges
}

// promptBox is where a message is written: the slash palette and @ completions above it, where it
// runs and its model below, and send (stop, queue or steer while it works). t is nil on Home.
func (a *app) promptBox(t *Tab, placeholder string) {
	c := ui.Current()
	o, pal := a.o, p()
	id, busy := "", false
	if t != nil {
		id, busy = t.ID, t.Busy
	}
	draft := a.drafts[id]
	take := func() string {
		text := a.composeMessage(id, draft)
		draft = ""
		a.drafts[id] = ""
		return text
	}
	send := func(text string) {
		if text == "" {
			return
		}
		a.send(t, text)
	}
	// The box reaches past the reading column on both sides, and keeps its margin when the window
	// is narrower.
	// A short tile keeps its box to a line, leaving the room to the transcript.
	short := a.building != nil && a.building.height > 0 && a.building.height < 360
	// Key both the outer wrapper and box by conversation id so conditional siblings above
	// (liveActivityBar, status/slots) never shift this node's positional index and drop focus.
	ui.Column().Key("prompt-wrap:"+id).Style(s.Width(s.Fill), s.Padding(0, margin, 0, margin)).Children(func() {
		box := ui.Column().Key("prompt-box:"+id).Style(s.Width(s.Fill), s.MaxWidth(column+2*overhang), s.Radius(14), s.Background(pal.raised), s.BorderWidth(1), s.BorderColor(pal.rule), s.Margin(0, s.AutoMargin, map[bool]float32{true: 8, false: 16}[short]))

		if a.building != nil {
			box.Ref(&a.building.boxAt) // what the explorer floats out of
		}
		box.Children(func() {
			// Typing / opens the palette: the app's commands and the core's, filtered as you type.
			type choice struct {
				name, hint string
				pick       func()
			}
			var choices []choice
			if q, ok := strings.CutPrefix(draft, "/"); ok && !strings.ContainsFunc(draft, unicode.IsSpace) {
				// An Orb's command named as one of the app's (its /mcp, /plugins) runs as the app's: listed once.
				commands := slices.Clone(o.state.Commands)
				for _, cm := range tabCommands(t) {
					if !slices.ContainsFunc(commands, func(x Command) bool { return x.Name == cm.Name }) {
						commands = append(commands, cm)
					}
				}
				for _, pass := range []bool{true, false} {
					for _, cm := range commands {
						if starts := strings.HasPrefix(strings.ToLower(cm.Name), strings.ToLower(q)); starts == pass && (pass || strings.Contains(strings.ToLower(cm.Name), strings.ToLower(q))) {
							choices = append(choices, choice{"/" + cm.Name, cm.Hint, func() {
								if cm.Now {
									draft = ""
									send("/" + cm.Name)
								} else {
									draft = "/" + cm.Name + " "
								}
							}})
						}
					}
				}
			}
			// An @ token asks the Orb what it completes to, as the TUI does: skills, then files.
			word := draft[strings.LastIndexFunc(draft, unicode.IsSpace)+1:]
			at, citing := strings.CutPrefix(word, "@")
			// Each conversation keeps its own: tiles draw several prompt boxes at once, and
			// another's completions name another folder or machine's files.
			if !citing || t == nil {
				delete(a.found, id)
				delete(a.foundFor, id)
			} else if word != a.foundFor[id] {
				a.foundFor[id] = word
				then(o, func(items []Completion, err error) {
					if a.foundFor[id] == word {
						a.found[id] = items
					}
				}, "complete", "tab", t.ID, "text", at)
			}
			if len(choices) == 0 {
				for _, f := range a.found[id] {
					name := f.Label
					if strings.HasPrefix(f.Text, "/skill:") {
						name = "◆ " + name
					}
					choices = append(choices, choice{name, f.Detail, func() {
						// A folder keeps the token open, so completion goes on inside it.
						gap := " "
						if strings.HasSuffix(f.Text, "/") || strings.HasSuffix(f.Text, `/"`) {
							gap = ""
						}
						draft = strings.TrimSuffix(draft, word) + f.Text + gap
					}})
				}
			}
			if len(choices) > 0 {
				ui.ScrollView().Key("prompt-choices").Style(s.Width(s.Fill), s.MaxHeight(220), s.BorderColor(pal.rule.Alpha(0.6)), s.BorderWidth(0, 0, 1, 0), s.Padding(6, 6, 2)).Children(func() {
					for _, ch := range choices {
						row := hover(ui.Row().Key(ch.name).Style(s.Width(s.Fill), s.Padding(6, 10), s.Gap(12), s.Radius(8)), pal.bg).Children(func() {
							ui.Text(ch.name).Style(s.FontWeight(s.Weight(strong)), s.SingleLine(true))
							// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(ch.hint).Style(s.Grow(1), s.Basis(0), s.FontSize(small), s.TextColor(pal.meta), s.SingleLine(true))
						})
						if press(row) {
							ch.pick()
						}
					}
				})
			}
			if atts := a.attachments[id]; len(atts) > 0 {
				ui.Row().Key("prompt-attachments").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center), s.Padding(10, inset, 0)).Children(func() {
					for _, att := range atts {
						att := att
						chip := ui.Row().Key("att:"+att.id).Style(s.Padding(3, 6, 3, 4), s.Gap(6), s.Radius(7), s.Background(pal.recessed), s.BorderWidth(1), s.BorderColor(pal.rule), s.Align(s.Center))
						chip.Children(func() {
							if att.thumb != nil {
								ui.Image(att.thumb).Style(s.Width(24), s.Height(24), s.Radius(4))
							}
							ui.Text(att.name).Style(s.MaxWidth(150), s.FontSize(11.5), s.FontWeight(s.Weight(medium)), s.TextColor(pal.fg), s.SingleLine(true))
							if att.uploading {
								ui.Text("…").Style(s.FontSize(11), s.TextColor(pal.meta), s.SingleLine(true))
							}
							rm := hover(ui.Row().Key("rm").Style(s.Width(16), s.Height(16), s.Radius(4), s.Justify(s.Center), s.Align(s.Center)), pal.hover)
							rm.Children(func() {
								ui.Text("×").Style(s.FontSize(12), s.FontWeight(s.Weight(medium)), s.TextColor(pal.meta), s.SingleLine(true))
							})
							if press(rm.Tooltip("Remove attachment")) {
								a.removeAttachment(id, att.id)
							}
						})
					}
				})
			}
			hint := placeholder
			if hint == "" || hint == "What next?" {
				hint = "Message…"
			}
			if busy {
				hint = "Steer…"
			}
			draftSig := a.strSig("prompt:"+id, &draft)
			pad := s.Padding(11, inset, 4)
			maxLines := 12
			if short {
				pad = s.Padding(8, inset, 2)
				maxLines = 4
			}
			in := ui.TextAreaBase(draftSig).Lines(1, maxLines).Placeholder(hint).OnChange(func() {
				a.drafts[id] = draftSig.Get()
			})
			in.Key("prompt"+id).Style(s.Width(s.Fill), pad, s.FontSize(size), s.LineHeight(1.5), s.PlaceholderColor(pal.meta))
			if ranges := promptTextRanges(draft, *pal); len(ranges) > 0 {
				in.TextRanges(ranges)
			}
			// Enter sends (steers a turn under way, as its button says), Shift+Enter breaks the
			// line; Tab takes the first choice; Shift+Left/Right switches tabs when the draft is empty.
			in.OnTextKey(func(k ui.TextKey) bool {
				switch {
				case k.Key == ui.KeyUp && k.Mods == 0 && k.Text() == "" && t != nil:
					rows := o.rows[t.ID]
					for i := len(rows) - 1; i >= 0; i-- {
						if rows[i].Kind == "you" && rows[i].EntryID != "" {
							a.startEditMessage(t.ID, rows[i].EntryID, rows[i].Text)
							return true
						}
					}
					return false
				case k.Mods == ui.Shift && (k.Key == ui.KeyLeft || k.Key == ui.KeyRight) && k.Text() == "":
					if k.Key == ui.KeyLeft {
						a.move(-1)
					} else {
						a.move(1)
					}
					return true
				case k.Key == ui.KeyEnter && k.Mods == 0:
					text := a.composeMessage(id, k.Text())
					k.SetText("")
					a.drafts[id] = ""
					if busy && text != "" {
						o.send("steer", "tab", id, "text", text)
					} else {
						send(text)
					}
					return true
				case k.Key == ui.KeyTab && k.Mods == 0 && len(choices) > 0:
					draft = k.Text()
					choices[0].pick()
					k.SetText(draft)
					a.drafts[id] = draft
					return true
				}
				return false
			})
			// Files dropped on the box (fallback for pane-wide drop) and clipboard images pasted
			// into it become visual attachment chips, cited with @ on send.
			machine := a.target[0]
			if t != nil {
				machine = t.Peer
			}
			in.OnPaste(func(string) bool {
				data := c.Clipboard().Data(transfer.PNG, transfer.Format("image/jpeg"))
				if raw, err := data.Read(transfer.PNG); err == nil && len(raw) > 0 {
					name := fmt.Sprintf("orb-paste-%d.png", time.Now().UnixNano())
					a.attachImageData(id, machine, name, raw)
					return true
				}
				if raw, err := data.Read(transfer.Format("image/jpeg")); err == nil && len(raw) > 0 {
					name := fmt.Sprintf("orb-paste-%d.jpg", time.Now().UnixNano())
					a.attachImageData(id, machine, name, raw)
					return true
				}
				return false
			})
			in.OnFileDrop(func(files []string) {
				for _, f := range files {
					a.attachFile(id, machine, f)
				}
			})
			if a.building == a.active {
				in.Ref(&a.promptEl)
			}
			if (a.focus != a.focused || a.keepPromptFocus) && a.building == a.active {
				a.focused = a.focus
				a.keepPromptFocus = false
				in.Focus(ui.FocusOptions{PreventScroll: true})
				in.AutoFocus(ui.FocusOptions{PreventScroll: true})
			}
			if a.typed != "" && a.building == a.active {
				n := len(draft)
				in.ReplaceText(n, n, a.typed)
				draft += a.typed
				a.drafts[id] = draft
				a.typed = ""
			}
			// Below the text, on one line: where it runs and its model, as quiet controls that open out of
			// themselves, and at right the one action, round, filled when there is something to send.
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, 10, 10, inset-9), s.Gap(2)).Children(func() {
				peer, name, full := cmp.Or(a.target[0], o.state.Self), device, "Where it runs"
				if t != nil {
					peer = t.Peer
				}
				if m := o.machine(peer); t == nil && m != nil && !m.Self {
					name = m.Name
				}
				if t == nil && a.target[1] != "" { // the folder Home starts in, and where if not here
					name, full = strings.Join(nonEmpty(path.Base(a.target[1]), map[bool]string{true: name}[name != device]), " · "), tidy(a.target[1])
				}
				wh := control(func() {
					where(o.hue(peer), false, false, pal.fg)
					if t != nil && t.Remote {
						name = t.Where
					}
					// A narrow tile leaves the model the room: its square says where.
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if !a.narrow {
						// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(name).Style(s.FontSize(small), s.FontWeight(s.Weight(medium)), s.TextColor(pal.mute), s.SingleLine(true), s.MaxWidth(150))
					}
					if t == nil {
						caretDown()
					}
				}).Ref(&a.building.whereAt)
				if t == nil {
					if press(wh.Tooltip(full)) {
						a.activate(a.building)
						a.chooseWhere()
					}
				} else {
					wh.Tooltip(cmp.Or(tidy(t.CWD), t.Where))
				}
				model := control(func() {
					name, on := "model", t
					if on == nil {
						on = a.nextOn(peer) // the machine Home starts on
					}
					if on != nil {
						_, id, _ := strings.Cut(on.Model, "/")
						name = cmp.Or(id, on.Model, name)
						if on.Model == "" && len(on.Models) == 0 && on.Loaded {
							name = "connect a provider"
						}
					}
					// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(name).Style(s.FontSize(small), s.FontWeight(s.Weight(medium)), s.TextColor(pal.mute), s.SingleLine(true), s.Shrink(1))
					// Reasoning as a small meter: one bar per level the model takes, lit up to the current one.
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if on != nil && len(on.Levels) > 1 { // one level is no choice: no meter
						now := -1
						for i, l := range on.Levels {
							if l == on.Thinking {
								now = i
							}
						}
						ui.Row().Style(s.Gap(2), s.Align(s.End), s.MarginStart(2)).Children(func() {
							for i, l := range on.Levels {
								ink := pal.rule
								if i <= now && l != "off" {
									ink = pal.mute
								}
								ui.Box().Key(l).Style(s.Width(2), s.Height(float32(4+2*i)), s.Radius(1), s.Background(ink))
							}
						})
					}
					caretDown()
				}).Style(s.Shrink(1)).Ref(&a.building.modelAt)
				if press(model.Tooltip("Model and reasoning  " + map[bool]string{true: "⌃M", false: "Ctrl+M"}[runtime.GOOS == "darwin"])) {
					a.activate(a.building)
					a.chooseModel(t, false)
				}
				ui.Spacer()
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if t != nil && t.Context > 0 {
					ink := pal.meta
					if t.Context >= 0.80 {
						ink = rupture
					}
					tip := "Context window in use · click for details"
					if t.Tokens > 0 && t.ContextWindow > 0 {
						tip = fmt.Sprintf("%s / %s tokens", formatTokens(t.Tokens), formatTokens(t.ContextWindow))
						if t.Cost > 0 {
							tip += fmt.Sprintf(" · $%.2f", t.Cost)
						}
					}
					ctxRow := ui.Row().Style(s.Padding(2, 4), s.Radius(soft), s.NoShrink(true), s.Align(s.Center)).Children(func() {
						// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Textf("%.0f%%", t.Context*100).Style(s.FontSize(11), s.TextColor(ink), s.SingleLine(true))
					})
					if press(ctxRow.Tooltip(tip)) {
						a.contextInfo(t)
					}
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if t != nil && t.Usage != nil && len(t.Usage.Windows) > 0 {
					w := slices.MinFunc(t.Usage.Windows, func(x, y Window) int { return cmp.Compare(x.Left, y.Left) })
					ink := pal.meta
					if w.Left < 15 {
						ink = rupture
					} else if w.Left <= 35 {
						ink = pal.mute
					}
					left := fmt.Sprintf("%s %.0f%%", w.Name, w.Left)
					limit := ui.Row().Style(s.Padding(2, 4), s.Radius(soft), s.NoShrink(true), s.Align(s.Center)).Children(func() {
						// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(left).Style(s.FontSize(11), s.TextColor(ink), s.SingleLine(true))
					})
					if press(limit.Tooltip("Plan window remaining · click for details")) {
						a.usage(t)
					}
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if t != nil {
					term := ui.Row().Style(s.Padding(2, 6), s.Radius(soft), s.NoShrink(true), s.Align(s.Center)).Children(func() {
						feather(icTerminal, 13, pal.mute)
					}).Tooltip("Terminal · " + keys("J"))
					if a.hasTerminal(t.ID) {
						term.Style(s.Background(pal.raised))
					}
					if press(term) {
						a.terminalOf(t.ID)
					}
				}
				empty := strings.TrimSpace(draft) == "" && len(a.readyAttachments(id)) == 0
				// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				switch {
				case busy && empty:
					if press(round("■", signalInk(rupture), pal.bg).Tooltip("Stop  " + keys("."))) {
						o.send("abort", "tab", id)
					}
				case busy:
					if press(control(func() {
						// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text("queue").Style(s.FontSize(small), s.FontWeight(s.Weight(medium)), s.TextColor(pal.mute))
					}).Tooltip("Send after this turn")) {
						send(take())
					}
					if press(round("↑", pal.fg, pal.bg).Tooltip("Steer this turn  ⏎")) {
						if text := take(); text != "" {
							o.send("steer", "tab", id, "text", text)
						}
					}
				default:
					ink := pal.fg
					if empty {
						ink = pal.rule
					}
					// Nothing to send, nothing to press.
					if e := round("↑", ink, pal.bg).Tooltip("Send  ⏎ · new line  ⇧⏎"); !empty && press(e) {
						send(take())
					}
				}
			})
		})
	})
	a.drafts[id] = draft
}

func tabCommands(t *Tab) []Command {
	if t == nil {
		return nil
	}
	return t.Commands
}

// quotePath cites a path the way the TUI does: quoted when it holds a space.
func quotePath(p string) string {
	if strings.ContainsFunc(p, unicode.IsSpace) {
		return `"` + p + `"`
	}
	return p
}

// The box reaches past the reading column by overhang a side, and sets its text at inset, so the
// text lines up with the column's and the controls' marks with the text.
const overhang, inset = 8, overhang + margin

// control is a quiet button in the prompt box: its content on no ground until the pointer is over it.
func control(body func()) ui.Element {
	return hover(ui.Row().Style(s.Height(30), s.Padding(0, 9), s.Gap(7), s.Radius(8)), p().bg).Children(body)
}

// round is the prompt box's one action: a filled circle with its painted mark.
func round(mark string, fill, ink s.Color) ui.Element {
	return ui.Row().Style(s.Width(30), s.Height(30), s.Radius(15), s.Background(fill), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(16), s.Height(16)).Draw(func(pt *ui.Painter, r ui.Rect) {
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			switch mark {
			case "■":
				pt.Fill(ui.Rect{X: cx - 5.25, Y: cy - 5.25, W: 10.5, H: 10.5}, ink, 2.2)
			case "↑":
				pt.Line(cx, cy+5, cx, cy-4.5, 2.2, ink)
				pt.StrokePolyline([][2]float32{
					{cx - 4.5, cy - 0.5},
					{cx, cy - 5},
					{cx + 4.5, cy - 0.5},
				}, 2.2, ink)
			}
		})
	})
}

// caretDown says a control opens a list.
func caretDown() {
	ink := p().meta
	ui.Box().Style(s.Width(10), s.Height(10)).Draw(func(pt *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		pt.StrokePolyline([][2]float32{
			{cx - 3.2, cy - 1.4},
			{cx, cy + 1.8},
			{cx + 3.2, cy - 1.4},
		}, 1.4, ink)
	})
}

// isImageFile reports whether name has a common image extension that can be thumbnailed.
func isImageFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	}
	return false
}

// attachFile adds a dropped local file as a pending attachment chip and starts attaching it to machine.
func (a *app) attachFile(tabID, machine, localPath string) {
	a.attachSeq++
	aid := fmt.Sprintf("att-%d", a.attachSeq)
	if a.attachments == nil {
		a.attachments = map[string][]pendingAttachment{}
	}
	name := filepath.Base(localPath)
	a.attachments[tabID] = append(a.attachments[tabID], pendingAttachment{
		id:        aid,
		name:      name,
		uploading: true,
	})
	if isImageFile(localPath) {
		go func() {
			raw, err := os.ReadFile(localPath)
			if err != nil {
				return
			}
			bmp, err := ui.DecodeBitmapScaled(raw, 56)
			if err != nil || bmp == nil {
				return
			}
			if a.o != nil && a.o.win != nil {
				a.o.win.Update(func() { a.setAttachmentThumb(tabID, aid, bmp) })
			}
		}()
	}
	then(a.o, func(r struct{ Path string }, err error) {
		if err != nil {
			a.removeAttachment(tabID, aid)
			a.say(err.Error())
			return
		}
		a.finishAttachment(tabID, aid, r.Path)
	}, "attach", "machine", machine, "path", localPath)
}

// attachImageData adds pasted clipboard image bytes as a pending attachment chip.
// For local self it writes a temp file; for remote peers it streams inline data + name.
func (a *app) attachImageData(tabID, machine, name string, data []byte) {
	a.attachSeq++
	aid := fmt.Sprintf("att-%d", a.attachSeq)
	if a.attachments == nil {
		a.attachments = map[string][]pendingAttachment{}
	}
	a.attachments[tabID] = append(a.attachments[tabID], pendingAttachment{
		id:        aid,
		name:      name,
		uploading: true,
	})
	go func(raw []byte) {
		bmp, err := ui.DecodeBitmapScaled(raw, 56)
		if err != nil || bmp == nil {
			return
		}
		if a.o != nil && a.o.win != nil {
			a.o.win.Update(func() { a.setAttachmentThumb(tabID, aid, bmp) })
		}
	}(data)
	isLocal := machine == "" || (a.o != nil && machine == a.o.state.Self)
	if isLocal {
		tmpPath := filepath.Join(os.TempDir(), name)
		if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
			a.removeAttachment(tabID, aid)
			a.say(err.Error())
			return
		}
		then(a.o, func(r struct{ Path string }, err error) {
			if err != nil {
				a.removeAttachment(tabID, aid)
				a.say(err.Error())
				return
			}
			a.finishAttachment(tabID, aid, r.Path)
		}, "attach", "machine", machine, "path", tmpPath)
		return
	}
	then(a.o, func(r struct{ Path string }, err error) {
		if err != nil {
			a.removeAttachment(tabID, aid)
			a.say(err.Error())
			return
		}
		a.finishAttachment(tabID, aid, r.Path)
	}, "attach", "machine", machine, "name", name, "data", data)
}

func (a *app) setAttachmentThumb(tabID, aid string, bmp *ui.Bitmap) {
	atts := a.attachments[tabID]
	for i := range atts {
		if atts[i].id == aid {
			atts[i].thumb = bmp
			return
		}
	}
}

func (a *app) finishAttachment(tabID, aid, resolvedPath string) {
	atts := a.attachments[tabID]
	for i := range atts {
		if atts[i].id == aid {
			atts[i].path = resolvedPath
			atts[i].uploading = false
			return
		}
	}
}

func (a *app) removeAttachment(tabID, aid string) {
	atts := a.attachments[tabID]
	for i := range atts {
		if atts[i].id == aid {
			atts = slices.Delete(atts, i, i+1)
			if len(atts) == 0 {
				delete(a.attachments, tabID)
			} else {
				a.attachments[tabID] = atts
			}
			return
		}
	}
}

func (a *app) readyAttachments(tabID string) []pendingAttachment {
	var out []pendingAttachment
	for _, att := range a.attachments[tabID] {
		if !att.uploading && att.path != "" {
			out = append(out, att)
		}
	}
	return out
}

// composeMessage prepends all ready attachment @citations to text and clears those ready chips.
func (a *app) composeMessage(tabID, text string) string {
	text = strings.TrimSpace(text)
	atts := a.attachments[tabID]
	var cites []string
	var kept []pendingAttachment
	for _, att := range atts {
		if !att.uploading && att.path != "" {
			cites = append(cites, "@"+quotePath(att.path))
		} else {
			kept = append(kept, att)
		}
	}
	if len(kept) == 0 {
		delete(a.attachments, tabID)
	} else {
		a.attachments[tabID] = kept
	}
	prefix := strings.Join(cites, " ")
	switch {
	case prefix != "" && text != "":
		return prefix + " " + text
	case prefix != "":
		return prefix
	default:
		return text
	}
}

// handleDroppedFiles attaches any files dropped onto pane to tabID/machine.
func (a *app) handleDroppedFiles(pane ui.Element, tabID, machine string) {
	pane.OnFileDrop(func(files []string) {
		for _, f := range files {
			a.attachFile(tabID, machine, f)
		}
		a.bump()
	})
}

// dropOverlay paints a tactile Teenage Engineering drop-zone overlay when files are dragged over pane.
func (a *app) dropOverlay(pane ui.Element) {
	// File drag-over visual feedback is handled via OnFileDragOver if needed.
}

func drawDashedRect(pt *ui.Painter, r ui.Rect, stroke, dash, gap float32, ink s.Color) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	step := dash + gap
	for x := r.X; x < r.X+r.W; x += step {
		x2 := min(x+dash, r.X+r.W)
		pt.Line(x, r.Y, x2, r.Y, stroke, ink)
		pt.Line(x, r.Y+r.H, x2, r.Y+r.H, stroke, ink)
	}
	for y := r.Y; y < r.Y+r.H; y += step {
		y2 := min(y+dash, r.Y+r.H)
		pt.Line(r.X, y, r.X, y2, stroke, ink)
		pt.Line(r.X+r.W, y, r.X+r.W, y2, stroke, ink)
	}
}
