#!/usr/bin/env bash
# MTProxy — interactive control menu.
# Everything the panel can do operationally, without remembering flags.
# Each action delegates to scripts/mtproxy.sh (same code path as the CLI).
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
CLI=(bash scripts/mtproxy.sh)

CYAN='\033[1;36m'; GREEN='\033[1;32m'; YELLOW='\033[1;33m'
RED='\033[1;31m'; DIM='\033[2m'; BOLD='\033[1m'; RESET='\033[0m'

[[ $EUID -eq 0 ]] || { echo -e "${RED}Run this menu as root: sudo MTProxy${RESET}"; exit 1; }
[[ -f .env ]] || { echo -e "${RED}.env not found — run the installer first.${RESET}"; exit 1; }

# ── state used by the header ────────────────────────────────────────────────
env_value() { grep -E "^$1=" .env 2>/dev/null | cut -d= -f2- || true; }

panel_proto() {
  if command -v certbot >/dev/null 2>&1 && certbot certificates 2>/dev/null | grep -q "Certificate Name"; then
    echo https
  else
    echo http
  fi
}

proxy_state() {
  if command -v docker >/dev/null 2>&1; then
    if docker inspect -f '{{.State.Running}}' mtproxy-pro 2>/dev/null | grep -q true; then
      echo running
    else
      echo stopped
    fi
  else
    echo "no docker"
  fi
}

app_version() {
  grep -E '^APP_VERSION' backend/app/config.py 2>/dev/null | cut -d'"' -f2
}

header() {
  clear 2>/dev/null || true
  local host port xport proto pstate ver subcount
  host="$(env_value PUBLIC_HOST)"; port="$(env_value PANEL_PORT)"; port="${port:-3000}"
  xport="$(env_value MTPROXY_PORT)"; xport="${xport:-443}"
  proto="$(panel_proto)"; pstate="$(proxy_state)"; ver="$(app_version)"
  echo -e "${CYAN}╔══════════════════════════════════════════════════════════════╗"
  echo -e "║              ${BOLD}MTProxy${RESET}${CYAN}  ·  control menu                       ║"
  echo -e "╚══════════════════════════════════════════════════════════════╝${RESET}"
  echo -e " ${DIM}Panel${RESET}   ${GREEN}${proto}://${host:-SERVER_IP}:${port}${RESET}"
  echo -e " ${DIM}Proxy${RESET}   ${host:-SERVER_IP}:${xport}  ${DIM}· container ${pstate}${RESET}"
  echo -e " ${DIM}Version${RESET} ${ver:-?}  ${DIM}· data SQLite in the panel-data volume${RESET}"
  echo
}

section() { echo -e "${CYAN}── $1 ${RESET}"; }
it() { printf '  %2s) %-46s %s\n' "$1" "$2" "${3:-}"; }
pause_menu() { echo; read -r -p 'Press Enter to return to the menu… ' _; }
run() { "${CLI[@]}" "$@" || true; }
ask() { local __v="${2:-}"; read -r -p "$1" __in; echo "${__in:-$__v}"; }
confirm() {
  local a; read -r -p "$1 [y/N] " a
  [[ "$a" =~ ^[Yy]$ ]]
}

while true; do
  header
  section "Proxy & customers"
  it 1  "List subscriptions"                    "${DIM}volume · expiry · status${RESET}"
  it 2  "Create a subscription"                 "${DIM}prints the t.me link${RESET}"
  it 3  "Delete a subscription"                 "${DIM}revokes its secret for real${RESET}"
  it 4  "Connection links"
  it 5  "Sponsored TAG (@MTProxyBot)"

  section "Panel & access"
  it 6  "Status & health"
  it 7  "Diagnostics — health-center checks"
  it 8  "Panel access info"                     "${DIM}URL · admin · credentials file${RESET}"
  it 9  "Change the panel port"                 "${DIM}default 3000${RESET}"
  it 10 "Change an admin password"
  it 11 "Public host / domain for links"
  it 12 "HTTPS — issue a certificate"           "${DIM}Let's Encrypt for a domain${RESET}"
  it 13 "HTTPS — status"                        "${DIM}certificate + live check${RESET}"
  it 14 "HTTPS — renew now"
  it 15 "Show .env (secrets masked)"
  it 16 "Firewall — which ports to open"

  section "Maintenance"
  it 17 "Update panel + proxy"
  it 18 "Restart all services"
  it 19 "Restart the proxy container only"
  it 20 "View logs"                             "${DIM}panel or proxy${RESET}"
  it 21 "List backups"
  it 22 "Create a backup now"
  it 23 "Restore a backup"                      "${DIM}safety backup first${RESET}"

  section "Lifecycle"
  it 24 "Uninstall — containers removed, data kept" "${RED}destructive${RESET}"
  it 0  "Exit"
  echo

  read -r -p 'Choose an option: ' choice
  case "${choice:-}" in
    1) run subs ;;
    2) n="$(ask 'Customer name: ')"; d="$(ask 'Validity in days (empty = no expiry): ')"
       if [[ -n "$n" ]]; then run create-sub "$n" ${d:+$d}; fi ;;
    3) run del-sub ;;
    4) run links ;;
    5) t="$(ask 'TAG (32 hex from @MTProxyBot): ')"; if [[ -n "$t" ]]; then run tag "$t"; fi ;;
    6) run status ;;
    7) run diagnostics ;;
    8) run access ;;
    9) p="$(ask 'New panel port (1024-65535) [3000]: ' 3000)"; run port "$p" ;;
    10) run password ;;
    11) h="$(ask 'Public host / domain (empty = keep current): ')"
        if [[ -n "$h" ]]; then run host "$h"; fi ;;
    12) dm="$(ask 'Domain that already points to this server: ')"
        if [[ -n "$dm" ]]; then run ssl "$dm"; fi ;;
    13) run ssl status ;;
    14) run ssl renew ;;
    15) run env ;;
    16) run ports ;;
    17) run update ;;
    18) run restart ;;
    19) if command -v docker >/dev/null 2>&1; then docker restart mtproxy-pro || true; else echo "docker is not installed"; fi ;;
    20) s="$(ask 'Which logs? [panel/proxy] (panel): ' panel)"; run logs "$s" ;;
    21) run backups ;;
    22) run backup ;;
    23) run backups
        bn="$(ask 'Backup name to restore: ')"; if [[ -n "$bn" ]]; then run restore "$bn"; fi ;;
    24) if confirm "Remove the containers? The panel database and backups are kept."; then run uninstall; fi ;;
    0|q|Q) exit 0 ;;
    *) echo -e "${YELLOW}Unknown option: ${choice}${RESET}"; sleep 1 ;;
  esac
  pause_menu
done
