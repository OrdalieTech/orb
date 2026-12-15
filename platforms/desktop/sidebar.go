package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	defaultSidebarWidth   = 252
	collapsedSidebarWidth = 42
)

func (a *app) isSidebar() bool { return a.navMode == "sidebar" }

func (a *app) sidebarEffectiveWidth() float32 {
	if a.sidebarWidth >= 190 && a.sidebarWidth <= 360 {
		return float32(a.sidebarWidth)
	}
	return defaultSidebarWidth
}

func (a *app) sidebarRenderedWidth() float32 {
	if !a.isSidebar() || a.overview {
		return 0
	}
	if a.sidebarCollapsed {
		return collapsedSidebarWidth
	}
	return a.sidebarEffectiveWidth()
}

func (a *app) setNavMode(mode string) {
	if mode != "sidebar" {
		mode = "topbar"
	}
	if cmp.Or(a.navMode, "topbar") == mode {
		return
	}
	a.navMode = mode
	if mode == "sidebar" {
		a.sidebarCollapsed = false
	}
	a.saveAppearance(ClientPrefs{NavMode: mode})
	a.bump()
}

func (a *app) setSidebarSide(side string) {
	if side != "right" {
		side = "left"
	}
	if cmp.Or(a.sidebarSide, "left") == side {
		return
	}
	a.sidebarSide = side
	a.saveAppearance(ClientPrefs{SidebarSide: side})
	a.bump()
}

func (a *app) setSidebarWidth(w int) {
	w = min(max(w, 190), 360)
	if int(a.sidebarEffectiveWidth()) == w && a.sidebarWidth != 0 {
		return
	}
	a.sidebarWidth = w
	a.saveAppearance(ClientPrefs{SidebarWidth: w})
	a.bump()
}

func (a *app) showSidebarRecent() bool { return !a.sidebarHideRecent }

func (a *app) setSidebarRecent(show bool) {
	if a.showSidebarRecent() == show {
		return
	}
	a.sidebarHideRecent = !show
	v := show
	a.saveAppearance(ClientPrefs{SidebarRecent: &v})
	a.bump()
}

func (a *app) toggleSidebar() {
	if !a.isSidebar() {
		a.setNavMode("sidebar")
		return
	}
	a.sidebarCollapsed = !a.sidebarCollapsed
	a.bump()
}

