package antigravity

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	work "github.com/OrdalieTech/orb/plugins/activity"
)

// quiet is how long agy says nothing before a reply whose model call ended counts as whole: its
// calls arrive together, right after the usage that ends it.
const quiet = 400 * time.Millisecond

// sessionUpdate is what Orb reads of agy's session/update notifications and permission requests.
type sessionUpdate struct {
	Kind          string            `json:"sessionUpdate"`
	Title         string            `json:"title"`
	ConfigOptions []acpConfigOption `json:"configOptions"`

	// A piece of a reply or of its thoughts; MessageID names the model call it comes from.
	MessageID string          `json:"messageId"`
	Content   json.RawMessage `json:"content"`

	// The context's size, and what the prompt used so far.
	Used int64 `json:"used"`
	Size int64 `json:"size"`
	Meta struct {
		Antigravity struct {
			TurnUsage *turnUsage `json:"turnUsage"`
		} `json:"antigravity"`
	} `json:"_meta"`

	// A tool call, whole from its first notification.
	ID     string          `json:"toolCallId"`
	Name   string          `json:"name"`
	Status string          `json:"status"`
	Args   map[string]any  `json:"args"`
	Output json.RawMessage `json:"rawOutput"`
}

// text is what a chunk of a reply says.
func (u sessionUpdate) text() string {
	var content struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(u.Content, &content)
	return content.Text
}

func (u sessionUpdate) ended() bool { return u.Status == "completed" || u.Status == "failed" }

type turnUsage struct {
	Input   int64 `json:"inputTokens"`
	Output  int64 `json:"outputTokens"`
	Read    int64 `json:"cachedReadTokens"`
	Write   int64 `json:"cachedWriteTokens"`
	Thought int64 `json:"thoughtTokens"`
	Total   int64 `json:"totalTokens"`
}

func (u turnUsage) addTo(usage *ai.Usage, sign int64) {
	usage.Input += sign * u.Input
	usage.Output += sign * u.Output
	usage.CacheRead += sign * u.Read
	usage.CacheWrite += sign * u.Write
	usage.TotalTokens += sign * u.Total
}

// call is one of the turn's running tool calls, under the Orb name and arguments it stands for.
type call struct {
	*ai.ToolCall
	job *job
	// Orb itself runs a served call; outcome is how that ended.
	served  bool
	outcome *engine.AgentToolCallOutcome
}

// translation projects one agy turn onto Orb events: each model call becomes one Orb message, and
// each of its tool calls has its result right after it, as every other provider reads them. Its
// methods run under the driver's mu.
type translation struct {
	driver *Driver
	agent  *agy
	ctx    context.Context
	emit   engine.EventSink
	model  *ai.Model
	config engine.AgentLoopConfig
	tools  []engine.AgentTool
	err    error // the transcript could not be written

	partial *ai.AssistantMessage // the reply agy is writing
	step    string               // the model call it comes from
	whole   bool                 // that model call ended
	touched time.Time            // agy's last word
	last    *ai.AssistantMessage // the open turn's reply and its calls' results
	results []*ai.ToolResultMessage
	ended   bool // no turn is open
	calls   map[string]*call

	// children are the sub-agents whose rows stay open until they answer, as Orb's own do; held is
	// what agy says meanwhile, which can only follow their results.
	children []*call
	held     []sessionUpdate

	refusals  map[string]string    // the calls Orb refused since agy's model last spoke
	asking    int                  // calls waiting for the user's word
	muted     bool                 // the reply is not for the transcript
	sent      bool                 // agy was sent something
	asked     bool                 // agy has the turn's words
	since     string               // agy's last reply before them
	spent     turnUsage            // what agy reported of the prompt so far
	owed      ai.Usage             // used by a model call whose message has not begun
	said      engine.AgentMessages // the user's words agy already has, for the transcript
	notices   []string
	summaries []string // the summaries agy compacted the conversation to
	spoke     bool     // the turn left something in the transcript
	foreign   bool     // some of it comes from an agy session the conversation left
}

func (t *translation) settled() context.Context { return context.WithoutCancel(t.ctx) }

func (t *translation) check(err error) { t.err = cmp.Or(t.err, err) }

func (t *translation) send(event engine.AgentEvent) { t.check(t.emit(t.settled(), event)) }

func hasCalls(message *ai.AssistantMessage) bool {
	return slices.ContainsFunc(message.Content, func(block ai.AssistantContentBlock) bool { _, ok := block.(*ai.ToolCall); return ok })
}

