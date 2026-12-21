package main

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const fileResultLimit = 10

type launcherState struct {
	open       bool
	query      string
	pick       int
	keys       *kbList
	input      ui.Element
	browsePeer string
	browsePath string
	browseList FSList
	browseErr  string
	page       int
	loading    bool
	request    *fileLookup
	cancel     func()
	matches    []FSFindMatch
}

type fileLookup struct {
	peer, dir, find string
}

type launcherItem struct {
	id, title, meta       string
	icon                  *ui.SVG
	hue                   int
	live, asks            bool
	archived, archiveMode bool
	prefix                string
	thread                *Entry
	isDir                 bool
	file                  bool
	completePath          string
	score                 int
	browse, dir           string
	pageStep              int
	open                  func(splitSide string)
	head                  string  // the search panel's label over this row: a date, Commands or Files
	row                   *sbItem // a conversation, drawn as the sidebar draws its row
}

func (a *app) openPalette()  { a.openSearch(true) }
func (a *app) openLauncher() { a.openSearch(false) }

func (a *app) openSearch(goTo bool) {
	if a.picker != nil || a.rename != nil || len(a.stack) > 0 || a.viewing[0] != "" {
		return
	}
	if a.palette && goTo || a.launcher.open && !goTo {
		a.launcher.input.Focus(ui.FocusOptions{PreventScroll: true})
		return
	}
	a.shortcutsOpen, a.model, a.exploring = false, "", ""
	a.closeLauncher()
	a.palette, a.search, a.pick, a.showArchived = goTo, "", 0, false
	a.launcher = launcherState{open: !goTo}
	pick := &a.launcher.pick
	if goTo {
		pick = &a.pick
	}
	a.launcher.keys = newKBList(pick, true)
}

func (a *app) closeLauncher() {
	a.launcher.clearLookup()
	a.palette, a.launcher.open = false, false
	a.launcher.input = ui.Element{}
}

func (l *launcherState) clearLookup() {
	if l.cancel != nil {
		l.cancel()
	}
	l.cancel, l.request, l.matches = nil, nil, nil
	l.browseList, l.browseErr, l.loading = FSList{}, "", false
}

func (a *app) launcherActiveTarget() (machine, root string) {
	if t := a.o.tab(a.tab); t != nil {
		return cmp.Or(t.Peer, a.o.state.Self), t.CWD
	}
	if term := a.terms[a.tab]; term != nil {
		return term.peer, term.cwd
	}
	if peer, file, ok := parseFileTab(a.tab); ok && peer != "mitosis" {
		return peer, path.Dir(file)
	}
	return cmp.Or(a.target[0], a.o.state.Self), a.target[1]
}

func isPathQuery(q string) bool {
	dir, _, ok := strings.Cut(q, "/")
	return ok && !strings.Contains(q, "://") && !strings.ContainsAny(dir, " \t")
}

func splitPathQuery(q string) (dir, base string) {
	dir, base = path.Split(q)
	if dir != "/" {
		dir = strings.TrimSuffix(dir, "/")
	}
	return dir, base
}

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

func (a *app) lookupFor(q string) (fileLookup, string) {
	q = strings.TrimSpace(q)
	machine, root := a.launcherActiveTarget()
	if name, ok := strings.CutPrefix(q, "@shared:"); ok {
		return fileLookup{peer: "mitosis", find: strings.TrimSpace(name)}, "Type at least two characters to search shared files"
	}
	if name, ok := strings.CutPrefix(q, "@"); ok {
		if root == "" || root == "/" || root == "~" {
			return fileLookup{peer: "mitosis", find: strings.TrimSpace(name)}, "Type at least two characters to search shared files"
		}
		return fileLookup{peer: machine, dir: root, find: strings.TrimSpace(name)}, "Type at least two characters to search " + tidy(root)
	}
	if !isPathQuery(q) {
		return fileLookup{}, ""
	}
	dir, _ := splitPathQuery(q)
	if !strings.HasPrefix(dir, "/") && !strings.HasPrefix(dir, "~") {
		dir = path.Join(cmp.Or(root, "~"), dir)
	}
	return fileLookup{peer: machine, dir: dir}, ""
}

// A request owns its timer and reply, even across closing and reopening with the same query.
func (a *app) scheduleLookup(q string) {
	l := &a.launcher
	if l.browsePeer != "" {
		return
	}
	req, hint := a.lookupFor(q)
	if l.request != nil && *l.request == req && l.browseErr == "" {
		return
	}
	l.clearLookup()
	if req.peer == "" || hint != "" && utf8.RuneCountInString(req.find) < 2 {
		l.browseErr = hint
		return
	}
	l.request, l.loading = &req, true
	l.cancel = ui.Current().After(180*time.Millisecond, func() {
		if !a.currentLookup(&req, q) {
			return
		}
		l.cancel = nil
		if req.find == "" {
			a.listLauncherDir(&req, q)
			return
		}
		then(a.o, func(r FSFindResult, err error) {
			if !a.currentLookup(&req, q) {
				return
			}
			l.loading = false
			if err != nil {
				l.browseErr = err.Error()
			} else {
				l.matches = r.Matches[:min(len(r.Matches), fileResultLimit)]
			}
			a.bumpOverlayFilter()
		}, "fs.find", "machine", req.peer, "path", req.dir, "query", req.find, "limit", fileResultLimit)
	})
}

