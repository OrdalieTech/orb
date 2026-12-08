package main

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// size is conversation text, in DIPs; column is how wide it reads: some 80 characters of it.
const size, column = 15, 720

// turns groups rows by speaker: what the person said, or everything Orb said and did until the next one.
// Turns are slices of rows, not copies, as the view groups them each frame: a patch writes the rows
// to a new array (Orb.heard), never under turns a list still holds.
func turns(rows []Row) [][]Row {
	var out [][]Row
	run := 0
	for i, r := range rows {
		if r.Kind == "you" {
			if i > run {
				out = append(out, rows[run:i])
			}
			out, run = append(out, rows[i:i+1]), i+1
		}
	}
	if run < len(rows) {
		out = append(out, rows[run:])
	}
	return out
}

// reading centres what reads in a column of its own width, wherever the window is.
// ansi is a terminal's colour and cursor codes, which a plugin's lines may carry: text drops them.
var ansi = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]|\\[[0-9;]+m")

func reading() ui.Element {
	return ui.Column().Style(style.Width(style.Fill), style.MaxWidth(column), style.Margin(0, style.AutoMargin))
}

func (a *app) chat(t *Tab) {
	a.conversation(t)
}

func (a *app) tabTranscriptKey(tabID string, neighbor bool) string {
	_ = a.bothRev()
	t := a.o.tab(tabID)
	if t == nil {
		return "nil"
	}
	rows := a.o.rows[tabID]
	var sb strings.Builder
	sb.Grow(96)
	fmt.Fprintf(&sb, "%v:%v:%v:%v:%v:%v:%v:%d:%s:%d",
		neighbor, t.Acting, t.Busy, t.Streaming, t.Loaded, t.Asleep, t.Earlier, len(rows), t.Status, len(t.Slots))
	if a.dismissedBlue[tabID] {
		sb.WriteString(":db")
	}
	if a.chatClickRev != nil {
		if r := a.chatClickRev[tabID]; r != 0 {
			fmt.Fprintf(&sb, ":c%d", r)
		}
	}
	if a.editingEntry != "" {
		sb.WriteString(":ed:")
		sb.WriteString(a.editingEntry)
	}
	if len(rows) > 0 {
		last := rows[len(rows)-1]
		fmt.Fprintf(&sb, ":%s:%d:%s:%s:%v:%d", last.Key, len(last.Text), last.What, last.Now, last.Live, last.Failed)
		if last.Block != nil {
			fmt.Fprintf(&sb, ":%s:%d", last.Block.Type, len(last.Block.Text))
		}
	}
	for _, s := range t.Slots {
		fmt.Fprintf(&sb, "|%v:%d", s.Alarm, len(s.Lines))
	}
	return sb.String()
}

func (a *app) conversation(t *Tab) {
	c := ui.Current()
	o, pal := a.o, p()
	tabID := t.ID
	tilePtr := a.building
	isNeighbor := a.carouselNeighbor
	chatScroll := a.chatScrollFor(tabID)
	if !isNeighbor && tilePtr == a.active {
		a.activeChatScroll = chatScroll
	}

	pane := ui.Column().Key("in:"+tabID).Style(style.Position(style.Relative), style.Grow(1), style.Basis(0), style.Width(style.Fill), a.entering)
	pane.Children(func() {
		// Transcript + live activity sit in their OWN reactive scope so streaming tokens NEVER
		// unmount or reset the caret of promptBox below!
		ui.DynamicOn(func() string {
			return a.tabTranscriptKey(tabID, isNeighbor)
		}, func(string) {
			cur := o.tab(tabID)
			if cur == nil {
				return
			}
			prevBuilding, prevNeighbor, prevQuiet := a.building, a.carouselNeighbor, quietAnim
			a.building, a.carouselNeighbor, quietAnim = tilePtr, isNeighbor, isNeighbor
			restoreScope := beginClickScope(c, "chat:"+tabID)
			defer func() {
				restoreScope()
				a.building, a.carouselNeighbor, quietAnim = prevBuilding, prevNeighbor, prevQuiet
			}()

			if !cur.Acting {
				delete(a.dismissedBlue, cur.ID)
			} else if !a.dismissedBlue[cur.ID] {
				patternBlue(func() { o.send("abort", "tab", cur.ID) }, func() {
					if a.dismissedBlue == nil {
						a.dismissedBlue = map[string]bool{}
					}
					a.dismissedBlue[cur.ID] = true
				})
			}
			tt := turns(o.rows[cur.ID])
			if isNeighbor && len(tt) > 10 {
				tt = tt[len(tt)-10:]
			}
			key := cur.ID
			if tilePtr != nil && a.showing(cur.ID) != tilePtr {
				key += fmt.Sprintf("@%p", tilePtr)
			}
			head := 0
			if cur.Earlier {
				head = 1
			}
			indices := make([]int, head+len(tt)+1)
			for i := range indices {
				indices[i] = i
			}
			// Preserve scroll position when the user scrolled up to read earlier messages:
			// ONLY auto-follow the bottom while already near the bottom!
			nearBottom := chatScroll.MaxY() <= 1 || chatScroll.MaxY()-chatScroll.Y() <= 28
			list := ui.List(indices, func(i int) string {
				switch {
				case i < head:
					return "earlier"
				case i-head < len(tt):
					return tt[i-head][0].Key
				}
				return "end"
			}, func(i int, _ ui.ListRow) {
				defer beginClickScope(c, "chat:"+cur.ID)()
				switch {
				case i < head:
					e := reading().Style(style.Padding(12, 0, 12, 0), style.Align(style.Center)).Children(func() {
						ui.Text("earlier messages").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.meta))
					})
					if press(e) {
						o.send("earlier", "tab", cur.ID)
					}
				case i-head < len(tt):
					a.turn(tt[i-head], i == head, cur)
				default:
					rows := o.rows[cur.ID]
					lastLive := len(rows) > 0 && rows[len(rows)-1].Live
					hasLiveAct := !collectTabActivity(cur, rows).empty()
					reading().Style(style.Height(40), style.Padding(6, margin, 0)).Children(func() {
						switch {
						case cur.Streaming:
							caret()
						case cur.Busy && !cur.Streaming && !lastLive && !hasLiveAct:
							ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
								telemetryLoader(pal.fg, 14, 11)
								ui.Text(cmp.Or(strings.TrimSpace(cur.Status), "working…")).Style(style.FontSize(small), style.TextColor(pal.meta))
							})
						}
					})
				}
			})
			if nearBottom {
				list.FollowEnd().FollowAnimation(moving)
			}
			if !isNeighbor {
				list.TrackScroll(chatScroll)
			}
			list.Key("list:"+key).Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.Justify(style.End), style.Margin(0, 0, 6, 0))
			switch {
			case len(tt) > 0:
			case !cur.Loaded:
				a.pending()
			case cur.Busy:
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Attach(style.AnchorCenter, style.AnchorCenter)).Children(func() {
					telemetryLoader(pal.fg, 16, 12)
					label("working…").Style(style.TextColor(pal.meta))
				})
			case cur.Asleep:
				label("asleep · a message wakes it").Style(style.TextColor(pal.meta), style.Attach(style.AnchorCenter, style.AnchorCenter))
			default:
				ui.Column().Style(style.Align(style.Center), style.Gap(10), style.Attach(style.AnchorCenter, style.AnchorCenter)).Children(func() {
					ui.Icon(ordalie).Style(style.Width(26), style.Height(26), style.TextColor(pal.rule))
					label("ready").Style(style.TextColor(pal.meta))
				})
			}
			var visibleSlots []Slot
			for _, s := range cur.Slots {
				if strings.ContainsFunc(ansi.ReplaceAllString(strings.Join(s.Lines, ""), ""), func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
					visibleSlots = append(visibleSlots, s)
				}
			}
			if cur.Status != "" || len(visibleSlots) > 0 {
				reading().Style(style.Padding(0, 0, 6), style.Gap(2)).Children(func() {
					if cur.Status != "" {
						ui.Text(cur.Status).Style(style.Padding(2, margin+6), style.FontSize(small), style.TextColor(pal.meta))
					}
					for _, s := range visibleSlots {
						ink := pal.meta
						if s.Alarm {
							ink = rupture
						}
						a.folded(strings.Join(s.Lines, "\n"), ink).Style(style.Padding(0, margin+6, 0, margin+6))
					}
				})
			}
			a.liveActivityBar(cur)
		})
		a.promptBox(t, "Message…")
		a.dropOverlay(pane)
	})
	a.handleDroppedFiles(pane, t.ID, t.Peer)
}

