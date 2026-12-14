package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// tile is a part of the window, as a tiling window manager cuts it: two tiles, side by side or one
// above the other, or a tile showing a conversation (Home for none) or the terminal where one runs.
// Both hands work it: the keys (⌘D, ⌘⇧D, ⌘W, ⌘[ ⌘], ⌘=, ⌘J) and the pointer (a thread or a tile
// dropped on a tile's side or middle, dividers dragged, a tile's bar and its menu).
type tile struct {
	a, b  *tile
	below bool    // b under a rather than beside it
	share float32 // a's percentage of the room
	room  float32 // that room's width (height below), as last drawn

	tab      string   // a tile's conversation, "" for Home
	tabs     []string // the conversations open in it, as its tabs, in order
	shell    bool     // the tile shows tab's terminal
	at       ui.Element
	modelAt  ui.Element // its prompt box's model and place, which their popovers open out of
	whereAt  ui.Element
	boxAt    ui.Element         // its prompt box
	listAt   ui.Element         // its transcript or Home, for wheel routing in split panes
	draft    *ui.Signal[string] // an empty split must not share Home's editor
	starting string             // peer supplying this pane's first tab
	tabsW    float32            // the room its tabs had, as last drawn
	over     string             // the side a drag over it would drop on
	shown    string             // the side its drop preview shows, as it fades
	width    float32            // as last drawn
	height   float32
	showing  [2]any    // what it shows, conversation and terminal or not
	since    time.Time // since when
}

// workspace is a top-level tab in the window's single Top Bar. A normal unsplit tab is a
// workspace whose root is a single leaf; splitting a tab splits ONLY that workspace's root.
type workspace struct {
	id     string
	root   *tile
	active *tile
}

// match is a tile's identity across layouts: a tile moving between splits glides from where it was.
type match struct{ t *tile }

// carried is what a drag carries: an open conversation, a thread to open, a tile to move, or a workspace tab.
type carried struct {
	tab, key string
	tile     *tile
	ws       int // 1-based workspace index when dragging a top-level workspace tab
}

func (a *app) newWorkspace(root *tile) *workspace {
	a.wsSeq++
	act := root
	if act != nil && !act.leaf() {
		act = act.tiles(nil)[0]
	}
	return &workspace{
		id:     "ws-" + strconv.Itoa(a.wsSeq),
		root:   root,
		active: act,
	}
}

// syncWorkspace keeps the active workspace's root and active tile in sync with a.root / a.active.
func (a *app) syncWorkspace() {
	if !a.home && a.activeWS >= 0 && a.activeWS < len(a.workspaces) {
		ws := a.workspaces[a.activeWS]
		ws.root = a.root
		ws.active = a.active
	}
}

// moveTab reorders conversation tab id to index to in Mitosis view and keeps Desktop's
// Arc-style workspace tab bar in the exact same order.
func (a *app) moveTab(id string, to int) {
	if id == "" || len(a.o.state.Tabs) < 2 {
		return
	}
	from := -1
	for i, t := range a.o.state.Tabs {
		if t.ID == id {
			from = i
			break
		}
	}
	if from < 0 {
		return
	}
	to = min(max(to, 0), len(a.o.state.Tabs)-1)
	if from == to {
		return
	}
	// Optimistic local tab order update + send canonical "move" intent to Mitosis view.
	moved := a.o.state.Tabs[from]
	tabs := append([]Tab(nil), a.o.state.Tabs[:from]...)
	tabs = append(tabs, a.o.state.Tabs[from+1:]...)
	tabs = append(tabs[:to], append([]Tab{moved}, tabs[to:]...)...)
	a.o.state.Tabs = tabs
	a.o.send("move", "tab", id, "to", to)

	// Keep the workspace hosting id aligned with the new tab order.
	wsHasTab := func(ws *workspace, tabID string) bool {
		if ws == nil || ws.root == nil {
			return false
		}
		for _, leaf := range ws.root.tiles(nil) {
			if leaf.tab == tabID {
				return true
			}
		}
		return false
	}
	wsFrom := -1
	for i, ws := range a.workspaces {
		if wsHasTab(ws, id) {
			wsFrom = i
			break
		}
	}
	if wsFrom >= 0 && len(a.workspaces) > 1 {
		a.syncWorkspace()
		activePtr := (*workspace)(nil)
		if !a.home && a.activeWS >= 0 && a.activeWS < len(a.workspaces) {
			activePtr = a.workspaces[a.activeWS]
		}
		ws := a.workspaces[wsFrom]
		wss := append([]*workspace(nil), a.workspaces[:wsFrom]...)
		wss = append(wss, a.workspaces[wsFrom+1:]...)
		wsTo := min(max(to, 0), len(wss))
		wss = append(wss[:wsTo], append([]*workspace{ws}, wss[wsTo:]...)...)
		a.workspaces = wss
		if activePtr != nil {
			for i, w := range a.workspaces {
				if w == activePtr {
					a.activeWS = i
					break
				}
			}
		}
		a.saveTiles()
	}
}

// scrollActiveTabIntoView scrolls the active workspace tab into view in the horizontal Top Bar strip.
func (a *app) scrollActiveTabIntoView() {
	if a.home || a.activeWS < 0 || a.activeWS >= len(a.workspaces) {
		return
	}
	id := a.workspaces[a.activeWS].id
	if el, ok := a.wsTabEls[id]; ok && el.Valid() {
		el.ScrollIntoView(ui.ScrollIntoViewOptions{})
		a.wsLastScrolledID = id
	} else {
		a.wsLastScrolledID = ""
	}
}

