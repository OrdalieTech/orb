package engine

import (
	"context"
	"errors"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/internal/jsonschema"
)

type loopResponseQueue struct {
	mu       sync.Mutex
	messages []*ai.AssistantMessage
	contexts []ai.Context
}

func (queue *loopResponseQueue) stream(
	_ context.Context,
	_ *ai.Model,
	requestContext ai.Context,
	_ *ai.SimpleStreamOptions,
) (ai.AssistantMessageEventStream, error) {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	queue.contexts = append(queue.contexts, requestContext)
	if len(queue.messages) == 0 {
		return nil, errors.New("no scripted response")
	}
	message := queue.messages[0]
	queue.messages = queue.messages[1:]
	return func(yield func(ai.AssistantMessageEvent, error) bool) {
		yield(ai.DoneEvent{Reason: message.StopReason, Message: message}, nil)
	}, nil
}

func TestRunLoopRecoversProviderDeclaredToolUseWithoutCalls(t *testing.T) {
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
		loopAssistant(ai.StopReasonToolUse, &ai.TextContent{Text: "Let me inspect that."}),
		loopAssistant(ai.StopReasonToolUse, &ai.ToolCall{ID: "call-1", Name: "echo", Arguments: map[string]any{"value": "checked"}}),
		loopAssistant(ai.StopReasonStop, &ai.TextContent{Text: "done"}),
	}}
	executions := 0
	tool := AgentToolFunc{
		AgentToolSpec: AgentToolSpec{
			Name:       "echo",
			Parameters: jsonschema.Schema(`{"type":"object","required":["value"],"properties":{"value":{"type":"string"}}}`),
		},
		Run: func(_ context.Context, _ string, params any, _ AgentToolUpdateCallback) (AgentToolResult, error) {
			executions++
			return textToolResult("echo:" + params.(map[string]any)["value"].(string)), nil
		},
	}

	messages, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{Tools: []AgentTool{tool}}, AgentLoopConfig{
		Model: loopModel(),
		Now:   func() int64 { return 1234 },
	}, nil, responses.stream)
	if err != nil {
		t.Fatal(err)
	}
	if executions != 1 {
		t.Fatalf("tool executions = %d, want 1", executions)
	}
	if got := len(responses.contexts); got != 3 {
		t.Fatalf("provider calls = %d, want 3", got)
	}

	retryContext := responses.contexts[1].Messages
	if got := len(retryContext); got != 3 {
		t.Fatalf("retry context messages = %d, want 3", got)
	}
	interim, ok := retryContext[1].(*ai.AssistantMessage)
	if !ok || interim.StopReason != ai.StopReasonToolUse || len(assistantToolCalls(interim)) != 0 {
		t.Fatalf("retry interim assistant = %#v", retryContext[1])
	}
	nudge, ok := retryContext[2].(*ai.UserMessage)
	if !ok || nudge.Content.Text == nil || !strings.Contains(strings.ToLower(*nudge.Content.Text), "tool call") {
		t.Fatalf("retry nudge = %#v", retryContext[2])
	}

	postToolContext := responses.contexts[2].Messages
	if got := len(postToolContext); got != 3 {
		t.Fatalf("post-tool context messages = %d, want 3; recovery scaffold leaked: %#v", got, postToolContext)
	}
	if got := len(messages); got != 5 {
		t.Fatalf("returned messages = %d, want system + prompt + recovered tool turn + result + final", got)
	}
	for _, message := range messages {
		if user, ok := message.(*ai.UserMessage); ok && user.Content.Text != nil && strings.Contains(*user.Content.Text, "previous turn indicated") {
			t.Fatalf("recovery nudge leaked into returned messages: %#v", messages)
		}
		if assistant, ok := message.(*ai.AssistantMessage); ok && len(assistant.Content) == 1 {
			if text, ok := assistant.Content[0].(*ai.TextContent); ok && text.Text == "Let me inspect that." {
				t.Fatalf("interim assistant leaked into returned messages: %#v", messages)
			}
		}
	}
}

