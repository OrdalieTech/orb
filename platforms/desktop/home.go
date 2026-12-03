package main

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// homeScreen starts a session: the prompt box pinned cleanly at the bottom (exact same position
// and width as in a conversation — zero vertical jump when starting a session), with the Mitosis
// peers, contextual folder scope, and unified threads list scrolling calmly above it.
func (a *app) homeScreen(c *ui.Context) {
	// A small tile keeps Home minimal above its prompt box.
	small := a.narrow || a.building != nil && a.building.height > 0 && a.building.height < 480
	pane := ui.Column(c.Key("in:home")).Grow(1).Basis(0).FillWidth().Transition(a.entering)
	pane.Children(func() {
		ui.Scroll(c.Key("in:home:scroll")).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().MaxWidth(column).Margin(0, ui.Auto).Padding(20, margin, 24).Children(func() {
				a.homeBody(c, small)
			})
		})
		a.promptBox(c, nil, a.homePlaceholder())
		a.dropOverlay(c, pane)
	})
	a.handleDroppedFiles(pane, "", a.target[0])
}

// homePlaceholder reflects where Home's next session will start: folder, remote peer, or default.
func (a *app) homePlaceholder() string {
	peer := cmp.Or(a.target[0], a.o.state.Self)
	m := a.o.machine(peer)
	remote := m != nil && !m.Self
	cwd := a.target[1]
	switch {
	case cwd != "" && remote:
		return fmt.Sprintf("Work in %s on %s…", path.Base(cwd), m.Name)
	case cwd != "":
		return fmt.Sprintf("Work in %s…", path.Base(cwd))
	case remote:
		return fmt.Sprintf("New session on %s…", m.Name)
	default:
		return "Message…"
	}
}

