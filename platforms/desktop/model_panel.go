package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// modelSheet is the model selector (docs/DESIGN.md "Model selector"): a small panel out of the
// composer's model chip (300 wide), one fill step up and flat. Typing filters at once, as no box
// says but its `filter N models` hint; the models are grouped by provider, each with its 5-hour
// window used at right (amber from half); a row per model in Term Curly 13, a tick on the
// current one, `default` on the default, which the row sets (set default, or ⌥⏎); one row of
// reasoning keys; and a footer with the account and providers ›. ↑↓ ⏎ esc work as in every
// list. It mounts once per opening, so streaming never moves it or loses the typing.
func (a *app) modelSheet() {
	o, pal := a.o, p()
	if a.modelScroll == nil {
		a.modelScroll = ui.NewScrollState()
	}
	if a.modelFilterRev == nil {
		a.modelFilterRev = ui.NewSignal(0)
	}
	if a.modelPickSig == nil {
		a.modelPickSig = ui.NewSignal(a.modelPick)
	} else {
		a.modelPickSig.Set(a.modelPick)
	}
	bumpFilter := func() { a.modelFilterRev.Set(a.modelFilterRev.Peek() + 1) }
	currentTab := func() *Tab {
		if a.model == next {
			return a.defaults[a.defaultOf]
		}
		return o.tab(a.model)
	}
	t0 := currentTab()
	if t0 == nil {
		return
	}
	if a.accountsOf != t0.Peer {
		a.accountsOf, a.accounts = t0.Peer, nil
		peer := t0.Peer
		then(o, func(list []Account, err error) {
			if a.accountsOf == peer {
				a.accounts = list
				bumpFilter()
			}
		}, "accounts", "machine", peer)
	}
	// What the panel lists, in the order it shows them: grouped by provider, filtered by typing.
	shown := func(t *Tab) []Model {
		if t == nil {
			return nil
		}
		def := ""
		if d := a.defaults[t.Peer]; d != nil {
			def = d.Model
		}
		return listModels(t.Models, strings.TrimSpace(a.query), t.Model, def, a.modelOlder)
	}
	closeModel := func() {
		a.model, a.query, a.modelOlder = "", "", false
		a.restorePromptFocus()
	}
	pickModel := func(t *Tab, id string) {
		if t == nil {
			return
		}
		if id == "" { // the older models' row
			a.modelOlder = true
			bumpFilter()
			return
		}
		if t.ID == "" {
			a.makeDefault(t.Peer, id, "")
		} else {
			t.Model = id
			o.send("model", "tab", t.ID, "name", id)
		}
		closeModel()
		a.bump()
	}
	setDefault := func(t *Tab, id string) {
		if t != nil {
			a.makeDefault(t.Peer, id, "")
			bumpFilter()
		}
	}
	setLevel := func(l string) {
		t := currentTab()
		if t == nil {
			return
		}
		t.Thinking = l
		if t.ID == "" {
			a.makeDefault(t.Peer, "", l)
		} else {
			o.send("thinking", "tab", t.ID, "name", l)
		}
		bumpFilter()
	}
	shiftReasoning := func(delta int) {
		t := currentTab()
		if t == nil || len(t.Levels) < 2 {
			return
		}
		at := max(slices.Index(t.Levels, t.Thinking), 0)
		setLevel(t.Levels[(at+delta+len(t.Levels))%len(t.Levels)])
	}
	kb := newKBList(&a.modelPick, true)
	a.modelPickSig = kb.pickSig
	chosen := func() (string, bool) {
		vis := shown(currentTab())
		if len(vis) == 0 {
			return "", false
		}
		return vis[clampIndex(a.modelPick, len(vis))].ID, true
	}

	open := true
	body := func() {
		ui.Shortcut(0, ui.KeyDown, func() { kb.move(1, len(shown(currentTab()))) })
		ui.Shortcut(0, ui.KeyUp, func() { kb.move(-1, len(shown(currentTab()))) })
		ui.Shortcut(ui.Ctrl, ui.KeyN, func() { kb.move(1, len(shown(currentTab()))) })
		ui.Shortcut(ui.Ctrl, ui.KeyP, func() { kb.move(-1, len(shown(currentTab()))) })
		ui.Shortcut(0, ui.KeyEnter, func() {
			if id, ok := chosen(); ok {
				pickModel(currentTab(), id)
			}
		})
		ui.Shortcut(ui.Alt, ui.KeyEnter, func() {
			if id, _ := chosen(); id != "" {
				setDefault(currentTab(), id)
			}
		})
		ui.Shortcut(ui.Shift, ui.KeyTab, func() { shiftReasoning(1) })
		ui.Shortcut(0, ui.KeyLeft, func() {
			if strings.TrimSpace(a.query) == "" {
				shiftReasoning(-1)
			}
		})
		ui.Shortcut(0, ui.KeyRight, func() {
			if strings.TrimSpace(a.query) == "" {
				shiftReasoning(1)
			}
		})
		ui.Shortcut(0, ui.KeyEscape, func() { closeModel(); a.bump() })

		ui.Column().Style(s.Width(s.Fill), s.Padding(6), s.Background(s.LightDark(light.raised, dark.sunk))).Children(func() {
			// Typing filters at once: the line says what it filters, no box around it.
			ui.Row().Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 8), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("›").Style(s.Font(machine), s.FontSize(secondary), s.TextColor(pal.faint))
				sig := a.strSig("model-filter", &a.query)
				in := ui.TextInputBase(sig).Placeholder(func() string {
					_ = a.modelFilterRev.Get()
					n := 0
					if t := currentTab(); t != nil {
						n = len(t.Models)
					}
					return fmt.Sprintf("filter %d model%s", n, map[bool]string{true: "", false: "s"}[n == 1])
				})
				in.Label("Filter models").Style(s.Grow(1), s.Basis(0), s.Padding(0), s.Background(s.Transparent), s.BorderWidth(0),
					s.Font(machine), s.FontSize(secondary), s.TextColor(pal.fg), s.PlaceholderColor(pal.faint), s.CaretColor(pal.amber))
				in.OnChange(func() {
					a.query = sig.Peek()
					kb.lockPointer()
					kb.set(0)
					a.modelScroll.ScrollTo(0, 0)
					bumpFilter()
				})
				in.OnSubmit(func() {
					if id, ok := chosen(); ok {
						pickModel(currentTab(), id)
					}
				})
				in.AutoFocus()
			})
			// The models, by provider, each provider with its 5-hour window used.
			ui.ScrollView().Key("model-sheet-scroll").TrackScroll(a.modelScroll).OnPointerMove(kb.onPointerMove).
				Style(s.Width(s.Fill), s.MaxHeight(340), s.Overflow(s.Scroll), s.Shrink(1)).Children(func() {
				type listKey struct {
					query, cur, def string
					n, accounts     int
					loaded          bool
					rev             int
				}
				ui.DynamicOn(func() listKey {
					_ = a.bothRev()
					rev := a.modelFilterRev.Get()
					t := currentTab()
					if t == nil {
						return listKey{}
					}
					var def string
					if d := a.defaults[t.Peer]; d != nil {
						def = d.Model
					}
					return listKey{strings.TrimSpace(a.query), t.Model, def, len(t.Models), len(a.accounts), t.Loaded, rev}
				}, func(k listKey) {
					t := currentTab()
					if t == nil {
						return
					}
					vis := shown(t)
					kb.resetRows()
					kb.clamp(len(vis))
					last := "\x00"
					best := 0.0
					for _, m := range vis {
						best = max(best, m.Score)
					}
					for i, m := range vis {
						id, name, prov := m.ID, m.Name, modelProvider(m.ID)
						if id == "" {
							row := ui.Row().Key("older").Role(ui.RoleButton).Label(name).Style(s.Width(s.Fill), s.Height(28), s.Margin(6, 0, 0), s.Padding(0, 8), s.Gap(6), s.Radius(rowR), s.Align(s.Center))
							kb.bindRow(i, row, s.LightDark(light.recessed, dark.track))
							row.Children(func() {
								ui.Text(name).Style(s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true))
								chevronDown(pal.faint)
								ui.Spacer()
								if best > 0 {
									ui.Text("scores: Artificial Analysis").Style(s.FontSize(12), s.TextColor(pal.faint), s.SingleLine(true))
								}
							})
							onPress(row, func() { pickModel(currentTab(), "") })
							continue
						}
						if prov != last {
							last = prov
							ui.Row().Key("group:"+prov).Style(s.Width(s.Fill), s.Padding(8, 8, 2, 8), s.Align(s.End)).Children(func() {
								ui.Text(cmp.Or(prov, "models")).Style(s.Grow(1), s.FontSize(secondary), s.TextColor(pal.faint), s.SingleLine(true))
								if used, ok := a.providerUsed(t, prov); ok {
									ink := pal.faint
									if used >= 50 {
										ink = pal.amber
									}
									ui.Text(fmt.Sprintf("5h %.0f%%", used)).Style(s.Font(machine), s.FontSize(12), s.TextColor(ink), s.SingleLine(true))
								}
							})
						}
						isCur, isDef := id == t.Model, id == k.def
						row := ui.Row().Key("m:"+id).Group().Label(name).Style(s.Width(s.Fill), s.Height(28), s.Padding(0, 8), s.Gap(8), s.Radius(rowR), s.Align(s.Center))
						kb.bindRow(i, row, s.LightDark(light.recessed, dark.track))
						row.Children(func() {
							ink := pal.mute
							if isCur {
								ink = pal.fg
							}
							ui.Text(name).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(13.5), s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…")).Tooltip(id)
							switch {
							case isDef:
								ui.Text("default").Style(s.FontSize(12), s.TextColor(pal.faint), s.SingleLine(true))
							default:
								set := ui.Text("set default").Style(s.FontSize(12), s.TextColor(pal.faint), s.SingleLine(true), s.Opacity(0), s.GroupHover(s.Opacity(1))).Tooltip("Make it the default  ⌥⏎")
								onPress(set, func() { setDefault(currentTab(), id) })
							}
							if isCur {
								tick(pal.fg)
							}
							if m.Score > 0 {
								scoreBar(m.Score, best)
							}
						})
						onPress(row, func() { pickModel(currentTab(), id) })
					}
					switch {
					case len(t.Models) == 0:
						ui.Text(map[bool]string{true: "no model: connect a provider", false: "reading models…"}[t.Loaded]).Style(s.FontSize(secondary), s.TextColor(pal.faint), s.Padding(8))
					case len(vis) == 0:
						ui.Text("no model matches").Style(s.FontSize(secondary), s.TextColor(pal.faint), s.Padding(8))
					}
				})
			})
			ui.Box().Style(s.Height(6))
			// One row of reasoning keys.
			type levelKey struct {
				thinking, levels string
				rev              int
			}
			ui.DynamicOn(func() levelKey {
				_ = a.bothRev()
				rev := a.modelFilterRev.Get()
				t := currentTab()
				if t == nil {
					return levelKey{}
				}
				return levelKey{t.Thinking, strings.Join(t.Levels, ","), rev}
			}, func(levelKey) {
				t := currentTab()
				if t == nil || len(t.Levels) == 0 {
					return
				}
				renderPills := func() {
					compact := len(t.Levels) > 5
					padH := float32(7)
					if compact {
						padH = 5
					}
					for _, l := range t.Levels {
						l := l
						on := l == t.Thinking
						lbl := l
						if compact {
							lbl = strings.NewReplacer("minimal", "min", "medium", "med", "persistent", "persist").Replace(l)
						}
						key := ui.Row().Key("lv:"+l).Role(ui.RoleButton).Label(l).Style(s.Padding(2, padH), s.Radius(keyR), s.Align(s.Center))
						ink := pal.meta
						if on {
							if l == "persistent" {
								key.Style(s.Background(s.Hex("#3B6CF6")))
								ink = s.Hex("#FFFFFF")
							} else {
								key.Style(s.Background(pal.fg))
								ink = s.LightDark(light.raised, dark.sunk)
							}
						} else {
							hover(key, s.LightDark(light.recessed, dark.track))
						}
						key.Children(func() {
							ui.Text(lbl).Style(s.Font(machine), s.FontSize(12), s.TextColor(ink), s.SingleLine(true))
						})
						onPress(key, func() { setLevel(l) })
					}
				}
				if len(t.Levels) > 4 {
					ui.Column().Style(s.Width(s.Fill), s.Padding(4, 8), s.Gap(4)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
							ui.Text("reasoning").Style(s.Grow(1), s.FontSize(secondary), s.TextColor(pal.faint), s.SingleLine(true))
							if desc := reasoning[t.Thinking]; desc != "" {
								ui.Text(desc).Style(s.FontSize(11.5), s.TextColor(pal.faint), s.SingleLine(true))
							}
						})
						ui.Row().Style(s.Width(s.Fill), s.Gap(2), s.Align(s.Center)).Children(renderPills)
					})
				} else {
					ui.Row().Style(s.Width(s.Fill), s.Padding(4, 8), s.Gap(2), s.Align(s.Center)).Children(func() {
						ui.Text("reasoning").Style(s.Grow(1), s.FontSize(secondary), s.TextColor(pal.faint), s.SingleLine(true))
						renderPills()
					})
				}
			})
			// The account the model's provider uses, and the providers.
			ui.DynamicOn(func() string {
				_ = a.bothRev()
				_ = a.modelFilterRev.Get()
				t := currentTab()
				if t == nil {
					return ""
				}
				return t.Model + fmt.Sprint(len(a.accounts))
			}, func(string) {
				t := currentTab()
				if t == nil {
					return
				}
				prov, _, _ := strings.Cut(t.Model, "/")
				ui.Row().Style(s.Width(s.Fill), s.Padding(6, 8, 2), s.Gap(8), s.Align(s.Center)).Children(func() {
					a.accountKey(t, prov)
					ui.Spacer()
					more := ui.Row().Role(ui.RoleButton).Label("providers").Style(s.Radius(rowR)).Children(func() {
						ui.Text("providers ›").Style(s.FontSize(12), s.TextColor(pal.faint), s.SingleLine(true))
					}).Tooltip("Connect and edit providers  " + keys(","))
					onPress(more, func() {
						peer := t.Peer
						closeModel()
						a.stack = []screen{{kind: "providers", peer: peer}}
						a.readSettingsCounts()
						a.bump()
					})
				})
			})
		})
	}
	anchor := a.modelAnchor
	if anchor.W == 0 && anchor.H == 0 && len(a.stack) == 0 && a.active != nil && a.active.modelAt.Valid() {
		anchor = a.active.modelAt.Bounds()
		// Out of the composer's chip, the panel stands on the composer rather than over it.
		if box := a.active.boxAt; box.Valid() && box.Bounds().H > 0 && box.Bounds().Y < anchor.Y {
			anchor.H += anchor.Y - box.Bounds().Y
			anchor.Y = box.Bounds().Y
		}
		if anchor.W > 0 || anchor.H > 0 {
			a.modelAnchor = anchor
		}
	}
	// Over Settings without a key to open out of, the panel is a dialog.
	if len(a.stack) > 0 && anchor.W == 0 && anchor.H == 0 {
		a.modal(&open, 300, body, closeModel)
	} else {
		popoverRect(anchor, &open, 300, a.keyed, body, closeModel)
	}
	if !open {
		closeModel()
	}
}

