# پنل MTProxy — مدیریت پروکسی رسمی تلگرام

![MTProxy panel](docs/banner.png)

[![Version](https://img.shields.io/badge/version-0.0.1-2563FF)](#) [![GitHub](https://img.shields.io/badge/GitHub-AMIRALI--IRX-2563FF?logo=github&logoColor=white)](https://github.com/AMIRALI-IRX)

پنل مدیریت حرفه‌ای برای **MTProxy رسمی تلگرام**، بازنویسی‌شده با
Go + React (PostgreSQL + Redis، Docker Compose). جایگزین پنل پایتون است و
داده‌های قبلی با `scripts/migrate_from_python.py` منتقل می‌شوند
([راهنمای مهاجرت](docs/fa/MIGRATION.md)) — secretها و لینک‌های فعلی سر
جایشان می‌مانند.

- فقط موتور **رسمی** MTProxy و لینک امن `dd` — بدون FakeTLS
- **پروکسی اسپانسری و TAG** (@MTProxyBot) با راهنمای مرحله‌ای ثبت
- هر لینک در **هر دو نسخه IP و دامنه**، با دکمه کپی جدا برای هر کدام
- رابط فارسی راست‌چین (پیش‌فرض) / انگلیسی، تم تیره و روشن، ریسپانسیو
- **چندنودی**: پنل مرکزی فقط مدیریت است و ترافیک روی نودهای پروکسی
  با ایجنت Go رد می‌شود؛ افزودن نود با **نصب خودکار SSH** یا دستور دستی
- سرور اصلی به انتخاب شما نود پروکسی هم هست یا فقط مدیریت
  (تنظیمات ← «استفاده از سرور اصلی به‌عنوان نود پروکسی»)
- طراحی **OBSIDIAN BLUE — Quantum Control UI**، تیره پیش‌فرض و روشن هماهنگ
- بدون ربات اطلاع‌رسانی تلگرام (با تصمیم مالک کامل حذف شده)
- **جستجوی سراسری** با Ctrl+K برای رفتن سریع به هر صفحه پنل
- لینک پروفایل گیت‌هاب مالک در فوتر پنل و صفحه ورود
  ([github.com/AMIRALI-IRX](https://github.com/AMIRALI-IRX))، قابل ویرایش
  در تنظیمات ← درباره

## نصب سریع

روی سرور تمیز Ubuntu/Debian:

```bash
git clone <repo> mtproxy-go && cd mtproxy-go
bash scripts/install.sh
```

نصب‌کننده Docker را اگر نباشد نصب می‌کند، `.env` را با رمزهای تصادفی تازه
می‌سازد (دسترسی 600)، استک را بالا می‌آورد، سلامت را چک می‌کند و آدرس پنل
+ نام کاربری و رمز را **فقط یک بار** چاپ می‌کند. بعد وارد پنل شوید، رمز را
عوض کنید، دامنه/IP را در تنظیمات چک کنید و اولین پروکسی را بسازید —
کانتینر رسمی خودکار ساخته می‌شود.

نصب دستی، HTTPS و عملیات روزمره: [docs/fa/INSTALL.md](docs/fa/INSTALL.md)
· [docs/en/INSTALL.md](docs/en/INSTALL.md)

## قابلیت‌ها

- **مدیریت چندنودی**: داشبورد نودها از heartbeat واقعی ایجنت‌ها،
  ویزارد افزودن نود با نصب خودکار SSH (رمز ذخیره نمی‌شود، اثر انگشت
  host key تأیید می‌شود) یا دستور دستی، ظرفیت و حالت تعمیرات، تاریخچه
  استقرار نسخه‌دار، ابطال اعتبارنامه. ساخت پروکسی انتخاب صریح نود
  می‌خواهد و جابه‌جایی امن بین نودها دارد. جزئیات:
  [docs/fa/NODES.md](docs/fa/NODES.md)

- **پروکسی‌ها/اشتراک‌ها با پلن فروش**: عنوان پروکسی (اختیاری؛ خالی بماند خودکار ساخته می‌شود)، اعتبار (روز یا نامحدود)،
  حجم، تعداد کاربر (= همان تعداد secret واقعی و لینک، در یک گروه)، تعداد
  IP، ضریب، پورت سفارشی (443 یا 1024 تا 65535)، فعال/معلق. ویرایش کل گروه
  با هم، تعلیق/فعال‌سازی/تمدید/حذف، عملیات گروهی، تست اتصال واقعی MTProto
  برای هر اشتراک.
- **قطع دسترسی واقعی**: هر تغییر، کانتینر رسمی را با دقیقاً مجموعه
  secretهای فعال بازسازی می‌کند (یکی برای هر پورت)؛ صفر پروکسی فعال یعنی
  هیچ کانتینری نیست. انقضا هم خودکار اعمال می‌شود.
- **لینک‌ها**: برای هر secret لینک امن `dd` و کلاسیک در هر دو نسخه IP و
  دامنه، هر کدام با دکمه کپی خودش — در پنل و در CLI ترمینال.
- **اسپانسری**: مراحل ثبت TAG در @MTProxyBot به فارسی/انگلیسی، ذخیره TAG
  (اعتبارسنجی ۳۲ هگز) و بازسازی کانتینر با همان TAG.
- **مانیتورینگ و ترافیک**: CPU/RAM/دیسک/آپتایم هاست و کانتینر به‌صورت زنده
  (WebSocket)، نرخ دانلود/آپلود، نمودار تاریخچه، ترافیک هر پورت و هر
  پروکسی، بازه‌های ۱/۶/۲۴ ساعت، خروجی CSV، فهرست «نیازمند توجه»
  (نزدیک انقضا/منقضی/معلق)، کنترل سرویس (شروع/ری‌استارت/توقف)، صفحه
  پورت‌های منتشرشده و چک تداخل، مرکز سلامت، لاگ زنده سرویس و لاگ حسابرسی
  قابل جستجو.
- **ادمین‌ها و دسترسی**: ۴ نقش (سوپرادمین/ادمین/اپراتور/فقط‌خواندنی)، ۹
  دسترسی با سوییچ جداگانه برای هر ادمین و سقف دسترسی، سهمیه حجم برای هر
  ادمین، غیرفعال‌کردن حساب (سشن‌های زنده می‌میرند)، ریست رمز، «خروج از
  همه‌جا»، توکن API شخصی (یک بار نمایش، هش‌شده ذخیره، Bearer).
- **امنیت ورود**: رمز Argon2id، قفل بعد از ۵ تلاش ناموفق در ۱۵ دقیقه
  به‌ازای کاربر+IP، سشن Redis با کوکی HttpOnly و CSRF.
- **بکاپ**: یک‌کلیکه با SHA-256، رمزنگاری اختیاری AES-256-GCM، بکاپ خودکار
  زمان‌بندی‌شده با نگه‌داری (بکاپ دستی/ایمنی هرگز خودکار پاک نمی‌شود)،
  بازیابی با بکاپ ایمنی قبلش. بکاپ کامل هاست هم جدا هست
  ([راهنما](docs/fa/BACKUP_RESTORE.md)).
- **CLI ترمینال و منوی تعاملی**: `mtproxy menu` و دستورهای
  `subs/create-sub/del-sub/links/tag/host/access/diagnostics/port/password/ssl/panel-backup/restore`
  به‌علاوه `status/logs/backup/update/restart` — مدیریت کامل از ترمینال
  سرور، بدون باز کردن پنل.

## معماری

```
مشتری ──► نود پروکسی (ایجنت Go + کانتینر رسمی MTProxy)   ← Data Plane
                │  heartbeat / دستورها (خروجی از نود، امضاشده)
مرورگر ──► فرانت‌اند (nginx) ──► بک‌اند مرکزی (Go)        ← Control Plane
                                      │        │
                            postgres:16    redis:7
```

- `panel/backend/` — پنل مرکزی Go: API، سشن، RBAC، مایگریشن، مدیریت نودها و
  استقرارها. به Docker دسترسی ندارد و ترافیک پروکسی را رله نمی‌کند.
- `node/agent/` — ایجنت سبک Go روی هر نود (برنامه‌ای جدا که روی سرور نود نصب می‌شود، جزئی از پنل مرکزی نیست) (فقط stdlib): ثبت با توکن
  یک‌بارمصرف و کلید Ed25519، heartbeat و متریک واقعی، اعمال کانفیگ روی
  کانتینر رسمی، گزارش نتیجه استقرار. در نصب تک‌سروره سرویس `agent`
  در compose همان «نود محلی» است.
- `panel/frontend/` — SPA با React و طراحی OBSIDIAN BLUE (فارسی RTL/انگلیسی،
  تیره/روشن، وزیرمتن داخلی).
- `scripts/` نصب پنل/ایجنت و CLI، `deploy/` یونیت systemd،
  `docs/` مستندات فارسی (`fa/`) و انگلیسی (`en/`) و اسکرین‌شات‌ها.
  مایگریشن‌های SQL داخل خود بک‌اندند: `panel/backend/internal/repositories/migrations/`.
- `docker-compose.yml` در ریشه: postgres، redis، backend، frontend و
  agent محلی؛ فقط پورت پنل منتشر می‌شود. دسترسی به سوکت Docker فقط
  دست ایجنت است (ذاتیِ مدیریت کانتینر و معادل root روی همان نود).

جزئیات: [docs/fa/NODES.md](docs/fa/NODES.md) ·
[docs/fa/ARCHITECTURE.md](docs/fa/ARCHITECTURE.md) ·
[docs/en/ARCHITECTURE.md](docs/en/ARCHITECTURE.md)

## محدودیت‌های صادقانه

- **ترافیک به‌ازای نمونه/پورت سنجیده می‌شود، نه هر کاربر.** موتور رسمی
  شمارنده به‌ازای secret ندارد؛ حجم/IP/ضریب شرایط ثبت‌شده پلن‌اند و پنل
  عدد ساختگی نشان نمی‌دهد.
- **Docker روی هر نود لازم است** و ایجنت برای سوکت به GID گروه `docker`
  همان سرور نیاز دارد (`DOCKER_GID`). مرکزی برای ایجنت‌های ریموت باید
  با HTTPS در دسترس باشد.
- حداکثر **۱۶ secret فعال در هر پورت** (محدودیت ایمیج رسمی).
- ربات اطلاع‌رسانی تلگرام و FakeTLS/telemt وجود ندارند (تصمیم مالک)؛
  اشتراک‌های قدیمی FakeTLS هنگام مهاجرت با همان پورت و secret به رسمی
  تبدیل می‌شوند.
- پنل خودش HTTP است؛ برای HTTPS تولیدی `mtproxy ssl <domain>` (nginx +
  Let's Encrypt؛ وقتی پروکسی مالک 443 است پنل روی 8443 می‌نشیند) یا
  ریورس‌پروکسی TLS خودتان + `COOKIE_SECURE=true`.

## پیکربندی

همه‌چیز environment است (`.env` با دسترسی 600 که نصب‌کننده می‌سازد؛ قالب:
`.env.example`): `PANEL_USERNAME`، `PANEL_PASSWORD`، `PANEL_PORT`،
`PANEL_BIND`، `PUBLIC_HOST`، `SERVER_IP`، `MTPROXY_PORT`،
`MTPROXY_CONTAINER`، `MTPROXY_TAG`، `PANEL_ENC_KEY`، `POSTGRES_*`،
`DOCKER_GID`، `COOKIE_SECURE`، `SESSION_TTL_HOURS`، `TZ` و… فایل YAML
وجود ندارد؛ نگاشت کلیدهای قدیمی در [docs/en/CONFIGURATION.md](docs/en/CONFIGURATION.md).
تنظیمات قابل ویرایش (دامنه، IP، TAG، بازه نمونه‌برداری، بکاپ خودکار) در
دیتابیس‌اند و از صفحه تنظیمات یا CLI عوض می‌شوند.

## مستندات

| راهنما | فارسی | English |
|---|---|---|
| نصب | [INSTALL.fa](docs/fa/INSTALL.md) | [INSTALL](docs/en/INSTALL.md) |
| چندنودی و افزودن نود | [NODES.fa](docs/fa/NODES.md) | — |
| مهاجرت از پایتون | [MIGRATION.fa](docs/fa/MIGRATION.md) | [MIGRATION](docs/en/MIGRATION.md) |
| به‌روزرسانی | [UPGRADE.fa](docs/fa/UPGRADE.md) | [UPGRADE](docs/en/UPGRADE.md) |
| بکاپ و بازیابی | [BACKUP_RESTORE.fa](docs/fa/BACKUP_RESTORE.md) | [BACKUP_RESTORE](docs/en/BACKUP_RESTORE.md) |
| عیب‌یابی | [TROUBLESHOOTING.fa](docs/fa/TROUBLESHOOTING.md) | [TROUBLESHOOTING](docs/en/TROUBLESHOOTING.md) |
| معماری | [ARCHITECTURE.fa](docs/fa/ARCHITECTURE.md) | [ARCHITECTURE](docs/en/ARCHITECTURE.md) |
| API | [API.fa](docs/fa/API.md) | [API](docs/en/API.md) · [قرارداد](docs/en/API_CONTRACT.md) |
| امنیت | [SECURITY_AUDIT.fa](docs/fa/SECURITY_AUDIT.md) | [SECURITY](.github/SECURITY.md) · [SECURITY_AUDIT](docs/en/SECURITY_AUDIT.md) |

همچنین: [CHANGELOG](CHANGELOG.md) · [CONTRIBUTING](.github/CONTRIBUTING.md) ·
[CODE_OF_CONDUCT](.github/CODE_OF_CONDUCT.md) · [LICENSE](LICENSE) (MIT) ·
[تست‌ها](docs/en/TESTING.md) · [پیکربندی](docs/en/CONFIGURATION.md) ·
[فهرست قابلیت‌های نسخه پایتون و تصمیم‌های نگه‌داشتن/حذف](docs/en/FEATURE_INVENTORY.md) ·
یونیت systemd اختیاری: `deploy/mtproxy-panel.service`

## English summary

**MTProxy Panel** is a professional management panel for Telegram's
**official MTProxy**, rewritten in Go + React (PostgreSQL + Redis, Docker
Compose). It replaces the Python panel; existing data migrates with
`scripts/migrate_from_python.py` keeping secrets, ports, expiries, admin
hashes, API tokens and the sponsored TAG, so current `dd` links keep
working.

Highlights: sale-plan subscriptions (validity, volume, user count = real
secrets, IP count, coefficient, custom port) with groups and bulk ops;
real revocation by recreating the official container per port with exactly
the active secret set; **every link in both IP and domain variants**;
**sponsored proxy/TAG kept** with guided @MTProxyBot registration; live
monitoring over WebSocket, per-port traffic, CSV export, health center,
logs/audit, ports view; RBAC (4 roles, 9 permissions, per-admin switches
and quotas), Argon2id + login lockout, API tokens; encrypted/scheduled
backups with safety restore; full terminal CLI + interactive menu
(`mtproxy menu`); Persian RTL default / English, dark/light.

Removed by owner decision: the Telegram notification bot and the
FakeTLS/telemt engine (official MTProxy `dd` links only; legacy FakeTLS
rows migrate to official with the same port/secret). Honest limits:
traffic is metered per instance/port, not per user; max 16 active secrets
per port; Docker is required on the server and socket access is
host-root-equivalent by design; the panel serves HTTP — use
`mtproxy ssl <domain>` or your own TLS reverse proxy for production.

Quick start: `bash scripts/install.sh` on a clean Ubuntu/Debian server.
Docs: [install](docs/en/INSTALL.md) · [migration](docs/en/MIGRATION.md) ·
[upgrade](docs/en/UPGRADE.md) · [backup/restore](docs/en/BACKUP_RESTORE.md) ·
[troubleshooting](docs/en/TROUBLESHOOTING.md) ·
[architecture](docs/en/ARCHITECTURE.md) · [API](docs/en/API.md).

## ساختار پروژه

```
mtproxy-go/
├── panel/          # پنل مرکزی (Control Plane)
│   ├── backend/    # بک‌اند Go (Gin): API، احراز هویت، نودها، بکاپ
│   │   ├── cmd/server/
│   │   └── internal/   # config, handlers, services, repositories, middleware, models, utils
│   └── frontend/   # پنل React + TypeScript + Vite + Tailwind (فارسی RTL / انگلیسی)
│       └── src/        # pages, components, lib
├── node/           # سرور نود (Data Plane)
│   └── agent/      # ایجنت سبک Go روی هر نود: کانتینر رسمی MTProxy، heartbeat، متریک
│       ├── cmd/agent/
│       └── internal/   # client, docker, metrics, state
├── scripts/        # نصب، آپدیت، بکاپ، CLI ترمینال، نصب ایجنت، مهاجرت از نسخه پایتون
├── deploy/         # واحد systemd و فایل‌های استقرار
├── docs/           # مستندات: fa/ فارسی، en/ انگلیسی، screenshots/، assets/ و بنرها
│   ├── MANIFEST.md # فهرست کامل فایل‌های پکیج
│   └── SHA256SUMS  # چک‌سام SHA-256 همه فایل‌های پکیج
├── .github/        # CI و قالب‌های مشارکت و امنیت
├── docker-compose.yml
├── .env.example
├── CHANGELOG.md
└── LICENSE
```

## یکپارچگی پکیج

چک‌سام SHA-256 همه فایل‌ها در `docs/SHA256SUMS` است؛ بعد از استخراج بررسی کنید:

```bash
sha256sum -c docs/SHA256SUMS
```

امضای اختیاری مانیفست توسط مالک (GPG/minisign) در
[docs/en/SIGNING.md](docs/en/SIGNING.md) توضیح داده شده است.
