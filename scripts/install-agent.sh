#!/usr/bin/env bash
# MTProxy node agent installer for a clean Ubuntu/Debian VPS.
#
# Installs Docker if missing, installs the mtproxy-agent binary, creates a
# system user + state dir, writes /etc/mtproxy-agent/agent.env (mode 600)
# and a hardened systemd unit, then enables and starts the service.
#
# Idempotent: re-running never deletes the agent state or its key, so an
# already-registered node stays registered (the one-time token is dropped
# from agent.env once registration has happened).
#
# Usage:
#   sudo CENTRAL_URL=https://panel.example.com REGISTRATION_TOKEN=... \
#        ./install-agent.sh
#   sudo ./install-agent.sh --central-url https://panel.example.com \
#        --registration-token ... [--binary /path/to/mtproxy-agent]
#   sudo AGENT_BINARY_URL=https://.../mtproxy-agent-linux-amd64 \
#        AGENT_BINARY_SHA256=<sha256> CENTRAL_URL=... REGISTRATION_TOKEN=... \
#        ./install-agent.sh
#
# The registration token is never printed.
set -euo pipefail
umask 077

# --- installer self-protection (SSH install uploads this script) -------
# Refuse a script/binary owned by a third party (pre-planted in a shared
# temp dir before the SSH upload truncated it) or writable by group/other.
# When invoked via sudo, the legitimate owner is root or $SUDO_USER.
check_trusted_file() { # check_trusted_file PATH WHAT
  local path="$1" what="$2" owner mode
  [ -f "$path" ] || return 0
  owner="$(stat -c %U "$path" 2>/dev/null || echo unknown)"
  mode="$(stat -c %a "$path" 2>/dev/null || echo 777)"
  if [ -n "${SUDO_USER:-}" ] && [ "$owner" != "root" ] && [ "$owner" != "$SUDO_USER" ]; then
    printf 'ERROR: %s %s is owned by %s, not root or %s; refusing (possible pre-planted file in a shared temp dir)\n' \
      "$what" "$path" "$owner" "$SUDO_USER" >&2
    exit 1
  fi
  # group/other writable (mode digits: check last two for write bit)
  case "$mode" in
    *[2367][0-9]|*[0-9][2367])
      printf 'ERROR: %s %s is group/other-writable (mode %s); chmod go-w it and re-run\n' \
        "$what" "$path" "$mode" >&2
      exit 1 ;;
  esac
}
ORIG_SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" 2>/dev/null && pwd || echo .)"
if [ -z "${MTPA_INSTALLER_REEXEC:-}" ] && [ -f "${BASH_SOURCE[0]}" ]; then
  check_trusted_file "${BASH_SOURCE[0]}" "installer script"
  script_dir_mode="$(stat -c %a "$ORIG_SCRIPT_DIR" 2>/dev/null || echo 755)"
  case "$script_dir_mode" in
    *[2367]) # world-writable directory (e.g. /tmp): re-exec a root-only copy
      if [ "$(id -u)" -eq 0 ]; then
        private_dir="$(mktemp -d)"
        chmod 700 "$private_dir"
        cp "${BASH_SOURCE[0]}" "$private_dir/install-agent.sh"
        chmod 700 "$private_dir/install-agent.sh"
        MTPA_INSTALLER_REEXEC=1 MTPA_ORIG_SCRIPT_DIR="$ORIG_SCRIPT_DIR" \
          exec bash "$private_dir/install-agent.sh" "$@"
      fi ;;
  esac
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

AGENT_USER="mtproxy-agent"
AGENT_BIN="/usr/local/bin/mtproxy-agent"
STATE_DIR="/var/lib/mtproxy-agent"
ENV_DIR="/etc/mtproxy-agent"
ENV_FILE="${ENV_DIR}/agent.env"
UNIT_FILE="/etc/systemd/system/mtproxy-agent.service"

CENTRAL_URL="${CENTRAL_URL:-}"
REGISTRATION_TOKEN="${REGISTRATION_TOKEN:-}"
HEARTBEAT_SECONDS="${HEARTBEAT_SECONDS:-}"
MTPROXY_CONTAINER="${MTPROXY_CONTAINER:-}"
ALLOW_INSECURE_HTTP="${ALLOW_INSECURE_HTTP:-}"
AGENT_BINARY_URL="${AGENT_BINARY_URL:-}"
AGENT_BINARY_SHA256="${AGENT_BINARY_SHA256:-}"
AGENT_BINARY_PATH="${AGENT_BINARY_PATH:-}"

