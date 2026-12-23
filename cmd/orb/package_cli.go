package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/assembly"
	"github.com/OrdalieTech/orb/agent/config"
	extensionhost "github.com/OrdalieTech/orb/agent/extensions/host"
	"github.com/OrdalieTech/orb/agent/modes"
	"github.com/OrdalieTech/orb/plugins/antigravity"
	"github.com/OrdalieTech/orb/plugins/claudesessions"
	mcpcli "github.com/OrdalieTech/orb/plugins/mcp/cli"
)

// pi's package commands (install/remove/update/list/config). The self route is
// orb's own direct upgrade; see self_update.go.

type updateTarget struct {
	kind   string // "all" | "self" | "extensions" | "models"
	source string
}

type packageCommandOptions struct {
	command              string
	source               string
	updateTarget         *updateTarget
	offline              bool
	local                bool
	projectTrustOverride *bool
	help                 bool
	invalidOption        string
	invalidArgument      string
	missingOptionValue   string
	conflictingOptions   string
}

func getPackageCommandUsage(command string) string {
	switch command {
	case "install":
		return "orb install <source> [-l] [--approve|--no-approve]"
	case "remove":
		return "orb remove <source> [-l] [--approve|--no-approve]"
	case "update":
		return "orb update [target] [--self|--extensions|--models|--all] [--extension <source>] [--approve|--no-approve]"
	default:
		return "orb list [--approve|--no-approve]"
	}
}

const configCommandUsage = "orb config [-l] [--approve|--no-approve]"

const pluginsCommandUsage = "orb plugins list [--all|--json]|enable|disable [name]|set <name> <key> <json>"

func handlePluginsCommand(ctx context.Context, argv []string, streams cliStreams) (bool, int) {
	if len(argv) == 0 || argv[0] != "plugins" {
		return false, 0
	}
	if len(argv) == 2 && (argv[1] == "-h" || argv[1] == "--help") {
		_, _ = fmt.Fprintln(streams.Stdout, "Usage: "+pluginsCommandUsage)
		return true, 0
	}
	if len(argv) < 2 || argv[1] != "list" && argv[1] != "enable" && argv[1] != "disable" && argv[1] != "set" {
		_, _ = fmt.Fprintln(streams.Stderr, "Usage: "+pluginsCommandUsage)
		return true, 1
	}
	action := argv[1]
	listAll := action == "list" && len(argv) == 3 && argv[2] == "--all"
	listJSON := action == "list" && len(argv) == 3 && argv[2] == "--json"
	if action == "list" && len(argv) != 2 && !listAll && !listJSON || (action == "enable" || action == "disable") && len(argv) != 3 || action == "set" && len(argv) != 5 {
		_, _ = fmt.Fprintln(streams.Stderr, "Usage: "+pluginsCommandUsage)
		return true, 1
	}
	cwd, agentDir, err := packageCommandDirs()
	if err != nil {
		return true, reportCLIError(streams.Stderr, err)
	}
	settings, trustWarnings, err := createCommandSettingsManager(ctx, cwd, agentDir, nil, false)
	if err != nil {
		return true, reportCLIError(streams.Stderr, err)
	}
	for _, warning := range trustWarnings {
		_, _ = fmt.Fprintln(streams.Stderr, "Warning: "+warning)
	}
	// Settings that cannot be read are kept as they are: a change would only live in this process.
	unreadable := false
	for _, settingsError := range settings.DrainErrors() {
		_, _ = fmt.Fprintf(streams.Stderr, "Warning (plugins command, %s settings): %s\n", settingsError.Scope, settingsError.Err)
		unreadable = unreadable || settingsError.Scope == config.GlobalSettings
	}
	if unreadable && action != "list" {
		return true, reportCLIError(streams.Stderr, errors.New("nothing saved: Orb's settings could not be read (above)"))
	}
	if listAll {
		return true, listFullComposition(cwd, agentDir, settings, streams)
	}
	if action == "list" {
		for _, name := range assembly.Names() {
			on := assembly.Enabled(settings, name)
			if listJSON {
				if assembly.Paged(name) {
					continue
				}
				// What an app shows of a plugin: its gate, and each choice with its value.
				type choice struct {
					assembly.Choice
					Value string `json:"value"`
				}
				plugin := struct {
					Name    string   `json:"name"`
					On      bool     `json:"on"`
					About   string   `json:"about"`
					Choices []choice `json:"choices,omitempty"`
				}{name, on, assembly.Description(name), nil}
				for _, c := range assembly.Choices(name) {
					value, _ := settings.GetPluginSettings(name)[c.Key].(string)
					plugin.Choices = append(plugin.Choices, choice{c, cmp.Or(value, c.Values[0])})
				}
				line, _ := json.Marshal(plugin)
				_, _ = fmt.Fprintf(streams.Stdout, "%s\n", line)
				continue
			}
			state := "off"
			if on {
				state = "on"
			}
			_, _ = fmt.Fprintf(streams.Stdout, "%s\t%s\t%s\n", name, state, assembly.Description(name))
		}
		return true, 0
	}
	name := argv[2]
	if assembly.Description(name) == "" {
		_, _ = fmt.Fprintf(streams.Stderr, "Unknown plugin %q.\n", name)
		return true, 1
	}
	if settings.ProjectDefinesPlugin(name) {
		_, _ = fmt.Fprintf(streams.Stderr, "Warning: this project's %s/settings.json sets plugins.%s, which wins in it.\n", config.ConfigDirName, name)
	}
	if action == "set" {
		// Headless hosts configure plugins the way /plugins screens do: one key, one JSON value.
		var value any
		if err := json.Unmarshal([]byte(argv[4]), &value); err != nil {
			return true, reportCLIError(streams.Stderr, fmt.Errorf("value must be JSON: %w", err))
		}
		configured := settings.GlobalPluginSettings(name)
		if configured == nil {
			configured = map[string]any{}
		}
		configured[argv[3]] = value
		if err := assembly.Check(name, configured); err != nil {
			return true, reportCLIError(streams.Stderr, fmt.Errorf("not saved: %w", err))
		}
		settings.SetPluginSetting(name, argv[3], value)
		if errors := settings.DrainErrors(); len(errors) > 0 {
			return true, reportCLIError(streams.Stderr, errors[0])
		}
		_, _ = fmt.Fprintf(streams.Stdout, "Set %s.%s\n", name, argv[3])
		return true, 0
	}
	enabled := action == "enable"
	settings.SetPluginEnabled(name, enabled)
	if errors := settings.DrainErrors(); len(errors) > 0 {
		return true, reportCLIError(streams.Stderr, errors[0])
	}
	_, _ = fmt.Fprintf(streams.Stdout, "%s %s\n", strings.ToUpper(action[:1])+action[1:], name)
	return true, 0
}

