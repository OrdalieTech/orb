package assembly

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/plugins/activity"
	"github.com/OrdalieTech/orb/plugins/jobs"
	memorysdk "github.com/OrdalieTech/orb/plugins/memory"
	"github.com/OrdalieTech/orb/plugins/permissions"
	"github.com/OrdalieTech/orb/plugins/persistent"
	"github.com/OrdalieTech/orb/plugins/questions"
	"github.com/OrdalieTech/orb/plugins/questions/panel"
	"github.com/OrdalieTech/orb/plugins/subagents"
	"github.com/OrdalieTech/orb/plugins/tasks"
	"github.com/OrdalieTech/orb/plugins/titles"
	"github.com/OrdalieTech/orb/plugins/usage"
	"github.com/OrdalieTech/orb/plugins/usage/footer"
	"github.com/OrdalieTech/orb/plugins/wake"
	"github.com/OrdalieTech/orb/plugins/websearch"
)

// CatalogOptions supplies explicit runtime seams so bundled plugins remain instance-scoped.
type CatalogOptions struct {
	UsageCache *usage.Cache
	// NativeUsage reads the plan limits of providers whose own CLI reports them.
	NativeUsage map[string]usage.Reader
	// Accounts is host-supplied: provider-usage switches accounts through it.
	Accounts      usage.Accounts
	Memory        memorysdk.Store
	OnMemoryWrite func()
	Mitosis       extensions.Factory
	StreamFn      engine.StreamFn
	// NativeSession lets child agents run on the models a native session executor runs.
	NativeSession agent.NativeSession
	HTTPClient    *http.Client
	Settings      *config.SettingsManager
	Policy        *permissions.Policy
	AgentDir      string
	// ClaudeSessions is host-supplied: it runs processes the SDK layer never owns.
	ClaudeSessions extensions.Factory
	// Antigravity is host-supplied: drives the unmodified official `agy acp` binary.
	Antigravity extensions.Factory
	// Bash builds the host's bash tool, which background jobs run through.
	Bash jobs.Bash
	// Wake is the host's scheduler, which the host advances; on, it also holds
	// asks no UI can answer.
	Wake *wake.Scheduler
}

var names = []string{"tasks", "titles", "questions", "websearch", "subagents", "jobs", "activity", "permissions", "memory", "claude-sessions", "antigravity", "provider-usage", "mitosis", "wake", "persistent"}

var descriptions = map[string]string{
	"activity":        "Compact, expandable statuses for agents and background processes",
	"antigravity":     "Google Antigravity sessions (Gemini 4 Neon/Carbon/Hydrogen) via official agy acp",
	"questions":       "Ask the user questions with choices and custom answers",
	"mitosis":         "Pair devices, share Orb conversations, and let agents talk across them",
	"tasks":           "Live session task list and todo tool",
	"titles":          "Name each session after its first exchange",
	"websearch":       "Web search and readable page fetching",
	"subagents":       "Single or parallel child agents, including configured external CLIs",
	"jobs":            "Background bash jobs that report when they end, monitored output, stop_job",
	"permissions":     "Tool-call permissions, explicit approvals and optional audit mode",
	"persistent":      "Autonomous multi-round persistent mode with budgets and operator verify gate",
	"wake":            "Wake yourself later, once or on a schedule, and hold approvals until the user answers",
	"memory":          "OptChat summary tree and curated user profile with one unified memory tool",
	"claude-sessions": "Claude models and accounts through Claude Code and the official Agent SDK",
	"provider-usage":  "The provider in use and its remaining quota in the footer, quotas in Providers",
}

// Choice is a plugin setting that takes one of a few values, its default first: the CLI checks
// and every app offers the same ones.
type Choice struct {
	Key    string   `json:"key"`
	Values []string `json:"values"`
}

var choices = map[string][]Choice{
	"permissions": {{"mode", []string{"auto", "enforce", "log"}}},
}

// Names returns the stable first-party plugin order.
func Names() []string { return append([]string(nil), names...) }

// Description returns the one-line description used by the CLI and TUI.
func Description(name string) string { return descriptions[name] }

// Paged reports a plugin managed from a page of its own (Mitosis's, the providers' quotas) rather
// than from the plugin list.
func Paged(name string) bool {
	return name == "mitosis" || name == "provider-usage"
}

// DefaultOn reports whether a catalog plugin is on by default when its host supplies what it needs.
func DefaultOn(name string) bool { return name == "wake" }

// Enabled reports whether a catalog plugin is effectively on in settings, falling back to DefaultOn.
func Enabled(settings *config.SettingsManager, name string) bool {
	if settings != nil {
		if on, set := settings.GetPlugins()[name]; set {
			return on
		}
	}
	return DefaultOn(name)
}

