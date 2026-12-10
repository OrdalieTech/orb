package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/rpc"
	sessionstore "github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	aiauth "github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/accounts"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/host"
	"github.com/OrdalieTech/orb/platforms/memory"
)

// The object's path namespace: tools work in Workspace; settings, model
// catalogs and session journals live under AgentDir, as ~/.orb/agent does.
const (
	AgentDir  = "/agent"
	Workspace = "/workspace"
	// DefaultMaxBytes bounds the persisted tree, which the object holds in
	// memory, well inside a 128 MB isolate.
	DefaultMaxBytes = 32 << 20
)

// Storage namespaces within the object's key-value storage.
const (
	filesNamespace     = "fs/"
	documentsNamespace = "doc/"
	// currentSession records the journal a restarted object resumes.
	currentSession = "/worker/session"
)

type Options struct {
	KV KV
	// Env resolves provider credentials (Worker secrets) and ORB_* vars.
	Env Env
	// Settings and Models serve settings.json and models.json until the
	// object stores its own (Worker vars ORB_SETTINGS and ORB_MODELS).
	Settings, Models []byte
	// MaxBytes and MaxFiles bound the persisted tree; zero MaxBytes is
	// DefaultMaxBytes.
	MaxBytes int64
	MaxFiles int
	// Model pins the model instead of restoring it from the session or
	// settings; StreamFn replaces the default provider dispatcher.
	Model    *ai.Model
	StreamFn engine.StreamFn
	// Tools adds tools to every session the object starts.
	Tools ToolsFunc
	// Extensions picks the extensions every session the object starts loads, by name, from its
	// settings, over its Store; the assembly supplies them, so the host links no capability.
	Extensions func(*config.SettingsManager, host.Store) map[string]extensions.Factory
}

// Instance is one Durable Object's Orb: a Host over the object's storage and
// the session it resumes. It is the RPC session host: new_session and
// switch_session replace the session; fork and clone are not offered.
type Instance struct {
	Host  *host.Host
	Files *FileSystem

	documents *FileSystem
	repo      *harness.JSONLSessionRepo
	// registry is built by the first session and shared by the next ones:
	// rebuilding it merged and cloned the whole model catalog every time.
	registry *config.ModelRegistry
	model    *ai.Model
	streamFn engine.StreamFn
	tools    ToolsFunc
	extend   func(*config.SettingsManager, host.Store) map[string]extensions.Factory

	mu               sync.Mutex
	session          *agent.AgentSession
	accounts         *accounts.Store
	rebind           func(*agent.SessionRuntime) error
	control          *agent.SessionControl
	observers        map[uint64]func(*agent.AgentSession)
	nextObserver     uint64
	modelsFetchedAt  int64
	codexRefreshedAt int64
	codexToken       string
}

// Open restores the object's files and documents and resumes its current
// session, or its newest, or starts one.
func Open(ctx context.Context, options Options) (*Instance, error) {
	if options.KV == nil {
		return nil, errors.New("worker: a KV storage port is required")
	}
	if options.MaxBytes == 0 {
		options.MaxBytes = DefaultMaxBytes
	}
	files, err := OpenFileSystem(ctx, options.KV, filesNamespace, memory.Options{MaxBytes: options.MaxBytes, MaxFiles: options.MaxFiles})
	if err != nil {
		return nil, err
	}
	documents, err := OpenFileSystem(ctx, options.KV, documentsNamespace, memory.Options{})
	if err != nil {
		return nil, err
	}
	if err := files.CreateDir(ctx, Workspace, true); err != nil {
		return nil, err
	}
	defaults := map[string][]byte{}
	if options.Settings != nil {
		defaults[path.Join(AgentDir, "settings.json")] = options.Settings
	}
	if options.Models != nil {
		defaults[path.Join(AgentDir, "models.json")] = options.Models
	}
	instance := &Instance{
		Files: files, documents: documents, model: options.Model, streamFn: options.StreamFn, tools: options.Tools, extend: options.Extensions,
		repo: harness.NewJSONLSessionRepo(files, path.Join(AgentDir, "sessions")),
	}
	instance.Host = &host.Host{AgentDir: AgentDir, FS: files, Store: NewStore(documents, defaults), Env: options.Env, Sessions: instance.repo}
	authDoc := aiauth.NewDocumentStore(instance.Host.Store.Document(path.Join(AgentDir, "auth.json"))).
		WithRemoved(instance.Host.Store.Document(path.Join(AgentDir, "auth-removed.json")))
	instance.accounts = accounts.NewStoreWithDocument(
		instance.Host.Store.Document(path.Join(AgentDir, "accounts.json")),
		authDoc,
	)
	session, err := instance.resume(ctx)
	if err != nil {
		return nil, err
	}
	if instance.session, err = instance.start(ctx, session); err != nil {
		return nil, err
	}
	return instance, nil
}

