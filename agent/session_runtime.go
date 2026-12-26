package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	sessionstore "github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/agent/tools"
	"github.com/OrdalieTech/orb/ai"
	allapi "github.com/OrdalieTech/orb/ai/api/all"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/internal/ctxsleep"
	"github.com/OrdalieTech/orb/internal/jsonwire"
)

type SessionRuntimeConfig struct {
	ContextUsage   func() *harness.ContextUsage
	Agent          *engine.Agent
	SessionManager *sessionstore.SessionManager
	Settings       *config.SettingsManager
	StreamFn       engine.StreamFn
	GetAPIKey      engine.GetAPIKeyFunc
	GetRequestAuth engine.GetRequestAuthFunc
	// Failover is how the session leaves an account its provider refuses.
	Failover               AccountFailover
	GetModelHeaders        engine.GetModelHeadersFunc
	AvailableModels        func() []ai.Model
	ScopedModels           []ScopedModel
	Complete               harness.CompleteFunc
	Sleep                  func(context.Context, time.Duration) error
	Clock                  func() int64
	SlashResolver          *SlashResolver
	ExtensionRegistry      *extensions.Registry
	ExtensionMode          extensions.Mode
	ExtensionUI            extensions.UI
	ExtensionErrorHandler  func(extensions.ExtensionError)
	ModelRegistry          extensions.ModelRegistry
	RegisterProvider       func(extensions.Provider) error
	RegisterProviderConfig func(string, extensions.ProviderConfig) error
	UnregisterProvider     func(string) error
	BaseTools              []engine.AgentTool
	InitialActiveToolNames []string
	// KnownToolNames follow InitialActiveToolNames; other extension tools turn on as new.
	KnownToolNames []string
	// UsesDefaultTools is set when the initial tools came from defaultTools
	// (no --tools or --no-tools), so /reload enables tools newly added to it.
	UsesDefaultTools    bool
	AllowedToolNames    *[]string
	ExcludedToolNames   []string
	RebuildBaseTools    func() ([]engine.AgentTool, error)
	SystemPromptOptions *SystemPromptOptions
	// SystemPrompt is the prompt when there are no SystemPromptOptions.
	SystemPrompt        string
	BuiltinToolPrompts  map[string]ToolPromptContribution
	ResourceLoader      ResourceLoader
	SessionStartEvent   *extensions.SessionStartEvent
	DeferExtensionStart bool
}

type SessionRuntime struct {
	input    *pendingInput
	control  atomic.Pointer[SessionControl]
	agent    *engine.Agent
	manager  *sessionstore.SessionManager
	settings *config.SettingsManager
	complete harness.CompleteFunc
	sleep    func(context.Context, time.Duration) error
	clock    func() int64
	// builtinToolPrompts overrides built-in tools' system-prompt contribution
	// (see AgentSessionOptions.BuiltinToolPrompts).
	builtinToolPrompts map[string]ToolPromptContribution

	contextUsage func() *harness.ContextUsage

	footerMu            sync.Mutex
	footerRevision      uint64
	footerContextWindow float64
	footerContextUsage  *harness.ContextUsage

	mu                   sync.Mutex
	bashRecordMu         sync.Mutex
	listeners            []sessionListener
	chanCancels          map[chan struct{}]func()
	disposed             bool
	nextListenerID       uint64
	errorListeners       map[uint64]func(extensions.ExtensionError)
	nextErrorListenerID  uint64
	steering             []string
	followUps            []string
	queuedTexts          map[*ai.UserMessage]string // what the queue lists; image hints change the message's own text
	promptPreflights     int                        // prompts in input hooks or auth checks, which tree navigation waits for
	lastAssistant        *ai.AssistantMessage
	retryAttempt         int
	overflowAttempted    bool
	retryCancel          context.CancelFunc
	compactionCancel     context.CancelFunc
	autoCompactionCancel context.CancelFunc
	branchCancel         context.CancelFunc
	bashCancels          map[uint64]context.CancelFunc
	nextBashID           uint64
	pendingBash          []harness.BashExecutionMessage
	pendingCustom        []*harness.CustomMessage
	customContextDirty   bool
	autoCompaction       bool
	autoRetry            bool
	availableModels      func() []ai.Model
	modelRegistry        extensions.ModelRegistry
	scopedModels         []ScopedModel
	getAPIKey            engine.GetAPIKeyFunc
	getRequestAuth       engine.GetRequestAuthFunc
	unsubscribeAgent     func()
	slashResolver        atomic.Pointer[SlashResolver]
	baseSlashResolver    *SlashResolver
	resourceLoader       ResourceLoader
	activeRuns           int
	runAborted           bool
	nested               *nestedToolCalls
	activityOutcome      extensions.ActivityOutcome
	settling             *sessionRun   // set while agent_settled handlers run: the run whose end starts what they ask for
	settlingAborted      bool          // an abort came meanwhile: what they ask for starts aborted
	waitingRuns          []*sessionRun // asked for meanwhile, in order
	held                 int           // compactions under way or about to be: waitingRuns begin after them
	freed                chan struct{} // closed when what keeps waitingRuns from beginning may be over
	idleWait             chan struct{}
	extensionState       *extensionRuntimeState
	beginReload          func() error
	endReload            func()
	reloadPrepared       func() error
}

func (runtime *SessionRuntime) startBash(ctx context.Context) (context.Context, func()) {
	if ctx == nil {
		ctx = context.Background()
	}
	bashContext, cancel := context.WithCancel(ctx)
	runtime.mu.Lock()
	runtime.nextBashID++
	id := runtime.nextBashID
	if runtime.bashCancels == nil {
		runtime.bashCancels = make(map[uint64]context.CancelFunc)
	}
	runtime.bashCancels[id] = cancel
	runtime.mu.Unlock()
	return bashContext, func() {
		cancel()
		runtime.mu.Lock()
		delete(runtime.bashCancels, id)
		runtime.mu.Unlock()
	}
}

func (runtime *SessionRuntime) setReloadLifecycle(begin func() error, prepared func() error, end func()) {
	runtime.beginReload = begin
	runtime.reloadPrepared = prepared
	runtime.endReload = end
}

type sessionListener struct {
	id       uint64
	listener func(any)
}

type NavigateTreeOptions struct {
	Summarize           bool
	CustomInstructions  string
	ReplaceInstructions bool
	Label               string
}

type NavigateTreeResult struct {
	EditorText   string
	Cancelled    bool
	Aborted      bool
	SummaryEntry *sessionstore.SessionEntry
}

func NewSessionRuntime(runtimeConfig SessionRuntimeConfig) (*SessionRuntime, error) {
	if runtimeConfig.Agent == nil || runtimeConfig.SessionManager == nil || runtimeConfig.Settings == nil {
		return nil, errors.New("agent: session runtime requires agent, session manager, and settings")
	}
	runtimeConfig.GetModelHeaders = withSessionAffinityHeaders(runtimeConfig.GetModelHeaders, runtimeConfig.SessionManager)
	modelRegistryAvailable := runtimeConfig.ModelRegistry != nil
	if modelRegistryAvailable {
		if runtimeConfig.RegisterProvider == nil {
			runtimeConfig.RegisterProvider = runtimeConfig.ModelRegistry.RegisterProvider
		}
		if runtimeConfig.RegisterProviderConfig == nil {
			runtimeConfig.RegisterProviderConfig = runtimeConfig.ModelRegistry.RegisterProviderConfig
		}
		if runtimeConfig.UnregisterProvider == nil {
			runtimeConfig.UnregisterProvider = runtimeConfig.ModelRegistry.UnregisterProvider
		}
	}
	streamFn := runtimeConfig.StreamFn
	if streamFn == nil && modelRegistryAvailable {
		streamFn = runtimeConfig.ModelRegistry.StreamSimple
	}
	if streamFn == nil {
		streamFn = runtimeConfig.Agent.StreamFn()
	}
	if streamFn == nil {
		streamFn = allapi.StreamSimple
	}
	providerStream := streamFn
	streamFn = func(ctx context.Context, model *ai.Model, request ai.Context, options *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
		merged, err := providerStreamOptions(runtimeConfig.Settings, options)
		if err != nil {
			return nil, err
		}
		return providerStream(ctx, model, request, &merged)
	}
	runtimeConfig.Agent.SetStreamFn(streamFn)
	runtimeConfig.Agent.SetRequestResolvers(runtimeConfig.GetAPIKey, runtimeConfig.GetRequestAuth, runtimeConfig.GetModelHeaders)
	complete := runtimeConfig.Complete
	if complete == nil {
		complete = func(ctx context.Context, model *ai.Model, request ai.Context, options *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
			merged, err := providerStreamOptions(runtimeConfig.Settings, options)
			if err != nil {
				return nil, err
			}
			if merged.MaxRetryDelayMS == nil {
				maxDelay := runtimeConfig.Settings.GetProviderRetrySettings().MaxRetryDelayMS
				merged.MaxRetryDelayMS = &maxDelay
			}
			if merged.ThinkingBudgets == nil {
				merged.ThinkingBudgets = runtimeConfig.Settings.GetThinkingBudgets()
			}
			requestModel := model
			if runtimeConfig.GetRequestAuth != nil && model != nil {
				resolved, err := runtimeConfig.GetRequestAuth(ctx, model.Provider)
				if err != nil {
					return nil, err
				}
				if resolved != nil {
					if merged.APIKey == nil {
						merged.APIKey = resolved.APIKey
					}
					merged.Env = mergeSummaryEnv(resolved.Env, merged.Env)
					merged.Headers = mergeSummaryAuthHeaders(resolved.Headers, merged.Headers)
					if resolved.BaseURL != nil {
						copy := *model
						copy.BaseURL = *resolved.BaseURL
						requestModel = &copy
					}
				}
			} else if merged.APIKey == nil && runtimeConfig.GetAPIKey != nil && model != nil {
				key, err := runtimeConfig.GetAPIKey(ctx, model.Provider)
				if err != nil {
					return nil, err
				}
				merged.APIKey = key
			}
			if runtimeConfig.GetModelHeaders != nil && model != nil {
				headers, err := runtimeConfig.GetModelHeaders(ctx, requestModel, merged.APIKey, merged.Env)
				if err != nil {
					return nil, err
				}
				copy := *requestModel
				copy.Headers = mergeSummaryHeaders(requestModel.Headers, headers)
				requestModel = &copy
			}
			events, err := streamFn(ctx, requestModel, request, &merged)
			if err != nil {
				return nil, err
			}
			return ai.Collect(events)
		}
	}
	sleep := runtimeConfig.Sleep
	if sleep == nil {
		sleep = ctxsleep.Sleep
	}
	clock := runtimeConfig.Clock
	if clock == nil {
		clock = func() int64 { return time.Now().UnixMilli() }
	}
	runtime := &SessionRuntime{
		agent: runtimeConfig.Agent, manager: runtimeConfig.SessionManager,
		settings: runtimeConfig.Settings, complete: complete, sleep: sleep, clock: clock,
		contextUsage: runtimeConfig.ContextUsage,
		listeners:    []sessionListener{}, steering: []string{}, followUps: []string{},
		autoCompaction:  runtimeConfig.Settings.GetCompactionSettings().Enabled,
		autoRetry:       runtimeConfig.Settings.GetRetrySettings().Enabled,
		availableModels: runtimeConfig.AvailableModels, modelRegistry: runtimeConfig.ModelRegistry,
		getAPIKey:          runtimeConfig.GetAPIKey,
		getRequestAuth:     runtimeConfig.GetRequestAuth,
		scopedModels:       append([]ScopedModel(nil), runtimeConfig.ScopedModels...),
		baseSlashResolver:  cloneSlashResolver(runtimeConfig.SlashResolver),
		resourceLoader:     runtimeConfig.ResourceLoader,
		builtinToolPrompts: runtimeConfig.BuiltinToolPrompts,
	}
	if runtimeConfig.ExtensionErrorHandler != nil {
		runtime.OnExtensionError(runtimeConfig.ExtensionErrorHandler)
	}
	runtime.setSlashResolver(cloneSlashResolver(runtimeConfig.SlashResolver))
	var previousRequest engine.PrepareRequestFunc
	previousRequest = runtime.agent.SwapPrepareRequest(func(ctx context.Context, request engine.PrepareRequestContext) (*engine.AgentLoopTurnUpdate, error) {
		// The session is the canonical provider context: each request is its
		// projection, so agent state the session never recorded (a bootstrap
		// prompt a host seeded) does not reach the provider.
		next := *request.Context
		next.Messages = runtime.hideDeclarations(runtime.sessionMessages())
		request.Context = &next
		if previousRequest != nil {
			return previousRequest(ctx, request)
		}
		return &engine.AgentLoopTurnUpdate{Context: &next}, nil
	})
	runtime.installTurnEndBoundary()
	runtime.nested = &nestedToolCalls{scopes: map[string]*nestedScope{}, queue: make(chan struct{}, 1)}
	runtime.agent.SetToolCallHooks(nil, runtime.afterExtensionToolCall)
	var previousPrepare engine.PrepareNextTurnFunc
	previousPrepare = runtime.agent.SwapPrepareNextTurnContext(func(ctx context.Context, turn engine.PrepareNextTurnContext) (*engine.AgentLoopTurnUpdate, error) {
		runtime.mu.Lock()
		customContextDirty := runtime.customContextDirty
		runtime.customContextDirty = false
		runtime.mu.Unlock()
		if customContextDirty && turn.Context != nil {
			next := *turn.Context
			next.Messages = runtime.agent.State().Messages
			turn.Context = &next
		}
		model := runtime.agent.Model()
		settings := runtime.settings.GetCompactionSettingsForModel(model)
		// A session executor compacts its own context.
		if turn.Context != nil && model != nil && model.ContextWindow > 0 && !runtime.agent.UsesSessionLoop() && harness.ShouldCompact(harness.EstimateContextTokens(turn.Context.Messages).Tokens, model.ContextWindow, harness.CompactionSettings{Enabled: runtime.autoCompactionEnabled(), ReserveTokens: settings.ReserveTokens, KeepRecentTokens: settings.KeepRecentTokens}) {
			if _, err := runtime.runAutoCompaction(ctx, "threshold", false); err != nil {
				return nil, err
			}
			next := *turn.Context
			next.Messages = runtime.agent.State().Messages
			turn.Context = &next
		}
		update := &engine.AgentLoopTurnUpdate{Context: turn.Context}
		if previousPrepare != nil {
			previous, err := previousPrepare(ctx, turn)
			if err != nil {
				return nil, err
			}
			if previous != nil {
				update = previous
			}
		}
		if update.Context == nil {
			update.Context = turn.Context
		}
		current := runtime.agent.StateWithoutMessages()
		if update.Context != nil {
			next := *update.Context
			next.SystemPrompt, next.Tools = current.SystemPrompt, current.Tools
			update.Context = &next
		}
		update.Model, update.ThinkingLevel = current.Model, &current.ThinkingLevel
		return update, nil
	})
	runtime.agent.SetSteeringMode(engine.QueueMode(runtime.settings.GetSteeringMode()))
	runtime.agent.SetFollowUpMode(engine.QueueMode(runtime.settings.GetFollowUpMode()))
	sessionEnvTools := runtimeConfig.BaseTools
	if len(sessionEnvTools) == 0 {
		sessionEnvTools = runtime.agent.StateWithoutMessages().Tools
	}
	runtime.bindBashSessionEnvironment(sessionEnvTools)
	if runtimeConfig.ExtensionRegistry != nil {
		runtime.bindExtensions(runtimeConfig)
	}
	runtime.unsubscribeAgent = runtime.agent.Subscribe(runtime.handleAgentEvent)
	return runtime, nil
}

