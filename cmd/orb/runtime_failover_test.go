package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/accounts"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/plugins/claudesessions"
)

func stubNoopStream(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
	return nil, errors.New("unused")
}

type stubOAuthMethod struct {
	failRefreshToken string
}

func (stubOAuthMethod) Name() string       { return "Stub OAuth" }
func (stubOAuthMethod) LoginLabel() string { return "Sign in" }
func (stubOAuthMethod) Login(context.Context, aiauth.AuthInteraction) (*aiauth.Credential, error) {
	return nil, errors.New("unused")
}
func (s stubOAuthMethod) Refresh(_ context.Context, c *aiauth.Credential) (*aiauth.Credential, error) {
	if c.Refresh == s.failRefreshToken {
		return nil, errors.New("invalid_grant: refresh token revoked")
	}
	return aiauth.OAuthCredential(c.Refresh, "fresh-"+c.Access, time.Now().Add(time.Hour).UnixMilli()), nil
}
func (stubOAuthMethod) ToAuth(c *aiauth.Credential) (aiauth.ModelAuth, error) {
	key := c.Access
	return aiauth.ModelAuth{APIKey: &key}, nil
}

// TestWithAccountFailoverSkipsRevokedOAuthAccount verifies that when a multi-account provider
// (such as openai-codex) has a revoked/expired account pinned or active, withAccountFailover
// automatically falls back to another healthy account and pins it for the session.
func TestWithAccountFailoverSkipsRevokedOAuthAccount(t *testing.T) {
	ctx := t.Context()
	accStore := accounts.NewStoreWithDocument(&testAccountsDoc{}, aiauth.NewMemoryStore(nil))

	// Account 1: expired and refresh fails with invalid_grant.
	badCred := aiauth.OAuthCredential("bad-refresh", "bad-access", time.Now().Add(-time.Hour).UnixMilli())
	badAcc, err := accStore.Add(ctx, "stub-codex", "broken", badCred)
	if err != nil {
		t.Fatal(err)
	}
	// Account 2: valid non-expired token.
	goodCred := aiauth.OAuthCredential("good-refresh", "good-access-token", time.Now().Add(time.Hour).UnixMilli())
	goodAcc, err := accStore.Add(ctx, "stub-codex", "healthy", goodCred)
	if err != nil {
		t.Fatal(err)
	}
	runtimeAuth := newRuntimeCredentials(accStore)
	runtimeAuth.pinAccount(ctx, accStore, "stub-codex", badAcc.ID)

	registry, err := config.NewModelRegistryWithCredentials(t.TempDir(), runtimeAuth)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterProvider(extensions.Provider{
		ID:           "stub-codex",
		Name:         "Stub Codex",
		Auth:         aiauth.ProviderAuth{OAuth: stubOAuthMethod{failRefreshToken: "bad-refresh"}},
		GetModels:    func() ([]ai.Model, error) { return []ai.Model{{ID: "m1", Provider: "stub-codex"}}, nil },
		Stream:       engine.StreamFn(stubNoopStream),
		StreamSimple: engine.StreamFn(stubNoopStream),
	}); err != nil {
		t.Fatal(err)
	}
	baseResolve, _ := agent.RequestAuthResolvers(registry, runtimeAuth)
	wrapped := withAccountFailover(registry, runtimeAuth, accStore, nil, nil, baseResolve)

	got, err := wrapped(ctx, "stub-codex")
	if err != nil || got == nil || got.APIKey == nil || *got.APIKey != "good-access-token" {
		t.Fatalf("withAccountFailover = (%+v, %v), want good-access-token", got, err)
	}
	if pinned, ok := runtimeAuth.pinnedAccount("stub-codex"); !ok || pinned != goodAcc.ID {
		t.Fatalf("expected runtimeAuth to pin healthy account %q, got %q (ok=%v)", goodAcc.ID, pinned, ok)
	}
}

type stubClaudeDirOAuth struct{}

