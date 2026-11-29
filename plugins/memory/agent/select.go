package agentmemory

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/OrdalieTech/orb/ai"
)

// SelectCompactorModel selects a single cheap, modern compactor model without
// hardcoding any model IDs or version numbers. It returns the first candidate
// from SelectCompactorCandidates: the session's own provider's best light model
// (if direct-API streamable), or the cheapest capable modern fallback model
// when the session is nil or its provider cannot stream directly.
func SelectCompactorModel(session *ai.Model, available []ai.Model, explicit string) *ai.Model {
	candidates := SelectCompactorCandidates(session, available, explicit)
	if len(candidates) == 0 {
		return nil
	}
	cp := candidates[0]
	return &cp
}

// SelectCompactorCandidates returns an ordered, deterministic failover list of
// one lightweight modern compactor model per eligible provider. The session's
// provider is always placed first (when direct-API streamable), followed by
// fallback providers ordered by blended cost ascending and provider ID
// ascending. Callers should always try index 0 first and only fail over to
// subsequent entries on error/cooldown (never round-robin across providers).
func SelectCompactorCandidates(session *ai.Model, available []ai.Model, explicit string) []ai.Model {
	exp := strings.TrimSpace(explicit)
	if strings.EqualFold(exp, "off") || strings.EqualFold(exp, "none") {
		return nil
	}
	if exp != "" {
		if m := findExplicitModel(available, exp); m != nil {
			return []ai.Model{*m}
		}
		return nil
	}

	byProvider := make(map[ai.ProviderID][]ai.Model)
	for _, m := range available {
		byProvider[m.Provider] = append(byProvider[m.Provider], m)
	}
	if session != nil {
		if _, ok := byProvider[session.Provider]; !ok {
			byProvider[session.Provider] = []ai.Model{*session}
		}
	}
	if len(byProvider) == 0 {
		return nil
	}

	providers := make([]ai.ProviderID, 0, len(byProvider))
	for p := range byProvider {
		providers = append(providers, p)
	}
	slices.Sort(providers)

	var picked []ai.Model
	for _, p := range providers {
		if best := selectBestInProvider(session, p, byProvider[p]); best != nil {
			picked = append(picked, *best)
		}
	}
	if len(picked) == 0 {
		if session != nil {
			return []ai.Model{*session}
		}
		return nil
	}

	// Compute cheapest positive blended cost across all providers in the pool.
	var minPos float64
	for _, m := range picked {
		if b := blendedCost(m); b > 0 && (minPos == 0 || b < minPos) {
			minPos = b
		}
	}

	var filtered []ai.Model
	for _, m := range picked {
		b := blendedCost(m)
		if b == 0 || b <= 0.60 || (minPos > 0 && b <= minPos*4) || len(picked) == 1 {
			filtered = append(filtered, m)
		}
	}
	if len(filtered) == 0 {
		// Nothing passed the budget filter; keep session's provider if present,
		// otherwise keep all picked so we can sort and return them.
		if session != nil {
			for _, m := range picked {
				if m.Provider == session.Provider {
					filtered = append(filtered, m)
					break
				}
			}
		}
		if len(filtered) == 0 {
			filtered = picked
		}
	}

	// Deterministic sort: session provider first, then blended cost ascending, then provider name ascending.
	slices.SortFunc(filtered, func(a, b ai.Model) int {
		if session != nil {
			aSess := a.Provider == session.Provider
			bSess := b.Provider == session.Provider
			if aSess != bSess {
				if aSess {
					return -1
				}
				return 1
			}
		}
		if c := cmp.Compare(blendedCost(a), blendedCost(b)); c != 0 {
			return c
		}
		return cmp.Compare(a.Provider, b.Provider)
	})

	return filtered
}

