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
const size, column = 16, 720

// A retained list needs stable keys, not a copy of the whole transcript. Only
// mounted turns take a snapshot of their rows for selection and context menus.
type turnSpan struct {
	key      string
	from, to int
	patch    int
}

func turns(rows []Row, earlier, neighbor bool) []turnSpan {
	start := 0
	if neighbor {
		for i, n := len(rows)-1, 0; i > 0; i-- {
			if rows[i].Kind == "you" || rows[i-1].Kind == "you" {
				n++
			}
			if n == 10 {
				start = i
				break
			}
		}
	}
	out := make([]turnSpan, 0, len(rows)-start+2)
	if earlier {
		out = append(out, turnSpan{key: "earlier", from: -1})
	}
	for i := start; i < len(rows); {
		j := i + 1
		if rows[i].Kind != "you" {
			for j < len(rows) && rows[j].Kind != "you" {
				j++
			}
		}
		out = append(out, turnSpan{rows[i].Key, i, j, rows[j-1].patch})
		i = j
	}
	return append(out, turnSpan{key: "end", from: len(rows), to: len(rows)})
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
	sb.Grow(128)
	fmt.Fprintf(&sb, "%v:%v:%v:%v:%v:%v:%v:%d:%d:%s:%d:%d:%s",
		neighbor, t.Acting, t.Busy, t.Streaming, t.Loaded, t.Asleep, t.Earlier, len(rows), a.o.rowRevision(tabID).Get(), t.Status, len(t.Slots), len(t.Processes), t.Sync)
	if t.Ask != nil {
		fmt.Fprintf(&sb, ":ask:%s:%s", t.Ask.ID, t.Ask.Title)
	}
	for _, pr := range t.Processes {
		fmt.Fprintf(&sb, "|p:%s:%s:%s", pr.ID, pr.State, pr.Detail)
	}
	if a.dismissedBlue[tabID] {
		sb.WriteString(":db")
	}
	if a.chatClickRev != nil {
		if r := a.chatClickRev[tabID]; r != 0 {
			fmt.Fprintf(&sb, ":c%d", r)
		}
	}
	fmt.Fprintf(&sb, ":activity:%d", a.activityToggled[tabID])
	if a.editingEntry != "" {
		sb.WriteString(":ed:")
		sb.WriteString(a.editingEntry)
	}
	if len(rows) > 0 {
		last := rows[len(rows)-1]
		fmt.Fprintf(&sb, ":%s:%d:%s:%s:%v:%d:%d", last.Key, len(last.Text), last.What, last.Now, last.Live, last.Failed, len(last.Actions))
		if last.Block != nil {
			fmt.Fprintf(&sb, ":%s:%d:%d:%d:%d", last.Block.Type, len(last.Block.Text), len(last.Block.Spans), len(last.Block.Blocks), len(last.Block.Rows))
		}
		if last.Exchange != nil {
			fmt.Fprintf(&sb, ":ex:%s:%v:%d", last.Exchange.Status, last.Exchange.Live, len(last.Exchange.Children))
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

	pane := ui.Column().Key("in:"+tabID).Style(style.Position(style.Relative), style.Grow(1), style.Basis(0), style.Width(style.Fill), a.entering)
	pane.Children(func() {
		// A live turn can grow or lose its activity bar between press and
		// release. Commit the latest projection once the pointer lets go.
		pressed := ui.NewSignal(false)
		var shown string
		transcript := ui.NewMemo(func() string {
			if !pressed.Get() {
				shown = a.tabTranscriptKey(tabID, isNeighbor)
			}
			return shown
		})
		activity := ui.NewMemo(func() *tabActivitySnapshot {
			_ = transcript.Get()
			s := collectTabActivity(o.tab(tabID), o.rows[tabID])
			return &s
		})
		type listKey struct {
			acting, dismissed bool
			click             int
			editing, cwd      string
		}
		ui.DynamicOn(func() listKey {
			_ = a.bothRev()
			if cur := o.tab(tabID); cur != nil {
				return listKey{cur.Acting, a.dismissedBlue[tabID], a.chatClickRev[tabID], a.editingEntry, cur.CWD}
			}
			return listKey{}
		}, func(listKey) {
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
			key := cur.ID
			if tilePtr != nil && a.showing(cur.ID) != tilePtr {
				key += fmt.Sprintf("@%p", tilePtr)
			}
			// Keep the list and unchanged turns mounted. A suffix patch must not
			// discard an earlier row's pressed target or its measured height.
			list := &transcriptList{pressed: pressed}
			list.ListElement = ui.List(func() []turnSpan {
				_ = transcript.Get()
				cur := o.tab(tabID)
				if cur == nil {
					return nil
				}
				tt := turns(o.rows[tabID], cur.Earlier, isNeighbor)
				if len(tt) > 1 {
					tt[len(tt)-2].patch = o.rowRevision(tabID).Peek()
				}
				return tt
			}, func(span turnSpan) string { return span.key }, func(span turnSpan, row ui.ListRow) {
				cur := o.tab(tabID)
				if cur == nil {
					return
				}
				defer beginClickScope(c, "chat:"+cur.ID)()
				switch {
				case span.from < 0:
					e := reading().Style(style.Padding(12, 0, 12, 0), style.Align(style.Center)).Children(func() {
						ui.Text("earlier messages").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.meta))
					})
					if press(e) {
						o.send("earlier", "tab", cur.ID)
					}
				case span.from < span.to:
					if live := o.rows[tabID]; span.to <= len(live) && live[span.from].Key == span.key {
						first := row.Index() == 0 || cur.Earlier && row.Index() == 1
						a.turn(slices.Clone(live[span.from:span.to]), first, cur, list)
					}
				default:
					ui.DynamicOn(transcript.Get, func(string) {
						cur := o.tab(tabID)
						if cur == nil {
							return
						}
						rows := o.rows[tabID]
						lastLive := len(rows) > 0 && rows[len(rows)-1].Live
						hasLiveAct := !activity.Get().empty()
						reading().Style(style.Height(44), style.Padding(6, margin, 0)).Children(func() {
							switch {
							case cur.Streaming && !hasLiveAct:
								ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
									caret()
									telemetryLoader(pal.active, 16, 11)
									if s := strings.TrimSpace(cur.Status); s != "" {
										ui.Text(s).Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.mute))
									}
								})
							case cur.Busy && !cur.Streaming && !lastLive && !hasLiveAct:
								ui.Row().Style(style.Gap(9), style.Padding(5, 11), style.Radius(8), style.Background(pal.recessed), style.BorderWidth(1), style.BorderColor(pal.rule), style.Align(style.Center)).Children(func() {
									telemetryLoader(pal.active, 18, 12)
									ui.Text(cmp.Or(strings.TrimSpace(cur.Status), "working…")).Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.fg))
								})
							}
						})
					})
				}
			})
			list.FollowEnd().FollowAnimation(moving)
			if !isNeighbor {
				if chatScroll.MaxY()-chatScroll.Y() > 28 {
					list.HoldPlace()
				}
				list.TrackScroll(chatScroll)
				if tilePtr != nil {
					tilePtr.listAt = list.Element
				}
			}
			list.Key("list:"+key).Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.Justify(style.End), style.Margin(0, 0, 6, 0))
		})
		ui.DynamicOn(transcript.Get, func(string) {
			cur := o.tab(tabID)
			if cur == nil {
				return
			}
			defer beginClickScope(c, "chat:"+tabID)()
			rows := o.rows[tabID]
			switch {
			case len(rows) > 0 || cur.Sync != "" || cur.Status != "" && !cur.Loaded:
			case !cur.Loaded:
				a.pending()
			case cur.Busy:
				ui.Row().Style(style.Gap(10), style.Padding(7, 14), style.Radius(8), style.Background(pal.recessed), style.BorderWidth(1), style.BorderColor(pal.rule), style.Align(style.Center), style.Attach(style.AnchorCenter, style.AnchorCenter)).Children(func() {
					telemetryLoader(pal.active, 20, 14)
					ui.Text(cmp.Or(strings.TrimSpace(cur.Status), "working…")).Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.fg))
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
			if cur.Status != "" || cur.Sync != "" || len(visibleSlots) > 0 {
				reading().Style(style.Padding(0, 0, 6), style.Gap(2)).Children(func() {
					if cur.Sync != "" {
						label(cur.Sync).Style(style.Padding(2, margin+6), style.TextColor(pal.meta))
					}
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
			a.liveActivityBar(cur, *activity.Get())
		})
		ui.DynamicOn(func() string {
			_ = a.bothRev()
			rowRev := o.rowRevision(tabID).Get()
			if !a.assetsOpen[tabID] {
				return "closed"
			}
			return fmt.Sprintf("open:%s:%d:%d", a.assetsFilter, rowRev, len(a.pics)+len(a.svgs))
		}, func(string) {
			if !a.assetsOpen[tabID] {
				return
			}
			cur := o.tab(tabID)
			if cur == nil {
				return
			}
			defer beginClickScope(c, "assets:"+tabID)()
			a.chatAssets(cur, collectConversationAssets(o.rows[tabID], cur.CWD))
		})
		a.promptBox(t)
		a.dropOverlay(pane)
	})
	a.handleDroppedFiles(pane, t)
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
	ui.Row().Style(style.Width(style.Fill), style.Background(blue), style.Padding(8, margin), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Text("Another device is controlling this session.").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(small), style.TextColor(texte))
		if btn("stop", true, texte, blue) {
			stop()
		}
		if btn("dismiss", false, texte, blue) {
			dismiss()
		}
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

// pending shows a clear, immediate loading pill while a conversation's transcript is loading.
func (a *app) pending() {
	pal := p()
	ui.Row().Style(
		style.Gap(10), style.Padding(8, 14), style.Radius(8),
		style.Background(pal.recessed), style.BorderWidth(1), style.BorderColor(pal.rule),
		style.Align(style.Center), style.Attach(style.AnchorCenter, style.AnchorCenter),
	).Children(func() {
		telemetryLoader(pal.active, 20, 14)
		ui.Text("Loading conversation…").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.fg))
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
func (a *app) turn(rows []Row, first bool, t *Tab, list *transcriptList) {
	pal := p()
	if len(rows) == 1 && rows[0].Kind == "you" {
		you := rows[0]
		top := float32(28)
		if first {
			top = 12
		}
		editing := you.EntryID != "" && a.editingTab == t.ID && a.editingEntry == you.EntryID
		youEl := reading().Style(style.Padding(top, margin, 16, margin), style.Gap(6), style.Align(style.End)).Selectable()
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
						c := ui.Current()
						ed.Focus(ui.FocusOptions{PreventScroll: true})
						ed.AutoFocus()
						c.After(0, func() {
							ed.Focus(ui.FocusOptions{PreventScroll: true})
						})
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
						ui.Text("↩ send · ⇧↩ newline · esc cancel").Style(style.Grow(1), style.FontSize(11), style.TextColor(pal.meta))
						cancelBtn := hover(ui.Row().Key("edit-cancel").Style(style.Padding(3, 8), style.Radius(6), style.BorderWidth(1), style.BorderColor(pal.rule)), pal.hover).Children(func() {
							ui.Text("Cancel").Style(style.FontSize(12), style.TextColor(pal.mute))
						})
						if press(cancelBtn) {
							a.cancelEditMessage()
						}
						sendBtn := hover(ui.Row().Key("edit-send").Style(style.Padding(3, 10), style.Radius(6), style.Background(pal.fg)), pal.fg.Alpha(0.85)).Children(func() {
							ui.Text("Send").Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(pal.bg))
						})
						if press(sendBtn) {
							a.submitEditMessage()
						}
					})
				})
			} else if strings.TrimSpace(you.Text) != "" {
				bubble := tokensForTab(you.Text, func(p, splitSide string) {
					if full := resolveFilePath(t.CWD, p); full != "" {
						a.openFile(t.Peer, full, splitSide)
					}
				}).Style(style.Width(style.Fill), style.Padding(9, 13), style.Radius(pane), style.Background(pal.recessed), style.FontSize(size))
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
						ui.Text("‹").Style(style.FontSize(12), style.TextColor(pal.meta))
					})
					if press(prevBtn) {
						a.rotateBranch(t.ID, you.Branches[prevIdx])
					}
					ui.Textf("%d / %d", cur+1, len(you.Branches)).Style(style.FontSize(11), style.TextColor(pal.meta))
					nextBtn := hover(ui.Row().Key("br-next").Style(style.Padding(1, 6), style.Radius(4)), pal.hover).Children(func() {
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
					a.markdown(*r.Block, size, pal.fg, rec, 0, t, onFile)
					if mentioned := extractMentionedMedia(*r.Block, t.CWD); len(mentioned) > 0 {
						a.mentionedMediaStrip(mentioned, t, onFile)
					}
				}
			case "run":
				ui.Column().Key(r.Key).Style(style.Width(style.Fill)).Unselectable().Children(func() {
					if len(r.Actions) == 1 {
						a.action(r.Actions[0], t, list)
					} else {
						a.worked(r, t, list)
					}
					// What the tools showed the model stays in view, even while their run is folded.
					a.pictures(r.Images, t)
				})
			case "peer":
				if r.Exchange != nil {
					a.peerExchange(r, t, list)
				}
			case "note":
				ink := pal.meta
				if r.Alarm {
					ink = rupture
				}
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

func (a *app) peerExchange(r Row, t *Tab, list *transcriptList) {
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
	ui.Column().Style(style.Width(style.Fill), style.Padding(10, 12), style.Background(pal.raised), style.Gap(4)).Unselectable().Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
			if ex.Scope == "peer" {
				dot(accent, 5, ex.Live, false)
				ui.Text(arrow).Style(style.FontSize(labelSize), style.FontWeight(700), style.TextColor(pal.meta))
			} else if len(ex.Children) == 0 {
				if ex.Failed {
					agentCue("failed", pal)
				} else {
					agentSignal(ex.Live, false)
				}
			}
			who := ui.Text(ex.Who).Style(style.FontSize(12), style.FontWeight(700), style.TextColor(pal.fg), style.Ellipsis("…"))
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
			if ex.Status != "" {
				dotLeader()
				ink := pal.meta
				if ex.Failed {
					ink = rupture
				} else if ex.Live {
					ink = pal.active
				}
				ui.Text(ex.Status).Style(style.FontSize(11), style.TextColor(ink))
			}
		})
		if len(ex.Children) > 0 {
			ui.Column().Style(style.Width(style.Fill), style.Gap(3), style.Padding(2, 0)).Children(func() {
				for ci, ch := range ex.Children {
					if ci > 0 {
						ui.Box().Style(style.Width(style.Fill), style.Height(1), ui.GradientFill(ui.Stripes{Color: pal.rule, Width: 4, Gap: 4, Angle: 90}))
					}
					st := strings.TrimSpace(ch.State)
					if st == "" {
						if ch.Error {
							st = "failed"
						} else if ex.Live {
							st = "running"
						} else {
							st = "completed"
						}
					}
					role := cmp.Or(strings.TrimSpace(ch.Agent), "subagent")
					stLower := strings.ToLower(st)
					roleInk := pal.fg
					promptInk := pal.fg
					if ch.Error || stLower == "failed" || stLower == "error" {
						roleInk = rupture
					} else if stLower == "completed" || stLower == "done" {
						roleInk = pal.mute
						promptInk = pal.mute
					}
					ptxt := strings.TrimSpace(ch.Prompt)
					step := strings.TrimSpace(ch.Step)
					chKey := fmt.Sprintf("%s:child:%d", rowKey, ci)
					canExpand := ptxt != "" || step != ""

					ui.Column().Key(chKey).Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
						a.disclosure(chKey, func(chOpen bool) {
							row := ui.Row().Style(style.Width(style.Fill), style.Padding(7, 0), style.Align(style.Center), style.Gap(12)).Children(func() {
								agentCue(st, pal)
								ui.Text(role).Style(style.Width(78), style.FontSize(13), style.FontWeight(style.Weight(strong)), style.TextColor(roleInk), style.SingleLine(true), style.Ellipsis("…"))
								if ptxt != "" {
									ui.Text(ptxt).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(12), style.TextColor(promptInk), style.SingleLine(true), style.Ellipsis("…"))
								} else {
									ui.Box().Style(style.Grow(1))
								}
								if canExpand {
									chev := "›"
									if chOpen {
										chev = "⌄"
									}
									ui.Text(chev).Style(style.FontSize(11), style.TextColor(pal.meta), style.SingleLine(true))
								}
							})
							if canExpand {
								list.toggle(hover(row, pal.hover), func() {
									a.expanded[chKey] = !chOpen
									a.bump()
								})
							}
							if chOpen && canExpand {
								ui.Column().Style(style.Width(style.Fill), style.Margin(0, 0, 2, 10), style.Padding(6, 8), style.Radius(soft), style.Background(pal.bg.Alpha(0.25)), style.Gap(4), fold).Children(func() {
									if ptxt != "" {
										ui.Text(ptxt).Style(style.FontSize(11.5), style.TextColor(promptInk))
									}
									if step != "" {
										ui.Text(step).Style(style.FontSize(11), style.TextColor(pal.meta))
									}
								})
							}
						})
					})
				}
			})
		} else if strings.TrimSpace(ex.Text) != "" {
			ui.Text(ex.Text).Style(style.FontSize(13), style.TextColor(pal.fg))
		}
		if ex.Scope == "subagent" && (ex.Reply != "" || ex.Steps != "") {
			a.disclosure(rowKey, func(open bool) {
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
					ui.Text("←").Style(style.FontSize(12), style.TextColor(pal.meta))
					ui.Text(preview).Style(style.FontSize(12), style.TextColor(pal.meta), style.Ellipsis("…"))
				})
				list.toggle(toggle, func() { a.expanded[rowKey] = !open; a.bump() })
				if open {
					ui.Column().Style(style.Width(style.Fill), style.Padding(8, 10), style.Radius(pane), style.Background(pal.recessed), style.Gap(4), fold).Children(func() {
						if ex.Steps != "" {
							ui.Text(ex.Steps).Style(style.FontSize(11), style.TextColor(pal.meta))
						}
						if ex.Reply != "" {
							ui.Text(ex.Reply).Style(style.FontSize(12), style.TextColor(pal.fg))
						}
					})
				}
			})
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
var fold = style.Of(style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)), ui.Animate(&ui.Transition{Animation: opening, Opacity: true, Height: true}))

