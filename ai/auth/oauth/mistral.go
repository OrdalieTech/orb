package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/internal/ctxsleep"
)

// Mistral implements Mistral's official PKCE S256 browser sign-in protocol
// (from mistralai/mistral-vibe): start a sign-in process with a PKCE challenge,
// open the returned console sign-in URL in the browser, poll until completed,
// and exchange the one-time exchange_token + code_verifier for an API key.
const (
	defaultMistralBrowserBaseURL = "https://console.mistral.ai"
	defaultMistralAPIBaseURL     = "https://console.mistral.ai/api"
	defaultMistralPollInterval   = 2 * time.Second
	defaultMistralLoginTimeout   = 5 * time.Minute
	mistralRequestTimeout        = 30 * time.Second
	// Number.MAX_SAFE_INTEGER: the minted key never expires on its own.
	mistralNoExpiry = int64(9007199254740991)
)

type MistralOptions struct {
	BrowserBaseURL string
	APIBaseURL     string
	PollInterval   time.Duration
	LoginTimeout   time.Duration
	HTTPClient     *http.Client
	Random         io.Reader
	Now            func() time.Time
	Sleep          func(context.Context, time.Duration) error
}

type Mistral struct{ options MistralOptions }

func NewMistral(options *MistralOptions) *Mistral {
	configured := MistralOptions{}
	if options != nil {
		configured = *options
	}
	if configured.BrowserBaseURL == "" {
		configured.BrowserBaseURL = defaultMistralBrowserBaseURL
	}
	configured.BrowserBaseURL = strings.TrimRight(configured.BrowserBaseURL, "/")
	if configured.APIBaseURL == "" {
		configured.APIBaseURL = defaultMistralAPIBaseURL
	}
	configured.APIBaseURL = strings.TrimRight(configured.APIBaseURL, "/")
	if configured.PollInterval <= 0 {
		configured.PollInterval = defaultMistralPollInterval
	}
	if configured.LoginTimeout <= 0 {
		configured.LoginTimeout = defaultMistralLoginTimeout
	}
	configured.HTTPClient = defaultClient(configured.HTTPClient)
	configured.Random = defaultRandom(configured.Random)
	configured.Now = defaultNow(configured.Now)
	if configured.Sleep == nil {
		configured.Sleep = ctxsleep.Sleep
	}
	return &Mistral{options: configured}
}

func (*Mistral) Name() string { return "Mistral OAuth" }

func (*Mistral) LoginLabel() string { return "Sign in with Mistral" }

func (flow *Mistral) Login(ctx context.Context, interaction auth.AuthInteraction) (*auth.Credential, error) {
	if ctx.Err() != nil {
		return nil, errors.New(deviceCodeCancelMessage)
	}
	verifier, challenge, err := GeneratePKCE(flow.options.Random)
	if err != nil {
		return nil, err
	}
	proc, err := flow.startSignIn(ctx, challenge)
	if err != nil {
		return nil, err
	}
	interaction.Notify(auth.AuthEvent{
		Type:         auth.EventAuthURL,
		URL:          proc.SignInURL,
		Instructions: "Sign in with your Mistral account in the browser.",
	})
	interaction.Notify(auth.AuthEvent{
		Type:    auth.EventProgress,
		Message: "Waiting for Mistral sign-in to complete...",
	})
	exchangeToken, err := flow.pollSignIn(ctx, proc)
	if err != nil {
		return nil, err
	}
	interaction.Notify(auth.AuthEvent{
		Type:    auth.EventProgress,
		Message: "Exchanging sign-in token for a Mistral API key...",
	})
	apiKey, err := flow.exchangeToken(ctx, proc.ProcessID, exchangeToken, verifier)
	if err != nil {
		return nil, err
	}
	return auth.OAuthCredentialAccessFirst(apiKey, "", mistralNoExpiry), nil
}

// Refresh is a no-op: the OAuth flow mints a permanent API key.
func (*Mistral) Refresh(_ context.Context, credential *auth.Credential) (*auth.Credential, error) {
	return credential, nil
}

func (*Mistral) ToAuth(credential *auth.Credential) (auth.ModelAuth, error) {
	if credential == nil || credential.Type != auth.CredentialOAuth {
		return auth.ModelAuth{}, errors.New("Mistral OAuth credential is required")
	}
	key := credential.Access
	return auth.ModelAuth{APIKey: &key}, nil
}

type mistralSignInProcess struct {
	ProcessID string `json:"process_id"`
	SignInURL string `json:"sign_in_url"`
	PollURL   string `json:"poll_url"`
	ExpiresAt string `json:"expires_at"`
}

func (flow *Mistral) startSignIn(ctx context.Context, challenge string) (mistralSignInProcess, error) {
	reqCtx, cancel := context.WithTimeout(ctx, mistralRequestTimeout)
	defer cancel()
	body, err := json.Marshal(map[string]string{
		"code_challenge":        challenge,
		"code_challenge_method": "S256",
	})
	if err != nil {
		return mistralSignInProcess{}, err
	}
	endpoint := flow.options.APIBaseURL + "/vibe/sign-in"
	resp, contents, err := send(reqCtx, flow.options.HTTPClient, http.MethodPost, endpoint, body, acceptJSON("application/json"))
	if err != nil {
		return mistralSignInProcess{}, cancelledLoginError(ctx, fmt.Errorf("Mistral sign-in request failed: %w", err))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return mistralSignInProcess{}, fmt.Errorf("Mistral sign-in failed (HTTP %d)%s", resp.StatusCode, responseBodySuffix(contents))
	}
	var proc mistralSignInProcess
	if err := json.Unmarshal(contents, &proc); err != nil {
		return mistralSignInProcess{}, errors.New("Mistral sign-in returned invalid JSON")
	}
	if proc.ProcessID == "" || proc.SignInURL == "" || proc.PollURL == "" {
		return mistralSignInProcess{}, errors.New("Mistral sign-in response missing required fields")
	}
	if !sameOrigin(proc.SignInURL, flow.options.BrowserBaseURL) {
		return mistralSignInProcess{}, fmt.Errorf("Mistral sign-in URL %q does not match expected origin %q", proc.SignInURL, flow.options.BrowserBaseURL)
	}
	if !sameOrigin(proc.PollURL, flow.options.APIBaseURL) {
		return mistralSignInProcess{}, fmt.Errorf("Mistral poll URL %q does not match expected origin %q", proc.PollURL, flow.options.APIBaseURL)
	}
	return proc, nil
}