// listFullComposition prints every assembly row plus the discovered JS
// extensions through the same Rows/Resolve and DiscoveryOptions construction
// that boot uses, so the dump cannot drift from what boots.
func listFullComposition(cwd, agentDir string, settings *config.SettingsManager, streams cliStreams) int {
	rows := assembly.Rows(assembly.Options{
		CWD: cwd, AgentDir: agentDir, Settings: settings,
		Compiled: compiledExtensionsForEnvironment(os.Getenv), MCP: true,
		ClaudeSessions: claudesessions.Management(settings, agentDir, os.Environ()),
		Antigravity:    antigravity.Management(settings, agentDir, os.Environ()),
		Mitosis:        mitosisExtension(CLIArgs{}, settings), MitosisManagement: true,
		Wake: newLocalWake(nil, agentDir),
	})
	for _, row := range assembly.Resolve(rows, settings, false) {
		state := "off"
		if row.Enabled {
			state = "on"
		}
		_, _ = fmt.Fprintf(streams.Stdout, "%s\t%s\t%s\t%s\t%s\n", row.ID, row.Source, state, row.DecidedBy, row.Description)
	}
	packageManager := agent.NewPackageManager(agent.PackageManagerOptions{CWD: cwd, AgentDir: agentDir, Settings: settings})
	packages, err := packageManager.Resolve(nil)
	if err != nil {
		// Boot treats this as fatal; an incomplete dump claiming completeness
		// would be worse than no dump.
		return reportCLIError(streams.Stderr, err)
	}
	for _, path := range extensionhost.Discover(extensionDiscoveryOptions(cwd, agentDir, false, settings, packages, nil)) {
		_, _ = fmt.Fprintf(streams.Stdout, "%s\tjs-host\ton\tdiscovered\t\n", path)
	}
	return 0
}

