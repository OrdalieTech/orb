package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/OrdalieTech/orb"
	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/modes"
	"github.com/OrdalieTech/orb/agent/tools"
	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/accounts"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/internal/filelock"
	"github.com/OrdalieTech/orb/internal/toolenv"
	"github.com/OrdalieTech/orb/platforms/native/sandbox"
	"github.com/OrdalieTech/orb/plugins/antigravity"
	"github.com/OrdalieTech/orb/plugins/claudesessions"
	"github.com/OrdalieTech/orb/plugins/permissions"
	permissionnative "github.com/OrdalieTech/orb/plugins/permissions/native"
)

type runtimeInputs struct {
	Agent            *engine.Agent
	Settings         *config.SettingsManager
	StreamFn         engine.StreamFn
	AvailableModels  func() []ai.Model
	ScopedModels     []agent.ScopedModel
	GetAPIKey        engine.GetAPIKeyFunc
	GetRequestAuth   engine.GetRequestAuthFunc
	Failover         agent.AccountFailover
	GetModelHeaders  engine.GetModelHeadersFunc
	SlashResolver    *agent.SlashResolver
	ModelRegistry    *config.ModelRegistry
	Extensions       *extensions.Registry
	BaseTools        []engine.AgentTool
	ActiveToolNames  []string
	AllowedTools     *[]string
	ExcludedTools    []string
	RebuildBaseTools func() ([]engine.AgentTool, error)
	PromptOptions    agent.SystemPromptOptions
	Clock            func() int64
	Auth             *config.AuthStorage
	Accounts         *accounts.Store
	RuntimeAuth      *runtimeCredentials
	Diagnostics      []modes.StartupDiagnostic
	// ResourceDiagnostics carries skill/prompt resource warnings, shown in
	// interactive mode only; upstream print/RPC modes print none of them.
	ResourceDiagnostics []modes.StartupDiagnostic
	ResourceLoader      agent.ResourceLoader
}

// runtimeCredentials is the Go port of upstream RuntimeCredentials: CLI API
// keys form a non-persistent overlay over auth.json, but otherwise participate
// in credential reads, status enumeration, and logout like stored API keys.
type runtimeCredentials struct {
	store aiauth.CredentialStore

	mu            sync.RWMutex
	overrides     map[string]string
	overrideOrder []string
	pinned        map[string]string
	activeAtPin   map[string]accounts.Choice
	checked       map[string]bool
	// ambient is the email of the login provider's default source holds outside Orb (the user's
	// own Claude Code sign-in), or "": it takes a turn in the rotation as the default account.
	ambient func(ctx context.Context, provider string) string
	// note writes an accountNote in the session; noted is the account last noted, by provider.
	note  func(accountNote)
	noted map[string]string
}

func (credentials *runtimeCredentials) ambientLogin(ctx context.Context, provider string) string {
	if credentials == nil || credentials.ambient == nil {
		return ""
	}
	return credentials.ambient(ctx, provider)
}

func newRuntimeCredentials(store aiauth.CredentialStore) *runtimeCredentials {
	if store == nil {
		store = aiauth.NewMemoryStore(nil)
	}
	return &runtimeCredentials{
		store:       store,
		overrides:   make(map[string]string),
		pinned:      make(map[string]string),
		activeAtPin: make(map[string]accounts.Choice),
		checked:     make(map[string]bool),
	}
}

func (credentials *runtimeCredentials) SetRuntimeAPIKey(providerID, apiKey string) {
	credentials.mu.Lock()
	if _, exists := credentials.overrides[providerID]; !exists {
		credentials.overrideOrder = append(credentials.overrideOrder, providerID)
	}
	credentials.overrides[providerID] = apiKey
	credentials.mu.Unlock()
}

func (credentials *runtimeCredentials) RemoveRuntimeAPIKey(providerID string) {
	credentials.mu.Lock()
	delete(credentials.overrides, providerID)
	credentials.overrideOrder = slices.DeleteFunc(credentials.overrideOrder, func(id string) bool { return id == providerID })
	credentials.mu.Unlock()
}

func (credentials *runtimeCredentials) HasRuntimeAPIKey(providerID string) bool {
	if credentials == nil {
		return false
	}
	credentials.mu.RLock()
	_, exists := credentials.overrides[providerID]
	credentials.mu.RUnlock()
	return exists
}

