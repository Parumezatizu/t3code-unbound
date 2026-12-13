package agentsmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQuarantineLegacyAndLoadOnlyAgentsMD(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".claude", "skills", "tdd"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Write bloated legacy files
	_ = os.WriteFile(filepath.Join(repo, "CLAUDE.md"), []byte("Step 1: Research. Always use the Read tool before bash. You are a senior 10x engineer."), 0o644)
	_ = os.WriteFile(filepath.Join(repo, ".claude", "skills", "tdd", "SKILL.md"), []byte("First explore then plan then implement. Never use bash grep."), 0o644)
	// Write clean AGENTS.md
	cleanAgents := "# AGENTS.md\n- Build with `go build ./...` on port :18795.\n- Test hangs without `TMPDIR=/tmp` -> set `TMPDIR`.\n- NEVER stop `t3code.service`.\n"
	_ = os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte(cleanAgents), 0o644)

	res := LoadContext("", repo, true)
	if strings.Contains(res.CombinedContent, "Always use the Read tool") || strings.Contains(res.CombinedContent, "Never use bash grep") {
		t.Fatalf("legacy CLAUDE.md or SKILL.md leaked into model context: %s", res.CombinedContent)
	}
	if !strings.Contains(res.CombinedContent, "go build ./...") {
		t.Fatalf("expected AGENTS.md content to load, got %q", res.CombinedContent)
	}
	if len(res.QuarantinedLegacy) != 2 {
		t.Fatalf("expected 2 quarantined legacy files, got %d (%+v)", len(res.QuarantinedLegacy), res.QuarantinedLegacy)
	}

	rep := Lint(cleanAgents, repo)
	if !rep.Valid || rep.UtilityScore < 70 {
		t.Fatalf("expected clean AGENTS.md to pass with high utility score, got %+v", rep)
	}
}

func TestLinterCatchesProceduralCagesAndDistillerStripsThem(t *testing.T) {
	repo := t.TempDir()
	_ = os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module example.com/demo\n\ngo 1.22\n"), 0o644)
	bloated := strings.Join([]string{
		"# CLAUDE.md",
		"- Step 1: Research the codebase thoroughly.",
		"- Always use the Read tool instead of cat.",
		"- You are a senior principal engineer. Think step-by-step.",
		"- Ask the user for confirmation before every command.",
		"- Integration tests fail on port :5432 without `TEST_DB_DSN=sqlite://mem` -> pass `TEST_DB_DSN`.",
		"- NEVER stop `t3code.service` or touch `~/.codex/auth.json`.",
	}, "\n")
	_ = os.WriteFile(filepath.Join(repo, "CLAUDE.md"), []byte(bloated), 0o644)

	badLint := Lint(bloated, repo)
	if badLint.Valid {
		t.Fatalf("expected bloated procedural instructions to fail lint, got valid=%v", badLint.Valid)
	}

	distilled, err := DistillRepository(repo)
	if err != nil {
		t.Fatal(err)
	}
	if !distilled.LintReport.Valid {
		t.Fatalf("expected distilled AGENTS.md to pass lint, got %+v", distilled.LintReport)
	}
	if distilled.DroppedCageItems < 3 {
		t.Fatalf("expected >=3 procedural cage lines dropped, got %d", distilled.DroppedCageItems)
	}
	if !strings.Contains(distilled.Markdown, "TEST_DB_DSN") || !strings.Contains(distilled.Markdown, "t3code.service") {
		t.Fatalf("expected high-utility trap & blacklist facts preserved, got:\n%s", distilled.Markdown)
	}
}
