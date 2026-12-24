# MTProxy Panel — Go Backend

Go 1.23 + Gin + PostgreSQL (pgx/v5) + Redis (go-redis/v9) + gorilla/websocket.
Implements `../../docs/en/API_CONTRACT.md` exactly (base `/api/v1`, plus `/health`,
`/ready`, `/ws/monitoring`, `/ws/logs` at the root; health/ready are also
mirrored under `/api/v1`).

Official MTProxy only (`telegrammessenger/proxy`, `dd` links, sponsored TAG
kept, dual IP+domain links). No Telegram notification bot, no FakeTLS/telemt.

## Run

```bash
export DATABASE_URL='postgres://mtproxy:CHANGE_ME@localhost:5432/mtproxy?sslmode=disable'
export REDIS_URL='redis://localhost:6379/0'
export PANEL_USERNAME='admin'
export PANEL_PASSWORD='CHANGE_ME_STRONG'
export PUBLIC_HOST='proxy.example.com'   # legacy: domain or IP
export SERVER_IP='203.0.113.10'          # optional; or set in panel settings
export MTPROXY_PORT=443
export MTPROXY_CONTAINER='mtproxy-pro'
export MTPROXY_TAG=''                    # optional sponsored TAG (32 hex)
export PANEL_ENC_KEY='CHANGE_ME_LONG_RANDOM'  # backup encryption key
export SESSION_TTL_HOURS=12
export BACKUP_DIR='./backups'
export LISTEN_ADDR=':8080'
export COOKIE_SECURE='true'              # set true behind HTTPS

go build -o mtproxy-panel ./cmd/server
./mtproxy-panel
```

Startup: connects to PostgreSQL with retries (fails with a clear error if
unreachable), applies SQL migrations, seeds env settings once, starts the
sampler goroutine, serves HTTP with graceful shutdown on SIGINT/SIGTERM.

The backend must be able to run the `docker` CLI on the host to manage proxy
containers (one `telegrammessenger/proxy` container per port, named
`<MTPROXY_CONTAINER>-<port>`, recreated with exactly the active secret set on
every change; sponsored TAG passed as `TAG` env). If Docker is absent, apply
results honestly report `applied:false` with the real error — never fake success.

## Migrations

SQL files live in `internal/repositories/migrations/` (`0001_init.sql`, …)
and are embedded with `go:embed` — one canonical copy, inside the backend.
The runner tracks applied files in `schema_migrations` and applies pending
ones in transactions at startup. Never edit an already-released migration.

## Notes / conventions

- Env super admin (`PANEL_USERNAME`/`PANEL_PASSWORD`) is virtual (not in DB),
  always `super_admin`, cannot be edited/deleted via the API.
- Sessions: Redis-backed, random token in HttpOnly `mtproxy_session` cookie
  (SameSite=Lax, Secure from `COOKIE_SECURE`); CSRF token per session required
  via `X-CSRF-Token` on mutating cookie requests. If Redis is unreachable at
  startup the panel falls back to in-memory sessions with a loud warning and
  `/ready` reports `redis:false`.
- API tokens: `Authorization: Bearer mtp_…`, shown once, SHA-256 at rest,
  bound by the owner's role/permissions; no CSRF needed.
- Login lockout: 5 failures / 15 min per username+IP, persisted in PostgreSQL.
- Passwords: Argon2id. Backups: JSON export of all tables in a zip with
  SHA-256; optional AES-256-GCM encryption keyed by SHA-256(`PANEL_ENC_KEY`).
  Restore takes a safety backup first and imports transactionally. Auto-backup
  retention never deletes manual/safety backups.
- Quota: `quota_gb <= 0` means unlimited allocation budget. Plan volume `0`
  means an unlimited-volume plan and is refused for finite-quota admins.
  Volumes of subscriptions an admin created count against their quota
  (per secret/user row); deleting frees volume.
- Traffic is metered per instance/port by the official engine, not per user;
  volume/IP-limit/coefficient are recorded plan terms, never fabricated counters.
- Connection test performs a real MTProto obfuscated2 (dd) handshake with the
  subscription secret and verifies the `resPQ` nonce. It has not been
  live-tested against a real MTProxy in the build environment (no Docker);
  verify once on the deployment host.
- Subscription edit `days`: omitted = keep expiry, `0` = no expiry,
  `>0` = expires in that many days from now.

## Test

```bash
go vet ./...
go test ./...
```

Unit tests cover pure logic (links, validation, permission presets/ceilings,
Argon2id roundtrip, quota math, counter deltas, backup encryption, redaction)
and need no PostgreSQL/Redis/Docker.
