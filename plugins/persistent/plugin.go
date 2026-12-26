package persistent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/tools"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/plugins/internal/toolutil"
)

const widgetKey = "persistent"

// Bash builds the host's configured bash tool (sandbox, shell, toolenv, and proctree),
// matching plugins/jobs.Bash.
type Bash func(cwd string) (engine.AgentTool, error)

// Options allows hosts and tests to inject the sandboxed bash tool, clock, and verification runner.
type Options struct {
	Bash     Bash
	Settings *config.SettingsManager
	Now      func() time.Time
	Verify   func(ctx context.Context, command, cwd string, timeout time.Duration) VerificationResult
	PollStep time.Duration
}

// Extension returns the first-party persistent-mode plugin factory.
func Extension(bash Bash, settings *config.SettingsManager) extensions.Factory {
	return ExtensionWithOptions(Options{Bash: bash, Settings: settings})
}

// ExtensionWithOptions returns a persistent-mode plugin factory with injectable hooks for tests.
func ExtensionWithOptions(opts Options) extensions.Factory {
	return func(api extensions.API) error {
		cfg := DefaultConfig()
		if opts.Settings != nil {
			if parsed, err := FromSettings(opts.Settings.GetPluginSettings("persistent")); err == nil {
				cfg = parsed
			}
		}
		nowFn := opts.Now
		if nowFn == nil {
			nowFn = time.Now
		}
		verifyFn := opts.Verify
		if verifyFn == nil {
			bash := opts.Bash
			if bash == nil {
				bash = defaultBash
			}
			verifyFn = func(ctx context.Context, command, cwd string, timeout time.Duration) VerificationResult {
				return runVerifyWithBash(ctx, bash, command, cwd, timeout, nowFn)
			}
		}
		pollStep := opts.PollStep
		if pollStep <= 0 {
			pollStep = 500 * time.Millisecond
		}

		c := &controller{
			api:      api,
			cfg:      cfg,
			now:      nowFn,
			verify:   verifyFn,
			pollStep: pollStep,
			state:    NewIdleState(cfg),
		}
		c.registerHooks()
		c.registerCommand()
		c.registerTools()
		return nil
	}
}

func defaultBash(cwd string) (engine.AgentTool, error) {
	return tools.NewBashTool(cwd, nil), nil
}

// RunVerification executes a verification command through Orb's default bash tool
// (toolenv allowlist, proctree isolation, bounded output).
func RunVerification(ctx context.Context, command, cwd string, timeout time.Duration) VerificationResult {
	return runVerifyWithBash(ctx, defaultBash, command, cwd, timeout, time.Now)
}

func runVerifyWithBash(ctx context.Context, bash Bash, command, cwd string, timeout time.Duration, now func() time.Time) VerificationResult {
	checkedAt := now().UnixMilli()
	if timeout <= 0 {
		timeout = DefaultVerifyTimeoutSecs * time.Second
	}
	if cwd == "" {
		cwd = "."
	}
	tool, err := bash(cwd)
	if err != nil {
		return VerificationResult{ExitCode: -1, Error: err.Error(), CheckedAt: checkedAt}
	}
	res, err := tool.Execute(ctx, "persistent-verify", map[string]any{
		"command": command,
		"timeout": timeout.Seconds(),
	}, nil)
	if err != nil {
		msg := strings.TrimSpace(err.Error())
		return VerificationResult{
			ExitCode:  -1,
			TimedOut:  strings.Contains(msg, "Command timed out"),
			Error:     msg,
			CheckedAt: checkedAt,
		}
	}
	var out strings.Builder
	for _, blk := range res.Content {
		if tc, ok := blk.(*ai.TextContent); ok {
			out.WriteString(tc.Text)
		}
	}
	exitCode := 0
	if res.IsError {
		exitCode = 1
	}
	if structured, ok := res.StructuredContent.(map[string]any); ok {
		switch v := structured["exit_code"].(type) {
		case int:
			exitCode = v
		case float64:
			exitCode = int(v)
		}
	}
	return VerificationResult{
		Passed:    !res.IsError && exitCode == 0,
		ExitCode:  exitCode,
		Output:    truncate(out.String(), verifyOutputLimitBytes),
		CheckedAt: checkedAt,
	}
}

type controller struct {
	api      extensions.API
	cfg      Config
	now      func() time.Time
	verify   func(ctx context.Context, command, cwd string, timeout time.Duration) VerificationResult
	pollStep time.Duration

	mu               sync.Mutex
	state            RunState
	runGen           uint64 // incremented on every lifecycle transition
	roundGen         uint64 // runGen active when the current in-flight round began
	inFlight         bool
	humanTurn        bool          // true only on a direct human prompt (never on <persistent_round>)
	finishedInRound  bool          // true only when persistent_finish marked StatusDone during the current round
	pendingRound     int           // next round deferred from EventAgentEnd to EventAgentSettled (0 = none)
	pendingGen       uint64        // runGen when pendingRound was scheduled
	pendingDirective bool          // directiveMode captured for pendingRound
	waitWake         chan struct{} // closed on lifecycle transitions to wake <persistent_wait>
}

