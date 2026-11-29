package extension

import (
	"context"
	"errors"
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

type fakeModelRegistry struct {
	extensions.ModelRegistry
	models []ai.Model
}

func (f *fakeModelRegistry) Available(_ map[string]string) []ai.Model {
	return f.models
}

type fakeExtContext struct {
	extensions.Context
	model    *ai.Model
	registry extensions.ModelRegistry
}

func (f *fakeExtContext) Model() *ai.Model                        { return f.model }
func (f *fakeExtContext) ModelRegistry() extensions.ModelRegistry { return f.registry }

func okStream(text string) ai.AssistantMessageEventStream {
	msg := &ai.AssistantMessage{
		Content:    []ai.AssistantContentBlock{&ai.TextContent{Text: text}},
		StopReason: ai.StopReasonStop,
	}
	return func(yield func(ai.AssistantMessageEvent, error) bool) {
		yield(&ai.DoneEvent{Reason: ai.StopReasonStop, Message: msg}, nil)
	}
}

func TestCompactorSameProviderWithFailover(t *testing.T) {
	mkModel := func(prov ai.ProviderID, id string, cost float64) ai.Model {
		return ai.Model{
			ID:            id,
			API:           ai.APIOpenAICompletions,
			Provider:      prov,
			Type:          "chat",
			Input:         ai.InputModalities{ai.InputText},
			ContextWindow: 128000,
			MaxTokens:     8192,
			Cost:          ai.ModelCost{Input: cost, Output: cost},
		}
	}

	mA := mkModel("provA", "model-a-2.0", 0.10)
	mB := mkModel("provB", "model-b-2.0", 0.20)
	mC := mkModel("provC", "model-c-2.0", 0.30)

	extCtx := &fakeExtContext{
		model:    &mA,
		registry: &fakeModelRegistry{models: []ai.Model{mA, mB, mC}},
	}

	t.Run("stays on session provider when healthy", func(t *testing.T) {
		var mu sync.Mutex
		var order []ai.ProviderID
		sum := buildLazySummarizer(extCtx, func(_ context.Context, model *ai.Model, _ ai.Context, _ *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
			mu.Lock()
			order = append(order, model.Provider)
			mu.Unlock()
			return okStream("summary from " + string(model.Provider)), nil
		}, "")

		for i := 0; i < 4; i++ {
			out, err := sum(context.Background(), "sys", "user")
			if err != nil {
				t.Fatalf("call %d failed: %v", i, err)
			}
			if out != "summary from provA" {
				t.Fatalf("call %d: unexpected output %q", i, out)
			}
		}

		want := []ai.ProviderID{"provA", "provA", "provA", "provA"}
		if len(order) != len(want) {
			t.Fatalf("order=%v, want %v", order, want)
		}
		for i := range want {
			if order[i] != want[i] {
				t.Fatalf("order[%d]=%s, want %s (full: %v)", i, order[i], want[i], order)
			}
		}
	})

	t.Run("skips non-streamable provider permanently and uses provB consistently", func(t *testing.T) {
		var mu sync.Mutex
		attempts := make(map[ai.ProviderID]int)
		sum := buildLazySummarizer(extCtx, func(_ context.Context, model *ai.Model, _ ai.Context, _ *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
			mu.Lock()
			attempts[model.Provider]++
			mu.Unlock()
			if model.Provider == "provA" {
				return nil, errors.New("provider provA is unavailable for direct streaming")
			}
			return okStream("ok-" + string(model.Provider)), nil
		}, "")

		for i := 0; i < 4; i++ {
			out, err := sum(context.Background(), "sys", "user")
			if err != nil {
				t.Fatalf("call %d failed: %v", i, err)
			}
			if out != "ok-provB" {
				t.Fatalf("call %d: expected ok-provB, got %q", i, out)
			}
		}

		if attempts["provA"] != 1 {
			t.Fatalf("expected provA to be attempted exactly once before permanent skip, got %d", attempts["provA"])
		}
		if attempts["provB"] != 4 {
			t.Fatalf("expected all 4 calls to fail over consistently to provB, got attempts=%v", attempts)
		}
		if attempts["provC"] != 0 {
			t.Fatalf("expected provC not to be called while provB is healthy, got attempts=%v", attempts)
		}
	})

	t.Run("429 places provider on cooldown and fails over to provB", func(t *testing.T) {
		var mu sync.Mutex
		attempts := make(map[ai.ProviderID]int)
		sum := buildLazySummarizer(extCtx, func(_ context.Context, model *ai.Model, _ ai.Context, _ *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
			mu.Lock()
			attempts[model.Provider]++
			mu.Unlock()
			if model.Provider == "provA" {
				return nil, errors.New("HTTP 429 Too Many Requests")
			}
			return okStream("ok-" + string(model.Provider)), nil
		}, "")

		for i := 0; i < 4; i++ {
			out, err := sum(context.Background(), "sys", "user")
			if err != nil {
				t.Fatalf("call %d failed: %v", i, err)
			}
			if out != "ok-provB" {
				t.Fatalf("call %d: expected ok-provB, got %q", i, out)
			}
		}

		if attempts["provA"] != 1 {
			t.Fatalf("expected provA to be placed on cooldown after 1st 429, got %d attempts", attempts["provA"])
		}
		if attempts["provB"] != 4 {
			t.Fatalf("expected all 4 calls to fail over to provB during cooldown, got attempts=%v", attempts)
		}
		if attempts["provC"] != 0 {
			t.Fatalf("expected provC not to be called while provB is healthy, got attempts=%v", attempts)
		}
	})
}
