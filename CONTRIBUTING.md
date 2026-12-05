# Contributing

Thanks for your interest in MTProxy.

## Development

```bash
pip install -r backend/requirements.txt
PANEL_DB=/tmp/panel-dev.db python -m pytest backend/tests -q
```

The panel is a single FastAPI application (`backend/app/main.py`) that serves
its own bilingual (Persian/English) web UI and manages MTProxy containers
through the Docker CLI. Keep changes small, covered by tests, and honest:
features the official MTProxy engine cannot enforce (per-user traffic
metering, per-secret IP caps) must never be presented as enforced.

## Pull requests

- Run the full test suite before opening a PR.
- Describe the user-visible change and how you verified it.
- Never commit real secrets, `.env` files or panel databases.
