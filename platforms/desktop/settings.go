package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// providerPage is what the providers of one machine ("" is none yet) last listed, kept across
// frames and visits, so the screens open full and refresh in place.
type providerPage struct {
	loaded    bool
	providers []Provider
	accounts  []Account
	read      int64 // when the accounts were read
	query     string
	switching string // the account being made the one in use, provider/id
	note      string
	reading   bool // the accounts are being read again
}

// vendorPage is one provider's sign-in screen: what it said, the page it opened, the answer typed.
type vendorPage struct {
	note     string
	opened   string // the URL (and code) already opened in the browser
	lastAuth string // the last auth method started, so "Try again" can restart it
	reloaded bool   // the listing was read again once the sign-in was done
	visible  bool   // a secret shows in plain text
	question string // what answer holds the reply to
	answer   string
}

var (
	providerPages = map[string]*providerPage{}
	vendorPages   = map[string]*vendorPage{}
	pluginPages   = map[string]*pluginPage{}
)

// reread has the screens of settings read their machine again the next time they show.
func reread() {
	for _, pg := range providerPages {
		pg.loaded = false
	}
	for _, pg := range pluginPages {
		pg.loaded = false
	}
	for _, pg := range mcpPages {
		pg.loaded = false
	}
}

func (a *app) providerPage(peer string) *providerPage {
	pg := providerPages[peer]
	if pg == nil {
		pg = &providerPage{}
		providerPages[peer] = pg
	}
	return pg
}

func (a *app) reloadProviders(peer string) {
	pg := a.providerPage(peer)
	then(a.o, func(r []Provider, err error) {
		if err != nil {
			pg.note = err.Error()
			return
		}
		pg.providers = r
	}, "providers", "machine", peer)
}

func (a *app) reloadAccounts(peer string) {
	pg := a.providerPage(peer)
	pg.reading = true
	then(a.o, func(r []Account, err error) {
		pg.reading = false
		if err == nil {
			pg.accounts, pg.read = r, time.Now().UnixMilli()
		}
	}, "accounts", "machine", peer)
}

func (a *app) machineName(peer string) string {
	if m := a.o.machine(peer); m != nil {
		return m.Name
	}
	return "that device"
}

