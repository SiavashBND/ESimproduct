# سند فنی پروژه — پلتفرم مدیریت تجهیزات GoIP، خطوط SIM/eSIM و حساب‌های Google Workspace

> **مخاطب این سند: Claude Code**
> این فایل را در مسیر `docs/TECHNICAL_SPEC.md` ریپو قرار دهید و در `CLAUDE.md` ریشه پروژه به آن ارجاع دهید.
> Claude Code باید این سند را منبع اصلی حقیقت (Source of Truth) بداند و پروژه را **مرحله به مرحله** پیش ببرد.

---

## ۰. قوانین اجرایی برای Claude Code (الزامی — قبل از هر کاری بخوان)

### ۰.۱ روش کار مرحله‌ای
1. پروژه در **۶ مرحله** (بخش ۷ همین سند) انجام می‌شود. در هر نوبت **فقط یک مرحله** را اجرا کن.
2. قبل از شروع هر مرحله:
   - فایل `docs/PROGRESS.md` را بخوان تا بدانی کجای کار هستی.
   - بخش «پیش‌نیاز از کاربر» آن مرحله را بررسی کن. اگر پیش‌نیازی (مثل مستندات دستگاه یا API تأمین‌کننده eSIM) فراهم نیست، **کار را شروع نکن** و دقیقاً بگو چه چیزی لازم است. (استثنا: ساخت Interface و Mock مجاز است — بخش ۰.۳)
   - یک برنامه کوتاه از کارهای همان مرحله ارائه بده.
3. بعد از اتمام مرحله:
   - همه تست‌ها باید پاس شوند (`go test ./...` و تست‌های فرانت در صورت وجود).
   - `docs/PROGRESS.md` را به‌روزرسانی کن.
   - **گزارش PDF مرحله را تولید کن** (بخش ۰.۲).
   - تغییرات را با پیام `phase-N: <خلاصه>` کامیت کن و یک تگ git با نام `phase-N-done` بزن.
   - **متوقف شو** و پیام پایانی بخش ۰.۲ را بده. **بدون تأیید صریح کاربر وارد مرحله بعد نشو.**

### ۰.۲ گزارش PDF پایان هر مرحله (الزامی)
بعد از پایان هر مرحله یک گزارش PDF فارسی و راست‌به‌چپ بساز:

- **مسیر خروجی:** `docs/reports/phase-0N-report.pdf` (مثلاً `phase-01-report.pdf`)
- **روش تولید:** گزارش را ابتدا به‌صورت HTML با `dir="rtl"` و فونت **Vazirmatn** (فونت را داخل ریپو در `tools/report/fonts/` قرار بده، نه از CDN) بنویس و با Chromium headless (از طریق Playwright) به PDF تبدیل کن. اسکریپت را یک‌بار در مرحله ۱ در `tools/report/` بساز و در مراحل بعد از همان استفاده کن.
  - جایگزین در صورت مشکل: WeasyPrint.
  - بعد از ساخت، PDF را باز کن / به تصویر تبدیل کن و مطمئن شو حروف فارسی به‌هم‌چسبیده و درست نمایش داده می‌شوند و جدول‌ها راست‌به‌چپ هستند.
- **محتوای گزارش (به همین ترتیب):**
  1. عنوان: «گزارش پیشرفت — مرحله N: <نام مرحله>» + تاریخ (شمسی و میلادی)
  2. خلاصه مدیریتی (۳ تا ۵ جمله، غیرفنی)
  3. وضعیت کلی پروژه: جدول ۶ مرحله با وضعیت (✅ تمام‌شده / 🔄 در حال انجام / ⏳ مانده) و درصد پیشرفت کل
  4. چک‌لیست وظایف این مرحله با وضعیت هر مورد
  5. ماژول‌ها و فایل‌های اصلی ایجاد/تغییر‌یافته
  6. Endpointهای جدید API (متد، مسیر، توضیح)
  7. تغییرات دیتابیس (Migrationها و جداول)
  8. نتیجه تست‌ها: تعداد تست، پاس/رد، درصد Coverage
  9. نحوه اجرا و بررسی (دستورات لازم)
  10. تصمیم‌های فنی گرفته‌شده و دلیل آن‌ها
  11. مشکلات، ریسک‌ها و بدهی‌های فنی
  12. **نیازمندی‌ها از کارفرما** برای مرحله بعد (مستندات، دسترسی‌ها، کلیدها، تصمیم‌ها)
  13. برنامه مرحله بعد (فهرست وظایف)
