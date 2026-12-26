// Package agent provides the high-level SDK for embedding pi's agent
// capabilities in Go programs.
//
// The primary entry point is [NewAgentSession], which creates a fully
// configured [AgentSession] from an [AgentSessionOptions] struct.
// The returned session supports [AgentSession.Prompt],
// [AgentSession.Subscribe], and [AgentSession.SubscribeChan] for
// event-driven interaction with the underlying agent.
//
// See docs/sdk.md for usage patterns and the examples/ directory for
// runnable programs covering minimal, custom-model, tools, settings,
// session management, and full-control configurations.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	sessionstore "github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/agent/tools"
	"github.com/OrdalieTech/orb/ai"
	allapi "github.com/OrdalieTech/orb/ai/api/all"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/host"
)

// AgentSession is the public embedding type. It wraps the internal
// SessionRuntime and exposes the full agent lifecycle: prompting, event
// subscription, model/thinking management, compaction, and tree navigation.
type AgentSession = SessionRuntime

// NativeSession attaches a native session executor to a runtime about to be made.
type NativeSession func(*SessionRuntimeConfig) (bind func(*SessionRuntime), err error)

// AgentSessionOptions configures [NewAgentSession]. Fields mirror upstream
// createAgentSession options; zero values select sensible defaults.
type AgentSessionOptions struct {
	// SessionLoop optionally delegates complete turns to a session executor.
	SessionLoop engine.SessionLoop

	// Native optionally lets a native session executor take over the runtime of the models it runs. It
	// gets the runtime's configuration before anything observes it; bind then gets the runtime.
	Native NativeSession

	// ContextUsage optionally supplies executor-owned context telemetry.
	// It must be concurrency-safe; nil keeps Orb’s normal token estimate.
	ContextUsage func() *harness.ContextUsage

	// CWD is the working directory for tool execution and resource discovery.
	// Defaults to the SessionManager's CWD if set, else ".".
	CWD string

	// AgentDir is the global config directory (auth.json, models.json, skills,
	// extensions). Defaults to Host.AgentDir, else ~/.orb/agent.
	AgentDir string

	// Host supplies the platform ports (DECISIONS.md P10). When set, services
	// left nil are built from it instead of the process environment and disk.
	Host *host.Host

	// Model selects the initial model. When nil, NewAgentSession restores the
	// session model, then tries the settings default and available models.
	Model *ai.Model

	// ThinkingLevel sets the initial thinking budget. Clamped to the model's
	// supported range. Zero value defaults to "medium" for reasoning models
	// or "off" otherwise.
	ThinkingLevel ai.ModelThinkingLevel

	// ScopedModels restricts model cycling (CycleModel) to this set.
	ScopedModels []ScopedModel

	// StreamFn provides the LLM streaming backend. Defaults to the built-in
	// provider dispatcher when nil.
	StreamFn engine.StreamFn

	// GetAPIKey resolves API keys at request time. With the default StreamFn,
	// a nil resolver is derived from ModelRegistry.
	GetAPIKey engine.GetAPIKeyFunc

	// GetRequestAuth resolves request-time auth (OAuth tokens, Copilot baseURL).
	// When set, takes precedence over GetAPIKey for API key resolution; with
	// the default StreamFn, a nil resolver is derived from ModelRegistry.
	GetRequestAuth engine.GetRequestAuthFunc

	// GetModelHeaders provides per-request headers (e.g. attribution).
	GetModelHeaders engine.GetModelHeadersFunc

	// AvailableModels returns all models the host considers available.
	// Used by CycleModel when ScopedModels is empty.
	AvailableModels func() []ai.Model

	// ModelRegistry provides model resolution, auth checking, available-model
	// discovery, and session model restoration. Created from AgentDir when nil.
	ModelRegistry *config.ModelRegistry

	// NoTools suppresses default tool construction:
	//   "all"     — start with no tools at all
	//   "builtin" — disable default built-ins but keep extension/custom tools
	NoTools string

	// Tools is an allowlist of tool names. When provided, only listed tools
	// are enabled. Applies to built-in, extension, and custom tools.
	// When nil, the default set (read, bash, edit, write) is used unless
	// NoTools changes that.
	Tools []string

	// ExcludeTools is a denylist of tool names. Applied after Tools.
	ExcludeTools []string

	// CustomTools registers additional tool definitions alongside built-ins.
	CustomTools []extensions.ToolDefinition

	// ToolOptions overrides per-tool construction options for built-in tools.
	// Nil fields keep local defaults; settings-derived fields (AutoResizeImages,
	// ShellPath, CommandPrefix) are still applied when unset on the override.
	//
	// The options — including the nested per-tool structs — are captured by
	// the session and re-read whenever tools are rebuilt (also by
	// extension-driven tool rebuilds); they must not be mutated after
	// NewAgentSession returns.
	ToolOptions *tools.ToolsOptions

	// SessionManager controls session persistence. When nil a persistent
	// session is created for CWD (matching upstream default).
	SessionManager *sessionstore.SessionManager

	// Settings controls compaction, retry, and other runtime behavior.
	// When nil a default SettingsManager is created for CWD.
	Settings *config.SettingsManager

	// Resources supplies context files, skills, prompt templates, and the
	// system prompt. ResourceLoader takes precedence when both are provided.
	Resources *Resources

	// ResourceLoader supplies reloadable resources and native extensions. When
	// nil with no Resources override, DefaultResourceLoader is used.
	ResourceLoader ResourceLoader

	// ExtensionRegistry holds registered extensions. When non-nil and
	// non-empty, extensions are bound to the session runtime.
	ExtensionRegistry *extensions.Registry

	// SessionStartEvent metadata emitted when extensions bind.
	SessionStartEvent *extensions.SessionStartEvent

	// DeferExtensionStart leaves session_start activation to
	// [SessionRuntime.BindExtensions]. Runtime hosts use it so setup and host
	// rebinding finish before extensions observe the new session.
	DeferExtensionStart bool

	// ProjectTrustContext is supplied by replacement hosts for the effective
	// CWD so a custom runtime factory can resolve project trust before loading
	// project-scoped services.
	ProjectTrustContext extensions.ProjectTrustContext

	// SlashResolver handles /command and /skill expansion. When nil it is
	// derived from discovered skills and prompt templates.
	SlashResolver *SlashResolver

	// Clock supplies JavaScript Date.now-compatible milliseconds for message
	// and runtime timestamps (agent loop and session runtime). Defaults to the
	// wall clock; embedders and deterministic tests inject a fixed clock. It
	// does not reach a SessionManager passed in by the caller — create that
	// with session.WithClock to pin persisted entry timestamps too.
	Clock func() int64

	// BuiltinToolPrompts overrides the system-prompt contribution of named
	// built-in tools for this session (a present zero value suppresses the
	// contribution). The extension session bridge uses it to mirror upstream's
	// createCodingTools surface, which carries bash's contribution only.
	BuiltinToolPrompts map[string]ToolPromptContribution
}

