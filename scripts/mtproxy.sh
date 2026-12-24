#!/usr/bin/env bash
# mtproxy — terminal CLI for the MTProxy Panel (Go).
# Install as a command:  sudo ln -s "$PWD/scripts/mtproxy.sh" /usr/local/bin/mtproxy
# (the script resolves its own real path, so the symlink works.)
#
# Infrastructure commands talk to Docker Compose directly. Panel commands
# (subs/links/tag/host/diagnostics/panel-backup/restore/…) log in to the
# panel API on 127.0.0.1 with the env super-admin from .env (session cookie
# + CSRF token, exactly like the web UI — HTTP Basic is not accepted).
set -euo pipefail
SELF="$(readlink -f "${BASH_SOURCE[0]}")"
ROOT="$(cd "$(dirname "$SELF")/.." && pwd)"; cd "$ROOT"
DOCKER="docker"; docker info >/dev/null 2>&1 || DOCKER="sudo docker"

# --- .env helpers (parsed, never sourced: values may contain $ or spaces) ---
env_get() { # env_get KEY — last value wins, surrounding quotes stripped
  [ -f .env ] || return 0
  local raw
  raw="$(grep -E "^$1=" .env 2>/dev/null | tail -1 | cut -d= -f2- || true)"
  case "$raw" in
    \'*\') raw="${raw:1:${#raw}-2}" ;;
    \"*\") raw="${raw:1:${#raw}-2}" ;;
  esac
  printf '%s' "$raw"
}
env_set() { # env_set KEY VALUE — atomic update/append, mode 600 preserved
  local key="$1" val="$2"
  case "$val" in
    *$'\n'*|*$'\r'*) echo "ERROR: value for $key contains a newline; refusing to write .env" >&2; return 1 ;;
  esac
  KEY="$key" VAL="$val" python3 - <<'PY'
import os, pathlib, tempfile
p = pathlib.Path(".env")
if p.is_symlink():
    raise SystemExit("ERROR: .env is a symlink; refusing to write secrets through it")
lines = p.read_text().splitlines() if p.exists() else []
key, val = os.environ["KEY"], os.environ["VAL"]
if any(ord(c) < 32 for c in val):
    raise SystemExit(f"ERROR: value for {key} contains control characters")
# Quote values dotenv parsers would mangle ($ interpolation, spaces,
# # comments). Single quotes are literal in dotenv parsers.
if val == "" or all(c.isalnum() or c in "._/@:+-" for c in val):
    rendered = val
elif "'" not in val:
    rendered = "'" + val + "'"
else:
    raise SystemExit(f"ERROR: value for {key} contains a single quote; not supported in .env")
out, done = [], False
for line in lines:
    if line.startswith(key + "="):
        if not done:
            out.append(f"{key}={rendered}"); done = True
        # drop duplicate keys so parsers cannot disagree on the value
    else:
        out.append(line)
if not done:
    out.append(f"{key}={rendered}")
fd, tmp = tempfile.mkstemp(dir=".", prefix=".env.tmp.")
try:
    with os.fdopen(fd, "w") as f:
        f.write("\n".join(out) + "\n")
        f.flush(); os.fsync(f.fileno())
    os.chmod(tmp, 0o600)
    os.replace(tmp, p)
except BaseException:
    try: os.unlink(tmp)
    except OSError: pass
    raise
PY
}
panel_port() { local p; p="$(env_get PANEL_PORT)"; echo "${p:-8080}"; }
need_env() { [ -f .env ] || { echo "ERROR: .env not found — run scripts/install.sh first." >&2; exit 1; }; }
need_python() { command -v python3 >/dev/null || { echo "ERROR: python3 is required for panel API commands." >&2; exit 1; }; }

wait_health() { # wait_health [PORT]
  local port="${1:-$(panel_port)}"
  for _ in $(seq 1 30); do
    curl -fsS --max-time 3 "http://127.0.0.1:${port}/api/v1/health" >/dev/null 2>&1 && return 0
    sleep 2
  done
  return 1
}

# --- Panel API (login once per invocation; cookie jar + CSRF in tmp) --------
API_JAR=""; API_CSRF=""
api_login() {
  [ -n "$API_JAR" ] && return 0
  need_env; need_python
  API_JAR="$(mktemp)"; chmod 600 "$API_JAR"
  trap 'rm -f "$API_JAR"' EXIT
  local body
  body="$(PANEL_USERNAME="$(env_get PANEL_USERNAME)" PANEL_PASSWORD="$(env_get PANEL_PASSWORD)" \
    python3 -c 'import json,os; print(json.dumps({"username":os.environ["PANEL_USERNAME"],"password":os.environ["PANEL_PASSWORD"]}))')"
  local resp
  resp="$(printf '%s' "$body" | curl -sS --max-time 10 -c "$API_JAR" -H 'Content-Type: application/json' \
    --data-binary @- "http://127.0.0.1:$(panel_port)/api/v1/auth/login")" || {
    echo "ERROR: panel API unreachable on 127.0.0.1:$(panel_port) — is the stack up? (mtproxy status)" >&2; exit 1; }
  API_CSRF="$(printf '%s' "$resp" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("csrf_token",""))' 2>/dev/null || true)"
  [ -n "$API_CSRF" ] || { echo "ERROR: panel login failed (check PANEL_USERNAME/PANEL_PASSWORD in .env): $resp" >&2; exit 1; }
}
api() { # api METHOD PATH [json-body] — body on stdout; HTTP >=400 → stderr + exit 1
  api_login
  local method="$1" path="$2" data="${3:-}" tmp code
  tmp="$(mktemp)"
  local args=(-sS --max-time 30 -X "$method" -b "$API_JAR" -H "X-CSRF-Token: $API_CSRF" -o "$tmp" -w '%{http_code}')
  if [ -n "$data" ]; then
    # Body via stdin: argv is world-readable in ps and may hold a password.
    args+=(-H 'Content-Type: application/json' --data-binary @-)
    code="$(printf '%s' "$data" | curl "${args[@]}" "http://127.0.0.1:$(panel_port)${path}")" || { rm -f "$tmp"; echo "ERROR: API request failed: $method $path" >&2; exit 1; }
  else
    code="$(curl "${args[@]}" "http://127.0.0.1:$(panel_port)${path}")" || { rm -f "$tmp"; echo "ERROR: API request failed: $method $path" >&2; exit 1; }
  fi
  if [ "$code" -ge 400 ]; then
    echo "ERROR: $method $path → HTTP $code" >&2; cat "$tmp" >&2; echo >&2; rm -f "$tmp"; exit 1
  fi
  cat "$tmp"; rm -f "$tmp"
}
json_env() { # json_env KEY=VALUE… — JSON object from pairs; values via
  # exported environment only, never argv (ps-visible: may hold a password)
  local pair keys=()
  # shellcheck disable=SC2163 # pair is KEY=VALUE, export sets it
  for pair in "$@"; do export "$pair"; keys+=("${pair%%=*}"); done
  local out
  out="$(python3 -c 'import json,os,sys; print(json.dumps({k: os.environ[k] for k in sys.argv[1:]}))' "${keys[@]}")"
  local k; for k in "${keys[@]}"; do unset "$k"; done
  printf '%s' "$out"
}
urlenc() { NAME="$1" python3 -c 'import os,urllib.parse; print(urllib.parse.quote(os.environ["NAME"], safe=""))'; }

