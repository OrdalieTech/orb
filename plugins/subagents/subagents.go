package subagents

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	sessionstore "github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/internal/toolenv"
	"github.com/OrdalieTech/orb/platforms/native/sandbox"
	"github.com/OrdalieTech/orb/plugins/activity"
	"github.com/OrdalieTech/orb/plugins/internal/toolutil"
	"github.com/OrdalieTech/orb/plugins/permissions"
	permissionnative "github.com/OrdalieTech/orb/plugins/permissions/native"
)

const (
	childConcurrency    = 4
	externalOutputLimit = 1 << 20
	externalTimeout     = 10 * time.Minute
	// ponytail: one flat width cap, because `tasks` is model-controlled and each
	// entry costs a goroutine, a session, and a real provider call.
	// Uncapped, one tool call fans out as wide as the model asks. A per-session
	// or per-run budget is the upgrade path when 32 stops being enough.
	maxParallelTasks = 32
)

// ponytail: `mode` is the only unconditionally required field — task/tasks are
// required per branch, which plain JSON Schema cannot say without a oneOf that
// several providers reject. Execute rejects the wrong pairing with a clear error.
var subagentSchema = ai.JSONSchema(`{"type":"object","required":["mode"],"properties":{"mode":{"type":"string","enum":["single","parallel"],"description":"single runs one child from task/agent; parallel runs every entry of tasks concurrently."},"task":{"type":"string","description":"Self-contained instruction for the child, including any context it needs. Required when mode is single."},"agent":{"type":"string","enum":["scout","worker","reviewer"],"description":"Built-in role or configured external CLI. An external CLI receives only the task text on stdin (context and tools do not apply) and must finish within 10 minutes. Defaults to worker."},"context":{"type":"string","enum":["fresh","fork"],"description":"fresh starts with an empty conversation; fork continues from the parent conversation so far. Defaults to fresh."},"thinking":{"type":"string","enum":["off","minimal","low","medium","high","xhigh","max"],"description":"Effort for built-in children; defaults to your thinking level."},"tools":{"type":"array","items":{"type":"string"},"description":"Optional subset of the role's tools; names outside the role are dropped, and an empty array leaves the child with no tools."},"tasks":{"type":"array","maxItems":32,"description":"Children to run concurrently, at most 32 per call. Required when mode is parallel; ignored otherwise.","items":{"type":"object","required":["task"],"properties":{"task":{"type":"string","description":"Self-contained instruction for this child."},"agent":{"type":"string","enum":["scout","worker","reviewer"],"description":"Built-in role or configured external CLI. An external CLI receives only the task text on stdin (context and tools do not apply) and must finish within 10 minutes. Defaults to worker."},"context":{"type":"string","enum":["fresh","fork"],"description":"fresh or fork for this task. Defaults to fresh."},"thinking":{"type":"string","enum":["off","minimal","low","medium","high","xhigh","max"],"description":"Override the call's thinking level for this built-in child."},"tools":{"type":"array","items":{"type":"string"},"description":"Optional subset of this role's tools."}}}}}}`)

type archetype struct {
	prompt string
	tools  []string
}

// ponytail: Three fixed roles cover exploration, implementation, and review;
// add another only when a distinct tool boundary is actually needed.
var archetypes = map[string]archetype{
	"scout":    {prompt: "Explore quickly, report concrete evidence, and do not modify files.", tools: []string{"read", "grep", "find", "ls"}},
	"worker":   {prompt: "Complete the task directly and report the result.", tools: []string{"read", "bash", "edit", "write", "grep", "find", "ls"}},
	"reviewer": {prompt: "Review the evidence critically and report actionable findings without modifying files.", tools: []string{"read", "grep", "find", "ls"}},
}

type subagentInput struct {
	Task     string                `json:"task"`
	Agent    string                `json:"agent"`
	Mode     string                `json:"mode"`
	Tasks    []subagentTask        `json:"tasks"`
	Context  string                `json:"context"`
	Tools    []string              `json:"tools"`
	Model    string                `json:"model"`
	Thinking ai.ModelThinkingLevel `json:"thinking"`
}