// homeBody is Home above its pinned prompt box: Mitosis peers, quiet status summary, contextual
// folder scope pills, and one unified threads list (open sessions first, then recent threads).
func (a *app) homeBody(c *ui.Context, small bool) {
	o, pal := a.o, p(c)
	if small {
		a.launching(c)
		a.boot(c)
		return
	}

	// Top: compact Mitosis peer grid + quiet 1-line summary right under it.
	a.homeScopeBar(c)
	workingCount := 0
	for _, m := range o.home.Machines {
		_, w := peerActivityLabel(m.Running)
		workingCount += w
	}
	if workingCount == 0 {
		for _, t := range o.state.Tabs {
			if t.Busy {
				workingCount++
			}
		}
	}
	ui.Row(c).FillWidth().Margin(0, 0, 14).Gap(8).AlignItems(ui.Center).Children(func() {
		needs := strings.HasPrefix(o.state.Summary, "needs")
		ink := pal.meta
		if needs {
			ink = rupture
		}
		dotColor := map[bool]ui.Color{true: pal.fg, false: pal.rule}[o.state.Up]
		if needs {
			dotColor = rupture
		}
		dot(c, dotColor, 6, !o.state.Up || workingCount > 0, false)
		ui.Text(c, cmp.Or(o.state.Summary, "starting Mitosis…")).Grow(1).Basis(0).FontSize(12).TextColor(ink).SingleLine()
		if link(c, "settings", keys(",")) {
			a.settings()
		}
	})

	// Middle: contextual folder scope pills + launching/boot status.
	a.homeFolders(c)
	a.launching(c)
	a.boot(c)

	// Main body: ONE clean, unified threads list (open sessions first, then recent stored threads).
	var openTabs []Tab
	for _, t := range o.state.Tabs {
		if a.deviceFilter != "" && t.Peer != a.deviceFilter {
			continue
		}
		if a.folderFilter != "" && t.CWD != a.folderFilter {
			continue
		}
		openTabs = append(openTabs, t)
	}
	slices.SortStableFunc(openTabs, func(x, y Tab) int {
		rank := func(t Tab) int {
			switch {
			case t.Ask != nil:
				return 0
			case t.Busy:
				return 1
			case t.Unread > 0:
				return 2
			case !t.Asleep:
				return 3
			}
			return 4
		}
		return rank(x) - rank(y)
	})

	var recent []Entry
	for _, e := range o.home.Entries {
		if e.Open {
			continue
		}
		if a.deviceFilter != "" && e.Machine != a.deviceFilter {
			continue
		}
		if a.folderFilter != "" && e.CWD != a.folderFilter {
			continue
		}
		recent = append(recent, e)
		if len(recent) >= 12 {
			break
		}
	}

	if a.shouldRemindUpdate() || a.upd.updating || a.upd.needsDownload {
		ver := a.latestKnownVersion()
		ui.Row(c.Key("update-pill")).FillWidth().Padding(0, 0, 8).Justify(ui.Center).Children(func() {
			pill := ui.Row(c).Padding(4, 10).Gap(8).Radius(99).Background(pal.recessed).Border(1, pal.rule).AlignItems(ui.Center)
			pill.Children(func() {
				dot(c, pal.fg, 5, false, false)
				ui.Text(c, "Orb "+ver).FontSize(12).FontWeight(medium).TextColor(pal.fg)
				updLbl := "Update"
				if a.upd.updating {
					updLbl = "Updating…"
				} else if a.upd.needsDownload {
					updLbl = "Download"
				}
				updBtn := hover(ui.Row(c.Key("upd-go")).Padding(1, 7).Radius(99).Background(pal.fg), pal.fg.Alpha(0.85)).Children(func() {
					ui.Text(c, updLbl).FontSize(11).FontWeight(medium).TextColor(pal.bg)
				})
				if press(updBtn) && !a.upd.updating {
					if a.upd.needsDownload {
						openURL(cmp.Or(a.upd.releaseURL, githubReleasesURL))
						a.upd.needsDownload = false
					} else {
						a.runUpdate()
					}
				}
				dis := hover(ui.Row(c.Key("upd-dismiss")).Size(18, 18).Radius(99).Justify(ui.Center).AlignItems(ui.Center), pal.hover).Children(func() {
					ui.Text(c, "×").FontSize(13).TextColor(pal.meta)
				})
				if press(dis.Tooltip("Remind me tomorrow")) {
					a.dismissUpdateReminder()
				}
			})
		})
	}
	if (len(openTabs) > 0 || len(recent) > 0) && o.state.Up {
		ui.Column(c).FillWidth().Margin(10, 0, 0).Children(func() {
			ui.Row(c).FillWidth().Margin(0, 0, 6).AlignItems(ui.Center).Children(func() {
				hudLabel(c, 1, "threads", "").Grow(1)
				if link(c, "all threads", keys("K")) {
					a.openPalette()
				}
			})
			for _, t := range openTabs {
				t := t
				title := cmp.Or(t.Title, "new session")
				meta := ""
				if t.Remote {
					meta = t.Where
				}
				state := "live"
				switch {
				case t.Ask != nil:
					state = "asks"
				case t.Busy:
					state = "working"
				case t.Unread > 0:
					state = fmt.Sprintf("%d new", t.Unread)
				case t.Asleep:
					state = "asleep"
				}
				row := sessionRow(c.Key("tab:"+t.ID), title, meta, state, t.Busy, t.Ask != nil, true, o.hue(t.Peer))
				row.ContextMenu(func(m *ui.Menu) {
					if m.Item("Rename…").Chosen() {
						a.rename = &renaming{name: title, row: t.ID, apply: func(name string) { o.send("rename", "tab", t.ID, "name", name) }}
					}
					if m.Item("Close").Chosen() {
						a.close(t.ID)
					}
				})
				a.carry(row, carried{tab: t.ID})
				if press(row) {
					if sp := clickSplit(row); sp != "" {
						a.place(a.active, sp, t.ID, false)
					} else {
						a.show(t.ID)
					}
				}
			}
			for _, e := range recent {
				meta := ""
				if m := o.machine(e.Machine); m != nil && !m.Self {
					meta = m.Name
				}
				row := sessionRow(c.Key(e.Key), e.Title, meta, ago(e.Modified), e.Live, e.Asks, false, o.hue(e.Machine))
				row.ContextMenu(func(m *ui.Menu) { a.threadMenu(m, e) })
				if press(row) {
					if sp := clickSplit(row); sp != "" {
						a.dropped(a.active, sp, carried{key: e.Key})
					} else {
						a.open(e.Key)
					}
				}
			}
		})
	}
}

