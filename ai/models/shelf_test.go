package models_test

import (
	"slices"
	"testing"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/models"
)

func shelve(t *testing.T, scores map[string]float64, provider string, ids ...string) (current, older []string) {
	t.Helper()
	var known, offered []ai.Model
	for id, score := range scores {
		known = append(known, ai.Model{ID: id, Intelligence: score})
	}
	for _, id := range ids {
		offered = append(offered, ai.Model{ID: id, Name: id, Provider: ai.ProviderID(provider)})
	}
	for _, choice := range models.NewIndex(known).Shelve(offered) {
		if choice.Older {
			older = append(older, choice.ID)
		} else {
			current = append(current, choice.ID)
		}
	}
	return current, older
}

func TestShelveKeepsTheNewestGoodModelOfEachFamily(t *testing.T) {
	scores := map[string]float64{
		"anthropic/claude-fable-5.2": 62, "anthropic/claude-opus-5.5": 55, "anthropic/claude-haiku-5.5": 34,
		"openai/gpt-6.3-astra": 61, "openai/gpt-6.2-sol": 54, "openai/gpt-6-luna": 24, "x-ai/grok-4.7": 34, "moonshotai/kimi-k3.1-pro": 43,
	}
	current, older := shelve(t, scores, "opencode", "claude-opus-4-8", "claude-haiku-5-5", "claude-opus-5-5", "claude-opus-5-6", "claude-fable-5-2",
		"gpt-5.4-mini", "gpt-6.1-sol", "gpt-6.2-sol", "gpt-6.3-astra", "gpt-6-luna", "grok-4.20-0309", "grok-4.7", "kimi-k3.1-pro", "kimi-k3")
	// Opus 5.6 is not measured yet: it stands where 5.5 did, before it.
	if want := []string{"claude-fable-5-2", "gpt-6.3-astra", "claude-opus-5-6", "gpt-6.2-sol", "kimi-k3.1-pro", "claude-haiku-5-5", "grok-4.7"}; !slices.Equal(current, want) {
		t.Errorf("current %q, want %q", current, want)
	}
	if len(older) != 7 || !slices.Contains(older, "gpt-6-luna") || !slices.Contains(older, "claude-opus-5-5") {
		t.Errorf("older %q", older)
	}
}

func TestShelveReadsAliasesByTheirName(t *testing.T) {
	index := models.NewIndex([]ai.Model{{ID: "anthropic/claude-opus-5.6", Intelligence: 60}})
	choices := index.Shelve([]ai.Model{
		{ID: "default", Name: "Claude Opus 5.6 (default)", Provider: "claude-sessions"},
		{ID: "opus", Name: "Claude Opus 5.6", Provider: "claude-sessions"},
		{ID: "claude-opus-5-5", Name: "Claude Opus 5.5", Provider: "claude-sessions"},
	})
	for _, choice := range choices {
		if choice.Older != (choice.ID != "opus") {
			t.Errorf("%s older %v", choice.ID, choice.Older)
		}
		if choice.ID == "opus" && choice.Score != 60 {
			t.Errorf("opus scores %v", choice.Score)
		}
	}
}

func TestShelveNeverEmptiesAProvider(t *testing.T) {
	current, older := shelve(t, map[string]float64{"claude-fable-5.2": 62}, "ollama", "llama3.2:3b", "my-finetune")
	if len(current) != 2 || len(older) != 0 {
		t.Errorf("a local provider's models: current %q older %q", current, older)
	}
}

func TestTheBundledCatalogCarriesScores(t *testing.T) {
	catalog, err := models.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	model, ok := catalog.Find("anthropic", "claude-opus-5-5")
	if !ok || model.Intelligence < 40 {
		t.Fatalf("claude-opus-5-5 found %v, intelligence %v", ok, model.Intelligence)
	}
}
