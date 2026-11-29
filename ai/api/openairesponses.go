package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/internal/jsonschema"
	"github.com/OrdalieTech/orb/internal/jsonwire"
)

const openAIResponsesMinOutputTokens float64 = 16

var openAIResponsesToolCallProviders = map[ai.ProviderID]struct{}{
	"openai":       {},
	"openai-codex": {},
	"opencode":     {},
	"azure":        {},
}

type OpenAIResponsesOptions struct {
	ai.StreamOptions
	ReasoningEffort  *string `json:"reasoningEffort,omitempty"`
	ReasoningSummary *string `json:"reasoningSummary,omitempty"`
	ServiceTier      *string `json:"serviceTier,omitempty"`
	ToolChoice       any     `json:"toolChoice,omitempty"`
}

// OpenAIResponsesPayload is the mutable request value passed to PayloadHook.
type OpenAIResponsesPayload struct {
	Model                string                    `json:"model"`
	Input                []any                     `json:"input"`
	Stream               bool                      `json:"stream"`
	PromptCacheKey       *string                   `json:"prompt_cache_key,omitempty"`
	PromptCacheRetention *string                   `json:"prompt_cache_retention,omitempty"`
	PromptCacheOptions   *OpenAIPromptCacheOptions `json:"prompt_cache_options,omitempty"`
	Store                bool                      `json:"store"`
	MaxOutputTokens      *float64                  `json:"max_output_tokens,omitempty"`
	Temperature          *float64                  `json:"temperature,omitempty"`
	ServiceTier          *string                   `json:"service_tier,omitempty"`
	Tools                []OpenAIResponsesTool     `json:"tools,omitempty"`
	ToolChoice           any                       `json:"tool_choice,omitempty"`
	Reasoning            *OpenAIReasoningParams    `json:"reasoning,omitempty"`
	Include              []string                  `json:"include,omitempty"`
	// Extra keys (samplingParams) are assigned last, overriding named fields.
	Extra map[string]any `json:"-"`
}

func (payload OpenAIResponsesPayload) MarshalJSON() ([]byte, error) {
	type fields OpenAIResponsesPayload
	encoded, err := jsonwire.Marshal(fields(payload))
	if err != nil || len(payload.Extra) == 0 {
		return encoded, err
	}
	return assignJSONObject(encoded, payload.Extra)
}

type OpenAIPromptCacheOptions struct {
	Mode string `json:"mode,omitempty"`
	TTL  string `json:"ttl,omitempty"`
}

type OpenAIReasoningParams struct {
	Effort  string  `json:"effort"`
	Summary *string `json:"summary,omitempty"`
}

type OpenAIResponsesTool struct {
	Type         string                        `json:"type"`
	Name         string                        `json:"name"`
	Description  string                        `json:"description"`
	Parameters   jsonschema.Schema             `json:"parameters,omitempty"`
	Strict       *bool                         `json:"-"`
	StrictNull   bool                          `json:"-"`
	Format       *OpenAIResponsesGrammarFormat `json:"format,omitempty"`
	DeferLoading *bool                         `json:"defer_loading,omitempty"`
}

func (tool OpenAIResponsesTool) MarshalJSON() ([]byte, error) {
	if tool.Type == "custom" {
		return ai.Marshal(struct {
			Type         string                        `json:"type"`
			Name         string                        `json:"name"`
			Description  string                        `json:"description"`
			Format       *OpenAIResponsesGrammarFormat `json:"format,omitempty"`
			DeferLoading *bool                         `json:"defer_loading,omitempty"`
		}{tool.Type, tool.Name, tool.Description, tool.Format, tool.DeferLoading})
	}
	if tool.StrictNull {
		return ai.Marshal(struct {
			Type         string            `json:"type"`
			Name         string            `json:"name"`
			Description  string            `json:"description"`
			Parameters   jsonschema.Schema `json:"parameters"`
			Strict       any               `json:"strict"`
			DeferLoading *bool             `json:"defer_loading,omitempty"`
		}{tool.Type, tool.Name, tool.Description, tool.Parameters, nil, tool.DeferLoading})
	}
	return ai.Marshal(struct {
		Type         string            `json:"type"`
		Name         string            `json:"name"`
		Description  string            `json:"description"`
		Parameters   jsonschema.Schema `json:"parameters"`
		Strict       *bool             `json:"strict,omitempty"`
		DeferLoading *bool             `json:"defer_loading,omitempty"`
	}{tool.Type, tool.Name, tool.Description, tool.Parameters, tool.Strict, tool.DeferLoading})
}

type OpenAIResponsesGrammarFormat struct {
	Type       string `json:"type"`
	Syntax     string `json:"syntax"`
	Definition string `json:"definition"`
}

type responsesInputMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type responsesInputText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type responsesInputImage struct {
	Type     string `json:"type"`
	Detail   string `json:"detail"`
	ImageURL string `json:"image_url"`
}

type responsesOutputText struct {
	Type        string `json:"type"`
	Text        string `json:"text"`
	Annotations []any  `json:"annotations"`
}

type responsesOutputMessage struct {
	Type    string                `json:"type"`
	Role    string                `json:"role"`
	Content []responsesOutputText `json:"content"`
	Status  string                `json:"status"`
	ID      string                `json:"id"`
	Phase   *string               `json:"phase,omitempty"`
}

type responsesFunctionCall struct {
	Type      string  `json:"type"`
	ID        *string `json:"id,omitempty"`
	CallID    string  `json:"call_id"`
	Name      string  `json:"name"`
	Status    string  `json:"status,omitempty"`
	Arguments string  `json:"arguments"`
	Namespace *string `json:"namespace,omitempty"`
}

type responsesCustomToolCall struct {
	Type      string  `json:"type"`
	ID        *string `json:"id,omitempty"`
	CallID    string  `json:"call_id"`
	Name      string  `json:"name"`
	Status    string  `json:"status,omitempty"`
	Input     string  `json:"input"`
	Namespace *string `json:"namespace,omitempty"`
}

type responsesFunctionCallOutput struct {
	Type   string `json:"type"`
	CallID string `json:"call_id"`
	Output any    `json:"output"`
}

type responsesToolSearchCall struct {
	Type      string                       `json:"type"`
	CallID    string                       `json:"call_id"`
	Execution string                       `json:"execution"`
	Status    string                       `json:"status"`
	Arguments responsesToolSearchArguments `json:"arguments"`
}

type responsesToolSearchArguments struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

type responsesAdditionalTools struct {
	Type  string                `json:"type"`
	Role  string                `json:"role"`
	Tools []OpenAIResponsesTool `json:"tools"`
}

type responsesToolSearchOutput struct {
	Type      string                `json:"type"`
	CallID    string                `json:"call_id"`
	Execution string                `json:"execution"`
	Status    string                `json:"status"`
	Tools     []OpenAIResponsesTool `json:"tools"`
}

func StreamSimpleOpenAIResponses(
	ctx context.Context,
	model *ai.Model,
	requestContext ai.Context,
	options *ai.SimpleStreamOptions,
) (ai.AssistantMessageEventStream, error) {
	if model == nil {
		return nil, errors.New("ai/api: OpenAI Responses model is nil")
	}
	base := buildBaseStreamOptions(model, requestContext, options)
	var requestedReasoning *ai.ThinkingLevel
	if options != nil {
		requestedReasoning = options.Reasoning
	}
	reasoning := clampSimpleReasoning(model, requestedReasoning)
	var effort *string
	if reasoning != nil {
		value := string(*reasoning)
		effort = &value
	}
	return StreamOpenAIResponsesWithOptions(ctx, model, requestContext, &OpenAIResponsesOptions{
		StreamOptions:   base,
		ReasoningEffort: effort,
		ToolChoice:      simpleToolChoiceAny(options, "required"),
	})
}

