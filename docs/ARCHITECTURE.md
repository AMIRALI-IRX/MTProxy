# Architecture

How MTProxy is put together, and why. (Persian version: ARCHITECTURE.fa.md —
this English document is the current one, covering session control and the
modular package layout.)

## Shape

MTProxy is deliberately a **single deployable service**: one FastAPI
application that serves the REST API and the complete bilingual web panel,
backed by one SQLite database. There is no separate frontend build, no Node
toolchain, and no external service to install — the whole panel runs in one
small Docker container, which keeps it practical on the small VPS servers it
targets.

The code is a **modular package** (`backend/app/`), not a single file:

- `config.py` — environment variables and constants.
- `db.py` — SQLite connection, schema/migrations, settings, the encrypted
  secret store, the audit log.
- `security.py` — Argon2id password hashing, persisted login lockout,
  HMAC-signed sessions with per-admin revocation epochs, RBAC.
- `engines.py` — the Docker lifecycle and both proxy engines (official
  MTProxy and FakeTLS/telemt), link building.
- `notify.py` — Telegram bot notifications and expiry alerts.
- `monitoring.py` — host/container metrics and the sampler thread.
- `backups.py` — backup creation (plain or Fernet-encrypted).
- `schemas.py` — request models.
- `api/` — the HTTP routes, one module per area (pages, proxy, admins,
  subscriptions, platform, backups, system).
- `ui/` — the panel's real asset files (`login.html`, `dashboard.html`,
  `dashboard.css`, `dashboard.js`); `ui.py` assembles them into the single
  self-contained document the panel serves, so the page needs no extra
  requests. Backend Python/FastAPI, frontend HTML/CSS/JS, installer and CLI
  in Bash — each part in the language that fits it.
- `main.py` — assembly only: creates the app, mounts the routers, starts
  the sampler.

## Components

- **Panel container** (`mtproxy-pro-panel`) — FastAPI + the embedded UI.
  Talks to the Docker daemon through the mounted Docker socket to manage
  proxy instances, and reads host metrics from `/proc`.
- **Proxy instances** — one container per published port:
  - *official engine:* `telegrammessenger/proxy`, started with exactly the
    active secrets of that port (plus the sponsored TAG when configured);
  - *FakeTLS engine:* the official `ghcr.io/telemt/telemt` image with a
    per-port config directory under `/var/lib/mtproxy-pro/telemt/<port>/`.
- **Database** — SQLite in the `panel-data` Docker volume (`/data/panel.db`):
  admins, subscriptions (proxies), settings, audit log, traffic
  samples, login-failure records. Schema changes are additive `ALTER TABLE`
  migrations applied at startup; there is no separate migration service.
- **Sampler thread** — periodically samples host metrics and per-instance
  traffic (`docker stats` NetIO), enforces expiry, sends Telegram event
  notifications and expiry warnings, runs scheduled backups with retention
  (automatic backups only — manual backups are never pruned), and raises the
  container-down alert **only while active subscriptions exist**.

## Lifecycle model

The panel is the single authority over proxy containers. Every change that
affects who may connect — create, edit, suspend, reactivate, renew, delete,
TAG change — ends in one operation:
recompute the desired set of active secrets per port/engine and reconcile
the containers with it (create/recreate/remove). With zero active
subscriptions the proxy containers are stopped and removed: idle is a
designed state, not an error, and the health center reports it as such.

Docker Compose manages the permanent panel service; the panel itself manages
the dynamic proxy instances through the Docker CLI. Instance names encode
their port (`mtproxy-pro-p<port>`, `mtproxy-pro-telemt-p<port>`), which is
also how stale instances are detected and cleaned up.

## Data model in one paragraph

An **admin** signs in to the panel (roles: super_admin, admin, operator,
read_only). A **user** is a person in the registry (name, Telegram
ID/username, contact, notes, status) — pure bookkeeping, no credentials. A
**subscription** is a connection: one real proxy secret with a port, an
engine, plan terms (validity, volume, user count, IP count, coefficient)
and an optional assigned user. Suspending a user suspends their
subscriptions through the same reconciliation path, so revocation is real
on the proxy, never just a database flag.

## Security model

- Passwords: Argon2id. Sessions: HMAC-signed tokens carrying a per-admin
  **epoch**; bumping the epoch (password change, "sign out everywhere", or
  an admin revoking another admin's sessions) invalidates all outstanding
  tokens for that account.
- Login lockout (5 failures / 15 minutes per username+IP) is stored in the
  database and survives restarts.
- Secrets at rest: the Telegram bot token and backups (optionally) are
  Fernet-encrypted with a key that lives next to the database (`enc.key`,
  mode 0600) or in `PANEL_ENC_KEY`; the key is never inside a backup.
- The panel needs Docker-socket access to do its job, which is
  root-equivalent on the host. Treat the panel as trusted infrastructure:
  keep it behind a firewall, an SSH tunnel, a VPN, or the built-in
  Let's Encrypt support — do not expose it to the open internet without
  network controls. This trust model is documented rather than hidden
  behind an extra proxy service the project cannot honestly claim to
  restrict further.

## Honest constraints

- The official MTProxy image reports traffic **per instance**, never per
  secret, and exposes no live connection count — the panel shows only what
  the engine can prove. Volume/IP/coefficient are recorded plan terms.
- The official image accepts at most **16 secrets**; the panel states this
  cap instead of pretending otherwise.
- Monitoring refreshes by polling (10 s), not WebSockets — simpler and
  sufficient at this scale.