// pinAccount locks provider onto id for this session, recording the active choice at pin time.
func (credentials *runtimeCredentials) pinAccount(ctx context.Context, accStore *accounts.Store, provider, id string) {
	if credentials == nil || accStore == nil {
		return
	}
	current, _ := accStore.Choice(ctx, provider)
	credentials.mu.Lock()
	if credentials.checked == nil {
		credentials.checked = make(map[string]bool)
	}
	if credentials.pinned == nil {
		credentials.pinned = make(map[string]string)
	}
	if credentials.activeAtPin == nil {
		credentials.activeAtPin = make(map[string]accounts.Choice)
	}
	credentials.checked[provider] = true
	credentials.pinned[provider] = id
	credentials.activeAtPin[provider] = current
	credentials.mu.Unlock()
}

// account is the store's account provider's requests use in this session, or "" when their
// credential is none of its accounts.
func (credentials *runtimeCredentials) account(ctx context.Context, accStore *accounts.Store, provider string) string {
	if credentials.HasRuntimeAPIKey(provider) {
		return ""
	}
	if id, pinned := credentials.pinnedAccount(provider); pinned {
		return id
	}
	id, _ := accStore.ActiveID(ctx, provider)
	if id == "" && credentials.ambientLogin(ctx, provider) != "" {
		return accounts.DefaultID
	}
	return id
}

// accountFailover is how this session's requests leave an account their provider refuses: the
// session is pinned to the next one, which its record names.
func (credentials *runtimeCredentials) accountFailover(accStore *accounts.Store, offered bool) agent.AccountFailover {
	return agent.AccountFailover{
		Store: accStore, Ambient: credentials.ambientLogin, Offered: offered,
		Current: func(ctx context.Context, provider string) string { return credentials.account(ctx, accStore, provider) },
		Select: func(provider, id string) {
			credentials.pinAccount(context.Background(), accStore, provider, id)
			credentials.noteAccount(context.Background(), accStore, provider)
		},
	}
}

// withAccountFailover resolves the session's request auth through failover, asking Claude Code
// whether the directory a Claude account runs with is still signed in.
func withAccountFailover(
	registry *config.ModelRegistry,
	runtimeAuth *runtimeCredentials,
	failover agent.AccountFailover,
	settings *config.SettingsManager,
	env []string,
	base engine.GetRequestAuthFunc,
) engine.GetRequestAuthFunc {
	resolve := failover.Auth(base, registry, func(ctx context.Context, provider ai.ProviderID, auth *engine.RequestAuth) string {
		dir := auth.Headers[claudesessions.AccountDirHeader]
		if provider != claudesessions.Name || dir == nil || *dir == "" {
			return ""
		}
		// A CLI too slow to say leaves the account in use: its next turn finds out.
		if healthy, known := claudesessions.AccountHealthy(ctx, settings, env, *dir); !healthy && known {
			return claudesessions.SignedOutMessage
		}
		return ""
	})
	return func(ctx context.Context, provider ai.ProviderID) (*engine.RequestAuth, error) {
		auth, err := resolve(ctx, provider)
		if err == nil && auth != nil && failover.Store != nil {
			runtimeAuth.noteAccount(ctx, failover.Store, string(provider))
		}
		return auth, err
	}
}

// accountNote is the session entry naming the account a provider's requests use, written each
// time it changes, with the refusal that took the session off the last one.
type accountNote struct {
	Provider string          `json:"provider"`
	Account  string          `json:"account"`
	Name     string          `json:"name,omitempty"`
	Left     string          `json:"left,omitempty"`
	Refusal  *accounts.Pause `json:"refusal,omitempty"`
}

// noteAccount records which of a provider's several accounts the session uses.
func (credentials *runtimeCredentials) noteAccount(ctx context.Context, accStore *accounts.Store, provider string) {
	id := credentials.account(ctx, accStore, provider)
	credentials.mu.Lock()
	note, last := credentials.note, credentials.noted[provider]
	if credentials.noted == nil {
		credentials.noted = map[string]string{}
	}
	credentials.noted[provider] = id
	credentials.mu.Unlock()
	if note == nil || id == "" || id == last {
		return
	}
	rows, err := accStore.Candidates(ctx, provider, credentials.ambientLogin(ctx, provider))
	if err != nil || len(rows) < 2 {
		return
	}
	entry := accountNote{Provider: provider, Account: id, Left: last}
	for _, row := range rows {
		switch row.ID {
		case id:
			entry.Name = row.Name
		case last:
			entry.Refusal = row.Pause
		}
	}
	note(entry)
}

// pinnedAccount is the account the round-robin gave this session for provider.
func (credentials *runtimeCredentials) pinnedAccount(provider string) (string, bool) {
	if credentials == nil {
		return "", false
	}
	credentials.mu.RLock()
	defer credentials.mu.RUnlock()
	id, pinned := credentials.pinned[provider]
	return id, pinned
}