# --- Panel commands ----------------------------------------------------------
cmd_subs() {
  api GET /api/v1/subscriptions | python3 -c "
import json, sys
items = json.load(sys.stdin).get('subscriptions', [])
if not items: print('No subscriptions yet. Create one: mtproxy create-sub [title] [days]')
for x in items:
    exp = (x.get('expires_at') or 'no expiry')[:10]
    print(f\"#{x['id']}  {x['name']}  [{x['status']}]  port {x.get('port')}  exp: {exp}\")"
}

cmd_nodes() {
  api GET /api/v1/nodes | python3 -c "
import json, sys
d = json.load(sys.stdin)
nodes = d.get('nodes') or []
if not nodes: print('No nodes yet.')
for n in nodes:
    cap = (n.get('capacity') or {}).get('max_configs') or 0
    print(f\"#{n['id']}  {n['name']}  [{n.get('status')}]  {n.get('location') or '-'}  proxies {n.get('assigned_proxies',0)}/{cap or '∞'}\")"
}

# Node selection is explicit and mandatory: --node <id>, --auto, or an
# interactive pick from the live node list. There is no silent default.
pick_node() { # echoes "node_id=N" or "auto_select=true"
  local nodes_json
  nodes_json="$(api GET /api/v1/nodes)"
  printf '%s' "$nodes_json" | python3 -c "
import json, sys
nodes = json.load(sys.stdin).get('nodes') or []
print('Select a proxy node:', file=sys.stderr)
for n in nodes:
    cap = (n.get('capacity') or {}).get('max_configs') or 0
    print(f\"  {n['id']}) {n['name']} [{n.get('status')}] {n.get('location') or ''} proxies {n.get('assigned_proxies',0)}/{cap or '∞'}\", file=sys.stderr)
print('  auto) Auto-select the healthiest node', file=sys.stderr)"
  local choice
  read -r -p 'Node id (or auto): ' choice
  if [ "$choice" = "auto" ]; then echo "auto_select=true";
  elif [[ "$choice" =~ ^[0-9]+$ ]]; then echo "node_id=$choice";
  else echo "ERROR: a node must be selected explicitly." >&2; exit 2; fi
}

cmd_create_sub() {
  local name="" days="" node_arg=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --node)
        [[ "${2:-}" =~ ^[0-9]+$ ]] || { echo "ERROR: --node needs a numeric node id (list: mtproxy nodes)" >&2; exit 2; }
        node_arg="node_id=$2"; shift 2 ;;
      --auto) node_arg="auto_select=true"; shift ;;
      --*) echo "ERROR: unknown option $1" >&2; exit 2 ;;
      *) if [ -z "$name" ]; then name="$1";
         elif [ -z "$days" ]; then days="$1";
         else echo "ERROR: unexpected argument $1" >&2; exit 2; fi; shift ;;
    esac
  done
  if [ -z "$name" ] && [ -t 0 ]; then read -r -p 'Proxy title (optional, empty = auto): ' name; fi
  if [ -z "$node_arg" ]; then
    if [ -t 0 ]; then node_arg="$(pick_node)";
    else echo "ERROR: choose a node explicitly: mtproxy create-sub [title] [days] --node <id> | --auto  (list: mtproxy nodes)" >&2; exit 2; fi
  fi
  if [ -n "$days" ]; then
    [[ "$days" =~ ^[0-9]+$ ]] || { echo "ERROR: days must be a number." >&2; exit 2; }
  fi
  local payload
  payload="$(NAME="$name" DAYS="$days" NODE_ARG="$node_arg" python3 -c '
