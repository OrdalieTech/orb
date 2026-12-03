package main

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
)

type shortcutEntry struct {
	keys []string
	desc string
}

type shortcutGroup struct {
	title string
	items []shortcutEntry
}

func desktopShortcuts() []shortcutGroup {
	mod := "Ctrl"
	opt := "Alt"
	if runtime.GOOS == "darwin" {
		mod = "⌘"
		opt = "⌥"
	}
	return []shortcutGroup{
		{
			title: "Workspace & tabs",
			items: []shortcutEntry{
				{[]string{mod, "T"}, "New tab launcher (chat, file, shared pack, terminal)"},
				{[]string{mod, "K"}, "Command palette & fuzzy file finder"},
				{[]string{mod, "W"}, "Close active pane or tab"},
				{[]string{mod, "⇧", "T"}, "Reopen last closed tab"},
				{[]string{mod, "1–9"}, "Jump to tab 1–8 or last tab (⌘' for 4 on AZERTY)"},
				{[]string{"⇧", "← / →"}, "Previous / next workspace tab"},
				{[]string{mod, "G"}, "Agent overview grid"},
				{[]string{mod, ","}, "Settings"},
			},
		},
		{
			title: "Splits & files",
			items: []shortcutEntry{
				{[]string{mod, "D"}, "Split right inside active tab"},
				{[]string{mod, "⇧", "D"}, "Split down inside active tab"},
				{[]string{mod, "[ / ]"}, "Focus previous / next pane in split"},
				{[]string{mod, "⇧", "↩"}, "Zoom / restore active split pane"},
				{[]string{opt, "Click"}, "Open file, link, or thread in right split"},
				{[]string{opt, "⇧", "Click"}, "Open file, link, or thread in bottom split"},
				{[]string{mod, "S"}, "Save open file"},
				{[]string{"Tab"}, "Autocomplete path in launcher or @file in prompt"},
			},
		},
		{
			title: "Conversation",
			items: []shortcutEntry{
				{[]string{mod, "L"}, "Quote selected text (or focus prompt)"},
				{[]string{"↑"}, "Edit last user message (when prompt is empty)"},
				{[]string{"Enter"}, "Send message or steer active turn"},
				{[]string{"⇧", "Enter"}, "Insert newline"},
				{[]string{"⌃", "M"}, "Model & reasoning selector"},
				{[]string{"⇧", "Tab"}, "Cycle reasoning level"},
				{[]string{"⌃", "O"}, "Expand / collapse tool outputs"},
				{[]string{mod, "."}, "Stop running turn"},
			},
		},
		{
			title: "Terminals & view",
			items: []shortcutEntry{
				{[]string{mod, "J"}, "Toggle conversation terminal"},
				{[]string{mod, "+ / − / 0"}, "Zoom in / out / reset"},
				{[]string{mod, "R"}, "Rename active conversation"},
				{[]string{mod, "⇧", "C"}, "Copy last answer"},
				{[]string{"?", "/", mod + "/"}, "Toggle keyboard shortcuts"},
				{[]string{"Esc"}, "Close sheet or stop turn"},
			},
		},
	}
}

func (a *app) shortcutGroups() []shortcutGroup {
	if a.o == nil || len(a.o.state.Actions) == 0 {
		return desktopShortcuts()
	}
	var groups []shortcutGroup
	byTitle := map[string]int{}
	isMac := runtime.GOOS == "darwin"
	for _, act := range a.o.state.Actions {
		ks := act.KeysOther
		if isMac {
			ks = act.KeysMac
		}
		if len(ks) == 0 {
			ks = act.KeysMac
		}
		idx, ok := byTitle[act.Group]
		if !ok {
			idx = len(groups)
			byTitle[act.Group] = idx
			groups = append(groups, shortcutGroup{title: act.Group})
		}
		groups[idx].items = append(groups[idx].items, shortcutEntry{
			keys: ks,
			desc: act.Title,
		})
	}
	return groups
}

