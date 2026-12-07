package main

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// mcpPage is a machine's MCP servers as it last listed them, plus the add-server form state.
type mcpPage struct {
	loaded   bool
	loading  bool
	servers  []MCPServer
	errors   []string
	note     string
	adding   bool
	local    bool // false = Remote (URL), true = Local (Command)
	name     string
	url      string
	command  string
	token    string
	busy     bool
	reloaded bool // reloaded once an mcp:* login reached "done"
	loginVP  vendorPage
}

var mcpPages = map[string]*mcpPage{}

func (a *app) mcpPage(peer string) *mcpPage {
	pg := mcpPages[peer]
	if pg == nil {
		pg = &mcpPage{}
		mcpPages[peer] = pg
	}
	return pg
}

func (a *app) reloadMCP(peer string) {
	pg := a.mcpPage(peer)
	pg.loading = true
	then(a.o, func(r struct {
		Servers []MCPServer `json:"servers"`
		Errors  []string    `json:"errors"`
	}, err error) {
		pg.loading = false
		if err != nil {
			pg.note = err.Error()
			return
		}
		pg.note = ""
		pg.servers = r.Servers
		pg.errors = r.Errors
	}, "mcp", "machine", peer)
}

// mcpScreen is Settings → MCP: configured MCP servers on a machine, OAuth sign-in, and adding new ones.
func (a *app) mcpScreen(peer string) {
	peer = cmp.Or(peer, a.o.state.Self)
	pal, pg := p(), a.mcpPage(peer)
	if !pg.loaded {
		pg.loaded = true
		a.reloadMCP(peer)
	}

	// Track any active mcp:* OAuth login flow for this machine.
	var flow *Login
	if l := a.o.state.Login; l != nil && l.Machine == peer && strings.HasPrefix(l.Provider, "mcp:") {
		flow = l
	}
	if flow != nil && flow.State == "done" {
		if !pg.reloaded {
			pg.reloaded = true
			pg.note = ""
			a.reloadMCP(peer)
		}
	} else {
		pg.reloaded = false
	}

	ready := 0
	for _, s := range pg.servers {
		if s.Enabled && (!s.OAuth || s.SignedIn) {
			ready++
		}
	}
	sub := a.machineName(peer) + " · reading…"
	if !pg.loading {
		// A machine that could not say (gone, refusing, too old) is not one with none.
		if len(pg.servers) == 0 && pg.note != "" {
			sub = a.machineName(peer)
		} else if len(pg.servers) == 0 {
			sub = a.machineName(peer) + " · no servers"
		} else {
			sub = fmt.Sprintf("%s · %d of %d ready", a.machineName(peer), ready, len(pg.servers))
		}
	}

	page(func() {
		header("MCP", sub, a.up(), func() {
			addText := "+ add"
			if pg.adding {
				addText = "cancel"
			}
			// TODO(mygo 1.0): link no longer takes a context: give the key to the element it makes with .Key
			if link(addText, "") {
				pg.adding = !pg.adding
				pg.note = ""
			}
		})
		// Device selector chips when multiple machines are available.
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(a.o.home.Machines) > 1 {
			ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Wrap(true), style.Padding(0, margin, 8)).Children(func() {
				for _, m := range a.o.home.Machines {
					if !m.Self && !m.Connected {
						continue
					}
					kind := outline
					if m.ID == peer {
						kind = inverted
					}
					// TODO(mygo 1.0): chip no longer takes a context: give the key to the element it makes with .Key
					if press(chip(m.Name, kind)) && m.ID != peer {
						if len(a.stack) > 0 {
							a.stack[len(a.stack)-1].peer = m.ID
						}
					}
				}
			})
		}
	}, func() {
		if pg.adding {
			a.mcpAddForm(peer, pg)
		}

		if flow != nil {
			serverName := strings.TrimPrefix(flow.Provider, "mcp:")
			if flow.State == "failed" {
				ui.Text(cmp.Or(flow.Detail, "sign-in failed for "+serverName)).Style(style.FontSize(small), style.TextColor(rupture), style.Padding(6, 0, 6, 0))
			} else {
				ui.Column().Style(style.Width(style.Fill), style.Padding(14, 16), style.Radius(pane), style.BorderWidth(1), style.BorderColor(pal.rule), style.Gap(8), style.Margin(6, 0, 12)).Children(func() {
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					label("sign in · " + serverName).Style(style.TextColor(pal.meta))
					a.loginFlow(flow, &pg.loginVP, peer != a.o.state.Self, nil)
				})
			}
		}

		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if pg.note != "" {
			ui.Text(pg.note).Style(style.FontSize(small), style.TextColor(rupture), style.Padding(6, 0, 6, 0))
		}
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, e := range pg.errors {
			ui.Text(e).Key(fmt.Sprintf("err:%d", i)).Style(style.FontSize(small), style.TextColor(rupture), style.Padding(2, 0, 2, 0))
		}

		if !pg.loading && len(pg.servers) == 0 && !pg.adding && pg.note == "" {
			empty("No MCP servers configured on " + a.machineName(peer))
		}

		for _, s := range pg.servers {
			// TODO(mygo 1.0): mcpServerRow no longer takes a context: give the key to the element it makes with .Key
			a.mcpServerRow(peer, pg, s)
		}

		ui.Text("Public https:// servers and OAuth sign-ins sync automatically across Mitosis.").Style(style.FontSize(labelSize+1), style.TextColor(pal.meta), style.Padding(20, 4, 0))
	})
}

