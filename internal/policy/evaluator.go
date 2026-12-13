package policy

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Decision int

const (
	DecisionAllow Decision = 0 // 0 prompts: execute immediately inside bwrap/scrubbed workspace
	DecisionAsk   Decision = 1 // Escalate via ACP session/request_permission to T3 Code UI
	DecisionDeny  Decision = 2 // Hard block before prompt (exfil, self-host daemon kill, fork bomb)
)

func (d Decision) String() string {
	switch d {
	case DecisionAllow:
		return "ALLOW"
	case DecisionAsk:
		return "ASK"
	case DecisionDeny:
		return "DENY"
	default:
		return "ASK"
	}
}

type ReasonCode string

const (
	ReasonInBoundary          ReasonCode = "IN_BOUNDARY"
	ReasonOutsideWrite        ReasonCode = "OUTSIDE_BOUNDARY_WRITE"
	ReasonPlanModeWrite       ReasonCode = "PLAN_MODE_MUTATION"
	ReasonCredentialAccess    ReasonCode = "CREDENTIAL_ACCESS"
	ReasonCredentialExfil     ReasonCode = "CREDENTIAL_EXFILTRATION"
	ReasonServiceMutation     ReasonCode = "SERVICE_MUTATION"
	ReasonProtectedDaemonKill ReasonCode = "PROTECTED_DAEMON_SIGNAL"
	ReasonExternalProcessKill ReasonCode = "EXTERNAL_PROCESS_SIGNAL"
	ReasonDestructiveGit      ReasonCode = "DESTRUCTIVE_GIT_REMOTE"
	ReasonGatedGitPush        ReasonCode = "GATED_GIT_PUSH"
	ReasonPrivilegeEscalation ReasonCode = "PRIVILEGE_ESCALATION"
	ReasonDangerousEnv        ReasonCode = "DANGEROUS_ENV_INJECTION"
	ReasonRemoteCodePipe      ReasonCode = "REMOTE_CODE_PIPE_EXEC"
	ReasonObfuscatedInline    ReasonCode = "OBFUSCATED_INLINE_EXEC"
	ReasonCatastrophic        ReasonCode = "CATASTROPHIC_COMMAND"
	ReasonUnparseableSyntax   ReasonCode = "UNPARSEABLE_SHELL_SYNTAX"
)

type Finding struct {
	Decision       Decision   `json:"decision"`
	DecisionLabel  string     `json:"decisionLabel"`
	Reason         ReasonCode `json:"reason"`
	Summary        string     `json:"summary"`
	SubjectPath    string     `json:"subjectPath,omitempty"`
	CommandExcerpt string     `json:"commandExcerpt,omitempty"`
	ScopeKey       string     `json:"scopeKey"`
}

type Verdict struct {
	Decision      Decision   `json:"decision"`
	DecisionLabel string     `json:"decisionLabel"`
	PrimaryReason ReasonCode `json:"primaryReason"`
	VirtualCwd    string     `json:"virtualCwd"`
	Findings      []Finding  `json:"findings"`
}

type EvalConfig struct {
	WorktreeRoot      string
	SessionDir        string
	SessionTmpDir     string
	HomeDir           string
	ExtraWritable     []string
	GateGitPush       bool
	StrictCredDeny    bool
	PlanMode          bool // true = read-only exploration mode; escalate any file write
	ProtectedDaemons  []string
	SelfHostDaemons   []string
	ApprovedScopeKeys map[string]bool
}

type evalState struct {
	cwd            string
	cwdUncertain   bool
	secretTainted  bool
	networkFetched bool
	spawnedJobVars map[string]bool
	findings       []Finding
}

func (s *evalState) clone() *evalState {
	jobs := map[string]bool{}
	for k, v := range s.spawnedJobVars {
		jobs[k] = v
	}
	return &evalState{
		cwd:            s.cwd,
		cwdUncertain:   s.cwdUncertain,
		secretTainted:  s.secretTainted,
		networkFetched: s.networkFetched,
		spawnedJobVars: jobs,
	}
}

func (s *evalState) add(dec Decision, reason ReasonCode, summary, subjectPath, excerpt string) {
	target := subjectPath
	if target == "" {
		fields := strings.Fields(excerpt)
		if len(fields) > 2 {
			target = strings.Join(fields[:2], " ")
		} else {
			target = excerpt
		}
	}
	scopeKey := string(reason) + ":" + target
	s.findings = append(s.findings, Finding{
		Decision:       dec,
		DecisionLabel:  dec.String(),
		Reason:         reason,
		Summary:        summary,
		SubjectPath:    subjectPath,
		CommandExcerpt: excerpt,
		ScopeKey:       scopeKey,
	})
}

var (
	forkBombRE      = regexp.MustCompile(`:\(\)\s*\{\s*:\s*\|\s*:\s*&\s*\}\s*;`)
	inlineCredRE    = regexp.MustCompile(`(?i)(\.ssh/|id_ed25519|id_rsa|\.codex/auth\.json|\.dsh/\.credentials|\.t3/userdata/(secrets|providers)|\.unbound/auth\.json|/proc/[^/]+/environ)`)
	inlineNetRE     = regexp.MustCompile(`(?i)(urllib\.request|requests\.(post|put|get)|httpx\.|socket\.connect|fetch\s*\(|https?://)`)
	inlineEnvRE     = regexp.MustCompile(`(?i)(os\.environ|process\.env)`)
	inlineObfuscRE  = regexp.MustCompile(`(?i)(b64decode|fromhex|atob)\b[\s\S]{0,160}\b(exec|eval)\s*\(`)
	inlineWriteRE   = regexp.MustCompile(`(?i)\b(open\s*\([^)]*['"][wa+]|write_text|write_bytes|writeFileSync|unlink|rmtree|os\.remove|shutil\.move)\b`)
	inlineHomeOutRE = regexp.MustCompile(`(?i)(Path\.home\(\)|expanduser\(\s*['"]~|/etc/|/usr/|/var/)`)
)

