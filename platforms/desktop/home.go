package main

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// homeScreen starts a session: the prompt box pinned cleanly at the bottom (exact same position
// and width as in a conversation — zero vertical jump when starting a session), with the Mitosis
// peers, contextual folder scope, and unified threads list scrolling calmly above it.
func (a *app) homeScreen() {
	// A small tile keeps Home minimal above its prompt box.
	small := a.narrow || a.building != nil && a.building.height > 0 && a.building.height < 480
	pane := ui.Column().Key("in:home").Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), a.entering)
	pane.Children(func() {
		ui.ScrollView().Key("in:home:scroll").Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.MaxWidth(column), style.Margin(0, style.AutoMargin), style.Padding(20, margin, 24)).Children(func() {
				a.homeBody(small)
			})
		})
		a.promptBox(nil, a.homePlaceholder())
		a.dropOverlay(pane)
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
func (a *app) homeBody(small bool) {
	o, pal := a.o, p()
	if small {
		a.launching()
		a.boot()
		return
	}

	// Top: compact Mitosis peer grid + quiet 1-line summary right under it.
	a.homeScopeBar()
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
	ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Margin(0, 0, 14)).Children(func() {
		needs := strings.HasPrefix(o.state.Summary, "needs")
		ink := pal.meta
		if needs {
			ink = rupture
		}
		dotColor := map[bool]style.Color{true: pal.fg, false: pal.rule}[o.state.Up]
		if needs {
			dotColor = rupture
		}
		dot(dotColor, 6, !o.state.Up || workingCount > 0, false)
		// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(cmp.Or(o.state.Summary, "starting Mitosis…")).Style(style.Grow(1), style.Basis(0), style.FontSize(12), style.TextColor(ink), style.SingleLine(true))
		if link("settings", keys(",")) {
			a.settings()
		}
	})

	// Middle: contextual folder scope pills + launching/boot status.
	a.homeFolders()
	a.launching()
	a.boot()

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

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.shouldRemindUpdate() || a.upd.updating || a.upd.needsDownload {
		ver := a.latestKnownVersion()
		ui.Row().Key("update-pill").Style(style.Width(style.Fill), style.Justify(style.Center), style.Padding(0, 0, 8)).Children(func() {
			// TODO(mygo 1.0): .Background(pal.recessed) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			pill := ui.Row().Style(style.Padding(4, 10), style.Gap(8), style.Radius(99), style.Background(pal.recessed), style.BorderWidth(1), style.BorderColor(pal.rule), style.Align(style.Center))
			pill.Children(func() {
				dot(pal.fg, 5, false, false)
				// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("Orb "+ver).Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(pal.fg))
				updLbl := "Update"
				if a.upd.updating {
					updLbl = "Updating…"
				} else if a.upd.needsDownload {
					updLbl = "Download"
				}
				// TODO(mygo 1.0): .Background(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				updBtn := hover(ui.Row().Key("upd-go").Style(style.Padding(1, 7), style.Radius(99), style.Background(pal.fg)), pal.fg.Alpha(0.85)).Children(func() {
					// TODO(mygo 1.0): .TextColor(pal.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(updLbl).Style(style.FontSize(11), style.FontWeight(style.Weight(medium)), style.TextColor(pal.bg))
				})
				if press(updBtn) && !a.upd.updating {
					if a.upd.needsDownload {
						openURL(cmp.Or(a.upd.releaseURL, githubReleasesURL))
						a.upd.needsDownload = false
					} else {
						a.runUpdate()
					}
				}
				dis := hover(ui.Row().Key("upd-dismiss").Style(style.Width(18), style.Height(18), style.Radius(99), style.Justify(style.Center), style.Align(style.Center)), pal.hover).Children(func() {
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("×").Style(style.FontSize(13), style.TextColor(pal.meta))
				})
				if press(dis.Tooltip("Remind me tomorrow")) {
					a.dismissUpdateReminder()
				}
			})
		})
	}
	if (len(openTabs) > 0 || len(recent) > 0) && o.state.Up {
		ui.Column().Style(style.Width(style.Fill), style.Margin(10, 0, 0)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Margin(0, 0, 6)).Children(func() {
				hudLabel(1, "threads", "").Style(style.Grow(1))
				if link("all threads", keys("K")) {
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
				// TODO(mygo 1.0): sessionRow no longer takes a context: give the key to the element it makes with .Key
				row := sessionRow(title, meta, state, t.Busy, t.Ask != nil, true, o.hue(t.Peer))
				row.ContextMenu(func(m *ui.Menu) {
					m.Item("Rename…").OnClick(func() {
						a.rename = &renaming{name: title, row: t.ID, apply: func(name string) { o.send("rename", "tab", t.ID, "name", name) }}
						a.bump()
					})
					m.Item("Close").OnClick(func() {
						a.close(t.ID)
						a.bump()
					})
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
				// TODO(mygo 1.0): sessionRow no longer takes a context: give the key to the element it makes with .Key
				row := sessionRow(e.Title, meta, ago(e.Modified), e.Live, e.Asks, false, o.hue(e.Machine))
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
func sessionRow(title, meta, age string, live, asks, current bool, hueN int) ui.Element {
	pal := p()
	e := hover(ui.Row().Style(style.AlignSelf(style.Stretch), style.Padding(9, 8), style.Margin(0, -8), style.Gap(10), style.Radius(soft)), pal.hover)
	return e.Children(func() {
		where(hueN, live, asks, pal.mute)
		w := 400
		if current || live {
			w = strong
		}
		ui.Text(title).Style(style.Grow(1), style.Basis(0), style.FontSize(15), style.FontWeight(style.Weight(w)), style.SingleLine(true)).Tooltip(title)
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
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			if live && !asks {
				dot(pal.fg, 5, true, false)
			}
			// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(strings.Join(nonEmpty(meta, state), " · ")).Style(style.FontSize(small), style.FontWeight(style.Weight(stateWeight)), style.TextColor(ink), style.SingleLine(true))
		})
	})
}

// launching is what starting Orb on a device is doing, on whichever screen started it.
func (a *app) launching() {
	text := a.o.state.Launching
	if text == "" {
		return
	}
	starting := strings.HasPrefix(text, "starting")
	ink := rupture
	if starting {
		ink = p().mute
	}
	ui.Row().Style(style.Width(style.Fill), style.Padding(8, 0, 8, 0), style.Gap(10)).Children(func() {
		dot(ink, 8, starting, false)
		ui.Text(text).Style(style.Grow(1), style.Basis(0), style.FontSize(small), style.TextColor(ink), style.MaxLines(3))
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
func (a *app) explorer() {
	o, pal := a.o, p()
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
		ui.Row().Style(style.Width(style.Fill), style.Padding(12, 12, 2, 8), style.Gap(2), style.Align(style.Center)).Children(func() {
			// Back to the machines it was chosen among.
			if press(hover(ui.Row().Style(style.Width(22), style.Height(22), style.Radius(soft), style.Justify(style.Center), style.Align(style.Center)), pal.hover).Children(func() {
				// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("‹").Style(style.FontSize(16), style.TextColor(pal.mute))
			}).Tooltip("Back")) {
				a.exploring = ""
				a.chooseWhere()
			}
			where(o.hue(peer), false, false, pal.fg)
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			label(m.Name).Style(style.TextColor(pal.meta), style.MarginStart(4), style.MarginEnd(8), style.MaxWidth(120)).Tooltip(m.Name)
			// Between the folders a / (none after the root, which is one); the last, where it is, in ink.
			cs := crumbs(d.Path)
			if len(cs) > 4 { // a deep path keeps where it starts and where it is
				cs = append(append(cs[:1:1], [2]string{"…", cs[len(cs)-3][1]}), cs[len(cs)-2:]...)
			}
			for i, cr := range cs {
				if i > 0 && cs[i-1][0] != "/" {
					// TODO(mygo 1.0): .TextColor(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("/").Key("/"+cr[1]).Style(style.FontSize(12), style.TextColor(pal.rule))
				}
				ink := pal.mute
				if i == len(cs)-1 {
					ink = pal.fg
				}
				if press(ui.Row().Key(cr[1]).Style(style.Padding(2, 4), style.Radius(5)).Children(func() {
					// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(cr[0]).Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(ink))
				})) {
					a.readDirs(peer, cr[1])
				}
			}
		})
		in := field(&a.path, "filter · or a path, ↩", false)
		in.Style(style.Margin(6, 10, 4), style.FontSize(small)).AutoFocus()
		in.OnChange(func() {
			a.dirPick = 0
			a.bump()
		})
		in.OnSubmit(func() {
			switch t := strings.TrimSpace(a.path); {
			case strings.HasPrefix(t, "/") || strings.HasPrefix(t, "~"):
				a.readDirs(peer, t)
			case len(shown) > 0:
				openEntry(shown[a.dirPick], "")
			}
			a.bump()
		})
		moveDir := func(delta int) {
			if len(shown) > 0 {
				a.dirPick = (a.dirPick + delta + len(shown)) % len(shown)
				a.bump()
			}
		}
		ui.Shortcut(0, ui.KeyDown, func() { moveDir(1) })
		ui.Shortcut(0, ui.KeyUp, func() { moveDir(-1) })
		ui.Shortcut(ui.Ctrl, ui.KeyN, func() { moveDir(1) })
		ui.Shortcut(ui.Ctrl, ui.KeyP, func() { moveDir(-1) })
		ui.Shortcut(ui.Alt, ui.KeyEnter, func() {
			if len(shown) > 0 {
				openEntry(shown[a.dirPick], "right")
				a.bump()
			}
		})
		ui.Shortcut(ui.Alt|ui.Shift, ui.KeyEnter, func() {
			if len(shown) > 0 {
				openEntry(shown[a.dirPick], "bottom")
				a.bump()
			}
		})
		if q == "" && d.Parent != "" && d.Parent != d.Path {
			ui.Shortcut(0, ui.KeyBackspace, func() { a.readDirs(peer, d.Parent); a.bump() })
		}
		ui.Shortcut(0, ui.KeyEscape, func() { a.exploring = ""; a.bump() })
		ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(340), style.Shrink(1), style.Padding(2, 10, 4)).Children(func() {
			if a.dirErr != "" {
				ui.Text(a.dirErr).Style(style.FontSize(12), style.TextColor(rupture), style.Padding(6, 4))
			}
			if d.Parent != "" && q == "" {
				onPress(dirRow("..", false), func() {
					a.readDirs(peer, d.Parent)
					a.bump()
				})
			}
			for i, x := range shown {
				i, x := i, x
				at := path.Join(d.Path, x.Name)
				labelName := x.Name
				if x.Dir {
					labelName += "/"
				}
				row := dirRow(labelName, x.Git)
				if i == a.dirPick {
					row.Style(style.Background(pal.raised))
				}
				row.OnHover(func(in bool) {
					if in {
						a.dirPick = i
						a.bump()
					}
				})
				if x.Dir {
					row.OnPointer(func(e ui.PointerEvent) {
						if e.Kind == ui.PointerPress && e.Clicks >= 2 {
							a.exploring = ""
							a.start(peer, at)
							a.bump()
						}
					})
				}
				onPress(row, func() {
					openEntry(x, clickSplit(row))
					a.bump()
				})
			}
			switch {
			case d.Path == "" && a.dirErr == "":
				empty("reading…").Style(style.Padding(0, 8, 0, 8))
			case d.Path != "" && len(shown) == 0 && q != "":
				empty("nothing here matches · ↩ opens a path").Style(style.Padding(0, 8, 0, 8))
			case d.Path != "" && len(d.Entries) == 0:
				empty("empty folder").Style(style.Padding(0, 8, 0, 8))
			}
			if q == "" && d.Parent != "" && tidy(d.Path) == "~" && len(m.Folders) > 0 {
				label("recent").Style(style.Padding(12, 0, 2), style.TextColor(pal.meta))
				for i, f := range m.Folders {
					if i == 5 {
						break
					}
					// TODO(mygo 1.0): dirRow no longer takes a context: give the key to the element it makes with .Key
					if press(dirRow(tidy(f.CWD), false)) {
						a.readDirs(peer, f.CWD)
					}
				}
			}
		})
		rule(pal.rule)
		ui.Row().Style(style.Width(style.Fill), style.Padding(8, 10, 10, 14), style.Gap(8), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("↩ open · ⌥↩ split right · ⌫ up").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(12), style.TextColor(pal.meta), style.SingleLine(true))
			if d.Path != "" && btn("use this folder", true, pal.fg, pal.bg) {
				a.exploring = ""
				a.start(peer, d.Path)
			}
		})
	}
	if !open {
		a.exploring = ""
		return
	}
	closeExplore := func() { a.exploring = "" }
	if len(a.stack) > 0 || a.active == nil {
		modal(&open, 440, body, closeExplore)
	} else {
		// Out of the prompt box, its left edge on the box's, clear of it.
		popover(&a.active.boxAt, &open, 440, true, body, closeExplore)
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
func dirRow(name string, git bool) ui.Element {
	pal := p()
	e := hover(ui.Row().Style(style.Width(style.Fill), style.Height(28), style.Padding(0, 8), style.Gap(10), style.Radius(soft), style.Align(style.Center)), pal.hover)
	return e.Children(func() {
		ui.Text(name).Style(style.Grow(1), style.Basis(0), style.FontSize(small), style.SingleLine(true))
		if git {
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			label("git").Style(style.TextColor(pal.meta))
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
func (a *app) boot() {
	c := ui.Current()
	o, pal := a.o, p()
	if o.state.Up {
		return
	}
	if wait := 300*time.Millisecond - time.Since(o.began); wait > 0 {
		c.After(wait, func() { a.bump() })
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
	ui.Column().Style(style.Width(style.Fill), style.Gap(4), style.Margin(10, 0, 0)).Children(func() {
		for _, l := range lines {
			ink := pal.mute
			if l.step == "error" {
				ink = rupture
			}
			ui.Row().Key(l.step).Style(style.Width(style.Fill), style.Gap(12), style.Enter(style.Y(4)), ui.Animate(&ui.Transition{Animation: opening, Pose: true})).Children(func() {
				label(l.step).Style(style.Width(64))
				// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(l.what).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(12), style.TextColor(ink), style.SingleLine(true))
			})
		}
	})
}

// homeScopeBar shows the compact Mitosis peer grid (+ pair device card). Clicking a peer aims
// Home's prompt box and narrows the threads list below.
func (a *app) homeScopeBar() {
	o, pal := a.o, p()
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
	ui.Column().Style(style.Width(style.Fill), style.Gap(6), style.Margin(0, 0, 10)).Children(func() {
		if len(visible) > 0 {
			// TODO(mygo 1.0): .Columns(map[bool]int{true: 2, false: 3}[a.narrow]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(style.Fill), style.Columns(style.Repeat(map[bool]int{true: 2, false: 3}[a.narrow], style.Fr(1))), style.Gap(8)).Children(func() {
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
					// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(pal.rule.Alpha(0.7)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					card := ui.Row().Key("peer:"+m.ID).Style(style.Width(style.Fill), style.Height(42), style.Padding(0, 10), style.Gap(7), style.Radius(6), style.Background(bg), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.7)), style.Align(style.Center))
					hover(card, pal.hover)
					card.ContextMenu(func(menu *ui.Menu) {
						if on {
							menu.Item("Clear filter").OnClick(func() {
								a.deviceFilter, a.folderFilter = "", ""
								a.aimHome("", "")
								a.bump()
							})
						} else {
							menu.Item("Target for new sessions").OnClick(func() {
								a.deviceFilter, a.folderFilter = m.ID, ""
								if m.Self {
									a.aimHome("", "")
								} else {
									a.aimHome(m.ID, "")
								}
								a.bump()
							})
						}
						if m.Launch {
							menu.Item("Browse folders…").OnClick(func() {
								a.exploring = m.ID
								a.bump()
							})
						}
						menu.Item("Providers & accounts…").OnClick(func() {
							a.push(screen{kind: "providers", peer: m.ID})
							a.bump()
						})
						menu.Item("Plugins…").OnClick(func() {
							a.push(screen{kind: "plugins", peer: m.ID})
							a.bump()
						})
						menu.Submenu("Change color", func(sub *ui.Menu) {
							sub.Item("Auto").Checked(m.Hue == 0).OnClick(func() {
								o.send("hue", "machine", m.ID, "hue", 0)
							})
							sub.Separator()
							for idx, cname := range hueNames {
								hueIdx := idx + 1
								title := strings.ToUpper(cname[:1]) + cname[1:]
								sub.Item(title).Checked(m.Hue == hueIdx).OnClick(func() {
									o.send("hue", "machine", m.ID, "hue", hueIdx)
								})
							}
						})
						menu.Separator()
						if !m.Self {
							menu.Item("Rename…").OnClick(func() {
								a.rename = &renaming{name: m.Name, apply: func(newName string) {
									o.send("rename", "machine", m.ID, "name", newName)
								}}
								a.bump()
							})
						}
						hideLabel := "Hide peer"
						if hidden {
							hideLabel = "Unhide peer"
						}
						menu.Item(hideLabel).OnClick(func() {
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
							a.bump()
						})
						if !m.Self {
							menu.Item("Forget device…").OnClick(func() {
								a.picker = &picker{
									title:   "Forget " + m.Name + "?",
									options: []string{"forget · revoke its access"},
									pick: func(string) {
										o.send("forget", "machine", m.ID)
									},
								}
								a.bump()
							})
						}
					})
					card.Children(func() {
						where(o.hue(m.ID), up && working > 0, !up && !m.Self, map[bool]style.Color{true: pal.fg, false: pal.mute}[on])
						// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(name).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(13), style.FontWeight(style.Weight(strong)), style.TextColor(pal.fg), style.SingleLine(true))
						if statusText != "" {
							statusInk, statusWeight := pal.meta, 400
							switch {
							case !up:
								statusInk = rupture
							case working > 0:
								statusInk, statusWeight = pal.fg, medium
							}
							// TODO(mygo 1.0): .TextColor(statusInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(statusText).Style(style.FontSize(11), style.FontWeight(style.Weight(statusWeight)), style.TextColor(statusInk), style.SingleLine(true))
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
				// TODO(mygo 1.0): .Border(pal.rule.Alpha(0.45)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				pairCard := ui.Row().Key("peer:pair").Style(style.Width(style.Fill), style.Height(42), style.Padding(0, 10), style.Radius(6), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.45)), style.Justify(style.Center), style.Align(style.Center))
				hover(pairCard, pal.hover)
				pairCard.Children(func() {
					// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("+ pair device").Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(pal.mute), style.SingleLine(true))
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
			ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
				toggleText := fmt.Sprintf("%d hidden · show", hiddenCount)
				if a.showHiddenPeers {
					toggleText = "hide hidden"
				}
				link := hover(ui.Row().Key("peers:hidden-toggle").Style(style.Padding(2, 6), style.Radius(4)), pal.hover)
				link.Children(func() {
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(toggleText).Style(style.FontSize(11), style.TextColor(pal.meta), style.SingleLine(true))
				})
				if press(link) {
					a.showHiddenPeers = !a.showHiddenPeers
				}
			})
		}
	})
}

// homeFolders shows inline recent folder scope pills for the selected or aimed peer.
func (a *app) homeFolders() {
	o, pal := a.o, p()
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
	ui.Column().Style(style.Width(style.Fill), style.Margin(0, 0, 10)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(5), style.Align(style.Center)).Children(func() {
			if len(folders) > 0 {
				allOn := a.folderFilter == ""
				allBtn := ui.Row().Key("dir:all").Style(style.Padding(3, 8), style.Radius(6))
				if allOn {
					allBtn.Style(style.Background(pal.recessed))
				} else {
					hover(allBtn, pal.hover)
				}
				allBtn.Children(func() {
					// TODO(mygo 1.0): .FontWeight(map[bool]int{true: medium, false: 400}[allOn]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontWeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .TextColor(map[bool]style.Color{true: pal.fg, false: pal.meta}[allOn]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("all").Style(style.FontSize(11.5), style.FontWeight(style.Weight(map[bool]int{true: medium, false: 400}[allOn])), style.TextColor(map[bool]style.Color{true: pal.fg, false: pal.meta}[allOn]), style.SingleLine(true))
				})
				if press(allBtn) {
					a.folderFilter = ""
					a.aimHome(map[bool]string{true: "", false: m.ID}[m.Self], "")
				}
			}
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, f := range folders {
				f := f
				on := a.folderFilter == f.CWD
				labelText := path.Base(f.CWD)
				if labelText == "." || labelText == "" {
					labelText = f.CWD
				}
				pill := ui.Row().Key("dir:"+f.CWD).Style(style.Padding(3, 8), style.Gap(5), style.Radius(6), style.Align(style.Center))
				if on {
					pill.Style(style.Background(pal.recessed))
				} else {
					hover(pill, pal.hover)
				}
				pill.Children(func() {
					// TODO(mygo 1.0): .FontWeight(map[bool]int{true: medium, false: 400}[on]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontWeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .TextColor(map[bool]style.Color{true: pal.fg, false: pal.mute}[on]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(labelText).Style(style.FontSize(11.5), style.FontWeight(style.Weight(map[bool]int{true: medium, false: 400}[on])), style.TextColor(map[bool]style.Color{true: pal.fg, false: pal.mute}[on]), style.SingleLine(true))
					if f.Threads > 0 {
						// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(fmt.Sprint(f.Threads)).Style(style.FontSize(10.5), style.TextColor(pal.meta), style.SingleLine(true))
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
				browse := hover(ui.Row().Key("dir:browse").Style(style.Padding(3, 8), style.Radius(6)), pal.hover)
				browse.Children(func() {
					ui.Text("browse ›").Style(style.FontSize(11.5), style.TextColor(pal.meta), style.SingleLine(true))
				})
				onPress(browse, func() {
					a.exploring = m.ID
					a.bump()
				})
			}
		})
	})
}
