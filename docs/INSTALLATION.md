# Installation

## Requirements

- Ubuntu 22.04 / 24.04 LTS (x86_64), root access
- ~1 GB RAM and 5 GB free disk (the panel is a single lightweight container)
- Docker Engine + Docker Compose v2 (the installer sets them up if missing)
- Ports: the panel port (default `3000`) and the proxy port (default `443`) must be open in the provider firewall

## Install

```bash
unzip MTProxy-v0.0.1.zip
cd mtproxy
sudo bash scripts/install.sh
```

The installer is interactive and idempotent: re-running it never destroys existing data. It will:

1. Check the OS, privileges and free disk space
2. Install Docker if needed
3. Ask for the public host (IP or domain), panel port, proxy port and the first admin's username/password
4. Generate the environment file (`.env`, mode 0600) and secure random values
5. Build and start the panel container; the proxy container is created by the panel as soon as the first subscription exists
6. Verify health and print the panel URL and credentials location

## After installation

- Panel: `http://<server-ip>:3000` — sign in with the admin you created
- Terminal management: `mtproxy version | status | ports | access | env | menu`
- Create your first subscription in the panel (Subscriptions → New proxy); the proxy container starts automatically with its secret

## HTTPS for the panel

Point a domain's DNS A record at the server, then:

```bash
mtproxy ssl proxy.example.com     # issue the certificate
mtproxy ssl status                # certificate + live HTTPS check
mtproxy ssl renew                 # renew now
```

This installs nginx + a Let's Encrypt certificate, adds an HTTP→HTTPS redirect and serves the panel over HTTPS. Ports 80/443 must be reachable (provider firewall).

## Files and locations

| Path | Contents |
|---|---|
| `.env` | Configuration and bootstrap credentials (0600) |
| `deployment/docker-compose.yml` | Panel service definition |
| `backend/` | FastAPI panel — routes, engines, monitoring, UI assets |
| `scripts/` | Installer, updater, CLI (`mtproxy.sh`) |
| Docker volume `panel-data` | Panel database (admins, subscriptions, settings, audit) |
| `/var/lib/mtproxy-pro/` | Initial credentials file, telemt (FakeTLS) per-port data |
