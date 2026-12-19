# راهنمای استقرار (Production)

معماری: **Caddy (TLS خودکار) → پنل Next.js + API Go → PostgreSQL**. فقط Caddy پورت ۸۰/۴۴۳ را باز می‌کند؛ دیتابیس و API از بیرون در دسترس نیستند.

## ۱. پیش‌نیازها
- یک سرور لینوکس (۲ vCPU / ۲ GB RAM کافی است) با Docker Engine ≥ 24 و Docker Compose v2.
- یک دامنه (مثلاً `panel.example.com`) که رکورد `A` آن به IP سرور اشاره می‌کند و پورت‌های ۸۰ و ۴۴۳ باز هستند (برای گرفتن گواهی Let's Encrypt).
- دسترسی خروجی HTTPS از سرور (گوگل، تأمین‌کننده eSIM) و در صورت استفاده از GoIP، مسیر شبکه خصوصی (VPN/WireGuard) به دستگاه‌ها.

## ۲. نصب
```bash
git clone <repo> /opt/esim && cd /opt/esim
cp deploy/env.prod.example .env.prod
chmod 600 .env.prod
```
`.env.prod` را ویرایش کنید. رازها را با این دستورها بسازید:
```bash
openssl rand -hex 24      # POSTGRES_PASSWORD
openssl rand -base64 32   # MASTER_KEY
openssl rand -hex 32      # JWT_SECRET
```
> **`MASTER_KEY` را جدا از سرور هم نگه دارید** (مثلاً در یک مدیر رمز). با از دست رفتن آن، رمز دستگاه‌های GoIP که رمزنگاری شده‌اند قابل بازیابی نیست. هیچ‌یک از این مقادیر نباید در git قرار بگیرد (`.env.prod` در `.gitignore` است).

اجرا:
```bash
docker compose --env-file .env.prod -f docker-compose.prod.yml up -d --build
docker compose --env-file .env.prod -f docker-compose.prod.yml ps
```
Migrationها هنگام شروع API خودکار اجرا می‌شوند. اولین مدیر با `ADMIN_EMAIL` / `ADMIN_PASSWORD` ساخته می‌شود؛ بعد از اولین ورود رمز را از داخل پنل عوض کنید. `ADMIN_PASSWORD` فقط برای ساخت اولین مدیر خوانده می‌شود، ولی compose وجود آن را الزامی می‌کند.

## ۳. بررسی سلامت
```bash
curl -fsS https://panel.example.com/health        # {"status":"ok"}
curl -fsS https://panel.example.com/api/v1/ready  # فقط وقتی دیتابیس در دسترس است 200 می‌دهد
```
مستندات API: `https://panel.example.com/api/v1/docs` · پنل: `https://panel.example.com/`.

## ۴. نکات مهم production
- `ENABLE_MOCK_ADAPTER=false`: بدون Adapter واقعی، ثبت دستگاه GoIP، همگام‌سازی eSIM و ساخت حساب ایمیل کار نمی‌کند (پاسخ ۴۲۲ یا ۵۰۳). Adapterهای واقعی **هنوز نوشته نشده‌اند** (منتظر مستندات و credential؛ بخش «سؤالات باز» در `docs/PROGRESS.md`). پنل و بقیه بخش‌ها (کاربران، نقش‌ها، سازمان‌ها، اپراتورها، خطوط، لاگ‌ها) کار می‌کنند.
- `COOKIE_SECURE=true` و `TRUST_PROXY=true` توسط compose تنظیم شده‌اند؛ API نباید مستقیم به اینترنت وصل شود وگرنه `X-Forwarded-For` جعل‌شدنی است.
- کانتینرهای API و پنل `read_only` و بدون capability اجرا می‌شوند. شبکه `internal` به اینترنت راه ندارد؛ فقط API و Caddy به شبکه `public` وصل‌اند.
- لاگ‌ها JSON و بدون داده حساس هستند (`docker compose logs api`).
- اگر دیتابیس قطع شود، API با کد ۵۰۳ (`DATABASE_UNAVAILABLE`) پاسخ می‌دهد و پس از وصل شدن دوباره بدون restart ادامه می‌دهد.

## ۵. پشتیبان‌گیری و بازیابی
```bash
tools/backup/backup.sh                       # dump فشرده در backups/ (۱۴ نسخه آخر نگه داشته می‌شود)
tools/backup/restore.sh backups/esim-….dump  # جایگزینی دیتابیس (با تأیید تایپی)
```
زمان‌بندی روزانه (cron، کاربری که به docker دسترسی دارد):
```cron
17 3 * * * cd /opt/esim && tools/backup/backup.sh >> /var/log/esim-backup.log 2>&1
```
پشتیبان‌ها را به محل دیگری هم کپی کنید (مثلاً `rclone` یا `rsync` به فضای ابری یا سرور دیگر). **بازیابی را حتماً روی یک سرور آزمایشی تمرین کنید**؛ سناریوی خودکار آن در `tools/drills/recovery.sh` است.

## ۶. به‌روزرسانی
```bash
git pull
tools/backup/backup.sh
docker compose --env-file .env.prod -f docker-compose.prod.yml up -d --build
```
بازگشت به نسخه قبل: `git checkout <tag>` و اجرای دوباره دستور بالا. Migrationها فقط رو به جلو خودکار اجرا می‌شوند؛ در صورت نیاز به برگشت schema، از پشتیبان بازیابی کنید.

## ۷. عیب‌یابی
| نشانه | علت محتمل |
|---|---|
| گواهی صادر نمی‌شود | DNS هنوز به سرور اشاره نمی‌کند یا پورت ۸۰/۴۴۳ بسته است (`docker compose logs caddy`) |
| `/ready` پاسخ ۵۰۳ | دیتابیس در دسترس نیست |
| پنل «ارتباط با سرور برقرار نشد» | کانتینر `api` بالا نیست (`docker compose logs api`) |
| ورود با «تعداد درخواست‌ها زیاد است» | Rate limit ورود (پیش‌فرض ۱۰ بار در دقیقه برای هر IP) |

## ۸. تست‌های تکرارپذیر
```bash
make test-race        # بک‌اند (نیاز به PostgreSQL: TEST_DATABASE_URL)
make panel-test       # پنل
make security         # gosec + govulncheck (نیاز به دسترسی به vuln.go.dev) + npm audit
make drill            # قطع/وصل دیتابیس + backup/restore روی API واقعی
make loadtest         # k6 (باید k6 نصب باشد)
```

> **وضعیت تأیید:** فایل‌های `docker-compose.prod.yml`، `Dockerfile`ها و `Caddyfile` در محیط توسعه این پروژه فقط از نظر ساختار (`docker compose config`) بررسی شدند؛ Docker در آن محیط اجرا نمی‌شد. نخستین استقرار واقعی باید با همین راهنما روی یک سرور تمیز انجام و تأیید شود.