// usage is a conversation's plan windows: what is left of each and when it resets, from its Orb's last reading.
func (a *app) contextInfo(t *Tab) {
	pct := int(math.Round(t.Context * 100))
	lines := []string{
		"Share of the model's context window filled by this conversation",
	}
	if t.Model != "" {
		_, model, ok := strings.Cut(t.Model, "/")
		if !ok {
			model = t.Model
		}
		if t.Thinking != "" && t.Thinking != "off" {
			model += " · " + t.Thinking
		}
		lines = append(lines, "model · "+model)
	}
	if t.Cost > 0 {
		lines = append(lines, fmt.Sprintf("session cost · $%.2f", t.Cost))
	}
	if !t.Busy {
		lines = append(lines, "compact context (/compact)")
	}
	a.picker = &picker{
		title:   fmt.Sprintf("context window · %d%% used", pct),
		options: lines,
		pick: func(s string) {
			if s == "compact context (/compact)" {
				a.send(t, "/compact")
			}
		},
	}
}

func (a *app) usage(t *Tab) {
	u := t.Usage
	provider, _, _ := strings.Cut(t.Model, "/")
	var lines []string
	for _, w := range u.Windows {
		line := fmt.Sprintf("%s · %d%% left", w.Name, int(math.Round(w.Left)))
		if w.Resets > 0 {
			line += " · resets " + time.UnixMilli(w.Resets).Format("Mon 15:04")
		}
		lines = append(lines, line)
	}
	a.picker = &picker{title: strings.Join(slices.DeleteFunc([]string{provider, u.Plan, "read " + ago(u.At)}, func(s string) bool { return s == "" }), " · "), options: lines, pick: func(string) {}}
}

// patternBlue says another Orb is driving this computer. Blue fills space here and nowhere else.
func patternBlue(stop, dismiss func()) {
	hazard(6, blue, texte.Alpha(0.5))
	ui.Column().Style(style.Width(style.Fill), style.Background(blue), style.Padding(14, margin)).Children(func() {
		stretch("PATTERN BLUE", 30, texte, 1)
		label("パターン青 · ANOTHER ORB IS DRIVING").Style(style.TextColor(texte.Alpha(0.75)), style.Margin(6, 0, 6, 0))
		ui.Row().Style(style.Width(style.Fill), style.Margin(10, 0, 10, 0), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text("A peer is prompting this computer").Style(style.Grow(1), style.FontWeight(style.Weight(medium)), style.TextColor(texte))
			if btn("stop", true, texte, blue) {
				stop()
			}
			if btn("dismiss", false, texte.Alpha(0.85), blue) {
				dismiss()
			}
		})
	})
}

// caret blinks, off then on, each half of its period; painted, it draws a frame at each change only.
func caret() {
	const half = 530 * time.Millisecond
	ui.Box().Style(style.Width(size*0.55), style.Height(size*1.1)).Draw(func(p *ui.Painter, r ui.Rect) {
		at := time.Duration(p.Now().UnixNano()) % (2 * half)
		if at >= half {
			p.Fill(r, rupture, 0)
			at -= half
		}
		p.RepaintAfter(half - at)
	})
}

// pending says what the tile shows is on its way: a dot breathing in its middle, once the tile has
// waited 150 ms, so what comes at once never flashes it.
func (a *app) pending() {
	c := ui.Current()
	if wait := 150*time.Millisecond - time.Since(a.building.since); wait > 0 {
		c.After(wait, func() { a.bump() })
		return
	}
	pal := p()
	ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Attach(style.AnchorCenter, style.AnchorCenter)).Children(func() {
		dot(pal.meta, 6, true, false)
		label("loading").Style(style.TextColor(pal.meta))
	})
}

// copyButton draws a quiet "copy" trigger (unselectable so drag-selection skips it)
// that flashes "copied" for 1.2s after writing trimmed text to the clipboard.
func copyButton(text string) {
	c := ui.Current()
	pal := p()
	copied := ui.NewSignal(false)
	btn := ui.Row().Style(style.Gap(4), style.Align(style.Center)).Unselectable().Children(func() {
		ui.Show(copied.Get, func() {
			feather(icCheck, 12, pal.fg)
			ui.Text("copied").Style(style.FontSize(labelSize), style.TextColor(pal.fg))
		}, func() {
			feather(icCopy, 12, pal.meta)
			ui.Text("copy").Style(style.FontSize(labelSize), style.TextColor(pal.meta))
		})
	})
	onPress(btn, func() {
		mygo.Clipboard.WriteText(strings.TrimSpace(text))
		copied.Set(true)
		c.After(1200*time.Millisecond, func() { copied.Set(false) })
	})
}

func (a *app) startEditMessage(tabID, entryID, text string) {
	if tabID == "" || entryID == "" {
		return
	}
	a.editingTab = tabID
	a.editingEntry = entryID
	a.editingText = text
	a.editingFocus = true
}

func (a *app) cancelEditMessage() {
	a.editingTab, a.editingEntry, a.editingText, a.editingFocus = "", "", "", false
}

func (a *app) submitEditMessage() {
	tabID, entryID, text := a.editingTab, a.editingEntry, strings.TrimSpace(a.editingText)
	a.cancelEditMessage()
	if tabID == "" || entryID == "" || text == "" {
		return
	}
	then(a.o, func(_ struct{}, err error) {
		if err != nil {
			a.say(err.Error())
		}
	}, "edit", "tab", tabID, "entry_id", entryID, "text", text)
}

func (a *app) rotateBranch(tabID, siblingID string) {
	if tabID == "" || siblingID == "" {
		return
	}
	a.o.send("branch", "tab", tabID, "entry_id", siblingID)
}

