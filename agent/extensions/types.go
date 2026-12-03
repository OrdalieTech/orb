package extensions

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/agent/tools"
	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/internal/jsonwire"
)

// InputHandler routes extension questions through an attached runtime controller.
type InputHandler func(context.Context, string, []string) (string, error)
type inputHandlerKey struct{}

func WithInputHandler(ctx context.Context, handler InputHandler) context.Context {
	return context.WithValue(ctx, inputHandlerKey{}, handler)
}

func InputHandlerFromContext(ctx context.Context) InputHandler {
	handler, _ := ctx.Value(inputHandlerKey{}).(InputHandler)
	return handler
}

type Mode string

const (
	ModeTUI   Mode = "tui"
	ModeRPC   Mode = "rpc"
	ModeJSON  Mode = "json"
	ModePrint Mode = "print"
)

type EventType string

const (
	EventProjectTrust          EventType = "project_trust"
	EventResourcesDiscover     EventType = "resources_discover"
	EventSessionStart          EventType = "session_start"
	EventSessionInfoChanged    EventType = "session_info_changed"
	EventSessionBeforeSwitch   EventType = "session_before_switch"
	EventSessionBeforeFork     EventType = "session_before_fork"
	EventSessionBeforeCompact  EventType = "session_before_compact"
	EventSessionCompact        EventType = "session_compact"
	EventSessionCompactFailed  EventType = "session_compact_failed"
	EventSessionShutdown       EventType = "session_shutdown"
	EventSessionBeforeTree     EventType = "session_before_tree"
	EventSessionTree           EventType = "session_tree"
	EventContext               EventType = "context"
	EventContextWithSystem     EventType = "context_with_system"
	EventBeforeProviderRequest EventType = "before_provider_request"
	EventBeforeProviderHeaders EventType = "before_provider_headers"
	EventAfterProviderResponse EventType = "after_provider_response"
	EventProviderStreamEvent   EventType = "provider_stream_event"
	EventBeforeAgentStart      EventType = "before_agent_start"
	EventAgentStart            EventType = "agent_start"
	EventAgentEnd              EventType = "agent_end"
	EventAgentBeforeSettle     EventType = "agent_before_settle"
	EventAgentSettled          EventType = "agent_settled"
	EventUIPromptStart         EventType = "ui_prompt_start"
	EventUIPromptEnd           EventType = "ui_prompt_end"
	EventTurnStart             EventType = "turn_start"
	EventTurnEnd               EventType = "turn_end"
	EventMessageStart          EventType = "message_start"
	EventMessageUpdate         EventType = "message_update"
	EventMessageEnd            EventType = "message_end"
	EventToolExecutionStart    EventType = "tool_execution_start"
	EventToolExecutionUpdate   EventType = "tool_execution_update"
	EventToolExecutionEnd      EventType = "tool_execution_end"
	EventModelSelect           EventType = "model_select"
	EventThinkingLevelSelect   EventType = "thinking_level_select"
	EventToolCall              EventType = "tool_call"
	EventToolResult            EventType = "tool_result"
	EventUserBash              EventType = "user_bash"
	EventInput                 EventType = "input"
)

type Event interface {
	Type() EventType
}

type Handler func(context.Context, Event, Context) (any, error)

type Factory func(API) error

type ProjectTrustDecision string

const (
	ProjectTrustYes       ProjectTrustDecision = "yes"
	ProjectTrustNo        ProjectTrustDecision = "no"
	ProjectTrustUndecided ProjectTrustDecision = "undecided"
)

type ProjectTrustEvent struct{ CWD string }

func (ProjectTrustEvent) Type() EventType { return EventProjectTrust }

type ProjectTrustResult struct {
	Trusted  ProjectTrustDecision `json:"trusted"`
	Remember bool                 `json:"remember,omitempty"`
}

type ProjectTrustContext interface {
	CWD() string
	Mode() Mode
	HasUI() bool
	UI() TrustUI
}

type ResourcesDiscoverReason string

const (
	ResourcesDiscoverStartup ResourcesDiscoverReason = "startup"
	ResourcesDiscoverReload  ResourcesDiscoverReason = "reload"
)

type ResourcesDiscoverEvent struct {
	CWD    string
	Reason ResourcesDiscoverReason
}

func (ResourcesDiscoverEvent) Type() EventType { return EventResourcesDiscover }

type ResourcesDiscoverResult struct {
	SkillPaths  []string `json:"skillPaths,omitempty"`
	PromptPaths []string `json:"promptPaths,omitempty"`
	ThemePaths  []string `json:"themePaths,omitempty"`
}

type DiscoveredPath struct {
	Path          string `json:"path"`
	ExtensionPath string `json:"extensionPath"`
}

type DiscoveredResources struct {
	SkillPaths  []DiscoveredPath `json:"skillPaths"`
	PromptPaths []DiscoveredPath `json:"promptPaths"`
	ThemePaths  []DiscoveredPath `json:"themePaths"`
}

type SessionStartReason string

const (
	SessionStartStartup SessionStartReason = "startup"
	SessionStartReload  SessionStartReason = "reload"
	SessionStartNew     SessionStartReason = "new"
	SessionStartResume  SessionStartReason = "resume"
	SessionStartFork    SessionStartReason = "fork"
)

type SessionStartEvent struct {
	Reason              SessionStartReason
	PreviousSessionFile *string
}

func (SessionStartEvent) Type() EventType { return EventSessionStart }