func (c *controller) bumpGenLocked() {
	c.runGen++
	c.humanTurn = false
	c.finishedInRound = false
	if c.waitWake != nil {
		close(c.waitWake)
		c.waitWake = nil
	}
}

func (c *controller) persistLocked(ctx context.Context) {
	snap := c.state
	snap.Version = 1
	_ = c.api.AppendEntry(ctx, StateEntryType, snap)
}

func (c *controller) updateUILocked(ctx extensions.Context) {
	if ctx == nil || ctx.UI() == nil {
		return
	}
	line := c.state.FormatStatusLine(c.now())
	if line == "" {
		ctx.UI().SetWidget(widgetKey, nil, nil)
		ctx.UI().SetStatus(widgetKey, nil)
		return
	}
	ctx.UI().SetWidget(widgetKey, &extensions.Widget{Lines: []string{line}}, nil)
	ctx.UI().SetStatus(widgetKey, &line)
}

func (c *controller) isDirectiveModel(ctx extensions.Context) bool {
	if ctx == nil {
		return false
	}
	m := ctx.Model()
	return m != nil && m.Provider == "antigravity"
}

func (c *controller) restoreFromBranch(ctx extensions.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bumpGenLocked()
	c.pendingRound = 0
	c.humanTurn = false
	mgr := ctx.SessionManager()
	var wasActive bool
	c.state, wasActive = restoreBranchState(mgr, c.cfg)
	if wasActive {
		// Persist the restarted->paused transition so the session history reflects the paused state.
		c.persistLocked(context.Background())
	}
	c.updateUILocked(ctx)
}

func restoreBranchState(manager extensions.ReadonlySessionManager, cfg Config) (RunState, bool) {
	if manager == nil {
		return NewIdleState(cfg), false
	}
	branch := manager.GetBranch()
	for i := len(branch) - 1; i >= 0; i-- {
		entry := branch[i]
		if entry.Type == "custom" && entry.CustomType == StateEntryType && len(entry.Data) > 0 {
			var raw struct {
				Status Status `json:"status"`
			}
			_ = json.Unmarshal(entry.Data, &raw)
			return RestoreState(entry.Data, cfg), raw.Status == StatusActive
		}
	}
	return NewIdleState(cfg), false
}

func stateFromBranch(manager extensions.ReadonlySessionManager, cfg Config) RunState {
	st, _ := restoreBranchState(manager, cfg)
	return st
}

func (c *controller) startLocked(ctx context.Context, extCtx extensions.Context, args StartArgs) (string, error) {
	if strings.TrimSpace(args.Objective) == "" {
		return "", errors.New("persistent: objective is required")
	}
	if c.state.Status == StatusActive {
		return "", errors.New("persistent: a run is already active; stop or pause it first")
	}
	if c.inFlight {
		return "", errors.New("persistent: wait for the current round to finish before starting a new objective")
	}
	verifyCmd, verifyCwd := c.state.VerifyCommand, c.state.VerifyCwd
	if args.VerifyCmd != "" {
		verifyCmd, verifyCwd = args.VerifyCmd, extCtx.CWD()
	}
	next := NewIdleState(c.cfg)
	next.Objective = strings.TrimSpace(args.Objective)
	next.Status = StatusActive
	next.Rounds = 1
	next.StartedAt = c.now().UnixMilli()
	if args.MaxRounds > 0 {
		next.MaxRounds = args.MaxRounds
	}
	if args.MaxMinutes > 0 {
		next.MaxMinutes = args.MaxMinutes
	}
	next.VerifyCommand, next.VerifyCwd = verifyCmd, verifyCwd
	c.bumpGenLocked()
	c.state = next
	c.persistLocked(ctx)
	c.updateUILocked(extCtx)
	return c.state.RenderStatusJSON(c.now()), nil
}

func (c *controller) finishLocked(ctx context.Context, extCtx extensions.Context, summary string) (passed bool, jsonOut string, err error) {
	if c.state.Status != StatusActive && c.state.Status != StatusPaused {
		return false, "", errors.New("persistent_finish: no active persistent run")
	}
	if c.inFlight && c.roundGen != c.runGen {
		return false, "", errors.New("persistent_finish: run changed since this round started")
	}
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return false, "", errors.New("persistent_finish: summary of work and verification is required")
	}
	if c.state.VerifyCommand != "" {
		rem := c.state.RemainingTime(c.now())
		if c.state.StartedAt > 0 && c.state.MaxMinutes > 0 && rem <= 0 {
			c.bumpGenLocked()
			c.state.Status = StatusPaused
			c.state.Reason = "time-limit"
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			return false, "", errors.New("persistent_finish: wall-clock budget exhausted (time-limit)")
		}
		timeout := time.Duration(c.cfg.VerifyTimeoutSeconds) * time.Second
		if rem > 0 && rem < timeout {
			timeout = rem
		}
		cmd, cwd, gen := c.state.VerifyCommand, c.state.VerifyCwd, c.runGen
		if cwd == "" && extCtx != nil {
			cwd = extCtx.CWD()
		}
		// Release lock while running external verification command; re-check runGen on return.
		c.mu.Unlock()
		res := c.verify(ctx, cmd, cwd, timeout)
		c.mu.Lock()
		if c.runGen != gen || (c.state.Status != StatusActive && c.state.Status != StatusPaused) {
			return false, "", errors.New("persistent_finish: run changed while verification was executing")
		}
		c.state.LastVerification = &res
		if !res.Passed {
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			return false, c.state.RenderStatusJSON(c.now()), nil
		}
	}
	c.bumpGenLocked()
	c.finishedInRound = c.inFlight
	c.state.Status = StatusDone
	c.state.Summary = summary
	c.state.Reason = ""
	c.persistLocked(ctx)
	c.updateUILocked(extCtx)
	return true, c.state.RenderStatusJSON(c.now()), nil
}