type subagentTask struct {
	Task     string                `json:"task"`
	Agent    string                `json:"agent"`
	Context  string                `json:"context"`
	Tools    []string              `json:"tools"`
	Model    string                `json:"model"`
	Thinking ai.ModelThinkingLevel `json:"thinking"`
}

// cappedOutput grows on demand up to externalOutputLimit; each stream has a
// single writer (the exec copier goroutine), so no lock is needed.
type cappedOutput struct {
	buffer   bytes.Buffer
	exceeded atomic.Bool
	cancel   context.CancelFunc
}

func (output *cappedOutput) Write(data []byte) (int, error) {
	room := min(externalOutputLimit-output.buffer.Len(), len(data))
	if room > 0 {
		output.buffer.Write(data[:room])
	}
	if room < len(data) && output.exceeded.CompareAndSwap(false, true) {
		output.cancel()
	}
	return len(data), nil
}

func (output *cappedOutput) String() string { return output.buffer.String() }

// ExternalEntry is one configured external CLI: its command and whether it is
// currently offered to the model.
type ExternalEntry struct {
	Command string
	Enabled bool
}

// externalSubagents returns the enabled name→command map the subagent tool
// exposes. Disabled entries keep their configuration but disappear from the
// tool surface.
func externalSubagents(settings *config.SettingsManager) (map[string]string, error) {
	entries, err := ExternalEntries(settings)
	if err != nil || len(entries) == 0 {
		return nil, err
	}
	enabled := make(map[string]string, len(entries))
	for name, entry := range entries {
		if entry.Enabled {
			enabled[name] = entry.Command
		}
	}
	if len(enabled) == 0 {
		return nil, nil
	}
	return enabled, nil
}

// ExternalEntries parses plugins.subagents.external, where each value
// is either a command string or {"command": string, "enabled": bool} — the
// object form is how a CLI is switched off without losing its command.
func ExternalEntries(settings *config.SettingsManager) (map[string]ExternalEntry, error) {
	if settings == nil {
		return nil, nil
	}
	return ParseExternalEntries(settings.GetPluginSettings("subagents"))
}

// ParseExternalEntries parses one scope's raw subagents configuration, and
// checks its models: each "provider/id".
func ParseExternalEntries(configured map[string]any) (map[string]ExternalEntry, error) {
	encoded, err := json.Marshal(configured)
	parsed := struct {
		Enabled  *bool                      `json:"enabled"`
		External map[string]json.RawMessage `json:"external"`
		Models   []string                   `json:"models"`
	}{}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err == nil {
		err = decoder.Decode(&parsed)
	}
	if err != nil {
		return nil, fmt.Errorf("plugins: invalid subagents settings: %w", err)
	}
	if value, exists := configured["enabled"]; exists && value == nil {
		return nil, fmt.Errorf("plugins: subagents.enabled must be true or false")
	}
	for _, model := range parsed.Models {
		if provider, id, _ := strings.Cut(model, "/"); strings.TrimSpace(provider) == "" || strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("plugins: subagents.models entries must be provider/id, got %q", model)
		}
	}
	if value, exists := configured["external"]; !exists {
		return nil, nil
	} else if value == nil {
		return nil, fmt.Errorf("plugins: subagents.external must map names to commands")
	}
	entries := make(map[string]ExternalEntry, len(parsed.External))
	for name, raw := range parsed.External {
		if strings.TrimSpace(name) == "" || strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.IndexFunc(name, unicode.IsSpace) >= 0 {
			return nil, fmt.Errorf("plugins: subagents.external names must be non-empty without whitespace or control characters")
		}
		if _, exists := archetypes[name]; exists {
			return nil, fmt.Errorf("plugins: subagents.external cannot replace built-in agent %q", name)
		}
		entry := ExternalEntry{Enabled: true}
		if stringErr := json.Unmarshal(raw, &entry.Command); stringErr != nil {
			object := struct {
				Command string `json:"command"`
				Enabled *bool  `json:"enabled"`
			}{}
			objectDecoder := json.NewDecoder(bytes.NewReader(raw))
			objectDecoder.DisallowUnknownFields()
			if objectErr := objectDecoder.Decode(&object); objectErr != nil {
				return nil, fmt.Errorf("plugins: invalid subagents settings: subagents.external.%s must be a command or {command, enabled}", name)
			}
			entry.Command = object.Command
			if object.Enabled != nil {
				entry.Enabled = *object.Enabled
			}
		}
		if strings.TrimSpace(entry.Command) == "" {
			return nil, fmt.Errorf("plugins: subagents.external.%s command must not be empty", name)
		}
		entries[name] = entry
	}
	return entries, nil
}

