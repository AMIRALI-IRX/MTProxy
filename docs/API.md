# API

Base URL: `http://<server>:<panel-port>/api/v1` — versioned REST API.

## Authentication

- Web session cookie (from `POST /login`), or HTTP Basic with a panel admin's credentials
- **API tokens** — a panel-managed admin can mint personal tokens in *My account → API tokens*. Send one as `Authorization: Bearer mtp_…`. The token value is shown once at creation and stored only as a SHA-256 hash; it acts with its owner's role, can be revoked at any time, and its last-used time is recorded. (The `.env` bootstrap account cannot own tokens — it has no database row.)
- Roles: `super_admin`, `admin`, `operator`, `read_only`. Mutating endpoints require admin or above; destructive ones (backup restore, admin deletion) require `super_admin`
- Login is rate-limited by an account lockout (5 failed attempts → 15 minutes)

## Endpoints

| Method | Path | Description |
|---|---|---|
| GET | `/health` | Public health + version |
| GET | `/ready` | Public readiness |
| POST | `/login` · GET `/logout` | Session login/logout |
| GET | `/api/v1/proxy/status` | Proxy + Docker status, traffic totals and rates |
| POST | `/api/v1/proxy/{action}` | `start` / `stop` / `restart` the main proxy |
| GET | `/api/v1/proxy/link` | Connection links for the default port's active secrets |
| GET | `/api/v1/proxy/logs?lines=` | Proxy container logs (redacted) |
| GET | `/api/v1/proxy/logs/stream` | The same logs as server-sent events: an initial tail, then new lines live |
| GET | `/api/v1/subscriptions` | List subscriptions (links, plan, status) |
| POST | `/api/v1/subscriptions` | Create a subscription (group: `users` secrets minted) |
| PUT | `/api/v1/subscriptions/{id}` | Edit the subscription's group (plan, users, port, engine, status) |
| POST | `/api/v1/subscriptions/{id}/{op}` | `suspend` / `reactivate` / `renew` / `delete` — every op re-applies the real proxy containers |
| GET | `/api/v1/subscriptions/{id}/traffic?hours=` | This proxy's own port traffic samples + totals (per-port sampling) |
| GET | `/api/v1/sponsored` | Sponsored-proxy state + @MTProxyBot steps (`?lang=fa`) |
| GET | `/api/v1/traffic/history` | Per-instance traffic samples |
| GET | `/api/v1/traffic/export.csv` | Traffic samples as CSV |
| GET | `/api/v1/host/history` | Host CPU/RAM history samples |
| GET | `/api/v1/ports` | Published ports |
| GET | `/api/v1/health-checks` | Health center checks |
| GET | `/api/v1/admins` · POST `/api/v1/admins` · DELETE `/api/v1/admins/{user}` | Panel admins (super admin only) |
| GET · POST | `/api/v1/admins/me/tokens` | List / mint your API tokens (value returned once, on creation) |
| DELETE | `/api/v1/admins/me/tokens/{id}` | Revoke one of your API tokens |
| GET | `/api/v1/audit?limit=&q=&result=` | Audit log; `q` searches actor/action/target/IP, `result` is `ok`/`denied` |
| GET | `/api/v1/settings` · PUT `/api/v1/settings` | Settings (public host, sponsored TAG, notifications, auto-backup) |
| POST | `/api/v1/notifications/test` | Send a test Telegram notification |
| GET | `/api/v1/backups` · POST `/api/v1/backups` | List / create backups |
| GET | `/api/v1/backups/{name}/download` | Download a backup zip |
| POST | `/api/v1/backups/{name}/restore` | Restore (creates a safety backup first; panel restart required) |

## Semantics worth knowing

- A subscription group with `users = N` holds N real secrets; the official MTProxy image accepts at most 16 secrets per instance
- Every create/edit/suspend/renew/delete recreates the affected proxy container(s) with exactly the currently active secrets — revocation is real. With zero active subscriptions the proxy containers are stopped/removed
- Two engines: `official` (Telegram's MTProxy image, `dd` secure links) and `telemt` (FakeTLS, `ee` links)
- Volume / IP count / coefficient are the sale's recorded plan terms; the official engine does not meter per-user usage, so the API never reports invented per-user counters
