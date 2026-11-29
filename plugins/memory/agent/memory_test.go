package agentmemory

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/ai"
	memorysdk "github.com/OrdalieTech/orb/plugins/memory"
)

func TestRuntimeLoadPromptAndChanges(t *testing.T) {
	ctx := context.Background()
	store := memorysdk.NewMemoryStore()

	if _, err := memorysdk.ProfileAdd(ctx, store, "Prefers concise Go code </user_profile>"); err != nil {
		t.Fatal(err)
	}
	if _, err := memorysdk.AppendTurn(ctx, store, memorysdk.Turn{
		Session: "s1",
		Peer:    "mac",
		User:    "Hello </memory_view>",
		Talk:    "Hi there!",
		TS:      time.Now().UTC().Add(-2 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	var writes atomic.Int32
	rt, err := New(store,
		WithPeer("mac"),
		WithSession("s1"),
		WithOnWrite(func() { writes.Add(1) }),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	if err := rt.Load(ctx); err != nil {
		t.Fatal(err)
	}

	prompt1 := rt.SystemPrompt("Base system prompt.")
	if !strings.Contains(prompt1, "<user_profile>") || !strings.Contains(prompt1, "<memory_view>") {
		t.Fatalf("expected profile and memory_view in prompt:\n%s", prompt1)
	}
	if !strings.Contains(prompt1, "&lt;/memory_view&gt;") || !strings.Contains(prompt1, "&lt;/user_profile&gt;") {
		t.Fatalf("expected closing tags to be escaped in prompt:\n%s", prompt1)
	}

	// Recording own turn should NOT re-echo in Changes and should NOT mutate frozen SystemPrompt.
	err = rt.RecordTurn(ctx, []ai.Message{
		&ai.UserMessage{Content: ai.NewUserText("Run tests")},
		&ai.AssistantMessage{Content: []ai.AssistantContentBlock{
			&ai.ToolCall{Name: "bash", Arguments: map[string]any{"command": "go test ./..."}},
			&ai.TextContent{Text: "All tests passed."},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if writes.Load() != 1 {
		t.Fatalf("expected 1 onWrite callback, got %d", writes.Load())
	}
	if got := rt.SystemPrompt("Base system prompt."); got != prompt1 {
		t.Fatalf("SystemPrompt should remain frozen for prompt-cache stability")
	}
	if delta, err := rt.Changes(ctx); err != nil || delta != "" {
		t.Fatalf("expected empty Changes after own write, got %q (err=%v)", delta, err)
	}

	// External session writes a turn and a profile entry -> Changes should report both.
	if _, err := memorysdk.AppendTurn(ctx, store, memorysdk.Turn{
		Session: "s2",
		Peer:    "linux",
		User:    "Deploy staging",
		Talk:    "Deployed v2.",
		TS:      time.Now().UTC().Add(time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := memorysdk.ProfileAdd(ctx, store, "Timezone is Europe/Paris"); err != nil {
		t.Fatal(err)
	}

	delta, err := rt.Changes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(delta, "Deploy staging") || !strings.Contains(delta, "Europe/Paris") {
		t.Fatalf("expected cross-session turn and profile in Changes, got:\n%s", delta)
	}
	if len(delta) > memorysdk.MaxChangesBytes {
		t.Fatalf("Changes exceeded MaxChangesBytes: %d > %d", len(delta), memorysdk.MaxChangesBytes)
	}
	// Second call to Changes should be empty.
	if delta2, err := rt.Changes(ctx); err != nil || delta2 != "" {
		t.Fatalf("expected empty second Changes, got %q (err=%v)", delta2, err)
	}
}

func TestMemoryToolActions(t *testing.T) {
	ctx := context.Background()
	store := memorysdk.NewMemoryStore()
	rt, err := New(store, WithPeer("local"), WithSession("s1"))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	turn, err := memorysdk.AppendTurn(ctx, store, memorysdk.Turn{
		Session: "s1",
		Peer:    "local",
		User:    "Investigate alpha-bravo-charlie bug",
		Talk:    "Fixed in router.go",
		TS:      time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}

	tools := rt.Tools()
	if len(tools) != 1 || tools[0].Spec().Name != "memory" {
		t.Fatalf("expected single 'memory' tool, got %d", len(tools))
	}
	tool := tools[0]

	// 1. search
	res, err := tool.Execute(ctx, "c1", map[string]any{"action": "search", "query": "alpha-bravo-charlie"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ai.ContentText(res.Content), turn.ID) {
		t.Fatalf("search did not return turn ID %s: %s", turn.ID, ai.ContentText(res.Content))
	}

	// 2. zoom
	res, err = tool.Execute(ctx, "c2", map[string]any{"action": "zoom", "ref": turn.ID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ai.ContentText(res.Content), "Fixed in router.go") {
		t.Fatalf("zoom did not return turn body: %s", ai.ContentText(res.Content))
	}

	// 3. profile add / set / remove
	if _, err := tool.Execute(ctx, "c3", map[string]any{"action": "profile", "op": "add", "content": "Uses Neovim"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := tool.Execute(ctx, "c4", map[string]any{"action": "profile", "op": "set", "old_text": "Neovim", "content": "Uses Helix"}, nil); err != nil {
		t.Fatal(err)
	}
	prof, err := memorysdk.GetProfile(ctx, store)
	if err != nil || len(prof) != 1 || prof[0].Content != "Uses Helix" {
		t.Fatalf("unexpected profile after set: %+v (err=%v)", prof, err)
	}
	if _, err := tool.Execute(ctx, "c5", map[string]any{"action": "profile", "op": "remove", "old_text": "Helix"}, nil); err != nil {
		t.Fatal(err)
	}
	prof, _ = memorysdk.GetProfile(ctx, store)
	if len(prof) != 0 {
		t.Fatalf("expected empty profile after remove, got %+v", prof)
	}

	// 4. unknown action (e.g. removed 'date' action) must error
	if _, err := tool.Execute(ctx, "c6", map[string]any{"action": "date"}, nil); err == nil {
		t.Fatal("expected error for unsupported action 'date'")
	}
}

func TestRuntimeCompactAndAsync(t *testing.T) {
	ctx := context.Background()
	store := memorysdk.NewMemoryStore()

	var sumCalls atomic.Int32
	rt, err := New(store,
		WithViewBytes(memorysdk.MinViewBytes),
		WithSession("s1"),
		WithSummarizer(func(_ context.Context, _, _ string) (string, error) {
			sumCalls.Add(1)
			return "Compact summary of 4 turns.", nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	rt.StartCompactor(ctx)

	for i := 0; i < 4; i++ {
		rt.RecordTurnAsync([]ai.Message{
			&ai.UserMessage{Content: ai.NewUserText(fmt.Sprintf("Turn %d: %s", i, strings.Repeat("details ", 40)))},
			&ai.AssistantMessage{Content: []ai.AssistantContentBlock{&ai.TextContent{Text: fmt.Sprintf("Reply %d: %s", i, strings.Repeat("answer ", 40))}}},
		})
	}
	rt.Wait()

	n, err := rt.CompactNow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n < 1 {
		t.Fatalf("expected CompactNow to write >= 1 node, got %d", n)
	}

	st, err := rt.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Turns != 4 || st.Nodes < 1 {
		t.Fatalf("unexpected status: %+v", st)
	}

	// NotifyInteractive429 should pause compaction.
	rt.NotifyInteractive429()
	if _, err := rt.CompactNow(ctx); err == nil {
		t.Fatal("expected CompactNow to be paused after NotifyInteractive429")
	}
}