func selectBestInProvider(session *ai.Model, prov ai.ProviderID, provModels []ai.Model) *ai.Model {
	var chatModels []ai.Model
	for _, m := range provModels {
		if m.API == "" {
			continue
		}
		if m.Type != "" && m.Type != "chat" {
			continue
		}
		if !slices.Contains(m.Input, ai.InputText) {
			continue
		}
		if isNonInteractiveVariant(m.ID) {
			continue
		}
		chatModels = append(chatModels, m)
	}
	if len(chatModels) == 0 {
		return nil
	}

	// Modern capability floor: ContextWindow >= 128000 (fallback >= 64000).
	ctxFiltered := filterModels(chatModels, func(m ai.Model) bool { return m.ContextWindow >= 128000 })
	if len(ctxFiltered) == 0 {
		ctxFiltered = filterModels(chatModels, func(m ai.Model) bool { return m.ContextWindow >= 64000 })
	}
	if len(ctxFiltered) == 0 {
		ctxFiltered = chatModels
	}

	// MaxTokens >= 8192 (fallback >= 4096).
	tokFiltered := filterModels(ctxFiltered, func(m ai.Model) bool { return m.MaxTokens >= 8192 })
	if len(tokFiltered) == 0 {
		tokFiltered = filterModels(ctxFiltered, func(m ai.Model) bool { return m.MaxTokens >= 4096 })
	}
	if len(tokFiltered) == 0 {
		tokFiltered = ctxFiltered
	}

	// When a provider lists paid models, exclude $0 free/experimental tiers; on
	// multi-vendor aggregators also require a $0.05/1M floor.
	minFloor := 0.0
	if isMultiVendorAggregator(prov) {
		minFloor = 0.05
	}
	if paid := filterModels(tokFiltered, func(m ai.Model) bool {
		return m.Cost.Input > 0 && blendedCost(m) >= minFloor
	}); len(paid) > 0 {
		tokFiltered = paid
	}

	type candidate struct {
		model   ai.Model
		major   int
		minor   int
		blended float64
	}

	pool := make([]candidate, 0, len(tokFiltered))
	for _, m := range tokFiltered {
		maj, minV := parseModelVersion(m.ID)
		pool = append(pool, candidate{
			model:   m,
			major:   maj,
			minor:   minV,
			blended: blendedCost(m),
		})
	}

	// Narrow to the session's vendor family when this is the session's provider.
	if session != nil && session.Provider == prov {
		if fam := extractVendorFamily(session.ID); fam != "" {
			var sameFam []candidate
			for _, c := range pool {
				if extractVendorFamily(c.model.ID) == fam {
					sameFam = append(sameFam, c)
				}
			}
			if len(sameFam) > 0 {
				pool = sameFam
			}
		}
	}

	maxMajor := 0
	for _, c := range pool {
		if c.major > maxMajor {
			maxMajor = c.major
		}
	}

	pickFrom := func(minMajor int) *candidate {
		var tier []candidate
		for _, c := range pool {
			if c.major >= minMajor {
				tier = append(tier, c)
			}
		}
		if len(tier) == 0 {
			return nil
		}
		slices.SortFunc(tier, func(a, b candidate) int {
			if c := cmp.Compare(a.blended, b.blended); c != 0 {
				return c
			}
			if c := cmp.Compare(b.minor, a.minor); c != 0 {
				return c
			}
			if c := cmp.Compare(b.model.ContextWindow, a.model.ContextWindow); c != 0 {
				return c
			}
			if c := cmp.Compare(b.model.MaxTokens, a.model.MaxTokens); c != 0 {
				return c
			}
			return cmp.Compare(a.model.ID, b.model.ID)
		})
		cp := tier[0]
		return &cp
	}

	var chosen *ai.Model
	if maxMajor > 0 {
		top := pickFrom(maxMajor)
		if top != nil {
			// If maxMajor has no affordable mini/light tier (> $0.60/1M blended),
			// check maxMajor-1 for a significantly cheaper light tier.
			if top.blended > 0.60 && maxMajor-1 >= 1 {
				if prev := pickFrom(maxMajor - 1); prev != nil && (prev.blended <= 0.60 || prev.blended*2 <= top.blended) {
					cp := prev.model
					chosen = &cp
				}
			}
			if chosen == nil {
				cp := top.model
				chosen = &cp
			}
		} else if maxMajor-1 >= 1 {
			if prev := pickFrom(maxMajor - 1); prev != nil {
				cp := prev.model
				chosen = &cp
			}
		}
	}

	if chosen == nil {
		if top := pickFrom(0); top != nil {
			cp := top.model
			chosen = &cp
		}
	}
	if chosen == nil {
		return nil
	}

	// On the session's own provider, only switch away from the session model
	// when the candidate is at least 2x cheaper; otherwise keep the session model.
	if session != nil && session.Provider == prov && session.API != "" {
		sessCost := blendedCost(*session)
		if sessCost > 0 && blendedCost(*chosen)*2 > sessCost {
			cp := *session
			return &cp
		}
	}

	return chosen
}

func filterModels(models []ai.Model, keep func(ai.Model) bool) []ai.Model {
	var out []ai.Model
	for _, m := range models {
		if keep(m) {
			out = append(out, m)
		}
	}
	return out
}

func findExplicitModel(available []ai.Model, explicit string) *ai.Model {
	if prov, id, hasSlash := strings.Cut(explicit, "/"); hasSlash {
		for _, m := range available {
			if string(m.Provider) == prov && m.ID == id {
				cp := m
				return &cp
			}
		}
		for _, m := range available {
			if strings.EqualFold(string(m.Provider), prov) && strings.EqualFold(m.ID, id) {
				cp := m
				return &cp
			}
		}
	}
	for _, m := range available {
		if m.ID == explicit {
			cp := m
			return &cp
		}
	}
	for _, m := range available {
		if strings.EqualFold(m.ID, explicit) {
			cp := m
			return &cp
		}
	}
	return nil
}

func blendedCost(m ai.Model) float64 {
	return 0.85*m.Cost.Input + 0.15*m.Cost.Output
}

