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
func (a *app) liveActivityBar(t *Tab) {
	if t == nil {
		return
	}
	s := collectTabActivity(t, a.o.rows[t.ID])
	if s.empty() {
		return
	}

	pal := p()
	expKey := "live:" + t.ID
	open := a.expanded[expKey]
	ink, chevron := pal.fg, "›"
	if s.Input != nil {
		ink = rupture
	}
	if open {
		chevron = "⌄"
	}

	reading().Style(style.Padding(0, margin+6, 4)).Unselectable().Children(func() {
		hdr := ui.Row().Style(style.Width(style.Fill), style.Padding(4, 2), style.Radius(soft), style.Gap(8), style.Align(style.Center)).Children(func() {
			dot(ink, 5, true, s.Input != nil)
			ui.Text(tabActivitySummary(s)).Style(style.Grow(1), style.Basis(0), style.FontSize(small), style.TextColor(ink), style.SingleLine(true), style.Ellipsis("…"))
			ui.Text(chevron).Style(style.FontSize(small), style.TextColor(pal.meta), style.SingleLine(true))
		})
		hover(hdr, pal.hover).OnClick(func() {
			a.expanded[expKey] = !open
			a.bump()
		})
		if !open {
			return
		}

		ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(220), style.Padding(4, 0, 6, 4), fold).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
				ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(pal.rule))
				ui.Column().Style(style.Grow(1), style.Basis(0), style.Gap(4)).Children(func() {
					if s.Input != nil {
						ui.Row().Key("in:"+t.ID).Style(style.Width(style.Fill), style.Padding(3, 6), style.Radius(soft), style.Gap(8), style.Align(style.Center)).Children(func() {
							dot(rupture, 6, true, true)
							ui.Text("input").Style(style.FontSize(12), style.FontWeight(style.Weight(medium)), style.TextColor(rupture), style.SingleLine(true))
							ui.Text(s.Input.Prompt).Style(style.Grow(1), style.Basis(0), style.FontSize(12), style.TextColor(pal.fg), style.SingleLine(true), style.Ellipsis("…"))
						})
					}

					// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					for i, pr := range s.Processes {
						pr := pr
						pKey := fmt.Sprintf("livep:%s:%s:%d", t.ID, pr.Key, i)
						pOpen := a.expanded[pKey]
						canInspect := (pr.Kind == "action" && pr.Key != "") || pr.Detail != ""
						detKey := t.ID + "\x00" + pr.Key

						ui.Column().Key(pKey).Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
							pRow := ui.Row().Style(style.Width(style.Fill), style.Padding(2, 6), style.Radius(soft), style.Gap(6), style.Align(style.Center)).Children(func() {
								feather(processKindIcon(pr.Kind, pr.Verb), 12, pal.mute)
								// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Text(pr.Verb).Style(style.FontSize(11), style.FontWeight(style.Weight(medium)), style.TextColor(pal.fg), style.SingleLine(true))
								detail := pr.Target
								if pr.Detail != "" && pr.Kind != "action" {
									if detail != "" {
										detail += " · " + pr.Detail
									} else {
										detail = pr.Detail
									}
								}
								if detail != "" {
									// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(detail).Style(style.Grow(1), style.Basis(0), style.FontSize(11), style.TextColor(pal.meta), style.SingleLine(true), style.Ellipsis("…"))
								}
								if canInspect {
									pChev := "›"
									if pOpen {
										pChev = "⌄"
									}
									// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(pChev).Style(style.FontSize(11), style.TextColor(pal.meta), style.SingleLine(true))
								}
							})
							if canInspect {
								hover(pRow, pal.hover).OnClick(func() {
									a.expanded[pKey] = !pOpen
									if !pOpen && pr.Kind == "action" && pr.Key != "" {
										then(a.o, func(d map[string]string, err error) { a.details[detKey] = d }, "detail", "tab", t.ID, "key", pr.Key)
									}
									a.bump()
								})
							}
							if pOpen && canInspect {
								ui.Column().Style(style.Width(style.Fill), style.Margin(2, 0, 2, 10), style.Padding(6, 8), style.Radius(soft), style.Background(pal.recessed), style.Gap(4), fold).Children(func() {
									if pr.Kind == "action" && pr.Key != "" {
										d := a.details[detKey]
										if d == nil {
											// TODO(mygo 1.0): .TextColor(pal.meta) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
											ui.Text("…").Style(style.FontSize(11), style.TextColor(pal.meta))
										} else {
											if args := strings.TrimSpace(d["args"]); args != "" {
												// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
												ui.Text(args).Style(style.FontSize(11), style.TextColor(pal.mute))
											}
											if out := strings.TrimSpace(cmp.Or(d["output"], d["text"])); out != "" {
												// TODO(mygo 1.0): .TextColor(pal.fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
												ui.Text(out).Style(style.FontSize(11), style.TextColor(pal.fg))
											}
										}
									} else if pr.Detail != "" {
										// TODO(mygo 1.0): .TextColor(pal.mute) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
										ui.Text(pr.Detail).Style(style.FontSize(11), style.TextColor(pal.mute))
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