func (c *controller) interruptibleWait(ctx context.Context, extCtx extensions.Context, seconds int, gen uint64) string {
	if seconds < 1 {
		seconds = 1
	}
	c.mu.Lock()
	if c.runGen != gen || c.state.Status != StatusActive {
		c.mu.Unlock()
		return "stopped"
	}
	rem := c.state.RemainingTime(c.now())
	if c.waitWake == nil {
		c.waitWake = make(chan struct{})
	}
	wake := c.waitWake
	c.mu.Unlock()
	if rem <= 0 {
		return "time-limit"
	}
	target := min(time.Duration(seconds)*time.Second, rem)
	timer := time.NewTimer(target)
	defer timer.Stop()
	ticker := time.NewTicker(c.pollStep)
	defer ticker.Stop()

	for {
		if ctx.Err() != nil {
			return "cancelled"
		}
		select {
		case <-wake:
			return "stopped"
		default:
		}
		if extCtx != nil && extCtx.HasPendingMessages() {
			return "user-input"
		}
		select {
		case <-ctx.Done():
			return "cancelled"
		case <-wake:
			return "stopped"
		case <-timer.C:
			return "timer"
		case <-ticker.C:
		}
	}
}

func userMessageInput(msg engine.AgentMessage) (text string, isUser bool) {
	var content ai.UserContent
	switch m := msg.(type) {
	case ai.UserMessage:
		content = m.Content
	case *ai.UserMessage:
		if m == nil {
			return "", false
		}
		content = m.Content
	default:
		return "", false
	}
	if content.Text != nil {
		return *content.Text, true
	}
	var b strings.Builder
	for _, blk := range content.Blocks {
		if v, ok := blk.(*ai.TextContent); ok && v != nil {
			b.WriteString(v.Text)
		}
	}
	return b.String(), true
}