log()  { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m!!\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31mERROR:\033[0m %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --central-url)        CENTRAL_URL="${2:?--central-url needs a value}"; shift 2 ;;
    --registration-token) REGISTRATION_TOKEN="${2:?--registration-token needs a value}"; shift 2 ;;
    --binary)             AGENT_BINARY_PATH="${2:?--binary needs a path}"; shift 2 ;;
    --heartbeat-seconds)  HEARTBEAT_SECONDS="${2:?--heartbeat-seconds needs a value}"; shift 2 ;;
    --container-base)     MTPROXY_CONTAINER="${2:?--container-base needs a value}"; shift 2 ;;
    -h|--help)
      sed -n '2,25p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
      exit 0 ;;
    *) die "unknown argument: $1 (see --help)" ;;
  esac
done

# --- preflight: root, OS, architecture --------------------------------------
[ "$(id -u)" -eq 0 ] || die "run as root (sudo ./install-agent.sh)"
[ "$(uname -s)" = "Linux" ] || die "Linux only."
if [ -r /etc/os-release ]; then
  # shellcheck disable=SC1091
  . /etc/os-release
  case "${ID:-}" in
    ubuntu|debian) : ;;
    *) warn "untested distribution '${ID:-unknown}'; this installer targets Ubuntu/Debian" ;;
  esac
fi
command -v apt-get >/dev/null 2>&1 || die "Ubuntu/Debian (apt) required."
command -v systemctl >/dev/null 2>&1 || die "systemd required."

case "$(uname -m)" in
  x86_64|amd64)  ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) die "unsupported architecture: $(uname -m) (supported: x86_64, aarch64)" ;;
esac
log "Architecture: ${ARCH}"

# --- existing config / registration state (idempotency) ---------------------
# Reuse values from a previous install when not given again.
read_env_value() {
  [ -r "$ENV_FILE" ] || return 0
  sed -n "s/^$1=//p" "$ENV_FILE" | tail -n 1
}
[ -n "$CENTRAL_URL" ]        || CENTRAL_URL="$(read_env_value CENTRAL_URL)"
[ -n "$REGISTRATION_TOKEN" ] || REGISTRATION_TOKEN="$(read_env_value REGISTRATION_TOKEN)"
[ -n "$HEARTBEAT_SECONDS" ]  || HEARTBEAT_SECONDS="$(read_env_value HEARTBEAT_SECONDS)"
[ -n "$MTPROXY_CONTAINER" ]  || MTPROXY_CONTAINER="$(read_env_value MTPROXY_CONTAINER)"
[ -n "$ALLOW_INSECURE_HTTP" ] || ALLOW_INSECURE_HTTP="$(read_env_value ALLOW_INSECURE_HTTP)"

REGISTERED=0
if [ -r "${STATE_DIR}/state.json" ] && grep -q '"node_id"[[:space:]]*:[[:space:]]*"[^"]' "${STATE_DIR}/state.json"; then
  REGISTERED=1
  log "Existing agent state found (already registered) — state and key are kept."
fi

# --- ask for what is missing (interactive only) ------------------------------
if [ -z "$CENTRAL_URL" ] && [ -t 0 ]; then
  printf 'Central panel URL (https://...): '
  read -r CENTRAL_URL
fi
[ -n "$CENTRAL_URL" ] || die "CENTRAL_URL is required (env, --central-url, or existing ${ENV_FILE})"
case "$CENTRAL_URL" in
  https://*) : ;;
  http://*)
    if [ "$ALLOW_INSECURE_HTTP" != "true" ]; then
      warn "CENTRAL_URL uses http; the agent will refuse it unless ALLOW_INSECURE_HTTP=true and the host is localhost/private/internal."
    fi ;;
  *) die "CENTRAL_URL must start with https:// (got: ${CENTRAL_URL})" ;;
esac

if [ "$REGISTERED" -eq 0 ] && [ -z "$REGISTRATION_TOKEN" ] && [ -t 0 ]; then
  printf 'One-time registration token (from the central panel, hidden): '
  read -r -s REGISTRATION_TOKEN
  printf '\n'
fi
if [ "$REGISTERED" -eq 0 ] && [ -z "$REGISTRATION_TOKEN" ]; then
  die "REGISTRATION_TOKEN is required for first registration (create a node in the central panel)"
fi

# Values written to agent.env must be single-line and whitespace-free:
# a newline would inject arbitrary variables into the agent process.
for value in "$CENTRAL_URL" "$REGISTRATION_TOKEN" "$MTPROXY_CONTAINER" "$HEARTBEAT_SECONDS" "$ALLOW_INSECURE_HTTP"; do
  case "$value" in
    *[[:space:]]*) die "configuration values must not contain whitespace" ;;
  esac
