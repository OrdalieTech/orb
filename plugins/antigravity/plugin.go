package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	work "github.com/OrdalieTech/orb/plugins/activity"
)

// nativeToolNames are inert stubs so Antigravity tool calls render cleanly in Orb's
// transcripts and never confuse Orb's tool renderer.
var nativeToolNames = []string{
	"run_command", "view_file", "replace_file_content", "multi_replace_file_content",
	"write_to_file", "grep_search", "find_by_name", "list_dir",
}

// Model resolves an explicit `--provider antigravity` / `--model ...` CLI selection
// when the plugin is enabled.
func Model(provider, model *string, settings *config.SettingsManager) *ai.Model {
	if settings == nil || !settings.GetPlugins()[Name] {
		return nil
	}
	if provider != nil && *provider != Name {
		return nil
	}
	models := DefaultModels()
	if model == nil || *model == "" {
		if provider != nil && *provider == Name {
			m := models[0]
			return &m
		}
		return nil
	}
	want := strings.TrimSpace(*model)
	for _, m := range models {
		if strings.EqualFold(m.ID, want) {
			cp := m
			return &cp
		}
	}
	if provider != nil && *provider == Name {
		m := makeModel(want, want, []string{"low", "medium", "high"})
		return &m
	}
	return nil
}

// Management registers the Antigravity provider, live model catalog discovery,
// thinking-level persistence, and official delegated login (zero OAuth token handling).
func Management(settings *config.SettingsManager, agentDir string, env []string) extensions.Factory {
	envCopy := append([]string(nil), env...)
	return func(api extensions.API) error {
		if settings != nil {
			p := newCatalogProvider(settings, agentDir, envCopy)
			api.RegisterProvider(p.registration())
		}
		api.On(extensions.EventThinkingLevelSelect, func(_ context.Context, event extensions.Event, cmdCtx extensions.Context) (any, error) {
			selected, _ := event.(extensions.ThinkingLevelSelectEvent)
			if m := cmdCtx.Model(); m != nil && m.Provider == Name && selected.Level != "" && settings != nil {
				settings.SetModelThinkingLevel(Name, m.ID, selected.Level)
			}
			return nil, nil
		})
		return nil
	}
}

// Configure attaches the Antigravity ACP executor to a session runtime when the
// plugin is enabled. Safe to compose alongside claude-sessions and native Orb models.
func Configure(cfg *agent.SessionRuntimeConfig, agentDir string, env []string) (func(*agent.SessionRuntime), error) {
	if cfg == nil || cfg.Settings == nil || !cfg.Settings.GetPlugins()[Name] {
		return func(*agent.SessionRuntime) {}, nil
	}
	envCopy := append([]string(nil), env...)
	var runtime *agent.SessionRuntime
	askable := cfg.ExtensionMode == extensions.ModeTUI || cfg.ExtensionMode == extensions.ModeRPC
	cachePath := modelsCachePath(agentDir)

	opts := Options{
		Manager: cfg.SessionManager,
		CWD:     cfg.SessionManager.GetCWD(),
		Env:     envCopy,
		Ask: func(ctx context.Context, title string, choices []string) (string, error) {
			if (!askable && extensions.InputHandlerFromContext(ctx) == nil) || runtime == nil {
				return "", errNoUI
			}
			return runtime.RequestInput(ctx, title, choices)
		},
		Activity: work.Publisher(func() extensions.EventBus {
			if runtime != nil {
				if runner := runtime.ExtensionRunner(); runner != nil {
					return runner.Events()
				}
			}
			return nil
		}, cfg.SessionManager.GetSessionID(), "Antigravity"),
		OnModels: func(models []ai.Model) {
			saveCachedModels(cachePath, models)
		},
	}

	driver, err := New(opts)
	if err != nil {
		return nil, err
	}

	cfg.Agent.SetSessionLoop(isAntigravityModel, driver.Loop)

	prevContextUsage := cfg.ContextUsage
	cfg.ContextUsage = func() *harness.ContextUsage {
		if isAntigravityModel(cfg.Agent.Model()) {
			if u := antigravityContextUsage(cfg.SessionManager); u != nil {
				return u
			}
			if runtime != nil {
				return runtime.EstimateContextUsage()
			}
			return nil
		}
		if prevContextUsage != nil {
			return prevContextUsage()
		}
		if runtime != nil {
			return runtime.EstimateContextUsage()
		}
		return nil
	}

	for _, name := range nativeToolNames {
		if !slices.ContainsFunc(cfg.BaseTools, func(t engine.AgentTool) bool { return t.Spec().Name == name }) {
			cfg.BaseTools = append(cfg.BaseTools, inertTool{name: name})
		}
	}

	return func(s *agent.SessionRuntime) {
		runtime = s
		ch, _ := s.SubscribeChan(1)
		go func() {
			for range ch {
			}
			_ = driver.Close()
		}()
	}, nil
}

func antigravityContextUsage(manager *session.SessionManager) *harness.ContextUsage {
	if manager == nil {
		return nil
	}
	for e := manager.GetLeafEntry(); e != nil; {
		if e.Type == "model_change" {
			break
		}
		if e.Type == "custom" && e.CustomType == customContextType && len(e.Data) > 0 {
			var snap contextSnapshot
			if json.Unmarshal(e.Data, &snap) == nil && snap.ContextWindow > 0 {
				tok := snap.Tokens
				pct := snap.Percent
				return &harness.ContextUsage{
					Tokens:        &tok,
					ContextWindow: float64(snap.ContextWindow),
					Percent:       &pct,
				}
			}
		}
		if e.ParentID == nil {
			break
		}
		e = manager.GetEntry(*e.ParentID)
	}
	return nil
}

