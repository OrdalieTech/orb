package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"

	"github.com/OrdalieTech/orb/internal/jsonschema"
	"github.com/OrdalieTech/orb/internal/jsonwire"
	"github.com/OrdalieTech/orb/internal/ptr"
)

type CacheRetention string

const (
	CacheRetentionNone  CacheRetention = "none"
	CacheRetentionShort CacheRetention = "short"
	CacheRetentionLong  CacheRetention = "long"
)

type Transport string

const (
	TransportSSE             Transport = "sse"
	TransportWebSocket       Transport = "websocket"
	TransportWebSocketCached Transport = "websocket-cached"
	TransportAuto            Transport = "auto"
)

type SessionAffinityFormat string

const (
	SessionAffinityOpenAI          SessionAffinityFormat = "openai"
	SessionAffinityOpenAINoSession SessionAffinityFormat = "openai-nosession"
	SessionAffinityOpenRouter      SessionAffinityFormat = "openrouter"
)

// PromptCacheKeyMode controls the OpenAI prompt_cache_key request field.
type PromptCacheKeyMode string

const (
	PromptCacheKeyAuto     PromptCacheKeyMode = "auto"
	PromptCacheKeyEnabled  PromptCacheKeyMode = "enabled"
	PromptCacheKeyDisabled PromptCacheKeyMode = "disabled"
)

type InputModality string

const (
	InputText  InputModality = "text"
	InputImage InputModality = "image"
)

type InputModalities []InputModality

func (modalities InputModalities) MarshalJSON() ([]byte, error) {
	return marshalRequiredSlice(modalities)
}

type ThinkingBudgets struct {
	Minimal *int `json:"minimal,omitempty"`
	Low     *int `json:"low,omitempty"`
	Medium  *int `json:"medium,omitempty"`
	High    *int `json:"high,omitempty"`
}

type ModelCostRates struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
}

type ModelCostTier struct {
	InputTokensAbove float64 `json:"inputTokensAbove"`
	ModelCostRates
}

type ModelCost struct {
	ModelCostRates
	ImageOutput *float64         `json:"imageOutput,omitempty"`
	Tiers       *[]ModelCostTier `json:"tiers,omitempty"`
}

type ModelPromptCache struct {
	Short *float64 `json:"short,omitempty"`
	Long  *float64 `json:"long,omitempty"`
}

type Model struct {
	ID               string                          `json:"id"`
	Name             string                          `json:"name"`
	API              API                             `json:"api"`
	Provider         ProviderID                      `json:"provider"`
	BaseURL          string                          `json:"baseUrl"`
	Reasoning        bool                            `json:"reasoning"`
	ThinkingLevelMap *map[ModelThinkingLevel]*string `json:"thinkingLevelMap,omitempty"`
	Input            InputModalities                 `json:"input"`
	InputLimits      *ModelInputLimits               `json:"inputLimits,omitempty"`
	Cost             ModelCost                       `json:"cost"`
	PromptCache      *ModelPromptCache               `json:"promptCache,omitempty"`
	ContextWindow    float64                         `json:"contextWindow"`
	MaxTokens        float64                         `json:"maxTokens"`
	// SamplingParams are default request-body parameters for OpenAI-compatible
	// APIs; per-request StreamOptions.SamplingParams override them per key.
	SamplingParams map[string]any     `json:"samplingParams,omitempty"`
	Headers        *map[string]string `json:"headers,omitempty"`
	Compat         json.RawMessage    `json:"compat,omitempty"`
	// Type is the catalog operation; chat models may omit it.
	Type string `json:"type,omitempty"`
	// Intelligence is the model's Artificial Analysis Intelligence Index, 0 until it is measured.
	Intelligence float64 `json:"intelligence,omitempty"`
}