// sessionRow is one line per session: its title, then where it lives and its condition in words
// (live, asking, or how long ago). No rules between rows: the space and the weight of the open one
// are enough.
func sessionRow(c *ui.Context, title, meta, age string, live, asks, current bool, hueN int) ui.Element {
	pal := p(c)
	e := hover(ui.Row(c).AlignSelf(ui.Stretch).Padding(9, 8).Margin(0, -8).Gap(10).Radius(soft), pal.hover)
	return e.Children(func() {
		where(c, hueN, live, asks, pal.mute)
		w := 400
		if current || live {
			w = strong
		}
		ui.Text(c, title).Grow(1).Basis(0).FontSize(15).FontWeight(w).SingleLine().Tooltip(title)
		state := age
		switch {
		case asks:
			state = "asks"
		case live:
			state = "working"
		}
		ink := pal.meta
		stateWeight := 400
		switch {
		case asks:
			ink = rupture
			stateWeight = medium
		case live:
			ink = pal.fg
			stateWeight = medium
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			if live && !asks {
				dot(c, pal.fg, 5, true, false)
			}
			ui.Text(c, strings.Join(nonEmpty(meta, state), " · ")).FontSize(small).FontWeight(stateWeight).TextColor(ink).SingleLine()
		})
	})
}

// launching is what starting Orb on a device is doing, on whichever screen started it.
func (a *app) launching(c *ui.Context) {
	text := a.o.state.Launching
	if text == "" {
		return
	}
	starting := strings.HasPrefix(text, "starting")
	ink := rupture
	if starting {
		ink = p(c).mute
	}
	ui.Row(c).FillWidth().PaddingY(8).Gap(10).Children(func() {
		dot(c, ink, 8, starting, false)
		ui.Text(c, text).Grow(1).Basis(0).FontSize(small).TextColor(ink).MaxLines(3)
	})
}

// tidy writes a path the way its owner reads it: /home/name or /Users/name as ~. Rows call it each
// frame, so it allocates only when it shortens a path.
func tidy(p string) string {
	for _, root := range []string{"/home/", "/Users/"} {
		if rest, ok := strings.CutPrefix(p, root); ok && rest != "" && rest[0] != '/' {
			if i := strings.IndexByte(rest, '/'); i >= 0 {
				return "~" + rest[i:]
			}
			return "~"
		}
	}
	return p
}

