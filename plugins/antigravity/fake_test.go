package antigravity

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	work "github.com/OrdalieTech/orb/plugins/activity"
)

// fakeAgy speaks ACP as agy 1.6.4 does, over in-memory pipes; a test scripts its turns.
type fakeAgy struct {
	turn func(*fakeTurn)     // what each prompt does; nil answers "agy-reply"
	fail map[string]string   // the error, as JSON, a method answers with
	read func(method string) // holds up the reading of what follows

	mu       sync.Mutex
	sessions map[string]bool
	requests []string // each request but the prompts, with what identifies it
	prompts  []string
	servers  []fakeServer // the tool servers the last session was given
	spawns   atomic.Int32
	closes   atomic.Int32
}

type fakeServer struct {
	URL     string `json:"url"`
	Headers []struct{ Name, Value string }
}

// fakeTurn is one prompt under way.
type fakeTurn struct {
	f         *fakeAgy
	env       []string
	session   string
	text      string
	number    int           // of the prompt, from 1
	cancelled chan struct{} // closed by session/cancel
	joined    chan struct{} // closed when a later prompt takes over
	write     func(any)
	asked     func(method string, params any) json.RawMessage
	hangUp    func(stderr string)
	end       func(reason string)
}

func (t *fakeTurn) update(fields map[string]any) {
	t.write(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": t.session, "update": fields}})
}

func (t *fakeTurn) say(step int, text string) {
	t.update(map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": fmt.Sprint("step-", step), "content": map[string]any{"type": "text", "text": text}})
}

func (t *fakeTurn) think(step int, text string) {
	t.update(map[string]any{"sessionUpdate": "agent_thought_chunk", "messageId": fmt.Sprint("step-", step), "content": map[string]any{"type": "text", "text": text}})
}

// spent reports the context's size and the prompt's use so far, as agy does after each model call.
func (t *fakeTurn) spent(context, input, output int) {
	t.update(map[string]any{"sessionUpdate": "usage_update", "used": context, "size": DefaultContextWindow,
		"_meta": map[string]any{"antigravity": map[string]any{"turnUsage": map[string]any{"inputTokens": input, "outputTokens": output, "totalTokens": input + output}}}})
}

func (t *fakeTurn) call(id, name string, args map[string]any) {
	t.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "name": name, "args": args, "status": "in_progress"})
}

func (t *fakeTurn) done(id, name, status string, output any) {
	t.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "name": name, "status": status, "rawOutput": output})
}

// allowed asks for a call as agy does, and reports the answer.
func (t *fakeTurn) allowed(id, name string, args map[string]any) bool {
	return strings.Contains(string(t.asked("session/request_permission", map[string]any{"sessionId": t.session, "toolCall": map[string]any{"toolCallId": id, "name": name, "args": args},
		"options": []any{map[string]any{"optionId": "allow", "kind": "allow_once"}, map[string]any{"optionId": "deny", "kind": "reject_once"}}})), `"allow"`)
}

// log writes to a session's log as agy does beside ACP.
func (t *fakeTurn) log(session string, entry map[string]any) {
	path := filepath.Join(dataDir(t.env), "brain", session, ".system_generated", "logs", "transcript.jsonl")
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	defer func() { _ = file.Close() }()
	line, _ := json.Marshal(entry)
	_, _ = file.Write(append(line, '\n'))
}

func (f *fakeAgy) spawn(_ string, env []string) (*acpProcess, error) {
	f.spawns.Add(1)
	fromOrb, stdin := io.Pipe()
	stdout, toOrb := io.Pipe()
	var stderr atomic.Value
	stderr.Store("")
	go f.serve(env, fromOrb, toOrb, func(said string) {
		stderr.Store(said)
		_ = toOrb.Close()
	})
	return &acpProcess{stdin: stdin, stdout: stdout, stderr: func() string { return stderr.Load().(string) },
		close: sync.OnceFunc(func() {
			f.closes.Add(1)
			_ = stdin.Close()
			_ = stdout.Close()
		})}, nil
}

