package main

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Settings (設定), as docs/DESIGN.md has it: a window over a dim scrim, a nav of sections on the
// left (a monoline icon, the name, a count or state at right, red ink when something needs you),
// and the section's page: its kanji title card, then groups of rows on a tonal fill, 2px apart,
// each row a label, an optional line under it and its control on the right. Only settings the
// app has go in.

// settingsSection is a section of Settings: the screen it shows, its name and its kanji.
type settingsSection struct{ kind, name, kanji string }

var settingsSections = []settingsSection{
	{"general", "General", "一般"}, {"providers", "Providers", "接続"}, {"usage", "Usage", "活動限界"},
	{"machines", "Machines", "端末"}, {"plugins", "Plugins", "拡張"}, {"mcp", "MCP", "連携"},
	{"mitosis", "Mitosis", "同期"}, {"shortcuts", "Shortcuts", "鍵盤"},
}

// sectionOf is the section a screen belongs to: a sign-in is Providers', pairing Mitosis'.
func sectionOf(kind string) string {
	switch kind {
	case "appearance":
		return "general"
	case "vendor":
		return "providers"
	case "invite", "join":
		return "mitosis"
	}
	return kind
}

// settings toggles Settings (⌘,) on General, reading what its nav counts.
func (a *app) settings() {
	reread()
	if len(a.stack) > 0 {
		a.stack, a.fresh = nil, nil
		return
	}
	a.stack = []screen{{kind: "general", peer: a.o.state.Self}}
	a.readSettingsCounts()
}

// readSettingsCounts reads this computer's providers, plugins and MCP servers, which the nav counts.
func (a *app) readSettingsCounts() {
	self := a.o.state.Self
	if pg := a.providerPage(self); !pg.loaded {
		pg.loaded = true
		a.reloadProviders(self)
		a.reloadAccounts(self)
	}
	pp := pluginPages[self]
	if pp == nil {
		pp = &pluginPage{}
		pluginPages[self] = pp
	}
	if !pp.loaded {
		pp.loaded = true
		a.reloadPlugins(self, pp)
	}
	if mp := a.mcpPage(self); !mp.loaded {
		mp.loaded = true
		a.reloadMCP(self)
	}
}

// openSection shows a section of Settings, on this computer.
func (a *app) openSection(kind string) {
	if len(a.stack) == 1 && a.stack[0].kind == kind {
		return
	}
	reread()
	a.stack = []screen{{kind: kind, peer: a.o.state.Self}}
	a.bump()
}

// up is a page's way back: the page it was opened from, none for a section of Settings.
func (a *app) up() func() {
	if len(a.stack) > 1 {
		return a.back
	}
	return nil
}

// settingsOpen says Settings shows.
func (a *app) settingsOpen() bool { return len(a.stack) > 0 }

// screen shows a screen of Settings.
func (a *app) screen(top screen) {
	switch top.kind {
	case "general", "appearance":
		a.generalScreen()
	case "providers":
		a.providersScreen(top.peer)
	case "vendor":
		a.vendorScreen(top.arg, top.peer)
	case "usage":
		a.usageSection()
	case "machines":
		a.machinesScreen()
	case "plugins":
		a.pluginsScreen(top.peer)
	case "mcp":
		a.mcpScreen(top.peer)
	case "mitosis":
		a.mitosisScreen()
	case "invite":
		a.inviteScreen()
	case "join":
		a.joinScreen(top.arg)
	case "shortcuts":
		a.shortcutsSection()
	}
}

