package oauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/ai/auth"
)

type recordingInteraction struct {
	events []auth.AuthEvent
	prompt func(context.Context, auth.AuthPrompt) (string, error)
}

func (r *recordingInteraction) Notify(event auth.AuthEvent) {
	r.events = append(r.events, event)
}

func (r *recordingInteraction) Prompt(ctx context.Context, p auth.AuthPrompt) (string, error) {
	if r.prompt != nil {
		return r.prompt(ctx, p)
	}
	return "", nil
}

func TestMistralLoginSuccessAndPKCEVerification(t *testing.T) {
	var challengeSeen string
	var pollCount atomic.Int32
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/vibe/sign-in":
			var req struct {
				CodeChallenge       string `json:"code_challenge"`
				CodeChallengeMethod string `json:"code_challenge_method"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode start request: %v", err)
			}
			if req.CodeChallengeMethod != "S256" || req.CodeChallenge == "" {
				t.Errorf("unexpected PKCE start payload: %+v", req)
			}
			challengeSeen = req.CodeChallenge
			_ = json.NewEncoder(w).Encode(map[string]any{
				"process_id":  "proc-123",
				"sign_in_url": server.URL + "/vibe/authorize?id=proc-123",
				"poll_url":    server.URL + "/api/vibe/sign-in/proc-123/poll",
				"expires_at":  time.Now().Add(5 * time.Minute).UTC().Format(time.RFC3339),
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/vibe/sign-in/proc-123/poll":
			if pollCount.Add(1) < 3 {
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "pending"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":         "completed",
				"exchange_token": "exch-tok-999",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/vibe/sign-in/proc-123/exchange":
			var req struct {
				ExchangeToken string `json:"exchange_token"`
				CodeVerifier  string `json:"code_verifier"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode exchange request: %v", err)
			}
			if req.ExchangeToken != "exch-tok-999" {
				t.Errorf("exchange_token = %q, want exch-tok-999", req.ExchangeToken)
			}
			digest := sha256.Sum256([]byte(req.CodeVerifier))
			gotChallenge := base64.RawURLEncoding.EncodeToString(digest[:])
			if gotChallenge != challengeSeen {
				t.Errorf("PKCE mismatch: sha256(verifier)=%q, challenge=%q", gotChallenge, challengeSeen)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"api_key": "mistral-live-key"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	flow := NewMistral(&MistralOptions{
		BrowserBaseURL: server.URL,
		APIBaseURL:     server.URL + "/api",
		PollInterval:   time.Millisecond,
		HTTPClient:     server.Client(),
		Sleep:          func(context.Context, time.Duration) error { return nil },
	})
	if flow.Name() != "Mistral OAuth" || flow.LoginLabel() != "Sign in with Mistral" {
		t.Fatalf("unexpected metadata: name=%q label=%q", flow.Name(), flow.LoginLabel())
	}

	interaction := &recordingInteraction{}
	cred, err := flow.Login(t.Context(), interaction)
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if cred.Access != "mistral-live-key" || cred.Expires != mistralNoExpiry || cred.Type != auth.CredentialOAuth {
		t.Fatalf("unexpected credential: %+v", cred)
	}
	var sawAuthURL bool
	for _, ev := range interaction.events {
		if ev.Type == auth.EventAuthURL && ev.URL == server.URL+"/vibe/authorize?id=proc-123" {
			sawAuthURL = true
		}
	}
	if !sawAuthURL {
		t.Fatalf("expected EventAuthURL in events: %+v", interaction.events)
	}
	refreshed, err := flow.Refresh(t.Context(), cred)
	if err != nil || refreshed != cred {
		t.Fatalf("Refresh() = (%v, %v), want same credential", refreshed, err)
	}
	modelAuth, err := flow.ToAuth(cred)
	if err != nil || modelAuth.APIKey == nil || *modelAuth.APIKey != "mistral-live-key" {
		t.Fatalf("ToAuth() = (%+v, %v)", modelAuth, err)
	}
}

func TestMistralRejectsCrossOriginURLs(t *testing.T) {
	tests := []struct {
		name      string
		signInURL string
		pollURL   string
	}{
		{name: "cross-origin sign_in_url", signInURL: "https://evil.example/signin", pollURL: "/api/poll"},
		{name: "cross-origin poll_url", signInURL: "/signin", pollURL: "https://evil.example/poll"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				signIn := tc.signInURL
				if strings.HasPrefix(signIn, "/") {
					signIn = server.URL + signIn
				}
				poll := tc.pollURL
				if strings.HasPrefix(poll, "/") {
					poll = server.URL + poll
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"process_id":  "p1",
					"sign_in_url": signIn,
					"poll_url":    poll,
				})
			}))
			defer server.Close()

			flow := NewMistral(&MistralOptions{
				BrowserBaseURL: server.URL,
				APIBaseURL:     server.URL + "/api",
				HTTPClient:     server.Client(),
			})
			_, err := flow.Login(t.Context(), &recordingInteraction{})
			if err == nil || !strings.Contains(err.Error(), "origin") {
				t.Fatalf("Login() error = %v, want origin mismatch", err)
			}
		})
	}
}

