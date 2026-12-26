package antigravity

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	work "github.com/OrdalieTech/orb/plugins/activity"
	"github.com/OrdalieTech/orb/plugins/mcp/serve"
	"github.com/OrdalieTech/orb/plugins/questions"
	"github.com/OrdalieTech/orb/plugins/questions/panel"
)

const (
	// startTimeout covers agy's cold start, which reads the account's models over the network.
	startTimeout = 45 * time.Second
	// cancelGrace is how long agy has to stop a turn before Orb ends its process.
	cancelGrace = 5 * time.Second
	// idleTimeout ends an agy nothing runs in; the next prompt resumes its session.
	idleTimeout = 10 * time.Minute
	// pace is how often a turn reads agy's logs, ends a finished reply and looks for steering.
	pace = 250 * time.Millisecond
)

// acpProcess is one running `agy acp`.
type acpProcess struct {
	stdin  io.WriteCloser
	stdout io.Reader
	stderr func() string // the last it said there
	close  func()        // ends it and waits for it to go; safe to call again
}

type processSpawner func(cwd string, env []string) (*acpProcess, error)

// Options configures the Driver of one Orb conversation.
type Options struct {
	Manager *session.SessionManager
	Env     []string
	// Context is Orb's instructions that agy does not load itself.
	Context string
	Ask     func(ctx context.Context, title string, choices []string) (string, error)
	// Blocked is why agy must not run here, nil when it may.
	Blocked error
	// Account resolves the selected account's home through Orb's auth pipeline; empty runs with the
	// user's own agy sign-in.
	Account func(context.Context) (string, error)
	// Activity observes background commands and sub-agents independently of the turn.
	Activity func(work.Record)
	// Name gives the conversation the title agy found for it.
	Name  func(title string)
	spawn processSpawner // tests replace the process
}

// Driver runs the Gemini turns of one Orb conversation in one unmodified `agy acp` process.
type Driver struct {
	options Options
	// tools serves agy the conversation's tools it lacks.
	tools *serve.Server
	// asking keeps questions to the user one at a time, as in Orb's own loop.
	asking sync.Mutex
	// context is agy's last word on its context, live during a turn.
	context atomic.Pointer[contextSnapshot]
	// compacted: agy summarized the conversation since the session last rebuilt its messages.
	compacted atomic.Bool

	// mu guards what follows, and every event of a turn: agy's reader and the turn both emit.
	mu       sync.Mutex
	endpoint *endpoint
	agent    *agy
	turn     *translation
	aside    translation // what happened between two turns, for the next one to tell
	idle     *time.Timer
	closed   bool
}

// New constructs a Driver with the provided options.
func New(options Options) (*Driver, error) {
	if options.Manager == nil {
		return nil, errors.New("antigravity requires session storage")
	}
	if options.spawn == nil {
		options.spawn = spawnAgyACP
	}
	options.Env = slices.Clone(options.Env)
	d := &Driver{options: options, tools: serve.NewListedOnce()}
	d.tools.Follow = d.served
	return d, nil
}

// agy is one live agy process and the agy session it holds open.
type agy struct {
	account string
	proc    *acpProcess
	rpc     *rpcClient
	session string
	step    string // the last response agy named in it
	work    *background

	mu      sync.Mutex // guards options, which agy may change while they are being set
	options []acpConfigOption
}

func (a *agy) option(id string) *acpConfigOption {
	a.mu.Lock()
	defer a.mu.Unlock()
	return configOption(a.options, id)
}

func (a *agy) setOptions(options []acpConfigOption) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(options) > 0 {
		a.options = options
	}
}

func (a *agy) alive() bool {
	select {
	case <-a.rpc.Done():
		return false
	default:
		return true
	}
}

// Close ends agy and what it still runs.
func (d *Driver) Close() {
	d.mu.Lock()
	d.closed = true
	endpoint := d.endpoint
	d.endpoint = nil
	d.mu.Unlock()
	d.drop()
	if endpoint != nil {
		endpoint.close()
	}
}

// drop ends the live agy, if any; the next turn resumes its session in a new one.
func (d *Driver) drop() {
	d.mu.Lock()
	end := d.detach()
	d.mu.Unlock()
	end()
}