// AgentSessionRuntimeDiagnostic is a non-fatal issue collected while creating
// cwd-bound SDK services.
type AgentSessionRuntimeDiagnostic struct {
	Type    string
	Message string
}

// AgentSessionServices are the cwd-bound services used by one session
// instance. A replacement runtime exposes the newly resolved set after every
// switch, fork, or new-session operation.
type AgentSessionServices struct {
	CWD               string
	AgentDir          string
	SettingsManager   *config.SettingsManager
	ModelRegistry     *config.ModelRegistry
	Resources         *Resources
	ResourceLoader    ResourceLoader
	ExtensionRegistry *extensions.Registry
	Diagnostics       []AgentSessionRuntimeDiagnostic
}

var errMissingAgentSessionServices = errors.New("agent: agent session services are required")

// AgentSessionResult is returned by [NewAgentSession].
type AgentSessionResult struct {
	// Session is the created agent session, ready for prompting.
	Session *AgentSession

	// ExtensionRegistry is the extension registry used (may be nil if no
	// extensions were configured).
	ExtensionRegistry *extensions.Registry

	// ModelFallbackMessage is set when no model can be selected or when a
	// continued session's saved model cannot be restored.
	ModelFallbackMessage string

	// Services contains the cwd-bound services used to build Session.
	Services *AgentSessionServices

	// Diagnostics contains non-fatal creation issues for the host to present.
	Diagnostics []AgentSessionRuntimeDiagnostic
}

// DefaultActiveToolNames is the upstream default tool set.
var DefaultActiveToolNames = config.DefaultToolNames