// sidebar floats open tabs directly on the same ground as the conversation:
// zero background slab, zero divider lines, zero rectangular selection boxes.
func (a *app) sidebar() {
	c := ui.Current()
	o, pal := a.o, p()
	tb := c.TitleBar().Get()
	topPad := float32(14)
	if tb.Height > 0 && a.sidebarSide != "right" && tb.Left > 0 {
		topPad = max(tb.Height, 36)
	}
	rightEdge := a.sidebarSide == "right"

	if a.sidebarCollapsed {
		a.sidebarRail(topPad, rightEdge)
		return
	}

	w := a.sidebarEffectiveWidth()
	closeBtn := func(tip string) bool {
		btn := ui.Row().Style(s.Width(18), s.Height(18), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text("×").Style(s.FontSize(13), s.TextColor(pal.meta))
		}).Tooltip(tip)
		return press(btn)
	}

	col := ui.Column().Key("nav-sidebar").Style(
		s.Width(w), s.Height(s.Fill), s.NoShrink(true), s.Background(pal.bg), s.Overflow(s.Clip),
		ui.Animate(&ui.Transition{Match: tabMatch{"nav-sidebar"}, Animation: ui.Animation{Duration: 165 * time.Millisecond, Ease: ui.EaseOut}, Width: true}),
	)
	if rightEdge {
		col.Style(s.BorderWidth(0, 0, 0, 1), s.BorderColor(pal.rule.Alpha(0.6)))
	} else {
		col.Style(s.BorderWidth(0, 1, 0, 0), s.BorderColor(pal.rule.Alpha(0.6)))
	}

	col.Children(func() {
		machines := make([]Machine, 0, len(o.home.Machines))
		for _, m := range o.home.Machines {
			if !a.hiddenPeers[m.ID] {
				machines = append(machines, m)
			}
		}
		var filterMachine *Machine
		if a.sidebarPeer != "" {
			for i := range machines {
				if machines[i].ID == a.sidebarPeer {
					filterMachine = &machines[i]
					break
				}
			}
		}

		// Minimal header: stretched ORB (Home) + action icons.
		hdr := ui.Row().Key("sb-head").Style(
			s.Width(s.Fill), s.Padding(topPad, 10, 10, 16), s.Gap(4), s.Align(s.Center),
		).DragWindow()
		hdr.Children(func() {
			brandColor := pal.mute
			if a.home {
				brandColor = pal.fg
			}
			brand := ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(30), s.Align(s.Center)).Children(func() {
				ui.Text("ORB").Style(
					s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(brandColor),
					s.NoWrap(true), s.LetterSpacing(-0.4), s.Origin(0, 0.5), s.ScaleX(0.88), s.ScaleY(1.48),
				)
			}).Tooltip("Home  " + keys("N"))
			if press(brand) {
				a.show("")
			}

			icoBtn := func(key, text, tip string) bool {
				b := ui.Row().Key(key).Style(s.Width(26), s.Height(26), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Text(text).Style(s.FontSize(15), s.TextColor(pal.meta))
				}).Tooltip(tip)
				return press(b)
			}
			if icoBtn("sb-plus", "+", "New tab  "+keys("T")) {
				a.openLauncher()
			}
			if len(o.state.Tabs) > 0 {
				a.overviewButton()
			}
			collapseGlyph := "‹"
			if rightEdge {
				collapseGlyph = "›"
			}
			if icoBtn("sb-collapse", collapseGlyph, "Collapse sidebar  "+keys("B")) {
				a.sidebarCollapsed = true
			}
			a.menuMark()
		})

		sbScroll := a.scrollFor("nav-sidebar")
		q := strings.ToLower(strings.TrimSpace(a.sidebarQuery))
		wss := slices.Clone(a.workspaces)
		var selectedEl ui.Element

		ui.ScrollView().Key("sb-scroll").TrackScroll(sbScroll).Style(
			s.Grow(1), s.Basis(0), s.Width(s.Fill),
		).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(4, 10, 12, 10), s.Gap(3)).Children(func() {
				for i, ws := range wss {
					if ws == nil || ws.root == nil {
						continue
					}
					panes := ws.root.tiles(nil)
					if len(panes) == 0 {
						continue
					}
					wsPtr := ws
					wsIdx := i
					wsID := ws.id
					wsActive := !a.home && a.activeWS == wsIdx

					matches := false
					for _, pane := range panes {
						t := o.tab(pane.tab)
						peer := o.state.Self
						title := "new session"
						where := ""
						if t != nil {
							peer = cmp.Or(t.Peer, o.state.Self)
							title = cmp.Or(t.Title, "new session")
							if t.Remote {
								where = t.Where
							}
						} else if isClientTab(pane.tab) {
							title, _, _, _ = a.clientTabMeta(pane.tab)
						}
						if a.sidebarPeer != "" && peer != a.sidebarPeer {
							continue
						}
						if q == "" || strings.Contains(strings.ToLower(title), q) || strings.Contains(strings.ToLower(where), q) {
							matches = true
							break
						}
					}
					if !matches {
						continue
					}

					if len(panes) <= 1 {
						pane := panes[0]
						t := o.tab(pane.tab)
						title := "new session"
						where, detail := "", ""
						asking, live := false, false
						unread := 0
						peerColor := pal.meta
						if t != nil {
							title = cmp.Or(t.Title, "new session")
							asking = t.Ask != nil
							live = t.Busy || strings.TrimSpace(t.Status) != ""
							unread = t.Unread
							if t.Remote {
								where = t.Where
								peerColor = hue(o.hue(t.Peer), pal.meta)
							} else if live {
								peerColor = pal.active
							}
							if asking && t.Ask != nil {
								detail = cmp.Or(strings.TrimSpace(t.Ask.Title), strings.TrimSpace(t.Ask.Message), "needs input")
							} else if live {
								detail = cmp.Or(strings.TrimSpace(t.Status), "working")
							}
						} else if isClientTab(pane.tab) {
							var h int
							title, where, h, _ = a.clientTabMeta(pane.tab)
							peerColor = hue(h, pal.meta)
						}

						padL := float32(4)
						if wsActive {
							padL = 8
						}
						row := ui.Row().Key("sb-ws-"+wsID).Style(
							s.Width(s.Fill), s.Padding(5, 4, 5, padL), s.Gap(6), s.Align(s.Start),
							ui.Animate(&ui.Transition{Match: tabMatch{"sb-" + wsID}, Animation: tabGlide, Position: true}),
						)
						if wsActive {
							selectedEl = row
						}
						gutterGlyph := ""
						gutterColor := s.Transparent
						switch {
						case wsActive:
							gutterGlyph = "→"
							gutterColor = pal.fg
						case asking:
							gutterGlyph = "!"
							gutterColor = rupture
						}
						titleColor := pal.meta
						titleSize := float32(13)
						titleWeight := s.Weight(medium)
						titleTrack := float32(-0.25)
						switch {
						case wsActive:
							titleColor = pal.fg
							titleSize = 14
							titleWeight = s.Bold
							titleTrack = -0.45
						case asking:
							titleColor = rupture
							titleWeight = s.Bold
							titleTrack = -0.35
						case live:
							titleColor = pal.fg
							titleWeight = s.Weight(strong)
						}

						row.Children(func() {
							ui.Text(gutterGlyph).Style(
								s.Width(12), s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(gutterColor), s.NoShrink(true),
							)
							ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(1)).Children(func() {
								ui.Text(title).Style(
									s.FontSize(titleSize), s.LetterSpacing(titleTrack), s.SingleLine(true), s.Ellipsis("…"),
									s.FontWeight(titleWeight), s.TextColor(titleColor),
								)
								if where != "" || detail != "" {
									ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
										if where != "" {
											wc := peerColor
											if asking {
												wc = rupture
											}
											ui.Text(where).Style(s.FontSize(10.5), s.FontWeight(s.Weight(medium)), s.LetterSpacing(0.3), s.TextColor(wc), s.SingleLine(true), s.Ellipsis("…"))
										}
										if where != "" && detail != "" {
											ui.Text("·").Style(s.FontSize(10.5), s.TextColor(pal.meta))
										}
										if detail != "" {
											dc := pal.meta
											dw := s.Weight(400)
											if asking {
												dc = rupture
											} else if live {
												dc = peerColor
												dw = s.Bold
											}
											ui.Text(detail).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(10.5), s.FontWeight(dw), s.LetterSpacing(0.35), s.TextColor(dc), s.SingleLine(true), s.Ellipsis("…"))
										}
									})
								}
							})
							if unread > 0 && !wsActive && !asking {
								ui.Text(map[bool]string{true: "99+", false: strconv.Itoa(unread)}[unread > 99]).Style(
									s.FontSize(12), s.FontWeight(s.Bold), s.LetterSpacing(-0.4), s.TextColor(pal.fg),
								)
							}
							if wsActive {
								if closeBtn("Close  " + keys("W")) {
									if curIdx := slices.Index(a.workspaces, wsPtr); curIdx >= 0 {
										a.closeWorkspacePane(curIdx, pane)
									}
								}
							}
						})
						row.ContextMenu(func(m *ui.Menu) {
							if t != nil {
								a.refreshItem(m, t.ID)
								m.Item("Rename…").OnClick(func() { a.renameTab(*t); a.bump() })
							}
							if wsIdx > 0 {
								m.Item("Move up").OnClick(func() { a.reorderWorkspace(wsIdx, wsIdx-1); a.bump() })
							}
							if wsIdx+1 < len(a.workspaces) {
								m.Item("Move down").OnClick(func() { a.reorderWorkspace(wsIdx, wsIdx+1); a.bump() })
							}
							m.Item("Close").Shortcut(cmd, ui.KeyW).OnClick(func() { a.closeWorkspacePane(wsIdx, pane); a.bump() })
						})
						if press(row) {
							if sp := clickSplit(row); sp != "" && pane.tab != "" {
								a.place(a.active, sp, pane.tab, false)
							} else {
								a.selectWorkspace(wsIdx, true)
							}
						}
						continue
					}

					// Split workspace — lightly indented stack, zero box.
					ui.Column().Key("sb-split-"+wsID).Style(s.Width(s.Fill), s.Padding(3, 0, 3, 6), s.Gap(1)).Children(func() {
						for pi, pane := range panes {
							panePtr := pane
							paneFocused := wsActive && a.active == panePtr
							t := o.tab(panePtr.tab)
							title := "new session"
							asking := false
							if t != nil {
								title = cmp.Or(t.Title, "new session")
								asking = t.Ask != nil
							} else if isClientTab(panePtr.tab) {
								title, _, _, _ = a.clientTabMeta(panePtr.tab)
							}
							padL := float32(4)
							glyph := "·"
							ink := pal.meta
							wgt := s.Weight(medium)
							if paneFocused {
								padL, glyph, ink, wgt = 8, "→", pal.fg, s.Bold
							} else if asking {
								glyph, ink, wgt = "!", rupture, s.Bold
							}
							sub := ui.Row().Key(fmt.Sprintf("sb-sub-%s-%d", wsID, pi)).Style(
								s.Width(s.Fill), s.Padding(3, 4, 3, padL), s.Gap(5), s.Align(s.Center),
							)
							if paneFocused {
								selectedEl = sub
							}
							sub.Children(func() {
								ui.Text(glyph).Style(s.Width(12), s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(ink), s.NoShrink(true))
								ui.Text(title).Style(
									s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(12.5), s.LetterSpacing(-0.25),
									s.SingleLine(true), s.Ellipsis("…"), s.FontWeight(wgt), s.TextColor(ink),
								)
								if paneFocused {
									if closeBtn("Close pane  " + keys("W")) {
										if curIdx := slices.Index(a.workspaces, wsPtr); curIdx >= 0 {
											a.closeWorkspacePane(curIdx, panePtr)
										}
									}
								}
							})
							if press(sub) {
								a.selectWorkspace(wsIdx, true)
								a.activate(panePtr)
							}
						}
						if wsActive {
							sep := ui.Row().Key("sb-unsplit-" + wsID).Style(s.Padding(2, 0, 2, 20)).Children(func() {
								ui.Text("unsplit").Style(s.FontSize(10.5), s.TextColor(pal.meta))
							})
							if press(sep) {
								if curIdx := slices.Index(a.workspaces, wsPtr); curIdx >= 0 {
									a.unsplitWorkspace(curIdx)
								}
							}
						}
					})
				}

				// Recent threads separated purely by vertical whitespace (no section label).
				if a.showSidebarRecent() {
					openTabs := map[string]bool{}
					for _, t := range o.state.Tabs {
						openTabs[t.ID] = true
					}
					var recent []Entry
					for _, e := range o.home.Entries {
						if e.Open || (e.Tab != "" && openTabs[e.Tab]) || e.Unstored || a.hiddenPeers[e.Machine] {
							continue
						}
						if a.sidebarPeer != "" && e.Machine != a.sidebarPeer {
							continue
						}
						title := cmp.Or(e.Title, "new session")
						if q != "" && !strings.Contains(strings.ToLower(title), q) && !strings.Contains(strings.ToLower(a.machineName(e.Machine)), q) {
							continue
						}
						recent = append(recent, e)
						if len(recent) >= 30 {
							break
						}
					}
					if len(recent) > 0 {
						ui.Column().Style(s.Width(s.Fill), s.Margin(18, 0, 0, 0), s.Padding(0, 4, 0, 18), s.Gap(2)).Children(func() {
							for _, entry := range recent {
								e := entry
								title := cmp.Or(e.Title, "new session")
								where := ""
								if e.Machine != o.state.Self {
									where = a.machineName(e.Machine)
								}
								when := ago(e.Modified)
								if e.Live {
									when = "working"
								}
								sub := strings.Join(nonEmpty(where, when), " · ")
								recRow := ui.Column().Key("sb-rec-"+e.Key).Style(
									s.Width(s.Fill), s.Padding(4, 4), s.Gap(1),
								).Children(func() {
									ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Weight(medium)), s.LetterSpacing(-0.2), s.TextColor(pal.meta), s.SingleLine(true), s.Ellipsis("…"))
									ui.Text(sub).Style(s.FontSize(10.5), s.LetterSpacing(0.3), s.TextColor(pal.meta.Alpha(0.75)), s.SingleLine(true), s.Ellipsis("…"))
								})
								if press(recRow) {
									a.open(e.Key)
								}
							}
						})
					}
				}
			})
		})

		if selectedEl.Valid() {
			activeKey := "home"
			if !a.home && a.activeWS >= 0 && a.activeWS < len(a.workspaces) {
				activeKey = a.workspaces[a.activeWS].id
			}
			if a.wsLastScrolledID != activeKey {
				a.wsLastScrolledID = activeKey
				selectedEl.ScrollIntoView(ui.ScrollIntoViewOptions{})
			}
		}

		// Quiet inline filter at bottom — zero box, zero border.
		ui.Row().Key("sb-foot").Style(
			s.Width(s.Fill), s.Padding(8, 12, 12, 24), s.Gap(6), s.Align(s.Center),
		).Children(func() {
			qSig := a.strSig("sb-filter", &a.sidebarQuery)
			inp := ui.TextInputBase(qSig).Placeholder("Filter…").OnChange(func() {
				a.sidebarQuery = qSig.Get()
				a.bump()
			})
			inp.Key("sb-filter-in").Style(
				s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(24), s.Padding(0, 2),
				s.FontSize(12), s.TextColor(pal.fg),
			)
			inp.OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape {
					if a.sidebarQuery != "" {
						a.sidebarQuery = ""
						qSig.Set("")
						a.bump()
					}
					return true
				}
				return false
			})

			if len(machines) > 1 {
				lbl := "all"
				ink := pal.meta
				if filterMachine != nil {
					lbl = filterMachine.Name
					if filterMachine.Self {
						lbl = "local"
					}
					ink = hue(o.hue(filterMachine.ID), pal.fg)
				}
				peerBtn := ui.Row().Key("sb-peer-filter").Style(
					s.Height(24), s.MaxWidth(78), s.Padding(0, 4), s.Align(s.Center), s.NoShrink(true),
				).Children(func() {
					ui.Text(lbl).Style(s.FontSize(11), s.FontWeight(s.Weight(strong)), s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…"))
				}).Tooltip("Filter by device")
				if press(peerBtn) {
					ids := make([]string, 0, len(machines)+1)
					ids = append(ids, "")
					for _, m := range machines {
						ids = append(ids, m.ID)
					}
					cur := slices.Index(ids, a.sidebarPeer)
					a.sidebarPeer = ids[(cur+1)%len(ids)]
				}
			}
		})
	})
}