// Clone returns a copy of model that shares no mutable input, cost-tier,
// thinking-level, header or compat storage with it; nil stays nil.
func (model *Model) Clone() *Model {
	if model == nil {
		return nil
	}
	copy := *model
	copy.Input = append(InputModalities(nil), model.Input...)
	if model.Cost.Tiers != nil {
		copy.Cost.Tiers = new(append([]ModelCostTier(nil), (*model.Cost.Tiers)...))
	}
	if model.ThinkingLevelMap != nil {
		levels := make(map[ModelThinkingLevel]*string, len(*model.ThinkingLevelMap))
		for level, value := range *model.ThinkingLevelMap {
			levels[level] = ptr.Clone(value)
		}
		copy.ThinkingLevelMap = &levels
	}
	if model.Headers != nil {
		headers := make(map[string]string, len(*model.Headers))
		maps.Copy(headers, *model.Headers)
		copy.Headers = &headers
	}
	copy.Compat = append(json.RawMessage(nil), model.Compat...)
	return &copy
}

// ModelInputLimits are a model's provider input limits and cache-safe
// preprocessing metadata.
type ModelInputLimits struct {
	// MaxRequestBytes is the maximum serialized provider request size.
	MaxRequestBytes *float64               `json:"maxRequestBytes,omitempty"`
	Images          *ModelImageInputLimits `json:"images,omitempty"`
}

type ModelImageInputLimits struct {
	// Resize is applied before a new image enters conversation history.
	Resize        *ModelImageResizeOptions `json:"resize,omitempty"`
	MaxPerMessage *float64                 `json:"maxPerMessage,omitempty"`
	MaxPerRequest *float64                 `json:"maxPerRequest,omitempty"`
}

type ModelImageResizeOptions struct {
	MaxWidth  *float64 `json:"maxWidth,omitempty"`
	MaxHeight *float64 `json:"maxHeight,omitempty"`
	// MaxBytes bounds the base64-encoded payload.
	MaxBytes    *float64 `json:"maxBytes,omitempty"`
	JPEGQuality *float64 `json:"jpegQuality,omitempty"`
}

type ImagesModel struct {
	ID               string                          `json:"id"`
	Name             string                          `json:"name"`
	API              ImagesAPI                       `json:"api"`
	Provider         ImagesProviderID                `json:"provider"`
	BaseURL          string                          `json:"baseUrl"`
	ThinkingLevelMap *map[ModelThinkingLevel]*string `json:"thinkingLevelMap,omitempty"`
	Input            InputModalities                 `json:"input"`
	Output           InputModalities                 `json:"output"`
	Cost             ModelCost                       `json:"cost"`
	Headers          *map[string]string              `json:"headers,omitempty"`
}

type MaxTokensField string

const (
	MaxTokensFieldCompletion MaxTokensField = "max_completion_tokens"
	MaxTokensFieldLegacy     MaxTokensField = "max_tokens"
)

type ThinkingFormat string

const (
	ThinkingFormatOpenAI           ThinkingFormat = "openai"
	ThinkingFormatOpenRouter       ThinkingFormat = "openrouter"
	ThinkingFormatDeepSeek         ThinkingFormat = "deepseek"
	ThinkingFormatTogether         ThinkingFormat = "together"
	ThinkingFormatBaseten          ThinkingFormat = "baseten"
	ThinkingFormatZAI              ThinkingFormat = "zai"
	ThinkingFormatQwen             ThinkingFormat = "qwen"
	ThinkingFormatChatTemplate     ThinkingFormat = "chat-template"
	ThinkingFormatQwenChatTemplate ThinkingFormat = "qwen-chat-template"
	ThinkingFormatString           ThinkingFormat = "string-thinking"
	ThinkingFormatAntLing          ThinkingFormat = "ant-ling"
)

type ThinkingTokenBudgetField string

type AnthropicAllowedFallbackModel struct {
	Provider ProviderID `json:"provider"`
	Model    string     `json:"model"`
	Cost     ModelCost  `json:"cost"`
}

