package cataloggen

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/OrdalieTech/orb/ai"
)

// Score sets Intelligence on every catalog model the OpenRouter listing carries an Artificial
// Analysis Intelligence Index for, whichever provider serves it.
func Score(catalog map[string]map[string]ai.Model, listing []byte) error {
	var parsed struct {
		Data []struct {
			ID         string `json:"id"`
			Benchmarks struct {
				ArtificialAnalysis struct {
					Intelligence float64 `json:"intelligence_index"`
				} `json:"artificial_analysis"`
			} `json:"benchmarks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(listing, &parsed); err != nil {
		return fmt.Errorf("parse OpenRouter benchmarks: %w", err)
	}
	scores := make(map[string]float64)
	for _, item := range parsed.Data {
		if score := item.Benchmarks.ArtificialAnalysis.Intelligence; score > 0 {
			key := ModelKey(item.ID)
			scores[key] = max(scores[key], score)
		}
	}
	for _, models := range catalog {
		for id, model := range models {
			if score := scores[ModelKey(id)]; score > 0 {
				model.Intelligence = score
				models[id] = model
			}
		}
	}
	return nil
}

// ModelKey is what a model is called whoever serves it: `us.anthropic.claude-opus-5-5-v1:0`,
// `anthropic/claude-opus-5.5:batch`, `Claude Opus 5.5` and `claude-opus-5-5[1m]` are one model.
func ModelKey(id string) string {
	id = strings.ToLower(id)
	id = id[strings.LastIndexByte(id, '/')+1:]
	if cut := strings.IndexAny(id, "[:@("); cut > 0 {
		id = id[:cut]
	}
	// Bedrock's region and vendor: every dot-separated part before the last that has no digit.
	for {
		head, rest, ok := strings.Cut(id, ".")
		if !ok || strings.ContainsAny(head, "0123456789- ") {
			break
		}
		id = rest
	}
	parts := strings.FieldsFunc(id, func(r rune) bool { return strings.ContainsRune("-_. ", r) })
	// A release date or a channel ends an id; neither is another model.
	for len(parts) > 1 {
		last := parts[len(parts)-1]
		if last != "latest" && last != "preview" && last != "free" && (len(last) < 4 || strings.Trim(last, "0123456789") != "") {
			break
		}
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, "-")
}
