package main

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// statusTab is the conversation the composer and Usage read: the one shown, else none.
func (a *app) statusTab() *Tab {
	if a.home {
		return nil
	}
	return a.o.tab(a.tab)
}

// usageFor is the plan reading for a conversation: its own, else the latest one a conversation on
// the same device has, else the latest anywhere.
func (a *app) usageFor(t *Tab) *Usage {
	if t != nil && t.Usage != nil && len(t.Usage.Windows) > 0 {
		return t.Usage
	}
	peer := a.o.state.Self
	if t != nil {
		peer = t.Peer
	} else if a.target[0] != "" {
		peer = a.target[0]
	}
	var best *Usage
	for i := range a.o.state.Tabs {
		x := &a.o.state.Tabs[i]
		if x.Usage == nil || len(x.Usage.Windows) == 0 {
			continue
		}
		mine := cmp.Or(x.Peer, a.o.state.Self) == peer
		if best == nil || mine && x.Usage.At > best.At {
			best = x.Usage
		}
	}
	return best
}

// modelName is a model as the composer names it, without its provider.
func modelName(model string) string {
	if _, m, ok := strings.Cut(model, "/"); ok {
		return m
	}
	return model
}

// levelBars draws the reasoning levels as bars of growing height, lit up to the one in use.
func levelBars(on *Tab) {
	pal := p()
	var levels []string
	for _, l := range on.Levels {
		if l != "off" {
			levels = append(levels, l)
		}
	}
	if len(levels) == 0 {
		return
	}
	now := slices.Index(levels, on.Thinking)
	ui.Row().Style(s.Gap(2), s.Align(s.End), s.Height(13), s.NoShrink(true)).Children(func() {
		for i, l := range levels {
			ink := pal.track
			if i <= now {
				ink = pal.fg
			}
			h := 4 + 9*float32(i)/float32(max(len(levels)-1, 1))
			ui.Box().Key(l).Style(s.Width(3), s.Height(h), s.Background(ink))
		}
	})
}

// asking lists the conversations a question waits in, newest first: open ones by their tab, the
// others by their key.
func (a *app) asking() (tabs []string, keys []string) {
	o := a.o
	seen := map[string]bool{}
	for _, e := range o.home.Entries {
		t := o.tab(e.Tab)
		if itemState(e, t) != "asking" || a.hiddenPeers[e.Machine] {
			continue
		}
		if t != nil {
			tabs = append(tabs, t.ID)
			seen[t.ID] = true
		} else {
			keys = append(keys, e.Key)
		}
	}
	for _, t := range o.state.Tabs {
		if t.Ask != nil && !seen[t.ID] {
			tabs = append(tabs, t.ID)
		}
	}
	return tabs, keys
}

// answerNext opens the first question waiting, in its takeover.
func (a *app) answerNext() {
	tabs, keys := a.asking()
	switch {
	case len(tabs) > 0:
		a.answer(tabs[0])
	case len(keys) > 0:
		a.open(keys[0])
	}
}

// answer shows a conversation and its question, put off or not.
func (a *app) answer(tab string) {
	delete(a.later, tab)
	a.show(tab)
}

// openUsage shows 活動限界 in the main pane at once, on what was read last, and reads the accounts
// again, which refresh it in place; its orbits draw in once per opening, unless it is opened often.
func (a *app) openUsage() {
	defer a.bump()
	if a.usageOpen {
		a.usageOpen = false
		return
	}
	peer := a.o.state.Self
	if t := a.statusTab(); t != nil {
		peer = cmp.Or(t.Peer, peer)
	}
	a.reloadAccounts(peer)
	a.usageOpen, a.overview = true, false
	a.usageOpened = time.Time{}
	a.usageInstant = often("usage")
}