func isMultiVendorAggregator(p ai.ProviderID) bool {
	s := strings.ToLower(string(p))
	return s == "openrouter" || s == "vercel-ai-gateway" || s == "ai-gateway"
}

// isNonInteractiveVariant excludes non-interactive or variant model ID suffixes
// (e.g. batch queues, free-tier throttled aliases, beta preview variants).
func isNonInteractiveVariant(id string) bool {
	lower := strings.ToLower(strings.TrimSpace(id))
	return strings.HasSuffix(lower, ":batch") ||
		strings.HasSuffix(lower, "-batch") ||
		strings.HasSuffix(lower, ":free") ||
		strings.HasSuffix(lower, ":beta")
}

// extractVendorFamily extracts a normalized vendor/family token from a model ID.
func extractVendorFamily(id string) string {
	lower := strings.ToLower(strings.TrimSpace(id))
	if lower == "" {
		return ""
	}
	// Handle "vendor/model" (OpenRouter, etc.)
	if vendor, rest, ok := strings.Cut(lower, "/"); ok {
		if fam := familyFromToken(rest); fam != "" {
			return fam
		}
		return vendor
	}
	// Handle Bedrock-style "us.anthropic.claude-..." or "anthropic.claude-..."
	if strings.Contains(lower, ".") {
		parts := strings.Split(lower, ".")
		last := parts[len(parts)-1]
		if fam := familyFromToken(last); fam != "" {
			return fam
		}
	}
	return familyFromToken(lower)
}

func familyFromToken(s string) string {
	known := []string{
		"claude", "gpt", "gemini", "qwen", "mistral", "ministral", "codestral",
		"deepseek", "llama", "glm", "kimi", "grok", "nova", "command", "jamba",
		"phi", "sonar",
	}
	for _, k := range known {
		if strings.HasPrefix(s, k) {
			if k == "ministral" || k == "codestral" {
				return "mistral"
			}
			return k
		}
	}
	return ""
}

// parseModelVersion extracts (major, minor) from a model ID without hardcoding versions.
// It ignores 8-digit dates (e.g. 20260723) and parameter counts (e.g. 70b, 122b).
func parseModelVersion(id string) (major, minor int) {
	lower := strings.ToLower(id)
	// Strip vendor prefix if present.
	if _, rest, ok := strings.Cut(lower, "/"); ok {
		lower = rest
	}
	// Strip ":suffix" tags (e.g. ":free", ":thinking").
	if before, _, ok := strings.Cut(lower, ":"); ok {
		lower = before
	}

	// Tokenize on '-', '_', '@' while preserving '.' inside version numbers like "5.4" or "2.5".
	tokens := strings.FieldsFunc(lower, func(r rune) bool {
		return r == '-' || r == '_' || r == '@' || r == ' '
	})

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		// Strip leading 'v' (e.g. "v2", "v3.1").
		if len(tok) >= 2 && tok[0] == 'v' && unicode.IsDigit(rune(tok[1])) {
			tok = tok[1:]
		}
		// Ignore parameter counts like "70b", "8b", "122b", "3.5b", "14b", "1m".
		if strings.HasSuffix(tok, "b") || strings.HasSuffix(tok, "m") || strings.HasSuffix(tok, "k") {
			continue
		}
		// Ignore 8-digit dates (e.g. "20250514") or 4-digit years/dates (e.g. "2024-11-20", "2025", "0125").
		// When a 4-digit year like 2024..2099 appears, stop parsing version because trailing tokens are MM-DD.
		if isAllDigits(tok) && len(tok) >= 4 {
			if len(tok) == 4 && (strings.HasPrefix(tok, "20") || strings.HasPrefix(tok, "19")) {
				break
			}
			continue
		}

		// Case 1: dotted version like "5.4", "2.5", "3.7".
		if a, b, ok := strings.Cut(tok, "."); ok && isAllDigits(a) && isAllDigits(b) {
			maj, err1 := strconv.Atoi(a)
			minV, err2 := strconv.Atoi(b)
			if err1 == nil && err2 == nil && maj > 0 && maj <= 99 && minV >= 0 && minV <= 99 {
				return maj, minV
			}
		}

		// Case 2: single integer token like "5" possibly followed by another small integer token like "5" (e.g. "claude-haiku-5-5" or "claude-3-5-haiku").
		if isAllDigits(tok) && len(tok) <= 2 {
			maj, err := strconv.Atoi(tok)
			if err == nil && maj > 0 && maj <= 99 {
				minV := 0
				if i+1 < len(tokens) && isAllDigits(tokens[i+1]) && len(tokens[i+1]) <= 2 {
					if m2, err2 := strconv.Atoi(tokens[i+1]); err2 == nil && m2 >= 0 && m2 <= 99 {
						minV = m2
					}
				}
				return maj, minV
			}
		}
	}
	return 0, 0
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