- **پیام پایانی در ترمینال (دقیقاً با این ساختار):**
  ```
  ✅ مرحله N (<نام مرحله>) تمام شد.
  📄 گزارش: docs/reports/phase-0N-report.pdf
  📌 پیش‌نیازهای مرحله بعد: <فهرست یا «ندارد»>
  ▶️ آماده شروع مرحله N+1 (<نام مرحله>) هستم. برای شروع بنویسید: «شروع مرحله N+1»
  ```

### ۰.۳ اصل «بدون فرض»
- ارتباط با GoIP و تأمین‌کننده eSIM **نباید بر اساس حدس** پیاده‌سازی شود. تا وقتی مدل دقیق دستگاه و مستندات API رسمی در `docs/vendor/` قرار نگرفته، فقط این کارها مجاز است:
  - تعریف Interface (Port) در لایه Domain
  - پیاده‌سازی Mock/Fake برای تست
  - ثبت سؤال‌های باز در گزارش
- هر جا اطلاعات کافی نیست، در `docs/PROGRESS.md` بخش «سؤالات باز» ثبت کن و در گزارش PDF بیاور.

### ۰.۴ قوانین کیفیت
- معماری: **Modular Monolith** — یک پروژه واحد و ماژولار. از Microservices غیرضروری خودداری کن.
- هیچ رمز، کلید API یا فایل credential در ریپو کامیت نشود (`.env` در `.gitignore`، فقط `.env.example`).
- هر ماژول تست واحد داشته باشد؛ Coverage لایه سرویس حداقل ۷۰٪.
- لاگ‌ها ساختاریافته (JSON) و بدون اطلاعات حساس.
- کامنت‌های کد به انگلیسی؛ متن رابط کاربری پنل به فارسی.

---

## ۱. معرفی و دامنه پروژه

یک **Backend مرکزی و مستقل** که سه حوزه را مدیریت می‌کند و از طریق یک **API اختصاصی** و یک **پنل مدیریت** در دسترس است:

| حوزه | شرح |
|---|---|
| تجهیزات GoIP | ثبت دستگاه‌ها، وضعیت اتصال، وضعیت پورت‌ها، رویدادها و خطاها |
| SIM / eSIM | مدیریت خطوط، اپراتورها، پروفایل‌های eSIM از طریق API تأمین‌کننده |
| ایمیل سازمانی | مدیریت حساب‌های کاربری **Google Workspace** دامنه سازمان از طریق Admin SDK |

**خارج از دامنه:** ساخت حساب‌های شخصی Gmail. API مدیریتی Workspace برای این کار طراحی نشده و این بخش فقط حساب‌های دامنه سازمانی را مدیریت می‌کند. هر نیاز دیگری باید جداگانه از نظر امکانات رسمی و محدودیت‌های گوگل بررسی شود.

---

## ۲. معماری و تکنولوژی

| لایه | تکنولوژی |
|---|---|
| Backend | Go 1.23+، روتر `chi`، درایور `pgx/v5` |
| Query | `sqlc` (کوئری تایپ‌شده) |
| Migration | `goose` |
| دیتابیس | PostgreSQL 16 |
| پنل مدیریت | Next.js (App Router) + TypeScript + Tailwind، RTL |
| مستندات API | OpenAPI 3.1 + Swagger UI |
| اجرا | Docker Compose (توسعه)، Makefile |
| لاگ | `log/slog` با خروجی JSON |
| تست | `testing` + `testify` + `testcontainers-go` برای PostgreSQL |
| Google | `google.golang.org/api/admin/directory/v1` |