func (f *fakeAgy) serve(env []string, in io.Reader, out io.Writer, hangUp func(string)) {
	var writing, answering sync.Mutex
	write := func(value any) {
		data, _ := json.Marshal(value)
		writing.Lock()
		defer writing.Unlock()
		_, _ = out.Write(append(data, '\n'))
	}
	answers, questions := map[string]chan json.RawMessage{}, 0
	ask := func(method string, params any) json.RawMessage {
		answering.Lock()
		questions++
		id, answer := fmt.Sprint(questions), make(chan json.RawMessage, 1)
		answers[id] = answer
		answering.Unlock()
		write(map[string]any{"jsonrpc": "2.0", "id": questions, "method": method, "params": params})
		return <-answer
	}
	var running *fakeTurn
	for reader := bufio.NewReader(in); ; {
		frame, err := readFrame(reader, maxRPCFrameBytes)
		if err != nil {
			return
		}
		var message rpcMessage
		if json.Unmarshal(frame, &message) != nil {
			continue
		}
		if message.Method == "" {
			answering.Lock()
			answers[string(message.ID)] <- message.Result
			answering.Unlock()
			continue
		}
		var params struct {
			SessionID string           `json:"sessionId"`
			ConfigID  string           `json:"configId"`
			Value     string           `json:"value"`
			Prompt    []acpPromptBlock `json:"prompt"`
			Servers   []fakeServer     `json:"mcpServers"`
			Meta      struct {
				Jetbrains struct {
					Air struct {
						Fork struct {
							MessageID string `json:"messageId"`
						} `json:"fork"`
					} `json:"air"`
				} `json:"jetbrains"`
			} `json:"_meta"`
		}
		_ = json.Unmarshal(message.Params, &params)
		f.mu.Lock()
		failure := f.fail[message.Method]
		if message.Method != "session/prompt" && message.Method != "initialize" {
			f.requests = append(f.requests, strings.Join(strings.Fields(strings.Join([]string{message.Method, params.SessionID, params.ConfigID, params.Value, params.Meta.Jetbrains.Air.Fork.MessageID}, " ")), " "))
		}
		if params.Servers != nil {
			f.servers = params.Servers
		}
		held := f.sessions[params.SessionID]
		f.mu.Unlock()
		if f.read != nil {
			f.read(message.Method)
		}
		answer := func(result any) { write(map[string]any{"jsonrpc": "2.0", "id": message.ID, "result": result}) }
		if failure != "" {
			write(map[string]any{"jsonrpc": "2.0", "id": message.ID, "error": json.RawMessage(failure)})
			continue
		}
		switch message.Method {
		case "session/resume", "session/fork":
			if !held {
				write(map[string]any{"jsonrpc": "2.0", "id": message.ID, "error": map[string]any{"code": -32603, "message": "session not found"}})
				continue
			}
			if message.Method == "session/resume" {
				answer(map[string]any{"sessionId": params.SessionID, "configOptions": fakeOptions})
				continue
			}
			fallthrough
		case "session/new":
			f.mu.Lock()
			if f.sessions == nil {
				f.sessions = map[string]bool{}
			}
			id := fmt.Sprint("agy-", len(f.sessions)+1)
			f.sessions[id] = true
			f.mu.Unlock()
			answer(map[string]any{"sessionId": id, "configOptions": fakeOptions})
		case "session/cancel":
			if running != nil {
				close(running.cancelled)
				running = nil
			}
		case "session/prompt":
			var text []string
			for _, block := range params.Prompt {
				text = append(text, block.Text)
			}
			turn := &fakeTurn{f: f, env: env, session: params.SessionID, text: strings.Join(text, "\n"), cancelled: make(chan struct{}), joined: make(chan struct{}), write: write, asked: ask, hangUp: hangUp}
			var once sync.Once
			turn.end = func(reason string) { once.Do(func() { answer(map[string]any{"stopReason": reason}) }) }
			if running != nil {
				running.end("end_turn")
				close(running.joined)
			}
			running = turn
			f.mu.Lock()
			f.prompts = append(f.prompts, turn.text)
			turn.number = len(f.prompts)
			f.mu.Unlock()
			go func() {
				if f.turn == nil {
					turn.say(turn.number, "agy-reply")
				} else {
					f.turn(turn)
				}
				turn.end("end_turn")
			}()
		default:
			// agy also tells of the change it was asked for.
			write(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": params.SessionID,
				"update": map[string]any{"sessionUpdate": "config_option_update", "configOptions": fakeOptions}}})
			answer(map[string]any{})
		}
	}
}

var fakeOptions = []map[string]any{
	{"id": "mode", "category": "mode", "currentValue": "yolo", "options": []any{map[string]any{"value": "default"}, map[string]any{"value": "yolo"}}},
	{"id": "model", "category": "model", "currentValue": "gemini-4-carbon", "options": []any{map[string]any{"value": "gemini-4-neon"}, map[string]any{"value": "gemini-4-carbon"}}},
	{"id": "thought_level", "category": "thought_level", "currentValue": "medium", "options": []any{map[string]any{"value": "low"}, map[string]any{"value": "medium"}, map[string]any{"value": "high"}}},
}

func (f *fakeAgy) said() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.prompts)
}

func (f *fakeAgy) asked(prefix string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(f.requests), func(request string) bool { return !strings.HasPrefix(request, prefix) })
}

// fakeTool is a tool of the session as extensions register them.
type fakeTool struct {
	name string
	run  func(args map[string]any, update engine.AgentToolUpdateCallback) (engine.AgentToolResult, error)
}

func (t fakeTool) Spec() engine.AgentToolSpec {
	return engine.AgentToolSpec{Name: t.name, Label: t.name, Description: "The " + t.name + " tool", Parameters: ai.JSONSchema(`{"type":"object"}`)}
}

func (t fakeTool) Execute(_ context.Context, _ string, args any, update engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
	values, _ := args.(map[string]any)
	return t.run(values, update)
}

func ran(text string) engine.AgentToolResult {
	return engine.AgentToolResult{Content: textResult(text)}
}

