package agentsmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type QuarantinedFile struct {
	RelPath   string `json:"relPath"`
	WordCount int    `json:"wordCount"`
	Reason    string `json:"reason"`
}

type LoadResult struct {
	GlobalAgentsPath   string            `json:"globalAgentsPath,omitempty"`
	LoadedPaths        []string          `json:"loadedPaths"`
	CombinedContent    string            `json:"combinedContent"`
	WordCount          int               `json:"wordCount"`
	WorkspaceTrusted   bool              `json:"workspaceTrusted"`
	QuarantinedLegacy  []QuarantinedFile `json:"quarantinedLegacy"`
	ClientAdvisoryNote string            `json:"clientAdvisoryNote,omitempty"`
}

var legacyCandidates = []string{
	"CLAUDE.md",
	"CLAUDE.local.md",
	".cursorrules",
	".windsurfrules",
	filepath.Join(".github", "copilot-instructions.md"),
}

// LoadContext loads ONLY AGENTS.md (global ~/.unbound/AGENTS.md + hierarchical repo AGENTS.md when trusted)
// and strictly quarantines legacy CLAUDE.md, .cursorrules, and skill directories so they never cage frontier models.
func LoadContext(unboundHome, cwd string, trusted bool) LoadResult {
	res := LoadResult{
		WorkspaceTrusted: trusted,
		LoadedPaths:      []string{},
	}

	var sections []string

	// 1. Optional global ~/.unbound/AGENTS.md
	if unboundHome != "" {
		gPath := filepath.Join(unboundHome, "AGENTS.md")
		if raw, err := os.ReadFile(gPath); err == nil {
			txt := strings.TrimSpace(string(raw))
			if txt != "" {
				res.GlobalAgentsPath = gPath
				res.LoadedPaths = append(res.LoadedPaths, gPath)
				sections = append(sections, txt)
			}
		}
	}

	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		absCwd = cwd
	}
	repoRoot := findGitRoot(absCwd)
	if repoRoot == "" {
		repoRoot = absCwd
	}

	// 2. Trusted workspace AGENTS.md chain from repoRoot -> absCwd
	if trusted {
		chain := dirChain(repoRoot, absCwd)
		for _, dir := range chain {
			p := filepath.Join(dir, "AGENTS.md")
			if raw, err := os.ReadFile(p); err == nil {
				txt := strings.TrimSpace(string(raw))
				if txt != "" {
					res.LoadedPaths = append(res.LoadedPaths, p)
					sections = append(sections, txt)
				}
			}
		}
	}

	// 3. Detect & Quarantine legacy instruction/skill files (never injected into model context!)
	res.QuarantinedLegacy = DiscoverLegacyFiles(repoRoot)

	res.CombinedContent = strings.Join(sections, "\n\n")
	res.WordCount = CountWords(res.CombinedContent)

	if len(res.LoadedPaths) == 0 && len(res.QuarantinedLegacy) > 0 {
		totalLegacyWords := 0
		names := make([]string, 0, len(res.QuarantinedLegacy))
		for _, q := range res.QuarantinedLegacy {
			totalLegacyWords += q.WordCount
			if len(names) < 3 {
				names = append(names, q.RelPath)
			}
		}
		res.ClientAdvisoryNote = fmt.Sprintf(
			"Quarantined %d legacy instruction file(s) (%s; %d words) to prevent frontier policy caging. Run 'unbound agents distill' or use the Workbench to generate a <=250-word AGENTS.md.",
			len(res.QuarantinedLegacy),
			strings.Join(names, ", "),
			totalLegacyWords,
		)
	}

	return res
}

func DiscoverLegacyFiles(repoRoot string) []QuarantinedFile {
	var out []QuarantinedFile
	seen := map[string]bool{}

	addFile := func(absPath, reason string) {
		if seen[absPath] {
			return
		}
		info, err := os.Stat(absPath)
		if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > 512*1024 {
			return
		}
		raw, err := os.ReadFile(absPath)
		if err != nil {
			return
		}
		txt := strings.TrimSpace(string(raw))
		if txt == "" {
			return
		}
		rel, err := filepath.Rel(repoRoot, absPath)
		if err != nil {
			rel = filepath.Base(absPath)
		}
		seen[absPath] = true
		out = append(out, QuarantinedFile{
			RelPath:   rel,
			WordCount: CountWords(txt),
			Reason:    reason,
		})
	}

	for _, rel := range legacyCandidates {
		addFile(filepath.Join(repoRoot, rel), "Legacy procedural agent instructions quarantined")
	}

	// Scan .claude/skills/**/SKILL.md, .agents/skills/**/SKILL.md, .cursor/rules/*.mdc
	for _, sub := range []string{
		filepath.Join(repoRoot, ".claude", "skills"),
		filepath.Join(repoRoot, ".claude", "commands"),
		filepath.Join(repoRoot, ".agents", "skills"),
		filepath.Join(repoRoot, ".cursor", "rules"),
	} {
		_ = filepath.Walk(sub, func(path string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if ext == ".md" || ext == ".mdc" {
				addFile(path, "Legacy skill/rule bundle quarantined")
			}
			return nil
		})
	}
	return out
}

func CountWords(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	// Count whitespace-delimited words + CJK character density (approx 2.2 CJK chars per English word equivalent)
	fields := strings.Fields(s)
	wordCount := 0
	for _, f := range fields {
		cjkRunes := 0
		asciiChars := 0
		for _, r := range f {
			if r >= 0x3000 && r <= 0x9fff {
				cjkRunes++
			} else {
				asciiChars++
			}
		}
		if cjkRunes > 0 {
			extra := (cjkRunes + 1) / 2
			if asciiChars > 0 {
				extra++
			}
			wordCount += extra
		} else {
			wordCount++
		}
	}
	return wordCount
}

func findGitRoot(start string) string {
	cur := filepath.Clean(start)
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

func dirChain(root, target string) []string {
	root = filepath.Clean(root)
	target = filepath.Clean(target)
	if root == target {
		return []string{root}
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || strings.HasPrefix(rel, "..") {
		return []string{target}
	}
	parts := strings.Split(rel, string(filepath.Separator))
	out := []string{root}
	cur := root
	for _, p := range parts {
		if p == "" || p == "." {
			continue
		}
		cur = filepath.Join(cur, p)
		out = append(out, cur)
	}
	return out
}