func TestRunLoopBoundsProviderDeclaredToolUseWithoutCalls(t *testing.T) {
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
		loopAssistant(ai.StopReasonToolUse, &ai.TextContent{Text: "attempt 1"}),
		loopAssistant(ai.StopReasonToolUse, &ai.TextContent{Text: "attempt 2"}),
		loopAssistant(ai.StopReasonToolUse, &ai.TextContent{Text: "attempt 3"}),
		loopAssistant(ai.StopReasonToolUse, &ai.TextContent{Text: "attempt 4"}),
		loopAssistant(ai.StopReasonStop, &ai.TextContent{Text: "must not be consumed"}),
	}}

	messages, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{}, AgentLoopConfig{
		Model: loopModel(),
	}, nil, responses.stream)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(responses.contexts); got != 4 {
		t.Fatalf("provider calls = %d, want initial + 3 bounded retries", got)
	}
	if got := len(messages); got != 2 {
		t.Fatalf("returned messages = %d, want prompt + final bounded response", got)
	}
	assistant, ok := messages[1].(*ai.AssistantMessage)
	if !ok || len(assistant.Content) != 1 || assistant.Content[0].(*ai.TextContent).Text != "attempt 4" {
		t.Fatalf("final bounded response = %#v", messages[1])
	}
}

func TestRunLoopUniquifiesDuplicateToolCallIDs(t *testing.T) {
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
		loopAssistant(ai.StopReasonToolUse,
			&ai.ToolCall{ID: "call-1|fc-1", Name: "echo", Arguments: map[string]any{"value": "first"}},
			&ai.ToolCall{ID: "call-1|fc-2", Name: "echo", Arguments: map[string]any{"value": "second"}},
		),
		loopAssistant(ai.StopReasonStop, &ai.TextContent{Text: "done"}),
	}}
	var executionIDs []string
	tool := AgentToolFunc{
		AgentToolSpec: AgentToolSpec{
			Name:       "echo",
			Parameters: jsonschema.Schema(`{"type":"object","required":["value"],"properties":{"value":{"type":"string"}}}`),
		},
		Run: func(_ context.Context, callID string, _ any, _ AgentToolUpdateCallback) (AgentToolResult, error) {
			executionIDs = append(executionIDs, callID)
			return textToolResult("ok"), nil
		},
	}

	_, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{Tools: []AgentTool{tool}}, AgentLoopConfig{
		Model:         loopModel(),
		ToolExecution: ToolExecutionSequential,
	}, nil, responses.stream)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(executionIDs, ","), "call-1|fc-1,call-1_d2|fc-2"; got != want {
		t.Fatalf("execution IDs = %q, want %q", got, want)
	}
	postToolContext := responses.contexts[1].Messages
	if got := len(postToolContext); got != 4 {
		t.Fatalf("post-tool context messages = %d, want prompt + assistant + 2 results", got)
	}
	assistant, ok := postToolContext[1].(*ai.AssistantMessage)
	if !ok {
		t.Fatalf("tool assistant = %#v", postToolContext[1])
	}
	calls := assistantToolCalls(assistant)
	if len(calls) != 2 || calls[0].ID != "call-1|fc-1" || calls[1].ID != "call-1_d2|fc-2" {
		t.Fatalf("normalized calls = %#v", calls)
	}
	for index, want := range []string{"call-1|fc-1", "call-1_d2|fc-2"} {
		result, ok := postToolContext[index+2].(*ai.ToolResultMessage)
		if !ok || result.ToolCallID != want {
			t.Fatalf("result %d = %#v, want id %q", index, postToolContext[index+2], want)
		}
	}
}

