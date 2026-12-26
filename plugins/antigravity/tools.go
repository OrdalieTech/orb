package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/agent/tools"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/internal/nodepath"
	"github.com/OrdalieTech/orb/plugins/mcp/serve"
	"github.com/OrdalieTech/orb/plugins/questions"
	"github.com/OrdalieTech/orb/plugins/questions/panel"
)

const (
	subagentTool = "subagent"
	taskListTool = "todo"
)

// covered are the Orb tools agy has a counterpart for, so it is not offered them; stop_job stops only
// the jobs of Orb's own bash. agy runs its tools whatever Orb has on, so a call of one under true is
// refused in a conversation without the Orb tool.
var covered = map[string]bool{
	"bash": true, "read": true, "write": true, "edit": true,
	"web_search": false, questions.ToolName: false, taskListTool: false, "stop_job": false,
}

// orbCall reads one of agy's calls as the Orb call it stands for, so Orb's permission rules judge it,
// its transcript draws it and another model reads it later like any other. served is a tool Orb itself
// runs for agy.
func orbCall(u sessionUpdate, cwd string) (name string, args map[string]any, served bool) {
	text := func(key string) string { value, _ := u.Args[key].(string); return value }
	path := func() string {
		value := text("Path") // or a link, which agy decodes
		if value == "" || cwd == "" {
			return nodepath.Normalize(value)
		}
		return nodepath.Resolve(value, cwd)
	}
	switch u.Name {
	case "run_command":
		args = map[string]any{"command": text("CommandLine")}
		if daemon, _ := u.Args["IsDaemon"].(bool); daemon {
			args["run_in_background"] = true
		}
		return "bash", args, false
	case "read_file":
		args = map[string]any{"path": path()}
		start, _ := u.Args["StartLine"].(float64)
		if start > 0 {
			args["offset"] = start
		}
		if end, _ := u.Args["EndLine"].(float64); end > 0 {
			args["limit"] = end - max(start, 1) + 1
		}
		return "read", args, false
	case "write_file":
		args = map[string]any{"path": path(), "content": text("Content")}
		if appended, _ := u.Args["Append"].(bool); appended {
			args["append"] = true
		}
		return "write", args, false
	case "edit_file":
		edits := []any{}
		edit := func(source map[string]any) {
			edits = append(edits, map[string]any{"oldText": source["Target"], "newText": source["Replacement"]})
		}
		if several, _ := u.Args["Edits"].([]any); len(several) > 0 {
			for _, one := range several {
				if source, ok := one.(map[string]any); ok {
					edit(source)
				}
			}
		} else {
			edit(u.Args)
		}
		return "edit", map[string]any{"path": path(), "edits": edits}, false
	case "search_web":
		return "web_search", map[string]any{"query": text("query")}, false
	case "ask_question":
		return questions.ToolName, map[string]any{"questions": orbQuestions(u.Args["questions"])}, false
	case "update_steps":
		items := []any{}
		steps, _ := u.Args["steps"].([]any)
		for _, step := range steps {
			if step, ok := step.(map[string]any); ok {
				items = append(items, map[string]any{"text": step["title"], "status": step["status"]})
			}
		}
		return taskListTool, map[string]any{"items": items}, false
	case "invoke_subagent":
		role := text("Role")
		if role == "" {
			role = text("TypeName")
		}
		return subagentTool, map[string]any{"agent": role, "task": text("Prompt")}, false
	case "call_mcp_tool":
		arguments, _ := u.Args["Arguments"].(map[string]any)
		return "mcp_" + text("ServerName") + "_" + text("ToolName"), arguments, false
	}
	args = make(map[string]any, len(u.Args))
	for key, value := range u.Args {
		// agy adds a line about the call to what the tool itself takes.
		if key != "toolSummary" {
			args[key] = value
		}
	}
	if name, served = strings.CutPrefix(u.Name, "mcp_"+serverName+"_"); served {
		name, args = serve.Loaded(name, args)
	}
	return name, args, served
}

// orbCall is orbCall in the conversation: a server of the user's own may have a name that begins as
// Orb's does, and its tools are not Orb's.
func (d *Driver) orbCall(u sessionUpdate) (name string, args map[string]any, served bool) {
	name, args, served = orbCall(u, d.options.Manager.GetCWD())
	if served && !d.tools.Offers(name) {
		return u.Name, args, false
	}
	return name, args, served
}

// done and failed are the outcomes of calls agy only says have ended.
const done, failed = "Done", "The call failed"

var commandStatus = regexp.MustCompile(`^(?:Duration: [^\n]*\n)?Command (?:exited with code -?\d+|was terminated[^\n]*)\.\n+(?:Command output:\n|No output from the command\.?)`)