type transcriptList struct {
	*ui.ListElement[turnSpan, string]
	pressed *ui.Signal[bool]
}

func (l *transcriptList) toggle(line ui.Element, click func()) {
	held := false
	end := func() {
		if held {
			held = false
			l.pressed.Set(false)
		}
	}
	ui.OnCleanup(end)
	line.OnPointer(func(e ui.PointerEvent) {
		switch e.Kind {
		case ui.PointerPress:
			held = true
			l.pressed.Set(true)
		case ui.PointerRelease, ui.PointerCancel:
			end()
		}
	})
	onPress(line.KeepFocus(), func() { l.HoldPlace(); click() })
}

func (a *app) disclosure(key string, render func(bool)) {
	ui.DynamicOn(func() bool { a.rev.Get(); return a.expanded[key] }, render)
}

// worked folds a run of actions into one line, as the TUI folds exploration, naming what runs now;
// it opens to the actions.
func (a *app) worked(r Row, t *Tab, list *transcriptList) {
	rowKey := t.ID + "\x00" + r.Key
	// A single open action stays visible as the second action joins it.
	if _, chosen := a.expanded[rowKey]; !chosen && len(r.Actions) > 0 && a.expanded[t.ID+"\x00"+r.Actions[0].Key] {
		a.expanded[rowKey] = true
	}
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		a.disclosure(rowKey, func(open bool) {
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
			line := actionLine(verb, r.What+now, result, r.Live, r.Failed > 0, open)
			list.toggle(line, func() {
				a.expanded[rowKey] = !open
				a.bump()
			})
			if open {
				ui.Column().Style(style.Width(style.Fill), style.PaddingStart(16)).Children(func() {
					for _, x := range r.Actions {
						a.action(x, t, list)
					}
				})
			}
		})
	})
}

