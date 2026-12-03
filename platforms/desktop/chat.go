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

func reading(c *ui.Context) ui.Element {
	return ui.Column(c).FillWidth().MaxWidth(column).Margin(0, ui.Auto)
}

func (a *app) chat(c *ui.Context, t *Tab) {
	a.strip(c, t)
	a.conversation(c, t)
}

func (a *app) conversation(c *ui.Context, t *Tab) {
	o, pal := a.o, p(c)
	pane := ui.Column(c.Key("in:" + t.ID)).Grow(1).Basis(0).FillWidth().Transition(a.entering)
	pane.Children(func() {
		if !t.Acting {
			delete(a.dismissedBlue, t.ID)
		} else if !a.dismissedBlue[t.ID] {
			patternBlue(c, func() { o.send("abort", "tab", t.ID) }, func() {
				if a.dismissedBlue == nil {
					a.dismissedBlue = map[string]bool{}
				}
				a.dismissedBlue[t.ID] = true
			})
		}
		tt := turns(o.rows[t.ID])
		// A List takes one state: a second tile showing it (a layout saved so) scrolls on its own.
		key := t.ID
		if x := a.building; x != nil && a.showing(t.ID) != x {
			key += fmt.Sprintf("@%p", x)
		}
		ls := a.lists[key]
		if ls == nil {
			ls = &ui.ListState{FollowEnd: true, FollowAnimation: &moving}
			a.lists[key] = ls
		}
		// Older messages load above; the ones read so far stay where they are.
		head := 0
		if t.Earlier {
			head = 1
		}
		ls.Key = func(i int) any {
			switch {
			case i < head:
				return "earlier"
			case i-head < len(tt):
				return tt[i-head][0].Key
			}
			return "end"
		}
		ui.List(c, ls, head+len(tt)+1, func(i int) {
			switch {
			case i < head:
				e := reading(c).PaddingY(12).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "earlier messages").FontSize(small).FontWeight(medium).TextColor(pal.meta)
				})
				if press(e) {
					o.send("earlier", "tab", t.ID)
				}
			case i-head < len(tt):
				a.turn(c, tt[i-head], i == head, t)
			default:
				// Room under the last message: blinking caret while streaming, or quiet pulsing
				// "working…" when a turn is busy before streaming output starts.
				rows := o.rows[t.ID]
				lastLive := len(rows) > 0 && rows[len(rows)-1].Live
				reading(c).Height(40).Padding(6, margin, 0).Children(func() {
					switch {
					case t.Streaming:
						caret(c)
					case t.Busy && !t.Streaming && !lastLive:
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							telemetryLoader(c, pal.fg, 14, 11)
							ui.Text(c, cmp.Or(strings.TrimSpace(t.Status), "working…")).FontSize(small).TextColor(pal.meta)
						})
					}
				})
			}
		}).Grow(1).Basis(0).FillWidth().Justify(ui.End).Margin(0, 0, 6, 0)
		switch {
		case len(tt) > 0:
		case !t.Loaded:
			a.pending(c)
		case t.Busy:
			ui.Row(c).Gap(8).AlignItems(ui.Center).Attach(ui.AnchorCenter, ui.AnchorCenter).Children(func() {
				telemetryLoader(c, pal.fg, 16, 12)
				label(c, "working…").TextColor(pal.meta)
			})
		case t.Asleep:
			label(c, "asleep · a message wakes it").TextColor(pal.meta).Attach(ui.AnchorCenter, ui.AnchorCenter)
		default:
			ui.Column(c).AlignItems(ui.Center).Gap(10).Attach(ui.AnchorCenter, ui.AnchorCenter).Children(func() {
				ui.Icon(c, ordalie).Size(26, 26).TextColor(pal.rule)
				label(c, "ready").TextColor(pal.meta)
			})
		}
		var visibleSlots []Slot
		for _, s := range t.Slots {
			if strings.ContainsFunc(ansi.ReplaceAllString(strings.Join(s.Lines, ""), ""), func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
				visibleSlots = append(visibleSlots, s)
			}
		}
		if t.Status != "" || len(visibleSlots) > 0 {
			reading(c.Key("slots:"+t.ID)).Padding(0, 0, 6).Gap(2).Children(func() {
				if t.Status != "" {
					ui.Text(c, t.Status).Padding(2, margin+6).FontSize(small).TextColor(pal.meta)
				}
				// What its plugins show beside it: the task list, a status, the last notice.
				for _, s := range visibleSlots {
					ink := pal.meta
					if s.Alarm {
						ink = rupture
					}
					a.folded(c.Key(s.Key), strings.Join(s.Lines, "\n"), ink).PaddingX(margin + 6)
				}
			})
		}
		a.liveActivityBar(c, t)
		a.promptBox(c, t, "Message…")
		a.dropOverlay(c, pane)
	})
	a.handleDroppedFiles(pane, t.ID, t.Peer)
}

