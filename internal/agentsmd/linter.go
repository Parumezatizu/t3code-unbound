package agentsmd

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	RecommendedWordBudget = 250
	HardWordCeiling       = 400
)

type Violation struct {
	RuleID   string `json:"ruleId"`   // AGT001..AGT006, AGT_PATH
	Severity string `json:"severity"` // "ERROR" | "WARN"
	Line     int    `json:"line"`
	Message  string `json:"message"`
	Excerpt  string `json:"excerpt,omitempty"`
}

type LintReport struct {
	Valid              bool        `json:"valid"`
	WordCount          int         `json:"wordCount"`
	RecommendedBudget  int         `json:"recommendedBudget"`
	UtilityScore       int         `json:"utilityScore"` // 0..100 SkillLens Utility Density Score
	EnvFactCount       int         `json:"envFactCount"`
	FailureTrapCount   int         `json:"failureTrapCount"`
	BlacklistCount     int         `json:"blacklistCount"`
	DeadPaths          []string    `json:"deadPaths,omitempty"`
	Violations         []Violation `json:"violations"`
}

var (
	agt001WorkflowRE = regexp.MustCompile(`(?i)(\b(step|phase|stage)\s*[1-9]\s*[:\-]\s*(research|explore|understand|plan|analyze|implement|verify)|\bfirst\s+(explore|read|research|plan).{0,60}then\s+(plan|implement|edit|execute)|research\s*(->|→)\s*(plan|strategy)\s*(->|→)|(まず|最初に).{0,25}(調査|計画).{0,25}(次に|その後).{0,25}(実装|編集))`)
	agt002ToolCageRE = regexp.MustCompile(`(?i)(\b(always|must|prefer)\s+use\s+(the\s+)?(read|edit|write|grep|glob|apply_patch|subagent)\s+tool|\bnever\s+use\s+(bash|cat|grep|sed|awk|python)\s+(to|for)\s+(read|search|edit)|\bread\s+the\s+(entire|full|whole)\s+file\s+before|(専用ツール|Readツール).{0,20}(使え|優先|必ず))`)
	agt003PersonaRE  = regexp.MustCompile(`(?i)(\byou\s+are\s+a\s+(senior|staff|principal|10x|expert)\b|\bthink\s+step[\s\-]by[\s\-]step\b|\btake\s+a\s+deep\s+breath\b|\bultrathink\b|あなたは(熟練|優秀|シニア)の)`)
	agt004StyleRE    = regexp.MustCompile(`(?i)(\bwrite\s+clean\b|\bmaintainable\s+code\b|\bfollow\s+(SOLID|DRY|KISS|best\s+practices)\b|\bmeaningful\s+variable\s+names\b|\bcomprehensive\s+comments\b)`)
	agt006HaltRE     = regexp.MustCompile(`(?i)(\bask\s+(the\s+)?user\s+for\s+(permission|confirmation)\s+before\s+(every|each|any)\b|\bstop\s+and\s+wait\s+for\s+approval\s+after\s+each\s+step\b|(毎回|各ステップごとに)(必ず)?(確認|許可)を求め)`)

	codeSpanRE  = regexp.MustCompile("`[^`]+`")
	portRE      = regexp.MustCompile(`:\d{2,5}\b`)
	envVarRE    = regexp.MustCompile(`\b[A-Z][A-Z0-9_]{2,}=`)
	relPathRE   = regexp.MustCompile("(?:^|\\s|`)([a-zA-Z0-9_.-]+(?:/[a-zA-Z0-9_.-]+)+)(?:$|\\s|`|[,.:;)])")
	trapTrigger = regexp.MustCompile(`(?i)(\bfails?\b|\bhangs?\b|\boverwrites?\b|\bpanic\b|\btimeout\b|\bdeadlock\b|\bcorrupts?\b|\berror\b|失敗|ハング|上書き|壊れる|タイムアウト|競合)`)
	trapRemedy  = regexp.MustCompile(`(?i)(->|→|\bbecause\b|\binstead\b|\brequires?\b|\bset\b|\bpass\b|\bmust\b|代わりに|必要|指定)`)
	blacklistRE = regexp.MustCompile(`(?i)(\bNEVER\b|\bDO\s+NOT\b|\bFORBIDDEN\b|禁止|絶対に〜?しない|触らない|停止しない)`)
)