### الگوی ماژول‌ها
هر ماژول ساختار لایه‌ای دارد: `handler` (HTTP) ← `service` (منطق) ← `repository` (دیتابیس) و `adapter` (سرویس‌های بیرونی).
اتصال به سرویس‌دهنده‌های بیرونی (GoIP، eSIM، Google) فقط از طریق **Interface** انجام می‌شود تا اضافه کردن تجهیزات و سرویس‌دهندگان جدید بدون تغییر هسته ممکن باشد.

### ساختار پوشه‌ها
```
/
├── backend/
│   ├── cmd/api/                 # main
│   ├── internal/
│   │   ├── platform/            # config, db, logger, crypto, httpx, middleware
│   │   ├── auth/                # login, sessions, JWT, RBAC
│   │   ├── users/
│   │   ├── devices/             # GoIP
│   │   │   └── adapter/goip/    # GoIP adapter + mock
│   │   ├── lines/               # SIM/eSIM, operators
│   │   │   └── adapter/esim/    # provider adapter + mock
│   │   ├── email/               # Google Workspace
│   │   │   └── adapter/google/
│   │   ├── audit/               # audit log, operation log
│   │   └── reports/
│   ├── db/migrations/
│   ├── db/queries/
│   └── api/openapi.yaml
├── panel/                       # Next.js
├── tools/report/                # PDF report generator + fonts
├── docs/
│   ├── TECHNICAL_SPEC.md        # همین سند
│   ├── PROGRESS.md
│   ├── reports/
│   └── vendor/                  # مستندات GoIP و eSIM (توسط کارفرما)
├── docker-compose.yml
├── Makefile
└── .env.example
```

---

## ۳. ساختار دیتابیس (پیشنهاد اولیه)

> تمام اطلاعات حساس (کلیدهای API، رمزها، اطلاعات دسترسی دستگاه‌ها، credential سرویس‌دهنده‌ها) با **AES-256-GCM** رمزنگاری و در ستون‌های `*_encrypted` نگهداری شوند. کلید اصلی فقط از متغیر محیطی خوانده شود.

| جدول | فیلدهای کلیدی |
|---|---|
| `users` | id (uuid), full_name, email, password_hash (argon2id), status, created_at, updated_at |
| `roles` / `permissions` / `role_permissions` / `user_roles` | RBAC |
| `sessions` | id, user_id, refresh_token_hash, ip, user_agent, expires_at, revoked_at |
| `api_clients` | id, name, key_hash, scopes, rate_limit, last_used_at, revoked_at |
| `organizations` | id, name, domain, created_at |
| `devices` | id, name, model, serial, host, port, credentials_encrypted, status, last_seen_at |
| `device_ports` | id, device_id, port_no, status, signal, line_id, updated_at |
| `device_events` | id, device_id, port_no, type, severity, payload (jsonb), created_at |
| `operators` | id, name, country, mcc_mnc |
| `sim_lines` | id, msisdn, iccid, type (physical/esim), operator_id, status, activated_at, expires_at, assigned_user_id |
| `esim_profiles` | id, line_id, provider, provider_ref, state, usage (jsonb), synced_at |
| `providers` | id, kind (goip/esim/google), name, config_encrypted |
| `email_accounts` | id, user_ref, first_name, last_name, email, organization_id, created_at, status, service_type, provider_account_id |
| `operations` | id, kind, target, idempotency_key (unique), status, attempts, result (jsonb), error, created_at, finished_at |
| `audit_logs` | id, actor_id, action, entity, entity_id, before/after (jsonb), ip, created_at |
| `api_request_logs` | id, client_id/user_id, method, path, status, latency_ms, created_at |

