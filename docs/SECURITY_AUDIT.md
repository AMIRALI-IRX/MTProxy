# Security Audit — v0.1.0

Scope: the full panel application (API, authentication, session handling,
database, Docker lifecycle, backup/restore, installer and CLI) reviewed
against the project's free & open-source release checklist. Method: manual
code audit plus the automated test suite (85 tests) and live verification
on a real server. This report lists what was found and fixed in this
release, what was verified as already sound, and the known limitations.

## Fixed in this release

1. **Login lockout was in-memory** — a panel restart reset the failure
   counters, weakening brute-force protection. *Fix:* failures are now
   recorded in SQLite (`login_fails` table); the 5-failures/15-minutes
   lockout per username+IP survives restarts.
2. **Sessions could not be revoked** — a signed session token stayed valid
   until expiry (12 h) even after a password change. *Fix:* tokens now
   carry a per-admin epoch. Changing your password, using "Sign out
   everywhere" (My account), or a super admin revoking an admin's sessions
   (Admins page) invalidates all outstanding tokens for that account.
3. **Session cookie was never marked Secure** — `secure=False` was
   hardcoded. *Fix:* the cookie is Secure-flagged automatically when the
   request arrives over HTTPS (directly or via `X-Forwarded-Proto`).
4. **Backups were plaintext at rest** — a backup contains every proxy
   secret. *Fix:* optional Fernet encryption (Settings → "Encrypt
   backups") with the panel's own key, which lives on the server only and
   is never included in a backup; restore decrypts transparently.
5. **Automatic-backup retention deleted manual backups** — the pruner
   removed the oldest files in the backup directory regardless of origin.
   *Fix:* automatic backups are named `mtproxy-backup-auto-…` and only
   those are pruned; manual backups are never deleted silently.

## Verified as sound (no change needed)

- Password hashing: Argon2id (with a PBKDF2 fallback for legacy rows).
- Security headers on every response: CSP (`default-src 'self'`),
  `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`,
  `Referrer-Policy: no-referrer`, `Cache-Control: no-store`.
- Session cookies: HttpOnly, SameSite=Lax, HMAC-signed, 12 h expiry.
- SQL access is parameterized throughout (no string-built queries with
  user input); panel output is HTML-escaped in the UI renderers.
- RBAC is enforced server-side on every mutating endpoint; the last
  protections on roles are applied in the API, not just hidden in the UI.
- Secrets never appear in logs or API responses (`secret_hint` only);
  the bot token is Fernet-encrypted at rest.
- Sponsored TAGs are validated as the 32-hex value issued by @MTProxyBot;
  the panel never fabricates one.
- The release archive contains no production credentials, no real server
  addresses, and no user data (verified by content scan).

## Known limitations (documented, by design)

- **Docker socket trust:** the panel manages containers, so it holds
  root-equivalent power on its host. Run it as trusted infrastructure
  (firewall / SSH tunnel / VPN / HTTPS) — see ARCHITECTURE.md.
- **No TOTP two-factor authentication** in this edition; protect accounts
  with strong passwords and network controls. Session revocation and
  persistent lockout are provided instead.
- CSRF posture relies on SameSite=Lax cookies plus the absence of
  cross-site form posts to the API (mutations require JSON requests from
  the panel's own pages); state-changing GET endpoints do not exist.
- The panel is a single-process application by design (see
  docs/ARCHITECTURE.md); horizontal scaling is out of scope.

## Reporting

Found a vulnerability? Please open a GitHub issue with the label
`security` — or, for sensitive details, contact the maintainer privately
through GitHub first. See [`.github/SECURITY.md`](../.github/SECURITY.md).