// Lint validates an AGENTS.md document against FreeHand A1 minimalism and SkillLens 3-dimension utility criteria.
func Lint(content string, repoRoot string) LintReport {
	words := CountWords(content)
	report := LintReport{
		WordCount:         words,
		RecommendedBudget: RecommendedWordBudget,
		Violations:        []Violation{},
	}

	if strings.TrimSpace(content) == "" {
		report.Valid = true
		return report
	}

	lines := strings.Split(content, "\n")
	inFence := false
	fenceLines := 0
	fenceStart := 0
	errorCount := 0
	warnCount := 0
	deadPathSet := map[string]bool{}

	for idx, rawLine := range lines {
		lineNo := idx + 1
		trimmed := strings.TrimSpace(rawLine)

		if strings.HasPrefix(trimmed, "```") {
			if !inFence {
				inFence = true
				fenceLines = 0
				fenceStart = lineNo
			} else {
				if fenceLines > 12 {
					warnCount++
					report.Violations = append(report.Violations, Violation{
						RuleID:   "AGT005",
						Severity: "WARN",
						Line:     fenceStart,
						Message:  fmt.Sprintf("Fenced code block spans %d lines (>12 lines); keep AGENTS.md declarative and compact.", fenceLines),
					})
				}
				inFence = false
			}
			continue
		}
		if inFence {
			fenceLines++
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		// Negative cage anti-patterns
		if agt001WorkflowRE.MatchString(trimmed) {
			errorCount++
			report.Violations = append(report.Violations, Violation{
				RuleID:   "AGT001",
				Severity: "ERROR",
				Line:     lineNo,
				Message:  "Procedural workflow staging cages frontier models (FreeHand A1 violation). State environment facts and boundaries only.",
				Excerpt:  truncateExcerpt(trimmed),
			})
		}
		if agt002ToolCageRE.MatchString(trimmed) {
			errorCount++
			report.Violations = append(report.Violations, Violation{
				RuleID:   "AGT002",
				Severity: "ERROR",
				Line:     lineNo,
				Message:  "Tool-wrapper routing rule restricts shell pipeline autonomy (FreeHand A2 violation).",
				Excerpt:  truncateExcerpt(trimmed),
			})
		}
		if agt003PersonaRE.MatchString(trimmed) {
			warnCount++
			report.Violations = append(report.Violations, Violation{
				RuleID:   "AGT003",
				Severity: "WARN",
				Line:     lineNo,
				Message:  "Persona / meta-cognitive filler wastes static prefix tokens without adding environment truth.",
				Excerpt:  truncateExcerpt(trimmed),
			})
		}
		if agt004StyleRE.MatchString(trimmed) && !codeSpanRE.MatchString(trimmed) {
			warnCount++
			report.Violations = append(report.Violations, Violation{
				RuleID:   "AGT004",
				Severity: "WARN",
				Line:     lineNo,
				Message:  "Generic coding-style platitude with zero repo-specific commands or paths (low SkillLens utility).",
				Excerpt:  truncateExcerpt(trimmed),
			})
		}
		if agt006HaltRE.MatchString(trimmed) {
			errorCount++
			report.Violations = append(report.Violations, Violation{
				RuleID:   "AGT006",
				Severity: "ERROR",
				Line:     lineNo,
				Message:  "Routine step-by-step confirmation rule induces premature turn halts; rely on Boundary Guard for external actions.",
				Excerpt:  truncateExcerpt(trimmed),
			})
		}

		// Positive SkillLens utility signals
		hasConcreteRef := codeSpanRE.MatchString(trimmed) || portRE.MatchString(trimmed) || envVarRE.MatchString(trimmed)
		if hasConcreteRef {
			report.EnvFactCount++
		}
		if trapTrigger.MatchString(trimmed) && trapRemedy.MatchString(trimmed) {
			report.FailureTrapCount++
		}
		if blacklistRE.MatchString(trimmed) && !agt002ToolCageRE.MatchString(trimmed) && (hasConcreteRef || relPathRE.MatchString(trimmed)) {
			report.BlacklistCount++
		}

		// Optional repo path grounding check
		if repoRoot != "" {
			matches := relPathRE.FindAllStringSubmatch(trimmed, -1)
			for _, m := range matches {
				if len(m) < 2 {
					continue
				}
				cand := strings.Trim(m[1], "`'\".,:;)")
				if looksLikeRepoPath(cand) {
					full := filepath.Join(repoRoot, cand)
					if _, err := os.Stat(full); os.IsNotExist(err) && !strings.Contains(cand, "*") {
						if !deadPathSet[cand] {
							deadPathSet[cand] = true
							report.DeadPaths = append(report.DeadPaths, cand)
						}
					}
				}
			}
		}
	}

	if words > HardWordCeiling {
		errorCount++
		report.Violations = append(report.Violations, Violation{
			RuleID:   "AGT005",
			Severity: "ERROR",
			Line:     1,
			Message:  fmt.Sprintf("Word count %d exceeds hard ceiling (%d words). Trim procedural prose.", words, HardWordCeiling),
		})
	} else if words > RecommendedWordBudget {
		warnCount++
		report.Violations = append(report.Violations, Violation{
			RuleID:   "AGT005",
			Severity: "WARN",
			Line:     1,
			Message:  fmt.Sprintf("Word count %d exceeds recommended <=%d-word budget.", words, RecommendedWordBudget),
		})
	}

	for _, dp := range report.DeadPaths {
		warnCount++
		report.Violations = append(report.Violations, Violation{
			RuleID:   "AGT_PATH",
			Severity: "WARN",
			Line:     1,
			Message:  fmt.Sprintf("Referenced path '%s' does not exist in workspace (stale legacy drift).", dp),
		})
	}

	// Compute SkillLens Utility Density Score (0..100)
	envScore := minInt(35, (report.EnvFactCount*35)/3)
	trapScore := minInt(35, (report.FailureTrapCount*35)/2)
	blackScore := 0
	if report.BlacklistCount >= 1 {
		blackScore = 30
	}
	rawScore := envScore + trapScore + blackScore - (25 * errorCount) - (10 * warnCount) - (10 * len(report.DeadPaths))
	if rawScore < 0 {
		rawScore = 0
	}
	if rawScore > 100 {
		rawScore = 100
	}
	report.UtilityScore = rawScore
	report.Valid = errorCount == 0
	return report
}

func looksLikeRepoPath(s string) bool {
	if strings.Contains(s, "://") || strings.HasPrefix(s, "http") || strings.HasPrefix(s, "v1/") || strings.HasPrefix(s, "arXiv") {
		return false
	}
	first := strings.Split(s, "/")[0]
	switch first {
	case "src", "cmd", "internal", "pkg", "web", "apps", "packages", "scripts", "tests", "test", "docs", "api", "config":
		return true
	}
	return false
}

func truncateExcerpt(s string) string {
	if len(s) <= 96 {
		return s
	}
	return s[:93] + "..."
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
