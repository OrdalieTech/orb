package main

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

type liveProcess struct {
	Key, Verb, Target, Detail string
	Kind                      string // "action", "subagent", "peer"
}

type liveInput struct {
	Prompt string
}

type tabActivitySnapshot struct {
	Input     *liveInput
	Processes []liveProcess
}

func (s tabActivitySnapshot) empty() bool {
	return s.Input == nil && len(s.Processes) == 0
}

// collectTabActivity gathers ONLY the active tab's pending input and live child
// processes (running tool calls and live subagents/peer exchanges). It never
// includes unrelated tabs, unopened remotes, or a fallback "working…" entry
// for the main thread itself.
func collectTabActivity(tab *Tab, rows []Row) tabActivitySnapshot {
	var snap tabActivitySnapshot
	if tab == nil {
		return snap
	}

	if tab.Ask != nil {
		snap.Input = &liveInput{
			Prompt: cmp.Or(strings.TrimSpace(tab.Ask.Title), strings.TrimSpace(tab.Ask.Message), "waiting for input"),
		}
	}

	if len(tab.Processes) > 0 {
		for i, pr := range tab.Processes {
			kind := strings.TrimSpace(pr.Kind)
			if kind == "" {
				kind = "action"
			}
			snap.Processes = append(snap.Processes, liveProcess{
				Key:    cmp.Or(strings.TrimSpace(pr.ID), fmt.Sprintf("proc-%d", i)),
				Verb:   cmp.Or(strings.TrimSpace(pr.Verb), kind),
				Target: strings.TrimSpace(pr.Target),
				Detail: strings.TrimSpace(pr.Detail),
				Kind:   kind,
			})
		}
	} else if tab.Busy || tab.Streaming {
		for _, r := range rows {
			switch {
			case r.Kind == "run" && r.Live:
				for _, act := range r.Actions {
					if act.Live {
						snap.Processes = append(snap.Processes, liveProcess{
							Key:    act.Key,
							Verb:   cmp.Or(strings.TrimSpace(act.Verb), "tool"),
							Target: strings.TrimSpace(act.Target),
							Detail: strings.TrimSpace(act.Result),
							Kind:   "action",
						})
					}
				}
			case r.Kind == "peer" && r.Exchange != nil && r.Exchange.Live:
				ex := r.Exchange
				kind := "peer"
				if ex.Scope == "subagent" {
					kind = "subagent"
				}
				snap.Processes = append(snap.Processes, liveProcess{
					Key:    r.Key,
					Verb:   cmp.Or(strings.TrimSpace(ex.Who), strings.TrimSpace(ex.Scope), "subagent"),
					Target: firstNonEmptyLine(ex.Text),
					Detail: cmp.Or(firstNonEmptyLine(ex.Steps), strings.TrimSpace(ex.Status)),
					Kind:   kind,
				})
			}
		}
	}

	return snap
}

func pluralizeProcessLabel(s string) string {
	if s == "" || strings.HasSuffix(s, "s") {
		return s
	}
	return s + "s"
}

// tabActivitySummary formats a compact one-line summary for a single tab's live activity.
func tabActivitySummary(s tabActivitySnapshot) string {
	if s.empty() {
		return ""
	}
	var parts []string
	if s.Input != nil {
		parts = append(parts, "input · "+s.Input.Prompt)
	}
	if len(s.Processes) == 1 && s.Input == nil {
		pr := s.Processes[0]
		if sub := cmp.Or(pr.Target, pr.Detail); sub != "" {
			parts = append(parts, pr.Verb+" · "+sub)
		} else {
			parts = append(parts, pr.Verb)
		}
		return strings.Join(parts, " · ")
	}
	var order []string
	counts := map[string]int{}
	for _, pr := range s.Processes {
		lbl := pr.Verb
		if pr.Kind == "job" {
			lbl = "job"
		}
		if _, ok := counts[lbl]; !ok {
			order = append(order, lbl)
		}
		counts[lbl]++
	}
	for _, lbl := range order {
		n := counts[lbl]
		switch {
		case n > 1:
			parts = append(parts, fmt.Sprintf("%d %s", n, pluralizeProcessLabel(lbl)))
		case len(s.Processes) > 1 && lbl == "job":
			parts = append(parts, "1 job")
		default:
			parts = append(parts, lbl)
		}
	}
	return strings.Join(parts, " · ")
}