// windowWords names a plan window in a sentence: the 5-hour window, the weekly window.
func windowWords(name string) string {
	n := strings.TrimSpace(name)
	switch strings.ToLower(n) {
	case "5h":
		return "5-hour window"
	case "7d", "week", "weekly":
		return "weekly window"
	case "month", "monthly", "30d":
		return "monthly window"
	case "rolling":
		return "rolling window"
	case "day", "1d", "24h":
		return "daily window"
	}
	if lead, ok := strings.CutSuffix(n, " 7d"); ok {
		return lead + " weekly window"
	}
	if lead, ok := strings.CutSuffix(n, " 5h"); ok {
		return lead + " 5-hour window"
	}
	return n + " window"
}

// resetsWhen says when a window resets: "resets in 3 h 42 min, at 22:24" within a day, else
// "resets Thursday at 09:00"; "" when unknown.
func resetsWhen(ms int64, now time.Time) string {
	if ms <= 0 {
		return ""
	}
	at := time.UnixMilli(ms).In(now.Location())
	d := at.Sub(now)
	if d <= 0 {
		return ""
	}
	if d < 24*time.Hour {
		m := int(math.Ceil(d.Minutes()))
		if m < 60 {
			return fmt.Sprintf("resets in %d min, at %s", m, at.Format("15:04"))
		}
		return fmt.Sprintf("resets in %d h %02d min, at %s", m/60, m%60, at.Format("15:04"))
	}
	if d < 6*24*time.Hour {
		return "resets " + at.Format("Monday") + " at " + at.Format("15:04")
	}
	return "resets " + at.Format("Jan 2") + " at " + at.Format("15:04")
}

// providerWord names a model's provider as its plan is sold: anthropic is Claude.
func providerWord(model string) string {
	prov, _, ok := strings.Cut(model, "/")
	if !ok {
		return ""
	}
	switch prov {
	case "anthropic":
		return "Claude"
	case "openai", "openai-codex":
		return "ChatGPT"
	case "google", "google-gemini-cli":
		return "Gemini"
	}
	return prov
}

// planName is a plan as its header says it: Claude Max.
func planName(t *Tab, u *Usage) string {
	plan := u.Plan
	if plan != "" {
		plan = strings.ToUpper(plan[:1]) + plan[1:]
	}
	model := ""
	if t != nil {
		model = t.Model
	}
	return strings.Join(nonEmpty(providerWord(model), plan), " ")
}

// usageAccount is an account as Usage shows it: "Anthropic", "Max", "alex@acme.dev", its windows.
type usageAccount struct {
	provider, plan, name string
	windows              []Window
	note                 string // what its row says without windows: no limits reported, not read yet
}

// usageAccounts is what Usage shows for a conversation: the account it runs on (its provider's
// account in use, with the conversation's own reading of the windows when it has one), every other
// connected account, and a line that counts them and says when they were read.
func (a *app) usageAccounts(t *Tab) (cur *usageAccount, others []usageAccount, summary string) {
	peer := a.o.state.Self
	if t != nil {
		peer = cmp.Or(t.Peer, peer)
	}
	pg := a.providerPage(peer)
	u := a.usageFor(t)
	prov := ""
	if t != nil {
		prov, _, _ = strings.Cut(t.Model, "/")
	}
	name := func(ac Account) string { n, _, _ := strings.Cut(cmp.Or(ac.ProviderName, ac.Provider), " ("); return n }
	title := func(s string) string {
		if s == "" {
			return s
		}
		return strings.ToUpper(s[:1]) + s[1:]
	}
	in := -1
	for i, ac := range pg.accounts {
		if ac.Provider == prov && (ac.Active || in < 0) {
			in = i
		}
	}
	if in >= 0 || u != nil && len(u.Windows) > 0 {
		cur = &usageAccount{}
		if in >= 0 {
			ac := pg.accounts[in]
			cur.provider, cur.plan, cur.name, cur.windows = name(ac), ac.Plan, cmp.Or(ac.Name, ac.ID), ac.Windows
		} else if t != nil {
			cur.provider = providerWord(t.Model)
		}
		if u != nil && len(u.Windows) > 0 {
			cur.windows, cur.plan = u.Windows, cmp.Or(cur.plan, u.Plan)
		}
		cur.plan = title(cur.plan)
	}
	read := pg.read
	if u != nil {
		read = max(read, u.At)
	}
	note := "no limits reported"
	if read == 0 {
		note = "not read yet"
	}
	if cur != nil && len(cur.windows) == 0 {
		cur.note = note
	}
	providers := map[string]bool{}
	for i, ac := range pg.accounts {
		providers[ac.Provider] = true
		if i != in {
			ua := usageAccount{name(ac), title(ac.Plan), cmp.Or(ac.Name, ac.ID), ac.Windows, ""}
			if len(ua.windows) == 0 {
				ua.note = note
			}
			others = append(others, ua)
		}
	}
	var parts []string
	if n := len(pg.accounts); n > 0 {
		parts = append(parts, fmt.Sprintf("%d account%s on %d provider%s", n, map[bool]string{true: "s"}[n != 1], len(providers), map[bool]string{true: "s"}[len(providers) != 1]))
	}
	if read > 0 {
		parts = append(parts, "read "+agoWords(read, time.Now()))
	}
	return cur, others, strings.Join(parts, " · ")
}

