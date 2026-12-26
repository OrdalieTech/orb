package antigravity

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/ai"
	work "github.com/OrdalieTech/orb/plugins/activity"
	"github.com/OrdalieTech/orb/plugins/subagents"
)

// job is one agy call Orb follows, in the turn that made it and beyond.
type job struct {
	call    *ai.ToolCall
	session string // agy's, which made the call
	record  work.Record
	shown   bool   // it runs in the background, or is a sub-agent
	log     string // where agy writes a command's output
	child   string // a sub-agent's own agy session
	steps   []string
}

// background follows what runs beside agy's replies: commands it left running, timers, sub-agents.
// ACP says when a call ends and nothing of what happens before, so the rest is read from the logs
// agy writes for its own tools; without them a job is still shown, with less to say.
type background struct {
	publish func(work.Record)
	data    string // agy's data directory
	session string // the one the conversation is in
	jobs    []*job
	read    map[string]int64 // how far each log was read
}

func newBackground(publish func(work.Record), data string) *background {
	if publish == nil {
		publish = func(work.Record) {}
	}
	return &background{publish: publish, data: data, read: map[string]int64{}}
}

// track follows a call from its start; child says it launches a sub-agent of agy's.
func (b *background) track(call *ai.ToolCall, child bool) *job {
	j := &job{call: call, session: b.session, record: work.Record{ID: call.ID, Kind: work.Process, Title: firstLine(subagents.Target(call.Arguments)), Started: time.Now()}}
	if j.record.Title == "" {
		j.record.Title = nativeTool{call.Name}.RenderCall(call.Arguments)
	}
	if child {
		role, _ := call.Arguments["agent"].(string)
		task, _ := call.Arguments["task"].(string)
		j.record.Kind, j.record.Title = work.Agent, role+" · "+firstLine(task)
	}
	b.jobs = append(b.jobs, j)
	if j.record.Kind == work.Agent {
		b.show(j)
	}
	return j
}

func (b *background) show(j *job) {
	j.shown = true
	b.state(j, work.Running, j.record.Detail)
}

func (b *background) state(j *job, state work.State, detail string) {
	j.record.State, j.record.Detail = state, detail
	if j.shown {
		b.publish(j.record)
	}
}

func (b *background) forget(j *job) {
	b.jobs = slices.DeleteFunc(b.jobs, func(other *job) bool { return other == j })
	if j.shown && !j.record.State.Terminal() {
		b.state(j, work.Cancelled, j.record.Detail)
	}
}

func (b *background) running() bool {
	return slices.ContainsFunc(b.jobs, func(j *job) bool { return j.shown })
}

// stop ends every job with the agy that ran it.
func (b *background) stop() {
	for _, j := range slices.Clone(b.jobs) {
		b.forget(j)
	}
}

// updated takes agy's word on a call that runs in the background; t tells of its end.
func (b *background) updated(u sessionUpdate, t *translation) bool {
	index := slices.IndexFunc(b.jobs, func(j *job) bool { return j.call.ID == u.ID })
	if index < 0 {
		return false
	}
	j := b.jobs[index]
	if !u.ended() || j.record.Kind == work.Agent {
		return true
	}
	text, isError, _ := outcome(j.call, u)
	state, notice := work.Completed, j.record.Title+" finished"
	if isError {
		state, notice = work.Failed, j.record.Title+" failed"
	}
	if text != done {
		notice += "\n" + text
	}
	b.state(j, state, lastLine(text))
	b.forget(j)
	t.notices = append(t.notices, notice)
	return true
}

// sendToBackground is the result of a call agy left running.
func (j *job) sendToBackground() string {
	if j.record.Kind == work.Agent {
		return "Working in the background; its answer follows."
	}
	text := "Running in the background."
	if output := tailOf(j.log, 2<<10); output != "" {
		text += " Its output so far:\n" + output
	}
	return text
}

var (
	taskStarted = regexp.MustCompile(`(?s)task id: \S+\nTask Description: (.*?)\nTask logs are available at: (\S+)`)
	childLaunch = regexp.MustCompile(`"conversationId":\s*"([^"]+)"`)
	taskMessage = regexp.MustCompile(`(?s)\[Message\] timestamp=\S+ sender=(\S+) priority=\S+ content=(.*?)\s*</SYSTEM_MESSAGE>`)
	summaryText = regexp.MustCompile(`(?s)<summary>\s*(.*?)\s*</summary>`)
)

// logEntry is a step of an agy session as agy logs it.
type logEntry struct {
	Type    string `json:"type"`
	Content string `json:"content"`
	Calls   []struct {
		Name string            `json:"name"`
		Args map[string]string `json:"args"` // each value is itself JSON
	} `json:"tool_calls"`
}

func (b *background) sessionLog(session string) string {
	return filepath.Join(b.data, "brain", session, ".system_generated", "logs", "transcript.jsonl")
}