type OpenAICompletionsCompat struct {
	SupportsStore                               *bool                     `json:"supportsStore,omitempty"`
	SupportsDeveloperRole                       *bool                     `json:"supportsDeveloperRole,omitempty"`
	SupportsReasoningEffort                     *bool                     `json:"supportsReasoningEffort,omitempty"`
	SupportsUsageInStreaming                    *bool                     `json:"supportsUsageInStreaming,omitempty"`
	SupportsFinishReason                        *bool                     `json:"supportsFinishReason,omitempty"`
	MaxTokensField                              *MaxTokensField           `json:"maxTokensField,omitempty"`
	RequiresToolResultName                      *bool                     `json:"requiresToolResultName,omitempty"`
	RequiresAssistantAfterToolResult            *bool                     `json:"requiresAssistantAfterToolResult,omitempty"`
	RequiresNonNullAssistantContent             *bool                     `json:"requiresNonNullAssistantContent,omitempty"`
	RequiresToolsWithToolHistory                *bool                     `json:"requiresToolsWithToolHistory,omitempty"`
	RequiresThinkingAsText                      *bool                     `json:"requiresThinkingAsText,omitempty"`
	RequiresReasoningContentOnAssistantMessages *bool                     `json:"requiresReasoningContentOnAssistantMessages,omitempty"`
	ThinkingFormat                              *ThinkingFormat           `json:"thinkingFormat,omitempty"`
	ChatTemplateKwargs                          *map[string]any           `json:"chatTemplateKwargs,omitempty"`
	ChatTemplateArgs                            *map[string]any           `json:"chatTemplateArgs,omitempty"`
	OpenRouterRouting                           *OpenRouterRouting        `json:"openRouterRouting,omitempty"`
	VercelGatewayRouting                        *VercelGatewayRouting     `json:"vercelGatewayRouting,omitempty"`
	ZAIToolStream                               *bool                     `json:"zaiToolStream,omitempty"`
	ThinkingTokenBudgetField                    *ThinkingTokenBudgetField `json:"thinkingTokenBudgetField,omitempty"`
	SupportsThinkingTokenBudget                 *bool                     `json:"supportsThinkingTokenBudget,omitempty"`
	SupportsOpenAIGrammarTools                  *bool                     `json:"supportsOpenAIGrammarTools,omitempty"`
	SupportsMidConvoSystemMessages              *bool                     `json:"supportsMidConvoSystemMessages,omitempty"`
	SupportsMidConvoToolAdditions               *bool                     `json:"supportsMidConvoToolAdditions,omitempty"`
	SupportsStrictMode                          *bool                     `json:"supportsStrictMode,omitempty"`
	CacheControlFormat                          *CacheControlFormat       `json:"cacheControlFormat,omitempty"`
	SendSessionAffinityHeaders                  *bool                     `json:"sendSessionAffinityHeaders,omitempty"`
	DeferredToolsMode                           *DeferredToolsMode        `json:"deferredToolsMode,omitempty"`
	SessionAffinityFormat                       *SessionAffinityFormat    `json:"sessionAffinityFormat,omitempty"`
	PromptCacheKeyMode                          *PromptCacheKeyMode       `json:"promptCacheKeyMode,omitempty"`
	SupportsLongCacheRetention                  *bool                     `json:"supportsLongCacheRetention,omitempty"`
	VLLMPriority                                *float64                  `json:"vllmPriority,omitempty"`
}

type OpenAIResponsesCompat struct {
	SupportsDeveloperRole           *bool                  `json:"supportsDeveloperRole,omitempty"`
	SupportsMidConvoSystemMessages  *bool                  `json:"supportsMidConvoSystemMessages,omitempty"`
	SessionAffinityFormat           *SessionAffinityFormat `json:"sessionAffinityFormat,omitempty"`
	PromptCacheKeyMode              *PromptCacheKeyMode    `json:"promptCacheKeyMode,omitempty"`
	SupportsLongCacheRetention      *bool                  `json:"supportsLongCacheRetention,omitempty"`
	SupportsStrictMode              *bool                  `json:"supportsStrictMode,omitempty"`
	SupportsOpenAIGrammarTools      *bool                  `json:"supportsOpenAIGrammarTools,omitempty"`
	SupportsAdditionalTools         *bool                  `json:"supportsAdditionalTools,omitempty"`
	SupportsToolSearch              *bool                  `json:"supportsToolSearch,omitempty"`
	SupportsExplicitPromptCacheMode *bool                  `json:"supportsExplicitPromptCacheMode,omitempty"`
	SupportsMaxOutputTokens         *bool                  `json:"supportsMaxOutputTokens,omitempty"`
	SupportsMidConvoEffort          *bool                  `json:"supportsMidConvoEffort,omitempty"`
}

