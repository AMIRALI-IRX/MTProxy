# مستندات MTProxy Panel

همه سندها در دو پوشه‌اند: [`fa/`](fa/) فارسی و [`en/`](en/) انگلیسی.
اسکرین‌شات‌های واقعی پنل در [`screenshots/`](screenshots/)، لوگوها در
[`assets/`](assets/) و بنرها همین‌جا (`banner.png` و `banner-github.png`).

## شروع و عملیات

- نصب: [فارسی](fa/INSTALL.md) · [English](en/INSTALL.md)
- [سیستم چندنودی و افزودن نود](fa/NODES.md)
- ارتقا: [فارسی](fa/UPGRADE.md) · [English](en/UPGRADE.md)
- مهاجرت از نسخه پایتون: [فارسی](fa/MIGRATION.md) · [English](en/MIGRATION.md)
- بکاپ و بازیابی: [فارسی](fa/BACKUP_RESTORE.md) · [English](en/BACKUP_RESTORE.md)
- عیب‌یابی: [فارسی](fa/TROUBLESHOOTING.md) · [English](en/TROUBLESHOOTING.md)

## فنی

- معماری: [فارسی](fa/ARCHITECTURE.md) · [English](en/ARCHITECTURE.md)
- API: [فارسی](fa/API.md) · [English](en/API.md) ·
  [قرارداد دقیق بک‌اند ⇄ فرانت‌اند](en/API_CONTRACT.md)
- [پیکربندی و نگاشت کلیدهای قدیمی](en/CONFIGURATION.md)
- [تست‌ها](en/TESTING.md)
- [موجودی قابلیت‌های نسخه پایتون و تصمیم‌های نگه‌داشتن/حذف](en/FEATURE_INVENTORY.md)
- ممیزی امنیتی: [فارسی](fa/SECURITY_AUDIT.md) · [English](en/SECURITY_AUDIT.md)
- [امضای مانیفست توسط مالک](en/SIGNING.md)
- [فهرست کامل فایل‌های پکیج](MANIFEST.md) · چک‌سام‌ها: `SHA256SUMS`

## ساختار پروژه

```
panel/      پنل مرکزی (Control Plane)
  backend/    بک‌اند مرکزی Go (Gin + PostgreSQL + Redis)
              مایگریشن‌های SQL: panel/backend/internal/repositories/migrations/
  frontend/   پنل React + TypeScript + Vite + Tailwind
node/       سرور نود (Data Plane)
  agent/      ایجنت نود Go — برنامه جدا روی هر سرور نود، مدیریت کانتینر رسمی MTProxy
scripts/    نصب پنل، نصب ایجنت، CLI ترمینال، بکاپ، مهاجرت
deploy/     واحد systemd پنل
docs/       مستندات (fa/ و en/)، اسکرین‌شات‌ها، بنرها
.github/    CI و قالب‌های مشارکت و امنیت
```