// detach lets go of the live agy under mu; end, called without it, ends its process.
func (d *Driver) detach() (end func()) {
	a := d.agent
	if d.agent = nil; a == nil {
		return func() {}
	}
	a.work.stop()
	return a.proc.close
}

// rest follows what agy still runs after a turn, then ends an agy that stays idle.
func (d *Driver) rest() {
	d.mu.Lock()
	defer d.mu.Unlock()
	next := func() time.Duration {
		if d.agent != nil && d.agent.work.running() {
			return time.Second
		}
		return idleTimeout
	}
	working := next() != idleTimeout
	var timer *time.Timer
	timer = time.AfterFunc(next(), func() {
		d.mu.Lock()
		end := func() {}
		switch a := d.agent; {
		case d.idle != timer || a == nil: // a turn began, or agy is gone
		case working && a.alive():
			a.work.poll(&d.aside, &d.aside)
			working = a.work.running()
			timer.Reset(next())
		default:
			end = d.detach()
		}
		d.mu.Unlock()
		end()
	})
	d.idle = timer
}

// Loop runs complete agy turns. Orb's queues join a turn between two replies, so no tool runs twice.
func (d *Driver) Loop(ctx context.Context, prompts engine.AgentMessages, agentContext engine.AgentContext, config engine.AgentLoopConfig, emit engine.EventSink) error {
	if len(prompts) == 0 {
		return errors.New("antigravity requires a new prompt; interrupted work is never replayed automatically")
	}
	d.mu.Lock()
	if d.idle != nil {
		d.idle.Stop()
		d.idle = nil
	}
	d.mu.Unlock()
	defer d.rest()
	d.offer(ctx, agentContext, config)

	var generated engine.AgentMessages
	sink := emit
	emit = func(ctx context.Context, event engine.AgentEvent) error {
		if err := sink(ctx, event); err != nil {
			return err
		}
		if end, ok := event.(engine.MessageEndEvent); ok {
			generated = append(generated, end.Message)
		}
		return nil
	}
	settled := context.WithoutCancel(ctx)
	if err := emit(settled, engine.AgentStartEvent{}); err != nil {
		return err
	}
	history := agentContext.Messages
	for len(prompts) > 0 && ctx.Err() == nil {
		if blocks, err := promptBlocks(ctx, prompts, config.ConvertToLLM); err == nil && len(blocks) == 0 {
			// Nothing for the model, such as a note an extension shows the user.
			if err = say(settled, emit, prompts); err == nil {
				prompts, err = queued(ctx, config)
			}
			if err != nil {
				return err
			}
			continue
		}
		// Where agy stands is read before this turn's own messages join the conversation, and before
		// what it knows itself of the time since.
		from := d.link(append(history[:len(history):len(history)], generated...))
		foreign, err := d.tellAside(ctx, emit)
		if err != nil {
			return err
		}
		from.history = append(history[:len(history):len(history)], generated...)
		if from.ahead || foreign {
			from = d.link(from.history)
		}
		if err := emit(settled, engine.TurnStartEvent{}); err != nil {
			return err
		}
		if err := say(settled, emit, prompts); err != nil {
			return err
		}
		answered, err := d.run(ctx, from, prompts, agentContext, config, emit)
		if err != nil {
			return err
		}
		if !answered || ctx.Err() != nil {
			break
		}
		if prompts, err = queued(ctx, config); err != nil {
			return err
		}
	}
	return emit(settled, engine.AgentEndEvent{Messages: generated})
}

func queued(ctx context.Context, config engine.AgentLoopConfig) (engine.AgentMessages, error) {
	for _, queue := range []func(context.Context) (engine.AgentMessages, error){config.GetSteeringMessages, config.GetFollowUpMessages} {
		if queue == nil {
			continue
		}
		if messages, err := queue(ctx); err != nil || len(messages) > 0 {
			return messages, err
		}
	}
	return nil, nil
}

// tellAside tells what happened since the last turn; foreign says that agy's session does not hold it all.
func (d *Driver) tellAside(ctx context.Context, emit engine.EventSink) (foreign bool, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.aside
	d.aside = translation{}
	t.driver, t.ctx, t.emit = d, ctx, emit
	t.flush()
	return t.foreign, t.err
}

