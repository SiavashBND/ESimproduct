# راه‌اندازی دسترسی Google Workspace (Admin SDK – Directory API)

> وضعیت: Adapter واقعی گوگل **هنوز پیاده‌سازی نشده** (قانون «بدون فرض»: مستندات رسمی در `docs/vendor/google/` و credential واقعی لازم است).
> سیستم فعلاً با `Mock` کار می‌کند. این راهنما مراحل لازم در سمت کارفرما را شرح می‌دهد.

## ۱. پیش‌نیازها
- یک دامنه Google Workspace و دسترسی **Super Admin**.
- یک پروژه Google Cloud (می‌تواند اختصاصی همین سیستم باشد).

## ۲. ساخت Service Account
1. Google Cloud Console ← IAM & Admin ← Service Accounts ← Create.
2. نام پیشنهادی: `esim-platform-directory`. نقش (Role) در پروژه لازم نیست.
3. Keys ← Add key ← JSON. فایل را دانلود کنید.
4. **فایل JSON هرگز در مخزن (repo) قرار نگیرد.** آن را روی سرور در مسیری با دسترسی فقط‌خواندنی برای کاربر سرویس نگه دارید
   (مثلاً `/etc/esim/google-sa.json`، `chmod 600`) یا در Secret Manager.
5. `Client ID` عددی Service Account را یادداشت کنید (برای مرحله ۴).

## ۳. فعال‌سازی API
Google Cloud Console ← APIs & Services ← Library ← **Admin SDK API** ← Enable.

## ۴. Domain-wide Delegation
1. Google Admin Console ← Security ← Access and data control ← API controls ← **Manage Domain Wide Delegation** ← Add new.
2. Client ID: همان مقدار مرحله ۲.
3. OAuth scope (حداقل لازم):
   ```
   https://www.googleapis.com/auth/admin.directory.user
   ```
   هیچ scope دیگری اضافه نشود.

## ۵. کاربر Impersonation
یک ایمیل Super Admin (ترجیحاً یک حساب اختصاصی مثل `svc-admin@your-domain`) که Service Account به‌جای آن عمل می‌کند.

## ۶. چیزهایی که برای شروع باید به توسعه‌دهنده بدهید
| مورد | توضیح |
|---|---|
| دامنه | مثلاً `example.com` → `WORKSPACE_DOMAIN` |
| مسیر فایل JSON | فقط مسیر روی سرور؛ محتوای فایل را در چت/ایمیل نفرستید |
| ایمیل Super Admin | برای Impersonation |
| (اختیاری) OrgUnit پیش‌فرض کاربران جدید | مثلاً `/Staff` |

## ۷. تنظیمات سیستم (`.env`)
```
EMAIL_PROVIDER=google_workspace   # یا خالی (mock در حالت توسعه)
WORKSPACE_DOMAIN=example.com
EMAIL_SYNC_INTERVAL=15m           # 0 = غیرفعال
```
متغیرهای مسیر فایل Service Account و ایمیل Super Admin همزمان با پیاده‌سازی Adapter واقعی اضافه می‌شوند.

## ۸. رفتار سیستم (پیاده‌سازی‌شده با Mock)
- ساخت حساب: رمز اولیه تصادفی ۲۰ نویسه تولید و **فقط یک بار** در پاسخ API نشان داده می‌شود؛ ذخیره یا لاگ نمی‌شود. Adapter باید تغییر رمز در اولین ورود را اجباری کند.
- خطاهای ۴۲۹ و ۵xx: حداکثر ۴ تلاش با Exponential Backoff (۰٫۵، ۱، ۲ ثانیه)؛ خطاهای دیگر Retry نمی‌شوند.
- ساخت تکراری با `Idempotency-Key` و یکتایی آدرس در DB جلوگیری می‌شود.
- Sync دوره‌ای: حساب‌های ساخته‌شده مستقیماً در Google Console وارد سیستم می‌شوند و حساب‌های حذف‌شده در گوگل `missing` می‌شوند.
- حذف حساب عمداً پیاده نشده (غیرقابل‌بازگشت)؛ فقط تعلیق/فعال‌سازی.
