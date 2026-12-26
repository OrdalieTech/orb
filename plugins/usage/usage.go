package usage

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/accounts"
)

var ErrUnavailable = errors.New("usage unavailable")

// Event is the extension bus channel on which a provider publishes a Reading it observed itself,
// such as limits reported alongside a turn; Client covers the providers read over HTTP.
const Event = "orb.usage"

type Reading struct {
	Provider string
	Snapshot Snapshot
}

// Accounts is the host's account book: its connected accounts, their plan limits, and the switch
// between them. A plugin offers another account when one runs out only where the host supplies it.
type Accounts interface {
	List(context.Context) ([]accounts.Account, error)
	Usage(ctx context.Context, provider, id string) (Snapshot, error)
	Use(ctx context.Context, provider, id string) error
}

// Window and Snapshot are also Mitosis wire: an instance describes its provider's limits with them.
type Window struct {
	Name      string    `json:"name"`
	Remaining float64   `json:"remaining"` // percent
	ResetsAt  time.Time `json:"resets_at,omitzero"`
}
type Snapshot struct {
	Plan      string    `json:"plan,omitempty"`
	Windows   []Window  `json:"windows"`
	CheckedAt time.Time `json:"checked_at,omitzero"`
}

// ReadTimeout bounds one reading: a provider's own CLI takes a cold start to answer.
const ReadTimeout = 30 * time.Second

// Reader reads the plan limits of the account a resolved auth names.
type Reader func(context.Context, auth.ModelAuth) (Snapshot, error)

// Client reads provider-reported quota only. URLs are injectable for tests
// and private deployments; credentials never follow redirects.
type Client struct {
	// Native reads, and keeps for as long as it holds, what a provider's own CLI reports, by provider.
	Native                                map[string]Reader
	Cache                                 *Cache
	HTTPClient                            *http.Client
	CodexURL, OpenCodeGoURL, AnthropicURL string
}

func (c Client) Fetch(ctx context.Context, provider string, credential auth.ModelAuth) (Snapshot, error) {
	if read := c.Native[provider]; read != nil {
		return read(ctx, credential)
	}
	if c.Cache != nil && credential.APIKey != nil {
		// Credentials can change without changing the selected account ID.
		key := fmt.Sprintf("quota/%s/%s/%s/%s/%x", provider, c.CodexURL, c.OpenCodeGoURL, c.AnthropicURL, sha256.Sum256([]byte(*credential.APIKey)))
		return c.Cache.Fetch(ctx, key, func(ctx context.Context) (Snapshot, error) {
			return c.fetch(ctx, provider, credential)
		})
	}
	return c.fetch(ctx, provider, credential)
}

// Reads reports whether the client knows where the provider's usage is.
func (c Client) Reads(provider string) bool {
	return c.Native[provider] != nil || c.endpoint(provider) != ""
}

func (c Client) endpoint(provider string) string {
	switch provider {
	case "openai-codex":
		return cmp.Or(c.CodexURL, "https://chatgpt.com/backend-api/wham/usage")
	case "opencode-go":
		return cmp.Or(c.OpenCodeGoURL, "https://opencode.ai/zen/go/v1/usage")
	case "anthropic":
		// What Claude Code's /usage reads for a Claude Pro/Max login.
		return cmp.Or(c.AnthropicURL, "https://api.anthropic.com/api/oauth/usage")
	}
	return ""
}