func say(ctx context.Context, emit engine.EventSink, messages engine.AgentMessages) error {
	for _, message := range messages {
		if err := emit(ctx, engine.MessageStartEvent{Message: message}); err != nil {
			return err
		}
		if err := emit(ctx, engine.MessageEndEvent{Message: message}); err != nil {
			return err
		}
	}
	return nil
}

// run is one turn: it answers prompts, or ends as aborted or with its error in the transcript. The
// error it returns is Orb's own, when the transcript cannot be written.
func (d *Driver) run(ctx context.Context, from link, prompts engine.AgentMessages, agentContext engine.AgentContext, config engine.AgentLoopConfig, emit engine.EventSink) (answered bool, err error) {
	t := &translation{driver: d, ctx: ctx, emit: emit, model: config.Model, config: config, tools: agentContext.Tools, calls: map[string]*call{}}
	d.mu.Lock()
	d.turn = t
	d.mu.Unlock()
	turnErr := d.attempt(ctx, t, from, prompts, config)
	d.mu.Lock()
	defer d.mu.Unlock()
	t.asked = t.asked && (turnErr == nil || t.agent.step != t.since)
	switch {
	case ctx.Err() != nil:
		t.abort()
	case turnErr != nil:
		t.fail(turnErr)
	default:
		t.end()
		answered = true
	}
	d.turn = nil
	d.record(t)
	return answered, t.err
}

// record keeps where agy stands on the branch after t, for the turn that continues from here.
func (d *Driver) record(t *translation) {
	if usage := d.context.Swap(nil); usage != nil {
		_, _ = d.options.Manager.AppendCustomEntry(customContextType, *usage)
	}
	if a := t.agent; a != nil && t.sent {
		_, _ = d.options.Manager.AppendCustomEntry(customStateType, binding{Session: a.session, Step: a.step, Owner: d.options.Manager.GetSessionID(), Unsure: !t.asked || d.agent != a})
	}
}

func (d *Driver) attempt(ctx context.Context, t *translation, from link, prompts engine.AgentMessages, config engine.AgentLoopConfig) error {
	blocks, err := promptBlocks(ctx, prompts, config.ConvertToLLM)
	if err != nil {
		return err
	}
	a, err := d.acquire(ctx)
	if err != nil {
		return err
	}
	d.mu.Lock()
	t.agent = a
	d.mu.Unlock()
	defer accountAt(d.options.Env, a.account).quota.expire()
	fresh, err := d.open(ctx, a, from)
	if err == nil {
		err = a.configure(ctx, config)
	}
	if err != nil {
		return a.explain(err)
	}
	missed := from.unseen
	if fresh {
		missed = from.history
	}
	told, err := handoff(ctx, missed, config.ConvertToLLM)
	if err != nil {
		return err
	}
	if len(told) > 0 && command(blocks) {
		// agy reads a command only at the start of a prompt, so the conversation goes first, alone.
		t.muted = true
		err = d.prompt(ctx, a, t, append(told, acpPromptBlock{Type: "text", Text: "Reply only with OK; the next message says what to do."}), config)
		t.muted = false
		if err != nil {
			return a.explain(err)
		}
		told = nil
	}
	for blocks = append(told, blocks...); ; {
		if err := d.prompt(ctx, a, t, blocks, config); err != nil {
			return a.explain(err)
		}
		// agy ends its turn at a refused call and never tells the model why; Orb does, as its own
		// loop hands the reason back as the call's result.
		d.mu.Lock()
		refusal := t.refusal()
		d.mu.Unlock()
		if refusal == "" {
			return nil
		}
		blocks = []acpPromptBlock{{Type: "text", Text: refusal}}
	}
}

// acquire returns the live agy of the selected account, starting one when there is none.
func (d *Driver) acquire(ctx context.Context) (*agy, error) {
	if d.options.Blocked != nil {
		return nil, d.options.Blocked
	}
	account := ""
	if d.options.Account != nil {
		var err error
		if account, err = d.options.Account(ctx); err != nil {
			return nil, err
		}
	}
	d.mu.Lock()
	a, closed := d.agent, d.closed
	// agy learns of a tool turned on between two turns only as it starts.
	current := a != nil && a.account == account && a.alive() && (!d.tools.Stale() || a.work.running())
	d.mu.Unlock()
	if closed {
		return nil, errors.New("this conversation is closed")
	}
	if current {
		return a, nil
	}
	d.drop()
	env, err := agyEnv(d.options.Env, account)
	if err != nil {
		return nil, err
	}
	a, err = startAgent(ctx, d.options.spawn, d.options.Manager.GetCWD(), env, d.notified, d.asked)
	if err != nil {
		return nil, err
	}
	a.account, a.work = account, newBackground(d.options.Activity, dataDir(env))
	d.mu.Lock()
	if closed = d.closed; !closed {
		d.agent = a
	}
	d.mu.Unlock()
	if closed {
		a.proc.close()
		return nil, errors.New("this conversation is closed")
	}
	return a, nil
}

