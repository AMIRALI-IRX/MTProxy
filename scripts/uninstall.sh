#!/usr/bin/env bash
# Uninstall the panel stack. DATA IS PRESERVED BY DEFAULT:
# volumes (postgres/redis/backups) and .env stay on disk.
#   scripts/uninstall.sh            stop + remove containers/images only
#   scripts/uninstall.sh --purge    ALSO delete volumes and .env (asks first)
# Only this panel's own MTProxy containers (canonical name + official
# image/agent label) are stopped; with --purge they are removed.
# Foreign containers that merely share the name prefix are never touched.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"; cd "$ROOT"
DOCKER="docker"; docker info >/dev/null 2>&1 || DOCKER="sudo docker"
PURGE=0; [ "${1:-}" = "--purge" ] && PURGE=1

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

BASE="$(env_get MTPROXY_CONTAINER)"; BASE="${BASE:-mtproxy-official}"

if [ "$PURGE" = 1 ]; then
  echo "!! --purge deletes ALL panel data: database, backups volume, agent state, .env."
  echo "   Host backups in backups-host/ (incl. env.copy secrets) are NOT deleted."
  read -r -p "Type DELETE to confirm: " ans
  [ "$ans" = "DELETE" ] || { echo "Aborted."; exit 1; }
fi

# Stop official MTProxy containers managed by the panel (exact match).
mapfile -t PROXY_CONTAINERS < <($DOCKER ps -a \
  --format '{{.Names}}	{{.Image}}	{{.Labels}}' 2>/dev/null \
  | BASE="$BASE" python3 -c '
import os, sys
base = os.environ["BASE"]
for line in sys.stdin:
    parts = line.rstrip("\n").split("\t")
    while len(parts) < 3: parts.append("")
    name, image, labels = parts[:3]
    if name == base:
        canonical = True
    elif name.startswith(base + "-"):
        suffix = name[len(base) + 1:]
        canonical = suffix.isdigit() and str(int(suffix)) == suffix and (int(suffix) == 443 or 1024 <= int(suffix) <= 65535)
    else:
        canonical = False
    if canonical and ("mtproxy.agent=managed" in labels or image.startswith("telegrammessenger/proxy")):
        print(name)
')
for c in "${PROXY_CONTAINERS[@]}"; do
  [ -n "$c" ] || continue
  echo "==> Stopping MTProxy container $c"
  $DOCKER stop "$c" >/dev/null 2>&1 || true
  if [ "$PURGE" = 1 ]; then $DOCKER rm -f "$c" >/dev/null 2>&1 || true; fi
done

# Compose interpolation requires the :? variables even for `down`;
# supply inert placeholders when .env is already gone so teardown works.
compose_down() {
  if [ -f .env ]; then
    $DOCKER compose "$@"
  else
    PANEL_USERNAME=uninstall PANEL_PASSWORD=uninstall PANEL_ENC_KEY=uninstall \
    POSTGRES_PASSWORD=uninstall $DOCKER compose "$@"
  fi
}

if [ "$PURGE" = 1 ]; then
  compose_down down -v --remove-orphans --rmi local
  rm -f .env
  echo "==> Purged. Source tree kept at $ROOT (delete manually if wanted)."
  echo "    Reminder: backups-host/ may still contain env.copy with secrets."
else
  compose_down down --remove-orphans
  echo "==> Panel stopped. Data volumes + .env preserved."
  echo "    Reinstall/resume: scripts/install.sh   Full wipe: scripts/uninstall.sh --purge"
fi
