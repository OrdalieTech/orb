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

// sidebarFolders stores local folder metadata for grouping conversations in the Desktop sidebar.
type sidebarFolders struct {
	Folders   []string          `json:"folders,omitempty"`
	ByKey     map[string]string `json:"by_key,omitempty"`
	Collapsed map[string]bool   `json:"collapsed,omitempty"`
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
			Collapsed: map[string]bool{},
		}
	}
	if a.folders.ByKey == nil {
		a.folders.ByKey = map[string]string{}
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

func (a *app) renameFolder(oldName, newName string) {
	newName = strings.TrimSpace(newName)
	if newName == "" || newName == oldName {
		return
	}
	sf := a.ensureFolders()
	if slices.Contains(sf.Folders, newName) {
		// Merge into existing folder of the target name.
		sf.Folders = slices.DeleteFunc(sf.Folders, func(n string) bool { return n == oldName })
	} else if i := slices.Index(sf.Folders, oldName); i >= 0 {
		sf.Folders[i] = newName
	}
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
	delete(sf.Collapsed, name)
	a.saveFolders()
}

func (a *app) setItemFolder(key, folder string) {
	if key == "" {
		return
	}
	sf := a.ensureFolders()
	folder = strings.TrimSpace(folder)
	if folder == "" {
		delete(sf.ByKey, key)
	} else {
		if !slices.Contains(sf.Folders, folder) {
			sf.Folders = append(sf.Folders, folder)
		}
		sf.ByKey[key] = folder
	}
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
	row := ui.Row().Label("Folder "+it.folderHead).Role(ui.RoleButton).Style(
		s.Width(s.Fill), s.Padding(top, 8, 4, 6), s.Gap(5), s.Radius(rowR), s.Align(s.Center),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(pal.sunk)),
		ui.Animate(&ui.Transition{Animation: hovering, Colors: true}),
	).Unselectable().Children(func() {
		icon(chev, 10, pal.faint)
		icon("folder", 12, pal.mute)
		ui.Text(it.folderHead).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(labelSize), s.FontWeight(s.Weight(medium)), s.TextColor(pal.mute), s.SingleLine(true), s.Ellipsis("…"))
		ui.Text(fmt.Sprintf("%d", it.folderCount)).Style(s.Font(machine), s.FontSize(labelSize), s.TextColor(pal.faint), s.SingleLine(true), s.NoShrink(true))
	})
	onPress(row, func() {
		a.toggleFolder(it.folderHead)
		a.bump()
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