type SessionInfoChangedEvent struct{ Name *string }

func (SessionInfoChangedEvent) Type() EventType { return EventSessionInfoChanged }

type SessionSwitchReason string

const (
	SessionSwitchNew    SessionSwitchReason = "new"
	SessionSwitchResume SessionSwitchReason = "resume"
)

type SessionBeforeSwitchEvent struct {
	Reason            SessionSwitchReason
	TargetSessionFile *string
}

func (SessionBeforeSwitchEvent) Type() EventType { return EventSessionBeforeSwitch }

type ForkPosition string

const (
	ForkBefore ForkPosition = "before"
	ForkAt     ForkPosition = "at"
)

type SessionBeforeForkEvent struct {
	EntryID  string
	Position ForkPosition
}

func (SessionBeforeForkEvent) Type() EventType { return EventSessionBeforeFork }

type CompactionReason string

const (
	CompactionManual    CompactionReason = "manual"
	CompactionThreshold CompactionReason = "threshold"
	CompactionOverflow  CompactionReason = "overflow"
)

type SessionBeforeCompactEvent struct {
	Preparation        harness.CompactionPreparation
	BranchEntries      []session.SessionEntry
	CustomInstructions *string
	Reason             CompactionReason
	WillRetry          bool
	Signal             context.Context
}

func (SessionBeforeCompactEvent) Type() EventType { return EventSessionBeforeCompact }

type SessionCompactEvent struct {
	CompactionEntry session.SessionEntry
	FromExtension   bool
	Reason          CompactionReason
	WillRetry       bool
}

func (SessionCompactEvent) Type() EventType { return EventSessionCompact }

type SessionCompactFailedEvent struct {
	Reason        CompactionReason
	ErrorMessage  *string `json:"errorMessage,omitempty"`
	Aborted       bool
	WillRetry     bool
	FromExtension bool
}

func (SessionCompactFailedEvent) Type() EventType { return EventSessionCompactFailed }

type UIPromptKind string

const (
	UIPromptSelect  UIPromptKind = "select"
	UIPromptConfirm UIPromptKind = "confirm"
	UIPromptInput   UIPromptKind = "input"
	UIPromptEditor  UIPromptKind = "editor"
	UIPromptCustom  UIPromptKind = "custom"
)

type UIPromptStartEvent struct {
	Reason string
	Kind   UIPromptKind
	Title  *string `json:"title,omitempty"`
}

func (UIPromptStartEvent) Type() EventType { return EventUIPromptStart }

type UIPromptEndEvent UIPromptStartEvent

func (UIPromptEndEvent) Type() EventType { return EventUIPromptEnd }

type SessionShutdownReason string

const (
	SessionShutdownQuit   SessionShutdownReason = "quit"
	SessionShutdownReload SessionShutdownReason = "reload"
	SessionShutdownNew    SessionShutdownReason = "new"
	SessionShutdownResume SessionShutdownReason = "resume"
	SessionShutdownFork   SessionShutdownReason = "fork"
)

type SessionShutdownEvent struct {
	Reason            SessionShutdownReason
	TargetSessionFile *string
}

func (SessionShutdownEvent) Type() EventType { return EventSessionShutdown }

type TreePreparation struct {
	TargetID            string
	OldLeafID           *string
	CommonAncestorID    *string
	EntriesToSummarize  []session.SessionEntry
	UserWantsSummary    bool
	CustomInstructions  *string
	ReplaceInstructions bool
	Label               *string
}

type SessionBeforeTreeEvent struct {
	Preparation TreePreparation
	Signal      context.Context
}

func (SessionBeforeTreeEvent) Type() EventType { return EventSessionBeforeTree }

type SessionTreeEvent struct {
	NewLeafID     *string
	OldLeafID     *string
	SummaryEntry  *session.SessionEntry
	FromExtension *bool
}

func (SessionTreeEvent) Type() EventType { return EventSessionTree }

// ContextEvent carries the conversation without system messages; the prompt
// and tool state are restored after each handler.
type ContextEvent struct{ Messages engine.AgentMessages }

func (ContextEvent) Type() EventType { return EventContext }

// ContextWithSystemEvent runs after every context handler on the full
// transcript, system messages included; its result is sent as returned.
type ContextWithSystemEvent struct{ Messages engine.AgentMessages }

func (ContextWithSystemEvent) Type() EventType { return EventContextWithSystem }

type ContextResult struct{ Messages engine.AgentMessages }

type BeforeProviderRequestEvent struct{ Payload any }

func (BeforeProviderRequestEvent) Type() EventType { return EventBeforeProviderRequest }

// ProviderRequestResult distinguishes an unchanged payload from an explicit nil replacement.
type ProviderRequestResult struct {
	Payload any
	Replace bool
}

// ProviderStreamEvent carries a parsed provider stream event before
// normalization. It is notification-only and must be treated as read-only.
type ProviderStreamEvent struct {
	Provider ai.ProviderID
	API      ai.API
	Model    string
	Data     json.RawMessage
}

func (ProviderStreamEvent) Type() EventType { return EventProviderStreamEvent }

type BeforeProviderHeadersEvent struct{ Headers ai.ProviderHeaders }

func (BeforeProviderHeadersEvent) Type() EventType { return EventBeforeProviderHeaders }

type AfterProviderResponseEvent struct {
	Status  int
	Headers map[string]string
}

