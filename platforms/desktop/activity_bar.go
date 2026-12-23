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
	Kind                      string // "tool", "action", "subagent", "job", "peer"
	State                     string // "running", "queued", "waiting", "completed", "failed"
	Started                   int64  // when it began, Unix ms; 0 when unknown
}

// running says a process still runs: queued, running or waiting.
func (pr liveProcess) running() bool {
	switch pr.State {
	case "completed", "done", "failed", "error":
		return false
	}
	return true
}

// step says whether a process is one of the turn's own steps (a tool call), rather than work
// beside it: a subagent, a background job or a peer.
func (pr liveProcess) step() bool { return pr.Kind == "tool" || pr.Kind == "action" }

// line is a process as the live work line and the roster say it: the verb and what it acts on,
// `running go test ./...`.
func (pr liveProcess) line() string { return strings.Join(nonEmpty(pr.Verb, pr.Target), " ") }

// presentVerb is a step's verb in the present, for views that sent the past tense or the tool.
func presentVerb(verb string) string {
	switch verb {
	case "bash", "ran", "run":
		return "running"
	case "read":
		return "reading"
	case "edit", "edited", "write", "wrote":
		return "editing"
	case "grep", "find", "glob", "searched", "search":
		return "searching"
	case "fetch", "fetched":
		return "fetching"
	case "think", "thought":
		return "thinking"
	case "delegated", "subagent", "task":
		return "delegating"
	}
	return verb
}

// collectTabActivity gathers ONLY the tab's live child processes (tool calls, subagents, background jobs, peer exchanges), as the view lists them or, from a view that does
// not, as its live rows say. It never adds a fallback "working…" entry for the main thread.
func collectTabActivity(tab *Tab, rows []Row) (procs []liveProcess) {
	if tab == nil {
		return nil
	}

	if len(tab.Processes) > 0 {
		for i, pr := range tab.Processes {
			kind := cmp.Or(strings.TrimSpace(pr.Kind), "action")
			verb := cmp.Or(strings.TrimSpace(pr.Verb), kind)
			if kind == "tool" || kind == "action" {
				verb = presentVerb(verb)
			}
			procs = append(procs, liveProcess{
				// A tool's process is its step: the same key opens the same detail.
				Key:     cmp.Or(strings.TrimPrefix(strings.TrimSpace(pr.ID), "tool:"), fmt.Sprintf("proc-%d", i)),
				Verb:    verb,
				Target:  strings.TrimSpace(pr.Target),
				Detail:  strings.TrimSpace(pr.Detail),
				Kind:    kind,
				State:   strings.TrimSpace(pr.State),
				Started: pr.Started,
			})
		}
	} else if tab.Busy || tab.Streaming {
		for i := range rows {
			r := &rows[i]
			switch {
			case r.Kind == "run" && r.Live:
				for _, act := range r.Actions {
					if act.Live {
						procs = append(procs, liveProcess{
							Key:     act.Key,
							Verb:    presentVerb(cmp.Or(act.Verb, act.Did)),
							Target:  strings.TrimSpace(act.Target),
							Detail:  strings.TrimSpace(act.Result),
							Kind:    "action",
							State:   "running",
							Started: act.Started,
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
						procs = append(procs, liveProcess{
							Key:    fmt.Sprintf("%s:%d", r.Key, ci),
							Verb:   cmp.Or(strings.TrimSpace(ch.Agent), "subagent"),
							Target: strings.TrimSpace(ch.Prompt),
							Detail: strings.TrimSpace(ch.Step),
							Kind:   kind,
							State:  st,
						})
					}
				} else {
					procs = append(procs, liveProcess{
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

	return procs
}

// liveEnd is the key of the live work line when it stands at the end of the log by itself.
const liveEnd = "live"

// liveRun is the key of the work line that is live: the turn's last run of steps while nothing
// follows it, else liveEnd; "" when nothing is under way. Waiting on background work, the answer
// is given and its steps are done, so the line stands by itself.
func (a *app) liveRun(t *Tab) string {
	if !t.Busy && !t.Streaming && !t.Waiting {
		return ""
	}
	if rows := a.o.rows[t.ID]; len(rows) > 0 && rows[len(rows)-1].Kind == "run" && !t.Waiting {
		return rows[len(rows)-1].Key
	}
	return liveEnd
}

// underWay is what the live work line and its step list say is under way.
type underWay struct {
	stamp   string        // working, or idle (待機) while the run waits on background work
	text    string        // what goes on when no step does: thinking, writing, waiting on…; "" with a question put off
	since   int64         // when its clock started, 0 for none
	current liveProcess   // the newest step under way, its Key "" for none
	beside  []liveProcess // what else runs, or ended during this run, those that ended first
}

// liveOf words what is under way. Working, its step is the newest one that runs, else it is
// `writing` while the answer streams, else the tab's status or `thinking`; its clock is the run's.
// Waiting (the run answered, its turn open on background work), it says `waiting on` the newest
// background task, whose clock it shows. The view keeps what ended: only this run's is listed.
func liveOf(t *Tab, procs []liveProcess) underWay {
	l := underWay{stamp: "working", text: cmp.Or(strings.TrimSpace(t.Status), "thinking"), since: t.Since}
	if t.Streaming {
		l.text = "writing"
	}
	var running []liveProcess
	for _, pr := range procs {
		switch {
		case !pr.running():
			if t.Since > 0 && pr.Started >= t.Since {
				l.beside = append(l.beside, pr)
			}
		case pr.step():
			if l.current.Key != "" {
				running = append(running, l.current)
			}
			l.current = pr
		default:
			running = append(running, pr)
		}
	}
	l.beside = append(l.beside, running...)
	switch n := len(running); {
	case t.Waiting:
		l.stamp, l.text, l.since = "idle", "waiting", 0
		if n > 0 {
			l.text, l.since = "waiting on "+cmp.Or(running[n-1].Target, running[n-1].Verb), running[n-1].Started
		}
	case t.Ask != nil:
		l.text = ""
	case l.since == 0:
		l.since = l.current.Started
	}
	return l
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
		ui.Text("✓").Style(style.FontSize(12), style.FontWeight(700), style.TextColor(pal.mute), style.SingleLine(true))
	case "failed", "error":
		ui.Text("!").Style(style.FontSize(12), style.FontWeight(700), style.TextColor(p().ruptureInk), style.SingleLine(true))
	case "queued", "waiting", "pending":
		dot(pal.meta, 5, false, false)
	default:
		dot(pal.fg, 5, true, false)
	}
}
