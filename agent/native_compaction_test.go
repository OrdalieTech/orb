package agent

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OrdalieTech/orb/agent/config"
	sessionstore "github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
)

// A session executor compacts by its own command, whatever asks for it; what it recorded is the result.
func TestCompactGoesToTheSessionExecutor(t *testing.T) {
	root := t.TempDir()
	manager, err := sessionstore.InMemory(root)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := config.NewSettingsManager(root, config.WithAgentDir(filepath.Join(root, "agent")))
	if err != nil {
		t.Fatal(err)
	}
	var asked, failure string
	failed := ai.StopReasonError
	records, silent := true, false
	loop := func(ctx context.Context, prompts engine.AgentMessages, session engine.AgentContext, config engine.AgentLoopConfig, emit engine.EventSink) error {
		// An executor asks for the tools now on; Orb must not take that for a chance to compact.
		if _, err := config.PrepareNextTurn(ctx, engine.PrepareNextTurnContext{Context: &session}); err != nil {
			return err
		}
		asked = prompts[0].(*ai.UserMessage).Content.Blocks[0].(*ai.TextContent).Text
		if records && failure == "" {
			if _, err := manager.AppendCompaction("the summary", *manager.GetLeafID(), 1200); err != nil {
				return err
			}
		}
		if silent { // Claude Code answers a compaction it did with no message
			return errors.Join(emit(ctx, engine.AgentStartEvent{}), emit(ctx, engine.TurnStartEvent{}), emit(ctx, engine.MessageStartEvent{Message: prompts[0]}),
				emit(ctx, engine.MessageEndEvent{Message: prompts[0]}), emit(ctx, engine.AgentEndEvent{Messages: prompts}))
		}
		reply := &ai.AssistantMessage{Content: ai.AssistantContent{&ai.TextContent{Text: "ok"}}, StopReason: ai.StopReasonStop, Timestamp: 1}
		if failure != "" {
			reply.StopReason, reply.ErrorMessage = failed, &failure
		}
		for _, event := range []engine.AgentEvent{engine.AgentStartEvent{}, engine.TurnStartEvent{}, engine.MessageStartEvent{Message: prompts[0]}, engine.MessageEndEvent{Message: prompts[0]},
			engine.MessageStartEvent{Message: reply}, engine.MessageEndEvent{Message: reply}, engine.TurnEndEvent{Message: reply}, engine.AgentEndEvent{Messages: engine.AgentMessages{prompts[0], reply}}} {
			if err := emit(ctx, event); err != nil {
				return err
			}
		}
		return nil
	}
	model := ai.Model{ID: "native", API: "native", Provider: "native", ContextWindow: 1}
	created := engine.NewAgent(nil, engine.WithInitialState(engine.AgentState{Model: &model}), engine.WithSessionLoop(loop))
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{Agent: created, SessionManager: manager, Settings: settings,
		Complete: func(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
			t.Error("Orb summarized a conversation its executor compacts")
			return nil, errors.New("unexpected")
		}})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	long := ai.NewUserText(strings.Repeat("hello ", 30_000)) // more than Orb keeps of a conversation it compacts
	for range 2 {
		if _, err := manager.AppendMessage(&ai.UserMessage{Content: long, Timestamp: 1}); err != nil {
			t.Fatal(err)
		}
	}
	created.SetMessages(manager.ContextMessages())

	result, err := runtime.Compact(t.Context(), "keep the plan")
	if err != nil || result.Summary != "the summary" || result.TokensBefore != 1200 || asked != "/compact keep the plan" {
		t.Fatalf("asked %q, got %+v, %v", asked, result, err)
	}
	records = false
	if result, err = runtime.Compact(t.Context(), ""); err != nil || result.Summary != "" || asked != "/compact" {
		t.Fatalf("an executor that keeps its summary: asked %q, got %+v, %v", asked, result, err)
	}
	failure = "signed out"
	if _, err = runtime.Compact(t.Context(), ""); err == nil || err.Error() != "signed out" {
		t.Fatalf("a failed compaction gave %v", err)
	}
	failed, failure = ai.StopReasonAborted, "Request was aborted"
	if _, err = runtime.Compact(t.Context(), ""); !errors.Is(err, ErrCompactionCancelled) {
		t.Fatalf("a stopped compaction gave %v", err)
	}
	silent = true
	if _, err = runtime.Compact(t.Context(), ""); err != nil {
		t.Fatalf("the compaction after a stopped one gave %v", err)
	}
}