// listModels are a machine's models as the selector lists them, grouped by provider in the order
// the providers first come: the current ones, the two in use whatever they are, then one row
// without an id for the older models left out, unless older shows them. Typing searches them all.
func listModels(models []Model, query, current, def string, older bool) []Model {
	left := 0
	if query != "" {
		models = fuzzyFilterModels(models, query)
	} else if !older {
		var kept []Model
		for _, m := range models {
			if !m.Older || m.ID == current || m.ID == def {
				kept = append(kept, m)
			}
		}
		models, left = kept, len(models)-len(kept)
	}
	order := map[string]int{}
	for _, m := range models {
		if prov := modelProvider(m.ID); order[prov] == 0 {
			order[prov] = len(order) + 1
		}
	}
	models = slices.Clone(models)
	slices.SortStableFunc(models, func(a, b Model) int {
		return order[modelProvider(a.ID)] - order[modelProvider(b.ID)]
	})
	if left > 0 {
		models = append(models, Model{Name: fmt.Sprintf("%d older model%s", left, map[bool]string{true: "", false: "s"}[left == 1])})
	}
	return models
}

func modelProvider(id string) string {
	prov, _, ok := strings.Cut(id, "/")
	if !ok {
		return ""
	}
	return prov
}

// scoreBar is a model's score over its share of the best one listed.
func scoreBar(score, best float64) {
	pal := p()
	ui.Column().Style(s.Width(28), s.Gap(2), s.Align(s.End)).Tooltip("Artificial Analysis Intelligence Index").Children(func() {
		ui.Text(fmt.Sprintf("%.0f", score)).Style(s.Font(machine), s.FontSize(12), s.LineHeight(1), s.TextColor(pal.faint), s.SingleLine(true))
		ui.Row().Style(s.Width(28), s.Height(2), s.Background(pal.track)).Children(func() {
			ui.Box().Style(s.Width(float32(28*score/best)), s.Height(2), s.Background(pal.fg))
		})
	})
}

