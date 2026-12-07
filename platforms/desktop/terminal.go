package main

import (
	"cmp"
	"os"
	"slices"
	"strings"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// shell is the terminal where a conversation runs: a login shell in its folder on this computer, a
// peer's through `orb mitosis shell`. It lives while its conversation is open; hidden, it keeps its
// state.
type shell struct {
	term *terminal.Terminal
	err  string // why it did not start
}

func (s *shell) close() {
	if s.term != nil {
		_ = s.term.Close()
	}
}

// terminalTheme is the app's paper and ink, the rupture for the cursor, over the palette of
// programs the plugin's own theme has.
func terminalTheme(base *terminal.Theme, pal palette) *terminal.Theme {
	base.Foreground, base.Background, base.Cursor, base.CursorText = pal.fg, pal.bg, rupture, pal.bg
	base.Selection = pal.fg.Alpha(0.25)
	return base
}

func (a *app) newShell(t *Tab) *shell {
	dir := t.CWD
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		dir = "" // gone since: the home directory
	}
	opts := terminal.Options{
		Dir:       dir,
		Env:       termEnv(),
		Font:      terminal.Font{Family: mono + ", monospace", Size: small},
		Theme:     terminalTheme(terminal.LightTheme(), light),
		DarkTheme: terminalTheme(terminal.DarkTheme(), dark),
		Cursor:    terminal.CursorBar,
	}
	if t.Remote {
		opts.Command, opts.Dir = []string{binary(), "mitosis", "shell", t.Peer, t.CWD}, ""
	}
	s := &shell{}
	id := t.ID
	// A shell that exits closes its pane.
	opts.OnExit = func(int) {
		a.o.win.Update(func() {
			if a.shells[id] == s {
				delete(a.shells, id)
				for _, x := range a.root.tiles(nil) {
					if x.tab == id && x.shell {
						a.unsplit(x)
					}
				}
			}
		})
	}
	term, err := terminal.New(opts)
	if err != nil {
		s.err = err.Error()
	}
	s.term = term
	return s
}

// terminal is the tile of a conversation's terminal: where it runs, and the terminal filling the
// rest. Closed, its shell keeps its state while the conversation is open.
func (a *app) terminal(t *Tab, x *tile) {
	pal := p()
	s := a.shells[t.ID]
	if s == nil {
		s = a.newShell(t)
		a.shells[t.ID] = s
	}
	// TODO(mygo 1.0): .Background(pal.bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.bg)).Children(func() {
		// TODO(mygo 1.0): .BorderColor(pal.rule.Alpha(0.45)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Width(style.Fill), style.Height(26), style.Padding(0, margin), style.Gap(8), style.Align(style.Center), style.BorderColor(pal.rule.Alpha(0.45)), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			at := device
			if t.Remote {
				at = t.Where
			}
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			a.carry(label("terminal").Style(style.TextColor(pal.meta)), carried{tile: x})
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(at+" · "+cmp.Or(tidy(t.CWD), "~")).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(11), style.TextColor(pal.meta), style.SingleLine(true))
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.term == nil {
			ui.Text(s.err).Style(style.FontSize(small), style.TextColor(rupture), style.Padding(8, margin))
			return
		}
		terminal.View(s.term).Key(t.ID).Style(style.Grow(1), style.Basis(0), style.Width(style.Fill)).AutoFocus()
	})
}

// termEnv is the login shell's environment but what describes a terminal: the plugin says what it is.
func termEnv() []string {
	return slices.DeleteFunc(slices.Clone(environment()), func(kv string) bool {
		return strings.HasPrefix(kv, "TERM=") || strings.HasPrefix(kv, "COLORTERM=")
	})
}
