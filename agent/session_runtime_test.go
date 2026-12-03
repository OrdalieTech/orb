package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	goroutine "runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	sessionstore "github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/agent/tools"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/providers/faux"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
)

func userMessage(text string) *ai.UserMessage {
	return userMessageWithImagesAt(text, nil, time.Now().UnixMilli())
}

type captureBashOperations struct{ env map[string]string }

func (operations *captureBashOperations) Exec(
	_ context.Context,
	_ string,
	_ string,
	options tools.BashExecOptions,
) (tools.BashExecResult, error) {
	operations.env = options.Env
	code := 0
	return tools.BashExecResult{ExitCode: &code}, nil
}

type blockingBashStorage struct {
	harness.SessionStorage
	entered chan struct{}
	release chan struct{}
}

func (storage *blockingBashStorage) AppendEntry(entry harness.SessionTreeEntry) error {
	var message harness.BashExecutionMessage
	if entry.Type == "message" && json.Unmarshal(entry.Message, &message) == nil && message.Command == "recording" {
		close(storage.entered)
		<-storage.release
	}
	return storage.SessionStorage.AppendEntry(entry)
}

func TestSessionRuntimeFinalBashFlushWaitsForRecording(t *testing.T) {
	cwd := t.TempDir()
	base, err := harness.NewInMemorySessionStorage(nil, harness.SessionMetadata{
		ID: "bash-flush-race", CreatedAt: "2026-07-30T00:00:00.000Z", CWD: cwd,
	})
	if err != nil {
		t.Fatal(err)
	}
	storage := &blockingBashStorage{
		SessionStorage: base,
		entered:        make(chan struct{}),
		release:        make(chan struct{}),
	}
	manager, err := sessionstore.FromHarnessStorage(storage)
	if err != nil {
		t.Fatal(err)
	}
	runtime := &SessionRuntime{agent: engine.NewAgent(nil), manager: manager}
	released := false
	release := func() {
		if !released {
			close(storage.release)
			released = true
		}
	}
	defer release()
	if runtime.agent.State().IsStreaming {
		t.Fatal("agent is streaming before final flush race")
	}

	exitCode := 0
	recordDone := make(chan error, 1)
	go func() {
		recordDone <- runtime.recordBashMessage(harness.BashExecutionMessage{
			Role: "bashExecution", Command: "recording", Output: "done", ExitCode: &exitCode, Timestamp: 1,
		})
	}()
	select {
	case <-storage.entered:
	case <-time.After(time.Second):
		t.Fatal("bash recording did not reach persistence")
	}

	flushDone := make(chan error, 1)
	go func() { flushDone <- runtime.flushPendingBash() }()
	select {
	case err := <-flushDone:
		release()
		t.Fatalf("final flush overtook bash recording: %v", err)
	case <-time.After(20 * time.Millisecond):
	}

	release()
	if err := <-recordDone; err != nil {
		t.Fatal(err)
	}
	if err := <-flushDone; err != nil {
		t.Fatal(err)
	}
	runtime.mu.Lock()
	pending := len(runtime.pendingBash)
	runtime.mu.Unlock()
	if pending != 0 {
		t.Fatalf("pending bash messages = %d, want 0", pending)
	}
	state := runtime.State()
	if len(state.Messages) == 0 {
		t.Fatal("bash message was not recorded")
	}
	message, ok := state.Messages[len(state.Messages)-1].(harness.BashExecutionMessage)
	if !ok || message.Command != "recording" {
		t.Fatalf("recorded bash message = %#v", state.Messages[len(state.Messages)-1])
	}
	entries := storage.Entries()
	if len(entries) != 1 || json.Unmarshal(entries[0].Message, &message) != nil || message.Command != "recording" {
		t.Fatalf("persisted bash entries = %#v", entries)
	}
}

func TestSessionRuntimeBindsBashSessionEnvironment(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	operations := &captureBashOperations{}
	bashTool := tools.NewBashTool(cwd, &tools.BashToolOptions{Operations: operations})
	created := engine.NewAgent(nil, engine.WithInitialState(engine.AgentState{
		Model:         &ai.Model{ID: "claude-sonnet-4-5", Provider: "anthropic"},
		ThinkingLevel: ai.ModelThinkingHigh,
		Tools:         []engine.AgentTool{bashTool},
	}))
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings,
		BaseTools: []engine.AgentTool{bashTool},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	if _, err := bashTool.Execute(context.Background(), "call", tools.BashToolInput{Command: "printf ok"}, nil); err != nil {
		t.Fatal(err)
	}
	if operations.env["ORB_SESSION_ID"] != manager.GetSessionID() {
		t.Fatalf("ORB_SESSION_ID = %q, want %q", operations.env["ORB_SESSION_ID"], manager.GetSessionID())
	}
	if operations.env["ORB_PROVIDER"] != "anthropic" || operations.env["ORB_MODEL"] != "claude-sonnet-4-5" {
		t.Fatalf("ORB_PROVIDER/ORB_MODEL = %q/%q", operations.env["ORB_PROVIDER"], operations.env["ORB_MODEL"])
	}
	if operations.env["ORB_REASONING_LEVEL"] != "high" {
		t.Fatalf("ORB_REASONING_LEVEL = %q", operations.env["ORB_REASONING_LEVEL"])
	}
	// In-memory sessions have no session file, so the variable stays unset.
	if value, exists := operations.env["ORB_SESSION_FILE"]; exists {
		t.Fatalf("ORB_SESSION_FILE = %q for in-memory session", value)
	}
}

func TestSessionRuntimeDropsMalformedToolUseRecoveryScaffold(t *testing.T) {
	provider := testFaux(1000)
	dropped := runtimeAssistant(provider, "Let me inspect that.", 10)
	dropped.StopReason = ai.StopReasonToolUse
	provider.SetResponses([]faux.ResponseStep{
		dropped,
		runtimeAssistant(provider, "recovered", 10),
	})
	runtime, manager := newTestRuntime(t, provider, map[string]any{"compaction": map[string]any{"enabled": false}})

	if err := runtime.Prompt(context.Background(), "check it"); err != nil {
		t.Fatal(err)
	}
	if got := provider.State().CallCount; got != 2 {
		t.Fatalf("provider calls = %d, want recovery retry", got)
	}
	state := runtime.State()
	if got := len(state.Messages); got != 3 {
		t.Fatalf("agent state messages = %d, want system + user + recovered assistant: %#v", got, state.Messages)
	}
	if assistant := asAssistant(state.Messages[2]); assistant == nil || assistantText(assistant) != "recovered" {
		t.Fatalf("final agent message = %#v", state.Messages[2])
	}

	persisted := manager.BuildSessionContext().Messages
	if got := len(persisted); got != 2 {
		t.Fatalf("persisted messages = %d, want user + recovered assistant", got)
	}
	for _, message := range persisted {
		if strings.Contains(string(message), "Let me inspect that") || strings.Contains(string(message), "previous turn indicated") {
			t.Fatalf("recovery scaffold was persisted: %s", message)
		}
	}
}

func TestSessionRuntimeSettlesWhenInitialRunFails(t *testing.T) {
	provider := testFaux(1000)
	runtime, _ := newTestRuntime(t, provider, map[string]any{"compaction": map[string]any{"enabled": false}})
	settled := 0
	runtime.Subscribe(func(event any) {
		if _, ok := event.(AgentSettledEvent); ok {
			settled++
		}
	})
	want := errors.New("initial failure")
	if err := runtime.runPolicies(context.Background(), func() error { return want }); !errors.Is(err, want) {
		t.Fatalf("run error = %v, want %v", err, want)
	}
	if settled != 1 {
		t.Fatalf("settled events = %d, want 1", settled)
	}
}