func schemaWithExternal(external map[string]string, models []string) ai.JSONSchema {
	names := []string{"scout", "worker", "reviewer"}
	for name := range external {
		names = append(names, name)
	}
	slices.Sort(names[3:])
	encoded, _ := json.Marshal(names)
	schema := strings.ReplaceAll(string(subagentSchema), `["scout","worker","reviewer"]`, string(encoded))
	if len(models) == 0 {
		return ai.JSONSchema(schema)
	}
	// Offered models add one optional field to a call and to each parallel task.
	model, _ := json.Marshal(map[string]any{"type": "string", "enum": models, "description": "Model for the child; defaults to yours."})
	schema = strings.Replace(schema, `"tasks":{"type":"array"`, `"model":`+string(model)+`,"tasks":{"type":"array"`, 1)
	schema = strings.Replace(schema, `"properties":{"task":{"type":"string","description":"Self-contained instruction for this child."}`, `"properties":{"model":`+string(model)+`,"task":{"type":"string","description":"Self-contained instruction for this child."}`, 1)
	return ai.JSONSchema(schema)
}

// offeredModels are the models a parent may give a child
// (plugins.subagents.models), checked by ParseExternalEntries.
func offeredModels(settings *config.SettingsManager) []string {
	if settings == nil {
		return nil
	}
	listed, _ := settings.GetPluginSettings("subagents")["models"].([]any)
	models := make([]string, 0, len(listed))
	for _, model := range listed {
		if name, ok := model.(string); ok {
			models = append(models, name)
		}
	}
	return models
}

