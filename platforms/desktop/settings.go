package main

import (
	"cmp"
	"fmt"
	"math"
	"runtime"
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
	query     string
	switching string // the account being made the one in use, provider/id
	note      string
}

// vendorPage is one provider's sign-in screen: what it said, the page it opened, the answer typed.
type vendorPage struct {
	note           string
	opened         string // the URL (and code) already opened in the browser
	reloaded       bool   // the listing was read again once the sign-in was done
	paste, visible bool   // a remote code is to be pasted; a secret shows
	question       string // what answer holds the reply to
	answer         string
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
	then(a.o, func(r []Account, err error) {
		if err == nil {
			pg.accounts = r
		}
	}, "accounts", "machine", peer)
}

func (a *app) machineName(peer string) string {
	if m := a.o.machine(peer); m != nil {
		return m.Name
	}
	return "that device"
}

func (a *app) providersScreen(peer string) {
	pal, pg := p(), a.providerPage(peer)
	if !pg.loaded {
		pg.loaded = true
		a.reloadProviders(peer)
		a.reloadAccounts(peer)
		a.readDefault(peer, nil)
	}
	q := strings.ToLower(strings.TrimSpace(pg.query))
	has := func(s ...string) bool {
		for _, v := range s {
			if strings.Contains(strings.ToLower(v), q) {
				return true
			}
		}
		return q == ""
	}
	ready := 0
	for _, pr := range pg.providers {
		if pr.Ready {
			ready++
		}
	}
	sub := a.machineName(peer) + " · reading Orb's providers…"
	if pg.note != "" && len(pg.providers) == 0 {
		sub = a.machineName(peer)
	} else if len(pg.providers) > 0 {
		sub = fmt.Sprintf("%s · %d ready · %d to choose from", a.machineName(peer), ready, len(pg.providers))
	}
	page(func() {
		header("Providers", sub, a.up(), nil)
		field(&pg.query, "Anthropic, OpenAI, Groq…", false).Style(style.Margin(0, margin, 4))
	}, func() {
		var accounts []Account
		for _, ac := range pg.accounts {
			if has(ac.Name, ac.ProviderName) {
				accounts = append(accounts, ac)
			}
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if pg.note != "" {
			ui.Text(pg.note).Style(style.FontSize(small), style.TextColor(rupture), style.Padding(6, 0, 6, 0))
		}
		if d := a.defaults[peer]; d != nil && len(d.Models) > 0 {
			_, model, _ := strings.Cut(d.Model, "/")
			// TODO(mygo 1.0): settingsLine no longer takes a context: give the key to the element it makes with .Key
			if press(settingsLine("default model", strings.Trim(model+" · "+d.Thinking, " ·"), "change ›", true)) {
				a.chooseModel(d, false)
			}
		}
		if len(accounts) > 0 {
			label("accounts · quota left").Style(style.Padding(22, 0, 4), style.TextColor(pal.meta))
			for _, ac := range accounts {
				// TODO(mygo 1.0): accountRow no longer takes a context: give the key to the element it makes with .Key
				a.accountRow(peer, ac)
			}
		}
		// The ready ones a line each; the rest, many and alike, in a grid of names to sign in to.
		group := func(name string, keep func(Provider) bool) {
			var in []Provider
			for _, pr := range pg.providers {
				if keep(pr) && has(pr.Name, pr.ID) {
					in = append(in, pr)
				}
			}
			if len(in) == 0 {
				return
			}
			label(name).Style(style.Padding(22, 0, 4), style.TextColor(pal.meta))
			if in[0].Ready {
				for _, pr := range in {
					// TODO(mygo 1.0): providerRow no longer takes a context: give the key to the element it makes with .Key
					a.providerRow(peer, pr)
				}
				return
			}
			// TODO(mygo 1.0): .Columns(map[bool]int{true: 2, false: 3}[a.narrow]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Columns(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Width(style.Fill), style.Columns(style.Repeat(map[bool]int{true: 2, false: 3}[a.narrow], style.Fr(1))), style.Gap(6)).Children(func() {
				for _, pr := range in {
					// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					cell := ui.Row().Key(pr.ID).Style(style.Padding(8, 10), style.Gap(8), style.Radius(soft), style.BorderWidth(1), style.BorderColor(pal.rule), style.Align(style.Center)).Children(func() {
						ui.Text(pr.Name).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(small), style.FontWeight(style.Weight(medium)), style.SingleLine(true))
						// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text("›").Style(style.TextColor(pal.meta))
					})
					hover(cell, pal.hover)
					if press(cell) {
						a.push(screen{kind: "vendor", peer: peer, arg: pr.ID})
					}
				}
			})
		}
		account := func(pr Provider) bool {
			for _, m := range pr.Methods {
				if m.Account {
					return true
				}
			}
			return false
		}
		group("ready", func(pr Provider) bool { return pr.Ready })
		group("sign in with your subscription", func(pr Provider) bool { return !pr.Ready && account(pr) })
		group("add an api key", func(pr Provider) bool { return !pr.Ready && !account(pr) })
		if q != "" && !slices.ContainsFunc(pg.providers, func(pr Provider) bool { return has(pr.Name, pr.ID) }) && len(accounts) == 0 {
			empty("no provider matches “" + pg.query + "”")
		}
	})
}