func (c *controller) registerHooks() {
	restore := func(_ context.Context, _ extensions.Event, ctx extensions.Context) (any, error) {
		c.restoreFromBranch(ctx)
		return nil, nil
	}
	c.api.On(extensions.EventSessionStart, restore)
	c.api.On(extensions.EventSessionTree, restore)

	c.api.On(extensions.EventAgentStart, func(_ context.Context, _ extensions.Event, _ extensions.Context) (any, error) {
		c.mu.Lock()
		c.inFlight = true
		c.finishedInRound = false
		c.roundGen = c.runGen
		c.pendingRound = 0
		c.mu.Unlock()
		return nil, nil
	})

	// If the model invokes another mutating tool after persistent_finish already marked StatusDone
	// in the same turn, reopen StatusActive so post-finish mutations never escape verification.
	c.api.On(extensions.EventToolExecutionStart, func(ctx context.Context, raw extensions.Event, extCtx extensions.Context) (any, error) {
		ev, ok := raw.(extensions.ToolExecutionStartEvent)
		if !ok || ev.ToolName == "persistent_finish" || ev.ToolName == "persistent_stop" || ev.ToolName == "persistent_status" {
			return nil, nil
		}
		c.mu.Lock()
		if c.inFlight && c.finishedInRound && c.state.Status == StatusDone {
			c.state.Status = StatusActive
			c.state.Summary = ""
			c.bumpGenLocked()
			c.roundGen = c.runGen
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
		}
		c.mu.Unlock()
		return nil, nil
	})

	// Queued steering/follow-up user messages inside an already-running loop bypass
	// EventBeforeAgentStart; update humanTurn when they start their turn.
	c.api.On(extensions.EventMessageStart, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
		ev, ok := raw.(extensions.MessageStartEvent)
		if !ok {
			return nil, nil
		}
		text, isUser := userMessageInput(ev.Message)
		if !isUser {
			return nil, nil
		}
		c.mu.Lock()
		c.humanTurn = !strings.HasPrefix(strings.TrimSpace(text), "<persistent_round>")
		c.mu.Unlock()
		return nil, nil
	})

	c.api.On(extensions.EventBeforeAgentStart, func(_ context.Context, raw extensions.Event, extCtx extensions.Context) (any, error) {
		ev, ok := raw.(extensions.BeforeAgentStartEvent)
		if !ok {
			return nil, nil
		}
		isInternalRound := strings.HasPrefix(strings.TrimSpace(ev.Prompt), "<persistent_round>")
		c.mu.Lock()
		c.humanTurn = ev.MessageType == "user" && !isInternalRound
		active, st := c.state.Status == StatusActive, c.state
		c.mu.Unlock()
		if !active || isInternalRound || c.isDirectiveModel(extCtx) {
			return nil, nil
		}
		return extensions.BeforeAgentStartResult{
			Message: &extensions.CustomMessage{
				CustomType: "persistent:mode",
				Content:    st.RenderModeGuidance(c.now()),
				Display:    false,
			},
		}, nil
	})

	c.api.On(extensions.EventAgentEnd, func(ctx context.Context, raw extensions.Event, extCtx extensions.Context) (any, error) {
		ev, _ := raw.(extensions.AgentEndEvent)
		c.mu.Lock()
		c.inFlight = false
		c.finishedInRound = false
		if c.state.Status != StatusActive {
			c.mu.Unlock()
			return nil, nil
		}

		var lastAssistant *ai.AssistantMessage
		for i := len(ev.Messages) - 1; i >= 0; i-- {
			switch m := ev.Messages[i].(type) {
			case *ai.AssistantMessage:
				lastAssistant = m
			case ai.AssistantMessage:
				cp := m
				lastAssistant = &cp
			}
			if lastAssistant != nil {
				break
			}
		}

		pauseAndReturn := func(reason string) {
			c.bumpGenLocked()
			c.state.Status = StatusPaused
			c.state.Reason = reason
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			c.mu.Unlock()
		}

		if ctx.Err() != nil || (lastAssistant != nil && lastAssistant.StopReason == ai.StopReasonAborted) {
			pauseAndReturn("cancelled")
			return nil, nil
		}
		if lastAssistant != nil && lastAssistant.StopReason == ai.StopReasonLength {
			pauseAndReturn("max-tokens")
			return nil, nil
		}
		if lastAssistant != nil && lastAssistant.StopReason == ai.StopReasonError {
			c.state.ConsecutiveErrors++
			if c.state.ConsecutiveErrors >= c.state.MaxConsecutiveErrors {
				pauseAndReturn("error")
				return nil, nil
			}
		} else {
			c.state.ConsecutiveErrors = 0
		}

		// Parse closing XML control tags only for runtimes without Orb custom tools (e.g. Antigravity).
		directiveMode := c.isDirectiveModel(extCtx)
		if directiveMode && lastAssistant != nil {
			if dir, ok := ParseDirective(ai.ContentText(lastAssistant.Content)); ok {
				switch dir.Kind {
				case "finish":
					summary := dir.Body
					if summary == "" {
						summary = "Objective achieved."
					}
					passed, _, err := c.finishLocked(ctx, extCtx, summary)
					if err == nil && passed {
						c.mu.Unlock()
						if extCtx.UI() != nil {
							extCtx.UI().Notify("Persistent mode finished: "+truncate(summary, 120), extensions.NotifyInfo)
						}
						return nil, nil
					}
					if err != nil {
						c.mu.Unlock()
						return nil, nil
					}
					// Verification failed: fall through to queue next round with failure output.
				case "stop":
					c.bumpGenLocked()
					c.state.Status = StatusStopped
					c.state.Reason = dir.Body
					c.persistLocked(ctx)
					c.updateUILocked(extCtx)
					c.mu.Unlock()
					return nil, nil
				case "pause":
					pauseAndReturn(dir.Body)
					return nil, nil
				case "wait":
					secs := dir.Seconds
					if secs <= 0 {
						secs = 30
					}
					gen := c.runGen
					c.mu.Unlock()
					woke := c.interruptibleWait(ctx, extCtx, secs, gen)
					c.mu.Lock()
					if c.runGen != gen || c.state.Status != StatusActive {
						c.mu.Unlock()
						return nil, nil
					}
					if woke == "cancelled" {
						pauseAndReturn("cancelled")
						return nil, nil
					}
					// For "user-input", fall through and defer to EventAgentSettled: runnable queued
					// input runs before settled (clearing pendingRound in EventAgentStart), whereas a
					// passive deliverAs:"nextTurn" message settles cleanly into the next round.
				}
			}
		}

		nextRound := c.state.Rounds + 1
		if stopReason := c.state.NextRoundDecision(nextRound, c.now()); stopReason != "" {
			pauseAndReturn(stopReason)
			if extCtx.UI() != nil {
				extCtx.UI().Notify("Persistent mode paused ("+stopReason+")", extensions.NotifyWarning)
			}
			return nil, nil
		}

		// Defer round dispatch to EventAgentSettled so stop/pause/disarm arriving before the
		// run settles cancels the next round without leaving a stale message in followUpQueue,
		// and runnable queued input preempts before EventAgentSettled fires (without letting
		// passive deliverAs:"nextTurn" messages stall the loop).
		c.pendingRound = nextRound
		c.pendingGen = c.runGen
		c.pendingDirective = directiveMode
		c.mu.Unlock()
		return nil, nil
	})

	c.api.On(extensions.EventAgentSettled, func(ctx context.Context, raw extensions.Event, extCtx extensions.Context) (any, error) {
		ev, _ := raw.(extensions.AgentSettledEvent)
		c.mu.Lock()
		c.humanTurn = false
		nextRound := c.pendingRound
		gen := c.pendingGen
		directiveMode := c.pendingDirective
		c.pendingRound = 0
		if ev.Aborted && c.state.Status == StatusActive {
			c.bumpGenLocked()
			c.state.Status = StatusPaused
			c.state.Reason = "cancelled"
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			c.mu.Unlock()
			return nil, nil
		}
		if nextRound == 0 || ev.Aborted || c.state.Status != StatusActive || gen != c.runGen {
			c.mu.Unlock()
			return nil, nil
		}
		if stopReason := c.state.NextRoundDecision(nextRound, c.now()); stopReason != "" {
			c.bumpGenLocked()
			c.state.Status = StatusPaused
			c.state.Reason = stopReason
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			c.mu.Unlock()
			if extCtx.UI() != nil {
				extCtx.UI().Notify("Persistent mode paused ("+stopReason+")", extensions.NotifyWarning)
			}
			return nil, nil
		}
		c.state.Rounds = nextRound
		c.persistLocked(ctx)
		c.updateUILocked(extCtx)
		prompt := c.state.RenderRoundPrompt(nextRound, c.now(), directiveMode)
		c.mu.Unlock()

		_ = c.api.SendUserMessage(ctx, ai.NewUserText(prompt), nil)
		return nil, nil
	})
}