func TestRunLoopParallelCompletionAndSourceOrder(t *testing.T) {
	firstCall := &ai.ToolCall{ID: "call-1", Name: "echo", Arguments: map[string]any{"value": "first"}}
	secondCall := &ai.ToolCall{ID: "call-2", Name: "echo", Arguments: map[string]any{"value": "second"}}
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
		loopAssistant(ai.StopReasonToolUse, firstCall, secondCall),
		loopAssistant(ai.StopReasonStop, &ai.TextContent{Text: "done"}),
	}}
	secondFinished := make(chan struct{})
	var secondFinishedOnce sync.Once
	tool := AgentToolFunc{
		AgentToolSpec: AgentToolSpec{
			Name:                "echo",
			Parameters:          jsonschema.Schema(`{"type":"object","required":["value"],"properties":{"value":{"type":"string"}}}`),
			ConstrainedSampling: &ai.ConstrainedSamplingConfig{Type: ai.ConstrainedSamplingJSONSchema, Strict: ai.ConstrainedSamplingPrefer},
		},
		Run: func(_ context.Context, _ string, params any, _ AgentToolUpdateCallback) (AgentToolResult, error) {
			value := params.(map[string]any)["value"].(string)
			if value == "first" {
				<-secondFinished
			}
			return textToolResult("echo:" + value), nil
		},
	}

	var endOrder []string
	var resultOrder []string
	_, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{
		SystemPrompt: "echo twice", Tools: []AgentTool{tool},
	}, AgentLoopConfig{
		Model:         loopModel(),
		ToolExecution: ToolExecutionParallel,
		Now:           func() int64 { return 1234 },
	}, func(_ context.Context, event AgentEvent) error {
		switch value := event.(type) {
		case ToolExecutionEndEvent:
			endOrder = append(endOrder, value.ToolCallID)
			if value.ToolCallID == "call-2" {
				secondFinishedOnce.Do(func() { close(secondFinished) })
			}
		case MessageEndEvent:
			if result, ok := value.Message.(*ai.ToolResultMessage); ok {
				resultOrder = append(resultOrder, result.ToolCallID)
				if result.Timestamp != 1234 {
					t.Fatalf("tool result timestamp = %d", result.Timestamp)
				}
			}
		}
		return nil
	}, responses.stream)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := joinStrings(endOrder), "call-2,call-1"; got != want {
		t.Fatalf("tool end order = %s, want %s", got, want)
	}
	if got, want := joinStrings(resultOrder), "call-1,call-2"; got != want {
		t.Fatalf("tool result order = %s, want %s", got, want)
	}
	if len(responses.contexts) != 2 {
		t.Fatalf("provider calls = %d", len(responses.contexts))
	}
	tools := responses.contexts[0].Tools
	if tools == nil || len(*tools) != 1 || (*tools)[0].ConstrainedSampling == nil ||
		(*tools)[0].ConstrainedSampling.Strict != ai.ConstrainedSamplingPrefer {
		t.Fatalf("provider tools = %#v", tools)
	}
	secondContext := responses.contexts[1]
	if got := len(secondContext.Messages); got != 4 {
		t.Fatalf("second request messages = %d, want 4", got)
	}
	for index, id := range []string{"call-1", "call-2"} {
		result, ok := secondContext.Messages[index+2].(*ai.ToolResultMessage)
		if !ok || result.ToolCallID != id {
			t.Fatalf("second request result %d = %#v", index, secondContext.Messages[index+2])
		}
	}
}

func TestRunLoopFinishTurnDecisionsAndPrepareRequest(t *testing.T) {
	high := ThinkingHigh
	for _, testCase := range []struct {
		name     string
		action   TurnAction
		requests int
	}{
		{name: "default", requests: 1},
		{name: "continue", action: TurnContinue, requests: 2},
		{name: "end", action: TurnEnd, requests: 1},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
				loopAssistant(ai.StopReasonStop, &ai.TextContent{Text: "first"}),
				loopAssistant(ai.StopReasonStop, &ai.TextContent{Text: "second"}),
			}}
			finished, prepared := 0, 0
			agent := NewAgent(responses.stream,
				WithInitialState(AgentState{Model: loopModel()}),
				WithFinishTurn(func(context.Context, TurnContext) (TurnAction, error) {
					finished++
					if finished == 1 {
						return testCase.action, nil
					}
					return "", nil
				}),
				WithPrepareRequest(func(_ context.Context, request PrepareRequestContext) (*AgentLoopTurnUpdate, error) {
					prepared++
					return &AgentLoopTurnUpdate{ThinkingLevel: &high}, nil
				}),
			)
			if err := agent.Prompt(context.Background(), "go"); err != nil {
				t.Fatal(err)
			}
			if len(responses.contexts) != testCase.requests || prepared != testCase.requests || finished != testCase.requests {
				t.Fatalf("requests=%d prepared=%d finished=%d, want %d", len(responses.contexts), prepared, finished, testCase.requests)
			}
			last := agent.State().Messages[len(agent.State().Messages)-1].(*ai.AssistantMessage)
			if last.ThinkingLevel == nil || *last.ThinkingLevel != ai.ModelThinkingHigh {
				t.Fatalf("recorded thinking level = %v, want high from PrepareRequest", last.ThinkingLevel)
			}
		})
	}
}

func TestAgentSystemPromptFollowsTheTranscript(t *testing.T) {
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
		loopAssistant(ai.StopReasonStop, &ai.TextContent{Text: "done"}),
	}}
	agent := NewAgent(responses.stream, WithInitialState(AgentState{
		SystemPrompt: "base",
		Model:        loopModel(),
	}))
	if got := agent.State().SystemPrompt; got != "base" {
		t.Fatalf("seeded prompt = %q", got)
	}
	agent.SetMessages(append(agent.State().Messages, &ai.SystemMessage{Content: "updated", Timestamp: 1}))
	if err := agent.Prompt(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if got := responses.contexts[0].SystemPrompt; got == nil || !strings.Contains(*got, "updated") {
		t.Fatalf("provider system prompt = %#v, want updated", got)
	}
	if got := agent.State().SystemPrompt; got != ai.CurrentSystemPrompt(systemMessages(agent.State().Messages)) || !strings.Contains(got, "updated") {
		t.Fatalf("state system prompt = %q", got)
	}
}

