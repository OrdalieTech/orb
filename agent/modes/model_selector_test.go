package modes

import (
	"strings"
	"testing"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/ai"
	aimodels "github.com/OrdalieTech/orb/ai/models"
	"github.com/OrdalieTech/orb/tui"
)

func TestModelSelectorSearchAndKeyboardParity(t *testing.T) {
	alpha1 := ai.Model{Provider: "anthropic", ID: "alpha-1", Name: "Alpha One"}
	alpha2 := ai.Model{Provider: "anthropic", ID: "alpha-2", Name: "Alpha Two"}
	alpha3 := ai.Model{Provider: "anthropic", ID: "alpha-3", Name: "Alpha Three"}
	direct := ai.Model{Provider: "openai", ID: "gpt-5", Name: "GPT-5", BaseURL: "direct"}
	proxy := ai.Model{Provider: "openrouter", ID: "openai/gpt-5", Name: "Proxy GPT-5", BaseURL: "proxy"}
	models := []ai.Model{proxy, alpha1, alpha2, alpha3, direct}
	scoped := []agent.ScopedModel{{Model: alpha2}, {Model: alpha3}, {Model: alpha1}}

	var selected ai.Model
	cancelled := false
	selector := NewModelSelectorComponent(&alpha1, nil, modelChoices(models), scoped, func(model ai.Model) {
		selected = model
	}, func() {
		cancelled = true
	}, "alpha")

	if got := selector.searchInput.GetValue(); got != "alpha" {
		t.Fatalf("initial query = %q, want alpha", got)
	}
	if selector.scope != modelScopeScoped || selector.selectedIndex != 0 ||
		selector.filteredModels[0].model.ID != "alpha-2" {
		t.Fatalf("initial scoped selection = scope %q index %d models %#v", selector.scope, selector.selectedIndex, selector.filteredModels)
	}

	selector.HandleInput(tui.KeyEvent{Raw: "\x1b[B"})
	selector.HandleInput(tui.KeyEvent{Raw: "\x1b[B"})
	selector.HandleInput(tui.KeyEvent{Raw: "\x15"})
	if selector.searchInput.GetValue() != "" || selector.selectedIndex != 2 ||
		selector.filteredModels[selector.selectedIndex].model.ID != "alpha-1" {
		t.Fatalf("cleared query did not preserve clamped selection: index %d models %#v", selector.selectedIndex, selector.filteredModels)
	}

	selector.HandleInput(tui.KeyEvent{Raw: "\t"})
	if selector.scope != modelScopeAll {
		t.Fatalf("tab scope = %q, want all", selector.scope)
	}
	for range 3 {
		selector.HandleInput(tui.KeyEvent{Raw: "\x1b[B"})
	}
	selector.HandleInput(tui.KeyEvent{Raw: "openai/gpt-5"})
	if selector.selectedIndex != 0 || len(selector.filteredModels) != 2 ||
		selector.filteredModels[0].model.BaseURL != "direct" {
		t.Fatalf("provider-prefixed search = index %d models %#v", selector.selectedIndex, selector.filteredModels)
	}

	selector.HandleInput(tui.KeyEvent{Raw: "\x1b[A"})
	if selector.selectedIndex != 1 {
		t.Fatalf("up wrap index = %d, want 1", selector.selectedIndex)
	}
	selector.HandleInput(tui.KeyEvent{Raw: "\x1b[B"})
	if selector.selectedIndex != 0 {
		t.Fatalf("down wrap index = %d, want 0", selector.selectedIndex)
	}
	selector.HandleInput(tui.KeyEvent{Raw: "\r"})
	if selected.BaseURL != "direct" || selected.Provider != direct.Provider || selected.ID != direct.ID {
		t.Fatalf("selected model = %#v, want actual direct model", selected)
	}

	cancelSelector := NewModelSelectorComponent(&alpha1, nil, modelChoices(models), scoped, nil, func() {
		cancelled = true
	}, "")
	cancelSelector.HandleInput(tui.KeyEvent{Raw: "\x1b"})
	if !cancelled {
		t.Fatal("escape did not cancel")
	}
}