// action is a thought or a tool call: one line that opens into a quiet, height-capped scrollable
// tray holding its full text, diff, or command and output.
func (a *app) action(x Action, t *Tab, list *transcriptList) {
	key := t.ID + "\x00" + x.Key
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		a.disclosure(key, func(open bool) {
			line := actionLine(x.Verb, x.Target, x.Result, x.Live, x.Failed, open)
			list.toggle(line, func() {
				defer a.bump()
				if sp := clickSplit(line); sp != "" && (x.Verb == "read" || x.Verb == "edit" || x.Verb == "write") && x.Target != "" {
					if full := resolveFilePath(t.CWD, x.Target); full != "" {
						a.openFile(t.Peer, full, sp)
						return
					}
				}
				a.expanded[key] = !open
				if !open && x.Live {
					delete(a.details, key)
				}
			})
			if !open {
				return
			}
			detail := a.actionDetail(t.ID, x.Key, x.Live)
			ui.Dynamic(func() { a.actionOutput(x, detail.Get()) })
		})
	})
}

type actionDetail struct {
	live bool
	*ui.Signal[map[string]string]
}

// Only mounted actions request details. Late replies update the old signal,
// never the disclosure or a newer request for the completed action.
func (a *app) actionDetail(tab, id string, live bool) *actionDetail {
	key := tab + "\x00" + id
	if d := a.details[key]; d != nil && d.live == live {
		return d
	}
	d := &actionDetail{live, ui.NewSignalFunc[map[string]string](nil, nil)}
	a.details[key] = d
	then(a.o, func(data map[string]string, err error) {
		if err != nil || data == nil {
			data = map[string]string{"output": "Details unavailable", "text": "Details unavailable"}
			if a.details[key] == d {
				delete(a.details, key)
			}
		}
		d.Set(data)
	}, "detail", "tab", tab, "key", id)
	return d
}