// unpin hands provider back to its selected account for the rest of the session; a session that
// chose an account before its first request keeps that choice instead of taking a rotation turn.
func (credentials *runtimeCredentials) unpin(provider string) {
	if credentials == nil {
		return
	}
	credentials.mu.Lock()
	delete(credentials.pinned, provider)
	delete(credentials.activeAtPin, provider)
	if credentials.checked == nil {
		credentials.checked = make(map[string]bool)
	}
	credentials.checked[provider] = true
	credentials.mu.Unlock()
}

func (credentials *runtimeCredentials) Read(ctx context.Context, providerID string) (*aiauth.Credential, error) {
	bound, err := credentials.ForProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	return bound.Read(ctx, providerID)
}

func (credentials *runtimeCredentials) List(ctx context.Context) ([]aiauth.CredentialInfo, error) {
	entries, err := credentials.store.List(ctx)
	if err != nil {
		return nil, err
	}
	result := append([]aiauth.CredentialInfo(nil), entries...)
	byProvider := make(map[string]int, len(result))
	for index, entry := range result {
		byProvider[entry.ProviderID] = index
	}
	credentials.mu.RLock()
	defer credentials.mu.RUnlock()
	for _, providerID := range credentials.overrideOrder {
		if _, exists := credentials.overrides[providerID]; !exists {
			continue
		}
		entry := aiauth.CredentialInfo{ProviderID: providerID, Type: aiauth.CredentialAPIKey}
		if index, exists := byProvider[providerID]; exists {
			result[index] = entry
		} else {
			byProvider[providerID] = len(result)
			result = append(result, entry)
		}
	}
	return result, nil
}

func (credentials *runtimeCredentials) ForProvider(ctx context.Context, provider string) (aiauth.CredentialStore, error) {
	credentials.mu.RLock()
	key, override := credentials.overrides[provider]
	credentials.mu.RUnlock()
	if override {
		return aiauth.NewMemoryStore(map[string]*aiauth.Credential{provider: aiauth.APIKeyCredential(key)}), nil
	}
	if accStore, ok := credentials.store.(*accounts.Store); ok {
		credentials.mu.RLock()
		_, isPinned := credentials.pinned[provider]
		decided := isPinned || credentials.checked[provider]
		credentials.mu.RUnlock()
		ambient := ""
		if !decided {
			// Asking who is signed in outside Orb can take a CLI start; no lock is held meanwhile.
			ambient = credentials.ambientLogin(ctx, provider)
		}
		credentials.mu.Lock()
		if pinnedID, isPinned := credentials.pinned[provider]; isPinned {
			atPin := credentials.activeAtPin[provider]
			credentials.mu.Unlock()
			// An account chosen since, the active one again included, takes the session to the
			// active account, and so does the removal of its own, here or by the sync group; a
			// failed read keeps the pin.
			current, err := accStore.Choice(ctx, provider)
			stay := err != nil || current == atPin
			if stay && err == nil {
				held, err := accStore.Holds(ctx, provider, pinnedID)
				// A default account the rotation gave from the login held outside Orb.
				stay = err != nil || held || pinnedID == accounts.DefaultID && credentials.ambientLogin(ctx, provider) != ""
			}
			if stay {
				return accStore.View(provider, pinnedID), nil
			}
			credentials.unpin(provider)
			return aiauth.BindCredentialStore(ctx, credentials.store, provider)
		}
		if !credentials.checked[provider] {
			chosen, rotated, err := accStore.NextAccount(ctx, provider, ambient)
			if err == nil {
				if credentials.checked == nil {
					credentials.checked = make(map[string]bool)
				}
				credentials.checked[provider] = true
				if rotated {
					current, _ := accStore.Choice(ctx, provider)
					if credentials.pinned == nil {
						credentials.pinned = make(map[string]string)
					}
					if credentials.activeAtPin == nil {
						credentials.activeAtPin = make(map[string]accounts.Choice)
					}
					credentials.pinned[provider] = chosen.ID
					credentials.activeAtPin[provider] = current
					credentials.mu.Unlock()
					return accStore.View(provider, chosen.ID), nil
				}
			}
		}
		credentials.mu.Unlock()
	}
	return aiauth.BindCredentialStore(ctx, credentials.store, provider)
}

func (credentials *runtimeCredentials) Modify(
	ctx context.Context,
	providerID string,
	modify aiauth.ModifyFunc,
) (*aiauth.Credential, error) {
	bound, err := credentials.ForProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	return bound.Modify(ctx, providerID, modify)
}

func (credentials *runtimeCredentials) Delete(ctx context.Context, providerID string) error {
	credentials.RemoveRuntimeAPIKey(providerID)
	bound, err := credentials.ForProvider(ctx, providerID)
	if err != nil {
		return err
	}
	return bound.Delete(ctx, providerID)
}

