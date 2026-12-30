# t3code-unbound (`Unbound`)

[日本語 README (README.ja.md)](./README.ja.md)

**Unbound** is a zero-dependency, single-binary **Frontier-Only Minimal ACP Harness** for [T3 Code](https://github.com/pingdotgg/t3code). Keep your exact T3 Code UI, Git worktree workflow, and existing host subscriptions—simply select **`Unbound`** in T3 Code's Model Picker to run frontier models without heavy procedural scaffolding.

## Motivation (Why Build Unbound for T3 Code?)

Mainstream coding-agent harnesses (`Codex CLI`, `Claude Code`, `Gemini CLI`, `OpenCode`) prepend up to ~15,000 tokens of preset instructions and rigid tool schemas (`Read`, `Edit`, `Grep`, fixed timeouts, and automatic threshold compaction) on every turn, plus sprawling repository `CLAUDE.md` / `SKILL.md` checklists. While those presets guide smaller models, they actively **constrain frontier models**, inflating token cost and forcing unnatural multi-call workarounds.

At the same time, switching away from [T3 Code](https://github.com/pingdotgg/t3code) to a separate standalone CLI or desktop app means giving up a unified multi-provider workspace, re-authenticating accounts, and losing companion T3 Code plugins.

**Unbound was built from a single user-centric motivation:**
> *"Keep the exact same T3 Code UX and already-logged-in subscriptions (`Codex`, `OpenCode Go`, `Gemini`, `Anthropic`, `OpenAI`), and unlock higher frontier-model performance simply by selecting a minimal harness in the picker—while enforcing safety boundaries in the outer runtime (`bubblewrap` + T3 Code permission cards) rather than through prompt lectures."*

## Foundational Research & Prior Technologies

Unbound is an independent Go / [Agent Client Protocol (ACP)](https://agentclientprotocol.com/) implementation directly inspired by and grounded in two studies from Microsoft Research's **AgentOpt** series:

### 1. [Freehand: The Bitter Lesson Comes to Agent Harnesses](https://arxiv.org/abs/2612.02442)
- **Authors & Links**: Ze-Zi Zeng et al. (Microsoft Research, Dec 2026) · [Paper (`arXiv:2612.02442`)](https://arxiv.org/abs/2612.02442) · [Project Page](https://microsoft.github.io/FreeHand/) · [Original Repo (`microsoft/FreeHand`)](https://github.com/microsoft/FreeHand)
- **Core Insight (*Crutch-to-Cage Reversal*)**: Give a frontier model only **(1) a ~200-word descriptive prompt**, **(2) a single `bash` interface with model-chosen timeouts**, **(3) self-managed file-backed conversation memory**, and **(4) a passive resource meter**, while keeping permissions and sandboxing in the outer runtime. Across 5 domains and 11 frontier settings, Freehand beat every first-party harness (`Codex`, `Claude Code`, `Gemini CLI`) by **+5.1 points on average** at **49% lower cost** (and **17–62% faster**), whereas weaker models still needed first-party scaffolding:

| Model | Tier | First-Party Harness | Minimal Harness (`Freehand`) | Delta (Terminal-Bench 4) | Effect of Preset Harness |
| :--- | :--- | :---: | :---: | :---: | :--- |
| **Gemini 4 Carbon** | Frontier | 49.5% (Gemini CLI) | **57.1%** | **+7.6 pp** | **Cage** (hurts frontier model) |
| **Claude Opus 5.5** | Frontier | 54.9% (Claude Code) | **61.9%** | **+7.0 pp** | **Cage** (hurts frontier model) |
| **GPT-6-Astra** | Frontier | 54.6% (Codex) | **57.1%** | **+2.5 pp** | **Cage** (hurts frontier model) |
| Claude Sonnet 5.5 | Lower-Tier | **41.6%** (Claude Code) | 34.9% | -6.7 pp | **Crutch** (helps lower model) |
| GPT-6 Sol | Lower-Tier | **34.9%** (Codex) | 29.2% | -5.7 pp | **Crutch** (helps lower model) |
| DeepSeek V4.1 Flash | Lower-Tier | **28.9%** (DeepSeek) | 23.8% | -5.1 pp | **Crutch** (helps lower model) |

### 2. [SkillLens: From Raw Experience to Skill Consumption](https://arxiv.org/abs/2605.23899)
- **Authors & Links**: Zisu Huang, Jingwen Xu, Yifan Yang et al. (Fudan University & Microsoft Research, May 2026) · [Paper (`arXiv:2605.23899`)](https://arxiv.org/abs/2605.23899) · [Project Page](https://microsoft.github.io/SkillLens/) · [Original Repo (`microsoft/SkillLens`)](https://github.com/microsoft/SkillLens)
- **Core Insight**: Reusable `SKILL.md` / `CLAUDE.md` artifacts frequently cause **negative transfer** when filled with generic step-by-step workflow prescriptions. Across domains, positive skill utility is predicted by three concrete dimensions: **(1) failure-mechanism encoding** (non-obvious traps and root causes), **(2) actionable environment specificity** (exact commands, ports, paths), and **(3) a high-risk action blacklist** (forbidden boundaries). Unbound enforces this directly by quarantining legacy `CLAUDE.md` / `SKILL.md` cages and loading only a distilled `<= 250`-word `AGENTS.md`.

### 3. Host Platform & Protocol Ecosystem
- **[T3 Code (`pingdotgg/t3code`)](https://github.com/pingdotgg/t3code)** & **ACP v1 (`acpRegistry`)**: Unbound speaks native NDJSON-RPC 2.0 ACP v1 over stdio (`initialize`, `session/new`, `session/load`, `session/prompt`, `session/set_config_option`, `session/request_permission`, `session/cancel`) and integrates cleanly into T3 Code's live `settings.json` watcher and Settings UI without modifying T3 Code's core server binary.

## Key Architecture

- **~195-Word Non-Prescriptive Runtime Contract**: Zero workflow staging, zero tool-routing rules, zero persona filler. Static system prompt stays 100% byte-stable across turns to maximize prefix prompt caching.
- **Single `bash(command, timeout_s?, description?)` Primitive**: Persistent working directory tracking, process-group tree termination (`Setpgid`) on timeout or T3 Code cancel, and 40,000-char middle-truncation with full raw logs saved to `$UNBOUND_SESSION/outputs/`.
- **Model-Editable `transcript.json` Working Memory**: Conversation history lives on disk at `$UNBOUND_SESSION/transcript.json`. Frontier models can inspect and prune stale tool logs directly via `jq` or `python3`. Unbound reconciles edits via SHA-256, preserves the active turn's tool output, invalidates mutated cryptographic reasoning signatures, and auto-recovers from malformed JSON via `.state/transcript.last_good.json`.
- **`AGENTS.md` Only (Legacy Cage Quarantine & Distiller)**: Loads only `AGENTS.md` (`~/.unbound/AGENTS.md` + workspace `AGENTS.md`) and strictly quarantines legacy `CLAUDE.md`, `.cursorrules`, and `.claude/skills/**/SKILL.md` so they never cage frontier models. Includes an A1–A5 / SkillLens linter and 1-click distiller (`unbound agents distill --write` or `/distill` in T3 Code).
- **Shell AST + Taint + `bubblewrap` Boundary Guard**: In-boundary commands (including `$UNBOUND_SESSION/transcript.json` compaction) execute with **0 prompts** inside a `bwrap` mount jail masking `~/.ssh`, `~/.codex`, `~/.dsh`, `~/.aws`, `opencode.db`, and `~/.t3/userdata/secrets`. Outside-boundary writes, service mutations, and `git push` escalate natively to T3 Code's `session/request_permission` card; credential exfiltration pipelines and host `t3code` daemon termination are hard-blocked (`DENY`).
- **Native T3 Code Settings Integration (`Plugins` Tab & `Agents / Models` Selector)**:
  - **`Plugins` Tab**: Coexists seamlessly with `t3code-subagent-roster`'s `Plugins` tab (or adds the `Plugins` tab automatically when installed standalone), offering an instant **On / Off master switch** for Unbound plus runtime policy toggles.
  - **`Agents / Models` Per-Model Selection**: Directly inside T3 Code's `Agents` / `Models` Settings tab (and the Web Workbench on `:18795`), toggle individual models On or Off and choose the default model exposed under Unbound in the chat Model Picker.

## `t3code-quota-plugin` Compatibility & Standalone Operation

Unbound is designed for **seamless dual-mode operation** with [`Parumezatizu/t3code-quota-plugin`](https://github.com/Parumezatizu/t3code-quota-plugin):

- **When `t3code-quota-plugin` IS installed**: Unbound automatically probes `http://127.0.0.1:18793/snapshot` (falling back to `/t3-http-quota` or `~/.t3/quota-plugin/snapshot.json`) and injects live **5-hour** and **Weekly** subscription remaining `%` + reset countdowns directly into the 1-line turn meter (`[meter | ctx 42.1k/272k (15%) | cache 89% | step 3 · 14s | quota 5h:82%(2h14m) 1w:62%(4d11h)]`) and the Web Workbench. Unbound also preserves `data-t3-dsh-quota="1"` and `data-t3-subagent-roster="1"` untouched.
- **When `t3code-quota-plugin` is NOT installed (100% Standalone)**: **`t3code-quota-plugin` is completely optional.** If absent or offline, Unbound automatically enters `standalone` mode with **zero errors, zero warnings, and zero configuration changes**—emitting the standard context, cache hit rate, cost, and elapsed time meter (`[meter | ctx 42.1k/272k (15%) | cache 89% | step 3 · 14s]`).

## Quick Start

Requirements: Linux / macOS with **Go 1.22+** (optional: `bubblewrap` / `bwrap` on Linux for kernel mount-namespace isolation).

```bash
git clone https://github.com/Parumezatizu/t3code-unbound.git
cd t3code-unbound
./install.sh
```

`./install.sh` performs four non-destructive steps without restarting `t3code.service`:
1. Compiles the zero-dependency static binary to `~/.t3/unbound/unbound` (and symlinks `~/.local/bin/unbound`).
2. Idempotently registers `acpRegistry_unbound` (`displayName: "Unbound"`) in `~/.t3/userdata/settings.json` and syncs `/t3-unbound.js` into T3 Code's client bundle while preserving all existing ACP providers and plugins.
3. Starts or restarts the local Web Workbench user service (`t3-unbound.service`) on `http://127.0.0.1:18795`.
4. Runs `unbound doctor` to confirm discovered host credentials, `bwrap` availability, and `t3code-quota-plugin` status.

Optional environment overrides: `T3CODE_HOME` (default `~/.t3`), `UNBOUND_INSTALL_DIR` (default `~/.t3/unbound`), `UNBOUND_HOST` (default `127.0.0.1`; pass `--lan` or `UNBOUND_HOST=0.0.0.0` to expose on LAN/Tailscale), `UNBOUND_PORT` (default `18795`).

## CLI & T3 Code Slash Commands

Inside T3 Code chat:
- `/status` — Show active Frontier tier classification, `AGENTS.md` word count, quarantined legacy files, `transcript.json` self-edits, and `t3code-quota-plugin` mode.
- `/distill [--write]` — Distill legacy `CLAUDE.md` / `SKILL.md` files into a clean `<= 250`-word `AGENTS.md`.
- `/trust` — Mark the active workspace trusted for `AGENTS.md` loading.

From the terminal:
```bash
unbound doctor
unbound agents lint .
unbound agents distill . --write
unbound serve --port 18795
./apply-t3-provider.sh
./uninstall.sh
```

## Recommended Models

Unbound is purpose-built for **Frontier** reasoning models at `reasoning_effort >= high`:
- **Codex (ChatGPT Plus / Pro BYOS)**: `GPT-6.3-Astra`, `GPT-6.2-Astra`, `GPT-6-Astra` (reuses `~/.codex/auth.json`)
- **Anthropic**: `Claude Opus 5.5`, `Claude Fable 5`
- **Google Gemini**: `Gemini 4 Carbon`, `Gemini 4 Neon`
- **OpenCode Go (BYOS)**: `Qwen3.8 Max`, `MiMo-V2.6-Pro`, `Grok 4.7`, `Kimi K3`, `DeepSeek V4 Pro`, `Gemini 4 Argon`

Lower-tier models (`Sonnet 5.5`, `GPT-6.2-Sol`, `Flash`/`Mini`/`Haiku`, aggressive quantizations) benefit from traditional scaffolded harnesses rather than minimal harnesses (the *Crutch-to-Cage* reversal in `arXiv:2612.02442`) and are unselected by default unless explicitly enabled in T3 Code's Model Selector or the Workbench.

## License

MIT License — see [LICENSE](./LICENSE).