// explorer chooses the folder a session starts in, on a machine: floating out of the prompt box's
// place (above or below it, as the room allows, never past the window), or a dialog over a screen.
// At its top the path, each folder of it a click back; then a filter that ↩ follows (or a path
// typed whole); the folders in it, git ones marked, a click going in, a double click starting
// there; its recent folders when it shows the home; start here at its foot.
func (a *app) explorer(c *ui.Context) {
	o, pal := a.o, p(c)
	peer := a.exploring
	m := o.machine(peer)
	open := m != nil
	if a.dirOf != peer {
		a.readDirs(peer, "")
	}
	d := a.dirFiles
	q := strings.ToLower(strings.TrimSpace(a.path))
	var shown []FSEntry
	for _, x := range d.Entries {
		if q == "" || strings.Contains(strings.ToLower(x.Name), q) {
			shown = append(shown, x)
		}
	}
	a.dirPick = clampIndex(a.dirPick, len(shown))
	openEntry := func(e FSEntry, splitSide string) {
		at := path.Join(d.Path, e.Name)
		if e.Dir {
			a.readDirs(peer, at)
			return
		}
		a.exploring = ""
		a.openFile(peer, at, splitSide)
	}
	body := func() {
		ui.Row(c).FillWidth().Padding(12, 12, 2, 8).Gap(2).AlignItems(ui.Center).Children(func() {
			// Back to the machines it was chosen among.
			if press(hover(ui.Row(c).Size(22, 22).Radius(soft).Justify(ui.Center).AlignItems(ui.Center), pal.hover).Children(func() {
				ui.Text(c, "‹").FontSize(16).TextColor(pal.mute)
			}).Tooltip("Back")) {
				a.exploring = ""
				a.chooseWhere()
			}
			where(c, o.hue(peer), false, false, pal.fg)
			label(c, m.Name).TextColor(pal.meta).MarginStart(4).MarginEnd(8).MaxWidth(120).Tooltip(m.Name)
			// Between the folders a / (none after the root, which is one); the last, where it is, in ink.
			cs := crumbs(d.Path)
			if len(cs) > 4 { // a deep path keeps where it starts and where it is
				cs = append(append(cs[:1:1], [2]string{"…", cs[len(cs)-3][1]}), cs[len(cs)-2:]...)
			}
			for i, cr := range cs {
				if i > 0 && cs[i-1][0] != "/" {
					ui.Text(c.Key("/"+cr[1]), "/").FontSize(12).TextColor(pal.rule)
				}
				ink := pal.mute
				if i == len(cs)-1 {
					ink = pal.fg
				}
				if press(ui.Row(c.Key(cr[1])).Padding(2, 4).Radius(5).Children(func() { ui.Text(c, cr[0]).FontSize(12).FontWeight(medium).TextColor(ink) })) {
					a.readDirs(peer, cr[1])
				}
			}
		})
		in := field(c, &a.path, "filter · or a path, ↩", false).Margin(6, 10, 4).FontSize(small).AutoFocus()
		if in.Changed() {
			a.dirPick = 0
		}
		if in.Submitted() {
			switch t := strings.TrimSpace(a.path); {
			case strings.HasPrefix(t, "/") || strings.HasPrefix(t, "~"):
				a.readDirs(peer, t)
			case len(shown) > 0:
				openEntry(shown[a.dirPick], "")
			}
		}
		moveDir := func(delta int) {
			if len(shown) > 0 {
				a.dirPick = (a.dirPick + delta + len(shown)) % len(shown)
			}
		}
		c.OnShortcut(0, ui.KeyDown, func() { moveDir(1) })
		c.OnShortcut(0, ui.KeyUp, func() { moveDir(-1) })
		c.OnShortcut(ui.Ctrl, ui.KeyN, func() { moveDir(1) })
		c.OnShortcut(ui.Ctrl, ui.KeyP, func() { moveDir(-1) })
		c.OnShortcut(ui.Alt, ui.KeyEnter, func() {
			if len(shown) > 0 {
				openEntry(shown[a.dirPick], "right")
			}
		})
		c.OnShortcut(ui.Alt|ui.Shift, ui.KeyEnter, func() {
			if len(shown) > 0 {
				openEntry(shown[a.dirPick], "bottom")
			}
		})
		if q == "" && d.Parent != "" && d.Parent != d.Path {
			c.OnShortcut(0, ui.KeyBackspace, func() { a.readDirs(peer, d.Parent) })
		}
		c.OnShortcut(0, ui.KeyEscape, func() { a.exploring = "" })
		ui.Scroll(c).FillWidth().MaxHeight(340).Shrink(1).Padding(2, 10, 4).Children(func() {
			if a.dirErr != "" {
				ui.Text(c, a.dirErr).FontSize(12).TextColor(rupture).Padding(6, 4)
			}
			if d.Parent != "" && q == "" {
				if press(dirRow(c.Key(".."), "..", false)) {
					a.readDirs(peer, d.Parent)
				}
			}
			for i, x := range shown {
				at := path.Join(d.Path, x.Name)
				labelName := x.Name
				if x.Dir {
					labelName += "/"
				}
				row := dirRow(c.Key(x.Name), labelName, x.Git)
				if i == a.dirPick {
					row.Background(pal.raised)
				}
				if row.Hovered() {
					a.dirPick = i
				}
				if x.Dir && row.DoubleClicked() {
					a.exploring = ""
					a.start(peer, at)
				} else if press(row) {
					openEntry(x, clickSplit(row))
				}
			}
			switch {
			case d.Path == "" && a.dirErr == "":
				empty(c, "reading…").PaddingX(8)
			case d.Path != "" && len(shown) == 0 && q != "":
				empty(c, "nothing here matches · ↩ opens a path").PaddingX(8)
			case d.Path != "" && len(d.Entries) == 0:
				empty(c, "empty folder").PaddingX(8)
			}
			if q == "" && d.Parent != "" && tidy(d.Path) == "~" && len(m.Folders) > 0 {
				label(c, "recent").Padding(12, 0, 2).TextColor(pal.meta)
				for i, f := range m.Folders {
					if i == 5 {
						break
					}
					if press(dirRow(c.Key("r:"+f.CWD), tidy(f.CWD), false)) {
						a.readDirs(peer, f.CWD)
					}
				}
			}
		})
		rule(c, pal.rule)
		ui.Row(c).FillWidth().Padding(8, 10, 10, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "↩ open · ⌥↩ split right · ⌫ up").Grow(1).Basis(0).MinWidth(0).FontSize(12).TextColor(pal.meta).SingleLine()
			if d.Path != "" && btn(c, "use this folder", true, pal.fg, pal.bg) {
				a.exploring = ""
				a.start(peer, d.Path)
			}
		})
	}
	if !open {
		a.exploring = ""
		return
	}
	if len(a.stack) > 0 || a.active == nil {
		modal(c, &open, 440, body)
	} else {
		// Out of the prompt box, its left edge on the box's, clear of it.
		popover(c, &a.active.boxAt, &open, 440, true, body)
	}
	if !open {
		a.exploring = ""
	}
}

