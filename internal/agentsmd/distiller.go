package agentsmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type DistillOutput struct {
	SourceFiles      []string   `json:"sourceFiles"`
	OriginalWords    int        `json:"originalWords"`
	DistilledWords   int        `json:"distilledWords"`
	ReductionPercent float64    `json:"reductionPercent"`
	DroppedCageItems int        `json:"droppedCageItems"`
	Markdown         string     `json:"markdown"`
	LintReport       LintReport `json:"lintReport"`
}

// DistillRepository scans legacy instruction files (CLAUDE.md, SKILL.md, .cursorrules, etc.)
// alongside actual repository manifests (go.mod, package.json, Makefile, pyproject.toml)
// to synthesize a clean <=250-word AGENTS.md containing ONLY Environment Facts, Failure Traps, and Forbidden Boundaries.
func DistillRepository(repoRoot string) (DistillOutput, error) {
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		absRoot = repoRoot
	}
	quarantined := DiscoverLegacyFiles(absRoot)

	var sourceFiles []string
	var rawTexts []string
	origWords := 0

	for _, q := range quarantined {
		full := filepath.Join(absRoot, q.RelPath)
		raw, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		sourceFiles = append(sourceFiles, q.RelPath)
		rawTexts = append(rawTexts, string(raw))
		origWords += q.WordCount
	}

	envBullets := discoverManifestFacts(absRoot)
	var trapBullets []string
	var blackBullets []string
	dropped := 0

	seen := map[string]bool{}
	for _, e := range envBullets {
		seen[strings.ToLower(e)] = true
	}

	for _, doc := range rawTexts {
		for _, rawLine := range strings.Split(doc, "\n") {
			line := strings.TrimSpace(rawLine)
			line = strings.TrimLeft(line, "-*•0123456789.) ")
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "```") {
				continue
			}

			// Drop any procedural workflow, tool routing cage, persona filler, generic lecture, or step-halting rule
			if agt001WorkflowRE.MatchString(line) ||
				agt002ToolCageRE.MatchString(line) ||
				agt003PersonaRE.MatchString(line) ||
				agt006HaltRE.MatchString(line) ||
				(agt004StyleRE.MatchString(line) && !codeSpanRE.MatchString(line)) {
				dropped++
				continue
			}

			normKey := strings.ToLower(line)
			if seen[normKey] || CountWords(line) > 32 {
				continue
			}

			// Classify into the 3 SkillLens high-utility dimensions
			if blacklistRE.MatchString(line) {
				if len(blackBullets) < 5 {
					blackBullets = append(blackBullets, "- "+line)
					seen[normKey] = true
				}
				continue
			}
			if trapTrigger.MatchString(line) && trapRemedy.MatchString(line) {
				if len(trapBullets) < 5 {
					trapBullets = append(trapBullets, "- "+line)
					seen[normKey] = true
				}
				continue
			}
			if codeSpanRE.MatchString(line) || portRE.MatchString(line) || envVarRE.MatchString(line) {
				if len(envBullets) < 6 {
					envBullets = append(envBullets, "- "+line)
					seen[normKey] = true
				}
			}
		}
	}

	if len(envBullets) == 0 {
		envBullets = append(envBullets, "- Workspace root: `"+filepath.Base(absRoot)+"`")
	}
	if len(blackBullets) == 0 {
		blackBullets = append(blackBullets, "- NEVER commit secrets (`.env*`, `*token*`, `*.pem`) or modify files outside the active worktree without approval.")
	}

	var b strings.Builder
	b.WriteString("# AGENTS.md\n\n")
	b.WriteString("## Environment & Commands\n")
	for _, item := range envBullets {
		b.WriteString(item + "\n")
	}
	if len(trapBullets) > 0 {
		b.WriteString("\n## Traps & Failure Modes\n")
		for _, item := range trapBullets {
			b.WriteString(item + "\n")
		}
	}
	b.WriteString("\n## Boundaries & Blacklist\n")
	for _, item := range blackBullets {
		b.WriteString(item + "\n")
	}

	md := strings.TrimSpace(b.String()) + "\n"
	distilledWords := CountWords(md)
	redPct := 0.0
	if origWords > 0 && origWords > distilledWords {
		redPct = float64(origWords-distilledWords) * 100.0 / float64(origWords)
	}

	return DistillOutput{
		SourceFiles:      sourceFiles,
		OriginalWords:    origWords,
		DistilledWords:   distilledWords,
		ReductionPercent: redPct,
		DroppedCageItems: dropped,
		Markdown:         md,
		LintReport:       Lint(md, absRoot),
	}, nil
}

func discoverManifestFacts(repoRoot string) []string {
	var facts []string

	if raw, err := os.ReadFile(filepath.Join(repoRoot, "go.mod")); err == nil {
		firstLine := strings.Split(strings.TrimSpace(string(raw)), "\n")[0]
		facts = append(facts, fmt.Sprintf("- Go module (`%s`): build via `go build ./...`, test via `go test ./...`.", strings.TrimSpace(firstLine)))
	}

	if raw, err := os.ReadFile(filepath.Join(repoRoot, "package.json")); err == nil {
		var pkg struct {
			Name    string            `json:"name"`
			Scripts map[string]string `json:"scripts"`
		}
		if json.Unmarshal(raw, &pkg) == nil && len(pkg.Scripts) > 0 {
			var cmds []string
			for _, k := range []string{"build", "test", "lint", "check", "typecheck", "dev"} {
				if _, ok := pkg.Scripts[k]; ok {
					cmds = append(cmds, "`npm run "+k+"`")
				}
			}
			if len(cmds) > 0 {
				facts = append(facts, "- Node scripts (`package.json`): "+strings.Join(cmds, ", ")+".")
			}
		}
	}

	if _, err := os.Stat(filepath.Join(repoRoot, "pyproject.toml")); err == nil {
		facts = append(facts, "- Python project (`pyproject.toml`): run tests via `pytest -q`.")
	}

	if _, err := os.Stat(filepath.Join(repoRoot, "Cargo.toml")); err == nil {
		facts = append(facts, "- Rust crate (`Cargo.toml`): check/test via `cargo test`.")
	}

	return facts
}
