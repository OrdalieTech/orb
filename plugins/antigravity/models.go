// Package antigravity integrates Google's official Antigravity CLI (`agy acp`)
// into Orb as an isolated capability plugin via the Agent Client Protocol (ACP).
//
// Policy & safety boundary:
//   - Drives ONLY the unmodified official `agy acp` binary over stdio JSON-RPC.
//   - Never reads, stores, extracts, or proxies Google OAuth tokens.
//   - Never pools or rotates multiple Google accounts.
//   - Keeps Orb sessions 100% pi-compatible and portable across model switches.
package antigravity

import (
	"slices"
	"strings"

	"github.com/OrdalieTech/orb/ai"
)

const (
	// Name is the plugin and provider identifier registered in Orb.
	Name = "antigravity"

	// DefaultContextWindow matches agy acp's advertised 1 MiB-token Gemini 4 window.
	DefaultContextWindow = 1_048_576
	defaultMaxTokens     = 65_536
)

type acpConfigOption struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Category     string            `json:"category"`
	Type         string            `json:"type"`
	CurrentValue string            `json:"currentValue"`
	Options      []acpSelectOption `json:"options"`
}

type acpSelectOption struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type acpAvailableModel struct {
	ModelID     string `json:"modelId"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// DefaultModels returns the canonical Gemini 4 / Antigravity model catalog used
// before the first live `agy acp` discovery refreshes the user's exact entitlements.
func DefaultModels() []ai.Model {
	return []ai.Model{
		makeModel("gemini-4-neon", "Gemini 4 Neon", []string{"low", "medium", "high", "xhigh"}),
		makeModel("gemini-4-carbon", "Gemini 4 Carbon", []string{"low", "medium", "high"}),
		makeModel("gemini-4-hydrogen", "Gemini 4 Hydrogen", []string{"low", "medium", "high"}),
		makeModel("gemini-4-argon", "Gemini 4 Argon", []string{"low", "medium", "high"}),
		makeModel("gemini-pro-orchestrator", "Orchestrator (Neon + Hydrogen)", []string{"low", "medium", "high"}),
		makeModel("gemini-3.8-flash", "Gemini 3.8 Flash", []string{"low", "medium", "high"}),
		makeModel("gemini-3.1-pro", "Gemini 3.1 Pro", []string{"low", "high"}),
	}
}

func isAntigravityModel(m *ai.Model) bool {
	return m != nil && (m.Provider == Name || m.API == Name)
}

func makeModel(id, name string, levels []string) ai.Model {
	m := ai.Model{
		ID:            id,
		Name:          name,
		API:           Name,
		Provider:      Name,
		Reasoning:     len(levels) > 0,
		Input:         ai.InputModalities{"text", "image"},
		ContextWindow: DefaultContextWindow,
		MaxTokens:     defaultMaxTokens,
	}
	if len(levels) > 0 {
		tmap := make(map[ai.ModelThinkingLevel]*string, len(levels)+2)
		has := func(s string) bool { return slices.Contains(levels, s) }
		strPtr := func(s string) *string { return &s }
		if has("low") {
			tmap[ai.ModelThinkingMinimal] = strPtr("low")
			tmap[ai.ModelThinkingLow] = strPtr("low")
		}
		if has("medium") {
			tmap[ai.ModelThinkingMedium] = strPtr("medium")
		}
		if has("high") {
			tmap[ai.ModelThinkingHigh] = strPtr("high")
		}
		if has("xhigh") {
			tmap[ai.ModelThinkingXHigh] = strPtr("xhigh")
		} else if has("extra") {
			tmap[ai.ModelThinkingXHigh] = strPtr("extra")
		} else if has("max") {
			tmap[ai.ModelThinkingXHigh] = strPtr("max")
		}
		if len(tmap) > 0 {
			m.ThinkingLevelMap = &tmap
		}
	}
	return m
}

// parseACPModels turns `agy acp`'s session/new configOptions + availableModels
// into Orb's clean family-grouped model list with per-model thinking tiers.
func parseACPModels(configOptions []acpConfigOption, available []acpAvailableModel) []ai.Model {
	// Collect per-base-model thinking tiers from slugged availableModels
	// (e.g. "gemini-4-neon-xhigh" -> base "gemini-4-neon", tier "xhigh").
	tiersByBase := map[string][]string{}
	addTier := func(base, tier string) {
		if tier == "" || slices.Contains(tiersByBase[base], tier) {
			return
		}
		tiersByBase[base] = append(tiersByBase[base], tier)
	}
	for _, am := range available {
		base, tier := splitModelTier(am.ModelID)
		if tier != "" {
			addTier(base, tier)
		}
	}

	// Prefer configOptions[id=="model"] as the authoritative family list.
	var defaultTiers []string
	for _, opt := range configOptions {
		if opt.ID == "thought_level" || opt.Category == "thought_level" {
			for _, v := range opt.Options {
				defaultTiers = append(defaultTiers, strings.ToLower(v.Value))
			}
		}
	}
	if len(defaultTiers) == 0 {
		defaultTiers = []string{"low", "medium", "high"}
	}

	var out []ai.Model
	seen := map[string]bool{}
	for _, opt := range configOptions {
		if opt.ID != "model" && opt.Category != "model" {
			continue
		}
		for _, item := range opt.Options {
			id := strings.TrimSpace(item.Value)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			tiers := tiersByBase[id]
			if len(tiers) == 0 {
				tiers = defaultTiers
			}
			label := strings.TrimSpace(item.Name)
			if label == "" {
				label = id
			}
			out = append(out, makeModel(id, label, tiers))
		}
	}

	// Fallback if configOptions omitted the model picker (older ACP builds).
	if len(out) == 0 {
		for _, am := range available {
			base, _ := splitModelTier(am.ModelID)
			if base == "" || seen[base] {
				continue
			}
			seen[base] = true
			tiers := tiersByBase[base]
			if len(tiers) == 0 {
				tiers = defaultTiers
			}
			label := strings.TrimSpace(strings.Split(am.Name, " (")[0])
			if label == "" {
				label = base
			}
			out = append(out, makeModel(base, label, tiers))
		}
	}
	if len(out) == 0 {
		return DefaultModels()
	}
	return out
}

func splitModelTier(id string) (base, tier string) {
	for _, suffix := range []string{"-xhigh", "-extra", "-max", "-high", "-medium", "-low"} {
		if b, ok := strings.CutSuffix(id, suffix); ok && b != "" {
			return b, strings.TrimPrefix(suffix, "-")
		}
	}
	return id, ""
}

// mapThinkingToACP converts Orb's thinking level to the closest supported ACP thought_level value.
func mapThinkingToACP(level ai.ThinkingLevel, available []string) string {
	want := ""
	switch level {
	case ai.ThinkingMinimal, ai.ThinkingLow:
		want = "low"
	case ai.ThinkingMedium:
		want = "medium"
	case ai.ThinkingHigh:
		want = "high"
	case ai.ThinkingXHigh:
		want = "xhigh"
	default:
		return ""
	}
	if len(available) == 0 {
		return want
	}
	if slices.Contains(available, want) {
		return want
	}
	// Graceful downgrade when a model lacks xhigh/extra/max.
	for _, fallback := range []string{"extra", "max", "high", "medium", "low"} {
		if want == "xhigh" && slices.Contains(available, fallback) {
			return fallback
		}
	}
	return available[len(available)-1]
}
