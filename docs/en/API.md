# MTProxy Panel API

Persian guide: [../fa/API.md](../fa/API.md) — exact backend ⇄ frontend
contract: [API_CONTRACT.md](API_CONTRACT.md) (source of truth;
this page is the usage guide).

## Base and authentication

- Base path: `/api/v1`. JSON everywhere; errors are
  `{ "error": { "code": string, "message": string } }` with a proper HTTP
  status.
- **Session cookie**: `POST /auth/login` with `{username, password}` sets
  the HttpOnly `mtproxy_session` cookie (Redis-backed) and returns a
  `csrf_token`. Mutating requests (POST/PUT/DELETE) must send it back as
  the `X-CSRF-Token` header.
- **API tokens**: minted on the My account page (shown once, stored
  SHA-256-hashed), sent as `Authorization: Bearer <token>`, no CSRF needed,
  bound by the owner's role/permissions.
- HTTP Basic is **not** accepted (it existed in the Python panel and was
  removed).
- Login is rate-limited with lockout: 5 failures / 15 min per username+IP.

```bash
# Log in and capture the session cookie + CSRF token
curl -c jar.txt -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"..."}' \
  http://127.0.0.1:8080/api/v1/auth/login

# Or use an API token
curl -H 'Authorization: Bearer <token>' \
  http://127.0.0.1:8080/api/v1/subscriptions
```

## Route groups

| Group | Main routes | Permission |
|---|---|---|
| Health | `GET /health`, `GET /ready`, `GET /public/branding` | — (public) |
| Auth | `POST /auth/login`, `POST /auth/logout`, `GET /auth/me` | session |
| Admins & account | `GET/POST /admins`, `PUT/DELETE /admins/{username}`, `POST /admins/{username}/revoke-sessions`, `PUT /admins/me/username`, `PUT /admins/me/password`, `GET/POST/DELETE /admins/me/tokens` | `admins.manage` (own account: session) |
| Subscriptions/proxies | `GET/POST /subscriptions`, `PUT /subscriptions/{id}`, `POST /subscriptions/{id}/{suspend\|reactivate\|renew\|delete\|test}`, `POST /subscriptions/bulk`, `GET /subscriptions/{id}/traffic?hours=24` | `proxies.view` / `proxies.manage` / `traffic.view` |
| Proxy & monitoring | `GET /proxy/status`, `POST /proxy/{start\|restart\|stop}`, `GET /proxy/links`, `GET /proxy/logs?lines=200`, `GET /ports`, `GET /health-checks` | `monitoring.view` / `proxies.manage` |
| Sponsored & settings | `GET /sponsored?lang=fa\|en`, `GET/PUT /settings` | `sponsored.manage` / `settings.manage` |
| Traffic & audit | `GET /traffic/history`, `GET /traffic/export.csv`, `GET /host/history`, `GET /audit?q=&result=&limit=` | `traffic.view` / `audit.view` |
| Backups | `POST/GET /backups`, `GET /backups/{name}/download`, `POST /backups/{name}/restore`, `DELETE /backups/{name}` | `backups.manage` |

Request/response bodies for every route are specified in
`docs/en/API_CONTRACT.md`.

## Important notes

- Every subscription returns links in **both IP and domain variants**:
  `link_ip` / `link_domain` (`dd` secure links), plus `link_secure` and
  `link_classic`. A variant is `null` when that host is not configured.
- Create/edit/delete responses include `apply`: the real result of
  reconciling the official container(s). `applied:false` means the change
  is saved but Docker did not apply it — `detail` carries the real error.
- Subscription edit `days`: omitted = keep expiry, `0` = no expiry,
  `>0` = expires that many days from now.
- Traffic is per instance/port, not per user (official-engine limit).
- WebSockets: `GET /ws/monitoring` (status push every 5 s) and
  `GET /ws/logs` (live log lines), cookie-authenticated.
- There is no Telegram notification bot and no FakeTLS in the API (removed
  by owner decision); the old `/notifications/*` and `/proxy/link` routes
  do not exist — links are `GET /proxy/links`.

## Roles and permissions

9 permissions: `proxies.view`, `proxies.manage`, `traffic.view`,
`monitoring.view`, `sponsored.manage`, `settings.manage`,
`backups.manage`, `audit.view`, `admins.manage`.
Role presets: `super_admin` = all; `admin` = all but `admins.manage`;
`operator` = proxies view/manage + traffic + monitoring; `read_only` =
proxies/traffic/monitoring view. Per-admin switches can narrow a preset
(ceiling: nobody grants more than they hold); everything is enforced
server-side per route.
