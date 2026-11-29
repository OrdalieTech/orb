package main

import (
	"cmp"
	"fmt"
	"strings"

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
func (a *app) mcpScreen(c *ui.Context, peer string) {
	peer = cmp.Or(peer, a.o.state.Self)
	pal, pg := p(c), a.mcpPage(peer)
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

	page(c, func() {
		header(c, "MCP", sub, a.up(), func() {
			addText := "+ add"
			if pg.adding {
				addText = "cancel"
			}
			if link(c.Key("add-toggle"), addText, "") {
				pg.adding = !pg.adding
				pg.note = ""
			}
		})
		// Device selector chips when multiple machines are available.
		if len(a.o.home.Machines) > 1 {
			ui.Row(c).FillWidth().Padding(0, margin, 8).Gap(6).Wrap().Children(func() {
				for _, m := range a.o.home.Machines {
					if !m.Self && !m.Connected {
						continue
					}
					kind := outline
					if m.ID == peer {
						kind = inverted
					}
					if press(chip(c.Key("m:"+m.ID), m.Name, kind)) && m.ID != peer {
						if len(a.stack) > 0 {
							a.stack[len(a.stack)-1].peer = m.ID
						}
					}
				}
			})
		}
	}, func() {
		if pg.adding {
			a.mcpAddForm(c, peer, pg)
		}

		if flow != nil {
			serverName := strings.TrimPrefix(flow.Provider, "mcp:")
			if flow.State == "failed" {
				ui.Text(c, cmp.Or(flow.Detail, "sign-in failed for "+serverName)).FontSize(small).TextColor(rupture).PaddingY(6)
			} else {
				ui.Column(c).FillWidth().Padding(14, 16).Margin(6, 0, 12).Radius(pane).Border(1, pal.rule).Gap(8).Children(func() {
					label(c, "sign in · "+serverName).TextColor(pal.meta)
					a.loginFlow(c, flow, &pg.loginVP, peer != a.o.state.Self)
				})
			}
		}

		if pg.note != "" {
			ui.Text(c, pg.note).FontSize(small).TextColor(rupture).PaddingY(6)
		}
		for i, e := range pg.errors {
			ui.Text(c.Key(fmt.Sprintf("err:%d", i)), e).FontSize(small).TextColor(rupture).PaddingY(2)
		}

		if !pg.loading && len(pg.servers) == 0 && !pg.adding && pg.note == "" {
			empty(c, "No MCP servers configured on "+a.machineName(peer))
		}

		for _, s := range pg.servers {
			a.mcpServerRow(c.Key("s:"+s.Name), peer, pg, s)
		}

		ui.Text(c, "Public https:// servers and OAuth sign-ins sync automatically across Mitosis.").FontSize(labelSize + 1).TextColor(pal.meta).Padding(20, 4, 0)
	})
}

// mcpToggle is a sleek 34×19 DIP pill switch with a 13×13 DIP circular thumb.
func mcpToggle(c *ui.Context, on bool) ui.Element {
	pal := p(c)
	target := pal.rule
	if on {
		target = pal.fg
	}
	e := ui.Box(c).Size(34, 19).Radius(9.5).Shrink(0)
	track := e.AnimateColor("track", target, hovering)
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

func (a *app) mcpServerRow(c *ui.Context, peer string, pg *mcpPage, s MCPServer) {
	pal := p(c)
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
			if m.Item("Sign in").Chosen() {
				pg.note = ""
				pg.loginVP = vendorPage{}
				a.o.send("login", "machine", peer, "provider", "mcp:"+s.Name, "auth", "oauth")
			}
		} else if s.OAuth && s.SignedIn {
			if m.Item("Sign out").Chosen() {
				pg.note = ""
				then(a.o, func(_ struct{}, err error) {
					if err != nil {
						pg.note = err.Error()
					}
					a.reloadMCP(peer)
				}, "mcp.logout", "machine", peer, "name", s.Name)
			}
		}
		if m.Item("Remove").Chosen() {
			pg.note = ""
			then(a.o, func(_ struct{}, err error) {
				if err != nil {
					pg.note = err.Error()
				}
				a.reloadMCP(peer)
			}, "mcp.remove", "machine", peer, "name", s.Name)
		}
	}

	ui.Column(c).FillWidth().Children(func() {
		row := ui.Row(c).FillWidth().PaddingY(11).Gap(12).AlignItems(ui.Center).Children(func() {
			dot(c, dotInk, 8, false, false)
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
				w := 400
				ink := pal.mute
				if s.Enabled {
					w = strong
					ink = pal.fg
				}
				ui.Text(c, s.Name).FontSize(15).FontWeight(w).TextColor(ink).SingleLine()
				if needsSignIn {
					ui.Row(c).Gap(0).AlignItems(ui.Center).Children(func() {
						if target != "" {
							ui.Text(c, target+" · ").FontSize(12).TextColor(pal.meta).SingleLine().Shrink(1).MinWidth(0)
						}
						ui.Text(c, "needs sign-in").FontSize(12).TextColor(rupture).SingleLine().Shrink(0)
					})
				} else {
					sub := status
					if target != "" && status != "" {
						sub = target + " · " + status
					} else if target != "" {
						sub = target
					}
					if sub != "" {
						ui.Text(c, sub).FontSize(12).TextColor(pal.meta).SingleLine()
					}
				}
			})
			ui.Row(c).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
				if needsSignIn {
					signIn := hover(ui.Row(c.Key("signin")).Height(26).Padding(0, 8).Radius(soft).AlignItems(ui.Center), pal.hover).Children(func() {
						ui.Text(c, "sign in ›").FontSize(12).FontWeight(medium).TextColor(rupture).SingleLine()
					})
					if press(signIn) {
						pg.note = ""
						pg.loginVP = vendorPage{}
						a.o.send("login", "machine", peer, "provider", "mcp:"+s.Name, "auth", "oauth")
					}
				}
				if press(mcpToggle(c.Key("toggle"), s.Enabled)) {
					pg.note = ""
					then(a.o, func(_ struct{}, err error) {
						if err != nil {
							pg.note = err.Error()
						}
						a.reloadMCP(peer)
					}, "mcp.toggle", "machine", peer, "name", s.Name, "on", !s.Enabled)
				}
				more := hover(ui.Row(c.Key("more")).Size(26, 26).Radius(soft).Justify(ui.Center).AlignItems(ui.Center), pal.hover).Cursor(ui.CursorPointer).Children(func() {
					ui.Text(c, "···").FontSize(13).FontWeight(medium).TextColor(pal.mute).SingleLine()
				})
				more.Menu(fillMenu)
			})
		})
		row.ContextMenu(fillMenu)
		rule(c, pal.rule)
	})
}

