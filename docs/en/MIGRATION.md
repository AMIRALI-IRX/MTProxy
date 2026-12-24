# Migrating from the Python panel to the Go panel

Persian version: [../fa/MIGRATION.md](../fa/MIGRATION.md)

Data from the old panel (SQLite `panel.db`) moves to the new panel's
PostgreSQL with `scripts/migrate_from_python.py`. The script only reads and
produces a SQL (or JSON) file; it never connects to a database itself, so
you review the output before applying it.

## What moves, what changes

| Moves as-is | Converted / removed |
|---|---|
| Admins with their existing password hashes (Argon2id/PBKDF2) — nobody is locked out | Legacy FakeTLS/telemt subscriptions become **official** proxies; same port and same secret, so the existing `dd` link keeps working; `tls_domain` is dropped |
| Subscriptions/proxies with sale plan, group, port, expiry | Telegram notification-bot settings are dropped and reported (the bot token is never printed) |
| Sponsored TAG (`proxy_tag`) | `public_host` splits into `public_domain` + `server_ip` so links get both IP and domain variants |
| API tokens (hashed; current tokens keep working), audit log, traffic samples | The Telegram bot and FakeTLS **do not exist** in the new panel (owner decision) |

## Migration checklist

- [ ] **1. Backup first**: back up the old panel and copy `panel.db` and the
      old `.env` somewhere safe. Delete nothing until migration is done.
- [ ] **2. Install the new panel** next to the old one (different panel
      port if it is the same server): [INSTALL.md](INSTALL.md). Do not
      create proxies yet.
- [ ] **3. Dry-run** and compare counts with the old panel:

      ```bash
      python3 scripts/migrate_from_python.py /path/to/panel.db --dry-run
      ```

      The report prints admin/subscription counts, converted FakeTLS rows,
      dropped bot keys, and TAG + domain/IP status.
- [ ] **4. Generate and review the import file**:

      ```bash
      python3 scripts/migrate_from_python.py /path/to/panel.db --out migration.sql
      ```

      The file contains secrets and password hashes; keep it private and
      delete it after importing.
- [ ] **5. Apply to PostgreSQL** (single transaction, safe to re-run):

      ```bash
      docker compose exec -T postgres psql -U mtproxy -d mtproxy < migration.sql
      docker compose restart backend
      ```

- [ ] **6. Verify**: sign in with the old username/password; compare proxy
      count, links (both IP and domain variants), sponsored TAG and expiry
      dates against the old panel; really test one link in Telegram (each
      subscription also has a connection-test button).
- [ ] **7. Cut over**: stop the old panel so two panels never reconcile the
      proxy container at the same time. The proxy port (443) belongs to the
      new panel from now on; the first subscription change recreates the
      official container with the same secrets and users are not cut off.
- [ ] **8. Clean up**: delete `migration.sql`; keep the old backup for a
      few weeks, then delete it.

## Rollback

As long as the old panel and its `panel.db` are untouched, rollback is:
stop the new panel (`scripts/uninstall.sh` — its data is preserved) and
start the old panel again. If you changed a subscription in the new panel,
apply the same change in the old one so the secrets stay identical.

## Notes

- Old traffic samples (`samples`/`port_samples`) migrate too; skip them
  with `--skip-samples`. JSON output: `--format json`.
- The official engine caps at 16 active secrets per port; if the old panel
  had more active (e.g. via FakeTLS), manage the extras in the new panel
  after migrating.
- Sale-plan volume/IP/coefficient are recorded terms; the official engine
  meters traffic per instance/port, not per user (stated plainly in the
  README too).
- HTTP Basic auth does not carry over (removed); API tokens do.