func createRuntimeInputs(cwd string, args CLIArgs, priorMessages engine.AgentMessages) (runtimeInputs, error) {
	args = normalizeRuntimeCLIArgs(args)
	agentDir, err := config.GetAgentDir()
	if err != nil {
		return runtimeInputs{}, err
	}
	if args.native == nil {
		if _, err := config.MigrateAuthToAuthJSON(agentDir); err != nil {
			return runtimeInputs{}, err
		}
	}
	authStorage, err := args.native.Auth(agentDir)
	if err != nil {
		return runtimeInputs{}, err
	}
	settings, err := args.native.Settings(cwd, agentDir, config.WithProjectTrusted(false))
	if err != nil {
		return runtimeInputs{}, err
	}
	config.ApplyHTTPProxySettings(settings.GetHTTPProxy())
	var trust projectTrustResolution
	if args.extensionsLoaded && args.resolvedProjectTrust != nil {
		// loadStartupExtensions already resolved trust in this process (firing
		// project_trust once) and its registry's extension host is live; a second
		// pre-trust load would fire the event again and replace that host.
		trust = projectTrustResolution{Trusted: *args.resolvedProjectTrust}
		settings.SetProjectTrusted(trust.Trusted)
	} else {
		resolved, err := resolveStartupProjectTrust(context.Background(), cwd, agentDir, args, settings)
		if err != nil {
			return runtimeInputs{}, err
		}
		trust = resolved
	}
	packageManager := agent.NewPackageManager(agent.PackageManagerOptions{
		CWD: cwd, AgentDir: agentDir, Settings: settings,
	})
	resolvedPaths, err := packageManager.Resolve(nil)
	if err != nil {
		return runtimeInputs{}, err
	}
	diagnostics := make([]modes.StartupDiagnostic, 0)
	diagnostics = append(diagnostics, trust.Diagnostics...)
	for _, diagnostic := range settings.DrainErrors() {
		diagnostics = append(diagnostics, otherDiagnostic(diagnostic.Error()))
	}
	extensionRegistry := args.extensionRegistry
	extensionDiagnostics := args.extensionWarnings
	if !args.extensionsLoaded {
		extensionRegistry, extensionDiagnostics = loadCompiledExtensions(cwd, agentDir, args, settings, resolvedPaths)
	}
	hasExtensions := hasNonControlExtensions(extensionRegistry)
	diagnostics = append(diagnostics, extensionDiagnostics...)
	var resourceLoader agent.ResourceLoader
	var resources agent.Resources
	var resourceDiagnostics []modes.StartupDiagnostic
	var activeTools, baseTools []engine.AgentTool
	var activeNames, initialNames, baseToolNames []string
	var allowedTools *[]string
	var excludedTools []string
	var promptOptions agent.SystemPromptOptions
	var toolSandboxMode sandbox.Mode
	// metadataOnly runs (--help, --list-models) need only extension flag and
	// provider metadata: skill/prompt/theme discovery, tool construction and the
	// system prompt are skipped, and ResourceDiagnostics stays empty.
	if !args.metadataOnly {
		if toolSandboxMode, err = permissions.SandboxMode(settings); err != nil {
			return runtimeInputs{}, err
		}
		skillPaths := args.Skills
		if !args.NoSkills {
			if path := orbSkillFile(agentDir); path != "" {
				skillPaths = append(slices.Clone(args.Skills), path)
			}
		}
		defaultLoader, err := agent.NewDefaultResourceLoader(agent.DefaultResourceLoaderOptions{
			CWD: cwd, AgentDir: agentDir, SettingsManager: settings,
			AdditionalSkillPaths: skillPaths, AdditionalPromptTemplatePaths: args.PromptTemplates, AdditionalThemePaths: args.Themes,
			ExtensionRegistry: extensionRegistry, NoExtensions: args.NoExtensions,
			NoContextFiles: args.NoContextFiles, NoSkills: args.NoSkills, NoPromptTemplates: args.NoPromptTemplates, NoThemes: args.NoThemes,
			SystemPrompt: args.SystemPrompt, AppendSystemPrompt: args.AppendSystemPrompt,
		})
		if err != nil {
			return runtimeInputs{}, err
		}
		if err := defaultLoader.Reload(context.Background(), nil); err != nil {
			return runtimeInputs{}, err
		}
		resourceLoader = defaultLoader
		extensionRegistry = defaultLoader.GetExtensions()
		skills := defaultLoader.GetSkills()
		prompts := defaultLoader.GetPrompts()
		resources = agent.Resources{
			ContextFiles: defaultLoader.GetAgentsFiles().AgentsFiles, SystemPrompt: defaultLoader.GetSystemPrompt(),
			AppendSystemPrompt: defaultLoader.GetAppendSystemPrompt(), Skills: skills.Skills, PromptTemplates: prompts.Prompts,
		}
		resources.Diagnostics = append(resources.Diagnostics, skills.Diagnostics...)
		resources.Diagnostics = append(resources.Diagnostics, prompts.Diagnostics...)
		resourceDiagnostics = make([]modes.StartupDiagnostic, 0, len(resources.Diagnostics))
		for _, diagnostic := range resources.Diagnostics {
			resourceDiagnostics = append(resourceDiagnostics, startupResourceDiagnostic(diagnostic))
		}

		noTools := ""
		if args.NoTools || args.NoBuiltinTools {
			noTools = "builtin"
		}
		// The CLI starts from the built-in default, not the defaultTools setting.
		selection := agent.ResolveInitialTools(args.Tools, noTools, args.ExcludeTools, nil)
		activeTools, err = createBuiltInTools(cwd, selection, settings, toolSandboxMode)
		if err != nil {
			return runtimeInputs{}, err
		}
		activeNames = make([]string, 0, len(activeTools))
		for _, tool := range activeTools {
			activeNames = append(activeNames, tool.Spec().Name)
		}
		baseTools = activeTools
		initialNames = append([]string(nil), activeNames...)
		if hasExtensions {
			baseTools, err = createBuiltInTools(cwd, nil, settings, toolSandboxMode)
			if err != nil {
				return runtimeInputs{}, err
			}
			if args.Tools != nil {
				initialNames = slices.DeleteFunc(slices.Clone(args.Tools), func(name string) bool { return slices.Contains(args.ExcludeTools, name) })
				allowed := append([]string(nil), args.Tools...)
				allowedTools = &allowed
			} else if args.NoTools {
				empty := []string{}
				allowedTools = &empty
			}
			excludedTools = append([]string(nil), args.ExcludeTools...)
		}
		baseToolNames = make([]string, 0, len(baseTools))
		for _, tool := range baseTools {
			baseToolNames = append(baseToolNames, tool.Spec().Name)
		}
		snippets, guidelines := agent.BuiltInToolPromptData(activeNames)
		promptOptions = agent.SystemPromptOptions{
			CustomPrompt:       resources.SystemPrompt,
			SelectedTools:      activeNames,
			ToolSnippets:       snippets,
			PromptGuidelines:   guidelines,
			AppendSystemPrompt: resources.JoinedAppendSystemPrompt(),
			CWD:                cwd,
			ContextFiles:       resources.ContextFiles,
			Skills:             resources.Skills,
		}
	}
	if extensionRegistry == nil {
		extensionRegistry = extensions.NewRegistry(cwd)
	}

	accountStore := args.native.Accounts(agentDir, authStorage)
	runtimeAuth := newRuntimeCredentials(accountStore)
	claudeLoads := !args.NoExtensions || args.namesBuiltin(claudesessions.Name)
	if claudeLoads {
		runtimeAuth.ambient = claudeAmbientLogin(settings)
	}
	registry, err := args.native.Models(agentDir, runtimeAuth, os.Getenv("ORB_OFFLINE") != "")
	if err != nil {
		return runtimeInputs{}, err
	}
	extensionRegistry.BindModelRegistry(registry, func(extensionError extensions.ExtensionError) {
		diagnostics = append(diagnostics, modes.StartupDiagnostic{
			Kind:    modes.StartupDiagnosticExtension,
			Path:    extensionError.ExtensionPath,
			Message: fmt.Sprintf("%s: %s", extensionError.Event, extensionError.Error),
		})
	})
	var model *ai.Model
	var scopedThinking *ai.ModelThinkingLevel
	var scopedModels []agent.ScopedModel
	var modelDiagnostics []string
	if claudeLoads {
		model = claudesessions.Model(args.Provider, args.Model, settings)
	}
	if model == nil && (!args.NoExtensions || args.namesBuiltin(antigravity.Name)) {
		model = antigravity.Model(args.Provider, args.Model, settings)
	}
	if model == nil && args.Provider != nil && *args.Provider == claudesessions.Name {
		return runtimeInputs{}, errors.New("claude sessions are disabled; run `orb plugins enable claude-sessions` (and drop --no-extensions)")
	}
	if model == nil && args.Provider != nil && *args.Provider == antigravity.Name {
		return runtimeInputs{}, errors.New("antigravity is disabled; run `orb plugins enable antigravity` (and drop --no-extensions)")
	}
	if model == nil {
		model, scopedThinking, scopedModels, modelDiagnostics, err = resolveRuntimeModel(args, settings, registry)
	}
	if err != nil {
		return runtimeInputs{}, err
	}
	for _, message := range modelDiagnostics {
		diagnostics = append(diagnostics, otherDiagnostic(message))
	}
	var thinking ai.ModelThinkingLevel
	// Upstream order: a new session takes the per-model level before the global default.
	if model != nil && len(priorMessages) == 0 {
		thinking = settings.GetModelThinkingLevel(string(model.Provider), model.ID)
	}
	if thinking == "" {
		thinking = settings.GetDefaultThinkingLevel()
	}
	if thinking == "" {
		thinking = ai.ModelThinkingMedium
	}
	if args.Thinking != nil {
		thinking = ai.ModelThinkingLevel(*args.Thinking)
	} else if scopedThinking != nil {
		thinking = *scopedThinking
	}
	if model == nil {
		thinking = ai.ModelThinkingOff
	} else {
		thinking = ai.ClampThinkingLevel(model, thinking)
	}
	transport := settings.GetTransport()
	providerRetry := settings.GetProviderRetrySettings()
	maxRetryDelay := providerRetry.MaxRetryDelayMS
	state := engine.AgentState{
		Model:         model,
		ThinkingLevel: thinking,
		Tools:         []engine.AgentTool{},
		Messages:      priorMessages,
	}
	var cliAPIKeyProvider *ai.ProviderID
	if args.APIKey != nil && *args.APIKey != "" && model != nil {
		provider := model.Provider
		cliAPIKeyProvider = &provider
		runtimeAuth.SetRuntimeAPIKey(string(provider), *args.APIKey)
	}
	baseResolveRequestAuth, _ := agent.RequestAuthResolvers(registry, runtimeAuth)
	failover := runtimeAuth.accountFailover(accountStore, args.accounts.asks() && settings.GetPlugins()["provider-usage"])
	resolveRequestAuth := withAccountFailover(registry, runtimeAuth, failover, settings, os.Environ(), baseResolveRequestAuth)
	resolveAPIKey := func(ctx context.Context, provider ai.ProviderID) (*string, error) {
		resolved, err := resolveRequestAuth(ctx, provider)
		if err != nil || resolved == nil {
			return nil, err
		}
		return resolved.APIKey, nil
	}
	resolveModelHeaders := registry.DefaultModelHeadersResolver()
	availableModels := func() []ai.Model {
		result, _ := registry.AvailableWithError(nil)
		if cliAPIKeyProvider != nil && runtimeAuth.HasRuntimeAPIKey(string(*cliAPIKeyProvider)) {
			for _, candidate := range registry.Models() {
				if candidate.Provider != *cliAPIKeyProvider || slices.ContainsFunc(result, func(model ai.Model) bool {
					return model.Provider == candidate.Provider && model.ID == candidate.ID
				}) {
					continue
				}
				result = append(result, candidate)
			}
		}
		return result
	}
	streamFn := failover.Stream(registry.StreamSimple, registry)
	created := engine.NewAgent(
		streamFn, engine.WithInitialState(state),
		engine.WithConvertToLLM(agent.ConvertToLLMWithBlockImages(settings.GetBlockImages)),
		engine.WithSteeringMode(engine.QueueMode(settings.GetSteeringMode())),
		engine.WithFollowUpMode(engine.QueueMode(settings.GetFollowUpMode())),
		engine.WithSimpleStreamOptions(ai.SimpleStreamOptions{
			StreamOptions: ai.StreamOptions{
				Transport: &transport, TimeoutMS: providerRetry.TimeoutMS, MaxRetries: providerRetry.MaxRetries,
				MaxRetryDelayMS: &maxRetryDelay,
			},
			ThinkingBudgets: settings.GetThinkingBudgets(),
		}),
		engine.WithAPIKeyResolver(resolveAPIKey),
		engine.WithRequestAuthResolver(resolveRequestAuth),
		engine.WithModelHeadersResolver(resolveModelHeaders),
	)
	return runtimeInputs{
		Agent: created, Settings: settings, StreamFn: streamFn, AvailableModels: availableModels, ScopedModels: scopedModels, GetAPIKey: resolveAPIKey,
		GetRequestAuth:  resolveRequestAuth,
		Failover:        failover,
		GetModelHeaders: resolveModelHeaders,
		SlashResolver:   &agent.SlashResolver{Skills: resources.Skills, PromptTemplates: resources.PromptTemplates},
		ModelRegistry:   registry,
		Extensions:      extensionRegistry, BaseTools: baseTools, ActiveToolNames: initialNames,
		AllowedTools: allowedTools, ExcludedTools: excludedTools, PromptOptions: promptOptions,
		RebuildBaseTools: func() ([]engine.AgentTool, error) {
			// Re-resolve the sandbox mode so a /plugins reload takes effect
			// without a restart.
			rebuildSandboxMode, err := permissions.SandboxMode(settings)
			if err != nil {
				return nil, err
			}
			return createBuiltInTools(cwd, baseToolNames, settings, rebuildSandboxMode)
		},
		Auth:                authStorage,
		Accounts:            accountStore,
		RuntimeAuth:         runtimeAuth,
		Diagnostics:         diagnostics,
		ResourceDiagnostics: resourceDiagnostics,
		ResourceLoader:      resourceLoader,
	}, nil
}

