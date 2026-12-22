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
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/plugins/internal/toolutil"
)

const widgetKey = "persistent"

// Options allows tests to inject clock, worker runner, and verification runner without real I/O.
type Options struct {
	StreamFn engine.StreamFn
	Settings *config.SettingsManager
	Now      func() time.Time
	Worker   WorkerFunc
	Verify   func(ctx context.Context, command, cwd string, timeout time.Duration) VerificationResult
	PollStep time.Duration
}

// Extension returns the first-party persistent-mode plugin factory.
func Extension(streamFn engine.StreamFn, settings *config.SettingsManager) extensions.Factory {
	return ExtensionWithOptions(Options{StreamFn: streamFn, Settings: settings})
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
			verifyFn = RunVerification
		}
		workerFn := opts.Worker
		if workerFn == nil {
			workerFn = func(ctx context.Context, parent extensions.Context, task TeamTask) (string, error) {
				return runReadOnlySpecialist(ctx, parent, opts.StreamFn, task)
			}
		}
		pollStep := opts.PollStep
		if pollStep <= 0 {
			pollStep = 250 * time.Millisecond
		}

		c := &controller{
			api:      api,
			cfg:      cfg,
			state:    NewIdleState(cfg),
			now:      nowFn,
			worker:   workerFn,
			verify:   verifyFn,
			pollStep: pollStep,
		}
		c.registerHooks()
		c.registerCommand()
		c.registerTools()
		return nil
	}
}

