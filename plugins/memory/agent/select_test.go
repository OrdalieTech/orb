package agentmemory

import (
	"slices"
	"strings"
	"testing"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/models"
)

func TestParseModelVersion(t *testing.T) {
	cases := []struct {
		id      string
		wantMaj int
		wantMin int
	}{
		{"claude-haiku-5-5", 5, 5},
		{"claude-3-5-haiku-20241022", 3, 5},
		{"gpt-6.2-sol", 6, 2},
		{"gpt-6-luna", 6, 0},
		{"gpt-5.4-nano", 5, 4},
		{"gemini-4-flash", 4, 0},
		{"gemini-2.5-flash-lite", 2, 5},
		{"glm-5.3", 5, 3},
		{"llama-3.3-70b-instruct", 3, 3},
		{"qwen-2.5-122b-instruct-20260723", 2, 5},
	}
	for _, tc := range cases {
		maj, minV := parseModelVersion(tc.id)
		if maj != tc.wantMaj || minV != tc.wantMin {
			t.Errorf("parseModelVersion(%q) = (%d, %d), want (%d, %d)",
				tc.id, maj, minV, tc.wantMaj, tc.wantMin)
		}
	}
}

func TestSelectCompactorModel(t *testing.T) {
	cat, err := models.Builtin()
	if err != nil {
		t.Fatalf("models.Builtin() failed: %v", err)
	}
	catalog := cat.Models()
	if len(catalog) == 0 {
		t.Fatal("models.Builtin() returned empty catalog")
	}

	// 1. Explicit "off" / "none" returns nil.
	first := catalog[0]
	if got := SelectCompactorModel(&first, catalog, "off"); got != nil {
		t.Fatalf("explicit=off returned %v, want nil", got.ID)
	}
	if got := SelectCompactorModel(&first, catalog, "none"); got != nil {
		t.Fatalf("explicit=none returned %v, want nil", got.ID)
	}

	// 2. Explicit override by provider/id or id.
	target := catalog[len(catalog)/2]
	if got := SelectCompactorModel(&first, catalog, string(target.Provider)+"/"+target.ID); got == nil || got.ID != target.ID || got.Provider != target.Provider {
		t.Fatalf("explicit provider/id failed: got %v, want %s/%s", got, target.Provider, target.ID)
	}

	// 3. Nil session returns nil.
	if got := SelectCompactorModel(nil, catalog, ""); got != nil {
		t.Fatalf("nil session returned %v, want nil", got.ID)
	}

	// 4. Test across real providers in the built-in catalog.
	providers := []ai.ProviderID{
		"anthropic",
		"openai",
		"openai-codex",
		"google",
		"google-vertex",
		"github-copilot",
		"amazon-bedrock",
		"mistral",
		"openrouter",
		"qwen-token-plan",
	}

	for _, prov := range providers {
		var provModels []ai.Model
		for _, m := range catalog {
			if m.Provider == prov && (m.Type == "" || m.Type == "chat") && slices.Contains(m.Input, ai.InputText) {
				provModels = append(provModels, m)
			}
		}
		if len(provModels) == 0 {
			t.Logf("provider=%-16s (no chat models in built-in catalog)", prov)
			continue
		}

		// Pick the most expensive chat model on this provider as the simulated flagship session model.
		session := provModels[0]
		for _, m := range provModels[1:] {
			if blendedCost(m) > blendedCost(session) {
				session = m
			}
		}

		picked := SelectCompactorModel(&session, catalog, "")
		if picked == nil {
			t.Fatalf("provider=%s session=%s: SelectCompactorModel returned nil", prov, session.ID)
		}
		if picked.Provider != session.Provider {
			t.Fatalf("provider=%s session=%s: crossed provider to %s/%s",
				prov, session.ID, picked.Provider, picked.ID)
		}
		ctxFloor := min(session.ContextWindow/2, 128000)
		if picked.ContextWindow < ctxFloor {
			t.Fatalf("provider=%s session=%s: picked %s with context %.0f < floor %.0f",
				prov, session.ID, picked.ID, picked.ContextWindow, ctxFloor)
		}
		t.Logf("provider=%-16s session=%-42s ($%.2f/$%.2f) -> picked=%-42s ($%.2f/$%.2f, ctx=%.0f)",
			prov, session.ID, session.Cost.Input, session.Cost.Output,
			picked.ID, picked.Cost.Input, picked.Cost.Output, picked.ContextWindow)
	}
}

func TestSelectCompactorPool(t *testing.T) {
	cat, err := models.Builtin()
	if err != nil {
		t.Fatalf("models.Builtin() failed: %v", err)
	}
	catalog := cat.Models()

	filterProviders := func(provs ...ai.ProviderID) []ai.Model {
		var out []ai.Model
		for _, m := range catalog {
			if slices.Contains(provs, m.Provider) {
				out = append(out, m)
			}
		}
		return out
	}

	scenarios := []struct {
		name      string
		providers []ai.ProviderID
		sessProv  ai.ProviderID
	}{
		{
			name:      "multi-subscription (claude-sessions + openai-codex + google + opencode-go + xai)",
			providers: []ai.ProviderID{"claude-sessions", "openai-codex", "google", "opencode-go", "xai"},
			sessProv:  "openai-codex",
		},
		{
			name:      "multi-api (anthropic + openai + google)",
			providers: []ai.ProviderID{"anthropic", "openai", "google"},
			sessProv:  "anthropic",
		},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			avail := filterProviders(sc.providers...)
			if len(avail) == 0 {
				t.Fatalf("no models found for providers %v", sc.providers)
			}
			var session *ai.Model
			for i := range avail {
				if avail[i].Provider == sc.sessProv && (avail[i].Type == "" || avail[i].Type == "chat") && slices.Contains(avail[i].Input, ai.InputText) {
					if session == nil || blendedCost(avail[i]) > blendedCost(*session) {
						cp := avail[i]
						session = &cp
					}
				}
			}

			pool := SelectCompactorPool(session, avail, "")
			if len(pool) == 0 {
				t.Fatalf("SelectCompactorPool returned empty pool")
			}

			seenProv := make(map[ai.ProviderID]bool)
			for i, m := range pool {
				b := blendedCost(m)
				t.Logf("[%d] provider=%-16s id=%-40s ($%.2f/$%.2f, blended=$%.3f, ctx=%.0f, maxTok=%.0f)",
					i, m.Provider, m.ID, m.Cost.Input, m.Cost.Output, b, m.ContextWindow, m.MaxTokens)

				if seenProv[m.Provider] {
					t.Errorf("duplicate provider %s in pool", m.Provider)
				}
				seenProv[m.Provider] = true

				lower := strings.ToLower(m.ID)
				if strings.HasSuffix(lower, ":batch") || strings.HasSuffix(lower, "-batch") ||
					strings.HasSuffix(lower, ":free") || strings.HasSuffix(lower, ":beta") {
					t.Errorf("non-interactive variant selected: %s/%s", m.Provider, m.ID)
				}
				if m.ContextWindow < 64000 {
					t.Errorf("legacy/small context model selected: %s/%s (ctx=%.0f)", m.Provider, m.ID, m.ContextWindow)
				}
				if b > 5.0 {
					t.Errorf("unexpectedly expensive model in compactor pool: %s/%s (blended=$%.2f)", m.Provider, m.ID, b)
				}
			}
			if session != nil && seenProv[session.Provider] && pool[0].Provider != session.Provider {
				t.Errorf("expected session provider %s first in pool, got %s", session.Provider, pool[0].Provider)
			}
		})
	}
}