// Extension registers the subagent tool. native, when set, lets a child on a model that a native session
// executor runs have its turns run there.
func Extension(injected engine.StreamFn, policy *permissions.Policy, settings *config.SettingsManager, native agent.NativeSession) extensions.Factory {
	return func(api extensions.API) error {
		external, err := externalSubagents(settings)
		if err != nil {
			return err
		}
		sandboxMode, err := permissions.SandboxMode(settings)
		if err != nil {
			return err
		}
		models := offeredModels(settings)
		if policy != nil && policy.Sandbox != "" {
			sandboxMode = policy.Sandbox
		}
		api.RegisterTool(extensions.ToolDefinition{
			Name: "subagent", Label: "Subagent", Description: "Run a child agent", Parameters: schemaWithExternal(external, models),
			Execute: func(ctx context.Context, _ string, raw any, update engine.AgentToolUpdateCallback, extensionContext extensions.Context) (engine.AgentToolResult, error) {
				var input subagentInput
				if err := toolutil.Decode(raw, &input); err != nil {
					return engine.AgentToolResult{}, err
				}
				mode := input.Mode
				if mode == "" {
					mode = "single"
				}
				var tasks []subagentTask
				switch mode {
				case "single":
					tasks = []subagentTask{{Task: input.Task, Agent: input.Agent, Context: input.Context, Tools: input.Tools, Model: input.Model}}
				case "parallel":
					tasks = append([]subagentTask(nil), input.Tasks...)
					if len(tasks) == 0 {
						return engine.AgentToolResult{}, fmt.Errorf("subagent: parallel mode requires tasks")
					}
					if len(tasks) > maxParallelTasks {
						return engine.AgentToolResult{}, fmt.Errorf(
							"subagent: parallel mode accepts at most %d tasks, got %d; split the work across calls",
							maxParallelTasks, len(tasks))
					}
				default:
					return engine.AgentToolResult{}, fmt.Errorf("subagent: mode must be single or parallel")
				}
				parentLevel := extensionContext.ThinkingLevel()
				for index := range tasks {
					if strings.TrimSpace(tasks[index].Task) == "" {
						return engine.AgentToolResult{}, fmt.Errorf("subagent: task is required")
					}
					if tasks[index].Agent == "" {
						tasks[index].Agent = "worker"
					}
					if tasks[index].Context == "" {
						tasks[index].Context = "fresh"
					}
					_, builtIn := archetypes[tasks[index].Agent]
					if _, configured := external[tasks[index].Agent]; !builtIn && !configured {
						return engine.AgentToolResult{}, fmt.Errorf("subagent: unknown agent %q", tasks[index].Agent)
					}
					if tasks[index].Context != "fresh" && tasks[index].Context != "fork" {
						return engine.AgentToolResult{}, fmt.Errorf("subagent: context must be fresh or fork")
					}
					level := parentLevel
					if model := tasks[index].Model; model != "" {
						if !slices.Contains(models, model) {
							return engine.AgentToolResult{}, fmt.Errorf("subagent: model %q is not offered", model)
						}
						provider, id, _ := strings.Cut(model, "/")
						level = cmp.Or(settings.GetModelThinkingLevel(provider, id), parentLevel)
					}
					tasks[index].Thinking = cmp.Or(tasks[index].Thinking, input.Thinking, level)
				}

				// Capture the session and bus while live; joined children may outlive disposal.
				bus := api.Events()
				publishers := make([]func(activity.Record), len(tasks))
				for index, task := range tasks {
					source := "Orb"
					if _, configured := external[task.Agent]; configured {
						source = task.Agent
					}
					publishers[index] = activity.Publisher(func() extensions.EventBus { return bus }, extensionContext.SessionManager().GetSessionID(), source)
				}
				updateProgress := func(index int, state activity.State, detail ...string) {
					title, _, _ := strings.Cut(tasks[index].Task, "\n")
					var d string
					if len(detail) > 0 {
						d = detail[0]
					}
					publishers[index](activity.Record{ID: "child", Kind: activity.Agent, Title: tasks[index].Agent + " · " + title, Detail: d, State: state})
				}
				for index := range tasks {
					updateProgress(index, activity.Queued)
				}

				// What the children do, a line per tool call, streams to the call's update so an app
				// shows each child at work, and stays in its details once they are done.
				var stepsMu sync.Mutex
				var steps []string
				stepOf := func(index int) func(string) {
					return func(step string) {
						updateProgress(index, activity.Running, step)
						if mode == "parallel" {
							step = fmt.Sprintf("[%d] %s", index+1, step)
						}
						stepsMu.Lock()
						defer stepsMu.Unlock()
						steps = append(steps, step)
						if update != nil {
							update(toolutil.TextResult(strings.Join(steps, "\n")))
						}
					}
				}
				withSteps := func(result engine.AgentToolResult) engine.AgentToolResult {
					stepsMu.Lock()
					defer stepsMu.Unlock()
					if len(steps) > 0 {
						result.Details = map[string]string{"steps": strings.Join(steps, "\n")}
					}
					return result
				}
				results := make([]string, len(tasks))
				errorsByChild := make([]error, len(tasks))
				// ponytail: Runs stay foreground-only with no detached supervisor,
				// watchdog, or profiles; add lifecycle machinery when callers need it.
				semaphore := make(chan struct{}, childConcurrency)
				var group sync.WaitGroup
				for index, task := range tasks {
					group.Add(1)
					go func() {
						defer group.Done()
						select {
						case semaphore <- struct{}{}:
						case <-ctx.Done():
							errorsByChild[index] = ctx.Err()
							updateProgress(index, activity.Cancelled)
							return
						}
						defer func() { <-semaphore }()
						updateProgress(index, activity.Running)
						results[index], errorsByChild[index] = runChildGuarded(ctx, extensionContext, injected, native, policy, sandboxMode, external, task, stepOf(index))
						if ctx.Err() != nil {
							updateProgress(index, activity.Cancelled)
						} else if errorsByChild[index] != nil {
							updateProgress(index, activity.Failed)
						} else {
							updateProgress(index, activity.Completed)
						}
					}()
				}
				group.Wait()
				if mode == "single" {
					if errorsByChild[0] != nil {
						return engine.AgentToolResult{}, errorsByChild[0]
					}
					return withSteps(toolutil.TextResult(results[0])), nil
				}
				sections := make([]string, len(tasks))
				failures := 0
				for index, task := range tasks {
					body := results[index]
					if errorsByChild[index] != nil {
						body = "error: " + errorsByChild[index].Error()
						failures++
					}
					sections[index] = fmt.Sprintf("[%d] %s\n%s", index+1, task.Agent, body)
				}
				report := strings.Join(sections, "\n\n")
				if failures > 0 {
					// Same signal as single mode: a failed child makes the call an
					// error. The report is the message so surviving output survives.
					return engine.AgentToolResult{}, fmt.Errorf("subagent: %d of %d children failed\n\n%s", failures, len(tasks), report)
				}
				return withSteps(toolutil.TextResult(report)), nil
			},
		})
		return nil
	}
}