فیلدهای `email_accounts` دقیقاً مطابق نیاز کارفرما: شناسه کاربر، نام و نام خانوادگی، آدرس ایمیل، سازمان مربوطه، تاریخ ایجاد حساب، وضعیت حساب، نوع سرویس، شناسه حساب در سرویس‌دهنده.

---

## ۴. API اختصاصی (نسخه v1)

API رابط اصلی بین Backend، پنل مدیریت و نرم‌افزارهای بیرونی است. پیشوند همه مسیرها: `/api/v1`

### امکانات ضروری
احراز هویت کاربران · کنترل سطح دسترسی (RBAC) · اعتبارسنجی ورودی · محدودیت تعداد درخواست (Rate Limit) · ثبت گزارش درخواست‌ها · مدیریت خطای یکپارچه · مستندات کامل OpenAPI/Swagger · نسخه‌بندی · اتصال نرم‌افزارهای خارجی با API Key

### قالب خطا (یکسان در کل API)
```json
{ "error": { "code": "DEVICE_NOT_FOUND", "message": "...", "request_id": "..." } }
```

### Endpointهای اولیه
| ماژول | Endpointها |
|---|---|
| Auth | `POST /auth/login` · `POST /auth/refresh` · `POST /auth/logout` · `GET /auth/me` |
| Users | `GET/POST /users` · `GET/PATCH /users/{id}` · `POST /users/{id}/roles` · `GET /users/{id}/services` |
| Roles | `GET /roles` · `GET /permissions` |
| API Clients | `GET/POST /api-clients` · `DELETE /api-clients/{id}` |
| Devices | `GET/POST /devices` · `GET/PATCH/DELETE /devices/{id}` · `GET /devices/{id}/status` · `GET /devices/{id}/ports` · `GET /devices/{id}/events` · `POST /devices/{id}/sync` |
| Operators | `GET/POST /operators` · `PATCH /operators/{id}` |
| Lines | `GET/POST /lines` · `GET/PATCH /lines/{id}` · `POST /lines/{id}/sync` |
| eSIM | `GET /esim/profiles` · `GET /esim/profiles/{id}` · `POST /esim/profiles/{id}/sync` |
| Email | `GET/POST /email/accounts` · `GET/PATCH /email/accounts/{id}` · `POST /email/accounts/{id}/suspend` · `POST /email/accounts/{id}/activate` · `POST /email/sync` |
| Organizations | `GET/POST /organizations` · `GET/PATCH /organizations/{id}` |
| Operations | `GET /operations` · `GET /operations/{id}` |
| Logs & Reports | `GET /logs/audit` · `GET /logs/requests` · `GET /reports/dashboard` · `GET /reports/errors` · `GET /reports/devices` |
| System | `GET /health` · `GET /ready` · `GET /docs` (Swagger) |

عملیات‌های تغییردهنده روی سرویس‌های بیرونی باید هدر `Idempotency-Key` بپذیرند تا از اجرای تکراری جلوگیری شود.

---

## ۵. امنیت و مدیریت سیستم (از ابتدای توسعه)

- احراز هویت امن: Access Token کوتاه‌مدت (۱۵ دقیقه) + Refresh Token در کوکی `HttpOnly`/`Secure`، هش رمز با argon2id
- سطح دسترسی برای کاربران (RBAC) روی تک‌تک Endpointها
- **جلوگیری از دسترسی مستقیم کاربران به تجهیزات** — فقط Backend با GoIP صحبت می‌کند
- دسترسی مدیریتی به GoIP فقط از طریق **شبکه خصوصی و ارتباط امن** (VPN/WireGuard)؛ آدرس دستگاه‌ها هرگز در پاسخ API به کاربر عادی برنگردد
- نگهداری رمزنگاری‌شده اطلاعات محرمانه (بخش ۳)
- رمزنگاری ارتباطات (TLS)
- ثبت تمام عملیات مهم در `audit_logs`
- محدود کردن دسترسی به APIها (Rate Limit به‌ازای کاربر و API Key)
- مدیریت نشست‌ها (لغو نشست، خروج از همه دستگاه‌ها)
- نسخه پشتیبان خودکار از دیتابیس (اسکریپت `pg_dump` زمان‌بندی‌شده + تست بازیابی)
- مدیریت خطا، Retry با Backoff و جلوگیری از اجرای تکراری عملیات (جدول `operations` + Idempotency Key)

