package view

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
)

func TestTerminalIntentsForwardToHost(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var mu sync.Mutex
	var seen []string
	replies := make(chan map[string]any, 8)

	app := New(ctx, Options{
		Name: "this iPhone",
		CWD:  "/workspace",
		Call: func(_ context.Context, method string, params, result any) error {
			if method == "status" {
				raw, _ := json.Marshal(map[string]any{"peer_id": "self-peer"})
				return json.Unmarshal(raw, result)
			}
			if method == "remote" {
				p, _ := json.Marshal(params)
				var req struct {
					PeerID string          `json:"peer_id"`
					Method string          `json:"method"`
					Params json.RawMessage `json:"params"`
				}
				_ = json.Unmarshal(p, &req)
				mu.Lock()
				seen = append(seen, req.Method)
				mu.Unlock()
				var out any
				switch req.Method {
				case "host.terminal.open":
					out = map[string]any{"terminal_id": "term-1"}
				case "host.terminal.read":
					out = map[string]any{"data": []byte("hello"), "offset": 5, "done": false}
				default:
					out = map[string]any{}
				}
				b, _ := json.Marshal(out)
				return json.Unmarshal(b, result)
			}
			return nil
		},
		Emit: func(m any) {
			b, _ := json.Marshal(m)
			var obj map[string]any
			if json.Unmarshal(b, &obj) == nil && obj["t"] == "reply" {
				replies <- obj
			}
		},
	})

	sendIntent := func(id string, payload map[string]any) map[string]any {
		payload["id"] = id
		b, _ := json.Marshal(payload)
		app.Do(b)
		r := <-replies
		if r["error"] != nil {
			t.Fatalf("intent %s failed: %v", id, r["error"])
		}
		return r
	}

	r := sendIntent("1", map[string]any{"do": "terminal.open", "machine": "self-peer", "cols": 80, "rows": 24})
	res := r["result"].(map[string]any)
	if res["terminal_id"] != "term-1" {
		t.Fatalf("terminal_id = %v, want term-1", res["terminal_id"])
	}
	sendIntent("2", map[string]any{"do": "terminal.write", "machine": "self-peer", "terminal_id": "term-1", "data": []byte("ls\n")})
	sendIntent("3", map[string]any{"do": "terminal.resize", "machine": "self-peer", "terminal_id": "term-1", "cols": 100, "rows": 32})
	sendIntent("4", map[string]any{"do": "terminal.read", "machine": "self-peer", "terminal_id": "term-1", "offset": 0})
	sendIntent("5", map[string]any{"do": "terminal.close", "machine": "self-peer", "terminal_id": "term-1"})

	mu.Lock()
	defer mu.Unlock()
	if len(seen) < 5 {
		t.Fatalf("expected 5 terminal host calls, got %v", seen)
	}
}
