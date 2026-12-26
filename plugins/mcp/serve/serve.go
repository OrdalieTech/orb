// Package serve offers an Orb session's tools to another agent harness over
// MCP, the protocol harnesses take outside tools through. The harness
// integration chooses the tools (those its harness lacks) and carries the
// messages, over its own channel with a Pipe or over any go-sdk transport.
// Each call runs through engine.RunToolCall, so argument validation and the
// session's tool-call hooks, Orb's permission policy among them, apply as in
// Orb's own loop.
package serve

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// loadedTool calls a tool that joined the offer after a harness that lists the tools once had listed them.
const loadedTool = "call_loaded_tool"

// Implementation is how Orb names itself to MCP peers, as client and as server.
var Implementation = mcp.Implementation{Name: "orb", Version: "0.1.0"}

// Server is one session's tool server; each harness connection is a session of it.
type Server struct {
	// Follow, set before the first offer, hears of each call as it starts, which it may give the
	// harness's own ID, then what the call reports as it runs and as it ends.
	Follow func(call *ai.ToolCall) (progress engine.AgentToolUpdateCallback, ended func(engine.AgentToolCallOutcome))

	server *mcp.Server
	mu     sync.Mutex
	turn   context.Context
	run    engine.RunToolCallOptions
	// ran is called after each call, whose tool may have changed what the session offers.
	ran func()
	// offered keys each tool on offer by what the harness saw of it.
	offered map[string]string
	// untold are the tools on offer a harness that lists them once has not heard of; nil for a
	// harness that follows the changes.
	untold map[string]string
}

// New is the server of a harness that follows changes to the tool list.
func New() *Server {
	implementation := Implementation
	// Tools come and go with the session, so the capability is declared up front.
	options := &mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{ListChanged: true}}}
	return &Server{server: mcp.NewServer(&implementation, options), turn: context.Background(), offered: map[string]string{}}
}

