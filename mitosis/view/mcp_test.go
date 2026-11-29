package view

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"

	"github.com/OrdalieTech/orb/mitosis"
)

type fakeMCPHost struct {
	mu          sync.Mutex
	servers     []MCPServer
	errors      []string
	calls       []string
	lastAdd     map[string]any
	lastToggle  map[string]any
	lastLogout  map[string]any
	lastRemove  map[string]any
	loginStart  map[string]any
	loginPolled int
}

func (f *fakeMCPHost) call(_ context.Context, method string, params, result any) error {
	raw, _ := json.Marshal(params)
	var p map[string]any
	_ = json.Unmarshal(raw, &p)

	switch method {
	case "status":
		return json.Unmarshal([]byte(`{"peer_id":"p0","peers":[],"peer_states":{"p0":"connected"}}`), result)
	case "remote":
		rmethod, _ := p["method"].(string)
		rparams, _ := p["params"].(map[string]any)
		f.mu.Lock()
		defer f.mu.Unlock()
		switch rmethod {
		case "agent.describe":
			return json.Unmarshal([]byte(`{"items":[]}`), result)
		case "mitosis.ping":
			return json.Unmarshal([]byte(`{"name":"mac"}`), result)
		case "host.sessions":
			return json.Unmarshal([]byte(`{"host":"mac","version":"1.0","items":[]}`), result)
		case "host.mcp.list":
			f.calls = append(f.calls, rmethod)
			b, _ := json.Marshal(map[string]any{"servers": f.servers, "errors": f.errors})
			return json.Unmarshal(b, result)
		case "host.mcp.add":
			f.calls = append(f.calls, rmethod)
			f.lastAdd = rparams
			name, _ := rparams["name"].(string)
			url, _ := rparams["url"].(string)
			f.servers = append(f.servers, MCPServer{
				Name:      name,
				Transport: "http",
				Target:    url,
				URL:       url,
				Enabled:   true,
				OAuth:     true,
			})
			return json.Unmarshal([]byte(`{"ok":true}`), result)
		case "host.mcp.toggle":
			f.calls = append(f.calls, rmethod)
			f.lastToggle = rparams
			name, _ := rparams["name"].(string)
			enabled, _ := rparams["enabled"].(bool)
			for i := range f.servers {
				if f.servers[i].Name == name {
					f.servers[i].Enabled = enabled
				}
			}
			return json.Unmarshal([]byte(`{"ok":true}`), result)
		case "host.mcp.logout":
			f.calls = append(f.calls, rmethod)
			f.lastLogout = rparams
			name, _ := rparams["name"].(string)
			for i := range f.servers {
				if f.servers[i].Name == name {
					f.servers[i].SignedIn = false
				}
			}
			return json.Unmarshal([]byte(`{"ok":true}`), result)
		case "host.mcp.remove":
			f.calls = append(f.calls, rmethod)
			f.lastRemove = rparams
			name, _ := rparams["name"].(string)
			f.servers = slices.DeleteFunc(f.servers, func(s MCPServer) bool { return s.Name == name })
			return json.Unmarshal([]byte(`{"ok":true}`), result)
		case "host.login.start":
			f.calls = append(f.calls, rmethod)
			f.loginStart = rparams
			return json.Unmarshal([]byte(`{"login_id":"l-mcp-1"}`), result)
		case "host.login.poll":
			f.loginPolled++
			if f.loginPolled == 1 {
				return json.Unmarshal([]byte(`{"events":[{"type":"auth_url","url":"https://auth.notion.so/authorize","instructions":"Sign in to Notion"}],"cursor":1,"done":false}`), result)
			}
			return json.Unmarshal([]byte(`{"events":[{"type":"done"}],"cursor":2,"done":true}`), result)
		default:
			return mitosis.Fail("method_not_found")
		}
	}
	return nil
}

