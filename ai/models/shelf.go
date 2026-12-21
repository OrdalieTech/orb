package models

import (
	"cmp"
	"slices"
	"strings"

	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/ai/models/internal/cataloggen"
)

// Choice is a model as a picker lists it.
type Choice struct {
	ai.Model
	// Score is its Artificial Analysis Intelligence Index, 0 until it is measured.
	Score float64
	// Older models stay behind the picker's "older models": a newer version is offered, or it
	// scores under half of the best model measured.
	Older bool
}

// Index is what a catalog knows of how good models are, by model and by family.
type Index struct {
	scores   map[string]float64
	families map[string][]scored
	best     float64
}

type scored struct {
	version []string
	score   float64
}

// NewIndex reads the scores the models carry.
func NewIndex(models []ai.Model) *Index {
	index := &Index{scores: make(map[string]float64), families: make(map[string][]scored)}
	for _, model := range models {
		key := cataloggen.ModelKey(model.ID)
		if model.Intelligence == 0 || index.scores[key] != 0 {
			continue
		}
		index.scores[key] = model.Intelligence
		family, version := modelFamily(key)
		index.families[family] = append(index.families[family], scored{version, model.Intelligence})
		index.best = max(index.best, model.Intelligence)
	}
	return index
}

// Shelve orders models by provider (as given), current ones first, best first. A new version not
// measured yet stands where the best earlier one of its family does.
func (index *Index) Shelve(models []ai.Model) []Choice {
	type row struct {
		Choice
		key, family string
		version     []string
		rank        float64
		provider    int
	}
	type line struct {
		provider ai.ProviderID
		family   string
	}
	rows := make([]row, len(models))
	newest := make(map[line][]string)
	providers := make(map[ai.ProviderID]int)
	for i, model := range models {
		r := &rows[i]
		r.Model, r.key = model, cataloggen.ModelKey(model.ID)
		// An alias ("opus", "default") says what it is in its name.
		if !strings.ContainsAny(r.key, "0123456789") && model.Name != "" {
			r.key = cataloggen.ModelKey(model.Name)
		}
		r.family, r.version = modelFamily(r.key)
		r.Score = cmp.Or(model.Intelligence, index.scores[r.key])
		if r.rank = r.Score; r.rank == 0 {
			for _, earlier := range index.families[r.family] {
				if compareVersions(earlier.version, r.version) <= 0 {
					r.rank = max(r.rank, earlier.score)
				}
			}
		}
		at, seen := providers[model.Provider]
		if !seen {
			at = len(providers)
			providers[model.Provider] = at
		}
		r.provider = at
		if of := (line{model.Provider, r.family}); compareVersions(r.version, newest[of]) > 0 {
			newest[of] = r.version
		}
	}
	current := make(map[ai.ProviderID]bool)
	for i := range rows {
		r := &rows[i]
		r.Older = compareVersions(r.version, newest[line{r.Provider, r.family}]) < 0 || r.rank < index.best/2
		// "default" is one of the models beside it under another id.
		if !r.Older && !strings.Contains(r.key, cataloggen.ModelKey(r.ID)) {
			r.Older = slices.ContainsFunc(rows, func(other row) bool {
				return other.Provider == r.Provider && other.key == r.key && strings.Contains(other.key, cataloggen.ModelKey(other.ID))
			})
		}
		current[r.Provider] = current[r.Provider] || !r.Older
	}
	slices.SortStableFunc(rows, func(a, b row) int {
		return cmp.Or(cmp.Compare(a.provider, b.provider), cmp.Compare(b.rank, a.rank), compareVersions(b.version, a.version))
	})
	choices := make([]Choice, len(rows))
	for i, r := range rows {
		// Nothing measures a local or private provider's models: they all stay in sight.
		r.Older = r.Older && current[r.Provider]
		choices[i] = r.Choice
	}
	return choices
}

// modelFamily splits a model key into the line it belongs to and its version there:
// `claude-opus-5-6` is claude opus 5.6, `gpt-6.3-astra` gpt astra 6.3, `kimi-k3.1-pro` kimi k pro 3.1.
func modelFamily(key string) (string, []string) {
	var family, version []string
	for part := range strings.SplitSeq(key, "-") {
		digits := strings.TrimLeft(part, "abcdefghijklmnopqrstuvwxyz")
		if name := part[:len(part)-len(digits)]; digits != "" && strings.Trim(digits, "0123456789") == "" && (name == "" || name == "v" || len(version) == 0) {
			version = append(version, digits)
			if name != "" && name != "v" {
				family = append(family, name)
			}
			continue
		}
		family = append(family, part)
	}
	return strings.Join(family, " "), version
}

// compareVersions orders 5.6 over 5.5 and 4.7 over 4.20, which vendors use for 4.2.
func compareVersions(a, b []string) int {
	for i := range max(len(a), len(b)) {
		if i >= len(a) || i >= len(b) {
			return cmp.Compare(len(a), len(b))
		}
		if i == 0 && len(a[i]) != len(b[i]) {
			return cmp.Compare(len(a[i]), len(b[i]))
		}
		if order := strings.Compare(a[i], b[i]); order != 0 {
			return order
		}
	}
	return 0
}