// settingsLine is a row of the lists: a dot lit when it is on, its name and what it is, its state at right.
func settingsLine(name, sub, state string, on bool) ui.Element {
	pal := p()
	e := ui.Column().Style(style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Padding(10, 0, 10, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
			ink := pal.rule
			if on {
				ink = pal.fg
			}
			dot(ink, 8, false, false)
			ui.Column().Style(style.Grow(1), style.Basis(0)).Children(func() {
				w := 400
				if on {
					w = strong
				}
				ui.Text(name).Style(style.FontSize(15), style.FontWeight(style.Weight(w)), style.SingleLine(true))
				// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(sub).Style(style.FontSize(12), style.TextColor(pal.meta), style.SingleLine(true))
			})
			ink = pal.mute
			if on {
				ink = pal.fg
			}
			// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(state).Style(style.FontWeight(style.Weight(medium)), style.TextColor(ink))
		})
		rule(pal.rule)
	})
	return e
}

func (a *app) providerRow(peer string, pr Provider) {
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
		sub, state = pr.Holds, fmt.Sprintf("%d model%s", pr.Models, map[bool]string{true: "", false: "s"}[pr.Models == 1])
	case account:
		state = "sign in ›"
	}
	if press(settingsLine(pr.Name, sub, state, pr.Ready)) {
		a.push(screen{kind: "vendor", peer: peer, arg: pr.ID})
	}
}

// accountRow is an account: a click makes it the one its provider uses; each plan-limit window below as a bar.
func (a *app) accountRow(peer string, ac Account) {
	pal, pg := p(), a.providerPage(peer)
	key := ac.Provider + "/" + ac.ID
	busy := pg.switching == key
	e := ui.Column().Style(style.Width(style.Fill)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(10, 0, 10, 0), style.Gap(8)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
				ink, w := pal.rule, 400
				if ac.Active {
					ink, w = pal.fg, strong
				}
				dot(ink, 8, false, false)
				ui.Column().Style(style.Grow(1), style.Basis(0)).Children(func() {
					ui.Text(ac.Name).Style(style.FontSize(15), style.FontWeight(style.Weight(w)), style.SingleLine(true))
					provider, _, _ := strings.Cut(ac.ProviderName, " (")
					plan := ac.Plan
					if plan != "" {
						plan = strings.ToUpper(plan[:1]) + plan[1:]
					}
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(strings.Trim(provider+" · "+plan, " ·")).Style(style.FontSize(small), style.TextColor(pal.meta), style.SingleLine(true))
				})
				state, ink := "use ›", pal.mute
				switch {
				case busy:
					state = "switching…"
				case ac.Active:
					state, ink = "in use", pal.fg
				}
				// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(state).Style(style.FontWeight(style.Weight(medium)), style.TextColor(ink))
			})
			for _, w := range ac.Windows {
				quota(w)
			}
		})
		rule(pal.rule)
	})
	if ac.Active || busy {
		return
	}
	if press(e) {
		pg.switching, pg.note = key, ""
		then(a.o, func(_ struct{}, err error) {
			if err != nil {
				pg.note = err.Error()
			}
			pg.switching = ""
			a.reloadAccounts(peer)
		}, "account", "machine", peer, "provider", ac.Provider, "account", ac.ID)
	}
}