func (a *app) sidebarRail(topPad float32, rightEdge bool) {
	o, pal := a.o, p()
	rail := ui.Column().Key("nav-sidebar-rail").Style(
		s.Width(collapsedSidebarWidth), s.Height(s.Fill), s.NoShrink(true),
		s.Background(pal.bg), s.Align(s.Center), s.Padding(topPad, 4, 10, 4), s.Gap(4),
	)
	if rightEdge {
		rail.Style(s.BorderWidth(0, 0, 0, 1), s.BorderColor(pal.rule.Alpha(0.6)))
	} else {
		rail.Style(s.BorderWidth(0, 1, 0, 0), s.BorderColor(pal.rule.Alpha(0.6)))
	}
	rail.Children(func() {
		homeColor := pal.meta
		if a.home {
			homeColor = pal.fg
		}
		homeBtn := ui.Row().Key("rail-orb").Style(s.Width(34), s.Height(26), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
			ui.Text("ORB").Style(
				s.FontSize(13), s.FontWeight(s.Bold), s.NoWrap(true),
				s.Origin(0.5, 0.5), s.ScaleX(0.84), s.ScaleY(1.38),
				s.TextColor(homeColor),
			)
		}).Tooltip("Home  " + keys("N"))
		if press(homeBtn) {
			a.show("")
		}

		expGlyph := "›"
		if rightEdge {
			expGlyph = "‹"
		}
		expBtn := ui.Row().Key("rail-expand").Style(s.Width(28), s.Height(26), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
			ui.Text(expGlyph).Style(s.FontSize(16), s.TextColor(pal.meta))
		}).Tooltip("Expand sidebar  " + keys("B"))
		if press(expBtn) {
			a.sidebarCollapsed = false
		}

		plusBtn := ui.Row().Key("rail-plus").Style(s.Width(28), s.Height(26), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
			ui.Text("+").Style(s.FontSize(16), s.TextColor(pal.meta))
		}).Tooltip("New tab  " + keys("T"))
		if press(plusBtn) {
			a.openLauncher()
		}

		ui.ScrollView().Key("rail-tabs").Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4), s.Padding(6, 0)).Children(func() {
				for i, ws := range slices.Clone(a.workspaces) {
					if ws == nil || ws.root == nil {
						continue
					}
					wsIdx := i
					wsActive := !a.home && a.activeWS == wsIdx
					asking, live := false, false
					peerColor := pal.fg
					tip := "New session"
					for _, pane := range ws.root.tiles(nil) {
						if t := o.tab(pane.tab); t != nil {
							if tip == "New session" && t.Title != "" {
								tip = t.Title
							}
							asking = asking || t.Ask != nil
							live = live || t.Busy || strings.TrimSpace(t.Status) != ""
							peerColor = hue(o.hue(t.Peer), pal.fg)
						}
					}
					ink := pal.meta.Alpha(0.6)
					sz := float32(12)
					wgt := s.Weight(strong)
					switch {
					case wsActive:
						ink, sz, wgt = pal.fg, 13.5, s.Bold
					case asking:
						ink, wgt = rupture, s.Bold
					case live:
						ink, wgt = peerColor, s.Bold
					}
					slot := ui.Row().Key("rail-slot-"+ws.id).Style(
						s.Width(30), s.Height(24), s.Justify(s.Center), s.Align(s.Center),
					).Children(func() {
						ui.Text(fmt.Sprintf("%02d", i+1)).Style(
							s.FontSize(sz), s.FontWeight(wgt), s.LetterSpacing(-0.4),
							s.Origin(0.5, 0.5), s.ScaleX(0.88), s.ScaleY(1.22), s.TextColor(ink),
						)
					}).Tooltip(tip)
					if press(slot) {
						a.selectWorkspace(wsIdx, true)
					}
				}
			})
		})

		if len(o.state.Tabs) > 0 {
			a.overviewButton()
		}
		a.menuMark()
	})
}