type AnthropicMessagesCompat struct {
	SupportsEagerToolInputStreaming *bool                            `json:"supportsEagerToolInputStreaming,omitempty"`
	SupportsLongCacheRetention      *bool                            `json:"supportsLongCacheRetention,omitempty"`
	SendSessionAffinityHeaders      *bool                            `json:"sendSessionAffinityHeaders,omitempty"`
	SupportsCacheControlOnTools     *bool                            `json:"supportsCacheControlOnTools,omitempty"`
	SupportsTemperature             *bool                            `json:"supportsTemperature,omitempty"`
	AllowEmptySignature             *bool                            `json:"allowEmptySignature,omitempty"`
	SupportsStrictTools             *bool                            `json:"supportsStrictTools,omitempty"`
	SupportsMidConvoEffort          *bool                            `json:"supportsMidConvoEffort,omitempty"`
	SupportsMidConvoSystemMessages  *bool                            `json:"supportsMidConvoSystemMessages,omitempty"`
	SupportsMidConvoToolChanges     *bool                            `json:"supportsMidConvoToolChanges,omitempty"`
	ForceAdaptiveThinking           *bool                            `json:"forceAdaptiveThinking,omitempty"`
	SessionAffinityFormat           *SessionAffinityFormat           `json:"sessionAffinityFormat,omitempty"`
	SupportsMessageThreads          *bool                            `json:"supportsMessageThreads,omitempty"`
	AllowedFallbackModels           *[]AnthropicAllowedFallbackModel `json:"allowedFallbackModels,omitempty"`
	SupportsToolReferences          *bool                            `json:"supportsToolReferences,omitempty"`
}

type BedrockCompat struct {
	SupportsStrictMode      *bool `json:"supportsStrictMode,omitempty"`
	SupportsReasoningReplay *bool `json:"supportsReasoningReplay,omitempty"`
}

type GoogleCompat struct {
	SupportsStrictMode *bool `json:"supportsStrictMode,omitempty"`
}

type MistralConversationsCompat struct {
	SupportsMidConvoSystemMessages *bool `json:"supportsMidConvoSystemMessages,omitempty"`
	SupportsStrictMode             *bool `json:"supportsStrictMode,omitempty"`
}

type CacheControlFormat string

const CacheControlAnthropic CacheControlFormat = "anthropic"

type DeferredToolsMode string

const DeferredToolsKimi DeferredToolsMode = "kimi"

// OpenRouterRouting is passed through to the provider verbatim. Upstream never
// re-types the compat object, so decoded values carry the raw JSON to preserve
// unknown keys and member order on the wire; the typed fields only serve
// Go-side construction.
type OpenRouterRouting struct {
	AllowFallbacks         *bool           `json:"allow_fallbacks,omitempty"`
	RequireParameters      *bool           `json:"require_parameters,omitempty"`
	DataCollection         *string         `json:"data_collection,omitempty"`
	ZDR                    *bool           `json:"zdr,omitempty"`
	EnforceDistillableText *bool           `json:"enforce_distillable_text,omitempty"`
	Order                  *[]string       `json:"order,omitempty"`
	Only                   *[]string       `json:"only,omitempty"`
	Ignore                 *[]string       `json:"ignore,omitempty"`
	Quantizations          *[]string       `json:"quantizations,omitempty"`
	Sort                   json.RawMessage `json:"sort,omitempty"`
	MaxPrice               json.RawMessage `json:"max_price,omitempty"`
	PreferredMinThroughput json.RawMessage `json:"preferred_min_throughput,omitempty"`
	PreferredMaxLatency    json.RawMessage `json:"preferred_max_latency,omitempty"`

	raw           json.RawMessage
	originalKnown map[string]json.RawMessage
}

func (routing *OpenRouterRouting) UnmarshalJSON(data []byte) error {
	type openRouterRoutingFields OpenRouterRouting
	var decoded openRouterRoutingFields
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*routing = OpenRouterRouting(decoded)
	routing.raw = append(json.RawMessage(nil), data...)
	known, err := openRouterRoutingKnownFields(*routing)
	if err != nil {
		return err
	}
	routing.originalKnown = known
	return nil
}