done
case "$CENTRAL_URL" in
  *'@'*|*'?'*|*'#'*) die "CENTRAL_URL must not contain credentials, query or fragment" ;;
esac
if [ -n "$HEARTBEAT_SECONDS" ]; then
  [[ "$HEARTBEAT_SECONDS" =~ ^[0-9]+$ ]] && [ "$HEARTBEAT_SECONDS" -ge 5 ] && [ "$HEARTBEAT_SECONDS" -le 3600 ] \
    || die "HEARTBEAT_SECONDS must be 5-3600"
fi
if [ -n "$MTPROXY_CONTAINER" ] && ! [[ "$MTPROXY_CONTAINER" =~ ^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$ ]]; then
  die "MTPROXY_CONTAINER is not a valid container name base"
fi
case "$ALLOW_INSECURE_HTTP" in
  ""|true|false) : ;;
  *) die "ALLOW_INSECURE_HTTP must be true or false" ;;
esac

# --- agent binary: stage + verify first ------------------------------------
# The uploaded binary may sit in a shared temp dir; copy it into a
# root-only staging file immediately so it cannot be swapped during the
# (potentially minutes-long) apt/Docker installation below.
TMP_BIN=""
STAGED_BIN=""
cleanup() {
  [ -n "$TMP_BIN" ] && rm -f "$TMP_BIN"
  [ -n "$STAGED_BIN" ] && rm -f "$STAGED_BIN"
}
trap cleanup EXIT

find_local_binary() {
  local candidate
  for candidate in \
    "$AGENT_BINARY_PATH" \
    "${MTPA_ORIG_SCRIPT_DIR:-$SCRIPT_DIR}/mtproxy-agent" \
    "${MTPA_ORIG_SCRIPT_DIR:-$SCRIPT_DIR}/mtproxy-agent-linux-${ARCH}" \
    "${SCRIPT_DIR}/mtproxy-agent" \
    "${SCRIPT_DIR}/mtproxy-agent-linux-${ARCH}" \
    "${SCRIPT_DIR}/../node/agent/mtproxy-agent" \
    "${SCRIPT_DIR}/../node/agent/mtproxy-agent-linux-${ARCH}" \
    "./mtproxy-agent" \
    "./mtproxy-agent-linux-${ARCH}"; do
    if [ -n "$candidate" ] && [ -f "$candidate" ]; then
      printf '%s' "$candidate"
      return 0
    fi
  done
  return 1
}

SOURCE_BIN=""
if [ -n "$AGENT_BINARY_PATH" ] && [ ! -f "$AGENT_BINARY_PATH" ]; then
  die "--binary path does not exist: $AGENT_BINARY_PATH"
fi
if SOURCE_BIN="$(find_local_binary)"; then
  check_trusted_file "$SOURCE_BIN" "agent binary"
  log "Using local agent binary: ${SOURCE_BIN}"
elif [ -n "$AGENT_BINARY_URL" ]; then
  case "$AGENT_BINARY_URL" in
    https://*) : ;;
    *) die "AGENT_BINARY_URL must be https:// (the binary runs as a system service)" ;;
  esac
  if [ -z "$AGENT_BINARY_SHA256" ]; then
    warn "AGENT_BINARY_URL without AGENT_BINARY_SHA256: binary authenticity rests on TLS alone."
  fi
  TMP_BIN="$(mktemp)"
  chmod 600 "$TMP_BIN"
  log "Downloading agent binary…"
  # curl may not exist yet on a clean VPS; base-tools step below would
  # install it, but the binary must be staged before that long phase.
  command -v curl >/dev/null 2>&1 || die "curl is required for AGENT_BINARY_URL; install curl or pass --binary"
  curl -fsSL --proto '=https' --proto-redir '=https' "$AGENT_BINARY_URL" -o "$TMP_BIN"
  SOURCE_BIN="$TMP_BIN"
else
  die "no agent binary found. Place mtproxy-agent (or mtproxy-agent-linux-${ARCH}) next to this script, pass --binary PATH, or set AGENT_BINARY_URL. Build it with: cd node/agent && CGO_ENABLED=0 go build -o mtproxy-agent ./cmd/agent"
fi

STAGED_BIN="$(mktemp)"
chmod 700 "$STAGED_BIN"
cat "$SOURCE_BIN" > "$STAGED_BIN"

