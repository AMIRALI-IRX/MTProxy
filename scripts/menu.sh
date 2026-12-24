#!/usr/bin/env bash
# MTProxy — interactive control menu.
# Full terminal control: proxy & subscriptions, panel, data and services.
# Every item delegates to scripts/mtproxy.sh (no logic duplicated here).
set -Eeuo pipefail

SELF="$(readlink -f "${BASH_SOURCE[0]}")"
ROOT="$(cd "$(dirname "$SELF")/.." && pwd)"
cd "$ROOT"
CLI=(bash scripts/mtproxy.sh)
CYAN='\033[1;36m'; GREEN='\033[1;32m'; YELLOW='\033[1;33m'; RED='\033[1;31m'; DIM='\033[2m'; RESET='\033[0m'

[[ -f .env ]] || { echo -e "${RED}ERROR: .env not found — run the installer first (bash scripts/install.sh).${RESET}"; exit 1; }

env_get() { grep -E "^$1=" .env 2>/dev/null | tail -1 | cut -d= -f2- || true; }

header() {
  clear 2>/dev/null || true
  echo -e "${CYAN}╔══════════════════════════════════════════════════╗"
  echo -e "║              MTProxy — Control Menu              ║"
  echo -e "╚══════════════════════════════════════════════════╝${RESET}"
  local host port
  host="$(env_get PUBLIC_HOST)"; [[ -n "$host" ]] || host="$(env_get SERVER_IP)"
  port="$(env_get PANEL_PORT)"
  echo -e "Panel: ${GREEN}http://${host:-SERVER_IP}:${port:-8080}/${RESET}"
  echo
}
pause_menu() { echo; read -r -p 'Press Enter to return to the menu...' _ || exit 0; }
section() { echo -e "${DIM}── $1 ──${RESET}"; }
it() { printf ' %2s) %s\n' "$1" "$2"; }

while true; do
  header
  section "Proxy & subscriptions"
  it 1  "List subscriptions"
  it 2  "Create subscription — prints IP + domain links"
  it 3  "Delete subscription — revokes the secret"
  it 4  "Connection links (IP + domain)"
  it 5  "Sponsored TAG — from @MTProxyBot"
  section "Panel"
  it 6  "Status & health"
  it 7  "Diagnostics — health-center checks"
  it 8  "Update panel"
  it 9  "Change panel port"
  it 10 "Change admin password"
  it 11 "Get SSL — Let's Encrypt HTTPS (8443 if proxy owns 443)"
  it 12 "Public host — domain or IP for links"
  it 13 "Panel access info"
  section "Data"
  it 14 "List panel backups"
  it 15 "Create panel backup"
  it 16 "Restore panel backup"
  it 17 "Full host backup (database + .env + panel backups)"
  section "Services"
  it 18 "Restart panel services"
  it 19 "View logs"
  it 20 "Uninstall — data preserved"
  it 0  "Exit"
  echo
  read -r -p 'Choose an option: ' choice || exit 0
  case "$choice" in
    1) "${CLI[@]}" subs || true ;;
    2) read -r -p 'Proxy title (optional, empty = auto): ' n; read -r -p 'Validity days (empty = no expiry): ' d
       if [[ -n "$d" ]]; then "${CLI[@]}" create-sub "$n" "$d" || true
       else "${CLI[@]}" create-sub "$n" || true; fi ;;
    3) "${CLI[@]}" del-sub || true ;;
    4) "${CLI[@]}" links || true ;;
    5) read -r -p 'TAG (32 hex, from @MTProxyBot): ' t; [[ -n "$t" ]] && "${CLI[@]}" tag "$t" || true ;;
    6) "${CLI[@]}" status || true ;;
    7) "${CLI[@]}" diagnostics || true ;;
    8) "${CLI[@]}" update || true ;;
    9) read -r -p 'New panel port (1024-65535): ' p; [[ -n "$p" ]] && "${CLI[@]}" port "$p" || true ;;
    10) read -r -p 'Username (empty = env super admin): ' u
        if [[ -n "$u" ]]; then "${CLI[@]}" password "$u" || true; else "${CLI[@]}" password || true; fi ;;
    11) read -r -p 'Domain (must point to this server): ' dm; [[ -n "$dm" ]] && "${CLI[@]}" ssl "$dm" || true ;;
    12) read -r -p 'Public domain or server IP: ' h; [[ -n "$h" ]] && "${CLI[@]}" host "$h" || true ;;
    13) "${CLI[@]}" access || true ;;
    14) "${CLI[@]}" panel-backups || true ;;
    15) "${CLI[@]}" panel-backup || true ;;
    16) "${CLI[@]}" panel-backups || true
        read -r -p 'Backup name to restore: ' bn; [[ -n "$bn" ]] && "${CLI[@]}" restore "$bn" || true ;;
    17) "${CLI[@]}" backup || true ;;
    18) "${CLI[@]}" restart || true ;;
    19) read -r -p 'Which logs? [backend/frontend/postgres/redis, empty = all]: ' s
        if [[ -n "$s" ]]; then "${CLI[@]}" logs "$s" || true; else "${CLI[@]}" logs || true; fi ;;
    20) "${CLI[@]}" uninstall || true ;;
    0) exit 0 ;;
    *) echo -e "${YELLOW}Unknown option.${RESET}" ;;
  esac
  pause_menu
done