import json, os
body = {"name": os.environ["NAME"], "users": 1, "active": True}
if os.environ["DAYS"]:
    body["days"] = int(os.environ["DAYS"])
key, _, value = os.environ["NODE_ARG"].partition("=")
body[key] = int(value) if key == "node_id" else True
print(json.dumps(body))')"
  api POST /api/v1/subscriptions "$payload" | python3 -c "
import json, sys
d = json.load(sys.stdin)
items = d.get('subscriptions') or []
if not items: print('Unexpected response:', d); sys.exit(1)
for x in items:
    print('Created:', x['name'], f\"(#{x['id']}, port {x.get('port')}, node {x.get('node_name') or x.get('node_id')})\")
    if x.get('link_domain'): print('Link (domain):', x['link_domain'])
    if x.get('link_ip'):     print('Link (IP):    ', x['link_ip'])
    if not x.get('link_domain') and not x.get('link_ip'):
        print('Link:', x.get('link_secure') or '(set the node public IP/domain first)')
apply = d.get('apply') or {}
print('Apply:', apply.get('detail') or ('ok' if apply.get('applied') else 'NOT applied — see panel Health'))"
}

cmd_del_sub() {
  local id="${1:-}"
  if [ -z "$id" ]; then cmd_subs; read -r -p 'Subscription ID to delete: ' id; fi
  [[ "$id" =~ ^[0-9]+$ ]] || { echo "Usage: mtproxy del-sub <id>" >&2; exit 2; }
  read -r -p "Delete subscription #$id and revoke its secret? [y/N] " ans
  [[ "$ans" == y || "$ans" == Y ]] || { echo "Cancelled."; return 0; }
  api POST "/api/v1/subscriptions/${id}/delete" | python3 -c "
import json,sys; d=json.load(sys.stdin)
print('Deleted. Apply:', (d.get('apply') or {}).get('detail','done'))"
}

