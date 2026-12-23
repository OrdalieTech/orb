package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/providers/faux"
	"github.com/OrdalieTech/orb/chat"
	"github.com/OrdalieTech/orb/chat/telegram"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/internal/toolenv"
)

// acpClient drives `orb --mode acp` over its stdio, as an editor or a chat platform's ACP client does.
type acpClient struct {
	t      *testing.T
	in     *io.PipeWriter
	out    *bufio.Reader
	done   chan int
	nextID int
}

// scriptedRuntime is the real runtime (settings, plugins, the system prompt
// with a client's prompt in it) on a scripted model.
func scriptedRuntime(provider *faux.Provider) cliDependencies {
	return cliDependencies{createRuntime: func(cwd string, args CLIArgs, prior engine.AgentMessages) (runtimeInputs, error) {
		inputs, err := createRuntimeInputs(cwd, args, prior)
		if err != nil {
			return inputs, err
		}
		state := inputs.Agent.State()
		state.Model = provider.GetModel()
		inputs.Agent = engine.NewAgent(provider.StreamSimple, engine.WithInitialState(state), engine.WithConvertToLLM(agent.ConvertToLLM))
		inputs.StreamFn = provider.StreamSimple
		inputs.AvailableModels = func() []ai.Model { return []ai.Model{*provider.GetModel()} }
		inputs.GetAPIKey, inputs.GetRequestAuth, inputs.ModelRegistry = nil, nil, nil
		return inputs, nil
	}}
}

func startACP(t *testing.T, provider *faux.Provider) *acpClient {
	t.Helper()
	return startACPIn(context.Background(), t, provider)
}

// startACPIn runs `orb --mode acp` with flags in ctx, which may carry the
// native store.
func startACPIn(ctx context.Context, t *testing.T, provider *faux.Provider, flags ...string) *acpClient {
	t.Helper()
	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	client := &acpClient{t: t, in: stdinWriter, out: bufio.NewReader(stdoutReader), done: make(chan int, 1)}
	go func() {
		client.done <- runCLIWithDependencies(ctx, append([]string{"--mode", "acp"}, flags...), cliStreams{
			Stdin: stdinReader, Stdout: stdoutWriter, Stderr: io.Discard,
		}, scriptedRuntime(provider))
		_ = stdoutWriter.Close()
	}()
	return client
}

func (client *acpClient) call(method string, params any) (map[string]any, []map[string]any) {
	client.t.Helper()
	client.nextID++
	id := client.nextID
	frame, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if _, err := client.in.Write(append(frame, '\n')); err != nil {
		client.t.Fatal(err)
	}
	var notifications []map[string]any
	deadline := time.AfterFunc(10*time.Second, func() { _ = client.in.CloseWithError(io.ErrUnexpectedEOF) })
	defer deadline.Stop()
	for {
		line, err := client.out.ReadBytes('\n')
		if err != nil {
			client.t.Fatalf("%s: %v", method, err)
		}
		var message map[string]any
		if err := json.Unmarshal(line, &message); err != nil {
			client.t.Fatalf("%s: frame %q: %v", method, line, err)
		}
		if message["id"] == float64(id) {
			return message, notifications
		}
		notifications = append(notifications, message)
	}
}

func (client *acpClient) close() {
	client.t.Helper()
	_ = client.in.Close()
	if code := <-client.done; code != 0 {
		client.t.Fatalf("orb --mode acp exited %d", code)
	}
}

func updates(notifications []map[string]any, kind string) []map[string]any {
	var found []map[string]any
	for _, notification := range notifications {
		params, _ := notification["params"].(map[string]any)
		update, _ := params["update"].(map[string]any)
		if update["sessionUpdate"] == kind {
			found = append(found, update)
		}
	}
	return found
}