---

## ۶. پنل مدیریت (Next.js، فارسی، RTL)

| صفحه | محتوا |
|---|---|
| Dashboard | تعداد کاربران، تعداد دستگاه‌ها، وضعیت تجهیزات، تعداد خطوط فعال، وضعیت سرویس‌ها، خطاها و هشدارها |
| Users | فهرست، ثبت و ویرایش، مدیریت دسترسی، سرویس‌های اختصاص‌یافته |
| Devices | فهرست دستگاه‌های GoIP، وضعیت اتصال، وضعیت پورت‌ها، اطلاعات تجهیزات، گزارش مشکلات |
| SIM / eSIM | فهرست خطوط، اپراتورها، وضعیت سرویس‌ها، تاریخ فعال‌سازی و انقضا، مصرف (در صورت پشتیبانی تأمین‌کننده) |
| Email Management | فهرست حساب‌ها، ثبت حساب جدید، ویرایش، وضعیت حساب‌ها، مدیریت کاربران سازمانی |
| Logs & Reports | فعالیت کاربران، عملیات سیستم، خطاها، وضعیت تجهیزات، درخواست‌های API |

---

## ۷. مراحل اجرا

> بعد از هر مرحله: تست ← به‌روزرسانی `PROGRESS.md` ← **گزارش PDF** ← کامیت و تگ ← **توقف و انتظار برای «شروع مرحله بعد»**

### مرحله ۱ — هسته اصلی
**هدف:** اسکلت قابل اجرای Backend با احراز هویت و مدیریت کاربران.

**وظایف:**
- [ ] راه‌اندازی پروژه Go با ساختار پوشه بخش ۲، Makefile و Docker Compose (Go + PostgreSQL)
- [ ] Config از متغیر محیطی + `.env.example`
- [ ] اتصال PostgreSQL با pgx و Pool
- [ ] Migrationهای اولیه: users، roles، permissions، sessions، api_clients، organizations، audit_logs، api_request_logs، operations
- [ ] ماژول `platform/crypto` برای رمزنگاری AES-256-GCM
- [ ] پیاده‌سازی User Management (CRUD)
- [ ] احراز هویت (login/refresh/logout/me) + RBAC Middleware + Seed کاربر Admin
- [ ] Middlewareها: Request ID، لاگ درخواست، Rate Limit، Recover، CORS
- [ ] `/health`، `/ready` و Swagger UI با `openapi.yaml`
- [ ] ساخت ابزار گزارش PDF در `tools/report/` (بخش ۰.۲)

**معیار پذیرش:** `make up` کل سیستم را بالا می‌آورد؛ ورود Admin و CRUD کاربران از Swagger کار می‌کند؛ تست‌ها پاس است؛ اولین گزارش PDF با فارسی صحیح ساخته شده.

**پیش‌نیاز از کاربر:** ندارد.

---

### مرحله ۲ — اتصال GoIP
**هدف:** ثبت دستگاه‌ها و دریافت وضعیت دستگاه و پورت‌ها.

**وظایف:**
- [ ] بررسی مستندات دستگاه در `docs/vendor/goip/` و تعیین روش ارتباط (HTTP/وب‌پنل، SMPP یا هر روش رسمی موجود)
- [ ] تعریف Interface `DeviceAdapter` (GetStatus، GetPorts، …)
- [ ] پیاده‌سازی GoIP Adapter بر اساس مستندات واقعی + Mock برای تست
- [ ] Migration: devices، device_ports، device_events، providers
- [ ] ثبت دستگاه در سیستم (اطلاعات دسترسی رمزنگاری‌شده)
- [ ] دریافت وضعیت دستگاه و پورت‌ها (Endpoint + Poller زمان‌بندی‌شده)
- [ ] ثبت رویدادها و خطاها، تشخیص قطع اتصال
- [ ] Endpointهای Devices در OpenAPI