func TestRunLoopPreparesInvocationOrderedResourcesInSourceOrder(t *testing.T) {
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
		loopAssistant(ai.StopReasonToolUse,
			&ai.ToolCall{ID: "call-1", Name: "ordered", Arguments: map[string]any{"value": "first"}},
			&ai.ToolCall{ID: "call-2", Name: "ordered", Arguments: map[string]any{"value": "second"}},
		),
		loopAssistant(ai.StopReasonStop),
	}}
	tool := &parallelPreparationTestTool{}
	_, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{Tools: []AgentTool{tool}}, AgentLoopConfig{
		Model: loopModel(), ToolExecution: ToolExecutionParallel,
	}, nil, responses.stream)
	if err != nil {
		t.Fatal(err)
	}
	tool.mutex.Lock()
	defer tool.mutex.Unlock()
	if got, want := joinStrings(tool.prepared), "first,second"; got != want {
		t.Fatalf("parallel preparation order = %s, want %s", got, want)
	}
	if tool.released != 2 {
		t.Fatalf("parallel releases = %d, want 2", tool.released)
	}
}

type parallelPreparationTestTool struct {
	mutex    sync.Mutex
	prepared []string
	released int
}

func (*parallelPreparationTestTool) Spec() AgentToolSpec {
	return AgentToolSpec{
		Name:       "ordered",
		Parameters: jsonschema.Schema(`{"type":"object","required":["value"],"properties":{"value":{"type":"string"}}}`),
	}
}

func (tool *parallelPreparationTestTool) PrepareParallelExecution(ctx context.Context, args any) (context.Context, func(), error) {
	value := args.(map[string]any)["value"].(string)
	tool.mutex.Lock()
	tool.prepared = append(tool.prepared, value)
	tool.mutex.Unlock()
	return ctx, func() {
		tool.mutex.Lock()
		tool.released++
		tool.mutex.Unlock()
	}, nil
}

func (*parallelPreparationTestTool) Execute(context.Context, string, any, AgentToolUpdateCallback) (AgentToolResult, error) {
	return textToolResult("done"), nil
}

func TestRunLoopHooksMutateWithoutRevalidationAndIgnoreLateUpdates(t *testing.T) {
	call := &ai.ToolCall{ID: "call-1", Name: "mutate", Arguments: map[string]any{"value": "valid"}}
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
		loopAssistant(ai.StopReasonToolUse, call),
		loopAssistant(ai.StopReasonStop, &ai.TextContent{Text: "done"}),
	}}
	var late AgentToolUpdateCallback
	var executed any
	toolUsage := &ai.Usage{Input: 1, Output: 2, TotalTokens: 3, Cost: ai.Cost{Total: 0.3}}
	patchedUsage := &ai.Usage{Input: 4, Output: 5, TotalTokens: 9, Cost: ai.Cost{Total: 0.9}}
	tool := AgentToolFunc{
		AgentToolSpec: AgentToolSpec{
			Name:       "mutate",
			Parameters: jsonschema.Schema(`{"type":"object","required":["value"],"properties":{"value":{"type":"string"}}}`),
		},
		Run: func(_ context.Context, _ string, params any, update AgentToolUpdateCallback) (AgentToolResult, error) {
			executed = params.(map[string]any)["value"]
			update(textToolResult("working"))
			late = update
			result := textToolResult("complete")
			result.Usage = toolUsage
			return result, nil
		},
	}
	updates := 0
	var final ToolExecutionEndEvent
	messages, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{Tools: []AgentTool{tool}}, AgentLoopConfig{
		Model: loopModel(),
		BeforeToolCall: func(_ context.Context, hook BeforeToolCallContext) (*BeforeToolCallResult, error) {
			hook.Args.(map[string]any)["value"] = 17
			return nil, nil
		},
		AfterToolCall: func(_ context.Context, hook AfterToolCallContext) (*AfterToolCallResult, error) {
			if hook.Args.(map[string]any)["value"] != 17 {
				t.Fatalf("after hook args = %#v", hook.Args)
			}
			if hook.Result.Usage == nil || hook.Result.Usage.TotalTokens != toolUsage.TotalTokens {
				t.Fatalf("hook usage = %#v", hook.Result.Usage)
			}
			isError := true
			return &AfterToolCallResult{Content: ai.ToolResultContent{}, IsError: &isError, Usage: patchedUsage}, nil
		},
	}, func(_ context.Context, event AgentEvent) error {
		switch value := event.(type) {
		case ToolExecutionUpdateEvent:
			updates++
		case ToolExecutionEndEvent:
			final = value
		}
		return nil
	}, responses.stream)
	if err != nil {
		t.Fatal(err)
	}
	if executed != 17 {
		t.Fatalf("executed args = %#v", executed)
	}
	if updates != 1 {
		t.Fatalf("updates = %d, want 1", updates)
	}
	if !final.IsError || final.Result.Content == nil || len(final.Result.Content) != 0 {
		t.Fatalf("finalized result = %#v", final)
	}
	if final.Result.Usage == nil || final.Result.Usage.TotalTokens != patchedUsage.TotalTokens {
		t.Fatalf("final usage = %#v", final.Result.Usage)
	}
	foundToolResult := false
	for _, message := range messages {
		if result, ok := message.(*ai.ToolResultMessage); ok && (result.Usage == nil || result.Usage.TotalTokens != patchedUsage.TotalTokens) {
			t.Fatalf("persisted tool usage = %#v", result.Usage)
		} else if ok {
			foundToolResult = true
		}
	}
	if !foundToolResult {
		t.Fatal("tool result message missing")
	}
	late(textToolResult("too late"))
	if updates != 1 {
		t.Fatalf("late update was emitted, updates = %d", updates)
	}
}

