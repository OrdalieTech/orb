package antigravity

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	work "github.com/OrdalieTech/orb/plugins/activity"
)

// fakeACPServer simulates the official `agy acp` binary over in-memory io.Pipe,
// so the entire protocol, tool streaming, permissions, handoff, and context tracking
// run deterministically on native Linux/macOS/Windows AND js/wasm AND wasip1/wasm!
type fakeACPServer struct {
	mu              sync.Mutex
	sessions        map[string]bool
	promptTexts     []string
	setConfigs      [][2]string
	askPermission   bool
	authRequired    bool
	crashOnPrompt   bool
	resumeFails     bool
	cancelled       bool
	emitToolCall    bool
	emitThought     bool
	usageUsed       int64
	permissionReply string
}

func (f *fakeACPServer) spawner() processSpawner {
	return func(ctx context.Context, _ string, _ []string, _ bool) (*acpProcess, error) {
		c2sR, c2sW := io.Pipe()
		s2cR, s2cW := io.Pipe()
		go f.serve(ctx, c2sR, s2cW)
		return &acpProcess{
			stdin:  c2sW,
			stdout: s2cR,
			close: func() error {
				_ = c2sW.Close()
				_ = s2cR.Close()
				return nil
			},
		}, nil
	}
}

func (f *fakeACPServer) serve(ctx context.Context, r io.Reader, w io.WriteCloser) {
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
	nextSrvID := 9000
	permReplies := map[int]chan json.RawMessage{}
	var pmu sync.Mutex

	for {
		line, err := readBoundedLine(br, maxRPCFrameBytes)
		if err != nil {
			return
		}
		var msg rpcMessage
		if json.Unmarshal(line, &msg) != nil {
			continue
		}
		// Reply to a server->client request (e.g. session/request_permission).
		if msg.Method == "" && len(msg.ID) > 0 {
			var rid int
			if json.Unmarshal(msg.ID, &rid) == nil {
				pmu.Lock()
				ch := permReplies[rid]
				delete(permReplies, rid)
				pmu.Unlock()
				if ch != nil {
					ch <- msg.Result
				}
			}
			continue
		}

		switch msg.Method {
		case "initialize":
			writeObj(map[string]any{
				"jsonrpc": "2.0", "id": msg.ID,
				"result": map[string]any{
					"protocolVersion": 1,
					"agentInfo":       map[string]any{"name": "Antigravity ACP Server", "version": "1.5.14-test"},
				},
			})

		case "session/new":
			f.mu.Lock()
			if f.authRequired {
				f.mu.Unlock()
				writeObj(map[string]any{
					"jsonrpc": "2.0", "id": msg.ID,
					"error": map[string]any{"code": -32000, "message": "Authentication required"},
				})
				continue
			}
			if f.sessions == nil {
				f.sessions = map[string]bool{}
			}
			sid := "agy-sess-" + string(rune('1'+len(f.sessions)))
			f.sessions[sid] = true
			f.mu.Unlock()
			writeObj(map[string]any{
				"jsonrpc": "2.0", "id": msg.ID,
				"result": map[string]any{
					"sessionId": sid,
					"models": map[string]any{
						"availableModels": []acpAvailableModel{
							{ModelID: "gemini-4-neon-low", Name: "Gemini 4 Neon (Low)"},
							{ModelID: "gemini-4-neon-medium", Name: "Gemini 4 Neon (Medium)"},
							{ModelID: "gemini-4-neon-high", Name: "Gemini 4 Neon (High)"},
							{ModelID: "gemini-4-neon-xhigh", Name: "Gemini 4 Neon (XHigh)"},
							{ModelID: "gemini-4-hydrogen-low", Name: "Gemini 4 Hydrogen (Low)"},
						},
					},
					"configOptions": []acpConfigOption{
						{
							ID: "model", Category: "model", CurrentValue: "gemini-4-carbon",
							Options: []acpSelectOption{
								{Value: "gemini-4-neon", Name: "Gemini 4 Neon"},
								{Value: "gemini-4-hydrogen", Name: "Gemini 4 Hydrogen"},
							},
						},
						{
							ID: "thought_level", Category: "thought_level", CurrentValue: "medium",
							Options: []acpSelectOption{
								{Value: "low", Name: "Low"},
								{Value: "medium", Name: "Medium"},
								{Value: "high", Name: "High"},
								{Value: "xhigh", Name: "XHigh"},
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
			f.mu.Lock()
			ok := !f.resumeFails && f.sessions[p.SessionID]
			f.mu.Unlock()
			if !ok {
				writeObj(map[string]any{
					"jsonrpc": "2.0", "id": msg.ID,
					"error": map[string]any{"code": -32002, "message": "session not found"},
				})
				continue
			}
			writeObj(map[string]any{
				"jsonrpc": "2.0", "id": msg.ID,
				"result": map[string]any{"sessionId": p.SessionID},
			})

		case "session/set_config_option":
			var p struct {
				ConfigID string `json:"configId"`
				Value    string `json:"value"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			f.mu.Lock()
			f.setConfigs = append(f.setConfigs, [2]string{p.ConfigID, p.Value})
			f.mu.Unlock()
			writeObj(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{}})

		case "session/cancel":
			f.mu.Lock()
			f.cancelled = true
			f.mu.Unlock()

		case "session/close":
			writeObj(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{}})

		case "session/prompt":
			var p struct {
				SessionID string           `json:"sessionId"`
				Prompt    []acpPromptBlock `json:"prompt"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			var combined []string
			for _, b := range p.Prompt {
				if b.Text != "" {
					combined = append(combined, b.Text)
				}
			}
			f.mu.Lock()
			f.promptTexts = append(f.promptTexts, strings.Join(combined, "\n"))
			crash := f.crashOnPrompt
			askPerm := f.askPermission
			doTool := f.emitToolCall
			doThought := f.emitThought
			used := f.usageUsed
			f.mu.Unlock()
			if crash {
				return // abrupt EOF crash
			}

			go func(reqID json.RawMessage, sid string) {
				if askPerm {
					pmu.Lock()
					nextSrvID++
					pid := nextSrvID
					ch := make(chan json.RawMessage, 1)
					permReplies[pid] = ch
					pmu.Unlock()
					writeObj(map[string]any{
						"jsonrpc": "2.0", "id": pid, "method": "session/request_permission",
						"params": map[string]any{
							"sessionId": sid,
							"toolCall":  map[string]any{"title": "Run shell command: echo hi", "name": "run_command"},
							"options": []map[string]any{
								{"optionId": "allow_once", "name": "Allow once", "kind": "allow_once"},
								{"optionId": "reject_once", "name": "Reject", "kind": "reject_once"},
							},
						},
					})
					select {
					case res := <-ch:
						f.mu.Lock()
						f.permissionReply = string(res)
						f.mu.Unlock()
					case <-ctx.Done():
						return
					}
				}
				if doThought {
					writeObj(map[string]any{
						"jsonrpc": "2.0", "method": "session/update",
						"params": map[string]any{
							"sessionId": sid,
							"update": map[string]any{
								"sessionUpdate": "agent_thought_chunk",
								"content":       map[string]any{"type": "text", "text": "checking workspace state"},
							},
						},
					})
				}
				if doTool {
					writeObj(map[string]any{
						"jsonrpc": "2.0", "method": "session/update",
						"params": map[string]any{
							"sessionId": sid,
							"update": map[string]any{
								"sessionUpdate": "tool_call",
								"toolCallId":    "tc-1",
								"name":          "run_command",
								"title":         "echo hi",
								"kind":          "execute",
								"status":        "in_progress",
								"args":          map[string]any{"CommandLine": "echo hi"},
							},
						},
					})
					writeObj(map[string]any{
						"jsonrpc": "2.0", "method": "session/update",
						"params": map[string]any{
							"sessionId": sid,
							"update": map[string]any{
								"sessionUpdate": "tool_call_update",
								"toolCallId":    "tc-1",
								"name":          "run_command",
								"status":        "completed",
								"rawOutput":     map[string]any{"output": "hi\n"},
							},
						},
					})
				}
				writeObj(map[string]any{
					"jsonrpc": "2.0", "method": "session/update",
					"params": map[string]any{
						"sessionId": sid,
						"update": map[string]any{
							"sessionUpdate": "agent_message_chunk",
							"content":       map[string]any{"type": "text", "text": "Antigravity reply OK"},
						},
					},
				})
				if used > 0 {
					writeObj(map[string]any{
						"jsonrpc": "2.0", "method": "session/update",
						"params": map[string]any{
							"sessionId": sid,
							"update": map[string]any{
								"sessionUpdate": "usage_update",
								"used":          used,
								"size":          DefaultContextWindow,
							},
						},
					})
				}
				writeObj(map[string]any{
					"jsonrpc": "2.0", "id": reqID,
					"result": map[string]any{
						"stopReason": "end_turn",
						"usage":      map[string]any{"inputTokens": 4200, "outputTokens": 48, "totalTokens": 4248},
					},
				})
			}(msg.ID, p.SessionID)
		}
	}
}

func TestParseACPModelsGroupsNeonTiers(t *testing.T) {
	cfgOpts := []acpConfigOption{
		{
			ID: "model", Category: "model",
			Options: []acpSelectOption{
				{Value: "gemini-4-neon", Name: "Gemini 4 Neon"},
				{Value: "gemini-4-carbon", Name: "Gemini 4 Carbon"},
			},
		},
		{
			ID: "thought_level", Category: "thought_level",
			Options: []acpSelectOption{{Value: "low"}, {Value: "medium"}, {Value: "high"}},
		},
	}
	avail := []acpAvailableModel{
		{ModelID: "gemini-4-neon-low", Name: "Gemini 4 Neon (Low)"},
		{ModelID: "gemini-4-neon-medium", Name: "Gemini 4 Neon (Medium)"},
		{ModelID: "gemini-4-neon-high", Name: "Gemini 4 Neon (High)"},
		{ModelID: "gemini-4-neon-xhigh", Name: "Gemini 4 Neon (XHigh)"},
	}
	models := parseACPModels(cfgOpts, avail)
	if len(models) != 2 || models[0].ID != "gemini-4-neon" {
		t.Fatalf("unexpected models: %+v", models)
	}
	if models[0].ThinkingLevelMap == nil || (*models[0].ThinkingLevelMap)[ai.ModelThinkingXHigh] == nil || *(*models[0].ThinkingLevelMap)[ai.ModelThinkingXHigh] != "xhigh" {
		t.Fatalf("gemini-4-neon missing xhigh tier: %+v", models[0].ThinkingLevelMap)
	}
	if (*models[1].ThinkingLevelMap)[ai.ModelThinkingXHigh] != nil {
		t.Fatalf("gemini-4-carbon should not advertise xhigh tier")
	}
}

func TestDriverStreamingToolsPermissionsContextAndHandoff(t *testing.T) {
	srv := &fakeACPServer{
		askPermission: true,
		emitToolCall:  true,
		emitThought:   true,
		usageUsed:     12840,
	}
	mgr, err := session.InMemory("/work")
	if err != nil {
		t.Fatal(err)
	}

	var activities []work.Record
	var discovered []ai.Model
	var askedTitle string

	driver, err := New(Options{
		Manager: mgr,
		CWD:     "/work",
		Ask: func(_ context.Context, title string, choices []string) (string, error) {
			askedTitle = title
			return choices[0], nil
		},
		Activity: func(rec work.Record) { activities = append(activities, rec) },
		OnModels: func(ms []ai.Model) { discovered = ms },
		spawn:    srv.spawner(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = driver.Close() }()

	// Prior Orb history (e.g. turns from Claude/GPT before switching to Antigravity).
	priorHistory := engine.AgentMessages{
		&ai.UserMessage{Content: ai.NewUserText("Previous turn on Claude")},
		&ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "We decided to use SQLite WAL."}}},
	}
	newPrompt := engine.AgentMessages{
		&ai.UserMessage{Content: ai.NewUserText("Now continue with Neon")},
	}
	neon := makeModel("gemini-4-neon", "Gemini 4 Neon", []string{"low", "medium", "high", "xhigh"})

	var events []engine.AgentEvent
	xhigh := ai.ThinkingXHigh
	if err := driver.Loop(
		context.Background(),
		newPrompt,
		engine.AgentContext{Messages: priorHistory},
		engine.AgentLoopConfig{Model: &neon, Reasoning: &xhigh},
		func(_ context.Context, ev engine.AgentEvent) error { events = append(events, ev); return nil },
	); err != nil {
		t.Fatalf("Loop failed: %v", err)
	}

	// Verify handoff preamble carried prior Orb history cleanly.
	srv.mu.Lock()
	if len(srv.promptTexts) != 1 || !strings.Contains(srv.promptTexts[0], "<orb_session_handoff>") || !strings.Contains(srv.promptTexts[0], "SQLite WAL") || !strings.Contains(srv.promptTexts[0], "Now continue with Neon") {
		t.Fatalf("expected portable handoff in prompt, got: %q", srv.promptTexts)
	}
	if !slices.Contains(srv.setConfigs, [2]string{"model", "gemini-4-neon"}) || !slices.Contains(srv.setConfigs, [2]string{"thought_level", "xhigh"}) {
		t.Fatalf("expected model + xhigh config updates, got: %+v", srv.setConfigs)
	}
	if !strings.Contains(srv.permissionReply, "allow_once") {
		t.Fatalf("permission reply = %q, want allow_once", srv.permissionReply)
	}
	srv.mu.Unlock()

	if askedTitle != "Run shell command: echo hi" {
		t.Fatalf("askedTitle = %q", askedTitle)
	}
	if len(discovered) < 2 {
		t.Fatalf("expected dynamic model discovery, got %+v", discovered)
	}
	if len(activities) < 2 {
		t.Fatalf("expected running + completed activity records, got %+v", activities)
	}

	// Verify exact context usage entry recorded on session branch.
	cu := antigravityContextUsage(mgr)
	if cu == nil || cu.Tokens == nil || *cu.Tokens != 12840 || int64(cu.ContextWindow) != DefaultContextWindow {
		t.Fatalf("unexpected context usage: %+v", cu)
	}

	// Verify pi-compatible AssistantMessage + ToolResultMessage emitted.
	var sawToolStart, sawToolEnd, sawAgentEnd bool
	for _, ev := range events {
		switch ev.(type) {
		case engine.ToolExecutionStartEvent:
			sawToolStart = true
		case engine.ToolExecutionEndEvent:
			sawToolEnd = true
		case engine.AgentEndEvent:
			sawAgentEnd = true
		}
	}
	if !sawToolStart || !sawToolEnd || !sawAgentEnd {
		t.Fatalf("missing expected events: toolStart=%v toolEnd=%v agentEnd=%v", sawToolStart, sawToolEnd, sawAgentEnd)
	}
}

func TestDriverGracefulFallbackOnAuthErrorAndCrash(t *testing.T) {
	// 1. Auth required returns clear actionable error without corrupting session.
	srv := &fakeACPServer{authRequired: true}
	driver, _ := New(Options{CWD: "/work", spawn: srv.spawner()})
	defer func() { _ = driver.Close() }()

	neon := DefaultModels()[0]
	var endMsg *ai.AssistantMessage
	err := driver.Loop(
		context.Background(),
		engine.AgentMessages{&ai.UserMessage{Content: ai.NewUserText("hi")}},
		engine.AgentContext{},
		engine.AgentLoopConfig{Model: &neon},
		func(_ context.Context, ev engine.AgentEvent) error {
			if te, ok := ev.(engine.TurnEndEvent); ok {
				if am, ok := te.Message.(*ai.AssistantMessage); ok {
					endMsg = am
				}
			}
			return nil
		},
	)
	if err != nil {
		t.Fatalf("Loop should report auth error as clean assistant error message, got %v", err)
	}
	if endMsg == nil || endMsg.StopReason != ai.StopReasonError || endMsg.ErrorMessage == nil || !strings.Contains(*endMsg.ErrorMessage, "agy acp --login") {
		t.Fatalf("expected actionable sign-in error, got %+v", endMsg)
	}

	// 2. Mid-turn subprocess crash resets cleanly so the next turn succeeds.
	srv2 := &fakeACPServer{crashOnPrompt: true}
	driver2, _ := New(Options{CWD: "/work", spawn: srv2.spawner()})
	defer func() { _ = driver2.Close() }()
	_ = driver2.Loop(context.Background(), engine.AgentMessages{&ai.UserMessage{Content: ai.NewUserText("first")}}, engine.AgentContext{}, engine.AgentLoopConfig{Model: &neon}, nil)

	srv2.mu.Lock()
	srv2.crashOnPrompt = false
	srv2.mu.Unlock()
	var okReply string
	_ = driver2.Loop(context.Background(), engine.AgentMessages{&ai.UserMessage{Content: ai.NewUserText("retry")}}, engine.AgentContext{}, engine.AgentLoopConfig{Model: &neon}, func(_ context.Context, ev engine.AgentEvent) error {
		if me, ok := ev.(engine.MessageEndEvent); ok {
			if am, ok := me.Message.(*ai.AssistantMessage); ok && am.StopReason == ai.StopReasonStop {
				okReply = summarizeAssistantMessage(*am)
			}
		}
		return nil
	})
	if !strings.Contains(okReply, "Antigravity reply OK") {
		t.Fatalf("expected clean recovery after crash, got %q", okReply)
	}
}

// TestLiveAgyACP runs against the real local `agy` CLI when ORB_TEST_LIVE_AGY=1 is set.
func TestLiveAgyACP(t *testing.T) {
	if os.Getenv("ORB_TEST_LIVE_AGY") != "1" {
		t.Skip("set ORB_TEST_LIVE_AGY=1 to run live agy acp test")
	}
	mgr, err := session.InMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	driver, err := New(Options{
		Manager:         mgr,
		CWD:             t.TempDir(),
		Env:             os.Environ(),
		SkipPermissions: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = driver.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	// Use fast Gemini 4 Hydrogen for deterministic quick live round-trip + Neon model check.
	hydrogen := makeModel("gemini-4-hydrogen", "Gemini 4 Hydrogen", []string{"low", "medium", "high"})
	low := ai.ThinkingLow
	var gotText string
	if err := driver.Loop(
		ctx,
		engine.AgentMessages{&ai.UserMessage{Content: ai.NewUserText("Reply with exactly: ORB_AGY_LIVE_VERIFIED")}},
		engine.AgentContext{},
		engine.AgentLoopConfig{Model: &hydrogen, Reasoning: &low},
		func(_ context.Context, ev engine.AgentEvent) error {
			if me, ok := ev.(engine.MessageEndEvent); ok {
				if am, ok := me.Message.(*ai.AssistantMessage); ok {
					gotText = summarizeAssistantMessage(*am)
				}
			}
			return nil
		},
	); err != nil {
		t.Fatalf("live Loop failed: %v", err)
	}
	if !strings.Contains(gotText, "ORB_AGY_LIVE_VERIFIED") {
		t.Fatalf("unexpected live reply: %q", gotText)
	}
	cu := antigravityContextUsage(mgr)
	if cu == nil || cu.Tokens == nil || *cu.Tokens <= 0 {
		t.Fatalf("expected real context usage from live agy acp, got %+v", cu)
	}
	t.Logf("LIVE agy acp verified: reply=%q tokens=%d window=%.0f (%.2f%%)", gotText, *cu.Tokens, cu.ContextWindow, *cu.Percent)
}

func TestBuildPromptBlocksForwardsCustomMessages(t *testing.T) {
	blocks := buildPromptBlocks(engine.AgentMessages{
		&ai.UserMessage{Content: ai.NewUserText("Fix the tests")},
		&harness.CustomMessage{Role: "custom", CustomType: "persistent:mode", Content: "<persistent_mode>Use <persistent_finish></persistent_mode>"},
	}, "")
	if len(blocks) != 2 {
		t.Fatalf("expected 2 prompt blocks, got %+v", blocks)
	}
	if blocks[0].Text != "Fix the tests" || !strings.Contains(blocks[1].Text, "<persistent_finish>") {
		t.Fatalf("unexpected blocks: %+v", blocks)
	}
}
