package worker

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/oauth"
	aimodels "github.com/OrdalieTech/orb/ai/models"
	"github.com/OrdalieTech/orb/ai/providers"
	"github.com/OrdalieTech/orb/engine"
)

// ToolsFunc supplies extra tools for each session the object starts, decided
// from the object's settings (a capability's plugin switch, for example).
type ToolsFunc func(*config.SettingsManager) []extensions.ToolDefinition

// EnableControl admits non-owning controllers (a Mitosis attachment) to the
// object's sessions; every replacement is then bracketed as a transition.
func (instance *Instance) EnableControl() (*agent.SessionControl, error) {
	instance.mu.Lock()
	control := instance.control
	instance.mu.Unlock()
	if control != nil {
		return control, nil
	}
	control, err := agent.NewSessionControl(instance.Session)
	if err != nil {
		return nil, err
	}
	instance.mu.Lock()
	defer instance.mu.Unlock()
	if instance.control == nil {
		instance.control = control
	}
	return instance.control, nil
}

// ObserveSessions calls observe with the current session and after every
// replacement, until the returned function is called.
func (instance *Instance) ObserveSessions(observe func(*agent.AgentSession)) func() {
	instance.mu.Lock()
	instance.nextObserver++
	id := instance.nextObserver
	if instance.observers == nil {
		instance.observers = map[uint64]func(*agent.AgentSession){}
	}
	instance.observers[id] = observe
	current := instance.session
	instance.mu.Unlock()
	if current != nil {
		observe(current)
	}
	return func() {
		instance.mu.Lock()
		delete(instance.observers, id)
		instance.mu.Unlock()
	}
}

func (instance *Instance) beginTransition(ctx context.Context) (func(), error) {
	instance.mu.Lock()
	control := instance.control
	instance.mu.Unlock()
	if control == nil {
		return func() {}, nil
	}
	return control.BeginTransition(ctx)
}

func (instance *Instance) notify(session *agent.AgentSession) {
	instance.mu.Lock()
	observers := make([]func(*agent.AgentSession), 0, len(instance.observers))
	for _, observe := range instance.observers {
		observers = append(observers, observe)
	}
	instance.mu.Unlock()
	for _, observe := range observers {
		observe(session)
	}
}

// Settings reads the object's settings.json through the Store port, as the
// session itself does; what it writes there applies to sessions started after.
func (instance *Instance) Settings() (*config.SettingsManager, error) {
	return config.NewSettingsManager(Workspace, config.WithAgentDir(AgentDir),
		config.WithGlobalDocument(instance.Host.Document("settings.json")), config.WithProjectTrusted(false))
}

// Model is one a session can run on, as the view lists it (mitosis/view.Model, which the Worker
// does not link).
type Model struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Score float64 `json:"score,omitempty"`
	Older bool    `json:"older,omitempty"`
}

// DefaultModels is what a new session of this object can start on: its
// available models, the persisted default and that default's reasoning levels.
type DefaultModels struct {
	Models   []Model  `json:"models"`
	Default  string   `json:"default"`
	Thinking string   `json:"thinking,omitempty"`
	Levels   []string `json:"levels,omitempty"`
}

// DefaultModels lists the models a new session can use and the persisted default,
// matching `orb models --json` on native hosts.
func (instance *Instance) DefaultModels() (DefaultModels, error) {
	settings, err := instance.Settings()
	if err != nil {
		return DefaultModels{}, err
	}
	out := DefaultModels{Models: []Model{}}
	if instance.registry == nil {
		return out, nil
	}
	for _, m := range instance.registry.Shelve(instance.registry.Available(nil)) {
		out.Models = append(out.Models, Model{ID: string(m.Provider) + "/" + m.ID, Name: cmp.Or(m.Name, m.ID), Score: m.Score, Older: m.Older})
	}
	if def := agent.DefaultModel(instance.registry, settings); def != nil {
		out.Default = string(def.Provider) + "/" + def.ID
		for _, l := range ai.SupportedThinkingLevels(def) {
			out.Levels = append(out.Levels, string(l))
		}
		level := cmp.Or(settings.GetModelThinkingLevel(string(def.Provider), def.ID), settings.GetDefaultThinkingLevel(), ai.ModelThinkingMedium)
		out.Thinking = string(ai.ClampThinkingLevel(def, level))
	}
	return out, nil
}

