package tier

import "testing"

func TestClassifyFrontierAndCrutchReversal(t *testing.T) {
	cases := []struct {
		model     string
		effort    string
		wantBase  Tier
		wantEff   Tier
		wantAdv   string
	}{
		{"openai-codex/gpt-6.3-astra", "high", TierFrontier, TierFrontier, ""},
		{"anthropic/claude-opus-5-5", "high", TierFrontier, TierFrontier, ""},
		{"anthropic/claude-fable-5", "high", TierFrontier, TierFrontier, ""},
		{"google/gemini-4-carbon", "high", TierFrontier, TierFrontier, ""},
		{"openai-codex/gpt-6.3-astra", "low", TierFrontier, TierBorderline, "LOW_EFFORT_DOWNGRADE"},
		{"opencode-go/mimo-v2.6-pro", "high", TierBorderline, TierBorderline, ""},
		{"opencode-go/qwen3.8-max", "high", TierBorderline, TierBorderline, ""},
		{"openai-codex/gpt-6.2-sol", "medium", TierLower, TierLower, "CRUTCH_TO_CAGE_LOWER"},
		{"anthropic/claude-sonnet-5-5", "high", TierLower, TierLower, "CRUTCH_TO_CAGE_LOWER"},
		{"opencode-go/deepseek-v4.1-flash", "high", TierLower, TierLower, "CRUTCH_TO_CAGE_LOWER"},
		{"qwen4-strata/qwen4-35b-a3b-gsqrco-iq3xxs", "high", TierLower, TierLower, "CRUTCH_TO_CAGE_LOWER"},
	}

	for _, tc := range cases {
		got := Classify(tc.model, tc.effort, nil)
		if got.BaseTier != tc.wantBase {
			t.Errorf("Classify(%q, %q) BaseTier = %q, want %q", tc.model, tc.effort, got.BaseTier, tc.wantBase)
		}
		if got.EffectiveTier != tc.wantEff {
			t.Errorf("Classify(%q, %q) EffectiveTier = %q, want %q", tc.model, tc.effort, got.EffectiveTier, tc.wantEff)
		}
		if got.AdvisoryCode != tc.wantAdv {
			t.Errorf("Classify(%q, %q) AdvisoryCode = %q, want %q", tc.model, tc.effort, got.AdvisoryCode, tc.wantAdv)
		}
	}
}