// bindBashSessionEnvironment gives built-in bash tools access to the current
// session metadata for ORB_* variables. It is the orb counterpart of upstream
// wrapping built-in tool definitions with the extension runner's ctx factory.
func (runtime *SessionRuntime) bindBashSessionEnvironment(baseTools []engine.AgentTool) {
	for _, tool := range baseTools {
		binder, ok := tool.(tools.BashSessionEnvironmentBinder)
		if !ok {
			continue
		}
		binder.BindSessionEnvironment(func() *tools.BashSessionEnvironment {
			state := runtime.agent.StateWithoutMessages()
			info := &tools.BashSessionEnvironment{
				SessionID:      runtime.manager.GetSessionID(),
				SessionFile:    runtime.manager.GetSessionFile(),
				ReasoningLevel: string(state.ThinkingLevel),
			}
			if state.Model != nil {
				info.Provider = string(state.Model.Provider)
				info.Model = state.Model.ID
			}
			return info
		})
	}
}

// ResourceLoader returns the resource instance that owns this session's
// skills, prompts, and theme objects.
func (runtime *SessionRuntime) ResourceLoader() ResourceLoader {
	if runtime == nil {
		return nil
	}
	return runtime.resourceLoader
}

// providerStreamOptions fills the provider transport settings options leave
// unset: request timeout (falling back to the HTTP idle timeout, 0 meaning
// none), WebSocket connect timeout and retry count.
func providerStreamOptions(settings *config.SettingsManager, options *ai.SimpleStreamOptions) (ai.SimpleStreamOptions, error) {
	merged := ai.SimpleStreamOptions{}
	if options != nil {
		merged = *options
	}
	providerRetry := settings.GetProviderRetrySettings()
	if merged.TimeoutMS == nil {
		merged.TimeoutMS = providerRetry.TimeoutMS
	}
	if merged.TimeoutMS == nil {
		httpIdleTimeout, err := settings.GetHTTPIdleTimeoutMS()
		if err != nil {
			return merged, err
		}
		if httpIdleTimeout == 0 {
			httpIdleTimeout = 2147483647
		}
		merged.TimeoutMS = &httpIdleTimeout
	}
	if merged.WebSocketConnectTimeoutMS == nil {
		webSocketConnectTimeout, err := settings.GetWebSocketConnectTimeoutMS()
		if err != nil {
			return merged, err
		}
		merged.WebSocketConnectTimeoutMS = webSocketConnectTimeout
	}
	if merged.MaxRetries == nil {
		merged.MaxRetries = providerRetry.MaxRetries
	}
	return merged, nil
}

func cloneSlashResolver(resolver *SlashResolver) *SlashResolver {
	if resolver == nil {
		return &SlashResolver{}
	}
	cloned := *resolver
	cloned.Skills = append([]Skill(nil), resolver.Skills...)
	cloned.PromptTemplates = append([]PromptTemplate(nil), resolver.PromptTemplates...)
	cloned.ExtensionCommands = append([]SlashCommandInfo(nil), resolver.ExtensionCommands...)
	return &cloned
}

// mergeCaseInsensitive merges override into base with case-insensitive header
// name replacement: an override entry removes any existing key that matches it
// under Unicode case folding before inserting its own casing.
func mergeCaseInsensitive[V any, M ~map[string]V](base, override M) M {
	merged := make(M, len(base)+len(override))
	for name, value := range base {
		merged[name] = value
	}
	for name, value := range override {
		for existing := range merged {
			if strings.EqualFold(existing, name) {
				delete(merged, existing)
			}
		}
		merged[name] = value
	}
	return merged
}

func mergeSummaryHeaders(base, override *map[string]string) *map[string]string {
	if base == nil && override == nil {
		return nil
	}
	var baseMap, overrideMap map[string]string
	if base != nil {
		baseMap = *base
	}
	if override != nil {
		overrideMap = *override
	}
	merged := mergeCaseInsensitive(baseMap, overrideMap)
	return &merged
}

func mergeSummaryEnv(resolved, overrides ai.ProviderEnv) ai.ProviderEnv {
	if len(resolved) == 0 && len(overrides) == 0 {
		return nil
	}
	merged := make(ai.ProviderEnv, len(resolved)+len(overrides))
	maps.Copy(merged, resolved)
	maps.Copy(merged, overrides)
	return merged
}

func mergeSummaryAuthHeaders(resolved, overrides ai.ProviderHeaders) ai.ProviderHeaders {
	if len(resolved) == 0 && len(overrides) == 0 {
		return nil
	}
	return mergeCaseInsensitive(resolved, overrides)
}

func (runtime *SessionRuntime) Dispose() {
	runtime.dispose(true)
}

func (runtime *SessionRuntime) disposeAfterExtensionShutdown() {
	runtime.dispose(false)
}

func (runtime *SessionRuntime) dispose(emitExtensionShutdown bool) {
	if runtime == nil {
		return
	}
	runtime.settleAborted()
	runtime.disposeExtensions(emitExtensionShutdown)
	runtime.disconnectFromAgent()
	runtime.mu.Lock()
	runtime.disposed = true
	runtime.freeLocked()
	runtime.listeners = nil
	cancels := make([]func(), 0, len(runtime.chanCancels))
	for _, cancel := range runtime.chanCancels {
		cancels = append(cancels, cancel)
	}
	runtime.chanCancels = nil
	runtime.mu.Unlock()
	// Each cancel re-enters Subscribe's unsubscribe and forgetChanCancel, so it
	// must run outside runtime.mu.
	for _, cancel := range cancels {
		cancel()
	}
	// Provider session caches are process-scoped; upstream treats teardown as best-effort.
	_ = ai.CleanupSessionResources(runtime.manager.GetSessionID())
}

// settleAborted aborts active work and waits for its tools to settle, so their results are recorded
// before extensions are torn down. The wait is bounded: a tool that ignores its abort does not hold
// the exit.
func (runtime *SessionRuntime) settleAborted() {
	runtime.Abort()
	runtime.AbortBash()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = runtime.WaitForIdle(ctx)
}

// ErrSessionDisposed is returned instead of starting or queueing work on a
// session that [SessionRuntime.Dispose] has already torn down. Without it a
// straggler goroutine — a client that disconnected mid-turn, an RPC command
// still unwinding after EOF — spends model budget and persists a turn into a
// session whose listeners are already gone.
var ErrSessionDisposed = errors.New("agent: session is disposed")

// checkLive gates work where it would become irreversible, not at the public
// entry points: RPC mode disposes on EOF and then lets in-flight commands
// unwind and report, so a disposed session must still surface the specific
// reason a request was doomed (no model selected) instead of masking it.
func (runtime *SessionRuntime) checkLive() error {
	if runtime == nil {
		return errors.New("agent: nil session runtime")
	}
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if runtime.disposed {
		return ErrSessionDisposed
	}
	return nil
}

func (runtime *SessionRuntime) trackChanCancel(done chan struct{}, cancel func()) {
	runtime.mu.Lock()
	disposed := runtime.disposed
	if !disposed {
		if runtime.chanCancels == nil {
			runtime.chanCancels = map[chan struct{}]func(){}
		}
		runtime.chanCancels[done] = cancel
	}
	runtime.mu.Unlock()
	if disposed {
		cancel()
	}
}

func (runtime *SessionRuntime) forgetChanCancel(done chan struct{}) {
	runtime.mu.Lock()
	delete(runtime.chanCancels, done)
	runtime.mu.Unlock()
}

func (runtime *SessionRuntime) Subscribe(listener func(any)) func() {
	if runtime == nil || listener == nil {
		return func() {}
	}
	runtime.mu.Lock()
	runtime.nextListenerID++
	id := runtime.nextListenerID
	runtime.listeners = append(runtime.listeners, sessionListener{id: id, listener: listener})
	runtime.mu.Unlock()
	return func() {
		runtime.mu.Lock()
		for index := range runtime.listeners {
			if runtime.listeners[index].id == id {
				runtime.listeners = append(runtime.listeners[:index], runtime.listeners[index+1:]...)
				break
			}
		}
		runtime.mu.Unlock()
	}
}

func (runtime *SessionRuntime) Prompt(ctx context.Context, input any, images ...*ai.ImageContent) error {
	if runtime == nil {
		return errors.New("agent: nil session runtime")
	}
	if text, ok := input.(string); ok && runtime.extensionState != nil {
		return runtime.promptExtensionInput(ctx, text, images, extensions.InputInteractive, true, nil, true, nil)
	}
	ctx, finish, err := runtime.reserveControl(ctx)
	if err != nil {
		return err
	}
	defer finish()
	if err := runtime.PromptPreflight(ctx); err != nil {
		return err
	}
	return runtime.PromptAfterPreflight(ctx, input, images...)
}

