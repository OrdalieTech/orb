package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/providers/faux"
	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/plugins/wake"
)

func TestWakePluginDefaultsOnWhenHostWiresItAndRespectsDisable(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings string
		noExt    bool
		noHost   bool
		wantWake bool
	}{
		{name: "default on", settings: `{}`, wantWake: true},
		{name: "disabled in settings", settings: `{"plugins":{"wake":false}}`, wantWake: false},
		{name: "disabled by --no-extensions", settings: `{}`, noExt: true, wantWake: false},
		{name: "on in settings, run nothing can wake", settings: `{"plugins":{"wake":true}}`, noHost: true, wantWake: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cwd, agentDir := t.TempDir(), t.TempDir()
			if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(tc.settings), 0o600); err != nil {
				t.Fatal(err)
			}
			settings, err := config.NewSettingsManager(cwd, config.WithAgentDir(agentDir))
			if err != nil {
				t.Fatal(err)
			}
			args := CLIArgs{NoExtensions: tc.noExt}
			if !tc.noHost {
				args.wake = newLocalWake(nil, agentDir)
			}
			registry, diagnostics := loadCompiledExtensions(cwd, agentDir, args, settings, nil)
			if len(diagnostics) != 0 {
				t.Fatalf("diagnostics = %v", diagnostics)
			}
			var names []string
			if registry != nil {
				runner := extensions.NewRunner(registry, extensions.RunnerOptions{})
				for _, tool := range runner.AllRegisteredTools() {
					names = append(names, tool.Definition.Name)
				}
			}
			for _, tool := range []string{"schedule_wake", "list_wakes", "cancel_wake"} {
				if slices.Contains(names, tool) != tc.wantWake {
					t.Fatalf("tool %q present=%v, want %v (all=%v)", tool, !tc.wantWake, tc.wantWake, names)
				}
			}
		})
	}
}

func TestPluginsListReportsWakeDefaultOnAndToggleable(t *testing.T) {
	agentDir := t.TempDir()
	t.Setenv(config.EnvAgentDir, agentDir)
	run := func(argv ...string) string {
		var out, errBuf bytes.Buffer
		handled, code := handlePluginsCommand(t.Context(), argv, cliStreams{Stdout: &out, Stderr: &errBuf})
		if !handled || code != 0 {
			t.Fatalf("orb plugins %v -> handled=%v code=%d stderr=%q", argv, handled, code, errBuf.String())
		}
		return out.String()
	}
	findWake := func(raw string) bool {
		for line := range strings.SplitSeq(strings.TrimSpace(raw), "\n") {
			var row struct {
				Name string `json:"name"`
				On   bool   `json:"on"`
			}
			if json.Unmarshal([]byte(line), &row) == nil && row.Name == "wake" {
				return row.On
			}
		}
		t.Fatalf("wake row missing from:\n%s", raw)
		return false
	}
	if !findWake(run("plugins", "list", "--json")) {
		t.Fatal("wake should default to on in `orb plugins list --json`")
	}
	run("plugins", "disable", "wake")
	if findWake(run("plugins", "list", "--json")) {
		t.Fatal("wake remained on after `orb plugins disable wake`")
	}
	run("plugins", "enable", "wake")
	if !findWake(run("plugins", "list", "--json")) {
		t.Fatal("wake remained off after `orb plugins enable wake`")
	}
}

func TestRunLiveWakesDeliversInProcessWithoutMitosis(t *testing.T) {
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	store := wake.InDocument(&document.Memory{})
	scheduler := wake.New(store, time.Now, nil)
	provider := faux.New()
	gotWake := make(chan string, 1)
	provider.SetResponses([]faux.ResponseStep{
		faux.Factory(func(_ context.Context, req ai.Context, _ *ai.StreamOptions, _ faux.State, _ *ai.Model) (*ai.AssistantMessage, error) {
			if len(req.Messages) > 0 {
				raw, _ := json.Marshal(req.Messages[len(req.Messages)-1])
				gotWake <- string(raw)
			}
			return faux.AssistantMessage("awake"), nil
		}),
	})
	registry := extensions.NewRegistry(root)
	if err := registry.Register("wake", scheduler.Extension()); err != nil {
		t.Fatal(err)
	}
	settings, err := config.NewSettingsManager(root, config.WithAgentDir(agentDir))
	if err != nil {
		t.Fatal(err)
	}
	manager, err := session.InMemory(root)
	if err != nil {
		t.Fatal(err)
	}
	prompt := "system"
	result, err := agent.NewAgentSession(agent.AgentSessionOptions{
		CWD: root, AgentDir: agentDir, Settings: settings, SessionManager: manager,
		Model: provider.GetModel(), StreamFn: provider.StreamSimple, Resources: &agent.Resources{SystemPrompt: &prompt},
		ExtensionRegistry: registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer result.Session.Dispose()

	loopCtx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runLiveWakes(loopCtx, scheduler)
	}()
	defer func() {
		stop()
		<-done
	}()

	// Schedule a wake due right away and verify runLiveWakes delivers it in-process.
	if err := store.Put(t.Context(), wake.Wake{
		ID: "live-1", Session: manager.GetSessionID(), CWD: root,
		Prompt: "check status", Due: time.Now().Add(-time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	// Schedule a second wake via the tool to trigger OnChange immediately.
	if _, err := scheduler.Tools(manager.GetSessionID(), root)[0].Execute(
		t.Context(), "call-1", map[string]any{"delay": "10m", "prompt": "later"}, nil,
	); err != nil {
		t.Fatal(err)
	}
	select {
	case text := <-gotWake:
		if !strings.Contains(text, "check status") {
			t.Fatalf("wake text = %q, want check status", text)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for live wake delivery")
	}
}