func TestSessionRuntimeWaitForIdleIncludesSettledListeners(t *testing.T) {
	provider := testFaux(1000)
	runtime, _ := newTestRuntime(t, provider, map[string]any{"compaction": map[string]any{"enabled": false}})
	listenerStarted := make(chan struct{})
	releaseListener := make(chan struct{})
	runtime.Subscribe(func(event any) {
		if _, ok := event.(AgentSettledEvent); ok {
			close(listenerStarted)
			<-releaseListener
		}
	})
	runDone := make(chan error, 1)
	go func() {
		runDone <- runtime.runPolicies(context.Background(), func() error { return nil })
	}()
	select {
	case <-listenerStarted:
	case <-time.After(time.Second):
		t.Fatal("settled listener did not start")
	}
	idleDone := make(chan error, 1)
	go func() { idleDone <- runtime.WaitForIdle(context.Background()) }()
	select {
	case err := <-idleDone:
		t.Fatalf("idle returned before settled listener completed: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(releaseListener)
	if err := <-runDone; err != nil {
		t.Fatal(err)
	}
	if err := <-idleDone; err != nil {
		t.Fatal(err)
	}
}

func TestSessionRuntimeDisposeCancelsSubscribeChannels(t *testing.T) {
	provider := testFaux(1000)
	settings := map[string]any{"compaction": map[string]any{"enabled": false}}
	const sessions = 50
	baseline := goroutine.NumGoroutine()
	var last <-chan any
	for range sessions {
		session, _ := newTestRuntime(t, provider, settings)
		last, _ = session.SubscribeChan(4)
		session.Dispose()
	}
	select {
	case _, open := <-last:
		if open {
			t.Fatal("SubscribeChan delivered an event after Dispose")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Dispose left the SubscribeChan pump running")
	}
	// One un-cancelled pump per disposed session used to survive forever.
	deadline := time.Now().Add(2 * time.Second)
	for goroutine.NumGoroutine() > baseline+sessions/2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if leaked := goroutine.NumGoroutine() - baseline; leaked > sessions/2 {
		t.Fatalf("dispose leaked %d goroutines across %d sessions", leaked, sessions)
	}
}

func TestSessionRuntimeRejectsWorkAfterDispose(t *testing.T) {
	provider := testFaux(1000)
	provider.SetResponses([]faux.ResponseStep{runtimeAssistant(provider, "must not run", 10)})
	session, manager := newTestRuntime(t, provider, map[string]any{"compaction": map[string]any{"enabled": false}})
	session.Dispose()
	entries := len(manager.GetEntries())

	for name, err := range map[string]error{
		"Prompt":          session.Prompt(context.Background(), "hello"),
		"Continue":        session.Continue(context.Background()),
		"SendUserMessage": session.SendUserMessage(context.Background(), ai.NewUserText("hello"), nil),
		"Steer":           session.Steer("hello"),
		"FollowUp":        session.FollowUp("hello"),
	} {
		if !errors.Is(err, ErrSessionDisposed) {
			t.Fatalf("%s after dispose = %v, want ErrSessionDisposed", name, err)
		}
	}
	if provider.PendingResponseCount() != 1 {
		t.Fatal("a post-dispose prompt reached the model")
	}
	if got := len(manager.GetEntries()); got != entries {
		t.Fatalf("session grew by %d entries after dispose", got-entries)
	}
}

func TestDisposedSessionStillReportsTheSpecificFailure(t *testing.T) {
	// RPC mode disposes on EOF and then lets in-flight commands unwind and
	// report (agent/rpc/server.go), so the sentinel must not mask the reason a
	// request was doomed anyway.
	settings, err := config.NewSettingsManager(t.TempDir(), config.WithAgentDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	manager, err := sessionstore.InMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	session, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent:          engine.NewAgent(nil, engine.WithInitialState(engine.AgentState{Messages: engine.AgentMessages{}})),
		SessionManager: manager, Settings: settings,
	})
	if err != nil {
		t.Fatal(err)
	}
	session.Dispose()
	err = session.Prompt(context.Background(), "hello")
	if err == nil || errors.Is(err, ErrSessionDisposed) {
		t.Fatalf("prompt error = %v, want the no-model preflight failure", err)
	}
	if !strings.HasPrefix(err.Error(), "No model selected.") {
		t.Fatalf("prompt error = %q, want the no-model preflight failure", err)
	}
}

func TestSessionRuntimeDisposeCleansSessionResources(t *testing.T) {
	provider := testFaux(1000)
	runtime, manager := newTestRuntime(t, provider, map[string]any{"compaction": map[string]any{"enabled": false}})
	var cleaned []string
	unregister := ai.RegisterSessionResourceCleanup(func(sessionID string) error {
		cleaned = append(cleaned, sessionID)
		return nil
	})
	t.Cleanup(unregister)

	runtime.Dispose()
	if !reflect.DeepEqual(cleaned, []string{manager.GetSessionID()}) {
		t.Fatalf("cleaned sessions = %v, want [%s]", cleaned, manager.GetSessionID())
	}
}

func TestSessionRuntimeDefaultCompletionAppliesRequestAuth(t *testing.T) {
	provider := testFaux(1000)
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	settings, err := config.NewSettingsManager(root, config.WithAgentDir(agentDir))
	if err != nil {
		t.Fatal(err)
	}
	manager, err := sessionstore.InMemory(root)
	if err != nil {
		t.Fatal(err)
	}
	created := engine.NewAgent(nil, engine.WithInitialState(engine.AgentState{
		Model: provider.GetModel(), SystemPrompt: "test", Messages: engine.AgentMessages{}, Tools: []engine.AgentTool{},
	}))
	baseURL := "https://vertex.example.test/v1"
	configuredHeader := "configured"
	stream := func(
		_ context.Context,
		model *ai.Model,
		_ ai.Context,
		options *ai.SimpleStreamOptions,
	) (ai.AssistantMessageEventStream, error) {
		if model.BaseURL != baseURL {
			t.Fatalf("completion base URL = %q, want %q", model.BaseURL, baseURL)
		}
		if options.Env["GOOGLE_CLOUD_PROJECT"] != "configured-project" || options.Env["GOOGLE_CLOUD_LOCATION"] != "us-central1" {
			t.Fatalf("completion environment = %#v", options.Env)
		}
		if options.Headers["authorization"] == nil || *options.Headers["authorization"] != configuredHeader {
			t.Fatalf("completion headers = %#v", options.Headers)
		}
		if _, duplicate := options.Headers["Authorization"]; duplicate {
			t.Fatalf("case-insensitive completion auth override left duplicate headers: %#v", options.Headers)
		}
		if value, exists := options.Headers["x-api-key"]; !exists || value != nil {
			t.Fatalf("nullable completion auth header was not preserved: %#v", options.Headers)
		}
		message := runtimeAssistant(provider, "summary", 2)
		return func(yield func(ai.AssistantMessageEvent, error) bool) {
			yield(ai.DoneEvent{Reason: ai.StopReasonStop, Message: message}, nil)
		}, nil
	}
	modelHeadersResolved := false
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings, StreamFn: stream,
		GetRequestAuth: func(context.Context, ai.ProviderID) (*engine.RequestAuth, error) {
			resolvedHeader := "resolved"
			return &engine.RequestAuth{
				Env: ai.ProviderEnv{
					"GOOGLE_CLOUD_PROJECT":  "resolved-project",
					"GOOGLE_CLOUD_LOCATION": "us-central1",
				},
				Headers: ai.ProviderHeaders{"Authorization": &resolvedHeader, "x-api-key": nil},
				BaseURL: &baseURL,
			}, nil
		},
		GetModelHeaders: func(_ context.Context, _ *ai.Model, _ *string, env ai.ProviderEnv) (*map[string]string, error) {
			modelHeadersResolved = true
			if env["GOOGLE_CLOUD_PROJECT"] != "configured-project" || env["GOOGLE_CLOUD_LOCATION"] != "us-central1" {
				t.Fatalf("completion model-header environment = %#v", env)
			}
			return nil, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runtime.Dispose)
	options := &ai.SimpleStreamOptions{StreamOptions: ai.StreamOptions{
		Env:     ai.ProviderEnv{"GOOGLE_CLOUD_PROJECT": "configured-project"},
		Headers: ai.ProviderHeaders{"authorization": &configuredHeader},
	}}
	if _, err := runtime.complete(context.Background(), provider.GetModel(), ai.Context{}, options); err != nil {
		t.Fatal(err)
	}
	if len(options.Env) != 1 || options.Env["GOOGLE_CLOUD_LOCATION"] != "" {
		t.Fatalf("caller completion options were mutated: %#v", options.Env)
	}
	if !modelHeadersResolved {
		t.Fatal("completion model headers were not resolved")
	}
}

func TestSessionRuntimeCompactionCancellationEventsAreAborted(t *testing.T) {
	provider := testFaux(1000)
	runtime, manager := newTestRuntime(t, provider, map[string]any{
		"compaction": map[string]any{"enabled": true, "reserveTokens": 50, "keepRecentTokens": 1},
	})
	if _, err := manager.AppendMessage(userMessage("request")); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AppendMessage(runtimeAssistant(provider, "answer", 20)); err != nil {
		t.Fatal(err)
	}
	runtime.RefreshContext()
	runtime.complete = func(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
		return nil, context.Canceled
	}
	var ends []CompactionEndEvent
	runtime.Subscribe(func(event any) {
		if ended, ok := event.(CompactionEndEvent); ok {
			ends = append(ends, ended)
		}
	})

	continued, err := runtime.runAutoCompaction(context.Background(), "threshold", false)
	if err != nil || continued {
		t.Fatalf("auto compaction = (%v, %v), want (false, nil)", continued, err)
	}
	if len(ends) != 1 || !ends[0].Aborted || ends[0].ErrorMessage != nil {
		t.Fatalf("auto compaction end = %#v", ends)
	}

	ends = nil
	runtime.complete = func(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
		return nil, errors.New("summary unavailable")
	}
	if _, err := runtime.runAutoCompaction(context.Background(), "threshold", false); err != nil {
		t.Fatalf("failed auto compaction returned error: %v", err)
	}
	if len(ends) != 1 || ends[0].Aborted || ends[0].ErrorMessage == nil || !strings.Contains(*ends[0].ErrorMessage, "summary unavailable") {
		t.Fatalf("failed auto compaction end = %#v", ends)
	}

	ends = nil
	runtime.complete = func(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
		return nil, context.Canceled
	}
	if _, err := runtime.Compact(context.Background(), ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("manual compaction error = %v, want context canceled", err)
	}
	if len(ends) != 1 || !ends[0].Aborted || ends[0].ErrorMessage != nil {
		t.Fatalf("manual compaction end = %#v", ends)
	}
}

func TestSessionRuntimeCancellationWinsOverNonCooperativeCompactionResult(t *testing.T) {
	tests := []struct {
		name string
		run  func(*SessionRuntime) error
	}{
		{
			name: "automatic",
			run: func(runtime *SessionRuntime) error {
				_, err := runtime.runAutoCompaction(context.Background(), "threshold", false)
				return err
			},
		},
		{
			name: "manual",
			run: func(runtime *SessionRuntime) error {
				_, err := runtime.Compact(context.Background(), "")
				return err
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			provider := testFaux(1000)
			runtime, manager := newTestRuntime(t, provider, map[string]any{
				"compaction": map[string]any{"enabled": true, "reserveTokens": 50, "keepRecentTokens": 1},
			})
			_, _ = manager.AppendMessage(userMessage("request"))
			_, _ = manager.AppendMessage(runtimeAssistant(provider, "response", 100))
			runtime.RefreshContext()
			started := make(chan struct{})
			release := make(chan struct{})
			runtime.complete = func(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
				close(started)
				<-release
				return runtimeAssistant(provider, "summary despite cancellation", 10), nil
			}
			var end CompactionEndEvent
			runtime.Subscribe(func(event any) {
				if typed, ok := event.(CompactionEndEvent); ok {
					end = typed
				}
			})
			done := make(chan error, 1)
			go func() { done <- test.run(runtime) }()
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("compaction did not start")
			}
			runtime.AbortCompaction()
			close(release)
			err := <-done
			if test.name == "manual" {
				if err == nil || err.Error() != "Compaction cancelled" {
					t.Fatalf("manual cancellation error = %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if !end.Aborted || end.Result != nil || end.ErrorMessage != nil {
				t.Fatalf("compaction end = %#v", end)
			}
			for _, entry := range manager.GetEntries() {
				if entry.Type == "compaction" {
					t.Fatalf("cancelled compaction was persisted: %#v", entry)
				}
			}
		})
	}
}

// Port of upstream regression 6647-compaction-retries-transient-stream-drop.test.ts.
func TestSessionRuntimeRetriesTransientSummarizationFailures(t *testing.T) {
	seed := func(t *testing.T, manager *sessionstore.SessionManager, runtime *SessionRuntime, provider *faux.Provider) {
		t.Helper()
		if _, err := manager.AppendMessage(userMessage("message to compact")); err != nil {
			t.Fatal(err)
		}
		if _, err := manager.AppendMessage(runtimeAssistant(provider, "assistant response to compact", 100)); err != nil {
			t.Fatal(err)
		}
		runtime.RefreshContext()
	}

	t.Run("recovers and emits lifecycle", func(t *testing.T) {
		provider := testFaux(1000)
		runtime, manager := newTestRuntime(t, provider, map[string]any{
			"compaction": map[string]any{"enabled": true, "reserveTokens": 50, "keepRecentTokens": 1},
			"retry":      map[string]any{"enabled": true, "maxRetries": 3, "baseDelayMs": 5},
		})
		seed(t, manager, runtime, provider)
		script := []*ai.AssistantMessage{
			runtimeError(provider, "terminated"), runtimeError(provider, "terminated"), runtimeAssistant(provider, "recovered summary", 10),
		}
		calls := 0
		runtime.complete = func(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
			response := script[calls]
			calls++
			return response, nil
		}
		var scheduled []SummarizationRetryScheduledEvent
		var started []SummarizationRetryAttemptStartEvent
		finished := 0
		runtime.Subscribe(func(event any) {
			switch typed := event.(type) {
			case SummarizationRetryScheduledEvent:
				scheduled = append(scheduled, typed)
			case SummarizationRetryAttemptStartEvent:
				started = append(started, typed)
			case SummarizationRetryFinishedEvent:
				finished++
			}
		})
		result, err := runtime.Compact(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		if calls != 3 || result == nil || !strings.Contains(result.Summary, "recovered summary") {
			t.Fatalf("calls=%d result=%#v", calls, result)
		}
		if len(scheduled) != 2 || scheduled[0].Attempt != 1 || scheduled[0].MaxAttempts != 3 || scheduled[0].DelayMS != 5 || scheduled[0].ErrorMessage != "terminated" || scheduled[1].Attempt != 2 || scheduled[1].DelayMS != 10 {
			t.Fatalf("scheduled = %#v", scheduled)
		}
		if len(started) != 2 || started[0].Source != "compaction" || started[0].Reason != "manual" || finished != 1 {
			t.Fatalf("started=%#v finished=%d", started, finished)
		}
	})

	for _, test := range []struct {
		name    string
		retry   map[string]any
		message string
	}{
		{name: "non-retryable", retry: map[string]any{"enabled": true, "maxRetries": 3, "baseDelayMs": 0}, message: "insufficient_quota"},
		{name: "disabled", retry: map[string]any{"enabled": false, "maxRetries": 3, "baseDelayMs": 0}, message: "terminated"},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider := testFaux(1000)
			runtime, manager := newTestRuntime(t, provider, map[string]any{
				"compaction": map[string]any{"enabled": true, "reserveTokens": 50, "keepRecentTokens": 1},
				"retry":      test.retry,
			})
			seed(t, manager, runtime, provider)
			calls, scheduled := 0, 0
			runtime.complete = func(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
				calls++
				return runtimeError(provider, test.message), nil
			}
			runtime.Subscribe(func(event any) {
				if _, ok := event.(SummarizationRetryScheduledEvent); ok {
					scheduled++
				}
			})
			_, err := runtime.Compact(context.Background(), "")
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("error = %v", err)
			}
			if calls != 1 || scheduled != 0 {
				t.Fatalf("calls=%d scheduled=%d", calls, scheduled)
			}
		})
	}

	t.Run("exhausts retry budget", func(t *testing.T) {
		provider := testFaux(1000)
		runtime, manager := newTestRuntime(t, provider, map[string]any{
			"compaction": map[string]any{"enabled": true, "reserveTokens": 50, "keepRecentTokens": 1},
			"retry":      map[string]any{"enabled": true, "maxRetries": 2, "baseDelayMs": 0},
		})
		seed(t, manager, runtime, provider)
		calls, scheduled, finished := 0, 0, 0
		runtime.complete = func(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
			calls++
			return runtimeError(provider, "terminated"), nil
		}
		runtime.Subscribe(func(event any) {
			switch event.(type) {
			case SummarizationRetryScheduledEvent:
				scheduled++
			case SummarizationRetryFinishedEvent:
				finished++
			}
		})
		_, err := runtime.Compact(context.Background(), "")
		if err == nil || !strings.Contains(err.Error(), "terminated") {
			t.Fatalf("error = %v", err)
		}
		if calls != 3 || scheduled != 2 || finished != 1 {
			t.Fatalf("calls=%d scheduled=%d finished=%d", calls, scheduled, finished)
		}
	})

	t.Run("abort cancels backoff", func(t *testing.T) {
		provider := testFaux(1000)
		runtime, manager := newTestRuntime(t, provider, map[string]any{
			"compaction": map[string]any{"enabled": true, "reserveTokens": 50, "keepRecentTokens": 1},
			"retry":      map[string]any{"enabled": true, "maxRetries": 5, "baseDelayMs": 30000},
		})
		seed(t, manager, runtime, provider)
		runtime.complete = func(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
			return runtimeError(provider, "terminated"), nil
		}
		scheduled := make(chan struct{}, 1)
		var end CompactionEndEvent
		finished := 0
		runtime.Subscribe(func(event any) {
			switch typed := event.(type) {
			case SummarizationRetryScheduledEvent:
				select {
				case scheduled <- struct{}{}:
				default:
				}
			case SummarizationRetryFinishedEvent:
				finished++
			case CompactionEndEvent:
				end = typed
			}
		})
		done := make(chan error, 1)
		go func() {
			_, err := runtime.Compact(context.Background(), "")
			done <- err
		}()
		select {
		case <-scheduled:
		case <-time.After(time.Second):
			t.Fatal("retry backoff did not start")
		}
		runtime.AbortCompaction()
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("aborted compaction succeeded")
			}
		case <-time.After(time.Second):
			t.Fatal("abort did not cancel retry backoff")
		}
		if !end.Aborted || finished != 1 {
			t.Fatalf("end=%#v finished=%d", end, finished)
		}
	})
}

