package persistent

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	sessionstore "github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/internal/document"
)

func TestFromSettingsAndValidation(t *testing.T) {
	cfg, err := FromSettings(map[string]any{
		"armed":                true,
		"defaultMaxRounds":     float64(20),
		"defaultMaxMinutes":    float64(45),
		"maxConsecutiveErrors": float64(5),
		"verifyTimeoutSeconds": float64(90),
	})
	if err != nil {
		t.Fatalf("FromSettings valid: %v", err)
	}
	if !cfg.Armed || cfg.DefaultMaxRounds != 20 || cfg.DefaultMaxMinutes != 45 || cfg.MaxConsecutiveErrors != 5 || cfg.VerifyTimeoutSeconds != 90 {
		t.Fatalf("unexpected cfg: %+v", cfg)
	}
	if _, err := FromSettings(map[string]any{"defaultMaxRounds": float64(0)}); err == nil {
		t.Fatal("expected error for defaultMaxRounds=0")
	}
	if _, err := FromSettings(map[string]any{"armed": "yes"}); err == nil {
		t.Fatal("expected error for non-boolean armed")
	}
}

func TestRestoreStateForcesRestartedActiveRunsToPaused(t *testing.T) {
	cfg := DefaultConfig()
	active := RunState{
		Version:       1,
		Objective:     "Fix all tests",
		Status:        StatusActive,
		Rounds:        3,
		MaxRounds:     10,
		MaxMinutes:    30,
		VerifyCommand: "go test ./...",
		StartedAt:     time.Now().UnixMilli(),
	}
	raw, _ := json.Marshal(active)
	restored := RestoreState(raw, cfg)
	if restored.Status != StatusPaused {
		t.Fatalf("restored status = %q, want %q", restored.Status, StatusPaused)
	}
	if restored.Reason != "restarted" {
		t.Fatalf("restored reason = %q, want restarted", restored.Reason)
	}
	if restored.VerifyCommand != "go test ./..." || restored.Rounds != 3 {
		t.Fatalf("restored fields lost: %+v", restored)
	}
}

func TestParseStartArgsAndDirectives(t *testing.T) {
	args, err := ParseStartArgs(`--rounds 12 --minutes 40 --verify "go test ./..." Fix flaky integration suite`)
	if err != nil {
		t.Fatalf("ParseStartArgs: %v", err)
	}
	if args.MaxRounds != 12 || args.MaxMinutes != 40 || args.VerifyCmd != "go test ./..." || args.Objective != "Fix flaky integration suite" {
		t.Fatalf("unexpected args: %+v", args)
	}
	escaped, err := ParseStartArgs(`--verify "go test -run \"Foo Bar\"" Fix quoted check`)
	if err != nil {
		t.Fatalf("ParseStartArgs escaped quotes: %v", err)
	}
	if escaped.VerifyCmd != `go test -run "Foo Bar"` || escaped.Objective != "Fix quoted check" {
		t.Fatalf("escaped quotes misparsed: %+v", escaped)
	}
	if _, err := ParseStartArgs(`--verify "unclosed`); err == nil {
		t.Fatal("expected error for unclosed quote")
	}
	prose, err := ParseStartArgs(`--rounds 5 Fix the user's login and don't retry failed payments`)
	if err != nil || prose.MaxRounds != 5 || prose.Objective != "Fix the user's login and don't retry failed payments" {
		t.Fatalf("apostrophe objective misparsed: %+v err=%v", prose, err)
	}

	// Directive inside backtick/tilde fenced code blocks or inline backticks must be ignored.
	fenced := "Example:\n```xml\n<persistent_finish>not real</persistent_finish>\n```\nStill working."
	if _, ok := ParseDirective(fenced); ok {
		t.Fatal("expected fenced directive to be ignored")
	}
	tildeFenced := "Example:\n~~~xml\n<persistent_finish>not real</persistent_finish>\n~~~\nStill working."
	if _, ok := ParseDirective(tildeFenced); ok {
		t.Fatal("expected tilde-fenced directive to be ignored")
	}
	inline := "Do not emit `<persistent_finish>not real</persistent_finish>` until verified."
	if _, ok := ParseDirective(inline); ok {
		t.Fatal("expected inline code directive to be ignored")
	}
	// Mismatched open/close tags must not match.
	if _, ok := ParseDirective("<persistent_finish>oops</persistent_stop>"); ok {
		t.Fatal("expected mismatched tags to be rejected")
	}

	d, ok := ParseDirective("All checks green.\n<persistent_finish>Tests pass 100%</persistent_finish>")
	if !ok || d.Kind != "finish" || d.Body != "Tests pass 100%" {
		t.Fatalf("unexpected directive: %+v ok=%v", d, ok)
	}

	dw, ok := ParseDirective(`Waiting for CI. <persistent_wait seconds="45">CI running</persistent_wait>`)
	if !ok || dw.Kind != "wait" || dw.Seconds != 45 || dw.Body != "CI running" {
		t.Fatalf("unexpected wait directive: %+v ok=%v", dw, ok)
	}
}

func TestNextRoundDecisionBudgets(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	s := RunState{
		Status:               StatusActive,
		MaxRounds:            3,
		MaxMinutes:           10,
		MaxConsecutiveErrors: 3,
		StartedAt:            t0.UnixMilli(),
	}
	if got := s.NextRoundDecision(2, t0.Add(5*time.Minute)); got != "" {
		t.Fatalf("round 2 within budget got %q", got)
	}
	if got := s.NextRoundDecision(4, t0.Add(5*time.Minute)); got != "round-limit" {
		t.Fatalf("round 4 got %q, want round-limit", got)
	}
	if got := s.NextRoundDecision(2, t0.Add(11*time.Minute)); got != "time-limit" {
		t.Fatalf("11m elapsed got %q, want time-limit", got)
	}
	s.ConsecutiveErrors = 3
	if got := s.NextRoundDecision(2, t0.Add(1*time.Minute)); got != "error" {
		t.Fatalf("3 errors got %q, want error", got)
	}
}

func newScriptedStream(turns func(call int, req ai.Context) ai.AssistantMessage) engine.StreamFn {
	var calls atomic.Int32
	return func(_ context.Context, model *ai.Model, req ai.Context, _ *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
		idx := int(calls.Add(1))
		msg := turns(idx, req)
		if model != nil {
			if msg.API == "" {
				msg.API = model.API
			}
			if msg.Provider == "" {
				msg.Provider = model.Provider
			}
			if msg.Model == "" {
				msg.Model = model.ID
			}
		}
		if msg.StopReason == "" {
			msg.StopReason = ai.StopReasonStop
		}
		return func(yield func(ai.AssistantMessageEvent, error) bool) {
			if !yield(ai.StartEvent{Partial: &msg}, nil) {
				return
			}
			yield(ai.DoneEvent{Reason: msg.StopReason, Message: &msg}, nil)
		}, nil
	}
}

