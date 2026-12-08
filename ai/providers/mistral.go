package providers

import (
	"github.com/OrdalieTech/orb/ai/auth"
	"github.com/OrdalieTech/orb/ai/auth/oauth"
)

var mistralProvider = Provider{
	ID:   "mistral",
	Name: "Mistral",
	Methods: auth.ProviderAuth{
		APIKey: auth.EnvAPIKeyAuth{
			DisplayName: "Mistral API key",
			EnvVars:     []string{"MISTRAL_API_KEY"},
		},
		OAuth: oauth.NewMistral(nil),
	},
}
