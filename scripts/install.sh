#!/usr/bin/env bash
# MTProxy Panel (Go) — installer for a clean Ubuntu/Debian VPS.
# Installs Docker if missing, generates .env with fresh secrets (mode 600),
# builds and starts the compose stack, verifies health, and prints the
# panel URL + credentials ONCE. Safe to re-run: an existing .env is kept.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

log()  { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m!!\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31mERROR:\033[0m %s\n' "$*" >&2; exit 1; }

[ "$(uname -s)" = "Linux" ] || die "Linux only."
command -v apt-get >/dev/null 2>&1 || die "Ubuntu/Debian (apt) required."
SUDO=""; [ "$(id -u)" -ne 0 ] && SUDO="sudo"
if ! command -v openssl >/dev/null 2>&1 || ! command -v curl >/dev/null 2>&1; then
  log "Installing openssl/curl…"
  $SUDO apt-get update -qq && $SUDO apt-get install -y -qq openssl curl ca-certificates
fi

# --- Docker -----------------------------------------------------------------
if ! command -v docker >/dev/null 2>&1; then
  log "Docker not found — installing from get.docker.com…"
  curl -fsSL https://get.docker.com | $SUDO sh
fi
$SUDO systemctl enable --now docker >/dev/null 2>&1 || true
docker compose version >/dev/null 2>&1 || die "Docker Compose v2 plugin missing. Install docker-compose-plugin and re-run."
DOCKER="docker"; docker info >/dev/null 2>&1 || DOCKER="$SUDO docker"

# --- .env -------------------------------------------------------------------
GENERATED=0
[ ! -L .env ] || die ".env is a symlink; refusing to write secrets through it"
validate_port() { # validate_port NAME VALUE
  [[ "$2" =~ ^[0-9]+$ ]] && [ "$2" -ge 1 ] && [ "$2" -le 65535 ] || die "$1 must be a port number (1-65535), got '$2'"
}
if [ -f .env ]; then
  log ".env already exists — keeping it (delete it manually to regenerate)."
else
  log "Generating .env with fresh secrets…"
  PANEL_USERNAME="${PANEL_USERNAME:-admin}"
  [[ "$PANEL_USERNAME" =~ ^[A-Za-z0-9._-]+$ ]] || die "PANEL_USERNAME may only contain letters, digits, dot, underscore, dash"
  validate_port PANEL_PORT "${PANEL_PORT:-8080}"
  validate_port MTPROXY_PORT "${MTPROXY_PORT:-443}"
  [ "${PANEL_PORT:-8080}" != "${MTPROXY_PORT:-443}" ] || die "PANEL_PORT and MTPROXY_PORT must differ (both ${PANEL_PORT:-8080})"
  if [ -n "${MTPROXY_TAG:-}" ] && ! [[ "$MTPROXY_TAG" =~ ^[0-9a-fA-F]{32}$ ]]; then
    die "MTPROXY_TAG must be empty or 32 hex characters (from @MTProxyBot)"
  fi
  case "${PUBLIC_HOST:-}" in
    *[!A-Za-z0-9.-]*) die "PUBLIC_HOST must be a bare domain or IP (no scheme/port/path)" ;;
  esac
  PANEL_PASSWORD="$(openssl rand -base64 18 | tr -d '/+=' | head -c 20)"
  PANEL_ENC_KEY="$(openssl rand -hex 32)"
  POSTGRES_PASSWORD="$(openssl rand -hex 24)"
  DOCKER_GID="$(getent group docker | cut -d: -f3 || echo 999)"
  LOCAL_NODE_TOKEN="$(openssl rand -hex 24)"
  SERVER_IP="${SERVER_IP:-$(curl -fsS4 --max-time 5 https://api.ipify.org 2>/dev/null || true)}"
  case "$SERVER_IP" in
    10.*|192.168.*|172.1[6-9].*|172.2[0-9].*|172.3[01].*|127.*|169.254.*|""|*[!0-9.]*)
      if [ -n "$SERVER_IP" ]; then warn "Detected SERVER_IP '$SERVER_IP' is not a public IPv4; leaving it empty (set it in panel Settings)."; fi
      SERVER_IP="" ;;
  esac
  umask 077
  cat > .env <<EOF
PANEL_USERNAME=$PANEL_USERNAME
PANEL_PASSWORD=$PANEL_PASSWORD
PANEL_PORT=${PANEL_PORT:-8080}
PANEL_BIND=0.0.0.0
COOKIE_SECURE=false
SESSION_TTL_HOURS=12
SERVER_IP=$SERVER_IP
PUBLIC_HOST=${PUBLIC_HOST:-$SERVER_IP}
MTPROXY_PORT=${MTPROXY_PORT:-443}
MTPROXY_CONTAINER=mtproxy-official
MTPROXY_TAG=${MTPROXY_TAG:-}
PANEL_ENC_KEY=$PANEL_ENC_KEY
POSTGRES_PASSWORD=$POSTGRES_PASSWORD
POSTGRES_DB=mtproxy
POSTGRES_USER=mtproxy
DOCKER_GID=$DOCKER_GID
LOCAL_NODE_TOKEN=$LOCAL_NODE_TOKEN
TZ=${TZ:-Asia/Tehran}
PANEL_VERSION=0.0.1
EOF
  chmod 600 .env
  GENERATED=1
