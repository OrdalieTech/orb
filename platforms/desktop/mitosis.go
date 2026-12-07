package main

import (
	"fmt"
	"github.com/OrdalieTech/orb/internal/qr"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// pairing is what the Mitosis screens keep from frame to frame.
var pairing struct {
	code, from string // the code on the join screen, and the one it opened with
	read       string // the code the view last said what it is
	inviter    string // the device that made it
	expires    int64  // seconds
	editing    bool
	err        string
	paired     time.Time         // when the other device said yes
	inviting   bool              // an invitation is being made
	invited    bool              // one was asked for since the app started
	updating   map[string]string // what updating each device came to

	// Spread Mitosis state (inviteScreen).
	spreadLoaded  bool
	spreadLoading bool
	spread        SpreadInfo
	sshTarget     string
	sshBusy       bool
	sshStatus     string
	sshErr        string
}

// fingerprint is the start of a fingerprint, large enough to compare at a glance.
func fingerprint(id string, n int) string {
	id = id[strings.LastIndex(id, ":")+1:]
	return id[:min(n, len(id))]
}

// countdown is what is left of an invitation, as m:ss; it draws again each second.
func countdown(expires int64) (string, bool) {
	c := ui.Current()
	left := max(expires-time.Now().Unix(), 0)
	c.After(time.Second, func() {})
	return fmt.Sprintf("%d:%02d", left/60, left%60), left > 0
}

// newer reports whether version a is past b, by their major.minor.patch.
func newer(a, b string) bool {
	parts := func(v string) [3]int {
		var p [3]int
		v, _, _ = strings.Cut(v, "-")
		for i, s := range strings.SplitN(v, ".", 3) {
			p[i], _ = strconv.Atoi(s)
		}
		return p
	}
	x, y := parts(a), parts(b)
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

func (a *app) mitosisScreen() {
	o, pal := a.o, p()
	sub := "starting"
	if o.state.Up {
		sub = "on · peer to peer"
	}
	page(func() { header("Mitosis", sub, a.up(), nil) }, func() {
		// One code pairs two devices: the other shows it, this one takes it, the other says yes.
		// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(style.Fill), style.Padding(16), style.Radius(pane), style.BorderWidth(1), style.BorderColor(pal.rule), style.Gap(8)).Children(func() {
			ui.Text("Pair a device").Style(style.FontSize(title), style.FontWeight(style.Weight(strong)))
			// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("On the other computer, run").Style(style.TextColor(pal.mute))
			// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Padding(7, 12), style.Radius(soft), style.BorderWidth(1), style.BorderColor(pal.rule)).Children(func() {
				ui.Text("orb mitosis").Style(style.FontWeight(style.Weight(strong))).Selectable()
			})
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("then paste the code it shows. It asks you to approve this computer there; or invite it from here.").Style(style.FontSize(small), style.TextColor(pal.meta))
			ui.Row().Style(style.Gap(8), style.Padding(6, 0, 6, 0)).Children(func() {
				if btn("paste code", true, pal.fg, pal.bg) {
					a.push(screen{kind: "join", arg: strings.TrimSpace(mygo.Clipboard.ReadText())})
				}
				if btn("invite a device", false, pal.fg, pal.bg) {
					a.push(screen{kind: "invite"})
				}
			})
		})
		var peers []Machine
		connected := 0
		for _, m := range o.home.Machines {
			if !m.Self {
				peers = append(peers, m)
				if m.Connected {
					connected++
				}
			}
		}
		state := "none yet"
		if len(peers) > 0 {
			state = fmt.Sprintf("%d / %d connected", connected, len(peers))
		}
		section("devices", state, func() {
			for _, m := range peers {
				// TODO(mygo 1.0): peerRow no longer takes a context: give the key to the element it makes with .Key
				a.peerRow(m)
			}
		})
		ui.Box().Style(style.Height(6))
		section(device, "", func() {
			// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(o.state.Self).Style(style.FontSize(small), style.TextColor(pal.mute)).Selectable()
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("Each device is approved by fingerprint on its own screen. Pairs stay paired and reconnect by themselves; forget revokes one.").
				Style(style.FontSize(labelSize+1), style.TextColor(pal.meta), style.Padding(12, 0, 12, 0))
		})
	})
}

