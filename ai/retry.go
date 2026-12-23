package ai

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/internal/lazyregexp"
)

// RetryPolicy applies bounded exponential backoff to assistant-producing calls.
// MaxRetries counts retries after the initial call.
type RetryPolicy struct {
	Enabled         bool   `json:"enabled"`
	MaxRetries      int    `json:"maxRetries"`
	BaseDelayMS     int64  `json:"baseDelayMs"`
	MaxAgentDelayMS *int64 `json:"maxAgentDelayMs,omitempty"`
}

const DefaultMaxAgentRetryDelayMS int64 = 60_000

// RetryCallbacks reports the lifecycle of retries after the initial call.
// Callback errors stop the retry operation, matching rejected async callbacks upstream.
type RetryCallbacks struct {
	OnRetryScheduled    func(attempt, maxAttempts int, delayMS int64, errorMessage string) error
	OnRetryAttemptStart func() error
	OnRetryFinished     func(success bool, attempt int, finalError *string) error
}

// AssistantCall produces one terminal assistant message. Returned errors are
// terminal because upstream retries message-level provider failures, not rejected calls.
type AssistantCall func() (*AssistantMessage, error)

var nonRetryableProviderLimitPatterns = anyOf([]string{
	`GoUsageLimitError`, `FreeUsageLimitError`, `Monthly usage limit reached`, `available balance`,
	`insufficient_quota`, `out of budget`, `quota exceeded`, `billing`,
	// Sign in with ChatGPT's shared usage limit resets after hours, not seconds.
	`subscription_sharing_usage_limit_exceeded`,
	// A ChatGPT Business usage limit only the workspace admin can raise.
	`subscription_sharing_workplace_individual_usage_limit_exceeded`,
	// Zhipu/Z.ai code 1308: the plan's usage limit, sent as HTTP 429, resets after hours (upstream #11537).
	`"code"\s*:\s*"?1308(?:[^0-9]|$)`,
})

var retryableProviderPatterns = anyOf([]string{
	`overloaded`, `currently experiencing high demand`, `rate.?limit`, `too many requests`,
	// A status code, not digits inside a request id or byte count.
	`(?:^|[^a-z0-9])(?:429|500|502|503|504|520|524)(?:[^a-z0-9]|$)`,
	`service.?(?:is.?)?(?:temporarily.?)?unavailable`, `server.?error`, `internal.?error`, `provider.?returned.?(?:an.?)?error`,
	`exceeded request buffer limit while retrying upstream`,
	// A gateway failing to relay the upstream stream, sent as a Responses response.failed without a code.
	`unable to forward upstream`, `upstream.?request.?failed`, `upstream_stream_read_error`, `stream was interrupted`, `http/?2 stream failed`,
	// Codex CLI proxies relaying a mid-stream disconnect; a gateway relaying a dropped Anthropic stream
	// (upstream #11879); a failed Google ADC token refresh.
	`stream disconnected before completion`, `cut short after the reply had begun`, `request to \S+ failed, reason:`,
	// Go's net/http on a response body dropped mid-stream: a cut chunked or sized body, an HTTP/2
	// stream reset or a GOAWAY.
	`unexpected EOF`, `stream error: stream ID`, `GOAWAY`,
	`network.?error`, `connection.?error`, `connection.?refused`, `connection.?lost`, `other side closed`,
	`fetch failed`, `upstream.?connect`, `reset before headers`, `socket hang up`,
	// DNS transport failures (upstream 33e40c3e). The first three are Node's
	// wording, kept for byte-parity with proxied provider bodies; "no such
	// host" is what Go's own dialer emits for the same failure.
	`getaddrinfo`, `ENOTFOUND`, `EAI_AGAIN`, `no such host`,
	// A device without a network: Node says "fetch failed" (above), Go's dialer says these;
	// Go's resolver on Android reports EAI_AGAIN through dnsproxyd.
	`network is unreachable`, `no route to host`, `connection reset by peer`, `dnsproxyd error`,
	`socket connection was closed`, `timed? out`, `timeout`, `terminated`, `websocket.?closed`,
	`websocket.?error`, `ended without`, `stream ended before message_stop`,
	`stream ended before a terminal response event`, `http2 request did not get a response`, `retry delay`,
	`you can retry your request`, `try your request again`, `please retry your request`, `ResourceExhausted`,
	// Sign in with ChatGPT: usage or user data temporarily unavailable, possibly mid-stream.
	`subscription_sharing_usage_unavailable`, `subscription_sharing_user_unavailable`,
	// Busy or full providers (upstream 8b5708db, 3874b3e9).
	`server_busy`, `servers are currently busy`, `model is at capacity`,
	// v1.6/v1.7 transient transport, gateway, and provider errors.
	`\b525\b`, `connection closed\.`, `request rate increased too quickly`,
	`\b(?:econnreset|epipe|etimedout)\b`, `gateway (?:error|timeout)`,
	`"type"\s*:\s*"api_error"`, `finish_reason['"]?\s*[:=]\s*['"]?error`,
	// pi 1.8 and the pi 1.7 wordings not ported before: Bedrock ThrottlingException, gateway and
	// OpenRouter relays, Gemini's MALFORMED_RESPONSE and Mistral's error stops.
	`admission ceiling`, `^throttling error:`, `websocket.?connection.?limit.?reached`, `upstream.?sse.?stream.?failed`,
	`provider stopped with: (?:error|malformed_response)`, `returned an empty response`, `stopped before completing the response`,
	`ended the response before it was complete`, `connection to the provider was reset`,
	`reported a failure while generating the response`, `pending stream has been canceled`, `repeat the request later`,
})

