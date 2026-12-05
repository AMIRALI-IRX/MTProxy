#!/usr/bin/env bash
# mtproxy — server-terminal management for MTProxy (panel + proxy).
set -Eeuo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
COMPOSE=(docker compose -f deployment/docker-compose.yml --env-file .env)
PANEL_CONTAINER="mtproxy-pro-panel"

env_get() { grep -E "^$1=" .env 2>/dev/null | cut -d= -f2- || true; }
env_set() { # env_set KEY VALUE — update or append in .env
  local key="$1" val="$2"
  if grep -qE "^${key}=" .env; then
    sed -i "s|^${key}=.*|${key}=${val}|" .env
  else
    echo "${key}=${val}" >> .env
  fi
}
panel_port() { local p; p="$(env_get PANEL_PORT)"; echo "${p:-3000}"; }
api() { # api METHOD PATH [data] — authenticated panel API call
  local method="$1" path="$2" data="${3:-}"
  local args=(-sS -X "$method" -u "$(env_get PANEL_USERNAME):$(env_get PANEL_PASSWORD)")
  [[ -n "$data" ]] && args+=(-H 'Content-Type: application/json' -d "$data")
  curl "${args[@]}" "http://127.0.0.1:$(panel_port)${path}"
}
wait_health() { # wait_health PORT — poll /health up to ~40s
  local port="$1" i
  for i in $(seq 1 20); do
    curl -fsS --max-time 3 "http://127.0.0.1:${port}/health" >/dev/null 2>&1 && return 0
    sleep 2
  done
  return 1
}

cmd_update() { exec bash scripts/update.sh "$@"; }

cmd_port() {
  local new="${1:-}"
  [[ "$new" =~ ^[0-9]+$ ]] && (( new >= 1024 && new <= 65535 )) || {
    echo "Usage: mtproxy port <1024-65535>" >&2; exit 2; }
  local proxy_port; proxy_port="$(env_get MTPROXY_PORT)"; proxy_port="${proxy_port:-8443}"
  [[ "$new" != "$proxy_port" ]] || { echo "ERROR: $new is the proxy port." >&2; exit 1; }
  if ss -tln 2>/dev/null | grep -qE ":${new}\b" && [[ "$new" != "$(panel_port)" ]]; then
    echo "ERROR: port $new is already in use on this server." >&2; exit 1
  fi
  env_set PANEL_PORT "$new"
  echo "Recreating the panel on port $new ..."
  "${COMPOSE[@]}" up -d panel
  if wait_health "$new"; then
    echo "Panel port changed. New panel URL: http://$(env_get PUBLIC_HOST):${new}"
  else
    echo "WARNING: panel did not answer on the new port yet — check: mtproxy logs panel" >&2; exit 1
  fi
}

