package agentmemory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/ai"
	memorysdk "github.com/OrdalieTech/orb/plugins/memory"
)

func turnMessages(user, reply string) []ai.Message {
	return []ai.Message{
		&ai.UserMessage{Content: ai.NewUserText(user)},
		&ai.AssistantMessage{Content: []ai.AssistantContentBlock{&ai.TextContent{Text: reply}}},
	}
}

func TestChangesReportsTurnsWrittenWhileOwnTurnRan(t *testing.T) {
	ctx := context.Background()
	store := memorysdk.NewMemoryStore()
	rt, err := New(store, WithSession("tui"), WithPeer("mac"))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if err := rt.Load(ctx); err != nil {
		t.Fatal(err)
	}
	// Another session of the agent ends a turn while this session's turn is still running...
	if _, err := memorysdk.AppendTurn(ctx, store, memorysdk.Turn{Session: "buzz", Peer: "mac", User: "ship the buzz fix", TS: time.Now().UTC().Add(-time.Second)}); err != nil {
		t.Fatal(err)
	}
	// ...and this session's own turn ends after it.
	if err := rt.RecordTurn(ctx, turnMessages("own question", "own answer")); err != nil {
		t.Fatal(err)
	}
	delta, err := rt.Changes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(delta, "\n\n<memory_changes>\n") || !strings.HasSuffix(delta, "\n</memory_changes>") {
		t.Fatalf("Changes = %q; want leading blank line + <memory_changes> wrapper so merged user turns stay separated", delta)
	}
	if !strings.Contains(delta, "ship the buzz fix") || strings.Contains(delta, "own question") {
		t.Fatalf("Changes = %q; want the other session's turn and not this session's own", delta)
	}
	if delta, err := rt.Changes(ctx); err != nil || delta != "" {
		t.Fatalf("second Changes = %q, %v", delta, err)
	}
}

func TestChangesToleratesLateAndFutureDatedPeerTurns(t *testing.T) {
	ctx := context.Background()
	store := memorysdk.NewMemoryStore()
	rt, err := New(store, WithSession("tui"), WithPeer("mac"))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if err := rt.Load(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := rt.RecordTurn(ctx, turnMessages("local turn", "ok")); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Changes(ctx); err != nil {
		t.Fatal(err)
	}
	// A phone's turn from two minutes ago reaches this device after the local turn, and a device
	// whose clock runs three hours ahead shares one too.
	shared := memorysdk.Shared{Store: store}
	late := memorysdk.Turn{ID: memorysdk.NewTurnKey(now.Add(-2*time.Minute), "phone"), Session: "phone", Peer: "phone", User: "late phone turn", TS: now.Add(-2 * time.Minute)}
	ahead := memorysdk.Turn{ID: memorysdk.NewTurnKey(now.Add(3*time.Hour), "fedora"), Session: "fedora", Peer: "fedora", User: "turn from the future", TS: now.Add(3 * time.Hour)}
	incoming := map[string][]byte{}
	for _, tu := range []memorysdk.Turn{late, ahead} {
		raw := fmt.Sprintf(`{"v":2,"turn":{"id":%q,"session":%q,"peer":%q,"user":%q,"ts":%q}}`, tu.ID, tu.Session, tu.Peer, tu.User, tu.TS.Format(time.RFC3339Nano))
		incoming[tu.ID] = []byte(raw)
	}
	if err := mergeRaw(ctx, shared, incoming); err != nil {
		t.Fatal(err)
	}
	delta, err := rt.Changes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(delta, "late phone turn") || strings.Contains(delta, "turn from the future") {
		t.Fatalf("Changes = %q; want the late turn, and the future-dated one held back", delta)
	}
	// The future-dated turn must not hide what other local sessions write meanwhile.
	if _, err := memorysdk.AppendTurn(ctx, store, memorysdk.Turn{Session: "buzz", Peer: "mac", User: "buzz after skew", TS: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if delta, err := rt.Changes(ctx); err != nil || !strings.Contains(delta, "buzz after skew") {
		t.Fatalf("Changes after future-dated turn = %q, %v", delta, err)
	}
	if err := rt.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rt.SystemPrompt(""), "late phone turn") || strings.Contains(rt.SystemPrompt(""), "turn from the future") {
		t.Fatalf("view after reload:\n%s", rt.SystemPrompt(""))
	}
	if _, err := memorysdk.AppendTurn(ctx, store, memorysdk.Turn{Session: "buzz", Peer: "mac", User: "buzz after reload", TS: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if delta, err := rt.Changes(ctx); err != nil || !strings.Contains(delta, "buzz after reload") {
		t.Fatalf("Changes after reload = %q, %v", delta, err)
	}
}

func TestChangesReportsProfileEditsMadeBeforeOwnEdit(t *testing.T) {
	ctx := context.Background()
	store := memorysdk.NewMemoryStore()
	rt, err := New(store, WithSession("tui"))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if err := rt.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := memorysdk.ProfileAdd(ctx, store, "Uses a OnePlus phone"); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Tools()[0].Execute(ctx, "c1", map[string]any{"action": "profile", "op": "add", "content": "Prefers tabs"}, nil); err != nil {
		t.Fatal(err)
	}
	delta, err := rt.Changes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(delta, "OnePlus") || strings.Contains(delta, "Prefers tabs") {
		t.Fatalf("Changes = %q; want the other session's profile fact only", delta)
	}
}

func mergeRaw(ctx context.Context, shared memorysdk.Shared, entries map[string][]byte) error {
	in := map[string]json.RawMessage{}
	for k, v := range entries {
		in[k] = v
	}
	_, err := shared.MergeShared(ctx, []map[string]json.RawMessage{in}, false, nil)
	return err
}

func TestSessionIsNotBlockedWhileCompactorWaitsOnModel(t *testing.T) {
	ctx := context.Background()
	store := memorysdk.NewMemoryStore()
	for i := range 8 {
		if _, err := memorysdk.AppendTurn(ctx, store, memorysdk.Turn{Session: "s", User: fmt.Sprintf("turn %d %s", i, strings.Repeat("x", 400)), TS: time.Now().UTC().Add(time.Duration(i-10) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	entered, release := make(chan struct{}, 1), make(chan struct{})
	rt, err := New(store, WithSession("s"), WithViewBytes(memorysdk.MinViewBytes), WithSummarizer(func(context.Context, string, string) (string, error) {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-release
		return "summary", nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if err := rt.Load(ctx); err != nil {
		t.Fatal(err)
	}
	compacted := make(chan error, 1)
	go func() { _, err := rt.CompactNow(ctx); compacted <- err }()
	<-entered
	done := make(chan error, 1)
	go func() {
		if _, err := rt.Changes(ctx); err != nil {
			done <- err
			return
		}
		_, err := rt.Tools()[0].Execute(ctx, "c", map[string]any{"action": "search", "query": "turn"}, nil)
		if err == nil {
			err = rt.RecordTurn(ctx, turnMessages("while compacting", "ok"))
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		close(release)
		<-compacted
		t.Fatal("the session waited for the compactor's model call")
	}
	close(release)
	if err := <-compacted; err != nil {
		t.Fatal(err)
	}
}
