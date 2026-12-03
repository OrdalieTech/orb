package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/internal/jsonschema"
	"github.com/OrdalieTech/orb/internal/jsonwire"
	"github.com/OrdalieTech/orb/internal/lazyregexp"
)

var (
	googleMajorVersionPattern = lazyregexp.New(`gemini(?:-live)?-(\d+)`)
	// Standard or URL-safe base64: proto3 JSON accepts both, and some Gemini-compatible hosts send the latter.
	googleBase64SignaturePattern = lazyregexp.New(`^[A-Za-z0-9+/_-]+={0,2}$`)
)

type GoogleContent struct {
	Parts []GooglePart `json:"parts"`
	Role  string       `json:"role"`
}

type GooglePart struct {
	Text             *string                 `json:"text,omitempty"`
	InlineData       *GoogleInlineData       `json:"inlineData,omitempty"`
	FunctionCall     *GoogleFunctionCall     `json:"functionCall,omitempty"`
	FunctionResponse *GoogleFunctionResponse `json:"functionResponse,omitempty"`
	Thought          bool                    `json:"thought,omitempty"`
	ThoughtSignature *string                 `json:"thoughtSignature,omitempty"`
}

type GoogleInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type GoogleFunctionCall struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
	ID   string          `json:"id,omitempty"`
}

type GoogleFunctionResponse struct {
	Name     string                       `json:"name"`
	Response GoogleFunctionResponseValue  `json:"response"`
	Parts    []GoogleFunctionResponsePart `json:"parts,omitempty"`
	ID       string                       `json:"id,omitempty"`
}

type GoogleFunctionResponsePart struct {
	InlineData *GoogleFunctionResponseInlineData `json:"inlineData,omitempty"`
}

type GoogleFunctionResponseInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type GoogleFunctionResponseValue struct {
	Output *string `json:"output,omitempty"`
	Error  *string `json:"error,omitempty"`
}

type GoogleFunctionDeclaration struct {
	Name                 string            `json:"name"`
	Description          string            `json:"description"`
	ParametersJSONSchema jsonschema.Schema `json:"parametersJsonSchema"`
}

type GoogleTool struct {
	ComputerUse           json.RawMessage             `json:"computerUse,omitempty"`
	FileSearch            json.RawMessage             `json:"fileSearch,omitempty"`
	GoogleSearch          json.RawMessage             `json:"googleSearch,omitempty"`
	GoogleMaps            json.RawMessage             `json:"googleMaps,omitempty"`
	CodeExecution         json.RawMessage             `json:"codeExecution,omitempty"`
	FunctionDeclarations  []GoogleFunctionDeclaration `json:"functionDeclarations,omitempty"`
	GoogleSearchRetrieval json.RawMessage             `json:"googleSearchRetrieval,omitempty"`
	URLContext            json.RawMessage             `json:"urlContext,omitempty"`
	MCPServers            json.RawMessage             `json:"mcpServers,omitempty"`
}

type GoogleFunctionCallingConfig struct {
	AllowedFunctionNames []string        `json:"allowedFunctionNames,omitempty"`
	Mode                 string          `json:"mode,omitempty"`
	StreamArguments      json.RawMessage `json:"streamFunctionCallArguments,omitempty"`
}

type GoogleToolConfig struct {
	RetrievalConfig                  json.RawMessage              `json:"retrievalConfig,omitempty"`
	FunctionCallingConfig            *GoogleFunctionCallingConfig `json:"functionCallingConfig,omitempty"`
	IncludeServerSideToolInvocations *bool                        `json:"includeServerSideToolInvocations,omitempty"`
}

type GoogleThinkingConfig struct {
	IncludeThoughts *bool                `json:"includeThoughts,omitempty"`
	ThinkingBudget  *int64               `json:"thinkingBudget,omitempty"`
	ThinkingLevel   *GoogleThinkingLevel `json:"thinkingLevel,omitempty"`
}

type GoogleSafetySetting struct {
	Category  string `json:"category"`
	Threshold string `json:"threshold"`
}

