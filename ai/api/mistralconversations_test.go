package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/oauth"
)

// TestMistralNoDefaultRequestDeadline_OTM5 pins upstream buildRequestOptions
// (mistral-conversations.ts:213-238): no request timeout is installed and
// timeoutMs is deliberately ignored, so a caller context without a deadline
// reaches the HTTP client without one. (OT-M5)
func TestMistralNoDefaultRequestDeadline_OTM5(t *testing.T) {
	previousClient := mistralHTTPClient
	sawRequest := false
	mistralHTTPClient = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		sawRequest = true
		if deadline, hasDeadline := request.Context().Deadline(); hasDeadline {
			t.Errorf("request context carries an invented deadline: %v", deadline)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(
				"data: {\"id\":\"mistral-test\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n",
			)),
			Request: request,
		}, nil
	})}
	t.Cleanup(func() { mistralHTTPClient = previousClient })

	apiKey := "test-key"
	timeoutMS := int64(50)
	stream, err := StreamMistralConversationsWithOptions(context.Background(), mistralTestModel(), ai.Context{}, &MistralConversationsOptions{
		StreamOptions: ai.StreamOptions{APIKey: &apiKey, TimeoutMS: &timeoutMS},
	})
	if err != nil {
		t.Fatal(err)
	}
	message, err := ai.Collect(stream)
	if err != nil {
		t.Fatal(err)
	}
	if !sawRequest || message.StopReason != ai.StopReasonStop {
		t.Fatalf("stream result: sawRequest=%t message=%#v", sawRequest, message)
	}
}

// Valid JSON that is no object fails a finished Mistral tool call, as malformed arguments do (pi 1.3.0
// parseToolCallArguments; pi 1.0.0 kept the array, OT-m8).
func TestMistralNonObjectStreamedToolArgsFailTheCall(t *testing.T) {
	previousClient := mistralHTTPClient
	mistralHTTPClient = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(strings.Join([]string{
				`data: {"id":"mistral-test","choices":[{"index":0,"delta":{"tool_calls":[{"id":"Abc123XYZ","index":0,"function":{"name":"echo","arguments":"[1, 2]"}}]},"finish_reason":null}]}`,
				``,
				`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
				``,
				`data: [DONE]`,
				``,
				``,
			}, "\n")),
			),
			Request: request,
		}, nil
	})}
	t.Cleanup(func() { mistralHTTPClient = previousClient })

	apiKey := "test-key"
	stream, err := StreamMistralConversationsWithOptions(context.Background(), mistralTestModel(), ai.Context{}, &MistralConversationsOptions{
		StreamOptions: ai.StreamOptions{APIKey: &apiKey},
	})
	if err != nil {
		t.Fatal(err)
	}
	message, err := ai.Collect(stream)
	if err != nil {
		t.Fatal(err)
	}
	if message.StopReason != ai.StopReasonToolUse {
		errorMessage := ""
		if message.ErrorMessage != nil {
			errorMessage = *message.ErrorMessage
		}
		t.Fatalf("stop reason = %q (error %q), want toolUse", message.StopReason, errorMessage)
	}
	if len(message.Content) != 1 {
		t.Fatalf("content = %#v, want a single tool call", message.Content)
	}
	call, ok := message.Content[0].(*ai.ToolCall)
	if !ok || call.Name != "echo" {
		t.Fatalf("tool call = %#v", message.Content[0])
	}
	if len(call.Arguments) != 0 || !strings.HasSuffix(call.ArgumentsError, "\n\nReceived arguments:\n[1, 2]") {
		t.Fatalf("arguments %#v, error %q", call.Arguments, call.ArgumentsError)
	}
}

func mistralTestModel() *ai.Model {
	return &ai.Model{
		ID: "mistral-small-2603", Name: "Mistral Small", API: ai.APIMistralConversations, Provider: "mistral",
		BaseURL: "https://mistral.invalid", Input: ai.InputModalities{ai.InputText},
		ContextWindow: 128_000, MaxTokens: 8_192,
	}
}

type noopAuthInteraction struct{}

func (noopAuthInteraction) Notify(auth.AuthEvent)                                   {}
func (noopAuthInteraction) Prompt(context.Context, auth.AuthPrompt) (string, error) { return "", nil }

func TestMistralOAuthLoginToStreamingAndToolCallE2E(t *testing.T) {
	var authServer *httptest.Server
	authServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/vibe/sign-in":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"process_id":  "proc-e2e",
				"sign_in_url": authServer.URL + "/vibe/sign-in",
				"poll_url":    authServer.URL + "/api/vibe/sign-in/proc-e2e/poll",
			})
		case "/api/vibe/sign-in/proc-e2e/poll":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":         "completed",
				"exchange_token": "e2e-exchange-token",
			})
		case "/api/vibe/sign-in/proc-e2e/exchange":
			_ = json.NewEncoder(w).Encode(map[string]any{"api_key": "mistral-oauth-e2e-key"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer authServer.Close()

	flow := oauth.NewMistral(&oauth.MistralOptions{
		BrowserBaseURL: authServer.URL,
		APIBaseURL:     authServer.URL + "/api",
		PollInterval:   time.Millisecond,
		HTTPClient:     authServer.Client(),
		Sleep:          func(context.Context, time.Duration) error { return nil },
	})
	cred, err := flow.Login(t.Context(), noopAuthInteraction{})
	if err != nil {
		t.Fatalf("Mistral OAuth Login() error = %v", err)
	}
	modelAuth, err := flow.ToAuth(cred)
	if err != nil || modelAuth.APIKey == nil || *modelAuth.APIKey != "mistral-oauth-e2e-key" {
		t.Fatalf("ToAuth() = (%+v, %v)", modelAuth, err)
	}

	var gotAuthHeader string
	previousClient := mistralHTTPClient
	mistralHTTPClient = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		gotAuthHeader = request.Header.Get("Authorization")
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(strings.Join([]string{
				`data: {"id":"mistral-e2e","choices":[{"index":0,"delta":{"content":"Checking "},"finish_reason":null}]}`,
				``,
				`data: {"id":"mistral-e2e","choices":[{"index":0,"delta":{"tool_calls":[{"id":"call00001","index":0,"function":{"name":"read","arguments":"{\"path\":\"README.md\"}"}}]},"finish_reason":null}]}`,
				``,
				`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
				``,
				`data: [DONE]`,
				``,
				``,
			}, "\n"))),
			Request: request,
		}, nil
	})}
	t.Cleanup(func() { mistralHTTPClient = previousClient })

	stream, err := StreamMistralConversationsWithOptions(t.Context(), mistralTestModel(), ai.Context{}, &MistralConversationsOptions{
		StreamOptions: ai.StreamOptions{APIKey: modelAuth.APIKey},
	})
	if err != nil {
		t.Fatalf("StreamMistralConversationsWithOptions() error = %v", err)
	}
	message, err := ai.Collect(stream)
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	if gotAuthHeader != "Bearer mistral-oauth-e2e-key" {
		t.Fatalf("Authorization header = %q, want Bearer mistral-oauth-e2e-key", gotAuthHeader)
	}
	if message.StopReason != ai.StopReasonToolUse {
		t.Fatalf("StopReason = %q, want toolUse", message.StopReason)
	}
	if len(message.Content) != 2 {
		t.Fatalf("content len = %d, want 2 (text + tool call)", len(message.Content))
	}
	call, ok := message.Content[1].(*ai.ToolCall)
	if !ok || call.Name != "read" || call.Arguments["path"] != "README.md" {
		t.Fatalf("tool call = %#v", message.Content[1])
	}
}