// explore opens the explorer on a machine, at its home.
func (a *app) explore(peer string) {
	a.exploring, a.dirOf, a.dir, a.dirFiles, a.dirPick = peer, "", Dirs{}, FSList{}, 0
}

// readDirs lists a folder and its files on a machine, its home for "", into the explorer.
func (a *app) readDirs(peer, dir string) {
	if a.dirOf != peer {
		a.dir = Dirs{}
		a.dirFiles = FSList{}
	}
	a.dirOf, a.path, a.dirErr, a.dirPick = peer, "", "", 0
	then(a.o, func(r FSList, err error) {
		if a.dirOf != peer {
			return
		}
		if err != nil {
			a.dirErr = err.Error()
			return
		}
		a.dirFiles = r
	}, "fs.list", "machine", peer, "path", dir)
}

// dirRow is a folder in the explorer, a line tight: its name, git when it is a repository.
func dirRow(c *ui.Context, name string, git bool) ui.Element {
	pal := p(c)
	e := hover(ui.Row(c).FillWidth().Height(28).Padding(0, 8).Gap(10).Radius(soft).AlignItems(ui.Center), pal.hover)
	return e.Children(func() {
		ui.Text(c, name).Grow(1).Basis(0).FontSize(small).SingleLine()
		if git {
			label(c, "git").TextColor(pal.meta)
		}
	})
}

// crumbs are a path's folders, as their names (the home as ~) and their paths.
func crumbs(p string) [][2]string {
	if p == "" {
		return nil
	}
	out := [][2]string{{"/", "/"}}
	rest := strings.Trim(p, "/")
	at := ""
	if t := tidy(p); strings.HasPrefix(t, "~") {
		at = p[:len(p)-len(t)+1]
		out = [][2]string{{"~", at}}
		rest = strings.Trim(t[1:], "/")
	}
	if rest == "" {
		return out
	}
	for _, name := range strings.Split(rest, "/") {
		at += "/" + name
		out = append(out, [2]string{name, at})
	}
	return out
}

