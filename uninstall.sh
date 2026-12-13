#!/usr/bin/env bash
set -euo pipefail

INSTALL_DIR="${UNBOUND_INSTALL_DIR:-$HOME/.t3/unbound}"
T3_HOME="${T3CODE_HOME:-$HOME/.t3}"
PURGE_STATE=0

for arg in "$@"; do
  case "$arg" in
    --purge) PURGE_STATE=1 ;;
    -h|--help)
      echo "Usage: ./uninstall.sh [--purge]"
      exit 0
      ;;
    *)
      echo "Error: unknown option '$arg'" >&2
      exit 2
      ;;
  esac
done

if command -v systemctl >/dev/null 2>&1; then
  systemctl --user disable --now t3-unbound.service 2>/dev/null || true
  rm -f "$HOME/.config/systemd/user/t3-unbound.service"
  systemctl --user daemon-reload 2>/dev/null || true
fi

if [[ -x "$INSTALL_DIR/unbound" ]]; then
  UNREG_ARGS=(--t3-home "$T3_HOME")
  if [[ -n "${T3_CLIENT_INDEX_HTML:-}" && -f "${T3_CLIENT_INDEX_HTML}" ]]; then
    UNREG_ARGS+=(--client-html "${T3_CLIENT_INDEX_HTML}")
  fi
  "$INSTALL_DIR/unbound" unregister-t3 "${UNREG_ARGS[@]}" || true
elif command -v python3 >/dev/null 2>&1; then
  # Fallback cleanup if binary was already deleted before running uninstall.sh
  python3 - "$T3_HOME" "${T3_CLIENT_INDEX_HTML:-}" << 'PY'
import glob, json, os, sys

t3_home, extra_html = sys.argv[1], sys.argv[2]
settings_path = os.path.join(t3_home, "userdata", "settings.json")
if os.path.isfile(settings_path):
    try:
        with open(settings_path, "r", encoding="utf-8") as f:
            doc = json.load(f)
        pis = doc.get("providerInstances")
        if isinstance(pis, dict) and "acpRegistry_unbound" in pis:
            del pis["acpRegistry_unbound"]
            with open(settings_path, "w", encoding="utf-8") as f:
                json.dump(doc, f, indent=2)
                f.write("\n")
    except Exception:
        pass

candidates = glob.glob(os.path.join(t3_home, "runtime", "versions", "*", "client", "index.html"))
if extra_html and os.path.isfile(extra_html):
    candidates.append(extra_html)
for idx in candidates:
    try:
        with open(idx, "r", encoding="utf-8") as f:
            lines = f.readlines()
        kept = [ln for ln in lines if 'data-t3-unbound="1"' not in ln]
        if len(kept) != len(lines):
            with open(idx, "w", encoding="utf-8") as f:
                f.writelines(kept)
        cdir = os.path.dirname(idx)
        for fn in ("t3-unbound.js", "t3-unbound-state.json"):
            fp = os.path.join(cdir, fn)
            if os.path.isfile(fp):
                os.remove(fp)
    except Exception:
        pass
PY
fi

if [[ -L "$HOME/.local/bin/unbound" && "$(readlink "$HOME/.local/bin/unbound")" == "$INSTALL_DIR/unbound" ]]; then
  rm -f "$HOME/.local/bin/unbound"
fi

if [[ -n "$INSTALL_DIR" && "$INSTALL_DIR" != "/" && "$INSTALL_DIR" != "$HOME" && "$INSTALL_DIR" != "$T3_HOME" ]]; then
  rm -f "$INSTALL_DIR/unbound" "$INSTALL_DIR/unbound.tmp"
  rmdir "$INSTALL_DIR" 2>/dev/null || true
fi

if [[ "$PURGE_STATE" == "1" ]]; then
  UB_HOME="${UNBOUND_HOME:-$HOME/.unbound}"
  if [[ -n "$UB_HOME" && "$UB_HOME" != "/" && "$UB_HOME" != "$HOME" ]]; then
    rm -rf "$UB_HOME"
    echo "Purged $UB_HOME state directory."
  fi
else
  echo "Note: preserved ~/.unbound configuration and session history (pass --purge to remove)."
fi

echo "Unbound uninstalled cleanly (t3code-quota-plugin and t3code-subagent-roster left untouched)."