func (c *controller) registerCommand() {
	subs := []extensions.AutocompleteItem{
		{Value: "start ", Label: "start", Description: "Start persistent mode: /persistent start [--rounds N] [--minutes M] [--verify \"cmd\"] <objective>"},
		{Value: "status", Label: "status", Description: "Show persistent run status and remaining budget"},
		{Value: "pause", Label: "pause", Description: "Pause automatic rounds"},
		{Value: "resume", Label: "resume", Description: "Resume a paused run and trigger the next round"},
		{Value: "stop", Label: "stop", Description: "Stop the current persistent run"},
		{Value: "verify ", Label: "verify", Description: "Set or clear the operator-only verification command"},
	}
	c.api.RegisterCommand("persistent", extensions.Command{
		Description: "Control autonomous multi-round persistent mode (start|status|pause|resume|stop|verify)",
		GetArgumentCompletions: func(_ context.Context, prefix string) ([]extensions.AutocompleteItem, error) {
			p := strings.ToLower(strings.TrimSpace(prefix))
			var matches []extensions.AutocompleteItem
			for _, item := range subs {
				if p == "" || strings.HasPrefix(item.Label, p) {
					matches = append(matches, item)
				}
			}
			return matches, nil
		},
		Handler: func(ctx context.Context, rawArgs string, command extensions.CommandContext) error {
			sub, rest, _ := strings.Cut(strings.TrimSpace(rawArgs), " ")
			sub = strings.ToLower(strings.TrimSpace(sub))
			rest = strings.TrimSpace(rest)

			switch sub {
			case "", "status":
				c.mu.Lock()
				out := c.state.RenderStatusJSON(c.now())
				c.mu.Unlock()
				command.UI().Notify(out, extensions.NotifyInfo)
				return nil

			case "start":
				parsed, err := ParseStartArgs(rest)
				if err != nil {
					command.UI().Notify("persistent start: "+err.Error(), extensions.NotifyError)
					return nil
				}
				if parsed.Objective == "" {
					command.UI().Notify("Usage: /persistent start [--rounds N] [--minutes M] [--verify \"cmd\"] <objective>", extensions.NotifyInfo)
					return nil
				}
				c.mu.Lock()
				if _, err = c.startLocked(ctx, command, parsed); err != nil {
					c.mu.Unlock()
					command.UI().Notify(err.Error(), extensions.NotifyError)
					return nil
				}
				prompt := c.state.RenderRoundPrompt(1, c.now(), c.isDirectiveModel(command))
				c.mu.Unlock()
				command.UI().Notify("Persistent mode started: "+truncate(parsed.Objective, 80), extensions.NotifyInfo)
				return c.api.SendUserMessage(ctx, ai.NewUserText(prompt), &extensions.SendUserMessageOptions{
					DeliverAs: extensions.DeliverFollowUp,
				})

			case "pause":
				c.mu.Lock()
				if c.state.Status != StatusActive {
					c.mu.Unlock()
					command.UI().Notify("No active persistent run to pause.", extensions.NotifyInfo)
					return nil
				}
				c.pendingRound = 0
				c.bumpGenLocked()
				c.state.Status = StatusPaused
				c.state.Reason = rest
				if c.state.Reason == "" {
					c.state.Reason = "user-paused"
				}
				c.persistLocked(ctx)
				c.updateUILocked(command)
				c.mu.Unlock()
				command.UI().Notify("Persistent mode paused.", extensions.NotifyInfo)
				return nil

			case "resume":
				c.mu.Lock()
				if c.state.Status != StatusPaused {
					c.mu.Unlock()
					command.UI().Notify("No paused persistent run to resume.", extensions.NotifyInfo)
					return nil
				}
				if c.inFlight {
					c.mu.Unlock()
					command.UI().Notify("Wait for the current round to finish before resuming.", extensions.NotifyWarning)
					return nil
				}
				c.bumpGenLocked()
				c.state.Status = StatusActive
				c.state.Reason = ""
				c.state.ConsecutiveErrors = 0
				nextRound := c.state.Rounds + 1
				if stopReason := c.state.NextRoundDecision(nextRound, c.now()); stopReason != "" {
					c.state.Status = StatusPaused
					c.state.Reason = stopReason
					c.persistLocked(ctx)
					c.updateUILocked(command)
					c.mu.Unlock()
					command.UI().Notify("Cannot resume: "+stopReason, extensions.NotifyWarning)
					return nil
				}
				c.state.Rounds = nextRound
				c.persistLocked(ctx)
				c.updateUILocked(command)
				prompt := c.state.RenderRoundPrompt(nextRound, c.now(), c.isDirectiveModel(command))
				c.mu.Unlock()
				command.UI().Notify(fmt.Sprintf("Persistent mode resumed (round %d/%d).", nextRound, c.state.MaxRounds), extensions.NotifyInfo)
				return c.api.SendUserMessage(ctx, ai.NewUserText(prompt), &extensions.SendUserMessageOptions{
					DeliverAs: extensions.DeliverFollowUp,
				})

			case "stop":
				c.mu.Lock()
				if c.state.Status == StatusIdle {
					c.mu.Unlock()
					command.UI().Notify("No persistent run is active.", extensions.NotifyInfo)
					return nil
				}
				c.pendingRound = 0
				c.bumpGenLocked()
				c.state.Status = StatusStopped
				c.state.Reason = rest
				if c.state.Reason == "" {
					c.state.Reason = "user-stopped"
				}
				c.persistLocked(ctx)
				c.updateUILocked(command)
				c.mu.Unlock()
				command.UI().Notify("Persistent mode stopped.", extensions.NotifyInfo)
				return nil

			case "verify":
				c.mu.Lock()
				if c.state.Status == StatusActive {
					c.mu.Unlock()
					command.UI().Notify("Pause the active persistent run before changing the verification gate.", extensions.NotifyWarning)
					return nil
				}
				if rest == "" {
					cur := c.state.VerifyCommand
					c.mu.Unlock()
					if cur == "" {
						command.UI().Notify("No verification gate set. Usage: /persistent verify <command> | /persistent verify off", extensions.NotifyInfo)
					} else {
						command.UI().Notify("Verification gate: "+cur, extensions.NotifyInfo)
					}
					return nil
				}
				if strings.EqualFold(rest, "clear") || strings.EqualFold(rest, "off") {
					c.bumpGenLocked()
					c.state.VerifyCommand = ""
					c.state.VerifyCwd = ""
					c.state.LastVerification = nil
					c.persistLocked(ctx)
					c.updateUILocked(command)
					c.mu.Unlock()
					command.UI().Notify("Verification gate cleared.", extensions.NotifyInfo)
					return nil
				}
				c.bumpGenLocked()
				c.state.VerifyCommand = rest
				c.state.VerifyCwd = command.CWD()
				c.state.LastVerification = nil
				c.persistLocked(ctx)
				c.updateUILocked(command)
				c.mu.Unlock()
				command.UI().Notify("Verification gate set: "+rest, extensions.NotifyInfo)
				return nil

			default:
				command.UI().Notify("Usage: /persistent <start|status|pause|resume|stop|verify>", extensions.NotifyInfo)
				return nil
			}
		},
	})
}