// usageInk is a used share's ink: fg, amber from 50%, rupture from 90%.
func usageInk(used float64) s.Color {
	pal := p()
	switch {
	case used >= 90:
		return rupture
	case used >= 50:
		return pal.amber
	}
	return pal.fg
}

// usageBody is 活動限界 below its title, width wide: the summary (a 2px read line under it while the
// accounts are read again), the account the conversation runs on (big plan orbits at left, each
// window's used percent in Thin numerals easing to new readings, with plain sentences, the account
// under its provider and plan; under 720 its name and numbers first, then the orbits at most 300
// wide, centred), then every other account as a row of one tonal group, each window a short bar
// with its percent and reset, or what it says without any. Names wrap to two lines before they cut.
// Compact is Settings' page.
func (a *app) usageBody(t *Tab, width float32, compact bool) {
	pal := p()
	now := time.Now()
	cur, others, summary := a.usageAccounts(t)
	peer := a.o.state.Self
	if t != nil {
		peer = cmp.Or(t.Peer, peer)
	}
	reading := a.providerPage(peer).reading
	if summary != "" || reading {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Margin(0, 0, 18, 0)).Children(func() {
			ui.Text(cmp.Or(summary, "reading the accounts")).Style(s.FontSize(13), s.TextColor(pal.meta), s.MaxLines(2))
			readLine(reading)
		})
	}
	if cur == nil && len(others) == 0 {
		if !reading {
			ui.Text("No plan reading yet. Orb reads the limits once a conversation has run.").Style(s.Padding(6, 2), s.FontSize(small), s.TextColor(pal.faint))
		}
		return
	}
	// A pane under 720 (this width less its 72 of margins) stacks the current account.
	stacked := compact || width < 720-72
	if cur != nil {
		ow := min(520, max(width-480, 300))
		if stacked {
			ow = min(300, width)
		}
		oh := ow * 0.65
		big := float32(58)
		if compact {
			big = 40
		}
		opened := &a.usageOpened
		if a.usageInstant || compact {
			opened = nil
		}
		numbers := func() {
			ui.Column().Style(s.Gap(1)).Children(func() {
				ui.Text(strings.Join(nonEmpty(cur.provider, cur.plan), " · ")).Style(s.FontSize(14), s.FontWeight(s.Weight(medium)), s.TextColor(pal.fg), s.MaxLines(2))
				ui.Text(strings.Join(nonEmpty(cur.name, "this conversation's provider"), " · ")).Style(s.FontSize(12.5), s.TextColor(pal.meta), s.MaxLines(2), s.Ellipsis("…")).Tooltip(cur.name)
			})
			if cur.note != "" {
				ui.Text(cur.note).Style(s.FontSize(13), s.TextColor(pal.faint))
			}
			for _, w := range cur.windows {
				used := windowUsed(w)
				ui.Row().Key(w.Name).Style(s.Gap(14), s.Align(s.End)).Children(func() {
					easedNumeral("usage:"+cur.provider+":"+cur.name+":"+w.Name, used, big, usageInk(used))
					ui.Column().Style(s.Gap(2), s.Shrink(1), s.MinWidth(0), s.Margin(0, 0, 4, 0)).Children(func() {
						ui.Text("% of the "+windowWords(w.Name)+" used").Style(s.FontSize(13.5), s.TextColor(pal.fg), s.MaxLines(2))
						if r := resetsWhen(w.Resets, now); r != "" {
							ui.Text(r).Style(s.FontSize(12.5), s.TextColor(pal.meta), s.MaxLines(2))
						}
					})
				})
			}
		}
		if stacked {
			ui.Column().Style(s.Width(s.Fill), s.Gap(14), s.Margin(0, 0, 24, 0)).Children(func() {
				numbers()
				if len(cur.windows) > 0 {
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
						orbits(windowOrbits(&Usage{Windows: cur.windows}, now), ow, oh, true, opened)
					})
				}
			})
		} else {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(28), s.Margin(0, 0, 28, 0)).Children(func() {
				if len(cur.windows) > 0 {
					orbits(windowOrbits(&Usage{Windows: cur.windows}, now), ow, oh, true, opened)
				}
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxWidth(440), s.Gap(14)).Children(numbers)
			})
		}
	}
	if len(others) == 0 {
		return
	}
	caption := "other accounts"
	if cur == nil {
		caption = "accounts"
	}
	const barGap = 28
	bar, columns := float32(230), 0
	if compact || width < 900 {
		bar = 170
	}
	for _, ac := range others {
		columns = max(columns, len(ac.windows))
	}
	// A row too narrow for its name beside its bars puts the bars on their own line under the name,
	// as wide as fits, wrapping when even that is too narrow.
	under := width < 200+float32(columns)*(bar+barGap)+28
	if under && columns > 0 {
		bar = min(bar, max(120, (width-28-barGap*float32(columns-1))/float32(columns)))
	}
	setGroup(caption, func() {
		for _, ac := range others {
			row := ui.Row().Style(s.Width(s.Fill), s.Padding(11, 14), s.Gap(18), s.Align(s.Center), s.Background(groupFill()))
			if under {
				row.Style(s.Direction(s.Vertical), s.Align(s.Start), s.Gap(10))
			}
			row.Children(func() {
				name := ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(1))
				if under {
					// Its own line: in a column, a zero basis would give it no height under the bars.
					name.Style(s.Width(s.Fill), s.Grow(0), s.Basis(s.Auto))
				}
				name.Children(func() {
					ui.Text(strings.Join(nonEmpty(ac.provider, ac.plan), " · ")).Style(s.FontSize(14), s.TextColor(pal.fg), s.MaxLines(2), s.Ellipsis("…"))
					ui.Text(ac.name).Style(s.FontSize(12.5), s.TextColor(pal.meta), s.MaxLines(2), s.Ellipsis("…")).Tooltip(ac.name)
				})
				if ac.note != "" {
					ui.Text(ac.note).Style(s.FontSize(12.5), s.TextColor(pal.faint), s.SingleLine(true), s.NoShrink(true))
					return
				}
				bars := ui.Row().Style(s.Gap(barGap), s.NoShrink(true), s.Align(s.Center))
				if under {
					bars.Style(s.Width(s.Fill), s.Wrap(true), s.GapY(8))
				}
				bars.Children(func() {
					for _, w := range ac.windows {
						windowBar(w, bar, now)
					}
					// Windows keep their columns beside the name: a row with fewer leaves the rest empty.
					if !under {
						for range columns - len(ac.windows) {
							ui.Box().Style(s.Width(bar), s.NoShrink(true))
						}
					}
				})
			})
		}
	})
}