var overflowPatterns = anyOf([]string{
	`prompt (is )?too long`, `prompt exceeds max length`, `\brequest_too_large\b`, `input is too long for requested model`,
	`exceeds the context window`, `exceeds (the )?(model'?s )?maximum context length( of [0-9,]+ tokens?|[[:space:]]*\([0-9,]+\))`,
	`context window exceeded`, // LiteLLM's pre-call ContextWindowExceededError
	`input token count.*exceeds the maximum`, `maximum prompt length is [0-9]+`,
	`reduce the length of the messages`, `range of input length should be`, `maximum context length is [0-9]+ tokens`,
	`exceeds (the )?maximum allowed input length of [0-9,]+ tokens?`,
	`input \([0-9]+ tokens\) is longer than the model'?s context length \([0-9]+ tokens\)`,
	`exceeds the limit of [0-9]+`, `exceeds the available context size`, `greater than the context length`,
	`context window exceeds limit`, `exceeded model token limit`,
	`too large for model with [0-9]+ maximum context length`,
	`prompt has [0-9,]+ tokens?, but the configured context size is [0-9,]+ tokens?`,
	`model_context_window_exceeded`, `prompt too long; exceeded (max )?context length`,
	`context[_ ]length[_ ]exceeded`, `too many tokens`, `token limit exceeded`,
	`decoded body exceeds [0-9]+ bytes`, // OpenCode Go's request byte-size limit, sent as HTTP 400
	// HTTP 413 is a request too large, whatever the provider or body says.
	`^(?:[\w -]+ API error \(413\):|413(?:\s|:|$))`,
})

var cerebrasBodylessOverflowPattern = lazyregexp.New(`(?i)^400[[:space:]]*(status code)?[[:space:]]*\(no body\)`)

var nonOverflowPatterns = anyOf([]string{
	`^(Throttling error|Service unavailable):`, `rate limit`, `too many requests`,
})

// IsRetryableAssistantError reports whether a failed assistant message is a
// transient provider or transport error.
func IsRetryableAssistantError(message *AssistantMessage) bool {
	if message == nil || message.StopReason != StopReasonError || message.ErrorMessage == nil || *message.ErrorMessage == "" {
		return false
	}
	text := *message.ErrorMessage
	return !nonRetryableProviderLimitPatterns().MatchString(text) && retryableProviderPatterns().MatchString(text)
}

var accountLimitPattern = lazyregexp.New(`(?i)usage[ _]limit`)

// IsAccountLimitError reports whether a provider error is a spent plan, quota or balance, which
// waiting a few seconds does not lift.
func IsAccountLimitError(message string) bool {
	return nonRetryableProviderLimitPatterns().MatchString(message) || accountLimitPattern().MatchString(message)
}

