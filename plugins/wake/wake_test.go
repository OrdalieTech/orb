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

func TestMatchSkipsOtherHostsWakesWithoutSpinning(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC)
	store := InDocument(&document.Memory{})
	var delivered []string
	scheduler := New(store, func() time.Time { return now }, func(_ context.Context, w Wake) error {
		delivered = append(delivered, w.ID)
		return nil
	})
	scheduler.Match(func(w Wake) bool { return w.Route == "" })
	if err := store.Put(ctx, Wake{ID: "routed", Session: "s1", Route: `{"platform":"buzz"}`, Prompt: "chat", Due: now.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, Wake{ID: "local", Session: "s2", Prompt: "mitosis", Due: now}); err != nil {
		t.Fatal(err)
	}
	next, err := scheduler.Advance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(delivered) != 1 || delivered[0] != "local" {
		t.Fatalf("delivered = %v, want [local]", delivered)
	}
	if !next.IsZero() {
		t.Fatalf("next = %v, want zero (overdue skipped wake must not force 1s spinning)", next)
	}
	remaining, err := store.Due(ctx, now)
	if err != nil || len(remaining) != 1 || remaining[0].ID != "routed" {
		t.Fatalf("routed wake should remain untouched: %+v, err=%v", remaining, err)
	}
}

func TestLiveOnlySchedulerNeverStealsRoutedWakes(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	now := time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC)
	store := InDocument(&document.Memory{})
	scheduler := New(store, func() time.Time { return now }, nil)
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
	if err := store.Put(ctx, Wake{ID: "routed", Session: id, Route: `{"platform":"buzz"}`, Prompt: "chat", Due: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := scheduler.Advance(ctx); err != nil {
		t.Fatal(err)
	}
	remaining, err := store.Due(ctx, now)
	if err != nil || len(remaining) != 1 || remaining[0].ID != "routed" {
		t.Fatalf("live-only scheduler stole routed wake: %+v, err=%v", remaining, err)
	}
}

func TestOnChangeNotifiesOnScheduleCancelAndAdvance(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC)
	store := InDocument(&document.Memory{})
	scheduler := New(store, func() time.Time { return now }, func(context.Context, Wake) error { return nil })
	var seen []time.Time
	scheduler.OnChange(func(next time.Time) { seen = append(seen, next) })
	if _, err := scheduler.schedule(ctx, "s1", "/tmp", map[string]any{"delay": "2m", "prompt": "check"}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || !seen[0].Equal(now.Add(2*time.Minute)) {
		t.Fatalf("after schedule: seen = %v", seen)
	}
	wakes, err := store.List(ctx, "s1")
	if err != nil || len(wakes) != 1 {
		t.Fatalf("wakes = %+v, err=%v", wakes, err)
	}
	if _, err := scheduler.cancel(ctx, "s1", "/tmp", map[string]any{"id": wakes[0].ID}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || !seen[1].IsZero() {
		t.Fatalf("after cancel: seen = %v", seen)
	}
	if _, err := scheduler.schedule(ctx, "s1", "/tmp", map[string]any{"delay": "1m", "prompt": "fire"}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	if _, err := scheduler.Advance(ctx); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 4 || !seen[3].IsZero() {
		t.Fatalf("after advance: seen = %v", seen)
	}
}
