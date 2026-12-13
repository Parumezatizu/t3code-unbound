package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Parumezatizu/t3code-unbound/internal/acp"
	"github.com/Parumezatizu/t3code-unbound/internal/agentsmd"
	"github.com/Parumezatizu/t3code-unbound/internal/auth"
	"github.com/Parumezatizu/t3code-unbound/internal/config"
	"github.com/Parumezatizu/t3code-unbound/internal/harness"
	"github.com/Parumezatizu/t3code-unbound/internal/injector"
	"github.com/Parumezatizu/t3code-unbound/internal/policy"
	"github.com/Parumezatizu/t3code-unbound/internal/quota"
	"github.com/Parumezatizu/t3code-unbound/internal/server"
	"github.com/Parumezatizu/t3code-unbound/web"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(0)
	}

	sub := os.Args[1]
	args := os.Args[2:]

	switch sub {
	case "acp":
		runACP()
	case "serve":
		runServe(args)
	case "doctor":
		runDoctor(args)
	case "register-t3":
		runRegisterT3(args)
	case "unregister-t3":
		runUnregisterT3(args)
	case "agents":
		runAgentsCmd(args)
	case "run":
		runOnceCLI(args)
	case "version", "--version", "-v":
		fmt.Printf("unbound v%s\n", config.Version)
	case "help", "--help", "-h":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n\n", sub)
		printUsage()
		os.Exit(2)
	}
}

func buildEngine() (*harness.Engine, error) {
	cfgMgr, err := config.NewManager("")
	if err != nil {
		return nil, err
	}
	cfg := cfgMgr.Get()
	authRes := auth.NewResolver(cfgMgr.HomeDir(), cfgMgr)
	quotaRdr := quota.NewReader(cfg.QuotaEnabled, cfg.QuotaBridgeURL, cfg.QuotaSnapshotPath)
	return harness.NewEngine(cfgMgr, authRes, quotaRdr), nil
}

func runACP() {
	// Duplicate FD 1 for exclusive ACP NDJSON output and point os.Stdout to os.Stderr
	// so no stray library print can ever corrupt the JSON-RPC stream.
	acpOut := os.Stdout
	if dupFD, err := syscall.Dup(int(os.Stdout.Fd())); err == nil {
		acpOut = os.NewFile(uintptr(dupFD), "unbound-acp-stdout")
		os.Stdout = os.Stderr
	}

	eng, err := buildEngine()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[unbound] failed to initialize engine: %v\n", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	srv := acp.NewServer(eng, os.Stdin, acpOut, os.Stderr)
	if err := srv.Serve(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "[unbound] acp server exited with error: %v\n", err)
		os.Exit(1)
	}
}

func runServe(args []string) {
	fsSet := flag.NewFlagSet("serve", flag.ExitOnError)
	host := fsSet.String("host", config.DefaultBindHost, "bind host (default 127.0.0.1)")
	port := fsSet.Int("port", config.DefaultBindPort, "bind port (default 18795)")
	t3Home := fsSet.String("t3-home", config.DefaultT3HomeDir(), "T3 Code home directory")
	binPath := fsSet.String("binary-path", "", "path to unbound binary for T3 registration")
	_ = fsSet.Parse(args)

	eng, err := buildEngine()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize engine: %v\n", err)
		os.Exit(1)
	}
	addr := fmt.Sprintf("%s:%d", *host, *port)
	webSrv := server.New(eng, *t3Home, *binPath)
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           webSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
	}()

	fmt.Fprintf(os.Stderr, "Unbound Workbench listening on http://%s\n", addr)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}
}

func runDoctor(args []string) {
	fsSet := flag.NewFlagSet("doctor", flag.ExitOnError)
	asJSON := fsSet.Bool("json", false, "output JSON diagnostic summary")
	t3Home := fsSet.String("t3-home", config.DefaultT3HomeDir(), "T3 Code home directory")
	_ = fsSet.Parse(args)

	eng, err := buildEngine()
	if err != nil {
		fmt.Fprintf(os.Stderr, "engine error: %v\n", err)
		os.Exit(1)
	}
	models, providers := eng.AuthResolver().DiscoverCatalog(true)
	qSt := eng.QuotaReader().Fetch()
	bwOK, bwPath := policy.ProbeBwrap()
	t3Reg := injector.IsT3ProviderRegistered(*t3Home)

	if *asJSON {
		out, _ := json.MarshalIndent(map[string]interface{}{
			"version":        config.Version,
			"t3Registered":   t3Reg,
			"bwrapAvailable": bwOK,
			"bwrapPath":      bwPath,
			"quota":          qSt,
			"providers":      providers,
			"modelCount":     len(models),
		}, "", "  ")
		fmt.Println(string(out))
		return
	}

	fmt.Printf("Unbound v%s — Host Diagnostics\n", config.Version)
	fmt.Printf("  Home directory   : %s\n", eng.ConfigManager().HomeDir())
	fmt.Printf("  T3 ACP entry     : registered=%v (%s/userdata/settings.json)\n", t3Reg, *t3Home)
	fmt.Printf("  Bubblewrap       : available=%v (%s)\n", bwOK, bwPath)
	if qSt.Available {
		fmt.Printf("  Quota Plugin     : active (%s · %d provider pools)\n", qSt.Mode, len(qSt.Providers))
	} else {
		fmt.Printf("  Quota Plugin     : standalone mode (t3code-quota-plugin not detected; 0 errors)\n")
	}
	fmt.Println("\nDiscovered Providers:")
	for _, p := range providers {
		state := "not configured"
		if p.Configured {
			state = fmt.Sprintf("ready (%s · %d models)", p.Source, p.ModelCount)
		}
		fmt.Printf("  - %-28s : %s\n", p.DisplayName, state)
	}
}

