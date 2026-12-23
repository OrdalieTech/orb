package claudesessions

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/internal/filelock"
	"github.com/OrdalieTech/orb/internal/proctree"
	"github.com/OrdalieTech/orb/internal/semver"
	"github.com/OrdalieTech/orb/internal/toolenv"
	work "github.com/OrdalieTech/orb/plugins/activity"
	"github.com/OrdalieTech/orb/plugins/permissions"
	"github.com/OrdalieTech/orb/plugins/questions"
	"github.com/OrdalieTech/orb/plugins/usage"
)

// Model selects this capability only for an explicit or restored Claude session.
func Model(provider, model *string, settings *config.SettingsManager) *ai.Model {
	if provider == nil || *provider != Name || !settings.GetPlugins()[Name] {
		return nil
	}
	id, _ := settings.GetPluginSettings(Name)["model"].(string)
	if model != nil {
		id = *model
	}
	if id == "" {
		id = "default"
	}
	// The catalog's entry, under an alias or the model it resolves to, carries the
	// reasoning levels a session offers from its first turn.
	if model := selectedModel(cachedCatalog(settings), id); model.Compat != nil {
		return model
	}
	return &ai.Model{ID: id, Name: modelTitle(modelInfo{Value: id, Display: id}), API: Name, Provider: Name, Input: ai.InputModalities{"text", "image"}}
}

// cachedCatalog is the model catalog Claude last returned, as the provider keeps it.
func cachedCatalog(settings *config.SettingsManager) []ai.Model {
	var models []ai.Model
	if raw, ok := settings.GetPluginSettings(Name)["catalog"]; ok {
		data, _ := json.Marshal(raw)
		_ = json.Unmarshal(data, &models)
	}
	return models
}

// Factory rebuilds the plugin attachment for every SDK session replacement.
// The caller supplies storage in AgentSessionOptions and owns runtime disposal.
func Factory(options Options) agent.CreateAgentSessionRuntimeFactory {
	if options.Env != nil {
		options.Env = append([]string{}, options.Env...)
	}
	return func(ctx context.Context, opts agent.AgentSessionOptions) (*agent.AgentSessionResult, error) {
		owned := options
		if owned.Sandbox == "" {
			mode, err := permissions.SandboxMode(opts.Settings)
			if err != nil {
				return nil, err
			}
			owned.Sandbox = mode
		}
		owned.Manager = opts.SessionManager
		owned.Account = accountResolver(opts.GetRequestAuth)
		var runtime *agent.SessionRuntime
		if owned.Activity == nil {
			owned.Activity = nativeActivity(func() *agent.SessionRuntime { return runtime }, owned.Manager.GetSessionID())
		}
		if owned.Ask == nil {
			owned.Ask = func(ctx context.Context, title string, choices []string) (string, error) {
				return runtime.RequestInput(ctx, title, choices)
			}
		}
		driver, err := New(owned)
		if err != nil {
			return nil, err
		}
		id := "default"
		if opts.Model != nil && opts.Model.Provider == Name {
			id = opts.Model.ID
		}
		if state := owned.Manager.BuildSessionContext(); state.Model != nil && state.Model.Provider == Name {
			id = state.Model.ModelID
		}
		// ponytail: catalog failures (offline, signed out) still open the
		// transcript; the next turn reports the native error.
		models, _ := discoverModels(ctx, owned, owned.Manager.GetCWD())
		opts.Model = selectedModel(models, id)
		models = includeSelected(models, opts.Model)
		opts.SessionLoop = driver.Loop
		opts.ContextUsage = func() *harness.ContextUsage { return nativeContextUsage(owned.Manager) }
		opts.NoTools = "all"
		opts.Tools = []string{}
		if owned.RenderText != nil {
			for _, name := range nativeToolNames {
				tool := nativeTool{name: name}
				opts.Tools = append(opts.Tools, name)
				opts.CustomTools = append(opts.CustomTools, extensions.ToolDefinition{
					Name: name, Label: name, Description: "Native Claude tool",
					Execute: func(ctx context.Context, id string, args any, update engine.AgentToolUpdateCallback, _ extensions.Context) (engine.AgentToolResult, error) {
						return tool.Execute(ctx, id, args, update)
					},
					RenderCall: func(args any, theme extensions.Theme, context extensions.ToolRenderContext) extensions.Component {
						label, detail, split := strings.Cut(toolSummary(name, args, context.CWD), " · ")
						color := "accent"
						switch name {
						case "Bash":
							color = "bashMode"
						case "Edit", "Write":
							color = "success"
						}
						text := theme.FG(color, theme.Bold(label))
						if split {
							text += theme.FG("toolTitle", " "+detail)
						}
						return owned.RenderText(text)
					},
				})
			}
		}
		if opts.Resources == nil && opts.ResourceLoader == nil {
			opts.Resources = &agent.Resources{}
		}
		opts.AvailableModels = withOtherModels(models, opts.AvailableModels)
		result, err := agent.NewAgentSession(opts)
		if err == nil {
			runtime = result.Session
			closeOnDispose(runtime, driver)
		}
		return result, err
	}
}