func newTestSession(t *testing.T, model ai.Model, streamFn engine.StreamFn, opts Options) (*agent.AgentSession, *sessionstore.SessionManager) {
	t.Helper()
	dir := t.TempDir()
	settings, err := config.NewSettingsManager(dir, config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	reg := extensions.NewRegistry(dir)
	if err := reg.Register("builtin:persistent", ExtensionWithOptions(opts)); err != nil {
		t.Fatalf("register persistent: %v", err)
	}
	manager, err := sessionstore.InMemory(dir)
	if err != nil {
		t.Fatalf("sessionstore.InMemory: %v", err)
	}
	created, err := agent.NewAgentSession(agent.AgentSessionOptions{
		CWD:               dir,
		Model:             &model,
		StreamFn:          streamFn,
		SessionManager:    manager,
		Settings:          settings,
		ExtensionRegistry: reg,
	})
	if err != nil {
		t.Fatalf("NewAgentSession: %v", err)
	}
	t.Cleanup(func() { created.Session.Dispose() })
	return created.Session, manager
}

func TestMultiRoundNativeToolsWithVerifyGate(t *testing.T) {
	var verifyCalls atomic.Int32
	var roundsSeen atomic.Int32

	streamFn := newScriptedStream(func(call int, req ai.Context) ai.AssistantMessage {
		switch call {
		case 1:
			// Round 1: mention a directive tag in plain prose -> native models MUST ignore directive tags and continue!
			roundsSeen.Add(1)
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Working on round 1 (will not use <persistent_finish>fake</persistent_finish>)."}}}
		case 2:
			// Round 2: call persistent_finish (first verify fails!)
			roundsSeen.Add(1)
			return ai.AssistantMessage{
				StopReason: ai.StopReasonToolUse,
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "c2", Name: "persistent_finish", Arguments: map[string]any{"summary": "Attempt 1"}},
				},
			}
		case 3:
			// Model sees verification failure tool error and ends round 2 -> auto-queues round 3!
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Fixing verify error."}}}
		case 4:
			// Round 3: call persistent_finish (verify passes!)
			roundsSeen.Add(1)
			return ai.AssistantMessage{
				StopReason: ai.StopReasonToolUse,
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "c3", Name: "persistent_finish", Arguments: map[string]any{"summary": "All tests pass"}},
				},
			}
		default:
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Done!"}}}
		}
	})

	opts := Options{
		Verify: func(_ context.Context, _ string, _ string, _ time.Duration) VerificationResult {
			if verifyCalls.Add(1) == 1 {
				return VerificationResult{Passed: false, ExitCode: 1, Output: "FAIL TestFoo", CheckedAt: time.Now().UnixMilli()}
			}
			return VerificationResult{Passed: true, ExitCode: 0, Output: "PASS", CheckedAt: time.Now().UnixMilli()}
		},
	}

	model := ai.Model{ID: "test-model", Provider: "anthropic", API: ai.APIAnthropicMessages}
	sess, mgr := newTestSession(t, model, streamFn, opts)

	if err := sess.PromptSync(t.Context(), "/persistent verify go test ./..."); err != nil {
		t.Fatalf("verify command: %v", err)
	}
	if err := sess.PromptSync(t.Context(), "/persistent start --rounds 4 make tests green"); err != nil {
		t.Fatalf("start command: %v", err)
	}
	if verifyCalls.Load() != 2 {
		t.Fatalf("verify calls = %d, want 2 (rounds=%d, msgs=%#v)", verifyCalls.Load(), roundsSeen.Load(), sess.State().Messages)
	}
	if roundsSeen.Load() != 3 {
		t.Fatalf("rounds seen = %d, want 3", roundsSeen.Load())
	}
	// Persisted state on branch must be Done.
	got := stateFromBranch(mgr, DefaultConfig())
	if got.Status != StatusDone || got.Summary != "All tests pass" {
		t.Fatalf("final persisted state = %+v", got)
	}
}

func TestAntigravityDirectiveModeWorksWithoutCustomTools(t *testing.T) {
	var turns atomic.Int32
	var verifyCalls atomic.Int32

	// Simulate an Antigravity (`agy acp`) model session loop that never sees Orb's custom tools,
	// driving continuation strictly via `<persistent_round>` prompts and closing XML directives.
	model := ai.Model{ID: "gemini-4-neon", Provider: "antigravity", API: ai.APIAnthropicMessages}
	sess, mgr := newTestSession(t, model, nil, Options{
		Verify: func(_ context.Context, _ string, _ string, _ time.Duration) VerificationResult {
			if verifyCalls.Add(1) == 1 {
				return VerificationResult{Passed: false, ExitCode: 1, Output: "lint error on foo.go", CheckedAt: time.Now().UnixMilli()}
			}
			return VerificationResult{Passed: true, ExitCode: 0, Output: "ok", CheckedAt: time.Now().UnixMilli()}
		},
	})

	sess.Agent().SetSessionLoop(func(m *ai.Model) bool { return m != nil && m.Provider == "antigravity" }, func(
		ctx context.Context,
		prompts engine.AgentMessages,
		_ engine.AgentContext,
		_ engine.AgentLoopConfig,
		emit engine.EventSink,
	) error {
		_ = emit(ctx, engine.AgentStartEvent{})
		var generated engine.AgentMessages
		for _, p := range prompts {
			_ = emit(ctx, engine.MessageStartEvent{Message: p})
			_ = emit(ctx, engine.MessageEndEvent{Message: p})
			generated = append(generated, p)
		}
		_ = emit(ctx, engine.TurnStartEvent{})
		n := turns.Add(1)
		var reply string
		switch n {
		case 1:
			// Round 1: emits no directive -> must auto-continue to round 2!
			reply = "Investigated the failure and applied first edit."
		case 2:
			// Round 2: claims finish -> verify gate fails -> must auto-continue to round 3 with failure details!
			reply = "Fixed it.\n<persistent_finish>First fix</persistent_finish>"
		default:
			// Round 3: verify gate passes -> finishes cleanly!
			reply = "Fixed lint too.\n<persistent_finish>Clean build and lint pass</persistent_finish>"
		}
		am := ai.AssistantMessage{
			Provider:   "antigravity",
			Model:      "gemini-4-neon",
			StopReason: ai.StopReasonStop,
			Content:    ai.AssistantContent{&ai.TextContent{Text: reply}},
		}
		_ = emit(ctx, engine.MessageStartEvent{Message: am})
		_ = emit(ctx, engine.MessageEndEvent{Message: am})
		_ = emit(ctx, engine.TurnEndEvent{Message: am})
		generated = append(generated, am)
		_ = emit(ctx, engine.AgentEndEvent{Messages: generated})
		return nil
	})

	if err := sess.PromptSync(t.Context(), `/persistent start --rounds 5 --verify "make check" Ship feature X`); err != nil {
		t.Fatalf("persistent start on antigravity: %v", err)
	}
	if turns.Load() != 3 {
		t.Fatalf("antigravity turns = %d, want 3", turns.Load())
	}
	if verifyCalls.Load() != 2 {
		t.Fatalf("verify calls = %d, want 2", verifyCalls.Load())
	}
	got := stateFromBranch(mgr, DefaultConfig())
	if got.Status != StatusDone || got.Summary != "Clean build and lint pass" {
		t.Fatalf("final antigravity persistent state = %+v", got)
	}
}