// providersScreen is Providers (接続) on a machine: what new conversations there start on, its
// accounts with what their plans have used, the providers ready, and the rest to sign in to.
func (a *app) providersScreen(peer string) {
	pal, pg := p(), a.providerPage(peer)
	if !pg.loaded {
		pg.loaded = true
		a.reloadProviders(peer)
		a.reloadAccounts(peer)
		a.readDefault(peer)
	}
	queryRev := ui.NewSignal(0)
	has := func(s ...string) bool {
		q := strings.ToLower(strings.TrimSpace(pg.query))
		for _, v := range s {
			if strings.Contains(strings.ToLower(v), q) {
				return true
			}
		}
		return q == ""
	}
	settingsPage("接続", "Providers", func() { a.machineKeys(peer, a.pickPeer) }, func() {
		in := field(&pg.query, "filter providers", false)
		in.Style(style.Width(style.Fill), style.Margin(0, 0, 4), style.Font(machine), style.FontSize(secondary), style.Background(keyFill())).OnChange(func() {
			if activePageScroll != nil {
				activePageScroll.ScrollTo(0, 0)
			}
			queryRev.Set(queryRev.Peek() + 1)
		})
		ui.DynamicOn(queryRev.Get, func(int) {
			q := strings.ToLower(strings.TrimSpace(pg.query))
			if pg.note != "" {
				ui.Text(pg.note).Style(style.FontSize(small), style.TextColor(pal.ruptureInk), style.Padding(6, 2))
			}
			if len(pg.providers) == 0 && pg.note == "" {
				ui.Text("Reading the providers of "+a.machineName(peer)+"…").Style(style.FontSize(small), style.TextColor(pal.faint), style.Padding(6, 2))
			}
			if d := a.defaults[peer]; d != nil && len(d.Models) > 0 && q == "" {
				setGroup("new conversations on "+a.machineName(peer), func() {
					setRow("Model", "", func() {
						key := dropKey(strings.Trim(modelName(d.Model)+" · "+d.Thinking, " ·"), nil).Label("Default model")
						onPress(key, func() { a.chooseModelAt(d, key) })
					})
				})
			}
			var accounts []Account
			for _, ac := range pg.accounts {
				if has(ac.Name, ac.ProviderName) {
					accounts = append(accounts, ac)
				}
			}
			if len(accounts) > 0 {
				setGroup("accounts", func() {
					for _, ac := range accounts {
						a.accountRow(peer, ac)
					}
				})
			}
			account := func(pr Provider) bool {
				return slices.ContainsFunc(pr.Methods, func(m Method) bool { return m.Account })
			}
			group := func(name string, keep func(Provider) bool) {
				var in []Provider
				for _, pr := range pg.providers {
					if keep(pr) && has(pr.Name, pr.ID) {
						in = append(in, pr)
					}
				}
				if len(in) > 0 {
					setGroup(name, func() {
						for _, pr := range in {
							a.providerRow(peer, pr)
						}
					})
				}
			}
			group("ready", func(pr Provider) bool { return pr.Ready })
			group("sign in with your subscription", func(pr Provider) bool { return !pr.Ready && account(pr) })
			group("add an api key", func(pr Provider) bool { return !pr.Ready && !account(pr) })
			if q != "" && !slices.ContainsFunc(pg.providers, func(pr Provider) bool { return has(pr.Name, pr.ID) }) && len(accounts) == 0 {
				empty("no provider matches “" + pg.query + "”")
			}
		})
	})
}

// providerRow is a provider: ready with what it holds and its models, or a sign-in a click away.
func (a *app) providerRow(peer string, pr Provider) {
	pal := p()
	var ways []string
	account := false
	for _, m := range pr.Methods {
		if m.Account {
			account = true
			ways = append(ways, "account")
		} else {
			ways = append(ways, "api key")
		}
	}
	sub, state := strings.Join(ways, " · "), "add key ›"
	switch {
	case pr.Ready:
		sub, state = pr.Holds, fmt.Sprintf("%d model%s ›", pr.Models, map[bool]string{true: "", false: "s"}[pr.Models == 1])
	case account:
		state = "sign in ›"
	}
	row := setRow(pr.Name, sub, func() {
		ui.Text(state).Style(style.Font(machine), style.FontSize(secondary), style.TextColor(map[bool]style.Color{true: pal.mute, false: pal.meta}[pr.Ready]), style.SingleLine(true))
	}).Key("provider:" + pr.ID)
	hover(row, rowHover())
	onPress(row, func() {
		a.push(screen{kind: "vendor", peer: peer, arg: pr.ID})
		a.bump()
	})
}

// rowHover is the fill a row of a group takes under the pointer.
func rowHover() style.Color {
	return style.LightDark(light.raised.Mix(light.fg, 0.04), dark.recessed.Mix(dark.fg, 0.05))
}

// pauseWords say why Orb leaves an account out and when it tries it again.
func pauseWords(ac Account) string {
	switch ac.Paused {
	case "refused":
		return "not connected, next try " + resetsAt(ac.Due)
	case "limit":
		return "limit reached, next try " + resetsAt(ac.Due)
	}
	return ""
}