// activateWorkspace switches the active workspace state to workspace i, preserving the previous
// workspace's split tree and persisting the tile layout. Returns false if i is out of range.
func (a *app) activateWorkspace(i int) bool {
	if i < 0 || i >= len(a.workspaces) {
		return false
	}
	a.syncWorkspace()
	a.home = false
	a.activeWS = i
	ws := a.workspaces[i]
	a.root = ws.root
	if ws.active == nil || !a.contains(ws.active) {
		ws.active = a.root.tiles(nil)[0]
	}
	a.active = ws.active
	a.tab = a.active.tab
	a.zoomed = nil
	a.overview = false
	a.stack, a.fresh = nil, nil
	a.scrollActiveTabIntoView()
	a.syncShownTabs()
	a.saveTiles()
	return true
}

// selectWorkspace switches the window to workspace i, preserving the previous workspace's split tree.
func (a *app) selectWorkspace(i int, focusPrompt bool) {
	if !a.activateWorkspace(i) {
		return
	}
	if focusPrompt {
		a.focus++
	}
	a.syncCarouselScroll(i+1, false)
}

// activateHome switches app state to Home (ORB) without triggering a carousel scroll.
func (a *app) activateHome(focusPrompt bool) {
	a.syncWorkspace()
	a.home = true
	if a.homeTile == nil {
		a.homeTile = &tile{}
	}
	a.root = a.homeTile
	a.active = a.homeTile
	a.tab = ""
	a.zoomed = nil
	a.overview = false
	a.stack, a.fresh = nil, nil
	if focusPrompt {
		a.focus++
	}
	a.syncShownTabs()
	a.saveTiles()
}

// showHome switches the window to Home (ORB), preserving all workspaces' split trees and
// gliding smoothly to rail slot 0 when the carousel is active.
func (a *app) showHome(focusPrompt bool) {
	a.activateHome(focusPrompt)
	a.syncCarouselScroll(0, false)
}

// workspaceOf finds the workspace index and leaf tile showing tab (non-shell), or (-1, nil).
func (a *app) workspaceOf(tab string) (int, *tile) {
	if tab == "" {
		return -1, nil
	}
	for i, ws := range a.workspaces {
		for _, t := range ws.root.tiles(nil) {
			if !t.shell && t.tab == tab {
				return i, t
			}
		}
	}
	return -1, nil
}

// reorderWorkspace moves workspace from index `from` to index `to`, keeping activeWS aligned.
func (a *app) reorderWorkspace(from, to int) {
	a.wsDragOverID = ""
	a.wsDragAfter = false
	if from < 0 || from >= len(a.workspaces) || to < 0 || to >= len(a.workspaces) || from == to {
		return
	}
	var activePtr *workspace
	if !a.home && a.activeWS >= 0 && a.activeWS < len(a.workspaces) {
		activePtr = a.workspaces[a.activeWS]
	}
	ws := a.workspaces[from]
	a.workspaces = slices.Delete(a.workspaces, from, from+1)
	if to > len(a.workspaces) {
		to = len(a.workspaces)
	}
	a.workspaces = slices.Insert(a.workspaces, to, ws)
	if activePtr != nil {
		if idx := slices.Index(a.workspaces, activePtr); idx >= 0 {
			a.activeWS = idx
		}
	}
	a.scrollActiveTabIntoView()
	if a.o != nil && len(a.o.state.Tabs) > 1 {
		ordered := a.orderedTabs()
		if len(ordered) == len(a.o.state.Tabs) {
			a.o.state.Tabs = ordered
			for _, pane := range ws.root.tiles(nil) {
				if !pane.shell && pane.tab != "" && !isClientTab(pane.tab) {
					if idx := slices.IndexFunc(ordered, func(t Tab) bool { return t.ID == pane.tab }); idx >= 0 {
						a.o.send("move", "tab", pane.tab, "to", idx)
					}
					break
				}
			}
		}
	}
	a.saveTiles()
}

// closeWorkspacePane closes a single pane inside workspace i (un-splitting cleanly; closing the
// last pane removes the workspace).
func (a *app) closeWorkspacePane(i int, target *tile) {
	if i < 0 || i >= len(a.workspaces) || target == nil {
		return
	}
	if !target.shell && target.tab != "" {
		a.close(target.tab)
		return
	}
	wasHome := a.home
	prevWS := a.activeWS
	if wasHome || prevWS != i {
		a.selectWorkspace(i, false)
	}
	a.unsplit(target)
	if wasHome && len(a.workspaces) > 0 {
		a.showHome(false)
	}
}

func (p *tile) leaf() bool { return p == nil || p.a == nil }

// tiles lists the tiles under p, in reading order.
func (p *tile) tiles(out []*tile) []*tile {
	if p == nil {
		return out
	}
	if p.leaf() {
		return append(out, p)
	}
	return p.b.tiles(p.a.tiles(out))
}

// count is how many tiles p lines up in the direction of a split below or beside.
func (p *tile) count(below bool) int {
	if p == nil {
		return 0
	}
	if p.leaf() || p.below != below {
		return 1
	}
	return p.a.count(below) + p.b.count(below)
}

// even shares the room so that the tiles in a line are as wide (or as tall) as each other: in
// every line under p with all, else in p's own.
func (p *tile) even(all bool) {
	if p.leaf() {
		return
	}
	n, m := p.a.count(p.below), p.b.count(p.below)
	p.share = 100 * float32(n) / float32(n+m)
	for _, k := range []*tile{p.a, p.b} {
		if all || !k.leaf() && k.below == p.below {
			k.even(all)
		}
	}
}

// parent is the split holding x, nil for the root.
func (a *app) parent(x *tile) *tile {
	var find func(p *tile) *tile
	find = func(p *tile) *tile {
		if p.leaf() {
			return nil
		}
		if p.a == x || p.b == x {
			return p
		}
		if f := find(p.a); f != nil {
			return f
		}
		return find(p.b)
	}
	return find(a.root)
}