func runRegisterT3(args []string) {
	fsSet := flag.NewFlagSet("register-t3", flag.ExitOnError)
	t3Home := fsSet.String("t3-home", config.DefaultT3HomeDir(), "T3 Code home directory")
	binPath := fsSet.String("binary", "", "explicit path to unbound binary")
	installClient := fsSet.Bool("install-client", true, "install t3-unbound.js companion into T3 Code client bundle")
	injectHTML := fsSet.String("inject-client-html", "", "explicit path to T3 Code client index.html")
	scriptSrc := fsSet.String("script-src", "/t3-unbound.js", "companion script URL")
	_ = fsSet.Parse(args)

	bp := strings.TrimSpace(*binPath)
	if bp == "" {
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "cannot determine executable path: %v\n", err)
			os.Exit(1)
		}
		bp = exe
	}

	eng, err := buildEngine()
	var wantEnabled = true
	if err == nil {
		wantEnabled = eng.ConfigManager().Get().PluginEnabled
	}
	res, err := injector.SetT3ProviderEnabled(*t3Home, bp, wantEnabled)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to register acpRegistry_unbound: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Registered Unbound in %s (enabled=%v, changed=%v, binary=%s)\n", res.SettingsPath, res.Enabled, res.Changed, res.BinaryPath)

	scriptBytes, _ := fs.ReadFile(web.Assets, "t3-unbound.js")

	if strings.TrimSpace(*injectHTML) != "" {
		clientDir := filepath.Dir(*injectHTML)
		if *scriptSrc == "/t3-unbound.js" && len(scriptBytes) > 0 {
			changed, err := injector.InstallClientAssets(clientDir, scriptBytes)
			if err != nil {
				fmt.Fprintf(os.Stderr, "warning: client install failed for %s: %v\n", clientDir, err)
			} else {
				fmt.Printf("Installed t3-unbound.js companion in %s (changed=%v)\n", clientDir, changed)
			}
		} else {
			changed, err := injector.InjectClientScript(*injectHTML, *scriptSrc)
			if err != nil {
				fmt.Fprintf(os.Stderr, "warning: client index.html injection skipped: %v\n", err)
			} else {
				fmt.Printf("Client companion tag synced in %s (changed=%v)\n", *injectHTML, changed)
			}
		}
		return
	}

	if *installClient && len(scriptBytes) > 0 {
		dirs := injector.DiscoverT3ClientDirs(*t3Home)
		for _, d := range dirs {
			changed, err := injector.InstallClientAssets(d, scriptBytes)
			if err != nil {
				fmt.Fprintf(os.Stderr, "warning: client companion skipped for %s: %v\n", d, err)
			} else {
				fmt.Printf("Synced T3 Code Settings companion (Plugins + Model Selector) in %s (changed=%v)\n", d, changed)
			}
		}
	}
}

func runUnregisterT3(args []string) {
	fsSet := flag.NewFlagSet("unregister-t3", flag.ExitOnError)
	t3Home := fsSet.String("t3-home", config.DefaultT3HomeDir(), "T3 Code home directory")
	clientHTML := fsSet.String("client-html", "", "optional explicit path to T3 Code client index.html")
	_ = fsSet.Parse(args)

	removed, err := injector.UnregisterT3Provider(*t3Home)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to unregister acpRegistry_unbound: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Removed acpRegistry_unbound from %s/userdata/settings.json (changed=%v)\n", *t3Home, removed)

	if strings.TrimSpace(*clientHTML) != "" {
		htmlRemoved, _ := injector.RemoveClientScript(*clientHTML)
		fmt.Printf("Removed companion tag from %s (changed=%v)\n", *clientHTML, htmlRemoved)
	}
	for _, d := range injector.DiscoverT3ClientDirs(*t3Home) {
		idxPath := filepath.Join(d, "index.html")
		if htmlRemoved, _ := injector.RemoveClientScript(idxPath); htmlRemoved {
			fmt.Printf("Removed companion tag from %s\n", idxPath)
		}
	}
}

