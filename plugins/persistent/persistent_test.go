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
		"defaultMaxRounds":     float64(20),
		"defaultMaxMinutes":    float64(45),
		"maxConsecutiveErrors": float64(5),
		"verifyTimeoutSeconds": float64(90),
	})
	if err != nil {
		t.Fatalf("FromSettings valid: %v", err)
	}
	if cfg.DefaultMaxRounds != 20 || cfg.DefaultMaxMinutes != 45 || cfg.MaxConsecutiveErrors != 5 || cfg.VerifyTimeoutSeconds != 90 {
		t.Fatalf("unexpected cfg: %+v", cfg)
	}
	if _, err := FromSettings(map[string]any{"defaultMaxRounds": float64(0)}); err == nil {
		t.Fatal("expected error for defaultMaxRounds=0")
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

func TestRestorePersistsPausedSnapshotForActiveRun(t *testing.T) {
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
	}
	if _, err := mgr.AppendCustomEntry(StateEntryType, active); err != nil {
		t.Fatal(err)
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

	// After restart restore, the latest persisted entry on the branch must be paused ("restarted").
	branch := mgr.GetBranch()
	var last RunState
	for i := len(branch) - 1; i >= 0; i-- {
		if branch[i].Type == "custom" && branch[i].CustomType == StateEntryType {
			if err := json.Unmarshal(branch[i].Data, &last); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if last.Status != StatusPaused || last.Reason != "restarted" {
		t.Fatalf("latest persisted snapshot = %+v, want paused (restarted)", last)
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
}

func TestPersistentStartToolHumanTurnOnlyAndBudgetClamping(t *testing.T) {
	var startResult string
	var secondStartErr string
	streamFn := newScriptedStream(func(call int, req ai.Context) ai.AssistantMessage {
		switch call {
		case 1:
			// Human turn: model calls persistent_start with over-limit budgets -> must succeed & clamp.
			return ai.AssistantMessage{
				StopReason: ai.StopReasonToolUse,
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "s1", Name: "persistent_start", Arguments: map[string]any{
						"objective":   "Fix flaky tests",
						"max_rounds":  999,
						"max_minutes": 999,
					}},
				},
			}
		case 2:
			for _, m := range req.Messages {
				if tr, ok := m.(*ai.ToolResultMessage); ok && tr.ToolCallID == "s1" {
					startResult = ai.ContentText(tr.Content)
				}
			}
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Round 1 progress."}}}
		case 3:
			// Round 2 (<persistent_round>): model attempts to call persistent_pause, then persistent_start (not human turn).
			return ai.AssistantMessage{
				StopReason: ai.StopReasonToolUse,
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "p1", Name: "persistent_pause", Arguments: map[string]any{"reason": "testing"}},
					&ai.ToolCall{ID: "s2", Name: "persistent_start", Arguments: map[string]any{"objective": "Hijack run"}},
				},
			}
		default:
			for _, m := range req.Messages {
				if tr, ok := m.(*ai.ToolResultMessage); ok && tr.ToolCallID == "s2" {
					secondStartErr = ai.ContentText(tr.Content)
				}
			}
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Paused."}}}
		}
	})

	dir := t.TempDir()
	settings, err := config.NewSettingsManager(dir, config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
	if err != nil {
		t.Fatal(err)
	}
	settings.SetPluginSetting("persistent", "defaultMaxRounds", 5)
	settings.SetPluginSetting("persistent", "defaultMaxMinutes", 15)
	reg := extensions.NewRegistry(dir)
	if err := reg.Register("builtin:persistent", ExtensionWithOptions(Options{Settings: settings})); err != nil {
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

	if err := created.Session.PromptSync(t.Context(), "Keep going in persistent mode until tests pass"); err != nil {
		t.Fatalf("PromptSync: %v", err)
	}
	if !strings.Contains(startResult, `"budget_clamped": true`) || !strings.Contains(startResult, `"max_rounds": 5,`) {
		t.Fatalf("expected clamped budget in persistent_start result, got: %s", startResult)
	}
	if !strings.Contains(secondStartErr, "direct human turn") {
		t.Fatalf("expected persistent_start on automated round to fail with direct human turn error, got: %q", secondStartErr)
	}
	got := stateFromBranch(mgr, DefaultConfig())
	if got.Status != StatusPaused || got.Objective != "Fix flaky tests" || got.MaxRounds != 5 || got.MaxMinutes != 15 {
		t.Fatalf("unexpected state = %+v", got)
	}
}

func TestPersistentResumeWaitAndStatusTools(t *testing.T) {
	var statusOut, waitOut string
	enteredWait := make(chan struct{})
	streamFn := newScriptedStream(func(call int, req ai.Context) ai.AssistantMessage {
		switch call {
		case 1:
			return ai.AssistantMessage{
				StopReason: ai.StopReasonToolUse,
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "st1", Name: "persistent_start", Arguments: map[string]any{"objective": "Watch CI"}},
					&ai.ToolCall{ID: "ps1", Name: "persistent_pause", Arguments: map[string]any{"reason": "break"}},
				},
			}
		case 2:
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Paused after start."}}}
		case 3:
			// Human turn resumes via persistent_resume, checks persistent_status, then waits.
			return ai.AssistantMessage{
				StopReason: ai.StopReasonToolUse,
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "rs1", Name: "persistent_resume", Arguments: map[string]any{}},
					&ai.ToolCall{ID: "q1", Name: "persistent_status", Arguments: map[string]any{}},
					&ai.ToolCall{ID: "w1", Name: "persistent_wait", Arguments: map[string]any{"seconds": 300, "reason": "CI build"}},
				},
			}
		default:
			for _, m := range req.Messages {
				if tr, ok := m.(*ai.ToolResultMessage); ok {
					switch tr.ToolCallID {
					case "q1":
						statusOut = ai.ContentText(tr.Content)
					case "w1":
						waitOut = ai.ContentText(tr.Content)
					}
				}
			}
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Stopped cleanly."}}}
		}
	})

	model := ai.Model{ID: "test-model", Provider: "anthropic", API: ai.APIAnthropicMessages}
	sess, mgr := newTestSession(t, model, streamFn, Options{PollStep: 20 * time.Millisecond})

	if err := sess.PromptSync(t.Context(), "Start watching CI and pause"); err != nil {
		t.Fatalf("PromptSync 1: %v", err)
	}
	if got := stateFromBranch(mgr, DefaultConfig()); got.Status != StatusPaused {
		t.Fatalf("state after pause = %+v, want paused", got)
	}

	// Resume on a human turn and stop while persistent_wait is sleeping.
	sess.Subscribe(func(ev any) {
		if ts, ok := ev.(engine.ToolExecutionStartEvent); ok && ts.ToolName == "persistent_wait" {
			select {
			case <-enteredWait:
			default:
				close(enteredWait)
			}
		}
	})
	done := make(chan error, 1)
	go func() {
		done <- sess.PromptSync(t.Context(), "Resume and wait for CI")
	}()
	<-enteredWait
	time.Sleep(30 * time.Millisecond)
	sess.ExtensionRunner().ExecuteCommand(t.Context(), "persistent", "stop done-early")

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("PromptSync 2: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("persistent_wait tool did not wake on /persistent stop")
	}
	if !strings.Contains(statusOut, `"status": "active"`) {
		t.Fatalf("expected active status from persistent_status, got: %s", statusOut)
	}
	if !strings.Contains(waitOut, `"woke": "stopped"`) {
		t.Fatalf("expected persistent_wait to wake with stopped, got: %s", waitOut)
	}
	if got := stateFromBranch(mgr, DefaultConfig()); got.Status != StatusStopped {
		t.Fatalf("final state = %+v, want stopped", got)
	}
}

