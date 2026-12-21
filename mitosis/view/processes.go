package view

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"
)

const activitySlotPrefix = "orb-activity-v1:"

// Process is one live background process inside a conversation tab: an individual child
// subagent (even when launched in parallel), a background shell job, an active tool call,
// or an outgoing peer exchange. Exposed directly on Tab so every client renders the exact
// same decomposed list without scraping transcript rows.
type Process struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`             // "subagent" | "job" | "tool" | "peer"
	Verb   string `json:"verb"`             // a tool's in the present ("running", "editing"), else "scout", "worker", a job's kind, a peer's name
	Target string `json:"target,omitempty"` // task title, command, or path
	Detail string `json:"detail,omitempty"` // latest live step or status detail
	State  string `json:"state"`            // "queued" | "running" | "waiting" | "completed" | "failed"
	// Started is when it began, Unix ms on this device's clock, absent when unknown.
	Started int64  `json:"started,omitempty"`
	job     string // a background job's number, to find the command that started it
}

type activityWireRecord struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	Kind    string `json:"kind"` // "agent" | "process"
	Title   string `json:"title"`
	Detail  string `json:"detail,omitempty"`
	State   string `json:"state"`
	Started int64  `json:"started,omitempty"`
}

// extractActivityProcesses pulls the structured "widget:activity" slot (when present) out of
// slots and decodes its live records into individual Process entries.
func extractActivityProcesses(slots []Slot) ([]Process, []Slot) {
	if len(slots) == 0 {
		return nil, nil
	}
	var procs []Process
	kept := make([]Slot, 0, len(slots))
	for _, s := range slots {
		if s.Key == "widget:activity" || s.Key == "activity" {
			if decoded, ok := parseActivitySlot(s.Lines); ok {
				procs = append(procs, decoded...)
				continue
			}
		}
		kept = append(kept, s)
	}
	return procs, kept
}

func parseActivitySlot(lines []string) ([]Process, bool) {
	if len(lines) == 0 {
		return nil, false
	}
	raw, ok := strings.CutPrefix(strings.TrimSpace(lines[0]), activitySlotPrefix)
	if !ok {
		return nil, false
	}
	var wire []activityWireRecord
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		return nil, false
	}
	procs := make([]Process, 0, len(wire))
	for _, r := range wire {
		state := r.State
		if state == "cancelled" {
			continue
		}
		if state == "" {
			state = "running"
		}
		kind := "job"
		verb := "job"
		target := strings.TrimSpace(r.Title)
		if r.Kind == "agent" {
			kind = "subagent"
			if head, rest, found := strings.Cut(target, " · "); found && strings.TrimSpace(head) != "" {
				verb = strings.TrimSpace(head)
				target = strings.TrimSpace(rest)
			} else {
				verb = cmp.Or(r.Source, "agent")
			}
		} else {
			if head, rest, found := strings.Cut(target, " · "); found && strings.TrimSpace(head) != "" {
				verb = strings.TrimSpace(head)
				target = strings.TrimSpace(rest)
			} else if target != "" {
				verb = "job"
			}
		}
		// The jobs plugin titles a job "Bash #1 · go" (its executable alone): it reads as a job,
		// and buildTabProcesses names it by the command that started it.
		number := ""
		if n, found := strings.CutPrefix(verb, "Bash #"); found {
			verb, number = "job", n
		}
		procs = append(procs, Process{
			ID:      "act:" + r.Source + ":" + r.ID,
			Kind:    kind,
			Verb:    verb,
			Target:  firstLine(target, 240),
			Detail:  firstLine(strings.TrimSpace(r.Detail), 160),
			State:   state,
			Started: r.Started,
			job:     number,
		})
	}
	return procs, true
}

// buildTabProcesses merges live plugin activity records (individual parallel subagents +
// background shell jobs) with any live tool calls and outgoing peer exchanges from the
// transcript, without duplicating subagents or collapsing parallel tasks into "scout, scout".
func buildTabProcesses(activityProcs []Process, tr *transcript) []Process {
	var out []Process
	hasActivitySubagent := false
	for _, p := range activityProcs {
		if p.Kind == "subagent" {
			hasActivitySubagent = true
		}
		if p.job != "" && tr != nil {
			// The command the transcript already shows, rather than its executable alone.
			for _, it := range tr.items {
				if it.runs == "job" && strings.HasPrefix(it.rawResult, "Started background job "+p.job+" ") {
					p.Target = firstLine(cmp.Or(it.subject, it.target), 240)
				}
			}
		}
		out = append(out, p)
	}
	if tr == nil {
		return out
	}
	for _, it := range tr.items {
		if it.kind != "t" || !it.live {
			continue
		}
		if strings.EqualFold(it.rawName, "subagent") {
			// When plugins/activity already reported individual child agents, skip the
			// parent tool call so we never duplicate or collapse them.
			if hasActivitySubagent {
				continue
			}
			// Fallback for older/remote peers without activity widget publishing:
			// decompose parallel tasks directly from rawArgs + [i]-prefixed step updates.
			out = append(out, decomposeSubagentCall(it)...)
			continue
		}
		if strings.EqualFold(it.rawName, "agents") {
			target, _ := it.rawArgs["agent"].(string)
			text, _ := it.rawArgs["text"].(string)
			out = append(out, Process{
				ID:     "peer:" + it.key,
				Kind:   "peer",
				Verb:   cmp.Or(strings.TrimSpace(target), "peer"),
				Target: firstLine(strings.TrimSpace(text), 120),
				State:  "running",
			})
			continue
		}
		out = append(out, Process{
			ID:      "tool:" + it.key,
			Kind:    "tool",
			Verb:    cmp.Or(it.doing(), it.rawName, "tool"),
			Target:  it.target,
			State:   "running",
			Started: it.started,
		})
	}
	return out
}

func decomposeSubagentCall(it *item) []Process {
	latestStep := map[int]string{}
	if it.rawResult != "" {
		for _, line := range strings.Split(it.rawResult, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "[") {
				if end := strings.IndexByte(line, ']'); end > 1 {
					var idx int
					if _, err := fmt.Sscanf(line[1:end], "%d", &idx); err == nil && idx >= 1 {
						latestStep[idx] = strings.TrimSpace(line[end+1:])
					}
				}
			} else if line != "" {
				latestStep[1] = line
			}
		}
	}
	stepState := func(step string) string {
		lower := strings.ToLower(strings.TrimSpace(step))
		switch {
		case strings.HasPrefix(lower, "error:") || strings.HasPrefix(lower, "failed:") || lower == "failed":
			return "failed"
		case lower == "completed" || lower == "done":
			return "completed"
		default:
			return "running"
		}
	}
	if list, ok := it.rawArgs["tasks"].([]any); ok && len(list) > 0 {
		procs := make([]Process, 0, len(list))
		for i, entry := range list {
			m, _ := entry.(map[string]any)
			role, _ := m["agent"].(string)
			task, _ := m["task"].(string)
			step := latestStep[i+1]
			procs = append(procs, Process{
				ID:     fmt.Sprintf("sub:%s:%d", it.key, i+1),
				Kind:   "subagent",
				Verb:   cmp.Or(strings.TrimSpace(role), "worker"),
				Target: firstLine(strings.TrimSpace(task), 240),
				Detail: firstLine(step, 160),
				State:  stepState(step),
			})
		}
		return procs
	}
	role, _ := it.rawArgs["agent"].(string)
	task, _ := it.rawArgs["task"].(string)
	step := latestStep[1]
	return []Process{{
		ID:     "sub:" + it.key,
		Kind:   "subagent",
		Verb:   cmp.Or(strings.TrimSpace(role), "worker"),
		Target: firstLine(strings.TrimSpace(task), 240),
		Detail: firstLine(step, 160),
		State:  stepState(step),
	}}
}

// background is whether any of a turn's processes is work that outlives its run: a job, a
// subagent or a peer still under way.
func background(procs []Process) bool {
	for _, p := range procs {
		switch p.State {
		case "running", "queued", "waiting":
			if p.Kind == "job" || p.Kind == "subagent" || p.Kind == "peer" {
				return true
			}
		}
	}
	return false
}