func StreamOpenAIResponsesWithOptions(
	ctx context.Context,
	model *ai.Model,
	requestContext ai.Context,
	options *OpenAIResponsesOptions,
) (ai.AssistantMessageEventStream, error) {
	if model == nil {
		return nil, errors.New("ai/api: OpenAI Responses model is nil")
	}
	output := newAssistantMessage(model)
	if compat, err := getOpenAIResponsesCompat(model, false); err == nil {
		if effort := responsesConfigurationUpdateEffort(model, options, compat); effort != "" {
			output.ProviderThinkingLevel = &effort
			ai.SetAssistantMessageProviderThinkingLevelBeforeResponseID(output, true)
		}
	}
	streamOptions := responsesStreamOptions(options)

	return func(yield func(ai.AssistantMessageEvent, error) bool) {
		sink := func(event ai.AssistantMessageEvent) bool { return yield(event, nil) }
		fail := func(err error) {
			provider := string(model.Provider)
			if model.Provider == "openai" {
				provider = "OpenAI"
			}
			event := streamFailure(ctx, output, err, provider+" API error")
			// Sign in with ChatGPT shares the subscription's usage limit with other apps.
			if strings.Contains(*output.ErrorMessage, "subscription_sharing_usage_limit_exceeded") {
				*output.ErrorMessage += "\nCheck your ChatGPT usage: " + chatGPTUsageURL
			}
			sink(event)
		}
		if _, err := resolveOpenAIAPIKey(model, streamOptions); err != nil {
			fail(err)
			return
		}
		payload, prepared, err := buildOpenAIResponsesPayload(model, requestContext, options)
		if err != nil {
			fail(err)
			return
		}
		compat, grammarToolInputProperties := prepared.compat, prepared.messages.grammarToolInputProperties
		hookedPayload, err := applyPayloadHook(ctx, model, streamOptions, payload)
		if err != nil {
			fail(err)
			return
		}

		if streamOptions != nil && streamOptions.TransformHeaders != nil {
			copy := *streamOptions
			copy.Headers, err = streamOptions.TransformHeaders(ctx, cloneProviderHeaders(streamOptions.Headers), model)
			if err != nil {
				fail(err)
				return
			}
			if copy.Headers == nil {
				copy.Headers = ai.ProviderHeaders{}
			}
			copy.TransformHeaders = nil
			streamOptions = &copy
		}
		headers := buildOpenAIResponsesHeaders(model, requestContext, streamOptions, compat)
		response, err := postOpenAIStream(ctx, model, streamOptions, "responses", hookedPayload, headers)
		if err != nil {
			fail(err)
			return
		}
		defer func() { _ = response.Body.Close() }()
		if !sink(ai.StartEvent{Partial: output}) {
			return
		}

		processor := newOpenAIResponsesProcessor(model, output, options, sink)
		processor.grammarToolInputProperties = grammarToolInputProperties
		err = readSSE(response.Body, withStreamEvents(ctx, streamOptions, model, processor.handle))
		if errors.Is(err, errStopSSE) {
			return
		}
		if err == nil && !processor.sawTerminalResponseEvent {
			err = errors.New("OpenAI Responses stream ended before a terminal response event")
		}
		if err == nil && ctx.Err() != nil {
			err = errors.New("Request was aborted") //nolint:staticcheck // Exact upstream error text is observable.
		}
		if err == nil && output.StopReason == ai.StopReasonPending {
			err = errors.New("OpenAI Responses stream ended without a stop reason") //nolint:staticcheck // Exact upstream text is observable.
		}
		if err == nil && (output.StopReason == ai.StopReasonAborted || output.StopReason == ai.StopReasonError) {
			message := "An unknown error occurred"
			if output.ErrorMessage != nil {
				message = *output.ErrorMessage
			}
			err = errors.New(message)
		}
		if err != nil {
			fail(err)
			return
		}
		sink(ai.DoneEvent{Reason: output.StopReason, Message: output})
	}, nil
}

func responsesStreamOptions(options *OpenAIResponsesOptions) *ai.StreamOptions {
	if options == nil {
		return nil
	}
	return &options.StreamOptions
}

// responsesInput is the request state the OpenAI, Codex and Azure Responses
// builders share; the stream reads its grammar tool input properties too.
type responsesInput struct {
	compat   openAIResponsesCompat
	context  ai.Context
	tools    []ai.Tool
	deferred map[string]ai.Tool
	messages responsesMessageOptions
}

// prepareResponsesInput projects the transcript for a Responses request;
// strictDefault is supportsStrictMode when the model's compat leaves it unset.
func prepareResponsesInput(model *ai.Model, requestContext ai.Context, strictDefault bool) (responsesInput, error) {
	compat, err := getOpenAIResponsesCompat(model, strictDefault)
	if err != nil {
		return responsesInput{}, err
	}
	transcript := ai.NormalizeContext(requestContext)
	declared := ai.DeclaredTools(transcript.Messages)
	grammar, err := createGrammarToolInputProperties(&declared, compat.supportsOpenAIGrammarTools)
	if err != nil {
		return responsesInput{}, err
	}
	if !compat.supportsMidConvoSystemMessages {
		transcript = ai.CollapseSystemMessages(transcript)
	}
	tools, deferred, anchoredFrom := transcriptToolPlacement(transcript.Messages, compat.supportsAdditionalTools || compat.supportsToolSearch)
	toolChanges, initialTools := responsesToolChanges(compat.supportsMidConvoSystemMessages && compat.supportsAdditionalTools, transcript.Messages, &tools)
	return responsesInput{
		compat: compat, context: projectTranscriptContext(transcript, true), tools: tools, deferred: deferred,
		messages: responsesMessageOptions{
			supportsDeveloperRole:      compat.supportsDeveloperRole,
			grammarToolInputProperties: grammar,
			deferredToolsMode:          responsesDeferredToolsMode(compat.supportsAdditionalTools, compat.supportsToolSearch),
			toolsAnchoredFrom:          anchoredFrom,
			toolChanges:                toolChanges,
			initialTools:               initialTools,
			toolOptions: responsesToolOptions{
				supportsStrictMode: compat.supportsStrictMode, supportsOpenAIGrammarTools: compat.supportsOpenAIGrammarTools,
			},
		},
	}, nil
}

func buildOpenAIResponsesPayload(
	model *ai.Model,
	requestContext ai.Context,
	options *OpenAIResponsesOptions,
) (*OpenAIResponsesPayload, responsesInput, error) {
	prepared, err := prepareResponsesInput(model, requestContext, false)
	if err != nil {
		return nil, prepared, err
	}
	compat := prepared.compat
	prepared.messages.configurationUpdateEffort = responsesConfigurationUpdateEffort(model, options, compat)
	input, err := convertResponsesMessagesWithOptions(model, prepared.context, prepared.deferred, prepared.messages)
	if err != nil {
		return nil, prepared, err
	}
	streamOptions := responsesStreamOptions(options)
	cacheRetention := resolveCacheRetention(streamOptions)
	payload := &OpenAIResponsesPayload{
		Model:  model.ID,
		Input:  input,
		Stream: true,
		Store:  false,
	}
	if cacheRetention != ai.CacheRetentionNone && !compat.omitPromptCacheKey && streamOptions != nil && streamOptions.SessionID != nil {
		value := clampOpenAIPromptCacheKey(streamOptions.SessionID)
		if key, ok := value.(string); ok {
			payload.PromptCacheKey = &key
		}
	}
	// Sign in with ChatGPT rejects these request fields.
	chatGPTSignIn := isChatGPTSignIn(model, streamOptions)
	if !chatGPTSignIn {
		if cacheRetention == ai.CacheRetentionLong && compat.supportsLongCacheRetention && !compat.supportsExplicitPromptCacheMode {
			retention := "24h"
			payload.PromptCacheRetention = &retention
		}
		if cacheRetention == ai.CacheRetentionNone && compat.supportsExplicitPromptCacheMode {
			payload.PromptCacheOptions = &OpenAIPromptCacheOptions{Mode: "explicit"}
		} else if cacheRetention == ai.CacheRetentionLong && compat.supportsLongCacheRetention && compat.supportsExplicitPromptCacheMode {
			payload.PromptCacheOptions = &OpenAIPromptCacheOptions{TTL: "30m"}
		}
	}
	if streamOptions != nil && !chatGPTSignIn {
		if streamOptions.MaxTokens != nil && *streamOptions.MaxTokens != 0 && compat.supportsMaxOutputTokens {
			value := max(*streamOptions.MaxTokens, openAIResponsesMinOutputTokens)
			payload.MaxOutputTokens = &value
		}
		payload.Temperature = streamOptions.Temperature
	}
	var toolChoice, serviceTier any
	var effort, summary *string
	if options != nil {
		serviceTier = options.ServiceTier
		toolChoice = options.ToolChoice
		effort = options.ReasoningEffort
		summary = options.ReasoningSummary
	}
	if st, ok := serviceTier.(*string); ok {
		payload.ServiceTier = st
	}
	if err := finalizeResponsesPayload(payload, model, streamOptions, prepared, toolChoice, effort, summary, prepared.messages.configurationUpdateEffort != ""); err != nil {
		return nil, prepared, err
	}
	return payload, prepared, nil
}