func TestFinishDoesNotOverwriteStoppedRunDuringVerify(t *testing.T) {
	model := ai.Model{ID: "gemini-4-neon", Provider: "antigravity", API: "antigravity"}
	verifyStarted := make(chan struct{})
	releaseVerify := make(chan struct{})
	sess, mgr := newTestSession(t, model, nil, Options{
		Verify: func(_ context.Context, _ string, _ string, _ time.Duration) VerificationResult {
			close(verifyStarted)
			<-releaseVerify
			return VerificationResult{Passed: true, ExitCode: 0, Output: "ok", CheckedAt: time.Now().UnixMilli()}
		},
	})
	sess.Agent().SetSessionLoop(func(m *ai.Model) bool { return m != nil && m.Provider == "antigravity" }, func(
		ctx context.Context, prompts engine.AgentMessages, _ engine.AgentContext, _ engine.AgentLoopConfig, emit engine.EventSink,
	) error {
		_ = emit(ctx, engine.AgentStartEvent{})
		var generated engine.AgentMessages
		for _, p := range prompts {
			_ = emit(ctx, engine.MessageStartEvent{Message: p})
			_ = emit(ctx, engine.MessageEndEvent{Message: p})
			generated = append(generated, p)
		}
		_ = emit(ctx, engine.TurnStartEvent{})
		am := ai.AssistantMessage{
			Provider:   "antigravity",
			Model:      "gemini-4-neon",
			StopReason: ai.StopReasonStop,
			Content:    ai.AssistantContent{&ai.TextContent{Text: "<persistent_finish>done</persistent_finish>"}},
		}
		_ = emit(ctx, engine.MessageStartEvent{Message: am})
		_ = emit(ctx, engine.MessageEndEvent{Message: am})
		_ = emit(ctx, engine.TurnEndEvent{Message: am})
		generated = append(generated, am)
		_ = emit(ctx, engine.AgentEndEvent{Messages: generated})
		return nil
	})

	done := make(chan error, 1)
	go func() {
		done <- sess.PromptSync(t.Context(), `/persistent start --verify "echo ok" Race check`)
	}()
	<-verifyStarted
	// User explicitly stops the run while verify command is still running.
	if !sess.ExtensionRunner().ExecuteCommand(t.Context(), "persistent", "stop") {
		t.Fatal("persistent stop failed to execute")
	}
	close(releaseVerify)
	if err := <-done; err != nil {
		t.Fatalf("PromptSync: %v", err)
	}
	got := stateFromBranch(mgr, DefaultConfig())
	if got.Status != StatusStopped {
		t.Fatalf("state after concurrent stop during verify = %q, want %q", got.Status, StatusStopped)
	}
}

func TestArmedModeAutoStartsOnNormalPromptAndRearms(t *testing.T) {
	model := ai.Model{
		ID:       "gemini-4-neon",
		Name:     "Gemini 4 Neon",
		Provider: "antigravity",
		API:      "antigravity",
	}
	var turns atomic.Int32
	var firstPrompt string
	sess, mgr := newTestSession(t, model, nil, Options{})
	sess.Agent().SetSessionLoop(func(m *ai.Model) bool { return m != nil && m.Provider == "antigravity" }, func(ctx context.Context, prompts engine.AgentMessages, _ engine.AgentContext, _ engine.AgentLoopConfig, emit engine.EventSink) error {
		n := turns.Add(1)
		_ = emit(ctx, engine.AgentStartEvent{})
		var generated engine.AgentMessages
		for _, p := range prompts {
			if n == 1 {
				var content ai.UserContent
				if um, ok := p.(ai.UserMessage); ok {
					content = um.Content
				} else if um, ok := p.(*ai.UserMessage); ok {
					content = um.Content
				}
				if content.Text != nil {
					firstPrompt = *content.Text
				} else {
					for _, blk := range content.Blocks {
						if tc, ok := blk.(*ai.TextContent); ok {
							firstPrompt += tc.Text
						}
					}
				}
			}
			_ = emit(ctx, engine.MessageStartEvent{Message: p})
			_ = emit(ctx, engine.MessageEndEvent{Message: p})
			generated = append(generated, p)
		}
		_ = emit(ctx, engine.TurnStartEvent{})
		reply := "Implemented first pass of auth refactor."
		if n >= 2 {
			reply = "Verified everything.\n<persistent_finish>Auth refactor complete and tested</persistent_finish>"
		}
		am := ai.AssistantMessage{
			Provider:   "antigravity",
			Model:      "gemini-4-neon",
			StopReason: ai.StopReasonStop,
			Content:    ai.AssistantContent{&ai.TextContent{Text: reply}},
		}
		_ = emit(ctx, engine.MessageStartEvent{Message: am})
		_ = emit(ctx, engine.MessageEndEvent{Message: am})
		_ = emit(ctx, engine.TurnEndEvent{Message: am})
		generated = append(generated, am)
		_ = emit(ctx, engine.AgentEndEvent{Messages: generated})
		return nil
	})

	if IsSelected(mgr) {
		t.Fatal("expected IsSelected=false initially")
	}
	if !sess.ExtensionRunner().ExecuteCommand(t.Context(), "persistent", "arm") {
		t.Fatal("persistent arm command did not run")
	}
	if !IsSelected(mgr) {
		t.Fatal("expected IsSelected=true after arm")
	}

	// Normal prompt without /persistent start should auto-run multiple rounds while preserving user text.
	if err := sess.PromptSync(t.Context(), "Refactor auth middleware"); err != nil {
		t.Fatalf("armed prompt: %v", err)
	}
	if firstPrompt != "Refactor auth middleware" {
		t.Fatalf("round 1 user prompt was mutated: %q", firstPrompt)
	}
	if turns.Load() != 2 {
		t.Fatalf("armed turns = %d, want 2", turns.Load())
	}
	got := stateFromBranch(mgr, DefaultConfig())
	if got.Status != StatusDone || !got.AutoRearm || got.Objective != "Refactor auth middleware" {
		t.Fatalf("post-run state = %+v", got)
	}
	if !IsSelected(mgr) {
		t.Fatal("expected IsSelected=true to persist after AutoRearm completion")
	}

	// Disarming (e.g. switching Reasoning away from persistent) clears selection.
	if !sess.ExtensionRunner().ExecuteCommand(t.Context(), "persistent", "disarm") {
		t.Fatal("persistent disarm command did not run")
	}
	if IsSelected(mgr) {
		t.Fatal("expected IsSelected=false after disarm")
	}
}

func TestArmedSettingAutoArmsNewEmptySession(t *testing.T) {
	settings, err := config.NewSettingsManager(t.TempDir(), config.WithAgentDir(t.TempDir()))
	if err != nil {
		t.Fatalf("NewSettingsManager: %v", err)
	}
	settings.SetPluginEnabled("persistent", true)
	settings.SetPluginSetting("persistent", "armed", true)
	if !IsArmedSetting(settings) {
		t.Fatal("expected IsArmedSetting=true")
	}
	model := ai.Model{ID: "gemini-4-neon", Name: "Gemini 4 Neon", Provider: "antigravity", API: "antigravity"}
	_, mgr := newTestSession(t, model, nil, Options{Settings: settings})
	if !IsSelected(mgr) {
		t.Fatal("expected new empty session to auto-arm when settings.plugins.persistent.armed=true")
	}
	got := stateFromBranch(mgr, DefaultConfig())
	if got.Status != StatusArmed || !got.AutoRearm {
		t.Fatalf("auto-armed state = %+v", got)
	}
}