func (instance *Instance) resume(ctx context.Context) (*harness.Session, error) {
	current, err := instance.documents.ReadTextFile(ctx, currentSession)
	if err == nil && current != "" {
		session, err := instance.repo.OpenPath(ctx, current)
		if err == nil {
			return session, nil
		}
		var missing *harness.SessionError
		if !errors.As(err, &missing) || missing.Code != harness.SessionErrorNotFound {
			return nil, err
		}
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	sessions, err := instance.repo.List(ctx, harness.SessionListOptions{CWD: Workspace})
	if err != nil {
		return nil, err
	}
	if len(sessions) > 0 {
		return instance.repo.Open(ctx, sessions[0])
	}
	return instance.repo.Create(ctx, harness.SessionCreateOptions{CWD: Workspace})
}

// start builds the agent session over a journal and records it as current.
// Resources stay empty: context files, skills and prompts are not yet
// served through the FS port.
func (instance *Instance) start(ctx context.Context, journal *harness.Session) (*agent.AgentSession, error) {
	manager, err := sessionstore.FromHarnessStorage(journal.Storage(), sessionstore.WithHarnessRepo(instance.repo), sessionstore.WithCwdOverride(Workspace))
	if err != nil {
		return nil, err
	}
	if instance.registry == nil {
		var regOpts []config.ModelRegistryOption
		if instance.Host.Env != nil {
			regOpts = append(regOpts, config.WithEnvironment(instance.Host.Env))
		}
		if reg, rErr := config.NewModelRegistryWithDocuments(AgentDir, instance.accounts, instance.Host.Document("models.json"), instance.Host.Document("models-store.json"), false, regOpts...); rErr == nil {
			instance.registry = reg
		}
	}
	options := agent.AgentSessionOptions{
		CWD: Workspace, Host: instance.Host, SessionManager: manager, Model: instance.model, StreamFn: instance.streamFn,
		Resources: &agent.Resources{}, DeferExtensionStart: true, ModelRegistry: instance.registry,
	}
	if instance.streamFn == nil && instance.registry != nil && instance.accounts != nil {
		baseReqAuth, _ := agent.RequestAuthResolvers(instance.registry, instance.accounts)
		wrappedReqAuth := instance.withAccountFailover(baseReqAuth)
		options.GetRequestAuth = wrappedReqAuth
		options.GetAPIKey = func(ctx context.Context, provider ai.ProviderID) (*string, error) {
			resolved, err := wrappedReqAuth(ctx, provider)
			if err != nil || resolved == nil {
				return nil, err
			}
			return resolved.APIKey, nil
		}
	}
	settings, err := instance.Settings()
	if err != nil {
		return nil, err
	}
	if instance.tools != nil {
		options.Settings, options.CustomTools = settings, instance.tools(settings)
	}
	if instance.extend != nil {
		if chosen := instance.extend(settings, instance.Host.Store); len(chosen) > 0 {
			options.ExtensionRegistry = extensions.NewRegistry(Workspace)
			for _, name := range slices.Sorted(maps.Keys(chosen)) {
				if err := options.ExtensionRegistry.Register(name, chosen[name]); err != nil {
					return nil, err
				}
			}
		}
	}
	// Browsers forbid raw HTTP Upgrade: websocket on fetch(), and Mitosis HTTP relay streams
	// request/response SSE rather than hijacked sockets. Default to SSE when no transport is set,
	// and fail over transparently across synced accounts if a provider rejects a stale token (401).
	if instance.streamFn == nil && instance.registry != nil {
		baseStream := instance.registry.StreamSimple
		sseStream := func(ctx context.Context, model *ai.Model, llmCtx ai.Context, opts *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
			if opts == nil {
				opts = &ai.SimpleStreamOptions{}
			} else {
				cp := *opts
				opts = &cp
			}
			if opts.Transport == nil || *opts.Transport == "" || *opts.Transport == ai.TransportAuto {
				sse := ai.TransportSSE
				opts.Transport = &sse
			}
			return baseStream(ctx, model, llmCtx, opts)
		}
		options.StreamFn = agent.WrapStreamAuthFailover(sseStream, instance.registry, instance.accounts, func(provider, accountID string) {
			_ = instance.accounts.Select(context.Background(), provider, accountID)
		})
	}
	result, err := agent.NewAgentSession(options)
	if err != nil {
		return nil, err
	}
	instance.registry = result.Services.ModelRegistry
	if err := instance.documents.WriteFile(ctx, currentSession, []byte(manager.GetSessionFile())); err != nil {
		result.Session.Dispose()
		return nil, err
	}
	return result.Session, nil
}

// SetRebindSession installs what binds each replacement session to the RPC server (agent/rpc
// installs its extension UI and event stream). A replacement a Mitosis controller asks for never
// passes through the server's own new_session or switch_session, so the instance runs it itself.
func (instance *Instance) SetRebindSession(rebind func(*agent.SessionRuntime) error) {
	instance.mu.Lock()
	instance.rebind = rebind
	instance.mu.Unlock()
}

// replaceContext swaps the session inside a control transition, so an attached
// controller sees a new revision, tells session observers, and starts the new session's
// extensions before a controller can prompt it.
func (instance *Instance) replaceContext(ctx context.Context, journal *harness.Session, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	finish, err := instance.beginTransition(ctx)
	if err != nil {
		return false, err
	}
	defer finish()
	next, err := instance.start(ctx, journal)
	if err != nil {
		return false, err
	}
	instance.mu.Lock()
	previous := instance.session
	instance.session = next
	rebind := instance.rebind
	instance.mu.Unlock()
	instance.notify(next)
	if previous != nil {
		previous.Dispose()
	}
	if rebind != nil {
		if err := rebind(next); err != nil {
			return false, err
		}
	}
	return false, next.BindExtensions(ctx)
}

func (instance *Instance) Session() *agent.SessionRuntime {
	instance.mu.Lock()
	defer instance.mu.Unlock()
	return instance.session
}

func (instance *Instance) NewSession(parentSession string) (bool, error) {
	return instance.NewSessionContext(context.Background(), parentSession)
}

// NewSessionContext is NewSession under ctx's control target.
func (instance *Instance) NewSessionContext(ctx context.Context, parentSession string) (bool, error) {
	options := harness.SessionCreateOptions{CWD: Workspace}
	if parentSession != "" {
		options.ParentSessionPath = &parentSession
	}
	journal, err := instance.repo.Create(ctx, options)
	return instance.replaceContext(ctx, journal, err)
}

func (instance *Instance) SwitchSession(sessionPath string) (bool, error) {
	return instance.SwitchSessionContext(context.Background(), sessionPath)
}

// SwitchSessionContext is SwitchSession under ctx's control target.
func (instance *Instance) SwitchSessionContext(ctx context.Context, sessionPath string) (bool, error) {
	if !strings.HasPrefix(path.Clean(sessionPath), path.Join(AgentDir, "sessions")+"/") {
		return false, fmt.Errorf("worker: sessions live under %s/sessions", AgentDir)
	}
	journal, err := instance.repo.OpenPath(ctx, sessionPath)
	return instance.replaceContext(ctx, journal, err)
}

func (instance *Instance) Fork(string, bool) (string, bool, error) {
	return "", false, errors.New("worker: fork and clone are not supported by the Worker host")
}

func (instance *Instance) Dispose() {
	instance.mu.Lock()
	session := instance.session
	instance.session = nil
	instance.mu.Unlock()
	if session != nil {
		session.Dispose()
	}
}

// Serve speaks kernel RPC frames (agent/rpc) until input ends or ctx is done,
// then disposes the session.
func (instance *Instance) Serve(ctx context.Context, input io.Reader, output, diagnostics io.Writer) int {
	return rpc.Serve(ctx, instance, rpc.Options{
		Input: input, Output: output, Diagnostics: diagnostics,
		Commands: func() []rpc.SlashCommand { return rpc.SlashCommands(instance.Session()) },
	})
}
