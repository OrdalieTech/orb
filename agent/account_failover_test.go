package agent

import (
	"context"
	"os"
	"strings"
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

func TestAccountFailoverRecoversFromServer401(t *testing.T) {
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

	wrapped := AccountFailover{
		Store: store, Current: func(context.Context, string) string { return accounts.DefaultID },
		Select: func(p, id string) { selectedProvider, selectedID = p, id },
	}.Stream(base, registry)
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

func TestAccountFailoverDoesNotRetryAfterContentOrNonAuthError(t *testing.T) {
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
	wrapped := AccountFailover{Store: store}.Stream(nonAuthBase, registry)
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
	wrapped2 := AccountFailover{Store: store}.Stream(midStreamBase, registry)
	stream2, _ := wrapped2(ctx, &ai.Model{ID: "gpt-6-luna", Provider: "openai-codex"}, ai.Context{}, &ai.SimpleStreamOptions{StreamOptions: ai.StreamOptions{APIKey: strPtr("first-token")}})
	for range stream2 {
	}
	if calls != 1 {
		t.Fatalf("mid-stream error after content should not retry: calls=%d", calls)
	}
}

// Each account answers as its key says; the session starts on the default one.
func TestAccountFailoverPausesWhatTheProviderRefuses(t *testing.T) {
	const expired, spent = "Failed to authenticate: this login reached its time limit", "You have hit your ChatGPT usage limit (plus plan). Try again in ~90 min."
	for _, test := range []struct {
		name          string
		first, second string // the error each account answers with, or ""
		offered       bool
		answered      bool
		message       []string
		paused        [2]accounts.PauseReason
	}{
		{name: "expired", first: expired, answered: true, paused: [2]accounts.PauseReason{accounts.PauseRefused, ""}},
		{name: "spent with nobody to ask", first: spent, answered: true, paused: [2]accounts.PauseReason{accounts.PauseLimit, ""}},
		{name: "spent with a user to ask", first: spent, offered: true, message: []string{spent}, paused: [2]accounts.PauseReason{accounts.PauseLimit, ""}},
		{name: "all refused", first: expired, second: spent, message: []string{spent, "mine is not connected", "spare is at its limit until"}, paused: [2]accounts.PauseReason{accounts.PauseRefused, accounts.PauseLimit}},
		{name: "overloaded", first: "529 overloaded", message: []string{"529 overloaded"}},
		{name: "network", first: "dial tcp: no route to host", message: []string{"no route to host"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, future := t.Context(), time.Now().Add(time.Hour).UnixMilli()
			store := accounts.NewStoreWithDocument(&testMemDoc{}, aiauth.NewMemoryStore(map[string]*aiauth.Credential{"openai-codex": aiauth.OAuthCredential("one", "first", future)}))
			spare, err := store.Add(ctx, "openai-codex", "spare", aiauth.OAuthCredential("two", "second", future))
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Rename(ctx, "openai-codex", accounts.DefaultID, "mine"); err != nil {
				t.Fatal(err)
			}
			if err := store.Select(ctx, "openai-codex", accounts.DefaultID); err != nil {
				t.Fatal(err)
			}
			registry, err := config.NewModelRegistryWithCredentials(t.TempDir(), store)
			if err != nil {
				t.Fatal(err)
			}
			base := func(_ context.Context, _ *ai.Model, _ ai.Context, opts *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
				failure := map[string]string{"first": test.first, "second": test.second}[*opts.APIKey]
				return func(yield func(ai.AssistantMessageEvent, error) bool) {
					if failure != "" {
						yield(ai.ErrorEvent{Reason: ai.StopReasonError, Error: &ai.AssistantMessage{StopReason: ai.StopReasonError, ErrorMessage: &failure}}, nil)
						return
					}
					yield(ai.TextDeltaEvent{Delta: "ok"}, nil)
				}, nil
			}
			stream, err := AccountFailover{Store: store, Offered: test.offered}.Stream(base, registry)(ctx, &ai.Model{ID: "m", Provider: "openai-codex"}, ai.Context{}, &ai.SimpleStreamOptions{StreamOptions: ai.StreamOptions{APIKey: strPtr("first")}})
			if err != nil {
				t.Fatal(err)
			}
			answered, message := false, ""
			for event, err := range stream {
				if err != nil {
					t.Fatal(err)
				}
				switch event := event.(type) {
				case ai.TextDeltaEvent:
					answered = true
				case ai.ErrorEvent:
					message = *event.Error.ErrorMessage
				}
			}
			if answered != test.answered {
				t.Fatalf("answered = %v, message %q", answered, message)
			}
			for _, want := range test.message {
				if !strings.Contains(message, want) {
					t.Errorf("message %q lacks %q", message, want)
				}
			}
			for i, id := range []string{accounts.DefaultID, spare.ID} {
				paused, err := store.Paused("openai-codex", id)
				if err != nil {
					t.Fatal(err)
				}
				reason := accounts.PauseReason("")
				if paused != nil {
					reason = paused.Reason
					if reason == accounts.PauseLimit && time.Until(paused.Until).Round(time.Minute) != 90*time.Minute {
						t.Errorf("paused until %s, not when the plan resets", paused.Until)
					}
				}
				if reason != test.paused[i] {
					t.Errorf("account %d paused as %q, want %q", i, reason, test.paused[i])
				}
			}
		})
	}
}