cmd_password() {
  local user="${1:-$(env_get PANEL_USERNAME)}"
  [[ -n "$user" ]] || { echo "Usage: mtproxy password [username]" >&2; exit 2; }
  local pw1 pw2
  read -r -s -p "New password for '$user' (min 10 chars): " pw1; echo
  read -r -s -p "Repeat the new password: " pw2; echo
  [[ "$pw1" == "$pw2" ]] || { echo "ERROR: passwords do not match." >&2; exit 1; }
  (( ${#pw1} >= 10 )) || { echo "ERROR: password must be at least 10 characters." >&2; exit 1; }
  TARGET_USER="$user" NEWPW="$pw1" docker exec -i \
    -e TARGET_USER -e NEWPW "$PANEL_CONTAINER" python3 - <<'PY'
import os, sqlite3
from app.main import hash_password
db = os.environ.get("PANEL_DB", "/data/panel.db")
conn = sqlite3.connect(db)
h = hash_password(os.environ["NEWPW"])
cur = conn.execute("UPDATE admins SET pw_hash=? WHERE username=?", (h, os.environ["TARGET_USER"]))
if cur.rowcount == 0:
    from datetime import datetime, timezone
    conn.execute(
        "INSERT INTO admins (username, pw_hash, role, created_at) VALUES (?, ?, 'super_admin', ?)",
        (os.environ["TARGET_USER"], h, datetime.now(timezone.utc).isoformat()))
conn.commit()
print("Password updated for", os.environ["TARGET_USER"])
PY
  # Keep the bootstrap credentials in .env in sync (the DB is checked
  # first, but this CLI's own API calls read .env).
  if [[ "$user" == "$(env_get PANEL_USERNAME)" ]]; then env_set PANEL_PASSWORD "$pw1"; fi
  echo "Done. Sign in with the new password."
}

cmd_ssl() {
  local domain="${1:-}"
  case "$domain" in
    status) cmd_ssl_status; return 0 ;;
    renew)  cmd_ssl_renew;  return 0 ;;
    "")
      echo "Usage: mtproxy ssl <domain>   — issue a certificate for <domain>" >&2
      echo "       mtproxy ssl status     — show the certificate and HTTPS health" >&2
      echo "       mtproxy ssl renew      — renew certificates now" >&2
      exit 2 ;;
  esac
  local my_ip; my_ip="$(curl -fsS --max-time 6 https://ifconfig.me 2>/dev/null || true)"
  [[ -n "$my_ip" ]] || my_ip="$(env_get PUBLIC_HOST)"
  local dom_ip; dom_ip="$(getent hosts "$domain" 2>/dev/null | awk '{print $1}' | head -1 || true)"
  if [[ -n "$my_ip" && -n "$dom_ip" && "$dom_ip" != "$my_ip" ]]; then
    echo "ERROR: $domain resolves to $dom_ip, but this server is $my_ip." >&2
    echo "Point the domain's DNS A record to $my_ip first, wait for propagation, then re-run." >&2
    exit 1
  fi
  if ! command -v nginx >/dev/null || ! command -v certbot >/dev/null; then
    echo "Installing nginx + certbot ..."
    apt-get update -qq && apt-get install -y -qq nginx certbot python3-certbot-nginx >/dev/null
  fi
  local port; port="$(panel_port)"
  local conf="/etc/nginx/sites-available/mtproxy-panel"
  cat > "$conf" <<EOF
server {
    listen 80;
    server_name ${domain};
    location / {
        proxy_pass http://127.0.0.1:${port};
        proxy_set_header Host \$host;
        proxy_set_header X-Real-IP \$remote_addr;
        proxy_set_header X-Forwarded-For \$proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto \$scheme;
    }
}
EOF
  ln -sf "$conf" /etc/nginx/sites-enabled/mtproxy-panel
  nginx -t && systemctl reload nginx
  echo "Requesting a Let's Encrypt certificate for $domain ..."
  if ! certbot --nginx -d "$domain" --non-interactive --agree-tos --register-unsafely-without-email --redirect; then
    echo "ERROR: certbot failed. Usual causes: ports 80/443 blocked by the provider firewall, or DNS not propagated yet." >&2
    exit 1
  fi
  systemctl reload nginx || true
  if curl -fsS --max-time 8 "https://${domain}/health" >/dev/null; then
    echo "HTTPS is live: https://${domain} (panel)"
  else
    echo "Certificate installed, but https://${domain}/health did not answer yet — check: mtproxy status" >&2
    exit 1
  fi
}

cmd_ssl_status() {
  local host; host="$(env_get PUBLIC_HOST)"
  echo "── certificate ──"
  if command -v certbot >/dev/null; then
    certbot certificates 2>/dev/null | grep -E "Certificate Name|Domains|Expiry Date" | sed 's/^ */  /' || true
  fi
  if ! command -v certbot >/dev/null || ! certbot certificates 2>/dev/null | grep -q "Certificate Name"; then
    echo "  no Let's Encrypt certificate yet — issue one with: mtproxy ssl <domain>"
  fi
  echo
  echo "── https health ──"
  if [[ -n "$host" ]] && curl -fsS --max-time 6 "https://${host}/health" >/dev/null 2>&1; then
    echo "  live: https://${host}  (panel)"
  else
    echo "  https://${host:-<PUBLIC_HOST is empty>}/health did not answer"
    echo "  check DNS, ports 80/443 and: systemctl status nginx"
  fi
}