func (AfterProviderResponseEvent) Type() EventType { return EventAfterProviderResponse }

type ContextFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type Skill struct {
	Name                   string     `json:"name"`
	Description            string     `json:"description"`
	FilePath               string     `json:"filePath"`
	BaseDir                string     `json:"baseDir"`
	SourceInfo             SourceInfo `json:"sourceInfo"`
	DisableModelInvocation bool       `json:"disableModelInvocation"`
}

type SystemPromptOptions struct {
	CustomPrompt       *string             `json:"customPrompt,omitempty"`
	ForceSystemPrompt  *string             `json:"forceSystemPrompt,omitempty"`
	SelectedTools      []string            `json:"selectedTools"`
	HiddenTools        []string            `json:"hiddenTools"`
	ToolSnippets       map[string]string   `json:"toolSnippets"`
	ToolGuidelines     map[string][]string `json:"toolGuidelines"`
	PromptGuidelines   []string            `json:"promptGuidelines"`
	AppendSystemPrompt *string             `json:"appendSystemPrompt"`
	Sections           map[string]string   `json:"sections"`
	CWD                string              `json:"cwd"`
	ContextFiles       []ContextFile       `json:"contextFiles"`
	Skills             []Skill             `json:"skills"`
}

type BeforeAgentStartEvent struct {
	// MessageType is "user" for a prompt (Prompt, Images) and "custom" for a run an
	// extension's message started (Message, no Prompt), as upstream 1.2.0.
	MessageType         string
	Prompt              string
	Images              []*ai.ImageContent
	Message             *CustomMessage
	SystemPrompt        string
	SystemPromptOptions SystemPromptOptions
}

func (BeforeAgentStartEvent) Type() EventType { return EventBeforeAgentStart }

type CustomMessage struct {
	CustomType string `json:"customType"`
	Content    any    `json:"content"`
	Display    bool   `json:"display"`
	Details    any    `json:"details,omitempty"`
}

type BeforeAgentStartResult struct {
	Message      *CustomMessage
	SystemPrompt *string
}

type BeforeAgentStartCombinedResult struct {
	Messages            []CustomMessage     `json:"messages"`
	SystemPrompt        *string             `json:"-"`
	SystemPromptOptions SystemPromptOptions `json:"systemPromptOptions"`
}

type AgentStartEvent struct{}

func (AgentStartEvent) Type() EventType { return EventAgentStart }

type AgentEndEvent struct{ Messages engine.AgentMessages }

func (AgentEndEvent) Type() EventType { return EventAgentEnd }

type AgentSettledEvent struct{ Aborted bool }

func (AgentSettledEvent) Type() EventType { return EventAgentSettled }

type TurnStartEvent struct {
	TurnIndex int
	Timestamp int64
}

func (TurnStartEvent) Type() EventType { return EventTurnStart }

// ActivityOutcome is how the latest response ended: "completed", "aborted" or "error".
type ActivityOutcome string

// SessionBoundaryDraft is a structural entry a turn_end or agent_before_settle
// handler proposes: "custom" (CustomType, Data), "custom_message" (CustomType,
// Content, Display, Details), "context_edit" (TargetID, Replacement) or
// "compaction" (Summary, FirstKeptEntryID, Details, Usage). A compaction with
// no FirstKeptEntryID keeps no preceding entries.
type SessionBoundaryDraft struct {
	Type             string          `json:"type"`
	CustomType       string          `json:"customType,omitempty"`
	Data             any             `json:"data,omitempty"`
	Content          any             `json:"content,omitempty"`
	Display          bool            `json:"display,omitempty"`
	Details          any             `json:"details,omitempty"`
	TargetID         string          `json:"targetId,omitempty"`
	Replacement      json.RawMessage `json:"replacement,omitempty"`
	Summary          string          `json:"summary,omitempty"`
	FirstKeptEntryID *string         `json:"firstKeptEntryId,omitempty"`
	Usage            *ai.Usage       `json:"usage,omitempty"`
}

// BoundaryContextPreview is the context the next request would see with the
// proposed entries applied.
type BoundaryContextPreview struct {
	ContextEntries  []session.SessionEntry `json:"contextEntries"`
	ContextMessages engine.AgentMessages   `json:"contextMessages"`
	LLMMessages     ai.MessageList         `json:"llmMessages"`
	PendingMessages engine.AgentMessages   `json:"pendingMessages"`
	CanContinue     bool                   `json:"canContinue"`
}

// BoundaryState is what each handler of an actionable boundary sees: the
// entries and continuation chained by earlier handlers, and their preview.
type BoundaryState struct {
	Entries  []SessionBoundaryDraft `json:"entries"`
	Continue bool                   `json:"continue"`
	Context  BoundaryContextPreview `json:"context"`
	Outcome  ActivityOutcome        `json:"outcome"`
}

// BoundaryResult replaces the chained entries and/or continuation when set.
type BoundaryResult struct {
	Entries  *[]SessionBoundaryDraft `json:"entries,omitempty"`
	Continue *bool                   `json:"continue,omitempty"`
}

// TurnEndEvent is an actionable boundary: handlers may persist entries and
// request one more model request.
type TurnEndEvent struct {
	TurnIndex          int
	Message            engine.AgentMessage
	ToolResults        []*ai.ToolResultMessage
	MessageEntryID     string
	ToolResultEntryIDs []string
	BoundaryState
}

func (TurnEndEvent) Type() EventType { return EventTurnEnd }