type GoogleGenerateContentConfig struct {
	Temperature                *float64              `json:"temperature,omitempty"`
	TopP                       *float64              `json:"topP,omitempty"`
	TopK                       *float64              `json:"topK,omitempty"`
	CandidateCount             *int64                `json:"candidateCount,omitempty"`
	MaxOutputTokens            *float64              `json:"maxOutputTokens,omitempty"`
	StopSequences              []string              `json:"stopSequences,omitempty"`
	ResponseLogprobs           *bool                 `json:"responseLogprobs,omitempty"`
	Logprobs                   *int64                `json:"logprobs,omitempty"`
	PresencePenalty            *float64              `json:"presencePenalty,omitempty"`
	FrequencyPenalty           *float64              `json:"frequencyPenalty,omitempty"`
	Seed                       *int64                `json:"seed,omitempty"`
	ResponseMimeType           *string               `json:"responseMimeType,omitempty"`
	ResponseSchema             json.RawMessage       `json:"responseSchema,omitempty"`
	ResponseJSONSchema         json.RawMessage       `json:"responseJsonSchema,omitempty"`
	SafetySettings             []GoogleSafetySetting `json:"safetySettings,omitempty"`
	SystemInstruction          json.RawMessage       `json:"systemInstruction,omitempty"`
	Tools                      []GoogleTool          `json:"tools,omitempty"`
	ToolConfig                 *GoogleToolConfig     `json:"toolConfig,omitempty"`
	CachedContent              *string               `json:"cachedContent,omitempty"`
	ResponseModalities         []string              `json:"responseModalities,omitempty"`
	MediaResolution            *string               `json:"mediaResolution,omitempty"`
	SpeechConfig               json.RawMessage       `json:"speechConfig,omitempty"`
	ThinkingConfig             *GoogleThinkingConfig `json:"thinkingConfig,omitempty"`
	ImageConfig                json.RawMessage       `json:"imageConfig,omitempty"`
	EnableEnhancedCivicAnswers *bool                 `json:"enableEnhancedCivicAnswers,omitempty"`
	ServiceTier                *string               `json:"serviceTier,omitempty"`
}

type GoogleGenerateContentParameters struct {
	Model    string                      `json:"model"`
	Contents []GoogleContent             `json:"contents"`
	Config   GoogleGenerateContentConfig `json:"config"`
}

type googleDecodedParameters struct {
	Model    string          `json:"model"`
	Contents json.RawMessage `json:"contents"`
	Config   json.RawMessage `json:"config"`
}

type googleRawGenerateContentConfig struct {
	SystemInstruction          json.RawMessage `json:"systemInstruction"`
	Temperature                json.RawMessage `json:"temperature"`
	TopP                       json.RawMessage `json:"topP"`
	TopK                       json.RawMessage `json:"topK"`
	CandidateCount             json.RawMessage `json:"candidateCount"`
	MaxOutputTokens            json.RawMessage `json:"maxOutputTokens"`
	StopSequences              json.RawMessage `json:"stopSequences"`
	ResponseLogprobs           json.RawMessage `json:"responseLogprobs"`
	Logprobs                   json.RawMessage `json:"logprobs"`
	PresencePenalty            json.RawMessage `json:"presencePenalty"`
	FrequencyPenalty           json.RawMessage `json:"frequencyPenalty"`
	Seed                       json.RawMessage `json:"seed"`
	ResponseMimeType           json.RawMessage `json:"responseMimeType"`
	ResponseSchema             json.RawMessage `json:"responseSchema"`
	ResponseJSONSchema         json.RawMessage `json:"responseJsonSchema"`
	RoutingConfig              json.RawMessage `json:"routingConfig"`
	ModelSelectionConfig       json.RawMessage `json:"modelSelectionConfig"`
	SafetySettings             json.RawMessage `json:"safetySettings"`
	Tools                      json.RawMessage `json:"tools"`
	ToolConfig                 json.RawMessage `json:"toolConfig"`
	Labels                     json.RawMessage `json:"labels"`
	CachedContent              json.RawMessage `json:"cachedContent"`
	ResponseModalities         json.RawMessage `json:"responseModalities"`
	MediaResolution            json.RawMessage `json:"mediaResolution"`
	SpeechConfig               json.RawMessage `json:"speechConfig"`
	AudioTimestamp             json.RawMessage `json:"audioTimestamp"`
	ThinkingConfig             json.RawMessage `json:"thinkingConfig"`
	ImageConfig                json.RawMessage `json:"imageConfig"`
	EnableEnhancedCivicAnswers json.RawMessage `json:"enableEnhancedCivicAnswers"`
	ModelArmorConfig           json.RawMessage `json:"modelArmorConfig"`
	ServiceTier                json.RawMessage `json:"serviceTier"`
}

