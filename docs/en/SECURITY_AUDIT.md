# Security review notes — Go rewrite

Persian summary: [../fa/SECURITY_AUDIT.md](../fa/SECURITY_AUDIT.md)

Honest scope: this is the maintainers' design/code review of the Go
rewrite against the Python panel's audit, **not** an external penetration
test. Nothing here claims third-party verification. Report issues
privately per `SECURITY.md`.

## Carried over from the Python panel (verified in code)

- Argon2id password hashing; migrated PBKDF2 hashes still verify so nobody
  is locked out by migration.
- Login lockout: 5 failures / 15 min per username+IP, persisted in
  PostgreSQL; login endpoint additionally rate-limited.
- RBAC server-enforced per route: 4 roles, 9 permissions, per-admin
  switches, permission ceiling (nobody grants more than they hold),
  last-super-admin guard, disabling an account kills its live sessions.
- Personal API tokens shown once, SHA-256 at rest, bound by owner
  permissions, revocable.
- Audit log for logins, admin/subscription/proxy/backup/settings actions
  (actor, action, target, result, IP, time), searchable in the panel.
- Backups: SHA-256 listed, optional AES-256-GCM encryption with
  `PANEL_ENC_KEY` (key never inside the backup), pre-restore safety backup,
  transactional restore, retention never deletes manual/safety backups.
- Docker output redaction before it reaches API/UI/logs.
- Port-conflict check against host listeners before creating a proxy;
  proxy port restricted to 443 or 1024–65535; max 16 secrets per port.

## Strengthened in the rewrite

- Sessions moved to Redis with random tokens; HttpOnly + SameSite=Lax
  cookie, `Secure` behind HTTPS (`COOKIE_SECURE`), per-session CSRF token
  required on mutating cookie requests.
- HTTP Basic auth removed (cookie+CSRF or Bearer token only).
- PostgreSQL/Redis publish no host ports; only the panel port is exposed,
  and it can bind to localhost behind a reverse proxy (`mtproxy ssl` sets
  this up with Let's Encrypt, secure cookies included).
- nginx security headers + CSP, SPA served with no external assets.
- Backend runs as a non-root user (socket access via the host `docker`
  group GID); containers have healthchecks and log rotation.
- `.env` is parsed, never sourced, by the terminal CLI; generated with
  mode 600 by the installer; panel password is never printed by
  `mtproxy access`.
- Removed attack surface: the Telegram notification bot (token storage,
  chat detection, outbound calls) and the FakeTLS/telemt engine are gone
  entirely; migration drops their settings without printing secrets.

## Known limitations (documented, by design)

- **Docker socket = host root.** The backend must manage MTProxy
  containers, so panel compromise is effectively host compromise. Mitigate
  with HTTPS, strong passwords, least-privilege admin roles and network
  restrictions (`SECURITY.md`).
- **No TOTP 2FA** (removed at the owner's request in the Python panel).
- Traffic is metered per instance/port, not per user; plan volume/IP
  limits are recorded terms, not enforcement.
- The panel serves HTTP by itself; production needs the reverse-proxy/SSL
  setup. `COOKIE_SECURE=true` without HTTPS breaks login cookies.
- Redis outage at startup falls back to in-memory sessions with a loud
  warning (`/ready` reports `redis:false`); sessions then do not survive a
  backend restart.
- The MTProto connection-test probe and `mtproxy ssl` need one live
  verification on the deployment host (no Docker/real domain in the build
  environment); unit tests cover the pure logic only.