func (a *app) peerRow(m Machine) {
	o, pal := a.o, p()
	busy := false
	for _, r := range m.Running {
		busy = busy || r.Busy
	}
	row := ui.Row().Style(style.Width(style.Fill), style.Padding(12, 0, 12, 0), style.Gap(12))
	row.Children(func() {
		// Its own hue, as its threads have it; dim while it is away.
		ink := hue(o.hue(m.ID), pal.fg)
		if !m.Connected {
			ink = pal.rule
		}
		dot(ink, 8, busy, false)
		ui.Column().Style(style.Grow(1), style.Basis(0)).Children(func() {
			name := ui.Text(m.Name).Style(style.FontSize(16), style.SingleLine(true))
			if m.Connected {
				name.Style(style.FontWeight(style.Weight(strong)))
			} else {
				name.Style(style.TextColor(pal.meta))
			}
			parts := []string{"disconnected"}
			if m.Connected {
				parts[0] = strconv.Itoa(len(m.Running)) + " session"
				if len(m.Running) != 1 {
					parts[0] += "s"
				}
			}
			parts = append(parts, fingerprint(m.ID, 6))
			if m.Version != "" {
				parts = append(parts, "orb "+m.Version)
			}
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(strings.Join(parts, " · ")).Style(style.FontSize(labelSize+1), style.TextColor(pal.meta), style.SingleLine(true))
			next := o.state.Latest
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if u := pairing.updating[m.ID]; u != "" {
				if next != "" && m.Version != "" && !newer(next, m.Version) && strings.Contains(strings.ToLower(u), "restarting") {
					delete(pairing.updating, m.ID)
				} else {
					// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(u).Style(style.FontSize(labelSize+1), style.TextColor(pal.mute))
				}
			}
		})
		// A device behind the latest release updates from here (its Orb swaps itself and restarts Mitosis).
		next := o.state.Latest
		if next != "" && m.Version != "" && m.Connected && newer(next, m.Version) && pairing.updating[m.ID] == "" {
			if btn("update", false, pal.fg, pal.bg) {
				if pairing.updating == nil {
					pairing.updating = map[string]string{}
				}
				pairing.updating[m.ID] = "updating to " + next + "…"
				then(o, func(r string, err error) {
					if err != nil {
						r = err.Error()
					}
					pairing.updating[m.ID] = r
				}, "update", "machine", m.ID)
			}
		}
		// Named here (it may not say its own name), or forgotten.
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if press(ui.Row().Style(style.Padding(4, 8)).Children(func() {
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("⋯").Style(style.FontSize(20), style.TextColor(pal.meta))
		}).Tooltip("Rename or forget")) {
			a.picker = &picker{title: m.Name, options: []string{"rename", "forget · revoke its access"}, pick: func(s string) {
				if s == "rename" {
					a.rename = &renaming{name: m.Name, apply: func(name string) { o.send("rename", "machine", m.ID, "name", name) }}
					return
				}
				o.send("forget", "machine", m.ID)
			}}
		}
	})
	row.Style(style.Hover(style.Background(pal.raised)))
	if press(row) {
		switch {
		case len(m.Running) > 0:
			a.open("i:" + m.Running[0].Instance)
		case m.Launch:
			a.explore(m.ID)
		}
	}
	rule(pal.rule)
}

