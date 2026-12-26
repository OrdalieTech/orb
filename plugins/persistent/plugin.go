// Package persistent keeps a session working on an objective round after round, within budgets, until
// the model finishes it, the operator's verification command agreeing, or someone stops it.
package persistent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/exchange"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/tools"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/plugins/activity"
	"github.com/OrdalieTech/orb/plugins/internal/toolutil"
	"github.com/OrdalieTech/orb/plugins/wake"
)

const (
	statusKey         = "persistent"
	roundType         = "persistent:round"
	maxIdleRounds     = 3 // rounds in a row without a tool call: the model has nothing left to do
	verifyOutputLimit = 8 * 1024
	waitPoll          = 500 * time.Millisecond
)

// Bash builds the host's bash tool for a directory, sandbox and environment included.
type Bash func(cwd string) (engine.AgentTool, error)

// Options are what the host and tests supply.
type Options struct {
	// Bash runs the verification command; nil runs plain local bash.
	Bash     Bash
	Settings *config.SettingsManager
	// Verify replaces running the command through Bash.
	Verify func(ctx context.Context, command, cwd string, timeout time.Duration) VerificationResult
}

// Extension returns the persistent-mode plugin.
func Extension(options Options) extensions.Factory {
	return func(api extensions.API) error {
		var settings map[string]any
		if options.Settings != nil {
			settings = options.Settings.GetPluginSettings("persistent")
		}
		c := &controller{api: api, verify: options.Verify, sent: map[string]bool{}}
		c.cfg, c.problem = FromSettings(settings)
		c.state = newState(c.cfg)
		if c.verify == nil {
			bash := options.Bash
			if bash == nil {
				bash = func(cwd string) (engine.AgentTool, error) { return tools.NewBashTool(cwd, nil), nil }
			}
			c.verify = func(ctx context.Context, command, cwd string, timeout time.Duration) VerificationResult {
				return runVerification(ctx, bash, command, cwd, timeout)
			}
		}
		api.RegisterMessageRenderer(roundType, activity.Notice)
		c.registerHooks()
		c.registerCommand()
		c.registerTools()
		return nil
	}
}

func runVerification(ctx context.Context, bash Bash, command, cwd string, timeout time.Duration) VerificationResult {
	tool, err := bash(cwd)
	var result engine.AgentToolResult
	if err == nil {
		result, err = tool.Execute(ctx, "persistent-verify", map[string]any{"command": command, "timeout": timeout.Seconds()}, nil)
	}
	if err != nil {
		return VerificationResult{ExitCode: -1, Output: tail(err.Error())}
	}
	verified := VerificationResult{Passed: !result.IsError, Output: tail(ai.ContentText(result.Content))}
	if result.IsError {
		verified.ExitCode = 1
	}
	if structured, ok := result.StructuredContent.(map[string]any); ok {
		if code, ok := structured["exit_code"].(int); ok {
			verified.ExitCode, verified.Passed = code, verified.Passed && code == 0
		}
	}
	return verified
}

// tail keeps the end of a command's output, where failures are summed up.
func tail(output string) string {
	output = strings.TrimSpace(output)
	if len(output) > verifyOutputLimit {
		output = "…" + strings.ToValidUTF8(output[len(output)-verifyOutputLimit:], "")
	}
	return output
}

type controller struct {
	api     extensions.API
	cfg     Config
	problem error
	verify  func(ctx context.Context, command, cwd string, timeout time.Duration) VerificationResult

	mu     sync.Mutex
	closed bool
	state  RunState
	since  time.Time   // when the active run's time was last counted
	expiry *time.Timer // fires when that run's time is spent
	// trusted is the verification command the operator set or confirmed in this process. One read from a
	// session file may be someone else's: it runs nothing before that.
	trusted gate

	round   string // the last round opened; an older one's message starts no work
	opening bool   // it has yet to begin: its turn, and no other, opens the next
	failed  int    // rounds in a row that ended in an error
	idle    int    // rounds in a row without a tool call

	// User messages on their way to the model.
	typed int             // the user's
	sent  map[string]bool // those extensions wrote

	// The turn under way.
	going   bool // until it settles
	ours    bool // it is a round of the run, which may have been paused since
	stale   bool // it says nothing of the run: it opened on an older round's message, or ended before the run started
	human   bool // it answers what the user typed, and has opened no run yet
	replied bool // the model has spoken since
	last    *ai.AssistantMessage
	worked  bool // it called a tool
}

