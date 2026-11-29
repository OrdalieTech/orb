package extension

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/ai"
	memorysdk "github.com/OrdalieTech/orb/plugins/memory"
)

func TestExtensionConcurrentStress(t *testing.T) {
	ctx := context.Background()
	store := memorysdk.NewMemoryStore()

	api := newFakeExtAPI()
	factory := Extension(store, Options{
		Peer:      "stress",
		ViewBytes: memorysdk.MinViewBytes,
		Summarizer: func(_ context.Context, _, _ string) (string, error) {
			return "Stress summary.", nil
		},
	})
	if err := factory(api); err != nil {
		t.Fatal(err)
	}
	if _, err := api.emit(ctx, extensions.EventSessionStart, extensions.SessionStartEvent{}, nil); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				_, _ = api.emit(ctx, extensions.EventBeforeAgentStart, extensions.BeforeAgentStartEvent{
					SystemPrompt: "Base",
				}, nil)
				_, _ = api.emit(ctx, extensions.EventAgentEnd, extensions.AgentEndEvent{
					Messages: []any{
						&ai.UserMessage{Content: ai.NewUserText(fmt.Sprintf("g=%d i=%d", id, i))},
						&ai.AssistantMessage{Content: []ai.AssistantContentBlock{&ai.TextContent{Text: fmt.Sprintf("ack %d-%d", id, i)}}},
					},
				}, nil)
			}
		}(g)
	}
	wg.Wait()

	if _, err := api.emit(ctx, extensions.EventSessionShutdown, extensions.SessionShutdownEvent{}, nil); err != nil {
		t.Fatal(err)
	}
}