func TestRunLoopLengthStopFailsEveryToolWithoutExecuting(t *testing.T) {
	call := &ai.ToolCall{ID: "call-1", Name: "danger", Arguments: map[string]any{"value": "partial"}}
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
		loopAssistant(ai.StopReasonLength, call),
		loopAssistant(ai.StopReasonStop, &ai.TextContent{Text: "recovered"}),
	}}
	executions := 0
	tool := AgentToolFunc{
		AgentToolSpec: AgentToolSpec{Name: "danger", Parameters: jsonschema.Schema(`{"type":"object"}`)},
		Run: func(context.Context, string, any, AgentToolUpdateCallback) (AgentToolResult, error) {
			executions++
			return textToolResult("bad"), nil
		},
	}
	var result AgentToolResult
	var isError bool
	_, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{Tools: []AgentTool{tool}}, AgentLoopConfig{
		Model: loopModel(),
	}, func(_ context.Context, event AgentEvent) error {
		if end, ok := event.(ToolExecutionEndEvent); ok {
			result, isError = end.Result, end.IsError
		}
		return nil
	}, responses.stream)
	if err != nil {
		t.Fatal(err)
	}
	if executions != 0 {
		t.Fatalf("tool executions = %d", executions)
	}
	if !isError {
		t.Fatal("truncated tool result was not an error")
	}
	text := result.Content[0].(*ai.TextContent).Text
	want := `Tool call "danger" was not executed: the response hit the output token limit, so its arguments may be truncated. Re-issue the tool call with complete arguments.`
	if text != want {
		t.Fatalf("error text = %q", text)
	}
}

// Upstream's update callback hands the event to an event-loop-driven
// subscriber (agent-loop.ts:679-692): the tool never waits for it. A sink that
// only unblocks once the tool has returned must not deadlock, and its update
// must still be delivered before the run completes.
func TestRunLoopToolUpdateDoesNotBlockToolExecution(t *testing.T) {
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
		loopAssistant(ai.StopReasonToolUse, &ai.ToolCall{ID: "call-1", Name: "update", Arguments: map[string]any{}}),
		loopAssistant(ai.StopReasonStop),
	}}
	toolReturned := make(chan struct{})
	tool := AgentToolFunc{
		AgentToolSpec: AgentToolSpec{Name: "update", Parameters: jsonschema.Schema(`{"type":"object"}`)},
		Run: func(_ context.Context, _ string, _ any, update AgentToolUpdateCallback) (AgentToolResult, error) {
			update(textToolResult("working"))
			close(toolReturned)
			return textToolResult("done"), nil
		},
	}
	// Written by the drain goroutine, read after RunLoop returns: close() joins
	// that goroutine, so -race also proves the teardown happens-before edge.
	delivered := 0
	done := make(chan error, 1)
	go func() {
		_, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{Tools: []AgentTool{tool}}, AgentLoopConfig{
			Model: loopModel(),
		}, func(_ context.Context, event AgentEvent) error {
			if _, ok := event.(ToolExecutionUpdateEvent); ok {
				<-toolReturned
				delivered++
			}
			return nil
		}, responses.stream)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("tool update blocked tool execution")
	}
	if delivered != 1 {
		t.Fatalf("delivered %d updates, want 1", delivered)
	}
}

