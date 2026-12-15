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
func (a *app) promptBox(t *Tab) {
	c := ui.Current()
	o, pal := a.o, p()
	id := ""
	if t != nil {
		id = t.ID
	}
	tilePtr := a.building
	isNeighbor := a.carouselNeighbor
	var draftSig *ui.Signal[string]
	var origin *tile
	if t == nil && tilePtr != nil && tilePtr != a.homeTile && (!a.home || isNeighbor) {
		origin = tilePtr
		if tilePtr.draft == nil {
			tilePtr.draft = ui.NewSignal("")
		}
		draftSig = tilePtr.draft
	} else {
		draft := a.drafts[id]
		draftSig = a.strSig("prompt:"+id, &draft)
	}
	setDraft := func(text string) {
		draftSig.Set(text)
		if origin == nil {
			a.drafts[id] = text
		}
	}
	take := func() string {
		if origin != nil && origin.starting != "" {
			return ""
		}
		text := a.composeMessage(id, draftSig.Peek())
		setDraft("")
		return text
	}
	send := func(text string) {
		if text == "" {
			return
		}
		cur := t
		if id != "" {
			if live := o.tab(id); live != nil {
				cur = live
			}
		}
		a.sendFrom(cur, origin, text)
	}
	// The box reaches past the reading column on both sides, and keeps its margin when the window
	// is narrower.
	// A short tile keeps its box to a line, leaving the room to the transcript.
	short := tilePtr != nil && tilePtr.height > 0 && tilePtr.height < 360
	// Key both the outer wrapper and box by conversation id so conditional siblings above
	// (liveActivityBar, status/slots) never shift this node's positional index and drop focus.
	ui.Column().Key("prompt-wrap:"+id).Style(s.Width(s.Fill), s.Padding(0, margin, 0, margin)).Children(func() {
		box := ui.Column().Key("prompt-box:"+id).Style(s.Width(s.Fill), s.MaxWidth(column+2*overhang), s.Radius(5), s.Background(pal.raised), s.BorderWidth(1), s.BorderColor(pal.rule), s.Margin(0, s.AutoMargin, map[bool]float32{true: 8, false: 16}[short]))

		if tilePtr != nil {
			box.Ref(&tilePtr.boxAt) // what the explorer floats out of
		}
		box.Children(func() {
			type choice struct {
				name, hint string
				pick       func()
			}
			var cancelCompletion func()
			computeChoices := func(curDraft string, curTab *Tab) []choice {
				var choices []choice
				if q, ok := strings.CutPrefix(curDraft, "/"); ok && !strings.ContainsFunc(curDraft, unicode.IsSpace) {
					commands := slices.Clone(o.state.Commands)
					for _, cm := range tabCommands(curTab) {
						if !slices.ContainsFunc(commands, func(x Command) bool { return x.Name == cm.Name }) {
							commands = append(commands, cm)
						}
					}
					for _, pass := range []bool{true, false} {
						for _, cm := range commands {
							if starts := strings.HasPrefix(strings.ToLower(cm.Name), strings.ToLower(q)); starts == pass && (pass || strings.Contains(strings.ToLower(cm.Name), strings.ToLower(q))) {
								cm := cm
								choices = append(choices, choice{"/" + cm.Name, cm.Hint, func() {
									if cm.Now {
										setDraft("")
										send("/" + cm.Name)
									} else {
										next := "/" + cm.Name + " "
										setDraft(next)
									}
								}})
							}
						}
					}
				}
				word := curDraft[strings.LastIndexFunc(curDraft, unicode.IsSpace)+1:]
				at, citing := strings.CutPrefix(word, "@")
				if !citing || curTab == nil {
					delete(a.found, id)
					delete(a.foundFor, id)
				} else if word != a.foundFor[id] {
					delete(a.found, id)
					a.foundFor[id] = word
					if cancelCompletion != nil {
						cancelCompletion()
					}
					cancelCompletion = c.After(100*time.Millisecond, func() {
						if a.foundFor[id] != word || o.tab(id) == nil {
							return
						}
						then(o, func(items []Completion, err error) {
							if a.foundFor[id] == word {
								a.found[id] = items
							}
						}, "complete", "tab", id, "text", at)
					})
				}
				if len(choices) == 0 {
					for _, f := range a.found[id] {
						f := f
						name := f.Label
						if strings.HasPrefix(f.Text, "/skill:") {
							name = "◆ " + name
						}
						choices = append(choices, choice{name, f.Detail, func() {
							gap := " "
							if strings.HasSuffix(f.Text, "/") || strings.HasSuffix(f.Text, `/"`) {
								gap = ""
							}
							next := strings.TrimSuffix(curDraft, word) + f.Text + gap
							setDraft(next)
						}})
					}
				}
				return choices
			}

			// Completions & attachment chips update in their own isolated scope ABOVE the TextArea
			// so typing or attaching files NEVER unmounts the TextArea or moves the caret!
			choicePick := 0
			choiceKB := newKBList(&choicePick, true)
			choiceDismissed := ""
			choiceScroll := a.scrollFor("prompt-choices:" + id)

			ui.DynamicOn(func() string {
				curDraft := draftSig.Get()
				rev := a.bothRev()
				hasSlashOrAt := strings.HasPrefix(curDraft, "/") || strings.Contains(curDraft, "@")
				attCount := len(a.attachments[id])
				if !hasSlashOrAt && attCount == 0 {
					return "empty"
				}
				return fmt.Sprintf("%d:%d:%s:%s", rev, attCount, curDraft, choiceDismissed)
			}, func(string) {
				prevBuilding, prevNeighbor := a.building, a.carouselNeighbor
				a.building, a.carouselNeighbor = tilePtr, isNeighbor
				restoreScope := beginClickScope(c, "prompt-top:"+id)
				defer func() {
					restoreScope()
					a.building, a.carouselNeighbor = prevBuilding, prevNeighbor
				}()
				curTab := t
				if id != "" {
					curTab = o.tab(id)
				}
				curDraft := draftSig.Peek()
				var choices []choice
				if curDraft != choiceDismissed {
					choices = computeChoices(curDraft, curTab)
				} else {
					delete(a.found, id)
					delete(a.foundFor, id)
				}
				choiceKB.resetRows()
				choiceKB.clamp(len(choices))
				if len(choices) > 0 {
					ui.ScrollView().Key("prompt-choices").TrackScroll(choiceScroll).OnPointerMove(choiceKB.onPointerMove).Style(s.Width(s.Fill), s.MaxHeight(220), s.Overflow(s.Scroll), s.BorderColor(pal.rule.Alpha(0.6)), s.BorderWidth(0, 0, 1, 0), s.Padding(6, 6, 2)).Children(func() {
						for ci, ch := range choices {
							ci, ch := ci, ch
							row := ui.Row().Key(ch.name).Style(s.Width(s.Fill), s.Padding(6, 10), s.Gap(12), s.Radius(8)).Children(func() {
								ui.Text(ch.name).Style(s.FontWeight(s.Weight(strong)), s.SingleLine(true))
								ui.Text(ch.hint).Style(s.Grow(1), s.Basis(0), s.FontSize(small), s.TextColor(pal.meta), s.SingleLine(true))
							})
							choiceKB.bindRow(ci, row, pal.bg)
							onPress(row, func() {
								ch.pick()
								a.bump()
							})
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
			})

			hint := func() string {
				_ = a.bothRev()
				if t == nil {
					return a.homePlaceholder()
				}
				if current := o.tab(id); current != nil && current.Busy {
					return "Steer…"
				}
				return "Message…"
			}
			pad := s.Padding(11, inset, 4)
			maxLines := 12
			if short {
				pad = s.Padding(8, inset, 2)
				maxLines = 4
			}
			in := ui.TextAreaBase(draftSig).Lines(1, maxLines).Placeholder(hint).OnChange(func() {
				setDraft(draftSig.Peek())
				choicePick = 0
				choiceKB.lockPointer()
				choiceKB.set(0)
				choiceDismissed = ""
			})
			in.Key("prompt"+id).Style(s.Width(s.Fill), pad, s.FontSize(size), s.LineHeight(1.5), s.PlaceholderColor(pal.meta))
			in.TextRanges(func() []ui.TextRange {
				return promptTextRanges(draftSig.Get(), *pal)
			})
			// Enter sends (steers a turn under way, as its button says), Shift+Enter breaks the
			// line; Tab takes the first choice; Shift+Left/Right switches tabs when the draft is empty.
			in.OnTextKey(func(k ui.TextKey) bool {
				if !(k.Mods == ui.Ctrl && k.Key == ui.KeyP) && a.searchKey(k) {
					return true
				}
				curTab := t
				if id != "" {
					curTab = o.tab(id)
				}
				curBusy := curTab != nil && curTab.Busy
				curText := k.Text()
				var activeChoices []choice
				if curText != choiceDismissed {
					activeChoices = computeChoices(curText, curTab)
				}
				switch {
				case len(activeChoices) > 0 && ((k.Key == ui.KeyDown && k.Mods == 0) || (k.Key == ui.KeyN && k.Mods == ui.Ctrl)):
					choiceKB.move(1, len(activeChoices))
					return true
				case len(activeChoices) > 0 && ((k.Key == ui.KeyUp && k.Mods == 0) || (k.Key == ui.KeyP && k.Mods == ui.Ctrl)):
					choiceKB.move(-1, len(activeChoices))
					return true
				case k.Mods == ui.Ctrl && k.Key == ui.KeyP:
					return a.searchKey(k)
				case len(activeChoices) > 0 && k.Key == ui.KeyEscape && k.Mods == 0:
					choiceDismissed = curText
					a.bump()
					return true
				case len(activeChoices) > 0 && k.Key == ui.KeyTab && k.Mods == 0:
					activeChoices[clampIndex(choicePick, len(activeChoices))].pick()
					k.SetText(draftSig.Peek())
					a.bump()
					return true
				case k.Key == ui.KeyUp && k.Mods == 0 && curText == "" && curTab != nil:
					rows := o.rows[curTab.ID]
					for i := len(rows) - 1; i >= 0; i-- {
						if rows[i].Kind == "you" && rows[i].EntryID != "" {
							a.startEditMessage(curTab.ID, rows[i].EntryID, rows[i].Text)
							a.bump()
							return true
						}
					}
					return false
				case k.Mods == ui.Shift && (k.Key == ui.KeyLeft || k.Key == ui.KeyRight) && curText == "":
					if k.Key == ui.KeyLeft {
						a.move(-1)
					} else {
						a.move(1)
					}
					a.bump()
					return true
				case a.isSidebar() && k.Mods == ui.Shift && (k.Key == ui.KeyUp || k.Key == ui.KeyDown) && curText == "":
					if k.Key == ui.KeyUp {
						a.move(-1)
					} else {
						a.move(1)
					}
					a.bump()
					return true
				case k.Key == ui.KeyEnter && k.Mods == 0:
					if origin != nil && origin.starting != "" {
						return true
					}
					if len(activeChoices) > 0 {
						picked := activeChoices[clampIndex(choicePick, len(activeChoices))]
						picked.pick()
						k.SetText(draftSig.Peek())
						a.bump()
						return true
					}
					text := a.composeMessage(id, curText)
					k.SetText("")
					setDraft("")
					if curBusy && text != "" {
						o.send("steer", "tab", id, "text", text)
					} else {
						send(text)
					}
					return true
				}
				return false
			})
			// Files dropped on the box (fallback for pane-wide drop) and clipboard images pasted
			// into it become visual attachment chips, cited with @ on send.
			in.OnPaste(func(string) bool {
				machine := a.promptMachine(t)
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
			a.handleDroppedFiles(in.Element, t)
			isCenteredPrompt := func() bool {
				if a.home {
					return tilePtr == a.homeTile || tilePtr == a.active
				}
				return tilePtr != a.homeTile && tilePtr == a.active
			}
			in.IgnoreInput(func() bool {
				_ = a.bothRev()
				if a.carouselActiveWS != nil {
					_ = a.carouselActiveWS.Get()
				}
				return !isCenteredPrompt()
			})
			if isCenteredPrompt() {
				in.Ref(&a.promptEl)
			}
			applyFocus := func() {
				if !isCenteredPrompt() || a.overlayOrEditOpen() {
					return
				}
				in.Ref(&a.promptEl)
				if a.focus != a.focused || a.keepPromptFocus {
					a.focused = a.focus
					a.keepPromptFocus = false
					if tilePtr == nil || !tilePtr.boxAt.FocusWithin() {
						in.Focus(ui.FocusOptions{PreventScroll: true})
						in.AutoFocus(ui.FocusOptions{PreventScroll: true})
						c.After(0, func() {
							if !a.overlayOrEditOpen() && isCenteredPrompt() && (tilePtr == nil || !tilePtr.boxAt.FocusWithin()) {
								in.Focus(ui.FocusOptions{PreventScroll: true})
							}
						})
					}
				}
				if a.typed != "" {
					curTxt := draftSig.Peek()
					n := len(curTxt)
					in.ReplaceText(n, n, a.typed)
					next := curTxt + a.typed
					setDraft(next)
					a.typed = ""
				}
			}
			applyFocus()
			if a.rev != nil {
				ui.Watch(a.rev.Get, func(int, int) {
					applyFocus()
				})
			}
			// Footer row sits in its own reactive DynamicOn below the TextArea so model/context/
			// busy/send-button state updates at full pace WITHOUT ever unmounting the TextArea!
			ui.DynamicOn(func() string {
				rev := a.bothRev()
				rowRev := 0
				if id != "" {
					rowRev = o.rowRevision(id).Get()
				}
				hasText := strings.TrimSpace(draftSig.Get()) != ""
				return fmt.Sprintf("%d:%d:%v:%d:%v", rev, rowRev, hasText, len(a.attachments[id]), a.assetsOpen[id])
			}, func(string) {
				prevBuilding, prevNeighbor, prevQuiet := a.building, a.carouselNeighbor, quietAnim
				a.building, a.carouselNeighbor, quietAnim = tilePtr, isNeighbor, isNeighbor
				restoreScope := beginClickScope(c, "prompt-foot:"+id)
				defer func() {
					restoreScope()
					a.building, a.carouselNeighbor, quietAnim = prevBuilding, prevNeighbor, prevQuiet
				}()
				curTab := t
				if id != "" {
					curTab = o.tab(id)
				}
				curBusy := curTab != nil && curTab.Busy
				curPal := p()
				ui.Row().Style(s.Width(s.Fill), s.Padding(0, 10, 10, inset-9), s.Gap(2)).Children(func() {
					peer, name, full := cmp.Or(a.target[0], o.state.Self), device, "Where it runs"
					if curTab != nil {
						peer = curTab.Peer
					}
					if m := o.machine(peer); curTab == nil && m != nil && !m.Self {
						name = m.Name
					}
					if curTab == nil && a.target[1] != "" {
						name, full = strings.Join(nonEmpty(path.Base(a.target[1]), map[bool]string{true: name}[name != device]), " · "), tidy(a.target[1])
					}
					wh := control(func() {
						where(o.hue(peer), false, false, curPal.fg)
						if curTab != nil && curTab.Remote {
							name = curTab.Where
						}
						if !a.narrow {
							ui.Text(name).Style(s.FontSize(small), s.FontWeight(s.Weight(medium)), s.TextColor(curPal.mute), s.SingleLine(true), s.MaxWidth(150))
						}
						if curTab == nil {
							caretDown()
						}
					})
					if tilePtr != nil {
						wh.Ref(&tilePtr.whereAt)
					}
					if curTab == nil {
						onPress(wh.Tooltip(full), func() {
							a.activate(tilePtr)
							a.chooseWhere()
							a.bump()
						})
					} else {
						wh.Tooltip(cmp.Or(tidy(curTab.CWD), curTab.Where))
					}
					model := control(func() {
						name, on := "model", curTab
						if on == nil {
							on = a.nextOn(peer)
						}
						if on != nil {
							_, mid, _ := strings.Cut(on.Model, "/")
							name = cmp.Or(mid, on.Model, name)
							if on.Model == "" && len(on.Models) == 0 && on.Loaded {
								name = "connect a provider"
							}
						}
						ui.Text(name).Style(s.FontSize(small), s.FontWeight(s.Weight(medium)), s.TextColor(curPal.mute), s.SingleLine(true), s.Shrink(1))
						if on != nil && len(on.Levels) > 1 {
							now := -1
							for i, l := range on.Levels {
								if l == on.Thinking {
									now = i
								}
							}
							ui.Row().Style(s.Gap(2), s.Align(s.End), s.MarginStart(2)).Children(func() {
								for i, l := range on.Levels {
									ink := curPal.rule
									if i <= now && l != "off" {
										ink = curPal.mute
									}
									ui.Box().Key(l).Style(s.Width(2), s.Height(float32(4+2*i)), s.Radius(1), s.Background(ink))
								}
							})
						}
						caretDown()
					}).Style(s.Shrink(1))
					if tilePtr != nil {
						model.Ref(&tilePtr.modelAt)
					}
					if press(model.Tooltip("Model and reasoning  " + map[bool]string{true: "⌃M", false: "Ctrl+M"}[runtime.GOOS == "darwin"])) {
						a.activate(tilePtr)
						a.chooseModel(curTab, false)
					}
					ui.Spacer()
					if curTab != nil && curTab.Context > 0 {
						ink := curPal.meta
						if curTab.Context >= 0.80 {
							ink = rupture
						}
						tip := "Context window in use · click for details"
						if curTab.Tokens > 0 && curTab.ContextWindow > 0 {
							tip = fmt.Sprintf("%s / %s tokens", formatTokens(curTab.Tokens), formatTokens(curTab.ContextWindow))
							if curTab.Cost > 0 {
								tip += fmt.Sprintf(" · $%.2f", curTab.Cost)
							}
						}
						ctxRow := ui.Row().Style(s.Padding(2, 4), s.Radius(soft), s.NoShrink(true), s.Align(s.Center)).Children(func() {
							ui.Textf("%.0f%%", curTab.Context*100).Style(s.FontSize(11), s.TextColor(ink), s.SingleLine(true))
						})
						if press(ctxRow.Tooltip(tip)) {
							a.contextInfo(curTab)
						}
					}
					if curTab != nil && curTab.Usage != nil && len(curTab.Usage.Windows) > 0 {
						w := slices.MinFunc(curTab.Usage.Windows, func(x, y Window) int { return cmp.Compare(x.Left, y.Left) })
						ink := curPal.meta
						if w.Left < 15 {
							ink = rupture
						} else if w.Left <= 35 {
							ink = curPal.mute
						}
						left := fmt.Sprintf("%s %.0f%%", w.Name, w.Left)
						limit := ui.Row().Style(s.Padding(2, 4), s.Radius(soft), s.NoShrink(true), s.Align(s.Center)).Children(func() {
							ui.Text(left).Style(s.FontSize(11), s.TextColor(ink), s.SingleLine(true))
						})
						if press(limit.Tooltip("Plan window remaining · click for details")) {
							a.usage(curTab)
						}
					}
					if curTab != nil {
						assets := collectConversationAssets(o.rows[curTab.ID], curTab.CWD)
						if n := assets.total(); n > 0 {
							ab := ui.Row().Key("assets-btn").Style(s.Padding(2, 6), s.Radius(soft), s.NoShrink(true), s.Align(s.Center), s.Gap(4)).Children(func() {
								feather(icImage, 12.5, curPal.mute)
								ui.Textf("%d", n).Style(s.FontSize(11), s.FontWeight(s.Weight(medium)), s.TextColor(curPal.meta), s.SingleLine(true))
							}).Tooltip("Conversation media & files")
							if a.assetsOpen[curTab.ID] {
								ab.Style(s.Background(curPal.raised))
							}
							if press(ab) {
								a.toggleAssets(curTab.ID)
							}
						}
					}
					if curTab != nil {
						term := ui.Row().Style(s.Padding(2, 6), s.Radius(soft), s.NoShrink(true), s.Align(s.Center)).Children(func() {
							feather(icTerminal, 13, curPal.mute)
						}).Tooltip("Terminal · " + keys("J"))
						if a.hasTerminal(curTab.ID) {
							term.Style(s.Background(curPal.raised))
						}
						if press(term) {
							a.terminalOf(curTab.ID)
						}
					}
					empty := strings.TrimSpace(draftSig.Peek()) == "" && len(a.readyAttachments(id)) == 0
					switch {
					case curBusy && empty:
						if press(round("■", signalInk(rupture), curPal.bg).Tooltip("Stop  " + keys("."))) {
							o.send("abort", "tab", id)
						}
					case curBusy:
						if press(control(func() {
							ui.Text("queue").Style(s.FontSize(small), s.FontWeight(s.Weight(medium)), s.TextColor(curPal.mute))
						}).Tooltip("Send after this turn")) {
							send(take())
						}
						if press(round("↑", curPal.fg, curPal.bg).Tooltip("Steer this turn  ⏎")) {
							if text := take(); text != "" {
								o.send("steer", "tab", id, "text", text)
							}
						}
					default:
						ink := curPal.fg
						if empty {
							ink = curPal.rule
						}
						if e := round("↑", ink, curPal.bg).Tooltip("Send  ⏎ · new line  ⇧⏎"); !empty && press(e) {
							send(take())
						}
					}
				})
			})
		})
	})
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
	return hover(ui.Row().Style(s.Height(30), s.Padding(0, 9), s.Gap(7), s.Radius(pane)), p().bg).Children(body)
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
				a.o.win.Update(func() { a.setAttachmentThumb(tabID, aid, bmp); a.bumpData() })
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
			a.o.win.Update(func() { a.setAttachmentThumb(tabID, aid, bmp); a.bumpData() })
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

// Home's target can change without remounting the input. Resolve it at paste/drop time.
func (a *app) promptMachine(t *Tab) string {
	if t != nil {
		return t.Peer
	}
	return a.target[0]
}

func (a *app) handleDroppedFiles(pane ui.Element, t *Tab) {
	tabID := ""
	if t != nil {
		tabID = t.ID
	}
	pane.OnFileDrop(func(files []string) {
		machine := a.promptMachine(t)
		for _, f := range files {
			a.attachFile(tabID, machine, f)
		}
		a.bump()
	})
}

// dropOverlay paints a tactile Teenage Engineering drop-zone overlay when files are dragged over pane.
func (a *app) dropOverlay(pane ui.Element) {
	pal := p()
	hovering := ui.NewSignal(false)
	pane.OnFileDragOver(func(over bool) {
		hovering.Set(over)
	})
	ui.Show(hovering.Get, func() {
		ui.Column().IgnoreInput(true).Style(
			s.Position(s.Absolute),
			s.Top(8),
			s.Right(8),
			s.Bottom(8),
			s.Left(8),
			s.Radius(12),
			s.Background(pal.bg.Alpha(0.84)),
			s.Justify(s.Center),
			s.Align(s.Center),
		).DrawOver(func(pt *ui.Painter, r ui.Rect) {
			drawDashedRect(pt, r, 1.5, 6, 5, pal.fg.Alpha(0.55))
		}).Children(func() {
			ui.Row().Style(
				s.Padding(8, 16),
				s.Radius(8),
				s.Background(pal.raised),
				s.BorderWidth(1),
				s.BorderColor(pal.rule),
				s.Gap(8),
				s.Align(s.Center),
			).Children(func() {
				feather(icFile, 14, pal.fg)
				ui.Text("Drop files to attach").Style(s.FontSize(small), s.FontWeight(s.Weight(medium)), s.TextColor(pal.fg))
			})
		})
	})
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