func (stubClaudeDirOAuth) Name() string       { return "Claude" }
func (stubClaudeDirOAuth) LoginLabel() string { return "Sign in" }
func (stubClaudeDirOAuth) Login(context.Context, aiauth.AuthInteraction) (*aiauth.Credential, error) {
	return nil, errors.New("unused")
}
func (stubClaudeDirOAuth) Refresh(_ context.Context, c *aiauth.Credential) (*aiauth.Credential, error) {
	return c, nil
}
func (stubClaudeDirOAuth) ToAuth(c *aiauth.Credential) (aiauth.ModelAuth, error) {
	var dir string
	_ = json.Unmarshal(c.Extra["claudeConfigDir"], &dir)
	return aiauth.ModelAuth{Headers: map[string]*string{claudesessions.AccountDirHeader: &dir}}, nil
}

// TestWithAccountFailoverSkipsSignedOutClaudeAccount verifies that when round-robin pins a
// signed-out Claude account directory, withAccountFailover automatically switches to a healthy
// signed-in Claude account directory on the same host.
func TestWithAccountFailoverSkipsSignedOutClaudeAccount(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script mock")
	}
	ctx := t.Context()
	tmp := t.TempDir()
	deadDir := filepath.Join(tmp, "dead-acc")
	goodDir := filepath.Join(tmp, "good-acc")
	binDir := filepath.Join(tmp, ".local", "bin")
	for _, d := range []string{deadDir, goodDir, binDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	claudeBin := filepath.Join(binDir, "claude")
	script := `#!/bin/sh
if [ "$CLAUDE_CONFIG_DIR" = "` + goodDir + `" ]; then
  echo '{"loggedIn":true,"email":"ok@example.com","subscriptionType":"max"}'
  exit 0
fi
echo '{"loggedIn":false}'
exit 1
`
	if err := os.WriteFile(claudeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + tmp, "PATH=/usr/bin:/bin"}
	settings, err := config.NewSettingsManager(tmp, config.WithAgentDir(filepath.Join(tmp, "agent")))
	if err != nil {
		t.Fatal(err)
	}

	accStore := accounts.NewStoreWithDocument(&testAccountsDoc{}, aiauth.NewMemoryStore(nil))
	makeCred := func(dir string) *aiauth.Credential {
		c := &aiauth.Credential{Type: aiauth.CredentialOAuth, Expires: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()}
		raw, _ := json.Marshal(dir)
		c.SetExtra("claudeConfigDir", raw)
		return c
	}
	deadAcc, err := accStore.Add(ctx, claudesessions.Name, "signed-out", makeCred(deadDir))
	if err != nil {
		t.Fatal(err)
	}
	goodAcc, err := accStore.Add(ctx, claudesessions.Name, "healthy-max", makeCred(goodDir))
	if err != nil {
		t.Fatal(err)
	}
	runtimeAuth := newRuntimeCredentials(accStore)
	runtimeAuth.pinAccount(ctx, accStore, claudesessions.Name, deadAcc.ID)

	registry, err := config.NewModelRegistryWithCredentials(t.TempDir(), runtimeAuth)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterProvider(extensions.Provider{
		ID:           claudesessions.Name,
		Name:         "Claude",
		Auth:         aiauth.ProviderAuth{OAuth: stubClaudeDirOAuth{}},
		GetModels:    func() ([]ai.Model, error) { return []ai.Model{{ID: "default", Provider: claudesessions.Name}}, nil },
		Stream:       engine.StreamFn(stubNoopStream),
		StreamSimple: engine.StreamFn(stubNoopStream),
	}); err != nil {
		t.Fatal(err)
	}
	baseResolve, _ := agent.RequestAuthResolvers(registry, runtimeAuth)
	wrapped := withAccountFailover(registry, runtimeAuth, accStore, settings, env, baseResolve)

	got, err := wrapped(ctx, claudesessions.Name)
	if err != nil || got == nil || got.Headers[claudesessions.AccountDirHeader] == nil || *got.Headers[claudesessions.AccountDirHeader] != goodDir {
		t.Fatalf("withAccountFailover(claude) = (%+v, %v), want dir %q", got, err, goodDir)
	}
	if pinned, ok := runtimeAuth.pinnedAccount(claudesessions.Name); !ok || pinned != goodAcc.ID {
		t.Fatalf("expected runtimeAuth to pin healthy Claude account %q, got %q (ok=%v)", goodAcc.ID, pinned, ok)
	}
}