// accountRow is an account: its provider and plan, each plan window's share used (amber from
// half), and in use, or a click making it the one its provider uses. A click on one whose login
// was refused opens the sign-in instead.
func (a *app) accountRow(peer string, ac Account) {
	pal, pg := p(), a.providerPage(peer)
	key := ac.Provider + "/" + ac.ID
	busy := pg.switching == key
	provider, _, _ := strings.Cut(ac.ProviderName, " (")
	plan := ac.Plan
	if plan != "" {
		plan = strings.ToUpper(plan[:1]) + plan[1:]
	}
	// The machine's own login is renewed where it was made, not here.
	reconnect := ac.Paused == "refused" && ac.ID != "ambient"
	row := setRow(ac.Name, strings.Join(nonEmpty(cmp.Or(provider, ac.Provider), plan, pauseWords(ac)), " · "), func() {
		for _, w := range ac.Windows {
			used := windowUsed(w)
			ink := pal.meta
			if used >= 50 {
				ink = pal.amber
			}
			ui.Text(fmt.Sprintf("%s %.0f%%", w.Name, used)).Style(style.Font(machine), style.FontSize(12), style.TextColor(ink), style.SingleLine(true), style.MinWidth(52), style.TextAlign(style.End)).Tooltip(resetsAt(w.Resets))
		}
		// As wide on every row, so the windows line up down the list.
		ui.Row().Style(style.MinWidth(56), style.Justify(style.End)).Children(func() {
			switch {
			case busy:
				ui.Text("switching…").Style(style.Font(machine), style.FontSize(secondary), style.TextColor(pal.meta))
			case reconnect:
				actionKey("reconnect").Tooltip(ac.Refusal)
			case ac.Active:
				ui.Text("in use").Style(style.Font(machine), style.FontSize(secondary), style.TextColor(pal.fg))
			default:
				actionKey("use")
			}
		})
	}).Key("acc:" + key)
	if ac.Active && !reconnect || busy {
		return
	}
	hover(row, rowHover())
	if reconnect {
		onPress(row, func() { a.push(screen{kind: "vendor", peer: peer, arg: ac.Provider}) })
		return
	}
	onPress(row, func() {
		pg.switching, pg.note = key, ""
		then(a.o, func(_ struct{}, err error) {
			if err != nil {
				pg.note = err.Error()
			}
			pg.switching = ""
			a.reloadAccounts(peer)
		}, "account", "machine", peer, "provider", ac.Provider, "account", ac.ID)
		a.bump()
	})
}

// resetsAt is when a window resets, as briefly as it stays unambiguous.
func resetsAt(ms int64) string {
	if ms <= 0 {
		return ""
	}
	at := time.UnixMilli(ms)
	switch h := time.Until(at).Hours(); {
	case h < 20:
		return at.Format("15:04")
	case h < 6*24:
		return at.Format("Mon 15:04")
	}
	return at.Format("2 Jan")
}