func TestSessionRuntimeRetriesBranchSummaryWithBranchSource(t *testing.T) {
	provider := testFaux(1000)
	runtime, manager := newTestRuntime(t, provider, map[string]any{
		"branchSummary": map[string]any{"reserveTokens": 100},
		"compaction":    map[string]any{"enabled": false},
		"retry":         map[string]any{"enabled": true, "maxRetries": 2, "baseDelayMs": 0},
	})
	first, _ := manager.AppendMessage(userMessage("first"))
	_, _ = manager.AppendMessage(runtimeAssistant(provider, "first answer", 10))
	_, _ = manager.AppendMessage(userMessage("second"))
	_, _ = manager.AppendMessage(runtimeAssistant(provider, "second answer", 20))
	runtime.RefreshContext()
	calls := 0
	runtime.complete = func(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
		calls++
		if calls == 1 {
			return runtimeError(provider, "terminated"), nil
		}
		return runtimeAssistant(provider, "recovered branch", 10), nil
	}
	var started SummarizationRetryAttemptStartEvent
	finished := 0
	runtime.Subscribe(func(event any) {
		switch typed := event.(type) {
		case SummarizationRetryAttemptStartEvent:
			started = typed
		case SummarizationRetryFinishedEvent:
			finished++
		}
	})
	result, err := runtime.NavigateTree(context.Background(), first, NavigateTreeOptions{Summarize: true})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || result.SummaryEntry == nil || started.Source != "branchSummary" || started.Reason != "" || finished != 1 {
		t.Fatalf("calls=%d result=%#v started=%#v finished=%d", calls, result, started, finished)
	}
}

