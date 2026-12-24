# Feature Inventory — from the Python panel source (read 2026-12-24)

Source of truth: `workspace/mtproxy-upload/mtproxy` (Python/FastAPI panel v0.0.1,
SQLite, single-page vanilla UI). Every item below was verified in code, not guessed.
The Go/React rewrite (this project) implements the "Keep" column; explicit owner
decisions override the old feature set.

## Owner decisions (binding)
1. Telegram notification bot: **removed completely**, does not return.
2. FakeTLS/telemt engine: **removed completely**; only official MTProxy, `dd` links.
3. Sponsored proxy + TAG (@MTProxyBot): **kept**.
4. Every proxy link in **both IP and domain variants** with separate copy buttons.
5. Professional SaaS-grade UI (sidebar, cards, charts, searchable/sortable tables,
   confirm dialogs, loading/error/empty states, responsive, no dead buttons, no fake data).

## Inventory

### Auth & account (backend/app/security.py, api/routes_admins.py, routes_pages.py)
- Login form, Argon2id password hashing (PBKDF2 fallback), login lockout
  (5 fails / 15 min per username+IP, persisted), signed session cookie 12h,
  session epoch revocation ("sign out everywhere"), per-admin revoke.
- Env-managed super admin (PANEL_USERNAME/PANEL_PASSWORD) + DB admins.
- My account: change username / password (current password required).
- Personal API tokens: mint (shown once, stored hashed), list, revoke;
  usable as `Authorization: Bearer …`, bound by owner's role/permissions.
- HTTP Basic also accepted on API in the old panel.

### RBAC (security.py)
- Roles: super_admin (all), admin (all but admins.manage),
  operator (proxies.view/manage, traffic.view, monitoring.view),
  read_only (proxies.view, traffic.view, monitoring.view).
- 9 permissions: proxies.view, proxies.manage, traffic.view, monitoring.view,
  sponsored.manage, settings.manage, backups.manage, audit.view, admins.manage.
- Per-admin custom permission switches (server-enforced), role presets,
  permission ceiling (nobody grants more than they hold), disable account
  (live sessions die), password reset by owner, delete, last-super-admin guard.
- Per-admin volume quota (GB, allocation budget): plan volumes of proxies an
  admin created count against it; unlimited plan on finite quota refused;
  deleting frees volume.

### Proxies / subscriptions (api/routes_subscriptions.py, engines.py)
- Create with sale plan: proxy title (optional, auto-generated when empty), validity days (or none), volume GB,
  user count (that many real secrets/links, group), IP count, coefficient,
  custom port (default 443 or 1024–65535), active switch. Max 16 secrets total
  (official image limit). Port-conflict check against host listeners.
- Edit whole group at once; raising user count mints secrets, lowering revokes.
- Suspend / reactivate / renew (+30d) / delete; bulk select + bulk ops in UI.
- Real revocation: every change recreates the official MTProxy container(s)
  (one per port) with exactly the active secret set; zero active = no container.
  Sponsored TAG passed as env when configured.
- Expiry enforcement by background sampler (expired loses its secret).
- Secure `dd` link + classic link per secret; connection test probe
  (real MTProto resPQ nonce proof) per subscription.
- Honest limit: official engine meters traffic per instance/port, not per
  user; volume/IP/coefficient are recorded plan terms, never fabricated counters.

### Monitoring & traffic (monitoring.py, api/routes_platform.py, routes_system.py)
- Live host CPU/RAM/disk/uptime, container CPU/mem, download/upload rates,
  auto-refresh 10s, load-history chart (per-minute samples, 120 kept in UI).
- Per-port traffic sampling (docker stats NetIO), per-proxy traffic detail
  (rate chart + 24h totals), traffic history ranges 1/6/24h, CSV export.
- Quick stats (total/active/inactive/failed), needs-attention list
  (expiring soon / expired / suspended).
- Service controls start/restart/stop/refresh with redacted docker output,
  connection-links section, published-ports view + conflict check.
- Health center: database, Docker, container, port, instances, disk, backups
  checks in panel language; idle-by-design reads healthy.
- Service logs: fetch + live SSE stream + search; audit log tab with search
  and result filter.

### Sponsored proxy (api/routes_platform.py)
- Guided @MTProxyBot TAG registration steps (fa/en), TAG state, save TAG
  (32-hex validated) recreates container with TAG.

### Settings (api/routes_platform.py, schemas.py)
- Public host (domain/IP for links), sponsored TAG state, traffic sample
  interval (15–3600s), automatic backups (enable, interval hours, retention,
  encrypt toggle). Settings persisted + validated + audited.
- REMOVED with the bot: bot token, chat ID, chat detection, connection test,
  event/offline notification switches.

### Backups (backups.py, api/routes_backups.py)
- One-click DB backup zip + SHA-256, list/download/restore/delete,
  pre-restore safety backup, optional Fernet encryption at rest
  (key beside DB or PANEL_ENC_KEY, never inside backup), scheduled automatic
  backups with retention that never deletes manual ones.

### Audit (db.py)
- Every login/admin/subscription/proxy/backup/settings action recorded
  (actor, action, target, result, IP, time), searchable.

### UI (backend/app/ui/*)
- Persian RTL default / English LTR complete, dark/light themes, embedded
  Vazirmatn, no external assets, drawer navigation (11 sections: home,
  proxies, sponsored, traffic, admins, settings, backups, audit/logs, ports,
  health, my account), modals for create/edit/traffic, toasts, confirmations.
- Terminal CLI (`mtproxy`): status/update/port/password/ssl/backups/backup/
  restore/subs/create-sub/del-sub/links/tag/host/access/diagnostics/start/
  stop/restart/logs/health/install/uninstall/menu; installer with Docker
  bootstrap, generated credentials, health verification.

### Data model (SQLite → PostgreSQL in rewrite)
- admins(id, username, pw_hash, role, permissions, quota_gb, disabled,
  created_at, last_login), subscriptions(id, name, secret, created_at,
  expires_at, status, note, port_name, volume_gb, user_count, ip_limit,
  coefficient, group_id, port, engine, tls_domain, created_by),
  settings(key, value), audit, samples, port_samples, login_fails, api_tokens.
- engine/tls_domain columns exist only in legacy DBs (FakeTLS removed);
  migration converts those rows to official with same port/secret.

### Background work
- Sampler thread: host/container/per-port sampling, expiry enforcement,
  scheduled backups + retention. (Bot responder/expiry alerts: removed.)