// readLine is the 2px faint line under Usage's summary while the accounts are read again: a short
// stretch sweeping across, still under Reduce Motion. Nothing while it is not reading.
func readLine(reading bool) {
	pal := p()
	e := ui.Box().Key("read-line").Style(s.Width(s.Fill), s.Height(2))
	if !reading {
		return
	}
	e.Draw(func(pt *ui.Painter, r ui.Rect) {
		w := r.W / 4
		x := r.X
		if motion(pt) {
			k := float32(pt.Now().UnixMilli()%1200) / 1200
			x = r.X - w + (r.W+w)*k
			pt.AnimationFrame()
		}
		pt.Clip(r, 0, func() { pt.Fill(ui.Rect{X: x, Y: r.Y, W: w, H: r.H}, pal.faint, 1) })
	})
}

// easedNumeral is a used percent in Thin numerals that eases to a new reading over 240 ms, kept
// across paints by key.
func easedNumeral(key string, v float64, size float32, ink s.Color) {
	w := size * 0.62 * 3
	ui.Box().Style(s.Width(w), s.Height(size), s.NoShrink(true)).Label(fmt.Sprintf("%.0f", v)).Draw(func(pt *ui.Painter, r ui.Rect) {
		shown := eased(pt, key, v, 240*time.Millisecond)
		l := pt.ShapeText(fmt.Sprintf("%.0f", shown), s.Of(s.Font(machine), s.FontSize(size), s.FontWeight(s.Thin), s.LineHeight(1)), 0)
		pt.Text(l, r.X, r.Y+(r.H-l.Height)/2, ink)
	})
}