// quota is one plan-limit window: the share left as a bar, in the rupture red once it runs low, and its reset.
func quota(w Window) {
	pal := p()
	ink := pal.fg
	if w.Left < 15 {
		ink = rupture
	}
	ui.Row().Style(style.Width(style.Fill), style.PaddingStart(20), style.Gap(10), style.Align(style.Center)).Children(func() {
		// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(w.Name).Style(style.Width(84), style.FontSize(small), style.TextColor(pal.meta), style.SingleLine(true))
		// TODO(mygo 1.0): .Background(pal.recessed) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(pal.rule.Alpha(0.55)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Grow(1), style.Basis(0), style.Height(6), style.Radius(2), style.Background(pal.recessed), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.55)), style.Overflow(style.Clip)).Children(func() {
			// TODO(mygo 1.0): .WidthPercent(float32(math.Max(0, math.Min(100, w.Left)))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.WidthPercent(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Height(style.Fill), style.Width(style.Percent(float32(math.Max(0, math.Min(100, w.Left))))), style.Background(ink))
		})
		// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Textf("%d%%", int(math.Round(w.Left))).Style(style.Width(44), style.FontSize(small), style.FontWeight(style.Weight(medium)), style.TextColor(ink))
		// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(resetsAt(w.Resets)).Style(style.Width(84), style.FontSize(12), style.TextColor(pal.meta), style.SingleLine(true))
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
				// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("Not signed in").Style(style.FontSize(15), style.FontWeight(style.Weight(medium)), style.TextColor(pal.mute))
			}
			if flow == nil || flow.State == "failed" {
				ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
					if flow != nil {
						ui.Text(cmp.Or(flow.Detail, "sign-in failed")).Style(style.TextColor(rupture))
					}
					for _, m := range pr.Methods {
						// TODO(mygo 1.0): methodCard no longer takes a context: give the key to the element it makes with .Key
						if methodCard(m, pr.Ready) {
							vp.note, vp.opened = "", ""
							a.o.send("login", "machine", peer, "provider", id, "auth", m.Auth)
						}
					}
					if pr.Ready {
						a.signOut(peer, pr, vp)
					}
				})
			} else {
				a.loginFlow(flow, vp, peer != a.o.state.Self)
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if vp.note != "" {
				// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(vp.note).Style(style.TextColor(pal.mute))
			}
		})
	})
}

// methodCard is one way to sign in; it reports a click.
func methodCard(m Method, ready bool) bool {
	pal := p()
	kind, action := "api key", "add key"
	switch {
	case m.Account && ready:
		kind, action = "account", "sign in again"
	case m.Account:
		kind, action = "account", "sign in"
	case ready:
		action = "replace key"
	}
	clicked := false
	// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	e := ui.Column().Style(style.Width(style.Fill), style.Padding(18), style.Radius(pane), style.BorderWidth(1), style.BorderColor(pal.rule)).Children(func() {
		label(kind).Style(style.TextColor(pal.meta))
		ui.Text(m.Label).Style(style.FontSize(15), style.FontWeight(style.Weight(strong)), style.Margin(6, 0, 0))
		ui.Text(m.About).Style(style.TextColor(pal.meta), style.Margin(2, 0, 0))
		ui.Row().Style(style.Margin(14, 0, 0)).Children(func() { clicked = btn(action, !ready, pal.fg, pal.bg) })
	})
	hover(e, pal.hover)
	return press(e) || clicked
}

// signOut removes the credential from Orb's store, as `orb logout` does; one configured elsewhere is changed there.
func (a *app) signOut(peer string, pr Provider, vp *vendorPage) {
	pal := p()
	if pr.Status != "oauth" && pr.Source != "stored" {
		// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text("Configured outside the app ("+pr.Source+"); change it there.").Style(style.FontSize(small), style.TextColor(pal.meta))
		return
	}
	text, done := "remove key", "key removed"
	if pr.Status == "oauth" {
		text, done = "sign out", "signed out of "+pr.Name
	}
	ui.Row().Children(func() {
		if btn(text, false, pal.fg, pal.bg) {
			then(a.o, func(_ struct{}, err error) {
				vp.note = done
				if err != nil {
					vp.note = err.Error()
				}
				a.reloadProviders(peer)
				a.reloadAccounts(peer)
			}, "logout", "machine", peer, "provider", pr.ID)
		}
	})
}

