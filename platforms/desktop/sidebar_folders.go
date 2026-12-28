package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// folderDrag is the drag payload for reordering sidebar folders without triggering tile splits.
type folderDrag struct{ name string }

// sidebarFolders stores local folder metadata for grouping and ordering conversations in the Desktop sidebar.
type sidebarFolders struct {
	Folders   []string            `json:"folders,omitempty"`
	ByKey     map[string]string   `json:"by_key,omitempty"`
	Order     map[string][]string `json:"order,omitempty"` // per-folder custom conversation order
	Collapsed map[string]bool     `json:"collapsed,omitempty"`
}

func foldersFile() string {
	tf := tilesFile()
	if tf == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(tf), "folders.json")
}

func (a *app) ensureFolders() *sidebarFolders {
	if a.folders == nil {
		a.folders = &sidebarFolders{
			ByKey:     map[string]string{},
			Order:     map[string][]string{},
			Collapsed: map[string]bool{},
		}
	}
	if a.folders.ByKey == nil {
		a.folders.ByKey = map[string]string{}
	}
	if a.folders.Order == nil {
		a.folders.Order = map[string][]string{}
	}
	if a.folders.Collapsed == nil {
		a.folders.Collapsed = map[string]bool{}
	}
	return a.folders
}

func (a *app) loadFolders() {
	path := a.foldersPath
	if path == "" {
		path = foldersFile()
	}
	if path == "" {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var sf sidebarFolders
	if json.Unmarshal(b, &sf) != nil {
		return
	}
	a.folders = &sf
	a.ensureFolders()
}

func (a *app) saveFolders() {
	path := a.foldersPath
	if path == "" {
		path = foldersFile()
	}
	if path == "" {
		return
	}
	sf := a.ensureFolders()
	b, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

func (a *app) createFolder(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	sf := a.ensureFolders()
	if !slices.Contains(sf.Folders, name) {
		sf.Folders = append(sf.Folders, name)
		a.saveFolders()
	}
}

func (a *app) moveFolder(from, to string) {
	if from == "" || to == "" || from == to {
		return
	}
	sf := a.ensureFolders()
	src := slices.Index(sf.Folders, from)
	dst := slices.Index(sf.Folders, to)
	if src < 0 || dst < 0 || src == dst {
		return
	}
	sf.Folders = slices.Delete(sf.Folders, src, src+1)
	sf.Folders = slices.Insert(sf.Folders, dst, from)
	a.saveFolders()
}

func (a *app) renameFolder(oldName, newName string) {
	newName = strings.TrimSpace(newName)
	if newName == "" || newName == oldName {
		return
	}
	sf := a.ensureFolders()
	if slices.Contains(sf.Folders, newName) {
		// Merge into existing folder of the target name.
		sf.Folders = slices.DeleteFunc(sf.Folders, func(n string) bool { return n == oldName })
		sf.Order[newName] = append(sf.Order[newName], sf.Order[oldName]...)
	} else if i := slices.Index(sf.Folders, oldName); i >= 0 {
		sf.Folders[i] = newName
		if ord := sf.Order[oldName]; len(ord) > 0 {
			sf.Order[newName] = ord
		}
	}
	delete(sf.Order, oldName)
	for k, v := range sf.ByKey {
		if v == oldName {
			sf.ByKey[k] = newName
		}
	}
	if sf.Collapsed[oldName] {
		sf.Collapsed[newName] = true
	}
	delete(sf.Collapsed, oldName)
	a.saveFolders()
}

func (a *app) deleteFolder(name string) {
	sf := a.ensureFolders()
	sf.Folders = slices.DeleteFunc(sf.Folders, func(n string) bool { return n == name })
	for k, v := range sf.ByKey {
		if v == name {
			delete(sf.ByKey, k)
		}
	}
	delete(sf.Order, name)
	delete(sf.Collapsed, name)
	a.saveFolders()
}

func (a *app) removeFromOrderLocked(sf *sidebarFolders, folder, key string) {
	if folder == "" {
		return
	}
	ord := slices.DeleteFunc(sf.Order[folder], func(k string) bool { return k == key })
	if len(ord) == 0 {
		delete(sf.Order, folder)
	} else {
		sf.Order[folder] = ord
	}
}

func (a *app) setItemFolder(key, folder string) {
	if key == "" {
		return
	}
	sf := a.ensureFolders()
	prev := sf.ByKey[key]
	folder = strings.TrimSpace(folder)
	if prev != "" && prev != folder {
		a.removeFromOrderLocked(sf, prev, key)
	}
	if folder == "" {
		delete(sf.ByKey, key)
	} else {
		if !slices.Contains(sf.Folders, folder) {
			sf.Folders = append(sf.Folders, folder)
		}
		sf.ByKey[key] = folder
		if !slices.Contains(sf.Order[folder], key) {
			sf.Order[folder] = append([]string{key}, sf.Order[folder]...)
		}
	}
	a.saveFolders()
}

// moveItemToFolder places key into targetFolder right at beforeKey (or at the top when beforeKey == "").
func (a *app) moveItemToFolder(key, targetFolder, beforeKey string) {
	if key == "" || key == beforeKey {
		return
	}
	sf := a.ensureFolders()
	targetFolder = strings.TrimSpace(targetFolder)
	if targetFolder == "" {
		a.setItemFolder(key, "")
		return
	}
	if !slices.Contains(sf.Folders, targetFolder) {
		sf.Folders = append(sf.Folders, targetFolder)
	}
	if prev := sf.ByKey[key]; prev != "" && prev != targetFolder {
		a.removeFromOrderLocked(sf, prev, key)
	}
	sf.ByKey[key] = targetFolder

	// Seed order with any currently visible items in targetFolder so relative placement is exact.
	ord := slices.Clone(sf.Order[targetFolder])
	for _, k := range a.sbHeld {
		if k != key && sf.ByKey[k] == targetFolder && !slices.Contains(ord, k) {
			ord = append(ord, k)
		}
	}
	oldSrc := slices.Index(ord, key)
	oldDst := -1
	if beforeKey != "" {
		oldDst = slices.Index(ord, beforeKey)
	}
	if oldSrc >= 0 {
		ord = slices.Delete(ord, oldSrc, oldSrc+1)
	}
	at := 0
	if beforeKey != "" {
		if oldDst >= 0 {
			at = min(oldDst, len(ord))
		} else {
			at = len(ord)
		}
	}
	sf.Order[targetFolder] = slices.Insert(ord, at, key)
	a.saveFolders()
}

func (a *app) toggleFolder(name string) {
	sf := a.ensureFolders()
	if sf.Collapsed[name] {
		delete(sf.Collapsed, name)
	} else {
		sf.Collapsed[name] = true
	}
	a.saveFolders()
}

func (a *app) promptNewFolder(assignKey string) {
	a.rename = &renaming{
		title: "new folder",
		apply: func(name string) {
			a.createFolder(name)
			if assignKey != "" {
				a.setItemFolder(assignKey, name)
			}
		},
	}
}

func (a *app) promptRenameFolder(oldName string) {
	a.rename = &renaming{
		title: "rename folder",
		name:  oldName,
		apply: func(name string) { a.renameFolder(oldName, name) },
	}
}

func folderKey(it sbItem) string {
	if it.client != "" || it.group != "" || it.folderHead != "" || it.older > 0 {
		return ""
	}
	return cmp.Or(it.entry.Key, it.key)
}

func (a *app) carriedKey(v carried) string {
	if v.key != "" {
		return v.key
	}
	if v.tab == "" {
		return ""
	}
	for _, e := range a.o.home.Entries {
		if e.Tab == v.tab && e.Key != "" {
			return e.Key
		}
	}
	return "tab:" + v.tab
}

// withFolders partitions conversations assigned to local folders into collapsible folder sections
// at the top of the sidebar, leaving ungrouped conversations under their normal date labels.
func (a *app) withFolders(rows []sbItem, now time.Time) []sbItem {
	if a.folders == nil || (len(a.folders.Folders) == 0 && len(a.folders.ByKey) == 0) {
		return withGroups(rows, now)
	}
	sf := a.folders
	buckets := map[string][]sbItem{}
	var ungrouped []sbItem
	for _, it := range rows {
		fk := folderKey(it)
		name := sf.ByKey[fk]
		if name != "" && slices.Contains(sf.Folders, name) {
			it.inFolder = name
			buckets[name] = append(buckets[name], it)
		} else {
			ungrouped = append(ungrouped, it)
		}
	}
	out := make([]sbItem, 0, len(rows)+len(sf.Folders)+3)
	for _, name := range sf.Folders {
		items := buckets[name]
		if ord := sf.Order[name]; len(ord) > 0 && len(items) > 1 {
			rank := make(map[string]int, len(ord))
			for i, k := range ord {
				rank[k] = i + 1
			}
			slices.SortStableFunc(items, func(x, y sbItem) int {
				rx, ry := rank[folderKey(x)], rank[folderKey(y)]
				switch {
				case rx == 0 && ry == 0:
					return 0
				case rx == 0:
					return 1
				case ry == 0:
					return -1
				default:
					return cmp.Compare(rx, ry)
				}
			})
		}
		closed := sf.Collapsed[name]
		out = append(out, sbItem{
			key:          "folder:" + name,
			folderHead:   name,
			folderCount:  len(items),
			folderClosed: closed,
			first:        len(out) == 0,
		})
		if !closed {
			out = append(out, items...)
		}
	}
	return append(out, withGroups(ungrouped, now)...)
}

func (a *app) setDropTarget(id string, over bool) {
	if over {
		if a.folderDrop != id {
			a.folderDrop = id
			a.bump()
		}
	} else if a.folderDrop == id {
		a.folderDrop = ""
		a.bump()
	}
}

func (a *app) folderHeadRow(it sbItem) {
	pal := p()
	top := float32(10)
	if it.first {
		top = 4
	}
	chev := "down"
	if it.folderClosed {
		chev = "chevron"
	}
	dropID := "folder:" + it.folderHead
	row := ui.Row().Label("Folder "+it.folderHead).Role(ui.RoleButton).Style(
		s.Width(s.Fill), s.Padding(top, 8, 4, 6), s.Gap(5), s.Radius(rowR), s.Align(s.Center),
		s.Cursor(s.CursorPointer),
		s.Dynamic(func() s.Attr {
			_ = a.rev.Get()
			if a.folderDrop == dropID {
				return s.Of(s.Background(pal.onSide()))
			}
			return s.Of(s.Background(s.Transparent), s.Hover(s.Background(pal.sunk)))
		}),
		ui.Animate(&ui.Transition{Animation: hovering, Colors: true}),
	).DrawOver(func(pt *ui.Painter, r ui.Rect) {
		if a.folderDrop == dropID {
			pt.Fill(ui.Rect{X: r.X + 4, Y: r.Y, W: max(0, r.W-8), H: 2}, pal.active, 1)
		}
	}).Unselectable().Children(func() {
		icon(chev, 10, pal.faint)
		icon("folder", 12, pal.mute)
		ui.Text(it.folderHead).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(labelSize), s.FontWeight(s.Weight(medium)), s.TextColor(pal.mute), s.SingleLine(true), s.Ellipsis("…"))
		ui.Text(fmt.Sprintf("%d", it.folderCount)).Style(s.Font(machine), s.FontSize(labelSize), s.TextColor(pal.faint), s.SingleLine(true), s.NoShrink(true))
	})
	onPress(row, func() {
		a.toggleFolder(it.folderHead)
		a.bump()
	})
	// Dragging a folder reorders folders; dropping a conversation onto a folder moves it there.
	row.Drag(folderDrag{name: it.folderHead})
	row.OnDragOver(func(v folderDrag, over bool) {
		if v.name != it.folderHead {
			a.setDropTarget(dropID, over)
		}
	})
	row.OnDrop(func(v folderDrag, _ ui.Point) {
		a.folderDrop = ""
		a.moveFolder(v.name, it.folderHead)
		a.bump()
	})
	row.OnDragOver(func(v carried, over bool) {
		if a.carriedKey(v) != "" {
			a.setDropTarget(dropID, over)
		}
	})
	row.OnDrop(func(v carried, _ ui.Point) {
		a.folderDrop = ""
		if k := a.carriedKey(v); k != "" {
			a.moveItemToFolder(k, it.folderHead, "")
			a.bump()
		}
	})
	row.ContextMenu(panelMenu(func(m *ui.Menu) {
		m.Item("Rename folder…").OnClick(func() {
			a.promptRenameFolder(it.folderHead)
			a.bump()
		})
		m.Item("Delete folder").OnClick(func() {
			a.deleteFolder(it.folderHead)
			a.bump()
		})
	}))
}

func (a *app) attachRowDrop(row ui.Element, item *ui.Store[sbItem]) {
	dropID := "row:" + item.Peek().key
	row.DrawOver(func(pt *ui.Painter, r ui.Rect) {
		if a.folderDrop == dropID {
			pt.Fill(ui.Rect{X: r.X + 4, Y: r.Y, W: max(0, r.W-8), H: 2}, p().active, 1)
		}
	})
	row.OnDragOver(func(v carried, over bool) {
		it := item.Peek()
		k := a.carriedKey(v)
		if k == "" || k == folderKey(it) {
			return
		}
		if it.inFolder != "" || (a.folders != nil && a.folders.ByKey[k] != "") {
			a.setDropTarget(dropID, over)
		}
	})
	row.OnDrop(func(v carried, _ ui.Point) {
		a.folderDrop = ""
		it := item.Peek()
		k := a.carriedKey(v)
		if k == "" || k == folderKey(it) {
			return
		}
		if it.inFolder != "" {
			a.moveItemToFolder(k, it.inFolder, folderKey(it))
			a.bump()
		} else if a.folders != nil && a.folders.ByKey[k] != "" {
			a.setItemFolder(k, "")
			a.bump()
		}
	})
}

func (a *app) attachGroupDrop(head ui.Element, groupKey string) {
	dropID := "group:" + groupKey
	head.DrawOver(func(pt *ui.Painter, r ui.Rect) {
		if a.folderDrop == dropID {
			pt.Fill(ui.Rect{X: r.X + 4, Y: r.Y + r.H - 2, W: max(0, r.W-8), H: 2}, p().active, 1)
		}
	})
	head.OnDragOver(func(v carried, over bool) {
		if k := a.carriedKey(v); k != "" && a.folders != nil && a.folders.ByKey[k] != "" {
			a.setDropTarget(dropID, over)
		}
	})
	head.OnDrop(func(v carried, _ ui.Point) {
		a.folderDrop = ""
		if k := a.carriedKey(v); k != "" && a.folders != nil && a.folders.ByKey[k] != "" {
			a.setItemFolder(k, "")
			a.bump()
		}
	})
}

func (a *app) folderMenu(m *ui.Menu, key string) {
	if key == "" {
		return
	}
	sf := a.ensureFolders()
	cur := sf.ByKey[key]
	m.Submenu("Folder", func(sub *ui.Menu) {
		for _, name := range sf.Folders {
			n := name
			sub.Item(n).Checked(cur == n).OnClick(func() {
				if cur == n {
					a.setItemFolder(key, "")
				} else {
					a.setItemFolder(key, n)
				}
				a.bump()
			})
		}
		if len(sf.Folders) > 0 {
			sub.Separator()
		}
		if cur != "" {
			sub.Item("Remove from folder").OnClick(func() {
				a.setItemFolder(key, "")
				a.bump()
			})
		}
		sub.Item("New folder…").OnClick(func() {
			a.promptNewFolder(key)
			a.bump()
		})
	})
}