// windowBar is a plan window in a row: its name, a short bar (track plus used share, amber from
// 50%, rupture from 90%) and its percent, the reset under them.
func windowBar(w Window, width float32, now time.Time) {
	pal := p()
	used := windowUsed(w)
	ink := usageInk(used)
	ui.Column().Key(w.Name).Style(s.Width(width), s.NoShrink(true), s.Gap(2)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(w.Name).Style(s.Font(machine), s.FontSize(secondary), s.TextColor(pal.meta), s.SingleLine(true), s.Width(26), s.NoShrink(true))
			ui.Box().Style(s.Grow(1), s.Basis(0), s.Height(3)).Draw(func(pt *ui.Painter, r ui.Rect) {
				pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H/2 - 0.625, W: r.W, H: 1.25}, pal.track, 0)
				pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H/2 - 1.25, W: r.W * float32(used/100), H: 2.5}, ink, 0)
			})
			pct := pal.meta
			if used >= 50 {
				pct = pal.amber
			}
			ui.Text(fmt.Sprintf("%.0f%%", used)).Style(s.Font(machine), s.FontSize(secondary), s.TextColor(pct), s.SingleLine(true), s.Width(40), s.NoShrink(true), s.TextAlign(s.End))
		})
		if r, _, _ := strings.Cut(resetsWhen(w.Resets, now), ", at"); r != "" {
			ui.Text(r).Style(s.FontSize(12), s.TextColor(pal.faint), s.SingleLine(true), s.Ellipsis("…"), s.PaddingStart(34))
		}
	})
}

// usageScreen is 活動限界 in the main pane: provider quota only, for every connected account, laid
// out for the pane's width.
func (a *app) usageScreen() {
	c := ui.Current()
	pal := p()
	t := a.statusTab()
	ui.ScrollView().Key("usage").Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
		ui.DynamicOn(func() int { return int(c.Size().Get().Width - a.sidebarRenderedWidth()) }, func(pane int) {
			side := float32(32)
			if pane < 720 {
				side = 20
			}
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(1080), s.Margin(0, s.AutoMargin), s.Padding(0, side, 40, side)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Padding(26, 4, 4, 4), s.Gap(16), s.Align(s.End)).DragWindow().Children(func() {
					kanji("活動限界", 34, pal.fg)
					ui.Text("Usage").Style(s.FontSize(16), s.FontWeight(s.Weight(strong)), s.TextColor(pal.fg), s.SingleLine(true), s.Margin(0, 0, 1, 0))
				})
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, 4)).Children(func() {
					a.usageBody(t, min(float32(pane), 1080)-2*side-8, false)
				})
			})
		})
	})
}

// agoWords says how long ago in words, as "read 2 min ago" does.
func agoWords(ms int64, now time.Time) string {
	d := now.Sub(time.UnixMilli(ms))
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d d ago", int(d.Hours()/24))
}
