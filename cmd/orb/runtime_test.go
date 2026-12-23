package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/accounts"
	"github.com/OrdalieTech/orb/ai/auth/oauth"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/internal/toolenv"
	"github.com/OrdalieTech/orb/platforms/native"
	nativeaccounts "github.com/OrdalieTech/orb/platforms/native/accounts"
	"github.com/OrdalieTech/orb/plugins/usage"
)

func TestCreateRuntimeInputsScopesCLIAPIKeyToSelectedProvider(t *testing.T) {
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	models := `{"providers":{"local":{"baseUrl":"http://localhost/v1","api":"openai-completions","models":[{"id":"one"},{"id":"two"}]},"other":{"baseUrl":"http://localhost/v1","api":"openai-completions","models":[{"id":"foreign"}]}}}`
	if err := os.WriteFile(filepath.Join(agentDir, "models.json"), []byte(models), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvAgentDir, agentDir)
	provider, modelID, key := "local", "one", "runtime-key"
	inputs, err := createRuntimeInputs(root, CLIArgs{Provider: &provider, Model: &modelID, APIKey: &key}, engine.AgentMessages{})
	if err != nil {
		t.Fatal(err)
	}
	available := inputs.AvailableModels()
	if !modelListContains(available, "local", "one") || !modelListContains(available, "local", "two") || modelListContains(available, "other", "foreign") {
		t.Fatalf("runtime-key models = %#v", available)
	}
	resolved, err := inputs.GetAPIKey(context.Background(), "local")
	if err != nil || resolved == nil || *resolved != key {
		t.Fatalf("selected-provider key = %v, %v", resolved, err)
	}
	resolved, err = inputs.GetAPIKey(context.Background(), "other")
	if err != nil || resolved != nil {
		t.Fatalf("foreign-provider key = %v, %v", resolved, err)
	}
}

func modelListContains(models []ai.Model, provider, id string) bool {
	for _, model := range models {
		if string(model.Provider) == provider && model.ID == id {
			return true
		}
	}
	return false
}

// Claude Code's native tools stand in for Orb's, so a Claude session gets the
// tools' environment: an agent's credentials stay out.
func TestClaudeRunsWithTheToolEnvironment(t *testing.T) {
	t.Setenv(toolenv.Allow, "PATH,HOME")
	t.Setenv("BUZZ_PRIVATE_KEY", "agent-secret")
	t.Setenv("CLAUDE_CONFIG_DIR", "/claude")
	env := claudeEnv()
	for _, want := range []string{"CLAUDE_CONFIG_DIR=/claude", "PATH=" + os.Getenv("PATH")} {
		if !slices.Contains(env, want) {
			t.Errorf("env lacks %s: %v", want, env)
		}
	}
	if toolenv.Get(env, "BUZZ_PRIVATE_KEY") != "" {
		t.Errorf("env holds the agent's key: %v", env)
	}
}

