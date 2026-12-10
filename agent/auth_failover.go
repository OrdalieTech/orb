package agent

import (
	"context"
	"maps"
	"strings"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/auth/accounts"
	"github.com/OrdalieTech/orb/engine"
)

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
		"token_expired",
		"expired token",
		"invalid_api_key",
		"invalid api key",
		"invalid_token",
		"invalid token",
		"refresh_token_reused",
		"not logged in",
		"authentication_error",
		"authentication failed",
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

func isPreContentAuthEvent(ev ai.AssistantMessageEvent) bool {
	start, ok := ev.(ai.StartEvent)
	return ok && (start.Partial == nil || len(start.Partial.Content) == 0)
}

func isPreContentAuthErrorEvent(ev ai.AssistantMessageEvent) bool {
	errEv, ok := ev.(ai.ErrorEvent)
	if !ok || errEv.Error == nil {
		return false
	}
	if len(errEv.Error.Content) > 0 || errEv.Error.ErrorMessage == nil {
		return false
	}
	return IsAuthRejectionError(*errEv.Error.ErrorMessage)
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

// WrapStreamAuthFailover wraps a stream function so that if a provider rejects a credential
// before emitting any assistant content (for example, a server-revoked OAuth access token
// whose local expiry timestamp has not passed yet), the runtime transparently fails over to
// another healthy account in accountStore and notifies onSelected.
func WrapStreamAuthFailover(
	base engine.StreamFn,
	registry *config.ModelRegistry,
	accountStore *accounts.Store,
	onSelected func(provider, accountID string),
) engine.StreamFn {
	if base == nil || registry == nil || accountStore == nil {
		return base
	}
	return func(ctx context.Context, model *ai.Model, llmCtx ai.Context, opts *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
		if model == nil {
			return base(ctx, model, llmCtx, opts)
		}
		failedKey := ""
		if opts != nil && opts.APIKey != nil {
			failedKey = *opts.APIKey
		}

		tryAlternativeAccounts := func(yield func(ai.AssistantMessageEvent, error) bool) bool {
			all, listErr := accountStore.Accounts(ctx)
			if listErr != nil || len(all) < 2 {
				return false
			}
			provider := string(model.Provider)
			triedKeys := map[string]bool{}
			if failedKey != "" {
				triedKeys[failedKey] = true
			}
			for _, acct := range all {
				if acct.Provider != provider {
					continue
				}
				candResolve, _ := RequestAuthResolvers(registry, accountStore.View(provider, acct.ID))
				candAuth, authErr := candResolve(ctx, model.Provider)
				if authErr != nil || candAuth == nil {
					continue
				}
				candKey := ""
				if candAuth.APIKey != nil {
					candKey = *candAuth.APIKey
				}
				if candKey != "" && triedKeys[candKey] {
					continue
				}
				if candKey != "" {
					triedKeys[candKey] = true
				}
				retryOpts := cloneSimpleStreamOptionsWithAuth(opts, candAuth)
				retryStream, rErr := base(ctx, model, llmCtx, retryOpts)
				if rErr != nil {
					if IsAuthRejectionError(rErr.Error()) {
						continue
					}
					yield(nil, rErr)
					return true
				}
				var retryBuf []ai.AssistantMessageEvent
				retryEmitted := false
				retryRejected := false
				for ev, iterErr := range retryStream {
					if iterErr != nil {
						if !retryEmitted && IsAuthRejectionError(iterErr.Error()) {
							retryRejected = true
							break
						}
						for _, b := range retryBuf {
							if !yield(b, nil) {
								return true
							}
						}
						yield(ev, iterErr)
						return true
					}
					if !retryEmitted {
						if isPreContentAuthErrorEvent(ev) {
							retryRejected = true
							break
						}
						if isPreContentAuthEvent(ev) {
							retryBuf = append(retryBuf, ev)
							continue
						}
						if onSelected != nil {
							onSelected(provider, acct.ID)
						}
						for _, b := range retryBuf {
							if !yield(b, nil) {
								return true
							}
						}
						retryBuf = nil
						retryEmitted = true
					}
					if !yield(ev, nil) {
						return true
					}
				}
				if retryRejected {
					continue
				}
				if !retryEmitted {
					if onSelected != nil {
						onSelected(provider, acct.ID)
					}
					for _, b := range retryBuf {
						if !yield(b, nil) {
							return true
						}
					}
				}
				return true
			}
			return false
		}

		first, err := base(ctx, model, llmCtx, opts)
		if err != nil {
			if !IsAuthRejectionError(err.Error()) {
				return nil, err
			}
			return func(yield func(ai.AssistantMessageEvent, error) bool) {
				if !tryAlternativeAccounts(yield) {
					yield(nil, err)
				}
			}, nil
		}

		return func(yield func(ai.AssistantMessageEvent, error) bool) {
			var buffered []ai.AssistantMessageEvent
			emitted := false
			var authErrEvent ai.AssistantMessageEvent
			var authErr error

			for ev, iterErr := range first {
				if iterErr != nil {
					if !emitted && IsAuthRejectionError(iterErr.Error()) {
						authErr = iterErr
						break
					}
					for _, b := range buffered {
						if !yield(b, nil) {
							return
						}
					}
					yield(ev, iterErr)
					return
				}
				if !emitted {
					if isPreContentAuthErrorEvent(ev) {
						authErrEvent = ev
						break
					}
					if isPreContentAuthEvent(ev) {
						buffered = append(buffered, ev)
						continue
					}
					for _, b := range buffered {
						if !yield(b, nil) {
							return
						}
					}
					buffered = nil
					emitted = true
				}
				if !yield(ev, nil) {
					return
				}
			}

			if authErrEvent == nil && authErr == nil {
				for _, b := range buffered {
					if !yield(b, nil) {
						return
					}
				}
				return
			}

			if tryAlternativeAccounts(yield) {
				return
			}
			for _, b := range buffered {
				if !yield(b, nil) {
					return
				}
			}
			if authErr != nil {
				yield(nil, authErr)
				return
			}
			yield(authErrEvent, nil)
		}, nil
	}
}