// countLocked adds the active run's time since it was last counted.
func (c *controller) countLocked() {
	now := time.Now()
	if c.state.Status == StatusActive {
		c.state.Elapsed += now.Sub(c.since)
	}
	c.since = now
}

func (c *controller) saveLocked(ctx context.Context, session extensions.Context) {
	if c.closed {
		return // the session's context panics from then on
	}
	c.countLocked()
	_ = c.api.AppendEntry(ctx, StateEntryType, c.state)
	c.showLocked(session)
}

func (c *controller) showLocked(session extensions.Context) {
	if c.closed {
		return
	}
	var line *string
	if text := c.state.statusLine(); text != "" {
		line = &text
	}
	session.UI().SetStatus(statusKey, line)
}

// moveLocked takes the run to status and saves it. An active one is stopped when its time is spent.
func (c *controller) moveLocked(ctx context.Context, session extensions.Context, status Status, reason string) {
	c.countLocked()
	c.state.Status, c.state.Reason = status, reason
	if c.expiry != nil {
		c.expiry.Stop()
		c.expiry = nil
	}
	if status == StatusActive {
		c.failed, c.idle, c.ours = 0, 0, c.going
		c.expiry = time.AfterFunc(c.state.timeLeft(), func() { c.enforce(session) })
	}
	c.saveLocked(ctx, session)
}

// enforce pauses a run whose time or tokens are spent and ends the round under way.
func (c *controller) enforce(session extensions.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.countLocked()
	spent := c.state.overBudget()
	if c.closed || c.state.Status != StatusActive || spent == "" {
		return
	}
	c.moveLocked(context.Background(), session, StatusPaused, spent)
	session.Abort()
	notifyPaused(session, spent)
}

func notifyPaused(session extensions.Context, reason string) {
	next := "/persistent resume continues it."
	switch reason {
	case roundLimit, timeLimit, tokenLimit:
		next = "/persistent resume gives it the same budget again."
	}
	session.UI().Notify(fmt.Sprintf("Persistent mode paused (%s). %s", truncate(reason, 300), next), extensions.NotifyWarning)
}