// Configure lets Claude run the turns of Claude models in the runtime every
// other model shares: its loop takes those turns, Orb's own loop the rest, and
// one conversation moves between them. bind must run before the runtime is exposed.
func Configure(cfg *agent.SessionRuntimeConfig, agentDir string, env []string) (bind func(*agent.SessionRuntime), err error) {
	none := func(*agent.SessionRuntime) {}
	if cfg.Settings == nil || !cfg.Settings.GetPlugins()[Name] {
		return none, nil
	}
	claude := func(model *ai.Model) bool { return model != nil && model.Provider == Name }
	options, err := configuredOptions(context.Background(), cfg.Settings, agentDir, env)
	if err != nil {
		if claude(cfg.Agent.Model()) {
			return nil, err
		}
		// ponytail: Orb models keep working; picking Claude reports the setup error.
		return none, nil
	}
	options.Manager = cfg.SessionManager
	options.Context = orbContext(cfg.SystemPromptOptions)
	options.Account, options.Failover = accountResolver(cfg.GetRequestAuth), cfg.Failover
	var runtime *agent.SessionRuntime
	options.Activity = nativeActivity(func() *agent.SessionRuntime { return runtime }, options.Manager.GetSessionID())
	// As Orb's own approvals: a print or JSON run asks no one unless its turn
	// brings an input handler, and Claude's ask resolves by the headless fallback.
	askable := cfg.ExtensionMode == extensions.ModeTUI || cfg.ExtensionMode == extensions.ModeRPC
	options.Ask = func(ctx context.Context, title string, choices []string) (string, error) {
		if !askable && extensions.InputHandlerFromContext(ctx) == nil {
			return "", errNoUI
		}
		return runtime.RequestInput(ctx, title, choices)
	}
	driver, err := New(options)
	if err != nil {
		return nil, err
	}
	cfg.Agent.SetSessionLoop(claude, driver.Loop)
	prevContextUsage := cfg.ContextUsage
	cfg.ContextUsage = func() *harness.ContextUsage {
		if claude(cfg.Agent.Model()) {
			return nativeContextUsage(options.Manager)
		}
		if prevContextUsage != nil {
			return prevContextUsage()
		}
		if runtime == nil {
			return nil
		}
		return runtime.EstimateContextUsage()
	}
	// Claude's tools render in the transcript; they stay inactive, so only Claude calls them.
	for _, name := range nativeToolNames {
		cfg.BaseTools = append(cfg.BaseTools, nativeTool{name, options.Manager.GetCWD()})
	}
	return func(s *agent.SessionRuntime) {
		runtime = s
		closeOnDispose(s, driver)
		// ponytail: a catch-up that fails leaves the conversation as Orb holds it.
		if added, _ := catchUp(options.Manager, env); added {
			s.RefreshContext()
		}
		s.Subscribe(func(event any) {
			if _, settled := event.(agent.AgentSettledEvent); settled && !claude(cfg.Agent.Model()) {
				_ = driver.share()
			}
		})
	}, nil
}

func nativeActivity(current func() *agent.SessionRuntime, sessionID string) func(work.Record) {
	return work.Publisher(func() extensions.EventBus {
		if runtime := current(); runtime != nil {
			if runner := runtime.ExtensionRunner(); runner != nil {
				return runner.Events()
			}
		}
		return nil
	}, sessionID, "Claude")
}

// withOtherModels lists Claude's models first, then every other provider's, so
// the model picker is the same in a Claude conversation as in an Orb one.
func withOtherModels(claude []ai.Model, others func() []ai.Model) func() []ai.Model {
	return func() []ai.Model {
		result := slices.Clone(claude)
		if others != nil {
			for _, model := range others() {
				if model.Provider != Name {
					result = append(result, model)
				}
			}
		}
		return result
	}
}

// accountResolver reads the selected account's directory from Orb's auth
// pipeline, where account selection lives for every provider.
func accountResolver(resolve engine.GetRequestAuthFunc) func(context.Context) string {
	if resolve == nil {
		return nil
	}
	return func(ctx context.Context) string {
		auth, err := resolve(ctx, Name)
		if err != nil || auth == nil || auth.Headers[accountDirHeader] == nil {
			return ""
		}
		return *auth.Headers[accountDirHeader]
	}
}

// orbContext is what Orb would add to its own system prompt and Claude does not:
// --system-prompt and APPEND_SYSTEM. Context files are Claude's own discovery.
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