// vendorScreen is one provider: its sign-in methods exactly as /login offers them, the flow
// running, and what it unlocked.
func (a *app) vendorScreen(id, peer string) {
	pal, pg := p(), a.providerPage(peer)
	vp := vendorPages[peer+"/"+id]
	if vp == nil {
		vp = &vendorPage{}
		vendorPages[peer+"/"+id] = vp
		pg.loaded = true
		a.reloadProviders(peer)
	}
	pr := Provider{ID: id, Name: id}
	for _, x := range pg.providers {
		if x.ID == id {
			pr = x
		}
	}
	// The sign-in the view runs for this provider on this machine, if any.
	var flow *Login
	if l := a.o.state.Login; l != nil && l.Machine == peer && l.Provider == id {
		flow = l
	}
	running := flow != nil && flow.State != "done" && flow.State != "failed"
	// Signed in: the listing says what it unlocked.
	if flow != nil && flow.State == "done" {
		if !vp.reloaded {
			vp.reloaded, vp.note = true, ""
			a.reloadProviders(peer)
			a.reloadAccounts(peer)
		}
	} else {
		vp.reloaded = false
	}
	back := func() {
		if running {
			a.o.send("login.cancel")
		}
		a.back()
	}
	var abouts []string
	for _, m := range pr.Methods {
		abouts = append(abouts, m.About)
	}
	page(func() { header(pr.Name, strings.Join(abouts, " · "), back, nil) }, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(18)).Children(func() {
			if pr.Ready {
				ui.Textf("Ready through %s · %d model%s", pr.Holds, pr.Models, map[bool]string{true: "", false: "s"}[pr.Models == 1]).Style(style.FontSize(15), style.FontWeight(style.Weight(medium)))
			} else {
				ui.Text("Not signed in").Style(style.FontSize(15), style.FontWeight(style.Weight(medium)), style.TextColor(pal.mute))
			}
			retry := func() {
				auth := vp.lastAuth
				if auth == "" && len(pr.Methods) > 0 {
					auth = pr.Methods[0].Auth
				}
				vp.note, vp.opened, vp.question, vp.answer, vp.visible = "", "", "", "", false
				a.o.send("login", "machine", peer, "provider", id, "auth", auth)
				a.bump()
			}
			if flow == nil || flow.State == "failed" {
				ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
					if flow != nil {
						a.loginFlow(flow, vp, peer != a.o.state.Self, retry)
					}
					for _, m := range pr.Methods {
						m := m
						methodCard(m, pr.Ready, func() {
							vp.note, vp.opened, vp.lastAuth, vp.question, vp.answer, vp.visible = "", "", m.Auth, "", "", false
							a.o.send("login", "machine", peer, "provider", id, "auth", m.Auth)
							a.bump()
						}).Key(m.Auth)
					}
					if pr.Ready {
						a.signOut(peer, pr, vp)
					}
				})
			} else {
				a.loginFlow(flow, vp, peer != a.o.state.Self, retry)
			}
			if vp.note != "" {
				ui.Text(vp.note).Style(style.TextColor(pal.mute))
			}
		})
	})
}

// loginBtn is an interactive button for the sign-in flow, with an optional leading icon.
func loginBtn(text string, icon *ui.SVG, primary bool, fn func()) ui.Element {
	pal := p()
	fg, bg := pal.fg, pal.recessed
	if primary {
		fg, bg = pal.bg, pal.fg
	}
	e := ui.Row().Style(
		style.Padding(7, 14),
		style.Radius(rowR),
		style.Background(bg),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Gap(6),
	).Children(func() {
		if icon != nil {
			feather(icon, 13, fg)
		}
		ui.Text(text).Style(style.FontSize(small), style.FontWeight(style.Weight(strong)), style.TextColor(fg), style.SingleLine(true))
	})
	return onPress(e, fn)
}

// methodCard is one way to sign in; clicking it runs onSelect.
func methodCard(m Method, ready bool, onSelect func()) ui.Element {
	pal := p()
	kind, action := "api key", "Add key"
	switch {
	case m.Account && ready:
		kind, action = "account", "Sign in again"
	case m.Account:
		kind, action = "account", "Sign in"
	case ready:
		action = "Replace key"
	}
	e := ui.Column().Style(style.Width(style.Fill), style.Padding(18), style.Radius(pane)).Children(func() {
		label(kind).Style(style.TextColor(pal.meta))
		ui.Text(m.Label).Style(style.FontSize(15), style.FontWeight(style.Weight(strong)), style.Margin(6, 0, 0))
		ui.Text(m.About).Style(style.TextColor(pal.meta), style.Margin(2, 0, 0))
		ui.Row().Style(style.Margin(14, 0, 0)).Children(func() {
			loginBtn(action, nil, !ready, onSelect)
		})
	})
	hover(e, pal.hover)
	return onPress(e, onSelect)
}