// SubmitInteractive matches the interactive-mode delivery contract: an idle
// submission starts a turn, while a submission during streaming is queued as
// steer or follow-up without waiting for the active turn.
func (runtime *SessionRuntime) SubmitInteractive(ctx context.Context, text string, images []*ai.ImageContent, delivery extensions.DeliveryMode) error {
	return runtime.PromptWithOptions(ctx, text, &PromptOptions{Images: images, StreamingBehavior: delivery})
}

// QueueInteractive performs extension command/input handling and then queues
// the resolved message without consulting idle state. Interactive mode uses it
// after reserving an active prompt slot, closing the rapid-submit race before
// Agent.Prompt has installed its active run.
func (runtime *SessionRuntime) QueueInteractive(ctx context.Context, text string, images []*ai.ImageContent, delivery extensions.DeliveryMode) error {
	state := runtime.extensionState
	if state != nil && state.runner != nil {
		if strings.HasPrefix(text, "/") {
			commandText := strings.TrimPrefix(text, "/")
			name, args, _ := strings.Cut(commandText, " ")
			if state.runner.ExecuteCommand(ctx, name, args) {
				return nil
			}
		}
		if state.runner.HasHandlers(extensions.EventInput) {
			result := state.runner.EmitInput(ctx, text, images, extensions.InputInteractive, &delivery)
			if result.Action == extensions.InputHandled {
				return nil
			}
			if result.Action == extensions.InputTransform {
				text = result.Text
				if result.Images != nil {
					images = result.Images
				}
			}
		}
	}
	return runtime.enqueue(text, images, delivery == extensions.DeliverFollowUp)
}

// enqueue expands text and queues it as a follow-up or steering message.
func (runtime *SessionRuntime) enqueue(text string, images []*ai.ImageContent, followUp bool) error {
	text, err := runtime.slashResolver.Load().ExpandQueued(text)
	if err != nil {
		return err
	}
	runtime.mu.Lock()
	runtime.queueLocked(runtime.userMessage(text, images), &text, followUp)
	runtime.mu.Unlock()
	runtime.emitQueueUpdate()
	return nil
}

// SteerRunning steers the running turn with text and images and reports true, or queues nothing
// and reports false when no run is going, so the caller starts a turn of its own.
func (runtime *SessionRuntime) SteerRunning(text string, images []*ai.ImageContent) (bool, error) {
	if err := runtime.checkLive(); err != nil {
		return false, err
	}
	text, err := runtime.slashResolver.Load().ExpandQueued(text)
	if err != nil {
		return false, err
	}
	return runtime.queueWhileRunning(runtime.userMessage(text, images), &text, false), nil
}

// queueWhileRunning queues message for the running turn, which takes it before it ends; with no run
// going it queues nothing and reports false, so the caller starts one.
func (runtime *SessionRuntime) queueWhileRunning(message engine.AgentMessage, text *string, followUp bool) bool {
	runtime.mu.Lock()
	running := runtime.activeRuns != 0
	if running {
		runtime.queueLocked(message, text, followUp)
	}
	runtime.mu.Unlock()
	if running && text != nil {
		runtime.emitQueueUpdate()
	}
	return running
}

// queueLocked is the one way into the queue: under the lock a run's end takes (endRunUnlessQueued),
// so whatever is queued while a run goes is taken by it. text, for user input, is what the queue lists.
func (runtime *SessionRuntime) queueLocked(message engine.AgentMessage, text *string, followUp bool) {
	switch {
	case followUp && text != nil:
		runtime.followUps = append(runtime.followUps, *text)
	case text != nil:
		runtime.steering = append(runtime.steering, *text)
	}
	if user, ok := message.(*ai.UserMessage); ok && text != nil {
		if runtime.queuedTexts == nil {
			runtime.queuedTexts = map[*ai.UserMessage]string{}
		}
		runtime.queuedTexts[user] = *text
	}
	if followUp {
		runtime.agent.FollowUp(message)
	} else {
		runtime.agent.Steer(message)
	}
}

// unlistQueued removes a delivered queued message from the listed queue.
func (runtime *SessionRuntime) unlistQueued(message engine.AgentMessage) {
	user, _ := message.(*ai.UserMessage)
	runtime.mu.Lock()
	text, queued := runtime.queuedTexts[user]
	if queued {
		delete(runtime.queuedTexts, user)
		if index := slices.Index(runtime.steering, text); index >= 0 {
			runtime.steering = append(runtime.steering[:index], runtime.steering[index+1:]...)
		} else if index := slices.Index(runtime.followUps, text); index >= 0 {
			runtime.followUps = append(runtime.followUps[:index], runtime.followUps[index+1:]...)
		}
	}
	runtime.mu.Unlock()
	if queued {
		runtime.emitQueueUpdate()
	}
}

// RunQueued starts a run with input queued for a turn that had already ended, as if its first
// message had just been sent; the run takes the rest.
func (runtime *SessionRuntime) RunQueued(ctx context.Context) error {
	if !runtime.agent.HasQueuedMessages() {
		runtime.DequeueMessages() // drops listed texts no queued message backs
		return nil
	}
	if err := runtime.PromptPreflight(ctx); err != nil {
		return err
	}
	message := runtime.agent.TakeQueued()
	if message == nil {
		return nil
	}
	runtime.unlistQueued(message)
	if user, ok := message.(*ai.UserMessage); ok && runtime.extensionState != nil {
		text, images := userTextAndImages(user.Content)
		return runtime.runOpening(ctx, runtime.extensionState, true, text, images, nil, nil)
	}
	return runtime.runPolicies(ctx, func() error { return runtime.agent.Prompt(ctx, engine.AgentMessages{message}) })
}

// promptQueued runs the next queued message as a turn, whatever the transcript ends with.
func (runtime *SessionRuntime) promptQueued(ctx context.Context) error {
	if message := runtime.agent.TakeQueued(); message != nil {
		return runtime.agent.Prompt(ctx, engine.AgentMessages{message})
	}
	return nil
}

// runIdle reports that no run is active or starting: a run counts from before its before_agent_start
// handlers, so input they send is queued into it.
func (runtime *SessionRuntime) runIdle() bool {
	runtime.mu.Lock()
	starting := runtime.activeRuns != 0
	runtime.mu.Unlock()
	return !starting && runtime.agent.IsIdle()
}

func (runtime *SessionRuntime) IsIdle() bool {
	if runtime == nil {
		return true
	}
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	return runtime.idleLocked()
}

func (runtime *SessionRuntime) idleLocked() bool {
	return !runtime.busyLocked() && len(runtime.waitingRuns) == 0 && runtime.agent.IsIdle()
}

func (runtime *SessionRuntime) busyLocked() bool {
	return runtime.activeRuns != 0 || runtime.compactionCancel != nil || runtime.autoCompactionCancel != nil || runtime.branchCancel != nil || runtime.retryCancel != nil
}

//nolint:staticcheck // Upstream session error is observable.
var errRunActive = errors.New("Agent is already processing. Specify streamingBehavior ('steer' or 'followUp') to queue the message.")

// queuePrompt queues a prompt into the active run by its streaming behavior. A prompt checks again
// once prepared, and once its run fails to start: two prompts that reach an idle session together
// start one run, the second queued into it (pi 1.8 #12186).
func (runtime *SessionRuntime) queuePrompt(text string, images []*ai.ImageContent, streamingBehavior *extensions.DeliveryMode) bool {
	return streamingBehavior != nil && runtime.queueWhileRunning(runtime.userMessage(text, images), &text, *streamingBehavior == extensions.DeliverFollowUp)
}

// startPrompt runs a prepared prompt; run calls began once the prompt's run has begun. The prompt
// reports started only then, or when its run waits for agent_settled handlers. One that lost the run
// to another prompt queues into it by its streaming behavior; a run that began and then failed to
// take its queued input is not this prompt's to queue again.
func (runtime *SessionRuntime) startPrompt(text string, images []*ai.ImageContent, streamingBehavior *extensions.DeliveryMode, preflightResult func(InputDisposition), run func(began func()) error) error {
	var started atomic.Bool
	var report sync.Once
	dispose := func(disposition InputDisposition) {
		report.Do(func() {
			if preflightResult != nil {
				preflightResult(disposition)
			}
		})
	}
	err := run(func() {
		started.Store(true)
		dispose(DispositionStarted)
	})
	switch {
	case started.Load():
	case errors.Is(err, errRunActive) && runtime.queuePrompt(text, images, streamingBehavior):
		dispose(DispositionQueued)
		return nil
	case err == nil:
		dispose(DispositionStarted)
	}
	return err
}

// beginPromptPreflight reserves the context through a prompt's input hooks and
// auth checks, so tree navigation cannot install another one meanwhile, and
// refuses a prompt while navigation summarizes a branch (upstream #9155).
func (runtime *SessionRuntime) beginPromptPreflight() (func(), error) {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if runtime.branchCancel != nil {
		return nil, errors.New("Cannot submit a prompt while compaction is in progress. Wait for compaction to finish and retry.") //nolint:staticcheck // Upstream session error is observable.
	}
	runtime.promptPreflights++
	return func() {
		runtime.mu.Lock()
		runtime.promptPreflights--
		runtime.mu.Unlock()
	}, nil
}

func (runtime *SessionRuntime) PromptAfterPreflight(ctx context.Context, input any, images ...*ai.ImageContent) error {
	if runtime == nil {
		return errors.New("agent: nil session runtime")
	}
	if text, ok := input.(string); ok && runtime.extensionState != nil {
		return runtime.promptExtensionInput(ctx, text, images, extensions.InputInteractive, true, nil, false, nil)
	}
	if text, ok := input.(string); ok {
		expanded, handled := runtime.slashResolver.Load().ResolvePrompt(text)
		if handled {
			return nil
		}
		input = expanded
		if len(images) > 0 {
			input, images = runtime.userMessage(expanded, images), nil
		}
	}
	return runtime.runPolicies(ctx, func() error { return runtime.agent.Prompt(ctx, input, images...) })
}

func (runtime *SessionRuntime) Continue(ctx context.Context) error {
	if runtime == nil {
		return errors.New("agent: nil session runtime")
	}
	return runtime.runPolicies(ctx, func() error { return runtime.agent.Continue(ctx) })
}

func (runtime *SessionRuntime) Steer(text string) error {
	return runtime.SteerImages(text, nil)
}

func (runtime *SessionRuntime) SteerImages(text string, images []*ai.ImageContent) error {
	if err := runtime.checkLive(); err != nil {
		return err
	}
	return runtime.enqueue(text, images, false)
}

func (runtime *SessionRuntime) FollowUp(text string) error {
	return runtime.FollowUpImages(text, nil)
}

func (runtime *SessionRuntime) FollowUpImages(text string, images []*ai.ImageContent) error {
	if err := runtime.checkLive(); err != nil {
		return err
	}
	return runtime.enqueue(text, images, true)
}

func (runtime *SessionRuntime) Commands() []SlashCommandInfo {
	if runtime == nil {
		return []SlashCommandInfo{}
	}
	resolver := cloneSlashResolver(runtime.slashResolver.Load())
	resolver.ExtensionCommands = runtime.registeredExtensionCommands()
	return resolver.Commands()
}

// OnExtensionError subscribes to extension and skill-expansion errors across
// reloads of the session's extension runner.
func (runtime *SessionRuntime) OnExtensionError(listener func(extensions.ExtensionError)) func() {
	if runtime == nil || listener == nil {
		return func() {}
	}
	runtime.mu.Lock()
	runtime.nextErrorListenerID++
	id := runtime.nextErrorListenerID
	if runtime.errorListeners == nil {
		runtime.errorListeners = make(map[uint64]func(extensions.ExtensionError))
	}
	runtime.errorListeners[id] = listener
	runtime.mu.Unlock()
	return func() {
		runtime.mu.Lock()
		delete(runtime.errorListeners, id)
		runtime.mu.Unlock()
	}
}