// open starts the next round, once the agent_settled handlers are through. The first one, first, is the
// objective as the user wrote it. A round that cannot open pauses the run.
func (c *controller) open(ctx context.Context, session extensions.Context, first bool) {
	c.mu.Lock()
	c.state.Rounds++
	c.saveLocked(ctx, session)
	c.round, c.opening = c.state.round(), true
	round, objective := c.round, c.state.Objective
	c.mu.Unlock()
	var err error
	if first {
		err = c.api.SendUserMessage(ctx, ai.NewUserText(objective), nil)
	} else {
		trigger := true
		err = c.api.SendMessage(ctx, extensions.CustomMessage{CustomType: roundType, Content: round, Display: true}, &extensions.SendMessageOptions{TriggerTurn: &trigger})
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil && c.opening && session.IsIdle() {
		err = errors.New("another plugin took the round's message")
	}
	if err == nil {
		return
	}
	c.opening = false
	if c.state.Status == StatusActive {
		c.state.Rounds--
		c.moveLocked(ctx, session, StatusPaused, err.Error())
		notifyPaused(session, err.Error())
	}
}

func (c *controller) restore(session extensions.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state, c.opening = newState(c.cfg), false
	for _, entry := range slices.Backward(session.SessionManager().GetBranch()) {
		if entry.Type == "custom" && entry.CustomType == StateEntryType {
			c.state = restoreState(entry.Data, c.cfg)
			break
		}
	}
	c.showLocked(session)
}

func (c *controller) registerHooks() {
	on := func(event extensions.EventType, handle func(context.Context, extensions.Event, extensions.Context) any) {
		c.api.On(event, func(ctx context.Context, event extensions.Event, session extensions.Context) (any, error) {
			return handle(ctx, event, session), nil
		})
	}
	on(extensions.EventSessionStart, func(_ context.Context, _ extensions.Event, session extensions.Context) any {
		c.restore(session)
		if c.problem != nil {
			session.UI().Notify("Persistent mode ignores settings it cannot read:\n"+c.problem.Error(), extensions.NotifyWarning)
		}
		return nil
	})
	on(extensions.EventSessionTree, func(_ context.Context, _ extensions.Event, session extensions.Context) any {
		c.restore(session)
		return nil
	})
	on(extensions.EventSessionShutdown, func(context.Context, extensions.Event, extensions.Context) any {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.closed = true
		if c.expiry != nil {
			c.expiry.Stop()
		}
		return nil
	})
	on(extensions.EventInput, func(_ context.Context, event extensions.Event, _ extensions.Context) any {
		input, _ := event.(extensions.InputEvent)
		c.mu.Lock()
		defer c.mu.Unlock()
		if input.Source == extensions.InputExtension {
			c.sent[input.Text] = true
		} else if byUser(input.Text) {
			c.typed++
		}
		return nil
	})
	on(extensions.EventBeforeAgentStart, func(_ context.Context, event extensions.Event, session extensions.Context) any {
		start, _ := event.(extensions.BeforeAgentStartEvent)
		c.mu.Lock()
		c.countLocked()
		active, state := c.state.Status == StatusActive, c.state
		if start.Message != nil {
			c.stale = start.Message.CustomType == roundType && (!active || start.Message.Content != c.round)
		} else { // the objective, sent as the first round's prompt, unless the user typed another one
			c.stale = c.opening && !active && state.Rounds == 1 && c.typed == 0
		}
		stale := c.stale
		c.mu.Unlock()
		if stale {
			session.Abort()
		}
		if stale || !active {
			return nil
		}
		return extensions.BeforeAgentStartResult{Message: &extensions.CustomMessage{CustomType: "persistent:mode", Content: state.guidance()}}
	})
	on(extensions.EventAgentStart, func(context.Context, extensions.Event, extensions.Context) any {
		c.mu.Lock()
		c.going, c.ours = true, c.ours || c.state.Status == StatusActive
		c.mu.Unlock()
		return nil
	})
	on(extensions.EventMessageStart, func(_ context.Context, event extensions.Event, _ extensions.Context) any {
		if start, ok := event.(extensions.MessageStartEvent); ok {
			c.hear(start.Message)
		}
		return nil
	})
	on(extensions.EventMessageEnd, func(_ context.Context, event extensions.Event, session extensions.Context) any {
		end, _ := event.(extensions.MessageEndEvent)
		message := assistant(end.Message)
		if message == nil {
			return nil
		}
		c.mu.Lock()
		c.last = message
		active := c.state.Status == StatusActive
		if active {
			c.state.Tokens += message.Usage.TotalTokens - message.Usage.CacheRead
			c.countLocked()
			c.showLocked(session)
		}
		c.mu.Unlock()
		if active {
			c.enforce(session)
		}
		return nil
	})
	on(extensions.EventToolExecutionStart, func(context.Context, extensions.Event, extensions.Context) any {
		c.mu.Lock()
		c.worked = true
		c.mu.Unlock()
		return nil
	})
	on(extensions.EventAgentSettled, func(ctx context.Context, event extensions.Event, session extensions.Context) any {
		settled, _ := event.(extensions.AgentSettledEvent)
		c.settle(ctx, settled.Aborted, session)
		return nil
	})
}

// hear tells whose word the turn follows. Only the user's typed one lets the model start or resume a
// run: neither a round, a wake, another conversation's or extension's message nor a background job's
// report does. Custom messages that come with the user's, before the model answers, take nothing from it.
func (c *controller) hear(message engine.AgentMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch message := message.(type) {
	case *ai.UserMessage:
		// Input handlers and image notes change a text on its way: one nobody knows may be an extension's
		// while one of theirs is awaited and none of the user's is.
		text := userText(message)
		written := c.sent[text] || c.typed == 0 && len(c.sent) != 0
		c.human, c.replied = byUser(text) && !written, false
		c.opening = c.opening && (c.human || c.state.Rounds > 1) // the first round is the objective, as a user message
		delete(c.sent, text)
		if c.human {
			c.typed = max(0, c.typed-1)
		}
	case *ai.AssistantMessage, ai.AssistantMessage:
		c.replied = true
	case *harness.CustomMessage:
		c.human = c.human && !c.replied
		c.opening = c.opening && (message.CustomType != roundType || message.Content != c.round)
	}
}

// byUser reports that a typed message is not one Orb delivers as typed: a wake, or what another
// conversation's agent wrote.
func byUser(text string) bool {
	_, peer := exchange.ParseIncoming(text)
	return !peer && !strings.Contains(text, wake.Marker)
}

func userText(message *ai.UserMessage) string {
	if message.Content.Text != nil {
		return *message.Content.Text
	}
	return ai.ContentText(message.Content.Blocks)
}

func assistant(message engine.AgentMessage) *ai.AssistantMessage {
	switch message := message.(type) {
	case *ai.AssistantMessage:
		return message
	case ai.AssistantMessage:
		return &message
	}
	return nil
}

// settle ends a round once Orb's own retries and the queued messages are through, and opens the next
// one unless something says to pause.
func (c *controller) settle(ctx context.Context, aborted bool, session extensions.Context) {
	c.mu.Lock()
	last, worked, stale := c.last, c.worked, c.stale
	c.going, c.ours, c.human, c.replied, c.last, c.worked, c.stale = false, false, false, false, nil, false, false
	cancelled := !stale && (aborted || last != nil && last.StopReason == ai.StopReasonAborted)
	if session.IsIdle() {
		c.opening = c.opening && stale // else it was lost, as when the session moved in its tree
		if !session.HasPendingMessages() {
			c.typed = 0
			clear(c.sent)
		}
	}
	if c.state.Status != StatusActive || c.opening && !cancelled {
		c.mu.Unlock()
		return
	}
	reason := ""
	switch {
	case stale: // its run was paused, then resumed: it says nothing of this one
	case cancelled:
		reason = "cancelled"
	case last != nil && last.StopReason == ai.StopReasonLength:
		reason = "the answer reached the model's output limit"
	case last == nil || last.StopReason == ai.StopReasonError:
		if c.failed++; c.failed >= c.cfg.MaxConsecutiveErrors {
			reason = "error"
			if last != nil && last.ErrorMessage != nil {
				reason += ": " + *last.ErrorMessage
			}
		}
	case worked:
		c.failed, c.idle = 0, 0
	default:
		c.failed = 0
		if c.idle++; c.idle >= maxIdleRounds {
			reason = fmt.Sprintf("%d rounds in a row did no work", c.idle)
		}
	}
	c.countLocked()
	if reason = cmp.Or(reason, c.state.spent()); reason != "" {
		c.moveLocked(ctx, session, StatusPaused, reason)
	}
	c.mu.Unlock()
	if reason != "" {
		notifyPaused(session, reason)
		return
	}
	c.open(ctx, session, false)
}

const startUsage = `/persistent start [--rounds N] [--minutes M] [--tokens T] [--verify "cmd"] <objective>`

func (c *controller) registerCommand() {
	subcommands := []extensions.AutocompleteItem{
		{Value: "start ", Label: "start", Description: "Work on an objective round after round: " + startUsage},
		{Value: "status", Label: "status", Description: "Show the run and what it used of its budgets"},
		{Value: "pause", Label: "pause", Description: "Let the round under way end and open no other"},
		{Value: "resume", Label: "resume", Description: "Continue a paused run, with new budgets if one was spent"},
		{Value: "stop", Label: "stop", Description: "End the run and the round under way"},
		{Value: "verify ", Label: "verify", Description: "Set, show or clear (off) the command that must pass before the run is done"},
	}
	c.api.RegisterCommand("persistent", extensions.Command{
		Description: "Work on an objective round after round (start|status|pause|resume|stop|verify)",
		GetArgumentCompletions: func(_ context.Context, prefix string) ([]extensions.AutocompleteItem, error) {
			prefix = strings.ToLower(strings.TrimSpace(prefix))
			return slices.DeleteFunc(slices.Clone(subcommands), func(item extensions.AutocompleteItem) bool {
				return !strings.HasPrefix(item.Label, prefix)
			}), nil
		},
		Handler: func(ctx context.Context, args string, session extensions.CommandContext) error {
			name, rest, _ := strings.Cut(strings.TrimSpace(args), " ")
			rest = strings.TrimSpace(rest)
			var said string
			var err error
			switch strings.ToLower(name) {
			case "", "status":
				c.mu.Lock()
				c.countLocked()
				said = c.state.describe()
				c.mu.Unlock()
			case "start":
				err = c.start(ctx, session, rest)
			case "pause":
				said, err = c.pause(ctx, session, rest)
			case "resume":
				err = c.resume(ctx, session)
			case "stop":
				said, err = c.stop(ctx, session, rest)
			case "verify":
				said, err = c.setGate(ctx, session, rest)
			default:
				said = "Usage: /persistent <start|status|pause|resume|stop|verify>"
			}
			if err != nil {
				session.UI().Notify(err.Error(), extensions.NotifyError)
			} else if said != "" {
				session.UI().Notify(said, extensions.NotifyInfo)
			}
			return nil
		},
	})
}

func (c *controller) start(ctx context.Context, session extensions.CommandContext, args string) error {
	in, err := parseStartArgs(args)
	if err != nil {
		return err
	}
	if in.objective == "" {
		return errors.New("Usage: " + startUsage) //nolint:staticcheck // Shown as is.
	}
	next := newState(c.cfg)
	next.Objective = in.objective
	next.MaxRounds, next.MaxMinutes = cmp.Or(in.rounds, next.MaxRounds), cmp.Or(in.minutes, next.MaxMinutes)
	next.MaxTokens = cmp.Or(int64(in.tokens), next.MaxTokens)
	if in.verify != "" {
		next.VerifyCommand, next.VerifyCwd = in.verify, session.CWD()
	} else if err := c.confirmGate(ctx, session); err != nil {
		return err
	}
	c.mu.Lock()
	switch {
	case c.state.Status == StatusActive:
		err = errors.New("a persistent run is already active; stop it first")
	case !session.IsIdle():
		err = errors.New("wait for the turn under way to end, or stop it, before starting a persistent run")
	case in.verify == "" && !c.trustedLocked():
		err = errGateChanged
	default:
		if in.verify != "" {
			c.trusted = next.gate()
		} else {
			next.VerifyCommand, next.VerifyCwd = c.state.VerifyCommand, c.state.VerifyCwd
		}
		c.state = next
		c.opening, c.stale = true, c.going
		c.moveLocked(ctx, session, StatusActive, "")
	}
	c.mu.Unlock()
	if err != nil {
		return err
	}
	session.UI().Notify("Persistent mode started: "+truncate(in.objective, 80), extensions.NotifyInfo)
	c.open(ctx, session, true)
	return nil
}

func (c *controller) pause(ctx context.Context, session extensions.Context, reason string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Status != StatusActive {
		return "", errors.New("no persistent run is active")
	}
	c.human = false
	c.moveLocked(ctx, session, StatusPaused, cmp.Or(reason, "by the user"))
	return "Persistent mode paused: no other round opens.", nil
}

func (c *controller) resume(ctx context.Context, session extensions.CommandContext) error {
	if err := c.confirmGate(ctx, session); err != nil {
		return err
	}
	c.mu.Lock()
	idle := session.IsIdle()
	var err error
	switch {
	case c.state.Status != StatusPaused:
		err = errors.New("no persistent run is paused")
	case !c.trustedLocked():
		err = errGateChanged
	case !idle && !c.going && !c.opening:
		err = errors.New("wait for the compaction under way to end before resuming the persistent run")
	}
	if err != nil {
		c.mu.Unlock()
		return err
	}
	opening := c.opening && !idle
	if spent := c.state.spent(); spent != "" && (!opening || spent != roundLimit) { // the round on its way is counted
		c.state.Rounds, c.state.Elapsed, c.state.Tokens = 0, 0, 0
	}
	if idle {
		c.opening, c.stale = true, c.going
	}
	c.moveLocked(ctx, session, StatusActive, "")
	c.mu.Unlock()
	if !idle && !opening {
		session.UI().Notify("Persistent mode resumed: the next round opens when this turn ends.", extensions.NotifyInfo)
		return nil
	}
	session.UI().Notify("Persistent mode resumed.", extensions.NotifyInfo)
	if !opening {
		c.open(ctx, session, false)
	}
	return nil
}

func (c *controller) stop(ctx context.Context, session extensions.Context, reason string) (string, error) {
	c.mu.Lock()
	round := c.state.Status == StatusActive || c.ours
	if c.state.Status != StatusActive && c.state.Status != StatusPaused {
		c.mu.Unlock()
		return "", errors.New("no persistent run is active")
	}
	c.human = false
	c.moveLocked(ctx, session, StatusStopped, cmp.Or(reason, "by the user"))
	c.mu.Unlock()
	if round {
		session.Abort()
	}
	return "Persistent mode stopped.", nil
}

func (c *controller) setGate(ctx context.Context, session extensions.Context, command string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case command == "" && c.state.VerifyCommand == "":
		return "No verification command is set. Usage: /persistent verify <command>, or off", nil
	case command == "":
		return "Verification command: " + c.state.VerifyCommand, nil
	case c.state.Status == StatusActive:
		return "", errors.New("pause the persistent run before changing its verification command")
	}
	c.state.LastVerification = nil
	if strings.EqualFold(command, "off") || strings.EqualFold(command, "clear") {
		c.state.VerifyCommand, c.state.VerifyCwd = "", ""
		c.saveLocked(ctx, session)
		return "Verification command removed.", nil
	}
	c.state.VerifyCommand, c.state.VerifyCwd = command, session.CWD()
	c.trusted = c.state.gate()
	c.saveLocked(ctx, session)
	return "A persistent run is done only once this passes: " + command, nil
}