// signOut removes the credential from Orb's store, as `orb logout` does; one configured elsewhere is changed there.
func (a *app) signOut(peer string, pr Provider, vp *vendorPage) {
	pal := p()
	if pr.Status != "oauth" && pr.Source != "stored" {
		ui.Text("Configured outside the app ("+pr.Source+"); change it there.").Style(style.FontSize(small), style.TextColor(pal.meta))
		return
	}
	text, done := "Remove key", "key removed"
	if pr.Status == "oauth" {
		text, done = "Sign out", "signed out of "+pr.Name
	}
	ui.Row().Children(func() {
		loginBtn(text, nil, false, func() {
			then(a.o, func(_ struct{}, err error) {
				vp.note = done
				if err != nil {
					vp.note = err.Error()
				}
				a.reloadProviders(peer)
				a.reloadAccounts(peer)
				a.bump()
			}, "logout", "machine", peer, "provider", pr.ID)
		})
	})
}

// loginURLCard renders the selectable sign-in URL with one-click Open in browser and Copy link actions.
func (a *app) loginURLCard(rawURL string) {
	if rawURL == "" {
		return
	}
	pal := p()
	ui.Column().Style(
		style.Width(style.Fill),
		style.Gap(10),
		style.Padding(12, 14),
		style.Radius(pane),
		style.Background(pal.recessed),
	).Children(func() {
		label("sign-in link").Style(style.TextColor(pal.meta))
		ui.Text(rawURL).Style(style.FontSize(small), style.TextColor(pal.fg)).Selectable()
		ui.Row().Style(style.Gap(8), style.Wrap(true)).Children(func() {
			loginBtn("Open in browser", icExternal, true, func() {
				_ = mygo.Shell.OpenExternal(rawURL)
			})
			loginBtn("Copy link", icCopy, false, func() {
				mygo.Clipboard.WriteText(rawURL)
				a.say("link copied")
			})
		})
	})
}