fi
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
env_set() { # env_set KEY VALUE (simple values only: tokens, gids)
  local key="$1" val="$2" tmp
  tmp="$(mktemp .env.tmp.XXXXXX)"
  grep -v "^${key}=" .env > "$tmp" || true
  printf '%s=%s\n' "$key" "$val" >> "$tmp"
  chmod 600 "$tmp"
  mv "$tmp" .env
}

chmod 600 .env
if [ -z "$(env_get LOCAL_NODE_TOKEN)" ]; then
  log "Adding LOCAL_NODE_TOKEN for the local node agent…"
  env_set LOCAL_NODE_TOKEN "$(openssl rand -hex 24)"
fi
# DOCKER_GID must match the host docker group or the local agent cannot
# open docker.sock; refresh it when Docker was reinstalled.
ACTUAL_DOCKER_GID="$(getent group docker 2>/dev/null | cut -d: -f3 || true)"
if [ -n "$ACTUAL_DOCKER_GID" ] && [ "$(env_get DOCKER_GID)" != "$ACTUAL_DOCKER_GID" ]; then
  log "Updating DOCKER_GID in .env to $ACTUAL_DOCKER_GID (host docker group)…"
  env_set DOCKER_GID "$ACTUAL_DOCKER_GID"
fi

# Refuse to start with missing/placeholder secrets: a copied
# .env.example would otherwise boot with publicly known credentials.
for key in PANEL_USERNAME PANEL_PASSWORD PANEL_ENC_KEY POSTGRES_PASSWORD; do
  val="$(env_get "$key")"
  [ -n "$val" ] || die ".env is missing $key. Fix .env (see .env.example) or delete it and re-run to regenerate."
  case "$val" in
    *CHANGE_ME*) die ".env still contains the placeholder for $key. Replace it with a real secret (see .env.example) or delete .env and re-run." ;;
  esac
done
[[ "$(env_get PANEL_ENC_KEY)" =~ ^[0-9a-fA-F]{64}$ ]] || die "PANEL_ENC_KEY in .env must be 64 hex characters (openssl rand -hex 32)"
PANEL_USERNAME="$(env_get PANEL_USERNAME)"
PANEL_PORT="$(env_get PANEL_PORT)"; PANEL_PORT="${PANEL_PORT:-8080}"
MTPROXY_PORT="$(env_get MTPROXY_PORT)"; MTPROXY_PORT="${MTPROXY_PORT:-443}"
PUBLIC_HOST="$(env_get PUBLIC_HOST)"
SERVER_IP="$(env_get SERVER_IP)"
validate_port PANEL_PORT "$PANEL_PORT"
validate_port MTPROXY_PORT "$MTPROXY_PORT"
[ "$PANEL_PORT" != "$MTPROXY_PORT" ] || die "PANEL_PORT and MTPROXY_PORT in .env must differ (both $PANEL_PORT)"

# --- Firewall hint (never changes rules silently) ---------------------------
if command -v ufw >/dev/null 2>&1 && $SUDO ufw status 2>/dev/null | grep -q "Status: active"; then
  warn "ufw is active. Open the panel + proxy ports yourself if needed:"
  warn "  sudo ufw allow ${PANEL_PORT:-8080}/tcp && sudo ufw allow ${MTPROXY_PORT:-443}/tcp"
fi

# --- Start + verify ----------------------------------------------------------
log "Building and starting the stack (first build can take a few minutes)…"
$DOCKER compose up -d --build

log "Waiting for panel health…"
ok=0
for _ in $(seq 1 60); do
  if curl -fsS --max-time 3 "http://127.0.0.1:${PANEL_PORT:-8080}/api/v1/health" >/dev/null 2>&1; then ok=1; break; fi
  sleep 3
done
[ "$ok" = 1 ] || { $DOCKER compose ps; die "Panel did not become healthy. Check: scripts/logs.sh"; }

if ! $DOCKER compose ps --status running --services 2>/dev/null | grep -qx agent; then
  warn "Local agent container is not running — proxies on this host will not start."
  warn "Check: $DOCKER compose logs agent   (common cause: DOCKER_GID / LOCAL_NODE_TOKEN in .env)"
fi

HOST="${PUBLIC_HOST:-${SERVER_IP:-$(hostname -I | awk '{print $1}')}}"
echo
log "MTProxy Panel is up."
echo "  Panel URL : http://${HOST}:${PANEL_PORT:-8080}/"
if [ "$GENERATED" = 1 ]; then
  echo "  Username  : $PANEL_USERNAME"
  echo "  Password  : ${PANEL_PASSWORD:-}"
  echo "  (shown once — stored only in $ROOT/.env, mode 600. Save it now.)"
else
  echo "  Username  : ${PANEL_USERNAME:-admin}  (password: see .env)"
fi
echo "  Proxy port: ${MTPROXY_PORT:-443}/tcp — open it in your firewall/security group."
echo "  Next      : create a proxy in the panel; optionally set a domain + HTTPS"
echo "              (docs/fa/INSTALL.md) and the sponsored TAG (@MTProxyBot)."
