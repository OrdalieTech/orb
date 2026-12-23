package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/modes"
	"github.com/OrdalieTech/orb/agent/rpc"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/agent/session/exporthtml"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/auth/oauth"
	aimodels "github.com/OrdalieTech/orb/ai/models"
	"github.com/OrdalieTech/orb/chat"
	"github.com/OrdalieTech/orb/chat/gateway"
	"github.com/OrdalieTech/orb/chat/platforms"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/internal/jstrim"
	"github.com/OrdalieTech/orb/internal/mermaid"
	"github.com/OrdalieTech/orb/internal/semver"
	"github.com/OrdalieTech/orb/internal/toolenv"
	"github.com/OrdalieTech/orb/platforms/native"
	"github.com/OrdalieTech/orb/platforms/native/sandbox"
	"github.com/OrdalieTech/orb/platforms/native/selfupdate"
	"github.com/OrdalieTech/orb/platforms/native/teamenv"
	"github.com/OrdalieTech/orb/plugins/claudesessions"
	"github.com/OrdalieTech/orb/plugins/usage"
	"golang.org/x/term"
)

// version is injected by goreleaser ldflags at release time. The unstamped
// default deliberately carries no number so a dev build can never masquerade
// as an older (or newer) release.
var version = "dev"

const (
	upstreamVersion     = "1.8.0"
	upstreamCommit      = "867444aa64f64a5dd69efe74a620530fa5fd37ea"
	latestReleaseURL    = selfupdate.LatestReleaseURL
	versionCheckTimeout = 10 * time.Second
)

type cliStreams struct {
	Stdin     io.Reader
	Stdout    io.Writer
	Stderr    io.Writer
	StdinTTY  bool
	StdoutTTY bool
	StderrTTY bool
	// CWD overrides os.Getwd() for in-process invocations (e.g. iOS standalone app).
	CWD string
	// Ephemeral marks an in-process host.launch RPC session without touching process env.
	Ephemeral bool
}

func cliWorkingDir(streams cliStreams) (string, error) {
	if streams.CWD != "" {
		return streams.CWD, nil
	}
	return os.Getwd()
}

type cliDependencies struct {
	createRuntime           func(string, CLIArgs, engine.AgentMessages) (runtimeInputs, error)
	runAuth                 func(context.Context, CLIArgs, cliStreams) int
	runConfig               func(context.Context, modes.ConfigSelectorOptions) error
	loadModels              func(string) (*config.ModelRegistry, error)
	refreshModels           func(context.Context, string) error
	runInteractive          func(context.Context, *agent.SessionRuntime, modes.InteractiveModeOptions) int
	selectSession           SessionSelector
	selectMissingSessionCWD func(context.Context, *agent.MissingSessionCWDError) (agent.MissingSessionCWDChoice, error)
	runRPCFixture           func(context.Context, CLIArgs, cliStreams, string) (handled bool, code int)
	selfUpdate              func(context.Context, io.Writer, bool, bool) int
}

func init() {
	if runtime.GOOS == "darwin" {
		scrubDisabledMallocStackLogging()
	}
}

func scrubDisabledMallocStackLogging() {
	// ponytail: one early scrub covers every child without changing deliberate logging.
	for _, entry := range os.Environ() {
		name, value, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "MallocStackLogging") && (value == "" || value == "0") {
			_ = os.Unsetenv(name)
		}
	}
}

func main() {
	// Collect at half the live heap's growth rather than all of it: a session's
	// heap is mostly its own bytes, which a collection does not scan, and several
	// Orbs run side by side.
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	if len(os.Args) > 1 && os.Args[1] == "__sandbox" {
		os.Exit(runSandboxChild())
	}
	if len(os.Args) == 2 && os.Args[1] == "mermaid" {
		os.Exit(runMermaid(os.Stdin, os.Stdout))
	}
	if len(os.Args) == 4 && os.Args[1] == "chat" && os.Args[2] == "connect" {
		os.Exit(runChatConnect(os.Args[3], os.Stdin, os.Stdout))
	}
	if err := teamenv.LoadSecrets(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "Error: "+err.Error())
		os.Exit(1)
	}
	if os.Getenv(toolenv.Allow) != "" {
		teamenv.Hide()
	}
	setEntryIdentity()
	os.Exit(runNativeCLI(context.Background(), os.Args[1:], cliStreams{
		Stdin:     os.Stdin,
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
		StdinTTY:  isTerminalFile(os.Stdin),
		StdoutTTY: isTerminalFile(os.Stdout),
		StderrTTY: isTerminalFile(os.Stderr),
	}))
}

// Process markers belong to CLI entry, never to an embedded SDK instance.
func setEntryIdentity() {
	_ = os.Setenv("AI_AGENT", "orb")
	_ = os.Setenv("ORB_CODING_AGENT", "true")
	_ = os.Unsetenv("PI_CODING_AGENT")
	if os.Getenv("HERDR_AGENT") == "pi" {
		_ = os.Unsetenv("HERDR_AGENT")
	}
}

// runMermaid draws the Mermaid diagram on stdin as the TUI shows it, Unicode text, for clients
// with no renderer of their own (the Android app); nothing drawable exits 1. It opens no state.
func runMermaid(in io.Reader, out io.Writer) int {
	src, err := io.ReadAll(io.LimitReader(in, 1<<20))
	art := mermaid.Render(string(src))
	if err != nil || art == nil {
		return 1
	}
	_, _ = io.WriteString(out, strings.Join(art.Plain, "\n")+"\n")
	return 0
}

func runSandboxChild() int {
	// Landlock and no_new_privs bind to the calling OS thread; without this
	// pin the goroutine could migrate and exec from an unrestricted thread.
	runtime.LockOSThread()
	if err := sandbox.SelfRestrict(sandbox.Mode(os.Getenv(sandbox.EnvMode)), os.Getenv(sandbox.EnvRoot)); err != nil { //nolint:staticcheck // SelfRestrict can succeed on Linux; Darwin always refuses this entry point.
		_, _ = fmt.Fprintln(os.Stderr, err)
		return 126
	}
	shell := os.Getenv(sandbox.EnvShell)
	if shell == "" {
		shell = "/bin/sh"
	}
	if err := native.Exec(shell, []string{shell, "-c", os.Getenv(sandbox.EnvCommand)}, os.Environ()); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "sandbox: exec:", err)
	}
	return 126
}