func TestSessionRuntimeRetriesAndEmitsLifecycle(t *testing.T) {
	provider := testFaux(1000)
	provider.SetResponses([]faux.ResponseStep{
		runtimeError(provider, "overloaded_error"),
		runtimeAssistant(provider, "recovered", 20),
	})
	runtime, manager := newTestRuntime(t, provider, map[string]any{
		"compaction": map[string]any{"enabled": false},
		"retry":      map[string]any{"enabled": true, "maxRetries": 3, "baseDelayMs": 1},
	})
	runtime.sleep = func(context.Context, time.Duration) error { return nil }
	var retryEvents []string
	var willRetry []bool
	runtime.Subscribe(func(event any) {
		switch typed := event.(type) {
		case AutoRetryStartEvent:
			retryEvents = append(retryEvents, "start")
		case AutoRetryEndEvent:
			if typed.Success {
				retryEvents = append(retryEvents, "success")
			}
		case SessionAgentEndEvent:
			willRetry = append(willRetry, typed.WillRetry)
		}
	})
	if err := runtime.Prompt(context.Background(), "test"); err != nil {
		t.Fatal(err)
	}
	if provider.State().CallCount != 2 || !reflect.DeepEqual(retryEvents, []string{"start", "success"}) || !reflect.DeepEqual(willRetry, []bool{true, false}) {
		t.Fatalf("calls=%d retry=%#v willRetry=%#v", provider.State().CallCount, retryEvents, willRetry)
	}
	// user, failed assistant, the context_edit omitting it, retried assistant
	entries := manager.GetEntries()
	if len(entries) != 4 || entries[2].Type != "context_edit" || entries[2].TargetID != entries[1].ID {
		t.Fatalf("persisted entries = %+v", entries)
	}
	if context := manager.BuildSessionContext(); len(context.Messages) != 2 {
		t.Fatalf("model context = %d messages, want the user and the retried response", len(context.Messages))
	}
}

// Port of upstream regression 6019-explicit-provider-retry-message.test.ts:
// explicit retry guidance emitted by OpenAI Responses and Bedrock stream
// exceptions is classified as retryable.
func TestSessionRuntimeRetriesExplicitProviderRetryMessages(t *testing.T) {
	openAIExplicitRetryMessage := "An error occurred while processing your request. You can retry your request, or contact us through our help center at help.openai.com if the error persists. Please include the request ID req_******** in your message."
	bedrockExplicitRetryMessage := `{"message":"The system encountered an unexpected error during processing. Try your request again."}`
	for _, test := range []struct {
		name         string
		errorMessage string
	}{
		{name: "openai", errorMessage: openAIExplicitRetryMessage},
		{name: "bedrock", errorMessage: bedrockExplicitRetryMessage},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider := testFaux(1000)
			provider.SetResponses([]faux.ResponseStep{
				runtimeError(provider, test.errorMessage),
				runtimeAssistant(provider, "recovered", 20),
			})
			runtime, _ := newTestRuntime(t, provider, map[string]any{
				"compaction": map[string]any{"enabled": false},
				"retry":      map[string]any{"enabled": true, "maxRetries": 3, "baseDelayMs": 1},
			})
			runtime.sleep = func(context.Context, time.Duration) error { return nil }
			var startMessages []string
			var endSuccesses []bool
			runtime.Subscribe(func(event any) {
				switch typed := event.(type) {
				case AutoRetryStartEvent:
					startMessages = append(startMessages, typed.ErrorMessage)
				case AutoRetryEndEvent:
					endSuccesses = append(endSuccesses, typed.Success)
				}
			})
			if err := runtime.Prompt(context.Background(), "test"); err != nil {
				t.Fatal(err)
			}
			if provider.State().CallCount != 2 {
				t.Fatalf("call count = %d, want 2", provider.State().CallCount)
			}
			if !reflect.DeepEqual(startMessages, []string{test.errorMessage}) {
				t.Fatalf("auto_retry_start errorMessages = %#v", startMessages)
			}
			if !reflect.DeepEqual(endSuccesses, []bool{true}) {
				t.Fatalf("auto_retry_end successes = %#v", endSuccesses)
			}
		})
	}
}

func TestSessionRuntimeRetryExhaustionAndCancellation(t *testing.T) {
	provider := testFaux(1000)
	provider.SetResponses([]faux.ResponseStep{
		runtimeError(provider, "503 server error"), runtimeError(provider, "503 server error"), runtimeError(provider, "503 server error"),
	})
	runtime, _ := newTestRuntime(t, provider, map[string]any{
		"compaction": map[string]any{"enabled": false},
		"retry":      map[string]any{"enabled": true, "maxRetries": 2, "baseDelayMs": 1},
	})
	runtime.sleep = func(context.Context, time.Duration) error { return nil }
	var final *AutoRetryEndEvent
	runtime.Subscribe(func(event any) {
		if typed, ok := event.(AutoRetryEndEvent); ok && !typed.Success {
			copy := typed
			final = &copy
		}
	})
	if err := runtime.Prompt(context.Background(), "test"); err != nil {
		t.Fatal(err)
	}
	if provider.State().CallCount != 3 || final == nil || final.Attempt != 2 {
		t.Fatalf("calls=%d final=%#v", provider.State().CallCount, final)
	}

	cancelProvider := testFaux(1000)
	cancelProvider.SetResponses([]faux.ResponseStep{runtimeError(cancelProvider, "overloaded")})
	cancelRuntime, _ := newTestRuntime(t, cancelProvider, map[string]any{
		"compaction": map[string]any{"enabled": false},
		"retry":      map[string]any{"enabled": true, "maxRetries": 3, "baseDelayMs": 1},
	})
	cancelRuntime.sleep = func(context.Context, time.Duration) error { return context.Canceled }
	var cancelled string
	cancelRuntime.Subscribe(func(event any) {
		if typed, ok := event.(AutoRetryEndEvent); ok && typed.FinalError != nil {
			cancelled = *typed.FinalError
		}
	})
	if err := cancelRuntime.Prompt(context.Background(), "test"); err != nil {
		t.Fatal(err)
	}
	if cancelled != "Retry cancelled" || cancelProvider.State().CallCount != 1 {
		t.Fatalf("cancelled=%q calls=%d", cancelled, cancelProvider.State().CallCount)
	}
}