// loginFlow is a sign-in in progress: a browser page, a device code, a question, or its outcome.
func (a *app) loginFlow(f *Login, vp *vendorPage, remote bool, retry func()) {
	if f == nil {
		return
	}
	if vp == nil {
		vp = &vendorPage{}
	}
	pal := p()
	cancel := func() {
		vp.opened, vp.question, vp.answer, vp.visible = "", "", "", false
		a.o.send("login.cancel")
		a.bump()
	}
	answer := func(text string) {
		a.o.send("login.answer", "text", text)
		a.bump()
	}
	open := func() {
		if f.URL != "" {
			_ = mygo.Shell.OpenExternal(f.URL)
		}
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
		switch f.State {
		case "starting":
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				dot(pal.mute, 8, true, false)
				ui.Text(cmp.Or(f.Detail, "Starting sign-in…")).Style(style.TextColor(pal.mute))
			})
			ui.Row().Style(style.Gap(8)).Children(func() {
				loginBtn("Cancel", nil, false, cancel)
			})
		case "browser":
			if f.URL != "" && vp.opened != f.URL {
				vp.opened = f.URL
				open()
			}
			ui.Text("Continue in your browser").Style(style.FontSize(title), style.FontWeight(style.Weight(strong)))
			subtitle := f.Instructions
			if subtitle == "" {
				if f.Prompt != nil || remote {
					subtitle = "Finish signing in on the page below, then paste the code or redirect URL it gives you."
				} else {
					subtitle = "Finish signing in on the page below. It redirects back to Orb automatically."
				}
			}
			ui.Text(subtitle).Style(style.TextColor(pal.mute))
			a.loginURLCard(f.URL)
			if pr := f.Prompt; pr != nil {
				a.loginAnswer(vp, pr, f.AllowEmpty, remote, answer)
			}
			ui.Row().Style(style.Gap(8)).Children(func() {
				loginBtn("Cancel", nil, false, cancel)
			})
		case "code":
			if vp.opened != f.Code+f.URL {
				vp.opened = f.Code + f.URL
				if f.Code != "" {
					mygo.Clipboard.WriteText(f.Code)
				}
				open()
			}
			label("enter this code").Style(style.TextColor(pal.meta))
			ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Wrap(true)).Children(func() {
				onPress(ui.Text(f.Code).Style(style.FontSize(34), style.FontWeight(style.Weight(strong))).Selectable().Tooltip("Copy"), func() {
					mygo.Clipboard.WriteText(f.Code)
					a.say("code copied")
				})
				loginBtn("Copy code", icCopy, false, func() {
					mygo.Clipboard.WriteText(f.Code)
					a.say("code copied")
				})
			})
			a.loginURLCard(f.URL)
			if f.Detail != "" {
				ui.Text(f.Detail).Style(style.FontSize(small), style.TextColor(pal.meta))
			}
			ui.Row().Style(style.Gap(8)).Children(func() {
				loginBtn("Cancel", nil, false, cancel)
			})
		case "asking":
			a.loginURLCard(f.URL)
			if pr := f.Prompt; pr != nil {
				if len(pr.Options) > 0 {
					ui.Text(pr.Message).Style(style.TextColor(pal.mute))
					for i, o := range pr.Options {
						o := o
						ui.Row().Key(o.ID).Children(func() {
							loginBtn(o.Label, nil, i == 0, func() { answer(o.ID) })
						})
					}
				} else {
					a.loginAnswer(vp, pr, f.AllowEmpty, remote, answer)
				}
			}
			ui.Row().Style(style.Gap(8)).Children(func() {
				loginBtn("Cancel", nil, false, cancel)
			})
		case "done":
			ui.Text("Signed in").Style(style.FontSize(title), style.FontWeight(style.Weight(strong)))
			if remote {
				ui.Text("That device holds the new credential; its sessions can use the models now.").Style(style.TextColor(pal.mute))
			} else {
				ui.Text("The core restarted with the new credential; its models are in the model deck.").Style(style.TextColor(pal.mute))
			}
			ui.Row().Children(func() {
				loginBtn("Done", nil, true, cancel)
			})
		case "failed":
			ui.Column().Style(
				style.Width(style.Fill),
				style.Gap(10),
				style.Padding(12, 14),
				style.Radius(pane),
				style.Background(pal.recessed),
			).Children(func() {
				ui.Text(cmp.Or(f.Detail, "Sign-in failed")).Style(style.TextColor(p().ruptureInk))
				ui.Row().Style(style.Gap(8)).Children(func() {
					if retry != nil {
						loginBtn("Try again", nil, true, retry)
					}
					loginBtn("Cancel", nil, false, cancel)
				})
			})
		}
	})
}

// loginAnswer is a question of the sign-in and the field that answers it; a secret hides until shown.
func (a *app) loginAnswer(vp *vendorPage, pr *Prompt, flowAllowEmpty, remote bool, send func(string)) {
	pal := p()
	secret := pr.Kind == "secret"
	question := cmp.Or(pr.Message, "Paste the code or redirect URL from your browser")
	allowEmpty := flowAllowEmpty || pr.AllowEmpty || (!secret && strings.Contains(strings.ToLower(pr.Message), "blank"))
	if vp.question != question {
		vp.question, vp.answer, vp.visible = question, "", false
	}
	hint := pr.Placeholder
	if hint == "" {
		if secret {
			hint = "Paste API key…"
		} else {
			hint = "Paste code or redirect URL…"
		}
	}
	sig := a.strSig("login-answer", &vp.answer)
	submit := func() {
		v := strings.TrimSpace(sig.Get())
		if v == "" && !allowEmpty {
			return
		}
		vp.answer = v
		send(v)
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		ui.Text(question).Style(style.TextColor(pal.mute))
		in := ui.TextInputBase(sig).
			Placeholder(hint).
			OnChange(func() { vp.answer = sig.Get() }).
			OnSubmit(submit)
		if secret && !vp.visible {
			in.Password(true)
		}
		in.AutoFocus().Style(
			style.Width(style.Fill),
			style.PlaceholderColor(pal.meta),
			style.Padding(8, 12),
			style.Radius(rowR),
			style.FontSize(body),
		)
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			loginBtn("Paste", nil, false, func() {
				text := strings.TrimSpace(mygo.Clipboard.ReadText())
				vp.answer = text
				sig.Set(text)
				a.bump()
			})
			if secret {
				word := "Show"
				if vp.visible {
					word = "Hide"
				}
				loginBtn(word, nil, false, func() {
					vp.visible = !vp.visible
					a.bump()
				})
			}
			action := "Continue"
			if secret {
				action = "Save"
			}
			loginBtn(action, nil, true, submit)
		})
		if secret {
			where := "this computer"
			if remote {
				where = "that device"
			}
			ui.Text("Orb stores it in its own credential store on "+where+", as /login does.").Style(style.FontSize(small), style.TextColor(pal.meta))
		}
	})
}