// loginFlow is a sign-in in progress: a browser page, a device code, or a question, as the TUI shows them.
func (a *app) loginFlow(f *Login, vp *vendorPage, remote bool) {
	pal := p()
	cancel := func() { a.o.send("login.cancel") }
	answer := func(text string) { a.o.send("login.answer", "text", text) }
	open := func() {
		if f.URL != "" {
			_ = mygo.Shell.OpenExternal(f.URL)
		}
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(12), style.Enter(style.Y(12)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut}, Pose: true})).Children(func() {
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch f.State {
		case "starting":
			ui.Row().Style(style.Gap(10)).Children(func() {
				dot(pal.mute, 8, true, false)
				// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(cmp.Or(f.Detail, "starting…")).Style(style.TextColor(pal.mute))
			})
		case "browser":
			if vp.opened != f.URL {
				vp.opened = f.URL
				vp.paste = remote
				open()
			}
			ui.Text("Continue in the browser").Style(style.FontSize(title), style.FontWeight(style.Weight(strong)))
			// A device signing in over Mitosis listens on its own localhost: the code or final URL comes back by paste.
			if remote {
				// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("Finish on the page that opened, then paste the code it shows or the final redirect URL here.").Style(style.TextColor(pal.mute))
			} else {
				// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("Finish on the page that opened. It redirects to Orb on this computer, which brings you back here.").Style(style.TextColor(pal.mute))
			}
			ui.Row().Style(style.Gap(8)).Children(func() {
				if btn("open again", true, pal.fg, pal.bg) {
					open()
				}
				if btn("cancel", false, pal.fg, pal.bg) {
					cancel()
				}
			})
			if pr := f.Prompt; pr != nil && pr.Kind == "manual_code" {
				if !vp.paste {
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					if press(ui.Text("signing in from another device? paste the code or redirect URL").Style(style.FontSize(small), style.TextColor(pal.meta))) {
						vp.paste = true
					}
				} else {
					a.loginAnswer(vp, pr.Message, pr.Placeholder, false, remote, answer)
				}
			}
		case "code":
			// The code rides the clipboard to the page, which opens by itself.
			if vp.opened != f.Code+f.URL {
				vp.opened = f.Code + f.URL
				mygo.Clipboard.WriteText(f.Code)
				open()
			}
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			label("enter this code").Style(style.TextColor(pal.meta))
			if press(ui.Text(f.Code).Style(style.FontSize(34), style.FontWeight(style.Weight(strong))).Selectable().Tooltip("Copy")) {
				mygo.Clipboard.WriteText(f.Code)
				a.say("code copied")
			}
			// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("It is on your clipboard. The page is "+strings.TrimPrefix(f.URL, "https://")).Style(style.FontSize(small), style.TextColor(pal.mute))
			ui.Row().Style(style.Gap(8)).Children(func() {
				if btn("open page", true, pal.fg, pal.bg) {
					open()
				}
				if btn("cancel", false, pal.fg, pal.bg) {
					cancel()
				}
			})
			if f.Detail != "" {
				// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(f.Detail).Style(style.FontSize(small), style.TextColor(pal.meta))
			}
		case "asking":
			if pr := f.Prompt; pr != nil {
				if len(pr.Options) > 0 {
					// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(pr.Message).Style(style.TextColor(pal.mute))
					for i, o := range pr.Options {
						ui.Row().Key(o.ID).Children(func() {
							if btn(o.Label, i == 0, pal.fg, pal.bg) {
								answer(o.ID)
							}
						})
					}
				} else {
					a.loginAnswer(vp, pr.Message, pr.Placeholder, pr.Kind == "secret", remote, answer)
				}
			}
			ui.Row().Children(func() {
				if btn("cancel", false, pal.fg, pal.bg) {
					cancel()
				}
			})
		case "done":
			ui.Text("Signed in").Style(style.FontSize(title), style.FontWeight(style.Weight(strong)))
			if remote {
				// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("That device holds the new credential; its sessions can use the models now.").Style(style.TextColor(pal.mute))
			} else {
				// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("The core restarted with the new credential; its models are in the model deck.").Style(style.TextColor(pal.mute))
			}
			ui.Row().Children(func() {
				if btn("done", true, pal.fg, pal.bg) {
					cancel()
				}
			})
		}
	})
}