const chatGPTUsageURL = "https://chatgpt.com/settings/usage"

// isChatGPTSignIn reports a Sign in with ChatGPT access token: OpenAI API keys
// start with sk-, any other credential sent directly to OpenAI is a token.
func isChatGPTSignIn(model *ai.Model, options *ai.StreamOptions) bool {
	return model.Provider == "openai" && model.BaseURL == "https://api.openai.com/v1" &&
		options != nil && options.APIKey != nil && !strings.HasPrefix(*options.APIKey, "sk-")
}

func finalizeResponsesPayload(
	payload *OpenAIResponsesPayload,
	model *ai.Model,
	streamOptions *ai.StreamOptions,
	prepared responsesInput,
	toolChoice any,
	effort, summary *string,
	configurationUpdates bool,
) error {
	if len(prepared.tools) > 0 {
		var err error
		payload.Tools, err = convertResponsesToolsWithOptions(prepared.tools, prepared.messages.toolOptions)
		if err != nil {
			return err
		}
	}
	payload.ToolChoice = toolChoice
	applyResponsesReasoning(payload, model, effort, summary, configurationUpdates)
	payload.Extra = mergedSamplingParams(model, streamOptions)
	return nil
}

// applyResponsesReasoning sets reasoning; with configuration_update items carrying the level, the request
// effort stays fixed at medium.
func applyResponsesReasoning(payload *OpenAIResponsesPayload, model *ai.Model, effortPtr, summaryPtr *string, configurationUpdates bool) {
	if !model.Reasoning {
		return
	}
	effortSet := effortPtr != nil && *effortPtr != ""
	summarySet := summaryPtr != nil && *summaryPtr != ""
	if effortSet || summarySet {
		effort := "medium"
		if effortSet && !configurationUpdates {
			effort = mappedThinkingLevel(model, *effortPtr, *effortPtr)
		}
		summary := "auto"
		if summarySet {
			summary = *summaryPtr
		}
		payload.Reasoning = &OpenAIReasoningParams{Effort: effort, Summary: &summary}
		payload.Include = []string{"reasoning.encrypted_content"}
	} else if model.Provider != "github-copilot" && supportsOffReasoning(model) {
		payload.Reasoning = &OpenAIReasoningParams{Effort: mappedThinkingLevel(model, "off", "none")}
	}
	if model.Provider == "xai" {
		payload.Include = []string{"reasoning.encrypted_content"}
	}
}

func mappedThinkingLevel(model *ai.Model, level, fallback string) string {
	if model.ThinkingLevelMap == nil {
		return fallback
	}
	mapped, ok := (*model.ThinkingLevelMap)[ai.ModelThinkingLevel(level)]
	if !ok || mapped == nil {
		return fallback
	}
	return *mapped
}

func supportsOffReasoning(model *ai.Model) bool {
	if model.ThinkingLevelMap == nil {
		return true
	}
	mapped, ok := (*model.ThinkingLevelMap)[ai.ModelThinkingOff]
	return !ok || mapped != nil
}

type openAIResponsesCompat struct {
	supportsDeveloperRole           bool
	supportsMidConvoSystemMessages  bool
	sessionAffinityFormat           ai.SessionAffinityFormat
	omitPromptCacheKey              bool
	supportsLongCacheRetention      bool
	supportsStrictMode              bool
	supportsOpenAIGrammarTools      bool
	supportsAdditionalTools         bool
	supportsToolSearch              bool
	supportsExplicitPromptCacheMode bool
	supportsMaxOutputTokens         bool
	supportsMidConvoEffort          bool
}

func getOpenAIResponsesCompat(model *ai.Model, strictDefault bool) (openAIResponsesCompat, error) {
	raw, err := decodeCompat[ai.OpenAIResponsesCompat](model)
	if err != nil {
		return openAIResponsesCompat{}, err
	}
	compat := openAIResponsesCompat{
		supportsDeveloperRole:      true,
		supportsMaxOutputTokens:    true,
		sessionAffinityFormat:      detectResponsesSessionAffinity(model),
		supportsLongCacheRetention: true,
		supportsStrictMode:         strictDefault,
	}
	if raw.SupportsMaxOutputTokens != nil {
		compat.supportsMaxOutputTokens = *raw.SupportsMaxOutputTokens
	}
	if raw.SupportsMidConvoEffort != nil {
		compat.supportsMidConvoEffort = *raw.SupportsMidConvoEffort
	}
	if raw.SupportsDeveloperRole != nil {
		compat.supportsDeveloperRole = *raw.SupportsDeveloperRole
	}
	if raw.SupportsMidConvoSystemMessages != nil {
		compat.supportsMidConvoSystemMessages = *raw.SupportsMidConvoSystemMessages
	}
	if raw.SessionAffinityFormat != nil {
		compat.sessionAffinityFormat = *raw.SessionAffinityFormat
	}
	compat.omitPromptCacheKey = raw.PromptCacheKeyMode != nil && *raw.PromptCacheKeyMode == ai.PromptCacheKeyDisabled
	if raw.SupportsLongCacheRetention != nil {
		compat.supportsLongCacheRetention = *raw.SupportsLongCacheRetention
	}
	if raw.SupportsStrictMode != nil {
		compat.supportsStrictMode = *raw.SupportsStrictMode
	}
	if raw.SupportsOpenAIGrammarTools != nil {
		compat.supportsOpenAIGrammarTools = *raw.SupportsOpenAIGrammarTools
	}
	if raw.SupportsAdditionalTools != nil {
		compat.supportsAdditionalTools = *raw.SupportsAdditionalTools
	}
	if raw.SupportsToolSearch != nil {
		compat.supportsToolSearch = *raw.SupportsToolSearch
	}
	if raw.SupportsExplicitPromptCacheMode != nil {
		compat.supportsExplicitPromptCacheMode = *raw.SupportsExplicitPromptCacheMode
	}
	return compat, nil
}

func detectResponsesSessionAffinity(model *ai.Model) ai.SessionAffinityFormat {
	if model.Provider == "openrouter" || strings.Contains(model.BaseURL, "openrouter.ai") {
		return ai.SessionAffinityOpenRouter
	}
	return ai.SessionAffinityOpenAI
}

func buildOpenAIResponsesHeaders(
	model *ai.Model,
	requestContext ai.Context,
	options *ai.StreamOptions,
	compat openAIResponsesCompat,
) http.Header {
	headers := copyModelHeaders(model)
	if _, exists := headers["User-Agent"]; !exists {
		headers.Set("User-Agent", piUserAgent())
	}
	addCopilotHeaders(headers, model, requestContext)
	if resolveCacheRetention(options) != ai.CacheRetentionNone && options != nil && options.SessionID != nil && *options.SessionID != "" {
		sessionID := *options.SessionID
		switch compat.sessionAffinityFormat {
		case ai.SessionAffinityOpenRouter:
			headers.Set("x-session-id", sessionID)
		case ai.SessionAffinityOpenAI:
			headers.Set("session-id", sessionID)
			headers.Set("x-client-request-id", sessionID)
		case ai.SessionAffinityOpenAINoSession:
			headers.Set("x-client-request-id", sessionID)
		}
	}
	if options != nil {
		mergeProviderHeaders(headers, options.Headers)
		for name, value := range options.Headers {
			if value == nil {
				headers[http.CanonicalHeaderKey(name)] = nil
			}
		}
	}
	addOpenCodeSessionHeader(headers, model, options)
	return headers
}

type responsesToolOptions struct {
	defaultStrict              bool
	supportsStrictMode         bool
	supportsOpenAIGrammarTools bool
	strictNull                 bool
	deferLoading               bool
}

type responsesMessageOptions struct {
	supportsDeveloperRole      bool
	grammarToolInputProperties map[string]string
	// deferredToolsMode is "additional-tools", "tool-search", or "" when the
	// model cannot receive tools mid-conversation.
	deferredToolsMode string
	toolsAnchoredFrom int // system messages before it are folded into the tool list
	toolOptions       responsesToolOptions
	// toolChanges declares every tool, the initial ones first, in additional_tools items and announces
	// removals as text: an item can add or replace tools but not remove one (pi 1.4.0).
	toolChanges  bool
	initialTools []ai.Tool
	// configurationUpdateEffort, when set, sends the thinking level as configuration_update items, so a
	// changing reasoning.effort never invalidates the prompt cache: one before each earlier reply of this
	// model with the level recorded on it, and one with this effort at the end.
	configurationUpdateEffort string
	// effortBaselineInitial, when true, pins the first effort into requestEffortBaseline instead of emitting
	// a configuration_update for it, and suppresses consecutive duplicate configuration_update items (#12361).
	effortBaselineInitial bool
	requestEffortBaseline *string
}