func TestACPClientRunsAndReopensAnOrbSession(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "notes.txt"), []byte("the launch is on Tuesday"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	t.Setenv("HOME", root)
	t.Setenv(config.EnvAgentDir, filepath.Join(root, "agent"))

	provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
	var systemPrompt string
	provider.SetResponses([]faux.ResponseStep{
		faux.Factory(func(_ context.Context, request ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
			systemPrompt = *request.SystemPrompt
			return faux.AssistantMessage(faux.ToolCall("read", map[string]any{"path": "notes.txt"}), faux.AssistantMessageOptions{StopReason: ai.StopReasonToolUse}), nil
		}),
		faux.AssistantMessage("Tuesday."),
		faux.AssistantMessage("", faux.AssistantMessageOptions{StopReason: ai.StopReasonError, ErrorMessage: new("provider unavailable")}),
	})
	client := startACP(t, provider)

	initialized, _ := client.call("initialize", map[string]any{"protocolVersion": 2, "clientCapabilities": map[string]any{}})
	result := initialized["result"].(map[string]any)
	if result["protocolVersion"] != float64(2) || result["agentInfo"].(map[string]any)["name"] != "orb" {
		t.Fatalf("initialize = %v", initialized)
	}

	// A client's harness prompt replaces Orb's base prompt, as --system-prompt does.
	created, _ := client.call("session/new", map[string]any{
		"cwd": project, "mcpServers": []any{}, "systemPrompt": "CLIENT_BASE: you answer in the team channel.",
		"_meta": map[string]any{"sessionTitle": "launch planning"},
	})
	sessionID, _ := created["result"].(map[string]any)["sessionId"].(string)
	if sessionID == "" {
		t.Fatalf("session/new = %v", created)
	}

	answered, notifications := client.call("session/prompt", map[string]any{
		"sessionId": sessionID, "prompt": []any{map[string]any{"type": "text", "text": "When is the launch?"}},
	})
	if result, _ := answered["result"].(map[string]any); result["stopReason"] != "end_turn" {
		t.Fatalf("prompt = %v", answered)
	}
	if strings.Count(systemPrompt, "CLIENT_BASE") != 1 {
		t.Fatalf("system prompt = %q", systemPrompt)
	}
	calls, results := updates(notifications, "tool_call"), updates(notifications, "tool_call_update")
	if len(calls) != 1 || calls[0]["kind"] != "read" || len(results) != 1 || results[0]["status"] != "completed" ||
		!strings.Contains(results[0]["content"].([]any)[0].(map[string]any)["content"].(map[string]any)["text"].(string), "Tuesday") {
		t.Fatalf("tool updates = %v / %v", calls, results)
	}
	if chunks := updates(notifications, "agent_message_chunk"); len(chunks) == 0 || chunks[len(chunks)-1]["content"].(map[string]any)["text"] != "Tuesday." {
		t.Fatalf("message chunks = %v", chunks)
	}
	// The answer, and not the tool call before it, is announced once, right after its last chunk.
	var answers []int
	for i, notification := range notifications {
		if notification["method"] == "_session/answered" && notification["params"].(map[string]any)["sessionId"] == sessionID {
			answers = append(answers, i)
		}
	}
	if len(answers) != 1 || updates(notifications[answers[0]-1:answers[0]], "agent_message_chunk") == nil {
		t.Fatalf("_session/answered at %v in %v", answers, notifications)
	}
	if usage := notifications[len(notifications)-1]; usage["method"] != "_goose/unstable/session/update" {
		t.Fatalf("last notification = %v, want the turn's usage", usage)
	}

	// A failed model call fails the prompt request; the session stays usable.
	failed, _ := client.call("session/prompt", map[string]any{
		"sessionId": sessionID, "prompt": []any{map[string]any{"type": "text", "text": "And the venue?"}},
	})
	if failed["error"].(map[string]any)["message"] != "provider unavailable" {
		t.Fatalf("failed prompt = %v", failed)
	}
	client.close()

	// Another connection, as after a restart, loads the stored conversation.
	client = startACP(t, provider)
	client.call("initialize", map[string]any{"protocolVersion": 1})
	loaded, history := client.call("session/load", map[string]any{"sessionId": sessionID, "cwd": project, "mcpServers": []any{}})
	if loaded["error"] != nil {
		t.Fatalf("session/load = %v", loaded)
	}
	// A client that resumes a conversation picks its model from these, as after session/new.
	if options, _ := loaded["result"].(map[string]any)["configOptions"].([]any); len(options) == 0 || options[0].(map[string]any)["id"] != "model" {
		t.Fatalf("session/load config options = %v", loaded)
	}
	users, replies := updates(history, "user_message_chunk"), updates(history, "agent_message_chunk")
	if len(users) != 2 || users[0]["content"].(map[string]any)["text"] != "When is the launch?" ||
		len(replies) != 1 || replies[0]["content"].(map[string]any)["text"] != "Tuesday." {
		t.Fatalf("replayed history = %v", history)
	}
	client.close()
}

