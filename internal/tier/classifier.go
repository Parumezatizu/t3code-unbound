package tier

import (
	"fmt"
	"regexp"
	"strings"
)

type Tier string

const (
	TierFrontier   Tier = "frontier"
	TierBorderline Tier = "borderline"
	TierLower      Tier = "lower"
)

type Pricing struct {
	InputPer1M  float64 `json:"inputPer1M"`
	CachedPer1M float64 `json:"cachedPer1M"`
	OutputPer1M float64 `json:"outputPer1M"`
}

type Classification struct {
	RawModelID        string  `json:"rawModelId"`
	NormalizedID      string  `json:"normalizedId"`
	BaseTier          Tier    `json:"baseTier"`
	EffectiveTier     Tier    `json:"effectiveTier"`
	RecommendedEffort string  `json:"recommendedEffort"`
	RuleSource        string  `json:"ruleSource"`
	AdvisoryCode      string  `json:"advisoryCode,omitempty"`
	AdvisoryMessage   string  `json:"advisoryMessage,omitempty"`
	Pricing           Pricing `json:"pricing"`
	HasKnownPricing   bool    `json:"hasKnownPricing"`
}

var (
	providerPrefixRE = regexp.MustCompile(`^(?:openai-codex|opencode-go|opencode|openrouter|litellm|vertex_ai|bedrock|azure|anthropic|openai|google|deepseek|xai|qwen|moonshot|xiaomi|(?:global|us|eu|apac)\.anthropic)[/:.]+`)
	dateSuffixRE     = regexp.MustCompile(`-(?:202\d-?\d{2}-?\d{2}|\d{4})(?:-preview)?$`)

	lowerGuardPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?:^|[-_])distill(?:[-_]|$)`),
		regexp.MustCompile(`(?:^|[-_.:])(?:iq[123][a-z0-9_]*|q[23]_[a-z0-9_]+)(?:$|[-_.:])`),
		regexp.MustCompile(`(?:^|[-_.])(?:flash|lite|mini|nano|haiku|sol|luna|hydrogen|fast)(?:$|[-_.\d])`),
		regexp.MustCompile(`^claude-(?:\d+(?:[.-]\d+)?-)?sonnet`),
		regexp.MustCompile(`(?:^|[-_])(?:[1-9]|1[0-6]|2\d|3[02])b(?:$|[-_])`),
	}

	frontierPatterns = []*regexp.Regexp{
		regexp.MustCompile(`^gpt-6(?:\.\d+)?-astra\b`),
		regexp.MustCompile(`^claude-(?:fable|mythos)-5(?:[.-]\d+)?\b`),
		regexp.MustCompile(`^claude-opus-5(?:[.-]\d+)?\b`),
		regexp.MustCompile(`^gemini-4(?:\.\d+)?-(?:carbon|neon|argon)\b`),
	}

	borderlinePatterns = []*regexp.Regexp{
		regexp.MustCompile(`^(?:gpt-6(?:\.\d+)?-terra|gpt-5\.[45])\b`),
		regexp.MustCompile(`^claude-opus-4(?:[.-]\d+)?\b`),
		regexp.MustCompile(`^(?:gemini-3\.1-pro|deep-research-max)\b`),
		regexp.MustCompile(`^(?:deepseek-v4(?:\.\d+)?-pro|deepseek-r1(?:-\d+)?)\b`),
		regexp.MustCompile(`^(?:mimo-v2\.[56]-pro|qwen3\.8-max|grok-4\.[789]|kimi-k3(?:\.\d+)?(?:-pro)?|qwen4-35b-a3b|glm-5\.[23])\b`),
	}
)

func NormalizeModelID(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	for providerPrefixRE.MatchString(s) {
		s = providerPrefixRE.ReplaceAllString(s, "")
	}
	s = dateSuffixRE.ReplaceAllString(s, "")
	return s
}

func Classify(rawID string, configuredEffort string, overrides map[string]string) Classification {
	norm := NormalizeModelID(rawID)
	var base Tier
	source := "builtin_registry"

	if overrides != nil {
		if t, ok := overrides[rawID]; ok && validTier(t) {
			base = Tier(t)
			source = "user_override"
		} else if t, ok := overrides[norm]; ok && validTier(t) {
			base = Tier(t)
			source = "user_override"
		}
	}

	if base == "" {
		if matchesAny(norm, lowerGuardPatterns) || norm == "qwen3.7-plus" || norm == "kimi-k2.7-code" {
			base = TierLower
			source = "builtin_guard"
		} else if matchesAny(norm, frontierPatterns) {
			base = TierFrontier
		} else if matchesAny(norm, borderlinePatterns) {
			base = TierBorderline
		} else {
			base = TierBorderline
			source = "unknown_fallback"
		}
	}

	recEffort := "high"
	if strings.HasPrefix(norm, "grok-4.7") {
		recEffort = "xhigh"
	} else if strings.HasPrefix(norm, "kimi-k3") {
		recEffort = "max"
	}

	effective := base
	var advCode, advMsg string

	eff := strings.ToLower(strings.TrimSpace(configuredEffort))
	if eff == "none" || eff == "off" || eff == "minimal" || eff == "low" {
		if base == TierFrontier {
			effective = TierBorderline
			advCode = "LOW_EFFORT_DOWNGRADE"
			advMsg = fmt.Sprintf("%s is set to reasoning_effort=%s; minimal-harness frontier gains require >= high.", rawID, eff)
		} else if base == TierBorderline {
			effective = TierLower
			advCode = "LOW_EFFORT_DOWNGRADE"
			advMsg = fmt.Sprintf("%s at reasoning_effort=%s falls into the lower-tier crutch zone.", rawID, eff)
		}
	}

	if effective == TierLower && advCode == "" {
		advCode = "CRUTCH_TO_CAGE_LOWER"
		advMsg = fmt.Sprintf("Non-frontier model '%s' selected. In arXiv:2612.02442, minimal harnesses score 5.1-6.7 pp lower on lower-tier models (Crutch-to-Cage reversal). Switch to GPT-6.3-Astra, Claude Opus 5.5, or Gemini 4 Carbon for optimal results.", rawID)
	}

	pr, known := LookupPricing(norm)
	return Classification{
		RawModelID:        rawID,
		NormalizedID:      norm,
		BaseTier:          base,
		EffectiveTier:     effective,
		RecommendedEffort: recEffort,
		RuleSource:        source,
		AdvisoryCode:      advCode,
		AdvisoryMessage:   advMsg,
		Pricing:           pr,
		HasKnownPricing:   known,
	}
}

func LookupPricing(norm string) (Pricing, bool) {
	switch {
	case strings.HasPrefix(norm, "gpt-6") && strings.Contains(norm, "astra"):
		return Pricing{InputPer1M: 10.0, CachedPer1M: 1.0, OutputPer1M: 50.0}, true
	case strings.HasPrefix(norm, "gpt-6") && strings.Contains(norm, "terra"):
		return Pricing{InputPer1M: 1.0, CachedPer1M: 0.1, OutputPer1M: 5.0}, true
	case strings.HasPrefix(norm, "gpt-6") && strings.Contains(norm, "sol"):
		return Pricing{InputPer1M: 2.0, CachedPer1M: 0.2, OutputPer1M: 10.0}, true
	case strings.HasPrefix(norm, "gpt-6") && strings.Contains(norm, "luna"):
		return Pricing{InputPer1M: 0.1, CachedPer1M: 0.01, OutputPer1M: 0.5}, true
	case strings.HasPrefix(norm, "claude-opus-5") || strings.HasPrefix(norm, "claude-fable-5") || strings.HasPrefix(norm, "claude-mythos-5"):
		return Pricing{InputPer1M: 4.0, CachedPer1M: 0.2, OutputPer1M: 20.0}, true
	case strings.HasPrefix(norm, "claude-sonnet-5"):
		return Pricing{InputPer1M: 3.0, CachedPer1M: 0.3, OutputPer1M: 15.0}, true
	case strings.HasPrefix(norm, "claude-haiku-5"):
		return Pricing{InputPer1M: 0.1, CachedPer1M: 0.01, OutputPer1M: 0.5}, true
	case strings.HasPrefix(norm, "gemini-4-carbon") || strings.HasPrefix(norm, "gemini-4-neon") || strings.HasPrefix(norm, "gemini-4-argon"):
		return Pricing{InputPer1M: 4.0, CachedPer1M: 0.2, OutputPer1M: 20.0}, true
	case strings.HasPrefix(norm, "gemini-3.1-pro"):
		return Pricing{InputPer1M: 2.0, CachedPer1M: 0.2, OutputPer1M: 12.0}, true
	case strings.HasPrefix(norm, "deepseek-v4-pro"):
		return Pricing{InputPer1M: 0.66, CachedPer1M: 0.022, OutputPer1M: 1.98}, true
	case strings.HasPrefix(norm, "mimo-v2.6-pro") || strings.HasPrefix(norm, "mimo-v2.5-pro"):
		return Pricing{InputPer1M: 0.435, CachedPer1M: 0.0036, OutputPer1M: 0.87}, true
	case strings.HasPrefix(norm, "qwen3.8-max"):
		return Pricing{InputPer1M: 2.0, CachedPer1M: 0.25, OutputPer1M: 6.0}, true
	case strings.HasPrefix(norm, "grok-4.7"):
		return Pricing{InputPer1M: 2.0, CachedPer1M: 0.5, OutputPer1M: 6.0}, true
	case strings.HasPrefix(norm, "kimi-k3"):
		return Pricing{InputPer1M: 3.0, CachedPer1M: 0.3, OutputPer1M: 15.0}, true
	case strings.HasPrefix(norm, "glm-5"):
		return Pricing{InputPer1M: 1.4, CachedPer1M: 0.26, OutputPer1M: 4.4}, true
	case strings.HasPrefix(norm, "qwen4-35b-a3b"):
		return Pricing{InputPer1M: 0.0, CachedPer1M: 0.0, OutputPer1M: 0.0}, true
	default:
		return Pricing{}, false
	}
}

func EstimateCostUSD(pr Pricing, uncachedIn, cachedIn, out int) float64 {
	if uncachedIn < 0 {
		uncachedIn = 0
	}
	if cachedIn < 0 {
		cachedIn = 0
	}
	if out < 0 {
		out = 0
	}
	return (float64(uncachedIn)*pr.InputPer1M + float64(cachedIn)*pr.CachedPer1M + float64(out)*pr.OutputPer1M) / 1_000_000.0
}

func validTier(s string) bool {
	return s == string(TierFrontier) || s == string(TierBorderline) || s == string(TierLower)
}

func matchesAny(s string, list []*regexp.Regexp) bool {
	for _, re := range list {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}
