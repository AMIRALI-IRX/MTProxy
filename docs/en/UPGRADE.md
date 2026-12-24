# Upgrading the MTProxy Panel (Go)

Persian version: [../fa/UPGRADE.md](../fa/UPGRADE.md)

## Standard procedure

```bash
cd mtproxy-go
bash scripts/update.sh
```

The script, in order: takes a full host backup (`backups-host/<timestamp>/`),
runs `git pull --ff-only` when this is a git checkout, rebuilds the images,
restarts the services, and verifies panel health. Data volumes
(PostgreSQL, Redis, panel backups) are never touched; users and proxy links
stay as they are, and the official MTProxy container keeps running during
the panel update. Database migrations apply automatically at backend
startup.

## Before updating

- Also take a manual backup and download it: `bash scripts/backup.sh`
- Take an in-panel backup too (Backups page, or `mtproxy panel-backup`)
  and keep the file.
- Make sure you still have the current `PANEL_ENC_KEY`; without it an
  encrypted backup cannot be restored.
- If the new `.env.example` has new keys, add them to your `.env` (the
  updater never overwrites your `.env`).
- Read `CHANGELOG.md` for the version you are moving to — especially
  anything marked removed/changed.

## If the update breaks (rollback)

1. Read the logs: `bash scripts/logs.sh backend`
2. Go back to the previous code version and rebuild:

   ```bash
   git checkout <previous-version>
   docker compose up -d --build
   ```

3. If the database is damaged too, restore the pre-update backup:

   ```bash
   gunzip -c backups-host/<timestamp>/postgres.sql.gz | \
     docker compose exec -T postgres psql -U mtproxy -d mtproxy
   ```

   Or from inside the panel: Backups → Restore (it takes a safety backup
   of the current state first), or `mtproxy restore <name>`.

Note: a migration that already ran is not undone by checking out old code.
If a release says a migration is irreversible, the database restore above
is the rollback path — which is why the pre-update backup matters.

## Uninstall

```bash
bash scripts/uninstall.sh           # containers only; data + .env preserved
bash scripts/uninstall.sh --purge   # delete everything (typed confirmation)
```

Migrating from the old Python panel: `docs/en/MIGRATION.md` /
`docs/fa/MIGRATION.md`.
