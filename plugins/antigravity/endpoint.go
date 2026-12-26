package antigravity

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"maps"
	"net"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
)

// serverName is how Orb's tool server is called in agy, which names its tools mcp_orb_<tool>.
const serverName = "orb"

// endpoint is where agy reaches Orb's tool server: on this machine only, with a token agy is given.
type endpoint struct {
	url, token string
	close      func()
}

func listen(handler http.Handler) (*endpoint, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	e := &endpoint{url: "http://" + listener.Addr().String() + "/mcp", token: rand.Text()}
	server := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+e.token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	})}
	go func() { _ = server.Serve(listener) }()
	e.close = func() { _ = server.Close() }
	return e, nil
}

// offer serves agy the conversation's tools it has no counterpart for, each run as Orb's own loop
// runs it.
func (d *Driver) offer(ctx context.Context, agentContext engine.AgentContext, config engine.AgentLoopConfig) {
	if before := config.BeforeToolCall; before != nil {
		config.BeforeToolCall = func(ctx context.Context, call engine.BeforeToolCallContext) (*engine.BeforeToolCallResult, error) {
			defer d.ask()()
			return before(ctx, call)
		}
	}
	d.tools.OfferSession(ctx, agentContext, config, func(name string) bool {
		_, own := covered[name]
		return own
	})
}

// served matches a call Orb runs for agy to the one agy announced, which gets what Orb's own loop would
// show of it: its progress, then its whole outcome.
func (d *Driver) served(ran *ai.ToolCall) (engine.AgentToolUpdateCallback, func(engine.AgentToolCallOutcome)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.turn
	if t == nil {
		return nil, func(engine.AgentToolCallOutcome) {}
	}
	announced := t.running()
	index := slices.IndexFunc(announced, func(c *call) bool {
		return !c.served && c.Name == ran.Name && maps.EqualFunc(c.Arguments, ran.Arguments, func(a, b any) bool { return reflect.DeepEqual(a, b) })
	})
	if index < 0 {
		return nil, func(engine.AgentToolCallOutcome) {}
	}
	c := announced[index]
	c.served, ran.ID = true, c.ID
	update := func(partial engine.AgentToolResult) {
		d.mu.Lock()
		defer d.mu.Unlock()
		if t.calls[c.ID] == c && c.outcome == nil {
			t.send(engine.ToolExecutionUpdateEvent{ToolCallID: c.ID, ToolName: c.Name, Args: c.Arguments, PartialResult: partial})
		}
	}
	return update, func(outcome engine.AgentToolCallOutcome) {
		d.mu.Lock()
		defer d.mu.Unlock()
		c.outcome = &outcome
	}
}

// sessionParams is what every agy session of the conversation opens with.
func (d *Driver) sessionParams() (map[string]any, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.endpoint == nil {
		served, err := listen(d.tools.Handler())
		if err != nil {
			return nil, err
		}
		d.endpoint = served
	}
	native := map[string]any{"eagerMcpServers": []string{serverName}}
	if instructions := strings.TrimSpace(d.options.Context); instructions != "" {
		native["systemPrompt"] = map[string]any{"append": instructions}
	}
	return map[string]any{
		"cwd": d.options.Manager.GetCWD(),
		"mcpServers": []any{map[string]any{"type": "http", "name": serverName, "url": d.endpoint.url,
			"headers": []any{map[string]any{"name": "Authorization", "value": "Bearer " + d.endpoint.token}}}},
		"_meta": map[string]any{"antigravity": native},
	}, nil
}