// strip is the conversation's whisper-quiet 26px telemetry strip: monochrome loader + status when
// working, compact context/plan percentages, and the >_ terminal toggle.
func (a *app) strip(c *ui.Context, t *Tab) {
	pal := p(c)
	ui.Row(c).FillWidth().Height(26).Padding(0, margin).Gap(10).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.rule.Alpha(0.45)).Children(func() {
		ui.Row(c).Grow(1).Basis(0).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
			if t.Busy {
				status := cmp.Or(tabBusyLabel(*t, a.o.rows[t.ID]), "working")
				telemetryLoader(c, pal.fg, 12, 9)
				ui.Text(c, status).MaxWidth(220).FontSize(11).FontWeight(medium).TextColor(pal.mute).SingleLine()
			}
		})
		if t.Context > 0 {
			ink := pal.meta
			if t.Context > 0.8 {
				ink = rupture
			}
			ctxRow := ui.Row(c).Shrink(0).Children(func() {
				ui.Textf(c, "%d%%", int(math.Round(t.Context*100))).FontSize(11).TextColor(ink).SingleLine()
			})
			if press(ctxRow.Tooltip("Context window in use · click for details")) {
				a.contextInfo(t)
			}
		}
		if t.Usage != nil && len(t.Usage.Windows) > 0 {
			w := slices.MinFunc(t.Usage.Windows, func(x, y Window) int { return int(x.Left - y.Left) })
			ink := pal.meta
			if w.Left < 15 {
				ink = rupture
			}
			left := fmt.Sprintf("%s %d%%", w.Name, int(math.Round(w.Left)))
			limit := ui.Row(c).Shrink(0).Children(func() {
				ui.Text(c, left).FontSize(11).TextColor(ink).SingleLine()
			})
			if press(limit.Tooltip("Plan window remaining · click for details")) {
				a.usage(t)
			}
		}
		term := ui.Row(c).Padding(2, 6).Radius(soft).Shrink(0).AlignItems(ui.Center).Children(func() {
			feather(c, icTerminal, 13, pal.mute)
		}).Tooltip("Terminal  " + keys("J"))
		if a.hasTerminal(t.ID) {
			term.Background(pal.raised)
		}
		if press(term) {
			a.terminalOf(t.ID)
		}
	})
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
func patternBlue(c *ui.Context, stop, dismiss func()) {
	hazard(c, 6, blue, texte.Alpha(0.5))
	ui.Column(c).FillWidth().Background(blue).Padding(14, margin).Children(func() {
		stretch(c, "PATTERN BLUE", 30, texte, 1)
		label(c, "パターン青 · ANOTHER ORB IS DRIVING").TextColor(texte.Alpha(0.75)).MarginY(6)
		ui.Row(c).FillWidth().MarginY(10).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "A peer is prompting this computer").Grow(1).FontWeight(medium).TextColor(texte)
			if btn(c, "stop", true, texte, blue) {
				stop()
			}
			if btn(c, "dismiss", false, texte.Alpha(0.85), blue) {
				dismiss()
			}
		})
	})
}

// caret blinks, off then on, each half of its period; painted, it draws a frame at each change only.
func caret(c *ui.Context) {
	const half = 530 * time.Millisecond
	ui.Box(c).Size(size*0.55, size*1.1).Draw(func(p *ui.Painter, r ui.Rect) {
		at := time.Duration(p.Now().UnixNano()) % (2 * half)
		if at >= half {
			p.Fill(r, rupture, 0)
			at -= half
		}
		p.After(half - at)
	})
}