func (a *app) currentLookup(req *fileLookup, query string) bool {
	l := &a.launcher
	if l.request != req {
		return false
	}
	if l.browsePeer == "" {
		if now, _ := a.lookupFor(query); now != *req {
			l.clearLookup()
			l.browseErr = "Working folder changed. Edit the search to try again."
			a.bumpOverlayFilter()
			return false
		}
	}
	return true
}

func (a *app) listLauncherDir(req *fileLookup, query string) {
	then(a.o, func(r FSList, err error) {
		l := &a.launcher
		if !a.currentLookup(req, query) {
			return
		}
		l.loading = false
		if err != nil {
			l.browseErr = err.Error()
		} else {
			l.browseList = r
			if l.browsePeer != "" {
				l.browsePath = r.Path
			}
		}
		a.bumpOverlayFilter()
	}, "fs.list", "machine", req.peer, "path", req.dir)
}

func (a *app) launcherBrowse(peer, dir string) {
	l := &a.launcher
	l.clearLookup()
	l.browsePeer, l.browsePath = peer, dir
	if peer != "" {
		l.request, l.loading = &fileLookup{peer: peer, dir: dir}, true
		a.listLauncherDir(l.request, "")
	}
}

func (a *app) launcherTopItems() []launcherItem {
	o, l := a.o, &a.launcher
	query := l.query
	if a.palette {
		query = a.search
	}
	q := strings.TrimSpace(query)
	if l.browsePeer != "" {
		return a.launcherBrowseItems()
	}
	if !a.showArchived && (l.request != nil || l.browseErr != "") {
		return a.launcherFiles(q)
	}
	var items []launcherItem
	add := func(it launcherItem, fields ...string) {
		if q != "" {
			sc, ok := fuzzyTextScore(it.title+" "+strings.Join(fields, " "), q)
			if !ok {
				return
			}
			it.score = sc
		}
		if it.thread != nil {
			it.id = "thread:" + it.thread.Key
		}
		if it.id == "" {
			it.id = it.title
		}
		items = append(items, it)
	}

	if a.showArchived {
		for _, e := range a.archived {
			add(launcherItem{title: e.Title, meta: "unarchive · " + a.machineLabel(e.Machine), archived: true,
				hue: o.hue(e.Machine), thread: &e, open: func(string) { a.unarchiveThread(e) }}, e.CWD, a.machineLabel(e.Machine))
		}
		return items
	}
	if a.palette {
		return a.searchItems(q)
	}
	tabs := make([]*Tab, len(o.state.Tabs))
	for i := range tabs {
		tabs[i] = &o.state.Tabs[i]
	}
	if q == "" {
		priority := func(t *Tab) int {
			switch {
			case t.ID == a.tab:
				return 3
			case t.Ask != nil:
				return 0
			case t.Unread > 0:
				return 1
			default:
				return 2
			}
		}
		slices.SortStableFunc(tabs, func(x, y *Tab) int { return priority(x) - priority(y) })
	}
	conversations := func(tabs []*Tab) {
		for _, t := range tabs {
			// Its state, when it has one: conversations are never open or closed.
			meta := ""
			switch {
			case t.Ask != nil:
				meta = "needs you"
			case t.Unread > 0:
				meta = fmt.Sprintf("%d unread", t.Unread)
			case t.Busy:
				meta = "working"
			}
			if t.Remote {
				meta = strings.Join(nonEmpty(meta, t.Where), " · ")
			}
			add(launcherItem{id: "tab:" + t.ID, title: cmp.Or(t.Title, "new session"), meta: meta, hue: o.hue(t.Peer),
				live: t.Busy, asks: t.Ask != nil, open: a.openTabOn(t.ID)}, meta, t.CWD, "open conversation")
		}
	}

	a.launcherStarts(add)
	conversations(tabs)
	for i, e := range o.home.Entries {
		if q == "" && i >= 24 {
			break
		}
		// A loaded one is listed above, with its tab.
		if e.Tab != "" || a.hiddenPeers[e.Machine] {
			continue
		}
		meta := ago(e.Modified)
		if e.Unread > 0 {
			meta = fmt.Sprintf("%d unread", e.Unread)
		}
		if m := o.machine(e.Machine); m != nil && !m.Self {
			meta = m.Name + " · " + meta
		}
		add(launcherItem{title: e.Title, meta: meta, live: e.Live, asks: e.Asks, hue: o.hue(e.Machine),
			thread: &e, open: func(side string) {
				if side == "" {
					a.open(e.Key)
				} else {
					a.dropped(a.active, side, carried{key: e.Key})
				}
			}}, e.CWD, meta)
	}
	a.launcherBrowsers(add)
	seen := a.launcherOpenTabs(add, q != "", true)
	if q == "" {
		return items
	}
	a.launcherRecentFiles(add, seen)
	slices.SortStableFunc(items, func(x, y launcherItem) int { return cmp.Compare(y.score, x.score) })
	items = capFiles(items, 3)
	return items[:min(len(items), 60)]
}

