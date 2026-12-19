# پیشرفت پروژه
مرحله فعلی: ۶ — تست و آماده‌سازی استقرار (آخرین مرحله)
وضعیت: تمام‌شده؛ پروژه بدون مرحله بعدی. گزارش نهایی: reports/final-report.pdf (Adapterهای واقعی GoIP/eSIM/Google همچنان منتظر مستندات و credential)

## مراحل
| مرحله | وضعیت | تاریخ اتمام | گزارش |
|---|---|---|---|
| ۱ هسته اصلی | ✅ | 2026-12-15 | reports/phase-01-report.pdf |
| ۲ اتصال GoIP | ⚠️ Interface/Mock/زیرساخت کامل؛ Adapter واقعی منتظر مستندات | 2026-12-16 | reports/phase-02-report.pdf |
| ۳ مدیریت SIM / eSIM | ⚠️ اپراتور/خط/پورت/Sync/انقضا کامل با Mock؛ Adapter واقعی eSIM منتظر مستندات | 2026-12-17 | reports/phase-03-report.pdf |
| ۴ اتصال ایمیل (Google Workspace) | ⚠️ حساب‌ها/تعلیق/Sync/Retry کامل با Mock؛ Adapter واقعی منتظر credential | 2026-12-17 | reports/phase-04-report.pdf |
| ۵ پنل مدیریت | ✅ (صفحه API Clients ساخته نشد؛ Docker اجرا نشد) | 2026-12-18 | reports/phase-05-report.pdf |
| ۶ تست و آماده‌سازی استقرار | ⚠️ ۹۴ تست سبز، پوشش ۸۶٫۶٪، gosec/npm audit تمیز، k6 و drill بازیابی موفق؛ govulncheck و استقرار Docker واقعی اجرا نشد | 2026-12-19 | reports/phase-06-report.pdf, reports/final-report.pdf |

## سؤالات باز
- (مرحله ۶) govulncheck در این محیط اجرا نشد (vuln.go.dev مسدود)؛ در CI و `make security` اجرا می‌شود.
- (مرحله ۶) استقرار واقعی `docker-compose.prod.yml` + Caddy/TLS روی سرور تمیز تأیید نشده (فقط `compose config`).
- (مرحله ۶) Adapterهای واقعی GoIP/eSIM/Google هنوز نیستند؛ در production با `ENABLE_MOCK_ADAPTER=false` این سه بخش کار نمی‌کنند.
- (مرحله ۲، **مسدودکننده Adapter واقعی**) مدل دقیق GoIP، نسخه Firmware، روش ارتباط رسمی (HTTP/SMPP/…) و مستندات API چیست؟ دسترسی شبکه خصوصی به یک دستگاه تست ممکن است؟
- (مرحله ۳، **مسدودکننده Adapter واقعی**) تأمین‌کننده eSIM کیست؟ مستندات API و کلید Sandbox در دسترس است؟
- (مرحله ۴، **مسدودکننده Adapter واقعی**) دامنه Workspace، سرویس‌اکانت و ایمیل Super Admin برای Impersonation؟
- (مرحله ۵) Docker/`make up` با سرویس panel در این محیط اجرا نشد؛ فقط `docker compose config` و build محلی `next build` بررسی شد. روی سرور کارفرما تأیید شود.
- (مرحله ۵) آیا صفحه مدیریت API Clients در پنل لازم است؟
- Docker daemon در محیط توسعه این مرحله در دسترس نبود: `make up` و Dockerfile فقط از نظر پیکربندی (`docker compose config`) بررسی شد؛ اجرای واقعی کانتینرها باید روی سیستم کارفرما/سرور تأیید شود.

