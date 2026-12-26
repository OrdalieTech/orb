// Package antigravity lets Google's official Antigravity CLI run the turns of Gemini models in an Orb
// conversation, over the Agent Client Protocol (`agy acp`).
//
// What it holds to:
//   - It drives only the unmodified official `agy` binary, which signs in and keeps its own credential:
//     Orb never reads, stores or proxies a Google token.
//   - Several Google accounts can be connected; only the user moves from one to another. Orb never
//     pools or rotates them.
//   - The conversation stays Orb's own: any other model can go on from it.
package antigravity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/internal/filelock"
)

const (
	// Name is the plugin and provider identifier registered in Orb.
	Name = "antigravity"

	// DefaultContextWindow is the window agy reports for its Gemini models.
	DefaultContextWindow = 1_048_576
	defaultMaxTokens     = 65_536
)

// thinkingLevels are agy's names for how much a model thinks, least first; they are Orb's too.
var thinkingLevels = []string{"minimal", "low", "medium", "high", "xhigh", "max"}

type acpConfigOption struct {
	ID           string `json:"id"`
	Category     string `json:"category"`
	CurrentValue string `json:"currentValue"`
	Options      []struct {
		Value string `json:"value"`
	} `json:"options"`
}

// configOption finds the session's option named id, or nil.
func configOption(options []acpConfigOption, id string) *acpConfigOption {
	if index := slices.IndexFunc(options, func(option acpConfigOption) bool { return option.ID == id || option.Category == id }); index >= 0 {
		return &options[index]
	}
	return nil
}

func (o *acpConfigOption) offers(value string) bool {
	return slices.ContainsFunc(o.Options, func(option struct {
		Value string `json:"value"`
	}) bool {
		return option.Value == value
	})
}

// thoughtLevel is the level option offers nearest under the one asked for, "" without an option.
func thoughtLevel(asked *ai.ThinkingLevel, option *acpConfigOption) string {
	if option == nil {
		return ""
	}
	wanted := 0 // agy's models always think: off is as little as they do
	if asked != nil {
		wanted = max(0, slices.Index(thinkingLevels, string(*asked)))
	}
	level := ""
	for i, name := range thinkingLevels {
		if option.offers(name) && (level == "" || i <= wanted) {
			level = name
		}
	}
	return level
}

// availableModel is one of agy's models at one of its thinking levels, as agy lists them.
type availableModel struct {
	ID   string `json:"modelId"`
	Name string `json:"name"`
}

// defaultModels stand in until agy first lists the account's own.
var defaultModels = groupModels([]availableModel{
	{"gemini-4-neon-low", "Gemini Neon"}, {"gemini-4-neon-medium", ""}, {"gemini-4-neon-high", ""}, {"gemini-4-neon-xhigh", ""},
	{"gemini-4-carbon-low", "Gemini Carbon"}, {"gemini-4-carbon-medium", ""}, {"gemini-4-carbon-high", ""},
	{"gemini-4-hydrogen-low", "Gemini Hydrogen"}, {"gemini-4-hydrogen-medium", ""}, {"gemini-4-hydrogen-high", ""}, {"gemini-4-hydrogen-xhigh", ""},
})

// groupModels makes one model of each family agy lists level by level.
func groupModels(available []availableModel) []ai.Model {
	var models []ai.Model
	for _, item := range available {
		id, name, level := item.ID, item.Name, ""
		for _, known := range thinkingLevels {
			if base, ok := strings.CutSuffix(item.ID, "-"+known); ok {
				id, level = base, known
				name, _, _ = strings.Cut(item.Name, " (")
			}
		}
		if id == "" {
			continue
		}
		index := slices.IndexFunc(models, func(model ai.Model) bool { return model.ID == id })
		if index < 0 {
			index = len(models)
			levels := map[ai.ModelThinkingLevel]*string{ai.ModelThinkingOff: nil}
			for _, known := range thinkingLevels {
				levels[ai.ModelThinkingLevel(known)] = nil
			}
			if name == "" {
				name = id
			}
			models = append(models, ai.Model{ID: id, Name: name, API: Name, Provider: Name, ThinkingLevelMap: &levels,
				Input: ai.InputModalities{"text", "image"}, ContextWindow: DefaultContextWindow, MaxTokens: defaultMaxTokens})
		}
		if level != "" {
			models[index].Reasoning = true
			(*models[index].ThinkingLevelMap)[ai.ModelThinkingLevel(level)] = &level
		}
	}
	return models
}

func gemini(model *ai.Model) bool { return model != nil && model.Provider == Name }

// The catalog is kept beside Orb's settings, so a start lists the account's models without asking agy.
func catalogPath(agentDir string) string { return filepath.Join(agentDir, "antigravity-models.json") }

func loadCatalog(agentDir string) []ai.Model {
	var models []ai.Model
	data, err := os.ReadFile(catalogPath(agentDir))
	if err != nil || json.Unmarshal(data, &models) != nil || len(models) == 0 {
		return defaultModels
	}
	return models
}

func saveCatalog(agentDir string, models []ai.Model) {
	if data, err := json.MarshalIndent(models, "", "  "); err == nil && len(models) > 0 {
		_ = os.MkdirAll(agentDir, 0o700)
		_ = filelock.WriteFile(catalogPath(agentDir), data, 0o600)
	}
}