func (runtime *SessionRuntime) notifyExtensionErrorListeners(extensionError extensions.ExtensionError) {
	runtime.mu.Lock()
	listeners := make([]func(extensions.ExtensionError), 0, len(runtime.errorListeners))
	for _, listener := range runtime.errorListeners {
		listeners = append(listeners, listener)
	}
	runtime.mu.Unlock()
	for _, listener := range listeners {
		listener(extensionError)
	}
}

func (runtime *SessionRuntime) reportExtensionError(extensionError extensions.ExtensionError) {
	if state := runtime.extensionState; state != nil {
		state.mu.Lock()
		runner := state.runner
		state.mu.Unlock()
		if runner != nil {
			runner.ReportError(extensionError)
			return
		}
	}
	runtime.notifyExtensionErrorListeners(extensionError)
}

// setSlashResolver publishes resolver, which is never written afterwards: RPC, mitosis and
// follower goroutines load it while extensions bind or reload.
func (runtime *SessionRuntime) setSlashResolver(resolver *SlashResolver) {
	resolver.OnError = func(err error) {
		var failure *skillExpansionError
		if errors.As(err, &failure) {
			runtime.reportExtensionError(extensions.ExtensionError{ExtensionPath: failure.path, Event: "skill_expansion", Error: err.Error()})
		}
	}
	runtime.slashResolver.Store(resolver)
}

// State is the agent's state with the session's effective system prompt,
// including changes not yet sent to the model.
func (runtime *SessionRuntime) State() engine.AgentState {
	if runtime == nil || runtime.agent == nil {
		return engine.AgentState{}
	}
	state := runtime.agent.State()
	if runtime.extensionState != nil {
		state.SystemPrompt = runtime.systemPrompt()
	}
	return state
}

// IsStreaming reports whether the agent is producing a response.
func (runtime *SessionRuntime) IsStreaming() bool {
	return runtime != nil && runtime.agent != nil && runtime.agent.StateWithoutMessages().IsStreaming
}

// Abort stops the run that goes or, between two, those about to begin.
func (runtime *SessionRuntime) Abort() {
	runtime.abort(true)
}

func (runtime *SessionRuntime) abort(waiting bool) {
	if runtime == nil {
		return
	}
	runtime.AbortCompaction()
	runtime.AbortBranchSummary()
	runtime.mu.Lock()
	retryCancel := runtime.retryCancel
	runtime.retryCancel = nil
	runtime.runAborted = runtime.activeRuns != 0
	if waiting {
		runtime.settlingAborted = runtime.settling != nil
	}
	if waiting && !runtime.runAborted {
		for _, run := range runtime.waitingRuns {
			run.aborted = true
		}
	}
	runtime.refreshIdleWaitLocked()
	runtime.mu.Unlock()
	if retryCancel != nil {
		retryCancel()
	}
	runtime.agent.Abort()
}

func (runtime *SessionRuntime) ClearQueue() QueueUpdateEvent {
	if runtime == nil {
		return QueueUpdateEvent{Steering: []string{}, FollowUp: []string{}}
	}
	runtime.mu.Lock()
	cleared := QueueUpdateEvent{
		Steering: append([]string{}, runtime.steering...),
		FollowUp: append([]string{}, runtime.followUps...),
	}
	runtime.steering = []string{}
	runtime.followUps = []string{}
	clear(runtime.queuedTexts)
	runtime.mu.Unlock()
	runtime.agent.ClearAllQueues()
	runtime.emitQueueUpdate()
	return cleared
}

func (runtime *SessionRuntime) AbortCompaction() {
	if runtime == nil {
		return
	}
	runtime.mu.Lock()
	manualCancel := runtime.compactionCancel
	autoCancel := runtime.autoCompactionCancel
	runtime.mu.Unlock()
	if manualCancel != nil {
		manualCancel()
	}
	if autoCancel != nil {
		autoCancel()
	}
}