func (a *app) inviteScreen() {
	o, pal := a.o, p()
	inv := o.state.Invitation
	if inv != nil {
		pairing.inviting = false
	}
	loadSpread := func() {
		pairing.spreadLoaded, pairing.spreadLoading = true, true
		then(o, func(info SpreadInfo, err error) {
			pairing.spreadLoading = false
			if err == nil {
				pairing.spread = info
			}
		}, "spread.info")
	}
	invite := func() {
		pairing.inviting, pairing.invited = true, true
		pairing.sshStatus, pairing.sshErr = "", ""
		loadSpread()
		then(o, func(_ any, err error) {
			if err != nil {
				pairing.inviting = false
				a.say(err.Error())
			}
		}, "invite")
	}
	// Asked for once on its own; again only by "new code", so a refusal is not asked again each frame.
	if inv == nil && !pairing.invited {
		invite()
	}
	if !pairing.spreadLoaded {
		loadSpread()
	}

	left, valid := "creating…", false
	code := ""
	if inv != nil {
		left, valid = countdown(inv.Expires)
		left += " · single use"
		if !valid {
			left = "expired"
		}
		code = inv.Code
	}

	runSSH := func(target string) {
		target = strings.TrimSpace(target)
		if target == "" || code == "" || !valid || pairing.sshBusy {
			return
		}
		pairing.sshTarget = target
		pairing.sshBusy = true
		pairing.sshStatus = "spreading to " + target + "…"
		pairing.sshErr = ""
		then(o, func(res SpreadSSHResult, err error) {
			pairing.sshBusy = false
			if err != nil {
				pairing.sshStatus = ""
				pairing.sshErr = err.Error()
				return
			}
			if !res.OK {
				pairing.sshStatus = ""
				pairing.sshErr = strings.TrimSpace(res.Output)
				if pairing.sshErr == "" {
					pairing.sshErr = "SSH spread failed on " + target
				}
				return
			}
			msg := strings.TrimSpace(res.Output)
			if msg == "" {
				msg = "spread to " + target + " — approve fingerprint when it connects"
			}
			pairing.sshStatus = msg
			pairing.sshErr = ""
		}, "spread.ssh", "target", target, "code", code)
	}

	installAndJoin := "command -v orb >/dev/null || curl -fsSL https://raw.githubusercontent.com/OrdalieTech/orb/main/scripts/install.sh | sh; orb mitosis join " + code
	joinOnly := "orb mitosis join " + code
	browserURL := "https://netapy.com/orb/#" + code
	if code == "" {
		installAndJoin += "…"
		joinOnly += "…"
		browserURL += "…"
	}

	page(func() {
		header("Spread Mitosis", left, a.back, func() {
			if (inv == nil && !pairing.inviting || inv != nil && !valid || valid) && btn("new code", !valid && !pairing.inviting, pal.fg, pal.bg) {
				invite()
			}
		})
	}, func() {
		// 1. Spread over SSH
		section("spread over ssh", "", func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				in := field(&pairing.sshTarget, "ssh user@host or ~/.ssh/config alias", false)
				in.Style(style.Grow(1), style.Basis(0), style.FontSize(small))
				in.OnSubmit(func() {
					runSSH(pairing.sshTarget)
				})
				btnLabel := "spread"
				if pairing.sshBusy {
					btnLabel = "spreading…"
				}
				if btn(btnLabel, valid && !pairing.sshBusy && strings.TrimSpace(pairing.sshTarget) != "", pal.fg, pal.bg) {
					runSSH(pairing.sshTarget)
				}
			})
			if pairing.sshBusy || pairing.sshStatus != "" {
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Padding(6, 0, 2)).Children(func() {
					dot(pal.fg, 6, pairing.sshBusy, false)
					ui.Text(pairing.sshStatus).Style(style.Grow(1), style.Basis(0), style.FontSize(12), style.TextColor(pal.mute), style.MaxLines(3))
				})
			}
			if pairing.sshErr != "" {
				ui.Text(pairing.sshErr).Style(style.FontSize(12), style.TextColor(rupture), style.MaxLines(4), style.Padding(6, 0, 2))
			}
			if len(pairing.spread.SSHHosts) > 0 {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6), style.Padding(8, 0, 2)).Children(func() {
					for _, h := range pairing.spread.SSHHosts {
						h := h
						tip := h.Hostname
						if h.User != "" && h.Hostname != "" {
							tip = h.User + "@" + h.Hostname
						} else if h.User != "" {
							tip = h.User + "@" + h.Alias
						}
						if h.Port != 0 && h.Port != 22 {
							tip += ":" + strconv.Itoa(h.Port)
						}
						if tip == "" {
							tip = h.Alias
						}
						active := pairing.sshTarget == h.Alias
						chip := ui.Row().Key("ssh:"+h.Alias).Style(style.Padding(4, 10), style.Radius(soft), style.BorderWidth(1), style.BorderColor(map[bool]style.Color{true: pal.fg, false: pal.rule}[active]), style.Align(style.Center))
						if active {
							chip.Style(style.Background(pal.recessed))
						} else {
							hover(chip, pal.hover)
						}
						chip.Children(func() {
							ui.Text(h.Alias).Style(style.FontSize(12), style.FontWeight(style.Weight(map[bool]int{true: medium, false: 400}[active])), style.TextColor(map[bool]style.Color{true: pal.fg, false: pal.mute}[active]), style.SingleLine(true))
						})
						chip.Tooltip(tip + " · click to fill, double-click to spread")
						chip.OnPointer(func(e ui.PointerEvent) {
							if e.Kind == ui.PointerPress && e.Clicks >= 2 {
								runSSH(h.Alias)
							}
						})
						if press(chip) {
							pairing.sshTarget = h.Alias
						}
					}
				})
			}
		})

		ui.Box().Style(style.Height(12))

		// 2. Quick Copy for Any Surface
		section("quick copy", "", func() {
			ink := pal.meta
			if valid {
				ink = pal.fg
			}
			// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Width(style.Fill), style.Padding(12), style.Radius(pane), style.BorderWidth(1), style.BorderColor(pal.rule), style.Gap(8)).Children(func() {
				// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(installAndJoin).Style(style.FontSize(11.5), style.TextColor(ink)).Selectable()
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
					if code != "" && valid && btn("copy install + join", true, pal.fg, pal.bg) {
						mygo.Clipboard.WriteText(installAndJoin)
						a.say("copied install + join")
					}
					if code != "" && valid && btn("copy join", false, pal.fg, pal.bg) {
						mygo.Clipboard.WriteText(joinOnly)
						a.say("copied join command")
					}
					if code != "" && valid && btn("copy browser link", false, pal.fg, pal.bg) {
						mygo.Clipboard.WriteText(browserURL)
						a.say("copied browser link")
					}
				})
			})

			var foundClients []DetectedClient
			for _, cl := range pairing.spread.Clients {
				if cl.Found {
					foundClients = append(foundClients, cl)
				}
			}
			if len(foundClients) > 0 && code != "" && valid {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6), style.Align(style.Center), style.Padding(8, 0, 2)).Children(func() {
					for _, cl := range foundClients {
						cl := cl
						name := cl.Name
						if name == "" {
							name = cl.ID
						}
						// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						chip := hover(ui.Row().Key("client:"+cl.ID).Style(style.Padding(4, 10), style.Radius(soft), style.BorderWidth(1), style.BorderColor(pal.rule), style.Align(style.Center)), pal.hover)
						chip.Children(func() {
							// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text("hand to "+name).Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(pal.fg), style.SingleLine(true))
						})
						if press(chip.Tooltip("Copy a ready-to-paste prompt for " + name)) {
							prompt := fmt.Sprintf("Install Orb if not already installed and join this Mitosis mesh by running:\n\n%s\n", installAndJoin)
							mygo.Clipboard.WriteText(prompt)
							a.say("copied prompt for " + name)
						}
					}
				})
			}
		})

		ui.Box().Style(style.Height(12))

		// 3. Mobile QR code & waiting status
		section("mobile qr", left, func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(16), style.Align(style.Center)).Children(func() {
				if valid {
					qrCode(code, 168)
				}
				ui.Column().Style(style.Grow(1), style.Basis(0), style.Gap(8)).Children(func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						dot(pal.mute, 7, true, false)
						// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text("waiting for the other device").Style(style.FontSize(small), style.TextColor(pal.mute))
					})
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("Scan with Orb on iOS or Android, or open the browser link on any device. You approve it here by fingerprint once it claims the code. Single use, valid for ten minutes.").
						Style(style.FontSize(labelSize+1), style.TextColor(pal.meta))
					if code != "" && valid {
						ui.Row().Style(style.Gap(8)).Children(func() {
							if btn("copy code", false, pal.fg, pal.bg) {
								mygo.Clipboard.WriteText(code)
								a.say("copied code")
							}
						})
					}
				})
			})
		})
	})
}