// claudeAmbientLogin is the email of the user's own Claude Code login while Claude sessions are
// on: the login Claude's default account stands for in the rotation.
func claudeAmbientLogin(settings *config.SettingsManager) func(context.Context, string) string {
	return func(ctx context.Context, provider string) string {
		if provider != claudesessions.Name || settings == nil || !settings.GetPlugins()[claudesessions.Name] {
			return ""
		}
		_, email, _ := claudesessions.AmbientAccount(ctx, settings, os.Environ())
		return email
	}
}

// startupResourceDiagnostic keeps the structure a resource diagnostic is born
// with; prompt collisions display under their slash-command spelling.
func startupResourceDiagnostic(diagnostic agent.ResourceDiagnostic) modes.StartupDiagnostic {
	if diagnostic.Type == "collision" && diagnostic.Collision != nil {
		name := diagnostic.Collision.Name
		if diagnostic.Collision.ResourceType == "prompt" {
			name = "/" + name
		}
		return modes.StartupDiagnostic{Kind: modes.StartupDiagnosticCollision, Path: diagnostic.Path, Message: fmt.Sprintf("%q", name)}
	}
	return modes.StartupDiagnostic{Kind: modes.StartupDiagnosticOther, Path: diagnostic.Path, Message: diagnostic.Message}
}