func runCLI(ctx context.Context, argv []string, streams cliStreams) int {
	if platformLocalRunner == nil {
		defer replaceActiveExtensionHost(nil)
	}
	return runCLIWithDependencies(ctx, argv, streams, platformCLIDependencies())
}

func runCLIWithDependencies(ctx context.Context, argv []string, streams cliStreams, dependencies cliDependencies) int {
	if streams.Stdin == nil {
		streams.Stdin = strings.NewReader("")
	}
	if streams.Stdout == nil {
		streams.Stdout = io.Discard
	}
	if streams.Stderr == nil {
		streams.Stderr = io.Discard
	}
	var agentDirErr error
	argv, agentDirErr = applyAgentDirArg(argv)
	if agentDirErr != nil {
		return reportCLIError(streams.Stderr, agentDirErr)
	}
	if dependencies.createRuntime == nil {
		dependencies.createRuntime = createRuntimeInputs
	}
	if dependencies.runAuth == nil {
		dependencies.runAuth = runAuthCommand
	}
	if dependencies.runConfig == nil {
		dependencies.runConfig = modes.RunConfigSelector
	}
	if dependencies.loadModels == nil {
		dependencies.loadModels = config.NewModelRegistry
	}
	if dependencies.refreshModels == nil {
		dependencies.refreshModels = refreshModelCatalogs
	}
	if dependencies.runInteractive == nil {
		dependencies.runInteractive = modes.RunInteractiveMode
	}
	if dependencies.selfUpdate == nil {
		dependencies.selfUpdate = runSelfUpdate
	}
	if state := stateFromContext(ctx); state != nil {
		refresh := dependencies.refreshModels
		dependencies.refreshModels = func(refreshCtx context.Context, agentDir string) error {
			return refresh(context.WithValue(refreshCtx, nativeStateKey{}, state), agentDir)
		}
	}
	if state := stateFromContext(ctx); dependencies.selectSession == nil && state == nil {
		dependencies.selectSession = startupTUISessionSelector(ctx)
	} else if dependencies.selectSession == nil {
		dependencies.selectSession = func(current, all modes.SessionSelectorContextLoader) (string, bool, error) {
			bindings, err := nativeKeybindings(state)
			if err != nil {
				return "", false, err
			}
			return modes.RunSessionSelectorWithOptions(ctx, modes.SessionSelectorOptions{CurrentSessionsContext: current, AllSessionsContext: all, Keybindings: modes.NewAppKeybindings(bindings), DeleteSession: func(id string) (modes.SessionDeleteMethod, error) {
				return modes.SessionDeleteUnlink, state.DeleteSession(id)
			}})
		}
	}
	if dependencies.selectMissingSessionCWD == nil {
		dependencies.selectMissingSessionCWD = func(ctx context.Context, issue *agent.MissingSessionCWDError) (agent.MissingSessionCWDChoice, error) {
			title, options := modes.MissingSessionCWDPrompt(issue)
			choices := make([]modes.StartupChoice, len(options))
			for index, option := range options {
				choices[index] = modes.StartupChoice{Label: option.Label, Value: string(option.Choice), Cancel: option.Choice == ""}
			}
			choice, _, err := modes.RunStartupSelector(ctx, modes.StartupSelectorOptions{Title: title, Choices: choices})
			return agent.MissingSessionCWDChoice(choice), err
		}
	}
	if len(argv) > 0 && argv[0] == "mitosis" {
		return runMitosisCommand(ctx, argv[1:], streams)
	}
	if len(argv) > 0 && argv[0] == "session" {
		return runSessionCommand(ctx, argv[1:], streams)
	}
	if len(argv) > 0 && argv[0] == "memory" {
		return runMemoryCommand(ctx, argv[1:], streams)
	}
	if len(argv) > 0 && argv[0] == "app" {
		return runApp(ctx, argv[1:], streams)
	}
	if len(argv) > 0 && argv[0] == "chat" {
		return runChatCommand(ctx, argv[1:], streams, dependencies)
	}
	if handled, code := handleCredentialPrintCommand(ctx, argv, streams); handled {
		return code
	}
	if handled, code := handlePluginsCommand(ctx, argv, streams); handled {
		return code
	}
	if handled, code := handleMCPCommand(ctx, argv, streams); handled {
		return code
	}
	if handled, code := handlePackageCommand(ctx, argv, streams, dependencies); handled {
		return code
	}
	if handled, code := handleConfigCommand(ctx, argv, streams, dependencies); handled {
		return code
	}

	args := normalizeRuntimeCLIArgs(ParseArgs(argv))
	args.native = stateFromContext(ctx)
	args.mitosisLink = &cliMitosisLink{}
	args.usageCache = &usage.Cache{}
	args.accounts = &hostAccounts{}
	args.ephemeral = streams.Ephemeral
	offlineValue, networkDisabled := os.LookupEnv("ORB_OFFLINE")
	offlineValue = strings.ToLower(offlineValue)
	offlineMode := args.Offline || offlineValue == "1" || offlineValue == "true" || offlineValue == "yes"
	if offlineMode {
		_ = os.Setenv("ORB_OFFLINE", "1")
		_ = os.Setenv("ORB_SKIP_VERSION_CHECK", "1")
		networkDisabled = true
	}
	hasErrors := false
	for _, diagnostic := range args.Diagnostics {
		prefix := "Warning: "
		color := colorWarning
		if diagnostic.Type == "error" {
			prefix = "Error: "
			color = colorError
			hasErrors = true
		}
		_, _ = fmt.Fprintln(streams.Stderr, colorizeDiagnostic(streams, color, prefix+diagnostic.Message))
	}
	if hasErrors {
		return 1
	}
	if args.Version {
		_, _ = fmt.Fprintln(streams.Stdout, versionOutput())
		return 0
	}
	if args.Command != "" {
		return dependencies.runAuth(ctx, args, streams)
	}
	if args.Export != nil && *args.Export != "" {
		outputPath := ""
		if len(args.Messages) > 0 {
			outputPath = args.Messages[0]
		}
		var path string
		var err error
		if args.native != nil && !strings.ContainsAny(*args.Export, `/\`) && !strings.HasSuffix(*args.Export, ".jsonl") {
			stored, openErr := args.native.Sessions().OpenPath(ctx, *args.Export)
			if openErr != nil {
				return reportCLIError(streams.Stderr, openErr)
			}
			manager, openErr := session.FromHarnessStorage(stored.Storage(), session.WithHarnessRepo(args.native.Sessions()))
			if openErr != nil {
				return reportCLIError(streams.Stderr, openErr)
			}
			if strings.HasSuffix(outputPath, ".md") {
				path, err = exporthtml.ExportSessionMarkdown(manager, outputPath)
			} else {
				path, err = exporthtml.ExportSession(manager, exporthtml.Options{OutputPath: outputPath})
			}
		} else if strings.HasSuffix(outputPath, ".md") {
			path, err = exporthtml.ExportMarkdownFromFile(*args.Export, outputPath)
		} else {
			path, err = exporthtml.ExportFromFile(*args.Export, exporthtml.Options{OutputPath: outputPath})
		}
		if err != nil {
			return reportCLIError(streams.Stderr, err)
		}
		_, _ = fmt.Fprintln(streams.Stdout, "Exported to: "+path)
		return 0
	}
	if args.Mode == "rpc" && len(args.FileArgs) > 0 {
		// Checked before session-flag validation, as upstream does.
		_, _ = fmt.Fprintln(streams.Stderr, colorizeDiagnostic(streams, colorError, "Error: @file arguments are not supported in RPC mode"))
		return 1
	}
	if sessionErrors := validateSessionFlags(args); len(sessionErrors) > 0 {
		_, _ = fmt.Fprintln(streams.Stderr, colorizeDiagnostic(streams, colorError, "Error: "+sessionErrors[0]))
		return 1
	}
	if args.native == nil {
		if _, err := migrateStartupAuth(); err != nil {
			return reportCLIError(streams.Stderr, err)
		}
	}
	if args.Help {
		text := helpText
		if cwd, cwdErr := cliWorkingDir(streams); cwdErr == nil {
			// Help needs extension flags, but no MCP or resource startup.
			helpArgs := args
			helpArgs.metadataOnly = true
			if registry, _, _, loadErr := loadStartupExtensions(cwd, helpArgs); loadErr == nil {
				text = extensionHelpText(registry)
			}
		}
		_, _ = io.WriteString(metadataOutput(args, streams), text)
		return 0
	}

	validationErrors := make([]string, 0, 2)
	if args.APIKey != nil && *args.APIKey != "" && args.Model == nil && len(args.Models) == 0 {
		validationErrors = append(validationErrors, "--api-key requires a model to be specified via --model, --provider/--model, or --models")
	}
	// claude-sessions picks its own default model.
	if args.Provider != nil && *args.Provider != "" && *args.Provider != claudesessions.Name && args.Model == nil {
		validationErrors = append(validationErrors, fmt.Sprintf("--provider requires --model (for example: --provider %s --model <pattern>)", *args.Provider))
	}
	if len(args.UnknownFlags) > 0 && len(validationErrors) > 0 {
		var registry *extensions.Registry
		if validationCWD, cwdErr := cliWorkingDir(streams); cwdErr == nil {
			registry, _, _, _ = loadStartupExtensions(validationCWD, args)
		}
		flagErrors := agent.ApplyExtensionFlags(registry, args.UnknownFlags)
		validationErrors = append(flagErrors, validationErrors...)
	}
	for _, message := range validationErrors {
		_, _ = fmt.Fprintln(streams.Stderr, colorizeDiagnostic(streams, colorError, "Error: "+message))
	}
	if len(validationErrors) > 0 {
		return 1
	}
	if len(args.UnknownFlags) > 0 {
		validationCWD, cwdErr := cliWorkingDir(streams)
		if cwdErr != nil {
			return reportCLIError(streams.Stderr, cwdErr)
		}
		registry, warnings, trusted, loadErr := loadStartupExtensions(validationCWD, args)
		if loadErr != nil {
			return reportCLIError(streams.Stderr, loadErr)
		}
		args.extensionRegistry, args.extensionWarnings = registry, warnings
		args.extensionsLoaded = true
		args.resolvedProjectTrust = trusted
		flagErrors := agent.ApplyExtensionFlags(args.extensionRegistry, args.UnknownFlags)
		if len(flagErrors) > 0 {
			for _, warning := range args.extensionWarnings {
				_, _ = fmt.Fprintln(streams.Stderr, colorizeDiagnostic(streams, colorWarning, "Warning: "+startupDiagnosticText(warning)))
			}
			for _, message := range flagErrors {
				_, _ = fmt.Fprintln(streams.Stderr, colorizeDiagnostic(streams, colorError, "Error: "+message))
			}
			return 1
		}
	}
	if args.ListModels != nil {
		// Models are listed after full runtime creation so providers registered
		// by extensions participate in the listing.
		listCWD, err := cliWorkingDir(streams)
		if err != nil {
			return reportCLIError(streams.Stderr, err)
		}
		listArgs := args
		listArgs.useUnknownModel = true
		listArgs.metadataOnly = true
		inputs, err := dependencies.createRuntime(listCWD, listArgs, nil)
		if err != nil {
			return reportCLIError(streams.Stderr, err)
		}
		// createRuntime drains settings errors into Diagnostics; without this the
		// listing silently ran on defaults when settings.json failed to parse.
		for _, diagnostic := range inputs.Diagnostics {
			_, _ = fmt.Fprintln(streams.Stderr, colorizeDiagnostic(streams, colorWarning, "Warning: "+startupDiagnosticText(diagnostic)))
		}
		if inputs.ModelRegistry != nil {
			if loadError := inputs.ModelRegistry.Error(); loadError != "" {
				_, _ = fmt.Fprintln(streams.Stderr, colorizeDiagnostic(streams, colorWarning, "Warning: errors loading models.json:\n"+loadError))
			}
		}
		var models []ai.Model
		if inputs.AvailableModels != nil {
			models = inputs.AvailableModels()
		}
		_, _ = io.WriteString(metadataOutput(args, streams), formatModelList(models, *args.ListModels))
		return 0
	}
	if args.Mode == "acp" {
		return runACP(ctx, args, dependencies, streams)
	}
	isInteractive := !args.Print && args.Mode != "json" && args.Mode != "rpc" && streams.StdinTTY && streams.StdoutTTY
	cwd, err := cliWorkingDir(streams)
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	if args.Mode == "rpc" && dependencies.runRPCFixture != nil {
		if handled, code := dependencies.runRPCFixture(ctx, args, streams, cwd); handled {
			return code
		}
	}
	if isInteractive {
		args.allowNoModel = true
	} else {
		args.useUnknownModel = true
	}
	// Wire a default wake scheduler for every persistent session and every long-lived CLI mode
	// (TUI, RPC, Mitosis-launched); ephemeral one-shot print/json runs cannot be woken later.
	if args.wake == nil && (!args.NoSession || isInteractive || args.Mode == "rpc") {
		wakeDir, _ := config.GetAgentDir()
		if args.native != nil && args.native.AgentDir != "" {
			wakeDir = args.native.AgentDir
		}
		args.wake = newLocalWake(args.native, wakeDir)
		if args.wake != nil && (isInteractive || args.Mode == "rpc") {
			wakeCtx, stopWakes := context.WithCancel(ctx)
			defer stopWakes()
			go runLiveWakes(wakeCtx, args.wake)
		}
	}
	baseArgs := args
	manager, sessionContext, err := createCLISession(cwd, args, streams, dependencies.selectSession)
	// A conversation another Orb here holds opens as a live view of that Orb, and here once it lets go.
	for held := (native.HeldError{}); isInteractive && errors.As(err, &held); {
		if code := runMitosisView(ctx, remoteLink{session: held.ID, held: args.native}, streams); code != 0 || args.native.Held(held.ID) {
			return code
		}
		args.Session = &held.ID
		manager, sessionContext, err = createCLISession(cwd, args, streams, dependencies.selectSession)
	}
	if err != nil {
		if errors.Is(err, errNoSessionSelected) {
			return 0
		}
		return reportCLIError(streams.Stderr, err)
	}
	if issue := (*agent.MissingSessionCWDError)(nil); errors.As(agent.AssertSessionCWD(manager, cwd), &issue) {
		if !isInteractive {
			return reportCLIError(streams.Stderr, issue)
		}
		choice, selectErr := dependencies.selectMissingSessionCWD(ctx, issue)
		if selectErr != nil {
			return reportCLIError(streams.Stderr, selectErr)
		}
		if choice == "" {
			return 0
		}
		agentDir, dirErr := config.GetAgentDir()
		if dirErr != nil {
			return reportCLIError(streams.Stderr, dirErr)
		}
		switch {
		case choice == agent.MissingSessionCWDFork:
			// Forked like --fork, so the next resume opens the fork here without asking (pi #11060).
			var settings *config.SettingsManager
			var sessionDir string
			if settings, err = config.NewSettingsManager(cwd, config.WithAgentDir(agentDir)); err == nil {
				sessionDir, err = resolveCLISessionDir(args, settings)
			}
			if err == nil {
				manager, err = agent.ForkSessionInto(ctx, manager, cwd, sessionDir)
			}
			if err == nil && args.native != nil {
				err = args.native.BindSession(manager)
			}
		case args.native != nil:
			var opened *harness.Session
			opened, err = args.native.Sessions().OpenPath(ctx, manager.GetSessionID())
			if err == nil {
				manager, err = session.FromHarnessStorage(opened.Storage(), session.WithHarnessRepo(args.native.Sessions()), session.WithCwdOverride(cwd))
			}
		default:
			manager, err = session.Open(issue.SessionFile, manager.GetCustomSessionDir(), session.WithAgentDir(agentDir), session.WithCwdOverride(cwd))
		}
		if err != nil {
			return reportCLIError(streams.Stderr, err)
		}
		sessionContext = manager.BuildSessionContext()
	}
	if args.Name != nil {
		name := strings.TrimFunc(*args.Name, jstrim.IsSpace)
		if name == "" {
			return reportCLIError(streams.Stderr, errors.New("--name requires a non-empty value"))
		}
		if _, err := manager.AppendSessionInfo(name); err != nil {
			return reportCLIError(streams.Stderr, err)
		}
		sessionContext = manager.BuildSessionContext()
	}
	if len(sessionContext.Messages) > 0 {
		applySessionDefaults(&args, sessionContext, manager.GetBranch())
	}
	if isInteractive {
		agentDir, dirErr := config.GetAgentDir()
		if dirErr != nil {
			return reportCLIError(streams.Stderr, dirErr)
		}
		host, hostErr := newInteractiveSessionHost(ctx, baseArgs, dependencies, manager, agentDir, streams.Stderr)
		if hostErr != nil {
			return reportCLIError(streams.Stderr, hostErr)
		}
		inputs := host.currentInputs()
		initial, initialImages, inputErr := PrepareInitialInput(&args, manager.GetCWD(), nil)
		if inputErr != nil {
			host.Session().Dispose()
			return reportCLIError(streams.Stderr, inputErr)
		}
		var startupModelRefresh func(context.Context) error
		if startupModelRefreshEnabled("interactive", offlineMode, !networkDisabled) {
			startupModelRefresh = func(refreshContext context.Context) error {
				return refreshStartupModels(refreshContext, !networkDisabled, agentDir, inputs.ModelRegistry, dependencies.refreshModels)
			}
		}
		defer attachCLIMitosis(ctx, host.AgentSessionRuntime, args, inputs.Settings, streams.Stderr)()

		bindings, err := nativeKeybindings(args.native)
		if err != nil {
			return reportCLIError(streams.Stderr, err)
		}
		return dependencies.runInteractive(ctx, host.Session(), modes.InteractiveModeOptions{
			Keybindings:    bindings,
			InitialMessage: initial,
			InitialImages:  initialImages,
			Messages:       append([]string(nil), args.Messages...),
			SessionHeader:  manager.GetHeader(),
			Verbose:        args.Verbose,
			StartupVersionCheck: newStartupVersionCheck(
				version, http.DefaultClient, latestReleaseURL, versionCheckTimeout,
			),
			StartupModelRefresh: startupModelRefresh,
			// Skill and prompt warnings (a name other tools accept, a YAML slip in a skill from another
			// tool's folder) are not shown: the owner cannot act on them from here, and the skill
			// loads or is skipped either way. Upstream prints them at startup.
			// ponytail: dropped, not listed elsewhere; add an `orb doctor` when a skipped skill needs explaining.
			Diagnostics:         inputs.Diagnostics,
			Host:                host,
			Changelog:           "",
			Output:              streams.Stdout,
			OutputTTY:           streams.StdoutTTY,
			InitialThemeSetting: args.UseTheme,
		})
	}
	extensionMode := extensions.ModePrint
	switch args.Mode {
	case "json":
		extensionMode = extensions.ModeJSON
	case "rpc":
		extensionMode = extensions.ModeRPC
	}
	sessionHost, err := newCLISessionRuntimeHost(ctx, cliSessionRuntimeHostOptions{
		Args: &baseArgs, Manager: manager, Dependencies: dependencies, Stderr: streams.Stderr, ExtensionMode: extensionMode,
	})
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	defer attachCLIMitosis(ctx, sessionHost, args, sessionHost.Services().SettingsManager, streams.Stderr)()
	if services := sessionHost.Services(); services != nil {
		startStartupModelRefresh(ctx, args.Mode, offlineMode, !networkDisabled, services.AgentDir, services.ModelRegistry, dependencies.refreshModels)
	}
	sessionRuntime := sessionHost.Session()
	if args.Mode == "rpc" {
		// Defer the initial extension bind: rpc.Serve binds the RPC extension UI
		// and then the extensions, so session_start fires once with a live ctx.ui.
		host, hostErr := rpc.NewRuntimeHost(ctx, sessionHost, true)
		if hostErr != nil {
			sessionHost.Dispose(ctx)
			return reportCLIError(streams.Stderr, hostErr)
		}
		return serveRPC(ctx, host, streams, func() []rpc.SlashCommand { return rpc.SlashCommands(host.Session()) })
	}
	printSession := newCLIPrintSession(ctx, sessionHost)
	sessionHost.SetRebindSession(printSession.Bind)
	if err := printSession.Bind(sessionRuntime); err != nil {
		sessionHost.Dispose(ctx)
		return reportCLIError(streams.Stderr, err)
	}
	defer func() {
		// A signal during the final disposal does not cut it short; a second one exits at once.
		defer catchShutdownSignals(nil)()
		sessionHost.Dispose(ctx)
	}()

	var stdinContent *string
	if !streams.StdinTTY {
		stdinContent, err = ReadPipedStdin(streams.Stdin)
		if err != nil {
			return reportCLIError(streams.Stderr, err)
		}
	}
	initial, initialImages, err := PrepareInitialInput(&args, manager.GetCWD(), stdinContent)
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	outputMode := modes.PrintOutputText
	if args.Mode == "json" {
		outputMode = modes.PrintOutputJSON
	}
	return modes.RunPrintMode(ctx, printSession, modes.PrintModeOptions{
		Mode:           outputMode,
		Messages:       args.Messages,
		InitialMessage: initial,
		InitialImages:  initialImages,
		SessionHeader:  sessionRuntime.Manager().GetHeader(),
		Stdout:         streams.Stdout,
		Stderr:         streams.Stderr,
	})
}

const (
	colorError   = "\x1b[31m"
	colorWarning = "\x1b[33m"
	colorClose   = "\x1b[39m"
)

// colorizeDiagnostic keys color support on STDOUT even though the lines go to
// stderr, as upstream's chalk does, with NO_COLOR and TERM=dumb opt-outs.
func colorizeDiagnostic(streams cliStreams, color, line string) string {
	if !streams.StdoutTTY || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return line
	}
	return color + line + colorClose
}

func metadataOutput(args CLIArgs, streams cliStreams) io.Writer {
	if !args.Print && args.Mode == "" {
		return streams.Stdout
	}
	if args.Mode == "json" || args.Mode == "rpc" || args.Print || !streams.StdinTTY || !streams.StdoutTTY {
		return streams.Stderr
	}
	return streams.Stdout
}

func migrateStartupAuth() (string, error) {
	agentDir, err := config.GetAgentDir()
	if err != nil {
		return "", err
	}
	_, err = config.MigrateAuthToAuthJSON(agentDir)
	return agentDir, err
}

func catalogRefreshOptions(ctx context.Context, agentDir string) aimodels.RefreshOptions {
	options := aimodels.RefreshOptions{StorePath: filepath.Join(agentDir, "models-store.json"), UserAgent: aimodels.OrbUserAgent(version)}
	if state := stateFromContext(ctx); state != nil {
		options.StoreDocument = state.Document(options.StorePath)
		options.StorePath = ""
	}
	return options
}

// forceRefreshKey marks a refresh asked for by hand or by Mitosis, which asks no more than it needs.
type forceRefreshKey struct{}

func refreshModelCatalogs(ctx context.Context, agentDir string) error {
	timeoutContext, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	options := catalogRefreshOptions(ctx, agentDir)
	options.Force = ctx.Value(forceRefreshKey{}) != nil
	_, err := aimodels.Refresh(timeoutContext, options)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(timeoutContext.Err(), context.DeadlineExceeded) {
		return errors.New("model catalog refresh timed out")
	}
	return err
}

func versionOutput() string {
	return fmt.Sprintf("orb %s (upstream pi %s @ %.8s)", version, upstreamVersion, upstreamCommit)
}

func newStartupVersionCheck(currentVersion string, client *http.Client, endpoint string, timeout time.Duration) func(context.Context, extensions.UI) {
	return func(ctx context.Context, ui extensions.UI) {
		if os.Getenv("ORB_SKIP_VERSION_CHECK") != "" || os.Getenv("ORB_OFFLINE") != "" {
			return
		}
		tag, err := selfupdate.LatestTag(ctx, currentVersion, client, endpoint, timeout)
		if err != nil || !isNewerPackageVersion(tag, currentVersion) {
			return
		}
		ui.Notify(fmt.Sprintf("orb %s is available. Run: orb update", tag), extensions.NotifyInfo)
	}
}

func isNewerPackageVersion(candidate, current string) bool {
	candidate, current = strings.TrimSpace(candidate), strings.TrimSpace(current)
	candidateVersion, candidateOK := semver.Parse(candidate)
	currentVersion, currentOK := semver.Parse(current)
	if candidateOK && currentOK {
		return semver.Compare(candidateVersion, currentVersion) > 0
	}
	return candidate != current
}

func startupModelRefreshEnabled(mode string, offline, allowNetwork bool) bool {
	if mode == "interactive" {
		return !offline && allowNetwork
	}
	return mode == "rpc" && !offline
}

func startStartupModelRefresh(ctx context.Context, mode string, offline, allowNetwork bool, agentDir string, registry *config.ModelRegistry, refresh func(context.Context, string) error) {
	if !startupModelRefreshEnabled(mode, offline, allowNetwork) || registry == nil {
		return
	}
	go keepStartupModels(ctx, func() error { return refreshStartupModels(ctx, allowNetwork, agentDir, registry, refresh) })
}

// keepStartupModels refreshes a running conversation's models now and as they age: it can stay open
// for days, and must offer what came out since.
func keepStartupModels(ctx context.Context, refresh func() error) {
	tick := time.NewTicker(4 * time.Hour)
	defer tick.Stop()
	for {
		_ = refresh()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func refreshStartupModels(ctx context.Context, allowNetwork bool, agentDir string, registry *config.ModelRegistry, refresh func(context.Context, string) error) error {
	if registry == nil {
		return nil
	}
	if allowNetwork && refresh != nil {
		_ = refresh(ctx, agentDir)
		_ = refreshCodexModels(ctx, agentDir, registry)
	}
	return registry.Reload()
}

// refreshCodexModels lists the models the signed-in ChatGPT account offers.
func refreshCodexModels(ctx context.Context, agentDir string, registry *config.ModelRegistry) error {
	auth, err := registry.ResolveProviderAuth(ctx, "openai-codex", nil)
	if err != nil || auth == nil || auth.Auth.APIKey == nil {
		return err
	}
	token := *auth.Auth.APIKey
	timeoutContext, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	options := catalogRefreshOptions(ctx, agentDir)
	options.Client = http.DefaultClient
	return aimodels.RefreshCodex(timeoutContext, options, token, oauth.OpenAICodexAccountID(token))
}

func applySessionDefaults(args *CLIArgs, context session.SessionContext, branch []session.SessionEntry) {
	if len(context.Messages) > 0 && context.Model != nil && (args.Model == nil || *args.Model == "") {
		// Upstream treats provider/model as one selection. A provider-only CLI
		// argument does not override the model restored from a session.
		args.Provider = stringValue(context.Model.Provider)
		args.Model = stringValue(context.Model.ModelID)
		args.RestoredModel = true
	}
	if args.Thinking == nil && len(context.Messages) > 0 && hasThinkingLevelChange(branch) {
		args.Thinking = stringValue(context.ThinkingLevel)
	}
}

func appendInitialRuntimeState(manager *session.SessionManager, state engine.AgentState, prior session.SessionContext) error {
	if len(prior.Messages) > 0 {
		if hasThinkingLevelChange(manager.GetBranch()) {
			return nil
		}
	} else if state.Model != nil && !agent.IsUnknownModel(state.Model) {
		if _, err := manager.AppendModelChange(string(state.Model.Provider), state.Model.ID); err != nil {
			return err
		}
	}
	_, err := manager.AppendThinkingLevelChange(string(state.ThinkingLevel))
	return err
}

func hasThinkingLevelChange(branch []session.SessionEntry) bool {
	return slices.ContainsFunc(branch, func(entry session.SessionEntry) bool { return entry.Type == "thinking_level_change" })
}

func isTerminalFile(file *os.File) bool {
	return file != nil && term.IsTerminal(int(file.Fd()))
}

func reportCLIError(writer io.Writer, err error) int {
	_, _ = fmt.Fprintln(writer, "Error: "+err.Error())
	return 1
}

func runChatCommand(ctx context.Context, args []string, streams cliStreams, dependencies cliDependencies) int {
	if len(args) > 0 && args[0] == "setup" {
		return runChatSetup(ctx, args[1:], streams)
	}
	if len(args) == 0 || slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		_, _ = io.WriteString(streams.Stdout, chatHelpText())
		return 0
	}
	tools := false
	var selected []string
	for _, arg := range args {
		switch arg = strings.ToLower(arg); {
		case arg == "--tools":
			tools = true
		case slices.Contains(platforms.Names(), arg):
			if !slices.Contains(selected, arg) {
				selected = append(selected, arg)
			}
		default:
			return reportCLIError(streams.Stderr, fmt.Errorf("unsupported chat platform %q", arg))
		}
	}
	if len(selected) == 0 {
		return reportCLIError(streams.Stderr, errors.New("usage: orb chat <platform>... [--tools]"))
	}
	agents := teamAgent(ctx, dependencies, streams)
	wakes := teamWake(&agents)
	agentDir, err := migrateStartupAuth()
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	dataDir := chatDataDir(agentDir, selected)
	logger := slog.New(slog.NewTextHandler(streams.Stderr, nil))
	var adapters []chat.Adapter
	var ingresses []func(context.Context, func(chat.Message) error) error
	webhooks := map[string]func(func(chat.Message) error) http.Handler{}
	gates := map[string]func(chat.Message) error{}
	for _, name := range selected {
		platform, _ := platforms.Lookup(name)
		// What orb chat setup saved comes under the environment, except for a
		// team agent, whose entrypoint hands it every credential.
		env := os.Environ()
		if os.Getenv("ORB_SECRETS_FD") == "" {
			// A variable set empty does not hide a saved one.
			env = append(readSettings(filepath.Join(dataDir, name+".env")), slices.DeleteFunc(env, func(entry string) bool { return strings.HasSuffix(entry, "=") })...)
		}
		adapter, inbound, err := platform.Open(append(env, platforms.DataDir+"="+dataDir), logger)
		if err != nil {
			return reportCLIError(streams.Stderr, err)
		}
		adapters = append(adapters, adapter)
		if inbound.Authorize != nil {
			gates[name] = inbound.Authorize
		}
		if inbound.Webhook != nil {
			webhooks[name] = inbound.Webhook
		} else {
			ingresses = append(ingresses, inbound.Poll)
		}
		// A platform's own tools join every session of the agent, its ACP ones
		// included, so a scheduled turn can post too.
		if extended, ok := adapter.(chat.Extended); ok {
			agents.args.compiled = append(agents.args.compiled, extensions.CompiledExtension{Name: name, Hidden: true, DefaultEnabled: true, Factory: extended.Extension})
		}
	}
	shared := chat.AllowAll
	if len(gates) < len(selected) {
		if shared, err = gateway.Authorizer(os.Getenv(platforms.AllowedSenders)); err != nil {
			return reportCLIError(streams.Stderr, err)
		}
	}
	authorize := func(m chat.Message) error {
		if m.SenderID == wakeSender {
			return nil
		}
		if gate := gates[m.Platform]; gate != nil {
			return gate(m)
		}
		return shared(m)
	}
	if wakes != nil {
		ingresses = append(ingresses, wakes)
	}
	if len(webhooks) > 0 {
		ingress, err := gateway.Webhooks(strings.TrimSpace(os.Getenv("ORB_CHAT_LISTEN")), strings.TrimSpace(os.Getenv("ORB_CHAT_PATH")), webhooks)
		if err != nil {
			return reportCLIError(streams.Stderr, err)
		}
		ingresses = append(ingresses, ingress)
	}
	var fronts []func(context.Context) error
	if socket := os.Getenv("ORB_ACP_SOCKET"); socket != "" {
		fronts = append(fronts, func(ctx context.Context) error { return agents.serveSocket(ctx, socket) })
	}
	var workspace []chat.LocalProviderOption
	if tools {
		cwd, err := os.Getwd()
		if err != nil {
			return reportCLIError(streams.Stderr, err)
		}
		workspace = append(workspace, agentWorkspace(agents, cwd, adapters))
	}
	return runLocalChat(ctx, dataDir, adapters, ingresses, fronts, authorize, workspace, logger, streams)
}

// chatDataDir is ORB_CHAT_DATA_DIR, or the agent dir's directory for these
// platforms.
func chatDataDir(agentDir string, platformNames []string) string {
	if dir := strings.TrimSpace(os.Getenv(platforms.DataDir)); dir != "" {
		return dir
	}
	names := slices.Clone(platformNames)
	slices.Sort(names)
	return filepath.Join(agentDir, "chat", strings.Join(slices.Compact(names), "+"))
}

// runChatSetup is orb chat setup <platform>: the platform onboards the agent,
// and what it returns is saved as <data dir>/<platform>.env (0600), which
// orb chat reads under the environment; a platform variable set in the
// environment is taken as saved.
func runChatSetup(ctx context.Context, args []string, streams cliStreams) int {
	var names []string
	for _, platform := range platforms.All {
		if platform.Setup != nil {
			names = append(names, platform.Name)
		}
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, _ = fmt.Fprintf(streams.Stdout, "Usage: orb chat setup <platform> [flags]\n\nOnboards this agent on a platform: %s.\n", strings.Join(names, ", "))
		return 0
	}
	platform, ok := platforms.Lookup(strings.ToLower(args[0]))
	if !ok || platform.Setup == nil {
		return reportCLIError(streams.Stderr, fmt.Errorf("no setup for %q (set up: %s; others take their variables, see orb chat --help)", args[0], strings.Join(names, ", ")))
	}
	agentDir, err := migrateStartupAuth()
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	path := filepath.Join(chatDataDir(agentDir, []string{platform.Name}), platform.Name+".env")
	saved := map[string]string{}
	for _, entry := range append(readSettings(path), platforms.Env(os.Environ()).Matching(platform.Env...)...) {
		if name, value, _ := strings.Cut(entry, "="); value != "" {
			saved[name] = value
		}
	}
	settings, err := platform.Setup(ctx, args[1:], saved, streams.Stdin, streams.Stdout)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	if settings == nil {
		return 0
	}
	if err := writeSettings(path, settings); err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	_, _ = fmt.Fprintln(streams.Stdout, "Saved in "+path)
	return 0
}

// readSettings reads a settings file's KEY=VALUE lines, as written (no
// quoting), skipping blank lines and comments; a missing file has none.
func readSettings(path string) []string {
	data, _ := os.ReadFile(path)
	var entries []string
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") && strings.Contains(line, "=") {
			entries = append(entries, line)
		}
	}
	return entries
}

func writeSettings(path string, settings map[string]string) error {
	var data strings.Builder
	for _, name := range slices.Sorted(maps.Keys(settings)) {
		data.WriteString(name + "=" + settings[name] + "\n")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, []byte(data.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

// agentWorkspace makes chat conversations full sessions of the agent, built as
// its ACP sessions are, with its tools working in cwd; a conversation whose
// platform takes files can send them.
func agentWorkspace(agents acpHost, cwd string, adapters []chat.Adapter) chat.LocalProviderOption {
	return chat.WithWorkspace(cwd, func(ctx context.Context, key chat.ConversationKey, manager *session.SessionManager) (*agent.AgentSession, func(), error) {
		args := agents.args
		args.native = args.native.Conversation()
		if slices.ContainsFunc(adapters, func(adapter chat.Adapter) bool {
			_, files := adapter.(chat.FileSender)
			return files && adapter.Platform() == key.Platform
		}) {
			args.compiled = append(slices.Clip(args.compiled), extensions.CompiledExtension{Name: "chat", Hidden: true, DefaultEnabled: true, Factory: chat.SendFile})
		}
		runtime, close, err := openHeadless(ctx, args, agents.dependencies, agents.streams, manager)
		if err != nil {
			return nil, nil, err
		}
		if args.wake != nil {
			route, _ := json.Marshal(chat.Message{Tenant: key.Tenant, Platform: key.Platform, Account: key.Account, ChatID: key.ChatID, ThreadID: key.ThreadID})
			args.wake.Route(manager.GetSessionID(), string(route))
		}
		return runtime.Session(), close, nil
	})
}

// runLocalChat runs the gateway on dataDir, its sessions and spool in the
// native state when there is one.
func runLocalChat(
	ctx context.Context,
	dataDir string,
	adapters []chat.Adapter,
	ingresses []func(context.Context, func(chat.Message) error) error,
	fronts []func(context.Context) error,
	authorize func(chat.Message) error,
	providerOptions []chat.LocalProviderOption,
	logger *slog.Logger,
	streams cliStreams,
) int {
	turnTimeout, err := chatTurnTimeout(os.Getenv("ORB_CHAT_TURN_TIMEOUT"))
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	options := gateway.Options{DataDir: dataDir, Adapters: adapters, Ingresses: ingresses, Fronts: fronts, Authorize: authorize, Provider: providerOptions, TurnTimeout: turnTimeout, Log: streams.Stderr, Logger: logger}
	if state := stateFromContext(ctx); state != nil {
		settings, err := state.Settings(dataDir, state.AgentDir)
		if err != nil {
			return reportCLIError(streams.Stderr, err)
		}
		auth, err := state.Auth(state.AgentDir)
		if err != nil {
			return reportCLIError(streams.Stderr, err)
		}
		registry, err := state.Models(state.AgentDir, state.Accounts(state.AgentDir, auth), false)
		if err != nil {
			return reportCLIError(streams.Stderr, err)
		}
		options.Provider = append(options.Provider, chat.WithPersistence(func(key chat.ConversationKey) harness.SessionRepo {
			return state.DB.Sessions(state.ChatNamespace(filepath.Join(dataDir, "sessions", key.String())))
		}, settings, registry), chat.WithAgentDir(state.AgentDir))
		options.Spool = state.DB.Chat(state.ChatNamespace(dataDir))
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := gateway.Run(ctx, options); err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	return 0
}

// chatHelpText documents `orb chat` and the platforms linked in.
func chatHelpText() string {
	var credentials strings.Builder
	for _, platform := range platforms.All {
		line := fmt.Sprintf("  %-25s %s", strings.Join(platform.Env, ", "), platform.About)
		if len(strings.Join(platform.Env, ", ")) > 25 && platform.About != "" {
			line = "  " + strings.Join(platform.Env, ", ") + "\n" + strings.Repeat(" ", 28) + platform.About
		}
		credentials.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	return `Usage: orb chat <platform>... [--tools]
       orb chat setup <platform> [flags]

Runs this agent on every platform named, as one process with one memory.
Setup onboards it on a platform and saves its settings in the data directory,
as <platform>.env, read under the environment.

Platforms: ` + strings.Join(platforms.Names(), ", ") + `

  --tools  Gives chat conversations the agent's tools in the working directory.
           Only for an agent running isolated, such as one container per agent.

Common environment:
  ORB_CHAT_ALLOWED_SENDERS Comma-separated platform user IDs (required by platforms
                           that do not gate senders themselves; Buzz's allowlist)
  ORB_CHAT_DATA_DIR        Session and spool directory (default ~/.orb/agent/chat/<platform>)
  ORB_ACP_SOCKET           Also serves the agent over ACP on this Unix socket, for
                           turns started from outside (orb chat connect <socket>)
  ORB_CHAT_TURN_TIMEOUT    Longest a chat turn may run before "turn aborted" (default 10m)
  ORB_CHAT_LISTEN          Webhook listen address (default 127.0.0.1:8080)
  ORB_CHAT_PATH            Webhook path with a single webhook platform (default
                           /<platform>; several share one server, each at /<platform>)

Platform credentials:
` + credentials.String()
}

const helpText = `orb - AI coding assistant

Usage: orb [options] [@files...] [messages...]

       orb login <provider>
       orb logout [provider]
       orb auth <command>
       orb chat <platform>...

OAuth providers: anthropic, openai-codex, github-copilot, kimi-coding, openrouter, xai

Commands:
  orb chat <platform>...      Run a chat gateway
  orb install <source> [-l]   Install a package source and save it to settings
  orb remove <source> [-l]    Remove a package source from settings
  orb uninstall <source> [-l] Alias for remove
  orb update [target]         Update orb itself, installed packages, or model catalogs
  orb upgrade [target]        Alias for update
  orb list                    List installed packages from settings
  orb config [-l]             Open TUI to enable/disable package resources (Tab switches scope)
  orb plugins <command>       List, enable, or disable bundled plugins (list --all shows the full composition)
  orb mermaid < diagram.mmd   Draw a Mermaid diagram as text, as the TUI shows it
  orb mcp <command>           Check MCP servers, sign in to or out of OAuth servers
  orb auth <command>           Print credentials for external clients
  orb storage <command>        Migrate, import/export, back up, or recover conversations
  orb mitosis <command>        Connect this Orb to your other devices and servers as Mitosis peers
  orb skill                   Print the skill that teaches an agent Orb; each Orb start refreshes it in
                              <agent-dir>/host/skills/orb, so link it: ln -s ~/.orb/agent/host/skills/orb ~/.claude/skills/orb
  orb <command> --help        Show help for mitosis/chat/plugins/mcp/auth/storage/login/logout/install/remove/update/list/config

Global prefixes (before runtime options/subcommands):
  --agent-dir <dir>              Agent resources/config directory (ORB_AGENT_DIR; default ~/.orb/agent)
  --state-home <dir>             Native database directory (ORB_STATE_HOME; default ~/.orb/state)
  --mitosis-home <dir>            Mitosis directory (ORB_MITOSIS_HOME; default ~/.orb/mitosis)
  --pi-files                     Use Pi-compatible file storage in Orb's selected agent directory
  Directory prefixes and --pi-files may appear in any order.
  An explicit agent directory defaults state to <agent-dir>/state unless --state-home or ORB_STATE_HOME is set.

  --provider <name>              Provider to search for --model (requires --model)
  --model <id>                   Model ID
  --models <patterns>            Comma-separated model cycling patterns
  --list-models [search]         List available models
  --api-key <key>                Provider API key
  --system-prompt <text|file>    Replace the system prompt
  --append-system-prompt <text>  Append text or file contents
  --thinking <level>             off|minimal|low|medium|high|xhigh|max
  --mode <mode>                  Output mode: text (default), json, rpc, or acp (Agent Client Protocol on stdio)
  --print, -p                    Process prompts and exit
  --continue, -c                 Continue previous session
  --resume, -r                   Select a session to resume
  --session <path|id>            Use specific session file or partial UUID
  --session-id <id>              Use exact project session ID, creating it if missing
  --fork <path|id>               Fork specific session file or partial UUID into a new session
  --name, -n <name>              Set the session display name
  --session-dir <dir>            Session directory in --pi-files compatibility mode
  --no-session                   Don't save session (ephemeral)
  --mitosis <profile>             Attach this session to a Mitosis profile (default personal)
  --instance <alias>             Keep this session's Mitosis instance under a stable alias
  --export <path|id> [output]    Export a session to HTML or Markdown and exit
  --tools, -t <names>            Comma-separated tool allowlist
  --exclude-tools, -xt <names>   Comma-separated tool denylist
  --no-tools, -nt                Disable every tool, built-in and extension
  --no-builtin-tools, -nbt       Disable the built-in tools; extension tools stay
  --skill <path>                 Load a skill file or directory; repeatable
  --no-skills, -ns               Disable discovered skills; --skill remains additive
  --prompt-template <path>       Load a prompt template file or directory; repeatable
  --no-prompt-templates, -np     Disable prompt template discovery
  --extension, -e <path>         Load an extension file or builtin:<name> (can be used multiple times)
  --no-extensions, -ne           Disable extension discovery and built-in extensions (explicit -e paths still work)
  --theme <path>                 Load a theme file or directory; repeatable
  --use-theme <name[/name]>      Set the initial interactive theme for this run
  --no-themes                    Disable theme discovery
  --no-context-files, -nc        Disable AGENTS.md/CLAUDE.md discovery
  --verbose                      Force verbose startup (overrides quietStartup setting)
  --approve, -a                  Trust project-local resources for this run
  --auto                         Auto-approve tool requests; enforce permission denials
  --no-approve, -na              Ignore project-local resources for this run
  --offline                      Disable startup network operations (same as ORB_OFFLINE=1)
  --help, -h                     Show help
  --version, -v                  Show version
`