func (routing OpenRouterRouting) MarshalJSON() ([]byte, error) {
	type openRouterRoutingFields OpenRouterRouting
	if len(routing.raw) == 0 {
		return marshalJSON(openRouterRoutingFields(routing))
	}
	current, err := openRouterRoutingKnownFields(routing)
	if err != nil {
		return nil, err
	}
	members, err := openRouterRoutingMembers(routing.raw)
	if err != nil {
		return nil, err
	}
	for _, name := range openRouterRoutingKnownFieldOrder {
		before, hadBefore := routing.originalKnown[name]
		after, hasAfter := current[name]
		if hadBefore == hasAfter && bytes.Equal(before, after) {
			continue
		}
		index := -1
		for candidate := range members {
			if members[candidate].name == name {
				index = candidate
				break
			}
		}
		if !hasAfter {
			if index >= 0 {
				members = append(members[:index], members[index+1:]...)
			}
			continue
		}
		if index >= 0 {
			members[index].value = after
		} else {
			members = append(members, openRouterRoutingMember{name: name, value: after})
		}
	}
	var output bytes.Buffer
	output.WriteByte('{')
	for index, member := range members {
		if index > 0 {
			output.WriteByte(',')
		}
		name, err := jsonwire.MarshalString(member.name)
		if err != nil {
			return nil, err
		}
		output.Write(name)
		output.WriteByte(':')
		output.Write(member.value)
	}
	output.WriteByte('}')
	return output.Bytes(), nil
}

var openRouterRoutingKnownFieldOrder = []string{
	"allow_fallbacks",
	"require_parameters",
	"data_collection",
	"zdr",
	"enforce_distillable_text",
	"order",
	"only",
	"ignore",
	"quantizations",
	"sort",
	"max_price",
	"preferred_min_throughput",
	"preferred_max_latency",
}

type openRouterRoutingMember struct {
	name  string
	value json.RawMessage
}

func openRouterRoutingKnownFields(routing OpenRouterRouting) (map[string]json.RawMessage, error) {
	type openRouterRoutingFields OpenRouterRouting
	encoded, err := marshalJSON(openRouterRoutingFields(routing))
	if err != nil {
		return nil, err
	}
	normalized, err := NormalizeJSONStringifyJSON(encoded)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(normalized, &fields); err != nil {
		return nil, err
	}
	return fields, nil
}

func openRouterRoutingMembers(raw json.RawMessage) ([]openRouterRoutingMember, error) {
	normalized, err := NormalizeJSONStringifyJSON(raw)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(normalized))
	source := jsonStringifyDecoder{decoder: decoder, data: normalized}
	opening, err := source.token()
	if err != nil {
		return nil, err
	}
	if opening != json.Delim('{') {
		return nil, errors.New("openRouterRouting must be a JSON object")
	}
	members := make([]openRouterRoutingMember, 0)
	for decoder.More() {
		name, err := source.token()
		if err != nil {
			return nil, err
		}
		memberName, ok := name.(string)
		if !ok {
			return nil, errors.New("openRouterRouting object key must be a string")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		members = append(members, openRouterRoutingMember{name: memberName, value: value})
	}
	closing, err := source.token()
	if err != nil {
		return nil, err
	}
	if closing != json.Delim('}') {
		return nil, errors.New("openRouterRouting JSON object is not closed")
	}
	return members, nil
}

type VercelGatewayRouting struct {
	Only  *[]string `json:"only,omitempty"`
	Order *[]string `json:"order,omitempty"`
}

// JSONSchema is a raw JSON Schema value. It preserves its input bytes when
// marshaled so extension and MCP schemas can cross the provider boundary
// without a Go-side rewrite.
type JSONSchema = jsonschema.Schema

// JSONSchemaFrom derives an inline JSON Schema from T.
func JSONSchemaFrom[T any]() (JSONSchema, error) {
	return jsonschema.FromStruct[T]()
}

type ConstrainedSamplingType string