// settingsModal is the Settings window over a dim scrim: up to 880 by 620, radius 6, its nav and
// the page. esc goes back from a page opened from another, else closes it; ↑↓ move through the
// sections.
func (a *app) settingsModal() {
	c := ui.Current()
	size := c.Size()
	w := func() s.Length { width := size.Get().Width; return s.Px(min(width-min(48, width*0.06), 880)) }
	h := func() s.Length { height := size.Get().Height; return s.Px(min(height-min(64, height*0.08), 620)) }
	open := watchDialog(nil, func() {
		a.stack, a.fresh = nil, nil
		reread()
		a.bump()
	})
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		ui.Shortcut(cmd, ui.KeyEqual, func() { a.zoomBy(1) })
		ui.Shortcut(cmd|ui.Shift, ui.KeyEqual, func() { a.zoomBy(1) })
		ui.Shortcut(cmd, ui.KeyMinus, func() { a.zoomBy(-1) })
		ui.Shortcut(cmd, ui.Key0, a.resetZoom)
		step := func(by int) {
			at := slices.IndexFunc(settingsSections, func(x settingsSection) bool { return x.kind == sectionOf(a.top().kind) })
			a.openSection(settingsSections[(max(at, 0)+by+len(settingsSections))%len(settingsSections)].kind)
		}
		ui.Shortcut(0, ui.KeyUp, func() { step(-1) })
		ui.Shortcut(0, ui.KeyDown, func() { step(1) })
		// MyGo has no backdrop blur: the app itself blurs while the window shows (a.veil), and
		// the veil lightens (light) or darkens (dark) it. ponytail: no saturation .85, MyGo has
		// no filter for it.
		a.veil()
		backdrop.Style(s.Background(s.LightDark(s.RGBA(231, 231, 229, 0.35), s.RGBA(0, 0, 0, 0.40))))
		panel.Style(
			s.Direction(s.Vertical), s.Width(w), s.Height(h), s.Radius(composerR),
			s.Background(s.LightDark(s.Hex("#EDEDEB"), s.Hex("#1C1D1B"))), windowShadow, s.Overflow(s.Clip), sheetMotion(),
		)
		ui.DynamicOn(func() settingsContentSig { return a.settingsContentKey(c) }, func(key settingsContentSig) {
			defer beginClickScope(c, "settings")()
			top := a.top()
			activePageScroll = a.scrollFor("settings:" + top.kind + ":" + top.peer + ":" + top.arg)
			defer func() { activePageScroll = nil }()
			a.settingsWindow(key.compact)
		})
	})
}

// settingsWindow is the nav beside the page, or above it in a narrow window.
func (a *app) settingsWindow(compact bool) {
	layout := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))
	if compact {
		layout.Style(s.Direction(s.Vertical))
	}
	layout.Children(func() {
		a.settingsNav(compact)
		page := ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0), s.Padding(26, 34, 0, 34))
		if compact {
			page.Style(s.Padding(12, 14, 0, 14))
		}
		page.Children(func() { a.screen(a.top()) })
		if !compact {
			esc := ui.Row().Style(s.Position(s.Absolute), s.Top(18), s.Right(18)).Label("Close settings").Children(func() { keycap("esc") })
			onPress(esc, func() { a.stack, a.fresh = nil, nil; reread(); a.bump() })
		}
	})
}

// settingsNav is the 設定 Settings title card, a row per section, and the version at its foot.
func (a *app) settingsNav(compact bool) {
	pal := p()
	on := sectionOf(a.top().kind)
	nav := ui.Column().Style(s.Background(s.LightDark(light.side, dark.panel)), s.Gap(2), s.NoShrink(true))
	if compact {
		nav.Style(s.Width(s.Fill), s.Padding(8, 8, 8))
	} else {
		nav.Style(s.Width(220), s.Padding(14, 10))
	}
	nav.Children(func() {
		head := ui.Row().Style(s.Align(s.End), s.Gap(8), s.Padding(2, 8, 12, 8))
		if compact {
			head.Style(s.Padding(2, 8, 6, 8))
		}
		head.Children(func() {
			kanji("設定", 22, pal.fg)
			ui.Text("Settings").Style(s.FontSize(14), s.FontWeight(s.Weight(medium)), s.TextColor(pal.fg), s.SingleLine(true))
			if compact {
				ui.Spacer()
				onPress(ui.Row().Label("Close settings").Children(func() { keycap("esc") }), func() { a.stack, a.fresh = nil, nil; reread(); a.bump() })
			}
		})
		rows := func() {
			for _, sec := range settingsSections {
				a.navRow(sec, sec.kind == on, compact)
			}
		}
		if compact {
			ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(2)).Children(rows)
			return
		}
		rows()
		ui.Spacer()
		ui.Text(a.versionWords()).Style(s.Font(machine), s.FontSize(12), s.TextColor(pal.faint), s.Padding(8), s.SingleLine(true))
	})
}