cmd_ssl_renew() {
  command -v certbot >/dev/null || { echo "certbot is not installed — nothing to renew." >&2; exit 1; }
  echo "Renewing certificates (only those near expiry are touched) ..."
  certbot renew --quiet --deploy-hook 'systemctl reload nginx' || {
    echo "ERROR: renewal failed — see: mount | grep letsencrypt; journalctl -u certbot" >&2; exit 1; }
  systemctl reload nginx 2>/dev/null || true
  echo "Renewal finished."
  cmd_ssl_status
}

cmd_env() {
  [[ -f .env ]] || { echo "No .env in $PWD — run the installer first." >&2; exit 1; }
  echo "── .env (secrets masked) ──"
  sed -E 's/^(PANEL_PASSWORD|MTPROXY_SECRET|MTPROXY_TAG)=(.{0,4}).*/\1=\2****/' .env
}

cmd_ports() {
  local panel proxy
  panel="$(panel_port)"; proxy="$(env_get MTPROXY_PORT)"; proxy="${proxy:-443}"
  echo "Open these on the provider firewall / cloud security group:"
  echo "  ${panel}/tcp    panel (HTTP)"
  echo "  ${proxy}/tcp    MTProxy — the port your t.me/proxy links carry"
  if command -v nginx >/dev/null 2>&1; then
    echo "  80/tcp      Let's Encrypt + HTTP→HTTPS redirect (nginx)"
    echo "  443/tcp     panel over HTTPS (nginx)"
  fi
  echo
  echo "Listening right now:"
  ss -tln 2>/dev/null | grep -E ":(${panel}|${proxy}|80|443)\b" | awk '{print "  " $4}' || echo "  (none of those are listening yet)"
}

cmd_version() {
  local app; app="$(grep -E '^APP_VERSION' backend/app/config.py | cut -d'"' -f2)"
  echo "MTProxy ${app:-?} · panel port $(panel_port) · proxy port $(env_get MTPROXY_PORT) · $(grep -c . .env 2>/dev/null || echo 0) .env keys"
}

cmd_backups() {
  api GET /api/v1/backups | python3 -c "
import json, sys
d = json.load(sys.stdin)
items = d.get('backups', d if isinstance(d, list) else [])
if not items: print('No backups yet.')
for b in items:
    size = b.get('size')
    print(b.get('name',''), (str(round(size/1024,1)) + ' KB') if isinstance(size, (int,float)) else '', b.get('created_at',''))"
}

cmd_backup() {
  api POST /api/v1/backups | python3 -c "import json,sys; d=json.load(sys.stdin); print('Backup created:', d.get('name','?'))"
}

cmd_restore() {
  local name="${1:-}"
  [[ -n "$name" ]] || { echo "Usage: mtproxy restore <backup-name>  (see: mtproxy backups)" >&2; exit 2; }
  read -r -p "Restore '$name'? A safety backup of the current state is created first. [y/N] " ans
  [[ "$ans" == y || "$ans" == Y ]] || { echo "Cancelled."; exit 0; }
  api POST "/api/v1/backups/${name}/restore"
  echo
  echo "Restarting the panel to apply the restored database ..."
  docker restart "$PANEL_CONTAINER" >/dev/null
  if wait_health "$(panel_port)"; then
    echo "Restore complete. Note: running proxy containers keep their current secrets until the next subscription change applies the restored data."
  else
    echo "WARNING: panel did not come back — check: mtproxy logs panel" >&2; exit 1
  fi
}

