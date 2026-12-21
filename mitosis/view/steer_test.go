package view

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"

	"github.com/OrdalieTech/orb/mitosis"
)

// Apps steer by default when someone sends during a run; a steer that finds no run under way is
// sent as the message it is, so a run that ended as Enter was pressed loses nothing.
func TestSteeringWithNoRunSendsTheMessage(t *testing.T) {
	c := newClient()
	var mu sync.Mutex
	var methods []string
	app := New(t.Context(), Options{
		Emit: func(m any) { c.out <- mitosis.JSON(m) },
		Name: "this tab",
		Call: func(_ context.Context, method string, params, result any) error {
			if method == "status" {
				return json.Unmarshal([]byte(`{"peer_id":"me","peers":[],"peer_states":{}}`), result)
			}
			if method != "remote" {
				return nil
			}
			p := params.(map[string]any)
			switch p["method"] {
			case "agent.describe":
				return json.Unmarshal([]byte(`{"items":[{"session_id":"s1","cwd":"/work","state":"idle"}]}`), result)
			case "conversation.describe":
				return json.Unmarshal([]byte(`{"registration_generation":"1","waits":false,"target":{"session_id":"s1","session_revision":"1"}}`), result)
			case "events.subscribe":
				return json.Unmarshal([]byte(`{"snapshot_id":"snap","messages":[],"cursor":"c1","events":[],"state":"p1"}`), result)
			case "agent.call":
				mu.Lock()
				methods = append(methods, p["params"].(mitosis.AgentCall).Method)
				mu.Unlock()
				return json.Unmarshal([]byte(`{"operation_id":"op","status":"accepted","session_id":"s1"}`), result)
			case "operations.get":
				return json.Unmarshal([]byte(`{"status":"succeeded"}`), result)
			}
			return json.Unmarshal([]byte(`{}`), result)
		},
	})
	app.Do([]byte(`{"do":"hello","budget":4}`))
	app.Do([]byte(`{"do":"visible","on":true}`))
	c.until(t, "s1 visible", func() bool {
		return slices.ContainsFunc(c.home, func(e Entry) bool { return e.Key == "i:s1" })
	})
	app.Do([]byte(`{"id":"o1","do":"open","key":"i:s1"}`))
	c.until(t, "opened", func() bool { return c.replies["o1"] != nil })
	var opened struct{ Tab string }
	_ = json.Unmarshal(c.replies["o1"], &opened)
	app.Do([]byte(`{"do":"show","tabs":["` + opened.Tab + `"]}`))
	c.until(t, "loaded", func() bool { return c.tab(opened.Tab).Loaded })

	app.Do([]byte(`{"do":"steer","tab":"` + opened.Tab + `","text":"and add tests"}`))
	c.until(t, "the steer sent as a prompt", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Contains(methods, "prompt")
	})
	mu.Lock()
	defer mu.Unlock()
	if slices.Contains(methods, "steer") {
		t.Fatalf("a steer with no run under way went out as a steer: %v", methods)
	}
}

// Commands and shell lines are never words for the model, so a steer leaves them to send.
func TestCommandsAreNotSteered(t *testing.T) {
	orbs := []Command{{Name: "skill:review"}}
	for text, want := range map[string]bool{
		"/compact":                true,
		"/compact keep the plan":  true,
		"/model":                  true,
		"/skill:review this":      true,
		"!ls -la":                 true,
		"!":                       false,
		"/tmp/out.log is empty":   false,
		"look at /compact output": false,
		"add a test":              false,
	} {
		if got := command(text, orbs); got != want {
			t.Errorf("command(%q) = %v, want %v", text, got, want)
		}
	}
}