// closeOnDispose ends the driver's live native session with its runtime.
func closeOnDispose(runtime *agent.SessionRuntime, driver *Driver) {
	events, _ := runtime.SubscribeChan(1)
	go func() {
		for range events {
		}
		driver.Close()
	}()
}

func configuredOptions(ctx context.Context, settingsManager *config.SettingsManager, agentDir string, env []string) (Options, error) {
	mode, err := permissions.SandboxMode(settingsManager)
	if err != nil {
		return Options{}, err
	}
	if err := checkSandbox(mode); err != nil {
		return Options{}, err
	}
	settings := settingsManager.GetPluginSettings(Name)
	option := func(key, fallback string) string {
		if value, ok := settings[key].(string); ok && value != "" {
			return value
		}
		return fallback
	}
	node, err := executable(option("node", "node"), env)
	if err != nil {
		return Options{}, errors.New("claude sessions needs Node 22.6 or newer on this host")
	}
	claude, err := executable(option("claude", "claude"), env)
	if err != nil {
		return Options{}, errors.New("install the official Claude Code CLI on this host, then run claude auth login")
	}
	sdk := option("sdk", "")
	if sdk == "" {
		if sdk, err = installSDK(ctx, agentDir, env); err != nil {
			return Options{}, err
		}
	} else if _, err = os.Stat(sdk); err != nil {
		return Options{}, errors.New("the configured Claude SDK is unavailable; check the SDK path in Claude settings")
	}
	// A subscription session must not silently bill a key exported for Orb's own providers.
	if inherit, _ := settings["inheritApiKey"].(bool); !inherit {
		env = slices.DeleteFunc(slices.Clone(env), func(item string) bool {
			return strings.HasPrefix(item, "ANTHROPIC_API_KEY=") || strings.HasPrefix(item, "ANTHROPIC_AUTH_TOKEN=")
		})
	}
	policy, err := permissions.FromSettings(settingsManager.GetPluginSettings("permissions"))
	headless := !settingsManager.GetPlugins()["permissions"] || (err == nil && policy.AskFallback == permissions.Allow)
	return Options{Node: node, Claude: claude, SDK: sdk, Env: env, Sandbox: mode, Headless: headless, Unasked: !settingsManager.GetPlugins()["permissions"]}, nil
}

// Published versions live at immutable paths so upgrades cannot break active sessions. SDKVersion
// is the oldest Orb runs; updateSDK adds the newer ones it follows.

func sdkRoot(agentDir string) string { return filepath.Join(agentDir, "plugins", Name) }

func sdkModule(dir string) string {
	return filepath.Join(dir, "node_modules", "@anthropic-ai", "claude-agent-sdk", "sdk.mjs")
}

// runnableSDK is module, or the newest installed SDK once an update has removed the one a long-open
// conversation started with.
func runnableSDK(module string) string {
	if _, err := os.Stat(module); err == nil {
		return module
	}
	root := filepath.Dir(module)
	for range 4 { // the package, its scope, node_modules and sdk-<version>
		root = filepath.Dir(root)
	}
	if version := newestSDK(root); version != "" {
		return sdkModule(filepath.Join(root, "sdk-"+version))
	}
	return module
}

// sdkIn is the version of the SDK installed whole in dir, "" without one.
func sdkIn(dir string) string {
	module := sdkModule(dir)
	data, err := os.ReadFile(filepath.Join(filepath.Dir(module), "package.json"))
	var info struct{ Version string }
	if err != nil || json.Unmarshal(data, &info) != nil {
		return ""
	}
	if stat, err := os.Stat(module); err != nil || !stat.Mode().IsRegular() {
		return ""
	}
	return info.Version
}

// newestSDK is the newest installed version this Orb runs: SDKVersion or a compatible later one.
func newestSDK(root string) string {
	dirs, _ := filepath.Glob(filepath.Join(root, "sdk-*"))
	var versions []string
	for _, dir := range dirs {
		if version := sdkIn(dir); version != "" && filepath.Base(dir) == "sdk-"+version {
			versions = append(versions, version)
		}
	}
	return semver.MaxSatisfying(versions, "^"+SDKVersion)
}

func lockSDK(root string) (func() error, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	unlock, err := filelock.Acquire(root)
	if err != nil {
		return nil, errors.New("claude setup is already running; try again shortly")
	}
	return unlock, nil
}

// installSDK returns the SDK to run, installing SDKVersion when there is none.
func installSDK(ctx context.Context, agentDir string, env []string) (string, error) {
	root := sdkRoot(agentDir)
	unlock, err := lockSDK(root)
	if err != nil {
		return "", err
	}
	defer func() { _ = unlock() }()
	version := newestSDK(root)
	if version == "" {
		version = SDKVersion
		if err := fetchSDK(ctx, root, version, env, nil); err != nil {
			return "", err
		}
	}
	return sdkModule(filepath.Join(root, "sdk-"+version)), nil
}