// openTabOn opens a loaded conversation, or places it beside the active pane on side.
func (a *app) openTabOn(id string) func(string) {
	return func(side string) {
		if side == "" {
			a.show(id)
		} else {
			a.place(a.active, side, id, false)
		}
	}
}

// capFiles keeps the first n file rows of items and drops the rest.
func capFiles(items []launcherItem, n int) []launcherItem {
	files := 0
	return slices.DeleteFunc(items, func(it launcherItem) bool {
		if it.file {
			files++
			return files > n
		}
		return false
	})
}

// searchItems are the search panel's rows (⌘K). Empty: New conversation, then every conversation
// in the sidebar's order under its date labels. Typed: the conversations whose title, folder,
// device or preview hold every word typed, then the commands and the files that do, under Commands
// and Files; each group with the best title matches first.
func (a *app) searchItems(q string) []launcherItem {
	now := time.Now()
	words := strings.Fields(strings.ToLower(q))
	holds := func(text ...string) bool {
		hay := strings.ToLower(strings.Join(text, " "))
		return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(hay, w) })
	}
	newConv := launcherItem{id: "new", title: "New conversation", meta: keys("N"), open: func(string) { a.newConversation() }}
	var convs []launcherItem
	cur := ""
	for _, it := range a.sbList(false) {
		if it.client != "" {
			continue
		}
		row := it
		li := launcherItem{id: "conv:" + it.key, title: it.title, row: &row, open: func(side string) { a.openRow(row, side) }}
		if row.tab == "" && row.entry.Key != "" {
			li.thread = &row.entry
		}
		if q == "" {
			if g := rowLabel(it, cur, now); g != cur {
				li.head, cur = g, g
			}
		} else {
			if !holds(it.title, it.folder, it.where, it.detail) {
				continue
			}
			li.score, _ = fuzzyTextScore(it.title, q)
		}
		convs = append(convs, li)
	}
	if q == "" {
		return append([]launcherItem{newConv}, convs...)
	}
	slices.SortStableFunc(convs, func(x, y launcherItem) int { return cmp.Compare(y.score, x.score) })
	convs = append(convs, a.olderMatches(q)...)

	var commands, files []launcherItem
	add := func(it launcherItem, fields ...string) {
		if !holds(append(fields, it.title)...) {
			return
		}
		it.score, _ = fuzzyTextScore(it.title, q)
		if it.id == "" {
			it.id = it.title
		}
		if it.file {
			files = append(files, it)
		} else {
			commands = append(commands, it)
		}
	}
	add(newConv, "new session chat")
	a.launcherActions(add)
	a.launcherStarts(add)
	a.launcherBrowsers(add)
	a.launcherRecentFiles(add, a.launcherOpenTabs(add, true, true))
	byScore := func(x, y launcherItem) int { return cmp.Compare(y.score, x.score) }
	slices.SortStableFunc(commands, byScore)
	slices.SortStableFunc(files, byScore)
	files = capFiles(files, 3)
	if len(commands) > 0 {
		commands[0].head = "Commands"
	}
	if len(files) > 0 {
		files[0].head = "Files"
	}
	items := append(append(convs, commands...), files...)
	return items[:min(len(items), 60)]
}

// openRow opens a conversation's row as the sidebar does, or places it beside the active pane on
// side.
func (a *app) openRow(it sbItem, side string) {
	a.usageOpen, a.overview = false, false
	switch {
	case it.tab != "" && side != "":
		a.place(a.active, side, it.tab, false)
	case it.tab != "":
		a.show(it.tab)
	case side != "":
		a.dropped(a.active, side, carried{key: it.key})
	default:
		a.open(it.key)
	}
	a.instant = true // switching conversations is instant
}

