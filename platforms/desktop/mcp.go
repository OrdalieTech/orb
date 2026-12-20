package main

import (
	"cmp"
	"fmt"
	"net/url"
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

// mcpScreen is MCP (連携) on a machine: its servers, each a switch with its state (red ink when
// it waits for a sign-in), the sign-in under way, and adding one.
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
	caption := "servers on " + a.machineName(peer)
	if !pg.loading && len(pg.servers) > 0 {
		caption += fmt.Sprintf(" · %d of %d ready", ready, len(pg.servers))
	}

	settingsPage("連携", "MCP", func() {
		a.machineKeys(peer, a.pickPeer)
		onPress(actionKey(map[bool]string{true: "cancel", false: "+ add"}[pg.adding]), func() {
			pg.adding = !pg.adding
			pg.note = ""
			a.bump()
		})
	}, func() {
		if pg.adding {
			a.mcpAddForm(peer, pg)
		}
		if flow != nil {
			serverName := strings.TrimPrefix(flow.Provider, "mcp:")
			retry := func() {
				pg.note = ""
				pg.loginVP = vendorPage{}
				a.o.send("login", "machine", peer, "provider", flow.Provider, "auth", "oauth")
				a.bump()
			}
			setGroup("sign in · "+serverName, func() {
				ui.Column().Style(style.Width(style.Fill), style.Padding(12, 14), style.Background(groupFill())).Children(func() {
					a.loginFlow(flow, &pg.loginVP, peer != a.o.state.Self, retry)
				})
			})
		}
		if pg.note != "" {
			ui.Text(pg.note).Style(style.FontSize(small), style.TextColor(pal.ruptureInk), style.Padding(6, 2))
		}
		for i, e := range pg.errors {
			ui.Text(e).Key(fmt.Sprintf("err:%d", i)).Style(style.FontSize(small), style.TextColor(pal.ruptureInk), style.Padding(2, 2))
		}
		switch {
		case pg.loading && len(pg.servers) == 0:
			ui.Text("Reading the servers of "+a.machineName(peer)+"…").Style(style.FontSize(small), style.TextColor(pal.faint), style.Padding(6, 2))
		case len(pg.servers) == 0 && !pg.adding && pg.note == "":
			empty("No MCP servers configured on " + a.machineName(peer))
		case len(pg.servers) > 0:
			setGroup(caption, func() {
				for _, s := range pg.servers {
					a.mcpServerRow(peer, pg, s)
				}
			})
		}
		ui.Text("Public https:// servers and OAuth sign-ins sync automatically across Mitosis.").Style(style.FontSize(secondary), style.TextColor(pal.faint), style.Padding(14, 2, 0))
	})
}

// mcpToggle is a server's switch: the square switch of Settings.
func mcpToggle(on bool) ui.Element { return squareSwitch("Enabled", on) }

// mcpServerRow is a server: its name, where it is and its state (red ink when it waits for a
// sign-in), sign in when it does, its switch, and sign out or remove in its menu.
func (a *app) mcpServerRow(peer string, pg *mcpPage, s MCPServer) {
	pal := p()
	needsSignIn := s.Enabled && s.OAuth && !s.SignedIn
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
	signIn := func() {
		pg.note = ""
		pg.loginVP = vendorPage{}
		a.o.send("login", "machine", peer, "provider", "mcp:"+s.Name, "auth", "oauth")
		a.bump()
	}
	fillMenu := func(m *ui.Menu) {
		if s.OAuth && !s.SignedIn {
			m.Item("Sign in").OnClick(signIn)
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
	explain := target
	if !needsSignIn {
		explain = strings.Join(nonEmpty(target, status), " · ")
	}
	row := setRow(s.Name, explain, func() {
		if needsSignIn {
			e := hover(ui.Row().Key("signin").Role(ui.RoleButton).Style(style.Height(26), style.Padding(0, 8), style.Radius(rowR), style.Align(style.Center)), keyFill()).Children(func() {
				ui.Text("sign in ›").Style(style.Font(machine), style.FontSize(secondary), style.TextColor(pal.ruptureInk), style.SingleLine(true))
			})
			onPress(e, signIn)
		}
		onPress(mcpToggle(s.Enabled), func() {
			pg.note = ""
			then(a.o, func(_ struct{}, err error) {
				if err != nil {
					pg.note = err.Error()
				}
				a.reloadMCP(peer)
			}, "mcp.toggle", "machine", peer, "name", s.Name, "on", !s.Enabled)
			a.bump()
		})
		actionKey("···").Label("More").Menu(panelMenu(fillMenu))
	}).Key("mcp:" + s.Name)
	row.ContextMenu(panelMenu(fillMenu))
}

func (a *app) mcpAddForm(peer string, pg *mcpPage) {
	pal := p()
	ui.Column().Style(style.Width(style.Fill), style.Padding(14, 16), style.Radius(pane), style.Gap(10), style.Margin(4, 0, 8)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			label("add mcp server").Style(style.Grow(1), style.TextColor(pal.meta))
			if press(chip("Remote URL", map[bool]int{true: inverted, false: outline}[!pg.local])) {
				pg.local = false
			}
			if press(chip("Local command", map[bool]int{true: inverted, false: outline}[pg.local])) {
				pg.local = true
			}
		})
		field(&pg.name, "Name (e.g. notion, linear)", false)
		submit := false
		if !pg.local {
			field(&pg.url, "https://mcp.example.com/mcp", false).OnSubmit(func() {
				submit = true
			})
			field(&pg.token, "Bearer token, optional (empty for OAuth)", true).OnSubmit(func() {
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
		parsed, err := url.Parse(u)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			pg.note = "enter a valid http:// or https:// URL"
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