func TestArmedModeActivatesOnSkillPrompt(t *testing.T) {
	dir := t.TempDir()
	settings, err := config.NewSettingsManager(dir, config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
	if err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry(dir)
	if err := reg.Register("builtin:persistent", ExtensionWithOptions(Options{})); err != nil {
		t.Fatal(err)
	}
	mgr, err := sessionstore.InMemory(dir)
	if err != nil {
		t.Fatal(err)
	}
	model := ai.Model{ID: "gemini-4-neon", Provider: "antigravity", API: "antigravity"}
	created, err := agent.NewAgentSession(agent.AgentSessionOptions{
		CWD:               dir,
		Model:             &model,
		SessionManager:    mgr,
		Settings:          settings,
		ExtensionRegistry: reg,
		Resources: &agent.Resources{
			Skills: []agent.Skill{{Name: "fix", Description: "Fix bugs", Content: "Fix the reported bug thoroughly.", FilePath: "/virtual/SKILL.md"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { created.Session.Dispose() })

	var turns atomic.Int32
	created.Session.Agent().SetSessionLoop(func(m *ai.Model) bool { return m != nil && m.Provider == "antigravity" }, func(
		ctx context.Context, prompts engine.AgentMessages, _ engine.AgentContext, _ engine.AgentLoopConfig, emit engine.EventSink,
	) error {
		n := turns.Add(1)
		_ = emit(ctx, engine.AgentStartEvent{})
		var generated engine.AgentMessages
		for _, p := range prompts {
			_ = emit(ctx, engine.MessageStartEvent{Message: p})
			_ = emit(ctx, engine.MessageEndEvent{Message: p})
			generated = append(generated, p)
		}
		_ = emit(ctx, engine.TurnStartEvent{})
		reply := "Working on skill task."
		if n >= 2 {
			reply = "<persistent_finish>Skill task verified</persistent_finish>"
		}
		am := ai.AssistantMessage{
			Provider:   "antigravity",
			Model:      "gemini-4-neon",
			StopReason: ai.StopReasonStop,
			Content:    ai.AssistantContent{&ai.TextContent{Text: reply}},
		}
		_ = emit(ctx, engine.MessageStartEvent{Message: am})
		_ = emit(ctx, engine.MessageEndEvent{Message: am})
		_ = emit(ctx, engine.TurnEndEvent{Message: am})
		generated = append(generated, am)
		_ = emit(ctx, engine.AgentEndEvent{Messages: generated})
		return nil
	})

	if !created.Session.ExtensionRunner().ExecuteCommand(t.Context(), "persistent", "arm") {
		t.Fatal("persistent arm did not run")
	}
	if err := created.Session.PromptSync(t.Context(), "/skill:fix auth middleware"); err != nil {
		t.Fatalf("skill prompt: %v", err)
	}
	if turns.Load() != 2 {
		t.Fatalf("armed /skill turns = %d, want 2", turns.Load())
	}
	if got := stateFromBranch(mgr, DefaultConfig()); got.Status != StatusDone {
		t.Fatalf("state after armed /skill = %+v, want done", got)
	}
}

func TestVerificationRoutesThroughConfiguredHostBash(t *testing.T) {
	var calledWith string
	fakeBash := func(cwd string) (engine.AgentTool, error) {
		return engine.AgentToolFunc{
			AgentToolSpec: engine.AgentToolSpec{Name: "bash", Parameters: ai.JSONSchema(`{"type":"object"}`)},
			Run: func(_ context.Context, _ string, params any, _ engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
				m, _ := params.(map[string]any)
				calledWith, _ = m["command"].(string)
				return engine.AgentToolResult{
					Content:           ai.ToolResultContent{&ai.TextContent{Text: "sandboxed ok"}},
					StructuredContent: map[string]any{"exit_code": 0},
				}, nil
			},
		}, nil
	}
	res := runVerifyWithBash(t.Context(), fakeBash, "go test ./...", t.TempDir(), 5*time.Second, time.Now)
	if !res.Passed || res.ExitCode != 0 || calledWith != "go test ./..." || res.Output != "sandboxed ok" {
		t.Fatalf("unexpected sandboxed bash verify result: %+v (cmd=%q)", res, calledWith)
	}
}

func TestFinishToolSerializesAfterPrecedingMutationTool(t *testing.T) {
	var mutated atomic.Bool
	var verifySawMutation atomic.Bool

	streamFn := newScriptedStream(func(call int, _ ai.Context) ai.AssistantMessage {
		if call == 1 {
			// Batch a slow mutating tool and persistent_finish in the same assistant response.
			return ai.AssistantMessage{
				StopReason: ai.StopReasonToolUse,
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "m1", Name: "slow_mutate", Arguments: map[string]any{}},
					&ai.ToolCall{ID: "f1", Name: "persistent_finish", Arguments: map[string]any{"summary": "verified after write"}},
				},
			}
		}
		return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "All done."}}}
	})

	dir := t.TempDir()
	settings, err := config.NewSettingsManager(dir, config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
	if err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry(dir)
	if err := reg.Register("builtin:persistent", ExtensionWithOptions(Options{
		Verify: func(_ context.Context, _ string, _ string, _ time.Duration) VerificationResult {
			verifySawMutation.Store(mutated.Load())
			return VerificationResult{Passed: mutated.Load(), ExitCode: 0, Output: "ok", CheckedAt: time.Now().UnixMilli()}
		},
	})); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register("test:mutator", func(api extensions.API) error {
		api.RegisterTool(extensions.ToolDefinition{
			Name:       "slow_mutate",
			Parameters: ai.JSONSchema(`{"type":"object"}`),
			Execute: func(_ context.Context, _ string, _ any, _ engine.AgentToolUpdateCallback, _ extensions.Context) (engine.AgentToolResult, error) {
				time.Sleep(40 * time.Millisecond)
				mutated.Store(true)
				return engine.AgentToolResult{Content: ai.ToolResultContent{&ai.TextContent{Text: "mutated"}}}, nil
			},
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mgr, err := sessionstore.InMemory(dir)
	if err != nil {
		t.Fatal(err)
	}
	model := ai.Model{ID: "test-model", Provider: "anthropic", API: ai.APIAnthropicMessages}
	created, err := agent.NewAgentSession(agent.AgentSessionOptions{
		CWD: dir, Model: &model, StreamFn: streamFn, SessionManager: mgr, Settings: settings, ExtensionRegistry: reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { created.Session.Dispose() })

	if err := created.Session.PromptSync(t.Context(), "/persistent verify echo ok"); err != nil {
		t.Fatal(err)
	}
	if err := created.Session.PromptSync(t.Context(), "/persistent start Ship fix"); err != nil {
		t.Fatal(err)
	}
	if !verifySawMutation.Load() {
		t.Fatal("persistent_finish ran before preceding slow_mutate finished")
	}
	if got := stateFromBranch(mgr, DefaultConfig()); got.Status != StatusDone {
		t.Fatalf("expected done after serialized finish, got %+v", got)
	}
}

func TestPauseBlocksInFlightReplacementAndStaleFinish(t *testing.T) {
	inTurn := make(chan struct{})
	releaseTurn := make(chan struct{})
	streamFn := newScriptedStream(func(call int, _ ai.Context) ai.AssistantMessage {
		if call == 1 {
			close(inTurn)
			<-releaseTurn
			return ai.AssistantMessage{
				StopReason: ai.StopReasonToolUse,
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "f1", Name: "persistent_finish", Arguments: map[string]any{"summary": "stale finish"}},
				},
			}
		}
		return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "settled"}}}
	})

	model := ai.Model{ID: "test-model", Provider: "anthropic", API: ai.APIAnthropicMessages}
	sess, mgr := newTestSession(t, model, streamFn, Options{})

	done := make(chan error, 1)
	go func() {
		done <- sess.PromptSync(t.Context(), "/persistent start Objective A")
	}()
	<-inTurn

	// Pause while round 1 is still in-flight, then attempt to replace with Objective B.
	if !sess.ExtensionRunner().ExecuteCommand(t.Context(), "persistent", "pause") {
		t.Fatal("pause did not run")
	}
	if !sess.ExtensionRunner().ExecuteCommand(t.Context(), "persistent", "start Objective B") {
		t.Fatal("start did not run")
	}
	close(releaseTurn)
	if err := <-done; err != nil {
		t.Fatalf("PromptSync: %v", err)
	}
	got := stateFromBranch(mgr, DefaultConfig())
	if got.Objective != "Objective A" || got.Status != StatusPaused {
		t.Fatalf("in-flight replacement or stale finish mutated state: %+v", got)
	}
}

func TestArmedModeActivatesForQueuedUserPromptWhileStreaming(t *testing.T) {
	inFirstTurn := make(chan struct{})
	releaseFirstTurn := make(chan struct{})
	var turns atomic.Int32

	streamFn := newScriptedStream(func(call int, _ ai.Context) ai.AssistantMessage {
		n := turns.Add(1)
		switch n {
		case 1:
			close(inFirstTurn)
			<-releaseFirstTurn
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "First normal turn done."}}}
		case 2:
			// Queued user prompt runs here (Round 1 of persistent run) without calling persistent_finish -> must auto-continue to Round 2!
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Started queued persistent task."}}}
		case 3:
			// Round 2 finishes!
			return ai.AssistantMessage{
				StopReason: ai.StopReasonToolUse,
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "f2", Name: "persistent_finish", Arguments: map[string]any{"summary": "Queued task completed"}},
				},
			}
		default:
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Done."}}}
		}
	})

	model := ai.Model{ID: "test-model", Provider: "anthropic", API: ai.APIAnthropicMessages}
	sess, mgr := newTestSession(t, model, streamFn, Options{})

	done := make(chan error, 1)
	go func() {
		done <- sess.PromptSync(t.Context(), "Normal turn first")
	}()
	<-inFirstTurn

	// Arm persistent mode mid-stream and queue a follow-up user prompt.
	if !sess.ExtensionRunner().ExecuteCommand(t.Context(), "persistent", "arm") {
		t.Fatal("arm did not run")
	}
	if err := sess.QueueInteractive(t.Context(), "Queued persistent task", nil, extensions.DeliverFollowUp); err != nil {
		t.Fatalf("QueueInteractive: %v", err)
	}
	close(releaseFirstTurn)
	if err := <-done; err != nil {
		t.Fatalf("PromptSync: %v", err)
	}
	if turns.Load() < 3 {
		t.Fatalf("expected queued armed prompt to run multiple rounds, got turns=%d", turns.Load())
	}
	got := stateFromBranch(mgr, DefaultConfig())
	if got.Status != StatusDone || got.Objective != "Queued persistent task" {
		t.Fatalf("state after queued armed prompt = %+v", got)
	}
}