func childOptions(parentRegistry extensions.ModelRegistry, injected engine.StreamFn, options agent.AgentSessionOptions) (agent.AgentSessionOptions, error) {
	if injected != nil {
		options.StreamFn = injected
		return options, nil
	}
	if parentRegistry == nil {
		return options, fmt.Errorf("subagent: parent has no model registry")
	}
	registry, ok := parentRegistry.(*config.ModelRegistry)
	if !ok {
		return options, fmt.Errorf("subagent: unsupported parent model registry %T", parentRegistry)
	}
	options.ModelRegistry = registry
	return options, nil
}

// runChildGuarded keeps one child's failure inside that child. A child runs in
// its own goroutine and reads the parent extensions.Context, whose accessors
// panic once the session is disposed or reloaded — an unrecovered panic there
// would kill the embedding process instead of failing the tool call. The panic
// text is reported, never swallowed.
// ponytail: recover because extensions.Context exposes no way to ask whether it
// is still live; drop it once the interface can be checked before the call.
func runChildGuarded(
	ctx context.Context, parent extensions.Context, injected engine.StreamFn, native agent.NativeSession, policy *permissions.Policy, mode sandbox.Mode, external map[string]string, task subagentTask, step func(string),
) (result string, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result, err = "", fmt.Errorf("subagent: child stopped: %v", recovered)
		}
	}()
	if command, ok := external[task.Agent]; ok {
		// External CLIs keep their own tool policy but inherit host containment.
		return runExternalChild(ctx, parent.CWD(), task.Agent, command, task.Task, mode)
	}
	return runChild(ctx, parent, injected, native, policy, mode, task, step)
}