// RetryAssistantCall runs produce once and retries transient assistant errors
// according to policy. Cancellation during backoff is returned as a shallow
// copy of the last response with an aborted stop reason and no error message.
func RetryAssistantCall(
	ctx context.Context,
	produce AssistantCall,
	policy *RetryPolicy,
	callbacks *RetryCallbacks,
) (*AssistantMessage, error) {
	maxAttempts := 0
	if policy != nil && policy.Enabled {
		maxAttempts = policy.MaxRetries
	}

	attempt := 0
	lastRetryError := ""
	for {
		response, err := produce()
		if err != nil {
			return nil, err
		}

		if response.StopReason == StopReasonAborted {
			if attempt > 0 {
				if err := retryFinished(callbacks, false, attempt, nil); err != nil {
					return nil, err
				}
			}
			return response, nil
		}
		if response.StopReason != StopReasonError {
			if attempt > 0 {
				if err := retryFinished(callbacks, true, attempt, nil); err != nil {
					return nil, err
				}
			}
			return response, nil
		}
		if attempt >= maxAttempts || !IsRetryableAssistantError(response) {
			if attempt > 0 {
				if err := retryFinished(callbacks, false, attempt, response.ErrorMessage); err != nil {
					return nil, err
				}
			}
			return response, nil
		}

		attempt++
		lastRetryError = "Unknown error"
		if response.ErrorMessage != nil && *response.ErrorMessage != "" {
			lastRetryError = *response.ErrorMessage
		}
		delayMS := RetryDelayMS(*policy, attempt)
		if callbacks != nil && callbacks.OnRetryScheduled != nil {
			if err := callbacks.OnRetryScheduled(attempt, maxAttempts, delayMS, lastRetryError); err != nil {
				return nil, err
			}
		}

		if !waitRetryDelay(ctx, delayMS) {
			finalError := lastRetryError
			if err := retryFinished(callbacks, false, attempt, &finalError); err != nil {
				return nil, err
			}
			aborted := *response
			aborted.StopReason = StopReasonAborted
			aborted.ErrorMessage = nil
			return &aborted, nil
		}
		if callbacks != nil && callbacks.OnRetryAttemptStart != nil {
			if err := callbacks.OnRetryAttemptStart(); err != nil {
				return nil, err
			}
		}
	}
}

func retryFinished(callbacks *RetryCallbacks, success bool, attempt int, finalError *string) error {
	if callbacks == nil || callbacks.OnRetryFinished == nil {
		return nil
	}
	return callbacks.OnRetryFinished(success, attempt, finalError)
}

func RetryDelayMS(policy RetryPolicy, attempt int) int64 {
	capMS := DefaultMaxAgentRetryDelayMS
	if policy.MaxAgentDelayMS != nil {
		capMS = max(int64(0), *policy.MaxAgentDelayMS)
	}
	delayMS := max(int64(0), policy.BaseDelayMS)
	for current := 1; current < attempt && delayMS < capMS; current++ {
		if delayMS > capMS/2 {
			return capMS
		}
		delayMS *= 2
	}
	return min(delayMS, capMS)
}

func waitRetryDelay(ctx context.Context, delayMS int64) bool {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return false
	}
	timer := time.NewTimer(time.Duration(delayMS) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// IsContextOverflow recognizes upstream's explicit and silent overflow forms.
func IsContextOverflow(message *AssistantMessage, contextWindow float64) bool {
	if message == nil {
		return false
	}
	if message.StopReason == StopReasonError && message.ErrorMessage != nil {
		text := *message.ErrorMessage
		if !nonOverflowPatterns().MatchString(text) {
			if overflowPatterns().MatchString(text) {
				return true
			}
			if message.Provider == "cerebras" && cerebrasBodylessOverflowPattern().MatchString(text) {
				return true
			}
		}
	}
	inputTokens := message.Usage.Input + message.Usage.CacheRead
	if contextWindow > 0 && message.StopReason == StopReasonStop && float64(inputTokens) > contextWindow {
		return true
	}
	return contextWindow > 0 && message.StopReason == StopReasonLength && message.Usage.Output == 0 && float64(inputTokens) >= contextWindow*0.99
}

// anyOf matches text that any of patterns matches, ignoring case.
func anyOf(patterns []string) func() *regexp.Regexp {
	return lazyregexp.New(`(?i)(?:` + strings.Join(patterns, `)|(?:`) + `)`)
}