// --- Provider registration & cached dynamic model discovery ---

type catalogProvider struct {
	settings  *config.SettingsManager
	cachePath string
	env       []string

	mu     sync.Mutex
	models []ai.Model
}

func newCatalogProvider(settings *config.SettingsManager, agentDir string, env []string) *catalogProvider {
	p := &catalogProvider{
		settings:  settings,
		cachePath: modelsCachePath(agentDir),
		env:       env,
	}
	if cached := loadCachedModels(p.cachePath); len(cached) > 0 {
		p.models = cached
	} else {
		p.models = DefaultModels()
	}
	return p
}

type antigravityLocalAuth struct {
	env []string
}

func (a antigravityLocalAuth) Name() string { return "Antigravity CLI (agy)" }

// Resolve confirms the official unmodified `agy` binary is present on this machine.
// Authentication itself is 100% delegated to `agy acp`; Orb never reads or stores Google tokens.
func (a antigravityLocalAuth) Resolve(_ context.Context, _ aiauth.AuthContext, _ *aiauth.Credential) (*aiauth.AuthResult, error) {
	if _, err := findAgyBinary(a.env); err != nil {
		return nil, nil
	}
	sentinel := "antigravity-acp-local"
	return &aiauth.AuthResult{
		Auth:   aiauth.ModelAuth{APIKey: &sentinel},
		Source: "antigravity-cli",
	}, nil
}

func (p *catalogProvider) registration() extensions.Provider {
	unavailable := func(context.Context, *ai.Model, ai.Context, *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
		return nil, errors.New("antigravity runs through the official `agy acp` session executor; ensure `orb plugins enable antigravity` is active on a native machine")
	}
	return extensions.Provider{
		ID:            Name,
		Name:          "Google Antigravity (agy)",
		Auth:          aiauth.ProviderAuth{APIKey: antigravityLocalAuth{env: p.env}},
		GetModels:     p.catalog,
		RefreshModels: p.refresh,
		Stream:        engine.StreamFn(unavailable),
		StreamSimple:  engine.StreamFn(unavailable),
	}
}

func (p *catalogProvider) catalog() ([]ai.Model, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.models) == 0 {
		return DefaultModels(), nil
	}
	return append([]ai.Model(nil), p.models...), nil
}

// refresh queries the live unmodified `agy acp` binary for the user's exact available models
// and caches the result locally so subsequent startups stay instant.
func (p *catalogProvider) refresh(rctx extensions.RefreshModelsContext) error {
	parent := rctx.Signal
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	proc, err := spawnAgyACP(ctx, "", p.env, true)
	if err != nil {
		return nil // non-fatal when agy is not installed on this machine
	}
	defer func() {
		if proc.close != nil {
			_ = proc.close()
		}
	}()
	rpc := newRPCClient(ctx, proc.stdout, proc.stdin, nil, nil)
	if err := rpc.Call(ctx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{},
		"clientInfo":         map[string]any{"name": "orb", "version": "1.0.0"},
	}, nil); err != nil {
		return nil
	}
	var newRes struct {
		SessionID     string            `json:"sessionId"`
		ConfigOptions []acpConfigOption `json:"configOptions"`
		Models        struct {
			AvailableModels []acpAvailableModel `json:"availableModels"`
		} `json:"models"`
	}
	if err := rpc.Call(ctx, "session/new", map[string]any{
		"cwd":        ".",
		"mcpServers": []any{},
	}, &newRes); err != nil {
		return nil
	}
	if newRes.SessionID != "" {
		_ = rpc.Call(ctx, "session/close", map[string]any{"sessionId": newRes.SessionID}, nil)
	}
	models := parseACPModels(newRes.ConfigOptions, newRes.Models.AvailableModels)
	if len(models) > 0 {
		p.mu.Lock()
		p.models = models
		p.mu.Unlock()
		saveCachedModels(p.cachePath, models)
	}
	return nil
}

func modelsCachePath(agentDir string) string {
	if agentDir == "" {
		return ""
	}
	return filepath.Join(agentDir, "antigravity-models.json")
}

func loadCachedModels(path string) []ai.Model {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var models []ai.Model
	if json.Unmarshal(b, &models) != nil || len(models) == 0 {
		return nil
	}
	return models
}

func saveCachedModels(path string, models []ai.Model) {
	if path == "" || len(models) == 0 {
		return
	}
	b, err := json.MarshalIndent(models, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, b, 0o600)
}

// inertTool renders Antigravity native tool calls in transcripts without ever
// executing inside Orb's own loop.
type inertTool struct {
	name string
}

func (t inertTool) Spec() engine.AgentToolSpec {
	return engine.AgentToolSpec{
		Name:        t.name,
		Label:       t.name,
		Description: "Executed inside Google Antigravity CLI",
	}
}

func (t inertTool) Execute(context.Context, string, any, engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
	return engine.AgentToolResult{}, fmt.Errorf("tool %q is only executed by Antigravity", t.name)
}