var errGateChanged = errors.New("the session's verification command changed meanwhile; try again")

// confirmGate asks the user before a verification command read from the session file may run.
func (c *controller) confirmGate(ctx context.Context, session extensions.Context) error {
	c.mu.Lock()
	asked, trusted := c.state.gate(), c.trustedLocked()
	c.mu.Unlock()
	if trusted {
		return nil
	}
	if yes, _ := session.UI().Confirm(ctx, "Run this command to verify the persistent run?", fmt.Sprintf("%s\n\nIn %s. It was saved in the session file.", asked.command, asked.cwd), nil); !yes {
		return fmt.Errorf("the verification command saved in this session is not confirmed: %s\nSet it with /persistent verify <command>, or remove it with /persistent verify off", asked.command)
	}
	c.mu.Lock()
	c.trusted = asked
	c.mu.Unlock()
	return nil
}

func (c *controller) trustedLocked() bool {
	return c.state.VerifyCommand == "" || c.state.gate() == c.trusted
}

// mayOpenLocked says whether the model may start or resume a run.
func (c *controller) mayOpenLocked() error {
	if !c.human {
		return errors.New("only a direct human turn can start or resume a persistent run, once")
	}
	if !c.trustedLocked() {
		return errors.New("the verification command comes from the session file: ask the user to confirm it with /persistent resume, or to set it with /persistent verify")
	}
	return nil
}