// loginAnswer is a question of the sign-in and the field that answers it; a secret hides until shown.
func (a *app) loginAnswer(vp *vendorPage, question, hint string, secret, remote bool, send func(string)) {
	pal := p()
	if vp.question != question {
		vp.question, vp.answer, vp.visible = question, "", false
	}
	if hint == "" && secret {
		hint = "paste it here"
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(question).Style(style.TextColor(pal.mute))
		ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			in := field(&vp.answer, hint, secret && !vp.visible)
			in.Style(style.Grow(1)).AutoFocus()
			in.OnSubmit(func() {
				if strings.TrimSpace(vp.answer) != "" {
					send(strings.TrimSpace(vp.answer))
				}
			})
			if secret {
				word := "show"
				if vp.visible {
					word = "hide"
				}
				if press(ui.Text(word).Style(style.FontSize(labelSize), style.TextColor(pal.meta), style.Padding(0, 4, 0, 4))) {
					vp.visible = !vp.visible
				}
			}
			if btn("save", true, pal.fg, pal.bg) && strings.TrimSpace(vp.answer) != "" {
				send(strings.TrimSpace(vp.answer))
			}
		})
		if secret {
			where := "this computer"
			if remote {
				where = "that device"
			}
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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

// pluginsScreen is Orb's bundled plugins on a machine, and their choices. Each one only ever
// renders into a slot or raises an interrupt.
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
	sub := a.machineName(peer) + " · reading"
	if pg.note != "" && len(pg.list) == 0 {
		sub = a.machineName(peer) // it could not say: the note says why
	} else if len(pg.list) > 0 {
		sub = fmt.Sprintf("%s · %d of %d on", a.machineName(peer), on, len(pg.list))
	}
	page(func() { header("Plugins", sub, a.up(), nil) }, func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, pl := range pg.list {
			ui.Column().Key(pl.Name).Style(style.Width(style.Fill)).Children(func() {
				row := ui.Row().Style(style.Width(style.Fill), style.Padding(11, 4), style.Gap(14), style.Align(style.Center)).Children(func() {
					box := ui.Box().Style(style.Width(18), style.Height(18), style.Radius(4), style.BorderWidth(1.5), style.BorderColor(pal.fg))
					if pl.On { // a check, which an x would contradict
						box.Style(style.Background(pal.fg)).Draw(func(p *ui.Painter, r ui.Rect) {
							p.StrokePolyline([][2]float32{{r.X + 4.5, r.Y + 9.5}, {r.X + 7.5, r.Y + 12.5}, {r.X + 13.5, r.Y + 5.5}}, 1.8, pal.bg)
						})
					}
					ui.Column().Style(style.Grow(1), style.Basis(0)).Children(func() {
						ink, w := pal.mute, 400
						if pl.On {
							ink, w = pal.fg, strong
						}
						// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(pl.Name).Style(style.FontSize(15), style.FontWeight(style.Weight(w)), style.TextColor(ink))
						// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(pl.About).Style(style.FontSize(small), style.TextColor(pal.meta))
					})
				})
				hover(row, pal.hover)
				if press(row) {
					change("name", pl.Name, "on", !pl.On)
				}
				if pl.On {
					for _, ch := range pl.Choices {
						ui.Row().Key(ch.Key).Style(style.Padding(0, 4, 14, 40), style.Gap(8)).Children(func() {
							// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(ch.Key).Style(style.FontSize(small), style.TextColor(pal.meta))
							for _, v := range ch.Values {
								kind := outline
								if v == ch.Value {
									kind = inverted
								}
								// TODO(mygo 1.0): chip no longer takes a context: give the key to the element it makes with .Key
								if press(chip(v, kind)) && v != ch.Value {
									change("name", pl.Name, "key", ch.Key, "value", v)
								}
							}
						})
					}
				}
				rule(pal.rule)
			})
		}
		note, ink := "An Orb reads its plugins when it starts: those open here reopen with a change at their next message.", pal.meta
		if pg.note != "" {
			note, ink = pg.note, rupture
		}
		ui.Text(note).Style(style.FontSize(labelSize+1), style.TextColor(ink), style.Padding(20, 4, 0))
	})
}

// settingsKinds are the tabs of Settings (⌘,), in order.
var settingsKinds = []struct{ kind, name string }{{"general", "General"}, {"providers", "Providers"}, {"plugins", "Plugins"}, {"mcp", "MCP"}, {"mitosis", "Mitosis"}}

// settings toggles the floating Settings modal on its first tab.
func (a *app) settings() {
	reread()
	if a.settingsOpen() {
		a.stack = nil
		a.fresh = nil
		return
	}
	a.stack = []screen{{kind: "general", peer: a.o.state.Self}}
}