// reshape lets the tiles glide to their new places for a moment: between changes, a divider
// dragged moves them at once.
func (a *app) reshape() { a.morph = time.Now().Add(400 * time.Millisecond) }

// zoom shows x alone, filling the tiles' room, or the layout again (⌘⇧↩).
func (a *app) zoom(x *tile) {
	if a.zoomed == x {
		x = nil
	}
	a.zoomed = x
	a.reshape()
}

// replace puts n where x is in the layout.
func (a *app) replace(x, n *tile) {
	a.reshape()
	a.zoomed = nil
	switch p := a.parent(x); {
	case p == nil:
		a.root = n
	case p.a == x:
		p.a = n
	default:
		p.b = n
	}
	a.syncWorkspace()
}

// split puts n on a side of x (left, right, top, bottom), sharing x's room evenly, and focuses it;
// a line with no room for another tile says so instead.
func (a *app) split(x *tile, side string, n *tile) {
	below := side == "top" || side == "bottom"
	if !a.fits(x, below) {
		a.say("No room for another tile · close one, or split the other way")
		return
	}
	a.insert(x, side, n)
}

// insert is split once the room is known to be there.
func (a *app) insert(x *tile, side string, n *tile) {
	below := side == "top" || side == "bottom"
	s := &tile{a: x, b: n, below: below, share: 50}
	if side == "left" || side == "top" {
		s.a, s.b = n, x
	}
	a.replace(x, s)
	// A new tile takes its share of its line, as in a tiling window manager.
	line := s
	for p := a.parent(line); p != nil && p.below == s.below; p = a.parent(p) {
		line = p
	}
	line.even(false)
	a.activate(n)
	a.focus++
}

// fits reports whether x's line (beside it, or below) has room for another tile.
func (a *app) fits(x *tile, below bool) bool {
	line := x
	for p := a.parent(line); p != nil && p.below == below; p = a.parent(p) {
		line = p
	}
	room := line.room
	if line.leaf() {
		room = map[bool]float32{true: x.height, false: x.width}[below]
	}
	return room == 0 || room/float32(line.count(below)+1) >= least[below]
}

// least is the room a tile keeps: a column of text wide, and (below) a few lines of its
// conversation over its prompt box.
var least = map[bool]float32{true: 240, false: 300}

// inLine reports whether y shares x's line of tiles beside it (or below).
func (a *app) inLine(y, x *tile, below bool) bool {
	line := x
	for p := a.parent(line); p != nil && p.below == below; p = a.parent(p) {
		line = p
	}
	for _, t := range line.tiles(nil) {
		if t == y {
			return true
		}
	}
	return false
}

// newSession shows Home in the focused tile, as a browser's new tab: its tabs stay open.
func (a *app) newSession() { a.show("") }

// tabsTile is the tile that takes a conversation opened without one: the focused tile, or the
// first that is not a terminal.
func (a *app) tabsTile() *tile {
	if !a.active.shell {
		return a.active
	}
	for _, t := range a.root.tiles(nil) {
		if !t.shell {
			return t
		}
	}
	return a.active
}

// own makes tab one of x's tabs, and the one it shows; a tab is in one tile only, and a tile it
// leaves without tabs goes, as a group whose last tab is dragged out.
func (a *app) own(x *tile, tab string) {
	// If tab lives in another workspace, remove it from that workspace first so it is never duplicated.
	for i := len(a.workspaces) - 1; i >= 0; i-- {
		ws := a.workspaces[i]
		if !a.home && i == a.activeWS {
			continue
		}
		for _, t := range ws.root.tiles(nil) {
			if t.shell || t.tab != tab {
				continue
			}
			a.removeFromWorkspace(i, t)
			break
		}
	}
	for _, t := range a.root.tiles(nil) {
		if t == x || t.shell || t.tab != tab && !slices.Contains(t.tabs, tab) {
			continue
		}
		a.drop(t, tab)
		if t.tab == tab {
			t.tab = ""
		}
		if len(t.tabs) == 0 && !a.root.leaf() {
			a.remove(t)
		}
	}
	if !slices.Contains(x.tabs, tab) {
		x.tabs = append(x.tabs, tab)
	}
	x.tab = tab
	a.syncWorkspace()
}

// removeFromWorkspace removes leaf target from workspace i without disturbing the active workspace.
func (a *app) removeFromWorkspace(i int, target *tile) {
	if i < 0 || i >= len(a.workspaces) || target == nil {
		return
	}
	ws := a.workspaces[i]
	if ws.root == target {
		a.workspaces = slices.Delete(a.workspaces, i, i+1)
		if !a.home && a.activeWS > i {
			a.activeWS--
		}
		return
	}
	// Remove target from ws.root tree.
	var findParent func(p *tile) *tile
	findParent = func(p *tile) *tile {
		if p.leaf() {
			return nil
		}
		if p.a == target || p.b == target {
			return p
		}
		if f := findParent(p.a); f != nil {
			return f
		}
		return findParent(p.b)
	}
	p := findParent(ws.root)
	if p == nil {
		return
	}
	other := p.a
	if other == target {
		other = p.b
	}
	if p == ws.root {
		ws.root = other
	} else {
		var replaceIn func(cur *tile)
		replaceIn = func(cur *tile) {
			if cur.leaf() {
				return
			}
			if cur.a == p {
				cur.a = other
				return
			}
			if cur.b == p {
				cur.b = other
				return
			}
			replaceIn(cur.a)
			replaceIn(cur.b)
		}
		replaceIn(ws.root)
	}
	if ws.active == target {
		ws.active = ws.root.tiles(nil)[0]
	}
}