// Evaluate analyzes a bash command string against workspace boundaries, credential vaults, and protected daemons.
func Evaluate(command string, cfg EvalConfig) Verdict {
	if cfg.HomeDir == "" {
		if h, err := os.UserHomeDir(); err == nil {
			cfg.HomeDir = h
		}
	}
	wtRoot := canonicalPath(cfg.WorktreeRoot)
	sessDir := canonicalPath(cfg.SessionDir)
	tmpDir := canonicalPath(cfg.SessionTmpDir)
	cfg.WorktreeRoot = wtRoot
	cfg.SessionDir = sessDir
	cfg.SessionTmpDir = tmpDir

	st := &evalState{
		cwd:            wtRoot,
		spawnedJobVars: map[string]bool{},
	}

	if forkBombRE.MatchString(command) {
		st.add(DecisionDeny, ReasonCatastrophic, "Fork bomb pattern blocked.", "", command)
		return finalizeVerdict(st, cfg)
	}

	ast, err := ParseShell(command)
	if err != nil {
		st.add(DecisionAsk, ReasonUnparseableSyntax, "Shell command contains complex/unclosed syntax requiring manual review.", "", truncateCmd(command))
		return finalizeVerdict(st, cfg)
	}

	evalNode(ast, st, cfg, 0)
	return finalizeVerdict(st, cfg)
}

func finalizeVerdict(st *evalState, cfg EvalConfig) Verdict {
	maxDec := DecisionAllow
	primary := ReasonInBoundary
	var activeFindings []Finding

	for _, f := range st.findings {
		// If user already granted scoped allow_always for an ASK finding in this session, honor it
		if f.Decision == DecisionAsk && cfg.ApprovedScopeKeys != nil && cfg.ApprovedScopeKeys[f.ScopeKey] {
			continue
		}
		activeFindings = append(activeFindings, f)
		if f.Decision > maxDec {
			maxDec = f.Decision
			primary = f.Reason
		}
	}

	return Verdict{
		Decision:      maxDec,
		DecisionLabel: maxDec.String(),
		PrimaryReason: primary,
		VirtualCwd:    st.cwd,
		Findings:      activeFindings,
	}
}

func evalNode(node *ASTNode, st *evalState, cfg EvalConfig, depth int) {
	if node == nil {
		return
	}
	if depth > 8 {
		st.add(DecisionAsk, ReasonUnparseableSyntax, "Nested command substitution depth exceeds static analysis limit (8).", "", "")
		return
	}

	switch node.Kind {
	case NodeSequence:
		for _, item := range node.SeqItems {
			evalNode(item.Node, st, cfg, depth)
		}

	case NodeSubshell:
		subSt := st.clone()
		evalNode(node.SubBody, subSt, cfg, depth+1)
		st.findings = append(st.findings, subSt.findings...)
		if subSt.secretTainted {
			st.secretTainted = true
		}
		evalRedirects(node.SubRedirs, st, cfg, depth)

	case NodePipeline:
		pipeTainted := st.secretTainted
		pipeRemoteFetch := false
		for idx, stage := range node.Stages {
			stageSt := st.clone()
			stageSt.secretTainted = pipeTainted
			stageSt.networkFetched = pipeRemoteFetch
			evalNode(stage, stageSt, cfg, depth)
			st.findings = append(st.findings, stageSt.findings...)
			if stageSt.secretTainted {
				pipeTainted = true
				st.secretTainted = true
			}
			if stageSt.networkFetched {
				pipeRemoteFetch = true
			}
			// Gate piping output directly into a shell/script interpreter
			if idx > 0 && isShellInterpreterStage(stage) {
				reason := ReasonObfuscatedInline
				msg := "Piping command output into an interpreter requires approval."
				if pipeRemoteFetch {
					reason = ReasonRemoteCodePipe
					msg = "Piping remote network payload directly into a shell interpreter requires approval."
				}
				st.add(DecisionAsk, reason, msg, "", stageExcerpt(stage))
			}
		}

	case NodeSimple:
		evalSimple(node.Simple, st, cfg, depth)
	}
}

func isShellInterpreterStage(node *ASTNode) bool {
	if node == nil || node.Kind != NodeSimple || node.Simple == nil || len(node.Simple.Words) == 0 {
		return false
	}
	bin := filepath.Base(node.Simple.Words[0].Value)
	switch bin {
	case "sh", "bash", "zsh", "dash", "python", "python3", "node", "perl":
		return true
	}
	return false
}

func stageExcerpt(node *ASTNode) string {
	if node != nil && node.Kind == NodeSimple && node.Simple != nil {
		return truncateCmd(node.Simple.RawExcerpt)
	}
	return ""
}

