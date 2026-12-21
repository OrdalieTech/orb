package mcp

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/OrdalieTech/orb/agent/extensions"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// bridge is an app's local MCP bridge on a fixed address, as Buzz's: it can stop and start
// again on the same port, each start a new server that knows none of the old sessions.
type bridge struct {
	t    *testing.T
	addr string
	http *http.Server
}

func (b *bridge) start() {
	b.t.Helper()
	server := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "bridge", Version: "1"}, nil)
	addTextTool(server, "ping")
	listener, err := net.Listen("tcp", b.addr)
	if err != nil {
		b.t.Fatal(err)
	}
	b.addr = listener.Addr().String()
	b.http = &http.Server{Handler: mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server { return server }, nil)}
	go func() { _ = b.http.Serve(listener) }()
}

func (b *bridge) stop() { _ = b.http.Close() }

// A server reached over HTTP that restarts, or is down for a while, is reached again: a call
// that never got to it reconnects and is sent once more, instead of every later call failing
// on the dead session until the conversation ends (Buzz's bridge on the Mac, 2026-12-21).
func TestAnHTTPServerThatRestartsIsReachedAgain(t *testing.T) {
	b := &bridge{t: t, addr: "127.0.0.1:0"}
	b.start()
	defer func() { b.stop() }()
	manager := NewManager(t.TempDir(), []testServer{{Name: "buzz", URL: "http://" + b.addr}})
	runner, active := registerManager(t, manager)
	defer closeManager(t, manager)
	tools := runner.AllRegisteredTools()
	if len(tools) != 1 {
		t.Fatalf("tools = %d, status = %#v", len(tools), manager.Status())
	}
	active.set([]string{tools[0].Definition.Name})
	call := func(id string) (string, error) {
		result, err := extensions.WrapRegisteredTool(tools[0], runner).Execute(context.Background(), id, map[string]any{}, nil)
		return contentText(result.Content), err
	}
	if text, err := call("first"); err != nil || text != "ping" {
		t.Fatalf("first call: %q, %v", text, err)
	}

	// Restarted between two calls: the old session is unknown to it, the call still lands.
	b.stop()
	b.start()
	if text, err := call("after-restart"); err != nil || text != "ping" {
		t.Fatalf("after a restart: %q, %v (status %#v)", text, err, manager.Status())
	}

	// Down: the call fails, and the server is marked for a new connection.
	b.stop()
	if _, err := call("while-down"); err == nil {
		t.Fatal("a call to a stopped bridge succeeded")
	}
	if status := manager.Status()[0]; status.State != ServerFailed {
		t.Fatalf("a refused call left a connected-looking server: %#v", status)
	}
	// Back on the same port: the next call reaches it.
	b.start()
	if text, err := call("back"); err != nil || text != "ping" {
		t.Fatalf("once back: %q, %v (status %#v)", text, err, manager.Status())
	}
}

// A server the ACP client lent the session and shut (Buzz Desktop closes its bridge after 15 idle
// minutes) says so, so the agent tells the user rather than scheduling retries.
func TestAServerTheClientClosedSaysItWillNotComeBack(t *testing.T) {
	b := &bridge{t: t, addr: "127.0.0.1:0"}
	b.start()
	entries := []Entry{{Name: "buzz", Source: "ACP client", Scope: "session", Config: ServerConfig{URL: "http://" + b.addr, Exposure: ExposureDirect}}}
	manager := newManager(t.TempDir(), func(string, bool) ([]Entry, []string) { return entries, nil })
	manager.configure(t.TempDir(), entries)
	runner, active := registerManager(t, manager)
	defer closeManager(t, manager)
	tools := runner.AllRegisteredTools()
	if len(tools) != 1 {
		t.Fatalf("tools = %d, status = %#v", len(tools), manager.Status())
	}
	active.set([]string{tools[0].Definition.Name})
	b.stop()
	_, err := extensions.WrapRegisteredTool(tools[0], runner).Execute(context.Background(), "closed", map[string]any{}, nil)
	if err == nil || !strings.Contains(err.Error(), "came from the app that opened this conversation") {
		t.Fatalf("error %v does not say the client closed it", err)
	}
}
