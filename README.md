# MTProxy — Free, Open-Source Management Panel for Telegram Proxies

[![Version](https://img.shields.io/badge/version-0.0.1-blue)](#) [![License: MIT](https://img.shields.io/badge/license-MIT-green)](LICENSE) [![Python](https://img.shields.io/badge/python-3.12-blue)](#) [![Docker](https://img.shields.io/badge/docker-required-blue)](#)

A hardened, bilingual (فارسی / English) web panel for running Telegram's official MTProxy in Docker — create a proxy, hand someone a Telegram link, and manage everything from one clean console.

**Completely free and open source (MIT).** There are no payments, no premium plans, no feature locks, no ads and no telemetry in this project — every management and monitoring feature is available to everyone. You only pay for your own server, domain and hosting, as with any self-hosted software.

## Features

- **Live server monitoring** — MTProxy status, Docker engine, container CPU & memory with real gauges, refreshed automatically every 10 seconds; uniform, equal-size stat cards at every screen width.
- **Create proxy with a sale plan** — customer name, volume (GB), validity (preset chips or any custom number of days), **user count** (that many real secrets/links are minted — this is how many users can connect), IP count and coefficient, all recorded on the subscription.
- **Per-proxy Edit** — change name, port, volume, validity, IP count, coefficient or user count for the whole user group at once; raising the user count mints new secrets, lowering it revokes the extras, and the container is recreated with exactly the resulting set.
- **Real revocation** — suspend, expiry and delete recreate the MTProxy container without that secret. Nothing is panel-only.
- **Two engines per sale** — Telegram's official MTProxy (secure `dd` links) or FakeTLS via the official telemt image (`ee` links behind a masquerade domain), chosen per subscription.
- **My account** — every admin can change their own username and password from inside the panel; both changes require the current password.
- **Session control** — login lockout is persisted in the database (it survives restarts), sessions can be revoked per admin ("sign out everywhere"), changing a password revokes existing sessions, and the session cookie is marked Secure automatically when the panel is served over HTTPS.
- **API tokens** — every panel admin can mint personal tokens for scripts and automation (My account → API tokens): shown once, stored only as a hash, revocable, and bound by the owner's own role when used as `Authorization: Bearer …`.
- **Per-proxy traffic** — each published port is sampled separately, and every proxy's row opens its own traffic detail: download/upload rate chart and 24-hour totals for that proxy alone.
- **Live log streaming** — the service-log tab streams the proxy container's logs in real time (server-sent events) alongside the classic fetch view, with text search over what you see.
- **Sponsored proxy** — guided @MTProxyBot TAG registration; saving a TAG recreates the container with it.
- **Domain support** — point a DNS A record at the server and set the public host; all Telegram links are issued with your domain instead of the IP.
- **Panel admins & security** — multiple admins with roles (RBAC), Argon2id password hashing, login lockout, full audit log.
- **Traffic history, backups, notifications** — per-instance traffic sampling with CSV export, one-click database backups with SHA-256 (optionally **encrypted at rest** with the panel's own key, which never leaves the server), automatic backups whose retention never deletes manually created ones, and a real Telegram bot: event notifications (subscription created/suspended/renewed/deleted, backups, expiry warnings), a live bot-connection check and chat-ID detection in Settings.
- **Health center & scheduled backups** — on-demand system checks (database, Docker, container, port, instances, disk, backups) reported in the panel's own language, and automatic scheduled database backups with retention.
- **Interface** — Persian (RTL) / English (LTR), dark & light themes, embedded Vazirmatn typography, no external assets; refreshed color design — richer surfaces, gradient primary actions, soft depth — in both themes.

> **Honest limits:** the official MTProxy engine meters traffic per instance, not per user, and cannot attribute connections to individual secrets — so this panel never fabricates per-user traffic counters, and the IP count is the plan's recorded allowance rather than a protocol-level cap. Expiry, suspension and user revocation are fully enforced, because those are controlled by which secrets the container runs with.


## Preview

<p align="center">
  <img src="docs/screenshots/panel.png" alt="MTProxy — high-performance Telegram proxy">
</p>

## Install on Ubuntu/Debian

**One-line install** — the script downloads the project from GitHub by itself, installs Docker when needed, generates credentials on first install, starts everything, and verifies the panel health endpoints and the proxy port before reporting success:

```bash
curl -fsSL https://raw.githubusercontent.com/AMIRALI-IRX/MTProxy/main/scripts/install.sh | sudo bash
```

The project lands in `/opt/mtproxy` (override with `MTPROXY_HOME`). Re-running the same command later upgrades in place — your `.env`, credentials and data are preserved.

**Manual install** from a release archive:

```bash
unzip MTProxy-v0.0.1.zip
cd mtproxy
sudo bash scripts/install.sh
```

The installer installs Docker when needed, generates credentials only on first install, protects `.env` with mode `600`, starts both containers, and verifies the panel health endpoints before reporting success.

The installer generates the MTProxy secret in the official Docker format: exactly 16 bytes represented as 32 lowercase hexadecimal characters. If it finds an invalid legacy secret, it backs up `.env`, generates a valid replacement, and reports that existing proxy links must be regenerated.

## Open the panel through the server IP

The default configuration publishes the panel on all server interfaces:

```text
http://SERVER_IP:8080
```

The installer prints the detected URL and generated credentials at the end. Replace `SERVER_IP` with the public or private IP reachable from your browser. Open TCP port `8080` in the server firewall only for trusted source IPs.

To use a different port or binding, edit `.env`:

```dotenv
PANEL_BIND=0.0.0.0
PANEL_PORT=8080
```

For SSH-tunnel-only access, set `PANEL_BIND=127.0.0.1` and run:

```bash
ssh -L 8080:127.0.0.1:8080 root@SERVER_IP
```

Then open `http://127.0.0.1:8080` in your local browser.


> **Deployment note (FakeTLS):** the panel writes per-port telemt configs under `/var/lib/mtproxy-pro/telemt/` on the host (mounted into the panel container). Make sure that directory is owned by the panel user: `sudo chown -R 10001:10001 /var/lib/mtproxy-pro/telemt`.

## Daily operations

Everything is managed from the terminal with one command (also installed globally as `MTProxy`):

```bash
mtproxy status              # containers + panel version/health
mtproxy update              # update panel + proxy to the latest build
mtproxy port 9090           # change the panel port
mtproxy password            # change a panel admin's password
mtproxy ssl proxy.example.com   # Let's Encrypt HTTPS for the panel
mtproxy backups             # list backups
mtproxy backup              # create a backup now
mtproxy restore <name>      # restore a backup (safety backup first)
mtproxy logs panel          # follow panel logs (or: logs proxy)
mtproxy menu                # interactive control menu
mtproxy uninstall           # remove containers (data preserved)

(The legacy command name `mtproxy-pro` remains installed as an alias.)
```

Subscriptions and customers are managed in the web panel, not the terminal.

## Documentation

- [Installation](INSTALLATION.md) · [به فارسی](docs/INSTALLATION.fa.md)
- [Upgrading](UPGRADE.md) · [به فارسی](docs/UPGRADE.fa.md)
- [API reference](API.md) · [به فارسی](docs/API.fa.md)
- [Backup & restore](BACKUP_RESTORE.md) · [به فارسی](docs/BACKUP_RESTORE.fa.md)
- [Troubleshooting](TROUBLESHOOTING.md) · [به فارسی](docs/TROUBLESHOOTING.fa.md)
- [Security](SECURITY.md) · [Security audit](SECURITY_AUDIT.md) · [Architecture](docs/ARCHITECTURE.md) · [به فارسی](docs/ARCHITECTURE.fa.md)
- [Contributing](CONTRIBUTING.md) · [Code of conduct](CODE_OF_CONDUCT.md)

## Connection links and the public host

Every link is built from `PUBLIC_HOST` in `.env` — the server's **public** IP or a domain pointing to it. The installer auto-detects the public IP from external check services and falls back to the first local address with a warning when the result is a private/LAN address (in that case links only work on the local network or a VPN). Earlier releases built links from `hostname -I`, which produced unusable links on most cloud servers. Fix a wrong host any time from the Settings page, with `mtproxy host`, or by editing `PUBLIC_HOST` in `.env` and recreating the panel.

Two link flavours are generated per secret:

- **Secure (recommended)** — the secret is prefixed with `dd`, which enables randomized padding on the client and makes the traffic harder to fingerprint. The server secret itself is unchanged.
- **Classic** — the plain 32-hex secret, kept for compatibility.

**FakeTLS (`ee`) links belong to the telemt engine:** the official `telegrammessenger/proxy` image does not implement FakeTLS masquerading, so `ee` links are issued only for subscriptions whose engine is **FakeTLS (telemt)** — the panel runs the official telemt image per port and builds the `ee<secret><hex(domain)>` link from the chosen TLS domain.

The web panel shows all links (after login, "Connection links" section) and the installer prints them after verifying the proxy port actually accepts TCP connections — install success is no longer declared on container state alone.

## Proxy users (multiple secrets)

A subscription can mint **several secrets at once** — the user count on the sale plan. Each secret is a separate user with their own link: hand each person their own, and removing one user (lower the count in Edit, or suspend/delete the subscription) recreates the container with exactly the remaining secrets, so that link stops working immediately. The official image accepts **up to 16 secrets in total**; the panel states that cap honestly instead of pretending unlimited users.

There is still no per-user traffic accounting or quota — the official MTProxy cannot report or enforce those. Volume and validity are the sale plan's recorded terms; expiry and suspension are enforced for real.

## Platform features

The panel is now a small management platform with persistent storage (SQLite in the `panel-data` Docker volume; the same data model maps to PostgreSQL if you outgrow it):

- **Panel admins with roles** — Super Admin, Administrator, Operator, Read-only, enforced by the API (RBAC). Passwords are hashed with Argon2id. The `.env` admin remains the bootstrap Super Admin.
- **Login protection** — login lockout after 5 failed attempts (15 min).
- **Subscriptions** — a subscription is a named customer holding one real proxy secret, with optional expiry. Create/suspend/reactivate/renew(+30d)/delete from the dashboard; every change recreates the MTProxy container with exactly the active secrets, so **revocation and expiry are enforced on the real proxy**, and an expiry watcher applies removals automatically. Each subscription gets secure (dd) + classic links — and, on the FakeTLS engine, its `ee` link.
- **Sponsored proxy** — full TAG workflow in the dashboard (see the sponsored section): register with @MTProxyBot, paste the issued TAG, and the container is recreated with it.
- **Traffic history** — the panel samples `docker stats` (NetIO) into the database, shows a chart, and exports CSV. Per-instance only: per-user traffic does not exist in MTProxy and is never claimed.
- **Ports** — published container ports and conflict checks.
- **Notifications** — a Telegram bot with an encrypted-at-rest token (Fernet): event notifications for subscription and backup activity, expiry warnings (3 days / 1 day / expired), a container-down alert that only fires while subscriptions are active, a test-send button, a live bot status check, and chat-ID detection from the bot's recent updates.
- **Backups** — one-click database backups (zip + SHA256, listed/downloadable in the panel), restore with an automatic pre-restore safety backup. Backups contain secrets: keep them private.
- **Settings** — public host, TAG, notifications and sampling interval, persisted and validated.
- **Audit log** — logins, admin/subscription changes, proxy actions, backups and settings changes.
- **CLI** — `mtproxy` (proxies, links, TAG, diagnostics, backups, panel port, admin password, SSL, public host, lifecycle) is installed alongside the interactive `MTProxy` menu command.
- **Appearance** — dark/light themes and a complete FA/EN interface: every string, placeholder and message exists in both languages.

API additions: `/api/v1/admins` (plus `/api/v1/admins/me` self-service), `/api/v1/subscriptions`, `/api/v1/sponsored`, `/api/v1/traffic/history|export.csv`, `/api/v1/ports`, `/api/v1/settings`, `/api/v1/notifications/test|bot|detect-chat`, `/api/v1/backups`, `/api/v1/audit`, `/api/v1/health-checks`, `/api/v1/host/history`.

## Language, typography, and using a domain

- The panel is **fully bilingual**: Persian (RTL) is the default and English (LTR) is complete — login page, dashboard labels, placeholders and login error messages all follow the selected language (toggle: **FA / EN**, persisted per browser).
- Typography is deliberately bold: headings at weight 900, body text semibold, and an embedded Vazirmatn font — no external assets, crisp Persian rendering.
- **Proxy behind a domain:** create a DNS `A` record for your domain/subdomain pointing to the server IP, then set **Public host** in Settings (or `PUBLIC_HOST` in `.env`) to that domain. All Telegram links are then generated as `https://t.me/proxy?server=YOUR_DOMAIN&port=PORT&secret=...` — Telegram clients resolve the domain to this server, so no extra proxy-side configuration is needed. The same host is used in the @MTProxyBot registration steps.

## Telegram sponsored proxy

To enable Telegram's promoted-channel feature, first register the running proxy with `@MTProxyBot` in Telegram by sending `/newproxy`. Telegram then provides a proxy TAG. Paste it in the panel's sponsored section, set it with `mtproxy tag <TAG>`, or use the terminal menu — the proxy container is recreated with the new setting.

A random or self-created TAG does not activate sponsored messages. Registration with Telegram and the TAG issued for that proxy are required. Availability and monetization are controlled by Telegram.

## API

Versioned REST API under `/api/v1` (session cookie or HTTP Basic, role-based). Highlights: proxy status/lifecycle, subscriptions CRUD with real container re-apply on every change, traffic history + CSV export, audit log with search, settings, backups with restore. Full endpoint table: [API.md](API.md). OpenAPI documentation is intentionally disabled.

## Development and tests

```bash
python3 -m venv .venv
source .venv/bin/activate
pip install -r backend/requirements.txt pytest
cd backend
pytest -q
```

The test suite covers authentication, health/readiness behavior, validation, secret redaction, and fixed Docker action arguments. It does not replace a real integration test on a server with Docker and available ports.

## Security notes

The panel opens with a real browser login page at `/login`; it no longer relies on Chrome's native Basic Auth popup. A signed, HTTP-only session cookie is created after successful login and expires automatically. Use the **Log out** link to invalidate the browser session. The API also accepts Basic Auth for command-line administration.

The panel has powerful access because it can read the Docker socket. Use a firewall, strong credentials, and a trusted network. Do not commit `.env`, publish credentials, or expose the panel broadly without additional network controls or a TLS reverse proxy.
