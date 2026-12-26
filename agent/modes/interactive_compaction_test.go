package modes

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/modes/theme"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/tui"
)

func TestAutoCompactionRestoresWorkingIndicator(t *testing.T) {
	for _, reason := range []string{"threshold", "overflow"} {
		t.Run(reason, func(t *testing.T) {
			mode := compactionIndicatorMode(t)
			message := "Still working..."
			mode.interactiveUI.SetWorkingMessage(&message)
			mode.interactiveUI.SetWorkingIndicator(&extensions.WorkingIndicatorOptions{Frames: []string{"*"}})
			mode.handleEvent(engine.AgentStartEvent{})
			mode.handleEvent(agent.CompactionStartEvent{Reason: reason})
			if status, ok := mode.statusIndicator.(*StatusIndicator); !ok || status.Kind != StatusCompaction {
				t.Fatalf("compaction status = %#v", mode.statusIndicator)
			}
			// Continuation after compaction starts another turn, not another agent run.
			mode.handleEvent(agent.CompactionEndEvent{Reason: reason})
			mode.handleEvent(engine.ToolExecutionStartEvent{ToolName: "bash", ToolCallID: "continued", Args: map[string]any{"command": "printf done"}})
			if rendered := selectorANSI.ReplaceAllString(strings.Join(mode.status.Render(36), "\n"), ""); !strings.Contains(rendered, "* Still working...") {
				t.Fatalf("active compacted run lost indicator: %q", rendered)
			}
			lane := compactStatus{Component: mode.status, Inline: mode.statusInEditor}
			visible := append(lane.Render(36), mode.editor.Render(36)...)
			if rendered := strings.Join(visible, "\n"); !strings.Contains(rendered, "Still working...") {
				t.Fatalf("status lane and editor lost working indicator: %q", rendered)
			}
			mode.interactiveUI.SetWorkingMessage(nil)
			lane.Render(36)
			if rendered := strings.Join(mode.editor.Render(36), "\n"); !strings.Contains(rendered, "working") {
				t.Fatalf("stock working indicator missing from editor border: %q", rendered)
			}
			mode.handleEvent(agent.AgentSettledEvent{})
			if rendered := strings.Join(mode.status.Render(36), "\n"); strings.Contains(strings.ToLower(rendered), "working") {
				t.Fatalf("settled run retained indicator: %q", rendered)
			}
		})
	}
}

func TestCompactionIndicatorRespectsHiddenAndIdle(t *testing.T) {
	for _, test := range []struct {
		name, reason    string
		active, visible bool
	}{
		{"hidden", "threshold", true, false},
		{"idle", "threshold", false, true},
		{"manual", "manual", true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			mode := compactionIndicatorMode(t)
			mode.streaming = test.active
			mode.interactiveUI.SetWorkingVisible(test.visible)
			mode.handleEvent(agent.CompactionStartEvent{Reason: test.reason})
			mode.handleEvent(agent.CompactionEndEvent{Reason: test.reason, Aborted: true})
			if rendered := strings.ToLower(strings.Join(mode.status.Render(36), "\n")); strings.Contains(rendered, "working") || strings.Contains(rendered, "compacting") {
				t.Fatalf("unexpected status: %q", rendered)
			}
		})
	}
}

func TestBranchSummaryShowsItselfAndEscapeCancelsIt(t *testing.T) {
	mode := compactionIndicatorMode(t)
	manager := mode.session.Manager()
	first, err := manager.AppendMessage(json.RawMessage(`{"role":"user","content":"first"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AppendMessage(json.RawMessage(`{"role":"user","content":"second"}`)); err != nil {
		t.Fatal(err)
	}
	settings, err := config.NewSettingsManager(manager.GetCWD(), config.WithAgentDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	model, asked := cacheStatsModels[0], make(chan struct{})
	mode.session.Dispose()
	mode.session, err = agent.NewSessionRuntime(agent.SessionRuntimeConfig{
		Agent: engine.NewAgent(nil, engine.WithInitialState(engine.AgentState{Model: &model})), SessionManager: manager, Settings: settings,
		Complete: func(ctx context.Context, _ *ai.Model, _ ai.Context, _ *ai.SimpleStreamOptions) (*ai.AssistantMessage, error) {
			close(asked)
			<-ctx.Done()
			return nil, ctx.Err()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mode.setupKeyHandlers()
	mode.setupEditorSubmitHandler()

	done := make(chan struct{})
	go func() { defer close(done); mode.navigateFromTree(first) }()
	waitUntil(t, "the summary question", func() bool { return len(mode.ui.VisibleOverlayComponents()) > 0 })
	dialog := mode.ui.VisibleOverlayComponents()[0].(tui.InputHandler)
	dialog.HandleInput(tui.KeyEvent{Raw: "\x1b[B"})
	dialog.HandleInput(tui.KeyEvent{Raw: "\r"})
	<-asked
	mode.mu.Lock()
	status, ok := mode.statusIndicator.(*StatusIndicator)
	mode.mu.Unlock()
	if !ok || status.Kind != StatusBranchSummary {
		t.Fatalf("status = %#v, want the branch summary's", status)
	}
	for key, send := range map[string]func(string){"enter": mode.editor.OnSubmit, "follow-up": func(text string) { mode.submitPrompt(text, true) }} {
		if send(key); mode.editor.GetText() != key {
			t.Fatalf("a message sent meanwhile with %s left the editor with %q", key, mode.editor.GetText())
		}
	}
	mode.editor.OnEscape()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Escape did not cancel the summary")
	}
	if notice := mode.statusNoticeText(); !strings.Contains(notice, "cancelled") {
		t.Fatalf("notice = %q", notice)
	}
}

func compactionIndicatorMode(t *testing.T) *InteractiveMode {
	t.Helper()
	mode := newPendingToolMode(t, nil)
	if _, err := mode.session.Manager().AppendSessionInfo("Named session"); err != nil {
		t.Fatal(err)
	}
	mode.status = &tui.Container{}
	mode.editorContainer = &tui.Container{}
	mode.interactiveUI = NewInteractiveUI(mode)
	mode.editor = NewCustomEditor(mode.ui, theme.EditorTheme(), NewAppKeybindings(nil))
	mode.editor.setTopBorderDecorator(func(width int, base string, border tui.StyleFunc) string {
		return mode.editorTopBorder(width, base, border).Line
	})
	mode.editorContainer.AddChild(mode.editor)
	t.Cleanup(func() { mode.clearStatusIndicator(); mode.session.Dispose() })
	return mode
}