**معیار پذیرش:** با Mock همه تست‌ها پاس است؛ در صورت دسترسی به دستگاه واقعی، وضعیت یک دستگاه از طریق API قابل مشاهده است.

**پیش‌نیاز از کاربر:** مدل دقیق دستگاه GoIP، نسخه Firmware، مستندات API، و دسترسی شبکه خصوصی به یک دستگاه تست.
> اگر فراهم نیست: فقط Interface، Mock و Migration ساخته شود و موضوع در گزارش ثبت شود.

---

### مرحله ۳ — مدیریت SIM / eSIM
**هدف:** مدیریت خطوط و اتصال به API تأمین‌کننده eSIM.

**وظایف:**
- [ ] Migration: operators، sim_lines، esim_profiles
- [ ] ایجاد ساختار مدیریت خطوط (CRUD، اختصاص به کاربر و پورت دستگاه)
- [ ] ثبت اپراتورها
- [ ] تعریف Interface `ESimProvider` + Mock
- [ ] اتصال به API تأمین‌کننده eSIM (فقط امکاناتی که تأمین‌کننده رسماً ارائه می‌دهد)
- [ ] دریافت وضعیت پروفایل‌ها و Sync زمان‌بندی‌شده
- [ ] مدیریت اطلاعات سرویس‌ها (تاریخ فعال‌سازی/انقضا، مصرف در صورت پشتیبانی)
- [ ] هشدار انقضای نزدیک خطوط

**معیار پذیرش:** CRUD خطوط و اپراتورها کامل؛ Sync پروفایل‌ها با Mock تست‌شده؛ عملیات بیرونی در `operations` ثبت می‌شوند.

**پیش‌نیاز از کاربر:** نام تأمین‌کننده eSIM، مستندات API، کلید Sandbox/Test.

---

### مرحله ۴ — اتصال ایمیل (Google Workspace)
**هدف:** مدیریت حساب‌های سازمانی دامنه از طریق Google Admin SDK.

**وظایف:**
- [ ] راهنمای راه‌اندازی دسترسی در `docs/google-setup.md`: ساخت Service Account، فعال‌سازی Admin SDK API، Domain-wide Delegation با Scope حداقلی `https://www.googleapis.com/auth/admin.directory.user`
- [ ] Adapter گوگل (Directory API): ایجاد کاربر، ویرایش، تعلیق/فعال‌سازی (`suspended`)، دریافت فهرست و وضعیت
- [ ] Migration: email_accounts
- [ ] ثبت و مدیریت کاربران سازمانی، مدیریت اطلاعات دامنه
- [ ] بررسی وضعیت حساب‌ها و Sync دوره‌ای با گوگل
- [ ] ثبت نتیجه هر عملیات در `operations` و `audit_logs`
- [ ] مدیریت خطاهای ارتباط با گوگل: Retry با Exponential Backoff برای 429/5xx، پیام خطای قابل فهم، جلوگیری از ایجاد تکراری با Idempotency Key
- [ ] Mock کامل برای تست بدون دسترسی واقعی

**معیار پذیرش:** همه عملیات با Mock تست شده؛ در صورت وجود credential، ساخت و تعلیق یک حساب تست روی دامنه واقعی موفق است.

**پیش‌نیاز از کاربر:** دامنه Workspace، فایل JSON سرویس اکانت (خارج از ریپو)، ایمیل Super Admin برای Impersonation.

---

### مرحله ۵ — توسعه پنل مدیریت
**هدف:** پنل Next.js فارسی و RTL برای کنترل همه بخش‌ها.

