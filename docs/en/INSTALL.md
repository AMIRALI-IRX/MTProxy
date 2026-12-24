# Installing the MTProxy Panel (Go)

Persian version: [../fa/INSTALL.md](../fa/INSTALL.md)

Management panel for Telegram's **official MTProxy** — Go + React +
PostgreSQL + Redis, all in Docker. One `docker-compose.yml` at the project
root runs everything.

## Requirements

- Clean Ubuntu/Debian server (min. 1 vCPU, 1 GB RAM; 2 GB is better)
- Proxy port (default 443) and panel port (default 8080) free and open in
  the firewall / security group
- Optional but recommended: a domain with an A record pointing to the
  server (for domain-variant links and HTTPS)

## Quick install (recommended)

```bash
git clone <repo> mtproxy-go && cd mtproxy-go
bash scripts/install.sh
```

The installer installs Docker if missing, generates `.env` with fresh
random secrets (mode 600), builds and starts the stack, verifies health,
and prints the panel URL + username + password **once**. Save the password
somewhere safe immediately.

After installing:

1. Sign in and change the password (My account).
2. Check the public domain and server IP in Settings — links are generated
   in both IP and domain variants.
3. Create your first proxy; the official MTProxy container is created
   automatically.
4. For a sponsored proxy, follow the @MTProxyBot TAG registration steps on
   the Sponsored page.

## Manual install

```bash
cp .env.example .env
# Replace every CHANGE_ME; generate secrets with:
openssl rand -hex 32    # PANEL_ENC_KEY
openssl rand -hex 24    # POSTGRES_PASSWORD
getent group docker | cut -d: -f3   # DOCKER_GID
chmod 600 .env
docker compose up -d --build
curl http://127.0.0.1:8080/api/v1/health
```

All configuration is environment (`.env`); there is no YAML config file —
see `docs/en/CONFIGURATION.md` for the old-key mapping.

## Important security notes

- **Docker socket access**: the backend connects to the host Docker socket
  to create/recreate the official MTProxy container(s); that is effectively
  root on the host and inherent to the design (same as the Python panel).
  Keep the panel behind HTTPS and a strong password. See `SECURITY.md`.
- **HTTPS**: the panel itself serves HTTP. Easiest path:
  `sudo bash scripts/mtproxy.sh ssl panel.example.com` (nginx + Let's
  Encrypt; panel on 8443 when the proxy owns 443, secure cookies and
  localhost-only direct port are set for you). Or put your own TLS reverse
  proxy in front, then set `COOKIE_SECURE=true` and preferably
  `PANEL_BIND=127.0.0.1` in `.env` and `docker compose up -d`. Caddy example
  (note: it needs port 443 free, so use it when the proxy port is not 443
  or on a second IP):

  ```
  panel.example.com {
      reverse_proxy 127.0.0.1:8080
  }
  ```

- PostgreSQL and Redis publish no host ports; they live on the internal
  compose network only.
- Never commit or send `.env`. Keep `PANEL_ENC_KEY` backed up offline too —
  without it, encrypted backups cannot be restored.

## Daily operations

```bash
sudo ln -s "$PWD/scripts/mtproxy.sh" /usr/local/bin/mtproxy
mtproxy menu          # interactive control menu
mtproxy status | diagnostics | subs | links | logs | backup | update | restart
```

Optional systemd unit: `deploy/mtproxy-panel.service` (install steps
are in the file). Without it, `restart: unless-stopped` still brings the
stack back after reboot as long as Docker is enabled.

## Quick troubleshooting

- Panel does not come up: `scripts/logs.sh backend` — usually an incomplete
  `.env` or a wrong `DOCKER_GID`.
- Proxy does not connect: port 443 must be open in the firewall/security
  group and free of other services (web server); check the panel Ports and
  Health pages.
- Links carry the wrong IP/domain: Settings → public domain / server IP,
  or `mtproxy host <domain-or-ip>`.

Full guide: [TROUBLESHOOTING.md](TROUBLESHOOTING.md) ·
[../fa/TROUBLESHOOTING.md](../fa/TROUBLESHOOTING.md). Upgrading:
[UPGRADE.md](UPGRADE.md). Migrating from the Python panel:
[MIGRATION.md](MIGRATION.md).
