# Changelog

All notable changes to the MTProxy Panel are documented here.
Format follows [Keep a Changelog](https://keepachangelog.com/); versions
follow [Semantic Versioning](https://semver.org/).

## [0.0.1] — 2026-12-24

Version reset to **0.0.1** at the owner's order. The code is the current
complete release unchanged (the former 1.2.1 codebase: multi-node panel,
Go node agent, SSH auto-install, OBSIDIAN BLUE UI, deep-audit fixes);
only the version number changed everywhere (backend, agent, frontend,
install script, compose image tags, `.env.example`, panel footer and
docs). Future releases count up from 0.0.1 again. The history below is
kept as-is.

Source tree tidied in the same release into two clear halves: `panel/`
(the central panel: `panel/backend/` + `panel/frontend/`, the control
plane) and `node/` (the proxy node server: `node/agent/`, the data
plane — the agent is a separate program installed on each node server,
not part of the central panel), plus scripts/, deploy/, docs/ and
.github/; the root holds only README, LICENSE, CHANGELOG,
docker-compose.yml and .env.example. All guides live in docs/fa/ and
docs/en/ (the duplicate root copies and the INSTALLATION.md stub were
merged into them), community files moved to .github/, the systemd unit
to deploy/, MANIFEST/SHA256SUMS into docs/, and the duplicate root
migrations/ copy was removed — SQL migrations have one canonical home
in panel/backend/internal/repositories/migrations/.

## [1.2.1] — 2026-12-24

Deep audit pass over the whole project (backend, agent, frontend, scripts,
compose, docs). No feature removed; owner decisions unchanged (official
MTProxy only, no notification bot/FakeTLS/Telegram channel, GitHub profile
link only, short menu labels, manual node selection, SSH install without
storing the password, optional proxy title). Source stays fully editable
by the owner; no anti-tamper lock was added. `SHA256SUMS` now ships with
the package and optional manifest signing is documented in
`docs/SIGNING.md`.

### Fixed (user-reported)
- Proxies table no longer overflows the card on the left in RTL: the
  actions column is sticky inside a controlled horizontal scroll area,
  parents got `min-w-0`, and every page was checked for horizontal
  overflow on desktop and mobile.
- Node card texts are no longer garbled: metric rows and numbers/units
  are bidi-isolated (`Num` component), aligned and readable in RTL;
  dashboard and node-details cards unified.
- Sidebar footer sticks to the bottom (GitHub link + user card + panel
  version); collapsed state shows only the centered GitHub icon with a
  tooltip, no layout jump while animating, same footer in the mobile
  drawer.

### Fixed (backend)
- RBAC: explicit empty permission set no longer falls back to the role
  preset; unknown permissions no longer escalate. Admin password reset
  respects the permission ceiling and revokes the target's sessions/API
  tokens; quota self-escalation closed; last-super-admin race locked.
- Global mutation lock serializes proxy create/edit/bulk/move, settings,
  TAG, node actions and restore, so a stale deployment can no longer be
  queued after a newer one; quota and the 16-secret cap are checked
  under the lock. Group create/edit and admin delete are transactional.
- Secret counting per port fixed (groupless groups counted, expired
  excluded); reactivate/renew check capacity; bulk validates all groups
  before mutating; edit quota charged to the creator; editing an expired
  proxy no longer reactivates it; remote-node ports no longer confuse
  the master host port check; connection test does not probe central
  127.0.0.1 for remote nodes.
- Nodes: IPv6 endpoints build correct links; panel settings win over the
  local node record for links; future heartbeat timestamps cannot fake
  online; agent registration token consumption + key storage are one
  transaction; metric/log truncation is rune-safe; applied config
  version is verified (409 on mismatch); auto-select on move excludes
  the source; local-node token rotation blocked; hostile Host header
  cannot inject into the SSH install command; SSH upload now goes to a
  private `mktemp -d` directory (mode 700) instead of predictable
  `/tmp` paths.
- Backup/restore: unique names, temp+rename, repeatable-read snapshot,
  restore validation (version, tables, duplicate/oversized data),
  unknown node ids remapped to the local node before import, sessions
  revoked and local agent re-armed after restore, symlinks not followed.
- Sessions: only the SHA-256 of the session token is stored in Redis
  (existing sessions are invalidated on upgrade — everyone logs in
  again); login timing leak closed; rate limiter sweeps expired keys;
  WebSocket message cap + periodic re-authorization; Argon2/PBKDF2
  parameter bounds; expired proxy links are no longer served.

### Fixed (agent & deployment)
- Heartbeat runs in its own goroutine (long applies no longer mark the
  node offline); backoff measured from operation end; same-version
  apply verifies the live container and rebuilds if missing; queued
  stale apply/stop commands are superseded so revoked secrets are never
  revived; foreign containers are never deleted (canonical name +
  label/image check); secrets moved out of docker argv into a mode-600
  env file; container must stay running to report success; image is
  pulled before touching the existing container; key rotation survives
  a lost response (pending key); central clock offset is learned;
  redirects are not followed; config validation hardened; state fsync.
- install-agent.sh: refuses third-party/world-writable script or
  binary, re-execs from a root-only copy when run from a world-writable
  directory, stages the binary root-only and verifies sha256/arch
  before the long install, all temp files are mktemp + atomic rename,
  symlinked install paths abort, registration token scrubbed after
  registration, strict input validation.
- Scripts: `.env` is parsed, never sourced (no command execution);
  admin password no longer appears in argv; uninstall/status match
  containers exactly; backup is absolute/atomic/verified and fails
  loudly; update aborts when the backup fails; install.sh rejects
  placeholder/missing secrets, keeps `.env` at 600, validates ports and
  never writes a private/bridge IP as PUBLIC_HOST; migration output is
  written mode 600. Compose: network segmentation (only backend reaches
  postgres/redis), `TRUSTED_PROXIES` actually passed, required
  `POSTGRES_PASSWORD`, redis memory cap, `cap_drop: ALL` +
  `no-new-privileges` on backend/agent. `.dockerignore` files added so
  secrets and node_modules never enter image build contexts.

### Fixed (frontend)
- Dialog focus no longer jumps while typing; wrong current password no
  longer logs the user out; CSRF rotation after credential change is
  stored; leaving maintenance mode actually works; dashboard shows real
  traffic rates and correct memory percent; stale-data banners;
  health statuses/colors corrected; ports page no longer calls
  panel-owned ports free; sponsored secret hint is not copyable as a
  full secret; dead-end admin buttons removed; settings dirty-tracking
  fixed; network error on session check shows retry instead of login;
  GitHub link only renders for `https://github.com/...`; proxy secrets
  are masked in displayed links (copy still copies the real link);
  localized error messages for backend codes; accessibility fixes
  (labels, focus trap, aria, contrast, iOS zoom).

### Tests
- Backend: 16 new regression tests; `go build/vet/test` and `-race`
  green. Agent: new regression suites with a fake docker CLI;
  `go vet/test/-race` green, amd64+arm64 builds. Scripts: shellcheck
  clean, `scripts/test-regressions.sh` 20/20. Frontend: `npm run build`
  green. Live integration (backend + real agents + embedded
  PostgreSQL): 29/29. All 28 screenshots retaken and visually verified;
  banner rebuilt from the new screenshots.

## [1.2.0] — 2026-12-24

### Added

- **Owner GitHub profile link** (https://github.com/AMIRALI-IRX) in the
  sidebar footer, on the login page and in About (Settings + My Account),
  with an inline SVG icon and safe external-link attributes. It is
  editable in Settings → About (validated to `https://github.com/...`,
  empty hides it) and served publicly via `GET /api/v1/public/branding`
  so the login page can show it. No Telegram channel link is included,
  per the owner's decision.
- **Global command search** (Ctrl/⌘+K or the header search button):
  filter and jump to any panel page with arrow-key navigation.
- **Stale-data banner** on list pages when a refresh fails but older
  data is still shown, instead of failing silently.

### Fixed (professional audit pass)

- Async data race: a slow earlier response can no longer overwrite a
  newer one (node switching, audit search); stale data is marked.
- Settings refresh / master-node switch no longer wipes unsaved edits.
- Proxy title is truly optional on create; editing a proxy no longer
  shifts its expiry origin or sends invalid numbers (users > 16,
  negative volume/coefficient/days are rejected with a field error).
- Traffic page: live cards show a real rate (delta of the last two
  samples) instead of cumulative counters, the range total includes
  the boundary sample, CSV export respects the selected range, the
  32-proxy cap is stated, and per-proxy errors show as — instead of 0.
- Live log stream reconnects with backoff, catches up after pause,
  the badge reflects real connectivity, and auto-scroll only sticks
  when the reader is already at the bottom.
- Dialogs trap and restore focus, are labelled for screen readers,
  cannot be dismissed mid-operation (confirm dialogs, one-time token
  dialog), and nested dialogs no longer fight over body scroll lock.
- Select chevron sits on the correct side in RTL and LTR; form labels
  are associated with controls and hints/errors with `aria-describedby`;
  global visible keyboard focus; light-theme secondary text contrast;
  inputs no longer trigger iOS focus zoom; sortable headers expose
  `aria-sort`; stat bars expose `progressbar`; error toasts are
  announced as alerts, stay longer and can be dismissed.
- Account page shows quota used/total correctly; login password toggle
  is labelled in the panel language; document title follows the page.
- لوگوی برند جدید «مسیر نود» (حرف M از اتصال نودها، Obsidian Blue) در سایدبار، لاگین، فاوآیکون و README؛ فایل‌های SVG در `frontend/src/assets/` و `docs/assets/` (نسخه تک‌رنگ هم هست).
- ترتیب منطقی منو با گروه‌های «مدیریت/سیستم» و برچسب‌های کوتاه پروکسی/نود/اسپانسری/پورت (Proxy/Node/Sponsored/Port).
- سایدبار دسکتاپ پیش‌فرض باز، با دکمه جمع‌کردن آیکون‌محور و انیمیشن نرم؛ انتخاب کاربر ذخیره می‌شود. دراور موبایل مثل قبل.
- بنر رسمی از اسکرین‌شات‌های واقعی پنل: `docs/banner.png` (1920×1080) و `docs/banner-github.png` (1280×640)؛ ۲۷ اسکرین‌شات واقعی به‌روز در `docs/screenshots/`.
- اصلاحات ممیزی بک‌اند/ایجنت: خطای DB دیگر deployment خالی (حذف همه کانتینرها) نمی‌سازد؛ مصرف توکن ثبت ایجنت اتمیک شد؛ حذف ادمین توکن‌های API او را هم حذف می‌کند؛ توکن API نمی‌تواند رمز/نام کاربری را عوض یا توکن جدید بسازد؛ مجوز `sponsored.manage` واقعاً اعمال و ذخیره TAG مسیر جدا گرفت؛ رمز SSH بعد از نصب از حافظه پاک و job بعد از ۳۰ دقیقه حذف می‌شود و خواندن job مجوز مدیریت می‌خواهد؛ `X-Forwarded-For` جعلی دیگر پذیرفته نمی‌شود (`TRUSTED_PROXIES` اختیاری) و سقف بدنه درخواست اضافه شد؛ تنظیمات اول کامل اعتبارسنجی بعد ذخیره می‌شود؛ گزارش deployment قدیمی وضعیت جدید را جعل نمی‌کند؛ لینک IPv6 درست ساخته می‌شود؛ ایجنت کانتینر هم‌پیشوند دیگران را حذف نمی‌کند و خرابی دیمن Docker را سالم گزارش نمی‌دهد؛ عملیات گروهی پروکسی خطای DB را بلع نمی‌کند و فعال‌سازی پروکسی منقضی رد می‌شود؛ ناسازگاری تایپ‌های API فرانت (پورت/changed/superseded) اصلاح شد.

## [1.1.0] — 2026-12-24

### Added

- **Multi-node management**: central panel (control plane only, no Docker
  access, never relays proxy traffic) + lightweight Go node agent
  (`agent/`) on each proxy server. Nodes register with a one-time token
  and an Ed25519 keypair; every agent request is signed with replay
  protection, keys rotate daily and can be revoked from the panel.
- **Nodes section** in the panel: dashboard from real agent heartbeats,
  add-node wizard, node details with metrics charts, deployment history
  and activity log, capacity limits, maintenance mode, sync/restart,
  credential revocation.
- **SSH auto-install**: add a node by entering its IP, SSH port, username
  and password/key — the panel connects, verifies the host key
  fingerprint with the admin (TOFU), installs Docker and the agent,
  registers the node and waits for health, with live stage progress.
  SSH credentials are used only for that install and never stored.
- **Explicit node selection** when creating a proxy (panel and CLI):
  no silent default; auto-select is an explicit option. Links are built
  from the assigned node's IP/domain. Safe move between nodes with
  destination-first deployment.
- **Master-as-proxy-node switch** in Settings: choose whether the
  central server also hosts proxies (default on, so single-server
  installs and upgrades keep working) or is management-only, with a
  clear warning when active proxies still run on the master.
- **OBSIDIAN BLUE — Quantum Control UI**: new visual identity for the
  whole panel (dark default, coordinated light theme), custom brand
  logo, glass surfaces and gradient charts. All screenshots retaken.

### Changed

- Proxy containers are now managed by the node agent on each node; the
  central backend no longer mounts the Docker socket. Single-server
  installs run the local agent as a compose service.
- Permissions grew from 9 to 11 (`nodes.view`, `nodes.manage`).
- Database migrations 0002 (multi-node) and 0003 (SSH host key
  fingerprint); existing subscriptions are assigned to the local node.

## [1.0.2] — 2026-12-24

### Changed

- **Proxy title instead of customer name**: the create/edit field is now
  «عنوان پروکسی (اختیاری)» / "Proxy title (optional)" with an example
  placeholder («مثلاً: کانال فروش، مشتری ۱»), and the proxies/traffic
  table column is «عنوان» / "Title". CLI prompts and docs use the same
  wording. The database/API field stays `name` (no migration needed).
- **Title is optional**: creating a proxy with an empty title
  auto-generates one (e.g. «پروکسی 443-a1b2c3»); editing with an empty
  title keeps the current title. `mtproxy create-sub [title] [days]` and
  the interactive menu accept an empty title too.
- Screenshots refreshed with title-style sample data (no personal names).

## [1.0.1] — 2026-12-24

Completeness pass: the package now ships everything the original Python
release shipped (except the intentionally removed notification bot and
FakeTLS engine).

### Added

- **Screenshots** of the new panel in `docs/screenshots/` (all 12 pages in
  dark theme, key pages in light theme and mobile layout), embedded in the
  README with captions.
- **Full documentation set** matching the original release: `LICENSE`,
  `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `SECURITY.md`,
  `docs/SECURITY_AUDIT.md`, `API.md` + `docs/API.fa.md`,
  `BACKUP_RESTORE.md` + `docs/BACKUP_RESTORE.fa.md`,
  `docs/TROUBLESHOOTING.md` + `docs/TROUBLESHOOTING.fa.md`,
  `docs/ARCHITECTURE.md` + `docs/ARCHITECTURE.fa.md`,
  `docs/INSTALL.md`, `UPGRADE.md`, `docs/MIGRATION.md`,
  `config/README.md` (old YAML keys → `.env` mapping) and
  `tests/README.md`.
- **CI** (`.github/workflows/ci.yml`): Go build/vet/test, frontend
  typecheck/build, shell syntax and migration-script compile checks.
- **Terminal CLI parity restored**: `mtproxy subs/create-sub/del-sub/links/
  tag/host/access/diagnostics/port/password/ssl` and the interactive
  `scripts/menu.sh` (20 items) are back; `create-sub`/`links` print both
  the IP and domain links. Host-level backup commands keep their names;
  panel-level ones are `panel-backup`/`panel-backups`/`restore`.

### Fixed

- `.gitignore` now excludes `backups-host/` (it can contain a copy of
  `.env`) and generated `migration.sql`/`migration.json`.

## [1.0.0] — 2026-12-24

Complete rewrite of the Python panel (v0.0.1) in Go + React. Existing data
migrates with `scripts/migrate_from_python.py` (see `docs/MIGRATION.fa.md` /
`docs/MIGRATION.md`); proxy secrets, ports, expiry dates, admin password
hashes, API tokens, the sponsored TAG and audit history carry over, so
existing `dd` links keep working.

### Added

- **Backend**: Go 1.23 + Gin API (`/api/v1`, contract in
  `docs/API_CONTRACT.md`), PostgreSQL 16 (pgx) + Redis 7 sessions, SQL
  migrations applied at startup, WebSocket live monitoring (`/ws/monitoring`)
  and log streaming (`/ws/logs`) replacing the old SSE stream.
- **Frontend**: React 18 + TypeScript + Vite + Tailwind SPA served by nginx
  (security headers, gzip, SPA fallback). Persian RTL default / English LTR,
  dark/light themes, bundled Vazirmatn (no external assets). 11 sections:
  dashboard, proxies, sponsored, traffic, admins, settings, backups,
  logs/audit, ports, health, my account.
- **Dual links**: every proxy link is generated in **both IP and domain
  variants** (`dd` secure + classic), each with its own copy button, in the
  panel and in the terminal CLI.
- **Terminal CLI parity**: `scripts/mtproxy.sh` + interactive
  `scripts/menu.sh` — subs / create-sub / del-sub / links / tag / host /
  access / diagnostics / port / password / ssl / panel-backup(s) / restore,
  plus host backup, status, logs, update, install, uninstall. Panel commands
  log in to the local API with the env super-admin (cookie + CSRF).
- **HTTPS helper**: `mtproxy ssl <domain>` (nginx + Let's Encrypt). When the
  proxy owns port 443 the panel is served on 8443, `COOKIE_SECURE=true` and
  the direct panel port binds to localhost only.
- Full documentation set (fa + en): install, upgrade, migration, backup/
  restore, troubleshooting, architecture, API, security, contributing,
  tests; GitHub Actions CI (Go build/vet/test + frontend typecheck/build).

### Kept from the Python panel

- Official MTProxy only (`telegrammessenger/proxy`, one container per proxy
  port, recreated with exactly the active secret set — revocation is real
  and immediate; zero active proxies = no container).
- **Sponsored proxy + TAG** (@MTProxyBot) with guided registration.
- Sale plans (validity, volume, user count = real secrets, IP count,
  coefficient, custom port 443 or 1024–65535), groups, bulk operations,
  suspend/reactivate/renew/delete, expiry enforcement, real MTProto
  connection-test probe.
- RBAC: 4 roles, 9 permissions, per-admin permission switches with ceiling,
  per-admin volume quotas, disable/delete guards, password reset, session
  revocation ("sign out everywhere").
- Argon2id passwords, login lockout (5 fails / 15 min per user+IP),
  personal API tokens (shown once, SHA-256 at rest, Bearer auth).
- Monitoring: host/container metrics, per-port traffic sampling, history
  charts, CSV export, health center, service logs, audit log,
  published-ports/conflict view.
- Backups: one-click zip + SHA-256, optional AES-256-GCM encryption
  (`PANEL_ENC_KEY`, never inside the backup), scheduled auto-backups with
  retention that never deletes manual/safety backups, restore with a
  pre-restore safety backup.
- Honest limit unchanged: traffic is metered **per instance/port**, not per
  user; volume/IP/coefficient are recorded plan terms.

### Removed (owner decisions — do not re-add)

- **Telegram notification bot**: removed completely (token, chat ID, chat
  detection, connection test, event/offline switches). Migration drops its
  settings and reports them; the token is never printed.
- **FakeTLS / telemt engine**: removed completely; only official MTProxy
  `dd` links. Legacy FakeTLS subscriptions migrate to official keeping the
  same port and secret; `tls_domain` is dropped.
- HTTP Basic API auth (use session cookie + CSRF, or a Bearer API token).
- TOTP 2FA was already removed in the Python panel at the owner's request
  and stays removed.

### Changed

- SQLite → PostgreSQL, in-process sessions → Redis (with an in-memory
  fallback + loud warning if Redis is unreachable at startup).
- Configuration is environment-only (`.env`, mode 600, generated by the
  installer); the old `config/config.example.yaml` is replaced by
  `.env.example` — see `config/README.md` for the key mapping.
- `docker-compose.yml` moved to the project root (single compose file);
  only the panel port is published, PostgreSQL/Redis stay internal.
- Panel backups vs host backups are now distinct CLI commands:
  `panel-backup(s)`/`restore` (in-panel) vs `backup`/`backups` (full host
  backup in `backups-host/`).
