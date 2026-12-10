package agent

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/accounts"
)

type testMemDoc struct {
	mu   sync.Mutex
	data []byte
}

func (d *testMemDoc) Read(_ context.Context) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.data == nil {
		return nil, os.ErrNotExist
	}
	return append([]byte(nil), d.data...), nil
}

func (d *testMemDoc) Update(_ context.Context, fn func([]byte) ([]byte, error)) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	next, err := fn(append([]byte(nil), d.data...))
	if err != nil {
		return err
	}
	d.data = append([]byte(nil), next...)
	return nil
}

func strPtr(s string) *string { return &s }

func TestWrapStreamAuthFailoverRecoversFromServer401(t *testing.T) {
	ctx := context.Background()
	future := time.Now().Add(time.Hour).UnixMilli()
	mem := aiauth.NewMemoryStore(map[string]*aiauth.Credential{
		"openai-codex": aiauth.OAuthCredential("ref-dead", "dead-token", future),
	})
	store := accounts.NewStoreWithDocument(&testMemDoc{}, mem)
	if _, err := store.Add(ctx, "openai-codex", "lea", aiauth.OAuthCredential("ref-healthy", "healthy-token", future)); err != nil {
		t.Fatalf("add second account: %v", err)
	}
	registry, err := config.NewModelRegistryWithCredentials(t.TempDir(), store)
	if err != nil {
		t.Fatalf("NewModelRegistryWithCredentials: %v", err)
	}

	var seenKeys []string
	var selectedProvider, selectedID string
	base := func(_ context.Context, _ *ai.Model, _ ai.Context, opts *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
		key := ""
		if opts != nil && opts.APIKey != nil {
			key = *opts.APIKey
		}
		seenKeys = append(seenKeys, key)
		return func(yield func(ai.AssistantMessageEvent, error) bool) {
			if key == "dead-token" {
				if !yield(ai.StartEvent{Partial: &ai.AssistantMessage{}}, nil) {
					return
				}
				yield(ai.ErrorEvent{
					Reason: ai.StopReasonError,
					Error:  &ai.AssistantMessage{StopReason: ai.StopReasonError, ErrorMessage: strPtr("Your authentication token has expired. Please try refreshing it.")},
				}, nil)
				return
			}
			msg := &ai.AssistantMessage{
				StopReason: ai.StopReasonStop,
				Content:    ai.AssistantContent{&ai.TextContent{Text: "CODEX_OK"}},
			}
			if !yield(ai.StartEvent{Partial: &ai.AssistantMessage{}}, nil) {
				return
			}
			if !yield(ai.TextDeltaEvent{Delta: "CODEX_OK", Partial: msg}, nil) {
				return
			}
			yield(ai.DoneEvent{Reason: ai.StopReasonStop, Message: msg}, nil)
		}, nil
	}

	wrapped := WrapStreamAuthFailover(base, registry, store, func(p, id string) {
		selectedProvider, selectedID = p, id
	})
	model := &ai.Model{ID: "gpt-6-luna", Provider: "openai-codex"}
	stream, err := wrapped(ctx, model, ai.Context{}, &ai.SimpleStreamOptions{StreamOptions: ai.StreamOptions{APIKey: strPtr("dead-token")}})
	if err != nil {
		t.Fatalf("wrapped returned err: %v", err)
	}
	var gotText string
	var gotErrEvents int
	for ev, iterErr := range stream {
		if iterErr != nil {
			t.Fatalf("unexpected iterErr: %v", iterErr)
		}
		switch e := ev.(type) {
		case ai.TextDeltaEvent:
			gotText += e.Delta
		case ai.ErrorEvent:
			gotErrEvents++
		}
	}
	if gotText != "CODEX_OK" || gotErrEvents != 0 {
		t.Fatalf("gotText=%q gotErrEvents=%d, want CODEX_OK and 0 errors", gotText, gotErrEvents)
	}
	if len(seenKeys) != 2 || seenKeys[0] != "dead-token" || seenKeys[1] != "healthy-token" {
		t.Fatalf("seenKeys = %v, want [dead-token healthy-token]", seenKeys)
	}
	if selectedProvider != "openai-codex" || selectedID == "" || selectedID == accounts.DefaultID {
		t.Fatalf("selected = (%q, %q), want healthy second account", selectedProvider, selectedID)
	}
}

func TestWrapStreamAuthFailoverDoesNotRetryAfterContentOrNonAuthError(t *testing.T) {
	ctx := context.Background()
	mem := aiauth.NewMemoryStore(map[string]*aiauth.Credential{
		"openai-codex": aiauth.APIKeyCredential("first-token"),
	})
	store := accounts.NewStoreWithDocument(&testMemDoc{}, mem)
	if _, err := store.Add(ctx, "openai-codex", "second", aiauth.APIKeyCredential("second-token")); err != nil {
		t.Fatalf("add second account: %v", err)
	}
	registry, err := config.NewModelRegistryWithCredentials(t.TempDir(), store)
	if err != nil {
		t.Fatalf("NewModelRegistryWithCredentials: %v", err)
	}

	calls := 0
	nonAuthBase := func(_ context.Context, _ *ai.Model, _ ai.Context, _ *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
		calls++
		return func(yield func(ai.AssistantMessageEvent, error) bool) {
			yield(ai.ErrorEvent{
				Reason: ai.StopReasonError,
				Error:  &ai.AssistantMessage{StopReason: ai.StopReasonError, ErrorMessage: strPtr("429 Too Many Requests")},
			}, nil)
		}, nil
	}
	wrapped := WrapStreamAuthFailover(nonAuthBase, registry, store, nil)
	stream, err := wrapped(ctx, &ai.Model{ID: "gpt-6-luna", Provider: "openai-codex"}, ai.Context{}, &ai.SimpleStreamOptions{StreamOptions: ai.StreamOptions{APIKey: strPtr("first-token")}})
	if err != nil {
		t.Fatalf("wrapped err: %v", err)
	}
	gotErr := 0
	for ev, iterErr := range stream {
		if iterErr != nil {
			t.Fatalf("iterErr: %v", iterErr)
		}
		if _, ok := ev.(ai.ErrorEvent); ok {
			gotErr++
		}
	}
	if calls != 1 || gotErr != 1 {
		t.Fatalf("non-auth error should not retry: calls=%d gotErr=%d", calls, gotErr)
	}

	calls = 0
	midStreamBase := func(_ context.Context, _ *ai.Model, _ ai.Context, _ *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
		calls++
		return func(yield func(ai.AssistantMessageEvent, error) bool) {
			if !yield(ai.TextDeltaEvent{Delta: "partial"}, nil) {
				return
			}
			yield(ai.ErrorEvent{
				Reason: ai.StopReasonError,
				Error:  &ai.AssistantMessage{StopReason: ai.StopReasonError, ErrorMessage: strPtr("401 unauthorized")},
			}, nil)
		}, nil
	}
	wrapped2 := WrapStreamAuthFailover(midStreamBase, registry, store, nil)
	stream2, _ := wrapped2(ctx, &ai.Model{ID: "gpt-6-luna", Provider: "openai-codex"}, ai.Context{}, &ai.SimpleStreamOptions{StreamOptions: ai.StreamOptions{APIKey: strPtr("first-token")}})
	for range stream2 {
	}
	if calls != 1 {
		t.Fatalf("mid-stream error after content should not retry: calls=%d", calls)
	}
}