func printConfigCommandHelp(writer io.Writer) {
	_, _ = fmt.Fprintf(writer, `Usage:
  %s

Open the resource configuration TUI to enable or disable package resources.
Without -l, starts in global settings (~/%s/agent/settings.json).
Press Tab in the TUI to switch between global and project-local modes.

Options:
  -l, --local       Edit project overrides (%s/settings.json)
  -a, --approve     Trust project-local files for this command with -l
  -na, --no-approve Ignore project-local files for this command with -l
`, configCommandUsage, config.ConfigDirName, config.ConfigDirName)
}

func printPackageCommandHelp(writer io.Writer, command string) {
	switch command {
	case "install":
		_, _ = fmt.Fprintf(writer, `Usage:
  %s

Install a package and add it to settings.

Options:
  -l, --local       Install project-locally (%s/settings.json)
  -a, --approve     Trust project-local files for this command
  -na, --no-approve Ignore project-local files for this command

Examples:
  orb install npm:@foo/bar
  orb install git:github.com/user/repo
  orb install git:git@github.com:user/repo
  orb install https://github.com/user/repo
  orb install ssh://git@github.com/user/repo
  orb install ./local/path
`, getPackageCommandUsage("install"), config.ConfigDirName)
	case "remove":
		_, _ = fmt.Fprintf(writer, `Usage:
  %s

Remove a package and its source from settings.
Alias: orb uninstall <source> [-l]

Options:
  -l, --local       Remove from project settings (%s/settings.json)
  -a, --approve     Trust project-local files for this command
  -na, --no-approve Ignore project-local files for this command

Examples:
  orb remove npm:@foo/bar
  orb uninstall npm:@foo/bar
`, getPackageCommandUsage("remove"), config.ConfigDirName)
	case "update":
		_, _ = fmt.Fprintf(writer, `Usage:
  %s

Update orb itself, or update installed packages and model catalogs.
Alias: orb upgrade [target]

The default and --self routes replace the orb binary this process runs from with
the latest GitHub release for this platform, after verifying its sha256 checksum.
A Homebrew, Nix, or Snap install is left to its package manager; orb never
elevates.

Options:
  --self                  Update the orb binary (default)
  --extensions            Update installed packages only
  --models                Refresh model catalogs only
  --all                   Update packages, then the orb binary
  --extension <source>    Update one package only
  --offline               Skip the update instead of reaching GitHub
  -a, --approve           Trust project-local files for this command
  -na, --no-approve       Ignore project-local files for this command

Routes:
  orb update              Update the orb binary
  orb update --all        Update packages, then the orb binary
  orb update --extensions Update all installed packages
  orb update --models     Refresh model catalogs only
  orb update <source>     Update one package
  orb update orb          Alias for orb update (self works too)
`, getPackageCommandUsage("update"))
	default:
		_, _ = fmt.Fprintf(writer, `Usage:
  %s

List installed packages from user and project settings.

Options:
  -a, --approve      Trust project-local files for this command
  -na, --no-approve  Ignore project-local files for this command
`, getPackageCommandUsage("list"))
	}
}

