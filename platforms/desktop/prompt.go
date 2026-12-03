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
func (a *app) promptBox(c *ui.Context, t *Tab, placeholder string) {
	o, pal := a.o, p(c)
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
		if ls := a.lists[id]; ls != nil {
			ls.ScrollToEnd()
		}
		a.send(t, text)
	}
	// The box reaches past the reading column on both sides, and keeps its margin when the window
	// is narrower.
	// A short tile keeps its box to a line, leaving the room to the transcript.
	short := a.building != nil && a.building.height > 0 && a.building.height < 360
	// Key both the outer wrapper and box by conversation id so conditional siblings above
	// (liveActivityBar, status/slots) never shift this node's positional index and drop focus.
	ui.Column(c.Key("prompt-wrap:" + id)).FillWidth().PaddingX(margin).Children(func() {
		box := ui.Column(c.Key("prompt-box:"+id)).FillWidth().MaxWidth(column+2*overhang).Margin(0, ui.Auto, map[bool]float32{true: 8, false: 16}[short]).Radius(14).Background(pal.raised).
			Border(1, pal.rule)
		if a.building != nil {
			box.Bind(&a.building.boxAt) // what the explorer floats out of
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
				ui.Scroll(c.Key("prompt-choices")).FillWidth().MaxHeight(220).Padding(6, 6, 2).BorderWidth(0, 0, 1, 0).BorderColor(pal.rule.Alpha(0.6)).Children(func() {
					for _, ch := range choices {
						row := hover(ui.Row(c.Key(ch.name)).FillWidth().Padding(6, 10).Gap(12).Radius(8), pal.bg).Children(func() {
							ui.Text(c, ch.name).FontWeight(strong).SingleLine()
							ui.Text(c, ch.hint).Grow(1).Basis(0).FontSize(small).TextColor(pal.meta).SingleLine()
						})
						if press(row) {
							ch.pick()
						}
					}
				})
			}
			if atts := a.attachments[id]; len(atts) > 0 {
				ui.Row(c.Key("prompt-attachments")).FillWidth().Wrap().Padding(10, inset, 0).Gap(6).AlignItems(ui.Center).Children(func() {
					for _, att := range atts {
						att := att
						chip := ui.Row(c.Key("att:"+att.id)).Padding(3, 6, 3, 4).Gap(6).Radius(7).
							Background(pal.recessed).Border(1, pal.rule).AlignItems(ui.Center)
						chip.Children(func() {
							if att.thumb != nil {
								ui.Image(c, att.thumb).Size(24, 24).Radius(4)
							}
							ui.Text(c, att.name).MaxWidth(150).FontSize(11.5).FontWeight(medium).TextColor(pal.fg).SingleLine()
							if att.uploading {
								ui.Text(c, "…").FontSize(11).TextColor(pal.meta).SingleLine()
							}
							rm := hover(ui.Row(c.Key("rm")).Size(16, 16).Radius(4).Justify(ui.Center).AlignItems(ui.Center), pal.hover)
							rm.Children(func() {
								ui.Text(c, "×").FontSize(12).FontWeight(medium).TextColor(pal.meta).SingleLine()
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
			in := ui.TextAreaBase(c.Key("prompt"+id), &draft).Lines(1, 12).FillWidth().Padding(11, inset, 4)
			if short {
				in.Lines(1, 4).Padding(8, inset, 2)
			}
			in = in.FontSize(size).LineHeight(1.5).
				Placeholder(hint).PlaceholderColor(pal.meta)
			if ranges := promptTextRanges(draft, *pal); len(ranges) > 0 {
				in.TextRanges(ranges...)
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
				data := c.Services().ReadClipboardData(transfer.PNG, transfer.Format("image/jpeg"))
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
			for _, f := range in.DroppedFiles() {
				a.attachFile(id, machine, f)
			}
			if a.focus != a.focused && a.building == a.active {
				a.focused = a.focus
				in.Focus()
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
			ui.Row(c).FillWidth().Padding(0, 10, 10, inset-9).Gap(2).Children(func() {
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
				wh := control(c, func() {
					where(c, o.hue(peer), false, false, pal.fg)
					if t != nil && t.Remote {
						name = t.Where
					}
					// A narrow tile leaves the model the room: its square says where.
					if !a.narrow {
						ui.Text(c, name).FontSize(small).FontWeight(medium).TextColor(pal.mute).SingleLine().MaxWidth(150)
					}
					if t == nil {
						caretDown(c)
					}
				}).Bind(&a.building.whereAt)
				if t == nil {
					if press(wh.Tooltip(full)) {
						a.activate(a.building)
						a.chooseWhere()
					}
				} else {
					wh.Tooltip(cmp.Or(tidy(t.CWD), t.Where))
				}
				model := control(c, func() {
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
					ui.Text(c, name).FontSize(small).FontWeight(medium).TextColor(pal.mute).SingleLine().Shrink(1)
					// Reasoning as a small meter: one bar per level the model takes, lit up to the current one.
					if on != nil && len(on.Levels) > 1 { // one level is no choice: no meter
						now := -1
						for i, l := range on.Levels {
							if l == on.Thinking {
								now = i
							}
						}
						ui.Row(c).Gap(2).AlignItems(ui.End).MarginStart(2).Children(func() {
							for i, l := range on.Levels {
								ink := pal.rule
								if i <= now && l != "off" {
									ink = pal.mute
								}
								ui.Box(c.Key(l)).Size(2, float32(4+2*i)).Radius(1).Background(ink)
							}
						})
					}
					caretDown(c)
				}).Shrink(1).Bind(&a.building.modelAt)
				if press(model.Tooltip("Model and reasoning  " + map[bool]string{true: "⌃M", false: "Ctrl+M"}[runtime.GOOS == "darwin"])) {
					a.activate(a.building)
					a.chooseModel(t, false)
				}
				ui.Spacer(c)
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
					ctxRow := ui.Row(c).Padding(2, 4).Radius(soft).Shrink(0).AlignItems(ui.Center).Children(func() {
						ui.Textf(c, "%.0f%%", t.Context*100).FontSize(11).TextColor(ink).SingleLine()
					})
					if press(ctxRow.Tooltip(tip)) {
						a.contextInfo(t)
					}
				}
				if t != nil && t.Usage != nil && len(t.Usage.Windows) > 0 {
					w := slices.MinFunc(t.Usage.Windows, func(x, y Window) int { return cmp.Compare(x.Left, y.Left) })
					ink := pal.meta
					if w.Left < 15 {
						ink = rupture
					} else if w.Left <= 35 {
						ink = pal.mute
					}
					left := fmt.Sprintf("%s %.0f%%", w.Name, w.Left)
					limit := ui.Row(c).Padding(2, 4).Radius(soft).Shrink(0).AlignItems(ui.Center).Children(func() {
						ui.Text(c, left).FontSize(11).TextColor(ink).SingleLine()
					})
					if press(limit.Tooltip("Plan window remaining · click for details")) {
						a.usage(t)
					}
				}
				if t != nil {
					term := ui.Row(c).Padding(2, 6).Radius(soft).Shrink(0).AlignItems(ui.Center).Children(func() {
						feather(c, icTerminal, 13, pal.mute)
					}).Tooltip("Terminal · " + keys("J"))
					if a.hasTerminal(t.ID) {
						term.Background(pal.raised)
					}
					if press(term) {
						a.terminalOf(t.ID)
					}
				}
				empty := strings.TrimSpace(draft) == "" && len(a.readyAttachments(id)) == 0
				switch {
				case busy && empty:
					if press(round(c, "■", rupture, pal.bg).Tooltip("Stop  " + keys("."))) {
						o.send("abort", "tab", id)
					}
				case busy:
					if press(control(c, func() { ui.Text(c, "queue").FontSize(small).FontWeight(medium).TextColor(pal.mute) }).Tooltip("Send after this turn")) {
						send(take())
					}
					if press(round(c, "↑", pal.fg, pal.bg).Tooltip("Steer this turn  ⏎")) {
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
					if e := round(c, "↑", ink, pal.bg).Tooltip("Send  ⏎ · new line  ⇧⏎"); !empty && press(e) {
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
func control(c *ui.Context, body func()) ui.Element {
	return hover(ui.Row(c).Height(30).Padding(0, 9).Gap(7).Radius(8), p(c).bg).Children(body)
}

// round is the prompt box's one action: a filled circle with its painted mark.
func round(c *ui.Context, mark string, fill, ink ui.Color) ui.Element {
	return ui.Row(c).Size(30, 30).Radius(15).Background(fill).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(16, 16).Draw(func(pt *ui.Painter, r ui.Rect) {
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
func caretDown(c *ui.Context) {
	ink := p(c).meta
	ui.Box(c).Size(10, 10).Draw(func(pt *ui.Painter, r ui.Rect) {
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
	for _, f := range pane.DroppedFiles() {
		a.attachFile(tabID, machine, f)
	}
}

// dropOverlay paints a tactile Teenage Engineering drop-zone overlay when files are dragged over pane.
func (a *app) dropOverlay(c *ui.Context, pane ui.Element) {
	if !pane.FileDragOver() {
		return
	}
	pal := p(c)
	pane.DrawOver(func(pt *ui.Painter, r ui.Rect) {
		pt.Fill(r, pal.bg.Alpha(0.72), 0)
		insetRect := ui.Rect{X: r.X + 16, Y: r.Y + 16, W: max(0, r.W-32), H: max(0, r.H-32)}
		drawDashedRect(pt, insetRect, 1.5, 8, 6, pal.fg.Alpha(0.65))
	})
	ui.Row(c).Attach(ui.AnchorCenter, ui.AnchorCenter).Padding(10, 18).Radius(8).
		Background(pal.raised).Border(1, pal.fg).Children(func() {
		ui.Text(c, "Drop files or images").FontSize(13).FontWeight(medium).TextColor(pal.fg).SingleLine()
	})
}

func drawDashedRect(pt *ui.Painter, r ui.Rect, stroke, dash, gap float32, ink ui.Color) {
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