func runExternalChild(ctx context.Context, cwd, name, command, task string, mode sandbox.Mode) (string, error) {
	timeoutCtx, cancelTimeout := context.WithTimeout(ctx, externalTimeout)
	defer cancelTimeout()
	processCtx, cancelProcess := context.WithCancel(timeoutCtx)
	defer cancelProcess()
	env := map[string]string{}
	for _, entry := range toolenv.Environ() {
		name, value, _ := strings.Cut(entry, "=")
		env[name] = value
	}
	stdout, stderr := &cappedOutput{cancel: cancelProcess}, &cappedOutput{cancel: cancelProcess}
	run, err := runExternalCommand(processCtx, cwd, command, env, mode, strings.NewReader(task), stdout, stderr)
	var unavailable unavailableError
	if errors.As(err, &unavailable) {
		return "", fmt.Errorf("subagent: external agent %q unavailable: %w", name, unavailable.error)
	}
	if err != nil {
		return "", err
	}
	status, statusErr, cleanupErr, waitErr := run.status, run.statusErr, run.cleanupErr, run.waitErr
	if cleanupErr != nil && !errors.Is(cleanupErr, os.ErrProcessDone) {
		return "", fmt.Errorf("subagent: external agent %q cleanup failed: %w", name, cleanupErr)
	}
	if stdout.exceeded.Load() {
		return "", fmt.Errorf("subagent: external agent %q stdout exceeded the %d-byte limit", name, externalOutputLimit)
	}
	if stderr.exceeded.Load() {
		return "", fmt.Errorf("subagent: external agent %q stderr exceeded the %d-byte limit", name, externalOutputLimit)
	}
	if statusErr != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("subagent: external agent %q stopped: %w", name, ctx.Err())
		}
		if errors.Is(timeoutCtx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("subagent: external agent %q did not finish within %s", name, externalTimeout)
		}
		return "", fmt.Errorf("subagent: external agent %q lost its exit status: %w", name, errors.Join(statusErr, waitErr))
	}
	if status != 0 {
		// CLIs like claude -p print their failure explanation on stdout.
		detail := excerpt(stderr.String())
		if detail == "" {
			detail = excerpt(stdout.String())
		}
		return "", fmt.Errorf("subagent: external agent %q failed with status %d: %s", name, status, detail)
	}
	return stdout.String(), nil
}

// externalRun is what running an external CLI reports: the command's own exit
// status (statusErr when it never reported one), the descendant cleanup, and
// Wait.
type externalRun struct {
	status                         int
	statusErr, cleanupErr, waitErr error
}

// unavailableError marks a host that cannot contain an external CLI's
// descendants, so it is never started.
type unavailableError struct{ error }

// excerpt bounds a child's stderr so a crashing CLI cannot flood the model
// context with a megabyte-scale traceback.
func excerpt(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > 4096 {
		text = strings.ToValidUTF8(text[:4096], "") + " [truncated]"
	}
	return text
}