// updateSDK installs the newest compatible SDK once it answers works, so a broken release never
// replaces the one in use, and drops versions no session can still be running.
func updateSDK(ctx context.Context, agentDir string, env []string, works func(sdk string) error) error {
	npm, err := executable("npm", env)
	if err != nil {
		return err
	}
	view := exec.CommandContext(ctx, npm, "view", "@anthropic-ai/claude-agent-sdk", "version")
	view.Env = env
	out, err := view.Output()
	latest := strings.TrimSpace(string(out))
	root := sdkRoot(agentDir)
	if err != nil || !semver.Satisfies(latest, "^"+SDKVersion) || latest == newestSDK(root) {
		return err
	}
	unlock, err := lockSDK(root)
	if err != nil {
		return err
	}
	defer func() { _ = unlock() }()
	if err := fetchSDK(ctx, root, latest, env, works); err != nil {
		return err
	}
	dirs, _ := filepath.Glob(filepath.Join(root, "sdk-*"))
	for _, dir := range dirs {
		if info, err := os.Stat(dir); err == nil && dir != filepath.Join(root, "sdk-"+latest) && time.Since(info.ModTime()) > 14*24*time.Hour {
			_ = os.RemoveAll(dir)
		}
	}
	return nil
}

func fetchSDK(ctx context.Context, root, version string, env []string, works func(sdk string) error) error {
	npm, err := executable("npm", env)
	if err != nil {
		return errors.New("claude needs Node.js with npm installed on this host")
	}
	staging, err := os.MkdirTemp(root, ".sdk-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staging) }()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	// The SDK's optional per-platform CLI builds are unused: Orb runs the user's own claude.
	install := exec.CommandContext(ctx, npm, "install", "--prefix", staging, "--ignore-scripts", "--omit=optional", "--no-audit", "--no-fund", "@anthropic-ai/claude-agent-sdk@"+version)
	install.Env = env
	if err = install.Run(); err != nil {
		return errors.New("could not finish Claude setup; check your connection and try again")
	}
	if sdkIn(staging) != version {
		return errors.New("claude setup did not provide the required SDK version; try again")
	}
	if works != nil {
		if err := works(sdkModule(staging)); err != nil {
			return err
		}
	}
	dir := filepath.Join(root, "sdk-"+version)
	if err = os.RemoveAll(dir); err != nil {
		return err
	}
	return os.Rename(staging, dir)
}

type modelInfo struct {
	Value    string   `json:"value"`
	Resolved string   `json:"resolvedModel"`
	Display  string   `json:"displayName"`
	Effort   bool     `json:"supportsEffort"`
	Levels   []string `json:"supportedEffortLevels"`
	Adaptive bool     `json:"supportsAdaptiveThinking"`
}

// isolate makes cmd the root of its own process tree and returns the tree's kill.
// Windows gives a waited process's PID to the next process at once, so there the
// kill stops once cmd was waited for instead of ending a stranger's tree.
func isolate(cmd *exec.Cmd) func() error {
	proctree.Isolate(cmd)
	return func() error {
		if cmd.Process != nil && (runtime.GOOS != "windows" || cmd.ProcessState == nil) {
			_ = proctree.Kill(cmd.Process.Pid)
		}
		return nil
	}
}

// oneShot runs the host for one request that needs no session, tools or approvals.
func oneShot(ctx context.Context, options Options, cwd string, request map[string]any, response any) error {
	request["type"], request["sdk"], request["claude"], request["cwd"] = "start", runnableSDK(options.SDK), options.Claude, cwd
	data, err := json.Marshal(request)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, options.Node, "--input-type=module", "-e", hostSource)
	cmd.Env, cmd.Dir, cmd.Stdin = hostEnv(options.Env), cwd, bytes.NewReader(append(data, '\n'))
	kill := isolate(cmd)
	defer func() { _ = kill() }()
	cmd.WaitDelay = time.Second
	raw, err := cmd.Output()
	if err != nil {
		return err
	}
	if len(raw) > 8<<20 {
		return errors.New("claude reply exceeds 8 MiB")
	}
	return json.Unmarshal(raw, response)
}