// SetDefaultModel persists the default model (and optional thinking level) in
// settings.json so new sessions start on it, matching `orb models use`.
func (instance *Instance) SetDefaultModel(ctx context.Context, provider, id, level string) error {
	settings, err := instance.Settings()
	if err != nil {
		return err
	}
	if instance.registry == nil {
		return errors.New("model registry unavailable")
	}
	// Refresh stored credentials (e.g. accounts synced via Mitosis) before checking auth.
	_ = instance.registry.Available(nil)
	m, ok := instance.registry.Find(provider, id)
	if !ok || !instance.registry.HasConfiguredAuth(provider, nil) {
		return errors.New("no signed-in model " + provider + "/" + id)
	}
	var thinking ai.ModelThinkingLevel
	if level != "" {
		thinking = ai.ModelThinkingLevel(level)
		if !slices.Contains(ai.SupportedThinkingLevels(&m), thinking) {
			return errors.New(provider + "/" + id + " has no reasoning level " + level)
		}
	}
	settings.SetDefaultModelAndProvider(provider, id)
	switch {
	case thinking == "":
	case settings.GetModelThinkingLevel(provider, id) != "":
		settings.SetModelThinkingLevel(provider, id, thinking)
	default:
		settings.SetDefaultThinkingLevel(thinking)
	}
	if errs := settings.DrainErrors(); len(errs) > 0 {
		return errs[0].Err
	}
	if session := instance.Session(); session != nil {
		var ptr *ai.ModelThinkingLevel
		if thinking != "" {
			ptr = &thinking
		}
		_ = session.SetModelAndThinking(ctx, m, ptr)
	}
	return nil
}

// LocalProvider describes a provider that can accept a direct API key in a browser or Worker runtime.
type LocalProvider struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Models int    `json:"models"`
	Ready  bool   `json:"ready"`
}

// LocalProviders lists built-in single-key providers along with model counts and auth status.
func (instance *Instance) LocalProviders() []LocalProvider {
	counts := map[string]int{}
	if instance != nil && instance.registry != nil {
		for _, m := range instance.registry.Models() {
			counts[string(m.Provider)]++
		}
	}
	out := make([]LocalProvider, 0, 24)
	for _, p := range providers.List() {
		if p.Methods.APIKey == nil {
			continue
		}
		if _, ok := p.Methods.APIKey.(aiauth.EnvAPIKeyAuth); !ok && p.ID != "anthropic" {
			continue
		}
		if p.ID == "azure" {
			continue
		}
		id := string(p.ID)
		ready := instance != nil && instance.registry != nil && instance.registry.HasConfiguredAuth(id, nil)
		out = append(out, LocalProvider{ID: id, Name: p.Name, Models: counts[id], Ready: ready})
	}
	return out
}

// SyncAuth reloads stored credentials into the registry and updates an unset or unauthenticated
// session model without blocking on a network catalog refresh.
func (instance *Instance) SyncAuth(ctx context.Context) error {
	if instance == nil || instance.registry == nil {
		return nil
	}
	if err := instance.registry.RefreshAuth(); err != nil {
		return err
	}
	if session := instance.Session(); session != nil {
		session.RefreshCurrentModelFromRegistry(instance.registry)
		cur := session.Agent().Model()
		if cur == nil || agent.IsUnknownModel(cur) || !instance.registry.HasConfiguredAuth(string(cur.Provider), nil) {
			if settings, err := instance.Settings(); err == nil {
				if def := agent.DefaultModel(instance.registry, settings); def != nil {
					_ = session.SetModelAndThinking(ctx, *def, nil)
				}
			}
		}
	}
	return nil
}

// SetAPIKey stores a provider API key in this object's account store and activates its models immediately.
func (instance *Instance) SetAPIKey(ctx context.Context, provider, key string) (DefaultModels, error) {
	provider, key = strings.TrimSpace(provider), strings.TrimSpace(key)
	if provider == "" || key == "" {
		return DefaultModels{}, errors.New("provider and API key are required")
	}
	def, ok := providers.Get(ai.ProviderID(provider))
	if !ok || def.Methods.APIKey == nil {
		return DefaultModels{}, errors.New("unsupported provider " + provider)
	}
	if instance == nil || instance.accounts == nil {
		return DefaultModels{}, errors.New("account store unavailable")
	}
	if _, err := instance.accounts.Login(ctx, provider, aiauth.APIKeyCredential(key)); err != nil {
		return DefaultModels{}, err
	}
	if err := instance.SyncAuth(ctx); err != nil {
		return DefaultModels{}, err
	}
	return instance.DefaultModels()
}

// RemoveAccount removes a stored credential from this object's account store and refreshes available models.
func (instance *Instance) RemoveAccount(ctx context.Context, provider, id string) (DefaultModels, error) {
	provider, id = strings.TrimSpace(provider), strings.TrimSpace(id)
	if provider == "" || id == "" {
		return DefaultModels{}, errors.New("provider and account id are required")
	}
	if instance == nil || instance.accounts == nil {
		return DefaultModels{}, errors.New("account store unavailable")
	}
	if err := instance.accounts.Remove(ctx, provider, id); err != nil {
		return DefaultModels{}, err
	}
	if err := instance.SyncAuth(ctx); err != nil {
		return DefaultModels{}, err
	}
	return instance.DefaultModels()
}

// HasModelStore reports whether models-store.json has already been populated in this object's Store.
func (instance *Instance) HasModelStore(ctx context.Context) bool {
	if instance == nil || instance.Host == nil {
		return false
	}
	raw, err := instance.Host.Document("models-store.json").Read(ctx)
	return err == nil && len(raw) > 2
}

