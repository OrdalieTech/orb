package main

import (
	"cmp"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type tabMatch struct{ id string }

var tabGlide = ui.Animation{Duration: 165 * time.Millisecond, Ease: ui.EaseOut}

// topBar is the window's ONE single Arc-style Top Bar: ORB (Home), top-level workspace tabs
// (single chips or unified grouped split pills), +, and on the right ONLY Overview Grid + Menu.
func (a *app) topBar() {
	c := ui.Current()
	tb := c.TitleBar().Get()
	left, right := float32(10), float32(margin)
	if tb.Left > 0 {
		left = tb.Left + 16
	}
	if tb.Right > 0 {
		right = tb.Right + 12
	}
	bar := ui.Row().Key("window-topbar").Style(s.Width(s.Fill), s.Height(max(tb.Height, 44)), s.Padding(0, right, 0, left), s.Gap(8), s.Align(s.Center), s.Overflow(s.Clip)).DragWindow()
	bar.Children(func() {
		a.workspaceTabs()
		if a.shouldRemindUpdate() || a.upd.updating || a.upd.needsDownload {
			a.topBarUpdatePill()
		}
		if len(a.o.state.Tabs) > 0 {
			a.overviewButton()
		}
		a.menuMark()
	})
}

// topBarUpdatePill is a quiet, always-reachable prompt in the Top Bar when a newer Orb release is out.
func (a *app) topBarUpdatePill() {
	pal := p()
	ver := a.latestKnownVersion()
	label := "Update " + ver
	if a.upd.updating {
		label = "Updating…"
	} else if a.upd.needsDownload {
		label = "Download " + ver
	}
	pill := hover(ui.Row().Key("topbar-update").Style(s.Height(26), s.Padding(0, 10), s.Gap(6), s.Radius(rowR), s.Background(pal.fg), s.Align(s.Center)), pal.fg.Alpha(0.86)).Children(func() {
		ui.Text(label).Style(s.FontSize(labelSize), s.FontWeight(s.Weight(medium)), s.TextColor(pal.bg), s.SingleLine(true))
	})
	if press(pill.Tooltip("Install Orb "+ver)) && !a.upd.updating {
		if a.upd.needsDownload {
			openURL(cmp.Or(a.upd.releaseURL, githubReleasesURL))
			a.upd.needsDownload = false
		} else {
			a.runUpdate()
		}
	}
}

// workspaceTabs renders ORB + horizontally scrollable top-level workspace tabs (single chips
// or Arc-style grouped split pills) + pinned + launcher button.
func (a *app) workspaceTabs() {
	o, pal := a.o, p()
	if a.wsTabEls == nil {
		a.wsTabEls = map[string]ui.Element{}
	}
	clear(a.wsTabEls)
	wsScroll := a.scrollFor("ws-tabs")
	splitHint := "Alt+Click split"
	if runtime.GOOS == "darwin" {
		splitHint = "⌥Click split"
	}
	closeX := func(tip string) bool {
		btn := hover(ui.Row().Style(s.Width(18), s.Height(18), s.Radius(soft), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)), pal.bg.Alpha(0.18)).Children(func() {
			ui.Text("×").Style(s.FontSize(13), s.TextColor(pal.bg))
		}).Tooltip(tip)
		return press(btn)
	}
	paneLabel := func(t *tile, activePane, compact bool) (title, tip string, asking, live bool, unread int, dirty, isFile bool, peerColor s.Color, drawFileIcon func()) {
		peerColor = pal.fg
		if t.shell {
			title = ">_"
			tip = "Terminal"
			return
		}
		if t.tab == "" {
			title = "new session"
			tip = "New session"
			return
		}
		if isClientTab(t.tab) {
			var h int
			title, tip, h, dirty = a.clientTabMeta(t.tab)
			peerColor = hue(h, pal.fg)
			if isTermTab(t.tab) && compact {
				title = ">_"
			}
			if isFileTab(t.tab) {
				isFile = true
				ink := pal.mute
				if activePane {
					ink = pal.bg
				}
				if m, _, ok := parseFileTab(t.tab); ok && m == "mitosis" {
					peerColor = pal.active
					drawFileIcon = func() { ui.Text("◈").Style(s.FontSize(12), s.TextColor(ink)) }
				} else {
					drawFileIcon = func() { glyph(icFile, 12, ink) }
				}
			}
			return
		}
		if tab := o.tab(t.tab); tab != nil {
			title = cmp.Or(tab.Title, "new session")
			tip = strings.Join(nonEmpty(tab.Title, strings.Join(nonEmpty(tab.Where, tidy(tab.CWD)), " · "), tab.Status), "\n")
			asking = tab.Ask != nil
			live = tab.Busy || strings.TrimSpace(tab.Status) != ""
			unread = tab.Unread
			peerColor = hue(o.hue(tab.Peer), pal.fg)
			return
		}
		title = "opening…"
		tip = "Opening…"
		live = true
		return
	}

	ui.Row().Key("ws-strip").Style(s.Gap(4), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Overflow(s.Clip), s.Align(s.Center)).Children(func() {
		// ORB (Home) pinned at left — progressively illuminates at 120Hz as you swipe left to Home.
		orbBtn := ui.Row().Key("orb").Style(
			s.Height(26), s.Padding(0, 7), s.Radius(0), s.NoShrink(true), s.Align(s.Center),
			s.Background(func() s.Color {
				if a.home {
					return pal.fg
				}
				return pal.hover.Alpha(a.homeFocusProgress())
			}),
		)
		if !a.home {
			hover(orbBtn, pal.hover)
		}
		orbBtn.Children(func() {
			wordmark(map[bool]s.Color{true: pal.bg, false: pal.mute}[a.home])
		}).Tooltip("Home  " + keys("N"))
		if press(orbBtn) {
			a.show("")
		}

		// Horizontally scrollable workspace tabs strip (hidden scrollbar, mouse wheel horizontal support)
		tabsStrip := ui.Row().
			Key("ws-tabs-scroll").
			Scrollbars(false).
			TrackScroll(wsScroll).
			Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(32), s.Align(s.Center)).
			OnScroll(func(ev ui.ScrollEvent) bool {
				dx, dy := ev.DX, ev.DY
				if !ev.Precise {
					dx, dy = ev.Distance()
				}
				delta := dx
				if abs32(dy) > abs32(dx) {
					delta = dy
				}
				if delta != 0 {
					nextX := min(max(wsScroll.X()+delta, 0), wsScroll.MaxX())
					wsScroll.ScrollTo(nextX, 0)
					return true
				}
				return false
			})
		// Size arrives after layout. On mount, use bounded flex unless restoring
		// overflow, where the minimum row width preserves the scroll position.
		viewport := tabsStrip.Size()
		overflowing := ui.Untrack(wsScroll.MaxX) > 0
		tabsStrip.Style(s.Overflow(func() s.OverflowMode {
			if viewport.Get().Width == 0 && !overflowing {
				return s.Clip
			}
			return s.ScrollX
		}))
		var row, selected, focused ui.Element
		wss := slices.Clone(a.workspaces)
		// Estimate strip width on mount before viewport measures so the first frame packs cleanly.
		estW := max(float32(220), ui.Current().Size().Get().Width-180)
		stripW := func() float32 {
			if w := viewport.Get().Width; w > 0 {
				return w
			}
			return estW
		}
		type wsSnap struct {
			ws     *workspace
			wsID   string
			wsIdx  int
			active bool
			panes  []*tile
			labels []struct {
				title, tip   string
				asking, live bool
				unread       int
				dirty        bool
				isFile       bool
				peerColor    s.Color
				drawFileIcon func()
			}
		}
		snaps := make([]wsSnap, 0, len(wss))
		inputs := make([]tabLayoutInput, 0, len(wss))
		for i, ws := range wss {
			if ws == nil || ws.root == nil {
				continue
			}
			panes := ws.root.tiles(nil)
			if len(panes) == 0 {
				continue
			}
			wsActive := !a.home && a.activeWS == i
			snap := wsSnap{ws: ws, wsID: ws.id, wsIdx: i, active: wsActive, panes: panes}
			if len(panes) <= 1 {
				pane := panes[0]
				title, tip, asking, live, unread, dirty, isFile, peerColor, drawFileIcon := paneLabel(pane, wsActive, false)
				if pane.tab != "" {
					tip = strings.Join(nonEmpty(tip, splitHint), "\n")
				}
				snap.labels = append(snap.labels, struct {
					title, tip   string
					asking, live bool
					unread       int
					dirty        bool
					isFile       bool
					peerColor    s.Color
					drawFileIcon func()
				}{title, tip, asking, live, unread, dirty, isFile, peerColor, drawFileIcon})
				inputs = append(inputs, tabLayoutInput{
					title: title, active: wsActive, asking: asking, unread: unread, dirty: dirty, isFile: isFile,
				})
			} else {
				pInputs := make([]tabPaneInput, len(panes))
				for pi, panePtr := range panes {
					paneFocused := wsActive && a.active == panePtr
					title, tip, asking, live, unread, dirty, isFile, peerColor, drawFileIcon := paneLabel(panePtr, paneFocused, true)
					tip = strings.Join(nonEmpty(tip, keys("⇧U")+" detach"), "\n")
					snap.labels = append(snap.labels, struct {
						title, tip   string
						asking, live bool
						unread       int
						dirty        bool
						isFile       bool
						peerColor    s.Color
						drawFileIcon func()
					}{title, tip, asking, live, unread, dirty, isFile, peerColor, drawFileIcon})
					pInputs[pi] = tabPaneInput{title: title, active: paneFocused, asking: asking, dirty: dirty, isFile: isFile}
				}
				inputs = append(inputs, tabLayoutInput{active: wsActive, panes: pInputs})
			}
			snaps = append(snaps, snap)
		}
		layout := ui.NewMemo(func() int { return int(stripW()) })
		layoutFor := func() tabLayoutResult {
			return computeTabLayout(inputs, float32(layout.Get()))
		}
		initial := computeTabLayout(inputs, stripW())
		tabsStrip.Children(func() {
			row = ui.Row().Style(s.Gap(func() float32 { return layoutFor().gap }), s.Basis(func() s.Length {
				w := viewport.Get().Width
				if w == 0 && !overflowing {
					return s.Fill
				}
				return s.Px(w)
			}))
		})
		row.Children(func() {
			for idx, snap := range snaps {
				wsPtr := snap.ws
				wsIdx := snap.wsIdx
				wsID := snap.wsID
				panes := snap.panes
				wsActive := snap.active
				tabIdx := idx
				lay := initial.items[tabIdx]
				itemLay := func() tabLayoutItem {
					res := layoutFor()
					if tabIdx < len(res.items) {
						return res.items[tabIdx]
					}
					return lay
				}
				animAttr := ui.Animate(&ui.Transition{Match: tabMatch{wsID}, Animation: tabGlide, Position: true, Width: true, Colors: true})

				if len(panes) <= 1 {
					pane := panes[0]
					lbl := snap.labels[0]
					tip, asking, live, unread, dirty, drawFileIcon := lbl.tip, lbl.asking, lbl.live, lbl.unread, lbl.dirty, lbl.drawFileIcon
					askInk := s.RGB(255, 255, 255)
					if ui.Current().Theme().Dark {
						askInk = pal.bg
					}
					// Pure Polarity: flat unframed text when idle, sharp 1px outline when running,
					// solid ink fill when active, solid vermilion fill when asking.
					e := ui.Row().Key(wsID).Style(
						s.Height(26), s.NoShrink(true), s.Overflow(s.Clip), s.Radius(0), s.Align(s.Center),
						s.Width(func() s.Length { return s.Px(itemLay().w) }),
						s.PaddingStart(func() float32 { return itemLay().padL }),
						s.PaddingEnd(func() float32 { return itemLay().padR }),
						s.Gap(func() float32 { return itemLay().innerGap }),
						s.Background(func() s.Color {
							switch {
							case wsActive:
								return pal.fg
							case asking:
								return rupture
							default:
								return pal.hover.Alpha(a.wsFocusProgress(wsIdx))
							}
						}),
						animAttr,
					)
					if !wsActive && !asking {
						hover(e, pal.hover)
					}
					e.Children(func() {
						if drawFileIcon != nil {
							drawFileIcon()
						}
						if !a.renameField(pane.tab) {
							ui.Text(func() string { return itemLay().label }).Style(
								s.Grow(1), s.Basis(0), s.MinWidth(0),
								s.FontSize(small), s.SingleLine(true), s.Ellipsis("…"),
								s.FontWeight(func() s.Weight {
									if wsActive || asking || unread > 0 || a.wsFocusProgress(wsIdx) >= 0.45 {
										return s.Weight(strong)
									}
									return s.Weight(400)
								}),
								s.TextColor(func() s.Color {
									switch {
									case wsActive:
										return pal.bg
									case asking:
										return askInk
									case live:
										return pal.fg
									default:
										return pal.mute.Mix(pal.fg, a.wsFocusProgress(wsIdx))
									}
								}),
							)
						}
						if dirty {
							ui.Text("•").Style(s.FontSize(small), s.FontWeight(s.Weight(strong)), s.TextColor(p().ruptureInk))
						}
						if unread > 0 && !wsActive && !asking {
							badge := "(" + map[bool]string{true: "99+", false: strconv.Itoa(unread)}[unread > 99] + ")"
							if lay.badgeMode == "compact" {
								badge = map[bool]string{true: "99", false: strconv.Itoa(unread)}[unread > 99]
							}
							ui.Text(badge).Style(s.TextColor(pal.fg), s.FontSize(labelSize+1), s.FontWeight(s.Weight(strong)))
						}
						// A file or terminal tab closes; a conversation never does.
						if wsActive && isClientTab(pane.tab) {
							if closeX("Close  " + keys("W")) {
								if curIdx := slices.Index(a.workspaces, wsPtr); curIdx >= 0 {
									a.closeWorkspacePane(curIdx, pane)
								}
							}
						}
					}).Tooltip(tip)
					a.wsTabEls[wsID] = e
					if wsActive {
						a.wsLastScrolledID = wsID
						selected = e
					}
					a.carry(e, carried{tab: pane.tab, ws: wsIdx + 1})
					e.ContextMenu(panelMenu(func(m *ui.Menu) {
						if t := o.tab(pane.tab); t != nil {
							a.refreshItem(m, t.ID)
							m.Item("Rename…").OnClick(func() {
								a.renameTab(*t)
								a.bump()
							})
						}
						if pane.tab != "" {
							m.Item("Split into current tab").OnClick(func() {
								a.place(a.active, "right", pane.tab, false)
								a.bump()
							})
						}
						if isClientTab(pane.tab) {
							m.Item("Close").Shortcut(cmd, ui.KeyW).OnClick(func() {
								a.closeWorkspacePane(wsIdx, pane)
								a.bump()
							})
						}
					}))
					if press(e) {
						if sp := clickSplit(e); sp != "" && pane.tab != "" {
							a.place(a.active, sp, pane.tab, false)
						} else {
							a.selectWorkspace(wsIdx, true)
						}
					}
					e.OnPointer(func(ev ui.PointerEvent) {
						if ev.Kind == ui.PointerPress && ev.Clicks >= 2 {
							if t := o.tab(pane.tab); t != nil {
								a.renameTab(*t)
								a.bump()
							}
						}
					})
					continue
				}

				// Multi-pane split workspace: ONE unified sharp-edged grouped pill with hairline border.
				pill := ui.Row().Key(wsID).Style(
					s.Height(26), s.NoShrink(true), s.Overflow(s.Clip), s.Radius(0), s.Align(s.Center),
					s.Width(func() s.Length { return s.Px(itemLay().w) }),
					s.Background(func() s.Color {
						return pal.recessed.Mix(pal.raised, a.wsFocusProgress(wsIdx))
					}),
					animAttr,
				)
				pill.Children(func() {
					askInk := s.RGB(255, 255, 255)
					if ui.Current().Theme().Dark {
						askInk = pal.bg
					}
					for pi, pane := range panes {
						panePtr := pane
						paneIdx := pi
						paneFocused := wsActive && a.active == panePtr
						lbl := snap.labels[pi]
						title, tip, asking, live, dirty, drawFileIcon := lbl.title, lbl.tip, lbl.asking, lbl.live, lbl.dirty, lbl.drawFileIcon
						pLay := func() tabPaneLayout {
							it := itemLay()
							if paneIdx < len(it.panes) {
								return it.panes[paneIdx]
							}
							return tabPaneLayout{w: 72, padL: 5, padR: 4, innerGap: 4, label: title}
						}
						sub := ui.Row().Key(fmt.Sprintf("%s-%d", wsID, pi)).Style(
							s.Height(24), s.NoShrink(true), s.Overflow(s.Clip), s.Align(s.Center),
							s.Width(func() s.Length { return s.Px(pLay().w) }),
							s.PaddingStart(func() float32 { return pLay().padL }),
							s.PaddingEnd(func() float32 { return pLay().padR }),
							s.Gap(func() float32 { return pLay().innerGap }),
						)
						switch {
						case paneFocused:
							focused = sub
							sub.Style(s.Background(pal.fg))
						case asking:
							sub.Style(s.Background(rupture))
						default:
							hover(sub, pal.hover)
						}
						sub.Children(func() {
							if drawFileIcon != nil {
								drawFileIcon()
							}
							ui.Text(func() string { return pLay().label }).Style(
								s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(small), s.SingleLine(true), s.Ellipsis("…"),
								s.FontWeight(func() s.Weight {
									if paneFocused || asking || (!wsActive && a.wsFocusProgress(wsIdx) >= 0.45 && pi == 0) {
										return s.Weight(strong)
									}
									return s.Weight(400)
								}),
								s.TextColor(func() s.Color {
									switch {
									case paneFocused:
										return pal.bg
									case asking:
										return askInk
									case live:
										return pal.fg
									case !wsActive && pi == 0:
										return pal.mute.Mix(pal.fg, a.wsFocusProgress(wsIdx))
									default:
										return pal.mute
									}
								}),
							)
							if dirty {
								ui.Text("•").Style(s.FontSize(small), s.FontWeight(s.Weight(strong)), s.TextColor(p().ruptureInk))
							}
							if paneFocused {
								if closeX("Close pane  " + keys("W")) {
									if curIdx := slices.Index(a.workspaces, wsPtr); curIdx >= 0 {
										a.closeWorkspacePane(curIdx, panePtr)
									}
								}
							}
						}).Tooltip(tip)
						sub.ContextMenu(panelMenu(func(m *ui.Menu) {
							m.Item("Move to own tab").Shortcut(cmd|ui.Shift, ui.KeyU).OnClick(func() {
								a.detachPane(wsIdx, panePtr)
								a.bump()
							})
							m.Item("Separate all tabs").OnClick(func() {
								a.unsplitWorkspace(wsIdx)
								a.bump()
							})
							m.Separator()
							m.Item("Split right").Shortcut(cmd, ui.KeyD).OnClick(func() {
								a.selectWorkspace(wsIdx, true)
								a.split(panePtr, "right", &tile{})
								a.bump()
							})
							m.Item("Split down").Shortcut(cmd|ui.Shift, ui.KeyD).OnClick(func() {
								a.selectWorkspace(wsIdx, true)
								a.split(panePtr, "bottom", &tile{})
								a.bump()
							})
							if t := o.tab(panePtr.tab); t != nil {
								m.Separator()
								a.refreshItem(m, t.ID)
								m.Item("Rename…").OnClick(func() {
									a.selectWorkspace(wsIdx, true)
									a.activate(panePtr)
									a.renameTab(*t)
									a.bump()
								})
							}
							m.Separator()
							m.Item("Close pane").Shortcut(cmd, ui.KeyW).OnClick(func() {
								a.closeWorkspacePane(wsIdx, panePtr)
								a.bump()
							})
						}))
						if press(sub) {
							a.selectWorkspace(wsIdx, true)
							a.activate(panePtr)
						}
					}
					if wsActive {
						sepBtn := hover(ui.Row().Key(wsID+"-unsplit").Style(s.Width(24), s.Height(26), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)), pal.hover)
						sepBtn.Children(func() {
							glyph(icExternal, 11, pal.meta)
						}).Tooltip("Separate split tabs")
						if press(sepBtn) {
							if curIdx := slices.Index(a.workspaces, wsPtr); curIdx >= 0 {
								a.unsplitWorkspace(curIdx)
							}
						}
					}
				})
				a.wsTabEls[wsID] = pill
				if wsActive {
					a.wsLastScrolledID = wsID
					selected = pill
				}
				a.carry(pill, carried{ws: wsIdx + 1})
			}
		})
		if selected.Valid() {
			ui.Watch(viewport.Get, func(size, _ ui.Size) {
				if size.Width <= 0 {
					return
				}
				target := selected
				if focused.Valid() && selected.Bounds().W > size.Width {
					target = focused
				}
				target.ScrollIntoView(ui.ScrollIntoViewOptions{})
			})
		}

		// + opens ⌘T Launcher, pinned cleanly after the scrollable strip so it is never pushed off-screen
		plus := ui.Row().Key("+").Style(s.Width(28), s.Height(28), s.Radius(6), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text("+").Style(s.FontSize(18), s.TextColor(pal.mute))
		}).Tooltip("New tab  " + keys("T"))
		if press(hover(plus, pal.hover)) {
			a.openLauncher()
		}
	})
}