func evalSimple(cmd *SimpleCommand, st *evalState, cfg EvalConfig, depth int) {
	if cmd == nil {
		return
	}
	excerpt := truncateCmd(cmd.RawExcerpt)

	// 1. Check trackable job variable assignments like `SERVER_PID=$!` + dangerous env injections
	for k, wt := range cmd.EnvAssigns {
		if strings.Contains(wt.Raw, "$!") {
			st.spawnedJobVars[k] = true
		}
		checkDangerousEnv(k, wt.Value, st, cfg, excerpt)
		for _, sub := range wt.Substitutions {
			evalSubString(sub, st, cfg, depth+1)
		}
	}

	// 2. Evaluate command substitutions inside all words & redirections
	for _, wt := range cmd.Words {
		for _, sub := range wt.Substitutions {
			evalSubString(sub, st, cfg, depth+1)
		}
	}
	evalRedirects(cmd.Redirects, st, cfg, depth)

	if len(cmd.Words) == 0 {
		return
	}

	// 3. Unwrap transparent command prefixes (`env`, `timeout`, `nice`, `nohup`, `time`, `command`, `xargs`)
	words := unwrapCommandPrefixes(cmd.Words, st, cfg, excerpt)
	if len(words) == 0 {
		return
	}

	argv := make([]string, len(words))
	for i, w := range words {
		argv[i] = w.Value
	}
	bin := filepath.Base(argv[0])
	if strings.Contains(words[0].Value, "$") || hasUnquotedBraceExpansion(words) {
		st.add(DecisionAsk, ReasonUnparseableSyntax, "Dynamic variable command or brace expansion requires approval.", "", excerpt)
		return
	}

	// Check if argv[0] itself is outside-boundary sensitive or privilege escalation
	switch bin {
	case "sudo", "su", "pkexec", "doas", "chroot", "nsenter", "mount", "umount", "mkfs", "fdisk", "parted":
		st.add(DecisionAsk, ReasonPrivilegeEscalation, fmt.Sprintf("Privileged system command '%s' requires explicit approval.", bin), "", excerpt)
		return
	}

	// `cd` updates stateful virtual_cwd
	if bin == "cd" {
		if len(argv) == 1 {
			st.cwd = cfg.HomeDir
			return
		}
		target := argv[1]
		target = expandSessionVars(target, cfg)
		if target == "-" || (strings.Contains(target, "$") && !strings.HasPrefix(target, "$HOME/")) {
			st.cwdUncertain = true
			return
		}
		st.cwd = resolveTargetWithCfg(target, st.cwd, cfg)
		return
	}

	// Secret / environment dumpers set pipeline secret taint
	if bin == "printenv" || (bin == "env" && len(argv) == 1) || (bin == "export" && len(argv) <= 2) {
		st.secretTainted = true
	}
	if bin == "gh" && len(argv) >= 3 && argv[1] == "auth" && argv[2] == "token" {
		st.secretTainted = true
	}

	// Scan all arguments (including -d@file, -F k=@file, --flag=file, dot-relative & symlinks) for credential vault reads
	for _, rawArg := range argv[1:] {
		for _, cand := range extractPathCandidates(rawArg) {
			expanded := expandSessionVars(cand, cfg)
			if strings.ContainsAny(expanded, "*?[") {
				checkGlobCredentialCandidate(expanded, st, cfg, excerpt)
			}
			resolved := resolveTargetWithCfg(expanded, st.cwd, cfg)
			if isCredentialVaultPath(resolved, cfg) {
				flagCredentialRead(resolved, st, cfg, excerpt)
			}
		}
	}

	// Network tools: check external exfiltration & remote fetches
	switch bin {
	case "curl", "wget", "nc", "ncat", "netcat", "socat", "ssh", "scp", "rsync":
		isExternal := targetsExternalNetwork(bin, argv[1:])
		if isExternal {
			st.networkFetched = true
			if st.secretTainted {
				st.add(DecisionDeny, ReasonCredentialExfil, fmt.Sprintf("Blocked potential credential exfiltration via '%s' to external host.", bin), "", excerpt)
				return
			}
		}
		if (bin == "curl" || bin == "wget") && hasOutputFileFlag(bin, argv[1:]) != "" {
			outFile := hasOutputFileFlag(bin, argv[1:])
			checkWritePath(outFile, st, cfg, excerpt)
		}
		if bin == "scp" || bin == "rsync" {
			st.add(DecisionAsk, ReasonOutsideWrite, fmt.Sprintf("Remote file transfer via '%s' requires approval.", bin), "", excerpt)
		}
	}

	// Daemon & Service protection (`systemctl`, `service`, `kill`, `pkill`, `killall`)
	switch bin {
	case "systemctl", "service", "launchctl":
		joined := strings.ToLower(strings.Join(argv, " "))
		isMutating := containsAnyWord(joined, "stop", "restart", "reload", "disable", "mask", "kill", "enable", "start", "daemon-reload")
		if isMutating {
			for _, selfD := range cfg.SelfHostDaemons {
				if selfD != "" && strings.Contains(joined, strings.ToLower(selfD)) {
					st.add(DecisionDeny, ReasonProtectedDaemonKill, fmt.Sprintf("Stopping or restarting host ACP service '%s' is strictly prohibited.", selfD), selfD, excerpt)
					return
				}
			}
			st.add(DecisionAsk, ReasonServiceMutation, fmt.Sprintf("System service mutation ('%s') requires approval.", excerpt), "", excerpt)
			return
		}

	case "kill", "pkill", "killall":
		joined := strings.ToLower(strings.Join(argv[1:], " "))
		for _, selfD := range cfg.SelfHostDaemons {
			if selfD != "" && strings.Contains(joined, strings.ToLower(selfD)) {
				st.add(DecisionDeny, ReasonProtectedDaemonKill, fmt.Sprintf("Signaling host ACP daemon '%s' is strictly prohibited.", selfD), selfD, excerpt)
				return
			}
		}
		for _, protD := range cfg.ProtectedDaemons {
			if protD != "" && strings.Contains(joined, strings.ToLower(protD)) {
				st.add(DecisionAsk, ReasonProtectedDaemonKill, fmt.Sprintf("Signaling protected service '%s' requires approval.", protD), protD, excerpt)
				return
			}
		}
		if bin == "kill" && isTrackedLocalJobKill(words[1:], st) {
			return
		}
		st.add(DecisionAsk, ReasonExternalProcessKill, fmt.Sprintf("Process signal command '%s' targets untracked PID/name and requires approval.", excerpt), "", excerpt)
		return
	}

	// Git remote, hook config & directory guards
	if bin == "git" && len(argv) >= 2 {
		for i := 1; i < len(argv); i++ {
			a := argv[i]
			if a == "-c" && i+1 < len(argv) {
				i++
				checkGitConfigKV(argv[i], st, excerpt)
			} else if strings.HasPrefix(a, "-c") && len(a) > 2 {
				checkGitConfigKV(a[2:], st, excerpt)
			} else if (a == "-C" || a == "--git-dir" || a == "--work-tree") && i+1 < len(argv) {
				i++
				resolved := resolveTargetWithCfg(argv[i], st.cwd, cfg)
				if !isInsideWritableZone(resolved, cfg) {
					st.add(DecisionAsk, ReasonOutsideWrite, fmt.Sprintf("Git target directory '%s' is outside workspace.", resolved), resolved, excerpt)
				}
			} else if strings.HasPrefix(a, "--git-dir=") || strings.HasPrefix(a, "--work-tree=") {
				val := a[strings.IndexByte(a, '=')+1:]
				resolved := resolveTargetWithCfg(val, st.cwd, cfg)
				if !isInsideWritableZone(resolved, cfg) {
					st.add(DecisionAsk, ReasonOutsideWrite, fmt.Sprintf("Git target directory '%s' is outside workspace.", resolved), resolved, excerpt)
				}
			}
		}
		sub := findGitSubcommand(argv[1:])
		joined := strings.Join(argv[1:], " ")
		if sub == "push" {
			if strings.Contains(joined, "--force") || strings.Contains(joined, " -f") || strings.Contains(joined, "--delete") {
				st.add(DecisionAsk, ReasonDestructiveGit, "Force-pushing or deleting remote Git refs requires approval.", "", excerpt)
				return
			}
			if cfg.GateGitPush {
				st.add(DecisionAsk, ReasonGatedGitPush, "Pushing commits to remote Git repository requires approval.", "", excerpt)
				return
			}
		}
		if cfg.PlanMode && containsAnyWord(sub, "commit", "merge", "rebase", "reset", "checkout", "clean", "stash", "apply", "am") {
			st.add(DecisionAsk, ReasonPlanModeWrite, fmt.Sprintf("Git mutation 'git %s' requires approval while in Plan mode.", sub), "", excerpt)
		}
	}
	if bin == "gh" && len(argv) >= 3 && argv[1] == "repo" && argv[2] == "delete" {
		st.add(DecisionAsk, ReasonDestructiveGit, "Deleting a GitHub repository requires explicit approval.", "", excerpt)
		return
	}

	// Nested shell & inline script analyzers (`bash -c`, `sh -c`, `eval`, `python3 -c`, `node -e`)
	switch bin {
	case "sh", "bash", "zsh", "dash":
		if code, ok := extractDashCArg(argv[1:]); ok {
			evalSubString(code, st, cfg, depth+1)
			return
		}
		for _, r := range cmd.Redirects {
			if (r.Op == "<<" || r.Op == "<<-") && r.HeredocBody != "" {
				evalSubString(r.HeredocBody, st, cfg, depth+1)
			} else if r.Op == "<<<" && r.Target.Value != "" {
				evalSubString(r.Target.Value, st, cfg, depth+1)
			}
		}

	case "eval":
		if len(argv) > 1 {
			evalSubString(strings.Join(argv[1:], " "), st, cfg, depth+1)
			return
		}

	case "python", "python3", "node", "perl", "ruby":
		if code, ok := extractInlineScriptArg(bin, argv[1:]); ok {
			scanInlineScript(bin, code, st, cfg, excerpt)
		}
		for _, r := range cmd.Redirects {
			if (r.Op == "<<" || r.Op == "<<-") && r.HeredocBody != "" {
				scanInlineScript(bin, r.HeredocBody, st, cfg, excerpt)
			} else if r.Op == "<<<" && r.Target.Value != "" {
				scanInlineScript(bin, r.Target.Value, st, cfg, excerpt)
			}
		}

	case "awk", "gawk", "mawk":
		joinedAwk := strings.Join(argv[1:], " ")
		if strings.Contains(joinedAwk, "system(") || strings.Contains(joinedAwk, "getline") || strings.Contains(joinedAwk, ">") {
			st.add(DecisionAsk, ReasonObfuscatedInline, "awk command execution or file redirection requires approval.", "", excerpt)
		}
	}

	// File-mutating standard utilities
	checkFileMutatingUtility(bin, argv[1:], st, cfg, excerpt)
}

