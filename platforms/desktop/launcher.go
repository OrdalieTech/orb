package main

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

// launcherState holds the state of the ⌘T centered new-tab launcher.
type launcherState struct {
	open       bool
	query      string
	pick       int
	browsePeer string // "" = top-level launcher; "mitosis" or peer ID = inline file browser
	browsePath string
	browseList FSList
	browseErr  string
	loading    bool
}

type launcherItem struct {
	section string
	title   string
	meta    string
	hue     int
	shared  bool
	isDir   bool
	score   int
	open    func(splitSide string)
}

func (a *app) openLauncher() {
	a.launcher = launcherState{open: true}
}

func (a *app) launcherBrowse(peer, dir string) {
	a.launcher.browsePeer = peer
	a.launcher.browsePath = dir
	a.launcher.query = ""
	a.launcher.pick = 0
	a.launcher.browseErr = ""
	a.launcher.loading = true
	then(a.o, func(r FSList, err error) {
		if a.launcher.browsePeer != peer {
			return
		}
		a.launcher.loading = false
		if err != nil {
			a.launcher.browseErr = err.Error()
			return
		}
		a.launcher.browseList = r
		a.launcher.browsePath = r.Path
	}, "fs.list", "machine", peer, "path", dir)
}

func (a *app) launcherMove(delta, count int) {
	if count <= 0 {
		a.launcher.pick = 0
		return
	}
	a.launcher.pick = (a.launcher.pick + delta + count) % count
}

func (a *app) launcherTopItems() []launcherItem {
	o := a.o
	q := strings.TrimSpace(a.launcher.query)
	match := func(fields ...string) (int, bool) {
		if q == "" {
			return 0, true
		}
		return fuzzyTextScore(strings.Join(fields, " "), q)
	}
	var items []launcherItem
	add := func(it launcherItem, fields ...string) {
		if sc, ok := match(fields...); ok {
			it.score = sc
			items = append(items, it)
		}
	}

	// 1. New conversation (this computer + connected peers)
	if len(o.home.Machines) == 0 {
		add(launcherItem{
			section: "New conversation",
			title:   "New conversation on " + device,
			meta:    "local",
			hue:     o.hue(o.state.Self),
			open: func(split string) {
				if split != "" {
					a.split(a.active, split, &tile{})
				}
				a.start(o.state.Self, "")
			},
		}, "new conversation session local", device)
	} else {
		for _, m := range o.home.Machines {
			m := m
			if !m.Launch && !m.Self {
				continue
			}
			label := m.Name
			if m.Self {
				label = device
			}
			add(launcherItem{
				section: "New conversation",
				title:   "New conversation on " + label,
				meta:    map[bool]string{true: "this computer", false: "peer"}[m.Self],
				hue:     o.hue(m.ID),
				open: func(split string) {
					if split != "" {
						a.split(a.active, split, &tile{})
					}
					a.start(m.ID, "")
				},
			}, "new conversation session", label, m.Name)
		}
	}

	// 2. Shared files (Mitosis)
	add(launcherItem{
		section: "Shared files (Mitosis)",
		title:   "Browse shared files (Mitosis)",
		meta:    "synced across peers",
		hue:     -1,
		shared:  true,
		open: func(string) {
			a.launcherBrowse("mitosis", "")
		},
	}, "shared files mitosis sync notes skills")

	// 3. Open file… (this computer + paired peers)
	if len(o.home.Machines) == 0 {
		add(launcherItem{
			section: "Open file…",
			title:   "Open file on " + device,
			meta:    "browse",
			hue:     o.hue(o.state.Self),
			open: func(string) {
				a.launcherBrowse(o.state.Self, "")
			},
		}, "open file browse", device)
	} else {
		for _, m := range o.home.Machines {
			m := m
			if !m.Connected && !m.Self {
				continue
			}
			label := m.Name
			if m.Self {
				label = device
			}
			add(launcherItem{
				section: "Open file…",
				title:   "Open file on " + label,
				meta:    "browse",
				hue:     o.hue(m.ID),
				open: func(string) {
					a.launcherBrowse(m.ID, "")
				},
			}, "open file browse", label, m.Name)
		}
	}

	// 4. New terminal (this computer + paired peers)
	if len(o.home.Machines) == 0 {
		add(launcherItem{
			section: "New terminal",
			title:   "New terminal on " + device,
			meta:    "shell",
			hue:     o.hue(o.state.Self),
			open: func(split string) {
				a.openTerm(o.state.Self, "", split)
			},
		}, "new terminal shell", device)
	} else {
		for _, m := range o.home.Machines {
			m := m
			if !m.Connected && !m.Self {
				continue
			}
			label := m.Name
			if m.Self {
				label = device
			}
			add(launcherItem{
				section: "New terminal",
				title:   "New terminal on " + label,
				meta:    "shell",
				hue:     o.hue(m.ID),
				open: func(split string) {
					a.openTerm(m.ID, "", split)
				},
			}, "new terminal shell", label, m.Name)
		}
	}

	// 5. Recent files
	for _, rf := range a.recentFiles {
		rf := rf
		hue := o.hue(rf.Machine)
		if rf.Machine == "mitosis" {
			hue = -1
		}
		add(launcherItem{
			section: "Recent files",
			title:   path.Base(rf.Path),
			meta:    a.machineLabel(rf.Machine) + " · " + tidy(rf.Path),
			hue:     hue,
			shared:  rf.Machine == "mitosis",
			open: func(split string) {
				a.openFile(rf.Machine, rf.Path, split)
			},
		}, rf.Path, path.Base(rf.Path), a.machineLabel(rf.Machine), "recent file")
	}

	// 6. Open & recent conversations
	for _, t := range o.state.Tabs {
		t := t
		add(launcherItem{
			section: "Conversations",
			title:   cmp.Or(t.Title, "new session"),
			meta:    strings.Join(nonEmpty("open", map[bool]string{true: t.Where}[t.Remote]), " · "),
			hue:     o.hue(t.Peer),
			open: func(split string) {
				if split != "" {
					a.place(a.active, split, t.ID, false)
				} else {
					a.show(t.ID)
				}
			},
		}, t.Title, t.Where, t.CWD, "open conversation")
	}
	for i, e := range o.home.Entries {
		if i >= 12 && q == "" {
			break
		}
		if e.Open {
			continue
		}
		e := e
		meta := ago(e.Modified)
		if m := o.machine(e.Machine); m != nil && !m.Self {
			meta = m.Name + " · " + meta
		}
		add(launcherItem{
			section: "Conversations",
			title:   e.Title,
			meta:    meta,
			hue:     o.hue(e.Machine),
			open: func(split string) {
				if split != "" {
					a.dropped(a.active, split, carried{key: e.Key})
				} else {
					a.open(e.Key)
				}
			},
		}, e.Title, e.CWD, meta)
	}

	if q != "" {
		slices.SortStableFunc(items, func(x, y launcherItem) int { return y.score - x.score })
		if len(items) > 50 {
			items = items[:50]
		}
	}
	return items
}