// menuMark is the menu at the window's top right, as the phone's: the conversation shown, the
// machine it runs on (this computer on Home), the Mitosis, Settings.
func (a *app) menuMark() {
	o, pal := a.o, p()
	t := o.tab(a.tab)
	peer := o.state.Self
	if t != nil {
		peer = t.Peer
	}
	e := ui.Row().Style(s.Width(28), s.Height(28), s.Radius(6), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		feather(icMenu, 15, pal.mute)
	}).Tooltip("Menu")
	hover(e, pal.hover)
	e.Menu(panelMenu(func(m *ui.Menu) {
		if t != nil {
			a.refreshItem(m, t.ID)
			m.Item("Rename “" + cmp.Or(t.Title, "new session") + "”").OnClick(func() {
				a.renameTab(*t)
				a.bump()
			})
			m.Item("Terminal").Shortcut(cmd, ui.KeyJ).OnClick(func() {
				a.terminalOf(t.ID)
				a.bump()
			})
			m.Separator()
		}
		m.Item("Providers · " + a.machineName(peer)).OnClick(func() {
			reread()
			a.stack = []screen{{kind: "providers", peer: peer}}
			a.bump()
		})
		m.Item("Plugins · " + a.machineName(peer)).OnClick(func() {
			reread()
			a.stack = []screen{{kind: "plugins", peer: peer}}
			a.bump()
		})
		m.Item("MCP · " + a.machineName(peer)).OnClick(func() {
			reread()
			a.stack = []screen{{kind: "mcp", peer: peer}}
			a.bump()
		})
		m.Item("A folder on " + a.machineName(peer) + "…").OnClick(func() {
			a.explore(peer)
			a.bump()
		})
		m.Separator()
		m.Item("Devices · " + o.state.Summary).OnClick(func() {
			reread()
			a.stack = []screen{{kind: "mitosis", peer: o.state.Self}}
			a.bump()
		})
		m.Item("Settings").Shortcut(cmd, ui.KeyComma).OnClick(func() {
			a.settings()
			a.bump()
		})
	}))
}

