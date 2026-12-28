package main

import (
	"cmp"
	"fmt"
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

func (a *app) folderAt(name string) int {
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

func (a *app) moveFolder(from, to string) {
	if src, dst := a.folderAt(from), a.folderAt(to); src >= 0 && dst >= 0 && src != dst {
		f := a.folders[src]
		a.folders = slices.Insert(slices.Delete(a.folders, src, src+1), dst, f)
		a.saveTiles()
	}
}

func (a *app) renameFolder(oldName, newName string) {
	newName = strings.TrimSpace(newName)
	src := a.folderAt(oldName)
	if newName == "" || newName == oldName || src < 0 {
		return
	}
	if dst := a.folderAt(newName); dst >= 0 {
		for _, k := range a.folders[src].Items {
			if !slices.Contains(a.folders[dst].Items, k) {
				a.folders[dst].Items = append(a.folders[dst].Items, k)
			}
		}
		a.folders[dst].Collapsed = a.folders[dst].Collapsed || a.folders[src].Collapsed
		a.folders = slices.Delete(a.folders, src, src+1)
	} else {
		a.folders[src].Name = newName
	}
	a.saveTiles()
}

// moveItemToFolder assigns key to folder (or removes it when folder == "") and places it at
// beforeKey (or at the top of folder when beforeKey == "").
func (a *app) moveItemToFolder(key, folder, beforeKey string) {
	if key == "" || key == beforeKey {
		return
	}
	folder = strings.TrimSpace(folder)
	for i := range a.folders {
		if a.folders[i].Name != folder {
			a.folders[i].Items = slices.DeleteFunc(a.folders[i].Items, func(k string) bool { return k == key })
		}
	}
	if folder != "" {
		i := a.folderAt(folder)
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
	}
	a.saveTiles()
}

// normalizeFolderKey gives unstored instances (i:<session>) the same identity as stored threads.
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
	if isClientTab(v.tab) || isClientTab(v.key) {
		return ""
	}
	if a.o != nil {
		for _, e := range a.o.home.Entries {
			if (v.key != "" && e.Key == v.key) || (v.tab != "" && e.Tab == v.tab) {
				return normalizeFolderKey(e.Key, e.Machine)
			}
		}
	}
	if v.key != "" {
		return v.key
	}
	if v.tab != "" {
		return "tab:" + v.tab
	}
	return ""
}

func (a *app) withFolders(rows []sbItem, now time.Time) []sbItem {
	if len(a.folders) == 0 {
		return withGroups(rows, now)
	}
	byKey, remapped := make(map[string]sbItem, len(rows)), false
	for _, it := range rows {
		k := folderKey(it)
		if k == "" {
			continue
		}
		if old := "tab:" + it.tab; it.tab != "" && k != old {
			for i := range a.folders {
				if idx := slices.Index(a.folders[i].Items, old); idx >= 0 {
					if slices.Contains(a.folders[i].Items, k) {
						a.folders[i].Items = slices.Delete(a.folders[i].Items, idx, idx+1)
					} else {
						a.folders[i].Items[idx] = k
					}
					remapped = true
				}
			}
		}
		byKey[k] = it
	}
	if remapped {
		a.saveTiles()
	}
	out, claimed := make([]sbItem, 0, len(rows)+len(a.folders)+3), make(map[string]bool)
	for _, f := range a.folders {
		var items []sbItem
		for _, k := range f.Items {
			if it, ok := byKey[k]; ok && !claimed[k] {
				claimed[k], it.inFolder = true, f.Name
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

func (a *app) setDrop(id string, over bool) {
	if over && a.folderDrop != id {
		a.folderDrop = id
		a.bump()
	} else if !over && a.folderDrop == id {
		a.folderDrop = ""
		a.bump()
	}
}

func (a *app) onDropCarried(el ui.Element, id string, bg func() s.Color, accept func(string) bool, drop func(string)) {
	if bg != nil {
		el.Style(s.Dynamic(func() s.Attr {
			_ = a.rev.Get()
			if a.folderDrop == id {
				return s.Of(s.Background(bg()))
			}
			return s.Of()
		}))
	}
	el.OnDragOver(func(v carried, over bool) {
		if !over {
			a.setDrop(id, false)
		} else if k := a.carriedKey(v); k != "" && accept(k) {
			a.setDrop(id, true)
		}
	})
	el.OnDrop(func(v carried, _ ui.Point) {
		a.folderDrop = ""
		if k := a.carriedKey(v); k != "" && accept(k) {
			drop(k)
			a.bump()
		}
	})
}

func (a *app) folderHeadRow(it sbItem) {
	pal, top, chev, dropID := p(), float32(14), "down", "folder:"+it.folderHead
	if it.first {
		top = 6
	}
	if it.folderClosed {
		chev = "chevron"
	}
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
			if i := a.folderAt(it.folderHead); i >= 0 {
				a.folders[i].Collapsed = !a.folders[i].Collapsed
				a.saveTiles()
				a.bump()
			}
		})
		row.Drag(folderDrag{name: it.folderHead})
		row.OnDragOver(func(v folderDrag, over bool) {
			if v.name != it.folderHead {
				a.setDrop(dropID, over)
			}
		})
		row.OnDrop(func(v folderDrag, _ ui.Point) { a.folderDrop = ""; a.moveFolder(v.name, it.folderHead); a.bump() })
		a.onDropCarried(row, dropID, nil, func(string) bool { return true }, func(k string) { a.moveItemToFolder(k, it.folderHead, "") })
		row.ContextMenu(panelMenu(func(m *ui.Menu) {
			m.Item("Rename folder…").OnClick(func() {
				a.rename = &renaming{title: "rename folder", name: it.folderHead, apply: func(name string) { a.renameFolder(it.folderHead, name) }}
				a.bump()
			})
			m.Item("Delete folder").OnClick(func() {
				a.folders = slices.DeleteFunc(a.folders, func(f sidebarFolder) bool { return f.Name == it.folderHead })
				a.saveTiles()
				a.bump()
			})
		}))
	})
}

func (a *app) attachRowDrop(row ui.Element, item *ui.Store[sbItem]) {
	a.onDropCarried(row, "row:"+item.Peek().key, func() s.Color { return p().onSide() },
		func(k string) bool {
			it := item.Peek()
			return k != folderKey(it) && (it.inFolder != "" || a.folderOfKey(k) != "")
		},
		func(k string) {
			if it := item.Peek(); it.inFolder != "" {
				a.moveItemToFolder(k, it.inFolder, folderKey(it))
			} else {
				a.moveItemToFolder(k, "", "")
			}
		})
}

func (a *app) attachUngroupDrop(el ui.Element, id string) {
	el.Style(s.Radius(rowR))
	a.onDropCarried(el, "ungroup:"+id, func() s.Color { return p().onSide() },
		func(k string) bool { return a.folderOfKey(k) != "" },
		func(k string) { a.moveItemToFolder(k, "", "") })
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

func (a *app) promptNewFolder(assignKey string) {
	a.rename = &renaming{title: "new folder", apply: func(name string) {
		if name = strings.TrimSpace(name); name != "" {
			if a.folderAt(name) < 0 {
				a.folders = append(a.folders, sidebarFolder{Name: name})
				a.saveTiles()
			}
			a.moveItemToFolder(assignKey, name, "")
		}
	}}
}