// settingsMenu is Settings' left side inside the floating modal: its pages, the one shown lit,
// and at its foot the close button (Escape).
func (a *app) settingsMenu() {
	pal, root := p(), a.stack[0]
	ui.Column().Style(style.Width(200), style.Gap(2), style.Background(pal.raised), style.BorderColor(pal.rule.Alpha(0.75)), style.BorderWidth(0, 1, 0, 0), style.Padding(16, 10, 12)).Children(func() {
		ui.Text("Settings").Style(style.FontSize(title), style.FontWeight(style.Weight(strong)), style.Padding(0, 10, 2))
		peer := cmp.Or(root.peer, a.o.state.Self)
		ui.Row().Style(style.Padding(0, 10, 14), style.Gap(6), style.Align(style.Center)).Children(func() {
			where(a.o.hue(peer), false, false, pal.fg)
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(a.machineName(peer)).Style(style.FontSize(small), style.TextColor(pal.meta), style.SingleLine(true))
		})
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, s := range settingsKinds {
			on := root.kind == s.kind
			e := ui.Row().Key(s.kind).Style(style.Width(style.Fill), style.Padding(7, 10), style.Radius(7)).Children(func() {
				// TODO(mygo 1.0): .FontWeight(map[bool]int{true: strong, false: medium}[on]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontWeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(map[bool]style.Color{true: pal.fg, false: pal.mute}[on]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(s.name).Style(style.FontWeight(style.Weight(map[bool]int{true: strong, false: medium}[on])), style.TextColor(map[bool]style.Color{true: pal.fg, false: pal.mute}[on]))
			})
			if on {
				e.Style(style.Background(pal.recessed))
			} else {
				hover(e, pal.hover)
			}
			if press(e) && (!on || len(a.stack) > 1) {
				reread()
				a.stack = []screen{{kind: s.kind, peer: cmp.Or(root.peer, a.o.state.Self)}}
			}
		}
		ui.Box().Style(style.Grow(1))
		done := ui.Row().Style(style.Width(style.Fill), style.Padding(7, 10), style.Radius(7)).Children(func() {
			// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("close").Style(style.Grow(1), style.TextColor(pal.mute))
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			label("esc").Style(style.TextColor(pal.meta))
		})
		hover(done, pal.hover)
		if press(done) {
			a.stack = nil
			a.fresh = nil
			reread()
		}
	})
}

// up is a page's way back: the page it was opened from, none for a page of Settings' menu.
func (a *app) up() func() {
	if len(a.stack) > 1 {
		return a.back
	}
	return nil
}