func runAgentsCmd(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: unbound agents <lint|distill> [dir] [--write]")
		os.Exit(2)
	}
	action := args[0]
	rest := args[1:]

	switch action {
	case "lint":
		fsSet := flag.NewFlagSet("agents lint", flag.ExitOnError)
		asJSON := fsSet.Bool("json", false, "output JSON")
		_ = fsSet.Parse(rest)
		dir := "."
		if fsSet.NArg() > 0 {
			dir = fsSet.Arg(0)
		}
		absDir, _ := filepath.Abs(dir)
		p := filepath.Join(absDir, "AGENTS.md")
		raw, err := os.ReadFile(p)
		if err != nil {
			fmt.Fprintf(os.Stderr, "cannot read %s: %v\n", p, err)
			os.Exit(1)
		}
		rep := agentsmd.Lint(string(raw), absDir)
		if *asJSON {
			b, _ := json.MarshalIndent(rep, "", "  ")
			fmt.Println(string(b))
		} else {
			fmt.Printf("AGENTS.md Lint (%s)\n  Words: %d / %d · SkillLens Utility Score: %d/100 · Valid: %v\n",
				p, rep.WordCount, rep.RecommendedBudget, rep.UtilityScore, rep.Valid)
			for _, v := range rep.Violations {
				fmt.Printf("  [%s %s L%d] %s\n", v.Severity, v.RuleID, v.Line, v.Message)
			}
		}
		if !rep.Valid {
			os.Exit(1)
		}

	case "distill":
		fsSet := flag.NewFlagSet("agents distill", flag.ExitOnError)
		writeOut := fsSet.Bool("write", false, "write distilled AGENTS.md to target directory")
		_ = fsSet.Parse(rest)
		dir := "."
		if fsSet.NArg() > 0 {
			dir = fsSet.Arg(0)
		}
		absDir, _ := filepath.Abs(dir)
		out, err := agentsmd.DistillRepository(absDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "distill failed: %v\n", err)
			os.Exit(1)
		}
		if *writeOut {
			dst := filepath.Join(absDir, "AGENTS.md")
			if err := os.WriteFile(dst, []byte(out.Markdown), 0o644); err != nil {
				fmt.Fprintf(os.Stderr, "write failed: %v\n", err)
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "Wrote %s (%d words, Utility Score %d/100)\n", dst, out.DistilledWords, out.LintReport.UtilityScore)
		}
		fmt.Print(out.Markdown)

	default:
		fmt.Fprintf(os.Stderr, "unknown agents subcommand %q\n", action)
		os.Exit(2)
	}
}

func runOnceCLI(args []string) {
	fsSet := flag.NewFlagSet("run", flag.ExitOnError)
	model := fsSet.String("model", "", "model route id (e.g. openai-codex/gpt-6.3-astra)")
	effort := fsSet.String("effort", "", "reasoning effort (low|medium|high|xhigh|max)")
	cwd := fsSet.String("cwd", "", "workspace directory")
	_ = fsSet.Parse(args)

	prompt := strings.TrimSpace(strings.Join(fsSet.Args(), " "))
	if prompt == "" {
		fmt.Fprintln(os.Stderr, "usage: unbound run [--model provider/model] [--effort high] \"<prompt>\"")
		os.Exit(2)
	}

	eng, err := buildEngine()
	if err != nil {
		fmt.Fprintf(os.Stderr, "engine error: %v\n", err)
		os.Exit(1)
	}
	sess, err := eng.CreateSession(*cwd, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "session error: %v\n", err)
		os.Exit(1)
	}
	if *model != "" {
		if err := sess.SetModel(*model); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			os.Exit(1)
		}
	}
	if *effort != "" {
		_ = sess.SetEffort(*effort)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	_, err = sess.RunTurn(ctx, harness.UserInput{Text: prompt}, false, harness.TurnCallbacks{
		OnMessageChunk: func(text string) {
			fmt.Print(text)
		},
		OnToolCallStart: func(_, title, _, _ string, _ bool) {
			fmt.Fprintf(os.Stderr, "\n[bash] %s\n", title)
		},
	})
	fmt.Println()
	if err != nil {
		fmt.Fprintf(os.Stderr, "turn error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Printf(`Unbound v%s — Frontier-Only Minimal ACP Harness for T3 Code

Usage:
  unbound acp                          Start ACP v1 NDJSON-RPC stdio agent (invoked by T3 Code)
  unbound serve [--port 18795]         Start local Web Workbench & diagnostics API
  unbound doctor [--json]              Inspect discovered credentials, bwrap sandbox, and quota plugin state
  unbound register-t3                  Idempotently register Unbound & Settings UI in T3 Code
  unbound unregister-t3                Cleanly remove Unbound from T3 Code
  unbound agents lint [dir]            Validate AGENTS.md against FreeHand A1-A5 & SkillLens rules
  unbound agents distill [dir]         Distill legacy CLAUDE.md / SKILL.md into <=250-word AGENTS.md
  unbound run [flags] "<prompt>"       Execute a one-shot minimal-harness turn from the terminal
`, config.Version)
}