// pluginPage is a machine's plugins as it last listed them.
type pluginPage struct {
	loaded bool
	list   []Plugin
	note   string
}

func (a *app) reloadPlugins(peer string, pg *pluginPage) {
	then(a.o, func(r []Plugin, err error) {
		pg.note = ""
		if err != nil {
			pg.note = err.Error()
			return
		}
		pg.list = r
	}, "plugins", "machine", peer)
}

// pluginsScreen is Plugins (拡張): Orb's bundled plugins on a machine, each a switch, and the
// choices of those on. Each one only ever renders into a slot or raises an interrupt.
func (a *app) pluginsScreen(peer string) {
	pal := p()
	pg := pluginPages[peer]
	if pg == nil {
		pg = &pluginPage{}
		pluginPages[peer] = pg
	}
	if !pg.loaded {
		pg.loaded = true
		a.reloadPlugins(peer, pg)
	}
	// A plugin on or off, or one of its choices; the machine's Orbs opened here reopen with it.
	change := func(args ...any) {
		then(a.o, func(_ struct{}, err error) {
			a.reloadPlugins(peer, pg)
			if err != nil {
				pg.note = err.Error()
			}
		}, "plugin", append([]any{"machine", peer}, args...)...)
	}
	on := 0
	for _, pl := range pg.list {
		if pl.On {
			on++
		}
	}
	settingsPage("拡張", "Plugins", func() { a.machineKeys(peer, a.pickPeer) }, func() {
		if len(pg.list) == 0 && pg.note == "" {
			ui.Text("Reading the plugins of "+a.machineName(peer)+"…").Style(style.FontSize(small), style.TextColor(pal.faint), style.Padding(6, 2))
		}
		if len(pg.list) > 0 {
			setGroup(fmt.Sprintf("plugins on %s · %d of %d on", a.machineName(peer), on, len(pg.list)), func() {
				for _, pl := range pg.list {
					setRow(pl.Name, pl.About, func() {
						onPress(onSwitch(pl.Name, pl.On), func() { change("name", pl.Name, "on", !pl.On) })
					}).Key("plugin:" + pl.Name)
					if !pl.On {
						continue
					}
					for _, ch := range pl.Choices {
						if len(ch.Values) == 0 {
							continue
						}
						setRow(pl.Name+" · "+ch.Key, "", func() {
							segKeys(pl.Name+" "+ch.Key, ch.Values, ui.NewSignal(max(slices.Index(ch.Values, ch.Value), 0)), func(i int) {
								if v := ch.Values[i]; v != ch.Value {
									change("name", pl.Name, "key", ch.Key, "value", v)
								}
							})
						}).Key("choice:" + pl.Name + ":" + ch.Key)
					}
				}
			})
		}
		note, ink := "An Orb reads its plugins when it starts: those open here reopen with a change at their next message.", pal.faint
		if pg.note != "" {
			note, ink = pg.note, pal.ruptureInk
		}
		ui.Text(note).Style(style.FontSize(secondary), style.TextColor(ink), style.Padding(14, 2, 0))
	})
}
