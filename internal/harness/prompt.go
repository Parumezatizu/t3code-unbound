package harness

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Parumezatizu/t3code-unbound/internal/quota"
)

// CoreRuntimePromptTemplate is purposefully ~195 words and completely free of workflow stages,
// tool-routing prescriptions, or persona filler (arXiv:2612.02442 FreeHand A1-A5).
const CoreRuntimePromptTemplate = `You are operating directly on a local Unix machine via a single tool: bash(command, timeout_s?, description?).

Environment:
- Workspace root: %s
- Session directory ($UNBOUND_SESSION): %s
- Conversation transcript: $UNBOUND_SESSION/transcript.json

Working memory:
- $UNBOUND_SESSION/transcript.json stores this conversation as a JSON array of role items ("user", "assistant", "tool").
- A status meter appears at the end of the latest user or tool entry showing context usage, cache hit rate, session cost, elapsed time, and subscription quota when available.
- If context grows large with stale logs or superseded output, you may inspect and edit $UNBOUND_SESSION/transcript.json directly (for example with python3 or jq) to summarize or prune older entries while keeping valid JSON and matching tool_calls/tool_call_id pairs.
- Command outputs exceeding %d characters are middle-truncated inline and saved in full under $UNBOUND_SESSION/outputs/.

Boundaries:
- Commands within the workspace and $UNBOUND_SESSION run directly.
- Operations crossing outside the workspace boundary, touching system services or credentials, or pushing to remote repositories pause for user approval in the client.`

// BuildSystemPrompt combines the ~195-word static runtime contract with AGENTS.md (when present and trusted).
// Dynamic per-turn telemetry is NEVER placed here so prefix caching remains 100% stable across turns.
func BuildSystemPrompt(worktreeRoot, sessionDir, mode, agentsMD string, maxOutputChars int) string {
	if maxOutputChars <= 0 {
		maxOutputChars = 40000
	}
	base := fmt.Sprintf(CoreRuntimePromptTemplate, worktreeRoot, sessionDir, maxOutputChars)

	var sb strings.Builder
	sb.WriteString(base)

	if strings.EqualFold(strings.TrimSpace(mode), "plan") {
		sb.WriteString("\n- Client mode is currently Plan: read and analyze freely; file or git mutations require user approval until switched to Code mode.")
	}

	trimmedAgents := strings.TrimSpace(agentsMD)
	if trimmedAgents != "" {
		sb.WriteString("\n\n<AGENTS.md>\n")
		sb.WriteString(trimmedAgents)
		sb.WriteString("\n</AGENTS.md>")
	}
	return sb.String()
}

type MeterStats struct {
	ContextUsedTokens int
	ContextWindow     int
	CachedInputTokens int
	TotalInputTokens  int
	SessionCostUSD    float64
	StepIndex         int
	TurnElapsed       time.Duration
	TranscriptBytes   int
	Quota             quota.MeterReading
}

// FormatMeterLine builds the 1-line non-prescriptive telemetry footer appended to the latest user/tool payload.
// When t3code-quota-plugin is active, subscription remaining % and reset countdowns are included;
// when absent, the quota segment is omitted cleanly with zero errors.
func FormatMeterLine(st MeterStats) string {
	ctxWin := st.ContextWindow
	if ctxWin <= 0 {
		ctxWin = 272000
	}
	used := st.ContextUsedTokens
	if used <= 0 && st.TranscriptBytes > 0 {
		// Initial pre-response token approximation (~3.8 bytes/token)
		used = st.TranscriptBytes / 4
	}
	pct := float64(used) * 100.0 / float64(ctxWin)
	if pct > 100 {
		pct = 100
	}

	var parts []string
	parts = append(parts, fmt.Sprintf("ctx %s/%s (%.0f%%)", formatCompactTokens(used), formatCompactTokens(ctxWin), math.Round(pct)))

	if st.TotalInputTokens > 0 {
		cachePct := float64(st.CachedInputTokens) * 100.0 / float64(st.TotalInputTokens)
		parts = append(parts, fmt.Sprintf("cache %.0f%%", math.Round(cachePct)))
	}

	if st.SessionCostUSD > 0 {
		parts = append(parts, fmt.Sprintf("cost $%.3f", st.SessionCostUSD))
	}

	step := st.StepIndex
	if step <= 0 {
		step = 1
	}
	secs := int(st.TurnElapsed.Seconds())
	if secs < 0 {
		secs = 0
	}
	parts = append(parts, fmt.Sprintf("step %d · %ds", step, secs))

	if st.Quota.Available && st.Quota.FormattedMeter != "" {
		parts = append(parts, st.Quota.FormattedMeter)
	}

	return "[meter | " + strings.Join(parts, " | ") + "]"
}

func formatCompactTokens(n int) string {
	if n >= 1_000_000 {
		v := float64(n) / 1_000_000.0
		if math.Abs(v-math.Round(v)) < 0.05 {
			return fmt.Sprintf("%.0fM", v)
		}
		return fmt.Sprintf("%.1fM", v)
	}
	if n >= 1_000 {
		v := float64(n) / 1_000.0
		if v >= 100 || math.Abs(v-math.Round(v)) < 0.05 {
			return fmt.Sprintf("%.0fk", v)
		}
		return fmt.Sprintf("%.1fk", v)
	}
	return fmt.Sprintf("%d", n)
}
