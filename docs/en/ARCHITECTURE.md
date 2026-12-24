# Architecture

Persian version: [../fa/ARCHITECTURE.md](../fa/ARCHITECTURE.md)

## Shape

```
browser ──► frontend (nginx: SPA + /api + /ws proxy) ──► backend (Go API)
                                                              │        │
                                                    postgres:16    redis:7
                                                              │
                                          docker.sock ──► official MTProxy
                                                          container(s), one
                                                          per proxy port
```

One `docker-compose.yml` at the project root runs four services
(postgres, redis, backend, frontend). Only the panel port is published;
PostgreSQL and Redis live on the internal compose network with named
volumes (`pgdata`, `redisdata`, `backups`). The official MTProxy
container(s) are **not** in Compose: the backend creates/recreates them
through the host Docker socket, so they survive panel restarts and updates.

## Components

- **`panel/backend/`** — Go 1.23 + Gin. `cmd/server` wires config (environment
  only), PostgreSQL (pgx/v5) with embedded SQL migrations applied at
  startup, Redis-backed sessions (in-memory fallback with a loud warning
  if Redis is down; `/ready` reports it), the sampler goroutine, and HTTP
  with graceful shutdown. Layers: `handlers` (HTTP + permissions) →
  `services` (Docker engine, backups, settings, sampler, sessions) →
  `repositories` (SQL) / `utils` (links, crypto, quota, validation,
  MTProto probe). API contract: `docs/en/API_CONTRACT.md`.
- **`panel/frontend/`** — React 18 + TypeScript + Vite + Tailwind SPA, 11 pages
  (dashboard, proxies, sponsored, traffic, admins, settings, backups,
  logs/audit, ports, health, account), Persian RTL default / English LTR,
  dark/light, bundled Vazirmatn, Recharts, Lucide icons. nginx serves the
  build, proxies `/api` and `/ws`, sets security headers/CSP and gzip.
  Live data arrives over WebSocket (`/ws/monitoring`, `/ws/logs`) with
  polling fallback in the client hooks.
- **`node/agent/`** — lightweight Go node agent, a separate program
  installed on each proxy node server (not part of the central panel):
  registers with a one-time token + Ed25519 key, sends heartbeats and
  real metrics, applies deployments to the official MTProxy container
  through that node's Docker socket and reports results.
- **`scripts/`** — installer (Docker bootstrap, generated `.env` mode 600,
  health verification, credentials printed once), terminal CLI
  (`mtproxy.sh`) + interactive menu (`menu.sh`), host backup, update,
  status, logs, uninstall, and `migrate_from_python.py` (SQLite → SQL/JSON,
  read-only, dry-run first).
- **`deploy/`** — optional systemd unit for explicit service control;
  Compose `restart: unless-stopped` already survives reboots.

## Lifecycle model

A subscription is a sale plan (proxy title, validity, volume, user count, IP
count, coefficient, port). User count = that many real secrets (rows)
sharing a `group_id`. **Every change reconciles Docker**: for each port,
the backend recreates the official container
(`telegrammessenger/proxy:latest`, named `<MTPROXY_CONTAINER>-<port>`) with
exactly the active, unexpired secret set and the sponsored `TAG` env when
configured; zero active secrets on a port = no container. Suspend, delete,
expiry and user-count reduction therefore revoke access immediately and
really. If Docker is unreachable, apply results report `applied:false`
with the real error — never fake success.

The background sampler (interval configurable, 15–3600 s) records
host/container/per-port traffic (`docker stats` NetIO deltas), enforces
expiry, and runs scheduled backups with retention.

Links: for every secret the API returns `dd` secure + classic links in
**both IP and domain variants** (`link_ip`, `link_domain`), built from the
separate `server_ip` / `public_domain` settings.

## Data model in one paragraph

PostgreSQL tables: `admins` (username, Argon2id `pw_hash`, role,
permissions, `quota_gb`, disabled, last_login), `subscriptions` (name,
secret, expiry, status, plan terms, `group_id`, port, `created_by`),
`settings` (key/value), `audit`, `samples`, `port_samples`, `login_fails`,
`api_tokens` (SHA-256 hashes), `schema_migrations`. The env super-admin
(`PANEL_USERNAME`/`PANEL_PASSWORD`) is virtual — not a DB row — always
`super_admin`, managed via `.env` (`mtproxy password`).

## Security model

Argon2id passwords (migrated PBKDF2 hashes still verify), login lockout
5 fails / 15 min per username+IP (persisted), HttpOnly SameSite=Lax session
cookie (Redis-backed, `COOKIE_SECURE` behind HTTPS), per-session CSRF token
on mutating cookie requests, Bearer API tokens bound by owner permissions
(no CSRF), RBAC with 4 roles / 9 permissions enforced server-side per
route, permission ceiling, audit log for every significant action, log
output redaction. **Docker socket access is host-root-equivalent by
design** — see `SECURITY.md`. No Telegram notification bot, no
FakeTLS/telemt, no HTTP Basic, no TOTP (owner decisions).

## Honest constraints

- Traffic is metered **per instance/port**, not per user; the official
  engine exposes no per-secret counters. Volume/IP/coefficient are plan
  terms, never fabricated counters.
- Max **16 active secrets per port** (official image limit).
- The panel serves HTTP; production HTTPS needs a reverse proxy
  (`mtproxy ssl` does nginx + Let's Encrypt; panel on 8443 when the proxy
  owns 443).
- Docker is required on the server; the backend runs as a non-root user
  that needs the host `docker` group GID (`DOCKER_GID`) for the socket.
