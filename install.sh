#!/usr/bin/env bash
set -euo pipefail

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
INSTALL_DIR="${UNBOUND_INSTALL_DIR:-$HOME/.t3/unbound}"
T3_HOME="${T3CODE_HOME:-$HOME/.t3}"
BIND_HOST="${UNBOUND_HOST:-127.0.0.1}"
PORT="${UNBOUND_PORT:-18795}"
WITH_SERVICE=1
INSTALL_CLIENT=1

usage() {
  cat <<EOF
Usage: ./install.sh [--no-service] [--no-client] [--host <addr>] [--lan] [--help]

Options:
  --host <addr>         Workbench bind address (default: 127.0.0.1)
  --lan                 Bind Workbench on 0.0.0.0 for LAN/Tailscale access
  --no-service          Skip user systemd unit setup
  --no-client           Skip T3 Code client UI companion injection

Environment variables:
  UNBOUND_INSTALL_DIR   Target binary directory (default: ~/.t3/unbound)
  T3CODE_HOME           T3 Code home directory (default: ~/.t3)
  UNBOUND_HOST          Workbench HTTP bind host (default: 127.0.0.1; set 0.0.0.0 for LAN)
  UNBOUND_PORT          Local Workbench HTTP port (default: 18795)
  T3_CLIENT_INDEX_HTML  Optional explicit path to T3 Code client index.html
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --no-service) WITH_SERVICE=0 ;;
    --no-client) INSTALL_CLIENT=0 ;;
    --inject-client) INSTALL_CLIENT=1 ;;
    --lan) BIND_HOST="0.0.0.0" ;;
    --host)
      if [[ $# -lt 2 || -z "${2:-}" ]]; then
        echo "Error: --host requires an address argument" >&2
        usage >&2
        exit 2
      fi
      BIND_HOST="$2"
      shift
      ;;
    --host=*)
      BIND_HOST="${1#*=}"
      ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Error: unknown option '$1'" >&2; usage >&2; exit 2 ;;
  esac
  shift
done

if [[ -z "$BIND_HOST" ]] || ! [[ "$BIND_HOST" =~ ^[A-Za-z0-9.:_-]+$ ]]; then
  echo "Error: invalid bind host '$BIND_HOST'" >&2
  exit 1
fi

if ! [[ "$PORT" =~ ^[0-9]+$ ]] || (( PORT < 1 || PORT > 65535 )); then
  echo "Error: UNBOUND_PORT must be an integer between 1 and 65535 (got '$PORT')" >&2
  exit 1
fi

GO_BIN=""
if command -v go >/dev/null 2>&1; then
  GO_BIN="$(command -v go)"
elif [[ -x "$HOME/.local/go/bin/go" ]]; then
  GO_BIN="$HOME/.local/go/bin/go"
elif [[ -x "/usr/local/go/bin/go" ]]; then
  GO_BIN="/usr/local/go/bin/go"
fi

if [[ -z "$GO_BIN" ]]; then
  echo "Error: Go 1.22+ toolchain not found in PATH or ~/.local/go/bin/go" >&2
  exit 1
fi

mkdir -p "$INSTALL_DIR" "$HOME/.local/bin"

echo "[1/4] Building unbound single binary via $GO_BIN..."
(
  cd "$REPO_DIR"
  CGO_ENABLED=0 "$GO_BIN" build -trimpath -ldflags="-s -w" -o "$INSTALL_DIR/unbound.tmp" ./cmd/unbound
  mv -f "$INSTALL_DIR/unbound.tmp" "$INSTALL_DIR/unbound"
)
chmod 0755 "$INSTALL_DIR/unbound"

if [[ -e "$HOME/.local/bin/unbound" && ! -L "$HOME/.local/bin/unbound" ]]; then
  echo "Note: $HOME/.local/bin/unbound already exists as a regular file; skipping symlink override." >&2
else
  ln -sfn "$INSTALL_DIR/unbound" "$HOME/.local/bin/unbound"
fi

echo "[2/4] Registering acpRegistry_unbound and T3 Code Settings UI in $T3_HOME..."
REGISTER_ARGS=(--t3-home "$T3_HOME" --binary "$INSTALL_DIR/unbound")
if [[ "$INSTALL_CLIENT" == "0" ]]; then
  REGISTER_ARGS+=(--install-client=false)
elif [[ -n "${T3_CLIENT_INDEX_HTML:-}" ]]; then
  if [[ ! -f "${T3_CLIENT_INDEX_HTML}" ]]; then
    echo "Error: T3_CLIENT_INDEX_HTML='${T3_CLIENT_INDEX_HTML}' does not exist" >&2
    exit 1
  fi
  REGISTER_ARGS+=(--inject-client-html "${T3_CLIENT_INDEX_HTML}")
fi
"$INSTALL_DIR/unbound" register-t3 "${REGISTER_ARGS[@]}"

if [[ "$WITH_SERVICE" == "1" ]] && command -v systemctl >/dev/null 2>&1; then
  echo "[3/4] Installing user systemd service t3-unbound.service on ${BIND_HOST}:${PORT}..."
  UNIT_DIR="$HOME/.config/systemd/user"
  mkdir -p "$UNIT_DIR"
  cat > "$UNIT_DIR/t3-unbound.service" <<UNIT
[Unit]
Description=Unbound Frontier Minimal ACP Harness Workbench
After=network.target

[Service]
Type=simple
ExecStart="${INSTALL_DIR}/unbound" serve --host ${BIND_HOST} --port ${PORT} --t3-home "${T3_HOME}" --binary-path "${INSTALL_DIR}/unbound"
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
UNIT
  chmod 0644 "$UNIT_DIR/t3-unbound.service"
  if systemctl --user daemon-reload 2>/dev/null; then
    systemctl --user enable t3-unbound.service >/dev/null 2>&1 || true
    systemctl --user restart t3-unbound.service || echo "Warning: failed to restart t3-unbound.service" >&2
  else
    echo "Note: systemd user bus unavailable; start manually via '$INSTALL_DIR/unbound serve --port ${PORT}'" >&2
  fi
else
  echo "[3/4] Skipping systemd user unit setup (--no-service or systemctl unavailable)."
fi

echo "[4/4] Running host diagnostics..."
"$INSTALL_DIR/unbound" doctor --t3-home "$T3_HOME"