**وظایف:**
- [ ] راه‌اندازی Next.js + TypeScript + Tailwind، فونت Vazirmatn، RTL
- [ ] ورود، مدیریت نشست، نمایش منو بر اساس سطح دسترسی
- [ ] Client تایپ‌شده از روی `openapi.yaml`
- [ ] صفحات بخش ۶: Dashboard، Users، Devices، SIM/eSIM، Email Management، Logs & Reports
- [ ] جدول‌ها با جستجو، فیلتر و صفحه‌بندی؛ فرم‌ها با اعتبارسنجی
- [ ] نمایش خطاها و هشدارها
- [ ] افزودن پنل به Docker Compose

**معیار پذیرش:** همه صفحات به API واقعی متصل‌اند؛ کاربر بدون دسترسی، صفحه/دکمه غیرمجاز را نمی‌بیند؛ اسکرین‌شات صفحات اصلی در گزارش PDF.

**پیش‌نیاز از کاربر:** (اختیاری) لوگو و رنگ‌های برند.

---

### مرحله ۶ — تست و آماده‌سازی استقرار
**هدف:** اطمینان از پایداری، امنیت و آمادگی Production.

**وظایف:**
- [ ] تست ارتباط تجهیزات (Integration با Mock و در صورت امکان دستگاه واقعی)
- [ ] تست کامل APIها (Integration با testcontainers)
- [ ] تست امنیت: احراز هویت، دسترسی‌ها، Rate Limit، `gosec`، `govulncheck`، `npm audit`
- [ ] بررسی عملکرد (Load test ساده با k6 روی Endpointهای اصلی)
- [ ] تست خطا و بازیابی: قطع دیتابیس، قطع دستگاه، خطای گوگل، Backup و Restore
- [ ] آماده‌سازی استقرار: Dockerfile‌های Production، `docker-compose.prod.yml`، Reverse Proxy با TLS، راهنمای `docs/deployment.md`
- [ ] گزارش نهایی جامع پروژه (علاوه بر گزارش مرحله)

**معیار پذیرش:** همه تست‌ها سبز؛ هیچ آسیب‌پذیری High/Critical باز؛ استقرار طبق راهنما روی یک سرور تمیز قابل تکرار است.

---

## ۸. خروجی نهایی مورد انتظار

1. Backend مرکزی و مستقل
2. API اختصاصی و مستند (OpenAPI/Swagger)
3. امکان ثبت و مدیریت تجهیزات GoIP
4. مشاهده و مدیریت اطلاعات سیم‌کارت‌ها و eSIMها از طریق قابلیت‌های رسمی تأمین‌کننده
5. اتصال به Google Workspace و مدیریت حساب‌های سازمانی
6. پنل مدیریتی برای کنترل همه بخش‌ها
7. سیستم ثبت گزارش، مدیریت خطا و نظارت بر عملکرد
8. ساختار توسعه‌پذیر برای اضافه کردن تجهیزات و سرویس‌دهندگان جدید
9. ۶ گزارش PDF مرحله‌ای + گزارش نهایی در `docs/reports/`

---

## ۹. قالب فایل `docs/PROGRESS.md`

```markdown
# پیشرفت پروژه
مرحله فعلی: N — <نام>
وضعیت: در حال انجام | تمام‌شده، منتظر تأیید

## مراحل
| مرحله | وضعیت | تاریخ اتمام | گزارش |
|---|---|---|---|
| ۱ هسته اصلی | ✅ | 2026-xx-xx | reports/phase-01-report.pdf |
| ... | | | |

## سؤالات باز
- ...

## تصمیم‌های فنی
- ...
```

---

## ۱۰. دستور شروع (برای کپی در Claude Code)

```
سند docs/TECHNICAL_SPEC.md را کامل بخوان، مخصوصاً بخش ۰ (قوانین اجرایی).
فایل docs/PROGRESS.md را بساز و مرحله ۱ را شروع کن.
در پایان مرحله گزارش PDF طبق بخش ۰.۲ بساز، متوقف شو و منتظر دستور «شروع مرحله ۲» بمان.
```