if [ -n "$AGENT_BINARY_SHA256" ]; then
  [[ "$AGENT_BINARY_SHA256" =~ ^[0-9a-fA-F]{64}$ ]] || die "AGENT_BINARY_SHA256 must be 64 hex characters"
  log "Verifying binary sha256…"
  actual="$(sha256sum "$STAGED_BIN" | awk '{print $1}')"
  expected="$(printf '%s' "$AGENT_BINARY_SHA256" | tr 'A-F' 'a-f')"
  [ "$actual" = "$expected" ] || die "sha256 mismatch for agent binary (expected ${expected}, got ${actual}); refusing to install"
fi
# Prove the staged binary executes on this architecture before any
# system changes (wrong-arch upload fails here, not in systemd).
if ! "$STAGED_BIN" --version >/dev/null 2>&1; then
  die "agent binary does not run on this host (wrong architecture? expected linux-${ARCH})"
fi
log "Agent binary staged and verified ($("$STAGED_BIN" --version))"

# --- base tools --------------------------------------------------------------
if ! command -v curl >/dev/null 2>&1 || [ ! -r /etc/ssl/certs/ca-certificates.crt ]; then
  log "Installing curl/ca-certificates…"
  apt-get update -qq
  DEBIAN_FRONTEND=noninteractive apt-get install -y -qq curl ca-certificates
fi

# --- Docker ------------------------------------------------------------------
if ! command -v docker >/dev/null 2>&1; then
  log "Docker not found — installing from get.docker.com…"
  curl -fsSL https://get.docker.com | sh
fi
systemctl enable --now docker >/dev/null 2>&1 || warn "could not enable docker service automatically"
docker info >/dev/null 2>&1 || warn "docker daemon not responding yet; the agent will report docker_available=false until it is"

# --- install staged binary ---------------------------------------------------
# Atomic replace via a random temp name in the target directory:
# truncating the running executable would fail with ETXTBSY, and a
# predictable temp name in a shared dir invites symlink attacks.
for path in "$AGENT_BIN" "$STATE_DIR" "$ENV_DIR" "$ENV_FILE" "$UNIT_FILE"; do
  if [ -L "$path" ]; then
    die "$path is a symlink; refusing to install through it (remove it and re-run)"
  fi
done
BIN_TMP="$(mktemp "$(dirname "$AGENT_BIN")/.mtproxy-agent.XXXXXX")"
install -m 0755 "$STAGED_BIN" "$BIN_TMP"
mv -f "$BIN_TMP" "$AGENT_BIN"
log "Installed ${AGENT_BIN}"

# --- system user, groups, directories ----------------------------------------
if ! id "$AGENT_USER" >/dev/null 2>&1; then
  useradd --system --no-create-home --shell /usr/sbin/nologin "$AGENT_USER"
  log "Created system user ${AGENT_USER}"
fi
if getent group docker >/dev/null 2>&1; then
  usermod -aG docker "$AGENT_USER"
else
  warn "docker group does not exist yet; add ${AGENT_USER} to it once Docker is installed"
fi

install -d -m 0700 -o "$AGENT_USER" -g "$AGENT_USER" "$STATE_DIR"
if [ -L "${STATE_DIR}/state.json" ]; then
  die "${STATE_DIR}/state.json is a symlink; refusing to follow it"
fi
if [ -f "${STATE_DIR}/state.json" ]; then
  chown "$AGENT_USER:$AGENT_USER" "${STATE_DIR}/state.json"
  chmod 600 "${STATE_DIR}/state.json"
fi
install -d -m 0750 -o root -g "$AGENT_USER" "$ENV_DIR"
# Never touch an existing state.json: identity/key/applied config live there.

# --- environment file (mode 600; token never printed) -------------------------
# Once registered, the one-time token is dropped from the env file.
if [ "$REGISTERED" -eq 1 ]; then
  REGISTRATION_TOKEN=""
fi
ENV_TMP="$(mktemp "${ENV_DIR}/.agent.env.XXXXXX")"
{
  printf 'CENTRAL_URL=%s\n' "$CENTRAL_URL"
  [ -n "$REGISTRATION_TOKEN" ] && printf 'REGISTRATION_TOKEN=%s\n' "$REGISTRATION_TOKEN"
  printf 'STATE_DIR=%s\n' "$STATE_DIR"
  [ -n "$MTPROXY_CONTAINER" ] && printf 'MTPROXY_CONTAINER=%s\n' "$MTPROXY_CONTAINER"
  [ -n "$HEARTBEAT_SECONDS" ] && printf 'HEARTBEAT_SECONDS=%s\n' "$HEARTBEAT_SECONDS"
  [ -n "$ALLOW_INSECURE_HTTP" ] && printf 'ALLOW_INSECURE_HTTP=%s\n' "$ALLOW_INSECURE_HTTP"
} > "$ENV_TMP"
chmod 600 "$ENV_TMP"
mv "$ENV_TMP" "$ENV_FILE"
log "Wrote ${ENV_FILE} (mode 600)"