// orbSkillFile writes the skill `orb skill` prints where Orb's own skill loader
// and read tool find it and other agents' skill directories link to it, and
// returns its path, or "" when the agent directory is not writable.
func orbSkillFile(agentDir string) string {
	path := filepath.Join(agentDir, "host", "skills", "orb", "SKILL.md")
	if current, err := os.ReadFile(path); err == nil && string(current) == orb.Skill {
		return path
	}
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil || filelock.WriteFile(path, []byte(orb.Skill), 0o600) != nil {
		return ""
	}
	return path
}

func hasNonControlExtensions(registry *extensions.Registry) bool {
	if registry == nil {
		return false
	}
	for _, extension := range registry.Extensions() {
		if extension.Path != "builtin:plugin-control" && extension.Path != "builtin:mitosis" {
			return true
		}
	}
	return false
}

func resolveRuntimeModel(
	args CLIArgs,
	settings *config.SettingsManager,
	registry *config.ModelRegistry,
) (*ai.Model, *ai.ModelThinkingLevel, []agent.ScopedModel, []string, error) {
	all := registry.Models()
	available, err := registry.AvailableWithError(nil)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	diagnostics := make([]string, 0)
	patterns := args.Models
	if patterns == nil {
		patterns = settings.GetEnabledModels()
	}
	var scoped []agent.ScopedModel
	if len(patterns) > 0 {
		var warnings []agent.ModelDiagnostic
		scoped, warnings = agent.ResolveModelScope(patterns, available)
		for _, warning := range warnings {
			diagnostics = append(diagnostics, warning.Message)
		}
	}
	if args.Model == nil && len(scoped) > 0 && !args.RestoredModel {
		selected := 0
		defaultProvider, defaultID := settings.GetDefaultProvider(), settings.GetDefaultModel()
		if defaultProvider != "" && defaultID != "" {
			if index := slices.IndexFunc(scoped, func(candidate agent.ScopedModel) bool {
				return string(candidate.Model.Provider) == defaultProvider && candidate.Model.ID == defaultID
			}); index >= 0 {
				selected = index
			}
		}
		model := scoped[selected].Model
		return &model, scoped[selected].ThinkingLevel, scoped, diagnostics, nil
	}
	provider, pattern := "", ""
	restoreWarning := ""
	if args.Model != nil {
		pattern = *args.Model
		if args.Provider != nil {
			provider = *args.Provider
		}
		if args.RestoredModel {
			restored, found := registry.Find(provider, pattern)
			if found && registry.HasConfiguredAuth(string(restored.Provider), nil) {
				return &restored, nil, scoped, diagnostics, nil
			}
			restoreWarning = fmt.Sprintf("Could not restore model %s/%s", provider, pattern)
		} else {
			var cliThinking *ai.ModelThinkingLevel
			if args.Thinking != nil {
				level := ai.ModelThinkingLevel(*args.Thinking)
				cliThinking = &level
			}
			resolved := agent.ResolveCLIModel(provider, pattern, cliThinking, all, func(provider string) bool {
				// --api-key goes to whichever provider is picked, so stored credentials do not pick it.
				return args.APIKey == nil && registry.HasConfiguredAuth(provider, nil)
			})
			if resolved.Error != "" {
				return nil, nil, scoped, diagnostics, fmt.Errorf("%s", resolved.Error)
			}
			if resolved.Warning != "" {
				diagnostics = append(diagnostics, resolved.Warning)
			}
			return resolved.Model, resolved.ThinkingLevel, scoped, diagnostics, nil
		}
	}
	defaultProvider, defaultID := settings.GetDefaultProvider(), settings.GetDefaultModel()
	if defaultProvider != "" && defaultID != "" && registry.HasConfiguredAuth(defaultProvider, nil) {
		if model, found := registry.Find(defaultProvider, defaultID); found {
			if restoreWarning != "" {
				diagnostics = append(diagnostics, fmt.Sprintf("%s. Using %s/%s", restoreWarning, model.Provider, model.ID))
			}
			return &model, nil, scoped, diagnostics, nil
		}
	}
	model := agent.PreferredAvailableModel(available)
	if model == nil {
		if args.allowNoModel || args.useUnknownModel {
			if args.allowNoModel {
				diagnostics = append(diagnostics, strings.TrimSuffix(formatModelList(nil, ""), "\n"))
			} else if args.useUnknownModel {
				diagnostics = append(diagnostics, agent.FormatNoModelsAvailableMessage())
			}
			return nil, nil, scoped, diagnostics, nil
		}
		return nil, nil, scoped, diagnostics, fmt.Errorf("no model available; configure provider auth or use --model")
	}
	if restoreWarning != "" {
		diagnostics = append(diagnostics, fmt.Sprintf("%s. Using %s/%s", restoreWarning, model.Provider, model.ID))
	}
	return model, nil, scoped, diagnostics, nil
}