// NewAgentSession creates a fully configured [AgentSession]. It mirrors
// upstream's createAgentSession: it creates the internal Agent, wires
// streaming, resolves model and thinking-level defaults from any existing
// session state, constructs built-in tools, and returns a ready-to-prompt
// session.
//
//	result, err := agent.NewAgentSession(agent.AgentSessionOptions{
//	    StreamFn:       provider.StreamSimple,
//	    SessionManager: sessionMgr,
//	    Model:          &model,
//	})
//	if err != nil { ... }
//	defer result.Session.Dispose()
//	result.Session.Prompt(ctx, "Hello")
func NewAgentSession(opts AgentSessionOptions) (*AgentSessionResult, error) {
	if opts.Host != nil {
		opts = withHostTools(opts)
	}
	cwd := opts.CWD
	if cwd == "" && opts.SessionManager != nil {
		cwd = opts.SessionManager.GetCWD()
	}
	cwd, agentDir, err := resolveSessionDirs(opts.Host, cwd, opts.AgentDir)
	if err != nil {
		return nil, err
	}

	modelRegistry := opts.ModelRegistry
	if modelRegistry == nil {
		if modelRegistry, err = newModelRegistry(opts.Host, agentDir); err != nil {
			return nil, err
		}
	}

	sm := opts.SessionManager
	if sm == nil && opts.Host != nil {
		sm, err = hostSessionManager(opts.Host, cwd)
		if err != nil {
			return nil, err
		}
	}
	if sm == nil {
		sm, err = sessionstore.Create(cwd, "", sessionstore.WithAgentDir(agentDir))
		if err != nil {
			return nil, err
		}
	}

	settings := opts.Settings
	if settings == nil {
		if settings, err = newSettings(opts.Host, cwd, agentDir); err != nil {
			return nil, err
		}
	}

	// Resolve resources and bind extension providers before model selection so
	// extension-supplied models participate in the same initial-model path as
	// built-ins and models.json entries.
	resourceLoader := opts.ResourceLoader
	resources := opts.Resources
	registry := opts.ExtensionRegistry
	if resourceLoader == nil && resources == nil {
		defaultLoader, loaderErr := NewDefaultResourceLoader(DefaultResourceLoaderOptions{
			CWD: cwd, AgentDir: agentDir, SettingsManager: settings,
		})
		if loaderErr != nil {
			return nil, loaderErr
		}
		if loaderErr = defaultLoader.Reload(context.Background(), nil); loaderErr != nil {
			return nil, loaderErr
		}
		resourceLoader = defaultLoader
	}
	if resourceLoader != nil {
		resources = resourcesFromLoader(resourceLoader)
		if registry == nil {
			registry = resourceLoader.GetExtensions()
		}
	}
	if resources == nil {
		resources = &Resources{}
	}
	if registry == nil {
		registry = extensions.NewRegistry(cwd)
	}
	providerDiagnostics := make([]AgentSessionRuntimeDiagnostic, 0)
	registry.BindModelRegistry(modelRegistry, func(extensionError extensions.ExtensionError) {
		providerDiagnostics = append(providerDiagnostics, AgentSessionRuntimeDiagnostic{
			Type: "error", Message: fmt.Sprintf("Extension %q error: %s", extensionError.ExtensionPath, extensionError.Error),
		})
	})

	streamFn := opts.StreamFn
	if streamFn == nil {
		streamFn = allapi.StreamSimple
	}

	existing := sm.BuildSessionContext()
	hasExisting := len(existing.Messages) > 0
	// existing's messages as the session manager decoded them.
	var decoded []any
	if hasExisting {
		decoded = sm.ContextMessages()
	}
	hasThinkingEntry := slices.ContainsFunc(sm.GetBranch(), func(entry sessionstore.SessionEntry) bool {
		return entry.Type == "thinking_level_change"
	})

	model, thinking, fallback := initialModel(opts, modelRegistry, settings, existing, hasThinkingEntry)

	initialActiveToolNames, knownToolNames, allowedToolNames := initialToolNames(opts, settings, sm, existing)

	systemPrompt := buildSystemPromptFromResources(resources)
	systemPrompt = strings.TrimSuffix(systemPrompt, "\nCurrent working directory: "+strings.ReplaceAll(cwd, `\`, "/"))

	// Construct built-in tools for the resolved CWD.
	baseTools, err := BuildBuiltInTools(cwd, settings, opts.ToolOptions)
	if err != nil {
		return nil, err
	}

	// Register custom tools as synthetic SDK extensions so their source metadata
	// matches upstream's per-tool <sdk:name> paths.
	for _, definition := range opts.CustomTools {
		path := "<sdk:" + definition.Name + ">"
		if registry.HasPath(path) {
			continue
		}
		if err := registry.Register(path, func(api extensions.API) error {
			api.RegisterTool(definition)
			return nil
		}); err != nil {
			return nil, err
		}
	}

	// Build prompt options for system prompt assembly.
	promptOptions := buildPromptOptions(cwd, resources, initialActiveToolNames, opts.BuiltinToolPrompts)
	if promptOptions != nil && systemPrompt != "" {
		prompt := systemPrompt
		promptOptions.CustomPrompt = &prompt
	}
	assembledPrompt := systemPrompt
	if promptOptions != nil {
		assembledPrompt = BuildSystemPrompt(*promptOptions)
	}

	opts = withRequestAuth(opts, modelRegistry)

	a := newSessionAgent(opts, settings, sm, streamFn, model, thinking)

	if hasExisting {
		a.SetMessages(engine.AgentMessages(decoded))
		if !hasThinkingEntry {
			if _, err := sm.AppendThinkingLevelChange(string(thinking)); err != nil {
				return nil, err
			}
		}
	} else {
		if model != nil {
			if _, err := sm.AppendModelChange(string(model.Provider), model.ID); err != nil {
				return nil, err
			}
		}
		if _, err := sm.AppendThinkingLevelChange(string(thinking)); err != nil {
			return nil, err
		}
	}

	// Prepare slash resolver with discovered resources.
	slashResolver := opts.SlashResolver
	if slashResolver == nil && resources != nil && (len(resources.Skills) > 0 || len(resources.PromptTemplates) > 0) {
		slashResolver = &SlashResolver{
			Skills:          resources.Skills,
			PromptTemplates: resources.PromptTemplates,
		}
	}

	availableModels := opts.AvailableModels
	if availableModels == nil {
		availableModels = func() []ai.Model { return modelRegistry.Available(nil) }
	}
	runtimeCfg := SessionRuntimeConfig{
		Agent:                  a,
		ContextUsage:           opts.ContextUsage,
		SessionManager:         sm,
		Settings:               settings,
		StreamFn:               streamFn,
		GetAPIKey:              opts.GetAPIKey,
		GetRequestAuth:         opts.GetRequestAuth,
		GetModelHeaders:        opts.GetModelHeaders,
		AvailableModels:        availableModels,
		ScopedModels:           opts.ScopedModels,
		SlashResolver:          slashResolver,
		ExtensionRegistry:      registry,
		ModelRegistry:          modelRegistry,
		BaseTools:              baseTools,
		InitialActiveToolNames: initialActiveToolNames,
		KnownToolNames:         knownToolNames,
		UsesDefaultTools:       opts.Tools == nil && opts.NoTools == "",
		AllowedToolNames:       allowedToolNames,
		ExcludedToolNames:      opts.ExcludeTools,
		RebuildBaseTools: func() ([]engine.AgentTool, error) {
			return BuildBuiltInTools(cwd, settings, opts.ToolOptions)
		},
		ResourceLoader:      resourceLoader,
		SystemPromptOptions: promptOptions, SystemPrompt: assembledPrompt,
		SessionStartEvent:   opts.SessionStartEvent,
		Clock:               opts.Clock,
		BuiltinToolPrompts:  opts.BuiltinToolPrompts,
		DeferExtensionStart: opts.DeferExtensionStart,
	}

	bind := func(*SessionRuntime) {}
	if opts.Native != nil {
		if bind, err = opts.Native(&runtimeCfg); err != nil {
			return nil, err
		}
	}
	runtime, err := NewSessionRuntime(runtimeCfg)
	if err != nil {
		return nil, err
	}
	bind(runtime)

	diagnostics := append(resourceRuntimeDiagnostics(resources), providerDiagnostics...)
	return &AgentSessionResult{
		Session:              runtime,
		ExtensionRegistry:    registry,
		ModelFallbackMessage: fallback,
		Services: &AgentSessionServices{
			CWD: cwd, AgentDir: agentDir, SettingsManager: settings,
			ModelRegistry: modelRegistry, Resources: resources, ResourceLoader: resourceLoader,
			ExtensionRegistry: registry,
			Diagnostics:       append([]AgentSessionRuntimeDiagnostic(nil), diagnostics...),
		},
		Diagnostics: diagnostics,
	}, nil
}

// newSessionAgent builds the session's engine agent from the options and
// settings and the resolved model and thinking level.
func newSessionAgent(opts AgentSessionOptions, settings *config.SettingsManager, sm *sessionstore.SessionManager, streamFn engine.StreamFn, model *ai.Model, thinking ai.ModelThinkingLevel) (a *engine.Agent) {
	agentOpts := []engine.AgentOption{
		engine.WithSessionLoop(opts.SessionLoop),
		engine.WithInitialState(engine.AgentState{
			SystemPrompt:  "",
			Model:         model,
			ThinkingLevel: thinking,
			Tools:         []engine.AgentTool{},
		}),
		engine.WithConvertToLLM(ConvertToLLMWithBlockImages(settings.GetBlockImages)),
		engine.WithSteeringMode(engine.QueueMode(settings.GetSteeringMode())),
		engine.WithFollowUpMode(engine.QueueMode(settings.GetFollowUpMode())),
	}
	if opts.Clock != nil {
		agentOpts = append(agentOpts, engine.WithClock(opts.Clock))
	}
	agentOpts = append(agentOpts, engine.WithPrepareNextTurnContext(func(_ context.Context, turn engine.PrepareNextTurnContext) (*engine.AgentLoopTurnUpdate, error) {
		state := a.StateWithoutMessages()
		next := *turn.Context
		next.SystemPrompt, next.Tools = state.SystemPrompt, state.Tools
		return &engine.AgentLoopTurnUpdate{Context: &next, Model: state.Model, ThinkingLevel: &state.ThinkingLevel}, nil
	}))
	providerRetry := settings.GetProviderRetrySettings()
	maxRetryDelay := providerRetry.MaxRetryDelayMS
	transport := settings.GetTransport()
	sessionID := sm.GetSessionID()
	agentOpts = append(agentOpts, engine.WithSimpleStreamOptions(ai.SimpleStreamOptions{
		StreamOptions: ai.StreamOptions{
			Transport:       &transport,
			SessionID:       &sessionID,
			MaxRetryDelayMS: &maxRetryDelay,
		},
		ThinkingBudgets: settings.GetThinkingBudgets(),
	}))
	if opts.GetAPIKey != nil {
		agentOpts = append(agentOpts, engine.WithAPIKeyResolver(opts.GetAPIKey))
	}
	if opts.GetRequestAuth != nil {
		agentOpts = append(agentOpts, engine.WithRequestAuthResolver(opts.GetRequestAuth))
	}
	if opts.GetModelHeaders != nil {
		agentOpts = append(agentOpts, engine.WithModelHeadersResolver(opts.GetModelHeaders))
	}
	a = engine.NewAgent(streamFn, agentOpts...)
	return a
}

// DefaultModel is the model a new session starts on: the settings' default when its provider is
// signed in, else the preferred available model; nil when none is.
func DefaultModel(modelRegistry *config.ModelRegistry, settings *config.SettingsManager) *ai.Model {
	if provider, id := settings.GetDefaultProvider(), settings.GetDefaultModel(); provider != "" && id != "" {
		if found, ok := modelRegistry.Find(provider, id); ok && modelRegistry.HasConfiguredAuth(provider, nil) {
			return &found
		}
	}
	return PreferredAvailableModel(modelRegistry.Available(nil))
}

// initialModel picks a session's model and thinking level: the session's own
// when it resumes one, else the settings' defaults, else the first available
// model; fallback explains a model that could not be restored or found.
func initialModel(opts AgentSessionOptions, modelRegistry *config.ModelRegistry, settings *config.SettingsManager, existing sessionstore.SessionContext, hasThinkingEntry bool) (model *ai.Model, thinking ai.ModelThinkingLevel, fallback string) {
	model, hasExisting := opts.Model, len(existing.Messages) > 0

	// Restore saved model from session when no explicit model is provided.
	if model == nil && hasExisting && existing.Model != nil {
		restored, found := modelRegistry.Find(existing.Model.Provider, existing.Model.ModelID)
		if found && modelRegistry.HasConfiguredAuth(existing.Model.Provider, nil) {
			model = &restored
		}
		if model == nil {
			fallback = "Could not restore model " + existing.Model.Provider + "/" + existing.Model.ModelID
		}
	}

	// Fall back to settings default, then first available model.
	if model == nil {
		model = DefaultModel(modelRegistry, settings)
		if model == nil {
			fallback = formatNoModelsAvailableMessage()
		} else if fallback != "" {
			fallback += ". Using " + string(model.Provider) + "/" + model.ID
		}
	}

	thinking = opts.ThinkingLevel
	if thinking == "" {
		if hasExisting && hasThinkingEntry {
			thinking = ai.ModelThinkingLevel(existing.ThinkingLevel)
		} else {
			// Upstream order: a new session takes the per-model level before the global default.
			if !hasExisting && model != nil {
				thinking = settings.GetModelThinkingLevel(string(model.Provider), model.ID)
			}
			if thinking == "" {
				thinking = settings.GetDefaultThinkingLevel()
			}
			if thinking == "" {
				thinking = ai.ModelThinkingMedium
			}
		}
	}
	if model != nil {
		thinking = ai.ClampThinkingLevel(model, thinking)
	} else {
		thinking = ai.ModelThinkingOff
	}
	return model, thinking, fallback
}

// initialToolNames resolves the tools a session starts with, and the ones it
// may ever enable when the options restrict them.
func initialToolNames(opts AgentSessionOptions, settings *config.SettingsManager, sm *sessionstore.SessionManager, existing sessionstore.SessionContext) (initialActiveToolNames, knownToolNames []string, allowedToolNames *[]string) {
	initialActiveToolNames = ResolveInitialTools(opts.Tools, opts.NoTools, opts.ExcludeTools, settings.GetDefaultTools())
	if opts.Tools == nil && opts.NoTools == "" {
		// A resumed session restores the loadout its branch records; tools that
		// register later, such as MCP tools, turn on when they do.
		active, known, recorded := branchLoadout(sm.GetBranch())
		knownToolNames = known
		if sm.IsHarnessBacked() && existing.ActiveToolNames != nil {
			initialActiveToolNames = filterExcluded(existing.ActiveToolNames, opts.ExcludeTools)
		} else if len(existing.Messages) > 0 && recorded {
			initialActiveToolNames = filterExcluded(active, opts.ExcludeTools)
		}
	}

	if opts.Tools != nil {
		names := filterExcluded(opts.Tools, opts.ExcludeTools)
		allowedToolNames = &names
	} else if opts.NoTools == "all" {
		empty := []string{}
		allowedToolNames = &empty
	}
	return initialActiveToolNames, knownToolNames, allowedToolNames
}

// branchLoadout replays the tools a branch's system messages add and remove, those before a compaction
// included: active is the result, known every tool they mention, so other extension tools are new (pi 1.4.0).
func branchLoadout(branch []sessionstore.SessionEntry) (active, known []string, recorded bool) {
	for _, entry := range branch {
		var message struct {
			Role         string             `json:"role"`
			ToolsAdded   []ai.ToolReference `json:"toolsAdded"`
			ToolsRemoved []ai.ToolReference `json:"toolsRemoved"`
		}
		if entry.Type != "message" || json.Unmarshal(entry.Message, &message) != nil || message.Role != "system" {
			continue
		}
		recorded = true
		for _, tool := range message.ToolsRemoved {
			active = slices.DeleteFunc(active, func(name string) bool { return name == tool.Name })
			known = append(known, tool.Name)
		}
		for _, tool := range message.ToolsAdded {
			if !slices.Contains(active, tool.Name) {
				active = append(active, tool.Name)
			}
			known = append(known, tool.Name)
		}
	}
	return active, known, recorded
}

// withRequestAuth completes the options' request-time auth callbacks. When
// the caller provides a custom StreamFn they handle auth themselves (e.g. faux
// provider). When StreamFn is nil (defaulting to real HTTP streaming), the
// callbacks are built from the ModelRegistry so auth.json credentials,
// models.json overrides, and built-in provider auth work automatically.
func withRequestAuth(opts AgentSessionOptions, modelRegistry *config.ModelRegistry) AgentSessionOptions {
	if opts.GetRequestAuth == nil && opts.GetAPIKey == nil && opts.StreamFn == nil && opts.SessionLoop == nil {
		opts.GetRequestAuth, opts.GetAPIKey = RequestAuthResolvers(modelRegistry, nil)
	}
	if opts.GetModelHeaders == nil && opts.StreamFn == nil {
		opts.GetModelHeaders = modelRegistry.DefaultModelHeadersResolver()
	}
	return opts
}

// RequestAuthResolvers resolve request auth, and the API key in it, through
// registry from credentials (nil for the registry's own).
func RequestAuthResolvers(registry *config.ModelRegistry, credentials aiauth.CredentialStore) (engine.GetRequestAuthFunc, engine.GetAPIKeyFunc) {
	resolve := registry.DefaultRequestAuthResolver(credentials)
	getRequestAuth := func(ctx context.Context, provider ai.ProviderID) (*engine.RequestAuth, error) {
		resolved, err := resolve(ctx, provider)
		if err != nil || resolved == nil {
			return nil, err
		}
		return &engine.RequestAuth{APIKey: resolved.APIKey, Headers: resolved.Headers, Env: resolved.Env, BaseURL: resolved.BaseURL}, nil
	}
	return getRequestAuth, func(ctx context.Context, provider ai.ProviderID) (*string, error) {
		resolved, err := getRequestAuth(ctx, provider)
		if err != nil || resolved == nil {
			return nil, err
		}
		return resolved.APIKey, nil
	}
}

func resourceRuntimeDiagnostics(resources *Resources) []AgentSessionRuntimeDiagnostic {
	if resources == nil || len(resources.Diagnostics) == 0 {
		return nil
	}
	diagnostics := make([]AgentSessionRuntimeDiagnostic, 0, len(resources.Diagnostics))
	for _, diagnostic := range resources.Diagnostics {
		typeName := diagnostic.Type
		if typeName != "info" && typeName != "warning" && typeName != "error" {
			typeName = "warning"
		}
		diagnostics = append(diagnostics, AgentSessionRuntimeDiagnostic{Type: typeName, Message: diagnostic.Message})
	}
	return diagnostics
}

func formatNoModelsAvailableMessage() string {
	providersDoc, modelsDoc := authGuidanceDocPaths()
	return "No models available. Use /login to log into a provider via OAuth or API key. See:\n  " +
		providersDoc + "\n  " + modelsDoc
}

func buildSystemPromptFromResources(res *Resources) string {
	if res == nil || res.SystemPrompt == nil {
		return ""
	}
	return *res.SystemPrompt
}

func buildPromptOptions(cwd string, res *Resources, activeTools []string, builtinToolPrompts map[string]ToolPromptContribution) *SystemPromptOptions {
	if res == nil {
		return nil
	}
	snippets, guidelines := builtInToolPromptDataWithOverrides(activeTools, builtinToolPrompts)
	contextFiles := make([]ContextFile, len(res.ContextFiles))
	copy(contextFiles, res.ContextFiles)
	return &SystemPromptOptions{
		CustomPrompt:       res.SystemPrompt,
		SelectedTools:      activeTools,
		ToolSnippets:       snippets,
		PromptGuidelines:   guidelines,
		AppendSystemPrompt: res.JoinedAppendSystemPrompt(),
		CWD:                cwd,
		ContextFiles:       contextFiles,
		Skills:             res.Skills,
	}
}

// BuildBuiltInTools constructs every built-in tool for cwd from the settings,
// with overrides' options taking precedence.
func BuildBuiltInTools(cwd string, settings *config.SettingsManager, overrides *tools.ToolsOptions) ([]engine.AgentTool, error) {
	shellPath, err := settings.GetShellPath()
	if err != nil {
		return nil, err
	}
	autoResizeImages := settings.GetImageAutoResize()
	var resolved tools.ToolsOptions
	if overrides != nil {
		resolved = *overrides
	}
	var readOptions tools.ReadToolOptions
	if resolved.Read != nil {
		readOptions = *resolved.Read
	}
	if readOptions.AutoResizeImages == nil {
		readOptions.AutoResizeImages = &autoResizeImages
	}
	var bashOptions tools.BashToolOptions
	if resolved.Bash != nil {
		bashOptions = *resolved.Bash
	}
	if bashOptions.ShellPath == "" {
		bashOptions.ShellPath = shellPath
	}
	if bashOptions.CommandPrefix == "" {
		bashOptions.CommandPrefix = settings.GetShellCommandPrefix()
	}
	return []engine.AgentTool{
		tools.NewReadTool(cwd, &readOptions),
		tools.NewBashTool(cwd, &bashOptions),
		tools.NewEditTool(cwd, resolved.Edit),
		tools.NewWriteTool(cwd, resolved.Write),
		tools.NewGrepTool(cwd, resolved.Grep),
		tools.NewFindTool(cwd, resolved.Find),
		tools.NewLsTool(cwd, resolved.Ls),
	}, nil
}

// ResolveInitialTools is the initial built-in tool selection. noTools is
// "all" or "builtin" to start with none. configuredDefaults is the
// `defaultTools` setting: it seeds the built-in selection only, never the
// allowlist, so extension and custom tools stay enabled alongside it.
func ResolveInitialTools(toolsList []string, noTools string, excludeTools []string, configuredDefaults []string) []string {
	switch {
	case toolsList != nil:
		return filterExcluded(toolsList, excludeTools)
	case noTools == "all" || noTools == "builtin":
		return []string{}
	case configuredDefaults != nil:
		return filterExcluded(configuredDefaults, excludeTools)
	}
	return filterExcluded(DefaultActiveToolNames, excludeTools)
}

func filterExcluded(names []string, excluded []string) []string {
	if len(excluded) == 0 {
		return append([]string(nil), names...)
	}
	excludeSet := make(map[string]struct{}, len(excluded))
	for _, name := range excluded {
		excludeSet[name] = struct{}{}
	}
	result := make([]string, 0, len(names))
	for _, name := range names {
		if _, skip := excludeSet[name]; !skip {
			result = append(result, name)
		}
	}
	return result
}

// SubscribeChan returns a buffered channel of session events and a cancel
// function. Events are the same types delivered to [AgentSession.Subscribe]
// callbacks: [engine.AgentEvent] variants and session-level event structs
// ([AgentSettledEvent], [QueueUpdateEvent], etc.).
//
// Delivery is ordered and lossless while the subscription is active. The
// channel is closed promptly when cancel is called; events still queued at
// cancellation are discarded so cancellation never waits for a consumer.
// [SessionRuntime.Dispose] cancels every live subscription, so a caller that
// never cancels leaks nothing past the session it belongs to.
func (runtime *SessionRuntime) SubscribeChan(bufferSize int) (<-chan any, func()) {
	if bufferSize <= 0 {
		bufferSize = 64
	}
	out := make(chan any, bufferSize)
	wake := make(chan struct{}, 1)
	done := make(chan struct{})
	var mu sync.Mutex
	queue := make([]any, 0, bufferSize)
	stopped := false
	unsub := runtime.Subscribe(func(event any) {
		mu.Lock()
		if stopped {
			mu.Unlock()
			return
		}
		queue = append(queue, event)
		mu.Unlock()
		select {
		case wake <- struct{}{}:
		default:
		}
	})
	go func() {
		defer close(out)
		for {
			mu.Lock()
			if len(queue) > 0 {
				event := queue[0]
				queue[0] = nil
				queue = queue[1:]
				mu.Unlock()
				select {
				case out <- event:
				case <-done:
					return
				}
				continue
			}
			isStopped := stopped
			mu.Unlock()
			if isStopped {
				return
			}
			select {
			case <-wake:
			case <-done:
				return
			}
		}
	}()
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			unsub()
			mu.Lock()
			stopped = true
			queue = nil
			mu.Unlock()
			close(done)
			runtime.forgetChanCancel(done)
		})
	}
	runtime.trackChanCancel(done, cancel)
	return out, cancel
}

// PromptSync sends a prompt and blocks until the agent settles. It is a
// convenience wrapper combining Prompt + WaitForIdle.
func (runtime *SessionRuntime) PromptSync(ctx context.Context, text string) error {
	if err := runtime.Prompt(ctx, text); err != nil {
		return err
	}
	return runtime.WaitForIdle(ctx)
}
