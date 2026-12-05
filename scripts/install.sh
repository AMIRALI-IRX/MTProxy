#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
COMPOSE=(docker compose -f deployment/docker-compose.yml --env-file .env)

if [[ $EUID -ne 0 ]]; then
  echo "ERROR: Run this installer with sudo or as root." >&2
  exit 1
fi

cyan='\033[1;36m'; green='\033[1;32m'; yellow='\033[1;33m'; red='\033[1;31m'; reset='\033[0m'
info() { printf "${cyan}•${reset} %s\n" "$1"; }
ok() { printf "${green}✓${reset} %s\n" "$1"; }
fail() { printf "${red}✗${reset} %s\n" "$1" >&2; exit 1; }

valid_secrets_value() { [[ "$1" =~ ^[0-9a-f]{32}(,[0-9a-f]{32}){0,15}$ ]]; }
get_env_value() { grep -E "^$1=" .env 2>/dev/null | cut -d= -f2-; }
detect_public_host() {
  local ip url
  for url in https://api.ipify.org https://ifconfig.me/ip https://checkip.amazonaws.com; do
    ip="$(curl -fsS --max-time 4 "$url" 2>/dev/null | tr -d '[:space:]' || true)"
    if [[ "$ip" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]]; then printf '%s' "$ip"; return 0; fi
  done
  hostname -I 2>/dev/null | awk '{print $1}'
}
is_private_host() {
  case "$1" in
    10.*|192.168.*|172.16.*|172.17.*|172.18.*|172.19.*|172.2[0-9].*|172.3[0-1].*|127.*|100.6[4-9].*|100.[7-9][0-9].*|100.1[0-1][0-9].*|100.12[0-7].*) return 0 ;;
    *) return 1 ;;
  esac
}
print_links() {
  local host port secrets i=1 item old_ifs="$IFS"
  host="$(get_env_value PUBLIC_HOST)"; port="$(get_env_value MTPROXY_PORT)"; port="${port:-443}"
  secrets="$(get_env_value MTPROXY_SECRET)"
  IFS=','
  for item in $secrets; do
    echo "  Secret $i (secure, recommended): https://t.me/proxy?server=${host}&port=${port}&secret=dd${item}"
    echo "  Secret $i (classic):             https://t.me/proxy?server=${host}&port=${port}&secret=${item}"
    i=$((i+1))
  done
  IFS="$old_ifs"
}
tcp_probe() { timeout 3 bash -c "</dev/tcp/127.0.0.1/$1" 2>/dev/null; }

# --- Standalone bootstrap -------------------------------------------------
# When this script is NOT run from inside the project tree (the usual case
# for the one-line install: curl -fsSL .../scripts/install.sh | sudo bash),
# download the project from GitHub, unpack it into the install directory and
# re-run the installer from there. An existing install (and its .env) in the
# install directory is preserved, so re-running the one-liner upgrades in
# place.
if [[ ! -f "$ROOT/deployment/docker-compose.yml" && -z "${MTPROXY_BOOTSTRAPPED:-}" ]]; then
  REPO_URL="${MTPROXY_REPO_URL:-https://github.com/AMIRALI-IRX/MTProxy}"
  INSTALL_DIR="${MTPROXY_HOME:-/opt/mtproxy}"
  printf "${cyan}•${reset} Standalone install: downloading MTProxy from %s ...\n" "$REPO_URL"
  if ! command -v curl >/dev/null 2>&1 || ! command -v tar >/dev/null 2>&1; then
    apt-get update && apt-get install -y ca-certificates curl tar || fail "curl and tar are required to download the project."
  fi
  TMP_DIR="$(mktemp -d)"
  curl -fsSL --max-time 120 "$REPO_URL/archive/refs/heads/main.tar.gz" -o "$TMP_DIR/mtproxy.tar.gz" \
    || fail "Download failed. Check the server's internet connection and retry."
  mkdir -p "$INSTALL_DIR"
  tar -xzf "$TMP_DIR/mtproxy.tar.gz" -C "$INSTALL_DIR" --strip-components=1 \
    || fail "Could not unpack the downloaded project."
  rm -rf "$TMP_DIR"
  ok "Project downloaded to $INSTALL_DIR"
  export MTPROXY_BOOTSTRAPPED=1
  exec bash "$INSTALL_DIR/scripts/install.sh" "$@"
fi

printf "${cyan}\n╔══════════════════════════════════════════════════════╗\n║             MTProxy — Installer 3.0             ║\n╚══════════════════════════════════════════════════════╝${reset}\n\n"

if ! command -v curl >/dev/null 2>&1 || ! command -v openssl >/dev/null 2>&1; then
  info "Installing required utilities..."
  apt-get update
  apt-get install -y ca-certificates curl openssl
fi

