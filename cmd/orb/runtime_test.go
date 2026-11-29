package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/accounts"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/internal/toolenv"
	"github.com/OrdalieTech/orb/platforms/native"
	nativeaccounts "github.com/OrdalieTech/orb/platforms/native/accounts"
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
			if next, rotated, err := store.NextAccount(t.Context(), "local"); err != nil || !rotated || next.ID != accounts.DefaultID {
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
