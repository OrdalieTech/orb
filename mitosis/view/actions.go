package view

// ActionSpec is a single canonical client command/shortcut entry, inspired by Ghostty's
// single-source-of-truth command registry. Desktop, Web, and Android render their
// keyboard shortcuts sheet and command discovery from this shared list instead of
// maintaining divergent hardcoded tables.
type ActionSpec struct {
	ID        string   `json:"id"`
	Group     string   `json:"group"`
	Title     string   `json:"title"`
	KeysMac   []string `json:"keys_mac,omitempty"`
	KeysOther []string `json:"keys_other,omitempty"`
	KeysWeb   []string `json:"keys_web,omitempty"`
}

// DefaultActions returns the canonical client action & shortcut catalog.
func DefaultActions() []ActionSpec {
	return []ActionSpec{
		// Workspace & tabs
		{ID: "tab.launcher", Group: "Workspace & tabs", Title: "New tab (conversation, terminal or file)", KeysMac: []string{"⌘", "T"}, KeysOther: []string{"Ctrl", "T"}, KeysWeb: []string{"Alt", "T"}},
		{ID: "palette.open", Group: "Workspace & tabs", Title: "Go to a conversation or action, @ to find files", KeysMac: []string{"⌘", "K"}, KeysOther: []string{"Ctrl", "K"}, KeysWeb: []string{"⌘", "K"}},
		{ID: "pane.close", Group: "Workspace & tabs", Title: "Close active pane or tab", KeysMac: []string{"⌘", "W"}, KeysOther: []string{"Ctrl", "W"}, KeysWeb: []string{"Alt", "W"}},
		{ID: "tab.reopen", Group: "Workspace & tabs", Title: "Reopen last closed tab", KeysMac: []string{"⌘", "⇧", "T"}, KeysOther: []string{"Ctrl", "⇧", "T"}, KeysWeb: []string{"Alt", "⇧", "T"}},
		{ID: "tab.jump", Group: "Workspace & tabs", Title: "Jump to tab 1–8 or last tab (⌘' for 4 on AZERTY)", KeysMac: []string{"⌘", "1–9"}, KeysOther: []string{"Ctrl", "1–9"}, KeysWeb: []string{"Alt", "1–9"}},
		{ID: "tab.step", Group: "Workspace & tabs", Title: "Previous / next workspace tab", KeysMac: []string{"⇧", "← / →"}, KeysOther: []string{"⇧", "← / →"}, KeysWeb: []string{"⇧", "← / →"}},
		{ID: "overview.toggle", Group: "Workspace & tabs", Title: "Agent overview grid", KeysMac: []string{"⌘", "G"}, KeysOther: []string{"Ctrl", "G"}, KeysWeb: []string{"Ctrl", "G"}},
		{ID: "settings.open", Group: "Workspace & tabs", Title: "Settings", KeysMac: []string{"⌘", ","}, KeysOther: []string{"Ctrl", ","}, KeysWeb: []string{"⌘", ","}},

		{ID: "launcher.navigate", Group: "Workspace & tabs", Title: "Move through results in Go to or New tab", KeysMac: []string{"↑ / ↓ or Ctrl+P / N"}, KeysOther: []string{"↑ / ↓ or Ctrl+P / N"}, KeysWeb: []string{"↑ / ↓ or Ctrl+P / N"}},

		// Splits & files
		{ID: "split.right", Group: "Splits & files", Title: "Split right inside active tab", KeysMac: []string{"⌘", "D"}, KeysOther: []string{"Ctrl", "D"}, KeysWeb: []string{"⌘", "D"}},
		{ID: "split.down", Group: "Splits & files", Title: "Split down inside active tab", KeysMac: []string{"⌘", "⇧", "D"}, KeysOther: []string{"Ctrl", "⇧", "D"}, KeysWeb: []string{"⌘", "⇧", "D"}},
		{ID: "split.focus", Group: "Splits & files", Title: "Focus previous / next pane in split", KeysMac: []string{"⌘", "[ / ]"}, KeysOther: []string{"Ctrl", "[ / ]"}, KeysWeb: []string{"⌘", "[ / ]"}},
		{ID: "split.zoom", Group: "Splits & files", Title: "Zoom / restore active split pane", KeysMac: []string{"⌘", "⇧", "↩"}, KeysOther: []string{"Ctrl", "⇧", "↩"}, KeysWeb: []string{"⌘", "⇧", "↩"}},
		{ID: "split.open_right", Group: "Splits & files", Title: "Open file, link, or thread in right split", KeysMac: []string{"⌥", "Click"}, KeysOther: []string{"Alt", "Click"}, KeysWeb: []string{"⌥", "Click"}},
		{ID: "split.open_down", Group: "Splits & files", Title: "Open file, link, or thread in bottom split", KeysMac: []string{"⌥", "⇧", "Click"}, KeysOther: []string{"Alt", "⇧", "Click"}, KeysWeb: []string{"⌥", "⇧", "Click"}},
		{ID: "file.save", Group: "Splits & files", Title: "Save open file", KeysMac: []string{"⌘", "S"}, KeysOther: []string{"Ctrl", "S"}, KeysWeb: []string{"⌘", "S"}},
		{ID: "path.complete", Group: "Splits & files", Title: "Autocomplete path in launcher or @file in prompt", KeysMac: []string{"Tab"}, KeysOther: []string{"Tab"}, KeysWeb: []string{"Tab"}},

		// Conversation
		{ID: "image.step", Group: "Conversation", Title: "Previous / next image in the viewer", KeysMac: []string{"← / →"}, KeysOther: []string{"← / →"}, KeysWeb: []string{"← / →"}},
		{ID: "prompt.quote", Group: "Conversation", Title: "Quote selected text (or focus prompt)", KeysMac: []string{"⌘", "L"}, KeysOther: []string{"Ctrl", "L"}, KeysWeb: []string{"⌘", "L"}},
		{ID: "message.edit_last", Group: "Conversation", Title: "Edit last user message (when prompt is empty)", KeysMac: []string{"↑"}, KeysOther: []string{"↑"}, KeysWeb: []string{"↑"}},
		{ID: "prompt.send", Group: "Conversation", Title: "Send message or steer active turn", KeysMac: []string{"Enter"}, KeysOther: []string{"Enter"}, KeysWeb: []string{"Enter"}},
		{ID: "prompt.queue", Group: "Conversation", Title: "Queue for when the running turn ends", KeysMac: []string{"⌘", "Enter"}, KeysOther: []string{"Ctrl", "Enter"}, KeysWeb: []string{"⌘", "Enter"}},
		{ID: "prompt.newline", Group: "Conversation", Title: "Insert newline", KeysMac: []string{"⇧", "Enter"}, KeysOther: []string{"⇧", "Enter"}, KeysWeb: []string{"⇧", "Enter"}},
		{ID: "model.select", Group: "Conversation", Title: "Model & reasoning selector", KeysMac: []string{"⌃", "M"}, KeysOther: []string{"Ctrl", "M"}, KeysWeb: []string{"Ctrl", "M"}},
		{ID: "reasoning.cycle", Group: "Conversation", Title: "Cycle reasoning level", KeysMac: []string{"⇧", "Tab"}, KeysOther: []string{"⇧", "Tab"}, KeysWeb: []string{"⇧", "Tab"}},
		{ID: "tools.toggle", Group: "Conversation", Title: "Expand / collapse tool outputs", KeysMac: []string{"⌃", "O"}, KeysOther: []string{"Ctrl", "O"}, KeysWeb: []string{"Ctrl", "O"}},
		{ID: "turn.stop", Group: "Conversation", Title: "Stop running turn", KeysMac: []string{"⌘", "."}, KeysOther: []string{"Ctrl", "."}, KeysWeb: []string{"Esc"}},

		// Terminals & view
		{ID: "terminal.toggle", Group: "Terminals & view", Title: "Toggle conversation terminal", KeysMac: []string{"⌘", "J"}, KeysOther: []string{"Ctrl", "J"}, KeysWeb: []string{"Ctrl", "J"}},
		{ID: "view.zoom", Group: "Terminals & view", Title: "Zoom in / out / reset", KeysMac: []string{"⌘", "+ / − / 0"}, KeysOther: []string{"Ctrl", "+ / − / 0"}, KeysWeb: []string{"⌘", "+ / − / 0"}},
		{ID: "tab.rename", Group: "Terminals & view", Title: "Rename active conversation", KeysMac: []string{"⌘", "R"}, KeysOther: []string{"Ctrl", "R"}, KeysWeb: []string{"Ctrl", "R"}},
		{ID: "reply.copy", Group: "Terminals & view", Title: "Copy last answer", KeysMac: []string{"⌘", "⇧", "C"}, KeysOther: []string{"Ctrl", "⇧", "C"}, KeysWeb: []string{"Ctrl", "X"}},
		{ID: "shortcuts.toggle", Group: "Terminals & view", Title: "Toggle keyboard shortcuts", KeysMac: []string{"?", "⌘/"}, KeysOther: []string{"?", "Ctrl+/"}, KeysWeb: []string{"?", "⌘/"}},
		{ID: "overlay.close", Group: "Terminals & view", Title: "Close sheet or stop turn", KeysMac: []string{"Esc"}, KeysOther: []string{"Esc"}, KeysWeb: []string{"Esc"}},
	}
}