func (a *app) actionOutput(x Action, d map[string]string) {
	pal := p()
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
	ui.Column().Style(style.AlignSelf(style.Stretch), style.Margin(4, 0, 4, 16), style.Radius(pane), style.Background(bg), style.Overflow(style.Clip)).ContextMenu(func(m *ui.Menu) {
		if strings.TrimSpace(copyPayload) != "" {
			m.Item("Copy output").OnClick(func() {
				mygo.Clipboard.WriteText(copyPayload)
			})
		}
	}).Children(func() {
		ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(260), style.Padding(10, 12)).Selectable().Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
				if x.Verb == "thought" {
					ui.Text(cmp.Or(d["text"], "…")).Style(style.FontSize(size-2), style.TextColor(pal.mute))
					return
				}
				// An edit shows what it changed: muted ink over a soft tint per added/removed line.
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
								ui.Text(l).Style(style.FontSize(12), style.TextColor(ink))
							})
						}
					})
					return
				}
				if args := d["args"]; args != "" {
					if !strings.HasPrefix(args, "$ ") && x.Verb != "write" {
						label("input").Style(style.TextColor(pal.meta)).Unselectable()
					}
					ui.Text(args).Style(style.MaxWidth(style.Percent(100)), style.FontSize(12), style.TextColor(pal.mute))
					ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Margin(2, 0), style.Background(pal.rule.Alpha(0.6)))
				}
				out, ink := d["output"], pal.mute
				if d == nil {
					out = "…"
				}
				if x.Failed {
					ink = rupture
				}
				ui.Text(out).Style(style.MaxWidth(style.Percent(100)), style.FontSize(12), style.TextColor(ink))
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
			for i, ref := range refs {
				// Size each thumbnail to its actual aspect ratio so MyGo doesn't reserve the
				// raw 384px bitmap width and leave empty gaps beside portrait/square shots.
				w := thumbH
				if b := a.pics[fmt.Sprint(ref, ":", 384)]; b != nil {
					if bw, bh := b.Size(); bw > 0 && bh > 0 {
						w = min(max(thumbH*float32(bw)/float32(bh), 44), 240)
					}
				}
				pic := a.picture(ref, t.ID, 384).Key(ref).Label(fmt.Sprintf("Open image %d", i+1)).Focusable().KeepFocus().Style(
					style.Width(w),
					style.Height(thumbH),
					style.Radius(soft),
					style.BorderWidth(1),
					style.BorderColor(pal.rule.Alpha(0.6)),
					style.Overflow(style.Clip),
				)
				onPress(pic, func() {
					a.openGalleryAt(t.ID, ref)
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

func (a *app) hasPicture(ref string, px int) bool {
	key := fmt.Sprint(ref, ":", px)
	return a.pics[key] != nil || a.svgs[key] != nil
}

func (a *app) imageEl(ref string, px int) (el *ui.ImageElement, w, h float32, ok bool) {
	key := fmt.Sprint(ref, ":", px)
	if b := a.pics[key]; b != nil {
		bw, bh := b.Size()
		return ui.Image(b), float32(bw), float32(bh), true
	}
	if s := a.svgs[key]; s != nil {
		sw, sh := s.Size()
		return ui.Image(s), sw, sh, true
	}
	return nil, 0, 0, false
}

// ensurePicture starts fetching ref at px if not already cached or in flight.
// Supports both tool attachment refs (`image` RPC) and workspace disk paths (`file:<path>` via `fs.read`),
// including raster images and vector SVGs.
func (a *app) ensurePicture(ref, tab string, px int) {
	key := fmt.Sprint(ref, ":", px)
	if a.pics[key] != nil || a.svgs[key] != nil || a.loading[key] {
		return
	}
	if filePath, ok := strings.CutPrefix(ref, "file:"); ok {
		a.loading[key] = true
		machine := a.o.state.Self
		if cur := a.o.tab(tab); cur != nil && cur.Peer != "" {
			machine = cur.Peer
		}
		then(a.o, func(r fileReply, err error) {
			if err == nil && (r.bitmap != nil || r.svg != nil) {
				delete(a.loading, key)
				if px == 2048 && !a.inGallery(ref) {
					return
				}
				if r.bitmap != nil {
					a.pics[key] = r.bitmap
					if px == 2048 {
						a.pics[fmt.Sprint(ref, ":", 384)] = r.bitmap
					}
				} else if r.svg != nil {
					if a.svgs == nil {
						a.svgs = map[string]*ui.SVG{}
					}
					a.svgs[key] = r.svg
					if px == 2048 {
						a.svgs[fmt.Sprint(ref, ":", 384)] = r.svg
					}
				}
				if a.viewing == [2]string{ref, tab} || a.assetsOpen[tab] {
					a.bump()
				}
				if a.o.tab(tab) != nil {
					rev := a.o.rowRevision(tab)
					rev.Set(rev.Peek() + 1)
				}
				return
			}
			time.AfterFunc(10*time.Second, func() { a.o.post(func() { delete(a.loading, key) }) })
		}, "fs.read", "machine", machine, "path", filePath)
		return
	}
	if strings.HasPrefix(ref, "url:") {
		return
	}
	a.loading[key] = true
	then(a.o, func(r decoded, err error) {
		if err == nil && r.b != nil {
			delete(a.loading, key)
			if px == 2048 && !a.inGallery(ref) {
				return
			}
			a.pics[key] = r.b
			if a.viewing == [2]string{ref, tab} {
				a.bump()
			}
			if px == 384 && a.o.tab(tab) != nil {
				rev := a.o.rowRevision(tab)
				rev.Set(rev.Peek() + 1)
			}
		}
		if a.pics[key] == nil { // asked again a while later, not each frame: an evicted image stays not found
			time.AfterFunc(10*time.Second, func() { a.o.post(func() { delete(a.loading, key) }) })
		}
	}, "image", "tab", tab, "ref", ref, "px", px)
}

// picture is an image fetched at px, already fitted by its Orb, the first time it shows.
func (a *app) picture(ref, tab string, px int) ui.Element {
	key := fmt.Sprint(ref, ":", px)
	if b := a.pics[key]; b != nil {
		return ui.Image(b).Element
	}
	a.ensurePicture(ref, tab, px)
	return ui.Box().Style(style.Width(96), style.Height(96), style.Background(p().raised))
}

// viewerPicture displays the full-resolution 2048px image when ready, falling back immediately to
// the cached 384px thumbnail while 2048px loads.
func (a *app) viewerPicture(ref string) ui.Element {
	if el, _, _, ok := a.imageEl(ref, 2048); ok {
		return el.Fit(ui.Contain).Element
	}
	if el, _, _, ok := a.imageEl(ref, 384); ok {
		return el.Fit(ui.Contain).Element
	}
	return ui.Box().Style(style.Width(96), style.Height(96), style.Background(p().raised))
}

// Full-resolution images only live in the current gallery's three-picture window.
func (a *app) inGallery(ref string) bool {
	if a.viewing[0] == "" {
		return false
	}
	if a.viewing[0] == ref {
		return true
	}
	for _, i := range []int{a.viewIndex - 1, a.viewIndex + 1} {
		if i >= 0 && i < len(a.viewRefs) && a.viewRefs[i] == ref {
			return true
		}
	}
	return false
}

func (a *app) trimGallery() {
	for key := range a.pics {
		if ref, ok := strings.CutSuffix(key, ":2048"); ok && !a.inGallery(ref) {
			delete(a.pics, key)
		}
	}
	for key := range a.svgs {
		if ref, ok := strings.CutSuffix(key, ":2048"); ok && !a.inGallery(ref) {
			delete(a.svgs, key)
		}
	}
}

// viewer shows an image whole, fetched at the window's size; a click or Escape closes it, and
// ArrowLeft/ArrowRight or prev/next controls step through all images in the conversation.
func (a *app) viewer() {
	refs := a.viewRefs
	if len(refs) == 0 {
		refs = []string{a.viewing[0]}
	}
	a.viewIndex = min(max(a.viewIndex, 0), len(refs)-1)
	tab := a.viewing[1]

	step := func(delta int) {
		next := a.viewIndex + delta
		if next >= 0 && next < len(refs) {
			a.viewIndex = next
			a.viewing[0] = refs[next]
			a.bump()
		}
	}
	open := watchDialog(nil, func() {
		a.viewing = [2]string{}
		a.viewRefs = nil
		a.viewLabels = nil
		a.trimGallery()
		a.viewIndex = 0
		a.bump()
	})
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		panel.Focusable().Label("Image viewer").OverlayShortcut(0, ui.KeyLeft, func() { step(-1) }).OverlayShortcut(0, ui.KeyRight, func() { step(1) })
		panel.Focus(ui.FocusOptions{PreventScroll: true})
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.92)))
		panel.Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(24))
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.DynamicOn(a.rev.Get, func(int) {
				a.trimGallery()
				for i := max(0, a.viewIndex-1); i <= min(a.viewIndex+1, len(refs)-1); i++ {
					a.ensurePicture(refs[i], tab, 2048)
				}
				onPress(a.viewerPicture(refs[a.viewIndex]).Label("Close image viewer").Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)), func() { open.Set(false) })
			})
			ui.DynamicOn(a.rev.Get, func(int) {
				curRef := refs[a.viewIndex]
				curLabel := ""
				if a.viewIndex < len(a.viewLabels) {
					curLabel = a.viewLabels[a.viewIndex]
				}
				filePath, isFile := strings.CutPrefix(curRef, "file:")
				ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
					if curLabel != "" {
						ui.Text(curLabel).Style(style.MaxWidth(260), style.FontSize(small), style.TextColor(texte.Alpha(0.82)), style.SingleLine(true), style.Ellipsis("…"))
					}
					if len(refs) > 1 {
						arrow := func(delta int, label, glyph string) {
							disabled := func() bool { _ = a.rev.Get(); i := a.viewIndex + delta; return i < 0 || i >= len(refs) }
							btn := ui.Row().Label(label).Focusable().Disabled(disabled).Style(style.Width(32), style.Height(32), style.Radius(16), style.Background(style.RGBA(255, 255, 255, 0.14)), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
								ui.Text(glyph).Style(style.FontSize(18), style.FontWeight(style.Weight(strong)), style.TextColor(func() style.Color {
									if disabled() {
										return texte.Alpha(0.35)
									}
									return texte
								}))
							})
							onPress(btn, func() { step(delta) })
						}
						arrow(-1, "Previous image", "‹")
						ui.Text(fmt.Sprintf("%d / %d", a.viewIndex+1, len(refs))).Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(texte.Alpha(0.85)))
						arrow(1, "Next image", "›")
					}
					if isFile && filePath != "" {
						sp := ui.Row().Label("Open side by side").Focusable().Style(style.Padding(5, 10), style.Radius(4), style.Background(style.RGBA(255, 255, 255, 0.14))).Children(func() {
							ui.Text("split").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(texte))
						})
						onPress(sp, func() {
							peer := a.o.state.Self
							if cur := a.o.tab(tab); cur != nil && cur.Peer != "" {
								peer = cur.Peer
							}
							open.Set(false)
							a.openFile(peer, filePath, "right")
						})
					}
				})
			})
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
// quote, code, drawing, table, image or rule.
func (a *app) markdown(b Block, size float32, ink style.Color, rec *copyRecorder, quoteDepth int, t *Tab, onFile func(path, splitSide string)) {
	pal := p()
	indent := float32(b.Depth * 18)
	switch b.Type {
	case "p":
		e := spans(b.Spans, onFile).Style(style.MaxWidth(style.Percent(100)), style.MarginStart(indent), style.FontSize(size), style.TextColor(ink))
		rec.record(e, mdPart{kind: "p", depth: b.Depth, quoteDepth: quoteDepth, spans: b.Spans})
	case "h":
		s := size + 1
		if b.Level <= 2 {
			s = size + 3
		}
		e := spans(b.Spans, onFile).Style(style.MaxWidth(style.Percent(100)), style.Margin(6, 0, 0, indent), style.FontSize(s), style.FontWeight(style.Weight(strong)), style.LetterSpacing(-0.02*s), style.LineHeight(1.25), style.TextColor(ink))
		rec.record(e, mdPart{kind: "h", level: b.Level, depth: b.Depth, quoteDepth: quoteDepth, spans: b.Spans})
	case "li":
		ui.Row().Style(style.Width(style.Fill), style.PaddingStart(indent), style.Align(style.Start)).Children(func() {
			w := size * 1.8
			if b.Mark == "·" {
				w = size + 1
			}
			ui.Text(b.Mark).Style(style.Width(w), style.FontSize(size), style.FontWeight(style.Weight(medium)), style.TextColor(pal.meta)).Unselectable()
			e := spans(b.Spans, onFile).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(size), style.TextColor(ink))
			rec.record(e, mdPart{kind: "li", mark: b.Mark, depth: b.Depth, quoteDepth: quoteDepth, spans: b.Spans})
		})
	case "quote":
		// A quote holds blocks of its own, its bar as tall as they are.
		ui.Column().Style(style.Width(style.Fill), style.MarginStart(indent), style.PaddingStart(14), style.Gap(size*0.6), style.TextColor(pal.mute)).Children(func() {
			for _, q := range b.Blocks {
				a.markdown(q, size, pal.mute, rec, quoteDepth+1, t, onFile)
			}
		})
	case "image":
		if b.Src == "" || t == nil {
			return
		}
		resolved := resolveAssetPath(b.Src, t.CWD)
		ref := fileAssetRef(resolved)
		a.ensurePicture(ref, t.ID, 384)
		caption := cmp.Or(b.Text, assetBase(resolved), resolved)
		ui.Column().Style(style.Margin(8, 0, 10, indent), style.Gap(5), style.Align(style.Start)).Unselectable().Children(func() {
			var box ui.Element
			if el, bw, bh, ok := a.imageEl(ref, 384); ok {
				w, h := float32(480), float32(300)
				if bw > 0 && bh > 0 {
					w, h = bw, bh
					if w > 640 {
						h = h * (640 / w)
						w = 640
					}
					if h > 360 {
						w = w * (360 / h)
						h = 360
					}
				}
				box = el.Fit(ui.Contain).Style(style.Width(w), style.Height(h), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.6)))
			} else {
				box = ui.Row().Style(style.Padding(12, 16), style.Background(pal.raised), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.6))).Children(func() {
					ui.Text(caption).Style(style.FontSize(small), style.TextColor(pal.meta))
				})
			}
			onPress(box.Tooltip(resolved), func() {
				if sp := clickSplit(box); sp != "" && !isWebAssetURL(resolved) && onFile != nil {
					onFile(resolved, sp)
				} else {
					a.openGalleryAt(t.ID, ref)
				}
			})
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Text(caption).Style(style.FontSize(11.5), style.TextColor(pal.meta), style.SingleLine(true))
				if !isWebAssetURL(resolved) && onFile != nil {
					sp := hover(ui.Row().Style(style.Padding(1, 4)), pal.hover).Children(func() {
						ui.Text("split").Style(style.FontSize(11), style.FontWeight(style.Weight(medium)), style.TextColor(pal.meta))
					})
					if press(sp.Tooltip("Open side by side")) {
						onFile(resolved, "right")
					}
				}
			})
		})
	case "code", "art":
		ui.Column().Style(style.Width(style.Fill), style.MarginStart(indent), style.Padding(10, 12), style.Radius(pane), style.Background(pal.recessed)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Margin(0, 0, 6)).Unselectable().Children(func() {
				if b.Lang != "" {
					label(b.Lang).Style(style.TextColor(pal.meta))
				}
				ui.Spacer()
				copyButton(b.Text)
			})
			if b.Type == "art" {
				// A drawing scrolls, its lines flush.
				ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(style.Fill)).Children(func() {
					e := ui.Text(b.Text).Style(style.NoWrap(true), style.FontSize(size-2), style.LineHeight(1.25))
					rec.record(e, mdPart{kind: "art", lang: b.Lang, quoteDepth: quoteDepth, text: b.Text})
				})
			} else {
				// Tabs draw as nothing in a text: code keeps its indentation as spaces.
				e := ui.Text(strings.ReplaceAll(b.Text, "\t", "    ")).Style(style.MaxWidth(style.Percent(100)), style.FontSize(size-2), style.LineHeight(1.5), style.TextColor(pal.fg))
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
				e.Style(style.FontSize(size-2), style.TextColor(pal.mute), style.TextBackground(pal.recessed))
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
		widths[i] = float32(n)*size/2 + 16
	}
	tableID := 0
	if rec != nil {
		rec.nextTable++
		tableID = rec.nextTable
	}
	sc := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(style.Fill), style.MarginStart(indent))
	at := ui.NewScrollState()
	// MyGo runs the carousel's wheel handler before native scrolling. A wide
	// table must claim horizontal input itself, including momentum at either edge.
	sc.TrackScroll(at).OnScroll(func(ev ui.ScrollEvent) bool {
		dx, dy := ev.Distance()
		if ev.Mods&ui.Shift != 0 && dx == 0 {
			dx, dy = dy, 0
		}
		if at.MaxX() <= 0 || abs32(dx) <= abs32(dy) {
			return false
		}
		at.ScrollTo(at.X()+dx, 0)
		return true
	}).ContextMenu(func(m *ui.Menu) {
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
						ce := spans(cell, onFile).Style(style.Width(widths[i]), style.Padding(6, 8), style.FontSize(size), style.FontWeight(style.Weight(w)), style.TextColor(ink))
						rec.record(ce, mdPart{kind: "cell", tableID: tableID, row: r, col: i, quoteDepth: quoteDepth, spans: cell})
					}
				})
			}
		})
	})
}

