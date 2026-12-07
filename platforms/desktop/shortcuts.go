package main

import (
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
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
func (a *app) shortcutsSheet() {
	c := ui.Current()
	pal := p()
	open := ui.NewSignal(true)
	ui.Watch(open.Get, func(v, _ bool) {
		if !v {
			a.shortcutsOpen = false
			a.shortcutsFocused = false
			a.shortcutsQuery = ""
			a.restorePromptFocus()
			a.bump()
		}
	})
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.42)))
		panel.Style(s.MaxWidth(680), s.Width(s.Fill), s.Margin(0, 24), s.Radius(12), s.Background(pal.bg), s.BorderWidth(1), s.BorderColor(pal.rule), s.Overflow(s.Clip))
		ui.Shortcut(0, ui.KeyEscape, func() { open.Set(false) })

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

		ui.Column().Style(s.Width(s.Fill), s.Gap(12), s.Padding(14, 16, 16)).Children(func() {
			// Top header + filter input (Ghostty-inspired clean bar).
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				feather(icSearch, 14, pal.meta)
				qSig := a.strSig("shortcuts-filter", &a.shortcutsQuery)
				in := ui.TextInputBase(qSig).
					Placeholder("Filter shortcuts…").OnChange(func() {
					a.shortcutsQuery = qSig.Get()
					a.bump()
				})
				in.Key("shortcuts-filter").Style(s.Grow(1), s.Basis(0), s.FontSize(body), s.PlaceholderColor(pal.meta))
				if !a.shortcutsFocused {
					a.shortcutsFocused = true
					in.AutoFocus()
				}
				hover(ui.Row().Key("shortcuts-close").Style(s.Padding(2, 7), s.Radius(5), s.Background(pal.recessed), s.BorderWidth(1), s.BorderColor(pal.rule)), pal.hover).OnClick(func() {
					open.Set(false)
				}).Children(func() {
					ui.Text("Esc").Style(s.FontSize(11), s.TextColor(pal.meta), s.SingleLine(true))
				})
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(pal.rule.Alpha(0.7)))

			w := c.Size().Get().Width
			cols := 2
			if w < 640 {
				cols = 1
			}
			ui.ScrollView().Key("shortcuts-scroll").Style(s.Width(s.Fill), s.MaxHeight(460)).Children(func() {
				if len(groups) == 0 {
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("No matching shortcuts").Style(s.Padding(16, 4), s.FontSize(small), s.TextColor(pal.meta))
					return
				}
				ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(cols, s.Fr(1))), s.Gap(18)).Children(func() {
					for _, g := range groups {
						ui.Column().Key("sg:"+g.title).Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(g.title).Style(s.FontSize(12), s.FontWeight(s.Weight(strong)), s.TextColor(pal.fg), s.SingleLine(true))
							for _, it := range g.items {
								ui.Row().Key("si:"+it.desc).Style(s.Width(s.Fill), s.Gap(10), s.Padding(3, 0), s.Align(s.Center)).Children(func() {
									// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(it.desc).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(12), s.TextColor(pal.mute), s.MaxLines(2))
									ui.Row().Style(s.Gap(3), s.Align(s.Center)).Children(func() {
										for ki, k := range it.keys {
											// TODO(mygo 1.0): .Background(pal.recessed) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
											// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
											ui.Row().Key(it.desc+"-"+k+string(rune('0'+ki))).Style(s.Padding(2, 6), s.Radius(4), s.Background(pal.recessed), s.BorderWidth(1), s.BorderColor(pal.rule), s.Align(s.Center)).Children(func() {
												// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
												ui.Text(k).Style(s.FontSize(11), s.FontWeight(s.Weight(medium)), s.TextColor(pal.fg), s.SingleLine(true))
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
}