type responsesConfigurationUpdate struct {
	Type      string `json:"type"`
	Reasoning struct {
		Effort string `json:"effort"`
	} `json:"reasoning"`
}

func configurationUpdate(effort string) responsesConfigurationUpdate {
	item := responsesConfigurationUpdate{Type: "configuration_update"}
	item.Reasoning.Effort = effort
	return item
}

// responsesConfigurationUpdateEffort is the effort to send in configuration_update items, or "" to send it as
// reasoning.effort. Sign in with ChatGPT rejects the items.
func responsesConfigurationUpdateEffort(model *ai.Model, options *OpenAIResponsesOptions, compat openAIResponsesCompat) string {
	if !compat.supportsMidConvoEffort || options == nil || options.ReasoningEffort == nil || *options.ReasoningEffort == "" ||
		isChatGPTSignIn(model, responsesStreamOptions(options)) {
		return ""
	}
	return mappedThinkingLevel(model, *options.ReasoningEffort, *options.ReasoningEffort)
}

// responsesDeferredToolsMode picks the input item deferred tools ride on.
func responsesDeferredToolsMode(supportsAdditionalTools, supportsToolSearch bool) string {
	switch {
	case supportsAdditionalTools:
		return "additional-tools"
	case supportsToolSearch:
		return "tool-search"
	}
	return ""
}

func convertResponsesToolsWithOptions(tools []ai.Tool, options responsesToolOptions) ([]OpenAIResponsesTool, error) {
	result := make([]OpenAIResponsesTool, 0, len(tools))
	for _, tool := range tools {
		grammar, err := resolveGrammarConstrainedSampling(tool, options.supportsOpenAIGrammarTools)
		if err != nil {
			return nil, err
		}
		if grammar != nil {
			converted := OpenAIResponsesTool{
				Type:        "custom",
				Name:        tool.Name,
				Description: tool.Description,
				Format: &OpenAIResponsesGrammarFormat{
					Type: "grammar", Syntax: grammar.format, Definition: grammar.definition,
				},
			}
			if options.deferLoading {
				value := true
				converted.DeferLoading = &value
			}
			result = append(result, converted)
			continue
		}
		strict, parameters, err := resolveJSONSchemaStrictSampling(tool, options.supportsStrictMode, nil)
		if err != nil {
			return nil, err
		}
		// Upstream: strict = constrainedStrict ?? defaultStrict, where
		// strictNull marks the `null` default Codex sends.
		effectiveStrict := strict
		if effectiveStrict == nil && !options.strictNull {
			value := options.defaultStrict
			effectiveStrict = &value
			if value {
				if parameters, err = makeStrictJSONSchema(tool.Parameters, nil); err != nil {
					return nil, err
				}
			}
		}
		converted := OpenAIResponsesTool{
			Type:        "function",
			Name:        tool.Name,
			Description: tool.Description,
			Parameters:  parameters,
		}
		if options.supportsStrictMode {
			if strict == nil && options.strictNull {
				converted.StrictNull = true
			} else {
				converted.Strict = effectiveStrict
			}
		}
		if options.deferLoading {
			value := true
			converted.DeferLoading = &value
		}
		result = append(result, converted)
	}
	return result, nil
}

