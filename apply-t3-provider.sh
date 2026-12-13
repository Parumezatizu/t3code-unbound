#!/usr/bin/env bash
set -euo pipefail

INSTALL_DIR="${UNBOUND_INSTALL_DIR:-$HOME/.t3/unbound}"
T3_HOME="${T3CODE_HOME:-$HOME/.t3}"

if [[ ! -x "$INSTALL_DIR/unbound" ]]; then
  echo "Error: $INSTALL_DIR/unbound not found. Run ./install.sh first." >&2
  exit 1
fi

"$INSTALL_DIR/unbound" register-t3 --t3-home "$T3_HOME" --binary "$INSTALL_DIR/unbound" "$@"