// launcherStarts are the launcher's ways to start: a conversation in the folder on screen and on
// each device, a terminal on each device, a new file, and finding files.
func (a *app) launcherStarts(add func(launcherItem, ...string)) {
	o := a.o
	machines := o.home.Machines
	if len(machines) == 0 {
		machines = []Machine{{ID: o.state.Self, Self: true}}
	}
	start := func(peer, cwd string) {
		name := a.machineLabel(peer)
		title, meta := "New conversation on "+name, ""
		if cwd != "" {
			title, meta = "New conversation in "+path.Base(cwd), name
		}
		add(launcherItem{id: "start:" + peer + cwd, title: title, meta: meta, hue: o.hue(peer), open: func(side string) {
			if side != "" {
				a.split(a.active, side, &tile{})
			}
			a.start(peer, cwd)
		}}, "new session chat", name, cwd)
	}
	if peer, root := a.launcherActiveTarget(); root != "" && root != "/" && root != "~" && !a.hiddenPeers[peer] {
		if m := o.machine(peer); m != nil && (m.Self || m.Connected && m.Launch) {
			start(peer, root)
		}
	}
	for _, m := range machines {
		if !a.hiddenPeers[m.ID] && (m.Self || m.Launch && m.Connected) {
			start(m.ID, "")
		}
	}
	for _, m := range machines {
		if a.hiddenPeers[m.ID] {
			continue
		}
		label := a.machineLabel(m.ID)
		if m.Self || m.Connected {
			add(launcherItem{id: "terminal:" + m.ID, title: "New terminal on " + label, icon: icTerminal, open: func(side string) {
				a.openTerm(m.ID, "", side)
			}}, "shell", m.Name)
		}
	}
	if peer, root := a.launcherActiveTarget(); root != "" && !a.hiddenPeers[peer] {
		if m := o.machine(peer); m != nil && (m.Self || m.Connected) {
			add(launcherItem{id: "newfile:" + peer + root, title: "New file in " + cmp.Or(folderOf(root), root), meta: a.machineLabel(peer), icon: icPlus,
				open: func(side string) { a.newDraft(peer, root, "", side) }}, "create note markdown", root)
		}
	}
	add(launcherItem{id: "newfile:mitosis", title: "New shared file", meta: "Mitosis", icon: icPlus,
		open: func(side string) { a.newDraft("mitosis", "", "", side) }}, "create note markdown")
	add(launcherItem{title: "Find files", meta: "@", icon: icSearch, prefix: "@"})
}

// launcherBrowsers are the launcher's ways to browse: shared files, and files and folders on each
// device.
func (a *app) launcherBrowsers(add func(launcherItem, ...string)) {
	o := a.o
	machines := o.home.Machines
	if len(machines) == 0 {
		machines = []Machine{{ID: o.state.Self, Self: true}}
	}
	add(launcherItem{title: "Browse shared files", meta: "Mitosis", icon: icShared, browse: "mitosis"}, "mitosis sync notes skills")
	for _, m := range machines {
		if a.hiddenPeers[m.ID] || !m.Self && !m.Connected || m.ID == "" {
			continue
		}
		label := a.machineLabel(m.ID)
		add(launcherItem{id: "browse:" + m.ID, title: "Open file on " + label, icon: icFolder, browse: m.ID}, "browse", m.Name)
		if m.Launch {
			add(launcherItem{id: "folder:" + m.ID, title: "Browse folders on " + label, icon: icFolder, open: func(string) { a.explore(m.ID) }}, "directory", m.Name)
		}
	}
}

// launcherOpenTabs adds the files (when files) and terminals (when terms) open here, and returns
// which it added.
func (a *app) launcherOpenTabs(add func(launcherItem, ...string), files, terms bool) map[string]bool {
	seen := map[string]bool{}
	for _, ws := range a.workspaces {
		for _, tile := range ws.root.tiles(nil) {
			for _, id := range tile.tabs {
				if !isClientTab(id) || seen[id] || isTermTab(id) && !terms || !isTermTab(id) && !files {
					continue
				}
				seen[id] = true
				title, tip, hue, _ := a.clientTabMeta(id)
				icon, kind := icTerminal, "terminal"
				if !isTermTab(id) {
					icon, kind = fileKindIcon(title, false), "file"
				}
				add(launcherItem{id: "tab:" + id, title: title, meta: "open", icon: icon, hue: hue, file: isFileTab(id), open: a.openTabOn(id)}, tip, "open", kind)
			}
		}
	}
	return seen
}

// launcherRecentFiles adds the files opened lately that are not open (seen).
func (a *app) launcherRecentFiles(add func(launcherItem, ...string), seen map[string]bool) {
	for _, rf := range a.recentFiles {
		if seen[fileTabID(rf.Machine, rf.Path)] {
			continue
		}
		add(launcherItem{id: fileTabID(rf.Machine, rf.Path), title: path.Base(rf.Path), file: true, meta: a.machineLabel(rf.Machine) + " · " + tidy(rf.Path),
			icon: fileKindIcon(rf.Path, false), open: func(side string) { a.openFile(rf.Machine, rf.Path, side) }},
			rf.Path, a.machineLabel(rf.Machine), "recent file")
	}
}

