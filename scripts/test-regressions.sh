#!/usr/bin/env bash
# Regression tests for the shell scripts, using fake docker/curl/systemctl
# in a temp sandbox. Safe to run anywhere: nothing touches the real
# Docker daemon, systemd, or files outside the temp dir.
#   bash scripts/test-regressions.sh
set -uo pipefail
SRC="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
PASS=0; FAIL=0
ok()   { PASS=$((PASS+1)); echo "ok   - $1"; }
bad()  { FAIL=$((FAIL+1)); echo "FAIL - $1"; }
check() { # check NAME COMMAND...
  local name="$1"; shift
  if "$@" >/dev/null 2>&1; then ok "$name"; else bad "$name"; fi
}

mkdir -p "$TMP/bin" "$TMP/root/scripts"
cp "$SRC"/*.sh "$SRC"/migrate_from_python.py "$TMP/root/scripts/"
export FAKE_LOG="$TMP/calls.log"; : > "$FAKE_LOG"

cat > "$TMP/bin/docker" <<'FAKE'
#!/bin/sh
echo "docker $*" >> "$FAKE_LOG"
case "$1" in
  info) exit 0 ;;
  compose)
    case "$2" in
      version) echo "Docker Compose version v2.0.0" ;;
      exec) [ "${FAKE_PGDUMP_FAIL:-}" = 1 ] && exit 1; echo "-- fake sql dump" ;;
      ps) echo "NAME STATUS" ;;
      up|down|logs|restart|stop) : ;;
    esac
    exit 0 ;;
  ps)
    case "$*" in
      *Status*)
        printf 'mtproxy-official-443\tUp\t0.0.0.0:443->443/tcp\ttelegrammessenger/proxy:latest\tmtproxy.agent=managed\n'
        printf 'mtproxy-official-backup\tUp\t\tnginx:latest\t\n'
        printf 'mtproxy-official\tUp\t\tnginx:latest\t\n'
        printf 'my-mtproxy-official-8443\tUp\t\tnginx:latest\t\n' ;;
      *)
        printf 'mtproxy-official-443\ttelegrammessenger/proxy:latest\tmtproxy.agent=managed\n'
        printf 'mtproxy-official-backup\tnginx:latest\t\n'
        printf 'mtproxy-official\tnginx:latest\t\n'
        printf 'my-mtproxy-official-8443\tnginx:latest\t\n' ;;
    esac
    exit 0 ;;
  stop|rm) exit 0 ;;
  volume) [ "${FAKE_NO_VOLUME:-}" = 1 ] && exit 1; exit 0 ;;
  run)
    [ "${FAKE_TAR_FAIL:-}" = 1 ] && exit 1
    out=""
    for a in "$@"; do case "$a" in *:/out) out="${a%:/out}" ;; esac; done
    [ -n "$out" ] && tar czf "$out/panel-backups.tar.gz" -C "$out" . 2>/dev/null
    exit 0 ;;
  system) echo "VOLUME NAME"; exit 0 ;;
esac
exit 0
FAKE
cat > "$TMP/bin/curl" <<'FAKE'
#!/bin/sh
echo "curl $*" >> "$FAKE_LOG"
echo '{"status":"ok"}'
exit 0
FAKE
cat > "$TMP/bin/systemctl" <<'FAKE'
#!/bin/sh
echo "systemctl $*" >> "$FAKE_LOG"
exit 0
FAKE
cat > "$TMP/bin/sudo" <<'FAKE'
#!/bin/sh
exec "$@"
FAKE
chmod +x "$TMP/bin/"*
export PATH="$TMP/bin:$PATH"

cd "$TMP/root" || exit 1
cat > .env <<'ENV'
PANEL_USERNAME=admin
PANEL_PASSWORD=test-password-123
PANEL_PORT=8080
MTPROXY_PORT=443
MTPROXY_CONTAINER=mtproxy-official
PANEL_ENC_KEY=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
POSTGRES_PASSWORD=0123456789abcdef0123456789abcdef0123456789abcdef
POSTGRES_DB=mtproxy
POSTGRES_USER=mtproxy
LOCAL_NODE_TOKEN=0123456789abcdef0123456789abcdef0123456789abcdef
DOCKER_GID=999
ENV
chmod 600 .env

# 1. uninstall stops ONLY our canonical official container
: > "$FAKE_LOG"
bash scripts/uninstall.sh >/dev/null 2>&1
check "uninstall stops own proxy container" grep -q "docker stop mtproxy-official-443" "$FAKE_LOG"
if grep -qE "docker (stop|rm) (mtproxy-official-backup|mtproxy-official$|my-mtproxy)" "$FAKE_LOG"; then
  bad "uninstall must not touch foreign containers"
else
  ok "uninstall must not touch foreign containers"
fi

# 2. backup with relative destination completes and verifies
bash scripts/backup.sh backups-host/test1 >/dev/null 2>&1
check "backup relative dest: postgres dump" test -s backups-host/test1/postgres.sql.gz
check "backup relative dest: panel tar" test -s backups-host/test1/panel-backups.tar.gz
check "backup env.copy mode 600" test "$(stat -c %a backups-host/test1/env.copy)" = 600
check "backup checksums verify" bash -c "cd backups-host/test1 && sha256sum -c SHA256SUMS"

# 3. backup tar failure is fatal and publishes nothing
FAKE_TAR_FAIL=1 bash scripts/backup.sh backups-host/test2 >/dev/null 2>&1
[ $? -ne 0 ] && ok "backup tar failure exits nonzero" || bad "backup tar failure exits nonzero"
check "failed backup publishes no dump" test ! -e backups-host/test2/postgres.sql.gz

# 4. .env is never sourced: a command-substitution value must not run
printf 'PUBLIC_HOST=$(touch %s/pwned)\n' "$TMP" >> .env
bash scripts/status.sh >/dev/null 2>&1
check "status does not source .env" test ! -e "$TMP/pwned"
grep -v '^PUBLIC_HOST=' .env > .env.tmp && mv .env.tmp .env; chmod 600 .env

# 5. password with $/space/# round-trips through env_set quoting
printf 'new$pass word#1\nnew$pass word#1\n' | bash scripts/mtproxy.sh password >/dev/null 2>&1
check "password with specials stored quoted" grep -qF "PANEL_PASSWORD='new\$pass word#1'" .env
check ".env still mode 600 after env_set" test "$(stat -c %a .env)" = 600

# 6. logs argument validation
bash scripts/logs.sh evil-service >/dev/null 2>&1
[ $? -ne 0 ] && ok "logs rejects unknown service" || bad "logs rejects unknown service"
TAIL=abc bash scripts/logs.sh backend >/dev/null 2>&1
[ $? -ne 0 ] && ok "logs rejects non-numeric TAIL" || bad "logs rejects non-numeric TAIL"

# 7. update aborts when the pre-update backup fails
: > "$FAKE_LOG"
FAKE_PGDUMP_FAIL=1 bash scripts/update.sh >/dev/null 2>&1
[ $? -ne 0 ] && ok "update aborts on backup failure" || bad "update aborts on backup failure"
if grep -q "docker compose up" "$FAKE_LOG"; then
  bad "update must not rebuild after failed backup"
else
  ok "update must not rebuild after failed backup"
fi

# 8. installer refuses placeholder secrets from a copied .env.example
cp .env .env.good
sed -i 's/^PANEL_PASSWORD=.*/PANEL_PASSWORD=CHANGE_ME_PLEASE/' .env
: > "$FAKE_LOG"
bash scripts/install.sh >/dev/null 2>&1
[ $? -ne 0 ] && ok "install refuses placeholder password" || bad "install refuses placeholder password"
if grep -q "docker compose up" "$FAKE_LOG"; then
  bad "install must not start stack with placeholder secrets"
else
  ok "install must not start stack with placeholder secrets"
fi
mv .env.good .env; chmod 600 .env

# 9. migrate output is mode 600 (contains secrets/hashes)
python3 -c "import sqlite3; sqlite3.connect('$TMP/panel.db').close()"
python3 scripts/migrate_from_python.py "$TMP/panel.db" --out "$TMP/migration.sql" >/dev/null 2>&1
check "migrate output mode 600" test "$(stat -c %a "$TMP/migration.sql")" = 600

# 10. agent installer refuses a group/other-writable script (SSH upload
# to a shared temp dir must not be modifiable by local users)
cp "$SRC/install-agent.sh" "$TMP/install-agent.sh"; chmod 777 "$TMP/install-agent.sh"
"$TMP/install-agent.sh" --help >/dev/null 2>&1
[ $? -ne 0 ] && ok "install-agent refuses world-writable script" || bad "install-agent refuses world-writable script"
chmod 755 "$TMP/install-agent.sh"
"$TMP/install-agent.sh" --help >/dev/null 2>&1
[ $? -eq 0 ] && ok "install-agent accepts 755 script" || bad "install-agent accepts 755 script"

echo
echo "passed: $PASS  failed: $FAIL"
[ "$FAIL" -eq 0 ]