// turn: what the person said sits at right on a soft ground (a peer's says it came by Mitosis); Orb
// just speaks, full width, its actions inline.
func (a *app) turn(rows []Row, first bool, t *Tab) {
	pal := p()
	if len(rows) == 1 && rows[0].Kind == "you" {
		you := rows[0]
		top := float32(28)
		if first {
			top = 12
		}
		editing := you.EntryID != "" && a.editingTab == t.ID && a.editingEntry == you.EntryID
		youEl := reading().Style(style.Padding(top, margin, 16, 48), style.Gap(6), style.Align(style.End)).Selectable()
		youEl.ContextMenu(func(m *ui.Menu) {
			if you.EntryID != "" {
				m.Item("Edit message").OnClick(func() {
					a.startEditMessage(t.ID, you.EntryID, you.Text)
					a.bump()
				})
			}
			if strings.TrimSpace(you.Text) != "" {
				m.Item("Copy message").OnClick(func() {
					mygo.Clipboard.WriteText(you.Text)
				})
			}
		}).Children(func() {
			if you.Via != "" {
				ui.Text("from a peer").Style(style.FontSize(labelSize), style.TextColor(blue)).Unselectable()
			}
			a.pictures(you.Images, t)
			if editing {
				ui.Column().Key("edit:"+you.EntryID).Style(style.Width(style.Fill), style.MaxWidth(560), style.Padding(8, 10), style.Gap(6), style.Radius(8), style.Background(pal.recessed), style.BorderWidth(1), style.BorderColor(pal.fg.Alpha(0.45))).Unselectable().Children(func() {
					editSig := a.strSig("edit-in:"+you.EntryID, &a.editingText)
					ed := ui.TextAreaBase(editSig).Lines(1, 8).OnChange(func() { a.editingText = editSig.Get() })
					ed.Key("edit-in:"+you.EntryID).Style(style.Width(style.Fill), style.FontSize(size), style.TextColor(pal.fg))
					if a.editingFocus {
						ed.AutoFocus()
						a.editingFocus = false
					}
					ed.OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape {
							a.cancelEditMessage()
							a.bump()
							return true
						}
						if k.Key == ui.KeyEnter && k.Mods == 0 {
							a.submitEditMessage()
							a.bump()
							return true
						}
						return false
					})
					ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Justify(style.End), style.Align(style.Center)).Children(func() {
						// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text("↩ send · ⇧↩ newline · esc cancel").Style(style.Grow(1), style.FontSize(11), style.TextColor(pal.meta))
						// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						cancelBtn := hover(ui.Row().Key("edit-cancel").Style(style.Padding(3, 8), style.Radius(6), style.BorderWidth(1), style.BorderColor(pal.rule)), pal.hover).Children(func() {
							// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text("Cancel").Style(style.FontSize(12), style.TextColor(pal.mute))
						})
						if press(cancelBtn) {
							a.cancelEditMessage()
						}
						// TODO(mygo 1.0): .Background(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						sendBtn := hover(ui.Row().Key("edit-send").Style(style.Padding(3, 10), style.Radius(6), style.Background(pal.fg)), pal.fg.Alpha(0.85)).Children(func() {
							// TODO(mygo 1.0): .TextColor(pal.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text("Send").Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(pal.bg))
						})
						if press(sendBtn) {
							a.submitEditMessage()
						}
					})
				})
			} else if strings.TrimSpace(you.Text) != "" {
				// TODO(mygo 1.0): .Background(pal.recessed) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Border(pal.rule.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				bubble := tokensForTab(you.Text, func(p, splitSide string) {
					if full := resolveFilePath(t.CWD, p); full != "" {
						a.openFile(t.Peer, full, splitSide)
					}
				}).Style(style.MaxWidth(style.Percent(100)), style.Padding(9, 13), style.Radius(8), style.Background(pal.recessed), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.55)), style.FontSize(size))
				if you.EntryID != "" {
					bubble.OnPointer(func(ev ui.PointerEvent) {
						if ev.Kind == ui.PointerPress && ev.Clicks >= 2 {
							a.startEditMessage(t.ID, you.EntryID, you.Text)
							a.bump()
						}
					})
				}
			}
			// Branch rotation switcher: [‹]  2 / 3  [›]
			if len(you.Branches) > 1 {
				cur := max(you.Branch-1, 0)
				if cur >= len(you.Branches) {
					cur = 0
				}
				prevIdx := (cur - 1 + len(you.Branches)) % len(you.Branches)
				nextIdx := (cur + 1) % len(you.Branches)
				ui.Row().Key("br:"+you.EntryID).Style(style.Gap(4), style.Align(style.Center)).Unselectable().Children(func() {
					prevBtn := hover(ui.Row().Key("br-prev").Style(style.Padding(1, 6), style.Radius(4)), pal.hover).Children(func() {
						// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text("‹").Style(style.FontSize(12), style.TextColor(pal.meta))
					})
					if press(prevBtn) {
						a.rotateBranch(t.ID, you.Branches[prevIdx])
					}
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Textf("%d / %d", cur+1, len(you.Branches)).Style(style.FontSize(11), style.TextColor(pal.meta))
					nextBtn := hover(ui.Row().Key("br-next").Style(style.Padding(1, 6), style.Radius(4)), pal.hover).Children(func() {
						// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text("›").Style(style.FontSize(12), style.TextColor(pal.meta))
					})
					if press(nextBtn) {
						a.rotateBranch(t.ID, you.Branches[nextIdx])
					}
				})
			}
		})
		if sel := youEl.SelectedTexts(); len(sel) > 0 {
			var parts []string
			for _, s := range sel {
				if sub := sliceRunes(s.Text, s.Start, s.End); sub != "" {
					parts = append(parts, sub)
				}
			}
			if joined := strings.TrimSpace(strings.Join(parts, "\n")); joined != "" {
				a.lastSel = joined
				a.lastSelTab = t.ID
				a.selSeen = true
			}
		}
		return
	}
	rec := newCopyRecorder()
	onFile := func(p, splitSide string) {
		if full := resolveFilePath(t.CWD, p); full != "" {
			a.openFile(t.Peer, full, splitSide)
		}
	}
	turnEl := reading().Style(style.Padding(4, margin, 8), style.Gap(8)).Selectable()
	turnEl.CopyData(rec.copyData).ContextMenu(func(m *ui.Menu) {
		if md := turnToMarkdown(rows); md != "" {
			m.Item("Copy message as Markdown").OnClick(func() {
				mygo.Clipboard.WriteText(md)
			})
		}
	}).Children(func() {
		for _, r := range rows {
			switch r.Kind {
			case "md":
				if r.Block != nil {
					// TODO(mygo 1.0): markdown no longer takes a context: give the key to the element it makes with .Key
					markdown(*r.Block, size, pal.fg, rec, 0, onFile)
				}
			case "run":
				ui.Column().Key(r.Key).Style(style.Width(style.Fill)).Unselectable().Children(func() {
					if len(r.Actions) == 1 {
						a.action(r.Actions[0], t)
					} else {
						a.worked(r, t)
					}
					// What the tools showed the model stays in view, even while their run is folded.
					a.pictures(r.Images, t)
				})
			case "peer":
				if r.Exchange != nil {
					// TODO(mygo 1.0): peerExchange no longer takes a context: give the key to the element it makes with .Key
					a.peerExchange(r, t)
				}
			case "note":
				ink := pal.meta
				if r.Alarm {
					ink = rupture
				}
				// TODO(mygo 1.0): folded no longer takes a context: give the key to the element it makes with .Key
				a.folded(r.Text, ink)
			}
		}
	})
	if sel := turnEl.SelectedTexts(); len(sel) > 0 {
		if formatted := strings.TrimSpace(rec.format(sel)); formatted != "" {
			a.lastSel = formatted
			a.lastSelTab = t.ID
			a.selSeen = true
		}
	}
}

// peerExchange renders a lightweight inter-agent message (Mitosis peer or local subagent)
// as a flat recessed panel with a one-line header and clean body.
func (a *app) peerExchange(r Row, t *Tab) {
	ex := r.Exchange
	pal := p()
	accent := pal.meta
	if ex.Scope == "peer" {
		accent = hue(a.o.hue(ex.Peer), blue)
	}
	if ex.Failed {
		accent = rupture
	}
	arrow := "→"
	if ex.Dir == "in" {
		arrow = "←"
	}
	rowKey := t.ID + "\x00" + r.Key
	open := a.expanded[rowKey]
	border := pal.rule.Alpha(0.55)
	if ex.Failed {
		border = rupture.Alpha(0.45)
	}
	// TODO(mygo 1.0): .Background(pal.recessed) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Padding(7, 10), style.Radius(pane), style.Background(pal.recessed), style.BorderWidth(1), style.BorderColor(border), style.Gap(4)).Unselectable().Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
			if ex.Scope == "peer" {
				dot(accent, 5, ex.Live, false)
			}
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(arrow).Style(style.FontSize(labelSize), style.FontWeight(700), style.TextColor(pal.meta))
			// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			who := ui.Text(ex.Who).Style(style.FontSize(labelSize), style.FontWeight(700), style.TextColor(pal.fg), style.Ellipsis("…"))
			if ex.Scope == "peer" && (ex.Session != "" || ex.Peer != "") {
				if press(who) {
					key := ""
					if ex.Session != "" && ex.Peer != "" {
						key = "t:" + ex.Peer + "|" + ex.Session
						for _, e := range a.o.home.Entries {
							if e.Key == "i:"+ex.Session {
								key = e.Key
								break
							}
						}
					} else if ex.Session != "" {
						key = "i:" + ex.Session
					}
					if key != "" {
						a.open(key)
					}
				}
			}
			ui.Box().Style(style.Grow(1))
			if ex.Status != "" {
				ink := pal.meta
				if ex.Failed {
					ink = rupture
				} else if ex.Live {
					ink = pal.fg
				}
				// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(ex.Status).Style(style.FontSize(11), style.TextColor(ink))
			}
		})
		if strings.TrimSpace(ex.Text) != "" {
			// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(ex.Text).Style(style.FontSize(13), style.TextColor(pal.fg))
		}
		if ex.Scope == "subagent" && (ex.Reply != "" || ex.Steps != "") {
			preview := "view details"
			if open {
				if ex.Live {
					preview = "hide steps"
				} else {
					preview = "hide reply"
				}
			} else if ex.Live {
				if first := firstNonEmptyLine(ex.Steps); first != "" {
					preview = first
				}
			} else if first := firstNonEmptyLine(ex.Reply); first != "" {
				preview = first
			}
			toggle := ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
				// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("←").Style(style.FontSize(12), style.TextColor(pal.meta))
				// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(preview).Style(style.FontSize(12), style.TextColor(pal.meta), style.Ellipsis("…"))
			})
			if press(toggle) {
				a.expanded[rowKey] = !open
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if open {
				// TODO(mygo 1.0): .Background(pal.recessed) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
				ui.Column().Style(style.Width(style.Fill), style.Padding(8, 10), style.Radius(pane), style.Background(pal.recessed), style.Gap(4), fold).Children(func() {
					if ex.Steps != "" {
						// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(ex.Steps).Style(style.FontSize(11), style.TextColor(pal.meta))
					}
					if ex.Reply != "" {
						// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(ex.Reply).Style(style.FontSize(12), style.TextColor(pal.fg))
					}
				})
			}
		}
	})
}

func firstNonEmptyLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
// fold opens and closes what a line holds: its height and its ink together, in 200 ms.
var fold = style.Of(style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)), ui.Animate(&ui.Transition{Animation: opening, Opacity: true, Height: true}))

// worked folds a run of actions into one line, as the TUI folds exploration, naming what runs now;
// it opens to the actions.
func (a *app) worked(r Row, t *Tab) {
	pal := p()
	rowKey := t.ID + "\x00" + r.Key
	open := a.expanded[rowKey]
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		verb, result, now := "worked", "", ""
		if r.Live {
			verb = "working"
		}
		if r.Failed > 0 {
			result = fmt.Sprintf("%d failed", r.Failed)
		}
		if !open && r.Now != "" {
			now = " · " + r.Now
		}
		if press(actionLine(verb, r.What+now, result, r.Live, r.Failed > 0, &open)) {
			a.expanded[rowKey] = !open
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if open {
			// TODO(mygo 1.0): .BorderColor(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
			ui.Column().Style(style.Width(style.Fill), style.MarginStart(5), style.PaddingStart(11), style.BorderColor(pal.rule), style.BorderWidth(0, 0, 0, 1), fold).Children(func() {
				for _, x := range r.Actions {
					// TODO(mygo 1.0): action no longer takes a context: give the key to the element it makes with .Key
					a.action(x, t)
				}
			})
		}
	})
}

