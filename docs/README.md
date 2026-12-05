# Documentation

Everything you need to run, upgrade and troubleshoot the panel. Every English
guide has a Persian counterpart (`*.fa.md`).

## Setup

| Topic | English | فارسی |
|---|---|---|
| Install on Ubuntu/Debian | [INSTALLATION.md](INSTALLATION.md) | [نصب](INSTALLATION.fa.md) |
| Upgrade in place | [UPGRADE.md](UPGRADE.md) | [ارتقا](UPGRADE.fa.md) |
| Post-install checklist | — | [POST_INSTALL.fa.md](POST_INSTALL.fa.md) |
| Troubleshooting | [TROUBLESHOOTING.md](TROUBLESHOOTING.md) | [عیب‌یابی](TROUBLESHOOTING.fa.md) |

## Reference

| Topic | English | فارسی |
|---|---|---|
| Architecture | [ARCHITECTURE.md](ARCHITECTURE.md) | [معماری](ARCHITECTURE.fa.md) |
| HTTP API | [API.md](API.md) | [مرجع API](API.fa.md) |
| Backup & restore | [BACKUP_RESTORE.md](BACKUP_RESTORE.md) | [پشتیبان‌گیری](BACKUP_RESTORE.fa.md) |
| Security audit | [SECURITY_AUDIT.md](SECURITY_AUDIT.md) | [ممیزی امنیتی](AUDIT.fa.md) |
| Release history | [CHANGELOG.md](CHANGELOG.md) | — |

Project policy lives in [`.github/`](../.github): the [security policy](../.github/SECURITY.md),
[contributing guide](../.github/CONTRIBUTING.md) and [code of conduct](../.github/CODE_OF_CONDUCT.md).

## Where things live

```text
backend/     FastAPI panel — routes, auth, engines, monitoring, UI templates
config/      config.example.yaml
deployment/  docker-compose.yml
docs/        this documentation (+ screenshots/)
scripts/     install, update, status, logs, menu, uninstall
tools/       throwaway dev helpers (not part of the product)
```

Runtime data (`panel-data` volume, `backups/`) is created on the server and
never committed.