func convertResponsesMessagesWithOptions(
	model *ai.Model,
	requestContext ai.Context,
	deferredTools map[string]ai.Tool,
	options responsesMessageOptions,
) ([]any, error) {
	messages := transformMessages(requestContext.Messages, model, normalizeResponsesToolCallID)
	result := make([]any, 0, len(messages)+1)
	if requestContext.SystemPrompt != nil && *requestContext.SystemPrompt != "" {
		role := "system"
		if model.Reasoning && options.supportsDeveloperRole {
			role = "developer"
		}
		result = append(result, responsesInputMessage{Role: role, Content: sanitizeText(*requestContext.SystemPrompt)})
	}
	instructionRole := "system"
	if model.Reasoning && options.supportsDeveloperRole {
		instructionRole = "developer"
	}
	declared, unavailable := false, []string{}
	var previousEffort string
	hasPreviousEffort := false
	hasEffortBaseline := false
	pushConfigurationUpdate := func(effort string) {
		if options.effortBaselineInitial {
			if hasPreviousEffort && previousEffort == effort {
				return
			}
			previousEffort = effort
			hasPreviousEffort = true
			if !hasEffortBaseline {
				hasEffortBaseline = true
				if options.requestEffortBaseline != nil {
					*options.requestEffortBaseline = effort
				}
				return
			}
		}
		result = append(result, configurationUpdate(effort))
	}
	declare := func(tools []ai.Tool) error {
		unavailable = slices.DeleteFunc(unavailable, func(name string) bool {
			return slices.ContainsFunc(tools, func(tool ai.Tool) bool { return tool.Name == name })
		})
		if len(tools) == 0 {
			return nil
		}
		if declared {
			// Without it, models read the latest item as the whole tool set once a removal was announced.
			notice := "This is an incremental tools update. Previously declared tools remain available unless explicitly marked unavailable. A tool declared again here is available again, and its latest definition replaces the earlier one."
			if len(unavailable) > 0 {
				notice += "\nStill unavailable: " + strings.Join(unavailable, ", ") + "."
			}
			result = append(result, responsesInputMessage{Role: instructionRole, Content: notice})
		}
		declared = true
		converted, err := convertResponsesToolsWithOptions(tools, options.toolOptions)
		result = append(result, responsesAdditionalTools{Type: "additional_tools", Role: "developer", Tools: converted})
		return err
	}
	if options.toolChanges {
		if err := declare(options.initialTools); err != nil {
			return nil, err
		}
	}

	messageIndex, systemIndex := 0, 0
	for _, message := range messages {
		switch value := message.(type) {
		case *ai.SystemMessage:
			systemIndex++
			if options.toolChanges {
				if err := declare(value.ToolsAdded); err != nil {
					return nil, err
				}
				text := ai.SystemMessageText(value)
				// A redefinition is a removal plus an addition of the same name; only true removals are announced.
				var removed []string
				for _, tool := range value.ToolsRemoved {
					if !slices.ContainsFunc(value.ToolsAdded, func(added ai.Tool) bool { return added.Name == tool.Name }) {
						removed = append(removed, tool.Name)
					}
				}
				if len(removed) > 0 {
					text = strings.TrimPrefix(text+"\n\nThe following tools are no longer available. Do not call them:\n- "+strings.Join(removed, "\n- "), "\n\n")
					unavailable = append(unavailable, removed...)
				}
				if text != "" {
					result = append(result, responsesInputMessage{Role: instructionRole, Content: sanitizeText(text)})
				}
				continue
			}
			if systemIndex > options.toolsAnchoredFrom && len(value.ToolsAdded) > 0 {
				newTools := make([]ai.Tool, 0, len(value.ToolsAdded))
				for _, tool := range value.ToolsAdded {
					if deferred, exists := deferredTools[tool.Name]; exists {
						newTools = append(newTools, deferred)
					}
				}
				if len(newTools) > 0 && options.deferredToolsMode == "additional-tools" {
					converted, err := convertResponsesToolsWithOptions(newTools, options.toolOptions)
					if err != nil {
						return nil, err
					}
					result = append(result, responsesAdditionalTools{Type: "additional_tools", Role: "developer", Tools: converted})
				} else if len(newTools) > 0 && options.deferredToolsMode == "tool-search" {
					names := make([]string, len(newTools))
					for index, tool := range newTools {
						names[index] = tool.Name
					}
					callID := "pi_tool_load_" + shortHash(fmt.Sprintf("system:%d:%s", messageIndex, strings.Join(names, ",")))
					toolOptions := options.toolOptions
					toolOptions.deferLoading = true
					converted, err := convertResponsesToolsWithOptions(newTools, toolOptions)
					if err != nil {
						return nil, err
					}
					result = append(result,
						responsesToolSearchCall{Type: "tool_search_call", CallID: callID, Execution: "client", Status: "completed", Arguments: responsesToolSearchArguments{Query: strings.Join(names, " "), Limit: len(names)}},
						responsesToolSearchOutput{Type: "tool_search_output", CallID: callID, Execution: "client", Status: "completed", Tools: converted},
					)
				}
			}
			text := ai.SystemMessageText(value)
			if text != "" {
				role := "system"
				if model.Reasoning && options.supportsDeveloperRole {
					role = "developer"
				}
				result = append(result, responsesInputMessage{Role: role, Content: sanitizeText(text)})
			}
		case *ai.UserMessage:
			content := make([]any, 0, len(value.Content.Blocks))
			if value.Content.Text != nil {
				content = append(content, responsesInputText{Type: "input_text", Text: sanitizeText(*value.Content.Text)})
			} else {
				for _, item := range value.Content.Blocks {
					switch block := item.(type) {
					case *ai.TextContent:
						content = append(content, responsesInputText{Type: "input_text", Text: sanitizeText(block.Text)})
					case *ai.ImageContent:
						content = append(content, responsesInputImage{
							Type:     "input_image",
							Detail:   "auto",
							ImageURL: "data:" + block.MimeType + ";base64," + block.Data,
						})
					}
				}
			}
			if len(content) == 0 {
				continue
			}
			result = append(result, responsesInputMessage{Role: "user", Content: content})
		case *ai.AssistantMessage:
			output := make([]any, 0, len(value.Content))
			sameProviderAndAPI := value.Provider == model.Provider && value.API == model.API
			isSameModel := sameProviderAndAPI && value.Model == model.ID
			isDifferentModel := sameProviderAndAPI && value.Model != model.ID
			textBlockIndex := 0
			for _, content := range value.Content {
				switch block := content.(type) {
				case *ai.ThinkingContent:
					if block.ThinkingSignature == nil || *block.ThinkingSignature == "" {
						continue
					}
					// Upstream JSON.parses the stored signature and re-stringifies
					// it into the request, so TS-era signatures are re-normalized
					// through JSON.stringify spelling on replay (OA-m7).
					normalized, err := ai.NormalizeJSONStringifyJSON([]byte(*block.ThinkingSignature))
					if err != nil {
						return nil, fmt.Errorf("parse OpenAI reasoning signature: invalid JSON")
					}
					output = append(output, json.RawMessage(normalized))
				case *ai.TextContent:
					id, phase := parseResponsesTextSignature(block.TextSignature)
					fallback := fmt.Sprintf("msg_pi_%d", messageIndex)
					if textBlockIndex > 0 {
						fallback += fmt.Sprintf("_%d", textBlockIndex)
					}
					textBlockIndex++
					if id == "" {
						id = fallback
					} else if len(utf16.Encode([]rune(id))) > 64 {
						id = "msg_" + shortHash(id)
					}
					output = append(output, responsesOutputMessage{
						Type:   "message",
						Role:   "assistant",
						Status: "completed",
						ID:     id,
						Phase:  phase,
						Content: []responsesOutputText{{
							Type:        "output_text",
							Text:        sanitizeText(block.Text),
							Annotations: []any{},
						}},
					})
				case *ai.ToolCall:
					callID, itemID := splitResponsesToolCallID(block.ID)
					customInputProperty, custom := options.grammarToolInputProperties[block.Name]
					// Item ids must match the replayed type (fc_* function calls,
					// ctc_* custom tool calls), which can switch with grammar support.
					prefix := "fc_"
					if custom {
						prefix = "ctc_"
					}
					if isDifferentModel || itemID == nil || !strings.HasPrefix(*itemID, prefix) {
						itemID = nil
					}
					// A namespace only replays where the target can also replay
					// the item that loaded the namespaced tool.
					var namespace *string
					if _, deferred := deferredTools[block.Name]; isSameModel || deferred {
						namespace = block.Namespace
					}
					if custom {
						input, err := getGrammarToolInput(block.Name, block.Arguments, customInputProperty)
						if err != nil {
							return nil, err
						}
						output = append(output, responsesCustomToolCall{
							Type: "custom_tool_call", ID: itemID, CallID: callID, Name: block.Name,
							Status: "completed", Input: sanitizeText(input), Namespace: namespace,
						})
						continue
					}
					encoded, err := ai.MarshalToolCallArguments(block)
					if err != nil {
						return nil, fmt.Errorf("marshal OpenAI tool arguments: %w", err)
					}
					output = append(output, responsesFunctionCall{
						Type:      "function_call",
						ID:        itemID,
						CallID:    callID,
						Name:      block.Name,
						Status:    "completed",
						Arguments: string(encoded),
						Namespace: namespace,
					})
				}
			}
			if len(output) == 0 {
				continue
			}
			if options.configurationUpdateEffort != "" && isSameModel && value.ProviderThinkingLevel != nil {
				pushConfigurationUpdate(*value.ProviderThinkingLevel)
			}
			result = append(result, output...)
		case *ai.ToolResultMessage:
			texts := make([]string, 0)
			hasImages := false
			for _, content := range value.Content {
				switch block := content.(type) {
				case *ai.TextContent:
					texts = append(texts, block.Text)
				case *ai.ImageContent:
					hasImages = true
				}
			}
			textResult := strings.Join(texts, "\n")
			hasText := strings.TrimSpace(textResult) != "" // a bare "\r\n" is a 400
			callID, _ := splitResponsesToolCallID(value.ToolCallID)
			var output any
			if hasImages && modelSupportsImage(model) {
				parts := make([]any, 0, len(value.Content))
				if hasText {
					parts = append(parts, responsesInputText{Type: "input_text", Text: sanitizeText(textResult)})
				}
				for _, content := range value.Content {
					if block, ok := content.(*ai.ImageContent); ok {
						parts = append(parts, responsesInputImage{
							Type:     "input_image",
							Detail:   "auto",
							ImageURL: "data:" + block.MimeType + ";base64," + block.Data,
						})
					}
				}
				output = parts
			} else {
				text := textResult
				if !hasText {
					if hasImages {
						text = "(see attached image)"
					} else {
						text = "(no tool output)"
					}
				}
				output = sanitizeText(text)
			}
			outputType := "function_call_output"
			if _, custom := options.grammarToolInputProperties[value.ToolName]; custom {
				outputType = "custom_tool_call_output"
			}
			result = append(result, responsesFunctionCallOutput{Type: outputType, CallID: callID, Output: output})

		}
		messageIndex++
	}
	if options.configurationUpdateEffort != "" {
		pushConfigurationUpdate(options.configurationUpdateEffort)
	}
	return result, nil
}

func parseResponsesTextSignature(signature *string) (string, *string) {
	if signature == nil || *signature == "" {
		return "", nil
	}
	if strings.HasPrefix(*signature, "{") {
		var parsed map[string]json.RawMessage
		if json.Unmarshal([]byte(*signature), &parsed) == nil {
			var version float64
			var id string
			// Upstream checks `parsed.v === 1 && typeof parsed.id === "string"`,
			// so an empty id is accepted here and falls back to msg_pi_N at the
			// call site (OA-m7).
			if json.Unmarshal(parsed["v"], &version) == nil && version == 1 &&
				parsed["id"] != nil && json.Unmarshal(parsed["id"], &id) == nil {
				var phase string
				if json.Unmarshal(parsed["phase"], &phase) == nil && (phase == "commentary" || phase == "final_answer") {
					return id, &phase
				}
				return id, nil
			}
		}
	}
	return *signature, nil
}

func splitResponsesToolCallID(id string) (string, *string) {
	parts := strings.Split(id, "|")
	if len(parts) < 2 {
		return parts[0], nil
	}
	itemID := parts[1]
	return parts[0], &itemID
}

func normalizeResponsesToolCallID(id string, model *ai.Model, source *ai.AssistantMessage) string {
	if _, allowed := openAIResponsesToolCallProviders[model.Provider]; !allowed {
		return normalizeResponsesIDPart(id)
	}
	if !strings.Contains(id, "|") {
		return normalizeResponsesIDPart(id)
	}
	parts := strings.Split(id, "|")
	callID := normalizeResponsesIDPart(parts[0])
	itemID := parts[1]
	if source.Provider != model.Provider || source.API != model.API {
		itemID = "fc_" + shortHash(itemID)
	} else {
		itemID = normalizeResponsesIDPart(itemID)
	}
	if !strings.HasPrefix(itemID, "fc_") {
		itemID = normalizeResponsesIDPart("fc_" + itemID)
	}
	return callID + "|" + itemID
}

