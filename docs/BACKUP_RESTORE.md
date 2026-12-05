# Backup and Restore

## What a backup contains

A backup is a zip of the panel database: admins, subscriptions (including proxy secrets), settings and the audit log — plus a SHA-256 checksum for integrity. **Treat backups as secrets**: anyone with the file has working proxy credentials.

## Create

- Panel: Backups → Create backup
- Terminal: `mtproxy backup`
- Automatic: enable scheduled backups in Settings (interval + retention are configurable); they run inside the panel

## List and download

- Panel: Backups section (download button per backup)
- Terminal: `mtproxy backups`

## Restore

- Panel: Backups → Restore (super admin only)
- Terminal: `mtproxy restore <backup-name>`

Restore always creates a **safety backup of the current state first**, then replaces the database. The panel must restart to apply it (the terminal command restarts it for you). Running proxy containers keep their current secrets until the next subscription change re-applies the restored data.

## Good practice

- Download a backup off-server after big changes
- Before upgrading, create a manual backup
- The `.env` file is backed up separately by the updater (`backups/env-<timestamp>.bak`) — it is not part of panel backups

## Encrypted backups

Enable **Settings → Encrypt backups** to store every new backup Fernet-encrypted
(`mtproxy-backup-….zip.enc`). The encryption key lives only on the server — in
`PANEL_ENC_KEY` or in the `enc.key` file next to the panel database — and is
**never** inside the backup. Restoring from the panel decrypts automatically.
To decrypt a downloaded `.enc` file elsewhere you need that same key; without
it the archive is unrecoverable, so keep a separate copy of the key if you
rely on encrypted backups.

## Automatic vs manual backups

Automatic (scheduled) backups are named `mtproxy-backup-auto-…` and only those
are pruned by the retention setting. Manually created backups are never
deleted by the retention policy.