cmd_links() {
  api GET /api/v1/proxy/links | python3 -c "
import json, sys
d = json.load(sys.stdin)
links = d.get('links') or []
if not links: print('No active subscriptions — nothing to link.')
for l in links:
    print(f\"#{l.get('index')}\")
    if l.get('secure_domain'): print('  domain:', l['secure_domain'])
    if l.get('secure_ip'):     print('  IP:    ', l['secure_ip'])
    if not l.get('secure_domain') and not l.get('secure_ip'):
        print(' ', l.get('secure') or '(set public domain / server IP in Settings first)')"
}

cmd_tag() {
  local tag="${1:-}"
  [[ "$tag" =~ ^[0-9a-fA-F]{32}$ ]] || { echo "Usage: mtproxy tag <32-hex TAG from @MTProxyBot>" >&2; exit 2; }
  api PUT /api/v1/settings "$(json_env "proxy_tag=$tag")" | python3 -c "
import json,sys; d=json.load(sys.stdin)
print('Sponsored TAG saved. Apply:', (d.get('apply') or {}).get('detail','done'))"
}

cmd_host() {
  local host="${1:-}"
  [ -n "$host" ] || { echo "Usage: mtproxy host <domain-or-ip>  (links will use this host)" >&2; exit 2; }
  # Bare domain or IP only: no scheme/port/path/whitespace (it lands in
  # .env and in every proxy link).
  [[ "$host" =~ ^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$ ]] && [[ "$host" != *".."* ]] || {
    echo "ERROR: '$host' is not a bare domain or IP (no scheme, port or path)." >&2; exit 2; }
  need_python
  if HOST="$host" python3 -c 'import ipaddress,os; ipaddress.ip_address(os.environ["HOST"])' 2>/dev/null; then
    api PUT /api/v1/settings "$(json_env "server_ip=$host")" >/dev/null
    env_set SERVER_IP "$host"
    echo "Server IP set to $host — IP-variant links will use it (domain variant unchanged)."
  else
    api PUT /api/v1/settings "$(json_env "public_domain=$host")" >/dev/null
    env_set PUBLIC_HOST "$host"
    echo "Public domain set to $host — domain-variant links will use it (IP variant unchanged)."
  fi
}

cmd_access() {
  need_env
  local host; host="$(env_get PUBLIC_HOST)"; [ -n "$host" ] || host="$(env_get SERVER_IP)"
  echo "Panel:  http://${host:-SERVER_IP}:$(panel_port)/"
  echo "Admin:  $(env_get PANEL_USERNAME)  (password: in $ROOT/.env, mode 600 — not printed here)"
  echo "CLI:    mtproxy menu | status | subs | links | diagnostics"
}

cmd_diagnostics() {
  api GET /api/v1/health-checks | python3 -c "
import json, sys
d = json.load(sys.stdin)
print('Overall:', d.get('overall','?'), ' version:', d.get('version','?'))
for c in d.get('checks', []):
    print(f\"  [{c.get('status','?')}] {c.get('key','')}: {c.get('detail','')}\")"
}

cmd_panel_backups() {
  api GET /api/v1/backups | python3 -c "
import json, sys
items = json.load(sys.stdin).get('backups', [])
if not items: print('No panel backups yet. Create one: mtproxy panel-backup')
for b in items:
    size = b.get('size')
    kb = f\"{round(size/1024,1)} KB\" if isinstance(size,(int,float)) else ''
    print(b.get('name',''), kb, 'encrypted' if b.get('encrypted') else '', str(b.get('created_at',''))[:19])"
}

cmd_panel_backup() {
  api POST /api/v1/backups | python3 -c "
import json,sys; d=json.load(sys.stdin)
print('Panel backup created:', d.get('name','?'), '(sha256:', (d.get('sha256') or '')[:16] + '…)')"
}

cmd_restore() {
  local name="${1:-}"
  [ -n "$name" ] || { echo "Usage: mtproxy restore <backup-name>  (see: mtproxy panel-backups)" >&2; exit 2; }
  need_python
  read -r -p "Restore panel backup '$name'? A safety backup of the current state is created first. [y/N] " ans
  [[ "$ans" == y || "$ans" == Y ]] || { echo "Cancelled."; return 0; }
  api POST "/api/v1/backups/$(urlenc "$name")/restore" | python3 -c "
import json,sys; d=json.load(sys.stdin); print(d.get('detail') or 'Restored.')"
  echo "Reconciling proxy containers with the restored data…"
  api POST /api/v1/proxy/start | python3 -c "
import json,sys; d=json.load(sys.stdin)
print('Proxy apply:', d.get('message') or ('ok' if d.get('ok') else 'NOT applied — check panel Health'))" || true
  echo "Note: sign in again if your session was revoked by the restore."
}

cmd_port() {
  need_env; need_python
  local new="${1:-}"
  [[ "$new" =~ ^[0-9]+$ ]] && (( new >= 1024 && new <= 65535 )) || {
    echo "Usage: mtproxy port <1024-65535>" >&2; exit 2; }
  local proxy_port; proxy_port="$(env_get MTPROXY_PORT)"; proxy_port="${proxy_port:-443}"
  [ "$new" != "$proxy_port" ] || { echo "ERROR: $new is the proxy port." >&2; exit 1; }
  if command -v ss >/dev/null && ss -tln 2>/dev/null | grep -qE ":${new}\b" && [ "$new" != "$(panel_port)" ]; then
    echo "ERROR: port $new is already in use on this server." >&2; exit 1
  fi
  local old_port; old_port="$(panel_port)"
  env_set PANEL_PORT "$new"
  echo "Recreating the panel frontend on port $new …"
  if $DOCKER compose up -d frontend && wait_health "$new"; then
    echo "Panel port changed. New panel URL: http://$(env_get PUBLIC_HOST):${new}/"
  else
    echo "WARNING: panel did not answer on the new port; rolling back to $old_port" >&2
    env_set PANEL_PORT "$old_port"
    $DOCKER compose up -d frontend || true
    exit 1
  fi
}

cmd_password() {
  need_env; need_python
  local user="${1:-$(env_get PANEL_USERNAME)}" pw1 pw2
  [ -n "$user" ] || { echo "Usage: mtproxy password [username]" >&2; exit 2; }
  read -r -s -p "New password for '$user' (min 8 chars): " pw1; echo
  read -r -s -p "Repeat the new password: " pw2; echo
  [ "$pw1" = "$pw2" ] || { echo "ERROR: passwords do not match." >&2; exit 1; }
  (( ${#pw1} >= 8 )) || { echo "ERROR: password must be at least 8 characters." >&2; exit 1; }
  case "$pw1" in
    *"'"*) echo "ERROR: password must not contain a single quote (.env limitation)." >&2; exit 1 ;;
  esac
  if [ "$user" = "$(env_get PANEL_USERNAME)" ]; then
    # Env-managed super admin: the password lives in .env, not the database.
    local old_pw; old_pw="$(env_get PANEL_PASSWORD)"
    env_set PANEL_PASSWORD "$pw1"
    echo "Recreating the backend with the new password…"
    if ! $DOCKER compose up -d backend || ! wait_health; then
      echo "WARNING: panel did not come back; rolling .env back to the old password" >&2
      env_set PANEL_PASSWORD "$old_pw"
      $DOCKER compose up -d backend || true
      exit 1
    fi
    echo "Done. Sign in with the new password (existing sessions keep working until they expire)."
  else
    api PUT "/api/v1/admins/$(urlenc "$user")" "$(json_env "password=$pw1")" >/dev/null
    echo "Password updated for DB admin '$user'."
  fi
}

cmd_ssl() {
  need_env; need_python
  local domain="${1:-}"
  [ -n "$domain" ] || { echo "Usage: mtproxy ssl <domain>  (the domain must point to this server)" >&2; exit 2; }
  # Domain is interpolated into nginx config, certbot args and cert
  # paths: strict FQDN only, no injection surface.
  [[ "$domain" =~ ^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$ ]] || {
    echo "ERROR: '$domain' is not a valid domain name." >&2; exit 2; }
  [ "$(id -u)" -eq 0 ] || { echo "ERROR: run as root (sudo mtproxy ssl $domain)." >&2; exit 1; }
  local my_ip dom_ip
  my_ip="$(env_get SERVER_IP)"; [ -n "$my_ip" ] || my_ip="$(curl -fsS --max-time 6 https://api.ipify.org 2>/dev/null || true)"
  dom_ip="$(getent hosts "$domain" 2>/dev/null | awk '{print $1}' | head -1 || true)"
  if [ -n "$my_ip" ] && [ -n "$dom_ip" ] && [ "$dom_ip" != "$my_ip" ]; then
    echo "ERROR: $domain resolves to $dom_ip, but this server is $my_ip." >&2
    echo "Point the domain's DNS A record to $my_ip first, wait for propagation, then re-run." >&2
    exit 1
  fi
  if ! command -v nginx >/dev/null || ! command -v certbot >/dev/null; then
    echo "Installing nginx + certbot …"
    apt-get update -qq && apt-get install -y -qq nginx certbot python3-certbot-nginx
  fi
  # The official MTProxy usually owns 443, so the panel gets HTTPS on 8443
  # when 443 is the proxy port; otherwise standard 443.
  local proxy_port https_port
  proxy_port="$(env_get MTPROXY_PORT)"; proxy_port="${proxy_port:-443}"
  if [ "$proxy_port" = "443" ]; then https_port=8443; else https_port=443; fi
  local port; port="$(panel_port)"
  local conf=/etc/nginx/sites-available/mtproxy-panel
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
  echo "Requesting a Let's Encrypt certificate for $domain …"
  if ! certbot certonly --nginx -d "$domain" --non-interactive --agree-tos --register-unsafely-without-email; then
    echo "ERROR: certbot failed. Usual causes: port 80 blocked by the provider firewall, or DNS not propagated yet." >&2
    exit 1
  fi
  cat > "$conf" <<EOF
server {
    listen 80;
    server_name ${domain};
    location / { return 301 https://\$host:${https_port}\$request_uri; }
}
server {
    listen ${https_port} ssl;
    server_name ${domain};
    ssl_certificate /etc/letsencrypt/live/${domain}/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/${domain}/privkey.pem;
    location / {
        proxy_pass http://127.0.0.1:${port};
        proxy_set_header Host \$host;
        proxy_set_header X-Real-IP \$remote_addr;
        proxy_set_header X-Forwarded-For \$proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
        proxy_http_version 1.1;
        proxy_set_header Upgrade \$http_upgrade;
        proxy_set_header Connection "upgrade";
    }
}
EOF
  nginx -t && systemctl reload nginx
  # Panel is now behind HTTPS: secure cookies + localhost-only direct port.
  local old_cookie old_bind
  old_cookie="$(env_get COOKIE_SECURE)"; old_bind="$(env_get PANEL_BIND)"
  env_set COOKIE_SECURE true
  env_set PANEL_BIND 127.0.0.1
  if ! $DOCKER compose up -d backend frontend || ! wait_health; then
    echo "WARNING: panel did not come back; rolling .env cookie/bind settings back" >&2
    env_set COOKIE_SECURE "${old_cookie:-false}"
    env_set PANEL_BIND "${old_bind:-0.0.0.0}"
    $DOCKER compose up -d backend frontend || true
    exit 1
  fi
  if curl -fsS --max-time 8 "https://${domain}:${https_port}/api/v1/health" >/dev/null; then
    echo "HTTPS is live: https://${domain}:${https_port} (panel)"
    [ "$https_port" = "8443" ] && echo "Note: port 443 stays with the MTProxy itself, so the panel uses 8443. Open 8443/tcp in your firewall."
  else
    echo "Certificate installed, but https://${domain}:${https_port}/api/v1/health did not answer yet — check: mtproxy status" >&2
    exit 1
  fi
}

usage() {
  cat <<'EOF'
mtproxy — MTProxy Panel CLI

Proxy & subscriptions (panel API)
  subs                      list subscriptions
  nodes                     list proxy nodes (status, location, capacity)
  create-sub [title] [days] --node <id>|--auto
                            create a subscription on an explicitly chosen node
  del-sub <id>              delete a subscription and revoke its secret
  links                     current connection links (IP + domain variants)
  tag <TAG>                 set the sponsored TAG from @MTProxyBot

Panel
  menu                      interactive control menu
  status                    services, proxy containers, panel health
  diagnostics               health-center checks
  access                    panel URL + admin username
  host <domain-or-ip>       set public domain / server IP used in links
  port <1024-65535>         change the panel port
  password [username]       change an admin password (env admin via .env)
  ssl <domain>              Let's Encrypt HTTPS for the panel (8443 if proxy owns 443)
  health                    panel API health + readiness (db/redis)

Data
  panel-backups             list in-panel backups
  panel-backup              create an in-panel backup now
  restore <name>            restore an in-panel backup (safety backup first)
  backup                    full host backup to ./backups-host/<timestamp>/
  backups                   list host backups

Services / lifecycle
  start | stop | restart    panel stack (proxy containers keep running on stop)
  logs [service]            follow logs (backend|frontend|postgres|redis)
  update                    backup + pull/rebuild + restart + verify
  install                   run the installer
  uninstall [--purge]
  help                      this text
EOF
}

case "${1:-help}" in
  menu)        exec bash "$ROOT/scripts/menu.sh" ;;
  subs)        cmd_subs ;;
  nodes)       cmd_nodes ;;
  create-sub)  shift; cmd_create_sub "$@" ;;
  del-sub)     shift; cmd_del_sub "$@" ;;
  links)       cmd_links ;;
  tag)         shift; cmd_tag "$@" ;;
  host)        shift; cmd_host "$@" ;;
  access)      cmd_access ;;
  diagnostics) cmd_diagnostics ;;
  port)        shift; cmd_port "$@" ;;
  password)    shift; cmd_password "$@" ;;
  ssl)         shift; cmd_ssl "$@" ;;
  panel-backups) cmd_panel_backups ;;
  panel-backup)  cmd_panel_backup ;;
  restore)     shift; cmd_restore "$@" ;;
  status)    exec "$ROOT/scripts/status.sh" ;;
  start)     $DOCKER compose up -d ;;
  stop)      $DOCKER compose stop ;;
  restart)   $DOCKER compose restart backend frontend ;;
  logs)      shift; exec "$ROOT/scripts/logs.sh" "$@" ;;
  backup)    exec "$ROOT/scripts/backup.sh" ;;
  backups)   ls -1dt "$ROOT"/backups-host/*/ 2>/dev/null || echo "No host backups yet (mtproxy backup). Panel backups: mtproxy panel-backups." ;;
  health)
    echo -n "health: "; curl -fsS --max-time 3 "http://127.0.0.1:$(panel_port)/api/v1/health" || echo "FAIL"
    echo; echo -n "ready : "; curl -fsS --max-time 3 "http://127.0.0.1:$(panel_port)/api/v1/ready" || echo "FAIL"
    echo ;;
  update)    exec "$ROOT/scripts/update.sh" ;;
  install)   exec "$ROOT/scripts/install.sh" ;;
  uninstall) shift; exec "$ROOT/scripts/uninstall.sh" "$@" ;;
  help|-h|--help) usage ;;
  *) echo "Unknown command: $1" >&2; usage >&2; exit 2 ;;
esac