if ! command -v docker >/dev/null 2>&1; then
  info "Installing Docker and Compose..."
  apt-get update
  apt-get install -y ca-certificates curl openssl
  if grep -qi ubuntu /etc/os-release; then
    install -m 0755 -d /etc/apt/keyrings
    curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
    chmod a+r /etc/apt/keyrings/docker.asc
    . /etc/os-release
    echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu ${VERSION_CODENAME} stable" >/etc/apt/sources.list.d/docker.list
    apt-get update
    apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
  else
    apt-get install -y docker.io docker-compose-v2 || apt-get install -y docker.io docker-compose-plugin
  fi
fi

docker compose version >/dev/null || fail "Docker Compose is not available."
if command -v systemctl >/dev/null 2>&1; then systemctl enable --now docker >/dev/null 2>&1 || true; fi
DOCKER_GID="$(stat -c '%g' /var/run/docker.sock 2>/dev/null || getent group docker | cut -d: -f3 || echo 999)"
NEW_CREDS=0

if [[ ! -f .env ]]; then
  info "Creating secure .env configuration..."
  PANEL_USERNAME="admin-$(openssl rand -hex 3)"
  PANEL_PASSWORD="$(openssl rand -hex 20)"
  # The official image requires exactly 16 bytes (32 lowercase hex characters).
  MTPROXY_SECRET="$(openssl rand -hex 16)"
  PUBLIC_HOST_VALUE="$(detect_public_host)"
  [[ -n "$PUBLIC_HOST_VALUE" ]] || PUBLIC_HOST_VALUE="SERVER_IP"
  cat >.env <<ENV
PANEL_USERNAME=$PANEL_USERNAME
PANEL_PASSWORD=$PANEL_PASSWORD
MTPROXY_SECRET=$MTPROXY_SECRET
MTPROXY_TAG=
MTPROXY_PORT=443
PUBLIC_HOST=$PUBLIC_HOST_VALUE
PANEL_BIND=0.0.0.0
PANEL_PORT=8080
DOCKER_GID=$DOCKER_GID
ENV
  chmod 600 .env
  mkdir -p config
  printf 'main	%s	%s
' "$MTPROXY_SECRET" "$(date +%F)" > config/users.tsv
  chmod 600 config/users.tsv
  NEW_CREDS=1
else
  grep -q '^DOCKER_GID=' .env || printf '\nDOCKER_GID=%s\n' "$DOCKER_GID" >> .env
  grep -q '^PANEL_BIND=' .env || printf 'PANEL_BIND=0.0.0.0\n' >> .env
  grep -q '^PUBLIC_HOST=' .env || printf 'PUBLIC_HOST=%s\n' "$(detect_public_host)" >> .env
  CURRENT_SECRET="$(get_env_value MTPROXY_SECRET)"
  if ! valid_secrets_value "$CURRENT_SECRET"; then
    cp .env "backups/env-before-secret-repair-$(date +%Y%m%d-%H%M%S).bak"
    sed -i '/^MTPROXY_SECRET=/d' .env
    printf 'MTPROXY_SECRET=%s\n' "$(openssl rand -hex 16)" >> .env
    echo "WARNING: Replaced an invalid legacy MTProxy secret; the proxy link has changed."
  fi
  chmod 600 .env
fi

valid_env() {
  grep -Eq '^PANEL_USERNAME=.{1,}$' .env &&
  grep -Eq '^PANEL_PASSWORD=.{20,}$' .env &&
  valid_secrets_value "$(get_env_value MTPROXY_SECRET)" &&
  grep -Eq '^PANEL_BIND=(0\.0\.0\.0|127\.0\.0\.1|[0-9A-Za-z:.]+)$' .env &&
  grep -Eq '^PANEL_PORT=[0-9]+$' .env &&
  grep -Eq '^PUBLIC_HOST=.+$' .env
}
valid_env || fail "Invalid .env. Set PANEL_USERNAME, a 20+ character PANEL_PASSWORD, MTPROXY_SECRET, PANEL_BIND, and a numeric PANEL_PORT."

mkdir -p backups
chmod 700 backups
info "Validating Docker Compose configuration..."
"${COMPOSE[@]}" config >/dev/null
info "Building the panel and starting MTProxy..."
"${COMPOSE[@]}" up -d --build
info "Waiting for services to become ready..."
for _ in $(seq 1 30); do
  if docker inspect --format '{{.State.Running}}' mtproxy-pro 2>/dev/null | grep -qx true; then break; fi
  sleep 1
done
"${COMPOSE[@]}" ps