func normalizeResponsesIDPart(value string) string {
	units := utf16.Encode([]rune(value))
	var builder strings.Builder
	for _, unit := range units {
		char := byte('_')
		if unit <= 0x7f {
			candidate := byte(unit)
			if candidate >= 'a' && candidate <= 'z' || candidate >= 'A' && candidate <= 'Z' ||
				candidate >= '0' && candidate <= '9' || candidate == '_' || candidate == '-' {
				char = candidate
			}
		}
		builder.WriteByte(char)
	}
	result := builder.String()
	if len(result) > 64 {
		result = result[:64]
	}
	return strings.TrimRight(result, "_")
}

func shortHash(value string) string {
	var h1 uint32 = 0xdeadbeef
	var h2 uint32 = 0x41c6ce57
	for _, char := range utf16.Encode([]rune(value)) {
		h1 = (h1 ^ uint32(char)) * uint32(2654435761)
		h2 = (h2 ^ uint32(char)) * uint32(1597334677)
	}
	h1 = (h1^(h1>>16))*uint32(2246822507) ^ (h2^(h2>>13))*uint32(3266489909)
	h2 = (h2^(h2>>16))*uint32(2246822507) ^ (h1^(h1>>13))*uint32(3266489909)
	return strconv.FormatUint(uint64(h2), 36) + strconv.FormatUint(uint64(h1), 36)
}

type openAIResponsesProcessor struct {
	model                      *ai.Model
	output                     *ai.AssistantMessage
	options                    *OpenAIResponsesOptions
	sink                       eventSink
	grammarToolInputProperties map[string]string
	// applyServiceTierPricing mirrors upstream's opt-in pricing hook: only the
	// plain OpenAI and Codex streams pass applyServiceTierPricing to
	// processResponsesStream; Azure never does (OA-M2).
	applyServiceTierPricing  bool
	slots                    map[int]*responsesOutputSlot
	reasoningBlocksByID      map[string]*ai.ThinkingContent
	sawTerminalResponseEvent bool
}

type responsesOutputSlot struct {
	kind         string
	contentIndex int
	thinking     *ai.ThinkingContent
	text         *ai.TextContent
	toolCall     *ai.ToolCall
	partialJSON  string
	customInput  *responsesCustomInput
	accumulated  streamBuffer
}

type responsesCustomInput struct {
	property string
	buffer   grammarToolInputJSONBuffer
}

type responsesStreamEvent struct {
	Type        string          `json:"type"`
	OutputIndex int             `json:"output_index"`
	Delta       string          `json:"delta"`
	Arguments   string          `json:"arguments"`
	Input       string          `json:"input"`
	Code        json.RawMessage `json:"code"`
	Message     json.RawMessage `json:"message"`
	Item        json.RawMessage `json:"item"`
	Response    json.RawMessage `json:"response"`
}

// responsesEventTemplateValue renders an optional JSON member the way a
// JavaScript template literal would.
func responsesEventTemplateValue(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "undefined"
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return string(raw)
	}
	return openAIJSString(value)
}

type responsesOutputItemEnvelope struct {
	Type      string             `json:"type"`
	ID        *string            `json:"id"`
	CallID    *string            `json:"call_id"`
	Name      string             `json:"name"`
	Arguments string             `json:"arguments"`
	Input     *string            `json:"input"`
	Summary   []responsesText    `json:"summary"`
	Content   []responsesContent `json:"content"`
	Phase     *string            `json:"phase"`
	Namespace *string            `json:"namespace"`
}

type responsesText struct {
	Text string `json:"text"`
}

type responsesContent struct {
	Type    string `json:"type"`
	Text    string `json:"text"`
	Refusal string `json:"refusal"`
}

func newOpenAIResponsesProcessor(
	model *ai.Model,
	output *ai.AssistantMessage,
	options *OpenAIResponsesOptions,
	sink eventSink,
) *openAIResponsesProcessor {
	return &openAIResponsesProcessor{
		model:                   model,
		output:                  output,
		options:                 options,
		sink:                    sink,
		applyServiceTierPricing: true,
		slots:                   make(map[int]*responsesOutputSlot),
		reasoningBlocksByID:     make(map[string]*ai.ThinkingContent),
	}
}

func (processor *openAIResponsesProcessor) handle(raw json.RawMessage) error {
	var event responsesStreamEvent
	if err := json.Unmarshal(raw, &event); err != nil {
		return err
	}
	switch event.Type {
	case "response.created":
		var response struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(event.Response, &response) == nil && response.ID != "" {
			processor.output.ResponseID = &response.ID
		}
	case "response.output_item.added":
		if _, err := processor.createSlot(event.OutputIndex, event.Item); err != nil {
			return err
		}
	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		slot := processor.slot(event.OutputIndex, "thinking")
		if slot == nil {
			return nil
		}
		slot.thinking.Thinking = slot.accumulated.append(slot.thinking.Thinking, event.Delta)
		if !processor.sink(ai.ThinkingDeltaEvent{ContentIndex: slot.contentIndex, Delta: event.Delta, Partial: processor.output}) {
			return errStopSSE
		}
	case "response.reasoning_summary_part.done":
		slot := processor.slot(event.OutputIndex, "thinking")
		if slot == nil {
			return nil
		}
		slot.thinking.Thinking = slot.accumulated.append(slot.thinking.Thinking, "\n\n")
		if !processor.sink(ai.ThinkingDeltaEvent{ContentIndex: slot.contentIndex, Delta: "\n\n", Partial: processor.output}) {
			return errStopSSE
		}
	case "response.output_text.delta", "response.refusal.delta":
		slot := processor.slot(event.OutputIndex, "text")
		if slot == nil {
			return nil
		}
		slot.text.Text = slot.accumulated.append(slot.text.Text, event.Delta)
		if !processor.sink(ai.TextDeltaEvent{ContentIndex: slot.contentIndex, Delta: event.Delta, Partial: processor.output}) {
			return errStopSSE
		}
	case "response.function_call_arguments.delta":
		slot := processor.slot(event.OutputIndex, "toolCall")
		if slot == nil || slot.customInput != nil {
			return nil
		}
		slot.partialJSON = slot.accumulated.append(slot.partialJSON, event.Delta)
		if slot.accumulated.shouldParse() {
			setStreamingToolArguments(slot.toolCall, slot.partialJSON)
		}
		if !processor.sink(ai.ToolCallDeltaEvent{ContentIndex: slot.contentIndex, Delta: event.Delta, Partial: processor.output}) {
			return errStopSSE
		}
	case "response.function_call_arguments.done":
		slot := processor.slot(event.OutputIndex, "toolCall")
		if slot == nil || slot.customInput != nil {
			return nil
		}
		previous := slot.partialJSON
		slot.partialJSON = event.Arguments
		setStreamingToolArguments(slot.toolCall, slot.partialJSON)
		if strings.HasPrefix(event.Arguments, previous) {
			delta := strings.TrimPrefix(event.Arguments, previous)
			if delta != "" && !processor.sink(ai.ToolCallDeltaEvent{ContentIndex: slot.contentIndex, Delta: delta, Partial: processor.output}) {
				return errStopSSE
			}
		}
	case "response.custom_tool_call_input.delta":
		slot := processor.slot(event.OutputIndex, "toolCall")
		if slot == nil || slot.customInput == nil {
			return nil
		}
		current, _ := slot.toolCall.Arguments[slot.customInput.property].(string)
		return processor.appendCustomToolCallInput(slot, current+event.Delta, false)
	case "response.custom_tool_call_input.done":
		slot := processor.slot(event.OutputIndex, "toolCall")
		if slot == nil || slot.customInput == nil {
			return nil
		}
		return processor.appendCustomToolCallInput(slot, event.Input, true)
	case "response.output_item.done":
		return processor.finishItem(event.OutputIndex, event.Item)
	case "response.completed", "response.incomplete":
		processor.sawTerminalResponseEvent = true
		return processor.finalizeResponse(event.Response)
	case "error":
		return fmt.Errorf("Error Code %s: %s", responsesEventTemplateValue(event.Code), responsesEventTemplateValue(event.Message))
	case "response.failed":
		processor.sawTerminalResponseEvent = true
		processor.captureFailedRawStopReason(event.Response)
		return responsesFailedError(event.Response)
	}
	return nil
}

func (processor *openAIResponsesProcessor) captureFailedRawStopReason(raw json.RawMessage) {
	var response struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(raw, &response) == nil && response.Status != "" {
		processor.output.RawStopReason = &response.Status
	}
}

