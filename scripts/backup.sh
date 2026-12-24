#!/usr/bin/env bash
# Full stack backup into ./backups-host/<timestamp>/ :
#   postgres.sql.gz (pg_dump), .env copy (mode 600), panel backups volume tar.
# The panel's own in-app backups live in the `backups` volume and are
# included via the tar. Restore steps: docs/fa/UPGRADE.md / docs/fa/MIGRATION.md.
# A backup that cannot be completed fails loudly and leaves no
# half-written folder pretending to be a good backup.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"; cd "$ROOT"
DOCKER="docker"; docker info >/dev/null 2>&1 || DOCKER="sudo docker"
[ -f .env ] || { echo "ERROR: .env missing." >&2; exit 1; }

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

POSTGRES_USER="$(env_get POSTGRES_USER)"; POSTGRES_USER="${POSTGRES_USER:-mtproxy}"
POSTGRES_DB="$(env_get POSTGRES_DB)"; POSTGRES_DB="${POSTGRES_DB:-mtproxy}"

DEST="${1:-$ROOT/backups-host/$(date +%Y%m%d-%H%M%S)}"
case "$DEST" in /*) : ;; *) DEST="$ROOT/$DEST" ;; esac
[ ! -L "$DEST" ] || { echo "ERROR: backup destination $DEST is a symlink; refusing." >&2; exit 1; }
if [ -e "$DEST" ] && [ -n "$(ls -A "$DEST" 2>/dev/null)" ]; then
  echo "ERROR: backup destination $DEST exists and is not empty; refusing to merge into it." >&2
  exit 1
fi
mkdir -p "$DEST"; chmod 700 "$DEST"
# Build in a temp subdir and only publish files when complete.
TMP="$(mktemp -d "$DEST/.tmp.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT

echo "==> Dumping PostgreSQL…"
$DOCKER compose exec -T postgres pg_dump -U "$POSTGRES_USER" "$POSTGRES_DB" | gzip > "$TMP/postgres.sql.gz"
gzip -t "$TMP/postgres.sql.gz"

echo "==> Archiving panel backups volume…"
if $DOCKER volume inspect mtproxy-panel-backups >/dev/null 2>&1; then
  $DOCKER run --rm -v mtproxy-panel-backups:/backups:ro -v "$TMP:/out" alpine:3.20 \
    tar czf /out/panel-backups.tar.gz -C /backups .
  tar tzf "$TMP/panel-backups.tar.gz" >/dev/null
else
  echo "!! backups volume does not exist yet — no panel backups to archive"
fi

install -m 600 .env "$TMP/env.copy"
( cd "$TMP" && sha256sum ./* > SHA256SUMS )
for f in "$TMP"/*; do mv "$f" "$DEST/"; done
trap - EXIT; rmdir "$TMP"
echo "==> Backup written: $DEST"
ls -lh "$DEST"
echo "NOTE: env.copy contains secrets (incl. PANEL_ENC_KEY). Store this folder offline/encrypted."