func nonEmpty(s ...string) []string {
	var out []string
	for _, v := range s {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// boot is what starting is doing, line by line as each part answers, as an EVA's entry plug reads
// out its start: shown while this computer's Mitosis is not up yet, and only when that takes long
// enough to read (a Mitosis already running answers before it would show).
func (a *app) boot(c *ui.Context) {
	o, pal := a.o, p(c)
	if o.state.Up {
		return
	}
	if wait := 300*time.Millisecond - time.Since(o.began); wait > 0 {
		c.After(wait)
		return
	}
	connected := 0
	for _, m := range o.home.Machines {
		if m.Connected && !m.Self {
			connected++
		}
	}
	type line struct{ step, what string }
	lines := []line{{"orb app", "starting"}}
	if o.running != "" {
		lines[0].what = tidy(o.running)
		lines = append(lines, line{"mitosis", "starting Mitosis on this computer…"})
	}
	if len(o.home.Machines) > 0 {
		lines = append(lines, line{"peers", fmt.Sprintf("%d of %d connected", connected, len(o.home.Machines)-1)})
	}
	if s := o.state.Summary; strings.HasPrefix(s, "orb app ended") {
		lines = append(lines, line{"error", s})
	}
	ui.Column(c).FillWidth().Margin(10, 0, 0).Gap(4).Children(func() {
		for _, l := range lines {
			ink := pal.mute
			if l.step == "error" {
				ink = rupture
			}
			ui.Row(c.Key(l.step)).FillWidth().Gap(12).Transition(ui.ElementTransition{Enter: &ui.Motion{Y: 4}, Animation: &opening}).Children(func() {
				label(c, l.step).Width(64)
				ui.Text(c, l.what).Grow(1).Basis(0).MinWidth(0).FontSize(12).TextColor(ink).SingleLine()
			})
		}
	})
}

// homeScopeBar shows the compact Mitosis peer grid (+ pair device card). Clicking a peer aims
// Home's prompt box and narrows the threads list below.
func (a *app) homeScopeBar(c *ui.Context) {
	o, pal := a.o, p(c)
	machines := slices.Clone(o.home.Machines)
	slices.SortStableFunc(machines, func(x, y Machine) int {
		if x.Self != y.Self {
			if x.Self {
				return -1
			}
			return 1
		}
		return strings.Compare(x.Name, y.Name)
	})
	if len(machines) == 0 {
		return
	}
	var visible []Machine
	hiddenCount := 0
	for _, m := range machines {
		if a.hiddenPeers[m.ID] {
			hiddenCount++
			if !a.showHiddenPeers {
				continue
			}
		}
		visible = append(visible, m)
	}
	ui.Column(c).FillWidth().Margin(0, 0, 10).Gap(6).Children(func() {
		if len(visible) > 0 {
			ui.Grid(c).FillWidth().Columns(map[bool]int{true: 2, false: 3}[a.narrow]).Gap(8).Children(func() {
				for _, m := range visible {
					m := m
					up := m.Connected
					if m.Self {
						up = o.state.Up
					}
					on := a.deviceFilter == m.ID
					hidden := a.hiddenPeers[m.ID]
					name := m.Name
					if m.Self {
						name = device
					}
					_, working := peerActivityLabel(m.Running)
					statusText := ""
					switch {
					case !up:
						statusText = map[bool]string{true: "starting…", false: "offline"}[m.Self]
					case len(m.Running) > 0:
						statusText = fmt.Sprintf("%d live", len(m.Running))
					}
					bg := pal.raised
					if on {
						bg = pal.recessed
					}
					card := ui.Row(c.Key("peer:"+m.ID)).FillWidth().Height(42).Padding(0, 10).Gap(7).Radius(6).
						Background(bg).Border(1, pal.rule.Alpha(0.7)).AlignItems(ui.Center)
					hover(card, pal.hover)
					card.ContextMenu(func(menu *ui.Menu) {
						if on {
							if menu.Item("Clear filter").Chosen() {
								a.deviceFilter, a.folderFilter = "", ""
								a.aimHome("", "")
							}
						} else {
							if menu.Item("Target for new sessions").Chosen() {
								a.deviceFilter, a.folderFilter = m.ID, ""
								if m.Self {
									a.aimHome("", "")
								} else {
									a.aimHome(m.ID, "")
								}
							}
						}
						if m.Launch {
							if menu.Item("Browse folders…").Chosen() {
								a.exploring = m.ID
							}
						}
						if menu.Item("Providers & accounts…").Chosen() {
							a.push(screen{kind: "providers", peer: m.ID})
						}
						if menu.Item("Plugins…").Chosen() {
							a.push(screen{kind: "plugins", peer: m.ID})
						}
						menu.Submenu("Change color", func(sub *ui.Menu) {
							if sub.Item("Auto").Checked(m.Hue == 0).Chosen() {
								o.send("hue", "machine", m.ID, "hue", 0)
							}
							sub.Separator()
							for idx, cname := range hueNames {
								hueIdx := idx + 1
								title := strings.ToUpper(cname[:1]) + cname[1:]
								if sub.Item(title).Checked(m.Hue == hueIdx).Chosen() {
									o.send("hue", "machine", m.ID, "hue", hueIdx)
								}
							}
						})
						menu.Separator()
						if !m.Self {
							if menu.Item("Rename…").Chosen() {
								a.rename = &renaming{name: m.Name, apply: func(newName string) {
									o.send("rename", "machine", m.ID, "name", newName)
								}}
							}
						}
						hideLabel := "Hide peer"
						if hidden {
							hideLabel = "Unhide peer"
						}
						if menu.Item(hideLabel).Chosen() {
							if a.hiddenPeers == nil {
								a.hiddenPeers = map[string]bool{}
							}
							if hidden {
								delete(a.hiddenPeers, m.ID)
							} else {
								a.hiddenPeers[m.ID] = true
								if a.deviceFilter == m.ID {
									a.deviceFilter, a.folderFilter = "", ""
									a.aimHome("", "")
								}
							}
						}
						if !m.Self {
							if menu.Item("Forget device…").Chosen() {
								a.picker = &picker{
									title:   "Forget " + m.Name + "?",
									options: []string{"forget · revoke its access"},
									pick: func(string) {
										o.send("forget", "machine", m.ID)
									},
								}
							}
						}
					})
					card.Children(func() {
						where(c, o.hue(m.ID), up && working > 0, !up && !m.Self, map[bool]ui.Color{true: pal.fg, false: pal.mute}[on])
						ui.Text(c, name).Grow(1).Basis(0).MinWidth(0).FontSize(13).FontWeight(strong).TextColor(pal.fg).SingleLine()
						if statusText != "" {
							statusInk, statusWeight := pal.meta, 400
							switch {
							case !up:
								statusInk = rupture
							case working > 0:
								statusInk, statusWeight = pal.fg, medium
							}
							ui.Text(c, statusText).FontSize(11).FontWeight(statusWeight).TextColor(statusInk).SingleLine()
						}
					})
					if press(card.Tooltip("Click to target " + name + " · right-click for options")) {
						if on {
							a.deviceFilter, a.folderFilter = "", ""
							a.aimHome("", "")
						} else {
							a.deviceFilter, a.folderFilter = m.ID, ""
							if m.Self {
								a.aimHome("", "")
							} else {
								a.aimHome(m.ID, "")
							}
						}
					}
				}
				pairCard := ui.Row(c.Key("peer:pair")).FillWidth().Height(42).Padding(0, 10).Radius(6).
					Border(1, pal.rule.Alpha(0.45)).Justify(ui.Center).AlignItems(ui.Center)
				hover(pairCard, pal.hover)
				pairCard.Children(func() {
					ui.Text(c, "+ pair device").FontSize(12).FontWeight(medium).TextColor(pal.mute).SingleLine()
				})
				if press(pairCard.Tooltip("Pair another computer with this Orb")) {
					a.picker = &picker{
						title:   "pair device",
						options: []string{"invite a device · QR & command", "join a device · paste code"},
						pick: func(s string) {
							if strings.HasPrefix(s, "invite") {
								a.push(screen{kind: "invite"})
							} else {
								a.push(screen{kind: "join"})
							}
						},
					}
				}
			})
		}
		if hiddenCount > 0 {
			ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
				toggleText := fmt.Sprintf("%d hidden · show", hiddenCount)
				if a.showHiddenPeers {
					toggleText = "hide hidden"
				}
				link := hover(ui.Row(c.Key("peers:hidden-toggle")).Padding(2, 6).Radius(4), pal.hover)
				link.Children(func() {
					ui.Text(c, toggleText).FontSize(11).TextColor(pal.meta).SingleLine()
				})
				if press(link) {
					a.showHiddenPeers = !a.showHiddenPeers
				}
			})
		}
	})
}

