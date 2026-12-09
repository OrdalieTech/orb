package antigravity

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	work "github.com/OrdalieTech/orb/plugins/activity"
)

// tortureACPServer extends fakeACPServer with controllable blocking, mid-turn crash
// with active tool calls, and spawn/close accounting for leak detection.
type tortureACPServer struct {
	mu            sync.Mutex
	sessions      map[string]bool
	resumedIDs    []string
	promptTexts   []string
	setConfigs    [][2]string
	spawns        atomic.Int32
	closes        atomic.Int32
	blockPrompt   chan struct{} // if non-nil, session/prompt blocks until closed or ctx done
	promptEntered chan struct{} // closed/sent when session/prompt starts
	crashMidTool  bool
	emitToolCall  bool
	usageUsed     int64
}

func (s *tortureACPServer) spawner() processSpawner {
	return func(ctx context.Context, _ string, _ []string, _ bool) (*acpProcess, error) {
		s.spawns.Add(1)
		c2sR, c2sW := io.Pipe()
		s2cR, s2cW := io.Pipe()
		go s.serve(ctx, c2sR, s2cW)
		var once sync.Once
		return &acpProcess{
			stdin:  c2sW,
			stdout: s2cR,
			close: func() error {
				once.Do(func() {
					s.closes.Add(1)
					_ = c2sW.Close()
					_ = s2cR.Close()
				})
				return nil
			},
		}, nil
	}
}