func (flow *Mistral) pollSignIn(ctx context.Context, proc mistralSignInProcess) (string, error) {
	deadline := flow.options.Now().Add(flow.options.LoginTimeout)
	if proc.ExpiresAt != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, proc.ExpiresAt); err == nil && parsed.Before(deadline) {
			deadline = parsed
		}
	}
	for {
		if ctx.Err() != nil {
			return "", errors.New(deviceCodeCancelMessage)
		}
		if !flow.options.Now().Before(deadline) {
			return "", errors.New("Mistral sign-in expired; please try again")
		}
		reqCtx, cancel := context.WithTimeout(ctx, mistralRequestTimeout)
		resp, contents, err := send(reqCtx, flow.options.HTTPClient, http.MethodGet, proc.PollURL, nil, http.Header{"Accept": {"application/json"}})
		cancel()
		if err != nil {
			return "", cancelledLoginError(ctx, fmt.Errorf("Mistral sign-in poll failed: %w", err))
		}
		if resp.StatusCode == http.StatusGone {
			return "", errors.New("Mistral sign-in expired; please try again")
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", fmt.Errorf("Mistral sign-in poll failed (HTTP %d)%s", resp.StatusCode, responseBodySuffix(contents))
		}
		var poll struct {
			Status        string `json:"status"`
			ExchangeToken string `json:"exchange_token"`
			Error         string `json:"error"`
			Message       string `json:"message"`
		}
		if err := json.Unmarshal(contents, &poll); err != nil {
			return "", errors.New("Mistral sign-in poll returned invalid JSON")
		}
		switch poll.Status {
		case "completed":
			if poll.ExchangeToken == "" {
				return "", errors.New("Mistral sign-in completed without an exchange token")
			}
			return poll.ExchangeToken, nil
		case "pending", "":
			if err := flow.options.Sleep(ctx, flow.options.PollInterval); err != nil {
				return "", errors.New(deviceCodeCancelMessage)
			}
		case "expired":
			return "", errors.New("Mistral sign-in expired; please try again")
		case "denied":
			return "", errors.New("Mistral sign-in was denied")
		case "error":
			detail := poll.Message
			if detail == "" {
				detail = poll.Error
			}
			if detail == "" {
				detail = "unknown error"
			}
			return "", fmt.Errorf("Mistral sign-in failed: %s", detail)
		default:
			return "", fmt.Errorf("Mistral sign-in returned unexpected status %q", poll.Status)
		}
	}
}

func (flow *Mistral) exchangeToken(ctx context.Context, processID, exchangeToken, verifier string) (string, error) {
	if ctx.Err() != nil {
		return "", errors.New(deviceCodeCancelMessage)
	}
	reqCtx, cancel := context.WithTimeout(ctx, mistralRequestTimeout)
	defer cancel()
	body, err := json.Marshal(map[string]string{
		"exchange_token": exchangeToken,
		"code_verifier":  verifier,
	})
	if err != nil {
		return "", err
	}
	endpoint := flow.options.APIBaseURL + "/vibe/sign-in/" + url.PathEscape(processID) + "/exchange"
	resp, contents, err := send(reqCtx, flow.options.HTTPClient, http.MethodPost, endpoint, body, acceptJSON("application/json"))
	if err != nil {
		return "", cancelledLoginError(ctx, fmt.Errorf("Mistral token exchange failed: %w", err))
	}
	if resp.StatusCode == http.StatusForbidden {
		var errBody struct {
			ErrorCode int    `json:"error_code"`
			Message   string `json:"message"`
		}
		if json.Unmarshal(contents, &errBody) == nil && errBody.ErrorCode == 9004 {
			return "", errors.New("Mistral workspace is not eligible for sign-in (error 9004); check your Mistral Console plan or use an API key")
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("Mistral token exchange failed (HTTP %d)%s", resp.StatusCode, responseBodySuffix(contents))
	}
	var result struct {
		APIKey string `json:"api_key"`
	}
	if err := json.Unmarshal(contents, &result); err != nil {
		return "", errors.New("Mistral token exchange returned invalid JSON")
	}
	if result.APIKey == "" {
		return "", errors.New(`Mistral token exchange response carries no "api_key"`)
	}
	return result.APIKey, nil
}

func sameOrigin(rawURL, expectedBase string) bool {
	got, err := url.Parse(rawURL)
	if err != nil || !got.IsAbs() {
		return false
	}
	want, err := url.Parse(expectedBase)
	if err != nil || !want.IsAbs() {
		return false
	}
	return strings.EqualFold(got.Scheme, want.Scheme) && strings.EqualFold(got.Host, want.Host)
}