func runChild(ctx context.Context, parent extensions.Context, injected engine.StreamFn, native agent.NativeSession, policy *permissions.Policy, mode sandbox.Mode, task subagentTask, step func(string)) (string, error) {
	role := archetypes[task.Agent]
	options, err := childOptions(parent.ModelRegistry(), injected, agent.AgentSessionOptions{})
	if err != nil {
		return "", err
	}
	model := parent.Model()
	if task.Model != "" {
		provider, id, _ := strings.Cut(task.Model, "/")
		registry := parent.ModelRegistry()
		if registry == nil {
			return "", fmt.Errorf("subagent: parent has no model registry")
		}
		chosen, found := registry.Find(provider, id)
		if !found {
			return "", fmt.Errorf("subagent: model %q is not available", task.Model)
		}
		model = &chosen
	}
	if model == nil {
		return "", fmt.Errorf("subagent: parent has no model")
	}
	settings, err := config.NewSettingsManager(parent.CWD(), config.WithGlobalDocument(&document.Memory{}), config.WithProjectTrusted(false))
	if err != nil {
		return "", err
	}
	manager, err := childSession(parent.CWD(), parent.SessionManager(), task.Context == "fork")
	if err != nil {
		return "", err
	}
	prompt := "You are the " + task.Agent + " subagent. " + role.prompt
	tools := restrictTools(role.tools, task.Tools)
	var extensionRegistry *extensions.Registry
	// ponytail: children inherit permissions only, never memory; add explicit
	// child plugin selection when callers need cross-agent memory access.
	if policy != nil {
		extensionRegistry = extensions.NewRegistry(parent.CWD())
		if err := extensionRegistry.Register("builtin:permissions", permissions.Extension(policy, nil, parent)); err != nil {
			return "", err
		}
	}
	options.CWD, options.Model = parent.CWD(), model
	options.ThinkingLevel, options.Tools = task.Thinking, tools
	options.SessionManager, options.Settings = manager, settings
	options.Resources = &agent.Resources{SystemPrompt: &prompt}
	options.ExtensionRegistry, options.Native = extensionRegistry, native
	options.ToolOptions = permissionnative.ToolOptions(mode, parent.CWD(), "")
	result, err := agent.NewAgentSession(options)
	if err != nil {
		return "", err
	}
	defer result.Session.Dispose()
	defer result.Session.Subscribe(func(event any) {
		if call, ok := event.(engine.ToolExecutionStartEvent); ok {
			step(Step(task.Agent, call.ToolName, call.Args))
		}
	})()
	if err := result.Session.PromptSync(ctx, strings.TrimSpace(task.Task)); err != nil {
		return "", err
	}
	state := result.Session.State()
	if len(state.Messages) > 0 {
		if assistant, ok := state.Messages[len(state.Messages)-1].(*ai.AssistantMessage); ok &&
			(assistant.StopReason == ai.StopReasonError || assistant.StopReason == ai.StopReasonAborted) {
			failure := string(assistant.StopReason)
			if assistant.ErrorMessage != nil && strings.TrimSpace(*assistant.ErrorMessage) != "" {
				failure = *assistant.ErrorMessage
			}
			return "", fmt.Errorf("subagent: child failed: %s", failure)
		}
	}
	text := result.Session.GetLastAssistantText()
	if text == nil {
		return "", fmt.Errorf("subagent: child returned no final text")
	}
	return *text, nil
}

// Step is the line that tells of a child's tool call.
func Step(agent, tool string, args map[string]any) string {
	return strings.TrimSpace(agent + " · " + tool + " " + Target(args))
}

// Target is what a tool call works on, on one short line.
func Target(args map[string]any) string {
	for _, key := range []string{"path", "command", "pattern", "query", "url"} {
		if value, _ := args[key].(string); strings.TrimSpace(value) != "" {
			line, _, _ := strings.Cut(strings.TrimSpace(value), "\n")
			if runes := []rune(line); len(runes) > 80 {
				line = string(runes[:80]) + "…"
			}
			return line
		}
	}
	return ""
}

// childSession forks the parent's branch in memory, cut before the newest
// assistant message while it has a call without a result: the in-flight
// subagent call, which a provider would reject unanswered.
func childSession(cwd string, parent extensions.ReadonlySessionManager, fork bool) (*sessionstore.SessionManager, error) {
	if !fork {
		return sessionstore.InMemory(cwd)
	}
	previewer, ok := parent.(interface {
		BranchPreview() (*sessionstore.SessionManager, error)
	})
	if !ok {
		return nil, fmt.Errorf("subagent: fork needs the parent session branch")
	}
	child, err := previewer.BranchPreview()
	if err != nil {
		return nil, err
	}
	branch := child.GetBranch()
	answered := map[string]bool{}
	for index := len(branch) - 1; index >= 0; index-- {
		message, _ := ai.UnmarshalMessage(branch[index].Message)
		switch typed := message.(type) {
		case *ai.ToolResultMessage:
			answered[typed.ToolCallID] = true
		case *ai.AssistantMessage:
			for _, block := range typed.Content {
				if call, ok := block.(*ai.ToolCall); ok && !answered[call.ID] && branch[index].ParentID != nil {
					return child, child.Branch(*branch[index].ParentID)
				}
			}
			return child, nil
		}
	}
	return child, nil
}

func restrictTools(allowed, requested []string) []string {
	if requested == nil {
		return slices.Clone(allowed)
	}
	return slices.DeleteFunc(slices.Clone(requested), func(name string) bool { return !slices.Contains(allowed, name) })
}