func (c Client) fetch(ctx context.Context, provider string, credential auth.ModelAuth) (Snapshot, error) {
	endpoint := c.endpoint(provider)
	if endpoint == "" || credential.APIKey == nil || *credential.APIKey == "" {
		return Snapshot{}, ErrUnavailable
	}
	// An Anthropic API key has no plan, and never goes to the subscription endpoint.
	if provider == "anthropic" && !strings.Contains(*credential.APIKey, "sk-ant-oat") {
		return Snapshot{}, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Snapshot{}, errors.New("invalid usage endpoint")
	}
	request.Header.Set("Authorization", "Bearer "+*credential.APIKey)
	request.Header.Set("Accept", "application/json")
	if provider == "anthropic" {
		// Claude Code sends this beta with every request its Claude login authorizes.
		request.Header.Set("anthropic-beta", "oauth-2025-04-20")
	}
	if provider == "openai-codex" {
		parts := strings.Split(*credential.APIKey, ".")
		if len(parts) == 3 {
			data, _ := base64.RawURLEncoding.DecodeString(parts[1])
			var token struct {
				Auth struct {
					Account string `json:"chatgpt_account_id"`
				} `json:"https://api.openai.com/auth"`
			}
			if json.Unmarshal(data, &token) == nil && token.Auth.Account != "" {
				request.Header.Set("ChatGPT-Account-Id", token.Auth.Account)
			}
		}
	}
	client := http.Client{}
	if c.HTTPClient != nil {
		client = *c.HTTPClient
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return Snapshot{}, ctx.Err()
		}
		return Snapshot{}, errors.New("usage request failed")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return Snapshot{}, fmt.Errorf("usage unavailable (HTTP %d)", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20+1))
	if err != nil || len(data) > 1<<20 {
		return Snapshot{}, errors.New("invalid usage response")
	}
	usage := Snapshot{CheckedAt: time.Now()}
	if provider == "anthropic" {
		windows, ok := claudeWindows(data)
		if !ok {
			return Snapshot{}, ErrUnavailable
		}
		usage.Windows = windows
	} else if provider == "openai-codex" {
		var result struct {
			Plan      string `json:"plan_type"`
			RateLimit struct {
				Primary   *codexWindow `json:"primary_window"`
				Secondary *codexWindow `json:"secondary_window"`
			} `json:"rate_limit"`
		}
		if json.Unmarshal(data, &result) != nil {
			return Snapshot{}, ErrUnavailable
		}
		usage.Plan = result.Plan
		for _, window := range []*codexWindow{result.RateLimit.Primary, result.RateLimit.Secondary} {
			if window == nil || window.Used == nil || window.Seconds <= 0 || window.Reset <= 0 {
				continue
			}
			duration := time.Duration(window.Seconds) * time.Second
			name := duration.String()
			if duration%(24*time.Hour) == 0 {
				name = fmt.Sprintf("%dd", window.Seconds/86400)
			} else if duration%time.Hour == 0 {
				name = fmt.Sprintf("%dh", window.Seconds/3600)
			}
			usage.Windows = append(usage.Windows, Window{Name: name, Remaining: max(0, min(100, 100-*window.Used)), ResetsAt: time.Unix(window.Reset, 0)})
		}
	} else {
		var result struct {
			Usage map[string]struct {
				Percent  *float64  `json:"percent"`
				ResetsAt time.Time `json:"resetsAt"`
			} `json:"usage"`
		}
		if json.Unmarshal(data, &result) != nil {
			return Snapshot{}, ErrUnavailable
		}
		for _, name := range []string{"rolling", "weekly", "monthly"} {
			window, ok := result.Usage[name]
			if !ok || window.Percent == nil || window.ResetsAt.IsZero() {
				continue
			}
			label := map[string]string{"rolling": "rolling", "weekly": "7d", "monthly": "month"}[name]
			usage.Windows = append(usage.Windows, Window{Name: label, Remaining: max(0, min(100, 100-*window.Percent)), ResetsAt: window.ResetsAt})
		}
	}
	if len(usage.Windows) == 0 {
		return Snapshot{}, ErrUnavailable
	}
	return usage, nil
}

// claudeWindows reads a Claude login's plan limits as Claude Code's /usage shows them: each window
// is null or holds the percent used and an RFC 3339 reset time (null before first use), and
// limits lists the weekly windows of single models. Unknown or malformed entries are skipped.
func claudeWindows(data []byte) ([]Window, bool) {
	var result map[string]json.RawMessage
	if json.Unmarshal(data, &result) != nil {
		return nil, false
	}
	var windows []Window
	add := func(name string, used *float64, resets json.RawMessage) {
		if used == nil || slices.ContainsFunc(windows, func(window Window) bool { return strings.EqualFold(window.Name, name) }) {
			return
		}
		windows = append(windows, Window{Name: name, Remaining: max(0, min(100, 100-*used)), ResetsAt: claudeTime(resets)})
	}
	for _, field := range [...]struct{ key, name string }{{"five_hour", "5h"}, {"seven_day", "7d"}, {"seven_day_opus", "Opus 7d"}, {"seven_day_sonnet", "Sonnet 7d"}} {
		var window struct {
			Utilization *float64        `json:"utilization"`
			ResetsAt    json.RawMessage `json:"resets_at"`
		}
		if json.Unmarshal(result[field.key], &window) == nil {
			add(field.name, window.Utilization, window.ResetsAt)
		}
	}
	var limits []json.RawMessage
	_ = json.Unmarshal(result["limits"], &limits)
	for _, raw := range limits {
		var limit struct {
			Kind  string `json:"kind"`
			Scope struct {
				Model struct {
					DisplayName string `json:"display_name"`
				} `json:"model"`
			} `json:"scope"`
			Percent  *float64        `json:"percent"`
			ResetsAt json.RawMessage `json:"resets_at"`
		}
		if json.Unmarshal(raw, &limit) == nil && limit.Kind == "weekly_scoped" {
			if model := strings.TrimSpace(limit.Scope.Model.DisplayName); model != "" && len(model) <= 64 {
				add(model+" 7d", limit.Percent, limit.ResetsAt)
			}
		}
	}
	return windows, true
}

// claudeTime reads a reset time written as RFC 3339 text or as Unix seconds or milliseconds.
func claudeTime(raw json.RawMessage) time.Time {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		at, _ := time.Parse(time.RFC3339, text)
		return at
	}
	var number float64
	if json.Unmarshal(raw, &number) != nil || number <= 0 {
		return time.Time{}
	}
	if number >= 1e12 {
		return time.UnixMilli(int64(number))
	}
	return time.Unix(int64(number), 0)
}

type codexWindow struct {
	Used    *float64 `json:"used_percent"`
	Seconds int64    `json:"limit_window_seconds"`
	Reset   int64    `json:"reset_at"`
}

func (u Snapshot) Summary() string {
	parts := make([]string, 0, len(u.Windows))
	for _, window := range u.Windows {
		parts = append(parts, fmt.Sprintf("%s %.0f%%", window.Name, window.Remaining))
	}
	return strings.Join(parts, " · ") + " left"
}
