package titles

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/providers/faux"
	"github.com/OrdalieTech/orb/engine"
)

// A title still being asked for when its session is replaced (/new, a resume, a
// Mitosis switch) must not reach the session's extension API afterwards: that API
// panics once stale, and the naming goroutine would take the whole process down.
func TestATitlePendingWhenTheSessionEndsIsDropped(t *testing.T) {
	root := t.TempDir()
	provider := faux.New()
	asked, cancelled := make(chan struct{}), make(chan struct{})
	provider.SetResponses([]faux.ResponseStep{
		faux.AssistantMessage("The first claimant wins."),
		faux.Factory(func(ctx context.Context, _ ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
			close(asked)
			select {
			case <-ctx.Done():
				close(cancelled)
			case <-time.After(10 * time.Second):
			}
			return faux.AssistantMessage("Late title"), nil
		}),
	})
	model := provider.GetModel()
	registry := extensions.NewRegistry(root)
	if err := registry.Register("faux", func(api extensions.API) error {
		api.RegisterProvider(extensions.Provider{ID: string(model.Provider), Name: "Faux",
			Auth:         aiauth.ProviderAuth{APIKey: aiauth.EnvAPIKeyAuth{DisplayName: "Faux key", EnvVars: []string{"ORB_TITLES_FAUX_KEY"}}},
			GetModels:    func() ([]ai.Model, error) { return []ai.Model{*model}, nil },
			Stream:       engine.StreamFn(provider.StreamSimple),
			StreamSimple: engine.StreamFn(provider.StreamSimple)})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("titles", Extension()); err != nil {
		t.Fatal(err)
	}
	settings, err := config.NewSettingsManager(root, config.WithAgentDir(filepath.Join(root, "agent")))
	if err != nil {
		t.Fatal(err)
	}
	manager, err := session.InMemory(root)
	if err != nil {
		t.Fatal(err)
	}
	prompt := "system"
	result, err := agent.NewAgentSession(agent.AgentSessionOptions{
		CWD: root, AgentDir: filepath.Join(root, "agent"), Settings: settings, SessionManager: manager,
		Model: model, StreamFn: provider.StreamSimple, Resources: &agent.Resources{SystemPrompt: &prompt},
		ExtensionRegistry: registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := result.Session.PromptSync(t.Context(), "Two phones claimed the same code, why?"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("the session was never named")
	}
	result.Session.Dispose()
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the title request outlived its session")
	}
	if name := manager.GetSessionName(); name != nil {
		t.Fatalf("a replaced session was named %q", *name)
	}
}