// navRow is a section in the nav: its icon, its name, and its count or state at right.
func (a *app) navRow(sec settingsSection, on, compact bool) {
	pal := p()
	ground := s.LightDark(light.sunk, dark.recessed)
	count, alarm := a.navCount(sec.kind)
	e := ui.Row().Key("nav:"+sec.kind).Role(ui.RoleButton).Label(sec.name).Style(
		s.Width(s.Fill), s.Height(34), s.Padding(0, 8), s.Gap(10), s.Radius(rowR), s.Align(s.Center),
	)
	if on {
		e.Current(ui.CurrentPage).Style(s.Background(ground))
	} else {
		hover(e, ground)
	}
	e.Children(func() {
		ink := pal.mute
		if on {
			ink = pal.fg
		}
		navIcon(sec.kind, ink)
		ui.Text(sec.name).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(13.5), s.TextColor(ink), s.SingleLine(true))
		if count != "" && !compact {
			ui.Text(count).Style(s.Font(machine), s.FontSize(12), s.TextColor(map[bool]s.Color{true: pal.ruptureInk, false: pal.faint}[alarm]), s.SingleLine(true), s.NoShrink(true))
		}
	})
	onPress(e, func() { a.openSection(sec.kind) })
}

// navCount is what a section counts, as its row says it: red ink when it needs you.
func (a *app) navCount(kind string) (string, bool) {
	o, self := a.o, a.o.state.Self
	switch kind {
	case "providers":
		pg := a.providerPage(self)
		n := 0
		for _, pr := range pg.providers {
			if pr.Ready {
				n++
			}
		}
		if n > 0 {
			return fmt.Sprint(n), false
		}
	case "usage":
		if used, ok := fiveHourUsed(a.usageFor(a.statusTab())); ok {
			return fmt.Sprintf("%.0f%%", used), false
		}
	case "machines":
		if n := len(o.home.Machines); n > 0 {
			return fmt.Sprint(n), false
		}
	case "plugins":
		if pp := pluginPages[self]; pp != nil {
			n := 0
			for _, pl := range pp.list {
				if pl.On {
					n++
				}
			}
			if n > 0 {
				return fmt.Sprint(n), false
			}
		}
	case "mcp":
		pg := a.mcpPage(self)
		waiting := 0
		for _, sv := range pg.servers {
			if sv.Enabled && sv.OAuth && !sv.SignedIn {
				waiting++
			}
		}
		if waiting > 0 {
			return fmt.Sprint(waiting), true
		}
		if len(pg.servers) > 0 {
			return fmt.Sprint(len(pg.servers)), false
		}
	case "mitosis":
		if !o.state.Up {
			return "off", true
		}
	}
	return "", false
}

// fiveHourUsed is how much of a plan's 5-hour window is used, in percent: the window named so,
// else the shortest.
func fiveHourUsed(u *Usage) (float64, bool) {
	if u == nil || len(u.Windows) == 0 {
		return 0, false
	}
	w := slices.MinFunc(u.Windows, func(x, y Window) int {
		if x.Name == "5h" {
			return -1
		}
		if y.Name == "5h" {
			return 1
		}
		return int(x.Span - y.Span)
	})
	return windowUsed(w), true
}

// windowUsed is a plan window's share used, in percent.
func windowUsed(w Window) float64 { return math.Max(0, math.Min(100, 100-w.Left)) }

// versionWords says the Orb this computer runs and whether it is the newest.
func (a *app) versionWords() string {
	v := a.currentOrbVersion()
	if v == "" {
		return "Orb"
	}
	if a.updateAvailable() {
		return "Orb " + v + ", " + a.latestKnownVersion() + " out"
	}
	return "Orb " + v + ", up to date"
}

// settingsPage is a section's page: its kanji title card and name, controls of its own at right,
// then its groups, scrolling under the title.
func settingsPage(kanjiText, name string, right func(), body func()) {
	pal := p()
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.End), s.Padding(0, 44, 18, 0), s.NoShrink(true)).Children(func() {
		titleCard(kanjiText, 34, name, 17, pal.fg, pal.fg)
		ui.Spacer()
		if right != nil {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(right)
		}
	})
	sv := ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.MinHeight(0))
	if activePageScroll != nil {
		sv.TrackScroll(activePageScroll)
	}
	sv.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 26, 0)).Children(body)
	})
}

