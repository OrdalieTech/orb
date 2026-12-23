package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/modes"
	"github.com/OrdalieTech/orb/internal/jstrim"
	"github.com/OrdalieTech/orb/platforms/native"
	"github.com/OrdalieTech/orb/plugins/mcp"
	"github.com/OrdalieTech/orb/plugins/usage"
	"github.com/OrdalieTech/orb/plugins/wake"
)

var validThinkingLevels = map[string]struct{}{
	"off": {}, "minimal": {}, "low": {}, "medium": {}, "high": {}, "xhigh": {}, "max": {},
}

type CLIDiagnostic struct {
	Type    string
	Message string
}

type CLIArgs struct {
	usageCache         *usage.Cache
	accounts           *hostAccounts
	native             *native.State
	MitosisProfile     string
	InstanceAlias      string
	mitosisLink        *cliMitosisLink
	Command            string
	CommandArgs        []string
	Provider           *string
	Model              *string
	Models             []string
	ListModels         *string
	APIKey             *string
	SystemPrompt       *string
	AppendSystemPrompt []string
	Thinking           *string
	Continue           bool
	Resume             bool
	Help               bool
	Version            bool
	Name               *string
	NoSession          bool
	Session            *string
	SessionID          *string
	Fork               *string
	SessionDir         *string
	Tools              []string
	ExcludeTools       []string
	NoTools            bool
	NoBuiltinTools     bool
	NoExtensions       bool
	Auto               bool
	Extensions         []string
	Print              bool
	Mode               string
	Export             *string
	NoContextFiles     bool
	Skills             []string
	NoSkills           bool
	PromptTemplates    []string
	NoPromptTemplates  bool
	Themes             []string
	UseTheme           string
	NoThemes           bool
	ProjectTrusted     *bool
	Offline            bool
	Verbose            bool
	Messages           []string
	FileArgs           []string
	UnknownFlags       []agent.ExtensionFlag
	Diagnostics        []CLIDiagnostic
	RestoredModel      bool
	allowNoModel       bool
	useUnknownModel    bool
	// clientCWD makes the working directory a session is opened with its own,
	// a stored session's included: an ACP client says where each session runs.
	clientCWD         bool
	metadataOnly      bool
	extensionsLoaded  bool
	extensionRegistry *extensions.Registry
	// compiled are extensions the session's assembly adds, such as a chat
	// conversation's tools.
	compiled []extensions.CompiledExtension
	// wake is a team agent's scheduler, which orb chat advances.
	wake              *wake.Scheduler
	extensionWarnings []modes.StartupDiagnostic
	// resolvedProjectTrust carries the trust decision loadStartupExtensions
	// already made in this process, so the runtime neither re-fires the
	// project_trust event nor replaces the live extension host.
	resolvedProjectTrust *bool
	// mcpServers are the servers an ACP client supplied for this session.
	mcpServers []mcp.Entry
	// ephemeral marks an in-process launched Mitosis instance so it retires on exit without mutating env.
	ephemeral bool
}

// namesBuiltin reports whether -e builtin:<name> loads that bundled plugin, even with
// --no-extensions.
func (args CLIArgs) namesBuiltin(name string) bool {
	return slices.Contains(args.Extensions, extensions.BuiltinPathPrefix+name)
}

var sessionIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ParseArgs follows upstream's sequential CLI parsing rules.
func ParseArgs(argv []string) CLIArgs {
	result := CLIArgs{
		CommandArgs:  []string{},
		Messages:     []string{},
		FileArgs:     []string{},
		UnknownFlags: []agent.ExtensionFlag{},
		Diagnostics:  []CLIDiagnostic{},
	}
	if len(argv) > 0 && (argv[0] == "login" || argv[0] == "logout" || argv[0] == "accounts" || argv[0] == "models") {
		result.Command = argv[0]
		result.CommandArgs = append(result.CommandArgs, argv[1:]...)
		return result
	}
	for index := 0; index < len(argv); index++ {
		argument := argv[index]
		switch {
		case argument == "--mitosis" || argument == "--instance":
			if index+1 >= len(argv) {
				result.Diagnostics = append(result.Diagnostics, CLIDiagnostic{Type: "error", Message: argument + " requires a value"})
				continue
			}
			index++
			if argument == "--mitosis" {
				result.MitosisProfile = argv[index]
			} else {
				result.InstanceAlias = argv[index]
			}
		case argument == "--help" || argument == "-h":
			result.Help = true
		case argument == "--version" || argument == "-v":
			result.Version = true
		case argument == "--continue" || argument == "-c":
			result.Continue = true
		case argument == "--resume" || argument == "-r":
			// A session ID after --resume opens it, as --session does.
			if index+1 < len(argv) && sessionIDPattern.MatchString(argv[index+1]) {
				index++
				result.Session = &argv[index]
				break
			}
			result.Resume = true
		case argument == "--mode":
			if index+1 >= len(argv) || strings.HasPrefix(argv[index+1], "-") {
				result.Diagnostics = append(result.Diagnostics, CLIDiagnostic{Type: "error", Message: "--mode requires text, json, or rpc"})
				continue
			}
			index++
			if mode := argv[index]; mode == "text" || mode == "json" || mode == "rpc" || mode == "acp" {
				result.Mode = mode
			} else {
				result.Diagnostics = append(result.Diagnostics, CLIDiagnostic{Type: "error", Message: fmt.Sprintf("Invalid mode %q. Valid values: text, json, rpc", mode)})
			}
		case argument == "--provider" && index+1 < len(argv):
			index++
			result.Provider = stringValue(argv[index])
		case argument == "--model" && index+1 < len(argv):
			index++
			result.Model = stringValue(argv[index])
		case argument == "--models" && index+1 < len(argv):
			index++
			result.Models = parseModelList(argv[index])
		case argument == "--list-models":
			search := ""
			if index+1 < len(argv) && !strings.HasPrefix(argv[index+1], "-") && !strings.HasPrefix(argv[index+1], "@") {
				index++
				search = argv[index]
			}
			result.ListModels = stringValue(search)
		case argument == "--api-key" && index+1 < len(argv):
			index++
			result.APIKey = stringValue(argv[index])
		case argument == "--system-prompt" && index+1 < len(argv):
			index++
			result.SystemPrompt = stringValue(argv[index])
		case argument == "--append-system-prompt" && index+1 < len(argv):
			index++
			result.AppendSystemPrompt = append(result.AppendSystemPrompt, argv[index])
		case argument == "--name" || argument == "-n":
			if index+1 < len(argv) {
				index++
				result.Name = stringValue(argv[index])
			} else {
				result.Diagnostics = append(result.Diagnostics, CLIDiagnostic{Type: "error", Message: "--name requires a value"})
			}
		case argument == "--no-session":
			result.NoSession = true
		case argument == "--session" && index+1 < len(argv):
			index++
			result.Session = stringValue(argv[index])
		case argument == "--session-id" && index+1 < len(argv):
			index++
			result.SessionID = stringValue(argv[index])
		case argument == "--fork" && index+1 < len(argv):
			index++
			result.Fork = stringValue(argv[index])
		case argument == "--session-dir" && index+1 < len(argv):
			index++
			result.SessionDir = stringValue(argv[index])
		case argument == "--no-tools" || argument == "-nt":
			result.NoTools = true
		case argument == "--no-builtin-tools" || argument == "-nbt":
			result.NoBuiltinTools = true
		case (argument == "--extension" || argument == "-e") && index+1 < len(argv):
			index++
			result.Extensions = append(result.Extensions, argv[index])
		case argument == "--no-extensions" || argument == "-ne":
			result.NoExtensions = true
		case argument == "--auto":
			result.Auto = true
		case (argument == "--tools" || argument == "-t") && index+1 < len(argv):
			index++
			result.Tools = parseToolList(argv[index])
		case (argument == "--exclude-tools" || argument == "-xt") && index+1 < len(argv):
			index++
			result.ExcludeTools = parseToolList(argv[index])
		case argument == "--thinking" && index+1 < len(argv):
			index++
			level := argv[index]
			if _, valid := validThinkingLevels[level]; valid {
				result.Thinking = stringValue(level)
			} else {
				result.Diagnostics = append(result.Diagnostics, CLIDiagnostic{
					Type:    "warning",
					Message: `Invalid thinking level "` + level + `". Valid values: off, minimal, low, medium, high, xhigh, max`,
				})
			}
		case argument == "--print" || argument == "-p":
			result.Print = true
			if index+1 < len(argv) {
				next := argv[index+1]
				if !strings.HasPrefix(next, "@") && (!strings.HasPrefix(next, "-") || strings.HasPrefix(next, "---")) {
					result.Messages = append(result.Messages, next)
					index++
				}
			}
		case argument == "--export" && index+1 < len(argv):
			index++
			result.Export = stringValue(argv[index])
		case argument == "--no-context-files" || argument == "-nc":
			result.NoContextFiles = true
		case argument == "--skill" && index+1 < len(argv):
			index++
			result.Skills = append(result.Skills, argv[index])
		case argument == "--no-skills" || argument == "-ns":
			result.NoSkills = true
		case argument == "--prompt-template" && index+1 < len(argv):
			index++
			result.PromptTemplates = append(result.PromptTemplates, argv[index])
		case argument == "--no-prompt-templates" || argument == "-np":
			result.NoPromptTemplates = true
		case argument == "--theme" && index+1 < len(argv):
			index++
			result.Themes = append(result.Themes, argv[index])
		case argument == "--use-theme":
			if index+1 < len(argv) && !strings.HasPrefix(argv[index+1], "-") {
				index++
				result.UseTheme = argv[index]
			} else {
				result.Diagnostics = append(result.Diagnostics, CLIDiagnostic{Type: "error", Message: "--use-theme requires a theme name"})
			}
		case argument == "--no-themes":
			result.NoThemes = true
		case argument == "--verbose":
			result.Verbose = true
		case argument == "--approve" || argument == "-a":
			result.ProjectTrusted = boolPointer(true)
		case argument == "--no-approve" || argument == "-na":
			result.ProjectTrusted = boolPointer(false)
		case argument == "--offline":
			result.Offline = true
		case strings.HasPrefix(argument, "@"):
			result.FileArgs = append(result.FileArgs, argument[1:])
		case strings.HasPrefix(argument, "--"):
			name, value := parseUnknownLongFlag(argv, &index)
			result.UnknownFlags = setUnknownLongFlag(result.UnknownFlags, agent.ExtensionFlag{Name: name, Value: value})
		case strings.HasPrefix(argument, "-"):
			result.Diagnostics = append(result.Diagnostics, CLIDiagnostic{Type: "error", Message: "Unknown option: " + argument})
		default:
			result.Messages = append(result.Messages, argument)
		}
	}
	if result.Auto && result.NoExtensions {
		result.Diagnostics = append(result.Diagnostics, CLIDiagnostic{Type: "error", Message: "--auto requires the permissions plugin; remove --no-extensions"})
	}
	return result
}