// outcome reads what agy reports of an ended call as the Orb tool would have answered.
func outcome(call *ai.ToolCall, u sessionUpdate) (text string, isError bool, details json.RawMessage) {
	isError = u.Status == "failed"
	var command struct {
		Output string `json:"output"`
		Code   *int   `json:"exit_code"`
	}
	if json.Unmarshal(u.Output, &text) == nil && text != "" {
		return plain(text), isError, nil
	}
	if json.Unmarshal(u.Output, &command) == nil && (command.Code != nil || command.Output != "") {
		text = strings.TrimSpace(commandStatus.ReplaceAllString(plain(command.Output), ""))
		if code := command.Code; code != nil && *code != 0 {
			text, isError = strings.TrimSpace(fmt.Sprintf("%s\n\nCommand exited with code %d", text, *code)), true
		} else if text == "" {
			text = "(no output)"
		}
		return text, isError, nil
	}
	if isError {
		return failed, true, nil
	}
	path, _ := call.Arguments["path"].(string)
	switch call.Name {
	case "write":
		return "Successfully wrote to " + path, false, nil
	case "edit":
		var changes []struct {
			Type string `json:"type"`
			Old  string `json:"oldText"`
			New  string `json:"newText"`
		}
		_ = json.Unmarshal(u.Content, &changes)
		for _, change := range changes {
			if change.Type == "diff" {
				details, _ = json.Marshal(tools.EditToolDetails{Diff: tools.GenerateDiffString(change.Old, change.New, 4).Diff})
			}
		}
		edits, _ := call.Arguments["edits"].([]any)
		return fmt.Sprintf("Successfully replaced %d block(s) in %s.", len(edits), path), false, details
	}
	return done, false, nil
}

// plain is terminal output as text: agy runs commands in a terminal of its own.
func plain(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		// A progress line is written over itself; its last state is what a reader sees.
		for _, state := range slices.Backward(strings.Split(line, "\r")) {
			if lines[i] = tools.SanitizeBashOutput(state); lines[i] != "" {
				break
			}
		}
	}
	return strings.Join(lines, "\n")
}

// orbQuestions reads agy's questions as ask_user_question takes them.
func orbQuestions(raw any) []any {
	asked, _ := raw.([]any)
	result := []any{}
	for i, one := range asked {
		question, _ := one.(map[string]any)
		options := []any{}
		labels, _ := question["options"].([]any)
		for _, label := range labels {
			options = append(options, map[string]any{"label": label})
		}
		result = append(result, map[string]any{"id": fmt.Sprint(i + 1), "question": question["question"], "options": options, "multi_select": question["is_multi_select"] == true})
	}
	return result
}

// askQuestions puts agy's questions to the user in Orb's own panel, and names the answers as agy's
// form does: the option's number under q<n>, free text under q<n>_other.
func askQuestions(ctx context.Context, args map[string]any, input extensions.InputHandler) map[string]any {
	cancel := map[string]any{"action": "cancel"}
	var request questions.Request
	raw, err := json.Marshal(args)
	if err != nil || json.Unmarshal(raw, &request) != nil {
		return cancel
	}
	const perPanel, perQuestion = 4, 8
	content := map[string]any{}
	for start := 0; start < len(request.Questions); start += perPanel {
		page := questions.Request{Questions: append([]questions.Question(nil), request.Questions[start:min(start+perPanel, len(request.Questions))]...)}
		for i, question := range page.Questions {
			if len(question.Options) > perQuestion {
				for _, option := range question.Options {
					page.Questions[i].Question += "\n- " + option.Label
				}
				page.Questions[i].Options = nil
			}
		}
		result, err := questions.Ask(ctx, page, input, panel.Draw)
		if err != nil || result.Cancelled {
			return cancel
		}
		for i, answer := range result.Answers {
			key, chosen := fmt.Sprintf("q%d", start+i+1), []string{}
			for number, option := range request.Questions[start+i].Options {
				for _, label := range answer.Selected {
					if label == option.Label {
						chosen = append(chosen, fmt.Sprint(number+1))
					}
				}
			}
			if page.Questions[i].MultiSelect {
				content[key] = chosen
			} else if len(chosen) > 0 {
				content[key] = chosen[0]
			}
			if answer.Custom != "" {
				content[key+"_other"] = answer.Custom
			}
		}
	}
	return map[string]any{"action": "accept", "content": content}
}

// nativeTool draws a call only agy can run in the transcript; Orb offers it to no model.
type nativeTool struct{ name string }

// nativeTools are agy's tools without an Orb counterpart.
var nativeTools = []string{"define_subagent", "manage_subagents", "manage_task", "run_workflow", "schedule", "send_message", "swarm"}

func (t nativeTool) Spec() engine.AgentToolSpec {
	return engine.AgentToolSpec{Name: t.name, Label: t.name, Description: "Runs inside Google Antigravity"}
}

func (t nativeTool) Execute(context.Context, string, any, engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
	return engine.AgentToolResult{}, errors.New("this tool runs only inside Google Antigravity")
}

func (t nativeTool) RenderCall(raw any) string {
	args, _ := raw.(map[string]any)
	for _, key := range []string{"Action", "Prompt", "Message", "Description", "Name", "action", "title"} {
		if detail, _ := args[key].(string); detail != "" {
			return t.name + " · " + firstLine(detail)
		}
	}
	return t.name
}

func (nativeTool) RenderResult(result engine.AgentToolResult) string {
	return ai.ContentText(result.Content)
}
