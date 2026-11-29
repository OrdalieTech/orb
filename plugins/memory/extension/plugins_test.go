package extension

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/ai"
	memorysdk "github.com/OrdalieTech/orb/plugins/memory"
)

type fakeExtAPI struct {
	extensions.API
	mu       sync.Mutex
	tools    map[string]extensions.ToolDefinition
	commands map[string]extensions.Command
	handlers map[extensions.EventType][]extensions.Handler
}

func newFakeExtAPI() *fakeExtAPI {
	return &fakeExtAPI{
		tools:    make(map[string]extensions.ToolDefinition),
		commands: make(map[string]extensions.Command),
		handlers: make(map[extensions.EventType][]extensions.Handler),
	}
}

func (f *fakeExtAPI) RegisterTool(def extensions.ToolDefinition) {
	f.mu.Lock()
	f.tools[def.Name] = def
	f.mu.Unlock()
}

func (f *fakeExtAPI) RegisterCommand(name string, cmd extensions.Command) {
	f.mu.Lock()
	f.commands[name] = cmd
	f.mu.Unlock()
}

func (f *fakeExtAPI) On(eventType extensions.EventType, handler extensions.Handler) {
	f.mu.Lock()
	f.handlers[eventType] = append(f.handlers[eventType], handler)
	f.mu.Unlock()
}

func (f *fakeExtAPI) emit(ctx context.Context, et extensions.EventType, ev extensions.Event, ec extensions.Context) (any, error) {
	f.mu.Lock()
	hs := append([]extensions.Handler(nil), f.handlers[et]...)
	f.mu.Unlock()
	var last any
	for _, h := range hs {
		res, err := h(ctx, ev, ec)
		if err != nil {
			return nil, err
		}
		if res != nil {
			last = res
		}
	}
	return last, nil
}

func TestExtensionLifecycleAndCommands(t *testing.T) {
	ctx := context.Background()
	store := memorysdk.NewMemoryStore()

	if _, err := memorysdk.ProfileAdd(ctx, store, "Likes fast tests"); err != nil {
		t.Fatal(err)
	}

	var sumCalls atomic.Int32
	api := newFakeExtAPI()
	factory := Extension(store, Options{
		Peer:      "mac",
		ViewBytes: memorysdk.MinViewBytes,
		Summarizer: func(_ context.Context, _, _ string) (string, error) {
			sumCalls.Add(1)
			return "Summary of conversation turns.", nil
		},
	})
	if err := factory(api); err != nil {
		t.Fatal(err)
	}

	if _, ok := api.tools["memory"]; !ok {
		t.Fatal("expected 'memory' tool to be registered")
	}
	cmd, ok := api.commands["memory"]
	if !ok {
		t.Fatal("expected '/memory' command to be registered")
	}

	// SessionStart loads view & starts compactor.
	if _, err := api.emit(ctx, extensions.EventSessionStart, extensions.SessionStartEvent{}, nil); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = api.emit(ctx, extensions.EventSessionShutdown, extensions.SessionShutdownEvent{}, nil)
	}()

	// BeforeAgentStart injects frozen profile.
	res, err := api.emit(ctx, extensions.EventBeforeAgentStart, extensions.BeforeAgentStartEvent{
		SystemPrompt: "Base prompt",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	bas, ok := res.(extensions.BeforeAgentStartResult)
	if !ok || bas.SystemPrompt == nil || !strings.Contains(*bas.SystemPrompt, "Likes fast tests") {
		t.Fatalf("expected system prompt to include profile, got %+v", res)
	}

	// AgentEnd records turn asynchronously.
	if _, err := api.emit(ctx, extensions.EventAgentEnd, extensions.AgentEndEvent{
		Messages: []any{
			&ai.UserMessage{Content: ai.NewUserText("What is the status?")},
			&ai.AssistantMessage{Content: []ai.AssistantContentBlock{&ai.TextContent{Text: "Everything is green."}}},
		},
	}, nil); err != nil {
		t.Fatal(err)
	}

	// Wait briefly for async turn recording.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		turns, _ := memorysdk.RecentTurns(ctx, store, 10)
		if len(turns) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	turns, err := memorysdk.RecentTurns(ctx, store, 10)
	if err != nil || len(turns) != 1 {
		t.Fatalf("expected 1 recorded turn, got %d (err=%v)", len(turns), err)
	}

	// /memory status, view, search, zoom commands should succeed.
	if err := cmd.Handler(ctx, "status", nil); err != nil {
		t.Fatalf("/memory status failed: %v", err)
	}
	if err := cmd.Handler(ctx, "view", nil); err != nil {
		t.Fatalf("/memory view failed: %v", err)
	}
	if err := cmd.Handler(ctx, "search green", nil); err != nil {
		t.Fatalf("/memory search failed: %v", err)
	}
	if err := cmd.Handler(ctx, "zoom "+turns[0].ID, nil); err != nil {
		t.Fatalf("/memory zoom failed: %v", err)
	}

	// 429 error on AgentEnd should pause compaction.
	err429 := "HTTP 429 Too Many Requests"
	if _, err := api.emit(ctx, extensions.EventAgentEnd, extensions.AgentEndEvent{
		Messages: []any{
			&ai.UserMessage{Content: ai.NewUserText("retry")},
			&ai.AssistantMessage{ErrorMessage: &err429},
		},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Handler(ctx, "compact", nil); err == nil {
		t.Fatal("expected /memory compact to report paused after 429")
	}
}
