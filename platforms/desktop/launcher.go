package main

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// launcherState holds the state of the ⌘T centered new-tab launcher.
type launcherState struct {
	open          bool
	query         string
	pick          int
	pointerLocked bool
	lastPtrX      float32
	lastPtrY      float32
	browsePeer    string // "" = top-level launcher; "mitosis" or peer ID = inline file browser
	browsePath    string
	browseList    FSList
	browseErr     string
	loading       bool

	// Live debounced fs.find results
	findQuery        string
	findPending      string
	findAt           time.Time
	findShared       []FSFindMatch
	findLocal        []FSFindMatch
	findLocalMachine string
	findLocalRoot    string

	// Live path-prefix completion via fs.list
	pathDir  string
	pathPeer string
	pathList FSList
}

type launcherItem struct {
	section      string
	title        string
	meta         string
	icon         *ui.SVG
	hue          int
	shared       bool
	isDir        bool
	completePath string // if non-empty, Tab autocompletes query to this path
	score        int
	open         func(splitSide string)
}

func (a *app) openLauncher() {
	a.launcher = launcherState{
		open:          true,
		pointerLocked: true,
	}
}

func (a *app) launcherBrowse(peer, dir string) {
	a.launcher.browsePeer = peer
	a.launcher.browsePath = dir
	a.launcher.query = ""
	a.launcher.pick = 0
	a.launcher.pointerLocked = true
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
	a.launcher.pointerLocked = true
	if count <= 0 {
		a.launcher.pick = 0
		return
	}
	a.launcher.pick = (a.launcher.pick + delta + count) % count
}

func (a *app) launcherActiveTarget() (machine, root string) {
	if t := a.o.tab(a.tab); t != nil {
		return cmp.Or(t.Peer, a.o.state.Self), t.CWD
	}
	return cmp.Or(a.target[0], a.o.state.Self), a.target[1]
}

// isPathQuery reports whether q looks like a filesystem path prefix for live path completion.
func isPathQuery(q string) bool {
	return strings.HasPrefix(q, "~/") || strings.HasPrefix(q, "/") || strings.HasPrefix(q, "./") || strings.Contains(q, "/")
}

// splitPathQuery splits a typed path prefix into its parent directory and base filter.
func splitPathQuery(q string) (dir, base string) {
	if strings.HasSuffix(q, "/") {
		return strings.TrimSuffix(q, "/"), ""
	}
	idx := strings.LastIndexByte(q, '/')
	if idx < 0 {
		return "", q
	}
	if idx == 0 {
		return "/", q[1:]
	}
	return q[:idx], q[idx+1:]
}

// launcherTabComplete returns the autocompleted query string when Tab is pressed on an item.
func launcherTabComplete(it launcherItem) (string, bool) {
	if it.completePath == "" {
		return "", false
	}
	next := it.completePath
	if it.isDir && !strings.HasSuffix(next, "/") {
		next += "/"
	}
	return next, true
}

func (a *app) scheduleLauncherFind() {
	if a.launcher.browsePeer != "" {
		return
	}
	q := strings.TrimSpace(a.launcher.query)
	if q == "" {
		a.launcher.findQuery = ""
		a.launcher.findPending = ""
		a.launcher.findShared = nil
		a.launcher.findLocal = nil
		a.launcher.pathDir = ""
		a.launcher.pathList = FSList{}
		return
	}
	machine, root := a.launcherActiveTarget()
	if isPathQuery(q) {
		dir, _ := splitPathQuery(q)
		reqDir := dir
		if reqDir == "" {
			reqDir = root
		} else if !strings.HasPrefix(reqDir, "/") && !strings.HasPrefix(reqDir, "~") && root != "" {
			reqDir = path.Join(root, reqDir)
		}
		if reqDir != a.launcher.pathDir || machine != a.launcher.pathPeer {
			a.launcher.pathDir = reqDir
			a.launcher.pathPeer = machine
			then(a.o, func(r FSList, err error) {
				if a.launcher.pathDir != reqDir || a.launcher.pathPeer != machine {
					return
				}
				if err != nil {
					a.launcher.pathList = FSList{}
					return
				}
				a.launcher.pathList = r
			}, "fs.list", "machine", machine, "path", reqDir)
		}
	}

	a.scheduleFindForQuery(q)
}