func discoverModels(ctx context.Context, options Options, cwd string) ([]ai.Model, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var response struct {
		Type   string
		Models []modelInfo
	}
	if oneShot(ctx, options, cwd, map[string]any{"catalog": true}, &response) != nil || response.Type != "catalog" || len(response.Models) == 0 {
		return nil, errors.New("claude did not return its model catalog; check Claude sign-in on this host and retry")
	}
	models := make([]ai.Model, 0, len(response.Models))
	for _, info := range response.Models {
		if info.Value == "" {
			continue
		}
		name := modelTitle(info)
		levels := map[ai.ModelThinkingLevel]*string{}
		for _, level := range []ai.ModelThinkingLevel{ai.ModelThinkingMinimal, ai.ModelThinkingLow, ai.ModelThinkingMedium, ai.ModelThinkingHigh, ai.ModelThinkingXHigh, ai.ModelThinkingMax} {
			levels[level] = nil
		}
		for _, level := range info.Levels {
			levels[ai.ModelThinkingLevel(level)] = ptr(level)
		}
		if info.Adaptive && len(info.Levels) == 0 {
			levels[ai.ModelThinkingMedium] = ptr("adaptive")
		}
		metadata, _ := json.Marshal(info)
		// ponytail: the catalog has no window size; Claude's are 200k, and 1M for [1m] variants.
		window := 200_000.0
		if strings.Contains(info.Value+info.Resolved, "[1m]") {
			window = 1_000_000
		}
		models = append(models, ai.Model{ID: info.Value, Name: name, API: Name, Provider: Name, Input: ai.InputModalities{"text", "image"}, Reasoning: info.Effort || info.Adaptive, ThinkingLevelMap: &levels, ContextWindow: window, Compat: metadata})
	}
	if len(models) == 0 {
		return nil, errors.New("claude returned no usable models")
	}
	return models, nil
}

// modelTitle names a model as people do: what `opus` or `default` runs is Claude Opus 5.6.
func modelTitle(info modelInfo) string {
	id, long := strings.CutSuffix(cmp.Or(info.Resolved, info.Value), "[1m]")
	if !strings.HasPrefix(id, "claude-") {
		return "Claude " + info.Display
	}
	var words []string
	for part := range strings.SplitSeq(id, "-") {
		number := strings.Trim(part, "0123456789") == ""
		switch last := len(words) - 1; {
		case number && len(part) >= 6: // a release date
		case number && last > 0 && strings.Trim(words[last], "0123456789.") == "":
			words[last] += "." + part
		case part != "":
			words = append(words, strings.ToUpper(part[:1])+part[1:])
		}
	}
	title := strings.Join(words, " ")
	if long {
		title += " (1M)"
	}
	if info.Value == "default" {
		title += " (default)"
	}
	return title
}

func selectedModel(models []ai.Model, id string) *ai.Model {
	for _, model := range models {
		if model.ID == id {
			return &model
		}
	}
	for _, model := range models {
		var info modelInfo
		if json.Unmarshal(model.Compat, &info) == nil && info.Resolved == id {
			model.ID = id
			return &model
		}
	}
	return &ai.Model{ID: id, Name: id, API: Name, Provider: Name, Input: ai.InputModalities{"text", "image"}}
}
func includeSelected(models []ai.Model, selected *ai.Model) []ai.Model {
	for _, model := range models {
		if model.ID == selected.ID {
			return models
		}
	}
	return append(models, *selected)
}

// Resolve only against the host-supplied environment, never process-global PATH.
func executable(name string, env []string) (string, error) {
	if !filepath.IsAbs(name) && filepath.Base(name) != name {
		return "", errors.New("executable path must be absolute")
	}
	resolved, err := toolenv.LookPath(name, env)
	if err == nil {
		return resolved, nil
	}
	if filepath.IsAbs(name) {
		if _, statErr := os.Stat(name); statErr != nil {
			return "", statErr
		}
		return "", fmt.Errorf("%s is not executable", name)
	}
	// LaunchAgents / systemd daemons often run with a minimal PATH: probe standard user & Homebrew dirs.
	var home string
	for _, item := range env {
		if v, ok := strings.CutPrefix(item, "HOME="); ok && v != "" {
			home = v
		}
	}
	var dirs []string
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"), filepath.Join(home, "bin"))
	}
	if runtime.GOOS != "windows" {
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	}
	for _, d := range dirs {
		cand := filepath.Join(d, name)
		if info, statErr := os.Stat(cand); statErr == nil && !info.IsDir() && (runtime.GOOS == "windows" || info.Mode()&0o111 != 0) {
			return cand, nil
		}
	}
	return "", err
}

// These tools provide presentation only; the SDK alone executes native calls.
var nativeToolNames = []string{"AskUserQuestion", "ExitPlanMode", "EnterPlanMode", "TodoWrite", "TaskCreate", "TaskUpdate", "TaskList", "TaskGet", "Bash", "Read", "Write", "Edit", "MultiEdit", "Glob", "Grep", "LS", "NotebookEdit", "WebFetch", "WebSearch", "Agent", "Task", "TaskOutput", "TaskStop", "Monitor", "Skill"}

