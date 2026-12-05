<div align="center">

<img src="docs/screenshots/panel.png" alt="MTProxy — high-performance Telegram proxy">

<h1 align="center">MTProxy</h1>

**A hardened, bilingual (فارسی / English) control panel for Telegram's official MTProxy.**
Create a proxy, hand out a Telegram link, and run the whole thing from one clean console.

[![CI](https://github.com/AMIRALI-IRX/MTProxy/actions/workflows/ci.yml/badge.svg)](https://github.com/AMIRALI-IRX/MTProxy/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/AMIRALI-IRX/MTProxy?style=flat-square&color=3fb950)](https://github.com/AMIRALI-IRX/MTProxy/releases)
[![License](https://img.shields.io/badge/license-MIT-3fb950?style=flat-square)](LICENSE)
[![Python](https://img.shields.io/badge/python-3.12-3776ab?style=flat-square)](#)
[![Docker](https://img.shields.io/badge/docker-required-2496ed?style=flat-square)](#)
[![Bilingual](https://img.shields.io/badge/FA%20%7C%20EN-bilingual-8957e5?style=flat-square)](#)

[Quick start](#-quick-start) · [Features](#-features) · [Architecture](#-architecture) · [CLI](#-cli) · [Docs](#-documentation) · [Security](#-security)

</div>

---

**Completely free and open source (MIT).** No payments, no premium plans, no feature locks, no ads, no telemetry — every management and monitoring feature is available to everyone. You only pay for your own server, domain and hosting, as with any self-hosted software.

## ✨ Features

<table>
<tr><td width="50%" valign="top">

**Proxy & subscriptions**

- **Live monitoring** — container CPU, memory and proxy traffic with real gauges, refreshed every 10 seconds.
- **Sale plans** — customer, volume, validity, user count, IP count and coefficient recorded per subscription.
- **Real revocation** — suspend, expiry and delete recreate the container without that secret. Nothing is panel-only.
- **Two engines** — Telegram's official MTProxy (secure `dd` links) or **FakeTLS** via telemt (`ee` links behind a masquerade domain), chosen per sale.
- **Per-proxy traffic** — each published port is sampled separately, with its own rate chart and 24-hour totals.
- **Sponsored proxy** — guided `@MTProxyBot` TAG registration.

</td><td width="50%" valign="top">

**Operations & security**

- **RBAC** — Super Admin, Administrator, Operator, Read-only, enforced by the API; Argon2id password hashing.
- **Session control** — persisted login lockout (5 attempts / 15 min), per-admin session revocation, `Secure` cookie over HTTPS.
- **API tokens** — minted per admin, shown once, stored only as a hash, revocable, bound to the owner's role.
- **Backups** — zip + SHA-256, optional encryption at rest, restore with an automatic safety backup.
- **Telegram notifications** — event alerts, expiry warnings (3 d / 1 d / expired), container-down alert, live bot check.
- **Audit log & health center** — every action recorded; on-demand checks for database, Docker, ports, disk and backups.

</td></tr>
</table>

- **Interface** — Persian (RTL) and English (LTR), dark and light themes, embedded Vazirmatn typography, zero external assets.
- **Live log streaming** — the service-log tab streams the proxy container's logs in real time (server-sent events), with search.
- **Scheduled backups** — automatic database backups with retention that never deletes manually created ones.

> **Honest limits.** The official MTProxy engine meters traffic per instance, not per user, and cannot attribute connections to individual secrets — so this panel never fabricates per-user traffic counters, and the IP count is the plan's recorded allowance rather than a protocol-level cap. Expiry, suspension and user revocation *are* fully enforced, because those are controlled by which secrets the container runs with. The official image accepts **up to 16 secrets in total**.

## 🧱 Architecture

```text
┌───────────────────────┐          ┌───────────────────────┐
│  Telegram client      │          │  Admin browser        │
└───────────────────────┘          └───────────────────────┘
            │ t.me/proxy link                  │
            ▼                                  ▼
┌──────────────────────────────────────────────────────────┐
│  FastAPI panel  ·  RBAC  ·  audit log  ·  backups        │
└──────────────────────────────────────────────────────────┘
            │                                  │
            ▼                                  ▼
┌───────────────────────┐          ┌───────────────────────┐
│  MTProxy / telemt     │          │  Telegram bot API     │
│  one per port         │          │  alerts · expiry      │
└───────────────────────┘          └───────────────────────┘
```

- The panel talks to Docker and recreates the proxy container on **every** change, so the running proxy always matches the panel's state.
- Storage is SQLite in the `panel-data` Docker volume; the same data model maps to PostgreSQL if you outgrow it.
- Nothing phones home. The only outbound calls are Docker, the Telegram Bot API (when configured) and the public-IP check during install.

## 🚀 Quick start

Ubuntu/Debian, as root. The installer downloads the project, installs Docker when needed, generates credentials on first run, starts both containers, and verifies the panel health endpoints **and** the proxy port before reporting success:

```bash
curl -fsSL https://raw.githubusercontent.com/AMIRALI-IRX/MTProxy/main/scripts/install.sh | sudo bash
```

The project lands in `/opt/mtproxy` (override with `MTPROXY_HOME`). Re-running the same command upgrades in place — `.env`, credentials and data are preserved.

<details>
<summary><strong>Manual install from a release archive</strong></summary>

```bash
unzip MTProxy-v0.0.1.zip
cd mtproxy
sudo bash scripts/install.sh
```

The installer protects `.env` with mode `600` and generates the MTProxy secret in the official Docker format: exactly 16 bytes as 32 lowercase hex characters. If it finds an invalid legacy secret, it backs up `.env`, generates a valid one, and tells you to regenerate existing links.

</details>

### Open the panel

```text
http://SERVER_IP:3000
```

The installer prints the detected URL and generated credentials at the end. Open port `3000` only for trusted source IPs. To change it, edit `.env`:

```dotenv
PANEL_BIND=0.0.0.0
PANEL_PORT=3000
```

For SSH-tunnel-only access, set `PANEL_BIND=127.0.0.1`, then:

```bash
ssh -L 3000:127.0.0.1:3000 root@SERVER_IP
```

> **FakeTLS deployment note** — the panel writes per-port telemt configs under `/var/lib/mtproxy-pro/telemt/` on the host. Make sure it is owned by the panel user: `sudo chown -R 10001:10001 /var/lib/mtproxy-pro/telemt`

## 🔗 Links, users and the public host

Every link is built from `PUBLIC_HOST` in `.env` — the server's **public** IP or a domain pointing to it. The installer auto-detects it and warns when the result is a private/LAN address (links then only work on the local network or a VPN). Fix a wrong host any time from Settings, with `mtproxy host`, or by editing `.env`.

| Link | Secret prefix | Notes |
|---|---|---|
| **Secure** (recommended) | `dd` | Randomised padding on the client — harder to fingerprint. The server secret itself is unchanged. |
| **Classic** | — | Plain 32-hex secret, kept for compatibility. |
| **FakeTLS** | `ee` | Only on the **telemt** engine: `ee<secret><hex(domain)>`, built from the chosen TLS domain. The official image does not implement FakeTLS masquerading. |

**Multiple users per subscription.** The user count on a sale plan mints that many real secrets, each with its own link. Lowering the count, suspending or deleting recreates the container with exactly the remaining secrets — the removed link stops working immediately.

**Domain instead of IP.** Create a DNS `A` record for your domain, then set **Public host** in Settings (or `PUBLIC_HOST` in `.env`). Links become `https://t.me/proxy?server=YOUR_DOMAIN&port=PORT&secret=…` — Telegram resolves the domain to this server, with no proxy-side configuration needed.

**Sponsored proxies.** Register the running proxy with `@MTProxyBot` (`/newproxy`), paste the TAG it issues into the panel, and the container is recreated with it. A self-made TAG does not activate sponsored messages — availability and monetisation are controlled by Telegram.

## ⌨️ CLI

One command for everything, installed globally as both `mtproxy` and `MTProxy` (with `mtproxy-pro` kept as a legacy alias):

```bash
mtproxy status                  # containers + panel version/health
mtproxy version                 # build + panel/proxy ports
mtproxy update                  # update panel + proxy to the latest build
mtproxy port 3000               # change the panel port
mtproxy password                # change a panel admin's password
mtproxy ssl proxy.example.com   # Let's Encrypt HTTPS for the panel
mtproxy ssl status              # certificate + live HTTPS check
mtproxy ssl renew               # renew certificates now
mtproxy host proxy.example.com  # domain used inside t.me links
mtproxy access                  # panel URL, admin, initial credentials
mtproxy env                     # .env with secrets masked
mtproxy ports                   # which ports to open on the firewall
mtproxy backups                 # list backups
mtproxy backup                  # create a backup now
mtproxy restore <name>          # restore a backup (safety backup first)
mtproxy logs panel              # follow panel logs (or: logs proxy)
mtproxy menu                    # interactive control menu
mtproxy uninstall               # remove containers (data preserved)
```

Subscriptions and customers are managed in the web panel, not the terminal.

## 🔌 API

Versioned REST API under `/api/v1` — session cookie, HTTP Basic, or a personal API token. It covers proxy status and lifecycle, subscriptions CRUD with a real container re-apply on every change, traffic history with CSV export, audit log search, settings, and backups with restore. Full endpoint table: **[docs/API.md](docs/API.md)**. OpenAPI docs are intentionally disabled.

## 📚 Documentation

Every guide exists in English and Persian. Full index: **[docs/](docs/README.md)**.

| Topic | English | فارسی |
|---|---|---|
| Installation | [docs/INSTALLATION.md](docs/INSTALLATION.md) | [نصب](docs/INSTALLATION.fa.md) |
| Upgrading | [docs/UPGRADE.md](docs/UPGRADE.md) | [ارتقا](docs/UPGRADE.fa.md) |
| API reference | [docs/API.md](docs/API.md) | [مرجع API](docs/API.fa.md) |
| Backup & restore | [docs/BACKUP_RESTORE.md](docs/BACKUP_RESTORE.md) | [پشتیبان‌گیری](docs/BACKUP_RESTORE.fa.md) |
| Troubleshooting | [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md) | [عیب‌یابی](docs/TROUBLESHOOTING.fa.md) |
| Architecture | [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | [معماری](docs/ARCHITECTURE.fa.md) |
| Security & audit | [.github/SECURITY.md](.github/SECURITY.md) · [docs/SECURITY_AUDIT.md](docs/SECURITY_AUDIT.md) | [امنیت](docs/SECURITY.fa.md) · [ممیزی](docs/AUDIT.fa.md) |

## 🛡 Security

- The panel opens with a real login page at `/login` and a signed, **HTTP-only** session cookie — it no longer relies on the browser's native Basic Auth popup.
- Passwords are hashed with **Argon2id**; the Telegram bot token is encrypted at rest with Fernet; backups can be encrypted too.
- **The panel can read the Docker socket** — treat it as root-equivalent: firewall it, use strong credentials, and keep it on a trusted network. Prefer `mtproxy ssl <domain>` or a TLS reverse proxy over plain HTTP.
- Backups contain proxy secrets and password hashes. Keep them private.
- Never commit `.env`, credentials, or live proxy links.

## 🧪 Development

```bash
python3 -m venv .venv
source .venv/bin/activate
pip install -r backend/requirements.txt pytest
cd backend
pytest -q
```

The suite covers authentication, health/readiness behaviour, validation, secret redaction and fixed Docker action arguments. It does not replace a real integration test on a server with Docker and free ports.

Shortcuts for working on the code:

```bash
make venv     # create .venv and install backend/requirements.txt + ruff
make test     # pytest
make lint     # ruff, config lives in backend/pyproject.toml
make check    # lint + shell syntax + tests (what CI runs)
```

CI runs three jobs: `pytest`, `ruff check` and a `bash -n` pass over `scripts/`.

Scripts under `tools/dev/` are throwaway CDP helpers used while building the UI — not part of the product.

## 🤝 Contributing

Issues and pull requests are welcome — read [CONTRIBUTING](.github/CONTRIBUTING.md) and the [Code of conduct](.github/CODE_OF_CONDUCT.md) first, and keep secrets out of diffs.

## 📄 License

MIT — see [LICENSE](LICENSE).

<div align="center">

<sub>Built for people who run their own proxy infrastructure.</sub>

</div>