func parsePackageCommand(args []string) *packageCommandOptions {
	if len(args) == 0 {
		return nil
	}
	rawCommand, rest := args[0], args[1:]
	command := ""
	switch rawCommand {
	case "uninstall":
		command = "remove"
	case "upgrade":
		command = "update"
	case "install", "remove", "update", "list":
		command = rawCommand
	default:
		return nil
	}

	options := &packageCommandOptions{command: command}
	updateFlags := map[string]bool{}
	var extensionFlagSource string

	setInvalidOption := func(arg string) {
		if options.invalidOption == "" {
			options.invalidOption = arg
		}
	}
	setConflict := func(message string) {
		if options.conflictingOptions == "" {
			options.conflictingOptions = message
		}
	}

	for index := 0; index < len(rest); index++ {
		arg := rest[index]
		switch {
		case arg == "-h" || arg == "--help":
			options.help = true
		case arg == "-l" || arg == "--local":
			if command == "install" || command == "remove" {
				options.local = true
			} else {
				setInvalidOption(arg)
			}
		case arg == "--self" || arg == "--extensions" || arg == "--models" || arg == "--all" || arg == "--offline":
			if command == "update" {
				updateFlags[arg] = true
			} else {
				setInvalidOption(arg)
			}
		case arg == "--approve" || arg == "-a":
			options.projectTrustOverride = boolPointer(true)
		case arg == "--no-approve" || arg == "-na":
			options.projectTrustOverride = boolPointer(false)
		case arg == "--extension":
			if command != "update" {
				setInvalidOption(arg)
				continue
			}
			if index+1 >= len(rest) || strings.HasPrefix(rest[index+1], "-") {
				if options.missingOptionValue == "" {
					options.missingOptionValue = arg
				}
			} else if extensionFlagSource != "" {
				setConflict("--extension can only be provided once")
				index++
			} else {
				extensionFlagSource = rest[index+1]
				index++
			}
		case strings.HasPrefix(arg, "-"):
			setInvalidOption(arg)
		default:
			if options.source == "" {
				options.source = arg
			} else if options.invalidArgument == "" {
				options.invalidArgument = arg
			}
		}
	}

	if command == "update" {
		selfFlag, extensionsFlag, modelsFlag, allFlag := updateFlags["--self"], updateFlags["--extensions"], updateFlags["--models"], updateFlags["--all"]
		if allFlag && (selfFlag || extensionsFlag || modelsFlag || extensionFlagSource != "") {
			setConflict("--all cannot be combined with --self, --extensions, --models, or --extension")
		}
		if allFlag && options.source != "" {
			setConflict("--all cannot be combined with a positional source")
		}
		switch {
		case modelsFlag:
			if selfFlag || extensionsFlag || allFlag || extensionFlagSource != "" {
				setConflict("--models cannot be combined with --self, --extensions, --all, or --extension")
			}
			if options.source != "" {
				setConflict("--models cannot be combined with a positional source")
			}
			options.updateTarget = &updateTarget{kind: "models"}
		case extensionFlagSource != "":
			if selfFlag || extensionsFlag || allFlag {
				setConflict("--extension cannot be combined with --self, --extensions, or --all")
			}
			if options.source != "" {
				setConflict("--extension cannot be combined with a positional source")
			}
			options.updateTarget = &updateTarget{kind: "extensions", source: extensionFlagSource}
		case options.source != "":
			if options.source == "self" || options.source == "orb" {
				if extensionsFlag {
					options.updateTarget = &updateTarget{kind: "all"}
				} else {
					options.updateTarget = &updateTarget{kind: "self"}
				}
			} else {
				if extensionsFlag || selfFlag || allFlag {
					setConflict("positional update targets cannot be combined with --self, --extensions, or --all")
				}
				options.updateTarget = &updateTarget{kind: "extensions", source: options.source}
			}
		case allFlag:
			options.updateTarget = &updateTarget{kind: "all"}
		case selfFlag && extensionsFlag:
			options.updateTarget = &updateTarget{kind: "all"}
		case selfFlag:
			options.updateTarget = &updateTarget{kind: "self"}
		case extensionsFlag:
			options.updateTarget = &updateTarget{kind: "extensions"}
		default:
			options.updateTarget = &updateTarget{kind: "self"}
		}
		// --offline only means anything to the release check the self route makes.
		if updateFlags["--offline"] {
			if options.updateTarget.kind == "self" {
				options.offline = true
			} else {
				setInvalidOption("--offline")
			}
		}
	}
	return options
}

func boolPointer(value bool) *bool { return &value }

func reportPackageSettingsErrors(stderr io.Writer, settings *config.SettingsManager, commandContext string) {
	for _, settingsError := range settings.DrainErrors() {
		_, _ = fmt.Fprintf(stderr, "Warning (%s, %s settings): %s\n", commandContext, settingsError.Scope, settingsError.Err)
	}
}