// setGroup is a group of rows under a lowercase caption in faint: rows on a tonal fill, 2px
// apart, the group radius 6.
func setGroup(caption string, rows func()) {
	pal := p()
	if caption != "" {
		ui.Text(caption).Style(s.FontSize(secondary), s.TextColor(pal.faint), s.Margin(16, 0, 6, 2), s.SingleLine(true))
	}
	ui.Column().Key("group:"+caption).Style(s.Width(s.Fill), s.Gap(2), s.Radius(composerR), s.Overflow(s.Clip)).Children(rows)
}

// groupFill is a row's tonal fill: raised on light, recessed on dark.
func groupFill() s.Color { return s.LightDark(light.raised, dark.recessed) }

// keyFill is a control's fill on a row: recessed on light, sunk on dark.
func keyFill() s.Color { return s.LightDark(light.recessed, dark.sunk) }

// setRow is a row of a group: 48 high, the label in Orb Sans 14 and an optional line under it in
// 12.5 meta, its control at right.
func setRow(label, explain string, control func()) ui.Element {
	pal := p()
	return ui.Row().Key("row:"+label).Style(s.Width(s.Fill), s.MinHeight(48), s.Padding(8, 14), s.Gap(16), s.Align(s.Center), s.Background(groupFill())).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(label).Style(s.FontSize(14), s.TextColor(pal.fg), s.SingleLine(true), s.Ellipsis("…"))
			if explain != "" {
				ui.Text(explain).Style(s.FontSize(secondary), s.TextColor(pal.meta), s.LineHeight(1.35))
			}
		})
		if control != nil {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(control)
		}
	})
}

// segKeys are segmented keys for two to four short choices: Term Curly 12.5, the chosen one
// filled fg. The arrows move between them.
func segKeys(name string, labels []string, index *ui.Signal[int], choose func(int)) *ui.ChoiceElement {
	pal := p()
	group := ui.Segmented(index, labels...)
	group.Label(name).OnChange(func() { choose(index.Peek()) })
	group.Style(s.Padding(2), s.Gap(2), s.Radius(rowR), s.Background(keyFill()), s.BorderWidth(0), s.NoShrink(true))
	for i := range labels {
		group.Choice(i).Style(s.Padding(3, 10), s.Radius(soft), s.Font(machine), s.FontSize(secondary), s.TextColor(pal.meta),
			s.Background(s.Transparent), s.BorderWidth(0), s.Cursor(s.CursorPointer),
			s.Checked(s.Background(pal.fg), s.TextColor(groupFill())))
	}
	return group
}

// dropKey is a dropdown key for a long list: recessed, its value in Term Curly and a chevron; a
// device's diamond leads it when ink is set.
func dropKey(value string, ink *s.Color) ui.Element {
	pal := p()
	e := ui.Row().Role(ui.RoleButton).Style(s.Height(28), s.Padding(0, 9), s.Gap(8), s.Radius(rowR), s.Align(s.Center), s.Background(keyFill()), s.NoShrink(true))
	return hover(e, pal.track).Children(func() {
		if ink != nil {
			diamond(*ink, 7)
		}
		ui.Text(value).Style(s.Font(machine), s.FontSize(secondary), s.TextColor(pal.mute), s.SingleLine(true), s.MaxWidth(260), s.Ellipsis("…"))
		chevronDown(pal.meta)
	})
}

// chevronDown is a dropdown's mark, 9 by 6.
func chevronDown(ink s.Color) {
	ui.Box().Style(s.Width(9), s.Height(6), s.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
		var path ui.Path
		path.MoveTo(r.X+1, r.Y+1).LineTo(r.X+4.5, r.Y+4.5).LineTo(r.X+8, r.Y+1)
		pt.StrokePath(path.Cap(ui.RoundCap).Join(ui.RoundJoin), stroke, ink)
	})
}