func (t *translation) update(a *agy, u sessionUpdate) {
	t.touched = time.Now()
	switch u.Kind {
	case "agent_message_chunk", "agent_thought_chunk", "usage_update":
		if u.MessageID != "" {
			a.step = u.MessageID
		}
		if len(t.children) > 0 {
			t.held = append(t.held, u)
			return
		}
		t.hear(u)
	case "tool_call", "tool_call_update":
		switch c := t.calls[u.ID]; {
		case strings.Contains(u.ID, ":"):
			// A sub-agent's own call; its log says what it does.
		case c != nil:
			if u.ended() {
				t.answer(c, u)
			}
		case a.work.updated(u, t) || u.Kind != "tool_call":
		default:
			t.start(u)
		}
	}
}

func (t *translation) hear(u sessionUpdate) {
	if u.Kind == "usage_update" {
		t.count(u)
		return
	}
	text := u.text()
	if text == "" {
		return
	}
	t.refusals = nil
	if t.muted {
		return
	}
	if t.partial == nil || t.step != u.MessageID || hasCalls(t.partial) {
		// agy sets a later reply apart with blank lines; here it is a message of its own.
		if text = strings.TrimLeft(text, "\n"); text == "" {
			return
		}
		t.begin(u.MessageID)
	}
	t.whole = false
	var block ai.AssistantContentBlock
	if len(t.partial.Content) > 0 {
		block = t.partial.Content[len(t.partial.Content)-1]
	}
	var event ai.AssistantMessageEvent
	if u.Kind == "agent_thought_chunk" {
		thinking, ok := block.(*ai.ThinkingContent)
		if !ok {
			thinking = &ai.ThinkingContent{}
			t.partial.Content = append(t.partial.Content, thinking)
		}
		thinking.Thinking += text
		event = ai.ThinkingDeltaEvent{ContentIndex: len(t.partial.Content) - 1, Delta: text, Partial: t.partial}
	} else {
		said, ok := block.(*ai.TextContent)
		if !ok {
			said = &ai.TextContent{}
			t.partial.Content = append(t.partial.Content, said)
		}
		said.Text += text
		event = ai.TextDeltaEvent{ContentIndex: len(t.partial.Content) - 1, Delta: text, Partial: t.partial}
	}
	t.send(engine.MessageUpdateEvent{Message: t.partial, AssistantMessageEvent: event})
}

// count gives each message what its own model call used: agy reports the prompt's total after it.
func (t *translation) count(u sessionUpdate) {
	if u.Used > 0 {
		t.driver.context.Store(&contextSnapshot{Tokens: u.Used, ContextWindow: cmp.Or(u.Size, DefaultContextWindow)})
	}
	total := u.Meta.Antigravity.TurnUsage
	if total == nil || *total == t.spent {
		return
	}
	if total.Total < t.spent.Total {
		t.spent = turnUsage{}
	}
	if t.partial != nil && hasCalls(t.partial) {
		t.finish()
	}
	usage := &t.owed
	if t.partial != nil {
		usage = &t.partial.Usage
	}
	total.addTo(usage, 1)
	t.spent.addTo(usage, -1)
	t.spent, t.whole, t.refusals = *total, true, nil
}

// start shows a call as soon as agy makes it: it may ask for approval before its message ends.
func (t *translation) start(u sessionUpdate) {
	name, args, _ := t.driver.orbCall(u)
	child := u.Name == "invoke_subagent"
	if !child || t.partial == nil {
		t.release()
	}
	if t.partial == nil {
		t.begin("")
	}
	c := &call{ToolCall: &ai.ToolCall{ID: u.ID, Name: name, Arguments: args}}
	c.job = t.agent.work.track(c.ToolCall, child)
	t.partial.Content = append(t.partial.Content, c.ToolCall)
	t.calls[u.ID], t.whole = c, true
	t.send(engine.NewToolExecutionStartEvent(c.ToolCall))
	if u.ended() {
		t.answer(c, u)
	}
}

// answer gives a call the outcome agy reports. A sub-agent's call ends as soon as it is launched;
// its row waits for the sub-agent.
func (t *translation) answer(c *call, u sessionUpdate) {
	if c.job.record.Kind == work.Agent && u.Status == "completed" {
		t.children = append(t.children, c)
		return
	}
	text, isError, details := outcome(c.ToolCall, u)
	if reason, refused := t.refusals[c.ID]; refused {
		text, isError = reason, true
	} else if isError && t.ctx.Err() != nil {
		text = "Operation aborted"
	} else if text == failed && len(t.refusals) > 0 {
		text = "Not run: agy stops at a refused call"
	}
	kept := c.outcome
	if index := slices.IndexFunc(t.tools, func(tool engine.AgentTool) bool { return tool.Spec().Name == c.Name }); c.Name == taskListTool && !isError && index >= 0 {
		// Gemini's steps are Orb's task list: the session's own tool keeps and draws them.
		ran := engine.RunToolCall(t.settled(), c.ToolCall, engine.RunToolCallOptions{Tools: t.tools[index : index+1], Model: t.model, AssistantMessage: &ai.AssistantMessage{Content: ai.AssistantContent{c.ToolCall}}})
		kept = &ran
	}
	if kept != nil {
		details = nil
		if kept.Result.Details != nil {
			details, _ = json.Marshal(kept.Result.Details)
		}
		t.result(c, kept.Result.Content, kept.IsError, details)
	} else {
		t.result(c, textResult(text), isError, details)
	}
	t.agent.work.forget(c.job)
}

