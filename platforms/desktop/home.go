package main

import (
	"cmp"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// homeScreen starts a conversation: 新規, its route and the composer, centred.
func (a *app) homeScreen() { a.newScreen() }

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
	if !open {
		a.exploring = ""
		return
	}
	if a.dirOf != peer {
		a.readDirs(peer, "")
	}
	scroll := a.scrollFor("explorer")
	scroll.ScrollTo(0, 0)
	kb := newKBList(&a.dirPick, true)

	computeShown := func() (FSList, []FSEntry, string) {
		d := a.dirFiles
		q := strings.ToLower(strings.TrimSpace(a.path))
		var shown []FSEntry
		for _, x := range d.Entries {
			if q == "" || strings.Contains(strings.ToLower(x.Name), q) {
				shown = append(shown, x)
			}
		}
		return d, shown, q
	}
	openEntry := func(d FSList, e FSEntry, splitSide string) {
		at := path.Join(d.Path, e.Name)
		if e.Dir {
			a.readDirs(peer, at)
			a.bumpOverlayFilter()
			return
		}
		a.exploring = ""
		a.openFile(peer, at, splitSide)
		a.bump()
	}
	movePick := func(delta int) {
		_, shown, _ := computeShown()
		kb.move(delta, len(shown))
	}
	body := func() {
		ui.DynamicOn(func() string {
			_ = a.bothRev()
			_ = a.overlayRev()
			return a.dirFiles.Path
		}, func(string) {
			d := a.dirFiles
			ui.Row().Style(style.Width(style.Fill), style.Padding(12, 12, 2, 8), style.Gap(2), style.Align(style.Center)).Children(func() {
				backBtn := hover(ui.Row().Style(style.Width(22), style.Height(22), style.Radius(rowR), style.Justify(style.Center), style.Align(style.Center)), pal.hover).Children(func() {
					ui.Text("‹").Style(style.FontSize(16), style.TextColor(pal.mute))
				}).Tooltip("Back")
				onPress(backBtn, func() {
					a.exploring = ""
					a.chooseWhere()
					a.bump()
				})
				where(o.hue(peer), false, false, pal.fg)
				label(m.Name).Style(style.TextColor(pal.meta), style.MarginStart(4), style.MarginEnd(8), style.MaxWidth(120)).Tooltip(m.Name)
				cs := crumbs(d.Path)
				if len(cs) > 4 {
					cs = append(append(cs[:1:1], [2]string{"…", cs[len(cs)-3][1]}), cs[len(cs)-2:]...)
				}
				for i, cr := range cs {
					cr := cr
					if i > 0 && cs[i-1][0] != "/" {
						ui.Text("/").Key("/"+cr[1]).Style(style.FontSize(12), style.TextColor(pal.rule))
					}
					ink := pal.mute
					if i == len(cs)-1 {
						ink = pal.fg
					}
					crBtn := hover(ui.Row().Key(cr[1]).Style(style.Padding(2, 4), style.Radius(rowR)).Children(func() {
						ui.Text(cr[0]).Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(ink))
					}), pal.hover)
					onPress(crBtn, func() {
						a.readDirs(peer, cr[1])
						a.bumpOverlayFilter()
					})
				}
			})
		})
		in := field(&a.path, "filter · or a path, ↩", false)
		in.Style(style.Margin(6, 10, 4), style.FontSize(small)).AutoFocus()
		in.OnChange(func() {
			kb.lockPointer()
			kb.set(0)
			scroll.ScrollTo(0, 0)
			a.bumpOverlayFilter()
		})
		in.OnSubmit(func() {
			d, shown, _ := computeShown()
			switch t := strings.TrimSpace(a.path); {
			case strings.HasPrefix(t, "/") || strings.HasPrefix(t, "~"):
				a.readDirs(peer, t)
				a.bumpOverlayFilter()
			case len(shown) > 0:
				openEntry(d, shown[clampIndex(a.dirPick, len(shown))], "")
			}
		})
		ui.Shortcut(0, ui.KeyDown, func() { movePick(1) })
		ui.Shortcut(0, ui.KeyUp, func() { movePick(-1) })
		ui.Shortcut(ui.Ctrl, ui.KeyN, func() { movePick(1) })
		ui.Shortcut(ui.Ctrl, ui.KeyP, func() { movePick(-1) })
		ui.Shortcut(0, ui.KeyEnter, func() {
			d, shown, _ := computeShown()
			if len(shown) > 0 {
				openEntry(d, shown[clampIndex(a.dirPick, len(shown))], "")
			}
		})
		ui.Shortcut(ui.Alt, ui.KeyEnter, func() {
			d, shown, _ := computeShown()
			if len(shown) > 0 {
				openEntry(d, shown[clampIndex(a.dirPick, len(shown))], "right")
			}
		})
		ui.Shortcut(ui.Alt|ui.Shift, ui.KeyEnter, func() {
			d, shown, _ := computeShown()
			if len(shown) > 0 {
				openEntry(d, shown[clampIndex(a.dirPick, len(shown))], "bottom")
			}
		})
		ui.Shortcut(0, ui.KeyBackspace, func() {
			d, _, q := computeShown()
			if q == "" && d.Parent != "" && d.Parent != d.Path {
				a.readDirs(peer, d.Parent)
				a.bumpOverlayFilter()
			}
		})
		ui.Shortcut(0, ui.KeyEscape, func() { a.exploring = ""; a.bump() })
		ui.ScrollView().Key("explorer-scroll").TrackScroll(scroll).OnPointerMove(kb.onPointerMove).Style(style.Width(style.Fill), style.MaxHeight(340), style.Overflow(style.Scroll), style.Shrink(1), style.Padding(2, 10, 4)).Children(func() {
			type dirListKey struct {
				ovRev int
				path  string
				err   string
				n     int
				q     string
			}
			ui.DynamicOn(func() dirListKey {
				_ = a.bothRev()
				return dirListKey{
					ovRev: a.overlayRev(),
					path:  a.dirFiles.Path,
					err:   a.dirErr,
					n:     len(a.dirFiles.Entries),
					q:     strings.ToLower(strings.TrimSpace(a.path)),
				}
			}, func(dirListKey) {
				d, shown, q := computeShown()
				kb.resetRows()
				kb.clamp(len(shown))
				if a.dirErr != "" {
					ui.Text(a.dirErr).Style(style.FontSize(12), style.TextColor(p().ruptureInk), style.Padding(6, 4))
				}
				if d.Parent != "" && q == "" {
					onPress(dirRow("..", false), func() {
						a.readDirs(peer, d.Parent)
						a.bumpOverlayFilter()
					})
				}
				for i, x := range shown {
					i, x := i, x
					at := path.Join(d.Path, x.Name)
					labelName := x.Name
					if x.Dir {
						labelName += "/"
					}
					row := ui.Row().Key("d:"+labelName).Style(style.Width(style.Fill), style.Padding(6, 8), style.Radius(rowR), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Text(labelName).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.SingleLine(true))
						if x.Git {
							label("git").Style(style.TextColor(pal.meta))
						}
					})
					kb.bindRow(i, row, pal.raised)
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
						openEntry(d, x, clickSplit(row))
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
						f := f
						onPress(dirRow(tidy(f.CWD), false), func() {
							a.readDirs(peer, f.CWD)
							a.bumpOverlayFilter()
						})
					}
				}
			})
		})
		rule(pal.rule)
		ui.DynamicOn(func() string {
			_ = a.bothRev()
			_ = a.overlayRev()
			return a.dirFiles.Path
		}, func(curPath string) {
			ui.Row().Style(style.Width(style.Fill), style.Padding(8, 10, 10, 14), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text("↩ open · ⌥↩ split right · ⌫ up").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(12), style.TextColor(pal.meta), style.SingleLine(true))
				if curPath != "" {
					useBtn := ui.Row().Style(style.Padding(5, 10), style.Radius(rowR), style.Align(style.Center), style.Background(pal.fg), style.Cursor(style.CursorPointer)).Children(func() {
						ui.Text("use this folder").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.bg), style.SingleLine(true))
					})
					onPress(useBtn, func() {
						a.exploring = ""
						a.start(peer, curPath)
						a.bump()
					})
				}
			})
		})
	}
	closeExplore := func() { a.exploring = "" }
	if len(a.stack) > 0 || a.active == nil {
		a.modal(&open, 440, body, closeExplore)
	} else {
		a.popover(&a.active.boxAt, &open, 440, true, body, closeExplore)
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
	e := hover(ui.Row().Style(style.Width(style.Fill), style.Height(28), style.Padding(0, 8), style.Gap(10), style.Radius(rowR), style.Align(style.Center)), pal.hover)
	return e.Children(func() {
		ui.Text(name).Style(style.Grow(1), style.Basis(0), style.FontSize(small), style.SingleLine(true))
		if git {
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
				ui.Text(l.what).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(12), style.TextColor(ink), style.SingleLine(true))
			})
		}
	})
}

