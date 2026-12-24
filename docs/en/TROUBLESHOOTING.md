# Troubleshooting

Persian version: [../fa/TROUBLESHOOTING.md](../fa/TROUBLESHOOTING.md)

Start here; the answer is usually in one of these:

```bash
mtproxy status          # services, proxy containers, panel health
mtproxy diagnostics     # health-center checks
mtproxy logs backend    # backend logs (also frontend/postgres/redis)
```

## The panel does not open

- `docker compose ps` — all four services should be `healthy`. Backend not
  starting? `mtproxy logs backend`: usually an incomplete `.env` (a
  `CHANGE_ME` left behind, `PANEL_USERNAME`/`PANEL_PASSWORD` not set as a
  pair) or PostgreSQL unreachable.
- Is the panel port listening on the host? `ss -tln | grep 8080`. With
  `PANEL_BIND=127.0.0.1` the panel is invisible from outside by design
  (SSH tunnel / reverse proxy). For direct access set `0.0.0.0` and run
  `docker compose up -d frontend`.
- Did the provider firewall/security group open the panel port (default
  8080)? The installer never changes firewall rules itself.

## Panel answers but proxy operations fail (socket access)

Creating/deleting a proxy returns a Docker error and `applied:false`: the
backend cannot use the Docker socket. `DOCKER_GID` in `.env` must match
the host `docker` group GID:

```bash
getent group docker | cut -d: -f3
# put the number in .env, then:
docker compose up -d backend
```

Also confirm `/var/run/docker.sock` exists and Docker is running
(`systemctl status docker`).

## Forgot the admin password

On the server, no panel login needed:

```bash
mtproxy password              # env super-admin: updates .env, recreates backend
mtproxy password <username>   # DB admin: reset via the API
```

Locked out after wrong attempts (5 fails / 15 min)? Wait, or sign in from
another IP; the lockout is per username+IP.

## A proxy link stopped working

- Check the subscription state: expired/suspended/deleted means its secret
  was removed from the container — the cut is real, not cosmetic.
- Run that subscription's connection test; it performs a real MTProto
  handshake and reports result/latency.
- Try both link variants (IP and domain). If one works and the other does
  not, it is the domain's DNS or the IP stored in Settings
  (`mtproxy host <domain-or-ip>`).
- Over the 16-active-secrets-per-port cap? Extras are not applied; the
  Health/Dashboard pages say so.
- Is the server IP filtered on the user's network? A clean domain
  variant or another server is the fix, not a panel setting.

## Proxy port unreachable from outside

- The port (default 443) must be open in the server firewall **and** the
  provider security group; the installer only warns, it does not open it.
- Is something else on 443 (web server, panel HTTPS nginx…)? The panel
  Ports page shows published ports and conflicts. If nginx serves panel
  HTTPS on 443, move the proxy to another port or use `mtproxy ssl`, which
  puts the panel on 8443.
- Was the official container created at all? `mtproxy status` — with no
  active subscriptions there is no container, by design.

## Sponsored channel does not show

- Is the TAG saved on the Sponsored page and 32 hex chars? Saving recreates
  the container with the TAG; if apply failed, fix Docker first (above).
- Registration in @MTProxyBot must use this server, this port and one of
  the active secrets; the guided steps are on the Sponsored page.
- Showing the sponsored channel is Telegram's side and can take a while;
  the panel only passes the TAG to the official engine.

## Restore changed nothing / failed

- Encrypted backup made with a different `PANEL_ENC_KEY`? It only opens
  with the same key; the error is explicit and nothing is half-restored
  (single transaction).
- After a successful restore the containers must reconcile with the new
  data: `mtproxy restore` does it for you; from the UI, make any small
  subscription change or press proxy Start on the dashboard.
- A safety backup was taken before the restore; if the result is bad,
  restore that one.

## The ssl command fails

- The domain's A record must point to this server and DNS must have
  propagated; the command checks first and prints both IPs.
- Port 80 must be open and free from outside for the Let's Encrypt
  challenge (check the provider firewall).
- When the proxy owns 443, panel HTTPS listens on **8443**:
  `https://domain:8443` — open 8443 in the firewall too.
- After SSL, direct `http://IP:8080` access stops working
  (`PANEL_BIND=127.0.0.1` + secure cookies); that is intentional.

## I cannot see per-user traffic

The official engine meters per instance/port, not per secret/user. Plan
volume/IP/coefficient are recorded terms and the panel never shows
fabricated numbers. Per-port traffic and totals are on the Traffic page
and in the CSV export.

## The update broke something

See the rollback section in `UPGRADE.md`: logs, previous code version, and
— if the database is damaged — restore from the pre-update backup in
`backups-host/`.