// providerUsed is how much of a provider's 5-hour window its account in use has used: as the
// accounts say it, else as the conversation's plan reading does for its own provider.
func (a *app) providerUsed(t *Tab, prov string) (float64, bool) {
	for _, ac := range a.accounts {
		if ac.Provider == prov && ac.Active {
			return fiveHourUsed(&Usage{Windows: ac.Windows})
		}
	}
	if cur, _, _ := strings.Cut(t.Model, "/"); cur == prov && t.Usage != nil {
		return fiveHourUsed(t.Usage)
	}
	return 0, false
}

// accountKey is the footer's account: the one the model's provider uses on the machine, a menu
// of the others to switch to when there are more.
func (a *app) accountKey(t *Tab, prov string) {
	pal := p()
	var mine []Account
	for _, ac := range a.accounts {
		if ac.Provider == prov {
			mine = append(mine, ac)
		}
	}
	name := ""
	for _, ac := range mine {
		if ac.Active {
			name = ac.Name
		}
	}
	if name == "" && len(mine) == 0 {
		return
	}
	e := ui.Row().Role(ui.RoleButton).Label("Account").Style(s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.Text(cmp.Or(name, "choose an account")).Style(s.FontSize(12), s.TextColor(pal.faint), s.SingleLine(true), s.MaxWidth(170), s.Ellipsis("…"))
		if len(mine) > 1 {
			chevronDown(pal.faint)
		}
	})
	if len(mine) < 2 {
		return
	}
	e.Menu(panelMenu(func(m *ui.Menu) {
		for _, ac := range mine {
			m.Item(ac.Name).Checked(ac.Active).OnClick(func() {
				if ac.Active {
					return
				}
				peer := t.Peer
				then(a.o, func(_ struct{}, err error) {
					if err != nil {
						a.say(err.Error())
					}
					a.accountsOf = "" // read them again in place
					delete(a.reading, peer)
					a.readDefault(peer)
				}, "account", "machine", peer, "provider", ac.Provider, "account", ac.ID)
			})
		}
	}))
}

// tick marks the current model: a check, 10 by 7.
func tick(ink s.Color) {
	ui.Box().Style(s.Width(11), s.Height(8), s.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
		var path ui.Path
		path.MoveTo(r.X+1, r.Y+4).LineTo(r.X+4, r.Y+7).LineTo(r.X+10, r.Y+1)
		pt.StrokePath(path.Cap(ui.RoundCap).Join(ui.RoundJoin), stroke, ink)
	})
}
