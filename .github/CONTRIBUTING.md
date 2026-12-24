# Contributing

Thanks for your interest in the MTProxy Panel.

## Development setup

Backend (Go 1.23+; PostgreSQL + Redis needed to run, not to unit-test):

```bash
cd panel/backend
go vet ./...
go test ./...
DATABASE_URL='postgres://mtproxy:pass@localhost:5432/mtproxy?sslmode=disable' \
REDIS_URL='redis://localhost:6379/0' \
PANEL_USERNAME=admin PANEL_PASSWORD='change-me-please' \
PANEL_ENC_KEY="$(openssl rand -hex 32)" \
go run ./cmd/server
```

Frontend (Node 22+):

```bash
cd panel/frontend
npm ci
npm run dev        # Vite on :5173, proxies /api and /ws to :8080
npm run typecheck
npm run build
```

Full stack exactly as production:

```bash
cp .env.example .env   # replace every CHANGE_ME, chmod 600 .env
docker compose up -d --build
```

See `docs/en/TESTING.md` for what the test suites cover and
`docs/en/ARCHITECTURE.md` for how the pieces fit together.

## Ground rules (product decisions, not preferences)

- **Official MTProxy only.** No FakeTLS/telemt engine, no other proxy cores.
- **No Telegram notification bot.** It was removed by owner decision and
  does not come back.
- **Sponsored proxy/TAG stays**, and **every link ships in both IP and
  domain variants**.
- **Honesty over features**: the official engine meters traffic per
  instance/port, not per user. Volume/IP-limit/coefficient are recorded plan
  terms — never present them (or anything else) as enforced/measured when
  they are not. No fake data, no dead buttons, no fake success: if Docker
  apply fails, the API and UI say so with the real error.
- Persian (RTL) is the default UI language; English (LTR) must stay
  complete. Every user-visible string goes through `panel/frontend/src/lib/i18n.tsx`.
- The backend ⇄ frontend contract is `docs/en/API_CONTRACT.md`. Change the
  contract, the Go handlers and the React client together.
- SQL migrations live in `panel/backend/internal/repositories/migrations/`
  (embedded in the backend, single canonical copy) — never edit an
  already-released migration.

## Pull requests

- Run `go vet ./... && go test ./...` (panel/backend and node/agent) and
  `npm run typecheck && npm run build` (frontend) before opening a PR; CI
  runs the same checks.
- Shell scripts: `bash -n scripts/*.sh` must pass; keep them POSIX-ish bash
  with `set -euo pipefail`.
- Describe the user-visible change and how you verified it (live server,
  mock, unit test — say which).
- Never commit real secrets, `.env` files, backups, migration output or
  proxy secrets. `.env.example` placeholders only.
- Keep changes small and in their proper place: handlers in
  `panel/backend/internal/handlers`, business logic in `services`, pages in
  `panel/frontend/src/pages`, docs in `docs/fa/` and `docs/en/` where the guide exists in
  both.