// createCommandSettingsManager resolves project trust for a package command:
// saved-trust-only for update, otherwise the full trust flow (headless — no
// prompt, no project_trust extensions yet).
func createCommandSettingsManager(ctx context.Context, cwd, agentDir string, projectTrustOverride *bool, useSavedProjectTrustOnly bool) (*config.SettingsManager, []string, error) {
	settings, err := stateFromContext(ctx).Settings(cwd, agentDir, config.WithProjectTrusted(false))
	if err != nil {
		return nil, nil, err
	}
	trustStore, err := stateFromContext(ctx).Trust(agentDir)
	if err != nil {
		return nil, nil, err
	}
	if useSavedProjectTrustOnly {
		trusted := false
		if projectTrustOverride != nil {
			trusted = *projectTrustOverride
		} else if decision, err := trustStore.Get(cwd); err != nil {
			return nil, nil, err
		} else if decision != nil {
			trusted = *decision
		}
		settings.SetProjectTrusted(trusted)
		return settings, nil, nil
	}
	// The pre-trust extension set loads here too, so a project_trust handler
	// decides package commands exactly as it decides a session, and its
	// warnings are printed.
	trust, err := resolveStartupProjectTrust(ctx, cwd, agentDir, CLIArgs{ProjectTrusted: projectTrustOverride, native: stateFromContext(ctx)}, settings)
	if err != nil {
		return nil, nil, err
	}
	warnings := make([]string, 0, len(trust.Diagnostics))
	for _, diagnostic := range trust.Diagnostics {
		warnings = append(warnings, startupDiagnosticText(diagnostic))
	}
	return settings, warnings, nil
}

func handleConfigCommand(ctx context.Context, argv []string, streams cliStreams, dependencies cliDependencies) (bool, int) {
	if len(argv) == 0 || argv[0] != "config" {
		return false, 0
	}
	rest := argv[1:]
	for _, arg := range rest {
		if arg == "-h" || arg == "--help" {
			printConfigCommandHelp(streams.Stdout)
			return true, 0
		}
	}
	local := false
	var projectTrustOverride *bool
	for _, arg := range rest {
		switch {
		case arg == "-l" || arg == "--local":
			local = true
		case arg == "-a" || arg == "--approve":
			projectTrustOverride = boolPointer(true)
		case arg == "-na" || arg == "--no-approve":
			projectTrustOverride = boolPointer(false)
		case strings.HasPrefix(arg, "-"):
			_, _ = fmt.Fprintf(streams.Stderr, "Unknown option %s for \"config\".\n", arg)
			_, _ = fmt.Fprintf(streams.Stderr, "Use \"orb --help\" or \"%s\".\n", configCommandUsage)
			return true, 1
		default:
			_, _ = fmt.Fprintf(streams.Stderr, "Unexpected argument %s.\n", arg)
			_, _ = fmt.Fprintf(streams.Stderr, "Usage: %s\n", configCommandUsage)
			return true, 1
		}
	}

	cwd, agentDir, err := packageCommandDirs()
	if err != nil {
		return true, reportCLIError(streams.Stderr, err)
	}
	settings, trustWarnings, err := createCommandSettingsManager(ctx, cwd, agentDir, projectTrustOverride, false)
	if err != nil {
		return true, reportCLIError(streams.Stderr, err)
	}
	if local && !settings.IsProjectTrusted() {
		_, _ = fmt.Fprintln(streams.Stderr, "Project is not trusted. Use --approve to modify local resource config.")
		return true, 1
	}
	for _, warning := range trustWarnings {
		_, _ = fmt.Fprintln(streams.Stderr, "Warning: "+warning)
	}
	reportPackageSettingsErrors(streams.Stderr, settings, "config command")
	if !streams.StdinTTY || !streams.StdoutTTY {
		_, _ = fmt.Fprintln(streams.Stderr, "Error: orb config requires an interactive terminal (stdin and stdout must be TTYs).")
		return true, 1
	}

	globalSettings, err := stateFromContext(ctx).Settings(cwd, agentDir, config.WithProjectTrusted(false))
	if err != nil {
		return true, reportCLIError(streams.Stderr, err)
	}
	globalResolved, err := agent.NewPackageManager(agent.PackageManagerOptions{
		CWD: cwd, AgentDir: agentDir, Settings: globalSettings,
	}).Resolve(nil)
	if err != nil {
		return true, reportCLIError(streams.Stderr, err)
	}
	projectResolved := globalResolved
	if settings.IsProjectTrusted() {
		projectResolved, err = agent.NewPackageManager(agent.PackageManagerOptions{
			CWD: cwd, AgentDir: agentDir, Settings: settings,
		}).Resolve(nil)
		if err != nil {
			return true, reportCLIError(streams.Stderr, err)
		}
	}
	writeScope := modes.ConfigWriteGlobal
	if local {
		writeScope = modes.ConfigWriteProject
	}
	if err := dependencies.runConfig(ctx, modes.ConfigSelectorOptions{
		ResolvedPaths:   modes.ScopedResolvedPaths{Global: globalResolved, Project: projectResolved},
		SettingsManager: settings,
		CWD:             cwd, AgentDir: agentDir,
		WriteScope: writeScope, ProjectModeAvailable: settings.IsProjectTrusted(),
	}); err != nil {
		return true, reportCLIError(streams.Stderr, err)
	}
	return true, 0
}