cmd_subs() {
  api GET /api/v1/subscriptions | python3 -c "
import json, sys
d = json.load(sys.stdin)
items = d.get('subscriptions', [])
if not items: print('No subscriptions yet. Create one: mtproxy create-sub')
for x in items:
    exp = x.get('expires_at') or 'no expiry'
    print(f\"#{x['id']}  {x['name']}  [{x['status']}]  port {x.get('port') or 'default'}  {x.get('engine','official')}  exp: {exp}\")"
}

cmd_create_sub() {
  local name="${1:-}" days="${2:-}"
  if [[ -z "$name" ]]; then read -r -p 'Customer name: ' name; fi
  [[ -n "$name" ]] || { echo "Usage: mtproxy create-sub <name> [days]" >&2; exit 2; }
  local payload
  if [[ -n "$days" ]]; then payload="{\"name\": \"$name\", \"days\": $days, \"users\": 1, \"active\": true}"
  else payload="{\"name\": \"$name\", \"users\": 1, \"active\": true}"; fi
  api POST /api/v1/subscriptions "$payload" | python3 -c "
import json, sys
d = json.load(sys.stdin)
items = d.get('subscriptions') or ([d['subscription']] if 'subscription' in d else [])
if not items: print('Unexpected response:', d); sys.exit(1)
for x in items:
    print('Created:', x['name'])
    print('Link:   ', x.get('link_secure',''))"
}

cmd_del_sub() {
  local id="${1:-}"
  if [[ -z "$id" ]]; then cmd_subs; read -r -p 'Subscription ID to delete: ' id; fi
  [[ -n "$id" ]] || { echo "Usage: mtproxy del-sub <id>" >&2; exit 2; }
  read -r -p "Delete subscription #$id and revoke its secret? [y/N] " ans
  [[ "$ans" == y || "$ans" == Y ]] || { echo "Cancelled."; exit 0; }
  api POST "/api/v1/subscriptions/${id}/delete" | python3 -c "import json,sys; d=json.load(sys.stdin); print('Deleted. Apply:', d.get('apply',{}).get('detail','done'))"
}

cmd_links() {
  api GET /api/v1/proxy/link | python3 -c "
import json, sys
d = json.load(sys.stdin)
links = d.get('links') or d.get('link_secure') or []
if isinstance(links, str): links = [links]
if not links: print('No active subscriptions on the default port — nothing to link.')
for l in links: print(l)"
}

cmd_tag() {
  local tag="${1:-}"
  [[ "$tag" =~ ^[0-9a-fA-F]{32}$ ]] || { echo "Usage: mtproxy tag <32-hex TAG from @MTProxyBot>" >&2; exit 2; }
  api PUT /api/v1/settings "{\"proxy_tag\": \"$tag\"}" >/dev/null
  echo "Sponsored TAG saved and applied."
}

cmd_host() {
  local host="${1:-}"
  [[ -n "$host" ]] || { echo "Usage: mtproxy host <domain-or-ip>  (links will use this host)" >&2; exit 2; }
  api PUT /api/v1/settings "{\"public_host\": \"$host\"}" >/dev/null
  env_set PUBLIC_HOST "$host"
  echo "Public host set to $host — new links will use it."
}

cmd_access() {
  local host port proto="http"
  host="$(env_get PUBLIC_HOST)"; port="$(panel_port)"
  if command -v certbot >/dev/null 2>&1 && certbot certificates 2>/dev/null | grep -q "Certificate Name"; then
    proto="https"
  fi
  echo "Panel:  ${proto}://${host:-SERVER_IP}:${port}"
  if [[ "$proto" == "https" ]]; then echo "        (HTTP still answers and redirects to HTTPS)"; fi
  echo "Admin:  $(env_get PANEL_USERNAME)"
  echo "Proxy:  $(env_get PUBLIC_HOST):$(env_get MTPROXY_PORT)  (port inside t.me/proxy links)"
  local creds="/var/lib/mtproxy-pro/initial-credentials.txt"
  if [[ -f "$creds" ]]; then echo "--- initial credentials file ($creds):"; cat "$creds"; fi
}

cmd_diagnostics() {
  api GET /api/v1/health-checks | python3 -c "
import json, sys
d = json.load(sys.stdin)
print('Overall:', d.get('overall','?'))
for c in d.get('checks', []):
    print(f\"  [{c.get('status','?')}] {c.get('key','')}: {c.get('detail','')}\")"
}


cmd_status() {
  bash scripts/status.sh
  echo "Panel: http://$(env_get PUBLIC_HOST):$(panel_port)  ·  version: $(curl -fsS --max-time 4 "http://127.0.0.1:$(panel_port)/health" 2>/dev/null | python3 -c 'import json,sys; print(json.load(sys.stdin).get("version","?"))' 2>/dev/null || echo 'unreachable')"
}

usage() {
  cat <<'EOF'
mtproxy — MTProxy management from the server terminal

Panel
  update              Update the panel and proxy to the latest build
  port <number>       Change the panel port (default 3000)
  password [user]     Change a panel admin's password
  ssl <domain>        Get a Let's Encrypt certificate and serve the panel over HTTPS
  ssl status          Show the certificate and check HTTPS health
  ssl renew           Renew certificates now
  host <domain>       Set the public host (domain) used in connection links
  access              Show panel URL + admin + initial credentials file
  env                 Show .env with secrets masked
  ports               Which ports must be open on the firewall
  version             Version + panel/proxy ports
  diagnostics         Run the panel health checks
  menu                Interactive control menu

Proxy & customers
  subs                List subscriptions
  create-sub <name> [days]   Create a subscription (prints its link)
  del-sub <id>        Delete a subscription and revoke its secret
  links               Show current connection links (default port)
  tag <TAG>           Set the sponsored TAG from @MTProxyBot

Data
  backups             List backups
  backup              Create a backup now
  restore <name>      Restore a backup (safety backup first, panel restarts)

Services
  status              Containers + panel health/version
  start | stop | restart
  logs [panel|proxy]  Follow logs
  health              Raw health endpoints

Lifecycle
  install             Run the installer
  uninstall           Remove the containers (data preserved)

Subscriptions and customers are managed in the web panel.
EOF
}

cmd="${1:-help}"; shift || true
case "$cmd" in
  update)    cmd_update "$@" ;;
  port)      cmd_port "$@" ;;
  password)  cmd_password "$@" ;;
  ssl)       cmd_ssl "$@" ;;
  env)       cmd_env ;;
  ports)     cmd_ports ;;
  version)   cmd_version ;;
  backups)   cmd_backups ;;
  backup)    cmd_backup ;;
  restore)   cmd_restore "$@" ;;
  subs)      cmd_subs ;;
  create-sub) cmd_create_sub "$@" ;;
  del-sub)   cmd_del_sub "$@" ;;
  links)     cmd_links ;;
  tag)       cmd_tag "$@" ;;
  host)      cmd_host "$@" ;;
  access)    cmd_access ;;
  diagnostics) cmd_diagnostics ;;
  status)    cmd_status ;;
  start)     "${COMPOSE[@]}" up -d ;;
  stop)      "${COMPOSE[@]}" stop ;;
  restart)   "${COMPOSE[@]}" restart ;;
  logs)      exec bash scripts/logs.sh "${1:-panel}" ;;
  health)
    curl -fsS "http://127.0.0.1:$(panel_port)/health" && echo
    curl -fsS "http://127.0.0.1:$(panel_port)/ready" && echo
    docker inspect --format 'mtproxy running={{.State.Running}}' mtproxy-pro 2>/dev/null || echo "mtproxy container: not present" ;;
  install)   exec bash scripts/install.sh "$@" ;;
  uninstall) exec bash scripts/uninstall.sh ;;
  menu)      exec bash scripts/menu.sh ;;
  help|-h|--help) usage ;;
  *) echo "Unknown command: $cmd" >&2; usage >&2; exit 2 ;;
esac