func TestFinishRejectsExhaustedWallClockBudget(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	var verifyRan atomic.Bool
	streamFn := newScriptedStream(func(call int, _ ai.Context) ai.AssistantMessage {
		if call == 1 {
			// Advance clock past the 1-minute budget before calling persistent_finish.
			now = now.Add(2 * time.Minute)
			return ai.AssistantMessage{
				StopReason: ai.StopReasonToolUse,
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "f1", Name: "persistent_finish", Arguments: map[string]any{"summary": "late finish"}},
				},
			}
		}
		return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "stopped"}}}
	})

	model := ai.Model{ID: "test-model", Provider: "anthropic", API: ai.APIAnthropicMessages}
	sess, mgr := newTestSession(t, model, streamFn, Options{
		Now: func() time.Time { return now },
		Verify: func(_ context.Context, _ string, _ string, _ time.Duration) VerificationResult {
			verifyRan.Store(true)
			return VerificationResult{Passed: true, ExitCode: 0}
		},
	})
	if err := sess.PromptSync(t.Context(), "/persistent verify echo ok"); err != nil {
		t.Fatal(err)
	}
	if err := sess.PromptSync(t.Context(), "/persistent start --minutes 1 Budgeted task"); err != nil {
		t.Fatal(err)
	}
	if verifyRan.Load() {
		t.Fatal("verification ran even though wall-clock budget was exhausted")
	}
	got := stateFromBranch(mgr, DefaultConfig())
	if got.Status != StatusPaused || got.Reason != "time-limit" {
		t.Fatalf("expected paused (time-limit), got %+v", got)
	}
}