type controller struct {
	api      extensions.API
	cfg      Config
	now      func() time.Time
	worker   WorkerFunc
	verify   func(ctx context.Context, command, cwd string, timeout time.Duration) VerificationResult
	pollStep time.Duration

	mu        sync.Mutex
	state     RunState
	humanTurn bool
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

// IsArmedSetting reports whether settings enable persistent mode and arm it by default for new sessions.
func IsArmedSetting(settings *config.SettingsManager) bool {
	if settings == nil || !settings.GetPlugins()["persistent"] {
		return false
	}
	armed, _ := settings.GetPluginSettings("persistent")["armed"].(bool)
	return armed
}

// IsSelected reports whether the Reasoning picker for this session should highlight "persistent".
func IsSelected(manager extensions.ReadonlySessionManager) bool {
	if manager == nil {
		return false
	}
	branch := manager.GetBranch()
	for i := len(branch) - 1; i >= 0; i-- {
		entry := branch[i]
		if entry.Type != "custom" || entry.CustomType != StateEntryType || len(entry.Data) == 0 {
			continue
		}
		var snap struct {
			Version   int    `json:"version"`
			Status    Status `json:"status"`
			AutoRearm bool   `json:"autoRearm"`
		}
		if json.Unmarshal(entry.Data, &snap) != nil || snap.Version != 1 {
			return false
		}
		return IsSelectedState(RunState{Status: snap.Status, AutoRearm: snap.AutoRearm})
	}
	return false
}

func (c *controller) restoreFromBranch(ctx extensions.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	mgr := ctx.SessionManager()
	hasState, hasMsg := branchPersistentOrMessages(mgr)
	if !hasState && !hasMsg && c.cfg.Armed {
		c.state = NewArmedState(c.cfg)
		c.persistLocked(context.Background())
	} else {
		c.state = stateFromBranch(mgr, c.cfg)
	}
	c.humanTurn = false
	c.updateUILocked(ctx)
}

func branchPersistentOrMessages(manager extensions.ReadonlySessionManager) (hasState, hasMsg bool) {
	if manager == nil {
		return false, false
	}
	for _, entry := range manager.GetBranch() {
		if entry.Type == "custom" && entry.CustomType == StateEntryType && len(entry.Data) > 0 {
			hasState = true
		}
		if entry.Type == "message" {
			hasMsg = true
		}
	}
	return hasState, hasMsg
}

func stateFromBranch(manager extensions.ReadonlySessionManager, cfg Config) RunState {
	if manager == nil {
		return NewIdleState(cfg)
	}
	branch := manager.GetBranch()
	for i := len(branch) - 1; i >= 0; i-- {
		entry := branch[i]
		if entry.Type == "custom" && entry.CustomType == StateEntryType && len(entry.Data) > 0 {
			return RestoreState(entry.Data, cfg)
		}
	}
	return NewIdleState(cfg)
}

func (c *controller) startLocked(ctx context.Context, extCtx extensions.Context, args StartArgs) (string, error) {
	if strings.TrimSpace(args.Objective) == "" {
		return "", errors.New("persistent_start: objective is required")
	}
	if c.state.Status == StatusActive {
		return "", errors.New("persistent_start: a persistent run is already active; stop or pause it first")
	}
	verifyCmd := c.state.VerifyCommand
	verifyCwd := c.state.VerifyCwd
	if args.VerifyCmd != "" {
		verifyCmd = args.VerifyCmd
		verifyCwd = extCtx.CWD()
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
	if args.MaxAgents > 0 {
		next.MaxAgents = args.MaxAgents
	}
	next.VerifyCommand = verifyCmd
	next.VerifyCwd = verifyCwd
	next.AutoRearm = c.state.AutoRearm
	c.state = next
	c.persistLocked(ctx)
	c.updateUILocked(extCtx)
	return c.state.RenderStatusJSON(c.now()), nil
}

func (c *controller) finishLocked(ctx context.Context, extCtx extensions.Context, summary string) (passed bool, jsonOut string, err error) {
	if c.state.Status != StatusActive && c.state.Status != StatusPaused {
		return false, "", errors.New("persistent_finish: no active persistent run")
	}
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return false, "", errors.New("persistent_finish: summary of work and verification is required")
	}
	if c.state.VerifyCommand != "" {
		timeout := time.Duration(c.cfg.VerifyTimeoutSeconds) * time.Second
		if rem := c.state.RemainingTime(c.now()); rem > 0 && rem < timeout {
			timeout = rem
		}
		cmd := c.state.VerifyCommand
		cwd := c.state.VerifyCwd
		if cwd == "" && extCtx != nil {
			cwd = extCtx.CWD()
		}
		// Release lock while running external verification command.
		c.mu.Unlock()
		res := c.verify(ctx, cmd, cwd, timeout)
		c.mu.Lock()
		c.state.LastVerification = &res
		if !res.Passed {
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			return false, c.state.RenderStatusJSON(c.now()), nil
		}
	}
	c.state.Status = StatusDone
	c.state.Summary = summary
	c.state.Reason = ""
	c.persistLocked(ctx)
	c.updateUILocked(extCtx)
	return true, c.state.RenderStatusJSON(c.now()), nil
}

func (c *controller) interruptibleWait(ctx context.Context, extCtx extensions.Context, seconds int) (waited time.Duration, woke string) {
	if seconds < 1 {
		seconds = 1
	}
	c.mu.Lock()
	rem := c.state.RemainingTime(c.now())
	c.mu.Unlock()

	target := time.Duration(seconds) * time.Second
	if rem <= 0 {
		return 0, "time-limit"
	}
	if target > rem {
		target = rem
	}
	start := c.now()
	deadline := start.Add(target)
	ticker := time.NewTicker(c.pollStep)
	defer ticker.Stop()

	for {
		if ctx.Err() != nil {
			return c.now().Sub(start), "cancelled"
		}
		if extCtx != nil && extCtx.HasPendingMessages() {
			return c.now().Sub(start), "user-input"
		}
		if !c.now().Before(deadline) {
			return c.now().Sub(start), "timer"
		}
		select {
		case <-ctx.Done():
			return c.now().Sub(start), "cancelled"
		case <-ticker.C:
		}
	}
}

func (c *controller) registerHooks() {
	restore := func(_ context.Context, _ extensions.Event, ctx extensions.Context) (any, error) {
		c.restoreFromBranch(ctx)
		return nil, nil
	}
	c.api.On(extensions.EventSessionStart, restore)
	c.api.On(extensions.EventSessionTree, restore)

	c.api.On(extensions.EventInput, func(ctx context.Context, raw extensions.Event, extCtx extensions.Context) (any, error) {
		ev, ok := raw.(extensions.InputEvent)
		if !ok {
			return nil, nil
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		c.humanTurn = ev.Source != extensions.InputExtension
		if !c.humanTurn {
			return nil, nil
		}
		trimmed := strings.TrimSpace(ev.Text)
		if trimmed == "" || strings.HasPrefix(trimmed, "/") {
			return nil, nil
		}
		if c.state.Status == StatusArmed || (c.state.AutoRearm && (c.state.Status == StatusDone || c.state.Status == StatusStopped || c.state.Status == StatusPaused)) {
			objective := trimmed
			if (c.state.Status == StatusStopped || c.state.Status == StatusPaused) && c.state.Objective != "" && len(trimmed) < 160 {
				objective = c.state.Objective + " — " + trimmed
			}
			verifyCmd := c.state.VerifyCommand
			verifyCwd := c.state.VerifyCwd
			next := NewIdleState(c.cfg)
			next.Objective = objective
			next.Status = StatusActive
			next.Rounds = 1
			next.StartedAt = c.now().UnixMilli()
			next.VerifyCommand = verifyCmd
			next.VerifyCwd = verifyCwd
			next.AutoRearm = true
			c.state = next
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
		}
		return nil, nil
	})

	c.api.On(extensions.EventBeforeAgentStart, func(_ context.Context, raw extensions.Event, extCtx extensions.Context) (any, error) {
		ev, ok := raw.(extensions.BeforeAgentStartEvent)
		if !ok {
			return nil, nil
		}
		c.mu.Lock()
		active := c.state.Status == StatusActive
		st := c.state
		c.mu.Unlock()
		if !active || c.isDirectiveModel(extCtx) {
			return nil, nil
		}
		note := fmt.Sprintf("\n\n<persistent_mode>\nAutonomous persistent mode is active (round %d/%d, objective: %q). Keep working until the entire objective is achieved and verified, then call persistent_finish with a short summary. If blocked on a user decision, call persistent_stop. Otherwise end your turn normally and the next round will start automatically.\n</persistent_mode>",
			st.Rounds, st.MaxRounds, st.Objective)
		augmented := ev.SystemPrompt + note
		return extensions.BeforeAgentStartResult{SystemPrompt: &augmented}, nil
	})

	c.api.On(extensions.EventAgentEnd, func(ctx context.Context, raw extensions.Event, extCtx extensions.Context) (any, error) {
		ev, _ := raw.(extensions.AgentEndEvent)
		c.mu.Lock()
		if c.state.Status != StatusActive {
			c.mu.Unlock()
			return nil, nil
		}

		// Inspect the latest assistant message from this turn.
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

		if ctx.Err() != nil || (lastAssistant != nil && lastAssistant.StopReason == ai.StopReasonAborted) {
			c.state.Status = StatusPaused
			c.state.Reason = "cancelled"
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			c.mu.Unlock()
			return nil, nil
		}
		if lastAssistant != nil && lastAssistant.StopReason == ai.StopReasonLength {
			c.state.Status = StatusPaused
			c.state.Reason = "max-tokens"
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			c.mu.Unlock()
			return nil, nil
		}
		if lastAssistant != nil && lastAssistant.StopReason == ai.StopReasonError {
			c.state.ConsecutiveErrors++
			if c.state.ConsecutiveErrors >= c.state.MaxConsecutiveErrors {
				c.state.Status = StatusPaused
				c.state.Reason = "error"
				c.persistLocked(ctx)
				c.updateUILocked(extCtx)
				c.mu.Unlock()
				return nil, nil
			}
		} else {
			c.state.ConsecutiveErrors = 0
		}

		// Directive-tag fallback for runtimes like Antigravity (`agy acp`) that do not expose Orb custom tools.
		if lastAssistant != nil {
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
					// Verification failed: fall through to queue next round with failure output!
				case "stop":
					c.state.Status = StatusStopped
					c.state.Reason = dir.Body
					c.persistLocked(ctx)
					c.updateUILocked(extCtx)
					c.mu.Unlock()
					return nil, nil
				case "pause":
					c.state.Status = StatusPaused
					c.state.Reason = dir.Body
					c.persistLocked(ctx)
					c.updateUILocked(extCtx)
					c.mu.Unlock()
					return nil, nil
				case "wait":
					secs := dir.Seconds
					if secs <= 0 {
						secs = 30
					}
					c.mu.Unlock()
					_, woke := c.interruptibleWait(ctx, extCtx, secs)
					c.mu.Lock()
					if woke == "cancelled" {
						c.state.Status = StatusPaused
						c.state.Reason = "cancelled"
						c.persistLocked(ctx)
						c.updateUILocked(extCtx)
						c.mu.Unlock()
						return nil, nil
					}
					if woke == "user-input" {
						c.mu.Unlock()
						return nil, nil
					}
				}
			}
		}

		// Yield immediately if the user already queued a follow-up/steering message.
		if extCtx.HasPendingMessages() {
			c.mu.Unlock()
			return nil, nil
		}

		nextRound := c.state.Rounds + 1
		if stopReason := c.state.NextRoundDecision(nextRound, c.now()); stopReason != "" {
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
		prompt := c.state.RenderRoundPrompt(nextRound, c.now(), c.isDirectiveModel(extCtx))
		c.mu.Unlock()

		_ = c.api.SendUserMessage(ctx, ai.NewUserText(prompt), &extensions.SendUserMessageOptions{
			DeliverAs: extensions.DeliverFollowUp,
		})
		return nil, nil
	})
}

func (c *controller) registerCommand() {
	subs := []extensions.AutocompleteItem{
		{Value: "start ", Label: "start", Description: "Start persistent mode: /persistent start [--rounds N] [--minutes M] [--agents K] [--verify \"cmd\"] <objective>"},
		{Value: "arm", Label: "arm", Description: "Arm persistent mode so your next normal prompt runs autonomously"},
		{Value: "disarm", Label: "disarm", Description: "Disarm persistent mode and return to normal single-turn reasoning"},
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
			trimmed := strings.TrimSpace(rawArgs)
			sub, rest, _ := strings.Cut(trimmed, " ")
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
					command.UI().Notify("Usage: /persistent start [--rounds N] [--minutes M] [--agents K] [--verify \"cmd\"] <objective>", extensions.NotifyInfo)
					return nil
				}
				c.mu.Lock()
				_, err = c.startLocked(ctx, command, parsed)
				if err != nil {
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

			case "arm":
				c.mu.Lock()
				c.state.AutoRearm = true
				if c.state.Status != StatusActive {
					verifyCmd := c.state.VerifyCommand
					verifyCwd := c.state.VerifyCwd
					c.state = NewArmedState(c.cfg)
					c.state.VerifyCommand = verifyCmd
					c.state.VerifyCwd = verifyCwd
				}
				c.persistLocked(ctx)
				c.updateUILocked(command)
				c.mu.Unlock()
				return nil

			case "disarm":
				c.mu.Lock()
				changed := c.state.AutoRearm || c.state.Status == StatusArmed || c.state.Status == StatusActive
				c.state.AutoRearm = false
				switch c.state.Status {
				case StatusArmed:
					c.state.Status = StatusIdle
					c.state.Reason = ""
				case StatusActive:
					c.state.Status = StatusPaused
					c.state.Reason = "reasoning-changed"
				}
				if changed {
					c.persistLocked(ctx)
					c.updateUILocked(command)
				}
				c.mu.Unlock()
				return nil

			case "pause":
				c.mu.Lock()
				if c.state.Status != StatusActive {
					c.mu.Unlock()
					command.UI().Notify("No active persistent run to pause.", extensions.NotifyInfo)
					return nil
				}
				c.state.Status = StatusPaused
				c.state.AutoRearm = false
				if rest != "" {
					c.state.Reason = rest
				} else {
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
				c.state.Status = StatusStopped
				c.state.AutoRearm = false
				if rest != "" {
					c.state.Reason = rest
				} else {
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
						command.UI().Notify("No verification gate set. Usage: /persistent verify <command> | /persistent verify clear", extensions.NotifyInfo)
					} else {
						command.UI().Notify("Verification gate: "+cur, extensions.NotifyInfo)
					}
					return nil
				}
				if strings.EqualFold(rest, "clear") || strings.EqualFold(rest, "off") {
					c.state.VerifyCommand = ""
					c.state.VerifyCwd = ""
					c.state.LastVerification = nil
					c.persistLocked(ctx)
					c.updateUILocked(command)
					c.mu.Unlock()
					command.UI().Notify("Verification gate cleared.", extensions.NotifyInfo)
					return nil
				}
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
	startSchema = ai.JSONSchema(`{"type":"object","required":["objective"],"properties":{"objective":{"type":"string","description":"Concrete objective to achieve across autonomous rounds."},"max_rounds":{"type":"integer","description":"Optional maximum rounds (default 50)."},"max_minutes":{"type":"integer","description":"Optional wall-clock budget in minutes (default 120)."},"max_agents":{"type":"integer","description":"Optional total read-only specialist attempts across persistent_team calls (omit for solo mode)."}}}`)
	teamSchema  = ai.JSONSchema(`{"type":"object","required":["tasks"],"properties":{"tasks":{"type":"array","description":"Read-only specialist assignments to run in parallel.","items":{"type":"object","required":["role","task"],"properties":{"role":{"type":"string","description":"Short role label (e.g. reviewer, explorer)."},"task":{"type":"string","description":"Self-contained read-only task for this specialist."}}}}}}`)
	waitSchema  = ai.JSONSchema(`{"type":"object","required":["seconds","reason"],"properties":{"seconds":{"type":"integer","description":"Seconds to wait before waking (capped by remaining budget)."},"reason":{"type":"string","description":"Why the agent is waiting (e.g. CI build running)."}}}`)
	pauseSchema = ai.JSONSchema(`{"type":"object","properties":{"reason":{"type":"string","description":"Reason for pausing."}}}`)
	emptySchema = ai.JSONSchema(`{"type":"object","properties":{}}`)
	finishSchema = ai.JSONSchema(`{"type":"object","required":["summary"],"properties":{"summary":{"type":"string","description":"Short summary of what was done and how it was verified."}}}`)
	stopSchema  = ai.JSONSchema(`{"type":"object","required":["reason"],"properties":{"reason":{"type":"string","description":"Reason the run is stopping and what decision is needed from the user."}}}`)
)

func (c *controller) registerTools() {
	c.api.RegisterTool(extensions.ToolDefinition{
		Name:        "persistent_start",
		Label:       "Persistent Start",
		Description: "Open an autonomous multi-round persistent run on a direct human turn.",
		Parameters:  startSchema,
		Execute: func(ctx context.Context, _ string, raw any, _ engine.AgentToolUpdateCallback, extCtx extensions.Context) (engine.AgentToolResult, error) {
			var in struct {
				Objective  string `json:"objective"`
				MaxRounds  int    `json:"max_rounds"`
				MaxMinutes int    `json:"max_minutes"`
				MaxAgents  int    `json:"max_agents"`
			}
			if err := toolutil.Decode(raw, &in); err != nil {
				return engine.AgentToolResult{}, err
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			if !c.humanTurn {
				return engine.AgentToolResult{}, errors.New("persistent_start can only be called on a direct human turn")
			}
			out, err := c.startLocked(ctx, extCtx, StartArgs{
				Objective:  in.Objective,
				MaxRounds:  in.MaxRounds,
				MaxMinutes: in.MaxMinutes,
				MaxAgents:  in.MaxAgents,
			})
			if err != nil {
				return engine.AgentToolResult{}, err
			}
			return toolutil.TextResult(out), nil
		},
	})

	c.api.RegisterTool(extensions.ToolDefinition{
		Name:        "persistent_team",
		Label:       "Persistent Team",
		Description: "Dispatch parallel fresh-context read-only specialists (read, grep, find, ls) within the run's agent budget.",
		Parameters:  teamSchema,
		Execute: func(ctx context.Context, _ string, raw any, _ engine.AgentToolUpdateCallback, extCtx extensions.Context) (engine.AgentToolResult, error) {
			var in struct {
				Tasks []TeamTask `json:"tasks"`
			}
			if err := toolutil.Decode(raw, &in); err != nil {
				return engine.AgentToolResult{}, err
			}
			if len(in.Tasks) == 0 {
				return engine.AgentToolResult{}, errors.New("persistent_team: tasks must not be empty")
			}
			c.mu.Lock()
			if c.state.Status != StatusActive {
				c.mu.Unlock()
				return engine.AgentToolResult{}, errors.New("persistent_team: requires an active persistent run")
			}
			if c.state.MaxAgents <= 0 {
				c.mu.Unlock()
				return engine.AgentToolResult{}, errors.New("persistent_team: this run was started in solo mode (max_agents=0)")
			}
			remAgents := c.state.MaxAgents - c.state.AgentsUsed
			if len(in.Tasks) > remAgents {
				c.mu.Unlock()
				return engine.AgentToolResult{}, fmt.Errorf("persistent_team: requested %d agents, only %d remaining", len(in.Tasks), remAgents)
			}
			c.state.AgentsUsed += len(in.Tasks)
			parallel := c.state.MaxParallelAgents
			remTime := c.state.RemainingTime(c.now())
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			c.mu.Unlock()

			batchCtx := ctx
			var cancel context.CancelFunc
			if remTime > 0 {
				batchCtx, cancel = context.WithTimeout(ctx, remTime)
				defer cancel()
			}
			reports := runTeamBatch(batchCtx, extCtx, in.Tasks, parallel, c.worker)
			batchRecs := make([]BatchRecord, len(reports))
			needsAttention := false
			for i, r := range reports {
				batchRecs[i] = BatchRecord{Role: r.Role, Status: r.Status, Error: r.Error}
				if r.Status != "ok" {
					needsAttention = true
				}
			}
			c.mu.Lock()
			c.state.LastBatch = batchRecs
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			remaining := max(0, c.state.MaxAgents-c.state.AgentsUsed)
			c.mu.Unlock()

			payload, _ := json.MarshalIndent(map[string]any{
				"needs_attention":  needsAttention,
				"remaining_agents": remaining,
				"reports":          reports,
			}, "", "  ")
			return toolutil.TextResult(string(payload)), nil
		},
	})

	c.api.RegisterTool(extensions.ToolDefinition{
		Name:        "persistent_wait",
		Label:       "Persistent Wait",
		Description: "Pause between checks of an external job without burning model turns; wakes early on user input or abort.",
		Parameters:  waitSchema,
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
				return engine.AgentToolResult{}, errors.New("persistent_wait: requires an active persistent run")
			}
			c.mu.Unlock()
			waited, woke := c.interruptibleWait(ctx, extCtx, in.Seconds)
			payload, _ := json.MarshalIndent(map[string]any{
				"waited_seconds": int(waited.Seconds()),
				"woke_by":        woke,
				"reason":         in.Reason,
			}, "", "  ")
			return toolutil.TextResult(string(payload)), nil
		},
	})

	c.api.RegisterTool(extensions.ToolDefinition{
		Name:        "persistent_pause",
		Label:       "Persistent Pause",
		Description: "Suspend automatic rounds while keeping objective and elapsed timer.",
		Parameters:  pauseSchema,
		Execute: func(ctx context.Context, _ string, raw any, _ engine.AgentToolUpdateCallback, extCtx extensions.Context) (engine.AgentToolResult, error) {
			var in struct {
				Reason string `json:"reason"`
			}
			if raw != nil {
				_ = toolutil.Decode(raw, &in)
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.state.Status != StatusActive {
				return engine.AgentToolResult{}, errors.New("persistent_pause: no active run")
			}
			c.state.Status = StatusPaused
			c.state.Reason = strings.TrimSpace(in.Reason)
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			return toolutil.TextResult(c.state.RenderStatusJSON(c.now())), nil
		},
	})

	c.api.RegisterTool(extensions.ToolDefinition{
		Name:        "persistent_resume",
		Label:       "Persistent Resume",
		Description: "Resume a paused persistent run on a direct human turn.",
		Parameters:  emptySchema,
		Execute: func(ctx context.Context, _ string, _ any, _ engine.AgentToolUpdateCallback, extCtx extensions.Context) (engine.AgentToolResult, error) {
			c.mu.Lock()
			defer c.mu.Unlock()
			if !c.humanTurn {
				return engine.AgentToolResult{}, errors.New("persistent_resume can only be called on a direct human turn")
			}
			if c.state.Status != StatusPaused {
				return engine.AgentToolResult{}, errors.New("persistent_resume: no paused run")
			}
			c.state.Status = StatusActive
			c.state.Reason = ""
			c.state.ConsecutiveErrors = 0
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			return toolutil.TextResult(c.state.RenderStatusJSON(c.now())), nil
		},
	})

	c.api.RegisterTool(extensions.ToolDefinition{
		Name:        "persistent_status",
		Label:       "Persistent Status",
		Description: "Read current persistent run status, round progress, and remaining budget.",
		Parameters:  emptySchema,
		Execute: func(_ context.Context, _ string, _ any, _ engine.AgentToolUpdateCallback, _ extensions.Context) (engine.AgentToolResult, error) {
			c.mu.Lock()
			out := c.state.RenderStatusJSON(c.now())
			c.mu.Unlock()
			return toolutil.TextResult(out), nil
		},
	})

	c.api.RegisterTool(extensions.ToolDefinition{
		Name:        "persistent_finish",
		Label:       "Persistent Finish",
		Description: "Complete the persistent run with verified evidence. Runs the operator verification gate if configured.",
		Parameters:  finishSchema,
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
		Name:        "persistent_stop",
		Label:       "Persistent Stop",
		Description: "Stop the persistent run early and hand control back to the user.",
		Parameters:  stopSchema,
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
			c.state.Status = StatusStopped
			c.state.Reason = strings.TrimSpace(in.Reason)
			c.persistLocked(ctx)
			c.updateUILocked(extCtx)
			return toolutil.TextResult(c.state.RenderStatusJSON(c.now())), nil
		},
	})
}
