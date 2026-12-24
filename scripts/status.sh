#!/usr/bin/env bash
# Panel + proxy status at a glance.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"; cd "$ROOT"
DOCKER="docker"; docker info >/dev/null 2>&1 || DOCKER="sudo docker"

# .env is parsed, never sourced: values may contain $ or spaces and
# sourcing would execute them.
env_get() {
  [ -f .env ] || return 0
  local raw
  raw="$(grep -E "^$1=" .env 2>/dev/null | tail -1 | cut -d= -f2- || true)"
  case "$raw" in
    \'*\') raw="${raw:1:${#raw}-2}" ;;
    \"*\") raw="${raw:1:${#raw}-2}" ;;
  esac
  printf '%s' "$raw"
}

PANEL_PORT="$(env_get PANEL_PORT)"; PANEL_PORT="${PANEL_PORT:-8080}"
PUBLIC_HOST="$(env_get PUBLIC_HOST)"; SERVER_IP="$(env_get SERVER_IP)"
BASE="$(env_get MTPROXY_CONTAINER)"; BASE="${BASE:-mtproxy-official}"

echo "== Compose services =="
$DOCKER compose ps 2>/dev/null || echo "(stack not running)"
echo
echo "== Official MTProxy containers =="
# Exact canonical names only (base or base-<valid port>) running the
# official image or carrying the agent label — a substring filter would
# also match foreign containers like "<base>-backup".
$DOCKER ps -a --format '{{.Names}}	{{.Status}}	{{.Ports}}	{{.Image}}	{{.Labels}}' 2>/dev/null \
  | BASE="$BASE" python3 -c '
import os, sys
base = os.environ["BASE"]
def ours(name, image, labels):
    if name == base:
        canonical = True
    elif name.startswith(base + "-"):
        suffix = name[len(base) + 1:]
        canonical = suffix.isdigit() and str(int(suffix)) == suffix and (int(suffix) == 443 or 1024 <= int(suffix) <= 65535)
    else:
        canonical = False
    return canonical and ("mtproxy.agent=managed" in labels or image.startswith("telegrammessenger/proxy"))
rows = []
for line in sys.stdin:
    parts = line.rstrip("\n").split("\t")
    while len(parts) < 5: parts.append("")
    if ours(parts[0], parts[3], parts[4]):
        rows.append(parts[:3])
if not rows:
    print("(none)")
for r in rows:
    print("\t".join(r))
' || true
echo
echo "== Panel health =="
if curl -fsS --max-time 3 "http://127.0.0.1:${PANEL_PORT}/api/v1/health"; then
  echo; echo "Panel: http://${PUBLIC_HOST:-${SERVER_IP:-127.0.0.1}}:${PANEL_PORT}/"
else
  echo "Panel API not answering on 127.0.0.1:${PANEL_PORT} (see scripts/logs.sh)"
fi
echo
echo "== Disk (volumes) =="
$DOCKER system df -v 2>/dev/null | grep -E 'mtproxy-panel|VOLUME' || true
