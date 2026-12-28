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

// folderDrag reorders sidebar folders without triggering main-pane tile splits.
type folderDrag struct{ name string }

type sidebarFolder struct {
	Name      string   `json:"name"`
	Items     []string `json:"items,omitempty"`
	Collapsed bool     `json:"collapsed,omitempty"`
}

var foldersFile = func() string {
	if tf := tilesFile(); tf != "" {
		return filepath.Join(filepath.Dir(tf), "folders.json")
	}
	return ""
}

func (a *app) folderIndex(name string) int {
	return slices.IndexFunc(a.folders, func(f sidebarFolder) bool { return f.Name == name })
}

func (a *app) folderOfKey(key string) string {
	for _, f := range a.folders {
		if slices.Contains(f.Items, key) {
			return f.Name
		}
	}
	return ""
}

func (a *app) editFolders(fn func()) {
	fn()
	if path := foldersFile(); path != "" {
		if b, err := json.MarshalIndent(a.folders, "", "  "); err == nil {
			_ = os.MkdirAll(filepath.Dir(path), 0o700)
			if tmp := path + ".tmp"; os.WriteFile(tmp, b, 0o600) == nil {
				_ = os.Rename(tmp, path)
			}
		}
	}
}

func (a *app) loadFolders() {
	if b, err := os.ReadFile(foldersFile()); err == nil {
		var folders []sidebarFolder
		if json.Unmarshal(b, &folders) == nil {
			a.folders = folders
		}
	}
}

func (a *app) createFolder(name string) {
	if name = strings.TrimSpace(name); name != "" && a.folderIndex(name) < 0 {
		a.editFolders(func() { a.folders = append(a.folders, sidebarFolder{Name: name}) })
	}
}

func (a *app) moveFolder(from, to string) {
	src, dst := a.folderIndex(from), a.folderIndex(to)
	if src < 0 || dst < 0 || src == dst {
		return
	}
	a.editFolders(func() {
		f := a.folders[src]
		a.folders = slices.Insert(slices.Delete(a.folders, src, src+1), dst, f)
	})
}

func (a *app) renameFolder(oldName, newName string) {
	if newName = strings.TrimSpace(newName); newName == "" || newName == oldName {
		return
	}
	a.editFolders(func() {
		src := a.folderIndex(oldName)
		if src < 0 {
			return
		}
		if dst := a.folderIndex(newName); dst >= 0 {
			for _, k := range a.folders[src].Items {
				if !slices.Contains(a.folders[dst].Items, k) {
					a.folders[dst].Items = append(a.folders[dst].Items, k)
				}
			}
			a.folders[dst].Collapsed = a.folders[dst].Collapsed || a.folders[src].Collapsed
			a.folders = slices.Delete(a.folders, src, src+1)
			return
		}
		a.folders[src].Name = newName
	})
}

func (a *app) deleteFolder(name string) {
	a.editFolders(func() {
		a.folders = slices.DeleteFunc(a.folders, func(f sidebarFolder) bool { return f.Name == name })
	})
}

// moveItemToFolder assigns key to folder (or removes it when folder == "") and places it at
// beforeKey (or at the top of folder when beforeKey == "").
func (a *app) moveItemToFolder(key, folder, beforeKey string) {
	if key == "" || key == beforeKey {
		return
	}
	folder = strings.TrimSpace(folder)
	a.editFolders(func() {
		for i := range a.folders {
			if a.folders[i].Name != folder {
				a.folders[i].Items = slices.DeleteFunc(a.folders[i].Items, func(k string) bool { return k == key })
			}
		}
		if folder == "" {
			return
		}
		i := a.folderIndex(folder)
		if i < 0 {
			a.folders = append(a.folders, sidebarFolder{Name: folder})
			i = len(a.folders) - 1
		}
		items := a.folders[i].Items
		src, dst := slices.Index(items, key), -1
		if beforeKey != "" {
			dst = slices.Index(items, beforeKey)
		}
		if src >= 0 {
			items = slices.Delete(items, src, src+1)
		}
		at := 0
		if beforeKey != "" {
			if dst >= 0 {
				at = min(dst, len(items))
			} else {
				at = len(items)
			}
		}
		a.folders[i].Items = slices.Insert(items, at, key)
	})
}