// Delivered steering leaves the queue whatever its text: image-only, or with
// hints an image added (upstream #8612).
func TestSessionRuntimeQueueUpdatesDrainBeforeQueuedMessageStart(t *testing.T) {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	valid := &ai.ImageContent{Data: base64.StdEncoding.EncodeToString(encoded.Bytes()), MimeType: "image/png"}
	broken := &ai.ImageContent{Data: "AA==", MimeType: "image/png"}
	for name, steer := range map[string]struct {
		text   string
		images []*ai.ImageContent
	}{"text": {"queued", nil}, "image only": {"", []*ai.ImageContent{valid}}, "image hint": {"look", []*ai.ImageContent{broken}}} {
		t.Run(name, func(t *testing.T) {
			provider := testFaux(1000)
			provider.SetResponses([]faux.ResponseStep{runtimeAssistant(provider, "first", 10), runtimeAssistant(provider, "second", 20)})
			runtime, _ := newTestRuntime(t, provider, map[string]any{
				"compaction": map[string]any{"enabled": false}, "retry": map[string]any{"enabled": false},
			})
			var queueLengths []int
			queued := false
			runtime.Subscribe(func(event any) {
				if queue, ok := event.(QueueUpdateEvent); ok {
					queueLengths = append(queueLengths, len(queue.Steering))
				}
				if start, ok := event.(engine.MessageStartEvent); ok {
					if _, assistantStart := start.Message.(*ai.AssistantMessage); assistantStart && !queued {
						queued = true
						if err := runtime.SteerImages(steer.text, steer.images); err != nil {
							t.Errorf("steer: %v", err)
						}
					}
				}
			})
			if err := runtime.Prompt(context.Background(), "initial"); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(queueLengths, []int{1, 0}) || runtime.PendingMessageCount() != 0 {
				t.Fatalf("queue lengths = %#v, pending %d", queueLengths, runtime.PendingMessageCount())
			}
			if provider.State().CallCount != 2 {
				t.Fatalf("provider calls = %d", provider.State().CallCount)
			}
		})
	}
}

// Prompt images are normalized without extensions too (upstream #11738).
func TestSessionRuntimePromptNormalizesImagesWithoutExtensions(t *testing.T) {
	provider := testFaux(1000)
	provider.SetResponses([]faux.ResponseStep{runtimeAssistant(provider, "done", 10)})
	runtime, _ := newTestRuntime(t, provider, map[string]any{"compaction": map[string]any{"enabled": false}})
	if err := runtime.Prompt(context.Background(), "look", &ai.ImageContent{Data: "AA==", MimeType: "image/png"}); err != nil {
		t.Fatal(err)
	}
	for _, message := range runtime.State().Messages {
		if text := userMessageText(message); text != "" && !strings.HasPrefix(text, "look\n\n") {
			t.Fatalf("prompt text = %q, want the image's note appended", text)
		} else if text != "" {
			return
		}
	}
	t.Fatal("no prompt recorded")
}