// follow reads session's log from here on. What another one still runs is followed to its end.
func (b *background) follow(session string) {
	b.session = session
	path := b.sessionLog(session)
	if info, err := os.Stat(path); err == nil {
		b.read[path] = info.Size()
	}
}

// entries is what session logged since the last look.
func (b *background) entries(session string) []logEntry {
	path := b.sessionLog(session)
	info, err := os.Stat(path)
	if err != nil || info.Size() <= b.read[path] {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.NewSectionReader(file, b.read[path], info.Size()-b.read[path]))
	if err != nil {
		return nil
	}
	// A line agy is still writing waits for the next look.
	data = data[:bytes.LastIndexByte(data, '\n')+1]
	b.read[path] += int64(len(data))
	var entries []logEntry
	for line := range bytes.SplitSeq(data, []byte("\n")) {
		var entry logEntry
		if json.Unmarshal(line, &entry) == nil {
			entries = append(entries, entry)
		}
	}
	return entries
}

// poll reads what agy logged since the last look and tells t of it, or aside what the conversation's
// session does not know.
func (b *background) poll(t, aside *translation) {
	sessions := []string{b.session}
	for _, j := range b.jobs {
		if !slices.Contains(sessions, j.session) {
			sessions = append(sessions, j.session)
		}
	}
	for _, session := range sessions {
		if session == b.session {
			b.pollSession(session, t)
		} else if b.pollSession(session, aside) {
			aside.foreign = true
		}
	}
	for _, j := range b.jobs {
		b.steps(j, t)
		if j.shown && j.log != "" {
			if line := lastLine(tailOf(j.log, 2<<10)); line != j.record.Detail {
				b.state(j, work.Running, line)
			}
		}
	}
}

func (b *background) pollSession(session string, t *translation) (answered bool) {
	next := func(match func(*job) bool) *job {
		if index := slices.IndexFunc(b.jobs, func(j *job) bool { return j.session == session && match(j) }); index >= 0 {
			return b.jobs[index]
		}
		return nil
	}
	for _, entry := range b.entries(session) {
		switch entry.Type {
		case "GENERIC":
			if found := taskStarted.FindStringSubmatch(entry.Content); found != nil {
				if j := next(func(j *job) bool {
					command, isCommand := j.call.Arguments["command"].(string)
					return j.log == "" && j.record.Kind == work.Process && (!isCommand || strings.TrimSpace(command) == strings.TrimSpace(found[1]))
				}); j != nil {
					if link, err := url.Parse(found[2]); err == nil {
						j.log = filepath.FromSlash(link.Path)
					}
				}
			} else if found := childLaunch.FindStringSubmatch(entry.Content); found != nil {
				if j := next(func(j *job) bool { return j.child == "" && j.record.Kind == work.Agent }); j != nil {
					j.child = found[1]
				}
			}
		case "SYSTEM_MESSAGE":
			found := taskMessage.FindStringSubmatch(entry.Content)
			if found == nil {
				continue
			}
			if j := next(func(j *job) bool { return j.child == found[1] }); j != nil {
				b.steps(j, t)
				b.state(j, work.Completed, firstLine(found[2]))
				t.answered(j, found[2])
				b.forget(j)
				answered = true
			}
		case "CHECKPOINT":
			if session != b.session {
				continue
			}
			if found := summaryText.FindStringSubmatch(entry.Content); found != nil {
				t.summaries = append(t.summaries, found[1])
			}
		}
	}
	return answered
}

// steps reads what a sub-agent did since the last look, a line per tool call as Orb's own.
func (b *background) steps(j *job, t *translation) {
	if j.child == "" {
		return
	}
	known := len(j.steps)
	role, _ := j.call.Arguments["agent"].(string)
	for _, entry := range b.entries(j.child) {
		for _, made := range entry.Calls {
			args := map[string]any{}
			for key, raw := range made.Args {
				var value any
				if json.Unmarshal([]byte(raw), &value) == nil {
					args[key] = value
				}
			}
			name, args, _ := orbCall(sessionUpdate{Name: made.Name, Args: args}, "")
			j.steps = append(j.steps, subagents.Step(role, name, args))
		}
	}
	if len(j.steps) > known {
		b.state(j, work.Running, j.steps[len(j.steps)-1])
		t.stepped(j)
	}
}

// tailOf is the last whole lines of a file, at most size bytes.
func tailOf(path string, size int64) string {
	if path == "" {
		return ""
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return ""
	}
	from := max(0, info.Size()-size)
	data, _ := io.ReadAll(io.NewSectionReader(file, from, size))
	if from > 0 {
		_, data, _ = bytes.Cut(data, []byte("\n"))
	}
	return strings.TrimSpace(plain(string(data)))
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return line
}

func lastLine(text string) string {
	text = strings.TrimSpace(text)
	return strings.TrimSpace(text[strings.LastIndexByte(text, '\n')+1:])
}