func TestMCPIntentsAndOAuthLogin(t *testing.T) {
	host := &fakeMCPHost{
		servers: []MCPServer{
			{
				Name:      "linear",
				Transport: "http",
				Target:    "https://mcp.linear.app/mcp",
				URL:       "https://mcp.linear.app/mcp",
				Enabled:   true,
				OAuth:     true,
				SignedIn:  true,
			},
		},
		errors: []string{"broken: missing url"},
	}

	c := newClient()
	app := New(t.Context(), Options{
		Call: host.call,
		Name: "mac",
		Emit: func(msg any) {
			c.out <- mitosis.JSON(msg)
		},
	})

	// Wait until self is known and builtins include /mcp.
	c.until(t, "state ready with mcp command", func() bool {
		return c.state.Self == "p0" && slices.ContainsFunc(c.state.Commands, func(cmd Command) bool {
			return cmd.Name == "mcp" && cmd.Now
		})
	})
	if got := navigation("mcp"); got != "mcp" {
		t.Fatalf("navigation(mcp) = %q, want %q", got, "mcp")
	}

	// 1. do: "mcp" lists servers and errors.
	app.Do(mitosis.JSON(map[string]any{"id": "m1", "do": "mcp"}))
	c.until(t, "mcp list reply", func() bool { _, ok := c.replies["m1"]; return ok })
	var listRes struct {
		Servers []MCPServer `json:"servers"`
		Errors  []string    `json:"errors"`
	}
	if err := json.Unmarshal(c.replies["m1"], &listRes); err != nil {
		t.Fatalf("unmarshal mcp list: %v", err)
	}
	if len(listRes.Servers) != 1 || listRes.Servers[0].Name != "linear" || !listRes.Servers[0].SignedIn {
		t.Fatalf("unexpected servers: %+v", listRes.Servers)
	}
	if !slices.Equal(listRes.Errors, []string{"broken: missing url"}) {
		t.Fatalf("unexpected errors: %v", listRes.Errors)
	}

	// 2. do: "mcp.add" forwards all fields.
	app.Do(mitosis.JSON(map[string]any{
		"id":          "m2",
		"do":          "mcp.add",
		"name":        "notion",
		"url":         "https://mcp.notion.com/mcp",
		"headers":     map[string]string{"X-Team": "eng"},
		"token":       "tok_123",
		"description": "Notion workspace",
		"exposure":    "search",
	}))
	c.until(t, "mcp.add reply", func() bool { _, ok := c.replies["m2"]; return ok })
	host.mu.Lock()
	if host.lastAdd["name"] != "notion" || host.lastAdd["url"] != "https://mcp.notion.com/mcp" ||
		host.lastAdd["token"] != "tok_123" || host.lastAdd["description"] != "Notion workspace" ||
		host.lastAdd["exposure"] != "search" {
		host.mu.Unlock()
		t.Fatalf("unexpected mcp.add params: %+v", host.lastAdd)
	}
	host.mu.Unlock()

	// 3. do: "mcp.toggle" forwards name + enabled.
	app.Do(mitosis.JSON(map[string]any{"id": "m3", "do": "mcp.toggle", "name": "notion", "on": false}))
	c.until(t, "mcp.toggle reply", func() bool { _, ok := c.replies["m3"]; return ok })
	host.mu.Lock()
	if host.lastToggle["name"] != "notion" || host.lastToggle["enabled"] != false {
		host.mu.Unlock()
		t.Fatalf("unexpected mcp.toggle params: %+v", host.lastToggle)
	}
	host.mu.Unlock()

	// 4. do: "mcp.logout" forwards name.
	app.Do(mitosis.JSON(map[string]any{"id": "m4", "do": "mcp.logout", "name": "linear"}))
	c.until(t, "mcp.logout reply", func() bool { _, ok := c.replies["m4"]; return ok })
	host.mu.Lock()
	if host.lastLogout["name"] != "linear" {
		host.mu.Unlock()
		t.Fatalf("unexpected mcp.logout params: %+v", host.lastLogout)
	}
	host.mu.Unlock()

	// 5. do: "mcp.remove" forwards name.
	app.Do(mitosis.JSON(map[string]any{"id": "m5", "do": "mcp.remove", "name": "notion"}))
	c.until(t, "mcp.remove reply", func() bool { _, ok := c.replies["m5"]; return ok })
	host.mu.Lock()
	if host.lastRemove["name"] != "notion" {
		host.mu.Unlock()
		t.Fatalf("unexpected mcp.remove params: %+v", host.lastRemove)
	}
	host.mu.Unlock()

	// 6. do: "login" with provider: "mcp:notion" and auth: "oauth".
	app.Do(mitosis.JSON(map[string]any{"id": "l1", "do": "login", "provider": "mcp:notion", "auth": "oauth"}))
	c.until(t, "mcp oauth login done", func() bool {
		return c.state.Login != nil && c.state.Login.Provider == "mcp:notion" && c.state.Login.State == "done"
	})
	host.mu.Lock()
	if host.loginStart["provider"] != "mcp:notion" || host.loginStart["method"] != "oauth" {
		host.mu.Unlock()
		t.Fatalf("unexpected login.start params: %+v", host.loginStart)
	}
	host.mu.Unlock()
}