type googleWireRequest struct {
	Contents          json.RawMessage             `json:"contents,omitempty"`
	SystemInstruction json.RawMessage             `json:"systemInstruction,omitempty"`
	SafetySettings    json.RawMessage             `json:"safetySettings,omitempty"`
	Tools             json.RawMessage             `json:"tools,omitempty"`
	ToolConfig        json.RawMessage             `json:"toolConfig,omitempty"`
	CachedContent     json.RawMessage             `json:"cachedContent,omitempty"`
	ServiceTier       json.RawMessage             `json:"serviceTier,omitempty"`
	GenerationConfig  *googleWireGenerationConfig `json:"generationConfig,omitempty"`
}

type googleWireGenerationConfig struct {
	Temperature                json.RawMessage `json:"temperature,omitempty"`
	TopP                       json.RawMessage `json:"topP,omitempty"`
	TopK                       json.RawMessage `json:"topK,omitempty"`
	CandidateCount             json.RawMessage `json:"candidateCount,omitempty"`
	MaxOutputTokens            json.RawMessage `json:"maxOutputTokens,omitempty"`
	StopSequences              json.RawMessage `json:"stopSequences,omitempty"`
	ResponseLogprobs           json.RawMessage `json:"responseLogprobs,omitempty"`
	Logprobs                   json.RawMessage `json:"logprobs,omitempty"`
	PresencePenalty            json.RawMessage `json:"presencePenalty,omitempty"`
	FrequencyPenalty           json.RawMessage `json:"frequencyPenalty,omitempty"`
	Seed                       json.RawMessage `json:"seed,omitempty"`
	ResponseMimeType           json.RawMessage `json:"responseMimeType,omitempty"`
	ResponseSchema             json.RawMessage `json:"responseSchema,omitempty"`
	ResponseJSONSchema         json.RawMessage `json:"responseJsonSchema,omitempty"`
	ResponseModalities         json.RawMessage `json:"responseModalities,omitempty"`
	MediaResolution            json.RawMessage `json:"mediaResolution,omitempty"`
	SpeechConfig               json.RawMessage `json:"speechConfig,omitempty"`
	ThinkingConfig             json.RawMessage `json:"thinkingConfig,omitempty"`
	ImageConfig                json.RawMessage `json:"imageConfig,omitempty"`
	EnableEnhancedCivicAnswers json.RawMessage `json:"enableEnhancedCivicAnswers,omitempty"`
}

func buildGoogleParameters(model *ai.Model, requestContext ai.Context, options *GoogleOptions) (GoogleGenerateContentParameters, error) {
	requestContext = collapseProviderContext(requestContext)
	contents, err := convertGoogleMessages(model, requestContext)
	if err != nil {
		return GoogleGenerateContentParameters{}, err
	}
	config := GoogleGenerateContentConfig{}
	if options != nil {
		config.Temperature = options.Temperature
		config.MaxOutputTokens = options.MaxTokens
	}
	if requestContext.SystemPrompt != nil && *requestContext.SystemPrompt != "" {
		value := sanitizeText(*requestContext.SystemPrompt)
		encoded, err := ai.Marshal(value)
		if err != nil {
			return GoogleGenerateContentParameters{}, err
		}
		config.SystemInstruction = encoded
	}
	if requestContext.Tools != nil && len(*requestContext.Tools) > 0 {
		supportsStrictMode := supportsGoogleStrictToolSampling(model)
		toolChoice := GoogleToolChoice("")
		if options != nil {
			toolChoice = options.ToolChoice
		}
		mode, includeMode, err := resolveGoogleFunctionCallingMode(*requestContext.Tools, toolChoice, supportsStrictMode)
		if err != nil {
			return GoogleGenerateContentParameters{}, err
		}
		if config.Tools, err = convertGoogleTools(*requestContext.Tools, supportsStrictMode); err != nil {
			return GoogleGenerateContentParameters{}, err
		}
		if includeMode {
			config.ToolConfig = &GoogleToolConfig{FunctionCallingConfig: &GoogleFunctionCallingConfig{Mode: mode}}
		}
	}
	if model.Reasoning && options != nil && options.Thinking != nil {
		if options.Thinking.Enabled {
			include := true
			config.ThinkingConfig = &GoogleThinkingConfig{IncludeThoughts: &include}
			if options.Thinking.Level != nil {
				config.ThinkingConfig.ThinkingLevel = options.Thinking.Level
			} else {
				config.ThinkingConfig.ThinkingBudget = options.Thinking.BudgetTokens
			}
		} else {
			config.ThinkingConfig = disabledGoogleThinkingConfig(model)
		}
	}
	return GoogleGenerateContentParameters{Model: model.ID, Contents: contents, Config: config}, nil
}