func (a *app) remapFolderKey(oldKey, newKey string) {
	if oldKey == "" || newKey == "" || oldKey == newKey || a.folderOfKey(oldKey) == "" {
		return
	}
	a.editFolders(func() {
		for i := range a.folders {
			if idx := slices.Index(a.folders[i].Items, oldKey); idx >= 0 {
				if slices.Contains(a.folders[i].Items, newKey) {
					a.folders[i].Items = slices.Delete(a.folders[i].Items, idx, idx+1)
				} else {
					a.folders[i].Items[idx] = newKey
				}
			}
		}
	})
}

func (a *app) promptNewFolder(assignKey string) {
	a.rename = &renaming{title: "new folder", apply: func(name string) {
		a.createFolder(name)
		if assignKey != "" {
			a.moveItemToFolder(assignKey, name, "")
		}
	}}
}

// normalizeFolderKey gives unstored instances (i:<session>) the same stable identity as stored
// threads (t:<machine>|<session>) so folder membership survives persistence.
func normalizeFolderKey(key, machine string) string {
	if id, ok := strings.CutPrefix(key, "i:"); ok && machine != "" {
		return "t:" + machine + "|" + id
	}
	return key
}

func folderKey(it sbItem) string {
	if it.client != "" || it.group != "" || it.folderHead != "" || it.older > 0 {
		return ""
	}
	return normalizeFolderKey(cmp.Or(it.entry.Key, it.key), cmp.Or(it.entry.Machine, it.machine))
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
			return normalizeFolderKey(e.Key, e.Machine)
		}
	}
	return "tab:" + v.tab
}

func (a *app) withFolders(rows []sbItem, now time.Time) []sbItem {
	if len(a.folders) == 0 {
		return withGroups(rows, now)
	}
	byKey := make(map[string]sbItem, len(rows))
	for _, it := range rows {
		if k := folderKey(it); k != "" {
			if it.tab != "" && k != "tab:"+it.tab {
				a.remapFolderKey("tab:"+it.tab, k)
			}
			byKey[k] = it
		}
	}
	out := make([]sbItem, 0, len(rows)+len(a.folders)+3)
	claimed := make(map[string]bool)
	for _, f := range a.folders {
		var items []sbItem
		for _, k := range f.Items {
			if it, ok := byKey[k]; ok && !claimed[k] {
				claimed[k] = true
				it.inFolder = f.Name
				items = append(items, it)
			}
		}
		out = append(out, sbItem{key: "folder:" + f.Name, folderHead: f.Name, folderCount: len(items), folderClosed: f.Collapsed, first: len(out) == 0})
		if !f.Collapsed {
			out = append(out, items...)
		}
	}
	var ungrouped []sbItem
	for _, it := range rows {
		if !claimed[folderKey(it)] {
			ungrouped = append(ungrouped, it)
		}
	}
	return append(out, withGroups(ungrouped, now)...)
}

func (a *app) setDropTarget(id string, over bool) {
	next := a.folderDrop
	if over {
		next = id
	} else if a.folderDrop == id {
		next = ""
	}
	if next != a.folderDrop {
		a.folderDrop = next
		a.bump()
	}
}