func parseModelList(value string) []string {
	models := strings.Split(value, ",")
	for index := range models {
		models[index] = strings.TrimFunc(models[index], jstrim.IsSpace)
	}
	return models
}

func parseUnknownLongFlag(argv []string, index *int) (string, *string) {
	argument := argv[*index]
	if equals := strings.IndexByte(argument, '='); equals >= 0 {
		return argument[2:equals], stringValue(argument[equals+1:])
	}
	name := argument[2:]
	if *index+1 < len(argv) {
		next := argv[*index+1]
		if !strings.HasPrefix(next, "-") && !strings.HasPrefix(next, "@") {
			(*index)++
			return name, stringValue(next)
		}
	}
	return name, nil
}

func setUnknownLongFlag(flags []agent.ExtensionFlag, flag agent.ExtensionFlag) []agent.ExtensionFlag {
	for index := range flags {
		if flags[index].Name == flag.Name {
			flags[index].Value = flag.Value
			return flags
		}
	}
	return append(flags, flag)
}

func parseToolList(value string) []string {
	result := make([]string, 0)
	for _, name := range strings.Split(value, ",") {
		if trimmed := strings.TrimFunc(name, jstrim.IsSpace); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func stringValue(value string) *string { return &value }

// applyAgentDirArg strips `--agent-dir <dir>` from argv (stopping at `--`) and
// sets ORB_AGENT_DIR to the resolved absolute path. The last flag wins.
func applyAgentDirArg(argv []string) ([]string, error) {
	rest := make([]string, 0, len(argv))
	var agentDir string
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			rest = append(rest, argv[i:]...)
			break
		}
		if arg != "--agent-dir" {
			rest = append(rest, arg)
			continue
		}
		i++
		if i >= len(argv) || argv[i] == "" {
			return nil, errors.New("--agent-dir requires a directory")
		}
		agentDir = argv[i]
	}
	if agentDir != "" {
		expanded := agentDir
		if expanded == "~" || strings.HasPrefix(expanded, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				if expanded == "~" {
					expanded = home
				} else {
					expanded = filepath.Join(home, expanded[2:])
				}
			}
		}
		if abs, err := filepath.Abs(expanded); err == nil {
			expanded = abs
		}
		_ = os.Setenv(config.EnvAgentDir, expanded)
	}
	return rest, nil
}