// AgentBeforeSettleEvent is the final actionable boundary before agent_settled.
type AgentBeforeSettleEvent struct{ BoundaryState }

func (AgentBeforeSettleEvent) Type() EventType { return EventAgentBeforeSettle }

type MessageStartEvent struct{ Message engine.AgentMessage }

func (MessageStartEvent) Type() EventType { return EventMessageStart }

type MessageUpdateEvent struct {
	Message               engine.AgentMessage
	AssistantMessageEvent ai.AssistantMessageEvent
}

func (MessageUpdateEvent) Type() EventType { return EventMessageUpdate }

type MessageEndEvent struct{ Message engine.AgentMessage }

func (MessageEndEvent) Type() EventType { return EventMessageEnd }

type MessageEndResult struct{ Message engine.AgentMessage }

type ToolExecutionStartEvent struct {
	ToolCallID       string
	ToolName         string
	Args             any
	ParentToolCallID string `json:",omitempty"`
}

func (ToolExecutionStartEvent) Type() EventType { return EventToolExecutionStart }

type ToolExecutionUpdateEvent struct {
	ToolCallID       string
	ToolName         string
	Args             any
	PartialResult    any
	ParentToolCallID string `json:",omitempty"`
}

func (ToolExecutionUpdateEvent) Type() EventType { return EventToolExecutionUpdate }

type ToolExecutionEndEvent struct {
	ToolCallID       string
	ToolName         string
	Result           any
	IsError          bool
	DurationMS       *int64 `json:"durationMs,omitempty"`
	ParentToolCallID string `json:",omitempty"`
}

func (ToolExecutionEndEvent) Type() EventType { return EventToolExecutionEnd }

type ModelSelectSource string

const (
	ModelSelectSet     ModelSelectSource = "set"
	ModelSelectCycle   ModelSelectSource = "cycle"
	ModelSelectRestore ModelSelectSource = "restore"
)

type ModelSelectEvent struct {
	Model         *ai.Model
	PreviousModel *ai.Model
	Source        ModelSelectSource
}

func (ModelSelectEvent) Type() EventType { return EventModelSelect }

type ThinkingLevelSelectEvent struct {
	Level         engine.ThinkingLevel
	PreviousLevel engine.ThinkingLevel
}

func (ThinkingLevelSelectEvent) Type() EventType { return EventThinkingLevelSelect }

// ToolCallEvent and ToolResultEvent of calls a tool made through ExecuteTool
// carry the caller's id as ParentToolCallID.
type ToolCallEvent struct {
	ToolCallID       string
	ToolName         string
	ParentToolCallID string `json:",omitempty"`
	Input            map[string]any
}

func (ToolCallEvent) Type() EventType { return EventToolCall }

type ToolCallResult struct {
	// Approved carries Go host consent without changing the JS extension protocol.
	Approved bool   `json:"-"`
	Block    bool   `json:"block,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

type ToolResultEvent struct {
	ToolCallID        string
	ToolName          string
	ParentToolCallID  string `json:",omitempty"`
	Input             map[string]any
	Content           ai.ToolResultContent
	Details           any
	StructuredContent any `json:",omitempty"`
	IsError           bool
	Usage             *ai.Usage
}

func (ToolResultEvent) Type() EventType { return EventToolResult }

type ToolResultResult struct {
	Content *ai.ToolResultContent
	Details *any
	IsError *bool
	Usage   *ai.Usage
}

type BashResult struct {
	Output     string  `json:"output"`
	ExitCode   *int    `json:"exitCode"`
	Cancelled  bool    `json:"cancelled"`
	Truncated  bool    `json:"truncated"`
	FullOutput *string `json:"fullOutputPath,omitempty"`
}

type UserBashEvent struct {
	Command            string
	ExcludeFromContext bool
	CWD                string
}

func (UserBashEvent) Type() EventType { return EventUserBash }

type UserBashResult struct {
	Operations tools.BashOperations
	Result     *BashResult
}

type InputSource string

const (
	InputInteractive InputSource = "interactive"
	InputRPC         InputSource = "rpc"
	InputExtension   InputSource = "extension"
)

type DeliveryMode string

const (
	DeliverSteer    DeliveryMode = "steer"
	DeliverFollowUp DeliveryMode = "followUp"
	DeliverNextTurn DeliveryMode = "nextTurn"
)

type InputEvent struct {
	Text              string
	Images            []*ai.ImageContent
	Source            InputSource
	StreamingBehavior *DeliveryMode
}

func (InputEvent) Type() EventType { return EventInput }

type InputAction string

const (
	InputContinue  InputAction = "continue"
	InputTransform InputAction = "transform"
	InputHandled   InputAction = "handled"
)

type InputResult struct {
	Action InputAction        `json:"action"`
	Text   string             `json:"text,omitempty"`
	Images []*ai.ImageContent `json:"images,omitempty"`
}

type SessionBeforeSwitchResult struct{ Cancel bool }

type SessionBeforeForkResult struct {
	Cancel                  bool
	SkipConversationRestore bool
}

type SessionBeforeCompactResult struct {
	Cancel     bool
	Compaction *session.CompactionResult
}

type TreeSummary struct {
	Summary string
	Details any
	Usage   *ai.Usage
}

type SessionBeforeTreeResult struct {
	Cancel              bool
	Summary             *TreeSummary
	CustomInstructions  *string
	ReplaceInstructions *bool
	Label               *string
}

type SourceScope string

const (
	SourceScopeUser      SourceScope = "user"
	SourceScopeProject   SourceScope = "project"
	SourceScopeTemporary SourceScope = "temporary"
)

type SourceOrigin string

const (
	SourceOriginPackage  SourceOrigin = "package"
	SourceOriginTopLevel SourceOrigin = "top-level"
)

type SourceInfo struct {
	Path    string       `json:"path"`
	Source  string       `json:"source"`
	Scope   SourceScope  `json:"scope"`
	Origin  SourceOrigin `json:"origin"`
	BaseDir *string      `json:"baseDir,omitempty"`
}

type ToolRenderResultOptions struct {
	Expanded  bool
	IsPartial bool
}

type ToolRenderContext struct {
	Args             any
	ToolCallID       string
	Invalidate       func()
	LastComponent    Component
	State            map[string]any
	CWD              string
	ExecutionStarted bool
	ArgsComplete     bool
	IsPartial        bool
	Expanded         bool
	ShowImages       bool
	IsError          bool
}

// ToolExposure is how the model reaches a tool; "callable" means through
// ctx.ExecuteTool from another tool.
//   - direct (default): declared while active, callable while active.
//   - model-only: declared while active, never callable; for orchestrating or
//     interactive tools.
//   - deferred: callable whenever registered, declared only when explicitly
//     activated; tool search can find it. "codemode" is treated as deferred.
//   - hidden: registered but unreachable; activating it has no effect.
//
// direct and model-only tools are activated when registered; the others are not.
type ToolExposure string

const (
	ToolDirect    ToolExposure = "direct"
	ToolModelOnly ToolExposure = "model-only"
	ToolCodemode  ToolExposure = "codemode"
	ToolDeferred  ToolExposure = "deferred"
	ToolHidden    ToolExposure = "hidden"
)

// ToolAnnotations are unverified hints about what a tool does, with the
// meaning of MCP tool annotations.
type ToolAnnotations struct {
	ReadOnlyHint    *bool `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool `json:"destructiveHint,omitempty"`
	IdempotentHint  *bool `json:"idempotentHint,omitempty"`
	OpenWorldHint   *bool `json:"openWorldHint,omitempty"`
}

