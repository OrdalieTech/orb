package main

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type liveProcess struct {
	Key, Verb, Target, Detail string
	Kind                      string // "action", "subagent", "peer"
	State                     string // "running", "queued", "waiting", "completed", "failed"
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
				State:  strings.TrimSpace(pr.State),
			})
		}
	} else if tab.Busy || tab.Streaming {
		for i := range rows {
			r := &rows[i]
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
							State:  "running",
						})
					}
				}
			case r.Kind == "peer" && r.Exchange != nil && r.Exchange.Live:
				ex := r.Exchange
				kind := "peer"
				if ex.Scope == "subagent" {
					kind = "subagent"
				}
				if len(ex.Children) > 0 {
					for ci, ch := range ex.Children {
						st := strings.TrimSpace(ch.State)
						if st == "" {
							if ch.Error {
								st = "failed"
							} else {
								st = "running"
							}
						}
						snap.Processes = append(snap.Processes, liveProcess{
							Key:    fmt.Sprintf("%s:%d", r.Key, ci),
							Verb:   cmp.Or(strings.TrimSpace(ch.Agent), "subagent"),
							Target: strings.TrimSpace(ch.Prompt),
							Detail: strings.TrimSpace(ch.Step),
							Kind:   kind,
							State:  st,
						})
					}
				} else {
					snap.Processes = append(snap.Processes, liveProcess{
						Key:    r.Key,
						Verb:   cmp.Or(strings.TrimSpace(ex.Who), strings.TrimSpace(ex.Scope), "subagent"),
						Target: firstNonEmptyLine(ex.Text),
						Detail: cmp.Or(firstNonEmptyLine(ex.Steps), strings.TrimSpace(ex.Status)),
						Kind:   kind,
						State:  "running",
					})
				}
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
func (a *app) liveActivityBar(t *Tab, s tabActivitySnapshot) {
	if s.empty() {
		return
	}

	pal := p()
	expKey := "live:" + t.ID
	open := a.expanded[expKey]
	ink, chevron := pal.fg, "›"
	if s.Input != nil {
		ink = pal.amber
	}
	if open {
		chevron = "⌄"
	}

	reading().Style(style.Padding(0, margin+6, 4)).Unselectable().Children(func() {
		hdr := ui.Row().Style(style.Width(style.Fill), style.Padding(4, 2), style.Radius(soft), style.Gap(8), style.Align(style.Center)).Children(func() {
			team := s.Input == nil && len(s.Processes) > 1
			for _, pr := range s.Processes {
				team = team && pr.Kind == "subagent"
			}
			if !team {
				dot(ink, 5, s.Input == nil, s.Input != nil)
			}
			text := ui.Text(tabActivitySummary(s)).Style(style.Shrink(1), style.MinWidth(0), style.FontSize(small), style.TextColor(ink), style.SingleLine(true), style.Ellipsis("…"))
			if team {
				dotLeader()
				for _, pr := range s.Processes[:min(4, len(s.Processes))] {
					agentCue(pr.State, pal)
				}
			} else {
				text.Style(style.Grow(1))
			}
			ui.Text(chevron).Style(style.FontSize(small), style.TextColor(pal.meta), style.SingleLine(true))
		})
		hover(hdr, pal.hover).OnClick(func() {
			if a.activityToggled == nil {
				a.activityToggled = map[string]int{}
			}
			a.activityToggled[t.ID]++
			a.expanded[expKey] = !open
			a.bump()
		})
		if !open {
			return
		}

		ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(260), style.Padding(4, 0, 6, 4), fold).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
				ui.Column().Style(style.Grow(1), style.Basis(0), style.Gap(4)).Children(func() {
					if s.Input != nil {
						ui.Row().Key("in:"+t.ID).Style(style.Width(style.Fill), style.Padding(3, 6), style.Radius(soft), style.Gap(8), style.Align(style.Center)).Children(func() {
							dot(pal.amber, 6, false, true)
							ui.Text("input").Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(pal.amber), style.SingleLine(true))
							ui.Text(s.Input.Prompt).Style(style.Grow(1), style.Basis(0), style.FontSize(12), style.TextColor(pal.fg), style.SingleLine(true), style.Ellipsis("…"))
						})
					}

					for i, pr := range s.Processes {
						pr := pr
						pKey := fmt.Sprintf("livep:%s:%s:%d", t.ID, pr.Key, i)
						pOpen := a.expanded[pKey]
						canInspect := (pr.Kind == "action" && pr.Key != "") || pr.Detail != "" || pr.Target != ""
						detKey := t.ID + "\x00" + pr.Key
						st := strings.ToLower(strings.TrimSpace(pr.State))
						done := st == "completed" || st == "done"
						failed := st == "failed" || st == "error"

						roleInk := pal.fg
						if failed {
							roleInk = rupture
						} else if done {
							roleInk = pal.mute
						}
						targetInk := pal.fg
						if done {
							targetInk = pal.mute
						}

						ui.Column().Key(pKey).Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
							pCard := ui.Row().Style(style.Width(style.Fill), style.Padding(4, 8), style.Radius(soft), style.Background(pal.recessed), style.BorderWidth(1), style.BorderColor(pal.rule.Alpha(0.45)), style.Gap(6), style.Align(style.Center)).Children(func() {
								if pr.Kind == "subagent" {
									agentCue(st, pal)
								} else {
									processStatusCue(st, pal)
									feather(processKindIcon(pr.Kind, pr.Verb), 12, roleInk)
								}
								ui.Text(pr.Verb).Style(style.FontSize(11.5), style.FontWeight(style.Weight(medium)), style.TextColor(roleInk), style.SingleLine(true))
								if pr.Target != "" {
									ui.Text(pr.Target).Style(style.Grow(1), style.Basis(0), style.FontSize(11.5), style.TextColor(targetInk), style.SingleLine(true), style.Ellipsis("…"))
								} else {
									ui.Box().Style(style.Grow(1))
								}
								if canInspect {
									pChev := "›"
									if pOpen {
										pChev = "⌄"
									}
									ui.Text(pChev).Style(style.FontSize(11), style.TextColor(pal.meta), style.SingleLine(true))
								}
							})
							if canInspect {
								hover(pCard, pal.hover).OnClick(func() {
									a.expanded[pKey] = !pOpen
									if !pOpen && pr.Kind == "action" && pr.Key != "" {
										delete(a.details, detKey)
									}
									a.activityToggled[t.ID]++
									a.bump()
								})
							}
							if pOpen && canInspect {
								ui.Column().Style(style.Width(style.Fill), style.Margin(2, 0, 2, 10), style.Padding(6, 8), style.Radius(soft), style.Background(pal.recessed), style.Gap(4), fold).Children(func() {
									if pr.Kind == "action" && pr.Key != "" {
										detail := a.actionDetail(t.ID, pr.Key, !done && !failed)
										ui.Dynamic(func() {
											d := detail.Get()
											if d == nil {
												ui.Text("…").Style(style.FontSize(11), style.TextColor(pal.meta))
											} else {
												if args := strings.TrimSpace(d["args"]); args != "" {
													ui.Text(args).Style(style.FontSize(11), style.TextColor(pal.mute))
												}
												if out := strings.TrimSpace(cmp.Or(d["output"], d["text"])); out != "" {
													ui.Text(out).Style(style.FontSize(11), style.TextColor(pal.fg))
												}
											}
										})
									} else {
										if pr.Target != "" {
											ui.Text(pr.Target).Style(style.FontSize(11.5), style.TextColor(pal.fg))
										}
										if pr.Detail != "" {
											ui.Text(pr.Detail).Style(style.FontSize(11), style.TextColor(pal.mute))
										}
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

func agentCue(state string, pal *palette) {
	switch state {
	case "completed", "done", "failed", "error":
		ui.Row().Style(style.Width(14), style.Justify(style.Center)).Children(func() { processStatusCue(state, pal) })
	default:
		agentSignal(state == "running" || state == "", state == "input")
	}
}

func processStatusCue(state string, pal *palette) {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "completed", "done":
		ui.Text("✓").Style(style.FontSize(11), style.FontWeight(700), style.TextColor(pal.mute), style.SingleLine(true))
	case "failed", "error":
		ui.Text("!").Style(style.FontSize(11), style.FontWeight(700), style.TextColor(rupture), style.SingleLine(true))
	case "queued", "waiting", "pending":
		dot(pal.meta, 5, false, false)
	default:
		dot(pal.fg, 5, true, false)
	}
}