// orbNames maps Claude's native tools onto the Orb tools they stand for: Orb's
// policy judges them alike, and Claude is offered only the Orb tools it lacks.
var orbNames = map[string]string{
	"Bash": "bash", "Read": "read", "Write": "write", "Edit": "edit", "MultiEdit": "edit", "NotebookEdit": "edit", "Grep": "grep", "Glob": "find", "LS": "ls",
	"AskUserQuestion": questions.ToolName, "WebSearch": "web_search", "WebFetch": "fetch_content", "TodoWrite": "todo", "TaskStop": "stop_job",
}

// orbTools prefixes the names Claude gives the Orb tools it is offered.
const orbTools = "mcp__orb__"

type nativeTool struct{ name, cwd string }

func (t nativeTool) Spec() engine.AgentToolSpec {
	return engine.AgentToolSpec{Name: t.name, Label: t.name, Description: "Native Claude tool"}
}
func (nativeTool) Execute(context.Context, string, any, engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
	return engine.AgentToolResult{}, errors.New("this tool executes inside the native Claude session")
}
func (t nativeTool) RenderCall(args any) string { return toolSummary(t.name, args, t.cwd) }
func (nativeTool) RenderResult(result engine.AgentToolResult) string {
	var parts []string
	for _, block := range result.Content {
		if text, ok := block.(*ai.TextContent); ok && text != nil {
			parts = append(parts, text.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func toolSummary(name string, args any, cwd string) string {
	raw, err := json.Marshal(args)
	if err != nil {
		return name
	}
	var input struct {
		Questions                                                             json.RawMessage `json:"questions"`
		Plan, Command, Description, Pattern, Subject, URL, Query, Skill, Path string
		FilePath                                                              string `json:"file_path"`
		NotebookPath                                                          string `json:"notebook_path"`
		Todos                                                                 []struct{ Content, Status string }
	}
	if json.Unmarshal(raw, &input) != nil {
		return name
	}
	if input.FilePath != "" && cwd != "" && filepath.IsAbs(input.FilePath) {
		if relative, err := filepath.Rel(cwd, input.FilePath); err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			input.FilePath = relative
		}
	}

	switch name {
	case "AskUserQuestion":
		if request, err := nativeQuestions(input.Questions); err == nil {
			return request.Summary()
		}
	case "ExitPlanMode":
		return "Plan approval\n" + input.Plan
	case "EnterPlanMode":
		return "Planning"
	case "TodoWrite":
		lines := []string{"Tasks"}
		for _, todo := range input.Todos {
			lines = append(lines, "  "+todo.Status+" · "+todo.Content)
		}
		return strings.Join(lines, "\n")
	}
	for _, detail := range []string{input.FilePath, input.NotebookPath, input.Command, input.Pattern, input.URL, input.Query, input.Skill, input.Subject, input.Description, input.Path} {
		if detail != "" {
			return name + " · " + detail
		}
	}
	return name
}

// Management exposes the dormant capability through a native command and palette
// entry. Installing dependencies and starting sessions are explicit user actions.
func Management(settings *config.SettingsManager, agentDir string, env []string) extensions.Factory {
	env = append([]string{}, env...)
	return func(api extensions.API) error {
		if settings != nil {
			api.RegisterProvider(newProvider(settings, agentDir, env).registration())
		}
		limitFooter(api)
		// A new Claude session opens at the level last chosen for its model, not at the
		// global default, which belongs to Orb's own providers.
		api.On(extensions.EventThinkingLevelSelect, func(_ context.Context, event extensions.Event, command extensions.Context) (any, error) {
			selected, _ := event.(extensions.ThinkingLevelSelectEvent)
			if model := command.Model(); model != nil && model.Provider == Name && selected.Level != "" {
				settings.SetModelThinkingLevel(Name, model.ID, selected.Level)
			}
			return nil, nil
		})
		api.On(extensions.EventSessionBeforeTree, func(_ context.Context, event extensions.Event, command extensions.Context) (any, error) {
			tree, _ := event.(extensions.SessionBeforeTreeEvent)
			if command.Model() == nil || command.Model().Provider != Name || !tree.Preparation.UserWantsSummary || len(tree.Preparation.EntriesToSummarize) == 0 {
				return nil, nil
			}
			options, err := configuredOptions(tree.Signal, settings, agentDir, env)
			if err != nil {
				return nil, err
			}
			summary, err := summarizeBranch(tree.Signal, options, command.CWD(), command.Model().ID, tree.Preparation)
			if err != nil {
				return nil, err
			}
			return extensions.SessionBeforeTreeResult{Summary: &extensions.TreeSummary{Summary: summary}}, nil
		})
		api.RegisterMessageRenderer(Name+".activity", func(message extensions.CustomMessage, _ extensions.MessageRenderOptions, theme extensions.Theme) extensions.Component {
			return notice{fmt.Sprint(message.Content), theme}
		})
		return nil
	}
}
func ptr(s string) *string { return &s }

// summarizeBranch writes Orb's branch summary with one native Claude call, since
// the session has no Orb provider to run it.
func summarizeBranch(ctx context.Context, options Options, cwd, model string, preparation extensions.TreePreparation) (string, error) {
	var transcript strings.Builder
	for _, entry := range preparation.EntriesToSummarize {
		var message struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		}
		if entry.Type != "message" || json.Unmarshal(entry.Message, &message) != nil {
			continue
		}
		var text string
		if json.Unmarshal(message.Content, &text) != nil {
			var blocks []struct {
				Type, Text, Name string
				Arguments        json.RawMessage
			}
			_ = json.Unmarshal(message.Content, &blocks)
			var parts []string
			for _, block := range blocks {
				switch block.Type {
				case "text":
					parts = append(parts, block.Text)
				case "toolCall":
					parts = append(parts, fmt.Sprintf("[%s %s]", block.Name, block.Arguments))
				}
			}
			text = strings.Join(parts, "\n")
		}
		if text != "" {
			fmt.Fprintf(&transcript, "[%s]: %s\n\n", message.Role, text)
		}
	}
	instructions := harness.BranchSummaryPrompt
	if custom := preparation.CustomInstructions; custom != nil && *custom != "" {
		if preparation.ReplaceInstructions {
			instructions = *custom
		} else {
			instructions += "\n\nAdditional focus: " + *custom
		}
	}
	var response struct {
		Type, Text, Message string
	}
	request := map[string]any{"model": model, "system": harness.SummarizationSystemPrompt, "complete": "<conversation>\n" + transcript.String() + "</conversation>\n\n" + instructions}
	if err := oneShot(ctx, options, cwd, request, &response); err != nil || response.Type != "complete" || response.Text == "" {
		return "", fmt.Errorf("claude could not summarize the branch: %s", response.Message)
	}
	return response.Text, nil
}

// notice renders native lifecycle activity as one dim line, like Orb's own status notes.
type notice struct {
	text  string
	theme extensions.Theme
}

func (n notice) Render(width int) []string {
	text := []rune(n.text)
	if budget := width - 3; budget > 1 && len(text) > budget {
		text = append(text[:budget-1], '…')
	}
	return []string{"", "   " + n.theme.FG("dim", string(text))}
}

func limitLabel(kind string) string {
	switch kind {
	case "five_hour":
		return "5h"
	case "seven_day":
		return "7d"
	case "seven_day_opus":
		return "Opus 7d"
	case "seven_day_sonnet":
		return "Sonnet 7d"
	case "seven_day_overage_included":
		return "Extra 7d"
	case "overage":
		return "Extra"
	}
	return ""
}

// LimitsStatus formats the latest native subscription reading for local or remote UI.
func LimitsStatus(manager extensions.ReadonlySessionManager, now time.Time) string {
	text := limitsStatus(manager, now)
	if usage := nativeContextUsage(manager); usage != nil && usage.Tokens != nil {
		capacity := fmt.Sprintf("%.0fk", float64(*usage.Tokens)/1000)
		if *usage.Tokens < 1000 {
			capacity = fmt.Sprintf("%d", *usage.Tokens)
		} else if *usage.Tokens < 10000 {
			capacity = fmt.Sprintf("%.1fk", float64(*usage.Tokens)/1000)
		}
		if *usage.Tokens >= 1000000 {
			capacity = fmt.Sprintf("%.1fM", float64(*usage.Tokens)/1000000)
		}
		return fmt.Sprintf("%s · %s|%.0f%%", text, capacity, *usage.Percent)
	}
	return text
}

func nativeContextUsage(manager extensions.ReadonlySessionManager) *harness.ContextUsage {
	entry := onBranch(manager, func(entry *session.SessionEntry) bool {
		return entry.Type == "model_change" || entry.CustomType == Name+".context"
	})
	var usage struct {
		MaxTokens   int64
		TotalTokens *int64
		Percentage  *float64
	}
	if entry == nil || entry.Type == "model_change" || json.Unmarshal(entry.Data, &usage) != nil || usage.MaxTokens <= 0 || usage.Percentage == nil || *usage.Percentage < 0 || *usage.Percentage > 100 {
		return nil
	}
	if usage.TotalTokens != nil && (*usage.TotalTokens < 0 || *usage.TotalTokens > usage.MaxTokens) {
		usage.TotalTokens = nil
	}
	return &harness.ContextUsage{Tokens: usage.TotalTokens, ContextWindow: float64(usage.MaxTokens), Percent: usage.Percentage}
}

func limitsStatus(manager extensions.ReadonlySessionManager, now time.Time) string {
	text := quotaStatus(manager, now)
	if mode := nativeMode(manager); mode != "default" {
		text += " · " + mode
	}
	return text
}

func quotaStatus(manager extensions.ReadonlySessionManager, now time.Time) string {
	// An old reading says nothing about the limits now; the account switcher reads them live.
	if info := latestLimits(manager); info != nil && !info.ObservedAt.IsZero() && now.Sub(info.ObservedAt) <= 5*time.Minute {
		remaining := 101.0
		limiting := ""
		for _, window := range info.windows(now) {
			if window.Remaining < remaining {
				remaining, limiting = window.Remaining, window.Name
			}
		}
		if remaining <= 100 {
			text := fmt.Sprintf("Claude %s %.0f%% left", limiting, remaining)
			if info.Status == "rejected" {
				text += " · limit reached"
			}
			return text
		}
		if info.ResetsAt > 0 && info.ResetsAt <= now.Unix() {
			return "Claude limits pending"
		}
		switch info.Status {
		case "allowed":
			return "Claude"
		case "allowed_warning":
			return "Claude nearing limit"
		case "rejected":
			if info.ResetsAt > now.Unix() {
				return "Claude limit reached · resets " + time.Unix(info.ResetsAt, 0).Local().Format("Mon 15:04")
			}
			return "Claude limit reached"
		}
	}
	return "Claude"
}

// limitFooter publishes each fresh subscription reading to the footer quota (usage.Event) and
// shows a permission mode other than the default.
func limitFooter(api extensions.API) {
	for _, kind := range []extensions.EventType{extensions.EventSessionStart, extensions.EventModelSelect, extensions.EventMessageEnd, extensions.EventAgentEnd, extensions.EventSessionShutdown} {
		api.On(kind, func(ctx context.Context, event extensions.Event, session extensions.Context) (any, error) {
			if session.Mode() != extensions.ModeTUI || !session.HasUI() {
				return nil, nil
			}
			_, shutdown := event.(extensions.SessionShutdownEvent)
			if shutdown || session.Model() == nil || session.Model().Provider != Name {
				session.UI().SetStatus(Name+".mode", nil)
				return nil, nil
			}
			// An old reading says nothing about the limits now.
			if limits := Limits(session.SessionManager(), time.Now()); limits != nil && time.Since(limits.CheckedAt) <= 5*time.Minute {
				api.Events().Emit(ctx, usage.Event, usage.Reading{Provider: Name, Snapshot: *limits})
			}
			var mode *string
			if current := nativeMode(session.SessionManager()); current != "default" {
				mode = &current
			}
			session.UI().SetStatus(Name+".mode", mode)
			return nil, nil
		})
	}
}

// Limits is the latest native subscription reading as plan windows, those already reset left
// out; nil before the first reading.
func Limits(manager extensions.ReadonlySessionManager, now time.Time) *usage.Snapshot {
	info := latestLimits(manager)
	if info == nil || info.ObservedAt.IsZero() {
		return nil
	}
	return &usage.Snapshot{Windows: info.windows(now), CheckedAt: info.ObservedAt}
}

func (info *subscriptionLimits) windows(now time.Time) []usage.Window {
	windows := []usage.Window{}
	for _, key := range []string{"five_hour", "seven_day", "seven_day_opus", "seven_day_sonnet", "seven_day_overage_included", "overage"} {
		window, ok := info.UnifiedWindows[key]
		if !ok || window.ResetsAt <= now.Unix() || window.Utilization == nil || *window.Utilization < 0 || *window.Utilization > 1 {
			continue
		}
		windows = append(windows, usage.Window{Name: limitLabel(key), Remaining: 100 * (1 - *window.Utilization), ResetsAt: time.Unix(window.ResetsAt, 0)})
	}
	return windows
}

func latestLimits(manager extensions.ReadonlySessionManager) *subscriptionLimits {
	entry := onBranch(manager, func(entry *session.SessionEntry) bool { return entry.CustomType == Name+".limits" })
	var info subscriptionLimits
	if entry == nil || json.Unmarshal(entry.Data, &info) != nil {
		return nil
	}
	if info.UnifiedWindows == nil {
		info.UnifiedWindows = map[string]limitWindow{}
	}
	if _, exists := info.UnifiedWindows[info.RateLimitType]; !exists && limitLabel(info.RateLimitType) != "" {
		info.UnifiedWindows[info.RateLimitType] = info.limitWindow
	}
	return &info
}

// nativeModes are Claude's permission modes Orb offers; bypassPermissions stays native-only.
var nativeModes = [...]string{"default", "acceptEdits", "plan", "auto", "dontAsk"}

func nativeMode(manager extensions.ReadonlySessionManager) string {
	var mode string
	if entry := onBranch(manager, func(entry *session.SessionEntry) bool { return entry.CustomType == Name+".mode" }); entry != nil && json.Unmarshal(entry.Data, &mode) == nil && slices.Contains(nativeModes[:], mode) {
		return mode
	}
	return "default"
}