func textResult(text string) ai.ToolResultContent {
	return ai.ToolResultContent{&ai.TextContent{Text: text}}
}

func (t *translation) result(c *call, content ai.ToolResultContent, isError bool, details json.RawMessage) {
	t.finish()
	delete(t.calls, c.ID)
	now := time.Now()
	duration := now.Sub(c.job.record.Started).Milliseconds()
	message := &ai.ToolResultMessage{ToolCallID: c.ID, ToolName: c.Name, Content: content, Details: details, IsError: isError, Timestamp: now.UnixMilli(), DurationMS: &duration}
	t.send(engine.ToolExecutionEndEvent{ToolCallID: c.ID, ToolName: c.Name, IsError: isError, Result: engine.AgentToolResult{Content: content, Details: details}, DurationMS: &duration})
	t.check(say(t.settled(), t.emit, engine.AgentMessages{message}))
	t.results = append(t.results, message)
}

// running is the calls without a result, oldest first.
func (t *translation) running() []*call {
	calls := make([]*call, 0, len(t.calls))
	for _, c := range t.calls {
		calls = append(calls, c)
	}
	slices.SortFunc(calls, func(a, b *call) int { return a.job.record.Started.Compare(b.job.record.Started) })
	return calls
}

// park settles the calls agy leaves running as it goes on: they run in the background from here.
func (t *translation) park() {
	for _, c := range t.running() {
		t.result(c, textResult(c.job.sendToBackground()), false, nil)
		t.agent.work.show(c.job)
	}
}

// answered ends a waiting sub-agent's row with its reply, or tells of one that ran in the background.
func (t *translation) answered(j *job, reply string) {
	index := slices.IndexFunc(t.children, func(c *call) bool { return c.job == j })
	if index < 0 {
		t.notices = append(t.notices, j.record.Title+" answered: "+reply)
		return
	}
	c := t.children[index]
	t.children = slices.Delete(t.children, index, index+1)
	var details json.RawMessage
	if len(j.steps) > 0 {
		details, _ = json.Marshal(map[string]string{"steps": strings.Join(j.steps, "\n")})
	}
	t.result(c, textResult(reply), false, details)
	if len(t.children) == 0 {
		t.resume()
	}
}

// stepped streams what a waiting sub-agent did so far to its row.
func (t *translation) stepped(j *job) {
	for _, c := range t.children {
		if c.job == j {
			t.send(engine.ToolExecutionUpdateEvent{ToolCallID: c.ID, ToolName: c.Name, Args: c.Arguments, PartialResult: engine.AgentToolResult{Content: textResult(strings.Join(j.steps, "\n"))}})
		}
	}
}

// release sends the waiting sub-agents to the background: agy does other work meanwhile, or the
// user has something to say.
func (t *translation) release() {
	if len(t.children) == 0 {
		return
	}
	t.children = nil
	t.park()
	t.resume()
}

func (t *translation) resume() {
	held := t.held
	t.held = nil
	for _, u := range held {
		t.hear(u)
	}
}

// begin opens the message of a new model call, after what the ones before it left to say.
func (t *translation) begin(step string) {
	t.finish()
	t.park()
	t.flush()
	t.startTurn()
	t.partial = &ai.AssistantMessage{API: Name, Provider: Name, Model: t.model.ID, Timestamp: time.Now().UnixMilli(), Content: ai.AssistantContent{}, StopReason: ai.StopReasonStop, Usage: t.owed}
	t.owed, t.step, t.whole, t.spoke = ai.Usage{}, step, false, true
	t.send(engine.MessageStartEvent{Message: t.partial})
}