// The full red field is reserved for an interruption. Keep the choices reachable
// even when a tool supplies pages of arguments.
func (a *app) interrupt(ask Ask, source string, answer func(*string, []string)) {
	c := ui.Current()
	ink, paper := charcoal, style.Hex("#FF5028")
	caption := "Question"
	switch ask.Owner {
	case "permissions":
		caption = "Approval"
	case "mitosis":
		caption = "Pairing"
	}
	// Keep input on the mounted question, not its ID: a series shares one ID.
	armed := c.Now().Add(800 * time.Millisecond)
	draft := ui.NewSignal("")
	var checked []*ui.Signal[bool]
	if ask.Multi {
		for range ask.Choices {
			checked = append(checked, ui.NewSignal(false))
		}
	}
	open := watchDialog(nil, func() {
		answer(nil, nil)
		a.bump()
	})
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		bar := c.TitleBar().Get().Height
		size := c.Size().Get()
		width, height := min(size.Width, 880), size.Height-bar
		pad := min(width*0.04, 36)
		backdrop.Style(style.Background(paper))
		panel.Style(style.Direction(style.Vertical), style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Background(paper), style.Padding(bar, 0, 0), ui.Animate(&ui.Transition{Animation: opening, Opacity: true}))
		var field *ui.TextInputElement
		ui.ScrollView().Key("request:"+ask.ID).Style(style.Width(width), style.Grow(1), style.Basis(0), style.MinHeight(0)).Children(func() {
			em := min(width*0.35, height*0.24, 200)
			if height < 580 {
				em = height * 0.13
			}
			ui.Row().Style(style.Width(width-2*pad), style.Height(em), style.Margin(pad, pad, pad*1.4, pad), style.Align(style.Center)).Children(func() {
				// Scale only the width so the tall lettering renders at native resolution.
				target := min(width*0.68, em*3.1)
				ui.Box().Style(style.Width(target+pad), style.Height(em)).Children(func() {
					ui.Text(strings.ToUpper(caption)).Style(style.FontSize(em), style.FixedLineHeight(em), style.FontWeight(style.Bold), style.TextColor(ink), style.NoWrap(true), style.Width(6*em), style.Origin(0, 0), style.ScaleX(target/(float32(len(caption))*em*0.5)))
				})
				ui.Image(intervention).Style(style.Grow(1), style.Basis(0), style.Height(em*0.9), style.Margin(0.1*em, 0, 0))
			})
			first, rest, _ := strings.Cut(ask.Title, "\n")
			ui.Text(cmp.Or(first, caption)).Style(style.Width(style.Fill), style.Padding(0, pad), style.FontSize(max(20, min(width*0.05, height*0.045, 36))), style.FontWeight(style.Weight(strong)), style.LineHeight(1.15), style.TextColor(ink))
			if detail := strings.TrimSpace(strings.Join([]string{rest, ask.Message}, "\n")); detail != "" {
				ui.Text(detail).Style(style.Width(style.Fill), style.Padding(12, pad), style.FontSize(16), style.TextColor(ink)).Selectable()
			}
		})
		ui.ScrollView().Key("answers:"+ask.ID).Style(style.Width(width), style.MaxHeight(height*0.46)).Children(func() {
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
				fg, bg := ink, paper.Mix(ink, 0.06)
				if i == 0 && caption == "Question" && !ask.Multi {
					fg, bg = paper, ink
				}
				row := hover(ui.Row().Key(i).Style(style.Width(style.Fill), style.Padding(14, pad), style.Align(style.Center), style.Background(bg)), bg.Mix(fg, 0.12)).Children(func() {
					if ask.Multi {
						ui.Text(func() string {
							if checked[i].Get() {
								return "✓"
							}
							return key
						}).Style(style.Width(36), style.TextColor(fg))
					} else if ask.Owner != "mitosis" && key != "" {
						ui.Text(key).Style(style.Width(36), style.FontWeight(style.Weight(strong)), style.TextColor(fg))
					}
					ui.Text(text).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(16), style.FontWeight(style.Weight(strong)), style.TextColor(fg))
				})
				pick := func() {
					if ask.Multi {
						checked[i].Set(!checked[i].Peek())
						return
					}
					answer(&choice, nil)
				}
				onPress(row, pick)
				if ask.Owner != "mitosis" {
					bindHotkey(panel, key, func() {
						if !c.Now().Before(armed) && (field == nil || !field.Focused()) {
							pick()
						}
					})
				}
			}
		})
		if ask.Free {
			ui.Row().Style(style.Width(width), style.Padding(12, pad), style.Gap(10), style.Align(style.Center)).Children(func() {
				submit := func() {
					val := strings.TrimSpace(draft.Peek())
					var ticked []string
					for i, check := range checked {
						if check.Peek() {
							ticked = append(ticked, ask.Choices[i])
						}
					}
					if val != "" || len(ticked) > 0 {
						answer(&val, ticked)
					}
				}
				hint := "Type an answer"
				if ask.Multi {
					hint = "Optional note"
				}
				field = ui.TextInputBase(draft).Placeholder(hint).OnSubmit(submit)
				field.Style(style.Grow(1), style.MinWidth(0), style.Padding(12), style.Background(ink.Alpha(0.11)), style.TextColor(ink), style.PlaceholderColor(ink.Alpha(0.8)))
				if len(ask.Choices) == 0 {
					field.AutoFocus()
				}
				onPress(ui.Text("Send").Style(style.Padding(12, 18), style.Background(ink), style.TextColor(paper), style.FontWeight(style.Weight(strong))), submit)
			})
		}
		ui.Row().Style(style.Width(width), style.Padding(0, pad, 12), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Text(cmp.Or(source, ask.Owner)).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.SingleLine(true), style.TextColor(ink))
			onPress(ui.Text("Esc  Dismiss").Style(style.Padding(14, 0), style.TextColor(ink), style.FontWeight(style.Weight(strong))), func() { open.Set(false) })
		})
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