// action is a thought or a tool call: one line that opens into a quiet, height-capped scrollable
// tray holding its full text, diff, or command and output.
func (a *app) action(x Action, t *Tab) {
	pal := p()
	key := t.ID + "\x00" + x.Key
	open := a.expanded[key]
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		line := actionLine(x.Verb, x.Target, x.Result, x.Live, x.Failed, &open)
		if press(line) {
			if sp := clickSplit(line); sp != "" && (x.Verb == "read" || x.Verb == "edit" || x.Verb == "write") && x.Target != "" {
				if full := resolveFilePath(t.CWD, x.Target); full != "" {
					a.openFile(t.Peer, full, sp)
					return
				}
			}
			a.expanded[key] = !open
			if !open {
				// Read again each time it opens: a live action's output grows.
				then(a.o, func(d map[string]string, err error) { a.details[key] = d }, "detail", "tab", t.ID, "key", x.Key)
			}
		}
		if !open {
			return
		}
		d := a.details[key]
		bg := pal.recessed
		if x.Failed {
			bg = pal.recessed.Mix(rupture, 0.05)
		}
		copyPayload := d["output"]
		switch {
		case x.Verb == "thought":
			copyPayload = d["text"]
		case strings.TrimRight(d["diff"], "\n") != "":
			copyPayload = strings.TrimRight(d["diff"], "\n")
		case d["args"] != "" && d["output"] != "":
			copyPayload = d["args"] + "\n" + d["output"]
		}
		// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		ui.Column().Style(style.Width(style.Fill), style.Margin(4, 0, 4, 16), style.Radius(pane), style.Background(bg), style.Overflow(style.Clip), fold).ContextMenu(func(m *ui.Menu) {
			if strings.TrimSpace(copyPayload) != "" {
				m.Item("Copy output").OnClick(func() {
					mygo.Clipboard.WriteText(copyPayload)
				})
			}
		}).Children(func() {
			ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(260), style.Padding(10, 12)).Selectable().Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
					if x.Verb == "thought" {
						// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(cmp.Or(d["text"], "…")).Style(style.FontSize(size-2), style.TextColor(pal.mute))
						return
					}
					// An edit shows what it changed: muted ink over a soft tint per added/removed line.
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if diff := strings.TrimRight(d["diff"], "\n"); diff != "" {
						ui.Column().Style(style.Width(style.Fill), style.Gap(1)).Children(func() {
							for i, l := range strings.Split(diff, "\n") {
								ink := pal.meta
								row := ui.Row().Key(strconv.Itoa(i)).Style(style.Width(style.Fill), style.Padding(1, 6), style.Radius(soft))
								switch {
								case strings.HasPrefix(l, "+"):
									ink = hue(5, pal.mute)
									row.Style(style.Background(ink.Alpha(0.10)))
								case strings.HasPrefix(l, "-"):
									ink = rupture
									row.Style(style.Background(rupture.Alpha(0.10)))
								}
								row.Children(func() {
									// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(l).Style(style.FontSize(12), style.TextColor(ink))
								})
							}
						})
						return
					}
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if args := d["args"]; args != "" {
						if !strings.HasPrefix(args, "$ ") && x.Verb != "write" {
							// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							label("input").Style(style.TextColor(pal.meta)).Unselectable()
						}
						// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(args).Style(style.MaxWidth(style.Percent(100)), style.FontSize(12), style.TextColor(pal.mute))
						// TODO(mygo 1.0): .Background(pal.rule.Alpha(0.6)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Margin(2, 0), style.Background(pal.rule.Alpha(0.6)))
					}
					out, ink := d["output"], pal.mute
					if d == nil {
						out = "…"
					}
					if x.Failed {
						ink = rupture
					}
					// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(out).Style(style.MaxWidth(style.Percent(100)), style.FontSize(12), style.TextColor(ink))
				})
			})
		})
	})
}

// folded is a long note or error folded to three lines; a click opens it.
func (a *app) folded(text string, ink style.Color) ui.Element {
	open := ui.NewSignal(false)
	e := ui.Text(ansi.ReplaceAllString(text, "")).Style(
		style.MaxWidth(style.Percent(100)), style.FontSize(small+1), style.TextColor(ink),
		style.MaxLines(func() int {
			if open.Get() {
				return 0
			}
			return 3
		}),
	)
	onPress(e, func() { open.Set(!open.Get()) })
	return e
}

// tokenPattern finds cited files, skills, references, and bare/quoted URLs, which stay recognisable after sending.
var tokenPattern = regexp.MustCompile(`(?:^|\s)(/skill:[\w.-]+|@[^\s]+|#[\w-]+)|(?:^|[\s("'<\[\{])(https?://[^\s<>"]+)`)

func trimURLTrailing(raw string) (string, string) {
	trimmed := raw
	for len(trimmed) > 0 {
		last := trimmed[len(trimmed)-1]
		switch last {
		case '.', ',', ';', ':', '!', '?', '"', '\'', '>', ']', '}':
			trimmed = trimmed[:len(trimmed)-1]
		case ')':
			if strings.Count(trimmed, ")") > strings.Count(trimmed, "(") {
				trimmed = trimmed[:len(trimmed)-1]
			} else {
				return trimmed, raw[len(trimmed):]
			}
		default:
			return trimmed, raw[len(trimmed):]
		}
	}
	return trimmed, raw[len(trimmed):]
}

func tokens(text string) ui.Element {
	return tokensForTab(text, nil)
}

func tokensForTab(text string, onFile func(path, splitSide string)) ui.Element {
	pal := p()
	return ui.RichText(func() {
		at := 0
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, m := range tokenPattern.FindAllStringSubmatchIndex(text, -1) {
			start, end := m[2], m[3]
			if start < 0 {
				start, end = m[4], m[5]
			}
			if start > at {
				ui.Text(text[at:start])
			}
			raw := text[start:end]
			switch {
			case strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://"):
				u, trail := trimURLTrailing(raw)
				ui.Link(u, u)
				if trail != "" {
					ui.Text(trail)
				}
			case raw[0] == '/':
				// TODO(mygo 1.0): .TextColor(pal.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextBackground(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextBackground(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(raw).Style(style.TextColor(pal.bg), style.TextBackground(pal.fg))
			default:
				el := ui.Text(raw).Style(style.Underline(true))
				if onFile != nil && strings.HasPrefix(raw, "@") && len(raw) > 1 {
					p := raw[1:]
					if press(el) {
						onFile(p, clickSplit(el))
					}
				}
			}
			at = end
		}
		if at < len(text) {
			ui.Text(text[at:])
		}
	})
}

func conversationImages(rows []Row) []string {
	var all []string
	for _, r := range rows {
		all = append(all, r.Images...)
	}
	return all
}

// pictures is a row of thumbnails, fetched small from the Orb; a click shows one whole.
func (a *app) pictures(refs []string, t *Tab) {
	if len(refs) == 0 {
		return
	}
	pal := p()
	const thumbH float32 = 112
	ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			for _, ref := range refs {
				ref := ref
				// Size each thumbnail to its actual aspect ratio so MyGo doesn't reserve the
				// raw 384px bitmap width and leave empty gaps beside portrait/square shots.
				w := thumbH
				if b := a.pics[fmt.Sprint(ref, ":", 384)]; b != nil {
					if bw, bh := b.Size(); bw > 0 && bh > 0 {
						w = min(max(thumbH*float32(bw)/float32(bh), 44), 240)
					}
				}
				pic := a.picture(ref, t.ID, 384).Key(ref).Style(
					style.Width(w),
					style.Height(thumbH),
					style.Radius(soft),
					style.BorderWidth(1),
					style.BorderColor(pal.rule.Alpha(0.6)),
					style.Overflow(style.Clip),
				)
				onPress(pic, func() {
					all := conversationImages(a.o.rows[t.ID])
					idx := slices.Index(all, ref)
					if idx < 0 {
						all = []string{ref}
						idx = 0
					}
					a.viewing = [2]string{ref, t.ID}
					a.viewRefs = all
					a.viewIndex = idx
					a.bump()
				})
			}
		})
	})
}

// decoded is an image as an Orb sends it, decoded with its reply, off the main thread: a picture
// shown whole takes a frame or more to decode.
type decoded struct{ b *ui.Bitmap }

func (p *decoded) UnmarshalJSON(b []byte) error {
	var r struct{ Data string }
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	raw, err := base64.StdEncoding.DecodeString(r.Data)
	if err == nil {
		p.b, err = ui.DecodeBitmap(raw)
	}
	return err
}

// ensurePicture starts fetching ref at px if not already cached or in flight.
func (a *app) ensurePicture(ref, tab string, px int) {
	key := fmt.Sprint(ref, ":", px)
	if a.pics[key] != nil || a.loading[key] {
		return
	}
	a.loading[key] = true
	then(a.o, func(r decoded, err error) {
		if err == nil {
			a.pics[key] = r.b
		}
		if a.pics[key] == nil { // asked again a while later, not each frame: an evicted image stays not found
			time.AfterFunc(10*time.Second, func() { a.o.win.Update(func() { delete(a.loading, key) }) })
		}
	}, "image", "tab", tab, "ref", ref, "px", px)
}