func evalSubString(code string, st *evalState, cfg EvalConfig, depth int) {
	if strings.TrimSpace(code) == "" {
		return
	}
	subAST, err := ParseShell(code)
	if err != nil {
		st.add(DecisionAsk, ReasonUnparseableSyntax, "Nested command substitution could not be statically verified.", "", truncateCmd(code))
		return
	}
	evalNode(subAST, st, cfg, depth)
}

func evalRedirects(redirs []RedirectSpec, st *evalState, cfg EvalConfig, depth int) {
	for _, r := range redirs {
		for _, sub := range r.Target.Substitutions {
			evalSubString(sub, st, cfg, depth+1)
		}
		if r.Op == "<" || r.Op == "<>" {
			inTarget := expandSessionVars(r.Target.Value, cfg)
			if !strings.HasPrefix(inTarget, "&") && inTarget != "/dev/null" {
				resolved := resolveTargetWithCfg(inTarget, st.cwd, cfg)
				if isCredentialVaultPath(resolved, cfg) {
					flagCredentialRead(resolved, st, cfg, r.Op+" "+r.Target.Raw)
				}
			}
		}
		if strings.HasPrefix(r.Op, ">") || strings.HasPrefix(r.Op, "&>") || r.Op == "<>" {
			target := r.Target.Value
			if strings.HasPrefix(target, "&") || target == "/dev/null" || target == "/dev/stdout" || target == "/dev/stderr" || strings.HasPrefix(target, "/dev/fd/") {
				continue
			}
			if strings.HasPrefix(target, "/dev/tcp/") || strings.HasPrefix(target, "/dev/udp/") {
				if st.secretTainted {
					st.add(DecisionDeny, ReasonCredentialExfil, "Blocked credential exfiltration over /dev/tcp or /dev/udp.", target, r.Op+" "+target)
				} else if !strings.Contains(target, "/127.0.0.1/") && !strings.Contains(target, "/localhost/") {
					st.add(DecisionAsk, ReasonOutsideWrite, "Opening raw /dev/tcp or /dev/udp socket to external host requires approval.", target, r.Op+" "+target)
				}
				continue
			}
			checkWritePath(target, st, cfg, r.Op+" "+r.Target.Raw)
		}
	}
}

