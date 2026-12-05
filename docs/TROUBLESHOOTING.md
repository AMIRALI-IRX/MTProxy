# Troubleshooting

Start with the health center (panel → Health center) and:

```bash
mtproxy status
mtproxy logs panel
mtproxy logs proxy
```

## Panel does not open

- Check the container: `docker ps | grep mtproxy-pro-panel` and its logs
- Check the port: the panel listens on `PANEL_PORT` from `.env` — and the provider firewall must allow it
- Changed the port and lost track? `grep PANEL_PORT .env`, or set it again: `mtproxy port 8080`

## Panel answers but every Docker action fails (socket permission)

The panel was rebuilt without the environment file, so it got the wrong Docker group. Rebuild correctly:

```bash
docker compose --env-file .env -f deployment/docker-compose.yml up -d --build panel
```

## Forgot the admin password

From the server terminal (no old password needed):

```bash
mtproxy password
```

## A customer's link stopped working

- Open the subscription: suspended or expired subscriptions are removed from the real proxy on purpose — reactivate or renew
- If all links fail, check the proxy container: `docker ps | grep mtproxy` and the Health center
- Remember: with zero active subscriptions the proxy is intentionally stopped; create or reactivate one and it starts again

## Proxy port unreachable from outside

- The port must be open in the **provider's** cloud firewall (the host firewall alone is not enough)
- Check the container is publishing it: `docker ps` (e.g. `0.0.0.0:8443->443/tcp`)

## Sponsored channel does not appear

- The TAG must come from @MTProxyBot for this exact server + port + secret; invented TAGs do nothing
- After saving the TAG in the panel, the container is recreated with it; delivery of the promoted channel is Telegram's side

## Backup restore did not change anything visible

- Restoring replaces the database; the panel must restart (`mtproxy restore` does this for you)
- Running proxy containers keep their current secrets until the next subscription change re-applies the restored data

## SSL command fails

- The domain's A record must resolve to this server first
- Ports 80/443 must be open in the provider firewall for Let's Encrypt validation — see the error the command prints