func TestMistralPollAndExchangeErrors(t *testing.T) {
	tests := []struct {
		name       string
		pollStatus int
		pollBody   map[string]any
		exchStatus int
		exchBody   map[string]any
		wantSubstr string
	}{
		{name: "poll expired", pollStatus: 200, pollBody: map[string]any{"status": "expired"}, wantSubstr: "expired"},
		{name: "poll HTTP 410", pollStatus: 410, pollBody: map[string]any{}, wantSubstr: "expired"},
		{name: "poll denied", pollStatus: 200, pollBody: map[string]any{"status": "denied"}, wantSubstr: "denied"},
		{name: "poll error", pollStatus: 200, pollBody: map[string]any{"status": "error", "message": "boom"}, wantSubstr: "boom"},
		{
			name:       "exchange 403 error_code 9004",
			pollStatus: 200,
			pollBody:   map[string]any{"status": "completed", "exchange_token": "tok"},
			exchStatus: 403,
			exchBody:   map[string]any{"error_code": 9004, "message": "not eligible"},
			wantSubstr: "9004",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/vibe/sign-in":
					_ = json.NewEncoder(w).Encode(map[string]any{
						"process_id":  "p1",
						"sign_in_url": server.URL + "/signin",
						"poll_url":    server.URL + "/api/poll",
					})
				case "/api/poll":
					w.WriteHeader(tc.pollStatus)
					_ = json.NewEncoder(w).Encode(tc.pollBody)
				case "/api/vibe/sign-in/p1/exchange":
					w.WriteHeader(tc.exchStatus)
					_ = json.NewEncoder(w).Encode(tc.exchBody)
				}
			}))
			defer server.Close()

			flow := NewMistral(&MistralOptions{
				BrowserBaseURL: server.URL,
				APIBaseURL:     server.URL + "/api",
				PollInterval:   time.Millisecond,
				HTTPClient:     server.Client(),
				Sleep:          func(context.Context, time.Duration) error { return nil },
			})
			_, err := flow.Login(t.Context(), &recordingInteraction{})
			if err == nil || !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("Login() error = %v, want substring %q", err, tc.wantSubstr)
			}
		})
	}
}

func TestMistralPollDeadlineAndCancel(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/vibe/sign-in":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"process_id":  "p1",
				"sign_in_url": server.URL + "/signin",
				"poll_url":    server.URL + "/api/poll",
				"expires_at":  time.Now().Add(-time.Second).UTC().Format(time.RFC3339),
			})
		case "/api/poll":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "pending"})
		}
	}))
	defer server.Close()

	flow := NewMistral(&MistralOptions{
		BrowserBaseURL: server.URL,
		APIBaseURL:     server.URL + "/api",
		HTTPClient:     server.Client(),
	})
	if _, err := flow.Login(t.Context(), &recordingInteraction{}); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expected deadline expiry error, got %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := flow.Login(ctx, &recordingInteraction{}); err == nil || err.Error() != deviceCodeCancelMessage {
		t.Fatalf("expected cancel error %q, got %v", deviceCodeCancelMessage, err)
	}
}
