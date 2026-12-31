package view

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/mitosis"
)

// Switching models must not carry the previous model's thinking level (e.g. max on gpt-6.3-astra
// when moving to a model whose highest level is xhigh), while explicit thinking changes still send it.
func TestSwitchingModelOmitsOldThinkingLevel(t *testing.T) {
	c := newClient()
	calls := make(chan map[string]any, 4)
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
				return json.Unmarshal([]byte(`{
					"registration_generation":"1","waits":false,
					"target":{"session_id":"s1","session_revision":"1"},
					"provider":"openai","model":"GPT-6.3 Astra","thinking":"max",
					"models":[
						{"provider":"openai","id":"gpt-6.3-astra","name":"GPT-6.3 Astra","thinking":["low","medium","high","xhigh","max"]},
						{"provider":"antigravity","id":"gemini-4-neon","name":"Gemini Neon","thinking":["low","medium","high","xhigh"]}
					]
				}`), result)
			case "events.subscribe":
				return json.Unmarshal([]byte(`{"snapshot_id":"snap","messages":[],"cursor":"c1","events":[],"state":"p1"}`), result)
			case "agent.call":
				ac := p["params"].(mitosis.AgentCall)
				if ac.Method == "session.model" {
					var args map[string]any
					_ = json.Unmarshal(ac.Args, &args)
					calls <- args
				}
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
	c.until(t, "loaded with astra at max", func() bool {
		tab := c.tab(opened.Tab)
		return tab.Loaded && tab.Model == "openai/gpt-6.3-astra" && tab.Thinking == "max"
	})

	nextCall := func(label string) map[string]any {
		t.Helper()
		select {
		case args := <-calls:
			return args
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for %s", label)
			return nil
		}
	}

	app.Do([]byte(`{"do":"model","tab":"` + opened.Tab + `","name":"antigravity/gemini-4-neon"}`))
	gotSwitch := nextCall("model switch")
	if gotSwitch["provider"] != "antigravity" || gotSwitch["model"] != "gemini-4-neon" {
		t.Fatalf("model switch args = %v", gotSwitch)
	}
	if _, hasThinking := gotSwitch["thinking"]; hasThinking {
		t.Fatalf("model switch carried stale thinking level: %v", gotSwitch)
	}

	app.Do([]byte(`{"do":"thinking","tab":"` + opened.Tab + `","name":"high"}`))
	gotThink := nextCall("thinking change")
	if gotThink["provider"] != "openai" || gotThink["model"] != "gpt-6.3-astra" || gotThink["thinking"] != "high" {
		t.Fatalf("thinking change args = %v", gotThink)
	}
}