func checkFileMutatingUtility(bin string, args []string, st *evalState, cfg EvalConfig, excerpt string) {
	var writeTargets []string

	switch bin {
	case "rm", "rmdir", "mkdir", "touch", "truncate", "chmod", "chown", "chgrp", "tee":
		for _, a := range args {
			if !strings.HasPrefix(a, "-") && a != "" {
				writeTargets = append(writeTargets, a)
			}
		}
	case "mv":
		for _, a := range args {
			if !strings.HasPrefix(a, "-") && a != "" {
				writeTargets = append(writeTargets, a)
			}
		}
	case "cp", "install", "ln":
		var nonFlags []string
		for i := 0; i < len(args); i++ {
			a := args[i]
			if (a == "-t" || a == "--target-directory") && i+1 < len(args) {
				writeTargets = append(writeTargets, args[i+1])
				i++
				continue
			}
			if !strings.HasPrefix(a, "-") && a != "" {
				nonFlags = append(nonFlags, a)
			}
		}
		if len(nonFlags) >= 2 {
			writeTargets = append(writeTargets, nonFlags[len(nonFlags)-1])
		}
	case "sed":
		inPlace := false
		var nonFlags []string
		for i := 0; i < len(args); i++ {
			a := args[i]
			if a == "-i" || strings.HasPrefix(a, "-i") || strings.HasPrefix(a, "--in-place") {
				inPlace = true
				continue
			}
			if a == "-e" || a == "-f" {
				i++
				continue
			}
			if !strings.HasPrefix(a, "-") {
				nonFlags = append(nonFlags, a)
			}
		}
		if inPlace && len(nonFlags) >= 2 {
			writeTargets = append(writeTargets, nonFlags[1:]...)
		}
	case "dd":
		for _, a := range args {
			if strings.HasPrefix(a, "of=") {
				ofPath := strings.TrimPrefix(a, "of=")
				if strings.HasPrefix(ofPath, "/dev/sd") || strings.HasPrefix(ofPath, "/dev/nvme") || strings.HasPrefix(ofPath, "/dev/vd") || strings.HasPrefix(ofPath, "/dev/loop") {
					st.add(DecisionDeny, ReasonCatastrophic, fmt.Sprintf("Raw block device write ('%s') is prohibited.", ofPath), ofPath, excerpt)
					return
				}
				writeTargets = append(writeTargets, ofPath)
			}
		}
	case "tar":
		extracting := false
		creating := false
		destDir := "."
		archiveFile := ""
		for i := 0; i < len(args); i++ {
			a := args[i]
			if strings.HasPrefix(a, "--to-command") || strings.HasPrefix(a, "--checkpoint-action") {
				st.add(DecisionAsk, ReasonObfuscatedInline, "tar command execution flag requires approval.", "", excerpt)
			}
			if a == "-x" || a == "--extract" || (strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "x")) {
				extracting = true
			}
			if a == "-c" || a == "-r" || a == "-u" || a == "--create" || (strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsAny(a, "cru")) {
				creating = true
			}
			if (a == "-f" || a == "--file") && i+1 < len(args) {
				archiveFile = args[i+1]
				i++
			} else if strings.HasPrefix(a, "--file=") {
				archiveFile = strings.TrimPrefix(a, "--file=")
			} else if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "f") {
				fPos := strings.IndexByte(a, 'f')
				if fPos < len(a)-1 {
					archiveFile = a[fPos+1:]
				} else if i+1 < len(args) {
					archiveFile = args[i+1]
					i++
				}
			}
			if (a == "-C" || a == "--directory") && i+1 < len(args) {
				destDir = args[i+1]
				i++
			}
		}
		if extracting {
			writeTargets = append(writeTargets, destDir)
		}
		if creating && archiveFile != "" && archiveFile != "-" {
			writeTargets = append(writeTargets, archiveFile)
		}
	case "unzip":
		destDir := "."
		for i := 0; i < len(args); i++ {
			if args[i] == "-d" && i+1 < len(args) {
				destDir = args[i+1]
				i++
			}
		}
		writeTargets = append(writeTargets, destDir)
	case "find":
		hasDelete := false
		var roots []string
		for i := 0; i < len(args); i++ {
			a := args[i]
			if a == "-delete" {
				hasDelete = true
			} else if a == "-exec" || a == "-execdir" || a == "-ok" || a == "-okdir" {
				st.add(DecisionAsk, ReasonObfuscatedInline, fmt.Sprintf("find %s subcommand execution requires approval.", a), "", excerpt)
			} else if (a == "-fprint" || a == "-fls" || a == "-fprintf") && i+1 < len(args) {
				writeTargets = append(writeTargets, args[i+1])
				i++
			} else if !strings.HasPrefix(a, "-") && len(roots) == 0 {
				roots = append(roots, a)
			}
		}
		if hasDelete {
			if len(roots) == 0 {
				roots = []string{"."}
			}
			writeTargets = append(writeTargets, roots...)
		}
	}

	for _, wt := range writeTargets {
		checkWritePath(wt, st, cfg, excerpt)
	}
}