// scheduleFindForQuery debounces (~100ms) and dispatches fs.find on both "mitosis" and the active machine.
func (a *app) scheduleFindForQuery(q string) {
	c := ui.Current()
	if q == "" || q == a.launcher.findQuery {
		return
	}
	now := time.Now()
	if q != a.launcher.findPending {
		a.launcher.findPending = q
		a.launcher.findAt = now.Add(100 * time.Millisecond)
		c.After(100*time.Millisecond, func() { a.bump() })
		return
	}
	if now.Before(a.launcher.findAt) {
		c.After(time.Until(a.launcher.findAt), func() { a.bump() })
		return
	}
	machine, root := a.launcherActiveTarget()
	a.launcher.findQuery = q
	a.launcher.findLocalMachine = machine
	a.launcher.findLocalRoot = root

	then(a.o, func(r FSFindResult, err error) {
		if a.launcher.findQuery != q {
			return
		}
		if err != nil {
			a.launcher.findShared = nil
			return
		}
		a.launcher.findShared = r.Matches
	}, "fs.find", "machine", "mitosis", "path", "", "query", q, "limit", 40)

	then(a.o, func(r FSFindResult, err error) {
		if a.launcher.findQuery != q {
			return
		}
		if err != nil {
			a.launcher.findLocal = nil
			return
		}
		a.launcher.findLocal = r.Matches
		if r.Root != "" {
			a.launcher.findLocalRoot = r.Root
		}
	}, "fs.find", "machine", machine, "path", root, "query", q, "limit", 40)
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

	// 0. Live path-prefix suggestions when typing a path (~/, /, ./, or dir/)
	if q != "" && isPathQuery(q) && len(a.launcher.pathList.Entries) > 0 {
		dirPrefix, base := splitPathQuery(q)
		peer := a.launcher.pathPeer
		for _, e := range a.launcher.pathList.Entries {
			e := e
			sc := 100
			if base != "" {
				var ok bool
				sc, ok = fuzzyTextScore(e.Name, base)
				if !ok {
					continue
				}
			}
			full := path.Join(a.launcher.pathList.Path, e.Name)
			comp := e.Name
			if dirPrefix != "" {
				if dirPrefix == "/" {
					comp = "/" + e.Name
				} else {
					comp = dirPrefix + "/" + e.Name
				}
			}
			meta := a.machineLabel(peer)
			if e.Dir {
				meta += " · dir"
			} else if e.Size > 0 {
				meta += " · " + formatBytes(e.Size)
			}
			items = append(items, launcherItem{
				section:      "Path",
				title:        e.Name,
				meta:         meta,
				icon:         fileKindIcon(e.Name, e.Dir),
				hue:          o.hue(peer),
				isDir:        e.Dir,
				completePath: comp,
				score:        sc + 200,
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
	}

	// 0b. Live fs.find matches from Mitosis shared pack & active machine
	if q != "" {
		for _, m := range a.launcher.findShared {
			m := m
			sc, ok := fuzzyTextScore(cmp.Or(m.Rel, m.Name), q)
			if !ok {
				sc = 10
			}
			items = append(items, launcherItem{
				section:      "Shared files",
				title:        m.Name,
				meta:         "Mitosis · " + cmp.Or(m.Rel, m.Path),
				icon:         icShared,
				hue:          -1,
				shared:       true,
				isDir:        m.Dir,
				completePath: cmp.Or(m.Rel, m.Path),
				score:        sc + 50,
				open: func(split string) {
					if m.Dir {
						a.launcherBrowse("mitosis", m.Path)
						return
					}
					a.launcher.open = false
					a.openFile("mitosis", m.Path, split)
				},
			})
		}
		peer := a.launcher.findLocalMachine
		for _, m := range a.launcher.findLocal {
			m := m
			sc, ok := fuzzyTextScore(cmp.Or(m.Rel, m.Name), q)
			if !ok {
				sc = 10
			}
			items = append(items, launcherItem{
				section:      "Files",
				title:        m.Name,
				meta:         a.machineLabel(peer) + " · " + tidy(cmp.Or(m.Rel, m.Path)),
				icon:         fileKindIcon(m.Name, m.Dir),
				hue:          o.hue(peer),
				isDir:        m.Dir,
				completePath: tidy(m.Path),
				score:        sc + 40,
				open: func(split string) {
					if m.Dir {
						a.launcherBrowse(peer, m.Path)
						return
					}
					a.launcher.open = false
					a.openFile(peer, m.Path, split)
				},
			})
		}
	}

	// 1. New conversation (this computer + connected peers)
	if len(o.home.Machines) == 0 {
		add(launcherItem{
			section: "New conversation",
			title:   "New conversation on " + device,
			meta:    "local",
			icon:    icChat,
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
			lbl := m.Name
			if m.Self {
				lbl = device
			}
			add(launcherItem{
				section: "New conversation",
				title:   "New conversation on " + lbl,
				meta:    map[bool]string{true: "this computer", false: "peer"}[m.Self],
				icon:    icChat,
				hue:     o.hue(m.ID),
				open: func(split string) {
					if split != "" {
						a.split(a.active, split, &tile{})
					}
					a.start(m.ID, "")
				},
			}, "new conversation session", lbl, m.Name)
		}
	}

	// 2. Shared files (Mitosis)
	add(launcherItem{
		section: "Shared files (Mitosis)",
		title:   "Browse shared files (Mitosis)",
		meta:    "synced across peers",
		icon:    icShared,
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
			icon:    icFolder,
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
			lbl := m.Name
			if m.Self {
				lbl = device
			}
			add(launcherItem{
				section: "Open file…",
				title:   "Open file on " + lbl,
				meta:    "browse",
				icon:    icFolder,
				hue:     o.hue(m.ID),
				open: func(string) {
					a.launcherBrowse(m.ID, "")
				},
			}, "open file browse", lbl, m.Name)
		}
	}

	// 4. New terminal (this computer + paired peers)
	if len(o.home.Machines) == 0 {
		add(launcherItem{
			section: "New terminal",
			title:   "New terminal on " + device,
			meta:    "shell",
			icon:    icTerminal,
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
			lbl := m.Name
			if m.Self {
				lbl = device
			}
			add(launcherItem{
				section: "New terminal",
				title:   "New terminal on " + lbl,
				meta:    "shell",
				icon:    icTerminal,
				hue:     o.hue(m.ID),
				open: func(split string) {
					a.openTerm(m.ID, "", split)
				},
			}, "new terminal shell", lbl, m.Name)
		}
	}

	// 5. Recent files
	for _, rf := range a.recentFiles {
		rf := rf
		hue := o.hue(rf.Machine)
		ic := fileKindIcon(rf.Path, false)
		if rf.Machine == "mitosis" {
			hue = -1
			ic = icShared
		}
		add(launcherItem{
			section: "Recent files",
			title:   path.Base(rf.Path),
			meta:    a.machineLabel(rf.Machine) + " · " + tidy(rf.Path),
			icon:    ic,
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
			icon:    icChat,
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
			icon:    icChat,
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
				icon:   icPlus,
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
			title:        e.Name,
			meta:         meta,
			icon:         fileKindIcon(e.Name, e.Dir),
			hue:          hue,
			shared:       peer == "mitosis",
			isDir:        e.Dir,
			completePath: e.Name,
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

func (a *app) launcherSheet() {
	pal := p()
	open := true
	browsing := a.launcher.browsePeer != ""

	a.scheduleLauncherFind()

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
			if !it.isDir && it.open != nil && !browsing && it.section != "Shared files (Mitosis)" && it.section != "Open file…" {
				a.launcher.open = false
			}
			it.open(splitSide)
		}
	}

	modal(&open, 600, func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if browsing {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(10, 14, 2)).Children(func() {
				// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				backBtn := hover(ui.Row().Key("l-back").Style(s.Padding(2, 7), s.Radius(5), s.BorderWidth(1), s.BorderColor(pal.rule)), pal.hover).Children(func() {
					// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("‹ Back").Style(s.FontSize(12), s.TextColor(pal.mute))
				})
				if press(backBtn) {
					a.launcher.browsePeer = ""
					a.launcher.query = ""
					a.launcher.pick = 0
					a.launcher.pointerLocked = true
				}
				if a.launcher.browsePeer == "mitosis" {
					feather(icShared, 13, pal.fg)
					// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("Mitosis shared").Style(s.FontSize(12), s.FontWeight(s.Weight(strong)), s.TextColor(pal.fg))
				} else {
					where(a.o.hue(a.launcher.browsePeer), a.launcher.loading, false, pal.fg)
					// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(a.machineLabel(a.launcher.browsePeer)).Style(s.FontSize(12), s.FontWeight(s.Weight(strong)), s.TextColor(pal.fg))
				}
				// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(cmp.Or(tidy(a.launcher.browsePath), "/")).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(12), s.TextColor(pal.meta), s.SingleLine(true))
			})
		}

		placeholder := "New tab: search files, conversations, ~/path, terminal…"
		if browsing {
			if a.launcher.browsePeer == "mitosis" {
				placeholder = "Filter or type a new shared file path (e.g. notes/todo.md)…"
			} else {
				placeholder = "Filter files and folders…"
			}
		}
		in := field(&a.launcher.query, placeholder, false)
		in.Style(s.Margin(10, 12, 6)).AutoFocus()
		in.OnChange(func() {
			a.launcher.pick = 0
			a.launcher.pointerLocked = true
			a.bump()
		})
		in.OnSubmit(func() {
			choose("")
		})

		ui.Shortcut(0, ui.KeyDown, func() { a.launcherMove(1, len(items)); a.bump() })
		ui.Shortcut(0, ui.KeyUp, func() { a.launcherMove(-1, len(items)); a.bump() })
		ui.Shortcut(ui.Ctrl, ui.KeyN, func() { a.launcherMove(1, len(items)); a.bump() })
		ui.Shortcut(ui.Ctrl, ui.KeyP, func() { a.launcherMove(-1, len(items)); a.bump() })
		ui.Shortcut(ui.Alt, ui.KeyEnter, func() { choose("right"); a.bump() })
		ui.Shortcut(ui.Alt|ui.Shift, ui.KeyEnter, func() { choose("bottom"); a.bump() })
		ui.Shortcut(0, ui.KeyTab, func() {
			if a.launcher.pick < len(items) {
				if next, ok := launcherTabComplete(items[a.launcher.pick]); ok {
					a.launcher.query = next
					a.launcher.pick = 0
					a.launcher.pointerLocked = true
					a.bump()
				}
			}
		})
		if browsing && a.launcher.query == "" {
			ui.Shortcut(0, ui.KeyBackspace, func() {
				if a.launcher.browseList.Parent != "" && a.launcher.browseList.Parent != a.launcher.browsePath {
					a.launcherBrowse(a.launcher.browsePeer, a.launcher.browseList.Parent)
				} else if a.launcher.browsePath != "" {
					a.launcherBrowse(a.launcher.browsePeer, "")
				} else {
					a.launcher.browsePeer = ""
					a.launcher.pick = 0
					a.launcher.pointerLocked = true
				}
				a.bump()
			})
		}

		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(420), s.Shrink(1), s.Padding(0, 6, 8)).OnPointerMove(func(x, y float32) {
			if x != a.launcher.lastPtrX || y != a.launcher.lastPtrY {
				a.launcher.lastPtrX, a.launcher.lastPtrY = x, y
				a.launcher.pointerLocked = false
			}
		}).Children(func() {
			if browsing && a.launcher.browseErr != "" {
				ui.Text(a.launcher.browseErr).Style(s.Padding(12, 10), s.FontSize(12), s.TextColor(rupture))
			}
			if len(items) == 0 && !a.launcher.loading {
				ui.Text("Nothing matches").Style(s.Padding(12, 10), s.FontSize(12), s.TextColor(pal.meta))
			}
			lastSection := ""
			for i, it := range items {
				i := i
				if !browsing && it.section != "" && it.section != lastSection && strings.TrimSpace(a.launcher.query) == "" {
					lastSection = it.section
					label(it.section).Style(s.Padding(8, 10, 2))
				}
				row := ui.Row().Key(fmt.Sprint(i)).Style(s.Width(s.Fill), s.Padding(7, 10), s.Gap(10), s.Radius(8), s.Align(s.Center)).Children(func() {
					if it.icon != nil {
						ink := pal.mute
						if i == a.launcher.pick {
							ink = pal.fg
						}
						feather(it.icon, 14, ink)
					} else if it.hue >= 0 {
						where(it.hue, false, false, pal.mute)
					} else {
						ui.Box().Style(s.Width(14), s.Height(14))
					}
					title := it.title
					if it.isDir {
						title += "/"
					}
					ui.Text(title).Style(s.Grow(1), s.Basis(0), s.FontSize(small), s.TextColor(pal.fg), s.SingleLine(true))
					if it.meta != "" {
						ui.Text(it.meta).Style(s.FontSize(12), s.TextColor(pal.meta), s.SingleLine(true))
					}
				})
				if i == a.launcher.pick {
					row.Style(s.Background(pal.raised))
				}
				row.OnHover(func(in bool) {
					if in && !a.launcher.pointerLocked {
						a.launcher.pick = i
						a.bump()
					}
				})
				onPress(row, func() {
					a.launcher.pick = i
					choose(clickSplit(row))
					a.bump()
				})
			}
		})

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(6, 16, 10)).Children(func() {
			hint := "↩ open · ⌥↩ split right · ⌥⇧↩ split down · ⇥ complete · esc close"
			if browsing {
				hint = "↩ open · ⌥↩ split right · ⌫ up · esc close"
			}
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(hint).Style(s.Grow(1), s.FontSize(labelSize+1), s.TextColor(pal.meta), s.SingleLine(true))
		})
	}, func() {
		a.launcher.open = false
		a.restorePromptFocus()
	})

	if !open {
		a.launcher.open = false
		a.restorePromptFocus()
	}
}