// startAgent starts an agy that has said hello.
func startAgent(ctx context.Context, spawn processSpawner, cwd string, env []string, notified func(*agy, string, json.RawMessage), asked func(*agy, string, json.RawMessage) (any, error)) (*agy, error) {
	proc, err := spawn(cwd, env)
	if err != nil {
		return nil, err
	}
	a := &agy{proc: proc}
	a.rpc = newRPCClient(proc.stdout, proc.stdin,
		func(method string, params json.RawMessage) { notified(a, method, params) },
		func(method string, params json.RawMessage) (any, error) { return asked(a, method, params) })
	if err := a.call(ctx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"elicitation": map[string]any{"form": map[string]any{}, "url": map[string]any{}}},
		"clientInfo":         map[string]any{"name": "orb", "version": serve.Implementation.Version},
	}, nil); err != nil {
		err = a.explain(err)
		proc.close()
		return nil, err
	}
	return a, nil
}

func (a *agy) call(ctx context.Context, method string, params, out any) error {
	bounded, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	err := a.rpc.Call(bounded, method, params, out)
	if err != nil && ctx.Err() == nil && bounded.Err() != nil {
		return fmt.Errorf("agy did not answer %s within %s", method, startTimeout)
	}
	return err
}

type acpSession struct {
	SessionID     string            `json:"sessionId"`
	ConfigOptions []acpConfigOption `json:"configOptions"`
}

// open brings a to the agy session the conversation continues from; fresh is a new one, which knows
// nothing of it yet.
func (d *Driver) open(ctx context.Context, a *agy, from link) (fresh bool, err error) {
	params, err := d.sessionParams()
	if err != nil {
		return false, err
	}
	var opened acpSession
	if from.Session != "" {
		if !from.ahead && a.session == from.Session {
			return false, nil
		}
		method := "session/resume"
		params["sessionId"] = from.Session
		if from.ahead {
			// The branch leaves agy's session where the binding was made: agy copies it up to there.
			method = "session/fork"
			params["_meta"].(map[string]any)["jetbrains"] = map[string]any{"air": map[string]any{"fork": map[string]any{"messageId": from.Step}}}
		}
		if from.Step != "" || !from.ahead {
			if err = a.call(ctx, method, params, &opened); err == nil {
				d.enter(a, opened, from.Step)
				return false, nil
			}
			if ctx.Err() != nil || !a.alive() {
				return false, err
			}
		}
		// agy no longer holds that session: the conversation goes on in a new one.
		delete(params, "sessionId")
		delete(params["_meta"].(map[string]any), "jetbrains")
	}
	if err = a.call(ctx, "session/new", params, &opened); err != nil {
		return false, err
	}
	d.enter(a, opened, "")
	return true, nil
}

func (d *Driver) enter(a *agy, opened acpSession, step string) {
	d.mu.Lock()
	a.session, a.step = opened.SessionID, step
	a.setOptions(opened.ConfigOptions)
	a.work.follow(a.session)
	d.mu.Unlock()
}

// configure gives the session the chosen model and thinking level, and the mode in which agy asks
// Orb about every call.
func (a *agy) configure(ctx context.Context, config engine.AgentLoopConfig) error {
	set := func(id, value string) error {
		option := a.option(id)
		if value == "" || option == nil || option.CurrentValue == value {
			return nil
		}
		var result struct {
			ConfigOptions []acpConfigOption `json:"configOptions"`
		}
		if err := a.call(ctx, "session/set_config_option", map[string]any{"sessionId": a.session, "configId": option.ID, "value": value}, &result); err != nil {
			return err
		}
		a.setOptions(result.ConfigOptions)
		return nil
	}
	if err := set("mode", "default"); err != nil {
		return err
	}
	if option := a.option("model"); option != nil && !option.offers(config.Model.ID) {
		return fmt.Errorf("%s is not available on this Antigravity account; pick another model with /model", cmp.Or(config.Model.Name, config.Model.ID))
	}
	if err := set("model", config.Model.ID); err != nil {
		return err
	}
	return set("thought_level", thoughtLevel(config.Reasoning, a.option("thought_level")))
}