func (runtime *SessionRuntime) AbortBranchSummary() {
	if runtime == nil {
		return
	}
	runtime.mu.Lock()
	cancel := runtime.branchCancel
	runtime.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (runtime *SessionRuntime) WaitForIdle(ctx context.Context) error {
	if runtime == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	runtime.mu.Lock()
	wait := runtime.idleWait
	runtime.mu.Unlock()
	if wait != nil {
		select {
		case <-wait:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return runtime.agent.WaitForIdle(ctx)
}

// WaitForAborted waits for what an Abort stopped to be over: the run and its agent_settled handlers,
// which may not call it, or the next run, which ends as it begins. A run asked for since goes on.
func (runtime *SessionRuntime) WaitForAborted(ctx context.Context) error {
	return runtime.waitFreed(ctx, func() bool {
		going := runtime.busyLocked() && (runtime.activeRuns == 0 || runtime.runAborted)
		return !going && runtime.settling == nil && !slices.ContainsFunc(runtime.waitingRuns, func(run *sessionRun) bool { return run.aborted })
	})
}

// waitFreed waits until free, asked again as runs end or begin and as compactions end, says so.
func (runtime *SessionRuntime) waitFreed(ctx context.Context, free func() bool) error {
	for {
		runtime.mu.Lock()
		done, idle, freed := free(), runtime.idleWait, runtime.freedLocked()
		runtime.mu.Unlock()
		if done {
			return nil
		}
		select {
		case <-idle:
		case <-freed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// recordThinkingLevel records the live thinking level on the current branch
// when the branch implies another one: tree navigation can leave the latest
// thinking_level_change on another branch (upstream #11451). The recorded level
// is compared clamped to the model, so a level clamped on resume is not
// recorded over the requested one.
func (runtime *SessionRuntime) recordThinkingLevel() error {
	for _, entry := range slices.Backward(runtime.manager.GetBranch()) {
		if entry.Type != "thinking_level_change" {
			continue
		}
		state := runtime.agent.StateWithoutMessages()
		if ai.ClampThinkingLevel(state.Model, ai.ModelThinkingLevel(entry.ThinkingLevel)) == state.ThinkingLevel {
			return nil
		}
		_, err := runtime.manager.AppendThinkingLevelChange(string(state.ThinkingLevel))
		return err
	}
	return nil
}

// sessionRun is one run of the session, from its first turn to agent_settled.
type sessionRun struct {
	ctx     context.Context
	start   func() error
	user    bool        // it answers the user, who goes before what extensions ask for
	after   *sessionRun // asked for as agent_settled handlers ran, it waits for the end of this one
	aborted bool        // an abort came before it began
}

// runPolicies runs start's turn and those that follow it, up to agent_settled.
func (runtime *SessionRuntime) runPolicies(ctx context.Context, start func() error) error {
	return runtime.schedule(&sessionRun{ctx: ctx, start: start})
}

// schedule runs run, then those asked for as it settled, and as they did. One requested by an
// agent_settled handler starts once every handler has finished, so no reentrant agent_start interrupts
// the notification.
func (runtime *SessionRuntime) schedule(run *sessionRun) error {
	if run.ctx == nil {
		run.ctx = context.Background()
	}
	runtime.mu.Lock()
	if runtime.settling != nil {
		run.after, run.aborted = runtime.settling, runtime.settlingAborted
		// The target and the reservation a device's prompt came with end with its admission, before this begins.
		run.ctx = context.WithValue(context.WithValue(run.ctx, controlTargetKey{}, nil), controlReservationKey{}, nil)
		index := len(runtime.waitingRuns)
		if run.user {
			if other := slices.IndexFunc(runtime.waitingRuns, func(other *sessionRun) bool { return !other.user && !other.aborted }); other >= 0 {
				index = other
			}
		}
		runtime.waitingRuns = slices.Insert(runtime.waitingRuns, index, run)
		runtime.mu.Unlock()
		return nil
	}
	runtime.mu.Unlock()
	err := runtime.run(run)
	last := err
	for next := runtime.waitingAfter(run); next != nil; next = runtime.waitingAfter(run) {
		last = runtime.run(next)
	}
	// Input queued as the last run settled, by a sender that still saw it going, is the next one.
	if last == nil && run.ctx.Err() == nil && !runtime.aborted() && runtime.agent.HasQueuedMessages() &&
		runtime.waitFreed(run.ctx, func() bool { return runtime.held == 0 }) == nil && runtime.runIdle() {
		return errors.Join(err, runtime.RunQueued(run.ctx))
	}
	return err
}

func (runtime *SessionRuntime) waitingAfter(run *sessionRun) *sessionRun {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if index := slices.IndexFunc(runtime.waitingRuns, func(waiting *sessionRun) bool { return waiting.after == run }); index >= 0 {
		return runtime.waitingRuns[index]
	}
	return nil
}

// admit begins run, which ends its control with finish. One that waited begins as soon as no other
// goes, such as a prompt that came first, no compaction is under way and no prompt being prepared
// holds the session.
func (runtime *SessionRuntime) admit(run *sessionRun) (finish func(), err error) {
	for {
		runtime.mu.Lock()
		blocked, freed := run.after != nil && runtime.blockedLocked(run), runtime.freedLocked()
		runtime.mu.Unlock()
		if !blocked {
			if finish, err = runtime.beginControlRun(run.ctx); err == nil {
				// Every turn — Prompt, Continue, extension and interactive submissions —
				// funnels through here, so this is the one place a disposed session has to
				// refuse before the model is called and the turn is persisted.
				if err = runtime.checkLive(); err == nil && runtime.beginRun(run) {
					return finish, nil
				}
				finish()
				if err == nil && run.after != nil {
					runtime.free() // another one may have found the control taken
					continue
				}
				err = cmp.Or(err, errRunActive)
			}
			changing := errors.Is(err, errControlChanging) && runtime.checkLive() == nil
			if run.after == nil || !changing && !errors.Is(err, ErrControlBusy) {
				break
			}
		}
		select {
		case <-freed:
			continue
		case <-run.ctx.Done():
			err = run.ctx.Err()
		}
		break
	}
	runtime.mu.Lock()
	runtime.forgetWaitingLocked(run)
	runtime.freeLocked()
	runtime.mu.Unlock()
	return nil, err
}

func (runtime *SessionRuntime) forgetWaitingLocked(run *sessionRun) {
	runtime.waitingRuns = slices.DeleteFunc(runtime.waitingRuns, func(waiting *sessionRun) bool { return waiting == run })
}

// blockedLocked says that run cannot begin yet.
func (runtime *SessionRuntime) blockedLocked(run *sessionRun) bool {
	return runtime.activeRuns != 0 || run.after != nil && (runtime.settling != nil || runtime.held != 0)
}

func (runtime *SessionRuntime) freedLocked() <-chan struct{} {
	if runtime.freed == nil {
		runtime.freed = make(chan struct{})
	}
	return runtime.freed
}

// freeLocked lets the waiting runs try again.
func (runtime *SessionRuntime) freeLocked() {
	if runtime.freed != nil {
		close(runtime.freed)
		runtime.freed = nil
	}
}

func (runtime *SessionRuntime) free() {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	runtime.freeLocked()
}

// hold keeps the waiting runs from beginning until release.
func (runtime *SessionRuntime) hold() (release func()) {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	runtime.held++
	return sync.OnceFunc(func() {
		runtime.mu.Lock()
		defer runtime.mu.Unlock()
		runtime.held--
		runtime.freeLocked()
	})
}

func (runtime *SessionRuntime) run(run *sessionRun) (err error) {
	ctx, start := run.ctx, run.start
	finishControl, err := runtime.admit(run)
	if err != nil {
		return err
	}
	defer finishControl()
	var flushErr error
	defer func() {
		runtime.clearExtensionTurnState()
		flushErr = errors.Join(flushErr, runtime.flushHeld())
		runtime.endRunUnlessQueued(run, false) // a failed or aborted run ends here; a finished one has already
		runtime.endControlRun()
		aborted := runtime.aborted()
		runtime.emitExtensionSettled(ctx, aborted)
		runtime.emit(AgentSettledEvent{Aborted: aborted})
		runtime.mu.Lock()
		runtime.settling = nil
		runtime.refreshIdleWaitLocked()
		runtime.freeLocked()
		runtime.mu.Unlock()
		// A turn's request holds the whole context once more; it is garbage now.
		ReleaseMemory()
		if err == nil && flushErr != nil {
			err = flushErr
		}
	}()
	if err := runtime.recordThinkingLevel(); err != nil {
		return err
	}
	for {
		if err := start(); err != nil {
			return err
		}
		// A session loop (Claude's, Codex's) owns retries, compaction and its own queue reads.
		for !runtime.agent.UsesSessionLoop() && !runtime.aborted() {
			shouldContinue, err := runtime.handlePostAgentRun(ctx)
			if err != nil {
				return err
			}
			if !shouldContinue && (runtime.aborted() || !runtime.runBeforeSettleBoundary(ctx)) {
				break
			}
			if runtime.aborted() {
				break
			}
			if err := runtime.agent.Continue(ctx); err != nil {
				return err
			}
		}
		flushErr = errors.Join(flushErr, runtime.flushHeld())
		// Input sent after the run's last look at the queue (as a hook ran, or Claude's loop
		// returned) is its next turn: the run ends only with nothing queued.
		if runtime.endRunUnlessQueued(run, true) {
			return nil
		}
		start = func() error { return runtime.promptQueued(ctx) }
	}
}

// endRunUnlessQueued ends the run, entering agent_settled, unless input is queued and the run may
// take it (continueQueued, not aborted). Queueing takes the same lock (queueLocked), so whatever is
// queued is taken by this run or finds no run going, and starts its own.
func (runtime *SessionRuntime) endRunUnlessQueued(run *sessionRun, continueQueued bool) bool {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if continueQueued && !runtime.runAborted && runtime.agent.HasQueuedMessages() {
		return false
	}
	runtime.activeRuns = 0
	if runtime.settling == nil {
		runtime.settling, runtime.settlingAborted = cmp.Or(run.after, run), false
	}
	return true
}

// flushHeld appends what the run held back: bash results and messages sent with triggerTurn false.
func (runtime *SessionRuntime) flushHeld() error {
	err := runtime.flushPendingBash()
	runtime.mu.Lock()
	pending := runtime.pendingCustom
	runtime.pendingCustom = nil
	runtime.customContextDirty = false
	runtime.mu.Unlock()
	for _, message := range pending {
		err = errors.Join(err, runtime.appendCustomMessage(message))
	}
	return err
}

// handlePostAgentRun reports whether retry, compaction or queued work
// continues the run.
func (runtime *SessionRuntime) handlePostAgentRun(ctx context.Context) (bool, error) {
	message := runtime.takeLastAssistant()
	if message == nil {
		return runtime.agent.HasQueuedMessages(), nil
	}
	if runtime.isRetryable(message) {
		shouldContinue, err := runtime.prepareRetry(ctx, message)
		if err != nil || shouldContinue {
			return shouldContinue, err
		}
	}
	if message.StopReason == ai.StopReasonError {
		runtime.mu.Lock()
		attempt := runtime.retryAttempt
		runtime.retryAttempt = 0
		runtime.mu.Unlock()
		if attempt > 0 {
			runtime.emit(AutoRetryEndEvent{Success: false, Attempt: attempt, FinalError: message.ErrorMessage})
		}
	}
	continueAfterCompaction, _ := runtime.checkCompaction(ctx, message, true)
	return continueAfterCompaction || runtime.agent.HasQueuedMessages(), nil
}

func (runtime *SessionRuntime) aborted() bool {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	return runtime.runAborted
}

func (runtime *SessionRuntime) handleAgentEvent(ctx context.Context, event engine.AgentEvent) error {
	switch typed := event.(type) {
	case engine.AgentStartEvent:
		// An abort requested while the run was starting, such as in before_agent_start, stops it before
		// its first request (upstream).
		if runtime.aborted() {
			runtime.agent.Abort()
		}
	case engine.MessageStartEvent:
		if result, ok := typed.Message.(*ai.ToolResultMessage); ok {
			runtime.recordNestedCalls(result)
		}
	case engine.AgentEndEvent:
		runtime.nested.mu.Lock()
		clear(runtime.nested.scopes)
		runtime.nested.mu.Unlock()
	}
	if start, ok := event.(engine.MessageStartEvent); ok {
		switch start.Message.(type) {
		case *ai.UserMessage, ai.UserMessage:
			runtime.mu.Lock()
			runtime.overflowAttempted = false
			runtime.mu.Unlock()
		}
		runtime.unlistQueued(start.Message)
	}
	ephemeral := engine.IsEphemeralAgentEvent(ctx)
	event = runtime.extensionLifecycleEvent(ctx, event)
	if ended, ok := event.(engine.AgentEndEvent); ok {
		runtime.emit(SessionAgentEndEvent{Messages: ended.Messages, WillRetry: runtime.willRetry(ended.Messages)})
	} else {
		runtime.emit(event)
	}
	if ephemeral {
		return nil
	}
	if _, ok := event.(engine.TurnEndEvent); ok {
		return runtime.flushPendingCustom()
	}
	ended, ok := event.(engine.MessageEndEvent)
	if !ok {
		return nil
	}
	if err := runtime.persistMessage(ended.Message); err != nil {
		return err
	}
	assistant := asAssistant(ended.Message)
	if assistant == nil {
		return nil
	}
	runtime.mu.Lock()
	runtime.lastAssistant = assistant
	if assistant.StopReason != ai.StopReasonError {
		runtime.overflowAttempted = false
	}
	attempt := runtime.retryAttempt
	if assistant.StopReason != ai.StopReasonError && attempt > 0 {
		runtime.retryAttempt = 0
	}
	runtime.mu.Unlock()
	if assistant.StopReason != ai.StopReasonError && attempt > 0 {
		runtime.emit(AutoRetryEndEvent{Success: true, Attempt: attempt})
	}
	return nil
}

func (runtime *SessionRuntime) persistMessage(message engine.AgentMessage) error {
	switch message.(type) {
	case *ai.SystemMessage, *ai.UserMessage, *ai.AssistantMessage, *ai.ToolResultMessage:
		_, err := runtime.manager.AppendMessage(message)
		return err
	}
	encoded, err := ai.Marshal(message)
	if err != nil {
		return err
	}
	var envelope struct {
		Role       json.RawMessage `json:"role"`
		CustomType json.RawMessage `json:"customType"`
		Content    json.RawMessage `json:"content"`
		Display    bool            `json:"display"`
		Details    json.RawMessage `json:"details"`
	}
	if err := json.Unmarshal(encoded, &envelope); err != nil {
		return err
	}
	role, err := jsonwire.UnmarshalString(bytes.TrimSpace(envelope.Role))
	if err != nil {
		return err
	}
	switch role {
	case "system", "user", "assistant", "toolResult":
		_, err = runtime.manager.AppendMessage(message)
		return err
	case "custom":
		customType, decodeErr := jsonwire.UnmarshalString(bytes.TrimSpace(envelope.CustomType))
		if decodeErr != nil {
			return decodeErr
		}
		if len(envelope.Content) == 0 || bytes.Equal(bytes.TrimSpace(envelope.Content), []byte("null")) {
			envelope.Content = json.RawMessage("[]")
		}
		if len(envelope.Details) > 0 {
			_, err = runtime.manager.AppendCustomMessageEntry(customType, envelope.Content, envelope.Display, envelope.Details)
		} else {
			_, err = runtime.manager.AppendCustomMessageEntry(customType, envelope.Content, envelope.Display)
		}
		return err
	default:
		return nil
	}
}

func (runtime *SessionRuntime) prepareRetry(ctx context.Context, message *ai.AssistantMessage) (bool, error) {
	settings := runtime.settings.GetRetrySettings()
	if !runtime.autoRetryEnabled() {
		return false, nil
	}
	runtime.mu.Lock()
	runtime.retryAttempt++
	attempt := runtime.retryAttempt
	if attempt > settings.MaxRetries {
		runtime.retryAttempt--
		runtime.mu.Unlock()
		return false, nil
	}
	delay := settings.BaseDelayMS
	maximum := runtime.settings.GetMaxAgentRetryDelayMS()
	for index := 1; index < attempt && delay < maximum; index++ {
		if delay > maximum/2 {
			delay = maximum
			break
		}
		delay *= 2
	}
	if delay > maximum {
		delay = maximum
	}
	retryContext, cancel := context.WithCancel(ctx)
	runtime.retryCancel = cancel
	runtime.refreshIdleWaitLocked()
	runtime.mu.Unlock()
	errorMessage := "Unknown error"
	if message.ErrorMessage != nil {
		errorMessage = *message.ErrorMessage
	}
	runtime.emit(AutoRetryStartEvent{Attempt: attempt, MaxAttempts: settings.MaxRetries, DelayMS: delay, ErrorMessage: errorMessage})
	if err := runtime.omitRecoveryAttempt(); err != nil {
		return false, err
	}
	err := runtime.sleep(retryContext, time.Duration(delay)*time.Millisecond)
	cancel()
	runtime.mu.Lock()
	runtime.retryCancel = nil
	runtime.refreshIdleWaitLocked()
	runtime.mu.Unlock()
	if err != nil {
		finalError := "Retry cancelled"
		runtime.mu.Lock()
		runtime.retryAttempt = 0
		runtime.mu.Unlock()
		runtime.emit(AutoRetryEndEvent{Success: false, Attempt: attempt, FinalError: &finalError})
		return false, nil
	}
	return true, nil
}

func (runtime *SessionRuntime) willRetry(messages engine.AgentMessages) bool {
	settings := runtime.settings.GetRetrySettings()
	runtime.mu.Lock()
	attempt := runtime.retryAttempt
	runtime.mu.Unlock()
	if !runtime.autoRetryEnabled() || attempt >= settings.MaxRetries {
		return false
	}
	for index := len(messages) - 1; index >= 0; index-- {
		if assistant := asAssistant(messages[index]); assistant != nil {
			return runtime.isRetryable(assistant)
		}
	}
	return false
}

func (runtime *SessionRuntime) isRetryable(message *ai.AssistantMessage) bool {
	contextWindow := float64(0)
	if model := runtime.agent.Model(); model != nil {
		contextWindow = model.ContextWindow
	}
	return !ai.IsContextOverflow(message, contextWindow) && ai.IsRetryableAssistantError(message)
}

func (runtime *SessionRuntime) summarizationComplete(source, reason string) harness.CompleteFunc {
	return func(ctx context.Context, model *ai.Model, request ai.Context, options *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
		settings := runtime.settings.GetRetrySettings()
		policy := &ai.RetryPolicy{
			Enabled: settings.Enabled, MaxRetries: settings.MaxRetries, BaseDelayMS: settings.BaseDelayMS,
		}
		maximum := runtime.settings.GetMaxAgentRetryDelayMS()
		policy.MaxAgentDelayMS = &maximum
		callbacks := &ai.RetryCallbacks{
			OnRetryScheduled: func(attempt, maxAttempts int, delayMS int64, errorMessage string) error {
				runtime.emit(SummarizationRetryScheduledEvent{
					Attempt: attempt, MaxAttempts: maxAttempts, DelayMS: delayMS, ErrorMessage: errorMessage,
				})
				return nil
			},
			OnRetryAttemptStart: func() error {
				runtime.emit(SummarizationRetryAttemptStartEvent{Source: source, Reason: reason})
				return nil
			},
			OnRetryFinished: func(bool, int, *string) error {
				runtime.emit(SummarizationRetryFinishedEvent{})
				return nil
			},
		}
		return ai.RetryAssistantCall(ctx, func() (*ai.AssistantMessage, error) {
			return runtime.complete(ctx, model, request, options)
		}, policy, callbacks)
	}
}

func (runtime *SessionRuntime) checkCompaction(ctx context.Context, message *ai.AssistantMessage, skipAbortedCheck bool) (bool, error) {
	if !runtime.autoCompactionEnabled() || (skipAbortedCheck && message.StopReason == ai.StopReasonAborted) {
		return false, nil
	}
	model := runtime.agent.Model()
	if model == nil || IsUnknownModel(model) {
		return false, nil
	}
	settings := runtime.settings.GetCompactionSettingsForModel(model)
	latestTimestamp, hasLatest := runtime.manager.GetLatestCompactionTimestamp()
	if hasLatest && message.Timestamp <= parseSessionTimestamp(latestTimestamp) {
		return false, nil
	}
	sameModel := string(message.Provider) == string(model.Provider) && message.Model == model.ID
	if sameModel && ai.IsContextOverflow(message, model.ContextWindow) {
		willRetry := message.StopReason != ai.StopReasonStop
		if willRetry {
			runtime.mu.Lock()
			alreadyAttempted := runtime.overflowAttempted
			if !alreadyAttempted {
				runtime.overflowAttempted = true
			}
			runtime.mu.Unlock()
			if alreadyAttempted {
				errorMessage := "Context overflow recovery failed after one compact-and-retry attempt. Try reducing context or switching to a larger-context model."
				runtime.emitCompactionEnd(ctx, CompactionEndEvent{Reason: "overflow", ErrorMessage: &errorMessage}, false)
				return false, nil
			}
			if err := runtime.omitRecoveryAttempt(); err != nil {
				return false, err
			}
		}
		return runtime.runAutoCompaction(ctx, "overflow", willRetry)
	}
	direct := harness.CalculateContextTokens(message.Usage)
	contextTokens := direct
	if runtime.manager.HasContextEdits() {
		// The response's usage predates edits made since; estimate what the model sees now.
		contextTokens = harness.EstimateProjectedContextTokens(projectSessionEntries(runtime.manager.GetBranch())).Tokens
	} else if message.StopReason == ai.StopReasonError || direct == 0 {
		messages := runtime.agent.Messages()
		estimate := harness.EstimateContextTokens(messages)
		if estimate.LastUsageIndex == nil {
			return false, nil
		}
		if hasLatest {
			usageMessage := asAssistant(messages[*estimate.LastUsageIndex])
			if usageMessage != nil && usageMessage.Timestamp <= parseSessionTimestamp(latestTimestamp) {
				return false, nil
			}
		}
		contextTokens = estimate.Tokens
	}
	if model.ContextWindow > 0 && harness.ShouldCompact(contextTokens, model.ContextWindow, harness.CompactionSettings{
		Enabled: runtime.autoCompactionEnabled(), ReserveTokens: settings.ReserveTokens, KeepRecentTokens: settings.KeepRecentTokens,
	}) {
		return runtime.runAutoCompaction(ctx, "threshold", false)
	}
	return false, nil
}

func (runtime *SessionRuntime) runAutoCompaction(ctx context.Context, reason string, willRetry bool) (bool, error) {
	var fromExtension bool
	model := runtime.agent.StateWithoutMessages().Model
	settings := runtime.settings.GetCompactionSettingsForModel(model)
	branch := runtime.manager.GetBranch()
	preparation, err := harness.PrepareLegacyCompaction(projectSessionEntries(branch), harness.CompactionSettings{
		Enabled: runtime.autoCompactionEnabled(), ReserveTokens: settings.ReserveTokens, KeepRecentTokens: settings.KeepRecentTokens,
	})
	if preparation != nil && !hasCompactionConversation(preparation) {
		preparation = nil
	}
	if err != nil || preparation == nil {
		return false, err
	}
	compactionContext, cancel := context.WithCancel(ctx)
	runtime.mu.Lock()
	runtime.autoCompactionCancel = cancel
	runtime.refreshIdleWaitLocked()
	runtime.mu.Unlock()
	defer func() {
		cancel()
		runtime.mu.Lock()
		runtime.autoCompactionCancel = nil
		runtime.refreshIdleWaitLocked()
		runtime.mu.Unlock()
	}()
	runtime.emit(CompactionStartEvent{Reason: reason})
	if compactionContext.Err() != nil {
		runtime.emitCompactionEnd(ctx, CompactionEndEvent{Reason: reason, Aborted: true}, false)
		return false, nil
	}
	result, fromExtension, extensionCancelled := runtime.beforeExtensionCompaction(
		compactionContext, preparation, branch, nil, extensions.CompactionReason(reason), willRetry,
	)
	var compactErr error
	if extensionCancelled {
		compactErr = context.Canceled
	} else if result == nil {
		var harnessResult *harness.CompactionResult
		harnessResult, compactErr = harness.CompactProduct(compactionContext, preparation, model, runtime.summarizationComplete("compaction", reason), "", runtime.agent.StateWithoutMessages().ThinkingLevel, nil)
		result = codingCompactionResult(harnessResult)
	}
	wasCancelled := compactionContext.Err() != nil
	if compactErr == nil && wasCancelled {
		compactErr = context.Canceled
	}
	if compactErr != nil {
		if extensionCancelled || errors.Is(compactErr, context.Canceled) || wasCancelled {
			runtime.emitCompactionEnd(ctx, CompactionEndEvent{Reason: reason, Aborted: true}, fromExtension)
			return false, nil
		}
		message := "Auto-compaction failed: " + compactErr.Error()
		if reason == "overflow" {
			message = "Context overflow recovery failed: " + compactErr.Error()
		}
		runtime.emitCompactionEnd(ctx, CompactionEndEvent{Reason: reason, ErrorMessage: &message}, fromExtension)
		return false, nil
	}
	fields := sessionstore.OptionalEntryFields{Details: result.Details, HasDetails: true, Usage: result.Usage}
	if runtime.extensionState != nil {
		fields.FromHook = &fromExtension
	}
	entryID, err := runtime.manager.AppendCompaction(result.Summary, result.FirstKeptEntryID, result.TokensBefore, fields)
	if err != nil {
		message := "Auto-compaction failed: " + err.Error()
		runtime.emitCompactionEnd(ctx, CompactionEndEvent{Reason: reason, ErrorMessage: &message}, fromExtension)
		return false, err
	}
	runtime.RefreshContext()
	runtime.emitExtensionCompaction(compactionContext, entryID, fromExtension, extensions.CompactionReason(reason), willRetry)
	result.EstimatedTokensAfter = estimateAllTokens(runtime.agent.State().Messages)
	runtime.emitCompactionEnd(ctx, CompactionEndEvent{Reason: reason, Result: result, WillRetry: willRetry}, fromExtension)
	if willRetry {
		state := runtime.agent.State()
		if len(state.Messages) > 0 {
			lastAssistant := asAssistant(state.Messages[len(state.Messages)-1])
			if lastAssistant != nil && lastAssistant.StopReason == ai.StopReasonError {
				runtime.dropLastAssistant()
			}
		}
		return true, nil
	}
	return runtime.agent.HasQueuedMessages(), nil
}

// ErrCompactionCancelled is what a compaction the user or an extension stopped returns.
var ErrCompactionCancelled = errors.New("Compaction cancelled") //nolint:staticcheck // Matches upstream capitalization.

// compactNative has the session executor compact: it owns its context, so its own /compact does the
// work. The result is empty when the executor keeps the summary to itself.
func (runtime *SessionRuntime) compactNative(ctx context.Context, instructions string) (*sessionstore.CompactionResult, error) {
	before := runtime.manager.GetBranch()
	if err := runtime.SendUserMessage(ctx, ai.NewUserText(strings.TrimSpace("/compact "+instructions)), nil); err != nil {
		return nil, err
	}
	branch := runtime.manager.GetBranch()
	for index := len(branch) - 1; index >= len(before); index-- { // only what this compaction added
		message, _ := branch[index].DecodedMessage()
		if reply := asAssistant(message); reply != nil {
			if reply.StopReason == ai.StopReasonAborted {
				return nil, ErrCompactionCancelled
			}
			if reply.StopReason == ai.StopReasonError && reply.ErrorMessage != nil {
				return nil, errors.New(*reply.ErrorMessage)
			}
			break
		}
	}
	previous, latest := sessionstore.GetLatestCompactionEntry(before), sessionstore.GetLatestCompactionEntry(branch)
	if latest == nil || previous != nil && previous.ID == latest.ID {
		return &sessionstore.CompactionResult{}, nil
	}
	return &sessionstore.CompactionResult{Summary: latest.Summary, FirstKeptEntryID: latest.FirstKeptEntryID, TokensBefore: int64(latest.TokensBefore), Details: latest.Details}, nil
}

//nolint:staticcheck // User-visible compaction errors match upstream capitalization.
func (runtime *SessionRuntime) Compact(ctx context.Context, customInstructions string) (*sessionstore.CompactionResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if runtime.agent.UsesSessionLoop() {
		return runtime.compactNative(ctx, customInstructions)
	}
	defer runtime.hold()()
	if control := runtime.control.Load(); control != nil {
		finish, err := control.BeginTransition(ctx)
		if err != nil {
			return nil, err
		}
		defer finish()
	}
	var fromExtension bool
	// Compaction summarizes through the model and rewrites session history, which
	// is exactly the "call the model and persist" that disposal exists to stop.
	if err := runtime.checkLive(); err != nil {
		return nil, err
	}
	runtime.disconnectFromAgent()
	defer runtime.reconnectToAgent()
	runtime.abort(false)
	if err := runtime.WaitForIdle(ctx); err != nil {
		return nil, err
	}
	compactionContext, cancel := context.WithCancel(ctx)
	runtime.mu.Lock()
	runtime.compactionCancel = cancel
	runtime.refreshIdleWaitLocked()
	runtime.mu.Unlock()
	defer func() {
		cancel()
		runtime.mu.Lock()
		runtime.compactionCancel = nil
		runtime.refreshIdleWaitLocked()
		runtime.mu.Unlock()
	}()
	runtime.emit(CompactionStartEvent{Reason: "manual"})
	if model := runtime.agent.StateWithoutMessages().Model; model == nil || IsUnknownModel(model) {
		err := noModelSelectedError()
		message := "Compaction failed: " + err.Error()
		runtime.emitCompactionEnd(ctx, CompactionEndEvent{Reason: "manual", ErrorMessage: &message}, fromExtension)
		return nil, err
	}
	model := runtime.agent.StateWithoutMessages().Model
	settings := runtime.settings.GetCompactionSettingsForModel(model)
	branch := runtime.manager.GetBranch()
	preparation, err := harness.PrepareLegacyCompaction(projectSessionEntries(branch), harness.CompactionSettings{
		Enabled: settings.Enabled, ReserveTokens: settings.ReserveTokens, KeepRecentTokens: settings.KeepRecentTokens,
	})
	if preparation != nil && !hasCompactionConversation(preparation) {
		preparation = nil
	}
	if err != nil || preparation == nil {
		if err == nil {
			if len(branch) > 0 && branch[len(branch)-1].Type == "compaction" {
				err = errors.New("Already compacted")
			} else {
				err = errors.New("Nothing to compact (session too small)")
			}
		}
		message := "Compaction failed: " + err.Error()
		runtime.emitCompactionEnd(ctx, CompactionEndEvent{Reason: "manual", ErrorMessage: &message}, fromExtension)
		return nil, err
	}
	var customInstructionsValue *string
	if customInstructions != "" {
		customInstructionsValue = &customInstructions
	}
	result, fromExtension, extensionCancelled := runtime.beforeExtensionCompaction(
		compactionContext, preparation, branch, customInstructionsValue, extensions.CompactionManual, false,
	)
	if extensionCancelled {
		err = ErrCompactionCancelled
	} else if result == nil {
		var harnessResult *harness.CompactionResult
		harnessResult, err = harness.CompactProduct(compactionContext, preparation, model, runtime.summarizationComplete("compaction", "manual"), customInstructions, runtime.agent.StateWithoutMessages().ThinkingLevel, nil)
		result = codingCompactionResult(harnessResult)
	}
	if err == nil && compactionContext.Err() != nil {
		runtime.emitCompactionEnd(ctx, CompactionEndEvent{Reason: "manual", Aborted: true}, fromExtension)
		return nil, ErrCompactionCancelled
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || compactionContext.Err() != nil || errors.Is(err, ErrCompactionCancelled) {
			runtime.emitCompactionEnd(ctx, CompactionEndEvent{Reason: "manual", Aborted: true}, fromExtension)
			return nil, err
		}
		message := "Compaction failed: " + err.Error()
		runtime.emitCompactionEnd(ctx, CompactionEndEvent{Reason: "manual", ErrorMessage: &message}, fromExtension)
		return nil, err
	}
	fields := sessionstore.OptionalEntryFields{Details: result.Details, HasDetails: true, Usage: result.Usage}
	if runtime.extensionState != nil {
		fields.FromHook = &fromExtension
	}
	entryID, err := runtime.manager.AppendCompaction(result.Summary, result.FirstKeptEntryID, result.TokensBefore, fields)
	if err != nil {
		message := "Compaction failed: " + err.Error()
		runtime.emitCompactionEnd(ctx, CompactionEndEvent{Reason: "manual", ErrorMessage: &message}, fromExtension)
		return nil, err
	}
	runtime.RefreshContext()
	runtime.emitExtensionCompaction(compactionContext, entryID, fromExtension, extensions.CompactionManual, false)
	result.EstimatedTokensAfter = estimateAllTokens(runtime.agent.State().Messages)
	runtime.emitCompactionEnd(ctx, CompactionEndEvent{Reason: "manual", Result: result}, fromExtension)
	return result, nil
}

func hasCompactionConversation(preparation *harness.CompactionPreparation) bool {
	for _, messages := range []engine.AgentMessages{preparation.MessagesToSummarize, preparation.TurnPrefixMessages} {
		for _, message := range messages {
			if _, system := message.(*ai.SystemMessage); !system {
				return true
			}
		}
	}
	return false
}

func (runtime *SessionRuntime) beforeExtensionCompaction(
	ctx context.Context,
	preparation *harness.CompactionPreparation,
	branch []sessionstore.SessionEntry,
	customInstructions *string,
	reason extensions.CompactionReason,
	willRetry bool,
) (*sessionstore.CompactionResult, bool, bool) {
	state := runtime.extensionState
	if state == nil || state.runner == nil || !state.runner.HasHandlers(extensions.EventSessionBeforeCompact) {
		return nil, false, false
	}
	raw := state.runner.Emit(ctx, extensions.SessionBeforeCompactEvent{
		Preparation: *preparation, BranchEntries: branch, CustomInstructions: customInstructions,
		Reason: reason, WillRetry: willRetry, Signal: ctx,
	})
	var result *extensions.SessionBeforeCompactResult
	switch value := raw.(type) {
	case extensions.SessionBeforeCompactResult:
		result = &value
	case *extensions.SessionBeforeCompactResult:
		result = value
	}
	if result == nil {
		return nil, false, false
	}
	if result.Cancel {
		return nil, false, true
	}
	if result.Compaction == nil {
		return nil, false, false
	}
	copy := *result.Compaction
	return &copy, true, false
}

func codingCompactionResult(result *harness.CompactionResult) *sessionstore.CompactionResult {
	if result == nil {
		return nil
	}
	return &sessionstore.CompactionResult{
		Summary: result.Summary, FirstKeptEntryID: result.FirstKeptEntryID,
		TokensBefore: result.TokensBefore, Usage: result.Usage, Details: result.Details,
	}
}

func (runtime *SessionRuntime) emitExtensionCompaction(
	ctx context.Context,
	entryID string,
	fromExtension bool,
	reason extensions.CompactionReason,
	willRetry bool,
) {
	state := runtime.extensionState
	if state == nil || state.runner == nil || !state.runner.HasHandlers(extensions.EventSessionCompact) {
		return
	}
	entry := runtime.manager.GetEntry(entryID)
	if entry == nil {
		return
	}
	state.runner.Emit(ctx, extensions.SessionCompactEvent{
		CompactionEntry: *entry, FromExtension: fromExtension, Reason: reason, WillRetry: willRetry,
	})
}

func (runtime *SessionRuntime) GetContextUsage() *harness.ContextUsage {
	if runtime.contextUsage != nil {
		return runtime.contextUsage()
	}
	return runtime.EstimateContextUsage()
}

// EstimateContextUsage is Orb's own reading of the context, from the session's
// usage records; an executor that reports its own context falls back to it.
func (runtime *SessionRuntime) EstimateContextUsage() *harness.ContextUsage {
	model := runtime.agent.Model()
	if model == nil || model.ContextWindow <= 0 {
		return nil
	}
	branch := runtime.manager.GetBranch()
	if latest := sessionstore.GetLatestCompactionEntry(branch); latest != nil {
		compactionIndex := -1
		for index := range branch {
			if branch[index].ID == latest.ID {
				compactionIndex = index
			}
		}
		hasUsage := false
		for index := len(branch) - 1; index > compactionIndex; index-- {
			if branch[index].Type != "message" {
				continue
			}
			message, _ := branch[index].DecodedMessage()
			if assistant := asAssistant(message); assistant != nil && assistant.StopReason != ai.StopReasonAborted && assistant.StopReason != ai.StopReasonError && harness.CalculateContextTokens(assistant.Usage) > 0 {
				hasUsage = true
				break
			}
		}
		if !hasUsage {
			return &harness.ContextUsage{ContextWindow: model.ContextWindow}
		}
	}
	estimate := harness.EstimateProjectedContextTokens(projectSessionEntries(branch))
	tokens := estimate.Tokens
	percent := float64(tokens) / model.ContextWindow * 100
	return &harness.ContextUsage{Tokens: &tokens, ContextWindow: model.ContextWindow, Percent: &percent}
}

// TreeNavigationTarget is where navigating the tree to entry moves the leaf: a user or custom message
// moves it to its parent (nil for the root) and returns its text for the editor; any other entry
// becomes the leaf.
func TreeNavigationTarget(entry sessionstore.SessionEntry) (*string, string) {
	switch entry.Type {
	case "message":
		var envelope struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(entry.Message, &envelope) == nil && envelope.Role == "user" {
			return entry.ParentID, decodeUserContentText(envelope.Content)
		}
	case "custom_message":
		return entry.ParentID, decodeUserContentText(entry.Content)
	}
	return &entry.ID, ""
}

//nolint:staticcheck // SessionError text matches upstream capitalization.
func (runtime *SessionRuntime) NavigateTree(ctx context.Context, targetID string, options NavigateTreeOptions) (NavigateTreeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if control := runtime.control.Load(); control != nil {
		finish, err := control.BeginTransition(ctx)
		if err != nil {
			return NavigateTreeResult{}, err
		}
		defer finish()
	}
	branchContext, cancel := context.WithCancel(ctx)
	runtime.mu.Lock()
	idle := runtime.idleLocked() && runtime.promptPreflights == 0
	if idle {
		runtime.branchCancel = cancel
		runtime.refreshIdleWaitLocked()
	}
	runtime.mu.Unlock()
	if !idle {
		cancel()
		return NavigateTreeResult{}, errors.New("Wait for the current response to finish before navigating the session tree.")
	}
	release := sync.OnceFunc(func() {
		runtime.mu.Lock()
		runtime.branchCancel = nil
		runtime.refreshIdleWaitLocked()
		runtime.mu.Unlock()
	})
	defer func() {
		cancel()
		release()
	}()
	oldLeaf := runtime.manager.GetLeafID()
	target := runtime.manager.GetEntry(targetID)
	if target == nil {
		return NavigateTreeResult{}, fmt.Errorf("Entry %s not found", targetID)
	}
	newLeaf, editorText := TreeNavigationTarget(*target)
	// A user or custom message at the leaf moves it to the parent; only an entry that stays the leaf is a no-op.
	if oldLeaf != nil && *oldLeaf == targetID && newLeaf != nil && *newLeaf == targetID {
		return NavigateTreeResult{}, nil
	}
	entries := runtime.manager.GetEntries()
	// A selected user or custom message leaves the context, so it is summarized with the branch.
	collected, err := harness.CollectEntriesForBranchSummary(projectSessionEntries(entries), oldLeaf, newLeaf)
	if err != nil {
		return NavigateTreeResult{}, err
	}
	// Only the context edits on the branch being left apply to it, not a sibling branch's (upstream #11680).
	onBranch := make([]sessionstore.SessionEntry, 0, len(collected.Entries))
	for _, entry := range entries {
		if slices.ContainsFunc(collected.Entries, func(kept harness.SessionEntry) bool { return kept.ID == entry.ID }) {
			onBranch = append(onBranch, entry)
		}
	}
	collected.Entries = projectSessionEntries(onBranch)

	var summary string
	var details any = harness.BranchSummaryDetails{}
	var summaryUsage *ai.Usage
	fromExtension := false
	customInstructions := options.CustomInstructions
	replaceInstructions := options.ReplaceInstructions
	label := options.Label
	if state := runtime.extensionState; state != nil && state.runner != nil && state.runner.HasHandlers(extensions.EventSessionBeforeTree) {
		entriesByID := make(map[string]sessionstore.SessionEntry, len(entries))
		for _, entry := range entries {
			entriesByID[entry.ID] = entry
		}
		entriesToSummarize := make([]sessionstore.SessionEntry, 0, len(collected.Entries))
		for _, entry := range collected.Entries {
			entriesToSummarize = append(entriesToSummarize, entriesByID[entry.ID])
		}
		var customInstructionsValue *string
		if customInstructions != "" {
			customInstructionsValue = &customInstructions
		}
		var labelValue *string
		if label != "" {
			labelValue = &label
		}
		raw := state.runner.Emit(branchContext, extensions.SessionBeforeTreeEvent{
			Preparation: extensions.TreePreparation{
				TargetID: targetID, OldLeafID: oldLeaf, CommonAncestorID: collected.CommonAncestorID,
				EntriesToSummarize: entriesToSummarize, UserWantsSummary: options.Summarize,
				CustomInstructions: customInstructionsValue, ReplaceInstructions: replaceInstructions, Label: labelValue,
			},
			Signal: branchContext,
		})
		var hookResult *extensions.SessionBeforeTreeResult
		switch value := raw.(type) {
		case extensions.SessionBeforeTreeResult:
			hookResult = &value
		case *extensions.SessionBeforeTreeResult:
			hookResult = value
		}
		if hookResult != nil {
			if hookResult.Cancel {
				return NavigateTreeResult{Cancelled: true}, nil
			}
			if hookResult.Summary != nil && options.Summarize {
				summary = hookResult.Summary.Summary
				details = hookResult.Summary.Details
				summaryUsage = hookResult.Summary.Usage
				fromExtension = true
			}
			if hookResult.CustomInstructions != nil {
				customInstructions = *hookResult.CustomInstructions
			}
			if hookResult.ReplaceInstructions != nil {
				replaceInstructions = *hookResult.ReplaceInstructions
			}
			if hookResult.Label != nil {
				label = *hookResult.Label
			}
		}
	}
	if options.Summarize && len(collected.Entries) > 0 && !fromExtension {
		settings := runtime.settings.GetBranchSummarySettings()
		result, summaryErr := harness.GenerateProductBranchSummary(branchContext, collected.Entries, harness.GenerateBranchSummaryOptions{
			Model: runtime.agent.StateWithoutMessages().Model, Complete: runtime.summarizationComplete("branchSummary", ""),
			CustomInstructions: customInstructions, ReplaceInstructions: replaceInstructions,
			ReserveTokens: &settings.ReserveTokens, ThinkingLevel: runtime.agent.StateWithoutMessages().ThinkingLevel,
		})
		if summaryErr != nil {
			if errors.Is(summaryErr, context.Canceled) || branchContext.Err() != nil {
				return NavigateTreeResult{Cancelled: true, Aborted: true}, nil
			}
			return NavigateTreeResult{}, summaryErr
		}
		summary = result.Summary
		summaryUsage = result.Usage
		details = harness.BranchSummaryDetails{ReadFiles: result.ReadFiles, ModifiedFiles: result.ModifiedFiles}
	}

	var summaryEntry *sessionstore.SessionEntry
	if summary != "" {
		fields := sessionstore.OptionalEntryFields{Details: details, HasDetails: true, Usage: summaryUsage}
		if runtime.extensionState != nil {
			fields.FromHook = &fromExtension
		}
		summaryID, branchErr := runtime.manager.BranchWithSummary(newLeaf, summary, fields)
		if branchErr != nil {
			return NavigateTreeResult{}, branchErr
		}
		summaryEntry = runtime.manager.GetEntry(summaryID)
		if label != "" {
			if _, labelErr := runtime.manager.AppendLabelChange(summaryID, &label); labelErr != nil {
				return NavigateTreeResult{}, labelErr
			}
		}
	} else if newLeaf == nil {
		runtime.manager.ResetLeaf()
	} else if err := runtime.manager.Branch(*newLeaf); err != nil {
		return NavigateTreeResult{}, err
	}
	if label != "" && summary == "" {
		if _, err := runtime.manager.AppendLabelChange(targetID, &label); err != nil {
			return NavigateTreeResult{}, err
		}
	}
	runtime.RefreshContext()
	runtime.restoreBranchTools()
	// The selected context is installed; session_tree handlers may prompt or navigate again.
	release()
	if state := runtime.extensionState; state != nil && state.runner != nil && state.runner.HasHandlers(extensions.EventSessionTree) {
		var fromExtensionValue *bool
		if summary != "" {
			fromExtensionValue = &fromExtension
		}
		state.runner.Emit(branchContext, extensions.SessionTreeEvent{
			NewLeafID: runtime.manager.GetLeafID(), OldLeafID: oldLeaf, SummaryEntry: summaryEntry, FromExtension: fromExtensionValue,
		})
	}
	return NavigateTreeResult{EditorText: editorText, SummaryEntry: summaryEntry}, nil
}

func (runtime *SessionRuntime) emitQueueUpdate() {
	runtime.mu.Lock()
	event := QueueUpdateEvent{Steering: append([]string{}, runtime.steering...), FollowUp: append([]string{}, runtime.followUps...)}
	runtime.mu.Unlock()
	runtime.emit(event)
}

func (runtime *SessionRuntime) emit(event any) {
	runtime.mu.Lock()
	listeners := make([]func(any), 0, len(runtime.listeners))
	for _, entry := range runtime.listeners {
		listeners = append(listeners, entry.listener)
	}
	runtime.mu.Unlock()
	for _, listener := range listeners {
		listener(event)
	}
}

func (runtime *SessionRuntime) disconnectFromAgent() {
	runtime.mu.Lock()
	unsubscribe := runtime.unsubscribeAgent
	runtime.unsubscribeAgent = nil
	runtime.mu.Unlock()
	if unsubscribe != nil {
		unsubscribe()
	}
}

func (runtime *SessionRuntime) reconnectToAgent() {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if runtime.unsubscribeAgent == nil {
		runtime.unsubscribeAgent = runtime.agent.Subscribe(runtime.handleAgentEvent)
	}
}

func (runtime *SessionRuntime) beginRun(run *sessionRun) bool {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if runtime.blockedLocked(run) {
		return false
	}
	runtime.forgetWaitingLocked(run)
	runtime.activeRuns = 1
	runtime.runAborted = run.aborted
	runtime.activityOutcome = "completed"
	runtime.refreshIdleWaitLocked()
	return true
}

func (runtime *SessionRuntime) takeLastAssistant() *ai.AssistantMessage {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	message := runtime.lastAssistant
	runtime.lastAssistant = nil
	return message
}

func (runtime *SessionRuntime) dropLastAssistant() {
	state := runtime.agent.State()
	if len(state.Messages) > 0 && asAssistant(state.Messages[len(state.Messages)-1]) != nil {
		runtime.footerMu.Lock()
		runtime.agent.SetMessages(state.Messages[:len(state.Messages)-1])
		runtime.footerRevision = 0
		runtime.footerMu.Unlock()
	}
}

// omitRecoveryAttempt keeps a failed attempt in raw history while durably
// omitting it from model context: the branch's trailing assistant response and
// the tool results after it each get a context_edit, announced as appended
// entries.
func (runtime *SessionRuntime) omitRecoveryAttempt() error {
	assistantID, toolResultIDs := runtime.trailingTurnEntryIDs()
	if assistantID == "" {
		runtime.dropLastAssistant()
		return nil
	}
	for _, targetID := range append([]string{assistantID}, toolResultIDs...) {
		entryID, err := runtime.manager.AppendContextEdit(targetID, nil)
		if err != nil {
			return err
		}
		if entry := runtime.manager.GetEntry(entryID); entry != nil {
			runtime.emit(EntryAppendedEvent{Entry: *entry})
		}
	}
	runtime.RefreshContext()
	return nil
}

// RefreshContext rebuilds the agent's messages from the session, the
// canonical provider context, after the session was changed directly (a
// host setup callback, an append through the session manager).
func (runtime *SessionRuntime) RefreshContext() {
	messages := runtime.sessionMessages()
	runtime.footerMu.Lock()
	runtime.agent.SetMessages(messages)
	runtime.footerRevision = 0
	runtime.footerMu.Unlock()
}

// trailingTurnEntryIDs returns the entries of the branch's latest turn: its
// assistant message and the tool results after it, or "" when the branch does
// not end with a turn.
func (runtime *SessionRuntime) trailingTurnEntryIDs() (string, []string) {
	branch := runtime.manager.GetBranch()
	var toolResults []string
	for index := len(branch) - 1; index >= 0; index-- {
		if branch[index].Type != "message" {
			continue
		}
		switch jsonwire.MessageRole(branch[index].Message) {
		case "toolResult":
			toolResults = append([]string{branch[index].ID}, toolResults...)
		case "assistant":
			return branch[index].ID, toolResults
		default:
			return "", nil
		}
	}
	return "", nil
}

// sessionMessages is the session's context projection, decoded once per entry
// and shared: the messages must not be modified.
func (runtime *SessionRuntime) sessionMessages() engine.AgentMessages {
	return runtime.manager.ContextMessages()
}

// projectSessionEntries converts a branch for compaction, with its context
// edits applied.
func projectSessionEntries(entries []sessionstore.SessionEntry) []harness.SessionEntry {
	edited, omitted := sessionstore.ApplyContextEdits(entries)
	projected := make([]harness.SessionEntry, 0, len(edited))
	for _, entry := range edited {
		fromHook := entry.FromHook != nil && *entry.FromHook
		var content any
		if len(entry.Content) > 0 {
			_ = json.Unmarshal(entry.Content, &content)
		}
		var details any
		if len(entry.Details) > 0 {
			_ = json.Unmarshal(entry.Details, &details)
		}
		var message engine.AgentMessage
		if len(entry.Message) > 0 {
			if decoded, err := entry.DecodedMessage(); err == nil {
				message = decoded
			} else {
				message = entry.Message
			}
		}
		projected = append(projected, harness.SessionEntry{
			Type: entry.Type, ID: entry.ID, ParentID: entry.ParentID, Timestamp: entry.Timestamp,
			Message: message, Summary: entry.Summary,
			FirstKeptEntryID: entry.FirstKeptEntryID, TokensBefore: entry.TokensBefore,
			Details: details, Usage: entry.Usage, FromHook: fromHook, FromID: entry.FromID,
			CustomType: entry.CustomType, Content: content, Display: entry.Display,
			Omitted: omitted[entry.ID], TargetID: entry.TargetID,
			Replaces: entry.Type == "context_edit" && len(entry.Replacement) > 0 && string(entry.Replacement) != "null",
		})
	}
	return projected
}

func decodeSessionMessage(raw json.RawMessage) engine.AgentMessage {
	if len(raw) == 0 {
		return nil
	}
	if message, err := ai.UnmarshalMessage(raw); err == nil {
		return message
	}
	return append(json.RawMessage(nil), raw...)
}

func asAssistant(message engine.AgentMessage) *ai.AssistantMessage {
	switch typed := message.(type) {
	case *ai.AssistantMessage:
		copy := *typed
		return &copy
	case ai.AssistantMessage:
		copy := typed
		return &copy
	case json.RawMessage:
		if jsonwire.MessageRole(typed) == "assistant" {
			var assistant ai.AssistantMessage
			if json.Unmarshal(typed, &assistant) == nil {
				return &assistant
			}
		}
	}
	return nil
}

// userMessage builds a prompt message, normalizing attached images to the
// model's limits; images that cannot be processed become notes in the text.
func (runtime *SessionRuntime) userMessage(text string, images []*ai.ImageContent) *ai.UserMessage {
	autoResize := runtime.settings.GetImageAutoResize()
	resize := tools.ModelResizeOptions(runtime.agent.Model())
	normalized := make([]*ai.ImageContent, 0, len(images))
	var hints []string
	for _, image := range images {
		if image == nil {
			continue
		}
		data, err := base64.StdEncoding.DecodeString(image.Data)
		if err != nil {
			normalized = append(normalized, image)
			continue
		}
		processed := tools.ProcessImage(data, image.MimeType, &tools.ProcessImageOptions{AutoResizeImages: &autoResize, ResizeOptions: resize})
		if !processed.OK {
			hints = append(hints, processed.Message)
			continue
		}
		normalized = append(normalized, &ai.ImageContent{Data: processed.Data, MimeType: processed.MimeType})
		hints = append(hints, processed.Hints...)
	}
	if len(hints) > 0 {
		text += "\n\n" + strings.Join(hints, "\n")
	}
	return userMessageWithImagesAt(text, normalized, runtime.clock())
}

func userMessageWithImagesAt(text string, images []*ai.ImageContent, timestamp int64) *ai.UserMessage {
	blocks := ai.UserContentBlocks{&ai.TextContent{Text: text}}
	for _, image := range images {
		if image != nil {
			copy := *image
			blocks = append(blocks, &copy)
		}
	}
	return &ai.UserMessage{Content: ai.NewUserContent(blocks...), Timestamp: timestamp}
}

func userMessageText(message engine.AgentMessage) string {
	user, ok := message.(*ai.UserMessage)
	if !ok {
		return ""
	}
	if user.Content.Text != nil {
		return *user.Content.Text
	}
	return ai.ContentText(user.Content.Blocks, "")
}

func decodeUserContentText(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	if trimmed[0] == '"' {
		text, _ := jsonwire.UnmarshalString(trimmed)
		return text
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(trimmed, &blocks) != nil {
		return ""
	}
	var result bytes.Buffer
	for _, block := range blocks {
		if block.Type == "text" {
			result.WriteString(block.Text)
		}
	}
	return result.String()
}

func estimateAllTokens(messages engine.AgentMessages) int64 {
	var total int64
	for _, message := range messages {
		total += harness.EstimateTokens(message)
	}
	return total
}

func parseSessionTimestamp(value string) int64 {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return 0
	}
	return parsed.UnixMilli()
}

func (runtime *SessionRuntime) String() string {
	return fmt.Sprintf("SessionRuntime(%s)", runtime.manager.GetSessionID())
}

func (runtime *SessionRuntime) refreshIdleWaitLocked() {
	active := runtime.busyLocked()
	if active && runtime.idleWait == nil {
		runtime.idleWait = make(chan struct{})
	}
	if !active && runtime.idleWait != nil {
		close(runtime.idleWait)
		runtime.idleWait = nil
	}
}

func (runtime *SessionRuntime) emitCompactionEnd(ctx context.Context, event CompactionEndEvent, fromExtension bool) {
	runtime.emit(event)
	if event.Aborted || event.ErrorMessage != nil {
		if state := runtime.extensionState; state != nil && state.runner.HasHandlers(extensions.EventSessionCompactFailed) {
			state.runner.Emit(ctx, extensions.SessionCompactFailedEvent{Reason: extensions.CompactionReason(event.Reason), ErrorMessage: event.ErrorMessage, Aborted: event.Aborted, WillRetry: event.WillRetry, FromExtension: fromExtension})
		}
	}
}

// ObserveState provides an atomic initial engine snapshot and bounded event
// callback. Callbacks have the same restrictions as engine.Agent.Observe.
func (runtime *SessionRuntime) ObserveState(initialize func(engine.AgentState), event func(engine.AgentEvent)) func() {
	return runtime.agent.Observe(initialize, event)
}
