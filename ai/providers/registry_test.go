package providers_test

import (
	"slices"
	"testing"

	"github.com/OrdalieTech/orb/ai"
	aimodels "github.com/OrdalieTech/orb/ai/models"
	"github.com/OrdalieTech/orb/ai/providers"
	"github.com/OrdalieTech/orb/conformance/runner"
)

type providerFixture struct {
	ID      ai.ProviderID `json:"id"`
	Name    string        `json:"name"`
	BaseURL string        `json:"baseUrl"`
	APIs    []ai.API      `json:"apis"`
	Auth    struct {
		Kind  string   `json:"kind"`
		Name  string   `json:"name"`
		Env   []string `json:"env"`
		OAuth bool     `json:"oauth"`
	} `json:"auth"`
}

type providersFixture struct {
	Providers []providerFixture `json:"providers"`
}

func loadProvidersFixture(t *testing.T) providersFixture {
	t.Helper()
	var fixture providersFixture
	runner.LoadJSON(t, "F2", "providers.json", &fixture)
	return fixture
}

func TestRegistryMatchesPinnedUpstream(t *testing.T) {
	fixture := loadProvidersFixture(t)
	actual := providers.List()
	if len(actual) != len(fixture.Providers) {
		t.Fatalf("provider count = %d, upstream excluding Radius = %d", len(actual), len(fixture.Providers))
	}
	for index, expected := range fixture.Providers {
		got := actual[index]
		// Workload identity federation is ledgered as not yet adopted.
		env := expected.Auth.Env
		// Foundry Chat Completions on Azure is ledgered as not adopted.
		if expected.ID == "azure" {
			expected.APIs = []ai.API{ai.APIAzureOpenAIResponses}
		}
		// Orb adds Mistral's official PKCE OAuth sign-in alongside MISTRAL_API_KEY.
		if expected.ID == "mistral" {
			expected.Auth.OAuth = true
		}
		apiKeyName := ""
		if got.Methods.APIKey != nil {
			apiKeyName = got.Methods.APIKey.Name()
		}
		if got.ID != expected.ID || got.Name != expected.Name || got.BaseURL != expected.BaseURL || authKind(got) != expected.Auth.Kind || apiKeyName != expected.Auth.Name || (got.Methods.OAuth != nil) != expected.Auth.OAuth || !slices.Equal(got.APIs, expected.APIs) || !slices.Equal(got.Env, env) {
			t.Fatalf("provider %d mismatch\n got: %#v\nwant: %#v", index, got, expected)
		}
		if _, ok := providers.Get(expected.ID); !ok {
			t.Fatalf("provider %q is not addressable", expected.ID)
		}
	}
	if _, ok := providers.Get("radius"); ok {
		t.Fatal("Radius must remain excluded")
	}
}

func TestEveryRegisteredProviderHasBuiltinModels(t *testing.T) {
	catalog, err := aimodels.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	counts := make(map[ai.ProviderID]int)
	for _, model := range catalog.Models() {
		counts[model.Provider]++
	}
	for _, provider := range providers.List() {
		if counts[provider.ID] == 0 {
			t.Errorf("registered provider %q has no --list-models entry", provider.ID)
		}
	}
}

// authKind is the upstream auth kind: api_key whenever an API key resolves.
func authKind(provider providers.Provider) string {
	if provider.Methods.APIKey != nil {
		return "api_key"
	}
	return "oauth"
}

func mustProvider(t *testing.T, id ai.ProviderID) providers.Provider {
	t.Helper()
	provider, ok := providers.Get(id)
	if !ok {
		t.Fatalf("provider %s is not registered", id)
	}
	return provider
}
