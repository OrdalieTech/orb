package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	sessionstore "github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/agent/session/exporthtml"
	"github.com/OrdalieTech/orb/ai"
	aimodels "github.com/OrdalieTech/orb/ai/models"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/internal/jsonwire"
	"github.com/OrdalieTech/orb/internal/jstrim"
)

type ModelCycleResult struct {
	Model         ai.Model              `json:"model"`
	ThinkingLevel ai.ModelThinkingLevel `json:"thinkingLevel"`
	IsScoped      bool                  `json:"isScoped"`
}

type SessionTokenTotals struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheRead  int64 `json:"cacheRead"`
	CacheWrite int64 `json:"cacheWrite"`
	Total      int64 `json:"total"`
}

type SessionStats struct {
	SessionFile       string                `json:"sessionFile,omitempty"`
	SessionID         string                `json:"sessionId"`
	UserMessages      int                   `json:"userMessages"`
	AssistantMessages int                   `json:"assistantMessages"`
	ToolCalls         int                   `json:"toolCalls"`
	ToolResults       int                   `json:"toolResults"`
	TotalMessages     int                   `json:"totalMessages"`
	Tokens            SessionTokenTotals    `json:"tokens"`
	Cost              float64               `json:"cost"`
	ContextUsage      *harness.ContextUsage `json:"contextUsage,omitempty"`
}

type FooterSnapshot struct {
	Display               engine.AgentDisplayState
	Tokens                SessionTokenTotals
	Cost                  float64
	ContextUsage          *harness.ContextUsage
	LatestCacheHitRate    float64
	HasLatestCacheHitRate bool
	AutoCompactEnabled    bool
}

type UsageCostBreakdownEntry struct {
	Key    string  `json:"key"`
	Cost   float64 `json:"cost"`
	Tokens int64   `json:"tokens"`
}

func addSessionUsage(tokens *SessionTokenTotals, cost *float64, usage *ai.Usage) {
	if usage == nil {
		return
	}
	tokens.Input += usage.Input
	tokens.Output += usage.Output
	tokens.CacheRead += usage.CacheRead
	tokens.CacheWrite += usage.CacheWrite
	*cost += usage.Cost.Total
}

// GetUsageCostBreakdown groups model-attributed usage and auxiliary tool/summary usage.
func GetUsageCostBreakdown(entries []sessionstore.SessionEntry) []UsageCostBreakdownEntry {
	result := make([]UsageCostBreakdownEntry, 0)
	byKey := make(map[string]int)
	for _, entry := range entries {
		key := ""
		var usage *ai.Usage
		if entry.Type == "usage" {
			key, usage = entry.Provider+"/"+entry.Model, entry.Usage
		} else if entry.Type == "compaction" || entry.Type == "branch_summary" {
			key, usage = "Tools/summaries", entry.Usage
		} else if entry.Type == "message" {
			message, err := ai.UnmarshalMessage(entry.Message)
			if err != nil {
				continue
			}
			switch typed := message.(type) {
			case *ai.AssistantMessage:
				model := typed.Model
				if typed.ResponseModel != nil {
					model = *typed.ResponseModel
				}
				key, usage = string(typed.Provider)+"/"+model, &typed.Usage
			case *ai.ToolResultMessage:
				key, usage = "Tools/summaries", typed.Usage
			}
		}
		if key == "" || usage == nil {
			continue
		}
		index, ok := byKey[key]
		if !ok {
			index = len(result)
			byKey[key] = index
			result = append(result, UsageCostBreakdownEntry{Key: key})
		}
		result[index].Cost += usage.Cost.Total
		result[index].Tokens += usage.Input + usage.Output + usage.CacheRead + usage.CacheWrite
	}
	result = slices.DeleteFunc(result, func(entry UsageCostBreakdownEntry) bool { return entry.Cost == 0 && entry.Tokens == 0 })
	sort.SliceStable(result, func(left, right int) bool { return result[left].Cost > result[right].Cost })
	return result
}

func (runtime *SessionRuntime) Manager() *sessionstore.SessionManager {
	if runtime == nil {
		return nil
	}
	return runtime.manager
}