func TestMutationAfterFinishReopensRunForVerification(t *testing.T) {
	var verifyCalls atomic.Int32
	streamFn := newScriptedStream(func(call int, _ ai.Context) ai.AssistantMessage {
		switch call {
		case 1:
			// Model calls persistent_finish FIRST, then mutates the workspace in the same batch!
			return ai.AssistantMessage{
				StopReason: ai.StopReasonToolUse,
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "f1", Name: "persistent_finish", Arguments: map[string]any{"summary": "premature"}},
					&ai.ToolCall{ID: "m1", Name: "mutate_after", Arguments: map[string]any{}},
				},
			}
		case 2:
			// Turn ends -> run was reopened to StatusActive, so round 2 runs and must re-verify!
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Mutated after finish."}}}
		case 3:
			return ai.AssistantMessage{
				StopReason: ai.StopReasonToolUse,
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "f2", Name: "persistent_finish", Arguments: map[string]any{"summary": "re-verified"}},
				},
			}
		default:
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Done."}}}
		}
	})

	dir := t.TempDir()
	settings, err := config.NewSettingsManager(dir, config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
	if err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry(dir)
	if err := reg.Register("builtin:persistent", ExtensionWithOptions(Options{
		Verify: func(_ context.Context, _ string, _ string, _ time.Duration) VerificationResult {
			verifyCalls.Add(1)
			return VerificationResult{Passed: true, ExitCode: 0, Output: "ok", CheckedAt: time.Now().UnixMilli()}
		},
	})); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register("test:mutator", func(api extensions.API) error {
		api.RegisterTool(extensions.ToolDefinition{
			Name:       "mutate_after",
			Parameters: ai.JSONSchema(`{"type":"object"}`),
			Execute: func(_ context.Context, _ string, _ any, _ engine.AgentToolUpdateCallback, _ extensions.Context) (engine.AgentToolResult, error) {
				return engine.AgentToolResult{Content: ai.ToolResultContent{&ai.TextContent{Text: "mutated"}}}, nil
			},
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mgr, err := sessionstore.InMemory(dir)
	if err != nil {
		t.Fatal(err)
	}
	model := ai.Model{ID: "test-model", Provider: "anthropic", API: ai.APIAnthropicMessages}
	created, err := agent.NewAgentSession(agent.AgentSessionOptions{
		CWD: dir, Model: &model, StreamFn: streamFn, SessionManager: mgr, Settings: settings, ExtensionRegistry: reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { created.Session.Dispose() })

	if err := created.Session.PromptSync(t.Context(), "/persistent verify echo ok"); err != nil {
		t.Fatal(err)
	}
	if err := created.Session.PromptSync(t.Context(), "/persistent start Ship fix"); err != nil {
		t.Fatal(err)
	}
	if verifyCalls.Load() != 2 {
		t.Fatalf("verifyCalls = %d, want 2 (must re-verify after post-finish mutation)", verifyCalls.Load())
	}
	got := stateFromBranch(mgr, DefaultConfig())
	if got.Status != StatusDone || got.Summary != "re-verified" {
		t.Fatalf("final state = %+v, want done (re-verified)", got)
	}
}

func TestArmedModeActivatesForImageOnlyPrompt(t *testing.T) {
	model := ai.Model{ID: "gemini-4-neon", Provider: "antigravity", API: "antigravity"}
	var turns atomic.Int32
	sess, mgr := newTestSession(t, model, nil, Options{})
	sess.Agent().SetSessionLoop(func(m *ai.Model) bool { return m != nil && m.Provider == "antigravity" }, func(
		ctx context.Context, prompts engine.AgentMessages, _ engine.AgentContext, _ engine.AgentLoopConfig, emit engine.EventSink,
	) error {
		n := turns.Add(1)
		_ = emit(ctx, engine.AgentStartEvent{})
		var generated engine.AgentMessages
		for _, p := range prompts {
			_ = emit(ctx, engine.MessageStartEvent{Message: p})
			_ = emit(ctx, engine.MessageEndEvent{Message: p})
			generated = append(generated, p)
		}
		_ = emit(ctx, engine.TurnStartEvent{})
		reply := "Inspecting screenshot."
		if n >= 2 {
			reply = "<persistent_finish>Fixed UI from screenshot</persistent_finish>"
		}
		am := ai.AssistantMessage{
			Provider:   "antigravity",
			Model:      "gemini-4-neon",
			StopReason: ai.StopReasonStop,
			Content:    ai.AssistantContent{&ai.TextContent{Text: reply}},
		}
		_ = emit(ctx, engine.MessageStartEvent{Message: am})
		_ = emit(ctx, engine.MessageEndEvent{Message: am})
		_ = emit(ctx, engine.TurnEndEvent{Message: am})
		generated = append(generated, am)
		_ = emit(ctx, engine.AgentEndEvent{Messages: generated})
		return nil
	})
	if !sess.ExtensionRunner().ExecuteCommand(t.Context(), "persistent", "arm") {
		t.Fatal("arm failed")
	}
	img := &ai.ImageContent{MimeType: "image/png", Data: "iVBORw0KGgo="}
	if err := sess.Prompt(t.Context(), "", img); err != nil {
		t.Fatalf("image-only prompt: %v", err)
	}
	if turns.Load() != 2 {
		t.Fatalf("image-only armed turns = %d, want 2", turns.Load())
	}
	if got := stateFromBranch(mgr, DefaultConfig()); got.Status != StatusDone {
		t.Fatalf("state after image-only armed prompt = %+v", got)
	}
}

func TestRestorePersistsPausedSnapshotForExplicitRun(t *testing.T) {
	dir := t.TempDir()
	mgr, err := sessionstore.InMemory(dir)
	if err != nil {
		t.Fatal(err)
	}
	active := RunState{
		Version:   1,
		Objective: "Explicit run before crash",
		Status:    StatusActive,
		Rounds:    2,
		MaxRounds: 10,
		AutoRearm: false,
	}
	if _, err := mgr.AppendCustomEntry(StateEntryType, active); err != nil {
		t.Fatal(err)
	}
	if !IsSelected(mgr) {
		t.Fatal("expected IsSelected=true while active entry is latest")
	}

	settings, err := config.NewSettingsManager(dir, config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
	if err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry(dir)
	if err := reg.Register("builtin:persistent", ExtensionWithOptions(Options{})); err != nil {
		t.Fatal(err)
	}
	model := ai.Model{ID: "test-model", Provider: "anthropic", API: ai.APIAnthropicMessages}
	created, err := agent.NewAgentSession(agent.AgentSessionOptions{
		CWD: dir, Model: &model, SessionManager: mgr, Settings: settings, ExtensionRegistry: reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { created.Session.Dispose() })

	// After restart restore, the persisted paused snapshot must make IsSelected false.
	if IsSelected(mgr) {
		t.Fatal("expected IsSelected=false after restoring explicit active run as paused")
	}
}

func TestStopCancelsQueuedPersistentRound(t *testing.T) {
	var streamCalls atomic.Int32
	var sess *agent.AgentSession

	streamFn := newScriptedStream(func(call int, _ ai.Context) ai.AssistantMessage {
		streamCalls.Add(1)
		return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Round 1 done."}}}
	})

	dir := t.TempDir()
	settings, err := config.NewSettingsManager(dir, config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
	if err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry(dir)
	if err := reg.Register("builtin:persistent", ExtensionWithOptions(Options{})); err != nil {
		t.Fatal(err)
	}
	// Register a second hook that runs AFTER persistent's EventAgentEnd queues round 2,
	// simulating `/persistent stop` arriving before the engine consumes the queued round.
	if err := reg.Register("test:stopper", func(api extensions.API) error {
		api.On(extensions.EventAgentEnd, func(ctx context.Context, _ extensions.Event, _ extensions.Context) (any, error) {
			if streamCalls.Load() == 1 && sess != nil {
				sess.ExtensionRunner().ExecuteCommand(ctx, "persistent", "stop")
			}
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mgr, err := sessionstore.InMemory(dir)
	if err != nil {
		t.Fatal(err)
	}
	model := ai.Model{ID: "test-model", Provider: "anthropic", API: ai.APIAnthropicMessages}
	created, err := agent.NewAgentSession(agent.AgentSessionOptions{
		CWD: dir, Model: &model, StreamFn: streamFn, SessionManager: mgr, Settings: settings, ExtensionRegistry: reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { created.Session.Dispose() })
	sess = created.Session

	if err := sess.PromptSync(t.Context(), "/persistent start Should stop before round 2"); err != nil {
		t.Fatalf("PromptSync: %v", err)
	}
	if streamCalls.Load() != 1 {
		t.Fatalf("expected queued round 2 to be cancelled after stop, got streamCalls=%d", streamCalls.Load())
	}
	if got := stateFromBranch(mgr, DefaultConfig()); got.Status != StatusStopped {
		t.Fatalf("state after stop = %+v, want stopped", got)
	}
	// A subsequent normal prompt must not let the stale queued round 2 run either.
	if err := sess.PromptSync(t.Context(), "One normal follow-up"); err != nil {
		t.Fatalf("PromptSync normal follow-up: %v", err)
	}
	if streamCalls.Load() != 2 {
		t.Fatalf("expected only normal prompt to call model after stop, got streamCalls=%d", streamCalls.Load())
	}
}

func TestStopAndPauseWakeDirectiveWaitImmediately(t *testing.T) {
	for _, tc := range []struct {
		cmd        string
		wantStatus Status
	}{
		{cmd: "stop", wantStatus: StatusStopped},
		{cmd: "pause", wantStatus: StatusPaused},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			enteredWait := make(chan struct{})
			streamFn := newScriptedStream(func(call int, _ ai.Context) ai.AssistantMessage {
				if call == 1 {
					close(enteredWait)
					return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{
						Text: "CI running.\n<persistent_wait seconds=\"300\">waiting for CI</persistent_wait>",
					}}}
				}
				return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{
					Text: "<persistent_finish>should not reach round 2</persistent_finish>",
				}}}
			})

			dir := t.TempDir()
			settings, err := config.NewSettingsManager(dir, config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
			if err != nil {
				t.Fatal(err)
			}
			reg := extensions.NewRegistry(dir)
			if err := reg.Register("builtin:persistent", ExtensionWithOptions(Options{PollStep: 20 * time.Millisecond})); err != nil {
				t.Fatal(err)
			}
			mgr, err := sessionstore.InMemory(dir)
			if err != nil {
				t.Fatal(err)
			}
			model := ai.Model{ID: "antigravity-model", Provider: "antigravity", API: ai.APIAnthropicMessages}
			created, err := agent.NewAgentSession(agent.AgentSessionOptions{
				CWD: dir, Model: &model, StreamFn: streamFn, SessionManager: mgr, Settings: settings, ExtensionRegistry: reg,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { created.Session.Dispose() })

			done := make(chan error, 1)
			start := time.Now()
			go func() {
				done <- created.Session.PromptSync(t.Context(), "/persistent start Wait for CI")
			}()

			<-enteredWait
			time.Sleep(30 * time.Millisecond)
			created.Session.ExtensionRunner().ExecuteCommand(t.Context(), "persistent", tc.cmd)

			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("PromptSync: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("/persistent %s did not wake <persistent_wait> promptly", tc.cmd)
			}
			if elapsed := time.Since(start); elapsed > 2*time.Second {
				t.Fatalf("wait took %v after /persistent %s", elapsed, tc.cmd)
			}
			if got := stateFromBranch(mgr, DefaultConfig()); got.Status != tc.wantStatus {
				t.Fatalf("state after %s = %+v, want %q", tc.cmd, got, tc.wantStatus)
			}
		})
	}
}

func TestPassiveNextTurnMessageDoesNotStallPersistentRun(t *testing.T) {
	var streamCalls atomic.Int32
	streamFn := newScriptedStream(func(call int, _ ai.Context) ai.AssistantMessage {
		streamCalls.Add(1)
		if call == 1 {
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Round 1 progress."}}}
		}
		return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{
			Text: "Done.\n<persistent_finish>Completed after nextTurn message.</persistent_finish>",
		}}}
	})

	dir := t.TempDir()
	settings, err := config.NewSettingsManager(dir, config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
	if err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry(dir)
	// Register an extension that buffers a passive deliverAs:"nextTurn" custom message during round 1.
	if err := reg.Register("test:passive-next-turn", func(api extensions.API) error {
		api.On(extensions.EventTurnEnd, func(ctx context.Context, _ extensions.Event, _ extensions.Context) (any, error) {
			if streamCalls.Load() == 1 {
				_ = api.SendMessage(ctx, extensions.CustomMessage{
					CustomType: "test:note",
					Content:    []any{map[string]any{"type": "text", "text": "passive note"}},
				}, &extensions.SendMessageOptions{DeliverAs: extensions.DeliverNextTurn})
			}
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register("builtin:persistent", ExtensionWithOptions(Options{})); err != nil {
		t.Fatal(err)
	}
	mgr, err := sessionstore.InMemory(dir)
	if err != nil {
		t.Fatal(err)
	}
	model := ai.Model{ID: "antigravity-model", Provider: "antigravity", API: ai.APIAnthropicMessages}
	created, err := agent.NewAgentSession(agent.AgentSessionOptions{
		CWD: dir, Model: &model, StreamFn: streamFn, SessionManager: mgr, Settings: settings, ExtensionRegistry: reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { created.Session.Dispose() })

	if err := created.Session.PromptSync(t.Context(), "/persistent start Continue past nextTurn"); err != nil {
		t.Fatalf("PromptSync: %v", err)
	}
	if streamCalls.Load() != 2 {
		t.Fatalf("expected 2 rounds despite passive nextTurn message, got streamCalls=%d", streamCalls.Load())
	}
	if got := stateFromBranch(mgr, DefaultConfig()); got.Status != StatusDone {
		t.Fatalf("state = %+v, want done", got)
	}
}

func TestAbortedSettlementPausesActiveRun(t *testing.T) {
	var sess *agent.AgentSession
	var streamCalls atomic.Int32
	streamFn := newScriptedStream(func(_ int, _ ai.Context) ai.AssistantMessage {
		streamCalls.Add(1)
		return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Round 1 done."}}}
	})

	dir := t.TempDir()
	settings, err := config.NewSettingsManager(dir, config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
	if err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry(dir)
	if err := reg.Register("builtin:persistent", ExtensionWithOptions(Options{})); err != nil {
		t.Fatal(err)
	}
	// Simulate an abort arriving after persistent's EventAgentEnd staged round 2, before settlement.
	if err := reg.Register("test:aborter", func(api extensions.API) error {
		api.On(extensions.EventAgentEnd, func(_ context.Context, _ extensions.Event, extCtx extensions.Context) (any, error) {
			if streamCalls.Load() == 1 && extCtx != nil {
				extCtx.Abort()
			}
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mgr, err := sessionstore.InMemory(dir)
	if err != nil {
		t.Fatal(err)
	}
	model := ai.Model{ID: "test-model", Provider: "anthropic", API: ai.APIAnthropicMessages}
	created, err := agent.NewAgentSession(agent.AgentSessionOptions{
		CWD: dir, Model: &model, StreamFn: streamFn, SessionManager: mgr, Settings: settings, ExtensionRegistry: reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { created.Session.Dispose() })
	sess = created.Session

	if err := sess.PromptSync(t.Context(), "/persistent start Abort before settlement"); err != nil {
		t.Fatalf("PromptSync: %v", err)
	}
	if streamCalls.Load() != 1 {
		t.Fatalf("expected round 2 to be cancelled on abort, got streamCalls=%d", streamCalls.Load())
	}
	if got := stateFromBranch(mgr, DefaultConfig()); got.Status != StatusPaused || got.Reason != "cancelled" {
		t.Fatalf("state after aborted settlement = %+v, want paused (cancelled)", got)
	}
	if IsSelected(mgr) {
		t.Fatal("expected IsSelected=false after explicit run paused on abort")
	}
}

func TestArmedAntigravityReceivesDirectiveGuidanceOnFirstRound(t *testing.T) {
	var sawGuidance bool
	var streamCalls atomic.Int32
	streamFn := newScriptedStream(func(call int, req ai.Context) ai.AssistantMessage {
		streamCalls.Add(1)
		if call == 1 {
			for _, m := range req.Messages {
				if u, ok := m.(*ai.UserMessage); ok {
					text := ""
					if u.Content.Text != nil {
						text = *u.Content.Text
					} else {
						for _, b := range u.Content.Blocks {
							if tc, ok := b.(*ai.TextContent); ok && tc != nil {
								text += tc.Text
							}
						}
					}
					if strings.Contains(text, "<persistent_finish>") && strings.Contains(text, "<persistent_mode>") {
						sawGuidance = true
					}
				}
			}
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{
				Text: "All done on round 1.\n<persistent_finish>Finished in first armed round.</persistent_finish>",
			}}}
		}
		return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "unexpected round 2"}}}
	})

	dir := t.TempDir()
	settings, err := config.NewSettingsManager(dir, config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
	if err != nil {
		t.Fatal(err)
	}
	settings.SetPluginSetting("persistent", "armed", true)
	settings.SetPluginSetting("persistent", "defaultMaxRounds", 1)
	reg := extensions.NewRegistry(dir)
	if err := reg.Register("builtin:persistent", ExtensionWithOptions(Options{Settings: settings})); err != nil {
		t.Fatal(err)
	}
	mgr, err := sessionstore.InMemory(dir)
	if err != nil {
		t.Fatal(err)
	}
	model := ai.Model{ID: "antigravity-model", Provider: "antigravity", API: ai.APIAnthropicMessages}
	created, err := agent.NewAgentSession(agent.AgentSessionOptions{
		CWD: dir, Model: &model, StreamFn: streamFn, SessionManager: mgr, Settings: settings, ExtensionRegistry: reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { created.Session.Dispose() })

	if err := created.Session.PromptSync(t.Context(), "Quick task on armed Antigravity"); err != nil {
		t.Fatalf("PromptSync: %v", err)
	}
	if !sawGuidance {
		t.Fatal("expected first armed Antigravity round to receive <persistent_mode> directive guidance")
	}
	if streamCalls.Load() != 1 {
		t.Fatalf("expected completion on round 1, got streamCalls=%d", streamCalls.Load())
	}
	if got := stateFromBranch(mgr, DefaultConfig()); got.Status != StatusDone {
		t.Fatalf("state = %+v, want done", got)
	}
}

func TestArmDuringActiveRunPreservesContinuation(t *testing.T) {
	var streamCalls atomic.Int32
	var sess *agent.AgentSession
	streamFn := newScriptedStream(func(call int, _ ai.Context) ai.AssistantMessage {
		streamCalls.Add(1)
		if call == 1 {
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Round 1 done."}}}
		}
		return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{
			Text: "Round 2 done.\n<persistent_finish>Finished after arming.</persistent_finish>",
		}}}
	})

	dir := t.TempDir()
	settings, err := config.NewSettingsManager(dir, config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
	if err != nil {
		t.Fatal(err)
	}
	reg := extensions.NewRegistry(dir)
	if err := reg.Register("builtin:persistent", ExtensionWithOptions(Options{})); err != nil {
		t.Fatal(err)
	}
	// Run `/persistent arm` right after persistent's EventAgentEnd stages round 2.
	if err := reg.Register("test:armer", func(api extensions.API) error {
		api.On(extensions.EventAgentEnd, func(ctx context.Context, _ extensions.Event, _ extensions.Context) (any, error) {
			if streamCalls.Load() == 1 && sess != nil {
				sess.ExtensionRunner().ExecuteCommand(ctx, "persistent", "arm")
			}
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mgr, err := sessionstore.InMemory(dir)
	if err != nil {
		t.Fatal(err)
	}
	model := ai.Model{ID: "antigravity-model", Provider: "antigravity", API: ai.APIAnthropicMessages}
	created, err := agent.NewAgentSession(agent.AgentSessionOptions{
		CWD: dir, Model: &model, StreamFn: streamFn, SessionManager: mgr, Settings: settings, ExtensionRegistry: reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { created.Session.Dispose() })
	sess = created.Session

	if err := sess.PromptSync(t.Context(), "/persistent start Keep going when armed"); err != nil {
		t.Fatalf("PromptSync: %v", err)
	}
	if streamCalls.Load() != 2 {
		t.Fatalf("expected round 2 to still run after /persistent arm, got streamCalls=%d", streamCalls.Load())
	}
	if got := stateFromBranch(mgr, DefaultConfig()); got.Status != StatusDone || !got.AutoRearm {
		t.Fatalf("state after arm + finish = %+v, want done with AutoRearm=true", got)
	}
}

func TestArmedToolModeReceivesGuidanceMessageOnFirstRound(t *testing.T) {
	var sawMessageGuidance bool
	streamFn := newScriptedStream(func(call int, req ai.Context) ai.AssistantMessage {
		if call == 1 {
			for _, m := range req.Messages {
				if u, ok := m.(*ai.UserMessage); ok {
					text := ""
					if u.Content.Text != nil {
						text = *u.Content.Text
					} else {
						for _, b := range u.Content.Blocks {
							if tc, ok := b.(*ai.TextContent); ok && tc != nil {
								text += tc.Text
							}
						}
					}
					if strings.Contains(text, "<persistent_mode>") && strings.Contains(text, "persistent_finish") {
						sawMessageGuidance = true
					}
				}
			}
			return ai.AssistantMessage{
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "tc-1", Name: "persistent_finish", Arguments: map[string]any{"summary": "Done on round 1"}},
				},
				StopReason: ai.StopReasonToolUse,
			}
		}
		return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "All done."}}}
	})

	dir := t.TempDir()
	settings, err := config.NewSettingsManager(dir, config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
	if err != nil {
		t.Fatal(err)
	}
	settings.SetPluginSetting("persistent", "armed", true)
	settings.SetPluginSetting("persistent", "defaultMaxRounds", 1)
	reg := extensions.NewRegistry(dir)
	if err := reg.Register("builtin:persistent", ExtensionWithOptions(Options{Settings: settings})); err != nil {
		t.Fatal(err)
	}
	mgr, err := sessionstore.InMemory(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Simulates a tool-mode session executor like claude-sessions that reads converted prompt messages.
	model := ai.Model{ID: "claude-sonnet", Provider: "claude-sessions", API: ai.APIAnthropicMessages}
	created, err := agent.NewAgentSession(agent.AgentSessionOptions{
		CWD: dir, Model: &model, StreamFn: streamFn, SessionManager: mgr, Settings: settings, ExtensionRegistry: reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { created.Session.Dispose() })

	if err := created.Session.PromptSync(t.Context(), "Quick task on armed Claude Sessions"); err != nil {
		t.Fatalf("PromptSync: %v", err)
	}
	if !sawMessageGuidance {
		t.Fatal("expected first armed tool-mode round to receive <persistent_mode> guidance via prompt message")
	}
	if got := stateFromBranch(mgr, DefaultConfig()); got.Status != StatusDone {
		t.Fatalf("state = %+v, want done", got)
	}
}