// ToolNamespace groups related tools, such as one MCP server's.
type ToolNamespace struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Instructions is longer usage guidance, such as MCP server instructions;
	// not part of tool listings.
	Instructions string `json:"instructions,omitempty"`
}

// LoadoutTool is one tool as a loadout lists it.
type LoadoutTool struct {
	Name        string        `json:"name"`
	Label       string        `json:"label"`
	Description string        `json:"description"`
	Parameters  ai.JSONSchema `json:"parameters"`
}

// ToolLoadout is a session's tools as PrepareLoadout sees them.
type ToolLoadout struct {
	// Declared are the active tools, in order, with their original descriptions.
	Declared []LoadoutTool `json:"declared"`
	// Callable are the tools reachable through ctx.ExecuteTool.
	Callable []LoadoutTool `json:"callable"`
	// Registered is every registered tool.
	Registered []LoadoutTool            `json:"registered"`
	Exposures  map[string]ToolExposure  `json:"exposures"`
	Namespaces map[string]ToolNamespace `json:"namespaces,omitempty"`
}

// ToolLoadoutChanges adjust what the model sees while the hooking tool is active.
type ToolLoadoutChanges struct {
	// Descriptions are model-facing descriptions of declared tools, by name.
	Descriptions map[string]string `json:"descriptions,omitempty"`
	// HiddenDeclarations stay active and callable, and recorded in the
	// transcript, but requests leave their declarations out.
	HiddenDeclarations []string `json:"hiddenDeclarations,omitempty"`
}

type ToolDefinition struct {
	Name          string
	Label         string
	Description   string
	PromptSnippet string
	// PromptGuidelines is the registration-time snapshot of the tool's prompt
	// guidelines.
	PromptGuidelines []string
	// PromptGuidelinesFunc, when set, re-reads the tool's current prompt
	// guidelines (upstream tools may declare a lazy `get promptGuidelines()`
	// whose value changes between turns, e.g. an available-model list). The
	// session runtime consults it before building each turn's system prompt
	// and falls back to the PromptGuidelines snapshot on nil or error.
	PromptGuidelinesFunc func(context.Context) ([]string, error)
	Parameters           ai.JSONSchema
	ConstrainedSampling  *ai.ConstrainedSamplingConfig
	RenderShell          RenderShell
	PrepareArguments     engine.PrepareArgumentsFunc
	ExecutionMode        engine.ToolExecutionMode
	// OutputSchema is the JSON Schema of StructuredContent in successful results.
	OutputSchema ai.JSONSchema
	// Exposure defaults to ToolDirect.
	Exposure    ToolExposure
	Namespace   *ToolNamespace
	Annotations *ToolAnnotations
	// DefaultActive false keeps a direct or model-only tool off until named in
	// --tools, defaultTools or SetActiveTools.
	DefaultActive *bool
	// PrepareLoadout adjusts how the loadout is presented while this tool is
	// active; orchestrating tools list the callable tools in their description.
	PrepareLoadout func(ToolLoadout) *ToolLoadoutChanges
	Execute        func(context.Context, string, any, engine.AgentToolUpdateCallback, Context) (engine.AgentToolResult, error)
	RenderCall     func(any, Theme, ToolRenderContext) Component
	RenderResult   func(engine.AgentToolResult, ToolRenderResultOptions, Theme, ToolRenderContext) Component
}