func (a *app) mcpAddForm(c *ui.Context, peer string, pg *mcpPage) {
	pal := p(c)
	ui.Column(c).FillWidth().Padding(14, 16).Margin(4, 0, 8).Radius(pane).Border(1, pal.rule).Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			label(c, "add mcp server").Grow(1).TextColor(pal.meta)
			if press(chip(c.Key("remote"), "Remote URL", map[bool]int{true: inverted, false: outline}[!pg.local])) {
				pg.local = false
			}
			if press(chip(c.Key("local"), "Local command", map[bool]int{true: inverted, false: outline}[pg.local])) {
				pg.local = true
			}
		})
		field(c, &pg.name, "Name (e.g. notion, linear)", false)
		submit := false
		if !pg.local {
			if field(c, &pg.url, "https://mcp.example.com/mcp", false).Submitted() {
				submit = true
			}
			if field(c, &pg.token, "Bearer token (optional — leave empty for OAuth)", true).Submitted() {
				submit = true
			}
		} else {
			if field(c, &pg.command, "Command (e.g. npx -y @modelcontextprotocol/server-filesystem /tmp)", false).Submitted() {
				submit = true
			}
		}
		ui.Row(c).Gap(8).Children(func() {
			addLabel := "Add"
			if pg.busy {
				addLabel = "Adding…"
			}
			if (btn(c, addLabel, true, pal.fg, pal.bg) || submit) && !pg.busy {
				a.submitMCPAdd(peer, pg)
			}
			if btn(c, "Cancel", false, pal.fg, pal.bg) {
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
