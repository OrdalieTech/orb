package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/accounts"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/internal/toolenv"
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