func googleWirePayload(parameters googleDecodedParameters) (googleWireRequest, error) {
	contents, err := googleWireContents(parameters.Contents)
	if err != nil {
		return googleWireRequest{}, err
	}
	wire := googleWireRequest{Contents: contents}
	if !googleRawPresent(parameters.Config) {
		return wire, nil
	}
	var config googleRawGenerateContentConfig
	if err := json.Unmarshal(parameters.Config, &config); err != nil {
		return googleWireRequest{}, err
	}
	systemInstruction, err := googleSystemInstruction(config.SystemInstruction)
	if err != nil {
		return googleWireRequest{}, err
	}
	responseSchema := config.ResponseSchema
	responseJSONSchema := config.ResponseJSONSchema
	if googleSchemaHasDollar(responseSchema) && !jsTruthy(responseJSONSchema) {
		responseJSONSchema, responseSchema = responseSchema, nil
	}
	responseSchema, err = normalizeGoogleResponseSchema(responseSchema)
	if err != nil {
		return googleWireRequest{}, err
	}
	if len(config.RoutingConfig) > 0 {
		return googleWireRequest{}, errors.New("routingConfig parameter is not supported in Gemini API.") //nolint:staticcheck // Exact SDK text.
	}
	if len(config.ModelSelectionConfig) > 0 {
		return googleWireRequest{}, errors.New("modelSelectionConfig parameter is not supported in Gemini API.") //nolint:staticcheck // Exact SDK text.
	}
	safetySettings, err := googleSafetySettings(config.SafetySettings)
	if err != nil {
		return googleWireRequest{}, err
	}
	tools, err := googleWireTools(config.Tools)
	if err != nil {
		return googleWireRequest{}, err
	}
	toolConfig, err := googleWireToolConfig(config.ToolConfig)
	if err != nil {
		return googleWireRequest{}, err
	}
	if len(config.Labels) > 0 {
		return googleWireRequest{}, errors.New("labels parameter is not supported in Gemini API.") //nolint:staticcheck // Exact SDK text.
	}
	cachedContent, err := googleCachedContentName(config.CachedContent)
	if err != nil {
		return googleWireRequest{}, err
	}
	speechConfig, err := googleSpeechConfig(config.SpeechConfig)
	if err != nil {
		return googleWireRequest{}, err
	}
	if len(config.AudioTimestamp) > 0 {
		return googleWireRequest{}, errors.New("audioTimestamp parameter is not supported in Gemini API.") //nolint:staticcheck // Exact SDK text.
	}
	imageConfig, err := googleImageConfig(config.ImageConfig)
	if err != nil {
		return googleWireRequest{}, err
	}
	if len(config.ModelArmorConfig) > 0 {
		return googleWireRequest{}, errors.New("modelArmorConfig parameter is not supported in Gemini API.") //nolint:staticcheck // Exact SDK text.
	}
	wire.SystemInstruction = systemInstruction
	wire.SafetySettings = safetySettings
	wire.Tools = tools
	wire.ToolConfig = toolConfig
	wire.CachedContent = cachedContent
	wire.ServiceTier = googleNonNullRaw(config.ServiceTier)
	wire.GenerationConfig = &googleWireGenerationConfig{
		Temperature: googleNonNullRaw(config.Temperature), TopP: googleNonNullRaw(config.TopP),
		TopK: googleNonNullRaw(config.TopK), CandidateCount: googleNonNullRaw(config.CandidateCount),
		MaxOutputTokens: googleNonNullRaw(config.MaxOutputTokens), StopSequences: googleNonNullRaw(config.StopSequences),
		ResponseLogprobs: googleNonNullRaw(config.ResponseLogprobs), Logprobs: googleNonNullRaw(config.Logprobs),
		PresencePenalty: googleNonNullRaw(config.PresencePenalty), FrequencyPenalty: googleNonNullRaw(config.FrequencyPenalty),
		Seed: googleNonNullRaw(config.Seed), ResponseMimeType: googleNonNullRaw(config.ResponseMimeType),
		ResponseSchema: responseSchema, ResponseJSONSchema: googleNonNullRaw(responseJSONSchema),
		ResponseModalities: googleNonNullRaw(config.ResponseModalities), MediaResolution: googleNonNullRaw(config.MediaResolution),
		SpeechConfig: speechConfig, ThinkingConfig: googleNonNullRaw(config.ThinkingConfig),
		ImageConfig: imageConfig, EnableEnhancedCivicAnswers: googleNonNullRaw(config.EnableEnhancedCivicAnswers),
	}
	return wire, nil
}