// RefreshModels updates models-store.json from models.dev and (when signed into openai-codex)
// ChatGPT's live Codex model list, reloads the registry, and upgrades an unknown/missing session
// model if one is now available. Uses http.DefaultClient (which browser tabs relay via Mitosis).
func (instance *Instance) RefreshModels(ctx context.Context, force bool) error {
	return instance.refreshModels(ctx, force, "", "")
}

func (instance *Instance) refreshModels(ctx context.Context, force bool, modelsURL, codexURL string) error {
	if instance == nil || instance.Host == nil || instance.registry == nil {
		return nil
	}
	timeoutCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	opts := aimodels.RefreshOptions{
		StoreDocument: instance.Host.Document("models-store.json"),
		Client:        http.DefaultClient,
		UserAgent:     aimodels.OrbUserAgent("worker"),
		Force:         force,
		URL:           modelsURL,
	}
	_, refreshErr := aimodels.Refresh(timeoutCtx, opts)
	// Reload credentials first so a freshly synced openai-codex OAuth token is visible to RefreshCodex.
	_ = instance.registry.RefreshAuth()
	if refreshErr == nil {
		instance.mu.Lock()
		instance.modelsFetchedAt = time.Now().UnixMilli()
		instance.mu.Unlock()
	}
	if token := instance.resolveCodexToken(timeoutCtx); token != "" {
		now := time.Now().UnixMilli()
		instance.mu.Lock()
		skipCodex := !force && instance.codexToken == token && now-instance.codexRefreshedAt < int64(15*time.Minute/time.Millisecond)
		instance.mu.Unlock()
		if !skipCodex {
			codexOpts := opts
			codexOpts.URL = codexURL
			if codexErr := aimodels.RefreshCodex(timeoutCtx, codexOpts, token, oauth.OpenAICodexAccountID(token)); codexErr == nil {
				instance.mu.Lock()
				instance.codexToken = token
				instance.codexRefreshedAt = now
				instance.mu.Unlock()
			}
		}
	}
	if err := instance.registry.Reload(); err != nil {
		return err
	}
	if session := instance.Session(); session != nil {
		session.RefreshCurrentModelFromRegistry(instance.registry)
		cur := session.Agent().Model()
		if cur == nil || agent.IsUnknownModel(cur) {
			if settings, err := instance.Settings(); err == nil {
				if def := agent.DefaultModel(instance.registry, settings); def != nil {
					_ = session.SetModelAndThinking(timeoutCtx, *def, nil)
				}
			}
		}
	}
	return refreshErr
}

// ModelsFresh reports whether this runtime has successfully fetched live models within the last 15 minutes.
func (instance *Instance) ModelsFresh() bool {
	if instance == nil {
		return false
	}
	instance.mu.Lock()
	at := instance.modelsFetchedAt
	instance.mu.Unlock()
	return at > 0 && time.Now().UnixMilli()-at < int64(15*time.Minute/time.Millisecond)
}

// resolveCodexToken finds a healthy openai-codex access token across all synced accounts
// (active account first, failing over to other stored accounts if one fails OAuth refresh).
func (instance *Instance) resolveCodexToken(ctx context.Context) string {
	if instance == nil || instance.registry == nil {
		return ""
	}
	if auth, err := instance.registry.ResolveProviderAuth(ctx, "openai-codex", nil); err == nil && auth != nil && auth.Auth.APIKey != nil && *auth.Auth.APIKey != "" {
		return *auth.Auth.APIKey
	}
	if instance.accounts == nil {
		return ""
	}
	all, err := instance.accounts.Accounts(ctx)
	if err != nil {
		return ""
	}
	for _, a := range all {
		if a.Provider != "openai-codex" {
			continue
		}
		res, rErr := instance.registry.DefaultRequestAuthResolver(instance.accounts.View("openai-codex", a.ID))(ctx, "openai-codex")
		if rErr == nil && res != nil && res.APIKey != nil && *res.APIKey != "" {
			return *res.APIKey
		}
	}
	return ""
}

// withAccountFailover wraps request auth so a browser/Worker runtime with multiple synced accounts
// (e.g. an expired default openai-codex token alongside a valid named Pro account) automatically
// fails over to the first healthy account and selects it.
func (instance *Instance) withAccountFailover(base engine.GetRequestAuthFunc) engine.GetRequestAuthFunc {
	if base == nil || instance.accounts == nil || instance.registry == nil {
		return base
	}
	return func(ctx context.Context, provider ai.ProviderID) (*engine.RequestAuth, error) {
		res, err := base(ctx, provider)
		if err == nil && res != nil {
			return res, nil
		}
		all, listErr := instance.accounts.Accounts(ctx)
		if listErr != nil {
			return res, err
		}
		for _, a := range all {
			if a.Provider != string(provider) || a.Active {
				continue
			}
			candResolve, _ := agent.RequestAuthResolvers(instance.registry, instance.accounts.View(string(provider), a.ID))
			if candRes, candErr := candResolve(ctx, provider); candErr == nil && candRes != nil {
				_ = instance.accounts.Select(ctx, string(provider), a.ID)
				return candRes, nil
			}
		}
		return res, err
	}
}