const reasonOnly = `{"type":"object","required":["reason"],"properties":{"reason":{"type":"string","description":%q}}}`

func (c *controller) registerTools() {
	type input struct {
		Objective  string
		MaxRounds  int `json:"max_rounds"`
		MaxMinutes int `json:"max_minutes"`
		Seconds    int
		Reason     string
		Summary    string
	}
	for _, tool := range []struct {
		name, label, description, parameters string
		run                                  func(context.Context, extensions.Context, input) (map[string]any, error)
	}{
		{
			"persistent_start", "Persistent Start",
			"Open an autonomous multi-round persistent run, on a direct human turn, when the user asks to keep working until an objective is achieved. This turn is its first round.",
			`{"type":"object","required":["objective"],"properties":{"objective":{"type":"string","description":"Concrete objective to keep working toward across autonomous rounds."},"max_rounds":{"type":"integer","minimum":1,"description":"Optional round cap, at most the user's default."},"max_minutes":{"type":"integer","minimum":1,"description":"Optional time budget in minutes, at most the user's default."}}}`,
			func(ctx context.Context, session extensions.Context, in input) (map[string]any, error) {
				c.mu.Lock()
				defer c.mu.Unlock()
				next := newState(c.cfg)
				next.Objective = strings.TrimSpace(in.Objective)
				switch err := c.mayOpenLocked(); {
				case err != nil:
					return nil, err
				case c.state.Status == StatusActive:
					return nil, errors.New("a run is already active; stop or pause it first")
				case next.Objective == "":
					return nil, errors.New("objective is required")
				}
				clamped := in.MaxRounds > next.MaxRounds || in.MaxMinutes > next.MaxMinutes
				if in.MaxRounds > 0 {
					next.MaxRounds = min(in.MaxRounds, next.MaxRounds)
				}
				if in.MaxMinutes > 0 {
					next.MaxMinutes = min(in.MaxMinutes, next.MaxMinutes)
				}
				next.Rounds, next.VerifyCommand, next.VerifyCwd = 1, c.state.VerifyCommand, c.state.VerifyCwd
				c.state, c.human = next, false
				c.moveLocked(ctx, session, StatusActive, "")
				report := c.state.report()
				if clamped {
					report["budget_clamped"] = true
				}
				return report, nil
			},
		},
		{
			"persistent_status", "Persistent Status", "Read the persistent run's status, rounds and remaining budgets.",
			`{"type":"object","properties":{}}`,
			func(context.Context, extensions.Context, input) (map[string]any, error) {
				c.mu.Lock()
				defer c.mu.Unlock()
				c.countLocked()
				return c.state.report(), nil
			},
		},
		{
			"persistent_wait", "Persistent Wait", "Wait inside this call for an external job (CI, build, deploy), until the time is up or the user writes.",
			`{"type":"object","required":["seconds","reason"],"properties":{"seconds":{"type":"integer","minimum":1,"description":"Seconds to wait before checking the external job again."},"reason":{"type":"string","description":"What external job or event you are waiting on."}}}`,
			func(ctx context.Context, session extensions.Context, in input) (map[string]any, error) {
				woke, err := c.wait(ctx, session, time.Duration(max(1, in.Seconds))*time.Second)
				if err != nil {
					return nil, err
				}
				c.mu.Lock()
				defer c.mu.Unlock()
				c.countLocked()
				return map[string]any{"woke": woke, "reason": in.Reason, "status": c.state.Status, "remaining_minutes": minutesLeft(c.state)}, nil
			},
		},
		{
			"persistent_pause", "Persistent Pause", "Open no other round until the user resumes the run; its objective is kept.",
			fmt.Sprintf(reasonOnly, "Why automatic rounds are being paused."),
			func(ctx context.Context, session extensions.Context, in input) (map[string]any, error) {
				return c.leave(ctx, session, StatusPaused, in.Reason)
			},
		},
		{
			"persistent_resume", "Persistent Resume", "Resume a paused persistent run, on a direct human turn, if its budgets allow.",
			`{"type":"object","properties":{}}`,
			func(ctx context.Context, session extensions.Context, _ input) (map[string]any, error) {
				c.mu.Lock()
				defer c.mu.Unlock()
				if err := c.mayOpenLocked(); err != nil {
					return nil, err
				}
				if c.state.Status != StatusPaused {
					return nil, errors.New("no persistent run is paused")
				}
				if spent := c.state.spent(); spent != "" {
					return nil, fmt.Errorf("its budget is spent (%s): the user can renew it with /persistent resume", spent)
				}
				c.state.Rounds++
				c.human = false
				c.moveLocked(ctx, session, StatusActive, "")
				return c.state.report(), nil
			},
		},
		{
			"persistent_finish", "Persistent Finish", "Complete the persistent run, as your last action. The operator's verification command, if one is set, must pass.",
			`{"type":"object","required":["summary"],"properties":{"summary":{"type":"string","description":"Short summary of what was done and how it was verified."}}}`,
			func(ctx context.Context, session extensions.Context, in input) (map[string]any, error) {
				return c.finish(ctx, session, strings.TrimSpace(in.Summary))
			},
		},
		{
			"persistent_stop", "Persistent Stop", "End the persistent run before its objective is achieved and hand control back to the user.",
			fmt.Sprintf(reasonOnly, "Why the run is stopping and what decision is needed from the user."),
			func(ctx context.Context, session extensions.Context, in input) (map[string]any, error) {
				return c.leave(ctx, session, StatusStopped, in.Reason)
			},
		},
	} {
		c.api.RegisterTool(extensions.ToolDefinition{
			Name: tool.name, Label: tool.label, Description: tool.description, Parameters: ai.JSONSchema(tool.parameters),
			// A call waits for those before it: finishing must verify what they changed.
			ExecutionMode: engine.ToolExecutionSequential,
			Execute: func(ctx context.Context, _ string, raw any, _ engine.AgentToolUpdateCallback, session extensions.Context) (engine.AgentToolResult, error) {
				var in input
				if err := toolutil.Decode(raw, &in); err != nil {
					return engine.AgentToolResult{}, err
				}
				report, err := tool.run(ctx, session, in)
				if err != nil {
					return engine.AgentToolResult{}, fmt.Errorf("%s: %w", tool.name, err)
				}
				encoded, err := json.MarshalIndent(report, "", "  ")
				return toolutil.TextResult(string(encoded)), err
			},
		})
	}
}