// prompt sends blocks and waits for agy's turn to end. Messages queued meanwhile join it at once: agy
// ends the prompt under way, lets the command it runs go on, and answers both with all that came before.
func (d *Driver) prompt(ctx context.Context, a *agy, t *translation, blocks []acpPromptBlock, config engine.AgentLoopConfig) error {
	send := func(blocks []acpPromptBlock) (<-chan rpcResult, error) {
		_, answer, err := a.rpc.Start("session/prompt", map[string]any{"sessionId": a.session, "prompt": blocks})
		return answer, err
	}
	d.mu.Lock()
	if t.sent = true; !t.muted && !t.asked {
		t.asked, t.since = true, a.step
	}
	d.mu.Unlock()
	answer, err := send(blocks)
	if err != nil {
		return err
	}
	cancel := func() { _ = a.rpc.Notify("session/cancel", map[string]any{"sessionId": a.session}) }
	tick := time.NewTicker(pace)
	defer tick.Stop()
	done, grace := ctx.Done(), (<-chan time.Time)(nil)
	for {
		select {
		case result := <-answer:
			return t.stopped(result)
		case <-tick.C:
		case <-done:
			done, grace = nil, time.After(cancelGrace)
			cancel()
			continue
		case <-grace:
			d.drop()
			return ctx.Err()
		}
		d.mu.Lock()
		a.work.poll(t, &d.aside)
		t.settle(time.Now())
		ready, err := t.asking == 0 && !t.muted, t.err
		d.mu.Unlock()
		if err != nil {
			cancel()
			return err
		}
		if !ready || ctx.Err() != nil || config.GetSteeringMessages == nil {
			continue
		}
		messages, err := config.GetSteeringMessages(ctx)
		if err != nil {
			cancel()
			return err
		}
		blocks, err := promptBlocks(ctx, messages, config.ConvertToLLM)
		if err != nil {
			cancel()
			return err
		}
		d.mu.Lock()
		if len(blocks) > 0 {
			t.release()
			t.spent = turnUsage{} // agy counts each prompt's use from nothing
		}
		t.said = append(t.said, messages...)
		d.mu.Unlock()
		if len(blocks) == 0 {
			continue // nothing for the model: a note an extension shows the user
		}
		if answer, err = send(blocks); err != nil {
			return err
		}
	}
}

// explain says what a failed turn means to the user.
func (a *agy) explain(err error) error {
	var refused *RPCError
	switch {
	case IsAuthRequired(err):
		return errors.New("Antigravity is signed out: sign in with /login (or `agy login`), then send your message again") //nolint:staticcheck // Product text.
	case errors.As(err, &refused):
		return errors.New("Antigravity: " + refused.Message) //nolint:staticcheck // Product text.
	case !a.alive():
		a.proc.close()
		reason := "agy stopped unexpectedly"
		if said := a.proc.stderr(); said != "" {
			lines := strings.Split(said, "\n")
			reason += ": " + strings.Join(lines[max(0, len(lines)-3):], " ")
		}
		return errors.New(reason)
	}
	return err
}

func readUpdate(method string, params json.RawMessage) (session string, update sessionUpdate, ok bool) {
	var message struct {
		SessionID string        `json:"sessionId"`
		Update    sessionUpdate `json:"update"`
	}
	ok = method == "session/update" && json.Unmarshal(params, &message) == nil
	return message.SessionID, message.Update, ok
}