type RenderShell string

const (
	RenderShellDefault RenderShell = "default"
	RenderShellSelf    RenderShell = "self"
)

type RegisteredTool struct {
	Definition ToolDefinition
	SourceInfo SourceInfo
}

type ToolInfo struct {
	Name             string           `json:"name"`
	Description      string           `json:"description"`
	Parameters       ai.JSONSchema    `json:"parameters"`
	PromptGuidelines []string         `json:"promptGuidelines,omitempty"`
	Exposure         ToolExposure     `json:"exposure"`
	Namespace        *ToolNamespace   `json:"namespace,omitempty"`
	Annotations      *ToolAnnotations `json:"annotations,omitempty"`
	SourceInfo       SourceInfo       `json:"sourceInfo"`
}

// EffectiveExposure is the definition's exposure, codemode read as deferred.
func (definition ToolDefinition) EffectiveExposure() ToolExposure {
	switch definition.Exposure {
	case "":
		return ToolDirect
	case ToolCodemode:
		return ToolDeferred
	}
	return definition.Exposure
}

type AutocompleteItem struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type Command struct {
	// SettingsLabel adds this command as a native Settings page when non-empty.
	SettingsLabel          string
	Name                   string
	SourceInfo             SourceInfo
	Description            string
	GetArgumentCompletions func(context.Context, string) ([]AutocompleteItem, error)
	Handler                func(context.Context, string, CommandContext) error
}

type ResolvedCommand struct {
	Command
	InvocationName string
}

type Shortcut struct {
	Shortcut      string
	Description   string
	Handler       func(context.Context, Context) error
	ExtensionPath string
}

type FlagType string

const (
	FlagBoolean FlagType = "boolean"
	FlagString  FlagType = "string"
)

type Flag struct {
	Name          string
	Description   string
	Type          FlagType
	Default       any
	ExtensionPath string
}

type SlashCommandSource string

const (
	SlashCommandExtension SlashCommandSource = "extension"
	SlashCommandPrompt    SlashCommandSource = "prompt"
	SlashCommandSkill     SlashCommandSource = "skill"
)

type SlashCommandInfo struct {
	Name        string             `json:"name"`
	Description string             `json:"description,omitempty"`
	Source      SlashCommandSource `json:"source"`
	SourceInfo  SourceInfo         `json:"sourceInfo"`
}

type SendMessageOptions struct {
	// Tri-state as upstream: unset still steers a streaming turn, an explicit
	// false suppresses it, true prompts when idle.
	TriggerTurn *bool
	DeliverAs   DeliveryMode
}

type SendUserMessageOptions struct {
	DeliverAs DeliveryMode
	// ExpandPromptTemplates dispatches extension commands and expands skill
	// commands and prompt templates. Defaults to off, as upstream.
	ExpandPromptTemplates bool
}

type ExecOptions struct {
	Context context.Context
	Timeout int64
	CWD     string
	Env     []string
}

type ExecResult struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
	Code   int    `json:"code"`
	Killed bool   `json:"killed"`
}

type ContextUsage struct {
	Tokens        *int64
	ContextWindow int64
	Percent       *float64
}

type ScopedModel struct {
	Model         ai.Model               `json:"model"`
	ThinkingLevel *ai.ModelThinkingLevel `json:"thinkingLevel,omitempty"`
}

type CompactOptions struct {
	CustomInstructions string
	OnComplete         func(session.CompactionResult)
	OnError            func(error)
}

type ReadonlySessionManager interface {
	IsPersisted() bool
	GetCWD() string
	GetSessionDir() string
	GetSessionID() string
	GetSessionFile() string
	GetLeafID() *string
	GetLeafEntry() *session.SessionEntry
	GetEntry(string) *session.SessionEntry
	GetEntries() []session.SessionEntry
	GetHeader() *session.SessionHeader
	GetSessionName() *string
	GetLabel(string) *string
	GetChildren(string) []session.SessionEntry
	GetBranch(...string) []session.SessionEntry
	GetTree() []*session.SessionTreeNode
	BuildContextEntries() []session.SessionEntry
	BuildSessionContext() session.SessionContext
}

type ModelRegistry interface {
	Reload() error
	Error() string
	Models() []ai.Model
	Find(provider, id string) (ai.Model, bool)
	HasConfiguredAuth(provider string, env map[string]string) bool
	GetProviderAuthStatus(provider string, env map[string]string) AuthStatus
	IsUsingOAuth(provider string) bool
	Available(env map[string]string) []ai.Model
	AvailableWithError(env map[string]string) ([]ai.Model, error)
	ResolveAPIKey(context.Context, string, map[string]string) (*string, error)
	ResolveProviderAuth(context.Context, string, map[string]string) (*aiauth.AuthResult, error)
	ResolveModelHeaders(context.Context, ai.Model, map[string]string, ...*string) (*map[string]string, error)
	StreamSimple(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error)
	Provider(string) (Provider, bool)
	ProviderDisplayName(string) string
	ProviderAuth(string) aiauth.ProviderAuth
	RegisteredProviderConfig(string) (ProviderConfig, bool)
	RegisteredNativeProvider(string) (Provider, bool)
	RegisteredProviderIDs() []string
	RegisterProvider(Provider) error
	RegisterProviderConfig(string, ProviderConfig) error
	UnregisterProvider(string) error
}