func TestSessionRuntimePromptCompactsResumedOversizedAssistantBeforeRequest(t *testing.T) {
	provider := testFaux(100)
	order := []string{}
	provider.SetResponses([]faux.ResponseStep{faux.Factory(func(_ context.Context, requestContext ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
		order = append(order, "prompt")
		foundLengthAssistant := false
		for _, message := range requestContext.Messages {
			if assistant := asAssistant(message); assistant != nil && assistant.StopReason == ai.StopReasonLength {
				foundLengthAssistant = true
			}
		}
		if !foundLengthAssistant {
			return nil, errors.New("resumed length assistant was dropped after pre-prompt compaction")
		}
		return runtimeAssistant(provider, "after resume", 10), nil
	})})
	runtime, manager := newTestRuntime(t, provider, map[string]any{
		"compaction": map[string]any{"enabled": true, "reserveTokens": 20, "keepRecentTokens": 1},
		"retry":      map[string]any{"enabled": false},
	})
	if _, err := manager.AppendMessage(userMessage("before resume")); err != nil {
		t.Fatal(err)
	}
	oversized := runtimeAssistant(provider, "oversized response", 100)
	oversized.StopReason = ai.StopReasonLength
	if _, err := manager.AppendMessage(oversized); err != nil {
		t.Fatal(err)
	}
	runtime.RefreshContext()
	runtime.complete = func(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
		order = append(order, "compact")
		return runtimeAssistant(provider, "## Goal\nResume compacted", 10), nil
	}
	var compactionEnd CompactionEndEvent
	runtime.Subscribe(func(event any) {
		if typed, ok := event.(CompactionEndEvent); ok {
			compactionEnd = typed
		}
	})

	if err := runtime.Prompt(context.Background(), "after resume"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(order, []string{"compact", "prompt"}) {
		t.Fatalf("request order = %#v, want pre-prompt compaction first", order)
	}
	if !compactionEnd.WillRetry || compactionEnd.Reason != "overflow" || provider.State().CallCount != 1 {
		t.Fatalf("pre-prompt compaction end = %#v, provider calls = %d", compactionEnd, provider.State().CallCount)
	}
	branch := manager.GetBranch()
	compactionIndex := -1
	for index := range branch {
		if branch[index].Type == "compaction" {
			compactionIndex = index
		}
	}
	if compactionIndex < 0 || compactionIndex >= len(branch)-2 {
		t.Fatalf("compaction index = %d in branch %#v", compactionIndex, branch)
	}
}

func TestSessionRuntimeRejectsConcurrentPromptDuringRetryPolicy(t *testing.T) {
	provider := testFaux(1000)
	provider.SetResponses([]faux.ResponseStep{runtimeError(provider, "503 overloaded")})
	runtime, _ := newTestRuntime(t, provider, map[string]any{
		"compaction": map[string]any{"enabled": false},
		"retry":      map[string]any{"enabled": true, "maxRetries": 2, "baseDelayMs": 1},
	})
	retryStarted := make(chan struct{})
	runtime.sleep = func(ctx context.Context, _ time.Duration) error {
		close(retryStarted)
		<-ctx.Done()
		return ctx.Err()
	}
	firstDone := make(chan error, 1)
	go func() { firstDone <- runtime.Prompt(context.Background(), "first") }()
	select {
	case <-retryStarted:
	case <-time.After(time.Second):
		t.Fatal("retry policy did not start")
	}
	err := runtime.Prompt(context.Background(), "second")
	const want = "Agent is already processing. Specify streamingBehavior ('steer' or 'followUp') to queue the message."
	if err == nil || err.Error() != want {
		t.Fatalf("concurrent prompt error = %v, want %q", err, want)
	}
	if provider.State().CallCount != 1 {
		t.Fatalf("provider calls after concurrent prompt = %d, want 1", provider.State().CallCount)
	}
	runtime.Abort()
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
}

func TestSessionRuntimeManualCompactionDisconnectsAndWaitsForActiveRun(t *testing.T) {
	provider := testFaux(1000)
	requestStarted := make(chan struct{})
	provider.SetResponses([]faux.ResponseStep{faux.Factory(func(ctx context.Context, _ ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
		close(requestStarted)
		<-ctx.Done()
		return nil, ctx.Err()
	})})
	runtime, manager := newTestRuntime(t, provider, map[string]any{
		"compaction": map[string]any{"enabled": true, "reserveTokens": 50, "keepRecentTokens": 1},
		"retry":      map[string]any{"enabled": false},
	})
	if _, err := manager.AppendMessage(userMessage("seed request")); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AppendMessage(runtimeAssistant(provider, "seed response", 100)); err != nil {
		t.Fatal(err)
	}
	runtime.RefreshContext()
	idleBeforeSummary := false
	runtime.complete = func(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
		idleBeforeSummary = !runtime.agent.State().IsStreaming
		return runtimeAssistant(provider, "## Goal\nManual compacted", 10), nil
	}

	promptDone := make(chan error, 1)
	go func() { promptDone <- runtime.Prompt(context.Background(), "active request") }()
	select {
	case <-requestStarted:
	case <-time.After(time.Second):
		t.Fatal("active request did not start")
	}
	if _, err := runtime.Compact(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-promptDone:
		if err != nil {
			t.Fatalf("aborted prompt error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("aborted prompt did not settle")
	}
	if !idleBeforeSummary {
		t.Fatal("manual compaction snapshotted while the agent run was still active")
	}
	for _, entry := range manager.GetEntries() {
		if entry.Type != "message" {
			continue
		}
		if assistant := asAssistant(decodeSessionMessage(entry.Message)); assistant != nil && assistant.StopReason == ai.StopReasonAborted {
			t.Fatalf("aborted assistant was persisted during manual compaction: %#v", assistant)
		}
	}
	entriesBeforeReconnect := len(manager.GetEntries())
	provider.AppendResponses([]faux.ResponseStep{runtimeAssistant(provider, "after reconnect", 10)})
	if err := runtime.Prompt(context.Background(), "after compact"); err != nil {
		t.Fatal(err)
	}
	if entriesAfterReconnect := len(manager.GetEntries()); entriesAfterReconnect != entriesBeforeReconnect+2 {
		t.Fatalf("entries after reconnect = %d, want %d", entriesAfterReconnect, entriesBeforeReconnect+2)
	}
}

func TestSessionRuntimeManualCompactionWaitsForRetryPolicyIdle(t *testing.T) {
	provider := testFaux(1000)
	provider.SetResponses([]faux.ResponseStep{runtimeError(provider, "503 overloaded")})
	runtime, manager := newTestRuntime(t, provider, map[string]any{
		"compaction": map[string]any{"enabled": true, "reserveTokens": 50, "keepRecentTokens": 1},
		"retry":      map[string]any{"enabled": true, "maxRetries": 2, "baseDelayMs": 1},
	})
	_, _ = manager.AppendMessage(userMessage("seed request"))
	_, _ = manager.AppendMessage(runtimeAssistant(provider, "seed response", 100))
	runtime.RefreshContext()
	retryStarted := make(chan struct{})
	runtime.sleep = func(ctx context.Context, _ time.Duration) error {
		close(retryStarted)
		<-ctx.Done()
		return ctx.Err()
	}
	idleBeforeSummary := false
	runtime.complete = func(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
		runtime.mu.Lock()
		idleBeforeSummary = runtime.activeRuns == 0
		runtime.mu.Unlock()
		return runtimeAssistant(provider, "## Goal\nRetry compacted", 10), nil
	}
	promptDone := make(chan error, 1)
	go func() { promptDone <- runtime.Prompt(context.Background(), "retrying request") }()
	select {
	case <-retryStarted:
	case <-time.After(time.Second):
		t.Fatal("retry policy did not start")
	}
	if _, err := runtime.Compact(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if err := <-promptDone; err != nil {
		t.Fatalf("retrying prompt error = %v", err)
	}
	if !idleBeforeSummary {
		t.Fatal("manual compaction began before retry policy settled")
	}
}

func TestSessionRuntimeAbortPreservesQueuesUntilClearQueue(t *testing.T) {
	provider := testFaux(1000)
	runtime, _ := newTestRuntime(t, provider, map[string]any{"compaction": map[string]any{"enabled": false}})
	if err := runtime.Steer("steer"); err != nil {
		t.Fatal(err)
	}
	if err := runtime.FollowUp("follow"); err != nil {
		t.Fatal(err)
	}

	runtime.Abort()
	if !reflect.DeepEqual(runtime.steering, []string{"steer"}) || !reflect.DeepEqual(runtime.followUps, []string{"follow"}) {
		t.Fatalf("queues after abort = (%#v, %#v)", runtime.steering, runtime.followUps)
	}
	if !runtime.agent.HasQueuedMessages() {
		t.Fatal("agent queues were cleared by ordinary abort")
	}
	cleared := runtime.ClearQueue()
	if !reflect.DeepEqual(cleared.Steering, []string{"steer"}) || !reflect.DeepEqual(cleared.FollowUp, []string{"follow"}) {
		t.Fatalf("cleared queues = %#v", cleared)
	}
	if len(runtime.steering) != 0 || len(runtime.followUps) != 0 || runtime.agent.HasQueuedMessages() {
		t.Fatalf("queues remain after ClearQueue: (%#v, %#v)", runtime.steering, runtime.followUps)
	}
}

func TestSessionRuntimeTargetedCompactionAndBranchSummaryCancellation(t *testing.T) {
	t.Run("compaction", func(t *testing.T) {
		provider := testFaux(1000)
		runtime, manager := newTestRuntime(t, provider, map[string]any{
			"compaction": map[string]any{"enabled": true, "reserveTokens": 50, "keepRecentTokens": 1},
		})
		_, _ = manager.AppendMessage(userMessage("request"))
		_, _ = manager.AppendMessage(runtimeAssistant(provider, "response", 100))
		runtime.RefreshContext()
		started := make(chan context.Context, 1)
		runtime.complete = func(ctx context.Context, _ *ai.Model, _ ai.Context, _ *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
			started <- ctx
			<-ctx.Done()
			return nil, ctx.Err()
		}
		done := make(chan error, 1)
		go func() {
			_, err := runtime.Compact(context.Background(), "")
			done <- err
		}()
		select {
		case summaryContext := <-started:
			runtime.Abort()
			if summaryContext.Err() == nil {
				t.Fatal("ordinary abort did not cancel compaction")
			}
		case <-time.After(time.Second):
			t.Fatal("compaction did not start")
		}
		runtime.AbortCompaction()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("compaction cancellation error = %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("compaction cancellation did not settle")
		}
	})

	t.Run("branch summary", func(t *testing.T) {
		provider := testFaux(1000)
		runtime, manager := newTestRuntime(t, provider, map[string]any{
			"branchSummary": map[string]any{"reserveTokens": 100},
			"compaction":    map[string]any{"enabled": false},
		})
		first, _ := manager.AppendMessage(userMessage("first"))
		_, _ = manager.AppendMessage(runtimeAssistant(provider, "first answer", 10))
		_, _ = manager.AppendMessage(userMessage("second"))
		_, _ = manager.AppendMessage(runtimeAssistant(provider, "second answer", 20))
		runtime.RefreshContext()
		started := make(chan context.Context, 1)
		runtime.complete = func(ctx context.Context, _ *ai.Model, _ ai.Context, _ *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
			started <- ctx
			<-ctx.Done()
			return nil, ctx.Err()
		}
		done := make(chan NavigateTreeResult, 1)
		errs := make(chan error, 1)
		go func() {
			result, err := runtime.NavigateTree(context.Background(), first, NavigateTreeOptions{Summarize: true})
			done <- result
			errs <- err
		}()
		select {
		case summaryContext := <-started:
			runtime.Abort()
			if summaryContext.Err() == nil {
				t.Fatal("ordinary abort did not cancel branch summary")
			}
		case <-time.After(time.Second):
			t.Fatal("branch summary did not start")
		}
		runtime.AbortBranchSummary()
		select {
		case result := <-done:
			if err := <-errs; err != nil || !result.Cancelled || !result.Aborted {
				t.Fatalf("branch cancellation = (%#v, %v)", result, err)
			}
		case <-time.After(time.Second):
			t.Fatal("branch cancellation did not settle")
		}
	})
}

func TestSessionRuntimeListenersEmitInSubscriptionOrder(t *testing.T) {
	provider := testFaux(1000)
	runtime, _ := newTestRuntime(t, provider, map[string]any{"compaction": map[string]any{"enabled": false}})
	for iteration := 0; iteration < 100; iteration++ {
		order := []int{}
		unsubscribers := make([]func(), 0, 3)
		for listener := 1; listener <= 3; listener++ {
			unsubscribers = append(unsubscribers, runtime.Subscribe(func(any) { order = append(order, listener) }))
		}
		runtime.emit(AgentSettledEvent{})
		for _, unsubscribe := range unsubscribers {
			unsubscribe()
		}
		if !reflect.DeepEqual(order, []int{1, 2, 3}) {
			t.Fatalf("iteration %d listener order = %#v", iteration, order)
		}
	}
}

func TestLongFauxSessionCompactsAtHarnessBoundary(t *testing.T) {
	provider := testFaux(200)
	provider.SetResponses([]faux.ResponseStep{
		runtimeAssistant(provider, "one", 50), runtimeAssistant(provider, "two", 100),
		runtimeAssistant(provider, "three", 160), runtimeAssistant(provider, "## Goal\nCompacted", 10),
	})
	runtime, manager := newTestRuntime(t, provider, map[string]any{
		"compaction": map[string]any{"enabled": true, "reserveTokens": 50, "keepRecentTokens": 8},
		"retry":      map[string]any{"enabled": false},
	})
	for _, prompt := range []string{
		"first " + strings.Repeat("a", 200),
		"second " + strings.Repeat("b", 200),
		"third " + strings.Repeat("c", 200),
	} {
		if err := runtime.Prompt(context.Background(), prompt); err != nil {
			t.Fatal(err)
		}
	}
	branch := manager.GetBranch()
	if branch[len(branch)-1].Type != "compaction" {
		t.Fatalf("last entry = %#v", branch[len(branch)-1])
	}
	before := projectSessionEntries(branch[:len(branch)-1])
	want, err := harness.PrepareLegacyCompaction(before, harness.CompactionSettings{Enabled: true, ReserveTokens: 50, KeepRecentTokens: 8})
	if err != nil {
		t.Fatal(err)
	}
	compaction := branch[len(branch)-1]
	if want == nil || compaction.FirstKeptEntryID != want.FirstKeptEntryID || compaction.TokensBefore != float64(want.TokensBefore) {
		t.Fatalf("compaction boundary=(%s,%g), want=(%#v)", compaction.FirstKeptEntryID, compaction.TokensBefore, want)
	}
	usage := runtime.GetContextUsage()
	if usage == nil || usage.Tokens != nil || usage.Percent != nil {
		t.Fatalf("post-compaction usage = %#v", usage)
	}

	provider.AppendResponses([]faux.ResponseStep{runtimeAssistant(provider, "after", 20)})
	if err := runtime.Prompt(context.Background(), "after compaction"); err != nil {
		t.Fatal(err)
	}
	usage = runtime.GetContextUsage()
	state := runtime.State()
	lastAssistant := asAssistant(state.Messages[len(state.Messages)-1])
	wantTokens := harness.CalculateContextTokens(lastAssistant.Usage)
	if usage == nil || usage.Tokens == nil || *usage.Tokens != wantTokens {
		t.Fatalf("post-response usage = %#v", usage)
	}
}

func TestNavigateTreeCreatesBranchSummary(t *testing.T) {
	provider := testFaux(1000)
	provider.SetResponses([]faux.ResponseStep{runtimeAssistant(provider, "## Goal\nBranch work", 10)})
	runtime, manager := newTestRuntime(t, provider, map[string]any{
		"branchSummary": map[string]any{"reserveTokens": 100}, "compaction": map[string]any{"enabled": false},
	})
	first, _ := manager.AppendMessage(userMessage("first"))
	_, _ = manager.AppendMessage(runtimeAssistant(provider, "first answer", 10))
	_, _ = manager.AppendMessage(userMessage("second"))
	previousLeaf, _ := manager.AppendMessage(runtimeAssistant(provider, "second answer", 20))
	runtime.RefreshContext()
	result, err := runtime.NavigateTree(context.Background(), first, NavigateTreeOptions{Summarize: true, Label: "return"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Cancelled || result.EditorText != "first" || result.SummaryEntry == nil || result.SummaryEntry.Type != "branch_summary" {
		t.Fatalf("result = %#v", result)
	}
	if result.SummaryEntry.ParentID != nil || result.SummaryEntry.FromID != previousLeaf {
		t.Fatalf("summary location = %#v", result.SummaryEntry)
	}
	if label := manager.GetLabel(result.SummaryEntry.ID); label == nil || *label != "return" {
		t.Fatalf("label = %#v", label)
	}
}

// After /tree moves to before a thinking change, the next prompt records the
// live level on the new branch, so a resume restores it (upstream #11451).
func TestPromptRecordsThinkingLevelAfterTreeNavigation(t *testing.T) {
	contextWindow, maxTokens := float64(100000), float64(100)
	provider := faux.New(faux.Options{API: "faux", Provider: "faux", Models: []faux.ModelDefinition{{ID: "faux-1", Reasoning: true, ContextWindow: &contextWindow, MaxTokens: &maxTokens}}})
	provider.SetResponses([]faux.ResponseStep{runtimeAssistant(provider, "answer", 10)})
	runtime, manager := newTestRuntime(t, provider, map[string]any{"compaction": map[string]any{"enabled": false}})
	if err := runtime.SetThinkingLevel(ai.ModelThinkingLow); err != nil {
		t.Fatal(err)
	}
	first, _ := manager.AppendMessage(userMessage("first"))
	_, _ = manager.AppendMessage(runtimeAssistant(provider, "first answer", 10))
	if err := runtime.SetThinkingLevel(ai.ModelThinkingHigh); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.NavigateTree(context.Background(), first, NavigateTreeOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Prompt(context.Background(), "again"); err != nil {
		t.Fatal(err)
	}
	if level := manager.BuildSessionContext().ThinkingLevel; level != string(ai.ModelThinkingHigh) {
		t.Fatalf("branch thinking level = %q, want high", level)
	}
}

// A context edit on a sibling branch does not hide a message from the branch being summarized (upstream #11680).
func TestNavigateTreeSummaryIgnoresSiblingBranchEdits(t *testing.T) {
	provider := testFaux(1000)
	var prompt string
	provider.SetResponses([]faux.ResponseStep{faux.Factory(func(_ context.Context, request ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
		if user, ok := request.Messages[0].(*ai.UserMessage); ok && user.Content.Text != nil {
			prompt = *user.Content.Text
		} else if ok {
			for _, block := range user.Content.Blocks {
				if text, isText := block.(*ai.TextContent); isText {
					prompt += text.Text
				}
			}
		}
		return runtimeAssistant(provider, "## Goal\nsummary", 10), nil
	})})
	runtime, manager := newTestRuntime(t, provider, map[string]any{"compaction": map[string]any{"enabled": false}})
	first, _ := manager.AppendMessage(userMessage("first"))
	answer, _ := manager.AppendMessage(runtimeAssistant(provider, "sibling-hidden answer", 10))
	if _, err := manager.AppendContextEdit(answer, json.RawMessage(`null`)); err != nil {
		t.Fatal(err)
	}
	if err := manager.Branch(answer); err != nil {
		t.Fatal(err)
	}
	_, _ = manager.AppendMessage(userMessage("third"))
	_, _ = manager.AppendMessage(runtimeAssistant(provider, "third answer", 10))
	runtime.RefreshContext()
	if _, err := runtime.NavigateTree(context.Background(), first, NavigateTreeOptions{Summarize: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompt, "sibling-hidden answer") || !strings.Contains(prompt, "third answer") {
		t.Fatalf("summary prompt = %q", prompt)
	}
}

func TestNavigateTreeRejectsActiveResponse(t *testing.T) {
	provider := testFaux(1000)
	started := make(chan struct{})
	provider.SetResponses([]faux.ResponseStep{faux.Factory(func(
		ctx context.Context,
		_ ai.Context,
		_ *ai.StreamOptions,
		_ faux.State,
		_ *ai.Model,
	) (*ai.AssistantMessage, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	})})
	runtime, manager := newTestRuntime(t, provider, map[string]any{
		"compaction": map[string]any{"enabled": false},
		"retry":      map[string]any{"enabled": false},
	})
	target, err := manager.AppendMessage(userMessage("seed"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AppendMessage(runtimeAssistant(provider, "seed reply", 10)); err != nil {
		t.Fatal(err)
	}
	runtime.RefreshContext()

	promptDone := make(chan error, 1)
	go func() { promptDone <- runtime.Prompt(context.Background(), "active") }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("active response did not start")
	}
	leafBefore := manager.GetLeafID()
	_, err = runtime.NavigateTree(context.Background(), target, NavigateTreeOptions{})
	const want = "Wait for the current response to finish before navigating the session tree."
	if err == nil || err.Error() != want {
		t.Fatalf("navigation error = %v, want %q", err, want)
	}
	if got := manager.GetLeafID(); !reflect.DeepEqual(got, leafBefore) {
		t.Fatalf("navigation changed leaf from %#v to %#v", leafBefore, got)
	}

	runtime.Abort()
	select {
	case err := <-promptDone:
		if err != nil {
			t.Fatalf("aborted prompt error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("aborted response did not settle")
	}
}

func TestSessionRuntimeResolvesModelHeadersForSummaryRequests(t *testing.T) {
	tests := []struct {
		name string
		run  func(*testing.T, *SessionRuntime, *sessionstore.SessionManager, *faux.Provider)
	}{
		{
			name: "compaction",
			run: func(t *testing.T, runtime *SessionRuntime, manager *sessionstore.SessionManager, provider *faux.Provider) {
				t.Helper()
				_, _ = manager.AppendMessage(userMessage("first request"))
				_, _ = manager.AppendMessage(runtimeAssistant(provider, "first answer", 10))
				_, _ = manager.AppendMessage(userMessage("second request"))
				runtime.RefreshContext()
				if _, err := runtime.Compact(context.Background(), ""); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "branch summary",
			run: func(t *testing.T, runtime *SessionRuntime, manager *sessionstore.SessionManager, provider *faux.Provider) {
				t.Helper()
				first, _ := manager.AppendMessage(userMessage("first"))
				_, _ = manager.AppendMessage(runtimeAssistant(provider, "first answer", 10))
				_, _ = manager.AppendMessage(userMessage("second"))
				_, _ = manager.AppendMessage(runtimeAssistant(provider, "second answer", 20))
				runtime.RefreshContext()
				if _, err := runtime.NavigateTree(context.Background(), first, NavigateTreeOptions{Summarize: true}); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			provider := testFaux(1000)
			seenHeaders := make([]map[string]string, 0, 2)
			response := faux.ResponseFactory(func(_ context.Context, _ ai.Context, _ *ai.StreamOptions, _ faux.State, model *ai.Model) (*ai.AssistantMessage, error) {
				headers := map[string]string{}
				if model.Headers != nil {
					for name, value := range *model.Headers {
						headers[name] = value
					}
				}
				seenHeaders = append(seenHeaders, headers)
				return runtimeAssistant(provider, "summary", 10), nil
			})
			provider.SetResponses([]faux.ResponseStep{response, response})
			resolveCalls := 0
			runtime, manager := newTestRuntimeWithHeaders(t, provider, map[string]any{
				"compaction":    map[string]any{"enabled": true, "reserveTokens": 50, "keepRecentTokens": 1},
				"branchSummary": map[string]any{"reserveTokens": 100},
			}, func(_ context.Context, _ *ai.Model, apiKey *string, env ai.ProviderEnv) (*map[string]string, error) {
				if apiKey == nil || *apiKey != "test" {
					t.Fatalf("header resolver api key = %#v", apiKey)
				}
				if env != nil {
					t.Fatalf("header resolver environment = %#v", env)
				}
				resolveCalls++
				headers := map[string]string{"X-Dynamic": "request-time"}
				return &headers, nil
			})

			test.run(t, runtime, manager, provider)
			if resolveCalls == 0 || len(seenHeaders) == 0 {
				t.Fatalf("resolver calls = %d, provider requests = %d", resolveCalls, len(seenHeaders))
			}
			for _, headers := range seenHeaders {
				if headers["X-Dynamic"] != "request-time" {
					t.Fatalf("provider headers = %#v", headers)
				}
			}
		})
	}
}

func TestSessionRuntimeAddsOpencodeSessionAffinityHeaders(t *testing.T) {
	contextWindow, maxTokens := 100000.0, 100.0
	newProvider := func(providerID string) *faux.Provider {
		return faux.New(faux.Options{
			API: "faux", Provider: ai.ProviderID(providerID),
			Models:    []faux.ModelDefinition{{ID: "faux-1", ContextWindow: &contextWindow, MaxTokens: &maxTokens}},
			TokenSize: faux.FixedTokenSize(1000),
		})
	}
	for _, test := range []struct {
		name       string
		providerID string
		wantAdded  bool
	}{
		{name: "opencode", providerID: "opencode", wantAdded: true},
		{name: "opencode-go", providerID: "opencode-go", wantAdded: true},
		{name: "other provider", providerID: "faux", wantAdded: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider := newProvider(test.providerID)
			var seenHeaders map[string]string
			response := faux.ResponseFactory(func(_ context.Context, _ ai.Context, _ *ai.StreamOptions, _ faux.State, model *ai.Model) (*ai.AssistantMessage, error) {
				seenHeaders = map[string]string{}
				if model.Headers != nil {
					for name, value := range *model.Headers {
						seenHeaders[name] = value
					}
				}
				return runtimeAssistant(provider, "done", 10), nil
			})
			provider.SetResponses([]faux.ResponseStep{response})
			runtime, manager := newTestRuntimeWithHeaders(t, provider, map[string]any{
				"compaction": map[string]any{"enabled": false},
			}, func(context.Context, *ai.Model, *string, ai.ProviderEnv) (*map[string]string, error) {
				headers := map[string]string{"X-Config": "resolved"}
				return &headers, nil
			})
			if err := runtime.Prompt(context.Background(), "hello"); err != nil {
				t.Fatal(err)
			}
			if seenHeaders["X-Config"] != "resolved" {
				t.Fatalf("configured headers dropped: %#v", seenHeaders)
			}
			if !test.wantAdded {
				if _, exists := seenHeaders["x-opencode-session"]; exists {
					t.Fatalf("unexpected session headers for %s: %#v", test.providerID, seenHeaders)
				}
				return
			}
			if seenHeaders["x-opencode-session"] != manager.GetSessionID() || seenHeaders["x-opencode-client"] != "pi" {
				t.Fatalf("session affinity headers = %#v (session %q)", seenHeaders, manager.GetSessionID())
			}
		})
	}
}

func newTestRuntime(t *testing.T, provider *faux.Provider, settings map[string]any) (*SessionRuntime, *sessionstore.SessionManager) {
	return newTestRuntimeWithHeaders(t, provider, settings, nil)
}

func TestSessionRuntimeExpandsSlashResourcesBeforeAgentPrompt(t *testing.T) {
	provider := testFaux(100000)
	provider.SetResponses([]faux.ResponseStep{runtimeAssistant(provider, "done", 10)})
	runtime, _ := newTestRuntime(t, provider, map[string]any{"compaction": map[string]any{"enabled": false}})
	runtime.slashResolver.Store(&SlashResolver{PromptTemplates: []PromptTemplate{{Name: "review", Content: "Review $1"}}})
	if err := runtime.Prompt(context.Background(), "/review file.go"); err != nil {
		t.Fatal(err)
	}
	state := runtime.State()
	var expanded string
	for _, message := range state.Messages {
		if text := userMessageText(message); text != "" {
			expanded = text
			break
		}
	}
	if expanded != "Review file.go" {
		t.Fatalf("messages = %#v", state.Messages)
	}

	provider.SetResponses([]faux.ResponseStep{runtimeAssistant(provider, "unused", 10)})
	runtime.slashResolver.Store(&SlashResolver{ExecuteExtension: func(name, args string) (bool, error) {
		return name == "handled" && args == "now", nil
	}})
	before := len(runtime.State().Messages)
	if err := runtime.Prompt(context.Background(), "/handled now"); err != nil {
		t.Fatal(err)
	}
	if len(runtime.State().Messages) != before || provider.PendingResponseCount() != 1 {
		t.Fatalf("handled command reached provider: messages=%d pending=%d", len(runtime.State().Messages), provider.PendingResponseCount())
	}
}

func newTestRuntimeWithHeaders(t *testing.T, provider *faux.Provider, settings map[string]any, getModelHeaders engine.GetModelHeadersFunc) (*SessionRuntime, *sessionstore.SessionManager) {
	t.Helper()
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	settingsManager, err := config.NewSettingsManager(root, config.WithAgentDir(agentDir))
	if err != nil {
		t.Fatal(err)
	}
	manager, err := sessionstore.InMemory(root)
	if err != nil {
		t.Fatal(err)
	}
	created := engine.NewAgent(
		provider.StreamSimple, engine.WithInitialState(engine.AgentState{Model: provider.GetModel(), SystemPrompt: "test", Messages: engine.AgentMessages{}, Tools: []engine.AgentTool{}}),
		engine.WithConvertToLLM(ConvertToLLM),
	)
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settingsManager, StreamFn: provider.StreamSimple,
		GetAPIKey:       func(context.Context, ai.ProviderID) (*string, error) { return stringPointer("test"), nil },
		GetModelHeaders: getModelHeaders,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runtime.Dispose)
	return runtime, manager
}

func testFaux(contextWindow float64) *faux.Provider {
	maxTokens := float64(100)
	return faux.New(faux.Options{
		API: "faux", Provider: "faux",
		Models:    []faux.ModelDefinition{{ID: "faux-1", ContextWindow: &contextWindow, MaxTokens: &maxTokens}},
		TokenSize: faux.FixedTokenSize(1000),
	})
}

func runtimeAssistant(provider *faux.Provider, text string, tokens int64) *ai.AssistantMessage {
	message := faux.AssistantMessage(text)
	model := provider.GetModel()
	message.API = model.API
	message.Provider = model.Provider
	message.Model = model.ID
	message.Usage = ai.Usage{Input: tokens, TotalTokens: tokens, Cost: ai.Cost{}}
	return message
}

func runtimeError(provider *faux.Provider, text string) *ai.AssistantMessage {
	message := runtimeAssistant(provider, "", 0)
	message.StopReason = ai.StopReasonError
	message.ErrorMessage = stringPointer(text)
	return message
}

func stringPointer(value string) *string { return &value }

// Two prompts that reach an idle session together start one run; the second queues into it by its
// streaming behavior instead of failing (pi 1.8 #12186).
func TestSessionRuntimeSameTimePromptsShareOneRun(t *testing.T) {
	provider := testFaux(1000)
	var runtime *SessionRuntime
	// The first run lasts until the other prompt is queued, so the second can only join it.
	first := faux.Factory(func(context.Context, ai.Context, *ai.StreamOptions, faux.State, *ai.Model) (*ai.AssistantMessage, error) {
		for deadline := time.Now().Add(5 * time.Second); runtime.PendingMessageCount() == 0; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				return nil, errors.New("the second prompt was never queued")
			}
		}
		return runtimeAssistant(provider, "one", 10), nil
	})
	provider.SetResponses([]faux.ResponseStep{first, runtimeAssistant(provider, "two", 10)})
	runtime, manager := newTestRuntime(t, provider, map[string]any{"compaction": map[string]any{"enabled": false}})
	arrived, release := make(chan struct{}, 2), make(chan struct{})
	var held atomic.Int32
	runtime.getAPIKey = func(context.Context, ai.ProviderID) (*string, error) {
		if held.Add(1) <= 2 {
			arrived <- struct{}{}
			<-release
		}
		key := "key"
		return &key, nil
	}
	followUp := &PromptOptions{StreamingBehavior: extensions.DeliverFollowUp}
	done := make(chan error, 2)
	for _, text := range []string{"first", "second"} {
		go func() { done <- runtime.PromptWithOptions(context.Background(), text, followUp) }()
	}
	<-arrived
	<-arrived
	close(release)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if err := runtime.WaitForIdle(context.Background()); err != nil {
		t.Fatal(err)
	}
	users := 0
	for _, entry := range manager.GetEntries() {
		if message, err := entry.DecodedMessage(); err == nil {
			if _, ok := message.(*ai.UserMessage); ok {
				users++
			}
		}
	}
	if users != 2 || provider.State().CallCount != 2 {
		t.Fatalf("user messages = %d, provider calls = %d; want both prompts answered", users, provider.State().CallCount)
	}
}
