# AGENTS.md

## Environment & Commands
- Go 1.22+ zero-dependency single binary (`go.mod`): build with `CGO_ENABLED=0 go build ./cmd/unbound`, test with `go test -race ./...`.
- ACP stdio agent runs via `unbound acp` (NDJSON on `stdout`, diagnostics on `stderr`).
- Embedded Web Workbench binds `127.0.0.1:18795` (`unbound serve`); optional `t3code-quota-plugin` listens on `127.0.0.1:18793`.

## Traps & Failure Modes
- `chatgpt.com/backend-api/codex/responses` fails with HTTP 400 if `max_output_tokens` is sent -> omit `max_output_tokens` on `ProtoCodexResponses`.
- Anthropic Messages fails with HTTP 400 if `thinking` is enabled after `transcript.json` edits strip historical signatures -> disable `thinking` when unsigned historical assistant turns exist.
- Dynamic per-turn meter breaks prefix prompt caching if placed in `system` -> append `[meter | ...]` only to the final user or tool item.

## Boundaries & Blacklist
- NEVER stop or restart `t3code.service`, `t3-quota-bridge.service`, or `t3-subagent-roster.service`.
- NEVER expose or log raw tokens, API keys, or private host addresses in `/api/*` responses, tests, or git commits.