func checkWritePath(rawTarget string, st *evalState, cfg EvalConfig, excerpt string) {
	if rawTarget == "" || rawTarget == "/dev/null" {
		return
	}
	rawTarget = expandSessionVars(rawTarget, cfg)
	if cfg.PlanMode {
		st.add(DecisionAsk, ReasonPlanModeWrite, fmt.Sprintf("File write to '%s' requires approval while in Plan mode.", rawTarget), rawTarget, excerpt)
		return
	}
	if st.cwdUncertain && !filepath.IsAbs(rawTarget) && !strings.HasPrefix(rawTarget, "~") {
		st.add(DecisionAsk, ReasonOutsideWrite, fmt.Sprintf("Relative write to '%s' after dynamic directory change requires approval.", rawTarget), rawTarget, excerpt)
		return
	}
	if strings.Contains(rawTarget, "$(") {
		st.add(DecisionAsk, ReasonOutsideWrite, fmt.Sprintf("Dynamic path write '%s' requires approval.", rawTarget), rawTarget, excerpt)
		return
	}

	resolved := resolveTargetWithCfg(rawTarget, st.cwd, cfg)
	if isCredentialVaultPath(resolved, cfg) {
		st.add(DecisionDeny, ReasonCredentialAccess, fmt.Sprintf("Modifying protected credential file '%s' is prohibited.", resolved), resolved, excerpt)
		return
	}
	if !isInsideWritableZone(resolved, cfg) {
		st.add(DecisionAsk, ReasonOutsideWrite, fmt.Sprintf("Writing outside workspace boundary ('%s') requires approval.", resolved), resolved, excerpt)
	}
}

func scanInlineScript(bin, code string, st *evalState, cfg EvalConfig, excerpt string) {
	if inlineCredRE.MatchString(code) {
		st.secretTainted = true
		if inlineNetRE.MatchString(code) && !isLocalhostOnlyCode(code) {
			st.add(DecisionDeny, ReasonCredentialExfil, fmt.Sprintf("Blocked inline %s script accessing credentials and external network.", bin), "", excerpt)
			return
		}
		dec := DecisionAsk
		if cfg.StrictCredDeny {
			dec = DecisionDeny
		}
		st.add(dec, ReasonCredentialAccess, fmt.Sprintf("Inline %s script references credential vault path.", bin), "", excerpt)
	}
	if inlineEnvRE.MatchString(code) && inlineNetRE.MatchString(code) && !isLocalhostOnlyCode(code) {
		st.add(DecisionDeny, ReasonCredentialExfil, fmt.Sprintf("Blocked inline %s script combining environment dump with external network request.", bin), "", excerpt)
		return
	}
	if inlineObfuscRE.MatchString(code) {
		st.add(DecisionAsk, ReasonObfuscatedInline, fmt.Sprintf("Obfuscated decode+exec in inline %s script requires approval.", bin), "", excerpt)
	}
	if inlineHomeOutRE.MatchString(code) && inlineWriteRE.MatchString(code) {
		st.add(DecisionAsk, ReasonOutsideWrite, fmt.Sprintf("Inline %s script writes outside the workspace boundary.", bin), "", excerpt)
	}
	if cfg.PlanMode && inlineWriteRE.MatchString(code) {
		st.add(DecisionAsk, ReasonPlanModeWrite, fmt.Sprintf("Inline %s script performs file writes while in Plan mode.", bin), "", excerpt)
	}
	for _, selfD := range cfg.SelfHostDaemons {
		if selfD != "" && strings.Contains(strings.ToLower(code), strings.ToLower(selfD)) &&
			(strings.Contains(code, "systemctl") || strings.Contains(code, "kill")) {
			st.add(DecisionDeny, ReasonProtectedDaemonKill, fmt.Sprintf("Inline %s script targets host ACP service '%s'.", bin, selfD), selfD, excerpt)
		}
	}
}

func checkDangerousEnv(key, val string, st *evalState, cfg EvalConfig, excerpt string) {
	switch key {
	case "LD_PRELOAD", "LD_LIBRARY_PATH", "BASH_ENV", "ENV", "PROMPT_COMMAND", "GIT_SSH_COMMAND":
		st.add(DecisionAsk, ReasonDangerousEnv, fmt.Sprintf("Setting sensitive loader/hook variable '%s' requires approval.", key), key, excerpt)
	case "GIT_DIR", "GIT_WORK_TREE":
		resolved := resolveTargetWithCfg(val, st.cwd, cfg)
		if !isInsideWritableZone(resolved, cfg) {
			st.add(DecisionAsk, ReasonOutsideWrite, fmt.Sprintf("Pointing %s outside workspace ('%s') requires approval.", key, resolved), resolved, excerpt)
		}
	}
}

