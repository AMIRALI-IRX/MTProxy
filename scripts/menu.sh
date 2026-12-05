#!/usr/bin/env bash
# MTProxy — interactive control menu.
# Full terminal control: proxy & customers, panel, data and services.
# Every item delegates to scripts/mtproxy.sh.
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
CLI=(bash scripts/mtproxy.sh)
CYAN='\033[1;36m'; GREEN='\033[1;32m'; YELLOW='\033[1;33m'; RED='\033[1;31m'; DIM='\033[2m'; RESET='\033[0m'

[[ $EUID -eq 0 ]] || { echo -e "${RED}ERROR: run this menu as root (sudo).${RESET}"; exit 1; }
[[ -f .env ]] || { echo -e "${RED}ERROR: .env not found — run the installer first.${RESET}"; exit 1; }

header() {
  clear 2>/dev/null || true
  echo -e "${CYAN}╔══════════════════════════════════════════════════╗"
  echo -e "║              MTProxy — Control Menu              ║"
  echo -e "╚══════════════════════════════════════════════════╝${RESET}"
  local host port
  host="$(grep -E '^PUBLIC_HOST=' .env | cut -d= -f2- || true)"
  port="$(grep -E '^PANEL_PORT=' .env | cut -d= -f2- || true)"
  echo -e "Panel: ${GREEN}http://${host:-SERVER_IP}:${port:-8080}${RESET}"
  echo
}
pause_menu() { echo; read -r -p 'Press Enter to return to the menu...' _; }
section() { echo -e "${DIM}── $1 ──${RESET}"; }
it() { printf ' %2s) %s\n' "$1" "$2"; }

while true; do
  header
  section "Proxy & customers"
  it 1  "List subscriptions"
  it 2  "Create subscription — prints the link"
  it 3  "Delete subscription — revokes the secret"
  it 4  "Connection links"
  it 5  "Sponsored TAG — from @MTProxyBot"
  section "Panel"
  it 6  "Status & health"
  it 7  "Diagnostics — health-center checks"
  it 8  "Update panel"
  it 9  "Change panel port"
  it 10 "Change admin password"
  it 11 "Get SSL — Let's Encrypt HTTPS"
  it 12 "Public host — domain for links"
  it 13 "Panel access info"
  section "Data"
  it 14 "List backups"
  it 15 "Create backup"
  it 16 "Restore backup"
  section "Services"
  it 17 "Restart services"
  it 18 "View logs"
  it 19 "Uninstall — data preserved"
  it 0  "Exit"
  echo
  read -r -p 'Choose an option: ' choice
  case "$choice" in
    1) "${CLI[@]}" subs || true ;;
    2) read -r -p 'Customer name: ' n; read -r -p 'Validity days (empty = no expiry): ' d
       if [[ -n "$n" ]]; then "${CLI[@]}" create-sub "$n" $d || true; fi ;;
    3) "${CLI[@]}" del-sub || true ;;
    4) "${CLI[@]}" links || true ;;
    5) read -r -p 'TAG (32 hex, from @MTProxyBot): ' t; [[ -n "$t" ]] && "${CLI[@]}" tag "$t" || true ;;
    6) "${CLI[@]}" status || true ;;
    7) "${CLI[@]}" diagnostics || true ;;
    8) "${CLI[@]}" update || true ;;
    9) read -r -p 'New panel port (1024-65535): ' p; "${CLI[@]}" port "$p" || true ;;
    10) "${CLI[@]}" password || true ;;
    11) read -r -p 'Domain (must point to this server): ' dm; "${CLI[@]}" ssl "$dm" || true ;;
    12) read -r -p 'Public host / domain: ' h; "${CLI[@]}" host "$h" || true ;;
    13) "${CLI[@]}" access || true ;;
    14) "${CLI[@]}" backups || true ;;
    15) "${CLI[@]}" backup || true ;;
    16) "${CLI[@]}" backups || true
        read -r -p 'Backup name to restore: ' bn; [[ -n "$bn" ]] && "${CLI[@]}" restore "$bn" || true ;;
    17) "${CLI[@]}" restart || true ;;
    18) read -r -p 'Which logs? [panel/proxy] (default panel): ' s; "${CLI[@]}" logs "${s:-panel}" || true ;;
    19) "${CLI[@]}" uninstall || true ;;
    0) exit 0 ;;
    *) echo -e "${YELLOW}Unknown option.${RESET}" ;;
  esac
  pause_menu
done