func (a *app) launcherActions(add func(launcherItem, ...string)) {
	o := a.o
	action := func(title, meta, keywords string, icon *ui.SVG, run func()) {
		add(launcherItem{title: title, meta: meta, icon: icon, open: func(string) { run() }}, keywords)
	}
	action("Home", "", "devices threads", icHome, func() { a.showHome(true) })
	action("Settings", keys(","), "preferences providers plugins mcp mitosis", icSettings, a.settings)
	action("Model & reasoning", ui.ShortcutText(ui.Ctrl, ui.KeyM), "thinking switch", icOptions, func() {
		a.chooseModel(o.tab(a.tab), true)
	})
	if len(o.state.Tabs) > 0 || a.overview {
		action("Overview", overviewKey(), "roster all conversations pinch", icGrid, func() {
			a.overview, a.pinchScale = !a.overview, 1
		})
	}
	add(launcherItem{title: "Archived threads", icon: icFolder, archiveMode: true})
	if cur := o.tab(a.tab); cur != nil {
		action("Rename session", keys("R"), cur.Title, icEdit, func() { a.renameTab(*cur) })
		action("Refresh conversation", "", "sync reconnect", icReload, func() { o.send("tab.sync", "tab", cur.ID) })
	}
	action("Split right", keys("D"), "tile pane", icSplitH, func() { a.split(a.active, "right", &tile{}) })
	action("Split down", keys("⇧D"), "tile pane", icSplitV, func() { a.split(a.active, "bottom", &tile{}) })
	if !a.root.leaf() {
		action("Even out tiles", keys("⌃="), "equalize split", icGrid, func() { a.root.even(true); a.reshape() })
	}
	action("Cycle reasoning level", "⇧Tab", "thinking effort", icOptions, a.cycleReasoning)
	action("Toggle tool outputs", ui.ShortcutText(ui.Ctrl, ui.KeyO), "expand collapse", icTerminal, a.toggleToolOutputs)
	action("Toggle sidebar", keys("B"), "navigation left right rail ⇧↑↓", icSplitH, a.toggleSidebar)
	action("Switch navigation bar", "", "topbar sidebar", icOptions, func() {
		if a.isSidebar() {
			a.setNavMode("topbar")
		} else {
			a.setNavMode("sidebar")
		}
	})
	action("Toggle workspace carousel", keys("\\"), "barillet peek margins center focus", icSplitH, func() {
		a.carouselOff = !a.carouselOff
	})
	action("MCP servers", "Settings", "tools oauth remote stdio", icActivity, func() {
		peer := o.state.Self
		if cur := o.tab(a.tab); cur != nil {
			peer = cur.Peer
		}
		reread()
		a.stack = []screen{{kind: "mcp", peer: peer}}
	})
	action("Keyboard shortcuts", keys("/"), "hotkeys help ?", icKeyboard, func() {
		a.shortcutsOpen, a.shortcutsQuery, a.shortcutsFocused = true, "", false
	})
	if a.updateAvailable() {
		action("Update Orb to "+a.latestKnownVersion(), "install latest release", "upgrade version", icReload, a.runUpdate)
	}
	action("Check for updates", a.currentOrbVersion(), "version release", icReload, a.checkForUpdatesInteractive)
}

func (a *app) launcherFiles(q string) []launcherItem {
	l := &a.launcher
	req := l.request
	if req == nil {
		return nil
	}
	if req.find == "" {
		return a.directoryItems(req.peer, q, false)
	}
	var items []launcherItem
	for _, m := range l.matches {
		comp := m.Path
		if req.peer == "mitosis" {
			comp = "@shared:" + m.Path
		}
		items = append(items, a.fileItem(req.peer, m.Path, m.Name, comp, tidy(cmp.Or(m.Rel, m.Path)), m.Dir))
	}
	return items
}

func (a *app) fileItem(peer, full, name, comp, meta string, dir bool) launcherItem {
	it := launcherItem{title: name, meta: meta, icon: fileKindIcon(name, dir), completePath: comp, isDir: dir}
	if dir {
		it.browse, it.dir = peer, full
	} else {
		it.open = func(side string) { a.openFile(peer, full, side) }
	}
	return it
}

func (a *app) launcherBrowseItems() []launcherItem {
	q := a.launcher.query
	if a.palette {
		q = a.search
	}
	return a.directoryItems(a.launcher.browsePeer, strings.TrimSpace(q), true)
}