var (
	startSchema  = ai.JSONSchema(`{"type":"object","required":["objective"],"properties":{"objective":{"type":"string","description":"Concrete objective to keep working toward across autonomous rounds."},"max_rounds":{"type":"integer","minimum":1,"description":"Optional round cap (clamped to plugin defaultMaxRounds)."},"max_minutes":{"type":"integer","minimum":1,"description":"Optional wall-clock budget in minutes (clamped to plugin defaultMaxMinutes)."}}}`)
	statusSchema = ai.JSONSchema(`{"type":"object","properties":{}}`)
	waitSchema   = ai.JSONSchema(`{"type":"object","required":["seconds","reason"],"properties":{"seconds":{"type":"integer","minimum":1,"description":"Seconds to wait before checking the external job again."},"reason":{"type":"string","description":"What external job or event you are waiting on."}}}`)
	pauseSchema  = ai.JSONSchema(`{"type":"object","required":["reason"],"properties":{"reason":{"type":"string","description":"Reason automatic rounds are being paused."}}}`)
	resumeSchema = ai.JSONSchema(`{"type":"object","properties":{}}`)
	finishSchema = ai.JSONSchema(`{"type":"object","required":["summary"],"properties":{"summary":{"type":"string","description":"Short summary of what was done and how it was verified."}}}`)
	stopSchema   = ai.JSONSchema(`{"type":"object","required":["reason"],"properties":{"reason":{"type":"string","description":"Reason the run is stopping and what decision is needed from the user."}}}`)
)

