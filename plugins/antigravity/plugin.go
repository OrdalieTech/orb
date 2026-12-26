package antigravity

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	work "github.com/OrdalieTech/orb/plugins/activity"
	"github.com/OrdalieTech/orb/plugins/permissions"
)

// Management registers Antigravity among Orb's providers: its models, the user's own agy sign-in and
// the accounts added beside it.
func Management(settings *config.SettingsManager, agentDir string, env []string) extensions.Factory {
	env = slices.Clone(env)
	return func(api extensions.API) error {
		if settings != nil {
			api.RegisterProvider(newProvider(agentDir, env).registration())
		}
		// A new Gemini conversation opens at the level last chosen for its model, not at the global
		// default, which belongs to Orb's own providers.
		api.On(extensions.EventThinkingLevelSelect, func(_ context.Context, event extensions.Event, session extensions.Context) (any, error) {
			selected, _ := event.(extensions.ThinkingLevelSelectEvent)
			if model := session.Model(); gemini(model) && selected.Level != "" && settings != nil {
				settings.SetModelThinkingLevel(Name, model.ID, selected.Level)
			}
			return nil, nil
		})
		api.RegisterMessageRenderer(noticeType, work.Notice)
		return nil
	}
}

type provider struct {
	agentDir string
	env      []string

	mu         sync.Mutex
	models     []ai.Model
	refreshing bool
}

func newProvider(agentDir string, env []string) *provider {
	return &provider{agentDir: agentDir, env: env, models: loadCatalog(agentDir)}
}

func (p *provider) registration() extensions.Provider {
	go func() { _, _ = signedIn(context.Background(), p.env, "", false) }() // ready before anyone lists models
	return extensions.Provider{
		ID: Name, Name: "Google Antigravity",
		Auth:          aiauth.ProviderAuth{OAuth: googleLogin{p}, APIKey: ownLogin{p}},
		GetModels:     p.catalog,
		RefreshModels: p.refresh,
		Stream:        engine.StreamFn(p.stream), StreamSimple: engine.StreamFn(p.stream),
	}
}

func (p *provider) catalog() ([]ai.Model, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.models), nil
}

// refresh rereads the account's models. agy takes seconds, so only a forced refresh waits for them.
func (p *provider) refresh(refresh extensions.RefreshModelsContext) error {
	home := accountHome(refresh.Credential)
	discover := func(ctx context.Context) error {
		models, err := listModels(ctx, p.env, home)
		if err != nil {
			return err
		}
		p.mu.Lock()
		p.models = models
		p.mu.Unlock()
		saveCatalog(p.agentDir, models)
		return nil
	}
	if refresh.Force {
		ctx := refresh.Signal
		if ctx == nil {
			ctx = context.Background()
		}
		return discover(ctx)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.refreshing {
		p.refreshing = true
		go func() {
			_ = discover(context.Background())
			p.mu.Lock()
			p.refreshing = false
			p.mu.Unlock()
		}()
	}
	return nil
}

// Configure lets agy run the turns of Gemini models in the runtime every other model shares: its loop
// takes those turns, Orb's own the rest, and one conversation moves between them. settings are the
// host's, which a child agent does not have. The function it returns must run before the runtime is
// exposed.
func Configure(cfg *agent.SessionRuntimeConfig, settings *config.SettingsManager, env []string) (bind func(*agent.SessionRuntime), err error) {
	if settings == nil || !settings.GetPlugins()[Name] {
		return func(*agent.SessionRuntime) {}, nil
	}
	var runtime *agent.SessionRuntime
	contained, blocked := permissions.Contained(settings)
	if blocked == nil && contained {
		blocked = errors.New("Antigravity cannot enforce Orb's filesystem sandbox: choose another model, or set the sandbox to danger-full-access") //nolint:staticcheck // Product text.
	}
	// As Orb's own approvals: a print or JSON run asks no one unless its turn brings an input handler.
	askable := cfg.ExtensionMode == extensions.ModeTUI || cfg.ExtensionMode == extensions.ModeRPC
	driver, err := New(Options{
		Manager: cfg.SessionManager,
		Env:     env,
		Context: orbContext(cfg.SystemPromptOptions),
		Blocked: blocked,
		Account: func(ctx context.Context) (string, error) {
			if cfg.GetRequestAuth == nil {
				return "", nil
			}
			auth, err := cfg.GetRequestAuth(ctx, Name)
			if err != nil || auth == nil {
				return "", err
			}
			return selectedHome(auth.Headers), nil
		},
		Ask: func(ctx context.Context, title string, choices []string) (string, error) {
			if !askable && extensions.InputHandlerFromContext(ctx) == nil {
				return "", errNoUI
			}
			return runtime.RequestInput(ctx, title, choices)
		},
		Name: func(title string) { _ = runtime.SetSessionName(title) },
		Activity: work.Publisher(func() extensions.EventBus {
			if runtime != nil {
				if runner := runtime.ExtensionRunner(); runner != nil {
					return runner.Events()
				}
			}
			return nil
		}, cfg.SessionManager.GetSessionID(), "Gemini"),
	})
	if err != nil {
		return nil, err
	}
	cfg.Agent.SetSessionLoop(gemini, driver.Loop)
	previous := cfg.ContextUsage
	cfg.ContextUsage = func() *harness.ContextUsage {
		if gemini(cfg.Agent.Model()) {
			if live := driver.context.Load(); live != nil {
				return live.usage()
			}
			if recorded := contextUsage(cfg.SessionManager); recorded != nil {
				return recorded
			}
		} else if previous != nil {
			return previous()
		}
		if runtime == nil {
			return nil
		}
		return runtime.EstimateContextUsage()
	}
	// agy's own tools render in the transcript; they stay inactive, so only agy calls them.
	for _, name := range nativeTools {
		cfg.BaseTools = append(cfg.BaseTools, nativeTool{name})
	}
	return func(s *agent.SessionRuntime) {
		runtime = s
		events, _ := s.SubscribeChan(1)
		go func() {
			for range events {
			}
			driver.Close()
		}()
		s.Subscribe(func(event any) {
			// After agy compacted the conversation, the next model starts from its summary.
			if _, settled := event.(agent.AgentSettledEvent); settled && driver.compacted.Swap(false) {
				s.RefreshContext()
			}
		})
	}, nil
}

var errNoUI = errors.New("no one is there to answer")

// orbContext is what Orb would add to its own system prompt and agy does not know: --system-prompt and
// APPEND_SYSTEM. agy finds AGENTS.md, GEMINI.md and the skills itself.
func orbContext(options *agent.SystemPromptOptions) string {
	if options == nil {
		return ""
	}
	var parts []string
	for _, prompt := range []*string{options.CustomPrompt, options.AppendSystemPrompt} {
		if prompt != nil && strings.TrimSpace(*prompt) != "" {
			parts = append(parts, strings.TrimSpace(*prompt))
		}
	}
	return strings.Join(parts, "\n\n")
}
