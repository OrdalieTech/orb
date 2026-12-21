package view

import (
	"context"
	"encoding/json"
	"testing"
)

// A machine offers each provider's plan windows as its conversations read them, newest first, and
// never one provider's for another: a model paid by API key has no plan, only what it cost.
func TestMachinesKeepPlansByProviderAndTheirSpend(t *testing.T) {
	a := &App{self: "me", ctx: t.Context(), asked: map[*tab]bool{}, o: Options{Name: "this computer", Emit: func(any) {}, Call: func(_ context.Context, method string, params, result any) error {
		p := params.(map[string]any)
		if method != "remote" || p["method"] != "host.spend" {
			return context.Canceled
		}
		return json.Unmarshal([]byte(`{"since":1,"at":2,"providers":{"google":4.21}}`), result)
	}}}
	me, peer := &machine{id: "me", state: "connected"}, &machine{id: "peer", state: "connected"}
	a.machines = []*machine{me, peer}
	claude := &Usage{Plan: "Max", At: 100, Windows: []Window{{Name: "5h", Left: 16}}}
	newer := &Usage{Plan: "Max", At: 200, Windows: []Window{{Name: "5h", Left: 40}}}
	codex := &Usage{Plan: "Pro", At: 150, Windows: []Window{{Name: "5h", Left: 90}}}
	a.tabs = []*tab{
		{a: a, Tab: Tab{ID: "1", Peer: "me", Model: "claude-sessions/opus", Usage: claude}},
		{a: a, Tab: Tab{ID: "2", Peer: "me", Model: "claude-sessions/sonnet", Usage: newer}},
		{a: a, Tab: Tab{ID: "3", Peer: "me", Model: "google/gemini-4-neon"}},
		{a: a, Tab: Tab{ID: "4", Peer: "peer", Model: "openai-codex/gpt-6.2-sol", Usage: codex}},
	}
	a.loadSpend(me)
	machines, _ := a.machinesState()
	mine, theirs := machines[0], machines[1]
	if len(mine.Plans) != 1 || mine.Plans["claude-sessions"].At != 200 {
		t.Fatalf("this machine's plans: %+v", mine.Plans)
	}
	if _, ok := mine.Plans["google"]; ok {
		t.Fatal("an API-key provider got another provider's plan")
	}
	if len(theirs.Plans) != 1 || theirs.Plans["openai-codex"].Plan != "Pro" {
		t.Fatalf("the peer's plans: %+v", theirs.Plans)
	}
	if mine.Spend == nil || mine.Spend.Providers["google"] != 4.21 || theirs.Spend != nil {
		t.Fatalf("spend: %+v, %+v", mine.Spend, theirs.Spend)
	}
}
