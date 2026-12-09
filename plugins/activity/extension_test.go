package activity

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/session"
)

type headlessUI struct {
	extensions.NoopUI
	widget *extensions.Widget
}

func (ui *headlessUI) SetWidget(key string, widget *extensions.Widget, _ *extensions.WidgetOptions) {
	if key == "activity" {
		ui.widget = widget
	}
}

func TestHeadlessSnapshotRetainsCompletedSiblingsUntilBatchFinishes(t *testing.T) {
	registry := extensions.NewRegistry(t.TempDir())
	if err := registry.Register("activity", Extension(nil)); err != nil {
		t.Fatal(err)
	}
	manager, err := session.InMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ui := &headlessUI{}
	runner := extensions.NewRunner(registry, extensions.RunnerOptions{SessionManager: manager, UI: ui, Mode: extensions.ModeRPC})
	runner.Emit(t.Context(), extensions.SessionStartEvent{})

	publish := Publisher(func() extensions.EventBus { return registry.Events() }, manager.GetSessionID(), "Orb")
	publish(Record{ID: "c1", Title: "scout · one", Kind: Agent, State: Running})
	publish(Record{ID: "c2", Title: "worker · two", Kind: Agent, State: Running})
	publish(Record{ID: "c3", Title: "reviewer · three", Kind: Agent, State: Running})

	// c1 completes and c2 fails while c3 is still running: all 3 must stay in the snapshot.
	publish(Record{ID: "c1", Title: "scout · one", Kind: Agent, State: Completed})
	publish(Record{ID: "c2", Title: "worker · two", Kind: Agent, State: Failed})
	if ui.widget == nil || len(ui.widget.Lines) != 1 {
		t.Fatalf("expected active snapshot widget, got %+v", ui.widget)
	}
	raw, ok := strings.CutPrefix(ui.widget.Lines[0], SnapshotSlotPrefix)
	if !ok {
		t.Fatalf("missing prefix: %q", ui.widget.Lines[0])
	}
	var recs []wireRecord
	if err := json.Unmarshal([]byte(raw), &recs); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	if len(recs) != 3 {
		t.Fatalf("len(recs) = %d (%+v), want 3 (completed + failed + running)", len(recs), recs)
	}

	// Once c3 also completes, all records are terminal so the widget clears.
	publish(Record{ID: "c3", Title: "reviewer · three", Kind: Agent, State: Completed})
	if ui.widget != nil {
		t.Fatalf("expected nil widget once all records are terminal, got %+v", ui.widget)
	}
}

type testHost struct{}

func (testHost) Width() int  { return 80 }
func (testHost) Height() int { return 24 }
func (testHost) Invalidate() {}

type testView struct {
	store    *Store
	toggles  int
	disposed bool
}

func (v *testView) Render(int) []string  { return []string{"activities"} }
func (v *testView) Control(string) error { v.toggles++; return nil }
func (v *testView) Dispose()             { v.disposed = true }

type testUI struct {
	extensions.NoopUI
	view *testView
}

func (ui *testUI) SetWidget(key string, widget *extensions.Widget, opts *extensions.WidgetOptions) {
	if ui.view != nil {
		ui.view.Dispose()
	}
	ui.view = nil
	if widget != nil {
		ui.view = widget.Factory(testHost{}, nil).(*testView)
	}
}

func TestExtensionLifecycleAndSharedView(t *testing.T) {
	registry := extensions.NewRegistry(t.TempDir())
	err := registry.Register("activity", Extension(func(store *Store, _ extensions.UIHost, _ extensions.Theme) View { return &testView{store: store} }))
	if err != nil {
		t.Fatal(err)
	}
	manager, err := session.InMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ui := &testUI{}
	runner := extensions.NewRunner(registry, extensions.RunnerOptions{SessionManager: manager, UI: ui, Mode: extensions.ModeTUI})
	if shortcuts := runner.Shortcuts(nil); len(shortcuts) != 0 {
		t.Fatalf("activity must not add a dedicated shortcut: %v", shortcuts)
	}
	runner.Emit(t.Context(), extensions.SessionStartEvent{})
	if ui.view != nil {
		t.Fatal("empty activity widget")
	}
	publish := Publisher(func() extensions.EventBus { return registry.Events() }, manager.GetSessionID(), "Orb")
	publish(Record{ID: "child", Title: "Review", Kind: Agent, State: Running})
	view := ui.view
	if view == nil || len(view.store.Snapshot()) != 1 {
		t.Fatal("no activity view")
	}
	if !runner.ExecuteCommand(t.Context(), "activity", "") || view.toggles != 1 {
		t.Fatal("command did not expand")
	}
	// Rebinding the same session neither loses work nor recreates the renderer.
	runner.Emit(t.Context(), extensions.SessionStartEvent{})
	if ui.view != view {
		t.Fatal("rebind replaced live view")
	}
	publish(Record{ID: "child", Title: "Review", Kind: Agent, State: Completed})
	if ui.view != view || view.store.Snapshot()[0].State != Completed {
		t.Fatal("lost completion")
	}
	runner.Emit(t.Context(), extensions.InputEvent{Text: "next"})
	if ui.view != nil || !view.disposed {
		t.Fatal("recent activity did not clear")
	}
	publish(Record{ID: "child", Title: "Review", Kind: Agent, State: Running})
	if ui.view != nil {
		t.Fatal("late progress resurrected completion")
	}
	publish(Record{ID: "other", Title: "Tests", Kind: Process, State: Running})
	view = ui.view
	extensions.EmitSessionShutdown(context.Background(), runner, extensions.SessionShutdownEvent{})
	if ui.view != nil || !view.disposed {
		t.Fatal("shutdown leaked widget")
	}
	publish(Record{ID: "late", Title: "Late", Kind: Agent, State: Running})
	if ui.view != nil {
		t.Fatal("shutdown accepted stale activity")
	}
}