// squareSwitch is a square switch for on and off: 34 by 18, radius 3, a 12px radius-2 knob; on
// is fg.
func squareSwitch(name string, on bool) ui.Element {
	pal := p()
	track, knob, x := keyFill(), pal.meta, float32(3)
	if on {
		track, knob, x = pal.fg, groupFill(), 19
	}
	return ui.Box().Role(ui.RoleSwitch).Label(name).Checked(on).Style(s.Width(34), s.Height(18), s.Radius(3), s.Background(track), s.NoShrink(true), s.Cursor(s.CursorPointer)).Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(x), s.Top(3), s.Width(12), s.Height(12), s.Radius(soft), s.Background(knob))
	})
}

// actionKey is an action as a key: its word in Term Curly on the control fill.
func actionKey(text string) ui.Element {
	pal := p()
	e := ui.Row().Role(ui.RoleButton).Label(text).Style(s.Height(26), s.Padding(0, 10), s.Radius(rowR), s.Align(s.Center), s.Background(keyFill()), s.NoShrink(true))
	return hover(e, pal.track).Children(func() {
		ui.Text(text).Style(s.Font(machine), s.FontSize(secondary), s.TextColor(pal.mute), s.SingleLine(true))
	})
}

// machineKeys choose the machine a page shows: segmented keys for a few, a dropdown for more.
func (a *app) machineKeys(peer string, pick func(string)) {
	var ms []Machine
	for _, m := range a.o.home.Machines {
		if m.Self || m.Connected {
			ms = append(ms, m)
		}
	}
	if len(ms) < 2 {
		return
	}
	name := func(m Machine) string {
		if m.Self {
			return cmp.Or(m.Name, device)
		}
		return m.Name
	}
	if len(ms) <= 3 {
		labels := make([]string, len(ms))
		for i, m := range ms {
			labels[i] = name(m)
		}
		at := max(slices.IndexFunc(ms, func(m Machine) bool { return m.ID == peer }), 0)
		segKeys("Machine", labels, ui.NewSignal(at), func(i int) { pick(ms[i].ID) })
		return
	}
	cur := a.machineName(peer)
	ink := hue(a.o.hue(peer), p().fg)
	dropKey(cur, &ink).Label("Machine").Menu(panelMenu(func(m *ui.Menu) {
		for _, x := range ms {
			m.Item(name(x)).Checked(x.ID == peer).OnClick(func() { pick(x.ID); a.bump() })
		}
	}))
}

// pickPeer shows the page on another machine.
func (a *app) pickPeer(peer string) {
	if len(a.stack) > 0 && a.stack[len(a.stack)-1].peer != peer {
		reread()
		a.stack[len(a.stack)-1].peer = peer
		a.bump()
	}
}