const (
	ConstrainedSamplingJSONSchema ConstrainedSamplingType = "json_schema"
	ConstrainedSamplingGrammar    ConstrainedSamplingType = "grammar"
)

type ConstrainedSamplingStrict string

const (
	ConstrainedSamplingPrefer  ConstrainedSamplingStrict = "prefer"
	ConstrainedSamplingRequire ConstrainedSamplingStrict = "require"
)

type GrammarVariants struct {
	OpenAILark  *string `json:"openai_lark,omitempty"`
	OpenAIRegex *string `json:"openai_regex,omitempty"`
}

type ConstrainedSamplingConfig struct {
	Type     ConstrainedSamplingType   `json:"type"`
	Strict   ConstrainedSamplingStrict `json:"strict,omitempty"`
	Variants *GrammarVariants          `json:"variants,omitempty"`
}

type Tool struct {
	Name                string                     `json:"name"`
	Label               string                     `json:"label,omitempty"`
	Description         string                     `json:"description"`
	Parameters          JSONSchema                 `json:"parameters"`
	ConstrainedSampling *ConstrainedSamplingConfig `json:"constrainedSampling,omitempty"`
}

type Context struct {
	SystemPrompt *string     `json:"systemPrompt,omitempty"`
	Messages     MessageList `json:"messages"`
	Tools        *[]Tool     `json:"tools,omitempty"`
}

type ProviderHeaders map[string]*string
type ProviderEnv map[string]string

type ProviderResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
}

type PayloadHook func(ctx context.Context, payload any, model *Model) (replacement any, replace bool, err error)
type HeadersHook func(ctx context.Context, headers ProviderHeaders, model *Model) (ProviderHeaders, error)
type ResponseHook func(ctx context.Context, response ProviderResponse, model *Model) error

// ProviderStreamEventHook receives each parsed provider stream event, as JSON,
// before normalization. It is awaited in stream order and must not mutate data.
type ProviderStreamEventHook func(ctx context.Context, data json.RawMessage, model *Model)

type StreamOptions struct {
	Temperature               *float64                `json:"temperature,omitempty"`
	MaxTokens                 *float64                `json:"maxTokens,omitempty"`
	APIKey                    *string                 `json:"apiKey,omitempty"`
	HTTPClient                *http.Client            `json:"-"`
	Transport                 *Transport              `json:"transport,omitempty"`
	CacheRetention            *CacheRetention         `json:"cacheRetention,omitempty"`
	SessionID                 *string                 `json:"sessionId,omitempty"`
	OnPayload                 PayloadHook             `json:"-"`
	TransformHeaders          HeadersHook             `json:"-"`
	OnResponse                ResponseHook            `json:"-"`
	OnProviderStreamEvent     ProviderStreamEventHook `json:"-"`
	Headers                   ProviderHeaders         `json:"headers,omitempty"`
	TimeoutMS                 *int64                  `json:"timeoutMs,omitempty"`
	WebSocketConnectTimeoutMS *int64                  `json:"websocketConnectTimeoutMs,omitempty"`
	MaxRetries                *int                    `json:"maxRetries,omitempty"`
	MaxRetryDelayMS           *int64                  `json:"maxRetryDelayMs,omitempty"`
	Metadata                  map[string]any          `json:"metadata,omitempty"`
	Env                       ProviderEnv             `json:"env,omitempty"`
	// SamplingParams are merged into OpenAI-compatible request bodies after the
	// named fields, over Model.SamplingParams per key; other APIs ignore them.
	SamplingParams map[string]any `json:"samplingParams,omitempty"`
}

type SimpleStreamOptions struct {
	StreamOptions
	Reasoning       *ThinkingLevel   `json:"reasoning,omitempty"`
	ThinkingBudgets *ThinkingBudgets `json:"thinkingBudgets,omitempty"`
	ToolChoice      ToolChoice       `json:"toolChoice,omitempty"`
}

type ToolChoice string

const (
	ToolChoiceAuto     ToolChoice = "auto"
	ToolChoiceNone     ToolChoice = "none"
	ToolChoiceRequired ToolChoice = "required"
)

type Request struct {
	Model   *Model
	Context Context
	Options *StreamOptions
}