func (a *app) folderHeadRow(it sbItem) {
	pal, top, chev := p(), float32(14), "down"
	if it.first {
		top = 6
	}
	if it.folderClosed {
		chev = "chevron"
	}
	dropID := "folder:" + it.folderHead
	ui.Column().Style(s.Width(s.Fill), s.Padding(top-4, 0, 2, 0)).Children(func() {
		row := ui.Row().Label("Folder "+it.folderHead).Role(ui.RoleButton).Style(
			s.Width(s.Fill), s.Padding(4, 8, 4, 8), s.Gap(6), s.Radius(rowR), s.Align(s.Center), s.Cursor(s.CursorPointer),
			s.Dynamic(func() s.Attr {
				_ = a.rev.Get()
				if a.folderDrop == dropID {
					return s.Of(s.Background(pal.sunk))
				}
				return s.Of(s.Background(s.Transparent), s.Hover(s.Background(pal.onSide())))
			}),
			ui.Animate(&ui.Transition{Animation: hovering, Colors: true}),
		).Unselectable().Children(func() {
			ui.Text(it.folderHead).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(labelSize), s.TextColor(pal.faint), s.SingleLine(true), s.Ellipsis("…"))
			ui.Text(fmt.Sprintf("%d", it.folderCount)).Style(s.Font(machine), s.FontSize(labelSize), s.TextColor(pal.faint), s.SingleLine(true), s.NoShrink(true))
			icon(chev, 10, pal.faint)
		})
		onPress(row, func() {
			if i := a.folderIndex(it.folderHead); i >= 0 {
				a.editFolders(func() { a.folders[i].Collapsed = !a.folders[i].Collapsed })
				a.bump()
			}
		})
		row.Drag(folderDrag{name: it.folderHead})
		row.OnDragOver(func(v folderDrag, over bool) {
			if v.name != it.folderHead {
				a.setDropTarget(dropID, over)
			}
		})
		row.OnDrop(func(v folderDrag, _ ui.Point) { a.folderDrop = ""; a.moveFolder(v.name, it.folderHead); a.bump() })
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
				a.rename = &renaming{title: "rename folder", name: it.folderHead, apply: func(name string) { a.renameFolder(it.folderHead, name) }}
				a.bump()
			})
			m.Item("Delete folder").OnClick(func() { a.deleteFolder(it.folderHead); a.bump() })
		}))
	})
}

func (a *app) attachRowDrop(row ui.Element, item *ui.Store[sbItem]) {
	dropID := "row:" + item.Peek().key
	row.Style(s.Dynamic(func() s.Attr {
		_ = a.rev.Get()
		if a.folderDrop == dropID {
			return s.Of(s.Background(p().onSide()))
		}
		return s.Of()
	}))
	row.OnDragOver(func(v carried, over bool) {
		it, k := item.Peek(), a.carriedKey(v)
		if k != "" && k != folderKey(it) && (it.inFolder != "" || a.folderOfKey(k) != "") {
			a.setDropTarget(dropID, over)
		}
	})
	row.OnDrop(func(v carried, _ ui.Point) {
		a.folderDrop = ""
		it, k := item.Peek(), a.carriedKey(v)
		if k == "" || k == folderKey(it) {
			return
		}
		if it.inFolder != "" {
			a.moveItemToFolder(k, it.inFolder, folderKey(it))
			a.bump()
		} else if a.folderOfKey(k) != "" {
			a.moveItemToFolder(k, "", "")
			a.bump()
		}
	})
}

func (a *app) attachUngroupDrop(el ui.Element, id string) {
	dropID := "ungroup:" + id
	el.Style(s.Radius(rowR), s.Dynamic(func() s.Attr {
		_ = a.rev.Get()
		if a.folderDrop == dropID {
			return s.Of(s.Background(p().onSide()))
		}
		return s.Of()
	}))
	el.OnDragOver(func(v carried, over bool) {
		if k := a.carriedKey(v); k != "" && a.folderOfKey(k) != "" {
			a.setDropTarget(dropID, over)
		}
	})
	el.OnDrop(func(v carried, _ ui.Point) {
		a.folderDrop = ""
		if k := a.carriedKey(v); k != "" && a.folderOfKey(k) != "" {
			a.moveItemToFolder(k, "", "")
			a.bump()
		}
	})
}

func (a *app) folderMenu(m *ui.Menu, key string) {
	if key == "" {
		return
	}
	cur := a.folderOfKey(key)
	m.Submenu("Folder", func(sub *ui.Menu) {
		for _, f := range a.folders {
			name := f.Name
			sub.Item(name).Checked(cur == name).OnClick(func() {
				if cur == name {
					a.moveItemToFolder(key, "", "")
				} else {
					a.moveItemToFolder(key, name, "")
				}
				a.bump()
			})
		}
		if len(a.folders) > 0 {
			sub.Separator()
		}
		if cur != "" {
			sub.Item("Remove from folder").OnClick(func() { a.moveItemToFolder(key, "", ""); a.bump() })
		}
		sub.Item("New folder…").OnClick(func() { a.promptNewFolder(key); a.bump() })
	})
}