// drop takes tab out of x's tabs; showing it, x shows its neighbour, Home after the last.
func (a *app) drop(x *tile, tab string) {
	at := slices.Index(x.tabs, tab)
	if at < 0 {
		return
	}
	x.tabs = slices.Delete(x.tabs, at, at+1)
	if x.tab == tab {
		x.tab = ""
		if len(x.tabs) > 0 {
			x.tab = x.tabs[min(at, len(x.tabs)-1)]
		}
	}
}

// A launch can finish after a focus change, reorder or close. Only the original
// empty pane can claim it. Otherwise syncTabs keeps it available in the background.
func (a *app) fillSplit(pane *tile, id string) {
	if i, _ := a.workspaceOf(id); i >= 0 || pane.tab != "" || pane.shell {
		return
	}
	for _, ws := range a.workspaces {
		if !slices.Contains(ws.root.tiles(nil), pane) {
			continue
		}
		a.listing = time.Now().Add(5 * time.Second)
		pane.tab, pane.tabs = id, []string{id}
		if pane.draft != nil {
			a.drafts[id] = pane.draft.Peek()
			pane.draft = nil
		}
		if a.active == pane {
			a.tab = id
			a.focus++
		}
		a.saveTiles()
		return
	}
}

// syncTabs keeps the workspaces in sync with the conversations the view has open: one closed
// elsewhere goes, one opened elsewhere (the phone, a thread opened) gets its own workspace tab.
func (a *app) syncTabs() {
	// Bootstrap a workspace if a caller/test initialized a.root directly without workspaces.
	if len(a.workspaces) == 0 && !a.home && a.root != nil && (!a.root.leaf() || a.root.tab != "") {
		ws := a.newWorkspace(a.root)
		if a.active != nil {
			ws.active = a.active
		}
		a.workspaces = []*workspace{ws}
		a.activeWS = 0
	}
	listed := map[string]bool{}
	for _, t := range a.o.state.Tabs {
		listed[t.ID] = true
	}
	wait := time.Now().Before(a.listing) // a tab just opened shows before the view lists it
	held := map[string]bool{}
	starting := map[string]bool{}

	for i := len(a.workspaces) - 1; i >= 0; i-- {
		ws := a.workspaces[i]
		for _, x := range ws.root.tiles(nil) {
			if x.shell {
				if x.tab != "" && !isClientTab(x.tab) && !listed[x.tab] && !wait {
					a.removeFromWorkspace(i, x)
				}
				continue
			}
			if x.tab == "" {
				if x.starting != "" {
					starting[x.starting] = true
				}
				continue
			}
			if isClientTab(x.tab) {
				if held[x.tab] {
					a.removeFromWorkspace(i, x)
				} else {
					held[x.tab] = true
				}
				continue
			}
			if held[x.tab] || (!listed[x.tab] && !wait) {
				a.removeFromWorkspace(i, x)
			} else {
				held[x.tab] = true
			}
		}
	}

	// Ensure activeWS / a.root / a.active remain valid after any workspace removals.
	if !a.home {
		if len(a.workspaces) == 0 {
			a.home = true
			a.root = &tile{}
			a.active = a.root
			a.tab = ""
		} else {
			if a.activeWS < 0 || a.activeWS >= len(a.workspaces) {
				a.activeWS = len(a.workspaces) - 1
			}
			ws := a.workspaces[a.activeWS]
			a.root = ws.root
			if ws.active == nil || !a.contains(ws.active) {
				ws.active = a.root.tiles(nil)[0]
			}
			a.active = ws.active
		}
	}

	for id := range a.gone {
		if !listed[id] {
			delete(a.gone, id) // the view closed it too
		}
	}
	// The view can announce a new conversation one frame before replying to start.
	for _, t := range a.o.state.Tabs {
		if !starting[t.Peer] && !held[t.ID] && !a.gone[t.ID] {
			leaf := &tile{tab: t.ID, tabs: []string{t.ID}}
			a.workspaces = append(a.workspaces, a.newWorkspace(leaf))
			held[t.ID] = true
		}
	}
	if a.active != nil {
		a.tab = a.active.tab
	}
}

// unsplit closes x: a terminal shown in its conversation's place gives it back, any other tile goes.
func (a *app) unsplit(x *tile) {
	if x.shell && a.showing(x.tab) == nil {
		x.shell = false // a terminal shown in its conversation's place gives it back
		a.activate(x)
		return
	}
	a.remove(x)
}

// detachPane extracts a single pane out of a split workspace into its own standalone top-level tab
// inserted right after wsIdx, without closing the conversation or disturbing the remaining panes.
func (a *app) detachPane(wsIdx int, pane *tile) {
	if wsIdx < 0 || wsIdx >= len(a.workspaces) || pane == nil {
		return
	}
	a.syncWorkspace()
	ws := a.workspaces[wsIdx]
	panes := ws.root.tiles(nil)
	if len(panes) <= 1 || !slices.Contains(panes, pane) {
		return
	}
	a.removeFromWorkspace(wsIdx, pane)
	// Keep a.root / a.active aligned with the pruned workspace before selectWorkspace calls syncWorkspace.
	if !a.home && a.activeWS == wsIdx {
		a.root = ws.root
		a.active = ws.active
	}
	leaf := &tile{tab: pane.tab, tabs: slices.Clone(pane.tabs), shell: pane.shell}
	if len(leaf.tabs) == 0 && leaf.tab != "" {
		leaf.tabs = []string{leaf.tab}
	}
	newWS := a.newWorkspace(leaf)
	insertAt := min(wsIdx+1, len(a.workspaces))
	a.workspaces = slices.Insert(a.workspaces, insertAt, newWS)
	a.carouselTarget = -1
	a.selectWorkspace(insertAt, true)
	a.reshape()
}