// generalScreen is General (一般): appearance, what new conversations start on, and updates.
func (a *app) generalScreen() {
	c := ui.Current()
	settingsPage("一般", "General", nil, func() {
		setGroup("appearance", func() {
			modes := []string{"auto", "light", "dark"}
			setRow("Theme", "", func() {
				at := max(slices.Index(modes, cmp.Or(a.themeMode, "auto")), 0)
				keys := segKeys("Theme", modes, ui.NewSignal(at), func(i int) {
					was := c.Theme().Dark
					a.themeMode = modes[i]
					applyTheme(c, a.themeMode)
					// The window draws again in the other theme; the key just pressed keeps the focus.
					a.themeRefocus = c.Theme().Dark != was
					a.saveAppearance(ClientPrefs{Theme: a.themeMode})
				})
				if a.themeRefocus {
					a.themeRefocus = false
					keys.Choice(at).AutoFocus()
				}
			})
			navModes := []string{"sidebar", "topbar"}
			setRow("Navigation", "", func() {
				segKeys("Navigation", []string{"sidebar", "top bar"}, ui.NewSignal(max(slices.Index(navModes, cmp.Or(a.navMode, "sidebar")), 0)), func(i int) {
					a.setNavMode(navModes[i])
					a.bump()
				})
			})
			if a.isSidebar() {
				sides := []string{"left", "right"}
				setRow("Sidebar", "", func() {
					segKeys("Sidebar side", sides, ui.NewSignal(max(slices.Index(sides, cmp.Or(a.sidebarSide, "left")), 0)), func(i int) {
						a.setSidebarSide(sides[i])
					})
				})
				on := a.showSidebarRecent()
				setRow("Earlier threads in the sidebar", "Threads no conversation keeps loaded, under the others.", func() {
					onPress(squareSwitch("Earlier threads in the sidebar", on), func() { a.setSidebarRecent(!on); a.bump() })
				})
			}
			setRow("Text size", "", func() {
				onPress(actionKey("−").Label("Zoom out"), func() { a.zoomBy(-1); a.bump() })
				ui.Text(func() string { return fmt.Sprintf("%.0f%%", c.Zoom()*100) }).Style(s.Font(machine), s.FontSize(secondary), s.TextColor(p().mute), s.Width(44), s.TextAlign(s.Center))
				onPress(actionKey("+").Label("Zoom in"), func() { a.zoomBy(1); a.bump() })
				onPress(actionKey("actual size"), func() { a.resetZoom(); a.bump() })
			})
			opacities := []float64{1, defaultSplitOpacity, 0.65}
			setRow("Dim inactive panes", "How far panes without the keys fade beside the one with them.", func() {
				segKeys("Dim inactive panes", []string{"off", "subtle", "strong"}, ui.NewSignal(max(slices.Index(opacities, cmp.Or(a.splitOpacity.Peek(), defaultSplitOpacity)), 0)), func(i int) {
					a.setSplitOpacity(opacities[i])
				})
			})
		})
		setGroup("new conversations", func() {
			d := a.nextOn(a.o.state.Self)
			model := modelName(d.Model)
			if model == "" {
				model = map[bool]string{true: "none yet", false: "reading…"}[d.Loaded]
			}
			setRow("Model", "", func() {
				key := dropKey(model, nil).Label("Default model")
				onPress(key, func() { a.chooseModelAt(a.nextOn(a.o.state.Self), key) })
			})
			if len(d.Levels) > 1 {
				setRow("Reasoning", "", func() {
					segKeys("Reasoning", d.Levels, ui.NewSignal(max(slices.Index(d.Levels, d.Thinking), 0)), func(i int) {
						a.makeDefault(a.o.state.Self, "", d.Levels[i])
					})
				})
			}
		})
		a.ensurePrefs()
		setGroup("updates", func() {
			cur := cmp.Or(a.currentOrbVersion(), "unknown")
			status := a.upd.status
			if status == "" {
				switch {
				case a.updateAvailable():
					status = "Orb " + a.latestKnownVersion() + " is available."
				case cur != "unknown":
					status = "Up to date."
				}
			}
			if a.upd.err != "" {
				status = a.upd.err
			}
			setRow("Orb "+cur, status, func() {
				onPress(actionKey(map[bool]string{true: "checking…", false: "check"}[a.upd.checking]).Label("Check for updates"), func() {
					if !a.upd.checking {
						a.checkForUpdates()
					}
				})
				if a.updateAvailable() {
					onPress(actionKey(map[bool]string{true: "updating…", false: "update"}[a.upd.updating]).Label("Update now"), func() {
						if !a.upd.updating {
							a.runUpdate()
						}
					})
				}
			})
			on := a.upd.prefs.AutoUpdate
			setRow("Update on startup", "Updates the Orb on this computer when it is idle.", func() {
				onPress(squareSwitch("Update on startup", on), func() { a.setAutoUpdate(!on); a.bump() })
			})
		})
	})
}

// usageSection is Usage (活動限界) in Settings: each window of the plan, how much of it is used
// and when it resets, and the full Usage screen a key away.
func (a *app) usageSection() {
	pal := p()
	t := a.statusTab()
	u := a.usageFor(t)
	now := time.Now()
	settingsPage("活動限界", "Usage", func() {
		onPress(actionKey("open usage"), func() { a.stack, a.fresh = nil, nil; a.openUsage(); a.bump() })
	}, func() {
		if u == nil || len(u.Windows) == 0 {
			ui.Text("No plan reading yet. Orb reads the limits once a conversation has run.").Style(s.FontSize(small), s.TextColor(pal.faint), s.Padding(6, 2))
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(0, 0, 6, 0)).Children(func() {
			orbits(windowOrbits(u, now), 420, 230, true, nil)
		})
		read := ""
		if u.At > 0 {
			read = "read " + agoWords(u.At, now)
		}
		setGroup(strings.ToLower(strings.Join(nonEmpty(planName(t, u), read), " · ")), func() {
			for _, w := range u.Windows {
				used := windowUsed(w)
				ink := pal.mute
				if used >= 50 {
					ink = pal.amber
				}
				setRow(strings.ToUpper(windowWords(w.Name)[:1])+windowWords(w.Name)[1:], resetsWhen(w.Resets, now), func() {
					ui.Text(fmt.Sprintf("%.0f%% used", used)).Style(s.Font(machine), s.FontSize(secondary), s.TextColor(ink), s.SingleLine(true))
				})
			}
		})
	})
}