// conversation is an Orb conversation on a fake agy, with Orb's own tools on as usual.
type conversation struct {
	*engine.Agent
	t       *testing.T
	manager *session.SessionManager
	driver  *Driver
	mu      sync.Mutex
	events  []engine.AgentEvent
	jobs    []work.Record
}

func converse(t *testing.T, f *fakeAgy, manager *session.SessionManager, options ...func(*Options, *[]engine.AgentOption)) *conversation {
	t.Helper()
	c, home := &conversation{t: t, manager: manager}, t.TempDir()
	config := Options{Manager: manager, Env: []string{"HOME=" + home, "USERPROFILE=" + home}, spawn: f.spawn, Activity: func(record work.Record) {
		c.mu.Lock()
		c.jobs = append(c.jobs, record)
		c.mu.Unlock()
	}}
	var tools []engine.AgentTool
	for _, name := range []string{"bash", "read", "write", "edit"} {
		tools = append(tools, fakeTool{name: name})
	}
	agentOptions := []engine.AgentOption{engine.WithInitialState(engine.AgentState{Model: neon, ThinkingLevel: engine.ThinkingXHigh, Tools: tools, Messages: manager.ContextMessages()})}
	for _, option := range options {
		option(&config, &agentOptions)
	}
	driver, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	c.driver, c.Agent = driver, engine.NewAgent(native, agentOptions...)
	c.SetSessionLoop(gemini, driver.Loop)
	c.Subscribe(func(_ context.Context, event engine.AgentEvent) error {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.events = append(c.events, event)
		if end, ok := event.(engine.MessageEndEvent); ok {
			if _, err := manager.AppendMessage(end.Message); err != nil {
				t.Error(err)
			}
		}
		return nil
	})
	return c
}

func memory(t *testing.T) *session.SessionManager {
	t.Helper()
	manager, err := session.InMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func (c *conversation) say(text string) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := c.Prompt(ctx, text); err != nil {
		c.t.Fatalf("%q: %v", text, err)
	}
	if ctx.Err() != nil {
		c.t.Fatalf("%q did not end", text)
	}
}

// messages is what was said, without the system prompt.
func (c *conversation) messages() engine.AgentMessages {
	return slices.DeleteFunc(slices.Clone(c.State().Messages), func(message engine.AgentMessage) bool { _, system := message.(*ai.SystemMessage); return system })
}

// transcript is what the conversation holds after its first from messages, a line for each.
func (c *conversation) transcript(from int) []string {
	var lines []string
	for _, message := range c.messages()[from:] {
		switch message := message.(type) {
		case *ai.UserMessage:
			text, _ := userContent(message)
			lines = append(lines, "user: "+text)
		case *ai.AssistantMessage:
			line := "gemini:"
			if message.Provider != Name {
				line = "native:"
			}
			for _, block := range message.Content {
				switch block := block.(type) {
				case *ai.TextContent:
					line += " " + block.Text
				case *ai.ThinkingContent:
					line += " (" + block.Thinking + ")"
				case *ai.ToolCall:
					line += " " + block.Name + formatArgs(block.Arguments)
				}
			}
			if message.ErrorMessage != nil {
				line += " " + string(message.StopReason) + ": " + *message.ErrorMessage
			}
			lines = append(lines, line)
		case *ai.ToolResultMessage:
			line := message.ToolName + " →"
			if message.IsError {
				line = message.ToolName + " ✗"
			}
			lines = append(lines, line+" "+ai.ContentText(message.Content))
		case *harness.CustomMessage:
			lines = append(lines, fmt.Sprint("notice: ", message.Content))
		default:
			lines = append(lines, fmt.Sprintf("%T", message))
		}
	}
	return lines
}

func formatArgs(args map[string]any) string {
	var parts []string
	for _, name := range slices.Sorted(maps.Keys(args)) {
		parts = append(parts, fmt.Sprint(args[name]))
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

func (c *conversation) expect(from int, want ...string) {
	c.t.Helper()
	got := c.transcript(from)
	if !slices.Equal(got, want) {
		c.t.Fatalf("transcript:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

var (
	neon  = &defaultModels[0]
	other = &ai.Model{ID: "native", Name: "Native", API: "faux", Provider: "faux"}
)

// native is a model Orb runs itself; it answers with the number of messages it was given.
func native(_ context.Context, model *ai.Model, request ai.Context, _ *ai.SimpleStreamOptions) (ai.AssistantMessageEventStream, error) {
	reply := &ai.AssistantMessage{API: model.API, Provider: model.Provider, Model: model.ID, StopReason: ai.StopReasonStop, Timestamp: 1,
		Content: ai.AssistantContent{&ai.TextContent{Text: fmt.Sprintf("native-reply to %d", len(request.Messages))}}}
	return func(yield func(ai.AssistantMessageEvent, error) bool) {
		if yield(ai.StartEvent{Partial: reply}, nil) {
			yield(ai.DoneEvent{Reason: ai.StopReasonStop, Message: reply}, nil)
		}
	}, nil
}