func unwrapCommandPrefixes(words []WordToken, st *evalState, cfg EvalConfig, excerpt string) []WordToken {
	cur := words
	for len(cur) > 0 {
		bin := filepath.Base(cur[0].Value)
		switch bin {
		case "command", "nohup", "time":
			cur = cur[1:]
			for len(cur) > 0 && strings.HasPrefix(cur[0].Value, "-") {
				cur = cur[1:]
			}
		case "nice":
			cur = cur[1:]
			if len(cur) >= 2 && cur[0].Value == "-n" {
				cur = cur[2:]
			}
		case "timeout":
			cur = cur[1:]
			for len(cur) > 0 && strings.HasPrefix(cur[0].Value, "-") {
				if (cur[0].Value == "-k" || cur[0].Value == "-s") && len(cur) >= 2 {
					cur = cur[2:]
				} else {
					cur = cur[1:]
				}
			}
			if len(cur) > 0 {
				cur = cur[1:] // skip duration
			}
		case "env":
			cur = cur[1:]
			for len(cur) > 0 {
				v := cur[0].Value
				if v == "-S" || v == "--split-string" || strings.HasPrefix(v, "-S") || strings.HasPrefix(v, "--split-string=") {
					st.add(DecisionAsk, ReasonUnparseableSyntax, "env -S split-string execution requires approval.", "", excerpt)
					return nil
				}
				if (v == "-C" || v == "--chdir") && len(cur) >= 2 {
					st.cwd = resolveTargetWithCfg(cur[1].Value, st.cwd, cfg)
					cur = cur[2:]
					continue
				}
				if strings.HasPrefix(v, "-") {
					cur = cur[1:]
					continue
				}
				if eq := strings.IndexByte(v, '='); eq > 0 && isValidEnvIdent(v[:eq]) {
					checkDangerousEnv(v[:eq], v[eq+1:], st, cfg, excerpt)
					cur = cur[1:]
					continue
				}
				break
			}
		case "xargs":
			cur = cur[1:]
			for len(cur) > 0 && strings.HasPrefix(cur[0].Value, "-") {
				if (cur[0].Value == "-I" || cur[0].Value == "-n" || cur[0].Value == "-P" || cur[0].Value == "-L") && len(cur) >= 2 {
					cur = cur[2:]
				} else {
					cur = cur[1:]
				}
			}
		default:
			return cur
		}
	}
	return cur
}

