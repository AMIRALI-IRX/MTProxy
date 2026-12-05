# Changelog

## Unreleased

Panel **default port is now `3000`** (was `8080`) everywhere — installer, `.env`, compose, CLI, menu and docs — and an existing install keeps whatever `PANEL_PORT` it already has; `mtproxy port <n>` changes it at any time.

Terminal control finished: `mtproxy ssl status` shows the certificate plus a live HTTPS check, `mtproxy ssl renew` renews on demand, `mtproxy env` prints `.env` with secrets masked, `mtproxy ports` lists exactly which ports the provider firewall must allow, and `mtproxy version` reports the build with the panel/proxy ports. The interactive `MTProxy` menu was rewritten around these: live panel URL (http or https), proxy container state and version in the header, and every action — including certificate issue/status/renew and uninstall behind a confirmation — reachable without remembering flags.

Source hygiene: the panel now has a lint contract (`ruff`, config in `backend/pyproject.toml`) enforced in CI alongside `pytest` and `bash -n` over `scripts/`; `main.py` declares its public surface in `__all__` instead of relying on star imports; `make venv|test|lint|check` wrap the everyday commands; a `.dockerignore` keeps the build context small.

## 0.0.1 - 2026-11-04 (current release)

Version number reset to 0.0.1 at Lima's order. The code is the 0.7.0 release unchanged — Settings rebuilt as three cards with an editable sample interval, backup deletion, the professional sections pass (0.6.0), the Admins label-table hotfix (0.6.1), the sponsored TAG flow, per-admin permissions and quotas — only the version number changed (APP_VERSION, /health, panel footer, backup manifests). Future releases count up from 0.0.1 again.

## 0.7.0 - 2026-11-04