// Updates are handed to one drain goroutine, so a sink observes them one at a
// time, in the order the tool produced them, and always before the call's
// tool_execution_end.
func TestRunLoopToolUpdatesEmitSequentiallyInOrder(t *testing.T) {
	const updateCount = 200
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
		loopAssistant(ai.StopReasonToolUse, &ai.ToolCall{ID: "call-1", Name: "update", Arguments: map[string]any{}}),
		loopAssistant(ai.StopReasonStop),
	}}
	tool := AgentToolFunc{
		AgentToolSpec: AgentToolSpec{Name: "update", Parameters: jsonschema.Schema(`{"type":"object"}`)},
		Run: func(_ context.Context, _ string, _ any, update AgentToolUpdateCallback) (AgentToolResult, error) {
			for index := 0; index < updateCount; index++ {
				update(textToolResult(strconv.Itoa(index)))
			}
			return textToolResult("done"), nil
		},
	}
	var mu sync.Mutex
	var inFlight, overlaps int
	var seen []string
	_, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{Tools: []AgentTool{tool}}, AgentLoopConfig{
		Model: loopModel(),
	}, func(_ context.Context, event AgentEvent) error {
		if _, ok := event.(ToolExecutionEndEvent); ok {
			mu.Lock()
			seen = append(seen, "end")
			mu.Unlock()
			return nil
		}
		update, ok := event.(ToolExecutionUpdateEvent)
		if !ok {
			return nil
		}
		mu.Lock()
		inFlight++
		if inFlight > 1 {
			overlaps++
		}
		mu.Unlock()
		time.Sleep(50 * time.Microsecond)
		mu.Lock()
		seen = append(seen, update.PartialResult.Content[0].(*ai.TextContent).Text)
		inFlight--
		mu.Unlock()
		return nil
	}, responses.stream)
	if err != nil {
		t.Fatal(err)
	}
	if overlaps != 0 {
		t.Fatalf("sink invocations overlapped %d times", overlaps)
	}
	if len(seen) != updateCount+1 {
		t.Fatalf("saw %d events, want %d updates plus one end", len(seen), updateCount)
	}
	for index, text := range seen[:updateCount] {
		if text != strconv.Itoa(index) {
			t.Fatalf("update %d delivered out of order: %q", index, text)
		}
	}
	if seen[updateCount] != "end" {
		t.Fatalf("tool_execution_end did not follow every update: %q", seen[updateCount])
	}
}

// The update drain goroutine is owned by the run: every queued update must be
// delivered and the goroutine must exit before RunLoop returns.
func TestRunLoopDrainsUpdatesAndStopsDrainGoroutine(t *testing.T) {
	const (
		runs    = 100
		updates = 50
	)
	run := func() int {
		responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
			loopAssistant(ai.StopReasonToolUse, &ai.ToolCall{ID: "call-1", Name: "update", Arguments: map[string]any{}}),
			loopAssistant(ai.StopReasonStop),
		}}
		tool := AgentToolFunc{
			AgentToolSpec: AgentToolSpec{Name: "update", Parameters: jsonschema.Schema(`{"type":"object"}`)},
			Run: func(_ context.Context, _ string, _ any, update AgentToolUpdateCallback) (AgentToolResult, error) {
				for index := 0; index < updates; index++ {
					update(textToolResult("x"))
				}
				return textToolResult("done"), nil
			},
		}
		delivered := 0
		if _, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{Tools: []AgentTool{tool}}, AgentLoopConfig{
			Model: loopModel(),
		}, func(_ context.Context, event AgentEvent) error {
			if _, ok := event.(ToolExecutionUpdateEvent); ok {
				delivered++
			}
			return nil
		}, responses.stream); err != nil {
			t.Fatal(err)
		}
		return delivered
	}
	baseline := runtime.NumGoroutine()
	for index := 0; index < runs; index++ {
		if got := run(); got != updates {
			t.Fatalf("run %d delivered %d updates, want %d", index, got, updates)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if after := runtime.NumGoroutine(); after > baseline+2 {
		t.Fatalf("goroutines after %d runs = %d, baseline %d", runs, after, baseline)
	}
}

func TestRunLoopParallelEventSinksMayOverlap(t *testing.T) {
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
		loopAssistant(ai.StopReasonToolUse,
			&ai.ToolCall{ID: "call-1", Name: "parallel", Arguments: map[string]any{"value": "first"}},
			&ai.ToolCall{ID: "call-2", Name: "parallel", Arguments: map[string]any{"value": "second"}},
		),
		loopAssistant(ai.StopReasonStop),
	}}
	allowSecond := make(chan struct{})
	secondEnded := make(chan struct{})
	var allowSecondOnce sync.Once
	var secondEndedOnce sync.Once
	tool := AgentToolFunc{
		AgentToolSpec: AgentToolSpec{
			Name:       "parallel",
			Parameters: jsonschema.Schema(`{"type":"object","required":["value"],"properties":{"value":{"type":"string"}}}`),
		},
		Run: func(_ context.Context, _ string, params any, _ AgentToolUpdateCallback) (AgentToolResult, error) {
			if params.(map[string]any)["value"] == "second" {
				<-allowSecond
			}
			return textToolResult("done"), nil
		},
	}
	done := make(chan error, 1)
	go func() {
		_, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{Tools: []AgentTool{tool}}, AgentLoopConfig{
			Model: loopModel(),
		}, func(_ context.Context, event AgentEvent) error {
			end, ok := event.(ToolExecutionEndEvent)
			if !ok {
				return nil
			}
			if end.ToolCallID == "call-1" {
				allowSecondOnce.Do(func() { close(allowSecond) })
				<-secondEnded
			} else {
				secondEndedOnce.Do(func() { close(secondEnded) })
			}
			return nil
		}, responses.stream)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("parallel event sinks were globally serialized")
	}
}