// unsplitWorkspace separates every pane in split workspace wsIdx into its own standalone top-level tab.
func (a *app) unsplitWorkspace(wsIdx int) {
	if wsIdx < 0 || wsIdx >= len(a.workspaces) {
		return
	}
	a.syncWorkspace()
	ws := a.workspaces[wsIdx]
	panes := ws.root.tiles(nil)
	if len(panes) <= 1 {
		return
	}
	focusOffset := 0
	created := make([]*workspace, 0, len(panes))
	for i, pane := range panes {
		if pane == ws.active || (!a.home && a.activeWS == wsIdx && pane == a.active) {
			focusOffset = i
		}
		leaf := &tile{tab: pane.tab, tabs: slices.Clone(pane.tabs), shell: pane.shell}
		if len(leaf.tabs) == 0 && leaf.tab != "" {
			leaf.tabs = []string{leaf.tab}
		}
		created = append(created, a.newWorkspace(leaf))
	}
	a.workspaces = slices.Replace(a.workspaces, wsIdx, wsIdx+1, created...)
	a.carouselTarget = -1
	if !a.home {
		if a.activeWS == wsIdx {
			// Prevent selectWorkspace's syncWorkspace() from overwriting created[0] with the old split root.
			a.activeWS = -1
			a.selectWorkspace(wsIdx+focusOffset, true)
		} else if a.activeWS > wsIdx {
			a.activeWS += len(created) - 1
		}
	}
	a.reshape()
}

// remove takes x out of the layout, its sibling taking its room; closing the last pane of a
// workspace closes that workspace (or turns Home when no workspaces are used).
func (a *app) remove(x *tile) {
	p := a.parent(x)
	if p == nil {
		if !a.home && a.activeWS >= 0 && a.activeWS < len(a.workspaces) {
			a.workspaces = slices.Delete(a.workspaces, a.activeWS, a.activeWS+1)
			if len(a.workspaces) > 0 {
				a.activeWS = min(a.activeWS, len(a.workspaces)-1)
				ws := a.workspaces[a.activeWS]
				a.root = ws.root
				if ws.active == nil || !a.contains(ws.active) {
					ws.active = a.root.tiles(nil)[0]
				}
				a.active = ws.active
				a.tab = a.active.tab
				a.zoomed = nil
			} else {
				a.showHome(false)
			}
			return
		}
		x.tab, x.shell = "", false
		a.activate(x)
		return
	}
	other := p.a
	if other == x {
		other = p.b
	}
	a.replace(p, other)
	// Its line shares the room it leaves, as a split takes its share.
	if q := a.parent(other); q != nil && q.below == p.below {
		for r := a.parent(q); r != nil && r.below == p.below; r = a.parent(r) {
			q = r
		}
		q.even(false)
	} else if !other.leaf() && other.below == p.below {
		other.even(false)
	}
	if a.active == x {
		a.activate(other.tiles(nil)[0])
	}
	a.syncWorkspace()
}

// activate makes x the tile the keys act on; a zoom moves to it.
func (a *app) activate(x *tile) {
	a.active = x
	a.tab = x.tab
	a.saveTiles()
	if a.zoomed != nil && a.zoomed != x {
		a.zoomed = x
		a.reshape()
	}
}

// showing is the tile showing a conversation (not its terminal), nil when none does.
func (a *app) showing(tab string) *tile {
	for _, t := range a.root.tiles(nil) {
		if t.tab == tab && !t.shell {
			return t
		}
	}
	return nil
}

// place shows tab in x, or (side not "middle") in a new tile on that side of x. A conversation
// shows once: a tile already showing it gives way.
func (a *app) place(x *tile, side, tab string, shell bool) {
	if x.tab == tab && x.shell == shell && tab != "" && len(x.tabs) < 2 {
		a.activate(x) // dropped beside the tile showing it alone: it is there already
		return
	}
	if below := side == "top" || side == "bottom"; side != "middle" && !a.fits(x, below) {
		a.split(x, side, nil) // says there is no room, and changes nothing
		return
	}
	if tab != "" {
		// A tab just opened shows before the view lists it, as show waits for it.
		a.listing = time.Now().Add(5 * time.Second)
		for _, t := range a.root.tiles(nil) {
			if t != x && t.tab == tab && t.shell && shell {
				a.unsplit(t)
			}
		}
	}
	if side == "middle" {
		a.activate(x)
		if shell {
			x.tab, x.shell = tab, true
		} else if tab != "" {
			a.own(x, tab)
		}
		a.activate(x)
		a.reshape()
		return
	}
	n := &tile{tab: tab, shell: shell}
	a.split(x, side, n)
	if a.contains(n) && !shell && tab != "" {
		a.own(n, tab)
	}
	if a.home && !a.root.leaf() {
		ws := a.newWorkspace(a.root)
		ws.active = a.active
		a.workspaces = append(a.workspaces, ws)
		a.activeWS = len(a.workspaces) - 1
		a.home = false
	}
}

// terminalOf toggles the tile of tab's terminal, under the tile showing it (⌘J, >_).
func (a *app) terminalOf(tab string) {
	for _, t := range a.root.tiles(nil) {
		if t.tab == tab && t.shell {
			if a.showing(tab) == nil {
				t.shell = false // shown in its conversation's place: the conversation comes back
				a.activate(t)
			} else {
				a.unsplit(t)
			}
			return
		}
	}
	x := a.showing(tab)
	if x == nil {
		x = a.active
	}
	// A tile too short for a terminal under it shows the terminal in its place.
	if !a.fits(x, true) {
		x.tab, x.shell = tab, true
		a.activate(x)
		a.say("The terminal shows in its conversation's place · " + keys("J") + " brings it back")
		return
	}
	s := &tile{a: x, b: &tile{tab: tab, shell: true}, below: true, share: 65}
	a.replace(x, s)
	a.activate(s.b)
}