func googleSystemInstruction(value json.RawMessage) (json.RawMessage, error) {
	trimmed := strings.TrimSpace(string(value))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	type content struct {
		Parts []json.RawMessage `json:"parts"`
		Role  *string           `json:"role,omitempty"`
	}
	if trimmed[0] == '{' {
		if googleRawIsContent(value) {
			return googleWireContent(value)
		}
	}
	parts, err := googleSystemParts(value)
	if err != nil {
		return nil, err
	}
	role := "user"
	return ai.Marshal(content{Parts: parts, Role: &role})
}

func googleSystemParts(value json.RawMessage) ([]json.RawMessage, error) {
	trimmed := strings.TrimSpace(string(value))
	if trimmed == "" || trimmed == "null" {
		return nil, errors.New("PartListUnion is required") //nolint:staticcheck // Exact pinned SDK text.
	}
	parts := []json.RawMessage{value}
	if trimmed[0] == '[' {
		if err := json.Unmarshal(value, &parts); err != nil {
			return nil, err
		}
		if len(parts) == 0 {
			return nil, errors.New("PartListUnion is required") //nolint:staticcheck // Exact pinned SDK text.
		}
	}
	return googleWireParts(parts)
}

func googleJSONType(value string) string {
	switch value[0] {
	case 't', 'f':
		return "boolean"
	default:
		return "number"
	}
}

func googleImageConfig(value json.RawMessage) (json.RawMessage, error) {
	trimmed := strings.TrimSpace(string(value))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var input struct {
		AspectRatio              json.RawMessage `json:"aspectRatio"`
		ImageSize                json.RawMessage `json:"imageSize"`
		PersonGeneration         json.RawMessage `json:"personGeneration"`
		ProminentPeople          json.RawMessage `json:"prominentPeople"`
		OutputMimeType           json.RawMessage `json:"outputMimeType"`
		OutputCompressionQuality json.RawMessage `json:"outputCompressionQuality"`
		ImageOutputOptions       json.RawMessage `json:"imageOutputOptions"`
	}
	if err := json.Unmarshal(value, &input); err != nil {
		return nil, err
	}
	unsupported := []struct {
		name  string
		value json.RawMessage
	}{
		{"personGeneration", input.PersonGeneration}, {"prominentPeople", input.ProminentPeople},
		{"outputMimeType", input.OutputMimeType}, {"outputCompressionQuality", input.OutputCompressionQuality},
		{"imageOutputOptions", input.ImageOutputOptions},
	}
	for _, field := range unsupported {
		if len(field.value) > 0 {
			return nil, fmt.Errorf("%s parameter is not supported in Gemini API.", field.name) //nolint:staticcheck // Exact SDK text.
		}
	}
	return ai.Marshal(struct {
		AspectRatio json.RawMessage `json:"aspectRatio,omitempty"`
		ImageSize   json.RawMessage `json:"imageSize,omitempty"`
	}{AspectRatio: googleNonNullRaw(input.AspectRatio), ImageSize: googleNonNullRaw(input.ImageSize)})
}