func (processor *openAIResponsesProcessor) slot(outputIndex int, kind string) *responsesOutputSlot {
	slot := processor.slots[outputIndex]
	if slot == nil || slot.kind != kind {
		return nil
	}
	return slot
}

func (processor *openAIResponsesProcessor) appendCustomToolCallInput(
	slot *responsesOutputSlot,
	nextInput string,
	closeInput bool,
) error {
	customInput := slot.customInput
	if customInput == nil {
		return nil
	}
	delta, err := appendGrammarToolInputJSONDelta(&customInput.buffer, customInput.property, nextInput, closeInput)
	if err != nil {
		return err
	}
	slot.toolCall.Arguments = map[string]any{customInput.property: nextInput}
	if delta != nil && !processor.sink(ai.ToolCallDeltaEvent{
		ContentIndex: slot.contentIndex, Delta: *delta, Partial: processor.output,
	}) {
		return errStopSSE
	}
	return nil
}

func (processor *openAIResponsesProcessor) createSlot(outputIndex int, raw json.RawMessage) (*responsesOutputSlot, error) {
	var item responsesOutputItemEnvelope
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, err
	}
	processor.applyMessagePhaseStopReason(item)
	var slot *responsesOutputSlot
	switch item.Type {
	case "reasoning":
		block := &ai.ThinkingContent{Thinking: ""}
		processor.output.Content = append(processor.output.Content, block)
		slot = &responsesOutputSlot{kind: "thinking", contentIndex: len(processor.output.Content) - 1, thinking: block}
		processor.slots[outputIndex] = slot
		if !processor.sink(ai.ThinkingStartEvent{ContentIndex: slot.contentIndex, Partial: processor.output}) {
			return nil, errStopSSE
		}
	case "message":
		block := &ai.TextContent{Text: ""}
		processor.output.Content = append(processor.output.Content, block)
		slot = &responsesOutputSlot{kind: "text", contentIndex: len(processor.output.Content) - 1, text: block}
		processor.slots[outputIndex] = slot
		if !processor.sink(ai.TextStartEvent{ContentIndex: slot.contentIndex, Partial: processor.output}) {
			return nil, errStopSSE
		}
	case "function_call":
		callID := "undefined"
		if item.CallID != nil {
			callID = *item.CallID
		}
		itemID := "undefined"
		if item.ID != nil {
			itemID = *item.ID
		}
		block := &ai.ToolCall{ID: callID + "|" + itemID, Name: item.Name, Arguments: map[string]any{}, Namespace: item.Namespace}
		processor.output.Content = append(processor.output.Content, block)
		slot = &responsesOutputSlot{
			kind:         "toolCall",
			contentIndex: len(processor.output.Content) - 1,
			toolCall:     block,
			partialJSON:  item.Arguments,
		}
		if item.Arguments != "" {
			setStreamingToolArguments(block, item.Arguments)
		}
		processor.slots[outputIndex] = slot
		if !processor.sink(ai.ToolCallStartEvent{ContentIndex: slot.contentIndex, Partial: processor.output}) {
			return nil, errStopSSE
		}
	case "custom_tool_call":
		callID := "undefined"
		if item.CallID != nil {
			callID = *item.CallID
		}
		itemID := "undefined"
		if item.ID != nil {
			itemID = *item.ID
		}
		property := processor.grammarToolInputProperties[item.Name]
		if property == "" {
			property = "input"
		}
		input := ""
		if item.Input != nil {
			input = *item.Input
		}
		block := &ai.ToolCall{
			ID: callID + "|" + itemID, Name: item.Name, Arguments: map[string]any{property: input},
			Namespace: item.Namespace,
		}
		processor.output.Content = append(processor.output.Content, block)
		slot = &responsesOutputSlot{
			kind: "toolCall", contentIndex: len(processor.output.Content) - 1, toolCall: block,
			customInput: &responsesCustomInput{property: property},
		}
		processor.slots[outputIndex] = slot
		if !processor.sink(ai.ToolCallStartEvent{ContentIndex: slot.contentIndex, Partial: processor.output}) {
			return nil, errStopSSE
		}
	}
	return slot, nil
}

func (processor *openAIResponsesProcessor) getOrCreateSlot(outputIndex int, raw json.RawMessage) (*responsesOutputSlot, error) {
	if slot := processor.slots[outputIndex]; slot != nil {
		return slot, nil
	}
	return processor.createSlot(outputIndex, raw)
}

func (processor *openAIResponsesProcessor) finishItem(outputIndex int, raw json.RawMessage) error {
	var item responsesOutputItemEnvelope
	if err := json.Unmarshal(raw, &item); err != nil {
		return err
	}
	processor.applyMessagePhaseStopReason(item)
	slot, err := processor.getOrCreateSlot(outputIndex, raw)
	if err != nil || slot == nil {
		return err
	}
	switch item.Type {
	case "reasoning":
		if slot.kind != "thinking" {
			return nil
		}
		summary := joinResponsesText(item.Summary)
		content := joinResponsesContentText(item.Content)
		if summary != "" {
			slot.thinking.Thinking = summary
		} else if content != "" {
			slot.thinking.Thinking = content
		}
		signature, err := compactResponsesJSON(raw)
		if err != nil {
			return err
		}
		slot.thinking.ThinkingSignature = &signature
		if item.ID != nil {
			processor.reasoningBlocksByID[*item.ID] = slot.thinking
		}
		if !processor.sink(ai.ThinkingEndEvent{ContentIndex: slot.contentIndex, Content: slot.thinking.Thinking, Partial: processor.output}) {
			return errStopSSE
		}
		delete(processor.slots, outputIndex)
	case "message":
		if slot.kind != "text" {
			return nil
		}
		var builder strings.Builder
		for _, content := range item.Content {
			if content.Type == "output_text" {
				builder.WriteString(content.Text)
			} else {
				builder.WriteString(content.Refusal)
			}
		}
		slot.text.Text = builder.String()
		id := ""
		if item.ID != nil {
			id = *item.ID
		}
		// Upstream only stores a truthy phase, so an empty phase is omitted
		// from the signature like a missing one (OA-m7).
		phase := item.Phase
		if phase != nil && *phase == "" {
			phase = nil
		}
		signaturePayload := struct {
			Version int     `json:"v"`
			ID      string  `json:"id"`
			Phase   *string `json:"phase,omitempty"`
		}{Version: 1, ID: id, Phase: phase}
		encoded, err := ai.Marshal(signaturePayload)
		if err != nil {
			return err
		}
		signature := string(encoded)
		slot.text.TextSignature = &signature
		if !processor.sink(ai.TextEndEvent{ContentIndex: slot.contentIndex, Content: slot.text.Text, Partial: processor.output}) {
			return errStopSSE
		}
		delete(processor.slots, outputIndex)
	case "function_call":
		if slot.kind != "toolCall" || slot.customInput != nil {
			return nil
		}
		arguments := item.Arguments
		if arguments == "" {
			arguments = slot.partialJSON
		}
		finishToolArguments(slot.toolCall, arguments)
		if item.Namespace != nil {
			slot.toolCall.Namespace = item.Namespace
		}
		if !processor.sink(ai.ToolCallEndEvent{ContentIndex: slot.contentIndex, ToolCall: slot.toolCall, Partial: processor.output}) {
			return errStopSSE
		}
		delete(processor.slots, outputIndex)
	case "custom_tool_call":
		if slot.kind != "toolCall" || slot.customInput == nil {
			return nil
		}
		input, _ := slot.toolCall.Arguments[slot.customInput.property].(string)
		if item.Input != nil {
			input = *item.Input
		}
		if err := processor.appendCustomToolCallInput(slot, input, true); err != nil {
			return err
		}
		if item.Namespace != nil {
			slot.toolCall.Namespace = item.Namespace
		}
		slot.customInput = nil
		if !processor.sink(ai.ToolCallEndEvent{ContentIndex: slot.contentIndex, ToolCall: slot.toolCall, Partial: processor.output}) {
			return errStopSSE
		}
		delete(processor.slots, outputIndex)
	}
	// Upstream deletes the slot only inside the matched branches above, so a
	// done event for an unhandled item type leaves existing slots alone (OA-m7).
	return nil
}

func (processor *openAIResponsesProcessor) applyMessagePhaseStopReason(item responsesOutputItemEnvelope) {
	if item.Type == "message" && item.Phase != nil && *item.Phase == "final_answer" {
		processor.output.StopReason = ai.StopReasonStop
	}
}

