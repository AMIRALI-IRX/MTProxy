#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"; cd "$ROOT"
[[ -f .env ]] || { echo "ERROR: .env not found. Run scripts/install.sh first." >&2; exit 1; }
SERVICE="${1:-panel}"
case "$SERVICE" in panel|mtproxy) ;; *) echo "ERROR: service must be 'panel' or 'mtproxy'." >&2; exit 2 ;; esac
docker compose -f deployment/docker-compose.yml --env-file .env logs --tail=150 -f "$SERVICE"