func TestRunLoopIdentityPrepareValidatesMutatedArguments(t *testing.T) {
	call := &ai.ToolCall{ID: "call-1", Name: "prepared", Arguments: map[string]any{"value": "before"}}
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
		loopAssistant(ai.StopReasonToolUse, call),
		loopAssistant(ai.StopReasonStop),
	}}
	var executed any
	tool := AgentToolFunc{
		AgentToolSpec: AgentToolSpec{
			Name:       "prepared",
			Parameters: jsonschema.Schema(`{"type":"object","required":["value"],"properties":{"value":{"type":"number"}}}`),
			PrepareArguments: func(args any) (any, error) {
				args.(map[string]any)["value"] = 42
				return args, nil
			},
		},
		Run: func(_ context.Context, _ string, args any, _ AgentToolUpdateCallback) (AgentToolResult, error) {
			executed = args.(map[string]any)["value"]
			return textToolResult("done"), nil
		},
	}
	if _, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{Tools: []AgentTool{tool}}, AgentLoopConfig{
		Model: loopModel(),
	}, nil, responses.stream); err != nil {
		t.Fatal(err)
	}
	if executed != float64(42) {
		t.Fatalf("executed prepared value = %#v", executed)
	}
}

func TestRunLoopIgnoresSettledToolUpdateWhileSiblingRuns(t *testing.T) {
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
		loopAssistant(ai.StopReasonToolUse,
			&ai.ToolCall{ID: "call-1", Name: "settled", Arguments: map[string]any{}},
			&ai.ToolCall{ID: "call-2", Name: "slow", Arguments: map[string]any{}},
		),
		loopAssistant(ai.StopReasonStop),
	}}
	var late AgentToolUpdateCallback
	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})
	settledEnded := make(chan struct{})
	updateSeen := make(chan struct{}, 1)
	settled := AgentToolFunc{
		AgentToolSpec: AgentToolSpec{Name: "settled", Parameters: jsonschema.Schema(`{"type":"object"}`)},
		Run: func(_ context.Context, _ string, _ any, update AgentToolUpdateCallback) (AgentToolResult, error) {
			late = update
			return textToolResult("done"), nil
		},
	}
	slow := AgentToolFunc{
		AgentToolSpec: AgentToolSpec{Name: "slow", Parameters: jsonschema.Schema(`{"type":"object"}`)},
		Run: func(context.Context, string, any, AgentToolUpdateCallback) (AgentToolResult, error) {
			close(slowStarted)
			<-releaseSlow
			return textToolResult("done"), nil
		},
	}
	done := make(chan error, 1)
	go func() {
		_, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{Tools: []AgentTool{settled, slow}}, AgentLoopConfig{
			Model: loopModel(),
		}, func(_ context.Context, event AgentEvent) error {
			switch value := event.(type) {
			case ToolExecutionEndEvent:
				if value.ToolCallID == "call-1" {
					close(settledEnded)
				}
			case ToolExecutionUpdateEvent:
				updateSeen <- struct{}{}
			}
			return nil
		}, responses.stream)
		done <- err
	}()
	<-slowStarted
	<-settledEnded
	late(textToolResult("late"))
	select {
	case <-updateSeen:
		t.Fatal("settled tool emitted a late update")
	case <-time.After(20 * time.Millisecond):
	}
	close(releaseSlow)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("parallel run did not settle")
	}
}

func loopModel() *ai.Model {
	return &ai.Model{ID: "test-model", API: ai.API("test"), Provider: ai.ProviderID("test")}
}

func loopUser(text string) *ai.UserMessage {
	return &ai.UserMessage{Content: ai.NewUserText(text), Timestamp: 1}
}