// picture is an image fetched at px, already fitted by its Orb, the first time it shows.
func (a *app) picture(ref, tab string, px int) ui.Element {
	key := fmt.Sprint(ref, ":", px)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if b := a.pics[key]; b != nil {
		return ui.Image(b).Element
	}
	a.ensurePicture(ref, tab, px)
	return ui.Box().Style(style.Width(96), style.Height(96), style.Background(p().raised))
}

// viewerPicture displays the full-resolution 2048px image when ready, falling back immediately to
// the cached 384px thumbnail while 2048px loads.
func (a *app) viewerPicture(ref, tab string) ui.Element {
	a.ensurePicture(ref, tab, 2048)
	if b := a.pics[fmt.Sprint(ref, ":", 2048)]; b != nil {
		return ui.Image(b).Fit(ui.Contain).Element
	}
	if thumb := a.pics[fmt.Sprint(ref, ":", 384)]; thumb != nil {
		return ui.Image(thumb).Fit(ui.Contain).Element
	}
	return ui.Box().Style(style.Width(96), style.Height(96), style.Background(p().raised))
}

// viewer shows an image whole, fetched at the window's size; a click or Escape closes it, and
// ArrowLeft/ArrowRight or prev/next controls step through all images in the conversation.
func (a *app) viewer() {
	refs := a.viewRefs
	if len(refs) == 0 {
		refs = []string{a.viewing[0]}
	}
	a.viewIndex = min(max(a.viewIndex, 0), len(refs)-1)
	ref, tab := refs[a.viewIndex], a.viewing[1]
	a.viewing[0] = ref

	if a.viewIndex > 0 {
		a.ensurePicture(refs[a.viewIndex-1], tab, 2048)
	}
	if a.viewIndex+1 < len(refs) {
		a.ensurePicture(refs[a.viewIndex+1], tab, 2048)
	}

	step := func(delta int) {
		next := a.viewIndex + delta
		if next >= 0 && next < len(refs) {
			a.viewIndex = next
			a.viewing[0] = refs[next]
			a.bump()
		}
	}
	if len(refs) > 1 {
		ui.Shortcut(0, ui.KeyLeft, func() { step(-1) })
		ui.Shortcut(0, ui.KeyRight, func() { step(1) })
	}

	open := ui.NewSignal(true)
	ui.Watch(open.Get, func(v, _ bool) {
		if !v {
			a.viewing = [2]string{}
			a.viewRefs = nil
			a.viewIndex = 0
			a.bump()
		}
	})
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.92)))
		panel.Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(24))
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
			onPress(a.viewerPicture(ref, tab).Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)), func() {
				open.Set(false)
			})
			if len(refs) > 1 {
				ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
					prev := ui.Row().Style(style.Width(32), style.Height(32), style.Radius(16), style.Background(style.RGBA(255, 255, 255, 0.14)), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
						ui.Text("‹").Style(style.FontSize(18), style.FontWeight(style.Weight(strong)), style.TextColor(texte.Alpha(map[bool]float32{true: 1, false: 0.35}[a.viewIndex > 0])))
					})
					if a.viewIndex > 0 {
						onPress(prev, func() { step(-1) })
					}
					ui.Textf("%d / %d", a.viewIndex+1, len(refs)).Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(texte.Alpha(0.85)))
					next := ui.Row().Style(style.Width(32), style.Height(32), style.Radius(16), style.Background(style.RGBA(255, 255, 255, 0.14)), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
						ui.Text("›").Style(style.FontSize(18), style.FontWeight(style.Weight(strong)), style.TextColor(texte.Alpha(map[bool]float32{true: 1, false: 0.35}[a.viewIndex+1 < len(refs)])))
					})
					if a.viewIndex+1 < len(refs) {
						onPress(next, func() { step(1) })
					}
				})
			}
		})
	})
}

// detectFilePath recognizes real file paths inside inline code spans (with optional :line or :line:col),
// excluding URLs and bare non-file tokens.
func detectFilePath(raw string) (filePath string, line int, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, " \t\n\r\"'`<>|*?()[]{}") {
		return "", 0, false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "mailto:") || strings.HasPrefix(lower, "ftp://") ||
		strings.HasPrefix(lower, "file://") || strings.Contains(s, "://") {
		return "", 0, false
	}
	// Strip optional :line or :line:col suffix.
	if idx := strings.LastIndexByte(s, ':'); idx > 0 {
		tail := s[idx+1:]
		if n, err := strconv.Atoi(tail); err == nil && n > 0 {
			rest := s[:idx]
			if idx2 := strings.LastIndexByte(rest, ':'); idx2 > 0 {
				if n2, err2 := strconv.Atoi(rest[idx2+1:]); err2 == nil && n2 > 0 {
					s, line = rest[:idx2], n2
				} else {
					s, line = rest, n
				}
			} else {
				s, line = rest, n
			}
		}
	}
	if s == "" || s == "/" || s == "." || s == ".." || s == "~" || strings.HasPrefix(s, "-") {
		return "", 0, false
	}
	hasSlash := strings.Contains(s, "/")
	ext := filepath.Ext(s)
	hasExt := len(ext) >= 2 && len(ext) <= 10 && !strings.Contains(ext, "/")
	if hasSlash {
		if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") {
			return s, line, true
		}
		// Relative path like "platforms/desktop/chat.go" or "notes/todo.md".
		if hasExt {
			return s, line, true
		}
		return "", 0, false
	}
	// Bare filename with a known source/doc extension (e.g. "README.md", "Makefile.in", "chat.go").
	if hasExt && !strings.HasPrefix(s, ".") {
		switch strings.ToLower(ext) {
		case ".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".rs", ".c", ".h", ".cpp", ".hpp",
			".java", ".kt", ".swift", ".rb", ".php", ".sh", ".zsh", ".bash", ".sql",
			".md", ".txt", ".json", ".yaml", ".yml", ".toml", ".xml", ".html", ".css", ".scss",
			".svg", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".pdf", ".proto", ".zig", ".lua":
			return s, line, true
		}
	}
	return "", 0, false
}

// markdown is one block of what Orb wrote, parsed by the view: a paragraph, heading, list item,
// quote, code, drawing, table or rule.
func markdown(b Block, size float32, ink style.Color, rec *copyRecorder, quoteDepth int, onFile func(path, splitSide string)) {
	pal := p()
	indent := float32(b.Depth * 18)
	switch b.Type {
	case "p":
		// TODO(mygo 1.0): .MarginStart(indent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MarginStart(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		e := spans(b.Spans, onFile).Style(style.MaxWidth(style.Percent(100)), style.MarginStart(indent), style.FontSize(size), style.TextColor(ink))
		rec.record(e, mdPart{kind: "p", depth: b.Depth, quoteDepth: quoteDepth, spans: b.Spans})
	case "h":
		s := size + 1
		if b.Level <= 2 {
			s = size + 3
		}
		// TODO(mygo 1.0): .Margin(indent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		e := spans(b.Spans, onFile).Style(style.MaxWidth(style.Percent(100)), style.Margin(6, 0, 0, indent), style.FontSize(s), style.FontWeight(style.Weight(strong)), style.LetterSpacing(-0.02*s), style.LineHeight(1.25), style.TextColor(ink))
		rec.record(e, mdPart{kind: "h", level: b.Level, depth: b.Depth, quoteDepth: quoteDepth, spans: b.Spans})
	case "li":
		// TODO(mygo 1.0): .PaddingStart(indent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.PaddingStart(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Width(style.Fill), style.PaddingStart(indent), style.Align(style.Start)).Children(func() {
			w := size * 1.8
			if b.Mark == "·" {
				w = size + 1
			}
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(b.Mark).Style(style.Width(w), style.FontSize(size), style.FontWeight(style.Weight(medium)), style.TextColor(pal.meta)).Unselectable()
			e := spans(b.Spans, onFile).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(size), style.TextColor(ink))
			rec.record(e, mdPart{kind: "li", mark: b.Mark, depth: b.Depth, quoteDepth: quoteDepth, spans: b.Spans})
		})
	case "quote":
		// A quote holds blocks of its own, its bar as tall as they are.
		// TODO(mygo 1.0): .MarginStart(indent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MarginStart(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .BorderColor(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(style.Fill), style.MarginStart(indent), style.PaddingStart(14), style.Gap(size*0.6), style.BorderColor(pal.rule), style.BorderWidth(0, 0, 0, 2)).Children(func() {
			for _, q := range b.Blocks {
				markdown(q, size, pal.mute, rec, quoteDepth+1, onFile)
			}
		})
	case "code", "art":
		// TODO(mygo 1.0): .MarginStart(indent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MarginStart(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(pal.recessed) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(style.Fill), style.MarginStart(indent), style.Padding(10, 12), style.Radius(pane), style.Background(pal.recessed)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Margin(0, 0, 6)).Unselectable().Children(func() {
				if b.Lang != "" {
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					label(b.Lang).Style(style.TextColor(pal.meta))
				}
				ui.Spacer()
				copyButton(b.Text)
			})
			if b.Type == "art" {
				// A drawing scrolls, its lines flush.
				ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(style.Fill)).Children(func() {
					e := ui.Text(b.Text).Style(style.NoWrap(true), style.FontSize(size-3), style.LineHeight(1.1))
					rec.record(e, mdPart{kind: "art", lang: b.Lang, quoteDepth: quoteDepth, text: b.Text})
				})
			} else {
				// Tabs draw as nothing in a text: code keeps its indentation as spaces.
				// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				e := ui.Text(strings.ReplaceAll(b.Text, "\t", "    ")).Style(style.MaxWidth(style.Percent(100)), style.FontSize(size-3), style.LineHeight(1.5), style.TextColor(pal.fg))
				rec.record(e, mdPart{kind: "code", lang: b.Lang, quoteDepth: quoteDepth, text: b.Text})
			}
		})
	case "table":
		table(b.Rows, size, indent, rec, quoteDepth, onFile)
	case "rule":
		ui.Box().Style(style.Height(4))
	}
}

