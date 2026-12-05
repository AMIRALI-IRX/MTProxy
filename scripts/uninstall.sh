#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"; cd "$ROOT"
[[ -f .env ]] || { echo "ERROR: .env not found." >&2; exit 1; }
read -r -p 'Remove the project containers? [y/N] ' answer
[[ "$answer" == y || "$answer" == Y ]] || { echo "Cancelled."; exit 0; }
docker compose -f deployment/docker-compose.yml --env-file .env down
echo "Containers removed. Configuration files and .env were preserved."