// NewListedOnce is the server of a harness that lists the tools only as it connects: the result of
// the call that loads others describes them, and one more tool calls them.
func NewListedOnce() *Server {
	s := New()
	s.untold = map[string]string{}
	s.server.AddTool(&mcp.Tool{Name: loadedTool, Description: "Calls a tool that another tool loaded during this conversation, as that tool's result describes it.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string","description":"Name of the loaded tool."},"arguments":{"type":"object","description":"The loaded tool's own arguments."}},"required":["name","arguments"]}`)}, s.call)
	s.server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, request mcp.Request) (mcp.Result, error) {
			if method == "tools/list" {
				s.mu.Lock()
				clear(s.untold)
				s.mu.Unlock()
			}
			return next(ctx, method, request)
		}
	})
	return s
}

// Loaded reads a harness's call of the tool that calls loaded ones as the call it stands for.
func Loaded(name string, arguments map[string]any) (string, map[string]any) {
	loaded, ok := arguments["name"].(string)
	if name != loadedTool || !ok {
		return name, arguments
	}
	arguments, _ = arguments["arguments"].(map[string]any)
	return loaded, arguments
}

// Stale reports tools on offer that a harness that lists them once can only learn of by connecting again.
func (s *Server) Stale() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.untold) > 0
}

// Offers reports whether name is a tool on offer.
func (s *Server) Offers(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.offered[name]
	return ok
}

// OfferSession puts a session's tools on offer for one run of its loop, except those the harness has
// counterparts for. A tool that loads others, as tool_search does, puts them on offer at once.
func (s *Server) OfferSession(ctx context.Context, session engine.AgentContext, config engine.AgentLoopConfig, covered func(name string) bool) {
	offer := func(tools []engine.AgentTool) {
		tools = slices.DeleteFunc(slices.Clone(tools), func(tool engine.AgentTool) bool { return covered(tool.Spec().Name) })
		s.Offer(ctx, engine.RunToolCallOptions{Tools: tools, Context: session, Model: config.Model, BeforeToolCall: config.BeforeToolCall, AfterToolCall: config.AfterToolCall})
	}
	offer(session.Tools)
	if config.PrepareNextTurn == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ran = func() {
		if next, err := config.PrepareNextTurn(ctx, engine.PrepareNextTurnContext{Context: &session}); err == nil && next != nil && next.Context != nil && ctx.Err() == nil {
			offer(next.Context.Tools)
		}
	}
}

// Offer puts options.Tools on offer, run with options from now on and stopped
// when ctx ends, as the harness's own request may be; connected harnesses hear
// of every change to the list.
func (s *Server) Offer(ctx context.Context, options engine.RunToolCallOptions) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.turn, s.run = ctx, options
	stale := maps.Clone(s.offered)
	for _, tool := range options.Tools {
		spec := tool.Spec()
		schema, ok := inputSchema(spec.Parameters)
		if !ok {
			continue
		}
		description := cmp.Or(spec.Description, spec.Label, spec.Name)
		delete(stale, spec.Name)
		if key := description + "\x00" + string(schema); s.offered[spec.Name] != key {
			s.offered[spec.Name] = key
			if s.untold != nil {
				s.untold[spec.Name] = fmt.Sprintf("%s: %s\nparameters: %s", spec.Name, description, schema)
			}
			s.server.AddTool(&mcp.Tool{Name: spec.Name, Description: description, InputSchema: schema}, s.call)
		}
	}
	if len(stale) > 0 {
		names := slices.Collect(maps.Keys(stale))
		for _, name := range names {
			delete(s.offered, name)
			delete(s.untold, name)
		}
		s.server.RemoveTools(names...)
	}
}

// Connect serves one harness connection until its transport closes.
func (s *Server) Connect(ctx context.Context, transport mcp.Transport) error {
	_, err := s.server.Connect(ctx, transport, nil)
	return err
}

// Handler serves the harnesses that connect over streamable HTTP; its host decides who may.
func (s *Server) Handler() http.Handler {
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s.server }, nil)
}

func (s *Server) call(asked context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	s.mu.Lock()
	turn, options, ran := s.turn, s.run, s.ran
	s.mu.Unlock()
	// The tool runs in the turn, with what the turn carries (the chat conversation send_file
	// answers in, among others), and stops when the turn ends or the harness drops its request.
	// The request's context alone would lose those values: send_file then said the platform
	// takes no files.
	ctx, cancel := context.WithCancel(context.WithoutCancel(turn))
	defer cancel()
	defer context.AfterFunc(turn, cancel)()
	defer context.AfterFunc(asked, cancel)()
	arguments := map[string]any{}
	if len(request.Params.Arguments) > 0 {
		if err := json.Unmarshal(request.Params.Arguments, &arguments); err != nil {
			return failure("Arguments are not a JSON object: " + err.Error()), nil
		}
	}
	name, arguments := Loaded(request.Params.Name, arguments)
	call := &ai.ToolCall{ID: "mcp-" + rand.Text(), Name: name, Arguments: arguments}
	options.AssistantMessage = &ai.AssistantMessage{Content: ai.AssistantContent{call}}
	ended := func(engine.AgentToolCallOutcome) {}
	if s.Follow != nil {
		options.OnUpdate, ended = s.Follow(call)
	}
	outcome := engine.RunToolCall(ctx, call, options)
	ended(outcome)
	if ran != nil {
		ran()
	}
	answer := result(outcome)
	if told := s.tell(); told != "" {
		answer.Content = append(answer.Content, &mcp.TextContent{Text: told})
	}
	return answer, nil
}

// tell describes the tools a call has just loaded to a harness that will not list them.
func (s *Server) tell() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.untold) == 0 {
		return ""
	}
	text := "Call each loaded tool with " + loadedTool + ":\n\n" + strings.Join(slices.Sorted(maps.Values(s.untold)), "\n\n")
	clear(s.untold)
	return text
}

// inputSchema is a tool's parameters as MCP takes them: an object schema.
func inputSchema(parameters ai.JSONSchema) (json.RawMessage, bool) {
	raw, err := json.Marshal(parameters)
	var schema map[string]any
	if err != nil || json.Unmarshal(raw, &schema) != nil {
		return nil, false
	}
	if len(schema) == 0 {
		return json.RawMessage(`{"type":"object"}`), true
	}
	return raw, schema["type"] == "object"
}

func result(outcome engine.AgentToolCallOutcome) *mcp.CallToolResult {
	result := &mcp.CallToolResult{Content: []mcp.Content{}, IsError: outcome.IsError}
	for _, block := range outcome.Result.Content {
		switch block := block.(type) {
		case *ai.TextContent:
			result.Content = append(result.Content, &mcp.TextContent{Text: block.Text})
		case *ai.ImageContent:
			if data, err := base64.StdEncoding.DecodeString(block.Data); err == nil {
				result.Content = append(result.Content, &mcp.ImageContent{Data: data, MIMEType: block.MimeType})
			}
		}
	}
	return result
}

func failure(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, IsError: true}
}