# --- systemd unit --------------------------------------------------------------
DOCKER_GROUP_LINE=""
if getent group docker >/dev/null 2>&1; then
  DOCKER_GROUP_LINE="SupplementaryGroups=docker"
fi
UNIT_TMP="$(mktemp "$(dirname "$UNIT_FILE")/.mtproxy-agent.service.XXXXXX")"
cat > "$UNIT_TMP" <<EOF
[Unit]
Description=MTProxy node agent
Documentation=https://github.com/telegrammessenger/proxy
After=network-online.target docker.service
Wants=network-online.target

[Service]
Type=simple
User=${AGENT_USER}
${DOCKER_GROUP_LINE}
EnvironmentFile=${ENV_FILE}
ExecStart=${AGENT_BIN}
Restart=on-failure
RestartSec=5
TimeoutStopSec=60
# Hardening. NoNewPrivileges stays on: docker.sock access comes from the
# docker group, not from privilege escalation. ProtectSystem=strict makes
# the filesystem read-only except the state dir and the docker socket.
NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=strict
ReadWritePaths=${STATE_DIR} -/run/docker.sock -/var/run/docker.sock
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictSUIDSGID=true
LockPersonality=true
CapabilityBoundingSet=

[Install]
WantedBy=multi-user.target
EOF
chmod 644 "$UNIT_TMP"
mv "$UNIT_TMP" "$UNIT_FILE"

systemctl daemon-reload
systemctl enable mtproxy-agent >/dev/null 2>&1 || true
# restart (not just start) so re-runs pick up a new binary/env; state is kept.
systemctl restart mtproxy-agent

if ! systemctl is-active --quiet mtproxy-agent; then
  systemctl --no-pager --lines=20 status mtproxy-agent || true
  die "mtproxy-agent service failed to start (see journalctl -u mtproxy-agent)"
fi
log "mtproxy-agent service is running. Central: ${CENTRAL_URL}"

# Wait briefly for first registration so success is honest, then scrub
# the one-time token from agent.env (it must not sit on disk forever).
if [ "$REGISTERED" -eq 0 ]; then
  wait_secs="${AGENT_REGISTER_WAIT:-30}"
  case "$wait_secs" in *[!0-9]*) wait_secs=30 ;; esac
  waited=0
  while [ "$waited" -lt "$wait_secs" ]; do
    if [ -r "${STATE_DIR}/state.json" ] && grep -q '"node_id"[[:space:]]*:[[:space:]]*"[^"]' "${STATE_DIR}/state.json"; then
      REGISTERED=1
      break
    fi
    sleep 2; waited=$((waited + 2))
  done
  if [ "$REGISTERED" -eq 1 ]; then
    log "Agent registered with the central panel."
    SCRUB_TMP="$(mktemp "${ENV_DIR}/.agent.env.XXXXXX")"
    grep -v '^REGISTRATION_TOKEN=' "$ENV_FILE" > "$SCRUB_TMP" || true
    chmod 600 "$SCRUB_TMP"
    mv "$SCRUB_TMP" "$ENV_FILE"
    systemctl restart mtproxy-agent
    log "One-time registration token removed from ${ENV_FILE}."
  else
    warn "Agent installed but NOT registered yet after ${wait_secs}s."
    warn "It keeps retrying with backoff. Check: journalctl -u mtproxy-agent -n 50"
    warn "Common causes: token already used/expired (issue a new one in the panel),"
    warn "central URL unreachable from this node, or clock skew."
  fi
fi
systemctl --no-pager --lines=5 status mtproxy-agent || true
cat <<EOF

Useful commands:
  systemctl status mtproxy-agent     # service status
  journalctl -u mtproxy-agent -f     # live agent logs (JSON)
  journalctl -u mtproxy-agent -n 50  # recent agent logs
  docker ps                          # proxy containers on this node

If registration fails, the log says why (e.g. token already used — issue a
new one in the central panel, update REGISTRATION_TOKEN in ${ENV_FILE},
then: systemctl restart mtproxy-agent).
EOF