// notified takes one of agy's notifications, in the order agy sent them.
func (d *Driver) notified(a *agy, method string, params json.RawMessage) {
	session, update, ok := readUpdate(method, params)
	if !ok {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case d.agent != a:
	case update.Kind == "session_info_update":
		if name := d.options.Manager.GetSessionName(); update.Title != "" && (name == nil || *name == "") && d.options.Name != nil {
			d.options.Name(update.Title)
		}
	case update.Kind == "config_option_update":
		if session == a.session {
			a.setOptions(update.ConfigOptions)
		}
	case d.turn != nil && session == a.session:
		d.turn.update(a, update)
	default:
		// A command left running, a dev server among them, may end between two turns.
		if a.work.updated(update, &d.aside) && session != a.session {
			d.aside.foreign = true
		}
	}
}

// asked answers one of agy's questions, from the turn it belongs to.
func (d *Driver) asked(a *agy, method string, params json.RawMessage) (any, error) {
	d.mu.Lock()
	t := d.turn
	if d.agent != a {
		t = nil
	}
	d.mu.Unlock()
	switch method {
	case "session/request_permission":
		return d.permit(a, t, params)
	case "elicitation/create":
		if t == nil {
			return map[string]any{"action": "cancel"}, nil
		}
		return d.elicit(t, params), nil
	}
	return nil, &RPCError{Code: -32601, Message: "unsupported client method: " + method}
}

// permit has Orb's permission policy judge a call agy is about to make, as it judges Orb's own.
func (d *Driver) permit(a *agy, t *translation, params json.RawMessage) (any, error) {
	var request struct {
		Call    sessionUpdate `json:"toolCall"`
		Options []struct {
			ID   string `json:"optionId"`
			Kind string `json:"kind"`
		} `json:"options"`
	}
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, &RPCError{Code: -32602, Message: "invalid permission request"}
	}
	allowed, reason := d.approve(t, request.Call)
	if t != nil {
		d.mu.Lock()
		if !allowed {
			t.refuse(request.Call, reason)
		}
		t.touched = time.Now()
		d.mu.Unlock()
	}
	want := "reject_once"
	if allowed {
		want = "allow_once"
	}
	for _, option := range request.Options {
		if option.Kind == want {
			return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": option.ID}}, nil
		}
	}
	return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
}

func (d *Driver) approve(t *translation, update sessionUpdate) (allowed bool, reason string) {
	if t == nil {
		return false, "no turn is running"
	}
	name, args, served := d.orbCall(update)
	if served {
		return true, "" // Orb's policy judges it where it runs
	}
	if covered[name] && !slices.ContainsFunc(t.tools, func(tool engine.AgentTool) bool { return tool.Spec().Name == name }) {
		return false, "the " + name + " tool is off in this conversation"
	}
	if t.config.BeforeToolCall == nil {
		return true, ""
	}
	defer d.ask()()
	if t.ctx.Err() != nil {
		return false, "Operation aborted"
	}
	call := &ai.ToolCall{ID: update.ID, Name: name, Arguments: args}
	result, err := t.config.BeforeToolCall(t.ctx, engine.BeforeToolCallContext{ToolCall: call, Args: args,
		AssistantMessage: &ai.AssistantMessage{Content: ai.AssistantContent{call}}, Context: &engine.AgentContext{}})
	switch {
	case err != nil:
		return false, err.Error()
	case result != nil && result.Block:
		return false, cmp.Or(result.Reason, "blocked")
	}
	return true, ""
}

// ask waits for the user to be free and holds back what they say until the question is settled, as
// Orb's own loop does: agy would drop the question for it.
func (d *Driver) ask() (settled func()) {
	count := func(t *translation, by int) *translation {
		d.mu.Lock()
		defer d.mu.Unlock()
		if t == nil {
			t = d.turn
		}
		if t != nil {
			t.asking += by
		}
		return t
	}
	t := count(nil, 1)
	d.asking.Lock()
	return func() {
		d.asking.Unlock()
		if t != nil {
			count(t, -1)
		}
	}
}

// elicit puts a question of agy, or of one of its own MCP servers, to the user.
func (d *Driver) elicit(t *translation, params json.RawMessage) map[string]any {
	defer d.ask()()
	var question struct {
		CallID string `json:"toolCallId"`
	}
	_ = json.Unmarshal(params, &question)
	d.mu.Lock()
	asked := t.calls[question.CallID]
	d.mu.Unlock()
	if asked == nil || asked.Name != questions.ToolName {
		return questions.Elicit(t.ctx, params, d.options.Ask, panel.Draw)
	}
	return askQuestions(t.ctx, asked.Arguments, d.options.Ask)
}
