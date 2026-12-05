#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"; cd "$ROOT"
[[ -f .env ]] || { echo "ERROR: .env not found. Run scripts/install.sh first." >&2; exit 1; }
BACKUP="backups/env-$(date +%Y%m%d-%H%M%S).bak"
cp .env "$BACKUP"; chmod 600 "$BACKUP"
COMPOSE=(docker compose -f deployment/docker-compose.yml --env-file .env)
"${COMPOSE[@]}" config >/dev/null
printf '%s\n' "Pulling the latest MTProxy image..."
"${COMPOSE[@]}" pull mtproxy
printf '%s\n' "Rebuilding and restarting services..."
"${COMPOSE[@]}" up -d --build
"${COMPOSE[@]}" ps
PORT="$(grep '^PANEL_PORT=' .env | cut -d= -f2-)"
if ! curl -fsS --max-time 5 "http://127.0.0.1:${PORT}/health" >/dev/null; then
  echo "WARNING: Panel health check failed after update. Configuration backup: $BACKUP" >&2
  exit 1
fi
echo "Update completed successfully. Configuration backup: $BACKUP"