func (a *app) launcherBrowseItems() []launcherItem {
	peer := a.launcher.browsePeer
	dir := a.launcher.browseList.Path
	q := strings.TrimSpace(a.launcher.query)
	var items []launcherItem
	hue := a.o.hue(peer)
	if peer == "mitosis" {
		hue = -1
	}

	// Offer creating a new shared file when browsing Mitosis and typing a filename.
	if peer == "mitosis" && q != "" && !strings.HasSuffix(q, "/") {
		targetPath := q
		if dir != "" {
			targetPath = strings.TrimPrefix(path.Join(dir, q), "/")
		}
		exists := slices.ContainsFunc(a.launcher.browseList.Entries, func(e FSEntry) bool {
			return !e.Dir && e.Name == q
		})
		if !exists {
			tp := targetPath
			items = append(items, launcherItem{
				title:  "Create shared file: " + tp,
				meta:   "Mitosis shared",
				hue:    -1,
				shared: true,
				open: func(split string) {
					then(a.o, func(_ FSWrite, err error) {
						if err != nil {
							a.say("Create failed: " + err.Error())
							return
						}
						a.openFile("mitosis", tp, split)
					}, "fs.write", "machine", "mitosis", "path", tp, "content", "", "binary", false)
				},
			})
		}
	}

	for _, e := range a.launcher.browseList.Entries {
		e := e
		if q != "" {
			if _, ok := fuzzyTextScore(e.Name, q); !ok {
				continue
			}
		}
		full := path.Join(dir, e.Name)
		if peer == "mitosis" {
			full = strings.TrimPrefix(full, "/")
		}
		meta := ""
		if e.Dir {
			if e.Git {
				meta = "git · dir"
			} else {
				meta = "dir"
			}
		} else if e.Size > 0 {
			meta = formatBytes(e.Size)
		}
		items = append(items, launcherItem{
			title:  e.Name,
			meta:   meta,
			hue:    hue,
			shared: peer == "mitosis",
			isDir:  e.Dir,
			open: func(split string) {
				if e.Dir {
					a.launcherBrowse(peer, full)
					return
				}
				a.launcher.open = false
				a.openFile(peer, full, split)
			},
		})
	}
	return items
}