// hasTerminal reports whether tab's terminal shows in a tile.
func (a *app) hasTerminal(tab string) bool {
	for _, t := range a.root.tiles(nil) {
		if t.tab == tab && t.shell {
			return true
		}
	}
	return false
}

// cycle moves the focus to the next tile, or the previous one.
func (a *app) cycle(by int) {
	all := a.root.tiles(nil)
	for i, t := range all {
		if t == a.active {
			a.focus++ // its prompt box takes the keys
			a.activate(all[(i+by+len(all))%len(all)])
			return
		}
	}
}

// dropped applies what a drag left on a side of x.
func (a *app) dropped(x *tile, side string, v carried) {
	switch {
	case v.tile != nil:
		if v.tile == x {
			return
		}
		// A tile that cannot go there stays where it was; one moving along its own line frees its place.
		if below := side == "top" || side == "bottom"; side != "middle" && !a.fits(x, below) && !a.inLine(v.tile, x, below) {
			a.split(x, side, nil)
			return
		}
		a.remove(v.tile)
		if side == "middle" {
			x.tabs = append(x.tabs, v.tile.tabs...) // its tabs join this tile's
			a.place(x, side, v.tile.tab, v.tile.shell)
		} else {
			// The room was there before it left; the widths say so again only next frame.
			a.insert(x, side, &tile{tab: v.tile.tab, shell: v.tile.shell, tabs: v.tile.tabs})
		}
	case v.tab != "":
		a.place(x, side, v.tab, false)
	case v.key != "":
		if below := side == "top" || side == "bottom"; side != "middle" && !a.fits(x, below) {
			a.split(x, side, nil)
			return
		}
		then(a.o, func(r struct{ Tab string }, err error) {
			if err != nil {
				a.say(err.Error())
			} else if r.Tab != "" && a.contains(x) {
				a.place(x, side, r.Tab, false)
			}
		}, "open", "key", v.key)
	}
}

// onScreen is what the conversations draw: the zoomed tile alone, or the whole layout.
func (a *app) onScreen() *tile {
	if a.zoomed != nil && a.contains(a.zoomed) {
		return a.zoomed
	}
	return a.root
}

func (a *app) contains(x *tile) bool {
	for _, t := range a.root.tiles(nil) {
		if t == x {
			return true
		}
	}
	return false
}

// layout draws x, splits as dividers the pointer drags; corner is whether x reaches the window's
// top right, where its controls are.
func (a *app) layout(x *tile, corner, left bool) {
	if x == nil {
		if a.home {
			a.homeScreen()
		}
		return
	}
	if !x.leaf() {
		// No tile gets smaller than least while the room allows.
		if lo, hi := 100*least[x.below]*float32(x.a.count(x.below))/x.room, 100-100*least[x.below]*float32(x.b.count(x.below))/x.room; x.room > 0 && lo < hi {
			x.share = min(max(x.share, lo), hi)
		}
		first := func() { a.layout(x.a, corner && x.below, left) }
		second := func() { a.layout(x.b, corner && !x.below, left && x.below) }
		split := ui.SplitPercent
		if x.below {
			split = ui.SplitVerticalPercent
		}
		shareSig := ui.NewSignal(x.share)
		ui.Watch(shareSig.Get, func(v, _ float32) {
			if x.share != v {
				x.share = v
				a.saveTiles()
			}
		})
		split(shareSig, first, second).Style(style.Width(style.Fill), style.Height(style.Fill)).DrawOver(func(_ *ui.Painter, r ui.Rect) { x.room = map[bool]float32{true: r.H, false: r.W}[x.below] })
		return
	}
	a.building, a.corner, a.left = x, corner, left
	a.narrow, a.tight = x.width > 0 && x.width < 560, x.width > 0 && x.width < 400
	// A click into a tile focuses it; until a focus asked for is taken, the keys are still elsewhere.
	if !a.carouselNeighbor && x.at.FocusWithin() && a.active != x && a.focus == a.focused {
		a.activate(x)
	}
	o, pal := a.o, p()
	wsRoot := a.root
	if a.carouselRoot != nil {
		wsRoot = a.carouselRoot
	}
	many := wsRoot != nil && !wsRoot.leaf() && a.zoomed == nil
	// It glides from where it was as the layout changes, and fades in as it opens or shows another
	// conversation.
	glide := ui.Transition{Match: match{x}, Position: true, Size: true, Animation: ui.Animation{Duration: time.Millisecond}}
	if time.Now().Before(a.morph) {
		glide.Animation = moving
	}
	e := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.bg), ui.Animate(&glide)).Ref(&x.at)
	if !a.carouselNeighbor && many {
		tileRef := x
		e.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && a.active != tileRef {
				a.activate(tileRef)
				a.bump()
			}
		})
	}
	if !a.carouselNeighbor && many && x != a.active {
		// Split panes outlive Settings, including those in the centered carousel card.
		e.Style(style.Opacity(a.inactiveOpacity))
	}
	// What it switched to comes in under its bar, which stays: from the side of the tab it leaves
	// (Home left of every tab), a fade alone for a terminal in place. Only once it showed
	// something, and never for a key.
	a.entering = style.Of()
	if x.showing != [2]any{x.tab, x.shell} || x.since.IsZero() {
		slide := float32(0)
		if was, _ := x.showing[0].(string); was != x.tab {
			slide = map[bool]float32{true: 6, false: -6}[slices.Index(x.tabs, x.tab) > slices.Index(x.tabs, was)]
		}
		if !x.since.IsZero() {
			a.entering = style.Of(style.Enter(style.X(slide)), ui.Animate(&ui.Transition{Animation: switching, Pose: true}))
		}
		x.showing, x.since = [2]any{x.tab, x.shell}, time.Now()
	}
	e.Children(func() {
		t := o.tab(x.tab)
		switch {
		case isFileTab(x.tab):
			a.filePane(x.tab, x)
		case isTermTab(x.tab):
			a.termPane(x.tab, x)
		case t != nil && x.shell:
			a.terminal(t, x)
		case t != nil:
			a.chat(t)
		case x.tab != "":
			// A conversation the view has not listed yet: `orb app` is starting, or it just opened.
			ui.Column().Style(style.Grow(1), style.Width(style.Fill)).Children(func() { a.pending() })
		default:
			a.homeScreen()
		}
		if !a.carouselNeighbor && a.dragging {
			a.zones(x)
		}
	})
	if !a.carouselNeighbor && x.over != "" {
		x.shown = x.over
	}
	focus := map[bool]float32{true: 1}[!a.carouselNeighbor && many && a.active == x]
	drop := map[bool]float32{true: 1}[x.over != ""]
	x.over = ""
	e.DrawOver(func(pt *ui.Painter, r ui.Rect) {
		x.width, x.height = r.W, r.H
		// The focused tile's subtle top edge accent.
		if focus > 0 {
			pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1.5}, pal.fg.Alpha(0.65*focus), 0)
		}
		// Where a drop would put what is dragged: this half, or the whole tile.
		h := r
		switch x.shown {
		case "":
			return
		case "left":
			h.W /= 2
		case "right":
			h.X, h.W = h.X+h.W/2, h.W/2
		case "top":
			h.H /= 2
		case "bottom":
			h.Y, h.H = h.Y+h.H/2, h.H/2
		}
		pt.Fill(h, rupture.Alpha(0.08*drop), 0)
		pt.Border(h, rupture.Alpha(0.6*drop), 1, 0)
	})
}

