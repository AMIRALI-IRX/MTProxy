# API پنل MTProxy

نسخه انگلیسی: [../en/API.md](../en/API.md) — قرارداد دقیق بک‌اند ⇄ فرانت‌اند:
[../en/API_CONTRACT.md](../en/API_CONTRACT.md) (منبع اصلی؛ این صفحه راهنمای استفاده است).

## پایه و احراز هویت

- پایه همه مسیرها: `/api/v1` — پاسخ‌ها JSON و خطاها به شکل
  `{ "error": { "code": "...", "message": "..." } }` با کد HTTP درست.
- **سشن کوکی**: `POST /auth/login` با `{username, password}` کوکی HttpOnly
  `mtproxy_session` (پشتوانه Redis) و `csrf_token` برمی‌گرداند. برای
  درخواست‌های تغییردهنده (POST/PUT/DELETE) هدر `X-CSRF-Token` لازم است.
- **توکن API**: از صفحه «حساب من» ساخته می‌شود (فقط یک بار نشان داده
  می‌شود، هش‌شده ذخیره می‌شود) و با هدر `Authorization: Bearer <token>`
  استفاده می‌شود؛ CSRF لازم ندارد و به نقش و دسترسی‌های مالکش محدود است.
- HTTP Basic پشتیبانی نمی‌شود (در نسخه پایتون بود و حذف شده).
- ورود محدودیت نرخ و قفل دارد: ۵ تلاش ناموفق در ۱۵ دقیقه به‌ازای کاربر+IP.

```bash
# ورود و گرفتن CSRF
curl -c jar.txt -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"..."}' \
  http://127.0.0.1:8080/api/v1/auth/login

# یا با توکن API
curl -H 'Authorization: Bearer <token>' \
  http://127.0.0.1:8080/api/v1/subscriptions
```

## گروه‌های مسیر

| گروه | مسیرهای اصلی | دسترسی لازم |
|---|---|---|
| سلامت | `GET /health`، `GET /ready` | — (عمومی) |
| احراز هویت | `POST /auth/login`، `POST /auth/logout`، `GET /auth/me` | سشن |
| ادمین‌ها و حساب | `GET/POST /admins`، `PUT/DELETE /admins/{username}`، `POST /admins/{username}/revoke-sessions`، `PUT /admins/me/username`، `PUT /admins/me/password`، `GET/POST/DELETE /admins/me/tokens` | `admins.manage` (حساب خود: سشن) |
| اشتراک‌ها/پروکسی‌ها | `GET/POST /subscriptions`، `PUT /subscriptions/{id}`، `POST /subscriptions/{id}/{suspend\|reactivate\|renew\|delete\|test}`، `POST /subscriptions/bulk`، `GET /subscriptions/{id}/traffic?hours=24` | `proxies.view` / `proxies.manage` / `traffic.view` |
| پروکسی و مانیتورینگ | `GET /proxy/status`، `POST /proxy/{start\|restart\|stop}`، `GET /proxy/links`، `GET /proxy/logs?lines=200`، `GET /ports`، `GET /health-checks` | `monitoring.view` / `proxies.manage` |
| اسپانسری و تنظیمات | `GET /sponsored?lang=fa\|en`، `GET/PUT /settings` | `sponsored.manage` / `settings.manage` |
| ترافیک و حسابرسی | `GET /traffic/history`، `GET /traffic/export.csv`، `GET /host/history`، `GET /audit?q=&result=&limit=` | `traffic.view` / `audit.view` |
| بکاپ‌ها | `POST/GET /backups`، `GET /backups/{name}/download`، `POST /backups/{name}/restore`، `DELETE /backups/{name}` | `backups.manage` |

جزئیات بدنه درخواست/پاسخ هر مسیر در `API_CONTRACT.md` است.

## نکته‌های مهم

- هر اشتراک لینک‌ها را در **هر دو نسخه IP و دامنه** برمی‌گرداند:
  `link_ip` و `link_domain` (لینک امن `dd`)، به‌علاوه `link_secure` و
  `link_classic`. اگر دامنه یا IP تنظیم نشده باشد آن نسخه `null` است.
- پاسخ ساخت/ویرایش/حذف اشتراک شامل `apply` است: نتیجه واقعی بازسازی
  کانتینر رسمی. `applied:false` یعنی تغییر در دیتابیس ثبت شده ولی Docker
  اعمالش نکرده — `detail` خطای واقعی را می‌گوید.
- ویرایش اشتراک: `days` حذف‌شده یعنی انقضا دست نخورد، `0` یعنی بدون
  انقضا، عدد مثبت یعنی انقضا از حالا به همان تعداد روز.
- ترافیک به‌ازای نمونه/پورت است، نه کاربر (محدودیت موتور رسمی).
- WebSocket: `GET /ws/monitoring` (هر ۵ ثانیه وضعیت) و `GET /ws/logs`
  (خط‌های زنده لاگ) با احراز هویت کوکی.
- ربات اطلاع‌رسانی تلگرام و FakeTLS در API وجود ندارند (حذف‌شده با تصمیم
  مالک)؛ مسیرهای قدیمی `/notifications/*` و `/proxy/link` نیستند —
  معادل لینک‌ها `GET /proxy/links` است.

## نقش‌ها و دسترسی‌ها

۹ دسترسی: `proxies.view`، `proxies.manage`، `traffic.view`،
`monitoring.view`، `sponsored.manage`، `settings.manage`،
`backups.manage`، `audit.view`، `admins.manage`.
پیش‌فرض نقش‌ها: `super_admin` همه؛ `admin` همه به‌جز `admins.manage`؛
`operator` مشاهده/مدیریت پروکسی + ترافیک + مانیتورینگ؛ `read_only` فقط
مشاهده پروکسی/ترافیک/مانیتورینگ. دسترسی هر ادمین را می‌شود جداگانه تنظیم
کرد (سقف: هیچ‌کس بیشتر از خودش نمی‌دهد) و همه سمت سرور اعمال می‌شوند.