// homeFolders shows inline recent folder scope pills for the selected or aimed peer.
func (a *app) homeFolders(c *ui.Context) {
	o, pal := a.o, p(c)
	scopePeer := cmp.Or(a.deviceFilter, a.target[0], o.state.Self)
	m := o.machine(scopePeer)
	if m == nil || (len(m.Folders) == 0 && !m.Launch) {
		return
	}
	folders := m.Folders
	if len(folders) > 8 {
		folders = folders[:8]
	}
	if len(folders) == 0 && a.deviceFilter == "" {
		return
	}
	ui.Column(c).FillWidth().Margin(0, 0, 10).Children(func() {
		ui.Row(c).FillWidth().Wrap().Gap(5).AlignItems(ui.Center).Children(func() {
			if len(folders) > 0 {
				allOn := a.folderFilter == ""
				allBtn := ui.Row(c.Key("dir:all")).Padding(3, 8).Radius(6)
				if allOn {
					allBtn.Background(pal.recessed)
				} else {
					hover(allBtn, pal.hover)
				}
				allBtn.Children(func() {
					ui.Text(c, "all").FontSize(11.5).FontWeight(map[bool]int{true: medium, false: 400}[allOn]).TextColor(map[bool]ui.Color{true: pal.fg, false: pal.meta}[allOn]).SingleLine()
				})
				if press(allBtn) {
					a.folderFilter = ""
					a.aimHome(map[bool]string{true: "", false: m.ID}[m.Self], "")
				}
			}
			for _, f := range folders {
				f := f
				on := a.folderFilter == f.CWD
				labelText := path.Base(f.CWD)
				if labelText == "." || labelText == "" {
					labelText = f.CWD
				}
				pill := ui.Row(c.Key("dir:"+f.CWD)).Padding(3, 8).Gap(5).Radius(6).AlignItems(ui.Center)
				if on {
					pill.Background(pal.recessed)
				} else {
					hover(pill, pal.hover)
				}
				pill.Children(func() {
					ui.Text(c, labelText).FontSize(11.5).FontWeight(map[bool]int{true: medium, false: 400}[on]).TextColor(map[bool]ui.Color{true: pal.fg, false: pal.mute}[on]).SingleLine()
					if f.Threads > 0 {
						ui.Text(c, fmt.Sprint(f.Threads)).FontSize(10.5).TextColor(pal.meta).SingleLine()
					}
				})
				if press(pill.Tooltip(tidy(f.CWD))) {
					if on {
						a.folderFilter = ""
						a.aimHome(map[bool]string{true: "", false: m.ID}[m.Self], "")
					} else {
						a.folderFilter = f.CWD
						a.aimHome(m.ID, f.CWD)
					}
				}
			}
			if m.Launch {
				browse := hover(ui.Row(c.Key("dir:browse")).Padding(3, 8).Radius(6), pal.hover)
				browse.Children(func() {
					ui.Text(c, "browse ›").FontSize(11.5).TextColor(pal.meta).SingleLine()
				})
				if press(browse) {
					a.exploring = m.ID
				}
			}
		})
	})
}
