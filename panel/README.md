# پنل مدیریت (Next.js · فارسی · RTL)

Next.js (App Router) + TypeScript + Tailwind 4، فونت Vazirmatn (بسته‌بندی‌شده با `@fontsource-variable`، بدون CDN).

## اجرا
```bash
make up            # کل مجموعه (PostgreSQL + API + پنل)  →  http://localhost:3000
make panel-dev     # توسعه محلی؛ API باید روی :8080 باشد
make panel-test    # type-check + تست واحد
make panel-api     # بازتولید کلاینت تایپ‌شده بعد از تغییر backend/api/openapi.yaml
```

## معماری کوتاه
- مرورگر فقط با origin پنل صحبت می‌کند؛ `/api/v1/*` توسط Next به API پروکسی می‌شود (`next.config.ts`، متغیر `API_URL` در زمان build). بنابراین کوکی `refresh_token` (HttpOnly, SameSite=Strict) first-party است و CORS لازم نیست.
- Access Token فقط در حافظه نگه داشته می‌شود (نه localStorage). بعد از reload یا خطای ۴۰۱، پنل با کوکی refresh یک توکن جدید می‌گیرد (single-flight) و درخواست را یک بار تکرار می‌کند.
- کلاینت API با `openapi-typescript` + `openapi-fetch` از روی `backend/api/openapi.yaml` تولید می‌شود (`src/api/schema.d.ts`، دستی ویرایش نشود).
- منو و دکمه‌ها بر اساس `permissions` کاربر (از `/auth/me` / login) نمایش داده می‌شوند. API همچنان خودش دسترسی را اعمال می‌کند؛ پنل فقط چیزی را که مجاز نیست نشان نمی‌دهد.
- یک بار نمایش‌دادن رمز اولیه‌ی حساب ایمیل: فقط در همان پاسخ ساخت، بدون ذخیره.

## تست دودی end-to-end (اختیاری)
با API و پنل در حال اجرا و دادهٔ نمونه (`python3 e2e/seed.py`):
```bash
node e2e/smoke.js     # Playwright؛ اسکرین‌شات‌ها در docs/reports/screens
```
