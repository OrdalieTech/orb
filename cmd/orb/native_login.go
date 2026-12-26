package main

import (
	"context"
	"os"

	"github.com/OrdalieTech/orb/agent/config"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/plugins/antigravity"
	"github.com/OrdalieTech/orb/plugins/claudesessions"
	"github.com/OrdalieTech/orb/plugins/usage"
)

// nativeLogin is a provider whose own CLI signs in and keeps the credential. An account Orb adds is a
// directory that CLI runs with; the login the user already has there is listed beside them as "ambient".
type nativeLogin struct {
	ambient func(context.Context, *config.SettingsManager) (label, email string, ok bool)
	// signedOut asks the CLI about a stored account; not knowing is false.
	signedOut        func(context.Context, *config.SettingsManager, *aiauth.Credential) bool
	signedOutMessage string
	forget           func(settings *config.SettingsManager, agentDir string, credential *aiauth.Credential)
	// rotates: sessions take turns on the accounts and leave one that is refused. Where it is unset only
	// the user moves from one account to another.
	rotates bool
}

// nativeLogins are the providers with one, by the name their plugin shares with them.
var nativeLogins = map[string]nativeLogin{
	claudesessions.Name: {
		ambient: func(ctx context.Context, settings *config.SettingsManager) (string, string, bool) {
			return claudesessions.AmbientAccount(ctx, settings, os.Environ())
		},
		signedOut: func(ctx context.Context, settings *config.SettingsManager, credential *aiauth.Credential) bool {
			return claudesessions.SignedOut(ctx, settings, os.Environ(), credential)
		},
		signedOutMessage: claudesessions.SignedOutMessage,
		forget: func(settings *config.SettingsManager, agentDir string, credential *aiauth.Credential) {
			claudesessions.ForgetAccount(settings, agentDir, os.Environ(), credential)
		},
		rotates: true,
	},
	antigravity.Name: {
		ambient: func(ctx context.Context, _ *config.SettingsManager) (string, string, bool) {
			return antigravity.AmbientAccount(ctx, os.Environ())
		},
		signedOut: func(ctx context.Context, _ *config.SettingsManager, credential *aiauth.Credential) bool {
			return antigravity.SignedOut(ctx, os.Environ(), credential)
		},
		signedOutMessage: antigravity.SignedOutMessage,
		forget: func(_ *config.SettingsManager, agentDir string, credential *aiauth.Credential) {
			antigravity.ForgetAccount(agentDir, credential)
		},
	},
}

// enabledLogin is provider's native login while its plugin is on.
func enabledLogin(settings *config.SettingsManager, provider string) (nativeLogin, bool) {
	login, native := nativeLogins[provider]
	return login, native && settings != nil && settings.GetPlugins()[provider]
}

// ambientEmail is who the user is signed in as in a provider's own CLI while its plugin is on: the login
// the provider's default account stands for.
func ambientEmail(settings *config.SettingsManager) func(context.Context, string) string {
	return func(ctx context.Context, provider string) string {
		email := ""
		if login, enabled := enabledLogin(settings, provider); enabled {
			_, email, _ = login.ambient(ctx, settings)
		}
		return email
	}
}

// rotates reports whether sessions take turns on provider's accounts.
func rotates(provider string) bool {
	login, native := nativeLogins[provider]
	return !native || login.rotates
}

// nativeUsage reads the plan limits of the providers whose own CLI reports them.
func nativeUsage() map[string]usage.Reader {
	return map[string]usage.Reader{antigravity.Name: antigravity.Usage(os.Environ())}
}