// restorePromptFocus snaps keyboard focus back to the active conversation prompt when an overlay
// closes and no other overlay remains open.
func (a *app) restorePromptFocus() {
	if a.launcher.open || a.palette || a.shortcutsOpen || a.model != "" {
		return
	}
	if !isClientTab(a.tab) {
		a.focus++
	}
}

// shortcutsSheet renders a calm, Ghostty-inspired filterable keyboard shortcuts reference.
func (a *app) shortcutsSheet(c *ui.Context) {
	pal := p(c)
	open := true
	ui.DialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.42))
		panel.MaxWidth(680).FillWidth().Margin(0, 24).Radius(12).Background(pal.bg).Border(1, pal.rule).Clip()
		c.OnShortcut(0, ui.KeyEscape, func() { open = false })

		q := strings.ToLower(strings.TrimSpace(a.shortcutsQuery))
		var groups []shortcutGroup
		for _, g := range a.shortcutGroups() {
			var matched []shortcutEntry
			for _, it := range g.items {
				if q == "" || strings.Contains(strings.ToLower(it.desc+" "+strings.Join(it.keys, " ")+" "+g.title), q) {
					matched = append(matched, it)
				}
			}
			if len(matched) > 0 {
				groups = append(groups, shortcutGroup{title: g.title, items: matched})
			}
		}

		ui.Column(c).FillWidth().Padding(14, 16, 16).Gap(12).Children(func() {
			// Top header + filter input (Ghostty-inspired clean bar).
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				feather(c, icSearch, 14, pal.meta)
				in := ui.TextInputBase(c.Key("shortcuts-filter"), &a.shortcutsQuery).Grow(1).Basis(0).FontSize(body).
					Placeholder("Filter shortcuts…").PlaceholderColor(pal.meta)
				if !a.shortcutsFocused {
					a.shortcutsFocused = true
					in.Focus()
				}
				if press(hover(ui.Row(c.Key("shortcuts-close")).Padding(2, 7).Radius(5).Background(pal.recessed).Border(1, pal.rule), pal.hover).Children(func() {
					ui.Text(c, "Esc").FontSize(11).TextColor(pal.meta).SingleLine()
				})) {
					open = false
				}
			})
			ui.Box(c).FillWidth().Height(1).Background(pal.rule.Alpha(0.7))

			w, _ := c.Size()
			cols := 2
			if w < 640 {
				cols = 1
			}
			ui.Scroll(c.Key("shortcuts-scroll")).FillWidth().MaxHeight(460).Children(func() {
				if len(groups) == 0 {
					ui.Text(c, "No matching shortcuts").Padding(16, 4).FontSize(small).TextColor(pal.meta)
					return
				}
				ui.Grid(c).FillWidth().Columns(cols).Gap(18).Children(func() {
					for _, g := range groups {
						ui.Column(c.Key("sg:" + g.title)).FillWidth().Gap(6).Children(func() {
							ui.Text(c, g.title).FontSize(12).FontWeight(strong).TextColor(pal.fg).SingleLine()
							for _, it := range g.items {
								ui.Row(c.Key("si:"+it.desc)).FillWidth().Gap(10).Padding(3, 0).AlignItems(ui.Center).Children(func() {
									ui.Text(c, it.desc).Grow(1).Basis(0).MinWidth(0).FontSize(12).TextColor(pal.mute).MaxLines(2)
									ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
										for ki, k := range it.keys {
											ui.Row(c.Key(it.desc+"-"+k+string(rune('0'+ki)))).Padding(2, 6).Radius(4).Background(pal.recessed).Border(1, pal.rule).AlignItems(ui.Center).Children(func() {
												ui.Text(c, k).FontSize(11).FontWeight(medium).TextColor(pal.fg).SingleLine()
											})
										}
									})
								})
							}
						})
					}
				})
			})
		})
	})
	if !open {
		a.shortcutsOpen = false
		a.shortcutsQuery = ""
		a.shortcutsFocused = false
		a.restorePromptFocus()
	}
}
