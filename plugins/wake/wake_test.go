package wake

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai/providers/faux"
	"github.com/OrdalieTech/orb/internal/document"
)

// closingStore ends the session holding the wake while Advance claims it, as a
// conversation closing at that moment does.
type closingStore struct {
	Store
	close func()
}

func (s closingStore) Claim(ctx context.Context, w Wake, next *Wake) (bool, error) {
	claimed, err := s.Store.Claim(ctx, w, next)
	if s.close != nil {
		s.close()
	}
	return claimed, err
}

// A wake whose session closes as it is delivered goes to the host's deliver,
// which opens the session again, instead of to the closed session's API: that
// one panics once stale, and from the host's loop the panic ends the process.
func TestAWakeWhoseSessionClosesAsItFiresIsDeliveredByTheHost(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC)
	store := &closingStore{Store: InDocument(&document.Memory{})}
	delivered := make(chan Wake, 1)
	scheduler := New(store, func() time.Time { return now }, func(_ context.Context, w Wake) error {
		delivered <- w
		return nil
	})
	provider := faux.New()
	registry := extensions.NewRegistry(root)
	if err := registry.Register("wake", scheduler.Extension()); err != nil {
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
		Model: provider.GetModel(), StreamFn: provider.StreamSimple, Resources: &agent.Resources{SystemPrompt: &prompt},
		ExtensionRegistry: registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer result.Session.Dispose()
	id := manager.GetSessionID()
	scheduler.mu.Lock()
	live := scheduler.live[id] != nil
	scheduler.mu.Unlock()
	if !live {
		t.Fatal("the open session is not where its wakes go")
	}
	if err := store.Put(t.Context(), Wake{ID: "w1", Session: id, Prompt: "check the build", Due: now}); err != nil {
		t.Fatal(err)
	}
	store.close = result.Session.Dispose
	if _, err := scheduler.Advance(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case w := <-delivered:
		if w.ID != "w1" {
			t.Fatalf("delivered %#v", w)
		}
	default:
		t.Fatal("the wake was lost with its session")
	}
}
