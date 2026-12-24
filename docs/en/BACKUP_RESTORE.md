# Backup & Restore

Persian version: [../fa/BACKUP_RESTORE.md](../fa/BACKUP_RESTORE.md)

There are two kinds of backup; do not confuse them:

| | In-panel backup | Full host backup |
|---|---|---|
| Create | Backups page, or `mtproxy panel-backup` | `bash scripts/backup.sh`, or `mtproxy backup` |
| Contains | Full export of the panel tables (admins, subscriptions/secrets, settings, API tokens, audit) in a zip with `manifest.json` + SHA-256 | PostgreSQL dump (`postgres.sql.gz`) + `.env` copy + tar of the panel-backups volume + `SHA256SUMS` |
| Where | Docker `backups` volume; downloadable from the panel | `backups-host/<timestamp>/` on the server (mode 700) |
| Restore | Backups page → Restore, or `mtproxy restore <name>` | Manually with psql (below) |
| Encryption | Optional AES-256-GCM with `PANEL_ENC_KEY` | None — store the folder offline/encrypted |

**A backup is secret material.** It contains proxy secrets, password
hashes and (host backup) every key in `.env`. Never send one over chat,
email or git.

## In-panel backups

- **Create**: Backups page → Create backup, or `mtproxy panel-backup`.
  With "encrypt backups" enabled in Settings the file is AES-256-GCM
  encrypted with `PANEL_ENC_KEY`; the key itself is never inside the backup.
- **List & download**: Backups page (name, size, encrypted flag, SHA-256,
  time) or `mtproxy panel-backups`. Download it and keep it off-server; a
  backup that only exists on the same server is not a backup.
- **Automatic backups**: enable in Settings (interval hours, retention
  count, encryption). Retention only prunes old *automatic* backups;
  manual and safety backups are never auto-deleted.
- **Restore**: Backups page → Restore, or `mtproxy restore <name>`. A
  **safety backup** of the current state is taken first and the import runs
  in one transaction; if the safety backup fails, the restore aborts.
  Afterwards the proxy containers are reconciled with the restored data
  (`mtproxy restore` does this for you; from the UI, make any small
  subscription change or press proxy Start on the dashboard). You may need
  to sign in again.
- An encrypted backup only opens with the same `PANEL_ENC_KEY`. Keep the
  key separately and offline; losing it makes those backups unrestorable.

## Full host backup

```bash
bash scripts/backup.sh            # → backups-host/<timestamp>/
mtproxy backups                   # list host backups
```

Taken automatically before every update (`scripts/update.sh`). Manual
database restore:

```bash
gunzip -c backups-host/<timestamp>/postgres.sql.gz | \
  docker compose exec -T postgres psql -U mtproxy -d mtproxy
docker compose restart backend
```

`env.copy` in the backup folder is your `.env` (all keys included); to
rebuild a server from scratch, copy it back to `.env` (mode 600) and run
`docker compose up -d --build`. Verify files with
`cd backups-host/<timestamp> && sha256sum -c SHA256SUMS`.

## Good habits

- Before an update and before any big change: one in-panel backup +
  download it.
- Turn on automatic backups and test a restore on a spare/temporary server
  once in a while; an untested backup is a hope, not a backup.
- Keep `PANEL_ENC_KEY` and the latest backup in two different places.