Settings & notifications rebuilt professionally, and backups can now be deleted (Lima's requests). **Settings** is no longer one long form with a cramped auto-backup row floating outside any grouping: it is three cards — *Server & links* (public host, the sponsored-TAG and bot-token states as clean status rows instead of the old run-on summary sentence, and a real **traffic sample-interval field**: the API always supported it, the panel only displayed it — it is now editable, 15–3600s), *Telegram notifications* (bot status, token, chat ID with detection, event/offline toggles as proper switch rows, connection check and test), and *Automatic backups* (enable toggle, interval/retention as labeled fields, encryption toggle) — with one full-width Save that finally confirms with a «Settings saved» toast. **Backups** gain a Delete action: a new `DELETE /api/v1/backups/{name}` endpoint (same strict filename validation as download/restore, audited as `backup.delete`) and a Delete button with a confirmation on every backup card, next to Download and Restore. All other behavior is unchanged.

## 0.6.1 - 2026-11-04

Hotfix: the Admins section showed «خطا: ROLE_LABELS is not defined». A line-replacement edit in 0.5.2 had silently swallowed four declarations that shared the edited region of dashboard.js — the `ROLE_LABELS` / `PERM_LABELS` tables and the `ADM` / `AF_EDIT` state — so the section failed while rendering even though the admins API was healthy (which is why server-side checks kept passing). The declarations are restored verbatim, the full create/edit flow was re-verified end-to-end in a browser (list renders, form opens, create succeeds, duplicate-name error surfaces correctly), and a regression test now asserts the served dashboard defines the tables.

## 0.6.0 - 2026-11-04

Every section finished to the same professional standard (Lima: «همه بخش ها حرفه ای بشه»). A full audit crawl of all eleven views (mobile width, both themes) catalogued the remaining rough edges, and each was rebuilt: **Sponsored** — the raw text dump (including a literal `TAG configured: false`) is gone; the page now opens with a status card (TAG state as a real badge, registration server/port, first-secret hint) and the bot steps as numbered step cards. **Ports** — the two-line text dump became structured info rows (public proxy port, published ports) plus one card per container with its port mappings as chips. **Backups** — the table with raw byte counts became cards: human-readable size, short SHA with the encrypted badge, Download, and a Restore action (super admins, with a confirmation) that was previously only reachable outside the UI; the danger button also renders correctly now (a theme variable carried the primary gradient over it). **Audit** — entries render as clean rows (action, actor, target, time, result badge) instead of a squeezed table. **Settings** — the public-host field gained its missing label, the bot-token placeholder no longer duplicates its label, and the bot status line states «not configured» honestly instead of a bare dash. **Health** — raw engine error strings (e.g. `Operation not permitted [Errno 1]`) are mapped to plain bilingual messages. Home, Proxies, Admins, Traffic and My Account were verified in the crawl and needed no changes. Behavior and APIs are unchanged; all figures still come from the panel's real data.

## 0.5.2 - 2026-11-04

The Traffic history page rebuilt professionally (Lima's request). The old page — one cumulative bar sketch and a raw text dump of samples — is gone. The page now opens with four stat cards for the selected range (download, upload, total, peak per-minute rate), a range switch (1 / 6 / 24 hours), and a real rate chart: per-minute download and upload series drawn as gradient areas on a retina-scaled canvas with a labeled axis and time ticks (the old chart plotted cumulative counters, which only ever climb). Below it, a per-proxy usage breakdown for the last 24 hours, grouped honestly by proxy instance/port with download/upload amounts, share meters and totals, fed by the per-port samples. A small footnote keeps the sampling facts (every minute, sample count, last update) instead of the raw dump. All figures are computed from the panel's real samples; ranges without enough samples say so instead of drawing a fake line.

## 0.5.1 - 2026-11-04 

Two layout fixes from Lima's phone review. (1) The first admin card was glued to the toolbar's blue button — measured gap: exactly 0px, because section toolbars had no bottom margin and the new cards start flush. Every section toolbar now carries a consistent 12px bottom margin; a full sweep measured all ten views at a uniform 12-13px toolbar-to-content gap. (2) The admin form had two ways out — a Back button in the toolbar and a Cancel button by Save; the toolbar Back is removed, leaving one clear exit next to Save. The role select in the form is also localized now (مدیر / اپراتور / فقط مشاهده).

## 0.5.0 - 2026-11-04 

Admins rebuilt as real account management (Lima's request). Creating an admin now opens a dedicated page (no more cramped inline row): username, password, role, a **volume quota in GB** (or unlimited), and **individual permission switches** — the owner can raise or lower each admin's access at any time, disable an account instantly (live sessions die with it), reset its password, or delete it; the admins list is clean cards showing role, quota usage with a meter, proxy count, permission count and last login. The nine permissions (view/manage proxies, traffic, monitoring, sponsored, settings, backups, audit, admins) are enforced on the server for every API route, not just hidden in the UI: sections an account lacks disappear from its menu, and direct calls answer 403. Quota is an allocation budget: the plan volumes of the proxies an admin creates count against it, exceeding it (or creating an unlimited-volume proxy on a finite quota) is refused with a bilingual 422, and deleting a proxy frees its volume. Safety rails: role/permission ceilings (nobody can grant more than they hold), no self-editing through this API, and at least one active super admin must always remain. Roles remain as one-tap presets that fill the switches. Also in this release: the login page's blue sign-in button finally renders bold in the panel font — its CSS rule had been mangled by an old edit, which silently dropped the font declaration (measured after the fix: Vazirmatn, 15px, weight 800).

## 0.4.2 - 2026-11-04 

Professional finish pass (Lima: make it a bit more professional): the panel now carries a real brand mark — a white paper-plane on the blue gradient tile — in the drawer header and on the login page, replacing the placeholder infinity glyph; both pages also ship an inline SVG favicon so the browser tab carries the product identity. The settings summary line no longer prints raw `true`/`false` values to the operator: the sponsored-TAG and bot-token states render as localized Yes/No (بله/خیر) in both languages.

## 0.4.1 — readable log/code blocks in both themes (2026-11-04) 

- Owner: «بعضی متن‌ها قابل خوندن نیس تو تم‌ها». Measured, not
  guessed: in the light theme the log block rendered pale code
  text (rgb 215,228,255) on white glass (rgba 255,255,255,.72) —
  contrast ≈1.3:1, effectively invisible. The glass sweep had
  lightened the block's background while its text color was the
  one designed for a dark terminal. Code/log blocks are now dark
  smoked glass in both themes (a terminal inset) with the pale
  code text at ≈11:1 contrast. A crawl of the text-densest views
  (logs, settings, proxies, account × both themes) found no other
  unreadable text.


## 0.4.0 — proxies default to port 443; professional copy; header controls (2026-11-04)

- **Default port is 443** (owner: «پورت دیفالت پروکسی‌ها یعنی وقتی
  می‌سازیم ۴۴۳ باشه»). On this server 443 was the school site's, so
  an SNI edge router now owns 443: the site's domain routes to the
  site (moved to an internal port, its TLS untouched), any other
  SNI routes to FakeTLS, and no-SNI traffic routes to the official
  engine. Panel edge mode (`MTPROXY_EDGE=1`): default-port groups
  bind internal ports (18443/18444, reserved against custom subs)
  while links, the create form and connection tests use 443 — the
  port clients actually dial. Custom ports are unchanged.
- **Copy pass** (owner: «متن حرفه‌ای‌تر بشه» + «چرا رو کارت‌های
  مانیتورینگ نوشته سرور؟»): the monitoring cards no longer repeat
  «سرور» on every label (پردازنده، حافظه رم، دیسک، آپتایم، نمودار
  مصرف منابع), and the whole panel now says پروکسی instead of the
  leftover اشتراک in both languages; section names cleaned
  (لاگ رویدادها / Audit log, …).
- **Theme and language moved to the header**, opposite the Menu
  button, and removed from the drawer (owner's layout order).


## 0.3.7 — readable text + a faster panel (2026-11-04)

- **Unreadable text, root-caused**: the `--mut` alias was declared
  once on `:root` as `var(--muted)`, which froze it at the dark
  theme's gray in BOTH themes — every label using it rendered pale
  gray on light glass. The alias is now re-anchored per theme, the
  muted tokens gained contrast, and the glass under text is denser
  (cards .55→.66 dark / .56→.74 light alpha).
- **Speed**: responses are gzip-compressed (the inlined dashboard
  document drops 283 KB → 149 KB on the wire); backdrop blur —
  the most expensive effect on phone GPUs — is removed from all
  micro surfaces (badges, chips, pills, icon chips), mobile blur
  radii are cut (cards 8px, header 12px), and the endless 1.8s
  pulse animation is gone. Full re-audit: still zero solids,
  zero overflow, zero JS errors.


## 0.3.6 — full self-audit + the last chip (2026-11-04)

- Owner asked for a complete check («خودت یه چک کامل بکن»): an
  automated crawl of all 11 views in both themes at phone size,
  measuring every surface's computed background. One find: the
  SELECTED chip (.chip.active) was still a solid accent slab —
  now a glass accent tint in both themes. Final audit after the
  fix: every surface glassy, zero solids, zero horizontal
  overflow, zero JS errors, both themes.


## 0.3.5 — glass consistency sweep (2026-11-04)

- Owner: «بعضی جاها هست بعضی جاها نیس، این تو چشم می‌زنه» — a sweep
  for every remaining solid background found six more: `.chip`,
  `.pill`, `.track` (the second progress track), `.mon-chip`, and
  the drawer's close button now use the same glass recipe as the
  badges; the drawer backdrop blurs (4px) like the modal backdrop.
  After this sweep every surface background in the panel is glass,
  a semantic accent, or a gradient button — no solid islands left.


## 0.3.4 — glass everywhere, ambient that stays, link un-stuck (2026-11-04)

- **The link is no longer glued to the buttons** (owner: «چرا لینک
  چسبیده به اون گزینه‌ها»): the done sheet's sticky action bar
  actually OVERLAPPED the link row by 5px (measured) whenever the
  sheet content nearly filled it. The done actions are no longer
  sticky; the link row and the bar now sit 18px apart, both themes.
- **Why the monitoring cards looked solid**: the ambient environment
  used `background-attachment: fixed`, which Android Chrome ignores —
  the glow scrolled away and the translucent cards had plain black
  behind them. The environment is now a real fixed layer
  (`body::before`) with a fourth mid-viewport field, so every card
  at any scroll depth has light behind it to refract.
- **Glass everywhere**: the last solid islands joined the system —
  stat icon chips, meter tracks, badges, log/code blocks (smoked
  glass), the done-check medallion, and the login's neutral buttons.


## 0.3.3 — the create-done sheet, un-clumped (2026-11-04)

- From the owner's phone screenshot: on mobile the done sheet's three
  actions were squeezed into one row — 98px wide, 75px tall, labels
  wrapping into blocks — with the link row tight beside them. On small
  screens the actions now stack full-width at 48px, the modal backdrop
  blur is gentler, and the copy button can no longer be squeezed.
  The fix lives in the shared layer, so it applies to both themes
  (verified in light, the owner's theme in the screenshot, and dark).


## 0.3.2 — glass that works on every Android (2026-11-04)

- **The glass no longer depends on color-mix().** On the owner's
  Android the cards rendered flat: his browser drops `color-mix()`,
  so every glass background vanished and the solid base color won.
  All surfaces now use literal rgba() backgrounds (supported
  everywhere), with color-mix kept only as an enhancement.
- **Android pack:** font boosting disabled (`text-size-adjust`),
  lighter backdrop blur on small screens (the 20–30px stack is what
  makes Android GPUs jank and flicker), tap highlight removed,
  overscroll contained, and `vh` fallbacks before every `dvh` rule.
- Verified at a true 360px phone viewport: glass computed from the
  rgba layer, no horizontal overflow on any page.


## 0.3.1 — glass, intensified (2026-11-04)

- The owner asked for *much* more glass: surfaces are far more
  translucent now (cards 55%, header 42%, drawer/modal in the same
  range), blur and saturation are stronger (20–30px, ×1.6–1.7), the
  ambient light fields are brighter and visibly shine through the
  surfaces, and cards carry a diagonal specular sheen plus brighter
  edge light. Both themes verified visually; text contrast preserved.


## 0.3.0 — Morphing Glass 2.0 (2026-11-04)

- **Full visual transformation to the Morphing Glass 2.0 system**, at
  the owner's explicit order (reversing his earlier no-glass decision):
  a cinematic ambient environment (violet/arctic/cyan light fields over
  the base background, fixed), layered glass materials built on the
  existing tokens — frosted header, liquid-glass cards, smoked drawer,
  floating modals/menus/toasts — specular inset highlights, translucent
  1px borders, an 18px radius scale, liquid buttons with a light-sweep
  hover, glass form fields with a soft focus ring, and spring-eased
  motion (view entrances, menu pops, modal rise). Dark is the cinematic
  theme; Light is a crystal theme designed separately, not an inversion.
  `prefers-reduced-motion` is respected, surfaces fall back to solid
  where backdrop-filter is unavailable, and blur is confined to major
  surfaces for phone performance. Every page and component inherits the
  one system — nothing about behavior, routes or data changed.


## 0.2.0 — the bot becomes a remote control; custom ports tell the truth (2026-11-04)

- **Telegram bot console** — the bot is now a real remote control for the
  owner chat: an inline-button menu (status · proxies · create · help),
  a proxy list, and a card per proxy showing status, expiry and 24-hour
  traffic, with buttons for the connection link, a connection test,
  suspend/reactivate, +30-day renewal and delete (with a confirm step).
  Creating from Telegram is a two-tap wizard: send a name (or «تصادفی»
  for a random one), pick 7/30/90 days or unlimited, and the bot builds
  the proxy and returns its link. Every bot action is audit-logged as
  `telegram`. Strangers still only get their chat ID from /start.
- **Custom ports are validated before they are sold.** Creating or
  editing a proxy on a port that another service already occupies on
  the server (the classic case: 443) now fails up front with a clear
  bilingual 422 instead of storing a proxy whose container can never
  start. The check binds the port from a throwaway host-network
  container; ports already belonging to a proxy group stay allowed.
- **Apply reports per port and the UI believes it.** Apply results now
  carry `failed_ports`, one bad port can no longer hide behind a global
  flag, and the create/edit/action flows show "the proxy did not start"
  with the reason instead of a success toast.
- **Buttons, one size system** — mini buttons are 40px with 13px text,
  row-menu items are 44px rows, and the ☰ row button is a full 44px
  target, so everything is comfortably tappable on a phone.


## 0.1.5 — three buttons that did not work, fixed (2026-11-04)

- **Test connection actually tests now.** A proxy on the default port
  stores port 0, and the connection probe dialed port 0 — an instant
  refusal, whatever the proxy's real state. The probe now dials the main
  port like every other code path (regression-tested). The owner's own
  active proxy was re-tested live: it answers Telegram for real.
- **Copy really copies.** Over plain HTTP the browser has no Clipboard
  API, and the copy button showed «Copied ✓» without copying anything.
  Both copy paths now share one helper with a real fallback (select +
  copy inside the tap) and an honest «Not copied!» when even that fails.
- **The Telegram bot answers.** It used to be send-only, so pressing
  Start in Telegram met silence. The panel now long-polls the bot:
  /start replies with the chat's ID (that is how setup learns it),
  /id answers anyone, and /status reports the panel — owner chat only.


## 0.1.4 — traffic lives on the card (2026-11-04)

- **Traffic on the card** — the proxies list's Plan column is now a
  **Traffic** column: every card shows its port's last-24-hours
  download/upload totals inline (the list API carries them, computed from
  the per-port samples). Tapping the number still opens the detailed
  chart. Traffic accordingly left the three-line row menu, which now
  holds copy link, test connection, edit and delete.


## 0.1.3 — random name means a random string (2026-11-04)

- The 🎲 Random name button in the create/edit form no longer invents a
  person's name — it fills the field with a random 10-character string of
  lowercase letters and digits (e.g. `vdlkzv1568`), a plain placeholder
  tag for the proxy.


## 0.1.2 — the row menu opens where it fits (2026-11-04)

- **Row-menu placement fix** — the proxies' three-line menu always opened
  downward, so on a phone, for rows near the bottom of the screen, it ran
  off the edge and could not be fully seen or used. It now measures the
  space first and flips upward when there is not enough room below.


## 0.1.1 — everything in its place (2026-11-04)

- **My account has its own page** — the Admins & roles page held the whole
  personal account block (profile, change username/password, sessions,
  API tokens) on top of the admin list. It now lives on a dedicated
  **My account** page in the drawer's account group; Admins & roles is
  only admins and roles.
- **One three-line menu per proxy** — each proxy row's five action buttons
  (copy link, traffic, test connection, edit, delete) are now a single ☰
  button opening a dropdown menu; the cards are clean again.
- **Random name, inside the name field** — the create/edit form's customer
  name row carries a 🎲 Random name button that fills the field with a
  random full name (Persian names in the Persian UI, English in English).
- Fixed a per-proxy traffic lookup for default-port proxies (stored port
  0 now resolves to the main port, as everywhere else in the panel).
- The redundant **Load** buttons are gone from the Proxies, Traffic,
  Admins, Settings and Ports pages — opening a page loads its data, and
  the panel keeps it fresh on its own.


## 0.1.0 — the professional package (2026-11-04)

Four real capabilities plus a design refresh, on top of the single-proxies
0.0.1 base:

- **Connection test per proxy** — every proxy row has a Test button that
  probes the proxy for real: for the official engine it performs the full
  MTProto obfuscation handshake with that proxy's own secret and requires
  Telegram's `resPQ` answer echoing the probe's nonce (cryptographic proof
  the secret is accepted and a data center answers — no server "hello"
  exists in this protocol, so anything weaker would be theatre). FakeTLS
  proxies get a TCP + TLS handshake check, reported as such.
- **API tokens** — each panel admin can mint personal tokens for scripts
  and automation in My account: shown once, stored only as a SHA-256 hash,
  revocable, last-used tracked, and bound by the owner's role as Bearer
  credentials.
- **Per-proxy traffic** — the sampler records traffic per published port;
  each proxy's detail shows its own download/upload rate chart and
  24-hour totals.
- **Live log streaming** — the service-log tab streams the proxy
  container's logs live over server-sent events (initial tail, then new
  lines), with the text search still applied; streaming stops
  automatically when you leave the page.
- **Design refresh** — richer color in both themes: deeper surfaces,
  gradient primary actions and brand mark, soft shadows, tinted table
  headers — the layout, alignment and content are unchanged.


## 0.0.1 — one thing: proxies · modular codebase · the name is MTProxy

- **One concept — proxies (owner's order):** the Users registry added in 0.1.0 is removed again. There is exactly one page and one list — **Proxies** («پروکسی‌ها») — and the customer is simply the name on the proxy, as it was before 0.1.0. The users API, the assignment fields and the second list are gone; everything else from the 0.1.0 entry below (session revocation, persisted lockout, encrypted backups, quick stats, bulk operations) stays.
- **Modular codebase:** the single-file backend is split into a package — `config`, `db`, `security`, `engines`, `notify`, `monitoring`, `backups`, `schemas`, one route module per area under `api/`, and the panel's frontend as real files (`ui/login.html`, `ui/dashboard.html`, `ui/dashboard.css`, `ui/dashboard.js`) assembled at runtime. `main.py` only wires the app together. Same behavior, same API, full test suite green.
- **The name is MTProxy, completely:** the terminal CLI is `mtproxy` (`scripts/mtproxy.sh`; the old `mtproxy-pro` command remains as an alias), the license and docs say MTProxy, and the release archive's top folder is `mtproxy/`. Internal runtime identifiers (container names, `/opt/mtproxy-pro`, the data volume) are unchanged so existing installs upgrade in place.
- **Version number set back to 0.0.1** (owner's order); the earlier 0.0.1 entry further down records the original numbering reset.

## 0.1.0 — free & open-source edition: users registry, session control, encrypted backups

- **Users registry (new page):** people you give access to — display name, Telegram ID/username, contact, notes, status — with connections assigned per user, cascade suspend/activate (suspending a user suspends their connections on the real proxy), CSV export and import. Subscriptions can be assigned to a user in the create/edit form and show their user in the list.
- **Security:** login lockout is now persisted in SQLite (survives restarts); sessions carry a per-admin epoch — admins can revoke all sessions for an account (Admins page) or their own ("Sign out everywhere" in My account), and changing your password revokes existing sessions; the session cookie is Secure-flagged automatically behind HTTPS.
- **Dashboard quick stats:** total / active / inactive proxies and failed health checks at the top of the home page.
- **Bulk operations** on the subscriptions page (select rows → suspend / reactivate / delete, with confirmation).
- **Encrypted backups:** optional Fernet encryption with the panel's own key (Settings → "Encrypt backups"); restore handles encrypted archives transparently; automatic-backup retention now only prunes automatic backups — manual backups are never deleted silently (auto backups are named `mtproxy-backup-auto-…`).
- **`mtproxy` CLI alias** installed alongside `MTProxy` / `mtproxy-pro`.
- **Docs:** README reframed as the free & open-source edition, `CODE_OF_CONDUCT.md`, English `docs/ARCHITECTURE.md`, and `SECURITY_AUDIT.md` added.

## 0.0.2 — filled cards, rounded header, GitHub-ready

- **Monitoring cards:** the free space inside a stat card now spreads evenly between its rows instead of collecting in one empty pit under the value.
- **Header:** the bar behind the menu button is rounded (16px) with a full border, like the cards below it — no more sharp corners.
- **Repository:** README refreshed for the current feature set (two engines, Telegram event notifications, My account, health center), current screenshots (monitoring, create, my account), MIT license, and a CI workflow that runs the test suite on every push.

## 0.0.1 — version numbering restarted

- **Version reset (owner's order):** the panel's version numbering restarts at **0.0.1**. The codebase is the same as the previous release (3.21.1 in the old numbering) — only the version number changes: `/health`, the panel footer and backup manifests now report 0.0.1, and future releases count up from here. The entries below keep the old numbering for history.

## 3.21.1 — unstuck Save buttons, filled gaps, honest health states in the panel's language

- **Sub-panel action buttons (My Account / Settings):** they rendered content-width (74px) and, in the change-username panel, sat with 0px of air under the password field — literally stuck to it. Sub-panels are now flex columns with a flexible spacer above the action: buttons are full-width, pinned to the panel's bottom (aligned across the two-column layout), and always keep at least 14px of breathing room. The Settings host input now fills its row instead of leaving a short stub and dead space.
- **Health center — idle is healthy:** with zero active subscriptions the proxy is off *by design*, so the container/port checks report OK "Idle — no active subscriptions" and the overall status can be Healthy; FAIL is reserved for the real breakage (subscriptions exist but the proxy is down). All check details are now produced in the panel's language (FA/EN) with localized digits, the overall pill sits in the section toolbar next to the title, and the footer timestamp is a formatted local date/time instead of a raw ISO string.

## 3.21.0 — full debug pass + a real Telegram bot + professional My Account & Settings

- **Bug (found by the full debug): ghost subscription resurrected on restart.** `init_db` re-seeded `user-1` from the legacy environment secret on *every* start with an empty subscriptions table — so after all subscriptions were deliberately deleted, the next panel rebuild brought the ghost row back, without a running container. Seeding is now a one-time first-install migration guarded by a settings marker, and the live ghost row was removed.
- **Telegram bot is real now.** The token/chat fields saved fine and a test send worked, but nothing ever fired a notification: the only automatic message was the hourly "container down" alert, behind a separate toggle — and it would even fire while the panel was idle by design. Now: event notifications for subscription created / suspended / reactivated / renewed / deleted, manual and automatic backups, expiry warnings (3 days, 1 day, expired — each announced once), and the down-alert only when active subscriptions exist. New: **bot connection check** (getMe — the panel shows the bot's @username), **automatic Chat ID detection** (message your bot, tap Detect, pick your chat), and an honest status line that surfaces Telegram's own error (e.g. Unauthorized) instead of failing silently.
- **Health center:** with zero active subscriptions the container/port checks now report WARN "idle — no active subscriptions" instead of FAIL — idle is a state, not a breakage.
- **My Account, professionally laid out:** profile header (avatar initial, username, role badge) and the change-username / change-password forms as separate labeled sub-panels (side by side on wide screens, stacked on phones). Env-managed bootstrap accounts get an honest note and disabled fields, pointing at the terminal menu.

## 3.20.0 — aligned cards with no dead space + single-column menu + change username/password in the panel

- **Monitoring cards aligned, no empty space (Lima's screenshot):** cards in a row share one height again (aligned edges), but each stat card's bottom line is pinned to the card's bottom (`margin-top:auto`), so the extra room sits between the value and the bottom line instead of an empty pit under the card — measured on a 360px phone viewport: row height difference 0px, bottom gap = card padding (14px) on every card, including uptime.
- **Self-updating page:** the dashboard already polls `/health` every cycle; when the server version changes after a deploy, the page reloads itself once (unless a dialog is open) — an open tab can no longer keep showing the previous build's layout.
- **Terminal menu:** item descriptions moved onto the same line as the item (single column, right-aligned numbers, slimmer header) — the old two-column layout wrapped and split words on phone terminals.
- **My account (Admins page):** change your own **username** and **password** from inside the panel. Both changes require the current password and are audit-logged; sessions carry the username, so a username change signs you out to sign in with the new name. The installer/bootstrap account (no DB row) is shown read-only with a pointer to the terminal menu.

## 3.19.0 — no dead space in the panel + full professional terminal menu

- **Whitespace pass:** cards now size to their content (the old `height:100%` grid rule stretched every card to its tallest row-mate — e.g. the uptime card carried ~50px of empty bottom); grid rows no longer stretch, and paddings/margins/gaps, table cells, code blocks, the chart and the drawer were tightened across every page.
- **Terminal menu completed (`MTProxy`):** the old pre-panel capabilities are back, panel-era style — list/create/delete subscriptions (create prints the connection link), show connection links, sponsored TAG setup, diagnostics — alongside the new panel commands (update, port, password, SSL, public host, access info) and backups/restore, in a grouped professional menu. Matching subcommands added to `mtproxy-pro`: `subs`, `create-sub`, `del-sub`, `links`, `tag`, `host`, `access`, `diagnostics`.

## 3.18.0 — last proxy can be deleted + logging center completed + terminal CLI rework

- **Delete/suspend the last proxy now works:** the "At least one subscription must remain" guard is gone, and applying an empty subscription set stops/removes the proxy containers instead of refusing — a suspended or deleted last secret is no longer served.
- **Logging center completed:** the audit log is searchable (actor/action/target/IP) and filterable by result, server-side; service logs get a live text search with a match counter.
- **Terminal CLI rebuilt around real admin tasks:** `mtproxy-pro` (globally `MTProxy`) now offers update, panel-port change, admin-password change, Let's Encrypt SSL for the panel, backups list/create/restore, status/logs/health — and the interactive menu was rewritten to match (the old menu still managed the pre-panel secret file). Restore via CLI creates a safety backup through the API and restarts the panel.
- **Documentation set completed:** INSTALLATION, UPGRADE, API, BACKUP_RESTORE and TROUBLESHOOTING guides, each in English and Persian, linked from the README.

## 3.17.0 — create/edit buttons fixed + flat professional redesign

- **Bug fix (regression from 3.16.0):** the helper functions behind the status switch and the proxy-type selector were lost in an earlier edit, so the Create proxy and Edit dialogs failed before opening. Both are restored, and a new regression test verifies that every click/change handler named in the markup is actually defined.
- **Create/edit dialogs:** the action bar now stays pinned at the bottom of the sheet on mobile, and the plan fields keep a two-column layout so the form fits without hunting for the Create button.
- **Subscriptions page:** status is shown as a color badge (active / suspended / expired), and an empty list now shows a proper empty state with a create button.
- **Design pass:** gradients, glows and glass blur removed throughout — solid surfaces, 1px borders, subtle shadows, tighter corner radii (cards 12px), a flat header and solid accent buttons, for a quieter, hand-built admin look in both themes.

## 3.16.4 — login page light theme fixed

- The login page background gradient and card gradient were hardcoded dark colors, so switching to the light theme turned the card white but left the page near-black. Both now run on theme variables (`--bg2`/`--bg`, `--card2`/`--card`, `--cardshadow`) that flip with the theme: the light login page is now light end to end, and the dark theme is unchanged.

## 3.16.3 — stat-card icon/text layout

- Monitoring cards restructured: the icon and the label now share one header row (vertically aligned), and the value, meter and sub-line span the full card width beneath it. No more side column with empty space beside the texts — in RTL the value and sub-line now start flush at the right edge (measured: right gap = card padding only).

## 3.16.2 — overview placement + empty-space fix

- **Subscription overview moved** from the home page to the **Subscriptions page** (where proxies are created), at the top above search and the list. The Needs-attention card stays on the home page.
- **Empty space fixed** — removed the forced card min-heights (138px cards, 38px value slots, 42px sub slots) and the stretched equal-height rows; cards now size to their content. Card padding unified at 18px and section/grid spacing tightened (monitoring cards: 167px → 134px tall on phones, download/upload cards 108px).

## 3.16.1 — monitoring cards two per row

- The six server-monitoring cards (CPU, RAM, disk, uptime, download, upload) are now arranged **two per row** at every screen width, with equal heights per row; on phones the cards use a compact fit (smaller icon and value) so nothing overflows.

## 3.16.0 — professional sales overview

- **Subscription overview on the home page** — live counts from the real subscription data: total customers, active, expiring within 7 days, expired or suspended.
- **Needs-attention card** — expired and soon-expiring customers are listed on the home page with status badges and one-tap actions: **Renew +30 days** (extends from the current expiry, reactivates expired subscriptions, applied to the real proxy via the group-aware update) and **Edit**.
- **Subscriptions page** — search by customer name, filter by status (all/active/suspended/expired), expiry shown relatively with color coding (days left / expires today / expired), and a **Copy link** button on every row.

## 3.15.0 — Android button sizing fixed + professional Logging system

- **Button sizing on small screens** — all buttons now share a uniform 44px (48px on mobile toolbars) touch target with centered content; toolbar action groups become equal-width 2-column grids on phones (the service controls were 110/110/110x75/350px before), validity chips are an equal-width grid, modal action buttons split the row evenly, and the old uneven `flex:1` wrap rule is gone.
- **Logging system** — the service logs leave the home page. The Audit page is now the **Logging system** («سیستم لاگینگ») with two tabs: **Service logs** (line count 100/200/500, optional 10-second auto-refresh) and **Audit log**. Opening the section loads both.

## 3.14.0 — professional home: load chart, traffic cards, clean status

- **Server load chart** — the home page gains a real history chart (CPU + RAM, sampled every minute into the samples table, `GET /api/v1/host/history`) with a system line (CPU model, kernel).
- **Traffic on the home page** — Download and Upload stat cards with cumulative totals from the proxy's real NetIO counters plus current rates computed from the samples (`traffic` in `GET /api/v1/proxy/status`).
- **No more raw JSON on the home page** — service controls now show a clean three-line summary; the full status JSON lives behind a collapsed "Technical details (JSON)" toggle.

## 3.13.5 — monitoring shows the real server (host) metrics

- **Server monitoring now measures the HOST, not the container** — the four home-page stat cards are Server CPU %, Server RAM (used/total + %), Server disk (used/total + %) and Server uptime (live ticking), sampled from /proc and statvfs and served as `host` in `GET /api/v1/proxy/status`. The uptime card's sub-line keeps the proxy state visible.
- Fixed the meter fills: they referenced theme variables that no longer exist, so the bars rendered empty; a variable-alias rule restores the gradient fills, the card accent bars and the live chip colors.
- First paint no longer shows a dash for CPU: the first sample is measured instantly.

## 3.13.4 — monitoring redesign, tighter login, links fixed to live subscriptions

- **Monitoring section redesigned** — the home-page server monitoring is now a proper stat strip: live chip in the header and four icon stat cards (proxy status, Docker, CPU, memory) with gradient meters; the grid no longer stretches the cards with empty space.
- **Login card tightened again** — after the 2FA field removal the card is compact (437px) with no leftover empty space.
- **Real bug fixed: stale secret in the main links** — `GET /api/v1/proxy/link` (the home-page connection links) and the sponsored section's secret hint were built from the legacy `.env` secret left over from the first install, while the running proxy serves the subscriptions' secrets. A link copied from the home page could therefore never connect. Both now derive from the active subscriptions on the main port — exactly what the proxy serves. Verified end-to-end from the server with a real Telegram client library: full MTProto auth-key exchange through a panel-created proxy succeeded and Telegram answered.

## 3.13.3 — two-factor authentication (TOTP) removed

- At the owner's request, TOTP 2FA is removed completely: the code field on the login page, the setup/enable/disable controls and endpoints, the admins-table 2FA column, the 2FA reminder banner and all related strings. Sign-in is username + password (Argon2id hashing and the 5-attempt login lockout remain). Existing databases keep their now-unused totp columns harmlessly.

## 3.13.2 — compact login card

- The login card no longer carries excess empty space: tightened card padding, brand spacing, field rhythm, button and footer margins, slightly smaller logo/title. Same design system, denser and more balanced.

## 3.13.1 — free distribution removed, full UI redesign

- **Free distribution removed** at the owner's request: the Free distribution page, the pool API, the public /free page and its JSON/TXT endpoints, and the timed pool rotation are gone. (The pool was off by default and never enabled on the production install; named subscriptions are unaffected.)
- **Complete UI/design overhaul** of the dashboard and login: a new design system (refined dark + light palettes, layered card surfaces, consistent radius/spacing scale, glass sticky header, polished drawer, modals, chips, switches, tables and toasts), fully responsive down to small phones with zero horizontal overflow, in both Persian (RTL) and English (LTR).

## 3.13.0 — free distribution pool, health center, scheduled backups

- **Free proxy distribution pool** — a pool of free proxies generated on your own server (never third-party ready-made proxies), fully separate from named subscriptions: its own ports (from 8450), its own containers, managed from the new **Free distribution** page (create in batches, rotate now, start/stop, delete). A public **/free** page plus **/free.json** and **/free.txt** endpoints publish the active pool links; distribution is **off by default** and enabled in Settings. Pool secrets **rotate automatically** on the configured schedule (default every 24 h; 0 = off).
- **Health center** — a dedicated page running real checks on demand: SQLite database, Docker engine, proxy container, proxy port reachability, running instances, disk space, backup freshness and the free pool, with an overall status.
- **Scheduled automatic backups** — optional auto-backups of the panel database every N hours with retention of the newest K files (Settings); the backup builder is shared with the manual one-click backup.
- **2FA reminder** — admins who have not enabled TOTP see a warning banner on the home page with a shortcut to enable it.

## 3.12.0 — second engine: FakeTLS (telemt), merged from community sources

- **Proxy type** in the Create/Edit dialogs: the official Telegram MTProxy (dd links) or **FakeTLS via telemt** (ee links). FakeTLS ports run the Rust telemt engine (image `ghcr.io/telemt/telemt`) with a panel-generated `config.toml` (secure + tls modes, traffic masking to the TLS domain); the TLS domain is chosen from a built-in pool (google.com, apple.com, …) or set explicitly, and is encoded into the ee link exactly like the telemt ecosystem does.
- One container per (port, engine); switching a proxy's type or port migrates its secrets and removes the stale container. Ideas merged from the sources Lima provided: telemt-panel's per-instance containers + ee secret format + TLS domain pool (its binary bundle and Windows-installer flow were rejected as unsafe/unverifiable); the curated public-proxy lists (Free-Telegram-Proxy, SoliSpirit/mtproto) were reviewed and deliberately NOT merged — third-party public proxies are not sellable inventory.


## 3.11.1 — slim header, cleanup safety fix

- The top bar now contains **only the hamburger menu button** — the brand block moved out (the drawer keeps its own branded head).
- Safety fix in the per-port cleanup: instance matching is now an exact `<name>-p<digits>` pattern. The looser prefix match in 3.11.0 could also match the panel's own container name (`mtproxy-pro-panel`) and remove it during an apply; a regression test with the panel container present in the container list now guards this.


## 3.11.0 — per-proxy port selection, GitHub release polish

- **Port selection**: the Create/Edit dialogs take a port for the proxy (empty = the server default). Each distinct port runs its own MTProxy container with exactly that port's active secrets, the Telegram links are issued with the chosen port, and changing or clearing a port migrates the secrets — stale per-port containers are removed automatically.
- Release polish for public GitHub publication: CI workflow running the test suite, real panel screenshots in the README, badges, CONTRIBUTING and SECURITY notes.


## 3.10.0 — active/inactive switch, row buttons slimmed

- Fixed the Edit dialog showing English in Persian mode: the modal markup sat after the dashboard script, so the initial language pass never reached it — it now sits with the other dialogs and the language is re-applied whenever a dialog opens.
- One name only: the separate **port name** field is removed from the Create/Edit dialogs (a proxy has a single name — the customer's); the stored column remains for API users.
- The Suspend / Reactivate buttons are gone from the subscription rows (only Edit and Delete remain). Activation is now a **sliding on/off switch** inside both the Create and Edit dialogs: create a proxy already inactive, or flip an existing proxy (its whole user group) on/off from Edit — off removes its secrets from the running container, on restores them.


## 3.9.0 — per-proxy Edit (group-aware), +30d button removed

- Every subscription row now has an **Edit** button (the old **+30d** quick-renew button is gone). Edit opens the full plan dialog — customer name, port name, validity days, volume, IP count, coefficient and user count — and applies it to the proxy's whole user group at once: raising the user count mints the additional real secrets, lowering it revokes the extras, and the container is recreated with exactly the resulting active set.
- The subscriptions plan column now also shows the connectable user count.
- Card grid hardened: the monitoring cards now use fixed equal columns (2 on phones, 4 on desktop) with full-height stretch, so side-by-side cards can never come out different sizes; long values wrap inside their slot.
- Persian names containing a ZWNJ (نیم‌فاصله) are now accepted for customers and port names.
- Clarified semantics (also in the README): *user count* is how many users can connect — each receives a separate real secret/link; *IP count* is the plan's allowed-IP term recorded on the subscription (Telegram's official engine cannot attribute connections to individual secrets, so a per-secret IP cap cannot be enforced inside the protocol — the panel records and displays it rather than pretending).


## 3.8.0 — sale plan fields, multi-user creation, QR removed, uniform cards

- The create-proxy dialog now takes the full sale plan: **port name, volume (GB), custom validity days, user count, IP count and coefficient**. User count is real: it creates that many actual secrets on the proxy (up to the official image's 16), each with its own Telegram link, all sharing the plan and expiry. Volume / coefficient / IP count are recorded as the plan's terms on the subscription (the official MTProxy engine does not meter individual users, so the panel shows no fabricated per-user counters).
- **QR codes removed entirely** — the subscriptions table column, the create-dialog QR and the `/api/v1/proxy/qr` endpoint plus the segno dependency are gone.
- All explanatory note paragraphs removed (operational warning, subscription/domain/controls/links/backups/sponsored notes and the footer bind note) — the panel is now strictly functional, developer-style.
- Uniform card system: one padding/radius for every card and perfectly equal monitoring stat cards (equal-height rows, fixed value slot, two-line description clamp, meters pinned to the bottom) — verified 166px x4 at phone and desktop widths.


## 3.7.3 — uniform card system

- All cards now share one size system: identical padding (20px) and corner radius (18px) everywhere, and the four monitoring stat cards are perfectly uniform — equal-height grid rows, a fixed-height value slot, a reserved two-line description slot (long Docker messages are clamped to two lines instead of stretching the card), and the CPU/memory meters pinned to the card bottom.


## 3.7.2 — monitoring header scope fix

- Fixed: the "Server monitoring" header leaked onto every page. Its `display:flex` rule came after the page-hide rule with equal specificity, so it always won; the header now only displays (as flex) while the home page is active.


## 3.7.1 — header cleanup

- Removed the status/clock pill next to the hamburger menu button (the header now shows only the brand and the menu button).


## 3.7.0 — professional create-proxy flow

- Creating a proxy (subscription) now works like professional panels: the Subscriptions page has a primary **New proxy** button that opens a proper dialog (bottom sheet on phones) with the customer name, validity quick-picks (30/90/180 days or no expiry) and inline validation. On success the same dialog shows the delivery view: the secure Telegram link with a copy button, the QR code, an open-in-Telegram button, and create-another/close actions.
- All browser `alert()` popups across the panel were replaced with in-panel toast notifications.
- Professional server monitoring on the home page: a titled live section (pulsing live indicator), CPU and memory meter bars, an uptime counter that ticks every second from the container start time, and automatic status refresh every 10 seconds.


## 3.6.0 — project renamed to MTProxy + layout stability

- The product is now simply **MTProxy**: panel titles, headers, the drawer brand, Telegram notifications, docs, installer/menu banners and the release name (`MTProxy-v3.6.0.zip`, top folder `mtproxy/`) all use the new name. Internal identifiers (container names, server path, environment variables) are unchanged so existing installs upgrade in place.
- Layout stability: the page can no longer scroll sideways, data tables (subscriptions, admins, backups, audit) scroll inside their own card instead of breaking the layout on small screens, status cards keep a stable height while values load, and the traffic chart scales to its card.
- The sponsored-proxy registration steps are now served in the panel language (Persian steps included, via `GET /api/v1/sponsored?lang=fa`).
- Fixed: subscription customer names may now be Persian (or any Unicode letters) — the validator previously accepted ASCII only and rejected Persian names outright.


## 3.5.0 — real dual themes, slide-in drawer navigation, SVG icons

- Themes rebuilt as a real variable system: every component color now comes from CSS variables with complete dark (black) and light (white) palettes. The previous light theme could never activate — its variables were scoped to a `[data-theme=light]` attribute that nothing ever set, while the toggle switched a `light` class — and most component colors were hardcoded dark navy anyway. The login page is theme-aware now too (respects the saved choice, has its own toggle), and the saved theme is applied before first paint to avoid flashing.
- The hamburger menu is now a slide-in drawer from inside the page: from the right in Persian (RTL) and from the left in English (LTR), with a dimmed backdrop, close button, Escape/backdrop dismissal, and the same sections/appearance/logout content.
- All emoji icons replaced with inline SVG line icons (stroke-based, theme-colored, identical rendering on every device).


## 3.4.0 — real hamburger navigation, real Persian font, login i18n crash fixed

- Fixed a crash that killed the login page script on load (its language function read a dictionary named `I18N` while the login dictionary is `LI`), which froze the login page in English; the dashboard language toggle could also get stuck in English because the current language was never tracked — both fixed.
- Hamburger menu rebuilt as a real navigation: opening a section now replaces the home content (the old menu left the opened section far below the fold, so taps looked dead), marks the active item, closes on outside click / Escape, and auto-loads that section's data. Theme, language and **Log out** now live inside the menu; the header keeps only the brand, the status pill and the menu button.
- Typography: the Vazirmatn variable font (weights 100–900) is embedded in the panel itself — no CDN and no system-font dependency — and is the first font for both pages; Persian text now renders with true bold weights (body 700, labels/buttons 800, headings/values 900).
- Professional polish: gradient primary buttons, glass dropdown with icons and group headings, animated page transitions.
- Full dynamic bilingual coverage: placeholders, initial panel texts, footer, status values, tables, buttons and messages generated by the dashboard scripts now follow the selected language too (previously they stayed English in Persian mode).
- The security policy now explicitly allows the embedded font (`font-src 'self' data:`) — without it, browsers blocked the data-URI font and silently fell back to thin system fonts.


## 3.3.0 — hamburger menu + language robustness fix

- All tool sections (Subscriptions, Sponsored, Traffic, Admins, Settings, Backups, Audit, Ports) moved into a ☰ hamburger menu; the home page shows only the essentials: status cards, service controls, connection links and service logs.
- Language fix: every localStorage access is now wrapped in a safe helper, so a browser/WebView that denies storage can no longer kill the whole dashboard script (which previously froze the panel in English); the saved/default Persian (or English) is applied immediately on load.


## 3.2.0 — full bilingual UI, bold type, domain support, design polish

- Complete FA (default, RTL) / EN (LTR) coverage: login page (including server-side error messages in the chosen language), every dashboard label, buttons and input placeholders; language persists per browser.
- Bold typography pass: headings 900, body 600, controls 700–800, Tahoma-first stack.
- Domain support made explicit end-to-end: Public host accepts a domain; panel guidance (Sponsored section + README) explains the DNS A record → domain link flow; links and bot-registration use the domain.
- Design polish: sticky glass header, accent-bar section titles, card hover depth, table row hover, focus rings, themed scrollbar.


## 3.1.0 — platform features added to the v3 package

- Panel admins with roles (Super Admin / Administrator / Operator / Read-only) and API-enforced RBAC; Argon2id password hashing; the .env admin remains bootstrap Super Admin.
- TOTP two-factor authentication per admin; login lockout (5 failures / 15 minutes); audit log for logins and administrative actions.
- Subscriptions: named customers with one real secret each, optional expiry, suspend/reactivate/renew/delete — applied by recreating the MTProxy container with exactly the active secrets, so revocation/expiry are real; automatic expiry watcher; per-subscription QR codes.
- Sponsored proxy workflow completed in the dashboard: @MTProxyBot registration steps, TAG validation (32-hex), save-and-apply recreates the container with TAG.
- Traffic sampling to a local database (docker stats NetIO), history chart and CSV export — per-instance only, honestly labeled.
- Ports view with conflict checks; persisted settings (public host, TAG, sampling); Telegram notifications (container-down alerts, Fernet-encrypted bot token, test send); panel backups (zip + SHA256, list/download, restore with safety backup).
- CLI `mtproxy-pro` with the standard subcommands; dashboard dark/light theme and FA/EN label toggle (partial string coverage — section titles and main labels).
- Panel state persists in a `panel-data` Docker volume (`/data/panel.db`).
- Still intentionally absent (unchanged honest limits): Next.js frontend (the UI is served by the backend), PostgreSQL/Redis services (SQLite is the storage engine in this lightweight package), per-user traffic/quota (impossible in MTProxy), FakeTLS (unsupported by the official image).


## 3.0.0 — fixed & completed release

- **Links now use the real public host.** New `PUBLIC_HOST` setting, auto-detected at
  install from external IP check services (with a private-address warning and manual
  override in `.env` / menu option 19). Previously links were built from
  `hostname -I`, i.e. usually the server's private LAN address, so they did not work
  from the internet.
- **Secure links by default.** Every secret now gets a `dd`-prefixed secure link
  (randomized padding) alongside the classic link. FakeTLS (`ee`) is intentionally
  not offered: the official image does not implement it.
- **Real multi-user support.** The official image accepts up to 16 comma-separated
  secrets; the menu can now list/add/remove named users (options 16–18), each with
  their own link, and removal revokes that user immediately. `config/users.tsv`
  stores the name ↔ secret mapping with mode `600`.
- **Links visible in the web panel.** New authenticated `GET /api/v1/proxy/link`
  endpoint and a "Connection links" section on the dashboard.
- **Install verification is real now.** The installer waits for the container,
  probes the proxy port over TCP, checks the panel health endpoints, and only then
  prints the connection links. A running container alone no longer counts as success.
- **Secret validation accepts the multi-secret format** (1–16 comma-separated
  32-hex secrets) instead of rejecting/replacing it; secret redaction in the panel
  now covers every secret in the list.
- Dashboard version is read from `/health` instead of a hardcoded string.
- Version numbers unified at 3.0.0 (panel, pyproject, installer).

## 2.1.0
- Last release of the original package (see git history / docs/AUDIT.fa.md).
