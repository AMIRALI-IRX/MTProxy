# Upgrading

## Terminal (recommended)

```bash
mtproxy update
```

This backs up `.env` to `backups/env-<timestamp>.bak`, pulls the latest official MTProxy image, rebuilds the panel and restarts the services, then verifies the panel health endpoint. The panel database lives in a Docker volume and is never touched by an update.

## From a release zip

1. Download/extract the new release next to the current install (do not overwrite `.env`)
2. Copy the new `backend/`, `deployment/` and `scripts/` over the existing ones
3. Rebuild the panel from the project root:

```bash
docker compose --env-file .env -f deployment/docker-compose.yml up -d --build panel
```

> Always pass `--env-file .env`: compose needs it to resolve the host Docker group id, otherwise the panel loses access to the Docker socket.

4. Verify: `curl http://127.0.0.1:<panel-port>/health` shows the new version

## Rollback

- Configuration: restore the `.env` backup from `backups/` and re-run step 3
- Data: restore a panel backup from the panel (Backups → Restore) or `mtproxy restore <name>`; a safety backup of the pre-restore state is created automatically