// modelSheet renders the persistent model & reasoning sheet inside a DialogBase that mounts
// ONCE per open session (never torn down on background Mitosis updates, mouse hover, typing,
// or reasoning clicks). The anchor rect is frozen at open time, ScrollView holds a persistent
// ScrollState, and model rows never trigger a.bump() on hover so scrolling and clicking are
// 100% reliable even while agents stream live.
func (a *app) modelSheet() {
	o, pal := a.o, p()
	if a.modelScroll == nil {
		a.modelScroll = ui.NewScrollState()
	}
	if a.modelFilterRev == nil {
		a.modelFilterRev = ui.NewSignal(0)
	}
	if a.modelPickSig == nil {
		a.modelPickSig = ui.NewSignal(a.modelPick)
	} else {
		a.modelPickSig.Set(a.modelPick)
	}
	bumpFilter := func() {
		a.modelFilterRev.Set(a.modelFilterRev.Peek() + 1)
	}
	currentTab := func() *Tab {
		if a.model == next {
			return a.defaults[a.defaultOf]
		}
		return o.tab(a.model)
	}
	t0 := currentTab()
	if t0 == nil {
		return
	}
	if a.accountsOf != t0.Peer {
		a.accountsOf, a.accounts = t0.Peer, nil
		peer := t0.Peer
		then(o, func(list []Account, err error) {
			if a.accountsOf == peer {
				a.accounts = list
				bumpFilter()
			}
		}, "accounts", "machine", peer)
	}
	if a.providersOf != t0.Peer {
		a.providersOf, a.providers = t0.Peer, nil
		peer := t0.Peer
		then(o, func(list []Provider, err error) {
			if a.providersOf == peer {
				a.providers = list
				bumpFilter()
			}
		}, "providers", "machine", peer)
	}

	computeVisible := func(t *Tab) (visible, used, models, modelProviders []string) {
		if t == nil {
			return nil, nil, nil, nil
		}
		for _, id := range t.Models {
			if prov, _, ok := strings.Cut(id, "/"); ok && prov != "" && !slices.Contains(modelProviders, prov) {
				modelProviders = append(modelProviders, prov)
			}
		}
		if a.modelProvider != "" && !slices.Contains(modelProviders, a.modelProvider) {
			a.modelProvider = ""
		}
		models = t.Models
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
		if q != "" {
			visible = fuzzyFilterModels(models, q)
			return visible, nil, models, modelProviders
		}
		def := a.defaults[t.Peer]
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
		return visible, used, models, modelProviders
	}

	pickModel := func(t *Tab, id string) {
		if t == nil {
			return
		}
		if t.ID == "" {
			a.makeDefault(t.Peer, id, "")
		} else {
			t.Model = id
			o.send("model", "tab", t.ID, "name", id)
		}
		a.model, a.query, a.modelProvider = "", "", ""
		a.restorePromptFocus()
		a.bump()
	}

	shiftReasoning := func(delta int) {
		t := currentTab()
		if t == nil || len(t.Levels) < 2 {
			return
		}
		curIdx := slices.Index(t.Levels, t.Thinking)
		if curIdx < 0 {
			curIdx = 0
		}
		nextLvl := t.Levels[(curIdx+delta+len(t.Levels))%len(t.Levels)]
		t.Thinking = nextLvl
		if t.ID == "" {
			a.makeDefault(t.Peer, "", nextLvl)
		} else {
			o.send("thinking", "tab", t.ID, "name", nextLvl)
		}
		bumpFilter()
	}

	kb := newKBList(&a.modelPick, true)
	a.modelPickSig = kb.pickSig
	movePick := func(delta int) {
		t := currentTab()
		vis, _, _, _ := computeVisible(t)
		kb.move(delta, len(vis))
	}

	open := true
	body := func() {
		// Keyboard navigation operates cleanly via signals without tearing down the sheet.
		ui.Shortcut(0, ui.KeyDown, func() { movePick(1) })
		ui.Shortcut(0, ui.KeyUp, func() { movePick(-1) })
		ui.Shortcut(ui.Ctrl, ui.KeyN, func() { movePick(1) })
		ui.Shortcut(ui.Ctrl, ui.KeyP, func() { movePick(-1) })
		ui.Shortcut(0, ui.KeyEnter, func() {
			t := currentTab()
			vis, _, _, _ := computeVisible(t)
			if len(vis) > 0 {
				pickModel(t, vis[clampIndex(a.modelPick, len(vis))])
			}
		})
		ui.Shortcut(ui.Shift, ui.KeyTab, func() { shiftReasoning(1) })
		ui.Shortcut(0, ui.KeyLeft, func() {
			if strings.TrimSpace(a.query) == "" {
				shiftReasoning(-1)
			}
		})
		ui.Shortcut(0, ui.KeyRight, func() {
			if strings.TrimSpace(a.query) == "" {
				shiftReasoning(1)
			}
		})
		ui.Shortcut(0, ui.KeyEscape, func() {
			a.model, a.query, a.modelProvider = "", "", ""
			a.restorePromptFocus()
			a.bump()
		})

		// 1. Header: current model + make default + providers ›
		type headerKey struct {
			model, thinking, defModel, where string
			home                             bool
		}
		ui.DynamicOn(func() headerKey {
			_ = a.bothRev()
			_ = a.modelFilterRev.Get()
			t := currentTab()
			if t == nil {
				return headerKey{}
			}
			var defModel string
			if d := a.defaults[t.Peer]; d != nil {
				defModel = d.Model
			}
			return headerKey{model: t.Model, thinking: t.Thinking, defModel: defModel, where: t.Where, home: t.ID == ""}
		}, func(headerKey) {
			t := currentTab()
			if t == nil {
				return
			}
			home, def := t.ID == "", a.defaults[t.Peer]
			provider, name, _ := strings.Cut(t.Model, "/")
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Padding(12, 14, 0)).Children(func() {
				dot(pal.fg, 6, false, false)
				ui.Text(cmp.Or(name, "no model")).Style(style.FontSize(14), style.FontWeight(style.Weight(strong)), style.SingleLine(true), style.Shrink(1))
				if sub := strings.Join(nonEmpty(provider, map[bool]string{true: t.Where}[home]), " · "); sub != "" {
					ui.Text(sub).Style(style.FontSize(11.5), style.TextColor(pal.meta), style.SingleLine(true), style.Shrink(1))
				}
				ui.Spacer()
				if !home && def != nil && t.Model != "" && t.Model != def.Model {
					b := ui.Row().Style(style.Padding(5, 10), style.Radius(soft), style.Align(style.Center), style.BorderWidth(1), style.BorderColor(pal.rule), style.Cursor(style.CursorPointer))
					hover(b, pal.hover)
					b.Children(func() {
						ui.Text("make default").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.fg), style.SingleLine(true))
					})
					onPress(b, func() {
						a.makeDefault(t.Peer, t.Model, t.Thinking)
						bumpFilter()
					})
				}
				provBtn := control(func() {
					ui.Text("providers ›").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.mute))
				}).Tooltip("Connect and edit providers  " + keys(","))
				onPress(provBtn, func() {
					a.model, a.query, a.modelProvider = "", "", ""
					a.push(screen{kind: "providers", peer: t.Peer})
					a.bump()
				})
			})
		})

		// 2. Persistent Search Input (never unmounts while typing or streaming!)
		in := field(&a.query, "Search models", false)
		in.Style(style.Margin(10, 12, 6)).AutoFocus()
		in.OnChange(func() {
			kb.lockPointer()
			kb.set(0)
			a.modelScroll.ScrollTo(0, 0)
			bumpFilter()
		})
		in.OnSubmit(func() {
			t := currentTab()
			vis, _, _, _ := computeVisible(t)
			if len(vis) > 0 {
				pickModel(t, vis[clampIndex(a.modelPick, len(vis))])
			}
		})

		// 3. Provider Filter Chips (rebuild only when provider filter, models, or accounts change)
		type chipKey struct {
			selected  string
			nModels   int
			nAccounts int
		}
		ui.DynamicOn(func() chipKey {
			_ = a.bothRev()
			_ = a.modelFilterRev.Get()
			t := currentTab()
			nModels := 0
			if t != nil {
				nModels = len(t.Models)
			}
			return chipKey{selected: a.modelProvider, nModels: nModels, nAccounts: len(a.accounts)}
		}, func(chipKey) {
			t := currentTab()
			_, _, _, modelProviders := computeVisible(t)
			if len(modelProviders) <= 1 {
				return
			}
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
						ui.Text("all").Style(style.FontSize(11.5), style.FontWeight(style.Weight(map[bool]int{true: medium, false: 400}[allOn])), style.TextColor(map[bool]style.Color{true: pal.fg, false: pal.meta}[allOn]), style.SingleLine(true))
					})
					onPress(allChip, func() {
						a.modelProvider = ""
						a.modelPick = 0
						a.modelPickSig.Set(0)
						a.modelScroll.ScrollTo(0, 0)
						bumpFilter()
					})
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
							ui.Text(prov).Style(style.FontSize(11.5), style.FontWeight(style.Weight(map[bool]int{true: medium, false: 400}[on])), style.TextColor(map[bool]style.Color{true: pal.fg, false: pal.mute}[on]), style.SingleLine(true))
							if sub != "" {
								ui.Text(sub).Style(style.FontSize(10.5), style.TextColor(map[bool]style.Color{true: rupture, false: pal.meta}[low]), style.SingleLine(true))
							}
						})
						onPress(chip, func() {
							if on {
								a.modelProvider = ""
							} else {
								a.modelProvider = prov
							}
							a.modelPick = 0
							a.modelPickSig.Set(0)
							a.modelScroll.ScrollTo(0, 0)
							bumpFilter()
						})
					}
				})
			})
		})

		// 4. Persistent Scrollable Model List (TrackScroll preserves Y across all updates;
		// NEVER rebuilds on hover, NEVER rebuilds on unrelated background streaming;
		// kbList locks out stationary mouse hover during keyboard arrow navigation & auto-scrolls!)
		ui.ScrollView().
			Key("model-sheet-scroll").
			TrackScroll(a.modelScroll).
			OnPointerMove(kb.onPointerMove).
			Style(style.Width(style.Fill), style.MaxHeight(300), style.Overflow(style.Scroll), style.Shrink(1), style.Padding(0, 4, 4)).
			Children(func() {
				type listKey struct {
					query     string
					provider  string
					curModel  string
					defModel  string
					nModels   int
					loaded    bool
					filterRev int
				}
				ui.DynamicOn(func() listKey {
					_ = a.bothRev()
					frev := a.modelFilterRev.Get()
					t := currentTab()
					if t == nil {
						return listKey{}
					}
					var defModel string
					if d := a.defaults[t.Peer]; d != nil {
						defModel = d.Model
					}
					return listKey{
						query:     strings.TrimSpace(a.query),
						provider:  a.modelProvider,
						curModel:  t.Model,
						defModel:  defModel,
						nModels:   len(t.Models),
						loaded:    t.Loaded,
						filterRev: frev,
					}
				}, func(k listKey) {
					t := currentTab()
					if t == nil {
						return
					}
					def := a.defaults[t.Peer]
					visible, used, models, _ := computeVisible(t)
					kb.resetRows()
					kb.clamp(len(visible))

					modelRow := func(idx int, key, short, prov, id string) {
						isDef := def != nil && id == def.Model
						chosen := id == t.Model
						row := ui.Row().Key(key).Style(
							style.Width(style.Fill),
							style.Padding(8, 12),
							style.Radius(8),
							style.Gap(10),
							style.Align(style.Center),
						)
						kb.bindRow(idx, row, pal.raised)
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
							pickModel(currentTab(), id)
						})
					}

					if k.query != "" {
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
			})

		// 5. Accounts on this provider
		type acctKey struct {
			provider  string
			nAccounts int
			filterRev int
		}
		ui.DynamicOn(func() acctKey {
			_ = a.bothRev()
			frev := a.modelFilterRev.Get()
			t := currentTab()
			var prov string
			if t != nil {
				prov, _, _ = strings.Cut(t.Model, "/")
			}
			return acctKey{provider: cmp.Or(a.modelProvider, prov), nAccounts: len(a.accounts), filterRev: frev}
		}, func(k acctKey) {
			if t := currentTab(); t != nil {
				a.accountsOn(t, k.provider)
			}
		})

		// 6. Reasoning segmented bar (isolated reactive scope: instant click, zero dialog teardown!)
		type reasoningKey struct {
			thinking  string
			levels    string
			filterRev int
		}
		ui.DynamicOn(func() reasoningKey {
			_ = a.bothRev()
			frev := a.modelFilterRev.Get()
			t := currentTab()
			if t == nil {
				return reasoningKey{}
			}
			return reasoningKey{thinking: t.Thinking, levels: strings.Join(t.Levels, ","), filterRev: frev}
		}, func(reasoningKey) {
			t := currentTab()
			if t == nil || len(t.Levels) == 0 {
				return
			}
			home := t.ID == ""
			rule(pal.rule)
			ui.Column().Style(style.Width(style.Fill), style.Padding(10, 16, 14)).Children(func() {
				ui.Row().Style(style.Width(style.Fill)).Children(func() {
					label("reasoning").Style(style.Grow(1), style.TextColor(pal.meta))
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
							cur := currentTab()
							if cur == nil {
								return
							}
							cur.Thinking = l
							if home {
								a.makeDefault(cur.Peer, cur.Model, l)
							} else {
								o.send("thinking", "tab", cur.ID, "name", l)
							}
							bumpFilter()
						})
					}
				})
			})
		})
	}
	closeModel := func() {
		a.model, a.query, a.modelProvider = "", "", ""
		a.restorePromptFocus()
	}
	// Over a screen (Providers) no prompt box shows to open out of: the sheet is a dialog there.
	if len(a.stack) > 0 {
		modal(&open, 420, body, closeModel)
	} else {
		anchor := a.modelAnchor
		if anchor.W == 0 && anchor.H == 0 && a.active != nil && a.active.modelAt.Valid() {
			anchor = a.active.modelAt.Bounds()
			if anchor.W > 0 || anchor.H > 0 {
				a.modelAnchor = anchor
			}
		}
		popoverRect(anchor, &open, 400, a.keyed, body, closeModel)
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
			label(strings.Join(nonEmpty("account", provider, t.Where), " · ")).Style(style.Grow(1), style.TextColor(pal.meta))
			if press(control(func() {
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
					delete(a.reading, peer)
					a.readDefault(peer)
				}, "account", "machine", peer, "provider", x.Provider, "account", x.ID)
			}
		}
	})
}