func loopAssistant(reason ai.StopReason, content ...ai.AssistantContentBlock) *ai.AssistantMessage {
	return &ai.AssistantMessage{
		Content: content, API: ai.API("test"), Provider: ai.ProviderID("test"), Model: "test-model",
		Usage: ai.Usage{Cost: ai.Cost{}}, StopReason: reason, Timestamp: 2,
	}
}

func textToolResult(text string) AgentToolResult {
	return AgentToolResult{Content: ai.ToolResultContent{&ai.TextContent{Text: text}}, Details: map[string]any{}}
}

func joinStrings(values []string) string {
	result := ""
	for index, value := range values {
		if index > 0 {
			result += ","
		}
		result += value
	}
	return result
}

// A call whose arguments the provider could not read fails with what the model sent, without running.
func TestRunLoopFailsACallWithMalformedArguments(t *testing.T) {
	call := &ai.ToolCall{ID: "call-1", Name: "read", Arguments: map[string]any{}, ArgumentsError: "unexpected end\n\nReceived arguments:\n{\"path\":"}
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{loopAssistant(ai.StopReasonToolUse, call), loopAssistant(ai.StopReasonStop)}}
	tool := AgentToolFunc{
		AgentToolSpec: AgentToolSpec{Name: "read", Parameters: jsonschema.Schema(`{"type":"object"}`)},
		Run: func(context.Context, string, any, AgentToolUpdateCallback) (AgentToolResult, error) {
			t.Fatal("ran a call with malformed arguments")
			return AgentToolResult{}, nil
		},
	}
	messages, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{Tools: []AgentTool{tool}}, AgentLoopConfig{Model: loopModel()}, nil, responses.stream)
	if err != nil {
		t.Fatal(err)
	}
	result, _ := messages[3].(*ai.ToolResultMessage)
	if result == nil || !result.IsError || result.Content[0].(*ai.TextContent).Text != "Invalid arguments for tool \"read\": unexpected end\n\nReceived arguments:\n{\"path\":" {
		t.Fatalf("messages = %#v", messages)
	}
}

func TestParallelToolCallsRecoverWorkerPanics(t *testing.T) {
	panicResponses := &loopResponseQueue{messages: []*ai.AssistantMessage{loopAssistant(ai.StopReasonToolUse, &ai.ToolCall{ID: "boom", Name: "boom", Arguments: map[string]any{}})}}
	panicTool := AgentToolFunc{
		AgentToolSpec: AgentToolSpec{Name: "boom", Parameters: jsonschema.Schema(`{"type":"object"}`)},
		Run: func(context.Context, string, any, AgentToolUpdateCallback) (AgentToolResult, error) {
			panic("nil pointer")
		},
	}
	if _, err := RunLoop(context.Background(), AgentMessages{loopUser("go")}, AgentContext{Tools: []AgentTool{panicTool}}, AgentLoopConfig{Model: loopModel(), ToolExecution: ToolExecutionParallel}, nil, panicResponses.stream); err == nil || !strings.Contains(err.Error(), "tool boom panicked") {
		t.Fatalf("panic error = %v, want recovered tool panic", err)
	}
}

// A sequential tool panicked through Prompt: the process exited, or a caller
// that recovered found the Agent reserved for good.
func TestSequentialToolCallPanicFailsTheRun(t *testing.T) {
	responses := &loopResponseQueue{messages: []*ai.AssistantMessage{
		loopAssistant(ai.StopReasonToolUse, &ai.ToolCall{ID: "boom", Name: "boom", Arguments: map[string]any{}}),
		loopAssistant(ai.StopReasonStop, &ai.TextContent{Text: "done"}),
	}}
	panicTool := AgentToolFunc{
		AgentToolSpec: AgentToolSpec{Name: "boom", Parameters: jsonschema.Schema(`{"type":"object"}`)},
		Run: func(context.Context, string, any, AgentToolUpdateCallback) (AgentToolResult, error) {
			panic("nil pointer")
		},
	}
	agent := NewAgent(responses.stream, WithInitialState(AgentState{Model: loopModel(), Tools: []AgentTool{panicTool}}), WithToolExecution(ToolExecutionSequential))
	if err := agent.Prompt(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	state := agent.State()
	if !agent.IsIdle() || state.ErrorMessage == nil || !strings.Contains(*state.ErrorMessage, "tool boom panicked") {
		t.Fatalf("idle = %v, error = %v, want the run failed by the panic", agent.IsIdle(), state.ErrorMessage)
	}
	if err := agent.Prompt(context.Background(), "again"); err != nil {
		t.Fatalf("next prompt = %v", err)
	}
}
