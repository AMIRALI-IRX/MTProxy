# MTProxy Panel — Frontend

React 18 + TypeScript + Vite + Tailwind CSS 3 + Recharts + Lucide Icons.
Implements `../../docs/en/API_CONTRACT.md` exactly (base `/api/v1`, session cookie,
`X-CSRF-Token` on mutations, WebSockets `/ws/monitoring` and `/ws/logs`).

- Bilingual Persian (RTL, default) / English (LTR), dark/light themes,
  persisted in `localStorage`. Vazirmatn is bundled via `@fontsource/vazirmatn`
  (no external CDN — works offline).
- No Telegram notification-bot UI, no FakeTLS/engine/TLS-domain UI.
  Sponsored TAG is kept; every proxy link has IP + domain copy buttons.
- All numbers come from the API; traffic is per-instance/port, not per-user
  (stated in the UI where traffic is shown).

## Develop

```bash
npm install
npm run dev      # Vite on :5173, proxies /api and /ws to http://localhost:8080
```

## Build

```bash
npm run build    # tsc -b && vite build  ->  dist/
```

Serve `dist/` from the Go backend (SPA fallback to `index.html`) or any
static host that also proxies `/api` and `/ws` to the backend.
