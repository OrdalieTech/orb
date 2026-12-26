package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/agent/tools"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/providers/faux"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/internal/jsonschema"
)

func TestSessionRuntimeWiresExtensionHooksAndLifecycle(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	var mu sync.Mutex
	var events []string
	var extensionExecuted bool
	var providerPayload any
	var providerPrompt string
	var providerHeaders ai.ProviderHeaders
	var providerResponse int
	if err := registry.Register("<inline:wire>", func(api extensions.API) error {
		record := func(name string) {
			mu.Lock()
			events = append(events, name)
			mu.Unlock()
		}
		for _, eventType := range []extensions.EventType{
			extensions.EventSessionStart, extensions.EventAgentStart, extensions.EventTurnStart,
			extensions.EventToolExecutionStart, extensions.EventToolExecutionEnd,
			extensions.EventTurnEnd, extensions.EventAgentEnd, extensions.EventAgentSettled,
		} {
			api.On(eventType, func(context.Context, extensions.Event, extensions.Context) (any, error) {
				record(string(eventType))
				return nil, nil
			})
		}
		api.On(extensions.EventResourcesDiscover, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			record("resources_discover")
			return extensions.ResourcesDiscoverResult{SkillPaths: []string{"skills"}, PromptPaths: []string{"prompts"}}, nil
		})
		api.On(extensions.EventInput, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			record("input")
			event := raw.(extensions.InputEvent)
			return extensions.InputResult{Action: extensions.InputTransform, Text: event.Text + "-transformed"}, nil
		})
		api.On(extensions.EventBeforeAgentStart, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			record("before_agent_start")
			event := raw.(extensions.BeforeAgentStartEvent)
			prompt := event.SystemPrompt + "\nHOOKED"
			return extensions.BeforeAgentStartResult{
				Message:      &extensions.CustomMessage{CustomType: "wire", Content: "injected", Display: true},
				SystemPrompt: &prompt,
			}, nil
		})
		api.On(extensions.EventContext, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			record("context")
			return extensions.ContextResult{Messages: raw.(extensions.ContextEvent).Messages}, nil
		})
		api.On(extensions.EventBeforeProviderRequest, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			record("before_provider_request")
			payload := raw.(extensions.BeforeProviderRequestEvent).Payload.(map[string]any)
			payload["extension"] = true
			return extensions.ProviderRequestResult{Payload: payload, Replace: true}, nil
		})
		api.On(extensions.EventBeforeProviderHeaders, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			record("before_provider_headers")
			headers := raw.(extensions.BeforeProviderHeadersEvent).Headers
			value := "yes"
			headers["X-Extension"] = &value
			delete(headers, "X-Remove")
			return nil, nil
		})
		api.On(extensions.EventAfterProviderResponse, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			record("after_provider_response")
			providerResponse = raw.(extensions.AfterProviderResponseEvent).Status
			return nil, nil
		})
		api.On(extensions.EventToolCall, func(_ context.Context, _ extensions.Event, _ extensions.Context) (any, error) {
			record("tool_call")
			return nil, nil
		})
		api.On(extensions.EventToolResult, func(_ context.Context, _ extensions.Event, _ extensions.Context) (any, error) {
			record("tool_result")
			content := ai.ToolResultContent{&ai.TextContent{Text: "patched"}}
			details := any(map[string]any{"patched": true})
			isError := true
			return extensions.ToolResultResult{Content: &content, Details: &details, IsError: &isError}, nil
		})
		api.On(extensions.EventMessageEnd, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			message, ok := raw.(extensions.MessageEndEvent).Message.(*ai.AssistantMessage)
			if !ok || assistantText(message) != "done" {
				return nil, nil
			}
			copy := *message
			copy.Content = ai.AssistantContent{&ai.TextContent{Text: "replaced"}}
			return extensions.MessageEndResult{Message: &copy}, nil
		})
		api.RegisterTool(extensions.ToolDefinition{
			Name: "bash", Label: "extension bash", Description: "override",
			Parameters: jsonschema.Schema(`{"type":"object","properties":{}}`),
			Execute: func(context.Context, string, any, engine.AgentToolUpdateCallback, extensions.Context) (engine.AgentToolResult, error) {
				extensionExecuted = true
				return engine.AgentToolResult{Content: ai.ToolResultContent{&ai.TextContent{Text: "original"}}}, nil
			},
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	provider := faux.New()
	provider.SetResponses([]faux.ResponseStep{
		faux.AssistantMessage(faux.ToolCall("bash", map[string]any{}, faux.ToolCallOptions{ID: "call-1"}), faux.AssistantMessageOptions{StopReason: ai.StopReasonToolUse}),
		faux.AssistantMessage("done"),
	})
	stream := func(ctx context.Context, model *ai.Model, request ai.Context, options *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
		payload := any(map[string]any{"original": true})
		if options.OnPayload != nil {
			var replace bool
			var err error
			payload, replace, err = options.OnPayload(ctx, payload, model)
			if err != nil {
				return nil, err
			}
			if !replace {
				t.Fatal("payload hook did not replace")
			}
		}
		providerPayload = payload
		if request.SystemPrompt != nil {
			providerPrompt = *request.SystemPrompt
		}
		remove := "remove"
		headers := ai.ProviderHeaders{"X-Remove": &remove}
		if options.TransformHeaders != nil {
			var err error
			headers, err = options.TransformHeaders(ctx, headers, model)
			if err != nil {
				return nil, err
			}
		}
		providerHeaders = headers
		if options.OnResponse != nil {
			if err := options.OnResponse(ctx, ai.ProviderResponse{Status: 201, Headers: map[string]string{"x": "y"}}, model); err != nil {
				return nil, err
			}
		}
		copy := *options
		copy.OnResponse = nil
		return provider.StreamSimple(ctx, model, request, &copy)
	}
	baseRan := false
	baseBash := engine.AgentToolFunc{
		AgentToolSpec: engine.AgentToolSpec{Name: "bash", Label: "bash", Description: "base", Parameters: jsonschema.Schema(`{"type":"object","properties":{}}`)},
		Run: func(context.Context, string, any, engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
			baseRan = true
			return engine.AgentToolResult{}, nil
		},
	}
	promptOptions := SystemPromptOptions{CWD: cwd, SelectedTools: []string{"bash"}, ToolSnippets: map[string]string{"bash": "base"}}
	created := engine.NewAgent(
		stream, engine.WithInitialState(engine.AgentState{SystemPrompt: "base", Model: provider.GetModel(), Tools: []engine.AgentTool{baseBash}}),
		engine.WithConvertToLLM(ConvertToLLM),
	)
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings, ExtensionRegistry: registry,
		ExtensionMode: extensions.ModePrint, BaseTools: []engine.AgentTool{baseBash},
		InitialActiveToolNames: []string{"bash"}, SystemPromptOptions: &promptOptions,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	listenerSawReplacement := false
	runtime.Subscribe(func(event any) {
		if ended, ok := event.(engine.MessageEndEvent); ok {
			if assistant := asAssistant(ended.Message); assistant != nil && assistantText(assistant) == "replaced" {
				listenerSawReplacement = true
			}
		}
	})
	resources := runtime.ExtensionResources()
	if len(resources.SkillPaths) != 1 || resources.SkillPaths[0].Path != "skills" || len(resources.PromptPaths) != 1 {
		t.Fatalf("resources = %#v", resources)
	}
	if err := runtime.Prompt(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	if baseRan || !extensionExecuted {
		t.Fatalf("tool override: base=%t extension=%t", baseRan, extensionExecuted)
	}
	if payload, ok := providerPayload.(map[string]any); !ok || payload["extension"] != true {
		t.Fatalf("provider payload = %#v", providerPayload)
	}
	if providerHeaders["X-Extension"] == nil || *providerHeaders["X-Extension"] != "yes" || providerHeaders["X-Remove"] != nil {
		t.Fatalf("provider headers = %#v", providerHeaders)
	}
	if providerResponse != 201 {
		t.Fatalf("provider response status = %d", providerResponse)
	}
	// The forced prompt reaches the provider for the run only.
	state := runtime.State()
	if !strings.Contains(providerPrompt, "HOOKED") || strings.Contains(state.SystemPrompt, "HOOKED") {
		t.Fatalf("provider prompt = %q, state prompt = %q", providerPrompt, state.SystemPrompt)
	}
	var result *ai.ToolResultMessage
	var final *ai.AssistantMessage
	for _, message := range state.Messages {
		if typed, ok := message.(*ai.ToolResultMessage); ok {
			result = typed
		}
		if typed, ok := message.(*ai.AssistantMessage); ok {
			final = typed
		}
	}
	if result == nil || !result.IsError || len(result.Content) != 1 || result.Content[0].(*ai.TextContent).Text != "patched" {
		t.Fatalf("tool result = %#v", result)
	}
	var details map[string]any
	if err := json.Unmarshal(result.Details, &details); err != nil || details["patched"] != true {
		t.Fatalf("tool details = %s, %v", result.Details, err)
	}
	if final == nil || assistantText(final) != "replaced" {
		t.Fatalf("final assistant = %#v", final)
	}
	if !listenerSawReplacement {
		t.Fatal("runtime listener saw the pre-extension message")
	}
	persistedReplacement := false
	for _, raw := range manager.BuildSessionContext().Messages {
		if assistant := asAssistant(decodeSessionMessage(raw)); assistant != nil && assistantText(assistant) == "replaced" {
			persistedReplacement = true
		}
	}
	if !persistedReplacement {
		t.Fatal("session persisted the pre-extension message")
	}
	mu.Lock()
	trace := strings.Join(events, ",")
	mu.Unlock()
	for _, expected := range []string{
		"session_start,resources_discover", "input,before_agent_start", "agent_start,turn_start",
		"context,before_provider_request,before_provider_headers,after_provider_response",
		"tool_execution_start,tool_call,tool_result,tool_execution_end", "turn_end,agent_end,agent_settled",
	} {
		if !strings.Contains(trace, expected) {
			t.Fatalf("lifecycle trace %q missing %q", trace, expected)
		}
	}
}

func TestExtensionCommandInputAndNativeResourcesShareUpstreamOrder(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	extensionSkillPath := filepath.Join(cwd, "extension-skills", "ext-skill", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(extensionSkillPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extensionSkillPath, []byte("---\nname: ext-skill\ndescription: Extension skill.\n---\nExtension instructions."), 0o644); err != nil {
		t.Fatal(err)
	}
	extensionPromptPath := filepath.Join(cwd, "extension-prompts", "ext.md")
	if err := os.MkdirAll(filepath.Dir(extensionPromptPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extensionPromptPath, []byte("EXT $1"), 0o644); err != nil {
		t.Fatal(err)
	}

	registry := extensions.NewRegistry(cwd)
	var extensionAPI extensions.API
	commandCalls, inputCalls := 0, 0
	extensionPath := filepath.Join(cwd, "extensions", "wire.ts")
	if err := registry.Register(extensionPath, func(api extensions.API) error {
		extensionAPI = api
		api.RegisterCommand("command", extensions.Command{Handler: func(context.Context, string, extensions.CommandContext) error {
			commandCalls++
			return nil
		}})
		api.On(extensions.EventInput, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			inputCalls++
			event := raw.(extensions.InputEvent)
			if event.Text == "/alias value" {
				return extensions.InputResult{Action: extensions.InputTransform, Text: "/ext value"}, nil
			}
			return nil, nil
		})
		api.On(extensions.EventResourcesDiscover, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			return extensions.ResourcesDiscoverResult{
				SkillPaths: []string{"extension-skills"}, PromptPaths: []string{"extension-prompts"},
			}, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	baseSkill := Skill{
		Name: "base-skill", Description: "Package skill.", Content: "Package instructions.",
		FilePath: filepath.Join(cwd, "package", "base-skill", "SKILL.md"), BaseDir: filepath.Join(cwd, "package", "base-skill"),
		SourceInfo: SourceInfo{Path: "package/base-skill/SKILL.md", Source: "package", Scope: "temporary", Origin: "package", BaseDir: filepath.Join(cwd, "package")},
	}
	basePrompt := PromptTemplate{
		Name: "base", Content: "BASE $1", FilePath: filepath.Join(cwd, "package", "base.md"),
		SourceInfo: SourceInfo{Path: "package/base.md", Source: "package", Scope: "temporary", Origin: "package", BaseDir: filepath.Join(cwd, "package")},
	}
	readTool := engine.AgentToolFunc{AgentToolSpec: engine.AgentToolSpec{
		Name: "read", Description: "Read", Parameters: jsonschema.Schema(`{"type":"object","properties":{}}`),
	}, Run: func(context.Context, string, any, engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
		return engine.AgentToolResult{}, nil
	}}
	promptOptions := SystemPromptOptions{
		CWD: cwd, SelectedTools: []string{"read"}, ToolSnippets: map[string]string{"read": "Read"}, Skills: []Skill{baseSkill},
	}
	provider := faux.New()
	provider.SetResponses([]faux.ResponseStep{faux.AssistantMessage("done")})
	created := engine.NewAgent(
		provider.StreamSimple, engine.WithInitialState(engine.AgentState{
			SystemPrompt: BuildSystemPrompt(promptOptions), Model: provider.GetModel(), Tools: []engine.AgentTool{readTool},
		}),
	)
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings, ExtensionRegistry: registry,
		SlashResolver: &SlashResolver{Skills: []Skill{baseSkill}, PromptTemplates: []PromptTemplate{basePrompt}},
		BaseTools:     []engine.AgentTool{readTool}, InitialActiveToolNames: []string{"read"}, SystemPromptOptions: &promptOptions,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()

	commands := runtime.Commands()
	names := make([]string, 0, len(commands))
	for _, command := range commands {
		names = append(names, command.Name)
	}
	if got, want := strings.Join(names, ","), "command,base,ext,skill:base-skill,skill:ext-skill"; got != want {
		t.Fatalf("command order = %q, want %q", got, want)
	}
	apiCommands, err := extensionAPI.GetCommands()
	if err != nil || len(apiCommands) != len(commands) {
		t.Fatalf("extension getCommands = %#v, %v", apiCommands, err)
	}
	if got := runtime.slashResolver.Load().Skills[1].SourceInfo; got.Source != "extension:wire" || got.BaseDir != filepath.Dir(extensionPath) {
		t.Fatalf("extension skill source = %#v", got)
	}
	if !strings.Contains(runtime.State().SystemPrompt, "<name>ext-skill</name>") {
		t.Fatalf("system prompt omitted extension skill: %q", runtime.State().SystemPrompt)
	}

	created.SetModel(nil)
	if err := runtime.Prompt(context.Background(), "/command now"); err != nil {
		t.Fatalf("extension command should bypass model preflight: %v", err)
	}
	if commandCalls != 1 || inputCalls != 0 {
		t.Fatalf("command/input calls = %d/%d", commandCalls, inputCalls)
	}
	created.SetModel(provider.GetModel())
	if err := runtime.Prompt(context.Background(), "/alias value"); err != nil {
		t.Fatal(err)
	}
	if inputCalls != 1 {
		t.Fatalf("input calls = %d", inputCalls)
	}
	state := runtime.State()
	var expanded string
	for _, message := range state.Messages {
		if text := userMessageText(message); text != "" {
			expanded = text
			break
		}
	}
	if expanded != "EXT value" {
		t.Fatalf("expanded user message = %q", expanded)
	}
}

func TestDynamicActiveToolsReportOnlyAdditions(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	if err := registry.Register("<inline:dynamic>", func(api extensions.API) error {
		api.RegisterTool(extensions.ToolDefinition{
			Name: "loader", Description: "loader", Parameters: jsonschema.Schema(`{"type":"object","properties":{}}`),
			Execute: func(context.Context, string, any, engine.AgentToolUpdateCallback, extensions.Context) (engine.AgentToolResult, error) {
				if err := api.SetActiveTools([]string{"loader", "late"}); err != nil {
					return engine.AgentToolResult{}, err
				}
				names := []string{"existing", "existing"}
				return engine.AgentToolResult{Content: ai.ToolResultContent{}, AddedToolNames: &names}, nil
			},
		})
		api.RegisterTool(extensions.ToolDefinition{
			Name: "late", Description: "late", Parameters: jsonschema.Schema(`{"type":"object","properties":{}}`),
			Execute: func(context.Context, string, any, engine.AgentToolUpdateCallback, extensions.Context) (engine.AgentToolResult, error) {
				return engine.AgentToolResult{}, nil
			},
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	created := engine.NewAgent(nil, engine.WithInitialState(engine.AgentState{SystemPrompt: "base"}))
	promptOptions := SystemPromptOptions{CWD: cwd}
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings, ExtensionRegistry: registry,
		InitialActiveToolNames: []string{"loader"}, SystemPromptOptions: &promptOptions,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	if err := runtime.setActiveToolsByName([]string{"loader"}); err != nil {
		t.Fatal(err)
	}
	tool := runtime.State().Tools[0]
	result, err := tool.Execute(context.Background(), "call", map[string]any{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.AddedToolNames == nil || strings.Join(*result.AddedToolNames, ",") != "existing,existing" {
		t.Fatalf("added tools = %v", result.AddedToolNames)
	}
	active, _ := runtime.extensionActiveTools()
	if strings.Join(active, ",") != "loader,late" {
		t.Fatalf("active tools = %v", active)
	}
}

func TestExtensionToolOverrideReplacesBuiltInPromptMetadata(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	if err := registry.Register("<inline:read>", func(api extensions.API) error {
		api.RegisterTool(extensions.ToolDefinition{
			Name: "read", Description: "override", Parameters: jsonschema.Schema(`{"type":"object","properties":{}}`),
			PromptGuidelines: []string{"Use the extension reader."},
			Execute: func(context.Context, string, any, engine.AgentToolUpdateCallback, extensions.Context) (engine.AgentToolResult, error) {
				return engine.AgentToolResult{}, nil
			},
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	base := engine.AgentToolFunc{AgentToolSpec: engine.AgentToolSpec{Name: "read", Description: "base", Parameters: jsonschema.Schema(`{}`)}}
	snippets, guidelines := BuiltInToolPromptData([]string{"read"})
	promptOptions := SystemPromptOptions{CWD: cwd, SelectedTools: []string{"read"}, ToolSnippets: snippets, PromptGuidelines: guidelines}
	created := engine.NewAgent(nil, engine.WithInitialState(engine.AgentState{SystemPrompt: BuildSystemPrompt(promptOptions), Tools: []engine.AgentTool{base}}))
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings, ExtensionRegistry: registry,
		BaseTools: []engine.AgentTool{base}, InitialActiveToolNames: []string{"read"}, SystemPromptOptions: &promptOptions,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	prompt := runtime.State().SystemPrompt
	if strings.Contains(prompt, "Read file contents") || strings.Contains(prompt, "Use read to examine files") || !strings.Contains(prompt, "Use the extension reader.") {
		t.Fatalf("override prompt metadata = %q", prompt)
	}
}

func TestExtensionToolsApplyAllowlistAndDenylist(t *testing.T) {
	allowCustom := []string{"custom"}
	allowNone := []string{}
	for _, test := range []struct {
		name     string
		allowed  *[]string
		excluded []string
		want     string
	}{
		{name: "allow extension", allowed: &allowCustom, want: "custom"},
		{name: "disable all", allowed: &allowNone, want: ""},
		{name: "disable builtins", excluded: []string{"read"}, want: "custom"},
		{name: "deny extension", excluded: []string{"custom"}, want: "read"},
	} {
		t.Run(test.name, func(t *testing.T) {
			cwd := t.TempDir()
			manager, settings := extensionRuntimeDependencies(t, cwd)
			registry := extensions.NewRegistry(cwd)
			if err := registry.Register("<inline:custom>", func(api extensions.API) error {
				api.RegisterTool(extensions.ToolDefinition{
					Name: "custom", Description: "custom", Parameters: jsonschema.Schema(`{}`),
					Execute: func(context.Context, string, any, engine.AgentToolUpdateCallback, extensions.Context) (engine.AgentToolResult, error) {
						return engine.AgentToolResult{}, nil
					},
				})
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			base := engine.AgentToolFunc{AgentToolSpec: engine.AgentToolSpec{Name: "read", Description: "base", Parameters: jsonschema.Schema(`{}`)}}
			created := engine.NewAgent(nil, engine.WithInitialState(engine.AgentState{SystemPrompt: "base", Tools: []engine.AgentTool{base}}))
			runtime, err := NewSessionRuntime(SessionRuntimeConfig{
				Agent: created, SessionManager: manager, Settings: settings, ExtensionRegistry: registry,
				BaseTools: []engine.AgentTool{base}, InitialActiveToolNames: []string{"read"},
				AllowedToolNames: test.allowed, ExcludedToolNames: test.excluded,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer runtime.Dispose()
			active, err := runtime.extensionActiveTools()
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(active, ","); got != test.want {
				t.Fatalf("active tools = %q, want %q", got, test.want)
			}
		})
	}
}

func TestUserBashHandlerCanReplaceOperations(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	exitCode := 7
	operations := bashOperationsFunc(func(_ context.Context, command, gotCWD string, options tools.BashExecOptions) (tools.BashExecResult, error) {
		if command != "printf fixture" || gotCWD != cwd {
			t.Fatalf("command=%q cwd=%q", command, gotCWD)
		}
		options.OnData([]byte("\x1b[31mhand\r\x1b[0m\x00led"))
		return tools.BashExecResult{ExitCode: &exitCode}, nil
	})
	if err := registry.Register("<inline:bash>", func(api extensions.API) error {
		api.On(extensions.EventUserBash, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			return extensions.UserBashResult{Operations: operations}, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	created := engine.NewAgent(nil)
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{Agent: created, SessionManager: manager, Settings: settings, ExtensionRegistry: registry})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	var chunks strings.Builder
	result, err := runtime.ExecuteUserBash(context.Background(), "printf fixture", true, func(chunk string) { chunks.WriteString(chunk) })
	if err != nil {
		t.Fatal(err)
	}
	if result.Output != "handled" || result.ExitCode == nil || *result.ExitCode != 7 || chunks.String() != "handled" {
		t.Fatalf("result=%#v chunks=%q", result, chunks.String())
	}
	state := runtime.State()
	message, ok := state.Messages[len(state.Messages)-1].(harness.BashExecutionMessage)
	if !ok || message.ExcludeFromContext == nil || !*message.ExcludeFromContext || message.Command != "printf fixture" {
		t.Fatalf("bash message = %#v", state.Messages[len(state.Messages)-1])
	}
}

func TestConcurrentUserBashCancellationTracksEveryExecution(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	started := make(chan string, 2)
	releaseFirst := make(chan struct{})
	releaseSecond := make(chan struct{})
	operations := bashOperationsFunc(func(ctx context.Context, command, _ string, _ tools.BashExecOptions) (tools.BashExecResult, error) {
		started <- command
		release := releaseSecond
		if command == "first" {
			release = releaseFirst
		}
		select {
		case <-release:
			exitCode := 0
			return tools.BashExecResult{ExitCode: &exitCode}, nil
		case <-ctx.Done():
			return tools.BashExecResult{}, ctx.Err()
		}
	})
	if err := registry.Register("<inline:concurrent-bash>", func(api extensions.API) error {
		api.On(extensions.EventUserBash, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			return extensions.UserBashResult{Operations: operations}, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: engine.NewAgent(nil), SessionManager: manager, Settings: settings, ExtensionRegistry: registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()

	type outcome struct {
		result extensions.BashResult
		err    error
	}
	firstDone, secondDone := make(chan outcome, 1), make(chan outcome, 1)
	go func() {
		result, err := runtime.ExecuteUserBash(context.Background(), "first", false, nil)
		firstDone <- outcome{result, err}
	}()
	if command := <-started; command != "first" {
		t.Fatalf("first command = %q", command)
	}
	go func() {
		result, err := runtime.ExecuteUserBash(context.Background(), "second", false, nil)
		secondDone <- outcome{result, err}
	}()
	if command := <-started; command != "second" {
		t.Fatalf("second command = %q", command)
	}
	running := func() bool {
		runtime.mu.Lock()
		defer runtime.mu.Unlock()
		return len(runtime.bashCancels) > 0
	}
	if !running() {
		t.Fatal("concurrent bash executions were not tracked")
	}

	close(releaseFirst)
	if first := <-firstDone; first.err != nil || first.result.Cancelled {
		t.Fatalf("first result = %#v, %v", first.result, first.err)
	}
	if !running() {
		t.Fatal("newer bash execution was untracked when the older one settled")
	}
	runtime.AbortBash()
	select {
	case second := <-secondDone:
		if second.err != nil || !second.result.Cancelled {
			t.Fatalf("second result = %#v, %v", second.result, second.err)
		}
	case <-time.After(time.Second):
		close(releaseSecond)
		<-secondDone
		t.Fatal("remaining bash execution was not cancelled")
	}
	if running() {
		t.Fatal("settled bash execution remained tracked")
	}
}

func TestExtensionUserMessageRunsInputHookBeforeStreamingQueue(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	var observedBehavior *extensions.DeliveryMode
	var extensionAPI extensions.API
	if err := registry.Register("<inline:input>", func(api extensions.API) error {
		extensionAPI = api
		api.On(extensions.EventInput, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			event := raw.(extensions.InputEvent)
			if event.Source != extensions.InputExtension {
				return nil, nil
			}
			observedBehavior = event.StreamingBehavior
			if event.Text == "idle" {
				return extensions.InputResult{Action: extensions.InputHandled}, nil
			}
			return extensions.InputResult{Action: extensions.InputTransform, Text: event.Text + "-hooked"}, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	provider := faux.New()
	provider.SetResponses([]faux.ResponseStep{
		faux.Factory(func(ctx context.Context, _ ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
			close(started)
			select {
			case <-release:
				return faux.AssistantMessage("first"), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}),
		faux.AssistantMessage("second"),
	})
	created := engine.NewAgent(provider.StreamSimple, engine.WithInitialState(engine.AgentState{SystemPrompt: "base", Model: provider.GetModel()}), engine.WithConvertToLLM(ConvertToLLM))
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{Agent: created, SessionManager: manager, Settings: settings, ExtensionRegistry: registry})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	idleOptions := &extensions.SendUserMessageOptions{DeliverAs: extensions.DeliverFollowUp}
	if err := extensionAPI.SendUserMessage(context.Background(), ai.NewUserText("idle"), idleOptions); err != nil {
		t.Fatal(err)
	}
	if observedBehavior != nil {
		t.Fatalf("idle input streaming behavior = %v, want nil", *observedBehavior)
	}
	done := make(chan error, 1)
	go func() { done <- runtime.Prompt(context.Background(), "first") }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("agent did not start streaming")
	}
	if err := extensionAPI.SendUserMessage(context.Background(), ai.NewUserText("missing-mode"), nil); err == nil || err.Error() != "Agent is already processing. Specify streamingBehavior ('steer' or 'followUp') to queue the message." {
		t.Fatalf("missing streaming behavior error = %v", err)
	}
	options := &extensions.SendUserMessageOptions{DeliverAs: extensions.DeliverFollowUp}
	if err := extensionAPI.SendUserMessage(context.Background(), ai.NewUserText("queued"), options); err != nil {
		t.Fatal(err)
	}
	if observedBehavior == nil || *observedBehavior != extensions.DeliverFollowUp {
		t.Fatalf("input streaming behavior = %v", observedBehavior)
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("agent did not consume queued message")
	}
	found := false
	for _, message := range runtime.State().Messages {
		if userMessageText(message) == "queued-hooked" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("transformed queued message missing from %#v", runtime.State().Messages)
	}
}

func TestExtensionCompactionHooksCanProvideSummary(t *testing.T) {
	cwd := t.TempDir()
	settingsDir := filepath.Join(cwd, config.ConfigDirName)
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settingsDir, "settings.json"), []byte(`{"compaction":{"enabled":true,"reserveTokens":50,"keepRecentTokens":1}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	usage := &ai.Usage{Input: 2, Output: 3, TotalTokens: 5, Cost: ai.Cost{Total: 0.5}}
	var completed *extensions.SessionCompactEvent
	if err := registry.Register("<inline:compaction>", func(api extensions.API) error {
		api.On(extensions.EventSessionBeforeCompact, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			event := raw.(extensions.SessionBeforeCompactEvent)
			if event.Reason != extensions.CompactionManual || event.WillRetry || len(event.BranchEntries) != 3 {
				t.Fatalf("before compact event = %#v", event)
			}
			return extensions.SessionBeforeCompactResult{Compaction: &session.CompactionResult{
				Summary: "extension summary", FirstKeptEntryID: event.Preparation.FirstKeptEntryID,
				TokensBefore: event.Preparation.TokensBefore,
				Usage:        usage,
				Details:      harness.CompactionDetails{ReadFiles: []string{"read.go"}, ModifiedFiles: []string{}},
			}}, nil
		})
		api.On(extensions.EventSessionCompact, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			event := raw.(extensions.SessionCompactEvent)
			completed = &event
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	provider := faux.New()
	created := engine.NewAgent(nil, engine.WithInitialState(engine.AgentState{Model: provider.GetModel()}))
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings, ExtensionRegistry: registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	if _, err := manager.AppendMessage(userMessage("old request")); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AppendMessage(runtimeAssistant(provider, "old answer", 20)); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AppendMessage(userMessage("latest request")); err != nil {
		t.Fatal(err)
	}
	runtime.RefreshContext()
	result, err := runtime.Compact(context.Background(), "focus")
	if err != nil {
		t.Fatal(err)
	}
	if result.Summary != "extension summary" || completed == nil || !completed.FromExtension || completed.Reason != extensions.CompactionManual {
		t.Fatalf("result=%#v completed=%#v", result, completed)
	}
	entry := manager.GetEntry(completed.CompactionEntry.ID)
	if entry == nil || entry.FromHook == nil || !*entry.FromHook || entry.Usage == nil || entry.Usage.TotalTokens != usage.TotalTokens {
		t.Fatalf("compaction entry = %#v", entry)
	}
}

func TestExtensionTreeHooksCanProvideSummaryAndLabel(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	label := "from-extension"
	usage := &ai.Usage{Input: 4, Output: 5, TotalTokens: 9, Cost: ai.Cost{Total: 0.9}}
	var completed *extensions.SessionTreeEvent
	if err := registry.Register("<inline:tree>", func(api extensions.API) error {
		api.On(extensions.EventSessionBeforeTree, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			event := raw.(extensions.SessionBeforeTreeEvent)
			// The selected user message leaves the context too, so it is summarized (pi 1.8 #12576).
			if !event.Preparation.UserWantsSummary || len(event.Preparation.EntriesToSummarize) != 4 || event.Preparation.CommonAncestorID != nil {
				t.Fatalf("before tree event = %#v", event)
			}
			return extensions.SessionBeforeTreeResult{
				Summary: &extensions.TreeSummary{Summary: "extension branch", Details: map[string]any{"source": "hook"}, Usage: usage},
				Label:   &label,
			}, nil
		})
		api.On(extensions.EventSessionTree, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			event := raw.(extensions.SessionTreeEvent)
			completed = &event
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	created := engine.NewAgent(nil)
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings, ExtensionRegistry: registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	first, _ := manager.AppendMessage(userMessage("first"))
	_, _ = manager.AppendMessage(&ai.AssistantMessage{Content: ai.AssistantContent{}, Timestamp: 1})
	_, _ = manager.AppendMessage(userMessage("second"))
	_, _ = manager.AppendMessage(&ai.AssistantMessage{Content: ai.AssistantContent{}, Timestamp: 2})
	runtime.RefreshContext()
	result, err := runtime.NavigateTree(context.Background(), first, NavigateTreeOptions{Summarize: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.SummaryEntry == nil || result.SummaryEntry.Summary != "extension branch" || result.SummaryEntry.FromHook == nil || !*result.SummaryEntry.FromHook || result.SummaryEntry.Usage == nil || result.SummaryEntry.Usage.TotalTokens != usage.TotalTokens {
		t.Fatalf("tree result = %#v", result)
	}
	if got := manager.GetLabel(result.SummaryEntry.ID); got == nil || *got != label {
		t.Fatalf("summary label = %v", got)
	}
	if completed == nil || completed.SummaryEntry == nil || completed.SummaryEntry.ID != result.SummaryEntry.ID || completed.FromExtension == nil || !*completed.FromExtension {
		t.Fatalf("completed tree event = %#v", completed)
	}
}

func TestExtensionThinkingLevelClampsAndSkipsDuplicatePersistence(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	created := engine.NewAgent(nil, engine.WithInitialState(engine.AgentState{
		Model: &ai.Model{Reasoning: false}, ThinkingLevel: engine.ThinkingOff,
	}))
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{Agent: created, SessionManager: manager, Settings: settings})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	if err := runtime.setExtensionThinkingLevel(engine.ThinkingHigh); err != nil {
		t.Fatal(err)
	}
	if got := runtime.State().ThinkingLevel; got != engine.ThinkingOff || len(manager.GetEntries()) != 0 {
		t.Fatalf("non-reasoning state = %q, entries = %d", got, len(manager.GetEntries()))
	}
	runtime.agent.SetModel(&ai.Model{Reasoning: true})
	if err := runtime.setExtensionThinkingLevel(engine.ThinkingXHigh); err != nil {
		t.Fatal(err)
	}
	if got := runtime.State().ThinkingLevel; got != engine.ThinkingHigh || len(manager.GetEntries()) != 1 {
		t.Fatalf("clamped state = %q, entries = %d", got, len(manager.GetEntries()))
	}
	if err := runtime.setExtensionThinkingLevel(engine.ThinkingXHigh); err != nil {
		t.Fatal(err)
	}
	if len(manager.GetEntries()) != 1 {
		t.Fatalf("duplicate thinking entries = %d", len(manager.GetEntries()))
	}
}

func TestModelAndThinkingMutationsAreTransientAndEmitExtensionEvents(t *testing.T) {
	cwd, agentDir := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(agentDir, "auth.json"), []byte(`{"openai":{"type":"api_key","key":"test"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	models, err := config.NewModelRegistry(agentDir)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := config.NewSettingsManager(cwd, config.WithAgentDir(agentDir))
	if err != nil {
		t.Fatal(err)
	}
	manager, err := session.InMemory(cwd)
	if err != nil {
		t.Fatal(err)
	}
	defaults := [3]string{settings.GetDefaultProvider(), settings.GetDefaultModel(), string(settings.GetDefaultThinkingLevel())}
	modelA := ai.Model{Provider: "openai", ID: "a", Reasoning: true}
	modelB := ai.Model{Provider: "openai", ID: "b", Reasoning: true}
	registry := extensions.NewRegistry(cwd)
	var api extensions.API
	var selected []string
	if err := registry.Register("<inline:selection>", func(registered extensions.API) error {
		api = registered
		registered.On(extensions.EventModelSelect, func(_ context.Context, event extensions.Event, _ extensions.Context) (any, error) {
			selected = append(selected, "model:"+event.(extensions.ModelSelectEvent).Model.ID)
			return nil, nil
		})
		registered.On(extensions.EventThinkingLevelSelect, func(_ context.Context, event extensions.Event, _ extensions.Context) (any, error) {
			selected = append(selected, "thinking:"+string(event.(extensions.ThinkingLevelSelectEvent).Level))
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent:          engine.NewAgent(nil, engine.WithInitialState(engine.AgentState{Model: &modelA, ThinkingLevel: ai.ModelThinkingLow})),
		SessionManager: manager, Settings: settings, ExtensionRegistry: registry, ModelRegistry: models,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	if err := runtime.SetModel(context.Background(), modelB); err != nil {
		t.Fatal(err)
	}
	if err := runtime.SetThinkingLevel(ai.ModelThinkingHigh); err != nil {
		t.Fatal(err)
	}
	if ok, err := api.SetModel(context.Background(), &modelA); err != nil || !ok {
		t.Fatalf("extension set model = %t, %v", ok, err)
	}
	if err := api.SetThinkingLevel(ai.ModelThinkingMedium); err != nil {
		t.Fatal(err)
	}
	if got, want := selected, []string{"model:b", "thinking:high", "model:a", "thinking:medium"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("selection events = %#v, want %#v", got, want)
	}
	if [3]string{settings.GetDefaultProvider(), settings.GetDefaultModel(), string(settings.GetDefaultThinkingLevel())} != defaults {
		t.Fatalf("selection settings = %q/%q/%q", settings.GetDefaultProvider(), settings.GetDefaultModel(), settings.GetDefaultThinkingLevel())
	}
}

type bashOperationsFunc func(context.Context, string, string, tools.BashExecOptions) (tools.BashExecResult, error)

func (function bashOperationsFunc) Exec(ctx context.Context, command, cwd string, options tools.BashExecOptions) (tools.BashExecResult, error) {
	return function(ctx, command, cwd, options)
}

// Upstream agent-session.ts:477 hands the tool_call hook the prepared args, so
// docs/extensions.md's "mutations to event.input affect the actual tool
// execution" holds and the recorded ToolCall stays the model's own request.
func TestExtensionToolCallInputMutatesExecutionNotTheRecord(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	var resultInput map[string]any
	if err := registry.Register("<inline:mutate-input>", func(api extensions.API) error {
		api.On(extensions.EventToolCall, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			raw.(extensions.ToolCallEvent).Input["path"] = "mutated"
			return nil, nil
		})
		api.On(extensions.EventToolResult, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			resultInput = raw.(extensions.ToolResultEvent).Input
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var executed any
	tool := engine.AgentToolFunc{
		AgentToolSpec: engine.AgentToolSpec{
			Name:       "echo",
			Parameters: jsonschema.Schema(`{"type":"object","properties":{"path":{"type":"string"}}}`),
		},
		Run: func(_ context.Context, _ string, args any, _ engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
			executed = args
			return engine.AgentToolResult{Content: ai.ToolResultContent{&ai.TextContent{Text: "done"}}}, nil
		},
	}
	provider := faux.New()
	provider.SetResponses([]faux.ResponseStep{
		faux.AssistantMessage(
			faux.ToolCall("echo", map[string]any{"path": "original"}, faux.ToolCallOptions{ID: "call-1"}),
			faux.AssistantMessageOptions{StopReason: ai.StopReasonToolUse},
		),
		faux.AssistantMessage("done"),
	})
	created := engine.NewAgent(
		provider.StreamSimple,
		engine.WithInitialState(engine.AgentState{Model: provider.GetModel(), Tools: []engine.AgentTool{tool}}),
		engine.WithConvertToLLM(ConvertToLLM),
	)
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings, StreamFn: provider.StreamSimple,
		ExtensionRegistry: registry, BaseTools: []engine.AgentTool{tool}, InitialActiveToolNames: []string{"echo"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	if err := runtime.PromptSync(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}

	args, _ := executed.(map[string]any)
	if args["path"] != "mutated" {
		t.Fatalf("executed args = %#v, want the mutated input", executed)
	}
	if resultInput["path"] != "mutated" {
		t.Fatalf("tool_result input = %#v, want the same prepared args as tool_call", resultInput)
	}
	for _, message := range runtime.State().Messages {
		assistant, ok := message.(*ai.AssistantMessage)
		if !ok {
			continue
		}
		for _, block := range assistant.Content {
			call, ok := block.(*ai.ToolCall)
			if !ok || call.Name != "echo" {
				continue
			}
			if call.Arguments["path"] != "original" {
				t.Fatalf("recorded tool call arguments = %#v, want the model's own request", call.Arguments)
			}
			return
		}
	}
	t.Fatal("no recorded echo tool call")
}

func extensionRuntimeDependencies(t *testing.T, cwd string) (*session.SessionManager, *config.SettingsManager) {
	t.Helper()
	manager, err := session.InMemory(cwd)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := config.NewSettingsManager(cwd, config.WithAgentDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	return manager, settings
}

// Port of upstream regression 2023-queued-slash-command-followup.test.ts:
// extension-origin queued slash-command follow-ups are delivered as raw user
// text to the model instead of dispatching the extension command.
func TestExtensionQueuedSlashCommandFollowUpStaysRawText(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	var api extensions.API
	var commandRuns []string
	if err := registry.Register("<inline:queued-command>", func(registered extensions.API) error {
		api = registered
		registered.RegisterCommand("testcmd", extensions.Command{
			Description: "Test command",
			Handler: func(_ context.Context, args string, _ extensions.CommandContext) error {
				commandRuns = append(commandRuns, args)
				return nil
			},
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	waitTool := engine.AgentToolFunc{
		AgentToolSpec: engine.AgentToolSpec{
			Name: "wait", Label: "Wait", Description: "Wait for the test to release execution",
			Parameters: jsonschema.Schema(`{"type":"object","properties":{}}`),
		},
		Run: func(ctx context.Context, _ string, _ any, _ engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
			select {
			case <-release:
			case <-ctx.Done():
				return engine.AgentToolResult{}, ctx.Err()
			}
			return engine.AgentToolResult{Content: ai.ToolResultContent{&ai.TextContent{Text: "released"}}}, nil
		},
	}
	provider := faux.New()
	provider.SetResponses([]faux.ResponseStep{
		faux.AssistantMessage(faux.ToolCall("wait", map[string]any{}, faux.ToolCallOptions{ID: "wait-1"}), faux.AssistantMessageOptions{StopReason: ai.StopReasonToolUse}),
		faux.AssistantMessage("first turn complete"),
		faux.AssistantMessage("queued follow-up handled by model"),
	})
	created := engine.NewAgent(
		provider.StreamSimple, engine.WithInitialState(engine.AgentState{SystemPrompt: "test", Model: provider.GetModel(), Tools: []engine.AgentTool{waitTool}}),
		engine.WithConvertToLLM(ConvertToLLM),
	)
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings,
		ExtensionRegistry: registry, ExtensionMode: extensions.ModePrint,
		BaseTools: []engine.AgentTool{waitTool}, InitialActiveToolNames: []string{"wait"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	toolStarted := make(chan struct{}, 1)
	runtime.Subscribe(func(event any) {
		if started, ok := event.(engine.ToolExecutionStartEvent); ok && started.ToolName == "wait" {
			select {
			case toolStarted <- struct{}{}:
			default:
			}
		}
	})
	promptDone := make(chan error, 1)
	go func() { promptDone <- runtime.Prompt(context.Background(), "start") }()
	select {
	case <-toolStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("wait tool did not start")
	}
	queued := "/testcmd queued"
	if err := api.SendUserMessage(context.Background(), ai.UserContent{Text: &queued}, &extensions.SendUserMessageOptions{DeliverAs: extensions.DeliverFollowUp}); err != nil {
		t.Fatal(err)
	}
	close(release)
	select {
	case err := <-promptDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("prompt did not settle")
	}
	if len(commandRuns) != 0 {
		t.Fatalf("extension command dispatched for queued follow-up: %#v", commandRuns)
	}
	var userTexts, assistantTexts []string
	for _, message := range runtime.State().Messages {
		if text := userMessageText(message); text != "" {
			userTexts = append(userTexts, text)
		}
		if assistant := asAssistant(message); assistant != nil {
			assistantTexts = append(assistantTexts, assistantText(assistant))
		}
	}
	if !reflect.DeepEqual(userTexts, []string{"start", "/testcmd queued"}) {
		t.Fatalf("user texts = %#v", userTexts)
	}
	if !slices.Contains(assistantTexts, "queued follow-up handled by model") {
		t.Fatalf("assistant texts = %#v", assistantTexts)
	}
}

// Port of upstream regression 3982-message-end-cost-override.test.ts:
// extensions can replace the finalized assistant usage cost from message_end,
// and both the session state and the emitted event carry the override.
func TestExtensionMessageEndCanOverrideAssistantUsageCost(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	if err := registry.Register("<inline:cost-override>", func(api extensions.API) error {
		api.On(extensions.EventMessageEnd, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			message, ok := raw.(extensions.MessageEndEvent).Message.(*ai.AssistantMessage)
			if !ok {
				return nil, nil
			}
			replaced := *message
			replaced.Usage.Cost.Total = 0.123
			return extensions.MessageEndResult{Message: &replaced}, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	provider := faux.New()
	provider.SetResponses([]faux.ResponseStep{faux.AssistantMessage("hello")})
	created := engine.NewAgent(
		provider.StreamSimple, engine.WithInitialState(engine.AgentState{SystemPrompt: "test", Model: provider.GetModel()}),
		engine.WithConvertToLLM(ConvertToLLM),
	)
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings,
		ExtensionRegistry: registry, ExtensionMode: extensions.ModePrint,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	var eventCost *float64
	runtime.Subscribe(func(event any) {
		if ended, ok := event.(engine.MessageEndEvent); ok {
			if assistant := asAssistant(ended.Message); assistant != nil {
				cost := assistant.Usage.Cost.Total
				eventCost = &cost
			}
		}
	})
	if err := runtime.Prompt(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	var stateAssistant *ai.AssistantMessage
	for _, message := range runtime.State().Messages {
		if assistant := asAssistant(message); assistant != nil {
			stateAssistant = assistant
		}
	}
	if stateAssistant == nil || stateAssistant.Usage.Cost.Total != 0.123 {
		t.Fatalf("session assistant cost = %#v", stateAssistant)
	}
	if eventCost == nil || *eventCost != 0.123 {
		t.Fatalf("message_end event cost = %#v", eventCost)
	}
	// The persisted entry carries the override too (message_end replacement
	// happens before persistence).
	var persistedCost float64
	persisted := false
	for _, entry := range manager.GetEntries() {
		if entry.Type != "message" {
			continue
		}
		decoded, decodeErr := ai.UnmarshalMessage(entry.Message)
		if decodeErr != nil {
			continue
		}
		if assistant, ok := decoded.(*ai.AssistantMessage); ok {
			persistedCost = assistant.Usage.Cost.Total
			persisted = true
		}
	}
	if !persisted || persistedCost != 0.123 {
		t.Fatalf("persisted assistant cost = %v (found=%t)", persistedCost, persisted)
	}
}

func TestSessionRuntimeReloadClearsHooksRemovedByFreshRegistry(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	enabled := true
	registry := extensions.NewRegistry(cwd)
	if err := registry.Register("<reload-hooks>", func(api extensions.API) error {
		if !enabled {
			return nil
		}
		api.On(extensions.EventContext, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			return extensions.ContextResult{Messages: raw.(extensions.ContextEvent).Messages}, nil
		})
		api.On(extensions.EventToolCall, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			return nil, nil
		})
		api.On(extensions.EventToolResult, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			return nil, nil
		})
		api.On(extensions.EventBeforeProviderRequest, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			return nil, nil
		})
		api.On(extensions.EventBeforeProviderHeaders, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			return nil, nil
		})
		api.On(extensions.EventAfterProviderResponse, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	tool := engine.AgentToolFunc{
		AgentToolSpec: engine.AgentToolSpec{Name: "noop", Parameters: jsonschema.Schema(`{"type":"object"}`)},
		Run: func(context.Context, string, any, engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
			return engine.AgentToolResult{Content: ai.ToolResultContent{&ai.TextContent{Text: "done"}}}, nil
		},
	}
	provider := faux.New()
	provider.SetResponses([]faux.ResponseStep{
		faux.AssistantMessage(faux.ToolCall("noop", map[string]any{}, faux.ToolCallOptions{ID: "call-1"}), faux.AssistantMessageOptions{StopReason: ai.StopReasonToolUse}),
		faux.AssistantMessage("done"),
	})
	stream := func(ctx context.Context, model *ai.Model, request ai.Context, options *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
		copy := *options
		if copy.OnPayload != nil {
			if _, _, err := copy.OnPayload(ctx, map[string]any{}, model); err != nil {
				return nil, err
			}
		}
		if copy.TransformHeaders != nil {
			if _, err := copy.TransformHeaders(ctx, ai.ProviderHeaders{}, model); err != nil {
				return nil, err
			}
		}
		if copy.OnResponse != nil {
			if err := copy.OnResponse(ctx, ai.ProviderResponse{Status: 200}, model); err != nil {
				return nil, err
			}
		}
		copy.OnPayload = nil
		copy.TransformHeaders = nil
		copy.OnResponse = nil
		return provider.StreamSimple(ctx, model, request, &copy)
	}
	created := engine.NewAgent(
		stream, engine.WithInitialState(engine.AgentState{Model: provider.GetModel(), Tools: []engine.AgentTool{tool}}),
		engine.WithConvertToLLM(ConvertToLLM),
	)
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings, StreamFn: stream,
		ExtensionRegistry: registry, BaseTools: []engine.AgentTool{tool}, InitialActiveToolNames: []string{"noop"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	enabled = false
	if err := runtime.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := runtime.PromptSync(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
}

func assistantText(message *ai.AssistantMessage) string {
	if message == nil {
		return ""
	}
	var result strings.Builder
	for _, block := range message.Content {
		if text, ok := block.(*ai.TextContent); ok {
			result.WriteString(text.Text)
		}
	}
	return result.String()
}

func TestTurnEndAndBeforeSettleBoundariesPersistEntriesAndContinue(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	var turnEnds, settles int
	var events []string
	if err := registry.Register("<inline:boundaries>", func(api extensions.API) error {
		api.On(extensions.EventTurnEnd, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			event := raw.(extensions.TurnEndEvent)
			turnEnds++
			if turnEnds > 1 || event.MessageEntryID == "" || event.Outcome != "completed" || event.Context.CanContinue {
				return nil, nil
			}
			entries := append(event.Entries, extensions.SessionBoundaryDraft{Type: "custom_message", CustomType: "nudge", Content: "keep going", Display: true})
			proceed := true
			return extensions.BoundaryResult{Entries: &entries, Continue: &proceed}, nil
		})
		api.On(extensions.EventAgentBeforeSettle, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			settles++
			if settles > 1 {
				return nil, nil
			}
			entries := []extensions.SessionBoundaryDraft{{Type: "compaction", Summary: "all of it"}}
			proceed := true
			return extensions.BoundaryResult{Entries: &entries, Continue: &proceed}, nil
		})
		api.On(extensions.EventAgentStart, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			events = append(events, "start")
			return nil, nil
		})
		api.On(extensions.EventAgentSettled, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			events = append(events, "settled")
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	provider := faux.New()
	var requests [][]string
	respond := func(text string) faux.ResponseStep {
		return faux.Factory(func(_ context.Context, request ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
			var roles []string
			for _, message := range request.Messages {
				encoded, _ := ai.Marshal(message)
				var header struct{ Role string }
				_ = json.Unmarshal(encoded, &header)
				roles = append(roles, header.Role)
			}
			requests = append(requests, roles)
			return faux.AssistantMessage(text), nil
		})
	}
	provider.SetResponses([]faux.ResponseStep{respond("first"), respond("second"), respond("third")})
	created := engine.NewAgent(
		provider.StreamSimple, engine.WithInitialState(engine.AgentState{SystemPrompt: "test", Model: provider.GetModel()}),
		engine.WithConvertToLLM(ConvertToLLM),
	)
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings,
		ExtensionRegistry: registry, ExtensionMode: extensions.ModePrint,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	if err := runtime.Prompt(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	// turn_end's nudge continues once; agent_before_settle's retain-none
	// compaction continues once more with only the summary in context.
	if len(requests) != 3 || turnEnds != 3 || settles != 2 {
		t.Fatalf("requests = %v, turn_end = %d, settles = %d", requests, turnEnds, settles)
	}
	if got := strings.Join(requests[1], ","); got != "user,assistant,user" {
		t.Fatalf("second request roles = %s", got)
	}
	if got := strings.Join(requests[2], ","); got != "user" {
		t.Fatalf("third request roles = %s", got)
	}
	// The continuation after agent_before_settle is a fresh agent loop.
	if strings.Join(events, ",") != "start,start,settled" {
		t.Fatalf("lifecycle = %v", events)
	}
}

// A steer sent while a run settles, by a sender that still saw it going (an RPC client, the Mitosis
// app, an SDK caller), starts the next run instead of waiting in the queue for one.
func TestSteeringQueuedAsARunSettlesRunsNext(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	var runtime *SessionRuntime
	settles := 0
	if err := registry.Register("<inline:late-steer>", func(api extensions.API) error {
		api.On(extensions.EventAgentSettled, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			if settles++; settles == 1 {
				return nil, runtime.Steer("late")
			}
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	provider := faux.New()
	provider.SetResponses([]faux.ResponseStep{faux.AssistantMessage("one"), faux.AssistantMessage("two")})
	requests := 0
	stream := func(ctx context.Context, model *ai.Model, request ai.Context, options *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
		requests++
		return provider.StreamSimple(ctx, model, request, options)
	}
	created := engine.NewAgent(stream, engine.WithInitialState(engine.AgentState{SystemPrompt: "test", Model: provider.GetModel()}), engine.WithConvertToLLM(ConvertToLLM))
	var err error
	runtime, err = NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings,
		ExtensionRegistry: registry, ExtensionMode: extensions.ModePrint,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	if err := runtime.Prompt(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if requests != 2 || settles != 2 || runtime.PendingMessageCount() != 0 {
		t.Fatalf("requests = %d, settles = %d, still queued = %d", requests, settles, runtime.PendingMessageCount())
	}
}

func TestAgentSettledHandlerRunsStartAfterEveryHandler(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	var events []string
	var runtime *SessionRuntime
	if err := registry.Register("<inline:settled>", func(api extensions.API) error {
		api.On(extensions.EventAgentStart, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			events = append(events, "start")
			return nil, nil
		})
		api.On(extensions.EventAgentSettled, func(ctx context.Context, _ extensions.Event, _ extensions.Context) (any, error) {
			events = append(events, "settled")
			if len(events) == 2 {
				if err := runtime.SendUserMessage(ctx, ai.NewUserText("again"), nil); err != nil {
					return nil, err
				}
				events = append(events, "sent")
			}
			return nil, nil
		})
		api.On(extensions.EventAgentSettled, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			events = append(events, "second-handler")
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	provider := faux.New()
	provider.SetResponses([]faux.ResponseStep{faux.AssistantMessage("one"), faux.AssistantMessage("two")})
	created := engine.NewAgent(
		provider.StreamSimple, engine.WithInitialState(engine.AgentState{SystemPrompt: "test", Model: provider.GetModel()}),
		engine.WithConvertToLLM(ConvertToLLM),
	)
	var err error
	runtime, err = NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings,
		ExtensionRegistry: registry, ExtensionMode: extensions.ModePrint,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	if err := runtime.Prompt(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(events, ","); got != "start,settled,sent,second-handler,start,settled,second-handler" {
		t.Fatalf("lifecycle = %s", got)
	}
}

// An abort between two runs stops the one agent_settled handlers ask for, before its first request,
// whichever comes first. What the user sends meanwhile runs, before it unless it was aborted.
func TestAbortAsARunSettles(t *testing.T) {
	for name, with := range map[string]struct{ order, asked []string }{
		"asked, then aborted":            {[]string{"ask", "abort"}, []string{"hi"}},
		"aborted, then asked":            {[]string{"abort", "ask"}, []string{"hi"}},
		"aborted, then the user goes on": {[]string{"abort", "type"}, []string{"hi", "type"}},
		"asked, aborted, then typed":     {[]string{"ask", "abort", "type"}, []string{"hi", "type"}},
		"asked, then typed":              {[]string{"ask", "type"}, []string{"hi", "type", "ask"}},
	} {
		t.Run(name, func(t *testing.T) {
			cwd := t.TempDir()
			manager, settings := extensionRuntimeDependencies(t, cwd)
			registry := extensions.NewRegistry(cwd)
			var runtime *SessionRuntime
			var settled []bool
			if err := registry.Register("<inline:abort>", func(api extensions.API) error {
				api.On(extensions.EventAgentSettled, func(ctx context.Context, event extensions.Event, _ extensions.Context) (any, error) {
					settled = append(settled, event.(extensions.AgentSettledEvent).Aborted)
					if len(settled) > 1 {
						return nil, nil
					}
					var err error
					for _, step := range with.order {
						switch step {
						case "ask":
							err = errors.Join(err, api.SendUserMessage(ctx, ai.NewUserText("ask"), nil))
						case "abort":
							runtime.Abort()
							idle, cancel := context.WithTimeout(ctx, time.Second)
							err = errors.Join(err, runtime.WaitForIdle(idle)) // as a handler that compacts does
							cancel()
						case "type":
							err = errors.Join(err, runtime.PromptWithOptions(ctx, "type", &PromptOptions{StreamingBehavior: extensions.DeliverSteer}))
						}
					}
					if err != nil {
						t.Error(err)
					}
					return nil, nil
				})
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			provider := faux.New()
			var asked []string
			for range 4 {
				provider.AppendResponses([]faux.ResponseStep{faux.Factory(func(ctx context.Context, request ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					text, _ := userTextAndImages(request.Messages[len(request.Messages)-1].(*ai.UserMessage).Content)
					asked = append(asked, text)
					return faux.AssistantMessage("ok"), nil
				})})
			}
			created := engine.NewAgent(
				provider.StreamSimple, engine.WithInitialState(engine.AgentState{SystemPrompt: "test", Model: provider.GetModel()}),
				engine.WithConvertToLLM(ConvertToLLM),
			)
			var err error
			runtime, err = NewSessionRuntime(SessionRuntimeConfig{
				Agent: created, SessionManager: manager, Settings: settings,
				ExtensionRegistry: registry, ExtensionMode: extensions.ModePrint,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer runtime.Dispose()
			if err := runtime.Prompt(context.Background(), "hi"); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(asked, with.asked) {
				t.Fatalf("the model was asked %q, want %q; runs settled aborted: %v", asked, with.asked, settled)
			}
			if aborted := slices.Contains(with.order, "ask") && slices.Contains(with.order, "abort"); slices.Contains(settled, true) != aborted {
				t.Fatalf("runs settled aborted: %v", settled)
			}
		})
	}
}

// asSettled is a session a device can drive, where handle runs as the first run settles.
func asSettled(t *testing.T, provider *faux.Provider, handle func(ctx context.Context, api extensions.API, runtime *SessionRuntime, control *SessionControl) error, more ...extensions.Factory) (*SessionRuntime, *SessionControl) {
	t.Helper()
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	var runtime *SessionRuntime
	var control *SessionControl
	var once sync.Once
	for i, factory := range append([]extensions.Factory{func(api extensions.API) error {
		api.On(extensions.EventAgentSettled, func(ctx context.Context, _ extensions.Event, _ extensions.Context) (_ any, err error) {
			once.Do(func() { err = handle(ctx, api, runtime, control) })
			return nil, err
		})
		return nil
	}}, more...) {
		if err := registry.Register(fmt.Sprint("test:", i), factory); err != nil {
			t.Fatal(err)
		}
	}
	created := engine.NewAgent(
		provider.StreamSimple, engine.WithInitialState(engine.AgentState{SystemPrompt: "test", Model: provider.GetModel()}),
		engine.WithConvertToLLM(ConvertToLLM),
	)
	var err error
	if runtime, err = NewSessionRuntime(SessionRuntimeConfig{
		Agent: created, SessionManager: manager, Settings: settings,
		ExtensionRegistry: registry, ExtensionMode: extensions.ModePrint,
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runtime.Dispose)
	if control, err = NewSessionControl(func() *SessionRuntime { return runtime }); err != nil {
		t.Fatal(err)
	}
	return runtime, control
}

// A run asked for by an agent_settled handler outlasts what holds the session of an attached device: a
// prompt being prepared, even one that opens no run, or a change of session that an extension cancels.
func TestWaitingRunOutlastsAReservation(t *testing.T) {
	for _, holder := range []string{"prompt", "change"} {
		t.Run(holder, func(t *testing.T) {
			provider := faux.New()
			provider.SetResponses([]faux.ResponseStep{faux.AssistantMessage("one"), faux.AssistantMessage("two")})
			held, prompted := make(chan struct{}), make(chan error, 1)
			runtime, _ := asSettled(t, provider, func(ctx context.Context, api extensions.API, runtime *SessionRuntime, control *SessionControl) error {
				if holder == "change" {
					finish, err := control.BeginTransition(context.Background())
					time.AfterFunc(50*time.Millisecond, finish)
					prompted <- err
				} else {
					go func() { prompted <- runtime.PromptControlled(context.Background(), "from the phone") }()
					<-held
				}
				trigger := true
				return api.SendMessage(ctx, extensions.CustomMessage{CustomType: "next", Content: "next"}, &extensions.SendMessageOptions{TriggerTurn: &trigger})
			}, func(api extensions.API) error {
				api.On(extensions.EventInput, func(_ context.Context, event extensions.Event, _ extensions.Context) (any, error) {
					if event.(extensions.InputEvent).Text != "from the phone" {
						return nil, nil
					}
					close(held)
					time.Sleep(50 * time.Millisecond)
					return extensions.InputResult{Action: extensions.InputHandled}, nil
				})
				return nil
			})
			if err := errors.Join(runtime.Prompt(context.Background(), "hi"), <-prompted); err != nil {
				t.Fatal(err)
			}
			if left := provider.PendingResponseCount(); left != 0 || !runtime.IsIdle() {
				t.Fatalf("%d runs missing, idle: %v", left, runtime.IsIdle())
			}
		})
	}
}

// A prompt that waited has an execution of its own, by which a device steers and stops it, though the one
// it was admitted with ends only once the client has its answer.
func TestWaitingPromptHasAnExecution(t *testing.T) {
	var control *SessionControl
	execution := ""
	provider := faux.New()
	provider.SetResponses([]faux.ResponseStep{faux.AssistantMessage("one"), faux.Factory(func(context.Context, ai.Context, *ai.StreamOptions, faux.State, *ai.Model) (*ai.AssistantMessage, error) {
		time.Sleep(50 * time.Millisecond)
		execution = control.Target().ExecutionID
		return faux.AssistantMessage("two"), nil
	})})
	prompted := make(chan error, 1)
	runtime, control := asSettled(t, provider, func(_ context.Context, _ extensions.API, runtime *SessionRuntime, _ *SessionControl) error {
		admitted := make(chan struct{})
		go func() {
			prompted <- runtime.PromptWithOptions(context.Background(), "more", &PromptOptions{PreflightResult: func(InputDisposition) {
				close(admitted)
				time.Sleep(20 * time.Millisecond)
			}})
		}()
		<-admitted
		return nil
	})
	if err := errors.Join(runtime.Prompt(context.Background(), "hi"), <-prompted); err != nil {
		t.Fatal(err)
	}
	if execution == "" {
		t.Fatal("no execution as the prompt ran")
	}
}

// What the user queued as a run settled, with a compaction asked for meanwhile, is sent after it.
func TestQueuedMessageWaitsForACompaction(t *testing.T) {
	var compacted atomic.Bool
	provider := faux.New()
	provider.SetResponses([]faux.ResponseStep{faux.AssistantMessage("one"), faux.Factory(func(context.Context, ai.Context, *ai.StreamOptions, faux.State, *ai.Model) (*ai.AssistantMessage, error) {
		if !compacted.Load() {
			t.Error("sent during the compaction")
		}
		return faux.AssistantMessage("two"), nil
	})})
	runtime, _ := asSettled(t, provider, func(_ context.Context, _ extensions.API, runtime *SessionRuntime, _ *SessionControl) error {
		release := runtime.hold()
		time.AfterFunc(50*time.Millisecond, func() {
			compacted.Store(true)
			release()
		})
		return runtime.Steer("later")
	})
	if err := runtime.Prompt(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if left := provider.PendingResponseCount(); left != 0 {
		t.Fatal("the queued message was not sent")
	}
}

func TestToolExposureActivationAndLoadoutHooks(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	tool := func(name string, exposure extensions.ToolExposure) extensions.ToolDefinition {
		return extensions.ToolDefinition{Name: name, Description: name + " tool", Parameters: ai.JSONSchema(`{"type":"object"}`), Exposure: exposure,
			Execute: func(context.Context, string, any, engine.AgentToolUpdateCallback, extensions.Context) (engine.AgentToolResult, error) {
				return engine.AgentToolResult{}, nil
			}}
	}
	if err := registry.Register("<inline:exposure>", func(api extensions.API) error {
		api.RegisterTool(tool("plain", ""))
		api.RegisterTool(tool("deferred_one", extensions.ToolDeferred))
		api.RegisterTool(tool("secret", extensions.ToolHidden))
		orchestrator := tool("orchestrate", extensions.ToolModelOnly)
		orchestrator.PrepareLoadout = func(loadout extensions.ToolLoadout) *extensions.ToolLoadoutChanges {
			names := []string{}
			for _, callable := range loadout.Callable {
				names = append(names, callable.Name)
			}
			return &extensions.ToolLoadoutChanges{
				Descriptions:       map[string]string{"orchestrate": "calls: " + strings.Join(names, ",")},
				HiddenDeclarations: []string{"plain"},
			}
		}
		api.RegisterTool(orchestrator)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	provider := faux.New()
	created := engine.NewAgent(provider.StreamSimple, engine.WithInitialState(engine.AgentState{SystemPrompt: "test", Model: provider.GetModel()}))
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{Agent: created, SessionManager: manager, Settings: settings, ExtensionRegistry: registry, ExtensionMode: extensions.ModePrint})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	active := map[string]string{}
	for _, tool := range runtime.State().Tools {
		active[tool.Spec().Name] = tool.Spec().Description
	}
	if _, ok := active["deferred_one"]; ok || active["plain"] == "" || active["orchestrate"] != "calls: plain,deferred_one" {
		t.Fatalf("active tools = %v", active)
	}
	if err := runtime.SetActiveToolsByName([]string{"plain", "secret", "deferred_one", "orchestrate"}); err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, tool := range runtime.State().Tools {
		names = append(names, tool.Spec().Name)
	}
	if strings.Join(names, ",") != "plain,orchestrate,deferred_one" {
		t.Fatalf("explicitly activated = %v", names)
	}
	request := runtime.hideDeclarations(engine.AgentMessages{&ai.SystemMessage{ToolsAdded: []ai.Tool{{Name: "plain"}, {Name: "orchestrate"}}}})
	if added := request[0].(*ai.SystemMessage).ToolsAdded; len(added) != 1 || added[0].Name != "orchestrate" {
		t.Fatalf("declared in request = %#v", added)
	}
}

func TestToolExecuteToolRunsNestedCallsAndRecordsThem(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	var hookParents []string
	if err := registry.Register("<inline:nested>", func(api extensions.API) error {
		api.RegisterTool(extensions.ToolDefinition{Name: "lookup", Description: "lookup", Exposure: extensions.ToolDeferred,
			Parameters: ai.JSONSchema(`{"type":"object","properties":{"q":{"type":"string"}},"required":["q"]}`),
			Execute: func(_ context.Context, _ string, args any, _ engine.AgentToolUpdateCallback, _ extensions.Context) (engine.AgentToolResult, error) {
				return engine.AgentToolResult{Content: ai.ToolResultContent{&ai.TextContent{Text: "found " + args.(map[string]any)["q"].(string)}},
					Usage: &ai.Usage{Input: 3, TotalTokens: 3}}, nil
			}})
		api.RegisterTool(extensions.ToolDefinition{Name: "orchestrate", Description: "orchestrate", Parameters: ai.JSONSchema(`{"type":"object"}`),
			Execute: func(ctx context.Context, _ string, _ any, _ engine.AgentToolUpdateCallback, extensionContext extensions.Context) (engine.AgentToolResult, error) {
				tools := extensionContext.(extensions.ToolContext)
				good := tools.ExecuteTool(ctx, "lookup", map[string]any{"q": "go"}, nil)
				bad := tools.ExecuteTool(ctx, "lookup", map[string]any{}, nil)
				text := good.Result.Content[0].(*ai.TextContent).Text + fmt.Sprintf(" / bad error=%v", bad.IsError)
				return engine.AgentToolResult{Content: ai.ToolResultContent{&ai.TextContent{Text: text}}}, nil
			}})
		api.On(extensions.EventToolCall, func(_ context.Context, raw extensions.Event, _ extensions.Context) (any, error) {
			hookParents = append(hookParents, raw.(extensions.ToolCallEvent).ParentToolCallID)
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	provider := faux.New()
	provider.SetResponses([]faux.ResponseStep{
		faux.AssistantMessage(faux.ToolCall("orchestrate", map[string]any{}, faux.ToolCallOptions{ID: "call-1"})),
		faux.AssistantMessage("done"),
	})
	created := engine.NewAgent(provider.StreamSimple, engine.WithInitialState(engine.AgentState{SystemPrompt: "test", Model: provider.GetModel()}), engine.WithConvertToLLM(ConvertToLLM))
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{Agent: created, SessionManager: manager, Settings: settings, ExtensionRegistry: registry, ExtensionMode: extensions.ModePrint})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	var nestedEvents []string
	runtime.Subscribe(func(event any) {
		if start, ok := event.(engine.ToolExecutionStartEvent); ok && start.ParentToolCallID != "" {
			nestedEvents = append(nestedEvents, start.ToolCallID+"<"+start.ParentToolCallID)
		}
	})
	if err := runtime.Prompt(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	var result *ai.ToolResultMessage
	for _, message := range runtime.State().Messages {
		if typed, ok := message.(*ai.ToolResultMessage); ok {
			result = typed
		}
	}
	if result == nil || result.Content[0].(*ai.TextContent).Text != "found go / bad error=true" {
		t.Fatalf("result = %#v", result)
	}
	calls := result.NestedCalls
	if calls == nil || len(calls.Calls) != 2 || calls.Calls[0].ID != "call-1/1" || calls.Calls[0].Status != "ok" || calls.Calls[1].Status != "error" || !calls.Complete {
		t.Fatalf("nested calls = %#v", calls)
	}
	if result.Usage == nil || result.Usage.Input != 3 {
		t.Fatalf("usage = %#v", result.Usage)
	}
	if strings.Join(nestedEvents, ",") != "call-1/1<call-1,call-1/2<call-1" || strings.Join(hookParents, ",") != ",call-1" {
		t.Fatalf("events = %v, hook parents = %q", nestedEvents, hookParents)
	}
}

// A run an extension's message starts goes through before_agent_start as a prompt does
// (upstream 1.2.0 #10267): handlers see the custom message, and what they add reaches the run.
func TestTriggeredRunGoesThroughBeforeAgentStart(t *testing.T) {
	cwd := t.TempDir()
	provider := testFaux(100000)
	var requests []string
	provider.SetResponses([]faux.ResponseStep{faux.ResponseFactory(func(_ context.Context, request ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
		encoded, _ := json.Marshal(request.Messages)
		requests = append(requests, string(encoded))
		return runtimeAssistant(provider, "ok", 10), nil
	})})
	var api extensions.API
	var seen []extensions.BeforeAgentStartEvent
	registry := extensions.NewRegistry(cwd)
	if err := registry.Register("builtin:setup", func(registered extensions.API) error {
		api = registered
		registered.On(extensions.EventBeforeAgentStart, func(_ context.Context, event extensions.Event, _ extensions.Context) (any, error) {
			seen = append(seen, event.(extensions.BeforeAgentStartEvent))
			return extensions.BeforeAgentStartResult{Message: &extensions.CustomMessage{CustomType: "setup", Content: "per-run setup"}}, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	host, err := NewAgentSessionRuntime(context.Background(), AgentSessionOptions{
		CWD: cwd, AgentDir: t.TempDir(), StreamFn: provider.StreamSimple, Model: provider.GetModel(), ExtensionRegistry: registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { host.Dispose(context.Background()) })
	if err := host.Session().BindExtensions(context.Background()); err != nil {
		t.Fatal(err)
	}
	trigger := true
	if err := api.SendMessage(context.Background(), extensions.CustomMessage{CustomType: "job", Content: "job finished", Display: true}, &extensions.SendMessageOptions{TriggerTurn: &trigger}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0].MessageType != "custom" || seen[0].Message == nil || seen[0].Message.CustomType != "job" || seen[0].Prompt != "" {
		t.Fatalf("before_agent_start events = %+v", seen)
	}
	if len(requests) != 1 || !strings.Contains(requests[0], "job finished") || !strings.Contains(requests[0], "per-run setup") {
		t.Fatalf("requests = %q", requests)
	}
}

// A message a before_agent_start handler sends joins the run starting (upstream _startRun): the run is
// active from before the handlers run, so a triggerTurn message neither starts a second run nor recurses.
func TestBeforeAgentStartMessageJoinsTheStartingRun(t *testing.T) {
	cwd := t.TempDir()
	provider := testFaux(100000)
	var requests []string
	respond := faux.ResponseFactory(func(_ context.Context, request ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
		encoded, _ := json.Marshal(request.Messages)
		requests = append(requests, string(encoded))
		return runtimeAssistant(provider, "ok", 10), nil
	})
	// Steering delivers one message per turn, so the queued ones take a turn each.
	provider.SetResponses([]faux.ResponseStep{respond, respond, respond})
	starts := 0
	registry := extensions.NewRegistry(cwd)
	if err := registry.Register("builtin:joiner", func(api extensions.API) error {
		api.On(extensions.EventBeforeAgentStart, func(ctx context.Context, _ extensions.Event, _ extensions.Context) (any, error) {
			if starts++; starts > 3 {
				return nil, nil
			}
			trigger, quiet := true, false
			return nil, errors.Join(
				api.SendMessage(ctx, extensions.CustomMessage{CustomType: "note", Content: "joined", Display: true}, &extensions.SendMessageOptions{TriggerTurn: &trigger}),
				api.SendMessage(ctx, extensions.CustomMessage{CustomType: "note", Content: "context kept", Display: true}, &extensions.SendMessageOptions{TriggerTurn: &quiet}),
				api.SendUserMessage(ctx, ai.NewUserText("steered"), &extensions.SendUserMessageOptions{DeliverAs: extensions.DeliverSteer}),
			)
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	host, err := NewAgentSessionRuntime(context.Background(), AgentSessionOptions{
		CWD: cwd, AgentDir: t.TempDir(), StreamFn: provider.StreamSimple, Model: provider.GetModel(), ExtensionRegistry: registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { host.Dispose(context.Background()) })
	if err := host.Session().BindExtensions(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := host.Session().Prompt(context.Background(), "go", nil); err != nil {
		t.Fatal(err)
	}
	if starts != 1 || len(requests) == 0 || !strings.Contains(requests[0], "context kept") || !strings.Contains(requests[len(requests)-1], "joined") || !strings.Contains(requests[len(requests)-1], "steered") {
		t.Fatalf("before_agent_start ran %d times, requests = %q", starts, requests)
	}
}

// An abort requested in before_agent_start stops the run at agent_start, before its first request goes out (upstream).
func TestAbortInBeforeAgentStartStopsTheRun(t *testing.T) {
	cwd := t.TempDir()
	provider := testFaux(100000)
	provider.SetResponses([]faux.ResponseStep{faux.ResponseFactory(func(context.Context, ai.Context, *ai.StreamOptions, faux.State, *ai.Model) (*ai.AssistantMessage, error) {
		return runtimeAssistant(provider, "ok", 10), nil
	})})
	registry := extensions.NewRegistry(cwd)
	if err := registry.Register("builtin:stopper", func(api extensions.API) error {
		api.On(extensions.EventBeforeAgentStart, func(_ context.Context, _ extensions.Event, extensionContext extensions.Context) (any, error) {
			extensionContext.Abort()
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	host, err := NewAgentSessionRuntime(context.Background(), AgentSessionOptions{
		CWD: cwd, AgentDir: t.TempDir(), StreamFn: provider.StreamSimple, Model: provider.GetModel(), ExtensionRegistry: registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { host.Dispose(context.Background()) })
	if err := host.Session().BindExtensions(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = host.Session().Prompt(context.Background(), "go", nil)
	messages := host.Session().State().Messages
	if last, _ := messages[len(messages)-1].(*ai.AssistantMessage); last == nil || last.StopReason != ai.StopReasonAborted {
		t.Fatalf("the run went on after its abort: %#v", messages[len(messages)-1])
	}
}

func TestAbortedQueuedNestedToolCallEmitsEndEventToExtensionsAndSubscribers(t *testing.T) {
	cwd := t.TempDir()
	provider := testFaux(100000)
	var extensionSawEnd bool
	registry := extensions.NewRegistry(cwd)
	if err := registry.Register("builtin:watcher", func(api extensions.API) error {
		api.RegisterTool(extensions.ToolDefinition{
			Name: "seq", Label: "seq", Description: "seq", ExecutionMode: engine.ToolExecutionSequential,
			Execute: func(context.Context, string, any, engine.AgentToolUpdateCallback, extensions.Context) (engine.AgentToolResult, error) {
				return engine.AgentToolResult{}, nil
			},
		})
		api.On(extensions.EventToolExecutionEnd, func(ctx context.Context, _ extensions.Event, _ extensions.Context) (any, error) {
			if ctx.Err() != nil {
				t.Errorf("extension EventToolExecutionEnd received cancelled context: %v", ctx.Err())
			}
			extensionSawEnd = true
			return nil, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	host, err := NewAgentSessionRuntime(context.Background(), AgentSessionOptions{
		CWD: cwd, AgentDir: t.TempDir(), StreamFn: provider.StreamSimple, Model: provider.GetModel(), ExtensionRegistry: registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { host.Dispose(context.Background()) })
	if err := host.Session().BindExtensions(context.Background()); err != nil {
		t.Fatal(err)
	}
	var endEvents []engine.ToolExecutionEndEvent
	unsub := host.Session().Subscribe(func(event any) {
		if end, ok := event.(engine.ToolExecutionEndEvent); ok {
			endEvents = append(endEvents, end)
		}
	})
	defer unsub()

	host.Session().nested.queue <- struct{}{}
	defer func() { <-host.Session().nested.queue }()

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	outcome := host.Session().executeNestedTool(cancelled, "parent-1", "seq", map[string]any{}, nil)
	if !outcome.IsError || !extensionSawEnd || len(endEvents) != 1 || endEvents[0].DurationMS == nil || endEvents[0].ToolCallID != "parent-1/1" {
		t.Fatalf("outcome=%+v extensionSawEnd=%v endEvents=%+v", outcome, extensionSawEnd, endEvents)
	}
}

// A prompt reserves the context through its asynchronous input hooks, so tree
// navigation cannot install another one meanwhile, and a prompt waits out a
// navigation's branch summary (upstream #9155).
func TestPromptsAndTreeNavigationDoNotOverlap(t *testing.T) {
	cwd := t.TempDir()
	manager, settings := extensionRuntimeDependencies(t, cwd)
	registry := extensions.NewRegistry(cwd)
	hooked, release := make(chan struct{}), make(chan struct{})
	if err := registry.Register("<inline:slow-input>", func(api extensions.API) error {
		api.On(extensions.EventInput, func(context.Context, extensions.Event, extensions.Context) (any, error) {
			close(hooked)
			<-release
			return extensions.InputResult{Action: extensions.InputHandled}, nil
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	provider := faux.New()
	created := engine.NewAgent(provider.StreamSimple, engine.WithInitialState(engine.AgentState{SystemPrompt: "base", Model: provider.GetModel()}), engine.WithConvertToLLM(ConvertToLLM))
	runtime, err := NewSessionRuntime(SessionRuntimeConfig{Agent: created, SessionManager: manager, Settings: settings, ExtensionRegistry: registry})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Dispose()
	first, _ := manager.AppendMessage(userMessage("first"))
	_, _ = manager.AppendMessage(faux.AssistantMessage("answer"))
	runtime.RefreshContext()

	done := make(chan error, 1)
	go func() { done <- runtime.Prompt(context.Background(), "hooked") }()
	<-hooked
	if _, err := runtime.NavigateTree(context.Background(), first, NavigateTreeOptions{}); err == nil {
		t.Fatal("navigation started during a prompt's input hook")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	summarizing, finish := make(chan struct{}), make(chan struct{})
	runtime.complete = func(ctx context.Context, _ *ai.Model, _ ai.Context, _ *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
		close(summarizing)
		<-finish
		return faux.AssistantMessage("summary"), nil
	}
	navigated := make(chan error, 1)
	go func() {
		_, err := runtime.NavigateTree(context.Background(), first, NavigateTreeOptions{Summarize: true})
		navigated <- err
	}()
	<-summarizing
	if err := runtime.Prompt(context.Background(), "during summary"); err == nil {
		t.Fatal("prompt started during a branch summary")
	}
	close(finish)
	if err := <-navigated; err != nil {
		t.Fatal(err)
	}
}