func TestNamedClaudePluginLoadsWithoutOtherExtensions(t *testing.T) {
	agentDir := t.TempDir()
	t.Setenv(config.EnvAgentDir, agentDir)
	// Without Node, the background refresh of the catalog installs no SDK in agentDir.
	if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(`{"plugins":{"claude-sessions":{"enabled":true,"node":"/no/node"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	provider, model := "claude-sessions", "haiku"
	inputs, err := createRuntimeInputs(t.TempDir(), CLIArgs{NoExtensions: true, Extensions: []string{"builtin:claude-sessions"}, Provider: &provider, Model: &model}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := inputs.Agent.Model(); got == nil || got.Provider != "claude-sessions" || got.ID != "haiku" {
		t.Fatalf("model = %+v, want claude-sessions/haiku", got)
	}
	if inputs.RuntimeAuth.ambient == nil {
		t.Fatal("the user's own Claude login is left out of the accounts")
	}
}

type testAccountsDoc struct {
	mu     sync.Mutex
	data   []byte
	writes int
}

func (d *testAccountsDoc) Read(context.Context) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.data, nil
}

func (d *testAccountsDoc) Update(_ context.Context, change func([]byte) ([]byte, error)) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	next, err := change(d.data)
	if err == nil {
		d.data = next
		d.writes++
	}
	return err
}

func TestRuntimeRoundRobinPerSession(t *testing.T) {
	ctx := t.Context()

	t.Run("rotates across sessions, stays sticky within session, and honors explicit switch", func(t *testing.T) {
		doc := &testAccountsDoc{}
		base := aiauth.NewMemoryStore(map[string]*aiauth.Credential{
			"openai-codex": aiauth.APIKeyCredential("codex-default"),
		})
		accStore := accounts.NewStoreWithDocument(doc, base)

		// 3 named accounts on claude-sessions.
		acct1, err := accStore.Add(ctx, "claude-sessions", "One", aiauth.APIKeyCredential("claude-1"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = accStore.Add(ctx, "claude-sessions", "Two", aiauth.APIKeyCredential("claude-2"))
		if err != nil {
			t.Fatal(err)
		}
		acct3, err := accStore.Add(ctx, "claude-sessions", "Three", aiauth.APIKeyCredential("claude-3"))
		if err != nil {
			t.Fatal(err)
		}
		if err := accStore.Select(ctx, "claude-sessions", acct1.ID); err != nil {
			t.Fatal(err)
		}
		// 2 accounts on openai-codex (default + named).
		if _, err := accStore.Add(ctx, "openai-codex", "Second", aiauth.APIKeyCredential("codex-2")); err != nil {
			t.Fatal(err)
		}

		readKey := func(rc *runtimeCredentials, provider string) string {
			t.Helper()
			cred, err := rc.Read(ctx, provider)
			if err != nil || cred == nil || cred.Key == nil {
				t.Fatalf("Read(%q) = %#v, %v", provider, cred, err)
			}
			return *cred.Key
		}

		session1 := newRuntimeCredentials(accStore)
		session2 := newRuntimeCredentials(accStore)
		session3 := newRuntimeCredentials(accStore)
		session4 := newRuntimeCredentials(accStore)

		// Rotate claude-sessions across sessions: 1 -> 2 -> 3 -> 1.
		if got := readKey(session1, "claude-sessions"); got != "claude-1" {
			t.Fatalf("session1 claude-sessions = %q, want claude-1", got)
		}
		if got := readKey(session2, "claude-sessions"); got != "claude-2" {
			t.Fatalf("session2 claude-sessions = %q, want claude-2", got)
		}
		if got := readKey(session3, "claude-sessions"); got != "claude-3" {
			t.Fatalf("session3 claude-sessions = %q, want claude-3", got)
		}
		if got := readKey(session4, "claude-sessions"); got != "claude-1" {
			t.Fatalf("session4 claude-sessions = %q, want claude-1", got)
		}

		// Rotate openai-codex across sessions: default -> codex-2 -> default.
		if got := readKey(session1, "openai-codex"); got != "codex-default" {
			t.Fatalf("session1 openai-codex = %q, want codex-default", got)
		}
		if got := readKey(session2, "openai-codex"); got != "codex-2" {
			t.Fatalf("session2 openai-codex = %q, want codex-2", got)
		}
		if got := readKey(session3, "openai-codex"); got != "codex-default" {
			t.Fatalf("session3 openai-codex = %q, want codex-default", got)
		}

		// Repeated Read / ForProvider inside session1 stay pinned to claude-1.
		for i := 0; i < 3; i++ {
			if got := readKey(session1, "claude-sessions"); got != "claude-1" {
				t.Fatalf("session1 sticky Read %d = %q, want claude-1", i, got)
			}
			bound, err := session1.ForProvider(ctx, "claude-sessions")
			if err != nil {
				t.Fatal(err)
			}
			cred, err := bound.Read(ctx, "claude-sessions")
			if err != nil || cred == nil || cred.Key == nil || *cred.Key != "claude-1" {
				t.Fatalf("session1 sticky ForProvider %d = %#v, %v", i, cred, err)
			}
		}

		// Explicit user switch via Select immediately overrides session1's pin.
		if err := accStore.Select(ctx, "claude-sessions", acct3.ID); err != nil {
			t.Fatal(err)
		}
		if got := readKey(session1, "claude-sessions"); got != "claude-3" {
			t.Fatalf("session1 after explicit Select = %q, want claude-3", got)
		}
	})

	t.Run("a session whose account is removed falls back to the selected one", func(t *testing.T) {
		doc := &testAccountsDoc{}
		base := aiauth.NewMemoryStore(map[string]*aiauth.Credential{"local": aiauth.APIKeyCredential("default-key")})
		accStore := accounts.NewStoreWithDocument(doc, base)
		named, err := accStore.Add(ctx, "local", "Named", aiauth.APIKeyCredential("named-key"))
		if err != nil {
			t.Fatal(err)
		}
		selected, err := accStore.Add(ctx, "local", "Selected", aiauth.APIKeyCredential("selected-key"))
		if err != nil {
			t.Fatal(err)
		}
		onDefault, onNamed := newRuntimeCredentials(accStore), newRuntimeCredentials(accStore)
		for _, step := range []struct {
			session *runtimeCredentials
			want    string
		}{{onDefault, "default-key"}, {onNamed, "named-key"}} {
			if cred, err := step.session.Read(ctx, "local"); err != nil || cred == nil || *cred.Key != step.want {
				t.Fatalf("rotated read = %#v, %v; want %s", cred, err, step.want)
			}
		}
		// Neither account is the selected one, so the selection does not move.
		if err := accStore.Remove(ctx, "local", named.ID); err != nil {
			t.Fatal(err)
		}
		if err := accStore.Remove(ctx, "local", accounts.DefaultID); err != nil {
			t.Fatal(err)
		}
		for _, session := range []*runtimeCredentials{onDefault, onNamed} {
			cred, err := session.Read(ctx, "local")
			if err != nil || cred == nil || *cred.Key != "selected-key" {
				t.Fatalf("after removing the session's account = %#v, %v", cred, err)
			}
			if _, pinned := session.pinnedAccount("local"); pinned {
				t.Fatal("session still pinned to a removed account")
			}
		}
		if active, _ := accStore.ActiveID(ctx, "local"); active != selected.ID {
			t.Fatalf("active = %q, want %q", active, selected.ID)
		}
	})

	t.Run("choosing the selected account in a session overrides its pin", func(t *testing.T) {
		doc := &testAccountsDoc{}
		base := aiauth.NewMemoryStore(map[string]*aiauth.Credential{"local": aiauth.APIKeyCredential("default-key")})
		accStore := accounts.NewStoreWithDocument(doc, base)
		selected, err := accStore.Add(ctx, "local", "Selected", aiauth.APIKeyCredential("selected-key"))
		if err != nil {
			t.Fatal(err)
		}
		session := newRuntimeCredentials(accStore)
		if cred, err := session.Read(ctx, "local"); err != nil || *cred.Key != "default-key" {
			t.Fatalf("rotated read = %#v, %v", cred, err)
		}
		book := accountBook{store: accStore, credentials: session, runtime: session}
		activeIn := func() string {
			t.Helper()
			rows, err := book.list(ctx)
			if err != nil {
				t.Fatal(err)
			}
			active := ""
			for _, row := range rows {
				if row.Provider == "local" && row.Active {
					active += row.ID
				}
			}
			return active
		}
		if got := activeIn(); got != accounts.DefaultID {
			t.Fatalf("the session lists %q as its account, it uses %q", got, accounts.DefaultID)
		}
		if err := book.use(ctx, "local", selected.ID); err != nil {
			t.Fatal(err)
		}
		if cred, err := session.Read(ctx, "local"); err != nil || *cred.Key != "selected-key" {
			t.Fatalf("after choosing the selected account = %#v, %v", cred, err)
		}
		if got := activeIn(); got != selected.ID {
			t.Fatalf("after choosing, the session lists %q", got)
		}
	})

	t.Run("a choice made in another process reaches a pinned session", func(t *testing.T) {
		doc := &testAccountsDoc{}
		base := aiauth.NewMemoryStore(map[string]*aiauth.Credential{"local": aiauth.APIKeyCredential("default-key")})
		accStore := accounts.NewStoreWithDocument(doc, base)
		selected, err := accStore.Add(ctx, "local", "Selected", aiauth.APIKeyCredential("selected-key"))
		if err != nil {
			t.Fatal(err)
		}
		elsewhere := accounts.NewStoreWithDocument(doc, base)
		readKey := func(session *runtimeCredentials) string {
			t.Helper()
			cred, err := session.Read(ctx, "local")
			if err != nil || cred == nil || cred.Key == nil {
				t.Fatalf("read = %#v, %v", cred, err)
			}
			return *cred.Key
		}
		// The account already selected, chosen again.
		session := newRuntimeCredentials(accStore)
		if got := readKey(session); got != "default-key" {
			t.Fatalf("rotated read = %q", got)
		}
		if err := elsewhere.Select(ctx, "local", selected.ID); err != nil {
			t.Fatal(err)
		}
		if got := readKey(session); got != "selected-key" {
			t.Fatalf("after choosing the selected account elsewhere the session reads %q", got)
		}
		// Another account and back between two turns; the cursor first passes the selected one.
		if got := readKey(newRuntimeCredentials(accStore)); got != "selected-key" {
			t.Fatalf("rotated read = %q", got)
		}
		session = newRuntimeCredentials(accStore)
		if got := readKey(session); got != "default-key" {
			t.Fatalf("rotated read = %q", got)
		}
		if err := elsewhere.Select(ctx, "local", accounts.DefaultID); err != nil {
			t.Fatal(err)
		}
		if err := elsewhere.Select(ctx, "local", selected.ID); err != nil {
			t.Fatal(err)
		}
		if got := readKey(session); got != "selected-key" {
			t.Fatalf("after choosing away and back elsewhere the session reads %q", got)
		}
	})

	t.Run("a refresh on a pinned account writes that account", func(t *testing.T) {
		doc := &testAccountsDoc{}
		base := aiauth.NewMemoryStore(map[string]*aiauth.Credential{"local": aiauth.OAuthCredential("default-refresh", "default-access", 0)})
		accStore := accounts.NewStoreWithDocument(doc, base)
		named, err := accStore.Add(ctx, "local", "Named", aiauth.OAuthCredential("named-refresh", "named-access", 0))
		if err != nil {
			t.Fatal(err)
		}
		method := refreshingOAuth{}
		onDefault, onNamed := newRuntimeCredentials(accStore), newRuntimeCredentials(accStore)
		// The named account is the selected one; the first session rotates to the default.
		for _, step := range []struct {
			session *runtimeCredentials
			want    string
		}{{onDefault, "default-access-refreshed"}, {onNamed, "named-access-refreshed"}} {
			result, err := aiauth.ResolveProviderAuth(ctx, "local", aiauth.ProviderAuth{OAuth: method}, step.session, aiauth.EnvironmentContext{}, nil)
			if err != nil || result == nil || *result.Auth.APIKey != step.want {
				t.Fatalf("resolved = %#v, %v; want %s", result, err, step.want)
			}
		}
		if cred, _ := base.Read(ctx, "local"); cred.Access != "default-access-refreshed" {
			t.Fatalf("default account = %#v", cred)
		}
		if cred, _ := accStore.View("local", named.ID).Read(ctx, "local"); cred.Access != "named-access-refreshed" {
			t.Fatalf("named account = %#v", cred)
		}
		if active, _ := accStore.ActiveID(ctx, "local"); active != named.ID {
			t.Fatalf("a refresh moved the selection to %q", active)
		}
	})

	t.Run("single account provider never writes accounts document", func(t *testing.T) {
		doc := &testAccountsDoc{}
		base := aiauth.NewMemoryStore(map[string]*aiauth.Credential{
			"anthropic": aiauth.APIKeyCredential("only-key"),
		})
		accStore := accounts.NewStoreWithDocument(doc, base)
		session := newRuntimeCredentials(accStore)

		for i := 0; i < 3; i++ {
			cred, err := session.Read(ctx, "anthropic")
			if err != nil || cred == nil || cred.Key == nil || *cred.Key != "only-key" {
				t.Fatalf("Read %d = %#v, %v", i, cred, err)
			}
		}
		if doc.writes != 0 {
			t.Fatalf("expected 0 writes for single-account provider, got %d", doc.writes)
		}
	})
}

// refreshingOAuth refreshes every credential it is asked to, marking the access token.
type refreshingOAuth struct{}

func (refreshingOAuth) Name() string { return "refreshing" }
func (refreshingOAuth) Login(context.Context, aiauth.AuthInteraction) (*aiauth.Credential, error) {
	return nil, errors.New("no login")
}
func (refreshingOAuth) Refresh(_ context.Context, credential *aiauth.Credential) (*aiauth.Credential, error) {
	return aiauth.OAuthCredential(credential.Refresh, credential.Access+"-refreshed", time.Now().Add(time.Hour).UnixMilli()), nil
}
func (refreshingOAuth) ToAuth(credential *aiauth.Credential) (aiauth.ModelAuth, error) {
	access := credential.Access
	return aiauth.ModelAuth{APIKey: &access}, nil
}

// roundRobinStore opens agentDir's accounts as an Orb process does: the accounts file beside
// auth.json, or the state database.
func roundRobinStore(t *testing.T, backend, agentDir string) (*accounts.Store, aiauth.CredentialStore, func()) {
	t.Helper()
	if backend == "file" {
		auth, err := config.NewAuthStorage(filepath.Join(agentDir, "auth.json"))
		if err != nil {
			t.Fatal(err)
		}
		return nativeaccounts.NewStore(filepath.Join(agentDir, "accounts.json"), auth), auth, func() {}
	}
	state, err := native.Open(t.Context(), agentDir, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := state.Auth(agentDir)
	if err != nil {
		t.Fatal(err)
	}
	return state.Accounts(agentDir, auth), auth, func() { _ = state.Close() }
}

// Sessions starting at once in many Orb processes on one accounts document each take the next
// account: every account as often, no step of the cursor lost, the document and selection intact.
func TestRuntimeRoundRobinAcrossProcesses(t *testing.T) {
	if os.Getenv("ORB_ROUND_ROBIN_CHILD") != "" {
		return
	}
	const sessions = 12
	for _, backend := range []string{"file", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			agentDir := t.TempDir()
			t.Setenv("ORB_STATE_HOME", filepath.Join(agentDir, "state"))
			store, base, closeStore := roundRobinStore(t, backend, agentDir)
			if _, err := base.Modify(t.Context(), "local", func(*aiauth.Credential) (*aiauth.Credential, error) {
				return aiauth.APIKeyCredential("key-default"), nil
			}); err != nil {
				t.Fatal(err)
			}
			var selected accounts.Account
			for _, key := range []string{"key-b", "key-c"} {
				added, err := store.Add(t.Context(), "local", "", aiauth.APIKeyCredential(key))
				if err != nil {
					t.Fatal(err)
				}
				selected = added
			}
			closeStore()
			outputs := make([]string, sessions)
			var group sync.WaitGroup
			for i := range sessions {
				group.Go(func() {
					child := exec.Command(os.Args[0], "-test.run=^TestRuntimeRoundRobinChild$", "-test.v")
					child.Env = append(os.Environ(), "ORB_ROUND_ROBIN_CHILD="+backend, "ORB_ROUND_ROBIN_DIR="+agentDir)
					output, err := child.CombinedOutput()
					if err != nil {
						t.Errorf("child %d: %v\n%s", i, err, output)
					}
					outputs[i] = string(output)
				})
			}
			group.Wait()
			counts := map[string]int{}
			for _, output := range outputs {
				for line := range strings.SplitSeq(output, "\n") {
					if key, ok := strings.CutPrefix(line, "round-robin key: "); ok {
						counts[key]++
					}
				}
			}
			if len(counts) != 3 || counts["key-default"] != sessions/3 || counts["key-b"] != sessions/3 || counts["key-c"] != sessions/3 {
				t.Fatalf("keys over %d sessions = %v", sessions, counts)
			}
			store, _, closeStore = roundRobinStore(t, backend, agentDir)
			defer closeStore()
			rows, err := store.Accounts(t.Context())
			if err != nil || len(rows) != 3 {
				t.Fatalf("accounts after the sessions = %#v, %v", rows, err)
			}
			if active, err := store.ActiveID(t.Context(), "local"); err != nil || active != selected.ID {
				t.Fatalf("selection after the sessions = %q, %v; want %q", active, err, selected.ID)
			}
			// The cursor took every step: the next session starts the cycle again.
			if next, rotated, err := store.NextAccount(t.Context(), "local", ""); err != nil || !rotated || next.ID != accounts.DefaultID {
				t.Fatalf("next = %#v, %v, %v", next, rotated, err)
			}
		})
	}
}

func TestRuntimeRoundRobinChild(t *testing.T) {
	backend := os.Getenv("ORB_ROUND_ROBIN_CHILD")
	if backend == "" {
		return
	}
	store, _, closeStore := roundRobinStore(t, backend, os.Getenv("ORB_ROUND_ROBIN_DIR"))
	defer closeStore()
	credential, err := newRuntimeCredentials(store).Read(t.Context(), "local")
	if err != nil || credential == nil || credential.Key == nil {
		t.Fatalf("read = %#v, %v", credential, err)
	}
	fmt.Printf("round-robin key: %s\n", *credential.Key)
}

// claudeSubscription is a Claude Pro/Max login of the anthropic provider as its OAuth flow stores
// it: an opaque token and the account the login recorded.
func claudeSubscription(name string, expires int64) *aiauth.Credential {
	credential := aiauth.OAuthCredential(name, "sk-ant-oat01-"+name, expires)
	for key, value := range map[string]string{"accountUuid": "acct-" + name, "email": name + "@example.com", "organizationUuid": "org-" + name} {
		encoded, _ := json.Marshal(value)
		credential.SetExtra(key, encoded)
	}
	return credential
}

// New sessions take turns on the anthropic provider's Claude Pro/Max logins, each keeps its own,
// a token refresh writes the session's account, and choosing an account moves the session to it.
func TestRuntimeRoundRobinAcrossClaudeSubscriptions(t *testing.T) {
	ctx := t.Context()
	base := aiauth.NewMemoryStore(nil)
	store := accounts.NewStoreWithDocument(&testAccountsDoc{}, base)
	later := time.Now().Add(time.Hour).UnixMilli()
	var ids []string
	for _, login := range []*aiauth.Credential{claudeSubscription("one", later), claudeSubscription("two", 0), claudeSubscription("three", later)} {
		added, err := store.Login(ctx, "anthropic", login)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, added.ID)
	}
	if ids[0] != accounts.DefaultID || ids[1] == accounts.DefaultID || ids[1] == ids[2] {
		t.Fatalf("logins stored as %q", ids)
	}
	var refreshes atomic.Int32
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refreshes.Add(1)
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"access_token":"sk-ant-oat01-`+body["refresh_token"]+`-refreshed","refresh_token":"`+body["refresh_token"]+`-next","expires_in":3600}`)
	}))
	defer tokens.Close()
	method := aiauth.ProviderAuth{OAuth: oauth.NewAnthropic(&oauth.AnthropicOptions{TokenURL: tokens.URL})}
	token := func(session *runtimeCredentials) string {
		t.Helper()
		result, err := aiauth.ResolveProviderAuth(ctx, "anthropic", method, session, aiauth.EnvironmentContext{}, nil)
		if err != nil || result == nil || result.Auth.APIKey == nil {
			t.Fatalf("resolved = %#v, %v", result, err)
		}
		return *result.Auth.APIKey
	}
	sessions := []*runtimeCredentials{newRuntimeCredentials(store), newRuntimeCredentials(store), newRuntimeCredentials(store), newRuntimeCredentials(store)}
	want := []string{"sk-ant-oat01-one", "sk-ant-oat01-two-refreshed", "sk-ant-oat01-three", "sk-ant-oat01-one"}
	for range 3 {
		for i, session := range sessions {
			if got := token(session); got != want[i] {
				t.Fatalf("session %d uses %q, want %q", i, got, want[i])
			}
		}
	}
	if refreshes.Load() != 1 {
		t.Fatalf("%d refreshes, want 1", refreshes.Load())
	}
	refreshed, err := store.View("anthropic", ids[1]).Read(ctx, "anthropic")
	if err != nil || refreshed.Refresh != "two-next" || string(refreshed.Extra["email"]) != `"two@example.com"` {
		t.Fatalf("refreshed account = %#v, %v", refreshed, err)
	}
	if first, _ := base.Read(ctx, "anthropic"); first.Refresh != "one" {
		t.Fatalf("the refresh wrote the default account: %#v", first)
	}
	if third, _ := store.View("anthropic", ids[2]).Read(ctx, "anthropic"); third.Refresh != "three" {
		t.Fatalf("the refresh wrote another account: %#v", third)
	}
	if active, _ := store.ActiveID(ctx, "anthropic"); active != ids[2] {
		t.Fatalf("a refresh moved the selection to %q", active)
	}
	book := accountBook{store: store, credentials: sessions[0], runtime: sessions[0]}
	if err := book.use(ctx, "anthropic", ids[2]); err != nil {
		t.Fatal(err)
	}
	if got := token(sessions[0]); got != "sk-ant-oat01-three" {
		t.Fatalf("after choosing the third account the session uses %q", got)
	}
	rows, err := book.list(ctx)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, row := range rows {
		if row.Provider == "anthropic" {
			names = append(names, fmt.Sprint(row.Name, row.Active))
		}
	}
	if strings.Join(names, " ") != "one@example.comfalse two@example.comfalse three@example.comtrue" {
		t.Fatalf("anthropic rows = %q", names)
	}
}