func (a *app) launcherSheet(c *ui.Context) {
	pal := p(c)
	open := true
	browsing := a.launcher.browsePeer != ""

	var items []launcherItem
	if browsing {
		items = a.launcherBrowseItems()
	} else {
		items = a.launcherTopItems()
	}
	a.launcher.pick = min(max(a.launcher.pick, 0), max(len(items)-1, 0))

	choose := func(splitSide string) {
		if a.launcher.pick < len(items) {
			it := items[a.launcher.pick]
			if !it.isDir && !(it.open == nil) && !browsing && it.section != "Shared files (Mitosis)" && it.section != "Open file…" {
				a.launcher.open = false
			}
			it.open(splitSide)
		}
	}

	modal(c, &open, 600, func() {
		if browsing {
			ui.Row(c).FillWidth().Padding(10, 14, 2).Gap(8).AlignItems(ui.Center).Children(func() {
				backBtn := hover(ui.Row(c.Key("l-back")).Padding(2, 7).Radius(5).Border(1, pal.rule), pal.hover).Children(func() {
					ui.Text(c, "‹ Back").FontSize(12).TextColor(pal.mute)
				})
				if press(backBtn) {
					a.launcher.browsePeer = ""
					a.launcher.query = ""
					a.launcher.pick = 0
				}
				if a.launcher.browsePeer == "mitosis" {
					ui.Text(c, "◈ Mitosis shared").FontSize(12).FontWeight(strong).TextColor(pal.fg)
				} else {
					where(c, a.o.hue(a.launcher.browsePeer), a.launcher.loading, false, pal.fg)
					ui.Text(c, a.machineLabel(a.launcher.browsePeer)).FontSize(12).FontWeight(strong).TextColor(pal.fg)
				}
				ui.Text(c, cmp.Or(tidy(a.launcher.browsePath), "/")).Grow(1).Basis(0).MinWidth(0).FontSize(12).TextColor(pal.meta).SingleLine()
			})
		}

		placeholder := "New tab: conversation, shared file, open file, terminal…"
		if browsing {
			if a.launcher.browsePeer == "mitosis" {
				placeholder = "Filter or type a new shared file path (e.g. notes/todo.md)…"
			} else {
				placeholder = "Filter files and folders…"
			}
		}
		in := field(c, &a.launcher.query, placeholder, false).Margin(10, 12, 6).AutoFocus()
		if in.Changed() {
			a.launcher.pick = 0
		}
		if in.Submitted() {
			choose("")
		}

		c.OnShortcut(0, ui.KeyDown, func() { a.launcherMove(1, len(items)) })
		c.OnShortcut(0, ui.KeyUp, func() { a.launcherMove(-1, len(items)) })
		c.OnShortcut(ui.Ctrl, ui.KeyN, func() { a.launcherMove(1, len(items)) })
		c.OnShortcut(ui.Ctrl, ui.KeyP, func() { a.launcherMove(-1, len(items)) })
		c.OnShortcut(ui.Alt, ui.KeyEnter, func() { choose("right") })
		c.OnShortcut(ui.Alt|ui.Shift, ui.KeyEnter, func() { choose("bottom") })
		if browsing && a.launcher.query == "" {
			c.OnShortcut(0, ui.KeyBackspace, func() {
				if a.launcher.browseList.Parent != "" && a.launcher.browseList.Parent != a.launcher.browsePath {
					a.launcherBrowse(a.launcher.browsePeer, a.launcher.browseList.Parent)
				} else if a.launcher.browsePath != "" {
					a.launcherBrowse(a.launcher.browsePeer, "")
				} else {
					a.launcher.browsePeer = ""
					a.launcher.pick = 0
				}
			})
		}

		ui.Scroll(c).FillWidth().MaxHeight(420).Shrink(1).Padding(0, 6, 8).Children(func() {
			if browsing && a.launcher.browseErr != "" {
				ui.Text(c, a.launcher.browseErr).Padding(12, 10).FontSize(12).TextColor(rupture)
			}
			if len(items) == 0 && !a.launcher.loading {
				ui.Text(c, "Nothing matches").Padding(12, 10).FontSize(12).TextColor(pal.meta)
			}
			lastSection := ""
			for i, it := range items {
				if !browsing && it.section != "" && it.section != lastSection && strings.TrimSpace(a.launcher.query) == "" {
					lastSection = it.section
					label(c, it.section).Padding(8, 10, 2)
				}
				row := ui.Row(c.Key(fmt.Sprint(i))).FillWidth().Padding(7, 10).Gap(10).Radius(8).AlignItems(ui.Center).Children(func() {
					switch {
					case it.shared:
						ui.Text(c, "◈").FontSize(11).TextColor(pal.meta)
					case it.hue >= 0:
						where(c, it.hue, false, false, pal.mute)
					default:
						ui.Box(c).Size(6, 6)
					}
					title := it.title
					if it.isDir {
						title += "/"
					}
					ui.Text(c, title).Grow(1).Basis(0).FontSize(small).TextColor(pal.fg).SingleLine()
					if it.meta != "" {
						ui.Text(c, it.meta).FontSize(12).TextColor(pal.meta).SingleLine()
					}
				})
				if i == a.launcher.pick {
					row.Background(pal.raised)
				}
				if row.Hovered() {
					a.launcher.pick = i
				}
				if press(row) {
					a.launcher.pick = i
					choose(clickSplit(row))
				}
			}
		})

		ui.Row(c).FillWidth().Padding(6, 16, 10).AlignItems(ui.Center).Gap(8).Children(func() {
			hint := "↩ open · ⌥↩ split right · ⌥⇧↩ split down · esc close"
			if browsing {
				hint = "↩ open · ⌥↩ split right · ⌫ up · esc close"
			}
			ui.Text(c, hint).Grow(1).FontSize(labelSize + 1).TextColor(pal.meta).SingleLine()
		})
	})

	if !open {
		a.launcher.open = false
	}
}
