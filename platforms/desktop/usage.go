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

// openUsage shows 活動限界 in the main pane; its orbits draw in once per opening, unless it is
// opened often.
func (a *app) openUsage() {
	if a.usageOpen {
		a.usageOpen = false
		return
	}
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
		return fmt.Sprintf("resets in %d h %d min, at %s", m/60, m%60, at.Format("15:04"))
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

// usageScreen is 活動限界: the plan's windows as big orbits at left, each window's used share in
// Thin numerals with plain sentences beside them, and the context dial of the conversation shown.
func (a *app) usageScreen() {
	o, pal := a.o, p()
	t := o.tab(a.tab)
	if a.home {
		t = nil
	}
	u := a.usageFor(t)
	if t == nil && u != nil {
		for i := range o.state.Tabs {
			if o.state.Tabs[i].Usage == u {
				t = &o.state.Tabs[i]
			}
		}
	}
	now := time.Now()
	ui.Column().Key("usage").Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.Padding(0, 28)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(26, 4, 18, 4), s.Gap(16), s.Align(s.End)).DragWindow().Children(func() {
			kanji("活動限界", 34, pal.fg)
			ui.Text("Usage").Style(s.FontSize(16), s.FontWeight(s.Weight(strong)), s.TextColor(pal.fg), s.SingleLine(true), s.Margin(0, 0, 1, 0))
			if u != nil {
				read := ""
				if u.At > 0 {
					read = "read " + agoWords(u.At, now)
				}
				ui.Text(strings.Join(nonEmpty(planName(t, u), read), " · ")).Style(s.FontSize(13), s.TextColor(pal.meta), s.SingleLine(true), s.Margin(0, 0, 2, 0))
			}
		})
		if u == nil || len(u.Windows) == 0 {
			ui.Text("No plan reading yet. Orb reads the limits once a conversation has run.").Style(s.Padding(24, 4), s.FontSize(small), s.TextColor(pal.faint))
			return
		}
		ws := windowOrbits(u, now)
		ui.Row().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.Align(s.Center), s.Gap(40), s.Padding(0, 0, 60, 0)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Justify(s.Center)).Children(func() {
				opened := &a.usageOpened
				if a.usageInstant {
					opened = nil
				}
				orbits(ws, 560, 380, true, opened)
			})
			ui.Column().Style(s.Width(440), s.NoShrink(true), s.Gap(26)).Children(func() {
				for _, w := range ws {
					var resets int64
					for _, x := range u.Windows {
						if x.Name == w.name {
							resets = x.Resets
						}
					}
					ui.Row().Key(w.name).Style(s.Gap(18), s.Align(s.End)).Children(func() {
						ui.Text(fmt.Sprintf("%.0f", w.used*100)).Style(s.Font(machine), s.FontSize(72), s.FontWeight(s.Thin), s.LineHeight(1), s.TextColor(pal.fg), s.SingleLine(true), s.NoShrink(true))
						ui.Column().Style(s.Gap(4), s.Margin(0, 0, 8, 0)).Children(func() {
							ui.Text("% of the "+windowWords(w.name)+" used").Style(s.FontSize(15), s.TextColor(pal.fg), s.SingleLine(true))
							if r := resetsWhen(resets, now); r != "" {
								ui.Text(r).Style(s.FontSize(13.5), s.TextColor(pal.meta), s.SingleLine(true))
							}
						})
					})
				}
				if t != nil && t.Context > 0 {
					ui.Row().Style(s.Gap(22), s.Align(s.Center), s.Margin(8, 0, 0, 0)).Children(func() {
						dial("usage:"+t.ID, t.Context, 92, true)
						ui.Row().Style(s.Gap(14), s.Align(s.End)).Children(func() {
							ui.Text(fmt.Sprintf("%.0f", t.Context*100)).Style(s.Font(machine), s.FontSize(40), s.FontWeight(s.Thin), s.LineHeight(1), s.TextColor(pal.fg), s.SingleLine(true), s.NoShrink(true))
							ui.Column().Style(s.Gap(4), s.Margin(0, 0, 2, 0)).Children(func() {
								ui.Text("% context, this conversation").Style(s.FontSize(15), s.TextColor(pal.fg), s.SingleLine(true))
								if t.Tokens > 0 && t.ContextWindow > 0 {
									ui.Text(fmt.Sprintf("%s of %s tokens", formatTokens(t.Tokens), formatTokens(t.ContextWindow))).Style(s.FontSize(13.5), s.TextColor(pal.meta), s.SingleLine(true))
								}
							})
						})
					})
				}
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
