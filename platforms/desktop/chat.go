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

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// size is what people write (messages, the composer), in DIPs; prose is Orb's answers. column is
// how wide the reading column is.
const size, column = 15, logWidth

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

// reading is the reading column, centred in the pane: 740 wide at most, inside its side padding.
// dockOver is how far above the composer (or the assets tray over it) the dock floats.
const dockOver = 6

func reading() ui.Element {
	return ui.Column().Style(style.Width(style.Fill), style.MaxWidth(column+2*logPad), style.Margin(0, style.AutoMargin), style.Padding(0, logPad))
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
		fmt.Fprintf(&sb, "|p:%s:%s:%s:%d", pr.ID, pr.State, pr.Detail, pr.Started)
	}
	now := time.Now()
	if a.clock != nil {
		now = a.clock()
	}
	fmt.Fprintf(&sb, ":w%v:s%d:l%d:n%s:%d", t.Waiting, t.Since, a.lingerCount(tabID, now), a.newMsg[tabID], a.newCount[tabID])
	for _, q := range t.Queued {
		fmt.Fprintf(&sb, "|q:%v:%s", q.Steer, q.Text)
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
		fmt.Fprintf(&sb, ":%s:%d:%s:%s:%v:%d:%d:%d:%v:%d", last.Key, len(last.Text), said(last.Say), last.Now, last.Live, last.Passed, last.Failed, last.MS, last.Open, len(last.Actions))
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
	a.clock = c.Now
	o, pal := a.o, p()
	tabID := t.ID
	tilePtr := a.building
	isNeighbor := a.carouselNeighbor
	chatScroll := a.chatScrollFor(tabID)

	pane := ui.Column().Key("in:"+tabID).Style(style.Position(style.Relative), style.Grow(1), style.Basis(0), style.Width(style.Fill), a.entering)
	pane.Children(func() {
		ui.DynamicOn(func() string {
			_ = a.bothRev()
			cur := o.tab(tabID)
			if cur == nil {
				return ""
			}
			return fmt.Sprintf("%s|%s|%s|%v|%d|%.2f|%v|%v", cur.Title, cur.Where, cur.CWD, cur.Busy, cur.Since, cur.Cost, a.corner, c.Theme().Dark)
		}, func(string) {
			if cur := o.tab(tabID); cur != nil {
				defer beginClickScope(c, "head:"+tabID)()
				prevBuilding := a.building
				a.building = tilePtr
				a.convHeader(cur)
				a.building = prevBuilding
			}
		})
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
			list := &transcriptList{pressed: pressed, width: ui.NewSignal(float32(0)), rows: map[string]ui.Element{}, band: ui.NewSignal("")}
			// The log and, over its top under the header, the person's last message while it is
			// scrolled above.
			ui.Column().Key("log:"+key).Style(style.Position(style.Relative), style.Grow(1), style.Basis(0), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
				// The dock floats over the log's bottom (dockAt, below); the log's last row leaves its
				// measured height plus 12 under it, so at rest its last line clears it.
				var dockSize ui.Reader[ui.Size]
				clearDock := func() style.Length {
					h := float32(0)
					if dockSize != nil {
						h = dockSize.Get().Height
					}
					return style.Px(h + dockOver + 12)
				}
				list.ListElement = ui.List(func() []turnSpan {
					_ = transcript.Get()
					cur := o.tab(tabID)
					if cur == nil {
						return nil
					}
					if a.earlierRev != nil {
						_ = a.earlierRev.Get()
					}
					tt := turns(o.rows[tabID], a.hasEarlier(cur), isNeighbor)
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
						a.earlierControl(cur.ID, list, isNeighbor)
					case span.from < span.to:
						if live := o.rows[tabID]; span.to <= len(live) && live[span.from].Key == span.key {
							first := row.Index() == 0 || a.hasEarlier(cur) && row.Index() == 1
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
							// The caret shows while text streams; under it, room for the dock floating over
							// the log's bottom.
							if cur.Streaming && !hasLiveAct && !lastLive {
								reading().Style(style.Height(18), style.Padding(0, logPad, 0, logPad)).Children(caret)
							}
							ui.Box().Key("clear-dock").Style(style.Height(clearDock))
						})
					}
				})
				// Older messages come in above the turn that was on screen, which stays where it was.
				list.HoldRow(func() (int, float32, bool) {
					ld := a.earlier[tabID]
					cur := o.tab(tabID)
					if ld == nil || ld.key == "" || cur == nil {
						return 0, 0, false
					}
					i := slices.IndexFunc(turns(o.rows[tabID], a.hasEarlier(cur), isNeighbor), func(sp turnSpan) bool { return sp.key == ld.key })
					return i, 0, i >= 0
				})
				// Sending and streaming follow the end at once or nearly: a new message never slides in.
				list.FollowEnd().FollowAnimation(ui.Animation{Duration: 120 * time.Millisecond, Ease: easeOut})
				list.OnWidth(func(w float32) { list.width.Set(w) })
				if !isNeighbor {
					if chatScroll.MaxY()-chatScroll.Y() > 28 {
						list.HoldPlace()
					}
					list.TrackScroll(chatScroll)
					if tilePtr != nil {
						tilePtr.listAt = list.Element
					}
					a.transcripts[tabID] = list
					a.watchSeen(tabID, list, chatScroll)
				}
				list.Key("list:"+key).Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.Justify(style.End))
				// The log fades into the header over its first 48px while more of it lies above, so its
				// first message reads whole at the top, and, while more of it lies below, into the panel
				// over its last 32 above the composer, or under a dock from just above the dock down.
				fadeInk := pal.panel
				list.DrawOver(func(pt *ui.Painter, r ui.Rect) {
					if isNeighbor {
						pt.FillGradient(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 48}, ui.LinearGradient{From: fadeInk, To: fadeInk.Alpha(0), Angle: 180}, 0)
						return
					}
					if k := min(chatScroll.Y(), 48) / 48; k > 0 {
						pt.FillGradient(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 48}, ui.LinearGradient{From: fadeInk.Alpha(k), To: fadeInk.Alpha(0), Angle: 180}, 0)
					}
					k := min(chatScroll.MaxY()-chatScroll.Y(), 32) / 32
					if k <= 0 {
						return
					}
					h := float32(0)
					if dockSize != nil {
						h = dockSize.Get().Height
					}
					if h <= 0 {
						pt.FillGradient(ui.Rect{X: r.X, Y: r.Y + r.H - 32, W: r.W, H: 32}, ui.LinearGradient{From: fadeInk.Alpha(0), To: fadeInk.Alpha(k), Angle: 180}, 0)
						return
					}
					// Under a dock, the log fades into the panel from 24 above the dock's top edge to 16
					// below it, and stays under the panel from there to the composer: no fragment of text
					// peeks between the dock's rows.
					top := r.Y + r.H - dockOver - h
					pt.FillGradient(ui.Rect{X: r.X, Y: top - 24, W: r.W, H: 40}, ui.LinearGradient{From: fadeInk.Alpha(0), To: fadeInk.Alpha(k), Angle: 180}, 0)
					pt.Fill(ui.Rect{X: r.X, Y: top + 16, W: r.W, H: max(r.Y+r.H-top-16, 0)}, fadeInk.Alpha(k), 0)
				})
				// The dock floats over the bottom of the log, 6 above the composer, centred in the
				// reading column: no band of its own, the log scrolling under it. The pointer passes
				// through what it leaves empty to the log.
				dockAt := ui.Column().Key("dock-at:"+key).Style(style.Attach(style.AnchorBottom, style.AnchorBottom), style.Bottom(dockOver), style.Width(style.Fill)).PassThrough(true)
				dockAt.Children(func() {
					ui.DynamicOn(transcript.Get, func(string) {
						cur := o.tab(tabID)
						if cur == nil {
							return
						}
						defer beginClickScope(c, "chat:"+tabID)()
						reading().Style(style.Gap(6)).PassThrough(true).Children(func() {
							a.dockLines(cur)
							a.dock(cur, *activity.Get())
						})
					})
				})
				dockSize = dockAt.Size()
				if !isNeighbor {
					a.lastMessageBand(tabID, list)
					a.jumpToLatest(tabID, list, func() float32 { return dockSize.Get().Height })
				}
			})
		})
		ui.DynamicOn(transcript.Get, func(string) {
			cur := o.tab(tabID)
			if cur == nil {
				return
			}
			switch {
			case len(o.rows[tabID]) > 0 || cur.Sync != "" || cur.Status != "" && !cur.Loaded:
			case !cur.Loaded:
				a.pending()
			case cur.Busy:
			case cur.Asleep:
				ui.Text("asleep, a message wakes it").Style(style.FontSize(labelSize), style.TextColor(pal.faint), style.Attach(style.AnchorCenter, style.AnchorCenter))
			default:
				ui.Text("ready").Style(style.FontSize(labelSize), style.TextColor(pal.faint), style.Attach(style.AnchorCenter, style.AnchorCenter))
			}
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

// patternBlue says another Orb is driving this computer: a raised line over the log, its device
// marked in blue, with stop and dismiss.
func patternBlue(stop, dismiss func()) {
	pal := p()
	reading().Style(style.Padding(8, logPad, 0, logPad)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Background(pal.raised), style.Radius(rowR), style.Padding(8, 8, 8, 14), style.Gap(10), style.Align(style.Center)).Children(func() {
			diamond(hue(1, pal.fg), 8)
			ui.Text("Another device is controlling this conversation.").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(small), style.TextColor(pal.fg))
			if btn("stop", true, pal.fg, pal.panel) {
				stop()
			}
			if btn("dismiss", false, pal.mute, pal.panel) {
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

// pending says a conversation's transcript is on its way, in the middle of its pane.
func (a *app) pending() {
	pal := p()
	ui.Text("Loading conversation…").Style(style.FontSize(secondary), style.TextColor(pal.faint), style.Attach(style.AnchorCenter, style.AnchorCenter))
}

// copyButton draws a quiet "copy" trigger (unselectable so drag-selection skips it)
// that flashes "copied" for 1.2s after writing trimmed text to the clipboard.
func copyButton(cp copier, text string) {
	pal := p()
	btn := ui.Row().Style(style.Height(22), style.Padding(0, 6), style.Radius(soft), style.Align(style.Center), style.Hover(style.Background(pal.recessed))).Unselectable().Children(func() {
		ui.Show(cp.copied.Get, func() {
			ui.Text("copied").Style(style.FontSize(labelSize), style.TextColor(pal.fg))
		}, func() {
			ui.Text("copy").Style(style.FontSize(labelSize), style.TextColor(pal.meta))
		})
	})
	onPress(btn, func() { cp.copy(strings.TrimSpace(text)) })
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
	if len(rows) == 1 && rows[0].Kind == "you" {
		you := rows[0]
		top := float32(18)
		if first {
			top = 12
		}
		editing := you.EntryID != "" && a.editingTab == t.ID && a.editingEntry == you.EntryID
		var youEl ui.Element
		turnRow := reading().Style(style.Padding(top, logPad, 0, logPad))
		if list != nil && list.rows != nil {
			list.rows[you.Key] = turnRow
		}
		turnRow.Children(func() {
			youEl = ui.Column().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.End)).Selectable()
			a.youBody(youEl, you, editing, t, list)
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
	a.orbTurn(rows, t, list)
}

// youBody is what the person said: a recessed block, editable in place, its branches beside it.
func (a *app) youBody(youEl ui.Element, you Row, editing bool, t *Tab, list *transcriptList) {
	pal := p()
	{
		cp := newCopier()
		acts := func() []action {
			return a.youActions(cp, t, you, func() string {
				var parts []string
				for _, s := range youEl.SelectedTexts() {
					if sub := sliceRunes(s.Text, s.Start, s.End); sub != "" {
						parts = append(parts, sub)
					}
				}
				return strings.TrimSpace(strings.Join(parts, "\n"))
			})
		}
		youEl.ContextMenu(actionMenu(acts)).Children(func() {
			if you.Via != "" {
				ui.Text("from a peer").Style(style.FontSize(labelSize), style.TextColor(pal.faint)).Unselectable()
			}
			a.pictures(you.Images, t)
			if editing {
				ui.Column().Key("edit:"+you.EntryID).Style(style.Width(style.Fill), style.MaxWidth(560), style.Padding(10, 12), style.Gap(8), style.Radius(bubbleR), style.Background(pal.recessed)).Unselectable().Children(func() {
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
						ui.Text("⏎ send · ⇧⏎ new line · esc cancel").Style(style.Grow(1), style.FontSize(labelSize), style.TextColor(pal.faint))
						cancelBtn := hover(ui.Row().Key("edit-cancel").Style(style.Padding(3, 8), style.Radius(rowR), style.Background(pal.raised)), pal.sunk).Children(func() {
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
				// Its ⋯ waits just before it, seen with the pointer over it.
				ui.Row().Group().Children(func() {
					bubble := tokensForTab(you.Text, func(p, splitSide string) {
						if full := resolveFilePath(t.CWD, p); full != "" {
							a.openFile(t.Peer, full, splitSide)
						}
					}).Style(list.share(0.72, column), style.Padding(10, 15), style.Radius(bubbleR), style.Background(pal.sunk), style.FontSize(size), style.LineHeight(1.55), style.TextColor(pal.fg))
					if you.EntryID != "" {
						bubble.OnPointer(func(ev ui.PointerEvent) {
							if ev.Kind == ui.PointerPress && ev.Clicks >= 2 {
								a.startEditMessage(t.ID, you.EntryID, you.Text)
								a.bump()
							}
						})
					}
					more(cp, acts, style.Attach(style.AnchorBottomStart, style.AnchorBottomEnd), style.Left(-4))
				})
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
					prevBtn := hover(ui.Row().Key("br-prev").Style(style.Padding(1, 6), style.Radius(soft)), pal.recessed).Children(func() {
						ui.Text("‹").Style(style.FontSize(12), style.TextColor(pal.meta))
					})
					if press(prevBtn) {
						a.rotateBranch(t.ID, you.Branches[prevIdx])
					}
					ui.Textf("%d / %d", cur+1, len(you.Branches)).Style(style.Font(machine), style.FontSize(12), style.TextColor(pal.meta))
					nextBtn := hover(ui.Row().Key("br-next").Style(style.Padding(1, 6), style.Radius(soft)), pal.recessed).Children(func() {
						ui.Text("›").Style(style.FontSize(12), style.TextColor(pal.meta))
					})
					if press(nextBtn) {
						a.rotateBranch(t.ID, you.Branches[nextIdx])
					}
				})
			}
		})
	}
}

// orbTurn is Orb's turn in its order: prose, code and tables, each run of steps folded into its
// work line where it happened.
func (a *app) orbTurn(rows []Row, t *Tab, list *transcriptList) {
	rec := newCopyRecorder()
	onFile := func(p, splitSide string) {
		if full := resolveFilePath(t.CWD, p); full != "" {
			a.openFile(t.Peer, full, splitSide)
		}
	}
	var turnEl ui.Element
	turnRow := reading().Style(style.Padding(18, logPad, 4, logPad))
	if list != nil && list.rows != nil && len(rows) > 0 {
		list.rows[rows[0].Key] = turnRow
	}
	turnRow.Children(func() {
		turnEl = ui.Column().Style(style.Width(style.Fill), style.Gap(14)).Selectable()
		a.orbRows(turnEl, rows, t, list, rec, onFile)
	})
	if sel := turnEl.SelectedTexts(); len(sel) > 0 {
		if formatted := strings.TrimSpace(rec.format(sel)); formatted != "" {
			a.lastSel = formatted
			a.lastSelTab = t.ID
			a.selSeen = true
		}
	}
}

func (a *app) orbRows(turnEl ui.Element, rows []Row, t *Tab, list *transcriptList, rec *copyRecorder, onFile func(string, string)) {
	pal := p()
	ans := answer{
		whole: func() string { return turnToMarkdown(rows) },
		selected: func() string {
			if sel := turnEl.SelectedTexts(); len(sel) > 0 {
				return strings.TrimSpace(rec.format(sel))
			}
			return ""
		},
	}
	// Elsewhere than on a paragraph, a code block or a table (a work line, between them), the
	// menu copies the whole answer.
	turnCopy := newCopier()
	turnEl.CopyData(rec.copyData).ContextMenu(actionMenu(func() []action {
		if md := ans.whole(); md != "" {
			return []action{{"Copy whole answer", func() { turnCopy.copy(md) }}}
		}
		return nil
	})).Children(func() {
		for i := 0; i < len(rows); i++ {
			r := rows[i]
			if bubbled(r) {
				// A run of the answer's words shares its bubble; a block that names pictures ends
				// it, so they show under it.
				j := i
				var media []mediaAsset
				for j < len(rows) && bubbled(rows[j]) && len(media) == 0 {
					media = extractMentionedMedia(*rows[j].Block, t.CWD)
					j++
				}
				a.answerBubbles(rows[i:j], t, rec, onFile, list, ans)
				a.mentionedMediaStrip(media, t, onFile)
				i = j - 1
				continue
			}
			switch r.Kind {
			case "md":
				if r.Block != nil {
					a.markdown(*r.Block, prose, pal.fg, rec, 0, t, onFile)
					if mentioned := extractMentionedMedia(*r.Block, t.CWD); len(mentioned) > 0 {
						a.mentionedMediaStrip(mentioned, t, onFile)
					}
				}
			case "run":
				a.workLine(r, t, list)
			case "peer":
				if r.Exchange != nil {
					// Known by its key, so the new message chip can bring it under the header.
					ex := ui.Column().Style(style.Width(style.Fill))
					if list != nil && list.rows != nil {
						list.rows[r.Key] = ex
					}
					ex.Children(func() { a.peerExchange(r, t, list) })
				}
			case "note":
				ink := pal.meta
				if r.Alarm {
					ink = pal.ruptureInk
				}
				a.folded(r.Text, ink)
			}
		}
	})
}

// prosePull is the assistant's prose set a little tighter, -0.017 em; its inline code keeps 0.
func prosePull(size float32) style.Attr { return style.LetterSpacing(-0.017 * size) }

// bubbled says a row is the answer's words, which sit in its bubble; code, tables, images and
// drawings break out under it at the column's full width.
func bubbled(r Row) bool {
	if r.Kind != "md" || r.Block == nil {
		return false
	}
	switch r.Block.Type {
	case "p", "h", "li", "quote", "rule":
		return true
	}
	return false
}

// answerBubbles is a run of the answer's words: a bubble per message, 4px apart, one step off the
// pane (recessed in light, raised in dark), at most 620 wide or 86% of the column.
func (a *app) answerBubbles(rows []Row, t *Tab, rec *copyRecorder, onFile func(string, string), list *transcriptList, ans answer) {
	pal := p()
	fill := pal.recessed
	if pal == &dark {
		fill = pal.raised
	}
	message := func(r Row) string { return r.Key[:max(strings.LastIndexByte(r.Key, '.'), 0)] }
	ui.Column().Style(style.Width(style.Fill), style.Gap(4), style.Align(style.Start)).Children(func() {
		for len(rows) > 0 {
			n := 1
			for n < len(rows) && message(rows[n]) == message(rows[0]) {
				n++
			}
			words := rows[:n]
			rows = rows[n:]
			ui.Column().Style(list.share(0.86, 620), style.Align(style.Start)).Children(func() {
				// A right-click acts on the paragraph under the pointer; the bubble's ⋯, just after
				// it and seen with the pointer over it, on the whole bubble.
				cp := newCopier()
				ui.Column().Group().Style(style.Padding(11, 15), style.Gap(10), style.Radius(bubbleR), style.Background(fill)).Children(func() {
					var blocks []Block
					for _, r := range words {
						b := *r.Block
						blocks = append(blocks, b)
						el := a.markdown(b, prose, pal.fg, rec, 0, t, onFile)
						if blockText(b) != "" {
							el.ContextMenu(actionMenu(func() []action { return a.answerActions(cp, t, blockText(b), ans) }))
						}
					}
					more(cp, func() []action { return a.answerActions(cp, t, blocksText(blocks), ans) },
						style.Attach(style.AnchorBottomEnd, style.AnchorBottomStart), style.Left(4))
				})
			})
		}
	})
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
				ui.Text(ex.Status).Style(style.FontSize(12), style.TextColor(ink))
			}
			// Another conversation is on the other end: a quiet link goes to it, so a relation walks
			// both ways.
			if ex.Scope == "peer" && ex.Peer != "" && ex.Session != "" {
				ui.Spacer()
				word, tip := "open", "Open that conversation"
				if ex.Dir == "in" {
					word, tip = "starter", "Open the conversation that started this one"
				}
				link := ui.Row().Key("exchange-link").Label(tip).Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true), style.Padding(0, 0, 0, 12)).Children(func() {
					ui.Text(word).Style(style.FontSize(secondary), style.TextColor(pal.meta), style.SingleLine(true))
					icon("chevron", 9, pal.meta)
				})
				key := "t:" + ex.Peer + "|" + ex.Session
				onPress(link, func() { a.open(key); a.bump() })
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
									ui.Text(chev).Style(style.FontSize(12), style.TextColor(pal.meta), style.SingleLine(true))
								}
							})
							if canExpand {
								list.toggle(hover(row, pal.hover), func() {
									a.expanded[chKey] = !chOpen
									a.bump()
								})
							}
							if chOpen && canExpand {
								ui.Column().Style(style.Width(style.Fill), style.Margin(0, 0, 2, 10), style.Padding(6, 8), style.Radius(soft), style.Background(pal.bg.Alpha(0.25)), style.Gap(4), foldIn()).Children(func() {
									if ptxt != "" {
										ui.Text(ptxt).Style(style.FontSize(12), style.TextColor(promptInk))
									}
									if step != "" {
										ui.Text(step).Style(style.FontSize(12), style.TextColor(pal.meta))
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
					ui.Column().Style(style.Width(style.Fill), style.Padding(8, 10), style.Radius(pane), style.Background(pal.recessed), style.Gap(4), foldIn()).Children(func() {
						if ex.Steps != "" {
							ui.Text(ex.Steps).Style(style.FontSize(12), style.TextColor(pal.meta))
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

// foldIn is how a step list or a tray opens and closes: it grows in from no height and collapses
// out, moving what is under it, over 180 ms easing out, and follows its content's height the same
// way; at once under Reduce Motion.
func foldIn() style.Attr {
	if stillNow() {
		return style.Of()
	}
	return style.Of(style.Enter(style.Opacity(0), style.Collapse(true)), style.Exit(style.Opacity(0), style.Collapse(true)),
		ui.Animate(&ui.Transition{Animation: folding, Opacity: true, Height: true}))
}

// earlierLoad is a press of earlier messages being answered: when it was pressed, how many rows the
// transcript had, and the turn on screen then, which the list holds where it was as older ones
// come in above it.
type earlierLoad struct {
	rows    int
	key     string
	arrived bool
	cancel  func()
	// nudge is how far the list was scrolled off its very top to hold the turn on screen (a list
	// at its top keeps its top, not a turn), and how much taller the control grows meanwhile, so
	// nothing on screen moves.
	nudge float32
}

// earlierGiveUp is how long earlier messages waits for older ones before it can be pressed again.
const earlierGiveUp = 10 * time.Second

// earlierControl is the control over the oldest message loaded. Pressing it never moves what is on
// screen: it turns into "Loading earlier messages" with the loader and cannot be pressed again,
// the older messages come in above the turn that was on screen, and after 10 s with nothing it
// can be pressed again.
func (a *app) earlierControl(tabID string, list *transcriptList, neighbor bool) {
	if a.earlierRev == nil {
		a.earlierRev = ui.NewSignal(0)
	}
	ui.DynamicOn(func() int {
		_ = a.earlierRev.Get()
		_ = a.o.rowRevision(tabID).Get()
		_ = a.bothRev()
		switch t := a.o.tab(tabID); {
		case a.earlierLoading(tabID):
			return 2
		case t != nil && t.Earlier:
			return 1
		}
		return 0
	}, func(state int) {
		loading := state == 2
		if state == 0 {
			// The last page came: the control's place stays, empty, while the turn on screen is held,
			// so the row the list keeps its place by stays the same.
			ui.Box().Style(style.Height(0))
			return
		}
		pal := p()
		top := float32(12)
		if ld := a.earlier[tabID]; loading && ld != nil {
			top += ld.nudge
		}
		e := reading().Style(style.Padding(top, logPad, 12, logPad), style.Align(style.Center))
		if loading {
			e.Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					telemetryLoader(pal.faint, 12, 9)
					ui.Text("Loading earlier messages").Style(style.FontSize(secondary), style.TextColor(pal.faint))
				})
			})
			return
		}
		e.Children(func() {
			ui.Text("earlier messages").Style(style.FontSize(secondary), style.TextColor(pal.faint))
		})
		if !neighbor {
			onPress(e, func() { a.loadEarlier(tabID, list) })
		}
	})
}

// hasEarlier says the log starts with the earlier messages control: while there are older
// messages to load, and while a load holds the turn on screen.
func (a *app) hasEarlier(t *Tab) bool { return t.Earlier || a.earlier[t.ID] != nil }

// earlierLoading says older messages were asked for and have not come; when they came, the hold
// on the turn that was on screen ends once they are laid out.
func (a *app) earlierLoading(tabID string) bool {
	ld := a.earlier[tabID]
	if ld == nil || ld.arrived {
		return false
	}
	if len(a.o.rows[tabID]) == ld.rows {
		return true
	}
	ld.arrived = true
	ld.cancel()
	ld.cancel = a.after(time.Second, func() { a.endEarlier(tabID, ld) })
	return false
}

// loadEarlier asks the view for older messages, holding the first turn on screen where it is.
func (a *app) loadEarlier(tabID string, list *transcriptList) {
	if a.earlierLoading(tabID) {
		return
	}
	if a.earlier == nil {
		a.earlier = map[string]*earlierLoad{}
	}
	ld := &earlierLoad{rows: len(a.o.rows[tabID])}
	if cur := a.o.tab(tabID); cur != nil && list != nil && list.ListElement != nil && list.Valid() {
		// The turn held is the first in view past the oldest one loaded, which sits closer to the
		// top while it is the first and moves its own text down once older ones come above it.
		tt := turns(a.o.rows[tabID], a.hasEarlier(cur), false)
		first, last := list.Visible()
		for i := max(first, 0); i < min(last, len(tt)); i++ {
			if tt[i].from >= 0 && tt[i].from < tt[i].to {
				ld.key = tt[i].key
				if tt[i].from > 0 {
					break
				}
			}
		}
		if at := a.chatScrollFor(tabID); first == 0 && at.Y() <= 0 {
			// At the very top the list keeps its top, not a turn: half a DIP down, the turn holds,
			// and the control grows by as much while it loads, so nothing on screen moves.
			ld.nudge = 0.5
			list.ScrollBy(ld.nudge)
		}
	}
	ld.cancel = a.after(earlierGiveUp, func() { a.endEarlier(tabID, ld) })
	a.earlier[tabID] = ld
	a.o.send("earlier", "tab", tabID)
	a.earlierRev.Set(a.earlierRev.Peek() + 1)
}

// endEarlier ends a load: nothing came in 10 s, or what came is laid out.
func (a *app) endEarlier(tabID string, ld *earlierLoad) {
	if a.earlier[tabID] != ld {
		return
	}
	delete(a.earlier, tabID)
	if a.earlierRev != nil {
		a.earlierRev.Set(a.earlierRev.Peek() + 1)
	}
}

type transcriptList struct {
	*ui.ListElement[turnSpan, string]
	pressed *ui.Signal[bool]
	width   *ui.Signal[float32]   // the list's width, told before it makes the rows in view
	rows    map[string]ui.Element // each turn made, by its key, to tell what shows of it
	band    *ui.Signal[string]    // the person's latest message while it is above the view, else ""
}

// share is a max width of frac of the reading column, at most most, in pixels from the list's
// width. A percent max width inside the transcript list was measured against another basis than
// it was laid out at, so the list sized a row by more wrapped lines than it showed and left the
// difference as blank space under the last message.
func (l *transcriptList) share(frac, most float32) style.Attr {
	return style.MaxWidth(func() style.Length {
		col := float32(column)
		if l != nil && l.width != nil {
			if w := l.width.Get(); w > 0 {
				col = min(w, column+2*logPad) - 2*logPad
			}
		}
		return style.Px(min(most, max(col, 0)*frac))
	})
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

// action is a thought or a tool call: one row of the step list that opens into a height-capped
// scrollable tray holding its full text, diff, or command and output.
func (a *app) action(x Action, t *Tab, list *transcriptList) {
	pal := p()
	key := t.ID + "\x00" + x.Key
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		a.disclosure(key, func(open bool) {
			line := stepRow(x, open)
			list.toggle(hover(line, pal.onFloat()), func() {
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

// actionOutput is what a step was given and returned, in a well one fill step down from the step
// list: a thought's text in Orb Sans, an edit's diff, or a command and its output in Term Curly.
// Colour stays in the text: added and removed lines in their diff colours, a failure's output in
// crimson.
func (a *app) actionOutput(x Action, d map[string]string) {
	pal := p()
	mono := style.Font(machine)
	copyPayload := d["output"]
	switch {
	case x.Verb == "thought":
		copyPayload = d["text"]
	case strings.TrimRight(d["diff"], "\n") != "":
		copyPayload = strings.TrimRight(d["diff"], "\n")
	case d["args"] != "" && d["output"] != "":
		copyPayload = d["args"] + "\n" + d["output"]
	}
	ui.Column().Style(style.AlignSelf(style.Stretch), style.Margin(2, 0, 6, 0), style.Radius(pane), style.Background(pal.panel), style.Overflow(style.Clip)).ContextMenu(panelMenu(func(m *ui.Menu) {
		if strings.TrimSpace(copyPayload) != "" {
			m.Item("Copy output").OnClick(func() {
				mygo.Clipboard.WriteText(copyPayload)
			})
		}
	})).Children(func() {
		ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(260), style.Padding(10, 12)).Selectable().Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				if x.Verb == "thought" {
					ui.Text(cmp.Or(d["text"], "…")).Style(style.FontSize(13.5), style.LineHeight(1.55), style.TextColor(pal.mute))
					return
				}
				if diff := strings.TrimRight(d["diff"], "\n"); diff != "" {
					ui.Column().Style(style.Width(style.Fill), style.Gap(1)).Children(func() {
						for i, l := range strings.Split(diff, "\n") {
							ink := pal.meta
							switch {
							case strings.HasPrefix(l, "+"):
								ink = pal.plus
							case strings.HasPrefix(l, "-"):
								ink = pal.minus
							}
							ui.Text(l).Key(strconv.Itoa(i)).Style(mono, style.FontSize(labelSize), style.TextColor(ink))
						}
					})
					return
				}
				if args := d["args"]; args != "" {
					if !strings.HasPrefix(args, "$ ") && x.Verb != "write" {
						label("input").Style(style.TextColor(pal.faint)).Unselectable()
					}
					ui.Text(args).Style(mono, style.MaxWidth(style.Percent(100)), style.FontSize(labelSize), style.TextColor(pal.fg))
				}
				out, ink := d["output"], pal.mute
				if d == nil {
					out = "…"
				}
				if x.Failed {
					ink = pal.failInk()
				}
				ui.Text(out).Style(mono, style.MaxWidth(style.Percent(100)), style.FontSize(labelSize), style.TextColor(ink))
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

// zoomView is how the viewer shows an image: z times its fitted size, from 1 (fit) to maxZoom, its
// top left at (x, y) in the viewport.
type zoomView struct{ z, x, y float32 }

// maxZoom is the most the viewer zooms past fit; zoomStep is what + and - zoom by; zoomEase is how
// long a zoom eases.
const (
	maxZoom  = 8
	zoomStep = 1.5
	zoomEase = 160 * time.Millisecond
)

// fitSize is an iw×ih image fitted whole in a vw×vh viewport.
func fitSize(vw, vh, iw, ih float32) (fw, fh float32) {
	if iw <= 0 || ih <= 0 {
		return 0, 0
	}
	k := min(vw/iw, vh/ih)
	return iw * k, ih * k
}

// clampView keeps a view in bounds: its zoom from fit to maxZoom, and on each axis the image
// centred while it is smaller than the viewport, else never panned past its edges.
func clampView(v zoomView, vw, vh, fw, fh float32) zoomView {
	v.z = min(max(v.z, 1), maxZoom)
	axis := func(at, size, room float32) float32 {
		if size <= room {
			return (room - size) / 2
		}
		return min(max(at, room-size), 0)
	}
	v.x, v.y = axis(v.x, fw*v.z, vw), axis(v.y, fh*v.z, vh)
	return v
}

// zoomAbout zooms v to z about the viewport's point (px, py), the point of the image under it
// staying under it, within bounds.
func zoomAbout(v zoomView, z, px, py, vw, vh, fw, fh float32) zoomView {
	v = clampView(v, vw, vh, fw, fh)
	z = min(max(z, 1), maxZoom)
	k := z / v.z
	return clampView(zoomView{z: z, x: px - (px-v.x)*k, y: py - (py-v.y)*k}, vw, vh, fw, fh)
}

// viewerZoom is the viewer's zoom easing from one view to the next, the viewport and fitted image
// it was last drawn in (what the pointer zooms and pans in), and a press on it.
type viewerZoom struct {
	from, to         zoomView
	at               time.Time // when the ease from `from` began; zero shows `to` at once
	vw, vh, fw, fh   float32
	press            ui.Point
	pressed, dragged bool
}

// shown is the view at now, and whether it still eases there.
func (z *viewerZoom) shown(now time.Time) (zoomView, bool) {
	k := float32(now.Sub(z.at)) / float32(zoomEase)
	if z.at.IsZero() || k >= 1 {
		return clampView(z.to, z.vw, z.vh, z.fw, z.fh), false
	}
	e := easeOut(max(k, 0))
	lerp := func(a, b float32) float32 { return a + (b-a)*e }
	return clampView(zoomView{lerp(z.from.z, z.to.z), lerp(z.from.x, z.to.x), lerp(z.from.y, z.to.y)}, z.vw, z.vh, z.fw, z.fh), true
}

// target is the view the zoom settles on.
func (z *viewerZoom) target() zoomView { return clampView(z.to, z.vw, z.vh, z.fw, z.fh) }

// show moves to v, easing from what shows now when ease.
func (z *viewerZoom) show(v zoomView, ease bool, now time.Time) {
	cur, _ := z.shown(now)
	z.from, z.to, z.at = cur, clampView(v, z.vw, z.vh, z.fw, z.fh), time.Time{}
	if ease {
		z.at = now
	}
}

// onImage says whether the viewport's point (x, y) falls on the image as it settles.
func (z *viewerZoom) onImage(x, y float32) bool {
	t := z.target()
	return x >= max(t.x, 0) && x <= min(t.x+z.fw*t.z, z.vw) && y >= max(t.y, 0) && y <= min(t.y+z.fh*t.z, z.vh)
}

// viewerSource is the sharpest picture of ref loaded so far, and its size.
func (a *app) viewerSource(ref string) (ui.ImageSource, float32, float32) {
	for _, px := range []int{2048, 384} {
		key := fmt.Sprint(ref, ":", px)
		if b := a.pics[key]; b != nil {
			w, h := b.Size()
			return b, float32(w), float32(h)
		}
		if sv := a.svgs[key]; sv != nil {
			w, h := sv.Size()
			return sv, w, h
		}
	}
	return nil, 0, 0
}

// viewer shows an image whole over a panel veil at 96%, fitted with 24 around it; ←/→ and the
// gallery's arrows step through the conversation's images. It zooms from fit to 8× about the
// pointer (a trackpad's pinch, ⌘ with the wheel, a double click toggling fit and 2.5×), + and -
// by 1.5×, 0 back to fit, easing in 160 ms (at once under Reduce Motion); zoomed, a drag or a
// scroll pans, never past the image's edges, and the zoom shows as a percent at the bottom right.
// A click on the veil closes it, one on the image does not; so does Escape.
func (a *app) viewer() {
	refs := a.viewRefs
	if len(refs) == 0 {
		refs = []string{a.viewing[0]}
	}
	a.viewIndex = min(max(a.viewIndex, 0), len(refs)-1)
	tab := a.viewing[1]
	c := ui.Current()

	step := func(delta int) {
		next := a.viewIndex + delta
		if next >= 0 && next < len(refs) {
			a.viewIndex = next
			a.viewing[0] = refs[next]
			a.viewZoom = viewerZoom{}
			a.bump()
		}
	}
	open := watchDialog(nil, func() {
		a.viewing = [2]string{}
		a.viewRefs = nil
		a.viewLabels = nil
		a.trimGallery()
		a.viewIndex = 0
		a.viewZoom = viewerZoom{}
		a.bump()
	})
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		const inset = 24
		var vp ui.Element
		zoom := func(v zoomView, ease bool) {
			a.viewZoom.show(v, ease && !stillNow(), c.Now())
			if vp.Valid() {
				vp.Repaint()
			}
		}
		zoomBy := func(k, px, py float32, ease bool) {
			z := &a.viewZoom
			t := z.target()
			zoom(zoomAbout(t, t.z*k, px, py, z.vw, z.vh, z.fw, z.fh), ease)
		}
		atCentre := func(k float32) func() {
			return func() { zoomBy(k, a.viewZoom.vw/2, a.viewZoom.vh/2, true) }
		}
		panel.Focusable().Label("Image viewer").OverlayShortcut(0, ui.KeyLeft, func() { step(-1) }).OverlayShortcut(0, ui.KeyRight, func() { step(1) }).
			OverlayShortcut(0, ui.KeyEqual, atCentre(zoomStep)).OverlayShortcut(ui.Shift, ui.KeyEqual, atCentre(zoomStep)).
			OverlayShortcut(0, ui.KeyMinus, atCentre(1/zoomStep)).OverlayShortcut(0, ui.Key0, func() { zoom(zoomView{z: 1}, true) })
		panel.Focus(ui.FocusOptions{PreventScroll: true})
		backdrop.Style(style.Background(style.LightDark(light.panel.Alpha(0.96), dark.panel.Alpha(0.96))))
		panel.Style(style.Width(style.Fill), style.Height(style.Fill))
		pal := p()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center)).Children(func() {
			ui.DynamicOn(a.rev.Get, func(int) {
				a.trimGallery()
				for i := max(0, a.viewIndex-1); i <= min(a.viewIndex+1, len(refs)-1); i++ {
					a.ensurePicture(refs[i], tab, 2048)
				}
				ref := refs[a.viewIndex]
				vp = ui.Box().Key("viewer-image").Label("Image").Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.MinHeight(0))
				vp.Draw(func(pt *ui.Painter, r ui.Rect) {
					z := &a.viewZoom
					src, iw, ih := a.viewerSource(ref)
					z.vw, z.vh = max(r.W-2*inset, 1), max(r.H-2*inset, 1)
					z.fw, z.fh = fitSize(z.vw, z.vh, iw, ih)
					if src == nil {
						pt.Fill(ui.Rect{X: r.X + (r.W-96)/2, Y: r.Y + (r.H-96)/2, W: 96, H: 96}, pal.raised, 0)
						return
					}
					v, easing := z.shown(pt.Now())
					if easing {
						pt.AnimationFrame()
					}
					frame := ui.Rect{X: r.X + inset, Y: r.Y + inset, W: z.vw, H: z.vh}
					pt.Clip(frame, 0, func() {
						pt.Image(src, ui.Rect{X: frame.X + v.x, Y: frame.Y + v.y, W: z.fw * v.z, H: z.fh * v.z}, ui.Contain)
					})
					if v.z > 1.005 {
						l := pt.ShapeText(fmt.Sprintf("%.0f%%", v.z*100), style.Of(style.FontSize(12), style.Font(machine)), 0)
						pt.Text(l, frame.X+frame.W-l.Width, frame.Y+frame.H+(inset-l.Height)/2, pal.faint)
					}
				})
				vp.OnPinch(func(ev ui.Pinch) { zoomBy(ev.Scale, ev.X-inset, ev.Y-inset, false) })
				vp.OnScroll(func(ev ui.ScrollEvent) bool {
					if ev.Mods&cmd != 0 {
						zoomBy(float32(math.Exp2(float64(-ev.DY/200))), ev.X-inset, ev.Y-inset, !ev.Precise)
						return true
					}
					t := a.viewZoom.target()
					if t.z <= 1 {
						return false
					}
					zoom(zoomView{t.z, t.x - ev.DX, t.y - ev.DY}, false)
					return true
				})
				vp.OnPointer(func(ev ui.PointerEvent) {
					z := &a.viewZoom
					switch ev.Kind {
					case ui.PointerPress:
						if ev.Button != 0 {
							return
						}
						z.pressed, z.dragged, z.press = true, false, ui.Point{X: ev.X, Y: ev.Y}
						if ev.Clicks == 2 {
							z.dragged = true // a double click zooms, never closes
							if t := z.target(); t.z > 1.005 {
								zoom(zoomView{z: 1}, true)
							} else {
								zoomBy(2.5, ev.X-inset, ev.Y-inset, true)
							}
						}
					case ui.PointerMove:
						if !z.pressed {
							return
						}
						dx, dy := ev.X-z.press.X, ev.Y-z.press.Y
						if !z.dragged && dx*dx+dy*dy < 9 {
							return
						}
						z.dragged, z.press = true, ui.Point{X: ev.X, Y: ev.Y}
						if t := z.target(); t.z > 1.005 {
							zoom(zoomView{t.z, t.x + dx, t.y + dy}, false)
						}
					case ui.PointerRelease:
						if z.pressed && !z.dragged && !z.onImage(ev.X-inset, ev.Y-inset) {
							open.Set(false)
						}
						z.pressed = false
					case ui.PointerCancel:
						z.pressed = false
					}
				})
			})
			ui.DynamicOn(a.rev.Get, func(int) {
				curRef := refs[a.viewIndex]
				curLabel := ""
				if a.viewIndex < len(a.viewLabels) {
					curLabel = a.viewLabels[a.viewIndex]
				}
				filePath, isFile := strings.CutPrefix(curRef, "file:")
				ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Padding(0, 0, 16, 0)).Children(func() {
					if curLabel != "" {
						ui.Text(curLabel).Style(style.MaxWidth(260), style.FontSize(small), style.TextColor(pal.meta), style.SingleLine(true), style.Ellipsis("…"))
					}
					if len(refs) > 1 {
						arrow := func(delta int, label, glyph string) {
							disabled := func() bool { _ = a.rev.Get(); i := a.viewIndex + delta; return i < 0 || i >= len(refs) }
							btn := ui.Row().Label(label).Focusable().Disabled(disabled).Style(style.Width(32), style.Height(32), style.Radius(16), style.Background(pal.raised), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
								ui.Text(glyph).Style(style.FontSize(18), style.FontWeight(style.Weight(strong)), style.TextColor(func() style.Color {
									if disabled() {
										return pal.faint
									}
									return pal.fg
								}))
							})
							onPress(btn, func() { step(delta) })
						}
						arrow(-1, "Previous image", "‹")
						ui.Text(fmt.Sprintf("%d / %d", a.viewIndex+1, len(refs))).Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.meta))
						arrow(1, "Next image", "›")
					}
					if isFile && filePath != "" {
						sp := ui.Row().Label("Open side by side").Focusable().Style(style.Padding(5, 10), style.Radius(4), style.Background(pal.raised)).Children(func() {
							ui.Text("split").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.fg))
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
// markdown draws a block and returns its element, which a caller can give a menu: none for an
// image it cannot show or a block it does not know.
func (a *app) markdown(b Block, size float32, ink style.Color, rec *copyRecorder, quoteDepth int, t *Tab, onFile func(path, splitSide string)) (el ui.Element) {
	pal := p()
	// Words sit in the answer's bubble, so their inline code takes the next step: sunk in light,
	// recessed in dark.
	codeOn := pal.sunk
	if pal == &dark {
		codeOn = pal.recessed
	}
	indent := float32(b.Depth * 18)
	switch b.Type {
	case "p":
		// Prose reads at most 70 characters wide.
		el = spans(b.Spans, onFile, codeOn).Style(style.MaxWidth(proseWidth(size)), style.MarginStart(indent), style.FontSize(size), prosePull(size), style.LineHeight(1.7), style.TextColor(ink))
		rec.record(el, mdPart{kind: "p", depth: b.Depth, quoteDepth: quoteDepth, spans: b.Spans})
	case "h":
		s := size + 1
		if b.Level <= 2 {
			s = size + 3
		}
		el = spans(b.Spans, onFile, codeOn).Style(style.MaxWidth(style.Percent(100)), style.Margin(6, 0, 0, indent), style.FontSize(s), prosePull(s), style.FontWeight(style.Weight(strong)), style.LineHeight(1.25), style.TextColor(ink))
		rec.record(el, mdPart{kind: "h", level: b.Level, depth: b.Depth, quoteDepth: quoteDepth, spans: b.Spans})
	case "li":
		el = ui.Row().Style(style.Width(style.Fill), style.PaddingStart(indent), style.Align(style.Start)).Children(func() {
			w := size * 1.8
			if b.Mark == "·" {
				w = size + 1
			}
			ui.Text(b.Mark).Style(style.Width(w), style.FontSize(size), style.FontWeight(style.Weight(medium)), style.TextColor(pal.meta)).Unselectable()
			e := spans(b.Spans, onFile, codeOn).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MaxWidth(proseWidth(size)), style.FontSize(size), prosePull(size), style.LineHeight(1.7), style.TextColor(ink))
			rec.record(e, mdPart{kind: "li", mark: b.Mark, depth: b.Depth, quoteDepth: quoteDepth, spans: b.Spans})
		})
	case "quote":
		// A quote holds blocks of its own, its bar as tall as they are.
		el = ui.Column().Style(style.Width(style.Fill), style.MarginStart(indent), style.PaddingStart(14), style.Gap(size*0.6), style.TextColor(pal.mute)).Children(func() {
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
		el = ui.Column().Style(style.Margin(8, 0, 10, indent), style.Gap(5), style.Align(style.Start)).Unselectable().Children(func() {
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
				box = el.Fit(ui.Contain).Style(style.Width(w), style.Height(h))
			} else {
				box = ui.Row().Style(style.Padding(12, 16), style.Background(pal.raised)).Children(func() {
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
				ui.Text(caption).Style(style.FontSize(12), style.TextColor(pal.meta), style.SingleLine(true))
				if !isWebAssetURL(resolved) && onFile != nil {
					sp := hover(ui.Row().Style(style.Padding(1, 4)), pal.hover).Children(func() {
						ui.Text("split").Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(pal.meta))
					})
					if press(sp.Tooltip("Open side by side")) {
						onFile(resolved, "right")
					}
				}
			})
		})
	case "code", "art":
		codeFill := pal.raised
		if pal == &dark {
			codeFill = pal.side
		}
		// Its copy key and its menu's Copy code say `copied` in the same place.
		cp := newCopier()
		el = ui.Column().Style(style.Width(style.Fill), style.MarginStart(indent), style.Padding(0, 14, 13, 14), style.Radius(rowR), style.Background(codeFill)).ContextMenu(actionMenu(func() []action {
			return []action{{"Copy code", func() { cp.copy(strings.TrimSpace(b.Text)) }}}
		})).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Height(32), style.Margin(0, -4, 0, 0), style.Align(style.Center)).Unselectable().Children(func() {
				if b.Lang != "" {
					ui.Text(b.Lang).Style(style.Font(machine), style.FontSize(labelSize), style.TextColor(pal.meta), style.SingleLine(true))
				}
				ui.Spacer()
				copyButton(cp, b.Text)
			})
			if b.Type == "art" {
				// A drawing scrolls, its lines flush.
				ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(style.Fill)).Children(func() {
					e := ui.Text(b.Text).Style(style.NoWrap(true), style.FontSize(size-2), style.LineHeight(1.25))
					rec.record(e, mdPart{kind: "art", lang: b.Lang, quoteDepth: quoteDepth, text: b.Text})
				})
			} else {
				// Tabs draw as nothing in a text: code keeps its indentation as spaces.
				e := codeText(strings.ReplaceAll(b.Text, "\t", "    "), b.Lang).Style(style.Font(machine), style.MaxWidth(style.Percent(100)), style.FontSize(13), style.LineHeight(1.6), style.TextColor(pal.fg))
				rec.record(e, mdPart{kind: "code", lang: b.Lang, quoteDepth: quoteDepth, text: b.Text})
			}
		})
	case "table":
		el = table(b.Rows, size, indent, rec, quoteDepth, onFile)
	case "rule":
		el = ui.Box().Style(style.Height(4))
	}
	return el
}

// spans is styled runs as text: bold, italic, code on a raised ground, struck, links that open.
// codeText is a code block's text with the file pane's syntax look: keywords semibold, strings
// and numbers in mute, comments in meta. A language it does not know, or a long block, stays plain.
func codeText(src, lang string) ui.Element {
	var ranges []ui.TextRange
	if len(src) <= 20_000 {
		ranges = highlightCode(src, langExt(lang), *p())
	}
	if len(ranges) == 0 {
		return ui.Text(src)
	}
	runes := []rune(src)
	return ui.RichText(func() {
		at := 0
		for _, r := range ranges {
			if r.Start < at || r.End > len(runes) || r.End <= r.Start {
				continue
			}
			if r.Start > at {
				ui.Text(string(runes[at:r.Start]))
			}
			e := ui.Text(string(runes[r.Start:r.End]))
			if r.Color.A > 0 {
				e.Style(style.TextColor(r.Color))
			}
			if r.Weight > 0 {
				e.Style(style.FontWeight(r.Weight))
			}
			at = r.End
		}
		if at < len(runes) {
			ui.Text(string(runes[at:]))
		}
	})
}

// langExt is the file extension the highlighter knows a fenced block's language by.
func langExt(lang string) string {
	switch l := strings.ToLower(strings.TrimSpace(lang)); l {
	case "golang":
		return ".go"
	case "typescript":
		return ".ts"
	case "javascript", "node":
		return ".js"
	case "python", "python3":
		return ".py"
	case "rust":
		return ".rs"
	case "bash", "shell", "zsh", "console", "shellscript":
		return ".sh"
	case "kotlin":
		return ".kt"
	case "postgres", "postgresql", "psql":
		return ".sql"
	default:
		return "." + l
	}
}

func spans(ss []Span, onFile func(path, splitSide string), codeOn style.Color) ui.Element {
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
				e.Style(style.Font(machine), style.FontSize(13.5), style.LetterSpacing(0), style.TextColor(pal.fg), style.TextBackground(codeOn))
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

// numericCell matches a table cell that reads as a quantity: digits with an optional sign or
// currency, separators, a decimal point and a short unit (4.82 ms, 26.4M ops/s, 42%, 12x).
var numericCell = regexp.MustCompile(`^[+\-\x{2212}±~≈]?[$€£¥]?\d(?:[,_']?\d)*(?:\.\d+)?(?:\s?(?:%|×|[A-Za-zµ°]{1,6}(?:/[A-Za-z]{1,6})?(?:\s[A-Za-z]{1,6}(?:/[A-Za-z]{1,6})?)?))?$`)

// numericColumns says which columns of a table (header row first) hold quantities: every body
// cell that says something reads as one. Those set right-aligned in Term Curly, their header too.
func numericColumns(rows [][][]Span) []bool {
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	num := make([]bool, cols)
	for c := range num {
	cells:
		for _, row := range rows[min(1, len(rows)):] {
			if c >= len(row) {
				continue
			}
			var b strings.Builder
			for _, s := range row[c] {
				b.WriteString(s.Text)
			}
			switch t := strings.TrimSpace(b.String()); t {
			case "", "-", "\u2013", "\u2014":
			default:
				if num[c] = numericCell.MatchString(t); !num[c] {
					break cells
				}
			}
		}
	}
	return num
}

// table sets a table flat on the pane, as the prototype draws it: no fills or rules, a faint
// header, the first column in fg and the rest in mute, and columns of quantities right-aligned in
// Term Curly with their header. Each column is as wide as its cells (text up to 28 characters,
// wrapping beyond). A table that fits in 560 spreads to the room it has up to that, its columns
// sharing it as a browser's do; a wider one scrolls sideways, and fades at the side more of it is.
// MyGo lays what scrolls out at an unbounded width, so only the one that fits can spread.
func table(rows [][][]Span, size, indent float32, rec *copyRecorder, quoteDepth int, onFile func(path, splitSide string)) ui.Element {
	pal := p()
	num := numericColumns(rows)
	cols := len(num)
	widths := make([]float32, cols)
	var total float32
	for i := range widths {
		// Orb Sans sets some 0.62 em a character, Term Curly 0.5 and a little room; 12 of padding
		// follows each cell.
		w := float32(3 * body * 0.62)
		for r, row := range rows {
			if i >= len(row) {
				continue
			}
			l := 0
			for _, s := range row[i] {
				l += len([]rune(s.Text))
			}
			switch {
			case r == 0:
				w = max(w, float32(min(l, 28))*secondary*0.62)
			case num[i]:
				w = max(w, float32(l)*13*0.52)
			default:
				w = max(w, float32(min(l, 28))*body*0.62)
			}
		}
		widths[i] = w + 12
		total += widths[i]
	}
	tableID := 0
	if rec != nil {
		rec.nextTable++
		tableID = rec.nextTable
	}
	spread := total <= 560
	cells := func() {
		for r, row := range rows {
			ui.Row().Style(style.Align(style.Baseline)).Children(func() {
				for i := range cols {
					var cell []Span
					if i < len(row) {
						cell = row[i]
					}
					ce := spans(cell, onFile, p().recessed).Style(style.Width(widths[i]))
					if spread {
						ce.Style(style.Grow(widths[i]))
					}
					switch {
					case r == 0:
						ce.Style(style.Padding(0, 12, 2, 0), style.FontSize(secondary), style.FontWeight(style.Weight(medium)), style.TextColor(pal.faint))
					case i == 0:
						ce.Style(style.Padding(6, 12, 6, 0), style.FontSize(body), style.TextColor(pal.fg))
					default:
						ce.Style(style.Padding(6, 12, 6, 0), style.FontSize(body), style.TextColor(pal.mute))
					}
					if num[i] {
						ce.Style(style.TextAlign(style.End))
						if r > 0 {
							ce.Style(style.Font(machine), style.FontSize(13), style.NoWrap(true))
						}
					}
					rec.record(ce, mdPart{kind: "cell", tableID: tableID, row: r, col: i, quoteDepth: quoteDepth, spans: cell})
				}
			})
		}
	}
	// Copy table copies it tab-separated, so it pastes into a sheet as a table; `copied` shows
	// over its top end.
	cp := newCopier()
	copyMenu := actionMenu(func() []action {
		if tsv := tableTSV(rows); tsv != "" {
			return []action{{"Copy table", func() { cp.copy(tsv) }}}
		}
		return nil
	})
	if spread {
		return ui.Column().Style(style.Width(style.Fill), style.MaxWidth(560), style.MarginStart(indent), style.Gap(2)).ContextMenu(copyMenu).Children(func() {
			cells()
			copiedNote(cp)
		})
	}
	// A wide table scrolls sideways; `copied` shows over its top end, which stays.
	return ui.Column().Style(style.Width(style.Fill), style.MarginStart(indent)).Children(func() {
		sc := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(style.Fill))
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
		}).ContextMenu(copyMenu).DrawOver(func(pt *ui.Painter, r ui.Rect) {
			if at.X() < at.MaxX()-1 {
				x := r.X + r.W - 32
				pt.FillPathGradient((&ui.Path{}).MoveTo(x, r.Y).LineTo(r.X+r.W, r.Y).LineTo(r.X+r.W, r.Y+r.H).LineTo(x, r.Y+r.H).Close(),
					ui.LinearGradient{From: pal.bg.Alpha(0), To: pal.bg, Angle: 90})
			}
		})
		sc.Children(func() {
			ui.Column().Style(style.Gap(2)).Children(cells)
		})
		copiedNote(cp)
	})
}

// The full red field is reserved for an interruption. Keep the choices reachable
// even when a tool supplies pages of arguments.
// reasoning says each level in words.
var reasoning = map[string]string{"off": "no thinking", "minimal": "barely", "low": "light", "medium": "balanced", "high": "thorough", "xhigh": "very thorough", "max": "as long as it takes"}