func (a *app) joinScreen(code string) {
	c := ui.Current()
	o, pal := a.o, p()
	if pairing.from != code {
		pairing.from, pairing.code, pairing.err, pairing.editing, pairing.paired = code, code, "", false, time.Time{}
	}
	// What the code is, as the view reads it: an invitation from which device, until when.
	if text := strings.TrimSpace(pairing.code); text != pairing.read {
		pairing.read = text
		pairing.inviter, pairing.expires = "", 0
		then(o, func(r struct {
			Peer    string `json:"peer"`
			Expires int64  `json:"expires"`
		}, err error) {
			if pairing.read == text && err == nil {
				pairing.inviter, pairing.expires = r.Peer, r.Expires
			}
		}, "invitation", "text", text)
	}
	pair := func() {
		pairing.err = ""
		then(o, func(_ any, err error) {
			if err != nil && err.Error() != "cancelled" {
				pairing.err = err.Error()
			}
		}, "join", "text", strings.TrimSpace(pairing.code))
	}
	// Paired: a moment to read it, then back where the app was.
	state := o.state.Joining
	if state == "paired" {
		if pairing.paired.IsZero() {
			pairing.paired = time.Now()
		}
		if time.Since(pairing.paired) > 1100*time.Millisecond {
			o.send("join.cancel")
			a.show(a.tab)
			return
		}
		c.After(1100*time.Millisecond, func() { a.bump() })
	}
	page(func() { header("Pair", "", func() { o.send("join.cancel"); a.back() }, nil) }, func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if state == "" {
			if !pairing.editing && pairing.inviter != "" {
				// A valid code reads as what it is: an invitation from one device, for a while.
				// TODO(mygo 1.0): .Border(pal.rule) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(style.Width(style.Fill), style.Padding(16), style.Radius(pane), style.BorderWidth(1), style.BorderColor(pal.rule)).Children(func() {
					label("invitation from")
					ui.Text(fingerprint(pairing.inviter, 8)).Style(style.FontSize(28), style.FontWeight(style.Weight(strong)), style.Padding(8, 0, 8, 0))
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(pairing.inviter).Style(style.FontSize(labelSize+1), style.TextColor(pal.meta)).Selectable()
					ui.Row().Style(style.Width(style.Fill), style.Padding(12, 0, 12, 0)).Children(func() {
						left, valid := countdown(pairing.expires)
						t := ui.Text("valid "+left+" · single use").Style(style.Grow(1), style.FontSize(small), style.TextColor(pal.mute))
						if !valid {
							t.Style(style.TextColor(rupture))
						}
						// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						if press(ui.Text("edit").Style(style.FontSize(small), style.TextColor(pal.meta))) {
							pairing.editing = true
						}
					})
				})
				// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("Pairing lets that device read and drive this computer's conversations. Once it approves this computer, you get its conversations and can start Orb in its folders. Pair only with a device you know.").
					Style(style.FontSize(labelSize+1), style.TextColor(pal.meta))
			} else {
				// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("Paste the code from  orb mitosis.").Style(style.TextColor(pal.mute))
				ui.TextAreaBase(a.strSig("pairing-code", &pairing.code)).Placeholder("orb-mitosis:v1:…").Style(style.PlaceholderColor(pal.meta), style.FontSize(12), style.Width(style.Fill), style.MinHeight(120), style.Padding(16), style.Radius(pane), style.BorderWidth(1), style.BorderColor(pal.fg)).AutoFocus()
				if pairing.inviter != "" {
					// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("from "+fingerprint(pairing.inviter, 8)).Style(style.FontSize(labelSize+1), style.TextColor(pal.meta))
				}
			}
			ui.Row().Style(style.Gap(8)).Children(func() {
				if btn("pair", true, pal.fg, pal.bg) && strings.TrimSpace(pairing.code) != "" {
					pair()
				}
				if btn("paste", false, pal.fg, pal.bg) {
					pairing.code = strings.TrimSpace(mygo.Clipboard.ReadText())
				}
			})
			if pairing.err != "" {
				ui.Text(pairing.err).Style(style.TextColor(rupture))
			}
			return
		}
		heading, sub := "Approve on the other device", "On it, answer y. It shows this computer as"
		if state == "paired" {
			heading, sub = "Paired", "The other device said yes. Its sessions appear on Home."
		}
		ui.Text(heading).Style(style.FontSize(24), style.FontWeight(style.Weight(strong)), style.Padding(12, 0, 0, 0))
		// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(sub).Style(style.TextColor(pal.mute))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if state != "paired" {
			// The fingerprint exactly as the terminal prints it, its start large enough to compare at a glance.
			ui.Text(fingerprint(o.state.Self, 8)).Style(style.FontSize(28), style.FontWeight(style.Weight(strong)))
			// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(o.state.Self).Style(style.FontSize(small), style.TextColor(pal.meta)).Selectable()
			ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Padding(8, 0, 0, 0)).Children(func() {
				dot(pal.mute, 8, true, false)
				waiting := "waiting for the yes"
				if state == "claiming" {
					waiting = "reaching the other device"
				}
				// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(waiting).Style(style.Grow(1), style.TextColor(pal.mute))
				if btn("cancel", false, pal.fg, pal.bg) {
					o.send("join.cancel")
				}
			})
		}
	})
}