type AuthStatus struct {
	Configured bool   `json:"configured"`
	Source     string `json:"source,omitempty"`
	Label      string `json:"label,omitempty"`
}

var _ ReadonlySessionManager = (*session.SessionManager)(nil)

type Context interface {
	UI() UI
	Mode() Mode
	HasUI() bool
	CWD() string
	SessionManager() ReadonlySessionManager
	ModelRegistry() ModelRegistry
	Model() *ai.Model
	ScopedModels() []ScopedModel
	// ThinkingLevel is the current thinking level, when provided by the
	// session runtime; empty otherwise.
	ThinkingLevel() engine.ThinkingLevel
	IsIdle() bool
	IsProjectTrusted() bool
	Signal() context.Context
	Abort()
	HasPendingMessages() bool
	Shutdown()
	GetContextUsage() *ContextUsage
	Compact(*CompactOptions)
	GetSystemPrompt() string
}

// ToolContext is the Context a tool's Execute receives in a session.
type ToolContext interface {
	Context
	// Tools are the tools ExecuteTool can call.
	Tools() []LoadoutTool
	// ExecuteTool runs another tool through the same validation, hooks and
	// permission checks as model-issued calls. The call gets the id
	// "<calling id>/<n>" and its events carry ParentToolCallID; it is not in
	// the transcript but recorded on the caller's result. Failures (unknown
	// tools, validation errors, blocked calls) come back as IsError outcomes.
	ExecuteTool(ctx context.Context, name string, args any, onUpdate engine.AgentToolUpdateCallback) engine.AgentToolCallOutcome
}

// ToolCallHost runs a session's nested tool calls.
type ToolCallHost struct {
	Tools   func() []LoadoutTool
	Execute func(ctx context.Context, parentToolCallID, name string, args any, onUpdate engine.AgentToolUpdateCallback) engine.AgentToolCallOutcome
}

type CommandContext interface {
	Context
	GetSystemPromptOptions() SystemPromptOptions
	WaitForIdle(context.Context) error
	NewSession(context.Context, *NewSessionOptions) (SessionReplacementResult, error)
	Fork(context.Context, string, *ForkOptions) (SessionReplacementResult, error)
	NavigateTree(context.Context, string, *NavigateTreeOptions) (SessionReplacementResult, error)
	SwitchSession(context.Context, string, *SwitchSessionOptions) (SessionReplacementResult, error)
	Reload(context.Context) error
}

type ReplacedSessionContext interface {
	CommandContext
	SendMessage(context.Context, CustomMessage, *SendMessageOptions) error
	SendUserMessage(context.Context, ai.UserContent, *SendUserMessageOptions) error
}

type SessionReplacementResult struct{ Cancelled bool }

type NewSessionOptions struct {
	// Prepare configures a new journal before the executor factory runs.
	Prepare       func(*session.SessionManager) error
	ParentSession string
	Setup         func(*session.SessionManager) error
	WithSession   func(context.Context, ReplacedSessionContext) error
}

type ForkOptions struct {
	Position    ForkPosition
	WithSession func(context.Context, ReplacedSessionContext) error
}

type NavigateTreeOptions struct {
	Summarize           bool
	CustomInstructions  string
	ReplaceInstructions bool
	Label               string
}

type SwitchSessionOptions struct {
	WithSession func(context.Context, ReplacedSessionContext) error
}

type OAuthCredentials struct {
	Refresh string         `json:"refresh"`
	Access  string         `json:"access"`
	Expires int64          `json:"expires"`
	Extra   map[string]any `json:"-"`
}

func (credentials OAuthCredentials) MarshalJSON() ([]byte, error) {
	// Member order matches upstream OAuthCredentials: refresh, access, expires,
	// then extra members. jsonwire keeps <, >, and &
	// literal on the extension-host protocol like JSON.stringify.
	object := jsonwire.OrderedObject{
		{Name: "refresh", Value: credentials.Refresh},
		{Name: "access", Value: credentials.Access},
		{Name: "expires", Value: credentials.Expires},
	}
	extras := make([]string, 0, len(credentials.Extra))
	for name := range credentials.Extra {
		if name == "refresh" || name == "access" || name == "expires" {
			continue
		}
		extras = append(extras, name)
	}
	slices.Sort(extras)
	for _, name := range extras {
		object = append(object, jsonwire.OrderedMember{Name: name, Value: credentials.Extra[name]})
	}
	return object.MarshalJSON()
}

func (credentials *OAuthCredentials) UnmarshalJSON(data []byte) error {
	var value map[string]json.RawMessage
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if raw := value["refresh"]; raw != nil {
		if err := json.Unmarshal(raw, &credentials.Refresh); err != nil {
			return err
		}
	}
	if raw := value["access"]; raw != nil {
		if err := json.Unmarshal(raw, &credentials.Access); err != nil {
			return err
		}
	}
	if raw := value["expires"]; raw != nil {
		if err := json.Unmarshal(raw, &credentials.Expires); err != nil {
			return err
		}
	}
	delete(value, "refresh")
	delete(value, "access")
	delete(value, "expires")
	if len(value) > 0 {
		credentials.Extra = make(map[string]any, len(value))
		for name, raw := range value {
			var field any
			if err := json.Unmarshal(raw, &field); err != nil {
				return err
			}
			credentials.Extra[name] = field
		}
	}
	return nil
}