// zones are the parts of a tile's body a drag drops on while it lasts:
// a side opens a tile there, the middle shows what is dragged in this one.
func (a *app) zones(x *tile) {
	ui.Box().Key("zones").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Bottom(0)).Children(func() {
		for _, z := range [...]struct {
			side       string
			l, t, w, h float32
		}{
			{"middle", 25, 25, 50, 50}, {"left", 0, 0, 25, 100}, {"right", 75, 0, 25, 100}, {"top", 25, 0, 50, 25}, {"bottom", 25, 75, 50, 25},
		} {
			side := z.side
			e := ui.Box().Key(side).Style(style.Position(style.Absolute), style.Left(style.Percent(z.l)), style.Top(style.Percent(z.t)), style.Width(style.Percent(z.w)), style.Height(style.Percent(z.h)))
			e.OnDragOver(func(_ carried, over bool) {
				if over {
					x.over = side
					a.bump()
				}
			})
			e.OnDrop(func(v carried, _ ui.Point) {
				a.dropped(x, side, v)
				a.bump()
			})
		}
	})
}

// appendTileLayoutItems appends the shared split, zoom, even-out, and close-tile actions to a menu.
func (a *app) appendTileLayoutItems(m *ui.Menu, x *tile, many bool) {
	m.Item("Split right").Shortcut(cmd, ui.KeyD).OnClick(func() {
		a.split(x, "right", &tile{})
		a.bump()
	})
	m.Item("Split down").Shortcut(cmd|ui.Shift, ui.KeyD).OnClick(func() {
		a.split(x, "bottom", &tile{})
		a.bump()
	})
	if many {
		m.Separator()
		if !a.home && a.activeWS >= 0 && a.activeWS < len(a.workspaces) {
			wsIdx := a.activeWS
			m.Item("Move to own tab").Shortcut(cmd|ui.Shift, ui.KeyU).OnClick(func() {
				a.detachPane(wsIdx, x)
				a.bump()
			})
			m.Item("Separate all tabs").OnClick(func() {
				a.unsplitWorkspace(wsIdx)
				a.bump()
			})
			m.Separator()
		}
		zoomLabel := "Zoom tile"
		if a.zoomed == x {
			zoomLabel = "Back to tiles"
		}
		m.Item(zoomLabel).Shortcut(cmd|ui.Shift, ui.KeyEnter).OnClick(func() {
			a.zoom(x)
			a.bump()
		})
		m.Item("Even out tiles").Shortcut(cmd|ui.Ctrl, ui.KeyEqual).OnClick(func() {
			a.root.even(true)
			a.reshape()
			a.bump()
		})
		m.Item("Close tile").Shortcut(cmd|ui.Shift, ui.KeyW).OnClick(func() {
			a.unsplit(x)
			a.bump()
		})
	}
}

// tileTools is one compact split/layout button in a tile's bar opening a menu of all split and
// tile actions with their keyboard shortcuts, keeping the tab strip spacious.
func (a *app) tileTools() {
	x, pal := a.building, p()
	if x == nil || a.tools {
		return
	}
	a.tools = true
	many := !a.root.leaf()
	btn := hover(ui.Row().Key("tile-menu").Style(style.Width(28), style.Height(28), style.Radius(6), style.NoShrink(true), style.Justify(style.Center), style.Align(style.Center)), pal.hover)
	btn.Children(func() {
		ui.Box().Style(style.Width(12), style.Height(10)).Draw(func(pt *ui.Painter, r ui.Rect) {
			ink := pal.meta
			if many && a.zoomed == x {
				ink = pal.fg
			}
			pt.Border(r, ink, 1.2, 1.5)
			pt.Fill(ui.Rect{X: r.X + r.W/2 - 0.6, Y: r.Y, W: 1.2, H: r.H}, ink, 0)
		})
	})
	btn.Tooltip("Split & layout  " + keys("D")).Menu(func(m *ui.Menu) {
		a.activate(x)
		a.appendTileLayoutItems(m, x, many)
		if len(a.o.state.Tabs) > 0 {
			m.Separator()
			m.Item("Overview grid").Shortcut(cmd, ui.KeyG).OnClick(func() {
				a.overview = !a.overview
				a.pinchScale = 1
				a.bump()
			})
		}
	})
}