PANEL_PORT_VALUE="$(grep '^PANEL_PORT=' .env | cut -d= -f2-)"
PANEL_BIND_VALUE="$(grep '^PANEL_BIND=' .env | cut -d= -f2-)"
SERVER_IP="$(hostname -I 2>/dev/null | awk '{print $1}')"
[[ -n "$SERVER_IP" ]] || SERVER_IP="SERVER_IP"
PUBLIC_HOST_VALUE="$(get_env_value PUBLIC_HOST)"
[[ -n "$PUBLIC_HOST_VALUE" ]] && SERVER_IP="$PUBLIC_HOST_VALUE"
[[ "$PANEL_BIND_VALUE" == "127.0.0.1" ]] && PANEL_URL="http://127.0.0.1:${PANEL_PORT_VALUE}" || PANEL_URL="http://${SERVER_IP}:${PANEL_PORT_VALUE}"
PANEL_USERNAME="$(grep '^PANEL_USERNAME=' .env | cut -d= -f2-)"
PANEL_PASSWORD="$(grep '^PANEL_PASSWORD=' .env | cut -d= -f2-)"
printf "\n${green}╔══════════════════════════════════════════════════════╗\n║                 PANEL ACCESS DETAILS                 ║\n╠══════════════════════════════════════════════════════╣\n║ Username: %-43s║\n║ Password: %-43s║\n╚══════════════════════════════════════════════════════╝${reset}\n" "$PANEL_USERNAME" "$PANEL_PASSWORD"
printf "${green}Panel URL: ${PANEL_URL}${reset}\n"
echo "Control menu: sudo bash scripts/menu.sh"

cat >/usr/local/bin/MTProxy <<LAUNCHER
#!/usr/bin/env bash
exec bash "$ROOT/scripts/menu.sh" "\$@"
LAUNCHER
chmod 0755 /usr/local/bin/MTProxy

cat >/usr/local/bin/mtproxy-pro <<CLILAUNCHER
#!/usr/bin/env bash
exec bash "$ROOT/scripts/mtproxy.sh" "\$@"
CLILAUNCHER
chmod 0755 /usr/local/bin/mtproxy-pro

cat >/usr/local/bin/mtproxy <<ALIASLAUNCHER
#!/usr/bin/env bash
exec bash "$ROOT/scripts/mtproxy.sh" "\$@"
ALIASLAUNCHER
chmod 0755 /usr/local/bin/mtproxy

if ! docker inspect --format '{{.State.Running}}' mtproxy-pro 2>/dev/null | grep -qx true; then
  docker logs --tail 80 mtproxy-pro 2>&1 || true
  fail "MTProxy is not running. Review the logs with: sudo bash scripts/logs.sh mtproxy"
fi

PANEL_PORT_VALUE="$(grep '^PANEL_PORT=' .env | cut -d= -f2-)"
if ! curl -fsS --max-time 5 "http://127.0.0.1:${PANEL_PORT_VALUE}/health" >/dev/null || ! curl -fsS --max-time 5 "http://127.0.0.1:${PANEL_PORT_VALUE}/ready" | grep -q '"ok":true'; then
  docker logs --tail 80 mtproxy-pro-panel 2>&1 || true
  fail "Panel health check failed. Installation was not marked as complete."
fi
ok "Panel health checks passed."
PROXY_PORT_VALUE="$(get_env_value MTPROXY_PORT)"; PROXY_PORT_VALUE="${PROXY_PORT_VALUE:-443}"
if tcp_probe "$PROXY_PORT_VALUE"; then
  ok "MTProxy port ${PROXY_PORT_VALUE} accepts TCP connections locally."
else
  docker logs --tail 80 mtproxy-pro 2>&1 || true
  fail "MTProxy container is running but port ${PROXY_PORT_VALUE} does not accept local TCP connections."
fi
PUBLIC_HOST_VALUE="$(get_env_value PUBLIC_HOST)"
if is_private_host "$PUBLIC_HOST_VALUE"; then
  echo "WARNING: PUBLIC_HOST (${PUBLIC_HOST_VALUE}) is a private/LAN address; the links below work only on the local network or a VPN."
  echo "For internet users, set PUBLIC_HOST in .env to the server public IP (or a domain pointing to it) and rerun the installer."
fi
printf "\n${green}MTProxy connection links (host: %s):${reset}\n" "$PUBLIC_HOST_VALUE"
print_links
[[ "$NEW_CREDS" == 1 ]] || echo "Existing credentials were preserved and displayed above."

printf "\n${green}Panel URL: ${PANEL_URL}${reset}\n"
if [[ "$PANEL_BIND_VALUE" == "127.0.0.1" ]]; then
  echo "SSH tunnel: ssh -L ${PANEL_PORT_VALUE}:127.0.0.1:${PANEL_PORT_VALUE} root@${SERVER_IP}"
else
  echo "Firewall tip: allow TCP ${PANEL_PORT_VALUE} only from trusted IPs when possible."
fi
echo "Service status: sudo bash scripts/status.sh"
echo "Live logs:     sudo bash scripts/logs.sh"
echo "Control menu:  sudo bash scripts/menu.sh"
echo "Global command: MTProxy"
echo "Note: Subscriptions and customers are managed in the web panel. Terminal management: mtproxy (update, port, password, ssl, backups, restore)."