func (a *app) directoryItems(peer, q string, browsing bool) []launcherItem {
	l := &a.launcher
	if l.loading || l.browseErr != "" {
		return nil
	}
	dir := l.browseList.Path
	prefix := ""
	if !browsing {
		prefix, q = path.Split(q)
	}
	var items []launcherItem
	exists := false
	for _, e := range l.browseList.Entries {
		if e.Name == q {
			exists = true
		}
		score, ok := fuzzyTextScore(e.Name, q)
		if !ok {
			continue
		}
		if !browsing && len(items) == fileResultLimit && score <= items[len(items)-1].score {
			continue
		}
		meta := ""
		if e.Dir && e.Git {
			meta = "git"
		} else if !e.Dir && e.Size > 0 {
			meta = formatBytes(e.Size)
		}
		it := a.fileItem(peer, path.Join(dir, e.Name), e.Name, prefix+e.Name, meta, e.Dir)
		it.score = score
		if !browsing {
			idx := len(items)
			for idx > 0 && items[idx-1].score < score {
				idx--
			}
			items = slices.Insert(items, idx, it)
			items = items[:min(len(items), fileResultLimit)]
		} else {
			items = append(items, it)
		}
		if !browsing && q == "" && len(items) == fileResultLimit {
			break
		}
	}
	if !browsing {
		return items
	}
	if q != "" {
		slices.SortStableFunc(items, func(x, y launcherItem) int { return cmp.Compare(y.score, x.score) })
	}
	if q != "" && !exists && !strings.HasSuffix(q, "/") {
		// A name nothing has opens a draft of that name: it is written once left.
		items = append(items, launcherItem{title: "New file " + q, icon: icPlus, open: func(side string) {
			a.newDraft(peer, dir, q, side)
		}})
	}
	const pageSize = 32
	start := min(l.page*pageSize, len(items))
	end := min(start+pageSize, len(items))
	rows := items[start:end:end]
	if end < len(items) {
		rows = append(rows, launcherItem{title: "Next files", icon: icFolder, pageStep: 1})
	}
	if start > 0 {
		rows = append(rows, launcherItem{title: "Previous files", icon: icFolder, pageStep: -1})
	}
	return rows
}

func (a *app) searchKey(k ui.TextKey) bool {
	switch {
	case k.Mods == cmd && k.Key == ui.KeyT:
		a.openLauncher()
	case k.Mods == cmd && (k.Key == ui.KeyK || k.Key == ui.KeyP),
		k.Mods == cmd|ui.Shift && k.Key == ui.KeyP:
		a.openPalette()
	default:
		return false
	}
	a.bump()
	return true
}