// The accounts book behind the Providers view, `orb accounts` and the usage-limit offer reads each
// Claude Pro/Max login's own limits, none for an API key, and switches between the logins.
func TestAccountBookReadsEachClaudeSubscriptionsLimits(t *testing.T) {
	ctx := t.Context()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		used := map[string]string{"Bearer sk-ant-oat01-one": "95", "Bearer sk-ant-oat01-two": "10"}[r.Header.Get("Authorization")]
		if used == "" {
			http.Error(w, "unknown token", http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"five_hour":{"utilization":`+used+`,"resets_at":"2030-01-01T00:00:00Z"},"seven_day":{"utilization":50,"resets_at":"2030-01-05T00:00:00Z"}}`)
	}))
	defer server.Close()
	store := accounts.NewStoreWithDocument(&testAccountsDoc{}, aiauth.NewMemoryStore(nil))
	later := time.Now().Add(time.Hour).UnixMilli()
	var ids []string
	for _, login := range []*aiauth.Credential{claudeSubscription("one", later), claudeSubscription("two", later), aiauth.APIKeyCredential("sk-ant-api03-key")} {
		added, err := store.Login(ctx, "anthropic", login)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, added.ID)
	}
	session := newRuntimeCredentials(store)
	registry, err := config.NewModelRegistryWithCredentials(t.TempDir(), session)
	if err != nil {
		t.Fatal(err)
	}
	book := accountBook{store: store, credentials: session, registry: registry, runtime: session, requests: &usage.Cache{}, quota: usage.Client{AnthropicURL: server.URL}}
	for i, want := range []string{"5h 5% · 7d 50% left", "5h 90% · 7d 50% left", ""} {
		snapshot, err := book.usage(ctx, "anthropic", ids[i])
		switch {
		case want == "" && !errors.Is(err, usage.ErrUnavailable):
			t.Fatalf("API key account usage = %+v, %v", snapshot, err)
		case want != "" && (err != nil || snapshot.Summary() != want):
			t.Fatalf("account %d usage = %q, %v; want %q", i, snapshot.Summary(), err, want)
		}
	}
	if err := book.use(ctx, "anthropic", ids[1]); err != nil {
		t.Fatal(err)
	}
	resolved, err := registry.ResolveProviderAuth(ctx, "anthropic", nil)
	if err != nil || resolved == nil || *resolved.Auth.APIKey != "sk-ant-oat01-two" {
		t.Fatalf("after switching the session resolves %#v, %v", resolved, err)
	}
}