// spans is styled runs as text: bold, italic, code on a raised ground, struck, links that open.
func spans(ss []Span, onFile func(path, splitSide string)) ui.Element {
	pal := p()
	return ui.RichText(func() {
		for _, s := range ss {
			var e ui.Element
			if s.Href != "" {
				e = ui.Link(s.Text, s.Href)
			} else {
				e = ui.Text(s.Text)
			}
			if s.Bold {
				e.Style(style.FontWeight(style.Weight(strong)))
			}
			if s.Italic {
				e.Style(style.Italic(true))
			}
			if s.Strike {
				e.Style(style.Strikethrough(true))
			}
			if s.Code {
				e.Style(style.FontSize(size-1.5), style.TextColor(pal.mute), style.TextBackground(pal.recessed))
				if onFile != nil && s.Href == "" {
					if fp, _, ok := detectFilePath(s.Text); ok {
						e.Style(style.Cursor(style.CursorPointer)).Tooltip("Open · ⌥Click split right")
						onPress(e, func() {
							onFile(fp, clickSplit(e))
						})
					}
				}
			}
		}
	})
}

// table is as wide as its cells (each column up to 28 characters, wrapping beyond); a wide one
// scrolls sideways, and fades at the side more of it is.
func table(rows [][][]Span, size, indent float32, rec *copyRecorder, quoteDepth int, onFile func(path, splitSide string)) {
	pal := p()
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	widths := make([]float32, cols)
	for i := range widths {
		n := 3
		for _, r := range rows {
			if i < len(r) {
				l := 0
				for _, s := range r[i] {
					l += len([]rune(s.Text))
				}
				n = max(n, min(l, 28))
			}
		}
		widths[i] = float32(n)*(size-1)*0.58 + 16
	}
	tableID := 0
	if rec != nil {
		rec.nextTable++
		tableID = rec.nextTable
	}
	sc := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(style.Fill), style.MarginStart(indent))
	at := ui.NewScrollState()
	sc.TrackScroll(at).ContextMenu(func(m *ui.Menu) {
		if md := tableToMarkdown(rows); md != "" {
			m.Item("Copy table as Markdown").OnClick(func() {
				mygo.Clipboard.WriteText(md)
			})
		}
	}).DrawOver(func(pt *ui.Painter, r ui.Rect) {
		if at.X() < at.MaxX()-1 {
			x := r.X + r.W - 32
			pt.FillPathGradient((&ui.Path{}).MoveTo(x, r.Y).LineTo(r.X+r.W, r.Y).LineTo(r.X+r.W, r.Y+r.H).LineTo(x, r.Y+r.H).Close(),
				ui.LinearGradient{From: pal.bg.Alpha(0), To: pal.bg, Angle: 90})
		}
	})
	sc.Children(func() {
		ui.Column().Dividers(style.Rule{Width: 1, Color: pal.rule.Alpha(0.55)}).Children(func() {
			for r, row := range rows {
				e := ui.Row().Style(style.Align(style.Stretch))
				e.Children(func() {
					for i := range cols {
						var cell []Span
						if i < len(row) {
							cell = row[i]
						}
						w, ink := 400, pal.fg
						if r == 0 {
							w, ink = strong, pal.mute
						}
						// TODO(mygo 1.0): .Width(widths[i]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ce := spans(cell, onFile).Style(style.Width(widths[i]), style.Padding(6, 8), style.FontSize(size-1), style.FontWeight(style.Weight(w)), style.TextColor(ink))
						rec.record(ce, mdPart{kind: "cell", tableID: tableID, row: r, col: i, quoteDepth: quoteDepth, spans: cell})
					}
				})
			}
		})
	})
}

// interrupt is a plugin stopping the world: the only place red fills space. The word names who is
// asking; answer gets nil to dismiss it.
func (a *app) interrupt(ask Ask, answer func(*string)) {
	c := ui.Current()
	word, caption := "QUESTION", "A QUESTION FOR YOU"
	switch ask.Owner {
	case "permissions":
		word, caption = "APPROVAL", "APPROVAL REQUIRED"
	case "mitosis":
		word, caption = "PAIR", "PAIRING REQUEST"
	}
	ink := charcoal
	open := ui.NewSignal(true)
	ui.Watch(open.Get, func(v, _ bool) {
		if !v {
			answer(nil)
			a.bump()
		}
	})
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(rupture), ui.Animate(&ui.Transition{Animation: opening, Opacity: true}))
		panel.Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(rupture), style.Padding(c.TitleBar().Get().Height, 0, 0), ui.Animate(&ui.Transition{Animation: opening, Opacity: true}))
		// Framed in warning stripes, as an emergency is in Evangelion.
		hazard(14, rupture, ink)
		reply := func(v string) { answer(&v) }
		// A key answers only once the question has been on screen a moment, so typing meant for the
		// prompt cannot answer it; a pairing takes a click, after reading the fingerprint.
		if _, ok := a.asked[ask.ID]; !ok {
			a.asked[ask.ID] = time.Now()
		}
		armed := ask.Owner != "mitosis" && time.Since(a.asked[ask.ID]) > 800*time.Millisecond
		ui.Column().Style(style.Width(style.Fill), style.MaxWidth(900), style.Margin(0, style.AutoMargin), style.Grow(1)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Padding(16, margin)).Children(func() {
				label(ask.Owner).Style(style.Grow(1), style.TextColor(ink))
				ui.Text("waiting on you").Style(style.FontSize(labelSize), style.TextColor(ink))
			})
			rule(ink)
			squeeze := float32(1)
			if len(word) > 5 {
				squeeze = 0.6
			}
			ui.Column().Style(style.Padding(22, margin, 10), style.Gap(10)).Children(func() {
				// The word wipes in from the left, then its caption: a rare moment, so it may take its time.
				title := stretch(word, 150, ink, squeeze)
				wipe(title, reveal(title, ask.ID, 0), rupture)
				cap := label(caption).Style(style.TextColor(ink))
				// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
				cap.Style(ui.LiveOpacity(reveal(cap, ask.ID, 140*time.Millisecond)))
			})
			// Orb's prompts put the request on the first line and its evidence below.
			first, rest, _ := strings.Cut(ask.Title, "\n")
			ui.Text(first).Style(style.Padding(0, margin, 0, margin), style.FontSize(title+2), style.TextColor(ink))
			detail := strings.TrimSpace(strings.Join([]string{rest, ask.Message}, "\n"))
			if detail != "" {
				ui.ScrollView().Style(style.MaxHeight(220)).Children(func() {
					ui.Text(detail).Style(style.Padding(10, margin), style.FontSize(small+1), style.FontWeight(style.Weight(medium)), style.TextColor(ink)).Selectable()
				})
			}
			ui.Spacer()
			rule(ink)
			for i, choice := range ask.Choices {
				// Orb's own prompts lead with their key ("y approve once"); others get one.
				key, text := "", choice
				if len(choice) > 2 && choice[1] == ' ' && choice[0] >= 'a' && choice[0] <= 'z' {
					key, text = choice[:1], choice[2:]
				} else {
					key = map[string]string{"allow": "y", "deny": "n"}[choice]
					if key == "" && i < 9 {
						key = fmt.Sprint(i + 1)
					}
				}
				fg, bg := ink, style.Transparent
				if i == 0 {
					fg, bg = rupture, ink
				}
				row := ui.Row().Key(choice).Style(style.Width(style.Fill), style.Padding(14, 20), style.Background(bg)).Children(func() {
					ui.Text(key).Style(style.Width(36), style.FontWeight(style.Weight(strong)), style.TextColor(fg))
					ui.Text(text).Style(style.TextColor(fg))
				})
				choice := choice
				onPress(row, func() { reply(choice) })
				if armed {
					bindHotkey(panel, key, func() { reply(choice) })
				}
			}
			if ask.Free {
				ui.Row().Style(style.Width(style.Fill), style.Padding(16), style.Gap(8)).Children(func() {
					v := a.answer[ask.ID]
					vSig := a.strSig("ask:"+ask.ID, &v)
					submit := func() {
						val := vSig.Get()
						delete(a.answer, ask.ID)
						reply(val)
					}
					in := ui.TextInputBase(vSig).Placeholder("type an answer").OnChange(func() { a.answer[ask.ID] = vSig.Get() }).OnSubmit(submit)
					in.Style(style.Grow(1), style.Padding(12, 18), style.BorderWidth(1), style.BorderColor(ink), style.Radius(soft), style.TextColor(ink), style.PlaceholderColor(ink.Alpha(0.6))).AutoFocus()
					if btn("send", true, ink, rupture) {
						submit()
					}
				})
			}
			rule(ink)
			onPress(ui.Text("esc  ·  dismiss").Style(style.Padding(16), style.FontSize(labelSize), style.TextColor(ink)), func() {
				open.Set(false)
			})
		})
		hazard(14, rupture, ink)
	})
}