// leave is the model pausing or stopping its run.
func (c *controller) leave(ctx context.Context, session extensions.Context, status Status, reason string) (map[string]any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Status != StatusActive && (status != StatusStopped || c.state.Status != StatusPaused) {
		return nil, errors.New("no persistent run is active")
	}
	c.moveLocked(ctx, session, status, cmp.Or(strings.TrimSpace(reason), "by the model"))
	return c.state.report(), nil
}

// wait returns why it ended: "timer", "user-input", or what became of the run.
func (c *controller) wait(ctx context.Context, session extensions.Context, duration time.Duration) (string, error) {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	poll := time.NewTicker(waitPoll)
	defer poll.Stop()
	for first := true; ; first = false {
		c.mu.Lock()
		status, reason := c.state.Status, c.state.Reason
		c.mu.Unlock()
		switch {
		case status != StatusActive && first:
			return "", errors.New("no persistent run is active")
		case status != StatusActive && (reason == timeLimit || reason == tokenLimit):
			return reason, nil
		case status != StatusActive:
			return string(status), nil
		case ctx.Err() != nil:
			return "", ctx.Err()
		case session.HasPendingMessages():
			return "user-input", nil
		}
		select {
		case <-ctx.Done():
		case <-poll.C:
		case <-timer.C:
			return "timer", nil
		}
	}
}

