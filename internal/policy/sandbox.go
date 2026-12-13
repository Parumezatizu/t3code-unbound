package policy

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

var (
	secretEnvNameRE = regexp.MustCompile(`(?i)(SECRET|TOKEN|API_KEY|PRIVATE_KEY|PASSWORD|CREDENTIAL|OAUTH|AUTH_KEY)`)
	bwrapOnce       sync.Once
	bwrapPath       string
	bwrapAvailable  bool
)

// ProbeBwrap checks once at startup whether bubblewrap (`bwrap`) is installed
// and permitted by kernel/AppArmor user-namespace policy on this host.
func ProbeBwrap() (bool, string) {
	bwrapOnce.Do(func() {
		p, err := exec.LookPath("bwrap")
		if err != nil {
			bwrapAvailable = false
			return
		}
		cmd := exec.Command(p, "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "/bin/true")
		if err := cmd.Run(); err == nil {
			bwrapPath = p
			bwrapAvailable = true
		}
	})
	return bwrapAvailable, bwrapPath
}

// ScrubbedEnv returns a clean child process environment with ambient API keys/tokens stripped
// and session paths explicitly exported.
func ScrubbedEnv(sessionDir, sessionTmpDir string) []string {
	var clean []string
	for _, kv := range os.Environ() {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		k := kv[:eq]
		if secretEnvNameRE.MatchString(k) {
			continue
		}
		if k == "LD_PRELOAD" || k == "BASH_ENV" || k == "PROMPT_COMMAND" {
			continue
		}
		clean = append(clean, kv)
	}
	if sessionDir != "" {
		clean = append(clean, "UNBOUND_SESSION="+sessionDir, "FREEHAND_SESSION="+sessionDir)
	}
	if sessionTmpDir != "" {
		clean = append(clean, "TMPDIR="+sessionTmpDir)
	}
	clean = append(clean, "GIT_TERMINAL_PROMPT=0")
	return clean
}

// BuildBashInvocation constructs either a bubblewrap-jailed `bash -lc` command (for zero-prompt ALLOW runs)
// or a direct `bash -lc` command (for user-approved ASK boundary runs or hosts without bwrap).
func BuildBashInvocation(command, workdir, worktreeRoot, sessionDir, sessionTmpDir string, useBwrap bool) (bin string, args []string, sandboxed bool) {
	bashBin := "/bin/bash"
	if p, err := exec.LookPath("bash"); err == nil {
		bashBin = p
	}

	if !useBwrap {
		return bashBin, []string{"-lc", command}, false
	}
	ok, bw := ProbeBwrap()
	if !ok {
		return bashBin, []string{"-lc", command}, false
	}

	bArgs := []string{
		"--die-with-parent",
		"--ro-bind", "/", "/",
		"--dev", "/dev",
		"--proc", "/proc",
		"--tmpfs", "/tmp",
	}

	// 1. Bind-mount writable workspace, session directory, and session tmp directory FIRST
	seenBind := map[string]bool{}
	for _, rw := range []string{worktreeRoot, sessionDir, sessionTmpDir} {
		if rw == "" {
			continue
		}
		clean := canonicalPath(rw)
		if clean == "" || seenBind[clean] {
			continue
		}
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			bArgs = append(bArgs, "--bind", clean, clean)
			seenBind[clean] = true
		}
	}

	// 2. Mask credential vaults AFTER writable binds so opening $HOME or an ancestor never unmasks secrets
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, dirMask := range []string{
			filepath.Join(home, ".ssh"),
			filepath.Join(home, ".codex"),
			filepath.Join(home, ".dsh"),
			filepath.Join(home, ".gnupg"),
			filepath.Join(home, ".aws"),
			filepath.Join(home, ".local", "share", "opencode"),
			filepath.Join(home, ".t3", "userdata", "secrets"),
			filepath.Join(home, ".t3", "userdata", "providers"),
		} {
			if info, err := os.Stat(dirMask); err == nil && info.IsDir() {
				bArgs = append(bArgs, "--tmpfs", dirMask)
			}
		}
		for _, fileMask := range []string{
			filepath.Join(home, ".unbound", "auth.json"),
		} {
			if info, err := os.Stat(fileMask); err == nil && !info.IsDir() {
				bArgs = append(bArgs, "--ro-bind", "/dev/null", fileMask)
			}
		}
	}

	if workdir != "" {
		cleanWd := canonicalPath(workdir)
		if _, err := os.Stat(cleanWd); err == nil {
			bArgs = append(bArgs, "--chdir", cleanWd)
		}
	}

	bArgs = append(bArgs, bashBin, "-lc", command)
	return bw, bArgs, true
}
