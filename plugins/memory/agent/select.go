package agentmemory

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/OrdalieTech/orb/ai"
)

// SelectCompactorModel selects a cheap, modern, same-provider compactor model
// without hardcoding any model IDs or version numbers.
func SelectCompactorModel(session *ai.Model, available []ai.Model, explicit string) *ai.Model {
	exp := strings.TrimSpace(explicit)
	if strings.EqualFold(exp, "off") || strings.EqualFold(exp, "none") {
		return nil
	}
	if exp != "" {
		if m := findExplicitModel(available, exp); m != nil {
			return m
		}
		return nil
	}
	if session == nil {
		return nil
	}

	// When the session itself has zero catalog cost (e.g. OAuth subscription or
	// local proxy), stay on the session model to avoid billing surprises.
	if session.Cost.Input <= 0 {
		cp := *session
		return &cp
	}

	ctxFloor := min(session.ContextWindow/2, 128000)
	maxTokFloor := min(session.MaxTokens/2, 8192)
	isAggregator := isMultiVendorAggregator(session.Provider)

	type candidate struct {
		model   ai.Model
		major   int
		minor   int
		blended float64
	}

	var pool []candidate
	for _, m := range available {
		if m.Provider != session.Provider {
			continue
		}
		if m.Type != "" && m.Type != "chat" {
			continue
		}
		if !slices.Contains(m.Input, ai.InputText) {
			continue
		}
		if m.ContextWindow < ctxFloor || m.MaxTokens < maxTokFloor {
			continue
		}
		if m.Cost.Input <= 0 {
			continue
		}
		if isNonInteractiveVariant(m.ID) {
			continue
		}
		b := blendedCost(m)
		if isAggregator && b < 0.05 {
			continue
		}
		maj, minV := parseModelVersion(m.ID)
		pool = append(pool, candidate{
			model:   m,
			major:   maj,
			minor:   minV,
			blended: b,
		})
	}

	if len(pool) == 0 {
		cp := *session
		return &cp
	}

	// Narrow to the same vendor family when available on multi-vendor providers.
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

	// Find maxMajor among surviving candidates.
	maxMajor := 0
	for _, c := range pool {
		if c.major > maxMajor {
			maxMajor = c.major
		}
	}

	sessionBlended := blendedCost(*session)

	pickFrom := func(minMajor int) *ai.Model {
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
		top := tier[0]
		if top.blended*2 <= sessionBlended {
			cp := top.model
			return &cp
		}
		return nil
	}

	if maxMajor > 0 {
		if m := pickFrom(maxMajor); m != nil {
			return m
		}
		if maxMajor-1 >= 1 {
			if m := pickFrom(maxMajor - 1); m != nil {
				return m
			}
		}
	} else {
		if m := pickFrom(0); m != nil {
			return m
		}
	}

	cp := *session
	return &cp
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