// bindHotkey binds the key of a choice while the panel shows: a letter or a digit.
func bindHotkey(panel ui.Element, key string, fn func()) {
	if len(key) != 1 {
		return
	}
	switch k := key[0]; {
	case k >= 'a' && k <= 'z':
		panel.OverlayShortcut(0, ui.KeyA+ui.Key(k-'a'), fn)
	case k >= '1' && k <= '9':
		panel.OverlayShortcut(0, ui.Key1+ui.Key(k-'1'), fn)
	}
}

// reasoning says each level in words.
var reasoning = map[string]string{"off": "no thinking", "minimal": "barely", "low": "light", "medium": "balanced", "high": "thorough", "xhigh": "very thorough", "max": "as long as it takes"}

// modelSheet: the model and its reasoning on top, every model below, those in use first, then
// grouped by provider and narrowed by search; the accounts of its provider on the machine it runs
// on. With no conversation (Home, Providers) it chooses the default new conversations start on,
// on its machine.
func (a *app) modelSheet(t *Tab) {
	o, pal := a.o, p()
	open := true
	home, def := t.ID == "", a.defaults[t.Peer]
	provider, name, _ := strings.Cut(t.Model, "/")
	if a.accountsOf != t.Peer {
		a.accountsOf, a.accounts = t.Peer, nil
		peer := t.Peer
		then(o, func(list []Account, err error) {
			if a.accountsOf == peer {
				a.accounts = list
			}
		}, "accounts", "machine", peer)
	}
	if a.providersOf != t.Peer {
		a.providersOf, a.providers = t.Peer, nil
		peer := t.Peer
		then(o, func(list []Provider, err error) {
			if a.providersOf == peer {
				a.providers = list
			}
		}, "providers", "machine", peer)
	}
	// Unique providers present in t.Models, in order.
	var modelProviders []string
	for _, id := range t.Models {
		if prov, _, ok := strings.Cut(id, "/"); ok && prov != "" && !slices.Contains(modelProviders, prov) {
			modelProviders = append(modelProviders, prov)
		}
	}
	if a.modelProvider != "" && !slices.Contains(modelProviders, a.modelProvider) {
		a.modelProvider = ""
	}
	body := func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Padding(12, 14, 0)).Children(func() {
			dot(pal.fg, 6, false, false)
			ui.Text(cmp.Or(name, "no model")).Style(style.FontSize(14), style.FontWeight(style.Weight(strong)), style.SingleLine(true), style.Shrink(1))
			if sub := strings.Join(nonEmpty(provider, map[bool]string{true: t.Where}[home]), " · "); sub != "" {
				// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(sub).Style(style.FontSize(11.5), style.TextColor(pal.meta), style.SingleLine(true), style.Shrink(1))
			}
			ui.Spacer()
			if !home && def != nil && t.Model != "" && t.Model != def.Model {
				if btn("make default", false, pal.fg, pal.bg) {
					a.makeDefault(t.Peer, t.Model, t.Thinking)
				}
			}
			if press(control(func() {
				// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("providers ›").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.mute))
			}).Tooltip("Connect and edit providers  " + keys(","))) {
				a.model, a.query, a.modelProvider = "", "", ""
				a.push(screen{kind: "providers", peer: t.Peer})
			}
		})
		pick := func(id string) {
			if home {
				a.makeDefault(t.Peer, id, "")
			} else {
				o.send("model", "tab", t.ID, "name", id)
			}
			a.model, a.query, a.modelProvider = "", "", ""
		}
		in := field(&a.query, "Search models", false)
		in.Style(style.Margin(10, 12, 6)).AutoFocus()
		if len(modelProviders) > 1 {
			ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(style.Fill), style.Padding(0, 12, 6)).Children(func() {
				ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					allOn := a.modelProvider == ""
					allChip := ui.Row().Key("mp:all").Style(style.Padding(3, 8), style.Radius(6))
					if allOn {
						allChip.Style(style.Background(pal.recessed))
					} else {
						hover(allChip, pal.hover)
					}
					allChip.Children(func() {
						// TODO(mygo 1.0): .FontWeight(map[bool]int{true: medium, false: 400}[allOn]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontWeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .TextColor(map[bool]style.Color{true: pal.fg, false: pal.meta}[allOn]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text("all").Style(style.FontSize(11.5), style.FontWeight(style.Weight(map[bool]int{true: medium, false: 400}[allOn])), style.TextColor(map[bool]style.Color{true: pal.fg, false: pal.meta}[allOn]), style.SingleLine(true))
					})
					if press(allChip) {
						a.modelProvider = ""
					}
					for _, prov := range modelProviders {
						prov := prov
						on := a.modelProvider == prov
						var sub string
						var low bool
						for _, acc := range a.accounts {
							if acc.Provider == prov && acc.Active {
								if len(acc.Windows) > 0 {
									win := slices.MinFunc(acc.Windows, func(p, q Window) int { return int(p.Left - q.Left) })
									sub = fmt.Sprintf("%d%%", int(math.Round(win.Left)))
									low = win.Left < 15
								} else if acc.Name != "" {
									sub = acc.Name
								}
								break
							}
						}
						chip := ui.Row().Key("mp:"+prov).Style(style.Padding(3, 8), style.Gap(5), style.Radius(6), style.Align(style.Center))
						if on {
							chip.Style(style.Background(pal.recessed))
						} else {
							hover(chip, pal.hover)
						}
						chip.Children(func() {
							// TODO(mygo 1.0): .FontWeight(map[bool]int{true: medium, false: 400}[on]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontWeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .TextColor(map[bool]style.Color{true: pal.fg, false: pal.mute}[on]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(prov).Style(style.FontSize(11.5), style.FontWeight(style.Weight(map[bool]int{true: medium, false: 400}[on])), style.TextColor(map[bool]style.Color{true: pal.fg, false: pal.mute}[on]), style.SingleLine(true))
							if sub != "" {
								// TODO(mygo 1.0): .TextColor(map[bool]style.Color{true: rupture, false: pal.meta}[low]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(sub).Style(style.FontSize(10.5), style.TextColor(map[bool]style.Color{true: rupture, false: pal.meta}[low]), style.SingleLine(true))
							}
						})
						if press(chip) {
							if on {
								a.modelProvider = ""
							} else {
								a.modelProvider = prov
							}
						}
					}
				})
			})
		}
		models := t.Models
		if a.modelProvider != "" {
			prefix := a.modelProvider + "/"
			models = make([]string, 0, len(t.Models))
			for _, id := range t.Models {
				if strings.HasPrefix(id, prefix) {
					models = append(models, id)
				}
			}
		}
		q := strings.TrimSpace(a.query)
		var visible []string
		var used []string
		if q != "" {
			visible = fuzzyFilterModels(models, q)
		} else {
			use := func(id string) {
				if slices.Contains(models, id) && !slices.Contains(used, id) {
					used = append(used, id)
				}
			}
			if def != nil {
				use(def.Model)
			}
			for _, x := range o.state.Tabs {
				if x.Peer == t.Peer {
					use(x.Model)
				}
			}
			visible = append(visible, used...)
			for _, id := range models {
				if !slices.Contains(used, id) {
					visible = append(visible, id)
				}
			}
		}
		in.OnChange(func() {
			a.modelPick = 0
			a.bump()
		})
		a.modelPick = clampIndex(a.modelPick, len(visible))
		in.OnSubmit(func() {
			if len(visible) > 0 {
				pick(visible[a.modelPick])
				a.bump()
			}
		})
		moveModel := func(delta int) {
			if len(visible) > 0 {
				a.modelPick = (a.modelPick + delta + len(visible)) % len(visible)
			}
		}
		shiftReasoning := func(delta int) {
			if len(t.Levels) < 2 {
				return
			}
			curIdx := slices.Index(t.Levels, t.Thinking)
			if curIdx < 0 {
				curIdx = 0
			}
			nextLvl := t.Levels[(curIdx+delta+len(t.Levels))%len(t.Levels)]
			if home {
				a.makeDefault(t.Peer, "", nextLvl)
			} else {
				o.send("thinking", "tab", t.ID, "name", nextLvl)
			}
		}
		ui.Shortcut(0, ui.KeyDown, func() { moveModel(1); a.bump() })
		ui.Shortcut(0, ui.KeyUp, func() { moveModel(-1); a.bump() })
		ui.Shortcut(ui.Ctrl, ui.KeyN, func() { moveModel(1); a.bump() })
		ui.Shortcut(ui.Ctrl, ui.KeyP, func() { moveModel(-1); a.bump() })
		ui.Shortcut(ui.Shift, ui.KeyTab, func() { shiftReasoning(1); a.bump() })
		if q == "" {
			ui.Shortcut(0, ui.KeyLeft, func() { shiftReasoning(-1); a.bump() })
			ui.Shortcut(0, ui.KeyRight, func() { shiftReasoning(1); a.bump() })
		}
		ui.Shortcut(0, ui.KeyEscape, func() { a.model, a.query, a.modelProvider = "", "", ""; a.bump() })
		modelRow := func(idx int, key, short, prov, id string) {
			isDef := def != nil && id == def.Model
			chosen := id == t.Model
			row := hover(ui.Row().Key(key).Style(style.Width(style.Fill), style.Padding(8, 12), style.Radius(8), style.Gap(10), style.Align(style.Center)), pal.hover)
			if idx == a.modelPick {
				row.Style(style.Background(pal.raised))
			}
			row.OnHover(func(in bool) {
				if in {
					a.modelPick = idx
					a.bump()
				}
			})
			row.Children(func() {
				w := 400
				if chosen {
					w = strong
				}
				ui.Text(short).Style(style.Grow(1), style.Basis(0), style.FontWeight(style.Weight(w)), style.SingleLine(true)).Tooltip(short)
				note := strings.Join(nonEmpty(prov, map[bool]string{true: "default"}[isDef]), " · ")
				if note != "" {
					label(note).Style(style.TextColor(pal.meta))
				}
				if chosen {
					dot(pal.fg, 6, false, false)
				}
			})
			onPress(row, func() {
				pick(id)
				a.bump()
			})
		}
		ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(300), style.Shrink(1), style.Padding(0, 4, 4)).Children(func() {
			if q != "" {
				for idx, id := range visible {
					prov, short, hasSlash := strings.Cut(id, "/")
					if !hasSlash {
						short, prov = id, ""
					}
					modelRow(idx, "q:"+id, short, prov, id)
				}
				if len(visible) == 0 && len(models) > 0 {
					label("no matching models").Style(style.TextColor(pal.meta), style.Padding(10, 12))
				}
			} else {
				var last string
				idx := 0
				for _, id := range used {
					if last != "in use" {
						last = "in use"
						label("in use").Style(style.TextColor(pal.meta), style.Padding(10, 12, 2))
					}
					prov, short, hasSlash := strings.Cut(id, "/")
					if !hasSlash {
						short, prov = id, ""
					}
					modelRow(idx, "in use:"+id, short, prov, id)
					idx++
				}
				for _, id := range models {
					if slices.Contains(used, id) {
						continue
					}
					group, short, hasSlash := strings.Cut(id, "/")
					if !hasSlash {
						group, short = "models", id
					}
					if group != last {
						last = group
						label(group).Style(style.TextColor(pal.meta), style.Padding(10, 12, 2))
					}
					modelRow(idx, group+":"+id, short, "", id)
					idx++
				}
			}
			if len(t.Models) == 0 {
				label(map[bool]string{true: "no model: connect a provider", false: "reading models…"}[t.Loaded]).Style(style.TextColor(pal.meta), style.Padding(10, 12))
			}
		})
		a.accountsOn(t, cmp.Or(a.modelProvider, provider))
		// Reasoning is what changes most often: it sits last.
		if len(t.Levels) > 0 {
			rule(pal.rule)
			ui.Column().Style(style.Width(style.Fill), style.Padding(10, 16, 14)).Children(func() {
				ui.Row().Style(style.Width(style.Fill)).Children(func() {
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					label("reasoning").Style(style.Grow(1), style.TextColor(pal.meta))
					// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(cmp.Or(reasoning[t.Thinking], t.Thinking)).Style(style.FontSize(small), style.TextColor(pal.mute))
				})
				ui.Row().Style(style.Width(style.Fill), style.Padding(3), style.Gap(3), style.Radius(8), style.Background(pal.recessed), style.BorderWidth(1), style.BorderColor(pal.rule), style.Margin(8, 0, 0)).Children(func() {
					for _, l := range t.Levels {
						l := l
						on := l == t.Thinking
						bg := map[bool]style.Color{true: pal.fg, false: style.Transparent}[on]
						ink := map[bool]style.Color{true: pal.bg, false: pal.fg}[on]
						seg := ui.Row().Key(l).Style(style.Grow(1), style.Basis(0), style.Padding(7, 0, 7, 0), style.Radius(6), style.Justify(style.Center), style.Align(style.Center), style.Background(bg), ui.Animate(&ui.Transition{Animation: pressing, Colors: true}))
						seg.Children(func() {
							ui.Text(strings.NewReplacer("minimal", "min", "medium", "med").Replace(l)).Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(ink), style.SingleLine(true))
						})
						onPress(seg, func() {
							if home {
								a.makeDefault(t.Peer, t.Model, l)
							} else {
								o.send("thinking", "tab", t.ID, "name", l)
							}
							a.bump()
						})
					}
				})
			})
		}
	}
	closeModel := func() {
		a.model, a.query, a.modelProvider = "", "", ""
		a.restorePromptFocus()
	}
	// Over a screen (Providers) no prompt box shows to open out of: the sheet is a dialog there.
	if len(a.stack) > 0 {
		modal(&open, 420, body, closeModel)
	} else {
		popover(&a.active.modelAt, &open, 400, a.keyed, body, closeModel) // opened by a key, it shows at once
	}
	if !open {
		a.model, a.query, a.modelProvider = "", "", ""
		a.restorePromptFocus()
	}
}