// flush records what was said and happened beside agy's replies. It runs between two of them with no
// call open, so a call and its result stay together.
func (t *translation) flush() {
	t.endTurn()
	manager := t.driver.options.Manager
	for _, summary := range t.summaries {
		before := int64(0)
		if recorded := contextUsage(manager); recorded != nil {
			before = *recorded.Tokens
		}
		// Another model starts from agy's summary and what comes after this entry.
		boundary, err := manager.AppendCustomEntry(customContextType, nil)
		if err == nil {
			_, err = manager.AppendCompaction(summary, boundary, before, nativeCompaction)
		}
		t.check(err)
		t.driver.compacted.Store(true)
		t.notices = append(t.notices, "Gemini compacted the conversation")
	}
	for _, text := range t.notices {
		t.check(say(t.settled(), t.emit, engine.AgentMessages{work.Message(noticeType, text)}))
		t.spoke = true
	}
	if len(t.said) > 0 {
		t.startTurn()
		t.check(say(t.settled(), t.emit, t.said))
	}
	t.summaries, t.notices, t.said = nil, nil, nil
}

// finish ends the open message.
func (t *translation) finish() {
	message := t.partial
	if message == nil {
		return
	}
	t.partial, t.last = nil, message
	if message.StopReason == ai.StopReasonStop && hasCalls(message) {
		message.StopReason = ai.StopReasonToolUse
	}
	t.send(engine.MessageEndEvent{Message: message})
}

func (t *translation) endTurn() {
	if t.last != nil {
		t.send(engine.TurnEndEvent{Message: t.last, ToolResults: t.results})
		t.last, t.results, t.ended = nil, nil, true
	}
}

func (t *translation) startTurn() {
	if t.ended {
		t.ended = false
		t.send(engine.TurnStartEvent{})
	}
}

// settle ends a reply agy has finished while what it launched goes on, records what waits for a place
// between two replies, and stops waiting for a sub-agent whose log never appeared.
func (t *translation) settle(now time.Time) {
	if t.partial != nil && t.whole && t.asking == 0 && now.Sub(t.touched) > quiet {
		t.finish()
	}
	if t.partial == nil && len(t.calls) == 0 && len(t.said)+len(t.notices)+len(t.summaries) > 0 {
		t.flush()
	}
	for _, c := range t.children {
		if c.job.child == "" && now.Sub(c.job.record.Started) > 5*time.Second {
			t.release()
			return
		}
	}
}

func (t *translation) refuse(u sessionUpdate, reason string) {
	if t.refusals == nil {
		t.refusals = map[string]string{}
	}
	t.refusals[u.ID] = reason
}

// refusal is what the model needs to hear about the refused calls agy ended its turn at.
func (t *translation) refusal() string {
	if len(t.refusals) == 0 {
		return ""
	}
	var text strings.Builder
	text.WriteString("Orb did not run your last tool call:\n")
	for _, reason := range t.refusals {
		text.WriteString("- " + reason + "\n")
	}
	text.WriteString("Go on without it, or say what you need.")
	t.refusals = nil
	return text.String()
}

// stopped reads how agy ended a prompt.
func (t *translation) stopped(answer rpcResult) error {
	if answer.err != nil {
		return answer.err
	}
	var result struct {
		Reason string `json:"stopReason"`
	}
	if err := json.Unmarshal(answer.raw, &result); err != nil {
		return err
	}
	switch result.Reason {
	case "cancelled":
		return cmp.Or(t.ctx.Err(), errors.New("agy cancelled the turn"))
	case "refusal":
		return errors.New("Gemini declined to answer this request") //nolint:staticcheck // Product text.
	case "max_turn_requests":
		return errors.New("Gemini reached agy's limit of steps for one turn; send a message to go on") //nolint:staticcheck // Product text.
	case "max_tokens":
		t.driver.mu.Lock()
		defer t.driver.mu.Unlock()
		if t.partial != nil {
			t.partial.StopReason = ai.StopReasonLength
		}
	}
	return nil
}

// end settles a turn agy finished. What still runs then, a dev server for one, runs on.
func (t *translation) end() {
	t.agent.work.poll(t, &t.driver.aside)
	t.release()
	t.finish()
	t.park()
	t.flush()
	if !t.spoke {
		t.fail(errors.New("Gemini ended the turn without an answer")) //nolint:staticcheck // Product text.
	}
}

func (t *translation) abort() {
	t.close("Operation aborted", ai.StopReasonAborted, "Request was aborted")
}

func (t *translation) fail(err error) {
	t.close("agy stopped before this call ended", ai.StopReasonError, err.Error())
}

// close ends a turn cut short: its open calls and its last message say how.
func (t *translation) close(callText string, reason ai.StopReason, message string) {
	t.children, t.held = nil, nil
	if t.partial != nil && hasCalls(t.partial) {
		t.finish()
	}
	for _, c := range t.running() {
		t.result(c, textResult(callText), true, nil)
		t.agent.work.forget(c.job)
	}
	if t.partial == nil {
		t.begin("")
	}
	t.partial.StopReason, t.partial.ErrorMessage = reason, &message
	t.finish()
	t.flush()
}
