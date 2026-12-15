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
	pill := hover(ui.Row().Key("topbar-update").Style(s.Height(24), s.Padding(0, 9), s.Gap(6), s.Radius(99), s.Background(pal.fg), s.Align(s.Center)), pal.fg.Alpha(0.86)).Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.FontWeight(s.Weight(medium)), s.TextColor(pal.bg), s.SingleLine(true))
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
	bindWSDrag := func(el ui.Element, wsID string, wsIdx int) {
		el.OnDragOver(func(v carried, over bool) {
			if v.ws <= 0 || v.ws-1 == wsIdx {
				return
			}
			if over {
				after := v.ws-1 < wsIdx
				if a.wsDragOverID != wsID || a.wsDragAfter != after {
					a.wsDragOverID = wsID
					a.wsDragAfter = after
					a.bump()
				}
			} else if a.wsDragOverID == wsID {
				a.wsDragOverID = ""
				a.wsDragAfter = false
				a.bump()
			}
		})
		el.OnDrop(func(v carried, _ ui.Point) {
			wasDragOver := a.wsDragOverID != ""
			a.wsDragOverID = ""
			a.wsDragAfter = false
			if v.ws > 0 && v.ws-1 != wsIdx {
				a.reorderWorkspace(v.ws-1, wsIdx)
				a.bump()
			} else if wasDragOver {
				a.bump()
			}
		})
		if a.wsDragOverID == wsID {
			after := a.wsDragAfter
			el.DrawOver(func(pt *ui.Painter, r ui.Rect) {
				x := r.X
				if after {
					x = r.X + r.W - 2
				}
				pt.Fill(ui.Rect{X: x, Y: r.Y + 4, W: 2, H: r.H - 8}, rupture, 1)
			})
		}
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
					drawFileIcon = func() { ui.Text("◈").Style(s.FontSize(11), s.TextColor(ink)) }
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
				animAttr := s.Of()
				if a.wsDragOverID == "" {
					animAttr = ui.Animate(&ui.Transition{Match: tabMatch{wsID}, Animation: tabGlide, Position: true, Width: true, Colors: true})
				}

				if len(panes) <= 1 {
					pane := panes[0]
					lbl := snap.labels[0]
					tip, asking, live, unread, dirty, peerColor, drawFileIcon := lbl.tip, lbl.asking, lbl.live, lbl.unread, lbl.dirty, lbl.peerColor, lbl.drawFileIcon
					askInk := s.RGB(255, 255, 255)
					if ui.Current().Theme().Dark {
						askInk = pal.bg
					}
					// Pure Polarity: flat unframed text when idle, sharp 1px outline when running,
					// solid ink fill when active, solid vermilion fill when asking.
					e := ui.Row().Key(wsID).Style(
						s.Height(26), s.NoShrink(true), s.Overflow(s.Clip), s.Radius(0), s.Align(s.Center),
						s.BorderWidth(1),
						s.Width(func() s.Length { return s.Px(itemLay().w) }),
						s.PaddingStart(func() float32 { return itemLay().padL }),
						s.PaddingEnd(func() float32 { return itemLay().padR }),
						s.Gap(func() float32 { return itemLay().innerGap }),
						s.BorderColor(func() s.Color {
							switch {
							case wsActive:
								return pal.fg
							case asking:
								return rupture
							case live:
								return peerColor
							default:
								return s.Transparent
							}
						}),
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
							ui.Text("•").Style(s.FontSize(small), s.FontWeight(s.Weight(strong)), s.TextColor(rupture))
						}
						if unread > 0 && !wsActive && !asking {
							badge := "(" + map[bool]string{true: "99+", false: strconv.Itoa(unread)}[unread > 99] + ")"
							if lay.badgeMode == "compact" {
								badge = map[bool]string{true: "99", false: strconv.Itoa(unread)}[unread > 99]
							}
							ui.Text(badge).Style(s.TextColor(pal.fg), s.FontSize(labelSize+1), s.FontWeight(s.Weight(strong)))
						}
						if wsActive {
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
					bindWSDrag(e, wsID, wsIdx)
					e.ContextMenu(func(m *ui.Menu) {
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
						if wsIdx > 0 {
							m.Item("Move left").OnClick(func() {
								a.reorderWorkspace(wsIdx, wsIdx-1)
								a.bump()
							})
						}
						if wsIdx+1 < len(a.workspaces) {
							m.Item("Move right").OnClick(func() {
								a.reorderWorkspace(wsIdx, wsIdx+1)
								a.bump()
							})
						}
						m.Item("Close").Shortcut(cmd, ui.KeyW).OnClick(func() {
							a.closeWorkspacePane(wsIdx, pane)
							a.bump()
						})
					})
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
					s.Height(26), s.NoShrink(true), s.Overflow(s.Clip), s.Radius(0), s.Align(s.Center), s.BorderWidth(1), s.BorderColor(pal.rule),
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
						title, tip, asking, live, dirty, peerColor, drawFileIcon := lbl.title, lbl.tip, lbl.asking, lbl.live, lbl.dirty, lbl.peerColor, lbl.drawFileIcon
						pLay := func() tabPaneLayout {
							it := itemLay()
							if paneIdx < len(it.panes) {
								return it.panes[paneIdx]
							}
							return tabPaneLayout{w: 72, padL: 5, padR: 4, innerGap: 4, label: title}
						}
						sub := ui.Row().Key(fmt.Sprintf("%s-%d", wsID, pi)).Style(
							s.Height(24), s.NoShrink(true), s.Overflow(s.Clip), s.Align(s.Center),
							s.BorderWidth(1),
							s.Width(func() s.Length { return s.Px(pLay().w) }),
							s.PaddingStart(func() float32 { return pLay().padL }),
							s.PaddingEnd(func() float32 { return pLay().padR }),
							s.Gap(func() float32 { return pLay().innerGap }),
							s.BorderColor(func() s.Color {
								if !paneFocused && !asking && live {
									return peerColor
								}
								return s.Transparent
							}),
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
								ui.Text("•").Style(s.FontSize(small), s.FontWeight(s.Weight(strong)), s.TextColor(rupture))
							}
							if paneFocused {
								if closeX("Close pane  " + keys("W")) {
									if curIdx := slices.Index(a.workspaces, wsPtr); curIdx >= 0 {
										a.closeWorkspacePane(curIdx, panePtr)
									}
								}
							}
						}).Tooltip(tip)
						sub.ContextMenu(func(m *ui.Menu) {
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
						})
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
				bindWSDrag(pill, wsID, wsIdx)
			}
		})
		if selected.Valid() {
			ui.Watch(viewport.Get, func(size, _ ui.Size) {
				if size.Width <= 0 || a.wsDragOverID != "" {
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

// tabChips are a tile's tabs, at the left of its bar: the conversations open in it, as a
// browser's. Each says what it does (asks, unread, working, opening); a click shows it, a double
// click renames it, × closes it (its Orb runs on), a drag takes it to another tile or a side.
// Home shows as a tab of its own while the tile shows it; + opens it.
func (a *app) tabChips(x *tile) {
	o, pal := a.o, p()
	chip := func(key string, on bool, body func(hovered bool)) ui.Element {
		e := ui.Row().Key(key).Style(s.Height(28), s.Padding(0, 6, 0, 10), s.Gap(7), s.Radius(6), s.Shrink(1), s.MinWidth(0), s.Align(s.Center))
		if on {
			e.Style(s.Background(pal.recessed))
		} else {
			hover(e, pal.hover)
		}
		return e.Children(func() { body(on) })
	}
	closeX := func(tip string) bool {
		return press(ui.Row().Style(s.Width(18), s.Height(18), s.Radius(soft), s.Justify(s.Center)).Children(func() {
			ui.Text("×").Style(s.FontSize(14), s.TextColor(pal.meta))
		}).Tooltip(tip))
	}
	// ORB, first in the window's first tile as on the phone, is Home: a new session, the
	// conversations open, every thread.
	home := x.tab == ""
	// Tabs past the bar's room narrow, as a browser's, down to a few letters each; those that do not
	// fit then wait behind +N, which lists them. The one shown always shows.
	// The room is the bar's left once the readings and tools at its right have theirs, as last drawn.
	fit := len(x.tabs)
	if x.tabsW > 0 {
		fit = max(int((x.tabsW-36-map[bool]float32{true: 44}[a.left])/100), 1) // + and ORB keep their room
	}
	shown, hidden := x.tabs, []string(nil)
	if len(x.tabs) > fit {
		fit = max(fit-1, 1) // room for +N
		shown = slices.Clone(x.tabs[:fit])
		if at := slices.Index(x.tabs, x.tab); at >= fit {
			shown[fit-1] = x.tab
		}
		for _, id := range x.tabs {
			if !slices.Contains(shown, id) {
				hidden = append(hidden, id)
			}
		}
	}
	// ORB sits with the tabs, closer to them than to the traffic lights.
	ui.Row().Style(s.Gap(2), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Overflow(s.Clip), s.Align(s.Center)).DrawOver(func(_ *ui.Painter, r ui.Rect) { x.tabsW = r.W }).Children(func() {
		if a.left {
			e := chip("orb", home, func(bool) {
				wordmark(map[bool]s.Color{true: pal.fg, false: pal.meta}[home])
			}).Style(s.Padding(0, 6), s.NoShrink(true)).Tooltip("Home  " + keys("T"))
			if press(e) {
				a.activate(x)
				a.show("")
			}
		}
		for _, id := range shown {
			i := slices.Index(x.tabs, id)
			if isClientTab(id) {
				title, tip, hue, dirty := a.clientTabMeta(id)
				on := x.tab == id
				e := chip(id, on, func(hovered bool) {
					ink := pal.mute
					if on {
						ink = pal.fg
					}
					if isFileTab(id) {
						if m, fp, ok := parseFileTab(id); ok {
							if m == "mitosis" {
								feather(icShared, 12, pal.meta)
							} else {
								feather(fileKindIcon(fp, false), 12, ink)
							}
						}
					} else if isTermTab(id) {
						feather(icTerminal, 12, ink)
					} else {
						where(hue, false, false, ink)
					}
					w := 400
					if on {
						w = strong
					}
					ui.Text(title).Style(s.MaxWidth(170), s.Shrink(1), s.MinWidth(36), s.FontSize(small), s.FontWeight(s.Weight(w)), s.TextColor(ink), s.SingleLine(true))
					if dirty {
						ui.Text("•").Style(s.FontSize(small), s.FontWeight(s.Weight(strong)), s.TextColor(rupture))
					}
					if on || hovered {
						if closeX("Close  " + keys("W")) {
							a.close(id)
						}
					} else {
						ui.Box().Style(s.Width(18), s.Height(18))
					}
				}).Tooltip(tip)
				a.carry(e, carried{tab: id})
				e.OnDrop(func(v carried, _ ui.Point) {
					if v.tab != "" && v.tab != id {
						a.reorderTab(x, v.tab, i)
						a.bump()
					}
				})
				e.ContextMenu(func(m *ui.Menu) {
					m.Item("Open to the right").OnClick(func() {
						a.place(x, "right", id, false)
						a.bump()
					})
					if i > 0 {
						m.Item("Move left").OnClick(func() {
							a.reorderTab(x, id, i-1)
							a.bump()
						})
					}
					if i+1 < len(x.tabs) {
						m.Item("Move right").OnClick(func() {
							a.reorderTab(x, id, i+1)
							a.bump()
						})
					}
					m.Item("Close").Shortcut(cmd, ui.KeyW).OnClick(func() {
						a.close(id)
						a.bump()
					})
				})
				if press(e) {
					if sp := clickSplit(e); sp != "" {
						a.place(x, sp, id, false)
					} else {
						a.show(id)
					}
				}
				continue
			}
			t := o.tab(id)
			if t == nil {
				continue
			}
			on := x.tab == id
			e := chip(id, on, func(hovered bool) {
				ink := pal.mute
				switch {
				case on:
					ink = pal.fg
				case t.Asleep:
					ink = pal.meta
				}
				// Its square pulses while it works or opens (its tip says which).
				where(o.hue(t.Peer), t.Busy || strings.TrimSpace(t.Status) != "", t.Ask != nil, ink)
				if !a.renameField(id) {
					w := 400
					if on || t.Unread > 0 {
						w = strong
					}
					ui.Text(cmp.Or(t.Title, "new session")).Style(s.MaxWidth(170), s.Shrink(1), s.MinWidth(36), s.FontSize(small), s.FontWeight(s.Weight(w)), s.TextColor(ink), s.SingleLine(true))
				}
				switch {
				case t.Ask != nil:
					ui.Text("asks").Style(s.FontSize(12), s.TextColor(rupture))
				case t.Unread > 0 && !on:
					ui.Text("("+map[bool]string{true: "99+", false: strconv.Itoa(t.Unread)}[t.Unread > 99]+")").Style(s.TextColor(pal.meta), s.FontSize(labelSize+1), s.FontWeight(s.Weight(strong)))
				}
				// Its × has its place always, as a browser's tab: shown on it or under the pointer.
				if on || hovered {
					if closeX("Close  " + keys("W") + " · it runs on") {
						a.close(id)
					}
				} else {
					ui.Box().Style(s.Width(18), s.Height(18))
				}
			}).Tooltip(strings.Join(nonEmpty(t.Title, strings.Join(nonEmpty(t.Where, tidy(t.CWD)), " · "), t.Status), "\n"))
			a.carry(e, carried{tab: id})
			e.OnDrop(func(v carried, _ ui.Point) {
				if v.tab != "" && v.tab != id {
					a.reorderTab(x, v.tab, i)
					a.bump()
				}
			})
			e.ContextMenu(func(m *ui.Menu) {
				a.refreshItem(m, t.ID)
				m.Item("Rename…").OnClick(func() {
					a.renameTab(*t)
					a.bump()
				})
				m.Item("Open to the right").OnClick(func() {
					a.place(x, "right", id, false)
					a.bump()
				})
				if i > 0 {
					m.Item("Move left").OnClick(func() {
						a.reorderTab(x, id, i-1)
						a.bump()
					})
				}
				if i+1 < len(x.tabs) {
					m.Item("Move right").OnClick(func() {
						a.reorderTab(x, id, i+1)
						a.bump()
					})
				}
				m.Item("Close").Shortcut(cmd, ui.KeyW).OnClick(func() {
					a.close(id)
					a.bump()
				})
			})
			if press(e) {
				a.show(id)
			}
			e.OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Clicks >= 2 {
					a.renameTab(*t)
					a.bump()
				}
			})
		}
		if len(hidden) > 0 {
			more := ui.Row().Key("more").Style(s.Height(30), s.Padding(0, 9), s.Radius(7), s.NoShrink(true), s.Align(s.Center)).Children(func() {
				ui.Textf("+%d", len(hidden)).Style(s.FontSize(small), s.FontWeight(s.Weight(medium)), s.TextColor(pal.mute))
			}).Tooltip("The other tabs of this tile")
			hover(more, pal.hover)
			more.Menu(func(m *ui.Menu) {
				for _, id := range hidden {
					id := id
					if isClientTab(id) {
						title, _, _, _ := a.clientTabMeta(id)
						m.Item(title).OnClick(func() {
							a.show(id)
							a.bump()
						})
					} else if t := o.tab(id); t != nil {
						m.Item(cmp.Or(t.Title, "new session")).OnClick(func() {
							a.show(id)
							a.bump()
						})
					}
				}
			})
		}
		if x.tab == "" && !a.left {
			e := chip("home", true, func(hovered bool) {
				ui.Text("new session").Style(s.FontSize(small), s.FontWeight(s.Weight(strong)), s.TextColor(pal.fg), s.SingleLine(true))
				if !a.root.leaf() && closeX("Close tile  "+keys("⇧W")) {
					a.unsplit(x)
				}
			})
			if press(e) {
				a.activate(x)
				a.focus++
			}
		}
		if x.tab != "" {
			plus := ui.Row().Key("+").Style(s.Width(28), s.Height(28), s.Radius(6), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text("+").Style(s.FontSize(18), s.TextColor(pal.mute))
			}).Tooltip("New tab  " + keys("T"))
			if press(hover(plus, pal.hover)) {
				a.activate(x)
				a.openLauncher()
			}
		}
		// Dropping a tab on the empty end of the bar moves it to the last slot of this tile.
		tailDrop := ui.Box().Key("tab-tail").Style(s.Grow(1), s.Basis(0), s.Height(28))
		tailDrop.OnDrop(func(v carried, _ ui.Point) {
			if v.tab != "" {
				a.reorderTab(x, v.tab, len(x.tabs))
				a.bump()
			}
		})
	})
}

// reorderTab moves tabID to position to inside tile x (either reordering within x, or moving it
// from another tile into x at that exact slot) and persists the order when x is the sole tile.
func (a *app) reorderTab(x *tile, tabID string, to int) {
	if tabID == "" || x == nil {
		return
	}
	from := slices.Index(x.tabs, tabID)
	if from >= 0 {
		x.tabs = slices.Delete(x.tabs, from, from+1)
		if to > len(x.tabs) {
			to = len(x.tabs)
		}
		x.tabs = slices.Insert(x.tabs, max(0, to), tabID)
		x.tab = tabID
		a.activate(x)
		if a.o != nil && !isClientTab(tabID) {
			a.o.send("move", "tab", tabID, "to", max(0, to))
		}
		return
	}
	// Came from another tile: take ownership at the requested index.
	a.own(x, tabID)
	if cur := slices.Index(x.tabs, tabID); cur >= 0 {
		x.tabs = slices.Delete(x.tabs, cur, cur+1)
		if to > len(x.tabs) {
			to = len(x.tabs)
		}
		x.tabs = slices.Insert(x.tabs, max(0, to), tabID)
	}
	x.tab = tabID
	a.activate(x)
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
	e.Menu(func(m *ui.Menu) {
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
			m.Item("Close conversation").Shortcut(cmd, ui.KeyW).OnClick(func() {
				a.close(t.ID)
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
	})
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

// magi is this computer's state put to three votes, as NERV's MAGI put each decision to their
// three computers: its Mitosis is up, its paired machines are connected, its Orb is current. Each
// says 承認 (approved) or 否決 (refused) in red; a refusal says why, and Mitosis's open its screen.
func (a *app) magi() {
	o, pal := a.o, p()
	var self *Machine
	peers, connected := 0, 0
	for i, m := range o.home.Machines {
		switch {
		case m.Self:
			self = &o.home.Machines[i]
		case m.Connected:
			peers, connected = peers+1, connected+1
		default:
			peers++
		}
	}
	version, current := "—", true
	if self != nil && self.Version != "" {
		version = self.Version
		current = o.state.Latest == "" || !newer(o.state.Latest, self.Version)
	}
	mitosisTip := "Mitosis is starting"
	if o.state.Up {
		mitosisTip = "Mitosis is up on this computer"
	}
	votes := []struct {
		name, value, tip string
		yes, mitosis     bool
	}{
		{"mitosis", map[bool]string{true: "up", false: "…"}[o.state.Up], mitosisTip, o.state.Up, true},
		{"peers", fmt.Sprintf("%d/%d", connected, peers), fmt.Sprintf("%d of %d paired machines connected", connected, peers), connected == peers, true},
		{"orb", version, map[bool]string{true: "This computer runs the newest Orb", false: "Orb " + o.state.Latest + " is out: orb update, then orb mitosis stop && orb mitosis start"}[current], current, false},
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		for _, v := range votes {
			ink, verdict := pal.mute, "承認"
			if !v.yes {
				ink, verdict = rupture, "否決"
			}
			cell := ui.Column().Key(v.name).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(6, 8), s.Gap(2), s.Radius(4), s.BorderWidth(1), s.BorderColor(pal.rule.Alpha(0.8))).Tooltip(v.tip)
			cell.Children(func() {
				label(v.name)
				ui.Row().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text(v.value).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(12), s.TextColor(ink), s.SingleLine(true))
					ui.Text(verdict).Style(s.FontSize(labelSize), s.FontWeight(s.Weight(strong)), s.TextColor(ink))
				})
			})
			if v.mitosis && press(cell) {
				reread()
				a.stack = []screen{{kind: "mitosis"}}
			}
		}
	})
}