// generalScreen is Settings' first tab: what new conversations start on, how the machines stand,
// and the keys.
func (a *app) generalScreen() {
	pal := p()
	page(func() { header("General", "new conversations, machines, keys", nil, nil) }, func() {
		hudLabel(1, "new conversations", "").Style(style.Padding(14, 0, 2))
		d := a.starts()
		if d == nil {
			d = &Tab{} // read as it shows
		}
		{
			_, model, _ := strings.Cut(d.Model, "/")
			row := ui.Row().Key("default").Style(style.Width(style.Fill), style.Padding(10, 0, 10, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Grow(1), style.Basis(0)).Children(func() {
					ui.Text("default model").Style(style.FontSize(15), style.FontWeight(style.Weight(strong)), style.SingleLine(true))
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(cmp.Or(strings.Trim(model+" · "+d.Thinking, " ·"), map[bool]string{true: "none yet", false: "reading…"}[d.Loaded])).Style(style.FontSize(small), style.TextColor(pal.meta), style.SingleLine(true))
				})
				ui.Text("change ›").Style(style.FontWeight(style.Weight(medium)))
			})
			if press(row) {
				a.chooseModel(a.nextOn(a.o.state.Self), false)
			}
		}
		hudLabel(2, "machines", "").Style(style.Padding(18, 0, 4))
		a.magi()

		a.ensurePrefs()
		hudLabel(3, "updates", "").Style(style.Padding(18, 0, 4))
		curVer := cmp.Or(a.currentOrbVersion(), "—")
		latVer := a.latestKnownVersion()
		behind := a.updateAvailable()
		statusText := a.upd.status
		if statusText == "" {
			if behind {
				statusText = "Orb " + latVer + " is available"
			} else if curVer != "—" {
				statusText = "Up to date"
			}
		}
		ui.Column().Key("updates").Style(style.Width(style.Fill), style.Gap(8), style.Padding(4, 0, 4, 0)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Grow(1), style.Basis(0)).Children(func() {
					ui.Text("Orb "+curVer).Style(style.FontSize(15), style.FontWeight(style.Weight(strong)), style.SingleLine(true))
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if a.upd.err != "" {
						ui.Text(a.upd.err).Style(style.FontSize(small), style.TextColor(rupture), style.SingleLine(true))
					} else if statusText != "" {
						// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(statusText).Style(style.FontSize(small), style.TextColor(pal.meta), style.SingleLine(true))
					}
				})
				chkLbl := "Check for updates"
				if a.upd.checking {
					chkLbl = "Checking…"
				}
				if btn(chkLbl, false, pal.fg, pal.bg) && !a.upd.checking {
					a.checkForUpdates()
				}
				if behind {
					updLbl := "Update now"
					if a.upd.updating {
						updLbl = "Updating…"
					}
					if btn(updLbl, true, pal.fg, pal.bg) && !a.upd.updating {
						a.runUpdate()
					}
				}
			})
			ui.Row().Key("auto-update").Style(style.Width(style.Fill), style.Padding(4, 0, 4, 0), style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Grow(1), style.Basis(0)).Children(func() {
					ui.Text("Auto-update on startup").Style(style.FontSize(small), style.FontWeight(style.Weight(medium)))
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("Automatically update the local Orb CLI when idle").Style(style.FontSize(12), style.TextColor(pal.meta))
				})
				on := a.upd.prefs.AutoUpdate
				toggleLbl := "Off"
				if on {
					toggleLbl = "On"
				}
				// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				tBtn := hover(ui.Row().Key("auto-toggle").Style(style.Padding(3, 10), style.Radius(99), style.BorderWidth(1), style.BorderColor(pal.rule)), pal.hover)
				if on {
					tBtn.Style(style.Background(pal.fg), style.BorderWidth(1), style.BorderColor(pal.fg))
				}
				tBtn.Children(func() {
					ink := pal.mute
					if on {
						ink = pal.bg
					}
					// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(toggleLbl).Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(ink))
				})
				if press(tBtn) {
					a.setAutoUpdate(!on)
				}
			})
		})

		hudLabel(4, "keys", "").Style(style.Padding(18, 0, 4))
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, k := range [][2]string{
			{keys("K") + " · " + keys("P"), "go to a conversation, a thread"}, {keys("G") + " · pinch", "overview · live agent grid"}, {keys("T") + " · " + keys("N"), "new tab"}, {keys("W"), "close the tab (it runs on)"},
			{keys("⇧T"), "reopen the tab closed last"}, {keys("⇧W"), "close the tile"}, {keys("D") + " · " + keys("⇧D"), "split right · down"},
			{keys("[") + " · " + keys("]"), "previous · next tile"}, {keys("⇧[") + " · " + keys("⇧]") + " · ⇧← · ⇧→", "previous · next tab"},
			{map[bool]string{true: "⌃Tab · ⌃⇧Tab", false: "Ctrl+Tab · Ctrl+Shift+Tab"}[runtime.GOOS == "darwin"], "next · previous tab"},
			{keys("1") + "…" + keys("8") + " · " + keys("9"), "a tile's tabs · its last"}, {keys("⇧↩"), "zoom the tile"},
			{keys("=") + " · " + keys("-") + " · " + keys("0"), "zoom in · out · actual size"}, {map[bool]string{true: "⌃M", false: "Ctrl+M"}[runtime.GOOS == "darwin"], "model and reasoning"},
			{"⇧Tab", "cycle reasoning"}, {map[bool]string{true: "⌃O", false: "Ctrl+O"}[runtime.GOOS == "darwin"], "expand · collapse tool outputs"},
			{keys("J"), "the conversation's terminal"}, {keys("R"), "rename the active tab"}, {keys("."), "stop the turn"}, {keys(","), "settings"},
		} {
			ui.Row().Key(k[1]).Style(style.Width(style.Fill), style.Padding(3, 0, 3, 0), style.Gap(12), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): .Width(map[bool]float32{true: 132, false: 180}[runtime.GOOS == "darwin"]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Width(map[bool]float32{true: 132, false: 180}[runtime.GOOS == "darwin"])).Children(func() { keycap(k[0]) })
				// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(k[1]).Style(style.FontSize(small), style.TextColor(pal.mute))
			})
		}
	})
}