func normalizeRuntimeCLIArgs(args CLIArgs) CLIArgs {
	if args.Provider != nil && *args.Provider == "" {
		args.Provider = nil
	}
	if args.Model != nil && *args.Model == "" {
		args.Model = nil
	}
	return args
}

// platformToolOptions is set only by embedded app shells (iOS) to route built-in tools
// through existing core tool-operation seams (e.g. FileSystemToolsOptions + iSH BashOperations).
var platformToolOptions func(cwd string, opts *tools.ToolsOptions) *tools.ToolsOptions

// createBuiltInTools builds the named built-in tools (all of them for nil
// names), confined by the sandbox mode.
func createBuiltInTools(cwd string, names []string, settings *config.SettingsManager, sandboxMode sandbox.Mode) ([]engine.AgentTool, error) {
	shellPath, err := settings.GetShellPath()
	if err != nil {
		return nil, err
	}
	opts := permissionnative.ToolOptions(sandboxMode, cwd, shellPath)
	if platformToolOptions != nil {
		opts = platformToolOptions(cwd, opts)
	}
	all, err := agent.BuildBuiltInTools(cwd, settings, opts)
	if err != nil || names == nil {
		return all, err
	}
	result := make([]engine.AgentTool, 0, len(names))
	for _, name := range names {
		if index := slices.IndexFunc(all, func(tool engine.AgentTool) bool { return tool.Spec().Name == name }); index >= 0 {
			result = append(result, all[index])
		}
	}
	return result, nil
}

// newSessionRuntime lets an enabled native session executor take over a runtime
// before anything observes it.
func newSessionRuntime(cfg agent.SessionRuntimeConfig) (*agent.SessionRuntime, error) {
	agentDir, err := config.GetAgentDir()
	if err != nil {
		return nil, err
	}
	bindClaude, err := claudesessions.Configure(&cfg, agentDir, claudeEnv())
	if err != nil {
		return nil, err
	}
	bindAgy, err := antigravity.Configure(&cfg, agentDir, toolenv.Environ())
	if err != nil {
		return nil, err
	}
	created, err := agent.NewSessionRuntime(cfg)
	if err == nil {
		bindClaude(created)
		bindAgy(created)
	}
	return created, err
}

// claudeEnv is the environment Claude Code runs a session with. Its native tools
// stand in for Orb's, so it is theirs, the ORB_TOOL_ENV allowlist included,
// plus the Claude login Orb was started with.
func claudeEnv() []string {
	env := toolenv.Environ()
	if dir, ok := os.LookupEnv("CLAUDE_CONFIG_DIR"); ok {
		env = toolenv.Set(env, "CLAUDE_CONFIG_DIR", dir)
	}
	return env
}
