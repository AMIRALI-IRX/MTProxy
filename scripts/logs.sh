#!/usr/bin/env bash
# Follow stack logs. Usage: scripts/logs.sh [service]
#   scripts/logs.sh            all services
#   scripts/logs.sh backend    backend only (also: frontend|postgres|redis|agent)
# TAIL env controls history lines (default 200).
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"; cd "$ROOT"
DOCKER="docker"; docker info >/dev/null 2>&1 || DOCKER="sudo docker"
TAIL="${TAIL:-200}"
[[ "$TAIL" =~ ^[0-9]+$ ]] || { echo "ERROR: TAIL must be a number." >&2; exit 2; }
case "${1:-}" in
  ""|backend|frontend|postgres|redis|agent) : ;;
  *) echo "ERROR: unknown service '$1' (backend|frontend|postgres|redis|agent)" >&2; exit 2 ;;
esac
[ $# -le 1 ] || { echo "Usage: scripts/logs.sh [service]" >&2; exit 2; }
exec $DOCKER compose logs -f --tail "$TAIL" "$@"