func (a *app) launcherSheet(goTo bool) {
	pal, l := p(), &a.launcher
	query, pick, key := &l.query, &l.pick, "launcher"
	hint := "New tab · Conversation, terminal or file…"
	if goTo {
		query, pick, key = &a.search, &a.pick, "palette"
		hint = "Search conversations"
	}
	scroll := a.scrollFor(key)
	scroll.ScrollTo(0, 0)
	kb := l.keys
	if kb == nil {
		kb = newKBList(pick, true)
	}
	kb.resetRows()
	sig := ui.NewSignal(*query)
	c := ui.Current()
	// The field has no box: Orb Sans 15 on the window's fill, esc in Term Curly at its right.
	var in *ui.TextInputElement
	ui.Row().Key("launcher-field").Style(s.Width(s.Fill), s.Padding(16, 18, 12, 18), s.Gap(12), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		in = ui.TextInputBase(sig).Placeholder(func() string {
			_ = a.overlayRev()
			if a.showArchived {
				return "Filter archived threads…"
			}
			if l.browsePeer != "" {
				return "Filter " + a.machineLabel(l.browsePeer) + " · " + cmp.Or(tidy(l.browsePath), "/")
			}
			return hint
		})
		in.Key("launcher-search").Style(
			s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(0), s.BorderWidth(0), s.Background(s.Transparent),
			s.Font(sans), s.FontSize(15), s.TextColor(pal.fg), s.PlaceholderColor(pal.faint), s.CaretColor(pal.amber),
		)
		esc := ui.Text("esc").Label("Close").Style(s.Font(machine), s.FontSize(labelSize), s.TextColor(pal.faint), s.NoShrink(true))
		onPress(esc, func() { a.closeLauncher(); a.bump() })
	})
	l.input = in.Element
	in.Focus(ui.FocusOptions{PreventScroll: true})

	var items []launcherItem
	reset := func() {
		items = nil
		kb.lockPointer()
		kb.set(0)
		scroll.ScrollTo(0, 0)
		a.bumpOverlayFilter()
	}
	change := func(q string) {
		*query, l.page = q, 0
		sig.Set(q)
		if !a.showArchived {
			a.scheduleLookup(q)
		}
		if goTo {
			// Search reaches what Home no longer lists: the view looks over every conversation.
			a.findAll(c, q)
		}
		reset()
	}
	in.OnChange(func() { change(sig.Peek()) })
	browse := func(peer, dir string) {
		a.launcherBrowse(peer, dir)
		change("")
		in.Focus(ui.FocusOptions{PreventScroll: true})
	}
	choose := func(it launcherItem, side string) {
		if it.prefix != "" {
			in.ReplaceText(0, utf8.RuneCountInString(*query), it.prefix)
			return
		}
		if it.archiveMode {
			a.showArchived = true
			a.archived = nil
			change("")
			if !a.archivedLoading {
				a.loadArchived()
			}
			return
		}
		if it.pageStep != 0 {
			l.page += it.pageStep
			reset()
			return
		}
		if it.browse != "" {
			browse(it.browse, it.dir)
			return
		}
		if it.open != nil {
			a.closeLauncher()
			it.open(side)
			a.bump()
		}
	}
	in.OnTextKey(func(k ui.TextKey) bool {
		switch {
		case k.Key == ui.KeyDown && k.Mods == 0, k.Key == ui.KeyN && k.Mods == ui.Ctrl:
			kb.move(1, len(items))
		case k.Key == ui.KeyUp && k.Mods == 0, k.Key == ui.KeyP && k.Mods == ui.Ctrl:
			kb.move(-1, len(items))
		case k.Key == ui.KeyPageDown && k.Mods == 0:
			kb.move(min(9, len(items)-1-*pick), len(items))
		case k.Key == ui.KeyPageUp && k.Mods == 0:
			kb.move(-min(9, *pick), len(items))
		case k.Key == ui.KeyEnter && (k.Mods == 0 || k.Mods == cmd || k.Mods == cmd|ui.Shift || k.Mods == ui.Alt || k.Mods == ui.Alt|ui.Shift):
			if *pick < len(items) {
				side := splitForMods(k.Mods)
				if k.Mods == cmd {
					side = "right"
				} else if k.Mods == cmd|ui.Shift {
					side = "bottom"
				}
				choose(items[*pick], side)
			}
		case k.Key == ui.KeyTab && k.Mods == 0:
			if *pick < len(items) {
				it := items[*pick]
				if it.isDir && (l.browsePeer != "" || it.browse == "mitosis") {
					choose(it, "")
				} else if next, ok := launcherTabComplete(it); ok {
					in.ReplaceText(0, utf8.RuneCountInString(k.Text()), next)
				}
			}
		case k.Key == ui.KeyBackspace && k.Mods == 0 && k.Text() == "" && a.showArchived:
			a.showArchived = false
			change("")
		case k.Key == ui.KeyBackspace && k.Mods == 0 && k.Text() == "" && l.browsePeer != "":
			if parent := l.browseList.Parent; parent != "" || l.browsePeer == "mitosis" && l.browsePath != "" {
				browse(l.browsePeer, parent)
			} else {
				browse("", "")
			}
		case k.Mods == cmd && k.Key == ui.KeyN && l.browsePeer != "":
			a.closeLauncher()
			a.newDraft(l.browsePeer, l.browsePath, "", "")
			a.bump()
		case k.Mods == cmd && k.Key == ui.KeyComma:
			a.closeLauncher()
			a.settings()
			a.bump()
		case k.Mods == cmd && k.Key == ui.KeySlash:
			a.closeLauncher()
			a.shortcutsOpen, a.shortcutsQuery, a.shortcutsFocused = true, "", false
			a.bump()
		default:
			return a.searchKey(k)
		}
		return true
	})

	ui.ScrollView().Key(key+"-scroll").KeepFocus().TrackScroll(scroll).OnPointerMove(kb.onPointerMove).
		Style(s.Width(s.Fill), s.MinHeight(0), s.Overflow(s.Scroll), s.Shrink(1), s.Padding(0, 8, 8, 8)).Children(func() {
		// Keep the hit targets across unrelated peer updates, but never reuse
		// callbacks from a previous query or directory with identical labels.
		type results struct {
			rev  int
			rows []launcherItem
		}
		shown := ui.NewMemoFunc(func() results {
			rev := a.overlayRev()
			if l.request == nil && !a.showArchived && a.dataRev != nil {
				_ = a.dataRev.Get()
			}
			return results{rev, a.launcherTopItems()}
		}, func(x, y results) bool {
			return x.rev == y.rev && slices.EqualFunc(x.rows, y.rows, func(i, j launcherItem) bool {
				return i.id == j.id && i.title == j.title && i.meta == j.meta && i.hue == j.hue && i.live == j.live && i.asks == j.asks &&
					i.head == j.head && (i.row == nil) == (j.row == nil) && (i.row == nil || *i.row == *j.row)
			})
		})
		ui.Dynamic(func() {
			next := shown.Get().rows
			before := *pick
			if before >= 0 && before < len(items) && items[before].id != "" {
				id := items[before].id
				if i := slices.IndexFunc(next, func(r launcherItem) bool { return r.id == id }); i >= 0 {
					kb.set(i)
				}
			}
			items = next
			kb.resetRows()
			kb.clamp(len(items))
			if len(items) == 0 {
				msg := cmp.Or(l.browseErr, "Nothing matches")
				if a.showArchived && a.archivedLoading {
					msg = "Loading archived threads…"
				} else if l.loading {
					msg = "Looking for files…"
				}
				ui.Text(msg).Style(s.Padding(10), s.FontSize(small), s.TextColor(pal.meta), s.SingleLine(true))
			}
			for i, it := range items {
				if it.head != "" {
					dateHead(it.head, i == 0)
				}
				var row ui.Element
				switch {
				case it.row != nil:
					// A conversation is the sidebar's two lines: title and age, then device, folder or preview.
					row = ui.Row().Key(fmt.Sprint(i)).Style(s.Width(s.Fill), s.Padding(7, 10, 8, 10), s.Radius(rowR), s.Align(s.Start)).Children(func() {
						a.sbRowBody(*it.row, false, false)
					})
				case goTo:
					row = ui.Row().Key(fmt.Sprint(i)).Style(s.Width(s.Fill), s.Height(36), s.Padding(0, 10), s.Gap(12), s.Radius(rowR), s.Align(s.Center)).Children(func() {
						title := it.title
						if it.isDir {
							title += "/"
						}
						ui.Text(title).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(navSize), s.TextColor(pal.fg), s.SingleLine(true), s.Ellipsis("…"))
						if it.meta != "" {
							ui.Text(it.meta).Style(s.MaxWidth(s.Percent(50)), s.Font(machine), s.FontSize(labelSize), s.TextColor(pal.faint), s.SingleLine(true), s.Ellipsis("…"))
						}
					})
				}
				if row.Valid() {
					kb.bindRow(i, row, pal.sunk)
					if it.thread != nil {
						row.ContextMenu(panelMenu(func(m *ui.Menu) {
							if it.archived {
								m.Item("Unarchive").OnClick(func() { a.unarchiveThread(*it.thread) })
							} else {
								a.threadMenu(m, *it.thread)
							}
						}))
					}
					onPress(row, func() { choose(it, clickSplit(row)) })
					continue
				}
				row = ui.Row().Key(fmt.Sprint(i)).Style(s.Width(s.Fill), s.Height(34), s.Padding(0, 10), s.Gap(10), s.Radius(soft), s.Align(s.Center)).Children(func() {
					// A conversation starts with its title: no mark leads it.
					if it.icon != nil {
						feather(it.icon, 14, pal.mute)
					}
					title, ink := it.title, pal.fg
					if it.isDir {
						title += "/"
					}
					if it.archived {
						ink = pal.meta
					}
					ui.Text(title).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(small), s.TextColor(ink), s.SingleLine(true))
					if it.meta != "" {
						// An open conversation's state is its words: needs you in red ink, working in amber.
						metaInk := pal.meta
						switch {
						case it.thread != nil:
						case it.asks:
							metaInk = pal.ruptureInk
						case it.live:
							metaInk = pal.amber
						}
						ui.Text(it.meta).Style(s.MaxWidth(s.Percent(42)), s.FontSize(labelSize+1), s.TextColor(metaInk), s.SingleLine(true))
					}
				})
				kb.bindRow(i, row, pal.fg.Alpha(0.16))
				if it.thread != nil {
					row.ContextMenu(panelMenu(func(m *ui.Menu) {
						if it.archived {
							m.Item("Unarchive").OnClick(func() { a.unarchiveThread(*it.thread) })
						} else {
							a.threadMenu(m, *it.thread)
						}
					}))
				}
				onPress(row, func() { choose(it, clickSplit(row)) })
			}
			if before != *pick && len(items) > 0 {
				kb.rows[*pick].ScrollIntoView(ui.ScrollIntoViewOptions{})
			}
		})
	})

	ui.DynamicOn(a.overlayRev, func(int) {
		if goTo && l.browsePeer == "" && !a.showArchived {
			return // the search panel has no footer
		}
		ui.Row().KeepFocus().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(6, 14, 10)).Children(func() {
			if l.browsePeer != "" {
				back := ui.Text("‹ Back").Style(s.FontSize(small), s.TextColor(pal.fg))
				onPress(back, func() { browse("", "") })
				ui.Text(a.machineLabel(l.browsePeer)+" · "+cmp.Or(tidy(l.browsePath), "/")).Style(s.Grow(1), s.Basis(0), s.FontSize(labelSize+1), s.TextColor(pal.meta), s.SingleLine(true))
				// + new opens an empty editor in the folder on screen, the caret in its text.
				onPress(linkElement("+ new", keys("N")).Key("files-new"), func() {
					peer, dir := l.browsePeer, l.browsePath
					a.closeLauncher()
					a.newDraft(peer, dir, "", "")
					a.bump()
				})
				return
			}
			if a.showArchived {
				onPress(ui.Text("‹ Back").Style(s.FontSize(small), s.TextColor(pal.fg)), func() { a.showArchived = false; change("") })
				return
			}
			help := "@ to find files · @shared: for shared files"
			if l.request != nil {
				help = "Tab to complete · " + ui.ShortcutText(ui.Alt, ui.KeyEnter) + " to split"
			}
			ui.Text(help).Style(s.Grow(1), s.Basis(0), s.FontSize(labelSize+1), s.TextColor(pal.meta), s.SingleLine(true))

		})
	})
}