// tileMenu is the rest on its bar's menu: its conversation's terminal, the layout, closing the
// tile or its conversation; each with its keys, as the tooltips have them.
func (a *app) tileMenu(bar ui.Element) {
	x := a.building
	if x == nil {
		return
	}
	many := !a.root.leaf()
	bar.ContextMenu(func(m *ui.Menu) {
		a.activate(x) // the menu acts on its tile, which the keys then follow
		a.appendTileLayoutItems(m, x, many)
		if x.tab != "" && !x.shell {
			m.Separator()
			m.Item("Terminal").Shortcut(cmd, ui.KeyJ).OnClick(func() {
				a.terminalOf(x.tab)
				a.bump()
			})
		}
		if t := a.o.tab(x.tab); t != nil && !x.shell {
			m.Item("Rename…").OnClick(func() {
				a.renameTab(*t)
				a.bump()
			})
			m.Separator()
			m.Item("Close conversation").OnClick(func() {
				a.close(x.tab)
				a.bump()
			})
		}
	})
}

// carry makes e drag v, and says so to the tiles, which then show where it would drop.
func (a *app) carry(e ui.Element, v carried) {
	if v.tile != nil && a.root.leaf() {
		return // a lone tile has nowhere to go
	}
	e.Drag(v)
}

// kept is a tile as the next launch brings it back: conversations by their tab ids, which the view
// keeps across launches.
type kept struct {
	A, B   *kept    `json:",omitempty"`
	Below  bool     `json:",omitempty"`
	Share  float32  `json:",omitempty"`
	Tab    string   `json:",omitempty"`
	Tabs   []string `json:",omitempty"`
	Shell  bool     `json:",omitempty"`
	Active bool     `json:",omitempty"`
}

func keepTile(x, active *tile) *kept {
	if x.leaf() {
		var savedTabs []string
		for _, id := range x.tabs {
			if !isTermTab(id) {
				savedTabs = append(savedTabs, id)
			}
		}
		savedTab := x.tab
		if isTermTab(savedTab) {
			savedTab = ""
			if len(savedTabs) > 0 {
				savedTab = savedTabs[0]
			}
		}
		return &kept{Tab: savedTab, Tabs: savedTabs, Shell: x.shell, Active: x == active}
	}
	return &kept{A: keepTile(x.a, active), B: keepTile(x.b, active), Below: x.below, Share: x.share}
}

func (a *app) bringBack(k *kept) *tile {
	if k.A == nil || k.B == nil {
		x := &tile{tab: k.Tab, tabs: k.Tabs, shell: k.Shell}
		if k.Active {
			a.active = x
		}
		return x
	}
	return &tile{a: a.bringBack(k.A), b: a.bringBack(k.B), below: k.Below, share: k.Share}
}

// tilesFile is where the layout waits for the next launch.
func tilesFile() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "tiles.json")
}

// keptLayout persists all Arc-style workspaces and which one is active.
type keptLayout struct {
	Workspaces []*kept `json:"workspaces,omitempty"`
	ActiveWS   int     `json:"active_ws,omitempty"`
	Home       bool    `json:"home,omitempty"`
}

// loadTiles brings back the last launch's workspaces, or a lone Home screen without one.
func (a *app) loadTiles() {
	a.root = &tile{}
	a.active = a.root
	a.home = true
	a.workspaces = nil
	a.activeWS = -1
	if b, err := os.ReadFile(tilesFile()); err == nil {
		var kl keptLayout
		if json.Unmarshal(b, &kl) == nil && len(kl.Workspaces) > 0 {
			for _, kw := range kl.Workspaces {
				a.active = nil
				r := a.bringBack(kw)
				ws := a.newWorkspace(r)
				if a.active != nil {
					ws.active = a.active
				}
				a.workspaces = append(a.workspaces, ws)
			}
			if !kl.Home && kl.ActiveWS >= 0 && kl.ActiveWS < len(a.workspaces) {
				a.selectWorkspace(kl.ActiveWS, false)
			} else {
				a.showHome(false)
			}
		} else {
			var k kept
			if json.Unmarshal(b, &k) == nil && (k.Tab != "" || k.A != nil) {
				a.active = nil
				r := a.bringBack(&k)
				ws := a.newWorkspace(r)
				if a.active != nil {
					ws.active = a.active
				}
				a.workspaces = []*workspace{ws}
				a.selectWorkspace(0, false)
			}
		}
	}
	if a.active == nil || !a.contains(a.active) {
		a.active = a.root.tiles(nil)[0]
	}
	a.tab = a.active.tab
	a.focus++ // the focused tile's prompt box takes the keys, not the last one drawn
}

// Delay both encoding and disk I/O until after the workspace glide. Selection
// during loadTiles runs before the view is mounted and needs no write-back.
func (a *app) saveTiles() {
	a.syncWorkspace()
	if a.tileClock == nil {
		return
	}
	if a.cancelTileSave != nil {
		a.cancelTileSave()
	}
	a.cancelTileSave = a.tileClock.After(200*time.Millisecond, a.flushTiles)
}

func (a *app) flushTiles() {
	if a.cancelTileSave == nil {
		return
	}
	a.cancelTileSave()
	a.cancelTileSave = nil
	a.syncWorkspace()
	kl := keptLayout{
		ActiveWS: a.activeWS,
		Home:     a.home,
	}
	for _, ws := range a.workspaces {
		kl.Workspaces = append(kl.Workspaces, keepTile(ws.root, ws.active))
	}
	b, err := json.Marshal(kl)
	if err == nil && !bytes.Equal(b, a.savedTiles) && os.WriteFile(tilesFile(), b, 0o600) == nil {
		a.savedTiles = b
	}
}