// accountsOn lists the accounts the model's provider has on the machine the session runs on, as
// that machine lists them: the one in use marked, the others a click away with what their plans
// have left.
func (a *app) accountsOn(t *Tab, provider string) {
	pal := p()
	var mine []Account
	for _, x := range a.accounts {
		if x.Provider == provider {
			mine = append(mine, x)
		}
	}
	if len(mine) == 0 {
		return
	}
	rule(pal.rule)
	ui.Column().Style(style.Width(style.Fill), style.Padding(10, 16, 6)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			label(strings.Join(nonEmpty("account", provider, t.Where), " · ")).Style(style.Grow(1), style.TextColor(pal.meta))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if press(control(func() {
				// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("+ sign in").Style(style.FontSize(11), style.FontWeight(style.Weight(medium)), style.TextColor(pal.mute))
			}).Tooltip("Sign in or manage accounts")) {
				a.model, a.query, a.modelProvider = "", "", ""
				a.push(screen{kind: "providers", peer: t.Peer})
			}
		})
		for _, x := range mine {
			x := x
			row := ui.Row().Key("acc:"+x.Provider+":"+x.ID).Style(style.Width(style.Fill), style.Padding(6, 4), style.Gap(8), style.Radius(6), style.Align(style.Center))
			if !x.Active {
				hover(row, pal.hover)
			}
			row.Children(func() {
				ink, w := pal.rule, 400
				if x.Active {
					ink, w = pal.fg, strong
				}
				dot(ink, 8, false, false)
				ui.Text(x.Name).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(13.5), style.FontWeight(style.Weight(w)), style.SingleLine(true))
				if x.Plan != "" {
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(x.Plan).Style(style.FontSize(11), style.TextColor(pal.meta), style.SingleLine(true))
				}
				if len(x.Windows) > 0 {
					win := slices.MinFunc(x.Windows, func(p, q Window) int { return int(p.Left - q.Left) })
					qInk := pal.meta
					if win.Left < 15 {
						qInk = rupture
					}
					quota := fmt.Sprintf("%d%% left", int(math.Round(win.Left)))
					if win.Resets > 0 {
						quota += " · " + resetsAt(win.Resets)
					}
					// TODO(mygo 1.0): .TextColor(qInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(quota).Style(style.FontSize(11.5), style.TextColor(qInk), style.SingleLine(true))
				}
			})
			if !x.Active && press(row) {
				peer := t.Peer
				then(a.o, func(_ struct{}, err error) {
					if err != nil {
						a.say(err.Error())
					}
					a.accountsOf = "" // read them again in place
					a.readDefault(peer, func(d *Tab) { a.defaults[peer] = d })
				}, "account", "machine", peer, "provider", x.Provider, "account", x.ID)
			}
		}
	})
}