// renameField edits a row's name in place, the whole of it, when it is the one renamed: Return or
// leaving the field saves it, Escape leaves it as it was.
func (a *app) refreshItem(m *ui.Menu, id string) {
	m.Item("Refresh conversation").OnClick(func() { a.o.send("tab.sync", "tab", id) })
}

func (a *app) renameField(row string) bool {
	r := a.rename
	if r == nil || r.row != row {
		return false
	}
	save := func() {
		if name := strings.TrimSpace(r.name); name != "" {
			r.apply(name)
		}
		a.rename = nil
		a.bump()
	}
	rSig := a.strSig("rename:"+row, &r.name)
	in := ui.TextInputBase(rSig).OnChange(func() { r.name = rSig.Get() }).OnSubmit(save)
	in.Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextColor(p().fg)).AutoFocus()
	ui.Shortcut(0, ui.KeyEscape, func() { a.rename = nil; a.bump() })
	return true
}

func (a *app) loadArchived() {
	a.archivedLoading = true
	then(a.o, func(r struct{ Entries []Entry }, err error) {
		a.archivedLoading = false
		if !a.palette || !a.showArchived {
			return
		}
		defer a.bumpOverlayFilter()
		if err != nil {
			a.say(err.Error())
			return
		}
		a.archived = r.Entries
	}, "threads.archived")
}

func (a *app) unarchiveThread(e Entry) {
	a.archived = slices.DeleteFunc(a.archived, func(x Entry) bool { return x.Key == e.Key })
	a.bumpOverlayFilter()
	then(a.o, func(_ struct{}, err error) {
		if err != nil {
			a.say(err.Error())
			a.loadArchived()
		}
	}, "archive", "key", e.Key, "archived", false)
}