// pairRequest is someone claiming this computer's invitation: its fingerprint, and the owner's yes or no.
func (a *app) pairRequest(claim Claim) {
	a.interrupt(Ask{
		ID:      "pair:" + claim.Claimant,
		Owner:   "mitosis",
		Title:   "Pair with " + fingerprint(claim.Claimant, 8) + "?",
		Message: "Check the other device shows this fingerprint:\n" + claim.Claimant + "\nAllowing lets it read and drive this computer's conversations, run what they run, and start Orb here.",
		Choices: []string{"allow", "deny"},
	}, func(v *string) {
		// Answered once: the claim stays in the view's state until its next reading of the machines.
		a.answered = claim.Claimant
		if v != nil && *v == "allow" {
			a.o.send("approve")
		} else {
			a.o.send("deny")
		}
	})
}

// qrCode draws text as a QR code, module by module, sharp at any size, ink on paper whatever the theme.
func qrCode(text string, size float32) {
	code, err := qr.Encode([]byte(text))
	if err != nil || len(code) == 0 {
		return
	}
	ui.Box().Style(style.Width(size), style.Height(size), style.Padding(10), style.Radius(soft), style.Background(light.bg)).Draw(func(p *ui.Painter, r ui.Rect) {
		m := (r.W - 20) / float32(len(code))
		for y, row := range code {
			for x, dark := range row {
				if dark {
					p.Fill(ui.Rect{X: r.X + 10 + float32(x)*m, Y: r.Y + 10 + float32(y)*m, W: m + 0.5, H: m + 0.5}, charcoal, 0)
				}
			}
		}
	})
}