// machinesScreen is Machines (端末): this computer, then every paired device, each with its Orb
// and what it can do from here.
func (a *app) machinesScreen() {
	o, pal := a.o, p()
	settingsPage("端末", "Machines", nil, func() {
		setGroup("this computer", func() {
			var self *Machine
			for i := range o.home.Machines {
				if o.home.Machines[i].Self {
					self = &o.home.Machines[i]
				}
			}
			name, version := device, a.currentOrbVersion()
			if self != nil {
				name, version = cmp.Or(self.Name, device), cmp.Or(self.Version, version)
			}
			setRow(name, strings.Join(nonEmpty("orb "+version, fingerprint(o.state.Self, 6)), " · "), func() {
				ink := hue(o.hue(o.state.Self), pal.fg)
				diamond(ink, 8)
			})
			up := map[bool]string{true: "up, peer to peer", false: "starting"}[o.state.Up]
			setRow("Mitosis", up, func() {
				onPress(actionKey("pair a device"), func() { a.openSection("mitosis") })
			})
		})
		var peers []Machine
		for _, m := range o.home.Machines {
			if !m.Self {
				peers = append(peers, m)
			}
		}
		connected := 0
		for _, m := range peers {
			if m.Connected {
				connected++
			}
		}
		caption := "devices"
		if len(peers) > 0 {
			caption = fmt.Sprintf("devices · %d of %d connected", connected, len(peers))
		}
		setGroup(caption, func() {
			if len(peers) == 0 {
				setRow("No device paired yet", "Pair one in Mitosis: it then runs conversations from here.", nil)
			}
			for _, m := range peers {
				a.peerRow(m)
			}
		})
	})
}

// shortcutsSection is Shortcuts (鍵盤): the keys, grouped, as the sheet of ⌘/ lists them.
func (a *app) shortcutsSection() {
	pal := p()
	settingsPage("鍵盤", "Shortcuts", nil, func() {
		for _, g := range desktopShortcuts() {
			setGroup(strings.ToLower(g.title), func() {
				for _, it := range g.items {
					setRow(it.desc, "", func() {
						for _, k := range it.keys {
							keyCap(k, keyFill(), pal.meta)
						}
					})
				}
			})
		}
	})
}