// pending says what the tile shows is on its way: a dot breathing in its middle, once the tile has
// waited 150 ms, so what comes at once never flashes it.
func (a *app) pending(c *ui.Context) {
	if wait := 150*time.Millisecond - time.Since(a.building.since); wait > 0 {
		c.After(wait)
		return
	}
	pal := p(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Attach(ui.AnchorCenter, ui.AnchorCenter).Children(func() {
		dot(c, pal.meta, 6, true, false)
		label(c, "loading").TextColor(pal.meta)
	})
}

// copyButton draws a quiet "copy" trigger (unselectable so drag-selection skips it)
// that flashes "copied" for 1.2s after writing trimmed text to the clipboard.
func copyButton(c *ui.Context, text string) {
	pal := p(c)
	until := ui.Local(ui.Box(c).Width(0).Height(0), "copiedUntil", func() time.Time { return time.Time{} })
	copied := !until.IsZero() && time.Now().Before(*until)
	if copied {
		c.After(time.Until(*until))
	}
	ic, caption, ink := icCopy, "copy", pal.meta
	if copied {
		ic, caption, ink = icCheck, "copied", pal.fg
	}
	btn := ui.Row(c).Gap(4).AlignItems(ui.Center).Unselectable().Children(func() {
		feather(c, ic, 12, ink)
		ui.Text(c, caption).FontSize(labelSize).TextColor(ink)
	})
	if press(btn) {
		mygo.Clipboard.WriteText(strings.TrimSpace(text))
		*until = time.Now().Add(1200 * time.Millisecond)
		c.After(1200 * time.Millisecond)
	}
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
func (a *app) turn(c *ui.Context, rows []Row, first bool, t *Tab) {
	pal := p(c)
	if len(rows) == 1 && rows[0].Kind == "you" {
		you := rows[0]
		top := float32(28)
		if first {
			top = 12
		}
		editing := you.EntryID != "" && a.editingTab == t.ID && a.editingEntry == you.EntryID
		youEl := reading(c).Padding(top, margin, 16, 48).Gap(6).AlignItems(ui.End).Selectable()
		youEl.ContextMenu(func(m *ui.Menu) {
			if you.EntryID != "" && m.Item("Edit message").Chosen() {
				a.startEditMessage(t.ID, you.EntryID, you.Text)
			}
			if strings.TrimSpace(you.Text) != "" && m.Item("Copy message").Chosen() {
				mygo.Clipboard.WriteText(you.Text)
			}
		}).Children(func() {
			if you.Via != "" {
				ui.Text(c, "from a peer").FontSize(labelSize).TextColor(blue).Unselectable()
			}
			a.pictures(c, you.Images, t)
			if editing {
				ui.Column(c.Key("edit:"+you.EntryID)).FillWidth().MaxWidth(560).Padding(8, 10).Gap(6).Radius(8).Background(pal.recessed).Border(1, pal.fg.Alpha(0.45)).Unselectable().Children(func() {
					ed := ui.TextAreaBase(c.Key("edit-in:"+you.EntryID), &a.editingText).Lines(1, 8).FillWidth().FontSize(size).TextColor(pal.fg)
					if a.editingFocus {
						ed.AutoFocus()
						a.editingFocus = false
					}
					ed.OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape {
							a.cancelEditMessage()
							return true
						}
						if k.Key == ui.KeyEnter && k.Mods == 0 {
							a.submitEditMessage()
							return true
						}
						return false
					})
					ui.Row(c).FillWidth().Gap(6).Justify(ui.End).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "↩ send · ⇧↩ newline · esc cancel").Grow(1).FontSize(11).TextColor(pal.meta)
						cancelBtn := hover(ui.Row(c.Key("edit-cancel")).Padding(3, 8).Radius(6).Border(1, pal.rule), pal.hover).Children(func() {
							ui.Text(c, "Cancel").FontSize(12).TextColor(pal.mute)
						})
						if press(cancelBtn) {
							a.cancelEditMessage()
						}
						sendBtn := hover(ui.Row(c.Key("edit-send")).Padding(3, 10).Radius(6).Background(pal.fg), pal.fg.Alpha(0.85)).Children(func() {
							ui.Text(c, "Send").FontSize(12).FontWeight(medium).TextColor(pal.bg)
						})
						if press(sendBtn) {
							a.submitEditMessage()
						}
					})
				})
			} else if strings.TrimSpace(you.Text) != "" {
				bubble := tokensForTab(c, you.Text, func(p, splitSide string) {
					if full := resolveFilePath(t.CWD, p); full != "" {
						a.openFile(t.Peer, full, splitSide)
					}
				}).MaxWidthPercent(100).Padding(9, 13).Radius(8).Background(pal.recessed).Border(1, pal.rule.Alpha(0.55)).FontSize(size)
				if you.EntryID != "" && bubble.DoubleClicked() {
					a.startEditMessage(t.ID, you.EntryID, you.Text)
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
				ui.Row(c.Key("br:" + you.EntryID)).Gap(4).AlignItems(ui.Center).Unselectable().Children(func() {
					prevBtn := hover(ui.Row(c.Key("br-prev")).Padding(1, 6).Radius(4), pal.hover).Children(func() {
						ui.Text(c, "‹").FontSize(12).TextColor(pal.meta)
					})
					if press(prevBtn) {
						a.rotateBranch(t.ID, you.Branches[prevIdx])
					}
					ui.Textf(c, "%d / %d", cur+1, len(you.Branches)).FontSize(11).TextColor(pal.meta)
					nextBtn := hover(ui.Row(c.Key("br-next")).Padding(1, 6).Radius(4), pal.hover).Children(func() {
						ui.Text(c, "›").FontSize(12).TextColor(pal.meta)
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
	turnEl := reading(c).Padding(4, margin, 8).Gap(8).Selectable()
	turnEl.CopyData(rec.copyData).ContextMenu(func(m *ui.Menu) {
		if md := turnToMarkdown(rows); md != "" {
			if m.Item("Copy message as Markdown").Chosen() {
				mygo.Clipboard.WriteText(md)
			}
		}
	}).Children(func() {
		for _, r := range rows {
			switch r.Kind {
			case "md":
				if r.Block != nil {
					markdown(c.Key(r.Key), *r.Block, size, pal.fg, rec, 0, onFile)
				}
			case "run":
				ui.Column(c.Key(r.Key)).FillWidth().Unselectable().Children(func() {
					if len(r.Actions) == 1 {
						a.action(c, r.Actions[0], t)
					} else {
						a.worked(c, r, t)
					}
					// What the tools showed the model stays in view, even while their run is folded.
					a.pictures(c, r.Images, t)
				})
			case "peer":
				if r.Exchange != nil {
					a.peerExchange(c.Key(r.Key), r, t)
				}
			case "note":
				ink := pal.meta
				if r.Alarm {
					ink = rupture
				}
				a.folded(c.Key(r.Key), r.Text, ink)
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
func (a *app) peerExchange(c *ui.Context, r Row, t *Tab) {
	ex := r.Exchange
	pal := p(c)
	accent := pal.meta
	if ex.Scope == "peer" {
		accent = hue(c, a.o.hue(ex.Peer), blue)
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
	ui.Column(c).FillWidth().Padding(7, 10).Radius(pane).Background(pal.recessed).Border(1, border).Gap(4).Unselectable().Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			if ex.Scope == "peer" {
				dot(c, accent, 5, ex.Live, false)
			}
			ui.Text(c, arrow).FontSize(labelSize).FontWeight(700).TextColor(pal.meta)
			who := ui.Text(c, ex.Who).FontSize(labelSize).FontWeight(700).TextColor(pal.fg).Ellipsis("…")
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
			ui.Box(c).Grow(1)
			if ex.Status != "" {
				ink := pal.meta
				if ex.Failed {
					ink = rupture
				} else if ex.Live {
					ink = pal.fg
				}
				ui.Text(c, ex.Status).FontSize(11).TextColor(ink)
			}
		})
		if strings.TrimSpace(ex.Text) != "" {
			ui.Text(c, ex.Text).FontSize(13).TextColor(pal.fg)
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
			toggle := ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, "←").FontSize(12).TextColor(pal.meta)
				ui.Text(c, preview).FontSize(12).TextColor(pal.meta).Ellipsis("…")
			})
			if press(toggle) {
				a.expanded[rowKey] = !open
			}
			if open {
				ui.Column(c).FillWidth().Padding(8, 10).Radius(pane).Background(pal.recessed).Gap(4).Transition(fold).Children(func() {
					if ex.Steps != "" {
						ui.Text(c, ex.Steps).FontSize(11).TextColor(pal.meta)
					}
					if ex.Reply != "" {
						ui.Text(c, ex.Reply).FontSize(12).TextColor(pal.fg)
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

// fold opens and closes what a line holds: its height and its ink together, in 200 ms.
var fold = ui.ElementTransition{Enter: &ui.Motion{Collapse: true}, Exit: &ui.Motion{Collapse: true}, Animation: &opening}

// worked folds a run of actions into one line, as the TUI folds exploration, naming what runs now;
// it opens to the actions.
func (a *app) worked(c *ui.Context, r Row, t *Tab) {
	pal := p(c)
	rowKey := t.ID + "\x00" + r.Key
	open := a.expanded[rowKey]
	ui.Column(c).FillWidth().Children(func() {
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
		if press(actionLine(c, verb, r.What+now, result, r.Live, r.Failed > 0, &open)) {
			a.expanded[rowKey] = !open
		}
		if open {
			ui.Column(c).FillWidth().MarginStart(5).PaddingStart(11).BorderWidth(0, 0, 0, 1).BorderColor(pal.rule).Transition(fold).Children(func() {
				for _, x := range r.Actions {
					a.action(c.Key(x.Key), x, t)
				}
			})
		}
	})
}

// action is a thought or a tool call: one line that opens into a quiet, height-capped scrollable
// tray holding its full text, diff, or command and output.
func (a *app) action(c *ui.Context, x Action, t *Tab) {
	pal := p(c)
	key := t.ID + "\x00" + x.Key
	open := a.expanded[key]
	ui.Column(c).FillWidth().Children(func() {
		line := actionLine(c, x.Verb, x.Target, x.Result, x.Live, x.Failed, &open)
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
		ui.Column(c).FillWidth().Margin(4, 0, 4, 16).Radius(pane).Background(bg).Clip().Transition(fold).ContextMenu(func(m *ui.Menu) {
			if strings.TrimSpace(copyPayload) != "" && m.Item("Copy output").Chosen() {
				mygo.Clipboard.WriteText(copyPayload)
			}
		}).Children(func() {
			ui.Scroll(c).FillWidth().MaxHeight(260).Padding(10, 12).Selectable().Children(func() {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					if x.Verb == "thought" {
						ui.Text(c, cmp.Or(d["text"], "…")).FontSize(size - 2).TextColor(pal.mute)
						return
					}
					// An edit shows what it changed: muted ink over a soft tint per added/removed line.
					if diff := strings.TrimRight(d["diff"], "\n"); diff != "" {
						ui.Column(c).FillWidth().Gap(1).Children(func() {
							for i, l := range strings.Split(diff, "\n") {
								ink := pal.meta
								row := ui.Row(c.Key(strconv.Itoa(i))).FillWidth().Padding(1, 6).Radius(soft)
								switch {
								case strings.HasPrefix(l, "+"):
									ink = hue(c, 5, pal.mute)
									row.Background(ink.Alpha(0.10))
								case strings.HasPrefix(l, "-"):
									ink = rupture
									row.Background(rupture.Alpha(0.10))
								}
								row.Children(func() {
									ui.Text(c, l).FontSize(12).TextColor(ink)
								})
							}
						})
						return
					}
					if args := d["args"]; args != "" {
						if !strings.HasPrefix(args, "$ ") && x.Verb != "write" {
							label(c, "input").TextColor(pal.meta).Unselectable()
						}
						ui.Text(c, args).MaxWidthPercent(100).FontSize(12).TextColor(pal.mute)
						ui.Box(c).FillWidth().Height(1).Margin(2, 0).Background(pal.rule.Alpha(0.6))
					}
					out, ink := d["output"], pal.mute
					if d == nil {
						out = "…"
					}
					if x.Failed {
						ink = rupture
					}
					ui.Text(c, out).MaxWidthPercent(100).FontSize(12).TextColor(ink)
				})
			})
		})
	})
}

// folded is a long note or error folded to three lines; a click opens it.
func (a *app) folded(c *ui.Context, text string, ink ui.Color) ui.Element {
	e := ui.Text(c, ansi.ReplaceAllString(text, "")).MaxWidthPercent(100).FontSize(small + 1).TextColor(ink)
	open := ui.Local(e, "open", func() bool { return false })
	if !*open {
		e.MaxLines(3)
	}
	if press(e) {
		*open = !*open
	}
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

func tokens(c *ui.Context, text string) ui.Element {
	return tokensForTab(c, text, nil)
}

func tokensForTab(c *ui.Context, text string, onFile func(path, splitSide string)) ui.Element {
	pal := p(c)
	return ui.RichText(c).Children(func() {
		at := 0
		for _, m := range tokenPattern.FindAllStringSubmatchIndex(text, -1) {
			start, end := m[2], m[3]
			if start < 0 {
				start, end = m[4], m[5]
			}
			if start > at {
				ui.Text(c, text[at:start])
			}
			raw := text[start:end]
			switch {
			case strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://"):
				u, trail := trimURLTrailing(raw)
				ui.Link(c, u, u)
				if trail != "" {
					ui.Text(c, trail)
				}
			case raw[0] == '/':
				ui.Text(c, raw).TextColor(pal.bg).TextBackground(pal.fg)
			default:
				el := ui.Text(c, raw).Underline()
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
			ui.Text(c, text[at:])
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
func (a *app) pictures(c *ui.Context, refs []string, t *Tab) {
	if len(refs) == 0 {
		return
	}
	ui.ScrollHorizontal(c).FillWidth().Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			for _, ref := range refs {
				if press(a.picture(c.Key(ref), ref, t.ID, 384).Height(112).Radius(soft).Clip()) {
					all := conversationImages(a.o.rows[t.ID])
					idx := slices.Index(all, ref)
					if idx < 0 {
						all = []string{ref}
						idx = 0
					}
					a.viewing = [2]string{ref, t.ID}
					a.viewRefs = all
					a.viewIndex = idx
				}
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
func (a *app) picture(c *ui.Context, ref, tab string, px int) ui.Element {
	key := fmt.Sprint(ref, ":", px)
	if b := a.pics[key]; b != nil {
		return ui.Image(c, b)
	}
	a.ensurePicture(ref, tab, px)
	return ui.Box(c).Size(96, 96).Background(p(c).raised)
}

// viewerPicture displays the full-resolution 2048px image when ready, falling back immediately to
// the cached 384px thumbnail while 2048px loads.
func (a *app) viewerPicture(c *ui.Context, ref, tab string) ui.Element {
	a.ensurePicture(ref, tab, 2048)
	if b := a.pics[fmt.Sprint(ref, ":", 2048)]; b != nil {
		return ui.Image(c, b)
	}
	if thumb := a.pics[fmt.Sprint(ref, ":", 384)]; thumb != nil {
		return ui.Image(c, thumb)
	}
	return ui.Box(c).Size(96, 96).Background(p(c).raised)
}

// viewer shows an image whole, fetched at the window's size; a click or Escape closes it, and
// ArrowLeft/ArrowRight or prev/next controls step through all images in the conversation.
func (a *app) viewer(c *ui.Context) {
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
		}
	}
	if len(refs) > 1 {
		c.OnShortcut(0, ui.KeyLeft, func() { step(-1) })
		c.OnShortcut(0, ui.KeyRight, func() { step(1) })
	}

	open := true
	ui.DialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.92))
		panel.FillWidth().FillHeight().Padding(24)
		ui.Column(c).Fill().Gap(12).AlignItems(ui.Center).Children(func() {
			if press(a.viewerPicture(c, ref, tab).Grow(1).Basis(0).FillWidth().Fit(ui.Contain)) {
				open = false
			}
			if len(refs) > 1 {
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
					prev := ui.Row(c).Size(32, 32).Radius(16).Background(ui.RGBA(255, 255, 255, 0.14)).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "‹").FontSize(18).FontWeight(strong).TextColor(texte.Alpha(map[bool]float32{true: 1, false: 0.35}[a.viewIndex > 0]))
					})
					if a.viewIndex > 0 && press(prev) {
						step(-1)
					}
					ui.Textf(c, "%d / %d", a.viewIndex+1, len(refs)).FontSize(small).FontWeight(medium).TextColor(texte.Alpha(0.85))
					next := ui.Row(c).Size(32, 32).Radius(16).Background(ui.RGBA(255, 255, 255, 0.14)).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "›").FontSize(18).FontWeight(strong).TextColor(texte.Alpha(map[bool]float32{true: 1, false: 0.35}[a.viewIndex+1 < len(refs)]))
					})
					if a.viewIndex+1 < len(refs) && press(next) {
						step(1)
					}
				})
			}
		})
	})
	if !open {
		a.viewing = [2]string{}
		a.viewRefs = nil
		a.viewIndex = 0
	}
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
func markdown(c *ui.Context, b Block, size float32, ink ui.Color, rec *copyRecorder, quoteDepth int, onFile func(path, splitSide string)) {
	pal := p(c)
	indent := float32(b.Depth * 18)
	switch b.Type {
	case "p":
		e := spans(c, b.Spans, onFile).MaxWidthPercent(100).MarginStart(indent).FontSize(size).TextColor(ink)
		rec.record(e, mdPart{kind: "p", depth: b.Depth, quoteDepth: quoteDepth, spans: b.Spans})
	case "h":
		s := size + 1
		if b.Level <= 2 {
			s = size + 3
		}
		e := spans(c, b.Spans, onFile).MaxWidthPercent(100).Margin(6, 0, 0, indent).FontSize(s).FontWeight(strong).LetterSpacing(-0.02 * s).LineHeight(1.25).TextColor(ink)
		rec.record(e, mdPart{kind: "h", level: b.Level, depth: b.Depth, quoteDepth: quoteDepth, spans: b.Spans})
	case "li":
		ui.Row(c).FillWidth().PaddingStart(indent).AlignItems(ui.Start).Children(func() {
			w := size * 1.8
			if b.Mark == "·" {
				w = size + 1
			}
			ui.Text(c, b.Mark).Width(w).FontSize(size).FontWeight(medium).TextColor(pal.meta).Unselectable()
			e := spans(c, b.Spans, onFile).Grow(1).Basis(0).MinWidth(0).FontSize(size).TextColor(ink)
			rec.record(e, mdPart{kind: "li", mark: b.Mark, depth: b.Depth, quoteDepth: quoteDepth, spans: b.Spans})
		})
	case "quote":
		// A quote holds blocks of its own, its bar as tall as they are.
		ui.Column(c).FillWidth().MarginStart(indent).PaddingStart(14).Gap(size*0.6).BorderWidth(0, 0, 0, 2).BorderColor(pal.rule).Children(func() {
			for _, q := range b.Blocks {
				markdown(c, q, size, pal.mute, rec, quoteDepth+1, onFile)
			}
		})
	case "code", "art":
		ui.Column(c).FillWidth().MarginStart(indent).Padding(10, 12).Radius(pane).Background(pal.recessed).Children(func() {
			ui.Row(c).FillWidth().Margin(0, 0, 6).Unselectable().Children(func() {
				if b.Lang != "" {
					label(c, b.Lang).TextColor(pal.meta)
				}
				ui.Spacer(c)
				copyButton(c, b.Text)
			})
			if b.Type == "art" {
				// A drawing scrolls, its lines flush.
				ui.ScrollHorizontal(c).FillWidth().Children(func() {
					e := ui.Text(c, b.Text).NoWrap().FontSize(size - 3).LineHeight(1.1)
					rec.record(e, mdPart{kind: "art", lang: b.Lang, quoteDepth: quoteDepth, text: b.Text})
				})
			} else {
				// Tabs draw as nothing in a text: code keeps its indentation as spaces.
				e := ui.Text(c, strings.ReplaceAll(b.Text, "\t", "    ")).MaxWidthPercent(100).FontSize(size - 3).LineHeight(1.5).TextColor(pal.fg)
				rec.record(e, mdPart{kind: "code", lang: b.Lang, quoteDepth: quoteDepth, text: b.Text})
			}
		})
	case "table":
		table(c, b.Rows, size, indent, rec, quoteDepth, onFile)
	case "rule":
		ui.Box(c).Height(4)
	}
}

// spans is styled runs as text: bold, italic, code on a raised ground, struck, links that open.
func spans(c *ui.Context, ss []Span, onFile func(path, splitSide string)) ui.Element {
	pal := p(c)
	return ui.RichText(c).Children(func() {
		for _, s := range ss {
			var e ui.Element
			if s.Href != "" {
				e = ui.Link(c, s.Text, s.Href)
			} else {
				e = ui.Text(c, s.Text)
			}
			if s.Bold {
				e.FontWeight(strong)
			}
			if s.Italic {
				e.Italic()
			}
			if s.Strike {
				e.Strikethrough()
			}
			if s.Code {
				e.FontSize(size - 1.5).TextColor(pal.mute).TextBackground(pal.recessed)
				if onFile != nil && s.Href == "" {
					if fp, _, ok := detectFilePath(s.Text); ok {
						e.Cursor(ui.CursorPointer).Tooltip("Open · ⌥Click split right")
						if press(e) {
							onFile(fp, clickSplit(e))
						}
					}
				}
			}
		}
	})
}

// table is as wide as its cells (each column up to 28 characters, wrapping beyond); a wide one
// scrolls sideways, and fades at the side more of it is.
func table(c *ui.Context, rows [][][]Span, size, indent float32, rec *copyRecorder, quoteDepth int, onFile func(path, splitSide string)) {
	pal := p(c)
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
	sc := ui.ScrollHorizontal(c).FillWidth().MarginStart(indent)
	at := ui.Local(sc, "scroll", func() ui.ScrollState { return ui.ScrollState{} })
	sc.TrackScroll(at).ContextMenu(func(m *ui.Menu) {
		if md := tableToMarkdown(rows); md != "" && m.Item("Copy table as Markdown").Chosen() {
			mygo.Clipboard.WriteText(md)
		}
	}).DrawOver(func(pt *ui.Painter, r ui.Rect) {
		if at.X < at.MaxX-1 {
			x := r.X + r.W - 32
			pt.FillPathGradient((&ui.Path{}).MoveTo(x, r.Y).LineTo(r.X+r.W, r.Y).LineTo(r.X+r.W, r.Y+r.H).LineTo(x, r.Y+r.H).Close(),
				ui.LinearGradient{From: pal.bg.Alpha(0), To: pal.bg, Angle: 90})
		}
	})
	sc.Children(func() {
		ui.Column(c).Dividers(1, pal.rule.Alpha(0.55)).Children(func() {
			for r, row := range rows {
				e := ui.Row(c).AlignItems(ui.Stretch)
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
						ce := spans(c, cell, onFile).Width(widths[i]).Padding(6, 8).FontSize(size - 1).FontWeight(w).TextColor(ink)
						rec.record(ce, mdPart{kind: "cell", tableID: tableID, row: r, col: i, quoteDepth: quoteDepth, spans: cell})
					}
				})
			}
		})
	})
}

// interrupt is a plugin stopping the world: the only place red fills space. The word names who is
// asking; answer gets nil to dismiss it.
func (a *app) interrupt(c *ui.Context, ask Ask, answer func(*string)) {
	word, caption := "QUESTION", "A QUESTION FOR YOU"
	switch ask.Owner {
	case "permissions":
		word, caption = "APPROVAL", "APPROVAL REQUIRED"
	case "mitosis":
		word, caption = "PAIR", "PAIRING REQUEST"
	}
	ink := charcoal
	open := true
	ui.DialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(rupture).Transition(ui.ElementTransition{Enter: &ui.Motion{}, Animation: &opening})
		panel.Fill().Background(rupture).Padding(c.TitleBar().Height, 0, 0).Transition(ui.ElementTransition{Enter: &ui.Motion{}, Animation: &opening})
		// Framed in warning stripes, as an emergency is in Evangelion.
		hazard(c, 14, rupture, ink)
		reply := func(v string) { answer(&v) }
		// A key answers only once the question has been on screen a moment, so typing meant for the
		// prompt cannot answer it; a pairing takes a click, after reading the fingerprint.
		if _, ok := a.asked[ask.ID]; !ok {
			a.asked[ask.ID] = time.Now()
		}
		armed := ask.Owner != "mitosis" && time.Since(a.asked[ask.ID]) > 800*time.Millisecond
		ui.Column(c).FillWidth().MaxWidth(900).Margin(0, ui.Auto).Grow(1).Children(func() {
			ui.Row(c).FillWidth().Padding(16, margin).Children(func() {
				label(c, ask.Owner).Grow(1).TextColor(ink)
				ui.Text(c, "waiting on you").FontSize(labelSize).TextColor(ink)
			})
			rule(c, ink)
			squeeze := float32(1)
			if len(word) > 5 {
				squeeze = 0.6
			}
			ui.Column(c).Padding(22, margin, 10).Gap(10).Children(func() {
				// The word wipes in from the left, then its caption: a rare moment, so it may take its time.
				title := stretch(c, word, 150, ink, squeeze)
				wipe(title, reveal(title, ask.ID, 0), rupture)
				cap := label(c, caption).TextColor(ink)
				cap.Opacity(reveal(cap, ask.ID, 140*time.Millisecond))
			})
			// Orb's prompts put the request on the first line and its evidence below.
			first, rest, _ := strings.Cut(ask.Title, "\n")
			ui.Text(c, first).PaddingX(margin).FontSize(title + 2).TextColor(ink)
			detail := strings.TrimSpace(strings.Join([]string{rest, ask.Message}, "\n"))
			if detail != "" {
				ui.Scroll(c).MaxHeight(220).Children(func() {
					ui.Text(c, detail).Padding(10, margin).FontSize(small + 1).FontWeight(medium).TextColor(ink).Selectable()
				})
			}
			ui.Spacer(c)
			rule(c, ink)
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
				fg, bg := ink, ui.Transparent
				if i == 0 {
					fg, bg = rupture, ink
				}
				row := ui.Row(c.Key(choice)).FillWidth().Padding(14, 20).Background(bg).Children(func() {
					ui.Text(c, key).Width(36).FontWeight(strong).TextColor(fg)
					ui.Text(c, text).TextColor(fg)
				})
				if press(row) || armed && hotkey(panel, key) {
					reply(choice)
				}
			}
			if ask.Free {
				ui.Row(c).FillWidth().Padding(16).Gap(8).Children(func() {
					v := a.answer[ask.ID]
					in := ui.TextInputBase(c, &v).Grow(1).Padding(12, 18).Border(1, ink).Radius(soft).TextColor(ink).
						Placeholder("type an answer").PlaceholderColor(ink.Alpha(0.6)).AutoFocus()
					a.answer[ask.ID] = v
					if in.Submitted() || btn(c, "send", true, ink, rupture) {
						delete(a.answer, ask.ID)
						reply(v)
					}
				})
			}
			rule(c, ink)
			if press(ui.Text(c, "esc  ·  dismiss").Padding(16).FontSize(labelSize).TextColor(ink)) {
				open = false
			}
		})
		hazard(c, 14, rupture, ink)
	})
	if !open {
		answer(nil)
	}
}