func TestModelSelectorSaveDefaultUsesHighlightedFilteredModel(t *testing.T) {
	initTestTheme(t)
	models := []ai.Model{{Provider: "groq", ID: "first"}, {Provider: "groq", ID: "second"}}
	chosen, saved := "", ""
	selector := NewModelSelectorComponent(&models[0], nil, modelChoices(models), nil, func(model ai.Model) { chosen = model.ID }, func() {}, "second")
	selector.onSaveDefault = func(model ai.Model) { saved = model.ID }
	selector.HandleInput(tui.KeyEvent{Raw: "\x13"})
	if saved != "second" || chosen != "" {
		t.Fatalf("saved=%q selected=%q", saved, chosen)
	}
	saved = ""
	selector.HandleInput(tui.KeyEvent{Raw: "\r"})
	if chosen != "second" || saved != "" {
		t.Fatalf("saved=%q selected=%q", saved, chosen)
	}
	selector.filterModels("missing")
	selector.HandleInput(tui.KeyEvent{Raw: "\x13"})
	if saved != "" {
		t.Fatal("saved a model with no matching selection")
	}
}

func TestModelSelectorFuzzyAliasesAndAccountsShortcut(t *testing.T) {
	initTestTheme(t)
	models := []ai.Model{
		{Provider: "anthropic", ID: "claude-opus-4-5", Name: "Claude Opus 4.5"},
		{Provider: "openai-codex", ID: "gpt-5.4-codex", Name: "GPT 5.4 Codex"},
		{Provider: "google", ID: "gemini-2.5-pro", Name: "Gemini 2.5 Pro"},
		{Provider: "deepseek", ID: "deepseek-r1", Name: "DeepSeek R1"},
	}

	selector := NewModelSelectorComponent(&models[0], nil, modelChoices(models), nil, nil, nil, "")

	cases := []struct {
		query  string
		wantID string
	}{
		{query: "opus45", wantID: "claude-opus-4-5"},
		{query: "opus 45", wantID: "claude-opus-4-5"},
		{query: "anth opus", wantID: "claude-opus-4-5"},
		{query: "gpt54", wantID: "gpt-5.4-codex"},
		{query: "oai codex", wantID: "gpt-5.4-codex"},
		{query: "gem 25", wantID: "gemini-2.5-pro"},
		{query: "ds r1", wantID: "deepseek-r1"},
	}
	for _, tc := range cases {
		selector.filterModels(tc.query)
		if len(selector.filteredModels) == 0 || selector.filteredModels[0].model.ID != tc.wantID {
			t.Fatalf("query %q -> filtered=%#v, want first ID %q", tc.query, selector.filteredModels, tc.wantID)
		}
	}

	accountsOpened := false
	selector.onManageAccounts = func() { accountsOpened = true }
	selector.HandleInput(tui.KeyEvent{Raw: "\x0c"}) // ctrl+l
	if !accountsOpened {
		t.Fatal("ctrl+l did not invoke onManageAccounts")
	}
}

func modelChoices(models []ai.Model) []aimodels.Choice {
	choices := make([]aimodels.Choice, len(models))
	for index, model := range models {
		choices[index].Model = model
	}
	return choices
}

func TestModelSelectorKeepsOlderModelsBehindTheLastRow(t *testing.T) {
	initTestTheme(t)
	choice := func(id, name string, score float64, older bool) aimodels.Choice {
		return aimodels.Choice{Model: ai.Model{Provider: "anthropic", ID: id, Name: name}, Score: score, Older: older}
	}
	models := []aimodels.Choice{
		choice("fable", "Claude Fable 5.2", 62, false), choice("opus", "Claude Opus 5.6", 0, false),
		choice("claude-opus-5-5", "Claude Opus 5.5", 55, true), choice("claude-opus-4-8", "Claude Opus 4.8", 0, true),
	}
	chosen := ""
	selector := NewModelSelectorComponent(&models[1].Model, nil, models, nil, func(model ai.Model) { chosen = model.ID }, nil, "")
	text := selectorANSI.ReplaceAllString(strings.Join(selector.Render(72), "\n"), "")
	if !strings.Contains(text, "2 older models") || strings.Contains(text, "Opus 5.5") || !strings.Contains(text, "━━━━ 62") {
		t.Fatalf("folded list:\n%s", text)
	}
	selector.HandleInput(tui.KeyEvent{Raw: "\x1b[A"}) // up from the first row wraps to the last
	selector.HandleInput(tui.KeyEvent{Raw: "\r"})
	if chosen != "" {
		t.Fatalf("the older models' row chose %q", chosen)
	}
	selector.HandleInput(tui.KeyEvent{Raw: "\r"})
	if chosen != "claude-opus-5-5" {
		t.Fatalf("chose %q after unfolding, want the first older model", chosen)
	}
	folded := NewModelSelectorComponent(&models[1].Model, nil, models, nil, nil, nil, "opus 4.8")
	if len(folded.filteredModels) == 0 || folded.filteredModels[0].model.ID != "claude-opus-4-8" {
		t.Fatalf("a search does not reach the older models: %#v", folded.filteredModels)
	}
}