// mcpToggle is a sleek 34×19 DIP pill switch with a 13×13 DIP circular thumb.
func mcpToggle(on bool) ui.Element {
	pal := p()
	track := pal.rule
	if on {
		track = pal.fg
	}
	e := ui.Box().Style(style.Width(34), style.Height(19), style.Radius(9.5), style.NoShrink(true))
	thumbInk := pal.bg
	return e.Draw(func(pt *ui.Painter, r ui.Rect) {
		pt.Fill(r, track, 9.5)
		x := r.X + 3
		if on {
			x = r.X + r.W - 3 - 13
		}
		pt.Fill(ui.Rect{X: x, Y: r.Y + (r.H-13)/2, W: 13, H: 13}, thumbInk, 6.5)
	})
}

func (a *app) mcpServerRow(peer string, pg *mcpPage, s MCPServer) {
	pal := p()
	lit := s.Enabled && (!s.OAuth || s.SignedIn)
	needsSignIn := s.Enabled && s.OAuth && !s.SignedIn

	dotInk := pal.rule
	switch {
	case lit:
		dotInk = pal.fg
	case needsSignIn:
		dotInk = rupture
	}

	status := ""
	switch {
	case !s.Enabled:
		status = "disabled"
	case needsSignIn:
		status = "needs sign-in"
	case s.OAuth && s.SignedIn && s.Synced:
		status = "signed in · synced"
	case s.OAuth && s.SignedIn:
		status = "signed in"
	case s.Transport == "stdio":
		status = "local · stdio"
	case s.Synced:
		status = "synced"
	default:
		status = cmp.Or(s.Transport, "enabled")
	}

	target := cmp.Or(s.Target, s.URL, s.Command)

	fillMenu := func(m *ui.Menu) {
		if s.OAuth && !s.SignedIn {
			m.Item("Sign in").OnClick(func() {
				pg.note = ""
				pg.loginVP = vendorPage{}
				a.o.send("login", "machine", peer, "provider", "mcp:"+s.Name, "auth", "oauth")
				a.bump()
			})
		} else if s.OAuth && s.SignedIn {
			m.Item("Sign out").OnClick(func() {
				pg.note = ""
				then(a.o, func(_ struct{}, err error) {
					if err != nil {
						pg.note = err.Error()
					}
					a.reloadMCP(peer)
				}, "mcp.logout", "machine", peer, "name", s.Name)
				a.bump()
			})
		}
		m.Item("Remove").OnClick(func() {
			pg.note = ""
			then(a.o, func(_ struct{}, err error) {
				if err != nil {
					pg.note = err.Error()
				}
				a.reloadMCP(peer)
			}, "mcp.remove", "machine", peer, "name", s.Name)
			a.bump()
		})
	}

	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		row := ui.Row().Style(style.Width(style.Fill), style.Padding(11, 0, 11, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
			dot(dotInk, 8, false, false)
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
				w := 400
				ink := pal.mute
				if s.Enabled {
					w = strong
					ink = pal.fg
				}
				// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(s.Name).Style(style.FontSize(15), style.FontWeight(style.Weight(w)), style.TextColor(ink), style.SingleLine(true))
				if needsSignIn {
					ui.Row().Style(style.Gap(0), style.Align(style.Center)).Children(func() {
						if target != "" {
							// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(target+" · ").Style(style.FontSize(12), style.TextColor(pal.meta), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
						}
						ui.Text("needs sign-in").Style(style.FontSize(12), style.TextColor(rupture), style.SingleLine(true), style.NoShrink(true))
					})
				} else {
					sub := status
					if target != "" && status != "" {
						sub = target + " · " + status
					} else if target != "" {
						sub = target
					}
					if sub != "" {
						// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(sub).Style(style.FontSize(12), style.TextColor(pal.meta), style.SingleLine(true))
					}
				}
			})
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				if needsSignIn {
					signIn := hover(ui.Row().Key("signin").Style(style.Height(26), style.Padding(0, 8), style.Radius(soft), style.Align(style.Center)), pal.hover).Children(func() {
						ui.Text("sign in ›").Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(rupture), style.SingleLine(true))
					})
					if press(signIn) {
						pg.note = ""
						pg.loginVP = vendorPage{}
						a.o.send("login", "machine", peer, "provider", "mcp:"+s.Name, "auth", "oauth")
					}
				}
				// TODO(mygo 1.0): mcpToggle no longer takes a context: give the key to the element it makes with .Key
				if press(mcpToggle(s.Enabled)) {
					pg.note = ""
					then(a.o, func(_ struct{}, err error) {
						if err != nil {
							pg.note = err.Error()
						}
						a.reloadMCP(peer)
					}, "mcp.toggle", "machine", peer, "name", s.Name, "on", !s.Enabled)
				}
				more := hover(ui.Row().Key("more").Style(style.Width(26), style.Height(26), style.Radius(soft), style.Justify(style.Center), style.Align(style.Center)), pal.hover).Style(style.Cursor(style.CursorPointer)).Children(func() {
					// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("···").Style(style.FontSize(13), style.FontWeight(style.Weight(medium)), style.TextColor(pal.mute), style.SingleLine(true))
				})
				more.Menu(fillMenu)
			})
		})
		row.ContextMenu(fillMenu)
		rule(pal.rule)
	})
}