func (c *controller) registerTools() {
	c.api.RegisterTool(extensions.ToolDefinition{
		Name:          "persistent_start",
		Label:         "Persistent Start",
		Description:   "Open an autonomous multi-round persistent run on a direct human turn when the user asks to keep working until an objective is achieved.",
		Parameters:    startSchema,
		ExecutionMode: engine.ToolExecutionSequential,
		Execute: func(ctx context.Context, _ string, raw any, _ engine.AgentToolUpdateCallback, extCtx extensions.Context) (engine.AgentToolResult, error) {
			var in struct {
				Objective  string `json:"objective"`
				MaxRounds  int    `json:"max_rounds"`
				MaxMinutes int    `json:"max_minutes"`
			}
			if err := toolutil.Decode(raw, &in); err != nil {
				return engine.AgentToolResult{}, err
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			if !c.humanTurn {
				return engine.AgentToolResult{}, errors.New("persistent_start: can only be called on a direct human turn")
			}
			if c.state.Status == StatusActive {
				return engine.AgentToolResult{}, errors.New("persistent_start: a run is already active; stop or pause it first")
			}
			objective := strings.TrimSpace(in.Objective)
			if objective == "" {
				return engine.AgentToolResult{}, errors.New("persistent_start: objective is required")
			}
			clamped := false
			maxRounds := c.cfg.DefaultMaxRounds
			if in.MaxRounds > 0 {
				if in.MaxRounds > c.cfg.DefaultMaxRounds {
					clamped = true
				} else {
					maxRounds = in.MaxRounds
				}
			}
			maxMinutes := c.cfg.DefaultMaxMinutes
			if in.MaxMinutes > 0 {
				if in.MaxMinutes > c.cfg.DefaultMaxMinutes {
					clamped = true
				} else {
					maxMinutes = in.MaxMinutes
				}
			}
			verifyCmd, verifyCwd := c.state.VerifyCommand, c.state.VerifyCwd
			next := NewIdleState(c.cfg)
			next.Objective = objective
			next.Status = StatusActive
			next.Rounds = 1
			next.MaxRounds = maxRounds
			next.MaxMinutes = maxMinutes
			next.StartedAt = c.now().UnixMilli()
			next.VerifyCommand, next.VerifyCwd = verifyCmd, verifyCwd
			c.bumpGenLocked()
			c.roundGen = c.runGen
			c.state = next
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			if !clamped {
				return toolutil.TextResult(c.state.RenderStatusJSON(c.now())), nil
			}
			var payload map[string]any
			_ = json.Unmarshal([]byte(c.state.RenderStatusJSON(c.now())), &payload)
			payload["budget_clamped"] = true
			out, _ := json.MarshalIndent(payload, "", "  ")
			return toolutil.TextResult(string(out)), nil
		},
	})

	c.api.RegisterTool(extensions.ToolDefinition{
		Name:        "persistent_status",
		Label:       "Persistent Status",
		Description: "Read current persistent run status, round progress, and remaining budget.",
		Parameters:  statusSchema,
		Execute: func(_ context.Context, _ string, _ any, _ engine.AgentToolUpdateCallback, _ extensions.Context) (engine.AgentToolResult, error) {
			c.mu.Lock()
			out := c.state.RenderStatusJSON(c.now())
			c.mu.Unlock()
			return toolutil.TextResult(out), nil
		},
	})

	c.api.RegisterTool(extensions.ToolDefinition{
		Name:          "persistent_wait",
		Label:         "Persistent Wait",
		Description:   "Wait inside the current call for an external job (CI, build, deploy) until the timer expires or new user input arrives.",
		Parameters:    waitSchema,
		ExecutionMode: engine.ToolExecutionSequential,
		Execute: func(ctx context.Context, _ string, raw any, _ engine.AgentToolUpdateCallback, extCtx extensions.Context) (engine.AgentToolResult, error) {
			var in struct {
				Seconds int    `json:"seconds"`
				Reason  string `json:"reason"`
			}
			if err := toolutil.Decode(raw, &in); err != nil {
				return engine.AgentToolResult{}, err
			}
			c.mu.Lock()
			if c.state.Status != StatusActive {
				c.mu.Unlock()
				return engine.AgentToolResult{}, errors.New("persistent_wait: no active persistent run")
			}
			if c.inFlight && c.roundGen != c.runGen {
				c.mu.Unlock()
				return engine.AgentToolResult{}, errors.New("persistent_wait: run changed since this round started")
			}
			gen := c.runGen
			c.mu.Unlock()

			woke := c.interruptibleWait(ctx, extCtx, in.Seconds, gen)

			c.mu.Lock()
			if woke == "time-limit" && c.runGen == gen && c.state.Status == StatusActive {
				c.bumpGenLocked()
				c.state.Status = StatusPaused
				c.state.Reason = "time-limit"
				c.persistLocked(ctx)
				c.updateUILocked(extCtx)
			}
			status := c.state.Status
			remMin := max(0, int(c.state.RemainingTime(c.now()).Minutes()))
			c.mu.Unlock()

			out, _ := json.MarshalIndent(map[string]any{
				"woke":              woke,
				"reason":            strings.TrimSpace(in.Reason),
				"status":            status,
				"remaining_minutes": remMin,
			}, "", "  ")
			return toolutil.TextResult(string(out)), nil
		},
	})

	c.api.RegisterTool(extensions.ToolDefinition{
		Name:          "persistent_pause",
		Label:         "Persistent Pause",
		Description:   "Pause automatic persistent rounds without discarding the objective. The wall clock keeps running.",
		Parameters:    pauseSchema,
		ExecutionMode: engine.ToolExecutionSequential,
		Execute: func(ctx context.Context, _ string, raw any, _ engine.AgentToolUpdateCallback, extCtx extensions.Context) (engine.AgentToolResult, error) {
			var in struct {
				Reason string `json:"reason"`
			}
			if err := toolutil.Decode(raw, &in); err != nil {
				return engine.AgentToolResult{}, err
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.state.Status != StatusActive {
				return engine.AgentToolResult{}, errors.New("persistent_pause: no active persistent run")
			}
			if c.inFlight && c.roundGen != c.runGen {
				return engine.AgentToolResult{}, errors.New("persistent_pause: run changed since this round started")
			}
			c.pendingRound = 0
			c.bumpGenLocked()
			c.state.Status = StatusPaused
			c.state.Reason = strings.TrimSpace(in.Reason)
			if c.state.Reason == "" {
				c.state.Reason = "paused"
			}
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			return toolutil.TextResult(c.state.RenderStatusJSON(c.now())), nil
		},
	})

	c.api.RegisterTool(extensions.ToolDefinition{
		Name:          "persistent_resume",
		Label:         "Persistent Resume",
		Description:   "Resume a paused persistent run on a direct human turn if budget remains.",
		Parameters:    resumeSchema,
		ExecutionMode: engine.ToolExecutionSequential,
		Execute: func(ctx context.Context, _ string, _ any, _ engine.AgentToolUpdateCallback, extCtx extensions.Context) (engine.AgentToolResult, error) {
			c.mu.Lock()
			defer c.mu.Unlock()
			if !c.humanTurn {
				return engine.AgentToolResult{}, errors.New("persistent_resume: can only be called on a direct human turn")
			}
			if c.state.Status != StatusPaused {
				return engine.AgentToolResult{}, errors.New("persistent_resume: no paused persistent run")
			}
			nextRound := c.state.Rounds + 1
			c.state.Status = StatusActive
			c.state.ConsecutiveErrors = 0
			if stopReason := c.state.NextRoundDecision(nextRound, c.now()); stopReason != "" {
				c.state.Status = StatusPaused
				c.state.Reason = stopReason
				c.persistLocked(ctx)
				c.updateUILocked(extCtx)
				return engine.AgentToolResult{}, fmt.Errorf("persistent_resume: cannot resume (%s)", stopReason)
			}
			c.bumpGenLocked()
			c.roundGen = c.runGen
			c.state.Rounds = nextRound
			c.state.Reason = ""
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			return toolutil.TextResult(c.state.RenderStatusJSON(c.now())), nil
		},
	})

	c.api.RegisterTool(extensions.ToolDefinition{
		Name:          "persistent_finish",
		Label:         "Persistent Finish",
		Description:   "Complete the persistent run with verified evidence. Runs the operator verification gate if configured.",
		Parameters:    finishSchema,
		ExecutionMode: engine.ToolExecutionSequential,
		Execute: func(ctx context.Context, _ string, raw any, _ engine.AgentToolUpdateCallback, extCtx extensions.Context) (engine.AgentToolResult, error) {
			var in struct {
				Summary string `json:"summary"`
			}
			if err := toolutil.Decode(raw, &in); err != nil {
				return engine.AgentToolResult{}, err
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			passed, out, err := c.finishLocked(ctx, extCtx, in.Summary)
			if err != nil {
				return engine.AgentToolResult{}, err
			}
			if !passed {
				return engine.AgentToolResult{}, fmt.Errorf("verification gate failed; fix the issue before calling persistent_finish again\n%s", out)
			}
			return toolutil.TextResult(out), nil
		},
	})

	c.api.RegisterTool(extensions.ToolDefinition{
		Name:          "persistent_stop",
		Label:         "Persistent Stop",
		Description:   "Stop the persistent run early and hand control back to the user.",
		Parameters:    stopSchema,
		ExecutionMode: engine.ToolExecutionSequential,
		Execute: func(ctx context.Context, _ string, raw any, _ engine.AgentToolUpdateCallback, extCtx extensions.Context) (engine.AgentToolResult, error) {
			var in struct {
				Reason string `json:"reason"`
			}
			if err := toolutil.Decode(raw, &in); err != nil {
				return engine.AgentToolResult{}, err
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.state.Status == StatusIdle {
				return engine.AgentToolResult{}, errors.New("persistent_stop: no active run")
			}
			if c.inFlight && c.roundGen != c.runGen {
				return engine.AgentToolResult{}, errors.New("persistent_stop: run changed since this round started")
			}
			c.pendingRound = 0
			c.bumpGenLocked()
			c.state.Status = StatusStopped
			c.state.Reason = strings.TrimSpace(in.Reason)
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			return toolutil.TextResult(c.state.RenderStatusJSON(c.now())), nil
		},
	})
}
