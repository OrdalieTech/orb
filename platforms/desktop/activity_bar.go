package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type liveProcess struct {
	Key, Verb, Target, Detail string
	Kind                      string // "tool", "action", "subagent", "job", "peer"
	State                     string // "running", "queued", "waiting", "completed", "failed"
	Started                   int64  // when it began, Unix ms; 0 when unknown
	Ended                     int64  // when a lingering finished row ended, Unix ms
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

// line is a process as the pill and the roster say it: the verb and what it acts on,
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

// collectTabActivity gathers ONLY the tab's pending input and live child processes (tool calls,
// subagents, background jobs, peer exchanges), as the view lists them or, from a view that does
// not, as its live rows say. It never adds a fallback "working…" entry for the main thread.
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
			kind := cmp.Or(strings.TrimSpace(pr.Kind), "action")
			verb := cmp.Or(strings.TrimSpace(pr.Verb), kind)
			if kind == "tool" || kind == "action" {
				verb = presentVerb(verb)
			}
			snap.Processes = append(snap.Processes, liveProcess{
				Key:     cmp.Or(strings.TrimSpace(pr.ID), fmt.Sprintf("proc-%d", i)),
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
						snap.Processes = append(snap.Processes, liveProcess{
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

// pillLine is what the running pill says: its stamp, the step in the present, how many others
// run besides it, and when its clock started (0 for none).
type pillLine struct {
	stamp   string // working, or idle (待機) while the run waits on background work
	text    string
	more    int
	since   int64
	waiting bool
	current string // the key of the process the pill names, which the process list leaves out
}

// pillOf words the running pill. Working, it names the newest step under way (`running go test
// ./...`), else `writing` while the answer streams, else the tab's status or `thinking`, and
// counts every other process; its clock is the run's. Waiting (the run answered, its turn open
// on background work), it says `waiting on` the newest background task, counts the rest, and its
// clock is that task's. It never counts verbs.
func pillOf(t *Tab, snap tabActivitySnapshot) pillLine {
	var live []liveProcess
	for _, pr := range snap.Processes {
		if pr.running() {
			live = append(live, pr)
		}
	}
	if t.Waiting {
		var bg []liveProcess
		for _, pr := range live {
			if !pr.step() {
				bg = append(bg, pr)
			}
		}
		if len(bg) == 0 {
			bg = live
		}
		p := pillLine{stamp: "idle", text: "waiting", waiting: true}
		if n := len(bg); n > 0 {
			newest := bg[n-1]
			p.text = "waiting on " + cmp.Or(newest.Target, newest.Verb)
			p.more, p.since = n-1, newest.Started
		}
		return p
	}
	p := pillLine{stamp: "working", text: cmp.Or(strings.TrimSpace(t.Status), "thinking"), since: t.Since}
	if t.Streaming {
		p.text = "writing"
	}
	for i := len(live) - 1; i >= 0; i-- {
		if live[i].step() {
			p.text, p.current = live[i].line(), live[i].Key
			if p.since == 0 {
				p.since = live[i].Started
			}
			break
		}
	}
	p.more = len(live)
	if p.current != "" {
		p.more--
	}
	return p
}

// lingerFor is how long a finished row stays in the process list with 完了 before it leaves.
const lingerFor = 1500 * time.Millisecond

// lingering keeps the rows that finished in the last lingerFor in a tab's process list: one seen
// running before that is gone now, or now says it ended, stays (completed, or failed) until
// lingerFor after it ended; one already ended when first seen never shows. ended remembers each
// ended one until the view drops it. It returns the rows to show, those that just ended first and
// then the running ones in the view's order, and when the next ended one leaves (zero for none).
func lingering(prev []liveProcess, now []liveProcess, ended map[string]liveProcess, at time.Time) (rows []liveProcess, next time.Time) {
	wasRunning := map[string]bool{}
	for _, pr := range prev {
		wasRunning[pr.Key] = pr.running()
	}
	listed := map[string]bool{}
	for _, pr := range now {
		listed[pr.Key] = true
		if _, ok := ended[pr.Key]; !ok && !pr.running() {
			if wasRunning[pr.Key] {
				pr.Ended = at.UnixMilli()
			}
			ended[pr.Key] = pr
		}
	}
	for _, pr := range prev {
		if _, ok := ended[pr.Key]; !ok && !listed[pr.Key] && pr.running() {
			pr.State, pr.Ended = "completed", at.UnixMilli()
			ended[pr.Key] = pr
		}
	}
	var done []liveProcess
	for key, pr := range ended {
		leaves := time.UnixMilli(pr.Ended).Add(lingerFor)
		if pr.Ended == 0 || !at.Before(leaves) {
			if !listed[key] {
				delete(ended, key)
			}
			continue
		}
		if next.IsZero() || leaves.Before(next) {
			next = leaves
		}
		done = append(done, pr)
	}
	slices.SortFunc(done, func(x, y liveProcess) int { return cmp.Or(cmp.Compare(x.Ended, y.Ended), cmp.Compare(x.Key, y.Key)) })
	for _, pr := range now {
		if pr.running() {
			rows = append(rows, pr)
		}
	}
	return append(done, rows...), next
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