// hotkey reports the key of a choice pressed while the panel shows: a letter or a digit.
func hotkey(panel ui.Element, key string) bool {
	if len(key) != 1 {
		return false
	}
	switch k := key[0]; {
	case k >= 'a' && k <= 'z':
		return panel.OverlayShortcut(0, ui.KeyA+ui.Key(k-'a'))
	case k >= '1' && k <= '9':
		return panel.OverlayShortcut(0, ui.Key1+ui.Key(k-'1'))
	}
	return false
}

// reasoning says each level in words.
var reasoning = map[string]string{"off": "no thinking", "minimal": "barely", "low": "light", "medium": "balanced", "high": "thorough", "xhigh": "very thorough", "max": "as long as it takes"}

// modelSheet: the model and its reasoning on top, every model below, those in use first, then
// grouped by provider and narrowed by search; the accounts of its provider on the machine it runs
// on. With no conversation (Home, Providers) it chooses the default new conversations start on,
// on its machine.
func (a *app) modelSheet(c *ui.Context, t *Tab) {
	o, pal := a.o, p(c)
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
		ui.Row(c).FillWidth().Padding(12, 14, 0).Gap(8).AlignItems(ui.Center).Children(func() {
			dot(c, pal.fg, 6, false, false)
			ui.Text(c, cmp.Or(name, "no model")).FontSize(14).FontWeight(strong).SingleLine().Shrink(1)
			if sub := strings.Join(nonEmpty(provider, map[bool]string{true: t.Where}[home]), " · "); sub != "" {
				ui.Text(c, sub).FontSize(11.5).TextColor(pal.meta).SingleLine().Shrink(1)
			}
			ui.Spacer(c)
			if !home && def != nil && t.Model != "" && t.Model != def.Model {
				if btn(c, "make default", false, pal.fg, pal.bg) {
					a.makeDefault(t.Peer, t.Model, t.Thinking)
				}
			}
			if press(control(c, func() { ui.Text(c, "providers ›").FontSize(small).FontWeight(medium).TextColor(pal.mute) }).Tooltip("Connect and edit providers  " + keys(","))) {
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
		in := field(c, &a.query, "Search models", false).Margin(10, 12, 6).AutoFocus()
		if len(modelProviders) > 1 {
			ui.ScrollHorizontal(c).FillWidth().Padding(0, 12, 6).Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					allOn := a.modelProvider == ""
					allChip := ui.Row(c.Key("mp:all")).Padding(3, 8).Radius(6)
					if allOn {
						allChip.Background(pal.recessed)
					} else {
						hover(allChip, pal.hover)
					}
					allChip.Children(func() {
						ui.Text(c, "all").FontSize(11.5).FontWeight(map[bool]int{true: medium, false: 400}[allOn]).TextColor(map[bool]ui.Color{true: pal.fg, false: pal.meta}[allOn]).SingleLine()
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
						chip := ui.Row(c.Key("mp:"+prov)).Padding(3, 8).Gap(5).Radius(6).AlignItems(ui.Center)
						if on {
							chip.Background(pal.recessed)
						} else {
							hover(chip, pal.hover)
						}
						chip.Children(func() {
							ui.Text(c, prov).FontSize(11.5).FontWeight(map[bool]int{true: medium, false: 400}[on]).TextColor(map[bool]ui.Color{true: pal.fg, false: pal.mute}[on]).SingleLine()
							if sub != "" {
								ui.Text(c, sub).FontSize(10.5).TextColor(map[bool]ui.Color{true: rupture, false: pal.meta}[low]).SingleLine()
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
		if in.Changed() {
			a.modelPick = 0
		}
		a.modelPick = clampIndex(a.modelPick, len(visible))
		if in.Submitted() && len(visible) > 0 {
			pick(visible[a.modelPick])
		}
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
		c.OnShortcut(0, ui.KeyDown, func() { moveModel(1) })
		c.OnShortcut(0, ui.KeyUp, func() { moveModel(-1) })
		c.OnShortcut(ui.Ctrl, ui.KeyN, func() { moveModel(1) })
		c.OnShortcut(ui.Ctrl, ui.KeyP, func() { moveModel(-1) })
		c.OnShortcut(ui.Shift, ui.KeyTab, func() { shiftReasoning(1) })
		if q == "" {
			c.OnShortcut(0, ui.KeyLeft, func() { shiftReasoning(-1) })
			c.OnShortcut(0, ui.KeyRight, func() { shiftReasoning(1) })
		}
		c.OnShortcut(0, ui.KeyEscape, func() { a.model, a.query, a.modelProvider = "", "", "" })
		modelRow := func(idx int, key, short, prov, id string) {
			isDef := def != nil && id == def.Model
			chosen := id == t.Model
			row := hover(ui.Row(c.Key(key)).FillWidth().Padding(8, 12).Radius(8).Gap(10).AlignItems(ui.Center), pal.hover)
			if idx == a.modelPick {
				row.Background(pal.raised)
			}
			if row.Hovered() {
				a.modelPick = idx
			}
			setDef := false
			row.Children(func() {
				w := 400
				if chosen {
					w = strong
				}
				ui.Text(c, short).Grow(1).Basis(0).FontWeight(w).SingleLine().Tooltip(short)
				if !home && !isDef && row.Hovered() {
					if prov != "" {
						label(c, prov).TextColor(pal.meta)
					}
					act := ui.Row(c.Key("def")).Padding(2, 6).Radius(4)
					ink := pal.meta
					if act.Hovered() {
						ink = pal.fg
					}
					act.Children(func() {
						label(c, "set default").TextColor(ink)
					})
					if press(act) {
						setDef = true
					}
				} else {
					note := strings.Join(nonEmpty(prov, map[bool]string{true: "default"}[isDef]), " · ")
					if note != "" {
						label(c, note).TextColor(pal.meta)
					}
				}
				if chosen {
					dot(c, pal.fg, 6, false, false)
				}
			})
			if setDef {
				a.makeDefault(t.Peer, id, "")
				a.say("default model · " + short)
			} else if press(row) {
				pick(id)
			}
		}
		ui.Scroll(c).FillWidth().MaxHeight(300).Shrink(1).Padding(0, 4, 4).Children(func() {
			if q != "" {
				for idx, id := range visible {
					prov, short, hasSlash := strings.Cut(id, "/")
					if !hasSlash {
						short, prov = id, ""
					}
					modelRow(idx, "q:"+id, short, prov, id)
				}
				if len(visible) == 0 && len(models) > 0 {
					label(c, "no matching models").TextColor(pal.meta).Padding(10, 12)
				}
			} else {
				var last string
				idx := 0
				for _, id := range used {
					if last != "in use" {
						last = "in use"
						label(c.Key("h:in use"), "in use").TextColor(pal.meta).Padding(10, 12, 2)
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
						label(c.Key("h:"+group), group).TextColor(pal.meta).Padding(10, 12, 2)
					}
					modelRow(idx, group+":"+id, short, "", id)
					idx++
				}
			}
			if len(t.Models) == 0 {
				label(c, map[bool]string{true: "no model: connect a provider", false: "reading models…"}[t.Loaded]).TextColor(pal.meta).Padding(10, 12)
			}
		})
		a.accountsOn(c, t, cmp.Or(a.modelProvider, provider))
		// Reasoning is what changes most often: it sits last.
		if len(t.Levels) > 0 {
			rule(c, pal.rule)
			ui.Column(c).FillWidth().Padding(10, 16, 14).Children(func() {
				ui.Row(c).FillWidth().Children(func() {
					label(c, "reasoning").Grow(1).TextColor(pal.meta)
					ui.Text(c, cmp.Or(reasoning[t.Thinking], t.Thinking)).FontSize(small).TextColor(pal.mute)
				})
				ui.Row(c).FillWidth().Margin(8, 0, 0).Padding(3).Gap(3).Radius(8).Background(pal.recessed).Border(1, pal.rule).Children(func() {
					for _, l := range t.Levels {
						on := l == t.Thinking
						seg := ui.Row(c.Key(l)).Grow(1).Basis(0).PaddingY(7).Radius(6).Justify(ui.Center).AlignItems(ui.Center)
						// Its ground and its word change together.
						seg.Background(seg.AnimateColor("on", map[bool]ui.Color{true: pal.fg, false: ui.Transparent}[on], pressing))
						ink := seg.AnimateColor("ink", map[bool]ui.Color{true: pal.bg, false: pal.fg}[on], pressing)
						seg.Children(func() {
							ui.Text(c, strings.NewReplacer("minimal", "min", "medium", "med").Replace(l)).FontSize(small).FontWeight(medium).TextColor(ink).SingleLine()
						})
						switch {
						case !press(seg):
						case home:
							a.makeDefault(t.Peer, t.Model, l)
						default:
							o.send("thinking", "tab", t.ID, "name", l)
						}
					}
				})
			})
		}
	}
	// Over a screen (Providers) no prompt box shows to open out of: the sheet is a dialog there.
	if len(a.stack) > 0 {
		modal(c, &open, 420, body)
	} else {
		popover(c, &a.active.modelAt, &open, 400, a.keyed, body) // opened by a key, it shows at once
	}
	if !open {
		a.model, a.query, a.modelProvider = "", "", ""
	}
}

// accountsOn lists the accounts the model's provider has on the machine the session runs on, as
// that machine lists them: the one in use marked, the others a click away with what their plans
// have left.
func (a *app) accountsOn(c *ui.Context, t *Tab, provider string) {
	pal := p(c)
	var mine []Account
	for _, x := range a.accounts {
		if x.Provider == provider {
			mine = append(mine, x)
		}
	}
	if len(mine) == 0 {
		return
	}
	rule(c, pal.rule)
	ui.Column(c).FillWidth().Padding(10, 16, 6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			label(c, strings.Join(nonEmpty("account", provider, t.Where), " · ")).Grow(1).TextColor(pal.meta)
			if press(control(c, func() { ui.Text(c, "+ sign in").FontSize(11).FontWeight(medium).TextColor(pal.mute) }).Tooltip("Sign in or manage accounts")) {
				a.model, a.query, a.modelProvider = "", "", ""
				a.push(screen{kind: "providers", peer: t.Peer})
			}
		})
		for _, x := range mine {
			x := x
			row := ui.Row(c.Key("acc:"+x.Provider+":"+x.ID)).FillWidth().Padding(6, 4).Gap(8).Radius(6).AlignItems(ui.Center)
			if !x.Active {
				hover(row, pal.hover)
			}
			row.Children(func() {
				ink, w := pal.rule, 400
				if x.Active {
					ink, w = pal.fg, strong
				}
				dot(c, ink, 8, false, false)
				ui.Text(c, x.Name).Grow(1).Basis(0).MinWidth(0).FontSize(13.5).FontWeight(w).SingleLine()
				if x.Plan != "" {
					ui.Text(c, x.Plan).FontSize(11).TextColor(pal.meta).SingleLine()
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
					ui.Text(c, quota).FontSize(11.5).TextColor(qInk).SingleLine()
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
