package agent

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/auth/accounts"
	"github.com/OrdalieTech/orb/engine"
)

// AccountFailover moves a session's requests off an account its provider refuses. The refusal
// pauses the account for every session on the device, and a request that was not answered yet
// goes out again on the next account.
type AccountFailover struct {
	Store *accounts.Store
	// Current is the account the session's requests use, "" when it is none of the store's; nil
	// means the selected one.
	Current func(ctx context.Context, provider string) string
	// Ambient is the email of a login held outside Orb, as accounts.Store.NextAccount takes it.
	Ambient func(ctx context.Context, provider string) string
	// Select makes another account the one the session's requests use.
	Select func(provider, id string)
	// Offered is set where the user is asked which account goes on after a usage limit.
	Offered bool
}

// IsAuthRejectionError reports whether a provider stream error indicates an expired,
// revoked, or unauthorized credential that may succeed on another configured account.
func IsAuthRejectionError(message string) bool {
	lower := strings.ToLower(strings.TrimSpace(message))
	if lower == "" {
		return false
	}
	for _, needle := range []string{
		"authentication token has expired",
		"token has expired",
		"token has been revoked",
		"token_expired",
		"token_revoked",
		"expired token",
		"invalid_api_key",
		"invalid api key",
		"invalid_token",
		"invalid token",
		"invalid_grant",
		"refresh_token_reused",
		"login reached its time limit",
		"not logged in",
		"authentication_error",
		"authentication failed",
		"failed to authenticate",
		"account_deactivated",
		"account configuration directory does not exist",
		"unauthorized",
		"http 401",
		"status 401",
		"401 unauthorized",
		"codex error (401)",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

var retryInMinutes = regexp.MustCompile(`(?i)try again in ~?(\d+) min`)

// refusalOf reads a failed request's error as its account's refusal, or nil when another account
// would fail as well or the request is worth repeating on this one.
func refusalOf(message string) *accounts.Refusal {
	if IsAuthRejectionError(message) {
		return &accounts.Refusal{Reason: accounts.PauseRefused, Message: message}
	}
	if !ai.IsAccountLimitError(message) {
		return nil
	}
	refusal := &accounts.Refusal{Reason: accounts.PauseLimit, Message: message}
	if match := retryInMinutes.FindStringSubmatch(message); match != nil {
		if minutes, err := strconv.Atoi(match[1]); err == nil {
			refusal.Until = time.Now().Add(time.Duration(minutes) * time.Minute)
		}
	}
	return refusal
}

// Account is the store's account the session's requests to provider use now, or "".
func (f AccountFailover) Account(ctx context.Context, provider string) string {
	if f.Current != nil {
		return f.Current(ctx, provider)
	}
	id, _ := f.Store.ActiveID(ctx, provider)
	return id
}

func (f AccountFailover) candidates(ctx context.Context, provider string) ([]accounts.Account, error) {
	ambient := ""
	if f.Ambient != nil {
		ambient = f.Ambient(ctx, provider)
	}
	return f.Store.Candidates(ctx, provider, ambient)
}

// Refused pauses account id and reports whether the request can go out again on another account.
// When every account is paused, advice says what each one waits for.
func (f AccountFailover) Refused(ctx context.Context, provider, id string, refusal accounts.Refusal) (again bool, advice string) {
	if id == "" || f.Store.Pause(ctx, provider, id, refusal) != nil {
		return false, ""
	}
	rows, err := f.candidates(ctx, provider)
	if err != nil || len(rows) < 2 {
		return false, ""
	}
	if rows[0].Pause == nil {
		return refusal.Reason != accounts.PauseLimit || !f.Offered, ""
	}
	states := make([]string, len(rows))
	for i, row := range rows {
		if row.Pause == nil {
			continue
		}
		states[i] = row.Name + " is not connected"
		if row.Pause.Reason == accounts.PauseLimit {
			states[i] = row.Name + " is at its limit until " + row.Pause.Until.Local().Format("Mon 15:04")
		}
	}
	return false, fmt.Sprintf("None of the %d accounts can answer: %s. Reconnect one in Providers.", len(rows), strings.Join(states, ", "))
}

// Answered records that account id answered a request sent at sent, which ends its pause.
func (f AccountFailover) Answered(ctx context.Context, provider, id string, sent time.Time) {
	if id != "" {
		_ = f.Store.Resume(ctx, provider, id, sent)
	}
}

func cloneSimpleStreamOptionsWithAuth(opts *ai.SimpleStreamOptions, auth *engine.RequestAuth) *ai.SimpleStreamOptions {
	var cp ai.SimpleStreamOptions
	if opts != nil {
		cp = *opts
	}
	if auth != nil {
		if auth.APIKey != nil {
			key := *auth.APIKey
			cp.APIKey = &key
		}
		if len(auth.Headers) > 0 {
			headers := make(ai.ProviderHeaders, len(cp.Headers)+len(auth.Headers))
			maps.Copy(headers, cp.Headers)
			maps.Copy(headers, auth.Headers)
			cp.Headers = headers
		}
	}
	return &cp
}

// relayStream yields one request's events. A refusal before any content is returned instead, with
// show to yield it after all, its message followed by advice; begun runs at the first other event.
func relayStream(stream ai.AssistantMessageEventStream, err error, begun func(ai.AssistantMessageEvent), yield func(ai.AssistantMessageEvent, error) bool) (refusal *accounts.Refusal, show func(advice string)) {
	if err != nil {
		return refusalOf(err.Error()), func(string) { yield(nil, err) }
	}
	var held []ai.AssistantMessageEvent
	flush := func() bool {
		for _, event := range held {
			if !yield(event, nil) {
				return false
			}
		}
		held = nil
		return true
	}
	started := false
	for event, err := range stream {
		if !started {
			if start, ok := event.(ai.StartEvent); ok && err == nil && (start.Partial == nil || len(start.Partial.Content) == 0) {
				held = append(held, event)
				continue
			}
			message := ""
			failed, _ := event.(ai.ErrorEvent)
			if err != nil {
				message = err.Error()
			} else if failed.Error != nil && failed.Error.ErrorMessage != nil && len(failed.Error.Content) == 0 {
				message = *failed.Error.ErrorMessage
			}
			if refusal := refusalOf(message); refusal != nil {
				return refusal, func(advice string) {
					if err == nil && advice != "" {
						shown := *failed.Error
						text := message + "\n" + advice
						shown.ErrorMessage, failed.Error = &text, &shown
						event = failed
					}
					if flush() {
						yield(event, err)
					}
				}
			}
			started = true
			if err == nil {
				begun(event)
			}
			if !flush() {
				return nil, nil
			}
		}
		if !yield(event, err) || err != nil {
			return nil, nil
		}
	}
	flush()
	return nil, nil
}

// Stream wraps base so that a request its account is refused for before any content (a
// server-revoked token whose local expiry has not passed, a spent plan) goes out again on the
// provider's next account.
func (f AccountFailover) Stream(base engine.StreamFn, registry *config.ModelRegistry) engine.StreamFn {
	if base == nil || registry == nil || f.Store == nil {
		return base
	}
	return func(ctx context.Context, model *ai.Model, llmCtx ai.Context, opts *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
		if model == nil {
			return base(ctx, model, llmCtx, opts)
		}
		provider, sent := string(model.Provider), time.Now()
		id := f.Account(ctx, provider)
		stream, err := base(ctx, model, llmCtx, opts)
		if err != nil && refusalOf(err.Error()) == nil {
			return nil, err
		}
		return func(yield func(ai.AssistantMessageEvent, error) bool) {
			tried := []string{id}
			for {
				refusal, show := relayStream(stream, err, func(event ai.AssistantMessageEvent) {
					if len(tried) > 1 && f.Select != nil {
						f.Select(provider, id)
					}
					if _, failed := event.(ai.ErrorEvent); !failed {
						f.Answered(ctx, provider, id, sent)
					}
				}, yield)
				if refusal == nil {
					if show != nil {
						show("")
					}
					return
				}
				again, advice := f.Refused(ctx, provider, id, *refusal)
				var auth *engine.RequestAuth
				if again {
					id, auth = f.next(ctx, registry, provider, tried)
				}
				if auth == nil {
					show(advice)
					return
				}
				tried, sent = append(tried, id), time.Now()
				stream, err = base(ctx, model, llmCtx, cloneSimpleStreamOptionsWithAuth(opts, auth))
			}
		}, nil
	}
}

// Auth wraps base, which resolves the account the session's requests use, so that they leave one
// that is paused or whose credential does not resolve for the provider's next account, and stay
// there. With every account paused, the one due another try first goes. refused, when set, looks
// further into resolved auth: what it says of an account it knows to be signed out, else "".
func (f AccountFailover) Auth(base engine.GetRequestAuthFunc, registry *config.ModelRegistry, refused func(context.Context, ai.ProviderID, *engine.RequestAuth) string) engine.GetRequestAuthFunc {
	if base == nil || f.Store == nil {
		return base
	}
	return func(ctx context.Context, provider ai.ProviderID) (*engine.RequestAuth, error) {
		name := string(provider)
		auth, err := base(ctx, provider)
		current := f.Account(ctx, name)
		if current == "" {
			return auth, err
		}
		usable := func(id string, auth *engine.RequestAuth, err error) bool {
			ok, refusal := err == nil && auth != nil, ""
			if err != nil && IsAuthRejectionError(err.Error()) {
				refusal = err.Error()
			}
			if ok && refused != nil {
				refusal = refused(ctx, provider, auth)
			}
			if refusal != "" {
				if paused, _ := f.Store.Paused(name, id); paused == nil {
					_ = f.Store.Pause(ctx, name, id, accounts.Refusal{Reason: accounts.PauseRefused, Message: refusal})
				}
			}
			return ok && refusal == ""
		}
		works := usable(current, auth, err)
		paused, _ := f.Store.Paused(name, current)
		if works && paused == nil {
			return auth, nil
		}
		rows, listErr := f.candidates(ctx, name)
		if listErr != nil {
			return auth, err
		}
		for _, row := range rows {
			if row.ID == current {
				continue
			}
			if works && row.Pause != nil && !row.Pause.Until.Before(paused.Until) {
				break // the current account is due first
			}
			resolve, _ := RequestAuthResolvers(registry, f.Store.View(name, row.ID))
			if next, err := resolve(ctx, provider); usable(row.ID, next, err) {
				if f.Select != nil {
					f.Select(name, row.ID)
				}
				return next, nil
			}
		}
		// With none left, the request goes out anyway: its provider's answer says what is wrong.
		return auth, err
	}
}

// next is the first account not paused nor tried whose credential resolves; one whose sign-in the
// provider refuses to renew is paused on the way.
func (f AccountFailover) next(ctx context.Context, registry *config.ModelRegistry, provider string, tried []string) (string, *engine.RequestAuth) {
	rows, _ := f.candidates(ctx, provider)
	for _, row := range rows {
		if row.Pause != nil || slices.Contains(tried, row.ID) {
			continue
		}
		resolve, _ := RequestAuthResolvers(registry, f.Store.View(provider, row.ID))
		auth, err := resolve(ctx, ai.ProviderID(provider))
		if err == nil && auth != nil {
			return row.ID, auth
		}
		if err != nil && IsAuthRejectionError(err.Error()) {
			_ = f.Store.Pause(ctx, provider, row.ID, accounts.Refusal{Reason: accounts.PauseRefused, Message: err.Error()})
		}
	}
	return "", nil
}