## تصمیم‌های فنی
- Modular monolith؛ لایه repository همان کد تولیدشده sqlc (`internal/platform/dbgen`) است و سرویس‌ها مستقیم از آن استفاده می‌کنند.
- Go 1.26 (وابستگی‌های فعلی به آن نیاز دارند؛ با «Go 1.23+» سند سازگار است). Docker image: `golang:1.26-alpine`.
- Access Token: JWT HS256، ۱۵ دقیقه، متصل به session. هر درخواست وضعیت session و **دسترسی‌ها را زنده از DB** می‌خواند؛ لذا لغو نشست یا تغییر نقش بلافاصله اعمال می‌شود.
- Refresh Token: ۳۲ بایت تصادفی، فقط هش SHA-256 در DB، کوکی HttpOnly/SameSite=Strict، چرخش در هر refresh (توکن قدیمی بلافاصله باطل).
- رمز عبور: argon2id (۱۹ MiB، t=2، p=1 مطابق OWASP). ورود با ایمیل ناموجود هم یک hash «ساختگی» محاسبه می‌کند (جلوگیری از timing leak).
- API Key: `esk_` + ۳۲ بایت تصادفی؛ فقط SHA-256 ذخیره می‌شود؛ scope ها همان کدهای permission هستند؛ rate limit مجزا برای هر کلاینت.
- Rate limit درون‌حافظه (single instance). برای چند نمونه باید به Redis منتقل شود (بدهی فنی).
- ثبت audit در همان تراکنش تغییر کاربران انجام می‌شود؛ برای سایر ماژول‌ها best-effort است.
- لاگ درخواست‌ها (`api_request_logs`) async و با مسیر الگو (`/users/{id}`) ذخیره می‌شود؛ query string و body هرگز لاگ نمی‌شود.
- آخرین ادمین فعال را نمی‌توان غیرفعال کرد/نقش admin را از او گرفت؛ کاربر نمی‌تواند خودش را غیرفعال کند.
- GoIP: Interface `DeviceAdapter` و Mock آماده است؛ با رسیدن مستندات فقط `internal/devices/adapter/goip` یک پیاده‌سازی جدید می‌گیرد و باید در `cmd/api/main.go` ثبت شود.
- حالت‌های پورت (`up/down/no_sim/error`) و سیگنال نرمال‌شده ۰..۱۰۰ طراحی داخلی است و ممکن است پس از دیدن مستندات تنظیم شود.
- آدرس (host/port) دستگاه فقط برای دارندگان `devices:write` در API برمی‌گردد؛ credential هرگز.
- Offline شدن: ۳ شکست متوالی (`DEVICE_OFFLINE_THRESHOLD`)؛ خطای رمز هرگز offline نمی‌کند؛ یک رویداد در هر دوره قطعی.
- قفل sync هر دستگاه درون‌حافظه است (بدهی فنی برای چند نمونه، مانند rate limit).
- چرخش MASTER_KEY پیاده نشده (بدهی فنی).
- (مرحله ۳) msisdn/iccid/type خط تغییرناپذیرند؛ ارجاع‌های nullable در PATCH سه‌حالته‌اند (نبود=بدون تغییر، null=پاک‌کردن، مقدار=تنظیم).
- (مرحله ۳) هشدار انقضا یک‌بار برای هر خط با `expiry_notified_at` (audit `line.expiry_warning`)؛ خطوط active گذشته به expired می‌روند (`line.expired`، actor سیستم).
- (مرحله ۳) Sync eSIM: وضعیت پروفایل به وضعیت خط نگاشت می‌شود (active/suspended/expired)؛ خط terminated هرگز بازنویسی نمی‌شود؛ خطای تأمین‌کننده در `esim_profiles.last_error` و operation ثبت می‌شود. نگاشت‌ها طراحی داخلی‌اند و پس از دیدن مستندات ممکن است تغییر کنند.
- (مرحله ۳) `device_ports.line_id` به `sim_lines` وصل شد (ON DELETE SET NULL) و یک خط فقط روی یک پورت می‌نشیند (`PORT_OCCUPIED`).
- (مرحله ۴) رمز اولیه حساب ایمیل تصادفی است و فقط در پاسخ ساخت (`Cache-Control: no-store`) برمی‌گردد؛ در DB/audit/operations/لاگ ذخیره نمی‌شود.
- (مرحله ۴) Retry با Exponential Backoff فقط برای 429/5xx (۴ تلاش)؛ شکست ساخت، رکورد محلی موقت را حذف می‌کند و Sync رکورد ناقص را adopt می‌کند.
- (مرحله ۴) حذف حساب پیاده نشده؛ حساب حذف‌شده در گوگل پس از Sync وضعیت `missing` می‌گیرد. راهنمای راه‌اندازی: `docs/google-setup.md`.
- (مرحله ۵) پنل `/api/v1` را به API پروکسی می‌کند تا کوکی refresh (SameSite=Strict) first-party بماند؛ Access Token فقط در حافظه است. منو/دکمه‌ها بر اساس permission پنهان می‌شوند (اعمال واقعی در API).
- (مرحله ۵) کلاینت API از `openapi.yaml` تولید می‌شود (`make panel-api`)؛ پاسخ ساخت حساب ایمیل برای تایپ‌شدن با یک schema مشترک (EmailCreateResult) برای ۲۰۰ و ۲۰۱ تعریف شد.
- (مرحله ۵) بدهی: جزئیات خطای فیلدها از API انگلیسی است؛ منوی موبایل ندارد.

## تصمیم‌های مرحله ۶
- قطع دیتابیس → پاسخ ۵۰۳ `DATABASE_UNAVAILABLE` با `Retry-After` (نه ۵۰۰)؛ بازیابی خودکار بدون restart.
- `offset` حداکثر 1e9 (باگ واقعی سرریز int32 که ۵۰۰ می‌داد).
- gosec با `-exclude=G115` (تبدیل‌های بازه‌سنجی‌شده)؛ ۵ مورد `#nosec` با توضیح.
- استقرار: Caddy با TLS خودکار، شبکه internal، کانتینرها read-only؛ backup/restore با `tools/backup`.
- CI در `.github/workflows/ci.yml`.