func googleSpeechConfig(value json.RawMessage) (json.RawMessage, error) {
	trimmed := strings.TrimSpace(string(value))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	if trimmed[0] == '{' || trimmed[0] == '[' {
		return value, nil
	}
	if trimmed[0] != '"' {
		return nil, fmt.Errorf("Unsupported speechConfig type: %s", googleJSONType(trimmed)) //nolint:staticcheck // Exact SDK text.
	}
	var voice string
	if json.Unmarshal(value, &voice) != nil {
		return nil, errors.New("decode Google speechConfig")
	}
	encoded, err := ai.Marshal(map[string]any{
		"voiceConfig": map[string]any{
			"prebuiltVoiceConfig": map[string]any{"voiceName": voice},
		},
	})
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

func convertGoogleTools(tools []ai.Tool, supportsStrictMode bool) ([]GoogleTool, error) {
	if len(tools) == 0 {
		return nil, nil
	}
	declarations := make([]GoogleFunctionDeclaration, 0, len(tools))
	for _, tool := range tools {
		_, parameters, err := resolveJSONSchemaStrictSampling(tool, supportsStrictMode, nil)
		if err != nil {
			return nil, err
		}
		declarations = append(declarations, GoogleFunctionDeclaration{
			Name: tool.Name, Description: tool.Description, ParametersJSONSchema: rewriteConstAsEnum(parameters, false),
		})
	}
	return []GoogleTool{{FunctionDeclarations: declarations}}, nil
}

// Keywords whose values map names to subschemas, and keywords holding a subschema or an array of them: everything
// else under a schema is literal data that keeps any "const" it has.
var (
	jsonSchemaNameMaps   = []string{"properties", "patternProperties", "$defs", "definitions", "dependentSchemas", "dependencies"}
	jsonSchemaSubschemas = []string{"additionalProperties", "unevaluatedProperties", "propertyNames", "items", "prefixItems",
		"additionalItems", "unevaluatedItems", "contains", "allOf", "anyOf", "oneOf", "not", "if", "then", "else", "contentSchema"}
)

// rewriteConstAsEnum sends string and number "const" values as single-value enums, which Gemini honors in
// parametersJsonSchema while it ignores "const" (upstream #11308). Member order is kept and the enum goes last.
func rewriteConstAsEnum(schema []byte, nameMap bool) []byte {
	if elements := jsonwire.Elements(schema); elements != nil {
		out := []byte{'['}
		for index, element := range elements {
			if index > 0 {
				out = append(out, ',')
			}
			out = append(out, rewriteConstAsEnum(element, false)...)
		}
		return append(out, ']')
	}
	members, ok := jsonwire.Members(schema)
	if !ok || len(members) == 0 {
		return schema
	}
	constant := members["const"]
	_, hasEnum := members["enum"]
	if nameMap || hasEnum || len(constant) == 0 || constant[0] != '"' && constant[0] != '-' && (constant[0] < '0' || constant[0] > '9') {
		constant = nil
	}
	out := []byte{'{'}
	jsonwire.EachMember(schema, func(name, value []byte) bool {
		key := string(name)
		switch {
		case constant != nil && key == "const":
			return true
		case nameMap || slices.Contains(jsonSchemaSubschemas, key):
			value = rewriteConstAsEnum(value, false)
		case slices.Contains(jsonSchemaNameMaps, key):
			value = rewriteConstAsEnum(value, true)
		}
		if len(out) > 1 {
			out = append(out, ',')
		}
		out = append(append(jsonwire.AppendString(out, key), ':'), value...)
		return true
	})
	if constant != nil {
		if len(out) > 1 {
			out = append(out, ',')
		}
		out = append(append(append(out, `"enum":[`...), constant...), ']')
	}
	return append(out, '}')
}

func mapGoogleToolChoice(choice GoogleToolChoice) string {
	switch choice {
	case GoogleToolChoiceNone:
		return "NONE"
	case GoogleToolChoiceAny:
		return "ANY"
	default:
		return "AUTO"
	}
}

func supportsGoogleStrictToolSampling(model *ai.Model) bool {
	if model == nil {
		return false
	}
	if compat, err := decodeCompat[ai.GoogleCompat](model); err == nil && compat.SupportsStrictMode != nil {
		return *compat.SupportsStrictMode
	}
	match := googleMajorVersionPattern().FindStringSubmatch(strings.ToLower(model.ID))
	if len(match) != 2 {
		return false
	}
	major, err := strconv.Atoi(match[1])
	return err == nil && major >= 3
}

func formatGooglePromptBlockError(providerName string, feedback *googlePromptFeedback) string {
	reason := feedback.BlockReason
	if reason == "" {
		reason = "unknown reason"
	}
	details := []string{providerName + " prompt blocked: " + reason}
	if feedback.BlockReasonMessage != "" {
		details = append(details, feedback.BlockReasonMessage)
	}
	if len(feedback.SafetyRatings) > 0 {
		ratings := make([]string, 0, len(feedback.SafetyRatings))
		for _, rating := range feedback.SafetyRatings {
			if rating.Category == "" {
				continue
			}
			if rating.Probability != "" {
				ratings = append(ratings, rating.Category+" ("+rating.Probability+")")
			} else {
				ratings = append(ratings, rating.Category)
			}
		}
		if len(ratings) > 0 {
			label := "Safety ratings: "
			if len(ratings) == 1 {
				label = "Safety rating: "
			}
			details = append(details, label+strings.Join(ratings, ", "))
		}
	}
	return strings.Join(details, ". ")
}

func resolveGoogleFunctionCallingMode(
	tools []ai.Tool,
	toolChoice GoogleToolChoice,
	supportsStrictMode bool,
) (string, bool, error) {
	useStrictMode := false
	for _, tool := range tools {
		strict, _, err := resolveJSONSchemaStrictSampling(tool, supportsStrictMode, nil)
		if err != nil {
			return "", false, err
		}
		useStrictMode = useStrictMode || strict != nil && *strict
	}
	if toolChoice == GoogleToolChoiceNone || toolChoice == GoogleToolChoiceAny {
		return mapGoogleToolChoice(toolChoice), true, nil
	}
	if useStrictMode {
		return "VALIDATED", true, nil
	}
	if toolChoice != "" {
		return mapGoogleToolChoice(toolChoice), true, nil
	}
	return "", false, nil
}

// mapGoogleStopReason mirrors google-shared.ts mapStopReason: every known
// FinishReason maps explicitly and an unknown value throws immediately. (OT-m1)
func mapGoogleStopReason(reason string) (ai.StopReason, error) {
	switch reason {
	case "STOP":
		return ai.StopReasonStop, nil
	case "MAX_TOKENS", "CONTINUATION":
		return ai.StopReasonLength, nil
	case "BLOCKLIST", "PROHIBITED_CONTENT", "SPII", "SAFETY", "IMAGE_SAFETY",
		"IMAGE_PROHIBITED_CONTENT", "IMAGE_RECITATION", "IMAGE_OTHER", "RECITATION",
		"FINISH_REASON_UNSPECIFIED", "OTHER", "LANGUAGE", "MALFORMED_FUNCTION_CALL",
		"UNEXPECTED_TOOL_CALL", "TOO_MANY_TOOL_CALLS", "NO_IMAGE",
		"MISSING_THOUGHT_SIGNATURE", "MALFORMED_RESPONSE", "ESCALATION",
		"PUP_LIMITED_DISABLED", "MODEL_ARMOR":
		return ai.StopReasonError, nil
	default:
		return ai.StopReasonError, fmt.Errorf("Unhandled stop reason: %s", reason) //nolint:staticcheck // Exact upstream text.
	}
}

func retainGoogleThoughtSignature(existing, incoming *string) *string {
	if incoming != nil && *incoming != "" {
		value := *incoming
		return &value
	}
	return existing
}

func resolveGoogleThoughtSignature(sameProviderAndModel bool, signature *string) *string {
	if !sameProviderAndModel || signature == nil || len(*signature)%4 != 0 || !googleBase64SignaturePattern().MatchString(*signature) {
		return nil
	}
	value := *signature
	return &value
}

func convertGoogleMessages(model *ai.Model, requestContext ai.Context) ([]GoogleContent, error) {
	messages := transformMessages(requestContext.Messages, model, normalizeGoogleToolCallIDForModel)
	contents := make([]GoogleContent, 0, len(messages))
	for _, message := range messages {
		switch value := message.(type) {
		case *ai.UserMessage:
			parts := googleUserParts(value)
			if value.Content.Text == nil && len(parts) == 0 {
				continue
			}
			contents = append(contents, GoogleContent{Parts: parts, Role: "user"})
		case *ai.AssistantMessage:
			parts, err := googleAssistantParts(model, value)
			if err != nil {
				return nil, err
			}
			if len(parts) > 0 {
				contents = append(contents, GoogleContent{Parts: parts, Role: "model"})
			}
		case *ai.ToolResultMessage:
			contents = appendGoogleToolResult(contents, model, value)
		}
	}
	return contents, nil
}

func googleUserParts(message *ai.UserMessage) []GooglePart {
	if message.Content.Text != nil {
		text := sanitizeText(*message.Content.Text)
		return []GooglePart{{Text: &text}}
	}
	parts := make([]GooglePart, 0, len(message.Content.Blocks))
	for _, item := range message.Content.Blocks {
		switch block := item.(type) {
		case *ai.TextContent:
			text := sanitizeText(block.Text)
			parts = append(parts, GooglePart{Text: &text})
		case *ai.ImageContent:
			parts = append(parts, GooglePart{InlineData: &GoogleInlineData{Data: block.Data, MimeType: block.MimeType}})
		}
	}
	return parts
}

func googleAssistantParts(model *ai.Model, message *ai.AssistantMessage) ([]GooglePart, error) {
	sameProviderAndModel := message.Provider == model.Provider && message.Model == model.ID
	parts := make([]GooglePart, 0, len(message.Content))
	for _, item := range message.Content {
		switch block := item.(type) {
		case *ai.TextContent:
			if strings.TrimSpace(block.Text) == "" {
				continue
			}
			text := sanitizeText(block.Text)
			parts = append(parts, GooglePart{Text: &text, ThoughtSignature: resolveGoogleThoughtSignature(sameProviderAndModel, block.TextSignature)})
		case *ai.ThinkingContent:
			if strings.TrimSpace(block.Thinking) == "" {
				continue
			}
			text := sanitizeText(block.Thinking)
			part := GooglePart{Text: &text}
			if sameProviderAndModel {
				part.Thought = true
				part.ThoughtSignature = resolveGoogleThoughtSignature(true, block.ThinkingSignature)
			}
			parts = append(parts, part)
		case *ai.ToolCall:
			arguments, err := ai.MarshalToolCallArguments(block)
			if err != nil {
				return nil, err
			}
			call := &GoogleFunctionCall{Args: arguments, Name: block.Name}
			if googleRequiresToolCallID(model.ID) {
				call.ID = block.ID
			}
			signature := resolveGoogleThoughtSignature(sameProviderAndModel, block.ThoughtSignature)
			if !sameProviderAndModel && isGeminiThinkingLevel(model) {
				// ponytail: Google's documented cross-model replay sentinel belongs on the wire, never in stored history.
				value := "skip_thought_signature_validator"
				signature = &value
			}
			parts = append(parts, GooglePart{FunctionCall: call, ThoughtSignature: signature})
		}
	}
	return parts, nil
}

func appendGoogleToolResult(contents []GoogleContent, model *ai.Model, message *ai.ToolResultMessage) []GoogleContent {
	textParts := make([]string, 0)
	images := make([]GooglePart, 0)
	for _, item := range message.Content {
		switch block := item.(type) {
		case *ai.TextContent:
			textParts = append(textParts, block.Text)
		case *ai.ImageContent:
			if modelSupportsImage(model) {
				images = append(images, GooglePart{InlineData: &GoogleInlineData{Data: block.Data, MimeType: block.MimeType}})
			}
		}
	}
	text := strings.Join(textParts, "\n")
	if strings.TrimSpace(text) == "" { // a bare "\r\n" is a 400
		text = ""
		if len(images) > 0 {
			text = "(see attached image)"
		}
	}
	text = sanitizeText(text)
	responseValue := GoogleFunctionResponseValue{Output: &text}
	if message.IsError {
		responseValue = GoogleFunctionResponseValue{Error: &text}
	}
	response := &GoogleFunctionResponse{Name: message.ToolName, Response: responseValue}
	if googleSupportsMultimodalFunctionResponse(model.ID) && len(images) > 0 {
		response.Parts = make([]GoogleFunctionResponsePart, 0, len(images))
		for _, image := range images {
			response.Parts = append(response.Parts, GoogleFunctionResponsePart{InlineData: &GoogleFunctionResponseInlineData{
				MimeType: image.InlineData.MimeType,
				Data:     image.InlineData.Data,
			}})
		}
	}
	if googleRequiresToolCallID(model.ID) {
		response.ID = message.ToolCallID
	}
	part := GooglePart{FunctionResponse: response}
	last := len(contents) - 1
	if last >= 0 && contents[last].Role == "user" && googleContentHasFunctionResponse(contents[last]) {
		contents[last].Parts = append(contents[last].Parts, part)
	} else {
		contents = append(contents, GoogleContent{Parts: []GooglePart{part}, Role: "user"})
	}
	if len(images) > 0 && !googleSupportsMultimodalFunctionResponse(model.ID) {
		label := "Tool result image:"
		parts := append([]GooglePart{{Text: &label}}, images...)
		contents = append(contents, GoogleContent{Parts: parts, Role: "user"})
	}
	return contents
}

func googleContentHasFunctionResponse(content GoogleContent) bool {
	for _, part := range content.Parts {
		if part.FunctionResponse != nil {
			return true
		}
	}
	return false
}

func googleRequiresToolCallID(modelID string) bool {
	if strings.HasPrefix(modelID, "claude-") || strings.HasPrefix(modelID, "gpt-oss-") {
		return true
	}
	match := googleMajorVersionPattern().FindStringSubmatch(strings.ToLower(modelID))
	if len(match) == 2 {
		major, err := strconv.Atoi(match[1])
		return err == nil && major >= 3
	}
	return false
}

func googleSupportsMultimodalFunctionResponse(modelID string) bool {
	match := googleMajorVersionPattern().FindStringSubmatch(strings.ToLower(modelID))
	if len(match) == 2 {
		major, err := strconv.Atoi(match[1])
		return err == nil && major >= 3
	}
	return true
}

func normalizeGoogleToolCallIDForModel(value string, model *ai.Model, _ *ai.AssistantMessage) string {
	if !googleRequiresToolCallID(model.ID) {
		return value
	}
	return normalizeAnthropicToolCallID(value, nil, nil)
}

func validateGoogleParameters(parameters googleDecodedParameters) error {
	if parameters.Model == "" {
		return errors.New("model is required and must be a string")
	}
	if strings.Contains(parameters.Model, "..") || strings.ContainsAny(parameters.Model, "?&") {
		return errors.New("invalid model parameter")
	}
	return nil
}