func packageCommandDirs() (cwd, agentDir string, err error) {
	cwd, err = os.Getwd()
	if err != nil {
		return "", "", err
	}
	agentDir, err = config.GetAgentDir()
	if err != nil {
		return "", "", err
	}
	return cwd, agentDir, nil
}

// handleMCPCommand runs `orb mcp`, trusting a project as this state records.
func handleMCPCommand(ctx context.Context, argv []string, streams cliStreams) (bool, int) {
	if len(argv) == 0 || argv[0] != "mcp" {
		return false, 0
	}
	trusted := func(cwd, agentDir string) bool {
		store, err := stateFromContext(ctx).Trust(agentDir)
		if err != nil {
			return false
		}
		decision, err := store.Get(cwd)
		return err == nil && decision != nil && *decision
	}
	return true, mcpcli.Run(ctx, argv[1:], mcpcli.IO{Stdin: streams.Stdin, Stdout: streams.Stdout, Stderr: streams.Stderr, StdinTTY: streams.StdinTTY}, packageCommandDirs, trusted)
}

func handlePackageCommand(ctx context.Context, argv []string, streams cliStreams, dependencies cliDependencies) (bool, int) {
	options := parsePackageCommand(argv)
	if options == nil {
		return false, 0
	}

	if options.help {
		printPackageCommandHelp(streams.Stdout, options.command)
		return true, 0
	}
	if options.invalidOption != "" {
		_, _ = fmt.Fprintf(streams.Stderr, "Unknown option %s for %q.\n", options.invalidOption, options.command)
		_, _ = fmt.Fprintf(streams.Stderr, "Use \"orb --help\" or %q.\n", getPackageCommandUsage(options.command))
		return true, 1
	}
	usageError := func(message string) (bool, int) {
		_, _ = fmt.Fprintln(streams.Stderr, message)
		_, _ = fmt.Fprintf(streams.Stderr, "Usage: %s\n", getPackageCommandUsage(options.command))
		return true, 1
	}
	switch {
	case options.missingOptionValue != "":
		return usageError("Missing value for " + options.missingOptionValue + ".")
	case options.invalidArgument != "":
		return usageError("Unexpected argument " + options.invalidArgument + ".")
	case options.conflictingOptions != "":
		return usageError("Error: " + options.conflictingOptions)
	case (options.command == "install" || options.command == "remove") && options.source == "":
		return usageError("Missing " + options.command + " source.")
	}

	if options.command == "update" && options.updateTarget != nil && options.updateTarget.kind == "models" {
		agentDir, err := migrateStartupAuth()
		if err == nil {
			err = dependencies.refreshModels(context.WithValue(ctx, forceRefreshKey{}, true), agentDir)
		}
		if err == nil && stateFromContext(ctx) != nil {
			err = refreshAccountModels(ctx, agentDir)
		}
		if err != nil {
			return true, reportCLIError(streams.Stderr, err)
		}
		_, _ = fmt.Fprintln(streams.Stdout, "Model catalogs refreshed")
		return true, 0
	}
	// A self-only update touches neither settings nor packages, so it skips the
	// project-trust and package-manager setup below entirely.
	if options.command == "update" && options.updateTarget != nil && options.updateTarget.kind == "self" {
		return true, dependencies.selfUpdate(ctx, streams.Stdout, packageUpdateOffline(options.offline), streams.StdoutTTY)
	}

	cwd, agentDir, err := packageCommandDirs()
	if err != nil {
		return true, reportCLIError(streams.Stderr, err)
	}
	writesProjectPackageConfig := (options.command == "install" || options.command == "remove") && options.local
	settings, trustWarnings, err := createCommandSettingsManager(ctx, cwd, agentDir, options.projectTrustOverride, options.command == "update")
	if err != nil {
		return true, reportCLIError(streams.Stderr, err)
	}
	if !settings.IsProjectTrusted() && writesProjectPackageConfig {
		_, _ = fmt.Fprintln(streams.Stderr, "Project is not trusted. Use --approve to modify local package config.")
		return true, 1
	}
	for _, warning := range trustWarnings {
		_, _ = fmt.Fprintln(streams.Stderr, "Warning: "+warning)
	}
	reportPackageSettingsErrors(streams.Stderr, settings, "package command")

	packageManager := agent.NewPackageManager(agent.PackageManagerOptions{CWD: cwd, AgentDir: agentDir, Settings: settings})
	packageManager.SetProgressCallback(func(event agent.ProgressEvent) {
		if event.Type == "start" {
			_, _ = fmt.Fprintln(streams.Stdout, event.Message)
		}
	})

	switch options.command {
	case "install":
		if err := packageManager.InstallAndPersist(options.source, options.local); err != nil {
			return true, reportCLIError(streams.Stderr, err)
		}
		_, _ = fmt.Fprintln(streams.Stdout, "Installed "+options.source)
		return true, 0

	case "remove":
		removed, err := packageManager.RemoveAndPersist(options.source, options.local)
		if err != nil {
			return true, reportCLIError(streams.Stderr, err)
		}
		if !removed {
			_, _ = fmt.Fprintln(streams.Stderr, "No matching package found for "+options.source)
			return true, 1
		}
		_, _ = fmt.Fprintln(streams.Stdout, "Removed "+options.source)
		return true, 0

	case "list":
		configuredPackages := packageManager.ListConfiguredPackages()
		if len(configuredPackages) == 0 {
			_, _ = fmt.Fprintln(streams.Stdout, "No packages installed.")
			return true, 0
		}
		printed := false
		for _, scope := range [][2]string{{"user", "User packages:"}, {"project", "Project packages:"}} {
			headed := false
			for _, pkg := range configuredPackages {
				if pkg.Scope != scope[0] {
					continue
				}
				if !headed {
					if printed {
						_, _ = fmt.Fprintln(streams.Stdout)
					}
					_, _ = fmt.Fprintln(streams.Stdout, scope[1])
					headed, printed = true, true
				}
				display := pkg.Source
				if pkg.Filtered {
					display += " (filtered)"
				}
				_, _ = fmt.Fprintln(streams.Stdout, "  "+display)
				if pkg.InstalledPath != "" {
					_, _ = fmt.Fprintln(streams.Stdout, "    "+pkg.InstalledPath)
				}
			}
		}
		return true, 0

	default: // update
		target := options.updateTarget
		if target.kind == "all" || target.kind == "extensions" {
			updates, err := packageManager.UpdateWithResults(target.source)
			if err != nil {
				return true, reportCLIError(streams.Stderr, err)
			}
			printUpdatedPackages(streams.Stdout, updates)
		}
		if target.kind == "all" {
			return true, dependencies.selfUpdate(ctx, streams.Stdout, packageUpdateOffline(options.offline), streams.StdoutTTY)
		}
		return true, 0
	}
}

func packageUpdateOffline(explicit bool) bool {
	if explicit {
		return true
	}
	value := strings.ToLower(strings.TrimSpace(os.Getenv("ORB_OFFLINE")))
	return value == "1" || value == "true" || value == "yes"
}

func printUpdatedPackages(writer io.Writer, updates []agent.PackageVersionUpdate) {
	if len(updates) == 0 {
		_, _ = fmt.Fprintln(writer, "All packages up to date.")
		return
	}
	for _, update := range updates {
		_, _ = fmt.Fprintln(writer, formatPackageUpdate(update))
	}
}

func formatPackageUpdate(update agent.PackageVersionUpdate) string {
	return fmt.Sprintf("%s %s -> %s", update.DisplayName, displayPackageRevision(update.Type, update.CurrentVersion), displayPackageRevision(update.Type, update.LatestVersion))
}

func displayPackageRevision(packageType, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "(not installed)"
	}
	if packageType == "npm" {
		return displayVersion(value)
	}
	if len(value) > 12 {
		return value[:12]
	}
	return value
}

func displayVersion(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "v") {
		return value
	}
	return "v" + value
}