func (runtime *SessionRuntime) PromptPreflight(ctx context.Context) error {
	if runtime == nil {
		return errors.New("agent: nil session runtime")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, finish, err := runtime.reserveControl(ctx)
	if err != nil {
		return err
	}
	defer finish()
	finishPreflight, err := runtime.beginPromptPreflight()
	if err != nil {
		return err
	}
	defer finishPreflight()
	if runtime.agent.UsesSessionLoop() {
		return nil
	}
	model := runtime.agent.Model()
	if model == nil || (IsUnknownModel(model) && runtime.getRequestAuth == nil && runtime.getAPIKey == nil) {
		return noModelSelectedError()
	}
	hasAuth, err := runtime.hasProviderAuth(ctx, model.Provider)
	if err != nil {
		return err
	}
	if !hasAuth {
		return errors.New(formatNoAPIKeyFoundMessage(model.Provider))
	}
	runtime.compactBeforeRun(ctx)
	return nil
}

// compactBeforeRun compacts first when the last answer left the context full; the run's opening message
// follows, so the agent is not continued here.
func (runtime *SessionRuntime) compactBeforeRun(ctx context.Context) {
	if runtime.agent.UsesSessionLoop() {
		return // the executor owns the history
	}
	messages := runtime.agent.Messages()
	for index := len(messages) - 1; index >= 0; index-- {
		if assistant := asAssistant(messages[index]); assistant != nil {
			_, _ = runtime.checkCompaction(ctx, assistant, false)
			return
		}
	}
}

// providerAuth resolves the request auth the runtime would send for provider;
// resolvable is false when the runtime has no auth source at all.
func (runtime *SessionRuntime) providerAuth(ctx context.Context, provider ai.ProviderID) (auth *engine.RequestAuth, resolvable bool, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if runtime.getRequestAuth != nil {
		auth, err = runtime.getRequestAuth(ctx, provider)
		return auth, true, err
	}
	if runtime.getAPIKey != nil {
		key, err := runtime.getAPIKey(ctx, provider)
		if key == nil || *key == "" {
			return nil, true, err
		}
		return &engine.RequestAuth{APIKey: key}, true, err
	}
	return nil, false, nil
}

func (runtime *SessionRuntime) hasProviderAuth(ctx context.Context, provider ai.ProviderID) (bool, error) {
	auth, resolvable, err := runtime.providerAuth(ctx, provider)
	return auth != nil || !resolvable, err
}

// ProviderAPIKey resolves the API key the runtime would send for provider, for
// the TUI's Anthropic subscription-auth warning (upstream
// modelRuntime.getAuth(...)?.auth.apiKey).
func (runtime *SessionRuntime) ProviderAPIKey(ctx context.Context, provider ai.ProviderID) (string, error) {
	if runtime == nil {
		return "", nil
	}
	auth, _, err := runtime.providerAuth(ctx, provider)
	if err != nil || auth == nil || auth.APIKey == nil {
		return "", err
	}
	return *auth.APIKey, nil
}

// WarnAnthropicExtraUsage reads the warnings.anthropicExtraUsage settings gate
// for the Anthropic subscription-auth warning (default true).
func (runtime *SessionRuntime) WarnAnthropicExtraUsage() bool {
	if runtime == nil || runtime.settings == nil {
		return true
	}
	return runtime.settings.GetWarningAnthropicExtraUsage()
}

func (runtime *SessionRuntime) AvailableModels() []ai.Model {
	if runtime == nil || runtime.availableModels == nil {
		return []ai.Model{}
	}
	models := runtime.availableModels()
	return append(make([]ai.Model, 0, len(models)), models...)
}

// ModelChoices are the available models as pickers list them: current ones first, best first.
func (runtime *SessionRuntime) ModelChoices() []aimodels.Choice {
	models := runtime.AvailableModels()
	if registry, ok := runtime.modelRegistry.(interface {
		Shelve([]ai.Model) []aimodels.Choice
	}); ok {
		return registry.Shelve(models)
	}
	return aimodels.NewIndex(models).Shelve(models)
}

// ModelRevision returns the underlying model registry's revision so followers notice catalog refreshes.
func (runtime *SessionRuntime) ModelRevision() uint64 {
	if runtime == nil {
		return 0
	}
	if rev, ok := runtime.modelRegistry.(interface{ Revision() uint64 }); ok {
		return rev.Revision()
	}
	return 0
}

func (runtime *SessionRuntime) IsCompacting() bool {
	if runtime == nil {
		return false
	}
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	return runtime.compactionCancel != nil || runtime.branchCancel != nil
}

func (runtime *SessionRuntime) PendingMessageCount() int {
	if runtime == nil {
		return 0
	}
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	return len(runtime.steering) + len(runtime.followUps)
}

func (runtime *SessionRuntime) DequeueMessages() []string {
	if runtime == nil {
		return nil
	}
	runtime.mu.Lock()
	messages := append([]string(nil), runtime.steering...)
	messages = append(messages, runtime.followUps...)
	runtime.steering, runtime.followUps = nil, nil
	clear(runtime.queuedTexts)
	runtime.mu.Unlock()
	runtime.agent.ClearSteeringQueue()
	runtime.agent.ClearFollowUpQueue()
	runtime.emitQueueUpdate()
	return messages
}

// PendingMessages returns the queued steering and follow-up texts in queue
// order as copied slices — the pull-based counterpart of QueueUpdateEvent, so
// the TUI can render queue contents without racing delivery removal.
func (runtime *SessionRuntime) PendingMessages() QueueUpdateEvent {
	if runtime == nil {
		return QueueUpdateEvent{Steering: []string{}, FollowUp: []string{}}
	}
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	return QueueUpdateEvent{
		Steering: append([]string{}, runtime.steering...),
		FollowUp: append([]string{}, runtime.followUps...),
	}
}

// InteractiveSettings is an immutable snapshot of the documented UI settings
// interactive mode reads (upstream docs/settings.md UI keys); the mutable
// SettingsManager itself is never exposed.
type InteractiveSettings struct {
	QuietStartup           string
	DoubleEscapeAction     string
	ClearOnShrink          bool
	HideThinkingBlock      bool
	ShowCacheMissNotices   bool
	ShowImages             bool
	ImageWidthCells        int
	ShowHardwareCursor     bool
	EditorPaddingX         int
	AutocompleteMaxVisible int
	SteeringMode           engine.QueueMode
	FollowUpMode           engine.QueueMode
}

func (runtime *SessionRuntime) InteractiveSettings() InteractiveSettings {
	if runtime == nil {
		return InteractiveSettings{}
	}
	return InteractiveSettings{
		QuietStartup:           runtime.settings.GetQuietStartup(),
		DoubleEscapeAction:     runtime.settings.GetDoubleEscapeAction(),
		ClearOnShrink:          runtime.settings.GetClearOnShrink(),
		HideThinkingBlock:      runtime.settings.GetHideThinkingBlock(),
		ShowCacheMissNotices:   runtime.settings.GetShowCacheMissNotices(),
		ShowImages:             runtime.settings.GetShowImages(),
		ImageWidthCells:        runtime.settings.GetImageWidthCells(),
		ShowHardwareCursor:     runtime.settings.GetShowHardwareCursor(),
		EditorPaddingX:         runtime.settings.GetEditorPaddingX(),
		AutocompleteMaxVisible: runtime.settings.GetAutocompleteMaxVisible(),
		SteeringMode:           engine.QueueMode(runtime.settings.GetSteeringMode()),
		FollowUpMode:           engine.QueueMode(runtime.settings.GetFollowUpMode()),
	}
}

// InteractiveModeSettings is the immutable startup/runtime configuration the
// TUI consumes in addition to the frequently read InteractiveSettings values.
type InteractiveModeSettings struct {
	InteractiveSettings
	AgentDir             string
	ProjectTrusted       bool
	GlobalThemePaths     []string
	ProjectThemePaths    []string
	ThemeSetting         string
	ImageAutoResize      bool
	BlockImages          bool
	EnableSkillCommands  bool
	Transport            ai.Transport
	HTTPIdleTimeoutMS    int64
	OutputPad            int
	ExternalEditor       string
	TreeFilterMode       string
	DefaultProjectTrust  string
	ShowTerminalProgress bool
	MermaidRenderingMode string
	// DefaultProvider and DefaultModel name the model new sessions start on, when set.
	DefaultProvider, DefaultModel string
}

func (runtime *SessionRuntime) InteractiveModeSettings() InteractiveModeSettings {
	if runtime == nil {
		return InteractiveModeSettings{}
	}
	httpIdleTimeout, err := runtime.settings.GetHTTPIdleTimeoutMS()
	if err != nil {
		httpIdleTimeout = 300000
	}
	return InteractiveModeSettings{
		InteractiveSettings:  runtime.InteractiveSettings(),
		AgentDir:             runtime.settings.AgentDir(),
		ProjectTrusted:       runtime.settings.IsProjectTrusted(),
		GlobalThemePaths:     append([]string(nil), runtime.settings.GetGlobalThemePaths()...),
		ProjectThemePaths:    append([]string(nil), runtime.settings.GetProjectThemePaths()...),
		ThemeSetting:         runtime.settings.GetThemeSetting(),
		ImageAutoResize:      runtime.settings.GetImageAutoResize(),
		BlockImages:          runtime.settings.GetBlockImages(),
		EnableSkillCommands:  runtime.settings.GetEnableSkillCommands(),
		Transport:            runtime.settings.GetTransport(),
		HTTPIdleTimeoutMS:    httpIdleTimeout,
		OutputPad:            runtime.settings.GetOutputPad(),
		ExternalEditor:       runtime.settings.GetExternalEditor(),
		TreeFilterMode:       runtime.settings.GetTreeFilterMode(),
		DefaultProjectTrust:  runtime.settings.GetDefaultProjectTrust(),
		ShowTerminalProgress: runtime.settings.GetShowTerminalProgress(),
		MermaidRenderingMode: runtime.settings.GetMermaidRenderingMode(),
		DefaultProvider:      runtime.settings.GetDefaultProvider(),
		DefaultModel:         runtime.settings.GetDefaultModel(),
	}
}

func (runtime *SessionRuntime) SetTheme(name string) error {
	if runtime == nil {
		return errors.New("agent: nil session runtime")
	}
	runtime.settings.SetTheme(name)
	return nil
}

func (runtime *SessionRuntime) SetHideThinkingBlock(hidden bool) {
	if runtime != nil {
		runtime.settings.SetHideThinkingBlock(hidden)
	}
}

// MermaidRenderingMode returns the settings-manager mermaid rendering mode
// ("off" | "final" | "streaming").
func (runtime *SessionRuntime) MermaidRenderingMode() string {
	if runtime == nil {
		return "streaming"
	}
	return runtime.settings.GetMermaidRenderingMode()
}

func (runtime *SessionRuntime) SetMermaidRenderingMode(mode string) {
	if runtime != nil {
		runtime.settings.SetMermaidRenderingMode(mode)
	}
}

func (runtime *SessionRuntime) SetShowCacheMissNotices(show bool) {
	if runtime != nil {
		runtime.settings.SetShowCacheMissNotices(show)
	}
}

func (runtime *SessionRuntime) SetShowImages(show bool) {
	if runtime != nil {
		runtime.settings.SetShowImages(show)
	}
}

func (runtime *SessionRuntime) SetImageWidthCells(width int) {
	if runtime != nil {
		runtime.settings.SetImageWidthCells(width)
	}
}

func (runtime *SessionRuntime) SetImageAutoResize(enabled bool) {
	if runtime != nil {
		runtime.settings.SetImageAutoResize(enabled)
	}
}

func (runtime *SessionRuntime) SetBlockImages(blocked bool) {
	if runtime != nil {
		runtime.settings.SetBlockImages(blocked)
	}
}

func (runtime *SessionRuntime) SetEnableSkillCommands(enabled bool) {
	if runtime != nil {
		runtime.settings.SetEnableSkillCommands(enabled)
	}
}

func (runtime *SessionRuntime) SetTransport(transport ai.Transport) {
	if runtime != nil {
		runtime.settings.SetTransport(transport)
		runtime.agent.SetTransport(transport)
	}
}

func (runtime *SessionRuntime) SetHTTPIdleTimeoutMS(timeoutMS int64) {
	if runtime != nil {
		runtime.settings.SetHTTPIdleTimeoutMS(timeoutMS)
	}
}

func (runtime *SessionRuntime) SetQuietStartup(quiet string) {
	if runtime != nil {
		runtime.settings.SetQuietStartup(quiet)
	}
}

func (runtime *SessionRuntime) SetDefaultProjectTrust(value string) {
	if runtime != nil {
		runtime.settings.SetDefaultProjectTrust(value)
	}
}

func (runtime *SessionRuntime) SetDoubleEscapeAction(action string) {
	if runtime != nil {
		runtime.settings.SetDoubleEscapeAction(action)
	}
}

func (runtime *SessionRuntime) SetTreeFilterMode(value string) {
	if runtime != nil {
		runtime.settings.SetTreeFilterMode(value)
	}
}

func (runtime *SessionRuntime) SetShowHardwareCursor(enabled bool) {
	if runtime != nil {
		runtime.settings.SetShowHardwareCursor(enabled)
	}
}

func (runtime *SessionRuntime) SetEditorPaddingX(padding int) {
	if runtime != nil {
		runtime.settings.SetEditorPaddingX(padding)
	}
}

func (runtime *SessionRuntime) SetOutputPad(padding int) {
	if runtime != nil {
		runtime.settings.SetOutputPad(padding)
	}
}

func (runtime *SessionRuntime) SetAutocompleteMaxVisible(visible int) {
	if runtime != nil {
		runtime.settings.SetAutocompleteMaxVisible(visible)
	}
}

func (runtime *SessionRuntime) SetClearOnShrink(enabled bool) {
	if runtime != nil {
		runtime.settings.SetClearOnShrink(enabled)
	}
}

func (runtime *SessionRuntime) SetShowTerminalProgress(enabled bool) {
	if runtime != nil {
		runtime.settings.SetShowTerminalProgress(enabled)
	}
}

func (runtime *SessionRuntime) SetEnabledModels(models []string) {
	if runtime != nil {
		runtime.settings.SetEnabledModels(append([]string(nil), models...))
	}
}

// EnabledModels returns the persisted model-scope patterns (upstream
// settingsManager.getEnabledModels), which /models resolves with diagnostics
// so configured-but-unavailable ids stay editable.
func (runtime *SessionRuntime) EnabledModels() []string {
	if runtime == nil {
		return nil
	}
	return runtime.settings.GetEnabledModels()
}

// RefreshModels re-reads models.json and rebuilds the provider snapshots.
func (runtime *SessionRuntime) RefreshModels() error {
	if runtime == nil || runtime.modelRegistry == nil {
		return nil
	}
	return runtime.modelRegistry.Reload()
}

func (runtime *SessionRuntime) SteeringMode() engine.QueueMode {
	if runtime == nil {
		return engine.QueueOneAtATime
	}
	return runtime.agent.SteeringMode()
}

func (runtime *SessionRuntime) FollowUpMode() engine.QueueMode {
	if runtime == nil {
		return engine.QueueOneAtATime
	}
	return runtime.agent.FollowUpMode()
}

func (runtime *SessionRuntime) SetSteeringMode(mode engine.QueueMode) {
	runtime.agent.SetSteeringMode(mode)
	runtime.settings.SetSteeringMode(string(mode))
}

func (runtime *SessionRuntime) SetFollowUpMode(mode engine.QueueMode) {
	runtime.agent.SetFollowUpMode(mode)
	runtime.settings.SetFollowUpMode(string(mode))
}

func (runtime *SessionRuntime) SetModel(ctx context.Context, model ai.Model) error {
	return runtime.setModel(ctx, model, nil, true, extensions.ModelSelectSet)
}

// SetModelAndThinking applies a model and its effort within one control transition.
func (runtime *SessionRuntime) SetModelAndThinking(ctx context.Context, model ai.Model, thinking *ai.ModelThinkingLevel) error {
	return runtime.setModel(ctx, model, thinking, true, extensions.ModelSelectSet)
}

type ModelMutationOptions struct{ Persist bool }

func (runtime *SessionRuntime) SetModelWithOptions(ctx context.Context, model ai.Model, options ModelMutationOptions) error {
	if err := runtime.SetModel(ctx, model); err != nil {
		return err
	}
	if options.Persist {
		runtime.settings.SetDefaultModelAndProvider(string(model.Provider), model.ID)
		scoped := runtime.ScopedModels()
		if len(scoped) > 0 && !slices.ContainsFunc(scoped, func(item ScopedModel) bool { return item.Model.Provider == model.Provider && item.Model.ID == model.ID }) {
			runtime.SetScopedModels(append(scoped, ScopedModel{Model: model}))
			enabled := runtime.settings.GetEnabledModels()
			ref := string(model.Provider) + "/" + model.ID
			if len(enabled) > 0 && !slices.ContainsFunc(enabled, func(item string) bool { return strings.EqualFold(item, ref) }) {
				runtime.settings.SetEnabledModels(append(enabled, ref))
			}
		}
	}
	return nil
}

func (runtime *SessionRuntime) setModel(
	ctx context.Context,
	model ai.Model,
	explicitThinking *ai.ModelThinkingLevel,
	checkAuth bool,
	source extensions.ModelSelectSource,
) error {
	if runtime == nil {
		return errors.New("agent: nil session runtime")
	}
	if runtime.agent.SessionLoopExclusive() {
		current := runtime.agent.StateWithoutMessages().Model
		if current == nil || current.Provider != model.Provider {
			return errors.New("changing session executor requires a new conversation")
		}
	}
	if checkAuth {
		if ctx == nil {
			ctx = context.Background()
		}
		hasAuth, err := runtime.hasProviderAuth(ctx, model.Provider)
		if err != nil {
			return err
		}
		if !hasAuth {
			return errors.New("No API key for " + string(model.Provider) + "/" + model.ID) //nolint:staticcheck // Upstream RPC error text.
		}
	}
	finish, err := runtime.control.Load().beginTransition(ctx)
	if err != nil {
		return err
	}
	defer finish()
	state := runtime.agent.State()
	previous := state.Model
	thinkingLevel := runtime.thinkingLevelForModelSwitch(state, &model, explicitThinking)
	runtime.agent.SetModel(&model)
	if _, err := runtime.manager.AppendModelChange(string(model.Provider), model.ID); err != nil {
		return err
	}
	if err := runtime.SetThinkingLevel(thinkingLevel); err != nil {
		return err
	}
	if state := runtime.extensionState; state != nil && state.runner.HasHandlers(extensions.EventModelSelect) && !sameModel(previous, &model) {
		state.runner.Emit(ctx, extensions.ModelSelectEvent{Model: &model, PreviousModel: previous, Source: source})
	}
	return nil
}

func (runtime *SessionRuntime) CycleModel(ctx context.Context) (*ModelCycleResult, error) {
	return runtime.cycleModel(ctx, 1)
}

// CycleModelBackward is upstream cycleModel("backward"): same scope selection,
// auth filtering, and thinking-level handling as CycleModel, stepping in reverse.
func (runtime *SessionRuntime) CycleModelBackward(ctx context.Context) (*ModelCycleResult, error) {
	return runtime.cycleModel(ctx, -1)
}

// step is +1 (forward) or -1 (backward); wraparound matches upstream
// (currentIndex + step + len) % len with an absent current model treated as index 0.
// nextCycleIndex is the index to cycle to from current (-1 when the active
// model is not in the list): forward from outside the list picks the first
// entry and backward the last, so a one-entry list still selects its only
// model (upstream #11806).
func nextCycleIndex(current, length, step int) (int, bool) {
	switch {
	case length == 0, current >= 0 && length == 1:
		return 0, false
	case current < 0 && step > 0:
		return 0, true
	case current < 0:
		return length - 1, true
	}
	return (current + step + length) % length, true
}

func (runtime *SessionRuntime) cycleModel(ctx context.Context, step int) (*ModelCycleResult, error) {
	if runtime == nil {
		return nil, errors.New("agent: nil session runtime")
	}
	if len(runtime.scopedModels) > 0 {
		models := make([]ScopedModel, 0, len(runtime.scopedModels))
		for _, scoped := range runtime.scopedModels {
			hasAuth, err := runtime.hasProviderAuth(ctx, scoped.Model.Provider)
			if err != nil {
				return nil, err
			}
			if !hasAuth {
				continue
			}
			models = append(models, scoped)
		}
		state := runtime.agent.StateWithoutMessages()
		index, ok := nextCycleIndex(slices.IndexFunc(models, func(scoped ScopedModel) bool {
			return state.Model != nil && scoped.Model.Provider == state.Model.Provider && scoped.Model.ID == state.Model.ID
		}), len(models), step)
		if !ok {
			return nil, nil
		}
		next := models[index]
		if err := runtime.setModel(ctx, next.Model, next.ThinkingLevel, false, extensions.ModelSelectCycle); err != nil {
			return nil, err
		}
		return &ModelCycleResult{
			Model: next.Model, ThinkingLevel: runtime.agent.StateWithoutMessages().ThinkingLevel, IsScoped: true,
		}, nil
	}
	models := runtime.AvailableModels()
	state := runtime.agent.StateWithoutMessages()
	index, ok := nextCycleIndex(slices.IndexFunc(models, func(model ai.Model) bool {
		return state.Model != nil && model.Provider == state.Model.Provider && model.ID == state.Model.ID
	}), len(models), step)
	if !ok {
		return nil, nil
	}
	next := models[index]
	if err := runtime.setModel(ctx, next, nil, true, extensions.ModelSelectCycle); err != nil {
		return nil, err
	}
	return &ModelCycleResult{Model: next, ThinkingLevel: runtime.agent.StateWithoutMessages().ThinkingLevel}, nil
}

func (runtime *SessionRuntime) ScopedModels() []ScopedModel {
	if runtime == nil {
		return nil
	}
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	return append([]ScopedModel(nil), runtime.scopedModels...)
}

func (runtime *SessionRuntime) SetScopedModels(models []ScopedModel) {
	if runtime == nil {
		return
	}
	runtime.mu.Lock()
	runtime.scopedModels = append([]ScopedModel(nil), models...)
	runtime.mu.Unlock()
}

func (runtime *SessionRuntime) thinkingLevelForModelSwitch(
	state engine.AgentState,
	model *ai.Model,
	explicit *ai.ModelThinkingLevel,
) ai.ModelThinkingLevel {
	if explicit != nil {
		return *explicit
	}
	if model != nil {
		if level := runtime.settings.GetModelThinkingLevel(string(model.Provider), model.ID); level != "" {
			return level
		}
	}
	level := runtime.settings.GetDefaultThinkingLevel()
	if level == "" {
		level = state.ThinkingLevel
		if level == "" {
			level = ai.ModelThinkingMedium
		}
	}
	return level
}

func (runtime *SessionRuntime) SetThinkingLevel(level ai.ModelThinkingLevel) error {
	return runtime.SetThinkingLevelWithOptions(level, ModelMutationOptions{})
}

func (runtime *SessionRuntime) SetThinkingLevelWithOptions(level ai.ModelThinkingLevel, options ModelMutationOptions) error {
	if runtime == nil {
		return errors.New("agent: nil session runtime")
	}
	state := runtime.agent.StateWithoutMessages()
	effective := ai.ClampThinkingLevel(state.Model, level)
	if options.Persist {
		runtime.settings.SetDefaultThinkingLevel(level)
	}
	if effective == state.ThinkingLevel {
		return nil
	}
	runtime.agent.SetThinkingLevel(effective)
	if _, err := runtime.manager.AppendThinkingLevelChange(string(effective)); err != nil {
		return err
	}
	runtime.emit(ThinkingLevelChangedEvent{Level: effective})
	if extensionState := runtime.extensionState; extensionState != nil && extensionState.runner.HasHandlers(extensions.EventThinkingLevelSelect) {
		extensionState.runner.Emit(context.Background(), extensions.ThinkingLevelSelectEvent{Level: effective, PreviousLevel: state.ThinkingLevel})
	}
	return nil
}

func (runtime *SessionRuntime) CycleThinkingLevel() (*ai.ModelThinkingLevel, error) {
	state := runtime.agent.StateWithoutMessages()
	levels := ai.SupportedThinkingLevels(state.Model)
	if state.Model == nil || !state.Model.Reasoning {
		return nil, nil
	}
	index := slices.Index(levels, state.ThinkingLevel)
	next := levels[(index+1)%len(levels)]
	if err := runtime.SetThinkingLevel(next); err != nil {
		return nil, err
	}
	return &next, nil
}

func (runtime *SessionRuntime) AvailableThinkingLevels() []ai.ModelThinkingLevel {
	if runtime == nil {
		return nil
	}
	// The footer asks on every frame: State would copy the transcript.
	return ai.SupportedThinkingLevels(runtime.agent.Model())
}

func providerLoginHelp() string {
	providersDoc, modelsDoc := authGuidanceDocPaths()
	return "Use /login to log into a provider via OAuth or API key. See:\n  " + providersDoc + "\n  " + modelsDoc
}

//nolint:staticcheck // User-visible auth guidance matches upstream.
func noModelSelectedError() error {
	return errors.New("No model selected.\n\n" + providerLoginHelp() + "\n\nThen use /model to select a model.")
}

// FormatNoModelsAvailableMessage exposes upstream
// formatNoModelsAvailableMessage to CLI callers.
func FormatNoModelsAvailableMessage() string {
	return formatNoModelsAvailableMessage()
}

//nolint:staticcheck // User-visible auth guidance matches upstream.
func formatNoAPIKeyFoundMessage(provider ai.ProviderID) string {
	display := string(provider)
	if display == "unknown" {
		display = "the selected model"
	}
	return "No API key found for " + display + ".\n\n" + providerLoginHelp()
}

// authGuidanceDocPaths mirrors upstream getDocsPath
// when a package layout is configured or the docs ship next to the binary, and
// falls back to the hosted docs for standalone binaries where
// <dir-of-binary>/docs does not exist.
func authGuidanceDocPaths() (providersDoc, modelsDoc string) {
	docsDir := filepath.Join(packageDir(), "docs")
	providersDoc = filepath.Join(docsDir, "providers.md")
	if _, err := os.Stat(providersDoc); err != nil && os.Getenv("ORB_PACKAGE_DIR") == "" {
		return "https://github.com/OrdalieTech/orb/blob/main/docs/providers.md",
			"https://github.com/OrdalieTech/orb/blob/main/docs/models.md"
	}
	return providersDoc, filepath.Join(docsDir, "models.md")
}

// packageDir is upstream's getPackageDir: ORB_PACKAGE_DIR, else the binary's directory.
func packageDir() string {
	dir := os.Getenv("ORB_PACKAGE_DIR")
	if dir == "" {
		if executable, err := os.Executable(); err == nil {
			dir = filepath.Dir(executable)
		} else {
			dir = "."
		}
	}
	if normalized, err := config.NormalizePath(dir); err == nil {
		dir = normalized
	}
	if absolute, err := filepath.Abs(dir); err == nil {
		return filepath.Clean(absolute)
	}
	return filepath.Clean(dir)
}

// AuthGuidanceDocPaths exposes the auth-guidance doc pointers to the CLI and
// TUI so every login/model hint resolves docs the same way (upstream
// getDocsPath consumers in auth-guidance.ts and interactive-mode.ts).
func AuthGuidanceDocPaths() (providersDoc, modelsDoc string) {
	return authGuidanceDocPaths()
}

func (runtime *SessionRuntime) SetAutoCompactionEnabled(enabled bool) {
	runtime.settings.SetCompactionEnabled(enabled)
	runtime.mu.Lock()
	runtime.autoCompaction = runtime.settings.GetCompactionSettings().Enabled
	runtime.mu.Unlock()
}

func (runtime *SessionRuntime) AutoCompactionEnabled() bool { return runtime.autoCompactionEnabled() }

func (runtime *SessionRuntime) autoCompactionEnabled() bool {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	return runtime.autoCompaction
}

func (runtime *SessionRuntime) SetAutoRetryEnabled(enabled bool) {
	runtime.settings.SetRetryEnabled(enabled)
	runtime.mu.Lock()
	runtime.autoRetry = runtime.settings.GetRetrySettings().Enabled
	runtime.mu.Unlock()
}

func (runtime *SessionRuntime) autoRetryEnabled() bool {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	return runtime.autoRetry
}

func (runtime *SessionRuntime) AbortRetry() {
	runtime.mu.Lock()
	cancel := runtime.retryCancel
	runtime.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (runtime *SessionRuntime) AbortBash() {
	runtime.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(runtime.bashCancels))
	for _, cancel := range runtime.bashCancels {
		cancels = append(cancels, cancel)
	}
	runtime.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func (runtime *SessionRuntime) recordBashMessage(message harness.BashExecutionMessage) error {
	runtime.bashRecordMu.Lock()
	defer runtime.bashRecordMu.Unlock()
	if runtime.agent.StateWithoutMessages().IsStreaming {
		runtime.mu.Lock()
		runtime.pendingBash = append(runtime.pendingBash, message)
		runtime.mu.Unlock()
		return nil
	}
	return runtime.appendBashLocked(message)
}

func (runtime *SessionRuntime) flushPendingBash() error {
	runtime.bashRecordMu.Lock()
	defer runtime.bashRecordMu.Unlock()
	runtime.mu.Lock()
	pending := append([]harness.BashExecutionMessage(nil), runtime.pendingBash...)
	runtime.mu.Unlock()
	for _, message := range pending {
		if err := runtime.appendBashLocked(message); err != nil {
			return err
		}
	}
	runtime.mu.Lock()
	runtime.pendingBash = runtime.pendingBash[len(pending):]
	runtime.mu.Unlock()
	return nil
}

func (runtime *SessionRuntime) appendBashLocked(message harness.BashExecutionMessage) error {
	state := runtime.agent.State()
	state.Messages = append(state.Messages, message)
	runtime.agent.SetMessages(state.Messages)
	_, err := runtime.manager.AppendMessage(message)
	return err
}

func (runtime *SessionRuntime) GetUserMessagesForForking() []struct {
	EntryID string `json:"entryId"`
	Text    string `json:"text"`
} {
	result := make([]struct {
		EntryID string `json:"entryId"`
		Text    string `json:"text"`
	}, 0)
	for _, entry := range runtime.manager.GetEntries() {
		if entry.Type != "message" {
			continue
		}
		role, text := jsonwire.MessageRoleAndText(entry.Message)
		if role == "user" && text != "" {
			result = append(result, struct {
				EntryID string `json:"entryId"`
				Text    string `json:"text"`
			}{entry.ID, text})
		}
	}
	return result
}

func (runtime *SessionRuntime) GetSessionStats() SessionStats {
	stats := SessionStats{SessionFile: runtime.manager.GetSessionFile(), SessionID: runtime.manager.GetSessionID()}
	for _, entry := range runtime.manager.GetEntries() {
		if entry.Type == "compaction" || entry.Type == "branch_summary" || entry.Type == "usage" {
			addSessionUsage(&stats.Tokens, &stats.Cost, entry.Usage)
		}
		if entry.Type != "message" {
			continue
		}
		stats.TotalMessages++
		// The entries' decoded messages: reading each role from its JSON again made every
		// describe of a long thread O(its bytes).
		message, err := entry.DecodedMessage()
		if err != nil {
			switch jsonwire.MessageRole(entry.Message) {
			case "user":
				stats.UserMessages++
			case "toolResult":
				stats.ToolResults++
			}
			continue
		}
		switch message := message.(type) {
		case *ai.UserMessage:
			stats.UserMessages++
		case *ai.ToolResultMessage:
			stats.ToolResults++
			addSessionUsage(&stats.Tokens, &stats.Cost, message.Usage)
		case *ai.AssistantMessage:
			stats.AssistantMessages++
			for _, content := range message.Content {
				if _, ok := content.(*ai.ToolCall); ok {
					stats.ToolCalls++
				}
			}
			addSessionUsage(&stats.Tokens, &stats.Cost, &message.Usage)
		}
	}
	stats.Tokens.Total = stats.Tokens.Input + stats.Tokens.Output + stats.Tokens.CacheRead + stats.Tokens.CacheWrite
	stats.ContextUsage = runtime.GetContextUsage()
	return stats
}

func (runtime *SessionRuntime) FooterSnapshot() FooterSnapshot {
	if runtime == nil {
		return FooterSnapshot{}
	}
	display := runtime.agent.DisplayState()
	aggregate, revision := runtime.manager.AggregateStats()

	runtime.footerMu.Lock()
	contextUsage := runtime.footerContextUsage
	if runtime.footerRevision != revision || runtime.footerContextWindow != display.ContextWindow {
		contextUsage = runtime.GetContextUsage()
		runtime.footerRevision = revision
		runtime.footerContextWindow = display.ContextWindow
		runtime.footerContextUsage = contextUsage
	}
	runtime.footerMu.Unlock()

	tokens := SessionTokenTotals{
		Input:      aggregate.InputTokens,
		Output:     aggregate.OutputTokens,
		CacheRead:  aggregate.CacheReadTokens,
		CacheWrite: aggregate.CacheWriteTokens,
	}
	tokens.Total = tokens.Input + tokens.Output + tokens.CacheRead + tokens.CacheWrite
	return FooterSnapshot{
		Display: display, Tokens: tokens, Cost: aggregate.Cost, ContextUsage: contextUsage,
		LatestCacheHitRate:    aggregate.LatestCacheHitRate,
		HasLatestCacheHitRate: aggregate.HasLatestCacheHitRate,
		AutoCompactEnabled:    runtime.autoCompactionEnabled(),
	}
}

func (runtime *SessionRuntime) GetLastAssistantText() *string {
	messages := runtime.agent.State().Messages
	for index := len(messages) - 1; index >= 0; index-- {
		assistant := asAssistant(messages[index])
		if assistant == nil || assistant.StopReason == ai.StopReasonAborted && len(assistant.Content) == 0 {
			continue
		}
		var text strings.Builder
		for _, content := range assistant.Content {
			if block, ok := content.(*ai.TextContent); ok {
				text.WriteString(block.Text)
			}
		}
		value := strings.TrimFunc(text.String(), jstrim.IsSpace)
		if value == "" {
			return nil
		}
		return &value
	}
	return nil
}

func (runtime *SessionRuntime) SetSessionName(name string) error {
	if _, err := runtime.manager.AppendSessionInfo(name); err != nil {
		return err
	}
	runtime.emit(SessionInfoChangedEvent{Name: runtime.manager.GetSessionName()})
	return nil
}

// HTMLExportThemes lets a UI driver that owns a live theme registry take part
// in export theme selection. Each hook may be nil or return nil.
type HTMLExportThemes struct {
	// Active is the displayed theme; it wins over the configured one.
	Active func() *exporthtml.ThemeRef
	// Lookup resolves the configured name before the loaded theme resources.
	Lookup func(name string) *exporthtml.ThemeRef
}

// ExportHTML exports with the configured theme, as headless modes do.
func (runtime *SessionRuntime) ExportHTML(outputPath string) (string, error) {
	return runtime.ExportHTMLWithThemes(outputPath, HTMLExportThemes{})
}

func (runtime *SessionRuntime) ExportHTMLWithThemes(outputPath string, themes HTMLExportThemes) (string, error) {
	state := runtime.agent.State()
	systemPrompt := state.SystemPrompt
	// Upstream takes the first candidate naming a known theme, active before
	// configured, so a per-run --use-theme selection reaches /export.
	var active *exporthtml.ThemeRef
	if themes.Active != nil {
		active = themes.Active()
	}
	var themeName string
	var exportTheme *exporthtml.ThemeRef
	switch configured := runtime.settings.GetTheme(); {
	case active != nil:
		exportTheme = active
		themeName = exportTheme.Name
	case configured == "dark" || configured == "light":
		themeName = configured
	case configured != "":
		if exportTheme = runtime.findTheme(configured, themes.Lookup); exportTheme != nil {
			themeName = configured
		}
	}
	// Custom extension tools are pre-rendered through their TUI renderers
	// (upstream exportToHtml's createToolHtmlRenderer).
	uiTheme := extensions.NewNoopUI().Theme()
	if runner := runtime.ExtensionRunner(); runner != nil {
		uiTheme = runner.UI().Theme()
	}
	renderer := exporthtml.NewToolHTMLRenderer(exporthtml.ToolHTMLRendererDeps{
		GetToolDefinition: runtime.GetToolDefinition,
		Theme:             uiTheme,
		CWD:               runtime.manager.GetCWD(),
	})
	return exporthtml.ExportSession(runtime.manager, exporthtml.Options{
		OutputPath:   outputPath,
		SystemPrompt: &systemPrompt,
		Tools:        exportToolList(state.Tools),
		ToolRenderer: renderer,
		ThemeName:    themeName,
		Theme:        exportTheme,
	})
}

// findTheme looks a named theme up in the driver's registry, then in the
// session's loaded resources.
func (runtime *SessionRuntime) findTheme(name string, lookup func(string) *exporthtml.ThemeRef) *exporthtml.ThemeRef {
	if lookup != nil {
		if found := lookup(name); found != nil {
			return found
		}
	}
	if runtime.resourceLoader == nil {
		return nil
	}
	for _, candidate := range runtime.resourceLoader.GetThemes().Themes {
		if candidate != nil && candidate.Name == name {
			return &exporthtml.ThemeRef{Name: candidate.Name, SourcePath: candidate.SourcePath}
		}
	}
	return nil
}

// exportToolList mirrors upstream exportToHtml's tools mapping: name,
// description, and parameters for each active tool.
func exportToolList(tools []engine.AgentTool) json.RawMessage {
	if tools == nil {
		return nil
	}
	type exportTool struct {
		Name        string        `json:"name"`
		Description string        `json:"description"`
		Parameters  ai.JSONSchema `json:"parameters"`
	}
	list := make([]exportTool, 0, len(tools))
	for _, tool := range tools {
		spec := tool.Spec()
		list = append(list, exportTool{Name: spec.Name, Description: spec.Description, Parameters: spec.Parameters})
	}
	encoded, err := json.Marshal(list)
	if err != nil {
		return nil
	}
	return encoded
}

// ExportJSONL writes the current root-to-leaf branch as a standalone upstream
// session file, re-chaining parentId values into a linear sequence.
func (runtime *SessionRuntime) ExportJSONL(outputPath string) (string, error) {
	if runtime == nil || runtime.manager == nil {
		return "", errors.New("agent: nil session runtime")
	}
	if outputPath == "" {
		timestamp := time.UnixMilli(runtime.clock()).UTC().Format("2006-01-02T15:04:05.000Z")
		outputPath = "session-" + strings.NewReplacer(":", "-", ".", "-").Replace(timestamp) + ".jsonl"
	}
	normalized, err := config.NormalizePath(outputPath)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.Abs(filepath.Clean(normalized))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(resolved), 0o755); err != nil {
		return "", err
	}
	version := sessionstore.CurrentVersion
	header := sessionstore.SessionHeader{
		Type: "session", Version: &version, ID: runtime.manager.GetSessionID(),
		Timestamp: time.UnixMilli(runtime.clock()).UTC().Format("2006-01-02T15:04:05.000Z"), CWD: runtime.manager.GetCWD(),
	}
	encodedHeader, err := header.MarshalJSON()
	if err != nil {
		return "", err
	}
	var output bytes.Buffer
	output.Write(encodedHeader)
	output.WriteByte('\n')
	var previous *string
	for _, entry := range runtime.manager.GetBranch() {
		encoded, marshalErr := entry.MarshalJSONWithParent(previous)
		if marshalErr != nil {
			return "", marshalErr
		}
		output.Write(encoded)
		output.WriteByte('\n')
		id := entry.ID
		previous = &id
	}
	if err := os.WriteFile(resolved, output.Bytes(), 0o666); err != nil {
		return "", fmt.Errorf("write JSONL export: %w", err)
	}
	return resolved, nil
}
