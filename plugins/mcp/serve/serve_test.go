package serve

import (
	"context"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type conversation struct{}

// A tool a harness calls over MCP runs in the turn that offered it: it sees what the turn carries
// (a chat turn's conversation, for send_file), and stops with the turn.
func TestAToolCalledOverMCPRunsInTheTurn(t *testing.T) {
	seen := make(chan any, 1)
	tool := engine.AgentToolFunc{
		AgentToolSpec: engine.AgentToolSpec{Name: "probe", Description: "probe", Parameters: ai.JSONSchema(`{"type":"object","properties":{}}`)},
		Run: func(ctx context.Context, _ string, _ any, _ engine.AgentToolUpdateCallback) (engine.AgentToolResult, error) {
			seen <- ctx.Value(conversation{})
			<-ctx.Done()
			return engine.AgentToolResult{Content: ai.ToolResultContent{&ai.TextContent{Text: "stopped"}}}, nil
		},
	}
	server := New()
	turn, endTurn := context.WithCancel(context.WithValue(t.Context(), conversation{}, "buzz:channel"))
	server.Offer(turn, engine.RunToolCallOptions{Tools: []engine.AgentTool{tool}})

	serverSide, clientSide := mcp.NewInMemoryTransports()
	if err := server.Connect(t.Context(), serverSide); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "harness", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	defer endTurn() // first, so a failing check still lets the blocked tool go

	done := make(chan error, 1)
	go func() {
		_, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "probe", Arguments: map[string]any{}})
		done <- err
	}()
	select {
	case got := <-seen:
		if got != "buzz:channel" {
			t.Fatalf("the tool saw %v, not the turn's conversation", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the tool never ran")
	}
	endTurn()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the call failed: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the call did not end with its turn")
	}
}
