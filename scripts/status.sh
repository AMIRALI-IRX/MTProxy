#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"; cd "$ROOT"
[[ -f .env ]] || { echo "ERROR: .env not found. Run scripts/install.sh first." >&2; exit 1; }
docker compose -f deployment/docker-compose.yml --env-file .env ps