func (c *controller) finish(ctx context.Context, session extensions.Context, summary string) (map[string]any, error) {
	c.mu.Lock()
	state := c.state
	c.mu.Unlock()
	if state.Status != StatusActive {
		return nil, errors.New("no persistent run is active")
	}
	if summary == "" {
		return nil, errors.New("a summary of the work and its verification is required")
	}
	var verified *VerificationResult
	if state.VerifyCommand != "" {
		result := c.verify(ctx, state.VerifyCommand, state.VerifyCwd, time.Duration(c.cfg.VerifyTimeoutSeconds)*time.Second)
		verified = &result
	}
	c.mu.Lock()
	switch {
	case ctx.Err() != nil:
		c.mu.Unlock()
		return nil, ctx.Err()
	case c.state.Status != StatusActive || c.state.gate() != state.gate():
		c.mu.Unlock()
		return nil, errors.New("the run changed while its verification ran")
	}
	c.state.LastVerification = verified
	if verified != nil && !verified.Passed {
		c.saveLocked(ctx, session)
		c.mu.Unlock()
		return nil, fmt.Errorf("the verification command failed (exit %d); fix the issue before finishing again\n%s", verified.ExitCode, verified.Output)
	}
	c.state.Summary = summary
	c.moveLocked(ctx, session, StatusDone, "")
	report := c.state.report()
	c.mu.Unlock()
	session.UI().Notify("Persistent mode finished: "+truncate(summary, 120), extensions.NotifyInfo)
	return report, nil
}