func joinResponsesText(items []responsesText) string {
	values := make([]string, len(items))
	for index, item := range items {
		values[index] = item.Text
	}
	return strings.Join(values, "\n\n")
}

func joinResponsesContentText(items []responsesContent) string {
	values := make([]string, len(items))
	for index, item := range items {
		values[index] = item.Text
	}
	return strings.Join(values, "\n\n")
}

func compactResponsesJSON(raw json.RawMessage) (string, error) {
	normalized, err := ai.NormalizeJSONStringifyJSON(raw)
	if err != nil {
		return "", err
	}
	return string(normalized), nil
}

type responsesTerminalResponse struct {
	ID                string                      `json:"id"`
	Status            string                      `json:"status"`
	ServiceTier       *string                     `json:"service_tier"`
	Usage             *responsesUsage             `json:"usage"`
	Output            []json.RawMessage           `json:"output"`
	Error             *responsesTerminalError     `json:"error"`
	IncompleteDetails *responsesIncompleteDetails `json:"incomplete_details"`
}

type responsesUsage struct {
	InputTokens        int64                        `json:"input_tokens"`
	OutputTokens       int64                        `json:"output_tokens"`
	TotalTokens        int64                        `json:"total_tokens"`
	InputTokenDetails  *responsesInputTokenDetails  `json:"input_tokens_details"`
	OutputTokenDetails *responsesOutputTokenDetails `json:"output_tokens_details"`
}

type responsesInputTokenDetails struct {
	CachedTokens     int64 `json:"cached_tokens"`
	CacheWriteTokens int64 `json:"cache_write_tokens"`
}

type responsesOutputTokenDetails struct {
	ReasoningTokens int64 `json:"reasoning_tokens"`
}

type responsesTerminalError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type responsesIncompleteDetails struct {
	Reason string `json:"reason"`
}

func (processor *openAIResponsesProcessor) finalizeResponse(raw json.RawMessage) error {
	var response responsesTerminalResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		return err
	}
	processor.backfillReasoningSignatures(response.Output)
	if response.ID != "" {
		processor.output.ResponseID = &response.ID
	}
	if response.Usage != nil {
		cacheRead := int64(0)
		cacheWrite := int64(0)
		if response.Usage.InputTokenDetails != nil {
			cacheRead = response.Usage.InputTokenDetails.CachedTokens
			cacheWrite = response.Usage.InputTokenDetails.CacheWriteTokens
		}
		reasoning := int64(0)
		if response.Usage.OutputTokenDetails != nil {
			reasoning = response.Usage.OutputTokenDetails.ReasoningTokens
		}
		processor.output.Usage = ai.Usage{
			Input:       max(0, response.Usage.InputTokens-cacheRead-cacheWrite),
			Output:      response.Usage.OutputTokens,
			CacheRead:   cacheRead,
			CacheWrite:  cacheWrite,
			Reasoning:   &reasoning,
			TotalTokens: response.Usage.TotalTokens,
			Cost:        ai.Cost{},
		}
	}
	calculateCost(processor.model, &processor.output.Usage)
	if processor.applyServiceTierPricing {
		serviceTier := response.ServiceTier
		if serviceTier == nil && processor.options != nil {
			serviceTier = processor.options.ServiceTier
		}
		if serviceTier != nil {
			applyResponsesServiceTierPricing(&processor.output.Usage, *serviceTier, processor.model)
		}
	}
	// For incomplete responses, retain the provider's specific reason so
	// max-output truncation and content filtering stay distinct.
	incompleteReason := ""
	if response.IncompleteDetails != nil {
		incompleteReason = response.IncompleteDetails.Reason
	}
	if response.Status != "" {
		rawStopReason := response.Status
		if incompleteReason != "" {
			rawStopReason = response.Status + "." + incompleteReason
		}
		processor.output.RawStopReason = &rawStopReason
	}
	stopReason, errorMessage, err := mapResponsesStopReason(response.Status, incompleteReason)
	if err != nil {
		return err
	}
	processor.output.StopReason = stopReason
	processor.output.ErrorMessage = errorMessage
	if stopReason == ai.StopReasonStop {
		for _, content := range processor.output.Content {
			if _, ok := content.(*ai.ToolCall); ok {
				processor.output.StopReason = ai.StopReasonToolUse
				break
			}
		}
	}
	// Every tool call in the final message runs, so refuse calls whose
	// output_item.done never arrived (arguments cut off, or mixed up by a
	// server that omits output_index): finished items have no slot left.
	if processor.output.StopReason == ai.StopReasonToolUse {
		for _, index := range slices.Sorted(maps.Keys(processor.slots)) {
			if slot := processor.slots[index]; slot.kind == "toolCall" {
				return fmt.Errorf("OpenAI Responses stream completed with an unfinished tool call: %s (%s)", slot.toolCall.Name, slot.toolCall.ID)
			}
		}
	}
	return nil
}

func mapResponsesStopReason(status, incompleteReason string) (ai.StopReason, *string, error) {
	switch status {
	case "", "completed", "in_progress", "queued":
		return ai.StopReasonStop, nil, nil
	case "incomplete":
		if incompleteReason == "max_output_tokens" {
			return ai.StopReasonLength, nil, nil
		}
		message := "Response incomplete without a provider reason"
		if incompleteReason != "" {
			message = "Response incomplete: " + incompleteReason
		}
		return ai.StopReasonError, &message, nil
	case "failed", "cancelled":
		return ai.StopReasonError, nil, nil
	default:
		return "", nil, fmt.Errorf("Unhandled stop reason: %s", status) //nolint:staticcheck // Exact upstream error text is observable.
	}
}

func applyResponsesServiceTierPricing(usage *ai.Usage, serviceTier string, model *ai.Model) {
	multiplier := 1.0
	switch serviceTier {
	case "flex":
		multiplier = 0.5
	case "priority", "fast":
		multiplier = 2
		if model.ID == "gpt-5.5" {
			multiplier = 2.5
		}
	}
	if multiplier == 1 {
		return
	}
	usage.Cost.Input *= multiplier
	usage.Cost.Output *= multiplier
	usage.Cost.CacheRead *= multiplier
	usage.Cost.CacheWrite *= multiplier
	usage.Cost.Total = ai.TotalCost(usage.Cost)
}

func responsesFailedError(raw json.RawMessage) error {
	var response responsesTerminalResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		return err
	}
	if response.Error != nil {
		code := response.Error.Code
		if code == "" {
			code = "unknown"
		}
		message := response.Error.Message
		if message == "" {
			message = "no message"
		}
		return fmt.Errorf("%s: %s", code, message)
	}
	if response.IncompleteDetails != nil && response.IncompleteDetails.Reason != "" {
		return fmt.Errorf("incomplete: %s", response.IncompleteDetails.Reason)
	}
	return errors.New("Unknown error (no error details in response)") //nolint:staticcheck // Exact upstream error text is observable.
}

func (processor *openAIResponsesProcessor) backfillReasoningSignatures(items []json.RawMessage) {
	for _, raw := range items {
		var item struct {
			Type             string  `json:"type"`
			ID               string  `json:"id"`
			EncryptedContent *string `json:"encrypted_content"`
		}
		if json.Unmarshal(raw, &item) != nil || item.Type != "reasoning" || item.EncryptedContent == nil || *item.EncryptedContent == "" {
			continue
		}
		block := processor.reasoningBlocksByID[item.ID]
		if block == nil || block.ThinkingSignature == nil || *block.ThinkingSignature == "" {
			continue
		}
		var stored map[string]json.RawMessage
		if json.Unmarshal([]byte(*block.ThinkingSignature), &stored) != nil {
			continue
		}
		if current, ok := stored["encrypted_content"]; ok {
			var value string
			if json.Unmarshal(current, &value) == nil && value != "" {
				continue
			}
		}
		encoded, err := ai.Marshal(*item.EncryptedContent)
		if err != nil {
			continue
		}
		updated, ok := setResponsesObjectField(*block.ThinkingSignature, "encrypted_content", encoded)
		if ok {
			block.ThinkingSignature = &updated
		}
	}
}

func setResponsesObjectField(object, name string, value []byte) (string, bool) {
	normalized, err := ai.NormalizeJSONStringifyJSON([]byte(object))
	if err != nil {
		return "", false
	}
	members, ok := jsonwire.ParseRawObject(normalized)
	if !ok || !json.Valid(value) {
		return "", false
	}
	members.Set(name, value)
	encoded, _ := members.MarshalJSON()
	return string(encoded), true
}