func (s *tortureACPServer) serve(ctx context.Context, r io.Reader, w io.WriteCloser) {
	defer func() { _ = w.Close() }()
	br := bufio.NewReader(r)
	var wmu sync.Mutex
	writeObj := func(v any) {
		b, _ := json.Marshal(v)
		b = append(b, '\n')
		wmu.Lock()
		_, _ = w.Write(b)
		wmu.Unlock()
	}

	for {
		line, err := readBoundedLine(br, maxRPCFrameBytes)
		if err != nil {
			return
		}
		var msg rpcMessage
		if json.Unmarshal(line, &msg) != nil {
			continue
		}
		switch msg.Method {
		case "initialize":
			writeObj(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result":  map[string]any{"protocolVersion": 1},
			})

		case "session/new":
			s.mu.Lock()
			if s.sessions == nil {
				s.sessions = map[string]bool{}
			}
			sid := fmt.Sprintf("agy-sess-%d", len(s.sessions)+1)
			s.sessions[sid] = true
			s.mu.Unlock()
			writeObj(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result": map[string]any{
					"sessionId": sid,
					"configOptions": []map[string]any{
						{
							"id":           "model",
							"category":     "model",
							"currentValue": "claude-opus-4-6-thinking",
							"options": []map[string]any{
								{"value": "claude-opus-4-6-thinking", "name": "Claude Opus 4.6 (Thinking)"},
							},
						},
						{
							"id":           "thought_level",
							"category":     "thought_level",
							"currentValue": "medium",
							"options": []map[string]any{
								{"value": "low", "name": "Low"},
								{"value": "medium", "name": "Medium"},
								{"value": "high", "name": "High"},
								{"value": "max", "name": "Max"},
							},
						},
					},
				},
			})

		case "session/resume":
			var p struct {
				SessionID string `json:"sessionId"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			s.mu.Lock()
			ok := s.sessions[p.SessionID]
			if ok {
				s.resumedIDs = append(s.resumedIDs, p.SessionID)
			}
			s.mu.Unlock()
			if !ok {
				writeObj(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"error":   map[string]any{"code": -32002, "message": "session not found"},
				})
				continue
			}
			writeObj(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result": map[string]any{
					"configOptions": []map[string]any{
						{
							"id":           "thought_level",
							"category":     "thought_level",
							"currentValue": "medium",
							"options": []map[string]any{
								{"value": "low", "name": "Low"},
								{"value": "medium", "name": "Medium"},
								{"value": "high", "name": "High"},
								{"value": "max", "name": "Max"},
							},
						},
					},
				},
			})

		case "session/set_config_option":
			var p struct {
				ConfigID string `json:"configId"`
				Value    string `json:"value"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			s.mu.Lock()
			s.setConfigs = append(s.setConfigs, [2]string{p.ConfigID, p.Value})
			s.mu.Unlock()
			writeObj(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result":  map[string]any{"configOptions": []any{}},
			})

		case "session/prompt":
			var p struct {
				SessionID string           `json:"sessionId"`
				Prompt    []acpPromptBlock `json:"prompt"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			var joined []string
			for _, b := range p.Prompt {
				if b.Type == "text" {
					joined = append(joined, b.Text)
				}
			}
			promptText := strings.Join(joined, "\n")
			s.mu.Lock()
			s.promptTexts = append(s.promptTexts, promptText)
			block := s.blockPrompt
			entered := s.promptEntered
			crash := s.crashMidTool
			emitTool := s.emitToolCall
			used := s.usageUsed
			s.mu.Unlock()

			if emitTool || crash {
				writeObj(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/update",
					"params": map[string]any{
						"sessionId": p.SessionID,
						"update": map[string]any{
							"sessionUpdate": "tool_call",
							"toolCallId":    "tc-torture-1",
							"name":          "run_command",
							"title":         "echo torture",
							"status":        "in_progress",
						},
					},
				})
			}

			if entered != nil {
				select {
				case entered <- struct{}{}:
				default:
				}
			}

			if crash {
				// Simulate sudden subprocess crash mid-tool!
				return
			}

			if block != nil {
				select {
				case <-block:
				case <-ctx.Done():
					return
				}
			}

			if emitTool {
				writeObj(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/update",
					"params": map[string]any{
						"sessionId": p.SessionID,
						"update": map[string]any{
							"sessionUpdate": "tool_call_update",
							"toolCallId":    "tc-torture-1",
							"status":        "completed",
							"rawOutput":     map[string]any{"output": "torture-ok"},
						},
					},
				})
			}

			writeObj(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": map[string]any{
					"sessionId": p.SessionID,
					"update": map[string]any{
						"sessionUpdate": "agent_message_chunk",
						"content":       map[string]any{"type": "text", "text": "agy-reply"},
					},
				},
			})

			if used > 0 {
				writeObj(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/update",
					"params": map[string]any{
						"sessionId": p.SessionID,
						"update": map[string]any{
							"sessionUpdate": "usage_update",
							"used":          used,
							"size":          200000,
						},
					},
				})
			}

			writeObj(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result":  map[string]any{"stopReason": "end_turn"},
			})

		case "session/cancel":
			// Handled via ctx cancellation / reset.

		case "session/close":
			writeObj(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result":  map[string]any{},
			})
		}
	}
}

// mockClaudeLoop simulates a claude-sessions SessionLoop with thinking tracking,
// custom entry persistence, and optional blocking for abort tests.
type mockClaudeLoop struct {
	mu           sync.Mutex
	manager      *session.SessionManager
	seenThinking []ai.ThinkingLevel
	seenHistory  []int
	blockCh      chan struct{}
	enteredCh    chan struct{}
}

func (m *mockClaudeLoop) loop(
	ctx context.Context,
	prompts engine.AgentMessages,
	agentCtx engine.AgentContext,
	config engine.AgentLoopConfig,
	emit engine.EventSink,
) error {
	_ = emit(ctx, engine.AgentStartEvent{})
	m.mu.Lock()
	if config.Reasoning != nil {
		m.seenThinking = append(m.seenThinking, *config.Reasoning)
	} else {
		m.seenThinking = append(m.seenThinking, "")
	}
	m.seenHistory = append(m.seenHistory, len(agentCtx.Messages))
	block := m.blockCh
	entered := m.enteredCh
	m.mu.Unlock()

	var generated engine.AgentMessages
	for _, p := range prompts {
		_ = emit(ctx, engine.MessageStartEvent{Message: p})
		_ = emit(ctx, engine.MessageEndEvent{Message: p})
		generated = append(generated, p)
	}
	_ = emit(ctx, engine.TurnStartEvent{})
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	reply := &ai.AssistantMessage{
		Content:    ai.AssistantContent{&ai.TextContent{Text: "claude-reply"}},
		API:        "claude-sessions",
		Provider:   "claude-sessions",
		Model:      config.Model.ID,
		StopReason: ai.StopReasonStop,
		Timestamp:  time.Now().UnixMilli(),
	}
	_ = emit(ctx, engine.MessageStartEvent{Message: reply})
	_ = emit(ctx, engine.MessageEndEvent{Message: reply})
	_ = emit(ctx, engine.TurnEndEvent{Message: reply})
	generated = append(generated, reply)
	if m.manager != nil {
		_, _ = m.manager.AppendCustomEntry("claude-sessions.state", map[string]any{"session_id": "claude-s1"})
	}
	_ = emit(ctx, engine.AgentEndEvent{Messages: generated})
	return nil
}

// fauxNativeStream simulates a native Orb LLM provider stream.
func fauxNativeStream(seenThinking *[]ai.ThinkingLevel, mu *sync.Mutex) engine.StreamFn {
	return func(ctx context.Context, model *ai.Model, llmCtx ai.Context, opts *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
		mu.Lock()
		if opts != nil && opts.Reasoning != nil {
			*seenThinking = append(*seenThinking, *opts.Reasoning)
		} else {
			*seenThinking = append(*seenThinking, "")
		}
		mu.Unlock()

		msg := &ai.AssistantMessage{
			Content:    ai.AssistantContent{&ai.TextContent{Text: "native-reply"}},
			API:        model.API,
			Provider:   model.Provider,
			Model:      model.ID,
			StopReason: ai.StopReasonStop,
			Timestamp:  time.Now().UnixMilli(),
		}
		return func(yield func(ai.AssistantMessageEvent, error) bool) {
			events := []ai.AssistantMessageEvent{
				ai.StartEvent{Partial: msg},
				ai.TextStartEvent{ContentIndex: 0, Partial: msg},
				ai.TextDeltaEvent{ContentIndex: 0, Delta: "native-reply", Partial: msg},
				ai.TextEndEvent{ContentIndex: 0, Content: "native-reply", Partial: msg},
				ai.DoneEvent{Reason: ai.StopReasonStop, Message: msg},
			}
			for _, ev := range events {
				if !yield(ev, nil) {
					return
				}
			}
		}, nil
	}
}

func persistMessagesToManager(ag *engine.Agent, mgr *session.SessionManager) func() {
	return ag.Subscribe(func(_ context.Context, ev engine.AgentEvent) error {
		if end, ok := ev.(engine.MessageEndEvent); ok && mgr != nil {
			_, _ = mgr.AppendMessage(end.Message)
		}
		return nil
	})
}

func TestTorture_ThreeWayExecutorSwitching_HandoffAndPersistence(t *testing.T) {
	dir := t.TempDir()
	mgr, err := session.Create(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := &tortureACPServer{usageUsed: 42000}

	driver, err := New(Options{
		Manager: mgr,
		CWD:     dir,
		spawn:   srv.spawner(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = driver.Close() }()

	claudeMock := &mockClaudeLoop{manager: mgr}
	var nativeMu sync.Mutex
	var nativeThinking []ai.ThinkingLevel

	agyModel := &ai.Model{ID: "claude-opus-4-6-thinking", Name: "Opus", API: Name, Provider: Name, Reasoning: true}
	claudeModel := &ai.Model{ID: "sonnet", Name: "Claude Sonnet", API: "claude-sessions", Provider: "claude-sessions", Reasoning: true}
	nativeModel := &ai.Model{ID: "gpt-5", Name: "GPT-5", API: ai.APIOpenAIResponses, Provider: ai.ProviderID("openai"), Reasoning: true}

	ag := engine.NewAgent(
		fauxNativeStream(&nativeThinking, &nativeMu),
		engine.WithInitialState(engine.AgentState{Model: agyModel, ThinkingLevel: engine.ThinkingXHigh}),
	)
	ag.SetSessionLoop(isAntigravityModel, driver.Loop)
	ag.SetSessionLoop(func(m *ai.Model) bool { return m != nil && m.Provider == "claude-sessions" }, claudeMock.loop)
	unsub := persistMessagesToManager(ag, mgr)
	defer unsub()

	ctx := context.Background()

	// 5 full round-trips: Antigravity -> Claude Sessions -> Native Orb
	for round := 1; round <= 5; round++ {
		// 1. Antigravity (xhigh -> ACP "max")
		ag.SetModel(agyModel)
		ag.SetThinkingLevel(engine.ThinkingXHigh)
		if err := ag.Prompt(ctx, fmt.Sprintf("agy-turn-%d", round)); err != nil {
			t.Fatalf("round %d agy prompt: %v", round, err)
		}

		// 2. Claude Sessions (high)
		ag.SetModel(claudeModel)
		ag.SetThinkingLevel(engine.ThinkingHigh)
		if err := ag.Prompt(ctx, fmt.Sprintf("claude-turn-%d", round)); err != nil {
			t.Fatalf("round %d claude prompt: %v", round, err)
		}

		// 3. Native Orb (medium)
		ag.SetModel(nativeModel)
		ag.SetThinkingLevel(engine.ThinkingMedium)
		if err := ag.Prompt(ctx, fmt.Sprintf("native-turn-%d", round)); err != nil {
			t.Fatalf("round %d native prompt: %v", round, err)
		}
	}

	// Verify <orb_session_handoff> NEVER duplicates or nests across 5 round trips!
	srv.mu.Lock()
	prompts := append([]string(nil), srv.promptTexts...)
	configs := append([][2]string(nil), srv.setConfigs...)
	srv.mu.Unlock()

	if len(prompts) != 5 {
		t.Fatalf("expected 5 agy prompts, got %d", len(prompts))
	}
	// Round 1 has no prior history -> 0 handoff blocks.
	if strings.Contains(prompts[0], "<orb_session_handoff>") {
		t.Fatalf("round 1 should not have handoff block: %q", prompts[0])
	}
	// Rounds 2..5 each have exactly ONE handoff block (never duplicated/nested).
	for i := 1; i < len(prompts); i++ {
		count := strings.Count(prompts[i], "<orb_session_handoff>")
		if count != 1 {
			t.Fatalf("round %d expected exactly 1 <orb_session_handoff>, got %d", i+1, count)
		}
		if !strings.Contains(prompts[i], fmt.Sprintf("native-turn-%d", i)) {
			t.Fatalf("round %d handoff missing prior native turn: %q", i+1, prompts[i])
		}
		if !strings.Contains(prompts[i], fmt.Sprintf("claude-turn-%d", i)) {
			t.Fatalf("round %d handoff missing prior claude turn: %q", i+1, prompts[i])
		}
	}

	// Verify thinking levels propagated to all 3 executors.
	foundMax := false
	for _, kv := range configs {
		if kv[0] == "thought_level" && kv[1] == "max" {
			foundMax = true
		}
	}
	if !foundMax {
		t.Fatalf("expected ACP thought_level=max for ThinkingXHigh, got %v", configs)
	}
	if len(claudeMock.seenThinking) != 5 || claudeMock.seenThinking[0] != ai.ThinkingHigh {
		t.Fatalf("expected claude thinking=high, got %v", claudeMock.seenThinking)
	}
	if len(nativeThinking) != 5 || nativeThinking[0] != ai.ThinkingMedium {
		t.Fatalf("expected native thinking=medium, got %v", nativeThinking)
	}

	// Verify JSONL file on disk is 100% valid pi-compatible JSONL and preserves custom entries.
	sessionFile := mgr.GetSessionFile()
	if sessionFile == "" {
		t.Fatal("expected persisted session file")
	}
	raw, err := os.ReadFile(sessionFile)
	if err != nil {
		t.Fatalf("read session JSONL: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 30 {
		t.Fatalf("expected >= 30 JSONL lines, got %d", len(lines))
	}
	var sawAgyState, sawAgyCtx, sawClaudeState bool
	for idx, line := range lines {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Fatalf("invalid JSONL at line %d: %v", idx+1, err)
		}
		if obj["type"] == "custom" {
			switch obj["customType"] {
			case customStateType:
				sawAgyState = true
			case customContextType:
				sawAgyCtx = true
			case "claude-sessions.state":
				sawClaudeState = true
			}
		}
	}
	if !sawAgyState || !sawAgyCtx || !sawClaudeState {
		t.Fatalf("missing custom entries: agyState=%v agyCtx=%v claudeState=%v", sawAgyState, sawAgyCtx, sawClaudeState)
	}

	// Reload session from disk and verify fresh Antigravity driver resumes cleanly!
	// First end on an Antigravity turn so Antigravity is the latest executor on disk.
	ag.SetModel(agyModel)
	if err := ag.Prompt(ctx, "agy-final-before-reload"); err != nil {
		t.Fatalf("agy final turn: %v", err)
	}

	reloadedMgr, err := session.Open(sessionFile, filepath.Dir(sessionFile))
	if err != nil {
		t.Fatalf("session.Open reload failed: %v", err)
	}
	reloadedMsgs := reloadedMgr.ContextMessages()
	if len(reloadedMsgs) == 0 {
		t.Fatal("reloaded session has 0 messages")
	}

	// Fresh Driver + fresh Agent resuming from disk on Antigravity -> MUST hit session/resume!
	driver2, err := New(Options{
		Manager: reloadedMgr,
		CWD:     dir,
		spawn:   srv.spawner(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = driver2.Close() }()

	ag2 := engine.NewAgent(
		fauxNativeStream(&nativeThinking, &nativeMu),
		engine.WithInitialState(engine.AgentState{
			Model:         agyModel,
			ThinkingLevel: engine.ThinkingLow,
			Messages:      reloadedMsgs,
		}),
	)
	ag2.SetSessionLoop(isAntigravityModel, driver2.Loop)
	unsub2 := persistMessagesToManager(ag2, reloadedMgr)
	defer unsub2()

	if err := ag2.Prompt(ctx, "agy-after-reload"); err != nil {
		t.Fatalf("reloaded agy prompt failed: %v", err)
	}
	srv.mu.Lock()
	resumed := append([]string(nil), srv.resumedIDs...)
	srv.mu.Unlock()
	if len(resumed) == 0 {
		t.Fatalf("expected session/resume on reload from disk, got 0 resumes")
	}
}

func TestTorture_MidTurnAbortAndCrash_SwitchToNativeAndRecover(t *testing.T) {
	dir := t.TempDir()
	mgr, err := session.Create(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := &tortureACPServer{
		blockPrompt:   make(chan struct{}),
		promptEntered: make(chan struct{}, 1),
		emitToolCall:  true,
	}

	var actMu sync.Mutex
	var activities []work.Record
	toolStarted := make(chan struct{}, 1)
	driver, err := New(Options{
		Manager: mgr,
		CWD:     dir,
		spawn:   srv.spawner(),
		Activity: func(rec work.Record) {
			actMu.Lock()
			activities = append(activities, rec)
			actMu.Unlock()
			if rec.State == work.Running {
				select {
				case toolStarted <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = driver.Close() }()

	var nativeMu sync.Mutex
	var nativeThinking []ai.ThinkingLevel
	agyModel := &ai.Model{ID: "claude-opus-4-6-thinking", Name: "Opus", API: Name, Provider: Name}
	nativeModel := &ai.Model{ID: "gpt-5", Name: "GPT-5", API: ai.APIOpenAIResponses, Provider: ai.ProviderID("openai")}

	ag := engine.NewAgent(
		fauxNativeStream(&nativeThinking, &nativeMu),
		engine.WithInitialState(engine.AgentState{Model: agyModel}),
	)
	ag.SetSessionLoop(isAntigravityModel, driver.Loop)

	// 1. Start a blocking Antigravity turn with an active tool call, then Abort mid-turn!
	errCh := make(chan error, 1)
	go func() {
		errCh <- ag.Prompt(context.Background(), "long-running-agy")
	}()

	select {
	case <-toolStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for agy tool call to start")
	}

	ag.Abort()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("aborted agy prompt returned unexpected error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for aborted agy prompt to finish")
	}

	if !ag.IsIdle() {
		t.Fatal("agent should be idle after mid-turn abort")
	}
	if len(ag.State().PendingToolCalls) != 0 {
		t.Fatalf("expected 0 pending tool calls after abort, got %d", len(ag.State().PendingToolCalls))
	}

	// Verify activity was cancelled cleanly.
	actMu.Lock()
	sawCancelled := false
	for _, r := range activities {
		if r.State == work.Cancelled {
			sawCancelled = true
		}
	}
	actMu.Unlock()
	if !sawCancelled {
		t.Fatalf("expected work.Cancelled activity on mid-turn abort, got %v", activities)
	}

	// 2. Immediately switch to Native Orb -> must succeed!
	ag.SetModel(nativeModel)
	if err := ag.Prompt(context.Background(), "native-after-abort"); err != nil {
		t.Fatalf("native prompt after agy abort failed: %v", err)
	}

	// 3. Switch back to Antigravity and simulate a mid-tool subprocess crash!
	srv.mu.Lock()
	srv.blockPrompt = nil
	srv.crashMidTool = true
	srv.mu.Unlock()

	ag.SetModel(agyModel)
	if err := ag.Prompt(context.Background(), "agy-will-crash"); err != nil {
		t.Fatalf("agy crash should be captured as assistant error message, got %v", err)
	}
	if !ag.IsIdle() {
		t.Fatal("agent should be idle after agy crash")
	}
	if len(ag.State().PendingToolCalls) != 0 {
		t.Fatalf("expected 0 pending tool calls after crash, got %d", len(ag.State().PendingToolCalls))
	}

	// 4. Switch to Native Orb after crash -> recover cleanly!
	ag.SetModel(nativeModel)
	if err := ag.Prompt(context.Background(), "native-recovery"); err != nil {
		t.Fatalf("native recovery prompt failed: %v", err)
	}

	// 5. Switch back to Antigravity (now healthy) -> respawns cleanly!
	srv.mu.Lock()
	srv.crashMidTool = false
	srv.emitToolCall = false
	srv.mu.Unlock()

	ag.SetModel(agyModel)
	if err := ag.Prompt(context.Background(), "agy-recovered"); err != nil {
		t.Fatalf("agy recovery prompt failed: %v", err)
	}

	_ = driver.Close()
	if srv.spawns.Load() != srv.closes.Load() {
		t.Fatalf("process leak: spawns=%d closes=%d", srv.spawns.Load(), srv.closes.Load())
	}
}

func TestTorture_MidTurnSteerAndFollowUp_OnAntigravity(t *testing.T) {
	dir := t.TempDir()
	mgr, err := session.Create(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	block := make(chan struct{})
	entered := make(chan struct{}, 4)
	srv := &tortureACPServer{
		blockPrompt:   block,
		promptEntered: entered,
	}

	driver, err := New(Options{
		Manager: mgr,
		CWD:     dir,
		spawn:   srv.spawner(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = driver.Close() }()

	agyModel := &ai.Model{ID: "claude-opus-4-6-thinking", Name: "Opus", API: Name, Provider: Name}
	ag := engine.NewAgent(nil, engine.WithInitialState(engine.AgentState{Model: agyModel}))
	ag.SetSessionLoop(isAntigravityModel, driver.Loop)

	done := make(chan error, 1)
	go func() {
		done <- ag.Prompt(context.Background(), "initial-turn")
	}()

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for initial turn")
	}

	// Queue both a steer and a follow-up while Antigravity is mid-turn.
	ag.Steer(&ai.UserMessage{Content: ai.NewUserContent(&ai.TextContent{Text: "steer-msg"}), Timestamp: time.Now().UnixMilli()})
	ag.FollowUp(&ai.UserMessage{Content: ai.NewUserContent(&ai.TextContent{Text: "followup-msg"}), Timestamp: time.Now().UnixMilli()})
	close(block)

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("prompt with steer+followup failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for steer+followup to complete")
	}

	srv.mu.Lock()
	got := append([]string(nil), srv.promptTexts...)
	srv.mu.Unlock()
	if len(got) != 3 {
		t.Fatalf("expected 3 prompts (initial + steer + followup), got %d: %v", len(got), got)
	}
	if !strings.Contains(got[0], "initial-turn") || !strings.Contains(got[1], "steer-msg") || !strings.Contains(got[2], "followup-msg") {
		t.Fatalf("unexpected prompt order: %v", got)
	}
}

func TestTorture_ClaudeMidTurnAbort_SwitchToNative(t *testing.T) {
	claudeMock := &mockClaudeLoop{
		blockCh:   make(chan struct{}),
		enteredCh: make(chan struct{}, 1),
	}
	var nativeMu sync.Mutex
	var nativeThinking []ai.ThinkingLevel

	claudeModel := &ai.Model{ID: "sonnet", Name: "Claude", API: "claude-sessions", Provider: "claude-sessions"}
	nativeModel := &ai.Model{ID: "gpt-5", Name: "GPT-5", API: ai.APIOpenAIResponses, Provider: ai.ProviderID("openai")}

	ag := engine.NewAgent(
		fauxNativeStream(&nativeThinking, &nativeMu),
		engine.WithInitialState(engine.AgentState{Model: claudeModel}),
	)
	ag.SetSessionLoop(func(m *ai.Model) bool { return m != nil && m.Provider == "claude-sessions" }, claudeMock.loop)

	errCh := make(chan error, 1)
	go func() {
		errCh <- ag.Prompt(context.Background(), "claude-blocking")
	}()

	select {
	case <-claudeMock.enteredCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for claude loop to start")
	}

	ag.Abort()
	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected error on claude abort: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for claude abort")
	}

	if !ag.IsIdle() {
		t.Fatal("agent should be idle after claude abort")
	}

	// Immediately switch to Native Orb -> must succeed!
	ag.SetModel(nativeModel)
	if err := ag.Prompt(context.Background(), "native-after-claude-abort"); err != nil {
		t.Fatalf("native prompt after claude abort failed: %v", err)
	}
}