// Choices returns the plugin's settings that take one of a few values.
func Choices(name string) []Choice { return choices[name] }

// Check says what is wrong with a plugin's settings before they are saved: no Orb starts on
// permissions it cannot read, and a plugin that cannot read its own does not load.
func Check(name string, configured map[string]any) error {
	if value, set := configured["enabled"]; set {
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%s.enabled is true or false", name)
		}
	}
	for _, c := range choices[name] {
		if value, set := configured[c.Key]; set {
			if text, _ := value.(string); !slices.Contains(c.Values, text) {
				return fmt.Errorf("%s.%s is one of %s", name, c.Key, strings.Join(c.Values, ", "))
			}
		}
	}
	var err error
	switch name {
	case "permissions":
		_, err = permissions.FromSettings(configured)
	case "persistent":
		_, err = persistent.FromSettings(configured)
	case "subagents":
		_, err = subagents.ParseExternalEntries(configured)
	}
	return err
}

// Catalog returns fresh extension factories for embedders to select per instance.
func Catalog(options CatalogOptions) map[string]extensions.Factory {
	policy, inheritPolicy := options.Policy, options.Policy
	if policy == nil && options.Settings != nil && options.Settings.GetPlugins()["permissions"] {
		var err error
		policy, err = permissions.FromSettings(options.Settings.GetPluginSettings("permissions"))
		if err != nil {
			policy = &permissions.Policy{Mode: "enforce", Guards: []func(context.Context, permissions.ToolCallInfo) string{func(context.Context, permissions.ToolCallInfo) string { return err.Error() }}}
		}
		inheritPolicy = policy
	}
	if policy == nil {
		policy = &permissions.Policy{}
	}
	wakeRow := func(extensions.API) error {
		return fmt.Errorf("wake requires a host that advances it (orb chat, an SDK host)")
	}
	if options.Wake != nil {
		wakeRow = options.Wake.Extension()
		if Enabled(options.Settings, "wake") {
			policy.Defer = options.Wake
		}
	}
	if options.Mitosis == nil {
		options.Mitosis = func(extensions.API) error { return fmt.Errorf("mitosis requires host assembly") }
	}
	if options.ClaudeSessions == nil {
		options.ClaudeSessions = func(extensions.API) error { return fmt.Errorf("claude sessions require host assembly") }
	}
	if options.Antigravity == nil {
		options.Antigravity = func(extensions.API) error { return fmt.Errorf("antigravity requires host assembly") }
	}
	return map[string]extensions.Factory{
		"mitosis": options.Mitosis, "claude-sessions": options.ClaudeSessions, "antigravity": options.Antigravity,
		"questions":      questions.Extension(questions.Draw{Panel: panel.Draw, Text: text}),
		"tasks":          tasks.Extension(tasks.Draw{Widget: newTaskWidget, Text: text}),
		"titles":         titles.Extension(),
		"websearch":      websearch.Extension(options.HTTPClient),
		"subagents":      subagents.Extension(options.StreamFn, inheritPolicy, options.Settings, options.NativeSession),
		"jobs":           jobs.Extension(options.Bash),
		"activity":       activity.Extension(newActivityView),
		"permissions":    permissions.Extension(policy, options.Settings, nil),
		"persistent":     persistent.Extension(persistent.Options{Bash: persistent.Bash(options.Bash), Settings: options.Settings}),
		"memory":         memoryExtension(options),
		"wake":           wakeRow,
		"provider-usage": footer.Extension(usage.Client{HTTPClient: options.HTTPClient, Cache: options.UsageCache, Native: options.NativeUsage}, options.Accounts),
	}
}

// Control registers /plugins independently of the default-off plugin catalog.
// cwd and agentDir feed the in-window package installer; empty values disable
// it (SDK embedders composing their own assemblies).
func Control(cwd, agentDir string, settings *config.SettingsManager) extensions.Factory {
	return func(api extensions.API) error {
		api.RegisterCommand("plugins", extensions.Command{
			SettingsLabel: "Plugins",
			Description:   "Enable or disable bundled plugins",
			Handler: func(ctx context.Context, _ string, command extensions.CommandContext) error {
				if !command.HasUI() {
					return fmt.Errorf("/plugins requires interactive mode")
				}
				if command.Mode() == extensions.ModeTUI {
					return pluginsWindow(ctx, command, cwd, agentDir, settings)
				}
				return legacyPluginsSelect(ctx, command, settings)
			},
		})
		return nil
	}
}