func (a *app) mcpAddForm(peer string, pg *mcpPage) {
	pal := p()
	ui.Column().Style(style.Width(style.Fill), style.Padding(14, 16), style.Radius(pane), style.BorderWidth(1), style.BorderColor(pal.rule), style.Gap(10), style.Margin(4, 0, 8)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			label("add mcp server").Style(style.Grow(1), style.TextColor(pal.meta))
			// TODO(mygo 1.0): chip no longer takes a context: give the key to the element it makes with .Key
			if press(chip("Remote URL", map[bool]int{true: inverted, false: outline}[!pg.local])) {
				pg.local = false
			}
			// TODO(mygo 1.0): chip no longer takes a context: give the key to the element it makes with .Key
			if press(chip("Local command", map[bool]int{true: inverted, false: outline}[pg.local])) {
				pg.local = true
			}
		})
		field(&pg.name, "Name (e.g. notion, linear)", false)
		submit := false
		if !pg.local {
			// TODO(mygo 1.0): this handler changes submit, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			field(&pg.url, "https://mcp.example.com/mcp", false).OnSubmit(func() {
				submit = true
			})
			field(&pg.token, "Bearer token (optional — leave empty for OAuth)", true).OnSubmit(func() {
				submit = true
			})
		} else {
			field(&pg.command, "Command (e.g. npx -y @modelcontextprotocol/server-filesystem /tmp)", false).OnSubmit(func() {
				submit = true
			})
		}
		ui.Row().Style(style.Gap(8)).Children(func() {
			addLabel := "Add"
			if pg.busy {
				addLabel = "Adding…"
			}
			if (btn(addLabel, true, pal.fg, pal.bg) || submit) && !pg.busy {
				a.submitMCPAdd(peer, pg)
			}
			if btn("Cancel", false, pal.fg, pal.bg) {
				pg.adding = false
				pg.note = ""
			}
		})
	})
}

func (a *app) submitMCPAdd(peer string, pg *mcpPage) {
	name := strings.TrimSpace(pg.name)
	if name == "" {
		pg.note = "enter a server name"
		return
	}
	args := []any{"machine", peer, "name", name}
	if pg.local {
		parts := strings.Fields(pg.command)
		if len(parts) == 0 {
			pg.note = "enter a command"
			return
		}
		args = append(args, "command", parts[0], "args", parts[1:])
	} else {
		u := strings.TrimSpace(pg.url)
		if u == "" {
			pg.note = "enter a server URL"
			return
		}
		args = append(args, "url", u)
		if tok := strings.TrimSpace(pg.token); tok != "" {
			args = append(args, "token", tok)
		}
	}
	pg.busy = true
	pg.note = ""
	then(a.o, func(_ struct{}, err error) {
		pg.busy = false
		if err != nil {
			pg.note = err.Error()
			return
		}
		pg.name, pg.url, pg.command, pg.token = "", "", "", ""
		pg.adding = false
		a.reloadMCP(peer)
	}, "mcp.add", args...)
}