func (a *app) peerMenu(menu *ui.Menu, m Machine) {
	o := a.o
	hidden := a.hiddenPeers[m.ID]
	if a.target[0] == m.ID {
		menu.Item("Clear filter").OnClick(func() { a.aimHome("", ""); a.bump() })
	} else {
		menu.Item("Target for new sessions").OnClick(func() { a.aimHome(m.ID, ""); a.bump() })
	}
	menu.Item("Refresh conversations").OnClick(func() { o.send("threads.sync", "machine", m.ID) })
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
			if len(a.hiddenPeers) == 0 {
				a.showHiddenPeers = false
			}
		} else {
			a.hiddenPeers[m.ID] = true
			if a.target[0] == m.ID {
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
}

func (a *app) pairDevice() {
	a.picker = &picker{title: "pair device", options: []string{"invite a device · QR & command", "join a device · paste code"}, pick: func(s string) {
		if strings.HasPrefix(s, "invite") {
			a.push(screen{kind: "invite"})
		} else {
			a.push(screen{kind: "join"})
		}
	}}
	a.bump()
}

// Pairing is optional. Only a provider is needed for the first message.
func (a *app) homeOnboarding() {
	o, pal := a.o, p()
	c := ui.Current()
	type welcome struct {
		peer         string
		paired, tall bool
	}
	ui.DynamicOn(func() welcome {
		_ = a.bothRev()
		if a.onboardDismissed || !o.state.Up {
			return welcome{}
		}
		peer := cmp.Or(a.target[0], o.state.Self)
		def := a.defaults[peer]
		if peer == o.state.Self && a.fresh != nil {
			def = a.fresh
		}
		if def == nil || len(def.Models) > 0 {
			return welcome{}
		}
		for _, t := range o.state.Tabs {
			if len(t.Models) > 0 {
				return welcome{}
			}
		}
		hasPaired := false
		for _, m := range o.home.Machines {
			if !m.Self && m.Connected {
				hasPaired = true
				break
			}
		}

		return welcome{peer, hasPaired, c.Size().Get().Height >= 620}
	}, func(w welcome) {
		peer, hasPaired := w.peer, w.paired
		if peer == "" {
			return
		}
		ui.Row().Key("home-onboard").Style(style.Width(style.Fill), style.Justify(style.Center), style.Padding(22, 0, 14)).Children(func() {
			ui.Column().Style(
				style.Width(style.Fill),
				style.MaxWidth(580),
				style.Padding(20, 22),
				style.Gap(12),
			).Children(func() {
				if w.tall {
					ui.Image(fieldArt).Style(style.Width(style.Fill), style.Height(116), style.Margin(0, 0, 12))
				}
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
					ui.Text("Welcome to Orb").Style(style.Grow(1), style.FontSize(20), style.FontWeight(style.Weight(strong)), style.TextColor(pal.fg))
					dis := hover(ui.Row().Key("ob-dismiss").Style(style.Width(24), style.Height(24), style.Radius(rowR), style.Justify(style.Center), style.Align(style.Center)), pal.hover).Children(func() {
						ui.Text("×").Style(style.FontSize(15), style.TextColor(pal.meta))
					})
					onPress(dis, func() {
						a.onboardDismissed = true
						a.bump()
					})
				})
				hint := "Choose a provider to send your first message."
				if !hasPaired {
					hint += " You can pair another device later."
				}
				ui.Text(hint).Style(style.FontSize(small), style.TextColor(pal.mute))

				// Direct quick-connect actions
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
					primary := ui.Row().Key("ob-providers").Style(style.Padding(6, 12), style.Radius(rowR), style.Background(pal.fg), style.Cursor(style.CursorPointer)).Children(func() {
						ui.Text("Connect a provider").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(pal.bg), style.SingleLine(true))
					})
					onPress(primary, func() {
						reread()
						a.stack = []screen{{kind: "providers", peer: peer}}
						a.bump()
					})
					for _, qp := range []struct{ id, name string }{
						{"anthropic", "Anthropic"},
						{"openai-codex", "OpenAI"},
						{"mistral", "Mistral"},
						{"google", "Google"},
					} {
						qp := qp
						chip := hover(ui.Row().Key("ob-"+qp.id).Style(style.Padding(6, 10), style.Radius(rowR), style.Background(pal.bg)), pal.hover).Children(func() {
							ui.Text(qp.name).Style(style.FontSize(small), style.TextColor(pal.fg), style.SingleLine(true))
						})
						onPress(chip, func() {
							reread()
							a.stack = []screen{{kind: "providers", peer: peer}, {kind: "vendor", peer: peer, arg: qp.id}}
							a.bump()
						})
					}
					pairBtn := hover(ui.Row().Key("ob-pair").Style(style.Padding(6, 10), style.Radius(rowR)), pal.hover).Children(func() {
						ui.Text("Pair a device ›").Style(style.FontSize(small), style.TextColor(pal.mute), style.SingleLine(true))
					})
					onPress(pairBtn, func() {
						reread()
						a.stack = []screen{{kind: "mitosis"}}
						a.bump()
					})
				})
			})
		})
	})
}