type OAuthAuthInfo struct {
	URL          string
	Instructions string
}

type OAuthDeviceCodeInfo struct {
	UserCode         string
	VerificationURI  string
	IntervalSeconds  int
	ExpiresInSeconds int
}

type OAuthPrompt struct {
	Message     string
	Placeholder string
	AllowEmpty  bool
}

type OAuthSelectOption struct {
	ID    string
	Label string
}

type OAuthSelectPrompt struct {
	Message string
	Options []OAuthSelectOption
}

type OAuthLoginCallbacks struct {
	Signal            context.Context
	OnAuth            func(OAuthAuthInfo)
	OnDeviceCode      func(OAuthDeviceCodeInfo)
	OnPrompt          func(OAuthPrompt) (string, error)
	OnProgress        func(string)
	OnManualCodeInput func() (string, error)
	OnSelect          func(OAuthSelectPrompt) (*string, error)
}

type OAuthProvider struct {
	Name         string
	Login        func(context.Context, OAuthLoginCallbacks) (OAuthCredentials, error)
	RefreshToken func(context.Context, OAuthCredentials) (OAuthCredentials, error)
	GetAPIKey    func(OAuthCredentials) (string, error)
	ModifyModels func([]ai.Model, OAuthCredentials) ([]ai.Model, error)
}

type RefreshModelsContext struct {
	Credential   *aiauth.Credential
	Store        ProviderModelStore
	AllowNetwork bool
	Force        bool
	Signal       context.Context
}

type ProviderModelsStoreEntry struct {
	Models    []ai.Model `json:"models"`
	CheckedAt *int64     `json:"checkedAt,omitempty"`
}

type ProviderModelStore interface {
	Read(context.Context) (*ProviderModelsStoreEntry, error)
	Write(context.Context, ProviderModelsStoreEntry) error
	Delete(context.Context) error
}

type ProviderModelConfig struct {
	ID               string
	Name             string
	API              ai.API
	BaseURL          string
	Reasoning        bool
	ThinkingLevelMap *map[ai.ModelThinkingLevel]*string
	Input            ai.InputModalities
	Cost             ai.ModelCost
	ContextWindow    float64
	MaxTokens        float64
	InputLimits      *ai.ModelInputLimits
	SamplingParams   map[string]any
	Headers          map[string]string
	Compat           json.RawMessage
}

type ProviderConfig struct {
	Name          string
	BaseURL       string
	APIKey        string
	API           ai.API
	Stream        engine.StreamFn
	Headers       map[string]string
	AuthHeader    *bool
	Models        []ProviderModelConfig
	RefreshModels func(RefreshModelsContext) ([]ProviderModelConfig, error)
	OAuth         *OAuthProvider
	Defined       map[string]bool
	// RegistrationValues retains owner-scoped values solely so the bridge can
	// expose the effective registration through the owning VM.
	RegistrationValues map[string]any
}

type Provider struct {
	ID            string
	Name          string
	BaseURL       string
	Headers       map[string]string
	Auth          aiauth.ProviderAuth
	Config        ProviderConfig
	FilterModels  func([]ai.Model, *aiauth.Credential) ([]ai.Model, error)
	GetModels     func() ([]ai.Model, error)
	RefreshModels func(RefreshModelsContext) error
	Stream        engine.StreamFn
	StreamSimple  engine.StreamFn
	// RegistrationValue is returned only to the VM that owns it; callbacks
	// above remain the cross-VM representation held by the shared registry.
	RegistrationValue any
}

type API interface {
	On(EventType, Handler)
	// OnWithUnsubscribe registers a handler and returns an idempotent unsubscribe.
	OnWithUnsubscribe(EventType, Handler) func()
	RegisterTool(ToolDefinition)
	RegisterCommand(string, Command)
	RegisterShortcut(string, Shortcut)
	RegisterFlag(string, Flag)
	GetFlag(string) (any, bool)
	RegisterMessageRenderer(string, MessageRenderer)
	RegisterEntryRenderer(string, EntryRenderer)
	SendMessage(context.Context, CustomMessage, *SendMessageOptions) error
	SendUserMessage(context.Context, ai.UserContent, *SendUserMessageOptions) error
	AppendEntry(context.Context, string, any) error
	AppendUsage(context.Context, UsageRecord) error
	SetSessionName(context.Context, string) error
	GetSessionName(context.Context) (*string, error)
	SetLabel(context.Context, string, *string) error
	Exec(context.Context, string, []string, *ExecOptions) (ExecResult, error)
	GetActiveTools() ([]string, error)
	GetAllTools() ([]ToolInfo, error)
	SetActiveTools([]string) error
	GetCommands() ([]SlashCommandInfo, error)
	SetModel(context.Context, *ai.Model) (bool, error)
	GetThinkingLevel() (engine.ThinkingLevel, error)
	SetThinkingLevel(engine.ThinkingLevel) error
	RegisterProvider(Provider)
	RegisterProviderConfig(string, ProviderConfig)
	UnregisterProvider(string)
	Events() EventBus
}

// UsageRecord is usage recorded with pi.appendUsage(): Kind names its source
// (for example "subagent"), Note qualifies it.
type UsageRecord struct {
	Kind     string   `json:"kind"`
	Provider string   `json:"provider"`
	Model    string   `json:"model"`
	Usage    ai.Usage `json:"usage"`
	Note     string   `json:"note,omitempty"`
}