func TestLaterPromptToolCallDoesNotReviveFinishedRun(t *testing.T) {
	var streamCalls atomic.Int32
	streamFn := newScriptedStream(func(call int, _ ai.Context) ai.AssistantMessage {
		streamCalls.Add(1)
		switch call {
		case 1:
			return ai.AssistantMessage{
				StopReason: ai.StopReasonToolUse,
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "f1", Name: "persistent_finish", Arguments: map[string]any{"summary": "All tests green"}},
				},
			}
		case 2:
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Finished."}}}
		case 3:
			// Unrelated follow-up prompt invokes a non-persistent tool; must NOT revive the finished run.
			return ai.AssistantMessage{
				StopReason: ai.StopReasonToolUse,
				Content: ai.AssistantContent{
					&ai.ToolCall{ID: "m1", Name: "dummy_tool", Arguments: map[string]any{}},
				},
			}
		default:
			return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Unrelated reply."}}}
		}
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
	if err := reg.Register("test:dummy", func(api extensions.API) error {
		api.RegisterTool(extensions.ToolDefinition{
			Name: "dummy_tool", Description: "dummy", Parameters: ai.JSONSchema(`{"type":"object"}`),
			Execute: func(context.Context, string, any, engine.AgentToolUpdateCallback, extensions.Context) (engine.AgentToolResult, error) {
				return engine.AgentToolResult{Content: ai.ToolResultContent{&ai.TextContent{Text: "ok"}}}, nil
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

	if err := created.Session.PromptSync(t.Context(), "/persistent start Ship feature"); err != nil {
		t.Fatalf("PromptSync 1: %v", err)
	}
	if err := created.Session.PromptSync(t.Context(), "Check something unrelated"); err != nil {
		t.Fatalf("PromptSync 2: %v", err)
	}
	if streamCalls.Load() != 4 {
		t.Fatalf("expected no persistent continuation after unrelated prompt, got streamCalls=%d", streamCalls.Load())
	}
	if got := stateFromBranch(mgr, DefaultConfig()); got.Status != StatusDone || got.Summary != "All tests green" {
		t.Fatalf("finished state was modified by later prompt: %+v", got)
	}
}

func TestOperatorPauseAndStopRevokeHumanTurnAuthorization(t *testing.T) {
	for _, tc := range []struct {
		opCmd      string
		toolName   string
		toolArgs   map[string]any
		wantStatus Status
	}{
		{opCmd: "pause", toolName: "persistent_resume", toolArgs: map[string]any{}, wantStatus: StatusPaused},
		{opCmd: "stop", toolName: "persistent_start", toolArgs: map[string]any{"objective": "Unauthorized restart"}, wantStatus: StatusStopped},
	} {
		t.Run(tc.opCmd, func(t *testing.T) {
			inTurn := make(chan struct{})
			release := make(chan struct{})
			var toolErrText string
			streamFn := newScriptedStream(func(call int, req ai.Context) ai.AssistantMessage {
				switch call {
				case 1:
					return ai.AssistantMessage{
						StopReason: ai.StopReasonToolUse,
						Content: ai.AssistantContent{
							&ai.ToolCall{ID: "s1", Name: "persistent_start", Arguments: map[string]any{"objective": "Initial task"}},
						},
					}
				case 2:
					// Model pauses cleanly after start? No, return text to leave active; wait in call 2 while operator pauses/stops.
					close(inTurn)
					<-release
					return ai.AssistantMessage{
						StopReason: ai.StopReasonToolUse,
						Content: ai.AssistantContent{
							&ai.ToolCall{ID: "x1", Name: tc.toolName, Arguments: tc.toolArgs},
						},
					}
				default:
					for _, m := range req.Messages {
						if tr, ok := m.(*ai.ToolResultMessage); ok && tr.ToolCallID == "x1" {
							toolErrText = ai.ContentText(tr.Content)
						}
					}
					return ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "Done."}}}
				}
			})

			model := ai.Model{ID: "test-model", Provider: "anthropic", API: ai.APIAnthropicMessages}
			sess, mgr := newTestSession(t, model, streamFn, Options{})

			done := make(chan error, 1)
			go func() {
				done <- sess.PromptSync(t.Context(), "Start working in persistent mode")
			}()
			<-inTurn
			sess.ExtensionRunner().ExecuteCommand(t.Context(), "persistent", tc.opCmd)
			close(release)
			if err := <-done; err != nil {
				t.Fatalf("PromptSync: %v", err)
			}
			if !strings.Contains(toolErrText, "direct human turn") {
				t.Fatalf("expected %s to fail after /persistent %s, got: %q", tc.toolName, tc.opCmd, toolErrText)
			}
			if got := stateFromBranch(mgr, DefaultConfig()); got.Status != tc.wantStatus {
				t.Fatalf("state after /persistent %s = %+v, want %q", tc.opCmd, got, tc.wantStatus)
			}
		})
	}
}