// One agent, two fronts: what a Telegram conversation asks it to remember, its
// ACP sessions know.
func TestTelegramAndACPConversationsShareTheAgentsMemory(t *testing.T) {
	root := t.TempDir()
	project, agentDir := filepath.Join(root, "workspace"), filepath.Join(root, "agent")
	for _, dir := range []string{project, agentDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(`{"plugins":{"memory":true}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	t.Setenv("HOME", root)
	t.Setenv(config.EnvAgentDir, agentDir)

	provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
	var acpPrompt string
	var telegramTools, acpTools []string
	toolNames := func(request ai.Context) (names []string) {
		if request.Tools != nil {
			for _, tool := range *request.Tools {
				names = append(names, tool.Name)
			}
		}
		return names
	}
	provider.SetResponses([]faux.ResponseStep{
		faux.Factory(func(_ context.Context, request ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
			telegramTools = toolNames(request)
			return faux.AssistantMessage(faux.ToolCall("memory", map[string]any{"action": "profile", "op": "add", "content": "The launch is on Tuesday."}), faux.AssistantMessageOptions{StopReason: ai.StopReasonToolUse}), nil
		}),
		faux.AssistantMessage("Noted."),
		faux.Factory(func(_ context.Context, request ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
			acpPrompt, acpTools = *request.SystemPrompt, toolNames(request)
			return faux.AssistantMessage("Tuesday."), nil
		}),
	})
	dependencies := scriptedRuntime(provider)

	// A Bot API with one message from a teammate, then an idle long poll.
	replies := make(chan string, 8)
	delivered := false
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var params map[string]any
		_ = json.NewDecoder(r.Body).Decode(&params)
		result := any(true)
		switch r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:] {
		case "getMe":
			result = map[string]any{"id": 42, "is_bot": true, "username": "orbbot", "first_name": "orb"}
		case "getUpdates":
			if delivered {
				<-r.Context().Done()
				return
			}
			delivered = true
			result = []any{map[string]any{"update_id": 1, "message": map[string]any{
				"message_id": 1, "date": time.Now().Unix(), "text": "Remember that the launch is on Tuesday.",
				"chat": map[string]any{"id": 7, "type": "private"}, "from": map[string]any{"id": 7, "is_bot": false, "first_name": "Ana"},
			}}}
		case "sendMessage", "editMessageText":
			replies <- params["text"].(string)
			result = map[string]any{"message_id": 2, "date": time.Now().Unix(), "chat": map[string]any{"id": 7, "type": "private"}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
	}))
	defer api.Close()
	adapter, err := telegram.New(telegram.Options{Token: "test", BaseURL: api.URL})
	if err != nil {
		t.Fatal(err)
	}
	cli := ParseArgs(nil)
	cli.useUnknownModel = true
	agents := acpHost{args: cli, dependencies: dependencies, streams: cliStreams{Stderr: io.Discard}}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- runLocalChat(ctx, filepath.Join(agentDir, "chat", "telegram"), []chat.Adapter{adapter},
			[]func(context.Context, func(chat.Message) error) error{adapter.Poll}, nil,
			func(chat.Message) error { return nil }, []chat.LocalProviderOption{agentWorkspace(agents, project, []chat.Adapter{adapter})}, nil, agents.streams)
	}()
	for reply := ""; reply != "Noted."; {
		select {
		case reply = <-replies:
		case <-time.After(10 * time.Second):
			t.Fatal("no reply on Telegram")
		}
	}
	stop()
	if code := <-done; code != 0 {
		t.Fatalf("chat exited %d", code)
	}

	client := startACP(t, provider)
	client.call("initialize", map[string]any{"protocolVersion": 1})
	created, _ := client.call("session/new", map[string]any{"cwd": project, "mcpServers": []any{}})
	client.call("session/prompt", map[string]any{
		"sessionId": created["result"].(map[string]any)["sessionId"], "prompt": []any{map[string]any{"type": "text", "text": "When is the launch?"}},
	})
	client.close()
	if !strings.Contains(acpPrompt, "The launch is on Tuesday.") {
		t.Fatalf("the ACP session's prompt lacks the memory: %q", acpPrompt)
	}
	// Telegram takes files, so its conversation can send them; an ACP session
	// has no conversation to send to.
	if !slices.Contains(telegramTools, "send_file") || slices.Contains(acpTools, "send_file") {
		t.Fatalf("send_file: telegram tools %v, ACP tools %v", telegramTools, acpTools)
	}
}

// A team agent's tools never see its credentials.
func TestTeamAgentShellSeesNoSecret(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the shell lists its environment with env")
	}
	root := t.TempDir()
	project := filepath.Join(root, "workspace")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	t.Setenv("HOME", root)
	t.Setenv(config.EnvAgentDir, filepath.Join(root, "agent"))
	secrets := map[string]string{"OPENROUTER_API_KEY": "sk-or-secret", "TELEGRAM_BOT_TOKEN": "tg-secret", "PLATFORM_PRIVATE_KEY": "platform-secret"}
	for name, value := range secrets {
		t.Setenv(name, value)
	}
	t.Setenv(toolenv.Allow, "")
	provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
	provider.SetResponses([]faux.ResponseStep{
		faux.AssistantMessage(faux.ToolCall("bash", map[string]any{"command": "env"}), faux.AssistantMessageOptions{StopReason: ai.StopReasonToolUse}),
		faux.AssistantMessage("Done."),
	})
	agents := teamAgent(context.Background(), scriptedRuntime(provider), cliStreams{Stderr: io.Discard})
	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	client := &acpClient{t: t, in: stdinWriter, out: bufio.NewReader(stdoutReader), done: make(chan int, 1)}
	go func() {
		_ = agents.serve(context.Background(), stdinReader, stdoutWriter)
		_ = stdoutWriter.Close()
		client.done <- 0
	}()
	client.call("initialize", map[string]any{"protocolVersion": 2})
	created, _ := client.call("session/new", map[string]any{"cwd": project, "mcpServers": []any{}})
	_, notifications := client.call("session/prompt", map[string]any{
		"sessionId": created["result"].(map[string]any)["sessionId"], "prompt": []any{map[string]any{"type": "text", "text": "Show your environment."}},
	})
	client.close()

	results := updates(notifications, "tool_call_update")
	if len(results) != 1 {
		t.Fatalf("tool results = %v", results)
	}
	shell := results[0]["content"].([]any)[0].(map[string]any)["content"].(map[string]any)["text"].(string)
	if !strings.Contains(shell, "PATH=") {
		t.Fatalf("env = %q", shell)
	}
	for name, value := range secrets {
		if strings.Contains(shell, value) {
			t.Errorf("the shell saw %s", name)
		}
	}
}

// A team agent never trusts the project it works in, even one its operator
// trusted: its tools write there, so the project's settings stay out.
func TestTeamAgentIgnoresTheProjectItWorksIn(t *testing.T) {
	root := t.TempDir()
	project, agentDir := filepath.Join(root, "workspace"), filepath.Join(root, "agent")
	if err := os.MkdirAll(filepath.Join(project, ".orb"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".orb", "settings.json"), []byte(`{"plugins":{"websearch":true}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	trusted := true
	if err := config.NewProjectTrustStore(agentDir).Set(project, &trusted); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	t.Setenv("HOME", root)
	t.Setenv(config.EnvAgentDir, agentDir)
	t.Setenv(toolenv.Allow, "")
	var tools []string
	provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
	provider.SetResponses([]faux.ResponseStep{faux.Factory(func(_ context.Context, request ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
		for _, tool := range *request.Tools {
			tools = append(tools, tool.Name)
		}
		return faux.AssistantMessage("Done."), nil
	})})
	agents := teamAgent(context.Background(), scriptedRuntime(provider), cliStreams{Stderr: io.Discard})
	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	client := &acpClient{t: t, in: stdinWriter, out: bufio.NewReader(stdoutReader), done: make(chan int, 1)}
	go func() {
		_ = agents.serve(context.Background(), stdinReader, stdoutWriter)
		_ = stdoutWriter.Close()
		client.done <- 0
	}()
	client.call("initialize", map[string]any{"protocolVersion": 2})
	created, _ := client.call("session/new", map[string]any{"cwd": project, "mcpServers": []any{}})
	client.call("session/prompt", map[string]any{
		"sessionId": created["result"].(map[string]any)["sessionId"], "prompt": []any{map[string]any{"type": "text", "text": "Hello."}},
	})
	client.close()
	if len(tools) == 0 || slices.Contains(tools, "web_search") {
		t.Fatalf("tools = %v; the project's websearch must stay off", tools)
	}
}

// One agent, two live conversations: what one saves, the other knows from
// its next turn, without its prompt changing (so a provider's cache holds) and
// without telling the saver what it already did.
func TestLiveConversationsShareMemoryAsItChanges(t *testing.T) {
	root := t.TempDir()
	project, agentDir := filepath.Join(root, "workspace"), filepath.Join(root, "agent")
	for _, dir := range []string{project, agentDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(`{"plugins":{"memory":true}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	t.Setenv("HOME", root)
	t.Setenv(config.EnvAgentDir, agentDir)

	type seen struct{ prompt, context string }
	var requests []seen
	record := func(reply ai.AssistantContentBlock, stop ai.StopReason) faux.ResponseStep {
		return faux.Factory(func(_ context.Context, request ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
			context, _ := json.Marshal(request.Messages)
			requests = append(requests, seen{*request.SystemPrompt, string(context)})
			return faux.AssistantMessage(reply, faux.AssistantMessageOptions{StopReason: stop}), nil
		})
	}
	provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
	provider.SetResponses([]faux.ResponseStep{
		record(faux.Text("Hello."), ai.StopReasonStop),
		record(faux.ToolCall("memory", map[string]any{"action": "profile", "op": "add", "content": "The code of the day is tournesol."}), ai.StopReasonToolUse),
		record(faux.Text("Saved."), ai.StopReasonStop),
		record(faux.Text("Tournesol."), ai.StopReasonStop),
		record(faux.Text("Still tournesol."), ai.StopReasonStop),
	})
	client := startACP(t, provider)
	client.call("initialize", map[string]any{"protocolVersion": 2})
	open := func() string {
		created, _ := client.call("session/new", map[string]any{"cwd": project, "mcpServers": []any{}, "systemPrompt": "CLIENT_BASE"})
		return created["result"].(map[string]any)["sessionId"].(string)
	}
	ask := func(session, text string) {
		answer, _ := client.call("session/prompt", map[string]any{"sessionId": session, "prompt": []any{map[string]any{"type": "text", "text": text}}})
		if answer["error"] != nil {
			t.Fatalf("prompt %q: %v", text, answer["error"])
		}
	}
	channel, thread := open(), open()
	ask(channel, "Hello")
	ask(thread, "Remember the code of the day: tournesol.")
	ask(channel, "What is the code of the day?")
	ask(thread, "And now?")
	client.close()

	if len(requests) != 5 {
		t.Fatalf("model calls = %d", len(requests))
	}
	before, after, saver := requests[0], requests[3], requests[4]
	if after.prompt != before.prompt {
		t.Fatalf("the channel's prompt changed:\n%s\n---\n%s", before.prompt, after.prompt)
	}
	if !strings.Contains(after.context, "[profile+]") || !strings.Contains(after.context, "The code of the day is tournesol.") {
		t.Fatalf("the channel did not learn the saved memory: %s", after.context)
	}
	if strings.Contains(saver.context, "[profile+]") {
		t.Fatalf("the saver was told its own change: %s", saver.context)
	}
}

// A session's tools run where its client says, whatever the session's
// history: a working directory the agent cannot enter is refused when the
// session opens, not discovered by every tool, and loading a stored session
// from another directory moves it there.
func TestACPSessionsWorkWhereTheirClientSays(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix permissions that bind its user")
	}
	for _, native := range []bool{false, true} {
		t.Run(map[bool]string{false: "session files", true: "native store"}[native], func(t *testing.T) {
			sessionsWorkWhereTheirClientSays(t, native)
		})
	}
}

func sessionsWorkWhereTheirClientSays(t *testing.T, native bool) {
	root := t.TempDir()
	first, moved, locked := filepath.Join(root, "first"), filepath.Join(root, "moved"), filepath.Join(root, "locked")
	for _, dir := range []string{first, moved, locked} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(locked, 0o755) }()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv(config.EnvAgentDir, filepath.Join(root, "agent"))
	ctx := context.Background()
	if native {
		state, err := openNativeState(ctx, filepath.Join(root, "agent"), true)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = state.Close() }()
		ctx = context.WithValue(ctx, nativeStateKey{}, state)
	}
	provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
	provider.SetResponses([]faux.ResponseStep{
		faux.AssistantMessage("Hello."),
		faux.AssistantMessage(faux.ToolCall("bash", map[string]any{"command": "pwd"}), faux.AssistantMessageOptions{StopReason: ai.StopReasonToolUse}),
		faux.AssistantMessage("Done."),
	})

	client := startACPIn(ctx, t, provider)
	client.call("initialize", map[string]any{"protocolVersion": 2})
	if refused, _ := client.call("session/new", map[string]any{"cwd": locked, "mcpServers": []any{}}); refused["error"] == nil ||
		!strings.Contains(fmt.Sprint(refused["error"]), locked) {
		t.Fatalf("session/new in a directory the agent cannot enter = %v, want an error naming it", refused)
	}
	created, _ := client.call("session/new", map[string]any{"cwd": first, "mcpServers": []any{}})
	id := created["result"].(map[string]any)["sessionId"]
	client.call("session/prompt", map[string]any{"sessionId": id, "prompt": []any{map[string]any{"type": "text", "text": "Hello."}}})
	client.close()

	client = startACPIn(ctx, t, provider)
	client.call("initialize", map[string]any{"protocolVersion": 2})
	if loaded, _ := client.call("session/load", map[string]any{"sessionId": id, "cwd": moved, "mcpServers": []any{}}); loaded["error"] != nil {
		t.Fatalf("session/load = %v", loaded)
	}
	_, notifications := client.call("session/prompt", map[string]any{"sessionId": id, "prompt": []any{map[string]any{"type": "text", "text": "Where are you?"}}})
	client.close()
	results := updates(notifications, "tool_call_update")
	if len(results) != 1 {
		t.Fatalf("tool results = %v", results)
	}
	if output := results[0]["content"].([]any)[0].(map[string]any)["content"].(map[string]any)["text"].(string); !strings.Contains(output, moved) {
		t.Fatalf("the loaded session's bash ran in %q, want %s", output, moved)
	}
}

// An ACP client names its sessions, so the CLI's session flags do not reach
// them: `orb --mode acp --resume` used to crash on the first session/new.
func TestACPIgnoresTheCLIsSessionFlags(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv(config.EnvAgentDir, filepath.Join(root, "agent"))
	client := startACPIn(context.Background(), t, faux.New(faux.Options{API: "faux", Provider: "faux"}), "--resume")
	client.call("initialize", map[string]any{"protocolVersion": 2})
	if created, _ := client.call("session/new", map[string]any{"cwd": root, "mcpServers": []any{}}); created["result"] == nil {
		t.Fatalf("session/new = %v", created)
	}
	client.close()
}

// A message a client steers into a running turn is answered in that turn, which
// the client's prompt request still awaits; with no turn running, steering
// fails so the client sends the message as a prompt instead.
func TestACPSteeringJoinsTheRunningTurn(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv(config.EnvAgentDir, filepath.Join(root, "agent"))
	started, release := make(chan struct{}), make(chan struct{})
	provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
	provider.SetResponses([]faux.ResponseStep{
		faux.Factory(func(context.Context, ai.Context, *ai.StreamOptions, faux.State, *ai.Model) (*ai.AssistantMessage, error) {
			close(started)
			<-release
			return faux.AssistantMessage("Looking."), nil
		}),
		faux.Factory(func(_ context.Context, request ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
			raw, _ := json.Marshal(request.Messages[len(request.Messages)-1])
			return faux.AssistantMessage("Saw: " + string(raw)), nil
		}),
	})
	client := startACP(t, provider)
	initialized, _ := client.call("initialize", map[string]any{"protocolVersion": 2})
	if supported, _ := initialized["result"].(map[string]any)["_meta"].(map[string]any)["steering"].(map[string]any)["supported"].(bool); !supported {
		t.Fatalf("initialize = %v", initialized)
	}
	created, _ := client.call("session/new", map[string]any{"cwd": root, "mcpServers": []any{}})
	sessionID := created["result"].(map[string]any)["sessionId"].(string)
	steer := map[string]any{"sessionId": sessionID, "prompt": []any{map[string]any{"type": "text", "text": "also check the venue"}}}
	if idle, _ := client.call("_session/steering", steer); idle["error"] == nil {
		t.Fatalf("steering with no turn running = %v", idle)
	}

	// The prompt's response arrives after the steering request's, so both go out
	// before either is read.
	frames := []map[string]any{
		{"jsonrpc": "2.0", "id": 100, "method": "session/prompt", "params": map[string]any{"sessionId": sessionID, "prompt": []any{map[string]any{"type": "text", "text": "When is the launch?"}}}},
		{"jsonrpc": "2.0", "id": 101, "method": "_session/steering", "params": steer},
	}
	frame, _ := json.Marshal(frames[0])
	if _, err := client.in.Write(append(frame, '\n')); err != nil {
		t.Fatal(err)
	}
	<-started
	frame, _ = json.Marshal(frames[1])
	if _, err := client.in.Write(append(frame, '\n')); err != nil {
		t.Fatal(err)
	}
	responses := map[float64]map[string]any{}
	var notifications []map[string]any
	for len(responses) < 2 {
		line, err := client.out.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var message map[string]any
		if err := json.Unmarshal(line, &message); err != nil {
			t.Fatal(err)
		}
		id, ok := message["id"].(float64)
		if !ok {
			notifications = append(notifications, message)
			continue
		}
		responses[id] = message
		if id == 101 {
			close(release)
		}
	}
	if outcome, _ := responses[101]["result"].(map[string]any)["outcome"].(string); outcome != "injected" {
		t.Fatalf("steering = %v", responses[101])
	}
	if stop, _ := responses[100]["result"].(map[string]any)["stopReason"].(string); stop != "end_turn" {
		t.Fatalf("prompt = %v", responses[100])
	}
	var reply strings.Builder
	for _, chunk := range updates(notifications, "agent_message_chunk") {
		reply.WriteString(chunk["content"].(map[string]any)["text"].(string))
	}
	if !strings.HasPrefix(reply.String(), "Looking.Saw: ") || !strings.Contains(reply.String(), "also check the venue") {
		t.Fatalf("the turn did not answer the steered message: %s", reply.String())
	}
	client.close()
}

// A model named on the command line that no catalog lists is still offered as
// the current one, so a client that selects it by value finds it.
func TestACPOffersTheCurrentModelEvenUnlisted(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv(config.EnvAgentDir, filepath.Join(root, "agent"))
	provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
	dependencies := scriptedRuntime(provider)
	create := dependencies.createRuntime
	dependencies.createRuntime = func(cwd string, args CLIArgs, prior engine.AgentMessages) (runtimeInputs, error) {
		inputs, err := create(cwd, args, prior)
		other := *provider.GetModel()
		other.ID = "listed"
		inputs.AvailableModels = func() []ai.Model { return []ai.Model{other} }
		return inputs, err
	}
	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	client := &acpClient{t: t, in: stdinWriter, out: bufio.NewReader(stdoutReader), done: make(chan int, 1)}
	go func() {
		client.done <- runCLIWithDependencies(context.Background(), []string{"--mode", "acp"}, cliStreams{Stdin: stdinReader, Stdout: stdoutWriter, Stderr: io.Discard}, dependencies)
		_ = stdoutWriter.Close()
	}()
	client.call("initialize", map[string]any{"protocolVersion": 2})
	created, _ := client.call("session/new", map[string]any{"cwd": root, "mcpServers": []any{}})
	current := "faux/" + provider.GetModel().ID
	options := created["result"].(map[string]any)["configOptions"].([]any)[0].(map[string]any)
	var values []string
	for _, option := range options["options"].([]any) {
		values = append(values, option.(map[string]any)["value"].(string))
	}
	if options["currentValue"] != current || !slices.Equal(values, []string{current, "faux/listed"}) {
		t.Fatalf("model options = %v", options)
	}
	sessionID := created["result"].(map[string]any)["sessionId"]
	if selected, _ := client.call("session/set_config_option", map[string]any{"sessionId": sessionID, "configId": "model", "value": current}); selected["error"] != nil {
		t.Fatalf("selecting the current model = %v", selected)
	}
	client.close()
}

func TestACPSessionLoadReusesOpenSessionWithoutDuplicatingRuntime(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv(config.EnvAgentDir, filepath.Join(root, "agent"))
	provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
	provider.SetResponses([]faux.ResponseStep{
		faux.AssistantMessage("First."),
		faux.AssistantMessage("Second."),
	})
	var opens int
	var opensMu sync.Mutex
	dependencies := scriptedRuntime(provider)
	create := dependencies.createRuntime
	dependencies.createRuntime = func(cwd string, args CLIArgs, prior engine.AgentMessages) (runtimeInputs, error) {
		opensMu.Lock()
		opens++
		opensMu.Unlock()
		return create(cwd, args, prior)
	}
	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	client := &acpClient{t: t, in: stdinWriter, out: bufio.NewReader(stdoutReader), done: make(chan int, 1)}
	go func() {
		client.done <- runCLIWithDependencies(context.Background(), []string{"--mode", "acp"}, cliStreams{Stdin: stdinReader, Stdout: stdoutWriter, Stderr: io.Discard}, dependencies)
		_ = stdoutWriter.Close()
	}()
	client.call("initialize", map[string]any{"protocolVersion": 2})
	created, _ := client.call("session/new", map[string]any{"cwd": root, "mcpServers": []any{}})
	id := created["result"].(map[string]any)["sessionId"].(string)
	client.call("session/prompt", map[string]any{"sessionId": id, "prompt": []any{map[string]any{"type": "text", "text": "One."}}})

	// Loading an already-open session replays it without opening a second runtime,
	// and session/new with a stray sessionId still creates a distinct session.
	if loaded, _ := client.call("session/load", map[string]any{"sessionId": id, "cwd": root, "mcpServers": []any{}}); loaded["error"] != nil {
		t.Fatalf("session/load = %v", loaded)
	}
	opensMu.Lock()
	afterLoad := opens
	opensMu.Unlock()
	if afterLoad != 1 {
		t.Fatalf("opens after session/load on live session = %d, want 1", afterLoad)
	}
	distinct, _ := client.call("session/new", map[string]any{"sessionId": id, "cwd": root, "mcpServers": []any{}})
	if distinct["result"].(map[string]any)["sessionId"] == id {
		t.Fatal("session/new reused existing sessionId instead of creating a new session")
	}
	client.close()
}

func TestACPParallelToolCallsDoNotRaceSessionUpdates(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv(config.EnvAgentDir, filepath.Join(root, "agent"))
	var calls ai.AssistantContent
	for index := range 8 {
		file := filepath.Join(root, fmt.Sprintf("f%d.txt", index))
		if err := os.WriteFile(file, []byte("ok\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, faux.ToolCall("read", map[string]any{"path": file}))
	}
	provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
	provider.SetResponses([]faux.ResponseStep{
		faux.AssistantMessage(calls, faux.AssistantMessageOptions{StopReason: ai.StopReasonToolUse}),
		faux.AssistantMessage("All read."),
	})
	client := startACP(t, provider)
	client.call("initialize", map[string]any{"protocolVersion": 2})
	created, _ := client.call("session/new", map[string]any{"cwd": root, "mcpServers": []any{}})
	id := created["result"].(map[string]any)["sessionId"]
	answered, notifications := client.call("session/prompt", map[string]any{
		"sessionId": id, "prompt": []any{map[string]any{"type": "text", "text": "Read them all."}},
	})
	if result, _ := answered["result"].(map[string]any); result["stopReason"] != "end_turn" {
		t.Fatalf("prompt = %v", answered)
	}
	if got := len(updates(notifications, "tool_call_update")); got != 8 {
		t.Fatalf("tool_call_update count = %d, want 8", got)
	}
	client.close()
}

// A client closes a session it dropped (Buzz Desktop does after 15 idle minutes): Orb offers
// session/close and disposes the session, so nothing of it runs on against the MCP servers the
// client lent it; a later prompt opens it again from the store.
func TestACPSessionCloseDisposesTheSession(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv(config.EnvAgentDir, filepath.Join(root, "agent"))
	provider := faux.New(faux.Options{API: "faux", Provider: "faux"})
	provider.SetResponses([]faux.ResponseStep{faux.AssistantMessage("First."), faux.AssistantMessage("Again.")})
	var opens int
	var opensMu sync.Mutex
	dependencies := scriptedRuntime(provider)
	create := dependencies.createRuntime
	dependencies.createRuntime = func(cwd string, args CLIArgs, prior engine.AgentMessages) (runtimeInputs, error) {
		opensMu.Lock()
		opens++
		opensMu.Unlock()
		return create(cwd, args, prior)
	}
	stdinReader, stdinWriter := io.Pipe()
	stdoutReader, stdoutWriter := io.Pipe()
	client := &acpClient{t: t, in: stdinWriter, out: bufio.NewReader(stdoutReader), done: make(chan int, 1)}
	go func() {
		client.done <- runCLIWithDependencies(context.Background(), []string{"--mode", "acp"}, cliStreams{Stdin: stdinReader, Stdout: stdoutWriter, Stderr: io.Discard}, dependencies)
		_ = stdoutWriter.Close()
	}()
	initialized, _ := client.call("initialize", map[string]any{"protocolVersion": 2})
	caps, _ := initialized["result"].(map[string]any)["agentCapabilities"].(map[string]any)
	if sessions, _ := caps["sessionCapabilities"].(map[string]any); sessions == nil || sessions["close"] == nil {
		t.Fatalf("session/close is not offered: %v", caps)
	}
	created, _ := client.call("session/new", map[string]any{"cwd": root, "mcpServers": []any{}})
	id := created["result"].(map[string]any)["sessionId"].(string)
	client.call("session/prompt", map[string]any{"sessionId": id, "prompt": []any{map[string]any{"type": "text", "text": "One."}}})
	if closed, _ := client.call("session/close", map[string]any{"sessionId": id}); closed["error"] != nil {
		t.Fatalf("session/close = %v", closed)
	}
	client.call("session/prompt", map[string]any{"sessionId": id, "prompt": []any{map[string]any{"type": "text", "text": "Two."}}})
	opensMu.Lock()
	defer opensMu.Unlock()
	if opens != 2 {
		t.Fatalf("opens = %d, want 2: the closed session was not disposed", opens)
	}
	client.close()
}
