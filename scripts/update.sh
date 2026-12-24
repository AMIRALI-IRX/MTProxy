#!/usr/bin/env bash
# Update the panel: backup first (mandatory), pull (if git), rebuild,
# restart, verify. Data volumes (postgres/redis/backups) are never touched.
# Set UPDATE_SKIP_BACKUP=1 only if you accept updating without a backup.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"; cd "$ROOT"
log() { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
DOCKER="docker"; docker info >/dev/null 2>&1 || DOCKER="sudo docker"
[ -f .env ] || { echo "ERROR: .env missing — run scripts/install.sh first." >&2; exit 1; }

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

if [ "${UPDATE_SKIP_BACKUP:-}" = "1" ]; then
  echo "!! UPDATE_SKIP_BACKUP=1 — updating WITHOUT a pre-update backup." >&2
else
  log "Pre-update backup…"
  if ! "$ROOT/scripts/backup.sh"; then
    echo "ERROR: pre-update backup failed; aborting update (fix backup, or UPDATE_SKIP_BACKUP=1 to override)." >&2
    exit 1
  fi
fi

if [ -d .git ]; then
  log "git pull…"
  git pull --ff-only
else
  log "No .git directory — rebuilding from the current source tree."
fi

log "Rebuilding and restarting…"
$DOCKER compose up -d --build --remove-orphans
$DOCKER image prune -f >/dev/null 2>&1 || true

log "Waiting for health…"
for _ in $(seq 1 60); do
  curl -fsS --max-time 3 "http://127.0.0.1:${PANEL_PORT}/api/v1/health" >/dev/null 2>&1 && { log "Update OK — panel healthy."; exit 0; }
  sleep 3
done
$DOCKER compose ps
echo "ERROR: panel not healthy after update. Logs: scripts/logs.sh ; rollback: docs/fa/UPGRADE.md" >&2
exit 1