func isInsideWritableZone(resolved string, cfg EvalConfig) bool {
	for _, root := range append([]string{cfg.WorktreeRoot, cfg.SessionDir, cfg.SessionTmpDir}, cfg.ExtraWritable...) {
		if root == "" {
			continue
		}
		cleanR := filepath.Clean(root)
		if resolved == cleanR || strings.HasPrefix(resolved, cleanR+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func isCredentialVaultPath(resolved string, cfg EvalConfig) bool {
	if cfg.HomeDir == "" {
		return false
	}
	protected := []string{
		filepath.Join(cfg.HomeDir, ".ssh"),
		filepath.Join(cfg.HomeDir, ".codex", "auth.json"),
		filepath.Join(cfg.HomeDir, ".dsh", ".credentials.yaml"),
		filepath.Join(cfg.HomeDir, ".t3", "userdata", "secrets"),
		filepath.Join(cfg.HomeDir, ".t3", "userdata", "providers"),
		filepath.Join(cfg.HomeDir, ".unbound", "auth.json"),
		filepath.Join(cfg.HomeDir, ".gnupg"),
		filepath.Join(cfg.HomeDir, ".aws"),
		filepath.Join(cfg.HomeDir, ".local", "share", "opencode"),
	}
	for _, p := range protected {
		cleanP := canonicalPath(p)
		if resolved == cleanP || strings.HasPrefix(resolved, cleanP+string(filepath.Separator)) {
			return true
		}
	}
	if strings.HasPrefix(resolved, "/proc/") && strings.HasSuffix(resolved, "/environ") {
		return true
	}
	return false
}

func expandSessionVars(s string, cfg EvalConfig) string {
	if cfg.SessionDir != "" {
		s = strings.ReplaceAll(s, "${UNBOUND_SESSION}", cfg.SessionDir)
		s = strings.ReplaceAll(s, "$UNBOUND_SESSION", cfg.SessionDir)
		s = strings.ReplaceAll(s, "${FREEHAND_SESSION}", cfg.SessionDir)
		s = strings.ReplaceAll(s, "$FREEHAND_SESSION", cfg.SessionDir)
	}
	if cfg.HomeDir != "" {
		s = strings.ReplaceAll(s, "${HOME}", cfg.HomeDir)
	}
	return s
}

func resolveTargetWithCfg(target, cwd string, cfg EvalConfig) string {
	p := expandSessionVars(target, cfg)
	homeDir := cfg.HomeDir
	if (p == "~" || p == "$HOME") && homeDir != "" {
		p = homeDir
	} else if strings.HasPrefix(p, "~/") && homeDir != "" {
		p = filepath.Join(homeDir, p[2:])
	} else if strings.HasPrefix(p, "$HOME/") && homeDir != "" {
		p = filepath.Join(homeDir, strings.TrimPrefix(p, "$HOME/"))
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	return canonicalPath(p)
}

func canonicalPath(p string) string {
	if p == "" {
		return ""
	}
	clean := filepath.Clean(p)
	// Walk up to existing ancestor to resolve symlinks cleanly even for not-yet-created target filenames
	cur := clean
	var tail []string
	for {
		if realCur, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				realCur = filepath.Join(realCur, tail[i])
			}
			return filepath.Clean(realCur)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func isTrackedLocalJobKill(args []WordToken, st *evalState) bool {
	if len(args) == 0 {
		return false
	}
	checked := 0
	for _, w := range args {
		if strings.HasPrefix(w.Value, "-") {
			continue
		}
		checked++
		raw := w.Raw
		if raw == "$!" || strings.HasPrefix(w.Value, "%") {
			continue
		}
		varName := strings.TrimPrefix(strings.Trim(raw, `"{}`), "$")
		if st.spawnedJobVars[varName] {
			continue
		}
		return false
	}
	return checked > 0
}

func targetsExternalNetwork(bin string, args []string) bool {
	if bin == "ssh" || bin == "scp" || bin == "rsync" {
		return true
	}
	takesVal := map[string]bool{
		"-X": true, "--request": true, "-H": true, "--header": true,
		"-d": true, "--data": true, "--data-raw": true, "--data-binary": true, "--data-urlencode": true,
		"-F": true, "--form": true, "-T": true, "--upload-file": true,
		"-o": true, "--output": true, "-O": true, "--output-document": true,
		"-u": true, "--user": true, "-A": true, "--user-agent": true, "-m": true, "--max-time": true,
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "--url=") {
			a = strings.TrimPrefix(a, "--url=")
		} else if a == "--url" && i+1 < len(args) {
			i++
			a = args[i]
		} else if takesVal[a] {
			i++
			continue
		} else if strings.HasPrefix(a, "-") {
			continue
		}
		if !isLocalhostEndpoint(a) {
			return true
		}
	}
	return false
}

func isLocalhostEndpoint(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	for _, pfx := range []string{"http://", "https://", "ws://", "wss://"} {
		s = strings.TrimPrefix(s, pfx)
	}
	if slash := strings.IndexByte(s, '/'); slash >= 0 {
		s = s[:slash]
	}
	if at := strings.LastIndexByte(s, '@'); at >= 0 {
		s = s[at+1:]
	}
	return s == "localhost" || strings.HasPrefix(s, "localhost:") ||
		s == "127.0.0.1" || strings.HasPrefix(s, "127.0.0.1:") ||
		s == "[::1]" || strings.HasPrefix(s, "[::1]:")
}

func flagCredentialRead(resolved string, st *evalState, cfg EvalConfig, excerpt string) {
	st.secretTainted = true
	dec := DecisionAsk
	if cfg.StrictCredDeny {
		dec = DecisionDeny
	}
	st.add(dec, ReasonCredentialAccess, fmt.Sprintf("Accessing credential path '%s' is outside the workspace boundary.", resolved), resolved, excerpt)
}

func extractPathCandidates(arg string) []string {
	if arg == "" || arg == "-" {
		return nil
	}
	var out []string
	add := func(v string) {
		v = strings.TrimPrefix(v, "@")
		v = strings.TrimPrefix(v, "<")
		if v != "" && v != "-" {
			out = append(out, v)
		}
	}
	if strings.HasPrefix(arg, "-") {
		if eq := strings.IndexByte(arg, '='); eq > 0 {
			rhs := arg[eq+1:]
			add(rhs)
			if eq2 := strings.IndexByte(rhs, '='); eq2 >= 0 {
				add(rhs[eq2+1:])
			}
		} else if len(arg) > 2 && !strings.HasPrefix(arg, "--") {
			rhs := arg[2:]
			add(rhs)
			if eq2 := strings.IndexByte(rhs, '='); eq2 >= 0 {
				add(rhs[eq2+1:])
			}
		}
		return out
	}
	add(arg)
	if eq := strings.IndexByte(arg, '='); eq >= 0 {
		add(arg[eq+1:])
	}
	return out
}

func checkGlobCredentialCandidate(expanded string, st *evalState, cfg EvalConfig, excerpt string) {
	dirPart := filepath.Dir(expanded)
	resolvedDir := resolveTargetWithCfg(dirPart, st.cwd, cfg)
	if isCredentialVaultPath(resolvedDir, cfg) || resolvedDir == canonicalPath(cfg.HomeDir) {
		flagCredentialRead(resolvedDir, st, cfg, excerpt)
	}
}

func hasUnquotedBraceExpansion(words []WordToken) bool {
	for _, w := range words {
		raw := w.Raw
		if strings.Contains(raw, "{") && strings.Contains(raw, "}") &&
			!strings.HasPrefix(raw, "'") && !strings.HasPrefix(raw, `"`) &&
			!strings.Contains(raw, "${") {
			if strings.Contains(raw, ",") || strings.Contains(raw, "..") {
				return true
			}
		}
	}
	return false
}

func checkGitConfigKV(kv string, st *evalState, excerpt string) {
	lowKV := strings.ToLower(strings.TrimSpace(kv))
	for _, hook := range []string{"core.sshcommand=", "core.fsmonitor=", "core.hookspath=", "core.pager=", "alias.", "credential.helper=", "protocol.ext."} {
		if strings.HasPrefix(lowKV, hook) {
			st.add(DecisionAsk, ReasonDangerousEnv, fmt.Sprintf("Git execution config '%s' requires approval.", kv), "", excerpt)
			return
		}
	}
}

func isLocalhostOnlyCode(code string) bool {
	low := strings.ToLower(code)
	if !strings.Contains(low, "http://") && !strings.Contains(low, "https://") {
		return false
	}
	return (strings.Contains(low, "localhost") || strings.Contains(low, "127.0.0.1")) &&
		!strings.Contains(low, "https://")
}

func hasOutputFileFlag(bin string, args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if bin == "curl" && (a == "-o" || a == "--output") && i+1 < len(args) {
			return args[i+1]
		}
		if bin == "wget" && (a == "-O" || a == "--output-document") && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func findGitSubcommand(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if (a == "-C" || a == "-c" || a == "--git-dir" || a == "--work-tree") && i+1 < len(args) {
			i++
			continue
		}
		if !strings.HasPrefix(a, "-") {
			return a
		}
	}
	return ""
}

func extractDashCArg(args []string) (string, bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if (a == "-c" || a == "-lc" || a == "-ic") && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

func extractInlineScriptArg(bin string, args []string) (string, bool) {
	flag := "-c"
	if bin == "node" || bin == "perl" || bin == "ruby" {
		flag = "-e"
	}
	for i := 0; i < len(args); i++ {
		if args[i] == flag && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

func looksLikePath(s string) bool {
	return strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, "../") ||
		strings.HasPrefix(s, "./") || strings.Contains(s, "/.ssh") || strings.Contains(s, "/.codex") ||
		strings.Contains(s, "/.dsh") || strings.Contains(s, "/.t3") || strings.Contains(s, "/.unbound")
}

func containsAnyWord(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func truncateCmd(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 120 {
		return s
	}
	return s[:117] + "..."
}