// navIcon is a section's 16px monoline icon, one stroke weight, drawn on a 16 grid.
func navIcon(kind string, ink s.Color) {
	ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
		x, y := r.X, r.Y
		line := func(path *ui.Path) { pt.StrokePath(path.Cap(ui.RoundCap).Join(ui.RoundJoin), stroke, ink) }
		seg := func(x0, y0, x1, y1 float32) {
			var p ui.Path
			line(p.MoveTo(x+x0, y+y0).LineTo(x+x1, y+y1))
		}
		dotAt := func(cx, cy, rad float32) {
			var p ui.Path
			pt.FillPath(p.Circle(x+cx, y+cy, rad), ink)
		}
		rect := func(rx, ry, w, h, rad float32, fill bool) {
			var p ui.Path
			roundRect(&p, x+rx, y+ry, w, h, rad)
			if fill {
				pt.FillPath(&p, ink)
			}
			line(&p)
		}
		switch kind {
		case "general":
			var c ui.Path
			line(c.Circle(x+8, y+8, 2.4))
			seg(8, 1.5, 8, 3.5)
			seg(8, 12.5, 8, 14.5)
			seg(1.5, 8, 3.5, 8)
			seg(12.5, 8, 14.5, 8)
			seg(3.4, 3.4, 4.8, 4.8)
			seg(11.2, 11.2, 12.6, 12.6)
			seg(3.4, 12.6, 4.8, 11.2)
			seg(11.2, 4.8, 12.6, 3.4)
		case "providers":
			rect(2, 3, 12, 4, 1, false)
			rect(2, 9, 12, 4, 1, false)
			dotAt(5, 5, 0.75)
			dotAt(5, 11, 0.75)
		case "usage":
			var e ui.Path
			ellipse(&e, x+8, y+8, 6, 3.2)
			line(&e)
			dotAt(12.6, 9.6, 1)
		case "machines":
			rect(2, 3, 12, 8, 1, false)
			seg(6, 13.5, 10, 13.5)
		case "plugins":
			rect(2, 2, 5, 5, 1, false)
			rect(9, 2, 5, 5, 1, false)
			rect(2, 9, 5, 5, 1, false)
			rect(9, 9, 5, 5, 1, true)
		case "mcp":
			seg(6, 10, 10, 6)
			var l1 ui.Path
			l1.MoveTo(x+7, y+4.5).LineTo(x+8.5, y+3)
			arc(&l1, x+10.25, y+4.75, 2.475, -135, 45)
			l1.LineTo(x+10.5, y+8)
			line(&l1)
			var l2 ui.Path
			l2.MoveTo(x+9, y+11.5).LineTo(x+7.5, y+13)
			arc(&l2, x+5.75, y+11.25, 2.475, 45, 225)
			l2.LineTo(x+5.5, y+8)
			line(&l2)
		case "mitosis":
			var c1, c2 ui.Path
			line(c1.Circle(x+5.5, y+8, 3.5))
			line(c2.Circle(x+10.5, y+8, 3.5))
		case "shortcuts":
			rect(1.5, 4, 13, 8, 1, false)
			for _, kx := range []float32{4, 6.5, 9, 11.5} {
				dotAt(kx, 7, 0.7)
			}
			seg(5, 9.5, 11, 9.5)
		}
	})
}

// roundRect adds a rectangle with rounded corners to path.
func roundRect(path *ui.Path, x, y, w, h, r float32) {
	path.MoveTo(x+r, y).LineTo(x+w-r, y).QuadTo(x+w, y, x+w, y+r).LineTo(x+w, y+h-r).QuadTo(x+w, y+h, x+w-r, y+h).
		LineTo(x+r, y+h).QuadTo(x, y+h, x, y+h-r).LineTo(x, y+r).QuadTo(x, y, x+r, y).Close()
}

// ellipse adds an ellipse to path, four cubic quarters.
func ellipse(path *ui.Path, cx, cy, rx, ry float32) {
	const k = 0.5523
	path.MoveTo(cx+rx, cy).
		CubeTo(cx+rx, cy+ry*k, cx+rx*k, cy+ry, cx, cy+ry).
		CubeTo(cx-rx*k, cy+ry, cx-rx, cy+ry*k, cx-rx, cy).
		CubeTo(cx-rx, cy-ry*k, cx-rx*k, cy-ry, cx, cy-ry).
		CubeTo(cx+rx*k, cy-ry, cx+rx, cy-ry*k, cx+rx, cy).Close()
}

// arc continues path along a circle from angle a0 to a1 in degrees (clockwise on screen as they
// grow), in cubic pieces of at most a quarter turn.
func arc(path *ui.Path, cx, cy, r, a0, a1 float32) {
	n := int(math.Ceil(math.Abs(float64(a1-a0)) / 90))
	step := (a1 - a0) / float32(n)
	for i := range n {
		t0 := float64(a0+step*float32(i)) * math.Pi / 180
		t1 := float64(a0+step*float32(i+1)) * math.Pi / 180
		k := float32(4.0 / 3.0 * math.Tan((t1-t0)/4))
		x0, y0 := cx+r*float32(math.Cos(t0)), cy+r*float32(math.Sin(t0))
		x1, y1 := cx+r*float32(math.Cos(t1)), cy+r*float32(math.Sin(t1))
		path.CubeTo(x0-k*r*float32(math.Sin(t0)), y0+k*r*float32(math.Cos(t0)), x1+k*r*float32(math.Sin(t1)), y1-k*r*float32(math.Cos(t1)), x1, y1)
	}
}
