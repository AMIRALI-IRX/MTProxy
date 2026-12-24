# Tests

## Backend (Go)

```bash
cd panel/backend
go vet ./...
go test ./...
```

Unit tests (`internal/utils/utils_test.go`,
`internal/handlers/routes_test.go`) cover pure logic and routing: link
building (IP + domain variants), validation, permission presets/ceilings,
Argon2id roundtrip, quota math, traffic counter deltas, backup encryption,
log redaction, and that every contract route is registered. They need **no
PostgreSQL, Redis or Docker**.

## Node agent (Go)

```bash
cd node/agent
go vet ./...
go test ./...
```

## Frontend (React/TypeScript)

```bash
cd panel/frontend
npm ci
npm run typecheck   # tsc -b --noEmit
npm run build       # tsc -b && vite build → dist/
```

There is no frontend unit-test runner yet; typecheck + production build are
the gate (CI runs both). UI behavior is verified against a running backend
(see below).

## Shell scripts + migration tool

```bash
bash -n scripts/*.sh
python3 -m py_compile scripts/migrate_from_python.py
python3 scripts/migrate_from_python.py /path/to/panel.db --dry-run   # counts only
```

## CI

`.github/workflows/ci.yml` runs all of the above on every push/PR:
Go build/vet/test, `npm ci` + typecheck + build, shell syntax check.

## Post-install smoke checks (on the server)

```bash
bash scripts/status.sh
bash scripts/mtproxy.sh health
bash scripts/mtproxy.sh diagnostics
bash scripts/logs.sh backend
docker compose config >/dev/null && echo compose-ok
```

Then in the panel: create a test proxy, copy **both** the IP and domain
links, run its connection test, and open one link in Telegram. What unit
tests cannot prove — real Docker container recreation, a real MTProto
handshake, HTTPS via `mtproxy ssl` — must be verified once on the
deployment host; the docs say so wherever it applies.