// liveActivityBar renders a quiet 1-line collapsible & expandable hairline drawer
// above the prompt box showing ONLY the active tab's pending input and live child
// processes (tools/subagents). When nothing is active, it renders nothing (0px).
func (a *app) liveActivityBar(c *ui.Context, t *Tab) {
	if t == nil {
		return
	}
	s := collectTabActivity(t, a.o.rows[t.ID])
	if s.empty() {
		return
	}

	pal := p(c)
	expKey := "live:" + t.ID
	open := a.expanded[expKey]
	ink, chevron := pal.fg, "›"
	if s.Input != nil {
		ink = rupture
	}
	if open {
		chevron = "⌄"
	}

	reading(c.Key("activity:"+t.ID)).Padding(0, margin+6, 4).Unselectable().Children(func() {
		hdr := ui.Row(c).FillWidth().Padding(4, 2).Radius(soft).Gap(8).AlignItems(ui.Center).Children(func() {
			dot(c, ink, 5, true, s.Input != nil)
			ui.Text(c, tabActivitySummary(s)).Grow(1).Basis(0).FontSize(small).TextColor(ink).SingleLine().Ellipsis("…")
			ui.Text(c, chevron).FontSize(small).TextColor(pal.meta).SingleLine()
		})
		if press(hover(hdr, pal.hover)) {
			a.expanded[expKey] = !open
		}
		if !open {
			return
		}

		ui.Scroll(c).FillWidth().MaxHeight(220).Transition(fold).Padding(4, 0, 6, 4).Children(func() {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				ui.Box(c).Width(1).FillHeight().Background(pal.rule)
				ui.Column(c).Grow(1).Basis(0).Gap(4).Children(func() {
					if s.Input != nil {
						rc := c.Key("in:" + t.ID)
						ui.Row(rc).FillWidth().Padding(3, 6).Radius(soft).Gap(8).AlignItems(ui.Center).Children(func() {
							dot(rc, rupture, 6, true, true)
							ui.Text(rc, "input").FontSize(12).FontWeight(medium).TextColor(rupture).SingleLine()
							ui.Text(rc, s.Input.Prompt).Grow(1).Basis(0).FontSize(12).TextColor(pal.fg).SingleLine().Ellipsis("…")
						})
					}

					for i, pr := range s.Processes {
						pr := pr
						pKey := fmt.Sprintf("livep:%s:%s:%d", t.ID, pr.Key, i)
						pOpen := a.expanded[pKey]
						canInspect := (pr.Kind == "action" && pr.Key != "") || pr.Detail != ""
						detKey := t.ID + "\x00" + pr.Key

						ui.Column(c.Key(pKey)).FillWidth().Gap(2).Children(func() {
							pRow := ui.Row(c).FillWidth().Padding(2, 6).Radius(soft).Gap(6).AlignItems(ui.Center).Children(func() {
								feather(c, processKindIcon(pr.Kind, pr.Verb), 12, pal.mute)
								ui.Text(c, pr.Verb).FontSize(11).FontWeight(medium).TextColor(pal.fg).SingleLine()
								detail := pr.Target
								if pr.Detail != "" && pr.Kind != "action" {
									if detail != "" {
										detail += " · " + pr.Detail
									} else {
										detail = pr.Detail
									}
								}
								if detail != "" {
									ui.Text(c, detail).Grow(1).Basis(0).FontSize(11).TextColor(pal.meta).SingleLine().Ellipsis("…")
								}
								if canInspect {
									pChev := "›"
									if pOpen {
										pChev = "⌄"
									}
									ui.Text(c, pChev).FontSize(11).TextColor(pal.meta).SingleLine()
								}
							})
							if canInspect && press(hover(pRow, pal.hover)) {
								a.expanded[pKey] = !pOpen
								if !pOpen && pr.Kind == "action" && pr.Key != "" {
									then(a.o, func(d map[string]string, err error) { a.details[detKey] = d }, "detail", "tab", t.ID, "key", pr.Key)
								}
							}
							if pOpen && canInspect {
								ui.Column(c).FillWidth().Margin(2, 0, 2, 10).Padding(6, 8).Radius(soft).Background(pal.recessed).Gap(4).Transition(fold).Children(func() {
									if pr.Kind == "action" && pr.Key != "" {
										d := a.details[detKey]
										if d == nil {
											ui.Text(c, "…").FontSize(11).TextColor(pal.meta)
										} else {
											if args := strings.TrimSpace(d["args"]); args != "" {
												ui.Text(c, args).FontSize(11).TextColor(pal.mute)
											}
											if out := strings.TrimSpace(cmp.Or(d["output"], d["text"])); out != "" {
												ui.Text(c, out).FontSize(11).TextColor(pal.fg)
											}
										}
									} else if pr.Detail != "" {
										ui.Text(c, pr.Detail).FontSize(11).TextColor(pal.mute)
									}
								})
							}
						})
					}
				})
			})
		})
	})
}
